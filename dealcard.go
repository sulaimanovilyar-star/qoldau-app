package main

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Карточка сделки в «Продажах» (Iliyar, 2026-12-18):
//   - дата договора, № договора и программа после сохранения не меняются; пустое поле заполняется один раз.
//     Ошибку исправляют директор и администратор кнопкой «Исправить» — в карточке остаётся запись «было → стало»;
//   - сумма договора меняется, но каждое изменение остаётся в карточке: кто, когда, было и стало;
//   - график оплаты: из договора «Бакалавриат» (три платежа с датами) он составляется сам, остальные —
//     кнопкой «Разбить на 2 / 3» (раз в месяц, последний платёж — остаток).

func init() {
	schema = append(schema,
		`CREATE TABLE IF NOT EXISTS deal_changes(
			id INTEGER PRIMARY KEY,
			deal_id INTEGER NOT NULL REFERENCES deals(id) ON DELETE CASCADE,
			field TEXT NOT NULL,
			old TEXT NOT NULL DEFAULT '',
			new TEXT NOT NULL DEFAULT '',
			by_id INTEGER NOT NULL DEFAULT 0,
			by_name TEXT NOT NULL DEFAULT '',
			at TEXT NOT NULL DEFAULT '')`,
		`CREATE INDEX IF NOT EXISTS deal_changes_deal ON deal_changes(deal_id)`)
	addColumns = append(addColumns,
		[3]string{"deal_plan", "contract_id", "INTEGER NOT NULL DEFAULT 0"}, // пункт графика составлен из договора (contracts) — при новом договоре заменяется
	)
	auditNames["POST /api/deals/{id}/plan-split"] = "Разбил долг по сделке на части"
}

// поля, которые после сохранения не меняются без «Исправить»
var dealLockedFields = map[string]string{"date": "Дату договора", "contract_no": "№ договора", "program": "Программу"}

type dealChange struct {
	Field string `json:"field"` // amount | date | contract_no | program
	Old   string `json:"old"`
	New   string `json:"new"`
	By    string `json:"by"`
	At    string `json:"at"`
}

func loadDealChanges(id int64) []dealChange {
	out := []dealChange{}
	rows, err := db.Query(`SELECT field,old,new,by_name,at FROM deal_changes WHERE deal_id=? ORDER BY id DESC`, id)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c dealChange
		if rows.Scan(&c.Field, &c.Old, &c.New, &c.By, &c.At) == nil {
			out = append(out, c)
		}
	}
	return out
}

// dealGuard: правка уже сохранённой сделки (PATCH). Сверяет запертые поля и пишет изменения.
type dealGuard struct {
	by                        *User
	fix                       bool // «Исправить»: запертые поля можно поменять, изменение запишется
	date, contractNo, program string
	amount                    int64
	loaded                    bool
}

func (g *dealGuard) load(tx *sql.Tx, id int64) {
	if g.loaded {
		return
	}
	g.loaded = true
	tx.QueryRow(`SELECT date,contract_no,program,amount FROM deals WHERE id=?`, id).Scan(&g.date, &g.contractNo, &g.program, &g.amount)
}

// locked: "" — можно записать v; иначе текст ошибки. Пустое поле заполняется без «Исправить».
func (g *dealGuard) check(tx *sql.Tx, id int64, field, v string) string {
	g.load(tx, id)
	cur := map[string]string{"date": g.date, "contract_no": g.contractNo, "program": g.program}[field]
	if cur == "" || cur == v {
		return ""
	}
	if !g.fix {
		return dealLockedFields[field] + " после сохранения менять нельзя. Если в нём ошибка — нажми «Исправить»"
	}
	g.record(tx, id, field, cur, v)
	return ""
}

func (g *dealGuard) record(tx *sql.Tx, id int64, field, old, new string) {
	name := ""
	var uid int64
	if g.by != nil {
		name, uid = g.by.Name, g.by.ID
	}
	tx.Exec(`INSERT INTO deal_changes(deal_id,field,old,new,by_id,by_name,at) VALUES(?,?,?,?,?,?,?)`, id, field, old, new, uid, name, nowS())
}

// amountChanged: сумма договора меняется свободно, но каждое изменение записывается.
func (g *dealGuard) amountChanged(tx *sql.Tx, id int64, v int64) {
	g.load(tx, id)
	if v != g.amount {
		g.record(tx, id, "amount", strconv.FormatInt(g.amount, 10), strconv.FormatInt(v, 10))
	}
}

// ---------- график: «Разбить на 2 / 3» ----------

// addMonthsDay: тот же день через n месяцев; если такого дня нет (31-е) — последний день месяца.
func addMonthsDay(day string, n int) string {
	t, ok := parseDay(day)
	if !ok {
		return day
	}
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(n), 1, 0, 0, 0, 0, t.Location())
	last := first.AddDate(0, 1, -1).Day()
	if d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, t.Location()).Format(dayLayout)
}

// splitAmounts: n частей; все, кроме последней, округлены вниз до тысячи, последняя — остаток.
func splitAmounts(total int64, n int) []int64 {
	part := total / int64(n) / 1000 * 1000
	if part == 0 {
		part = total / int64(n)
	}
	out := make([]int64, n)
	for i := 0; i < n-1; i++ {
		out[i] = part
	}
	out[n-1] = total - part*int64(n-1)
	return out
}

func hDealPlanSplit(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "deal", pathID(r))() // как оплаты: по очереди, иначе два нажатия разобьют долг дважды
	d := dealFor(w, r)
	if d == nil {
		return
	}
	var in struct {
		Parts int    `json:"parts"`
		First string `json:"first"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.Parts != 2 && in.Parts != 3 {
		fail(w, 400, "Долг делится на 2 или на 3 платежа")
		return
	}
	in.First = strings.TrimSpace(in.First)
	if !validDay(in.First) {
		fail(w, 400, "Укажи дату первого платежа")
		return
	}
	left := d.planUnscheduled()
	if left <= 0 {
		fail(w, 400, "Весь долг уже в графике")
		return
	}
	if left < int64(in.Parts) {
		fail(w, 400, "Долг слишком маленький, чтобы делить")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	n := strconv.Itoa(in.Parts)
	for i, a := range splitAmounts(left, in.Parts) {
		note := strconv.Itoa(i+1) + "-й платёж из " + n
		if i == in.Parts-1 {
			note = "последний платёж (" + note + ")"
		}
		if _, err := tx.Exec(`INSERT INTO deal_plan(deal_id,due,amount,note) VALUES(?,?,?,?)`, d.ID, addMonthsDay(in.First, i), a, note); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	tx.Exec(`UPDATE deals SET updated_at=?, edited=1 WHERE id=?`, nowS(), d.ID)
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if d.StudentID != nil {
		addHistory(*d.StudentID, u.ID, "График оплаты: долг "+fmtMoney(left)+" разбит на "+n+" платежа по договору "+dealLabel(d))
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- график из договора «Бакалавриат» ----------

// planFromContract: договор с тремя платежами и датами, сохранённый по сделке, сам составляет её график.
// Пункты из прошлого договора по этой сделке заменяются; график, который вписали руками, не трогаем.
// Ответ: "made" — составлен, "manual" — у сделки свой график, "" — договор без разбивки.
func planFromContract(dealID, contractID int64, f *ContractFields, templateID string) string {
	if templateID != "bachelor" || f.B1 <= 0 || f.B2 <= 0 || f.B3 <= 0 || !validDay(f.B1Date) || !validDay(f.B2Date) || !validDay(f.B3Date) {
		return ""
	}
	tx, err := db.Begin()
	if err != nil {
		return ""
	}
	defer tx.Rollback()
	var manual int
	tx.QueryRow(`SELECT COUNT(*) FROM deal_plan WHERE deal_id=? AND contract_id=0`, dealID).Scan(&manual)
	if manual > 0 {
		return "manual"
	}
	tx.Exec(`DELETE FROM deal_plan WHERE deal_id=? AND contract_id<>0`, dealID)
	no := ""
	if f.ContractNo != "" {
		no = " по договору №" + f.ContractNo
	}
	items := []struct {
		due  string
		sum  int64
		note string
	}{
		{f.B1Date, f.B1, "1-й платёж" + no + ": после подписания"},
		{f.B2Date, f.B2, "2-й платёж" + no + ": после зачисления"},
		{f.B3Date, f.B3, "последний платёж" + no + ": после визовых документов"},
	}
	for _, it := range items {
		if _, err := tx.Exec(`INSERT INTO deal_plan(deal_id,due,amount,note,contract_id) VALUES(?,?,?,?,?)`, dealID, it.due, it.sum, it.note, contractID); err != nil {
			return ""
		}
	}
	tx.Exec(`UPDATE deals SET updated_at=?, edited=1 WHERE id=?`, nowS(), dealID)
	if tx.Commit() != nil {
		return ""
	}
	return "made"
}
