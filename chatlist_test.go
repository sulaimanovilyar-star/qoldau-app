package main

import (
	"fmt"
	"strings"
	"testing"
)

// Вход под учёткой сотрудника не делает его «перепиской» директора: в списке у директора только те,
// с кем писали по-настоящему. Сотрудник уведомление видит как раньше.
func TestChatListOnlyRealTalks(t *testing.T) {
	setClock(t, "2026-12-15 10:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	who := func(c *client, id int64) map[string]any {
		for _, x := range c.ok("GET", "/api/chats", nil)["contacts"].([]any) {
			if m := x.(map[string]any); num(m["id"]) == id {
				return m
			}
		}
		t.Fatalf("нет %d в списке", id)
		return nil
	}
	rows := func(c *client, id int64) []any {
		return c.ok("GET", fmt.Sprintf("/api/chats/dm/%d", id), nil)["rows"].([]any)
	}

	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", ids["docs"]), nil)
	dir.ok("POST", "/api/login-as/back", nil)
	if c := who(dir, ids["docs"]); c["last_at"] != "" || num(c["unread"]) != 0 {
		t.Fatalf("у директора после входа в учётку появилась переписка: %v", c)
	}
	eq(t, "директор не видит своё служебное сообщение", len(rows(dir, ids["docs"])), 0)
	if c := who(emp["docs"], ids["director"]); num(c["unread"]) != 1 || !strings.Contains(c["last_text"].(string), "зашёл в твою учётку") {
		t.Fatalf("сотрудник должен видеть уведомление: %v", c)
	}
	eq(t, "у сотрудника уведомление в переписке", len(rows(emp["docs"], ids["director"])), 1)

	// ответил — теперь это настоящая переписка
	emp["docs"].ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["director"]), map[string]any{"body": "Хорошо"})
	if c := who(dir, ids["docs"]); c["last_text"] != "Хорошо" || num(c["unread"]) != 1 {
		t.Fatalf("после ответа: %v", c)
	}
	eq(t, "у директора только ответ", len(rows(dir, ids["docs"])), 1)

	// уведомление из прошлой версии (без пометки) помечается при запуске
	db.Exec(`INSERT INTO messages(room,sender_id,recipient_id,body,important,created_at) VALUES('dm',?,?,?,0,?)`, ids["director"], ids["visa"],
		"Администратор зашёл в твою учётку Qoldau в 09:15, чтобы посмотреть или помочь с работой. Это записано в журнал.", nowS())
	if err := migrate(); err != nil {
		t.Fatal(err)
	}
	if c := who(dir, ids["visa"]); c["last_at"] != "" {
		t.Fatalf("старое уведомление осталось перепиской: %v", c)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM messages WHERE sys=1`).Scan(&n)
	eq(t, "служебных сообщений", n, 2)
}
