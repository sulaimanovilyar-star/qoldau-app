package main

import "testing"

// Новогоднее оформление включает и выключает только директор; программа каждого сотрудника получает это в /api/meta.
func TestNewYearDecorSetting(t *testing.T) {
	dir, emp := setupTeam(t)
	docs := emp["docs"]
	nyOf := func(c *client) any { _, m, _ := c.do("GET", "/api/meta", nil); return m["ny"] }

	if v := nyOf(docs); v != "auto" {
		t.Fatalf("по умолчанию оформление должно быть «само»: %v", v)
	}
	dir.ok("POST", "/api/settings", map[string]any{"ny_decor": "on"})
	if v := nyOf(docs); v != "on" {
		t.Fatalf("сотрудник не получил «включено»: %v", v)
	}
	dir.ok("POST", "/api/settings", map[string]any{"ny_decor": "off"})
	if v := nyOf(docs); v != "off" {
		t.Fatalf("сотрудник не получил «выключено»: %v", v)
	}
	dir.ok("POST", "/api/settings", map[string]any{"ny_decor": "что-то другое"})
	if v := nyOf(docs); v != "auto" {
		t.Fatalf("непонятное значение должно стать «само»: %v", v)
	}
	// сотрудник сам выключить не может
	docs.no("POST", "/api/settings", map[string]any{"ny_decor": "off"})
	if v := nyOf(docs); v != "auto" {
		t.Fatalf("сотрудник поменял оформление: %v", v)
	}
}
