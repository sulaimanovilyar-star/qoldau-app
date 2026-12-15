package main

import (
	"net/http"
	"regexp"
	"strings"
)

// ChatGPT в Qoldau. Директор подключает всем один общий аккаунт ChatGPT, а у каждого сотрудника
// свой постоянный чат: Qoldau запоминает первый чат, который сотрудник начал, и дальше открывает
// только его (web/app.js gptGuard). Список чужих чатов окно прячет (webpane_windows.go gptOneJS).
// Сменить чат сотрудника может только директор: кнопка «Новый чат ChatGPT» в его учётке.
// Директор и администратор видят ChatGPT целиком.

var gptChatRe = regexp.MustCompile(`^https://chatgpt\.com/(g/[A-Za-z0-9_-]{1,100}/)?c/[A-Za-z0-9-]{8,80}$`)

const gptChatKey = "gptchat" // в user_prefs; через /api/me/prefs не меняется (его нет в prefKeys)

func gptChatOf(uid int64) string {
	var v string
	db.QueryRow(`SELECT value FROM user_prefs WHERE user_id=? AND key=?`, uid, gptChatKey).Scan(&v)
	return v
}

// GET /api/me/gpt-chat — свой чат ChatGPT ("" — ещё не начат).
func hMyGptChat(w http.ResponseWriter, r *http.Request, u *User) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"url": gptChatOf(u.ID)})
}

// POST /api/me/gpt-chat {url} — запомнить первый чат сотрудника. Запомненный чат не меняется,
// чужой (уже запомненный за другим сотрудником) взять нельзя.
func hSetMyGptChat(w http.ResponseWriter, r *http.Request, u *User) {
	if u.AsBy != 0 {
		fail(w, 403, "Под учёткой сотрудника его ChatGPT не открывается")
		return
	}
	var in struct {
		URL string `json:"url"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.URL = strings.TrimSpace(in.URL)
	if !gptChatRe.MatchString(in.URL) {
		fail(w, 400, "Это не ссылка на чат ChatGPT")
		return
	}
	if cur := gptChatOf(u.ID); cur != "" {
		writeJSON(w, map[string]any{"url": cur})
		return
	}
	var other int64
	if db.QueryRow(`SELECT user_id FROM user_prefs WHERE key=? AND value=?`, gptChatKey, in.URL).Scan(&other) == nil {
		fail(w, 409, "Это чат другого сотрудника. Начни свой: напиши вопрос в новом чате.")
		return
	}
	db.Exec(`INSERT INTO user_prefs(user_id,key,value) VALUES(?,?,?) ON CONFLICT(user_id,key) DO NOTHING`, u.ID, gptChatKey, in.URL)
	writeJSON(w, map[string]any{"url": gptChatOf(u.ID)})
}

// DELETE /api/users/{id}/gpt-chat — директор: сотрудник начнёт новый чат (старый остаётся в аккаунте).
func hResetGptChat(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	var name string
	db.QueryRow(`SELECT name FROM users WHERE id=?`, id).Scan(&name)
	auditDetail(r, name)
	if _, err := db.Exec(`DELETE FROM user_prefs WHERE user_id=? AND key=?`, id, gptChatKey); err != nil {
		fail(w, 500, "Не получилось: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
