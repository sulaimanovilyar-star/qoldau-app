package main

import (
	"fmt"
	"testing"
)

// Сотрудник сам подаёт заявку (ФИО, логин, пароль), директор одобряет её сразу с должностью и зарплатой или отказывает.
func TestRegisterApproveWithPay(t *testing.T) {
	srv := setupServer(t)
	anon := newClient(t, srv)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})

	// вся команда подаёт заявки разом: 40 заявок помещаются
	for i := 0; i < 40; i++ {
		anon.ok("POST", "/api/register", map[string]string{"name": fmt.Sprintf("Сотрудник Номер%d", i), "login": fmt.Sprintf("team%d", i), "password": "passteam1"})
	}
	ids := map[string]int64{}
	for _, x := range dir.list("/api/users") {
		u := x.(map[string]any)
		ids[u["login"].(string)] = num(u["id"])
	}
	c := newClient(t, srv)
	c.no("POST", "/api/login", map[string]string{"login": "team0", "password": "passteam1"}) // пока не одобрена
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["team0"]), map[string]any{"role": "marketing", "active": true, "salary": 250000, "bonus": 50000, "password": "passteam1"})
	c.ok("POST", "/api/login", map[string]string{"login": "team0", "password": "passteam1"})
	for _, x := range dir.list("/api/users") {
		u := x.(map[string]any)
		if u["login"] == "team0" && (u["role"] != "marketing" || num(u["salary"]) != 250000 || num(u["bonus"]) != 50000 || u["active"] != true) {
			t.Fatalf("одобренная заявка: %v", u)
		}
	}
	// отказ: заявка удаляется, войти нельзя
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", ids["team1"]), nil)
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "team1", "password": "passteam1"})
	// сотрудник не может сам одобрить заявку
	c.no("PATCH", fmt.Sprintf("/api/users/%d", ids["team2"]), map[string]any{"role": "docs", "active": true})
}
