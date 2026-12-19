package main

// Заявки в вузы. Студента подают сразу в несколько вузов: у каждой заявки свой вуз (из «Вузов-партнёров»
// или вписанный вручную), программа, дата подачи, срок, статус, номер приглашения и даты, а также свои
// приглашение (слот adm) и JW202 (слот jw) — документ привязан к заявке через docs.app_id.
//
// Выбранная заявка — вуз, куда студент едет. Её данные лежат и в полях студента (inv_univ, inv_no,
// inv_reg, inv_pay, inv_arr), поэтому виза, группы вылета, «Поступление» и пакеты документов работают
// как раньше, а «приглашение и JW202 студента» — это документы выбранной заявки (docOfStudent).
//
// Закрытая заметка подачи (логины и пароли порталов вузов, почты) хранится зашифрованной ключом документов
// и привязана к студенту: видят только сотрудник подачи, который ведёт студента, директор и администратор.
// Каждое открытие и изменение пишется в журнал, из дома заметка не открывается.

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Статусы заявки по порядку.
var appStatusOrder = []string{"prep", "sent", "wait", "refused", "invited"}

var appStatusNames = map[string]string{
	"prep":    "Готовим",
	"sent":    "Подано",
	"wait":    "Ждём ответ",
	"refused": "Отказ",
	"invited": "Приглашение пришло",
}

const maxAppsPerStudent = 100
const maxApplyNote = 4000

func init() {
	schema = append(schema,
		`CREATE TABLE IF NOT EXISTS applications(
			id INTEGER PRIMARY KEY,
			student_id INTEGER NOT NULL REFERENCES students(id) ON DELETE CASCADE,
			partner_id INTEGER NOT NULL DEFAULT 0,
			univ TEXT NOT NULL DEFAULT '',
			program TEXT NOT NULL DEFAULT '',
			sent_at TEXT NOT NULL DEFAULT '',
			deadline TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'prep',
			inv_no TEXT NOT NULL DEFAULT '',
			inv_reg TEXT NOT NULL DEFAULT '',
			inv_pay TEXT NOT NULL DEFAULT '',
			inv_arr TEXT NOT NULL DEFAULT '',
			chosen INTEGER NOT NULL DEFAULT 0,
			created_by INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT '',
			updated_by INTEGER NOT NULL DEFAULT 0,
			updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE INDEX IF NOT EXISTS applications_student ON applications(student_id)`)
	addColumns = append(addColumns,
		[3]string{"docs", "app_id", "INTEGER NOT NULL DEFAULT 0"},       // приглашение и JW202 — к какой заявке в вуз (0 — не к заявке)
		[3]string{"students", "apply_note", "TEXT NOT NULL DEFAULT ''"}, // закрытая заметка подачи, зашифрована (noteSeal)
	)
	auditNames["POST /api/students/{id}/apps"] = "Добавил заявку в вуз"
	auditNames["PATCH /api/students/{id}/apps/{app}"] = "Изменил заявку в вуз"
	auditNames["POST /api/students/{id}/apps/{app}/choose"] = "Выбрал вуз студента"
	auditNames["DELETE /api/students/{id}/apps/{app}"] = "Удалил заявку в вуз"
	auditNames["PUT /api/students/{id}/apply-note"] = "Изменил закрытую заметку подачи"
	// открытие заметки пишет сам обработчик (hApplyNote): каждое, без склейки повторов за 2 минуты
}

// docOfStudent: условие SQL для документа d — он «документ студента», а не другой заявки.
// Приглашение и JW202 студента — документы выбранной заявки (если она есть), остальные слоты — с app_id=0.
const docOfStudent = `d.app_id=IFNULL((SELECT a.id FROM applications a WHERE a.student_id=d.student_id AND a.chosen=1 AND d.slot IN ('adm','jw')),0)`

// appSlot: документ, который загружается к заявке.
func appSlot(slot string) bool { return slot == "adm" || slot == "jw" }

type App struct {
	ID        int64  `json:"id"`
	StudentID int64  `json:"-"`
	PartnerID int64  `json:"partner_id"`
	Univ      string `json:"univ"`
	Program   string `json:"program"`
	SentAt    string `json:"sent_at"`
	Deadline  string `json:"deadline"`
	Status    string `json:"status"`
	InvNo     string `json:"inv_no"`
	InvReg    string `json:"inv_reg"`
	InvPay    string `json:"inv_pay"`
	InvArr    string `json:"inv_arr"`
	Chosen    bool   `json:"chosen"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
	UpdatedBy string `json:"updated_by"`
	UpdatedAt string `json:"updated_at"`
	createdBy int64
	updatedBy int64
}

const appCols = `id,student_id,partner_id,univ,program,sent_at,deadline,status,inv_no,inv_reg,inv_pay,inv_arr,chosen,created_by,created_at,updated_by,updated_at`

func scanApp(sc scanner) (*App, error) {
	a := &App{}
	var chosen int
	err := sc.Scan(&a.ID, &a.StudentID, &a.PartnerID, &a.Univ, &a.Program, &a.SentAt, &a.Deadline, &a.Status, &a.InvNo, &a.InvReg, &a.InvPay, &a.InvArr,
		&chosen, &a.createdBy, &a.CreatedAt, &a.updatedBy, &a.UpdatedAt)
	a.Chosen = chosen == 1
	return a, err
}

// loadApps: заявки студента, сначала выбранная, потом по порядку добавления.
func loadApps(sid int64) []*App {
	out := []*App{}
	rows, err := db.Query(`SELECT `+appCols+` FROM applications WHERE student_id=? ORDER BY chosen DESC, id`, sid)
	if err != nil {
		return out
	}
	defer rows.Close()
	lb := labels()
	for rows.Next() {
		if a, err := scanApp(rows); err == nil {
			a.CreatedBy, a.UpdatedBy = lb[a.createdBy], lb[a.updatedBy]
			out = append(out, a)
		}
	}
	return out
}

func loadApp(sid, id int64) (*App, error) {
	return scanApp(db.QueryRow(`SELECT `+appCols+` FROM applications WHERE id=? AND student_id=?`, id, sid))
}

func chosenAppID(sid int64) int64 {
	var id int64
	db.QueryRow(`SELECT id FROM applications WHERE student_id=? AND chosen=1`, sid).Scan(&id)
	return id
}

// ---------- права ----------

// Заявки видят подача в вузы и визовый отдел (виза — только смотреть), директор и администратор.
func canSeeApps(u *User, s *Student) bool {
	return u.IsDirector() || ((u.Role == "apply" || u.Role == "visa") && canView(u, s))
}

// Ведёт заявки сотрудник подачи, у которого студент, или директор и администратор.
func canEditApps(u *User, s *Student) bool {
	return u.IsDirector() || (u.Role == "apply" && eqID(s.OwnerID, u.ID) && !s.Archived)
}

// Выбрать вуз: на этапе подачи — тот, кто ведёт заявки; когда студент ушёл дальше — только директор и администратор.
func canChooseApp(u *User, s *Student) bool {
	return u.IsDirector() || (canEditApps(u, s) && s.Stage == StApply)
}

// Закрытую заметку видят и меняют сотрудник подачи, который ведёт студента, директор и администратор.
func canApplyNote(u *User, s *Student) bool {
	return u.IsDirector() || (u.Role == "apply" && eqID(s.OwnerID, u.ID))
}

// ---------- ввод ----------

type appIn struct {
	PartnerID *int64  `json:"partner_id"`
	Univ      *string `json:"univ"`
	Program   *string `json:"program"`
	SentAt    *string `json:"sent_at"`
	Deadline  *string `json:"deadline"`
	Status    *string `json:"status"`
	InvNo     *string `json:"inv_no"`
	InvReg    *string `json:"inv_reg"`
	InvPay    *string `json:"inv_pay"`
	InvArr    *string `json:"inv_arr"`
}

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

// partnerByName: вуз-партнёр с таким названием — без учёта регистра (и русских букв: lower() в SQLite
// их не меняет) и пробелов по краям. 0 — такого нет.
func partnerByName(q queryer, name, program string) (int64, string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, ""
	}
	rows, err := q.Query(`SELECT id,name,program,deadline FROM partners ORDER BY id`)
	if err != nil {
		return 0, ""
	}
	defer rows.Close()
	var first int64
	var firstDl string
	for rows.Next() {
		var id int64
		var n, prog, deadline string
		rows.Scan(&id, &n, &prog, &deadline)
		if !strings.EqualFold(strings.TrimSpace(n), name) {
			continue
		}
		if program != "" && strings.EqualFold(strings.TrimSpace(prog), strings.TrimSpace(program)) {
			return id, deadline // у вуза несколько карточек-программ: нужна та же программа
		}
		if first == 0 {
			first, firstDl = id, deadline
		}
	}
	if first != 0 {
		return first, firstDl
	}
	return 0, ""
}

// applyAppIn переносит введённое в заявку и проверяет. "" — всё верно.
func applyAppIn(a *App, in *appIn) string {
	str := func(p *string, dst *string, n int) {
		if p != nil {
			*dst = trunc(strings.TrimSpace(*p), n)
		}
	}
	day := func(p *string, dst *string, what string) string {
		if p == nil {
			return ""
		}
		v := strings.TrimSpace(*p)
		if _, ok := parseDay(v); v != "" && !ok {
			return what + ": выбери дату в календаре"
		}
		*dst = v
		return ""
	}
	str(in.Univ, &a.Univ, 200)
	str(in.Program, &a.Program, 200)
	str(in.InvNo, &a.InvNo, 200)
	for _, c := range []struct {
		p    *string
		dst  *string
		what string
	}{{in.SentAt, &a.SentAt, "Дата подачи"}, {in.Deadline, &a.Deadline, "Срок"}, {in.InvReg, &a.InvReg, "Регистрация до"},
		{in.InvPay, &a.InvPay, "Оплата до"}, {in.InvArr, &a.InvArr, "Заезд"}} {
		if m := day(c.p, c.dst, c.what); m != "" {
			return m
		}
	}
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if appStatusNames[st] == "" {
			return "Неверный статус заявки"
		}
		a.Status = st
	}
	switch {
	case in.PartnerID != nil && *in.PartnerID > 0:
		var name, deadline string
		if db.QueryRow(`SELECT name,deadline FROM partners WHERE id=?`, *in.PartnerID).Scan(&name, &deadline) != nil {
			return "Вуз-партнёр не найден"
		}
		a.PartnerID = *in.PartnerID
		if a.Univ == "" {
			a.Univ = trunc(name, 200)
		}
		if a.Deadline == "" && in.Deadline == nil {
			a.Deadline = deadline // срок подачи берётся из карточки вуза, его можно поменять
		}
	case in.PartnerID != nil:
		a.PartnerID = 0
	case in.Univ != nil:
		// вписали название: если такой вуз есть среди партнёров — связываем
		id, deadline := partnerByName(db, a.Univ, a.Program)
		a.PartnerID = id
		if id != 0 && a.Deadline == "" && in.Deadline == nil {
			a.Deadline = deadline
		}
	}
	if a.Univ == "" {
		return "Напиши вуз"
	}
	return ""
}

func appNameOf(a *App) string { return "«" + a.Univ + "»" }

// ---------- выбранный вуз ----------

// syncStudentFromApp: данные выбранной заявки — в поля студента (как раньше «Данные приглашения»).
func syncStudentFromApp(s *Student, a *App) {
	db.Exec(`UPDATE students SET inv_univ=?, inv_no=?, inv_reg=?, inv_pay=?, inv_arr=?, updated_at=? WHERE id=?`,
		a.Univ, a.InvNo, a.InvReg, a.InvPay, a.InvArr, nowS(), s.ID)
	if s.Stage == StApply {
		db.Exec(`UPDATE students SET deadline=? WHERE id=?`, a.InvReg, s.ID) // срок этапа — дата регистрации, как раньше
	}
}

// syncChosenFromStudent: данные приглашения поменяли в самом студенте (старая форма, импорт) — то же в выбранной заявке.
func syncChosenFromStudent(sid, by int64) {
	var univ, no, reg, pay, arr string
	if db.QueryRow(`SELECT inv_univ,inv_no,inv_reg,inv_pay,inv_arr FROM students WHERE id=?`, sid).Scan(&univ, &no, &reg, &pay, &arr) != nil {
		return
	}
	db.Exec(`UPDATE applications SET univ=CASE WHEN ?<>'' THEN ? ELSE univ END, inv_no=?, inv_reg=?, inv_pay=?, inv_arr=?, updated_by=?, updated_at=?
		WHERE student_id=? AND chosen=1`, univ, trunc(univ, 200), no, reg, pay, arr, by, nowS(), sid)
}

func chooseApp(s *Student, a *App, by int64, auto bool) {
	db.Exec(`UPDATE applications SET chosen=CASE WHEN id=? THEN 1 ELSE 0 END WHERE student_id=?`, a.ID, s.ID)
	a.Chosen = true
	syncStudentFromApp(s, a)
	msg := "Выбран вуз: " + a.Univ
	if auto {
		msg += " (пришло приглашение)"
	}
	addHistory(s.ID, by, msg)
}

// ---------- обработчики ----------

// appFor: заявка из адреса, которая принадлежит студенту.
func appFor(w http.ResponseWriter, r *http.Request, s *Student) *App {
	id, _ := strconv.ParseInt(r.PathValue("app"), 10, 64)
	a, err := loadApp(s.ID, id)
	if err != nil {
		fail(w, 404, "Заявка не найдена")
		return nil
	}
	return a
}

// POST /api/students/{id}/apps
func hAppCreate(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "st", pathID(r))()
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	if !canEditApps(u, s) {
		fail(w, 403, "Заявки в вузы ведёт сотрудник подачи в вузы или директор")
		return
	}
	var in appIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM applications WHERE student_id=?`, s.ID).Scan(&n)
	if n >= maxAppsPerStudent {
		fail(w, 400, "Слишком много заявок у одного студента")
		return
	}
	a := &App{StudentID: s.ID, Status: "prep"}
	if m := applyAppIn(a, &in); m != "" {
		fail(w, 400, m)
		return
	}
	res, err := db.Exec(`INSERT INTO applications(student_id,partner_id,univ,program,sent_at,deadline,status,inv_no,inv_reg,inv_pay,inv_arr,chosen,created_by,created_at,updated_by,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,0,?,?,?,?)`, s.ID, a.PartnerID, a.Univ, a.Program, a.SentAt, a.Deadline, a.Status, a.InvNo, a.InvReg, a.InvPay, a.InvArr,
		u.ID, nowS(), u.ID, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.ID, _ = res.LastInsertId()
	db.Exec(`UPDATE students SET updated_at=? WHERE id=?`, nowS(), s.ID)
	addHistory(s.ID, u.ID, "Добавлена заявка в вуз "+appNameOf(a)+": "+appStatusNames[a.Status])
	if a.Status == "invited" && chosenAppID(s.ID) == 0 && canChooseApp(u, s) {
		chooseApp(s, a, u.ID, true)
	}
	writeJSON(w, map[string]any{"ok": true, "id": a.ID})
}

// PATCH /api/students/{id}/apps/{app}
func hAppUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "st", pathID(r))()
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	a := appFor(w, r, s)
	if a == nil {
		return
	}
	if !canEditApps(u, s) {
		fail(w, 403, "Заявки в вузы ведёт сотрудник подачи в вузы или директор")
		return
	}
	var in appIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	old := *a
	if m := applyAppIn(a, &in); m != "" {
		fail(w, 400, m)
		return
	}
	if _, err := db.Exec(`UPDATE applications SET partner_id=?,univ=?,program=?,sent_at=?,deadline=?,status=?,inv_no=?,inv_reg=?,inv_pay=?,inv_arr=?,updated_by=?,updated_at=? WHERE id=?`,
		a.PartnerID, a.Univ, a.Program, a.SentAt, a.Deadline, a.Status, a.InvNo, a.InvReg, a.InvPay, a.InvArr, u.ID, nowS(), a.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	db.Exec(`UPDATE students SET updated_at=? WHERE id=?`, nowS(), s.ID)
	var parts []string
	if a.Univ != old.Univ {
		parts = append(parts, "вуз «"+old.Univ+"» → «"+a.Univ+"»")
	}
	if a.Status != old.Status {
		parts = append(parts, "статус «"+appStatusNames[old.Status]+"» → «"+appStatusNames[a.Status]+"»")
	}
	if a.Program != old.Program || a.SentAt != old.SentAt || a.Deadline != old.Deadline || a.InvNo != old.InvNo ||
		a.InvReg != old.InvReg || a.InvPay != old.InvPay || a.InvArr != old.InvArr || a.PartnerID != old.PartnerID {
		parts = append(parts, "данные заявки")
	}
	if len(parts) > 0 {
		addHistory(s.ID, u.ID, "Заявка в вуз "+appNameOf(a)+": "+strings.Join(parts, "; "))
	}
	switch {
	case a.Chosen && a.Status == "refused":
		// отказ выбранного вуза: вуз больше не выбран, поля студента не трогаем (выбери другой вуз)
		db.Exec(`UPDATE applications SET chosen=0 WHERE id=?`, a.ID)
		addHistory(s.ID, u.ID, "Вуз "+appNameOf(a)+" больше не выбран: отказ")
	case a.Chosen:
		syncStudentFromApp(s, a)
	case a.Status == "invited" && old.Status != "invited" && chosenAppID(s.ID) == 0 && canChooseApp(u, s):
		chooseApp(s, a, u.ID, true)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/students/{id}/apps/{app}/choose
func hAppChoose(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "st", pathID(r))()
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	a := appFor(w, r, s)
	if a == nil {
		return
	}
	if !canChooseApp(u, s) {
		if canEditApps(u, s) {
			fail(w, 403, "Студент уже ушёл с подачи в вузы: сменить вуз может только директор или администратор")
		} else {
			fail(w, 403, "Вуз выбирает сотрудник подачи в вузы или директор")
		}
		return
	}
	if a.Status == "refused" {
		fail(w, 400, "Это отказ: выбери вуз, от которого пришло приглашение")
		return
	}
	if !a.Chosen {
		chooseApp(s, a, u.ID, false)
		db.Exec(`UPDATE applications SET updated_by=?,updated_at=? WHERE id=?`, u.ID, nowS(), a.ID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// DELETE /api/students/{id}/apps/{app} — заявку с приглашением или JW202 удаляет только директор
// или администратор, вместе с её документами (запись в журнале документа остаётся).
func hAppDelete(w http.ResponseWriter, r *http.Request, u *User) {
	defer lockKey(r, "st", pathID(r))()
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	a := appFor(w, r, s)
	if a == nil {
		return
	}
	if !canEditApps(u, s) {
		fail(w, 403, "Заявки в вузы ведёт сотрудник подачи в вузы или директор")
		return
	}
	type doc struct {
		id         int64
		slot, name string
		path       string
		ver        int
	}
	var docs []doc
	rows, err := db.Query(`SELECT id,slot,orig_name,path,version FROM docs WHERE student_id=? AND app_id=?`, s.ID, a.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var d doc
		rows.Scan(&d.id, &d.slot, &d.name, &d.path, &d.ver)
		docs = append(docs, d)
	}
	rows.Close()
	if len(docs) > 0 && !u.IsDirector() {
		fail(w, 403, "В заявке уже есть приглашение или JW202: такую заявку удаляет только директор или администратор")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	for _, d := range docs {
		if _, err := tx.Exec(`DELETE FROM docs WHERE id=?`, d.id); err != nil {
			fail(w, 500, err.Error())
			return
		}
		if err := logDoc(tx, d.id, s.ID, u, "delete", fmt.Sprintf("%s, версия %d (%s) — вместе с заявкой в вуз «%s»", slotTitle(d.slot), d.ver, d.name, a.Univ)); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	if _, err := tx.Exec(`DELETE FROM applications WHERE id=?`, a.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	text := "Удалена заявка в вуз " + appNameOf(a)
	if len(docs) > 0 {
		text += fmt.Sprintf(" и её документы: %d", len(docs))
	}
	if err := historyTx(tx, s.ID, u.ID, text); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if _, err := tx.Exec(`UPDATE students SET updated_at=? WHERE id=?`, nowS(), s.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	for _, d := range docs {
		if d.path != "" {
			os.Remove(filepath.Join(filesDir, filepath.FromSlash(d.path)))
		}
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- закрытая заметка подачи ----------

const notePrefix = "an1:"

var errNoteKey = errors.New("Ключ шифрования не загружен: закрытую заметку сейчас нельзя ни открыть, ни сохранить. Сообщи директору")

func noteAAD(sid int64) []byte { return []byte("qoldau-apply-note:" + strconv.FormatInt(sid, 10)) }

// noteSeal шифрует заметку ключом документов; заметка привязана к студенту (чужому студенту её не переложить).
func noteSeal(sid int64, s string) (string, error) {
	if s == "" {
		return "", nil
	}
	a, err := gcm()
	if err != nil {
		return "", errNoteKey
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return notePrefix + base64.RawStdEncoding.EncodeToString(a.Seal(nonce, nonce, []byte(s), noteAAD(sid))), nil
}

func noteOpen(sid int64, s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if !strings.HasPrefix(s, notePrefix) {
		return "", errors.New("Заметка повреждена")
	}
	a, err := gcm()
	if err != nil {
		return "", errNoteKey
	}
	b, err := base64.RawStdEncoding.DecodeString(s[len(notePrefix):])
	if err != nil || len(b) < a.NonceSize() {
		return "", errors.New("Заметка повреждена")
	}
	out, err := a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], noteAAD(sid))
	if err != nil {
		return "", errors.New("Заметка не расшифровывается: возможно, сменился ключ шифрования")
	}
	return string(out), nil
}

// GET /api/students/{id}/apply-note — открыть заметку. Каждое открытие пишется в журнал.
func hApplyNote(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	if !canApplyNote(u, s) {
		writeAudit(u.ID, clientIP(r).String(), "Посмотрел закрытую заметку подачи", &s.ID, "нет прав", false)
		fail(w, 403, "Закрытую заметку видят только сотрудник подачи в вузы, директор и администратор")
		return
	}
	var enc string
	db.QueryRow(`SELECT apply_note FROM students WHERE id=?`, s.ID).Scan(&enc)
	text, err := noteOpen(s.ID, enc)
	detail := ""
	if u.AsBy != 0 {
		detail = "сделал директор " + u.AsName + " под учёткой сотрудника"
	}
	if err != nil {
		writeAudit(u.ID, clientIP(r).String(), "Посмотрел закрытую заметку подачи", &s.ID, strings.TrimSpace(detail+" "+err.Error()), false)
		fail(w, 500, err.Error())
		return
	}
	writeAudit(u.ID, clientIP(r).String(), "Посмотрел закрытую заметку подачи", &s.ID, detail, true)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"note": text})
}

// PUT /api/students/{id}/apply-note {note}
func hSetApplyNote(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	if !canApplyNote(u, s) {
		fail(w, 403, "Закрытую заметку меняют только сотрудник подачи в вузы, директор и администратор")
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > maxApplyNote {
		fail(w, 400, fmt.Sprintf("Заметка слишком длинная: не больше %d знаков", maxApplyNote))
		return
	}
	enc, err := noteSeal(s.ID, note)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if _, err := db.Exec(`UPDATE students SET apply_note=?, updated_at=? WHERE id=?`, enc, nowS(), s.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	what := "Изменена закрытая заметка подачи"
	if note == "" {
		what = "Закрытая заметка подачи очищена"
	}
	addHistory(s.ID, u.ID, what) // без содержимого заметки
	writeJSON(w, map[string]any{"ok": true})
}

func applyNoteSet(sid int64) bool {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM students WHERE id=? AND apply_note<>''`, sid).Scan(&n)
	return n > 0
}

// ---------- старые данные → первая заявка ----------

// legacyApp заводит студенту первую заявку из прежних полей (вуз, приглашение) и уже загруженных приглашения
// и JW202. Поля студента не меняет. Если заявки у студента уже есть или переносить нечего — ничего не делает.
func legacyApp(tx *sql.Tx, sid int64) (bool, error) {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM applications WHERE student_id=?`, sid).Scan(&n); err != nil || n > 0 {
		return false, err
	}
	var univ, invUniv, program, invNo, invReg, invPay, invArr string
	var stage, sub int
	if err := tx.QueryRow(`SELECT university,inv_univ,program,inv_no,inv_reg,inv_pay,inv_arr,stage,sub FROM students WHERE id=?`, sid).
		Scan(&univ, &invUniv, &program, &invNo, &invReg, &invPay, &invArr, &stage, &sub); err != nil {
		return false, err
	}
	var docs int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM docs WHERE student_id=? AND slot IN ('adm','jw')`, sid).Scan(&docs); err != nil {
		return false, err
	}
	if strings.TrimSpace(univ+invUniv+invNo+invReg+invPay+invArr) == "" && docs == 0 {
		return false, nil
	}
	name := strings.TrimSpace(invUniv)
	if name == "" {
		name = strings.TrimSpace(univ)
	}
	if name == "" {
		name = "Вуз не указан"
	}
	status := "prep"
	switch {
	case docs > 0 || strings.TrimSpace(invNo) != "" || stage > StApply || (stage == StApply && sub >= 3):
		status = "invited"
	case stage == StApply && sub == 2:
		status = "sent"
	}
	pid, _ := partnerByName(tx, name, "")
	res, err := tx.Exec(`INSERT INTO applications(student_id,partner_id,univ,program,status,inv_no,inv_reg,inv_pay,inv_arr,chosen,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, sid, pid, trunc(name, 200), trunc(strings.TrimSpace(program), 200), status, invNo, invReg, invPay, invArr,
		b2i(status == "invited"), nowS(), nowS())
	if err != nil {
		return false, err
	}
	aid, _ := res.LastInsertId()
	if _, err := tx.Exec(`UPDATE docs SET app_id=? WHERE student_id=? AND slot IN ('adm','jw')`, aid, sid); err != nil {
		return false, err
	}
	return true, nil
}

// ensureLegacyApp: то же для одного студента вне переноса (студенты из Excel и из Бугмашины).
func ensureLegacyApp(sid int64) {
	tx, err := db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	if ok, err := legacyApp(tx, sid); err == nil && ok {
		tx.Commit()
	}
}

// appsMigrate — один раз после обновления: каждому студенту с вузом или приглашением — первая заявка
// с этими данными, его приглашение и JW202 привязываются к ней. Перед переносом — резервная копия базы.
// Повторный запуск ничего не дублирует: заявка заводится только тем, у кого заявок нет.
func appsMigrate() {
	if setting("apps_migrated") == "1" {
		return
	}
	rows, err := db.Query(`SELECT id FROM students s WHERE NOT EXISTS(SELECT 1 FROM applications a WHERE a.student_id=s.id)
		AND (university<>'' OR inv_univ<>'' OR inv_no<>'' OR inv_reg<>'' OR inv_pay<>'' OR inv_arr<>''
			OR EXISTS(SELECT 1 FROM docs d WHERE d.student_id=s.id AND d.slot IN ('adm','jw'))) ORDER BY id`)
	if err != nil {
		log.Printf("Перенос заявок в вузы не выполнен: %v", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) > 0 {
		if err := doBackup(); err != nil {
			log.Printf("Перенос заявок в вузы: резервная копия перед переносом не сделана: %v", err)
		}
		tx, err := db.Begin()
		if err != nil {
			log.Printf("Перенос заявок в вузы не выполнен: %v", err)
			return
		}
		made := 0
		for _, id := range ids {
			ok, err := legacyApp(tx, id)
			if err != nil {
				tx.Rollback()
				log.Printf("Перенос заявок в вузы не выполнен (студент %d): %v", id, err)
				return
			}
			if ok {
				made++
			}
		}
		if err := tx.Commit(); err != nil {
			log.Printf("Перенос заявок в вузы не выполнен: %v", err)
			return
		}
		log.Printf("Перенос заявок в вузы: заведено заявок %d", made)
	}
	setSetting("apps_migrated", "1")
}
