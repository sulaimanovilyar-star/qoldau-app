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
