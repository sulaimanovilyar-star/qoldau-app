package main

// Мой профиль: своё фото, почта и телефон (меню имени вверху → «Мой профиль», web/app.js viewProfile).
// Фото видят все коллеги — на аватарках. Почту и телефон видят только сам сотрудник и директор
// (у коллег даже полного имени нет, см. hMeta). Фото хранится в базе маленьким JPEG: страница
// уменьшает его до 256×256, а сервер ещё раз проверяет и пересохраняет, чтобы в файле не осталось
// ничего лишнего (место съёмки и т. п.).

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const photoSide = 256 // фото в профиле: квадрат 256×256

var (
	emailRe = regexp.MustCompile(`^[^\s@<>"']+@[^\s@<>"']+\.[^\s@<>"']+$`)
	phoneRe = regexp.MustCompile(`^\+?[0-9 ()\-]{5,25}$`)
)

func hMyProfile(w http.ResponseWriter, r *http.Request, u *User) {
	var email, phone string
	var photoV int64
	db.QueryRow(`SELECT email,phone,photo_v FROM users WHERE id=?`, u.ID).Scan(&email, &phone, &photoV)
	writeJSON(w, map[string]any{"id": u.ID, "name": u.Name, "login": u.Login, "role": u.Role, "email": email, "phone": phone, "photo": photoV})
}

func hSetMyProfile(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Email string `json:"email"`
		Phone string `json:"phone"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "Не получилось прочитать данные")
		return
	}
	email, phone := strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone)
	if email != "" && (len(email) > 100 || !emailRe.MatchString(email)) {
		fail(w, 400, "Почта записана неправильно. Пример: name@gmail.com")
		return
	}
	if phone != "" && !phoneRe.MatchString(phone) {
		fail(w, 400, "Телефон записан неправильно. Пример: +7 701 123 45 67")
		return
	}
	db.Exec(`UPDATE users SET email=?, phone=? WHERE id=?`, email, phone, u.ID)
	writeJSON(w, map[string]any{"ok": true})
}

func hSetMyPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Image string `json:"image"` // data:image/jpeg;base64,... или просто base64
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "Фото слишком большое или испорчено")
		return
	}
	s := in.Image
	if i := strings.Index(s, ","); strings.HasPrefix(s, "data:") && i > 0 {
		s = s[i+1:]
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) == 0 {
		fail(w, 400, "Фото испорчено")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		fail(w, 400, "Это не фото. Подойдёт JPG или PNG")
		return
	}
	if cfg.Width < 16 || cfg.Height < 16 || cfg.Width > 3000 || cfg.Height > 3000 {
		fail(w, 400, "Фото слишком маленькое или слишком большое")
		return
	}
	wmSlots <- struct{}{} // раскрытие фото — в общей очереди (watermark.go): много загрузок сразу не займут всю память
	defer func() { <-wmSlots }()
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		fail(w, 400, "Это не фото. Подойдёт JPG или PNG")
		return
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, squarePhoto(img, photoSide), &jpeg.Options{Quality: 86}); err != nil {
		fail(w, 500, "Не получилось сохранить фото")
		return
	}
	v := now().UnixNano() / 1e6
	db.Exec(`UPDATE users SET photo=?, photo_v=? WHERE id=?`, out.Bytes(), v, u.ID)
	writeJSON(w, map[string]any{"ok": true, "photo": v})
}

func hDeleteMyPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	db.Exec(`UPDATE users SET photo=NULL, photo_v=0 WHERE id=?`, u.ID)
	writeJSON(w, map[string]any{"ok": true})
}

// hUserPhoto: фото сотрудника для аватарок; адрес меняется вместе с фото (?v=), поэтому его можно долго хранить.
func hUserPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	var data []byte
	var v int64
	db.QueryRow(`SELECT photo,photo_v FROM users WHERE id=? AND deleted=0`, pathID(r)).Scan(&data, &v)
	if len(data) == 0 {
		fail(w, 404, "Фото нет")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=2592000")
	w.Header().Set("ETag", `"`+strconv.FormatInt(v, 10)+`"`)
	w.Write(data)
}

// squarePhoto: середина картинки квадратом side×side (уменьшение усреднением, без лишних библиотек).
func squarePhoto(src image.Image, side int) image.Image {
	b := src.Bounds()
	n := b.Dx()
	if b.Dy() < n {
		n = b.Dy()
	}
	x0, y0 := b.Min.X+(b.Dx()-n)/2, b.Min.Y+(b.Dy()-n)/2
	rgba := image.NewRGBA(image.Rect(0, 0, n, n))
	draw.Draw(rgba, rgba.Bounds(), image.White, image.Point{}, draw.Src) // прозрачный PNG — на белом
	draw.Draw(rgba, rgba.Bounds(), src, image.Pt(x0, y0), draw.Over)
	if n <= side {
		return rgba
	}
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	for y := 0; y < side; y++ {
		sy0, sy1 := y*n/side, (y+1)*n/side
		for x := 0; x < side; x++ {
			sx0, sx1 := x*n/side, (x+1)*n/side
			var rr, gg, bb, cnt uint32
			for sy := sy0; sy < sy1; sy++ {
				o := sy*rgba.Stride + sx0*4
				for sx := sx0; sx < sx1; sx++ {
					rr += uint32(rgba.Pix[o])
					gg += uint32(rgba.Pix[o+1])
					bb += uint32(rgba.Pix[o+2])
					o += 4
					cnt++
				}
			}
			d := y*dst.Stride + x*4
			dst.Pix[d], dst.Pix[d+1], dst.Pix[d+2], dst.Pix[d+3] = uint8(rr/cnt), uint8(gg/cnt), uint8(bb/cnt), 255
		}
	}
	return dst
}
