package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// План отдела продаж (salesplan.go): общий план отдела и личные планы; выполнение — пришедшие за месяц деньги,
// а не сумма договоров. РОП ставит план на следующий месяц только в последние 5 дней месяца, директор — всегда.
func TestSalesPlan(t *testing.T) {
	setTime := setClock(t, "2026-12-28 11:00:00") // окно РОП для января 2027: 27–31 декабря
	dir, emp := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	addSeller(t, dir, "bota2", "Ботагоз Пробная")
	addSeller(t, dir, "other3", "Чужой Отделов")
	dir.ok("POST", "/api/users", map[string]any{"login": "rustem", "name": "Рустем Руководов", "role": "rop", "password": "passrustem", "salary": 300000})
	rop := newClient(t, dir.srv)
	rop.ok("POST", "/api/login", map[string]string{"login": "rustem", "password": "passrustem"})
	rop.ok("GET", "/api/my/sales", nil) // карточка РОП в зарплате продаж
	dept := func(name string) int64 {
		res, _ := db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES(?,'sales',?)`, name, nowS())
		id, _ := res.LastInsertId()
		return id
	}
	a, b := dept("Отдел А"), dept("Отдел Б")
	for login, d := range map[string]int64{"rustem": a, "asel": a, "bota2": a, "other3": b} {
		if _, err := db.Exec(`UPDATE sp_staff SET dept_id=? WHERE user_id=(SELECT id FROM users WHERE login=?)`, d, login); err != nil {
			t.Fatal(err)
		}
	}
	staffID := func(login string) int64 {
		var id int64
		db.QueryRow(`SELECT id FROM sp_staff WHERE user_id=(SELECT id FROM users WHERE login=?)`, login).Scan(&id)
		return id
	}
	asel, other := staffID("asel"), staffID("other3")
	// договор на 1 000 000, оплачено 500 000 — в план идёт 500 000
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Асели", "amount": 1_000_000, "date": "2026-12-08", "first_payment": 500_000})

	// директор ставит план на текущий месяц
	dir.ok("POST", "/api/salesplan", map[string]any{"month": "2026-12", "dept_id": a, "amount": 3_000_000})
	dir.ok("POST", "/api/salesplan", map[string]any{"month": "2026-12", "staff_id": asel, "amount": 1_000_000})
	m := dir.ok("GET", "/api/salesplan?month=2026-12", nil)
	var deptA map[string]any
	for _, x := range m["depts"].([]any) {
		if d := x.(map[string]any); num(d["id"]) == a {
			deptA = d
		}
	}
	if deptA == nil || num(deptA["plan"]) != 3_000_000 || num(deptA["fact"]) != 500_000 || num(deptA["sales"]) != 1 {
		t.Fatalf("отдел А: %v", deptA)
	}
	for _, x := range deptA["members"].([]any) {
		if p := x.(map[string]any); num(p["staff_id"]) == asel && (num(p["plan"]) != 1_000_000 || num(p["fact"]) != 500_000) {
			t.Fatalf("Асель: план %v, факт %v", p["plan"], p["fact"])
		}
	}

	// РОП: текущий месяц — нельзя; следующий — можно, но только свой отдел и своих продажников
	if e := rop.no("POST", "/api/salesplan", map[string]any{"month": "2026-12", "dept_id": a, "amount": 1}); !strings.Contains(e, "только с") {
		t.Fatalf("РОП поменял план текущего месяца: %q", e)
	}
	rop.ok("POST", "/api/salesplan", map[string]any{"month": "2027-01", "dept_id": a, "amount": 4_000_000})
	rop.ok("POST", "/api/salesplan", map[string]any{"month": "2027-01", "staff_id": asel, "amount": 1_500_000})
	rop.no("POST", "/api/salesplan", map[string]any{"month": "2027-01", "dept_id": b, "amount": 1})
	rop.no("POST", "/api/salesplan", map[string]any{"month": "2027-01", "staff_id": other, "amount": 1})
	if r := rop.ok("GET", "/api/salesplan?month=2027-01", nil); r["can_edit"] != true {
		t.Fatalf("окно РОП открыто, а can_edit=%v", r["can_edit"])
	}
	// с 1 числа РОП ничего не меняет, директор — может
	setTime("2027-01-01 09:00:00")
	// за праздники сессии истекли — входим заново
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	rop.ok("POST", "/api/login", map[string]string{"login": "rustem", "password": "passrustem"})
	s1.ok("POST", "/api/login", map[string]string{"login": "asel", "password": "passasel"})
	rop.no("POST", "/api/salesplan", map[string]any{"month": "2027-01", "staff_id": asel, "amount": 2_000_000})
	if r := rop.ok("GET", "/api/salesplan?month=2027-01", nil); r["can_edit"] != false {
		t.Fatalf("окно закрыто, а can_edit=%v", r["can_edit"])
	}
	dir.ok("POST", "/api/salesplan", map[string]any{"month": "2027-01", "staff_id": asel, "amount": 2_000_000})

	// продажник план не ставит и видит только свой личный план: ни плана отдела, ни чужих
	s1.no("POST", "/api/salesplan", map[string]any{"month": "2027-01", "staff_id": asel, "amount": 1})
	sm := s1.ok("GET", "/api/salesplan?month=2027-01", nil)
	raw, _ := json.Marshal(sm)
	if strings.Contains(string(raw), "Ботагоз") || strings.Contains(string(raw), "Чужой") || !strings.Contains(string(raw), "2000000") {
		t.Fatalf("продажник видит лишнее или не видит свой план: %s", raw)
	}
	var deptPlan int64
	db.QueryRow(`SELECT COALESCE(MAX(amount),0) FROM sp_plans WHERE month='2027-01' AND dept_id<>0`).Scan(&deptPlan)
	if d := sm["depts"].([]any)[0].(map[string]any); deptPlan == 0 || num(d["plan"]) != 0 || num(d["id"]) != 0 || len(d["members"].([]any)) != 1 || strings.Contains(string(raw), fmt.Sprint(deptPlan)) {
		t.Fatalf("продажник видит план отдела (%d): %s", deptPlan, raw)
	}
	// РОП не видит чужой отдел
	rr, _ := json.Marshal(rop.ok("GET", "/api/salesplan?month=2027-01", nil))
	if strings.Contains(string(rr), "Чужой") || strings.Contains(string(rr), "Отдел Б") {
		t.Fatalf("РОП видит чужой отдел: %s", rr)
	}
	// остальным сотрудникам план не виден
	emp["docs"].no("GET", "/api/salesplan", nil)
	// изменения — в журнале с суммой и кем
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Поставил план продаж' AND detail LIKE ?`, "%Асель Тестова, январь 2027%").Scan(&n)
	if n < 2 {
		t.Fatalf("в журнале нет изменений плана: %d", n)
	}
	// 0 — убрать план
	dir.ok("POST", "/api/salesplan", map[string]any{"month": "2027-01", "staff_id": asel, "amount": 0})
	var left int
	db.QueryRow(`SELECT COUNT(*) FROM sp_plans WHERE month='2027-01' AND staff_id=?`, asel).Scan(&left)
	if left != 0 {
		t.Fatal(fmt.Sprint("план не убран: ", left))
	}
}

func TestPlanWindow(t *testing.T) {
	for m, want := range map[string][2]string{"2027-01": {"2026-12-27", "2026-12-31"}, "2027-03": {"2027-02-24", "2027-02-28"}, "2028-03": {"2028-02-25", "2028-02-29"}} {
		if f, to := planWindow(m); f != want[0] || to != want[1] {
			t.Errorf("%s: %s–%s, ждали %s–%s", m, f, to, want[0], want[1])
		}
	}
}

// График и «Отчёт по месяцам»: дни месяца с пришедшими деньгами и итоги по месяцам — только то, что видит человек.
func TestSalesPlanChartAndMonths(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	dir.ok("GET", "/api/salespay/staff", nil)
	res, _ := db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES('Отдел А','sales',?)`, nowS())
	a, _ := res.LastInsertId()
	db.Exec(`UPDATE sp_staff SET dept_id=? WHERE user_id=(SELECT id FROM users WHERE login='asel')`, a)
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент 1", "amount": 1_000_000, "date": "2026-12-08", "first_payment": 400_000})
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент 2", "amount": 600_000, "date": "2026-11-10", "first_payment": 300_000})
	dir.ok("POST", "/api/salesplan", map[string]any{"month": "2026-12", "dept_id": a, "amount": 2_000_000})
	m := dir.ok("GET", "/api/salesplan?month=2026-12", nil)
	var sum int64
	for _, x := range m["days"].([]any) {
		d := x.(map[string]any)
		if d["day"] == "2026-12-08" && num(d["fact"]) != 400_000 {
			t.Fatalf("8 декабря должно прийти 400 000: %v", d)
		}
		sum += num(d["fact"])
	}
	if sum != 400_000 || m["today"] != "2026-12-16" {
		t.Fatalf("по дням за декабрь %d, сегодня %v", sum, m["today"])
	}
	months := dir.ok("GET", "/api/salesplan/months", nil)["months"].([]any)
	got := map[string][2]int64{}
	for _, x := range months {
		r := x.(map[string]any)
		got[r["month"].(string)] = [2]int64{num(r["plan"]), num(r["fact"])}
	}
	if got["2026-12"] != [2]int64{2_000_000, 400_000} || got["2026-11"][1] != 300_000 {
		t.Fatalf("отчёт по месяцам: %v", got)
	}
	if mine := s1.ok("GET", "/api/salesplan/months", nil)["months"].([]any); len(mine) == 0 {
		t.Fatal("продажник не видит свой отчёт")
	}
	emp["docs"].no("GET", "/api/salesplan/months", nil)
}
