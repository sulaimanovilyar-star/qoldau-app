package main

import (
	"fmt"
	"testing"
)

// Директор выбирает свой логин при первом запуске; после сброса пароля логин остаётся прежним.
func TestDirectorOwnLogin(t *testing.T) {
	srv := setupServer(t)
	anon := newClient(t, srv)
	if st := anon.ok("GET", "/api/state", nil); st["director_login"] != "director" {
		t.Fatalf("в новой базе логин по умолчанию director, а не %v", st["director_login"])
	}
	anon.no("POST", "/api/setup", map[string]string{"login": "ab", "password": "secret77"})        // короткий
	anon.no("POST", "/api/setup", map[string]string{"login": "мой логин", "password": "secret77"}) // кириллица, пробел

	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Директор", "login": "Boss1", "password": "secret77"})
	if st := anon.ok("GET", "/api/state", nil); st["director_login"] != nil {
		t.Fatal("после настройки логин директора не показываем")
	}

	// входит под своим логином, большие буквы не мешают; старый director больше не логин
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "boss1", "password": "secret77"})
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": " BOSS1 ", "password": "secret77"})
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "director", "password": "secret77"})

	// сотрудник не может занять логин директора при регистрации, а директор — логин сотрудника
	newClient(t, srv).no("POST", "/api/register", map[string]string{"name": "Айгерим Касымова", "login": "boss1", "password": "pass1234"})
	newClient(t, srv).ok("POST", "/api/register", map[string]string{"name": "Айгерим Касымова", "login": "aigerim", "password": "pass1234"})

	// сброс пароля (как qoldau.exe reset-director): логин в форме прежний, занятый логин не взять
	db.Exec(`UPDATE users SET pass='' WHERE role='director'`)
	if st := anon.ok("GET", "/api/state", nil); st["director_login"] != "boss1" {
		t.Fatalf("после сброса в форме должен быть прежний логин, а не %v", st["director_login"])
	}
	anon.no("POST", "/api/setup", map[string]string{"login": "aigerim", "password": "secret88"})
	anon.ok("POST", "/api/setup", map[string]string{"password": "secret88"}) // без логина — прежний
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "boss1", "password": "secret88"})
}

// Директор удаляет учётку сотрудника: войти нельзя, из списка пропала, студенты у коллеги, логин свободен,
// а имя в журнале и истории осталось. Свою учётку и директора удалить нельзя.
func TestDirectorDeletesAccount(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Директор", "password": "Dir-test-2026x"})
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	dir.ok("POST", "/api/users", map[string]any{"login": "bota", "name": "Бота", "role": "docs", "password": "Bota-one-1234"})
	dir.ok("POST", "/api/users", map[string]any{"login": "bota2", "name": "Бота Два", "role": "docs", "password": "Bota-two-2222"})
	var bid, dirID int64
	db.QueryRow(`SELECT id FROM users WHERE login='bota'`).Scan(&bid)
	db.QueryRow(`SELECT id FROM users WHERE role='director'`).Scan(&dirID)

	emp := newClient(t, srv)
	emp.ok("POST", "/api/login", map[string]string{"login": "bota", "password": "Bota-one-1234"})
	sid := int64(emp.ok("POST", "/api/students", map[string]any{"name": "Студент Тест"})["id"].(float64))

	dir.no("DELETE", fmt.Sprintf("/api/users/%d", dirID), nil) // себя нельзя
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", bid), nil)
	dir.no("DELETE", fmt.Sprintf("/api/users/%d", bid), nil) // второй раз: уже нет

	emp.no("GET", "/api/students?scope=mine", nil) // сессия закрыта
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "bota", "password": "Bota-one-1234"})
	for _, x := range dir.list("/api/users") {
		if x.(map[string]any)["name"] == "Бота" {
			t.Fatal("удалённая учётка не должна быть в списке")
		}
	}
	var owner int64
	db.QueryRow(`SELECT COALESCE(owner_id,0) FROM students WHERE id=?`, sid).Scan(&owner)
	var bota2 int64
	db.QueryRow(`SELECT id FROM users WHERE login='bota2'`).Scan(&bota2)
	if owner != bota2 {
		t.Fatalf("студент должен перейти к коллеге той же должности (%d), а у него %d", bota2, owner)
	}
	var name string
	db.QueryRow(`SELECT name FROM users WHERE id=?`, bid).Scan(&name)
	if name != "Бота" {
		t.Fatal("имя удалённой учётки должно остаться для истории")
	}
	// логин свободен для новой учётки
	dir.ok("POST", "/api/users", map[string]any{"login": "bota", "name": "Бота Новая", "role": "docs", "password": "bota3333"})
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "bota", "password": "bota3333"})
	// директор меняет сотруднику логин и пароль
	var nid int64
	db.QueryRow(`SELECT id FROM users WHERE login='bota'`).Scan(&nid)
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", nid), map[string]any{"login": "botanew", "password": "newpass77"})
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "botanew", "password": "newpass77"})
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "bota", "password": "bota3333"})
}

// Директор меняет логин из меню учётки: нужен пароль, занятый логин не взять, сотруднику нельзя.
func TestDirectorChangeLogin(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Директор", "password": "Dir-test-2026x"})
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	newClient(t, srv).ok("POST", "/api/register", map[string]string{"name": "Айгерим Касымова", "login": "aigerim", "password": "pass1234"})

	dir.no("POST", "/api/login-name", map[string]string{"login": "slnot", "password": "wrong-pass"})       // неверный пароль
	dir.no("POST", "/api/login-name", map[string]string{"login": "aigerim", "password": "Dir-test-2026x"}) // занят сотрудником
	dir.no("POST", "/api/login-name", map[string]string{"login": "мой логин", "password": "Dir-test-2026x"})
	if m := dir.ok("POST", "/api/login-name", map[string]string{"login": " SLNOT ", "password": "Dir-test-2026x"}); m["login"] != "slnot" {
		t.Fatalf("новый логин должен быть slnot, а не %v", m["login"])
	}
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "slnot", "password": "Dir-test-2026x"})
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	dir.ok("GET", "/api/students", nil) // текущий вход не сбрасывается

	// сотрудник свой логин не меняет
	var aid int64
	db.QueryRow(`SELECT id FROM users WHERE login='aigerim'`).Scan(&aid)
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", aid), map[string]any{"role": "docs", "active": true, "password": "pass1234"}) // пароль ставит директор (администратора нет)
	emp := newClient(t, srv)
	emp.ok("POST", "/api/login", map[string]string{"login": "aigerim", "password": "pass1234"})
	emp.no("POST", "/api/login-name", map[string]string{"login": "aigerim2", "password": "pass1234"})
}
