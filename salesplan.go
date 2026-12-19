package main

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

// План отдела продаж (Iliyar, 2026-12-18).
//   - План — на каждый месяц: общий план отдела (₸) и личный план каждого продажника (₸).
//   - Выполнение — деньги, которые клиенты реально заплатили в этом месяце (оплаты минус возвраты этого месяца),
//     а не сумма договоров: договор на 3 700 000, оплачено 1 000 000 — в план идёт 1 000 000. Рядом — число продаж
//     (сделок с первой оплатой в месяце, как для оклада, spMinSales). Месяц оплаты — как в зарплате продаж:
//     неделя относится к месяцу своего воскресенья.
//   - Ставят: директор и администратор — любые планы в любой день; руководитель отдела продаж (РОП) — план своего
//     отдела и личные планы своих продажников, только на следующий месяц и только в последние 5 дней текущего;
//     с 1 числа РОП ничего не меняет. Продажник план не меняет, видит свой и план отдела.
//   - План — только цель: на оклад и проценты бонуса не влияет.

const planEditDays = 5 // РОП ставит план на следующий месяц в последние столько дней месяца

func init() {
	schema = append(schema,
		`CREATE TABLE IF NOT EXISTS sp_plans(
			id INTEGER PRIMARY KEY,
			month TEXT NOT NULL,
			dept_id INTEGER NOT NULL DEFAULT 0,
			staff_id INTEGER NOT NULL DEFAULT 0,
			amount INTEGER NOT NULL,
			set_by INTEGER NOT NULL DEFAULT 0,
			set_name TEXT NOT NULL DEFAULT '',
			set_at TEXT NOT NULL DEFAULT '')`,
		// план отдела: dept_id, staff_id=0; личный: dept_id=0, staff_id
		`CREATE UNIQUE INDEX IF NOT EXISTS sp_plans_key ON sp_plans(month, dept_id, staff_id)`)
	auditNames["POST /api/salesplan"] = "Поставил план продаж"
	// архив отдела (Iliyar, 2026-12-18: «Центр — в архив, чтобы никто не видел; возобновим — сразу подключим»)
	addColumns = append(addColumns, [3]string{"sp_depts", "archived", "INTEGER NOT NULL DEFAULT 0"})
}

// planWindow: когда РОП может поставить план на месяц month — последние planEditDays дней прошлого месяца.
func planWindow(month string) (from, to string) {
	m, err := time.ParseInLocation("2006-01", month, time.Local)
	if err != nil {
		return "", ""
	}
	last := m.AddDate(0, 0, -1) // последний день прошлого месяца
	return last.AddDate(0, 0, -(planEditDays - 1)).Format(dayLayout), last.Format(dayLayout)
}

func planWindowOpen(month string) bool {
	from, to := planWindow(month)
	t := todayS()
	return from != "" && t >= from && t <= to
}

type planFact struct {
	Plan   int64  `json:"plan"`
	Fact   int64  `json:"fact"`   // деньги, пришедшие за месяц
	Sales  int    `json:"sales"`  // продаж: сделок с первой оплатой в месяце
	Deals  int    `json:"deals"`  // договоров за месяц (по дате договора)
	Amount int64  `json:"amount"` // их сумма
	By     string `json:"by,omitempty"`
	At     string `json:"at,omitempty"`
}

type planMember struct {
	planFact
	StaffID int64  `json:"staff_id"`
	Name    string `json:"name"`
	Me      bool   `json:"me,omitempty"`
}

type planDept struct {
	planFact
	ID      int64        `json:"id"`
	Name    string       `json:"name"`
	Members []planMember `json:"members"`
}

// planMoney: деньги и продажи месяца по сделкам, которые выбирает keep.
func (w *spWorld) planMoney(month string, keep func(d *spDeal) bool) (money int64, sales int) {
	for _, d := range w.deals {
		if !keep(d) {
			continue
		}
		first := ""
		for _, p := range d.Payments {
			if p.Amount <= 0 || p.Date == "" {
				continue
			}
			if first == "" || p.Date < first {
				first = p.Date
			}
			if payMonthOfDay(p.Date, w.ov) == month {
				money += p.Amount
			}
		}
		for _, r := range d.Refunds {
			if r.Date != "" && payMonthOfDay(r.Date, w.ov) == month {
				money -= r.Amount
			}
		}
		if first == "" && d.LegacyPaid > 0 {
			first = d.Date
		}
		if first != "" && !d.Terminated() && payMonthOfDay(first, w.ov) == month {
			sales++
		}
	}
	return
}

type planRec struct {
	amount int64
	by, at string
}

func loadPlans(month string) map[[2]int64]planRec {
	out := map[[2]int64]planRec{}
	rows, err := db.Query(`SELECT dept_id,staff_id,amount,set_name,set_at FROM sp_plans WHERE month=?`, month)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d, s, a int64
		var by, at string
		if rows.Scan(&d, &s, &a, &by, &at) == nil {
			out[[2]int64{d, s}] = planRec{a, by, at}
		}
	}
	return out
}

// planScope: кого видит и кому может ставить план пользователь. depts == nil — все отделы продаж.
type planScope struct {
	full   bool       // директор или администратор
	me     *SpStaff   // карточка продажника или РОП
	rop    bool       // руководитель отдела продаж
	team   []*SpStaff // РОП: его продажники
	deptID *int64     // РОП: его отдел (nil — все отделы продаж)
}

func planScopeOf(w http.ResponseWriter, sw *spWorld, u *User) *planScope {
	if u.IsDirector() {
		return &planScope{full: true}
	}
	if !salesRole(u.Role) {
		fail(w, 403, "План продаж видят директор, администратор и отдел продаж")
		return nil
	}
	me := sw.staffOfUser(u.ID)
	if me == nil {
		fail(w, 404, "Карточка продажника не найдена: попросите директора проверить «Зарплата продаж → Сотрудники»")
		return nil
	}
	sc := &planScope{me: me, rop: u.Role == "rop", deptID: me.DeptID}
	if sc.rop {
		sc.team = append([]*SpStaff{me}, teamOf(sw, me)...)
	}
	return sc
}

func salesDept(dp *SpDept) bool { return dp != nil && (dp.Kind == "sales" || dp.Kind == "center") }

// GET /api/salesplan?month=ГГГГ-ММ
func hSalesPlan(w http.ResponseWriter, r *http.Request, u *User) {
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	sc := planScopeOf(w, sw, u)
	if sc == nil {
		return
	}
	month := r.URL.Query().Get("month")
	if !spMonthOK(month) {
		month = now().Format("2006-01")
	}
	depts := sc.depts(sw, month)
	from, to := planWindow(month)
	canEdit := sc.full || (sc.rop && planWindowOpen(month))
	writeJSON(w, map[string]any{"month": month, "depts": depts, "can_edit": canEdit, "full": sc.full, "rop": sc.rop,
		"window": map[string]string{"from": from, "to": to}, "next": nextMonth(now().Format("2006-01")),
		"days": sc.daily(sw, month, depts), "today": todayS()})
}

// depts: план и выполнение месяца по отделам продаж — только продажники и РОП из «Сотрудников» (Iliyar, 2026-12-18:
// «план — только для отдела продаж, по-простому»); колл-центр (ЦЕНТР), исполнители, маркетинг и карточки без учётки — не здесь.
// Выполнение отдела — сумма его продажников, чтобы цифры сходились со списком.
func (sc *planScope) depts(sw *spWorld, month string) []*planDept {
	plans := loadPlans(month)
	staff := sw.staffFor(month)
	visible := map[int64]bool{}
	switch {
	case sc.full:
		for _, s := range staff {
			visible[s.ID] = true
		}
	case sc.rop:
		for _, s := range sc.team {
			visible[s.ID] = true
		}
	default:
		visible[sc.me.ID] = true
	}
	member := func(s *SpStaff) planMember {
		m := planMember{StaffID: s.ID, Name: s.Name, Me: sc.me != nil && s.ID == sc.me.ID}
		p := plans[[2]int64{0, s.ID}]
		m.Plan, m.By, m.At = p.amount, p.by, p.at
		mine := func(d *spDeal) bool { return d.Seller == s.ID }
		m.Fact, m.Sales = sw.planMoney(month, mine)
		m.Deals, m.Amount = sw.planDeals(month, mine)
		return m
	}
	byDept := map[int64]*planDept{}
	order := []int64{}
	add := func(did int64, name string) *planDept {
		pd := &planDept{ID: did, Name: name, Members: []planMember{}}
		if did != 0 {
			p := plans[[2]int64{did, 0}]
			pd.Plan, pd.By, pd.At = p.amount, p.by, p.at
		}
		byDept[did] = pd
		order = append(order, did)
		return pd
	}
	for _, s := range staff {
		if !visible[s.ID] || s.UserID == nil || !salesRole(s.UserRole) || s.Kind == "center" || s.Kind == "teacher" || s.Kind == "other" {
			continue
		}
		var did int64
		if s.DeptID != nil {
			did = *s.DeptID
		}
		dp := sw.depts[did]
		if did != 0 && (dp == nil || dp.Kind != "sales") {
			continue
		}
		pd := byDept[did]
		if pd == nil {
			name := "Без отдела"
			if dp != nil {
				name = dp.Name
			}
			pd = add(did, name)
		}
		m := member(s)
		pd.Members = append(pd.Members, m)
		pd.Fact += m.Fact
		pd.Sales += m.Sales
		pd.Deals += m.Deals
		pd.Amount += m.Amount
	}
	// РОП с отделом видит план своего отдела, даже если в отделе пока только он
	if !sc.full && sc.deptID != nil && byDept[*sc.deptID] == nil {
		if dp := sw.depts[*sc.deptID]; dp != nil && dp.Kind == "sales" {
			add(dp.ID, dp.Name)
		}
	}
	depts := []*planDept{}
	for _, id := range order {
		pd := byDept[id]
		sort.SliceStable(pd.Members, func(i, j int) bool { return pd.Members[i].Name < pd.Members[j].Name })
		if !sc.full && !sc.rop { // продажнику — только его личный план, без плана отдела (Илияр, 19.12.2026)
			pd.ID, pd.Plan, pd.By, pd.At = 0, 0, "", ""
		}
		depts = append(depts, pd)
	}
	sort.SliceStable(depts, func(i, j int) bool { return depts[i].ID != 0 && (depts[j].ID == 0 || depts[i].Name < depts[j].Name) })
	return depts
}

// planDeals: договоры месяца (по дате договора, неделя — к месяцу воскресенья): сколько и на какую сумму.
func (w *spWorld) planDeals(month string, keep func(d *spDeal) bool) (n int, amount int64) {
	for _, d := range w.deals {
		if keep(d) && !d.Terminated() && payMonthOfDay(d.Date, w.ov) == month {
			n++
			amount += d.Amount
		}
	}
	return
}

// planDay: деньги, пришедшие в этот день, — для графика «Собрано по дням» (Iliyar, 2026-12-18).
type planDay struct {
	Day  string `json:"day"`
	Work bool   `json:"work"` // рабочий день (Пн–Пт): по ним считается «нужно в день»
	Fact int64  `json:"fact"`
}

// daily: все дни месяца продаж (от понедельника первой недели до воскресенья последней — как в зарплате продаж)
// и сколько денег пришло в каждый день от видимых продажников.
func (sc *planScope) daily(sw *spWorld, month string, depts []*planDept) []planDay {
	weeks := weeksOfMonth(month, sw.ov)
	if len(weeks) == 0 {
		return []planDay{}
	}
	mine := map[int64]bool{}
	for _, dp := range depts {
		for _, m := range dp.Members {
			mine[m.StaffID] = true
		}
	}
	got := map[string]int64{}
	for _, d := range sw.deals {
		if !mine[d.Seller] {
			continue
		}
		for _, p := range d.Payments {
			if p.Amount > 0 && p.Date != "" && payMonthOfDay(p.Date, sw.ov) == month {
				got[p.Date] += p.Amount
			}
		}
		for _, r := range d.Refunds {
			if r.Date != "" && payMonthOfDay(r.Date, sw.ov) == month {
				got[r.Date] -= r.Amount
			}
		}
	}
	out := []planDay{}
	for _, wk := range weeks {
		t, ok := parseDay(wk.Key)
		if !ok {
			continue
		}
		for i := 0; i < 7; i++ {
			d := t.AddDate(0, 0, i)
			k := d.Format(dayLayout)
			out = append(out, planDay{Day: k, Work: d.Weekday() != time.Saturday && d.Weekday() != time.Sunday, Fact: got[k]})
		}
	}
	return out
}

// GET /api/salesplan/months: отчёт по месяцам — план, собрано, договоры и продажи по каждому месяцу и по каждому
// продажнику (то, что видит этот человек). Месяцы — с первого месяца со сделками по текущий.
func hSalesPlanMonths(w http.ResponseWriter, r *http.Request, u *User) {
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	sc := planScopeOf(w, sw, u)
	if sc == nil {
		return
	}
	cur := now().Format("2006-01")
	first := cur
	for _, d := range sw.deals {
		if m := payMonthOfDay(d.Date, sw.ov); m != "" && m < first {
			first = m
		}
	}
	type row struct {
		Month  string       `json:"month"`
		Plan   int64        `json:"plan"`
		Fact   int64        `json:"fact"`
		Sales  int          `json:"sales"`
		Deals  int          `json:"deals"`
		Amount int64        `json:"amount"`
		People []planMember `json:"people"`
	}
	months := []row{}
	for m := first; m <= cur && len(months) < 120; m = nextMonth(m) {
		x := row{Month: m, People: []planMember{}}
		for _, dp := range sc.depts(sw, m) {
			x.Plan += dp.Plan
			x.Fact += dp.Fact
			x.Sales += dp.Sales
			x.Deals += dp.Deals
			x.Amount += dp.Amount
			x.People = append(x.People, dp.Members...)
		}
		if !sc.full && !sc.rop { // продажник: свой личный план вместо плана отдела
			x.Plan = 0
			for _, p := range x.People {
				x.Plan += p.Plan
			}
		}
		months = append(months, x)
	}
	writeJSON(w, map[string]any{"months": months})
}

func nextMonth(m string) string {
	t, err := time.ParseInLocation("2006-01", m, time.Local)
	if err != nil {
		return m
	}
	return t.AddDate(0, 1, 0).Format("2006-01")
}

// POST /api/salesplan {month, dept_id | staff_id, amount}: поставить план (0 — убрать).
func hSetSalesPlan(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Month   string `json:"month"`
		DeptID  int64  `json:"dept_id"`
		StaffID int64  `json:"staff_id"`
		Amount  int64  `json:"amount"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if !spMonthOK(in.Month) {
		fail(w, 400, "Неверный месяц")
		return
	}
	if (in.DeptID == 0) == (in.StaffID == 0) {
		fail(w, 400, "Укажи отдел или продажника")
		return
	}
	if in.Amount < 0 || in.Amount > 1e12 {
		fail(w, 400, "План не может быть меньше нуля")
		return
	}
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	sc := planScopeOf(w, sw, u)
	if sc == nil {
		return
	}
	if in.DeptID != 0 && !salesDept(sw.depts[in.DeptID]) {
		fail(w, 404, "Отдел продаж не найден")
		return
	}
	if in.StaffID != 0 && sw.byID[in.StaffID] == nil {
		fail(w, 404, "Продажник не найден")
		return
	}
	if !sc.full {
		if !sc.rop {
			fail(w, 403, "План ставят руководитель отдела продаж, директор и администратор")
			return
		}
		if !planWindowOpen(in.Month) {
			from, to := planWindow(in.Month)
			fail(w, 403, "План на "+monthNameRu(in.Month)+" руководитель ставит только с "+dmy(from)+" по "+dmy(to)+". Исправить сейчас могут директор или администратор")
			return
		}
		if in.DeptID != 0 && (sc.deptID == nil || *sc.deptID != in.DeptID) {
			fail(w, 403, "Это не твой отдел")
			return
		}
		if in.StaffID != 0 {
			mine := false
			for _, s := range sc.team {
				mine = mine || s.ID == in.StaffID
			}
			if !mine {
				fail(w, 403, "Это продажник не твоего отдела")
				return
			}
		}
	}
	if in.Amount == 0 {
		db.Exec(`DELETE FROM sp_plans WHERE month=? AND dept_id=? AND staff_id=?`, in.Month, in.DeptID, in.StaffID)
	} else if _, err := db.Exec(`INSERT INTO sp_plans(month,dept_id,staff_id,amount,set_by,set_name,set_at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(month,dept_id,staff_id) DO UPDATE SET amount=excluded.amount, set_by=excluded.set_by, set_name=excluded.set_name, set_at=excluded.set_at`,
		in.Month, in.DeptID, in.StaffID, in.Amount, u.ID, u.Name, nowS()); err != nil {
		fail(w, 500, err.Error())
		return
	}
	who := ""
	if in.DeptID != 0 {
		who = "отдел «" + sw.depts[in.DeptID].Name + "»"
	} else {
		who = sw.byID[in.StaffID].Name
	}
	auditDetail(r, strings.TrimSpace(who+", "+monthNameRu(in.Month)+": "+fmtMoney(in.Amount)))
	writeJSON(w, map[string]any{"ok": true})
}

// monthNameRu: «январь 2027».
func monthNameRu(m string) string {
	t, err := time.ParseInLocation("2006-01", m, time.Local)
	if err != nil {
		return m
	}
	names := []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}
	return names[t.Month()-1] + " " + t.Format("2006")
}
