package main

import (
	"fmt"
	"testing"
)

// «Кто должен заплатить»: кроме платежей по графику — все, кто заплатил не полностью.
func TestDueShowsAllDebtors(t *testing.T) {
	dir, _ := setupTeam(t)
	deal := func(client string, amount int64) int64 {
		return num(dir.ok("POST", "/api/deals", map[string]any{"client": client, "amount": amount, "date": "2026-11-02", "program": "1"})["id"])
	}
	item := func(id int64, kind, date string, amount int64) {
		dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": kind, "date": date, "amount": amount, "method": "cash", "note": "тест"})
	}
	a := deal("Тестов С Графиком", 1_000_000) // график на 600 000, ещё 400 000 без графика
	item(a, "plan", "2026-11-20", 600_000)
	b := deal("Тестов Без Графика", 500_000) // заплатил 200 000, графика нет
	item(b, "payment", "2026-11-05", 200_000)
	c := deal("Тестов Заплатил Всё", 300_000)
	item(c, "payment", "2026-11-05", 300_000)
	d := deal("Тестов Расторг", 400_000) // возврат расторг договор — долга нет
	item(d, "payment", "2026-11-05", 100_000)
	item(d, "refund", "2026-11-10", 100_000)

	rows := map[string]map[string]any{}
	for _, x := range dir.list("/api/deals/due") {
		r := x.(map[string]any)
		rows[fmt.Sprintf("%d/%v", num(r["deal_id"]), r["kind"])] = r
	}
	if r := rows[fmt.Sprintf("%d/plan", a)]; r == nil || num(r["remaining"]) != 600_000 || num(r["overdue_days"]) <= 0 {
		t.Fatalf("платёж по графику: %v", r)
	}
	if r := rows[fmt.Sprintf("%d/debt", a)]; r == nil || num(r["remaining"]) != 400_000 {
		t.Fatalf("долг сверх графика: %v", r)
	}
	r := rows[fmt.Sprintf("%d/debt", b)]
	if r == nil || num(r["remaining"]) != 300_000 || num(r["paid"]) != 200_000 || num(r["total"]) != 500_000 || r["last_pay"] != "2026-11-05" || r["due"] != "" {
		t.Fatalf("должник без графика: %v", r)
	}
	for _, id := range []int64{c, d} {
		for _, k := range []string{"plan", "debt"} {
			if rows[fmt.Sprintf("%d/%s", id, k)] != nil {
				t.Fatalf("в должниках тот, кто ничего не должен: сделка %d", id)
			}
		}
	}
	if len(rows) != 3 {
		t.Fatalf("лишние строки: %v", rows)
	}
}
