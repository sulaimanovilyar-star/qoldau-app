package main

// «Журнал сайтов»: какие сайты сотрудник открывал во встроенном браузере и когда (таблица web_log в db.go).
// Пишем только домен и заголовок вкладки — ни содержимого страниц, ни форм, ни переписки.
// Запись идёт со страницы сотрудника (POST /api/me/weblog): база — на сервере директора, а окно сотрудника
// это только HTTP-клиент. Смотрит журнал директор или администратор (GET /api/weblog), и только из офиса.

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type webLogRow struct {
	ID      int64  `json:"id"`
	At      string `json:"at"`
	Who     string `json:"who"`
	Host    string `json:"host"`
	Title   string `json:"title"`
	Blocked bool   `json:"blocked"`
}

// hWebLogPut: страница сотрудника сообщает открытый (или закрытый правилами) сайт. Тело {host,title,blocked}.
func hWebLogPut(w http.ResponseWriter, r *http.Request, u *User) {
	if u.AsBy != 0 {
		writeJSON(w, map[string]any{"ok": true}) // директор под учёткой сотрудника — его заходы не записываем
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 2<<10))
	if err != nil || !json.Valid(b) {
		fail(w, 400, "Неверные данные")
		return
	}
	var in struct {
		Host    string `json:"host"`
		Title   string `json:"title"`
		Blocked bool   `json:"blocked"`
	}
	json.Unmarshal(b, &in)
	host := strings.ToLower(strings.TrimSpace(in.Host))
	host = strings.TrimPrefix(host, "www.")
	host = trunc(host, 120)
	// только домен: ни пути, ни пробелов (там мог бы быть адрес с токенами или содержимым)
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\?#") {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	writeWebLog(u.ID, host, trunc(strings.TrimSpace(in.Title), 300), in.Blocked)
	writeJSON(w, map[string]any{"ok": true})
}

// writeWebLog: добавить заход. Тот же сайт в пределах 2 минут не плодит строк — только обновляем заголовок.
func writeWebLog(uid int64, host, title string, blocked bool) {
	if host == "" {
		return
	}
	bl := b2i(blocked)
	var id int64
	var prevHost, at string
	var prevBl int
	err := db.QueryRow(`SELECT id,host,blocked,at FROM web_log WHERE user_id=? ORDER BY id DESC LIMIT 1`, uid).Scan(&id, &prevHost, &prevBl, &at)
	if err == nil && prevHost == host && prevBl == bl && now().Sub(parseTS(at)) < 2*time.Minute {
		if title != "" {
			db.Exec(`UPDATE web_log SET title=? WHERE id=?`, title, id)
		}
		return
	}
	db.Exec(`INSERT INTO web_log(at,user_id,host,title,blocked) VALUES(?,?,?,?,?)`, nowS(), uid, host, title, bl)
}

// hWebLog: журнал сайтов для директора/администратора. Фильтры: сотрудник, период, поиск, открытые/закрытые.
func hWebLog(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	where := []string{"1=1"}
	args := []any{}
	if v, err := strconv.ParseInt(q.Get("user"), 10, 64); err == nil {
		where = append(where, "user_id=?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where = append(where, "(host LIKE ? OR title LIKE ?)")
		like := "%" + v + "%"
		args = append(args, like, like)
	}
	if v, ok := parseDay(q.Get("from")); ok {
		where = append(where, "at>=?")
		args = append(args, v.Format(tsLayout))
	}
	if v, ok := parseDay(q.Get("to")); ok {
		where = append(where, "at<?")
		args = append(args, v.AddDate(0, 0, 1).Format(tsLayout))
	}
	switch q.Get("kind") {
	case "open":
		where = append(where, "blocked=0")
	case "blocked":
		where = append(where, "blocked=1")
	}
	off, _ := strconv.Atoi(q.Get("offset"))
	if off < 0 {
		off = 0
	}
	cond := strings.Join(where, " AND ")
	var total int
	db.QueryRow(`SELECT COUNT(*) FROM web_log WHERE `+cond, args...).Scan(&total)
	rows, err := db.Query(`SELECT id,at,user_id,host,title,blocked FROM web_log WHERE `+cond+` ORDER BY id DESC LIMIT 200 OFFSET ?`, append(args, off)...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	names := map[int64]string{}
	nr, _ := db.Query(`SELECT id,name FROM users`)
	for nr.Next() {
		var id int64
		var n string
		nr.Scan(&id, &n)
		names[id] = n
	}
	nr.Close()
	out := []webLogRow{}
	for rows.Next() {
		var a webLogRow
		var uid int64
		var bl int
		rows.Scan(&a.ID, &a.At, &uid, &a.Host, &a.Title, &bl)
		a.Blocked = bl == 1
		a.Who = names[uid]
		if a.Who == "" {
			a.Who = "неизвестный"
		}
		out = append(out, a)
	}
	writeJSON(w, map[string]any{"rows": out, "total": total, "offset": off})
}
