package main

import (
	"database/sql"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Зарплата и бонусы продажников — перенос из Бугмашины (payroll.ts, settle.ts).
// Здесь модель и расчёт (чистые функции над загруженными данными), запросы — в salespay_api.go,
// перенос из Бугмашины — в salespay_import.go.
//
// Как считается (как в Бугмашине, с исправленными ошибками — они отмечены «Исправлено»):
//   - неделя Пн–Вс; неделя целиком относится к месяцу своего воскресенья (дня выплаты),
//     если директор не отнёс её к другому месяцу вручную;
//   - сделка попадает в месяц своей недели (по дате договора);
//   - менеджер: за каждую сделку дороже 1 500 000 ₸ — фикс 200 000 ₸; с остальных —
//     10% от полной суммы договора, 15%, если за неделю у него 2 и больше сделок;
//   - сделка даёт бонус, когда клиент заплатил: 4+6 — любая оплата; 6+6 — от 30%;
//     дороже 800 000 ₸ — сразу; остальные — от 50% суммы договора;
//   - ЦЕНТР: 30% от денег, которые реально пришли за неделю (по дате каждой оплаты);
//   - РОП: 10% от полной суммы договоров своего отдела за неделю;
//   - возврат, расторгший договор, снимает бонус за эту сделку в месяце возврата;
//   - аванс (раздел «Аванс» и записи ведомости) и долг по авансу прошлых месяцев — как settle.ts.

// spMinSales: продажник (менеджер), у которого за месяц меньше стольких продаж, не получает оклад —
// так в договоре с продажниками (Iliyar, 2026-12-18). Продажа — сделка, по которой пришла первая оплата:
// она засчитывается в месяц этой оплаты (неделя — к месяцу своего воскресенья, как бонусы).
const spMinSales = 2

const (
	spSmallMax   = 800_000 // сделки до этой суммы дают бонус только после оплаты 50%
	spHalfPct    = 50
	sp66Pct      = 30
	spBankFeePct = 12 // банк удерживает с оплат в рассрочку
)

// Настройки раздела (по умолчанию). Записываются в settings при запуске, как остальные DefaultSettings.
func init() {
	for k, v := range map[string]string{
		"sp_auto_from":      "2026-02", // с какого месяца бонус продажников считается сам (раньше вносили вручную)
		"sp_sell_create":    "1",       // продажник сам заводит свои сделки
		"sp_sell_pay":       "1",       // продажник сам вносит оплаты по своим сделкам
		"sp_sell_salary":    "1",       // продажник видит свою зарплату, недели и бонусы
		"sp_min_sales_from": "2026-12", // с какого месяца действует «меньше 2 продаж за месяц — без оклада» (spMinSales)
	} {
		DefaultSettings[k] = v
	}
}

var SpKindNames = map[string]string{
	"manager": "Менеджер продаж",
	"rop":     "Руководитель отдела продаж (РОП)",
	"center":  "ЦЕНТР (30% от оплат)",
	"teacher": "Учитель языка (бонус вручную)",
	"other":   "Без бонуса с продаж",
}

var SpItemNames = map[string]string{"bonus": "Бонус", "earning": "Начисление", "deduction": "Удержание", "advance": "Аванс"}

var SpStatusNames = map[string]string{"draft": "Черновик", "pending": "Ожидает", "paid": "Проведён"}

// SpRule — правило бонуса сотрудника. Все суммы в тенге.
type SpRule struct {
	Weekly      bool    `json:"weekly"`       // недельный % с личных продаж (ступени low/high)
	LowPct      float64 `json:"low_pct"`      // % при малом числе сделок за неделю
	HighPct     float64 `json:"high_pct"`     // % при min_high и больше сделок за неделю
	MinHigh     int     `json:"min_high"`     // сколько сделок за неделю нужно для high_pct
	BigFrom     int64   `json:"big_from"`     // сделка дороже этой суммы даёт фикс
	BigBonus    int64   `json:"big_bonus"`    // фикс за крупную сделку
	Pct         float64 `json:"pct"`          // ЦЕНТР: % от оплат; РОП: % от договоров отдела
	DeptPct     float64 `json:"dept_pct"`     // % от выручки отдела за месяц (делится поровну между теми, у кого он есть)
	Plan        *SpPlan `json:"plan"`         // ставка по выполнению плана отдела
	SkipSpecial bool    `json:"skip_special"` // не начислять бонус по 4+6/6+6 и по сделкам «без комиссии»
}

// SpPlan — тариф план/факт: ставка зависит от того, на сколько процентов выполнен план отдела.
type SpPlan struct {
	Base  string   `json:"base"` // personal — от личных продаж, department — от продаж отдела
	Tiers []SpTier `json:"tiers"`
}

type SpTier struct {
	UpTo float64 `json:"up_to"` // до скольки % плана (0 — без верхней границы)
	Pct  float64 `json:"pct"`
}

func defaultRule(kind string) SpRule {
	r := SpRule{Weekly: true, LowPct: 10, HighPct: 15, MinHigh: 2, BigFrom: 1_500_000, BigBonus: 200_000}
	switch kind {
	case "center":
		r.Pct = 30
	case "rop":
		r.Pct = 10
	}
	return r
}

type SpStaff struct {
	ID           int64  `json:"id"`
	ExtID        string `json:"ext_id"`
	UserID       *int64 `json:"user_id"`
	UserRole     string `json:"user_role"`
	UserName     string `json:"user_name"`
	Name         string `json:"name"`
	Position     string `json:"position"`
	Kind         string `json:"kind"`
	DeptID       *int64 `json:"dept_id"`
	Salary       int64  `json:"salary"`
	HireDate     string `json:"hire_date"`
	SalaryFrom   string `json:"salary_from"`
	ArchivedFrom string `json:"archived_from"` // с этого месяца (ГГГГ-ММ) скрыт, история остаётся
	Rule         SpRule `json:"rule"`
}

type SpDept struct {
	ID    int64  `json:"id"`
	ExtID string `json:"ext_id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"` // sales, center, language, other
	Plan  int64  `json:"plan"` // план выручки на месяц
	Color string `json:"color"`
	// в архиве: отдел и его люди не видны нигде (зарплата, план, отдел продаж); история остаётся, «Вернуть» — в «Отделах»
	Archived bool `json:"archived"`
}

type SpItem struct {
	ID      int64  `json:"id"`
	StaffID int64  `json:"staff_id"`
	Month   string `json:"month"`
	Kind    string `json:"kind"`
	Amount  int64  `json:"amount"`
	Date    string `json:"date"`
	Note    string `json:"note"`
	By      string `json:"by"`
}

type SpPayout struct {
	ID      int64  `json:"id"`
	StaffID int64  `json:"staff_id"`
	Month   string `json:"month"`
	Kind    string `json:"kind"` // week, bonus, salary, topup
	Week    string `json:"week"`
	Amount  *int64 `json:"amount"` // nil у перенесённых недель: как в Бугмашине, выплачен весь бонус недели
	PaidAt  string `json:"paid_at"`
	PaidBy  string `json:"paid_by"`
	Batch   string `json:"batch"`
}

type spEntry struct {
	Status    string
	Bonus     int64
	Deduction int64
	Note      string
}

type spOv struct {
	Month string `json:"month"`
	Num   int    `json:"num"`
	Note  string `json:"note"`
	SetBy string `json:"set_by"`
	SetAt string `json:"set_at"`
}

// spDeal — сделка с продажником и отделом (0 — не указан).
type spDeal struct {
	*Deal
	Seller int64
	DeptID int64
}

// spWorld — всё, что нужно для расчёта, загруженное одним разом.
type spWorld struct {
	staff    []*SpStaff
	byID     map[int64]*SpStaff
	depts    map[int64]*SpDept
	deals    []*spDeal
	dealByID map[int64]*spDeal
	ov       map[string]spOv
	entries  map[int64]map[string]spEntry
	items    map[int64][]SpItem
	payouts  map[int64][]SpPayout
	advQ     map[int64]map[string]int64 // выплаченный аванс из раздела «Аванс» по месяцам
	snaps    map[string]spSnap
	closed   map[string]spClosed
	autoFrom string
	today    string
	nowT     time.Time
	cache    map[string]map[int64]*SpRow
	personal map[int64]map[string][]*spDeal // продажник → неделя → сделки с бонусом
}

type spSnap struct {
	Staff []*SpStaff `json:"staff"`
	Depts []*SpDept  `json:"depts"`
}

type spClosed struct {
	At, By string
	Rows   map[int64]*SpRow
}

// ---------- недели ----------

type spWeek struct {
	Key   string `json:"week"` // понедельник
	End   string `json:"end"`  // воскресенье
	Label string `json:"label"`
	Num   int    `json:"num"`
	Over  bool   `json:"overridden"`
}

func weekKeyOfDay(day string) string {
	t, ok := parseDay(day)
	if !ok {
		return ""
	}
	return weekOf(t)
}

// payMonthOf — расчётный месяц недели: вручную назначенный или месяц её воскресенья.
func payMonthOf(week string, ov map[string]spOv) string {
	if o, ok := ov[week]; ok && o.Month != "" {
		return o.Month
	}
	t, ok := parseDay(week)
	if !ok {
		return ""
	}
	return t.AddDate(0, 0, 6).Format("2006-01")
}

func payMonthOfDay(day string, ov map[string]spOv) string {
	if w := weekKeyOfDay(day); w != "" {
		return payMonthOf(w, ov)
	}
	return ""
}

func weekLabelOf(t time.Time) string {
	e := t.AddDate(0, 0, 6)
	return t.Format("02.01") + "–" + e.Format("02.01")
}

// weeksOfMonth — все недели, отнесённые к месяцу. Смотрим с прошлого месяца по следующий,
// чтобы поймать и стыки, и недели, назначенные вручную из соседних месяцев.
func weeksOfMonth(month string, ov map[string]spOv) []spWeek {
	m, err := time.ParseInLocation("2006-01", month, time.Local)
	if err != nil {
		return nil
	}
	from, _ := parseDay(weekOf(m.AddDate(0, -1, 0)))
	to := m.AddDate(0, 2, -1)
	var out []spWeek
	for t := from; !t.After(to); t = t.AddDate(0, 0, 7) {
		k := t.Format(dayLayout)
		if payMonthOf(k, ov) != month {
			continue
		}
		_, over := ov[k]
		out = append(out, spWeek{Key: k, End: t.AddDate(0, 0, 6).Format(dayLayout), Label: weekLabelOf(t), Over: over && ov[k].Month != ""})
	}
	for i := range out {
		out[i].Num = i + 1
		if o, ok := ov[out[i].Key]; ok && o.Num > 0 {
			out[i].Num = o.Num
		}
	}
	return out
}

// weekEnded: за неделю можно платить после воскресенья 20:00 (так платили в Бугмашине).
func weekEnded(week string, t time.Time) bool {
	d, ok := parseDay(week)
	if !ok {
		return false
	}
	return !t.Before(d.AddDate(0, 0, 6).Add(20 * time.Hour))
}

func weekOfMonthFor(day string, weeks []spWeek) string {
	for _, w := range weeks {
		if day >= w.Key && day <= w.End {
			return w.Key
		}
	}
	return ""
}

// ---------- правила по сделке ----------

// spEligible — сделка «активна» для бонуса менеджера.
// Исправлено: в Бугмашине здесь бралась оплата за вычетом возвратов, и после возврата сделка
// задним числом пропадала из своей недели, а в месяце возврата бонус снимался ещё раз.
// Здесь возврат снимает бонус один раз — в месяце возврата (см. clawback).
func spEligible(d *Deal) bool {
	if d.Amount <= 0 {
		return false
	}
	paid := d.Gross()
	switch archivedProgram(d.Program) {
	case "4+6":
		return paid > 0
	case "6+6":
		return paid*100 >= d.Amount*sp66Pct
	}
	if d.Amount > spSmallMax {
		return true
	}
	return paid*100 >= d.Amount*spHalfPct
}

func (st *SpStaff) skips(d *Deal) bool {
	return st.Rule.SkipSpecial && (d.Archived() || d.NoCommission)
}

// spClawDay — день, когда возврат расторг договор (самый ранний возврат с датой). Пусто — снимать нечего.
func spClawDay(d *Deal) string {
	if !d.Terminated() {
		return ""
	}
	day := ""
	for _, r := range d.Refunds {
		if r.Amount > 0 && validDay(r.Date) && (day == "" || r.Date < day) {
			day = r.Date
		}
	}
	return day
}

// spNet — выручка сделки без комиссии банка с оплат в рассрочку.
func spNet(d *Deal) int64 {
	var inst int64
	for _, p := range d.Payments {
		if p.Installment || p.Method == "installment" {
			inst += p.Amount
		}
	}
	return d.Amount - int64(math.Round(float64(inst)*spBankFeePct/100))
}

func pctOf(base int64, pct float64) int64 { return int64(math.Round(float64(base) * pct / 100)) }

// ---------- недельный бонус ----------

type SpWeekRow struct {
	spWeek
	Count      int     `json:"count"`
	Gross      int64   `json:"gross"` // сумма договоров (у ЦЕНТРА — сумма договоров с оплатами за неделю)
	Money      int64   `json:"money"` // ЦЕНТР: пришло денег за неделю
	Pct        float64 `json:"pct"`
	Big        int     `json:"big"`
	Claw       int64   `json:"claw"` // снято за возвраты
	Bonus      int64   `json:"bonus"`
	Manual     bool    `json:"manual"` // до начала авторасчёта бонус вносили вручную
	Ended      bool    `json:"ended"`
	Paid       bool    `json:"paid"`
	PaidAmount int64   `json:"paid_amount"`
	PaidAt     string  `json:"paid_at"`
	PaidBy     string  `json:"paid_by"`
	Deals      []int64 `json:"deals"`
}

func (w *spWorld) personalOf(st *SpStaff) map[string][]*spDeal {
	if m, ok := w.personal[st.ID]; ok {
		return m
	}
	m := map[string][]*spDeal{}
	for _, d := range w.deals {
		if d.Seller != st.ID || !spEligible(d.Deal) || st.skips(d.Deal) {
			continue
		}
		if k := weekKeyOfDay(d.Date); k != "" {
			m[k] = append(m[k], d)
		}
	}
	w.personal[st.ID] = m
	return m
}

// dealBonus — сколько бонуса менеджер получил за сделку в её неделе (для снятия при возврате).
func (w *spWorld) dealBonus(st *SpStaff, d *spDeal) int64 {
	if !spEligible(d.Deal) || st.skips(d.Deal) {
		return 0
	}
	r := st.Rule
	if d.Amount > r.BigFrom && r.BigBonus > 0 {
		return r.BigBonus
	}
	if !r.Weekly {
		return 0
	}
	k := weekKeyOfDay(d.Date)
	pct := r.LowPct
	if payMonthOf(k, w.ov) >= w.autoFrom && len(w.personalOf(st)[k]) >= r.MinHigh {
		pct = r.HighPct
	}
	return pctOf(d.Amount, pct)
}

// weekRows — строки недель месяца для сотрудника. Единственный источник недельного бонуса:
// и ведомость, и «Недели», и экран продажника берут цифры отсюда.
func (w *spWorld) weekRows(st *SpStaff, month string) []SpWeekRow {
	weeks := weeksOfMonth(month, w.ov)
	rows := make([]SpWeekRow, len(weeks))
	idx := map[string]int{}
	for i, wk := range weeks {
		rows[i] = SpWeekRow{spWeek: wk, Ended: weekEnded(wk.Key, w.nowT), Deals: []int64{}}
		idx[wk.Key] = i
	}
	if len(rows) == 0 {
		return rows
	}
	auto := month >= w.autoFrom
	r := st.Rule
	claw := func(day string, amount int64) {
		if amount <= 0 {
			return
		}
		k := weekOfMonthFor(day, weeks)
		if k == "" {
			k = weeks[len(weeks)-1].Key
		}
		rows[idx[k]].Claw += amount
	}
	switch st.Kind {
	case "center":
		// ЦЕНТР: % от денег, пришедших за неделю, по дате каждой оплаты и возврата (во всех месяцах).
		seen := map[string]map[int64]bool{}
		bump := func(day string, amount int64, d *spDeal) {
			i, ok := idx[weekKeyOfDay(day)]
			if !ok {
				return
			}
			rows[i].Money += amount
			if seen[rows[i].Key] == nil {
				seen[rows[i].Key] = map[int64]bool{}
			}
			if !seen[rows[i].Key][d.ID] && amount > 0 {
				seen[rows[i].Key][d.ID] = true
				rows[i].Count++
				rows[i].Gross += d.Amount
				rows[i].Deals = append(rows[i].Deals, d.ID)
			}
		}
		for _, d := range w.deals {
			if d.Seller != st.ID || d.Amount <= 0 || st.skips(d.Deal) {
				continue
			}
			if d.LegacyPaid > 0 {
				bump(d.Date, d.LegacyPaid, d)
			}
			for _, p := range d.Payments {
				day := p.Date
				if !validDay(day) {
					day = d.Date
				}
				if p.Amount > 0 {
					bump(day, p.Amount, d)
				}
			}
			for _, x := range d.Refunds {
				if x.Amount > 0 && validDay(x.Date) {
					bump(x.Date, -x.Amount, d)
				}
			}
		}
		for i := range rows {
			rows[i].Pct = r.Pct
			rows[i].Bonus = pctOf(max(0, rows[i].Money), r.Pct)
		}
		return rows
	case "rop":
		// РОП: % от полной суммы договоров отдела за неделю (сделки до найма не считаются).
		if st.DeptID == nil {
			return rows
		}
		hire := ""
		if validDay(st.HireDate) {
			hire = st.HireDate
		}
		counts := func(d *spDeal) bool {
			return d.DeptID == *st.DeptID && !st.skips(d.Deal) && validDay(d.Date) && (hire == "" || d.Date >= hire)
		}
		for _, d := range w.deals {
			if !counts(d) {
				continue
			}
			if i, ok := idx[weekKeyOfDay(d.Date)]; ok {
				rows[i].Count++
				rows[i].Gross += d.Amount
				rows[i].Deals = append(rows[i].Deals, d.ID)
			}
			// Исправлено: в Бугмашине РОП сохранял бонус и с расторгнутых договоров.
			if day := spClawDay(d.Deal); day != "" && payMonthOfDay(day, w.ov) == month && payMonthOfDay(d.Date, w.ov) >= w.autoFrom {
				claw(day, pctOf(d.Amount, r.Pct))
			}
		}
		for i := range rows {
			rows[i].Pct = r.Pct
			rows[i].Manual = !auto
			if auto {
				rows[i].Bonus = pctOf(rows[i].Gross, r.Pct) - rows[i].Claw
			} else {
				rows[i].Claw = 0
			}
		}
		return rows
	case "manager":
	default:
		return rows // учитель и «без бонуса» — только ручные записи ведомости
	}
	pers := w.personalOf(st)
	for i := range rows {
		for _, d := range pers[rows[i].Key] {
			rows[i].Count++
			rows[i].Gross += d.Amount
			rows[i].Deals = append(rows[i].Deals, d.ID)
		}
	}
	if auto {
		// Исправлено: в Бугмашине бонус снимался за каждую запись возврата (две записи — дважды)
		// и даже по сделкам, за которые бонуса не было. Здесь — один раз и ровно то, что было начислено.
		for _, d := range w.deals {
			if d.Seller != st.ID {
				continue
			}
			if day := spClawDay(d.Deal); day != "" && payMonthOfDay(day, w.ov) == month {
				claw(day, w.dealBonus(st, d))
			}
		}
	}
	for i := range rows {
		x := &rows[i]
		x.Manual = !auto
		if !auto {
			x.Claw = 0
			continue
		}
		x.Pct = r.LowPct
		if x.Count >= r.MinHigh {
			x.Pct = r.HighPct
		}
		var regular int64
		for _, d := range pers[x.Key] {
			if d.Amount > r.BigFrom && r.BigBonus > 0 {
				x.Big++
			} else {
				regular += d.Amount
			}
		}
		x.Bonus = int64(x.Big) * r.BigBonus
		if r.Weekly {
			x.Bonus += pctOf(regular, x.Pct)
		} else {
			x.Pct = 0
		}
		x.Bonus -= x.Claw
	}
	return rows
}

// extraBonus — месячные правила менеджера: % от выручки отдела и тариф план/факт.
func (w *spWorld) extraBonus(st *SpStaff, month string, staff []*SpStaff) int64 {
	if st.Kind != "manager" || month < w.autoFrom || st.DeptID == nil {
		return 0
	}
	r := st.Rule
	if r.DeptPct <= 0 && (r.Plan == nil || len(r.Plan.Tiers) == 0) {
		return 0
	}
	var deptGross, deptNet, personalRegular int64
	for _, d := range w.deals {
		if d.DeptID != *st.DeptID || !spEligible(d.Deal) || st.skips(d.Deal) || payMonthOfDay(d.Date, w.ov) != month {
			continue
		}
		deptGross += d.Amount
		deptNet += spNet(d.Deal)
		if d.Seller == st.ID && !(d.Amount > r.BigFrom && r.BigBonus > 0) {
			personalRegular += d.Amount
		}
	}
	var bonus float64
	if r.DeptPct > 0 {
		share := 0
		for _, o := range staff {
			if o.DeptID != nil && *o.DeptID == *st.DeptID && o.Rule.DeptPct > 0 {
				share++
			}
		}
		bonus += float64(deptNet) * r.DeptPct / 100 / float64(max(1, share))
	}
	if p := r.Plan; p != nil && len(p.Tiers) > 0 {
		dp := w.depts[*st.DeptID]
		if dp != nil && dp.Plan > 0 {
			base := deptGross
			if p.Base == "personal" {
				base = personalRegular
			}
			done := float64(base) / float64(dp.Plan) * 100
			tiers := append([]SpTier(nil), p.Tiers...)
			sort.Slice(tiers, func(i, j int) bool { return tierTop(tiers[i]) < tierTop(tiers[j]) })
			t := tiers[len(tiers)-1]
			for _, x := range tiers {
				if done <= tierTop(x) {
					t = x
					break
				}
			}
			bonus += float64(base) * t.Pct / 100
		}
	}
	return int64(math.Round(bonus))
}

func tierTop(t SpTier) float64 {
	if t.UpTo <= 0 {
		return math.Inf(1)
	}
	return t.UpTo
}

// ---------- расчёт месяца (settle.ts) ----------

type SpSettle struct {
	BonusEarned       int64 `json:"bonus_earned"`
	BonusRemaining    int64 `json:"bonus_remaining"`
	SalaryRemaining   int64 `json:"salary_remaining"`
	AdvanceCredit     int64 `json:"advance_credit"`
	AdvanceDebt       int64 `json:"advance_debt"`
	CarriedRepaid     int64 `json:"carried_repaid"`
	CarriedFromSalary int64 `json:"carried_from_salary"`
	CarriedFromBonus  int64 `json:"carried_from_bonus"`
	CarriedDebtOut    int64 `json:"carried_debt_out"`
	PaidTotal         int64 `json:"paid_total"`
	NetRemaining      int64 `json:"net_remaining"`
	Overpaid          int64 `json:"overpaid"`
	EffSalaryPaid     int64 `json:"salary_paid_eff"`
}

// spSettle — перенос settlePayrollAmounts из settle.ts (правила утверждены в Бугмашине):
//  1. Аванс месяца сначала закрывается бонусом, потом окладом.
//  2. Аванс больше начисленного — остаток становится долгом.
//  3. Долг прошлых месяцев гасится невыплаченным окладом, потом непроведённым бонусом.
//  4. Что не покрылось — переходит долгом в следующий месяц.
//
// Исправлено: если неделю выплатили, а потом поставили удержание, выплаченное сверх бонуса
// засчитывается в оклад. В Бугмашине «Оплатить оклад» предлагал полный оклад — получалась переплата.
func spSettle(gross, base, advance, salaryPaid, monthPaid, weeklyPaid, carried int64) SpSettle {
	var s SpSettle
	s.BonusEarned = max(0, gross-base)
	pool := max(0, advance)
	bonusByAdv := min(s.BonusEarned, pool)
	afterBonus := max(0, pool-bonusByAdv)
	salaryByAdv := min(base, afterBonus)
	overflow := max(0, weeklyPaid+monthPaid-(s.BonusEarned-bonusByAdv)) // выплачено бонусом сверх начисленного бонуса
	salaryByBonus := min(base-salaryByAdv, overflow)
	s.EffSalaryPaid = max(0, min(salaryPaid, base-salaryByAdv-salaryByBonus))
	bonusPaid := min(s.BonusEarned, weeklyPaid+monthPaid+bonusByAdv)
	salPaid := min(base, salaryByAdv+salaryByBonus+s.EffSalaryPaid)
	bonusRem := max(0, s.BonusEarned-bonusPaid)
	salRem := max(0, base-salPaid)
	in := max(0, carried)
	s.CarriedFromSalary = min(in, salRem)
	s.CarriedFromBonus = min(in-s.CarriedFromSalary, bonusRem)
	s.CarriedRepaid = s.CarriedFromSalary + s.CarriedFromBonus
	s.CarriedDebtOut = in - s.CarriedRepaid
	s.SalaryRemaining = salRem - s.CarriedFromSalary
	s.BonusRemaining = bonusRem - s.CarriedFromBonus
	s.AdvanceCredit = min(pool, gross)
	s.AdvanceDebt = max(0, pool-gross) + s.CarriedDebtOut
	cash := weeklyPaid + monthPaid + s.EffSalaryPaid
	s.PaidTotal = min(gross, cash+s.AdvanceCredit)
	s.NetRemaining = max(0, gross-s.PaidTotal-s.CarriedRepaid)
	s.Overpaid = max(0, cash-gross)
	return s
}

// spWorkdays — рабочие дни (Пн–Пт) месяца начиная с дня from (пусто — с первого числа).
func spWorkdays(month, from string) int {
	m, err := time.ParseInLocation("2006-01", month, time.Local)
	if err != nil {
		return 0
	}
	n := 0
	for d := m; d.Month() == m.Month(); d = d.AddDate(0, 0, 1) {
		if from != "" && d.Format(dayLayout) < from {
			continue
		}
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			n++
		}
	}
	return n
}

// spSalary — оклад за месяц с учётом даты найма и даты начала оклада (пропорция по рабочим дням).
func spSalary(st *SpStaff, month string) int64 {
	if st.Salary <= 0 {
		return 0
	}
	start := ""
	for _, d := range []string{st.HireDate, st.SalaryFrom} {
		if validDay(d) && d > start {
			start = d
		}
	}
	if start == "" || start[:7] < month {
		return st.Salary
	}
	if start[:7] > month {
		return 0
	}
	total := spWorkdays(month, "")
	if total <= 0 {
		return st.Salary
	}
	return int64(math.Round(float64(st.Salary) * float64(spWorkdays(month, start)) / float64(total)))
}

type SpRow struct {
	StaffID    int64        `json:"staff_id"`
	Name       string       `json:"name"`
	Position   string       `json:"position"`
	Kind       string       `json:"kind"`
	Dept       string       `json:"dept"`
	UserID     *int64       `json:"user_id"`
	Salary     int64        `json:"salary"`      // оклад за месяц (с пропорцией); 0, если продаж меньше spMinSales
	Sales      int          `json:"sales"`       // продаж за месяц (по первой оплате) — для правила spMinSales
	SalaryLost int64        `json:"salary_lost"` // оклад, который не начислен: продаж меньше spMinSales
	MinSales   int          `json:"min_sales"`   // сколько продаж нужно для оклада (0 — правило не действует)
	WeeksBonus int64        `json:"weeks_bonus"`
	Extra      int64        `json:"extra_bonus"`
	SalesBonus int64        `json:"sales_bonus"`
	Manual     int64        `json:"manual_bonus"` // бонусы и начисления ведомости
	Deduction  int64        `json:"deduction"`
	AdvItems   int64        `json:"advance_items"` // авансы, записанные в ведомость
	AdvQoldau  int64        `json:"advance_qoldau"`
	Advance    int64        `json:"advance"`
	Gross      int64        `json:"gross"`
	WeeklyPaid int64        `json:"weekly_paid"`
	BonusPaid  int64        `json:"bonus_paid"` // «Провести бонус»
	TopUps     int64        `json:"topups"`
	MonthPaid  int64        `json:"month_paid"`
	SalaryPaid int64        `json:"salary_paid"`
	CarriedIn  int64        `json:"carried_in"`
	Settle     SpSettle     `json:"settle"`
	Status     string       `json:"status"`
	Note       string       `json:"note"`
	Warnings   []string     `json:"warnings"`
	Weeks      []SpWeekRow  `json:"weeks"`
	Items      []SpItem     `json:"items"`
	Payouts    []SpPayout   `json:"payouts"`
	DealsN     int          `json:"deals_n"`
	Frozen     bool         `json:"frozen"`
	Legacy     *spLegacyFix `json:"legacy,omitempty"`
}

type spLegacyFix struct {
	Bonus     int64 `json:"bonus"`
	Deduction int64 `json:"deduction"`
}

// staffFor — сотрудники месяца: снимок месяца, если он есть, иначе текущий список.
// Архивные скрываются с месяца архивации, но сотрудник с деньгами в этом месяце остаётся.
func (w *spWorld) staffFor(month string) []*SpStaff {
	list := w.staff
	if sn, ok := w.snaps[month]; ok && len(sn.Staff) > 0 {
		list = nil
		have := map[int64]bool{}
		for _, s := range sn.Staff {
			if cur := w.byID[s.ID]; cur != nil {
				c := *s
				c.UserID, c.UserRole, c.UserName, c.ExtID = cur.UserID, cur.UserRole, cur.UserName, cur.ExtID
				list = append(list, &c)
				have[s.ID] = true
			}
		}
		for _, s := range w.staff {
			// кого нет в снимке: есть деньги за месяц или директор выбрал его продажником сделки этого месяца
			// (без этого выбор «чья продажа?» не держался — сотрудник выпадал из месяца)
			if !have[s.ID] && (w.hasMoney(s.ID, month) || w.hasDeals(s.ID, month)) {
				list = append(list, s)
			}
		}
	}
	out := []*SpStaff{}
	for _, s := range list {
		if s.ArchivedFrom != "" && s.ArchivedFrom <= month && !w.hasMoney(s.ID, month) {
			continue
		}
		if w.deptArchived(s.DeptID) { // отдел в архиве — его людей не видно ни в зарплате, ни в плане
			continue
		}
		out = append(out, s)
	}
	return out
}

// paidSales: сколько продаж у продажника в месяце — сделок, по которым первая оплата пришла в этом месяце.
// Расторгнутые возвратом не считаются. Сделка из Бугмашины с оплатой без списка платежей — по дате договора.
func (w *spWorld) paidSales(id int64, month string) int {
	n := 0
	for _, d := range w.deals {
		if d.Seller != id || d.Terminated() {
			continue
		}
		first := ""
		for _, p := range d.Payments {
			if p.Amount > 0 && p.Date != "" && (first == "" || p.Date < first) {
				first = p.Date
			}
		}
		if first == "" && d.LegacyPaid > 0 {
			first = d.Date
		}
		if first != "" && payMonthOfDay(first, w.ov) == month {
			n++
		}
	}
	return n
}

func (w *spWorld) deptArchived(id *int64) bool {
	if id == nil {
		return false
	}
	d := w.depts[*id]
	return d != nil && d.Archived
}

// hasDeals: сотрудник — продажник хотя бы одной сделки этого месяца.
func (w *spWorld) hasDeals(id int64, month string) bool {
	for _, d := range w.deals {
		if d.Seller == id && payMonthOfDay(d.Date, w.ov) == month {
			return true
		}
	}
	return false
}

func (w *spWorld) hasMoney(id int64, month string) bool {
	if e, ok := w.entries[id][month]; ok && (e.Bonus != 0 || e.Deduction != 0 || e.Status == "paid") {
		return true
	}
	for _, it := range w.items[id] {
		if it.Month == month {
			return true
		}
	}
	for _, p := range w.payouts[id] {
		if p.Month == month {
			return true
		}
	}
	return w.advQ[id][month] > 0
}

func (w *spWorld) deptFor(month string, id *int64) string {
	if id == nil {
		return ""
	}
	if sn, ok := w.snaps[month]; ok {
		for _, d := range sn.Depts {
			if d.ID == *id {
				return d.Name
			}
		}
	}
	if d := w.depts[*id]; d != nil {
		return d.Name
	}
	return ""
}

// rows — расчёт месяца по всем сотрудникам. Закрытый месяц отдаётся таким, каким его закрыли.
func (w *spWorld) rows(month string) map[int64]*SpRow {
	if r, ok := w.cache[month]; ok {
		return r
	}
	if c, ok := w.closed[month]; ok && c.Rows != nil {
		for _, r := range c.Rows {
			r.Frozen = true
		}
		w.cache[month] = c.Rows
		return c.Rows
	}
	staff := w.staffFor(month)
	out := map[int64]*SpRow{}
	w.cache[month] = out // защита от зацикливания при расчёте долга прошлых месяцев
	for _, st := range staff {
		out[st.ID] = w.row(st, month, staff)
	}
	return out
}

func (w *spWorld) row(st *SpStaff, month string, staff []*SpStaff) *SpRow {
	r := &SpRow{StaffID: st.ID, Name: st.Name, Position: st.Position, Kind: st.Kind, Dept: w.deptFor(month, st.DeptID), UserID: st.UserID,
		Status: "draft", Warnings: []string{}, Items: []SpItem{}, Payouts: []SpPayout{}}
	r.Salary = spSalary(st, month)
	if from := setting("sp_min_sales_from"); st.Kind == "manager" && from != "" && month >= from {
		r.MinSales = spMinSales
		r.Sales = w.paidSales(st.ID, month)
		if r.Sales < spMinSales && r.Salary > 0 {
			r.SalaryLost, r.Salary = r.Salary, 0
			r.Warnings = append(r.Warnings, "Оклад не начислен: продаж за месяц "+strconv.Itoa(r.Sales)+", нужно не меньше "+strconv.Itoa(spMinSales))
		}
	}
	r.Weeks = w.weekRows(st, month)
	for _, x := range r.Weeks {
		r.WeeksBonus += x.Bonus
		r.DealsN += x.Count
	}
	r.Extra = w.extraBonus(st, month, staff)
	r.SalesBonus = r.WeeksBonus + r.Extra
	if e, ok := w.entries[st.ID][month]; ok {
		r.Status, r.Note = e.Status, e.Note
		r.Manual += e.Bonus
		r.Deduction += e.Deduction
		if e.Bonus != 0 || e.Deduction != 0 {
			r.Legacy = &spLegacyFix{e.Bonus, e.Deduction}
		}
	}
	for _, it := range w.items[st.ID] {
		if it.Month != month {
			continue
		}
		r.Items = append(r.Items, it)
		switch it.Kind {
		case "bonus", "earning":
			r.Manual += it.Amount
		case "deduction":
			r.Deduction += it.Amount
		case "advance":
			r.AdvItems += it.Amount
		}
	}
	r.AdvQoldau = w.advQ[st.ID][month]
	r.Advance = r.AdvItems + r.AdvQoldau
	r.Gross = max(0, r.Salary+r.Manual+r.SalesBonus-r.Deduction)
	weekBonus := map[string]int64{}
	for _, x := range r.Weeks {
		weekBonus[x.Key] = x.Bonus
	}
	for _, p := range w.payouts[st.ID] {
		if p.Month != month && !(p.Kind == "week" && payMonthOf(p.Week, w.ov) == month) {
			continue
		}
		r.Payouts = append(r.Payouts, p)
		amt := int64(0)
		if p.Amount != nil {
			amt = *p.Amount
		} else if p.Kind == "week" {
			amt = max(0, weekBonus[p.Week])
		}
		switch p.Kind {
		case "week":
			r.WeeklyPaid += amt
			for i := range r.Weeks {
				if r.Weeks[i].Key == p.Week {
					r.Weeks[i].Paid, r.Weeks[i].PaidAmount, r.Weeks[i].PaidAt, r.Weeks[i].PaidBy = true, amt, p.PaidAt, p.PaidBy
				}
			}
		case "bonus":
			r.BonusPaid += amt
		case "topup":
			r.TopUps += amt
		case "salary":
			r.SalaryPaid += amt
		}
	}
	r.MonthPaid = r.BonusPaid + r.TopUps
	r.CarriedIn = w.debtBefore(st.ID, month)
	r.Settle = spSettle(r.Gross, r.Salary, r.Advance, r.SalaryPaid, r.MonthPaid, r.WeeklyPaid, r.CarriedIn)
	// предупреждения — как detectPayoutWarnings в Бугмашине
	paid := r.Settle.AdvanceCredit + r.WeeklyPaid + r.MonthPaid + r.Settle.EffSalaryPaid
	if paid > r.Gross+1 {
		r.Warnings = append(r.Warnings, "Выплачено больше, чем начислено")
	}
	if r.Status == "paid" && paid == 0 && r.Gross > 0 {
		r.Warnings = append(r.Warnings, "Статус «Проведён», но фактически ничего не выплачено")
	}
	if r.Status != "paid" && r.Gross-paid > 0 && paid == 0 && r.Gross > 0 && month < w.today[:7] {
		r.Warnings = append(r.Warnings, "Есть начисление, но статус не выставлен")
	}
	if r.SalesBonus > 0 && r.DealsN > 0 && st.Kind == "manager" {
		none := true
		for _, x := range r.Weeks {
			for _, id := range x.Deals {
				if d := w.dealByID[id]; d != nil && d.Gross() > 0 {
					none = false
				}
			}
		}
		if none {
			r.Warnings = append(r.Warnings, "Бонус начислен без оплаты клиента")
		}
	}
	if st.UserID != nil && st.UserRole != "" && !salesRole(st.UserRole) && r.Salary > 0 {
		r.Warnings = append(r.Warnings, "У сотрудника есть оклад и в «Зарплата и премии» отдела исполнения — проверьте, не платится ли оклад дважды")
	}
	return r
}

// debtBefore — долг по авансу, перешедший из прошлых месяцев (advanceDebtBeforePeriod).
// Долг появляется только там, где был аванс, поэтому считаем с первого месяца с авансом.
func (w *spWorld) debtBefore(id int64, month string) int64 {
	first := ""
	for _, it := range w.items[id] {
		if it.Kind == "advance" && it.Month < month && (first == "" || it.Month < first) {
			first = it.Month
		}
	}
	for m, n := range w.advQ[id] {
		if n > 0 && m < month && (first == "" || m < first) {
			first = m
		}
	}
	if first == "" {
		return 0
	}
	prev := prevMonth(month)
	if prev < first {
		return 0
	}
	r := w.rows(prev)[id]
	if r == nil {
		// сотрудника в прошлом месяце не было: долг идёт дальше без изменений
		return w.debtBefore(id, prev)
	}
	return r.Settle.AdvanceDebt
}

// ---------- загрузка ----------

const spStaffCols = `s.id,s.ext_id,s.user_id,COALESCE(u.role,''),COALESCE(u.name,''),s.name,s.position,s.kind,s.dept_id,s.salary,s.hire_date,s.salary_from,s.archived_from,s.rule`

func scanStaff(r scanner) (*SpStaff, error) {
	s := &SpStaff{}
	var uid, did sql.NullInt64
	var rule string
	if err := r.Scan(&s.ID, &s.ExtID, &uid, &s.UserRole, &s.UserName, &s.Name, &s.Position, &s.Kind, &did, &s.Salary, &s.HireDate, &s.SalaryFrom, &s.ArchivedFrom, &rule); err != nil {
		return nil, err
	}
	if uid.Valid {
		s.UserID = &uid.Int64
	}
	if did.Valid {
		s.DeptID = &did.Int64
	}
	s.Rule = parseRule(rule, s.Kind)
	return s, nil
}

func parseRule(js, kind string) SpRule {
	r := defaultRule(kind)
	if js != "" && js != "{}" {
		json.Unmarshal([]byte(js), &r)
	}
	if r.MinHigh <= 0 {
		r.MinHigh = 2
	}
	return r
}

func loadStaff() ([]*SpStaff, error) {
	rows, err := db.Query(`SELECT ` + spStaffCols + ` FROM sp_staff s LEFT JOIN users u ON u.id=s.user_id ORDER BY s.archived_from<>'', s.name COLLATE NOCASE, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SpStaff{}
	for rows.Next() {
		s, err := scanStaff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func loadDepts() map[int64]*SpDept {
	out := map[int64]*SpDept{}
	rows, err := db.Query(`SELECT id,ext_id,name,kind,plan,color,archived FROM sp_depts ORDER BY name`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		d := &SpDept{}
		rows.Scan(&d.ID, &d.ExtID, &d.Name, &d.Kind, &d.Plan, &d.Color, &d.Archived)
		out[d.ID] = d
	}
	return out
}

// ensureSalesStaff: у каждой учётки «Менеджер продаж» есть карточка в зарплате продаж.
func ensureSalesStaff() {
	rows, err := db.Query(`SELECT u.id,u.name,u.salary,u.role FROM users u WHERE u.role IN ('sales','rop') AND u.deleted=0 AND NOT EXISTS(SELECT 1 FROM sp_staff s WHERE s.user_id=u.id)`)
	if err != nil {
		return
	}
	type nu struct {
		id     int64
		name   string
		salary int64
		role   string
	}
	var list []nu
	for rows.Next() {
		var x nu
		rows.Scan(&x.id, &x.name, &x.salary, &x.role)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		// перенесённый из Бугмашины сотрудник с тем же ФИО и без учётки — привязываем к нему
		cands := []int64{}
		if r2, err := db.Query(`SELECT id,name FROM sp_staff WHERE user_id IS NULL`); err == nil {
			for r2.Next() {
				var id int64
				var n string
				r2.Scan(&id, &n)
				if normName(n) == normName(x.name) {
					cands = append(cands, id)
				}
			}
			r2.Close()
		}
		if len(cands) == 1 {
			db.Exec(`UPDATE sp_staff SET user_id=?, updated_at=? WHERE id=? AND user_id IS NULL`, x.id, nowS(), cands[0])
			continue
		}
		kind := "manager"
		if x.role == "rop" {
			kind = "rop"
		}
		db.Exec(`INSERT INTO sp_staff(user_id,name,position,kind,salary,rule,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`,
			x.id, x.name, RoleNames[x.role], kind, x.salary, "{}", nowS(), nowS())
	}
	// карточка из учётки, которую ещё не меняли в «Зарплате продаж», берёт оклад из «Сотрудников»
	db.Exec(`UPDATE sp_staff SET salary=(SELECT u.salary FROM users u WHERE u.id=sp_staff.user_id)
		WHERE edited=0 AND ext_id='' AND user_id IN (SELECT id FROM users WHERE role IN ('sales','rop') AND deleted=0)
		AND salary<>(SELECT u.salary FROM users u WHERE u.id=sp_staff.user_id)`)
}

// loadSpWorld читает всё для расчёта. Сделки — вместе с продажником: явно указанный в сделке,
// иначе сотрудник продаж с тем же ФИО, что в поле «Менеджер» (только однозначное совпадение).
func loadSpWorld() (*spWorld, error) {
	ensureSalesStaff()
	w := &spWorld{byID: map[int64]*SpStaff{}, dealByID: map[int64]*spDeal{}, ov: map[string]spOv{}, entries: map[int64]map[string]spEntry{},
		items: map[int64][]SpItem{}, payouts: map[int64][]SpPayout{}, advQ: map[int64]map[string]int64{}, snaps: map[string]spSnap{},
		closed: map[string]spClosed{}, cache: map[string]map[int64]*SpRow{}, personal: map[int64]map[string][]*spDeal{},
		autoFrom: setting("sp_auto_from"), today: todayS(), nowT: now()}
	if !validDay(w.autoFrom + "-01") {
		w.autoFrom = DefaultSettings["sp_auto_from"]
	}
	var err error
	if w.staff, err = loadStaff(); err != nil {
		return nil, err
	}
	byName := map[string][]int64{}
	for _, s := range w.staff {
		w.byID[s.ID] = s
		byName[normName(s.Name)] = append(byName[normName(s.Name)], s.ID)
	}
	w.depts = loadDepts()
	deals, err := loadDeals(`ORDER BY date, id`)
	if err != nil {
		return nil, err
	}
	links := map[int64][2]sql.NullInt64{}
	if rows, err := db.Query(`SELECT id,staff_id,dept_id FROM deals`); err == nil {
		for rows.Next() {
			var id int64
			var a, b sql.NullInt64
			rows.Scan(&id, &a, &b)
			links[id] = [2]sql.NullInt64{a, b}
		}
		rows.Close()
	}
	for _, d := range deals {
		x := &spDeal{Deal: d}
		l := links[d.ID]
		if l[0].Valid && w.byID[l[0].Int64] != nil {
			x.Seller = l[0].Int64
		} else if ids := byName[normName(d.Manager)]; d.Manager != "" && len(ids) == 1 {
			x.Seller = ids[0]
		}
		if l[1].Valid {
			x.DeptID = l[1].Int64
		} else if s := w.byID[x.Seller]; s != nil && s.DeptID != nil {
			x.DeptID = *s.DeptID
		}
		w.deals = append(w.deals, x)
		w.dealByID[d.ID] = x
	}
	if rows, err := db.Query(`SELECT week,month,num,note,set_by,set_at FROM sp_weeks`); err == nil {
		for rows.Next() {
			var k string
			var o spOv
			rows.Scan(&k, &o.Month, &o.Num, &o.Note, &o.SetBy, &o.SetAt)
			w.ov[k] = o
		}
		rows.Close()
	}
	if rows, err := db.Query(`SELECT staff_id,month,status,bonus,deduction,note FROM sp_entries`); err == nil {
		for rows.Next() {
			var id int64
			var m string
			var e spEntry
			rows.Scan(&id, &m, &e.Status, &e.Bonus, &e.Deduction, &e.Note)
			if w.entries[id] == nil {
				w.entries[id] = map[string]spEntry{}
			}
			w.entries[id][m] = e
		}
		rows.Close()
	}
	if rows, err := db.Query(`SELECT i.id,i.staff_id,i.month,i.kind,i.amount,i.date,i.note,COALESCE(u.name,'') FROM sp_items i LEFT JOIN users u ON u.id=i.by_user ORDER BY i.date,i.id`); err == nil {
		for rows.Next() {
			var it SpItem
			rows.Scan(&it.ID, &it.StaffID, &it.Month, &it.Kind, &it.Amount, &it.Date, &it.Note, &it.By)
			w.items[it.StaffID] = append(w.items[it.StaffID], it)
		}
		rows.Close()
	}
	if rows, err := db.Query(`SELECT id,staff_id,month,kind,week,amount,paid_at,paid_by,batch FROM sp_payouts ORDER BY paid_at,id`); err == nil {
		for rows.Next() {
			var p SpPayout
			var a sql.NullInt64
			rows.Scan(&p.ID, &p.StaffID, &p.Month, &p.Kind, &p.Week, &a, &p.PaidAt, &p.PaidBy, &p.Batch)
			if a.Valid {
				p.Amount = &a.Int64
			}
			w.payouts[p.StaffID] = append(w.payouts[p.StaffID], p)
		}
		rows.Close()
	}
	// аванс из раздела «Аванс»: у продажника — по его учётке, у перенесённого без учётки — по id в Бугмашине.
	// Аванс сотрудника отдела исполнения уже вычитается в «Зарплата и премии», второй раз его не вычитаем.
	for _, s := range w.staff {
		var rows *sql.Rows
		switch {
		case s.UserID != nil && salesRole(s.UserRole):
			rows, err = db.Query(`SELECT month,SUM(amount) FROM advances WHERE user_id=? AND status='paid' GROUP BY month`, *s.UserID)
		case s.UserID == nil && s.ExtID != "":
			rows, err = db.Query(`SELECT month,SUM(amount) FROM advances WHERE user_id IS NULL AND emp_ext=? AND status='paid' GROUP BY month`, s.ExtID)
		default:
			continue
		}
		if err != nil {
			continue
		}
		for rows.Next() {
			var m string
			var n int64
			rows.Scan(&m, &n)
			if w.advQ[s.ID] == nil {
				w.advQ[s.ID] = map[string]int64{}
			}
			w.advQ[s.ID][m] += n
		}
		rows.Close()
	}
	if rows, err := db.Query(`SELECT month,staff,depts FROM sp_snap`); err == nil {
		for rows.Next() {
			var m, a, b string
			rows.Scan(&m, &a, &b)
			var sn spSnap
			json.Unmarshal([]byte(a), &sn.Staff)
			json.Unmarshal([]byte(b), &sn.Depts)
			w.snaps[m] = sn
		}
		rows.Close()
	}
	if rows, err := db.Query(`SELECT month,data,closed_at,closed_by FROM sp_closed`); err == nil {
		for rows.Next() {
			var m, data string
			var c spClosed
			rows.Scan(&m, &data, &c.At, &c.By)
			if data != "" {
				json.Unmarshal([]byte(data), &c.Rows)
			}
			w.closed[m] = c
		}
		rows.Close()
	}
	return w, nil
}

// staffOfUser — карточка продажника для учётки (nil, если её нет).
func (w *spWorld) staffOfUser(uid int64) *SpStaff {
	for _, s := range w.staff {
		if s.UserID != nil && *s.UserID == uid {
			return s
		}
	}
	return nil
}

// spMonthGross — начислено продажнику за месяц (для лимита аванса).
func spMonthGross(uid int64, month string) (int64, bool) {
	w, err := loadSpWorld()
	if err != nil {
		return 0, false
	}
	st := w.staffOfUser(uid)
	if st == nil {
		return 0, false
	}
	r := w.rows(month)[st.ID]
	if r == nil {
		return 0, true
	}
	return r.Gross, true
}

func spMonthOK(m string) bool { return len(m) == 7 && validDay(m+"-01") }

func spCleanText(s string, n int) string { return trunc(strings.TrimSpace(s), n) }
