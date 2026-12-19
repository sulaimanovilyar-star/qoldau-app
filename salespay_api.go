package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Запросы раздела «Зарплата продаж» (директор, маршруты d(...)) и экрана продажника
// «Мои продажи» (маршруты a(...), только роль sales и только свои данные — проверка здесь, на сервере).

func spWorldOr500(w http.ResponseWriter) *spWorld {
	sw, err := loadSpWorld()
	if err != nil {
		fail(w, 500, err.Error())
		return nil
	}
	return sw
}

func spMonthQ(r *http.Request) string {
	m := r.URL.Query().Get("month")
	if !spMonthOK(m) {
		m = now().Format("2006-01")
	}
	return m
}

func spClosedMonth(month string) bool {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM sp_closed WHERE month=?`, month).Scan(&n)
	return n > 0
}

const spClosedMsg = "Месяц закрыт: правки запрещены. Чтобы исправить, сначала откройте месяц"

// ---------- директор: ведомость месяца ----------

func hSalesPay(w http.ResponseWriter, r *http.Request, u *User) {
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	month := spMonthQ(r)
	rows := sw.rows(month)
	list := make([]*SpRow, 0, len(rows))
	for _, x := range rows {
		list = append(list, x)
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	type tot struct {
		Salary, Sales, Manual, Deduction, Advance, Gross, Paid, Remaining, Overpaid, Debt int64
	}
	var t tot
	for _, x := range list {
		t.Salary += x.Salary
		t.Sales += x.SalesBonus
		t.Manual += x.Manual
		t.Deduction += x.Deduction
		t.Advance += x.Advance
		t.Gross += x.Gross
		t.Paid += x.Settle.PaidTotal
		t.Remaining += x.Settle.NetRemaining
		t.Overpaid += x.Settle.Overpaid
		t.Debt += x.Settle.AdvanceDebt
	}
	c, closed := sw.closed[month]
	// сделки месяца без продажника: бонус по ним никому не начислен
	noSeller := []map[string]any{}
	orphan := map[string]int64{"count": 0, "refunds": 0}
	for _, d := range sw.deals {
		if payMonthOfDay(d.Date, sw.ov) == month && d.Seller == 0 && d.Amount > 0 {
			noSeller = append(noSeller, map[string]any{"id": d.ID, "client": d.Client, "date": d.Date, "amount": d.Amount, "manager": d.Manager, "program": d.Program})
		}
		if d.Seller == 0 {
			if day := spClawDay(d.Deal); day != "" && payMonthOfDay(day, sw.ov) == month {
				orphan["count"]++
				orphan["refunds"] += d.RefundTotal()
			}
		}
	}
	months := spMonthsList(sw)
	writeJSON(w, map[string]any{
		"month": month, "rows": list, "totals": map[string]int64{"salary": t.Salary, "sales": t.Sales, "manual": t.Manual, "deduction": t.Deduction, "advance": t.Advance,
			"gross": t.Gross, "paid": t.Paid, "remaining": t.Remaining, "overpaid": t.Overpaid, "debt": t.Debt},
		"weeks": weeksOfMonth(month, sw.ov), "closed": closed, "closed_at": c.At, "closed_by": c.By,
		"no_seller": noSeller, "orphan_refunds": orphan, "auto_from": sw.autoFrom, "months": months,
		"kinds": SpKindNames, "item_names": SpItemNames, "status_names": SpStatusNames, "today": sw.today,
	})
}

// spMonthsList — месяцы, где есть сделки или ведомость (для выбора и отчёта).
func spMonthsList(sw *spWorld) []string {
	set := map[string]bool{now().Format("2006-01"): true}
	for _, d := range sw.deals {
		if m := payMonthOfDay(d.Date, sw.ov); m != "" {
			set[m] = true
		}
	}
	for _, m := range sw.entries {
		for k := range m {
			set[k] = true
		}
	}
	for _, l := range sw.items {
		for _, it := range l {
			set[it.Month] = true
		}
	}
	for k := range sw.closed {
		set[k] = true
	}
	out := keysOf(set)
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// hSalesPayReport — отчёт директора по месяцам: начислено, выплачено, остаток, бонусы.
func hSalesPayReport(w http.ResponseWriter, r *http.Request, u *User) {
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	months := spMonthsList(sw)
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	type mrow struct {
		Month     string           `json:"month"`
		Closed    bool             `json:"closed"`
		Salary    int64            `json:"salary"`
		Sales     int64            `json:"sales"`
		Manual    int64            `json:"manual"`
		Deduction int64            `json:"deduction"`
		Advance   int64            `json:"advance"`
		Gross     int64            `json:"gross"`
		Paid      int64            `json:"paid"`
		Remaining int64            `json:"remaining"`
		Debt      int64            `json:"debt"`
		ByStaff   map[string]int64 `json:"by_staff"` // начислено по сотрудникам
	}
	out := []mrow{}
	names := map[string]bool{}
	for i := len(months) - 1; i >= 0; i-- {
		m := months[i]
		if from != "" && m < from || to != "" && m > to {
			continue
		}
		x := mrow{Month: m, ByStaff: map[string]int64{}}
		_, x.Closed = sw.closed[m]
		for _, rw := range sw.rows(m) {
			x.Salary += rw.Salary
			x.Sales += rw.SalesBonus
			x.Manual += rw.Manual
			x.Deduction += rw.Deduction
			x.Advance += rw.Advance
			x.Gross += rw.Gross
			x.Paid += rw.Settle.PaidTotal
			x.Remaining += rw.Settle.NetRemaining
			x.Debt += rw.Settle.AdvanceDebt
			if rw.Gross != 0 {
				x.ByStaff[rw.Name] += rw.Gross
				names[rw.Name] = true
			}
		}
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Month > out[j].Month })
	nl := keysOf(names)
	sort.Strings(nl)
	writeJSON(w, map[string]any{"months": out, "staff": nl})
}

// hSalesPayJournal — журнал бонусов: каждая сделка месяца и что по ней начислено.
func hSalesPayJournal(w http.ResponseWriter, r *http.Request, u *User) {
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	month := spMonthQ(r)
	staff := sw.staffFor(month)
	byID := map[int64]*SpStaff{}
	for _, s := range staff {
		byID[s.ID] = s
	}
	rows := sw.rows(month)
	type jr struct {
		DealID   int64   `json:"deal_id"`
		Date     string  `json:"date"`
		Week     string  `json:"week"`
		Client   string  `json:"client"`
		Contract string  `json:"contract_no"`
		Program  string  `json:"program"`
		Seller   string  `json:"seller"`
		Amount   int64   `json:"amount"`
		Paid     int64   `json:"paid"`
		Eligible bool    `json:"eligible"`
		Pct      float64 `json:"pct"`
		Fixed    int64   `json:"fixed"`
		Bonus    int64   `json:"bonus"`
		WeekPaid bool    `json:"week_paid"`
		Why      string  `json:"why"`
	}
	out := []jr{}
	for _, d := range sw.deals {
		if payMonthOfDay(d.Date, sw.ov) != month {
			continue
		}
		x := jr{DealID: d.ID, Date: d.Date, Week: weekKeyOfDay(d.Date), Client: d.Client, Contract: d.ContractNo, Program: d.Program, Amount: d.Amount, Paid: d.Paid()}
		st := byID[d.Seller]
		if st == nil {
			x.Why = "не указан продажник"
			out = append(out, x)
			continue
		}
		x.Seller = st.Name
		if rw := rows[st.ID]; rw != nil {
			for _, wk := range rw.Weeks {
				if wk.Key == x.Week {
					x.WeekPaid = wk.Paid
					x.Pct = wk.Pct
				}
			}
		}
		switch {
		case st.Kind == "center":
			x.Eligible, x.Pct, x.Why = true, st.Rule.Pct, "ЦЕНТР: % от оплат по их датам — см. «Недели»"
		case st.Kind != "manager":
			x.Why = SpKindNames[st.Kind]
		case month < sw.autoFrom:
			x.Why = "до " + monthName(sw.autoFrom) + " бонус вносили вручную"
		case st.skips(d.Deal):
			x.Why = "4+6/6+6 или «без комиссии»: этому сотруднику бонус не начисляется"
		case !spEligible(d.Deal):
			x.Why = "клиент ещё не заплатил нужную часть"
		default:
			x.Eligible = true
			if d.Amount > st.Rule.BigFrom && st.Rule.BigBonus > 0 {
				x.Fixed, x.Bonus, x.Pct = st.Rule.BigBonus, st.Rule.BigBonus, 0
			} else if st.Rule.Weekly {
				x.Bonus = pctOf(d.Amount, x.Pct)
			}
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	writeJSON(w, out)
}

var monthsRu = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}

func monthName(m string) string {
	if !spMonthOK(m) {
		return m
	}
	n, _ := strconv.Atoi(m[5:])
	return monthsRu[n-1] + " " + m[:4]
}

// ---------- директор: сотрудники и отделы ----------

func hSalesStaff(w http.ResponseWriter, r *http.Request, u *User) {
	ensureSalesStaff()
	staff, err := loadStaff()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	depts := []*SpDept{}
	for _, d := range loadDepts() {
		depts = append(depts, d)
	}
	sort.Slice(depts, func(i, j int) bool { return depts[i].Name < depts[j].Name })
	type ur struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	}
	users := []ur{}
	rows, _ := db.Query(`SELECT id,name,role FROM users WHERE deleted=0 AND role NOT IN ('pending') ORDER BY role NOT IN ('sales','rop'), name`)
	for rows.Next() {
		var x ur
		rows.Scan(&x.ID, &x.Name, &x.Role)
		users = append(users, x)
	}
	rows.Close()
	writeJSON(w, map[string]any{"staff": staff, "depts": depts, "users": users, "kinds": SpKindNames,
		"settings": map[string]string{"sp_auto_from": setting("sp_auto_from"), "sp_sell_create": setting("sp_sell_create"), "sp_sell_pay": setting("sp_sell_pay"), "sp_sell_salary": setting("sp_sell_salary")}})
}

type staffIn struct {
	Name         *string `json:"name"`
	Position     *string `json:"position"`
	Kind         *string `json:"kind"`
	DeptID       *int64  `json:"dept_id"`
	UserID       *int64  `json:"user_id"`
	Salary       *int64  `json:"salary"`
	HireDate     *string `json:"hire_date"`
	SalaryFrom   *string `json:"salary_from"`
	ArchivedFrom *string `json:"archived_from"`
	Rule         *SpRule `json:"rule"`
}

func applyStaff(id int64, in *staffIn) string {
	var dbErr error
	set := func(col string, v any) {
		if _, err := db.Exec(`UPDATE sp_staff SET `+col+`=?, updated_at=?, edited=1 WHERE id=?`, v, nowS(), id); err != nil && dbErr == nil {
			dbErr = err
		}
	}
	if in.Name != nil {
		n := spCleanText(*in.Name, 200)
		if n == "" {
			return "Укажи ФИО"
		}
		set("name", n)
	}
	if in.Position != nil {
		set("position", spCleanText(*in.Position, 200))
	}
	if in.Kind != nil {
		if SpKindNames[*in.Kind] == "" {
			return "Неизвестный вид бонуса"
		}
		set("kind", *in.Kind)
	}
	if in.DeptID != nil {
		if *in.DeptID == 0 {
			set("dept_id", nil)
		} else {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM sp_depts WHERE id=?`, *in.DeptID).Scan(&n)
			if n == 0 {
				return "Отдел не найден"
			}
			set("dept_id", *in.DeptID)
			slMoveWith(id, *in.DeptID) // клиенты («Лиды») переходят в новый отдел вместе с продажником
		}
	}
	if in.UserID != nil {
		if *in.UserID == 0 {
			set("user_id", nil)
		} else {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM users WHERE id=? AND deleted=0`, *in.UserID).Scan(&n)
			if n == 0 {
				return "Учётка не найдена"
			}
			var other int64
			if db.QueryRow(`SELECT id FROM sp_staff WHERE user_id=? AND id<>?`, *in.UserID, id).Scan(&other) == nil {
				return "Эта учётка уже привязана к другому сотруднику продаж"
			}
			set("user_id", *in.UserID)
		}
	}
	if in.Salary != nil {
		if *in.Salary < 0 || *in.Salary > 1e10 {
			return "Оклад не может быть меньше нуля"
		}
		set("salary", *in.Salary)
	}
	for _, f := range []struct {
		p   *string
		col string
	}{{in.HireDate, "hire_date"}, {in.SalaryFrom, "salary_from"}} {
		if f.p != nil {
			v := strings.TrimSpace(*f.p)
			if v != "" && !validDay(v) {
				return "Неверная дата"
			}
			set(f.col, v)
		}
	}
	if in.ArchivedFrom != nil {
		v := strings.TrimSpace(*in.ArchivedFrom)
		if v != "" && !spMonthOK(v) {
			return "Месяц архива в виде ГГГГ-ММ"
		}
		set("archived_from", v)
	}
	if in.Rule != nil {
		rl := *in.Rule
		if rl.LowPct < 0 || rl.HighPct < 0 || rl.Pct < 0 || rl.DeptPct < 0 || rl.BigFrom < 0 || rl.BigBonus < 0 || rl.LowPct > 100 || rl.HighPct > 100 || rl.Pct > 100 || rl.DeptPct > 100 {
			return "Проценты от 0 до 100, суммы не меньше нуля"
		}
		if rl.MinHigh <= 0 {
			rl.MinHigh = 2
		}
		b, _ := json.Marshal(rl)
		set("rule", string(b))
	}
	if dbErr != nil {
		return "Не сохранилось: " + dbErr.Error()
	}
	return ""
}

func hSalesStaffCreate(w http.ResponseWriter, r *http.Request, u *User) {
	var in staffIn
	if readJSON(r, &in) != nil || in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		fail(w, 400, "Укажи ФИО")
		return
	}
	kind := "manager"
	if in.Kind != nil && SpKindNames[*in.Kind] != "" {
		kind = *in.Kind
	}
	b, _ := json.Marshal(defaultRule(kind))
	res, err := db.Exec(`INSERT INTO sp_staff(name,kind,rule,created_at,updated_at) VALUES(?,?,?,?,?)`, spCleanText(*in.Name, 200), kind, string(b), nowS(), nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	if m := applyStaff(id, &in); m != "" {
		db.Exec(`DELETE FROM sp_staff WHERE id=?`, id)
		fail(w, 400, m)
		return
	}
	writeJSON(w, map[string]any{"id": id})
}

func hSalesStaffUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM sp_staff WHERE id=?`, id).Scan(&n)
	if n == 0 {
		fail(w, 404, "Сотрудник не найден")
		return
	}
	var in staffIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	// смена вида бонуса без своих правил — правила по умолчанию для нового вида
	if in.Kind != nil && in.Rule == nil {
		var old string
		db.QueryRow(`SELECT kind FROM sp_staff WHERE id=?`, id).Scan(&old)
		if old != *in.Kind {
			rl := defaultRule(*in.Kind)
			in.Rule = &rl
		}
	}
	if m := applyStaff(id, &in); m != "" {
		fail(w, 400, m)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

type deptIn struct {
	Name     *string `json:"name"`
	Kind     *string `json:"kind"`
	Plan     *int64  `json:"plan"`
	Color    *string `json:"color"`
	Archived *bool   `json:"archived"` // «В архив» / «Вернуть»
}

var spDeptKinds = map[string]string{"sales": "Отдел продаж", "center": "ЦЕНТР", "language": "Языковой центр", "other": "Другой"}

func applyDept(id int64, in *deptIn) string {
	if in.Name != nil {
		n := spCleanText(*in.Name, 200)
		if n == "" {
			return "Укажи название отдела"
		}
		db.Exec(`UPDATE sp_depts SET name=? WHERE id=?`, n, id)
	}
	if in.Kind != nil {
		if spDeptKinds[*in.Kind] == "" {
			return "Неизвестный тип отдела"
		}
		db.Exec(`UPDATE sp_depts SET kind=? WHERE id=?`, *in.Kind, id)
	}
	if in.Plan != nil {
		if *in.Plan < 0 {
			return "План не может быть меньше нуля"
		}
		db.Exec(`UPDATE sp_depts SET plan=? WHERE id=?`, *in.Plan, id)
	}
	if in.Color != nil {
		db.Exec(`UPDATE sp_depts SET color=? WHERE id=?`, spCleanText(*in.Color, 20), id)
	}
	if in.Archived != nil {
		db.Exec(`UPDATE sp_depts SET archived=? WHERE id=?`, b2i(*in.Archived), id)
	}
	return ""
}

func hSalesDeptCreate(w http.ResponseWriter, r *http.Request, u *User) {
	var in deptIn
	if readJSON(r, &in) != nil || in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		fail(w, 400, "Укажи название отдела")
		return
	}
	res, err := db.Exec(`INSERT INTO sp_depts(name,created_at) VALUES(?,?)`, spCleanText(*in.Name, 200), nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	if m := applyDept(id, &in); m != "" {
		db.Exec(`DELETE FROM sp_depts WHERE id=?`, id)
		fail(w, 400, m)
		return
	}
	writeJSON(w, map[string]any{"id": id})
}

func hSalesDeptUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM sp_depts WHERE id=?`, id).Scan(&n)
	if n == 0 {
		fail(w, 404, "Отдел не найден")
		return
	}
	var in deptIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if m := applyDept(id, &in); m != "" {
		fail(w, 400, m)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func hSalesPaySettings(w http.ResponseWriter, r *http.Request, u *User) {
	var in map[string]string
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	for k, v := range in {
		v = strings.TrimSpace(v)
		switch k {
		case "sp_auto_from":
			if !spMonthOK(v) {
				fail(w, 400, "Месяц в виде ГГГГ-ММ")
				return
			}
		case "sp_sell_create", "sp_sell_pay", "sp_sell_salary":
			if v != "1" {
				v = "0"
			}
		default:
			continue
		}
		db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// hSalesDealSeller — директор указывает, чья это продажа (кому идёт бонус).
func hSalesDealSeller(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		DealID  int64 `json:"deal_id"`
		StaffID int64 `json:"staff_id"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	var date string
	if db.QueryRow(`SELECT date FROM deals WHERE id=?`, in.DealID).Scan(&date) != nil {
		fail(w, 404, "Сделка не найдена")
		return
	}
	var sid any
	if in.StaffID != 0 {
		var name string
		if db.QueryRow(`SELECT name FROM sp_staff WHERE id=?`, in.StaffID).Scan(&name) != nil {
			fail(w, 404, "Сотрудник не найден")
			return
		}
		sid = in.StaffID
		db.Exec(`UPDATE deals SET manager=? WHERE id=? AND manager=''`, name, in.DealID)
	}
	db.Exec(`UPDATE deals SET staff_id=?, updated_at=? WHERE id=?`, sid, nowS(), in.DealID)
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- директор: выплаты, записи ведомости, статус ----------

func spStaffExists(id int64) bool {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM sp_staff WHERE id=?`, id).Scan(&n)
	return n == 1
}

// hSalesWeekPay — отметить неделю выплаченной (сумма запоминается) или снять отметку.
func hSalesWeekPay(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		StaffID int64  `json:"staff_id"`
		Week    string `json:"week"`
		Paid    bool   `json:"paid"`
	}
	if readJSON(r, &in) != nil || !validDay(in.Week) || weekKeyOfDay(in.Week) != in.Week {
		fail(w, 400, "Неверная неделя")
		return
	}
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	st := sw.byID[in.StaffID]
	if st == nil {
		fail(w, 404, "Сотрудник не найден")
		return
	}
	month := payMonthOf(in.Week, sw.ov)
	if _, ok := sw.closed[month]; ok {
		fail(w, 400, spClosedMsg)
		return
	}
	if !in.Paid {
		db.Exec(`DELETE FROM sp_payouts WHERE staff_id=? AND kind='week' AND week=?`, in.StaffID, in.Week)
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	var bonus int64
	found := false
	for _, x := range sw.weekRows(st, month) {
		if x.Key == in.Week {
			bonus, found = x.Bonus, true
		}
	}
	if !found {
		fail(w, 400, "Неделя не найдена в расчётном месяце")
		return
	}
	if bonus <= 0 {
		fail(w, 400, "За эту неделю бонуса нет")
		return
	}
	if _, err := db.Exec(`INSERT INTO sp_payouts(staff_id,month,kind,week,amount,paid_at,paid_by) VALUES(?,?,'week',?,?,?,?) ON CONFLICT(staff_id,week) WHERE kind='week' DO NOTHING`,
		in.StaffID, month, in.Week, bonus, nowS(), u.Name); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "amount": bonus})
}

// hSalesPayAct — «Провести бонус» (закрывает и прошедшие невыплаченные недели), «Оплатить оклад»,
// «Доплата» и их отмена. Суммы считает сервер в момент нажатия.
func hSalesPayAct(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		StaffID int64  `json:"staff_id"`
		Month   string `json:"month"`
		Action  string `json:"action"` // bonus, unbonus, salary, unsalary, topup, untopup
	}
	if readJSON(r, &in) != nil || !spMonthOK(in.Month) {
		fail(w, 400, "Неверные данные")
		return
	}
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	if _, ok := sw.closed[in.Month]; ok {
		fail(w, 400, spClosedMsg)
		return
	}
	row := sw.rows(in.Month)[in.StaffID]
	if row == nil {
		fail(w, 404, "Сотрудника нет в этом месяце")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	ts := nowS()
	var amount int64
	setStatus := func(st string) {
		tx.Exec(`INSERT INTO sp_entries(staff_id,month,status,updated_at,edited) VALUES(?,?,?,?,1) ON CONFLICT(staff_id,month) DO UPDATE SET status=excluded.status, updated_at=excluded.updated_at, edited=1`, in.StaffID, in.Month, st, ts)
	}
	has := func(kind string) bool {
		for _, p := range row.Payouts {
			if p.Kind == kind && p.Month == in.Month {
				return true
			}
		}
		return false
	}
	switch in.Action {
	case "bonus":
		if has("bonus") {
			fail(w, 400, "Бонус уже проведён. Если остаток вырос — нажмите «Доплата»")
			return
		}
		// прошедшие недели с бонусом, которые ещё не отмечены, закрываются этой же выплатой
		batch := "b" + strconv.FormatInt(now().UnixNano(), 36)
		weekly := row.WeeklyPaid
		for _, x := range row.Weeks {
			if x.Bonus > 0 && !x.Paid && x.Ended {
				if _, err := tx.Exec(`INSERT INTO sp_payouts(staff_id,month,kind,week,amount,paid_at,paid_by,batch) VALUES(?,?,'week',?,?,?,?,?)`, in.StaffID, in.Month, x.Key, x.Bonus, ts, u.Name, batch); err != nil {
					fail(w, 500, err.Error())
					return
				}
				weekly += x.Bonus
			}
		}
		amount = spSettle(row.Gross, row.Salary, row.Advance, row.SalaryPaid, row.MonthPaid, weekly, row.CarriedIn).BonusRemaining
		if _, err := tx.Exec(`INSERT INTO sp_payouts(staff_id,month,kind,amount,paid_at,paid_by,batch) VALUES(?,?,'bonus',?,?,?,?)`, in.StaffID, in.Month, amount, ts, u.Name, batch); err != nil {
			fail(w, 500, err.Error())
			return
		}
		setStatus("paid")
	case "unbonus":
		var batch string
		if tx.QueryRow(`SELECT batch FROM sp_payouts WHERE staff_id=? AND month=? AND kind='bonus' ORDER BY id DESC LIMIT 1`, in.StaffID, in.Month).Scan(&batch) != nil {
			fail(w, 400, "Бонус не проводился")
			return
		}
		tx.Exec(`DELETE FROM sp_payouts WHERE staff_id=? AND month=? AND kind='bonus'`, in.StaffID, in.Month)
		if batch != "" {
			tx.Exec(`DELETE FROM sp_payouts WHERE staff_id=? AND kind='week' AND batch=?`, in.StaffID, batch)
		}
		setStatus("pending")
	case "salary":
		if has("salary") {
			fail(w, 400, "Оклад уже отмечен выплаченным")
			return
		}
		amount = row.Settle.SalaryRemaining
		if amount <= 0 {
			fail(w, 400, "Оклад к выплате: 0")
			return
		}
		if _, err := tx.Exec(`INSERT INTO sp_payouts(staff_id,month,kind,amount,paid_at,paid_by) VALUES(?,?,'salary',?,?,?)`, in.StaffID, in.Month, amount, ts, u.Name); err != nil {
			fail(w, 500, err.Error())
			return
		}
	case "unsalary":
		tx.Exec(`DELETE FROM sp_payouts WHERE staff_id=? AND month=? AND kind='salary'`, in.StaffID, in.Month)
	case "topup":
		if !has("bonus") {
			fail(w, 400, "Доплата делается после «Провести бонус»")
			return
		}
		amount = row.Settle.NetRemaining
		if amount <= 0 {
			fail(w, 400, "Остаток уже погашен, доплата не нужна")
			return
		}
		if _, err := tx.Exec(`INSERT INTO sp_payouts(staff_id,month,kind,amount,paid_at,paid_by) VALUES(?,?,'topup',?,?,?)`, in.StaffID, in.Month, amount, ts, u.Name); err != nil {
			fail(w, 500, err.Error())
			return
		}
	case "untopup":
		res, _ := tx.Exec(`DELETE FROM sp_payouts WHERE id=(SELECT id FROM sp_payouts WHERE staff_id=? AND month=? AND kind='topup' ORDER BY id DESC LIMIT 1)`, in.StaffID, in.Month)
		if n, _ := res.RowsAffected(); n == 0 {
			fail(w, 400, "Доплат нет")
			return
		}
	default:
		fail(w, 400, "Неизвестное действие")
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "amount": amount})
}

func hSalesItem(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		StaffID int64  `json:"staff_id"`
		Month   string `json:"month"`
		Kind    string `json:"kind"`
		Amount  int64  `json:"amount"`
		Date    string `json:"date"`
		Note    string `json:"note"`
	}
	if readJSON(r, &in) != nil || !spMonthOK(in.Month) {
		fail(w, 400, "Неверные данные")
		return
	}
	if SpItemNames[in.Kind] == "" {
		fail(w, 400, "Неизвестный вид записи")
		return
	}
	if in.Amount <= 0 || in.Amount > 1e10 {
		fail(w, 400, "Сумма должна быть больше нуля")
		return
	}
	if in.Date != "" && !validDay(in.Date) {
		fail(w, 400, "Неверная дата")
		return
	}
	if !spStaffExists(in.StaffID) {
		fail(w, 404, "Сотрудник не найден")
		return
	}
	if spClosedMonth(in.Month) {
		fail(w, 400, spClosedMsg)
		return
	}
	if in.Date == "" {
		in.Date = todayS()
	}
	res, err := db.Exec(`INSERT INTO sp_items(staff_id,month,kind,amount,date,note,by_user,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		in.StaffID, in.Month, in.Kind, in.Amount, in.Date, spCleanText(in.Note, 300), u.ID, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"id": id})
}

func hSalesItemDelete(w http.ResponseWriter, r *http.Request, u *User) {
	var month string
	if db.QueryRow(`SELECT month FROM sp_items WHERE id=?`, pathID(r)).Scan(&month) != nil {
		fail(w, 404, "Запись не найдена")
		return
	}
	if spClosedMonth(month) {
		fail(w, 400, spClosedMsg)
		return
	}
	db.Exec(`DELETE FROM sp_items WHERE id=?`, pathID(r))
	writeJSON(w, map[string]any{"ok": true})
}

// hSalesEntry — статус строки ведомости и заметка.
func hSalesEntry(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		StaffID int64   `json:"staff_id"`
		Month   string  `json:"month"`
		Status  *string `json:"status"`
		Note    *string `json:"note"`
	}
	if readJSON(r, &in) != nil || !spMonthOK(in.Month) || !spStaffExists(in.StaffID) {
		fail(w, 400, "Неверные данные")
		return
	}
	if spClosedMonth(in.Month) {
		fail(w, 400, spClosedMsg)
		return
	}
	db.Exec(`INSERT INTO sp_entries(staff_id,month,updated_at,edited) VALUES(?,?,?,1) ON CONFLICT(staff_id,month) DO NOTHING`, in.StaffID, in.Month, nowS())
	if in.Status != nil {
		if SpStatusNames[*in.Status] == "" {
			fail(w, 400, "Неизвестный статус")
			return
		}
		db.Exec(`UPDATE sp_entries SET status=?, updated_at=?, edited=1 WHERE staff_id=? AND month=?`, *in.Status, nowS(), in.StaffID, in.Month)
	}
	if in.Note != nil {
		db.Exec(`UPDATE sp_entries SET note=?, updated_at=?, edited=1 WHERE staff_id=? AND month=?`, spCleanText(*in.Note, 1000), nowS(), in.StaffID, in.Month)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// hSalesWeekMonth — отнести неделю к другому расчётному месяцу (или вернуть правило «месяц воскресенья»).
func hSalesWeekMonth(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Week  string `json:"week"`
		Month string `json:"month"` // пусто — убрать ручное назначение
		Num   int    `json:"num"`
		Note  string `json:"note"`
	}
	if readJSON(r, &in) != nil || !validDay(in.Week) || weekKeyOfDay(in.Week) != in.Week {
		fail(w, 400, "Неделя — дата понедельника")
		return
	}
	t, _ := parseDay(in.Week)
	natural := t.AddDate(0, 0, 6).Format("2006-01")
	cur := payMonthOf(in.Week, func() map[string]spOv {
		m := map[string]spOv{}
		var mo string
		if db.QueryRow(`SELECT month FROM sp_weeks WHERE week=?`, in.Week).Scan(&mo) == nil {
			m[in.Week] = spOv{Month: mo}
		}
		return m
	}())
	if in.Month != "" {
		// неделя может относиться только к одному из двух месяцев, на которые она приходится
		if in.Month != natural && in.Month != t.Format("2006-01") {
			fail(w, 400, "Неделю можно отнести только к месяцу, на который приходятся её дни")
			return
		}
	}
	for _, m := range []string{cur, in.Month, natural} {
		if m != "" && spClosedMonth(m) {
			fail(w, 400, spClosedMsg+" ("+monthName(m)+")")
			return
		}
	}
	if in.Month == "" && in.Num <= 0 {
		db.Exec(`DELETE FROM sp_weeks WHERE week=?`, in.Week)
	} else {
		m := in.Month
		if m == "" {
			m = natural
		}
		db.Exec(`INSERT INTO sp_weeks(week,month,num,note,set_by,set_at) VALUES(?,?,?,?,?,?) ON CONFLICT(week) DO UPDATE SET month=excluded.month,num=excluded.num,note=excluded.note,set_by=excluded.set_by,set_at=excluded.set_at`,
			in.Week, m, max(0, in.Num), spCleanText(in.Note, 300), u.Name, nowS())
	}
	db.Exec(`UPDATE sp_payouts SET month=? WHERE kind='week' AND week=?`, payMonthOf(in.Week, map[string]spOv{in.Week: {Month: in.Month}}), in.Week)
	writeJSON(w, map[string]any{"ok": true})
}

// hSalesClose — закрыть месяц (цифры замораживаются вместе со снимком сотрудников) или открыть снова.
func hSalesClose(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Month  string `json:"month"`
		Closed bool   `json:"closed"`
	}
	if readJSON(r, &in) != nil || !spMonthOK(in.Month) {
		fail(w, 400, "Неверный месяц")
		return
	}
	if !in.Closed {
		db.Exec(`DELETE FROM sp_closed WHERE month=?`, in.Month)
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if spClosedMonth(in.Month) {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if err := spFreeze(in.Month, u.Name); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// spFreeze считает месяц и сохраняет цифры и снимок сотрудников и отделов.
func spFreeze(month, by string) error {
	sw, err := loadSpWorld()
	if err != nil {
		return err
	}
	delete(sw.closed, month)
	delete(sw.cache, month)
	rows := sw.rows(month)
	b, _ := json.Marshal(rows)
	if _, ok := sw.snaps[month]; !ok {
		depts := []*SpDept{}
		for _, d := range sw.depts {
			depts = append(depts, d)
		}
		sb, _ := json.Marshal(sw.staffFor(month))
		db2, _ := json.Marshal(depts)
		db.Exec(`INSERT OR IGNORE INTO sp_snap(month,staff,depts,source,created_at) VALUES(?,?,?,'close',?)`, month, string(sb), string(db2), nowS())
	}
	_, err = db.Exec(`INSERT INTO sp_closed(month,data,closed_at,closed_by) VALUES(?,?,?,?) ON CONFLICT(month) DO UPDATE SET data=excluded.data, closed_at=excluded.closed_at, closed_by=excluded.closed_by`, month, string(b), nowS(), by)
	return err
}

// hSalesRecheck — сверка закрытого месяца: что изменилось бы, если пересчитать по нынешним данным.
func hSalesRecheck(w http.ResponseWriter, r *http.Request, u *User) {
	sw := spWorldOr500(w)
	if sw == nil {
		return
	}
	month := spMonthQ(r)
	c, ok := sw.closed[month]
	if !ok {
		fail(w, 400, "Месяц не закрыт: цифры и так считаются по нынешним данным")
		return
	}
	delete(sw.closed, month)
	delete(sw.cache, month)
	live := sw.rows(month)
	type diff struct {
		Name     string `json:"name"`
		Was      int64  `json:"was"`
		Now      int64  `json:"now"`
		WasBonus int64  `json:"was_bonus"`
		NowBonus int64  `json:"now_bonus"`
	}
	out := []diff{}
	ids := map[int64]bool{}
	for id := range c.Rows {
		ids[id] = true
	}
	for id := range live {
		ids[id] = true
	}
	for id := range ids {
		a, b := c.Rows[id], live[id]
		d := diff{}
		if a != nil {
			d.Name, d.Was, d.WasBonus = a.Name, a.Gross, a.SalesBonus
		}
		if b != nil {
			d.Name, d.Now, d.NowBonus = b.Name, b.Gross, b.SalesBonus
		}
		if d.Was != d.Now || d.WasBonus != d.NowBonus {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, map[string]any{"month": month, "diff": out})
}

// ---------- продажник: только своё ----------

func spSeller(w http.ResponseWriter, u *User) (*spWorld, *SpStaff) {
	if !salesRole(u.Role) {
		fail(w, 403, "Раздел для менеджеров продаж")
		return nil, nil
	}
	sw := spWorldOr500(w)
	if sw == nil {
		return nil, nil
	}
	st := sw.staffOfUser(u.ID)
	if st == nil {
		fail(w, 404, "Карточка продажника не найдена: попросите директора проверить «Зарплата продаж → Сотрудники»")
		return nil, nil
	}
	return sw, st
}

// myDeal — сделка продажника для его экрана: без данных отдела исполнения.
type myDeal struct {
	ID         int64      `json:"id"`
	HasStudent bool       `json:"has_student"` // по сделке уже заведён студент (в «Моих клиентах» её не выбрать)
	Client     string     `json:"client"`
	Phone      string     `json:"phone"`
	Date       string     `json:"date"`
	ContractNo string     `json:"contract_no"`
	Program    string     `json:"program"`
	Amount     int64      `json:"amount"`
	Paid       int64      `json:"paid"`
	Left       int64      `json:"left"`
	Status     string     `json:"status"`
	Refund     int64      `json:"refund"`
	Week       string     `json:"week"`
	Month      string     `json:"month"`
	Eligible   bool       `json:"eligible"`
	Payments   []Payment  `json:"payments"`
	Plan       []PlanItem `json:"plan"`
	NextDue    string     `json:"next_due"`
	Overdue    int        `json:"overdue"`
}

func hMySales(w http.ResponseWriter, r *http.Request, u *User) {
	sw, st := spSeller(w, u)
	if sw == nil {
		return
	}
	month := r.URL.Query().Get("month") // пусто — все месяцы
	if month != "" && !spMonthOK(month) {
		month = ""
	}
	today := todayS()
	deals := []myDeal{}
	var sum, paid, left int64
	for i := len(sw.deals) - 1; i >= 0; i-- {
		d := sw.deals[i]
		if d.Seller != st.ID {
			continue
		}
		pm := payMonthOfDay(d.Date, sw.ov)
		if month != "" && pm != month {
			continue
		}
		x := myDealOf(d, st, pm, today)
		deals = append(deals, x)
		if !d.Terminated() {
			sum += d.Amount
			paid += d.Paid()
			left += d.Left()
		}
	}
	perms := map[string]bool{"create": setting("sp_sell_create") == "1", "pay": setting("sp_sell_pay") == "1", "salary": setting("sp_sell_salary") == "1"}
	out := map[string]any{"staff": map[string]any{"name": st.Name, "kind": st.Kind, "kind_name": SpKindNames[st.Kind]}, "perms": perms,
		"deals": deals, "totals": map[string]int64{"count": int64(len(deals)), "amount": sum, "paid": paid, "left": left},
		"status_names": PayStatusNames, "programs": ProductTypes, "auto_from": sw.autoFrom}
	if perms["salary"] {
		pm := month
		if pm == "" {
			pm = now().Format("2006-01")
		}
		if row := sw.rows(pm)[st.ID]; row != nil {
			// своя строка ведомости: без чужих сделок и без записей «кто провёл»
			out["pay"] = sellerPay(row, pm)
		}
		out["rule"] = st.Rule
	}
	writeJSON(w, out)
}

// myDealOf — сделка для экрана продажника (и РОП): без данных отдела исполнения.
func myDealOf(d *spDeal, st *SpStaff, pm, today string) myDeal {
	x := myDeal{ID: d.ID, Client: d.Client, Phone: d.Phone, Date: d.Date, ContractNo: d.ContractNo, Program: d.Program, Amount: d.Amount,
		Paid: d.Paid(), Left: d.Left(), Status: d.PayStatus(), Refund: d.RefundTotal(), Week: weekKeyOfDay(d.Date), Month: pm,
		Eligible: spEligible(d.Deal) && (st == nil || !st.skips(d.Deal)), Payments: d.Payments, Plan: d.Plan, HasStudent: d.StudentID != nil}
	for _, p := range d.planStatus(today) {
		if p.Remaining > 0 {
			if x.NextDue == "" {
				x.NextDue = p.Due
			}
			x.Overdue = max(x.Overdue, p.OverdueDays)
		}
	}
	return x
}

// sellerPay — строка ведомости продажника для его экрана: без чужих сделок и без записей «кто провёл».
func sellerPay(row *SpRow, pm string) map[string]any {
	return map[string]any{"month": pm, "salary": row.Salary, "weeks": row.Weeks, "weeks_bonus": row.WeeksBonus, "extra_bonus": row.Extra,
		"sales_bonus": row.SalesBonus, "manual_bonus": row.Manual, "deduction": row.Deduction, "advance": row.Advance, "gross": row.Gross,
		"weekly_paid": row.WeeklyPaid, "month_paid": row.MonthPaid, "salary_paid": row.SalaryPaid, "carried_in": row.CarriedIn,
		"paid_total": row.Settle.PaidTotal, "remaining": row.Settle.NetRemaining, "advance_debt": row.Settle.AdvanceDebt,
		"status": row.Status, "items": spItemsForSeller(row.Items), "frozen": row.Frozen}
}

func spItemsForSeller(l []SpItem) []map[string]any {
	out := []map[string]any{}
	for _, it := range l {
		out = append(out, map[string]any{"kind": it.Kind, "amount": it.Amount, "date": it.Date, "note": it.Note})
	}
	return out
}

func hMyDealCreate(w http.ResponseWriter, r *http.Request, u *User) {
	_, st := spSeller(w, u)
	if st == nil {
		return
	}
	if setting("sp_sell_create") != "1" {
		fail(w, 403, "Сделки заводит директор")
		return
	}
	var in struct {
		Client     string `json:"client"`
		Phone      string `json:"phone"`
		Date       string `json:"date"`
		ContractNo string `json:"contract_no"`
		AutoNo     bool   `json:"contract_auto"`
		Program    string `json:"program"`
		Amount     int64  `json:"amount"`
		Note       string `json:"note"`
		FirstPay   int64  `json:"first_payment"`
		PayMethod  string `json:"payment_method"`
	}
	if readJSON(r, &in) != nil || strings.TrimSpace(in.Client) == "" {
		fail(w, 400, "Укажи ФИО клиента")
		return
	}
	if strings.TrimSpace(in.Date) == "" {
		in.Date = todayS()
	}
	if in.FirstPay < 0 {
		fail(w, 400, "Оплата не может быть меньше нуля")
		return
	}
	if in.FirstPay > 0 && setting("sp_sell_pay") != "1" {
		fail(w, 403, "Оплаты вносит директор")
		return
	}
	if !validDay(in.Date) || in.Date > todayS() {
		fail(w, 400, "Неверная дата договора (не позже сегодняшней)")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO deals(client,created_at,updated_at) VALUES('',?,?)`, nowS(), nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	name := st.Name
	dl := &dealIn{Client: &in.Client, Phone: &in.Phone, Date: &in.Date, ContractNo: &in.ContractNo, AutoNo: in.AutoNo, Program: &in.Program, Amount: &in.Amount, Note: &in.Note, Manager: &name}
	if m := applyDeal(tx, id, dl); m != "" {
		fail(w, 400, m)
		return
	}
	var dept any
	if st.DeptID != nil {
		dept = *st.DeptID
	}
	tx.Exec(`UPDATE deals SET staff_id=?, dept_id=? WHERE id=?`, st.ID, dept, id)
	if in.FirstPay > 0 {
		if _, err := tx.Exec(`INSERT INTO deal_payments(deal_id,date,amount,method,installment) VALUES(?,?,?,?,?)`, id, in.Date, in.FirstPay, trunc(in.PayMethod, 30), b2i(in.PayMethod == "installment")); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	tx.Exec(`UPDATE deals SET client_id=? WHERE id=?`, clientIDByName(tx, clean(&in.Client, 200), id), id)
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"id": id})
}

func hMyDealPay(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "deal", pathID(r))() // оплаты по договору — по очереди (keylock.go)
	sw, st := spSeller(w, u)
	if st == nil {
		return
	}
	if setting("sp_sell_pay") != "1" {
		fail(w, 403, "Оплаты вносит директор")
		return
	}
	d := sw.dealByID[pathID(r)]
	if d == nil || d.Seller != st.ID {
		fail(w, 404, "Сделка не найдена")
		return
	}
	var in struct {
		Kind        string `json:"kind"` // payment или plan
		Date        string `json:"date"`
		Amount      int64  `json:"amount"`
		Method      string `json:"method"`
		Installment bool   `json:"installment"`
		Note        string `json:"note"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.Date = strings.TrimSpace(in.Date)
	if !validDay(in.Date) {
		fail(w, 400, "Укажи дату")
		return
	}
	if in.Amount <= 0 || in.Amount > 1e12 {
		fail(w, 400, "Сумма должна быть больше нуля")
		return
	}
	var err error
	switch in.Kind {
	case "payment", "":
		if in.Date > todayS() {
			fail(w, 400, "Оплата не может быть будущей датой")
			return
		}
		// продажник не вносит больше, чем осталось оплатить по договору (иначе раздувается бонус); переплату вносит директор
		if d.Amount > 0 && d.Paid()+in.Amount > d.Amount {
			fail(w, 400, "Сумма больше, чем осталось оплатить по договору ("+fmtMoney(d.Amount-d.Paid())+"). Проверь сумму; если клиент заплатил больше — оплату внесёт директор")
			return
		}
		_, err = db.Exec(`INSERT INTO deal_payments(deal_id,date,amount,method,installment,note) VALUES(?,?,?,?,?,?)`, d.ID, in.Date, in.Amount, trunc(in.Method, 30), b2i(in.Installment || in.Method == "installment"), trunc(strings.TrimSpace(in.Note), 500))
	case "plan":
		_, err = db.Exec(`INSERT INTO deal_plan(deal_id,due,amount,note) VALUES(?,?,?,?)`, d.ID, in.Date, in.Amount, trunc(strings.TrimSpace(in.Note), 500))
	default:
		fail(w, 400, "Продажник вносит только оплату или пункт графика")
		return
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	db.Exec(`UPDATE deals SET updated_at=?, edited=1 WHERE id=?`, nowS(), d.ID)
	if d.StudentID != nil {
		syncStudentPrice(*d.StudentID)
	}
	writeJSON(w, map[string]any{"ok": true})
}
