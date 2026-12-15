package main

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Раздел «Расходы» (перенос из Бугмашины): затраты компании по категориям.
// Видит и меняет только директор (маршруты d(...) в main.go).

type Expense struct {
	ID         int64       `json:"id"`
	ExtID      string      `json:"ext_id"`
	Date       string      `json:"date"`
	Period     string      `json:"period"`
	Category   string      `json:"category"` // как записали: «Аренда офиса», «Таргет» …
	Group      string      `json:"group"`    // общая группа для итогов: «Аренда», «Маркетинг» …
	Item       string      `json:"item"`     // что купили
	Amount     int64       `json:"amount"`
	Vendor     string      `json:"vendor"` // получатель
	Department string      `json:"department"`
	Note       string      `json:"note"`
	Account    string      `json:"account"` // откуда заплатили: cash, kaspi, bank или пусто
	CreatedAt  string      `json:"created_at"`
	UpdatedAt  string      `json:"updated_at"`
	Receipts   []attachRef `json:"receipts"` // чек: фото или PDF (обязателен для нового расхода)
}

// Группы расходов — как в Бугмашине (finance-director.ts). Запись не меняется, группа только для итогов.
var ExpenseGroups = []string{
	"Университеты/обучение", "Общежитие", "Партнёры", "Возвраты клиентам", "Зарплата", "Бонусы/комиссии",
	"Маркетинг", "Аренда", "Документы/переводы/нотариус", "Билеты/логистика/трансфер", "IT/сервисы",
	"Налоги", "Банковские комиссии", "Представительские", "Прочее",
}

const otherGroup = "Прочее"
const otherWarnPct = 5 // если «Прочее» больше 5% — стоит разнести по группам

var expenseRules = []struct {
	re  *regexp.Regexp
	grp string
}{
	{regexp.MustCompile(`(?i)универ|обучен|tuition|вуз|колледж`), "Университеты/обучение"},
	{regexp.MustCompile(`(?i)общежит|dorm|прожив`), "Общежитие"},
	{regexp.MustCompile(`(?i)партн[её]р|агент|подрядчик`), "Партнёры"},
	{regexp.MustCompile(`(?i)возврат`), "Возвраты клиентам"},
	{regexp.MustCompile(`(?i)зарплат|оклад|аванс|фот`), "Зарплата"},
	{regexp.MustCompile(`(?i)бонус|комисси.*менедж|преми`), "Бонусы/комиссии"},
	{regexp.MustCompile(`(?i)реклам|маркет|таргет|smm|instagram|tiktok|продвиж`), "Маркетинг"},
	{regexp.MustCompile(`(?i)аренд|коммунал`), "Аренда"},
	{regexp.MustCompile(`(?i)документ|перевод|нотари|апостил|легализ`), "Документы/переводы/нотариус"},
	{regexp.MustCompile(`(?i)билет|логист|трансфер|такси|транспорт|командиров|авиа|перел[её]т`), "Билеты/логистика/трансфер"},
	{regexp.MustCompile(`(?i)\bit\b|сервис|по /|софт|связь|интернет|хостинг|подписк`), "IT/сервисы"},
	{regexp.MustCompile(`(?i)налог|кпн|ндс|ипн|соц`), "Налоги"},
	{regexp.MustCompile(`(?i)банк|эквайр|kaspi`), "Банковские комиссии"},
	{regexp.MustCompile(`(?i)представит|подар|угощ|кофе|встреч`), "Представительские"},
}

// expenseGroup — группа для категории расхода (как normalizeExpenseCategory в Бугмашине).
func expenseGroup(raw string) string {
	c := strings.TrimSpace(raw)
	if c == "" {
		return otherGroup
	}
	for _, g := range ExpenseGroups {
		if strings.EqualFold(g, c) {
			return g
		}
	}
	for _, r := range expenseRules {
		if r.re.MatchString(c) {
			return r.grp
		}
	}
	return otherGroup
}

const expenseCols = `id,ext_id,date,period,category,item,amount,vendor,department,note,account,created_at,updated_at`

func loadExpenses(where string, args ...any) ([]*Expense, error) {
	rows, err := db.Query(`SELECT `+expenseCols+` FROM expenses `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Expense{}
	for rows.Next() {
		e := &Expense{}
		if err := rows.Scan(&e.ID, &e.ExtID, &e.Date, &e.Period, &e.Category, &e.Item, &e.Amount, &e.Vendor, &e.Department, &e.Note, &e.Account, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		e.Group = expenseGroup(e.Category)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	byID := map[int64]*Expense{}
	for _, e := range out {
		e.Receipts = []attachRef{}
		byID[e.ID] = e
	}
	if ar, err := db.Query(`SELECT owner_id,id,orig_name,size,mime FROM attachments WHERE owner_kind='expense' ORDER BY id`); err == nil {
		for ar.Next() {
			var eid int64
			var a attachRef
			var mt string
			ar.Scan(&eid, &a.ID, &a.Name, &a.Size, &mt)
			a.Kind = docKind(mt)
			if e := byID[eid]; e != nil {
				e.Receipts = append(e.Receipts, a)
			}
		}
		ar.Close()
	}
	return out, nil
}

type groupSum struct {
	Group string `json:"group"`
	Sum   int64  `json:"sum"`
	Pct   int    `json:"pct"`
	Count int    `json:"count"`
}

func groupTotals(list []*Expense) ([]groupSum, int64) {
	by := map[string]*groupSum{}
	var total int64
	for _, e := range list {
		g := by[e.Group]
		if g == nil {
			g = &groupSum{Group: e.Group}
			by[e.Group] = g
		}
		g.Sum += e.Amount
		g.Count++
		total += e.Amount
	}
	out := []groupSum{}
	for _, g := range by {
		if total != 0 {
			g.Pct = int(g.Sum * 100 / total)
		}
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Sum > out[j].Sum || out[i].Sum == out[j].Sum && out[i].Group < out[j].Group
	})
	return out, total
}

// prevMonth: «2026-01» → «2025-12».
func prevMonth(m string) string {
	t, ok := parseDay(m + "-01")
	if !ok {
		return ""
	}
	return t.AddDate(0, -1, 0).Format("2006-01")
}

func hExpenses(w http.ResponseWriter, r *http.Request, u *User) {
	all, err := loadExpenses(`ORDER BY date DESC, id DESC`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	q := r.URL.Query()
	mode, month, from, to := q.Get("mode"), q.Get("month"), q.Get("from"), q.Get("to")
	if mode != "all" && mode != "range" {
		mode = "month"
	}
	if !validDay(month + "-01") {
		month = now().Format("2006-01")
	}
	search := normName(q.Get("q"))
	group, dept, noDate, acc := q.Get("group"), q.Get("dept"), q.Get("nodate") == "1", q.Get("acc")
	minA, _ := strconv.ParseInt(q.Get("min"), 10, 64)
	maxA, _ := strconv.ParseInt(q.Get("max"), 10, 64)

	months := map[string]int64{}
	depts, cats := map[string]bool{}, map[string]bool{}
	undated := 0
	var prevTotal int64
	prev := prevMonth(month)
	rows := []*Expense{}
	for _, e := range all {
		months[e.Period] += e.Amount
		if e.Department != "" {
			depts[e.Department] = true
		}
		if e.Category != "" {
			cats[e.Category] = true
		}
		if !validDay(e.Date) {
			undated++
		}
		if e.Period == prev {
			prevTotal += e.Amount
		}
		switch {
		case noDate:
			if validDay(e.Date) {
				continue
			}
		case mode == "month":
			if e.Period != month {
				continue
			}
		case mode == "range":
			if !validDay(e.Date) || from != "" && e.Date < from || to != "" && e.Date > to {
				continue
			}
		}
		if search != "" && !strings.Contains(normName(e.Category+" "+e.Item+" "+e.Vendor+" "+e.Note+" "+e.Department), search) {
			continue
		}
		if group != "" && e.Group != group || dept == "-" && e.Department != "" || dept != "" && dept != "-" && e.Department != dept {
			continue
		}
		if minA > 0 && e.Amount < minA || maxA > 0 && e.Amount > maxA {
			continue
		}
		if acc != "" && (acc == "-" && e.Account != "" || acc != "-" && e.Account != acc) {
			continue
		}
		rows = append(rows, e)
	}
	if q.Get("csv") == "1" {
		expensesCSV(w, rows)
		return
	}
	byGroup, total := groupTotals(rows)
	otherWarn := false
	for _, g := range byGroup {
		if g.Group == otherGroup && g.Pct > otherWarnPct {
			otherWarn = true
		}
	}
	noDept := 0
	for _, e := range rows {
		if e.Department == "" {
			noDept++
		}
	}
	type mrow struct {
		Period string `json:"period"`
		Total  int64  `json:"total"`
	}
	ml := []mrow{}
	for p, t := range months {
		if p != "" {
			ml = append(ml, mrow{p, t})
		}
	}
	sort.Slice(ml, func(i, j int) bool { return ml[i].Period > ml[j].Period })
	out := map[string]any{
		"mode": mode, "month": month, "rows": rows, "total": total, "count": len(rows), "no_dept": noDept, "undated": undated,
		"by_group": byGroup, "other_warn": otherWarn, "months": ml, "departments": keysOf(depts), "categories": keysOf(cats), "groups": ExpenseGroups,
	}
	if mode == "month" && !noDate {
		out["prev_total"] = prevTotal
		if deals, err := loadDeals(``); err == nil {
			out["cash"] = monthFlow(deals, month) // деньги от клиентов за этот же месяц
		}
	}
	writeJSON(w, out)
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func expensesCSV(w http.ResponseWriter, rows []*Expense) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rashody.csv"`)
	w.Write([]byte{0xEF, 0xBB, 0xBF}) // чтобы Excel открыл русский текст
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Дата", "Категория", "Группа", "Что куплено", "Сумма", "Получатель", "Отдел", "Откуда заплатили", "Примечание"})
	for _, e := range rows {
		cw.Write([]string{e.Date, csvSafe(e.Category), e.Group, csvSafe(e.Item), itoa64(e.Amount), csvSafe(e.Vendor), csvSafe(e.Department), finAccName(e.Account), csvSafe(e.Note)})
	}
	cw.Flush()
}

// csvSafe: ячейка, начинающаяся с = + - @, в Excel стала бы формулой.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

type expenseIn struct {
	Date       *string `json:"date"`
	Category   *string `json:"category"`
	Item       *string `json:"item"`
	Amount     *int64  `json:"amount"`
	Vendor     *string `json:"vendor"`
	Department *string `json:"department"`
	Note       *string `json:"note"`
	Account    *string `json:"account"`
	Files      []int64 `json:"files"` // загруженные чеки (POST /api/attachments)
}

func applyExpense(tx *sql.Tx, id int64, in *expenseIn, isNew bool) string {
	if isNew && (in.Category == nil || in.Amount == nil || in.Date == nil) {
		return "Укажите дату, категорию и сумму"
	}
	var dbErr error
	set := func(col string, v any) {
		if _, err := tx.Exec(`UPDATE expenses SET `+col+`=? WHERE id=?`, v, id); err != nil && dbErr == nil {
			dbErr = err
		}
	}
	if in.Date != nil {
		v := clean(in.Date, 10)
		if !validDay(v) {
			return "Укажите дату расхода"
		}
		set("date", v)
		set("period", v[:7])
	}
	if in.Category != nil {
		c := clean(in.Category, 100)
		if c == "" {
			return "Укажите категорию"
		}
		set("category", c)
	}
	if in.Amount != nil {
		if *in.Amount <= 0 || *in.Amount > 1e12 {
			return "Сумма должна быть больше нуля"
		}
		set("amount", *in.Amount)
	}
	if in.Item != nil {
		set("item", clean(in.Item, 300))
	}
	if in.Vendor != nil {
		set("vendor", clean(in.Vendor, 200))
	}
	if in.Department != nil {
		set("department", clean(in.Department, 100))
	}
	if in.Note != nil {
		set("note", clean(in.Note, 1000))
	}
	if in.Account != nil {
		if !finAccOk(*in.Account) {
			return "Счёт: касса, Kaspi или банк"
		}
		set("account", *in.Account)
	}
	set("updated_at", nowS())
	set("edited", 1)
	if dbErr != nil {
		return "Не сохранилось: " + dbErr.Error()
	}
	return ""
}

func saveExpense(w http.ResponseWriter, r *http.Request, u *User, id int64) {
	var in expenseIn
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
	isNew := id == 0
	if isNew && len(in.Files) == 0 {
		fail(w, 400, "Прикрепите чек: фото или PDF. Без чека расход не сохраняется")
		return
	}
	if isNew {
		res, err := tx.Exec(`INSERT INTO expenses(created_at,updated_at) VALUES(?,?)`, nowS(), nowS())
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		id, _ = res.LastInsertId()
	}
	if m := applyExpense(tx, id, &in, isNew); m != "" {
		fail(w, 400, m)
		return
	}
	for _, f := range in.Files { // чек — только фото или PDF (видео для ленты и сообщений)
		var mt string
		tx.QueryRow(`SELECT mime FROM attachments WHERE id=?`, f).Scan(&mt)
		if mt != "" && mt != "application/pdf" && !strings.HasPrefix(mt, "image/") {
			fail(w, 400, "Чек — это фото или PDF. Видео к расходу прикрепить нельзя")
			return
		}
	}
	if m := bindAttachments(tx, u, "expense", id, in.Files); m != "" {
		fail(w, 400, m)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"id": id})
}

func hCreateExpense(w http.ResponseWriter, r *http.Request, u *User) { saveExpense(w, r, u, 0) }

func hUpdateExpense(w http.ResponseWriter, r *http.Request, u *User) {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM expenses WHERE id=?`, pathID(r)).Scan(&n)
	if n == 0 {
		fail(w, 404, "Расход не найден")
		return
	}
	saveExpense(w, r, u, pathID(r))
}

func hDeleteExpense(w http.ResponseWriter, r *http.Request, u *User) {
	res, _ := db.Exec(`DELETE FROM expenses WHERE id=?`, pathID(r))
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Расход не найден")
		return
	}
	removeAttachments("expense", pathID(r))
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- перенос расходов из Бугмашины (та же выгрузка app_state, что и для сделок) ----------

type bmExpense struct {
	ID           jstr `json:"id"`
	PeriodID     jstr `json:"periodId"`
	Date         jstr `json:"date"`
	DepartmentID jstr `json:"departmentId"`
	Category     jstr `json:"category"`
	Item         jstr `json:"item"`
	Amount       jnum `json:"amount"`
	Vendor       jstr `json:"vendor"`
	Note         jstr `json:"note"`
}

type expenseReport struct {
	Total    int      `json:"total"`
	New      int      `json:"new"`
	Update   int      `json:"update"`
	Kept     int      `json:"kept"`
	Undated  int      `json:"undated"`
	Sum      int64    `json:"sum"`
	Problems []string `json:"problems"`
	Done     bool     `json:"done"`
}

func buildExpenses(m map[string]any, rep *expenseReport) []*Expense {
	depts := map[string]string{}
	var dl []bmEmployee // у отдела те же поля id и name
	b, _ := json.Marshal(m["departments"])
	json.Unmarshal(b, &dl)
	for _, d := range dl {
		depts[string(d.ID)] = string(d.Name)
	}
	var list []bmExpense
	b, _ = json.Marshal(m["expenses"])
	json.Unmarshal(b, &list)
	out := []*Expense{}
	noID, bad := 0, 0
	for _, x := range list {
		if x.ID == "" {
			noID++
			continue
		}
		e := &Expense{ExtID: string(x.ID), Category: trunc(strings.TrimSpace(string(x.Category)), 100), Item: trunc(string(x.Item), 300),
			Amount: x.Amount.money(), Vendor: trunc(string(x.Vendor), 200), Note: trunc(string(x.Note), 1000), Department: depts[string(x.DepartmentID)]}
		e.Date = dayOf(x.Date)
		if e.Date != "" {
			e.Period = e.Date[:7]
		} else if p := strings.TrimSpace(string(x.PeriodID)); validDay(p + "-01") {
			e.Period = p
		}
		if e.Category == "" {
			e.Category = otherGroup
		}
		if e.Amount <= 0 {
			bad++
		}
		if e.Date == "" {
			rep.Undated++
		}
		rep.Sum += e.Amount
		out = append(out, e)
	}
	if noID > 0 {
		rep.Problems = append(rep.Problems, "Расходов без id (пропущены): "+strconv.Itoa(noID))
	}
	if bad > 0 {
		rep.Problems = append(rep.Problems, "Расходов с нулевой или отрицательной суммой: "+strconv.Itoa(bad)+" — перенесутся как есть, проверь")
	}
	return out
}

func hExpensesImport(w http.ResponseWriter, r *http.Request, u *User) {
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
	m, err := bmState(data)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	rep := &expenseReport{Problems: []string{}}
	list := buildExpenses(m, rep)
	rep.Total = len(list)
	if rep.Total == 0 {
		fail(w, 400, "В файле нет расходов для переноса")
		return
	}
	ex := map[string]bool{} // ext_id → правили в Qoldau
	rows, err := db.Query(`SELECT ext_id, edited FROM expenses WHERE ext_id<>''`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var id string
		var ed bool
		rows.Scan(&id, &ed)
		ex[id] = ed
	}
	rows.Close()
	for _, e := range list {
		ed, ok := ex[e.ExtID]
		switch {
		case !ok:
			rep.New++
		case ed:
			rep.Kept++
		default:
			rep.Update++
		}
	}
	if r.FormValue("commit") != "1" {
		writeJSON(w, rep)
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	ts := nowS()
	for _, e := range list {
		if ex[e.ExtID] {
			continue // исправлен в Qoldau — не трогаем
		}
		_, err := tx.Exec(`INSERT INTO expenses(ext_id,date,period,category,item,amount,vendor,department,note,created_at,updated_at,imported_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(ext_id) WHERE ext_id<>'' DO UPDATE SET date=excluded.date, period=excluded.period, category=excluded.category, item=excluded.item,
			amount=excluded.amount, vendor=excluded.vendor, department=excluded.department, note=excluded.note, updated_at=excluded.updated_at, imported_at=excluded.imported_at`,
			e.ExtID, e.Date, e.Period, e.Category, e.Item, e.Amount, e.Vendor, e.Department, e.Note, ts, ts, ts)
		if err != nil {
			fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
			return
		}
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
		return
	}
	rep.Done = true
	writeJSON(w, rep)
}
