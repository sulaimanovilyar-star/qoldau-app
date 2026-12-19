package main

// «Лиды» у продажника (Илияр, 19.12.2026): только его клиенты, по статусам. Нажал на клиента — рядом открывается чат
// в его же WhatsApp, а новый лид сам переходит в «В работе». Раздаёт и передаёт лиды руководитель (salesleads.go).
// Руководитель отдела тоже продаёт: лиды, которые он взял себе, у него здесь же.

import (
	"net/http"
	"strconv"
	"strings"
)

func hMyLeads(w http.ResponseWriter, r *http.Request, u *User) {
	if !salesRole(u.Role) {
		fail(w, 403, "Раздел для отдела продаж")
		return
	}
	counts := map[string]int{}
	rows, err := db.Query(`SELECT CASE WHEN opened_at='' THEN 'new' ELSE status END AS st,COUNT(*) FROM sale_leads WHERE seller_id=? GROUP BY st`, u.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var k string
		var n int
		rows.Scan(&k, &n)
		counts[k] = n
	}
	rows.Close()
	q := r.URL.Query()
	where, args := `seller_id=?`, []any{u.ID}
	if s := strings.TrimSpace(q.Get("q")); s != "" { // поиск — по всем своим, в каком бы статусе клиент ни был
		c, a := slFindCond(s)
		where, args = where+c, append(args, a...)
	} else if st := q.Get("status"); st == "new" {
		where += ` AND opened_at=''`
	} else if slStatusName(st) != "" {
		where += ` AND opened_at<>'' AND status=?`
		args = append(args, st)
	}
	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sale_leads WHERE `+where, args...).Scan(&total); err != nil {
		fail(w, 500, err.Error())
		return
	}
	off, _ := strconv.Atoi(q.Get("offset"))
	l, err := slList(where+` ORDER BY max(given_at,opened_at,status_at) DESC, id DESC LIMIT ? OFFSET ?`, append(args, slPage, max(0, off))...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"rows": l, "total": total, "counts": counts, "statuses": slStatusList()})
}

// myLead: лид этого продажника; nil — ответ с ошибкой уже отправлен. Чужой и несуществующий не различаем.
func myLead(w http.ResponseWriter, r *http.Request, u *User) *saleLead {
	if !salesRole(u.Role) {
		fail(w, 403, "Раздел для отдела продаж")
		return nil
	}
	l, err := slScan(db.QueryRow(`SELECT `+slCols+` FROM sale_leads WHERE id=? AND seller_id=?`, pathID(r), u.ID))
	if err != nil {
		fail(w, 404, "Этот лид уже не у тебя: руководитель передал его другому")
		return nil
	}
	return l
}

// POST /api/my/leads/{id}/open: продажник нажал на клиента. Новый лид сам переходит в «В работе»; переданный от
// другого остаётся в своём статусе. Директор, который зашёл под учёткой сотрудника, за него лид не открывает.
func hMyLeadOpen(w http.ResponseWriter, r *http.Request, u *User) {
	l := myLead(w, r, u)
	if l == nil {
		return
	}
	if l.Status == "new" && u.AsBy == 0 {
		res, err := db.Exec(`UPDATE sale_leads SET opened_at=? WHERE id=? AND seller_id=? AND opened_at=''`, nowS(), l.ID, u.ID)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		if n, _ := res.RowsAffected(); n > 0 {
			slLog(db, l.ID, u.ID, "Продажник открыл лид")
		}
		db.QueryRow(`SELECT status FROM sale_leads WHERE id=?`, l.ID).Scan(&l.Status)
	}
	auditDetail(r, slTitle(l))
	writeJSON(w, map[string]any{"lead": l})
}

// POST /api/my/leads/{id}/status {status}
func hMyLeadStatus(w http.ResponseWriter, r *http.Request, u *User) {
	if l := myLead(w, r, u); l != nil {
		slSetStatus(w, r, u, l)
	}
}

// PATCH /api/my/leads/{id} {name}: продажник узнал, как зовут клиента. Телефон меняет руководитель.
func hMyLeadName(w http.ResponseWriter, r *http.Request, u *User) {
	l := myLead(w, r, u)
	if l == nil {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	name := trunc(strings.Join(strings.Fields(in.Name), " "), 120)
	if name == "" {
		fail(w, 400, "Напиши имя клиента")
		return
	}
	if _, err := db.Exec(`UPDATE sale_leads SET name=?,name_lc=? WHERE id=? AND seller_id=?`, name, strings.ToLower(name), l.ID, u.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if name != l.Name {
		slLog(db, l.ID, u.ID, "Имя: "+name)
	}
	auditDetail(r, slTitle(l)+" → "+name)
	writeJSON(w, map[string]any{"ok": true})
}

// slMineNew: сколько новых лидов отдали самому РОП. В числе раздела (slBadge) они вместе с теми, что ждут раздачи.
func slMineNew(u *User) (n int) {
	if u.Role == "rop" {
		db.QueryRow(`SELECT COUNT(*) FROM sale_leads WHERE seller_id=? AND opened_at=''`, u.ID).Scan(&n)
	}
	return
}
