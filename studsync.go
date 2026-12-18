package main

import (
	"encoding/json"
	"strings"
)

// Синхронизация студента, его сделок и карточки клиента у продажника (Iliyar, 2026-12-18: «эти все изменения должны
// синхронизироваться»). ФИО, телефон и программа — одни и те же в карточке студента, в сделке в «Продажах» и
// в «Моих клиентах» продажника; контакты родителей, вуз, город, набор и пожелание — в студенте и карточке клиента.
// Поменяли в одном месте — меняется и в других.
// Правило: меняем только там, где было то же значение, что и до правки. Другое значение там поставлено нарочно
// (например, клиент в сделке — мама, а не студент) — его не трогаем.
// Программа в сделке заперта (dealcard.go): из карточки студента её меняют только директор и администратор,
// и в сделке остаётся запись «было → стало».
// Номер, дата и сумма договора живут только в сделке: студент показывает их из сделки (fillContracts, syncStudentPrice).
// С облачной CRM компании и с разделом «CRM» (отдельные записи без связи со студентами) не синхронизируется.

// fillContracts: № и дата договора последней сделки студента — самая поздняя дата, при равной — добавленная позже.
// Номер и дата — из одной сделки: из последней, у которой есть номер; номера нет ни у одной — только дата последней
// (по ней список «Студенты» и сортируется: сверху новые договоры).
func fillContracts(list []*Student) {
	if len(list) == 0 {
		return
	}
	by := make(map[int64]*Student, len(list))
	for _, s := range list {
		by[s.ID] = s
	}
	q, args := `SELECT student_id, contract_no, date FROM deals WHERE student_id IS NOT NULL ORDER BY date, id`, []any{}
	if len(list) == 1 {
		q, args = `SELECT student_id, contract_no, date FROM deals WHERE student_id=? ORDER BY date, id`, []any{list[0].ID}
	}
	rows, err := db.Query(q, args...)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var sid int64
		var no, date string
		if rows.Scan(&sid, &no, &date) != nil {
			continue
		}
		if s := by[sid]; s != nil {
			if no = strings.TrimSpace(no); no != "" {
				s.ContractNo, s.ContractDate = no, date
			} else if s.ContractNo == "" {
				s.ContractDate = date
			}
		}
	}
}

// sameVal: в связанной записи стоит то же, что было у правленой (телефоны сравниваются по цифрам).
func sameVal(phone bool, there, old string) bool {
	there, old = strings.TrimSpace(there), strings.TrimSpace(old)
	if there == old {
		return true
	}
	if phone {
		k := phoneKey(there)
		return k != "" && k == phoneKey(old)
	}
	return false
}

// cardPhone: поля карточки клиента (clientForm) с телефонами — сравниваются по цифрам.
var cardPhone = map[string]bool{"phone": true, "mother_phone": true, "father_phone": true}

// syncCards меняет поля карточек клиента продажника (sales_clients.data), где было старое значение.
// ch: ключ карточки → [было, стало].
func syncCards(where string, args []any, ch map[string][2]string) {
	if len(ch) == 0 {
		return
	}
	rows, err := db.Query(`SELECT id, data FROM sales_clients WHERE `+where, args...)
	if err != nil {
		return
	}
	type card struct {
		id   int64
		data string
	}
	var cards []card
	for rows.Next() {
		var c card
		if rows.Scan(&c.id, &c.data) == nil {
			cards = append(cards, c)
		}
	}
	rows.Close()
	for _, c := range cards {
		m := map[string]any{}
		if json.Unmarshal([]byte(c.data), &m) != nil {
			continue
		}
		touched := false
		for k, v := range ch {
			cur, _ := m[k].(string)
			if sameVal(cardPhone[k], cur, v[0]) && strings.TrimSpace(cur) != strings.TrimSpace(v[1]) {
				m[k] = strings.TrimSpace(v[1])
				touched = true
			}
		}
		if touched {
			if b, err := json.Marshal(m); err == nil {
				db.Exec(`UPDATE sales_clients SET data=?, updated_at=? WHERE id=?`, string(b), nowS(), c.id)
			}
		}
	}
}

// syncFromStudent: после правки студента (applyStudent) — его сделки и карточки клиента.
func syncFromStudent(old, now *Student, by *User) {
	if old == nil || now == nil {
		return
	}
	pairs := map[string][2]string{}
	add := func(k, o, n string) {
		if strings.TrimSpace(o) != strings.TrimSpace(n) {
			pairs[k] = [2]string{o, n}
		}
	}
	add("name", old.Name, now.Name)
	add("phone", old.Phone, now.Phone)
	add("mother_name", old.MotherName, now.MotherName)
	add("mother_phone", old.MotherPhone, now.MotherPhone)
	add("father_name", old.FatherName, now.FatherName)
	add("father_phone", old.FatherPhone, now.FatherPhone)
	add("university", old.University, now.University)
	add("city", old.City, now.City)
	add("program", old.Program, now.Program)
	add("intake", old.Intake, now.Intake)
	add("wish", old.Wish, now.Wish)
	if len(pairs) == 0 {
		return
	}
	// сделки студента: клиент, телефон, программа
	type dl struct {
		id                     int64
		client, phone, program string
	}
	var deals []dl
	if rows, err := db.Query(`SELECT id, client, phone, program FROM deals WHERE student_id=?`, now.ID); err == nil {
		for rows.Next() {
			var d dl
			if rows.Scan(&d.id, &d.client, &d.phone, &d.program) == nil {
				deals = append(deals, d)
			}
		}
		rows.Close()
	}
	for _, d := range deals {
		if p, ok := pairs["name"]; ok && sameVal(false, d.client, p[0]) {
			db.Exec(`UPDATE deals SET client=?, updated_at=? WHERE id=?`, strings.TrimSpace(p[1]), nowS(), d.id)
		}
		if p, ok := pairs["phone"]; ok && sameVal(true, d.phone, p[0]) {
			db.Exec(`UPDATE deals SET phone=?, updated_at=? WHERE id=?`, strings.TrimSpace(p[1]), nowS(), d.id)
		}
		// программа в сделке заперта: из карточки студента её меняют только директор и администратор, с записью
		if p, ok := pairs["program"]; ok && by != nil && by.IsDirector() && sameVal(false, d.program, p[0]) && strings.TrimSpace(p[1]) != "" {
			db.Exec(`UPDATE deals SET program=?, updated_at=?, edited=1 WHERE id=?`, strings.TrimSpace(p[1]), nowS(), d.id)
			db.Exec(`INSERT INTO deal_changes(deal_id,field,old,new,by_id,by_name,at) VALUES(?,?,?,?,?,?,?)`,
				d.id, "program", strings.TrimSpace(p[0]), strings.TrimSpace(p[1]), by.ID, by.Name+" (в карточке студента)", nowS())
		}
	}
	syncCards(`student_id=? OR deal_id IN (SELECT id FROM deals WHERE student_id=?)`, []any{now.ID, now.ID}, pairs)
}

// syncFromDeal: после правки сделки (hUpdateDeal) — связанный студент и карточки клиента.
func syncFromDeal(old, now *Deal, by *User) {
	if old == nil || now == nil {
		return
	}
	pairs := map[string][2]string{}
	add := func(k, o, n string) {
		if strings.TrimSpace(o) != strings.TrimSpace(n) && strings.TrimSpace(n) != "" {
			pairs[k] = [2]string{o, n}
		}
	}
	add("name", old.Client, now.Client)
	add("phone", old.Phone, now.Phone)
	add("program", old.Program, now.Program)
	if len(pairs) == 0 {
		return
	}
	if now.StudentID != nil {
		if s, err := loadStudent(*now.StudentID); err == nil {
			col := map[string]string{"name": "name", "phone": "phone", "program": "program"}
			cur := map[string]string{"name": s.Name, "phone": s.Phone, "program": s.Program}
			var what []string
			for _, k := range []string{"name", "phone", "program"} {
				p, ok := pairs[k]
				if ok && sameVal(k == "phone", cur[k], p[0]) {
					db.Exec(`UPDATE students SET `+col[k]+`=?, updated_at=? WHERE id=?`, strings.TrimSpace(p[1]), nowS(), s.ID)
					what = append(what, map[string]string{"name": "ФИО", "phone": "телефон", "program": "программа"}[k])
				}
			}
			if len(what) > 0 && by != nil {
				addHistory(s.ID, by.ID, "Из сделки "+dealLabel(now)+" обновлено: "+strings.Join(what, ", "))
			}
		}
	}
	where, args := `deal_id=?`, []any{now.ID}
	if now.StudentID != nil {
		where, args = `deal_id=? OR student_id=?`, []any{now.ID, *now.StudentID}
	}
	syncCards(where, args, pairs)
}
