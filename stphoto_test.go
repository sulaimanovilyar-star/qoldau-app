package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// Фото 3×4 из документов студента (слот b6) — его аватарка в списке «Студенты» (stphoto.go).

// portraitPNG: «фото 3×4» — верхняя половина красная, нижняя синяя: по цвету видно, какую часть взяли в аватарку.
func portraitPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := color.RGBA{220, 30, 30, 255}
		if y >= h/2 {
			c = color.RGBA{30, 30, 220, 255}
		}
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// photoMark: отметка фото студента в списке ("" — фото нет).
func photoMark(t *testing.T, c *client, sid int64) string {
	t.Helper()
	for _, x := range c.list("/api/students") {
		if m := x.(map[string]any); num(m["id"]) == sid {
			s, _ := m["photo"].(string)
			return s
		}
	}
	t.Fatalf("студента %d нет в списке", sid)
	return ""
}

func TestStudentPhotoAvatar(t *testing.T) {
	dir, emp := setupTeam(t)
	r := emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Фото Тест", "phone": "+7701"})
	sid := int64(r["id"].(float64))
	url := fmt.Sprintf("/api/students/%d/photo", sid)

	// фото ещё нет: в списке пусто, по адресу ничего не отдаётся
	if m := photoMark(t, dir, sid); m != "" {
		t.Fatalf("фото ещё не загружали, а отметка есть: %q", m)
	}
	if code, _ := dir.raw(url, ""); code != 404 {
		t.Fatalf("фото нет, а ответ %d", code)
	}

	// в «Фото 3×4» положили PDF: аватарку из него не сделать
	emp["docs"].mustUpload(sid, "b6")
	if m := photoMark(t, dir, sid); m != "" {
		t.Fatalf("в слоте PDF, а отметка фото есть: %q", m)
	}
	if code, _ := dir.raw(url, ""); code != 404 {
		t.Fatalf("в слоте PDF, а ответ %d", code)
	}

	// прикрепили фото — оно само стало аватаркой
	if code, m := emp["docs"].upload(sid, "b6", "foto.png", portraitPNG(300, 400)); code != 200 {
		t.Fatalf("загрузка фото → %d %v", code, m)
	}
	m1 := photoMark(t, dir, sid)
	if m1 == "" {
		t.Fatal("фото загружено, а в списке его нет")
	}
	if strings.ContainsAny(m1, `/\._-`) { // в пути файла есть папка, «_», дата через «-» и расширение
		t.Fatalf("отметка не должна раскрывать, где лежит файл: %q", m1)
	}
	code, body, hdr := dir.get(url+"?v="+m1, nil)
	if code != 200 || hdr.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("аватарка → %d %q", code, hdr.Get("Content-Type"))
	}
	if cc := hdr.Get("Cache-Control"); !strings.Contains(cc, "private") || !strings.Contains(cc, "max-age") {
		t.Fatalf("аватарка должна храниться в браузере: %q", cc)
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("аватарка не JPEG: %v", err)
	}
	side := img.Bounds().Dx()
	if side != stPhotoSide || img.Bounds().Dy() != side {
		t.Fatalf("аватарка должна быть %dx%d, а она %dx%d", stPhotoSide, stPhotoSide, side, img.Bounds().Dy())
	}
	// лицо на фото 3×4 — в верхней части: квадрат берётся ближе к верху, а не из середины.
	// Граница цветов на фото — ровно посередине; в аватарке она ниже середины.
	red := func(y int) bool { r, _, b, _ := img.At(side/2, y).RGBA(); return r > b }
	if !red(side/10) || !red(side*55/100) || red(side*9/10) {
		t.Fatalf("аватарка вырезана не из верхней части фото: верх=%v 55%%=%v низ=%v", red(side/10), red(side*55/100), red(side*9/10))
	}

	// второй раз — та же картинка (из памяти сервера)
	if code, again := dir.raw(url, ""); code != 200 || !bytes.Equal(again, body) {
		t.Fatalf("повторный запрос аватарки → %d, совпала=%v", code, bytes.Equal(again, body))
	}

	// «Посмотреть фото»: директору — фото 3×4 целиком (без обрезки), сотруднику крупно — нет (у него документ с водяным знаком)
	if code, raw, _ := dir.get(url+"?size=big", nil); code != 200 {
		t.Fatalf("большое фото директору: %d", code)
	} else if bimg, err := jpeg.Decode(bytes.NewReader(raw)); err != nil || bimg.Bounds().Dx() != 300 || bimg.Bounds().Dy() != 400 {
		t.Fatalf("большое фото должно быть целиком 300×400: %v %v", bimg.Bounds(), err)
	}
	if code, _ := emp["docs"].raw(url+"?size=big", ""); code != 404 {
		t.Fatalf("сотрудник получил большое фото без водяного знака: %d", code)
	}
	// видит её тот, кому виден студент
	if code, _ := emp["docs"].raw(url, ""); code != 200 {
		t.Fatalf("сбор документов не видит аватарку своего студента: %d", code)
	}
	if code, _ := emp["visa"].raw(url, ""); code != 404 {
		t.Fatalf("визовый отдел видит аватарку чужого студента: %d", code)
	}
	if code, _ := newClient(t, dir.srv).raw(url, ""); code != 401 {
		t.Fatalf("без входа аватарка отдаётся: %d", code)
	}

	// заменили фото — отметка другая, браузер перечитает картинку
	if code, m := emp["docs"].upload(sid, "b6", "foto2.jpg", testJPEG()); code != 200 {
		t.Fatalf("замена фото → %d %v", code, m)
	}
	m2 := photoMark(t, dir, sid)
	if m2 == "" || m2 == m1 {
		t.Fatalf("после замены фото отметка должна смениться: %q → %q", m1, m2)
	}
	code, body2 := dir.raw(url+"?v="+m2, "")
	if code != 200 || bytes.Equal(body2, body) {
		t.Fatalf("после замены отдаётся старая аватарка: %d", code)
	}

	// под видом фото положили не картинку: сервер не падает, аватарки просто нет
	if code, m := emp["docs"].upload(sid, "b6", "bad.jpg", []byte("это не фото")); code != 200 {
		t.Fatalf("загрузка → %d %v", code, m)
	}
	for i := 0; i < 2; i++ {
		if code, _ := dir.raw(url, ""); code != 404 {
			t.Fatalf("испорченное фото: ответ %d", code)
		}
	}
}
