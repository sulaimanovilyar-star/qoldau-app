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
)

const maxUpload = 1 << 30 // 1 ГБ (видео)

func canUpload(u *User, s *Student, sl *Slot) bool {
	if u.IsDirector() {
		return true
	}
	if s.Archived {
		return false
	}
	// сбор документов может загружать новые версии своих собранных студентов
	if sl.Stage == StDocs && u.Role == "docs" && (eqID(s.OwnerID, u.ID) || eqID(s.CollectorID, u.ID)) {
		return true
	}
	return eqID(s.OwnerID, u.ID) && u.Stage() == sl.Stage
}

func safeExt(name string) string {
	e := strings.ToLower(filepath.Ext(name))
	if len(e) > 10 || strings.ContainsAny(e, `/\:*?"<>| `) {
		return ""
	}
	return e
}

func hUpload(w http.ResponseWriter, r *http.Request, u *User) {
	s := studentFor(w, r, u)
	if s == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		fail(w, 400, "Файл не получен")
		return
	}
	var slot string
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
		orig := filepath.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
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
		f.Write(head)
		size, err := io.Copy(f, part)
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
		var ver int
		db.QueryRow(`SELECT COALESCE(MAX(version),0)+1 FROM docs WHERE student_id=? AND slot=?`, s.ID, slot).Scan(&ver)
		res, err := db.Exec(`INSERT INTO docs(student_id,slot,version,orig_name,path,size,mime,uploaded_by,uploaded_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			s.ID, slot, ver, orig, filepath.ToSlash(rel), size, mt, u.ID, nowS())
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
		addHistory(s.ID, u.ID, what+": "+sl.Title+" ("+orig+")")
		saved = true
	}
	if !saved {
		fail(w, 400, "Файл не получен")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "id": docID})
}

var inlineTypes = []string{"application/pdf", "image/jpeg", "image/png", "image/gif", "image/webp", "video/mp4", "video/webm", "video/quicktime", "text/plain"}

func hDownload(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	var sid int64
	var orig, path, mt string
	if db.QueryRow(`SELECT student_id,orig_name,path,mime FROM docs WHERE id=?`, id).Scan(&sid, &orig, &path, &mt) != nil {
		fail(w, 404, "Файл не найден")
		return
	}
	s, err := loadStudent(sid)
	if err != nil || !canSee(u, s) {
		fail(w, 404, "Файл не найден")
		return
	}
	full := filepath.Join(filesDir, filepath.FromSlash(path))
	f, err := os.Open(full)
	if err != nil {
		fail(w, 404, "Файл пропал с диска. Восстановите его из резервной копии.")
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	inline := false
	base := strings.Split(mt, ";")[0]
	for _, t := range inlineTypes {
		if base == t {
			inline = true
		}
	}
	disp := "attachment"
	if inline && r.URL.Query().Get("dl") == "" {
		disp = "inline"
		w.Header().Set("Content-Type", mt)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Content-Disposition", disp+"; filename*=UTF-8''"+url.PathEscape(orig))
	if base != "application/pdf" {
		// PDF-просмотрщик браузера не работает в песочнице, остальное открываем изолированно
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	}
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func deleteStudentFiles(sid int64) {
	os.RemoveAll(filepath.Join(filesDir, strconv.FormatInt(sid, 10)))
}
