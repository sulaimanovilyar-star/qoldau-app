package main

import (
	"net/http"
	"sync"
)

// «Договор» в списке «Студенты» (Iliyar, 2026-12-18: «когда нажимает договор — чтобы выходил договор с клиентом,
// файл, который был прикреплён»): кнопка открывает файл договора из документов студента (слот contract). Если там
// файла нет, а продажник прикрепил договор в карточке клиента (по этому студенту или по его сделке), — копируем
// его в документы студента, как при передаче клиента в «Сбор документов» (copyAttachmentToDoc).

func init() {
	auditNames["POST /api/students/{id}/contract-pull"] = "Перенёс договор из карточки клиента в документы студента"
}

var contractPullMu sync.Mutex // два нажатия подряд не копируют файл дважды

// POST /api/students/{id}/contract-pull — директор и администратор. Ответ: сколько файлов перенесено.
func hContractPull(w http.ResponseWriter, r *http.Request, u *User) {
	s, err := loadStudent(pathID(r))
	if err != nil || !canView(u, s) {
		fail(w, 404, "Студент не найден")
		return
	}
	contractPullMu.Lock()
	defer contractPullMu.Unlock()
	var have int
	db.QueryRow(`SELECT COUNT(*) FROM docs WHERE student_id=? AND slot='contract'`, s.ID).Scan(&have)
	if have > 0 {
		writeJSON(w, map[string]any{"copied": 0})
		return
	}
	rows, err := db.Query(`SELECT a.id FROM attachments a JOIN sales_clients c ON a.owner_kind='clcontract' AND a.owner_id=c.id
		WHERE c.student_id=? OR c.deal_id IN (SELECT id FROM deals WHERE student_id=?) ORDER BY a.id`, s.ID, s.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	copied := 0
	for _, id := range ids {
		if copyAttachmentToDoc(id, s.ID, "contract", u.ID) == nil {
			copied++
		}
	}
	writeJSON(w, map[string]any{"copied": copied})
}
