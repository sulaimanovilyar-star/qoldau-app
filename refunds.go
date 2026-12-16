package main

// Возвраты и юрист. Студент, который отказывается от учёбы, уходит к юристу: его отправляет сотрудник,
// у которого студент сейчас (или директор, администратор), либо юрист берёт его сам — юрист видит всех
// студентов (только смотреть). Юрист ведёт возврат и закрывает его:
//   - «Возврат оформлен» — студент уходит в архив, директору приходит задача внести возврат денег в «Продажи»;
//   - «Студент остался» — студент продолжает, как был.
// Открытый возврат виден в карточке студента, на доске «Студенты» и в разделе «Возвраты».

import (
	"database/sql"
	"net/http"
	"strings"
)

// Состояния возврата.
var RefundStatusNames = map[string]string{"new": "Ждёт юриста", "work": "У юриста", "done": "Возврат оформлен", "stay": "Студент остался"}

type refundCase struct {
	ID        int64  `json:"id"`
	StudentID int64  `json:"student_id"`
	Student   string `json:"student"`
	Stage     int    `json:"stage"`
	Archived  bool   `json:"archived"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	LawyerID  *int64 `json:"lawyer_id"`
	Lawyer    string `json:"lawyer"`
	SentByID  int64  `json:"sent_by_id"`
	SentBy    string `json:"sent_by"`
	CreatedAt string `json:"created_at"`
	TakenAt   string `json:"taken_at"`
	ClosedAt  string `json:"closed_at"`
	Note      string `json:"note"`
}

// refundSees: с возвратами работают юрист, директор и администратор.
func refundSees(u *User) bool { return u.IsDirector() || u.Role == "lawyer" }

func loadRefunds(where string, args ...any) []refundCase {
	out := []refundCase{}
	rows, err := db.Query(`SELECT c.id,c.student_id,s.name,s.stage,s.archived,c.status,c.reason,c.lawyer_id,c.sent_by,c.created_at,c.taken_at,c.closed_at,c.note
		FROM refund_cases c JOIN students s ON s.id=c.student_id `+where, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	lb := labels()
	for rows.Next() {
		var x refundCase
		var arch int
		var lawyer sql.NullInt64
		if rows.Scan(&x.ID, &x.StudentID, &x.Student, &x.Stage, &arch, &x.Status, &x.Reason, &lawyer, &x.SentByID, &x.CreatedAt, &x.TakenAt, &x.ClosedAt, &x.Note) != nil {
			continue
		}
		x.Archived = arch == 1
		if lawyer.Valid {
			id := lawyer.Int64
			x.LawyerID, x.Lawyer = &id, lb[id]
		}
		x.SentBy = lb[x.SentByID]
		out = append(out, x)
	}
	return out
}

// refundOpen: открытый возврат студента (ждёт юриста или у юриста), nil — нет.
func refundOpen(sid int64) *refundCase {
	if l := loadRefunds(`WHERE c.student_id=? AND c.status IN ('new','work') LIMIT 1`, sid); len(l) > 0 {
		return &l[0]
	}
	return nil
}

// refundOpenMap: открытые возвраты всех студентов (для доски): студент → состояние.
func refundOpenMap() map[int64]string {
	out := map[int64]string{}
	rows, err := db.Query(`SELECT student_id,status FROM refund_cases WHERE status IN ('new','work')`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var st string
		if rows.Scan(&id, &st) == nil {
			out[id] = st
		}
	}
	return out
}

// refundInfo: что показать в карточке студента — открытый возврат и какие кнопки доступны этому человеку.
func refundInfo(u *User, s *Student) map[string]any {
	c := refundOpen(s.ID)
	out := map[string]any{"case": c}
	switch {
	case c == nil:
		// отправить юристу может тот, у кого студент, и директор; юрист берёт сам
		out["can_send"] = !s.Archived && (canAct(u, s) || u.Role == "lawyer")
	case u.Role == "lawyer":
		// новый возврат юрист сначала берёт, закрывает — тот, у кого он в работе
		out["can_take"] = c.Status == "new"
		out["can_close"] = c.Status == "work" && c.LawyerID != nil && *c.LawyerID == u.ID
	case u.IsDirector():
		out["can_close"] = true
	}
	return out
}

// POST /api/students/{id}/refund {reason} — отправить юристу на возврат. Юрист так берёт студента сам:
// возврат сразу у него.
func hRefundSend(w http.ResponseWriter, r *http.Request, u *User) {
	s, err := loadStudent(pathID(r))
	if err != nil || !(canAct(u, s) || (u.Role == "lawyer" && canView(u, s))) {
		fail(w, 404, "Студент не найден")
		return
	}
	if s.Archived {
		fail(w, 400, "Студент в архиве")
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	readJSON(r, &in)
	reason := trunc(strings.TrimSpace(in.Reason), 500)
	lawyer := u.Role == "lawyer"
	if reason == "" && !lawyer {
		fail(w, 400, "Напиши, почему возврат: юристу это нужно")
		return
	}
	status, lawyerID, taken := "new", any(nil), ""
	if lawyer {
		status, lawyerID, taken = "work", u.ID, nowS()
	}
	// второй открытый возврат того же студента не даёт и база (refund_open): двойное нажатие не создаст два
	res, err := db.Exec(`INSERT INTO refund_cases(student_id,status,reason,lawyer_id,sent_by,created_at,taken_at) VALUES(?,?,?,?,?,?,?)`,
		s.ID, status, reason, lawyerID, u.ID, nowS(), taken)
	if err != nil {
		fail(w, 409, "Студент уже у юриста")
		return
	}
	id, _ := res.LastInsertId()
	if lawyer {
		addHistory(s.ID, u.ID, "Юрист взял на возврат"+refundWhy(reason))
	} else {
		addHistory(s.ID, u.ID, "Отправил юристу на возврат"+refundWhy(reason))
	}
	auditDetail(r, s.Name)
	writeJSON(w, map[string]any{"id": id})
}

func refundWhy(s string) string {
	if s == "" {
		return ""
	}
	return ": " + s
}

// POST /api/refunds/{id}/take — юрист берёт возврат, который ему отправили.
func hRefundTake(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "lawyer" {
		fail(w, 403, "Брать возвраты может юрист")
		return
	}
	var sid int64
	if db.QueryRow(`SELECT student_id FROM refund_cases WHERE id=?`, pathID(r)).Scan(&sid) != nil {
		fail(w, 404, "Возврат не найден")
		return
	}
	res, _ := db.Exec(`UPDATE refund_cases SET status='work', lawyer_id=?, taken_at=? WHERE id=? AND status='new'`, u.ID, nowS(), pathID(r))
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 409, "Этот возврат уже взяли или закрыли: обнови страницу")
		return
	}
	addHistory(sid, u.ID, "Юрист взял на возврат")
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/refunds/{id}/close {result: done|stay, note} — закрыть возврат: юрист, который его ведёт, или директор.
func hRefundClose(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Result string `json:"result"`
		Note   string `json:"note"`
	}
	if readJSON(r, &in) != nil || (in.Result != "done" && in.Result != "stay") {
		fail(w, 400, "Выбери итог: возврат оформлен или студент остался")
		return
	}
	id := pathID(r)
	var sid int64
	var lawyer sql.NullInt64
	var name string
	if db.QueryRow(`SELECT c.student_id,c.lawyer_id,s.name FROM refund_cases c JOIN students s ON s.id=c.student_id WHERE c.id=?`, id).Scan(&sid, &lawyer, &name) != nil {
		fail(w, 404, "Возврат не найден")
		return
	}
	if !u.IsDirector() && !(u.Role == "lawyer" && (!lawyer.Valid || lawyer.Int64 == u.ID)) {
		fail(w, 403, "Этот возврат ведёт другой юрист")
		return
	}
	note := trunc(strings.TrimSpace(in.Note), 1000)
	var lawyerID any
	if u.Role == "lawyer" {
		lawyerID = u.ID
	}
	res, _ := db.Exec(`UPDATE refund_cases SET status=?, note=?, closed_at=?, lawyer_id=COALESCE(lawyer_id,?) WHERE id=? AND status IN ('new','work')`,
		in.Result, note, nowS(), lawyerID, id)
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 409, "Этот возврат уже закрыт: обнови страницу")
		return
	}
	auditDetail(r, name+" · "+RefundStatusNames[in.Result])
	if in.Result == "stay" {
		addHistory(sid, u.ID, "Возврат не нужен: студент остался"+refundWhy(note))
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	// возврат оформлен: студент больше не учится — в архив; директору — задача внести возврат денег
	db.Exec(`UPDATE students SET archived=1, updated_at=? WHERE id=?`, nowS(), sid)
	db.Exec(`UPDATE returns SET status='cancelled', resolved_at=?, resolved_by=? WHERE student_id=? AND status='pending'`, nowS(), u.ID, sid)
	addHistory(sid, u.ID, "Возврат оформлен, студент в архиве"+refundWhy(note))
	var dir int64
	db.QueryRow(`SELECT id FROM users WHERE role='director' AND active=1 AND deleted=0 ORDER BY id LIMIT 1`).Scan(&dir)
	if dir != 0 && dir != u.ID {
		body := "Юрист оформил возврат. Внесите возврат по договору в «Продажи» (сделка студента → «Возврат»)."
		if note != "" {
			body += "\n\n" + note
		}
		if res, err := db.Exec(`INSERT INTO tasks(title,body,importance,status,author_id,assignee_id,student_id,due,seen_at,created_at,updated_at) VALUES(?,?,'high','todo',?,?,?,'','',?,?)`,
			trunc("Внести возврат денег: "+name, 200), body, u.ID, dir, sid, nowS(), nowS()); err == nil {
			tid, _ := res.LastInsertId()
			taskLogAdd(tid, u.ID, "Поставил задачу: "+labels()[dir])
		}
	}
	writeJSON(w, map[string]any{"ok": true})
}

// GET /api/refunds — открытые возвраты и последние закрытые (юрист, директор, администратор).
func hRefunds(w http.ResponseWriter, r *http.Request, u *User) {
	if !refundSees(u) {
		fail(w, 403, "Возвраты ведёт юрист")
		return
	}
	writeJSON(w, map[string]any{
		"open":   loadRefunds(`WHERE c.status IN ('new','work') ORDER BY c.created_at, c.id`),
		"closed": loadRefunds(`WHERE c.status IN ('done','stay') ORDER BY c.closed_at DESC, c.id DESC LIMIT 100`),
		"names":  RefundStatusNames,
	})
}

// refundNewCount: сколько возвратов ждут юриста (цифра у пункта меню).
func refundNewCount() int {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM refund_cases WHERE status='new'`).Scan(&n)
	return n
}

// refundNewFor: цифра у пункта «Возвраты» — юристу, директору и администратору; остальным 0.
func refundNewFor(u *User) int {
	if !refundSees(u) {
		return 0
	}
	return refundNewCount()
}
