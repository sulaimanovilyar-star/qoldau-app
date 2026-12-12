package main

import (
	"encoding/json"
	"io"
	"net/http"
)

// Личные настройки сотрудника, которые должны быть одинаковыми на любом компьютере:
// вкладки «Браузера» (какие открыты и какие закреплены). Хранятся на сервере.
var prefKeys = map[string]int{"webtabs": 32 << 10} // ключ → самый большой размер, байт

// GET /api/me/prefs/{key}
func hGetPref(w http.ResponseWriter, r *http.Request, u *User) {
	k := r.PathValue("key")
	if _, ok := prefKeys[k]; !ok {
		fail(w, 404, "Нет такой настройки")
		return
	}
	var v string
	if db.QueryRow(`SELECT value FROM user_prefs WHERE user_id=? AND key=?`, u.ID, k).Scan(&v) != nil {
		v = "null"
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, v)
}

// POST /api/me/prefs/{key} — тело запроса: значение (JSON).
func hPutPref(w http.ResponseWriter, r *http.Request, u *User) {
	k := r.PathValue("key")
	max, ok := prefKeys[k]
	if !ok {
		fail(w, 404, "Нет такой настройки")
		return
	}
	if u.AsBy != 0 {
		writeJSON(w, map[string]any{"ok": true}) // директор под учёткой сотрудника не меняет его вкладки
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, int64(max)+1))
	if err != nil || len(b) > max || !json.Valid(b) {
		fail(w, 400, "Слишком много вкладок или неверные данные")
		return
	}
	db.Exec(`INSERT INTO user_prefs(user_id,key,value) VALUES(?,?,?) ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value`, u.ID, k, string(b))
	writeJSON(w, map[string]any{"ok": true})
}
