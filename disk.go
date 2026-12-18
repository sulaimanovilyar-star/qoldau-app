package main

// «Диск» — внутренний проводник Qoldau (шаг 1). Личные «Мои загрузки» сотрудника: папки и файлы
// на сервере, зашифрованы (crypt.go), как документы студентов. На компьютере сотрудника файлов нет.
// «Документы студентов» в проводнике показываются тем же, что и в карточке: список студентов
// (/api/students) и их документы (/api/students/{id}, просмотр /api/docs/{id}) — отдельного хранилища нет.
// Перехват «Скачать» и «Прикрепить файл» во встроенном браузере — отдельный шаг 2 (проба на месте).
//
// В сам компьютер проводник не лезет: только записи в таблице disk_nodes и зашифрованные файлы в data\files\disk.

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type diskNode struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"` // folder | file
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
	At   string `json:"at"`
}

// diskOwner: чьи «Мои загрузки» смотрим. Сотрудник — только свои; директор/админ — любого (?user=id).
func diskOwner(r *http.Request, u *User) int64 {
	if u.IsDirector() {
		if id, err := strconv.ParseInt(r.URL.Query().Get("user"), 10, 64); err == nil && id > 0 {
			return id
		}
	}
	return u.ID
}

// diskName: имя файла или папки без разделителей и управляющих знаков, не длиннее 120.
func diskName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 120 || strings.ContainsAny(s, `/\`) {
		return ""
	}
	for _, c := range s {
		if c < 0x20 {
			return ""
		}
	}
	return s
}

// diskFolderOf: владелец и существование папки (kind='folder'); folder=0 — корень владельца owner.
func diskFolderOK(owner, folder int64) bool {
	if folder == 0 {
		return true
	}
	var o int64
	var kind string
	if db.QueryRow(`SELECT owner_id,kind FROM disk_nodes WHERE id=?`, folder).Scan(&o, &kind) != nil {
		return false
	}
	return o == owner && kind == "folder"
}

// diskNodeFor: узел по id из адреса, если сотрудник вправе им распоряжаться (владелец или директор).
func diskNodeFor(w http.ResponseWriter, r *http.Request, u *User) (id, owner int64, kind, name, path string, ok bool) {
	id = pathID(r)
	if db.QueryRow(`SELECT owner_id,kind,name,path FROM disk_nodes WHERE id=?`, id).Scan(&owner, &kind, &name, &path) != nil {
		fail(w, 404, "Не найдено")
		return
	}
	if owner != u.ID && !u.IsDirector() {
		fail(w, 403, "Это чужая папка «Мои загрузки»")
		return
	}
	ok = true
	return
}

// GET /api/disk?user=&folder=  — содержимое папки «Мои загрузки».
func hDisk(w http.ResponseWriter, r *http.Request, u *User) {
	owner := diskOwner(r, u)
	folder, _ := strconv.ParseInt(r.URL.Query().Get("folder"), 10, 64)
	if !diskFolderOK(owner, folder) {
		fail(w, 404, "Папка не найдена")
		return
	}
	// папки раньше файлов, внутри — по имени
	rows, err := db.Query(`SELECT id,kind,name,size,mime,at FROM disk_nodes WHERE owner_id=? AND parent_id=? ORDER BY kind<>'folder', name COLLATE NOCASE`, owner, folder)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []diskNode{}
	for rows.Next() {
		var n diskNode
		rows.Scan(&n.ID, &n.Kind, &n.Name, &n.Size, &n.Mime, &n.At)
		out = append(out, n)
	}
	writeJSON(w, map[string]any{"folder": folder, "crumbs": diskCrumbs(owner, folder), "nodes": out})
}

// diskCrumbs: путь от корня до папки folder (для «хлебных крошек» в проводнике).
func diskCrumbs(owner, folder int64) []diskNode {
	var trail []diskNode
	for id := folder; id != 0; {
		var n diskNode
		var parent int64
		if db.QueryRow(`SELECT id,name,parent_id FROM disk_nodes WHERE id=? AND owner_id=?`, id, owner).Scan(&n.ID, &n.Name, &parent) != nil {
			break
		}
		n.Kind = "folder"
		trail = append([]diskNode{n}, trail...)
		id = parent
		if len(trail) > 50 {
			break
		}
	}
	return trail
}

// POST /api/disk/folder  {parent,name}
func hDiskFolder(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Parent int64
		Name   string
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	owner := u.ID
	if u.IsDirector() && in.Parent != 0 {
		db.QueryRow(`SELECT owner_id FROM disk_nodes WHERE id=?`, in.Parent).Scan(&owner)
	}
	name := diskName(in.Name)
	if name == "" {
		fail(w, 400, "Название папки: до 120 знаков, без «/» и «\\»")
		return
	}
	if !diskFolderOK(owner, in.Parent) {
		fail(w, 404, "Папка не найдена")
		return
	}
	res, err := db.Exec(`INSERT INTO disk_nodes(owner_id,parent_id,kind,name,path,size,mime,at) VALUES(?,?,'folder',?,'',0,'',?)`, owner, in.Parent, name, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeAudit(u.ID, clientIP(r).String(), "Диск: создал папку", nil, name, true)
	writeJSON(w, map[string]any{"ok": true, "id": id})
}

// PATCH /api/disk/{id}  {name}  — переименовать
func hDiskRename(w http.ResponseWriter, r *http.Request, u *User) {
	id, _, _, old, _, ok := diskNodeFor(w, r, u)
	if !ok {
		return
	}
	var in struct{ Name string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	name := diskName(in.Name)
	if name == "" {
		fail(w, 400, "Название: до 120 знаков, без «/» и «\\»")
		return
	}
	db.Exec(`UPDATE disk_nodes SET name=? WHERE id=?`, name, id)
	writeAudit(u.ID, clientIP(r).String(), "Диск: переименовал", nil, old+" → "+name, true)
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/disk/{id}/move  {parent}  — перенести в папку
func hDiskMove(w http.ResponseWriter, r *http.Request, u *User) {
	id, owner, _, name, _, ok := diskNodeFor(w, r, u)
	if !ok {
		return
	}
	var in struct{ Parent int64 }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.Parent == id {
		fail(w, 400, "Нельзя перенести папку в саму себя")
		return
	}
	if !diskFolderOK(owner, in.Parent) {
		fail(w, 404, "Папка не найдена")
		return
	}
	// папку нельзя переносить в собственную подпапку
	for p := in.Parent; p != 0; {
		if p == id {
			fail(w, 400, "Нельзя перенести папку внутрь себя")
			return
		}
		var np int64
		db.QueryRow(`SELECT parent_id FROM disk_nodes WHERE id=?`, p).Scan(&np)
		p = np
	}
	db.Exec(`UPDATE disk_nodes SET parent_id=? WHERE id=?`, in.Parent, id)
	writeAudit(u.ID, clientIP(r).String(), "Диск: перенёс", nil, name, true)
	writeJSON(w, map[string]any{"ok": true})
}

// DELETE /api/disk/{id}  — удалить (папку со всем содержимым)
func hDiskDelete(w http.ResponseWriter, r *http.Request, u *User) {
	id, _, kind, name, path, ok := diskNodeFor(w, r, u)
	if !ok {
		return
	}
	paths := []string{}
	if kind == "file" {
		if path != "" {
			paths = append(paths, path)
		}
	} else {
		paths = diskCollect(id) // все файлы внутри папки
	}
	diskDeleteTree(id)
	for _, p := range paths {
		os.Remove(filepath.Join(filesDir, filepath.FromSlash(p)))
	}
	writeAudit(u.ID, clientIP(r).String(), "Диск: удалил", nil, name, true)
	writeJSON(w, map[string]any{"ok": true})
}

// diskCollect: пути всех файлов внутри папки id (рекурсивно).
func diskCollect(id int64) []string {
	var paths []string
	var walk func(p int64)
	walk = func(p int64) {
		rows, err := db.Query(`SELECT id,kind,path FROM disk_nodes WHERE parent_id=?`, p)
		if err != nil {
			return
		}
		type row struct {
			id   int64
			kind string
			path string
		}
		var kids []row
		for rows.Next() {
			var x row
			rows.Scan(&x.id, &x.kind, &x.path)
			kids = append(kids, x)
		}
		rows.Close()
		for _, x := range kids {
			if x.kind == "file" {
				if x.path != "" {
					paths = append(paths, x.path)
				}
			} else {
				walk(x.id)
			}
		}
	}
	walk(id)
	return paths
}

// diskDeleteTree: удалить узел id и все его подпапки/файлы из базы.
func diskDeleteTree(id int64) {
	rows, err := db.Query(`SELECT id FROM disk_nodes WHERE parent_id=?`, id)
	if err == nil {
		var kids []int64
		for rows.Next() {
			var k int64
			rows.Scan(&k)
			kids = append(kids, k)
		}
		rows.Close()
		for _, k := range kids {
			diskDeleteTree(k)
		}
	}
	db.Exec(`DELETE FROM disk_nodes WHERE id=?`, id)
}

// diskUploadOpen: загрузка файла с компьютера в «Диск». Закрыта с 18.12.2026 (Iliyar: «здесь надо убрать функцию
// загрузить файл») — кнопка открывала окно Windows с папками компьютера, а доступа к папкам у сотрудников быть не
// должно. Файлы в «Мои загрузки» будут попадать из «Скачать» во встроенном браузере и WhatsApp (следующий шаг
// «Диска»). true — только в тестах «Диска», чтобы положить туда файл.
var diskUploadOpen = false

// POST /api/disk/upload  (multipart: folder, file) — загрузить файл в «Мои загрузки»
func hDiskUpload(w http.ResponseWriter, r *http.Request, u *User) {
	if !diskUploadOpen {
		fail(w, 403, "Загружать файлы с компьютера в «Диск» нельзя")
		return
	}
	if !roomFor(w, r.ContentLength) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		fail(w, 400, "Файл не получен")
		return
	}
	owner := u.ID
	var folder int64
	var savedID int64
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(w, 400, "Ошибка загрузки (файл больше 1 ГБ?)")
			return
		}
		if part.FormName() == "folder" {
			b, _ := io.ReadAll(io.LimitReader(part, 20))
			folder, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
			continue
		}
		if part.FormName() != "file" || part.FileName() == "" {
			continue
		}
		if u.IsDirector() && folder != 0 {
			db.QueryRow(`SELECT owner_id FROM disk_nodes WHERE id=?`, folder).Scan(&owner)
		}
		if !diskFolderOK(owner, folder) {
			fail(w, 404, "Папка не найдена")
			return
		}
		orig := filepath.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
		if !allowedExt[safeExt(orig)] {
			fail(w, 400, "Можно загружать PDF, фото (JPG, PNG) и видео (MP4).")
			return
		}
		if fileKey == nil {
			fail(w, 500, "Файлы сейчас не сохраняются: "+keyErr)
			return
		}
		rb := make([]byte, 6)
		rand.Read(rb)
		rel := filepath.Join("disk", strconv.FormatInt(owner, 10), now().Format("20060102-150405")+"_"+hex.EncodeToString(rb)+safeExt(orig))
		full := filepath.Join(filesDir, rel)
		os.MkdirAll(filepath.Dir(full), 0o755)
		f, err := os.Create(full)
		if err != nil {
			fail(w, 500, "Не удалось сохранить файл")
			return
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(part, head)
		head = head[:n]
		var size int64
		ew, err := newEncWriter(f)
		if err == nil {
			ew.Write(head)
			size, err = io.Copy(ew, part)
			if cerr := ew.Close(); err == nil {
				err = cerr
			}
		}
		f.Close()
		size += int64(n)
		if err != nil || size == 0 {
			os.Remove(full)
			fail(w, 400, "Загрузка прервалась или файл пустой")
			return
		}
		mt := mime.TypeByExtension(safeExt(orig))
		if mt == "" {
			mt = http.DetectContentType(head)
		}
		name := diskUniqueName(owner, folder, orig)
		res, err := db.Exec(`INSERT INTO disk_nodes(owner_id,parent_id,kind,name,path,size,mime,at) VALUES(?,?,'file',?,?,?,?,?)`,
			owner, folder, name, filepath.ToSlash(rel), size, mt, nowS())
		if err != nil {
			os.Remove(full)
			fail(w, 500, err.Error())
			return
		}
		savedID, _ = res.LastInsertId()
		writeAudit(u.ID, clientIP(r).String(), "Диск: загрузил файл", nil, name, true)
	}
	if savedID == 0 {
		fail(w, 400, "Файл не получен")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "id": savedID})
}

// diskUniqueName: если такое имя уже есть в папке — добавляем «(2)», «(3)»…
func diskUniqueName(owner, folder int64, name string) string {
	base := name
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; i < 1000; i++ {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM disk_nodes WHERE owner_id=? AND parent_id=? AND name=?`, owner, folder, base).Scan(&n)
		if n == 0 {
			return base
		}
		base = stem + " (" + strconv.Itoa(i) + ")" + ext
	}
	return base
}

// GET /api/disk/{id}/file — открыть файл из «Мои загрузки». Сотрудник: просмотр с водяным знаком
// (как документы студента, files.go hDownload); директор может скачать (?dl=1).
func hDiskFile(w http.ResponseWriter, r *http.Request, u *User) {
	id, _, kind, orig, path, ok := diskNodeFor(w, r, u)
	if !ok {
		return
	}
	if kind != "file" {
		fail(w, 400, "Это папка")
		return
	}
	full := filepath.Join(filesDir, filepath.FromSlash(path))
	if _, err := os.Stat(full); err != nil {
		fail(w, 404, "Файл пропал с диска. Восстановите его из резервной копии.")
		return
	}
	rs, size, closer, err := openDoc(full)
	if err != nil {
		if keyErr != "" {
			fail(w, 500, "Файлы не открываются: "+keyErr)
		} else {
			fail(w, 500, "Не удалось открыть файл: "+err.Error())
		}
		return
	}
	defer closer.Close()
	var mt string
	db.QueryRow(`SELECT mime FROM disk_nodes WHERE id=?`, id).Scan(&mt)
	kindF := docKind(mt)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")

	if u.IsDirector() {
		disp := "inline"
		if r.URL.Query().Get("dl") != "" || kindF == "other" {
			disp = "attachment"
		}
		ct := mt
		if disp == "attachment" {
			ct = "application/octet-stream"
		}
		if kindF == "pdf" && disp == "inline" {
			w.Header().Del("Content-Security-Policy")
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", disp+"; filename*=UTF-8''"+url.PathEscape(orig))
		http.ServeContent(w, r, "", time.Time{}, rs)
		return
	}

	dest := r.Header.Get("Sec-Fetch-Dest")
	switch kindF {
	case "image":
		if size > 80<<20 {
			fail(w, 413, "Фото слишком большое для просмотра")
			return
		}
		b, err := readAllLimit(rs, size)
		if err == nil {
			b, err = watermarkImage(b, wmText(u, r))
		}
		if err != nil {
			fail(w, 500, "Не удалось открыть фото: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Disposition", "inline")
		w.Write(b)
	case "pdf":
		if dest != "empty" {
			fail(w, 403, "Файлы открываются только внутри программы")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "inline")
		http.ServeContent(w, r, "", time.Time{}, rs)
	case "video":
		if dest != "video" && dest != "empty" {
			fail(w, 403, "Видео открывается только внутри программы")
			return
		}
		w.Header().Set("Content-Type", mt)
		w.Header().Set("Content-Disposition", "inline")
		http.ServeContent(w, r, "", time.Time{}, rs)
	default:
		fail(w, 403, "Этот формат не открывается в программе.")
	}
}
