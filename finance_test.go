package main

import (
	"bytes"
	"fmt"
	"testing"
)

// Бухгалтерия: приход, авто-расходы (зарплата, авансы, бонусы, возвраты), налог 4 %, счета, Excel.
func TestFinance(t *testing.T) {
	dir, emp := setupTeam(t)
	var docsID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)

	// клиент заплатил 600 000 на Kaspi и 100 000 наличными, 50 000 вернули
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Тестов Бухгалтер", "amount": 1_000_000, "date": "2026-11-02", "program": "1"})["id"])
	item := func(kind, date string, amount int64, method string) {
		dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": kind, "date": date, "amount": amount, "method": method, "note": "тест"})
	}
	item("payment", "2026-11-05", 600_000, "kaspi")
	item("payment", "2026-11-06", 100_000, "cash")
	item("refund", "2026-11-20", 50_000, "")
	// зарплата 200 000 (платим с банка), аванс 30 000 на Kaspi, аренда 100 000 из кассы
	dir.ok("POST", "/api/settings", map[string]any{"fin_acc_salary": "bank"})
	db.Exec(`INSERT INTO salary_payments(user_id,month,amount,paid_on,note,created_by,created_at) VALUES(?,?,?,?,?,?,?)`, docsID, "2026-11", 200_000, "2026-11-30", "", 1, nowS())
	db.Exec(`INSERT INTO advances(user_id,amount,method,week,month,status,created_at,paid_at) VALUES(?,?,?,?,?,?,?,?)`, docsID, 30_000, "kaspi", "2026-W46", "2026-11", "paid", nowS(), "2026-11-12 10:00:00")
	dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-11-03", "category": "Аренда", "amount": 100_000, "account": "cash", "files": []int64{receipt(dir)}})
	// уплаченный налог — не расход второй раз
	dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-11-25", "category": "Налог 4%", "amount": 20_000, "account": "bank", "files": []int64{receipt(dir)}})
	dir.no("POST", "/api/expenses", map[string]any{"date": "2026-11-25", "category": "Аренда", "amount": 1, "account": "сейф", "files": []int64{receipt(dir)}})

	month := func() map[string]any {
		return dir.ok("GET", "/api/finance/month?month=2026-11", nil)["report"].(map[string]any)
	}
	line := func(rep map[string]any, name string) int64 {
		for _, x := range rep["lines"].([]any) {
			if l := x.(map[string]any); l["name"] == name {
				return num(l["amount"])
			}
		}
		return 0
	}
	r := month()
	if num(r["income"]) != 700_000 || num(r["income_by_acc"].(map[string]any)["kaspi"]) != 600_000 || num(r["income_by_acc"].(map[string]any)["cash"]) != 100_000 {
		t.Fatalf("приход: %v", r)
	}
	if line(r, "Зарплаты и премии") != 200_000 || line(r, "Авансы") != 30_000 || line(r, "Возвраты клиентам") != 50_000 || line(r, "Аренда") != 100_000 {
		t.Fatalf("строки расходов: %v", r["lines"])
	}
	if num(r["expenses"]) != 380_000 || num(r["tax_base"]) != 650_000 || num(r["tax_accrued"]) != 26_000 || num(r["tax_paid"]) != 20_000 ||
		num(r["profit_before"]) != 320_000 || num(r["profit"]) != 294_000 {
		t.Fatalf("итоги: %v", r)
	}
	// отделы: продажи принесли 700 000 и вернули 50 000; зарплата и аванс — отдел исполнения; аренда — общие
	depts := map[string]map[string]any{}
	for _, x := range r["depts"].([]any) {
		d := x.(map[string]any)
		depts[d["name"].(string)] = d
	}
	if num(depts["Отдел продаж"]["income"]) != 700_000 || num(depts["Отдел продаж"]["expense"]) != 50_000 ||
		num(depts["Отдел исполнения"]["expense"]) != 230_000 || num(depts["Общие расходы"]["expense"]) != 100_000 {
		t.Fatalf("отделы: %v", depts)
	}

	// счета: остаток Kaspi на 1 ноября 10 000, перевод с Kaspi в банк 100 000
	dir.ok("POST", "/api/finance/moves", map[string]any{"kind": "open", "date": "2026-11-01", "to": "kaspi", "amount": 10_000})
	dir.ok("POST", "/api/finance/moves", map[string]any{"kind": "move", "date": "2026-11-10", "from": "kaspi", "to": "bank", "amount": 100_000})
	dir.no("POST", "/api/finance/moves", map[string]any{"kind": "move", "date": "2026-11-10", "from": "kaspi", "to": "kaspi", "amount": 1})
	acc := map[string]int64{}
	for _, x := range dir.ok("GET", "/api/finance/accounts", nil)["accounts"].([]any) {
		a := x.(map[string]any)
		acc[a["key"].(string)] = num(a["balance"])
	}
	// Kaspi: 10 000 + 600 000 − 30 000 − 100 000; банк: −200 000 − 20 000 + 100 000; касса: 100 000 − 100 000; возврат — «не указано»
	if acc["kaspi"] != 480_000 || acc["bank"] != -120_000 || acc["cash"] != 0 || acc[""] != -50_000 {
		t.Fatalf("остатки: %v", acc)
	}

	// за год: ноябрь есть, декабрь пустой
	y := dir.ok("GET", "/api/finance/year?year=2026", nil)["months"].([]any)
	if len(y) != 12 || num(y[10].(map[string]any)["income"]) != 700_000 || num(y[11].(map[string]any)["income"]) != 0 {
		t.Fatalf("год: %v", y)
	}

	// зарплату за ноябрь записали расходом вручную — авто-строки «Зарплаты и премии» и «Авансы» больше не считаются
	dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-11-30", "category": "Зарплата", "amount": 250_000, "files": []int64{receipt(dir)}})
	r = month()
	if line(r, "Зарплаты и премии") != 0 || line(r, "Авансы") != 0 || line(r, "Зарплата") != 250_000 || num(r["expenses"]) != 400_000 {
		t.Fatalf("двойной счёт зарплаты: %v", r["lines"])
	}
	if s := fmt.Sprint(r["skipped"]); s != "[Авансы Зарплаты и премии]" {
		t.Fatalf("не сказали, что пропустили: %v", s)
	}

	// Excel
	st, body, _ := dir.get("/api/finance/excel?month=2026-11", nil)
	if st != 200 || !bytes.HasPrefix(body, []byte("PK")) {
		t.Fatalf("Excel: %d", st)
	}
	// сотруднику бухгалтерия недоступна
	for _, c := range emp {
		c.no("GET", "/api/finance/month?month=2026-11", nil)
		c.no("GET", "/api/finance/accounts", nil)
		c.no("POST", "/api/finance/moves", map[string]any{"kind": "open", "date": "2026-11-01", "to": "cash", "amount": 1})
	}
}
