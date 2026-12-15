package main

// «Показать пароль»: сотрудник забыл пароль — администратор смотрит его и присылает сотруднику.
// Пароли сотрудникам ставит только администратор (passEditor, auth.go), сами сотрудники их не меняют,
// поэтому пароль, который он поставил, и есть текущий. Программа запоминает его зашифрованным ключом
// документов (data\secret.key, лежит отдельно от базы) и привязывает к учётке: копия чужой строки не
// откроется. Показывает только администратору (директору — если администратора нет), после ввода
// его собственного пароля; каждый просмотр пишется в «Журнал». Пароли директора и администраторов
// не запоминаются. Если ключ документов не загружен, пароль не запоминается совсем (открытым — никогда).

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
)

const passViewPrefix = "pv1:"

func passViewAAD(id int64) []byte { return []byte("qoldau-staff-pass:" + strconv.FormatInt(id, 10)) }

// passViewSeal: зашифрованный пароль для учётки id ("" — запомнить нельзя: нет ключа).
func passViewSeal(id int64, p string) string {
	if p == "" {
		return ""
	}
	a, err := gcm()
	if err != nil {
		return ""
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return ""
	}
	return passViewPrefix + base64.RawStdEncoding.EncodeToString(a.Seal(nonce, nonce, []byte(p), passViewAAD(id)))
}

// passViewOpen: пароль обратно (false — не запомнен или не открывается).
func passViewOpen(id int64, s string) (string, bool) {
	if !strings.HasPrefix(s, passViewPrefix) {
		return "", false
	}
	a, err := gcm()
	if err != nil {
		return "", false
	}
	b, err := base64.RawStdEncoding.DecodeString(s[len(passViewPrefix):])
	if err != nil || len(b) < a.NonceSize() {
		return "", false
	}
	out, err := a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], passViewAAD(id))
	if err != nil {
		return "", false
	}
	return string(out), true
}

// passViewFor: что записать в users.pass_view, когда me ставит пароль p учётке id.
// Запоминаем только пароль сотрудника от того, кто ставит пароли (администратора).
func passViewFor(id int64, p string, me *User) string {
	var role string
	db.QueryRow(`SELECT role FROM users WHERE id=?`, id).Scan(&role)
	if fullRole(role) || role == "pending" || !passEditor(me) {
		return ""
	}
	return passViewSeal(id, p)
}

// POST /api/users/{id}/password-view {password: свой пароль администратора} → {login, password}
func hPassView(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Пароли сотрудников видит только администратор")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if m := checkOwnPassword(r, u, in.Password); m != "" {
		fail(w, 400, m)
		return
	}
	id := pathID(r)
	t, err := loadUser(id)
	var view string
	var deleted int
	db.QueryRow(`SELECT pass_view, deleted FROM users WHERE id=?`, id).Scan(&view, &deleted)
	if err != nil || deleted == 1 || fullRole(t.Role) || t.Role == "pending" {
		fail(w, 404, "Учётка не найдена")
		return
	}
	p, ok := passViewOpen(id, view)
	if !ok {
		fail(w, 404, "Этот пароль программа не знает: его поставили раньше, чем появилась кнопка «Показать пароль». Поставь сотруднику новый («Новый пароль») — его потом можно будет посмотреть здесь")
		return
	}
	writeAudit(u.ID, clientIP(r).String(), "Посмотрел пароль сотрудника", nil, t.Name+", логин "+t.Login, true)
	writeJSON(w, map[string]any{"login": t.Login, "name": t.Name, "password": p})
}
