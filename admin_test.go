package main

import (
	"fmt"
	"testing"
)

// Администратор: полный доступ, как у директора, но учётки директора меняет только директор.
func TestAdminRole(t *testing.T) {
	dir, emp := setupTeam(t)
	myID := num(dir.ok("GET", "/api/state", nil)["user"].(map[string]any)["id"])
	// без второго директора стать администратором нельзя
	if m := dir.no("PATCH", fmt.Sprintf("/api/users/%d", myID), map[string]any{"role": "admin"}); m == "" {
		t.Fatal("директор стал администратором, не заведя другого директора")
	}
	boss := num(dir.ok("POST", "/api/users", map[string]any{"login": "boss", "name": "Новый директор", "role": "director", "password": "bosspass1"})["id"])
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", myID), map[string]any{"role": "admin"})
	if r := dir.ok("GET", "/api/state", nil)["user"].(map[string]any); r["role"] != "admin" {
		t.Fatalf("роль: %v", r["role"])
	}
	// полный доступ остался: студенты, продажи, расходы, поступление, сотрудники
	for _, p := range []string{"/api/students", "/api/deals", "/api/expenses", "/api/admissions", "/api/users", "/api/audit"} {
		if st, _, _ := dir.do("GET", p, nil); st != 200 {
			t.Errorf("%s: %d", p, st)
		}
	}
	sid := num(dir.ok("POST", "/api/students", map[string]any{"name": "Студент админа"})["id"])
	dir.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"price": 100, "dir_note": "заметка"})
	// учётку директора администратор не трогает: ни пароль, ни роль, ни выключить, ни удалить
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", boss), map[string]any{"password": "hacked123"})
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", boss), map[string]any{"role": "docs"})
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", boss), map[string]any{"active": false})
	dir.no("DELETE", fmt.Sprintf("/api/users/%d", boss), nil)
	dir.no("POST", "/api/users", map[string]any{"login": "boss2", "name": "Ещё директор", "role": "director", "password": "bosspass2"})
	dir.no("POST", "/api/users", map[string]any{"login": "adm2", "name": "Ещё админ", "role": "admin", "password": "admpass22"})
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", myID), map[string]any{"role": "director"})
	// сотрудников администратор ведёт как раньше
	var docsID int64
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["role"] == "docs" {
			docsID = num(u["id"])
		}
	}
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", docsID), map[string]any{"salary": 300000})
	// пароль самому себе сменить можно
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", myID), map[string]any{"password": "newpass77"})
	// новый директор входит и может вернуть администратора в директора или удалить его
	b := newClient(t, dir.srv)
	b.ok("POST", "/api/login", map[string]string{"login": "boss", "password": "bosspass1"})
	b.ok("PATCH", fmt.Sprintf("/api/users/%d", myID), map[string]any{"name": "Илияр"})
	// сотрудник по-прежнему без доступа
	emp["docs"].no("GET", "/api/admissions", nil)
}
