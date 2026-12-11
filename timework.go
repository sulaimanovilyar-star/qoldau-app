package main

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------- рабочее время ----------

func hm(day, hhmm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", day+" "+hhmm, time.Local)
	return t
}

func isWeekday(day string) bool {
	t, ok := parseDay(day)
	return ok && t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
}

type workday struct {
	Came, Left, Ping string
}

func getWorkday(uid int64, day string) (*workday, bool) {
	wd := &workday{}
	err := db.QueryRow(`SELECT came,left_at,last_ping FROM workdays WHERE user_id=? AND day=?`, uid, day).Scan(&wd.Came, &wd.Left, &wd.Ping)
	return wd, err == nil
}

func openAway(uid int64) (int64, string, string) {
	var id int64
	var kind, start string
	db.QueryRow(`SELECT id,kind,start FROM aways WHERE user_id=? AND end_at='' ORDER BY id DESC LIMIT 1`, uid).Scan(&id, &kind, &start)
	return id, kind, start
}

func clockIn(u *User) {
	day := todayS()
	wd, ok := getWorkday(u.ID, day)
	if !ok {
		db.Exec(`INSERT INTO workdays(user_id,day,came,last_ping) VALUES(?,?,?,?)`, u.ID, day, nowS(), nowS())
		t := now()
		if isWeekday(day) && t.After(hm(day, setting("late_after")).Add(59*time.Second)) && t.Before(hm(day, setting("work_end"))) {
			mins := int(t.Sub(hm(day, setting("work_start"))).Minutes())
			addViolation(u.ID, day, "late", mins, nil, "", fmt.Sprintf("Пришёл в %s", t.Format("15:04")))
		}
		return
	}
	if wd.Left != "" {
		db.Exec(`UPDATE workdays SET left_at='', last_ping=? WHERE user_id=? AND day=?`, nowS(), u.ID, day)
	}
}

func closeAway(uid int64, endAt string) {
	id, kind, start := openAway(uid)
	if id == 0 {
		return
	}
	db.Exec(`UPDATE aways SET end_at=? WHERE id=?`, endAt, id)
	st := parseTS(start)
	dur := int(parseTS(endAt).Sub(st).Minutes())
	day := st.Format(dayLayout)
	switch kind {
	case "wc":
		lim := settingInt("limit_wc")
		if dur > lim {
			addViolation(uid, day, "break", dur-lim, nil, "", fmt.Sprintf("Короткий перерыв %d мин (лимит %d)", dur, lim))
		}
	case "brk":
		lim := settingInt("limit_brk")
		total := breakMinutes(uid, day)
		if total > lim {
			over := total - lim
			if over > dur {
				over = dur
			}
			addViolation(uid, day, "break", over, nil, "", fmt.Sprintf("Перерывы за день %d мин (лимит %d)", total, lim))
		}
	}
}

func breakMinutes(uid int64, day string) int {
	rows, _ := db.Query(`SELECT start,end_at FROM aways WHERE user_id=? AND day=? AND kind='brk'`, uid, day)
	total := 0.0
	for rows.Next() {
		var s, e string
		rows.Scan(&s, &e)
		end := now()
		if e != "" {
			end = parseTS(e)
		}
		total += end.Sub(parseTS(s)).Minutes()
	}
	rows.Close()
	return int(total)
}

func addViolation(uid int64, day, kind string, minutes int, sid *int64, ref, note string) {
	var sv any
	if sid != nil {
		sv = *sid
	}
	db.Exec(`INSERT INTO violations(user_id,day,kind,minutes,student_id,ref,note,created_at) VALUES(?,?,?,?,?,?,?,?)`, uid, day, kind, minutes, sv, ref, note, nowS())
}

func hTimeAct(w http.ResponseWriter, r *http.Request, u *User) {
	day := todayS()
	act := r.PathValue("act")
	switch act {
	case "ping":
		wd, ok := getWorkday(u.ID, day)
		if !ok {
			if !u.IsDirector() {
				clockIn(u) // первый вход в программу за день = пришёл
			}
		} else if wd.Left == "" {
			db.Exec(`UPDATE workdays SET last_ping=? WHERE user_id=? AND day=?`, nowS(), u.ID, day)
		}
	case "in":
		clockIn(u)
	case "out":
		closeAway(u.ID, nowS())
		if _, ok := getWorkday(u.ID, day); ok {
			db.Exec(`UPDATE workdays SET left_at=?, last_ping=? WHERE user_id=? AND day=?`, nowS(), nowS(), u.ID, day)
		}
	case "away":
		var in struct {
			Kind string `json:"kind"`
		}
		readJSON(r, &in)
		if _, ok := AwayKinds[in.Kind]; !ok {
			fail(w, 400, "Неизвестная причина")
			return
		}
		if _, ok := getWorkday(u.ID, day); !ok {
			clockIn(u)
		}
		closeAway(u.ID, nowS())
		db.Exec(`INSERT INTO aways(user_id,day,kind,start) VALUES(?,?,?,?)`, u.ID, day, in.Kind, nowS())
	case "back":
		closeAway(u.ID, nowS())
	default:
		fail(w, 404, "Неизвестное действие")
		return
	}
	writeJSON(w, myStatus(u.ID))
}

func myStatus(uid int64) map[string]any {
	day := todayS()
	wd, ok := getWorkday(uid, day)
	out := map[string]any{"came": "", "left": "", "away": nil, "break_used": breakMinutes(uid, day), "break_limit": settingInt("limit_brk"), "wc_limit": settingInt("limit_wc")}
	if ok {
		out["came"], out["left"] = wd.Came, wd.Left
	}
	if id, kind, start := openAway(uid); id != 0 {
		out["away"] = map[string]any{"kind": kind, "title": AwayKinds[kind], "start": start}
	}
	return out
}

func monthRange(m string) (string, string, time.Time) {
	t, err := time.ParseInLocation("2006-01", m, time.Local)
	if err != nil {
		t = time.Date(now().Year(), now().Month(), 1, 0, 0, 0, 0, time.Local)
	}
	return t.Format(dayLayout), t.AddDate(0, 1, -1).Format(dayLayout), t
}

type dayRow struct {
	Day      string `json:"day"`
	Came     string `json:"came"`
	Left     string `json:"left"`
	Auto     bool   `json:"auto_left"`
	Worked   int    `json:"worked_min"`
	Overtime int    `json:"overtime_min"`
	Breaks   int    `json:"breaks_min"`
	Late     bool   `json:"late"`
}

func userDays(uid int64, from, to string) []dayRow {
	rows, _ := db.Query(`SELECT day,came,left_at,last_ping FROM workdays WHERE user_id=? AND day>=? AND day<=? ORDER BY day`, uid, from, to)
	var out []dayRow
	for rows.Next() {
		var d dayRow
		var ping string
		rows.Scan(&d.Day, &d.Came, &d.Left, &ping)
		if d.Left == "" && d.Day < todayS() {
			d.Left, d.Auto = ping, true
		}
		out = append(out, d)
	}
	rows.Close()
	lunchS, lunchE := setting("lunch_start"), setting("lunch_end")
	endS := setting("work_end")
	for i := range out {
		d := &out[i]
		came := parseTS(d.Came)
		left := now()
		if d.Left != "" {
			left = parseTS(d.Left)
		}
		if left.After(came) {
			w := left.Sub(came)
			// вычитаем обед, если он попал в рабочее время
			ls, le := hm(d.Day, lunchS), hm(d.Day, lunchE)
			if a, b := maxT(came, ls), minT(left, le); b.After(a) {
				w -= b.Sub(a)
			}
			d.Worked = int(w.Minutes())
			if isWeekday(d.Day) {
				if end := hm(d.Day, endS); left.After(end) && d.Left != "" {
					d.Overtime = int(left.Sub(maxT(end, came)).Minutes())
				}
			} else if d.Left != "" {
				d.Overtime = d.Worked
			}
		}
		d.Breaks = breakMinutes(uid, d.Day)
		d.Late = isWeekday(d.Day) && came.After(hm(d.Day, setting("late_after")).Add(59*time.Second))
	}
	if out == nil {
		out = []dayRow{}
	}
	return out
}

func maxT(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
func minT(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func hMyTime(w http.ResponseWriter, r *http.Request, u *User) {
	from, to, _ := monthRange(r.URL.Query().Get("month"))
	writeJSON(w, map[string]any{"status": myStatus(u.ID), "days": userDays(u.ID, from, to), "aways": awaysOf(u.ID, todayS())})
}

func awaysOf(uid int64, day string) []map[string]any {
	out := []map[string]any{}
	rows, _ := db.Query(`SELECT kind,start,end_at FROM aways WHERE user_id=? AND day=? ORDER BY id`, uid, day)
	for rows.Next() {
		var k, s, e string
		rows.Scan(&k, &s, &e)
		end := now()
		if e != "" {
			end = parseTS(e)
		}
		out = append(out, map[string]any{"kind": k, "title": AwayKinds[k], "start": s, "end": e, "minutes": int(end.Sub(parseTS(s)).Minutes())})
	}
	rows.Close()
	return out
}

// ---------- нарушения, показатели, премии ----------

type Viol struct {
	ID      int64  `json:"id"`
	Day     string `json:"day"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Minutes int    `json:"minutes"`
	Note    string `json:"note"`
	Excused bool   `json:"excused"`
	Warning bool   `json:"warning"`
	Amount  int    `json:"amount"`
}

type Pay struct {
	UserID      int64          `json:"user_id"`
	Name        string         `json:"name"`
	Label       string         `json:"label"`
	Role        string         `json:"role"`
	Salary      int            `json:"salary"`
	Bonus       int            `json:"bonus"`
	Deductions  int            `json:"deductions"`
	BonusAfter  int            `json:"bonus_after"`
	OvertimeMin int            `json:"overtime_min"`
	OvertimePay int            `json:"overtime_pay"`
	Total       int            `json:"total"`
	Advance     int            `json:"advance"` // выплаченный аванс за месяц
	ToPay       int            `json:"to_pay"`  // к выплате: итого минус аванс
	Counts      map[string]int `json:"counts"`
	Warnings    int            `json:"warnings"`
	DaysWorked  int            `json:"days_worked"`
	OnTime      int            `json:"on_time"`
	Passed      int            `json:"passed"`
	Viols       []Viol         `json:"violations"`
}

func workdaysInMonth(t time.Time) int {
	n := 0
	for d := t; d.Month() == t.Month(); d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			n++
		}
	}
	return n
}

func computePay(uid int64, month string) *Pay {
	from, to, mt := monthRange(month)
	u, err := loadUser(uid)
	if err != nil {
		return nil
	}
	p := &Pay{UserID: uid, Name: u.Name, Label: u.Label, Role: u.Role, Salary: u.Salary, Bonus: u.Bonus, Counts: map[string]int{}, Viols: []Viol{}}
	fines := map[string]int{"late": settingInt("fine_late"), "overdue": settingInt("fine_overdue"), "break": settingInt("fine_break")}
	rows, _ := db.Query(`SELECT id,day,kind,minutes,note,excused FROM violations WHERE user_id=? AND day>=? AND day<=? ORDER BY created_at, id`, uid, from, to)
	seen := map[string]bool{}
	for rows.Next() {
		var v Viol
		var ex int
		rows.Scan(&v.ID, &v.Day, &v.Kind, &v.Minutes, &v.Note, &ex)
		v.Excused = ex == 1
		v.Title = ViolationNames[v.Kind]
		if !v.Excused {
			p.Counts[v.Kind]++
			if !seen[v.Kind] {
				v.Warning = true // первое нарушение каждого вида за месяц — предупреждение
				seen[v.Kind] = true
				p.Warnings++
			} else {
				v.Amount = fines[v.Kind]
				p.Deductions += v.Amount
			}
		}
		p.Viols = append(p.Viols, v)
	}
	rows.Close()
	if p.Deductions > p.Bonus {
		p.Deductions = p.Bonus
	}
	p.BonusAfter = p.Bonus - p.Deductions
	for _, d := range userDays(uid, from, to) {
		p.DaysWorked++
		p.OvertimeMin += d.Overtime
		if !d.Late && isWeekday(d.Day) {
			p.OnTime++
		}
	}
	hours := float64(workdaysInMonth(mt) * 8)
	if hours > 0 {
		p.OvertimePay = int(math.Round(float64(p.Salary) / hours * settingFloat("overtime_coef") * float64(p.OvertimeMin) / 60))
	}
	p.Total = p.Salary + p.BonusAfter + p.OvertimePay
	p.Advance = advancesPaid(uid, mt.Format("2006-01"))
	p.ToPay = p.Total - p.Advance
	db.QueryRow(`SELECT COUNT(*) FROM history WHERE user_id=? AND action LIKE 'Готово:%' AND created_at>=? AND created_at<=?`, uid, from, to+" 23:59:59").Scan(&p.Passed)
	return p
}

func hPayroll(w http.ResponseWriter, r *http.Request, u *User) {
	m := r.URL.Query().Get("month")
	var ids []int64
	// продажники считаются в «Зарплате продаж» (salespay.go), здесь только отдел исполнения
	rows, _ := db.Query(`SELECT id FROM users WHERE role NOT IN ('director','admin','pending','sales') ORDER BY active DESC, id`)
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	out := []*Pay{}
	for _, id := range ids {
		if p := computePay(id, m); p != nil {
			out = append(out, p)
		}
	}
	writeJSON(w, map[string]any{"rows": out, "fines": map[string]int{"late": settingInt("fine_late"), "overdue": settingInt("fine_overdue"), "break": settingInt("fine_break")}})
}

func hExcuse(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Excused bool `json:"excused"`
	}
	readJSON(r, &in)
	db.Exec(`UPDATE violations SET excused=? WHERE id=?`, b2i(in.Excused), pathID(r))
	writeJSON(w, map[string]any{"ok": true})
}

// Сотрудник видит свои показатели без денег.
func hMyStats(w http.ResponseWriter, r *http.Request, u *User) {
	p := computePay(u.ID, r.URL.Query().Get("month"))
	if p == nil {
		fail(w, 404, "Нет данных")
		return
	}
	for i := range p.Viols {
		p.Viols[i].Amount = 0
	}
	good, work := []string{}, []string{}
	if p.Counts["late"] == 0 && p.DaysWorked > 0 {
		good = append(good, "Приходишь вовремя")
	} else if p.Counts["late"] > 0 {
		work = append(work, fmt.Sprintf("Опоздания: %d. Старайся быть на месте к %s", p.Counts["late"], setting("work_start")))
	}
	if p.Counts["overdue"] == 0 {
		good = append(good, "Нет просрочек по студентам")
	} else {
		work = append(work, fmt.Sprintf("Просрочки: %d. Смотри на срочных студентов сверху списка", p.Counts["overdue"]))
	}
	if p.Counts["break"] == 0 {
		good = append(good, "Укладываешься в перерывы")
	} else {
		work = append(work, "Перерывы сверх лимита: "+strconv.Itoa(p.Counts["break"]))
	}
	if p.Passed > 0 {
		good = append(good, fmt.Sprintf("Передал дальше студентов: %d", p.Passed))
	}
	writeJSON(w, map[string]any{
		"counts": p.Counts, "warnings": p.Warnings, "days_worked": p.DaysWorked, "on_time": p.OnTime, "overtime_min": p.OvertimeMin,
		"passed": p.Passed, "violations": p.Viols, "good": good, "work": work,
		"rules": []string{
			fmt.Sprintf("Рабочий день %s–%s, обед %s–%s", setting("work_start"), setting("work_end"), setting("lunch_start"), setting("lunch_end")),
			fmt.Sprintf("Опоздание считается после %s", setting("late_after")),
			fmt.Sprintf("Короткий перерыв до %d мин за раз, обычные перерывы до %d мин в день (кнопка «Отойти»)", settingInt("limit_wc"), settingInt("limit_brk")),
			"Первое нарушение каждого вида за месяц — только предупреждение",
			"Нарушения влияют только на премию, оклад не уменьшается",
			"Работа после конца дня считается переработкой",
		},
	})
}

// ---------- кто на месте ----------

func presenceOn(day string) []map[string]any {
	type urow struct {
		id         int64
		name, role string
	}
	var us []urow
	rows, _ := db.Query(`SELECT id,name,role FROM users WHERE active=1 AND role NOT IN ('director','admin') ORDER BY id`)
	for rows.Next() {
		var x urow
		rows.Scan(&x.id, &x.name, &x.role)
		us = append(us, x)
	}
	rows.Close()
	out := []map[string]any{}
	lbl := labels()
	for _, x := range us {
		m := map[string]any{"id": x.id, "name": x.name, "label": lbl[x.id], "role": x.role, "came": "", "left": "", "status": "absent", "status_text": "не пришёл"}
		wd, ok := getWorkday(x.id, day)
		if ok {
			m["came"], m["left"] = wd.Came, wd.Left
			m["late"] = isWeekday(day) && parseTS(wd.Came).After(hm(day, setting("late_after")).Add(59*time.Second))
			m["breaks"] = breakMinutes(x.id, day)
			m["aways"] = awaysOf(x.id, day)
			d := userDays(x.id, day, day)
			if len(d) > 0 {
				m["worked_min"] = d[0].Worked
				m["overtime_min"] = d[0].Overtime
				if d[0].Auto {
					m["left"] = d[0].Left
					m["auto_left"] = true
				}
			}
			switch {
			case wd.Left != "":
				m["status"], m["status_text"] = "left", "ушёл"
			case day == todayS():
				if id, kind, start := openAway(x.id); id != 0 {
					mins := int(now().Sub(parseTS(start)).Minutes())
					m["status"], m["status_text"] = "away", fmt.Sprintf("%s, %d мин", strings.ToLower(AwayKinds[kind]), mins)
				} else if now().Sub(parseTS(wd.Ping)) > 10*time.Minute {
					m["status"], m["status_text"] = "idle", "программа закрыта с "+parseTS(wd.Ping).Format("15:04")
				} else {
					m["status"], m["status_text"] = "here", "на месте"
				}
			default:
				m["status"], m["status_text"] = "left", "день закрыт"
			}
		}
		out = append(out, m)
	}
	return out
}

func presenceToday() []map[string]any { return presenceOn(todayS()) }

func hTimeDay(w http.ResponseWriter, r *http.Request, u *User) {
	day := r.URL.Query().Get("date")
	if _, ok := parseDay(day); !ok {
		day = todayS()
	}
	writeJSON(w, map[string]any{"day": day, "rows": presenceOn(day)})
}

// ---------- фоновые задачи ----------

func backgroundLoop() {
	defer func() {
		if e := recover(); e != nil {
			log.Printf("Фоновая задача упала: %v", e)
			time.Sleep(time.Minute)
			go backgroundLoop()
		}
	}()
	for {
		closeOldAways()
		checkOverdue()
		cleanSessions()
		maybeBackup()
		maybeCheckUpdate()
		time.Sleep(5 * time.Minute)
	}
}

func closeOldAways() {
	type a struct {
		id         int64
		uid        int64
		day, start string
	}
	var list []a
	rows, _ := db.Query(`SELECT id,user_id,day,start FROM aways WHERE end_at='' AND day<?`, todayS())
	for rows.Next() {
		var x a
		rows.Scan(&x.id, &x.uid, &x.day, &x.start)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		end := x.start
		if wd, ok := getWorkday(x.uid, x.day); ok && wd.Ping > end {
			end = wd.Ping
		}
		db.Exec(`UPDATE aways SET end_at=? WHERE id=?`, end, x.id)
	}
}

func checkOverdue() {
	type o struct {
		id, owner   int64
		name, since string
		stage       int
	}
	var list []o
	rows, _ := db.Query(`SELECT id,owner_id,name,stage_since,stage FROM students s WHERE archived=0 AND stage<? AND owner_id IS NOT NULL AND deadline<>'' AND deadline<?
		AND NOT EXISTS(SELECT 1 FROM violations v WHERE v.kind='overdue' AND v.student_id=s.id AND v.ref=s.stage_since)
		AND NOT EXISTS(SELECT 1 FROM returns r WHERE r.student_id=s.id AND r.status='pending')`, StStudy, todayS())
	for rows.Next() {
		var x o
		rows.Scan(&x.id, &x.owner, &x.name, &x.since, &x.stage)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		id := x.id
		addViolation(x.owner, todayS(), "overdue", 0, &id, x.since, fmt.Sprintf("%s — срок этапа «%s» прошёл", x.name, StageNames[x.stage]))
	}
}

func cleanSessions() {
	h := settingInt("session_hours")
	if h <= 0 {
		h = 8
	}
	db.Exec(`DELETE FROM sessions WHERE last_seen<?`, now().Add(-time.Duration(h)*time.Hour).Format(tsLayout))
}
