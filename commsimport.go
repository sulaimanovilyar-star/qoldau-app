package main

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Перенос задач, ленты и сообщений из Бугмашины. В Бугмашине они лежат не в app_state, а в отдельных
// таблицах Supabase: direct_messages (сообщения и задачи), feed_posts, feed_comments, feed_likes,
// а имена людей — в user_profiles. Директор выгружает эти таблицы (CSV или JSON) и загружает их
// сюда одним разом. Сначала предпросмотр без записи, «Перенести» (commit=1) пишет всё одной
// транзакцией. Повторный перенос не создаёт дублей: у каждой записи хранится её номер в Бугмашине.
// Людей ищем среди учёток Qoldau по ФИО (или по логину = началу почты); кого не нашли — запись
// всё равно переносится с именем из Бугмашины, и её видит директор.
// Файлы из сообщений и ленты лежат в хранилище Supabase (папки feed-media и message-files). Если указать
// папку или ZIP с выгрузкой хранилища на этом компьютере, они прикрепляются к записи и сообщению зашифрованными,
// как обычные вложения (и к уже перенесённым раньше — тогда пометка в тексте убирается). Что не нашлось —
// остаётся пометкой в тексте. К задачам файлы не прикрепляются: у задач нет вложений, остаётся пометка.

type bmRec map[string]string

// bmReadTable читает выгрузку одной таблицы: JSON (массив строк или {rows:[…]}) или CSV с заголовком.
func bmReadTable(data []byte) ([]bmRec, error) {
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	out := []bmRec{}
	if len(data) == 0 {
		return out, nil
	}
	if data[0] == '[' || data[0] == '{' {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		var root any
		if err := d.Decode(&root); err != nil {
			return nil, fmt.Errorf("файл похож на JSON, но прочитать его не получилось: %v", err)
		}
		if m, ok := root.(map[string]any); ok {
			for _, k := range []string{"rows", "data"} {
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
			r := bmRec{}
			for k, v := range o {
				switch t := v.(type) {
				case nil:
				case string:
					r[strings.ToLower(k)] = t
				case json.Number:
					r[strings.ToLower(k)] = t.String()
				case bool:
					r[strings.ToLower(k)] = fmt.Sprint(t)
				default:
					b, _ := json.Marshal(t)
					r[strings.ToLower(k)] = string(b)
				}
			}
			out = append(out, r)
		}
		return out, nil
	}
	rd := csv.NewReader(bytes.NewReader(data))
	rd.FieldsPerRecord, rd.LazyQuotes = -1, true
	if first := strings.SplitN(string(data), "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		rd.Comma = ';'
	}
	rows, err := rd.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV не прочитался: %v", err)
	}
	if len(rows) < 1 {
		return out, nil
	}
	for _, row := range rows[1:] {
		r := bmRec{}
		for i, h := range rows[0] {
			if i < len(row) {
				v := strings.TrimSpace(row[i])
				if v != "" && !strings.EqualFold(v, "null") {
					r[strings.ToLower(strings.TrimSpace(h))] = v
				}
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// tableKind угадывает таблицу Бугмашины по столбцам.
func tableKind(recs []bmRec) string {
	if len(recs) == 0 {
		return ""
	}
	has := func(k string) bool {
		for _, r := range recs[:min(len(recs), 20)] {
			if _, ok := r[k]; ok {
				return true
			}
		}
		return false
	}
	switch {
	case has("sender_id") && has("recipient_id"):
		return "dm"
	case has("post_id") && has("user_id") && !has("body"):
		return "likes"
	case has("post_id") && has("body"):
		return "comments"
	case has("author_id") && (has("body") || has("media")):
		return "posts"
	case has("full_name") || has("email"):
		return "profiles"
	}
	return ""
}

var tableTitles = map[string]string{"dm": "сообщения и задачи (direct_messages)", "posts": "записи ленты (feed_posts)", "comments": "комментарии ленты (feed_comments)",
	"likes": "отметки «нравится» (feed_likes)", "profiles": "сотрудники (user_profiles)"}

// bmTime: время из Supabase («2026-07-18 19:16:45.123+00», ISO) → местное «2006-01-02 15:04:05».
func bmTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, l := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999Z07", "2006-01-02 15:04:05Z07", "2006-01-02T15:04:05.999999999Z07", "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02"} {
		if t, err := time.Parse(l, s); err == nil {
			return t.In(time.Local).Format(tsLayout)
		}
	}
	return ""
}

// uuidList: «{a,b}» (массив Postgres) или «["a","b"]» (JSON).
func uuidList(s string) []string {
	s = strings.Trim(strings.TrimSpace(s), "{}[]")
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		p = strings.Trim(strings.TrimSpace(p), `"`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// bmFile — файл из столбца media (лента) или attachments (сообщения) Бугмашины.
type bmFile struct{ Name, Path string }

func bmFileList(js string) []bmFile {
	var l []map[string]any
	if json.Unmarshal([]byte(js), &l) != nil {
		return nil
	}
	out := []bmFile{}
	for _, f := range l {
		name, _ := f["name"].(string)
		p, _ := f["path"].(string)
		out = append(out, bmFile{strings.TrimSpace(name), strings.TrimPrefix(strings.TrimSpace(p), "/")})
	}
	return out
}

// missingNote: пометка о файлах, которые остались в Бугмашине.
func missingNote(l []bmFile) string {
	if len(l) == 0 {
		return ""
	}
	names := []string{}
	for _, f := range l {
		if f.Name != "" {
			names = append(names, f.Name)
		}
	}
	if len(names) == 0 {
		return fmt.Sprintf("[файлов в Бугмашине: %d, не перенесены]", len(l))
	}
	return "[файл не перенесён: " + strings.Join(names, ", ") + "]"
}

// fileNote: пометка обо всех файлах записи (когда папки с файлами нет).
func fileNote(js string) (string, int) {
	l := bmFileList(js)
	return missingNote(l), len(l)
}

func withNote(body, note string) string {
	if note == "" {
		return body
	}
	if body == "" {
		return note
	}
	return body + "\n" + note
}

type commsRep struct {
	Files       []string `json:"files"`
	Tasks       int      `json:"tasks"`
	TasksNew    int      `json:"tasks_new"`
	TasksOpen   int      `json:"tasks_open"`
	Msgs        int      `json:"msgs"`
	MsgsNew     int      `json:"msgs_new"`
	Posts       int      `json:"posts"`
	PostsNew    int      `json:"posts_new"`
	Comments    int      `json:"comments"`
	CommNew     int      `json:"comments_new"`
	Likes       int      `json:"likes"`
	FilesLeft   int      `json:"files_left"`     // файлов осталось в Бугмашине (не нашлись в папке или папка не указана)
	DirFiles    int      `json:"dir_files"`      // файлов в указанной папке или архиве
	FilesFound  int      `json:"files_found"`    // нашлись и будут прикреплены
	FilesDone   int      `json:"files_attached"` // прикреплено при этом переносе
	FilesBefore int      `json:"files_already"`  // уже прикреплены раньше
	Matched     []string `json:"matched"`        // «имя в Бугмашине → учётка Qoldau»
	Unmatched   []string `json:"unmatched"`
	NoProfiles  bool     `json:"no_profiles"`
	StudentsHit int      `json:"students_linked"`
	Done        bool     `json:"done"`
}

// POST /api/comms/import (multipart: один или несколько файлов «file», commit=1 — записать)
func hCommsImport(w http.ResponseWriter, r *http.Request, u *User) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		fail(w, 400, "Файлы не получены (вместе не больше 128 МБ)")
		return
	}
	tables := map[string][]bmRec{}
	rep := commsRep{Files: []string{}, Matched: []string{}, Unmatched: []string{}}
	for _, fh := range r.MultipartForm.File["file"] {
		f, err := fh.Open()
		if err != nil {
			fail(w, 400, "Файл "+fh.Filename+" не открылся")
			return
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			fail(w, 400, "Файл "+fh.Filename+" не прочитался")
			return
		}
		recs, err := bmReadTable(data)
		if err != nil {
			fail(w, 400, fh.Filename+": "+err.Error())
			return
		}
		k := tableKind(recs)
		if k == "" {
			rep.Files = append(rep.Files, fh.Filename+": не узнал таблицу, пропущен")
			continue
		}
		tables[k] = append(tables[k], recs...)
		rep.Files = append(rep.Files, fmt.Sprintf("%s: %s, строк %d", fh.Filename, tableTitles[k], len(recs)))
	}
	if len(tables["dm"])+len(tables["posts"])+len(tables["comments"])+len(tables["likes"]) == 0 {
		fail(w, 400, "В файлах нет ни сообщений, ни задач, ни записей ленты. Нужны выгрузки таблиц direct_messages, feed_posts, feed_comments, feed_likes и user_profiles из Supabase (CSV или JSON)")
		return
	}
	rep.NoProfiles = len(tables["profiles"]) == 0

	// файлы: папка или ZIP с выгрузкой хранилища Бугмашины (feed-media, message-files). Только чтение.
	var ix *srcIndex
	if dir := strings.TrimSpace(r.FormValue("dir")); dir != "" {
		var err error
		if ix, err = openSource(dir); err != nil {
			fail(w, 400, err.Error())
			return
		}
		defer ix.close()
		if fileKey == nil {
			fail(w, 500, "Файлы сейчас не сохраняются: "+keyErr)
			return
		}
		rep.DirFiles = len(ix.files)
	}
	attached := map[string]bool{} // файлы Бугмашины, которые уже прикреплены (или будут при этом переносе)
	if rows, err := db.Query(`SELECT ext_id FROM attachments WHERE ext_id<>''`); err == nil {
		for rows.Next() {
			var e string
			rows.Scan(&e)
			attached[e] = true
		}
		rows.Close()
	}
	type attPlan struct {
		f   bmFile
		src *srcFile
		ext string
		key string
	}
	// split делит файлы записи: add — нашлись в папке и прикрепляются; missing — остаются пометкой;
	// prev — какие файлы стояли в пометке до этого переноса (всё, кроме прикреплённых раньше).
	split := func(bucket, js string) (add []attPlan, missing, prev []bmFile) {
		for _, f := range bmFileList(js) {
			key := "bm:" + bucket + "/" + f.Path
			if f.Path != "" && attached[key] {
				rep.FilesBefore++
				continue
			}
			prev = append(prev, f)
			var src *srcFile
			if ix != nil && f.Path != "" {
				if src = ix.find(bucket + "/" + f.Path); src == nil {
					src = ix.find(f.Path)
				}
			}
			ext := safeExt(f.Name)
			if !allowedExt[ext] {
				ext = safeExt(f.Path)
			}
			if src == nil || !allowedExt[ext] || src.size <= 0 || src.size > maxAttach {
				missing = append(missing, f)
				continue
			}
			attached[key] = true
			add = append(add, attPlan{f, src, ext, key})
		}
		rep.FilesLeft += len(missing)
		rep.FilesFound += len(add)
		return
	}

	// люди: uuid Бугмашины → имя → учётка Qoldau (только однозначное совпадение)
	names := map[string]string{}
	logins := map[string]string{}
	for _, p := range tables["profiles"] {
		if p["id"] == "" {
			continue
		}
		n := strings.TrimSpace(p["full_name"])
		if n == "" {
			n = strings.SplitN(p["email"], "@", 2)[0]
		}
		names[p["id"]] = n
		logins[p["id"]] = strings.ToLower(strings.SplitN(p["email"], "@", 2)[0])
	}
	for _, x := range append(tables["posts"], tables["comments"]...) { // в ленте имя автора записано прямо в строке
		if names[x["author_id"]] == "" && strings.TrimSpace(x["author_name"]) != "" {
			names[x["author_id"]] = strings.TrimSpace(x["author_name"])
		}
	}
	byName, byLogin, dupName := map[string]int64{}, map[string]int64{}, map[string]bool{}
	if rows, err := db.Query(`SELECT id,name,login FROM users WHERE deleted=0 AND role<>'pending'`); err == nil {
		for rows.Next() {
			var id int64
			var n, l string
			rows.Scan(&id, &n, &l)
			k := normName(n)
			if _, ok := byName[k]; ok {
				dupName[k] = true
			}
			byName[k] = id
			byLogin[strings.ToLower(l)] = id
		}
		rows.Close()
	}
	lb := labels()
	people := map[string]*int64{}
	seenPerson := map[string]bool{}
	person := func(uuid string) (*int64, string) {
		if uuid == "" {
			return nil, ""
		}
		name := names[uuid]
		if p, ok := people[uuid]; ok {
			return p, name
		}
		var id *int64
		if v, ok := byName[normName(name)]; ok && name != "" && !dupName[normName(name)] {
			id = &v
		} else if v, ok := byLogin[logins[uuid]]; ok && logins[uuid] != "" {
			id = &v
		}
		people[uuid] = id
		shown := name
		if shown == "" {
			shown = "сотрудник Бугмашины " + uuid[:min(8, len(uuid))]
		}
		if !seenPerson[uuid] {
			seenPerson[uuid] = true
			if id != nil {
				rep.Matched = append(rep.Matched, shown+" → "+lb[*id])
			} else {
				rep.Unmatched = append(rep.Unmatched, shown)
			}
		}
		return id, name
	}
	nameOr := func(name, uuid string) string {
		if name != "" {
			return trunc(name, 200)
		}
		if uuid == "" {
			return ""
		}
		return "сотрудник Бугмашины"
	}
	idV := func(p *int64) any {
		if p == nil {
			return nil
		}
		return *p
	}

	have := func(table string) map[string]int64 {
		m := map[string]int64{}
		rows, err := db.Query(`SELECT ext_id,id FROM ` + table + ` WHERE ext_id<>''`)
		if err != nil {
			return m
		}
		for rows.Next() {
			var e string
			var id int64
			rows.Scan(&e, &id)
			m[e] = id
		}
		rows.Close()
		return m
	}
	havePosts, haveComments, haveMsgs, haveTasks := have("feed_posts"), have("feed_comments"), have("messages"), have("tasks")
	stuByName := studentsByName()
	commit := r.FormValue("commit") == "1"
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	bad := func(err error) bool {
		if err != nil {
			fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
			return true
		}
		return false
	}
	imported := nowS()
	// Файлы пишутся на диск до конца транзакции: если перенос не удался, они удаляются.
	written, committed := []string{}, false
	defer func() {
		if !committed {
			for _, p := range written {
				os.Remove(p)
			}
		}
	}()
	attach := func(kind string, owner int64, l []attPlan) error {
		for _, a := range l {
			rc, err := a.src.open()
			if err != nil {
				return fmt.Errorf("файл %s не открылся: %v", a.f.Name, err)
			}
			rb := make([]byte, 8)
			rand.Read(rb)
			rel := filepath.Join("chat", now().Format("2006-01"), hex.EncodeToString(rb)+a.ext)
			full := filepath.Join(filesDir, rel)
			size, _, err := writeEncrypted(full, rc)
			rc.Close()
			if err != nil {
				return fmt.Errorf("файл %s не записался: %v", a.f.Name, err)
			}
			written = append(written, full)
			name := a.f.Name
			if name == "" {
				name = path.Base(a.f.Path)
			}
			if _, err := tx.Exec(`INSERT INTO attachments(owner_kind,owner_id,orig_name,path,size,mime,uploaded_by,uploaded_at,ext_id) VALUES(?,?,?,?,?,?,?,?,?)`,
				kind, owner, trunc(name, 200), filepath.ToSlash(rel), size, mime.TypeByExtension(a.ext), u.ID, imported, a.key); err != nil {
				return err
			}
			rep.FilesDone++
		}
		return nil
	}
	// relabel: у записи, перенесённой раньше, убрать из текста пометку о файлах, которые теперь прикреплены.
	// Текст меняется, только если его не правили после переноса.
	relabel := func(table string, id int64, body string, missing, prev []bmFile) error {
		_, err := tx.Exec(`UPDATE `+table+` SET body=? WHERE id=? AND body=?`,
			trunc(withNote(body, missingNote(missing)), 6000), id, trunc(withNote(body, missingNote(prev)), 6000))
		return err
	}
	byCreated := func(l []bmRec) {
		sort.SliceStable(l, func(i, j int) bool { return bmTime(l[i]["created_at"]) < bmTime(l[j]["created_at"]) })
	}

	// --- лента: записи (по времени, чтобы репост находил исходную запись) ---
	posts := tables["posts"]
	byCreated(posts)
	for _, p := range posts {
		ext := p["id"]
		if ext == "" {
			continue
		}
		rep.Posts++
		aid, aname := person(p["author_id"])
		add, missing, prev := split("feed-media", p["media"])
		note := missingNote(missing)
		ment := []int64{}
		for _, m := range uuidList(p["mentions"]) {
			if id, _ := person(m); id != nil {
				ment = append(ment, *id)
			}
		}
		if id, ok := havePosts[ext]; ok {
			if commit && id > 0 && len(add) > 0 {
				if bad(attach("post", id, add)) || bad(relabel("feed_posts", id, p["body"], missing, prev)) {
					return
				}
			}
			continue
		}
		rep.PostsNew++
		if !commit {
			havePosts[ext] = 0
			continue
		}
		var repost any
		if id, ok := havePosts[p["repost_of"]]; ok && id > 0 {
			repost = id
		}
		created := bmTime(p["created_at"])
		if created == "" {
			created = imported
		}
		res, err := tx.Exec(`INSERT INTO feed_posts(ext_id,kind,author_id,author_name,body,mentions,repost_of,created_at,imported_at) VALUES(?,'post',?,?,?,?,?,?,?) ON CONFLICT(ext_id) WHERE ext_id<>'' DO NOTHING`,
			ext, idV(aid), nameOr(aname, p["author_id"]), trunc(withNote(p["body"], note), 6000), idJSON(ment), repost, created, imported)
		if bad(err) {
			return
		}
		id, _ := res.LastInsertId()
		havePosts[ext] = id
		if n, _ := res.RowsAffected(); n == 1 && len(add) > 0 {
			if bad(attach("post", id, add)) {
				return
			}
		}
	}

	// --- лента: комментарии (родитель раньше ответа) ---
	comments := tables["comments"]
	byCreated(comments)
	for _, c := range comments {
		ext := c["id"]
		if ext == "" || strings.TrimSpace(c["body"]) == "" {
			continue
		}
		rep.Comments++
		aid, aname := person(c["author_id"])
		ment := []int64{}
		for _, m := range uuidList(c["mentions"]) {
			if id, _ := person(m); id != nil {
				ment = append(ment, *id)
			}
		}
		if _, ok := haveComments[ext]; ok {
			continue
		}
		pid, ok := havePosts[c["post_id"]]
		if !ok {
			continue // запись ленты не выгружена или удалена
		}
		rep.CommNew++
		if !commit {
			haveComments[ext] = 0
			continue
		}
		var parent any
		if id, ok := haveComments[c["parent_id"]]; ok && id > 0 {
			parent = id
		}
		created := bmTime(c["created_at"])
		if created == "" {
			created = imported
		}
		res, err := tx.Exec(`INSERT INTO feed_comments(ext_id,post_id,parent_id,author_id,author_name,body,mentions,created_at,imported_at) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(ext_id) WHERE ext_id<>'' DO NOTHING`,
			ext, pid, parent, idV(aid), nameOr(aname, c["author_id"]), trunc(c["body"], 3000), idJSON(ment), created, imported)
		if bad(err) {
			return
		}
		id, _ := res.LastInsertId()
		haveComments[ext] = id
	}

	// --- лента: «нравится» (только от тех, кого нашли в Qoldau) ---
	for _, l := range tables["likes"] {
		pid, ok := havePosts[l["post_id"]]
		uid, _ := person(l["user_id"])
		if !ok || uid == nil {
			continue
		}
		rep.Likes++
		if commit && pid > 0 {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO feed_likes(post_id,user_id) VALUES(?,?)`, pid, *uid); bad(err) {
				return
			}
		}
	}

	// --- сообщения и задачи ---
	for _, m := range tables["dm"] {
		ext := m["id"]
		if ext == "" {
			continue
		}
		sid, sname := person(m["sender_id"])
		rid, rname := person(m["recipient_id"])
		created := bmTime(m["created_at"])
		if created == "" {
			created = imported
		}
		st := m["task_status"]
		if m["priority"] == "task" && TaskStatusNames[st] != "" {
			rep.Tasks++
			if taskOpen(st) {
				rep.TasksOpen++
			}
			if _, ok := haveTasks[ext]; ok {
				continue
			}
			rep.TasksNew++
			// клиент из Бугмашины: если такой студент один в Qoldau — привязываем задачу к нему
			var stu any
			client := ""
			label := strings.TrimSpace(m["task_related_label"])
			switch m["task_related_type"] {
			case "client":
				client = label
				if ids := stuByName[normName(label)]; label != "" && len(ids) == 1 {
					stu = ids[0]
					rep.StudentsHit++
				}
			case "document":
				if label != "" {
					client = "Документ: " + label
				}
			}
			if !commit {
				continue
			}
			title := strings.TrimSpace(m["task_title"])
			if title == "" {
				title = strings.SplitN(strings.TrimSpace(m["body"]), "\n", 2)[0]
			}
			if title == "" {
				title = "Задача из Бугмашины"
			}
			imp := m["task_importance"]
			if TaskImportanceNames[imp] == "" {
				imp = "normal"
			}
			due := ""
			if t := bmTime(m["task_due_at"]); t != "" {
				due = t[:16]
			}
			seen := bmTime(m["acknowledged_at"])
			if seen == "" {
				seen = bmTime(m["read_at"])
			}
			note, nf := fileNote(m["attachments"])
			rep.FilesLeft += nf
			res, err := tx.Exec(`INSERT INTO tasks(ext_id,title,body,importance,status,author_id,author_name,assignee_id,assignee_name,student_id,client,due,seen_at,started_at,done_at,result,created_at,updated_at,imported_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(ext_id) WHERE ext_id<>'' DO NOTHING`,
				ext, trunc(title, 300), trunc(withNote(m["body"], note), 6000), imp, st, idV(sid), nameOr(sname, m["sender_id"]), idV(rid), nameOr(rname, m["recipient_id"]), stu, trunc(client, 300),
				due, seen, bmTime(m["task_started_at"]), bmTime(m["task_completed_at"]), trunc(m["task_result"], 3000), created, created, imported)
			if bad(err) {
				return
			}
			if id, _ := res.LastInsertId(); id > 0 {
				if _, err := tx.Exec(`INSERT INTO task_log(task_id,user_id,text,at) VALUES(?,?,?,?)`, id, u.ID, "Перенесено из Бугмашины (статус «"+TaskStatusNames[st]+"»)", imported); bad(err) {
					return
				}
			}
			continue
		}
		rep.Msgs++
		add, missing, prev := split("message-files", m["attachments"])
		note := missingNote(missing)
		if id, ok := haveMsgs[ext]; ok {
			if commit && id > 0 && len(add) > 0 {
				if bad(attach("msg", id, add)) || bad(relabel("messages", id, m["body"], missing, prev)) {
					return
				}
			}
			continue
		}
		rep.MsgsNew++
		if !commit {
			continue
		}
		important := m["priority"] == "critical" || m["priority"] == "task"
		read := bmTime(m["read_at"])
		res, err := tx.Exec(`INSERT INTO messages(ext_id,room,sender_id,sender_name,recipient_id,recipient_name,body,important,read_at,created_at,imported_at) VALUES(?,'dm',?,?,?,?,?,?,?,?,?) ON CONFLICT(ext_id) WHERE ext_id<>'' DO NOTHING`,
			ext, idV(sid), nameOr(sname, m["sender_id"]), idV(rid), nameOr(rname, m["recipient_id"]), trunc(withNote(m["body"], note), 6000), b2i(important), read, created, imported)
		if bad(err) {
			return
		}
		haveMsgs[ext] = 0
		if n, _ := res.RowsAffected(); n == 1 {
			id, _ := res.LastInsertId()
			haveMsgs[ext] = id
			if len(add) > 0 && bad(attach("msg", id, add)) {
				return
			}
		}
	}
	if commit {
		if err := tx.Commit(); err != nil {
			fail(w, 500, "Перенос не выполнен, ничего не записано: "+err.Error())
			return
		}
		committed = true
		rep.Done = true
	}
	sort.Strings(rep.Matched)
	sort.Strings(rep.Unmatched)
	writeJSON(w, rep)
}
