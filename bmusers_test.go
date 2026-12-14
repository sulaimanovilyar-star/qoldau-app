package main

import (
	"fmt"
	"testing"
)

func TestSameName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		ok   bool
	}{
		{"Тестов Ерлан Қайратұлы", "Тестовой Ерлан Кайратұлы", true},
		{"Тестов Ерлан Қайратұлы", "Ерлан Тестов", true},
		{"Пробаев Әсел", "Асель Пробаева", true},
		{"Пробаев Әсел", "Пробаев Дана", false},
		{"Мысалов Қанат", "Мысалов Ерлан", false},
	} {
		if sameName(c.a, c.b) != c.ok {
			t.Errorf("%s / %s: ждали %v", c.a, c.b, c.ok)
		}
	}
	if l := suggestLogin("Тестов Ерлан Қайратұлы", map[string]bool{}); l != "erlan.testov" {
		t.Errorf("логин: %s", l)
	}
	if l := suggestLogin("Пробаев Әсел", map[string]bool{"asel.probaev": true}); l != "asel.probaev2" {
		t.Errorf("занятый логин: %s", l)
	}
}

func TestBmUsers(t *testing.T) {
	setClock(t, "2026-12-14 11:00:00")
	dir, emp := setupTeam(t)
	card := func(ext, name, pos, archived string) int64 {
		res, err := db.Exec(`INSERT INTO sp_staff(ext_id,name,position,kind,salary,archived_from,rule,created_at,updated_at) VALUES(?,?,?,'manager',150000,?,'{}',?,?)`, ext, name, pos, archived, nowS(), nowS())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	erlanCard := card("e1", "Тестов Ерлан Қайратұлы", "Менеджер по продажам", "")
	card("e2", "Пробаев Әсел", "SEO", "")
	coord := card("e3", "Мысалов Қанат", "Координатор", "")
	card("e4", "Уволен Тестовый", "Менеджер по продажам", "2026-10")
	did := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент Ерлана", "amount": 900_000, "date": "2026-12-03"})["id"])
	db.Exec(`UPDATE deals SET staff_id=? WHERE id=?`, erlanCard, did)

	// Ерлан сам зарегистрировался с другим написанием ФИО — его сделок не видно
	anon := newClient(t, dir.srv)
	anon.ok("POST", "/api/register", map[string]string{"name": "Тестовой Ерлан Кайратұлы", "login": "erlan", "password": "erlan-pass1"})
	var oid int64
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["login"] == "erlan" {
			oid = num(u["id"])
		}
	}
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", oid), map[string]any{"role": "sales", "active": true})
	erlan := newClient(t, dir.srv)
	erlan.ok("POST", "/api/login", map[string]string{"login": "erlan", "password": "erlan-pass1"})
	if l := erlan.ok("GET", "/api/my/sales", nil)["deals"].([]any); len(l) != 0 {
		t.Fatalf("до привязки: %v", l)
	}

	emp["docs"].no("GET", "/api/users/bm", nil)
	d := dir.ok("GET", "/api/users/bm", nil)
	cards := map[string]map[string]any{}
	for _, x := range d["cards"].([]any) {
		c := x.(map[string]any)
		cards[c["name"].(string)] = c
	}
	if len(cards) != 3 || cards["Уволен Тестовый"] != nil {
		t.Fatalf("карточки: %v", cards)
	}
	if o := cards["Тестов Ерлан Қайратұлы"]; num(o["match_id"]) != oid || o["role"] != "sales" {
		t.Fatalf("Ерлан: %v", o)
	}
	if a := cards["Пробаев Әсел"]; a["role"] != "marketing" || a["login"] != "asel.probaev" || num(a["match_id"]) != 0 {
		t.Fatalf("Асель: %v", a)
	}
	if c := cards["Мысалов Қанат"]; c["role"] != "" {
		t.Fatalf("координатор: %v", c)
	}

	res := dir.ok("POST", "/api/users/bm", map[string]any{"items": []map[string]any{
		{"staff_id": erlanCard, "action": "link", "user_id": oid},
		{"staff_id": num(cards["Пробаев Әсел"]["staff_id"]), "action": "create", "role": "marketing", "login": "asel.probaev"},
		{"staff_id": coord, "action": "create", "role": "", "login": "kanat.mysalov"},
	}})
	created, linked, failed := res["created"].([]any), res["linked"].([]any), res["failed"].([]any)
	if len(created) != 1 || len(linked) != 1 || len(failed) != 1 {
		t.Fatalf("итог: %v", res)
	}
	// после привязки Ерлан видит свою сделку из Бугмашины
	if l := erlan.ok("GET", "/api/my/sales", nil)["deals"].([]any); len(l) != 1 || num(l[0].(map[string]any)["id"]) != did {
		t.Fatalf("после привязки: %v", l)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM sp_staff WHERE user_id=?`, oid).Scan(&n)
	if n != 1 {
		t.Fatalf("карточек у Ерлана: %d", n)
	}
	// повторно не создать и не привязать
	r2 := dir.ok("POST", "/api/users/bm", map[string]any{"items": []map[string]any{{"staff_id": erlanCard, "action": "create", "role": "sales", "login": "erlan2"}}})
	if len(r2["failed"].([]any)) != 1 {
		t.Fatalf("повтор: %v", r2)
	}

	// вход по временному паролю: сначала свой пароль, остальное закрыто
	c := created[0].(map[string]any)
	temp := c["password"].(string)
	if len(temp) != 8 {
		t.Fatalf("временный пароль: %q", temp)
	}
	ak := newClient(t, dir.srv)
	ak.ok("POST", "/api/login", map[string]string{"login": "asel.probaev", "password": temp})
	if st := ak.ok("GET", "/api/state", nil)["user"].(map[string]any); st["must_change"] != true || st["role"] != "marketing" {
		t.Fatalf("state: %v", st)
	}
	ak.no("GET", "/api/meta", nil)
	ak.no("GET", "/api/feed", nil)
	ak.no("POST", "/api/password", map[string]string{"old": temp, "new": temp})
	ak.ok("POST", "/api/password", map[string]string{"old": temp, "new": "asel-own-7"})
	ak.ok("GET", "/api/meta", nil)
	again := newClient(t, dir.srv)
	again.no("POST", "/api/login", map[string]string{"login": "asel.probaev", "password": temp})
	again.ok("POST", "/api/login", map[string]string{"login": "asel.probaev", "password": "asel-own-7"})
}
