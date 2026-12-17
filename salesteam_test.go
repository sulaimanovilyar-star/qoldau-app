package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Руководитель отдела продаж: свой отдел (сделки, клиенты, зарплаты) видит, чужой — нет, править не может.
func TestSalesTeamHead(t *testing.T) {
	setClock(t, "2026-12-14 11:00:00")
	dir, emp := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	s2 := addSeller(t, dir, "bota2", "Ботагоз Пробная")
	s3 := addSeller(t, dir, "other3", "Чужой Отделов")
	dir.ok("POST", "/api/users", map[string]any{"login": "rustem", "name": "Рустем Руководов", "role": "rop", "password": "passrustem", "salary": 300000})
	rop := newClient(t, dir.srv)
	rop.ok("POST", "/api/login", map[string]string{"login": "rustem", "password": "passrustem"})
	if st := rop.ok("GET", "/api/my/sales", nil)["staff"].(map[string]any); st["kind"] != "rop" {
		t.Fatalf("карточка РОП: %v", st)
	}
	// отделы: А — РОП, Асель, Ботагоз; Б — чужой
	dept := func(name string) int64 {
		res, _ := db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES(?,'sales',?)`, name, nowS())
		id, _ := res.LastInsertId()
		return id
	}
	a, b := dept("Отдел А"), dept("Отдел Б")
	for login, d := range map[string]int64{"rustem": a, "asel": a, "bota2": a, "other3": b} {
		if _, err := db.Exec(`UPDATE sp_staff SET dept_id=? WHERE user_id=(SELECT id FROM users WHERE login=?)`, d, login); err != nil {
			t.Fatal(err)
		}
	}
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Асели", "amount": 1_000_000, "date": "2026-12-08", "first_payment": 500_000})
	s2.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Ботагоз", "amount": 600_000, "date": "2026-12-09"})
	s3.ok("POST", "/api/my/deals", map[string]any{"client": "Секретный Чужой", "amount": 777_777, "date": "2026-12-09", "first_payment": 100_000})
	s1.ok("POST", "/api/my/clients", map[string]any{"name": "Черновик Асели"})
	s3.ok("POST", "/api/my/clients", map[string]any{"name": "Черновик Чужого"})
	s4 := addSeller(t, dir, "newbie", "Новичок Безотделов") // отдел ещё не поставлен
	s4.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Новичка", "amount": 300_000, "date": "2026-12-10"})

	m := rop.ok("GET", "/api/team/sales?month=2026-12", nil)
	raw, _ := json.Marshal(m)
	for _, bad := range []string{"Чужой Отделов", "Секретный Чужой", "777777", "Черновик Чужого"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("РОП видит чужой отдел (%s): %s", bad, raw)
		}
	}
	if m["dept"] != "Отдел А" {
		t.Fatalf("отдел: %v", m["dept"])
	}
	sellers := map[string]map[string]any{}
	for _, x := range m["sellers"].([]any) {
		s := x.(map[string]any)
		sellers[s["name"].(string)] = s
	}
	for _, n := range []string{"Рустем Руководов", "Асель Тестова", "Ботагоз Пробная", "Новичок Безотделов"} {
		if sellers[n] == nil {
			t.Fatalf("нет %s: %v", n, sellers)
		}
	}
	as := sellers["Асель Тестова"]
	if num(as["deals"]) != 1 || num(as["paid"]) != 500_000 || num(as["left"]) != 500_000 {
		t.Fatalf("Асель: %v", as)
	}
	// одна продажа за месяц: оклад не начислен — меньше 2 продаж (spMinSales, договор с продажниками)
	if p, ok := as["pay"].(map[string]any); !ok || num(p["salary"]) != 0 {
		t.Fatalf("зарплата Асели: %v", as["pay"])
	}
	if sellers["Рустем Руководов"]["me"] != true {
		t.Fatal("своя строка не отмечена")
	}
	if l := m["deals"].([]any); len(l) != 3 {
		t.Fatalf("сделки отдела: %d", len(l))
	}
	if l := m["clients"].([]any); len(l) != 1 || l[0].(map[string]any)["seller"] != "Асель Тестова" {
		t.Fatalf("клиенты: %v", l)
	}

	// старого сотрудника РОП скрывает у себя; у директора и в зарплате ничего не меняется
	bid := num(sellers["Ботагоз Пробная"]["id"])
	rop.ok("POST", "/api/team/hide", map[string]any{"staff_id": bid, "hidden": true})
	hiddenOf := func() map[string]bool {
		out := map[string]bool{}
		for _, x := range rop.ok("GET", "/api/team/sales?month=2026-12", nil)["sellers"].([]any) {
			s := x.(map[string]any)
			out[s["name"].(string)] = s["hidden"] == true
		}
		return out
	}
	if h := hiddenOf(); !h["Ботагоз Пробная"] || h["Асель Тестова"] {
		t.Fatalf("скрытые: %v", h)
	}
	s1.no("POST", "/api/team/hide", map[string]any{"staff_id": bid, "hidden": true})
	dir.ok("GET", "/api/salespay?month=2026-12", nil)
	rop.ok("POST", "/api/team/hide", map[string]any{"staff_id": bid, "hidden": false})
	if h := hiddenOf(); h["Ботагоз Пробная"] {
		t.Fatal("не вернулся")
	}

	// раздел только у РОП; править сделки и зарплату он не может
	for _, c := range []*client{s1, emp["docs"], dir} {
		c.no("GET", "/api/team/sales", nil)
	}
	var did int64
	for _, x := range m["deals"].([]any) {
		if d := x.(map[string]any); d["seller"] == "Асель Тестова" {
			did = num(d["id"])
		}
	}
	rop.no("PATCH", fmt.Sprintf("/api/deals/%d", did), map[string]any{"amount": 1})
	rop.no("GET", "/api/salespay", nil)
	rop.no("POST", fmt.Sprintf("/api/my/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-12-14", "amount": 1})
	// как продажник он работает сам
	rop.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент РОП", "amount": 400_000, "date": "2026-12-11"})
	rop.ok("POST", "/api/my/clients", map[string]any{"name": "Клиент РОП"})
	rop.ok("GET", "/api/deals/next-no", nil)
}
