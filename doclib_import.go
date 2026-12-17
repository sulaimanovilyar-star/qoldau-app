package main

// Перенос документов из Бугмашины с флешки.
//
// Что нужно (директор вставляет флешку прямо в компьютер-сервер):
//  1. выгрузка таблицы documents из Supabase (CSV или JSON) — список документов, без самих файлов;
//  2. необязательно: выгрузка таблицы document_audit — журнал действий с документами из Бугмашины;
//  3. папка или ZIP-архив с файлами хранилища documents — как они лежат в Supabase Storage
//     (папки по типам: passport_intl/…, invitation/…).
//
// Файлы не проходят через интернет и чат: сервер сам читает их с диска и сразу шифрует при записи.
// По умолчанию — предпросмотр без записи; commit=1 переносит. За один раз — не больше 300 файлов
// (или 2 ГБ), каждый раз одной транзакцией; повторный запуск продолжает с места остановки и не
// создаёт дублей (у каждого документа id из Бугмашины).

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	docImportMaxFiles = 300
	docImportMaxBytes = 2 << 30
)

// Тип документа Бугмашины → тип документа Qoldau (слот).
var bmCatSlot = map[string]string{
	"passport_intl": "b0", "passport": "b1", "diploma": "b2", "transcript": "b2", "apostille": "b3",
	"medical": "b4", "police": "b5", "photo": "b6", "motivation": "b7",
	"invitation": "adm", "jw202": "jw",
	"contract": "contract", "receipt": "receipt", "form": "form", "other": "other",
}

var bmCatTitle = map[string]string{
	"invitation": "Приглашение", "jw202": "JW202", "contract": "Договор", "receipt": "Чек", "form": "Бланк / справка",
	"passport": "Уд. личности / ИИН", "passport_intl": "Загранпаспорт", "police": "Справка о несудимости",
	"motivation": "Мотивационное письмо", "diploma": "Аттестат / диплом", "transcript": "Транскрипт / оценки",
	"medical": "Мед. справка", "photo": "Фото на документы", "apostille": "Апостиль / нотар. перевод", "other": "Прочее",
}

// Подписи действий журнала Бугмашины (document-audit.ts).
var bmAuditLabel = map[string]string{
	"upload": "загрузил", "category_change": "изменил категорию", "owner_attach": "закрепил за клиентом",
	"owner_detach": "открепил от клиента", "rename": "переименовал", "delete": "удалил",
	"package_status": "изменил статус пакета", "doc_status": "изменил статус документа", "new_version": "загрузил новую версию",
	"dates_change": "изменил сроки действия", "reextract": "распознал данные повторно", "note_add": "оставил комментарий",
	"task_create": "создал задачу", "task_done": "закрыл задачу", "task_reopen": "переоткрыл задачу",
	"owner_warning": "подтвердил загрузку при несовпадении ФИО", "archive": "архивировал пакет",
	"unarchive": "вернул пакет из архива", "requirements_change": "изменил требования к документам",
}

var bmStatusTitle = map[string]string{"uploaded": "Загружен", "review": "На проверке", "accepted": "Принят", "needs_fix": "Нужно исправить", "rejected": "Отклонён",
	"not_started": "не начат", "collecting": "собирается", "ready": "готов", "archived": "в архиве", "active": "активен"}

type bmNote struct{ ID, Who, Text, At string }

type bmDocRec struct {
	ExtID, Title, Category, Path, File, Mime, By, At, ClientID, ClientName, Status, StatusNote, Issued, Expires string
	Notes                                                                                                       []bmNote
}

// Строки таблицы из CSV или JSON (массив, {"rows":[…]}, {"documents":[…]} и т. п.). Ключи — в нижнем регистре.
func readBMRows(data []byte) ([]map[string]string, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	t := bytes.TrimSpace(data)
	out := []map[string]string{}
	if len(t) > 0 && (t[0] == '[' || t[0] == '{') {
		dec := json.NewDecoder(bytes.NewReader(t))
		dec.UseNumber()
		var root any
		if err := dec.Decode(&root); err != nil {
			return nil, errors.New("файл похож на JSON, но прочитать его не получилось: " + err.Error())
		}
		if m, ok := root.(map[string]any); ok {
			for _, k := range []string{"documents", "document_audit", "rows", "data"} {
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
				switch v := v.(type) {
				case nil:
				case string:
					r[strings.ToLower(k)] = strings.TrimSpace(v)
				default:
					b, _ := json.Marshal(v)
					r[strings.ToLower(k)] = string(b)
				}
			}
			out = append(out, r)
		}
		return out, nil
	}
	rows, err := readTable("x.csv", data)
	if err != nil || len(rows) < 2 {
		return nil, errors.New("файл не прочитался: нужен CSV или JSON")
	}
	for _, row := range rows[1:] {
		r := map[string]string{}
		for i, h := range rows[0] {
			if i < len(row) {
				r[strings.ToLower(strings.TrimSpace(h))] = strings.TrimSpace(row[i])
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func nn(s string) string {
	if s == "null" || s == "NULL" {
		return ""
	}
	return s
}

// Время из Supabase (2026-08-06 22:35:31.123+00, 2026-08-06T22:35:31Z…) → местное «ГГГГ-ММ-ДД ЧЧ:ММ:СС».
func bmTS(v string) string {
	v = strings.TrimSpace(nn(v))
	for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-07", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999-07", "2006-01-02 15:04:05.999999999Z07:00"} {
		if t, err := time.Parse(l, v); err == nil {
			return t.In(time.Local).Format(tsLayout)
		}
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", v, time.Local); err == nil {
		return t.Format(tsLayout)
	}
	if d := dayOf(jstr(v)); d != "" {
		return d + " 00:00:00"
	}
	return ""
}

func parseBMDocs(rows []map[string]string) []bmDocRec {
	out := []bmDocRec{}
	for _, r := range rows {
		d := bmDocRec{ExtID: nn(r["id"]), Title: nn(r["title"]), Category: strings.ToLower(nn(r["category"])), Path: nn(r["storage_path"]),
			File: nn(r["filename"]), Mime: nn(r["mime_type"]), By: nn(r["uploaded_by_name"]), At: bmTS(r["created_at"]),
			ClientID: nn(r["client_id"]), ClientName: nn(r["client_name"]), Status: nn(r["doc_status"]), StatusNote: nn(r["status_comment"]),
			Issued: dayOf(jstr(nn(r["issued_at"]))), Expires: dayOf(jstr(nn(r["expires_at"])))}
		if d.ExtID == "" || d.Path == "" {
			continue
		}
		if d.Expires == "" {
			d.Expires = dayOf(jstr(nn(r["valid_until"])))
		}
		if d.File == "" {
			d.File = path.Base(d.Path)
		}
		if desc := nn(r["description"]); desc != "" {
			d.Title = strings.TrimSpace(d.Title + " — " + desc)
		}
		if d.Title == d.File {
			d.Title = ""
		}
		if d.At == "" {
			d.At = nowS()
		}
		var notes []struct{ ID, Author, Text, At string }
		if json.Unmarshal([]byte(r["notes"]), &notes) == nil {
			for _, n := range notes {
				if strings.TrimSpace(n.Text) != "" {
					d.Notes = append(d.Notes, bmNote{"n:" + n.ID, n.Author, n.Text, bmTS(n.At)})
				}
			}
		}
		// задачи по документу переносим комментариями, чтобы ничего не потерять
		var tasks []struct {
			ID, Text, Status string
			AssignedName     string `json:"assigned_name"`
			DueDate          string `json:"due_date"`
			CreatedAt        string `json:"created_at"`
			CreatedBy        string `json:"created_by"`
		}
		if json.Unmarshal([]byte(r["tasks"]), &tasks) == nil {
			for _, t := range tasks {
				st := "открыта"
				if t.Status == "done" {
					st = "закрыта"
				}
				text := "Задача (" + st + "): " + t.Text
				if t.AssignedName != "" {
					text += " · кому: " + t.AssignedName
				}
				if t.DueDate != "" {
					text += " · срок: " + fdRu(t.DueDate)
				}
				d.Notes = append(d.Notes, bmNote{"t:" + t.ID, t.CreatedBy, text, bmTS(t.CreatedAt)})
			}
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At }) // версии — по порядку загрузки
	return out
}

func (d *bmDocRec) slot() string {
	if s, ok := bmCatSlot[d.Category]; ok && d.Category != "other" {
		return s
	}
	if s := guessSlot(d.File + " " + d.Title); s != "" {
		return s
	}
	return "other"
}

func (d *bmDocRec) status() string {
	if d.Status != "uploaded" && validStatus(d.Status) {
		return d.Status
	}
	return ""
}

func (d *bmDocRec) ext() string {
	if e := safeExt(d.File); e != "" {
		return e
	}
	return safeExt(d.Path)
}

// Кто это в Qoldau: по номеру клиента через сделку, иначе по ФИО (если такой студент один).
func bmStudentMatcher() func(clientID, name string) int64 {
	byClient := map[string]int64{}
	rows, err := db.Query(`SELECT client_id, student_id FROM deals WHERE client_id<>'' AND student_id IS NOT NULL`)
	if err == nil {
		for rows.Next() {
			var c string
			var s int64
			rows.Scan(&c, &s)
			byClient[c] = s
		}
		rows.Close()
	}
	byName := studentsByName()
	return func(clientID, name string) int64 {
		if s := byClient[clientID]; clientID != "" && s != 0 {
			return s
		}
		if ids := byName[normName(name)]; name != "" && len(ids) == 1 {
			return ids[0]
		}
		return 0
	}
}

// ---------- файлы на флешке ----------

type srcFile struct {
	rel, path string
	size      int64
	zf        *zip.File
}

func (f *srcFile) open() (io.ReadCloser, error) {
	if f.zf != nil {
		return f.zf.Open()
	}
	return os.Open(f.path)
}

type srcIndex struct {
	files map[string]*srcFile // путь внутри папки, в нижнем регистре, через /
	base  map[string][]*srcFile
	zr    *zip.ReadCloser
}

func (ix *srcIndex) add(rel string, size int64, p string, zf *zip.File) {
	k := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(rel), "/"))
	f := &srcFile{rel: k, path: p, size: size, zf: zf}
	ix.files[k] = f
	ix.base[path.Base(k)] = append(ix.base[path.Base(k)], f)
}

func (ix *srcIndex) close() {
	if ix != nil && ix.zr != nil {
		ix.zr.Close()
	}
}

// Папка или ZIP-архив с файлами хранилища. Только чтение: на флешку ничего не пишется.
func openSource(p string) (*srcIndex, error) {
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if !filepath.IsAbs(p) {
		return nil, errors.New("укажи полный путь к папке или ZIP-архиву на этом компьютере, например E:\\documents")
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, errors.New("не нашёл папку или архив: " + p)
	}
	ix := &srcIndex{files: map[string]*srcFile{}, base: map[string][]*srcFile{}}
	if !st.IsDir() {
		if strings.ToLower(filepath.Ext(p)) != ".zip" {
			return nil, errors.New("укажи папку с файлами или ZIP-архив")
		}
		zr, err := zip.OpenReader(p)
		if err != nil {
			return nil, errors.New("ZIP-архив не открылся: " + err.Error())
		}
		ix.zr = zr
		for _, f := range zr.File {
			if !f.FileInfo().IsDir() {
				ix.add(f.Name, int64(f.UncompressedSize64), "", f)
			}
		}
		return ix, nil
	}
	n := 0
	filepath.WalkDir(p, func(fp string, de fs.DirEntry, err error) error {
		if err != nil {
			if de != nil && de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if de.IsDir() {
			if name := de.Name(); name == "$RECYCLE.BIN" || name == "System Volume Information" {
				return filepath.SkipDir
			}
			return nil
		}
		if n++; n > 500000 {
			return filepath.SkipAll
		}
		info, err := de.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(p, fp)
		ix.add(rel, info.Size(), fp, nil)
		return nil
	})
	return ix, nil
}

// Файл по пути из Supabase Storage (например passport_intl/1f2e….pdf).
func (ix *srcIndex) find(sp string) *srcFile {
	k := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(sp), "/"))
	if f := ix.files[k]; f != nil {
		return f
	}
	if f := ix.files["documents/"+k]; f != nil {
		return f
	}
	c := ix.base[path.Base(k)]
	for _, f := range c {
		if strings.HasSuffix(f.rel, "/"+k) {
			return f
		}
	}
	if len(c) == 1 { // имена файлов в хранилище уникальные (случайный номер)
		return c[0]
	}
	return nil
}

// Записывает файл в хранилище Qoldau сразу зашифрованным. Возвращает размер и отпечаток содержимого.
func writeEncrypted(full string, r io.Reader) (int64, string, error) {
	os.MkdirAll(filepath.Dir(full), 0o755)
	f, err := os.Create(full)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	var size int64
	ew, err := newEncWriter(f)
	if err == nil {
		size, err = io.Copy(ew, io.TeeReader(io.LimitReader(r, maxUpload+1), h))
		if cerr := ew.Close(); err == nil {
			err = cerr
		}
	}
	f.Close()
	if err == nil && size > maxUpload {
		err = errors.New("файл больше 1 ГБ")
	}
	if err != nil {
		os.Remove(full)
		return 0, "", err
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

// ---------- обработчик ----------

type docImportReport struct {
	Total      int            `json:"total"`
	New        int            `json:"new"`
	Already    int            `json:"already"`
	Matched    int            `json:"matched"`
	NoStudent  int            `json:"no_student"`
	NoFile     int            `json:"no_file"`
	Unviewable int            `json:"unviewable"`
	Notes      int            `json:"notes"`
	AuditRows  int            `json:"audit_rows"`
	FilesSeen  int            `json:"files_seen"`
	BySlot     map[string]int `json:"by_slot"`
	Unmatched  []string       `json:"unmatched"`
	Missing    []string       `json:"missing"`
	Imported   int            `json:"imported"`
	Dups       int            `json:"dups"`
	Left       int            `json:"left"`
	LogAdded   int            `json:"log_added"`
	Done       bool           `json:"done"`
}

type docPlan struct {
	rec  bmDocRec
	sid  int64
	slot string
	src  *srcFile
}

// POST /api/doclib/import (multipart): file — выгрузка documents, audit — выгрузка document_audit (необязательно),
// dir — папка или ZIP с файлами на этом компьютере, commit=1 — перенести.
func hDocLibImport(w http.ResponseWriter, r *http.Request, u *User) {
	if !roomFor(w, r.ContentLength) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		fail(w, 400, "Файл не получен (не больше 64 МБ)")
		return
	}
	read := func(field string) ([]byte, error) {
		f, _, err := r.FormFile(field)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(f)
	}
	data, err := read("file")
	if err != nil {
		fail(w, 400, "Выбери файл с выгрузкой таблицы documents (CSV или JSON)")
		return
	}
	rows, err := readBMRows(data)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	recs := parseBMDocs(rows)
	if len(recs) == 0 {
		fail(w, 400, "В файле нет документов. Нужна выгрузка таблицы documents из Supabase: CSV или JSON с колонками id, storage_path, filename, category")
		return
	}
	var audit []map[string]string
	if b, err := read("audit"); err == nil {
		if audit, err = readBMRows(b); err != nil {
			fail(w, 400, "Журнал: "+err.Error())
			return
		}
	}
	var ix *srcIndex
	if dir := strings.TrimSpace(r.FormValue("dir")); dir != "" {
		if ix, err = openSource(dir); err != nil {
			fail(w, 400, err.Error())
			return
		}
		defer ix.close()
	}

	existing := map[string]int64{} // id в Бугмашине → документ в Qoldau
	er, err := db.Query(`SELECT ext_id,id FROM docs WHERE ext_id<>''`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for er.Next() {
		var e string
		var id int64
		er.Scan(&e, &id)
		existing[e] = id
	}
	er.Close()
	// записи, которые уже пропущены как повтор или пустой файл: при следующем запуске их не читаем заново
	skipped := map[string]bool{}
	if sr, err := db.Query(`SELECT ext_id FROM doc_log WHERE ext_id LIKE 'skip:%'`); err == nil {
		for sr.Next() {
			var e string
			sr.Scan(&e)
			skipped[strings.TrimPrefix(e, "skip:")] = true
		}
		sr.Close()
	}

	match := bmStudentMatcher()
	rep := &docImportReport{Total: len(recs), AuditRows: len(audit), BySlot: map[string]int{}, Unmatched: []string{}, Missing: []string{}}
	if ix != nil {
		rep.FilesSeen = len(ix.files)
	}
	seenName := map[string]bool{}
	var plan []docPlan
	for _, rec := range recs {
		if existing[rec.ExtID] != 0 || skipped[rec.ExtID] {
			rep.Already++
			continue
		}
		p := docPlan{rec: rec, sid: match(rec.ClientID, rec.ClientName), slot: rec.slot()}
		if ix != nil {
			if p.src = ix.find(rec.Path); p.src == nil {
				rep.NoFile++
				if len(rep.Missing) < 30 {
					rep.Missing = append(rep.Missing, rec.Path+" ("+orDash(rec.ClientName)+", "+rec.File+")")
				}
				continue
			}
		}
		if p.sid != 0 {
			rep.Matched++
		} else {
			rep.NoStudent++
			if k := normName(rec.ClientName); !seenName[k] && len(rep.Unmatched) < 30 {
				seenName[k] = true
				rep.Unmatched = append(rep.Unmatched, orDash(rec.ClientName))
			}
		}
		if !allowedExt[rec.ext()] {
			rep.Unviewable++
		}
		rep.New++
		rep.BySlot[slotTitle(p.slot)]++
		rep.Notes += len(rec.Notes)
		plan = append(plan, p)
	}
	if r.FormValue("commit") != "1" {
		writeJSON(w, rep)
		return
	}
	if ix == nil {
		fail(w, 400, "Укажи папку или ZIP-архив с файлами хранилища на этом компьютере (например, на флешке)")
		return
	}
	if fileKey == nil {
		fail(w, 500, "Документы сейчас не сохраняются: "+keyErr)
		return
	}

	// партия: не больше 300 файлов или 2 ГБ за раз
	var batch []docPlan
	var bytesN int64
	for _, p := range plan {
		if len(batch) >= docImportMaxFiles || len(batch) > 0 && bytesN+p.src.size > docImportMaxBytes {
			break
		}
		batch = append(batch, p)
		bytesN += p.src.size
	}
	rep.Left = len(plan) - len(batch)

	var written []string
	cleanup := func() {
		for _, f := range written {
			os.Remove(f)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	stop := func(msg string, err error) {
		cleanup()
		fail(w, 500, "Перенос остановлен, ничего не записано: "+msg+": "+err.Error())
	}
	type key struct {
		sid  int64
		slot string
	}
	touched := map[key]bool{}
	perStudent := map[int64]int{}
	for _, p := range batch {
		rc, err := p.src.open()
		if err != nil {
			stop(p.rec.Path, err)
			return
		}
		rb := make([]byte, 6)
		rand.Read(rb)
		rel := filepath.Join(docDir(p.sid), p.slot+"_bm_"+hex.EncodeToString(rb)+p.rec.ext())
		full := filepath.Join(filesDir, rel)
		size, sha, err := writeEncrypted(full, rc)
		rc.Close()
		if err != nil {
			stop(p.rec.Path, err)
			return
		}
		written = append(written, full)
		var dupID int64
		tx.QueryRow(`SELECT id FROM docs WHERE sha=? AND student_id=? LIMIT 1`, sha, p.sid).Scan(&dupID)
		if size == 0 || dupID != 0 { // пустой файл или точно такой же уже есть у этого студента
			os.Remove(full)
			written = written[:len(written)-1]
			rep.Dups++
			why := "этот же файл был загружен ещё раз (" + p.rec.File + "), второй раз не перенесён"
			if size == 0 {
				why = "файл пустой (" + p.rec.File + "), не перенесён"
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO doc_log(doc_id,student_id,user_id,who,action,detail,at,ext_id) VALUES(?,?,?,?,'bm',?,?,?)`,
				dupID, p.sid, u.ID, u.Name, why, nowS(), "skip:"+p.rec.ExtID); err != nil {
				stop(p.rec.Path, err)
				return
			}
			continue
		}
		mt := p.rec.Mime
		if mt == "" {
			mt = mime.TypeByExtension(p.rec.ext())
		}
		if mt == "" {
			mt = "application/octet-stream"
		}
		ver := 1
		var appID int64 // приглашение и JW202 — к выбранной заявке в вуз (apps.go)
		if p.sid != 0 && appSlot(p.slot) {
			tx.QueryRow(`SELECT id FROM applications WHERE student_id=? AND chosen=1`, p.sid).Scan(&appID)
		}
		if p.sid != 0 {
			tx.QueryRow(`SELECT COALESCE(MAX(version),0)+1 FROM docs WHERE student_id=? AND slot=? AND app_id=?`, p.sid, p.slot, appID).Scan(&ver)
		}
		by := p.rec.By
		if by == "" {
			by = "неизвестно"
		}
		res, err := tx.Exec(`INSERT INTO docs(student_id,slot,version,orig_name,path,size,mime,uploaded_by,uploaded_at,enc,status,status_note,issued_at,expires_at,title,ext_id,sha,src_by,app_id)
			VALUES(?,?,?,?,?,?,?,?,?,1,?,?,?,?,?,?,?,?,?)`,
			p.sid, p.slot, ver, trunc(p.rec.File, 200), filepath.ToSlash(rel), size, mt, u.ID, p.rec.At,
			p.rec.status(), trunc(p.rec.StatusNote, 1000), p.rec.Issued, p.rec.Expires, trunc(p.rec.Title, 200), p.rec.ExtID, sha, trunc(by, 100), appID)
		if err != nil {
			stop(p.rec.Path, err)
			return
		}
		id, _ := res.LastInsertId()
		existing[p.rec.ExtID] = id
		for _, n := range p.rec.Notes {
			at := n.At
			if at == "" {
				at = p.rec.At
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO doc_log(doc_id,student_id,user_id,who,action,detail,at,ext_id) VALUES(?,?,0,?,'note',?,?,?)`,
				id, p.sid, trunc(n.Who, 100), trunc(n.Text, 2000), at, p.rec.ExtID+":"+n.ID); err != nil {
				stop("комментарии", err)
				return
			}
		}
		if p.sid != 0 {
			touched[key{p.sid, p.slot}] = true
			perStudent[p.sid]++
		}
		rep.Imported++
	}
	// версии по порядку загрузки: документ из Бугмашины мог быть старше уже загруженного в Qoldau
	for k := range touched {
		if err := renumberVersions(tx, k.sid, k.slot); err != nil {
			stop("версии", err)
			return
		}
	}
	for sid, n := range perStudent {
		if err := historyTx(tx, sid, u.ID, fmt.Sprintf("Из Бугмашины перенесено документов: %d", n)); err != nil {
			stop("история", err)
			return
		}
	}
	if err := importBMAudit(tx, audit, existing, rep); err != nil {
		stop("журнал", err)
		return
	}
	if err := tx.Commit(); err != nil {
		cleanup()
		fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
		return
	}
	rep.Done = true
	writeJSON(w, rep)
}

// renumberVersions: версии по порядку загрузки — отдельно у каждой заявки в вуз (приглашение и JW202).
func renumberVersions(tx *sql.Tx, sid int64, slot string) error {
	rows, err := tx.Query(`SELECT id,app_id FROM docs WHERE student_id=? AND slot=? ORDER BY uploaded_at, id`, sid, slot)
	if err != nil {
		return err
	}
	type row struct{ id, app int64 }
	var list []row
	for rows.Next() {
		var x row
		rows.Scan(&x.id, &x.app)
		list = append(list, x)
	}
	rows.Close()
	next := map[int64]int{}
	for _, x := range list {
		next[x.app]++
		if _, err := tx.Exec(`UPDATE docs SET version=? WHERE id=?`, next[x.app], x.id); err != nil {
			return err
		}
	}
	return nil
}

// Журнал действий Бугмашины → журнал документа. Строки по документам, которых ещё нет в Qoldau,
// пропускаются: они перенесутся при следующем запуске, когда найдутся файлы.
// Заодно у принятых / отклонённых документов появляется «кто проверил».
func importBMAudit(tx *sql.Tx, audit []map[string]string, docs map[string]int64, rep *docImportReport) error {
	type last struct{ who, at, to string }
	lastStatus := map[int64]last{}
	for _, a := range audit {
		id, ok := docs[nn(a["document_id"])]
		if !ok || nn(a["id"]) == "" {
			continue
		}
		act, who, at := nn(a["action"]), nn(a["actor_name"]), bmTS(a["created_at"])
		if at == "" {
			continue
		}
		label := bmAuditLabel[act]
		if label == "" {
			label = act
		}
		var meta map[string]any
		json.Unmarshal([]byte(a["metadata"]), &meta)
		if act == "doc_status" {
			if to, _ := meta["to"].(string); to != "" && at > lastStatus[id].at {
				lastStatus[id] = last{who, at, to}
			}
		}
		var sid int64
		tx.QueryRow(`SELECT student_id FROM docs WHERE id=?`, id).Scan(&sid)
		res, err := tx.Exec(`INSERT OR IGNORE INTO doc_log(doc_id,student_id,user_id,who,action,detail,at,ext_id) VALUES(?,?,0,?,'bm',?,?,?)`,
			id, sid, trunc(who, 100), trunc(label+bmMetaText(meta), 2000), at, "a:"+nn(a["id"]))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			rep.LogAdded++
		}
	}
	for id, l := range lastStatus {
		if _, err := tx.Exec(`UPDATE docs SET checked_name=?,checked_at=? WHERE id=? AND checked_name='' AND status=? AND status IN ('accepted','needs_fix','rejected')`,
			trunc(l.who, 100), l.at, id, l.to); err != nil {
			return err
		}
	}
	return nil
}

// Подробности действия по-русски: «Загружен → Принят», «текст комментария» и т. п.
func bmMetaText(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	val := func(k string) string {
		v, ok := m[k]
		if !ok || v == nil {
			return ""
		}
		s, ok := v.(string)
		if !ok {
			b, _ := json.Marshal(v)
			s = string(b)
		}
		if t := bmStatusTitle[s]; t != "" {
			return t
		}
		if t := bmCatTitle[s]; t != "" {
			return t
		}
		return s
	}
	var parts []string
	if f, t := val("from"), val("to"); f != "" || t != "" {
		parts = append(parts, orDash(f)+" → "+orDash(t))
	}
	for _, k := range []string{"comment", "text", "title", "pack", "status", "assigned", "due", "issued_at", "expires_at", "valid_until", "client_name"} {
		if v := val(k); v != "" {
			parts = append(parts, v)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return ": " + strings.Join(parts, " · ")
}
