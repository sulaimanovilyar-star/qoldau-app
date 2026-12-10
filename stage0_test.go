package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Сервер с директором и сотрудником каждой должности.
func setupTeam(t *testing.T) (dir *client, emp map[string]*client) {
	srv := setupServer(t)
	dir = newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "director1"})
	emp = map[string]*client{}
	for _, r := range []string{"docs", "apply", "visa", "travel", "study"} {
		dir.ok("POST", "/api/users", map[string]any{"login": "u" + r, "name": "Сотрудник " + r, "role": r, "password": "pass" + r})
		c := newClient(t, srv)
		c.ok("POST", "/api/login", map[string]string{"login": "u" + r, "password": "pass" + r})
		emp[r] = c
	}
	return
}

func TestFieldsByRole(t *testing.T) {
	dir, emp := setupTeam(t)
	r := emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Тест", "phone": "+7701", "mother_name": "Мама", "mother_phone": "+7702", "manager": "Продажник Асель", "university": "Пекинский"})
	sid := int64(r["id"].(float64))
	dir.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"price": 1500000, "dir_note": "секрет", "inv_univ": "Уханьский", "inv_no": "JW-1"})
	// сотрудник не может поставить сумму
	emp["docs"].ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"price": 1})
	s := stu(student(dir, sid))
	if s["price"].(float64) != 1500000 || s["dir_note"] != "секрет" {
		t.Fatalf("директор должен видеть сумму и заметку: %v", s)
	}
	b, _ := json.Marshal(student(emp["docs"], sid))
	if strings.Contains(string(b), "1500000") || strings.Contains(string(b), "секрет") || strings.Contains(string(b), "JW-1") {
		t.Fatalf("сбор документов видит лишнее: %s", b)
	}
	if !strings.Contains(string(b), "Продажник Асель") {
		t.Fatal("сбор документов должен видеть продажника")
	}
	// переводим студента к визовому отделу: он не видит родителей, продажника, сумму
	var visaID int64
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["role"] == "visa" {
			visaID = int64(u["id"].(float64))
		}
	}
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": 2, "sub": 0, "owner_id": visaID})
	b, _ = json.Marshal(student(emp["visa"], sid))
	for _, bad := range []string{"Мама", "+7702", "Продажник", "1500000", "секрет", "Пекинский"} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("визовый отдел видит %q: %s", bad, b)
		}
	}
	if !strings.Contains(string(b), "JW-1") {
		t.Fatal("визовый отдел должен видеть приглашение")
	}
	b, _ = json.Marshal(emp["visa"].list("/api/students"))
	if strings.Contains(string(b), "Мама") || strings.Contains(string(b), "1500000") {
		t.Fatalf("в списке лишние поля: %s", b)
	}
	// вузы-партнёры только у директора
	dir.ok("POST", "/api/partners", map[string]any{"name": "Уханьский", "price": "25000 юаней", "contact": "Ли"})
	emp["visa"].no("GET", "/api/partners", nil)
	emp["docs"].no("POST", "/api/partners", map[string]any{"name": "X"})
	p := dir.list("/api/partners")
	if len(p) != 1 || p[0].(map[string]any)["students"].(float64) != 1 {
		t.Fatalf("партнёры: %v", p)
	}
}

func TestAuditAndForgotten(t *testing.T) {
	dir, emp := setupTeam(t)
	r := emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Забытый"})
	sid := int64(r["id"].(float64))
	student(emp["docs"], sid)
	student(emp["docs"], sid) // повтор в течение 2 минут не дублируется
	emp["docs"].no("DELETE", fmt.Sprintf("/api/students/%d", sid), nil)
	bad := newClient(t, dir.srv)
	bad.no("POST", "/api/login", map[string]string{"login": "udocs", "password": "wrong"})

	a := dir.ok("GET", "/api/audit", nil)
	rows := a["rows"].([]any)
	count := map[string]int{}
	for _, x := range rows {
		m := x.(map[string]any)
		count[m["action"].(string)]++
	}
	if count["Открыл карточку студента"] != 1 || count["Добавил студента"] != 1 || count["Неудачный вход"] != 1 || count["Удалил студента"] != 0 {
		t.Fatalf("журнал: %v", count)
	}
	emp["docs"].no("GET", "/api/audit", nil)
	// отказ директорского действия сотруднику: проверка прав срабатывает раньше журнала, поэтому записи нет
	if f := dir.ok("GET", "/api/audit?kind=fail", nil); f["total"].(float64) != 1 {
		t.Fatalf("ошибки: %v", f)
	}

	// забытый клиент
	old := "2026-01-05 10:00:00"
	db.Exec(`UPDATE students SET updated_at=? WHERE id=?`, old, sid)
	db.Exec(`UPDATE history SET created_at=? WHERE student_id=?`, old, sid)
	s := stu(student(emp["docs"], sid))
	if s["forgotten"] != true {
		t.Fatalf("студент должен быть забытым: %v", s)
	}
	sum := dir.ok("GET", "/api/summary", nil)
	if len(sum["forgotten"].([]any)) != 1 {
		t.Fatalf("сводка: %v", sum["forgotten"])
	}
	emp["docs"].ok("POST", fmt.Sprintf("/api/students/%d/comments", sid), map[string]any{"text": "позвонила"})
	if stu(student(emp["docs"], sid))["forgotten"] == true {
		t.Fatal("после комментария студент больше не забытый")
	}
}
