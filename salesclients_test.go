package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Путь клиента от продажника: данные → договор и чеки → «Отправить в сбор документов» → обычный студент.
func TestSalesClientFlow(t *testing.T) {
	setClock(t, "2026-12-14 11:00:00")
	dir, emp := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	s2 := addSeller(t, dir, "bota2", "Ботагоз Пробная")
	did := num(s1.ok("POST", "/api/my/deals", map[string]any{"client": "Тестов Клиент", "phone": "+7 700 000 00 01", "amount": 1_000_000, "date": "2026-12-14", "first_payment": 500_000})["id"])
	var pid int64
	for _, x := range s1.ok("GET", "/api/my/sales", nil)["deals"].([]any) {
		if d := x.(map[string]any); num(d["id"]) == did {
			pid = num(d["payments"].([]any)[0].(map[string]any)["id"])
		}
	}
	if pid == 0 {
		t.Fatal("нет оплаты в сделке")
	}
	attach := func(c *client, name string) int64 {
		code, m := c.uploadFile("/api/attachments", name, []byte("%PDF-1.4 тест"))
		if code != 200 {
			t.Fatalf("загрузка %s: %d %v", name, code, m)
		}
		return num(m["id"])
	}

	// черновик клиента
	form := map[string]any{"name": "Тестов Клиент", "phone": "+7 700 000 00 01", "mother_name": "Мама Тестова", "wish": "общежитие на двоих", "kandas": true, "deal_id": did}
	cid := num(s1.ok("POST", "/api/my/clients", form)["id"])
	cp := fmt.Sprintf("/api/my/clients/%d", cid)

	// чужой продажник и другие отделы черновик не видят и не трогают
	if _, _, l := s2.do("GET", "/api/my/clients", nil); len(l) != 0 {
		t.Fatalf("Ботагоз видит чужих клиентов: %v", l)
	}
	s2.no("PATCH", cp, form)
	s2.no("POST", cp+"/send", nil)
	s2.no("POST", "/api/my/clients", map[string]any{"name": "x", "deal_id": did}) // чужая сделка
	emp["docs"].no("GET", "/api/my/clients", nil)
	s1.no("POST", "/api/my/clients", map[string]any{"name": "Дубль", "deal_id": did}) // сделка уже выбрана
	if b, _ := json.Marshal(emp["docs"].list("/api/students")); strings.Contains(string(b), "Тестов") {
		t.Fatal("черновик не должен попадать в сбор документов до отправки")
	}

	// без договора и чека не отправить
	if m := s1.no("POST", cp+"/send", nil); !strings.Contains(m, "договор") || !strings.Contains(m, "чек") {
		t.Fatalf("подсказка: %s", m)
	}
	contract := attach(s1, "договор.pdf")
	s2.no("POST", cp+"/files", map[string]any{"attachment_id": contract, "type": "contract"})
	s1.ok("POST", cp+"/files", map[string]any{"attachment_id": contract, "type": "contract"})
	s1.no("POST", cp+"/files", map[string]any{"attachment_id": contract, "type": "contract"}) // второй раз тот же файл — нет
	if m := s1.no("POST", cp+"/send", nil); !strings.Contains(m, "чек") {
		t.Fatalf("без чека: %s", m)
	}

	// фото чека к оплате в сделке
	rec := attach(s1, "чек.pdf")
	s2.no("POST", fmt.Sprintf("/api/deals/%d/payments/%d/receipt", did, pid), map[string]any{"attachment_id": attach(s2, "x.pdf")})
	s1.ok("POST", fmt.Sprintf("/api/deals/%d/payments/%d/receipt", did, pid), map[string]any{"attachment_id": rec})
	if code, _, _ := s1.do("GET", fmt.Sprintf("/api/attachments/%d", rec), nil); code == 404 { // 403 — PDF открывается только внутри программы, но доступ есть
		t.Fatalf("продажник не видит свой чек: %d", code)
	}
	for _, c := range []*client{s2, emp["docs"]} {
		if code, _, _ := c.do("GET", fmt.Sprintf("/api/attachments/%d", contract), nil); code != 404 {
			t.Fatalf("договор черновика виден чужому: %d", code)
		}
	}
	if r := s1.ok("GET", fmt.Sprintf("/api/deals/%d/receipts", did), nil); len(r[fmt.Sprint(pid)].([]any)) != 1 {
		t.Fatalf("чеки сделки: %v", r)
	}
	s2.no("GET", fmt.Sprintf("/api/deals/%d/receipts", did), nil)

	// отправка
	r := s1.ok("POST", cp+"/send", nil)
	sid := num(r["student_id"])
	if r["warning"] != nil {
		t.Fatalf("предупреждение: %v", r["warning"])
	}
	s1.no("POST", cp+"/send", nil)
	s1.no("PATCH", cp, form)
	s1.no("DELETE", cp, nil)

	// сбор документов получил обычного студента с данными, договором и чеком
	st := student(emp["docs"], sid)
	s := stu(st)
	if s["wish"] != "общежитие на двоих" || s["kandas"] != true || s["manager"] != "Асель Тестова" || num(s["stage"]) != StDocs {
		t.Fatalf("студент: %v", s)
	}
	slots := map[string]int{}
	for _, x := range st["docs"].([]any) {
		slots[x.(map[string]any)["slot"].(string)]++
	}
	if slots["contract"] != 1 || slots["receipt"] != 1 {
		t.Fatalf("документы студента: %v", slots)
	}
	if d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", did), nil); num(d["student_id"]) != sid {
		t.Fatalf("сделка не привязана: %v", d["student_id"])
	}
	// продажник карточку студента не открывает, а в «Моих клиентах» видит этап
	if code, _, _ := s1.do("GET", fmt.Sprintf("/api/students/%d", sid), nil); code != 404 {
		t.Fatalf("продажник открыл карточку студента: %d", code)
	}
	_, _, l := s1.do("GET", "/api/my/clients", nil)
	if len(l) != 1 || l[0].(map[string]any)["stage"] != "Сбор документов" {
		t.Fatalf("мои клиенты: %v", l)
	}
	// чек, прикреплённый после отправки, сразу попадает в документы студента
	s1.ok("POST", cp+"/files", map[string]any{"attachment_id": attach(s1, "чек2.pdf"), "type": "receipt"})
	n := 0
	for _, x := range student(emp["docs"], sid)["docs"].([]any) {
		if x.(map[string]any)["slot"] == "receipt" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("второй чек: %d", n)
	}

	// черновик можно удалить
	c2 := num(s1.ok("POST", "/api/my/clients", map[string]any{"name": "Передумал"})["id"])
	f2 := attach(s1, "д.pdf")
	s1.ok("POST", fmt.Sprintf("/api/my/clients/%d/files", c2), map[string]any{"attachment_id": f2, "type": "contract"})
	s1.ok("DELETE", fmt.Sprintf("/api/my/clients/%d", c2), nil)
	if code, _, _ := s1.do("GET", fmt.Sprintf("/api/attachments/%d", f2), nil); code != 404 {
		t.Fatalf("файл удалённого черновика остался: %d", code)
	}
}
