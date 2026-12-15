package main

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Бухгалтерия (раздел «Бухгалтерия», бывшие «Расходы»; видит только директор): отчёт за месяц,
// за год по месяцам, по отделам, деньги на счетах (касса, Kaspi, банк) и выгрузка в Excel.
//
// Программа сама добавляет в расходы то, что уже записано в других разделах:
//   - «Зарплаты и премии» — выплаты зарплаты («Зарплата») и оклады продажников («Зарплата продаж»);
//   - «Авансы» — выданные авансы;
//   - «Бонусы продажников» — выплаченные бонусы продажников;
//   - «Возвраты клиентам» — возвраты в сделках.
//
// Чтобы не посчитать дважды: если за месяц в расходах уже есть записи той же группы
// (например, зарплата перенесена из Бугмашины или записана вручную), авто-строку этой группы
// за этот месяц не добавляем — в отчёте написано почему.
//
// Налог: процент (по умолчанию 4 %) от прихода минус возвраты. Уплаченный налог записывают расходом
// с категорией «Налог 4%» (или «упрощёнка», «910»): он не идёт в расходы второй раз, а закрывает начисленный.

var finAccounts = [][2]string{{"cash", "Касса"}, {"kaspi", "Kaspi"}, {"bank", "Банк"}}

func finAccOk(a string) bool { return a == "" || a == "cash" || a == "kaspi" || a == "bank" }

func finAccName(a string) string {
	for _, x := range finAccounts {
		if x[0] == a {
			return x[1]
		}
	}
	return "Не указано"
}

// payAccount: на какой счёт пришла оплата клиента — по способу оплаты в сделке.
func payAccount(method string) string {
	switch method {
	case "cash":
		return "cash"
	case "kaspi":
		return "kaspi"
	case "bank", "card":
		return "bank"
	}
	return ""
}

var reTaxPaid = regexp.MustCompile(`(?i)упрощ|910|налог\s*\d+(?:[.,]\d+)?\s*%|\d+(?:[.,]\d+)?\s*%\s*от\s*(?:прихода|дохода)`)

// isTaxPaid: этот расход — уплата налога с прихода (его не считаем расходом второй раз).
func isTaxPaid(e *Expense) bool {
	return e.Group == "Налоги" && reTaxPaid.MatchString(e.Category+" "+e.Item+" "+e.Note)
}

// деньги, которые программа добавляет сама: группа расходов → строка отчёта
const (
	finSalary  = "Зарплаты и премии"
	finAdvance = "Авансы"
	finBonus   = "Бонусы продажников"
	finRefund  = "Возвраты клиентам"
	finIncome  = "Оплаты клиентов"
	finSales   = "Отдел продаж"
	finCommon  = "Общие расходы"
)

func deptOfRole(role string) string {
	switch role {
	case "sales", "rop":
		return finSales
	case "marketing":
		return "Маркетинг"
	case "teacher":
		return "Обучение"
	case "director", "admin":
		return "Руководство"
	}
	return "Отдел исполнения"
}

// finFlow — одно движение денег.
type finFlow struct {
	Date    string `json:"date"`  // ГГГГ-ММ-ДД, когда деньги ушли или пришли
	Month   string `json:"month"` // к какому месяцу относится в отчёте
	Amount  int64  `json:"amount"`
	In      bool   `json:"in"`
	Kind    string `json:"kind"` // pay, expense, tax, salary, advance, bonus, refund
	Group   string `json:"group"`
	Name    string `json:"name"` // строка отчёта
	Account string `json:"account"`
	Dept    string `json:"dept"`
	Label   string `json:"label"` // кто или что — для выгрузки
	Auto    bool   `json:"auto"`
	skip    bool   // авто-строка не считается: за месяц эта группа уже записана в расходах
}

type finMove struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"` // open — остаток на начало; move — перевод между счетами
	Date   string `json:"date"`
	From   string `json:"from"`
	To     string `json:"to"`
	Amount int64  `json:"amount"`
	Note   string `json:"note"`
	By     string `json:"by"`
}

type finData struct {
	flows  []*finFlow
	moves  []finMove
	taxPct float64
	manual map[string]bool // «месяц|группа», за которые расходы записаны вручную или перенесены
}

func finTaxPct() float64 {
	p, err := strconv.ParseFloat(strings.ReplaceAll(setting("fin_tax_pct"), ",", "."), 64)
	if err != nil || p < 0 || p > 100 {
		return 4
	}
	return p
}

func loadFinance() (*finData, error) {
	fd := &finData{taxPct: finTaxPct(), manual: map[string]bool{}}
	add := func(f *finFlow) {
		if f.Amount <= 0 {
			return
		}
		if !validDay(f.Date) {
			f.Date = ""
		}
		if f.Month == "" && f.Date != "" {
			f.Month = f.Date[:7]
		}
		fd.flows = append(fd.flows, f)
	}
	day := func(s string) string {
		if len(s) >= 10 {
			return s[:10]
		}
		return s
	}
	accSalary, accBonus, accRefund := setting("fin_acc_salary"), setting("fin_acc_bonus"), setting("fin_acc_refund")

	// оплаты и возвраты клиентов
	deals, err := loadDeals(``)
	if err != nil {
		return nil, err
	}
	for _, d := range deals {
		who := dealLabel(d)
		for _, p := range d.Payments {
			add(&finFlow{Date: p.Date, Amount: p.Amount, In: true, Kind: "pay", Name: finIncome, Account: payAccount(p.Method), Dept: finSales, Label: who})
		}
		if d.LegacyPaid > 0 { // старая запись Бугмашины без списка платежей
			add(&finFlow{Date: d.Date, Month: d.Period, Amount: d.LegacyPaid, In: true, Kind: "pay", Name: finIncome, Dept: finSales, Label: who})
		}
		for _, r := range d.Refunds {
			add(&finFlow{Date: r.Date, Amount: r.Amount, Kind: "refund", Group: "Возвраты клиентам", Name: finRefund, Account: accRefund, Dept: finSales, Label: who, Auto: true})
		}
	}

	// расходы, записанные вручную или перенесённые из Бугмашины
	exps, err := loadExpenses(``)
	if err != nil {
		return nil, err
	}
	for _, e := range exps {
		f := &finFlow{Date: e.Date, Month: e.Period, Amount: e.Amount, Kind: "expense", Group: e.Group, Name: e.Group, Account: e.Account, Dept: e.Department, Label: strings.TrimSpace(e.Category + " " + e.Item)}
		if f.Dept == "" {
			f.Dept = finCommon
		}
		if isTaxPaid(e) {
			f.Kind, f.Name = "tax", "Налог уплачен"
		} else if e.Period != "" {
			fd.manual[e.Period+"|"+e.Group] = true
		}
		add(f)
	}

	// зарплата отдела исполнения
	if rows, err := db.Query(`SELECT p.month, p.amount, p.paid_on, COALESCE(u.role,''), COALESCE(u.name,'') FROM salary_payments p LEFT JOIN users u ON u.id=p.user_id`); err == nil {
		for rows.Next() {
			var month, paid, role, name string
			var amt int64
			if rows.Scan(&month, &amt, &paid, &role, &name) == nil {
				add(&finFlow{Date: day(paid), Month: month, Amount: amt, Kind: "salary", Group: "Зарплата", Name: finSalary, Account: accSalary, Dept: deptOfRole(role), Label: name, Auto: true})
			}
		}
		rows.Close()
	}
	// выданные авансы
	if rows, err := db.Query(`SELECT a.month, a.amount, a.paid_at, a.method, COALESCE(u.role,''), COALESCE(NULLIF(u.name,''), a.emp_name) FROM advances a LEFT JOIN users u ON u.id=a.user_id WHERE a.status='paid'`); err == nil {
		for rows.Next() {
			var month, paid, method, role, name string
			var amt int64
			if rows.Scan(&month, &amt, &paid, &method, &role, &name) == nil {
				acc := "cash"
				if method == "kaspi" {
					acc = "kaspi"
				}
				add(&finFlow{Date: day(paid), Month: month, Amount: amt, Kind: "advance", Group: "Зарплата", Name: finAdvance, Account: acc, Dept: deptOfRole(role), Label: name, Auto: true})
			}
		}
		rows.Close()
	}
	// продажники: оклады, бонусы и авансы из ведомости «Зарплаты продаж»
	if w, err := loadSpWorld(); err == nil {
		months := map[string]bool{}
		for _, list := range w.payouts {
			for _, p := range list {
				months[p.Month] = true
				if p.Kind == "week" {
					months[payMonthOf(p.Week, w.ov)] = true
				}
			}
		}
		seen := map[int64]bool{}
		for _, m := range sortedKeys(months) {
			if !validDay(m + "-01") {
				continue
			}
			for _, r := range w.rows(m) {
				week := map[string]int64{}
				for _, x := range r.Weeks {
					week[x.Key] = x.PaidAmount
				}
				for _, p := range r.Payouts {
					if seen[p.ID] {
						continue
					}
					seen[p.ID] = true
					amt := int64(0)
					if p.Amount != nil {
						amt = *p.Amount
					} else if p.Kind == "week" {
						amt = week[p.Week]
					}
					f := &finFlow{Date: day(p.PaidAt), Month: m, Amount: amt, Kind: "bonus", Group: "Бонусы/комиссии", Name: finBonus, Account: accBonus, Dept: finSales, Label: r.Name, Auto: true}
					if p.Kind == "salary" {
						f.Kind, f.Group, f.Name, f.Account = "salary", "Зарплата", finSalary, accSalary
					}
					add(f)
				}
				for _, it := range r.Items {
					if it.Kind == "advance" {
						add(&finFlow{Date: it.Date, Month: m, Amount: it.Amount, Kind: "advance", Group: "Зарплата", Name: finAdvance, Account: accSalary, Dept: finSales, Label: r.Name, Auto: true})
					}
				}
			}
		}
	}
	// авто-строка не считается, если за этот месяц такие расходы уже записаны
	for _, f := range fd.flows {
		if f.Auto && fd.manual[f.Month+"|"+f.Group] {
			f.skip = true
		}
	}

	rows, err := db.Query(`SELECT m.id,m.kind,m.date,m.from_acc,m.to_acc,m.amount,m.note,COALESCE(u.name,'') FROM fin_moves m LEFT JOIN users u ON u.id=m.created_by ORDER BY m.date, m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m finMove
		if err := rows.Scan(&m.ID, &m.Kind, &m.Date, &m.From, &m.To, &m.Amount, &m.Note, &m.By); err != nil {
			return nil, err
		}
		fd.moves = append(fd.moves, m)
	}
	return fd, rows.Err()
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---------- отчёт за месяц ----------

type finLine struct {
	Group  string `json:"group"`
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
	Auto   bool   `json:"auto"`
	Count  int    `json:"count"`
}

type finDept struct {
	Name    string `json:"name"`
	Income  int64  `json:"income"`
	Expense int64  `json:"expense"`
	Result  int64  `json:"result"`
}

type finMonthOut struct {
	Month        string           `json:"month"`
	Income       int64            `json:"income"`
	IncomeByAcc  map[string]int64 `json:"income_by_acc"`
	Lines        []finLine        `json:"lines"`
	Expenses     int64            `json:"expenses"`
	Refunds      int64            `json:"refunds"`
	Skipped      []string         `json:"skipped"` // авто-строки, которые не добавили: уже записаны вручную
	TaxPct       float64          `json:"tax_pct"`
	TaxBase      int64            `json:"tax_base"`
	TaxAccrued   int64            `json:"tax_accrued"`
	TaxPaid      int64            `json:"tax_paid"`
	ProfitBefore int64            `json:"profit_before"`
	Profit       int64            `json:"profit"`
	Depts        []finDept        `json:"depts"`
}

func (fd *finData) month(m string) *finMonthOut {
	o := &finMonthOut{Month: m, IncomeByAcc: map[string]int64{}, Skipped: []string{}, TaxPct: fd.taxPct, Lines: []finLine{}, Depts: []finDept{}}
	lines := map[string]*finLine{}
	depts := map[string]*finDept{}
	dept := func(n string) *finDept {
		if depts[n] == nil {
			depts[n] = &finDept{Name: n}
		}
		return depts[n]
	}
	skipped := map[string]bool{}
	for _, f := range fd.flows {
		if f.Month != m {
			continue
		}
		switch {
		case f.skip:
			skipped[f.Name] = true
		case f.In:
			o.Income += f.Amount
			o.IncomeByAcc[f.Account] += f.Amount
			dept(f.Dept).Income += f.Amount
		case f.Kind == "tax":
			o.TaxPaid += f.Amount
		default:
			key := f.Name
			if !f.Auto {
				key = "manual|" + f.Group
			}
			l := lines[key]
			if l == nil {
				l = &finLine{Group: f.Group, Name: f.Name, Auto: f.Auto}
				lines[key] = l
			}
			l.Amount += f.Amount
			l.Count++
			o.Expenses += f.Amount
			if f.Group == "Возвраты клиентам" {
				o.Refunds += f.Amount
			}
			dept(f.Dept).Expense += f.Amount
		}
	}
	for _, l := range lines {
		o.Lines = append(o.Lines, *l)
	}
	sort.Slice(o.Lines, func(i, j int) bool { return o.Lines[i].Amount > o.Lines[j].Amount })
	for _, d := range depts {
		d.Result = d.Income - d.Expense
		o.Depts = append(o.Depts, *d)
	}
	sort.Slice(o.Depts, func(i, j int) bool {
		if (o.Depts[i].Income > 0) != (o.Depts[j].Income > 0) {
			return o.Depts[i].Income > 0
		}
		return o.Depts[i].Expense > o.Depts[j].Expense
	})
	o.Skipped = sortedKeys(skipped)
	o.TaxBase = max(0, o.Income-o.Refunds)
	o.TaxAccrued = int64(math.Round(float64(o.TaxBase) * fd.taxPct / 100))
	o.ProfitBefore = o.Income - o.Expenses
	o.Profit = o.ProfitBefore - o.TaxAccrued
	return o
}

func monthOf(q url.Values) string {
	m := q.Get("month")
	if !validDay(m + "-01") {
		m = now().Format("2006-01")
	}
	return m
}

func hFinMonth(w http.ResponseWriter, r *http.Request, u *User) {
	fd, err := loadFinance()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	m := monthOf(r.URL.Query())
	o := fd.month(m)
	// налог с начала года: начислено, уплачено, осталось
	var acc, paid int64
	for i := 1; i <= 12; i++ {
		mm := fmt.Sprintf("%s-%02d", m[:4], i)
		if mm > m {
			break
		}
		x := fd.month(mm)
		acc += x.TaxAccrued
		paid += x.TaxPaid
	}
	writeJSON(w, map[string]any{"report": o, "prev": fd.month(prevMonth(m)), "tax_year": map[string]int64{"accrued": acc, "paid": paid, "left": acc - paid}})
}

// ---------- за год ----------

func (fd *finData) year(y string) []*finMonthOut {
	out := []*finMonthOut{}
	for i := 1; i <= 12; i++ {
		out = append(out, fd.month(fmt.Sprintf("%s-%02d", y, i)))
	}
	return out
}

func yearOf(q url.Values) string {
	y := q.Get("year")
	if n, err := strconv.Atoi(y); err != nil || n < 2000 || n > 2100 {
		y = now().Format("2006")
	}
	return y
}

func hFinYear(w http.ResponseWriter, r *http.Request, u *User) {
	fd, err := loadFinance()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"year": yearOf(r.URL.Query()), "months": fd.year(yearOf(r.URL.Query()))})
}

// ---------- счета ----------

type finAcc struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Balance  int64  `json:"balance"`
	In       int64  `json:"in"`
	Out      int64  `json:"out"`
	OpenDate string `json:"open_date"` // остаток записан на эту дату; движения раньше неё не считаются
	Open     int64  `json:"open"`
}

func (fd *finData) accounts() []*finAcc {
	accs := map[string]*finAcc{}
	list := []*finAcc{}
	for _, a := range append(finAccounts, [2]string{"", "Не указано"}) {
		x := &finAcc{Key: a[0], Name: a[1]}
		accs[a[0]] = x
		list = append(list, x)
	}
	for _, m := range fd.moves { // последний остаток на начало по счёту
		if m.Kind == "open" && accs[m.To] != nil && m.To != "" {
			accs[m.To].OpenDate, accs[m.To].Open = m.Date, m.Amount
		}
	}
	count := func(acc, date string, amt int64) {
		a := accs[acc]
		if a == nil || date == "" || a.OpenDate != "" && date < a.OpenDate {
			return
		}
		if amt > 0 {
			a.In += amt
		} else {
			a.Out -= amt
		}
	}
	for _, f := range fd.flows {
		if f.skip {
			continue
		}
		if f.In {
			count(f.Account, f.Date, f.Amount)
		} else {
			count(f.Account, f.Date, -f.Amount)
		}
	}
	for _, m := range fd.moves {
		if m.Kind == "move" {
			count(m.From, m.Date, -m.Amount)
			count(m.To, m.Date, m.Amount)
		}
	}
	for _, a := range list {
		a.Balance = a.Open + a.In - a.Out
	}
	return list
}

func hFinAccounts(w http.ResponseWriter, r *http.Request, u *User) {
	fd, err := loadFinance()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	moves := []finMove{}
	for i := len(fd.moves) - 1; i >= 0 && len(moves) < 100; i-- {
		moves = append(moves, fd.moves[i])
	}
	writeJSON(w, map[string]any{"accounts": fd.accounts(), "moves": moves, "settings": map[string]string{
		"fin_tax_pct": setting("fin_tax_pct"), "fin_acc_salary": setting("fin_acc_salary"), "fin_acc_bonus": setting("fin_acc_bonus"), "fin_acc_refund": setting("fin_acc_refund")}})
}

func hFinMove(w http.ResponseWriter, r *http.Request, u *User) {
	var in finMove
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.Date, in.Note = strings.TrimSpace(in.Date), clean(&in.Note, 300)
	if !validDay(in.Date) {
		fail(w, 400, "Укажите дату")
		return
	}
	switch in.Kind {
	case "open":
		if in.To == "" || !finAccOk(in.To) {
			fail(w, 400, "Выберите счёт")
			return
		}
		if in.Amount < -1e12 || in.Amount > 1e12 {
			fail(w, 400, "Слишком большая сумма")
			return
		}
		in.From = ""
	case "move":
		if in.From == "" || in.To == "" || !finAccOk(in.From) || !finAccOk(in.To) || in.From == in.To {
			fail(w, 400, "Выберите, с какого счёта и на какой переводите")
			return
		}
		if in.Amount <= 0 || in.Amount > 1e12 {
			fail(w, 400, "Сумма должна быть больше нуля")
			return
		}
	default:
		fail(w, 400, "Неверные данные")
		return
	}
	res, err := db.Exec(`INSERT INTO fin_moves(kind,date,from_acc,to_acc,amount,note,created_by,created_at) VALUES(?,?,?,?,?,?,?,?)`, in.Kind, in.Date, in.From, in.To, in.Amount, in.Note, u.ID, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"id": id})
}

func hFinMoveDelete(w http.ResponseWriter, r *http.Request, u *User) {
	res, err := db.Exec(`DELETE FROM fin_moves WHERE id=?`, pathID(r))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Не найдено")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- Excel ----------

func hFinExcel(w http.ResponseWriter, r *http.Request, u *User) {
	fd, err := loadFinance()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	q := r.URL.Query()
	m := monthOf(q)
	y := m[:4]
	if q.Get("year") != "" {
		y = yearOf(q)
	}
	f := excelize.NewFile()
	defer f.Close()
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"DDEBFF"}, Pattern: 1}})
	num, _ := f.NewStyle(&excelize.Style{NumFmt: 3}) // 1 234 567
	numB, _ := f.NewStyle(&excelize.Style{NumFmt: 3, Font: &excelize.Font{Bold: true}})
	put := func(sh string, row int, vals ...any) {
		for i, v := range vals {
			c, _ := excelize.CoordinatesToCellName(i+1, row)
			f.SetCellValue(sh, c, v)
			if _, ok := v.(int64); ok {
				f.SetCellStyle(sh, c, c, num)
			}
		}
	}
	head := func(sh string, row int, vals ...any) {
		put(sh, row, vals...)
		a, _ := excelize.CoordinatesToCellName(1, row)
		b, _ := excelize.CoordinatesToCellName(len(vals), row)
		f.SetCellStyle(sh, a, b, bold)
	}
	boldRow := func(sh string, row, cols int) {
		a, _ := excelize.CoordinatesToCellName(2, row)
		b, _ := excelize.CoordinatesToCellName(cols, row)
		f.SetCellStyle(sh, a, b, numB)
	}

	// 1. отчёт за месяц
	o := fd.month(m)
	sh := "Месяц " + m
	f.SetSheetName("Sheet1", sh)
	f.SetColWidth(sh, "A", "A", 42)
	f.SetColWidth(sh, "B", "B", 18)
	row := 1
	head(sh, row, "Отчёт за "+m, "Сумма, ₸")
	row++
	put(sh, row, "Приход от клиентов", o.Income)
	boldRow(sh, row, 2)
	for _, a := range append(finAccounts, [2]string{"", "Не указано"}) {
		if v := o.IncomeByAcc[a[0]]; v != 0 {
			row++
			put(sh, row, "   "+a[1], v)
		}
	}
	row += 2
	put(sh, row, "Расходы")
	for _, l := range o.Lines {
		row++
		n := l.Name
		if l.Auto {
			n += " (программа добавила сама)"
		}
		put(sh, row, "   "+n, l.Amount)
	}
	row++
	put(sh, row, "Расходы всего", o.Expenses)
	boldRow(sh, row, 2)
	row += 2
	put(sh, row, "Прибыль до налога", o.ProfitBefore)
	row++
	put(sh, row, fmt.Sprintf("Налог %s%% от прихода минус возвраты", strconv.FormatFloat(o.TaxPct, 'f', -1, 64)), o.TaxAccrued)
	row++
	put(sh, row, "Прибыль после налога", o.Profit)
	boldRow(sh, row, 2)
	row++
	put(sh, row, "Налог уплачен в этом месяце", o.TaxPaid)
	for _, s := range o.Skipped {
		row += 2
		put(sh, row, "«"+s+"» за этот месяц уже записаны в расходах — программа их не добавляла, чтобы не посчитать дважды.")
	}

	// 2. по отделам
	sh = "По отделам"
	f.NewSheet(sh)
	f.SetColWidth(sh, "A", "A", 30)
	f.SetColWidth(sh, "B", "D", 18)
	head(sh, 1, "Отдел ("+m+")", "Приход", "Расходы", "Итог")
	for i, d := range o.Depts {
		put(sh, i+2, d.Name, d.Income, d.Expense, d.Result)
	}

	// 3. за год по месяцам
	ys := fd.year(y)
	sh = "За год " + y
	f.NewSheet(sh)
	f.SetColWidth(sh, "A", "A", 34)
	f.SetColWidth(sh, "B", "N", 14)
	hdr := []any{"Год " + y}
	for _, x := range ys {
		hdr = append(hdr, x.Month)
	}
	head(sh, 1, append(hdr, "Итого")...)
	names := []string{}
	seen := map[string]bool{}
	for _, x := range ys {
		for _, l := range x.Lines {
			if !seen[l.Name] {
				seen[l.Name] = true
				names = append(names, l.Name)
			}
		}
	}
	sort.Strings(names)
	line := func(title string, get func(*finMonthOut) int64, b bool) {
		row++
		vals := []any{title}
		var t int64
		for _, x := range ys {
			v := get(x)
			t += v
			vals = append(vals, v)
		}
		put(sh, row, append(vals, t)...)
		if b {
			boldRow(sh, row, 14)
		}
	}
	row = 1
	line("Приход от клиентов", func(x *finMonthOut) int64 { return x.Income }, true)
	for _, n := range names {
		n := n
		line("   "+n, func(x *finMonthOut) int64 {
			var s int64
			for _, l := range x.Lines {
				if l.Name == n {
					s += l.Amount
				}
			}
			return s
		}, false)
	}
	line("Расходы всего", func(x *finMonthOut) int64 { return x.Expenses }, true)
	line("Прибыль до налога", func(x *finMonthOut) int64 { return x.ProfitBefore }, false)
	line("Налог", func(x *finMonthOut) int64 { return x.TaxAccrued }, false)
	line("Прибыль после налога", func(x *finMonthOut) int64 { return x.Profit }, true)
	line("Налог уплачен", func(x *finMonthOut) int64 { return x.TaxPaid }, false)

	// 4. счета
	sh = "Счета"
	f.NewSheet(sh)
	f.SetColWidth(sh, "A", "A", 20)
	f.SetColWidth(sh, "B", "F", 18)
	head(sh, 1, "Счёт", "Остаток на начало", "Дата остатка", "Пришло", "Ушло", "Сейчас")
	for i, a := range fd.accounts() {
		put(sh, i+2, a.Name, a.Open, a.OpenDate, a.In, a.Out, a.Balance)
	}

	// 5. все движения денег месяца
	sh = "Движение денег " + m
	f.NewSheet(sh)
	f.SetColWidth(sh, "A", "A", 12)
	f.SetColWidth(sh, "B", "C", 24)
	f.SetColWidth(sh, "D", "D", 40)
	f.SetColWidth(sh, "E", "G", 16)
	head(sh, 1, "Дата", "Что", "Группа", "Кто / за что", "Счёт", "Отдел", "Сумма, ₸")
	row = 1
	mine := []*finFlow{}
	for _, x := range fd.flows {
		if x.Month == m && !x.skip {
			mine = append(mine, x)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].Date < mine[j].Date })
	for _, x := range mine {
		row++
		amt := x.Amount
		if !x.In {
			amt = -amt
		}
		put(sh, row, x.Date, x.Name, x.Group, csvSafe(x.Label), finAccName(x.Account), x.Dept, amt)
	}
	f.SetActiveSheet(0)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="buhgalteria-%s.xlsx"`, m))
	f.Write(w)
}
