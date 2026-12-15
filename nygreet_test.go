package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"testing"
)

// Когда в программе есть администратор, новогоднее оформление и фото поздравления меняет только он.
// Фото хранится на сервере и видно всем сотрудникам.
func TestNewYearAdminOnly(t *testing.T) {
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	docs := emp["docs"]
	meta := func(c *client) map[string]any { _, m, _ := c.do("GET", "/api/meta", nil); return m }
	raw := func(c *client, body []byte) int {
		req, _ := http.NewRequest("POST", c.srv.URL+"/api/ny/photo", bytes.NewReader(body))
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", "image/jpeg")
		res, err := c.h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	get := func(c *client) (int, string) {
		res, err := c.h.Get(c.srv.URL + "/api/ny/photo")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode, res.Header.Get("Content-Type")
	}
	img := image.NewRGBA(image.Rect(0, 0, 400, 240))
	for i := range img.Pix {
		img.Pix[i] = uint8(i)
	}
	img.Set(1, 1, color.White)
	var jpg bytes.Buffer
	jpeg.Encode(&jpg, img, nil)

	// пока администратора нет, оформление меняет директор
	if meta(dir)["ny_edit"] != true {
		t.Fatal("без администратора директор должен менять оформление")
	}
	// появился администратор (как в TestAdminLoginAsEmployee: первый директор стал администратором)
	dir.ok("POST", "/api/users", map[string]any{"login": "boss", "name": "Новый директор", "role": "director", "password": "bosspass1"})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["director"]), map[string]any{"role": "admin"})
	boss := newClient(t, dir.srv)
	boss.ok("POST", "/api/login", map[string]string{"login": "boss", "password": "bosspass1"})
	if meta(boss)["ny_edit"] != false || meta(dir)["ny_edit"] != true || meta(docs)["ny_edit"] != false {
		t.Fatal("ny_edit: только у администратора")
	}
	boss.no("POST", "/api/settings", map[string]any{"ny_decor": "off"})
	boss.ok("POST", "/api/settings", map[string]any{"ny_decor": "auto", "adv_week_limit": "2"}) // остальные настройки директор сохраняет как раньше
	dir.ok("POST", "/api/settings", map[string]any{"ny_decor": "on"})
	eq(t, "сотрудник получил «включено»", meta(docs)["ny"], "on")

	// фото поздравления
	eq(t, "директор не ставит фото", raw(boss, jpg.Bytes()), 403)
	eq(t, "сотрудник не ставит фото", raw(docs, jpg.Bytes()), 403)
	eq(t, "не картинка", raw(dir, []byte(`{"x":1}`)), 400)
	eq(t, "администратор ставит фото", raw(dir, jpg.Bytes()), 200)
	v, _ := meta(docs)["ny_photo"].(string)
	if v == "" {
		t.Fatal("сотрудник не получил версию фото")
	}
	if code, ct := get(docs); code != 200 || ct != "image/jpeg" {
		t.Fatalf("сотрудник не видит фото: %d %s", code, ct)
	}
	boss.no("DELETE", "/api/ny/photo", nil)
	dir.ok("DELETE", "/api/ny/photo", nil)
	if code, _ := get(docs); code != 404 || meta(docs)["ny_photo"] != "" {
		t.Fatalf("фото не убралось: %d %v", code, meta(docs)["ny_photo"])
	}
}
