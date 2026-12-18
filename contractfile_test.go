package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// «Договор» в списке «Студенты» открывает прикреплённый файл договора (Iliyar, 2026-12-18). Нет файла в документах
// студента — сервер переносит договор из карточки клиента у продажника: по студенту или по его сделке. Один раз.
func TestContractPull(t *testing.T) {
	dir, emp := setupTeam(t)
	var dirID int64
	db.QueryRow(`SELECT id FROM users WHERE login='director'`).Scan(&dirID)
	newStudent := func(name string) int64 {
		return num(dir.ok("POST", "/api/students", map[string]any{"name": name, "phone": "+7700" + name[:2]})["id"])
	}
	a, b, c := newStudent("Аа Первый"), newStudent("Бб Второй"), newStudent("Вв Третий")
	// файл договора в карточке клиента продажника
	attach := func(client int64, name string) {
		rel := filepath.Join("att", name)
		os.MkdirAll(filepath.Join(filesDir, "att"), 0o755)
		if err := os.WriteFile(filepath.Join(filesDir, rel), []byte("%PDF-1.4 договор"), 0o644); err != nil {
			t.Fatal(err)
		}
		db.Exec(`INSERT INTO attachments(owner_kind,owner_id,orig_name,path,size,mime,uploaded_by,uploaded_at) VALUES('clcontract',?,?,?,16,'application/pdf',?,'2026-12-01 10:00:00')`,
			client, name, filepath.ToSlash(rel), dirID)
	}
	// a: карточка клиента связана со студентом
	res, _ := db.Exec(`INSERT INTO sales_clients(user_id,student_id,created_at,updated_at) VALUES(?,?,'2026-12-01','2026-12-01')`, dirID, a)
	ca, _ := res.LastInsertId()
	attach(ca, "dogovor-a.pdf")
	// b: карточка клиента связана со сделкой, сделка — со студентом
	deal := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Бб Второй", "amount": 1000, "date": "2026-12-01"})["id"])
	db.Exec(`UPDATE deals SET student_id=? WHERE id=?`, b, deal)
	res, _ = db.Exec(`INSERT INTO sales_clients(user_id,deal_id,created_at,updated_at) VALUES(?,?,'2026-12-01','2026-12-01')`, dirID, deal)
	cb, _ := res.LastInsertId()
	attach(cb, "dogovor-b.pdf")

	contracts := func(sid int64) (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM docs WHERE student_id=? AND slot='contract'`, sid).Scan(&n)
		return
	}
	emp["docs"].no("POST", fmt.Sprintf("/api/students/%d/contract-pull", a), nil) // только директор
	for _, sid := range []int64{a, b} {
		if r := dir.ok("POST", fmt.Sprintf("/api/students/%d/contract-pull", sid), nil); num(r["copied"]) != 1 || contracts(sid) != 1 {
			t.Fatalf("студент %d: перенесено %v, договоров %d", sid, r["copied"], contracts(sid))
		}
	}
	// файл открывается из документов студента
	var docID int64
	db.QueryRow(`SELECT id FROM docs WHERE student_id=? AND slot='contract'`, a).Scan(&docID)
	if st, body := dir.raw(fmt.Sprintf("/api/docs/%d", docID), ""); st != 200 || len(body) == 0 {
		t.Fatalf("файл договора не открывается: %d", st)
	}
	// повторно не копирует; у студента без договора нигде — ничего
	if r := dir.ok("POST", fmt.Sprintf("/api/students/%d/contract-pull", a), nil); num(r["copied"]) != 0 || contracts(a) != 1 {
		t.Fatalf("повторный перенос: %v, договоров %d", r["copied"], contracts(a))
	}
	if r := dir.ok("POST", fmt.Sprintf("/api/students/%d/contract-pull", c), nil); num(r["copied"]) != 0 || contracts(c) != 0 {
		t.Fatalf("договора нет нигде: %v", r)
	}
}
