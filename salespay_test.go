package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// ---------- расчёт (чистые функции) ----------

func tWorld(staff []*SpStaff, deals []*spDeal) *spWorld {
	w := &spWorld{staff: staff, byID: map[int64]*SpStaff{}, depts: map[int64]*SpDept{1: {ID: 1, Name: "Отдел продаж", Kind: "sales", Plan: 10_000_000}},
		dealByID: map[int64]*spDeal{}, ov: map[string]spOv{}, entries: map[int64]map[string]spEntry{}, items: map[int64][]SpItem{},
		payouts: map[int64][]SpPayout{}, advQ: map[int64]map[string]int64{}, snaps: map[string]spSnap{}, closed: map[string]spClosed{},
		cache: map[string]map[int64]*SpRow{}, personal: map[int64]map[string][]*spDeal{}, autoFrom: "2026-02", today: "2026-12-11",
		nowT: time.Date(2026, 12, 11, 12, 0, 0, 0, time.Local)}
	for _, s := range staff {
		w.byID[s.ID] = s
	}
	for _, d := range deals {
		w.deals = append(w.deals, d)
		w.dealByID[d.ID] = d
	}
	return w
}

var dealSeq int64

func tDeal(seller, dept int64, date string, amount int64, pays ...Payment) *spDeal {
	dealSeq++
	return &spDeal{Deal: &Deal{ID: dealSeq, Date: date, Amount: amount, Payments: pays}, Seller: seller, DeptID: dept}
}

func pay(date string, amount int64) Payment { return Payment{Date: date, Amount: amount} }

func staff(id int64, kind string) *SpStaff {
	one := int64(1)
	return &SpStaff{ID: id, Name: fmt.Sprintf("Сотрудник %d", id), Kind: kind, DeptID: &one, Rule: defaultRule(kind)}
}

func weekBonus(rows []SpWeekRow) map[string]int64 {
	out := map[string]int64{}
	for _, r := range rows {
		if r.Bonus != 0 {
			out[r.Key] = r.Bonus
		}
	}
	return out
}

func TestSpWeeksSundayRule(t *testing.T) {
	// 1 марта 2026 — воскресенье: неделя 23 фев – 1 мар целиком относится к марту
	w := weeksOfMonth("2026-03", nil)
	if len(w) != 5 || w[0].Key != "2026-02-23" || w[4].Key != "2026-03-23" || w[0].Num != 1 {
		t.Fatalf("недели марта: %+v", w)
	}
	if payMonthOf("2026-03-30", nil) != "2026-04" {
		t.Fatal("неделя 30 мар – 5 апр должна быть в апреле")
	}
	ov := map[string]spOv{"2026-02-23": {Month: "2026-02"}}
	if w := weeksOfMonth("2026-03", ov); len(w) != 4 || w[0].Key != "2026-03-02" {
		t.Fatalf("ручное назначение недели не сработало: %+v", w)
	}
	if w := weeksOfMonth("2026-02", ov); w[len(w)-1].Key != "2026-02-23" || !w[len(w)-1].Over {
		t.Fatalf("неделя должна перейти в февраль: %+v", w)
	}
}

func TestSpManagerWeeks(t *testing.T) {
	m := staff(1, "manager")
	a := tDeal(1, 1, "2026-03-03", 500_000, pay("2026-03-03", 300_000)) // 60% — активна
	b := tDeal(1, 1, "2026-03-04", 600_000, pay("2026-03-04", 100_000)) // 17% — ещё нет
	c := tDeal(1, 1, "2026-03-05", 2_000_000)                           // крупная: фикс сразу
	d := tDeal(1, 1, "2026-03-10", 400_000, pay("2026-03-10", 400_000))
	e := tDeal(1, 1, "2026-02-24", 300_000, pay("2026-02-24", 300_000)) // неделя 23.02 — в марте
	f := tDeal(1, 1, "2026-03-11", 700_000, pay("2026-03-11", 700_000))
	f.Program = "4+6"
	w := tWorld([]*SpStaff{m}, []*spDeal{a, b, c, d, e, f})
	got := weekBonus(w.weekRows(m, "2026-03"))
	// неделя 02.03: две активные (A и крупная C) → 15% с A + 200 000 за C
	// неделя 09.03: D и F (4+6 у менеджера считается) → 15%
	want := map[string]int64{"2026-02-23": 30_000, "2026-03-02": 75_000 + 200_000, "2026-03-09": (400_000 + 700_000) * 15 / 100}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("недели: %v, ждали %v", got, want)
	}
	// «не начислять по 4+6/6+6 и без комиссии» (бывшее исключение по id в коде Бугмашины)
	m.Rule.SkipSpecial = true
	w = tWorld([]*SpStaff{m}, []*spDeal{a, b, c, d, e, f})
	if got := weekBonus(w.weekRows(m, "2026-03"))["2026-03-09"]; got != 40_000 {
		t.Fatalf("4+6 должен быть исключён: %d", got)
	}
	// до начала авторасчёта бонус вносили вручную
	old := tDeal(1, 1, "2026-01-13", 500_000, pay("2026-01-13", 500_000))
	w = tWorld([]*SpStaff{staff(1, "manager")}, []*spDeal{old})
	rows := w.weekRows(w.staff[0], "2026-01")
	if len(weekBonus(rows)) != 0 || !rows[0].Manual {
		t.Fatalf("до 2026-02 авто-бонуса нет: %+v", rows)
	}
}

func TestSpClawbackOnce(t *testing.T) {
	m := staff(1, "manager")
	d := tDeal(1, 1, "2026-03-10", 400_000, pay("2026-03-10", 400_000))
	d.Refunds = []Refund{{Date: "2026-04-07", Amount: 200_000}, {Date: "2026-04-20", Amount: 200_000}}
	w := tWorld([]*SpStaff{m}, []*spDeal{d})
	if got := weekBonus(w.weekRows(m, "2026-03"))["2026-03-09"]; got != 40_000 {
		t.Fatalf("возврат не должен менять мартовскую неделю: %d", got)
	}
	apr := w.weekRows(m, "2026-04")
	var claw, total int64
	for _, r := range apr {
		claw += r.Claw
		total += r.Bonus
	}
	if claw != 40_000 || total != -40_000 || weekBonus(apr)["2026-04-06"] != -40_000 {
		t.Fatalf("снять нужно один раз 40 000 в неделе возврата: claw %d, итог %d, %v", claw, total, weekBonus(apr))
	}
	// частичный возврат, договор действует — бонус не снимается
	d.Resolution = RefPartial
	w = tWorld([]*SpStaff{m}, []*spDeal{d})
	for _, r := range w.weekRows(m, "2026-04") {
		if r.Claw != 0 {
			t.Fatal("частичный возврат не расторгает договор")
		}
	}
	// за сделку без бонуса снимать нечего
	n := tDeal(1, 1, "2026-03-10", 600_000, pay("2026-03-10", 100_000))
	n.Refunds = []Refund{{Date: "2026-04-07", Amount: 100_000}}
	w = tWorld([]*SpStaff{m}, []*spDeal{n})
	for _, r := range w.weekRows(m, "2026-04") {
		if r.Claw != 0 {
			t.Fatal("бонуса не было — снимать нечего")
		}
	}
}

func TestSpCenterAndRop(t *testing.T) {
	c := staff(2, "center")
	f := tDeal(2, 1, "2026-03-03", 1_000_000, pay("2026-03-03", 300_000), pay("2026-03-17", 200_000))
	f.Refunds = []Refund{{Date: "2026-03-18", Amount: 100_000}}
	w := tWorld([]*SpStaff{c}, []*spDeal{f})
	got := weekBonus(w.weekRows(c, "2026-03"))
	if got["2026-03-02"] != 90_000 || got["2026-03-16"] != 30_000 || len(got) != 2 {
		t.Fatalf("ЦЕНТР: %v", got)
	}
	// РОП: 10% от договоров отдела по неделям, сделки до найма не считаются
	r := staff(3, "rop")
	r.HireDate = "2026-03-04"
	deals := []*spDeal{
		tDeal(1, 1, "2026-02-24", 300_000), tDeal(1, 1, "2026-03-03", 500_000),
		tDeal(1, 1, "2026-03-04", 600_000), tDeal(1, 1, "2026-03-05", 2_000_000), tDeal(1, 1, "2026-03-10", 400_000),
		tDeal(1, 2, "2026-03-10", 9_000_000), // чужой отдел
	}
	w = tWorld([]*SpStaff{r}, deals)
	got = weekBonus(w.weekRows(r, "2026-03"))
	if got["2026-03-02"] != 260_000 || got["2026-03-09"] != 40_000 || len(got) != 2 {
		t.Fatalf("РОП: %v", got)
	}
}

func TestSpSettle(t *testing.T) {
	// аванс сначала закрывает бонус
	s := spSettle(300_000, 100_000, 50_000, 0, 0, 0, 0)
	if s.BonusEarned != 200_000 || s.BonusRemaining != 150_000 || s.SalaryRemaining != 100_000 || s.PaidTotal != 50_000 || s.NetRemaining != 250_000 || s.AdvanceDebt != 0 {
		t.Fatalf("%+v", s)
	}
	// аванс больше начисленного — долг
	s = spSettle(100_000, 100_000, 150_000, 0, 0, 0, 0)
	if s.AdvanceDebt != 50_000 || s.NetRemaining != 0 || s.PaidTotal != 100_000 {
		t.Fatalf("%+v", s)
	}
	// долг прошлого месяца гасится окладом, потом бонусом
	s = spSettle(200_000, 100_000, 0, 0, 0, 0, 30_000)
	if s.CarriedFromSalary != 30_000 || s.SalaryRemaining != 70_000 || s.NetRemaining != 170_000 || s.CarriedDebtOut != 0 {
		t.Fatalf("%+v", s)
	}
	s = spSettle(150_000, 0, 0, 0, 0, 100_000, 80_000) // оклада нет: долг из непроведённого бонуса
	if s.CarriedFromBonus != 50_000 || s.CarriedDebtOut != 30_000 || s.NetRemaining != 0 || s.AdvanceDebt != 30_000 {
		t.Fatalf("%+v", s)
	}
	// переплата
	if s := spSettle(100_000, 0, 0, 0, 0, 130_000, 0); s.Overpaid != 30_000 {
		t.Fatalf("%+v", s)
	}
	// неделя выплачена, потом удержание: лишнее с недели засчитывается в оклад (в Бугмашине — переплата)
	if s := spSettle(200_000, 100_000, 0, 0, 0, 120_000, 0); s.SalaryRemaining != 80_000 || s.NetRemaining != 80_000 {
		t.Fatalf("%+v", s)
	}
	if s := spSettle(200_000, 100_000, 0, 80_000, 0, 120_000, 0); s.Overpaid != 0 || s.NetRemaining != 0 || s.PaidTotal != 200_000 {
		t.Fatalf("%+v", s)
	}
}

func TestSpSalaryProrate(t *testing.T) {
	st := &SpStaff{Salary: 220_000, HireDate: "2026-03-16"}
	if got := spSalary(st, "2026-03"); got != 120_000 { // 12 из 22 рабочих дней
		t.Fatalf("пропорция: %d", got)
	}
	if spSalary(st, "2026-02") != 0 || spSalary(st, "2026-04") != 220_000 {
		t.Fatal("до найма оклада нет, после — полный")
	}
}

func TestSpDebtCarried(t *testing.T) {
	m := staff(1, "manager")
	m.Salary = 100_000
	w := tWorld([]*SpStaff{m}, nil)
	w.items[1] = []SpItem{{StaffID: 1, Month: "2026-03", Kind: "advance", Amount: 150_000}}
	if r := w.rows("2026-03")[1]; r.Settle.AdvanceDebt != 50_000 {
		t.Fatalf("долг марта: %+v", r.Settle)
	}
	r := w.rows("2026-04")[1] // долг марта гасится невыплаченным окладом апреля
	if r.CarriedIn != 50_000 || r.Settle.SalaryRemaining != 50_000 || r.Settle.AdvanceDebt != 0 {
		t.Fatalf("апрель: перенос %d, %+v", r.CarriedIn, r.Settle)
	}
	if r := w.rows("2026-05")[1]; r.CarriedIn != 0 || r.Settle.SalaryRemaining != 100_000 {
		t.Fatalf("май: долг уже погашен, %d %+v", r.CarriedIn, r.Settle)
	}
	// оклада нет (принят в июне): долг марта идёт через пустые месяцы дальше
	m2 := staff(2, "manager")
	m2.Salary, m2.HireDate = 100_000, "2026-06-01"
	w = tWorld([]*SpStaff{m2}, nil)
	w.items[2] = []SpItem{{StaffID: 2, Month: "2026-03", Kind: "advance", Amount: 30_000}}
	if r := w.rows("2026-06")[2]; r.CarriedIn != 30_000 || r.Settle.SalaryRemaining != 70_000 {
		t.Fatalf("июнь: перенос %d, %+v", r.CarriedIn, r.Settle)
	}
}

// ---------- доступ и выплаты (через сервер) ----------

func addSeller(t *testing.T, dir *client, login, name string) *client {
	t.Helper()
	dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": "sales", "password": "pass" + login, "salary": 100000})
	c := newClient(t, dir.srv)
	c.ok("POST", "/api/login", map[string]string{"login": login, "password": "pass" + login})
	return c
}

func TestSalesSellerSeesOnlyOwn(t *testing.T) {
	dir, emp := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	s2 := addSeller(t, dir, "bota2", "Ботагоз Пробная")
	// сделку директора с менеджером «Асель Тестова» видит только Асель
	did := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент Директора", "amount": 900_000, "date": "2026-03-03", "manager": "Асель Тестова", "first_payment": 500_000})["id"])
	// Ботагоз заводит свою сделку сама
	bid := num(s2.ok("POST", "/api/my/deals", map[string]any{"client": "Секретный Клиент", "amount": 777_777, "date": "2026-03-04", "first_payment": 100_000})["id"])
	m1 := s1.ok("GET", "/api/my/sales", nil)
	b1, _ := json.Marshal(m1)
	if l := m1["deals"].([]any); len(l) != 1 || num(l[0].(map[string]any)["id"]) != did {
		t.Fatalf("Асель видит не свои сделки: %s", b1)
	}
	if strings.Contains(string(b1), "Секретный") || strings.Contains(string(b1), "777777") {
		t.Fatalf("Асель видит чужие деньги: %s", b1)
	}
	b2, _ := json.Marshal(s2.ok("GET", "/api/my/sales", nil))
	if !strings.Contains(string(b2), "Секретный Клиент") || strings.Contains(string(b2), "Клиент Директора") {
		t.Fatalf("Ботагоз: %s", b2)
	}
	// продажник не вносит оплату в чужую сделку и не видит общие разделы
	s1.no("POST", fmt.Sprintf("/api/my/deals/%d/items", bid), map[string]any{"kind": "payment", "date": "2026-03-05", "amount": 1})
	s1.ok("POST", fmt.Sprintf("/api/my/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-03-05", "amount": 100_000})
	// больше остатка по договору продажник не вносит (иначе раздувается бонус)
	if e := s1.no("POST", fmt.Sprintf("/api/my/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-03-05", "amount": 900_000}); !strings.Contains(e, "больше, чем осталось") {
		t.Fatalf("переплата продажника принята: %q", e)
	}
	for _, p := range []string{"/api/deals", "/api/salespay", "/api/salespay/staff", "/api/payroll", "/api/advances", "/api/users", "/api/summary"} {
		s1.no("GET", p, nil)
	}
	s1.no("POST", "/api/deals", map[string]any{"client": "x", "amount": 1})
	if l := s1.list("/api/students"); len(l) != 0 {
		t.Fatalf("продажник видит студентов: %v", l)
	}
	// сотрудники исполнения в продажи и зарплату продаж не попадают
	for _, c := range emp {
		c.no("GET", "/api/my/sales", nil)
		c.no("POST", "/api/my/deals", map[string]any{"client": "x", "amount": 1})
		c.no("GET", "/api/salespay", nil)
		c.no("GET", "/api/salespay/report", nil)
	}
	// у директора: сделка Ботагоз с её именем, продажники не попали в «Зарплату и премии» отдела исполнения
	d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", bid), nil)
	if d["manager"] != "Ботагоз Пробная" || num(d["paid"]) != 100_000 {
		t.Fatalf("сделка продажника у директора: %v", d)
	}
	pr, _ := json.Marshal(dir.ok("GET", "/api/payroll?month=2026-03", nil))
	if strings.Contains(string(pr), "Асель") {
		t.Fatal("продажник попал в зарплату отдела исполнения")
	}
	// права продажника выключает директор
	dir.ok("POST", "/api/salespay/settings", map[string]string{"sp_sell_create": "0", "sp_sell_pay": "0", "sp_sell_salary": "0"})
	s1.no("POST", "/api/my/deals", map[string]any{"client": "x", "amount": 1, "date": "2026-03-05"})
	s1.no("POST", fmt.Sprintf("/api/my/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-03-05", "amount": 1})
	if m := s1.ok("GET", "/api/my/sales", nil); m["pay"] != nil {
		t.Fatal("зарплата скрыта директором, но отдана")
	}
}

func spRowOf(t *testing.T, m map[string]any, name string) map[string]any {
	t.Helper()
	for _, x := range m["rows"].([]any) {
		if r := x.(map[string]any); r["name"] == name {
			return r
		}
	}
	t.Fatalf("нет строки %s", name)
	return nil
}

func TestSalesPayFlow(t *testing.T) {
	dir, _ := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	// две оплаченные сделки в одной неделе → 15%
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент 1", "amount": 500_000, "date": "2026-03-03", "first_payment": 500_000})
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент 2", "amount": 300_000, "date": "2026-03-04", "first_payment": 300_000})
	m := dir.ok("GET", "/api/salespay?month=2026-03", nil)
	r := spRowOf(t, m, "Асель Тестова")
	if num(r["sales_bonus"]) != 120_000 || num(r["salary"]) != 100_000 || num(r["gross"]) != 220_000 {
		t.Fatalf("строка: бонус %v, оклад %v, итого %v", r["sales_bonus"], r["salary"], r["gross"])
	}
	sid := num(r["staff_id"])
	// продажник видит свою неделю и бонус
	my := s1.ok("GET", "/api/my/sales?month=2026-03", nil)["pay"].(map[string]any)
	if num(my["sales_bonus"]) != 120_000 {
		t.Fatalf("продажник: %v", my)
	}
	// выплата недели, удержание, «Провести бонус», «Оплатить оклад»
	dir.ok("POST", "/api/salespay/week-pay", map[string]any{"staff_id": sid, "week": "2026-03-02", "paid": true})
	dir.ok("POST", "/api/salespay/items", map[string]any{"staff_id": sid, "month": "2026-03", "kind": "deduction", "amount": 20_000, "note": "штраф"})
	r = spRowOf(t, dir.ok("GET", "/api/salespay?month=2026-03", nil), "Асель Тестова")
	if num(r["weekly_paid"]) != 120_000 || num(r["gross"]) != 200_000 {
		t.Fatalf("после недели: %v / %v", r["weekly_paid"], r["gross"])
	}
	dir.ok("POST", "/api/salespay/pay", map[string]any{"staff_id": sid, "month": "2026-03", "action": "salary"})
	r = spRowOf(t, dir.ok("GET", "/api/salespay?month=2026-03", nil), "Асель Тестова")
	st := r["settle"].(map[string]any)
	// бонус 120 000 выплачен неделей, удержание 20 000 съедает часть оклада: оклад к выплате 80 000
	if num(r["salary_paid"]) != 80_000 || num(st["net_remaining"]) != 0 || num(st["overpaid"]) != 0 {
		t.Fatalf("после оклада: %v %v", r["salary_paid"], st)
	}
	// аванс из раздела «Аванс» вычитается в зарплате продаж
	aid := num(s1.ok("POST", "/api/advance", map[string]any{"amount": 10_000})["id"])
	dir.ok("POST", fmt.Sprintf("/api/advances/%d/decide", aid), map[string]any{"action": "pay"})
	mon := now().Format("2006-01")
	r = spRowOf(t, dir.ok("GET", "/api/salespay?month="+mon, nil), "Асель Тестова")
	if num(r["advance_qoldau"]) != 10_000 {
		t.Fatalf("аванс: %v", r["advance_qoldau"])
	}
	// закрытый месяц: правки запрещены, цифры заморожены
	dir.ok("POST", "/api/salespay/close", map[string]any{"month": "2026-03", "closed": true})
	dir.no("POST", "/api/salespay/items", map[string]any{"staff_id": sid, "month": "2026-03", "kind": "bonus", "amount": 1})
	dir.no("POST", "/api/salespay/week-pay", map[string]any{"staff_id": sid, "week": "2026-03-02", "paid": false})
	s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент 3", "amount": 400_000, "date": "2026-03-05", "first_payment": 400_000})
	r = spRowOf(t, dir.ok("GET", "/api/salespay?month=2026-03", nil), "Асель Тестова")
	if num(r["sales_bonus"]) != 120_000 || r["frozen"] != true {
		t.Fatalf("закрытый месяц изменился: %v", r["sales_bonus"])
	}
	diff := dir.ok("GET", "/api/salespay/recheck?month=2026-03", nil)["diff"].([]any)
	if len(diff) != 1 {
		t.Fatalf("сверка должна показать новую сделку: %v", diff)
	}
	dir.ok("POST", "/api/salespay/close", map[string]any{"month": "2026-03", "closed": false})
	r = spRowOf(t, dir.ok("GET", "/api/salespay?month=2026-03", nil), "Асель Тестова")
	if num(r["sales_bonus"]) != 180_000 { // три сделки за неделю: 15% с 1 200 000
		t.Fatalf("после открытия: %v", r["sales_bonus"])
	}
	rep := dir.ok("GET", "/api/salespay/report", nil)
	if len(rep["months"].([]any)) == 0 {
		t.Fatal("пустой отчёт")
	}
}

// ---------- перенос из Бугмашины ----------

const bmPayrollJSON = `[{"id":"main","data":{
 "departments":[{"id":"d1","name":"Отдел продаж","planMonthly":5000000},{"id":"dc","name":"ЦЕНТР"},{"id":"dp","name":"6+6"}],
 "employees":[
  {"id":"e1","name":"Асель Тестова","position":"Менеджер","salary":100000,"departmentId":"d1","bonusRule":{"personalPct":10}},
  {"id":"emp_test_head","name":"Руслан Примеров","position":"Руководитель отдела продаж","salary":300000,"departmentId":"d1"},
  {"id":"e3","name":"Медет Центров","position":"Менеджер","departmentId":"dc"},
  {"id":"e4","name":"Ушедший Сотрудник","position":"Менеджер","departmentId":"d1","bonusRule":{"personalPct":12}}],
 "sales":[
  {"id":"s1","date":"2026-03-03","employeeId":"e1","departmentId":"d1","client":"Клиент Один","amount":500000,"payments":[{"date":"2026-03-03","amount":500000}]},
  {"id":"s2","date":"2026-03-04","employeeId":"e1","departmentId":"d1","client":"Клиент Два","amount":300000,"payments":[{"date":"2026-03-04","amount":300000}]},
  {"id":"s3","date":"2026-03-10","employeeId":"e3","departmentId":"dc","client":"Клиент Три","amount":1000000,"payments":[{"date":"2026-03-10","amount":200000}]}],
 "periods":[{"id":"2026-03","entries":[
  {"employeeId":"e1","bonus":5000,"deduction":0,"status":"paid","items":[{"id":"i1","kind":"bonus","amount":7000,"note":"разовый"},{"id":"i2","kind":"advance","amount":20000},{"id":"i3","kind":"deduction","amount":3000}],
   "monthPayout":{"paidAt":1775000000000,"paidBy":"Бухгалтер","amount":1000},"salaryPayout":{"paidAt":1775000000000,"amount":100000},"topUps":[{"paidAt":1775100000000,"amount":500}],
   "attachments":[{"name":"чек.pdf"}]},
  {"employeeId":"e9","bonus":1}]}],
 "weeklyPayouts":{"e1__2026-03-02":{"paidAt":1774800000000,"paidBy":"Бухгалтер"}},
 "closedPeriods":["2026-02"],
 "weekMonthOverrides":{"2026-03-30":{"payrollMonth":"2026-03","weekNumber":6}},
 "snapshots":{"2026-02":{"employees":[{"id":"e1","name":"Асель Тестова","position":"Менеджер","salary":90000,"departmentId":"d1"},{"id":"e5","name":"Уволенная","position":"Менеджер","departmentId":"d1"}],"departments":[{"id":"d1","name":"Отдел продаж"}]}},
 "advanceRequests":[{"id":"r1","employeeId":"e1","amount":20000,"status":"paid","entryItemId":"i2","payrollMonth":"2026-03","payrollWeek":"2026-03-02"}]
}}]`

func TestSalesPayImport(t *testing.T) {
	// исключение «по id в коде» проверяем на выдуманном id: настоящий хранится хешем
	h := sha256.Sum256([]byte("emp_test_head"))
	spSkipSpecialIDs[hex.EncodeToString(h[:])] = true
	defer delete(spSkipSpecialIDs, hex.EncodeToString(h[:]))
	dir, _ := setupTeam(t)
	addSeller(t, dir, "asel", "Асель Тестова")
	data := []byte(bmPayrollJSON)
	if code, _ := dir.importTo("/api/deals/import", "app_state.json", data, true); code != 200 {
		t.Fatal("сделки не перенеслись")
	}
	if code, _ := dir.importTo("/api/advances/import", "app_state.json", data, true); code != 200 {
		t.Fatal("авансы не перенеслись")
	}
	before := len(dir.ok("GET", "/api/salespay/staff", nil)["staff"].([]any)) // карточка продажника из учётки
	code, rep := dir.importTo("/api/salespay/import", "app_state.json", data, false)
	if code != 200 || rep["done"] == true || num(rep["staff_new"]) != 4 {
		t.Fatalf("предпросмотр: %d %v", code, rep)
	}
	if n := len(dir.ok("GET", "/api/salespay/staff", nil)["staff"].([]any)); n != before {
		t.Fatalf("предпросмотр что-то записал: %d", n)
	}
	b, _ := json.Marshal(rep)
	for _, want := range []string{"Ушедший Сотрудник: в Бугмашине личный % = 12", "не переносятся", "Руслан Примеров"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("в предпросмотре нет «%s»: %s", want, b)
		}
	}
	code, rep = dir.importTo("/api/salespay/import", "app_state.json", data, true)
	if code != 200 || rep["done"] != true {
		t.Fatalf("перенос: %d %v", code, rep)
	}
	// повтор не создаёт дублей
	_, rep2 := dir.importTo("/api/salespay/import", "app_state.json", data, true)
	if num(rep2["staff_new"]) != 0 || num(rep2["items_new"]) != 0 || num(rep2["payouts_new"]) != 0 || num(rep2["weeks_new"]) != 0 {
		t.Fatalf("повтор создал дубли: %v", rep2)
	}
	st := dir.ok("GET", "/api/salespay/staff", nil)
	var asel, bau, medet map[string]any
	for _, x := range st["staff"].([]any) {
		s := x.(map[string]any)
		switch s["name"] {
		case "Асель Тестова":
			asel = s
		case "Руслан Примеров":
			bau = s
		case "Медет Центров":
			medet = s
		}
	}
	if asel == nil || asel["user_id"] == nil || asel["ext_id"] != "e1" {
		t.Fatalf("Асель не привязана к учётке: %v", asel)
	}
	if bau["kind"] != "rop" || !bau["rule"].(map[string]any)["skip_special"].(bool) || medet["kind"] != "center" {
		t.Fatalf("виды бонуса: %v / %v", bau, medet)
	}
	if n := len(st["staff"].([]any)); n != 5 { // 4 из списка + уволенная из снимка
		t.Fatalf("сотрудников: %d", n)
	}
	m := dir.ok("GET", "/api/salespay?month=2026-03", nil)
	r := spRowOf(t, m, "Асель Тестова")
	// 15% с 800 000 = 120 000; ручной бонус 5 000 + 7 000; удержание 3 000; аванс 20 000 — из раздела «Аванс»
	if num(r["sales_bonus"]) != 120_000 || num(r["manual_bonus"]) != 12_000 || num(r["deduction"]) != 3_000 || num(r["advance_qoldau"]) != 20_000 || num(r["advance_items"]) != 0 {
		t.Fatalf("строка Асель: %v", r)
	}
	if num(r["weekly_paid"]) != 120_000 || num(r["bonus_paid"]) != 1_000 || num(r["topups"]) != 500 || num(r["salary_paid"]) != 100_000 {
		t.Fatalf("выплаты Асель: %v", r)
	}
	if w := m["weeks"].([]any); len(w) != 6 { // неделя 30.03 отнесена к марту вручную
		t.Fatalf("недель в марте: %d", len(w))
	}
	medetRow := spRowOf(t, m, "Медет Центров")
	if num(medetRow["sales_bonus"]) != 60_000 { // ЦЕНТР: 30% от 200 000 пришедших
		t.Fatalf("ЦЕНТР: %v", medetRow["sales_bonus"])
	}
	// февраль закрыт при переносе и показан по снимку
	feb := dir.ok("GET", "/api/salespay?month=2026-02", nil)
	if feb["closed"] != true {
		t.Fatal("февраль должен быть закрыт")
	}
	if r := spRowOf(t, feb, "Асель Тестова"); num(r["salary"]) != 90_000 || r["frozen"] != true {
		t.Fatalf("снимок февраля: %v", r)
	}
	// продажник после переноса видит свою неделю
	s1 := newClient(t, dir.srv)
	s1.ok("POST", "/api/login", map[string]string{"login": "asel", "password": "passasel"})
	my := s1.ok("GET", "/api/my/sales?month=2026-03", nil)
	if l := my["deals"].([]any); len(l) != 2 {
		t.Fatalf("сделки продажника после переноса: %d", len(l))
	}
}

func TestSalesStaffSalaryFollowsUser(t *testing.T) {
	dir, _ := setupTeam(t)
	addSeller(t, dir, "asel", "Асель Тестова")
	var uid int64
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["login"] == "asel" {
			uid = num(u["id"])
		}
	}
	card := func() map[string]any {
		return dir.ok("GET", "/api/salespay/staff", nil)["staff"].([]any)[0].(map[string]any)
	}
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", uid), map[string]any{"salary": 150000})
	if c := card(); num(c["salary"]) != 150000 {
		t.Fatalf("оклад из учётки не подтянулся: %v", c["salary"])
	}
	// поменяли в «Зарплате продаж» — дальше оклад живёт там
	dir.ok("PATCH", fmt.Sprintf("/api/salespay/staff/%d", num(card()["id"])), map[string]any{"salary": 120000})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", uid), map[string]any{"salary": 90000})
	if c := card(); num(c["salary"]) != 120000 {
		t.Fatalf("правка директора перезаписана: %v", c["salary"])
	}
}
