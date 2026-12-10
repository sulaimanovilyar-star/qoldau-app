package main

import "testing"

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

// Директор меняет логин из меню учётки: нужен пароль, занятый логин не взять, сотруднику нельзя.
func TestDirectorChangeLogin(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Директор", "password": "director1"})
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "director1"})
	newClient(t, srv).ok("POST", "/api/register", map[string]string{"name": "Айгерим Касымова", "login": "aigerim", "password": "pass1234"})

	dir.no("POST", "/api/login-name", map[string]string{"login": "slnot", "password": "wrong-pass"})  // неверный пароль
	dir.no("POST", "/api/login-name", map[string]string{"login": "aigerim", "password": "director1"}) // занят сотрудником
	dir.no("POST", "/api/login-name", map[string]string{"login": "мой логин", "password": "director1"})
	if m := dir.ok("POST", "/api/login-name", map[string]string{"login": " SLNOT ", "password": "director1"}); m["login"] != "slnot" {
		t.Fatalf("новый логин должен быть slnot, а не %v", m["login"])
	}
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "slnot", "password": "director1"})
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "director", "password": "director1"})
	dir.ok("GET", "/api/students", nil) // текущий вход не сбрасывается

	// сотрудник свой логин не меняет
	var aid int64
	db.QueryRow(`SELECT id FROM users WHERE login='aigerim'`).Scan(&aid)
	db.Exec(`UPDATE users SET role='docs', active=1 WHERE id=?`, aid)
	emp := newClient(t, srv)
	emp.ok("POST", "/api/login", map[string]string{"login": "aigerim", "password": "pass1234"})
	emp.no("POST", "/api/login-name", map[string]string{"login": "aigerim2", "password": "pass1234"})
}
