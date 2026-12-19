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

// Директор удаляет всю переписку: свою с сотрудником и переписку двух сотрудников. Сотрудник так не может.
func TestDeleteConversation(t *testing.T) {
	setClock(t, "2026-12-15 10:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	docs, apply := emp["docs"], emp["apply"]
	rows := func(c *client, id int64) int {
		return len(c.ok("GET", fmt.Sprintf("/api/chats/dm/%d", id), nil)["rows"].([]any))
	}
	dir.ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["docs"]), map[string]any{"body": "Привет"})
	docs.ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["director"]), map[string]any{"body": "Здравствуйте"})
	docs.ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["apply"]), map[string]any{"body": "Документы у тебя"})
	apply.ok("POST", fmt.Sprintf("/api/chats/dm/%d", ids["docs"]), map[string]any{"body": "Да"})

	docs.no("DELETE", fmt.Sprintf("/api/chats/dm/%d", ids["director"]), nil)
	docs.no("DELETE", fmt.Sprintf("/api/chats/pair?a=%d&b=%d", ids["docs"], ids["apply"]), nil)
	eq(t, "сотрудник ничего не удалил", rows(docs, ids["apply"]), 2)

	if r := dir.ok("DELETE", fmt.Sprintf("/api/chats/dm/%d", ids["docs"]), nil); num(r["deleted"]) != 2 {
		t.Fatalf("своя переписка: %v", r)
	}
	eq(t, "у директора пусто", rows(dir, ids["docs"]), 0)
	eq(t, "у сотрудника тоже", rows(docs, ids["director"]), 0)
	eq(t, "чужая переписка цела", rows(docs, ids["apply"]), 2)

	dir.no("DELETE", "/api/chats/pair?a=x&b=1", nil)
	if r := dir.ok("DELETE", fmt.Sprintf("/api/chats/pair?a=%d&b=%d", ids["apply"], ids["docs"]), nil); num(r["deleted"]) != 2 {
		t.Fatalf("переписка сотрудников: %v", r)
	}
	eq(t, "переписка сотрудников удалена", rows(docs, ids["apply"]), 0)
	if p, _ := dir.ok("GET", "/api/chats", nil)["pairs"].([]any); len(p) != 0 {
		t.Fatalf("в «Переписках сотрудников» осталось: %v", p)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE ok=1 AND action IN ('Удалил свою переписку с сотрудником','Удалил переписку сотрудников') AND (detail LIKE '%с кем:%' OR detail LIKE '%↔%')`).Scan(&n)
	eq(t, "удаления в журнале", n, 2)
}

// «Сообщения»: ФИО отдельно от должности (сверху ФИО, под ним должность). Директор видит ФИО всех; сотрудник — только
// тех, у кого на должности несколько человек, как и раньше: имя единственного на должности ему не показывается.
func TestChatNames(t *testing.T) {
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
	name := func(id int64) (n string) {
		db.QueryRow(`SELECT name FROM users WHERE id=?`, id).Scan(&n)
		return
	}
	eq(t, "директору — ФИО", who(dir, ids["docs"])["name"], any(name(ids["docs"])))
	if c := who(emp["visa"], ids["docs"]); c["name"] != nil || c["label"] != RoleNames["docs"] {
		t.Fatalf("единственный на должности — сотруднику видна должность: %v", c)
	}
	two := num(dir.ok("POST", "/api/users", map[string]any{"login": "docs2x", "name": "Есенов Жан Ануарович", "role": "docs", "password": "docs2pass1"})["id"])
	eq(t, "двое на должности — ФИО", who(emp["visa"], two)["name"], any("Есенов Жан Ануарович"))
	if c := who(emp["visa"], ids["docs"]); c["name"] != name(ids["docs"]) {
		t.Fatalf("двое на должности — ФИО у обоих: %v", c)
	}
	// общий чат и переписки сотрудников подписаны так же, без «Должность (ФИО)»
	emp["docs"].ok("POST", "/api/chats/all", map[string]any{"body": "Всем привет"})
	emp["docs"].ok("POST", fmt.Sprintf("/api/chats/dm/%d", two), map[string]any{"body": "Привет"})
	d := dir.ok("GET", "/api/chats", nil)
	eq(t, "общий чат", d["all"].(map[string]any)["last_text"], any(name(ids["docs"])+": Всем привет"))
	p := d["pairs"].([]any)[0].(map[string]any)
	for _, k := range []string{"a_label", "b_label"} {
		if s := p[k].(string); strings.Contains(s, "(") || s != name(ids["docs"]) && s != name(two) {
			t.Fatalf("переписка сотрудников: %v", p)
		}
	}
	rows := dir.ok("GET", "/api/chats/all", nil)["rows"].([]any)
	eq(t, "автор в общем чате", rows[len(rows)-1].(map[string]any)["sender"], any(name(ids["docs"])))
}
