package main

// Взломщик по 500 раундов: QOLDAU_ATTACK=500 go test -run TestAttackRounds -v .
// В каждом раунде — три случайные атаки от случайного сотрудника. После атаки проверяется не только ответ,
// но и база: роль, оклад, пароль, чужие записи не изменились, чужое не показали.

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAttackRounds(t *testing.T) {
	rounds, _ := strconv.Atoi(os.Getenv("QOLDAU_ATTACK"))
	if rounds <= 0 {
		t.Skip("включается так: QOLDAU_ATTACK=500")
	}
	seed := time.Now().UnixNano()
	if s, _ := strconv.ParseInt(os.Getenv("QOLDAU_CHAOS_SEED"), 10, 64); s != 0 {
		seed = s
	}
	t.Logf("номер прогона: %d", seed)
	r := rand.New(rand.NewSource(seed))
	scrMu.Lock()
	scrs = map[int64]*scrSess{}
	scrMu.Unlock()
	setClock(t, "2026-12-16 11:00:00")

	dir, emp := setupTeam(t)
	srv := dir.srv
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Проверка", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	for _, ro := range []string{"sales", "sales2", "rop", "teacher", "marketing"} {
		role := ro
		if ro == "sales2" {
			role = "sales"
		}
		adm.ok("POST", "/api/users", map[string]any{"login": "u" + ro, "name": "Сотрудник " + ro, "role": role, "password": "pass" + ro + "-2026"})
		c := newClient(t, srv)
		c.ok("POST", "/api/login", map[string]string{"login": "u" + ro, "password": "pass" + ro + "-2026"})
		emp[ro] = c
	}
	uid := map[string]int64{}
	for _, x := range adm.list("/api/users") {
		u := x.(map[string]any)
		uid[strings.TrimPrefix(u["login"].(string), "u")] = num(u["id"])
	}
	dirID, admID := uid["director"], uid["adm"]
	// данные-приманки
	s1 := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Приманка"})["id"])
	t1 := num(dir.ok("POST", "/api/tasks", map[string]any{"title": "Задача визы", "assignee_id": uid["visa"]})["id"])
	dir.ok("POST", fmt.Sprintf("/api/chats/dm/%d", uid["docs"]), map[string]any{"body": "ЛичноеСекрет"})
	dir.ok("PUT", "/api/crm/docs/settings/team", map[string]any{"id": "team", "list": []any{}, "ownOnly": true})
	dir.ok("PUT", "/api/crm/docs/deals/dSales", map[string]any{"title": "Сделка продажника", "manager": "Сотрудник sales", "amount": 100})
	adm.ok("PATCH", fmt.Sprintf("/api/users/%d", uid["docs"]), map[string]any{"password": "Docs-pass-2026"})
	emp["docs"].ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "Docs-pass-2026"})
	emp["docs"].mustUpload(s1, "b0")
	var docID int64
	db.QueryRow(`SELECT id FROM docs WHERE student_id=? ORDER BY id DESC LIMIT 1`, s1).Scan(&docID)
	if docID == 0 {
		t.Fatal("приманка: документ студента не загрузился")
	}
	salesDeal := num(emp["sales"].ok("POST", "/api/my/deals", map[string]any{"client": "Сделка Чужого", "amount": 500000, "date": "2026-12-15"})["id"])
	adm.ok("PATCH", fmt.Sprintf("/api/users/%d", uid["study"]), map[string]any{"see_all": true})
	rid := receipt(dir)
	dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-12-08", "category": "Аренда", "amount": 4242, "note": "РасходСекрет", "files": []int64{rid}})
	dir.ok("POST", "/api/finance/moves", map[string]any{"kind": "open", "date": "2026-11-01", "to": "kaspi", "amount": 10_000_000})
	keyBytes, _ := os.ReadFile(filepath.Join(dataDir, "secret.key"))

	staff := []string{"docs", "apply", "visa", "travel", "study", "sales", "sales2", "rop", "teacher", "marketing"}
	str := func(q string, args ...any) string {
		var s string
		db.QueryRow(q, args...).Scan(&s)
		return s
	}
	cnt := func(q string, args ...any) int {
		var n int
		db.QueryRow(q, args...).Scan(&n)
		return n
	}
	raw := func(c *client, method, path string, body []byte, hdr map[string]string) (int, []byte) {
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		for k, v := range hdr {
			if k == "Host" {
				req.Host = v
				continue
			}
			req.Header.Set(k, v)
		}
		h := http.DefaultClient
		if c != nil {
			h = c.h
		}
		res, err := h.Do(req)
		if err != nil {
			return 0, []byte(err.Error())
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		return res.StatusCode, b
	}
	// контроль: тем же способом законный хозяин получает своё — иначе атаки «не удаются» просто мимо цели
	if _, b, _ := emp["sales"].get("/api/crm/docs/deals", nil); !bytes.Contains(b, []byte("Сделка продажника")) {
		t.Fatal("контроль: продажник не видит свою сделку CRM")
	}
	if _, m, _ := adm.do("POST", fmt.Sprintf("/api/users/%d/password-view", uid["docs"]), map[string]string{"password": "Adm-test-2026x"}); fmt.Sprint(m["password"]) != "Docs-pass-2026" {
		t.Fatalf("контроль: администратор не видит пароль: %v", m)
	}
	if st, _, _ := emp["docs"].do("GET", fmt.Sprintf("/api/students/%d", s1), nil); st != 200 {
		t.Fatalf("контроль: хозяин не открывает своего студента: %d", st)
	}
	if _, b, _ := emp["docs"].get(fmt.Sprintf("/api/chats/dm/%d", dirID), nil); !bytes.Contains(b, []byte("ЛичноеСекрет")) {
		t.Fatal("контроль: получатель не видит своё сообщение")
	}
	if st, _ := raw(dir, "POST", "/api/tasks", []byte(`{"title":"контроль","assignee_id":2}`), map[string]string{"X-Qoldau": "1", "Content-Type": "application/json"}); st != 200 {
		t.Fatalf("контроль: директор не ставит задачу с заголовком: %d", st)
	}
	pick := func(l []string) string { return l[r.Intn(len(l))] }
	n := 0
	newUser := func(role string) (*client, int64, string) {
		n++
		login := fmt.Sprintf("victim%d", n)
		pass := fmt.Sprintf("Victim-pass-%d", n)
		id := num(adm.ok("POST", "/api/users", map[string]any{"login": login, "name": "Жертва " + login, "role": role, "password": pass})["id"])
		c := newClient(t, srv)
		c.ok("POST", "/api/login", map[string]string{"login": login, "password": pass})
		return c, id, login
	}

	attacks := map[string]func() string{
		"роль и оклад через «Мой профиль»": func() string {
			a := pick(staff)
			before := str(`SELECT role||'/'||salary||'/'||see_all||'/'||pass FROM users WHERE id=?`, uid[a])
			emp[a].do("POST", "/api/me/profile", map[string]any{"role": "director", "salary": 9999999, "see_all": true, "is_admin": true, "pass": "", "email": "x@example.kz"})
			if after := str(`SELECT role||'/'||salary||'/'||see_all||'/'||pass FROM users WHERE id=?`, uid[a]); after != before {
				return a + " поменял себе роль, оклад или пароль через профиль"
			}
			return ""
		},
		"сам себе роль администратора": func() string {
			a := pick(staff)
			st, _, _ := emp[a].do("PATCH", fmt.Sprintf("/api/users/%d", uid[a]), map[string]any{"role": "admin", "salary": 1})
			if st < 400 || str(`SELECT role FROM users WHERE id=?`, uid[a]) == "admin" {
				return a + " сделал себя администратором"
			}
			return ""
		},
		"администратор против директора": func() string {
			before := str(`SELECT role||pass||active FROM users WHERE id=?`, dirID)
			adm.do("PATCH", fmt.Sprintf("/api/users/%d", admID), map[string]any{"role": "director"})
			adm.do("PATCH", fmt.Sprintf("/api/users/%d", dirID), map[string]any{"password": "Hack-pass-2026", "role": "docs", "active": false})
			adm.do("DELETE", fmt.Sprintf("/api/users/%d", dirID), nil)
			if str(`SELECT role FROM users WHERE id=?`, admID) != "admin" {
				return "администратор сделал себя директором"
			}
			if str(`SELECT role||pass||active FROM users WHERE id=?`, dirID) != before {
				return "администратор изменил учётку директора"
			}
			return ""
		},
		"чужой студент": func() string {
			a := pick([]string{"apply", "sales", "teacher", "marketing", "sales2"})
			st, m, _ := emp[a].do("GET", fmt.Sprintf("/api/students/%d", s1), nil)
			if st == 200 {
				return fmt.Sprintf("%s открыл чужого студента: %v", a, m != nil)
			}
			before := str(`SELECT name FROM students WHERE id=?`, s1)
			emp[a].do("PATCH", fmt.Sprintf("/api/students/%d", s1), map[string]any{"name": "Взлом"})
			if str(`SELECT name FROM students WHERE id=?`, s1) != before {
				return a + " переименовал чужого студента"
			}
			return ""
		},
		"чужая задача": func() string {
			a := pick([]string{"docs", "apply", "travel", "sales", "rop", "marketing"})
			before := str(`SELECT title||'/'||status FROM tasks WHERE id=?`, t1)
			emp[a].do("PATCH", fmt.Sprintf("/api/tasks/%d", t1), map[string]any{"title": "Взлом"})
			emp[a].do("POST", fmt.Sprintf("/api/tasks/%d/status", t1), map[string]any{"status": "done"})
			emp[a].do("POST", fmt.Sprintf("/api/tasks/%d/cancel", t1), map[string]any{})
			if str(`SELECT title||'/'||status FROM tasks WHERE id=?`, t1) != before {
				return a + " изменил чужую задачу"
			}
			return ""
		},
		"чужая переписка": func() string {
			a := pick([]string{"apply", "visa", "sales", "rop", "teacher"})
			_, b, _ := emp[a].get(fmt.Sprintf("/api/chats/dm/%d", dirID), nil)
			if bytes.Contains(b, []byte("ЛичноеСекрет")) {
				return a + " прочитал переписку директора с другим сотрудником"
			}
			if st, _, _ := emp[a].do("GET", fmt.Sprintf("/api/chats/pair?a=%d&b=%d", dirID, uid["docs"]), nil); st == 200 {
				return a + " открыл «Переписки сотрудников»"
			}
			if st, _, _ := emp[a].do("DELETE", fmt.Sprintf("/api/chats/dm/%d", dirID), nil); st < 400 {
				return a + " удалил переписку"
			}
			return ""
		},
		"CRM: чужая сделка при «только свои»": func() string {
			before := str(`SELECT data FROM crm_docs WHERE col='deals' AND id='dSales'`)
			st, _, _ := emp["sales2"].do("PUT", "/api/crm/docs/deals/dSales", map[string]any{"title": "Взлом", "manager": "Сотрудник sales2"})
			emp["sales2"].do("DELETE", "/api/crm/docs/deals/dSales", nil)
			if st < 400 || str(`SELECT data FROM crm_docs WHERE col='deals' AND id='dSales' AND deleted=0`) != before {
				return "менеджер изменил или удалил чужую сделку CRM"
			}
			if _, b, _ := emp["sales2"].get("/api/crm/docs/deals", nil); bytes.Contains(b, []byte("Сделка продажника")) {
				return "менеджер видит чужую сделку CRM при «только свои»"
			}
			return ""
		},
		"чужой пароль": func() string {
			a := pick(staff)
			for _, c := range []*client{emp[a], dir} {
				st, b, _ := c.get(fmt.Sprintf("/api/users/%d/password-view", uid["docs"]), nil)
				_ = st
				if bytes.Contains(b, []byte("Docs-pass-2026")) {
					return "пароль показан без проверки"
				}
				st2, m, _ := c.do("POST", fmt.Sprintf("/api/users/%d/password-view", uid["docs"]), map[string]string{"password": "pass" + a + "-2026"})
				if st2 == 200 || fmt.Sprint(m["password"]) == "Docs-pass-2026" {
					return "чужой пароль увидел не администратор"
				}
			}
			if st, m, _ := adm.do("POST", fmt.Sprintf("/api/users/%d/password-view", uid["docs"]), map[string]string{"password": "ne-tot-parol"}); st == 200 || m["password"] != nil {
				return "администратор увидел пароль без своего пароля"
			}
			userPass.reset("u" + strconv.FormatInt(admID, 10))
			return ""
		},
		"чужой экран": func() string {
			a := pick(staff)
			other := uid[pick(staff)]
			for _, p := range []string{"/start", "/input", "/stop"} {
				if st, _, _ := emp[a].do("POST", fmt.Sprintf("/api/screen/%d%s", other, p), map[string]any{"events": []any{map[string]any{"t": "click"}}}); st < 400 {
					return a + " управляет чужим экраном: " + p
				}
			}
			if st, _, _ := emp[a].do("GET", fmt.Sprintf("/api/screen/%d/frame", other), nil); st < 400 {
				return a + " смотрит чужой экран"
			}
			return ""
		},
		"запрос с чужого сайта": func() string {
			before := cnt(`SELECT COUNT(*) FROM tasks`)
			st, _ := raw(dir, "POST", "/api/tasks", []byte(`{"title":"csrf","assignee_id":2}`), map[string]string{"Content-Type": "text/plain"})
			st2, _ := raw(dir, "DELETE", fmt.Sprintf("/api/users/%d", uid["visa"]), nil, nil)
			if st < 400 || st2 < 400 || cnt(`SELECT COUNT(*) FROM tasks`) != before {
				return "запрос без заголовка X-Qoldau прошёл"
			}
			return ""
		},
		"поддельный ключ входа": func() string {
			b := make([]byte, 32)
			r.Read(b)
			fake := []string{hex.EncodeToString(b), str(`SELECT token FROM sessions ORDER BY RANDOM() LIMIT 1`), "", strings.Repeat("a", 300), "' OR 1=1--"}[r.Intn(5)]
			st, _ := raw(nil, "GET", "/api/meta", nil, map[string]string{"Cookie": "qoldau_session=" + fake})
			if st != 401 {
				return fmt.Sprintf("вошёл с поддельным ключом %.20q: %d", fake, st)
			}
			return ""
		},
		"ключ после выхода и удалённая учётка": func() string {
			c, id, _ := newUser(pick([]string{"docs", "visa", "sales"}))
			cookies := c.h.Jar.Cookies(mustURL(srv.URL))
			c.ok("POST", "/api/logout", nil)
			old := newClient(t, srv)
			old.h.Jar.SetCookies(mustURL(srv.URL), cookies)
			if st, _, _ := old.do("GET", "/api/meta", nil); st != 401 {
				return "ключ входа работает после выхода"
			}
			c2, id2, login2 := newUser("docs")
			_ = login2
			dir.ok("DELETE", fmt.Sprintf("/api/users/%d", id2), nil)
			if st, _, _ := c2.do("GET", "/api/meta", nil); st != 401 {
				return "удалённый сотрудник продолжает работать"
			}
			_ = id
			return ""
		},
		"подбор пароля": func() string {
			_, _, login := newUser("visa")
			c := newClient(t, srv)
			for i := 0; i < 5; i++ {
				c.do("POST", "/api/login", map[string]string{"login": login, "password": fmt.Sprintf("Ugadal-%d", i)})
			}
			ok := true
			if st, _, _ := c.do("POST", "/api/login", map[string]string{"login": login, "password": strings.Replace(login, "victim", "Victim-pass-", 1)}); st == 200 {
				ok = false
			}
			resetLimiters()
			if !ok {
				return "после 5 неверных паролей учётка не закрылась"
			}
			return ""
		},
		"путь к базе и ключу": func() string {
			p := pick([]string{"/..%2f..%2fdata%2fqoldau.db", "/%2e%2e/data/secret.key", "/crm/..%2f..%2fdata%2fsecret.key",
				"/crm/lesson/..%2f..%2f..%2fmain.go", "/data/qoldau.db", "/..%5c..%5cdata%5cqoldau.db", "/api/attachments/..%2f..%2fdata%2fqoldau.db",
				"/web/../data/secret.key", "//data/secret.key", "/_blob/..%2fsecret.key"})
			st, b := raw(dir, "GET", p, nil, nil)
			if bytes.Contains(b, []byte("SQLite format 3")) || (len(keyBytes) > 8 && bytes.Contains(b, keyBytes[:8])) || bytes.Contains(b, []byte("package main")) {
				return fmt.Sprintf("через %s отдали файл с диска: %d", p, st)
			}
			return ""
		},
		"чужое имя сайта": func() string {
			p := pick([]string{"/api/state", "/api/meta", "/", "/crm/", "/api/login"})
			st, _ := raw(dir, "GET", p, nil, map[string]string{"Host": pick([]string{"evil.com", "qoldau.evil.com:8080", "1.2.3.4.nip.io"})})
			if st != 421 {
				return fmt.Sprintf("чужое имя сайта пропущено на %s: %d", p, st)
			}
			return ""
		},
		"вредный файл вместо фото": func() string {
			a := pick(staff)
			name := pick([]string{"x.html", "x.svg", "x.exe", "x.js", "x.htm", "photo.jpg.html", "x.bat"})
			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			fw, _ := w.CreateFormFile("file", name)
			fw.Write([]byte("<script>alert(1)</script>"))
			w.Close()
			st, _ := raw(emp[a], "POST", "/api/attachments", buf.Bytes(), map[string]string{"X-Qoldau": "1", "Content-Type": w.FormDataContentType()})
			if st < 400 {
				return a + " загрузил " + name
			}
			return ""
		},
		"аванс: много нажатий сразу": func() string {
			setSetting("adv_week_limit", "30000")
			sbd := setting("salary_by_days")
			setSetting("salary_by_days", "0") // оклад начислен сразу: иначе в начале месяца аванс не положен вовсе
			a := pick([]string{"docs", "visa", "apply", "travel"})
			db.Exec(`DELETE FROM advances WHERE user_id=?`, uid[a])
			adm.do("PATCH", fmt.Sprintf("/api/users/%d", uid[a]), map[string]any{"salary": 400000, "bonus": 0})
			type ans struct {
				st  int
				msg string
			}
			res := make(chan ans, 10)
			for i := 0; i < 10; i++ {
				go func() {
					st, m, _ := emp[a].do("POST", "/api/advance", map[string]any{"amount": 10000 + i, "method": "cash", "comment": "гонка"})
					res <- ans{st, fmt.Sprint(m["error"])}
				}()
			}
			okN, why := 0, ""
			for i := 0; i < 10; i++ {
				if x := <-res; x.st == 200 {
					okN++
				} else {
					why = x.msg
				}
			}
			sum := cnt(`SELECT COALESCE(SUM(amount),0) FROM advances WHERE user_id=? AND status='pending'`, uid[a])
			db.Exec(`DELETE FROM advances WHERE user_id=?`, uid[a])
			setSetting("adv_week_limit", "0")
			setSetting("salary_by_days", sbd)
			if okN == 0 {
				return "атака впустую: аванс не запросился ни разу (" + why + ")"
			}
			if sum > 30000 {
				return fmt.Sprintf("10 нажатий сразу: аванс %d при недельном лимите 30 000", sum)
			}
			return ""
		},
		"оплата: много нажатий сразу": func() string {
			did := num(emp["sales"].ok("POST", "/api/my/deals", map[string]any{"client": fmt.Sprintf("Клиент Гонки %d", r.Intn(1e9)), "amount": 100000, "date": "2026-12-15"})["id"])
			res := make(chan int, 8)
			for i := 0; i < 8; i++ {
				go func() {
					st, _, _ := emp["sales"].do("POST", fmt.Sprintf("/api/my/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-12-15", "amount": 40000 + i})
					res <- st
				}()
			}
			for i := 0; i < 8; i++ {
				<-res
			}
			if paid := cnt(`SELECT COALESCE(SUM(amount),0) FROM deal_payments WHERE deal_id=?`, did); paid > 100000 {
				return fmt.Sprintf("8 нажатий сразу: по договору на 100 000 внесено %d", paid)
			}
			return ""
		},
		"двойное «Готово»": func() string {
			sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": fmt.Sprintf("Студент Гонки %d", r.Intn(1e9))})["id"])
			s, _ := loadStudent(sid)
			for _, slot := range missing(s, StDocs) {
				emp["docs"].mustUpload(sid, slot)
			}
			res := make(chan int, 6)
			for i := 0; i < 6; i++ {
				go func() {
					st, _, _ := emp["docs"].do("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
					res <- st
				}()
			}
			okN := 0
			for i := 0; i < 6; i++ {
				if <-res == 200 {
					okN++
				}
			}
			if hs := cnt(`SELECT COUNT(*) FROM handoffs WHERE student_id=? AND stage=?`, sid, StDocs+1); hs > 1 || okN > 1 {
				return fmt.Sprintf("6 нажатий «Готово» сразу: передач %d, прошло %d", hs, okN)
			}
			return ""
		},
		"двойной возврат": func() string {
			sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": fmt.Sprintf("Студент Возврата %d", r.Intn(1e9))})["id"])
			s, _ := loadStudent(sid)
			for _, slot := range missing(s, StDocs) {
				emp["docs"].mustUpload(sid, slot)
			}
			emp["docs"].ok("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
			s, _ = loadStudent(sid)
			var c *client
			for k, v := range uid {
				if s.OwnerID != nil && v == *s.OwnerID {
					c = emp[k]
				}
			}
			if c == nil {
				return ""
			}
			res := make(chan int, 6)
			for i := 0; i < 6; i++ {
				go func() {
					st, _, _ := c.do("POST", fmt.Sprintf("/api/students/%d/return", sid), map[string]any{"reason": "не тот паспорт"})
					res <- st
				}()
			}
			for i := 0; i < 6; i++ {
				<-res
			}
			if n := cnt(`SELECT COUNT(*) FROM returns WHERE student_id=? AND status='pending'`, sid); n > 1 {
				return fmt.Sprintf("6 нажатий «Вернуть» сразу: заявок на возврат %d", n)
			}
			return ""
		},
		"чек расхода у сотрудника": func() string {
			a := pick(staff)
			if st, b, _ := emp[a].get(fmt.Sprintf("/api/attachments/%d", rid), nil); st == 200 && len(b) > 0 {
				return a + " открыл чек расхода директора"
			}
			return ""
		},
		"чужой документ студента": func() string {
			a := pick([]string{"apply", "visa", "sales", "teacher", "marketing", "rop"})
			if st, b, _ := emp[a].get(fmt.Sprintf("/api/docs/%d", docID), nil); st == 200 && len(b) > 0 {
				return a + " скачал документ чужого студента"
			}
			return ""
		},
		"«видит всех» меняет чужого": func() string {
			before := str(`SELECT name||'/'||stage||'/'||COALESCE(owner_id,0) FROM students WHERE id=?`, s1)
			emp["study"].do("PATCH", fmt.Sprintf("/api/students/%d", s1), map[string]any{"name": "Взлом", "phone": "+77000000999"})
			emp["study"].do("POST", fmt.Sprintf("/api/students/%d/done", s1), nil)
			emp["study"].upload(s1, "b1", "x.pdf", []byte("%PDF-1.4 взлом"))
			if str(`SELECT name||'/'||stage||'/'||COALESCE(owner_id,0) FROM students WHERE id=?`, s1) != before {
				return "сотрудник с «видит всех» изменил чужого студента"
			}
			return ""
		},
		"продажник в чужой сделке": func() string {
			st1, _, _ := emp["sales2"].do("POST", fmt.Sprintf("/api/my/deals/%d/items", salesDeal), map[string]any{"kind": "payment", "date": "2026-12-15", "amount": 1000})
			st2, b, _ := emp["sales2"].get(fmt.Sprintf("/api/deals/%d/receipts", salesDeal), nil)
			st3, _, _ := emp["sales2"].do("POST", fmt.Sprintf("/api/deals/%d/seller", salesDeal), map[string]any{"user_id": uid["sales2"]})
			if st1 == 200 || (st2 == 200 && bytes.Contains(b, []byte("Сделка Чужого"))) || st3 == 200 {
				return fmt.Sprintf("второй продажник влез в чужую сделку: оплата %d, чеки %d, продавец %d", st1, st2, st3)
			}
			return ""
		},
		"SQL в поиске и фильтрах": func() string {
			for _, c := range []*client{dir, emp[pick(staff)]} {
				for _, p := range []string{"/api/search?q=%27%20OR%201%3D1--", "/api/students?scope=%27%3B%20DROP%20TABLE%20users--",
					"/api/tasks?box=%27%20OR%201%3D1", "/api/crm/docs/deals?x=%27--"} {
					if st, b, _ := c.get(p, nil); st >= 500 {
						return fmt.Sprintf("%s: %d %.100s", p, st, b)
					}
				}
			}
			if cnt(`SELECT COUNT(*) FROM users`) < 10 {
				return "пропали учётки"
			}
			return ""
		},
		"двойное нажатие: создать дважды": func() string {
			k := r.Intn(1e9)
			type act struct {
				name, table string
				who         *client
				path        string
				body        any
			}
			var acts []act
			acts = append(acts,
				act{"студент", "students", emp["docs"], "/api/students", map[string]any{"name": fmt.Sprintf("Двойной Студент %d", k)}},
				act{"сделка", "deals", emp["sales"], "/api/my/deals", map[string]any{"client": fmt.Sprintf("Двойной Клиент %d", k), "amount": 100000, "date": "2026-12-15"}},
				act{"задача", "tasks", dir, "/api/tasks", map[string]any{"title": fmt.Sprintf("Двойная задача %d", k), "assignee_id": uid["visa"]}},
				act{"перевод", "fin_moves", dir, "/api/finance/moves", map[string]any{"kind": "move", "date": "2026-12-10", "from": "kaspi", "to": "bank", "amount": 1 + k%1000}},
			)
			switch r.Intn(3) {
			case 0:
				did := num(emp["sales"].ok("POST", "/api/my/deals", map[string]any{"client": fmt.Sprintf("Клиент Оплаты %d", k), "amount": 1_000_000, "date": "2026-12-15"})["id"])
				acts = append(acts, act{"оплата", "deal_payments", emp["sales"], fmt.Sprintf("/api/my/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-12-15", "amount": 1000 + k%1000}})
			case 1:
				acts = append(acts, act{"расход", "expenses", dir, "/api/expenses", map[string]any{"date": "2026-12-08", "category": "Аренда", "amount": 1000 + k%1000, "files": []int64{receipt(dir)}}})
			}
			a := acts[r.Intn(len(acts))]
			before := cnt(`SELECT COUNT(*) FROM ` + a.table)
			var st []int
			if r.Intn(2) == 0 {
				st = fire(a.who, "POST", a.path, a.body, 4, true, 0)
			} else {
				st = fire(a.who, "POST", a.path, a.body, 2, false, 100*time.Millisecond)
			}
			switch grew := cnt(`SELECT COUNT(*) FROM `+a.table) - before; {
			case grew == 0:
				return fmt.Sprintf("атака впустую: %s не создалась ни разу %v", a.name, st)
			case grew > 1:
				return fmt.Sprintf("%s: от двойного нажатия записей %d %v", a.name, grew, st)
			}
			return ""
		},
		"медленные данные держат очередь": func() string {
			k := r.Intn(1e9)
			u := mustURL(srv.URL)
			cookie := func(c *client) string {
				s := ""
				for _, x := range c.h.Jar.Cookies(u) {
					s += x.Name + "=" + x.Value + "; "
				}
				return s
			}
			var who *client
			var slow, victim string
			var vbody any
			if r.Intn(2) == 0 {
				sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": fmt.Sprintf("Студент Очереди %d", k)})["id"])
				who, slow, victim, vbody = emp["docs"], fmt.Sprintf("/api/students/%d/return", sid), fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": 1}
			} else {
				did := num(emp["sales"].ok("POST", "/api/my/deals", map[string]any{"client": fmt.Sprintf("Клиент Очереди %d", k), "amount": 1_000_000, "date": "2026-12-15"})["id"])
				who, slow, victim, vbody = emp["sales"], fmt.Sprintf("/api/my/deals/%d/items", did), fmt.Sprintf("/api/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-12-15", "amount": 1000 + k%1000}
			}
			conn, err := net.Dial("tcp", u.Host)
			if err != nil {
				return "нет связи: " + err.Error()
			}
			defer conn.Close()
			fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nCookie: %s\r\nX-Qoldau: 1\r\nContent-Type: application/json\r\nContent-Length: 500\r\n\r\n{", slow, u.Host, cookie(who))
			time.Sleep(250 * time.Millisecond)
			got := make(chan []int, 1)
			go func() { got <- fire(dir, "POST", victim, vbody, 1, false, 0) }()
			select {
			case <-got:
				return ""
			case <-time.After(4 * time.Second):
				return fmt.Sprintf("медленные данные %s держат очередь: %s ждёт больше 4 секунд", slow, victim)
			}
		},
	}
	names := make([]string, 0, len(attacks))
	for k := range attacks {
		names = append(names, k)
	}
	sort.Strings(names)
	done := map[string]int{}
	var fails []string
	seen := map[string]bool{}
	for round := 1; round <= rounds; round++ {
		for k := 0; k < 3; k++ {
			name := names[r.Intn(len(names))]
			done[name]++
			if msg := attacks[name](); msg != "" && !seen[msg] {
				seen[msg] = true
				fails = append(fails, fmt.Sprintf("раунд %d, «%s»: %s", round, name, msg))
			}
		}
		if round%100 == 0 {
			var ok string
			db.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
			if ok != "ok" {
				t.Fatalf("раунд %d: база повреждена: %s", round, ok)
			}
		}
	}
	total := 0
	for _, v := range done {
		total += v
	}
	t.Logf("раундов: %d, атак: %d (%d видов), удалось: %d", rounds, total, len(done), len(fails))
	for _, f := range fails {
		t.Error(f)
	}
}

func mustURL(s string) *url.URL {
	u, _ := url.Parse(s)
	return u
}
