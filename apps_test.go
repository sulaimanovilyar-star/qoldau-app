package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// uploadApp: приглашение или JW202 к заявке в вуз (часть «app» идёт до файла).
func (c *client) uploadApp(sid int64, slot string, app int64) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("slot", slot)
	if app != 0 {
		w.WriteField("app", strconv.FormatInt(app, 10))
	}
	fw, _ := w.CreateFormFile("file", slot+".pdf")
	fw.Write([]byte("%PDF-1.4 test " + slot))
	w.Close()
	req, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/students/%d/docs", c.srv.URL, sid), &buf)
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func (c *client) mustUploadApp(sid int64, slot string, app int64) {
	c.t.Helper()
	if code, m := c.uploadApp(sid, slot, app); code != 200 {
		c.t.Fatalf("загрузка %s к заявке %d → %d %v", slot, app, code, m)
	}
}

// appsOf: заявки из карточки студента по названию вуза.
func appsOf(t *testing.T, card map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	l, ok := card["apps"].([]any)
	if !ok {
		t.Fatalf("в карточке нет заявок: %v", card)
	}
	for _, x := range l {
		a := x.(map[string]any)
		out[a["univ"].(string)] = a
	}
	return out
}

func hasSlot(s map[string]any, slot string) bool {
	for _, x := range s["slots"].([]any) {
		if x == slot {
			return true
		}
	}
	return false
}

// Студент на подаче в вузы у сотрудника подачи; сбор документов остаётся его сборщиком.
func appsSetup(t *testing.T) (dir *client, emp map[string]*client, ids map[string]int64, sid int64) {
	t.Helper()
	setClock(t, "2026-12-17 11:00:00")
	dir, emp = setupTeam(t)
	ids = teamIDs(t, dir)
	sid = num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Заявкин", "university": "Вуз Альфа"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": StApply, "sub": 1, "owner_id": ids["apply"]})
	return
}

// Заявки: кто видит и кто ведёт; выбор вуза — сам, когда пришло приглашение, и вручную; данные выбранного
// вуза — в полях студента и обратно.
func TestAppsRightsAndChoose(t *testing.T) {
	dir, emp, _, sid := appsSetup(t)
	apply, docs := emp["apply"], emp["docs"]
	p := num(dir.ok("POST", "/api/partners", map[string]any{"program": "Бакалавриат", "name": "Вуз Бета", "city": "Ухань", "deadline": "2027-02-01"})["id"])
	base := fmt.Sprintf("/api/students/%d/apps", sid)

	// сбор документов видит студента (он сборщик), но не заявки и не меняет их
	if c := student(docs, sid); c["apps"] != nil || c["note_ok"] != nil {
		t.Fatalf("сбору документов видны заявки или заметка: %v", c)
	}
	docs.no("POST", base, map[string]any{"univ": "Вуз Икс"})
	// другой сотрудник подачи — чужой студент
	dir.ok("POST", "/api/users", map[string]any{"login": "uapply2", "name": "Сотрудник Подачи Два", "role": "apply", "password": "passapply2"})
	other := newClient(t, dir.srv)
	other.ok("POST", "/api/login", map[string]string{"login": "uapply2", "password": "passapply2"})
	other.no("POST", base, map[string]any{"univ": "Вуз Икс"})

	// пустой вуз, неверный статус и дата — не проходят
	apply.no("POST", base, map[string]any{"univ": "  "})
	apply.no("POST", base, map[string]any{"univ": "Вуз Альфа", "status": "done"})
	apply.no("POST", base, map[string]any{"univ": "Вуз Альфа", "deadline": "01.03.2027"})

	a1 := num(apply.ok("POST", base, map[string]any{"univ": "Вуз Альфа", "program": "Языковой", "sent_at": "2026-12-10"})["id"])
	// вуз из списка партнёров: название и срок подачи подставляются сами
	a2 := num(apply.ok("POST", base, map[string]any{"partner_id": p, "program": "Бакалавриат"})["id"])
	c := student(apply, sid)
	ap := appsOf(t, c)
	if ap["Вуз Бета"]["deadline"] != "2027-02-01" || num(ap["Вуз Бета"]["partner_id"]) != p || ap["Вуз Альфа"]["status"] != "prep" {
		t.Fatalf("заявки: %v", ap)
	}
	if c["apps_edit"] != true || c["apps_choose"] != true || num(c["chosen_app"]) != 0 {
		t.Fatalf("права сотрудника подачи: %v %v %v", c["apps_edit"], c["apps_choose"], c["chosen_app"])
	}
	if ap["Вуз Альфа"]["updated_by"] == "" {
		t.Fatal("не видно, кто менял заявку")
	}

	// пришло приглашение от Беты — вуз выбран сам, данные приглашения у студента
	apply.ok("PATCH", fmt.Sprintf("%s/%d", base, a2), map[string]any{"status": "invited", "inv_no": "JW-2", "inv_reg": "2027-03-01", "inv_pay": "2027-03-10", "inv_arr": "2027-08-25"})
	s := stu(student(apply, sid))
	if s["inv_univ"] != "Вуз Бета" || s["inv_no"] != "JW-2" || s["inv_arr"] != "2027-08-25" || s["deadline"] != "2027-03-01" {
		t.Fatalf("выбранный вуз не попал в студента: %v", s)
	}
	// приглашение и от Альфы: выбранный не меняется сам
	apply.ok("PATCH", fmt.Sprintf("%s/%d", base, a1), map[string]any{"status": "invited", "inv_no": "JW-1", "inv_reg": "2027-02-20"})
	if ap = appsOf(t, student(apply, sid)); ap["Вуз Бета"]["chosen"] != true || ap["Вуз Альфа"]["chosen"] != false {
		t.Fatalf("второе приглашение сменило выбор: %v", ap)
	}
	// выбор вручную — данные Альфы у студента
	apply.ok("POST", fmt.Sprintf("%s/%d/choose", base, a1), nil)
	s = stu(student(apply, sid))
	if s["inv_univ"] != "Вуз Альфа" || s["inv_no"] != "JW-1" || s["inv_arr"] != "" || s["deadline"] != "2027-02-20" {
		t.Fatalf("выбор вручную: %v", s)
	}
	// старая форма «Данные приглашения» меняет и выбранную заявку
	apply.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"inv_no": "JW-1-исправлен"})
	if ap = appsOf(t, student(apply, sid)); ap["Вуз Альфа"]["inv_no"] != "JW-1-исправлен" {
		t.Fatalf("номер приглашения не дошёл до заявки: %v", ap["Вуз Альфа"])
	}
	// отказ выбранного вуза: вуз больше не выбран, поля студента остаются; отказ выбрать нельзя
	apply.ok("PATCH", fmt.Sprintf("%s/%d", base, a1), map[string]any{"status": "refused"})
	if c = student(apply, sid); num(c["chosen_app"]) != 0 || stu(c)["inv_univ"] != "Вуз Альфа" {
		t.Fatalf("после отказа: выбрана %v, вуз %v", c["chosen_app"], stu(c)["inv_univ"])
	}
	apply.no("POST", fmt.Sprintf("%s/%d/choose", base, a1), nil)
	apply.ok("POST", fmt.Sprintf("%s/%d/choose", base, a2), nil)
	// чужая заявка по адресу другого студента не находится
	sid2 := num(docs.ok("POST", "/api/students", map[string]any{"name": "Студент Другой"})["id"])
	dir.no("POST", fmt.Sprintf("/api/students/%d/apps/%d/choose", sid2, a2), nil)

	// история и журнал
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM history WHERE student_id=? AND action LIKE 'Выбран вуз: %'`, sid).Scan(&n)
	if n < 3 {
		t.Fatalf("в истории выборов вуза %d", n)
	}
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE student_id=? AND action IN ('Добавил заявку в вуз','Изменил заявку в вуз','Выбрал вуз студента')`, sid).Scan(&n)
	if n < 5 {
		t.Fatalf("в журнале действий с заявками %d", n)
	}

	// удаление: без документов — сам сотрудник подачи
	a3 := num(apply.ok("POST", base, map[string]any{"univ": "Вуз Лишний"})["id"])
	apply.ok("DELETE", fmt.Sprintf("%s/%d", base, a3), nil)
	if _, ok := appsOf(t, student(apply, sid))["Вуз Лишний"]; ok {
		t.Fatal("заявка не удалилась")
	}
}

// Приглашение и JW202 — у каждой заявки свои (и свои версии); документы студента — выбранной заявки;
// «Готово» — только когда у выбранного вуза есть оба документа. После подачи заявки видит виза (только смотреть),
// сменить вуз может только директор.
func TestAppsDocsAndDone(t *testing.T) {
	dir, emp, _, sid := appsSetup(t)
	apply, visa := emp["apply"], emp["visa"]
	base := fmt.Sprintf("/api/students/%d/apps", sid)
	for _, k := range []string{"a0", "a1", "a2", "a3"} {
		apply.ok("POST", fmt.Sprintf("/api/students/%d/check", sid), map[string]any{"key": k, "value": true})
	}
	apply.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 2})
	apply.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 3})
	apply.ok("POST", fmt.Sprintf("/api/students/%d/check", sid), map[string]any{"key": "achk", "value": true})
	a1 := num(apply.ok("POST", base, map[string]any{"univ": "Вуз Альфа"})["id"])
	a2 := num(apply.ok("POST", base, map[string]any{"univ": "Вуз Бета"})["id"])

	if e := apply.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil); !strings.Contains(e, "выбранный вуз") {
		t.Fatalf("«Готово» без выбранного вуза: %q", e)
	}
	// без заявки приглашение не загрузить, чужая заявка не подходит
	if code, _ := apply.uploadApp(sid, "adm", 0); code == 200 {
		t.Fatal("приглашение без заявки загрузилось")
	}
	sid2 := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Другой"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid2), map[string]any{"stage": StApply, "sub": 1, "owner_id": teamIDs(t, dir)["apply"]})
	other := num(apply.ok("POST", fmt.Sprintf("/api/students/%d/apps", sid2), map[string]any{"univ": "Вуз Гамма"})["id"])
	if code, _ := apply.uploadApp(sid, "adm", other); code == 200 {
		t.Fatal("приглашение загрузилось к заявке другого студента")
	}
	// у каждой заявки свои версии
	apply.mustUploadApp(sid, "adm", a1)
	apply.mustUploadApp(sid, "adm", a1)
	apply.mustUploadApp(sid, "adm", a2)
	vers := map[int64][]int{}
	rows, _ := db.Query(`SELECT app_id,version FROM docs WHERE student_id=? AND slot='adm' ORDER BY id`, sid)
	for rows.Next() {
		var app int64
		var v int
		rows.Scan(&app, &v)
		vers[app] = append(vers[app], v)
	}
	rows.Close()
	if fmt.Sprint(vers[a1]) != "[1 2]" || fmt.Sprint(vers[a2]) != "[1]" {
		t.Fatalf("версии по заявкам: %v", vers)
	}
	// документы студента — выбранной заявки
	if hasSlot(stu(student(apply, sid)), "adm") {
		t.Fatal("вуз не выбран, а приглашение уже числится у студента")
	}
	apply.ok("POST", fmt.Sprintf("%s/%d/choose", base, a2), nil)
	s := stu(student(apply, sid))
	if !hasSlot(s, "adm") || hasSlot(s, "jw") {
		t.Fatalf("слоты студента по выбранной заявке: %v", s["slots"])
	}
	if e := apply.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil); !strings.Contains(e, "JW202 от «Вуз Бета»") {
		t.Fatalf("«Готово» без JW202: %q", e)
	}
	apply.mustUploadApp(sid, "jw", a1) // JW202 не того вуза не помогает
	if e := apply.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil); !strings.Contains(e, "JW202") {
		t.Fatalf("JW202 другого вуза засчитался: %q", e)
	}
	apply.mustUploadApp(sid, "jw", a2)
	// в библиотеке актуальные приглашение и JW202 студента — выбранного вуза
	var curApp int64
	db.QueryRow(`SELECT d.app_id FROM docs d WHERE d.student_id=? AND d.slot='adm' AND `+docOfStudent+`
		AND NOT EXISTS(SELECT 1 FROM docs x WHERE x.student_id=d.student_id AND x.slot=d.slot AND x.app_id=d.app_id AND x.version>d.version)`, sid).Scan(&curApp)
	if curApp != a2 {
		t.Fatalf("актуальное приглашение студента — заявки %d, а выбрана %d", curApp, a2)
	}
	apply.ok("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)

	// виза: видит заявки и приглашения всех вузов, но ничего не меняет
	c := student(visa, sid)
	if len(appsOf(t, c)) != 2 || c["apps_edit"] != false || c["apps_choose"] != false || c["note_ok"] != nil {
		t.Fatalf("виза: заявки %v, права %v %v, заметка %v", c["apps"], c["apps_edit"], c["apps_choose"], c["note_ok"])
	}
	visa.no("POST", base, map[string]any{"univ": "Вуз Икс"})
	visa.no("POST", fmt.Sprintf("%s/%d/choose", base, a1), nil)
	visa.no("GET", fmt.Sprintf("/api/students/%d/apply-note", sid), nil)
	// сотрудник подачи студента уже не ведёт
	apply.no("PATCH", fmt.Sprintf("%s/%d", base, a1), map[string]any{"status": "refused"})
	// сменить вуз после подачи — только директор; данные студента — нового вуза
	dir.ok("PATCH", fmt.Sprintf("%s/%d", base, a1), map[string]any{"status": "invited", "inv_no": "JW-A"})
	dir.ok("POST", fmt.Sprintf("%s/%d/choose", base, a1), nil)
	if s = stu(student(dir, sid)); s["inv_univ"] != "Вуз Альфа" || s["inv_no"] != "JW-A" || !hasSlot(s, "jw") {
		t.Fatalf("директор сменил вуз: %v", s)
	}
	// заявку с документами удаляет только директор — вместе с её документами
	dir.ok("DELETE", fmt.Sprintf("%s/%d", base, a2), nil)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM docs WHERE student_id=? AND app_id=?`, sid, a2).Scan(&n)
	if n != 0 {
		t.Fatalf("документы удалённой заявки остались: %d", n)
	}
	db.QueryRow(`SELECT COUNT(*) FROM doc_log WHERE student_id=? AND action='delete'`, sid).Scan(&n)
	if n != 2 {
		t.Fatalf("в журнале документов удалений %d, ждали 2", n)
	}
}

func TestAppsDeleteWithDocsOnlyDirector(t *testing.T) {
	_, emp, _, sid := appsSetup(t)
	apply := emp["apply"]
	base := fmt.Sprintf("/api/students/%d/apps", sid)
	a := num(apply.ok("POST", base, map[string]any{"univ": "Вуз Альфа"})["id"])
	apply.mustUploadApp(sid, "adm", a)
	if e := apply.no("DELETE", fmt.Sprintf("%s/%d", base, a), nil); !strings.Contains(e, "только директор") {
		t.Fatalf("заявку с приглашением удалил сотрудник: %q", e)
	}
}

// Перенос старых данных: каждому студенту с вузом или приглашением — одна заявка; приглашение и JW202
// привязаны к ней; если приглашение было — она выбрана. Поля студента не меняются, повтор не дублирует.
func TestAppsMigrateLegacy(t *testing.T) {
	setClock(t, "2026-12-17 11:00:00")
	dir, _ := setupTeam(t)
	dir.ok("POST", "/api/partners", map[string]any{"program": "Бакалавриат", "name": "Вуз Гамма", "city": "Ухань"})
	add := func(name string, stage, sub int, univ, invUniv, invNo, invReg string, docs ...string) int64 {
		res, err := db.Exec(`INSERT INTO students(name,stage,sub,university,inv_univ,inv_no,inv_reg,stage_since,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			name, stage, sub, univ, invUniv, invNo, invReg, nowS(), nowS(), nowS())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		for _, d := range docs {
			db.Exec(`INSERT INTO docs(student_id,slot,version,orig_name,path,size,uploaded_by,uploaded_at) VALUES(?,?,1,?,'x',1,1,?)`, id, d, d+".pdf", nowS())
		}
		return id
	}
	invited := add("Старый Приглашённый", StApply, 3, "Пекин (пожелание)", "вуз гамма ", "JW-9", "2027-01-15", "adm", "jw", "b0")
	sent := add("Старый Подавший", StApply, 2, "Вуз Дельта", "", "", "")
	wish := add("Старый С Пожеланием", StDocs, 0, "Вуз Эпсилон", "", "", "")
	empty := add("Старый Без Вуза", StDocs, 0, "", "", "", "")
	visaSt := add("Старый На Визе", StVisa, 1, "", "Вуз Зета", "", "")
	onlyDoc := add("Старый Только Документ", StApply, 1, "", "", "", "", "adm")

	setSetting("apps_migrated", "")
	appsMigrate()
	appsMigrate() // флаг стоит — ничего
	setSetting("apps_migrated", "")
	appsMigrate() // и без флага ничего не дублируется

	type row struct {
		n               int
		univ, st        string
		chosen, partner int64
	}
	get := func(sid int64) row {
		var r row
		db.QueryRow(`SELECT COUNT(*) FROM applications WHERE student_id=?`, sid).Scan(&r.n)
		db.QueryRow(`SELECT univ,status,chosen,partner_id FROM applications WHERE student_id=?`, sid).Scan(&r.univ, &r.st, &r.chosen, &r.partner)
		return r
	}
	if r := get(invited); r.n != 1 || r.univ != "вуз гамма" || r.st != "invited" || r.chosen != 1 || r.partner == 0 {
		t.Fatalf("с приглашением (вуз из приглашения, партнёр без учёта регистра): %+v", r)
	}
	if r := get(sent); r.n != 1 || r.univ != "Вуз Дельта" || r.st != "sent" || r.chosen != 0 {
		t.Fatalf("подано: %+v", r)
	}
	if r := get(wish); r.n != 1 || r.univ != "Вуз Эпсилон" || r.st != "prep" || r.chosen != 0 {
		t.Fatalf("пожелание: %+v", r)
	}
	if r := get(empty); r.n != 0 {
		t.Fatalf("без вуза заявка не нужна: %+v", r)
	}
	if r := get(visaSt); r.n != 1 || r.st != "invited" || r.chosen != 1 {
		t.Fatalf("на визе: %+v", r)
	}
	if r := get(onlyDoc); r.n != 1 || r.univ != "Вуз не указан" || r.st != "invited" {
		t.Fatalf("только приглашение: %+v", r)
	}
	// приглашение и JW202 — у заявки, остальные документы — нет
	var linked, other int
	db.QueryRow(`SELECT COUNT(*) FROM docs WHERE student_id=? AND slot IN ('adm','jw') AND app_id=(SELECT id FROM applications WHERE student_id=?)`, invited, invited).Scan(&linked)
	db.QueryRow(`SELECT COUNT(*) FROM docs WHERE student_id=? AND slot='b0' AND app_id=0`, invited).Scan(&other)
	if linked != 2 || other != 1 {
		t.Fatalf("привязка документов: %d %d", linked, other)
	}
	// поля студента не изменились, документы студента и «Готово» — как раньше
	s, _ := loadStudent(invited)
	if s.University != "Пекин (пожелание)" || s.InvUniv != "вуз гамма " || s.InvNo != "JW-9" || s.InvReg != "2027-01-15" || !s.has("adm") || !s.has("jw") {
		t.Fatalf("студент после переноса: %+v", s)
	}
	if b := doneBlock(s); b != "Не хватает: отметка проверки" {
		t.Fatalf("«Готово» после переноса: %q", b)
	}
}

// Закрытая заметка подачи: в базе зашифрована, видят только подача (свой студент), директор и администратор,
// каждое открытие и изменение — в журнале, из дома не открывается, без ключа — понятный отказ.
func TestApplyNote(t *testing.T) {
	dir, emp, _, sid := appsSetup(t)
	apply, docs := emp["apply"], emp["docs"]
	path := fmt.Sprintf("/api/students/%d/apply-note", sid)
	const secret = "портал: student-portal / пароль Port-Pass-777"

	if c := student(apply, sid); c["note_ok"] != true || c["note_set"] != false {
		t.Fatalf("заметка в карточке: %v %v", c["note_ok"], c["note_set"])
	}
	apply.ok("PUT", path, map[string]any{"note": secret})
	var enc string
	db.QueryRow(`SELECT apply_note FROM students WHERE id=?`, sid).Scan(&enc)
	if !strings.HasPrefix(enc, notePrefix) || strings.Contains(enc, "Port-Pass-777") {
		t.Fatalf("заметка в базе не зашифрована: %q", enc)
	}
	// заметку не переложить другому студенту: она привязана к своему
	if _, err := noteOpen(sid+1, enc); err == nil {
		t.Fatal("заметка открылась как чужая")
	}
	// в карточке самой заметки нет — только по кнопке
	b, _ := json.Marshal(student(apply, sid))
	if strings.Contains(string(b), "Port-Pass-777") || !strings.Contains(string(b), `"note_set":true`) {
		t.Fatalf("карточка: %s", b)
	}
	for i := 0; i < 2; i++ {
		if m := apply.ok("GET", path, nil); m["note"] != secret {
			t.Fatalf("заметка: %v", m)
		}
	}
	if m := dir.ok("GET", path, nil); m["note"] != secret {
		t.Fatalf("директор: %v", m)
	}
	docs.no("GET", path, nil)
	docs.no("PUT", path, map[string]any{"note": "взлом"})
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE student_id=? AND action='Посмотрел закрытую заметку подачи' AND ok=1`, sid).Scan(&n)
	if n != 3 {
		t.Fatalf("открытий заметки в журнале %d, ждали 3 (каждое)", n)
	}
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE student_id=? AND action='Изменил закрытую заметку подачи' AND ok=1 AND detail NOT LIKE '%Port-Pass%'`, sid).Scan(&n)
	if n != 1 {
		t.Fatalf("изменение заметки в журнале %d", n)
	}
	db.QueryRow(`SELECT COUNT(*) FROM history WHERE student_id=? AND action LIKE '%Port-Pass%'`, sid).Scan(&n)
	if n != 0 {
		t.Fatal("содержимое заметки попало в историю")
	}
	apply.no("PUT", path, map[string]any{"note": strings.Repeat("я", maxApplyNote+1)})

	// без ключа шифрования — понятный отказ, заметка не теряется
	key := fileKey
	fileKey = nil
	if e := apply.no("PUT", path, map[string]any{"note": "новая"}); !strings.Contains(e, "Ключ шифрования не загружен") {
		t.Fatalf("без ключа: %q", e)
	}
	if e := apply.no("GET", path, nil); !strings.Contains(e, "Ключ шифрования не загружен") {
		t.Fatalf("без ключа: %q", e)
	}
	fileKey = key
	if m := apply.ok("GET", path, nil); m["note"] != secret {
		t.Fatalf("заметка после возврата ключа: %v", m)
	}

	// из дома заметка не открывается даже директору
	if !netOfficeOnly(path) {
		t.Fatal("заметка не в списке «только в офисе»")
	}
	inet := httptest.NewServer(teachNetHandler())
	defer inet.Close()
	home := newClient(t, inet)
	req, _ := http.NewRequest("POST", inet.URL+"/api/login", strings.NewReader(`{"login":"director","password":"Dir-test-2026x"}`))
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", "application/json")
	res, err := home.h.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("директор не вошёл из дома: %d", res.StatusCode)
	}
	if st, _, _ := home.do("GET", path, nil); st != 403 {
		t.Fatalf("заметка открылась из дома: %d", st)
	}
	// очистить заметку
	apply.ok("PUT", path, map[string]any{"note": ""})
	if c := student(apply, sid); c["note_set"] != false {
		t.Fatal("заметка не очистилась")
	}
}
