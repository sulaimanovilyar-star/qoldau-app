package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// multipart-запрос (перенос из Бугмашины)
func (c *client) form(path string, fields map[string]string, files map[string][]byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	for k, b := range files {
		fw, _ := w.CreateFormFile(k, k+".csv")
		fw.Write(b)
	}
	w.Close()
	req, _ := http.NewRequest("POST", c.srv.URL+path, &buf)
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

// dest — как браузер помечает запрос: empty — запрос из окна программы (просмотр PDF), document — переход по ссылке
func (c *client) raw(path, dest string) (int, []byte) {
	c.t.Helper()
	req, _ := http.NewRequest("GET", c.srv.URL+path, nil)
	if dest != "" {
		req.Header.Set("Sec-Fetch-Dest", dest)
	}
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func userID(t *testing.T, dir *client, role string) int64 {
	t.Helper()
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["role"] == role {
			return num(u["id"])
		}
	}
	t.Fatalf("нет сотрудника %s", role)
	return 0
}

func libIDs(c *client, q string) map[int64]map[string]any {
	out := map[int64]map[string]any{}
	for _, x := range c.ok("GET", "/api/doclib?"+q, nil)["rows"].([]any) {
		d := x.(map[string]any)
		out[num(d["id"])] = d
	}
	return out
}

func TestDocLibAccess(t *testing.T) {
	dir, emp := setupTeam(t)
	docs, apply, visa := emp["docs"], emp["apply"], emp["visa"]
	a := num(docs.ok("POST", "/api/students", map[string]any{"name": "Студент А"})["id"])
	b := num(docs.ok("POST", "/api/students", map[string]any{"name": "Студент Б"})["id"])
	_, m := docs.upload(a, "b0", "pass.pdf", []byte("%PDF-1.4 паспорт А"))
	docA := num(m["id"])
	_, m = docs.upload(b, "b0", "pass.pdf", []byte("%PDF-1.4 паспорт Б"))
	docB := num(m["id"])

	// Б уходит в «Подачу в вузы» к другому сотруднику; А — к визовому отделу
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", b), map[string]any{"stage": 1, "sub": 0, "owner_id": userID(t, dir, "apply")})
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", a), map[string]any{"stage": 2, "sub": 0, "owner_id": userID(t, dir, "visa")})

	if got := libIDs(apply, ""); len(got) != 1 || got[docB] == nil {
		t.Fatalf("подача должна видеть только документ Б: %v", got)
	}
	if got := libIDs(visa, ""); len(got) != 1 || got[docA] == nil {
		t.Fatalf("виза должна видеть только документ А: %v", got)
	}
	if got := libIDs(emp["travel"], ""); len(got) != 0 {
		t.Fatalf("у вылета нет студентов, а видит документы: %v", got)
	}
	// чужой документ: ни карточки, ни файла, ни действий
	apply.no("GET", fmt.Sprintf("/api/doclib/%d", docA), nil)
	apply.no("POST", fmt.Sprintf("/api/doclib/%d/note", docA), map[string]any{"text": "x"})
	apply.no("POST", fmt.Sprintf("/api/doclib/%d/status", docA), map[string]any{"status": "accepted"})
	if code, _ := apply.raw(fmt.Sprintf("/api/docs/%d", docA), "empty"); code == 200 {
		t.Fatal("сотрудник открыл файл чужого студента")
	}
	if code, b := visa.raw(fmt.Sprintf("/api/docs/%d", docA), "empty"); code != 200 || string(b) != "%PDF-1.4 паспорт А" {
		t.Fatalf("свой документ внутри программы должен открываться: %d", code)
	}
	// скачивание наружу: только директор
	if code, _ := visa.raw(fmt.Sprintf("/api/students/%d/docs.zip", a), ""); code == 200 {
		t.Fatal("сотрудник скачал архив документов")
	}
	if code, _ := visa.raw(fmt.Sprintf("/api/docs/%d?dl=1", docA), "document"); code == 200 {
		t.Fatal("сотрудник скачал PDF по прямой ссылке")
	}
	visa.no("POST", fmt.Sprintf("/api/doclib/%d/move", docA), map[string]any{"student_id": 0, "slot": "b0"})
	visa.no("DELETE", fmt.Sprintf("/api/doclib/%d", docA), nil)
	if code, _ := visa.form("/api/doclib/import", nil, map[string][]byte{"file": []byte("id,storage_path\n1,a/b.pdf\n")}); code != 403 {
		t.Fatalf("сотрудник запустил перенос: %d", code)
	}
	// журнал и пакеты — тоже только свои
	for _, x := range apply.ok("GET", "/api/doclib/log", nil)["rows"].([]any) {
		if num(x.(map[string]any)["doc_id"]) != docB {
			t.Fatalf("в журнале подачи чужой документ: %v", x)
		}
	}
	pk := apply.ok("GET", "/api/doclib/packs", nil)["rows"].([]any)
	if len(pk) != 1 || num(pk[0].(map[string]any)["id"]) != b {
		t.Fatalf("пакеты подачи: %v", pk)
	}
	// сбор документов видит обоих собранных студентов (как в карточке)
	if got := libIDs(docs, ""); len(got) != 2 {
		t.Fatalf("сбор документов должен видеть собранных: %v", got)
	}
	// список видимых студентов совпадает с правилом canSee
	for _, role := range []string{"docs", "apply", "visa", "travel"} {
		u, _ := loadUser(userID(t, dir, role))
		vis := visibleStudents(u)
		for _, id := range []int64{a, b} {
			s, _ := loadStudent(id)
			if vis[id] != canSee(u, s) {
				t.Errorf("%s: студент %d видимость %v, canSee %v", role, id, vis[id], canSee(u, s))
			}
		}
	}
	// директор видит всё и может скачать архив
	if got := libIDs(dir, ""); len(got) != 2 {
		t.Fatalf("директор: %v", got)
	}
	code, body := dir.raw(fmt.Sprintf("/api/students/%d/docs.zip", a), "")
	if code != 200 {
		t.Fatalf("архив директора: %d %s", code, body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 1 || !strings.Contains(zr.File[0].Name, "Паспорт") {
		t.Fatalf("архив: %v %v", err, zr)
	}
	rc, _ := zr.File[0].Open()
	plain, _ := io.ReadAll(rc)
	if string(plain) != "%PDF-1.4 паспорт А" {
		t.Fatalf("в архиве должен быть расшифрованный файл: %q", plain)
	}
}

func TestDocLibStatusAndDates(t *testing.T) {
	dir, emp := setupTeam(t)
	docs, apply := emp["docs"], emp["apply"]
	sid := num(docs.ok("POST", "/api/students", map[string]any{"name": "Проверка Статуса"})["id"])
	_, m := docs.upload(sid, "b0", "pass.pdf", []byte("%PDF-1.4 x"))
	id := num(m["id"])
	p := func(action string) string { return fmt.Sprintf("/api/doclib/%d/%s", id, action) }

	// свой документ сотрудник не принимает, но может отправить на проверку
	if e := docs.no("POST", p("status"), map[string]any{"status": "accepted"}); !strings.Contains(e, "другой") {
		t.Fatalf("свой документ принят: %q", e)
	}
	docs.ok("POST", p("status"), map[string]any{"status": "review"})
	// «нужно исправить» без причины — нельзя
	dir.no("POST", p("status"), map[string]any{"status": "needs_fix"})
	dir.no("POST", p("status"), map[string]any{"status": "lost"})

	// передали в подачу: теперь проверяет сотрудник подачи, сбор уже не меняет статус
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": 1, "sub": 0, "owner_id": userID(t, dir, "apply")})
	docs.no("POST", p("status"), map[string]any{"status": "review"})
	apply.ok("POST", p("status"), map[string]any{"status": "needs_fix", "note": "размыто"})
	d := apply.ok("GET", fmt.Sprintf("/api/doclib/%d", id), nil)["doc"].(map[string]any)
	if d["status"] != "needs_fix" || d["checked"] != "Сотрудник apply" || d["status_note"] != "размыто" {
		t.Fatalf("статус: %v", d)
	}
	// сбор видит, что нужно исправить, и грузит новую версию — она снова «Загружен»
	if got := libIDs(docs, "status=needs_fix"); got[id] == nil {
		t.Fatalf("сбор должен видеть «нужно исправить»: %v", got)
	}
	_, m = docs.upload(sid, "b0", "pass2.pdf", []byte("%PDF-1.4 y"))
	id2 := num(m["id"])
	cur := libIDs(docs, "")
	if cur[id] != nil || cur[id2] == nil || cur[id2]["status"] != "" {
		t.Fatalf("в списке должна быть только новая версия со статусом «Загружен»: %v", cur)
	}
	if all := libIDs(docs, "all=1"); all[id] == nil || all[id2] == nil {
		t.Fatalf("все версии: %v", all)
	}
	apply.ok("POST", fmt.Sprintf("/api/doclib/%d/status", id2), map[string]any{"status": "accepted"})

	// сроки: паспорт, которому осталось меньше 1,5 лет, — «истекает»
	soon := now().AddDate(1, 0, 0).Format(dayLayout)
	docs.ok("POST", fmt.Sprintf("/api/doclib/%d/dates", id2), map[string]any{"expires": soon})
	if got := libIDs(dir, "exp=soon"); got[id2] == nil {
		t.Fatalf("паспорт должен истекать: %v", got)
	}
	dir.no("POST", fmt.Sprintf("/api/doclib/%d/dates", id2), map[string]any{"issued": "2026-13-01"})
	dir.no("POST", fmt.Sprintf("/api/doclib/%d/dates", id2), map[string]any{"issued": "2026-05-01", "expires": "2026-01-01"})
	// справка о несудимости «не старше 6 месяцев»: срок считается от даты выдачи
	_, m = dir.upload(sid, "b5", "police.pdf", []byte("%PDF-1.4 z"))
	pol := num(m["id"])
	dir.ok("POST", fmt.Sprintf("/api/doclib/%d/dates", pol), map[string]any{"issued": now().AddDate(0, -7, 0).Format(dayLayout)})
	if got := libIDs(dir, "q=просрочен"); got[pol] == nil || got[pol]["exp"] != "expired" {
		t.Fatalf("справка старше 6 месяцев должна быть просрочена: %v", got)
	}

	// пакет: паспорт принят, остальное не загружено
	for _, x := range dir.ok("GET", "/api/doclib/packs", nil)["rows"].([]any) {
		r := x.(map[string]any)
		if num(r["id"]) == sid && (num(r["accepted"]) != 1 || num(r["have"]) != 2 || r["ready"] == true || num(r["expired"]) != 1) {
			t.Fatalf("пакет: %v", r)
		}
	}
	// журнал документа и история студента
	docs.ok("POST", fmt.Sprintf("/api/doclib/%d/note", id2), map[string]any{"text": "оригинал у мамы"})
	docs.no("POST", fmt.Sprintf("/api/doclib/%d/note", id2), map[string]any{"text": "  "})
	log := dir.ok("GET", fmt.Sprintf("/api/doclib/log?doc=%d", id2), nil)["rows"].([]any)
	acts := []string{}
	for _, x := range log {
		acts = append(acts, x.(map[string]any)["action"].(string))
	}
	if j := strings.Join(acts, ","); !strings.Contains(j, "оставил комментарий") || !strings.Contains(j, "изменил статус") || !strings.Contains(j, "загрузил") {
		t.Fatalf("журнал документа: %v", acts)
	}
	h := student(dir, sid)["history"].([]any)
	found := false
	for _, x := range h {
		if strings.Contains(x.(map[string]any)["text"].(string), "«Нужно исправить»: размыто") {
			found = true
		}
	}
	if !found {
		t.Fatalf("смена статуса не попала в историю студента: %v", h)
	}
	// общий журнал действий
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Изменил статус документа' AND student_id=?`, sid).Scan(&n)
	if n < 2 {
		t.Fatalf("смена статуса не записана в журнал действий: %d", n)
	}
}

func TestDocQueryAndGuess(t *testing.T) {
	f := &libFilter{Q: "Паспорт просрочен Иванов"}
	parseDocQuery(f)
	if f.Slot != "b0" || f.Exp != "expired" || f.Q != "иванов" {
		t.Fatalf("поиск: %+v", f)
	}
	f = &libFilter{Q: "нужно исправить без студента"}
	parseDocQuery(f)
	if f.Status != "needs_fix" || f.Owner != "none" || f.Q != "" {
		t.Fatalf("поиск: %+v", f)
	}
	for name, want := range map[string]string{
		"Загранпаспорт_Иванов.pdf":    "b0",
		"udostoverenie lichnosti.jpg": "b1",
		"Справка о несудимости.pdf":   "b5",
		"мед справка 086.pdf":         "b4",
		"JW202 Ivanov.pdf":            "jw",
		"Admission Notice.pdf":        "adm",
		"Договор №15.pdf":             "contract",
		"чек kaspi.png":               "receipt",
		"IMG_2024.jpg":                "",
	} {
		if got := guessSlot(name); got != want {
			t.Errorf("%s: %q, ждали %q", name, got, want)
		}
	}
	today, _ := parseDay("2026-12-11")
	eq(t, "просрочен", expiryState("b4", "2026-12-10", today), "expired")
	eq(t, "паспорт: 1 год — истекает", expiryState("b0", "2027-12-11", today), "soon")
	eq(t, "справка: 1 год — действует", expiryState("b4", "2027-12-11", today), "ok")
	eq(t, "несудимость от выдачи", effExpiry("b5", "2026-01-15", ""), "2026-07-15")
}

// выгрузка таблицы documents из Supabase (CSV)
func bmDocsCSV(rows [][]string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "title", "category", "storage_path", "filename", "mime_type", "uploaded_by_name", "created_at", "client_name", "client_id", "doc_status", "status_comment", "expires_at", "notes", "tasks"})
	w.WriteAll(rows)
	return buf.Bytes()
}

func TestDocLibImport(t *testing.T) {
	dir, emp := setupTeam(t)
	docs := emp["docs"]
	sid := num(docs.ok("POST", "/api/students", map[string]any{"name": "Иванов Иван"})["id"])
	_, m := docs.upload(sid, "b0", "new-pass.pdf", []byte("%PDF-1.4 паспорт из Qoldau"))
	qoldauPass := num(m["id"])
	db.Exec(`UPDATE docs SET uploaded_at='2026-11-01 10:00:00' WHERE id=?`, qoldauPass)

	// «флешка»: файлы хранилища в папках по типам
	usb := t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(usb, "documents", filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	put("passport_intl/11.pdf", "%PDF-1.4 старый паспорт Иванова")
	put("jw202/22.pdf", "%PDF-1.4 JW202 Иванова")
	put("other/33.pdf", "%PDF-1.4 договор Петрова")
	put("contract/44.docx", "PK договор шаблон")
	put("passport_intl/55.pdf", "%PDF-1.4 старый паспорт Иванова") // тот же файл ещё раз
	csvData := bmDocsCSV([][]string{
		{"u11", "", "passport_intl", "passport_intl/11.pdf", "pass.pdf", "application/pdf", "Асель", "2026-08-06 10:00:00+00", "иванов  иван", "", "accepted", "", "2027-01-01", `[{"id":"n1","author":"Асель","text":"оригинал в офисе","at":"2026-08-07T10:00:00Z"}]`, `[{"id":"t1","text":"сделать перевод","status":"open","assigned_name":"Мария","due_date":"2026-09-01"}]`},
		{"u22", "JW202", "jw202", "jw202/22.pdf", "jw.pdf", "application/pdf", "Асель", "2026-09-01T10:00:00Z", "Иванов Иван", "", "review", "", "", "[]", "[]"},
		{"u33", "Договор Петрова", "other", "other/33.pdf", "Договор Петров.pdf", "application/pdf", "", "2026-09-02T10:00:00Z", "Петров Пётр", "", "uploaded", "", "", "", ""},
		{"u44", "", "contract", "contract/44.docx", "шаблон.docx", "", "", "2026-09-03T10:00:00Z", "", "", "", "", "", "", ""},
		{"u55", "", "passport_intl", "passport_intl/55.pdf", "pass-copy.pdf", "application/pdf", "", "2026-09-04T10:00:00Z", "Иванов Иван", "", "", "", "", "", ""},
		{"u66", "", "photo", "photo/66.jpg", "photo.jpg", "image/jpeg", "", "2026-09-05T10:00:00Z", "Иванов Иван", "", "", "", "", "", ""}, // файла нет на флешке
	})
	audit := []byte(`[{"id":"a1","actor_name":"Директор Бугмашины","action":"doc_status","document_id":"u11","metadata":{"from":"uploaded","to":"accepted"},"created_at":"2026-08-08T10:00:00Z"},
		{"id":"a2","actor_name":"Асель","action":"doc_status","document_id":"zzz","metadata":{},"created_at":"2026-08-08T10:00:00Z"}]`)
	files := map[string][]byte{"file": csvData, "audit": audit}

	// предпросмотр ничего не пишет
	code, rep := dir.form("/api/doclib/import", map[string]string{"dir": usb}, files)
	if code != 200 {
		t.Fatalf("предпросмотр: %d %v", code, rep)
	}
	if num(rep["total"]) != 6 || num(rep["new"]) != 5 || num(rep["no_file"]) != 1 || num(rep["matched"]) != 3 || num(rep["no_student"]) != 2 || num(rep["unviewable"]) != 1 {
		t.Fatalf("предпросмотр: %v", rep)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM docs`).Scan(&n)
	if n != 1 {
		t.Fatalf("предпросмотр записал документы: %d", n)
	}
	// без папки — перенос не начинается
	if code, _ := dir.form("/api/doclib/import", map[string]string{"commit": "1"}, files); code != 400 {
		t.Fatalf("перенос без файлов: %d", code)
	}
	if code, _ := dir.form("/api/doclib/import", map[string]string{"dir": "relative\\path"}, files); code != 400 {
		t.Fatalf("относительный путь: %d", code)
	}
	code, rep = dir.form("/api/doclib/import", map[string]string{"dir": usb, "commit": "1"}, files)
	if code != 200 || rep["done"] != true || num(rep["imported"]) != 4 || num(rep["dups"]) != 1 || num(rep["log_added"]) != 1 {
		t.Fatalf("перенос: %d %v", code, rep)
	}
	// повтор не создаёт дублей
	code, rep = dir.form("/api/doclib/import", map[string]string{"dir": usb, "commit": "1"}, files)
	if code != 200 || num(rep["imported"]) != 0 || num(rep["already"]) != 5 {
		t.Fatalf("повтор: %d %v", code, rep)
	}
	db.QueryRow(`SELECT COUNT(*) FROM docs`).Scan(&n)
	if n != 5 {
		t.Fatalf("после повтора документов %d, ждали 5", n)
	}
	// файлы на диске зашифрованы
	var path string
	db.QueryRow(`SELECT path FROM docs WHERE ext_id='u11'`).Scan(&path)
	raw, _ := os.ReadFile(filepath.Join(filesDir, filepath.FromSlash(path)))
	if !bytes.HasPrefix(raw, []byte(encMagic)) || bytes.Contains(raw, []byte("паспорт")) {
		t.Fatal("перенесённый файл лежит на диске незашифрованным")
	}
	// старый паспорт из Бугмашины стал версией 1, загруженный в Qoldau — версией 2 (актуальной)
	var v1, v2 int
	db.QueryRow(`SELECT version FROM docs WHERE ext_id='u11'`).Scan(&v1)
	db.QueryRow(`SELECT version FROM docs WHERE id=?`, qoldauPass).Scan(&v2)
	if v1 != 1 || v2 != 2 {
		t.Fatalf("версии: Бугмашина %d, Qoldau %d", v1, v2)
	}
	// статус, кто проверил (из журнала Бугмашины), комментарии и задачи
	var st, checked, by string
	db.QueryRow(`SELECT status,checked_name,src_by FROM docs WHERE ext_id='u11'`).Scan(&st, &checked, &by)
	if st != "accepted" || checked != "Директор Бугмашины" || by != "Асель" {
		t.Fatalf("статус %q, проверил %q, загрузил %q", st, checked, by)
	}
	var notes int
	db.QueryRow(`SELECT COUNT(*) FROM doc_log WHERE action='note'`).Scan(&notes)
	if notes != 2 {
		t.Fatalf("комментарии и задачи: %d", notes)
	}
	// «Прочее» с договором в имени разложилось как договор; без студента — у директора
	var slot string
	var owner int64
	var docPetrov int64
	db.QueryRow(`SELECT id,slot,student_id FROM docs WHERE ext_id='u33'`).Scan(&docPetrov, &slot, &owner)
	if slot != "contract" || owner != 0 {
		t.Fatalf("договор Петрова: тип %q, студент %d", slot, owner)
	}
	if got := libIDs(docs, ""); got[docPetrov] != nil {
		t.Fatal("сотрудник видит документ без студента")
	}
	docs.no("GET", fmt.Sprintf("/api/doclib/%d", docPetrov), nil)
	if code, _ := docs.raw(fmt.Sprintf("/api/docs/%d", docPetrov), "empty"); code == 200 {
		t.Fatal("сотрудник открыл документ без студента")
	}
	if got := libIDs(dir, "owner=none"); len(got) != 2 || got[docPetrov] == nil {
		t.Fatalf("документы без студента у директора: %v", got)
	}
	if code, b := dir.raw(fmt.Sprintf("/api/docs/%d", docPetrov), ""); code != 200 || string(b) != "%PDF-1.4 договор Петрова" {
		t.Fatalf("директор открывает документ без студента: %d %q", code, b)
	}

	// директор закрепляет документ за студентом: файл переезжает в папку студента, сотрудник его видит
	dir.ok("POST", fmt.Sprintf("/api/doclib/%d/move", docPetrov), map[string]any{"student_id": sid, "slot": "contract", "title": "Договор"})
	db.QueryRow(`SELECT path FROM docs WHERE id=?`, docPetrov).Scan(&path)
	if !strings.HasPrefix(path, fmt.Sprintf("%d/", sid)) {
		t.Fatalf("файл не переехал в папку студента: %s", path)
	}
	if code, b := docs.raw(fmt.Sprintf("/api/docs/%d", docPetrov), "empty"); code != 200 || string(b) != "%PDF-1.4 договор Петрова" {
		t.Fatalf("после закрепления сотрудник не открывает документ: %d", code)
	}
	if got := libIDs(docs, "q=договор"); got[docPetrov] == nil {
		t.Fatalf("поиск «договор»: %v", got)
	}
	dir.no("POST", fmt.Sprintf("/api/doclib/%d/move", docPetrov), map[string]any{"student_id": sid, "slot": "nope"})
	dir.no("POST", fmt.Sprintf("/api/doclib/%d/move", docPetrov), map[string]any{"student_id": 999999, "slot": "contract"})

	// удаление — только директор; запись в журнале остаётся
	var tmpl int64
	db.QueryRow(`SELECT id FROM docs WHERE ext_id='u44'`).Scan(&tmpl)
	dir.ok("DELETE", fmt.Sprintf("/api/doclib/%d", tmpl), nil)
	db.QueryRow(`SELECT COUNT(*) FROM doc_log WHERE doc_id=? AND action='delete'`, tmpl).Scan(&n)
	if n != 1 {
		t.Fatal("удаление не записано в журнал документа")
	}
}
