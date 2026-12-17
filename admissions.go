package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// Раздел «Поступление» (перенос из Бугмашины): воронка от продажи до вылета.
// В Бугмашине этап поступления менеджер ставил руками. В Qoldau этап и так ведут сотрудники,
// поэтому воронка считается сама: по этапу и колонке студента, по сделке и по архиву. Видит директор.

type AdmStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Next  string `json:"next"` // что сделать дальше
}

var AdmSteps = []AdmStep{
	{"prep", "Подготовка", "Продано, но студент ещё не передан в отдел: заведи его на «Сбор документов»"},
	{"docs", "Сбор документов", "Собрать полный пакет документов"},
	{"applied", "Документы поданы", "Ждать ответ вуза"},
	{"invited", "Приглашение", "Получить JW202 и оригиналы"},
	{"jw202", "JW202", "Подать на визу"},
	{"visa", "Виза", "Получить визу"},
	{"tickets", "Билеты и вылет", "Купить билеты и провести брифинг"},
	{"departed", "Вылетел", "Контроль заселения и учёбы"},
	{"refused", "Отказ", "Предложить другой вуз или закрыть"},
}

const admStaleDays = 14 // «застрял»: на одном этапе дольше 14 дней

func admIndex(key string) int {
	for i, s := range AdmSteps {
		if s.Key == key {
			return i
		}
	}
	return -1
}

// admStep — шаг воронки для студента Qoldau. terminated — его договор расторгнут возвратом.
func admStep(s *Student, terminated bool) string {
	switch {
	case s.Archived && s.Graduated != nil:
		return "departed" // учился: окончил или нет — вылет состоялся
	case s.Archived || terminated:
		return "refused"
	case s.Stage == StDocs:
		return "docs"
	case s.Stage == StApply && s.Sub >= 3:
		return "invited"
	case s.Stage == StApply:
		return "applied"
	case s.Stage == StVisa && s.Sub == 0:
		return "jw202"
	case s.Stage == StVisa:
		return "visa"
	case s.Stage == StTravel:
		return "tickets"
	}
	return "departed"
}

var turkeyRe = regexp.MustCompile(`(?i)турц|стамбул|анкар|измир|istanbul|ankara|izmir|turk|türk`)

// admCountry: как в Бугмашине — Турция по городу или вузу, иначе Китай.
func admCountry(city, univ string) string {
	if turkeyRe.MatchString(city + " " + univ) {
		return "Турция"
	}
	return "Китай"
}

type AdmRow struct {
	Kind       string `json:"kind"` // student или deal (продано, студента ещё нет)
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Step       string `json:"step"`
	University string `json:"university"`
	City       string `json:"city"`
	Program    string `json:"program"`
	Intake     string `json:"intake"`
	Country    string `json:"country"`
	Owner      string `json:"owner"`
	Manager    string `json:"manager"`
	Days       int    `json:"days"` // на этом шаге (для сделки — с даты продажи)
	Stale      bool   `json:"stale"`
	Overdue    bool   `json:"overdue"` // срок этапа прошёл
	DocsHave   int    `json:"docs_have"`
	DocsNeed   int    `json:"docs_need"`
	Graduated  *int   `json:"graduated,omitempty"`
}

func (r *AdmRow) active() bool {
	i := admIndex(r.Step)
	return i >= admIndex("docs") && i <= admIndex("tickets")
}

func (r *AdmRow) enrolled() bool {
	return admIndex(r.Step) >= admIndex("invited") && r.Step != "refused"
}

type admKPI struct {
	Total    int `json:"total"`
	Active   int `json:"active"`
	Enrolled int `json:"enrolled"`
	Departed int `json:"departed"`
	Refused  int `json:"refused"`
	Rate     int `json:"rate"` // зачислены среди начавших (всех, кто не в «Подготовке»)
	Stale    int `json:"stale"`
	Overdue  int `json:"overdue"`
	NoUni    int `json:"nouni"`
	NoDocs   int `json:"nodocs"`
}

func admKPIs(rows []*AdmRow) admKPI {
	k := admKPI{Total: len(rows)}
	started := 0
	for _, r := range rows {
		if r.active() {
			k.Active++
		}
		if r.enrolled() {
			k.Enrolled++
		}
		switch r.Step {
		case "departed":
			k.Departed++
		case "refused":
			k.Refused++
		}
		if r.Step != "prep" {
			started++
		}
		if r.Stale {
			k.Stale++
		}
		if r.Overdue {
			k.Overdue++
		}
		if r.Kind == "student" && r.University == "" {
			k.NoUni++
		}
		if r.active() && r.DocsHave < r.DocsNeed {
			k.NoDocs++
		}
	}
	if started > 0 {
		k.Rate = k.Enrolled * 100 / started
	}
	return k
}

func hAdmissions(w http.ResponseWriter, r *http.Request, u *User) {
	rows, err := db.Query(`SELECT ` + studentCols + ` FROM students`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	list := []*Student{}
	for rows.Next() {
		if s, err := scanStudent(rows); err == nil {
			list = append(list, s)
		}
	}
	rows.Close()
	fillSlots(list)
	deals, err := loadDeals(``)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	terminated := map[int64]bool{} // у студента все связанные сделки расторгнуты
	alive := map[int64]bool{}
	out := []*AdmRow{}
	for _, d := range deals {
		if d.StudentID != nil {
			if d.Terminated() {
				terminated[*d.StudentID] = true
			} else {
				alive[*d.StudentID] = true
			}
			continue
		}
		if d.Terminated() {
			// договор расторгнут возвратом, а карточки студента нет: шаг «Отказ» — так его видно в «Поступлении»
			// и находит поиск (раньше такие сюда не попадали вовсе). Дней — с последнего возврата.
			last := d.Date
			for _, rf := range d.Refunds {
				if rf.Date > last {
					last = rf.Date
				}
			}
			out = append(out, &AdmRow{Kind: "deal", ID: d.ID, Name: d.Client, Step: "refused", Program: d.Program, Manager: d.Manager,
				Country: admCountry("", ""), Days: max(0, daysBetween(last, todayS()))})
			continue
		}
		if !d.inMode(ModeMain) {
			continue // 4+6/6+6 в «Подготовку» не идут
		}
		out = append(out, &AdmRow{Kind: "deal", ID: d.ID, Name: d.Client, Step: "prep", Program: d.Program, Manager: d.Manager,
			Country: admCountry("", ""), Days: max(0, daysBetween(d.Date, todayS()))})
	}
	names := map[int64]string{}
	for _, s := range list {
		univ := s.InvUniv
		if univ == "" {
			univ = s.University
		}
		row := &AdmRow{Kind: "student", ID: s.ID, Name: s.Name, Step: admStep(s, terminated[s.ID] && !alive[s.ID]), University: univ, City: s.City,
			Program: s.Program, Intake: s.Intake, Country: admCountry(s.City, univ), Manager: s.Manager, Days: s.Days, Graduated: s.Graduated}
		if s.OwnerID != nil && !s.Archived {
			if names[*s.OwnerID] == "" {
				names[*s.OwnerID] = userLabel(s.OwnerID)
			}
			row.Owner = names[*s.OwnerID]
		}
		req := requiredSlots(s, StDocs)
		row.DocsNeed = len(req)
		for _, k := range req {
			if s.has(k) {
				row.DocsHave++
			}
		}
		row.Stale = row.active() && s.Days > admStaleDays
		row.Overdue = row.active() && s.DaysLeft != nil && *s.DaysLeft < 0
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Step != out[j].Step {
			return admIndex(out[i].Step) < admIndex(out[j].Step)
		}
		return out[i].Days > out[j].Days
	})

	counts := map[string]int{}
	type uni struct {
		Name     string `json:"name"`
		Total    int    `json:"total"`
		Enrolled int    `json:"enrolled"`
	}
	unis := map[string]*uni{}
	intakes := map[string]bool{}
	for _, r := range out {
		counts[r.Step]++
		if r.Intake != "" {
			intakes[r.Intake] = true
		}
		if n := strings.TrimSpace(r.University); n != "" {
			x := unis[n]
			if x == nil {
				x = &uni{Name: n}
				unis[n] = x
			}
			x.Total++
			if r.enrolled() {
				x.Enrolled++
			}
		}
	}
	ul := []*uni{}
	for _, x := range unis {
		ul = append(ul, x)
	}
	sort.Slice(ul, func(i, j int) bool {
		return ul[i].Total > ul[j].Total || ul[i].Total == ul[j].Total && ul[i].Name < ul[j].Name
	})
	writeJSON(w, map[string]any{"steps": AdmSteps, "counts": counts, "rows": out, "kpi": admKPIs(out), "universities": ul, "intakes": keysOf(intakes), "stale_days": admStaleDays})
}

// ---------- перенос из Бугмашины: таблица client_admissions ----------
// Этап в Qoldau не меняется: его ведут сотрудники. Переносятся вуз, город, программа и набор —
// только в пустые поля. Недостающих студентов программа заводит, если директор поставил галочку.

type bmAdmission struct {
	Key        string
	Name       string
	ClientID   string
	University string
	City       string
	Program    string
	Intake     string
	Status     string
	Note       string
}

// bmStageMap: статус Бугмашины → этап и колонка в Qoldau (для заведения недостающих студентов).
var bmStageMap = map[string][2]int{
	"сбор документов":  {StDocs, 0},
	"подали документы": {StApply, 2},
	"приглашение":      {StApply, 3},
	"jw202":            {StVisa, 0},
	"поступил":         {StVisa, 0},
	"виза":             {StTravel, 0},
	"вылетел":          {StStudy, 0},
}

var bmStatusStep = map[string]string{"не подавали": "prep", "сбор документов": "docs", "подали документы": "applied", "приглашение": "invited",
	"jw202": "jw202", "поступил": "jw202", "виза": "tickets", "вылетел": "departed", "отказ": "refused"}

func parseAdmissions(data []byte) ([]bmAdmission, error) {
	data = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(data), []byte{0xEF, 0xBB, 0xBF}))
	var recs []map[string]string
	if len(data) > 0 && (data[0] == '[' || data[0] == '{') {
		var root any
		if err := json.Unmarshal(data, &root); err != nil {
			return nil, errors.New("файл похож на JSON, но прочитать его не получилось: " + err.Error())
		}
		if m, ok := root.(map[string]any); ok { // {"rows":[…]} или {"client_admissions":[…]}
			for _, k := range []string{"client_admissions", "rows", "data"} {
				if v, ok := m[k]; ok {
					root = v
					break
				}
			}
		}
		arr, _ := root.([]any)
		for _, x := range arr {
			o, ok := x.(map[string]any)
			if !ok {
				continue
			}
			r := map[string]string{}
			for k, v := range o {
				if v != nil {
					r[strings.ToLower(k)] = strings.TrimSpace(fmt.Sprint(v))
				}
			}
			recs = append(recs, r)
		}
	} else {
		rd := csv.NewReader(bytes.NewReader(data))
		rd.FieldsPerRecord, rd.LazyQuotes = -1, true
		if first := strings.SplitN(string(data), "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
			rd.Comma = ';'
		}
		rows, err := rd.ReadAll()
		if err != nil || len(rows) < 2 {
			return nil, errNoAdm
		}
		for _, row := range rows[1:] {
			r := map[string]string{}
			for i, h := range rows[0] {
				if i < len(row) {
					r[strings.ToLower(strings.TrimSpace(h))] = strings.TrimSpace(row[i])
				}
			}
			recs = append(recs, r)
		}
	}
	out := []bmAdmission{}
	for _, r := range recs {
		a := bmAdmission{Key: r["client_key"], Name: r["client_name"], ClientID: r["client_id"], University: r["university"], City: r["city"],
			Program: r["program"], Intake: r["intake"], Status: strings.ToLower(r["status"]), Note: r["note"]}
		if a.Name == "" {
			a.Name = a.Key
		}
		if a.Name == "" || a.ClientID == "null" && a.Key == "" {
			continue
		}
		if a.ClientID == "null" {
			a.ClientID = ""
		}
		for _, p := range []*string{&a.University, &a.City, &a.Program, &a.Intake, &a.Note} {
			if *p == "null" {
				*p = ""
			}
			*p = trunc(*p, 200)
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, errNoAdm
	}
	return out, nil
}

var errNoAdm = errors.New("в файле не нашлось записей о поступлении. Нужна выгрузка таблицы client_admissions из Supabase: CSV или JSON")

type admMismatch struct {
	Name   string `json:"name"`
	BM     string `json:"bm"`
	Qoldau string `json:"qoldau"`
}

type admReport struct {
	Total    int           `json:"total"`
	Matched  int           `json:"matched"`
	Fill     int           `json:"fill"`   // студентов, у которых заполнятся пустые поля
	Create   int           `json:"create"` // заведутся, если поставить галочку
	Skipped  []string      `json:"skipped"`
	Mismatch []admMismatch `json:"mismatch"` // этап в Бугмашине и в Qoldau различается — проверить руками
	Created  int           `json:"created"`
	Filled   int           `json:"filled"`
	Done     bool          `json:"done"`
}

func hAdmissionsImport(w http.ResponseWriter, r *http.Request, u *User) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "Файл не получен (не больше 32 МБ)")
		return
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil {
		fail(w, 400, "Файл не прочитался")
		return
	}
	recs, err := parseAdmissions(data)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	commit, create := r.FormValue("commit") == "1", r.FormValue("create") == "1"

	byClient := map[string]int64{}     // client_id → студент (через сделку)
	dealByClient := map[string]int64{} // client_id → сделка без студента
	deals, _ := loadDeals(``)
	for _, d := range deals {
		if d.ClientID == "" {
			continue
		}
		if d.StudentID != nil {
			byClient[d.ClientID] = *d.StudentID
		} else if d.inMode(ModeMain) {
			dealByClient[d.ClientID] = d.ID
		}
	}
	dealByName := map[string]int64{}
	for _, d := range deals {
		if d.StudentID == nil && d.inMode(ModeMain) {
			dealByName[normName(d.Client)] = d.ID
		}
	}
	byName := studentsByName()
	rep := &admReport{Total: len(recs), Skipped: []string{}, Mismatch: []admMismatch{}}
	type todo struct {
		a       bmAdmission
		student int64
		deal    int64
	}
	var plan []todo
	planned := map[string]bool{}
	for _, a := range recs {
		sid := byClient[a.ClientID]
		if sid == 0 && len(byName[normName(a.Name)]) == 1 {
			sid = byName[normName(a.Name)][0]
		}
		if sid != 0 {
			rep.Matched++
			s, err := loadStudent(sid)
			if err != nil {
				continue
			}
			if s.University == "" && a.University != "" || s.City == "" && a.City != "" || s.Program == "" && a.Program != "" || s.Intake == "" && a.Intake != "" {
				rep.Fill++
			}
			if want := bmStatusStep[a.Status]; want != "" && want != admStep(s, false) && len(rep.Mismatch) < 30 {
				rep.Mismatch = append(rep.Mismatch, admMismatch{s.Name, AdmSteps[admIndex(want)].Label, AdmSteps[admIndex(admStep(s, false))].Label})
			}
			plan = append(plan, todo{a: a, student: sid})
			continue
		}
		if _, ok := bmStageMap[a.Status]; !ok {
			if len(rep.Skipped) < 50 {
				why := "не начинал подачу — останется в «Подготовке» по сделке"
				if a.Status == "отказ" {
					why = "отказ"
				}
				rep.Skipped = append(rep.Skipped, a.Name+": "+why)
			}
			continue
		}
		if planned[normName(a.Name)] {
			continue // тот же человек дважды в файле — заводим один раз
		}
		planned[normName(a.Name)] = true
		rep.Create++
		deal := dealByClient[a.ClientID]
		if deal == 0 {
			deal = dealByName[normName(a.Name)]
		}
		plan = append(plan, todo{a: a, deal: deal})
	}
	if !commit {
		writeJSON(w, rep)
		return
	}
	for _, t := range plan {
		a := t.a
		if t.student != 0 {
			res, err := db.Exec(`UPDATE students SET
				university=CASE WHEN university='' THEN ? ELSE university END, city=CASE WHEN city='' THEN ? ELSE city END,
				program=CASE WHEN program='' THEN ? ELSE program END, intake=CASE WHEN intake='' THEN ? ELSE intake END
				WHERE id=? AND (university='' AND ?<>'' OR city='' AND ?<>'' OR program='' AND ?<>'' OR intake='' AND ?<>'')`,
				a.University, a.City, a.Program, a.Intake, t.student, a.University, a.City, a.Program, a.Intake)
			if err == nil {
				if n, _ := res.RowsAffected(); n > 0 {
					rep.Filled++
					addHistory(t.student, u.ID, "Из Бугмашины добавлены данные о поступлении: "+strings.Trim(strings.Join([]string{a.University, a.City, a.Program, a.Intake}, " · "), " ·"))
					ensureLegacyApp(t.student) // вуз из Бугмашины — первая заявка в вуз, если заявок ещё нет (apps.go)
				}
			}
			continue
		}
		if !create {
			continue
		}
		st := bmStageMap[a.Status]
		owner := pickOwner(st[0])
		var collector *int64
		if st[0] == StDocs {
			collector = owner
		}
		res, err := db.Exec(`INSERT INTO students(name,university,city,program,intake,stage_since,created_at,updated_at,collector_id) VALUES(?,?,?,?,?,?,?,?,?)`,
			trunc(a.Name, 200), a.University, a.City, a.Program, a.Intake, nowS(), nowS(), nowS(), collector)
		if err != nil {
			fail(w, 500, "Перенос остановлен: "+err.Error())
			return
		}
		id, _ := res.LastInsertId()
		s, _ := loadStudent(id)
		moveTo(s, st[0], st[1], owner, u.ID, "Перенесён из Бугмашины (поступление: «"+a.Status+"»): этап «"+StageNames[st[0]]+"», ответственный "+userLabel(owner))
		ensureLegacyApp(id) // вуз из Бугмашины — первая заявка в вуз (apps.go)
		if a.Note != "" {
			addHistory(id, u.ID, "Заметка из Бугмашины: "+trunc(a.Note, 500))
		}
		if t.deal != 0 {
			linkDeal(t.deal, id, u.ID)
		}
		rep.Created++
	}
	rep.Done = true
	writeJSON(w, rep)
}
