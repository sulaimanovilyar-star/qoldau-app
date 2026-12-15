package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// Поиск вверху программы: по ФИО студента (казахские буквы как русские), по № договора и телефону; только директор и админ.
func TestSearchStudentAndContract(t *testing.T) {
	setClock(t, "2026-12-15 12:00:00")
	dir, emp := setupTeam(t)
	sid := num(dir.ok("POST", "/api/students", map[string]any{"name": "Тестова Айгерім Ерланқызы", "phone": "+7 700 111 22 33"})["id"])
	d1 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Тестов Ерлан Плательщик", "contract_no": "592", "amount": 1000, "date": "2026-11-20"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/link", d1), map[string]any{"student_id": sid})
	dir.ok("POST", "/api/deals", map[string]any{"client": "Другой Клиент", "contract_no": "5920", "amount": 1000, "date": "2026-12-01"})
	dir.ok("POST", "/api/deals", map[string]any{"client": "Третий Клиент", "contract_no": "15", "amount": 1000, "date": "2026-12-02"})

	find := func(c *client, q string) (st, dl []map[string]any) {
		r := c.ok("GET", "/api/search?q="+url.QueryEscape(q), nil)
		for _, x := range r["students"].([]any) {
			st = append(st, x.(map[string]any))
		}
		for _, x := range r["deals"].([]any) {
			dl = append(dl, x.(map[string]any))
		}
		return
	}
	// ФИО студента, «и» вместо «і», слова в другом порядке
	st, dl := find(dir, "айгерим тестова")
	if len(st) != 1 || num(st[0]["id"]) != sid || len(dl) != 1 || num(dl[0]["id"]) != d1 {
		t.Fatalf("по ФИО студента: %v / %v", st, dl)
	}
	if c := st[0]["contracts"].([]any); len(c) != 1 || c[0] != "592" {
		t.Fatalf("договоры студента: %v", c)
	}
	// № договора: точное совпадение первым, потом начинающиеся так же
	st, dl = find(dir, "№592")
	if len(dl) != 2 || num(dl[0]["id"]) != d1 || len(st) != 1 || num(st[0]["id"]) != sid {
		t.Fatalf("по номеру договора: %v / %v", st, dl)
	}
	// телефон
	if st, _ = find(dir, "7001112233"); len(st) != 1 {
		t.Fatalf("по телефону: %v", st)
	}
	// одна буква — ничего не ищем
	if st, dl = find(dir, "т"); len(st)+len(dl) != 0 {
		t.Fatal("поиск по одной букве")
	}
	// в «Продажах» сделка находится и по ФИО привязанного студента
	r := dir.ok("GET", "/api/deals?mode=all&q="+url.QueryEscape("Айгерим"), nil)
	b, _ := json.Marshal(r["deals"])
	if !strings.Contains(string(b), "Тестов Ерлан Плательщик") {
		t.Fatalf("«Продажи» не нашли сделку по ФИО студента: %s", b)
	}
	// сотрудникам поиск по всей базе закрыт
	emp["docs"].no("GET", "/api/search?q=592", nil)
}
