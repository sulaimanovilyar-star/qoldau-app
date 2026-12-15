package main

import (
	"fmt"
	"strings"
	"testing"
)

// Пароли сотрудникам ставит только администратор (директор — пока администратора нет), сами сотрудники
// свой пароль не меняют. Так администратор знает пароли, а в базе по-прежнему только отпечаток bcrypt.
func TestOnlyAdminSetsStaffPasswords(t *testing.T) {
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	srv := emp["docs"].srv
	userID := func(c *client, login string) int64 {
		for _, x := range c.list("/api/users") {
			if u := x.(map[string]any); u["login"] == login {
				return num(u["id"])
			}
		}
		t.Fatalf("нет учётки %s", login)
		return 0
	}

	// сотрудник сам свой пароль не меняет
	if e := emp["docs"].no("POST", "/api/password", map[string]string{"old": "passdocs", "new": "Svoi-parol-77"}); !strings.Contains(e, "администратор") {
		t.Fatalf("сотрудник сменил себе пароль: %q", e)
	}
	// пока администратора нет, пароли сотрудникам ставит директор
	if m := dir.ok("GET", "/api/meta", nil); m["pass_edit"] != true {
		t.Fatal("без администратора директор должен ставить пароли")
	}
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"password": "Dir-set-pass-1"})
	emp["docs"].ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "Dir-set-pass-1"})

	// появился администратор — пароли сотрудникам ставит только он
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Проверка", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	if m := dir.ok("GET", "/api/meta", nil); m["pass_edit"] != false {
		t.Fatal("при администраторе директор не должен ставить пароли сотрудникам")
	}
	if m := adm.ok("GET", "/api/meta", nil); m["pass_edit"] != true {
		t.Fatal("администратор должен ставить пароли")
	}
	if m := emp["docs"].ok("GET", "/api/meta", nil); m["pass_edit"] != false {
		t.Fatal("сотрудник не ставит пароли")
	}
	if e := dir.no("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"password": "Dir-set-pass-2"}); !strings.Contains(e, "администратор") {
		t.Fatalf("директор поставил пароль сотруднику при администраторе: %q", e)
	}
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "Dir-set-pass-1"}) // пароль прежний

	// директор заводит сотрудника без пароля (с паролем — отказ); войти можно, когда администратор поставит пароль
	dir.no("POST", "/api/users", map[string]any{"login": "newbie", "name": "Новичок Проверка", "role": "visa", "password": "Newbie-pass-1"})
	nid := num(dir.ok("POST", "/api/users", map[string]any{"login": "newbie", "name": "Новичок Проверка", "role": "visa"})["id"])
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "newbie", "password": "Newbie-pass-1"})
	adm.ok("PATCH", fmt.Sprintf("/api/users/%d", nid), map[string]any{"password": "Newbie-pass-1"})
	nb := newClient(t, srv)
	nb.ok("POST", "/api/login", map[string]string{"login": "newbie", "password": "Newbie-pass-1"})
	nb.no("POST", "/api/password", map[string]string{"old": "Newbie-pass-1", "new": "Svoi-parol-77"})
	// сотрудник не ставит пароль коллеге и в обход («Сотрудники» — только директору)
	nb.no("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"password": "Vzlom-pass-11"})

	// заявка: свой пароль в ней не действует; администратор одобряет и ставит пароль
	anon := newClient(t, srv)
	anon.ok("POST", "/api/register", map[string]string{"name": "Заявка Сотрудника", "login": "zayav", "password": "Svoi-parol-77"})
	if e := newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "zayav", "password": "Svoi-parol-77"}); !strings.Contains(e, "не подтверждена") {
		t.Fatalf("вход по заявке: %q", e)
	}
	zid := userID(adm, "zayav")
	adm.ok("PATCH", fmt.Sprintf("/api/users/%d", zid), map[string]any{"role": "travel", "active": true, "password": "Adm-gave-pass-1"})
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "zayav", "password": "Svoi-parol-77"})
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "zayav", "password": "Adm-gave-pass-1"})

	// директор одобрил заявку без пароля: пароль из заявки стёрт, войти нельзя, пока администратор не поставит
	anon.ok("POST", "/api/register", map[string]string{"name": "Вторая Заявка", "login": "zayav2", "password": "Svoi-parol-78"})
	z2 := userID(dir, "zayav2")
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", z2), map[string]any{"role": "docs", "active": true})
	newClient(t, srv).no("POST", "/api/login", map[string]string{"login": "zayav2", "password": "Svoi-parol-78"})
	var pass string
	db.QueryRow(`SELECT pass FROM users WHERE id=?`, z2).Scan(&pass)
	if pass != "" {
		t.Fatal("пароль из заявки остался после одобрения")
	}

	// «смени временный пароль» у сотрудника больше не мешает работать (сменить он всё равно не может)
	db.Exec(`UPDATE users SET must_change=1 WHERE id=?`, ids["docs"])
	if st, _, _ := emp["docs"].do("GET", "/api/meta", nil); st != 200 {
		t.Fatalf("сотрудник с must_change не может работать: %d", st)
	}
	// свой пароль директор и администратор меняют сами
	adm.ok("POST", "/api/password", map[string]string{"old": "Adm-test-2026x", "new": "Adm-new-2026y"})
}
