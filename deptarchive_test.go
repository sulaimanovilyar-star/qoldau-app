package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Отдел в архиве (Центр с микрозаймами из Бугмашины, Iliyar 2026-12-18): его люди и сделки не видны нигде —
// ни в «Продажах», ни в зарплате продаж, ни в плане; «Вернуть» — всё снова на месте, ничего не удалено.
func TestDeptArchive(t *testing.T) {
	dir, _ := setupTeam(t)
	addSeller(t, dir, "asel", "Асель Тестова")
	dulat := addSeller(t, dir, "dulat", "Дулат Центров")
	dept := func(name, kind string) int64 {
		res, _ := db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES(?,?,?)`, name, kind, nowS())
		id, _ := res.LastInsertId()
		return id
	}
	dir.ok("GET", "/api/salespay/staff", nil) // карточки продажников заводятся при первом открытии зарплаты продаж
	sales, center := dept("Отдел продаж", "sales"), dept("Отдел Center", "center")
	for login, d := range map[string]int64{"asel": sales, "dulat": center} {
		db.Exec(`UPDATE sp_staff SET dept_id=? WHERE user_id=(SELECT id FROM users WHERE login=?)`, d, login)
	}
	dulat.ok("POST", "/api/my/deals", map[string]any{"client": "Микрозайм Клиентов", "amount": 130_000, "date": now().Format("2006-01-02"), "first_payment": 100_000})
	month := now().Format("2006-01")
	seen := func() (deal, staff bool) {
		raw, _ := json.Marshal(dir.ok("GET", "/api/deals?mode=all", nil))
		deal = strings.Contains(string(raw), "Микрозайм Клиентов")
		raw, _ = json.Marshal(dir.ok("GET", "/api/salespay?month="+month, nil))
		staff = strings.Contains(string(raw), "Дулат Центров")
		return
	}
	if d, s := seen(); !d || !s {
		t.Fatalf("до архива должно быть видно: сделка %v, продажник %v", d, s)
	}
	dir.ok("PATCH", fmt.Sprintf("/api/salespay/depts/%d", center), map[string]any{"archived": true})
	if d, s := seen(); d || s {
		t.Fatalf("отдел в архиве, а видно: сделка %v, продажник %v", d, s)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM deals WHERE client LIKE 'Микрозайм%'`).Scan(&n)
	if n != 1 {
		t.Fatal("архив не должен удалять сделки")
	}
	dir.ok("PATCH", fmt.Sprintf("/api/salespay/depts/%d", center), map[string]any{"archived": false})
	if d, s := seen(); !d || !s {
		t.Fatalf("после «Вернуть» всё должно быть на месте: сделка %v, продажник %v", d, s)
	}
}
