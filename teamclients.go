package main

// РОП в «Отделе продаж» → «Клиенты продажников»: убрать карточку клиента своего отдела в архив
// (или вернуть) и удалить черновик. Отправленного клиента удалить нельзя — его студент уже в работе
// у отдела исполнения; такого можно только убрать в архив. Всё пишется в «Журнал».
// Продажник видит убранных в архив клиентов у себя в «Мои клиенты» → «В архиве».

import "net/http"

// teamClient: клиент продажника из отдела РОП (или самого РОП). nil — ответ с ошибкой уже отправлен.
func teamClientFor(w http.ResponseWriter, r *http.Request, u *User) (*salesClient, string) {
	if u.Role != "rop" {
		fail(w, 403, "Раздел для руководителя отдела продаж")
		return nil, ""
	}
	sw, me := spSeller(w, u)
	if sw == nil {
		return nil, ""
	}
	c, uid, err := loadSalesClient(pathID(r))
	if err != nil {
		fail(w, 404, "Клиент не найден")
		return nil, ""
	}
	for _, s := range append(teamOf(sw, me), me) {
		if s.UserID != nil && *s.UserID == uid {
			return c, s.Name
		}
	}
	fail(w, 403, "Это клиент продажника другого отдела")
	return nil, ""
}

// POST /api/team/clients/{id}/archive {archived} — убрать в архив или вернуть.
func hTeamClientArchive(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Archived bool `json:"archived"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	c, seller := teamClientFor(w, r, u)
	if c == nil {
		return
	}
	at, what := "", "вернул из архива"
	if in.Archived {
		at, what = nowS(), "убрал в архив"
	}
	db.Exec(`UPDATE sales_clients SET archived_at=?, updated_at=? WHERE id=?`, at, nowS(), c.ID)
	auditDetail(r, c.Form.Name+" (продажник "+seller+"): "+what)
	writeJSON(w, map[string]any{"ok": true})
}

// DELETE /api/team/clients/{id} — удалить черновик (ещё не отправлен в сбор документов).
func hTeamClientDelete(w http.ResponseWriter, r *http.Request, u *User) {
	c, seller := teamClientFor(w, r, u)
	if c == nil {
		return
	}
	if c.SentAt != "" {
		fail(w, 400, "Клиент уже отправлен в сбор документов, его студент в работе: удалить нельзя. Убери его в архив.")
		return
	}
	deleteSalesClient(c)
	auditDetail(r, c.Form.Name+" (продажник "+seller+"): черновик удалён вместе с файлами")
	writeJSON(w, map[string]any{"ok": true})
}

// deleteSalesClient: удалить черновик клиента и его файлы (чеки из оплат сделки остаются у сделки).
func deleteSalesClient(c *salesClient) {
	for _, f := range c.Files {
		if f.Payment == 0 {
			removeAttachment(f.ID)
		}
	}
	db.Exec(`DELETE FROM sales_clients WHERE id=?`, c.ID)
}
