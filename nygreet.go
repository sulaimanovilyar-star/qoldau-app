package main

// Новогоднее поздравление на весь экран (web/newyear.js): каждый сотрудник видит его один раз, когда
// заходит в программу в новогодние дни. Фото для него загружает администратор; оно хранится в базе
// на сервере, а не в коде программы: код лежит в открытом GitHub.

import (
	"bytes"
	"image"
	"io"
	"net/http"
	"strconv"
)

const nyPhotoMax = 8 << 20 // фото до 8 МБ (страница сама уменьшает его до 1600 точек)

// nyEditor: новогоднее оформление и фото поздравления меняет администратор. Директор — только если
// администратора в программе нет.
func nyEditor(u *User) bool {
	if u.Role == "admin" {
		return true
	}
	if u.Role != "director" {
		return false
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='admin' AND active=1 AND deleted=0`).Scan(&n)
	return n == 0
}

const nyEditorOnly = "Новогоднее оформление меняет только администратор"

// POST /api/ny/photo: тело запроса — сама картинка (JPG или PNG).
func hNYPhotoPut(w http.ResponseWriter, r *http.Request, u *User) {
	if !nyEditor(u) {
		fail(w, 403, nyEditorOnly)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, nyPhotoMax+1))
	if err != nil || len(raw) == 0 {
		fail(w, 400, "Фото не дошло, попробуйте ещё раз")
		return
	}
	if len(raw) > nyPhotoMax {
		fail(w, 400, "Фото больше 8 МБ")
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") {
		fail(w, 400, "Это не фото. Подойдёт JPG или PNG")
		return
	}
	if cfg.Width < 200 || cfg.Height < 120 || cfg.Width > 5000 || cfg.Height > 5000 {
		fail(w, 400, "Фото слишком маленькое или слишком большое")
		return
	}
	wmSlots <- struct{}{} // раскрытие фото — в общей очереди (watermark.go)
	_, _, err = image.Decode(bytes.NewReader(raw))
	<-wmSlots
	if err != nil {
		fail(w, 400, "Фото испорчено")
		return
	}
	v := strconv.FormatInt(now().UnixNano()/1e6, 10)
	if _, err := db.Exec(`INSERT OR REPLACE INTO ny_photo(id,data,v) VALUES(1,?,?)`, raw, v); err != nil {
		fail(w, 500, err.Error())
		return
	}
	setSetting("ny_photo", v) // новое фото — поздравление покажется всем ещё раз
	writeJSON(w, map[string]any{"ok": true, "photo": v})
}

// DELETE /api/ny/photo
func hNYPhotoDelete(w http.ResponseWriter, r *http.Request, u *User) {
	if !nyEditor(u) {
		fail(w, 403, nyEditorOnly)
		return
	}
	db.Exec(`DELETE FROM ny_photo`)
	setSetting("ny_photo", "")
	writeJSON(w, map[string]any{"ok": true})
}

// GET /api/ny/photo?v=: видят все сотрудники; адрес меняется вместе с фото, поэтому его можно долго хранить.
func hNYPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	var data []byte
	var v string
	db.QueryRow(`SELECT data,v FROM ny_photo WHERE id=1`).Scan(&data, &v)
	if len(data) == 0 {
		fail(w, 404, "Фото нет")
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "private, max-age=2592000")
	w.Header().Set("ETag", `"`+v+`"`)
	w.Write(data)
}
