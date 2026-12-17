package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Проверка «на излом»: каждый адрес API от каждой должности с мусорными данными,
// чужими и несуществующими номерами, неверными типами и большими текстами.
// Программа должна отвечать понятной ошибкой (4xx), а не падать (5xx или обрыв соединения),
// и после этого база должна быть целой.

var breakSkip = map[string]bool{
	"POST /api/logout":               true, // выходит из учётки — дальше проверять нечего
	"POST /api/users/{id}/login-as":  true, // меняет вход директора, проверяется в TestDirectorLoginAsEmployee
	"POST /api/login-as/back":        true,
	"GET /api/update":                true, // обращается к GitHub
	"POST /api/update/check":         true,
	"POST /api/update/apply":         true,
	"POST /api/update/settings":      true,
	"POST /api/backup":               true, // копия базы: проверяется в TestBackupHourlyAndSecondCopy
	"POST /api/security/key-saved":   true,
	"POST /api/settings":             true, // мусорные настройки (папка копий и т. п.) проверяются отдельно
	"POST /api/contracts/requisites": true,
}

var breakBodies = []string{
	``,
	`{}`,
	`[]`,
	`"строка"`,
	`null`,
	`{"id":"abc","user_id":-1,"student_id":"x","amount":"сто","date":12,"month":"2026-13","day":"вчера","files":"z","emoji":null,"body":{"a":1},"name":["x"],"role":"director","stage":99,"sub":-3,"status":"<script>","kind":"../../etc","url":"javascript:alert(1)","password":1}`,
	`{"name":"` + strings.Repeat("я", 200000) + `","body":"` + strings.Repeat("ж", 100000) + `"}`,
	`{"amount":1e308,"price":-1e18,"salary":99999999999999,"bonus":-5,"limit":-1,"due":"2099-99-99 99:99"}`,
	`{не json`,
}

func breakPaths(pattern string) []string {
	re := regexp.MustCompile(`\{[a-z_]+\}`)
	if !re.MatchString(pattern) {
		return []string{pattern}
	}
	out := []string{}
	for _, v := range []string{"1", "2", "999999", "-1", "abc", "%2e%2e"} {
		p := re.ReplaceAllStringFunc(pattern, func(m string) string {
			switch m {
			case "{key}":
				if v == "1" {
					return "webtabs"
				}
			case "{act}":
				if v == "1" {
					return "ping"
				}
			}
			return v
		})
		out = append(out, p)
	}
	return out
}

func TestAPIBreak(t *testing.T) {
	if testing.Short() {
		t.Skip("долгая проверка")
	}
	setClock(t, "2026-12-08 11:00:00")
	dir, emp := setupTeam(t)
	for _, r := range []string{"sales", "teacher", "marketing", "admin"} {
		dir.ok("POST", "/api/users", map[string]any{"login": "u" + r, "name": "Сотрудник " + r, "role": r, "password": "pass" + r})
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": "u" + r, "password": "pass" + r})
		emp[r] = c
	}
	anon := newClient(t, dir.srv)
	// немного данных, чтобы номера 1 и 2 существовали
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Тестовый студент"})["id"])
	_ = sid
	emp["docs"].ok("POST", "/api/feed", map[string]any{"body": "запись"})
	dir.ok("POST", "/api/tasks", map[string]any{"title": "задача", "assignee_id": teamIDs(t, dir)["docs"]})

	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`\b([ad])\("([A-Z]+) (/api/[^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(routes) < 100 {
		t.Fatalf("маршрутов найдено мало: %d", len(routes))
	}
	clients := map[string]*client{"директор": dir, "без входа": anon}
	for r, c := range emp {
		clients[r] = c
	}
	send := func(c *client, method, path, body string) (int, error) {
		var rd io.Reader
		if body != "" {
			rd = bytes.NewReader([]byte(body))
		}
		req, _ := http.NewRequest(method, c.srv.URL+path, rd)
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", "application/json")
		res, err := c.h.Do(req)
		if err != nil {
			return 0, err
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res.StatusCode, nil
	}
	n, bad := 0, 0
	var slowest time.Duration
	slowPath := ""
	for _, rt := range routes {
		dirOnly, method, pattern := rt[1] == "d", rt[2], rt[3]
		if breakSkip[method+" "+pattern] {
			continue
		}
		bodies := breakBodies
		paths := breakPaths(pattern)
		if method == "GET" {
			bodies = []string{""}
			for _, q := range []string{"month=abc&date=x&day=2026-02-31&from=9999-99-99&to=&q=%3Cscript%3E&limit=-1&offset=-5&page=99999999999999999999&sort=zzz&box=x&stage=-1&user_id=abc&status=x",
				"month=1900-01&date=1900-01-01&from=2100-01-01&to=1900-01-01&limit=100000000&uid=999999",
				"month=%00&q=" + strings.Repeat("%D0%B6", 3000)} {
				paths = append(paths, strings.ReplaceAll(breakPaths(pattern)[0], "{", "")+"?"+q)
			}
		}
		for _, path := range paths {
			for who, c := range clients {
				for _, b := range bodies {
					t0 := time.Now()
					code, err := send(c, method, path, b)
					n++
					if d := time.Since(t0); d > slowest {
						slowest, slowPath = d, method+" "+path+" ("+who+")"
					}
					if err != nil || code >= 500 {
						bad++
						if bad <= 40 {
							t.Errorf("%s %s (%s), тело %.60q: %d %v", method, path, who, b, code, err)
						}
					}
					// права: без входа — 401 везде; директорское — только директору и администратору
					if who == "без входа" && code != 401 {
						t.Errorf("без входа %s %s: %d", method, path, code)
					}
					if dirOnly && who != "директор" && who != "admin" && code != 403 && code != 401 {
						t.Errorf("сотрудник %s получил директорское %s %s: %d", who, method, path, code)
					}
				}
			}
		}
	}
	t.Logf("запросов: %d, упало: %d, самый долгий: %s %.80s", n, bad, slowest, slowPath)
	if slowest > 5*time.Second {
		t.Errorf("запрос думал слишком долго: %s %s", slowest, slowPath)
	}
	var ok string
	db.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
	eq(t, "база целая", ok, "ok")
	// директор по-прежнему входит и работает
	dir.ok("GET", "/api/meta", nil)
	c := newClient(t, dir.srv)
	c.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
}

// Утечки: сотрудник не должен увидеть ни через один адрес чужую зарплату, выплаты, вкладки,
// чеки расходов, чужую личную переписку и хэши паролей.
func TestNoLeaks(t *testing.T) {
	if testing.Short() {
		t.Skip("долгая проверка")
	}
	setClock(t, "2026-12-08 11:00:00")
	dir, emp := setupTeam(t)
	for _, r := range []string{"sales", "teacher", "marketing"} {
		dir.ok("POST", "/api/users", map[string]any{"login": "u" + r, "name": "Сотрудник " + r, "role": r, "password": "pass" + r})
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": "u" + r, "password": "pass" + r})
		emp[r] = c
	}
	ids := teamIDs(t, dir)
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"salary": 777101, "bonus": 555101})
	dir.ok("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-12", "amount": 123457, "paid_on": "2026-12-08", "note": "ВыплатаСекрет42"})
	emp["docs"].ok("POST", "/api/me/prefs/webtabs", map[string]any{"tabs": []any{map[string]any{"url": "https://secret-tab.example/", "title": "СекретнаяВкладка"}}})
	rid := receipt(dir)
	dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-12-08", "category": "Аренда", "amount": 4242, "note": "РасходСекрет", "files": []int64{rid}})
	dir.ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["docs"]), map[string]any{"body": "ЛичноеСекрет"})
	emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Сбора"})

	src, _ := os.ReadFile("main.go")
	routes := regexp.MustCompile(`\ba\("GET (/api/[^"]+)"`).FindAllStringSubmatch(string(src), -1)
	secretsOf := map[string][]string{ // кто что не должен видеть
		"apply":     {"777101", "777 101", "555101", "555 101", "ВыплатаСекрет42", "123457", "123 457", "secret-tab.example", "СекретнаяВкладка", "РасходСекрет", "ЛичноеСекрет", "$2a$"},
		"sales":     {"777101", "777 101", "ВыплатаСекрет42", "secret-tab.example", "РасходСекрет", "ЛичноеСекрет", "$2a$", "Студент Сбора"},
		"teacher":   {"777101", "777 101", "ВыплатаСекрет42", "secret-tab.example", "РасходСекрет", "ЛичноеСекрет", "$2a$", "Студент Сбора"},
		"marketing": {"777101", "777 101", "555101", "555 101", "ВыплатаСекрет42", "123457", "123 457", "secret-tab.example", "РасходСекрет", "ЛичноеСекрет", "$2a$", "Студент Сбора"},
		"docs":      {"РасходСекрет", "$2a$", "555101 ", "%PDF"},
	}
	n := 0
	for _, rt := range routes {
		for _, path := range breakPaths(rt[1]) {
			if strings.Contains(path, "%2e") {
				continue
			}
			for who, secrets := range secretsOf {
				st, body, _ := emp[who].get(path, nil)
				n++
				if st != 200 {
					continue
				}
				for _, s := range secrets {
					if strings.Contains(string(body), s) {
						t.Errorf("%s видит %q в %s", who, s, path)
					}
				}
			}
		}
	}
	// чек расхода — только директору
	for who, c := range emp {
		if st, _, _ := c.get(fmt.Sprintf("/api/attachments/%d", rid), nil); st == 200 {
			t.Errorf("%s открыл чек расхода", who)
		}
	}
	t.Logf("проверено ответов: %d", n)
}

// контроль самой проверки утечек: свои данные сотрудник видит (иначе TestNoLeaks ничего не ловит)
func TestNoLeaksControl(t *testing.T) {
	setClock(t, "2026-12-08 11:00:00")
	myPayOpen = true // «Моя зарплата» закрыта с 18.12.2026; контролю нужен адрес, где сотрудник видит своё
	t.Cleanup(func() { myPayOpen = false })
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	dir.ok("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-12", "amount": 123457, "paid_on": "2026-12-08", "note": "ВыплатаСекрет42"})
	dir.ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["docs"]), map[string]any{"body": "ЛичноеСекрет"})
	for path, want := range map[string]string{"/api/me/pay": "ВыплатаСекрет42", fmt.Sprintf("/api/chats/dm/%d", ids["director"]): "ЛичноеСекрет"} {
		if _, body, _ := emp["docs"].get(path, nil); !strings.Contains(string(body), want) {
			t.Errorf("%s: нет своего %q", path, want)
		}
	}
}
