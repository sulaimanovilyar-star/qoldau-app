package main

// Проверки к аудиту безопасности (декабрь 2026).

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Заявки на учётку с одного компьютера: не больше 60 в час. Каждая заявка — тяжёлая проверка пароля,
// поток заявок мог бы загрузить сервер или занять все 60 мест для заявок.
func TestRegisterRateLimit(t *testing.T) {
	srv := setupServer(t)
	c := newClient(t, srv)
	c.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	c.ok("POST", "/api/register", map[string]string{"name": "Первая Заявка", "login": "zayavka", "password": "Pass-test-2026"})
	// поток заявок с занятым логином: каждая тратит время сервера на пароль
	for i := 1; i < 60; i++ {
		if st, _, _ := c.do("POST", "/api/register", map[string]string{"name": "Повтор Заявки", "login": "zayavka", "password": "Pass-test-2026"}); st != 400 {
			t.Fatalf("заявка %d с занятым логином: ждали 400, получили %d", i, st)
		}
	}
	st, out, _ := c.do("POST", "/api/register", map[string]string{"name": "Новая Заявка", "login": "zayavka61", "password": "Pass-test-2026"})
	if st != 429 {
		t.Fatalf("61-я заявка за час: ждали 429, получили %d %v", st, out)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='pending'`).Scan(&n)
	if n != 1 {
		t.Fatalf("заявок в базе %d, ждали 1", n)
	}
	// через час с этого компьютера снова можно
	setClock(t, now().Add(61*time.Minute).Format(tsLayout))
	c.ok("POST", "/api/register", map[string]string{"name": "Новая Заявка", "login": "zayavka61", "password": "Pass-test-2026"})
}

// «Убрать из группы вылета» чужого студента (не из этой группы) ничего не меняет и не пишет ему историю.
func TestGroupRemoveOnlyMembers(t *testing.T) {
	dir, emp := setupTeam(t)
	sid := int64(dir.ok("POST", "/api/students", map[string]any{"name": "Чужой Студент"})["id"].(float64))
	gid := int64(emp["travel"].ok("POST", "/api/groups", map[string]any{"name": "Рейс", "route": "ALA-PEK"})["id"].(float64))
	count := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM history WHERE student_id=?`, sid).Scan(&n)
		return
	}
	before := count()
	emp["travel"].ok("PATCH", fmt.Sprintf("/api/groups/%d", gid), map[string]any{"remove": []int64{sid}})
	if after := count(); after != before {
		t.Fatalf("чужому студенту добавилась история: было %d, стало %d", before, after)
	}
}

// 5 неверных паролей подряд: учётка закрыта на 15 минут, администратору приходит предупреждение,
// а сам владелец учётки (или тот, кто подбирает его пароль) этого сообщения не видит.
func TestBruteForceAlertToAdmin(t *testing.T) {
	setClock(t, "2026-12-15 11:00:00")
	dir, emp := setupTeam(t)
	srv := emp["docs"].srv
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Проверка", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	adm.ok("POST", "/api/password", map[string]string{"old": "Adm-test-2026x", "new": "Adm-test-2026y"})
	ids := teamIDs(t, dir)
	alerts := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM messages WHERE sys=1 AND body LIKE '%Защита Qoldau%' AND sender_id=?`, ids["visa"]).Scan(&n)
		return
	}
	bad := newClient(t, srv)
	for i := 0; i < 4; i++ {
		bad.no("POST", "/api/login", map[string]string{"login": "uvisa", "password": "неверный-пароль"})
	}
	if alerts() != 0 {
		t.Fatal("предупреждение пришло раньше 5-й ошибки")
	}
	bad.no("POST", "/api/login", map[string]string{"login": "uvisa", "password": "неверный-пароль"})
	if alerts() != 1 {
		t.Fatalf("после 5 неверных паролей предупреждений %d, ждали 1", alerts())
	}
	// администратор видит его в «Сообщениях», а сам сотрудник — нет
	if _, body, _ := adm.get(fmt.Sprintf("/api/chats/dm/%d", ids["visa"]), nil); !strings.Contains(string(body), "Защита Qoldau") {
		t.Fatal("администратор не видит предупреждение")
	}
	if _, body, _ := emp["visa"].get(fmt.Sprintf("/api/chats/dm/%d", num(adm.ok("GET", "/api/meta", nil)["me"].(map[string]any)["id"])), nil); strings.Contains(string(body), "Защита Qoldau") {
		t.Fatal("сотрудник видит служебное предупреждение")
	}
	if _, body, _ := emp["visa"].get("/api/chats", nil); strings.Contains(string(body), "Защита Qoldau") {
		t.Fatal("предупреждение видно в списке чатов сотрудника")
	}
}
