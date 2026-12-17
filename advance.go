package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Раздел «Аванс» (перенос из Бугмашины). Сотрудник просит аванс, директор или администратор
// одобряет, отклоняет и отмечает «Выплачено». Выплаченный аванс вычитается из зарплаты месяца
// («Зарплата и премии» → «Аванс», «К выплате»). Отмена выплаты возвращает заявку в «Одобрено».

func init() {
	auditNames["POST /api/advances/give"] = "Записал сотруднику выданный аванс"
}

var AdvanceStatusNames = map[string]string{"pending": "Ждёт решения", "approved": "Одобрено", "rejected": "Отклонено", "paid": "Выплачено", "cancelled": "Отменена"}

type Advance struct {
	ID         int64  `json:"id"`
	UserID     *int64 `json:"user_id"`
	Name       string `json:"name"` // имя сотрудника (у перенесённых из Бугмашины — как там)
	Amount     int64  `json:"amount"`
	Comment    string `json:"comment"`
	Method     string `json:"method"` // cash или kaspi
	KaspiPhone string `json:"kaspi_phone"`
	Urgent     bool   `json:"urgent"`
	Week       string `json:"week"`  // понедельник недели
	Month      string `json:"month"` // расчётный месяц
	Status     string `json:"status"`
	Reason     string `json:"reason"` // причина отказа
	CreatedAt  string `json:"created_at"`
	DecidedAt  string `json:"decided_at"`
	DecidedBy  string `json:"decided_by"`
	PaidAt     string `json:"paid_at"`
	Imported   bool   `json:"imported"`
}

// weekOf: понедельник недели, в которую попадает день.
func weekOf(t time.Time) string {
	wd := int(t.Weekday())
	if wd == 0 {
		wd = 7
	}
	return t.AddDate(0, 0, 1-wd).Format(dayLayout)
}

const advanceCols = `a.id,a.user_id,COALESCE(u.name,a.emp_name),a.amount,a.comment,a.method,a.kaspi_phone,a.urgent,a.week,a.month,a.status,a.reason,a.created_at,a.decided_at,COALESCE(d.name,''),a.paid_at,a.ext_id<>''`

func loadAdvances(where string, args ...any) ([]*Advance, error) {
	rows, err := db.Query(`SELECT `+advanceCols+` FROM advances a LEFT JOIN users u ON u.id=a.user_id LEFT JOIN users d ON d.id=a.decided_by `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Advance{}
	for rows.Next() {
		a := &Advance{}
		var uid sql.NullInt64
		if err := rows.Scan(&a.ID, &uid, &a.Name, &a.Amount, &a.Comment, &a.Method, &a.KaspiPhone, &a.Urgent, &a.Week, &a.Month, &a.Status, &a.Reason, &a.CreatedAt, &a.DecidedAt, &a.DecidedBy, &a.PaidAt, &a.Imported); err != nil {
			return nil, err
		}
		if uid.Valid {
			a.UserID = &uid.Int64
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// advancesPaid: сколько аванса выплачено сотруднику за месяц (вычитается из зарплаты).
func advancesPaid(uid int64, month string) int {
	var n int
	db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM advances WHERE user_id=? AND month=? AND status='paid'`, uid, month).Scan(&n)
	return n
}

type advState struct {
	Status   string `json:"status"` // green, yellow, red — как в Бугмашине
	Reason   string `json:"reason"`
	Blocked  bool   `json:"blocked"`
	Week     string `json:"week"`
	CanAsk   bool   `json:"can_ask"`
	Limit    int    `json:"limit"` // лимит в неделю, 0 — без лимита
	TakenWk  int64  `json:"taken_week"`
	Pending  bool   `json:"pending"`
	PaidWeek bool   `json:"paid_week"`
}

func advanceState(uid int64) advState {
	st := advState{Status: "green", Week: weekOf(now()), CanAsk: true, Limit: settingInt("adv_week_limit")}
	var blocked int
	var reason string
	db.QueryRow(`SELECT adv_blocked, adv_reason FROM users WHERE id=?`, uid).Scan(&blocked, &reason)
	var pend, paid int
	db.QueryRow(`SELECT COALESCE(SUM(CASE WHEN status IN ('pending','approved') THEN 1 END),0), COALESCE(SUM(CASE WHEN status='paid' THEN 1 END),0),
		COALESCE(SUM(CASE WHEN status IN ('pending','approved','paid') THEN amount END),0) FROM advances WHERE user_id=? AND week=?`, uid, st.Week).Scan(&pend, &paid, &st.TakenWk)
	st.Pending, st.PaidWeek = pend > 0, paid > 0
	switch {
	case blocked == 1:
		st.Status, st.Blocked, st.CanAsk = "red", true, false
		st.Reason = reason
		if st.Reason == "" {
			st.Reason = "Аванс закрыт директором"
		}
	case st.Pending:
		st.Status, st.CanAsk = "yellow", false
		st.Reason = "У тебя уже есть заявка, которая ждёт решения"
	case st.PaidWeek:
		st.Status = "yellow"
		st.Reason = "Аванс за эту неделю уже выплачен"
	}
	return st
}

// hMyAdvance: сотрудник видит свои заявки и может ли попросить ещё.
func hMyAdvance(w http.ResponseWriter, r *http.Request, u *User) {
	l, err := loadAdvances(`WHERE a.user_id=? ORDER BY a.id DESC LIMIT 100`, u.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"state": advanceState(u.ID), "rows": l, "status_names": AdvanceStatusNames})
}

func hAskAdvance(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "adv", u.ID)() // две заявки сразу не пройдут, даже если нажать много раз (keylock.go)
	if u.IsDirector() {
		fail(w, 400, "Аванс просит сотрудник")
		return
	}
	var in struct {
		Amount     int64  `json:"amount"`
		Comment    string `json:"comment"`
		Method     string `json:"method"`
		KaspiPhone string `json:"kaspi_phone"`
		Urgent     bool   `json:"urgent"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.Amount <= 0 || in.Amount > 100_000_000 {
		fail(w, 400, "Укажи сумму больше нуля")
		return
	}
	if in.Method != "kaspi" {
		in.Method = "cash"
	}
	in.KaspiPhone = trunc(strings.TrimSpace(in.KaspiPhone), 30)
	if in.Method == "kaspi" && len(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, in.KaspiPhone)) < 10 {
		fail(w, 400, "Укажи номер Kaspi для перевода")
		return
	}
	st := advanceState(u.ID)
	if !st.CanAsk {
		fail(w, 400, st.Reason)
		return
	}
	// сумма любая: ни недельного лимита, ни «не больше начисленного за месяц» (Iliyar, 2026-12-18) —
	// решает директор, одобряя заявку. Остались: одна заявка ждёт решения за раз и «Аванс закрыт» директором.
	month := now().Format("2006-01")
	res, err := db.Exec(`INSERT INTO advances(user_id,amount,comment,method,kaspi_phone,urgent,week,month,status,created_at) VALUES(?,?,?,?,?,?,?,?,'pending',?)`,
		u.ID, in.Amount, trunc(strings.TrimSpace(in.Comment), 300), in.Method, in.KaspiPhone, b2i(in.Urgent), st.Week, month, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"id": id})
}

// hCancelAdvance: сотрудник отзывает свою заявку, пока по ней не решили.
func hCancelAdvance(w http.ResponseWriter, r *http.Request, u *User) {
	res, _ := db.Exec(`UPDATE advances SET status='cancelled', decided_at=? WHERE id=? AND user_id=? AND status='pending'`, nowS(), pathID(r), u.ID)
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 400, "Отменить можно только свою заявку, по которой ещё не решили")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// hAdvances: все заявки для директора.
func hAdvances(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	if v := q.Get("user"); v != "" {
		where, args = append(where, "a.user_id=?"), append(args, v)
	}
	if v := q.Get("status"); v != "" {
		where, args = append(where, "a.status=?"), append(args, v)
	}
	if v := q.Get("month"); v != "" {
		where, args = append(where, "a.month=?"), append(args, v)
	}
	if v := q.Get("week"); v != "" {
		where, args = append(where, "a.week=?"), append(args, v)
	}
	l, err := loadAdvances(`WHERE `+strings.Join(where, " AND ")+` ORDER BY CASE a.status WHEN 'pending' THEN 0 WHEN 'approved' THEN 1 ELSE 2 END, a.urgent DESC, a.id DESC LIMIT 1000`, args...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	wk, mon := weekOf(now()), now().Format("2006-01")
	tiles := map[string]int64{}
	rows, err := db.Query(`SELECT status,amount,week,month FROM advances`)
	if err == nil {
		weeks, months := map[string]bool{}, map[string]bool{}
		for rows.Next() {
			var st, w2, m2 string
			var a int64
			rows.Scan(&st, &a, &w2, &m2)
			switch {
			case st == "pending":
				tiles["pending"] += a
				tiles["pending_n"]++
			case st == "approved":
				tiles["approved"] += a
				tiles["approved_n"]++
			}
			if st == "paid" && w2 == wk {
				tiles["paid_week"] += a
				tiles["paid_week_n"]++
			}
			if st == "paid" && m2 == mon {
				tiles["paid_month"] += a
				tiles["paid_month_n"]++
			}
			weeks[w2], months[m2] = true, true
		}
		rows.Close()
		ws, ms := keysOf(weeks), keysOf(months)
		sort.Sort(sort.Reverse(sort.StringSlice(ws)))
		sort.Sort(sort.Reverse(sort.StringSlice(ms)))
		type emp struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Role    string `json:"role"`
			Blocked bool   `json:"blocked"`
			Reason  string `json:"reason"`
			Last    string `json:"last"`
			Month   int64  `json:"paid_month"`
		}
		emps := []emp{}
		er, qerr := db.Query(`SELECT u.id,u.name,u.role,u.adv_blocked,u.adv_reason,COALESCE((SELECT MAX(created_at) FROM advances WHERE user_id=u.id),''),
			COALESCE((SELECT SUM(amount) FROM advances WHERE user_id=u.id AND status='paid' AND month=?),0)
			FROM users u WHERE u.deleted=0 AND u.active=1 AND u.role NOT IN ('director','admin','pending') ORDER BY u.name`, mon)
		if qerr != nil {
			fail(w, 500, "Не прочитались сотрудники: "+qerr.Error())
			return
		}
		for er.Next() {
			var e emp
			er.Scan(&e.ID, &e.Name, &e.Role, &e.Blocked, &e.Reason, &e.Last, &e.Month)
			emps = append(emps, e)
		}
		er.Close()
		writeJSON(w, map[string]any{"rows": l, "tiles": tiles, "week": wk, "month": mon, "weeks": ws, "months": ms, "employees": emps,
			"status_names": AdvanceStatusNames, "week_limit": settingInt("adv_week_limit")})
		return
	}
	fail(w, 500, err.Error())
}

// hAdvanceDecide: одобрить, отклонить, «выплачено» или отменить выплату.
func hAdvanceDecide(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Action string `json:"action"` // approve, reject, pay, unpay
		Reason string `json:"reason"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	var st string
	var uid sql.NullInt64
	var amount int64
	if db.QueryRow(`SELECT status,user_id,amount FROM advances WHERE id=?`, pathID(r)).Scan(&st, &uid, &amount) != nil {
		fail(w, 404, "Заявка не найдена")
		return
	}
	next, from := "", []string{}
	switch in.Action {
	case "approve":
		next, from = "approved", []string{"pending"}
	case "reject":
		next, from = "rejected", []string{"pending", "approved"}
	case "pay":
		next, from = "paid", []string{"pending", "approved"}
	case "unpay":
		next, from = "approved", []string{"paid"}
	default:
		fail(w, 400, "Неизвестное действие")
		return
	}
	ok := false
	for _, f := range from {
		ok = ok || f == st
	}
	if !ok {
		fail(w, 400, "Заявка уже в статусе «"+AdvanceStatusNames[st]+"»: обнови страницу")
		return
	}
	paidAt := ""
	if next == "paid" {
		paidAt = nowS()
	}
	reason := ""
	if next == "rejected" {
		reason = trunc(strings.TrimSpace(in.Reason), 300)
	}
	res, _ := db.Exec(`UPDATE advances SET status=?, reason=?, decided_at=?, decided_by=?, paid_at=? WHERE id=? AND status=?`, next, reason, nowS(), u.ID, paidAt, pathID(r), st)
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 409, "Заявку только что изменили: обнови страницу")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "status": next})
}

// hAdvanceBlock: закрыть или открыть аванс сотруднику.
func hAdvanceBlock(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Blocked bool   `json:"blocked"`
		Reason  string `json:"reason"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	res, _ := db.Exec(`UPDATE users SET adv_blocked=?, adv_reason=? WHERE id=? AND role NOT IN ('director','admin')`, b2i(in.Blocked), trunc(strings.TrimSpace(in.Reason), 200), pathID(r))
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Сотрудник не найден")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- перенос заявок на аванс из Бугмашины (выгрузка app_state) ----------

type bmAdvance struct {
	ID         jstr  `json:"id"`
	EmployeeID jstr  `json:"employeeId"`
	Amount     jnum  `json:"amount"`
	Comment    jstr  `json:"comment"`
	Request    jnum  `json:"requestDate"`
	Payment    jnum  `json:"paymentDate"`
	Month      jstr  `json:"payrollMonth"`
	Week       jstr  `json:"payrollWeek"`
	Status     jstr  `json:"status"`
	Reason     jstr  `json:"rejectedReason"`
	Method     jstr  `json:"payoutMethod"`
	Kaspi      jstr  `json:"kaspiPhone"`
	Urgent     jbool `json:"urgent"`
}

func msTime(n jnum) string {
	if n <= 0 {
		return ""
	}
	return time.UnixMilli(int64(n)).In(time.Local).Format("2006-01-02 15:04:05")
}

func hAdvancesImport(w http.ResponseWriter, r *http.Request, u *User) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "Файл не получен (не больше 64 МБ)")
		return
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil {
		fail(w, 400, "Файл не прочитался")
		return
	}
	m, err := bmState(data)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	var list []bmAdvance
	b, _ := json.Marshal(m["advanceRequests"])
	json.Unmarshal(b, &list)
	if len(list) == 0 {
		fail(w, 400, "В файле нет заявок на аванс")
		return
	}
	emps := map[string]string{}
	var el []bmEmployee
	b, _ = json.Marshal(m["employees"])
	json.Unmarshal(b, &el)
	for _, e := range el {
		emps[string(e.ID)] = string(e.Name)
	}
	users := map[string]int64{} // ФИО → сотрудник Qoldau (только однозначное совпадение)
	dup := map[string]bool{}
	ur, _ := db.Query(`SELECT id,name FROM users WHERE deleted=0`)
	for ur.Next() {
		var id int64
		var n string
		ur.Scan(&id, &n)
		k := normName(n)
		if _, ok := users[k]; ok {
			dup[k] = true
		}
		users[k] = id
	}
	ur.Close()
	have := map[string]bool{}
	er, _ := db.Query(`SELECT ext_id FROM advances WHERE ext_id<>''`)
	for er.Next() {
		var x string
		er.Scan(&x)
		have[x] = true
	}
	er.Close()
	type rep struct {
		Total     int      `json:"total"`
		New       int      `json:"new"`
		Matched   int      `json:"matched"` // нашлись среди сотрудников Qoldau
		Paid      int64    `json:"paid"`
		Unmatched []string `json:"unmatched"`
		Done      bool     `json:"done"`
	}
	out := rep{Unmatched: []string{}}
	seenName := map[string]bool{}
	commit := r.FormValue("commit") == "1"
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	for _, x := range list {
		if x.ID == "" {
			continue
		}
		out.Total++
		name := emps[string(x.EmployeeID)]
		if name == "" {
			name = "сотрудник Бугмашины"
		}
		var uid any
		if id, ok := users[normName(name)]; ok && !dup[normName(name)] {
			uid = id
			out.Matched++
		} else if !seenName[name] {
			seenName[name] = true
			out.Unmatched = append(out.Unmatched, name)
		}
		st := string(x.Status)
		if AdvanceStatusNames[st] == "" {
			st = "pending"
		}
		if st == "paid" {
			out.Paid += x.Amount.money()
		}
		if have[string(x.ID)] {
			continue
		}
		out.New++
		created := msTime(x.Request)
		day := now()
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", created, time.Local); err == nil {
			day = t
		}
		week := string(x.Week)
		if !validDay(week) {
			week = weekOf(day)
		}
		month := string(x.Month)
		if !validDay(month + "-01") {
			month = day.Format("2006-01")
		}
		method := "cash"
		if x.Method == "kaspi" {
			method = "kaspi"
		}
		if commit {
			_, err := tx.Exec(`INSERT INTO advances(ext_id,user_id,emp_name,amount,comment,method,kaspi_phone,urgent,week,month,status,reason,created_at,decided_at,paid_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(ext_id) WHERE ext_id<>'' DO NOTHING`,
				string(x.ID), uid, trunc(name, 200), x.Amount.money(), trunc(string(x.Comment), 300), method, trunc(string(x.Kaspi), 30), b2i(bool(x.Urgent)),
				week, month, st, trunc(string(x.Reason), 300), created, msTime(x.Payment), msTime(x.Payment))
			if err != nil {
				fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
				return
			}
		}
	}
	if commit {
		if err := tx.Commit(); err != nil {
			fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
			return
		}
		out.Done = true
	}
	sort.Strings(out.Unmatched)
	writeJSON(w, out)
}

// hGiveAdvance: директор или администратор сам записывает сотруднику выданный аванс — «Зарплата» → сотрудник →
// «Аванс» (Iliyar, 2026-12-18): сотрудник забыл попросить, деньги дали лично и т. п. Запись сразу «Выплачено»
// и вычитается из зарплаты месяца так же, как аванс по заявке; ошибочную — «Отменить выплату» в «Заявках на аванс».
func hGiveAdvance(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		UserID  int64  `json:"user_id"`
		Amount  int64  `json:"amount"`
		Method  string `json:"method"`
		Comment string `json:"comment"`
		Month   string `json:"month"` // месяц зарплаты, из которой вычесть (ГГГГ-ММ); пусто — текущий
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	var role string
	var active, deleted int
	if db.QueryRow(`SELECT role,active,deleted FROM users WHERE id=?`, in.UserID).Scan(&role, &active, &deleted) != nil || deleted == 1 {
		fail(w, 404, "Сотрудник не найден")
		return
	}
	if fullRole(role) || role == "pending" {
		fail(w, 400, "Аванс записывается сотруднику, не директору")
		return
	}
	if in.Amount <= 0 || in.Amount > 100_000_000 {
		fail(w, 400, "Укажи сумму больше нуля")
		return
	}
	month := now().Format("2006-01")
	if in.Month != "" {
		if !validDay(in.Month + "-01") {
			fail(w, 400, "Неверный месяц")
			return
		}
		month = in.Month
	}
	if in.Method != "kaspi" {
		in.Method = "cash"
	}
	note := strings.TrimSpace(in.Comment)
	if note == "" {
		note = "записал " + u.Name
	} else {
		note += " (записал " + u.Name + ")"
	}
	res, err := db.Exec(`INSERT INTO advances(user_id,amount,comment,method,week,month,status,created_at,decided_at,decided_by,paid_at) VALUES(?,?,?,?,?,?,'paid',?,?,?,?)`,
		in.UserID, in.Amount, trunc(note, 300), in.Method, weekOf(now()), month, nowS(), nowS(), u.ID, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"ok": true, "id": id})
}
