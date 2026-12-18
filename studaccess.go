package main

import "net/http"

// Доступ к «Студентам» по каждому сотруднику (Iliyar, 2026-12-18: «раздел студенты я мог давать доступ к сотрудникам
// раздельно»). В карточке сотрудника — выбор вместо галочки «Видит всех студентов»:
//   - «Только свои»            — see_all=0: только «Мои студенты»;
//   - «Смотреть всех»          — see_all=1, stud_edit=0: все студенты, менять — только своих (как было с галочкой);
//   - «Смотреть и менять всех» — see_all=1, stud_edit=1: данные и документы любого студента (этапы и «Готово» — нет,
//     это работа ответственного);
// и отдельная галочка «Видит сумму договора и оплаты» (stud_money). Директор и администратор видят и меняют всё.
// Учётка «Администратор» ещё прикрепляет любой документ во вкладке «Документы» и удаляет документы (Iliyar: «дай
// только мне доступ менять внутри все данные, закреплять документы»; директор — как раньше).

// studEditOK: сотрудник с доступом «Смотреть и менять всех» может менять данные и документы этого студента.
func studEditOK(u *User, s *Student) bool {
	return u.StudEdit && u.SeeAll && !u.IsDirector() && !s.Archived
}

// seesMoney: сумма договора, оплаты и сделки студента.
func seesMoney(u *User) bool { return u.IsDirector() || u.StudMoney }

// adminFull: учётка «Администратор» — любые документы во вкладке «Документы» и их удаление.
func adminFull(u *User) bool { return u.Role == "admin" }

// studAccessText — как доступ называется в карточке сотрудника и в «Журнале».
func studAccessText(u *User) string {
	t := "только свои студенты"
	switch {
	case u.IsDirector():
		return "все студенты (директор)"
	case u.SeeAll && u.StudEdit:
		t = "смотреть и менять всех студентов"
	case u.SeeAll:
		t = "смотреть всех студентов"
	}
	if u.StudMoney {
		t += ", видит сумму договора и оплаты"
	}
	return t
}

// logStudAccess пишет в «Журнал», если директор или администратор поменял сотруднику доступ к «Студентам».
func logStudAccess(r *http.Request, by *User, before *User, id int64) {
	after, err := loadUser(id)
	if err != nil || after.IsDirector() {
		return
	}
	if before != nil && before.SeeAll == after.SeeAll && before.StudEdit == after.StudEdit && before.StudMoney == after.StudMoney {
		return
	}
	if before == nil && !after.SeeAll && !after.StudMoney {
		return // новая учётка с доступом по умолчанию
	}
	writeAudit(by.ID, clientIP(r).String(), "Изменил доступ к «Студентам»", nil, after.Name+": "+studAccessText(after), true)
}
