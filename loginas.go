package main

import (
	"fmt"
	"net/http"
)

// «Войти как сотрудник»: директор или администратор открывает программу глазами сотрудника, не зная его пароля.
// Пароли при этом нигде не показываются. Сотруднику сразу приходит сообщение от директора,
// а в «Журнал» пишется, кто, когда и под чьей учёткой был. Своё рабочее время сотрудника
// этот вход не трогает (не отмечает приход, не закрывает день), WhatsApp и браузер сотрудника
// на компьютере директора не открываются. Выход — кнопка «Вернуться к себе».

// POST /api/users/{id}/login-as
func hLoginAs(w http.ResponseWriter, r *http.Request, u *User) {
	if !fullRole(u.Role) || u.AsBy != 0 {
		fail(w, 403, "Входить под учёткой сотрудника может только директор или администратор")
		return
	}
	t, err := loadUser(pathID(r))
	if err != nil || !t.Active || t.Role == "pending" || fullRole(t.Role) {
		fail(w, 400, "Можно войти только под учёткой работающего сотрудника (не директора и не администратора)")
		return
	}
	var deleted int
	db.QueryRow(`SELECT deleted FROM users WHERE id=?`, t.ID).Scan(&deleted)
	if deleted == 1 || !t.HasPass {
		fail(w, 400, "У этой учётки нет пароля или она удалена: войти под ней нельзя")
		return
	}
	back := sessionKey(r) // запись входа директора (отпечаток): по ней он вернётся к себе
	tok := newToken()
	if _, err := db.Exec(`INSERT INTO sessions(token,user_id,created_at,last_seen,ip,as_by,back_token) VALUES(?,?,?,?,?,?,?)`,
		tokenKey(tok), t.ID, nowS(), nowS(), clientIP(r).String(), u.ID, back); err != nil {
		fail(w, 500, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeAudit(u.ID, clientIP(r).String(), "Вошёл под учёткой сотрудника", nil, t.Name, true)
	// уведомление сотруднику: личное сообщение от директора (видно в «Сообщениях» со значком)
	who := "Директор"
	if u.Role == "admin" {
		who = "Администратор"
	}
	body := fmt.Sprintf("%s зашёл в твою учётку Qoldau в %s, чтобы посмотреть или помочь с работой. Это записано в журнал.", who, now().Format("15:04"))
	// sys=1: сотрудник его видит, а у директора этот человек не появляется в списке переписок
	db.Exec(`INSERT INTO messages(room,sender_id,recipient_id,body,important,created_at,sys) VALUES('dm',?,?,?,0,?,1)`, u.ID, t.ID, body, nowS())
	writeJSON(w, map[string]any{"ok": true, "name": t.Name})
}

// POST /api/login-as/back
func hLoginAsBack(w http.ResponseWriter, r *http.Request, u *User) {
	if u.AsBy == 0 {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	loginAsBack(w, r, u)
}

// loginAsBack закрывает вход под учёткой сотрудника и возвращает директора в его собственный вход.
func loginAsBack(w http.ResponseWriter, r *http.Request, u *User) {
	back := ""
	if k := sessionKey(r); k != "" {
		db.QueryRow(`SELECT back_token FROM sessions WHERE token=?`, k).Scan(&back)
		db.Exec(`DELETE FROM sessions WHERE token=?`, k)
	}
	writeAudit(u.AsBy, clientIP(r).String(), "Вышел из учётки сотрудника", nil, u.Name, true)
	var n int
	if back != "" {
		db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token=? AND user_id=? AND as_by IS NULL`, back, u.AsBy).Scan(&n)
	}
	if n == 0 { // свой вход директора уже истёк — просто выходим
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
		writeJSON(w, map[string]any{"ok": true, "back": false})
		return
	}
	// в базе только отпечаток прежнего ключа директора: прежний вход закрываем и открываем ему новый
	db.Exec(`DELETE FROM sessions WHERE token=?`, back)
	setSession(w, r, u.AsBy)
	writeJSON(w, map[string]any{"ok": true, "back": true})
}
