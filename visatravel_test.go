package main

import (
	"fmt"
	"testing"
)

// «Виза и вылет» (Iliyar, 2026-12-18): отдел «Вылет и сопровождение» закрыт. Сотрудника переводят в «Виза и вылет» —
// его студенты на этапе «Билеты и вылет» остаются у него; группы вылета ведёт визовый отдел.
func TestVisaTakesTravel(t *testing.T) {
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	sid := num(dir.ok("POST", "/api/students", map[string]any{"name": "Вылетов Тест"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": StTravel, "sub": 0, "owner_id": ids["travel"]})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["travel"]), map[string]any{"role": "visa"})
	var owner int64
	db.QueryRow(`SELECT owner_id FROM students WHERE id=?`, sid).Scan(&owner)
	if owner != ids["travel"] {
		t.Fatalf("после перевода в «Виза и вылет» студент ушёл к %d", owner)
	}
	// визовый отдел ведёт группы вылета и рейс
	emp["visa"].ok("POST", "/api/groups", map[string]any{"name": "Пекин", "flight_date": "2027-02-28"})
	emp["docs"].no("POST", "/api/groups", map[string]any{"name": "Чужая"})
}
