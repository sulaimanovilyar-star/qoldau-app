package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// РОП: все месяцы и договоры ушедшего продажника; директор: ничьи договоры и подсказка, чьи они.
func TestTeamAllMonthsAndNoSeller(t *testing.T) {
	setClock(t, "2026-12-15 11:00:00")
	dir, _ := setupTeam(t)
	s1 := addSeller(t, dir, "aigul", "Тестова Айгүл Ерланқызы")
	addSeller(t, dir, "gone1", "Ушедший Пробный")
	dir.ok("POST", "/api/users", map[string]any{"login": "rustem", "name": "Рустем Руководов", "role": "rop", "password": "passrustem", "salary": 300000})
	rop := newClient(t, dir.srv)
	rop.ok("POST", "/api/login", map[string]string{"login": "rustem", "password": "passrustem"})

	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Ноября", "amount": 500_000, "date": "2026-11-10"})
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Декабря", "amount": 700_000, "date": "2026-12-08"})
	dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент Ушедшего", "amount": 400_000, "date": "2026-12-09", "manager": "Ушедший Пробный"})
	// ничьи: имя в сделке записано коротко, как в Бугмашине
	n1 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Ничей Первый", "amount": 300_000, "date": "2026-12-02", "manager": "Айгуль Т."})["id"])
	n2 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Ничей Второй", "amount": 200_000, "date": "2025-06-02", "manager": "айгуль т"})["id"])
	n3 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Совсем Ничей", "amount": 100_000, "date": "2026-12-03"})["id"])

	// уходит продажник — его договор у РОП остаётся с пометкой
	var goneUID int64
	db.QueryRow(`SELECT id FROM users WHERE login='gone1'`).Scan(&goneUID)
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", goneUID), nil)

	team := func(month string) (map[string]map[string]any, []map[string]any) {
		m := rop.ok("GET", "/api/team/sales?month="+month, nil)
		ss := map[string]map[string]any{}
		for _, x := range m["sellers"].([]any) {
			s := x.(map[string]any)
			ss[s["name"].(string)] = s
		}
		var ds []map[string]any
		for _, x := range m["deals"].([]any) {
			ds = append(ds, x.(map[string]any))
		}
		return ss, ds
	}
	ss, ds := team("2026-12")
	if len(ds) != 2 || ss["Ушедший Пробный"] == nil || ss["Ушедший Пробный"]["gone"] != true {
		t.Fatalf("декабрь: продажники %v, сделки %d", ss, len(ds))
	}
	ss, ds = team("all")
	if len(ds) != 3 || num(ss["Тестова Айгүл Ерланқызы"]["deals"]) != 2 || ss["Тестова Айгүл Ерланқызы"]["pay"] != nil {
		t.Fatalf("все месяцы: продажники %v, сделки %d", ss, len(ds))
	}
	if ss, _ = team("2027-01"); ss["Ушедший Пробный"] != nil {
		t.Fatal("ушедший без сделок за месяц остался в списке")
	}

	// директор: ничьи договоры по группам, похожий продажник подсказан
	r := dir.ok("GET", "/api/deals/noseller", nil)
	if num(r["total"]) != 3 {
		t.Fatalf("ничьих договоров: %v", r["total"])
	}
	var aigulID int64
	db.QueryRow(`SELECT id FROM sp_staff WHERE name='Тестова Айгүл Ерланқызы'`).Scan(&aigulID)
	var short map[string]any
	for _, x := range r["groups"].([]any) {
		g := x.(map[string]any)
		if strings.EqualFold(g["manager"].(string), "Айгуль Т.") {
			short = g
		}
	}
	if short == nil || len(short["deals"].([]any)) != 2 {
		t.Fatalf("группа «Айгуль Т.»: %v", r["groups"])
	}
	if sg := short["suggest"].([]any); len(sg) == 0 || num(sg[0]) != aigulID {
		t.Fatalf("подсказка: %v", short["suggest"])
	}
	eff := map[int64]string{}
	for _, x := range short["deals"].([]any) {
		d := x.(map[string]any)
		eff[num(d["id"])] = d["effect"].(string)
	}
	if eff[n1] != "bonus" || eff[n2] != "manual" {
		t.Fatalf("влияние на зарплату: %v", eff)
	}
	// закрепить: меняются только ничьи
	dir.no("POST", "/api/deals/assign-seller", map[string]any{"ids": []int64{n1}, "staff_id": 999999})
	if a := dir.ok("POST", "/api/deals/assign-seller", map[string]any{"ids": []int64{n1, n2}, "staff_id": aigulID}); num(a["n"]) != 2 {
		t.Fatalf("закреплено: %v", a)
	}
	if a := dir.ok("POST", "/api/deals/assign-seller", map[string]any{"ids": []int64{n1}, "staff_id": aigulID}); num(a["n"]) != 0 {
		t.Fatalf("повторно закреплён уже закреплённый: %v", a)
	}
	if r := dir.ok("GET", "/api/deals/noseller", nil); num(r["total"]) != 1 {
		t.Fatalf("после закрепления ничьих: %v", r["total"])
	}
	_, ds = team("all")
	b, _ := json.Marshal(ds)
	if len(ds) != 5 || !strings.Contains(string(b), "Ничей Первый") {
		t.Fatalf("РОП не видит закреплённые договоры: %s", b)
	}
	if strings.Contains(string(b), "Совсем Ничей") {
		t.Fatal("РОП видит ничей договор")
	}
	// продажнику список ничьих недоступен; РОП закрепляет ничей договор за своим отделом (подробно — dealseller_test.go)
	s1.no("GET", "/api/deals/noseller", nil)
	if a := rop.ok("POST", "/api/deals/assign-seller", map[string]any{"ids": []int64{n3}, "staff_id": aigulID}); num(a["n"]) != 1 {
		t.Fatalf("РОП не закрепил ничей договор: %v", a)
	}
}
