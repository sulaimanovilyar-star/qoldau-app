package main

// Библиотека документов — перенос раздела «Документы» из Бугмашины.
//
// Хранилище одно: таблица docs и папка data\files (файлы зашифрованы, crypt.go).
// Документ студента, загруженный в карточке, и документ в библиотеке — это одна и та же запись.
// Библиотека добавляет к документам:
//   - статус проверки (загружен → на проверке → принят / нужно исправить / отклонён) и кто проверил;
//   - сроки действия (выдан, действует до) с подсветкой «истекает» и «просрочен»;
//   - журнал действий с документом (doc_log) и комментарии к документу;
//   - пакеты документов для поступления (Китай, Турция) по каждому студенту;
//   - поиск и фильтры, в том числе простыми словами («паспорт просрочен»);
//   - документы без студента (перенесены из Бугмашины, а студент не нашёлся) — видит только директор;
//   - перенос записей и файлов из Бугмашины с флешки (doclib_import.go).
//
// Права как у документов студента: сотрудник видит только документы своих студентов (canSee),
// скачать файл нельзя (только просмотр с водяным знаком через /api/docs/{id}), всё видит директор.

import (
	"archive/zip"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// StLib — «этап» типов документов, которые есть только в библиотеке (договор, чек, бланк, прочее).
// Их не загружают в карточке по этапам, раскладывает директор. В карточке студента они видны
// во вкладке «Документы», если такой документ есть.
const StLib = -1

var libSlots = []Slot{
	{"contract", "Договор", "договор с клиентом и приложения", StLib, false, ""},
	{"receipt", "Чек / оплата", "квитанция, чек, перевод", StLib, false, ""},
	{"form", "Бланк / справка", "анкета, заявление, справка", StLib, false, ""},
	{"other", "Прочее", "всё, что не подошло под другие типы", StLib, false, ""},
}

func init() { Slots = append(Slots, libSlots...) }

func slotTitle(k string) string {
	if sl := slotByKey(k); sl != nil {
		return sl.Title
	}
	return k
}

// ---------- статусы ----------

type kv struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// Пустой статус — «Загружен»: так новые и старые документы не нужно отдельно размечать.
var DocStatuses = []kv{{"", "Загружен"}, {"review", "На проверке"}, {"accepted", "Принят"}, {"needs_fix", "Нужно исправить"}, {"rejected", "Отклонён"}}

func statusTitle(s string) string {
	for _, x := range DocStatuses {
		if x.Key == s {
			return x.Title
		}
	}
	return s
}

func validStatus(s string) bool {
	for _, x := range DocStatuses {
		if x.Key == s {
			return true
		}
	}
	return false
}

// для «нужно исправить» и «отклонён» обязательно объяснить почему
func statusNeedsNote(s string) bool { return s == "needs_fix" || s == "rejected" }

// ---------- группы ----------

var DocGroups = []kv{{"adm", "Поступление"}, {"visa", "Приглашение и виза"}, {"travel", "Билеты"}, {"money", "Финансы"}, {"other", "Прочее"}}

func docGroup(slot string) string {
	switch slot {
	case "contract", "receipt":
		return "money"
	}
	sl := slotByKey(slot)
	if sl == nil {
		return "other"
	}
	switch sl.Stage {
	case StDocs:
		return "adm"
	case StApply, StVisa:
		return "visa"
	case StTravel:
		return "travel"
	}
	return "other"
}

// ---------- сроки действия ----------

// Документы «не старше 6 месяцев»: если срок не указан, он считается от даты выдачи.
var validMonths = map[string]int{"b5": 6, "v1": 6}

// За сколько дней предупреждать. Паспорт: для поступления нужен запас 1,5 года (см. описание в meta.go).
func soonDays(slot string) int {
	if slot == "b0" {
		return 548
	}
	return 30
}

// Действует до: указанная дата, а для справок «не старше 6 месяцев» — дата выдачи + 6 месяцев.
func effExpiry(slot, issued, expires string) string {
	if expires != "" {
		return expires
	}
	if m := validMonths[slot]; m > 0 && issued != "" {
		if t, ok := parseDay(issued); ok {
			return t.AddDate(0, m, 0).Format(dayLayout)
		}
	}
	return ""
}

// "" — срока нет, ok — действует, soon — скоро истекает, expired — просрочен.
func expiryState(slot, until string, today time.Time) string {
	t, ok := parseDay(until)
	if !ok {
		return ""
	}
	days := int(t.Sub(today).Hours() / 24)
	switch {
	case days < 0:
		return "expired"
	case days <= soonDays(slot):
		return "soon"
	}
	return "ok"
}

// ---------- пакеты для поступления ----------

var DocPacks = []kv{{"china", "Китай"}, {"turkey", "Турция"}}

// Обязательные документы пакета для студента. Китай — ровно то, что требует этап «Сбор документов»
// (с учётом галочек «кандас» и «нет 18»), плюс приглашение и JW202. Для Турции не нужны
// мед. справка по форме КНР, прописка в Китае и JW202.
func packSlots(s *Student, pack string) []string {
	req := requiredSlots(s, StDocs)
	if pack == "turkey" {
		out := []string{}
		for _, k := range req {
			if k != "b4" && k != "b14" {
				out = append(out, k)
			}
		}
		return append(out, "adm")
	}
	return append(req, "adm", "jw")
}

func studentPack(s *Student) string {
	if admCountry(s.City, s.InvUniv+" "+s.University) == "Турция" {
		return "turkey"
	}
	return "china"
}

// ---------- права ----------

// Студенты, которых сотрудник видит (то же правило, что canSee). nil — директор, видит всё.
func visibleStudents(u *User) map[int64]bool {
	if u.IsDirector() {
		return nil
	}
	out := map[int64]bool{}
	rows, err := db.Query(`SELECT id FROM students WHERE owner_id=? OR (?='docs' AND collector_id=?)
		OR id IN (SELECT student_id FROM returns WHERE to_user=? AND status='pending')`, u.ID, u.Role, u.ID, u.ID)
	if err != nil {
		return out
	}
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		out[id] = true
	}
	rows.Close()
	return out
}

// Статус ставит тот, кто сейчас ведёт студента, или директор.
func canDocStatus(u *User, s *Student) bool { return s != nil && canAct(u, s) }

// Сроки вносит тот, кто ведёт студента или может загрузить этот документ.
func canDocDates(u *User, s *Student, slot string) bool {
	if s == nil {
		return u.IsDirector()
	}
	if canAct(u, s) {
		return true
	}
	sl := slotByKey(slot)
	return sl != nil && canUpload(u, s, sl)
}

// ---------- список ----------

type LibDoc struct {
	ID         int64  `json:"id"`
	StudentID  int64  `json:"student_id"`
	Student    string `json:"student"`
	Archived   bool   `json:"archived"`
	Slot       string `json:"slot"`
	SlotTitle  string `json:"slot_title"`
	Group      string `json:"group"`
	Version    int    `json:"version"`
	Current    bool   `json:"current"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Size       int64  `json:"size"`
	Mime       string `json:"mime"`
	By         string `json:"by"`
	At         string `json:"at"`
	Status     string `json:"status"`
	StatusNote string `json:"status_note"`
	Checked    string `json:"checked"`
	CheckedAt  string `json:"checked_at"`
	Issued     string `json:"issued"`
	Expires    string `json:"expires"`
	Until      string `json:"until"`
	Exp        string `json:"exp"`
	Dup        bool   `json:"dup"`
	AppID      int64  `json:"app_id"` // приглашение и JW202: заявка в вуз (apps.go)
	uploader   int64
	sha        string
}

// Актуальная версия — последняя у этого студента, типа и заявки; приглашение и JW202 студента — только
// выбранной заявки в вуз (docOfStudent), у остальных заявок они видны в карточке студента.
const libCols = `d.id,d.student_id,IFNULL(s.name,''),IFNULL(s.archived,0),d.slot,d.version,d.orig_name,d.title,d.size,d.mime,d.uploaded_by,d.uploaded_at,
	d.status,d.status_note,d.checked_name,d.checked_at,d.issued_at,d.expires_at,d.sha,d.src_by,d.app_id,
	(d.student_id=0 OR (` + docOfStudent + ` AND NOT EXISTS(SELECT 1 FROM docs x WHERE x.student_id=d.student_id AND x.slot=d.slot AND x.app_id=d.app_id AND x.version>d.version)))`

func scanLibDoc(sc interface{ Scan(...any) error }, lb map[int64]string, today time.Time) (*LibDoc, error) {
	d := &LibDoc{}
	var srcBy string
	if err := sc.Scan(&d.ID, &d.StudentID, &d.Student, &d.Archived, &d.Slot, &d.Version, &d.Name, &d.Title, &d.Size, &d.Mime, &d.uploader, &d.At,
		&d.Status, &d.StatusNote, &d.Checked, &d.CheckedAt, &d.Issued, &d.Expires, &d.sha, &srcBy, &d.AppID, &d.Current); err != nil {
		return nil, err
	}
	d.SlotTitle, d.Group = slotTitle(d.Slot), docGroup(d.Slot)
	d.By = lb[d.uploader]
	if srcBy != "" {
		d.By = srcBy + " (в Бугмашине)"
	}
	d.Until = effExpiry(d.Slot, d.Issued, d.Expires)
	d.Exp = expiryState(d.Slot, d.Until, today)
	return d, nil
}

// Все документы, которые пользователь вправе видеть.
func loadLibDocs(u *User) ([]*LibDoc, error) {
	rows, err := db.Query(`SELECT ` + libCols + ` FROM docs d LEFT JOIN students s ON s.id=d.student_id ORDER BY d.uploaded_at DESC, d.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	vis := visibleStudents(u)
	lb := labels()
	today, _ := parseDay(todayS())
	out := []*LibDoc{}
	for rows.Next() {
		d, err := scanLibDoc(rows, lb, today)
		if err != nil {
			return nil, err
		}
		if vis != nil && !vis[d.StudentID] { // документы без студента (0) сотрудникам не видны
			continue
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type libFilter struct {
	Q, Slot, Group, Status, Exp string
	Owner                       string // "none" — без студента, число — один студент
	All, Dup                    bool
	By                          int64
}

// Понятные слова в строке поиска превращаются в фильтры (как «умный поиск» в Бугмашине),
// остальное ищется по ФИО, имени файла и названию.
var (
	qNoOwner  = regexp.MustCompile(`\s(?:без\s+студент\p{L}*|без\s+владельц\p{L}*|не\s+привязан\p{L}*)\s`)
	qCheck    = regexp.MustCompile(`\s(?:нужна\s+проверка|не\s+проверен\p{L}*|непроверен\p{L}*)\s`)
	qReview   = regexp.MustCompile(`\sна\s+проверк\p{L}*\s`)
	qFix      = regexp.MustCompile(`\s(?:нужно\s+)?исправ\p{L}*\s`)
	qRejected = regexp.MustCompile(`\sотклон\p{L}*\s`)
	qAccepted = regexp.MustCompile(`\sприня\p{L}*\s`)
	qExpired  = regexp.MustCompile(`\sпросроч\p{L}*\s`)
	qSoon     = regexp.MustCompile(`\s(?:скоро\s+)?истека\p{L}*\s|\sистеч\p{L}*\s`)
	qDup      = regexp.MustCompile(`\s(?:дубл\p{L}*|повтор\p{L}*)\s`)
)

type slotAlias struct {
	re   *regexp.Regexp
	slot string
}

var slotAliases = []slotAlias{
	{regexp.MustCompile(`^(?:jw\s*-?\s*20[12]|jw|джв)$`), "jw"},
	{regexp.MustCompile(`загран|паспорт|passport|pasport`), "b0"},
	{regexp.MustCompile(`удостоверен|^уд$|иин`), "b1"},
	{regexp.MustCompile(`несудим|police`), "b5"},
	{regexp.MustCompile(`^мед|medical|086`), "b4"},
	{regexp.MustCompile(`приглашен|invitation|admission`), "adm"},
	{regexp.MustCompile(`аттестат|диплом|diploma|транскрипт|transcript`), "b2"},
	{regexp.MustCompile(`^фото|photo`), "b6"},
	{regexp.MustCompile(`мотивац|motivation`), "b7"},
	{regexp.MustCompile(`договор|contract`), "contract"},
	{regexp.MustCompile(`^чек|квитанц|receipt`), "receipt"},
	{regexp.MustCompile(`апостил|нотариал|перевод`), "b3"},
	{regexp.MustCompile(`^виз[аеуы]?$|^visa$`), "v4"},
	{regexp.MustCompile(`билет|ticket`), "tk"},
}

func parseDocQuery(f *libFilter) {
	s := " " + strings.ReplaceAll(strings.ToLower(f.Q), "ё", "е") + " "
	take := func(re *regexp.Regexp, fn func()) {
		if loc := re.FindStringIndex(s); loc != nil {
			fn()
			s = s[:loc[0]] + " " + s[loc[1]:]
		}
	}
	take(qNoOwner, func() { f.Owner = "none" })
	take(qCheck, func() { f.Status = "check" })
	take(qReview, func() { f.Status = "review" })
	take(qFix, func() { f.Status = "needs_fix" })
	take(qRejected, func() { f.Status = "rejected" })
	take(qAccepted, func() { f.Status = "accepted" })
	take(qExpired, func() { f.Exp = "expired" })
	take(qSoon, func() { f.Exp = "soon" })
	take(qDup, func() { f.Dup = true })
	if f.Slot == "" {
		words := strings.Fields(s)
		for i, w := range words {
			hit := ""
			for _, a := range slotAliases {
				if a.re.MatchString(w) {
					hit = a.slot
					break
				}
			}
			if hit != "" {
				f.Slot = hit
				words = append(words[:i], words[i+1:]...)
				break
			}
		}
		s = strings.Join(words, " ")
	}
	f.Q = strings.Join(strings.Fields(s), " ")
}

func (f *libFilter) match(d *LibDoc) bool {
	if !f.All && !d.Current {
		return false
	}
	if f.Slot != "" && d.Slot != f.Slot || f.Group != "" && d.Group != f.Group {
		return false
	}
	switch f.Status {
	case "":
	case "check":
		if d.Status != "" && d.Status != "review" {
			return false
		}
	case "new":
		if d.Status != "" {
			return false
		}
	default:
		if d.Status != f.Status {
			return false
		}
	}
	switch f.Exp {
	case "soon", "expired":
		if d.Exp != f.Exp {
			return false
		}
	case "any":
		if d.Exp != "soon" && d.Exp != "expired" {
			return false
		}
	}
	if f.Owner == "none" && d.StudentID != 0 {
		return false
	}
	if id, err := strconv.ParseInt(f.Owner, 10, 64); err == nil && d.StudentID != id {
		return false
	}
	if f.Dup && !d.Dup || f.By != 0 && d.uploader != f.By {
		return false
	}
	if f.Q != "" {
		hay := strings.ReplaceAll(strings.ToLower(d.Student+" "+d.Name+" "+d.Title+" "+d.SlotTitle+" "+d.By+" "+d.StatusNote), "ё", "е")
		for _, w := range strings.Fields(f.Q) {
			if !strings.Contains(hay, w) {
				return false
			}
		}
	}
	return true
}

// Одинаковые файлы (по отпечатку содержимого) среди актуальных документов.
func markDups(list []*LibDoc) {
	n := map[string]int{}
	for _, d := range list {
		if d.sha != "" && d.Current {
			n[d.sha]++
		}
	}
	for _, d := range list {
		d.Dup = d.sha != "" && d.Current && n[d.sha] > 1
	}
}

func libMeta() map[string]any {
	slots := []kv{}
	for _, s := range Slots {
		slots = append(slots, kv{s.Key, s.Title})
	}
	return map[string]any{"statuses": DocStatuses, "groups": DocGroups, "slots": slots, "packs": DocPacks}
}

// GET /api/doclib?q=&slot=&group=&status=&exp=&owner=&all=1&dup=1&by=&offset=
func hDocLib(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	f := &libFilter{Q: strings.TrimSpace(q.Get("q")), Slot: q.Get("slot"), Group: q.Get("group"), Status: q.Get("status"), Exp: q.Get("exp"),
		Owner: q.Get("owner"), All: q.Get("all") == "1", Dup: q.Get("dup") == "1"}
	f.By, _ = strconv.ParseInt(q.Get("by"), 10, 64)
	parseDocQuery(f)
	list, err := loadLibDocs(u)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	markDups(list)
	// «Требует внимания»: по актуальным версиям, без учёта фильтров
	counts := map[string]int{"total": 0, "check": 0, "needs_fix": 0, "rejected": 0, "expired": 0, "soon": 0, "none": 0, "dup": 0}
	for _, d := range list {
		if !d.Current {
			continue
		}
		counts["total"]++
		switch d.Status {
		case "", "review":
			counts["check"]++
		case "needs_fix", "rejected":
			counts[d.Status]++
		}
		if d.Exp == "soon" || d.Exp == "expired" {
			counts[d.Exp]++
		}
		if d.StudentID == 0 {
			counts["none"]++
		}
		if d.Dup {
			counts["dup"]++
		}
	}
	rows := []*LibDoc{}
	for _, d := range list {
		if f.match(d) {
			rows = append(rows, d)
		}
	}
	total := len(rows)
	off, _ := strconv.Atoi(q.Get("offset"))
	if off < 0 || off > total {
		off = 0
	}
	end := off + 100
	if end > total {
		end = total
	}
	writeJSON(w, map[string]any{"rows": rows[off:end], "total": total, "offset": off, "counts": counts, "meta": libMeta(),
		"understood": map[string]any{"q": f.Q, "slot": f.Slot, "status": f.Status, "exp": f.Exp, "owner": f.Owner, "dup": f.Dup}})
}

// ---------- пакеты по студентам ----------

type packRow struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Stage    string   `json:"stage"`
	Owner    string   `json:"owner"`
	Archived bool     `json:"archived"`
	Pack     string   `json:"pack"`
	Need     int      `json:"need"`
	Have     int      `json:"have"`
	Accepted int      `json:"accepted"`
	Fix      int      `json:"fix"`
	Expired  int      `json:"expired"`
	Soon     int      `json:"soon"`
	Missing  []string `json:"missing"`
	Ready    bool     `json:"ready"`
}

// GET /api/doclib/packs?pack=auto|china|turkey&flag=incomplete|fix|expired|soon|ready&q=&archive=1
func hDocLibPacks(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	list, err := loadLibDocs(u)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	cur := map[int64]map[string]*LibDoc{} // студент → тип → актуальная версия
	for _, d := range list {
		if d.Current && d.StudentID != 0 {
			if cur[d.StudentID] == nil {
				cur[d.StudentID] = map[string]*LibDoc{}
			}
			cur[d.StudentID][d.Slot] = d
		}
	}
	vis := visibleStudents(u)
	where := `archived=0`
	if q.Get("archive") == "1" {
		where = `archived=1`
	}
	srows, err := db.Query(`SELECT ` + studentCols + ` FROM students WHERE ` + where + ` ORDER BY name`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	var studs []*Student
	for srows.Next() {
		s, err := scanStudent(srows)
		if err == nil && (vis == nil || vis[s.ID]) {
			studs = append(studs, s)
		}
	}
	srows.Close()
	needle := strings.ToLower(strings.TrimSpace(q.Get("q")))
	flag := q.Get("flag")
	counts := map[string]int{"all": 0, "incomplete": 0, "fix": 0, "expired": 0, "soon": 0, "ready": 0}
	out := []packRow{}
	for _, s := range studs {
		if needle != "" && !strings.Contains(strings.ToLower(s.Name), needle) {
			continue
		}
		p := q.Get("pack")
		if p != "china" && p != "turkey" {
			p = studentPack(s)
		}
		row := packRow{ID: s.ID, Name: s.Name, Stage: StageNames[s.Stage], Owner: userLabel(s.OwnerID), Archived: s.Archived, Pack: p, Missing: []string{}}
		docs := cur[s.ID]
		for _, k := range packSlots(s, p) {
			row.Need++
			d := docs[k]
			if d == nil {
				row.Missing = append(row.Missing, slotTitle(k))
				continue
			}
			row.Have++
			if d.Status == "accepted" && d.Exp != "expired" {
				row.Accepted++
			}
		}
		for _, d := range docs {
			if d.Status == "needs_fix" || d.Status == "rejected" {
				row.Fix++
			}
			switch d.Exp {
			case "expired":
				row.Expired++
			case "soon":
				row.Soon++
			}
		}
		row.Ready = row.Need > 0 && row.Accepted == row.Need
		counts["all"]++
		f := map[string]bool{"incomplete": row.Have < row.Need, "fix": row.Fix > 0, "expired": row.Expired > 0, "soon": row.Soon > 0, "ready": row.Ready}
		for k, v := range f {
			if v {
				counts[k]++
			}
		}
		if flag != "" && !f[flag] {
			continue
		}
		out = append(out, row)
	}
	writeJSON(w, map[string]any{"rows": out, "counts": counts, "meta": libMeta()})
}

// ---------- журнал действий с документами ----------

type docLogRow struct {
	At        string `json:"at"`
	Who       string `json:"who"`
	Action    string `json:"action"`
	Detail    string `json:"detail"`
	DocID     int64  `json:"doc_id"`
	Doc       string `json:"doc"`
	StudentID int64  `json:"student_id"`
	Student   string `json:"student"`
}

var docLogNames = map[string]string{
	"status": "изменил статус",
	"dates":  "изменил сроки действия",
	"note":   "оставил комментарий",
	"move":   "переложил документ",
	"delete": "удалил документ",
	"bm":     "в Бугмашине",
	"upload": "загрузил",
}

// Запись в журнал документа. Пишется в той же транзакции, что и само изменение:
// изменение без записи в журнале невозможно (в Бугмашине запись могла молча потеряться).
func logDoc(tx *sql.Tx, docID, studentID int64, u *User, action, detail string) error {
	_, err := tx.Exec(`INSERT INTO doc_log(doc_id,student_id,user_id,who,action,detail,at) VALUES(?,?,?,?,?,?,?)`,
		docID, studentID, u.ID, u.Name, action, trunc(detail, 2000), nowS())
	return err
}

func historyTx(tx *sql.Tx, sid, uid int64, text string) error {
	if sid == 0 {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO history(student_id,user_id,action,created_at) VALUES(?,?,?,?)`, sid, uid, text, nowS())
	return err
}

// GET /api/doclib/log?doc=&student=&offset= — журнал по документам, которые пользователь видит.
// Загрузки берутся из самих документов (кто и когда загрузил), остальное — из doc_log.
func hDocLibLog(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	docF, _ := strconv.ParseInt(q.Get("doc"), 10, 64)
	stF, _ := strconv.ParseInt(q.Get("student"), 10, 64)
	list, err := loadLibDocs(u)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	byID := map[int64]*LibDoc{}
	for _, d := range list {
		byID[d.ID] = d
	}
	keep := func(docID, sid int64) bool {
		if docF != 0 && docID != docF || stF != 0 && sid != stF {
			return false
		}
		return true
	}
	out := []docLogRow{}
	for _, d := range list {
		if keep(d.ID, d.StudentID) {
			out = append(out, docLogRow{At: d.At, Who: d.By, Action: docLogNames["upload"], Detail: fmt.Sprintf("версия %d", d.Version),
				DocID: d.ID, Doc: d.SlotTitle + " · " + d.Name, StudentID: d.StudentID, Student: d.Student})
		}
	}
	rows, err := db.Query(`SELECT l.doc_id,l.student_id,l.who,l.action,l.detail,l.at,IFNULL(s.name,'') FROM doc_log l LEFT JOIN students s ON s.id=l.student_id ORDER BY l.id DESC`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var x docLogRow
		var act string
		rows.Scan(&x.DocID, &x.StudentID, &x.Who, &act, &x.Detail, &x.At, &x.Student)
		d := byID[x.DocID]
		if d == nil && !u.IsDirector() { // удалённые и чужие документы — только директору
			continue
		}
		if d != nil { // документ мог переехать к другому студенту: показываем, где он сейчас
			x.StudentID, x.Student, x.Doc = d.StudentID, d.Student, d.SlotTitle+" · "+d.Name
		}
		if !keep(x.DocID, x.StudentID) {
			continue
		}
		x.Action = docLogNames[act]
		if x.Action == "" {
			x.Action = act
		}
		out = append(out, x)
	}
	rows.Close()
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	total := len(out)
	off, _ := strconv.Atoi(q.Get("offset"))
	if off < 0 || off > total {
		off = 0
	}
	end := off + 200
	if end > total {
		end = total
	}
	writeJSON(w, map[string]any{"rows": out[off:end], "total": total, "offset": off})
}

// ---------- один документ ----------

// Документ и студент; nil, если не найден или пользователь его не видит (ответ уже отправлен).
func libDocFor(w http.ResponseWriter, r *http.Request, u *User) (*LibDoc, *Student) {
	lb := labels()
	today, _ := parseDay(todayS())
	d, err := scanLibDoc(db.QueryRow(`SELECT `+libCols+` FROM docs d LEFT JOIN students s ON s.id=d.student_id WHERE d.id=?`, pathID(r)), lb, today)
	if err != nil {
		fail(w, 404, "Документ не найден")
		return nil, nil
	}
	if d.StudentID == 0 {
		if !u.IsDirector() {
			fail(w, 404, "Документ не найден")
			return nil, nil
		}
		return d, nil
	}
	s, err := loadStudent(d.StudentID)
	if err != nil || !canSee(u, s) {
		fail(w, 404, "Документ не найден")
		return nil, nil
	}
	return d, s
}

// GET /api/doclib/{id}
func hDocLibOne(w http.ResponseWriter, r *http.Request, u *User) {
	d, s := libDocFor(w, r, u)
	if d == nil {
		return
	}
	versions := []*LibDoc{}
	if d.StudentID != 0 {
		lb := labels()
		today, _ := parseDay(todayS())
		rows, err := db.Query(`SELECT `+libCols+` FROM docs d LEFT JOIN students s ON s.id=d.student_id WHERE d.student_id=? AND d.slot=? AND d.app_id=? ORDER BY d.version DESC`, d.StudentID, d.Slot, d.AppID)
		if err == nil {
			for rows.Next() {
				if v, err := scanLibDoc(rows, lb, today); err == nil {
					versions = append(versions, v)
				}
			}
			rows.Close()
		}
	} else {
		versions = append(versions, d)
	}
	out := map[string]any{"doc": d, "versions": versions, "meta": libMeta(),
		"can_status": u.IsDirector() || canDocStatus(u, s),
		"can_dates":  canDocDates(u, s, d.Slot),
		"can_move":   u.IsDirector(),
		"self":       d.uploader == u.ID,
	}
	if u.IsDirector() {
		out["guess"] = guessSlot(d.Name + " " + d.Title)
	}
	writeJSON(w, out)
}

// POST /api/doclib/{id}/status {status, note}
func hDocLibStatus(w http.ResponseWriter, r *http.Request, u *User) {
	d, s := libDocFor(w, r, u)
	if d == nil {
		return
	}
	var in struct{ Status, Note string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if !validStatus(in.Status) {
		fail(w, 400, "Неизвестный статус")
		return
	}
	if statusNeedsNote(in.Status) && in.Note == "" {
		fail(w, 400, "Напиши, что не так с документом: это увидит тот, кто его загрузил")
		return
	}
	if !u.IsDirector() && !canDocStatus(u, s) {
		fail(w, 403, "Статус ставит сотрудник, который сейчас ведёт студента")
		return
	}
	// проверяет другой человек: свой документ нельзя принять или отклонить самому
	if !u.IsDirector() && d.uploader == u.ID && (in.Status == "accepted" || in.Status == "rejected") {
		fail(w, 403, "Свой документ принимает или отклоняет другой сотрудник")
		return
	}
	checked, checkedAt := "", ""
	if in.Status != "" {
		checked, checkedAt = u.Name, nowS()
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	var uid any = u.ID
	if checked == "" {
		uid = nil
	}
	if _, err := tx.Exec(`UPDATE docs SET status=?,status_note=?,checked_by=?,checked_name=?,checked_at=? WHERE id=?`, in.Status, trunc(in.Note, 1000), uid, checked, checkedAt, d.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	text := fmt.Sprintf("«%s» → «%s»", statusTitle(d.Status), statusTitle(in.Status))
	if in.Note != "" {
		text += ": " + in.Note
	}
	if err := logDoc(tx, d.ID, d.StudentID, u, "status", text); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := historyTx(tx, d.StudentID, u.ID, d.SlotTitle+": статус "+text); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/doclib/{id}/dates {issued, expires}
func hDocLibDates(w http.ResponseWriter, r *http.Request, u *User) {
	d, s := libDocFor(w, r, u)
	if d == nil {
		return
	}
	var in struct{ Issued, Expires string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.Issued, in.Expires = strings.TrimSpace(in.Issued), strings.TrimSpace(in.Expires)
	if in.Issued != "" && !validDay(in.Issued) || in.Expires != "" && !validDay(in.Expires) {
		fail(w, 400, "Дата должна быть в виде ГГГГ-ММ-ДД")
		return
	}
	if in.Issued != "" && in.Expires != "" && in.Expires < in.Issued {
		fail(w, 400, "«Действует до» раньше даты выдачи")
		return
	}
	if !canDocDates(u, s, d.Slot) {
		fail(w, 403, "Сроки вносит сотрудник, который ведёт студента")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	text := "выдан " + orDash(fdRu(in.Issued)) + ", действует до " + orDash(fdRu(in.Expires))
	_, err = tx.Exec(`UPDATE docs SET issued_at=?,expires_at=? WHERE id=?`, in.Issued, in.Expires, d.ID)
	if err == nil {
		err = logDoc(tx, d.ID, d.StudentID, u, "dates", text)
	}
	if err == nil {
		err = historyTx(tx, d.StudentID, u.ID, d.SlotTitle+": сроки — "+text)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func fdRu(s string) string {
	if len(s) < 10 {
		return s
	}
	return s[8:10] + "." + s[5:7] + "." + s[:4]
}

// POST /api/doclib/{id}/note {text} — комментарий к документу (видят все, кто видит документ)
func hDocLibNote(w http.ResponseWriter, r *http.Request, u *User) {
	d, _ := libDocFor(w, r, u)
	if d == nil {
		return
	}
	var in struct{ Text string }
	if readJSON(r, &in) != nil || strings.TrimSpace(in.Text) == "" {
		fail(w, 400, "Пустой комментарий")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	text := strings.TrimSpace(in.Text)
	if err := logDoc(tx, d.ID, d.StudentID, u, "note", text); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := historyTx(tx, d.StudentID, u.ID, d.SlotTitle+": комментарий — "+trunc(text, 300)); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// Папка документа на диске: у студента — его номер, без студента — lib.
func docDir(sid int64) string {
	if sid == 0 {
		return "lib"
	}
	return strconv.FormatInt(sid, 10)
}

// POST /api/doclib/{id}/move {student_id, slot, title} — только директор:
// закрепить документ за студентом, открепить, сменить тип или название.
func hDocLibMove(w http.ResponseWriter, r *http.Request, u *User) {
	d, _ := libDocFor(w, r, u)
	if d == nil {
		return
	}
	var in struct {
		StudentID int64  `json:"student_id"`
		Slot      string `json:"slot"`
		Title     string `json:"title"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if slotByKey(in.Slot) == nil {
		fail(w, 400, "Неизвестный тип документа")
		return
	}
	newName := ""
	if in.StudentID != 0 {
		ns, err := loadStudent(in.StudentID)
		if err != nil {
			fail(w, 400, "Студент не найден")
			return
		}
		newName = ns.Name
	}
	in.Title = trunc(strings.TrimSpace(in.Title), 200)
	var path string
	db.QueryRow(`SELECT path FROM docs WHERE id=?`, d.ID).Scan(&path)
	moved := in.StudentID != d.StudentID || in.Slot != d.Slot
	newPath, ver, appID := path, d.Version, d.AppID
	if moved {
		// приглашение и JW202 студента — к выбранной заявке в вуз (apps.go), остальное — не к заявке
		appID = 0
		if in.StudentID != 0 && appSlot(in.Slot) {
			appID = chosenAppID(in.StudentID)
		}
		if in.StudentID != 0 {
			db.QueryRow(`SELECT COALESCE(MAX(version),0)+1 FROM docs WHERE student_id=? AND slot=? AND app_id=?`, in.StudentID, in.Slot, appID).Scan(&ver)
		} else {
			ver = 1
		}
		// файл переезжает в папку нового студента: при удалении студента удаляется его папка целиком
		if in.StudentID != d.StudentID && path != "" {
			newPath = filepath.ToSlash(filepath.Join(docDir(in.StudentID), filepath.Base(filepath.FromSlash(path))))
			from, to := filepath.Join(filesDir, filepath.FromSlash(path)), filepath.Join(filesDir, filepath.FromSlash(newPath))
			os.MkdirAll(filepath.Dir(to), 0o755)
			if err := os.Rename(from, to); err != nil {
				fail(w, 500, "Не удалось переложить файл: "+err.Error())
				return
			}
		}
	}
	undo := func() {
		if newPath != path {
			os.Rename(filepath.Join(filesDir, filepath.FromSlash(newPath)), filepath.Join(filesDir, filepath.FromSlash(path)))
		}
	}
	tx, err := db.Begin()
	if err != nil {
		undo()
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE docs SET student_id=?,slot=?,version=?,title=?,path=?,app_id=? WHERE id=?`, in.StudentID, in.Slot, ver, in.Title, newPath, appID, d.ID); err != nil {
		undo()
		fail(w, 500, err.Error())
		return
	}
	parts := []string{}
	if in.StudentID != d.StudentID {
		parts = append(parts, "студент: "+orDash(d.Student)+" → "+orDash(newName))
	}
	if in.Slot != d.Slot {
		parts = append(parts, "тип: "+d.SlotTitle+" → "+slotTitle(in.Slot))
	}
	if in.Title != d.Title {
		parts = append(parts, "название: «"+in.Title+"»")
	}
	if len(parts) == 0 {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	text := strings.Join(parts, "; ")
	err = logDoc(tx, d.ID, in.StudentID, u, "move", d.Name+": "+text)
	if err == nil && in.StudentID != d.StudentID {
		err = historyTx(tx, d.StudentID, u.ID, "Документ убран из карточки: "+d.SlotTitle+" ("+d.Name+")")
		if err == nil {
			err = historyTx(tx, in.StudentID, u.ID, "Документ добавлен из библиотеки: "+slotTitle(in.Slot)+" ("+d.Name+")")
		}
	} else if err == nil {
		err = historyTx(tx, d.StudentID, u.ID, d.Name+": "+text)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		undo()
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// DELETE /api/doclib/{id} — только директор. Запись в журнале остаётся.
func hDocLibDelete(w http.ResponseWriter, r *http.Request, u *User) {
	d, _ := libDocFor(w, r, u)
	if d == nil {
		return
	}
	var path string
	db.QueryRow(`SELECT path FROM docs WHERE id=?`, d.ID).Scan(&path)
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM docs WHERE id=?`, d.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	text := fmt.Sprintf("%s, версия %d (%s)", d.SlotTitle, d.Version, d.Name)
	err = logDoc(tx, d.ID, d.StudentID, u, "delete", text)
	if err == nil {
		err = historyTx(tx, d.StudentID, u.ID, "Удалён документ: "+text)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if path != "" {
		os.Remove(filepath.Join(filesDir, filepath.FromSlash(path)))
	}
	writeJSON(w, map[string]any{"ok": true})
}

// GET /api/students/{id}/docs.zip — только директор: последние версии всех документов студента одним архивом
// (например, чтобы отправить пакет в вуз). Сотрудникам скачивание закрыто.
func hDocLibZip(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	type item struct {
		slot, orig, path string
		ver              int
	}
	var items []item
	rows, err := db.Query(`SELECT slot,orig_name,path,version FROM docs d WHERE student_id=? AND path<>'' AND `+docOfStudent+`
		AND NOT EXISTS(SELECT 1 FROM docs x WHERE x.student_id=d.student_id AND x.slot=d.slot AND x.app_id=d.app_id AND x.version>d.version)`, s.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var it item
		rows.Scan(&it.slot, &it.orig, &it.path, &it.ver)
		items = append(items, it)
	}
	rows.Close()
	if len(items) == 0 {
		fail(w, 404, "У студента нет документов")
		return
	}
	order := map[string]int{}
	for i, sl := range Slots {
		order[sl.Key] = i
	}
	sort.Slice(items, func(i, j int) bool { return order[items[i].slot] < order[items[j].slot] })
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(zipName(s.Name)+".zip"))
	zw := zip.NewWriter(w)
	for i, it := range items {
		rs, _, closer, err := openDoc(filepath.Join(filesDir, filepath.FromSlash(it.path)))
		if err != nil {
			continue // файл пропал с диска — остальные всё равно отдаём
		}
		name := fmt.Sprintf("%02d_%s_v%d%s", i+1, zipName(slotTitle(it.slot)), it.ver, safeExt(it.orig))
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: now()})
		if err == nil {
			io.Copy(fw, rs)
		}
		closer.Close()
	}
	zw.Close()
}

var zipBad = regexp.MustCompile(`[\\/:*?"<>|\s]+`)

func zipName(s string) string { return strings.Trim(zipBad.ReplaceAllString(s, "_"), "_") }

// ---------- тип документа по имени файла ----------

// Простое правило без ИИ и без распознавания текста: слова в имени файла и названии.
// Побеждает тип с наибольшим весом; если ничего не подошло — "" (выбрать вручную).
type slotRule struct {
	re   *regexp.Regexp
	slot string
	w    int
}

var slotRules = []slotRule{
	{regexp.MustCompile(`(?i)jw\s*[-_]?\s*20[12]|签证申请表|来华签证`), "jw", 12},
	{regexp.MustCompile(`(?i)приглаш|priglash|invitation|admission|offer\s*letter|acceptance|录取通知书|入学通知书|邀请函|шақыру`), "adm", 10},
	{regexp.MustCompile(`(?i)загран|zagran|passport|pasport|паспорт|护照`), "b0", 11},
	{regexp.MustCompile(`(?i)удостовер|udostover|id[\s_-]*card|жеке\s*куәлік|身份证|(?:^|[^\p{L}])(?:иин|iin)(?:[^\p{L}]|$)`), "b1", 14},
	{regexp.MustCompile(`(?i)нотариал|notar|апостил|apostil|公证`), "b3", 12},
	{regexp.MustCompile(`(?i)перевод|perevod|translation`), "b3", 6},
	{regexp.MustCompile(`(?i)аттестат|attestat|диплом|diplom|транскрипт|transcript|приложени|毕业证|成绩单`), "b2", 11},
	{regexp.MustCompile(`(?i)мед|medical|health|086|体检`), "b4", 10},
	{regexp.MustCompile(`(?i)флюоро|fluoro|групп\p{L}*\s*кров|blood\s*type`), "b4", 11},
	{regexp.MustCompile(`(?i)табел|tabel|справк\p{L}*\s*(?:из|со)\s*школ|school\s*certificate`), "b16", 12},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:cv|сиви|резюме|resume)(?:[^\p{L}]|$)`), "b17", 9},
	{regexp.MustCompile(`(?i)несудим|sudimost|police|criminal|无犯罪`), "b5", 14},
	{regexp.MustCompile(`(?i)мотивац|motivac|motivation|study\s*plan|personal\s*statement|学习计划`), "b7", 13},
	{regexp.MustCompile(`(?i)рекомендац|rekomend|recommendation|推荐信`), "b8", 13},
	{regexp.MustCompile(`(?i)hsk|ielts|toefl|сертификат|sertifikat`), "b9", 9},
	{regexp.MustCompile(`(?i)мам[аы]|mama|mother`), "b10", 8},
	{regexp.MustCompile(`(?i)пап[аы]|papa|father|әке`), "b11", 8},
	{regexp.MustCompile(`(?i)выписк|vypisk|bank\s*statement|банк`), "b12", 10},
	{regexp.MustCompile(`(?i)свидетельств\w*\s*о\s*рождени|svidetel|birth\s*cert|出生证`), "b15", 13},
	{regexp.MustCompile(`(?i)прописк|propisk|户口`), "b14", 12},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:виза|visa)(?:[^\p{L}]|$)`), "v4", 9},
	{regexp.MustCompile(`(?i)анкет|anket|application\s*form|申请表`), "v0", 6},
	{regexp.MustCompile(`(?i)билет|bilet|ticket|маршрут|itinerary`), "tk", 10},
	{regexp.MustCompile(`(?i)договор|dogovor|contract|agreement|келісім|合同`), "contract", 10},
	{regexp.MustCompile(`(?i)квитанц|kvitanc|receipt|invoice|kaspi|каспи|halyk|оплат|(?:^|[^\p{L}])чек(?:[^\p{L}]|$)`), "receipt", 9},
	{regexp.MustCompile(`(?i)бланк|blank|шаблон|template|заявлен|справк|spravka`), "form", 5},
	{regexp.MustCompile(`(?i)фото|photo|foto|3x4|3х4|照片`), "b6", 7},
}

func guessSlot(name string) string {
	name = strings.ReplaceAll(name, "_", " ")
	best, bw := "", 0
	score := map[string]int{}
	for _, r := range slotRules {
		if r.re.MatchString(name) {
			score[r.slot] += r.w
			if score[r.slot] > bw {
				best, bw = r.slot, score[r.slot]
			}
		}
	}
	return best
}
