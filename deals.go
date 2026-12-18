package main

import (
	"database/sql"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Раздел «Продажи»: сделки, оплаты, возвраты и график оплаты долга (перенос из Бугмашины).
// Все запросы — только директора (маршруты d(...) в main.go). Сотрудники денег не видят.

const dealCols = `id,ext_id,client_id,client,phone,student_id,date,period,contract_no,program,amount,manager,no_commission,resolution,legacy_paid,legacy_guess,note,created_at,updated_at,imported_at`

func scanDeal(r scanner) (*Deal, error) {
	d := &Deal{Payments: []Payment{}, Refunds: []Refund{}, Plan: []PlanItem{}}
	var sid sql.NullInt64
	var nc, lg int
	err := r.Scan(&d.ID, &d.ExtID, &d.ClientID, &d.Client, &d.Phone, &sid, &d.Date, &d.Period, &d.ContractNo, &d.Program, &d.Amount,
		&d.Manager, &nc, &d.Resolution, &d.LegacyPaid, &lg, &d.Note, &d.CreatedAt, &d.UpdatedAt, &d.ImportedAt)
	if sid.Valid {
		d.StudentID = &sid.Int64
	}
	d.NoCommission, d.LegacyGuess = nc == 1, lg == 1
	return d, err
}

// loadDeals читает сделки вместе с оплатами, возвратами и графиком (четыре запроса на всё).
func loadDeals(where string, args ...any) ([]*Deal, error) {
	rows, err := db.Query(`SELECT `+dealCols+` FROM deals `+where, args...)
	if err != nil {
		return nil, err
	}
	list := []*Deal{}
	by := map[int64]*Deal{}
	for rows.Next() {
		d, err := scanDeal(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, d)
		by[d.ID] = d
	}
	rows.Close()
	// сделки отдела в архиве (Центр — микрозаймы из Бугмашины, Iliyar 2026-12-18) не видны нигде: ни в «Продажах»,
	// ни в «Кто должен заплатить», ни в итогах. Отдел вернули из архива — сделки снова на месте
	if hidden := archivedDealIDs(); len(hidden) > 0 {
		kept := list[:0]
		for _, d := range list {
			if hidden[d.ID] {
				delete(by, d.ID)
				continue
			}
			kept = append(kept, d)
		}
		list = kept
	}
	if len(list) == 0 {
		return list, nil
	}
	sub := ""
	if strings.Contains(where, "WHERE") {
		sub = ` WHERE deal_id IN (SELECT id FROM deals ` + where + `)`
	}
	rows, err = db.Query(`SELECT deal_id,id,date,amount,method,installment,note FROM deal_payments`+sub+` ORDER BY date,id`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var did int64
		var p Payment
		var inst int
		rows.Scan(&did, &p.ID, &p.Date, &p.Amount, &p.Method, &inst, &p.Note)
		p.Installment = inst == 1
		if d := by[did]; d != nil {
			d.Payments = append(d.Payments, p)
		}
	}
	rows.Close()
	rows, err = db.Query(`SELECT deal_id,id,date,amount,reason FROM deal_refunds`+sub+` ORDER BY date,id`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var did int64
		var x Refund
		rows.Scan(&did, &x.ID, &x.Date, &x.Amount, &x.Reason)
		if d := by[did]; d != nil {
			d.Refunds = append(d.Refunds, x)
		}
	}
	rows.Close()
	rows, err = db.Query(`SELECT deal_id,id,due,amount,note FROM deal_plan`+sub+` ORDER BY due,id`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var did int64
		var x PlanItem
		rows.Scan(&did, &x.ID, &x.Due, &x.Amount, &x.Note)
		if d := by[did]; d != nil {
			d.Plan = append(d.Plan, x)
		}
	}
	rows.Close()
	return list, nil
}

func loadDeal(id int64) (*Deal, error) {
	l, err := loadDeals(`WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, sql.ErrNoRows
	}
	return l[0], nil
}

// DealView — сделка с готовыми цифрами для экрана.
type DealView struct {
	*Deal
	Paid        int64        `json:"paid"`
	Left        int64        `json:"left"`
	Refund      int64        `json:"refund"`
	Pct         int          `json:"pct"`
	Status      string       `json:"status"`
	State       string       `json:"state"`
	Arch        string       `json:"arch"`
	Flags       []string     `json:"flags"`
	Student     string       `json:"student"`
	StudentArch bool         `json:"student_archived"`
	Overdue     int          `json:"overdue"`  // самая большая просрочка по графику, дней
	NextDue     string       `json:"next_due"` // ближайший неоплаченный пункт графика
	NextAmount  int64        `json:"next_amount"`
	Unsched     int64        `json:"unscheduled"` // долг без даты в графике
	PlanSt      []PlanStatus `json:"plan_status"`
}

type stuRef struct {
	name     string
	archived bool
}

func studentNames() map[int64]stuRef {
	out := map[int64]stuRef{}
	rows, err := db.Query(`SELECT id,name,archived FROM students`)
	if err != nil {
		return out
	}
	for rows.Next() {
		var id int64
		var r stuRef
		var a int
		rows.Scan(&id, &r.name, &a)
		r.archived = a == 1
		out[id] = r
	}
	rows.Close()
	return out
}

func viewOf(d *Deal, names map[int64]stuRef, today string) *DealView {
	v := &DealView{Deal: d, Paid: d.Paid(), Left: d.Left(), Refund: d.RefundTotal(), Pct: d.Pct(),
		Status: d.PayStatus(), State: d.RefundState(), Arch: archivedProgram(d.Program), Flags: d.RefundFlags(),
		Unsched: d.planUnscheduled(), PlanSt: d.planStatus(today)}
	if v.Flags == nil {
		v.Flags = []string{}
	}
	if v.PlanSt == nil {
		v.PlanSt = []PlanStatus{}
	}
	if d.StudentID != nil {
		v.Student, v.StudentArch = names[*d.StudentID].name, names[*d.StudentID].archived
	}
	for _, p := range v.PlanSt {
		if p.Remaining <= 0 {
			continue
		}
		if v.NextDue == "" {
			v.NextDue, v.NextAmount = p.Due, p.Remaining
		}
		v.Overdue = max(v.Overdue, p.OverdueDays)
	}
	return v
}

// ---------- список и сводка ----------

func hDeals(w http.ResponseWriter, r *http.Request, u *User) {
	all, err := loadDeals(`ORDER BY date DESC, id DESC`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	q := r.URL.Query()
	mode := q.Get("mode")
	if mode != ModeArchive && mode != ModeRefunds && mode != ModeAll {
		mode = ModeMain
	}
	month := q.Get("month") // пусто — все месяцы
	if month != "" && !validDay(month+"-01") {
		month = ""
	}
	search := searchFold(q.Get("q")) // казахские буквы как русские, точки как пробелы
	sq := newDealQuery(q.Get("q"))   // «№416», телефон цифрами (8… и +7…): как поиск вверху программы (search.go)
	rank := map[int64]int{}
	status, comm, manager, link := q.Get("status"), q.Get("commission"), q.Get("manager"), q.Get("link")
	today := todayS()
	names := studentNames()

	counts := map[string]int{}
	managers := map[string]bool{}
	var list []*Deal
	for _, d := range all {
		if d.Manager != "" {
			managers[d.Manager] = true
		}
		// поиск (№ договора, клиент, телефон) — по всем месяцам; число на вкладке — сколько нашлось там
		if search != "" {
			rk := sq.rank(d)
			if rk == 9 && !containsWords(d.Client+" "+dealStudentName(d, names)+" "+d.ContractNo+" "+d.Phone+" "+d.Program+" "+d.Manager, search) {
				continue
			}
			rank[d.ID] = rk
		}
		for _, m := range []string{ModeMain, ModeArchive, ModeRefunds, ModeAll} {
			if d.inMode(m) {
				counts[m]++
			}
		}
		if !d.inMode(mode) {
			continue
		}
		if month != "" && search == "" && !modeIgnoresMonth(mode) && d.Period != month {
			continue
		}
		if manager != "" && d.Manager != manager {
			continue
		}
		if comm == "no" && !d.NoCommission || comm == "yes" && d.NoCommission {
			continue
		}
		if link == "none" && d.StudentID != nil || link == "yes" && d.StudentID == nil {
			continue
		}
		list = append(list, d)
	}
	if search != "" { // номер договора целиком — первым, потом начинается так же, потом телефон, потом остальное (по дате)
		sort.SliceStable(list, func(i, j int) bool { return rank[list[i].ID] < rank[list[j].ID] })
	}
	views := []*DealView{}
	byStatus := map[string]int{}
	var shown []*Deal
	for _, d := range list {
		v := viewOf(d, names, today)
		byStatus[v.Status]++
		if status == "debt" && v.Left <= 0 || status == "overdue" && v.Overdue <= 0 || status != "" && status != "debt" && status != "overdue" && v.Status != status {
			continue
		}
		views = append(views, v)
		shown = append(shown, d)
	}
	ml := make([]string, 0, len(managers))
	for m := range managers {
		ml = append(ml, m)
	}
	sort.Strings(ml)
	out := map[string]any{
		"mode": mode, "deals": views, "totals": totalsOf(shown), "by_status": byStatus, "counts": counts,
		"managers": ml, "status_names": PayStatusNames, "programs": ProductTypes,
	}
	if mode == ModeArchive {
		a46, a66 := []*Deal{}, []*Deal{}
		for _, d := range shown {
			if archivedProgram(d.Program) == "4+6" {
				a46 = append(a46, d)
			} else {
				a66 = append(a66, d)
			}
		}
		out["archive"] = map[string]Totals{"4+6": totalsOf(a46), "6+6": totalsOf(a66)}
	}
	if month != "" && !modeIgnoresMonth(mode) {
		out["flow"] = monthFlow(all, month)
	}
	writeJSON(w, out)
}

// dealAlerts — для меню и сводки директора: сколько пунктов графика просрочено.
func dealAlerts() (overdue int, overdueSum int64, debt int64) {
	all, err := loadDeals(``)
	if err != nil {
		return
	}
	today := todayS()
	for _, d := range all {
		if d.inMode(ModeMain) {
			debt += d.Left()
		}
		for _, it := range d.planStatus(today) {
			if it.Remaining > 0 && it.OverdueDays > 0 {
				overdue++
				overdueSum += it.Remaining
			}
		}
	}
	return
}

func hDealsDue(w http.ResponseWriter, r *http.Request, u *User) {
	all, err := loadDeals(``)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	today, names := todayS(), studentNames()
	type row struct {
		DealID   int64  `json:"deal_id"`
		Client   string `json:"client"`
		Contract string `json:"contract_no"`
		Program  string `json:"program"`
		Student  string `json:"student"`
		Due      string `json:"due"`
		Amount   int64  `json:"amount"`
		Left     int64  `json:"remaining"`
		Overdue  int    `json:"overdue_days"`
		Note     string `json:"note"`
		Kind     string `json:"kind"`  // plan — платёж по графику; debt — долг, на который графика нет
		Total    int64  `json:"total"` // сумма договора
		Paid     int64  `json:"paid"`  // уже заплатил (за вычетом возвратов)
		Manager  string `json:"manager"`
		Date     string `json:"date"`     // дата договора
		LastPay  string `json:"last_pay"` // последняя оплата
	}
	mk := func(d *Deal, kind string) row {
		r := row{DealID: d.ID, Client: d.Client, Contract: d.ContractNo, Program: d.Program, Kind: kind, Total: d.Amount, Paid: d.Paid(), Manager: d.Manager, Date: d.Date}
		if d.StudentID != nil {
			r.Student = names[*d.StudentID].name
		}
		for _, p := range d.Payments {
			r.LastPay = max(r.LastPay, p.Date)
		}
		return r
	}
	out := []row{}
	for _, x := range upcoming(all, today) {
		r := mk(x.Deal, "plan")
		r.Due, r.Amount, r.Left, r.Overdue, r.Note = x.Item.Due, x.Item.Amount, x.Item.Remaining, x.Item.OverdueDays, x.Item.Note
		out = append(out, r)
	}
	// все, кто заплатил не полностью: долг, который графиком не покрыт (графика нет или он меньше долга)
	debts := []row{}
	for _, d := range all {
		if d.Archived() || d.Left() <= 0 {
			continue
		}
		left := d.Left()
		for _, it := range d.planStatus(today) {
			left -= it.Remaining
		}
		if left > 0 {
			r := mk(d, "debt")
			r.Amount, r.Left = left, left
			debts = append(debts, r)
		}
	}
	sort.SliceStable(debts, func(i, j int) bool { return debts[i].Date < debts[j].Date }) // самые старые долги сверху
	writeJSON(w, append(out, debts...))
}

func hDealsControl(w http.ResponseWriter, r *http.Request, u *User) {
	all, err := loadDeals(`ORDER BY date DESC, id DESC`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	checks := integrity(all)
	names := studentNames()
	// договор расторгнут возвратом, а студент всё ещё в работе у отдела
	work := &MoneyCheck{Key: "refundInWork", Title: "Договор расторгнут, а студент в работе", Hint: "Проверьте: убрать студента в архив или отметить «частичный возврат, договор действует»", Items: []MoneyIssue{}}
	for _, d := range all {
		if d.Terminated() && d.StudentID != nil {
			if s, ok := names[*d.StudentID]; ok && !s.archived {
				work.Items = append(work.Items, MoneyIssue{d.ID, dealLabel(d), "студент: " + s.name})
			}
		}
	}
	checks = append(checks, *work)
	writeJSON(w, checks)
}

// ---------- карточка сделки ----------

func dealFor(w http.ResponseWriter, r *http.Request) *Deal {
	d, err := loadDeal(pathID(r))
	if err != nil {
		fail(w, 404, "Сделка не найдена")
		return nil
	}
	return d
}

func hDeal(w http.ResponseWriter, r *http.Request, u *User) {
	d := dealFor(w, r)
	if d == nil {
		return
	}
	card := dealCard{DealView: viewOf(d, studentNames(), todayS()), Sellers: []dealSeller{}}
	if sw, err := loadSpWorld(); err == nil {
		if sd := sw.dealByID[d.ID]; sd != nil {
			card.SellerID = sd.Seller
		}
		month := todayS()[:7]
		for _, s := range sw.staff {
			old := s.ArchivedFrom != "" && s.ArchivedFrom <= month
			if s.Kind == "teacher" || old && s.ID != card.SellerID {
				continue
			}
			card.Sellers = append(card.Sellers, dealSeller{ID: s.ID, Name: s.Name, Archived: old})
		}
		sort.Slice(card.Sellers, func(i, j int) bool { return card.Sellers[i].Name < card.Sellers[j].Name })
	}
	card.Changes = loadDealChanges(d.ID)
	writeJSON(w, card)
}

// dealCard — сделка для окна директора: плюс продажник (кому бонус) и кого можно выбрать.
type dealCard struct {
	*DealView
	SellerID int64        `json:"seller_id"`
	Sellers  []dealSeller `json:"sellers"`
	Changes  []dealChange `json:"changes"` // что исправляли: сумма, дата, № договора, программа (dealcard.go)
}

type dealSeller struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived,omitempty"`
}

type dealIn struct {
	Client       *string    `json:"client"`
	Phone        *string    `json:"phone"`
	Date         *string    `json:"date"`
	ContractNo   *string    `json:"contract_no"`
	AutoNo       bool       `json:"contract_auto"` // номер подставлен программой и не менялся
	Program      *string    `json:"program"`
	Amount       *int64     `json:"amount"`
	Manager      *string    `json:"manager"`
	NoCommission *bool      `json:"no_commission"`
	Resolution   *string    `json:"refund_resolution"`
	Note         *string    `json:"note"`
	StudentID    *int64     `json:"student_id"`
	NewStudent   bool       `json:"new_student"`
	FirstPay     *int64     `json:"first_payment"`
	PayMethod    string     `json:"payment_method"`
	StaffID      *int64     `json:"staff_id"` // продажник (карточка зарплаты); 0 — не выбран
	Fix          bool       `json:"fix"`      // «Исправить»: поменять дату, № договора или программу (dealcard.go)
	full         bool       // правит директор или администратор: в ошибках можно назвать чужую сделку
	guard        *dealGuard // правка сохранённой сделки: запертые поля и запись изменений (dealcard.go)
}

func clean(p *string, n int) string { return trunc(strings.TrimSpace(*p), n) }

// applyDeal проверяет и записывает поля сделки. Пустая строка — всё хорошо.
func applyDeal(tx *sql.Tx, id int64, in *dealIn) string {
	var dbErr error
	set := func(col string, v any) {
		if _, err := tx.Exec(`UPDATE deals SET `+col+`=? WHERE id=?`, v, id); err != nil && dbErr == nil {
			dbErr = err
		}
	}
	if in.guard != nil {
		in.guard.load(tx, id) // прежние значения — до записи новых
	}
	if in.Client != nil {
		c := clean(in.Client, 200)
		if c == "" {
			return "Укажи ФИО клиента"
		}
		set("client", c)
	}
	if in.Phone != nil {
		set("phone", clean(in.Phone, 100))
	}
	if in.Date != nil {
		v := clean(in.Date, 10)
		if !validDay(v) {
			return "Неверная дата сделки"
		}
		if in.guard != nil {
			if m := in.guard.check(tx, id, "date", v); m != "" {
				return m
			}
		}
		set("date", v)
		set("period", v[:7])
	}
	if in.ContractNo != nil {
		v, msg := pickContractNo(tx, id, clean(in.ContractNo, 100), in.AutoNo, in.full)
		if msg != "" {
			return msg
		}
		if in.guard != nil {
			if m := in.guard.check(tx, id, "contract_no", v); m != "" {
				return m
			}
		}
		set("contract_no", v)
	}
	if in.Program != nil {
		p := clean(in.Program, 100)
		if n := normalizeProgram(p); n != "" {
			p = n
		}
		if in.guard != nil {
			if m := in.guard.check(tx, id, "program", p); m != "" {
				return m
			}
		}
		set("program", p)
	}
	if in.Amount != nil {
		if *in.Amount < 0 || *in.Amount > 1e12 {
			return "Сумма договора не может быть меньше нуля"
		}
		if in.guard != nil {
			in.guard.amountChanged(tx, id, *in.Amount) // сумма меняется, но изменение остаётся в карточке
		}
		set("amount", *in.Amount)
	}
	if in.Manager != nil {
		set("manager", clean(in.Manager, 100))
	}
	// «Продажник» в окне сделки (только директор): чья продажа и кому бонус; имя в сделке — как в карточке
	if in.StaffID != nil && in.full {
		if *in.StaffID == 0 {
			set("staff_id", nil)
		} else {
			var name string
			if tx.QueryRow(`SELECT name FROM sp_staff WHERE id=?`, *in.StaffID).Scan(&name) != nil {
				return "Продажник не найден"
			}
			set("staff_id", *in.StaffID)
			set("manager", name)
		}
	}
	if in.NoCommission != nil {
		set("no_commission", b2i(*in.NoCommission))
	}
	if in.Resolution != nil {
		v := *in.Resolution
		if v != "" && v != RefTerminated && v != RefPartial {
			return "Неверное решение по возврату"
		}
		set("resolution", v)
	}
	if in.Note != nil {
		set("note", clean(in.Note, 2000))
	}
	set("updated_at", nowS())
	set("edited", 1)
	if dbErr != nil {
		return "Не сохранилось: " + dbErr.Error()
	}
	return ""
}

func hCreateDeal(w http.ResponseWriter, r *http.Request, u *User) {
	var in dealIn
	if readJSON(r, &in) != nil || in.Client == nil {
		fail(w, 400, "Укажи ФИО клиента")
		return
	}
	if in.Date == nil || strings.TrimSpace(*in.Date) == "" {
		t := todayS()
		in.Date = &t
	}
	if in.FirstPay != nil && *in.FirstPay < 0 {
		fail(w, 400, "Оплата не может быть меньше нуля")
		return
	}
	if in.StudentID != nil && !studentExists(*in.StudentID) {
		fail(w, 400, "Студент не найден")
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
	in.full = true // POST /api/deals — только директор и администратор
	if m := applyDeal(tx, id, &in); m != "" {
		fail(w, 400, m)
		return
	}
	if in.FirstPay != nil && *in.FirstPay > 0 {
		if _, err := tx.Exec(`INSERT INTO deal_payments(deal_id,date,amount,method,installment) VALUES(?,?,?,?,?)`, id, strings.TrimSpace(*in.Date), *in.FirstPay, trunc(in.PayMethod, 30), b2i(in.PayMethod == "installment")); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	// постоянный номер клиента: как у других сделок того же клиента, иначе свой
	cid := ""
	if in.StudentID != nil {
		tx.QueryRow(`SELECT client_id FROM deals WHERE student_id=? AND client_id<>'' ORDER BY id LIMIT 1`, *in.StudentID).Scan(&cid)
	}
	if cid == "" {
		cid = clientIDByName(tx, clean(in.Client, 200), id)
	}
	tx.Exec(`UPDATE deals SET client_id=? WHERE id=?`, cid, id)
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	switch {
	case in.StudentID != nil:
		linkDeal(id, *in.StudentID, u.ID)
	case in.NewStudent:
		// сделка уже сохранена: ошибку студента не выдаём за ошибку сделки, иначе повтор создаст дубль
		if _, err := studentFromDeal(id, u.ID); err != nil {
			writeJSON(w, map[string]any{"id": id, "warning": "Сделка создана, но студента завести не получилось: " + err.Error() + ". Нажми «Связать» в окне сделки."})
			return
		}
	}
	writeJSON(w, map[string]any{"id": id})
}

// clientIDByName: номер клиента с тем же ФИО (самый частый), иначе "q<id сделки>".
func clientIDByName(tx *sql.Tx, name string, id int64) string {
	key := normName(name)
	rows, err := tx.Query(`SELECT client_id,client FROM deals WHERE client_id<>'' AND id<>?`, id)
	if err == nil {
		cnt := map[string]int{}
		for rows.Next() {
			var c, n string
			rows.Scan(&c, &n)
			if normName(n) == key {
				cnt[c]++
			}
		}
		rows.Close()
		best := ""
		for c, n := range cnt {
			if best == "" || n > cnt[best] || n == cnt[best] && c < best {
				best = c
			}
		}
		if best != "" {
			return best
		}
	}
	return "q" + strconv.FormatInt(id, 10)
}

func studentExists(id int64) bool {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM students WHERE id=?`, id).Scan(&n)
	return n == 1
}

func hUpdateDeal(w http.ResponseWriter, r *http.Request, u *User) {
	d := dealFor(w, r)
	if d == nil {
		return
	}
	var in dealIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	in.full = true // PATCH /api/deals/{id} — только директор и администратор
	in.guard = &dealGuard{by: u, fix: in.Fix}
	if m := applyDeal(tx, d.ID, &in); m != "" {
		fail(w, 400, m)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if d.StudentID != nil {
		syncStudentPrice(*d.StudentID)
	}
	if now, err := loadDeal(d.ID); err == nil {
		syncFromDeal(d, now, u) // ФИО, телефон, программа — у студента и в карточке клиента (studsync.go)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func hDeleteDeal(w http.ResponseWriter, r *http.Request, u *User) {
	d := dealFor(w, r)
	if d == nil {
		return
	}
	db.Exec(`DELETE FROM deals WHERE id=?`, d.ID) // оплаты, возвраты и график удаляются вместе со сделкой
	if d.StudentID != nil {
		releaseStudentPrice(*d.StudentID)
		addHistory(*d.StudentID, u.ID, "Удалена сделка "+dealLabel(d))
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- оплаты, возвраты, график ----------

type itemIn struct {
	Kind        string `json:"kind"` // payment | refund | plan
	Date        string `json:"date"`
	Amount      int64  `json:"amount"`
	Method      string `json:"method"`
	Installment bool   `json:"installment"`
	Note        string `json:"note"`
	// при возврате, который расторгает договор: убрать связанного студента в архив
	ArchiveStudent bool `json:"archive_student"`
}

func hDealItem(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "deal", pathID(r))() // оплаты по договору — по очереди: сумма не превысит договор (keylock.go)
	d := dealFor(w, r)
	if d == nil {
		return
	}
	var in itemIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.Date = strings.TrimSpace(in.Date)
	note := trunc(strings.TrimSpace(in.Note), 500)
	if !validDay(in.Date) {
		fail(w, 400, "Укажи дату")
		return
	}
	if in.Amount <= 0 || in.Amount > 1e12 {
		fail(w, 400, "Сумма должна быть больше нуля")
		return
	}
	var err error
	what := ""
	switch in.Kind {
	case "payment":
		_, err = db.Exec(`INSERT INTO deal_payments(deal_id,date,amount,method,installment,note) VALUES(?,?,?,?,?,?)`, d.ID, in.Date, in.Amount, trunc(in.Method, 30), b2i(in.Installment), note)
		what = "Оплата " + fmtMoney(in.Amount)
	case "refund":
		_, err = db.Exec(`INSERT INTO deal_refunds(deal_id,date,amount,reason) VALUES(?,?,?,?)`, d.ID, in.Date, in.Amount, note)
		what = "Возврат " + fmtMoney(in.Amount)
	case "plan":
		_, err = db.Exec(`INSERT INTO deal_plan(deal_id,due,amount,note) VALUES(?,?,?,?)`, d.ID, in.Date, in.Amount, note)
		what = "В график оплаты: " + fmtMoney(in.Amount) + " до " + in.Date
	default:
		fail(w, 400, "Неизвестный вид записи")
		return
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	db.Exec(`UPDATE deals SET updated_at=?, edited=1 WHERE id=?`, nowS(), d.ID)
	if d.StudentID != nil {
		addHistory(*d.StudentID, u.ID, what+" по договору "+dealLabel(d))
		nd, _ := loadDeal(d.ID)
		if in.Kind == "refund" && in.ArchiveStudent && nd != nil && nd.Terminated() {
			db.Exec(`UPDATE students SET archived=1, deadline='', updated_at=? WHERE id=?`, nowS(), *d.StudentID)
			addHistory(*d.StudentID, u.ID, "Убран в архив: договор расторгнут возвратом")
		}
		syncStudentPrice(*d.StudentID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

var itemTables = map[string]string{"payment": "deal_payments", "refund": "deal_refunds", "plan": "deal_plan"}

func hDealItemDelete(w http.ResponseWriter, r *http.Request, u *User) {
	d := dealFor(w, r)
	if d == nil {
		return
	}
	t, ok := itemTables[r.PathValue("kind")]
	if !ok {
		fail(w, 400, "Неизвестный вид записи")
		return
	}
	iid, _ := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	res, _ := db.Exec(`DELETE FROM `+t+` WHERE id=? AND deal_id=?`, iid, d.ID)
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Запись не найдена")
		return
	}
	db.Exec(`UPDATE deals SET updated_at=?, edited=1 WHERE id=?`, nowS(), d.ID)
	if d.StudentID != nil {
		syncStudentPrice(*d.StudentID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- связь сделки со студентом ----------

func hDealLink(w http.ResponseWriter, r *http.Request, u *User) {
	d := dealFor(w, r)
	if d == nil {
		return
	}
	var in struct {
		StudentID *int64 `json:"student_id"`
		New       bool   `json:"new"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	switch {
	case in.New:
		id, err := studentFromDeal(d.ID, u.ID)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		writeJSON(w, map[string]any{"student_id": id})
		return
	case in.StudentID == nil || *in.StudentID == 0:
		db.Exec(`UPDATE deals SET student_id=NULL WHERE id=?`, d.ID) // связь не считается правкой сделки: повторный перенос её сохраняет
		if d.StudentID != nil {
			addHistory(*d.StudentID, u.ID, "Отвязан договор "+dealLabel(d))
			releaseStudentPrice(*d.StudentID)
		}
	default:
		if !studentExists(*in.StudentID) {
			fail(w, 400, "Студент не найден")
			return
		}
		linkDeal(d.ID, *in.StudentID, u.ID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func linkDeal(dealID, studentID, by int64) {
	var label string
	if d, err := loadDeal(dealID); err == nil {
		label = dealLabel(d)
		if d.StudentID != nil && *d.StudentID != studentID {
			addHistory(*d.StudentID, by, "Отвязан договор "+label)
			defer releaseStudentPrice(*d.StudentID)
		}
	}
	db.Exec(`UPDATE deals SET student_id=? WHERE id=?`, studentID, dealID)
	addHistory(studentID, by, "Привязан договор "+label)
	syncStudentPrice(studentID)
}

// studentFromDeal заводит студента по сделке: этап «Сбор документов», ответственный — по очереди.
func studentFromDeal(dealID, by int64) (int64, error) {
	d, err := loadDeal(dealID)
	if err != nil {
		return 0, err
	}
	if d.StudentID != nil && studentExists(*d.StudentID) {
		return *d.StudentID, nil
	}
	owner := pickOwner(StDocs)
	res, err := db.Exec(`INSERT INTO students(name,phone,stage_since,created_at,updated_at,collector_id) VALUES(?,?,?,?,?,?)`,
		d.Client, d.Phone, nowS(), nowS(), nowS(), owner)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	s, err := loadStudent(id)
	if err != nil {
		return 0, err
	}
	if err := moveTo(s, StDocs, 0, owner, by, "Добавлен из сделки "+dealLabel(d)+": этап «"+StageNames[StDocs]+"», ответственный "+userLabel(owner)); err != nil {
		return 0, err
	}
	db.Exec(`UPDATE deals SET student_id=? WHERE id=?`, id, dealID)
	syncStudentPrice(id)
	return id, nil
}

// syncStudentPrice: «сумма договора» в карточке студента = сумма действующих связанных сделок.
func syncStudentPrice(studentID int64) {
	l, err := loadDeals(`WHERE student_id=?`, studentID)
	if err != nil || len(l) == 0 {
		return
	}
	var sum int64
	for _, d := range l {
		if !d.Terminated() {
			sum += d.Amount
		}
	}
	db.Exec(`UPDATE students SET price=? WHERE id=?`, sum, studentID)
}

// fillPay ставит студентам статус оплаты и долг по их сделкам (только для директора).
func fillPay(list []*Student) {
	if len(list) == 0 {
		return
	}
	all, err := loadDeals(`WHERE student_id IS NOT NULL`)
	if err != nil {
		return
	}
	by := map[int64][]*Deal{}
	for _, d := range all {
		by[*d.StudentID] = append(by[*d.StudentID], d)
	}
	for _, s := range list {
		ds := by[s.ID]
		if len(ds) == 0 {
			continue
		}
		var amount, paid, left, ref int64
		for _, d := range ds {
			if d.Terminated() {
				ref += d.RefundTotal()
				continue
			}
			amount += d.Amount
			paid += d.Paid()
			left += d.Left()
		}
		s.Debt = left
		s.Paid = paid
		s.Pay = payStatus(amount, paid, 0)
		if amount == 0 && ref > 0 {
			s.Pay = PayRefund
		}
	}
}

func studentDeals(studentID int64) []*DealView {
	out := []*DealView{}
	l, err := loadDeals(`WHERE student_id=? ORDER BY date,id`, studentID)
	if err != nil {
		return out
	}
	names, today := studentNames(), todayS()
	for _, d := range l {
		out = append(out, viewOf(d, names, today))
	}
	return out
}

// releaseStudentPrice — после отвязки или удаления сделки. Сумма у студента бралась из сделок,
// поэтому, если сделок у него больше нет, она обнуляется, а не остаётся от чужого договора.
func releaseStudentPrice(studentID int64) {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM deals WHERE student_id=?`, studentID).Scan(&n)
	if n == 0 {
		db.Exec(`UPDATE students SET price=0 WHERE id=?`, studentID)
		return
	}
	syncStudentPrice(studentID)
}

// GET /api/deals/refused — кто отказался: договор расторгнут возвратом. Для колонки «Отказались (возврат)»
// на доске «Студенты» (директор и администратор: там суммы). Студент — если договор связан с карточкой.
func hDealsRefused(w http.ResponseWriter, r *http.Request, u *User) {
	all, err := loadDeals(`ORDER BY date DESC, id DESC`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	names := studentNames()
	type row struct {
		DealID    int64  `json:"deal_id"`
		StudentID *int64 `json:"student_id"`
		Name      string `json:"name"`
		Program   string `json:"program"`
		Refund    int64  `json:"refund"`
		Date      string `json:"date"` // последний возврат
		Reason    string `json:"reason"`
		Archived  bool   `json:"archived"`
	}
	out := []row{}
	for _, d := range all {
		if !d.Terminated() {
			continue
		}
		x := row{DealID: d.ID, Name: d.Client, Program: d.Program, Refund: d.RefundTotal()}
		for _, rf := range d.Refunds {
			if rf.Date >= x.Date {
				x.Date, x.Reason = rf.Date, rf.Reason
			}
		}
		if d.StudentID != nil {
			if s, ok := names[*d.StudentID]; ok {
				x.StudentID, x.Name, x.Archived = d.StudentID, s.name, s.archived
			}
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	writeJSON(w, out)
}

// archivedDealIDs: сделки отделов в архиве — по отделу сделки, по продажнику из такого отдела или по его имени в сделке.
func archivedDealIDs() map[int64]bool {
	out := map[int64]bool{}
	rows, err := db.Query(`SELECT d.id FROM deals d WHERE
		d.dept_id IN (SELECT id FROM sp_depts WHERE archived=1)
		OR d.staff_id IN (SELECT s.id FROM sp_staff s JOIN sp_depts p ON p.id=s.dept_id WHERE p.archived=1)
		OR (d.staff_id IS NULL AND d.manager<>'' AND d.manager IN (SELECT s.name FROM sp_staff s JOIN sp_depts p ON p.id=s.dept_id WHERE p.archived=1))`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}
