package main

// «Аналитика» в CRM (Илияр, 19.12.2026): кто как работает — лиды, звонки, продажи и рабочие дни за выбранное время.
// Руководитель видит свой отдел, директор и администратор — все отделы и каждый отдельно (slScope).
//
// Откуда числа: лиды — sale_leads и их история; разговоры — sale_calls; договоры и оплаты — «Продажи» (как в «Отделе
// продаж»: расторгнутые не считаются, возвраты вычитаются); рабочие дни и опоздания — учёт времени.
// Времена «до раздачи» и «до открытия» — середина (медиана): одна забытая на ночь заявка её не портит.

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const slStuckDays = 3 // клиент «завис»: ни смены статуса, ни звонка столько дней

type statRow struct {
	ID      int64      `json:"id"`
	Name    string     `json:"name"`
	DeptID  int64      `json:"dept_id"`
	Head    bool       `json:"head,omitempty"`
	Sells   bool       `json:"sells,omitempty"`
	Gone    bool       `json:"gone,omitempty"`
	Live    *Live      `json:"live,omitempty"`
	Leads   int        `json:"leads"`    // получил лидов за это время
	OpenMin int        `json:"open_min"` // за сколько минут обычно открывает новый лид; -1 — не по чему считать
	Active  int        `json:"active"`   // клиентов в работе сейчас
	Stuck   int        `json:"stuck"`    // из них без движения 3 дня и больше
	Won     int        `json:"won"`
	Lost    int        `json:"lost"`
	Calls   int        `json:"calls"`
	Talk    int64      `json:"talk"` // секунд разговора
	Deals   int        `json:"deals"`
	Amount  int64      `json:"amount"`
	Paid    int64      `json:"paid"`
	Days    int        `json:"days"` // дней на работе
	Late    int        `json:"late"`
	Idle    int        `json:"idle"`          // минут на работе без звонков, только красный таймер; -1 — не считается
	IdleN   int        `json:"idle_n"`        // сколько таких отрезков
	Now     *slIdleNow `json:"now,omitempty"` // таймер сейчас
	Today   int        `json:"today"`         // звонков сегодня
	opens   []int
}

type statDept struct {
	statRow
	New     int `json:"new"`      // пришло новых лидов
	Wait    int `json:"wait"`     // ждут раздачи сейчас
	GiveMin int `json:"give_min"` // за сколько минут обычно отдают продажнику
	gives   []int
}

type statDay struct {
	Day   string `json:"day"`
	Leads int    `json:"leads"`
	Calls int    `json:"calls"`
	Talk  int64  `json:"talk"`
	Paid  int64  `json:"paid"`
	Idle  int    `json:"idle"`
}

func median(l []int) int {
	if len(l) == 0 {
		return -1
	}
	slices.Sort(l)
	return l[len(l)/2]
}

func minutesBetween(a, b string) (int, bool) {
	x, y := parseTS(a), parseTS(b)
	if x.IsZero() || y.IsZero() || y.Before(x) {
		return 0, false
	}
	return int(y.Sub(x).Minutes()), true
}

// statPeriod: дни с … по …; не больше года. По умолчанию — с начала месяца по сегодня.
func statPeriod(r *http.Request) (from, to string) {
	q := r.URL.Query()
	today := todayS()
	from, to = q.Get("from"), q.Get("to")
	if !validDay(to) || to > today {
		to = today
	}
	if !validDay(from) || from > to {
		from = to[:8] + "01"
	}
	if a, b := hm(from, "00:00"), hm(to, "00:00"); b.Sub(a) > 366*24*time.Hour {
		from = b.AddDate(-1, 0, 0).Format(dayLayout)
	}
	return
}

// GET /api/leads/stats?dept=&seller=&from=&to=
func hSaleStats(w http.ResponseWriter, r *http.Request, u *User) {
	all := slScope(w, u)
	if all == nil {
		return
	}
	num := func(k string) int64 { n, _ := strconv.ParseInt(r.URL.Query().Get(k), 10, 64); return max(0, n) }
	from, to := statPeriod(r)
	in := func(ts string) bool { return len(ts) >= 10 && ts[:10] >= from && ts[:10] <= to }
	depts := []*slDept{}
	var ids []string
	for _, d := range all {
		if want := num("dept"); want == 0 || want == d.ID {
			depts = append(depts, d)
			ids = append(ids, strconv.FormatInt(d.ID, 10))
		}
	}
	bad := func(err error) bool {
		if err != nil {
			fail(w, 500, err.Error())
		}
		return err != nil
	}
	list, err := slSellers(depts)
	if bad(err) {
		return
	}
	slSetIdle(list)
	only := num("seller")
	// строка — продажник в отделе: кто перешёл, есть в обоих, и числа отдела одни и те же, смотреть его отдельно или со всеми
	rows := []*statRow{}
	by := map[[2]int64]*statRow{}
	add := func(x *statRow) *statRow {
		by[[2]int64{x.DeptID, x.ID}] = x
		rows = append(rows, x)
		return x
	}
	for _, s := range list {
		if only == 0 || s.ID == only {
			live := s.Live
			add(&statRow{ID: s.ID, Name: s.Name, DeptID: s.DeptID, Head: s.Head, Sells: s.Sells, Gone: s.Gone, Live: &live, Now: s.Idle, Idle: -1})
		}
	}
	dsum := map[int64]*statDept{}
	dlist := []*statDept{}
	for _, d := range depts {
		x := &statDept{statRow: statRow{ID: d.ID, Name: d.Name, DeptID: d.ID}, Wait: d.Wait}
		dsum[d.ID] = x
		dlist = append(dlist, x)
	}
	days := map[string]*statDay{}
	out := []*statDay{}
	for t := hm(from, "00:00"); t.Format(dayLayout) <= to; t = t.AddDate(0, 0, 1) {
		x := &statDay{Day: t.Format(dayLayout)}
		days[x.Day] = x
		out = append(out, x)
	}
	status := map[string]int{}

	if len(ids) > 0 {
		where := ` WHERE dept_id IN (` + strings.Join(ids, ",") + `)`
		// последний разговор с каждым клиентом: звонок — тоже движение
		lastCall := map[string]string{}
		cr, err := db.Query(`SELECT phone,MAX(started_at) FROM sale_calls WHERE phone<>'' GROUP BY phone`)
		if bad(err) {
			return
		}
		for cr.Next() {
			var p, at string
			cr.Scan(&p, &at)
			lastCall[p] = at
		}
		cr.Close()
		// когда лид отдали в первый раз (потом его могли передать другому)
		gave := map[int64]string{}
		gr, err := db.Query(`SELECT lead_id,MIN(at) FROM sale_leads_log WHERE what LIKE 'Отдан %' OR what LIKE 'Программа сама %' GROUP BY lead_id`)
		if bad(err) {
			return
		}
		for gr.Next() {
			var id int64
			var at string
			gr.Scan(&id, &at)
			gave[id] = at
		}
		gr.Close()
		still := now().AddDate(0, 0, -slStuckDays).Format(tsLayout)
		lr, err := db.Query(`SELECT id,dept_id,IFNULL(seller_id,0),phone,status,created_at,given_at,opened_at,status_at FROM sale_leads` + where)
		if bad(err) {
			return
		}
		for lr.Next() {
			var id, dept, seller int64
			var phone, st, created, given, opened, changed string
			lr.Scan(&id, &dept, &seller, &phone, &st, &created, &given, &opened, &changed)
			d, s := dsum[dept], by[[2]int64{dept, seller}]
			if only != 0 && s == nil {
				continue
			}
			if in(created) {
				d.New++
				if only == 0 {
					days[created[:10]].Leads++
				}
			}
			if g := gave[id]; in(g) {
				if m, ok := minutesBetween(created, g); ok {
					d.gives = append(d.gives, m)
				}
			}
			if seller == 0 {
				continue
			}
			if opened == "" {
				status["new"]++
			} else {
				status[st]++
			}
			if s == nil {
				continue
			}
			if in(given) {
				s.Leads++
				if only != 0 {
					days[given[:10]].Leads++
				}
			}
			if in(opened) {
				if m, ok := minutesBetween(given, opened); ok {
					s.opens = append(s.opens, m)
					d.opens = append(d.opens, m)
				}
			}
			switch {
			case opened != "" && st == "won":
				if in(changed) {
					s.Won++
				}
			case opened != "" && st == "lost":
				if in(changed) {
					s.Lost++
				}
			default:
				s.Active++
				if max(given, opened, changed, lastCall[phone]) < still {
					s.Stuck++
				}
			}
		}
		lr.Close()
		// разговоры: по отделу, который был у продажника в тот день
		cr, err = db.Query(`SELECT user_id,dept_id,started_at,sec,IFNULL((SELECT name FROM users WHERE id=user_id),'?') FROM sale_calls`+where+` AND started_at>=? AND started_at<?`, from, hm(to, "00:00").AddDate(0, 0, 1).Format(dayLayout))
		if bad(err) {
			return
		}
		for cr.Next() {
			var user, dept, sec int64
			var at, name string
			cr.Scan(&user, &dept, &at, &sec, &name)
			if only != 0 && user != only {
				continue
			}
			s := by[[2]int64{dept, user}]
			if s == nil { // звонил здесь, а теперь в другом отделе
				s = add(&statRow{ID: user, Name: name, DeptID: dept, Gone: true, Idle: -1})
			}
			s.Calls++
			s.Talk += sec
			if x := days[at[:10]]; x != nil {
				x.Calls++
				x.Talk += sec
			}
		}
		cr.Close()
	}

	// договоры и деньги — из «Продаж»
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	staff, user := map[int64]*statRow{}, map[int64]*statRow{} // карточка и учётка → строка в отделе, где человек сейчас
	for _, s := range sw.staff {
		if s.UserID != nil && s.DeptID != nil {
			if x := by[[2]int64{*s.DeptID, *s.UserID}]; x != nil {
				staff[s.ID], user[*s.UserID] = x, x
			}
		}
	}
	for _, d := range sw.deals {
		s := staff[d.Seller]
		if s == nil {
			continue
		}
		if in(d.Date) && !d.Terminated() {
			s.Deals++
			s.Amount += d.Amount
		}
		for _, p := range d.Payments {
			if p.Amount > 0 && in(p.Date) {
				s.Paid += p.Amount
				days[p.Date[:10]].Paid += p.Amount
			}
		}
		for _, x := range d.Refunds {
			if in(x.Date) {
				s.Paid -= x.Amount
				days[x.Date[:10]].Paid -= x.Amount
			}
		}
	}

	// рабочие дни и опоздания
	late := setting("late_after")
	wr, err := db.Query(`SELECT user_id,day,came FROM workdays WHERE came<>'' AND day>=? AND day<=?`, from, to)
	if bad(err) {
		return
	}
	for wr.Next() {
		var id int64
		var day, came string
		wr.Scan(&id, &day, &came)
		if s := user[id]; s != nil {
			s.Days++
			if isWeekday(day) && len(came) >= 16 && came[11:16] > late {
				s.Late++
			}
		}
	}
	wr.Close()

	// звонки сегодня и время без звонков
	tr, err := db.Query(`SELECT user_id,COUNT(*) FROM sale_calls WHERE started_at>=? GROUP BY user_id`, todayS())
	if bad(err) {
		return
	}
	for tr.Next() {
		var id int64
		var n int
		tr.Scan(&id, &n)
		if s := user[id]; s != nil {
			s.Today = n
		}
	}
	tr.Close()
	first := slIdleFrom()
	idleFrom := ""
	var callers []int64
	if !first.IsZero() && first.Format(dayLayout) <= to {
		idleFrom = first.Format(dayLayout)
		for id, s := range user {
			if s.Sells {
				callers = append(callers, id)
			}
		}
	}
	idle, err := slIdleOf(callers, from, to)
	if bad(err) {
		return
	}
	for _, d := range dlist {
		d.Idle = -1
	}
	for id, x := range idle {
		s := user[id]
		s.Idle, s.IdleN = int(x.Idle.Minutes()), x.N
		for day, d := range x.day {
			days[day].Idle += int(d.Minutes())
		}
	}

	for _, s := range rows {
		s.OpenMin = median(s.opens)
		d := dsum[s.DeptID]
		if s.Idle >= 0 {
			d.Idle = max(0, d.Idle) + s.Idle
			d.IdleN += s.IdleN
		}
		d.Today += s.Today
		d.Leads += s.Leads
		d.Active += s.Active
		d.Stuck += s.Stuck
		d.Won += s.Won
		d.Lost += s.Lost
		d.Calls += s.Calls
		d.Talk += s.Talk
		d.Deals += s.Deals
		d.Amount += s.Amount
		d.Paid += s.Paid
		d.Days += s.Days
		d.Late += s.Late
	}
	total := &statDept{statRow: statRow{Name: "Всего", Idle: -1}}
	for _, d := range dlist {
		total.opens, total.gives = append(total.opens, d.opens...), append(total.gives, d.gives...)
		d.OpenMin, d.GiveMin = median(d.opens), median(d.gives)
		total.New += d.New
		total.Wait += d.Wait
		total.Leads += d.Leads
		total.Active += d.Active
		total.Stuck += d.Stuck
		total.Won += d.Won
		total.Lost += d.Lost
		total.Calls += d.Calls
		total.Talk += d.Talk
		total.Deals += d.Deals
		total.Amount += d.Amount
		total.Paid += d.Paid
		total.Days += d.Days
		total.Late += d.Late
		total.IdleN += d.IdleN
		total.Today += d.Today
		if d.Idle >= 0 {
			total.Idle = max(0, total.Idle) + d.Idle
		}
	}
	total.OpenMin, total.GiveMin = median(total.opens), median(total.gives)
	names := []map[string]any{}
	for _, d := range all {
		names = append(names, map[string]any{"id": d.ID, "name": d.Name})
	}
	writeJSON(w, map[string]any{"from": from, "to": to, "total": total, "depts": dlist, "sellers": rows, "days": out, "status": status,
		"statuses": slStatusList(), "names": names, "all": u.IsDirector(), "stuck_days": slStuckDays,
		"idle_min": int(slIdleRed().Minutes()), "idle_edit": slIdleEditor(u), "idle_from": idleFrom, "today": todayS()})
}

// ---------- удаление отдела ----------

type slDeptUse struct {
	Leads  int `json:"leads"`
	People int `json:"people"` // продажники и руководители
	Deals  int `json:"deals"`
	Others int `json:"others"` // сотрудники не из продаж: у отдела есть зарплата, из неё он не убирается
	traces int // план, разговоры, бывшие сотрудники, отдел из переноса: такой отдел уходит в архив, а не стирается
}

func slUseOf(id int64) (x slDeptUse, err error) {
	const sales = `s.archived_from='' AND u.role IN ('sales','rop') AND u.active=1 AND u.deleted=0`
	err = db.QueryRow(`SELECT (SELECT COUNT(*) FROM sale_leads WHERE dept_id=?1),
		(SELECT COUNT(*) FROM sp_staff s JOIN users u ON u.id=s.user_id WHERE s.dept_id=?1 AND `+sales+`),
		(SELECT COUNT(*) FROM deals WHERE dept_id=?1 OR staff_id IN (SELECT s.id FROM sp_staff s LEFT JOIN users u ON u.id=s.user_id
			WHERE s.dept_id=?1 AND NOT IFNULL(`+sales+`,0))),
		(SELECT COUNT(*) FROM sp_staff s LEFT JOIN users u ON u.id=s.user_id WHERE s.dept_id=?1 AND s.archived_from=''
			AND (u.id IS NULL OR u.active=1 AND u.deleted=0 AND u.role NOT IN ('sales','rop'))),
		(SELECT COUNT(*) FROM sp_plans WHERE dept_id=?1)+(SELECT COUNT(*) FROM sale_calls WHERE dept_id=?1)
			+(SELECT COUNT(*) FROM sp_staff s LEFT JOIN users u ON u.id=s.user_id WHERE s.dept_id=?1 AND NOT IFNULL(`+sales+`,0))
			+(SELECT COUNT(*) FROM sp_depts WHERE id=?1 AND ext_id<>'')`, id).Scan(&x.Leads, &x.People, &x.Deals, &x.Others, &x.traces)
	return
}

func slDeptByID(w http.ResponseWriter, id int64) (*slDept, []*slDept) {
	depts, err := slAllDepts()
	if err != nil {
		fail(w, 500, err.Error())
		return nil, nil
	}
	d := slFind(depts, id)
	if d == nil {
		fail(w, 404, "Отдел не найден")
	}
	return d, depts
}

// GET /api/leads/dept/{id}: что есть в отделе — директор видит это перед удалением.
func hSaleLeadDeptUse(w http.ResponseWriter, r *http.Request, u *User) {
	d, _ := slDeptByID(w, pathID(r))
	if d == nil {
		return
	}
	x, err := slUseOf(d.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, x)
}

// POST /api/leads/dept/{id}/delete {to}: директор удаляет отдел. Продажники и клиенты переходят в отдел to; без to
// продажники остаются без отдела (так можно, только если клиентов в нём нет). Пустой отдел стирается; если по нему есть
// сделки, план или разговоры — уходит в архив; если в нём есть сотрудники не из продаж — остаётся в «Зарплате»,
// а из CRM пропадает.
func hSaleLeadDeptDelete(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		To int64 `json:"to"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	slMu.Lock()
	defer slMu.Unlock()
	d, depts := slDeptByID(w, pathID(r))
	if d == nil {
		return
	}
	to := slFind(depts, in.To)
	if in.To != 0 && (to == nil || to.ID == d.ID) {
		fail(w, 400, "Выбери другой отдел")
		return
	}
	x, err := slUseOf(d.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if x.Leads > 0 && to == nil {
		fail(w, 400, "В отделе есть клиенты. Выбери, в какой отдел их перенести")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	do := func(q string, a ...any) {
		if err == nil {
			_, err = tx.Exec(q, a...)
		}
	}
	var target any
	where := "продажники без отдела"
	if to != nil {
		target, where = to.ID, "продажники и клиенты — в «"+to.Name+"»"
		do(`UPDATE sale_leads SET dept_id=? WHERE dept_id=?`, to.ID, d.ID)
	}
	do(`UPDATE sp_staff SET dept_id=?,updated_at=?,edited=1 WHERE dept_id=? AND archived_from=''
		AND user_id IN (SELECT id FROM users WHERE role IN ('sales','rop') AND active=1 AND deleted=0)`, target, nowS(), d.ID)
	do(`DELETE FROM sale_lead_depts WHERE dept_id=?`, d.ID)
	state := "deleted"
	switch {
	case x.Others > 0:
		state = "kept"
	case x.Deals+x.traces > 0:
		state = "archived"
		do(`UPDATE sp_depts SET archived=1 WHERE id=?`, d.ID)
	default:
		do(`DELETE FROM sp_depts WHERE id=?`, d.ID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, d.Name+": "+where)
	writeJSON(w, map[string]any{"state": state})
}
