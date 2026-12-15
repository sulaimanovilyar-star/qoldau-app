package main

import (
	"fmt"
	"testing"
)

// «Вузы»: директор добавляет фото и видео в карточку вуза, сотрудники их видят, но не меняют.
func TestPartnerMedia(t *testing.T) {
	dir, emp := setupTeam(t)
	pid := num(dir.ok("POST", "/api/partners", map[string]any{"name": "Тестовый вуз", "deadline": "2027-03-15", "programs": "бакалавриат, магистратура"})["id"])
	code, f := dir.uploadFile("/api/attachments", "kampus.png", []byte("\x89PNG\r\n\x1a\nкампус"))
	if code != 200 {
		t.Fatalf("фото не загрузилось: %d %v", code, f)
	}
	aid := num(f["id"])
	emp["docs"].no("POST", fmt.Sprintf("/api/partners/%d/media", pid), map[string]any{"attachment_id": aid})
	dir.ok("POST", fmt.Sprintf("/api/partners/%d/media", pid), map[string]any{"attachment_id": aid})
	dir.no("POST", fmt.Sprintf("/api/partners/%d/media", pid), map[string]any{"attachment_id": aid}) // второй раз тот же файл не прикрепить
	_, pdf := dir.uploadFile("/api/attachments", "dogovor.pdf", []byte("%PDF-1.4 тест"))
	dir.no("POST", fmt.Sprintf("/api/partners/%d/media", pid), map[string]any{"attachment_id": num(pdf["id"])}) // в карточку только фото и видео
	l := emp["visa"].list("/api/partners")
	media := l[0].(map[string]any)["media"].([]any)
	if len(media) != 1 || media[0].(map[string]any)["kind"] != "image" {
		t.Fatalf("сотрудник не видит фото вуза: %v", l)
	}
	if c, _, _ := emp["visa"].do("GET", fmt.Sprintf("/api/attachments/%d", aid), nil); c == 404 {
		t.Fatalf("сотрудник не открывает фото вуза: %d", c)
	}
	emp["visa"].no("DELETE", fmt.Sprintf("/api/partners/%d/media/%d", pid, aid), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/partners/%d/media/%d", pid, aid), nil)
	if c, _, _ := emp["visa"].do("GET", fmt.Sprintf("/api/attachments/%d", aid), nil); c != 404 {
		t.Fatalf("убранное фото всё ещё открывается: %d", c)
	}
}

// ChatGPT: у сотрудника один свой чат; запомненный не меняется, чужой не взять, новый даёт только директор.
func TestGptChat(t *testing.T) {
	dir, emp := setupTeam(t)
	docs, visa := emp["docs"], emp["visa"]
	const a, b = "https://chatgpt.com/c/6789abcd-0000-1111-2222-333344445555", "https://chatgpt.com/c/aaaabbbb-0000-1111-2222-333344445555"
	if r := docs.ok("GET", "/api/me/gpt-chat", nil); r["url"] != "" {
		t.Fatalf("чат уже есть: %v", r)
	}
	docs.no("POST", "/api/me/gpt-chat", map[string]any{"url": "https://evil.example/c/6789abcd-0000"})
	if r := docs.ok("POST", "/api/me/gpt-chat", map[string]any{"url": a}); r["url"] != a {
		t.Fatalf("чат не запомнился: %v", r)
	}
	if r := docs.ok("POST", "/api/me/gpt-chat", map[string]any{"url": b}); r["url"] != a {
		t.Fatalf("запомненный чат сменился: %v", r)
	}
	visa.no("POST", "/api/me/gpt-chat", map[string]any{"url": a}) // чат коллеги не взять
	docs.no("POST", "/api/me/prefs/gptchat", map[string]any{"url": b})
	var docsID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)
	visa.no("DELETE", fmt.Sprintf("/api/users/%d/gpt-chat", docsID), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d/gpt-chat", docsID), nil)
	if r := docs.ok("POST", "/api/me/gpt-chat", map[string]any{"url": b}); r["url"] != b {
		t.Fatalf("после сброса новый чат не запомнился: %v", r)
	}
}
