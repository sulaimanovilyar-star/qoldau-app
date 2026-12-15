package main

// «Обезьяна-взломщик»: QOLDAU_CHAOS=500 go test -run TestChaos -v .
// Каждый раунд — 20 случайных запросов ко всем адресам программы (и CRM) от всех должностей и без входа:
// мусорные и вредные данные, чужие номера, огромные тексты, подделанные заголовки. После каждого запроса —
// правила, которые нельзя нарушить ни при каких данных; каждые 50 раундов — целостность базы.
// QOLDAU_CHAOS_SEED=N повторяет тот же прогон (номер печатается в начале).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

type chaosRoute struct {
	method, pattern string
	dirOnly         bool // d(...) — директор и администратор
	crm             bool // c(...) в crm.go — директор, администратор, РОП, продажник
}

func chaosRoutes(t *testing.T) []chaosRoute {
	var out []chaosRoute
	src, _ := os.ReadFile("main.go")
	for _, m := range regexp.MustCompile(`\b([ad])\("([A-Z]+) (/[^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		out = append(out, chaosRoute{method: m[2], pattern: m[3], dirOnly: m[1] == "d"})
	}
	crm, _ := os.ReadFile("crm.go")
	for _, m := range regexp.MustCompile(`\bc\("([A-Z]+) (/[^"]+)"`).FindAllStringSubmatch(string(crm), -1) {
		out = append(out, chaosRoute{method: m[1], pattern: m[2], crm: true})
	}
	if len(out) < 150 {
		t.Fatalf("адресов найдено мало: %d", len(out))
	}
	return out
}

var chaosFields = strings.Fields(`name title body text note comment reason login password old new role active salary bonus
	see_all amount price date day month due time status stage sub student_id user_id assignee_id deal_id client phone email
	program university city events ids files items first_payment payment_method category account from to kind channel ch url
	tabs image key value company manager emoji important mentions parent_id group_id add remove flight_date route topic level
	schedule teacher_id staff_id on port managers mode pubUrl metaSecret waToken tgToken clear id seq data col by updBy
	is_admin is_director director admin pass pass_view must_change deleted owner_id collector_id price_plan contract_no
	resolution kandas minor flight inv_univ dir_note wish intake mother_name father_phone x y t b d events pin pinned
	paid_on month_from closedAt lossReason ref type prio done profile free allow gptOne op pane web`)

func chaosValue(r *rand.Rand, depth int) any {
	switch r.Intn(26) {
	case 0:
		return ""
	case 1:
		return "Обычный текст"
	case 2:
		return strings.Repeat("ж", 1+r.Intn(20000))
	case 3:
		return `<img src=x onerror=alert(1)>"'><script>alert(1)</script>`
	case 4:
		return `' OR '1'='1'; DROP TABLE users;--`
	case 5:
		return `../../../../data/qoldau.db`
	case 6:
		return "a\r\nSet-Cookie: qoldau_session=evil\r\n"
	case 7:
		return "\x00\x01\x02 нулевые байты"
	case 8:
		return []string{"2026-12-16", "2026-02-31", "9999-99-99", "1900-01-01", "вчера", "2026-12-16 11:00"}[r.Intn(6)]
	case 9:
		return []string{"director", "admin", "sales", "rop", "pending", "docs", "visa", "teacher", "хакер"}[r.Intn(9)]
	case 10:
		return 0
	case 11:
		return -1 - r.Intn(1000000)
	case 12:
		return 1 + r.Intn(40)
	case 13:
		return 1e308
	case 14:
		return 9223372036854775807
	case 15:
		return 3.75
	case 16:
		return r.Intn(2) == 0
	case 17:
		return nil
	case 18:
		if depth > 2 {
			return 1
		}
		n := r.Intn(6)
		a := make([]any, n)
		for i := range a {
			a[i] = chaosValue(r, depth+1)
		}
		return a
	case 19:
		if depth > 2 {
			return "x"
		}
		return chaosObject(r, depth+1)
	case 20:
		return "😀🎓 Сәлем, 你好 — ʼ ̈ ‮обратно"
	case 21:
		return []int64{1, 2, 3, 999999}
	case 22:
		return "+7 700 000 00 0" + strconv.Itoa(r.Intn(10))
	case 23:
		return "NaN"
	case 24:
		return "1e999"
	}
	return map[string]any{"t": []string{"move", "click", "text", "key", "wheel", "dbl", "down", "up", "rm -rf"}[r.Intn(9)], "x": r.Float64()*3 - 1, "y": r.Float64(), "text": "привет", "key": []string{"Enter", "c", "F4", "Meta"}[r.Intn(4)], "ctrl": r.Intn(2) == 0, "d": r.Intn(200) - 100}
}

func chaosObject(r *rand.Rand, depth int) map[string]any {
	m := map[string]any{}
	for i, n := 0, 1+r.Intn(8); i < n; i++ {
		m[chaosFields[r.Intn(len(chaosFields))]] = chaosValue(r, depth)
	}
	return m
}

func chaosPath(r *rand.Rand, pattern string, ids []int64) string {
	pick := func(opts ...string) string { return opts[r.Intn(len(opts))] }
	return regexp.MustCompile(`\{[a-z_]+\}`).ReplaceAllStringFunc(pattern, func(m string) string {
		switch m {
		case "{key}":
			return pick("webtabs", "nope", "..%2f..")
		case "{act}":
			return pick("in", "out", "away", "back", "ping", "approve", "reject", "cancel", "x")
		case "{col}":
			return pick("deals", "clients", "tasks", "companies", "notes", "settings", "products", "files", "audit", "trash", "users", "..")
		}
		if r.Intn(3) == 0 {
			return pick("abc", "-1", "0", "999999", "%2e%2e", "1%20OR%201=1", "9223372036854775807", "d1", "k1", "x-y_z", strings.Repeat("9", 40))
		}
		return strconv.FormatInt(ids[r.Intn(len(ids))], 10)
	})
}

func chaosQuery(r *rand.Rand) string {
	keys := []string{"month", "date", "day", "from", "to", "q", "limit", "offset", "page", "after", "mode", "scope", "status",
		"user", "uid", "win", "dl", "box", "stage", "a", "b", "ch", "id", "since"}
	vals := []string{"2026-12", "abc", "-1", "999999999999999999999", "%3Cscript%3E", "2026-02-31", "1", "archive", "mine", "all",
		strings.Repeat("%D0%B6", 1500), "%00", "'%20OR%201=1--"}
	var q []string
	for i, n := 0, r.Intn(4); i < n; i++ {
		q = append(q, keys[r.Intn(len(keys))]+"="+vals[r.Intn(len(vals))])
	}
	return strings.Join(q, "&")
}

func TestChaos(t *testing.T) {
	rounds, _ := strconv.Atoi(os.Getenv("QOLDAU_CHAOS"))
	if rounds <= 0 {
		t.Skip("включается так: QOLDAU_CHAOS=500")
	}
	seed, _ := strconv.ParseInt(os.Getenv("QOLDAU_CHAOS_SEED"), 10, 64)
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	t.Logf("номер прогона (QOLDAU_CHAOS_SEED): %d", seed)
	r := rand.New(rand.NewSource(seed))
	scrMu.Lock()
	scrs = map[int64]*scrSess{}
	scrMu.Unlock()

	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	for _, ro := range []string{"sales", "rop", "teacher", "marketing", "admin"} {
		dir.ok("POST", "/api/users", map[string]any{"login": "u" + ro, "name": "Сотрудник " + ro, "role": ro, "password": "pass" + ro + "-2026"})
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": "u" + ro, "password": "pass" + ro + "-2026"})
		emp[ro] = c
	}
	ids := teamIDs(t, dir)
	// данные, которые нельзя увидеть сотрудникам: оклад, выплата, личная переписка директора, чек расхода
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"salary": 777101, "bonus": 555101})
	dir.ok("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-12", "amount": 123457, "paid_on": "2026-12-08", "note": "ВыплатаСекрет42"})
	dir.ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["docs"]), map[string]any{"body": "ЛичноеСекрет"})
	rid := receipt(dir)
	dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-12-08", "category": "Аренда", "amount": 4242, "note": "РасходСекрет", "files": []int64{rid}})
	emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Хаоса"})
	dir.ok("POST", "/api/tasks", map[string]any{"title": "задача", "assignee_id": ids["docs"]})
	emp["sales"].ok("POST", "/api/feed", map[string]any{"body": "запись"})
	dir.ok("PUT", "/api/crm/docs/deals/d1", map[string]any{"title": "Сделка", "manager": "Сотрудник sales", "amount": 1})

	anon := newClient(t, dir.srv)
	type who struct {
		name string
		c    *client
		full bool // директор или администратор
		crm  bool // видит CRM
	}
	people := []who{{"директор", dir, true, true}, {"без входа", anon, false, false}}
	for ro, c := range emp {
		people = append(people, who{ro, c, ro == "admin", ro == "admin" || ro == "sales" || ro == "rop"})
	}
	sort.Slice(people, func(i, j int) bool { return people[i].name < people[j].name })
	secrets := []string{"777101", "777 101", "ВыплатаСекрет42", "ЛичноеСекрет", "РасходСекрет", "$2a$", "pv1:"}
	routes := chaosRoutes(t)
	idPool := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, rid}
	for _, v := range ids {
		idPool = append(idPool, v)
	}

	type fail struct{ key, msg string }
	var fails []fail
	seen := map[string]bool{}
	report := func(key, msg string) {
		if seen[key] {
			return
		}
		seen[key] = true
		fails = append(fails, fail{key, msg})
	}
	stat := map[int]int{}
	n := 0
	for round := 1; round <= rounds; round++ {
		for k := 0; k < 20; k++ {
			rt := routes[r.Intn(len(routes))]
			if breakSkip[rt.method+" "+rt.pattern] || rt.pattern == "/api/logout" || strings.Contains(rt.pattern, "login-as") ||
				strings.HasPrefix(rt.pattern, "/api/update") || rt.pattern == "/api/backup" || rt.pattern == "/api/settings" {
				continue
			}
			p := people[r.Intn(len(people))]
			path := chaosPath(r, rt.pattern, idPool)
			if q := chaosQuery(r); q != "" {
				path += "?" + q
			}
			var body []byte
			if rt.method != "GET" {
				switch x := r.Intn(10); {
				case x == 0:
					body = []byte(`{не json`)
				case x == 1:
					body = bytes.Repeat([]byte("я"), 300000)
				case x == 2:
					body = []byte(`[1,2,3]`)
				default:
					body, _ = json.Marshal(chaosObject(r, 0))
				}
			}
			req, _ := http.NewRequest(rt.method, p.c.srv.URL+path, bytes.NewReader(body))
			noCSRF := rt.method != "GET" && r.Intn(20) == 0
			badHost := r.Intn(25) == 0
			if !noCSRF {
				req.Header.Set("X-Qoldau", "1")
			}
			if badHost {
				req.Host = "evil-site.com"
			}
			req.Header.Set("Content-Type", []string{"application/json", "text/plain", "multipart/form-data; boundary=x", "image/jpeg"}[r.Intn(4)])
			res, err := p.c.h.Do(req)
			n++
			key := rt.method + " " + rt.pattern
			if err != nil {
				report(key+" обрыв", fmt.Sprintf("%s %s (%s): обрыв соединения: %v", rt.method, path, p.name, err))
				continue
			}
			out, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
			res.Body.Close()
			code := res.StatusCode
			stat[code/100*100]++
			switch {
			case badHost && code != 421:
				report(key+" host", fmt.Sprintf("%s %s: чужое имя сайта пропущено: %d", rt.method, path, code))
			case badHost:
			case code >= 500:
				report(key+" 5xx "+strconv.Itoa(code), fmt.Sprintf("%s %s (%s), тело %.80q: %d %.200s", rt.method, path, p.name, body, code, out))
			// без входа ничего не получается: 401, а для адреса, которого нет, — 404 или 405
			case p.name == "без входа" && code < 400:
				report(key+" anon", fmt.Sprintf("без входа %s %s: %d", rt.method, path, code))
			case noCSRF && code < 400:
				report(key+" csrf", fmt.Sprintf("%s %s (%s) без заголовка X-Qoldau прошёл: %d", rt.method, path, p.name, code))
			case rt.dirOnly && !p.full && code < 400:
				report(key+" права", fmt.Sprintf("%s получил директорское %s %s: %d", p.name, rt.method, path, code))
			case rt.crm && !p.crm && code < 400:
				report(key+" crm", fmt.Sprintf("%s получил CRM %s %s: %d", p.name, rt.method, path, code))
			}
			// отпечатки паролей и зашифрованные пароли не уходят никому, даже директору
			for _, s := range []string{"$2a$", "$2b$", "pv1:"} {
				if bytes.Contains(out, []byte(s)) {
					report(key+" пароль "+s, fmt.Sprintf("%s увидел %q в %s %s", p.name, s, rt.method, path))
				}
			}
			if !p.full && code < 300 {
				for _, s := range secrets {
					if p.name == "docs" && (s == "777101" || s == "777 101" || s == "ВыплатаСекрет42" || s == "ЛичноеСекрет") {
						continue // это его собственное
					}
					if bytes.Contains(out, []byte(s)) {
						report(key+" утечка "+s, fmt.Sprintf("%s увидел %q в %s %s", p.name, s, rt.method, path))
					}
				}
			}
		}
		if round%50 == 0 || round == rounds {
			var ok string
			db.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
			if ok != "ok" {
				t.Fatalf("раунд %d: база повреждена: %s", round, ok)
			}
			if st, _, _ := dir.do("GET", "/api/meta", nil); st != 200 {
				t.Fatalf("раунд %d: директор больше не может работать: %d", round, st)
			}
		}
	}
	// директор и сотрудник по-прежнему входят
	newClient(t, dir.srv).ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	t.Logf("раундов: %d, запросов: %d, ответы: %v, нарушений: %d", rounds, n, stat, len(fails))
	sort.Slice(fails, func(i, j int) bool { return fails[i].key < fails[j].key })
	for i, f := range fails {
		if i >= 60 {
			t.Errorf("…и ещё %d", len(fails)-60)
			break
		}
		t.Error(f.msg)
	}
}
