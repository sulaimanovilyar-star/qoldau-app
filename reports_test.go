package main

import (
	"testing"
)

// «Сводка»: все отчёты за месяц одним запросом, только директору; цифры как в разделах.
func TestSummaryReports(t *testing.T) {
	dir, emp := setupTeam(t)
	dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент Сводки", "amount": 500_000, "date": todayS(), "first_payment": 200_000})
	m := dir.ok("GET", "/api/summary/reports?month="+todayS()[:7], nil)
	for _, k := range []string{"sales", "expenses", "payroll", "salespay", "advances", "admissions", "teaching", "tasks"} {
		if m[k] == nil {
			t.Fatalf("в сводке нет отчёта %q: %v", k, m)
		}
	}
	tot := m["sales"].(map[string]any)["totals"].(map[string]any)
	if num(tot["amount"]) != 500_000 || num(tot["paid"]) != 200_000 || num(tot["left"]) != 300_000 {
		t.Fatalf("продажи в сводке не как в разделе: %v", tot)
	}
	if code, _, _ := emp["docs"].do("GET", "/api/summary/reports", nil); code != 403 {
		t.Fatalf("сотрудник видит сводку денег: %d", code)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action LIKE 'Смотрел сводку отчётов%'`).Scan(&n)
	if n != 1 {
		t.Fatalf("в журнале %d записей о сводке, нужна одна", n)
	}
}
