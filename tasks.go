package main

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Раздел «Задачи» (перенос из Бугмашины). Поручение: что сделать, кому, к какому сроку, насколько срочно
// и, если нужно, по какому студенту. Ставят директор, администратор и сотрудники (коллеге или себе).
// Сотрудник видит только задачи, которые поставил или получил; директор и администратор видят все.
// Статус меняет исполнитель (Принята → В работе → Выполнена), отменить, изменить и вернуть в работу
// может постановщик и директор. Задачи по студенту пишутся в его историю. Просроченные задачи директор
// видит в «Сводке» и в «Задачах».
//
// Что исправлено по сравнению с Бугмашиной: там исполнитель мог напрямую поменять в базе любое поле
// задачи (срок, текст, статус «Выполнена» без проверки), а директор не видел чужие задачи. Здесь все
// изменения проходят через сервер с проверкой прав и записью в журнал задачи.

var TaskStatusNames = map[string]string{"todo": "Новая", "accepted": "Принята", "in_progress": "В работе", "done": "Выполнена", "cancelled": "Отменена"}
var TaskImportanceNames = map[string]string{"low": "Низкая", "normal": "Обычная", "high": "Высокая", "critical": "Критическая"}

const dueLayout = "2006-01-02 15:04"

type Task struct {
	ID           int64     `json:"id"`
	Title        string    `json:"title"`
	Body         string    `json:"body"`
	Importance   string    `json:"importance"`
	Status       string    `json:"status"`
	AuthorID     *int64    `json:"author_id"`
	Author       string    `json:"author"`
	AssigneeID   *int64    `json:"assignee_id"`
	Assignee     string    `json:"assignee"`
	StudentID    *int64    `json:"student_id"`
	Student      string    `json:"student"`
	StudentStage string    `json:"student_stage"` // где сейчас студент (только если пользователь его видит)
	CanOpen      bool      `json:"can_open"`      // можно открыть карточку студента
	Client       string    `json:"client"`        // клиент или документ текстом (из Бугмашины)
	Due          string    `json:"due"`
	SeenAt       string    `json:"seen_at"`
	StartedAt    string    `json:"started_at"`
	DoneAt       string    `json:"done_at"`
	Result       string    `json:"result"`
	CancelledAt  string    `json:"cancelled_at"`
	CreatedAt    string    `json:"created_at"`
	UpdatedAt    string    `json:"updated_at"`
	Imported     bool      `json:"imported"`
	Open         bool      `json:"open"`
	Overdue      bool      `json:"overdue"`
	Mine         bool      `json:"mine"`   // я исполнитель: могу менять статус
	Manage       bool      `json:"manage"` // я постановщик или директор: могу изменить, отменить, вернуть
	Log          []taskLog `json:"log,omitempty"`
}

type taskLog struct {
	At   string `json:"at"`
	Who  string `json:"who"`
	Text string `json:"text"`
}

const taskCols = `t.id,t.title,t.body,t.importance,t.status,t.author_id,t.author_name,t.assignee_id,t.assignee_name,t.student_id,COALESCE(s.name,''),COALESCE(s.stage,-1),COALESCE(s.archived,0),
	t.client,t.due,t.seen_at,t.started_at,t.done_at,t.result,t.cancelled_at,t.created_at,t.updated_at,t.ext_id<>''`

func taskOpen(st string) bool { return st == "todo" || st == "accepted" || st == "in_progress" }

func nowDue() string { return now().Format(dueLayout) }

// loadTasks читает задачи и заполняет подписи с учётом того, кто смотрит.
func loadTasks(u *User, where string, args ...any) ([]*Task, error) {
	rows, err := db.Query(`SELECT `+taskCols+` FROM tasks t LEFT JOIN students s ON s.id=t.student_id `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lb := labels()
	out := []*Task{}
	type stu struct {
		id    int64
		stage int
	}
	var stus []stu
	for rows.Next() {
		t := &Task{}
		var author, assignee, sid sql.NullInt64
		var authorName, assigneeName string
		var stage, archived int
		if err := rows.Scan(&t.ID, &t.Title, &t.Body, &t.Importance, &t.Status, &author, &authorName, &assignee, &assigneeName, &sid, &t.Student, &stage, &archived,
			&t.Client, &t.Due, &t.SeenAt, &t.StartedAt, &t.DoneAt, &t.Result, &t.CancelledAt, &t.CreatedAt, &t.UpdatedAt, &t.Imported); err != nil {
			return nil, err
		}
		t.Author, t.Assignee = authorName, assigneeName
		if author.Valid {
			t.AuthorID = &author.Int64
			if l := lb[author.Int64]; l != "" {
				t.Author = l
			}
		}
		if assignee.Valid {
			t.AssigneeID = &assignee.Int64
			if l := lb[assignee.Int64]; l != "" {
				t.Assignee = l
			}
		}
		if t.Author == "" {
			t.Author = "неизвестно"
		}
		if t.Assignee == "" {
			t.Assignee = "не назначен"
		}
		if sid.Valid {
			t.StudentID = &sid.Int64
			if archived == 1 {
				stage = -2
			}
			stus = append(stus, stu{sid.Int64, stage})
		} else {
			stus = append(stus, stu{0, -1})
		}
		t.Open = taskOpen(t.Status)
		t.Overdue = t.Open && t.Due != "" && t.Due < nowDue()
		t.Mine = eqID(t.AssigneeID, u.ID)
		t.Manage = u.IsDirector() || eqID(t.AuthorID, u.ID)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// этап студента и кнопку «Открыть карточку» показываем, только если пользователь видит этого студента
	seen := map[int64]bool{}
	for i, t := range out {
		x := stus[i]
		if x.id == 0 {
			continue
		}
		ok, done := seen[x.id]
		if !done {
			if u.IsDirector() {
				ok = true
			} else if s, err := loadStudent(x.id); err == nil {
				ok = canView(u, s)
			}
			seen[x.id] = ok
		}
		if ok {
			t.CanOpen = true
			switch {
			case x.stage == -2:
				t.StudentStage = "в архиве"
			case x.stage >= 0 && x.stage < len(StageNames):
				t.StudentStage = StageNames[x.stage]
			}
		}
	}
	return out, nil
}

// taskFor загружает задачу, которую пользователь вправе видеть.
func taskFor(w http.ResponseWriter, r *http.Request, u *User) *Task {
	l, err := loadTasks(u, `WHERE t.id=?`, pathID(r))
	if err != nil || len(l) == 0 {
		fail(w, 404, "Задача не найдена")
		return nil
	}
	t := l[0]
	if !u.IsDirector() && !eqID(t.AuthorID, u.ID) && !eqID(t.AssigneeID, u.ID) {
		fail(w, 404, "Задача не найдена")
		return nil
	}
	return t
}

func taskLogAdd(tid, uid int64, text string) {
	db.Exec(`INSERT INTO task_log(task_id,user_id,text,at) VALUES(?,?,?,?)`, tid, uid, text, nowS())
}

// taskHistory пишет событие задачи в историю студента (если задача по студенту).
func taskHistory(t *Task, uid int64, text string) {
	if t.StudentID != nil {
		addHistory(*t.StudentID, uid, text)
	}
}

// parseDue понимает «2026-12-11 18:00», «2026-12-11T18:00» и просто дату (тогда срок — конец рабочего дня).
func parseDue(s string) (string, bool) {
	s = strings.TrimSpace(strings.Replace(s, "T", " ", 1))
	if s == "" {
		return "", true
	}
	if len(s) > 16 {
		s = s[:16]
	}
	if t, err := time.ParseInLocation(dueLayout, s, time.Local); err == nil {
		return t.Format(dueLayout), true
	}
	if t, ok := parseDay(s); ok {
		end := setting("work_end")
		if _, err := time.Parse("15:04", end); err != nil {
			end = "19:00"
		}
		return t.Format(dayLayout) + " " + end, true
	}
	return "", false
}

// activeUser: учётка, которой можно поставить задачу или написать.
func activeUser(id int64) bool {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE id=? AND active=1 AND deleted=0 AND role<>'pending' AND pass<>''`, id).Scan(&n)
	return n > 0
}

func dueText(due string) string {
	if due == "" {
		return "без срока"
	}
	t, err := time.ParseInLocation(dueLayout, due, time.Local)
	if err != nil {
		return due
	}
	return "срок " + t.Format("02.01.2006 15:04")
}

// GET /api/tasks?box=mine|given|all|overdue&student=ID
func hTasks(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	box := q.Get("box")
	var where string
	var args []any
	const order = ` ORDER BY CASE WHEN t.status IN ('todo','accepted','in_progress') THEN 0 ELSE 1 END, CASE WHEN t.due='' THEN 1 ELSE 0 END, t.due, t.id DESC`
	if sid, err := strconv.ParseInt(q.Get("student"), 10, 64); err == nil && sid > 0 {
		// задачи по студенту (вкладка в карточке): директору все, сотруднику — свои по этому студенту
		s, err := loadStudent(sid)
		if err != nil || !canSee(u, s) {
			fail(w, 404, "Студент не найден")
			return
		}
		where, args = `WHERE t.student_id=?`, []any{sid}
		if !u.IsDirector() {
			where += ` AND (t.author_id=? OR t.assignee_id=?)`
			args = append(args, u.ID, u.ID)
		}
		l, err := loadTasks(u, where+order+` LIMIT 300`, args...)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		writeJSON(w, map[string]any{"rows": l})
		return
	}
	switch box {
	case "given":
		where, args = `WHERE t.author_id=?`, []any{u.ID}
	case "all", "overdue":
		if !u.IsDirector() {
			fail(w, 403, "Все задачи видит только директор")
			return
		}
		where = `WHERE 1=1`
		if box == "overdue" {
			where += ` AND t.status IN ('todo','accepted','in_progress') AND t.due<>'' AND t.due<?`
			args = append(args, nowDue())
		}
	default:
		box = "mine"
		where, args = `WHERE t.assignee_id=?`, []any{u.ID}
	}
	// открытые все, закрытые — последние 300
	open, err := loadTasks(u, where+` AND t.status IN ('todo','accepted','in_progress')`+order, args...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	closed := []*Task{}
	if box != "overdue" {
		closed, err = loadTasks(u, where+` AND t.status NOT IN ('todo','accepted','in_progress') ORDER BY t.updated_at DESC, t.id DESC LIMIT 300`, args...)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, map[string]any{"box": box, "rows": append(open, closed...), "counts": taskCounts(u),
		"statuses": TaskStatusNames, "importances": TaskImportanceNames, "users": taskUsers(u)})
}

// taskUsers: кому можно поставить задачу (все активные учётки, подпись — как везде в программе).
func taskUsers(u *User) []map[string]any {
	lb := labels()
	out := []map[string]any{}
	rows, err := db.Query(`SELECT id,name,role FROM users WHERE active=1 AND deleted=0 AND role<>'pending' AND pass<>'' ORDER BY CASE role WHEN 'director' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, name`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, role string
		rows.Scan(&id, &name, &role)
		m := map[string]any{"id": id, "label": lb[id], "role": role, "me": id == u.ID}
		if u.IsDirector() {
			m["name"] = name
		}
		out = append(out, m)
	}
	return out
}

type taskCountsT struct {
	MineOpen     int `json:"mine_open"`
	MineNew      int `json:"mine_new"` // новые, которые я ещё не видел
	MineOverdue  int `json:"mine_overdue"`
	GivenOpen    int `json:"given_open"`
	GivenOverdue int `json:"given_overdue"`
	AllOverdue   int `json:"all_overdue"` // только директору
	Badge        int `json:"badge"`       // число на значке в меню
}

func taskCounts(u *User) taskCountsT {
	var c taskCountsT
	n := nowDue()
	db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(seen_at=''),0), COALESCE(SUM(due<>'' AND due<?),0) FROM tasks WHERE assignee_id=? AND status IN ('todo','accepted','in_progress')`, n, u.ID).
		Scan(&c.MineOpen, &c.MineNew, &c.MineOverdue)
	db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(due<>'' AND due<?),0) FROM tasks WHERE author_id=? AND status IN ('todo','accepted','in_progress')`, n, u.ID).
		Scan(&c.GivenOpen, &c.GivenOverdue)
	c.Badge = c.MineNew + c.MineOverdue
	if u.IsDirector() {
		db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE status IN ('todo','accepted','in_progress') AND due<>'' AND due<?`, n).Scan(&c.AllOverdue)
		// директору на значке: его новые задачи и все просроченные (как просрочки студентов)
		var mineNewNotOverdue int
		db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE assignee_id=? AND status IN ('todo','accepted','in_progress') AND seen_at='' AND NOT (due<>'' AND due<?)`, u.ID, n).Scan(&mineNewNotOverdue)
		c.Badge = c.AllOverdue + mineNewNotOverdue
	}
	return c
}

// GET /api/tasks/{id}: задача с журналом.
func hTask(w http.ResponseWriter, r *http.Request, u *User) {
	t := taskFor(w, r, u)
	if t == nil {
		return
	}
	lb := labels()
	t.Log = []taskLog{}
	rows, err := db.Query(`SELECT user_id,text,at FROM task_log WHERE task_id=? ORDER BY id`, t.ID)
	if err == nil {
		for rows.Next() {
			var uid sql.NullInt64
			var x taskLog
			rows.Scan(&uid, &x.Text, &x.At)
			if uid.Valid {
				x.Who = lb[uid.Int64]
			}
			t.Log = append(t.Log, x)
		}
		rows.Close()
	}
	writeJSON(w, t)
}

type taskIn struct {
	Title      *string `json:"title"`
	Body       *string `json:"body"`
	Importance *string `json:"importance"`
	Due        *string `json:"due"`
	AssigneeID *int64  `json:"assignee_id"`
	StudentID  *int64  `json:"student_id"` // 0 — убрать привязку
}

// checkTaskStudent: к студенту можно привязать задачу, только если ты его видишь.
func checkTaskStudent(u *User, sid int64) (string, string) {
	s, err := loadStudent(sid)
	if err != nil || !canSee(u, s) {
		return "", "Студент не найден или он не твой"
	}
	return s.Name, ""
}

func hCreateTask(w http.ResponseWriter, r *http.Request, u *User) {
	var in taskIn
	if readJSON(r, &in) != nil || in.Title == nil {
		fail(w, 400, "Неверные данные")
		return
	}
	title := trunc(strings.TrimSpace(*in.Title), 300)
	if title == "" {
		fail(w, 400, "Напиши, что нужно сделать")
		return
	}
	body := ""
	if in.Body != nil {
		body = trunc(strings.TrimSpace(*in.Body), 5000)
	}
	imp := "normal"
	if in.Importance != nil && TaskImportanceNames[*in.Importance] != "" {
		imp = *in.Importance
	}
	due := ""
	if in.Due != nil {
		d, ok := parseDue(*in.Due)
		if !ok {
			fail(w, 400, "Срок указан неверно")
			return
		}
		due = d
	}
	if in.AssigneeID == nil || !activeUser(*in.AssigneeID) {
		fail(w, 400, "Выбери, кому поручить")
		return
	}
	var sid any
	if in.StudentID != nil && *in.StudentID > 0 {
		if _, e := checkTaskStudent(u, *in.StudentID); e != "" {
			fail(w, 400, e)
			return
		}
		sid = *in.StudentID
	}
	seen := ""
	if *in.AssigneeID == u.ID {
		seen = nowS() // задача себе: напоминание, подтверждать не нужно
	}
	res, err := db.Exec(`INSERT INTO tasks(title,body,importance,status,author_id,assignee_id,student_id,due,seen_at,created_at,updated_at) VALUES(?,?,?,'todo',?,?,?,?,?,?,?)`,
		title, body, imp, u.ID, *in.AssigneeID, sid, due, seen, nowS(), nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	who := labels()[*in.AssigneeID]
	taskLogAdd(id, u.ID, "Поставил задачу: "+who+", "+dueText(due))
	if sid != nil {
		addHistory(sid.(int64), u.ID, "Поставил задачу «"+title+"» для "+who+", "+dueText(due))
	}
	writeJSON(w, map[string]any{"id": id})
}

// PATCH /api/tasks/{id}: изменить текст, срок, важность, исполнителя или студента (постановщик или директор).
func hUpdateTask(w http.ResponseWriter, r *http.Request, u *User) {
	t := taskFor(w, r, u)
	if t == nil {
		return
	}
	if !t.Manage {
		fail(w, 403, "Изменить задачу может тот, кто её поставил, или директор")
		return
	}
	if !t.Open {
		fail(w, 400, "Задача закрыта. Сначала верни её в работу")
		return
	}
	var in taskIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	set, args, notes := []string{}, []any{}, []string{}
	if in.Title != nil {
		v := trunc(strings.TrimSpace(*in.Title), 300)
		if v == "" {
			fail(w, 400, "Напиши, что нужно сделать")
			return
		}
		if v != t.Title {
			set, args, notes = append(set, "title=?"), append(args, v), append(notes, "название")
		}
	}
	if in.Body != nil {
		v := trunc(strings.TrimSpace(*in.Body), 5000)
		if v != t.Body {
			set, args, notes = append(set, "body=?"), append(args, v), append(notes, "описание")
		}
	}
	if in.Importance != nil && TaskImportanceNames[*in.Importance] != "" && *in.Importance != t.Importance {
		set, args = append(set, "importance=?"), append(args, *in.Importance)
		notes = append(notes, "важность: "+strings.ToLower(TaskImportanceNames[*in.Importance]))
	}
	if in.Due != nil {
		d, ok := parseDue(*in.Due)
		if !ok {
			fail(w, 400, "Срок указан неверно")
			return
		}
		if d != t.Due {
			set, args, notes = append(set, "due=?"), append(args, d), append(notes, dueText(d))
		}
	}
	if in.StudentID != nil {
		var cur int64
		if t.StudentID != nil {
			cur = *t.StudentID
		}
		if *in.StudentID != cur {
			if *in.StudentID > 0 {
				n, e := checkTaskStudent(u, *in.StudentID)
				if e != "" {
					fail(w, 400, e)
					return
				}
				set, args, notes = append(set, "student_id=?"), append(args, *in.StudentID), append(notes, "студент: "+n)
			} else {
				set, notes = append(set, "student_id=NULL"), append(notes, "без студента")
			}
		}
	}
	reassigned := ""
	if in.AssigneeID != nil && !eqID(t.AssigneeID, *in.AssigneeID) {
		if !activeUser(*in.AssigneeID) {
			fail(w, 400, "Выбери, кому поручить")
			return
		}
		// новый исполнитель получает задачу как новую
		seen := ""
		if *in.AssigneeID == u.ID {
			seen = nowS()
		}
		set = append(set, "assignee_id=?", "assignee_name=''", "status='todo'", "seen_at=?", "started_at=''")
		args = append(args, *in.AssigneeID, seen)
		reassigned = labels()[*in.AssigneeID]
		notes = append(notes, "передал: "+t.Assignee+" → "+reassigned)
	}
	if len(set) == 0 {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	set = append(set, "updated_at=?")
	args = append(args, nowS(), t.ID)
	if _, err := db.Exec(`UPDATE tasks SET `+strings.Join(set, ",")+` WHERE id=?`, args...); err != nil {
		fail(w, 500, err.Error())
		return
	}
	taskLogAdd(t.ID, u.ID, "Изменил задачу: "+strings.Join(notes, "; "))
	if reassigned != "" {
		taskHistory(t, u.ID, "Задача «"+t.Title+"» передана: "+reassigned)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/tasks/{id}/status {status, result}: исполнитель принимает, начинает, выполняет.
func hTaskStatus(w http.ResponseWriter, r *http.Request, u *User) {
	t := taskFor(w, r, u)
	if t == nil {
		return
	}
	if !t.Mine {
		fail(w, 403, "Статус меняет исполнитель задачи")
		return
	}
	var in struct {
		Status string `json:"status"`
		Result string `json:"result"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	allowed := map[string][]string{"todo": {"accepted", "in_progress", "done"}, "accepted": {"in_progress", "done"}, "in_progress": {"done"}}
	ok := false
	for _, s := range allowed[t.Status] {
		ok = ok || s == in.Status
	}
	if !ok {
		fail(w, 400, "Задача уже «"+TaskStatusNames[t.Status]+"». Обнови страницу")
		return
	}
	n := nowS()
	set := []string{"status=?", "updated_at=?"}
	args := []any{in.Status, n}
	if t.SeenAt == "" {
		set, args = append(set, "seen_at=?"), append(args, n)
	}
	if (in.Status == "in_progress" || in.Status == "done") && t.StartedAt == "" {
		set, args = append(set, "started_at=?"), append(args, n)
	}
	result := trunc(strings.TrimSpace(in.Result), 3000)
	if in.Status == "done" {
		set, args = append(set, "done_at=?", "result=?"), append(args, n, result)
	}
	args = append(args, t.ID, t.Status)
	res, _ := db.Exec(`UPDATE tasks SET `+strings.Join(set, ",")+` WHERE id=? AND status=?`, args...)
	if c, _ := res.RowsAffected(); c == 0 {
		fail(w, 409, "Задачу только что изменили. Обнови страницу")
		return
	}
	text := map[string]string{"accepted": "Принял задачу", "in_progress": "Начал работу", "done": "Выполнил задачу"}[in.Status]
	if in.Status == "done" && result != "" {
		text += ": " + result
	}
	taskLogAdd(t.ID, u.ID, text)
	if in.Status == "done" {
		h := "Выполнена задача «" + t.Title + "»"
		if result != "" {
			h += ": " + trunc(result, 300)
		}
		taskHistory(t, u.ID, h)
	}
	writeJSON(w, map[string]any{"ok": true, "status": in.Status})
}

// POST /api/tasks/{id}/ack: исполнитель подтверждает, что получил срочную задачу.
func hTaskAck(w http.ResponseWriter, r *http.Request, u *User) {
	t := taskFor(w, r, u)
	if t == nil {
		return
	}
	if !t.Mine {
		fail(w, 403, "Подтверждает исполнитель задачи")
		return
	}
	if t.SeenAt == "" {
		db.Exec(`UPDATE tasks SET seen_at=? WHERE id=? AND seen_at=''`, nowS(), t.ID)
		taskLogAdd(t.ID, u.ID, "Подтвердил получение")
	}
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/tasks/seen: исполнитель открыл «Мне поручили» — обычные задачи считаются увиденными.
// Срочные (высокая и критическая важность) нужно подтвердить кнопкой.
func hTasksSeen(w http.ResponseWriter, r *http.Request, u *User) {
	db.Exec(`UPDATE tasks SET seen_at=? WHERE assignee_id=? AND seen_at='' AND importance IN ('low','normal')`, nowS(), u.ID)
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/tasks/{id}/cancel {reason}
func hTaskCancel(w http.ResponseWriter, r *http.Request, u *User) {
	t := taskFor(w, r, u)
	if t == nil {
		return
	}
	if !t.Manage {
		fail(w, 403, "Отменить задачу может тот, кто её поставил, или директор")
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	readJSON(r, &in)
	res, _ := db.Exec(`UPDATE tasks SET status='cancelled', cancelled_at=?, updated_at=? WHERE id=? AND status IN ('todo','accepted','in_progress')`, nowS(), nowS(), t.ID)
	if c, _ := res.RowsAffected(); c == 0 {
		fail(w, 400, "Отменить можно только открытую задачу")
		return
	}
	text := "Отменил задачу"
	if v := trunc(strings.TrimSpace(in.Reason), 500); v != "" {
		text += ": " + v
	}
	taskLogAdd(t.ID, u.ID, text)
	taskHistory(t, u.ID, "Отменена задача «"+t.Title+"»")
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/tasks/{id}/reopen {reason, clear_result}: вернуть выполненную или отменённую задачу в работу.
func hTaskReopen(w http.ResponseWriter, r *http.Request, u *User) {
	t := taskFor(w, r, u)
	if t == nil {
		return
	}
	if !t.Manage {
		fail(w, 403, "Вернуть задачу может тот, кто её поставил, или директор")
		return
	}
	var in struct {
		Reason      string `json:"reason"`
		ClearResult bool   `json:"clear_result"`
	}
	readJSON(r, &in)
	clr := ""
	if in.ClearResult {
		clr = ", result=''"
	}
	seen := ""
	if eqID(t.AssigneeID, u.ID) {
		seen = nowS()
	}
	res, _ := db.Exec(`UPDATE tasks SET status='todo', done_at='', started_at='', cancelled_at='', seen_at=?, updated_at=?`+clr+` WHERE id=? AND status IN ('done','cancelled')`, seen, nowS(), t.ID)
	if c, _ := res.RowsAffected(); c == 0 {
		fail(w, 400, "Вернуть в работу можно выполненную или отменённую задачу")
		return
	}
	text := "Вернул задачу в работу"
	if v := trunc(strings.TrimSpace(in.Reason), 500); v != "" {
		text += ": " + v
	}
	taskLogAdd(t.ID, u.ID, text)
	taskHistory(t, u.ID, "Задача «"+t.Title+"» снова в работе")
	writeJSON(w, map[string]any{"ok": true})
}

// taskEvents: последние события по моим задачам от других людей (для уведомлений).
func taskEvents(u *User, after int64) (int64, []string) {
	var last int64
	db.QueryRow(`SELECT COALESCE(MAX(l.id),0) FROM task_log l JOIN tasks t ON t.id=l.task_id WHERE (t.author_id=? OR t.assignee_id=?) AND IFNULL(l.user_id,0)<>?`, u.ID, u.ID, u.ID).Scan(&last)
	out := []string{}
	if after < 0 || last <= after {
		return last, out
	}
	lb := labels()
	rows, err := db.Query(`SELECT l.user_id,l.text,t.title FROM task_log l JOIN tasks t ON t.id=l.task_id WHERE (t.author_id=? OR t.assignee_id=?) AND IFNULL(l.user_id,0)<>? AND l.id>? ORDER BY l.id LIMIT 5`, u.ID, u.ID, u.ID, after)
	if err != nil {
		return last, out
	}
	defer rows.Close()
	for rows.Next() {
		var uid sql.NullInt64
		var text, title string
		rows.Scan(&uid, &text, &title)
		who := "Кто-то"
		if uid.Valid && lb[uid.Int64] != "" {
			who = lb[uid.Int64]
		}
		out = append(out, who+": «"+trunc(title, 60)+"» — "+trunc(text, 120))
	}
	return last, out
}
