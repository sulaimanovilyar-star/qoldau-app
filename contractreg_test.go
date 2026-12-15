package main

import (
	"fmt"
	"testing"
)

// Реестр договоров: номера с №1, пропуски «не найдены», повторы, файл договора.
func TestContractRegister(t *testing.T) {
	setClock(t, "2026-12-15 11:00:00")
	dir, emp := setupTeam(t)
	deal := func(no, program string) int64 {
		return num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент " + no, "date": "2026-12-01", "contract_no": no, "program": program, "amount": 100})["id"])
	}
	d1 := deal("1", "1")
	deal("2", "4+1")
	deal("№4", "1")
	deal("5", "4+6") // закрытый проект: в «Архиве 4+6 / 6+6»
	d10 := deal("10", "Бакалавриат")
	deal("416/2", "1")
	dir.ok("POST", "/api/deals", map[string]any{"client": "Без номера", "amount": 1})
	// старый повтор из Бугмашины (сейчас программа такой номер не сохранит)
	db.Exec(`INSERT INTO deals(client,date,contract_no,amount,created_at,updated_at) SELECT 'Повтор 10',date,'10',amount,created_at,updated_at FROM deals WHERE id=?`, d10)
	// у сделки №1 договор лежит в документах студента
	res, _ := db.Exec(`INSERT INTO students(name,stage,stage_since,created_at,updated_at) VALUES('Студент Первый',0,?,?,?)`, nowS(), nowS(), nowS())
	sid, _ := res.LastInsertId()
	db.Exec(`UPDATE deals SET student_id=? WHERE id=?`, sid, d1)
	doc := func(student int64, name string) {
		if _, err := db.Exec(`INSERT INTO docs(student_id,slot,version,orig_name,path,size,uploaded_by,uploaded_at) VALUES(?,'contract',1,?,'x',1,1,?)`, student, name, nowS()); err != nil {
			t.Fatal(err)
		}
	}
	doc(sid, "договор.pdf")
	// файлы из Бугмашины без студента: №3 нашёлся по имени, дата в имени — не номер договора
	doc(0, "3 - ДОГОВОР № 3 - Тестов.pdf")
	doc(0, "WhatsApp Image 2026-12-11 at 21.02.54.jpeg")

	r := dir.ok("GET", "/api/deals/register", nil)
	got := ""
	for _, x := range r["rows"].([]any) {
		row := x.(map[string]any)
		n := 0
		if l, ok := row["deals"].([]any); ok {
			n = len(l)
		}
		got += fmt.Sprintf("%v", row["no"])
		if row["to"] != nil {
			got += fmt.Sprintf("-%v", row["to"])
		}
		got += fmt.Sprintf(":%d", n)
		if l, ok := row["loose"].([]any); ok {
			got += fmt.Sprintf("+%d", len(l))
		}
		got += " "
	}
	if want := "1:1 2:1 3:0+1 4:1 5:1 6-9:0 10:2 416/2:1 "; got != want {
		t.Fatalf("строки реестра:\n%s\nа нужно\n%s", got, want)
	}
	for k, want := range map[string]float64{"max": 10, "numbers": 6, "gaps": 5, "dups": 1, "no_number": 1, "no_file": 6} {
		if r[k] != want {
			t.Fatalf("%s = %v, нужно %v", k, r[k], want)
		}
	}
	first := r["rows"].([]any)[0].(map[string]any)["deals"].([]any)[0].(map[string]any)
	if first["file"] != "student" || first["where"] != "main" {
		t.Fatalf("сделка №1: %v", first)
	}
	five := r["rows"].([]any)[4].(map[string]any)["deals"].([]any)[0].(map[string]any)
	if five["where"] != "archive" {
		t.Fatalf("сделка №5 должна быть в архиве 4+6: %v", five)
	}
	// новый договор попадает в реестр сам
	deal("11", "1")
	if r := dir.ok("GET", "/api/deals/register", nil); r["max"] != float64(11) {
		t.Fatalf("новый договор не попал в реестр: %v", r["max"])
	}
	// реестр видит только директор и администратор
	emp["docs"].no("GET", "/api/deals/register", nil)
}
