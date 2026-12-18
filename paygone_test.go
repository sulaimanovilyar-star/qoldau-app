package main

import (
	"fmt"
	"testing"
)

// «здесь лишние сотрудники» (Iliyar, 1.19.20): в «Зарплате» — только работающие из «Сотрудников». Уволенным и
// удалённым за месяцы без работы оклад и премия не начисляются (раньше премия копилась ложным долгом каждый месяц);
// в списке они остаются, только пока им по-настоящему должны.
func TestPayrollGoneStaff(t *testing.T) {
	setClock(t, "2026-12-10 09:00:00")
	dir, _ := setupTeam(t)
	ids := teamIDs(t, dir)
	db.Exec(`UPDATE users SET created_at='2026-10-01 10:00:00'`)
	db.Exec(`DELETE FROM workdays`) // вход в программу при setupTeam засчитывается рабочим днём — в этом тесте дни ставим сами
	dir.ok("POST", "/api/settings", map[string]string{"pay_track_from": "2026-10", "salary_by_days": "1", "pay_day_to": "7"})
	for _, r := range []string{"docs", "apply", "visa", "study"} {
		dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids[r]), map[string]any{"salary": 280000, "bonus": 70000})
	}
	// visa работал два дня в октябре, ему ничего не выплатили — настоящий долг
	db.Exec(`INSERT INTO workdays(user_id,day,came,left_at) VALUES(?,'2026-10-05','2026-10-05 09:00:00','2026-10-05 18:00:00'),(?,'2026-10-06','2026-10-06 09:00:00','2026-10-06 18:00:00')`, ids["visa"], ids["visa"])
	// docs отметки прихода не ставил, но за октябрь ему заплатили — октябрь считается как раньше
	dir.ok("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-10", "amount": 70000, "paid_on": "2026-11-03"})

	row := func(month string, id int64) map[string]any {
		for _, p := range rowsOf(dir.ok("GET", "/api/payroll?month="+month, nil)) {
			if num(p["user_id"]) == id {
				return p
			}
		}
		return nil
	}
	// пока работают — как раньше: премия начисляется и без отметок прихода
	if p := row("2026-11", ids["docs"]); p == nil || num(p["total"]) != 70000 || p["gone"] != false {
		t.Fatalf("работающий: %v", p)
	}
	oct := row("2026-10", ids["visa"])
	if oct == nil || num(oct["total"]) <= 70000 {
		t.Fatalf("visa за октябрь: %v", oct)
	}
	owed := num(oct["total"])

	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"active": false})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["visa"]), map[string]any{"active": false})
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", ids["study"]), nil)

	// уволенный без долга и удалённый — не в списке
	if p := row("2026-12", ids["docs"]); p != nil {
		t.Fatalf("уволенный без долга в списке: %v", p)
	}
	if p := row("2026-12", ids["study"]); p != nil {
		t.Fatalf("удалённый в списке: %v", p)
	}
	// октябрь, за который платили, остался: начислено 70 000, выплачено 70 000
	if p := row("2026-10", ids["docs"]); p == nil || num(p["total"]) != 70000 || num(p["left"]) != 0 {
		t.Fatalf("оплаченный месяц уволенного: %v", p)
	}
	// уволенному с настоящим долгом — в списке с пометкой, долг только за октябрь (ноябрь и декабрь не начислены)
	dec := row("2026-12", ids["visa"])
	if dec == nil || dec["gone"] != true || num(dec["total"]) != 0 || num(dec["left"]) != owed {
		t.Fatalf("уволенный с долгом: %v (должны %d)", dec, owed)
	}
	if p := row("2026-12", ids["apply"]); p == nil || p["gone"] != false {
		t.Fatalf("работающий пропал: %v", p)
	}
}
