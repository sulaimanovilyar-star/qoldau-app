package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type client struct {
	t   *testing.T
	srv *httptest.Server
	h   *http.Client
}

func newClient(t *testing.T, srv *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t, srv, &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any) (int, map[string]any, []any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, rd)
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", "application/json")
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	var a []any
	if json.Unmarshal(raw, &m) != nil {
		json.Unmarshal(raw, &a)
	}
	return res.StatusCode, m, a
}

// ok — запрос должен пройти
func (c *client) ok(method, path string, body any) map[string]any {
	c.t.Helper()
	code, m, _ := c.do(method, path, body)
	if code != 200 {
		c.t.Fatalf("%s %s → %d %v", method, path, code, m)
	}
	return m
}

func (c *client) list(path string) []any {
	c.t.Helper()
	code, m, a := c.do("GET", path, nil)
	if code != 200 {
		c.t.Fatalf("GET %s → %d %v", path, code, m)
	}
	return a
}

// no — запрос должен быть отклонён
func (c *client) no(method, path string, body any) string {
	c.t.Helper()
	code, m, _ := c.do(method, path, body)
	if code == 200 {
		c.t.Fatalf("%s %s должен был не пройти, а прошёл: %v", method, path, m)
	}
	if m != nil {
		if e, ok := m["error"].(string); ok {
			return e
		}
	}
	return ""
}

func (c *client) upload(sid int64, slot, name string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("slot", slot)
	fw, _ := w.CreateFormFile("file", name)
	fw.Write(data)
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

func (c *client) mustUpload(sid int64, slot string) {
	c.t.Helper()
	if code, m := c.upload(sid, slot, slot+".pdf", []byte("%PDF-1.4 test "+slot)); code != 200 {
		c.t.Fatalf("загрузка %s → %d %v", slot, code, m)
	}
}

func setupServer(t *testing.T) *httptest.Server {
	dir := t.TempDir()
	baseDir = dir
	dataDir = filepath.Join(dir, "data")
	filesDir = filepath.Join(dataDir, "files")
	mustInit()
	resetLimiters()
	crmStaffOpen = true // проверки CRM — в рабочем виде для отдела продаж; закрытую CRM проверяет TestCRMOnlyAdmin
	srv := httptest.NewServer(securityHeaders(lanOnly(hostCheck(routes()))))
	t.Cleanup(func() { srv.Close(); db.Close() })
	return srv
}

func student(c *client, id int64) map[string]any {
	return c.ok("GET", fmt.Sprintf("/api/students/%d", id), nil)
}

func stu(m map[string]any) map[string]any { return m["student"].(map[string]any) }

func TestFullChain(t *testing.T) {
	srv := setupServer(t)
	anon := newClient(t, srv)

	// --- первый запуск ---
	st := anon.ok("GET", "/api/state", nil)
	if st["setup"] != true {
		t.Fatal("ожидали режим первого запуска")
	}
	anon.no("POST", "/api/setup", map[string]string{"password": "123"}) // короткий пароль
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Ерлан", "password": "Dir-test-2026x"})
	anon.no("POST", "/api/setup", map[string]string{"password": "hacker123"}) // второй раз нельзя

	// --- регистрация сотрудников ---
	roles := []string{"docs", "apply", "visa", "travel", "study"}
	logins := []string{"bota", "aruzhan", "dulat", "eldar", "nursultan"}
	emp := map[string]*client{}
	for i, l := range logins {
		c := newClient(t, srv)
		c.ok("POST", "/api/register", map[string]string{"name": "Сотрудник " + l, "login": l, "password": "pass" + l})
		msg := c.no("POST", "/api/login", map[string]string{"login": l, "password": "pass" + l})
		if !strings.Contains(msg, "не подтверждена") {
			t.Fatalf("ожидали сообщение о подтверждении, получили %q", msg)
		}
		emp[roles[i]] = c
	}
	anon.no("POST", "/api/register", map[string]string{"name": "X", "login": "bota", "password": "123456"})    // занят / короткое имя
	anon.no("POST", "/api/register", map[string]string{"name": "Чужой", "login": "a b", "password": "123456"}) // пробел
	anon.ok("POST", "/api/register", map[string]string{"name": "Чужой", "login": "stranger", "password": "Chuzhoi-2026"})

	users := dir.list("/api/users")
	ids := map[string]int64{}
	for _, x := range users {
		u := x.(map[string]any)
		ids[u["login"].(string)] = int64(u["id"].(float64))
	}
	// подтверждение без должности не проходит
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", ids["bota"]), map[string]any{"active": true})
	for i, l := range logins {
		// пароль для входа ставит при одобрении директор (администратора нет) — пароль из заявки не нужен
		dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids[l]), map[string]any{"role": roles[i], "active": true, "password": "pass" + l})
		emp[roles[i]].ok("POST", "/api/login", map[string]string{"login": strings.ToUpper(l), "password": "pass" + l})
	}
	// чужую заявку удаляем; учётку директора удалить нельзя (удаление сотрудника — TestDirectorDeletesAccount)
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", ids["stranger"]), nil)
	dir.no("DELETE", fmt.Sprintf("/api/users/%d", ids["director"]), nil)

	docs, apply, visa, travel, study := emp["docs"], emp["apply"], emp["visa"], emp["travel"], emp["study"]

	// --- права: сотрудник не видит директорские разделы ---
	for _, p := range []string{"/api/users", "/api/payroll", "/api/summary", "/api/settings", "/api/time/day"} {
		docs.no("GET", p, nil)
	}
	apply.no("POST", "/api/students", map[string]any{"name": "X"}) // студентов добавляет только сбор документов

	// в meta у сотрудника нет имён коллег, только должности
	meta := docs.ok("GET", "/api/meta", nil)
	for _, x := range meta["users"].([]any) {
		u := x.(map[string]any)
		if _, has := u["name"]; has {
			t.Fatal("сотрудник не должен видеть имена коллег")
		}
	}

	// --- сбор документов ---
	r := docs.ok("POST", "/api/students", map[string]any{"name": "Айдана Сериккызы", "phone": "+77000000013", "university": "Пекинский ун-т", "kandas": true})
	sid := int64(r["id"].(float64))
	s := student(docs, sid)
	// пакет по списку отдела сбора (18.12.2026): 10 обязательных; прописка кандаса — необязательная
	if req := s["required"].([]any); len(req) != 10 {
		t.Fatalf("ожидали 10 обязательных документов, получили %d", len(req))
	}
	docs.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	for i := 0; i <= 13; i++ {
		docs.mustUpload(sid, fmt.Sprintf("b%d", i))
	}
	msg := docs.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	if !strings.Contains(msg, "1") {
		t.Fatalf("ожидали «не хватает 1» (анкета CV), получили %q", msg)
	}
	// «ещё учится в школе» → нужна ещё справка из школы и табель
	docs.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"school": true})
	docs.mustUpload(sid, "b17")
	if msg := docs.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil); !strings.Contains(msg, "1") {
		t.Fatalf("школьнику ожидали «не хватает 1» (справка из школы), получили %q", msg)
	}
	docs.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"school": false, "kandas": false})
	// загрузка чужого слота запрещена, пустой файл запрещён
	if code, _ := docs.upload(sid, "jw", "jw.pdf", []byte("x")); code == 200 {
		t.Fatal("сбор документов не должен загружать JW202")
	}
	if code, _ := docs.upload(sid, "b0", "e.pdf", nil); code == 200 {
		t.Fatal("пустой файл не должен загружаться")
	}
	if code, _ := docs.upload(sid, "zzz", "e.pdf", []byte("x")); code == 200 {
		t.Fatal("неизвестный слот не должен загружаться")
	}
	docs.mustUpload(sid, "b0") // вторая версия паспорта
	s = student(docs, sid)
	vers := 0
	for _, x := range s["docs"].([]any) {
		if x.(map[string]any)["slot"] == "b0" {
			vers++
		}
	}
	if vers != 2 {
		t.Fatalf("ожидали 2 версии паспорта, получили %d", vers)
	}
	r = docs.ok("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	if r["to"] != "Подача в вузы" {
		t.Fatalf("ожидали передачу «Подача в вузы», получили %v", r["to"])
	}
	// после передачи: сбор документов видит в «Собранных», но не может нажать «Готово»
	if len(docs.list("/api/students?scope=mine")) != 0 {
		t.Fatal("у сбора документов студент должен уйти из «Мои»")
	}
	col := docs.list("/api/students?scope=collected")
	if len(col) != 1 {
		t.Fatal("студент должен быть в «Собранных»")
	}
	if _, has := col[0].(map[string]any)["stage"]; has {
		t.Fatal("в «Собранных» не должно быть этапа")
	}
	docs.mustUpload(sid, "b3") // новая версия после передачи — можно
	docs.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	// другие сотрудники не видят чужого студента
	visa.no("GET", fmt.Sprintf("/api/students/%d", sid), nil)
	travel.no("GET", fmt.Sprintf("/api/students/%d", sid), nil)

	// --- подача в вузы ---
	if len(apply.list("/api/students")) != 1 {
		t.Fatal("студент должен прийти в «Подачу в вузы»")
	}
	apply.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	apply.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 1})
	apply.no("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 2}) // без галочек
	for _, k := range []string{"a0", "a1", "a2", "a3"} {
		apply.ok("POST", fmt.Sprintf("/api/students/%d/check", sid), map[string]any{"key": k, "value": true})
	}
	apply.no("POST", fmt.Sprintf("/api/students/%d/check", sid), map[string]any{"key": "e0", "value": true}) // чужой чек-лист
	apply.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 2})
	apply.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 3})
	apply.no("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"inv_reg": "31.12.2026"})
	apply.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"inv_reg": "2020-01-10", "inv_univ": "Пекинский ун-т", "inv_no": "JW202 № 1", "inv_arr": "2027-02-28"})
	s = student(apply, sid)
	if stu(s)["deadline"] != "2020-01-10" {
		t.Fatal("дедлайн подачи должен браться из даты регистрации")
	}
	checkOverdue()
	checkOverdue()                                                                           // повтор не должен дублировать
	apply.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"name": "Взлом"}) // поле не её — игнорируется
	if stu(student(apply, sid))["name"] != "Айдана Сериккызы" {
		t.Fatal("подача в вузы не должна менять имя студента")
	}
	// заявка в вуз (apps.go): пришло приглашение — вуз выбран сам; приглашение и JW202 — к заявке
	app := apply.ok("POST", fmt.Sprintf("/api/students/%d/apps", sid), map[string]any{"univ": "Пекинский ун-т", "status": "invited", "inv_no": "JW202 № 1", "inv_reg": "2020-01-10", "inv_arr": "2027-02-28"})
	aid := num(app["id"])
	if code, _ := apply.upload(sid, "adm", "adm.pdf", []byte("%PDF-1.4 adm")); code == 200 {
		t.Fatal("приглашение без заявки в вуз загрузилось")
	}
	apply.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil) // у выбранного вуза нет приглашения и JW202
	apply.mustUploadApp(sid, "adm", aid)
	apply.mustUploadApp(sid, "jw", aid)
	apply.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil) // нет отметки проверки
	apply.ok("POST", fmt.Sprintf("/api/students/%d/check", sid), map[string]any{"key": "achk", "value": true})
	apply.ok("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)

	// --- виза: возврат ---
	visa.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 1})
	visa.no("POST", fmt.Sprintf("/api/students/%d/return", sid), map[string]string{"reason": "  "})
	r = visa.ok("POST", fmt.Sprintf("/api/students/%d/return", sid), map[string]string{"reason": "JW202 нечитаемый"})
	if r["to"] != "Подача в вузы" {
		t.Fatalf("возврат должен идти в «Подачу в вузы», а идёт %v", r["to"])
	}
	visa.no("POST", fmt.Sprintf("/api/students/%d/return", sid), map[string]string{"reason": "ещё раз"}) // уже ждёт
	visa.no("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 2})                  // пока ждём ответа
	rets := apply.list("/api/returns")
	if len(rets) != 1 {
		t.Fatal("подача в вузы должна видеть запрос на возврат")
	}
	rid := int64(rets[0].(map[string]any)["id"].(float64))
	apply.ok("GET", fmt.Sprintf("/api/students/%d", sid), nil)        // видит студента, пока решает
	visa.no("POST", fmt.Sprintf("/api/returns/%d/approve", rid), nil) // сам себе не одобряет
	apply.ok("POST", fmt.Sprintf("/api/returns/%d/approve", rid), nil)
	s = student(apply, sid)
	if stu(s)["stage"].(float64) != 1 || stu(s)["sub"].(float64) != 1 {
		t.Fatalf("после возврата ожидали этап 1 колонка 1, получили %v/%v", stu(s)["stage"], stu(s)["sub"])
	}
	visa.no("GET", fmt.Sprintf("/api/students/%d", sid), nil)
	// подача снова доводит до конца (документы и галочки сохранились)
	apply.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 3})
	apply.ok("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)

	// --- виза до конца ---
	visa.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	for sub := 1; sub <= 4; sub++ {
		visa.ok("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": sub})
	}
	visa.no("POST", fmt.Sprintf("/api/students/%d/sub", sid), map[string]int{"sub": 5})
	visa.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil) // нет визы
	visa.mustUpload(sid, "v4")
	visa.ok("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)

	// --- вылет: билеты и вылет ведёт тот же визовый отдел («Виза и вылет»), студент остаётся у того же сотрудника ---
	travel = visa
	g := travel.ok("POST", "/api/groups", map[string]any{"name": "Пекин 28.02", "flight_date": "2027-02-28", "add": []int64{sid}})
	gid := int64(g["id"].(float64))
	groups := travel.list("/api/groups")
	if len(groups) != 1 || len(groups[0].(map[string]any)["members"].([]any)) != 1 {
		t.Fatal("студент должен попасть в группу")
	}
	docs.no("PATCH", fmt.Sprintf("/api/groups/%d", gid), map[string]any{"name": "x"})
	travel.mustUpload(sid, "tk")
	travel.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	for _, k := range []string{"e0", "e1", "e2", "e3"} {
		travel.ok("POST", fmt.Sprintf("/api/students/%d/check", sid), map[string]any{"key": k, "value": true})
	}
	travel.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"flight": "CZ 6014"})
	r = travel.ok("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	if r["to"] != "Контроль учащихся" {
		t.Fatalf("ожидали «Контроль учащихся», получили %v", r["to"])
	}

	// --- учится ---
	study.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	study.ok("POST", fmt.Sprintf("/api/students/%d/graduate", sid), map[string]any{"value": 1})
	if len(study.list("/api/students")) != 0 {
		t.Fatal("окончивший должен уйти в архив")
	}
	arch := dir.list("/api/students?scope=archive")
	if len(arch) != 1 {
		t.Fatal("в архиве должен быть 1 студент")
	}

	// --- история видна директору, не сотруднику ---
	s = dir.ok("GET", fmt.Sprintf("/api/students/%d", sid), nil)
	if len(s["history"].([]any)) < 10 {
		t.Fatal("история слишком короткая")
	}
	if _, has := student(docs, sid)["history"]; has {
		t.Fatal("сотрудник не должен видеть историю")
	}

	// --- файл: скачивает владелец/директор, чужой нет ---
	var docID int64
	for _, x := range s["docs"].([]any) {
		d := x.(map[string]any)
		if d["slot"] == "tk" {
			docID = int64(d["id"].(float64))
		}
	}
	code, _, _ := dir.do("GET", fmt.Sprintf("/api/docs/%d", docID), nil)
	if code != 200 {
		t.Fatal("директор должен скачать файл")
	}
	visa.no("GET", fmt.Sprintf("/api/docs/%d", docID), nil)

	// --- директор добавляет старого студента сразу на этап визы ---
	r = dir.ok("POST", "/api/students", map[string]any{"name": "Старый студент", "stage": 2})
	sid2 := int64(r["id"].(float64))
	if len(visa.list("/api/students")) != 1 {
		t.Fatal("старый студент должен попасть в визовый отдел")
	}
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid2), map[string]any{"stage": 0, "sub": 0, "owner_id": ids["bota"]})
	if len(docs.list("/api/students")) != 1 {
		t.Fatal("после перевода студент должен быть у сбора документов")
	}
	dir.ok("DELETE", fmt.Sprintf("/api/students/%d", sid2), nil)
	if _, err := os.Stat(filepath.Join(filesDir, fmt.Sprint(sid))); err != nil {
		t.Fatal("файлы первого студента должны остаться")
	}

	// --- учёт времени ---
	docs.ok("POST", "/api/time/ping", nil)
	docs.ok("POST", "/api/time/away", map[string]string{"kind": "wc"})
	docs.no("POST", "/api/time/away", map[string]string{"kind": "sleep"})
	st2 := docs.ok("POST", "/api/time/back", nil)
	if st2["came"] == "" {
		t.Fatal("приход должен отметиться")
	}
	docs.ok("POST", "/api/time/out", nil)
	docs.ok("GET", "/api/time/me", nil)
	stats := docs.ok("GET", "/api/me/stats", nil)
	if _, has := stats["salary"]; has {
		t.Fatal("сотрудник не должен видеть зарплату")
	}
	pay := dir.ok("GET", "/api/payroll", nil)
	var applyPay map[string]any
	for _, x := range pay["rows"].([]any) {
		p := x.(map[string]any)
		if p["role"] == "apply" {
			applyPay = p
		}
	}
	if applyPay == nil || applyPay["counts"].(map[string]any)["overdue"].(float64) != 1 {
		t.Fatalf("у подачи в вузы должна быть ровно 1 просрочка: %v", applyPay)
	}
	// смотрим только на просрочку: опоздание зависит от того, в котором часу запущен тест
	var overdueFine float64
	overdueWarn := false
	for _, x := range applyPay["violations"].([]any) {
		if v := x.(map[string]any); v["kind"] == "overdue" {
			overdueFine += v["amount"].(float64)
			overdueWarn = overdueWarn || v["warning"] == true
		}
	}
	if overdueFine != 0 || !overdueWarn || applyPay["warnings"].(float64) != 1 {
		t.Fatalf("первая просрочка должна быть предупреждением без снятия: %v", applyPay)
	}
	dir.ok("GET", "/api/time/day", nil)
	dir.ok("GET", "/api/summary", nil)

	// --- резервная копия ---
	dir.ok("POST", "/api/backup", nil)
	ents, _ := os.ReadDir(filepath.Join(baseDir, "backups", "db"))
	if len(ents) != 1 {
		t.Fatal("должна появиться копия базы")
	}
	if _, err := os.Stat(filepath.Join(baseDir, "backups", "files", fmt.Sprint(sid))); err != nil {
		t.Fatal("должны скопироваться файлы")
	}

	// --- настройки ---
	dir.no("POST", "/api/settings", map[string]string{"work_start": "25:99"})
	dir.ok("POST", "/api/settings", map[string]string{"dl_visa": "21", "overtime_coef": "1,5"})

	// --- безопасность ---
	req, _ := http.NewRequest("POST", srv.URL+"/api/logout", nil)
	res, _ := dir.h.Do(req) // logout без заголовка допустим, но изменяющий запрос без заголовка — нет
	res.Body.Close()
	req, _ = http.NewRequest("POST", srv.URL+"/api/students", strings.NewReader(`{"name":"csrf"}`))
	res, _ = docs.h.Do(req)
	if res.StatusCode != 403 {
		t.Fatalf("запрос без заголовка должен отклоняться, получили %d", res.StatusCode)
	}
	res.Body.Close()
	// неверный пароль 5 раз → блокировка
	bad := newClient(t, srv)
	for i := 0; i < 5; i++ {
		bad.no("POST", "/api/login", map[string]string{"login": "eldar", "password": "wrong"})
	}
	msg = bad.no("POST", "/api/login", map[string]string{"login": "eldar", "password": "passeldar"})
	if !strings.Contains(msg, "Слишком много") {
		t.Fatalf("ожидали блокировку, получили %q", msg)
	}
	// отключённый сотрудник выкидывается
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["nursultan"]), map[string]any{"active": false})
	study.no("GET", "/api/students", nil)
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", ids["director"]), map[string]any{"active": false})
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", ids["director"]), map[string]any{"role": "docs"})
}

func TestLanOnly(t *testing.T) {
	cfg.AllowOnlyLAN = true
	h := lanOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	for ip, want := range map[string]int{"192.168.1.5:1": 200, "10.0.0.2:1": 200, "127.0.0.1:1": 200, "8.8.8.8:1": 403, "[2001:db8::1]:1": 403} {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = ip
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: ожидали %d, получили %d", ip, want, rec.Code)
		}
	}
}

func TestWorkdays(t *testing.T) {
	// пятница + 1 рабочий день = понедельник
	fri, _ := parseDay("2026-12-11")
	if got := addWorkdays(fri, 1).Format(dayLayout); got != "2026-12-14" {
		t.Fatalf("получили %s", got)
	}
	if got := addWorkdays(fri, 6).Format(dayLayout); got != "2026-12-21" {
		t.Fatalf("получили %s", got)
	}
}

func TestReassign(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	// студент на визе, а визового сотрудника ещё нет → без ответственного
	r := dir.ok("POST", "/api/students", map[string]any{"name": "Сирота", "stage": 2})
	sid := int64(r["id"].(float64))
	if stu(student(dir, sid))["owner_id"] != nil {
		t.Fatal("ответственного быть не должно")
	}
	sum := dir.ok("GET", "/api/summary", nil)
	if sum["unassigned"].(float64) != 1 {
		t.Fatal("сводка должна показать студента без ответственного")
	}
	// регистрируется визовый сотрудник → после подтверждения получает студента
	v := newClient(t, srv)
	v.ok("POST", "/api/register", map[string]string{"name": "Виза Один", "login": "visa1", "password": "Viza-pass-111"})
	var vid int64
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["login"] == "visa1" {
			vid = int64(u["id"].(float64))
		}
	}
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", vid), map[string]any{"role": "visa", "active": true, "password": "Viza-pass-111"})
	v.ok("POST", "/api/login", map[string]string{"login": "visa1", "password": "Viza-pass-111"})
	if len(v.list("/api/students")) != 1 {
		t.Fatal("новый визовый сотрудник должен получить студента без ответственного")
	}
	// второй визовый сотрудник, первый уволился → студент переходит ко второму
	r = dir.ok("POST", "/api/users", map[string]any{"login": "visa2", "name": "Виза Два", "role": "visa", "password": "Viza-pass-222"})
	v2id := int64(r["id"].(float64))
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", vid), map[string]any{"active": false})
	if got := stu(student(dir, sid))["owner_id"]; got == nil || int64(got.(float64)) != v2id {
		t.Fatalf("студент должен перейти ко второму визовому сотруднику, а у %v", got)
	}
	v.no("GET", "/api/students", nil) // уволенный не входит
}

func TestNoSalaryLeak(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	dir.ok("POST", "/api/users", map[string]any{"login": "e1", "name": "Сотрудник", "role": "docs", "password": "Secret-pass-1"})
	e := newClient(t, srv)
	e.ok("POST", "/api/login", map[string]string{"login": "e1", "password": "Secret-pass-1"})
	for _, p := range []string{"/api/state", "/api/meta", "/api/me/stats", "/api/time/me"} {
		code, m, _ := e.do("GET", p, nil)
		b, _ := json.Marshal(m)
		if code != 200 || strings.Contains(string(b), "280000") || strings.Contains(string(b), "70000") || strings.Contains(string(b), "salary") {
			t.Fatalf("%s раскрывает зарплату: %s", p, b)
		}
	}
}
