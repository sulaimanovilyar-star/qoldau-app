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
	writeJSON(w, map[string]any{"id": u.ID, "name": u.Name, "login": u.Login, "role": u.Role, "email": email, "phone": phone, "photo": photoV,
		"can_edit": selfEditBlock(u) == ""})
}

// Сотрудник свой профиль (фото, почту, телефон) не меняет — только смотрит (Iliyar, 2026-12-18).
// Меняют директор и администратор: свой — в «Мой профиль», сотрудника — в «Сотрудниках» (hSetUserPhoto, applyUser).
const selfEditMsg = "Фото, имя, почту и телефон меняет администратор или директор. Нужно поправить — скажи ему"

func selfEditBlock(u *User) string {
	if u.AsBy != 0 { // директор под учёткой сотрудника: как с паролем — правка в «Сотрудниках»
		return "Фото, почта и телефон сотрудника меняются в разделе «Сотрудники», а не из его учётки"
	}
	if !fullRole(u.Role) {
		return selfEditMsg
	}
	return ""
}

// contactProblem: почта и телефон записаны правильно? "" — да. Пустые — можно (стереть).
func contactProblem(email, phone string) string {
	if email != "" && (len(email) > 100 || !emailRe.MatchString(email)) {
		return "Почта записана неправильно. Пример: name@gmail.com"
	}
	if phone != "" && !phoneRe.MatchString(phone) {
		return "Телефон записан неправильно. Пример: +7 701 123 45 67"
	}
	return ""
}

func hSetMyProfile(w http.ResponseWriter, r *http.Request, u *User) {
	if m := selfEditBlock(u); m != "" {
		fail(w, 403, m)
		return
	}
	var in struct {
		Email string `json:"email"`
		Phone string `json:"phone"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "Не получилось прочитать данные")
		return
	}
	email, phone := strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone)
	if m := contactProblem(email, phone); m != "" {
		fail(w, 400, m)
		return
	}
	db.Exec(`UPDATE users SET email=?, phone=? WHERE id=?`, email, phone, u.ID)
	writeJSON(w, map[string]any{"ok": true})
}

func hSetMyPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	if m := selfEditBlock(u); m != "" {
		fail(w, 403, m)
		return
	}
	savePhoto(w, r, u.ID)
}

func hDeleteMyPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	if m := selfEditBlock(u); m != "" {
		fail(w, 403, m)
		return
	}
	db.Exec(`UPDATE users SET photo=NULL, photo_v=0 WHERE id=?`, u.ID)
	writeJSON(w, map[string]any{"ok": true})
}

// staffTarget: учётка, которой директор или администратор меняет фото. Учётки директора и администраторов
// (кроме своей) меняет только директор — как всё остальное в них (applyUser).
func staffTarget(w http.ResponseWriter, r *http.Request, me *User) (int64, bool) {
	id := pathID(r)
	var role string
	var deleted int
	if db.QueryRow(`SELECT role,deleted FROM users WHERE id=?`, id).Scan(&role, &deleted) != nil || deleted == 1 {
		fail(w, 404, "Учётка не найдена")
		return 0, false
	}
	if me.Role != "director" && id != me.ID && fullRole(role) {
		fail(w, 403, "Учётки директора и администраторов меняет только директор")
		return 0, false
	}
	return id, true
}

// hSetUserPhoto: директор или администратор ставит фото сотруднику («Сотрудники» → «Фото, почта, телефон»).
func hSetUserPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	if id, ok := staffTarget(w, r, u); ok {
		savePhoto(w, r, id)
	}
}

func hDeleteUserPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	if id, ok := staffTarget(w, r, u); ok {
		db.Exec(`UPDATE users SET photo=NULL, photo_v=0 WHERE id=?`, id)
		writeJSON(w, map[string]any{"ok": true})
	}
}

// savePhoto: проверить картинку из запроса, пересохранить квадратом 256×256 и записать учётке id.
func savePhoto(w http.ResponseWriter, r *http.Request, id int64) {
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
	db.Exec(`UPDATE users SET photo=?, photo_v=? WHERE id=?`, out.Bytes(), v, id)
	writeJSON(w, map[string]any{"ok": true, "photo": v})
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
