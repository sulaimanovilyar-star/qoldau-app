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

// isWeekday: рабочий день — будний и не праздник из настроек («Праздники и нерабочие дни»).
func isWeekday(day string) bool {
	t, ok := parseDay(day)
	return ok && t.Weekday() != time.Saturday && t.Weekday() != time.Sunday && !isHoliday(day)
}

func isHoliday(day string) bool {
	return strings.Contains("\n"+setting("holidays")+"\n", "\n"+day+"\n")
}

type workday struct {
	Came, Left, Ping string
	OtStart          string // идёт переработка (вошёл снова после конца дня) с этого времени
	OtMin, GapMin    int
}

func getWorkday(uid int64, day string) (*workday, bool) {
	wd := &workday{}
	err := db.QueryRow(`SELECT came,left_at,last_ping,ot_start,ot_min,gap_min FROM workdays WHERE user_id=? AND day=?`, uid, day).Scan(&wd.Came, &wd.Left, &wd.Ping, &wd.OtStart, &wd.OtMin, &wd.GapMin)
	return wd, err == nil
}

func openAway(uid int64) (int64, string, string) {
	var id int64
	var kind, start string
	db.QueryRow(`SELECT id,kind,start FROM aways WHERE user_id=? AND end_at='' ORDER BY id DESC LIMIT 1`, uid).Scan(&id, &kind, &start)
	return id, kind, start
}

// afterWorkEnd: будний день и рабочий день уже закончился (вход сейчас — переработка).
func afterWorkEnd(day string, t time.Time) bool {
	return isWeekday(day) && !t.Before(hm(day, setting("work_end")))
}

// clockIn: сотрудник вошёл в программу. Утренний вход по логину и паролю — начало рабочего дня.
// Вход после конца рабочего дня (в том числе после того, как программа сама вышла в конце дня) — переработка.
func clockIn(u *User) {
	if u.AsBy != 0 {
		return // директор под учёткой сотрудника: время сотрудника не трогаем
	}
	day := todayS()
	t := now()
	wd, ok := getWorkday(u.ID, day)
	if !ok {
		if afterWorkEnd(day, t) {
			// пришёл уже после конца дня: всё это время — переработка
			db.Exec(`INSERT INTO workdays(user_id,day,came,left_at,last_ping,ot_start) VALUES(?,?,?,?,?,?)`, u.ID, day, nowS(), nowS(), nowS(), nowS())
			return
		}
		db.Exec(`INSERT INTO workdays(user_id,day,came,last_ping) VALUES(?,?,?,?)`, u.ID, day, nowS(), nowS())
		if isWeekday(day) && t.After(hm(day, setting("late_after")).Add(59*time.Second)) {
			mins := int(t.Sub(hm(day, setting("work_start"))).Minutes())
			addViolation(u.ID, day, "late", mins, nil, "", fmt.Sprintf("Пришёл в %s", t.Format("15:04")))
		}
		return
	}
	if wd.Left == "" || wd.OtStart != "" {
		db.Exec(`UPDATE workdays SET last_ping=? WHERE user_id=? AND day=?`, nowS(), u.ID, day)
		return
	}
	if afterWorkEnd(day, t) {
		db.Exec(`UPDATE workdays SET ot_start=?, last_ping=? WHERE user_id=? AND day=?`, nowS(), nowS(), u.ID, day)
		return
	}
	// вернулся в тот же день до конца рабочего дня: время между уходом и возвращением не считается работой
	gap := 0
	if l := parseTS(wd.Left); t.After(l) {
		gap = int(t.Sub(l).Minutes())
	}
	db.Exec(`UPDATE workdays SET left_at='', gap_min=gap_min+?, last_ping=? WHERE user_id=? AND day=?`, gap, nowS(), u.ID, day)
}

// stopOvertime: переработка закончилась (вышел, нажал «Закончить работу» или закрыл программу).
func stopOvertime(uid int64, at time.Time) {
	rows, _ := db.Query(`SELECT day,ot_start FROM workdays WHERE user_id=? AND ot_start<>''`, uid)
	type x struct{ day, start string }
	var l []x
	for rows.Next() {
		var a x
		rows.Scan(&a.day, &a.start)
		l = append(l, a)
	}
	rows.Close()
	for _, a := range l {
		mins := 0
		if s := parseTS(a.start); at.After(s) {
			mins = int(at.Sub(s).Minutes())
		}
		db.Exec(`UPDATE workdays SET ot_min=ot_min+?, ot_start='', last_ping=? WHERE user_id=? AND day=?`, mins, at.Format(tsLayout), uid, a.day)
	}
}

// endWork: «Закончить работу (ушёл домой)».
func endWork(uid int64) {
	day := todayS()
	closeAway(uid, nowS())
	wd, ok := getWorkday(uid, day)
	if !ok {
		return
	}
	if wd.OtStart != "" {
		stopOvertime(uid, now())
		return
	}
	if wd.Left == "" {
		db.Exec(`UPDATE workdays SET left_at=?, last_ping=? WHERE user_id=? AND day=?`, nowS(), nowS(), uid, day)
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
	if u.AsBy != 0 || u.IsDirector() {
		// директор (и директор под учёткой сотрудника) время не отмечает
		writeJSON(w, myStatus(u.ID))
		return
	}
	switch act {
	case "ping":
		wd, ok := getWorkday(u.ID, day)
		if !ok {
			clockIn(u) // вход был вчера и сессия жива (выходные, первый день после обновления): отмечаем приход
		} else if wd.Left == "" || wd.OtStart != "" {
			db.Exec(`UPDATE workdays SET last_ping=? WHERE user_id=? AND day=?`, nowS(), u.ID, day)
		}
	case "in":
		clockIn(u)
	case "out": // «Закончить работу (ушёл домой)»
		endWork(u.ID)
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
		out["overtime"] = wd.OtStart != ""
	}
	if id, kind, start := openAway(uid); id != 0 {
		out["away"] = map[string]any{"kind": kind, "title": AwayKinds[kind], "start": start}
	}
	lv := liveStatus(uid, day, wd, ok)
	out["live"] = lv
	var role string
	if db.QueryRow(`SELECT role FROM users WHERE id=? AND (role<>'rop' OR rop_sells=1)`, uid).Scan(&role); salesRole(role) {
		out["idle"] = slIdleLive([]int64{uid}, func(int64) Live { return lv })[uid] // таймер «Без звонка»
	}
	return out
}

// Live — цветная полоска «что сейчас с сотрудником»: зелёная — работает, красная — опаздывает
// или отсутствует, жёлтая — обед или отошёл, серая — рабочий день ещё не начался или уже закончился.
type Live struct {
	Color string `json:"color"` // green, red, yellow, grey
	Text  string `json:"text"`
	Late  int    `json:"late_min,omitempty"` // сегодня опоздал на столько минут
}

func liveStatus(uid int64, day string, wd *workday, ok bool) Live {
	t := now()
	weekday := isWeekday(day)
	start, end := hm(day, setting("work_start")), hm(day, setting("work_end"))
	ls, le := hm(day, setting("lunch_start")), hm(day, setting("lunch_end"))
	isToday := day == todayS()
	if !ok {
		switch {
		case !weekday:
			return Live{"grey", "выходной", 0}
		case !isToday || !t.Before(end):
			return Live{"red", "не пришёл", 0}
		case t.After(hm(day, setting("late_after")).Add(59 * time.Second)):
			return Live{"red", fmt.Sprintf("опаздывает: нет с %s", start.Format("15:04")), 0}
		default:
			return Live{"grey", "рабочий день ещё не начался", 0}
		}
	}
	lv := Live{}
	if came := parseTS(wd.Came); weekday && came.After(hm(day, setting("late_after")).Add(59*time.Second)) && came.Before(end) {
		lv.Late = int(came.Sub(start).Minutes())
	}
	switch {
	case isToday && wd.OtStart != "":
		lv.Color, lv.Text = "green", "работает (переработка с "+parseTS(wd.OtStart).Format("15:04")+")"
	case wd.Left != "":
		left := parseTS(wd.Left)
		if weekday && left.Before(end) && (!isToday || t.Before(end)) {
			lv.Color, lv.Text = "red", "ушёл в "+left.Format("15:04")
		} else {
			lv.Color, lv.Text = "grey", "ушёл домой в "+left.Format("15:04")
		}
	case !isToday:
		lv.Color, lv.Text = "grey", "день закрыт"
	default:
		if id, kind, st := openAway(uid); id != 0 {
			lv.Color, lv.Text = "yellow", fmt.Sprintf("%s, %d мин", strings.ToLower(AwayKinds[kind]), int(t.Sub(parseTS(st)).Minutes()))
		} else if t.Sub(parseTS(wd.Ping)) > 10*time.Minute {
			lv.Color, lv.Text = "red", "отсутствует: программа закрыта с "+parseTS(wd.Ping).Format("15:04")
		} else if weekday && !t.Before(ls) && t.Before(le) {
			lv.Color, lv.Text = "yellow", "обед до "+le.Format("15:04")
		} else {
			lv.Color, lv.Text = "green", "работает"
		}
	}
	return lv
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
	rows, _ := db.Query(`SELECT day,came,left_at,last_ping,ot_min,ot_start,gap_min FROM workdays WHERE user_id=? AND day>=? AND day<=? ORDER BY day`, uid, from, to)
	var out []dayRow
	type extra struct {
		otMin, gapMin int
		otStart, ping string
	}
	var ex []extra
	for rows.Next() {
		var d dayRow
		var e extra
		rows.Scan(&d.Day, &d.Came, &d.Left, &e.ping, &e.otMin, &e.otStart, &e.gapMin)
		if d.Left == "" && d.Day < todayS() {
			d.Left, d.Auto = e.ping, true
		}
		out = append(out, d)
		ex = append(ex, e)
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
			d.Worked = int(w.Minutes()) - ex[i].gapMin // ушёл и вернулся в тот же день: перерыв не работа
			if d.Worked < 0 {
				d.Worked = 0
			}
			if isWeekday(d.Day) {
				if end := hm(d.Day, endS); left.After(end) && d.Left != "" {
					d.Overtime = int(left.Sub(maxT(end, came)).Minutes())
				}
			} else if d.Left != "" {
				d.Overtime = d.Worked
			}
		}
		// повторный вход после конца рабочего дня — переработка
		ot := ex[i].otMin
		if ex[i].otStart != "" {
			end := now()
			if d.Day < todayS() {
				end = parseTS(ex[i].ping)
			}
			if s := parseTS(ex[i].otStart); end.After(s) {
				ot += int(end.Sub(s).Minutes())
			}
		}
		d.Worked += ot
		d.Overtime += ot
		d.Breaks = breakMinutes(uid, d.Day)
		d.Late = isWeekday(d.Day) && came.After(hm(d.Day, setting("late_after")).Add(59*time.Second)) && came.Before(hm(d.Day, endS))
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
	Salary      int            `json:"salary"`     // оклад по договорённости
	SalaryDue   int            `json:"salary_due"` // начислено оклада за месяц (за отработанные дни)
	DaysPaid    int            `json:"days_paid"`  // будних дней, когда был на работе
	DaysMonth   int            `json:"days_month"` // будних дней в месяце
	ByDays      bool           `json:"by_days"`    // оклад считается за отработанные дни
	Bonus       int            `json:"bonus"`
	Fines       int            `json:"fines"`       // все штрафы за месяц
	Deductions  int            `json:"deductions"`  // из них снято с премии
	SalaryFine  int            `json:"salary_fine"` // из них снято с оклада (премии не хватило)
	FineOrder   string         `json:"fine_order"`  // bonus_salary или bonus
	BonusAfter  int            `json:"bonus_after"`
	OvertimeMin int            `json:"overtime_min"`
	OvertimePay int            `json:"overtime_pay"`
	Total       int            `json:"total"`
	Advance     int            `json:"advance"`  // выплаченный аванс за месяц
	ToPay       int            `json:"to_pay"`   // за этот месяц: итого минус аванс
	Carry       int            `json:"carry"`    // долг с прошлых месяцев (минус — переплата)
	Due         int            `json:"due"`      // к выплате всего: за месяц плюс долг
	Paid        int            `json:"paid"`     // выплачено за этот месяц
	Left        int            `json:"left"`     // осталось выплатить
	Payments    []SalaryPay    `json:"payments"` // выплаты за месяц
	Tracked     bool           `json:"tracked"`  // выплаты по месяцу учитываются в программе
	Gone        bool           `json:"gone"`     // уволен или удалён в «Сотрудниках» (в списке «Зарплаты» — внизу, только если ему должны)
	Counts      map[string]int `json:"counts"`
	Warnings    int            `json:"warnings"`
	DaysWorked  int            `json:"days_worked"`
	OnTime      int            `json:"on_time"`
	Passed      int            `json:"passed"`
	Viols       []Viol         `json:"violations"`
	month       string
}

type SalaryPay struct {
	ID     int64  `json:"id"`
	Amount int    `json:"amount"`
	PaidOn string `json:"paid_on"`
	Note   string `json:"note"`
}

// workdaysInMonth: рабочих дней в месяце — будние без праздников.
func workdaysInMonth(t time.Time) int {
	n := 0
	for d := t; d.Month() == t.Month(); d = d.AddDate(0, 0, 1) {
		if isWeekday(d.Format(dayLayout)) {
			n++
		}
	}
	return n
}

// payTrackFrom: с какого месяца программа ведёт выплаты зарплаты и считает по новым правилам
// (штраф за опоздание сразу, начисление за отработанные дни, долг на следующий месяц).
// Прошлые месяцы остаются посчитанными так, как их считали тогда.
func payTrackFrom() string { return setting("pay_track_from") }

func computePay(uid int64, month string) *Pay {
	p := computePayMonth(uid, month)
	if p == nil {
		return nil
	}
	if p.Tracked {
		p.Carry = payCarry(uid, p.month, 0)
		p.Payments = salaryPayments(uid, p.month)
		for _, x := range p.Payments {
			p.Paid += x.Amount
		}
	}
	p.Due = p.ToPay + p.Carry
	p.Left = p.Due - p.Paid
	if !p.Tracked {
		p.Left = 0 // месяцы до 1.9.0 уже выплачены по-старому
	}
	return p
}

// payCarry: сколько осталось невыплаченным за прошлые месяцы (переходит долгом в этот месяц).
func payCarry(uid int64, month string, depth int) int {
	from := payTrackFrom()
	prev := prevMonth(month)
	if from == "" || prev < from || depth > 60 {
		return 0
	}
	p := computePayMonth(uid, prev)
	if p == nil {
		return 0
	}
	paid := 0
	for _, x := range salaryPayments(uid, prev) {
		paid += x.Amount
	}
	return p.ToPay - paid + payCarry(uid, prev, depth+1)
}

// hasSalaryPay: за этот месяц ему записана хотя бы одна выплата зарплаты.
func hasSalaryPay(uid int64, month string) bool {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM salary_payments WHERE user_id=? AND month=?`, uid, month).Scan(&n)
	return n > 0
}

func salaryPayments(uid int64, month string) []SalaryPay {
	out := []SalaryPay{}
	rows, err := db.Query(`SELECT id,amount,paid_on,note FROM salary_payments WHERE user_id=? AND month=? ORDER BY paid_on, id`, uid, month)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var x SalaryPay
		rows.Scan(&x.ID, &x.Amount, &x.PaidOn, &x.Note)
		out = append(out, x)
	}
	return out
}

// computePayMonth: расчёт за один месяц, без долга с прошлых месяцев и выплат.
func computePayMonth(uid int64, month string) *Pay {
	from, to, mt := monthRange(month)
	u, err := loadUser(uid)
	if err != nil {
		return nil
	}
	ym := mt.Format("2006-01")
	tracked := payTrackFrom() != "" && ym >= payTrackFrom()
	p := &Pay{UserID: uid, Name: u.Name, Label: u.Label, Role: u.Role, Salary: u.Salary, Bonus: u.Bonus, Counts: map[string]int{}, Viols: []Viol{}, Payments: []SalaryPay{}, month: ym, Tracked: tracked}
	if tracked && len(u.Created) >= 7 && ym < u.Created[:7] {
		p.Salary, p.Bonus = 0, 0 // ещё не работал у нас
	}
	fines := map[string]int{"late": settingInt("fine_late"), "overdue": settingInt("fine_overdue"), "break": settingInt("fine_break")}
	// первое нарушение за месяц — предупреждение (по старым правилам у всех видов, по новым — как в настройках)
	warnFirst := map[string]bool{"late": true, "overdue": true, "break": true}
	if tracked {
		for k := range warnFirst {
			warnFirst[k] = setting("warn_first_"+k) == "1"
		}
	}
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
			if !seen[v.Kind] && warnFirst[v.Kind] {
				v.Warning = true
				p.Warnings++
			} else {
				v.Amount = fines[v.Kind]
				p.Fines += v.Amount
			}
			seen[v.Kind] = true
		}
		p.Viols = append(p.Viols, v)
	}
	rows.Close()
	days := userDays(uid, from, to)
	for _, d := range days {
		p.DaysWorked++
		p.OvertimeMin += d.Overtime
		if isWeekday(d.Day) {
			p.DaysPaid++
			if !d.Late {
				p.OnTime++
			}
		}
	}
	// уволен или удалён (Iliyar 2026-12-18: «здесь лишние сотрудники»): за месяц, где он не отработал ни дня, ему ничего
	// не выплачивали и аванса не было, оклад и премию не начисляем — раньше премия начислялась каждый месяц и копилась
	// ложным долгом. Месяцы, за которые ему платили (даже без отметок прихода), считаются как раньше.
	p.Gone = !u.Active
	if p.Gone && len(days) == 0 && advancesPaid(uid, ym) == 0 && !hasSalaryPay(uid, ym) {
		p.Salary, p.Bonus = 0, 0
	}
	p.DaysMonth = workdaysInMonth(mt)
	p.SalaryDue = p.Salary
	if tracked && setting("salary_by_days") == "1" && p.DaysMonth > 0 {
		p.ByDays = true
		dd := p.DaysPaid
		if dd > p.DaysMonth {
			dd = p.DaysMonth
		}
		p.SalaryDue = int(math.Round(float64(p.Salary) * float64(dd) / float64(p.DaysMonth)))
	}
	// штрафы: сначала с премии; если премии не хватило — с оклада (если так выбрано в настройках)
	p.FineOrder = "bonus"
	if tracked && setting("fine_order") == "bonus_salary" {
		p.FineOrder = "bonus_salary"
	}
	p.Deductions = p.Fines
	if p.Deductions > p.Bonus {
		p.Deductions = p.Bonus
		if p.FineOrder == "bonus_salary" {
			p.SalaryFine = p.Fines - p.Bonus
			if p.SalaryFine > p.SalaryDue {
				p.SalaryFine = p.SalaryDue
			}
		}
	}
	p.BonusAfter = p.Bonus - p.Deductions
	hours := float64(p.DaysMonth * 8)
	if hours > 0 {
		p.OvertimePay = int(math.Round(float64(p.Salary) / hours * settingFloat("overtime_coef") * float64(p.OvertimeMin) / 60))
	}
	p.Total = p.SalaryDue - p.SalaryFine + p.BonusAfter + p.OvertimePay
	p.Advance = advancesPaid(uid, ym)
	p.ToPay = p.Total - p.Advance
	db.QueryRow(`SELECT COUNT(*) FROM history WHERE user_id=? AND action LIKE 'Готово:%' AND created_at>=? AND created_at<=?`, uid, from, to+" 23:59:59").Scan(&p.Passed)
	return p
}

func hPayroll(w http.ResponseWriter, r *http.Request, u *User) {
	m := r.URL.Query().Get("month")
	var ids []int64
	// продажники считаются в «Зарплате продаж» (salespay.go), здесь только отдел исполнения
	rows, _ := db.Query(`SELECT id FROM users WHERE role NOT IN ('director','admin','pending','sales','rop') ORDER BY active DESC, id`)
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	out := []*Pay{}
	tot := map[string]int{}
	for _, id := range ids {
		p := computePay(id, m)
		// уволенный или удалённый — только если ему ещё должны, переплатили или в этом месяце были выплаты
		if p != nil && p.Gone && p.Left == 0 && p.Paid == 0 && p.Advance == 0 {
			continue
		}
		if p != nil {
			out = append(out, p)
			tot["total"] += p.Total
			tot["advance"] += p.Advance
			tot["to_pay"] += p.ToPay
			tot["carry"] += p.Carry
			tot["due"] += p.Due
			tot["paid"] += p.Paid
			tot["left"] += p.Left
			tot["fines"] += p.Fines
		}
	}
	_, _, mt := monthRange(m)
	ym := mt.Format("2006-01")
	writeJSON(w, map[string]any{"rows": out, "totals": tot, "month": ym, "window": payWindow(ym),
		"fines": map[string]int{"late": settingInt("fine_late"), "overdue": settingInt("fine_overdue"), "break": settingInt("fine_break")},
		"rules": map[string]any{"track_from": payTrackFrom(), "by_days": setting("salary_by_days") == "1", "fine_order": setting("fine_order"),
			"warn_first": map[string]bool{"late": setting("warn_first_late") == "1", "overdue": setting("warn_first_overdue") == "1", "break": setting("warn_first_break") == "1"}}})
}

// payWindow: когда выплачивается зарплата за месяц — с 1 по 7 число следующего месяца (число меняется в настройках).
func payWindow(ym string) map[string]any {
	_, _, mt := monthRange(ym)
	next := mt.AddDate(0, 1, 0)
	to := settingInt("pay_day_to")
	if to < 1 || to > 28 {
		to = 7
	}
	last := next.AddDate(0, 0, to-1)
	return map[string]any{"from": next.Format(dayLayout), "to": last.Format(dayLayout), "late": todayS() > last.Format(dayLayout)}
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
		"rules": payRules(),
	})
}

// payRules: правила рабочего времени и штрафов простыми словами — для сотрудника («Мои показатели», «Моя зарплата»).
func payRules() []string {
	warn := []string{}
	for _, k := range []string{"late", "overdue", "break"} {
		if setting("warn_first_"+k) == "1" {
			warn = append(warn, strings.ToLower(ViolationNames[k]))
		}
	}
	rules := []string{
		fmt.Sprintf("Рабочий день %s–%s, обед %s–%s", setting("work_start"), setting("work_end"), setting("lunch_start"), setting("lunch_end")),
		"Рабочий день начинается, когда утром входишь в программу по логину и паролю. Уходя, нажми «Закончить работу»",
		fmt.Sprintf("В %s программа сама выходит. Если войдёшь снова, это время считается переработкой", setting("work_end")),
		fmt.Sprintf("Опоздание считается после %s", setting("late_after")),
		fmt.Sprintf("Короткий перерыв до %d мин за раз, обычные перерывы до %d мин в день (кнопка «Отойти»)", settingInt("limit_wc"), settingInt("limit_brk")),
	}
	if len(warn) > 0 {
		rules = append(rules, "Первый раз за месяц только предупреждение: "+strings.Join(warn, ", ")+". Остальные нарушения — сразу штраф")
	} else {
		rules = append(rules, "Каждое нарушение — сразу штраф, без предупреждения")
	}
	if setting("fine_order") == "bonus" {
		rules = append(rules, "Штрафы снимаются только с премии, оклад не уменьшается")
	} else {
		rules = append(rules, "Штрафы снимаются сначала с премии, а когда премия закончилась — с оклада")
	}
	if setting("salary_by_days") == "1" {
		rules = append(rules, "Оклад начисляется за отработанные дни")
	}
	return append(rules, fmt.Sprintf("Зарплата за месяц выплачивается с 1 по %d число следующего месяца. Что не выплачено, переходит на следующий месяц", settingInt("pay_day_to")))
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
		m["live"] = liveStatus(x.id, day, wd, ok)
		if p := computePayMonth(x.id, day[:7]); p != nil { // штрафы за месяц этого дня (страница «Рабочее время»)
			m["fines_month"], m["fine_counts"] = p.Fines, p.Counts
		}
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
					m["idle_min"] = int(now().Sub(parseTS(wd.Ping)).Minutes()) // сейчас нет на месте: программа закрыта
					m["idle_from"] = wd.Ping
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
		assignAllOrphans()    // студенты без ответственного — сотруднику своей должности, когда он появился
		archiveDeletedStaff() // карточки удалённых сотрудников — в архив
		cleanSessions()
		maybeBackup()
		maybeCheckUpdate()
		maybeAutoUpdate()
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

// ---------- конец рабочего дня ----------

// minuteLoop раз в минуту: в конце рабочего дня программа сама выводит сотрудников,
// а переработку закрывает, если программу закрыли, не выйдя из неё.
func minuteLoop() {
	defer func() {
		if e := recover(); e != nil {
			log.Printf("Задача конца рабочего дня упала: %v", e)
			time.Sleep(time.Minute)
			go minuteLoop()
		}
	}()
	for {
		endOfDayKick()
		closeIdleOvertime()
		time.Sleep(time.Minute)
	}
}

const kickText = "Рабочий день закончился в %s, программа вышла сама. Нужно ещё поработать — войди снова: это время запишется как переработка."

// endOfDayKick: в будний день в конце рабочего дня закрывает открытые дни и выводит сотрудников из программы
// (один раз за день). Кто войдёт снова после этого, работает сверхурочно (clockIn → ot_start).
func endOfDayKick() {
	day := todayS()
	endS := setting("work_end")
	end := hm(day, endS)
	if !isWeekday(day) || now().Before(end) || setting("kick_day") == day {
		return
	}
	setSetting("kick_day", day)
	type open struct {
		uid        int64
		came, ping string
	}
	var list []open
	rows, _ := db.Query(`SELECT user_id,came,last_ping FROM workdays WHERE day=? AND left_at='' AND ot_start=''`, day)
	for rows.Next() {
		var x open
		rows.Scan(&x.uid, &x.came, &x.ping)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		left := end
		if p := parseTS(x.ping); p.Before(end.Add(-10 * time.Minute)) {
			left = p // программу закрыли раньше: ушёл, когда она последний раз была открыта
		}
		if c := parseTS(x.came); left.Before(c) {
			left = c
		}
		closeAway(x.uid, left.Format(tsLayout))
		db.Exec(`UPDATE workdays SET left_at=? WHERE user_id=? AND day=?`, left.Format(tsLayout), x.uid, day)
	}
	db.Exec(`UPDATE sessions SET kicked=? WHERE as_by IS NULL AND kicked='' AND user_id IN (SELECT id FROM users WHERE role NOT IN ('director','admin'))`, fmt.Sprintf(kickText, endS))
}

// closeIdleOvertime: переработка идёт, а программа закрыта больше 15 минут — считаем до последней активности.
func closeIdleOvertime() {
	type ot struct {
		uid  int64
		ping string
	}
	var list []ot
	rows, _ := db.Query(`SELECT user_id,last_ping FROM workdays WHERE ot_start<>'' AND (last_ping<? OR day<?)`, now().Add(-15*time.Minute).Format(tsLayout), todayS())
	for rows.Next() {
		var x ot
		rows.Scan(&x.uid, &x.ping)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		stopOvertime(x.uid, parseTS(x.ping))
	}
}
