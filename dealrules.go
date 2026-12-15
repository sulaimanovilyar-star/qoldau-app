package main

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Правила денег по сделкам — перенос из Бугмашины (payroll.ts, program-archive.ts,
// client-status.ts, balance-plan.ts, data-integrity.ts). Здесь только чистые функции:
// на те же данные они дают те же ответы, что и Бугмашина (проверено в dealrules_test.go).
// Программа деньги только считает и показывает. Сама суммы она никогда не исправляет.

type Payment struct {
	ID          int64  `json:"id"`
	Date        string `json:"date"`
	Amount      int64  `json:"amount"`
	Method      string `json:"method"`
	Installment bool   `json:"installment"`
	Note        string `json:"note"`
}

type Refund struct {
	ID     int64  `json:"id"`
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
	Reason string `json:"reason"`
}

type PlanItem struct {
	ID     int64  `json:"id"`
	Due    string `json:"due"`
	Amount int64  `json:"amount"`
	Note   string `json:"note"`
}

type Deal struct {
	ID           int64  `json:"id"`
	ExtID        string `json:"ext_id"`    // id сделки в Бугмашине (пусто — создана в Qoldau)
	ClientID     string `json:"client_id"` // постоянный номер клиента: не меняется при переименовании
	Client       string `json:"client"`
	Phone        string `json:"phone"`
	StudentID    *int64 `json:"student_id"`
	Date         string `json:"date"`
	Period       string `json:"period"` // месяц, к которому относится продажа (ГГГГ-ММ)
	ContractNo   string `json:"contract_no"`
	Program      string `json:"program"`
	Amount       int64  `json:"amount"`
	Manager      string `json:"manager"`
	NoCommission bool   `json:"no_commission"`
	// "" или "terminated" — возврат расторгает договор; "partial_active" — частичный возврат, договор действует
	Resolution string `json:"refund_resolution"`
	// Оплата старой записи Бугмашины, у которой не было списка платежей.
	// Считается полученной до всех платежей из списка.
	LegacyPaid  int64      `json:"legacy_paid"`
	LegacyGuess bool       `json:"legacy_guess"` // в Бугмашине оплата этой записи была «равна сумме» без подтверждения
	Note        string     `json:"note"`
	Payments    []Payment  `json:"payments"`
	Refunds     []Refund   `json:"refunds"`
	Plan        []PlanItem `json:"plan"`
	CreatedAt   string     `json:"created_at"`
	UpdatedAt   string     `json:"updated_at"`
	ImportedAt  string     `json:"imported_at"`
}

// ---------- программы ----------

var ProductTypes = []string{"6+6", "4+6", "1", "4+1", "Бакалавриат"}

var (
	reSpaces     = regexp.MustCompile(`\s+`)
	reProgPrefix = regexp.MustCompile(`^(программа|program)\s*`)
	reProg46     = regexp.MustCompile(`(^|[^0-9+])4\+6($|[^0-9+])`)
	reProg66     = regexp.MustCompile(`(^|[^0-9+])6\+6($|[^0-9+])`)
)

// normalizeProgram: «Программа 4 + 6» → «4+6»; неизвестное название → "".
func normalizeProgram(name string) string {
	if name == "" {
		return ""
	}
	n := reSpaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), " ")
	compact := reSpaces.ReplaceAllString(reProgPrefix.ReplaceAllString(n, ""), "")
	if compact == "4+6" || compact == "6+6" {
		return compact
	}
	for _, p := range ProductTypes {
		if lp := strings.ToLower(p); n == lp || n == "программа "+lp || n == "program "+lp {
			return p
		}
	}
	return ""
}

// archivedProgram: «4+6» или «6+6», если сделка из закрытого проекта, иначе "".
// Эти программы не входят в обычные отчёты, у них свой архив.
func archivedProgram(program string) string {
	if program == "" {
		return ""
	}
	if n := normalizeProgram(program); n == "4+6" || n == "6+6" {
		return n
	}
	p := reSpaces.ReplaceAllString(strings.ToLower(program), "")
	if reProg46.MatchString(p) {
		return "4+6"
	}
	if reProg66.MatchString(p) {
		return "6+6"
	}
	return ""
}

func (d *Deal) Archived() bool { return archivedProgram(d.Program) != "" }

// ---------- оплаты и возвраты ----------

// Gross — все полученные деньги до вычета возвратов.
func (d *Deal) Gross() int64 {
	t := d.LegacyPaid
	for _, p := range d.Payments {
		t += p.Amount
	}
	return t
}

func (d *Deal) RefundTotal() int64 {
	var t int64
	for _, r := range d.Refunds {
		t += r.Amount
	}
	return t
}

// Paid — оплачено за вычетом возвратов, не меньше нуля.
func (d *Deal) Paid() int64 { return max(0, d.Gross()-d.RefundTotal()) }

const (
	RefNone       = "none"
	RefTerminated = "terminated"
	RefPartial    = "partial_active"
)

// RefundState: возврат по умолчанию расторгает договор. «Частичный возврат,
// договор действует» — только если это отметили явно.
func (d *Deal) RefundState() string {
	if d.RefundTotal() <= 0 {
		return RefNone
	}
	if d.Resolution == RefPartial {
		return RefPartial
	}
	return RefTerminated
}

func (d *Deal) Terminated() bool { return d.RefundState() == RefTerminated }

// Left — долг клиента. У расторгнутого договора долга нет.
func (d *Deal) Left() int64 {
	if d.Terminated() {
		return 0
	}
	return max(0, d.Amount-d.Paid())
}

// RefundFlags — странности в возвратах. Цифры не придумываем, только подсвечиваем «Проверьте данные».
func (d *Deal) RefundFlags() []string {
	ref := d.RefundTotal()
	if ref <= 0 {
		return nil
	}
	var out []string
	if ref <= 1 {
		out = append(out, "возврат ≤ 1 ₸ (возможно, служебная отметка)")
	}
	if ref > d.Gross() {
		out = append(out, "возврат больше полученных оплат")
	}
	for _, r := range d.Refunds {
		if !validDay(r.Date) {
			out = append(out, "возврат без даты")
			break
		}
	}
	return out
}

func validDay(s string) bool { _, ok := parseDay(s); return ok }

// ---------- статус оплаты ----------

const (
	PayUnpaid  = "unpaid"
	PayPrepaid = "prepaid"
	PayPartial = "partial"
	PayAlmost  = "almost"
	PayPaid    = "paid"
	PayOver    = "over"
	PayRefund  = "refund"
)

var PayStatusNames = map[string]string{
	PayUnpaid: "Не платил", PayPrepaid: "Предоплата", PayPartial: "Оплачено частично", PayAlmost: "Почти оплачено",
	PayPaid: "Оплачено полностью", PayOver: "Переплата", PayRefund: "Возврат",
}

// payStatus — статус по цифрам: сколько оплачено из суммы договора.
func payStatus(amount, paid, refund int64) string {
	if refund > 0 {
		return PayRefund
	}
	total := max(0, amount)
	if total <= 0 {
		if paid > 0 {
			return PayPaid
		}
		return PayUnpaid
	}
	pct := float64(paid) / float64(total) * 100
	switch {
	case pct <= 0.5:
		return PayUnpaid
	case pct >= 100.5:
		return PayOver
	case pct >= 99.5:
		return PayPaid
	case pct >= 75:
		return PayAlmost
	case pct >= 25:
		return PayPartial
	}
	return PayPrepaid
}

func (d *Deal) PayStatus() string {
	ref := d.RefundTotal()
	if d.Resolution == RefPartial { // договор действует — статус по оплате, а не «Возврат»
		ref = 0
	}
	return payStatus(d.Amount, d.Paid(), ref)
}

func (d *Deal) Pct() int {
	if d.Amount <= 0 {
		if d.Paid() > 0 {
			return 100
		}
		return 0
	}
	return min(999, int(math.Round(float64(d.Paid())/float64(d.Amount)*100)))
}

// ---------- наборы сделок для отчётов ----------

// Режимы списка: main — активные (без 4+6/6+6 и без расторгнутых), archive — архив 4+6/6+6,
// refunds — архив возвратов, all — все сделки (контроль).
const (
	ModeMain    = "main"
	ModeArchive = "archive"
	ModeRefunds = "refunds"
	ModeAll     = "all"
)

// inMode: сначала отделяем 4+6/6+6, потом возвраты — как в Бугмашине.
func (d *Deal) inMode(mode string) bool {
	switch mode {
	case ModeMain:
		return !d.Archived() && !d.Terminated()
	case ModeArchive:
		return d.Archived() && !d.Terminated()
	case ModeRefunds:
		return d.Terminated()
	}
	return true
}

// Архивы — это категория за все месяцы. Для остальных режимов работает выбранный месяц.
func modeIgnoresMonth(mode string) bool { return mode == ModeArchive || mode == ModeRefunds }

type Totals struct {
	Count    int   `json:"count"`
	Clients  int   `json:"clients"`
	Amount   int64 `json:"amount"`
	Paid     int64 `json:"paid"`
	Left     int64 `json:"left"`
	Refunded int64 `json:"refunded"`
	Received int64 `json:"received"` // получено до возвратов (для архива возвратов)
	Retained int64 `json:"retained"` // осталось у компании: получено − возвращено
	Flagged  int   `json:"flagged"`
}

func totalsOf(list []*Deal) Totals {
	var t Totals
	clients := map[string]bool{}
	for _, d := range list {
		t.Count++
		t.Amount += d.Amount
		t.Paid += d.Paid()
		t.Left += d.Left()
		t.Refunded += d.RefundTotal()
		t.Received += d.Gross()
		if k := clientKey(d); k != "" {
			clients[k] = true
		}
		if len(d.RefundFlags()) > 0 {
			t.Flagged++
		}
	}
	t.Retained = t.Received - t.Refunded
	t.Clients = len(clients)
	return t
}

func clientKey(d *Deal) string {
	if d.ClientID != "" {
		return d.ClientID
	}
	return normName(d.Client)
}

func normName(s string) string {
	return reSpaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), " ")
}

// MonthFlow — деньги за месяц по обычным сделкам (без 4+6/6+6): продано, получено, возвращено.
// Полученные деньги расторгнутого позже договора остаются в своём месяце — история не меняется.
type MonthFlow struct {
	Sold     int64 `json:"sold"`
	Count    int   `json:"count"`
	Received int64 `json:"received"`
	Refunded int64 `json:"refunded"`
}

func monthFlow(list []*Deal, month string) MonthFlow {
	var f MonthFlow
	for _, d := range list {
		if d.Archived() {
			continue
		}
		if !d.Terminated() && d.Period == month {
			f.Sold += d.Amount
			f.Count++
		}
		for _, p := range d.Payments {
			if strings.HasPrefix(p.Date, month) {
				f.Received += p.Amount
			}
		}
		if d.LegacyPaid > 0 && d.Period == month {
			f.Received += d.LegacyPaid
		}
		for _, r := range d.Refunds {
			if strings.HasPrefix(r.Date, month) {
				f.Refunded += r.Amount
			}
		}
	}
	return f
}

// ---------- график оплаты остатка ----------

type PlanStatus struct {
	PlanItem
	Covered     int64 `json:"covered"`
	Remaining   int64 `json:"remaining"`
	OverdueDays int   `json:"overdue_days"`
}

// planStatus: пункты графика покрывают текущий долг. Каждая новая оплата закрывает
// самые ранние пункты. У расторгнутого договора долга нет — все пункты закрыты.
func (d *Deal) planStatus(today string) []PlanStatus {
	plan := []PlanItem{}
	for _, p := range d.Plan {
		if p.Due != "" && p.Amount > 0 {
			plan = append(plan, p)
		}
	}
	if len(plan) == 0 {
		return nil
	}
	sort.SliceStable(plan, func(i, j int) bool { return plan[i].Due < plan[j].Due })
	var total int64
	for _, p := range plan {
		total += p.Amount
	}
	pool := max(0, total-d.Left())
	out := make([]PlanStatus, 0, len(plan))
	for _, p := range plan {
		c := min(p.Amount, pool)
		pool -= c
		st := PlanStatus{PlanItem: p, Covered: c, Remaining: p.Amount - c}
		if st.Remaining > 0 && p.Due < today {
			st.OverdueDays = daysBetween(p.Due, today)
		}
		out = append(out, st)
	}
	return out
}

// planUnscheduled — часть долга, на которую ещё не назначили дату.
func (d *Deal) planUnscheduled() int64 {
	var total int64
	for _, p := range d.Plan {
		if p.Due != "" && p.Amount > 0 {
			total += p.Amount
		}
	}
	return max(0, d.Left()-total)
}

func daysBetween(a, b string) int {
	ta, ok1 := parseDay(a)
	tb, ok2 := parseDay(b)
	if !ok1 || !ok2 {
		return 0
	}
	return int(math.Round(tb.Sub(ta).Hours() / 24))
}

type DueRow struct {
	Deal *Deal      `json:"-"`
	Item PlanStatus `json:"item"`
}

// upcoming — все неоплаченные пункты графиков, по дате.
func upcoming(list []*Deal, today string) []DueRow {
	var rows []DueRow
	for _, d := range list {
		for _, it := range d.planStatus(today) {
			if it.Remaining > 0 {
				rows = append(rows, DueRow{d, it})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Item.Due < rows[j].Item.Due })
	return rows
}

// ---------- контроль данных ----------

type MoneyIssue struct {
	DealID int64  `json:"deal_id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type MoneyCheck struct {
	Key   string       `json:"key"`
	Title string       `json:"title"`
	Hint  string       `json:"hint"`
	Items []MoneyIssue `json:"items"`
}

func dealLabel(d *Deal) string {
	s := strings.TrimSpace(d.Client)
	if s == "" {
		s = "без клиента"
	}
	if d.ContractNo != "" {
		s += " · №" + d.ContractNo
	}
	if d.Date != "" {
		s += " · " + d.Date
	}
	return s
}

// integrity — только диагностика: что проверить руками. Денежные данные не меняются.
func integrity(list []*Deal) []MoneyCheck {
	mk := func(k, t, h string) *MoneyCheck { return &MoneyCheck{Key: k, Title: t, Hint: h, Items: []MoneyIssue{}} }
	over := mk("overpaid", "Переплаты", "Получено больше суммы договора")
	refund := mk("refund", "Проверьте возвраты", "Возврат ≤ 1 ₸, больше полученного или без даты")
	noPay := mk("noPayDate", "Оплаты без даты", "Нужна дата: иначе оплата не попадёт ни в один месяц")
	noClient := mk("noClient", "Сделки без клиента", "Не указано ФИО")
	neg := mk("negative", "Отрицательные суммы", "Сумма сделки или оплаты меньше нуля")
	legacy := mk("legacy", "Старые записи без платежей", "В Бугмашине оплата считалась равной сумме — проверьте")
	dup := mk("dupContracts", "Повторяющиеся № договора", "Один номер у разных клиентов")
	byNo := map[string][]*Deal{}
	for _, d := range list {
		lb := dealLabel(d)
		if d.Gross()-d.Amount > 0 {
			over.Items = append(over.Items, MoneyIssue{d.ID, lb, "сумма " + fmtMoney(d.Amount) + ", получено " + fmtMoney(d.Gross())})
		}
		if f := d.RefundFlags(); len(f) > 0 {
			refund.Items = append(refund.Items, MoneyIssue{d.ID, lb, strings.Join(f, "; ")})
		}
		n, negPay := 0, false
		for _, p := range d.Payments {
			if !validDay(p.Date) {
				n++
			}
			if p.Amount < 0 {
				negPay = true
			}
		}
		if n > 0 {
			noPay.Items = append(noPay.Items, MoneyIssue{d.ID, lb, itoa(n) + " без даты"})
		}
		if strings.TrimSpace(d.Client) == "" {
			noClient.Items = append(noClient.Items, MoneyIssue{d.ID, lb, ""})
		}
		if d.Amount < 0 || d.LegacyPaid < 0 || negPay {
			neg.Items = append(neg.Items, MoneyIssue{d.ID, lb, ""})
		}
		if d.LegacyGuess {
			legacy.Items = append(legacy.Items, MoneyIssue{d.ID, lb, "оплата " + fmtMoney(d.LegacyPaid) + " взята равной сумме договора"})
		}
		if k := normName(d.ContractNo); k != "" {
			byNo[k] = append(byNo[k], d)
		}
	}
	keys := make([]string, 0, len(byNo))
	for k := range byNo {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := byNo[k]
		cl := map[string]bool{}
		for _, d := range g {
			cl[normName(d.Client)] = true
		}
		if len(g) > 1 && len(cl) > 1 {
			for _, d := range g {
				dup.Items = append(dup.Items, MoneyIssue{d.ID, dealLabel(d), "№" + k + " у " + itoa(len(cl)) + " клиентов"})
			}
		}
	}
	return []MoneyCheck{*over, *refund, *noPay, *noClient, *neg, *legacy, *dup}
}

func fmtMoney(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := itoa64(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune(' ')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String() + " ₸"
	}
	return b.String() + " ₸"
}

func itoa(n int) string     { return strconv.Itoa(n) }
func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
