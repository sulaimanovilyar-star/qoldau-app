package main

import (
	"net/http"
	"strings"
)

// Выплата зарплаты: директор отмечает в «Зарплате и премиях», сколько выплатил сотруднику
// за месяц — целиком или частями («выплатил 40 000, осталось …»). Что не выплачено, переходит
// долгом в следующий месяц (computePay → Carry). Сотрудник видит свой расчёт и остаток в «Моей зарплате».

// POST /api/payroll/pay {user_id, month, amount, paid_on, note}
func hSalaryPay(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		UserID int64  `json:"user_id"`
		Month  string `json:"month"`
		Amount int    `json:"amount"`
		PaidOn string `json:"paid_on"`
		Note   string `json:"note"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	t, err := loadUser(in.UserID)
	if err != nil || fullRole(t.Role) || t.Role == "pending" || t.Role == "sales" {
		fail(w, 400, "Сотрудник не найден")
		return
	}
	if !validDay(in.Month + "-01") {
		fail(w, 400, "Не указан месяц")
		return
	}
	if from := payTrackFrom(); from == "" || in.Month < from {
		fail(w, 400, "Выплаты в программе ведутся с "+monthName(from)+". Этот месяц уже закрыт по-старому")
		return
	}
	if in.Amount == 0 || in.Amount > 100_000_000 || in.Amount < -100_000_000 {
		fail(w, 400, "Укажите сумму выплаты")
		return
	}
	if in.PaidOn == "" {
		in.PaidOn = todayS()
	}
	if !validDay(in.PaidOn) {
		fail(w, 400, "Дата выплаты в формате ГГГГ-ММ-ДД")
		return
	}
	res, err := db.Exec(`INSERT INTO salary_payments(user_id,month,amount,paid_on,note,created_by,created_at) VALUES(?,?,?,?,?,?,?)`,
		t.ID, in.Month, in.Amount, in.PaidOn, trunc(strings.TrimSpace(in.Note), 300), u.ID, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	auditDetail(r, t.Name+" · "+monthName(in.Month)+" · "+fmtMoney(int64(in.Amount)))
	writeJSON(w, map[string]any{"id": id, "pay": computePay(t.ID, in.Month)})
}

// DELETE /api/payroll/pay/{id}: ошибочная отметка о выплате.
func hSalaryPayDelete(w http.ResponseWriter, r *http.Request, u *User) {
	var uid int64
	var month string
	var amount int64
	if db.QueryRow(`SELECT user_id,month,amount FROM salary_payments WHERE id=?`, pathID(r)).Scan(&uid, &month, &amount) != nil {
		fail(w, 404, "Выплата не найдена")
		return
	}
	db.Exec(`DELETE FROM salary_payments WHERE id=?`, pathID(r))
	if t, err := loadUser(uid); err == nil {
		auditDetail(r, t.Name+" · "+monthName(month)+" · "+fmtMoney(amount))
	}
	writeJSON(w, map[string]any{"ok": true})
}

// GET /api/me/pay?month=: сотрудник видит свой расчёт: начислено, штрафы, аванс, долг, выплачено, остаток.
func hMyPay(w http.ResponseWriter, r *http.Request, u *User) {
	if u.IsDirector() || u.Role == "sales" {
		fail(w, 400, "Зарплата продажников — в разделе «Мои продажи»")
		return
	}
	p := computePay(u.ID, r.URL.Query().Get("month"))
	if p == nil {
		fail(w, 404, "Нет данных")
		return
	}
	writeJSON(w, map[string]any{"pay": p, "window": payWindow(p.month), "rules": payRules(), "fines": map[string]int{"late": settingInt("fine_late"), "overdue": settingInt("fine_overdue"), "break": settingInt("fine_break")}})
}
