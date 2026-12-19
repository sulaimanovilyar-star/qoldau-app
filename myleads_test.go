package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Продажник видит и меняет только своих клиентов; новый лид при открытии сам переходит в «В работе».
func TestMyLeads(t *testing.T) {
	clock := setClock(t, "2026-12-14 10:00:00")
	dir, emp := setupTeam(t)
	c, ids, _ := slTeam(t, dir)
	rop, s1, s2 := c["ropa"], c["sela1"], c["sela2"]
	a, b, w := slAdd(t, rop, "", "+77000001241", 0), slAdd(t, rop, "Секретный Клиент", "+77000009999", 0), slAdd(t, rop, "Ждёт Раздачи", "+77000008888", 0)
	give := func(id, from int64, to string) {
		t.Helper()
		rop.ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": id, "from": from}}, "seller": ids[to]})
	}
	give(a, 0, "sela1")
	give(b, 0, "sela2")
	list := func(x *client, q string) []any {
		t.Helper()
		return x.ok("GET", "/api/my/leads?"+q, nil)["rows"].([]any)
	}
	p := func(id int64, act string) string { return fmt.Sprintf("/api/my/leads/%d%s", id, act) }

	eq(t, "новый у продажника", len(list(s1, "status=new")), 1)
	eq(t, "число у пункта меню", num(s1.ok("GET", "/api/inbox", nil)["leads"]), 1)
	raw, _ := json.Marshal([]any{s1.ok("GET", "/api/my/leads?status=new", nil), s1.ok("GET", "/api/my/leads?q=7000000", nil), s1.ok("GET", "/api/my/leads?q=секрет", nil)})
	if strings.Contains(string(raw), "Секретный") || strings.Contains(string(raw), "Ждёт Раздачи") {
		t.Fatalf("видны чужие клиенты: %s", raw)
	}
	// чужой и не розданный — не открыть и не изменить
	for _, id := range []int64{b, w, 99999} {
		s1.no("POST", p(id, "/open"), nil)
		s1.no("POST", p(id, "/status"), map[string]any{"status": "won"})
		s1.no("PATCH", p(id, ""), map[string]any{"name": "x"})
	}
	s1.no("GET", fmt.Sprintf("/api/leads/%d", a), nil) // экран руководителя продажнику закрыт и для своего лида
	for _, x := range []*client{emp["docs"], dir} {
		x.no("GET", "/api/my/leads", nil)
		x.no("POST", p(a, "/open"), nil)
	}

	// директор под учёткой продажника: посмотрел, но лид за него не открыл
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", ids["sela1"]), nil)
	dir.ok("POST", p(a, "/open"), nil)
	dir.ok("POST", "/api/login-as/back", nil)
	eq(t, "после директора всё ещё новый", len(list(s1, "status=new")), 1)

	// открыл — сам в «В работе»
	l := s1.ok("POST", p(a, "/open"), nil)["lead"].(map[string]any)
	if l["status"] != "work" || l["phone"] != "+7 700 000 12 41" {
		t.Fatalf("после открытия: %v", l)
	}
	eq(t, "новых нет", len(list(s1, "status=new")), 0)
	eq(t, "в работе", len(list(s1, "status=work")), 1)
	eq(t, "число погасло", num(s1.ok("GET", "/api/inbox", nil)["leads"]), 0)
	s1.ok("PATCH", p(a, ""), map[string]any{"name": "  Дамир   Оразов "})
	s1.no("PATCH", p(a, ""), map[string]any{"name": "  "})
	eq(t, "нашёлся по имени", len(list(s1, "q=дамир")), 1)
	clock("2026-12-14 11:00:00")
	s1.ok("POST", p(a, "/status"), map[string]any{"status": "push"})
	s1.no("POST", p(a, "/status"), map[string]any{"status": "new"})
	m := s1.ok("GET", "/api/my/leads?status=push", nil)
	if m["counts"].(map[string]any)["push"] != float64(1) || len(m["rows"].([]any)) != 1 || len(m["statuses"].([]any)) != 10 {
		t.Fatalf("дожим: %v", m)
	}
	// руководитель передал другому: у первого пропал, у второго новый, после открытия — прежний статус
	give(a, ids["sela1"], "sela2")
	if msg := s1.no("POST", p(a, "/status"), map[string]any{"status": "won"}); !strings.Contains(msg, "передал") {
		t.Fatalf("переданный лид: %q", msg)
	}
	eq(t, "у второго два новых", len(list(s2, "status=new")), 2)
	eq(t, "статус сохранился", s2.ok("POST", p(a, "/open"), nil)["lead"].(map[string]any)["status"], any("push"))
	// руководитель взял лид себе
	db.Exec(`UPDATE users SET rop_sells=1 WHERE role='rop'`) // стоит галочка «Тоже продаёт»
	give(w, 0, "ropa")
	eq(t, "свой лид руководителя", len(list(rop, "status=new")), 1)
	eq(t, "число руководителю: свой новый", num(rop.ok("GET", "/api/inbox", nil)["leads"]), 1)
	if !netOfficeOnly("/api/my/leads") || !netOfficeOnly("/api/my/leads/5/open") {
		t.Fatal("свои лиды из дома закрыты")
	}
}
