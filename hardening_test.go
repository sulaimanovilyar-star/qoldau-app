package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// Неверные пароли с одного компьютера закрывают вход только с него: чужую учётку так не закрыть.
// Подбор сразу с нескольких компьютеров (20 ошибок) закрывает учётку целиком; новый пароль от
// администратора открывает её сразу.
func TestLockoutOnlyAttackerPC(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, _ := setupTeam(t)
	ids := teamIDs(t, dir)
	login := func(ip, pass string) int {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"login":"udocs","password":"`+pass+`"}`))
		req.RemoteAddr = ip + ":5555"
		req.Header.Set("X-Qoldau", "1")
		w := httptest.NewRecorder()
		hLogin(w, req)
		return w.Code
	}
	alerts := func() int {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM messages WHERE sys=1 AND body LIKE '%неверный пароль%'`).Scan(&n)
		return n
	}
	for i := 0; i < 5; i++ {
		login("192.168.0.50", "ne-tot-parol")
	}
	if c := login("192.168.0.50", "passdocs"); c == 200 {
		t.Fatal("после 5 неверных паролей с компьютера вход с него открыт")
	}
	if c := login("192.168.0.60", "passdocs"); c != 200 {
		t.Fatalf("сотрудника закрыли со своего компьютера чужими ошибками: %d", c)
	}
	if alerts() != 1 {
		t.Fatalf("предупреждений администратору: %d, ждали 1", alerts())
	}
	// 4 компьютера по 5 ошибок = 20 — учётка закрыта со всех компьютеров
	for pc := 1; pc <= 4; pc++ {
		for i := 0; i < 5; i++ {
			login(fmt.Sprintf("192.168.0.%d", 100+pc), "podbor-"+fmt.Sprint(i))
		}
	}
	if c := login("192.168.0.61", "passdocs"); c == 200 {
		t.Fatal("после 20 ошибок с разных компьютеров учётка открыта")
	}
	// администратор (здесь — директор, администратора нет) ставит новый пароль — открыто сразу
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"password": "Novyi-docs-2026"})
	if c := login("192.168.0.61", "Novyi-docs-2026"); c != 200 {
		t.Fatalf("новый пароль от администратора не открыл учётку: %d", c)
	}
}

// Вход живёт не дольше 30 дней, даже если программой пользуются каждый день.
func TestSessionMaxAge(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, _ := setupTeam(t)
	dir.ok("GET", "/api/meta", nil)
	setClock(t, "2027-01-10 11:00:00")
	db.Exec(`UPDATE sessions SET last_seen=?`, nowS()) // пользовался каждый день
	if st, _, _ := dir.do("GET", "/api/meta", nil); st != 200 {
		t.Fatalf("через 25 дней вход должен работать: %d", st)
	}
	setClock(t, "2027-01-16 11:00:01")
	db.Exec(`UPDATE sessions SET last_seen=?`, nowS())
	if st, _, _ := dir.do("GET", "/api/meta", nil); st != 401 {
		t.Fatalf("вход старше 30 дней работает: %d", st)
	}
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	dir.ok("GET", "/api/meta", nil)
}

// В CRM сделки привязаны к имени менеджера: переименование не отнимает сделки, а двух работающих
// сотрудников с одинаковым ФИО не бывает.
func TestCRMRenameAndSameNames(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, _ := setupTeam(t)
	sid := num(dir.ok("POST", "/api/users", map[string]any{"login": "aliya", "name": "Алия Тестова", "role": "sales", "password": "Aliya-pass-2026"})["id"])
	al := newClient(t, dir.srv)
	al.ok("POST", "/api/login", map[string]string{"login": "aliya", "password": "Aliya-pass-2026"})
	dir.ok("PUT", "/api/crm/docs/settings/team", map[string]any{"id": "team", "list": []any{}, "ownOnly": true})
	dir.ok("PUT", "/api/crm/docs/settings/pipeline", map[string]any{"id": "pipeline", "plan": []any{map[string]any{"m": "Алия Тестова", "v": 1000000}}})
	dir.ok("PUT", "/api/crm/docs/deals/dA", map[string]any{"title": "Сделка Алии", "manager": "Алия Тестова", "amount": 5})
	dir.ok("PUT", "/api/crm/docs/clients/cA", map[string]any{"name": "Клиент Алии", "manager": "Алия Тестова"})
	dir.ok("PUT", "/api/crm/docs/tasks/tA", map[string]any{"text": "Позвонить", "manager": "Алия Тестова"})
	dir.ok("PUT", "/api/crm/docs/clients/cX", map[string]any{"name": "Алия Тестова", "manager": "Другой Менеджер"}) // клиентка-тёзка
	dir.ok("PUT", "/api/crm/leads", map[string]any{"on": false, "port": 8091, "mode": "rr", "managers": []string{"Алия Тестова"}})

	// двойник по ФИО не заводится и не появляется переименованием
	if e := dir.no("POST", "/api/users", map[string]any{"login": "aliya2", "name": " алия  тестова ", "role": "sales", "password": "Aliya2-pass-2026"}); !strings.Contains(e, "ФИО") {
		t.Fatalf("второй сотрудник с тем же ФИО заведён: %q", e)
	}
	oid := num(dir.ok("POST", "/api/users", map[string]any{"login": "other", "name": "Другая Сотрудница", "role": "sales", "password": "Other-pass-2026"})["id"])
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", oid), map[string]any{"name": "Алия Тестова"})

	// переименование: сделки, клиенты, задачи, план и раздача заявок — у неё же
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", sid), map[string]any{"name": "Алия Жаңа"})
	al.ok("POST", "/api/login", map[string]string{"login": "aliya", "password": "Aliya-pass-2026"})
	_, b, _ := al.get("/api/crm/docs/deals", nil)
	if !strings.Contains(string(b), "Сделка Алии") {
		t.Fatal("после переименования менеджер не видит свою сделку")
	}
	for _, x := range []struct{ col, id, want string }{{"deals", "dA", `"manager":"Алия Жаңа"`}, {"clients", "cA", `"manager":"Алия Жаңа"`},
		{"tasks", "tA", `"manager":"Алия Жаңа"`}, {"settings", "pipeline", `"m":"Алия Жаңа"`}, {"clients", "cX", `"name":"Алия Тестова"`}} {
		var data string
		db.QueryRow(`SELECT data FROM crm_docs WHERE col=? AND id=?`, x.col, x.id).Scan(&data)
		if !strings.Contains(data, x.want) {
			t.Errorf("%s/%s: нет %s в %s", x.col, x.id, x.want, data)
		}
	}
	if c := leadsLoad(); len(c.Managers) != 1 || c.Managers[0] != "Алия Жаңа" {
		t.Errorf("раздача заявок: %v", c.Managers)
	}
	// старое имя свободно; уволенная тёзка не мешает
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", oid), map[string]any{"name": "Алия Тестова"})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", oid), map[string]any{"active": false})
	dir.ok("POST", "/api/users", map[string]any{"login": "aliya3", "name": "Алия Тестова", "role": "sales", "password": "Aliya3-pass-2026"})
}
