package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Кнопка «Ошибка»: описание и снимок экрана приходят админу личным сообщением.
func TestBugReport(t *testing.T) {
	setClock(t, "2026-12-15 12:30:00")
	dir, emp := setupTeam(t)
	adm := num(dir.ok("POST", "/api/users", map[string]any{"login": "uadmin", "name": "Админ Тестовый", "role": "admin", "password": "passadmin"})["id"])
	admin := newClient(t, dir.srv)
	admin.ok("POST", "/api/login", map[string]string{"login": "uadmin", "password": "passadmin"})
	docs := emp["docs"]
	var docsID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)

	code, f := docs.uploadFile("/api/attachments", "oshibka.png", []byte("\x89PNG\r\n\x1a\nснимок"))
	if code != 200 {
		t.Fatalf("снимок не загрузился: %d %v", code, f)
	}
	docs.no("POST", "/api/bugreport", map[string]any{"text": "  ", "files": []int64{num(f["id"])}})
	r := docs.ok("POST", "/api/bugreport", map[string]any{"text": "Не сохраняется паспорт", "view": "Сбор документов", "files": []int64{num(f["id"])}})
	if r["to"] != "Админ Тестовый" {
		t.Fatalf("отчёт ушёл не админу: %v", r)
	}
	// админ видит сообщение со снимком в личной переписке с сотрудником
	b, _ := json.Marshal(admin.ok("GET", fmt.Sprintf("/api/chats/dm/%d", docsID), nil))
	for _, want := range []string{"🐞 Ошибка в программе", "Не сохраняется паспорт", "Раздел: Сбор документов", "15.12.2026 12:30", "oshibka.png"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("в сообщении нет «%s»: %s", want, b)
		}
	}
	// снимок открывает админ, а не другие сотрудники
	if c, _, _ := admin.do("GET", fmt.Sprintf("/api/attachments/%d", num(f["id"])), nil); c == 404 {
		t.Fatalf("админ не открывает снимок: %d", c)
	}
	if c, _, _ := emp["visa"].do("GET", fmt.Sprintf("/api/attachments/%d", num(f["id"])), nil); c == 200 {
		t.Fatal("чужой сотрудник открыл снимок")
	}
	// сам админ отчёт не шлёт (они приходят ему)
	admin.no("POST", "/api/bugreport", map[string]any{"text": "проверка"})
	// админа нет — отчёт получает директор
	db.Exec(`UPDATE users SET active=0 WHERE id=?`, adm)
	if r := docs.ok("POST", "/api/bugreport", map[string]any{"text": "Ещё ошибка"}); r["to"] != "Директор" {
		t.Fatalf("без админа: %v", r)
	}
}
