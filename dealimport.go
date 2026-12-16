package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Перенос сделок из Бугмашины. Директор выгружает из Supabase строку app_state
// (JSON или CSV) и загружает файл сюда. Сначала программа показывает, что будет
// перенесено, и только по кнопке «Перенести» записывает. Файл нигде не сохраняется.
// Повторный перенос не дублирует сделки (ключ — id сделки в Бугмашине) и не трогает
// сделки, которые уже изменили в Qoldau.

// Числа, строки и галочки в выгрузке бывают разного вида: 100000, "100 000", null.
type jnum float64

func (n *jnum) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == "" {
		*n = 0
		return nil
	}
	if s[0] == '"' {
		var t string
		json.Unmarshal(b, &t)
		t = strings.NewReplacer(" ", "", " ", "", ",", ".").Replace(strings.TrimSpace(t))
		s = t
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		f = 0
	}
	*n = jnum(f)
	return nil
}

// money: сумма в тенге. Число за пределами триллионов — испорченная ячейка: при переводе в целое оно стало бы
// огромным отрицательным, поэтому считается нулём (как «nan» и «inf» выше).
func (n jnum) money() int64 {
	if f := math.Round(float64(n)); f > -1e13 && f < 1e13 {
		return int64(f)
	}
	return 0
}

type jstr string

func (s *jstr) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil
	}
	switch x := v.(type) {
	case string:
		*s = jstr(strings.TrimSpace(x))
	case float64:
		*s = jstr(strconv.FormatFloat(x, 'f', -1, 64))
	case bool:
		*s = jstr(strconv.FormatBool(x))
	default:
		*s = ""
	}
	return nil
}

type jbool bool

func (j *jbool) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.ToLower(strings.TrimSpace(string(b))), `"`)
	*j = s == "true" || s == "1" || s == "yes" || s == "да"
	return nil
}

type bmPay struct {
	ID          jstr  `json:"id"`
	Date        jstr  `json:"date"`
	Amount      jnum  `json:"amount"`
	Method      jstr  `json:"method"`
	Installment jbool `json:"installment"`
	Note        jstr  `json:"note"`
	Reason      jstr  `json:"reason"`
	DueDate     jstr  `json:"dueDate"`
}

type bmSale struct {
	ID                 jstr    `json:"id"`
	Date               jstr    `json:"date"`
	PeriodID           jstr    `json:"periodId"`
	EmployeeID         jstr    `json:"employeeId"`
	AssignedEmployeeID jstr    `json:"assignedEmployeeId"`
	Client             jstr    `json:"client"`
	ClientID           jstr    `json:"clientId"`
	Phone              jstr    `json:"phone"`
	Amount             jnum    `json:"amount"`
	PaidAmount         *jnum   `json:"paidAmount"`
	PaidModelV2        jbool   `json:"paidModelV2"`
	Payments           []bmPay `json:"payments"`
	Refunds            []bmPay `json:"refunds"`
	BalancePlan        []bmPay `json:"balancePlan"`
	ContractNo         jstr    `json:"contractNo"`
	ProductType        jstr    `json:"productType"`
	NoCommission       jbool   `json:"noCommission"`
	Note               jstr    `json:"note"`
	TagNote            jstr    `json:"tagNote"`
	RefundResolution   jstr    `json:"refundResolution"`
}

type bmEmployee struct {
	ID   jstr `json:"id"`
	Name jstr `json:"name"`
}

var errNoSales = errors.New("в файле не нашлось списка сделок (sales). Нужна выгрузка таблицы app_state из Supabase: JSON или CSV")

// findDB ищет в выгрузке объект состояния Бугмашины — тот, в котором есть список sales.
func findDB(v any, depth int) map[string]any {
	if depth > 5 {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		if _, ok := x["sales"].([]any); ok {
			return x
		}
		for _, k := range []string{"data", "app_state", "rows", "state"} {
			if c, ok := x[k]; ok {
				if s, ok := c.(string); ok { // data бывает строкой с JSON внутри
					var y any
					if json.Unmarshal([]byte(s), &y) == nil {
						c = y
					}
				}
				if m := findDB(c, depth+1); m != nil {
					return m
				}
			}
		}
	case []any:
		for _, e := range x {
			if m := findDB(e, depth+1); m != nil {
				return m
			}
		}
	}
	return nil
}

// bmState читает выгрузку app_state (JSON или CSV со столбцом data) и находит в ней состояние Бугмашины.
func bmState(data []byte) (map[string]any, error) {
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte{0xEF, 0xBB, 0xBF})
	data = bytes.TrimSpace(data)
	var root any
	if len(data) > 0 && (data[0] == '{' || data[0] == '[') {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&root); err != nil {
			return nil, errors.New("файл похож на JSON, но прочитать его не получилось: " + err.Error())
		}
	} else { // CSV: ищем столбец data
		rd := csv.NewReader(bytes.NewReader(data))
		rd.FieldsPerRecord, rd.LazyQuotes = -1, true
		if first := strings.SplitN(string(data), "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
			rd.Comma = ';'
		}
		rows, err := rd.ReadAll()
		if err != nil || len(rows) < 2 {
			return nil, errNoSales
		}
		col := -1
		for i, h := range rows[0] {
			if strings.EqualFold(strings.TrimSpace(h), "data") {
				col = i
			}
		}
		if col < 0 {
			return nil, errNoSales
		}
		arr := []any{}
		for _, r := range rows[1:] {
			if col < len(r) {
				var y any
				if json.Unmarshal([]byte(r[col]), &y) == nil {
					arr = append(arr, y)
				}
			}
		}
		root = arr
	}
	m := findDB(root, 0)
	if m == nil {
		return nil, errNoSales
	}
	return m, nil
}

func parseBugmashina(data []byte) ([]bmSale, map[string]string, error) {
	m, err := bmState(data)
	if err != nil {
		return nil, nil, err
	}
	b, _ := json.Marshal(m["sales"])
	var sales []bmSale
	if err := json.Unmarshal(b, &sales); err != nil {
		return nil, nil, errors.New("список сделок в файле в непонятном виде: " + err.Error())
	}
	emps := map[string]string{}
	if e, ok := m["employees"]; ok {
		b, _ := json.Marshal(e)
		var list []bmEmployee
		json.Unmarshal(b, &list)
		for _, x := range list {
			if x.ID != "" && x.Name != "" {
				emps[string(x.ID)] = string(x.Name)
			}
		}
	}
	return sales, emps, nil
}

// dayOf: «2026-03-05», «2026-03-05T10:00:00Z» или «05.03.2026» → «2026-03-05».
func dayOf(s jstr) string {
	v := strings.TrimSpace(string(s))
	if len(v) > 10 { // время с поясом (…Z, +05:00): день считаем по местному времени, а не по UTC
		for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-07", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999-07"} {
			if t, err := time.Parse(l, v); err == nil {
				return t.In(time.Local).Format(dayLayout)
			}
		}
	}
	if len(v) >= 10 && validDay(v[:10]) {
		return v[:10]
	}
	if len(v) == 10 && v[2] == '.' && v[5] == '.' {
		if d := v[6:] + "-" + v[3:5] + "-" + v[:2]; validDay(d) {
			return d
		}
	}
	return ""
}

// assignClientIDs — как в Бугмашине (client-model.ts): у сделок одного клиента один номер.
// Явный clientId сохраняется; остальным сделкам того же ФИО — самый частый номер в группе,
// иначе id самой ранней сделки.
func assignClientIDs(sales []bmSale) map[string]string {
	groups := map[string][]bmSale{}
	for _, s := range sales {
		if k := normName(string(s.Client)); k != "" {
			groups[k] = append(groups[k], s)
		}
	}
	out := map[string]string{}
	for _, g := range groups {
		cnt := map[string]int{}
		for _, s := range g {
			if s.ClientID != "" {
				cnt[string(s.ClientID)]++
			}
		}
		canonical := ""
		for c, n := range cnt {
			if canonical == "" || n > cnt[canonical] || n == cnt[canonical] && c < canonical {
				canonical = c
			}
		}
		if canonical == "" {
			first := g[0]
			key := func(s bmSale) string {
				d := string(s.Date)
				if d == "" {
					d = "9999"
				}
				return d + "\x00" + string(s.ID)
			}
			for _, s := range g[1:] {
				if key(s) < key(first) {
					first = s
				}
			}
			canonical = string(first.ID)
		}
		for _, s := range g {
			if s.ClientID != "" {
				out[string(s.ID)] = string(s.ClientID)
			} else {
				out[string(s.ID)] = canonical
			}
		}
	}
	return out
}

type importReport struct {
	Total      int        `json:"total"`
	New        int        `json:"new"`
	Update     int        `json:"update"`
	Kept       int        `json:"kept"` // уже изменены в Qoldau — не перезаписываем
	Link       int        `json:"link"` // свяжутся со студентом по ФИО
	Archived   int        `json:"archived"`
	Terminated int        `json:"terminated"`
	Legacy     int        `json:"legacy"`
	Payments   int        `json:"payments"`
	Refunds    int        `json:"refunds"`
	Problems   []string   `json:"problems"`
	Sample     []sampleRw `json:"sample"`
	Done       bool       `json:"done"`
}

type sampleRw struct {
	Client  string `json:"client"`
	Date    string `json:"date"`
	Program string `json:"program"`
	Amount  int64  `json:"amount"`
	Paid    int64  `json:"paid"`
	Left    int64  `json:"left"`
	Status  string `json:"status"`
}

// buildDeals переводит сделки Бугмашины в сделки Qoldau по тем же правилам денег.
func buildDeals(sales []bmSale, emps map[string]string, rep *importReport) []*Deal {
	ids := assignClientIDs(sales)
	seen := map[string]bool{}
	noID, noClient, mismatch, dupID := 0, 0, 0, 0
	var out []*Deal
	for _, s := range sales {
		id := string(s.ID)
		if id == "" {
			noID++
			continue
		}
		if seen[id] {
			dupID++
			continue
		}
		seen[id] = true
		mgr := string(s.AssignedEmployeeID)
		if mgr == "" {
			mgr = string(s.EmployeeID)
		}
		if n, ok := emps[mgr]; ok {
			mgr = n
		}
		note := strings.TrimSpace(string(s.Note))
		if t := strings.TrimSpace(string(s.TagNote)); t != "" {
			note = strings.TrimSpace(note + "\n" + t)
		}
		d := &Deal{ExtID: id, ClientID: ids[id], Client: trunc(string(s.Client), 200), Phone: trunc(string(s.Phone), 100),
			Date: dayOf(s.Date), ContractNo: trunc(string(s.ContractNo), 100), Program: cleanProgram(string(s.ProductType)),
			Amount: s.Amount.money(), Manager: trunc(mgr, 100), NoCommission: bool(s.NoCommission), Note: trunc(note, 2000),
			Payments: []Payment{}, Refunds: []Refund{}, Plan: []PlanItem{}}
		if p := string(s.PeriodID); len(p) == 7 && validDay(p+"-01") {
			d.Period = p
		} else if d.Date != "" {
			d.Period = d.Date[:7]
		}
		if r := string(s.RefundResolution); r == RefTerminated || r == RefPartial {
			d.Resolution = r
		}
		if d.ClientID == "" {
			d.ClientID = "b" + id
		}
		if strings.TrimSpace(d.Client) == "" {
			noClient++
		}
		var sum int64
		for _, p := range s.Payments {
			a := p.Amount.money()
			sum += a
			d.Payments = append(d.Payments, Payment{Date: dayOf(p.Date), Amount: a, Method: trunc(string(p.Method), 30), Installment: bool(p.Installment), Note: trunc(string(p.Note), 500)})
		}
		if len(s.Payments) == 0 { // старая запись без списка оплат
			switch {
			case s.PaidAmount != nil:
				d.LegacyPaid = s.PaidAmount.money()
			case !bool(s.PaidModelV2) && d.Amount > 0:
				d.LegacyPaid, d.LegacyGuess = d.Amount, true
			}
		} else if s.PaidAmount != nil && math.Abs(float64(sum)-float64(*s.PaidAmount)) > 0.5 {
			mismatch++
		}
		for _, r := range s.Refunds {
			reason := string(r.Reason)
			if reason == "" {
				reason = string(r.Note)
			}
			d.Refunds = append(d.Refunds, Refund{Date: dayOf(r.Date), Amount: r.Amount.money(), Reason: trunc(reason, 500)})
		}
		for _, p := range s.BalancePlan {
			if due := dayOf(p.DueDate); due != "" && p.Amount.money() > 0 {
				d.Plan = append(d.Plan, PlanItem{Due: due, Amount: p.Amount.money(), Note: trunc(string(p.Note), 500)})
			}
		}
		out = append(out, d)
		rep.Payments += len(d.Payments)
		rep.Refunds += len(d.Refunds)
		if d.Archived() {
			rep.Archived++
		}
		if d.Terminated() {
			rep.Terminated++
		}
		if d.LegacyGuess {
			rep.Legacy++
		}
	}
	add := func(n int, s string) {
		if n > 0 {
			rep.Problems = append(rep.Problems, s+": "+itoa(n))
		}
	}
	add(noID, "Сделок без id (пропущены)")
	add(dupID, "Повторов одного id (взята первая сделка)")
	add(noClient, "Сделок без ФИО клиента (перенесутся, проверьте в «Контроле данных»)")
	add(mismatch, "Сделок, где «оплачено» не совпадает со списком оплат (берётся список оплат)")
	add(rep.Legacy, "Старых записей без списка оплат: оплата считается равной сумме, как в Бугмашине (проверьте)")
	return out
}

type existing struct {
	id      int64
	student *int64
	edited  bool
}

func existingByExt() map[string]existing {
	out := map[string]existing{}
	rows, err := db.Query(`SELECT id,ext_id,student_id,edited FROM deals WHERE ext_id<>''`)
	if err != nil {
		return out
	}
	for rows.Next() {
		var e existing
		var ext string
		var ed int
		rows.Scan(&e.id, &ext, &e.student, &ed)
		e.edited = ed == 1
		out[ext] = e
	}
	rows.Close()
	return out
}

// studentsByName: нормализованное ФИО → id студентов (для связи по однозначному совпадению).
func studentsByName() map[string][]int64 {
	out := map[string][]int64{}
	rows, err := db.Query(`SELECT id,name FROM students`)
	if err != nil {
		return out
	}
	for rows.Next() {
		var id int64
		var n string
		rows.Scan(&id, &n)
		out[normName(n)] = append(out[normName(n)], id)
	}
	rows.Close()
	return out
}

func hDealsImport(w http.ResponseWriter, r *http.Request, u *User) {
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
	sales, emps, err := parseBugmashina(data)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	rep := &importReport{Problems: []string{}, Sample: []sampleRw{}}
	deals := buildDeals(sales, emps, rep)
	rep.Total = len(deals)
	if rep.Total == 0 {
		fail(w, 400, "В файле нет сделок для переноса")
		return
	}
	ex := existingByExt()
	byName := studentsByName()
	for _, d := range deals {
		e, ok := ex[d.ExtID]
		switch {
		case !ok:
			rep.New++
		case e.edited:
			rep.Kept++
		default:
			rep.Update++
		}
		if (!ok || e.student == nil) && len(byName[normName(d.Client)]) == 1 {
			rep.Link++
		}
	}
	sorted := append([]*Deal(nil), deals...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Date > sorted[j].Date })
	for _, d := range sorted[:min(8, len(sorted))] {
		rep.Sample = append(rep.Sample, sampleRw{d.Client, d.Date, d.Program, d.Amount, d.Paid(), d.Left(), d.PayStatus()})
	}
	if r.FormValue("commit") != "1" {
		writeJSON(w, rep)
		return
	}
	if err := commitDeals(deals, ex, u.ID); err != nil {
		fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
		return
	}
	rep.Done = true
	writeJSON(w, rep)
}

// commitDeals пишет всё одной транзакцией: либо всё, либо ничего.
func commitDeals(deals []*Deal, ex map[string]existing, by int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := nowS()
	for _, d := range deals {
		e, ok := ex[d.ExtID]
		if ok && e.edited {
			continue // сделку уже правили в Qoldau — оставляем как есть
		}
		id := e.id
		if ok {
			if _, err := tx.Exec(`UPDATE deals SET client_id=?,client=?,phone=?,date=?,period=?,contract_no=?,program=?,amount=?,manager=?,no_commission=?,resolution=?,legacy_paid=?,legacy_guess=?,note=?,updated_at=?,imported_at=? WHERE id=?`,
				d.ClientID, d.Client, d.Phone, d.Date, d.Period, d.ContractNo, d.Program, d.Amount, d.Manager, b2i(d.NoCommission), d.Resolution, d.LegacyPaid, b2i(d.LegacyGuess), d.Note, ts, ts, id); err != nil {
				return err
			}
			for _, t := range itemTables {
				if _, err := tx.Exec(`DELETE FROM `+t+` WHERE deal_id=?`, id); err != nil {
					return err
				}
			}
		} else {
			res, err := tx.Exec(`INSERT INTO deals(ext_id,client_id,client,phone,date,period,contract_no,program,amount,manager,no_commission,resolution,legacy_paid,legacy_guess,note,created_at,updated_at,imported_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				d.ExtID, d.ClientID, d.Client, d.Phone, d.Date, d.Period, d.ContractNo, d.Program, d.Amount, d.Manager, b2i(d.NoCommission), d.Resolution, d.LegacyPaid, b2i(d.LegacyGuess), d.Note, ts, ts, ts)
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
		}
		for _, p := range d.Payments {
			if _, err := tx.Exec(`INSERT INTO deal_payments(deal_id,date,amount,method,installment,note) VALUES(?,?,?,?,?,?)`, id, p.Date, p.Amount, p.Method, b2i(p.Installment), p.Note); err != nil {
				return err
			}
		}
		for _, x := range d.Refunds {
			if _, err := tx.Exec(`INSERT INTO deal_refunds(deal_id,date,amount,reason) VALUES(?,?,?,?)`, id, x.Date, x.Amount, x.Reason); err != nil {
				return err
			}
		}
		for _, x := range d.Plan {
			if _, err := tx.Exec(`INSERT INTO deal_plan(deal_id,due,amount,note) VALUES(?,?,?,?)`, id, x.Due, x.Amount, x.Note); err != nil {
				return err
			}
		}
		d.ID = id
		if ok {
			d.StudentID = e.student
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// связь со студентом — только если ФИО совпало ровно с одним студентом
	byName := studentsByName()
	touched := map[int64]bool{}
	for _, d := range deals {
		if d.ID == 0 {
			continue
		}
		if d.StudentID == nil {
			if l := byName[normName(d.Client)]; len(l) == 1 {
				db.Exec(`UPDATE deals SET student_id=? WHERE id=?`, l[0], d.ID)
				addHistory(l[0], by, "Привязан договор из Бугмашины: "+dealLabel(d))
				touched[l[0]] = true
			}
		} else {
			touched[*d.StudentID] = true
		}
	}
	for sid := range touched {
		syncStudentPrice(sid)
	}
	return nil
}

// cleanProgram: известные программы — в одном написании («Программа 6 + 6» → «6+6»), остальные как есть.
func cleanProgram(p string) string {
	p = trunc(strings.TrimSpace(p), 100)
	if n := normalizeProgram(p); n != "" {
		return n
	}
	return p
}
