package main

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

const maxUpload = 1 << 30 // 1 ГБ (видео)

func canUpload(u *User, s *Student, sl *Slot) bool {
	if u.IsDirector() {
		return true
	}
	// «Смотреть и менять всех» (studaccess.go): любой документ любого студента; договор и чеки — если видит деньги
	if studEditOK(u, s) && (sl.Stage != StLib || (sl.Key != "contract" && sl.Key != "receipt") || u.StudMoney) {
		return true
	}
	if s.Archived {
		return false
	}
	// сбор документов может загружать новые версии своих собранных студентов
	if sl.Stage == StDocs && u.Role == "docs" && (eqID(s.OwnerID, u.ID) || eqID(s.CollectorID, u.ID)) {
		return true
	}
	return eqID(s.OwnerID, u.ID) && u.HasStage(sl.Stage)
}

func safeExt(name string) string {
	e := strings.ToLower(filepath.Ext(name))
	if len(e) > 10 || strings.ContainsAny(e, `/\:*?"<>| `) {
		return ""
	}
	return e
}

func hUpload(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentForEdit(w, r, u) // чужой студент — у «Смотреть и менять всех»; дальше решает canUpload
	if s == nil {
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
	var slot string
	var appID int64 // заявка в вуз, к которой приглашение или JW202 (apps.go); часть «app» идёт до файла
	var saved bool
	var docID int64
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(w, 400, "Ошибка загрузки (файл больше 1 ГБ?)")
			return
		}
		if part.FormName() == "slot" {
			b, _ := io.ReadAll(io.LimitReader(part, 100))
			slot = string(b)
			continue
		}
		if part.FormName() == "app" {
			b, _ := io.ReadAll(io.LimitReader(part, 20))
			appID, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
			continue
		}
		if part.FormName() != "file" || part.FileName() == "" {
			continue
		}
		sl := slotByKey(slot)
		if sl == nil {
			fail(w, 400, "Неизвестный документ")
			return
		}
		if !canUpload(u, s, sl) {
			fail(w, 403, "Этот документ загружает другой сотрудник")
			return
		}
		univ := ""
		if !appSlot(slot) {
			appID = 0
		} else if appID != 0 {
			if db.QueryRow(`SELECT univ FROM applications WHERE id=? AND student_id=?`, appID, s.ID).Scan(&univ) != nil {
				fail(w, 400, "Заявка в вуз не найдена")
				return
			}
		} else {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM applications WHERE student_id=?`, s.ID).Scan(&n)
			if n > 0 {
				fail(w, 400, "Приглашение и JW202 загружаются к заявке: открой «Заявки в вузы» и загрузи в нужном вузе")
				return
			}
		}
		orig := filepath.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
		if !allowedExt[safeExt(orig)] {
			fail(w, 400, "Можно загружать только PDF, фото (JPG, PNG) и видео (MP4). Фото с iPhone (HEIC) сохрани как JPG.")
			return
		}
		if fileKey == nil {
			fail(w, 500, "Документы сейчас не сохраняются: "+keyErr)
			return
		}
		rb := make([]byte, 6)
		rand.Read(rb)
		rel := filepath.Join(strconv.FormatInt(s.ID, 10), slot+"_"+now().Format("20060102-150405")+"_"+hex.EncodeToString(rb)+safeExt(orig))
		full := filepath.Join(filesDir, rel)
		os.MkdirAll(filepath.Dir(full), 0o755)
		f, err := os.Create(full)
		if err != nil {
			fail(w, 500, "Не удалось сохранить файл на диск")
			return
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(part, head)
		head = head[:n]
		var size int64
		ew, err := newEncWriter(f) // на диске документ сразу хранится зашифрованным
		if err == nil {
			ew.Write(head)
			size, err = io.Copy(ew, part)
			if cerr := ew.Close(); err == nil {
				err = cerr
			}
		}
		f.Close()
		size += int64(n)
		if err != nil {
			os.Remove(full)
			fail(w, 400, "Загрузка прервалась, попробуй ещё раз")
			return
		}
		if size == 0 {
			os.Remove(full)
			fail(w, 400, "Файл пустой")
			return
		}
		mt := mime.TypeByExtension(safeExt(orig))
		if mt == "" {
			mt = http.DetectContentType(head)
		}
		var ver int // версии у каждой заявки свои
		db.QueryRow(`SELECT COALESCE(MAX(version),0)+1 FROM docs WHERE student_id=? AND slot=? AND app_id=?`, s.ID, slot, appID).Scan(&ver)
		res, err := db.Exec(`INSERT INTO docs(student_id,slot,version,orig_name,path,size,mime,uploaded_by,uploaded_at,enc,app_id) VALUES(?,?,?,?,?,?,?,?,?,1,?)`,
			s.ID, slot, ver, orig, filepath.ToSlash(rel), size, mt, u.ID, nowS(), appID)
		if err != nil {
			os.Remove(full)
			fail(w, 500, err.Error())
			return
		}
		docID, _ = res.LastInsertId()
		db.Exec(`UPDATE students SET updated_at=? WHERE id=?`, nowS(), s.ID)
		what := "Загружен"
		if ver > 1 {
			what = "Новая версия " + strconv.Itoa(ver)
		}
		title := sl.Title
		if univ != "" {
			title += " — «" + univ + "»"
			db.Exec(`UPDATE applications SET updated_by=?, updated_at=? WHERE id=?`, u.ID, nowS(), appID)
		}
		addHistory(s.ID, u.ID, what+": "+title+" ("+orig+")")
		saved = true
	}
	if !saved {
		fail(w, 400, "Файл не получен")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "id": docID})
}

// Какие файлы можно загружать: только то, что открывается внутри программы (с водяным знаком).
var allowedExt = map[string]bool{".pdf": true, ".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".mp4": true, ".mov": true, ".webm": true}

func docKind(mt string) string {
	base := strings.Split(mt, ";")[0]
	switch base {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return "image"
	case "application/pdf":
		return "pdf"
	case "video/mp4", "video/webm", "video/quicktime":
		return "video"
	}
	return "other"
}

func wmText(u *User, r *http.Request) string {
	lb := labels()[u.ID]
	t := u.Name
	if lb != "" && lb != u.Name {
		t += " · " + strings.Split(lb, " (")[0]
	}
	return t + " · " + now().Format("02.01.2006 15:04") + " · " + clientIP(r).String()
}

// hDownload отдаёт документ.
// Директор: просмотр или скачивание (?dl=1).
// Сотрудник: только просмотр внутри программы. Фото приходят с водяным знаком, PDF и видео
// отдаются только окну программы (не открываются отдельной вкладкой и не скачиваются по ссылке).
func hDownload(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	var sid int64
	var orig, path, mt string
	if db.QueryRow(`SELECT student_id,orig_name,path,mime FROM docs WHERE id=?`, id).Scan(&sid, &orig, &path, &mt) != nil {
		fail(w, 404, "Файл не найден")
		return
	}
	// документ без студента (из библиотеки) открывает только директор
	if sid != 0 || !u.IsDirector() {
		s, err := loadStudent(sid)
		if err != nil || !canView(u, s) {
			fail(w, 404, "Файл не найден")
			return
		}
	}
	full := filepath.Join(filesDir, filepath.FromSlash(path))
	if _, err := os.Stat(full); err != nil {
		fail(w, 404, "Файл пропал с диска. Восстановите его из резервной копии.")
		return
	}
	rs, size, closer, err := openDoc(full)
	if err != nil {
		if keyErr != "" {
			fail(w, 500, "Документы не открываются: "+keyErr)
		} else {
			fail(w, 500, "Не удалось открыть документ: "+err.Error())
		}
		return
	}
	defer closer.Close()
	kind := docKind(mt)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")

	if u.IsDirector() {
		disp := "inline"
		if r.URL.Query().Get("dl") != "" || kind == "other" {
			disp = "attachment"
		}
		ct := mt
		if disp == "attachment" {
			ct = "application/octet-stream"
		}
		if kind == "pdf" && disp == "inline" {
			w.Header().Del("Content-Security-Policy") // встроенный PDF-просмотрщик браузера не работает в песочнице
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", disp+"; filename*=UTF-8''"+url.PathEscape(orig))
		http.ServeContent(w, r, "", time.Time{}, rs)
		return
	}

	dest := r.Header.Get("Sec-Fetch-Dest")
	switch kind {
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
			fail(w, 403, "Документы открываются только внутри программы")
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
		fail(w, 403, "Этот формат не открывается в программе. Попроси загрузить PDF или фото.")
	}
}

func deleteStudentFiles(sid int64) {
	os.RemoveAll(filepath.Join(filesDir, strconv.FormatInt(sid, 10)))
}
