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

// «Показать пароль»: сотрудник забыл — администратор смотрит пароль, который сам поставил, и присылает.
// В базе пароль только зашифрованный и привязан к учётке; смотреть — только администратору после
// своего пароля, каждый просмотр — в журнал.
func TestShowStaffPassword(t *testing.T) {
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	srv := emp["docs"].srv
	view := func(c *client, id int64, own string) (int, map[string]any) {
		st, out, _ := c.do("POST", fmt.Sprintf("/api/users/%d/password-view", id), map[string]string{"password": own})
		return st, out
	}
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Проверка", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	ids = teamIDs(t, dir)

	// пароль сотрудника поставил директор, пока администратора не было (setupTeam), — его программа знает
	if st, out := view(adm, ids["docs"], "Adm-test-2026x"); st != 200 || out["password"] != "passdocs" {
		t.Fatalf("пароль от директора без администратора: %d %v", st, out)
	}
	// пароль, поставленный до «Показать пароль» (или самим сотрудником), программа не знает
	db.Exec(`UPDATE users SET pass_view='' WHERE id=?`, ids["docs"])
	if st, out := view(adm, ids["docs"], "Adm-test-2026x"); st != 404 || !strings.Contains(fmt.Sprint(out["error"]), "Новый пароль") {
		t.Fatalf("неизвестный пароль: %d %v", st, out)
	}
	// администратор ставит пароль — потом видит его
	adm.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"password": "Docs-new-pass-9"})
	st, out := view(adm, ids["docs"], "Adm-test-2026x")
	if st != 200 || out["password"] != "Docs-new-pass-9" || out["login"] != "udocs" {
		t.Fatalf("администратор не увидел пароль: %d %v", st, out)
	}
	newClient(t, srv).ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "Docs-new-pass-9"})
	// в базе — не сам пароль
	var stored string
	db.QueryRow(`SELECT pass_view FROM users WHERE id=?`, ids["docs"]).Scan(&stored)
	if stored == "" || strings.Contains(stored, "Docs-new-pass-9") || !strings.HasPrefix(stored, "pv1:") {
		t.Fatalf("в базе пароль хранится не зашифрованным: %q", stored)
	}
	// чужую запись к другой учётке не приложить: она привязана к своей
	db.Exec(`UPDATE users SET pass_view=? WHERE id=?`, stored, ids["visa"])
	if st, _ := view(adm, ids["visa"], "Adm-test-2026x"); st != 404 {
		t.Fatalf("пароль одного сотрудника открылся у другого: %d", st)
	}
	// неверный свой пароль — не показывает
	if st, out := view(adm, ids["docs"], "ne-moi-parol"); st != 400 || out["password"] != nil {
		t.Fatalf("показал с неверным паролем: %d %v", st, out)
	}
	// директор при администраторе и сотрудники — не видят
	if st, _ := view(dir, ids["docs"], "Dir-test-2026x"); st != 403 {
		t.Fatalf("директор при администраторе увидел пароль: %d", st)
	}
	if st, _ := view(emp["visa"], ids["docs"], "passvisa"); st != 403 {
		t.Fatalf("сотрудник увидел пароль коллеги: %d", st)
	}
	// пароли директора и администратора не показываются
	if st, _ := view(adm, ids["director"], "Adm-test-2026x"); st != 404 {
		t.Fatalf("показан пароль директора: %d", st)
	}
	// просмотр записан в журнал
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Посмотрел пароль сотрудника' AND ok=1 AND detail LIKE '%udocs%'`).Scan(&n)
	if n != 2 {
		t.Fatalf("просмотр пароля не записан в журнал: %d", n)
	}
	// сотрудника сделали администратором — его пароль больше не хранится для показа
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"role": "admin"})
	db.QueryRow(`SELECT pass_view FROM users WHERE id=?`, ids["docs"]).Scan(&stored)
	if stored != "" {
		t.Fatal("пароль нового администратора остался для показа")
	}
	// удалённая учётка: пароль для показа стёрт
	adm.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["travel"]), map[string]any{"password": "Travel-pass-55"})
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", ids["travel"]), nil)
	db.QueryRow(`SELECT pass_view FROM users WHERE id=?`, ids["travel"]).Scan(&stored)
	if stored != "" {
		t.Fatal("у удалённой учётки остался пароль для показа")
	}
}
