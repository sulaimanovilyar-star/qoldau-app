package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// Перенос зарплаты продажников из Бугмашины: отделы, сотрудники и их правила бонуса, ведомость
// (periods → entries → items, выплаты бонуса, оклада и доплаты), выплаты недель (weeklyPayouts),
// закрытые месяцы, ручные недели (weekMonthOverrides), снимки месяцев (snapshots), а также
// продажник и отдел у уже перенесённых сделок. Файл — та же выгрузка app_state. Без commit=1
// только показывает, что будет сделано. Запись — одной транзакцией; повтор не создаёт дублей
// (у всего есть ext_id) и не трогает то, что уже поменяли в Qoldau.

type bmRule struct {
	PersonalPct *jnum `json:"personalPct"`
	DeptPct     jnum  `json:"departmentPct"`
	PlanTier    *struct {
		Enabled jbool  `json:"enabled"`
		Base    jstr   `json:"base"`
		Tiers   []bmTr `json:"tiers"`
	} `json:"planTier"`
	WeeklyTier *struct {
		Enabled jbool `json:"enabled"`
		LowPct  jnum  `json:"lowPct"`
		HighPct jnum  `json:"highPct"`
		MinHigh jnum  `json:"minSalesForHigh"`
		BigThr  jnum  `json:"bigCheckThreshold"`
		BigBon  jnum  `json:"bigCheckBonus"`
	} `json:"weeklyTier"`
}

type bmTr struct {
	UpTo jnum `json:"upTo"`
	Pct  jnum `json:"pct"`
}

type bmEmp struct {
	ID         jstr    `json:"id"`
	Name       jstr    `json:"name"`
	Position   jstr    `json:"position"`
	Salary     jnum    `json:"salary"`
	HireDate   jstr    `json:"hireDate"`
	SalaryFrom jstr    `json:"salaryFrom"`
	DeptID     jstr    `json:"departmentId"`
	Rule       *bmRule `json:"bonusRule"`
	Archived   jstr    `json:"archivedFrom"`
}

type bmDept struct {
	ID    jstr `json:"id"`
	Name  jstr `json:"name"`
	Plan  jnum `json:"planMonthly"`
	Color jstr `json:"color"`
	Kind  jstr `json:"kind"`
}

type bmPayout struct {
	PaidAt jnum `json:"paidAt"`
	PaidBy jstr `json:"paidBy"`
	Amount jnum `json:"amount"`
}

type bmItem struct {
	ID     jstr `json:"id"`
	Date   jstr `json:"date"`
	Kind   jstr `json:"kind"`
	Amount jnum `json:"amount"`
	Note   jstr `json:"note"`
}

type bmEntry struct {
	EmployeeID  jstr        `json:"employeeId"`
	Bonus       jnum        `json:"bonus"`
	Deduction   jnum        `json:"deduction"`
	Items       []bmItem    `json:"items"`
	Status      jstr        `json:"status"`
	MonthPayout *bmPayout   `json:"monthPayout"`
	SalaryPay   *bmPayout   `json:"salaryPayout"`
	TopUps      []bmPayout  `json:"topUps"`
	Note        jstr        `json:"note"`
	Attachments []anyAttach `json:"attachments"`
}

type anyAttach struct {
	Name jstr `json:"name"`
}

type bmPeriod struct {
	ID      jstr      `json:"id"`
	Entries []bmEntry `json:"entries"`
}

type bmOv struct {
	Month jstr `json:"payrollMonth"`
	Num   jnum `json:"weekNumber"`
	Note  jstr `json:"note"`
	SetBy jstr `json:"setBy"`
	SetAt jnum `json:"setAt"`
}

type bmSnap struct {
	Employees []bmEmp  `json:"employees"`
	Depts     []bmDept `json:"departments"`
}

type bmSaleLink struct {
	ID         jstr `json:"id"`
	EmployeeID jstr `json:"employeeId"`
	DeptID     jstr `json:"departmentId"`
}

type bmAdvLink struct {
	ID         jstr `json:"id"`
	EmployeeID jstr `json:"employeeId"`
	EntryItem  jstr `json:"entryItemId"`
}

// spBugState — нужная часть выгрузки.
type spBugState struct {
	Depts     []bmDept
	Emps      []bmEmp
	Periods   []bmPeriod
	Weekly    map[string]bmPayout
	Closed    []string
	Ov        map[string]bmOv
	Snaps     map[string]bmSnap
	Sales     []bmSaleLink
	Advances  []bmAdvLink
	HasPayrol bool
}

func decodeInto(m map[string]any, key string, v any) {
	if x, ok := m[key]; ok && x != nil {
		b, _ := json.Marshal(x)
		json.Unmarshal(b, v)
	}
}

func parseSpState(data []byte) (*spBugState, error) {
	m, err := bmState(data)
	if err != nil {
		return nil, err
	}
	s := &spBugState{Weekly: map[string]bmPayout{}, Ov: map[string]bmOv{}, Snaps: map[string]bmSnap{}}
	decodeInto(m, "departments", &s.Depts)
	decodeInto(m, "employees", &s.Emps)
	decodeInto(m, "periods", &s.Periods)
	decodeInto(m, "weeklyPayouts", &s.Weekly)
	decodeInto(m, "closedPeriods", &s.Closed)
	decodeInto(m, "weekMonthOverrides", &s.Ov)
	decodeInto(m, "snapshots", &s.Snaps)
	decodeInto(m, "sales", &s.Sales)
	decodeInto(m, "advanceRequests", &s.Advances)
	s.HasPayrol = len(s.Emps) > 0 || len(s.Periods) > 0
	return s, nil
}

var reRop = regexp.MustCompile(`(^|\s)роп(\s|$)`)

// bmDeptKind — тип отдела как в Бугмашине: явный kind, иначе по названию.
func bmDeptKind(d bmDept) string {
	if k := string(d.Kind); k == "sales" || k == "center" || k == "language" || k == "other" {
		return k
	}
	n := strings.ToLower(strings.TrimSpace(string(d.Name)))
	switch {
	case n != "" && !strings.Contains(n, "продаж") && (strings.Contains(n, "центр") || strings.Contains(n, "center")):
		return "center"
	case strings.Contains(n, "язык") || strings.Contains(n, "language") || strings.Contains(n, "англ") || strings.Contains(n, "китай"):
		return "language"
	case strings.Contains(n, "продаж") || strings.Contains(n, "sales") || strings.Contains(n, "отдел"):
		return "sales"
	}
	return "other"
}

// bmStaffKind — вид бонуса: ЦЕНТР по отделу, РОП и учитель по должности, остальные — менеджер (как в Бугмашине).
func bmStaffKind(e bmEmp, deptKind string) string {
	p := strings.ToLower(string(e.Position))
	switch {
	case deptKind == "center":
		return "center"
	case strings.Contains(p, "руководитель") && strings.Contains(p, "продаж") || reRop.MatchString(p):
		return "rop"
	case strings.Contains(p, "учитель") || strings.Contains(p, "преподават"):
		return "teacher"
	}
	return "manager"
}

// spSkipSpecialIDs — сотрудник, которому Бугмашина по id, вписанному в код, не начисляла бонус
// за 4+6/6+6 и сделки «без комиссии». Id хранится хешем SHA-256, чтобы в открытом коде не было имени.
var spSkipSpecialIDs = map[string]bool{"b6b63cf934b3bef54e2a22489800106075ac3a7ff73a59aa2e4ab07cd296c5a4": true}

func spSkipSpecialID(id string) bool {
	h := sha256.Sum256([]byte(id))
	return spSkipSpecialIDs[hex.EncodeToString(h[:])]
}

// bmRuleOf — правило так, как его на деле считала Бугмашина. Что она хранила, но не применяла, —
// в предупреждения (цифры при переносе не меняются).
func bmRuleOf(e bmEmp, kind string, warn func(string)) SpRule {
	r := defaultRule(kind)
	name := string(e.Name)
	if spSkipSpecialID(string(e.ID)) {
		r.SkipSpecial = true // в Бугмашине это исключение было вписано в код по id
	}
	br := e.Rule
	if br == nil {
		return r
	}
	weeklyOn := br.WeeklyTier != nil && bool(br.WeeklyTier.Enabled)
	pp := 0.0
	if br.PersonalPct != nil {
		pp = float64(*br.PersonalPct)
	}
	r.Weekly = pp > 0 || weeklyOn
	if kind == "manager" {
		if pp > 0 && pp != 10 {
			warn(name + ": в Бугмашине личный % = " + trimFloat(pp) + ", но недели она считала по 10/15%. Перенесено 10/15% — поправьте в карточке, если нужно")
		}
		if weeklyOn {
			warn(name + ": в Бугмашине были свои недельные ступени, но она их не применяла (считала 10/15% и 200 000 ₸). Перенесено как считалось — поправьте в карточке, если нужно")
		}
	}
	r.DeptPct = float64(br.DeptPct)
	if pt := br.PlanTier; pt != nil && bool(pt.Enabled) && len(pt.Tiers) > 0 {
		p := &SpPlan{Base: "department"}
		if pt.Base == "personal" {
			p.Base = "personal"
		}
		for _, t := range pt.Tiers {
			up := float64(t.UpTo)
			if up <= 0 || up >= 1e9 || math.IsInf(up, 0) {
				up = 0
			}
			p.Tiers = append(p.Tiers, SpTier{UpTo: up, Pct: float64(t.Pct)})
		}
		r.Plan = p
	}
	return r
}

func trimFloat(f float64) string {
	s := strings.TrimRight(strings.TrimRight(jsonNum(f), "0"), ".")
	if s == "" {
		return "0"
	}
	return s
}

func jsonNum(f float64) string { b, _ := json.Marshal(f); return string(b) }

type spImportRep struct {
	Depts        int      `json:"depts"`
	Staff        int      `json:"staff"`
	StaffNew     int      `json:"staff_new"`
	StaffKept    int      `json:"staff_kept"` // уже меняли в Qoldau — не трогаем
	Linked       []string `json:"linked"`     // привязаны к учёткам Qoldau
	Unlinked     []string `json:"unlinked"`   // учётка не найдена или ФИО неоднозначно
	Months       int      `json:"months"`
	Entries      int      `json:"entries"`
	Items        int      `json:"items"`
	ItemsNew     int      `json:"items_new"`
	Payouts      int      `json:"payouts"`
	PayoutsNew   int      `json:"payouts_new"`
	Weeks        int      `json:"weeks"`
	WeeksNew     int      `json:"weeks_new"`
	Closed       []string `json:"closed"`
	Overrides    int      `json:"overrides"`
	Snapshots    int      `json:"snapshots"`
	DealsSeller  int      `json:"deals_seller"` // сделкам будет указан продажник
	DealsMissing int      `json:"deals_missing"`
	AdvLinked    int      `json:"adv_linked"`
	Problems     []string `json:"problems"`
	Done         bool     `json:"done"`
}

func hSalesPayImport(w http.ResponseWriter, r *http.Request, u *User) {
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
	s, err := parseSpState(data)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if !s.HasPayrol {
		fail(w, 400, "В файле нет сотрудников и ведомости (employees, periods)")
		return
	}
	commit := r.FormValue("commit") == "1"
	rep, closed, err := spImport(s, commit, u)
	if err != nil {
		fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
		return
	}
	if commit {
		// закрытые месяцы замораживаются уже с перенесёнными данными
		for _, m := range closed {
			spFreeze(m, "перенос из Бугмашины")
		}
		rep.Done = true
	}
	writeJSON(w, rep)
}

func spImport(s *spBugState, commit bool, u *User) (*spImportRep, []string, error) {
	rep := &spImportRep{Linked: []string{}, Unlinked: []string{}, Closed: []string{}, Problems: []string{}}
	seenWarn := map[string]bool{}
	warn := func(m string) {
		if !seenWarn[m] {
			seenWarn[m] = true
			rep.Problems = append(rep.Problems, m)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	ts := nowS()

	// ---- отделы ----
	deptByExt := map[string]int64{}
	deptKind := map[string]string{}
	if rows, err := tx.Query(`SELECT id,ext_id FROM sp_depts WHERE ext_id<>''`); err == nil {
		for rows.Next() {
			var id int64
			var e string
			rows.Scan(&id, &e)
			deptByExt[e] = id
		}
		rows.Close()
	}
	allDepts := append([]bmDept(nil), s.Depts...)
	for _, sn := range s.Snaps {
		allDepts = append(allDepts, sn.Depts...)
	}
	seenDept := map[string]bool{}
	for _, d := range allDepts {
		ext := string(d.ID)
		if ext == "" || seenDept[ext] {
			continue
		}
		seenDept[ext] = true
		deptKind[ext] = bmDeptKind(d)
		if normalizeProgram(string(d.Name)) != "" {
			continue // в старых данных Бугмашины программы иногда записаны как отделы
		}
		rep.Depts++
		if _, ok := deptByExt[ext]; ok {
			continue // отдел уже есть: его мог поменять директор
		}
		res, err := tx.Exec(`INSERT INTO sp_depts(ext_id,name,kind,plan,color,created_at) VALUES(?,?,?,?,?,?)`, ext, trunc(string(d.Name), 200), deptKind[ext], d.Plan.money(), trunc(string(d.Color), 20), ts)
		if err != nil {
			return nil, nil, err
		}
		deptByExt[ext], _ = res.LastInsertId()
	}

	// ---- сотрудники ----
	type exStaff struct {
		id     int64
		edited bool
		user   sql.NullInt64
	}
	ex := map[string]exStaff{}
	if rows, err := tx.Query(`SELECT id,ext_id,edited,user_id FROM sp_staff WHERE ext_id<>''`); err == nil {
		for rows.Next() {
			var e exStaff
			var k string
			var ed int
			rows.Scan(&e.id, &k, &ed, &e.user)
			e.edited = ed == 1
			ex[k] = e
		}
		rows.Close()
	}
	users := map[string][]int64{}
	if rows, err := tx.Query(`SELECT id,name FROM users WHERE deleted=0 AND role<>'pending'`); err == nil {
		for rows.Next() {
			var id int64
			var n string
			rows.Scan(&id, &n)
			users[normName(n)] = append(users[normName(n)], id)
		}
		rows.Close()
	}
	takenUser := map[int64]bool{}
	if rows, err := tx.Query(`SELECT user_id FROM sp_staff WHERE user_id IS NOT NULL`); err == nil {
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			takenUser[id] = true
		}
		rows.Close()
	}
	// карточки, заведённые из учёток продажников (без ext_id): сотрудник Бугмашины с тем же именем
	// подхватывает такую карточку, а не создаёт вторую
	adopt := map[int64]exStaff{}
	if rows, err := tx.Query(`SELECT id,edited,user_id FROM sp_staff WHERE ext_id='' AND user_id IS NOT NULL`); err == nil {
		for rows.Next() {
			var e exStaff
			var ed int
			rows.Scan(&e.id, &ed, &e.user)
			e.edited = ed == 1
			adopt[e.user.Int64] = e
		}
		rows.Close()
	}
	// сотрудники из общего списка и из снимков (уволенные остаются только в снимках)
	emps := append([]bmEmp(nil), s.Emps...)
	months := keysOfSnap(s.Snaps)
	for _, m := range months {
		emps = append(emps, s.Snaps[m].Employees...)
	}
	staffByExt := map[string]int64{}
	empInfo := map[string]bmEmp{}
	for _, e := range emps {
		ext := string(e.ID)
		if ext == "" || staffByExt[ext] != 0 || strings.TrimSpace(string(e.Name)) == "" {
			continue
		}
		empInfo[ext] = e
		dk := deptKind[string(e.DeptID)]
		kind := bmStaffKind(e, dk)
		rule := bmRuleOf(e, kind, warn)
		rb, _ := json.Marshal(rule)
		var dept any
		if id, ok := deptByExt[string(e.DeptID)]; ok {
			dept = id
		}
		archived := string(e.Archived)
		if !spMonthOK(archived) {
			archived = ""
		}
		hire, from := dayOf(e.HireDate), dayOf(e.SalaryFrom)
		rep.Staff++
		cur, ok := ex[ext]
		if l := users[normName(string(e.Name))]; !ok && len(l) == 1 {
			if a, has := adopt[l[0]]; has {
				if _, err := tx.Exec(`UPDATE sp_staff SET ext_id=? WHERE id=?`, ext, a.id); err != nil {
					return nil, nil, err
				}
				delete(adopt, l[0])
				cur, ok = a, true
			}
		}
		var uid any
		if ok && cur.user.Valid {
			uid = cur.user.Int64
		} else if l := users[normName(string(e.Name))]; len(l) == 1 && !takenUser[l[0]] {
			uid = l[0]
			takenUser[l[0]] = true
		}
		if uid != nil {
			rep.Linked = append(rep.Linked, string(e.Name))
		} else {
			rep.Unlinked = append(rep.Unlinked, string(e.Name))
		}
		switch {
		case ok && cur.edited:
			rep.StaffKept++
			staffByExt[ext] = cur.id
			continue
		case ok:
			if _, err := tx.Exec(`UPDATE sp_staff SET name=?,position=?,kind=?,dept_id=?,salary=?,hire_date=?,salary_from=?,archived_from=?,rule=?,user_id=?,updated_at=? WHERE id=?`,
				trunc(string(e.Name), 200), trunc(string(e.Position), 200), kind, dept, e.Salary.money(), hire, from, archived, string(rb), uid, ts, cur.id); err != nil {
				return nil, nil, err
			}
			staffByExt[ext] = cur.id
		default:
			rep.StaffNew++
			res, err := tx.Exec(`INSERT INTO sp_staff(ext_id,user_id,name,position,kind,dept_id,salary,hire_date,salary_from,archived_from,rule,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				ext, uid, trunc(string(e.Name), 200), trunc(string(e.Position), 200), kind, dept, e.Salary.money(), hire, from, archived, string(rb), ts, ts)
			if err != nil {
				return nil, nil, err
			}
			staffByExt[ext], _ = res.LastInsertId()
		}
	}
	sort.Strings(rep.Linked)
	sort.Strings(rep.Unlinked)
	staffOf := func(ext string) int64 { return staffByExt[ext] }

	// ---- ручные недели ----
	ov := map[string]spOv{}
	if rows, err := tx.Query(`SELECT week,month FROM sp_weeks`); err == nil {
		for rows.Next() {
			var k, m string
			rows.Scan(&k, &m)
			ov[k] = spOv{Month: m}
		}
		rows.Close()
	}
	for k, o := range s.Ov {
		if weekKeyOfDay(k) != k || !spMonthOK(string(o.Month)) {
			continue
		}
		rep.Overrides++
		if _, have := ov[k]; have {
			continue
		}
		ov[k] = spOv{Month: string(o.Month)}
		if _, err := tx.Exec(`INSERT INTO sp_weeks(week,month,num,note,set_by,set_at) VALUES(?,?,?,?,?,?) ON CONFLICT(week) DO NOTHING`,
			k, string(o.Month), int(o.Num), trunc(string(o.Note), 300), trunc(string(o.SetBy), 100), msTime(o.SetAt)); err != nil {
			return nil, nil, err
		}
	}

	// ---- авансы: какие записи ведомости — это выплаченные заявки (они уже в разделе «Аванс») ----
	advItem := map[string]string{} // id записи ведомости → id заявки
	haveAdv := map[string]bool{}
	if rows, err := tx.Query(`SELECT ext_id FROM advances WHERE ext_id<>''`); err == nil {
		for rows.Next() {
			var k string
			rows.Scan(&k)
			haveAdv[k] = true
		}
		rows.Close()
	}
	for _, a := range s.Advances {
		if a.EntryItem != "" {
			advItem[string(a.EntryItem)] = string(a.ID)
		}
		if haveAdv[string(a.ID)] && a.EmployeeID != "" {
			rep.AdvLinked++
			if _, err := tx.Exec(`UPDATE advances SET emp_ext=? WHERE ext_id=? AND emp_ext=''`, string(a.EmployeeID), string(a.ID)); err != nil {
				return nil, nil, err
			}
		}
	}
	advMissing := 0

	// ---- ведомость ----
	haveExt := func(table, ext string) bool {
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE ext_id=?`, ext).Scan(&n)
		return n > 0
	}
	addPayout := func(ext string, staff int64, month, kind string, p *bmPayout) error {
		if p == nil || p.PaidAt <= 0 && p.Amount == 0 {
			return nil
		}
		rep.Payouts++
		if haveExt("sp_payouts", ext) {
			return nil
		}
		rep.PayoutsNew++
		_, err := tx.Exec(`INSERT INTO sp_payouts(ext_id,staff_id,month,kind,amount,paid_at,paid_by) VALUES(?,?,?,?,?,?,?)`, ext, staff, month, kind, p.Amount.money(), firstNonEmpty(msTime(p.PaidAt), ts), trunc(string(p.PaidBy), 100))
		return err
	}
	attach := 0
	unknownEmp := map[string]bool{}
	monthSet := map[string]bool{}
	for _, p := range s.Periods {
		month := string(p.ID)
		if !spMonthOK(month) {
			continue
		}
		for _, e := range p.Entries {
			staff := staffOf(string(e.EmployeeID))
			if staff == 0 {
				unknownEmp[string(e.EmployeeID)] = true
				continue
			}
			monthSet[month] = true
			rep.Entries++
			attach += len(e.Attachments)
			st := string(e.Status)
			if SpStatusNames[st] == "" {
				st = "draft"
			}
			if _, err := tx.Exec(`INSERT INTO sp_entries(staff_id,month,status,bonus,deduction,note,updated_at) VALUES(?,?,?,?,?,?,?)
				ON CONFLICT(staff_id,month) DO UPDATE SET status=excluded.status,bonus=excluded.bonus,deduction=excluded.deduction,note=excluded.note,updated_at=excluded.updated_at WHERE sp_entries.edited=0`,
				staff, month, st, e.Bonus.money(), e.Deduction.money(), trunc(string(e.Note), 1000), ts); err != nil {
				return nil, nil, err
			}
			for _, it := range e.Items {
				kind := string(it.Kind)
				if SpItemNames[kind] == "" || it.Amount.money() == 0 {
					continue
				}
				if kind == "advance" {
					if req, ok := advItem[string(it.ID)]; ok {
						if !haveAdv[req] {
							advMissing++
						}
						continue // эта выплата аванса берётся из раздела «Аванс»
					}
				}
				rep.Items++
				ext := month + "/" + string(e.EmployeeID) + "/" + string(it.ID)
				if it.ID == "" || haveExt("sp_items", ext) {
					continue
				}
				rep.ItemsNew++
				amt := it.Amount.money()
				if amt < 0 { // отрицательный бонус в старых данных — это удержание
					amt = -amt
					if kind == "bonus" || kind == "earning" {
						kind = "deduction"
					}
				}
				day := dayOf(it.Date)
				if _, err := tx.Exec(`INSERT INTO sp_items(ext_id,staff_id,month,kind,amount,date,note,created_at) VALUES(?,?,?,?,?,?,?,?)`,
					ext, staff, month, kind, amt, day, trunc(string(it.Note), 300), ts); err != nil {
					return nil, nil, err
				}
			}
			base := month + "/" + string(e.EmployeeID) + "/"
			if st == "paid" { // в Бугмашине выплата бонуса считалась только при статусе «Проведён»
				if err := addPayout(base+"bonus", staff, month, "bonus", e.MonthPayout); err != nil {
					return nil, nil, err
				}
			}
			if err := addPayout(base+"salary", staff, month, "salary", e.SalaryPay); err != nil {
				return nil, nil, err
			}
			for i := range e.TopUps {
				if err := addPayout(base+"topup/"+itoa(i), staff, month, "topup", &e.TopUps[i]); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	rep.Months = len(monthSet)

	// ---- выплаты недель ----
	for k, p := range s.Weekly {
		i := strings.LastIndex(k, "__")
		if i <= 0 {
			continue
		}
		emp, week := k[:i], k[i+2:]
		staff := staffOf(emp)
		if staff == 0 || weekKeyOfDay(week) != week {
			unknownEmp[emp] = staff == 0 || unknownEmp[emp]
			continue
		}
		rep.Weeks++
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM sp_payouts WHERE staff_id=? AND kind='week' AND week=?`, staff, week).Scan(&n)
		if n > 0 {
			continue
		}
		rep.WeeksNew++
		// сумма не записана в Бугмашине: выплаченным считается весь бонус недели (amount = NULL)
		if _, err := tx.Exec(`INSERT INTO sp_payouts(ext_id,staff_id,month,kind,week,amount,paid_at,paid_by) VALUES(?,?,?,'week',?,NULL,?,?) ON CONFLICT DO NOTHING`,
			"w/"+k, staff, payMonthOf(week, ov), week, firstNonEmpty(msTime(p.PaidAt), ts), trunc(string(p.PaidBy), 100)); err != nil {
			return nil, nil, err
		}
	}

	// ---- снимки месяцев ----
	for _, m := range months {
		if !spMonthOK(m) {
			continue
		}
		sn := s.Snaps[m]
		rep.Snapshots++
		var staff []*SpStaff
		for _, e := range sn.Employees {
			id := staffOf(string(e.ID))
			if id == 0 {
				continue
			}
			dk := deptKind[string(e.DeptID)]
			kind := bmStaffKind(e, dk)
			x := &SpStaff{ID: id, ExtID: string(e.ID), Name: trunc(string(e.Name), 200), Position: trunc(string(e.Position), 200), Kind: kind,
				Salary: e.Salary.money(), HireDate: dayOf(e.HireDate), SalaryFrom: dayOf(e.SalaryFrom), Rule: bmRuleOf(e, kind, func(string) {})}
			if spMonthOK(string(e.Archived)) {
				x.ArchivedFrom = string(e.Archived)
			}
			if d, ok := deptByExt[string(e.DeptID)]; ok {
				x.DeptID = &d
			}
			staff = append(staff, x)
		}
		var depts []*SpDept
		for _, d := range sn.Depts {
			if id, ok := deptByExt[string(d.ID)]; ok {
				depts = append(depts, &SpDept{ID: id, ExtID: string(d.ID), Name: trunc(string(d.Name), 200), Kind: bmDeptKind(d), Plan: d.Plan.money(), Color: string(d.Color)})
			}
		}
		a, _ := json.Marshal(staff)
		b, _ := json.Marshal(depts)
		if _, err := tx.Exec(`INSERT INTO sp_snap(month,staff,depts,source,created_at) VALUES(?,?,?,'bugmashina',?) ON CONFLICT(month) DO NOTHING`, m, string(a), string(b), ts); err != nil {
			return nil, nil, err
		}
	}

	// ---- продажник и отдел у перенесённых сделок (только где ещё не указаны) ----
	dealByExt := map[string]int64{}
	if rows, err := tx.Query(`SELECT id,ext_id FROM deals WHERE ext_id<>''`); err == nil {
		for rows.Next() {
			var id int64
			var k string
			rows.Scan(&id, &k)
			dealByExt[k] = id
		}
		rows.Close()
	}
	for _, sl := range s.Sales {
		id, ok := dealByExt[string(sl.ID)]
		if !ok {
			if sl.ID != "" {
				rep.DealsMissing++
			}
			continue
		}
		staff := staffOf(string(sl.EmployeeID))
		dept, hasDept := deptByExt[string(sl.DeptID)]
		if staff != 0 {
			res, err := tx.Exec(`UPDATE deals SET staff_id=? WHERE id=? AND staff_id IS NULL`, staff, id)
			if err != nil {
				return nil, nil, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				rep.DealsSeller++
			}
		}
		if hasDept {
			if _, err := tx.Exec(`UPDATE deals SET dept_id=? WHERE id=? AND dept_id IS NULL`, dept, id); err != nil {
				return nil, nil, err
			}
		}
	}

	// ---- закрытые месяцы ----
	closed := []string{}
	for _, m := range s.Closed {
		if spMonthOK(m) {
			rep.Closed = append(rep.Closed, m)
			var n int
			tx.QueryRow(`SELECT COUNT(*) FROM sp_closed WHERE month=?`, m).Scan(&n)
			if n == 0 {
				closed = append(closed, m)
			}
		}
	}
	sort.Strings(rep.Closed)

	if len(unknownEmp) > 0 {
		warn("Записи ведомости или выплаты недель сотрудников, которых нет в списке сотрудников Бугмашины (пропущены): " + itoa(len(unknownEmp)))
	}
	if attach > 0 {
		warn("Файлы, прикреплённые к ведомости в Бугмашине, не переносятся (их в выгрузке нет): " + itoa(attach))
	}
	if advMissing > 0 {
		warn("Выплаченные авансы из заявок, которых ещё нет в разделе «Аванс»: " + itoa(advMissing) + ". Сначала перенесите авансы («Аванс» → «Перенести из Бугмашины»), потом повторите этот перенос")
	}
	if rep.DealsMissing > 0 {
		warn("Сделок из файла ещё нет в «Продажах»: " + itoa(rep.DealsMissing) + ". Сначала перенесите сделки, потом повторите этот перенос — иначе бонусы с них не посчитаются")
	}
	if len(rep.Unlinked) > 0 {
		warn("Сотрудники без учётки Qoldau попадут в зарплату, но войти и увидеть её не смогут. Привязать учётку — «Зарплата продаж» → «Сотрудники»")
	}
	if !commit {
		return rep, nil, nil // предпросмотр: транзакция откатывается, ничего не записано
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	_ = u
	return rep, closed, nil
}

func keysOfSnap(m map[string]bmSnap) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
