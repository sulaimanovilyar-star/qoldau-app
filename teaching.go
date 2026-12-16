package main

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Раздел «Обучение» — языковая школа (перенос раздела «Обучение · 1+4» из Бугмашины).
// Ученики программы 4+1 учат язык: группы, отметки уроков (был/опоздал/уважительная/не был,
// оценка 1–10, домашнее задание, тема), письменные отчёты учителя, досье для родителей,
// «уроки-кредиты» учителей за месяц (подсказка для бонуса в зарплату).
// Учитель (роль «Учитель») видит и отмечает только своих учеников. Всё обучение видят
// директор и администратор: назначают учителей, смотрят кредиты, переносят данные из Бугмашины.
//
// Что исправлено по сравнению с Бугмашиной:
//   - урок-кредит идёт тому учителю, кто провёл урок (в Бугмашине — текущему учителю ученика,
//     и при смене учителя посреди месяца прежний терял свои уроки);
//   - план уроков в месяц меняет только директор (в Бугмашине учитель мог сам поднять себе план);
//   - учитель не отмечает уроки в будущем и в давно закрытых месяцах;
//   - ученик без оценок не попадает в «требует внимания» только из-за того, что оценок нет;
//   - тема урока сохраняется (в Бугмашине выводилась в досье, но не хранилась);
//   - журнал смены учителя пишет сервер, подделать его из браузера нельзя;
//   - ученики из сделок 4+1 заводятся без дублей (одна сделка — один ученик).

var MarkNames = map[string]string{"present": "Был", "late": "Опоздал", "excused": "Уважительная причина", "absent": "Не был"}
var RiskNames = map[string]string{"stable": "Стабильно", "attention": "Требует внимания", "critical": "Критично", "nodata": "Нет данных"}

const teachPlan = 12   // уроков в месяц на ученика по умолчанию; недобор сгорает
const teachRate = 1167 // ₸ за урок по умолчанию: 14 000 ₸ за 12 уроков ученика (как в Бугмашине)

// teachView: смотреть раздел может ещё и тот, кому директор включил «Контроль учителей» (только смотреть:
// всё, что меняет, проверяет teachAccess). teachAll — видит всех учеников, группы и учителей.
func teachView(w http.ResponseWriter, u *User) bool {
	if u.IsDirector() || u.Role == "teacher" || u.TeachWatch {
		return true
	}
	fail(w, 403, "Раздел «Обучение» — для учителей и директора")
	return false
}

func teachAll(u *User) bool { return u.IsDirector() || u.TeachWatch }

// teachAccess: раздел открыт директору, администратору и учителю.
func teachAccess(w http.ResponseWriter, u *User) bool {
	if u.IsDirector() || u.Role == "teacher" {
		return true
	}
	fail(w, 403, "Раздел «Обучение» — для учителей и директора")
	return false
}

// ---------- ученики ----------

type LangStudent struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Phone       string `json:"phone"`
	ParentName  string `json:"parent_name"`
	ParentPhone string `json:"parent_phone"`
	Program     string `json:"program"`
	Level       string `json:"level"`
	GroupID     *int64 `json:"group_id"`
	Group       string `json:"group"`
	TeacherID   *int64 `json:"teacher_id"`
	Teacher     string `json:"teacher"`
	ExtTeacher  string `json:"ext_teacher"` // учитель в Бугмашине, если в Qoldau такого не нашлось
	DealID      *int64 `json:"deal_id"`
	StartDate   string `json:"start_date"`
	EndDate     string `json:"end_date"`
	Schedule    string `json:"schedule"`
	Notes       string `json:"notes"`
	Plan        int    `json:"plan"`
	Archived    bool   `json:"archived"`
	Auto        bool   `json:"auto"`
	Imported    bool   `json:"imported"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	// посчитано за выбранный период
	Stats   *LangStats `json:"stats,omitempty"`
	Risk    string     `json:"risk,omitempty"`
	Month   int        `json:"month_lessons"` // уроков за месяц (для плана n/12)
	Mark    *LangMark  `json:"mark"`          // отметка на выбранную дату
	LastDay string     `json:"last_day"`
}

const langCols = `s.id,s.name,s.phone,s.parent_name,s.parent_phone,s.program,s.level,s.group_id,COALESCE(g.name,''),s.teacher_id,COALESCE(t.name,''),s.ext_teacher,s.deal_id,
	s.start_date,s.end_date,s.schedule,s.notes,s.plan,s.archived,s.auto,s.ext_id<>'',s.created_at,s.updated_at`
const langFrom = ` FROM lang_students s LEFT JOIN lang_groups g ON g.id=s.group_id LEFT JOIN users t ON t.id=s.teacher_id `

func nullID(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func loadLang(where string, args ...any) ([]*LangStudent, error) {
	rows, err := db.Query(`SELECT `+langCols+langFrom+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*LangStudent{}
	for rows.Next() {
		s := &LangStudent{}
		var gid, tid, did sql.NullInt64
		if err := rows.Scan(&s.ID, &s.Name, &s.Phone, &s.ParentName, &s.ParentPhone, &s.Program, &s.Level, &gid, &s.Group, &tid, &s.Teacher, &s.ExtTeacher, &did,
			&s.StartDate, &s.EndDate, &s.Schedule, &s.Notes, &s.Plan, &s.Archived, &s.Auto, &s.Imported, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.GroupID, s.TeacherID, s.DealID = nullID(gid), nullID(tid), nullID(did)
		if s.Plan < 1 {
			s.Plan = teachPlan
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// teachStudentView: ученик, которого можно посмотреть (учитель — своего; директор и «Контроль учителей» — любого).
func teachStudentView(u *User, id int64) *LangStudent {
	if !teachAll(u) {
		return teachStudentFor(u, id)
	}
	l, err := loadLang(`WHERE s.id=? AND s.deleted=0`, id)
	if err != nil || len(l) == 0 {
		return nil
	}
	return l[0]
}

// teachStudentFor: ученик, если пользователь имеет к нему доступ (учитель — только к своим).
func teachStudentFor(u *User, id int64) *LangStudent {
	where, args := `WHERE s.id=? AND s.deleted=0`, []any{id}
	if !u.IsDirector() {
		where, args = where+` AND s.teacher_id=?`, append(args, u.ID)
	}
	l, err := loadLang(where, args...)
	if err != nil || len(l) == 0 {
		return nil
	}
	return l[0]
}

// ---------- отметки и показатели ----------

type LangMark struct {
	ID        int64  `json:"id"`
	StudentID int64  `json:"student_id"`
	Day       string `json:"day"`
	Status    string `json:"status"`
	Score     *int   `json:"score"`
	Homework  *bool  `json:"homework"`
	Topic     string `json:"topic"`
	Note      string `json:"note"`
	GroupID   *int64 `json:"group_id"`
}

const markCols = `m.id,m.student_id,m.day,m.status,m.score,m.homework,m.topic,m.note,m.group_id`

func loadMarks(q string, args ...any) ([]*LangMark, error) {
	rows, err := db.Query(`SELECT `+markCols+` FROM lang_marks m JOIN lang_students s ON s.id=m.student_id `+q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*LangMark{}
	for rows.Next() {
		m := &LangMark{}
		var sc, hw, gid sql.NullInt64
		if err := rows.Scan(&m.ID, &m.StudentID, &m.Day, &m.Status, &sc, &hw, &m.Topic, &m.Note, &gid); err != nil {
			return nil, err
		}
		if sc.Valid {
			v := int(sc.Int64)
			m.Score = &v
		}
		if hw.Valid {
			v := hw.Int64 == 1
			m.Homework = &v
		}
		m.GroupID = nullID(gid)
		out = append(out, m)
	}
	return out, rows.Err()
}

type LangStats struct {
	Total   int      `json:"total"`
	Present int      `json:"present"`
	Late    int      `json:"late"`
	Excused int      `json:"excused"`
	Absent  int      `json:"absent"`
	Att     int      `json:"att"` // посещаемость, %: был + опоздал от всех уроков
	Avg     *float64 `json:"avg"` // средняя оценка, nil — оценок нет
	HW      *int     `json:"hw"`  // домашние задания, % выполненных; nil — не отмечали
}

func langStats(marks []*LangMark) LangStats {
	st := LangStats{Total: len(marks)}
	sum, n, hwDone, hwAll := 0, 0, 0, 0
	for _, m := range marks {
		switch m.Status {
		case "present":
			st.Present++
		case "late":
			st.Late++
		case "excused":
			st.Excused++
		case "absent":
			st.Absent++
		}
		if m.Score != nil {
			sum += *m.Score
			n++
		}
		if m.Homework != nil {
			hwAll++
			if *m.Homework {
				hwDone++
			}
		}
	}
	if st.Total > 0 {
		st.Att = int(math.Round(float64(st.Present+st.Late) * 100 / float64(st.Total)))
	}
	if n > 0 {
		v := math.Round(float64(sum)*10/float64(n)) / 10
		st.Avg = &v
	}
	if hwAll > 0 {
		v := int(math.Round(float64(hwDone) * 100 / float64(hwAll)))
		st.HW = &v
	}
	return st
}

// langRisk — как в Бугмашине, но без оценок ученик не считается «требующим внимания».
func langRisk(marks []*LangMark, st LangStats) string {
	if len(marks) < 3 {
		return "nodata"
	}
	last := append([]*LangMark(nil), marks...)
	sort.Slice(last, func(i, j int) bool { return last[i].Day > last[j].Day })
	gone := last[0].Status == "absent" && last[1].Status == "absent" && last[2].Status == "absent"
	if st.Att < 70 || gone || (st.HW != nil && *st.HW < 50) {
		return "critical"
	}
	if st.Att < 85 || (st.Avg != nil && *st.Avg < 7) || (st.HW != nil && *st.HW < 80) {
		return "attention"
	}
	return "stable"
}

// teachDayOK: отметку можно ставить не в будущем; учитель — только за этот и прошлый месяц
// (закрытые месяцы уже ушли в зарплату, исправляет директор).
func teachDayOK(u *User, day string) string {
	t, ok := parseDay(day)
	if !ok {
		return "Укажи дату урока"
	}
	if day > todayS() {
		return "Урок в будущем отметить нельзя"
	}
	if !u.IsDirector() {
		n := now()
		first := time.Date(n.Year(), n.Month()-1, 1, 0, 0, 0, 0, time.Local)
		if t.Before(first) {
			return "Уроки до " + first.Format("02.01.2006") + " уже закрыты. Исправить может директор"
		}
	}
	return ""
}

// ---------- уроки-кредиты ----------

type credStudent struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Done    int    `json:"done"`    // уроков за месяц всего
	Counted int    `json:"counted"` // из них в зачёт этому учителю
	Plan    int    `json:"plan"`
}

type credTeacher struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Credits  int            `json:"credits"`
	Amount   int64          `json:"amount"`
	Students []*credStudent `json:"students"`
}

// teachCredits: уроки-кредиты учителей за месяц. Урок проведён, если есть отметка
// (прогул и уважительная причина тоже уроки — учитель был на месте). У каждого ученика
// в зачёт идут первые «план» уроков месяца (обычно 12, недобор сгорает), и каждый урок —
// тому учителю, кто его провёл.
func teachCredits(month string) map[int64]*credTeacher {
	from, to, _ := monthRange(month)
	rows, err := db.Query(`SELECT m.student_id,s.name,s.plan,COALESCE(m.teacher_id,s.teacher_id,0),COALESCE(u.name,'')
		FROM lang_marks m JOIN lang_students s ON s.id=m.student_id LEFT JOIN users u ON u.id=COALESCE(m.teacher_id,s.teacher_id)
		WHERE s.deleted=0 AND m.day BETWEEN ? AND ? ORDER BY m.student_id,m.day,m.id`, from, to)
	out := map[int64]*credTeacher{}
	if err != nil {
		return out
	}
	defer rows.Close()
	type key struct{ t, s int64 }
	per := map[key]*credStudent{}
	done := map[int64]int{}
	for rows.Next() {
		var sid, tid int64
		var name, tname string
		var plan int
		if rows.Scan(&sid, &name, &plan, &tid, &tname) != nil {
			continue
		}
		if plan < 1 {
			plan = teachPlan
		}
		done[sid]++
		if tid == 0 {
			continue // урок без учителя никому не засчитывается
		}
		t := out[tid]
		if t == nil {
			t = &credTeacher{ID: tid, Name: tname, Students: []*credStudent{}}
			out[tid] = t
		}
		cs := per[key{tid, sid}]
		if cs == nil {
			cs = &credStudent{ID: sid, Name: name, Plan: plan}
			per[key{tid, sid}] = cs
			t.Students = append(t.Students, cs)
		}
		if done[sid] <= plan {
			cs.Counted++
			t.Credits++
		}
	}
	for k, cs := range per {
		cs.Done = done[k.s]
	}
	for _, t := range out {
		sort.Slice(t.Students, func(i, j int) bool { return t.Students[i].Name < t.Students[j].Name })
	}
	return out
}

// teacherLessonCredits: уроки-кредиты учителя за месяц (YYYY-MM) — для зарплаты.
func teacherLessonCredits(uid int64, month string) int {
	if t := teachCredits(month)[uid]; t != nil {
		return t.Credits
	}
	return 0
}

func teachRateNow() int {
	n, err := strconv.Atoi(setting("teach_lesson_rate"))
	if err != nil || n < 0 {
		return teachRate
	}
	return n
}

// ---------- ученики из продаж ----------

var reLangProgram = regexp.MustCompile(`(^|[^0-9+])(4\+1|1\+4)($|[^0-9+])|язык`)

// langProgram: сделка программы 4+1 (в Бугмашине писали и «1+4») — это ученик языковой школы.
func langProgram(p string) bool {
	return reLangProgram.MatchString(reSpaces.ReplaceAllString(strings.ToLower(p), ""))
}

// syncLangFromDeals: каждая сделка 4+1 становится учеником без учителя (директор назначит).
// Одна сделка — один ученик (уникальный индекс), поэтому дублей не бывает.
// Старые сделки (обучение кончилось больше месяца назад) сразу попадают в архив.
func syncLangFromDeals() {
	type pair struct{ s, d int64 }
	var links []pair
	rows, err := db.Query(`SELECT s.id,d.id FROM lang_students s JOIN deals d ON d.ext_id=s.deal_ext
		WHERE s.deal_id IS NULL AND s.deal_ext<>'' AND NOT EXISTS(SELECT 1 FROM lang_students x WHERE x.deal_id=d.id)`)
	if err != nil {
		return
	}
	for rows.Next() {
		var p pair
		rows.Scan(&p.s, &p.d)
		links = append(links, p)
	}
	rows.Close()
	for _, p := range links {
		db.Exec(`UPDATE lang_students SET deal_id=? WHERE id=? AND deal_id IS NULL`, p.d, p.s)
	}
	type deal struct {
		id                         int64
		client, phone, date, progr string
	}
	var ds []deal
	rows, err = db.Query(`SELECT d.id,d.client,d.phone,d.date,d.program FROM deals d
		WHERE d.resolution<>'terminated' AND d.client<>'' AND NOT EXISTS(SELECT 1 FROM lang_students s WHERE s.deal_id=d.id)`)
	if err != nil {
		return
	}
	for rows.Next() {
		var d deal
		rows.Scan(&d.id, &d.client, &d.phone, &d.date, &d.progr)
		if langProgram(d.progr) {
			ds = append(ds, d)
		}
	}
	rows.Close()
	if len(ds) == 0 {
		return
	}
	// ученик, заведённый вручную под тем же ФИО и без сделки, просто привязывается к ней
	byName, dup := map[string]int64{}, map[string]bool{}
	rows, err = db.Query(`SELECT id,name FROM lang_students WHERE deal_id IS NULL AND deleted=0`)
	if err == nil {
		for rows.Next() {
			var id int64
			var n string
			rows.Scan(&id, &n)
			k := normName(n)
			if _, ok := byName[k]; ok {
				dup[k] = true
			}
			byName[k] = id
		}
		rows.Close()
	}
	ts, today := nowS(), todayS()
	for _, d := range ds {
		if id, ok := byName[normName(d.client)]; ok && !dup[normName(d.client)] {
			if res, err := db.Exec(`UPDATE lang_students SET deal_id=? WHERE id=? AND deal_id IS NULL`, d.id, id); err == nil {
				if n, _ := res.RowsAffected(); n > 0 {
					delete(byName, normName(d.client))
					continue
				}
			}
		}
		start := d.date
		st, ok := parseDay(start)
		if !ok {
			start, st = today, now()
		}
		end := st.AddDate(0, 6, 0).Format(dayLayout)
		old := end < now().AddDate(0, -1, 0).Format(dayLayout)
		db.Exec(`INSERT INTO lang_students(name,phone,program,deal_id,start_date,end_date,plan,archived,auto,created_at,updated_at)
			VALUES(?,?,'4+1',?,?,?,?,?,1,?,?) ON CONFLICT DO NOTHING`, trunc(d.client, 200), trunc(d.phone, 50), d.id, start, end, teachPlan, b2i(old), ts, ts)
	}
}

// ---------- главный экран ----------

type teachTiles struct {
	Total      int      `json:"total"`
	Unassigned int      `json:"unassigned"`
	NotMarked  int      `json:"not_marked"`     // нет ни одной отметки за период
	DayNot     int      `json:"day_not_marked"` // не отмечены на выбранную дату
	Attention  int      `json:"attention"`
	AvgAtt     *int     `json:"avg_att"`
	AvgScore   *float64 `json:"avg_score"`
	HW         *int     `json:"hw"`
	Lessons    int      `json:"lessons"`
	Absent     int      `json:"absent"`
	Late       int      `json:"late"`
	Ending     int      `json:"ending"` // обучение кончается в ближайшие 30 дней
	LastFill   string   `json:"last_fill"`
}

// teachSummary: сводка по ученикам (как summarizeTeachingStudents в Бугмашине).
func teachSummary(list []*LangStudent) teachTiles {
	var t teachTiles
	attSum, attN, scSum, scN, hwSum, hwN := 0, 0, 0.0, 0, 0, 0
	today, soon := todayS(), now().AddDate(0, 0, 30).Format(dayLayout)
	for _, s := range list {
		t.Total++
		if s.TeacherID == nil {
			t.Unassigned++
		}
		if s.Mark == nil {
			t.DayNot++
		}
		if s.EndDate != "" && s.EndDate >= today && s.EndDate <= soon {
			t.Ending++
		}
		st := s.Stats
		if st == nil || st.Total == 0 {
			t.NotMarked++
		} else {
			attSum += st.Att
			attN++
		}
		if st != nil {
			t.Lessons += st.Total
			t.Absent += st.Absent
			t.Late += st.Late
			if st.Avg != nil {
				scSum += *st.Avg
				scN++
			}
			if st.HW != nil {
				hwSum += *st.HW
				hwN++
			}
		}
		if s.Risk == "critical" || s.Risk == "attention" {
			t.Attention++
		}
		if s.LastDay > t.LastFill {
			t.LastFill = s.LastDay
		}
	}
	if attN > 0 {
		v := int(math.Round(float64(attSum) / float64(attN)))
		t.AvgAtt = &v
	}
	if scN > 0 {
		v := math.Round(scSum/float64(scN)*10) / 10
		t.AvgScore = &v
	}
	if hwN > 0 {
		v := int(math.Round(float64(hwSum) / float64(hwN)))
		t.HW = &v
	}
	return t
}

type LangGroup struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	TeacherID *int64 `json:"teacher_id"`
	Teacher   string `json:"teacher"`
	Level     string `json:"level"`
	Schedule  string `json:"schedule"`
	Note      string `json:"note"`
	Archived  bool   `json:"archived"`
	Count     int    `json:"count"` // учеников (не в архиве)
}

func loadGroups(where string, args ...any) ([]*LangGroup, error) {
	rows, err := db.Query(`SELECT g.id,g.name,g.teacher_id,COALESCE(t.name,''),g.level,g.schedule,g.note,g.archived,
		(SELECT COUNT(*) FROM lang_students s WHERE s.group_id=g.id AND s.deleted=0 AND s.archived=0)
		FROM lang_groups g LEFT JOIN users t ON t.id=g.teacher_id `+where+` ORDER BY g.archived, g.name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*LangGroup{}
	for rows.Next() {
		g := &LangGroup{}
		var tid sql.NullInt64
		if err := rows.Scan(&g.ID, &g.Name, &tid, &g.Teacher, &g.Level, &g.Schedule, &g.Note, &g.Archived, &g.Count); err != nil {
			return nil, err
		}
		g.TeacherID = nullID(tid)
		out = append(out, g)
	}
	return out, rows.Err()
}

type teachPerson struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// teachersList: учителя, которых можно назначать (активные учётки с ролью «Учитель»).
func teachersList() []teachPerson {
	out := []teachPerson{}
	rows, err := db.Query(`SELECT id,name FROM users WHERE role='teacher' AND active=1 AND deleted=0 ORDER BY name`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p teachPerson
		rows.Scan(&p.ID, &p.Name)
		out = append(out, p)
	}
	return out
}

type teachData struct {
	Period   string            `json:"period"`
	Date     string            `json:"date"`
	Month    string            `json:"month"` // месяц плана уроков и кредитов
	IsDir    bool              `json:"is_dir"`
	Watch    bool              `json:"watch,omitempty"` // «Контроль учителей»: видит всё, но только смотрит
	Students []*LangStudent    `json:"students"`
	Groups   []*LangGroup      `json:"groups"`
	Teachers []teachPerson     `json:"teachers"`
	Tiles    teachTiles        `json:"tiles"`
	Control  []any             `json:"control,omitempty"`
	Credits  map[int64]int     `json:"credits"` // учитель → уроков-кредитов за месяц
	Rate     int               `json:"rate,omitempty"`
	Marks    map[string]string `json:"mark_names"`
	Risks    map[string]string `json:"risk_names"`
}

// loadTeach собирает экран: учитель — только свои ученики и группы, директор — всё.
func loadTeach(u *User, period, date string) (*teachData, error) {
	if period != "all" && !validDay(period+"-01") {
		period = now().Format("2006-01")
	}
	if !validDay(date) {
		date = todayS()
	}
	month := period
	if period == "all" {
		month = now().Format("2006-01")
	}
	d := &teachData{Period: period, Date: date, Month: month, IsDir: teachAll(u), Watch: u.TeachWatch && !u.IsDirector(), Marks: MarkNames, Risks: RiskNames}
	where, args := `WHERE s.deleted=0`, []any{}
	gwhere, gargs := ``, []any{}
	if !teachAll(u) {
		where, args = where+` AND s.teacher_id=?`, append(args, u.ID)
		gwhere, gargs = `WHERE g.teacher_id=?`, append(gargs, u.ID)
	}
	var err error
	if d.Students, err = loadLang(where+` ORDER BY s.name`, args...); err != nil {
		return nil, err
	}
	if d.Groups, err = loadGroups(gwhere, gargs...); err != nil {
		return nil, err
	}
	byID := map[int64]*LangStudent{}
	for _, s := range d.Students {
		byID[s.ID] = s
	}
	mq, margs := where, append([]any{}, args...)
	if period != "all" {
		from, to, _ := monthRange(period)
		mq, margs = mq+` AND m.day BETWEEN ? AND ?`, append(margs, from, to)
	}
	marks, err := loadMarks(mq+` ORDER BY m.day`, margs...)
	if err != nil {
		return nil, err
	}
	per := map[int64][]*LangMark{}
	for _, m := range marks {
		per[m.StudentID] = append(per[m.StudentID], m)
	}
	dayMarks, err := loadMarks(where+` AND m.day=?`, append(append([]any{}, args...), date)...)
	if err != nil {
		return nil, err
	}
	for _, m := range dayMarks {
		if s := byID[m.StudentID]; s != nil {
			s.Mark = m
		}
	}
	// уроки за месяц плана (если смотрят «всё время» — за текущий месяц)
	from, to, _ := monthRange(month)
	cnt := map[int64]int{}
	crow, err := db.Query(`SELECT m.student_id,COUNT(*) FROM lang_marks m JOIN lang_students s ON s.id=m.student_id `+where+` AND m.day BETWEEN ? AND ? GROUP BY m.student_id`,
		append(append([]any{}, args...), from, to)...)
	if err == nil {
		for crow.Next() {
			var id int64
			var n int
			crow.Scan(&id, &n)
			cnt[id] = n
		}
		crow.Close()
	}
	active := []*LangStudent{}
	for _, s := range d.Students {
		l := per[s.ID]
		st := langStats(l)
		s.Stats, s.Risk, s.Month = &st, langRisk(l, st), cnt[s.ID]
		if len(l) > 0 {
			s.LastDay = l[len(l)-1].Day
		}
		if !s.Archived {
			active = append(active, s)
		}
	}
	d.Tiles = teachSummary(active)
	cred := teachCredits(month)
	d.Credits = map[int64]int{}
	if teachAll(u) {
		d.Teachers = teachersList()
		if u.IsDirector() { // ставка — деньги учителей: «Контролю учителей» не показываем
			d.Rate = teachRateNow()
		}
		for id, t := range cred {
			d.Credits[id] = t.Credits
		}
		// контроль учителей: у кого сколько учеников, отмечены ли, проблемные
		type ctl struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Credits int    `json:"credits"`
			teachTiles
		}
		known := map[int64]bool{}
		list := []any{}
		add := func(id int64, name string) {
			known[id] = true
			own := []*LangStudent{}
			for _, s := range active {
				if s.TeacherID != nil && *s.TeacherID == id {
					own = append(own, s)
				}
			}
			list = append(list, ctl{ID: id, Name: name, Credits: d.Credits[id], teachTiles: teachSummary(own)})
		}
		for _, t := range d.Teachers {
			add(t.ID, t.Name)
		}
		for _, s := range active { // ученики у бывшего учителя (уволен или сменил должность)
			if s.TeacherID != nil && !known[*s.TeacherID] {
				add(*s.TeacherID, s.Teacher)
			}
		}
		d.Control = list
	} else {
		d.Teachers = []teachPerson{{u.ID, u.Name}}
		if t := cred[u.ID]; t != nil {
			d.Credits[u.ID] = t.Credits
		}
	}
	return d, nil
}

func hTeaching(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachView(w, u) {
		return
	}
	syncLangFromDeals()
	q := r.URL.Query()
	d, err := loadTeach(u, q.Get("period"), q.Get("date"))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, d)
}

// ---------- карточка ученика ----------

type LangReport struct {
	ID              int64  `json:"id"`
	PeriodStart     string `json:"period_start"`
	PeriodEnd       string `json:"period_end"`
	Summary         string `json:"summary"`
	Achievements    string `json:"achievements"`
	Weaknesses      string `json:"weaknesses"`
	Behavior        string `json:"behavior"`
	Recommendations string `json:"recommendations"`
	Score           *int   `json:"score"`
	Author          string `json:"author"`
	Mine            bool   `json:"mine"` // написал этот пользователь: может удалить
	CreatedAt       string `json:"created_at"`
}

type langLog struct {
	OldTeacher string `json:"old_teacher"`
	NewTeacher string `json:"new_teacher"`
	By         string `json:"by"`
	Reason     string `json:"reason"`
	At         string `json:"at"`
}

func hTeachStudent(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachView(w, u) {
		return
	}
	s := teachStudentView(u, pathID(r))
	if s == nil {
		fail(w, 404, "Ученик не найден")
		return
	}
	marks, err := loadMarks(`WHERE m.student_id=? ORDER BY m.day`, s.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	st := langStats(marks)
	s.Stats, s.Risk = &st, langRisk(marks, st)
	reps := []LangReport{}
	rows, err := db.Query(`SELECT id,period_start,period_end,summary,achievements,weaknesses,behavior,recommendations,score,author,COALESCE(author_id,0),created_at
		FROM lang_reports WHERE student_id=? ORDER BY period_end DESC, id DESC`, s.ID)
	if err == nil {
		for rows.Next() {
			var x LangReport
			var sc sql.NullInt64
			var aid int64
			rows.Scan(&x.ID, &x.PeriodStart, &x.PeriodEnd, &x.Summary, &x.Achievements, &x.Weaknesses, &x.Behavior, &x.Recommendations, &sc, &x.Author, &aid, &x.CreatedAt)
			if sc.Valid {
				v := int(sc.Int64)
				x.Score = &v
			}
			x.Mine = aid == u.ID
			reps = append(reps, x)
		}
		rows.Close()
	}
	logs := []langLog{}
	rows, err = db.Query(`SELECT old_teacher,new_teacher,by_name,reason,created_at FROM lang_teacher_log WHERE student_id=? ORDER BY created_at DESC, id DESC`, s.ID)
	if err == nil {
		for rows.Next() {
			var x langLog
			rows.Scan(&x.OldTeacher, &x.NewTeacher, &x.By, &x.Reason, &x.At)
			logs = append(logs, x)
		}
		rows.Close()
	}
	writeJSON(w, map[string]any{"student": s, "marks": marks, "reports": reps, "log": logs, "mark_names": MarkNames, "risk_names": RiskNames,
		"company": setting("company"), "me": u.Name})
}

// ---------- добавить и изменить ученика ----------

type langIn struct {
	Name        *string `json:"name"`
	Phone       *string `json:"phone"`
	ParentName  *string `json:"parent_name"`
	ParentPhone *string `json:"parent_phone"`
	Program     *string `json:"program"`
	Level       *string `json:"level"`
	StartDate   *string `json:"start_date"`
	EndDate     *string `json:"end_date"`
	Schedule    *string `json:"schedule"`
	Notes       *string `json:"notes"`
	GroupID     *int64  `json:"group_id"`   // 0 — без группы
	TeacherID   *int64  `json:"teacher_id"` // только директор; 0 — снять учителя
	Plan        *int    `json:"plan"`       // только директор
	Reason      string  `json:"reason"`     // причина смены учителя (в журнал)
}

// teacherUser: учётка, которую можно назначить учителем.
func teacherUser(id int64) (string, bool) {
	var n string
	err := db.QueryRow(`SELECT name FROM users WHERE id=? AND role='teacher' AND active=1 AND deleted=0`, id).Scan(&n)
	return n, err == nil
}

// teachLog: запись в журнал смены учителя (пишет сервер, не браузер).
func teachLog(ex interface {
	Exec(string, ...any) (sql.Result, error)
}, sid int64, oldName, newName string, u *User, reason string) {
	ex.Exec(`INSERT INTO lang_teacher_log(student_id,old_teacher,new_teacher,by_id,by_name,reason,created_at) VALUES(?,?,?,?,?,?,?)`,
		sid, oldName, newName, u.ID, u.Name, trunc(strings.TrimSpace(reason), 300), nowS())
}

// applyLang проверяет поля и пишет их в базу. Возвращает текст ошибки для человека.
func applyLang(u *User, cur *LangStudent, in *langIn) (int64, string) {
	str := func(p *string, n int) string { return trunc(strings.TrimSpace(*p), n) }
	sets, args := []string{}, []any{}
	set := func(col string, v any) { sets, args = append(sets, col+"=?"), append(args, v) }
	if in.Name != nil {
		if str(in.Name, 200) == "" {
			return 0, "Укажи ФИО ученика"
		}
		set("name", str(in.Name, 200))
	}
	for _, f := range []struct {
		p   *string
		col string
		n   int
	}{{in.Phone, "phone", 50}, {in.ParentName, "parent_name", 200}, {in.ParentPhone, "parent_phone", 50}, {in.Program, "program", 50},
		{in.Level, "level", 50}, {in.Schedule, "schedule", 200}, {in.Notes, "notes", 2000}} {
		if f.p != nil {
			set(f.col, str(f.p, f.n))
		}
	}
	for _, f := range []struct {
		p   *string
		col string
	}{{in.StartDate, "start_date"}, {in.EndDate, "end_date"}} {
		if f.p != nil {
			v := strings.TrimSpace(*f.p)
			if v != "" && !validDay(v) {
				return 0, "Дата в формате ГГГГ-ММ-ДД"
			}
			set(f.col, v)
		}
	}
	// учитель: директор назначает, учитель новых учеников заводит на себя
	var newTeacher *int64
	teacherChanged, newName := false, ""
	if cur == nil && !u.IsDirector() {
		newTeacher, teacherChanged, newName = &u.ID, true, u.Name
	}
	if u.IsDirector() && in.TeacherID != nil {
		if *in.TeacherID == 0 {
			newTeacher, teacherChanged = nil, cur != nil && cur.TeacherID != nil
		} else {
			n, ok := teacherUser(*in.TeacherID)
			if !ok {
				return 0, "Такого учителя нет. Учителю нужна учётка с должностью «Учитель»"
			}
			newTeacher, newName = in.TeacherID, n
			teacherChanged = cur == nil || cur.TeacherID == nil || *cur.TeacherID != *in.TeacherID
		}
	}
	reason := in.Reason
	if in.GroupID != nil {
		if *in.GroupID == 0 {
			set("group_id", nil)
		} else {
			var gname string
			var gt sql.NullInt64
			if db.QueryRow(`SELECT name,teacher_id FROM lang_groups WHERE id=?`, *in.GroupID).Scan(&gname, &gt) != nil {
				return 0, "Группа не найдена"
			}
			if !u.IsDirector() && (!gt.Valid || gt.Int64 != u.ID) {
				return 0, "Это не твоя группа"
			}
			if u.IsDirector() && gt.Valid && in.TeacherID != nil && *in.TeacherID != 0 && *in.TeacherID != gt.Int64 {
				return 0, "В группе «" + gname + "» другой учитель. Выбери группу этого учителя или «без группы»"
			}
			set("group_id", *in.GroupID)
			// в группе один учитель: ученик переходит к учителю группы
			if u.IsDirector() && gt.Valid && (in.TeacherID == nil || *in.TeacherID == 0) {
				if n, ok := teacherUser(gt.Int64); ok && (cur == nil || cur.TeacherID == nil || *cur.TeacherID != gt.Int64) {
					v := gt.Int64
					newTeacher, newName, teacherChanged = &v, n, true
					if reason == "" {
						reason = "Перевод в группу «" + gname + "»"
					}
				}
			}
		}
	}
	// в группе один учитель: ученик, переданный другому учителю, выходит из группы прежнего
	if teacherChanged && cur != nil && cur.GroupID != nil && in.GroupID == nil {
		var gt sql.NullInt64
		db.QueryRow(`SELECT teacher_id FROM lang_groups WHERE id=?`, *cur.GroupID).Scan(&gt)
		if gt.Valid && (newTeacher == nil || *newTeacher != gt.Int64) {
			set("group_id", nil)
		}
	}
	if teacherChanged {
		set("teacher_id", newTeacher)
		if newTeacher != nil {
			set("ext_teacher", "")
		}
	}
	if in.Plan != nil && u.IsDirector() {
		if *in.Plan < 1 || *in.Plan > 60 {
			return 0, "План уроков в месяц — от 1 до 60"
		}
		set("plan", *in.Plan)
	}
	ts := nowS()
	set("updated_at", ts)
	tx, err := db.Begin()
	if err != nil {
		return 0, err.Error()
	}
	defer tx.Rollback()
	var id int64
	if cur == nil {
		set("created_at", ts)
		set("created_by", u.ID)
		cols := make([]string, len(sets))
		for i, s := range sets {
			cols[i] = strings.TrimSuffix(s, "=?")
		}
		res, err := tx.Exec(`INSERT INTO lang_students(`+strings.Join(cols, ",")+`) VALUES(?`+strings.Repeat(",?", len(cols)-1)+`)`, args...)
		if err != nil {
			return 0, err.Error()
		}
		id, _ = res.LastInsertId()
	} else {
		id = cur.ID
		set("auto", 0) // ученика поправили руками: перенос из Бугмашины его уже не перезапишет
		if _, err := tx.Exec(`UPDATE lang_students SET `+strings.Join(sets, ",")+` WHERE id=?`, append(args, id)...); err != nil {
			return 0, err.Error()
		}
	}
	if teacherChanged && cur != nil {
		old := cur.Teacher
		if cur.TeacherID == nil {
			old = ""
		}
		teachLog(tx, id, old, newName, u, reason)
	}
	if err := tx.Commit(); err != nil {
		return 0, err.Error()
	}
	return id, ""
}

func hTeachCreate(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	var in langIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.Name == nil {
		fail(w, 400, "Укажи ФИО ученика")
		return
	}
	if in.Program == nil || strings.TrimSpace(*in.Program) == "" {
		p := "4+1"
		in.Program = &p
	}
	id, msg := applyLang(u, nil, &in)
	if msg != "" {
		fail(w, 400, msg)
		return
	}
	auditDetail(r, strings.TrimSpace(*in.Name))
	writeJSON(w, map[string]any{"id": id})
}

func hTeachUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	cur := teachStudentFor(u, pathID(r))
	if cur == nil {
		fail(w, 404, "Ученик не найден")
		return
	}
	var in langIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if _, msg := applyLang(u, cur, &in); msg != "" {
		fail(w, 400, msg)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// hTeachDelete: ученик скрывается (отметки и отчёты остаются в базе), из сделки заново не заводится.
func hTeachDelete(w http.ResponseWriter, r *http.Request, u *User) {
	res, _ := db.Exec(`UPDATE lang_students SET deleted=1, updated_at=? WHERE id=? AND deleted=0`, nowS(), pathID(r))
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Ученик не найден")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// teachIDs: ученики из списка, к которым у пользователя есть доступ.
func teachIDs(u *User, ids []int64) []*LangStudent {
	out := []*LangStudent{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] || len(out) >= 1000 {
			continue
		}
		seen[id] = true
		if s := teachStudentFor(u, id); s != nil {
			out = append(out, s)
		}
	}
	return out
}

func hTeachArchive(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	var in struct {
		IDs      []int64 `json:"ids"`
		Archived bool    `json:"archived"`
	}
	if readJSON(r, &in) != nil || len(in.IDs) == 0 {
		fail(w, 400, "Выбери учеников")
		return
	}
	list := teachIDs(u, in.IDs)
	if len(list) == 0 {
		fail(w, 404, "Ученики не найдены")
		return
	}
	n := 0
	for _, s := range list {
		if s.Archived != in.Archived {
			db.Exec(`UPDATE lang_students SET archived=?, updated_at=? WHERE id=?`, b2i(in.Archived), nowS(), s.ID)
			n++
		}
	}
	auditDetail(r, strconv.Itoa(n)+" "+plural(n, "ученик", "ученика", "учеников"))
	writeJSON(w, map[string]any{"changed": n})
}

// hTeachAssign: директор назначает (или снимает) учителя сразу нескольким ученикам.
func hTeachAssign(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		IDs       []int64 `json:"ids"`
		TeacherID int64   `json:"teacher_id"` // 0 — снять учителя
		Reason    string  `json:"reason"`
	}
	if readJSON(r, &in) != nil || len(in.IDs) == 0 {
		fail(w, 400, "Выбери учеников")
		return
	}
	name := ""
	var tid any
	if in.TeacherID != 0 {
		n, ok := teacherUser(in.TeacherID)
		if !ok {
			fail(w, 400, "Такого учителя нет. Учителю нужна учётка с должностью «Учитель»")
			return
		}
		name, tid = n, in.TeacherID
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	n := 0
	for _, s := range teachIDs(u, in.IDs) {
		if (s.TeacherID == nil && in.TeacherID == 0) || (s.TeacherID != nil && *s.TeacherID == in.TeacherID) {
			continue
		}
		old := s.Teacher
		if s.TeacherID == nil {
			old = ""
		}
		// в группе один учитель: из группы другого учителя ученик выходит
		if _, err := tx.Exec(`UPDATE lang_students SET teacher_id=?, ext_teacher=CASE WHEN ? IS NULL THEN ext_teacher ELSE '' END, auto=0, updated_at=?,
			group_id=CASE WHEN group_id IN (SELECT id FROM lang_groups WHERE teacher_id IS NOT ?) THEN NULL ELSE group_id END WHERE id=?`, tid, tid, nowS(), tid, s.ID); err != nil {
			fail(w, 500, err.Error())
			return
		}
		reason := in.Reason
		if reason == "" && len(in.IDs) > 1 {
			reason = "Массовое назначение"
		}
		teachLog(tx, s.ID, old, name, u, reason)
		n++
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	who := name
	if who == "" {
		who = "без учителя"
	}
	auditDetail(r, strconv.Itoa(n)+" "+plural(n, "ученик", "ученика", "учеников")+" → "+who)
	writeJSON(w, map[string]any{"changed": n})
}

// ---------- отметки уроков ----------

// hTeachMark: поставить или поправить отметку ученика на дату (статус, оценка, ДЗ, тема, комментарий).
func hTeachMark(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	var in map[string]json.RawMessage
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	var sid int64
	var day string
	json.Unmarshal(in["student_id"], &sid)
	json.Unmarshal(in["day"], &day)
	s := teachStudentFor(u, sid)
	if s == nil {
		fail(w, 404, "Ученик не найден")
		return
	}
	auditDetail(r, s.Name+" · "+fd(day)) // и для неудачной попытки: видно, какой урок пытались отметить
	if s.Archived {
		fail(w, 400, "Ученик в архиве. Верни его из архива, чтобы отмечать уроки")
		return
	}
	if msg := teachDayOK(u, day); msg != "" {
		fail(w, 400, msg)
		return
	}
	sets, args := []string{}, []any{}
	status := ""
	if raw, ok := in["status"]; ok {
		json.Unmarshal(raw, &status)
		if MarkNames[status] == "" {
			fail(w, 400, "Неизвестная отметка")
			return
		}
		sets, args = append(sets, "status=?"), append(args, status)
	}
	if raw, ok := in["score"]; ok {
		var v *int
		if json.Unmarshal(raw, &v) != nil || (v != nil && (*v < 1 || *v > 10)) {
			fail(w, 400, "Оценка — от 1 до 10")
			return
		}
		sets, args = append(sets, "score=?"), append(args, v)
	}
	if raw, ok := in["homework"]; ok {
		var v *bool
		if json.Unmarshal(raw, &v) != nil {
			fail(w, 400, "Неверная отметка ДЗ")
			return
		}
		var x any
		if v != nil {
			x = b2i(*v)
		}
		sets, args = append(sets, "homework=?"), append(args, x)
	}
	for _, f := range []struct {
		k string
		n int
	}{{"topic", 300}, {"note", 1000}} {
		if raw, ok := in[f.k]; ok {
			var v string
			json.Unmarshal(raw, &v)
			sets, args = append(sets, f.k+"=?"), append(args, trunc(strings.TrimSpace(v), f.n))
		}
	}
	ts := nowS()
	var mid int64
	if db.QueryRow(`SELECT id FROM lang_marks WHERE student_id=? AND day=?`, s.ID, day).Scan(&mid) == nil {
		if len(sets) > 0 {
			sets, args = append(sets, "updated_at=?", "by_user=?"), append(args, ts, u.ID)
			if _, err := db.Exec(`UPDATE lang_marks SET `+strings.Join(sets, ",")+` WHERE id=?`, append(args, mid)...); err != nil {
				fail(w, 500, err.Error())
				return
			}
		}
	} else {
		if status == "" {
			sets, args = append(sets, "status=?"), append(args, "present")
		}
		// урок засчитывается учителю, который ведёт ученика сейчас
		sets, args = append(sets, "student_id=?", "day=?", "teacher_id=?", "group_id=?", "by_user=?", "created_at=?", "updated_at=?"),
			append(args, s.ID, day, s.TeacherID, s.GroupID, u.ID, ts, ts)
		cols := make([]string, len(sets))
		for i, c := range sets {
			cols[i] = strings.TrimSuffix(c, "=?")
		}
		res, err := db.Exec(`INSERT INTO lang_marks(`+strings.Join(cols, ",")+`) VALUES(?`+strings.Repeat(",?", len(cols)-1)+`)`, args...)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		mid, _ = res.LastInsertId()
	}
	ms, _ := loadMarks(`WHERE m.id=?`, mid)
	if len(ms) == 0 {
		fail(w, 500, "Отметка не сохранилась")
		return
	}
	auditDetail(r, s.Name+" · "+fd(day)+" · "+MarkNames[ms[0].Status])
	writeJSON(w, ms[0])
}

func fd(day string) string {
	if t, ok := parseDay(day); ok {
		return t.Format("02.01.2006")
	}
	return day
}

func hTeachMarkClear(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	var in struct {
		StudentID int64  `json:"student_id"`
		Day       string `json:"day"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	s := teachStudentFor(u, in.StudentID)
	if s == nil {
		fail(w, 404, "Ученик не найден")
		return
	}
	if msg := teachDayOK(u, in.Day); msg != "" {
		fail(w, 400, msg)
		return
	}
	db.Exec(`DELETE FROM lang_marks WHERE student_id=? AND day=?`, s.ID, in.Day)
	auditDetail(r, s.Name+" · "+fd(in.Day))
	writeJSON(w, map[string]any{"ok": true})
}

// hTeachMarkBulk: отметить сразу несколько учеников (или всю группу) за день или период.
func hTeachMarkBulk(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	var in struct {
		IDs       []int64 `json:"ids"`
		GroupID   int64   `json:"group_id"`
		From      string  `json:"from"`
		To        string  `json:"to"`
		Status    string  `json:"status"`
		Topic     string  `json:"topic"`
		Weekdays  bool    `json:"weekdays"`  // только будни
		Overwrite bool    `json:"overwrite"` // заменить уже стоящие отметки
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.Status == "" {
		in.Status = "present"
	}
	if MarkNames[in.Status] == "" {
		fail(w, 400, "Неизвестная отметка")
		return
	}
	if in.To == "" {
		in.To = in.From
	}
	for _, d := range []string{in.From, in.To} {
		if msg := teachDayOK(u, d); msg != "" {
			fail(w, 400, msg)
			return
		}
	}
	if in.From > in.To {
		fail(w, 400, "Начало периода позже конца")
		return
	}
	ids := in.IDs
	if in.GroupID != 0 {
		var gt sql.NullInt64
		if db.QueryRow(`SELECT teacher_id FROM lang_groups WHERE id=?`, in.GroupID).Scan(&gt) != nil {
			fail(w, 404, "Группа не найдена")
			return
		}
		if !u.IsDirector() && (!gt.Valid || gt.Int64 != u.ID) {
			fail(w, 403, "Это не твоя группа")
			return
		}
		rows, _ := db.Query(`SELECT id FROM lang_students WHERE group_id=? AND deleted=0 AND archived=0`, in.GroupID)
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
	}
	list := []*LangStudent{}
	for _, s := range teachIDs(u, ids) {
		if !s.Archived {
			list = append(list, s)
		}
	}
	if len(list) == 0 {
		fail(w, 400, "Нет учеников для отметки")
		return
	}
	days := []string{}
	t0, _ := parseDay(in.From)
	t1, _ := parseDay(in.To)
	for t := t0; !t.After(t1); t = t.AddDate(0, 0, 1) {
		if in.Weekdays && (t.Weekday() == time.Saturday || t.Weekday() == time.Sunday) {
			continue
		}
		days = append(days, t.Format(dayLayout))
	}
	if len(days) == 0 {
		fail(w, 400, "В периоде нет подходящих дней")
		return
	}
	if len(days) > 62 {
		fail(w, 400, "Период слишком длинный: не больше двух месяцев за раз")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	ts, topic := nowS(), trunc(strings.TrimSpace(in.Topic), 300)
	added, changed := 0, 0
	for _, s := range list {
		for _, d := range days {
			res, err := tx.Exec(`INSERT INTO lang_marks(student_id,day,status,topic,teacher_id,group_id,by_user,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)
				ON CONFLICT(student_id,day) DO NOTHING`, s.ID, d, in.Status, topic, s.TeacherID, s.GroupID, u.ID, ts, ts)
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			if n, _ := res.RowsAffected(); n > 0 {
				added++
				continue
			}
			if in.Overwrite {
				res, err := tx.Exec(`UPDATE lang_marks SET status=?, topic=CASE WHEN ?<>'' THEN ? ELSE topic END, by_user=?, updated_at=? WHERE student_id=? AND day=? AND (status<>? OR (?<>'' AND topic<>?))`,
					in.Status, topic, topic, u.ID, ts, s.ID, d, in.Status, topic, topic)
				if err != nil {
					fail(w, 500, err.Error())
					return
				}
				if n, _ := res.RowsAffected(); n > 0 {
					changed++
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, MarkNames[in.Status]+" · "+fd(in.From)+" – "+fd(in.To)+" · новых "+strconv.Itoa(added)+", изменено "+strconv.Itoa(changed))
	writeJSON(w, map[string]any{"added": added, "changed": changed})
}

// ---------- отчёты учителя ----------

func hTeachReport(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	s := teachStudentFor(u, pathID(r))
	if s == nil {
		fail(w, 404, "Ученик не найден")
		return
	}
	var in struct {
		PeriodStart     string `json:"period_start"`
		PeriodEnd       string `json:"period_end"`
		Summary         string `json:"summary"`
		Achievements    string `json:"achievements"`
		Weaknesses      string `json:"weaknesses"`
		Behavior        string `json:"behavior"`
		Recommendations string `json:"recommendations"`
		Score           *int   `json:"score"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if !validDay(in.PeriodStart) || !validDay(in.PeriodEnd) {
		fail(w, 400, "Укажи период отчёта")
		return
	}
	if in.PeriodStart > in.PeriodEnd {
		fail(w, 400, "Начало периода позже конца")
		return
	}
	if in.Score != nil && (*in.Score < 1 || *in.Score > 10) {
		fail(w, 400, "Общая оценка — от 1 до 10")
		return
	}
	t := func(s string) string { return trunc(strings.TrimSpace(s), 4000) }
	f := []string{t(in.Summary), t(in.Achievements), t(in.Weaknesses), t(in.Behavior), t(in.Recommendations)}
	if strings.Join(f, "") == "" && in.Score == nil {
		fail(w, 400, "Отчёт пустой — заполни хотя бы одно поле")
		return
	}
	res, err := db.Exec(`INSERT INTO lang_reports(student_id,period_start,period_end,summary,achievements,weaknesses,behavior,recommendations,score,author_id,author,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, s.ID, in.PeriodStart, in.PeriodEnd, f[0], f[1], f[2], f[3], f[4], in.Score, u.ID, u.Name, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	auditDetail(r, s.Name+" · "+fd(in.PeriodStart)+" – "+fd(in.PeriodEnd))
	writeJSON(w, map[string]any{"id": id})
}

// hTeachReportDelete: директор удаляет любой отчёт, учитель — только свой и по своему ученику.
func hTeachReportDelete(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	var sid int64
	var aid sql.NullInt64
	if db.QueryRow(`SELECT student_id,author_id FROM lang_reports WHERE id=?`, pathID(r)).Scan(&sid, &aid) != nil {
		fail(w, 404, "Отчёт не найден")
		return
	}
	s := teachStudentFor(u, sid)
	if s == nil || (!u.IsDirector() && (!aid.Valid || aid.Int64 != u.ID)) {
		fail(w, 403, "Удалить можно только свой отчёт")
		return
	}
	db.Exec(`DELETE FROM lang_reports WHERE id=?`, pathID(r))
	auditDetail(r, s.Name)
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- группы ----------

type langGroupIn struct {
	Name      *string `json:"name"`
	Level     *string `json:"level"`
	Schedule  *string `json:"schedule"`
	Note      *string `json:"note"`
	Archived  *bool   `json:"archived"`
	TeacherID *int64  `json:"teacher_id"` // только директор; 0 — без учителя
}

// langGroupView: группа, которую можно посмотреть (учитель — свою; директор и «Контроль учителей» — любую).
func langGroupView(u *User, id int64) *LangGroup {
	if !teachAll(u) {
		return langGroupFor(u, id)
	}
	l, err := loadGroups(`WHERE g.id=?`, id)
	if err != nil || len(l) == 0 {
		return nil
	}
	return l[0]
}

func langGroupFor(u *User, id int64) *LangGroup {
	where, args := `WHERE g.id=?`, []any{id}
	if !u.IsDirector() {
		where, args = where+` AND g.teacher_id=?`, append(args, u.ID)
	}
	l, err := loadGroups(where, args...)
	if err != nil || len(l) == 0 {
		return nil
	}
	return l[0]
}

func hTeachGroupCreate(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	var in langGroupIn
	if readJSON(r, &in) != nil || in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		fail(w, 400, "Напиши название группы")
		return
	}
	var tid any
	if !u.IsDirector() {
		tid = u.ID
	} else if in.TeacherID != nil && *in.TeacherID != 0 {
		if _, ok := teacherUser(*in.TeacherID); !ok {
			fail(w, 400, "Такого учителя нет. Учителю нужна учётка с должностью «Учитель»")
			return
		}
		tid = *in.TeacherID
	}
	s := func(p *string, n int) string {
		if p == nil {
			return ""
		}
		return trunc(strings.TrimSpace(*p), n)
	}
	ts := nowS()
	res, err := db.Exec(`INSERT INTO lang_groups(name,teacher_id,level,schedule,note,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		s(in.Name, 100), tid, s(in.Level, 50), s(in.Schedule, 200), s(in.Note, 1000), ts, ts)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	auditDetail(r, s(in.Name, 100))
	writeJSON(w, map[string]any{"id": id})
}

// hTeachGroupUpdate: смена учителя группы переводит к нему всех её учеников (с записью в журнал).
func hTeachGroupUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachAccess(w, u) {
		return
	}
	g := langGroupFor(u, pathID(r))
	if g == nil {
		fail(w, 404, "Группа не найдена")
		return
	}
	var in langGroupIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	sets, args := []string{}, []any{}
	for _, f := range []struct {
		p   *string
		col string
		n   int
	}{{in.Name, "name", 100}, {in.Level, "level", 50}, {in.Schedule, "schedule", 200}, {in.Note, "note", 1000}} {
		if f.p != nil {
			v := trunc(strings.TrimSpace(*f.p), f.n)
			if f.col == "name" && v == "" {
				fail(w, 400, "Напиши название группы")
				return
			}
			sets, args = append(sets, f.col+"=?"), append(args, v)
		}
	}
	if in.Archived != nil {
		sets, args = append(sets, "archived=?"), append(args, b2i(*in.Archived))
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	if u.IsDirector() && in.TeacherID != nil {
		cur := int64(0)
		if g.TeacherID != nil {
			cur = *g.TeacherID
		}
		if *in.TeacherID != cur {
			var tid any
			name := ""
			if *in.TeacherID != 0 {
				n, ok := teacherUser(*in.TeacherID)
				if !ok {
					fail(w, 400, "Такого учителя нет. Учителю нужна учётка с должностью «Учитель»")
					return
				}
				tid, name = *in.TeacherID, n
			}
			sets, args = append(sets, "teacher_id=?"), append(args, tid)
			if tid != nil {
				l, _ := loadLang(`WHERE s.group_id=? AND s.deleted=0 AND (s.teacher_id IS NULL OR s.teacher_id<>?)`, g.ID, tid)
				for _, s := range l {
					tx.Exec(`UPDATE lang_students SET teacher_id=?, ext_teacher='', auto=0, updated_at=? WHERE id=?`, tid, nowS(), s.ID)
					old := s.Teacher
					if s.TeacherID == nil {
						old = ""
					}
					teachLog(tx, s.ID, old, name, u, "Смена учителя группы «"+g.Name+"»")
				}
			}
		}
	}
	if len(sets) > 0 {
		sets, args = append(sets, "updated_at=?"), append(args, nowS())
		if _, err := tx.Exec(`UPDATE lang_groups SET `+strings.Join(sets, ",")+` WHERE id=?`, append(args, g.ID)...); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func hTeachGroupDelete(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	res, _ := db.Exec(`DELETE FROM lang_groups WHERE id=?`, id)
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Группа не найдена")
		return
	}
	db.Exec(`UPDATE lang_marks SET group_id=NULL WHERE group_id=?`, id)
	writeJSON(w, map[string]any{"ok": true})
}

// hTeachGroup: группа, её ученики и проведённые уроки (по датам) за период.
func hTeachGroup(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachView(w, u) {
		return
	}
	g := langGroupView(u, pathID(r))
	if g == nil {
		fail(w, 404, "Группа не найдена")
		return
	}
	where, args := `WHERE s.group_id=? AND s.deleted=0`, []any{g.ID}
	if !teachAll(u) {
		where, args = where+` AND s.teacher_id=?`, append(args, u.ID)
	}
	students, err := loadLang(where+` ORDER BY s.archived, s.name`, args...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	period := r.URL.Query().Get("period")
	q, qa := `WHERE group_id=?`, []any{g.ID}
	if period != "all" {
		if !validDay(period + "-01") {
			period = now().Format("2006-01")
		}
		from, to, _ := monthRange(period)
		q, qa = q+` AND day BETWEEN ? AND ?`, append(qa, from, to)
	}
	type lesson struct {
		Day     string `json:"day"`
		Topic   string `json:"topic"`
		Present int    `json:"present"`
		Late    int    `json:"late"`
		Excused int    `json:"excused"`
		Absent  int    `json:"absent"`
	}
	lessons := []lesson{}
	rows, err := db.Query(`SELECT day,MAX(topic),SUM(status='present'),SUM(status='late'),SUM(status='excused'),SUM(status='absent') FROM lang_marks `+q+` GROUP BY day ORDER BY day DESC`, qa...)
	if err == nil {
		for rows.Next() {
			var l lesson
			rows.Scan(&l.Day, &l.Topic, &l.Present, &l.Late, &l.Excused, &l.Absent)
			lessons = append(lessons, l)
		}
		rows.Close()
	}
	auditDetail(r, g.Name)
	writeJSON(w, map[string]any{"group": g, "students": students, "lessons": lessons, "period": period})
}

// ---------- уроки-кредиты, ставка, выгрузка ----------

func hTeachCredits(w http.ResponseWriter, r *http.Request, u *User) {
	month := r.URL.Query().Get("month")
	if !validDay(month + "-01") {
		month = now().Format("2006-01")
	}
	rate := teachRateNow()
	list := []*credTeacher{}
	for _, t := range teachCredits(month) {
		t.Amount = int64(t.Credits) * int64(rate)
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	auditDetail(r, monthRU(month))
	writeJSON(w, map[string]any{"month": month, "rate": rate, "teachers": list})
}

var monthsRU = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}

func monthRU(m string) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m
	}
	return monthsRU[t.Month()-1] + " " + strconv.Itoa(t.Year())
}

func hTeachRate(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Rate int `json:"rate"`
	}
	if readJSON(r, &in) != nil || in.Rate < 0 || in.Rate > 1_000_000 {
		fail(w, 400, "Ставка за урок — целое число тенге, от 0")
		return
	}
	if _, err := db.Exec(`INSERT INTO settings(key,value) VALUES('teach_lesson_rate',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, strconv.Itoa(in.Rate)); err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, fmtMoney(int64(in.Rate))+" за урок")
	writeJSON(w, map[string]any{"ok": true})
}

// hTeachExport: список учеников с показателями за период — файл для Excel (только директор).
func hTeachExport(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	d, err := loadTeach(u, q.Get("period"), "")
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="obuchenie-`+d.Period+`.csv"`)
	w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := newSemicolonCSV(w)
	cw.Write([]string{"ФИО", "Телефон", "Родитель", "Тел. родителя", "Учитель", "Группа", "Программа", "Уровень", "Начало", "Завершение", "Расписание",
		"План в месяц", "Уроков за период", "Посещаемость %", "Ср. оценка", "ДЗ %", "Состояние", "Архив"})
	for _, s := range d.Students {
		st := s.Stats
		avg, hw := "", ""
		if st.Avg != nil {
			avg = strconv.FormatFloat(*st.Avg, 'f', 1, 64)
		}
		if st.HW != nil {
			hw = strconv.Itoa(*st.HW)
		}
		teacher := s.Teacher
		if s.TeacherID == nil {
			teacher = ""
		}
		arch := ""
		if s.Archived {
			arch = "да"
		}
		cw.Write([]string{csvSafe(s.Name), csvSafe(s.Phone), csvSafe(s.ParentName), csvSafe(s.ParentPhone), csvSafe(teacher), csvSafe(s.Group), csvSafe(s.Program),
			csvSafe(s.Level), s.StartDate, s.EndDate, csvSafe(s.Schedule), strconv.Itoa(s.Plan), strconv.Itoa(st.Total), strconv.Itoa(st.Att), avg, hw, RiskNames[s.Risk], arch})
	}
	cw.Flush()
	auditDetail(r, strconv.Itoa(len(d.Students))+" "+plural(len(d.Students), "ученик", "ученика", "учеников")+" · "+d.Period)
}

func newSemicolonCSV(w io.Writer) *csv.Writer {
	cw := csv.NewWriter(w)
	cw.Comma = ';' // так Excel с русскими настройками сразу раскладывает по столбцам
	return cw
}

func plural(n int, a, b, c string) string {
	n %= 100
	if n < 0 {
		n = -n
	}
	if n > 10 && n < 20 {
		return c
	}
	switch n % 10 {
	case 1:
		return a
	case 2, 3, 4:
		return b
	}
	return c
}

// teachAuditName: для журнала действий — имя ученика или группы из адреса запроса.
func teachAuditName(r *http.Request) string {
	id := pathID(r)
	if id == 0 {
		return ""
	}
	var n string
	switch {
	case strings.Contains(r.Pattern, "/api/teaching/students/{id}"):
		db.QueryRow(`SELECT name FROM lang_students WHERE id=?`, id).Scan(&n)
	case strings.Contains(r.Pattern, "/api/teaching/groups/{id}"):
		db.QueryRow(`SELECT 'группа «'||name||'»' FROM lang_groups WHERE id=?`, id).Scan(&n)
	case strings.Contains(r.Pattern, "/api/teaching/reports/{id}"):
		db.QueryRow(`SELECT s.name FROM lang_reports x JOIN lang_students s ON s.id=x.student_id WHERE x.id=?`, id).Scan(&n)
	}
	return n
}

// ---------- перенос из Бугмашины ----------
//
// Обучение в Бугмашине лежит не в app_state, а в отдельных таблицах Supabase. Директор выгружает
// их в CSV (Table editor → Export → CSV) и загружает сюда сразу пачкой:
//   language_students — ученики, language_attendance — отметки, language_student_reports — отчёты,
//   language_student_teacher_log — смены учителя, user_profiles или employees — чтобы узнать имена учителей.
// Таблица узнаётся по столбцам. Сначала показываем, что будет, без записи; commit=1 пишет всё
// одной транзакцией. Повтор не создаёт дублей: у каждой строки остаётся её id из Бугмашины.
// Адреса почты из user_profiles никуда не записываются — берём только ФИО.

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

type teachImpRep struct {
	Files      []string `json:"files"`   // какие таблицы узнали
	Unknown    []string `json:"unknown"` // файлы, не похожие на таблицы обучения
	Students   int      `json:"students"`
	StudNew    int      `json:"students_new"`
	StudJoined int      `json:"students_joined"` // совпали с учеником, заведённым из сделки 4+1
	StudDeal   int      `json:"students_deal"`   // связаны со сделкой в Qoldau
	Marks      int      `json:"marks"`
	MarksNew   int      `json:"marks_new"`
	Orphans    int      `json:"marks_orphan"` // отметки ученика, которого нет ни в файле, ни в Qoldau
	Reports    int      `json:"reports"`
	RepNew     int      `json:"reports_new"`
	Log        int      `json:"log"`
	LogNew     int      `json:"log_new"`
	Matched    []string `json:"teachers_matched"`
	Unmatched  []string `json:"teachers_unmatched"`
	Done       bool     `json:"done"`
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
	out := teachImpRep{Files: []string{}, Unknown: []string{}, Matched: []string{}, Unmatched: []string{}}
	var students, marks, reports, logs []*bmTable
	names := map[string]string{} // id пользователя Бугмашины → ФИО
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
				for _, p := range [][2]string{{"previous_teacher_user_id", "previous_teacher_name"}, {"new_teacher_user_id", "new_teacher_name"}} {
					if id, n := t.get(row, p[0]), t.get(row, p[1]); id != "" && n != "" {
						names[id] = n
					}
				}
			}
		case t.has("full_name", "id") && (t.has("teacher_user_id") || t.has("start_date")):
			students, label = append(students, t), "ученики"
		case t.has("id", "full_name"):
			label = "имена пользователей"
			for _, row := range t.rows {
				if id, n := t.get(row, "id"), t.get(row, "full_name"); id != "" && n != "" {
					names[id] = n
				}
			}
		case t.has("user_id", "name"):
			label = "сотрудники"
			for _, row := range t.rows {
				if id, n := t.get(row, "user_id"), t.get(row, "name"); id != "" && n != "" {
					names[id] = n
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
	// учителя: по ФИО среди учёток Qoldau (сначала с должностью «Учитель»), только однозначно
	type cand struct {
		id      int64
		teacher bool
	}
	byName := map[string][]cand{}
	ur, err := db.Query(`SELECT id,name,role FROM users WHERE deleted=0`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for ur.Next() {
		var id int64
		var n, role string
		ur.Scan(&id, &n, &role)
		byName[normName(n)] = append(byName[normName(n)], cand{id, role == "teacher"})
	}
	ur.Close()
	userByName := func(n string) (int64, bool) {
		c := byName[normName(n)]
		var t []cand
		for _, x := range c {
			if x.teacher {
				t = append(t, x)
			}
		}
		if len(t) == 1 {
			return t[0].id, true
		}
		if len(t) == 0 && len(c) == 1 {
			return c[0].id, true
		}
		return 0, false
	}
	seenT := map[string]bool{}
	teacherOf := func(bmID string) (any, string) {
		if bmID == "" {
			return nil, ""
		}
		n := names[bmID]
		if n == "" {
			n = "учитель Бугмашины " + trunc(bmID, 8)
		}
		id, ok := userByName(n)
		if !seenT[n] {
			seenT[n] = true
			if ok {
				out.Matched = append(out.Matched, n)
			} else {
				out.Unmatched = append(out.Unmatched, n)
			}
		}
		if ok {
			return id, n
		}
		return nil, n
	}
	commit := r.FormValue("commit") == "1"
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
	for _, t := range students {
		for _, row := range t.rows {
			ext := t.get(row, "id")
			name := trunc(t.get(row, "full_name"), 200)
			if ext == "" || name == "" {
				continue
			}
			out.Students++
			tid, tname := teacherOf(t.get(row, "teacher_user_id"))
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
					tx.Exec(`UPDATE lang_students SET teacher_id=?, ext_teacher='' WHERE id=?`, tid, have)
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
	for _, t := range marks {
		for _, row := range t.rows {
			ext := t.get(row, "id")
			day := bmDay(t.get(row, "lesson_date"))
			if ext == "" || day == "" {
				continue
			}
			out.Marks++
			sid := localOf(t.get(row, "student_id"))
			if sid == 0 {
				out.Orphans++
				continue
			}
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
			// учителя урока Бугмашина не хранила: урок засчитывается учителю, который ведёт ученика
			res, err := tx.Exec(`INSERT INTO lang_marks(ext_id,student_id,day,status,score,homework,topic,note,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT DO NOTHING`, ext, sid, day, status, score, hw, trunc(t.get(row, "topic"), 300), trunc(t.get(row, "notes"), 1000), teachBmTS(t.get(row, "created_at")), ts)
			if err != nil {
				bad(err)
				return
			}
			if n, _ := res.RowsAffected(); n > 0 {
				out.MarksNew++
			}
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
			aid, aname := teacherOfQuiet(names, userByName, t.get(row, "created_by"))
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
				return names[t.get(row, idCol)]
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
	if commit {
		if err := tx.Commit(); err != nil {
			bad(err)
			return
		}
		out.Done = true
	}
	sort.Strings(out.Matched)
	sort.Strings(out.Unmatched)
	auditDetail(r, "учеников "+strconv.Itoa(out.Students)+", отметок "+strconv.Itoa(out.Marks)+map[bool]string{true: " · записано", false: " · предпросмотр"}[commit])
	writeJSON(w, out)
}

// teacherOfQuiet: автор отчёта по id Бугмашины (без попадания в список «учителя не найдены»).
func teacherOfQuiet(names map[string]string, byName func(string) (int64, bool), bmID string) (any, string) {
	n := names[bmID]
	if n == "" {
		return nil, ""
	}
	if id, ok := byName(n); ok {
		return id, n
	}
	return nil, n
}

// ---------- журнал учителя ----------

// GET /api/teaching/journal?teacher=ID&month=YYYY-MM: журнал одного учителя за месяц — его ученики
// по группам, расписание групп, отметки каждого дня и посещаемость. Учитель видит только свой журнал,
// директор и администратор выбирают любого учителя.
func hTeachJournal(w http.ResponseWriter, r *http.Request, u *User) {
	if !teachView(w, u) {
		return
	}
	tid := u.ID
	if teachAll(u) {
		tid, _ = strconv.ParseInt(r.URL.Query().Get("teacher"), 10, 64)
	}
	month := r.URL.Query().Get("month")
	if !validDay(month + "-01") {
		month = now().Format("2006-01")
	}
	from, to, _ := monthRange(month)
	type jStudent struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Level   string `json:"level"`
		GroupID int64  `json:"group_id"`
		Group   string `json:"group"`
		Moved   bool   `json:"moved"` // уже у другого учителя, но в этом месяце занимался у этого
		LangStats
	}
	type jMark struct {
		Status string `json:"status"`
		Score  *int   `json:"score,omitempty"`
		Topic  string `json:"topic,omitempty"`
		Other  bool   `json:"other,omitempty"` // урок провёл другой учитель
	}
	out := map[string]any{"teacher": tid, "month": month, "teachers": []teachPerson{}, "students": []*jStudent{}, "groups": []*LangGroup{},
		"days": []string{}, "marks": map[int64]map[string]jMark{}, "credits": 0, "mark_names": MarkNames}
	if teachAll(u) {
		out["teachers"] = teachersList()
	}
	if tid == 0 {
		writeJSON(w, out)
		return
	}
	// ученики: сейчас у этого учителя (не в архиве) и те, у кого он вёл уроки в этом месяце
	l, err := loadLang(`WHERE s.deleted=0 AND ((s.teacher_id=? AND s.archived=0) OR s.id IN (SELECT student_id FROM lang_marks WHERE teacher_id=? AND day BETWEEN ? AND ?)) ORDER BY COALESCE(g.name,'~'), s.name`,
		tid, tid, from, to)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	students, byID := []*jStudent{}, map[int64]*jStudent{}
	for _, s := range l {
		js := &jStudent{ID: s.ID, Name: s.Name, Level: s.Level, Group: s.Group, Moved: s.TeacherID == nil || *s.TeacherID != tid}
		if s.GroupID != nil {
			js.GroupID = *s.GroupID
		}
		students, byID[s.ID] = append(students, js), js
	}
	marks, days := map[int64]map[string]jMark{}, map[string]bool{}
	perStudent := map[int64][]*LangMark{}
	rows, err := db.Query(`SELECT student_id,day,status,score,topic,COALESCE(teacher_id,0) FROM lang_marks WHERE day BETWEEN ? AND ? AND student_id IN (SELECT value FROM json_each(?)) ORDER BY day`,
		from, to, jsonIDs(students, func(s *jStudent) int64 { return s.ID }))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var sid, by int64
		var day string
		var m jMark
		var sc sql.NullInt64
		if rows.Scan(&sid, &day, &m.Status, &sc, &m.Topic, &by) != nil || byID[sid] == nil {
			continue
		}
		if sc.Valid {
			v := int(sc.Int64)
			m.Score = &v
		}
		m.Other = by != 0 && by != tid
		if marks[sid] == nil {
			marks[sid] = map[string]jMark{}
		}
		marks[sid][day] = m
		days[day] = true
		perStudent[sid] = append(perStudent[sid], &LangMark{Day: day, Status: m.Status, Score: m.Score})
	}
	rows.Close()
	for _, s := range students {
		s.LangStats = langStats(perStudent[s.ID])
	}
	dl := make([]string, 0, len(days))
	for d := range days {
		dl = append(dl, d)
	}
	sort.Strings(dl)
	groups, _ := loadGroups(`WHERE g.teacher_id=? AND g.archived=0`, tid)
	name, _ := teacherUser(tid)
	auditDetail(r, name)
	out["students"], out["marks"], out["days"], out["groups"] = students, marks, dl, groups
	out["credits"] = teacherLessonCredits(tid, month)
	out["name"] = name
	writeJSON(w, out)
}

// jsonIDs: список id в JSON для «IN (SELECT value FROM json_each(?))».
func jsonIDs[T any](l []T, id func(T) int64) string {
	ids := make([]int64, 0, len(l))
	for _, x := range l {
		ids = append(ids, id(x))
	}
	b, _ := json.Marshal(ids)
	return string(b)
}
