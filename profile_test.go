package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// «Мой профиль»: своё фото видят все, почту и телефон — только сам сотрудник и директор.
func TestMyProfile(t *testing.T) {
	dir, emp := setupTeam(t)
	docs, visa := emp["docs"], emp["visa"]
	var docsID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)

	docs.no("POST", "/api/me/profile", map[string]any{"email": "не почта", "phone": ""})
	docs.no("POST", "/api/me/profile", map[string]any{"email": "", "phone": "позвони мне"})
	docs.ok("POST", "/api/me/profile", map[string]any{"email": "test.docs@example.com", "phone": "+7 700 000 00 00"})
	if p := docs.ok("GET", "/api/me/profile", nil); p["email"] != "test.docs@example.com" || p["phone"] != "+7 700 000 00 00" {
		t.Fatalf("профиль не сохранился: %v", p)
	}
	// коллега не видит чужие почту и телефон ни в списке, ни в общем справочнике
	visa.no("GET", "/api/users", nil)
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

	// фото: не картинка — отказ; большая PNG уменьшается до 256×256 JPEG
	docs.no("POST", "/api/me/photo", map[string]any{"image": base64.StdEncoding.EncodeToString([]byte("это не фото"))})
	big := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			big.Set(x, y, color.RGBA{uint8(x / 16 * 16), uint8(y / 16 * 16), 120, 255}) // крупные квадраты: PNG маленькая
		}
	}
	var pb bytes.Buffer
	png.Encode(&pb, big)
	r := docs.ok("POST", "/api/me/photo", map[string]any{"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pb.Bytes())})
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
	docs.ok("DELETE", "/api/me/photo", nil)
	if code, _ := visa.raw(fmt.Sprintf("/api/users/%d/photo", docsID), ""); code != 404 {
		t.Fatalf("убранное фото всё ещё открывается: %d", code)
	}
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
