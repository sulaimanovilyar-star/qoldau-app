package main

import (
	"fmt"
	"testing"
)

// Администратор тоже может войти под учёткой сотрудника, но не под директором.
func TestAdminLoginAsEmployee(t *testing.T) {
	setClock(t, "2026-12-07 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	boss := num(dir.ok("POST", "/api/users", map[string]any{"login": "boss", "name": "Новый директор", "role": "director", "password": "bosspass1"})["id"])
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["director"]), map[string]any{"role": "admin"})

	dir.no("POST", fmt.Sprintf("/api/users/%d/login-as", boss), nil) // под директором нельзя
	emp["docs"].no("POST", fmt.Sprintf("/api/users/%d/login-as", ids["apply"]), nil)
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", ids["docs"]), nil)
	st := dir.ok("GET", "/api/state", nil)["user"].(map[string]any)
	if num(st["id"]) != ids["docs"] || num(st["as_by"]) != ids["director"] {
		t.Fatalf("администратор под учёткой сотрудника: %v", st)
	}
	dir.no("GET", "/api/payroll", nil) // права — сотрудника
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM messages WHERE room='dm' AND sender_id=? AND recipient_id=? AND body LIKE 'Администратор зашёл в твою учётку%'`, ids["director"], ids["docs"]).Scan(&n)
	eq(t, "сотруднику пришло сообщение", n, 1)
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE user_id=? AND action='Вошёл под учёткой сотрудника'`, ids["director"]).Scan(&n)
	eq(t, "вход в журнале", n, 1)
	if r := dir.ok("POST", "/api/login-as/back", nil); r["back"] != true {
		t.Fatalf("возврат: %v", r)
	}
	if st := dir.ok("GET", "/api/state", nil)["user"].(map[string]any); st["role"] != "admin" {
		t.Fatalf("после возврата: %v", st)
	}
}
