package main

import (
	"fmt"
	"testing"
)

// TestLawyerRefunds: юрист видит всех студентов (только смотреть); сотрудник, у которого студент, отправляет
// его юристу с причиной; юрист берёт, закрывает «студент остался»; берёт сам и оформляет возврат —
// студент уходит в архив, директору приходит задача внести возврат денег. Лишнего никто не может.
func TestLawyerRefunds(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	newLawyer := func(login, name string) (*client, int64) {
		id := num(dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": "lawyer", "password": "Lawyer-pass-2026"})["id"])
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": login, "password": "Lawyer-pass-2026"})
		return c, id
	}
	law, _ := newLawyer("ulaw", "Юрист Проверка")
	if roles, _ := dir.ok("GET", "/api/meta", nil)["roles"].(map[string]any); roles["lawyer"] != "Юрист" {
		t.Fatalf("должности «Юрист» нет: %v", roles)
	}
	s1 := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Возврата Один"})["id"])
	s2 := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Возврата Два"})["id"])

	// юрист видит всех студентов, но не меняет их
	if _, _, l := law.do("GET", "/api/students?scope=all", nil); len(l) < 2 {
		t.Fatalf("юрист не видит всех студентов: %d", len(l))
	}
	if st, _, _ := law.do("GET", fmt.Sprintf("/api/students/%d", s1), nil); st != 200 {
		t.Fatalf("юрист не открывает карточку студента: %d", st)
	}
	law.do("PATCH", fmt.Sprintf("/api/students/%d", s1), map[string]any{"name": "Взлом"})
	if s, _ := loadStudent(s1); s.Name != "Студент Возврата Один" {
		t.Fatal("юрист изменил студента")
	}

	// отправить юристу: только тот, у кого студент, и с причиной
	if st, _, _ := emp["visa"].do("POST", fmt.Sprintf("/api/students/%d/refund", s1), map[string]any{"reason": "чужой"}); st < 400 {
		t.Errorf("сотрудник отправил юристу чужого студента: %d", st)
	}
	emp["docs"].no("POST", fmt.Sprintf("/api/students/%d/refund", s1), map[string]any{"reason": " "})
	emp["docs"].ok("POST", fmt.Sprintf("/api/students/%d/refund", s1), map[string]any{"reason": "Передумал ехать"})
	if st, _, _ := emp["docs"].do("POST", fmt.Sprintf("/api/students/%d/refund", s1), map[string]any{"reason": "ещё раз"}); st != 409 {
		t.Errorf("второй открытый возврат того же студента: %d", st)
	}
	if st, _, _ := emp["docs"].do("GET", "/api/refunds", nil); st != 403 {
		t.Errorf("сотрудник открыл список возвратов: %d", st)
	}
	if n := num(law.ok("GET", "/api/meta", nil)["refund_new"]); n != 1 {
		t.Errorf("у юриста нет цифры нового возврата: %d", n)
	}
	card := emp["docs"].ok("GET", fmt.Sprintf("/api/students/%d", s1), nil)
	if c, _ := card["refund"].(map[string]any)["case"].(map[string]any); c == nil || c["status"] != "new" || c["reason"] != "Передумал ехать" {
		t.Fatalf("в карточке нет плашки возврата: %v", card["refund"])
	}
	open := law.ok("GET", "/api/refunds", nil)["open"].([]any)
	if len(open) != 1 {
		t.Fatalf("в возвратах %d записей", len(open))
	}
	c1 := num(open[0].(map[string]any)["id"])

	// взять может только юрист и только один раз; закрыть — тот, кто взял
	if st, _, _ := emp["docs"].do("POST", fmt.Sprintf("/api/refunds/%d/take", c1), nil); st != 403 {
		t.Errorf("сотрудник взял возврат: %d", st)
	}
	law.ok("POST", fmt.Sprintf("/api/refunds/%d/take", c1), nil)
	if st, _, _ := law.do("POST", fmt.Sprintf("/api/refunds/%d/take", c1), nil); st != 409 {
		t.Errorf("возврат взяли дважды: %d", st)
	}
	law2, _ := newLawyer("ulaw2", "Второй Юрист")
	if st, _, _ := law2.do("POST", fmt.Sprintf("/api/refunds/%d/close", c1), map[string]any{"result": "stay"}); st != 403 {
		t.Errorf("другой юрист закрыл чужой возврат: %d", st)
	}
	law.ok("POST", fmt.Sprintf("/api/refunds/%d/close", c1), map[string]any{"result": "stay", "note": "договорились, едет"})
	if s, _ := loadStudent(s1); s.Archived {
		t.Error("студент остался, а ушёл в архив")
	}

	// юрист берёт сам и оформляет возврат: архив и задача директору
	law.ok("POST", fmt.Sprintf("/api/students/%d/refund", s2), map[string]any{"reason": ""})
	var c2 int64
	var st2 string
	db.QueryRow(`SELECT id,status FROM refund_cases WHERE student_id=?`, s2).Scan(&c2, &st2)
	if st2 != "work" {
		t.Fatalf("юрист взял сам, а возврат в состоянии %q", st2)
	}
	law.ok("POST", fmt.Sprintf("/api/refunds/%d/close", c2), map[string]any{"result": "done", "note": "возврат 300 000"})
	if s, _ := loadStudent(s2); !s.Archived {
		t.Error("возврат оформлен, а студент не в архиве")
	}
	var tasks int
	db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE assignee_id=? AND student_id=? AND title LIKE 'Внести возврат денег%'`, ids["director"], s2).Scan(&tasks)
	if tasks != 1 {
		t.Errorf("директору нет задачи внести возврат денег: %d", tasks)
	}
	if st, _, _ := law.do("POST", fmt.Sprintf("/api/refunds/%d/close", c2), map[string]any{"result": "stay"}); st != 409 {
		t.Errorf("закрытый возврат закрыли ещё раз: %d", st)
	}
	// закрытые видны в списке
	if closed := law.ok("GET", "/api/refunds", nil)["closed"].([]any); len(closed) != 2 {
		t.Errorf("закрытых возвратов %d, нужно 2", len(closed))
	}
}
