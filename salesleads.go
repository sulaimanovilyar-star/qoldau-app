package main

// «Лиды» отдела продаж (Илияр, 19.12.2026; вид одобрен по снимкам).
//
// Клиент пишет из рекламы → лид попадает в отдел продаж и ждёт раздачи → руководитель отдела отдаёт его продажнику.
// Раздача у каждого отдела своя (переключатель):
//   - hand — только вручную;
//   - mix  — вручную, а если за 10 минут рабочего времени никто не отдал, программа сама отдаёт следующему по очереди;
//   - auto — сразу сама, по очереди.
// Сама программа отдаёт только тому, кто сейчас на работе (зелёный статус), и только в рабочие часы: ночные лиды
// утром снова ждут руководителя свои 10 минут.
//
// Кто что видит: руководитель — лиды своего отдела; директор и администратор — все отделы; продажник — только
// своих клиентов (myleads.go); остальным закрыто. Отдел — тот же, что в «Зарплата → Продажники» (sp_depts), сколько их ни будет.
//
// «Новый» у продажника — лид, который он ещё не открыл (opened_at пусто). Когда лид передают другому, статус
// остаётся, а сам лид у нового продажника снова «новый».

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

func init() {
	schema = append(schema,
		`CREATE TABLE IF NOT EXISTS sale_leads(
			id INTEGER PRIMARY KEY AUTOINCREMENT, dept_id INTEGER NOT NULL,
			name TEXT NOT NULL DEFAULT '', name_lc TEXT NOT NULL DEFAULT '', phone TEXT NOT NULL, text TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'work', seller_id INTEGER,
			created_at TEXT NOT NULL, created_by INTEGER NOT NULL DEFAULT 0,
			given_at TEXT NOT NULL DEFAULT '', given_by INTEGER NOT NULL DEFAULT 0,
			opened_at TEXT NOT NULL DEFAULT '', status_at TEXT NOT NULL DEFAULT '')`,
		`CREATE UNIQUE INDEX IF NOT EXISTS sale_leads_phone ON sale_leads(phone)`,
		`CREATE INDEX IF NOT EXISTS sale_leads_wait ON sale_leads(dept_id,seller_id,status)`,
		`CREATE TABLE IF NOT EXISTS sale_leads_log(
			id INTEGER PRIMARY KEY AUTOINCREMENT, lead_id INTEGER NOT NULL, at TEXT NOT NULL, by INTEGER NOT NULL, what TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS sale_leads_log_lead ON sale_leads_log(lead_id)`,
		`CREATE TABLE IF NOT EXISTS sale_lead_depts(dept_id INTEGER PRIMARY KEY, mode TEXT NOT NULL, last_seller INTEGER NOT NULL DEFAULT 0)`,
	)
}

// slStatuses — разделы лидов по порядку (список Илияра без «в офис придут»). «Новые» — отдельно: opened_at пусто.
var slStatuses = []struct{ Key, Name string }{
	{"work", "В работе"}, {"touch", "2–3 касания"}, {"noans", "Недозвон"}, {"school", "9–10 класс"}, {"master", "Магистратура"},
	{"push", "Дожим"}, {"decide", "Принимают решение"}, {"won", "Успешно реализовано"}, {"lost", "Отказ"},
}

func slStatusName(k string) string {
	for _, s := range slStatuses {
		if s.Key == k {
			return s.Name
		}
	}
	return ""
}

var slModes = map[string]string{"hand": "вручную", "mix": "вручную, через 10 минут сама", "auto": "автоматически"}

const (
	slModeDef = "mix"
	slWait    = 10 * time.Minute // сколько рабочего времени лид ждёт руководителя при mix
	slPage    = 100
)

var slMu sync.Mutex // раздача: программа и руководитель не отдают один лид дважды

type saleLead struct {
	ID        int64  `json:"id"`
	DeptID    int64  `json:"dept_id"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	Text      string `json:"text"`
	Source    string `json:"source"`
	Status    string `json:"status"` // new — продажник ещё не открыл
	SellerID  int64  `json:"seller_id"`
	Seller    string `json:"seller"`
	CreatedAt string `json:"created_at"`
	GivenAt   string `json:"given_at"`
	GivenBy   int64  `json:"-"`
	AutoAt    string `json:"auto_at,omitempty"` // когда программа отдаст сама; пусто — не отдаст (вручную или не рабочее время)
}

const slCols = `id,dept_id,name,phone,text,source,CASE WHEN opened_at='' THEN 'new' ELSE status END,IFNULL(seller_id,0),created_at,given_at,given_by`

func slScan(r scanner) (*saleLead, error) {
	l := &saleLead{}
	err := r.Scan(&l.ID, &l.DeptID, &l.Name, &l.Phone, &l.Text, &l.Source, &l.Status, &l.SellerID, &l.CreatedAt, &l.GivenAt, &l.GivenBy)
	l.Phone = fmtPhoneKZ(l.Phone)
	return l, err
}

func slList(where string, args ...any) ([]*saleLead, error) {
	rows, err := db.Query(`SELECT `+slCols+` FROM sale_leads WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*saleLead{}
	for rows.Next() {
		l, err := slScan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func slLog(x interface {
	Exec(string, ...any) (sql.Result, error)
}, lead, by int64, what string) {
	x.Exec(`INSERT INTO sale_leads_log(lead_id,at,by,what) VALUES(?,?,?,?)`, lead, nowS(), by, what)
}

// ---------- отделы и продажники ----------

type slDept struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Mode string `json:"mode"`
	Wait int    `json:"wait"` // ждут раздачи
	Head string `json:"head"`
	last int64
}

type slSeller struct {
	ID     int64          `json:"id"` // номер учётки
	DeptID int64          `json:"dept_id"`
	Name   string         `json:"name"`
	Head   bool           `json:"head"`
	Sells  bool           `json:"sells"` // получает лиды: продажник или РОП, у которого стоит галочка «Тоже продаёт»
	Gone   bool           `json:"gone"`  // ушёл, а лиды остались: их надо передать
	Live   Live           `json:"live"`
	Counts map[string]int `json:"counts"`
	Idle   *slIdleNow     `json:"idle,omitempty"` // таймер «Без звонка» (salesidle.go)
}

// slAllDepts: отделы продаж, кроме убранных в архив. Отделы в «Зарплате» бывают и не продажи (исполнители, маркетинг,
// языковой центр), а пометки об этом у них может не быть: показываем те, где есть продажник или руководитель, есть лиды,
// или отдел добавлен в самих «Лидах» (тогда у него есть запись в sale_lead_depts).
func slAllDepts() ([]*slDept, error) {
	rows, err := db.Query(`SELECT d.id,d.name,IFNULL(m.mode,?),IFNULL(m.last_seller,0),
			(SELECT COUNT(*) FROM sale_leads l WHERE l.dept_id=d.id AND l.seller_id IS NULL)
		FROM sp_depts d LEFT JOIN sale_lead_depts m ON m.dept_id=d.id
		WHERE d.kind IN ('sales','center') AND d.archived=0 AND (m.dept_id IS NOT NULL
			OR EXISTS(SELECT 1 FROM sale_leads l WHERE l.dept_id=d.id)
			OR EXISTS(SELECT 1 FROM sp_staff s JOIN users u ON u.id=s.user_id
				WHERE s.dept_id=d.id AND s.archived_from='' AND u.role IN ('sales','rop') AND u.active=1 AND u.deleted=0))
		ORDER BY d.name COLLATE NOCASE, d.id`, slModeDef)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*slDept{}
	for rows.Next() {
		d := &slDept{}
		if err := rows.Scan(&d.ID, &d.Name, &d.Mode, &d.last, &d.Wait); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// slDeptsOf: какие отделы видит человек. Руководитель — только свой; отдел ему не поставили — ни одного: чужие
// телефоны клиентов по ошибке не откроются, а экран подскажет попросить директора.
func slDeptsOf(u *User) ([]*slDept, error) {
	if !u.IsDirector() && u.Role != "rop" {
		return nil, nil
	}
	all, err := slAllDepts()
	if err != nil || u.IsDirector() {
		return all, err
	}
	var own sql.NullInt64
	if err := db.QueryRow(`SELECT dept_id FROM sp_staff WHERE user_id=? AND archived_from=''`, u.ID).Scan(&own); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return slices.DeleteFunc(all, func(d *slDept) bool { return d.ID != own.Int64 }), nil
}

func slFind(l []*slDept, id int64) *slDept {
	for _, d := range l {
		if d.ID == id {
			return d
		}
	}
	return nil
}

// slSellers: продажники отделов — работающие, а ушедшие только пока за ними числятся лиды. Со статусом «на работе».
func slSellers(depts []*slDept) ([]*slSeller, error) {
	out := []*slSeller{}
	byKey := map[[2]int64]*slSeller{}
	day := todayS()
	for _, d := range depts {
		rows, err := db.Query(`SELECT u.id,u.name,u.role,u.role='sales' OR u.rop_sells=1,u.active=0 OR u.deleted=1 OR s.archived_from<>'' FROM sp_staff s JOIN users u ON u.id=s.user_id
			WHERE s.dept_id=? AND u.role IN ('sales','rop') ORDER BY u.role='rop', u.name COLLATE NOCASE, u.id`, d.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			s := &slSeller{DeptID: d.ID, Counts: map[string]int{}}
			var role string
			if err := rows.Scan(&s.ID, &s.Name, &role, &s.Sells, &s.Gone); err != nil {
				rows.Close()
				return nil, err
			}
			s.Head = role == "rop"
			if s.Head && !s.Gone && d.Head == "" {
				d.Head = s.Name
			}
			out = append(out, s)
			byKey[[2]int64{d.ID, s.ID}] = s
		}
		rows.Close()
		// сколько лидов в каждом разделе; продажник мог перейти в другой отдел, а лиды остались здесь
		rows, err = db.Query(`SELECT l.seller_id,IFNULL(u.name,'?'),CASE WHEN l.opened_at='' THEN 'new' ELSE l.status END AS st,COUNT(*)
			FROM sale_leads l LEFT JOIN users u ON u.id=l.seller_id WHERE l.dept_id=? AND l.seller_id IS NOT NULL GROUP BY l.seller_id,st`, d.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var name, st string
			var n int
			if err := rows.Scan(&id, &name, &st, &n); err != nil {
				rows.Close()
				return nil, err
			}
			s := byKey[[2]int64{d.ID, id}]
			if s == nil {
				s = &slSeller{ID: id, DeptID: d.ID, Name: name, Gone: true, Counts: map[string]int{}}
				out = append(out, s)
				byKey[[2]int64{d.ID, id}] = s
			}
			s.Counts[st] = n
		}
		rows.Close()
	}
	out = slices.DeleteFunc(out, func(s *slSeller) bool { return s.Gone && len(s.Counts) == 0 })
	for _, s := range out {
		if s.Gone {
			s.Live = Live{Color: "grey", Text: "не в отделе"}
			continue
		}
		wd, ok := getWorkday(s.ID, day)
		s.Live = liveStatus(s.ID, day, wd, ok)
	}
	return out, nil
}

// ---------- раздача ----------

// slGive отдаёт лид продажнику. from — у кого он сейчас (0 — ждёт раздачи): если за это время лид уже ушёл к другому,
// ничего не меняем. by 0 — программа сама. Вызывать под slMu.
func slGive(tx *sql.Tx, id, from, to, by int64, toName string) (bool, error) {
	res, err := tx.Exec(`UPDATE sale_leads SET seller_id=?,given_at=?,given_by=?,opened_at='' WHERE id=? AND IFNULL(seller_id,0)=?`, to, nowS(), by, id, from)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	what := "Отдан продажнику: " + toName
	if by == 0 {
		what = "Программа сама отдала: " + toName
	} else if from != 0 {
		what = "Передан продажнику: " + toName
	}
	slLog(tx, id, by, what)
	return true, nil
}

// slWorkHours: рабочие часы сегодня.
func slWorkHours() (time.Time, time.Time) {
	day := todayS()
	return hm(day, setting("work_start")), hm(day, setting("work_end"))
}

// slAutoAt: когда программа отдаст лид сама. Ночной лид утром ждёт руководителя свои 10 минут с начала рабочего дня.
func slAutoAt(mode, created string) (time.Time, bool) {
	start, end := slWorkHours()
	if mode == "hand" || now().Before(start) || !now().Before(end) {
		return time.Time{}, false
	}
	at := parseTS(created)
	if at.Before(start) {
		at = start
	}
	if mode == "mix" {
		at = at.Add(slWait)
	}
	return at, true
}

// slAutoTick: лиды, которые руководитель не успел отдать, — следующему по очереди из тех, кто на работе.
func slAutoTick() error {
	slMu.Lock()
	defer slMu.Unlock()
	depts, err := slAllDepts()
	if err != nil {
		return err
	}
	for _, d := range depts {
		if d.Wait == 0 || d.Mode == "hand" {
			continue
		}
		wait, err := slList(`dept_id=? AND seller_id IS NULL ORDER BY id LIMIT 500`, d.ID)
		if err != nil {
			return err
		}
		due := slices.DeleteFunc(wait, func(l *saleLead) bool {
			at, ok := slAutoAt(d.Mode, l.CreatedAt)
			return !ok || now().Before(at)
		})
		if len(due) == 0 {
			continue
		}
		all, err := slSellers([]*slDept{d})
		if err != nil {
			return err
		}
		at := slices.DeleteFunc(all, func(s *slSeller) bool { return s.Gone || !s.Sells || s.Live.Color != "green" })
		if len(at) == 0 {
			continue // никого на работе нет: ждут дальше
		}
		slices.SortFunc(at, func(a, b *slSeller) int { return int(a.ID - b.ID) })
		next := 0 // очередь продолжается с того места, где остановилась
		for next < len(at) && at[next].ID <= d.last {
			next++
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		for _, l := range due {
			s := at[next%len(at)]
			ok, err := slGive(tx, l.ID, 0, s.ID, 0, s.Name)
			if err != nil {
				tx.Rollback()
				return err
			}
			if ok {
				next, d.last = next%len(at)+1, s.ID
			}
		}
		if _, err := tx.Exec(`INSERT INTO sale_lead_depts(dept_id,mode,last_seller) VALUES(?,?,?) ON CONFLICT(dept_id) DO UPDATE SET last_seller=excluded.last_seller`, d.ID, d.Mode, d.last); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func slStart() {
	for {
		time.Sleep(15 * time.Second)
		func() {
			defer func() {
				if e := recover(); e != nil {
					log.Printf("Лиды: раздача упала: %v", e)
				}
			}()
			if err := slAutoTick(); err != nil {
				log.Printf("Лиды: раздача: %v", err)
			}
		}()
	}
}

// slBadge: число у пункта «Лиды»: руководителю и директору — сколько ждут раздачи, продажнику (и руководителю,
// который взял лид себе) — сколько новых он ещё не открыл.
func slBadge(u *User) int {
	depts, err := slDeptsOf(u)
	if err != nil {
		return 0
	}
	n := 0
	if salesRole(u.Role) {
		db.QueryRow(`SELECT COUNT(*) FROM sale_leads WHERE seller_id=? AND opened_at=''`, u.ID).Scan(&n)
	}
	for _, d := range depts {
		n += d.Wait
	}
	return n
}

// ---------- запросы ----------

// slScope: отделы, которые видит человек; nil — ответ с ошибкой уже отправлен.
func slScope(w http.ResponseWriter, u *User) []*slDept {
	if !u.IsDirector() && u.Role != "rop" {
		fail(w, 403, "Лиды видят руководитель отдела продаж и директор")
		return nil
	}
	l, err := slDeptsOf(u)
	if err != nil {
		fail(w, 500, err.Error())
		return nil
	}
	if l == nil {
		l = []*slDept{}
	}
	return l
}

// GET /api/leads?dept=: отделы, продажники, лиды, которые ждут раздачи.
func hSaleLeads(w http.ResponseWriter, r *http.Request, u *User) {
	depts := slScope(w, u)
	if depts == nil {
		return
	}
	sellers, err := slSellers(depts) // заодно подписывает руководителей отделов
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	slSetIdle(sellers)
	wait := []*saleLead{}
	want, _ := strconv.ParseInt(r.URL.Query().Get("dept"), 10, 64)
	for _, d := range depts {
		if want != 0 && d.ID != want {
			continue
		}
		l, err := slList(`dept_id=? AND seller_id IS NULL ORDER BY id DESC LIMIT 200`, d.ID)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		for _, x := range l {
			if at, ok := slAutoAt(d.Mode, x.CreatedAt); ok {
				x.AutoAt = at.Format(tsLayout)
			}
		}
		wait = append(wait, l...)
	}
	out := map[string]any{"depts": depts, "sellers": sellers, "wait": wait, "statuses": slStatusList(), "now": nowS(), "all": u.IsDirector()}
	if u.IsDirector() {
		ensureSalesStaff() // у только что добавленного продажника карточки ещё нет, а без неё его не поставить в отдел
		out["people"] = slPeople()
	}
	writeJSON(w, out)
}

type slPerson struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Head   bool   `json:"head"`
	DeptID int64  `json:"dept_id"`
	staff  int64
}

// slPeople: работающие продажники и руководители с отделом каждого (0 — отдела нет: лиды ему не раздаются).
func slPeople() []*slPerson {
	out := []*slPerson{}
	rows, err := db.Query(`SELECT u.id,u.name,u.role='rop',IFNULL(d.id,0),s.id FROM users u JOIN sp_staff s ON s.user_id=u.id
		LEFT JOIN sp_depts d ON d.id=s.dept_id AND d.archived=0
		WHERE u.active=1 AND u.deleted=0 AND u.role IN ('sales','rop') AND s.archived_from='' ORDER BY u.role<>'rop', u.name COLLATE NOCASE, u.id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		p := &slPerson{}
		if rows.Scan(&p.ID, &p.Name, &p.Head, &p.DeptID, &p.staff) == nil {
			out = append(out, p)
		}
	}
	return out
}

// slMoveWith: продажник перешёл в другой отдел — его клиенты переходят с ним. Записи разговоров остаются у прежнего
// руководителя: при нём они и были.
func slMoveWith(staff, dept int64) {
	db.Exec(`UPDATE sale_leads SET dept_id=? WHERE seller_id=(SELECT user_id FROM sp_staff WHERE id=?)
		AND EXISTS(SELECT 1 FROM sp_depts WHERE id=? AND kind IN ('sales','center'))`, dept, staff, dept)
}

// POST /api/leads/dept {id, name, people}: новый отдел продаж или состав прежнего. people — учётки тех, кто в отделе.
// Отдел тот же, что в зарплате и плане продаж.
func hSaleLeadDept(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		ID     int64   `json:"id"`
		Name   string  `json:"name"`
		People []int64 `json:"people"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.Name = spCleanText(in.Name, 200)
	if in.Name == "" {
		fail(w, 400, "Напиши название отдела")
		return
	}
	depts, err := slAllDepts()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if in.ID != 0 && slFind(depts, in.ID) == nil {
		fail(w, 404, "Отдел не найден")
		return
	}
	for _, d := range depts {
		if d.ID != in.ID && strings.EqualFold(d.Name, in.Name) {
			fail(w, 409, "Отдел с таким названием уже есть")
			return
		}
	}
	ensureSalesStaff()
	people := slPeople()
	for _, id := range in.People {
		if !slices.ContainsFunc(people, func(p *slPerson) bool { return p.ID == id }) {
			fail(w, 400, "В отдел можно поставить только продажника или руководителя отдела продаж")
			return
		}
	}
	slMu.Lock()
	defer slMu.Unlock()
	if in.ID == 0 { // такой отдел уже есть в «Зарплате», но без продажников: берём его, второй с тем же именем не заводим
		rows, err := db.Query(`SELECT id,name FROM sp_depts WHERE kind IN ('sales','center') AND archived=0`)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		for rows.Next() {
			var id int64
			var name string
			if rows.Scan(&id, &name) == nil && strings.EqualFold(name, in.Name) {
				in.ID = id
			}
		}
		rows.Close()
	}
	if in.ID == 0 {
		res, err := db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES(?,'sales',?)`, in.Name, nowS())
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		in.ID, _ = res.LastInsertId()
	} else if m := applyDept(in.ID, &deptIn{Name: &in.Name}); m != "" {
		fail(w, 400, m)
		return
	}
	db.Exec(`INSERT INTO sale_lead_depts(dept_id,mode) VALUES(?,?) ON CONFLICT(dept_id) DO NOTHING`, in.ID, slModeDef)
	for _, p := range people {
		want := p.DeptID
		if slices.Contains(in.People, p.ID) {
			want = in.ID
		} else if p.DeptID == in.ID {
			want = 0
		}
		if want != p.DeptID {
			if m := applyStaff(p.staff, &staffIn{DeptID: &want}); m != "" {
				fail(w, 500, p.Name+": "+m)
				return
			}
		}
	}
	auditDetail(r, fmt.Sprintf("%s, человек: %d", in.Name, len(in.People)))
	writeJSON(w, map[string]any{"id": in.ID})
}

// GET /api/leads/list?dept=&seller=&status=&q=&offset=: розданные лиды, по 100.
func hSaleLeadsList(w http.ResponseWriter, r *http.Request, u *User) {
	depts := slScope(w, u)
	if depts == nil {
		return
	}
	q := r.URL.Query()
	num := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return max(0, n) }
	var ids []string
	names := map[int64]string{}
	for _, d := range depts {
		if want := num("dept"); want == 0 || d.ID == want {
			ids = append(ids, strconv.FormatInt(d.ID, 10))
		}
	}
	if len(ids) == 0 {
		writeJSON(w, map[string]any{"rows": []int{}, "total": 0})
		return
	}
	where, args := `dept_id IN (`+strings.Join(ids, ",")+`) AND seller_id IS NOT NULL`, []any{}
	if s := num("seller"); s != 0 {
		where += ` AND seller_id=?`
		args = append(args, s)
	}
	switch st := q.Get("status"); {
	case st == "new":
		where += ` AND opened_at=''`
	case slStatusName(st) != "":
		where += ` AND opened_at<>'' AND status=?`
		args = append(args, st)
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		c, a := slFindCond(s)
		where, args = where+c, append(args, a...)
	}
	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sale_leads WHERE `+where, args...).Scan(&total); err != nil {
		fail(w, 500, err.Error())
		return
	}
	l, err := slList(where+` ORDER BY given_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, slPage, num("offset"))...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for _, x := range l {
		if _, ok := names[x.SellerID]; !ok {
			var n string
			db.QueryRow(`SELECT name FROM users WHERE id=?`, x.SellerID).Scan(&n)
			names[x.SellerID] = n
		}
		x.Seller = names[x.SellerID]
	}
	writeJSON(w, map[string]any{"rows": l, "total": total, "page": slPage})
}

// slFindCond: поиск по имени или телефону. name_lc — имя маленькими буквами: SQLite сам кириллицу не приводит.
func slFindCond(s string) (string, []any) {
	cond, args := `instr(name_lc,?)>0`, []any{strings.ToLower(s)}
	if d := onlyDigits(s); len(d) >= 3 {
		if len(d) > 10 && d[0] == '8' {
			d = "7" + d[1:]
		}
		cond += ` OR phone LIKE ?`
		args = append(args, "%"+d+"%")
	}
	return ` AND (` + cond + `)`, args
}

// slStatusList: разделы для экрана, «Новые» первыми.
func slStatusList() []map[string]string {
	st := []map[string]string{{"key": "new", "name": "Новые"}}
	for _, s := range slStatuses {
		st = append(st, map[string]string{"key": s.Key, "name": s.Name})
	}
	return st
}

// slOne: лид из отделов этого человека; nil — ответ с ошибкой уже отправлен.
func slOne(w http.ResponseWriter, r *http.Request, u *User) *saleLead {
	depts := slScope(w, u)
	if depts == nil {
		return nil
	}
	l, err := slScan(db.QueryRow(`SELECT `+slCols+` FROM sale_leads WHERE id=?`, pathID(r)))
	if err != nil || slFind(depts, l.DeptID) == nil {
		fail(w, 404, "Лид не найден")
		return nil
	}
	if l.SellerID != 0 {
		db.QueryRow(`SELECT name FROM users WHERE id=?`, l.SellerID).Scan(&l.Seller)
	}
	return l
}

// slTitle: как лид назван в журнале.
func slTitle(l *saleLead) string {
	if l.Name == "" {
		return l.Phone
	}
	return l.Name + ", " + l.Phone
}

// GET /api/leads/{id}: лид и что с ним было.
func hSaleLead(w http.ResponseWriter, r *http.Request, u *User) {
	l := slOne(w, r, u)
	if l == nil {
		return
	}
	hist := []map[string]string{}
	rows, err := db.Query(`SELECT g.at,IFNULL(u.name,''),g.what FROM sale_leads_log g LEFT JOIN users u ON u.id=g.by WHERE g.lead_id=? ORDER BY g.id DESC LIMIT 100`, l.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	for rows.Next() {
		var at, by, what string
		rows.Scan(&at, &by, &what)
		hist = append(hist, map[string]string{"at": at, "by": by, "what": what})
	}
	writeJSON(w, map[string]any{"lead": l, "log": hist})
}

type slForm struct {
	Name   string `json:"name"`
	Phone  string `json:"phone"`
	Text   string `json:"text"`
	Source string `json:"source"`
	DeptID int64  `json:"dept_id"`
}

// clean проверяет поля; телефон — только цифры, казахстанский с 7.
func (f *slForm) clean() string {
	f.Name = trunc(strings.Join(strings.Fields(f.Name), " "), 120)
	f.Text = trunc(strings.TrimSpace(f.Text), 2000)
	f.Source = trunc(strings.TrimSpace(f.Source), 60)
	f.Phone = digitsKZ(f.Phone)
	if n := len(f.Phone); n < 10 || n > 15 {
		return "Проверь телефон: например, +7 700 123 45 67"
	}
	return ""
}

// slTaken: этот телефон уже есть в лидах. Чужой отдел по имени не называем.
func slTaken(u *User, depts []*slDept, phone string, except int64) string {
	var id, dept, seller int64
	if db.QueryRow(`SELECT id,dept_id,IFNULL(seller_id,0) FROM sale_leads WHERE phone=? AND id<>?`, phone, except).Scan(&id, &dept, &seller) != nil {
		return ""
	}
	if slFind(depts, dept) == nil {
		return "Этот номер уже есть в лидах другого отдела"
	}
	if seller == 0 {
		return "Этот номер уже есть: лид ждёт раздачи"
	}
	var name string
	db.QueryRow(`SELECT name FROM users WHERE id=?`, seller).Scan(&name)
	return "Этот номер уже есть в лидах, продажник: " + name
}

// POST /api/leads: руководитель или директор добавляет лид вручную (пока не подключён бот).
func hSaleLeadAdd(w http.ResponseWriter, r *http.Request, u *User) {
	depts := slScope(w, u)
	if depts == nil {
		return
	}
	var f slForm
	if readJSON(r, &f) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if msg := f.clean(); msg != "" {
		fail(w, 400, msg)
		return
	}
	if f.DeptID == 0 && len(depts) == 1 {
		f.DeptID = depts[0].ID
	}
	if slFind(depts, f.DeptID) == nil {
		fail(w, 400, "Выбери отдел продаж")
		return
	}
	slMu.Lock()
	defer slMu.Unlock()
	if msg := slTaken(u, depts, f.Phone, 0); msg != "" {
		fail(w, 409, msg)
		return
	}
	res, err := db.Exec(`INSERT INTO sale_leads(dept_id,name,name_lc,phone,text,source,created_at,created_by) VALUES(?,?,?,?,?,?,?,?)`, f.DeptID, f.Name, strings.ToLower(f.Name), f.Phone, f.Text, f.Source, nowS(), u.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	slLog(db, id, u.ID, "Добавлен вручную")
	auditDetail(r, slTitle(&saleLead{Name: f.Name, Phone: fmtPhoneKZ(f.Phone)}))
	writeJSON(w, map[string]any{"id": id})
}

// PATCH /api/leads/{id}: имя, телефон, что написал; директор — ещё отдел (лид снова ждёт раздачи).
func hSaleLeadEdit(w http.ResponseWriter, r *http.Request, u *User) {
	l := slOne(w, r, u)
	if l == nil {
		return
	}
	var f slForm
	if readJSON(r, &f) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if msg := f.clean(); msg != "" {
		fail(w, 400, msg)
		return
	}
	depts, err := slDeptsOf(u)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	move := f.DeptID != 0 && f.DeptID != l.DeptID
	to := slFind(depts, f.DeptID)
	if move && (!u.IsDirector() || to == nil) {
		fail(w, 403, "В другой отдел лид передаёт директор")
		return
	}
	slMu.Lock()
	defer slMu.Unlock()
	if msg := slTaken(u, depts, f.Phone, l.ID); msg != "" {
		fail(w, 409, msg)
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`UPDATE sale_leads SET name=?,name_lc=?,phone=?,text=? WHERE id=?`, f.Name, strings.ToLower(f.Name), f.Phone, f.Text, l.ID); err == nil && move {
		_, err = tx.Exec(`UPDATE sale_leads SET dept_id=?,seller_id=NULL,given_at='',given_by=0,opened_at='',created_at=? WHERE id=?`, to.ID, nowS(), l.ID)
		slLog(tx, l.ID, u.ID, "Передан в отдел: "+to.Name)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, slTitle(l))
	writeJSON(w, map[string]any{"ok": true})
}

// DELETE /api/leads/{id}: ошибочный лид. Розданный удаляет только директор: у продажника с ним уже работа.
func hSaleLeadDelete(w http.ResponseWriter, r *http.Request, u *User) {
	l := slOne(w, r, u)
	if l == nil {
		return
	}
	slMu.Lock()
	defer slMu.Unlock()
	where := ` AND seller_id IS NULL`
	if u.IsDirector() {
		where = ``
	}
	res, err := db.Exec(`DELETE FROM sale_leads WHERE id=?`+where, l.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 403, "Лид уже у продажника. Удалить его может директор")
		return
	}
	db.Exec(`DELETE FROM sale_leads_log WHERE lead_id=?`, l.ID)
	auditDetail(r, slTitle(l))
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/leads/give {items:[{id,from}], seller}: отдать или передать. from — у кого лид был на экране.
func hSaleLeadGive(w http.ResponseWriter, r *http.Request, u *User) {
	depts := slScope(w, u)
	if depts == nil {
		return
	}
	var in struct {
		Items []struct {
			ID   int64 `json:"id"`
			From int64 `json:"from"`
		} `json:"items"`
		Seller int64 `json:"seller"`
	}
	if readJSON(r, &in) != nil || len(in.Items) == 0 || len(in.Items) > 500 {
		fail(w, 400, "Выбери лиды")
		return
	}
	slMu.Lock()
	defer slMu.Unlock()
	sellers, err := slSellers(depts)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	i := slices.IndexFunc(sellers, func(s *slSeller) bool { return s.ID == in.Seller && !s.Gone })
	if i < 0 {
		fail(w, 400, "Выбери продажника своего отдела")
		return
	}
	to := sellers[i]
	if !to.Sells {
		fail(w, 400, "Этот руководитель не продаёт. Чтобы отдавать ему лиды, поставь галочку «Тоже продаёт» у его должности в «Сотрудниках»")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	done, late := 0, 0
	for _, x := range in.Items {
		var dept int64
		if tx.QueryRow(`SELECT dept_id FROM sale_leads WHERE id=?`, x.ID).Scan(&dept) != nil || slFind(depts, dept) == nil {
			fail(w, 404, "Лид не найден")
			return
		}
		if dept != to.DeptID {
			fail(w, 400, "Продажник из другого отдела. В другой отдел лид передаёт директор")
			return
		}
		if x.From == to.ID {
			continue
		}
		ok, err := slGive(tx, x.ID, x.From, to.ID, u.ID, to.Name)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		if ok {
			done++
		} else {
			late++
		}
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, fmt.Sprintf("%s: %d", to.Name, done))
	writeJSON(w, map[string]any{"done": done, "late": late})
}

// POST /api/leads/{id}/status {status}
func hSaleLeadStatus(w http.ResponseWriter, r *http.Request, u *User) {
	if l := slOne(w, r, u); l != nil {
		slSetStatus(w, r, u, l)
	}
}

func slSetStatus(w http.ResponseWriter, r *http.Request, u *User, l *saleLead) {
	var in struct {
		Status string `json:"status"`
	}
	if readJSON(r, &in) != nil || slStatusName(in.Status) == "" {
		fail(w, 400, "Выбери статус")
		return
	}
	if l.SellerID == 0 {
		fail(w, 400, "Сначала отдай лид продажнику")
		return
	}
	if l.Status != in.Status {
		// сменил руководитель — лид уже разобран, «новым» у продажника он не висит
		res, err := db.Exec(`UPDATE sale_leads SET status=?,status_at=?,opened_at=CASE WHEN opened_at='' THEN ? ELSE opened_at END WHERE id=? AND seller_id=?`, in.Status, nowS(), nowS(), l.ID, l.SellerID)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			fail(w, 409, "Лид только что передали другому продажнику")
			return
		}
		slLog(db, l.ID, u.ID, "Статус: "+slStatusName(in.Status))
	}
	auditDetail(r, slTitle(l)+": "+slStatusName(in.Status))
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/leads/mode {dept_id, mode}: как раздаются лиды отдела.
func hSaleLeadMode(w http.ResponseWriter, r *http.Request, u *User) {
	depts := slScope(w, u)
	if depts == nil {
		return
	}
	var in struct {
		DeptID int64  `json:"dept_id"`
		Mode   string `json:"mode"`
	}
	if readJSON(r, &in) != nil || slModes[in.Mode] == "" {
		fail(w, 400, "Неверные данные")
		return
	}
	d := slFind(depts, in.DeptID)
	if d == nil {
		fail(w, 404, "Отдел не найден")
		return
	}
	if _, err := db.Exec(`INSERT INTO sale_lead_depts(dept_id,mode) VALUES(?,?) ON CONFLICT(dept_id) DO UPDATE SET mode=excluded.mode`, d.ID, in.Mode); err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, d.Name+": "+slModes[in.Mode])
	writeJSON(w, map[string]any{"ok": true})
}
