package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// «Мой профиль»: сотрудник свой профиль только смотрит — фото, почту и телефон ему меняют директор и
// администратор (Iliyar, 2026-12-18). Фото видят все, почту и телефон — только сам сотрудник и директор.
func TestMyProfile(t *testing.T) {
	dir, emp := setupTeam(t)
	docs, visa := emp["docs"], emp["visa"]
	var docsID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)
	user := fmt.Sprintf("/api/users/%d", docsID)

	// сотрудник сам ничего не меняет: ни почту с телефоном, ни фото
	for _, c := range []struct {
		method, path string
		body         any
	}{{"POST", "/api/me/profile", map[string]any{"email": "test.docs@example.com", "phone": ""}},
		{"POST", "/api/me/photo", map[string]any{"image": base64.StdEncoding.EncodeToString(testJPEG())}},
		{"DELETE", "/api/me/photo", nil}} {
		code, m, _ := docs.do(c.method, c.path, c.body)
		if code != 403 || !strings.Contains(fmt.Sprint(m["error"]), "меняет администратор или директор") {
			t.Fatalf("%s %s сотрудником: %d %v", c.method, c.path, code, m)
		}
	}
	if p := docs.ok("GET", "/api/me/profile", nil); p["can_edit"] != false {
		t.Fatalf("профиль сотрудника должен быть только для просмотра: %v", p)
	}
	// почту и телефон сотрудника ставит директор: неправильные — отказ, и ничего не записано
	dir.no("PATCH", user, map[string]any{"email": "не почта", "phone": "+7 700 000 00 00"})
	dir.no("PATCH", user, map[string]any{"email": "", "phone": "позвони мне"})
	if p := docs.ok("GET", "/api/me/profile", nil); p["email"] != "" || p["phone"] != "" {
		t.Fatalf("неправильные данные записались: %v", p)
	}
	dir.ok("PATCH", user, map[string]any{"email": "test.docs@example.com", "phone": "+7 700 000 00 00"})
	if p := docs.ok("GET", "/api/me/profile", nil); p["email"] != "test.docs@example.com" || p["phone"] != "+7 700 000 00 00" {
		t.Fatalf("почта и телефон от директора не сохранились: %v", p)
	}
	// правка оклада не стирает почту и телефон
	dir.ok("PATCH", user, map[string]any{"salary": 300000})
	if p := docs.ok("GET", "/api/me/profile", nil); p["email"] != "test.docs@example.com" {
		t.Fatalf("почта пропала после правки оклада: %v", p)
	}
	// коллега не видит чужие почту и телефон ни в списке, ни в общем справочнике
	visa.no("GET", "/api/users", nil)
	visa.no("PATCH", user, map[string]any{"email": "visa@example.com"})
	_, meta, _ := visa.do("GET", "/api/meta", nil)
	if s := fmt.Sprint(meta["users"]); bytes.Contains([]byte(s), []byte("test.docs@example.com")) || bytes.Contains([]byte(s), []byte("700 000")) {
		t.Fatalf("коллега видит чужую почту или телефон: %s", s)
	}
	// директор видит
	_, _, list := dir.do("GET", "/api/users", nil)
	found := false
	for _, x := range list {
		if m := x.(map[string]any); num(m["id"]) == docsID && m["email"] == "test.docs@example.com" && m["phone"] == "+7 700 000 00 00" {
			found = true
		}
	}
	if !found {
		t.Fatalf("директор не видит почту и телефон сотрудника: %v", list)
	}

	// фото ставит директор: не картинка — отказ; большая PNG уменьшается до 256×256 JPEG
	dir.no("POST", user+"/photo", map[string]any{"image": base64.StdEncoding.EncodeToString([]byte("это не фото"))})
	visa.no("POST", user+"/photo", map[string]any{"image": base64.StdEncoding.EncodeToString(testJPEG())})
	big := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			big.Set(x, y, color.RGBA{uint8(x / 16 * 16), uint8(y / 16 * 16), 120, 255}) // крупные квадраты: PNG маленькая
		}
	}
	var pb bytes.Buffer
	png.Encode(&pb, big)
	r := dir.ok("POST", user+"/photo", map[string]any{"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pb.Bytes())})
	if num(r["photo"]) == 0 {
		t.Fatalf("фото не поставилось: %v", r)
	}
	code, body := visa.raw(fmt.Sprintf("/api/users/%d/photo", docsID), "")
	if code != 200 {
		t.Fatalf("коллега не видит фото: %d", code)
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil || img.Bounds().Dx() != photoSide || img.Bounds().Dy() != photoSide {
		t.Fatalf("фото не JPEG %dx%d: %v", photoSide, photoSide, err)
	}
	_, meta, _ = visa.do("GET", "/api/meta", nil)
	ok := false
	for _, x := range meta["users"].([]any) {
		if m := x.(map[string]any); num(m["id"]) == docsID && num(m["photo"]) > 0 {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("в справочнике нет отметки о фото: %v", meta["users"])
	}
	// журнал: кому поставили фото
	var detail string
	db.QueryRow(`SELECT detail FROM audit WHERE action='Поставил фото сотруднику' ORDER BY id DESC LIMIT 1`).Scan(&detail)
	if detail != "Сотрудник docs" {
		t.Fatalf("в журнале нет, кому поставили фото: %q", detail)
	}
	dir.ok("DELETE", user+"/photo", nil)
	if code, _ := visa.raw(fmt.Sprintf("/api/users/%d/photo", docsID), ""); code != 404 {
		t.Fatalf("убранное фото всё ещё открывается: %d", code)
	}
	dir.no("POST", "/api/users/999999/photo", map[string]any{"image": base64.StdEncoding.EncodeToString(testJPEG())})

	// директор свой профиль меняет сам
	if p := dir.ok("GET", "/api/me/profile", nil); p["can_edit"] != true {
		t.Fatalf("директор должен менять свой профиль: %v", p)
	}
	dir.ok("POST", "/api/me/profile", map[string]any{"email": "boss@example.com", "phone": ""})
	dir.ok("POST", "/api/me/photo", map[string]any{"image": base64.StdEncoding.EncodeToString(testJPEG())})
	// директор под учёткой сотрудника правит его профиль не отсюда, а в «Сотрудниках»
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", docsID), nil)
	if m := dir.no("POST", "/api/me/profile", map[string]any{"email": "x@example.com", "phone": ""}); !strings.Contains(m, "«Сотрудники»") {
		t.Fatalf("под учёткой сотрудника: %q", m)
	}
}

// Администратор меняет фото, почту и телефон сотрудникам, но не директору (как и всё остальное в его учётке).
func TestAdminSetsStaffContacts(t *testing.T) {
	dir, emp := setupTeam(t)
	myID := num(dir.ok("GET", "/api/state", nil)["user"].(map[string]any)["id"])
	boss := num(dir.ok("POST", "/api/users", map[string]any{"login": "boss", "name": "Новый директор", "role": "director", "password": "bosspass1"})["id"])
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", myID), map[string]any{"role": "admin"}) // теперь dir — администратор
	var docsID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", docsID), map[string]any{"phone": "+7 701 111 11 11"})
	dir.ok("POST", fmt.Sprintf("/api/users/%d/photo", docsID), map[string]any{"image": base64.StdEncoding.EncodeToString(testJPEG())})
	if p := emp["docs"].ok("GET", "/api/me/profile", nil); p["phone"] != "+7 701 111 11 11" || num(p["photo"]) == 0 {
		t.Fatalf("администратор не поменял данные сотрудника: %v", p)
	}
	dir.no("PATCH", fmt.Sprintf("/api/users/%d", boss), map[string]any{"phone": "+7 701 222 22 22"})
	code, _, _ := dir.do("POST", fmt.Sprintf("/api/users/%d/photo", boss), map[string]any{"image": base64.StdEncoding.EncodeToString(testJPEG())})
	if code != 403 {
		t.Fatalf("администратор поставил фото директору: %d", code)
	}
	// свой профиль администратор меняет сам
	dir.ok("POST", "/api/me/profile", map[string]any{"email": "admin@example.com", "phone": ""})
}

// «Видит всех студентов»: директор включает сотруднику — тот видит чужих студентов и их файлы, но не меняет их.
func TestSeeAllStudents(t *testing.T) {
	dir, emp := setupTeam(t)
	docs, visa := emp["docs"], emp["visa"]
	sid := num(docs.ok("POST", "/api/students", map[string]any{"name": "Тестовый Студент", "phone": "+7700"})["id"])
	code, f := docs.upload(sid, "b0", "pass.pdf", []byte("%PDF-1.4 тест"))
	if code != 200 {
		t.Fatalf("файл не загрузился: %d %v", code, f)
	}
	fid := num(f["id"])
	var visaID int64
	db.QueryRow(`SELECT id FROM users WHERE login='uvisa'`).Scan(&visaID)

	// без разрешения визовик чужого студента не видит
	visa.no("GET", fmt.Sprintf("/api/students/%d", sid), nil)
	if _, _, l := visa.do("GET", "/api/students?scope=all", nil); len(l) != 0 {
		t.Fatalf("без разрешения видно чужих студентов: %v", l)
	}
	if c, _ := visa.raw(fmt.Sprintf("/api/docs/%d", fid), "empty"); c != 404 {
		t.Fatalf("без разрешения открывается чужой файл: %d", c)
	}
	visa.no("PATCH", fmt.Sprintf("/api/users/%d", visaID), map[string]any{"see_all": true}) // сам себе не включит

	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", visaID), map[string]any{"see_all": true})
	if me := visa.ok("GET", "/api/meta", nil)["me"].(map[string]any); me["see_all"] != true {
		t.Fatalf("разрешение не дошло до сотрудника: %v", me)
	}
	if _, _, l := visa.do("GET", "/api/students?scope=all", nil); len(l) != 1 {
		t.Fatalf("с разрешением не видно всех студентов: %v", l)
	}
	if _, _, l := visa.do("GET", "/api/students", nil); len(l) != 0 {
		t.Fatalf("«Мои студенты» показывают чужих: %v", l)
	}
	card := visa.ok("GET", fmt.Sprintf("/api/students/%d", sid), nil)
	if st := card["student"].(map[string]any); st["phone"] != "+7700" || st["price"] != nil && num(st["price"]) != 0 {
		t.Fatalf("с разрешением не видно телефона студента или видна сумма договора: %v", st)
	}
	if card["view_only"] != true || card["can_act"] != false {
		t.Fatalf("чужой студент не помечен «только смотреть»: %v %v", card["view_only"], card["can_act"])
	}
	if c, _ := visa.raw(fmt.Sprintf("/api/docs/%d", fid), "empty"); c != 200 {
		t.Fatalf("с разрешением не открывается файл: %d", c)
	}
	// менять нельзя ничего
	visa.no("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"phone": "+7000"})
	visa.no("POST", fmt.Sprintf("/api/students/%d/comments", sid), map[string]any{"text": "чужой комментарий"})
	visa.no("POST", fmt.Sprintf("/api/students/%d/done", sid), nil)
	if c, _ := visa.upload(sid, "b0", "x.pdf", []byte("%PDF-1.4 x")); c == 200 {
		t.Fatal("с разрешением «смотреть» удалось загрузить файл чужому студенту")
	}
	// директор выключил — снова не видно
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", visaID), map[string]any{"see_all": false})
	visa.no("GET", fmt.Sprintf("/api/students/%d", sid), nil)
}
