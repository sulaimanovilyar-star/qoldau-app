package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func studInList(c *client, path string, id int64) map[string]any {
	for _, x := range c.list(path) {
		if s := x.(map[string]any); num(s["id"]) == id {
			return s
		}
	}
	return nil
}

// Список «Студенты»: справа от имени — № договора последней сделки; сверху — самые новые договоры (Iliyar, 2026-12-18).
func TestStudentsContractNo(t *testing.T) {
	dir, _ := setupTeam(t)
	newDeal := func(client, date, no string) int64 {
		return num(dir.ok("POST", "/api/deals", map[string]any{"client": client, "phone": "+7 700 000 00 01", "amount": 1_000_000, "date": date,
			"program": "Бакалавриат", "contract_no": no, "new_student": true})["id"])
	}
	d1 := newDeal("Арман Первый", "2026-10-01", "101")
	sid := num(dir.ok("GET", fmt.Sprintf("/api/deals/%d", d1), nil)["student_id"])
	// у того же студента договор новее — в списке его номер
	dir.ok("POST", "/api/deals", map[string]any{"client": "Арман Первый", "amount": 500_000, "date": "2026-12-05", "contract_no": "245", "student_id": sid})
	s := studInList(dir, "/api/students", sid)
	if s == nil || s["contract_no"] != "245" || s["contract_date"] != "2026-12-05" {
		t.Fatalf("№ договора в списке: %v", s)
	}
	card := dir.ok("GET", fmt.Sprintf("/api/students/%d", sid), nil)["student"].(map[string]any)
	if card["contract_no"] != "245" {
		t.Fatalf("№ договора в карточке: %v", card["contract_no"])
	}
	// студент без сделки — без номера
	noDeal := num(dir.ok("POST", "/api/students", map[string]any{"name": "Без Договора", "phone": "+7 701 000 00 02"})["id"])
	if s := studInList(dir, "/api/students", noDeal); s == nil || s["contract_no"] != nil {
		t.Fatalf("у студента без сделки номер: %v", s)
	}
}

// Синхронизация: ФИО, телефон и программа студента, сделки и карточки клиента продажника. Меняется только то,
// где было то же значение; программа в сделке — только правкой директора или администратора, с записью «было → стало».
func TestStudentSync(t *testing.T) {
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	did := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Әлиев Санжар", "phone": "+7 701 555 12 34", "amount": 2_000_000, "date": "2026-12-01",
		"program": "Бакалавриат", "contract_no": "300", "new_student": true})["id"])
	sid := num(dir.ok("GET", fmt.Sprintf("/api/deals/%d", did), nil)["student_id"])
	// вторая сделка того же студента: клиент — мама (другое ФИО и телефон) — её не трогаем
	mom := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Әлиева Гүлнар", "phone": "+7 702 555 12 35", "amount": 300_000, "date": "2026-12-02",
		"program": "Языковой курс", "student_id": sid})["id"])
	// карточка клиента продажника, связанная со сделкой
	db.Exec(`INSERT INTO sales_clients(user_id,deal_id,student_id,data,created_at,updated_at,sent_at) VALUES(?,?,?,?,?,?,?)`, ids["director"], did, sid,
		`{"name":"Әлиев Санжар","phone":"87015551234","mother_name":"Әлиева Гүлнар","program":"Бакалавриат","city":"Пекин"}`, nowS(), nowS(), nowS())
	db.Exec(`UPDATE students SET owner_id=? WHERE id=?`, ids["docs"], sid)

	cardData := func() map[string]any {
		var data string
		db.QueryRow(`SELECT data FROM sales_clients WHERE deal_id=?`, did).Scan(&data)
		m := map[string]any{}
		if err := json.Unmarshal([]byte(data), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	deal := func(id int64) map[string]any { return dir.ok("GET", fmt.Sprintf("/api/deals/%d", id), nil) }

	// 1. директор исправил в студенте ФИО, телефон и город
	// (в карточке клиента город был другой — «Пекин», его не трогаем)
	dir.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"name": "Әлиев Санжар Ерланұлы", "phone": "+7 707 111 22 33", "city": "Шанхай"})
	if d := deal(did); d["client"] != "Әлиев Санжар Ерланұлы" || d["phone"] != "+7 707 111 22 33" {
		t.Fatalf("сделка не обновилась: %v %v", d["client"], d["phone"])
	}
	if d := deal(mom); d["client"] != "Әлиева Гүлнар" || d["phone"] != "+7 702 555 12 35" {
		t.Fatalf("сделку мамы тронули: %v %v", d["client"], d["phone"])
	}
	if c := cardData(); c["name"] != "Әлиев Санжар Ерланұлы" || c["phone"] != "+7 707 111 22 33" || c["city"] != "Пекин" || c["mother_name"] != "Әлиева Гүлнар" {
		t.Fatalf("карточка клиента: %v", c)
	}

	// 2. сотрудник сбора документов поменял программу — в сделке программа заперта, не меняется
	emp["docs"].ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"program": "Магистратура"})
	if d := deal(did); d["program"] != "Бакалавриат" {
		t.Fatalf("сотрудник поменял запертую программу сделки: %v", d["program"])
	}
	// директор поменял программу — в сделке тоже, с записью «было → стало»
	dir.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"program": "Бакалавриат"}) // вернуть как в сделке
	dir.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"program": "Бакалавриат, 4 года"})
	d := deal(did)
	if d["program"] != "Бакалавриат, 4 года" {
		t.Fatalf("программа сделки после правки директора: %v", d["program"])
	}
	if ch, _ := d["changes"].([]any); len(ch) == 0 || ch[0].(map[string]any)["field"] != "program" {
		t.Fatalf("нет записи об изменении программы: %v", d["changes"])
	}

	// 3. исправили телефон в сделке — у студента и в карточке клиента тоже, в истории студента запись
	dir.ok("PATCH", fmt.Sprintf("/api/deals/%d", did), map[string]any{"phone": "+7 777 000 11 22"})
	st := dir.ok("GET", fmt.Sprintf("/api/students/%d", sid), nil)
	if st["student"].(map[string]any)["phone"] != "+7 777 000 11 22" {
		t.Fatalf("телефон студента из сделки: %v", st["student"].(map[string]any)["phone"])
	}
	if c := cardData(); c["phone"] != "+7 777 000 11 22" {
		t.Fatalf("телефон в карточке клиента из сделки: %v", c["phone"])
	}
	found := false
	for _, h := range st["history"].([]any) {
		if txt, _ := h.(map[string]any)["text"].(string); len(txt) > 0 && strings.Contains(txt, "Из сделки") && strings.Contains(txt, "телефон") {
			found = true
		}
	}
	if !found {
		t.Fatalf("в истории студента нет записи о телефоне из сделки: %v", st["history"])
	}
}

// Доступ к «Студентам» по каждому сотруднику: только свои / смотреть всех / смотреть и менять всех, отдельно — деньги.
// Учётка «Администратор» прикрепляет любой документ и удаляет документы в карточке.
func TestStudAccessLevels(t *testing.T) {
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	// студент сотрудника сбора документов со сделкой
	did := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Чужой Студент", "phone": "+7 700 123 45 67", "amount": 1_500_000, "date": "2026-12-01",
		"contract_no": "500", "first_payment": 500_000, "new_student": true})["id"])
	sid := num(dir.ok("GET", fmt.Sprintf("/api/deals/%d", did), nil)["student_id"])
	db.Exec(`UPDATE students SET owner_id=? WHERE id=?`, ids["docs"], sid)

	apply := emp["apply"] // чужой для этого студента сотрудник
	path := fmt.Sprintf("/api/students/%d", sid)
	setAccess := func(body map[string]any) {
		dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["apply"]), body)
	}

	// только свои: карточку не открыть
	apply.no("GET", path, nil)
	// смотреть всех: открыть можно, менять и загружать нельзя, денег не видно
	setAccess(map[string]any{"see_all": true, "stud_edit": false, "stud_money": false})
	card := apply.ok("GET", path, nil)
	if card["view_only"] != true || card["stud_edit"] != false || card["deals"] != nil {
		t.Fatalf("смотреть всех: %v %v %v", card["view_only"], card["stud_edit"], card["deals"])
	}
	if s := studInList(apply, "/api/students?scope=all", sid); s == nil || num(s["price"]) != 0 || s["pay"] != nil || s["contract_no"] != "500" {
		t.Fatalf("смотреть всех, список: %v", s)
	}
	apply.no("PATCH", path, map[string]any{"phone": "+7 700 000 00 99"})
	if code, _ := apply.upload(sid, "b0", "pass.pdf", []byte("%PDF-1.4 x")); code < 400 {
		t.Fatalf("смотреть всех: загрузка %d", code)
	}
	// смотреть и менять всех: данные и документы — да; договор без «видит деньги» — нет
	setAccess(map[string]any{"see_all": true, "stud_edit": true})
	card = apply.ok("GET", path, nil)
	if card["view_only"] != false || card["stud_edit"] != true || card["up_all"] != true || card["doc_del"] != false || card["can_act"] != false {
		t.Fatalf("менять всех: %v", card)
	}
	apply.ok("PATCH", path, map[string]any{"phone": "+7 700 000 00 99"})
	if code, m := apply.upload(sid, "b0", "pass.pdf", []byte("%PDF-1.4 x")); code != 200 {
		t.Fatalf("менять всех: загрузка %d %v", code, m)
	}
	if code, _ := apply.upload(sid, "contract", "dog.pdf", []byte("%PDF-1.4 x")); code != 403 {
		t.Fatalf("договор без права на деньги: %d", code)
	}
	// видит деньги: сумма, оплата и сделки, договор можно прикрепить
	setAccess(map[string]any{"stud_money": true})
	if s := studInList(apply, "/api/students?scope=all", sid); s == nil || num(s["price"]) != 1_500_000 || num(s["paid"]) != 500_000 {
		t.Fatalf("видит деньги, список: %v", s)
	}
	if card = apply.ok("GET", path, nil); card["deals"] == nil {
		t.Fatal("видит деньги: нет сделок в карточке")
	}
	if code, _ := apply.upload(sid, "contract", "dog.pdf", []byte("%PDF-1.4 x")); code != 200 {
		t.Fatalf("договор с правом на деньги: %d", code)
	}
	// «Готово» и этапы — работа ответственного, не «менять всех»
	apply.no("POST", fmt.Sprintf("/api/students/%d/done", sid), map[string]any{})
	// снять «смотреть всех» — «менять всех» снимается тоже
	setAccess(map[string]any{"see_all": false})
	var se int
	db.QueryRow(`SELECT stud_edit FROM users WHERE id=?`, ids["apply"]).Scan(&se)
	if se != 0 {
		t.Fatal("«менять всех» осталось без «смотреть всех»")
	}
	apply.no("GET", path, nil)
	// в «Журнале» — кто и какой доступ дал
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Изменил доступ к «Студентам»'`).Scan(&n)
	if n < 4 {
		t.Fatalf("записей о доступе в журнале: %d", n)
	}

	// директор: прикрепить в «Документах» — как раньше (через этап), удалить в карточке — нет; администратор — да
	if c := dir.ok("GET", path, nil); c["up_all"] != false || c["doc_del"] != false {
		t.Fatalf("директор: %v %v", c["up_all"], c["doc_del"])
	}
	dir.ok("POST", "/api/users", map[string]any{"login": "adm2", "name": "Админ Тест", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, dir.srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm2", "password": "Adm-test-2026x"})
	if c := adm.ok("GET", path, nil); c["up_all"] != true || c["doc_del"] != true {
		t.Fatalf("администратор: %v %v", c["up_all"], c["doc_del"])
	}
}
