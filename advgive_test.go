package main

import (
	"testing"
)

// Директор сам записывает сотруднику выданный аванс («Зарплата» → сотрудник → «Аванс», Iliyar 2026-12-18):
// запись сразу «Выплачено» и вычитается из зарплаты месяца, как аванс по заявке.
func TestGiveAdvanceByDirector(t *testing.T) {
	dir, emp := setupTeam(t)
	var docsID, dirID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)
	db.QueryRow(`SELECT id FROM users WHERE login='director'`).Scan(&dirID)
	month := now().Format("2006-01")

	emp["docs"].no("POST", "/api/advances/give", map[string]any{"user_id": docsID, "amount": 30000})
	dir.no("POST", "/api/advances/give", map[string]any{"user_id": docsID, "amount": 0})
	dir.no("POST", "/api/advances/give", map[string]any{"user_id": dirID, "amount": 30000})
	dir.no("POST", "/api/advances/give", map[string]any{"user_id": 999999, "amount": 30000})
	dir.ok("POST", "/api/advances/give", map[string]any{"user_id": docsID, "amount": 30000, "method": "kaspi", "comment": "попросил лично", "month": month})

	var status, comment, method string
	var by int64
	db.QueryRow(`SELECT status,comment,method,decided_by FROM advances WHERE user_id=?`, docsID).Scan(&status, &comment, &method, &by)
	if status != "paid" || method != "kaspi" || by != dirID || comment == "" {
		t.Fatalf("запись аванса: %s %s %d %q", status, method, by, comment)
	}
	// вычитается из зарплаты месяца
	for _, x := range dir.ok("GET", "/api/payroll?month="+month, nil)["rows"].([]any) {
		if p := x.(map[string]any); num(p["user_id"]) == docsID {
			if num(p["advance"]) != 30000 {
				t.Fatalf("аванс не вычтен из зарплаты: %v", p["advance"])
			}
			return
		}
	}
	t.Fatal("сотрудника нет в зарплате")
}
