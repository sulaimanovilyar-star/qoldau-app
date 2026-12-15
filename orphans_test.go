package main

import (
	"fmt"
	"testing"
)

// Продажник отправил клиента, когда сотрудника «Сбора документов» ещё не было:
// клиент ждёт без ответственного и достаётся сотруднику, как только тот появился.
func TestOrphanGoesToNewEmployee(t *testing.T) {
	setClock(t, "2026-12-15 10:00:00")
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	seller := addSeller(t, dir, "asel", "Асель Тестова")
	cid := num(seller.ok("POST", "/api/my/clients", map[string]any{"name": "Клиент Без Сборщика", "wish": "общежитие"})["id"])
	for _, typ := range []string{"contract", "receipt"} {
		code, m := seller.uploadFile("/api/attachments", typ+".pdf", []byte("%PDF-1.4 тест"))
		if code != 200 {
			t.Fatalf("загрузка: %d %v", code, m)
		}
		seller.ok("POST", fmt.Sprintf("/api/my/clients/%d/files", cid), map[string]any{"attachment_id": num(m["id"]), "type": typ})
	}
	r := seller.ok("POST", fmt.Sprintf("/api/my/clients/%d/send", cid), nil)
	sid := num(r["student_id"])
	if r["owner"] != "" {
		t.Fatalf("ответственный при отправке: %v", r["owner"])
	}
	owner := func(id int64) any { return stu(student(dir, id))["owner_id"] }
	if owner(sid) != nil {
		t.Fatal("сотрудника сбора документов нет — ответственного быть не должно")
	}
	// директор добавил сотрудника «Сбор документов» кнопкой «+ Добавить сотрудника»
	uid := num(dir.ok("POST", "/api/users", map[string]any{"login": "udocs", "name": "Сборщик", "role": "docs", "password": "passdocs"})["id"])
	if num(owner(sid)) != uid {
		t.Fatalf("клиент не перешёл к новому сотруднику: %v", owner(sid))
	}
	docs := newClient(t, srv)
	docs.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
	if s := stu(student(docs, sid)); s["wish"] != "общежитие" {
		t.Fatalf("сборщик не видит данные: %v", s)
	}
	// ничейный студент (например, отправлен раньше этой версии) раздаётся фоновой проверкой
	res, _ := db.Exec(`INSERT INTO students(name,stage,stage_since,created_at,updated_at) VALUES('Старый Ничей',0,?,?,?)`, nowS(), nowS(), nowS())
	old, _ := res.LastInsertId()
	if n := assignAllOrphans(); n != 1 || num(owner(old)) != uid {
		t.Fatalf("фоновая раздача: %d, %v", n, owner(old))
	}
	if n := assignAllOrphans(); n != 0 {
		t.Fatalf("повторная раздача: %d", n)
	}
}
