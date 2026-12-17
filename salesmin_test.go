package main

import (
	"fmt"
	"strings"
	"testing"
)

// Продажник без 2 продаж за месяц оклада не получает (spMinSales, договор с продажниками, Iliyar 2026-12-18).
// Продажа засчитывается в месяц первой оплаты: договор от 28 января, оплаченный 3 февраля, — продажа февраля.
func TestSpMinSalesRule(t *testing.T) {
	dir, _ := setupTeam(t)
	addSeller(t, dir, "asel", "Асель Тестова") // оклад 100 000
	row := func(month string) map[string]any {
		return spRowOf(t, dir.ok("GET", "/api/salespay?month="+month, nil), "Асель Тестова")
	}
	deal := func(date string, pay int64) int64 {
		body := map[string]any{"client": "Клиент " + date, "amount": 500_000, "date": date, "manager": "Асель Тестова"}
		if pay > 0 {
			body["first_payment"] = pay
		}
		return num(dir.ok("POST", "/api/deals", body)["id"])
	}

	// ни одной продажи — оклада нет
	if r := row("2027-01"); num(r["salary"]) != 0 || num(r["salary_lost"]) != 100_000 || num(r["min_sales"]) != 2 {
		t.Fatalf("без продаж: оклад %v, не начислено %v, нужно %v", r["salary"], r["salary_lost"], r["min_sales"])
	}
	// одна оплаченная продажа — всё ещё без оклада, с объяснением
	deal("2027-01-12", 250_000)
	r := row("2027-01")
	if num(r["salary"]) != 0 || num(r["sales"]) != 1 || !strings.Contains(fmt.Sprint(r["warnings"]), "Оклад не начислен") {
		t.Fatalf("одна продажа: оклад %v, продаж %v, %v", r["salary"], r["sales"], r["warnings"])
	}
	// договор без оплаты продажей не считается
	late := deal("2027-01-28", 0)
	if r := row("2027-01"); num(r["sales"]) != 1 || num(r["salary"]) != 0 {
		t.Fatalf("договор без оплаты засчитан: продаж %v", r["sales"])
	}
	// вторая оплаченная продажа — оклад полностью
	deal("2027-01-13", 250_000)
	if r := row("2027-01"); num(r["salary"]) != 100_000 || num(r["sales"]) != 2 || num(r["salary_lost"]) != 0 {
		t.Fatalf("две продажи: оклад %v, продаж %v", r["salary"], r["sales"])
	}
	// оплата январского договора пришла 3 февраля — это продажа февраля, январь не меняется
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", late), map[string]any{"kind": "payment", "date": "2027-02-03", "amount": 100_000})
	if r := row("2027-02"); num(r["sales"]) != 1 || num(r["salary"]) != 0 {
		t.Fatalf("февраль: продаж %v, оклад %v", r["sales"], r["salary"])
	}
	if r := row("2027-01"); num(r["sales"]) != 2 || num(r["salary"]) != 100_000 {
		t.Fatalf("январь изменился после февральской оплаты: продаж %v", r["sales"])
	}
	// до месяца, с которого действует правило, — как раньше: оклад без условий
	if r := row("2026-11"); num(r["min_sales"]) != 0 {
		t.Fatalf("правило действует раньше срока: %v", r["min_sales"])
	}
}
