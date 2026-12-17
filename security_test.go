package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Чужое имя сайта (подмена DNS) — отказ; IP-адрес и localhost — работают.
func TestHostCheck(t *testing.T) {
	srv := setupServer(t)
	for host, want := range map[string]int{"evil.example.com": 421, "qoldau.attacker.kz:8080": 421, "127.0.0.1:8080": 200, "192.168.0.96:8080": 200, "localhost:8080": 200, "[::1]:8080": 200, "boss-pc:8080": 200, "boss-pc.local": 200, "qoldau.evil.local.com": 421} {
		req, _ := http.NewRequest("GET", srv.URL+"/api/state", nil)
		req.Host = host
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("Host %s: %d, нужно %d", host, res.StatusCode, want)
		}
	}
}

// Подбор паролей: с одного компьютера 15 неверных входов — вход с него закрыт, даже с верным паролем.
// Здесь компьютер без метки (не открывал /api/state): такие запросы с одного адреса считаются вместе.
func TestLoginRateLimit(t *testing.T) {
	dir, _ := setupTeam(t)
	c := newClient(t, dir.srv)
	for i := 0; i < 15; i++ {
		c.no("POST", "/api/login", map[string]string{"login": fmt.Sprintf("nobody%d", i), "password": "wrong-pass"})
	}
	if code, m, _ := c.do("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"}); code != 429 || !strings.Contains(fmt.Sprint(m["error"]), "Попробуй через") {
		t.Fatalf("после 15 неудач вход не закрыт: %d %v", code, m)
	}
	devLogins.reset("127.0.0.1|")
	c.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
}

// pcMarkOf: метка компьютера (кука qoldau_pc), которую сервер выдал этому клиенту; "" — не выдал.
func pcMarkOf(c *client) string {
	u, _ := url.Parse(c.srv.URL)
	for _, k := range c.h.Jar.Cookies(u) {
		if k.Name == pcCookie {
			return k.Value
		}
	}
	return ""
}

// Компьютеры за одним роутером приходят к серверу с одного адреса. Неверные входы считаются по компьютеру
// (адрес и метка qoldau_pc, её выдаёт /api/state): ошибки одного не закрывают вход другому. Общий предел
// на адрес — 50 неудач за 15 минут, и он закрывает вход даже с новой меткой.
func TestLoginLimitsPerPC(t *testing.T) {
	clock := setClock(t, "2026-12-17 11:00:00")
	dir, _ := setupTeam(t)
	ids := teamIDs(t, dir)
	mark := pcMarkOf
	pc := func() *client { // ещё один компьютер за тем же роутером: тот же адрес, своя метка
		c := newClient(t, dir.srv)
		c.ok("GET", "/api/state", nil)
		if !pcMarkRe.MatchString(mark(c)) {
			t.Fatalf("компьютер не получил метку: %q", mark(c))
		}
		return c
	}
	login := func(c *client, l, p string) (int, string) {
		code, m, _ := c.do("POST", "/api/login", map[string]string{"login": l, "password": p})
		return code, fmt.Sprint(m["error"])
	}
	a, b := pc(), pc()
	ma := mark(a)
	if ma == mark(b) {
		t.Fatal("у двух компьютеров одна метка")
	}
	a.ok("GET", "/api/state", nil)
	if mark(a) != ma {
		t.Fatal("метка компьютера сменилась при повторном открытии")
	}

	// 5 неверных паролей к учётке на A: она закрыта только на A
	for i := 0; i < 5; i++ {
		login(a, "udocs", "ne-tot-parol")
	}
	if code, e := login(a, "udocs", "passdocs"); code == 200 || !strings.Contains(e, "Слишком много неверных паролей") {
		t.Fatalf("после 5 неверных паролей учётка на этом компьютере открыта: %d %s", code, e)
	}
	if code, e := login(b, "udocs", "passdocs"); code != 200 {
		t.Fatalf("ошибки на соседнем компьютере закрыли учётку: %d %s", code, e)
	}
	// новый пароль от администратора открывает учётку и на A
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"password": "Novyi-docs-2026"})
	if code, e := login(a, "udocs", "Novyi-docs-2026"); code != 200 {
		t.Fatalf("новый пароль не открыл учётку на этом компьютере: %d %s", code, e)
	}

	// 15 неудачных входов с A (5 уже было): ждёт только A
	for i := 5; i < 15; i++ {
		login(a, fmt.Sprintf("nobody%d", i), "wrong-pass")
	}
	if code, e := login(a, "udocs", "Novyi-docs-2026"); code != 429 || !strings.Contains(e, "Попробуй через") {
		t.Fatalf("после 15 неудач с компьютера вход с него открыт: %d %s", code, e)
	}
	if code, e := login(b, "udocs", "Novyi-docs-2026"); code != 200 {
		t.Fatalf("ошибки соседнего компьютера закрыли вход: %d %s", code, e)
	}

	// все компьютеры за роутером вместе: 50 неудач с адреса — адрес закрыт, даже с новой меткой
	for n := 0; n < 3; n++ {
		c := pc()
		for i := 0; i < 12; i++ {
			login(c, fmt.Sprintf("x%d-%d", n, i), "wrong-pass")
		}
	}
	if code, e := login(pc(), "udocs", "Novyi-docs-2026"); code != 429 || !strings.Contains(e, "Попробуй через") {
		t.Fatalf("после 50 неудач с адреса вход открыт: %d %s", code, e)
	}
	if st, _, _ := b.do("GET", "/api/meta", nil); st != 200 {
		t.Fatalf("кто уже вошёл, должен работать дальше: %d", st)
	}
	for _, s := range []string{"с этого компьютера вход закрыт", "с этого адреса вход закрыт"} {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Неудачный вход' AND detail LIKE ?`, "%"+s+"%").Scan(&n)
		if n == 0 {
			t.Errorf("в журнале нет записи «%s»", s)
		}
	}
	// через 15 минут вход открыт снова
	clock("2026-12-17 11:16:00")
	if code, e := login(pc(), "udocs", "Novyi-docs-2026"); code != 200 {
		t.Fatalf("через 15 минут вход не открылся: %d %s", code, e)
	}
}

// Первый пароль директора задаётся только с самого сервера.
func TestSetupOnlyFromServer(t *testing.T) {
	setupServer(t)
	req := httptest.NewRequest("POST", "/api/setup", strings.NewReader(`{"password":"Strong-Pass-1"}`))
	req.RemoteAddr = "192.168.0.250:5555"
	req.Header.Set("X-Qoldau", "1")
	w := httptest.NewRecorder()
	hSetup(w, req)
	if w.Code != 403 {
		t.Fatalf("пароль директора задан с чужого компьютера: %d %s", w.Code, w.Body)
	}
}

func TestPasswordRules(t *testing.T) {
	for p, ok := range map[string]bool{"1234567": false, "12345678": false, "Qwerty123": false, "aaaaaaaaa": false, "aigerim": false, "aigerim1": false,
		"Сабина-2026": true, "mK7-pass-x": true, "kogda-vesna": true} {
		if got := passwordProblem(p, "aigerim") == ""; got != ok {
			t.Errorf("пароль %q: подходит=%v, нужно %v (%s)", p, got, ok, passwordProblem(p, "aigerim"))
		}
	}
}

// В базе — не ключ из cookie, а его отпечаток; старые входы (ключ в базе как есть) продолжают работать.
func TestSessionTokenHashed(t *testing.T) {
	dir, emp := setupTeam(t)
	var tok string
	db.QueryRow(`SELECT token FROM sessions WHERE user_id=(SELECT id FROM users WHERE login='udocs')`).Scan(&tok)
	if !strings.HasPrefix(tok, "h") || len(tok) != 65 {
		t.Fatalf("в базе ключ входа не отпечатком: %q", tok)
	}
	emp["docs"].ok("GET", "/api/meta", nil)
	// вход из прошлой версии
	var uid int64
	db.QueryRow(`SELECT id FROM users WHERE login='uvisa'`).Scan(&uid)
	old := newToken()
	db.Exec(`INSERT INTO sessions(token,user_id,created_at,last_seen,ip) VALUES(?,?,?,?,?)`, old, uid, nowS(), nowS(), "127.0.0.1")
	req, _ := http.NewRequest("GET", dir.srv.URL+"/api/meta", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: old})
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("старый вход перестал работать: %v %v", err, res.StatusCode)
	}
	res.Body.Close()
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token=?`, old).Scan(&n)
	if n != 0 {
		t.Fatal("старый ключ остался в базе как есть")
	}
}

// Смена своего пароля закрывает вход на других устройствах; неверный старый пароль 5 раз — пауза.
func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	// свой пароль меняют директор и администратор (сотрудникам пароль ставит администратор — TestOnlyAdminSetsStaffPasswords)
	dir, _ := setupTeam(t)
	phone := newClient(t, dir.srv)
	phone.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	dir.ok("POST", "/api/password", map[string]string{"old": "Dir-test-2026x", "new": "Novyi-parol-7"})
	if code, _, _ := phone.do("GET", "/api/meta", nil); code != 401 {
		t.Fatalf("вход на другом устройстве остался после смены пароля: %d", code)
	}
	dir.ok("GET", "/api/meta", nil)
	for i := 0; i < 5; i++ {
		dir.no("POST", "/api/password", map[string]string{"old": "ne-tot", "new": "Esche-odin-8"})
	}
	if e := dir.no("POST", "/api/password", map[string]string{"old": "Novyi-parol-7", "new": "Esche-odin-8"}); !strings.Contains(e, "Попробуй через") {
		t.Fatalf("подбор старого пароля не остановлен: %q", e)
	}
}

// Администратор не делает других администраторами и не трогает удалённые учётки.
func TestAdminCannotMakeAdmins(t *testing.T) {
	dir, _ := setupTeam(t)
	dir.ok("POST", "/api/users", map[string]any{"login": "uadm", "name": "Админ Тестов", "role": "admin", "password": "Admin-pass-9"})
	adm := newClient(t, dir.srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "uadm", "password": "Admin-pass-9"})
	var id int64
	db.QueryRow(`SELECT id FROM users WHERE login='uvisa'`).Scan(&id)
	if e := adm.no("PATCH", fmt.Sprintf("/api/users/%d", id), map[string]any{"role": "admin"}); !strings.Contains(e, "администратором") {
		t.Fatalf("админ сделал сотрудника админом: %q", e)
	}
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", id), nil)
	if e := dir.no("PATCH", fmt.Sprintf("/api/users/%d", id), map[string]any{"active": true, "password": "Vernis-nazad-1"}); !strings.Contains(e, "удалена") {
		t.Fatalf("удалённую учётку оживили: %q", e)
	}
}

// Фото-«бомба»: маленький файл с огромным размером картинки не открывается (и не роняет сервер).
func TestImageBomb(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 60000)
	binary.BigEndian.PutUint32(ihdr[4:], 60000)
	ihdr[8], ihdr[9] = 8, 6 // 8 бит, RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	if _, err := watermarkImage(b.Bytes(), "тест"); err == nil || !strings.Contains(err.Error(), "слишком большое") {
		t.Fatalf("огромная картинка не отклонена: %v", err)
	}
}
