package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// Карточка сделки (dealcard.go): запертые поля, история суммы, «Разбить на 2 / 3», график из договора.

func dealChanges(t *testing.T, c *client, id int64) []map[string]any {
	t.Helper()
	out := []map[string]any{}
	for _, x := range c.ok("GET", fmt.Sprintf("/api/deals/%d", id), nil)["changes"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func TestDealLockedFields(t *testing.T) {
	dir, emp := setupTeam(t)
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Замкова Айгерим", "phone": "+7 700 000 00 11", "date": "2026-12-01",
		"contract_no": "901", "program": "Бакалавриат", "amount": 1_500_000})["id"])
	path := fmt.Sprintf("/api/deals/%d", id)
	if ch := dealChanges(t, dir, id); len(ch) != 0 {
		t.Fatalf("у новой сделки нет изменений: %v", ch)
	}
	// окно сделки сохраняет все поля сразу: те же значения — не изменение
	dir.ok("PATCH", path, map[string]any{"client": "Замкова Айгерим Болатовна", "phone": "+7 700 000 00 12", "date": "2026-12-01",
		"contract_no": "901", "program": "Бакалавриат", "amount": 1_500_000, "note": "заметка"})
	if ch := dealChanges(t, dir, id); len(ch) != 0 {
		t.Fatalf("ФИО, телефон и заметка — не запертые поля, записей быть не должно: %v", ch)
	}
	// дата, номер и программа без «Исправить» не меняются
	for f, v := range map[string]any{"date": "2026-12-02", "contract_no": "902", "program": "1"} {
		if m := dir.no("PATCH", path, map[string]any{f: v}); !strings.Contains(m, "Исправить") {
			t.Fatalf("%s поменялся без «Исправить»: %q", f, m)
		}
	}
	d := dir.ok("GET", path, nil)
	if d["date"] != "2026-12-01" || d["contract_no"] != "901" || d["program"] != "Бакалавриат" {
		t.Fatalf("запертые поля изменились: %v %v %v", d["date"], d["contract_no"], d["program"])
	}
	// отказ в одном поле не записывает остальные (всё в одной транзакции)
	dir.no("PATCH", path, map[string]any{"amount": 1, "date": "2026-12-02"})
	if d := dir.ok("GET", path, nil); num(d["amount"]) != 1_500_000 {
		t.Fatalf("сумма записалась вместе с отклонённой датой: %v", d["amount"])
	}
	// сумма меняется, изменение остаётся с автором
	dir.ok("PATCH", path, map[string]any{"amount": 1_200_000})
	ch := dealChanges(t, dir, id)
	if len(ch) != 1 || ch[0]["field"] != "amount" || ch[0]["old"] != "1500000" || ch[0]["new"] != "1200000" || ch[0]["by"] == "" || ch[0]["at"] == "" {
		t.Fatalf("запись об изменении суммы: %v", ch)
	}
	// «Исправить»: номер и дата меняются, каждое исправление записано, новые — сверху
	dir.ok("PATCH", path, map[string]any{"contract_no": "903", "date": "2026-11-30", "fix": true})
	ch = dealChanges(t, dir, id)
	if len(ch) != 3 {
		t.Fatalf("после исправления должно быть 3 записи: %v", ch)
	}
	seen := map[string]bool{}
	for _, c := range ch[:2] {
		seen[fmt.Sprint(c["field"], ":", c["old"], "→", c["new"])] = true
	}
	if !seen["contract_no:901→903"] || !seen["date:2026-12-01→2026-11-30"] {
		t.Fatalf("исправления записаны не так: %v", ch)
	}
	// у сделки без номера номер можно вписать один раз, без «Исправить» и без записи
	empty := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Безномеров", "amount": 100_000})["id"])
	ep := fmt.Sprintf("/api/deals/%d", empty)
	if no := dir.ok("GET", ep, nil)["contract_no"]; no != "" {
		t.Skipf("сделка без номера получила номер %v — проверка заполнения пустого поля не нужна", no)
	}
	dir.ok("PATCH", ep, map[string]any{"contract_no": "904", "program": "1"})
	if ch := dealChanges(t, dir, empty); len(ch) != 0 {
		t.Fatalf("заполнение пустых полей — не исправление: %v", ch)
	}
	dir.no("PATCH", ep, map[string]any{"contract_no": "905"})
	// сотрудники сделку не правят вовсе
	emp["docs"].no("PATCH", path, map[string]any{"amount": 1, "fix": true})
}

func TestDealPlanSplit(t *testing.T) {
	dir, emp := setupTeam(t)
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Графикова Дана", "date": "2026-12-10", "amount": 900_000, "first_payment": 100_000})["id"])
	path := fmt.Sprintf("/api/deals/%d", id)
	split := path + "/plan-split"
	dir.no("POST", split, map[string]any{"parts": 4, "first": "2027-01-31"})
	dir.no("POST", split, map[string]any{"parts": 3, "first": "вчера"})
	emp["docs"].no("POST", split, map[string]any{"parts": 3, "first": "2027-01-31"})
	dir.ok("POST", split, map[string]any{"parts": 3, "first": "2027-01-31"})
	d := dir.ok("GET", path, nil)
	plan := d["plan_status"].([]any)
	if len(plan) != 3 || num(d["unscheduled"]) != 0 {
		t.Fatalf("график: %v, без даты %v", plan, d["unscheduled"])
	}
	want := []struct {
		due string
		sum int64
	}{{"2027-01-31", 266_000}, {"2027-02-28", 266_000}, {"2027-03-31", 268_000}}
	for i, w := range want {
		p := plan[i].(map[string]any)
		if p["due"] != w.due || num(p["amount"]) != w.sum {
			t.Fatalf("пункт %d: %v %v, ждали %s %d", i+1, p["due"], p["amount"], w.due, w.sum)
		}
	}
	if !strings.Contains(fmt.Sprint(plan[2].(map[string]any)["note"]), "последний") {
		t.Fatalf("последний платёж не подписан: %v", plan[2])
	}
	// весь долг уже в графике — второй раз не делится
	if m := dir.no("POST", split, map[string]any{"parts": 2, "first": "2027-01-31"}); !strings.Contains(m, "уже в графике") {
		t.Fatalf("повторная разбивка: %q", m)
	}
	// на 2: 31 января → 28 февраля, суммы без копеек, последний — остаток
	id2 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Двоева", "date": "2026-12-10", "amount": 1_000_001})["id"])
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/plan-split", id2), map[string]any{"parts": 2, "first": "2027-01-31"})
	p2 := dir.ok("GET", fmt.Sprintf("/api/deals/%d", id2), nil)["plan_status"].([]any)
	if len(p2) != 2 || num(p2[0].(map[string]any)["amount"]) != 500_000 || num(p2[1].(map[string]any)["amount"]) != 500_001 || p2[1].(map[string]any)["due"] != "2027-02-28" {
		t.Fatalf("разбивка на 2: %v", p2)
	}
}

func TestAddMonthsDay(t *testing.T) {
	for _, c := range [][3]string{{"2027-01-31", "1", "2027-02-28"}, {"2028-01-31", "1", "2028-02-29"}, {"2026-12-15", "1", "2027-01-15"}, {"2026-11-30", "2", "2027-01-30"}, {"2026-08-31", "1", "2026-09-30"}} {
		var n int
		fmt.Sscan(c[1], &n)
		if got := addMonthsDay(c[0], n); got != c[2] {
			t.Errorf("%s + %d мес. = %s, ждали %s", c[0], n, got, c[2])
		}
	}
}

func TestBachelorContractMakesPlan(t *testing.T) {
	dir, _ := setupTeam(t)
	setTestReq(dir) // без реквизитов ИП договор не сохраняется
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Тестова Айгерим Болатовна", "date": "2026-12-11", "program": "Бакалавриат", "amount": 1_250_000})["id"])
	path := fmt.Sprintf("/api/deals/%d", id)
	f := fullFields() // три платежа: 500 000 до 11.12.2026, 400 000 до 01.02.2027, 350 000 до 01.05.2027
	r := dir.ok("POST", "/api/contracts", map[string]any{"template": "bachelor", "deal_id": id, "fields": f})
	if r["plan"] != "made" {
		t.Fatalf("договор с тремя платежами должен составить график: %v", r)
	}
	plan := dir.ok("GET", path, nil)["plan_status"].([]any)
	if len(plan) != 3 {
		t.Fatalf("график из договора: %v", plan)
	}
	for i, w := range []struct {
		due string
		sum int64
	}{{"2026-12-11", 500_000}, {"2027-02-01", 400_000}, {"2027-05-01", 350_000}} {
		p := plan[i].(map[string]any)
		if p["due"] != w.due || num(p["amount"]) != w.sum {
			t.Fatalf("пункт %d: %v %v", i+1, p["due"], p["amount"])
		}
	}
	// исправленный договор заменяет свой график, а не добавляет второй
	f.B2, f.B3 = 300_000, 450_000
	dir.ok("POST", "/api/contracts", map[string]any{"id": num(r["id"]), "template": "bachelor", "deal_id": id, "fields": f})
	plan = dir.ok("GET", path, nil)["plan_status"].([]any)
	if len(plan) != 3 || num(plan[1].(map[string]any)["amount"]) != 300_000 {
		t.Fatalf("после исправления договора график должен замениться: %v", plan)
	}
	// новый договор по той же сделке тоже заменяет
	dir.ok("POST", "/api/contracts", map[string]any{"template": "bachelor", "deal_id": id, "fields": f})
	if plan = dir.ok("GET", path, nil)["plan_status"].([]any); len(plan) != 3 {
		t.Fatalf("второй договор по сделке задвоил график: %v", plan)
	}
	// график, вписанный руками, договор не трогает
	id2 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Ручнова", "date": "2026-12-11", "amount": 1_250_000})["id"])
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id2), map[string]any{"kind": "plan", "date": "2027-03-01", "amount": 1_250_000})
	if r := dir.ok("POST", "/api/contracts", map[string]any{"template": "bachelor", "deal_id": id2, "fields": f}); r["plan"] != "manual" {
		t.Fatalf("ручной график: %v", r)
	}
	if plan := dir.ok("GET", fmt.Sprintf("/api/deals/%d", id2), nil)["plan_status"].([]any); len(plan) != 1 {
		t.Fatalf("ручной график изменился: %v", plan)
	}
	// договор без разбивки (языковая программа) график не составляет
	id3 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Языкова", "date": "2026-12-11", "amount": 1_250_000})["id"])
	if r := dir.ok("POST", "/api/contracts", map[string]any{"template": "lang1", "deal_id": id3, "fields": f}); r["plan"] != "" {
		t.Fatalf("языковой договор: %v", r)
	}
}

// Поиск сделки («Продажи», строка «Из сделки» в «Договорах»): «№115», телефон цифрами, с 8 или +7; точный номер — первым.
func TestDealSearchNumberAndPhone(t *testing.T) {
	dir, _ := setupTeam(t)
	dir.ok("POST", "/api/deals", map[string]any{"client": "Первая Клиентка", "phone": "+7 (701) 123-45-67", "contract_no": "1150", "date": "2026-12-01", "amount": 1})
	dir.ok("POST", "/api/deals", map[string]any{"client": "Вторая Клиентка", "phone": "87025556677", "contract_no": "115", "date": "2026-11-01", "amount": 1})
	find := func(q string) []string {
		var out []string
		for _, x := range dir.ok("GET", "/api/deals?mode=all&q="+url.QueryEscape(q), nil)["deals"].([]any) {
			out = append(out, fmt.Sprint(x.(map[string]any)["contract_no"]))
		}
		return out
	}
	if r := find("№115"); len(r) != 2 || r[0] != "115" {
		t.Fatalf("«№115»: %v (точный номер должен быть первым)", r)
	}
	if r := find("115"); len(r) != 2 || r[0] != "115" {
		t.Fatalf("«115»: %v", r)
	}
	for _, q := range []string{"87011234567", "7011234567", "+7 701 123 45 67"} {
		if r := find(q); len(r) != 1 || r[0] != "1150" {
			t.Fatalf("телефон %q: %v", q, r)
		}
	}
	if r := find("+77025556677"); len(r) != 1 || r[0] != "115" {
		t.Fatalf("телефон с +7 при записанном с 8: %v", r)
	}
}

// «Не привязывать к сделке» у сохранённого договора снимает связь, а квитанция — не файл договора в реестре.
func TestContractUnlinkAndReceipt(t *testing.T) {
	dir, _ := setupTeam(t)
	setTestReq(dir)
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Тестова Айгерим Болатовна", "contract_no": "Q-17", "date": "2026-12-11", "amount": 1_250_000})["id"])
	r := dir.ok("POST", "/api/contracts", map[string]any{"template": "lang1", "deal_id": id, "fields": fullFields()})
	linked := func() bool {
		for _, x := range dir.list("/api/contracts") {
			if c := x.(map[string]any); num(c["id"]) == num(r["id"]) {
				return c["deal_id"] != nil
			}
		}
		t.Fatal("договор пропал из истории")
		return false
	}
	if !linked() {
		t.Fatal("договор из сделки должен быть связан с ней")
	}
	dir.ok("POST", "/api/contracts", map[string]any{"id": num(r["id"]), "template": "lang1", "unlink": true, "fields": fullFields()})
	if linked() {
		t.Fatal("«Не привязывать к сделке» не сняло связь")
	}
	// только квитанция по сделке — в реестре у сделки по-прежнему «нет файла»
	id2 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Квитанцева", "contract_no": "77", "date": "2026-12-11", "amount": 100, "first_payment": 50})["id"])
	f := fullFields()
	f.RefContractNo = "77"
	dir.ok("POST", "/api/contracts", map[string]any{"template": "receipt", "deal_id": id2, "fields": f})
	for _, row := range dir.ok("GET", "/api/deals/register", nil)["rows"].([]any) {
		m := row.(map[string]any)
		if m["no"] != "77" || m["deals"] == nil {
			continue
		}
		for _, d := range m["deals"].([]any) {
			if file := d.(map[string]any)["file"]; file == "made" {
				t.Fatalf("квитанция засчитана как файл договора: %v", d)
			}
		}
	}
}
