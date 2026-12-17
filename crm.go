package main

// CRM отдела продаж (web/crm/): воронки, сделки, контакты, задачи, документы, аналитика.
// Интерфейс тот же, что у Qoldau CRM на claude.ai; web/crm/host.js подменяет ему хранилище на этот сервер.
// Данные — документы JSON в таблице crm_docs (col + id), у каждой записи номер изменения seq:
// окно спрашивает «что изменилось после N» раз в несколько секунд.
//
// Кто видит CRM: директор и администратор (в CRM — администратор), РОП (руководитель), продажник (менеджер).
// Остальным сотрудникам CRM закрыта.
// Если в CRM включено «Менеджер видит только свои записи», сервер сам не отдаёт продажнику чужие
// сделки, контакты, компании, задачи, историю и файлы к ним — это не только скрытие в интерфейсе.

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

func init() {
	schema = append(schema,
		`CREATE TABLE IF NOT EXISTS crm_docs(
			col TEXT NOT NULL, id TEXT NOT NULL, data TEXT NOT NULL DEFAULT '',
			seq INTEGER NOT NULL, deleted INTEGER NOT NULL DEFAULT 0,
			updated_at TEXT NOT NULL, updated_by INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(col,id))`,
		`CREATE INDEX IF NOT EXISTS crm_docs_seq ON crm_docs(seq)`,
		`CREATE TABLE IF NOT EXISTS crm_blobs(
			id TEXT PRIMARY KEY, type TEXT NOT NULL, size INTEGER NOT NULL,
			by INTEGER NOT NULL, created_at TEXT NOT NULL)`,
	)
}

// Коллекции, которые есть в CRM. Остальные имена сервер не принимает.
var crmCols = map[string]bool{
	"clients": true, "deals": true, "tasks": true, "companies": true, "notes": true,
	"settings": true, "products": true, "files": true, "audit": true, "trash": true,
}

// Удалять эти записи могут только администратор и руководитель (как в CRM: canDel).
var crmProtected = map[string]bool{"deals": true, "clients": true, "companies": true, "products": true}

// Записи с ответственным: по ним работает «только свои».
var crmOwned = map[string]bool{"deals": true, "clients": true, "companies": true, "tasks": true}

var crmIDRe = regexp.MustCompile(`^[\w-]{1,100}$`)

const crmMaxDoc = 1 << 20   // одна запись — до 1 МБ
const crmMaxBlob = 32 << 20 // файл в карточке — до 32 МБ, как в CRM
const crmMaxChanges = 3000  // больше изменений за раз — окно перечитает всё

var crmBlobTypes = map[string]bool{
	"application/pdf": true, "image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true,
	"image/svg+xml": true, "video/mp4": true, "video/webm": true, "text/csv": true, "text/plain": true,
	"text/markdown": true, "application/json": true,
}

var (
	crmMu  sync.Mutex // записи по очереди: seq растёт без пропусков и повторов
	crmSeq int64      = -1
)

// crmStaffOpen: CRM для отдела продаж (РОП и менеджеры) и директора. Пока выключено — решение администратора:
// CRM видит только администратор (а если администратора нет — директор), как строку установки (passEditor).
var crmStaffOpen = false

func crmRoleOf(u *User) string {
	if !crmStaffOpen && !passEditor(u) {
		return ""
	}
	switch {
	case u.IsDirector():
		return "admin"
	case u.Role == "rop":
		return "head"
	case u.Role == "sales":
		return "manager"
	}
	return ""
}

func crmUID(u *User) string { return "u" + strconv.FormatInt(u.ID, 10) }

func crmRoutes(a func(string, func(http.ResponseWriter, *http.Request, *User))) {
	c := func(p string, f func(http.ResponseWriter, *http.Request, *User)) {
		a(p, func(w http.ResponseWriter, r *http.Request, u *User) {
			if crmRoleOf(u) == "" {
				fail(w, 403, "CRM доступна отделу продаж и директору")
				return
			}
			f(w, r, u)
		})
	}
	c("GET /api/crm/me", hCrmMe)
	c("GET /api/crm/users", hCrmUsers)
	c("POST /api/crm/profiles", hCrmProfiles)
	c("GET /api/crm/docs/{col}", hCrmList)
	c("GET /api/crm/changes", hCrmChanges)
	c("PUT /api/crm/docs/{col}/{id}", hCrmPut)
	c("DELETE /api/crm/docs/{col}/{id}", hCrmDelete)
	c("POST /api/crm/assets", hCrmUpload)
	c("DELETE /api/crm/assets/{id}", hCrmBlobDelete)
	c("GET /_blob/{id}", hCrmBlob)
	c("GET /api/crm/leads", hLeadsGet) // заявки из соцсетей (crmleads.go)
	c("PUT /api/crm/leads", hLeadsPut)
	c("POST /api/crm/leads/test", hLeadsTest)
	c("GET /api/crm/clients/{id}/sales", hCrmClientSales) // единая карточка: договоры и оплаты из «Продаж» (crmcard.go)
	c("POST /api/crm/reply", noRepeat(hCrmReply))         // ответ клиенту из CRM
}

/* ---------- кто я и коллеги ---------- */

func hCrmMe(w http.ResponseWriter, r *http.Request, u *User) {
	writeJSON(w, map[string]any{
		"id": crmUID(u), "name": u.Name, "isOwner": u.IsDirector(), "canEdit": true,
		"crmRole": crmRoleOf(u), "mgr": u.Name, "embedded": true,
	})
}

type crmPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Коллеги для CRM: действующие директор, администратор, РОП и продажники.
func crmPeople(q string) []crmPerson {
	rows, err := db.Query(`SELECT id,name FROM users WHERE active=1 AND role IN ('director','admin','rop','sales') ORDER BY name`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	q = strings.ToLower(strings.TrimSpace(q))
	out := []crmPerson{}
	for rows.Next() {
		var id int64
		var name string
		if rows.Scan(&id, &name) != nil {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(name), q) {
			continue
		}
		out = append(out, crmPerson{"u" + strconv.FormatInt(id, 10), name})
		if len(out) >= 50 {
			break
		}
	}
	return out
}

func hCrmUsers(w http.ResponseWriter, r *http.Request, u *User) {
	writeJSON(w, crmPeople(r.URL.Query().Get("q")))
}

func hCrmProfiles(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if readJSON(r, &in) != nil || len(in.IDs) > 500 {
		fail(w, 400, "Неверный запрос")
		return
	}
	want := map[string]bool{}
	for _, id := range in.IDs {
		want[id] = true
	}
	out := map[string]crmPerson{}
	rows, err := db.Query(`SELECT id,name FROM users`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name string
			if rows.Scan(&id, &name) == nil {
				k := "u" + strconv.FormatInt(id, 10)
				if want[k] {
					out[k] = crmPerson{k, name}
				}
			}
		}
	}
	writeJSON(w, out)
}

/* ---------- кто что видит ---------- */

type crmDoc struct {
	Col     string          `json:"col"`
	ID      string          `json:"id"`
	Data    json.RawMessage `json:"data,omitempty"`
	Deleted bool            `json:"deleted,omitempty"`
	Seq     int64           `json:"-"`
}

type crmAccess struct {
	u       *User
	role    string
	uid     string
	ownOnly bool
	vis     map[string]bool // "col/id" записей, которые продажник видит при «только свои»
}

// crmCurSeq: номер последнего изменения в CRM. Читается из базы каждый раз (по индексу — мгновенно):
// пока администратор пробует новую версию (canary.go), в базу пишут две программы, и каждая должна
// видеть изменения другой.
func crmCurSeq() int64 {
	var s sql.NullInt64
	if db.QueryRow(`SELECT MAX(seq) FROM crm_docs`).Scan(&s) == nil && s.Int64 > crmSeq {
		crmSeq = s.Int64
	}
	if crmSeq < 0 {
		crmSeq = 0
	}
	return crmSeq
}

func crmGetDoc(col, id string) map[string]any {
	var raw string
	if db.QueryRow(`SELECT data FROM crm_docs WHERE col=? AND id=? AND deleted=0`, col, id).Scan(&raw) != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

func str(v any) string { s, _ := v.(string); return s }

// Видимость для продажника при «только свои» считается заново, только когда в CRM что-то изменилось.
var crmVisCache = struct {
	sync.Mutex
	m map[int64]crmVisEntry
}{m: map[int64]crmVisEntry{}}

type crmVisEntry struct {
	seq int64
	own bool
	vis map[string]bool
}

func crmAccessFor(u *User) *crmAccess {
	ac := &crmAccess{u: u, role: crmRoleOf(u), uid: crmUID(u)}
	if ac.role != "manager" {
		return ac
	}
	crmMu.Lock()
	seq := crmCurSeq()
	crmMu.Unlock()
	crmVisCache.Lock()
	e, ok := crmVisCache.m[u.ID]
	crmVisCache.Unlock()
	if ok && e.seq == seq {
		ac.ownOnly, ac.vis = e.own, e.vis
		return ac
	}
	team := crmGetDoc("settings", "team")
	ac.ownOnly = team != nil && team["ownOnly"] == true
	if ac.ownOnly {
		ac.vis = crmBuildVis(u.Name, ac.uid)
	}
	crmVisCache.Lock()
	crmVisCache.m[u.ID] = crmVisEntry{seq, ac.ownOnly, ac.vis}
	crmVisCache.Unlock()
	return ac
}

func crmBuildVis(mgr, uid string) map[string]bool {
	vis := map[string]bool{}
	rows, err := db.Query(`SELECT col,id,data FROM crm_docs WHERE deleted=0 AND col IN ('deals','clients','companies','tasks')`)
	if err != nil {
		return vis
	}
	type rec struct {
		col, id string
		m       map[string]any
	}
	var all []rec
	for rows.Next() {
		var c, id, raw string
		if rows.Scan(&c, &id, &raw) != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(raw), &m) == nil {
			all = append(all, rec{c, id, m})
		}
	}
	rows.Close()
	mine := func(m map[string]any) bool {
		owner := strings.TrimSpace(str(m["manager"]))
		return owner == "" || strings.EqualFold(owner, strings.TrimSpace(mgr)) || str(m["by"]) == uid
	}
	for _, x := range all {
		if mine(x.m) {
			vis[x.col+"/"+x.id] = true
		}
	}
	// к своей сделке — её контакты и компания, к своей задаче — сделка и контакт
	for _, x := range all {
		if !vis[x.col+"/"+x.id] {
			continue
		}
		switch x.col {
		case "deals":
			if c := str(x.m["client"]); c != "" {
				vis["clients/"+c] = true
			}
			if c := str(x.m["companyId"]); c != "" {
				vis["companies/"+c] = true
			}
			if l, ok := x.m["contacts"].([]any); ok {
				for _, c := range l {
					if s := str(c); s != "" {
						vis["clients/"+s] = true
					}
				}
			}
		case "clients":
			if c := str(x.m["companyId"]); c != "" {
				vis["companies/"+c] = true
			}
		}
	}
	return vis
}

// canSee: отдавать ли запись этому сотруднику.
func (ac *crmAccess) canSee(col, id string, raw []byte) bool {
	switch col {
	case "trash":
		return ac.role != "manager"
	case "audit":
		return ac.role != "manager" || strings.HasSuffix(id, "_"+ac.uid)
	}
	if ac.role != "manager" || !ac.ownOnly {
		return true
	}
	if crmOwned[col] {
		return ac.vis[col+"/"+id]
	}
	if col == "notes" || col == "files" {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return false
		}
		ref := str(m["ref"])
		return ac.vis[ref] || str(m["by"]) == ac.uid
	}
	return true // settings, products
}

// canWrite: можно ли менять или удалять запись (old — как она лежит сейчас, nil — новой нет).
func (ac *crmAccess) canWrite(col, id string, old map[string]any, del bool) string {
	switch col {
	case "settings":
		switch ac.role {
		case "admin":
			return ""
		case "head":
			if id == "rules" || id == "dupign" {
				return ""
			}
		default:
			if id == "dupign" {
				return ""
			}
		}
		return "Эти настройки меняет администратор"
	case "audit":
		if ac.role == "admin" || strings.HasSuffix(id, "_"+ac.uid) {
			return ""
		}
		return "Чужой журнал менять нельзя"
	case "trash":
		// менеджер убирает из корзины только своё (так работает «Отменить» после удаления)
		if del && ac.role == "manager" && (old == nil || str(old["by"]) != ac.uid) {
			return "Корзину очищает руководитель"
		}
		return ""
	}
	if del && crmProtected[col] && ac.role == "manager" {
		return "Удалять может руководитель или администратор"
	}
	if old != nil && ac.role == "manager" && ac.ownOnly && crmOwned[col] && !ac.vis[col+"/"+id] && !ac.ownDoc(old) {
		return "Это запись другого менеджера"
	}
	return ""
}

// ownDoc: запись своя по тем же признакам, что и в crmBuildVis (ответственный — я, создал я или ответственного нет).
// Список видимого (vis) составляется до блокировки crmMu и может не знать записи, сохранённой мгновением раньше:
// окно сохраняет контакт, сделку, задачу и историю одновременно. Свою свежую запись это не должно запрещать.
func (ac *crmAccess) ownDoc(m map[string]any) bool {
	if m == nil || ac.u == nil {
		return false
	}
	owner := strings.TrimSpace(str(m["manager"]))
	return owner == "" || strings.EqualFold(owner, strings.TrimSpace(ac.u.Name)) || str(m["by"]) == ac.uid
}

/* ---------- чтение ---------- */

func hCrmList(w http.ResponseWriter, r *http.Request, u *User) {
	col := r.PathValue("col")
	if !crmCols[col] {
		fail(w, 404, "Нет такого раздела")
		return
	}
	ac := crmAccessFor(u)
	crmMu.Lock()
	seq := crmCurSeq()
	crmMu.Unlock()
	rows, err := db.Query(`SELECT id,data FROM crm_docs WHERE col=? AND deleted=0 AND seq<=?`, col, seq)
	if err != nil {
		fail(w, 500, "Ошибка базы")
		return
	}
	defer rows.Close()
	docs := []crmDoc{}
	for rows.Next() {
		var id, raw string
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		if ac.canSee(col, id, []byte(raw)) {
			docs = append(docs, crmDoc{Col: col, ID: id, Data: json.RawMessage(raw)})
		}
	}
	writeJSON(w, map[string]any{"docs": docs, "seq": seq})
}

func hCrmChanges(w http.ResponseWriter, r *http.Request, u *User) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	ac := crmAccessFor(u)
	crmMu.Lock()
	seq := crmCurSeq()
	crmMu.Unlock()
	if since >= seq {
		writeJSON(w, map[string]any{"seq": seq, "items": []crmDoc{}})
		return
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM crm_docs WHERE seq>? AND seq<=?`, since, seq).Scan(&n)
	if n > crmMaxChanges {
		writeJSON(w, map[string]any{"seq": seq, "reset": true})
		return
	}
	rows, err := db.Query(`SELECT col,id,data,deleted,seq FROM crm_docs WHERE seq>? AND seq<=? ORDER BY seq`, since, seq)
	if err != nil {
		fail(w, 500, "Ошибка базы")
		return
	}
	defer rows.Close()
	items := []crmDoc{}
	for rows.Next() {
		var d crmDoc
		var raw string
		var del int
		if rows.Scan(&d.Col, &d.ID, &raw, &del, &d.Seq) != nil {
			continue
		}
		if del == 1 || !ac.canSee(d.Col, d.ID, []byte(raw)) {
			// удалённая или ставшая чужой запись: у этого сотрудника её больше нет
			items = append(items, crmDoc{Col: d.Col, ID: d.ID, Deleted: true})
			continue
		}
		d.Data = json.RawMessage(raw)
		items = append(items, d)
	}
	writeJSON(w, map[string]any{"seq": seq, "items": items})
}

/* ---------- запись ---------- */

func crmTarget(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	col, id := r.PathValue("col"), r.PathValue("id")
	if !crmCols[col] || !crmIDRe.MatchString(id) {
		fail(w, 400, "Неверный адрес записи")
		return "", "", false
	}
	return col, id, true
}

func hCrmPut(w http.ResponseWriter, r *http.Request, u *User) {
	col, id, ok := crmTarget(w, r)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, crmMaxDoc+1))
	if err != nil || len(body) > crmMaxDoc {
		fail(w, 413, "Запись больше 1 МБ")
		return
	}
	var m map[string]any
	if json.Unmarshal(body, &m) != nil || m == nil {
		fail(w, 400, "Запись — это объект JSON")
		return
	}
	ac := crmAccessFor(u)
	crmMu.Lock()
	defer crmMu.Unlock()
	old := crmGetDoc(col, id)
	if why := ac.canWrite(col, id, old, false); why != "" {
		fail(w, 403, why)
		return
	}
	if why := ac.refsOK(col, m, old); why != "" {
		fail(w, 403, why)
		return
	}
	// кто создал и кто менял — пишет сервер, а не окно
	m["id"] = id
	m["updBy"] = ac.uid
	if old != nil && old["by"] != nil {
		m["by"] = old["by"]
	} else if old == nil {
		m["by"] = ac.uid
	}
	out, _ := json.Marshal(m)
	seq := crmCurSeq() + 1
	if _, err := db.Exec(`INSERT INTO crm_docs(col,id,data,seq,deleted,updated_at,updated_by) VALUES(?,?,?,?,0,?,?)
		ON CONFLICT(col,id) DO UPDATE SET data=excluded.data, seq=excluded.seq, deleted=0, updated_at=excluded.updated_at, updated_by=excluded.updated_by`,
		col, id, string(out), seq, nowS(), u.ID); err != nil {
		fail(w, 500, "Не удалось сохранить")
		return
	}
	crmSeq = seq
	writeJSON(w, map[string]any{"ok": true, "seq": seq})
}

func hCrmDelete(w http.ResponseWriter, r *http.Request, u *User) {
	col, id, ok := crmTarget(w, r)
	if !ok {
		return
	}
	ac := crmAccessFor(u)
	crmMu.Lock()
	defer crmMu.Unlock()
	old := crmGetDoc(col, id)
	if old == nil {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if why := ac.canWrite(col, id, old, true); why != "" {
		fail(w, 403, why)
		return
	}
	seq := crmCurSeq() + 1
	if _, err := db.Exec(`UPDATE crm_docs SET data='',deleted=1,seq=?,updated_at=?,updated_by=? WHERE col=? AND id=?`, seq, nowS(), u.ID, col, id); err != nil {
		fail(w, 500, "Не удалось удалить")
		return
	}
	crmSeq = seq
	writeJSON(w, map[string]any{"ok": true, "seq": seq})
}

/* ---------- файлы в карточках: data\crm_files, зашифрованы как документы студентов ---------- */

func crmFilesDir() string { return filepath.Join(dataDir, "crm_files") }

func crmBlobID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

var crmBlobRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

func hCrmUpload(w http.ResponseWriter, r *http.Request, u *User) {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if !crmBlobTypes[ct] {
		fail(w, 415, "Такой тип файла не принимается: PDF, фото, видео, CSV, текст")
		return
	}
	if !roomFor(w, r.ContentLength) {
		return
	}
	os.MkdirAll(crmFilesDir(), 0o700)
	id := crmBlobID()
	path := filepath.Join(crmFilesDir(), id)
	f, err := os.Create(path)
	if err != nil {
		fail(w, 500, "Не удалось сохранить файл")
		return
	}
	ew, err := newEncWriter(f)
	var n int64
	if err == nil {
		n, err = io.Copy(ew, io.LimitReader(r.Body, crmMaxBlob+1))
	}
	if err == nil {
		err = ew.Close()
	}
	f.Close()
	if err != nil || n == 0 || n > crmMaxBlob {
		os.Remove(path)
		if n > crmMaxBlob {
			fail(w, 413, "Файл больше 32 МБ")
		} else {
			fail(w, 400, "Файл не получен")
		}
		return
	}
	if _, err := db.Exec(`INSERT INTO crm_blobs(id,type,size,by,created_at) VALUES(?,?,?,?,?)`, id, ct, n, u.ID, nowS()); err != nil {
		os.Remove(path)
		fail(w, 500, "Не удалось сохранить файл")
		return
	}
	writeJSON(w, map[string]any{"id": id, "url": "/_blob/" + id, "sizeBytes": n, "contentType": ct})
}

func hCrmBlob(w http.ResponseWriter, r *http.Request, u *User) {
	id := r.PathValue("id")
	var ct string
	if !crmBlobRe.MatchString(id) || db.QueryRow(`SELECT type FROM crm_blobs WHERE id=?`, id).Scan(&ct) != nil {
		http.NotFound(w, r)
		return
	}
	rs, _, closer, err := openDoc(filepath.Join(crmFilesDir(), id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer closer.Close()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, no-store")
	// показывать в окне можно только то, что не исполняется; SVG и остальное — скачать
	inline := strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" || ct == "application/pdf" || strings.HasPrefix(ct, "video/")
	if inline {
		w.Header().Set("Content-Disposition", "inline")
	} else {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	http.ServeContent(w, r, "", time.Time{}, rs)
}

func hCrmBlobDelete(w http.ResponseWriter, r *http.Request, u *User) {
	id := r.PathValue("id")
	var by int64
	if !crmBlobRe.MatchString(id) || db.QueryRow(`SELECT by FROM crm_blobs WHERE id=?`, id).Scan(&by) != nil {
		writeJSON(w, map[string]any{"deleted": true})
		return
	}
	if by != u.ID && crmRoleOf(u) == "manager" {
		fail(w, 403, "Удалить чужой файл может руководитель")
		return
	}
	os.Remove(filepath.Join(crmFilesDir(), id))
	db.Exec(`DELETE FROM crm_blobs WHERE id=?`, id)
	writeJSON(w, map[string]any{"deleted": true})
}

// crmRefs — на какие записи ссылается запись: «колонка/id».
func crmRefs(col string, m map[string]any) map[string]bool {
	out := map[string]bool{}
	add := func(c string, v any) {
		if s := str(v); s != "" {
			out[c+"/"+s] = true
		}
	}
	if m == nil {
		return out
	}
	switch col {
	case "deals":
		add("clients", m["client"])
		add("companies", m["companyId"])
		if l, ok := m["contacts"].([]any); ok {
			for _, x := range l {
				add("clients", x)
			}
		}
	case "clients":
		add("companies", m["companyId"])
	case "tasks":
		add("deals", m["deal"])
		add("clients", m["client"])
	case "notes", "files":
		if s := str(m["ref"]); s != "" {
			out[s] = true
		}
	}
	return out
}

// refsOK: при «только свои» менеджер не может привязать к своей записи чужую — иначе через свою сделку
// он открыл бы себе чужой контакт. Ссылки, которые уже были в записи, не проверяются.
func (ac *crmAccess) refsOK(col string, m, old map[string]any) string {
	if ac.role != "manager" || !ac.ownOnly {
		return ""
	}
	had := crmRefs(col, old)
	for ref := range crmRefs(col, m) {
		c, id, _ := strings.Cut(ref, "/")
		if had[ref] || ac.vis[ref] || !crmOwned[c] { // товары и прочее общее: ответственного у них нет
			continue
		}
		// записи ещё нет (окно сохраняет сделку и её историю почти одновременно) — открывать нечего;
		// своя, только что сохранённая (vis составлен раньше), — можно
		if d := crmGetDoc(c, id); d != nil && !ac.ownDoc(d) {
			return "Нельзя привязать запись другого менеджера"
		}
	}
	return ""
}
