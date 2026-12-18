package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Student struct {
	ID           int64           `json:"id"`
	Refund       string          `json:"refund,omitempty"` // открытый возврат: new — ждёт юриста, work — у юриста (refunds.go)
	Name         string          `json:"name"`
	Phone        string          `json:"phone"`
	MotherName   string          `json:"mother_name"`
	MotherPhone  string          `json:"mother_phone"`
	FatherName   string          `json:"father_name"`
	FatherPhone  string          `json:"father_phone"`
	University   string          `json:"university"`
	City         string          `json:"city"`    // город вуза
	Program      string          `json:"program"` // программа обучения: языковой, бакалавриат …
	Intake       string          `json:"intake"`  // набор: «сентябрь 2027»
	Wish         string          `json:"wish"`
	Manager      string          `json:"manager"`
	Kandas       bool            `json:"kandas"`
	Minor        bool            `json:"minor"`
	School       bool            `json:"school"` // ещё учится в школе: справка из школы и табель за 11 класс
	Stage        int             `json:"stage"`
	Sub          int             `json:"sub"`
	OwnerID      *int64          `json:"owner_id"`
	CollectorID  *int64          `json:"collector_id"`
	StageSince   string          `json:"stage_since"`
	Deadline     string          `json:"deadline"`
	Checks       map[string]bool `json:"checks"`
	InvUniv      string          `json:"inv_univ"`
	InvNo        string          `json:"inv_no"`
	InvReg       string          `json:"inv_reg"`
	InvPay       string          `json:"inv_pay"`
	InvArr       string          `json:"inv_arr"`
	Flight       string          `json:"flight"`
	GroupID      *int64          `json:"group_id"`
	Graduated    *int            `json:"graduated"`
	Archived     bool            `json:"archived"`
	CreatedAt    string          `json:"created_at"`
	UpdatedAt    string          `json:"updated_at"`
	Price        int             `json:"price"`                   // сумма договора, видит только директор
	DirNote      string          `json:"dir_note"`                // заметка директора
	Pay          string          `json:"pay,omitempty"`           // статус оплаты по договору — только директору
	Debt         int64           `json:"debt,omitempty"`          // долг по договору — только директору
	ContractNo   string          `json:"contract_no,omitempty"`   // № договора последней сделки (studsync.go fillContracts)
	ContractDate string          `json:"contract_date,omitempty"` // её дата — список «Студенты» сверху новые договоры
	Paid         int64           `json:"paid,omitempty"`          // оплачено по сделкам — только директору

	// вычисляемые
	Days       int      `json:"days"`
	DaysLeft   *int     `json:"days_left"`
	RetPending bool     `json:"ret_pending"`
	Slots      []string `json:"slots"`           // какие слоты загружены
	Need       []string `json:"need"`            // какие слоты нужны на текущем этапе и ещё не загружены
	LastAct    string   `json:"last_act"`        // последнее действие по студенту (любое: данные, документ, комментарий, этап)
	Idle       int      `json:"idle"`            // рабочих дней без действий
	Forgotten  bool     `json:"forgotten"`       // «забытый клиент»
	Photo      string   `json:"photo,omitempty"` // отметка фото 3×4 из документов — аватарка в списке (stphoto.go)
	photoPath  string   // файл этого фото; наружу не отдаётся
}

const studentCols = `id,name,phone,mother_name,mother_phone,father_name,father_phone,university,wish,manager,kandas,minor,stage,sub,owner_id,collector_id,stage_since,deadline,checks,inv_univ,inv_no,inv_reg,inv_pay,inv_arr,flight,group_id,graduated,archived,created_at,updated_at,price,dir_note,city,program,intake,school`

type scanner interface{ Scan(...any) error }

func scanStudent(r scanner) (*Student, error) {
	s := &Student{}
	var kandas, minor, archived, school int
	var checks string
	var owner, collector, group sql.NullInt64
	var grad sql.NullInt64
	err := r.Scan(&s.ID, &s.Name, &s.Phone, &s.MotherName, &s.MotherPhone, &s.FatherName, &s.FatherPhone, &s.University, &s.Wish, &s.Manager,
		&kandas, &minor, &s.Stage, &s.Sub, &owner, &collector, &s.StageSince, &s.Deadline, &checks, &s.InvUniv, &s.InvNo, &s.InvReg, &s.InvPay, &s.InvArr,
		&s.Flight, &group, &grad, &archived, &s.CreatedAt, &s.UpdatedAt, &s.Price, &s.DirNote, &s.City, &s.Program, &s.Intake, &school)
	if err != nil {
		return nil, err
	}
	s.Kandas, s.Minor, s.Archived, s.School = kandas == 1, minor == 1, archived == 1, school == 1
	if owner.Valid {
		s.OwnerID = &owner.Int64
	}
	if collector.Valid {
		s.CollectorID = &collector.Int64
	}
	if group.Valid {
		s.GroupID = &group.Int64
	}
	if grad.Valid {
		g := int(grad.Int64)
		s.Graduated = &g
	}
	s.Checks = map[string]bool{}
	json.Unmarshal([]byte(checks), &s.Checks)
	s.Days = int(now().Sub(parseTS(s.StageSince)).Hours() / 24)
	if d, ok := parseDay(s.Deadline); ok && !s.Archived {
		t, _ := parseDay(todayS())
		n := int(d.Sub(t).Hours() / 24)
		s.DaysLeft = &n
	}
	return s, nil
}

// Какие поля студента видит каждая должность. Всё остальное приходит пустым.
// Директор видит всё. Главный принцип: каждый знает только то, что нужно для его работы.
var roleFields = map[string][]string{
	"docs":   {"phone", "mother_name", "mother_phone", "father_name", "father_phone", "university", "city", "program", "intake", "wish", "manager"},
	"apply":  {"phone", "university", "city", "program", "intake", "wish", "inv_univ", "inv_no", "inv_reg", "inv_pay", "inv_arr"},
	"visa":   {"phone", "mother_name", "mother_phone", "father_name", "father_phone", "inv_univ", "inv_no", "inv_reg", "inv_arr", "flight"}, // + билеты и вылет
	"travel": {"phone", "mother_name", "mother_phone", "father_name", "father_phone", "inv_univ", "inv_arr", "flight"},
	"study":  {"phone", "mother_name", "mother_phone", "father_name", "father_phone", "inv_univ", "inv_arr"},
}

// seeAllFields — что видит сотрудник с «Видит всех студентов» сверх своей должности:
// контакты, вуз, приглашение, рейс. Сумма договора, оплаты и заметки директора — только директору.
var seeAllFields = []string{"phone", "mother_name", "mother_phone", "father_name", "father_phone", "university", "city", "program", "intake", "wish", "manager", "inv_univ", "inv_no", "inv_reg", "inv_arr", "flight"}

// fieldsOf — поля студента, которые сотрудник видит (менять это не разрешает)
func fieldsOf(u *User) []string {
	f := roleFields[u.Role]
	if !u.SeeAll {
		return f
	}
	have := map[string]bool{}
	out := []string{}
	for _, x := range append(append([]string{}, f...), seeAllFields...) {
		if !have[x] {
			have[x] = true
			out = append(out, x)
		}
	}
	return out
}

func visibleFields(u *User) []string {
	if u.IsDirector() {
		return []string{"phone", "mother_name", "mother_phone", "father_name", "father_phone", "university", "city", "program", "intake", "wish", "manager", "inv_univ", "inv_no", "inv_reg", "inv_pay", "inv_arr", "flight", "price", "dir_note"}
	}
	f := fieldsOf(u)
	if f == nil {
		return []string{}
	}
	if u.StudMoney {
		f = append(append([]string{}, f...), "price") // «Видит сумму договора и оплаты» (studaccess.go)
	}
	return f
}

func redact(u *User, s *Student) {
	if u.IsDirector() {
		return
	}
	ok := map[string]bool{}
	for _, f := range fieldsOf(u) {
		ok[f] = true
	}
	clr := func(f string, p *string) {
		if !ok[f] {
			*p = ""
		}
	}
	clr("phone", &s.Phone)
	clr("mother_name", &s.MotherName)
	clr("mother_phone", &s.MotherPhone)
	clr("father_name", &s.FatherName)
	clr("father_phone", &s.FatherPhone)
	clr("university", &s.University)
	clr("city", &s.City)
	clr("program", &s.Program)
	clr("intake", &s.Intake)
	clr("wish", &s.Wish)
	clr("manager", &s.Manager)
	clr("inv_univ", &s.InvUniv)
	clr("inv_no", &s.InvNo)
	clr("inv_reg", &s.InvReg)
	clr("inv_pay", &s.InvPay)
	clr("inv_arr", &s.InvArr)
	clr("flight", &s.Flight)
	s.DirNote = ""
	if !u.StudMoney { // «Видит сумму договора и оплаты» (studaccess.go)
		s.Price, s.Pay, s.Debt, s.Paid = 0, "", 0, 0
	}
}

func loadStudent(id int64) (*Student, error) {
	s, err := scanStudent(db.QueryRow(`SELECT `+studentCols+` FROM students WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	fillSlots([]*Student{s})
	return s, nil
}

func fillSlots(list []*Student) {
	if len(list) == 0 {
		return
	}
	idx := map[int64]*Student{}
	ids := make([]string, 0, len(list))
	for _, s := range list {
		idx[s.ID] = s
		ids = append(ids, strconv.FormatInt(s.ID, 10))
		s.Slots = []string{}
	}
	// приглашение и JW202 студента — документы выбранной заявки в вуз (apps.go)
	rows, err := db.Query(`SELECT DISTINCT student_id, slot FROM docs d WHERE student_id IN (` + strings.Join(ids, ",") + `) AND ` + docOfStudent)
	if err == nil {
		for rows.Next() {
			var sid int64
			var slot string
			rows.Scan(&sid, &slot)
			idx[sid].Slots = append(idx[sid].Slots, slot)
		}
		rows.Close()
	}
	rows, err = db.Query(`SELECT DISTINCT student_id FROM returns WHERE status='pending' AND student_id IN (` + strings.Join(ids, ",") + `)`)
	if err == nil {
		for rows.Next() {
			var sid int64
			rows.Scan(&sid)
			idx[sid].RetPending = true
		}
		rows.Close()
	}
	in := strings.Join(ids, ",")
	fillPhotos(idx, in)
	rows, err = db.Query(`SELECT student_id, MAX(at) FROM (
		SELECT student_id, created_at AS at FROM history WHERE student_id IN (` + in + `)
		UNION ALL SELECT student_id, created_at FROM comments WHERE student_id IN (` + in + `)
		UNION ALL SELECT student_id, uploaded_at FROM docs WHERE student_id IN (` + in + `)) GROUP BY student_id`)
	if err == nil {
		for rows.Next() {
			var sid int64
			var at string
			rows.Scan(&sid, &at)
			idx[sid].LastAct = at
		}
		rows.Close()
	}
	limit := settingInt("forgot_days")
	for _, s := range list {
		s.Need = missing(s, s.Stage)
		if s.UpdatedAt > s.LastAct {
			s.LastAct = s.UpdatedAt
		}
		s.Idle = workdaysSince(parseTS(s.LastAct))
		// учащихся (этап «Учится») не подсвечиваем: они годами без действий, это нормально
		s.Forgotten = limit > 0 && !s.Archived && s.Stage < StStudy && s.Idle >= limit
	}
}

// Сколько рабочих дней (пн–пт) прошло с момента t до сегодня.
func workdaysSince(t time.Time) int {
	if t.IsZero() {
		return 0
	}
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	today, _ := parseDay(todayS())
	n := 0
	for d.Before(today) && n < 1000 {
		d = d.AddDate(0, 0, 1)
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			n++
		}
	}
	return n
}

func (s *Student) has(slot string) bool {
	for _, x := range s.Slots {
		if x == slot {
			return true
		}
	}
	return false
}

func slotNeeded(s *Student, sl *Slot) bool {
	if !sl.Required {
		return false
	}
	switch sl.Cond {
	case "kandas":
		return s.Kandas
	case "minor":
		return s.Minor
	case "school":
		return s.School
	}
	return true
}

// Обязательные документы этапа, которых ещё нет.
func missing(s *Student, stage int) []string {
	out := []string{}
	for i := range Slots {
		sl := &Slots[i]
		if sl.Stage == stage && slotNeeded(s, sl) && !s.has(sl.Key) {
			out = append(out, sl.Key)
		}
	}
	return out
}

func requiredSlots(s *Student, stage int) []string {
	out := []string{}
	for i := range Slots {
		if Slots[i].Stage == stage && slotNeeded(s, &Slots[i]) {
			out = append(out, Slots[i].Key)
		}
	}
	return out
}

// ---------- права ----------

func eqID(p *int64, id int64) bool { return p != nil && *p == id }

func canSee(u *User, s *Student) bool {
	if u.IsDirector() || eqID(s.OwnerID, u.ID) || (u.Role == "docs" && eqID(s.CollectorID, u.ID)) {
		return true
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM returns WHERE student_id=? AND to_user=? AND status='pending'`, s.ID, u.ID).Scan(&n)
	return n > 0
}

// canView — можно открыть карточку и документы: свои студенты, а у кого директор включил
// «Видит всех студентов» — любой не архивный. Менять можно только по canSee / canAct.
func canView(u *User, s *Student) bool {
	return canSee(u, s) || (u.SeeAll && !s.Archived)
}

func canAct(u *User, s *Student) bool {
	return u.IsDirector() || (eqID(s.OwnerID, u.ID) && !s.Archived)
}

// Почему «Готово» пока нельзя нажать ("" — можно).
func doneBlock(s *Student) string {
	if s.Archived {
		return "Студент в архиве"
	}
	if s.RetPending {
		return "Ждём ответа на возврат"
	}
	switch s.Stage {
	case StDocs:
		if m := missing(s, StDocs); len(m) > 0 {
			return fmt.Sprintf("Не хватает документов: %d", len(m))
		}
	case StApply:
		if s.Sub < 3 {
			return "Сначала дойди до колонки «Приглашение пришло»"
		}
		// студент едет в выбранный вуз: у его заявки должны быть приглашение и JW202 (apps.go)
		var miss []string
		var univ string
		if db.QueryRow(`SELECT univ FROM applications WHERE student_id=? AND chosen=1`, s.ID).Scan(&univ) != nil {
			miss = append(miss, "выбранный вуз (в «Заявках в вузы» нажми «Выбрать этот вуз»)")
		} else {
			if !s.has("adm") {
				miss = append(miss, "приглашение от «"+univ+"»")
			}
			if !s.has("jw") {
				miss = append(miss, "JW202 от «"+univ+"»")
			}
		}
		if !s.Checks["achk"] {
			miss = append(miss, "отметка проверки")
		}
		if len(miss) > 0 {
			return "Не хватает: " + strings.Join(miss, ", ")
		}
	case StVisa:
		if s.Sub < 4 {
			return "Сначала дойди до колонки «Виза получена»"
		}
		if !s.has("v4") {
			return "Сначала загрузи скан готовой визы"
		}
	case StTravel:
		if !s.has("tk") {
			return "Сначала загрузи билет"
		}
		for _, k := range []string{"e0", "e1", "e2", "e3"} {
			if !s.Checks[k] {
				return "Отметь все пункты чек-листа"
			}
		}
	case StStudy:
		return "Это последний этап: отметь «окончил» или «не окончил»"
	}
	return ""
}

// ---------- сроки ----------

func addWorkdays(t time.Time, n int) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	for n > 0 {
		d = d.AddDate(0, 0, 1)
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			n--
		}
	}
	return d
}

func deadlineFor(s *Student, stage int) string {
	switch stage {
	case StDocs:
		return addWorkdays(now(), settingInt("dl_docs")).Format(dayLayout)
	case StApply:
		return s.InvReg
	case StVisa:
		return now().AddDate(0, 0, settingInt("dl_visa")).Format(dayLayout)
	case StTravel:
		return now().AddDate(0, 0, settingInt("dl_travel")).Format(dayLayout)
	}
	return ""
}

// Кому отдать студента на этапе: сотрудник этой роли с наименьшей загрузкой.
func pickOwner(stage int) *int64 {
	if stage < 0 || stage >= len(StageRole) {
		return nil
	}
	var id int64
	err := db.QueryRow(`SELECT u.id FROM users u WHERE u.role=? AND u.active=1
		ORDER BY (SELECT COUNT(*) FROM students s WHERE s.owner_id=u.id AND s.archived=0), u.id LIMIT 1`, StageRole[stage]).Scan(&id)
	if err != nil {
		return nil
	}
	return &id
}

func moveTo(s *Student, stage, sub int, owner *int64, by int64, action string) error {
	s.Stage = stage
	dl := deadlineFor(s, stage)
	var ownerV any
	if owner != nil {
		ownerV = *owner
	}
	_, err := db.Exec(`UPDATE students SET stage=?, sub=?, owner_id=?, stage_since=?, deadline=?, updated_at=? WHERE id=?`,
		stage, sub, ownerV, nowS(), dl, nowS(), s.ID)
	if err != nil {
		return err
	}
	db.Exec(`INSERT INTO handoffs(student_id,stage,owner_id,at) VALUES(?,?,?,?)`, s.ID, stage, ownerV, nowS())
	addHistory(s.ID, by, action)
	return nil
}

// ---------- обработчики ----------

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

// Загружает студента и проверяет, что пользователь его видит.
func studentFor(w http.ResponseWriter, r *http.Request, u *User) *Student {
	s, err := loadStudent(pathID(r))
	if err != nil || !canSee(u, s) {
		fail(w, 404, "Студент не найден")
		return nil
	}
	return s
}

// studentForEdit — для правки данных, комментария и загрузки документа: ещё и чужой студент у сотрудника с доступом
// «Смотреть и менять всех» (studaccess.go). Этапы, «Готово», возврат и удаление идут через studentFor.
func studentForEdit(w http.ResponseWriter, r *http.Request, u *User) *Student {
	s, err := loadStudent(pathID(r))
	if err != nil || !(canSee(u, s) || studEditOK(u, s)) {
		fail(w, 404, "Студент не найден")
		return nil
	}
	return s
}

func hStudents(w http.ResponseWriter, r *http.Request, u *User) {
	scope := r.URL.Query().Get("scope")
	var rows *sql.Rows
	var err error
	switch {
	case u.IsDirector() && scope == "archive":
		rows, err = db.Query(`SELECT ` + studentCols + ` FROM students WHERE archived=1 ORDER BY updated_at DESC`)
	case u.IsDirector() && scope != "mine":
		rows, err = db.Query(`SELECT ` + studentCols + ` FROM students WHERE archived=0 ORDER BY id DESC`)
	case u.SeeAll && scope == "all": // директор разрешил смотреть всех
		rows, err = db.Query(`SELECT ` + studentCols + ` FROM students WHERE archived=0 ORDER BY id DESC`)
	case scope == "collected":
		rows, err = db.Query(`SELECT `+studentCols+` FROM students WHERE collector_id=? AND NOT (stage=0 AND owner_id=?) ORDER BY updated_at DESC`, u.ID, u.ID)
	default:
		rows, err = db.Query(`SELECT `+studentCols+` FROM students WHERE owner_id=? AND archived=0 ORDER BY id DESC`, u.ID)
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	list := []*Student{}
	for rows.Next() {
		s, err := scanStudent(rows)
		if err == nil {
			list = append(list, s)
		}
	}
	rows.Close()
	fillSlots(list)
	fillContracts(list) // № договора последней сделки — в строке списка справа от имени
	if seesMoney(u) {
		fillPay(list)
	}
	if rf := refundOpenMap(); len(rf) > 0 { // «у юриста» на карточках доски
		for _, s := range list {
			s.Refund = rf[s.ID]
		}
	}
	for _, s := range list {
		redact(u, s)
	}
	// Бота в «Собранных» не видит, на каком этапе студент.
	if scope == "collected" && !u.IsDirector() {
		out := make([]map[string]any, 0, len(list))
		for _, s := range list {
			out = append(out, map[string]any{"id": s.ID, "name": s.Name, "university": s.University, "updated_at": s.UpdatedAt, "slots": s.Slots, "kandas": s.Kandas, "minor": s.Minor, "school": s.School})
		}
		writeJSON(w, out)
		return
	}
	writeJSON(w, list)
}

type DocRow struct {
	ID      int64  `json:"id"`
	Slot    string `json:"slot"`
	Version int    `json:"version"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Mime    string `json:"mime"`
	By      string `json:"by"`
	At      string `json:"at"`
	App     int64  `json:"app"` // приглашение и JW202: к какой заявке в вуз (0 — не к заявке)
}

func hStudent(w http.ResponseWriter, r *http.Request, u *User) {
	s, err := loadStudent(pathID(r))
	if err != nil || !canView(u, s) {
		fail(w, 404, "Студент не найден")
		return
	}
	viewOnly := !canSee(u, s) && !studEditOK(u, s)
	lb := labels()
	seeApps := canSeeApps(u, s)
	chosen := chosenAppID(s.ID)
	docs := []DocRow{}
	rows, _ := db.Query(`SELECT id,slot,version,orig_name,size,mime,uploaded_by,uploaded_at,src_by,app_id FROM docs WHERE student_id=? ORDER BY slot, app_id, version DESC`, s.ID)
	for rows.Next() {
		var d DocRow
		var by int64
		var src string
		rows.Scan(&d.ID, &d.Slot, &d.Version, &d.Name, &d.Size, &d.Mime, &by, &d.At, &src, &d.App)
		if d.App != 0 && d.App != chosen && !seeApps {
			continue // приглашения других вузов видят только те, кому видны заявки
		}
		d.By = lb[by]
		if src != "" { // перенесён из Бугмашины: показываем, кто загрузил там
			d.By = src + " (в Бугмашине)"
		}
		docs = append(docs, d)
	}
	rows.Close()

	type item struct {
		ID   int64  `json:"id"`
		Who  string `json:"who"`
		Text string `json:"text"`
		At   string `json:"at"`
	}
	comments := []item{}
	rows, _ = db.Query(`SELECT id,user_id,text,created_at FROM comments WHERE student_id=? ORDER BY id`, s.ID)
	for rows.Next() {
		var c item
		var uid int64
		rows.Scan(&c.ID, &uid, &c.Text, &c.At)
		c.Who = lb[uid]
		comments = append(comments, c)
	}
	rows.Close()
	hist := []item{}
	if u.IsDirector() {
		rows, _ = db.Query(`SELECT id,user_id,action,created_at FROM history WHERE student_id=? ORDER BY id DESC`, s.ID)
		for rows.Next() {
			var c item
			var uid int64
			rows.Scan(&c.ID, &uid, &c.Text, &c.At)
			c.Who = lb[uid]
			hist = append(hist, c)
		}
		rows.Close()
	}
	var groupName string
	if s.GroupID != nil {
		db.QueryRow(`SELECT name FROM groups_ WHERE id=?`, *s.GroupID).Scan(&groupName)
	}
	var retTo *int64
	if s.Stage >= 1 && s.Stage <= 3 {
		retTo = prevOwner(s)
	}
	block := doneBlock(s)
	nextName := ""
	if s.Stage < StStudy {
		nextName = userLabel(pickOwner(s.Stage + 1))
	}
	out := map[string]any{
		"student": s, "docs": docs, "comments": comments, "history": hist, "group": groupName,
		"owner_name": userLabel(s.OwnerID), "collector_name": userLabel(s.CollectorID),
		"can_act": canAct(u, s), "done_block": block, "next_name": nextName,
		"can_return": canAct(u, s) && s.Stage >= 1 && s.Stage <= 3 && !s.RetPending,
		"return_to":  userLabel(retTo),
		"required":   requiredSlots(s, s.Stage),
		"fields":     visibleFields(u),
		"view_only":  viewOnly, // чужой студент: только смотреть
		"chosen_app": chosen,   // выбранная заявка в вуз: её приглашение и JW202 — документы студента
	}
	if seeApps { // заявки в вузы (apps.go)
		out["apps"] = loadApps(s.ID)
		out["apps_edit"] = canEditApps(u, s)
		out["apps_choose"] = canChooseApp(u, s)
	}
	if canApplyNote(u, s) { // закрытая заметка подачи: сама заметка — только по кнопке «Показать»
		out["note_ok"] = true
		out["note_set"] = applyNoteSet(s.ID)
	}
	if seesMoney(u) {
		out["deals"] = studentDeals(s.ID)
	}
	out["stud_edit"] = studEditOK(u, s)              // данные и документы чужого студента (studaccess.go)
	out["up_all"] = adminFull(u) || studEditOK(u, s) // во вкладке «Документы» можно прикрепить любой документ
	out["doc_del"] = adminFull(u)                    // удалить документ — только учётка «Администратор»
	fillContracts([]*Student{s})
	out["refund"] = refundInfo(u, s) // возврат у юриста и кнопки «Отправить юристу», «Взять», «Закрыть» (refunds.go)
	redact(u, s)
	// у сотрудников не показываем этапы и историю
	if !u.IsDirector() {
		delete(out, "history")
	}
	writeJSON(w, out)
}

func prevOwner(s *Student) *int64 {
	var id sql.NullInt64
	if db.QueryRow(`SELECT owner_id FROM handoffs WHERE student_id=? AND stage=? AND owner_id IS NOT NULL ORDER BY id DESC LIMIT 1`, s.ID, s.Stage-1).Scan(&id) == nil && id.Valid {
		var active int
		if db.QueryRow(`SELECT active FROM users WHERE id=?`, id.Int64).Scan(&active) == nil && active == 1 {
			return &id.Int64
		}
	}
	return pickOwner(s.Stage - 1)
}

type studentIn struct {
	Name        *string `json:"name"`
	Phone       *string `json:"phone"`
	MotherName  *string `json:"mother_name"`
	MotherPhone *string `json:"mother_phone"`
	FatherName  *string `json:"father_name"`
	FatherPhone *string `json:"father_phone"`
	University  *string `json:"university"`
	City        *string `json:"city"`
	Program     *string `json:"program"`
	Intake      *string `json:"intake"`
	Wish        *string `json:"wish"`
	Manager     *string `json:"manager"`
	Kandas      *bool   `json:"kandas"`
	Minor       *bool   `json:"minor"`
	School      *bool   `json:"school"`
	InvUniv     *string `json:"inv_univ"`
	InvNo       *string `json:"inv_no"`
	InvReg      *string `json:"inv_reg"`
	InvPay      *string `json:"inv_pay"`
	InvArr      *string `json:"inv_arr"`
	Flight      *string `json:"flight"`
	Stage       *int    `json:"stage"`
	OwnerID     *int64  `json:"owner_id"`
	Price       *int    `json:"price"`
	DirNote     *string `json:"dir_note"`
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func hCreateStudent(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsDirector() && u.Role != "docs" {
		fail(w, 403, "Студентов добавляет сбор документов или директор")
		return
	}
	var in studentIn
	if readJSON(r, &in) != nil || in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		fail(w, 400, "Укажи имя студента")
		return
	}
	stage := StDocs
	var owner *int64 = &u.ID
	var collector *int64
	if u.Role == "docs" {
		collector = &u.ID
	}
	if u.IsDirector() {
		if in.Stage != nil && *in.Stage >= 0 && *in.Stage <= StStudy {
			stage = *in.Stage
		}
		owner = in.OwnerID
		if owner == nil {
			owner = pickOwner(stage)
		}
		if stage == StDocs {
			collector = owner
		}
	}
	res, err := db.Exec(`INSERT INTO students(name,stage_since,created_at,updated_at,collector_id) VALUES(?,?,?,?,?)`, strings.TrimSpace(*in.Name), nowS(), nowS(), nowS(), collector)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	applyStudent(id, &in, u, true)
	s, _ := loadStudent(id)
	moveTo(s, stage, 0, owner, u.ID, "Добавлен в программу: этап «"+StageNames[stage]+"», ответственный "+userLabel(owner))
	writeJSON(w, map[string]any{"id": id})
}

func applyStudent(id int64, in *studentIn, u *User, isNew bool) string {
	s, err := loadStudent(id)
	if err != nil {
		return "Студент не найден"
	}
	ed := studEditOK(u, s) // доступ «Смотреть и менять всех» (studaccess.go)
	info := isNew || u.IsDirector() || (u.Role == "docs" && (eqID(s.OwnerID, u.ID) || eqID(s.CollectorID, u.ID))) || ed
	inv := u.IsDirector() || (u.Role == "apply" && eqID(s.OwnerID, u.ID)) || ed
	flight := u.IsDirector() || ((u.Role == "travel" || u.Role == "visa") && eqID(s.OwnerID, u.ID)) || ed
	set := func(col string, v *string, ok bool) {
		if v != nil && ok {
			db.Exec(`UPDATE students SET `+col+`=? WHERE id=?`, strings.TrimSpace(*v), id)
		}
	}
	if in.Name != nil && info && strings.TrimSpace(*in.Name) == "" {
		return "Имя не может быть пустым"
	}
	set("name", in.Name, info)
	set("phone", in.Phone, info)
	set("mother_name", in.MotherName, info)
	set("mother_phone", in.MotherPhone, info)
	set("father_name", in.FatherName, info)
	set("father_phone", in.FatherPhone, info)
	set("university", in.University, info || inv)
	set("city", in.City, info || inv)
	set("program", in.Program, info || inv)
	set("intake", in.Intake, info || inv)
	set("wish", in.Wish, info)
	set("manager", in.Manager, info)
	if in.Kandas != nil && info {
		db.Exec(`UPDATE students SET kandas=? WHERE id=?`, b2i(*in.Kandas), id)
	}
	if in.Minor != nil && info {
		db.Exec(`UPDATE students SET minor=? WHERE id=?`, b2i(*in.Minor), id)
	}
	if in.School != nil && info {
		db.Exec(`UPDATE students SET school=? WHERE id=?`, b2i(*in.School), id)
	}
	set("inv_univ", in.InvUniv, inv)
	set("inv_no", in.InvNo, inv)
	set("inv_pay", in.InvPay, inv)
	set("inv_arr", in.InvArr, inv)
	if in.InvReg != nil && inv {
		v := strings.TrimSpace(*in.InvReg)
		if _, ok := parseDay(v); v != "" && !ok {
			return "Неверная дата регистрации"
		}
		db.Exec(`UPDATE students SET inv_reg=? WHERE id=?`, v, id)
		if s.Stage == StApply {
			db.Exec(`UPDATE students SET deadline=? WHERE id=?`, v, id)
		}
	}
	if inv && (in.InvUniv != nil || in.InvNo != nil || in.InvReg != nil || in.InvPay != nil || in.InvArr != nil) {
		syncChosenFromStudent(id, u.ID) // данные приглашения — те же и в выбранной заявке в вуз (apps.go)
	}
	set("flight", in.Flight, flight)
	set("dir_note", in.DirNote, u.IsDirector())
	if in.Price != nil && u.IsDirector() {
		if *in.Price < 0 {
			return "Сумма не может быть меньше нуля"
		}
		db.Exec(`UPDATE students SET price=? WHERE id=?`, *in.Price, id)
	}
	db.Exec(`UPDATE students SET updated_at=? WHERE id=?`, nowS(), id)
	if !isNew {
		if now, err := loadStudent(id); err == nil {
			syncFromStudent(s, now, u) // те же ФИО, телефон, программа — в сделках и карточке клиента (studsync.go)
		}
	}
	return ""
}

func hUpdateStudent(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentForEdit(w, r, u)
	if s == nil {
		return
	}
	if !canAct(u, s) && !(u.Role == "docs" && eqID(s.CollectorID, u.ID)) && !studEditOK(u, s) {
		fail(w, 403, "Нет прав менять этого студента")
		return
	}
	var in studentIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if m := applyStudent(s.ID, &in, u, false); m != "" {
		fail(w, 400, m)
		return
	}
	addHistory(s.ID, u.ID, "Изменены данные студента")
	writeJSON(w, map[string]any{"ok": true})
}

func hCheck(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	var in struct {
		Key   string `json:"key"`
		Value bool   `json:"value"`
	}
	readJSON(r, &in)
	c := checkByKey(in.Key)
	if c == nil || !canAct(u, s) || (!u.IsDirector() && c.Stage != s.Stage) {
		fail(w, 403, "Нельзя отметить этот пункт")
		return
	}
	s.Checks[in.Key] = in.Value
	b, _ := json.Marshal(s.Checks)
	db.Exec(`UPDATE students SET checks=?, updated_at=? WHERE id=?`, string(b), nowS(), s.ID)
	mark := "снята отметка"
	if in.Value {
		mark = "отмечено"
	}
	addHistory(s.ID, u.ID, mark+": "+c.Title)
	writeJSON(w, map[string]any{"ok": true})
}

// Переход между колонками внутри этапа (Аружан, Дулат).
func hSub(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	if !canAct(u, s) || s.RetPending {
		fail(w, 403, "Сейчас нельзя двигать этого студента")
		return
	}
	var in struct {
		Sub int `json:"sub"`
	}
	readJSON(r, &in)
	cols := StageCols[s.Stage]
	if len(cols) == 0 || in.Sub < 0 || in.Sub >= len(cols) {
		fail(w, 400, "Неверная колонка")
		return
	}
	if s.Stage == StApply && in.Sub >= 2 && s.Sub < 2 && !u.IsDirector() {
		for _, k := range []string{"a0", "a1", "a2", "a3"} {
			if !s.Checks[k] {
				fail(w, 400, "Сначала отметь все пункты подачи")
				return
			}
		}
	}
	db.Exec(`UPDATE students SET sub=?, updated_at=? WHERE id=?`, in.Sub, nowS(), s.ID)
	addHistory(s.ID, u.ID, "Колонка: «"+cols[in.Sub].Title+"»")
	writeJSON(w, map[string]any{"ok": true})
}

func hDone(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "st", pathID(r))() // двойное нажатие не проходит дважды (keylock.go)
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	if !canAct(u, s) {
		fail(w, 403, "Это не твой студент")
		return
	}
	if b := doneBlock(s); b != "" {
		fail(w, 400, b)
		return
	}
	next := s.Stage + 1
	owner := pickOwner(next)
	// следующий этап ведёт тот же отдел (виза → билеты и вылет) — студент остаётся у того же сотрудника
	if s.OwnerID != nil {
		var role string
		db.QueryRow(`SELECT role FROM users WHERE id=? AND active=1`, *s.OwnerID).Scan(&role)
		for _, st := range roleStages(role) {
			if st == next && role != "" {
				o := *s.OwnerID
				owner = &o
			}
		}
	}
	from := StageNames[s.Stage]
	fromStage, fromOwner := s.Stage, s.OwnerID
	if err := moveTo(s, next, 0, owner, u.ID, fmt.Sprintf("Готово: «%s» → «%s», передан: %s", from, StageNames[next], userLabel(owner))); err != nil {
		fail(w, 500, err.Error())
		return
	}
	feedStageEvent(s.ID, fromStage, next, fromOwner, owner, u.ID) // событие в ленте (feed.go)
	writeJSON(w, map[string]any{"ok": true, "to": userLabel(owner)})
}

func hReturn(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "st", pathID(r))() // двойное нажатие не проходит дважды (keylock.go)
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	readJSON(r, &in)
	in.Reason = strings.TrimSpace(in.Reason)
	if !canAct(u, s) || s.Stage < 1 || s.Stage > 3 || s.RetPending {
		fail(w, 403, "Сейчас вернуть нельзя")
		return
	}
	if in.Reason == "" {
		fail(w, 400, "Напиши причину возврата")
		return
	}
	to := prevOwner(s)
	if to == nil {
		fail(w, 400, "Некому вернуть: нет сотрудника на предыдущем шаге")
		return
	}
	from := u.ID
	if s.OwnerID != nil {
		from = *s.OwnerID
	}
	db.Exec(`INSERT INTO returns(student_id,from_user,to_user,from_stage,to_stage,reason,created_at) VALUES(?,?,?,?,?,?,?)`,
		s.ID, from, *to, s.Stage, s.Stage-1, in.Reason, nowS())
	addHistory(s.ID, u.ID, "Запрошен возврат → "+userLabel(to)+": "+in.Reason)
	writeJSON(w, map[string]any{"ok": true, "to": userLabel(to)})
}

func hReturns(w http.ResponseWriter, r *http.Request, u *User) {
	lb := labels()
	q := `SELECT r.id,r.student_id,s.name,r.reason,r.created_at,r.to_user,r.from_user FROM returns r
		JOIN students s ON s.id=r.student_id WHERE r.status='pending'`
	args := []any{}
	if !u.IsDirector() {
		q += ` AND (r.to_user=? OR r.from_user=?)`
		args = append(args, u.ID, u.ID)
	}
	rows, err := db.Query(q+` ORDER BY r.id`, args...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	out := []map[string]any{}
	for rows.Next() {
		var id, sid, to, from int64
		var sname, reason, at string
		rows.Scan(&id, &sid, &sname, &reason, &at, &to, &from)
		fname, tname := lb[from], lb[to]
		out = append(out, map[string]any{"id": id, "student_id": sid, "student": sname, "from": fname, "to": tname, "reason": reason, "at": at,
			"incoming": to == u.ID || u.IsDirector(), "mine": from == u.ID})
	}
	rows.Close()
	writeJSON(w, out)
}

func hReturnResolve(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "ret", pathID(r))()
	id := pathID(r)
	act := r.PathValue("act")
	var sid, to, from int64
	var toStage int
	var status string
	if db.QueryRow(`SELECT student_id,to_user,from_user,to_stage,status FROM returns WHERE id=?`, id).Scan(&sid, &to, &from, &toStage, &status) != nil || status != "pending" {
		fail(w, 404, "Запрос не найден")
		return
	}
	switch {
	case act == "cancel" && (from == u.ID || u.IsDirector()):
		db.Exec(`UPDATE returns SET status='cancelled', resolved_at=?, resolved_by=? WHERE id=?`, nowS(), u.ID, id)
		addHistory(sid, u.ID, "Запрос на возврат отменён")
	case act == "reject" && (to == u.ID || u.IsDirector()):
		db.Exec(`UPDATE returns SET status='rejected', resolved_at=?, resolved_by=? WHERE id=?`, nowS(), u.ID, id)
		addHistory(sid, u.ID, "Возврат отклонён")
	case act == "approve" && (to == u.ID || u.IsDirector()):
		db.Exec(`UPDATE returns SET status='approved', resolved_at=?, resolved_by=? WHERE id=?`, nowS(), u.ID, id)
		s, err := loadStudent(sid)
		if err != nil {
			fail(w, 404, "Студент не найден")
			return
		}
		sub := 0
		if len(StageCols[toStage]) > 1 {
			sub = 1
		}
		fromStage, fromOwner := s.Stage, s.OwnerID
		moveTo(s, toStage, sub, &to, u.ID, fmt.Sprintf("Возврат принят: студент снова у %s (этап «%s»)", userLabel(&to), StageNames[toStage]))
		feedStageEvent(s.ID, fromStage, toStage, fromOwner, &to, u.ID) // событие в ленте (feed.go)
	default:
		fail(w, 403, "Нет прав")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func hGraduate(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	if !(u.IsDirector() || (eqID(s.OwnerID, u.ID) && s.Stage == StStudy)) {
		fail(w, 403, "Нет прав")
		return
	}
	var in struct {
		Value *int `json:"value"` // 1 окончил, 0 не окончил, null — снять отметку
	}
	readJSON(r, &in)
	if in.Value == nil {
		db.Exec(`UPDATE students SET graduated=NULL, archived=0, updated_at=? WHERE id=?`, nowS(), s.ID)
		addHistory(s.ID, u.ID, "Снята отметка об окончании, студент вернулся в список")
	} else {
		v := *in.Value
		if v != 0 {
			v = 1
		}
		db.Exec(`UPDATE students SET graduated=?, archived=1, deadline='', updated_at=? WHERE id=?`, v, nowS(), s.ID)
		addHistory(s.ID, u.ID, map[int]string{1: "Отмечено: окончил учёбу", 0: "Отмечено: не окончил учёбу"}[v])
	}
	writeJSON(w, map[string]any{"ok": true})
}

func hComment(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentForEdit(w, r, u)
	if s == nil {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	readJSON(r, &in)
	t := strings.TrimSpace(in.Text)
	if t == "" {
		fail(w, 400, "Пустой комментарий")
		return
	}
	if len(t) > 4000 {
		t = t[:4000]
	}
	db.Exec(`INSERT INTO comments(student_id,user_id,text,created_at) VALUES(?,?,?,?)`, s.ID, u.ID, t, nowS())
	db.Exec(`UPDATE students SET updated_at=? WHERE id=?`, nowS(), s.ID)
	writeJSON(w, map[string]any{"ok": true})
}

// Директор вручную ставит этап/колонку/ответственного (например при переносе старых студентов).
func hMove(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "st", pathID(r))() // двойное нажатие не проходит дважды (keylock.go)
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	var in struct {
		Stage    int    `json:"stage"`
		Sub      int    `json:"sub"`
		OwnerID  *int64 `json:"owner_id"`
		Archived *bool  `json:"archived"`
	}
	if readJSON(r, &in) != nil || in.Stage < 0 || in.Stage > StStudy {
		fail(w, 400, "Неверный этап")
		return
	}
	if in.Sub < 0 || in.Sub >= max(1, len(StageCols[in.Stage])) {
		in.Sub = 0
	}
	if in.Stage == s.Stage {
		var ownerV any
		if in.OwnerID != nil {
			ownerV = *in.OwnerID
		}
		db.Exec(`UPDATE students SET sub=?, owner_id=?, updated_at=? WHERE id=?`, in.Sub, ownerV, nowS(), s.ID)
		if !eqID(s.OwnerID, derefOr(in.OwnerID, -1)) {
			db.Exec(`INSERT INTO handoffs(student_id,stage,owner_id,at) VALUES(?,?,?,?)`, s.ID, s.Stage, ownerV, nowS())
		}
		addHistory(s.ID, u.ID, "Директор изменил: ответственный "+userLabel(in.OwnerID))
	} else {
		fromStage, fromOwner := s.Stage, s.OwnerID
		moveTo(s, in.Stage, in.Sub, in.OwnerID, u.ID, fmt.Sprintf("Директор перевёл на этап «%s», ответственный %s", StageNames[in.Stage], userLabel(in.OwnerID)))
		feedStageEvent(s.ID, fromStage, in.Stage, fromOwner, in.OwnerID, u.ID) // событие в ленте (feed.go)
	}
	if in.Stage == StDocs && in.OwnerID != nil {
		db.Exec(`UPDATE students SET collector_id=? WHERE id=?`, *in.OwnerID, s.ID)
	}
	if in.Archived != nil {
		db.Exec(`UPDATE students SET archived=? WHERE id=?`, b2i(*in.Archived), s.ID)
	}
	// незакрытые возвраты при ручном переводе больше не актуальны
	db.Exec(`UPDATE returns SET status='cancelled', resolved_at=?, resolved_by=? WHERE student_id=? AND status='pending'`, nowS(), u.ID, s.ID)
	writeJSON(w, map[string]any{"ok": true})
}

func derefOr(p *int64, d int64) int64 {
	if p == nil {
		return d
	}
	return *p
}

func hDeleteStudent(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	deleteStudentFiles(s.ID)
	for _, t := range []string{"docs", "applications", "comments", "history", "returns", "handoffs"} {
		db.Exec(`DELETE FROM `+t+` WHERE student_id=?`, s.ID)
	}
	db.Exec(`UPDATE violations SET student_id=NULL WHERE student_id=?`, s.ID)
	db.Exec(`UPDATE deals SET student_id=NULL WHERE student_id=?`, s.ID)
	db.Exec(`DELETE FROM students WHERE id=?`, s.ID)
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- группы вылета ----------

func hGroups(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsDirector() && !u.HasStage(StTravel) { // группы вылета ведёт визовый отдел («Виза и вылет»)
		writeJSON(w, []any{})
		return
	}
	q := `SELECT g.id,g.name,g.route,g.flight_date,g.owner_id,'' FROM groups_ g`
	args := []any{}
	if !u.IsDirector() {
		q += ` WHERE g.owner_id=?`
		args = append(args, u.ID)
	}
	rows, err := db.Query(q+` ORDER BY g.flight_date, g.id`, args...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	type G struct {
		ID      int64            `json:"id"`
		Name    string           `json:"name"`
		Route   string           `json:"route"`
		Date    string           `json:"flight_date"`
		OwnerID int64            `json:"owner_id"`
		Owner   string           `json:"owner"`
		Members []map[string]any `json:"members"`
	}
	var gs []*G
	for rows.Next() {
		g := &G{Members: []map[string]any{}}
		rows.Scan(&g.ID, &g.Name, &g.Route, &g.Date, &g.OwnerID, &g.Owner)
		gs = append(gs, g)
	}
	rows.Close()
	lb := labels()
	for _, g := range gs {
		g.Owner = lb[g.OwnerID]
		mr, _ := db.Query(`SELECT id,name,inv_univ,inv_arr,stage,owner_id FROM students WHERE group_id=? ORDER BY name`, g.ID)
		for mr.Next() {
			var id int64
			var name, univ, arr string
			var stage int
			var owner sql.NullInt64
			mr.Scan(&id, &name, &univ, &arr, &stage, &owner)
			m := map[string]any{"id": id, "name": name, "university": univ, "arrival": arr, "flew": stage > StTravel}
			g.Members = append(g.Members, m)
		}
		mr.Close()
	}
	if gs == nil {
		gs = []*G{}
	}
	writeJSON(w, gs)
}

type groupIn struct {
	Name   *string `json:"name"`
	Route  *string `json:"route"`
	Date   *string `json:"flight_date"`
	Add    []int64 `json:"add"`
	Remove []int64 `json:"remove"`
}

func groupMembersUpdate(gid int64, in *groupIn, u *User) {
	for _, sid := range in.Add {
		q := `UPDATE students SET group_id=?, updated_at=? WHERE id=? AND stage=? AND archived=0`
		args := []any{gid, nowS(), sid, StTravel}
		if !u.IsDirector() {
			q += ` AND owner_id=?`
			args = append(args, u.ID)
		}
		if res, _ := db.Exec(q, args...); res != nil {
			if n, _ := res.RowsAffected(); n > 0 {
				addHistory(sid, u.ID, "Добавлен в группу вылета")
			}
		}
	}
	for _, sid := range in.Remove {
		// запись в историю — только если студент правда был в этой группе (иначе чужому студенту добавлялась бы лишняя строка)
		if res, _ := db.Exec(`UPDATE students SET group_id=NULL WHERE id=? AND group_id=?`, sid, gid); res != nil {
			if n, _ := res.RowsAffected(); n > 0 {
				addHistory(sid, u.ID, "Убран из группы вылета")
			}
		}
	}
}

func hCreateGroup(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsDirector() && !u.HasStage(StTravel) { // группы вылета ведёт визовый отдел («Виза и вылет»)
		fail(w, 403, "Группы вылета ведёт отдел «Виза и вылет»")
		return
	}
	var in groupIn
	if readJSON(r, &in) != nil || in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		fail(w, 400, "Укажи название группы")
		return
	}
	route, date := "", ""
	if in.Route != nil {
		route = strings.TrimSpace(*in.Route)
	}
	if in.Date != nil {
		date = *in.Date
	}
	res, err := db.Exec(`INSERT INTO groups_(name,route,flight_date,owner_id,created_at) VALUES(?,?,?,?,?)`, strings.TrimSpace(*in.Name), route, date, u.ID, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	gid, _ := res.LastInsertId()
	groupMembersUpdate(gid, &in, u)
	writeJSON(w, map[string]any{"id": gid})
}

func groupFor(w http.ResponseWriter, r *http.Request, u *User) int64 {
	id := pathID(r)
	var owner int64
	if db.QueryRow(`SELECT owner_id FROM groups_ WHERE id=?`, id).Scan(&owner) != nil || (!u.IsDirector() && owner != u.ID) {
		fail(w, 404, "Группа не найдена")
		return 0
	}
	return id
}

func hUpdateGroup(w http.ResponseWriter, r *http.Request, u *User) {
	gid := groupFor(w, r, u)
	if gid == 0 {
		return
	}
	var in groupIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		db.Exec(`UPDATE groups_ SET name=? WHERE id=?`, strings.TrimSpace(*in.Name), gid)
	}
	if in.Route != nil {
		db.Exec(`UPDATE groups_ SET route=? WHERE id=?`, strings.TrimSpace(*in.Route), gid)
	}
	if in.Date != nil {
		db.Exec(`UPDATE groups_ SET flight_date=? WHERE id=?`, *in.Date, gid)
	}
	groupMembersUpdate(gid, &in, u)
	writeJSON(w, map[string]any{"ok": true})
}

func hDeleteGroup(w http.ResponseWriter, r *http.Request, u *User) {
	gid := groupFor(w, r, u)
	if gid == 0 {
		return
	}
	db.Exec(`UPDATE students SET group_id=NULL WHERE group_id=?`, gid)
	db.Exec(`DELETE FROM groups_ WHERE id=?`, gid)
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- сводка для директора ----------

func hSummary(w http.ResponseWriter, r *http.Request, u *User) {
	type row struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Label   string `json:"label"`
		Role    string `json:"role"`
		Total   int    `json:"total"`
		Overdue int    `json:"overdue"`
		Soon    int    `json:"soon"`
		Forgot  int    `json:"forgot"`
	}
	var users []*row
	rows, _ := db.Query(`SELECT id,name,role FROM users WHERE active=1 AND role NOT IN ('director','admin','sales','rop') ORDER BY id`) // у продажников нет студентов
	for rows.Next() {
		x := &row{}
		rows.Scan(&x.ID, &x.Name, &x.Role)
		users = append(users, x)
	}
	rows.Close()
	today := todayS()
	soon := now().AddDate(0, 0, 3).Format(dayLayout)
	lb := labels()
	for _, x := range users {
		x.Label = lb[x.ID]
		db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(deadline<>'' AND deadline<?),0), COALESCE(SUM(deadline<>'' AND deadline>=? AND deadline<=?),0) FROM students WHERE owner_id=? AND archived=0`, today, today, soon, x.ID).
			Scan(&x.Total, &x.Overdue, &x.Soon)
	}
	// забытые клиенты
	type fg struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Owner string `json:"owner"`
		Idle  int    `json:"idle"`
	}
	forgotten := []fg{}
	byUser := map[int64]*row{}
	for _, x := range users {
		byUser[x.ID] = x
	}
	var all []*Student
	rows, _ = db.Query(`SELECT `+studentCols+` FROM students WHERE archived=0 AND stage<?`, StStudy)
	for rows.Next() {
		if st, err := scanStudent(rows); err == nil {
			all = append(all, st)
		}
	}
	rows.Close()
	fillSlots(all)
	for _, st := range all {
		if !st.Forgotten {
			continue
		}
		forgotten = append(forgotten, fg{st.ID, st.Name, userLabel(st.OwnerID), st.Idle})
		if st.OwnerID != nil && byUser[*st.OwnerID] != nil {
			byUser[*st.OwnerID].Forgot++
		}
	}
	sort.Slice(forgotten, func(i, j int) bool { return forgotten[i].Idle > forgotten[j].Idle })
	stages := make([]int, len(StageNames))
	rows, _ = db.Query(`SELECT stage, COUNT(*) FROM students WHERE archived=0 GROUP BY stage`)
	for rows.Next() {
		var st, n int
		rows.Scan(&st, &n)
		if st >= 0 && st < len(stages) {
			stages[st] = n
		}
	}
	rows.Close()
	var unassigned, pending, archived, pendingUsers int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='pending'`).Scan(&pendingUsers)
	db.QueryRow(`SELECT COUNT(*) FROM students WHERE archived=0 AND owner_id IS NULL`).Scan(&unassigned)
	db.QueryRow(`SELECT COUNT(*) FROM returns WHERE status='pending'`).Scan(&pending)
	db.QueryRow(`SELECT COUNT(*) FROM students WHERE archived=1`).Scan(&archived)
	if users == nil {
		users = []*row{}
	}
	od, odSum, debt := dealAlerts()
	writeJSON(w, map[string]any{"money": map[string]any{"overdue": od, "overdue_sum": odSum, "debt": debt},
		"users": users, "stages": stages, "unassigned": unassigned, "pending_returns": pending, "archived": archived, "pending_users": pendingUsers, "update": setting("update_available"),
		"presence": presenceToday(), "backup": lastBackupInfo(), "forgotten": forgotten, "forgot_days": settingInt("forgot_days")})
}

// Студенты сотрудника, который ушёл с должности (отключён или сменил должность), уходят коллеге той же должности.
// Если коллеги нет, студент остаётся без ответственного, и директор видит это в сводке.
func reassignFrom(uid, by int64) {
	type x struct {
		id    int64
		stage int
	}
	var list []x
	rows, err := db.Query(`SELECT id,stage FROM students WHERE owner_id=? AND archived=0`, uid)
	if err != nil {
		return
	}
	for rows.Next() {
		var v x
		rows.Scan(&v.id, &v.stage)
		list = append(list, v)
	}
	rows.Close()
	for _, v := range list {
		owner := pickOwner(v.stage)
		if owner != nil && *owner == uid {
			continue
		}
		var ov any
		if owner != nil {
			ov = *owner
		}
		db.Exec(`UPDATE students SET owner_id=?, updated_at=? WHERE id=?`, ov, nowS(), v.id)
		db.Exec(`INSERT INTO handoffs(student_id,stage,owner_id,at) VALUES(?,?,?,?)`, v.id, v.stage, ov, nowS())
		addHistory(v.id, by, "Ответственный сменился (сотрудник ушёл с должности): "+userLabel(owner))
	}
	// незакрытые возвраты к этому сотруднику больше некому подтверждать
	db.Exec(`UPDATE returns SET status='cancelled', resolved_at=?, resolved_by=? WHERE status='pending' AND to_user=?`, nowS(), by, uid)
}

// Студенты без ответственного на этапе достаются новому сотруднику этой должности.
func assignOrphans(uid int64, role string, by int64) {
	for _, st := range roleStages(role) {
		assignOrphansStage(uid, st, by)
	}
}

func assignOrphansStage(uid int64, st int, by int64) {
	var ids []int64
	rows, err := db.Query(`SELECT id FROM students WHERE owner_id IS NULL AND stage=? AND archived=0`, st)
	if err != nil {
		return
	}
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		db.Exec(`UPDATE students SET owner_id=?, updated_at=? WHERE id=?`, uid, nowS(), id)
		if st == StDocs {
			db.Exec(`UPDATE students SET collector_id=? WHERE id=? AND collector_id IS NULL`, uid, id)
		}
		db.Exec(`INSERT INTO handoffs(student_id,stage,owner_id,at) VALUES(?,?,?,?)`, id, st, uid, nowS())
		addHistory(id, by, "Назначен ответственный: "+userLabel(&uid))
	}
}

// assignAllOrphans: студенты без ответственного (например, продажник отправил клиента в «Сбор документов»,
// когда сотрудника этой должности ещё не было) достаются сотруднику своей должности, как только он появился.
// По одному, каждый раз тому, у кого меньше студентов. Запускается в фоне каждые 5 минут (backgroundLoop).
func assignAllOrphans() int {
	type orphan struct {
		id    int64
		stage int
	}
	var list []orphan
	rows, err := db.Query(`SELECT id,stage FROM students WHERE owner_id IS NULL AND archived=0 ORDER BY id`)
	if err != nil {
		return 0
	}
	for rows.Next() {
		var o orphan
		rows.Scan(&o.id, &o.stage)
		list = append(list, o)
	}
	rows.Close()
	n := 0
	for _, o := range list {
		uid := pickOwner(o.stage)
		if uid == nil {
			continue
		}
		res, err := db.Exec(`UPDATE students SET owner_id=?, updated_at=? WHERE id=? AND owner_id IS NULL`, *uid, nowS(), o.id)
		if err != nil {
			continue
		}
		if k, _ := res.RowsAffected(); k == 0 {
			continue
		}
		if o.stage == StDocs {
			db.Exec(`UPDATE students SET collector_id=? WHERE id=? AND collector_id IS NULL`, *uid, o.id)
		}
		db.Exec(`INSERT INTO handoffs(student_id,stage,owner_id,at) VALUES(?,?,?,?)`, o.id, o.stage, *uid, nowS())
		addHistory(o.id, 0, "Назначен ответственный: "+userLabel(uid)+" (появился сотрудник этой должности)")
		n++
	}
	return n
}
