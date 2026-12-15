package main

import (
	"net/http"
	"strings"
)

// Кнопка «Ошибка» в верхней строке программы: сотрудник описывает, что случилось, программа прикладывает
// снимок экрана, и всё приходит администратору личным сообщением в «Сообщения» (нет администратора — директору).

// bugReportTo: кому придёт отчёт — первый работающий администратор, иначе директор (не сам отправитель).
func bugReportTo(from int64) (int64, string) {
	for _, role := range []string{"admin", "director"} {
		var id int64
		var name string
		if db.QueryRow(`SELECT id,name FROM users WHERE role=? AND active=1 AND deleted=0 AND id<>? ORDER BY id LIMIT 1`, role, from).Scan(&id, &name) == nil {
			return id, name
		}
	}
	return 0, ""
}

// POST /api/bugreport {text, view, files} — любой сотрудник.
func hBugReport(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Text  string  `json:"text"`
		View  string  `json:"view"`
		Files []int64 `json:"files"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	text := trunc(strings.TrimSpace(in.Text), 3000)
	if text == "" {
		fail(w, 400, "Опиши, что случилось")
		return
	}
	if u.Role == "admin" && u.AsBy == 0 {
		fail(w, 400, "Отчёты об ошибках приходят тебе. Проверить кнопку можно из учётки сотрудника («Войти как сотрудник»)")
		return
	}
	to, name := bugReportTo(u.ID)
	if to == 0 {
		fail(w, 400, "Некому отправить: в программе нет администратора")
		return
	}
	where := trunc(strings.TrimSpace(in.View), 80)
	if where == "" {
		where = "—"
	}
	body := "🐞 Ошибка в программе\n" + text + "\n\nРаздел: " + where + " · версия " + Version + " · " + now().Format("02.01.2006 15:04")
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO messages(room,sender_id,recipient_id,body,important,created_at) VALUES('dm',?,?,?,0,?)`, u.ID, to, body, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	if e := bindAttachments(tx, u, "msg", id, in.Files); e != "" {
		fail(w, 400, e)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, "отчёт об ошибке → "+name)
	writeJSON(w, map[string]any{"ok": true, "to": name})
}
