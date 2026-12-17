package main

// Перенос раздела «Обучение» из Бугмашины.
//
// Обучение в Бугмашине лежит не в app_state, а в отдельных таблицах Supabase (выгрузка CSV:
// Table editor → Export → CSV, или те же таблицы из полной выгрузки базы). Директор загружает их пачкой:
//   language_students — ученики, language_attendance — отметки, language_student_reports — отчёты,
//   language_student_teacher_log — смены учителя; user_profiles, employees, user_roles — кто есть кто.
// Таблица узнаётся по столбцам. Сначала показываем, что будет, без записи; commit=1 пишет всё
// одной транзакцией. Повтор не создаёт дублей: у каждой строки остаётся её id из Бугмашины.
// Из таблиц людей берём только ФИО, должность и роль: почта, ИИН и оклады никуда не записываются.
//
// Учитель узнаётся по номеру его входа в Бугмашине, а не только по ФИО (в Бугмашине у человека бывает
// два имени: «Айгерим Лауши» в одном месте и полное ФИО в другом):
//  1. учётка Qoldau, уже связанная с ним прошлым переносом (users.bm_uid);
//  2. его карточка сотрудника из Бугмашины («Зарплата продаж»: ext_id = id в employees) с учёткой;
//  3. ФИО — слова в любом порядке, казахские буквы как русские (sameName), сначала среди учителей, только однозначно.
// Нынешнему учителю, которого в Qoldau нет, перенос сам заводит учётку «Учитель»: логин и пароль
// директор видит один раз, в ответе переноса. Ушедшему учителю (ни одного ученика, который сейчас учится,
// и уроков больше двух месяцев нет) учётка не нужна: его ученики и уроки остаются с ФИО из Бугмашины.
//
// Урок засчитывается учителю, который его провёл: тому, кто поставил отметку, если это учитель.
// Если отметку ставил директор или администратор — учителю, у которого ученик был в тот день
// (по журналу смен учителя), иначе нынешнему учителю ученика.
//
// В предпросмотре администратор поправляет решение программы (поля формы choices и as_teacher):
//   - у каждого учителя: «Завести учётку» (new), «Учётка не нужна» (none) или номер учётки Qoldau;
//   - «Это учитель» у того, кто ставил отметки, но учителем в Бугмашине не записан (владелец,
//     администратор, продажник): по умолчанию такие не учителя — их уроки засчитываются учителю ученика.
// Перед настоящим переносом программа делает резервную копию базы.

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type bmTable struct {
	name string
	head map[string]int
	rows [][]string
}

func (t *bmTable) get(r []string, k string) string {
	i, ok := t.head[k]
	if !ok || i >= len(r) {
		return ""
	}
	v := strings.TrimSpace(r[i])
	if strings.EqualFold(v, "null") {
		return ""
	}
	return v
}

func (t *bmTable) has(cols ...string) bool {
	for _, c := range cols {
		if _, ok := t.head[c]; !ok {
			return false
		}
	}
	return true
}

func readBmTable(name string, data []byte) (*bmTable, error) {
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte{0xEF, 0xBB, 0xBF})
	rd := csv.NewReader(bytes.NewReader(data))
	rd.FieldsPerRecord, rd.LazyQuotes = -1, true
	if first := strings.SplitN(string(data), "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		rd.Comma = ';'
	}
	all, err := rd.ReadAll()
	if err != nil {
		return nil, err
	}
	t := &bmTable{name: name, head: map[string]int{}}
	if len(all) == 0 {
		return t, nil
	}
	for i, h := range all[0] {
		t.head[strings.ToLower(strings.TrimSpace(h))] = i
	}
	t.rows = all[1:]
	return t, nil
}

// bmDay: «2026-07-09» или «2026-07-09 08:45:09.12+00» → день; teachBmTS → «ГГГГ-ММ-ДД ЧЧ:ММ:СС».
func bmDay(s string) string {
	if len(s) >= 10 && validDay(s[:10]) {
		return s[:10]
	}
	return ""
}

func teachBmTS(s string) string {
	if len(s) >= 19 && validDay(s[:10]) {
		return s[:10] + " " + s[11:19]
	}
	if d := bmDay(s); d != "" {
		return d + " 00:00:00"
	}
	return nowS()
}

func bmBool(s string) (int, bool) {
	switch strings.ToLower(s) {
	case "true", "t", "1", "yes", "да":
		return 1, true
	case "false", "f", "0", "no", "нет":
		return 0, true
	}
	return 0, false
}

// bmPerson — человек из Бугмашины (по id его входа) и его учётка в Qoldau.
type bmPerson struct {
	uid, name, emp string // emp — id в employees (= ext_id его карточки «Зарплаты продаж»)
	variants       []string
	teacher        bool    // учитель языка: роль language_teacher, ведёт учеников, есть в журнале смен учителя
	students       int     // учеников, которые сейчас учатся
	marks          int     // уроков, засчитанных ему в переносе
	lastMark       string  // его последний урок
	user           int64   // учётка в Qoldau (0 — нет)
	login          string  // логин новой учётки
	how            string  // found | create | left | ambiguous | none
	ambiguous      bool    // похожих учёток несколько — назначить вручную
	similar        []int64 // похожие учётки Qoldau (по ФИО)
	manual         bool    // учителем его отметил администратор («Это учитель»)
	linked         bool    // учётка уже связана с ним прошлым переносом (users.bm_uid): вторую не заводим
	done           bool
}

func (p *bmPerson) addName(n string) {
	n = strings.Join(strings.Fields(n), " ")
	if n == "" {
		return
	}
	for _, v := range p.variants {
		if normName(v) == normName(n) {
			return
		}
	}
	p.variants = append(p.variants, n)
}

// teachImpTeacher — учитель Бугмашины в отчёте переноса.
type teachImpTeacher struct {
	UID      string  `json:"uid"`      // номер его входа в Бугмашине: по нему администратор выбирает учётку
	Name     string  `json:"name"`     // ФИО в Бугмашине
	User     string  `json:"user"`     // его учётка в Qoldau
	UserID   int64   `json:"user_id"`  // её номер (у «заведём учётку» в предпросмотре — 0)
	Login    string  `json:"login"`    // логин новой учётки
	How      string  `json:"how"`      // found — нашли; create — заводим учётку; left — ушёл; ambiguous — похожих несколько; none — администратор: учётка не нужна
	Students int     `json:"students"` // учеников, которые сейчас учатся
	Marks    int     `json:"marks"`    // уроков ему в переносе
	Similar  []int64 `json:"similar"`  // похожие по ФИО учётки Qoldau — для выбора
	Manual   bool    `json:"manual"`   // учителем отметил администратор
	Linked   bool    `json:"linked"`   // учётку связал прошлый перенос: «Завести новую» не предлагаем
}

// teachImpAuthor — ставил отметки, но учителем в Бугмашине не записан (владелец, администратор, продажник).
type teachImpAuthor struct {
	UID       string   `json:"uid"`
	Name      string   `json:"name"`
	Roles     []string `json:"roles"`      // роли в Бугмашине: owner, admin, sales_manager…
	Marks     int      `json:"marks"`      // сколько отметок поставил
	AsTeacher bool     `json:"as_teacher"` // администратор отметил «Это учитель»
}

// teachImpAccount — учётка Qoldau для выбора в предпросмотре.
type teachImpAccount struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type teachImpRep struct {
	Files      []string          `json:"files"`   // какие таблицы узнали
	Unknown    []string          `json:"unknown"` // файлы, не похожие на таблицы обучения
	Students   int               `json:"students"`
	StudNew    int               `json:"students_new"`
	StudJoined int               `json:"students_joined"` // совпали с учеником, заведённым из сделки 4+1
	StudDeal   int               `json:"students_deal"`   // связаны со сделкой в Qoldau
	StudFixed  int               `json:"students_fixed"`  // уже перенесённым ученикам назначен учитель
	Marks      int               `json:"marks"`
	MarksNew   int               `json:"marks_new"`
	MarksFixed int               `json:"marks_fixed"`      // перенесённым раньше урокам дописан учитель
	MarksKept  int               `json:"marks_kept"`       // в этот день у ученика уже есть отметка из Qoldau — осталась она
	ByAuthor   int               `json:"marks_by_author"`  // урок засчитан учителю, который поставил отметку
	ByStudent  int               `json:"marks_by_student"` // отметку ставил директор или администратор: учителю ученика в тот день
	NoTeacher  int               `json:"marks_no_teacher"` // учителя у ученика не было
	Orphans    int               `json:"marks_orphan"`     // отметки ученика, которого нет ни в файле, ни в Qoldau
	Reports    int               `json:"reports"`
	RepNew     int               `json:"reports_new"`
	Log        int               `json:"log"`
	LogNew     int               `json:"log_new"`
	Teachers   []teachImpTeacher `json:"teachers"`
	Authors    []teachImpAuthor  `json:"authors"`  // ставили отметки, но не учителя
	Accounts   []teachImpAccount `json:"accounts"` // учётки Qoldau для выбора
	Backup     bool              `json:"backup"`   // перед переносом сделана резервная копия
	Created    []bmCreated       `json:"created"`  // новые учётки учителей; пароль — только в ответе настоящего переноса
	Matched    []string          `json:"teachers_matched"`
	Unmatched  []string          `json:"teachers_unmatched"`
	Done       bool              `json:"done"`
}

func hTeachImport(w http.ResponseWriter, r *http.Request, u *User) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		fail(w, 400, "Файлы не получены (вместе не больше 64 МБ)")
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		fail(w, 400, "Выбери CSV-файлы таблиц обучения из Бугмашины")
		return
	}
	out := teachImpRep{Files: []string{}, Unknown: []string{}, Teachers: []teachImpTeacher{}, Authors: []teachImpAuthor{}, Accounts: []teachImpAccount{},
		Created: []bmCreated{}, Matched: []string{}, Unmatched: []string{}}
	// выбор администратора в предпросмотре (см. начало файла)
	choice := map[string]string{} // номер входа в Бугмашине → new | none | номер учётки Qoldau
	var asTeacher []string        // «Это учитель»: номера входов тех, кто ставил отметки
	if s := r.FormValue("choices"); s != "" && json.Unmarshal([]byte(s), &choice) != nil {
		fail(w, 400, "Неверный выбор учёток учителей")
		return
	}
	if s := r.FormValue("as_teacher"); s != "" && json.Unmarshal([]byte(s), &asTeacher) != nil {
		fail(w, 400, "Неверный список «Это учитель»")
		return
	}
	bmRoles := map[string][]string{} // номер входа → роли в Бугмашине (для списка «ставили отметки»)
	var students, marks, reports, logs []*bmTable
	people := map[string]*bmPerson{} // id входа в Бугмашине → человек
	person := func(uid string) *bmPerson {
		if uid == "" {
			return nil
		}
		p := people[uid]
		if p == nil {
			p = &bmPerson{uid: uid}
			people[uid] = p
		}
		return p
	}
	profName, empName := map[string]string{}, map[string]string{}
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			fail(w, 400, "Файл не прочитался: "+fh.Filename)
			return
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			fail(w, 400, "Файл не прочитался: "+fh.Filename)
			return
		}
		t, err := readBmTable(fh.Filename, data)
		if err != nil || len(t.head) == 0 {
			out.Unknown = append(out.Unknown, fh.Filename)
			continue
		}
		label := ""
		switch {
		case t.has("lesson_date", "student_id"):
			marks, label = append(marks, t), "отметки уроков"
		case t.has("period_start", "student_id"):
			reports, label = append(reports, t), "отчёты учителей"
		case t.has("student_id") && (t.has("new_teacher_user_id") || t.has("previous_teacher_user_id")):
			logs, label = append(logs, t), "смены учителя"
			for _, row := range t.rows {
				for _, c := range [][2]string{{"previous_teacher_user_id", "previous_teacher_name"}, {"new_teacher_user_id", "new_teacher_name"}} {
					if p := person(t.get(row, c[0])); p != nil {
						p.teacher = true
						p.addName(t.get(row, c[1]))
					}
				}
			}
		case t.has("full_name", "id") && (t.has("teacher_user_id") || t.has("start_date")):
			students, label = append(students, t), "ученики"
		case t.has("id", "full_name"):
			label = "имена пользователей"
			for _, row := range t.rows {
				if id, n := t.get(row, "id"), t.get(row, "full_name"); id != "" && n != "" {
					profName[id] = n
				}
			}
		case t.has("user_id", "role"):
			label = "роли пользователей"
			for _, row := range t.rows {
				uid, role := t.get(row, "user_id"), t.get(row, "role")
				if uid != "" && role != "" {
					bmRoles[uid] = append(bmRoles[uid], role)
				}
				if role == "language_teacher" {
					if p := person(uid); p != nil {
						p.teacher = true
					}
				}
			}
		case t.has("user_id", "name"):
			label = "сотрудники"
			for _, row := range t.rows {
				p := person(t.get(row, "user_id"))
				if p == nil {
					continue
				}
				if n := t.get(row, "name"); n != "" {
					empName[p.uid] = n
				}
				if e := t.get(row, "id"); e != "" {
					p.emp = e
				}
				if pos := strings.ToLower(t.get(row, "position")); strings.Contains(pos, "учител") || strings.Contains(pos, "преподав") {
					p.teacher = true
				}
			}
		default:
			out.Unknown = append(out.Unknown, fh.Filename)
			continue
		}
		out.Files = append(out.Files, fh.Filename+" — "+label+": "+strconv.Itoa(len(t.rows)))
	}
	if len(students)+len(marks)+len(reports)+len(logs) == 0 {
		fail(w, 400, "Среди файлов нет таблиц обучения: нужны выгрузки language_students, language_attendance, language_student_reports")
		return
	}

	// ученики: у кого они сейчас
	studTeacher := map[string]string{} // id ученика в Бугмашине → id его учителя
	for _, t := range students {
		for _, row := range t.rows {
			tu := t.get(row, "teacher_user_id")
			studTeacher[t.get(row, "id")] = tu
			if p := person(tu); p != nil {
				p.teacher = true
				if arch, _ := bmBool(t.get(row, "archived")); arch == 0 {
					p.students++
				}
			}
		}
	}
	// «Это учитель»: администратор отметил того, кто ставил отметки, но учителем в Бугмашине не записан.
	// Только среди тех, кто правда ставил отметки в этих файлах.
	if len(asTeacher) > 0 {
		authorSet := map[string]bool{}
		for _, t := range marks {
			for _, row := range t.rows {
				authorSet[t.get(row, "created_by")] = true
			}
		}
		for _, uid := range asTeacher {
			if uid == "" || !authorSet[uid] {
				continue
			}
			if p := person(uid); !p.teacher {
				p.teacher, p.manual = true, true
			}
		}
	}
	// смены учителя: у кого ученик был в день урока
	type change struct{ day, at, prev, next string }
	changes := map[string][]change{}
	for _, t := range logs {
		for _, row := range t.rows {
			at := t.get(row, "created_at")
			if bmDay(at) == "" {
				continue
			}
			s := t.get(row, "student_id")
			changes[s] = append(changes[s], change{bmDay(at), at, t.get(row, "previous_teacher_user_id"), t.get(row, "new_teacher_user_id")})
		}
	}
	for _, l := range changes {
		sort.SliceStable(l, func(i, j int) bool { return l[i].at < l[j].at })
	}
	teacherAt := func(stud, day string) string {
		l, t := changes[stud], ""
		for _, c := range l {
			if c.day <= day {
				t = c.next
				continue
			}
			if t == "" {
				t = c.prev
			}
			break
		}
		if t == "" && len(l) > 0 {
			t = l[0].next // урок до первого назначения — первому учителю
		}
		if t == "" {
			t = studTeacher[stud]
		}
		return t
	}
	// отметки: кому засчитать урок
	type markRow struct {
		t                               *bmTable
		row                             []string
		ext, stud, day, author, teacher string
		byAuthor                        bool
	}
	var mrows []markRow
	maxDay := ""
	authored := map[string]int{} // кто сколько отметок поставил
	for _, t := range marks {
		for _, row := range t.rows {
			m := markRow{t: t, row: row, ext: t.get(row, "id"), stud: t.get(row, "student_id"), day: bmDay(t.get(row, "lesson_date")), author: t.get(row, "created_by")}
			if m.ext == "" || m.day == "" {
				continue
			}
			out.Marks++
			if m.author != "" {
				authored[m.author]++
			}
			if p := people[m.author]; p != nil && p.teacher {
				m.teacher, m.byAuthor = m.author, true
			} else {
				m.teacher = teacherAt(m.stud, m.day)
			}
			if p := person(m.teacher); p != nil {
				p.marks++
				if m.day > p.lastMark {
					p.lastMark = m.day
				}
			}
			if m.day > maxDay {
				maxDay = m.day
			}
			mrows = append(mrows, m)
		}
	}
	recent := ""
	if d, err := time.Parse("2006-01-02", maxDay); err == nil {
		recent = d.AddDate(0, 0, -60).Format("2006-01-02")
	}
	for uid, p := range people {
		p.addName(profName[uid])
		p.addName(empName[uid])
		switch {
		case profName[uid] != "":
			p.name = profName[uid]
		case empName[uid] != "":
			p.name = empName[uid]
		case len(p.variants) > 0:
			p.name = p.variants[0]
		default:
			p.name = "учитель Бугмашины " + trunc(uid, 8)
		}
	}

	// учётки Qoldau: кто уже связан с Бугмашиной, чьи карточки сотрудников из Бугмашины, ФИО
	type qUser struct {
		id               int64
		name, role, bmID string
		active           bool
	}
	var qus []qUser
	qName := map[int64]string{}
	byBM, staffUser := map[string]int64{}, map[string]int64{}
	activeAcc := map[int64]bool{} // учётки, которые администратор может выбрать учителю
	ur, err := db.Query(`SELECT id,name,role,bm_uid,active FROM users WHERE deleted=0 AND role<>'pending'`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for ur.Next() {
		var q qUser
		var active int
		ur.Scan(&q.id, &q.name, &q.role, &q.bmID, &active)
		q.active = active == 1
		qus = append(qus, q)
		qName[q.id] = q.name
		if q.bmID != "" {
			byBM[q.bmID] = q.id
		}
		if q.active {
			activeAcc[q.id] = true
			out.Accounts = append(out.Accounts, teachImpAccount{ID: q.id, Name: q.name, Role: q.role})
		}
	}
	ur.Close()
	sort.SliceStable(out.Accounts, func(i, j int) bool { // сначала учителя, потом остальные — по ФИО
		a, b := out.Accounts[i], out.Accounts[j]
		if (a.Role == "teacher") != (b.Role == "teacher") {
			return a.Role == "teacher"
		}
		return a.Name < b.Name
	})
	if sr, err := db.Query(`SELECT s.ext_id,s.user_id FROM sp_staff s JOIN users u ON u.id=s.user_id WHERE s.ext_id<>'' AND u.deleted=0`); err == nil {
		for sr.Next() {
			var ext string
			var id int64
			sr.Scan(&ext, &id)
			staffUser[ext] = id
		}
		sr.Close()
	}
	resolve := func(p *bmPerson) {
		if p == nil || p.done {
			return
		}
		p.done = true
		if id := byBM[p.uid]; id != 0 {
			p.user, p.linked = id, true
			return
		}
		if id := staffUser[p.emp]; p.emp != "" && id != 0 {
			p.user = id
			return
		}
		var hit, hitT []qUser
		for _, q := range qus {
			if q.bmID != "" && q.bmID != p.uid {
				continue // эта учётка уже связана с другим человеком из Бугмашины
			}
			for _, v := range p.variants {
				if sameName(v, q.name) {
					hit = append(hit, q)
					p.similar = append(p.similar, q.id)
					if q.role == "teacher" {
						hitT = append(hitT, q)
					}
					break
				}
			}
		}
		switch {
		case len(hitT) == 1:
			p.user = hitT[0].id
		case len(hitT) == 0 && len(hit) == 1:
			p.user = hit[0].id
		case len(hit) > 1:
			p.ambiguous = true
		}
	}

	commit := r.FormValue("commit") == "1"
	if commit {
		// перед записью — резервная копия базы: если перенос окажется не тем, всё можно вернуть
		if err := doBackup(); err != nil {
			fail(w, 500, "Резервная копия перед переносом не получилась, ничего не записано: "+err.Error())
			return
		}
		out.Backup = true
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback() // предпросмотр делает то же самое и откатывает: цифры совпадают с настоящим переносом
	ts := nowS()
	bad := func(err error) {
		fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
	}

	// учителя: нашли учётку, заводим новую (нынешним) или нет (ушедшим, неоднозначным)
	var teachers []*bmPerson
	for _, p := range people {
		if p.teacher {
			teachers = append(teachers, p)
		}
	}
	sort.Slice(teachers, func(i, j int) bool { return teachers[i].name < teachers[j].name })
	taken := takenLogins()
	for _, p := range teachers {
		resolve(p)
		ch := strings.TrimSpace(choice[p.uid])
		if ch == "new" && p.linked {
			ch = "" // уже связан прошлым переносом: вторую учётку тому же учителю не заводим (повтор с тем же выбором)
		}
		if ch != "" && ch != "new" && ch != "none" {
			// администратор выбрал учётку: она и есть этот учитель (прежняя связь с Бугмашиной снимается)
			id, _ := strconv.ParseInt(ch, 10, 64)
			if !activeAcc[id] {
				fail(w, 400, "Учётка для «"+p.name+"» не найдена: выберите другую")
				return
			}
			if _, err := tx.Exec(`UPDATE users SET bm_uid='' WHERE bm_uid=? AND id<>?`, p.uid, id); err != nil {
				bad(err)
				return
			}
			if _, err := tx.Exec(`UPDATE users SET bm_uid=? WHERE id=?`, p.uid, id); err != nil {
				bad(err)
				return
			}
			p.user, p.ambiguous = id, false
		}
		switch {
		case ch == "none": // администратор: учётка не нужна — ученики и уроки остаются с ФИО из Бугмашины
			p.user, p.how = 0, "none"
		case p.user != 0 && ch != "new":
			p.how = "found"
			if _, err := tx.Exec(`UPDATE users SET bm_uid=? WHERE id=? AND bm_uid=''`, p.uid, p.user); err != nil {
				bad(err)
				return
			}
		case p.ambiguous && ch != "new":
			p.how = "ambiguous"
		case ch == "new" || p.students > 0 || (p.lastMark != "" && p.lastMark >= recent):
			if ch == "new" { // новая учётка вместо прежней связи с Бугмашиной
				if _, err := tx.Exec(`UPDATE users SET bm_uid='' WHERE bm_uid=?`, p.uid); err != nil {
					bad(err)
					return
				}
			}
			p.how = "create"
			p.login = suggestLogin(p.name, taken)
			taken[p.login] = true
			res, err := tx.Exec(`INSERT INTO users(login,name,role,created_at,bm_uid) VALUES(?,?,'teacher',?,?)`, p.login, trunc(p.name, 100), ts, p.uid)
			if err != nil {
				bad(err)
				return
			}
			p.user, _ = res.LastInsertId()
			if p.emp != "" {
				if _, err := tx.Exec(`UPDATE sp_staff SET user_id=?, updated_at=? WHERE ext_id=? AND user_id IS NULL`, p.user, ts, p.emp); err != nil {
					bad(err)
					return
				}
			}
			c := bmCreated{Name: p.name, Login: p.login, Role: "teacher"}
			if commit { // пароль придумывает программа; директор видит его один раз, в базе — только хэш
				c.Password = tempPassword()
				view := ""
				if passEditor(u) {
					view = passViewSeal(p.user, c.Password)
				}
				if _, err := tx.Exec(`UPDATE users SET pass=?, pass_view=? WHERE id=?`, hashPass(c.Password), view, p.user); err != nil {
					bad(err)
					return
				}
			}
			out.Created = append(out.Created, c)
		default:
			p.how = "left"
		}
	}

	local := map[string]int64{} // id ученика в Бугмашине → ученик Qoldau
	localOf := func(ext string) int64 {
		if id, ok := local[ext]; ok {
			return id
		}
		var id int64
		tx.QueryRow(`SELECT id FROM lang_students WHERE ext_id=?`, ext).Scan(&id)
		if id != 0 {
			local[ext] = id
		}
		return id
	}
	userOf := func(uid string) (any, string) { // учётка Qoldau и ФИО человека из Бугмашины
		p := people[uid]
		if p == nil {
			return nil, ""
		}
		resolve(p)
		if p.user != 0 {
			return p.user, p.name
		}
		return nil, p.name
	}
	for _, t := range students {
		for _, row := range t.rows {
			ext := t.get(row, "id")
			name := trunc(t.get(row, "full_name"), 200)
			if ext == "" || name == "" {
				continue
			}
			out.Students++
			tid, tname := userOf(t.get(row, "teacher_user_id"))
			extTeacher := ""
			if tid == nil {
				extTeacher = tname
			}
			dealExt := t.get(row, "source_client_key")
			var dealID any
			if dealExt != "" {
				var id int64
				if tx.QueryRow(`SELECT id FROM deals WHERE ext_id=?`, dealExt).Scan(&id) == nil {
					dealID = id
				}
			}
			// уже переносили: только дописываем учителя и сделку, если их не было
			var have int64
			var haveTeacher, haveDeal sql.NullInt64
			if tx.QueryRow(`SELECT id,teacher_id,deal_id FROM lang_students WHERE ext_id=?`, ext).Scan(&have, &haveTeacher, &haveDeal) == nil {
				local[ext] = have
				if !haveTeacher.Valid && tid != nil {
					if _, err := tx.Exec(`UPDATE lang_students SET teacher_id=?, ext_teacher='' WHERE id=?`, tid, have); err != nil {
						bad(err)
						return
					}
					out.StudFixed++
				} else if !haveTeacher.Valid && extTeacher != "" {
					tx.Exec(`UPDATE lang_students SET ext_teacher=? WHERE id=?`, trunc(extTeacher, 200), have)
				}
				if !haveDeal.Valid && dealID != nil {
					tx.Exec(`UPDATE lang_students SET deal_id=? WHERE id=? AND NOT EXISTS(SELECT 1 FROM lang_students x WHERE x.deal_id=?)`, dealID, have, dealID)
				}
				continue
			}
			program := t.get(row, "program")
			if program == "" || reSpaces.ReplaceAllString(program, "") == "1+4" {
				program = "4+1" // в Qoldau программа называется 4+1
			}
			plan, _ := strconv.Atoi(t.get(row, "monthly_lesson_plan"))
			if plan < 1 || plan > 60 {
				plan = teachPlan
			}
			arch, _ := bmBool(t.get(row, "archived"))
			vals := []any{name, trunc(t.get(row, "phone"), 50), trunc(t.get(row, "parent_name"), 200), trunc(t.get(row, "parent_phone"), 50),
				trunc(program, 50), trunc(t.get(row, "level"), 50), tid, trunc(extTeacher, 200), trunc(dealExt, 100),
				bmDay(t.get(row, "start_date")), bmDay(t.get(row, "end_date")), trunc(t.get(row, "schedule_note"), 200), trunc(t.get(row, "notes"), 2000), plan, arch}
			// ученик уже заведён из сделки 4+1 (раньше переноса): берём его, а не создаём второго
			var join int64
			var auto int
			if dealID != nil {
				tx.QueryRow(`SELECT id,auto FROM lang_students WHERE deal_id=? AND ext_id=''`, dealID).Scan(&join, &auto)
			}
			if join != 0 {
				out.StudJoined++
				out.StudDeal++
				local[ext] = join
				if _, err := tx.Exec(`UPDATE lang_students SET ext_id=? WHERE id=?`, ext, join); err != nil {
					bad(err)
					return
				}
				if auto == 1 { // его никто не правил: данные из Бугмашины полнее
					if _, err := tx.Exec(`UPDATE lang_students SET name=?,phone=?,parent_name=?,parent_phone=?,program=?,level=?,teacher_id=?,ext_teacher=?,deal_ext=?,
						start_date=?,end_date=?,schedule=?,notes=?,plan=?,archived=?,auto=0,updated_at=? WHERE id=?`, append(vals, ts, join)...); err != nil {
						bad(err)
						return
					}
				}
				continue
			}
			if dealID != nil {
				var taken int
				tx.QueryRow(`SELECT COUNT(*) FROM lang_students WHERE deal_id=?`, dealID).Scan(&taken)
				if taken > 0 {
					dealID = nil // сделка уже у другого ученика
				} else {
					out.StudDeal++
				}
			}
			res, err := tx.Exec(`INSERT INTO lang_students(name,phone,parent_name,parent_phone,program,level,teacher_id,ext_teacher,deal_ext,start_date,end_date,schedule,notes,plan,archived,
				ext_id,deal_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, append(vals, ext, dealID, teachBmTS(t.get(row, "created_at")), ts)...)
			if err != nil {
				bad(err)
				return
			}
			id, _ := res.LastInsertId()
			local[ext] = id
			out.StudNew++
		}
	}
	for _, m := range mrows {
		sid := localOf(m.stud)
		if sid == 0 {
			out.Orphans++
			continue
		}
		tid, _ := userOf(m.teacher)
		by, _ := userOf(m.author)
		credit := func() {
			switch {
			case tid == nil:
				out.NoTeacher++
			case m.byAuthor:
				out.ByAuthor++
			default:
				out.ByStudent++
			}
		}
		// уже переносили: дописываем учителя урока и автора отметки, если их не было
		var have int64
		var haveT, haveBy sql.NullInt64
		if tx.QueryRow(`SELECT id,teacher_id,by_user FROM lang_marks WHERE ext_id=?`, m.ext).Scan(&have, &haveT, &haveBy) == nil {
			if !haveT.Valid {
				if tid != nil {
					if _, err := tx.Exec(`UPDATE lang_marks SET teacher_id=? WHERE id=?`, tid, have); err != nil {
						bad(err)
						return
					}
					out.MarksFixed++
				}
				credit()
			}
			if !haveBy.Valid && by != nil {
				tx.Exec(`UPDATE lang_marks SET by_user=? WHERE id=?`, by, have)
			}
			continue
		}
		t, row := m.t, m.row
		status := t.get(row, "status")
		if MarkNames[status] == "" {
			status = "present"
		}
		var score any
		if n, err := strconv.Atoi(t.get(row, "score")); err == nil && n >= 1 && n <= 10 {
			score = n
		}
		var hw any
		if v, ok := bmBool(t.get(row, "homework_done")); ok {
			hw = v
		}
		res, err := tx.Exec(`INSERT INTO lang_marks(ext_id,student_id,day,status,score,homework,topic,note,teacher_id,by_user,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT DO NOTHING`, m.ext, sid, m.day, status, score, hw, trunc(t.get(row, "topic"), 300), trunc(t.get(row, "notes"), 1000), tid, by, teachBmTS(t.get(row, "created_at")), ts)
		if err != nil {
			bad(err)
			return
		}
		if n, _ := res.RowsAffected(); n > 0 {
			out.MarksNew++
			credit()
		} else {
			out.MarksKept++ // в этот день у ученика уже есть отметка, поставленная в Qoldau
		}
	}
	for _, t := range reports {
		for _, row := range t.rows {
			ext := t.get(row, "id")
			ps, pe := bmDay(t.get(row, "period_start")), bmDay(t.get(row, "period_end"))
			if ext == "" || ps == "" || pe == "" {
				continue
			}
			out.Reports++
			sid := localOf(t.get(row, "student_id"))
			if sid == 0 {
				continue
			}
			var score any
			if n, err := strconv.Atoi(t.get(row, "overall_score")); err == nil && n >= 1 && n <= 10 {
				score = n
			}
			aid, aname := userOf(t.get(row, "created_by"))
			if aid != nil {
				tx.Exec(`UPDATE lang_reports SET author_id=? WHERE ext_id=? AND author_id IS NULL`, aid, ext)
			}
			res, err := tx.Exec(`INSERT INTO lang_reports(ext_id,student_id,period_start,period_end,summary,achievements,weaknesses,behavior,recommendations,score,author_id,author,created_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, ext, sid, ps, pe, trunc(t.get(row, "attendance_summary"), 4000), trunc(t.get(row, "achievements"), 4000),
				trunc(t.get(row, "weaknesses"), 4000), trunc(t.get(row, "behavior"), 4000), trunc(t.get(row, "recommendations"), 4000), score, aid, trunc(aname, 200), teachBmTS(t.get(row, "created_at")))
			if err != nil {
				bad(err)
				return
			}
			if n, _ := res.RowsAffected(); n > 0 {
				out.RepNew++
			}
		}
	}
	for _, t := range logs {
		for _, row := range t.rows {
			ext := t.get(row, "id")
			if ext == "" {
				continue
			}
			out.Log++
			sid := localOf(t.get(row, "student_id"))
			if sid == 0 {
				continue
			}
			nm := func(idCol, nameCol string) string {
				if n := t.get(row, nameCol); n != "" {
					return n
				}
				if p := people[t.get(row, idCol)]; p != nil {
					return p.name
				}
				return ""
			}
			res, err := tx.Exec(`INSERT INTO lang_teacher_log(ext_id,student_id,old_teacher,new_teacher,by_name,reason,created_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`,
				ext, sid, trunc(nm("previous_teacher_user_id", "previous_teacher_name"), 200), trunc(nm("new_teacher_user_id", "new_teacher_name"), 200),
				trunc(nm("changed_by", "changed_by_name"), 200), trunc(t.get(row, "reason"), 300), teachBmTS(t.get(row, "created_at")))
			if err != nil {
				bad(err)
				return
			}
			if n, _ := res.RowsAffected(); n > 0 {
				out.LogNew++
			}
		}
	}
	for _, p := range teachers {
		it := teachImpTeacher{UID: p.uid, Name: p.name, How: p.how, Students: p.students, Marks: p.marks, Similar: p.similar, Manual: p.manual, Linked: p.linked && p.how == "found"}
		if it.Similar == nil {
			it.Similar = []int64{}
		}
		switch p.how {
		case "found":
			it.User, it.UserID = qName[p.user], p.user
			out.Matched = append(out.Matched, p.name)
		case "create":
			it.User, it.Login = p.name, p.login
			if commit {
				it.UserID = p.user
			}
		default:
			out.Unmatched = append(out.Unmatched, p.name)
		}
		out.Teachers = append(out.Teachers, it)
	}
	// ставили отметки, но учителями в Бугмашине не записаны (или учителем их отметил администратор)
	for uid, n := range authored {
		p := people[uid]
		if p != nil && p.teacher && !p.manual {
			continue
		}
		name := ""
		if p != nil {
			name = p.name
		}
		for _, v := range []string{profName[uid], empName[uid], "пользователь Бугмашины " + trunc(uid, 8)} {
			if name == "" {
				name = v
			}
		}
		roles := bmRoles[uid]
		if roles == nil {
			roles = []string{}
		}
		out.Authors = append(out.Authors, teachImpAuthor{UID: uid, Name: name, Roles: roles, Marks: n, AsTeacher: p != nil && p.manual})
	}
	sort.Slice(out.Authors, func(i, j int) bool {
		if out.Authors[i].Marks != out.Authors[j].Marks {
			return out.Authors[i].Marks > out.Authors[j].Marks
		}
		return out.Authors[i].Name < out.Authors[j].Name
	})
	if commit {
		if err := tx.Commit(); err != nil {
			bad(err)
			return
		}
		out.Done = true
		for _, c := range out.Created {
			writeAudit(u.ID, "", "Учётка учителя из Бугмашины", nil, c.Name+" → "+c.Login, true)
		}
	}
	sort.Strings(out.Matched)
	sort.Strings(out.Unmatched)
	auditDetail(r, "учеников "+strconv.Itoa(out.Students)+", отметок "+strconv.Itoa(out.Marks)+", новых учёток учителей "+strconv.Itoa(len(out.Created))+
		map[bool]string{true: " · записано", false: " · предпросмотр"}[commit])
	writeJSON(w, out)
}
