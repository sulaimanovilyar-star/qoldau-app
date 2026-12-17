package main

import (
	"fmt"
	"testing"
	"time"
)

func TestWeekOf(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.ParseInLocation(dayLayout, s, time.Local); return x }
	eq(t, "среда", weekOf(d("2026-12-09")), "2026-12-07")
	eq(t, "понедельник", weekOf(d("2026-12-07")), "2026-12-07")
	eq(t, "воскресенье", weekOf(d("2026-12-13")), "2026-12-07")
	eq(t, "через месяц", weekOf(d("2027-01-01")), "2026-12-28")
}

func payRow(t *testing.T, dir *client, uid int64) map[string]any {
	t.Helper()
	for _, x := range dir.ok("GET", "/api/payroll?month="+now().Format("2006-01"), nil)["rows"].([]any) {
		if r := x.(map[string]any); num(r["user_id"]) == uid {
			return r
		}
	}
	t.Fatalf("нет строки зарплаты для %d", uid)
	return nil
}

func TestAdvanceFlow(t *testing.T) {
	dir, emp := setupTeam(t)
	c := emp["docs"]
	var uid int64
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["role"] == "docs" {
			uid = num(u["id"])
		}
	}
	// сотруднику — только свои заявки; директорские маршруты закрыты
	c.no("GET", "/api/advances", nil)
	c.no("POST", "/api/advances/1/decide", map[string]any{"action": "pay"})
	c.no("POST", fmt.Sprintf("/api/users/%d/advance-block", uid), map[string]any{"blocked": false})
	dir.no("POST", "/api/advance", map[string]any{"amount": 1000})

	if s := c.ok("GET", "/api/advance/me", nil)["state"].(map[string]any); s["status"] != "green" || s["can_ask"] != true {
		t.Fatalf("начальное состояние: %v", s)
	}
	c.no("POST", "/api/advance", map[string]any{"amount": 0})
	c.no("POST", "/api/advance", map[string]any{"amount": 1000, "method": "kaspi", "kaspi_phone": "123"})
	id := num(c.ok("POST", "/api/advance", map[string]any{"amount": 50000, "method": "kaspi", "kaspi_phone": "+7 700 000 00 11", "comment": "на лекарства", "urgent": true})["id"])
	// вторая заявка, пока первая ждёт, — нельзя
	if m := c.no("POST", "/api/advance", map[string]any{"amount": 1000}); m == "" {
		t.Fatal("вторая заявка прошла")
	}
	if s := c.ok("GET", "/api/advance/me", nil)["state"].(map[string]any); s["status"] != "yellow" {
		t.Errorf("жёлтый статус: %v", s)
	}
	a := dir.ok("GET", "/api/advances", nil)
	if tl := a["tiles"].(map[string]any); num(tl["pending"]) != 50000 || num(tl["pending_n"]) != 1 {
		t.Errorf("плитки: %v", tl)
	}
	r := a["rows"].([]any)[0].(map[string]any)
	if r["name"] != "Сотрудник docs" || r["kaspi_phone"] != "+7 700 000 00 11" || r["urgent"] != true {
		t.Errorf("заявка: %v", r)
	}
	dec := func(action string) {
		dir.ok("POST", fmt.Sprintf("/api/advances/%d/decide", id), map[string]any{"action": action})
	}
	before := num(payRow(t, dir, uid)["total"])
	dec("approve")
	dir.no("POST", fmt.Sprintf("/api/advances/%d/decide", id), map[string]any{"action": "approve"})
	dec("pay")
	p := payRow(t, dir, uid)
	if num(p["advance"]) != 50000 || num(p["to_pay"]) != before-50000 || num(p["total"]) != before {
		t.Errorf("зарплата после аванса: %v", p)
	}
	dec("unpay") // отмена выплаты: снова «Одобрено», из зарплаты не вычитается
	if p := payRow(t, dir, uid); num(p["advance"]) != 0 {
		t.Errorf("после отмены выплаты: %v", p["advance"])
	}
	dir.ok("POST", fmt.Sprintf("/api/advances/%d/decide", id), map[string]any{"action": "reject", "reason": "в конце месяца"})
	l := c.ok("GET", "/api/advance/me", nil)
	if r := l["rows"].([]any)[0].(map[string]any); r["status"] != "rejected" || r["reason"] != "в конце месяца" {
		t.Errorf("отказ виден сотруднику: %v", r)
	}
	// после отказа можно попросить снова, и отменить свою заявку
	id2 := num(c.ok("POST", "/api/advance", map[string]any{"amount": 20000})["id"])
	emp["apply"].no("POST", fmt.Sprintf("/api/advance/%d/cancel", id2), nil)
	c.ok("POST", fmt.Sprintf("/api/advance/%d/cancel", id2), nil)
	c.no("POST", fmt.Sprintf("/api/advance/%d/cancel", id2), nil)
	// сумма любая (Iliyar, 2026-12-18): ни недельный лимит, ни «больше зарплаты месяца» заявку не останавливают
	dir.ok("POST", "/api/settings", map[string]any{"adv_week_limit": "30000"}) // старая настройка больше не действует
	big := num(c.ok("POST", "/api/advance", map[string]any{"amount": 10_000_000})["id"])
	c.ok("POST", fmt.Sprintf("/api/advance/%d/cancel", big), nil)
	c.ok("POST", "/api/advance", map[string]any{"amount": 30000})
	dir.ok("POST", "/api/settings", map[string]any{"adv_week_limit": "0"})
	// закрыть аванс сотруднику
	dir.ok("POST", fmt.Sprintf("/api/users/%d/advance-block", uid), map[string]any{"blocked": true, "reason": "долг по отчёту"})
	if s := c.ok("GET", "/api/advance/me", nil)["state"].(map[string]any); s["status"] != "red" || s["reason"] != "долг по отчёту" {
		t.Errorf("закрыт: %v", s)
	}
	c.no("POST", "/api/advance", map[string]any{"amount": 1000})            // закрытому — нельзя
	emp["apply"].ok("POST", "/api/advance", map[string]any{"amount": 1000}) // другому сотруднику можно
	dir.ok("POST", fmt.Sprintf("/api/users/%d/advance-block", uid), map[string]any{"blocked": false})
	if s := c.ok("GET", "/api/advance/me", nil)["state"].(map[string]any); s["blocked"] != false {
		t.Errorf("открыт снова: %v", s)
	}
}

func TestImportAdvances(t *testing.T) {
	dir, _ := setupTeam(t)
	ms := time.Date(2026, 12, 5, 19, 16, 0, 0, time.Local).UnixMilli()
	file := []byte(fmt.Sprintf(`{"data":{"sales":[],"employees":[{"id":"e1","name":"Сотрудник docs"},{"id":"e2","name":"Құлмаханбет Еркін"}],
		"advanceRequests":[
		{"id":"a1","employeeId":"e1","amount":50000,"requestDate":%d,"paymentDate":%d,"payrollMonth":"2026-12","payrollWeek":"2026-11-30","status":"paid","payoutMethod":"cash","comment":"08.11"},
		{"id":"a2","employeeId":"e2","amount":"100 000","requestDate":%d,"status":"pending"},
		{"employeeId":"e2","amount":1}]}}`, ms, ms, ms))
	st, rep := dir.importTo("/api/advances/import", "app_state.json", file, false)
	if st != 200 || num(rep["total"]) != 2 || num(rep["new"]) != 2 || num(rep["matched"]) != 1 || num(rep["paid"]) != 50000 || len(rep["unmatched"].([]any)) != 1 {
		t.Fatalf("предпросмотр: %d %v", st, rep)
	}
	if n := len(dir.ok("GET", "/api/advances", nil)["rows"].([]any)); n != 0 {
		t.Fatal("предпросмотр записал")
	}
	dir.importTo("/api/advances/import", "app_state.json", file, true)
	a := dir.ok("GET", "/api/advances", nil)
	if n := len(a["rows"].([]any)); n != 2 {
		t.Fatalf("после переноса: %d", n)
	}
	for _, x := range a["rows"].([]any) {
		r := x.(map[string]any)
		if r["name"] == "Құлмаханбет Еркін" && (r["user_id"] != nil || r["status"] != "pending" || num(r["amount"]) != 100000 || r["imported"] != true) {
			t.Errorf("не сотрудник Qoldau: %v", r)
		}
		if r["name"] == "Сотрудник docs" && (r["user_id"] == nil || r["week"] != "2026-11-30" || r["created_at"] != "2026-12-05 19:16:00") {
			t.Errorf("сотрудник Qoldau: %v", r)
		}
	}
	if _, rep = dir.importTo("/api/advances/import", "app_state.json", file, true); num(rep["new"]) != 0 {
		t.Errorf("повтор: %v", rep)
	}
}
