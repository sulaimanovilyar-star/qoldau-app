package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Проверки версии 1.9.0: рабочий день со входа, выход программы в конце дня и переработка,
// штрафы и порядок списания, выплаты зарплаты и долг, вход директора под учёткой сотрудника,
// реакции в ленте, вкладки браузера, обязательный чек у расхода.

// setClock: «сейчас» в программе — заданное время; возвращает функцию, чтобы передвинуть часы.
func setClock(t *testing.T, at string) func(string) {
	t.Helper()
	cur := parseTS(at)
	if cur.IsZero() {
		t.Fatalf("неверное время %q", at)
	}
	old := now
	now = func() time.Time { return cur }
	t.Cleanup(func() { now = old })
	return func(s string) { cur = parseTS(s) }
}

func workdayOf(t *testing.T, uid int64, day string) *workday {
	t.Helper()
	wd, ok := getWorkday(uid, day)
	if !ok {
		t.Fatalf("нет рабочего дня у %d за %s", uid, day)
	}
	return wd
}

func liveOfStatus(m map[string]any) (string, string) {
	l, _ := m["live"].(map[string]any)
	if l == nil {
		return "", ""
	}
	c, _ := l["color"].(string)
	x, _ := l["text"].(string)
	return c, x
}

func TestWorkdayLoginKickOvertime(t *testing.T) {
	clock := setClock(t, "2026-12-07 09:50:00") // понедельник
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	docs, apply, visa := emp["docs"], emp["apply"], emp["visa"]
	day := "2026-12-07"

	// вход по логину и паролю — начало рабочего дня, без опоздания
	if wd := workdayOf(t, ids["docs"], day); wd.Came != "2026-12-07 09:50:00" || wd.Left != "" {
		t.Fatalf("приход при входе: %+v", wd)
	}
	if c, _ := liveOfStatus(docs.ok("GET", "/api/time/me", nil)["status"].(map[string]any)); c != "green" {
		t.Errorf("утром полоска должна быть зелёной: %s", c)
	}
	var lateN int
	db.QueryRow(`SELECT COUNT(*) FROM violations WHERE kind='late'`).Scan(&lateN)
	eq(t, "опозданий при входе в 09:50", lateN, 0)
	// директор время не отмечает
	if _, ok := getWorkday(ids["director"], day); ok {
		t.Error("у директора не должно быть рабочего дня")
	}

	clock("2026-12-07 13:30:00")
	apply.ok("POST", "/api/time/ping", nil)
	dir.ok("GET", "/api/meta", nil)
	if c, x := liveOfStatus(docs.ok("POST", "/api/time/ping", nil)); c != "yellow" || !strings.Contains(x, "обед") {
		t.Errorf("в обед полоска жёлтая: %s %s", c, x)
	}
	// «Закончить работу» и возвращение в тот же день: перерыв между ними не работа
	clock("2026-12-07 15:00:00")
	visa.ok("POST", "/api/time/out", nil)
	if c, x := liveOfStatus(visa.ok("GET", "/api/time/me", nil)["status"].(map[string]any)); c != "red" || !strings.Contains(x, "ушёл в 15:00") {
		t.Errorf("ушёл раньше конца дня — красная: %s %s", c, x)
	}
	clock("2026-12-07 15:30:00")
	visa.ok("POST", "/api/logout", nil)
	visa.ok("POST", "/api/login", map[string]string{"login": "uvisa", "password": "passvisa"})
	if wd := workdayOf(t, ids["visa"], day); wd.Left != "" || wd.GapMin != 30 {
		t.Fatalf("вернулся в 15:30: %+v", wd)
	}

	clock("2026-12-07 18:55:00")
	for _, c := range []*client{docs, apply, visa} {
		c.ok("POST", "/api/time/ping", nil)
	}
	apply.ok("POST", "/api/time/away", map[string]string{"kind": "brk"}) // отошёл и не вернулся до конца дня

	// 19:01 — программа сама закрывает день и выводит сотрудников (один раз)
	clock("2026-12-07 19:01:00")
	endOfDayKick()
	for _, r := range []string{"docs", "apply", "visa"} {
		if wd := workdayOf(t, ids[r], day); wd.Left != "2026-12-07 19:00:00" {
			t.Errorf("%s: день должен закрыться в 19:00, а не %q", r, wd.Left)
		}
	}
	if id, _, _ := openAway(ids["apply"]); id != 0 {
		t.Error("перерыв должен закрыться в конце дня")
	}
	code, m, _ := docs.do("GET", "/api/time/me", nil)
	if code != 401 || !strings.Contains(fmt.Sprint(m["error"]), "Рабочий день закончился в 19:00") {
		t.Fatalf("после конца дня сотрудник выходит с объяснением: %d %v", code, m)
	}
	if code, _, _ := docs.do("GET", "/api/time/me", nil); code != 401 {
		t.Fatal("сессия должна быть удалена")
	}
	dir.ok("GET", "/api/meta", nil) // директора не выводит

	// повторный вход после конца дня — переработка
	clock("2026-12-07 19:30:00")
	docs.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
	st := docs.ok("GET", "/api/time/me", nil)["status"].(map[string]any)
	if c, x := liveOfStatus(st); st["overtime"] != true || c != "green" || !strings.Contains(x, "переработка с 19:30") {
		t.Fatalf("переработка: %v", st)
	}
	clock("2026-12-07 19:31:00")
	endOfDayKick() // второй раз за день не выводит
	docs.ok("GET", "/api/time/me", nil)
	clock("2026-12-07 20:45:00")
	docs.ok("POST", "/api/time/ping", nil)
	docs.ok("POST", "/api/logout", nil)
	if wd := workdayOf(t, ids["docs"], day); wd.OtMin != 75 || wd.OtStart != "" {
		t.Fatalf("переработка 19:30–20:45 = 75 мин: %+v", wd)
	}
	docs.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
	days := docs.ok("GET", "/api/time/me?month=2026-12", nil)["days"].([]any)
	d0 := days[0].(map[string]any)
	eq(t, "переработка за день", num(d0["overtime_min"]), 75)
	eq(t, "отработано: 09:50–19:00 без обеда + 75", num(d0["worked_min"]), 490+75)
	clock("2026-12-07 20:50:00")
	docs.ok("POST", "/api/time/out", nil) // «Закончить работу» во время переработки
	if wd := workdayOf(t, ids["docs"], day); wd.OtMin != 75+5 || wd.OtStart != "" {
		t.Fatalf("переработка после второго входа: %+v", wd)
	}
}

func TestOvertimeClosedWhenProgramClosed(t *testing.T) {
	clock := setClock(t, "2026-12-07 19:20:00") // пришёл уже после конца дня
	_, emp := setupTeam(t)
	docs := emp["docs"]
	st := docs.ok("GET", "/api/time/me", nil)["status"].(map[string]any)
	if st["overtime"] != true {
		t.Fatalf("вход после 19:00 — сразу переработка: %v", st)
	}
	var lateN int
	db.QueryRow(`SELECT COUNT(*) FROM violations WHERE kind='late'`).Scan(&lateN)
	eq(t, "вход после конца дня — не опоздание", lateN, 0)
	clock("2026-12-07 19:50:00")
	docs.ok("POST", "/api/time/ping", nil)
	clock("2026-12-07 20:30:00") // программу закрыли в 19:50 и не открывали
	closeIdleOvertime()
	var otMin int
	var otStart string
	db.QueryRow(`SELECT ot_min,ot_start FROM workdays WHERE day='2026-12-07'`).Scan(&otMin, &otStart)
	if otMin != 30 || otStart != "" {
		t.Fatalf("переработка до последней активности 19:50: %d %q", otMin, otStart)
	}
}

func TestLateFineOrder(t *testing.T) {
	clock := setClock(t, "2026-12-07 08:00:00")
	dir, _ := setupTeam(t)
	ids := teamIDs(t, dir)
	dir.ok("POST", "/api/settings", map[string]string{"fine_late": "2000", "pay_track_from": "2026-12"})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"salary": 220000, "bonus": 3000})

	late := func(at string) {
		clock(at)
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
	}
	late("2026-12-08 10:30:00") // первое опоздание — сразу штраф
	late("2026-12-09 10:20:00")
	clock("2026-12-09 12:00:00")
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	payOf := func() map[string]any {
		for _, p := range rowsOf(dir.ok("GET", "/api/payroll?month=2026-12", nil)) {
			if num(p["user_id"]) == ids["docs"] {
				return p
			}
		}
		t.Fatal("нет строки сотрудника")
		return nil
	}
	p := payOf()
	if num(p["fines"]) != 4000 || num(p["deductions"]) != 3000 || num(p["salary_fine"]) != 1000 || num(p["bonus_after"]) != 0 {
		t.Fatalf("штрафы сначала с премии, потом с оклада: %v", p)
	}
	if v := p["violations"].([]any)[0].(map[string]any); v["warning"] == true || num(v["amount"]) != 2000 {
		t.Fatalf("первое опоздание без предупреждения: %v", v)
	}
	// оклад за отработанные дни: 3 дня (07.12 — вход в 08:00, 08.12 и 09.12) из 22 (23 будних минус праздник 16.12)
	eq(t, "оклад за дни", num(p["salary_due"]), 30000)
	eq(t, "итого", num(p["total"]), 30000-1000)

	dir.ok("POST", "/api/settings", map[string]string{"fine_order": "bonus"})
	if p := payOf(); num(p["salary_fine"]) != 0 || num(p["total"]) != 30000 {
		t.Fatalf("только с премии — оклад не уменьшается: %v", p)
	}
	dir.ok("POST", "/api/settings", map[string]string{"warn_first_late": "1"})
	if p := payOf(); num(p["fines"]) != 2000 || num(p["warnings"]) != 1 {
		t.Fatalf("первое опоздание — предупреждение, если так выбрано: %v", p)
	}
	dir.ok("POST", "/api/settings", map[string]string{"salary_by_days": "0"})
	if p := payOf(); num(p["salary_due"]) != 220000 {
		t.Fatalf("оклад полностью: %v", p["salary_due"])
	}
	dir.no("POST", "/api/settings", map[string]string{"pay_track_from": "декабрь"})
	dir.ok("POST", "/api/settings", map[string]string{"fine_order": "что-то"})
	eq(t, "неизвестный порядок — с премии и оклада", setting("fine_order"), "bonus_salary")

	// старые месяцы (до начала учёта) считаются по-старому: первое нарушение — предупреждение, оклад полностью
	clock("2026-11-10 10:40:00")
	c := newClient(t, dir.srv)
	c.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
	clock("2026-12-09 12:10:00")
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	for _, x := range rowsOf(dir.ok("GET", "/api/payroll?month=2026-11", nil)) {
		if num(x["user_id"]) == ids["docs"] && (num(x["fines"]) != 0 || x["tracked"] == true) {
			t.Errorf("ноябрь по старым правилам: %v", x)
		}
	}
}

func TestSalaryPaymentsAndCarry(t *testing.T) {
	myPayOpen = true // проверка расчёта, который раньше видел сотрудник; раздел «Моя зарплата» закрыт с 18.12.2026
	t.Cleanup(func() { myPayOpen = false })
	setClock(t, "2026-12-03 09:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	docs := emp["docs"]
	db.Exec(`UPDATE users SET created_at='2026-10-01 10:00:00'`)
	dir.ok("POST", "/api/settings", map[string]string{"pay_track_from": "2026-11", "salary_by_days": "0", "pay_day_to": "7"})
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"salary": 300000, "bonus": 50000})

	row := func(month string) (map[string]any, map[string]any) {
		m := dir.ok("GET", "/api/payroll?month="+month, nil)
		for _, p := range rowsOf(m) {
			if num(p["user_id"]) == ids["docs"] {
				return p, m
			}
		}
		t.Fatal("нет строки")
		return nil, nil
	}
	nov, m := row("2026-11")
	if num(nov["total"]) != 350000 || num(nov["left"]) != 350000 || nov["tracked"] != true {
		t.Fatalf("ноябрь: %v", nov)
	}
	w := m["window"].(map[string]any)
	if w["from"] != "2026-12-01" || w["to"] != "2026-12-07" || w["late"] != false {
		t.Errorf("срок выплаты: %v", w)
	}
	if tot := m["totals"].(map[string]any); num(tot["total"]) < 350000 {
		t.Errorf("итог всем: %v", tot)
	}

	// выплатил часть
	docs.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-11", "amount": 1000, "paid_on": "2026-12-03"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-10", "amount": 1000, "paid_on": "2026-12-03"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-11", "amount": 0, "paid_on": "2026-12-03"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-11", "amount": -5000, "paid_on": "2026-12-03"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2027-01", "amount": 5000, "paid_on": "2026-12-03"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-11", "amount": "5000", "paid_on": "2026-12-03"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-11", "amount": 1000, "paid_on": "завтра"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["director"], "month": "2026-11", "amount": 1000, "paid_on": "2026-12-03"})
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": 99999, "month": "2026-11", "amount": 1000, "paid_on": "2026-12-03"})
	p := dir.ok("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-11", "amount": 300000, "paid_on": "2026-12-03", "note": "Kaspi"})["pay"].(map[string]any)
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["docs"], "month": "2026-11", "amount": 300000, "paid_on": "2026-12-03", "note": "Kaspi"}) // двойное нажатие
	if num(p["paid"]) != 300000 || num(p["left"]) != 50000 {
		t.Fatalf("выплатил 300 000 из 350 000: %v", p)
	}
	dec, _ := row("2026-12")
	if num(dec["carry"]) != 50000 || num(dec["due"]) != 400000 {
		t.Fatalf("долг переходит на декабрь: %v", dec)
	}
	// сотрудник видит свой расчёт и остаток, но не чужой
	my := docs.ok("GET", "/api/me/pay?month=2026-12", nil)["pay"].(map[string]any)
	if num(my["carry"]) != 50000 || num(my["user_id"]) != ids["docs"] {
		t.Fatalf("моя зарплата: %v", my)
	}
	if mp := docs.ok("GET", "/api/me/pay?month=2026-11", nil)["pay"].(map[string]any); len(mp["payments"].([]any)) != 1 || num(mp["left"]) != 50000 {
		t.Fatalf("мои выплаты: %v", mp)
	}
	emp["apply"].no("GET", "/api/payroll", nil)
	dir.no("GET", "/api/me/pay", nil) // у директора своей зарплаты нет

	// ошибочную отметку удаляют — долг возвращается
	pid := num(nov2(t, dir, ids["docs"])["id"])
	docs.no("DELETE", fmt.Sprintf("/api/payroll/pay/%d", pid), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/payroll/pay/%d", pid), nil)
	dir.no("DELETE", fmt.Sprintf("/api/payroll/pay/%d", pid), nil)
	if dec, _ := row("2026-12"); num(dec["carry"]) != 350000 {
		t.Fatalf("после удаления выплаты весь ноябрь — долг: %v", dec["carry"])
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Отметил выплату зарплаты' AND ok=1`).Scan(&n)
	eq(t, "выплата в журнале", n, 1)
}

func nov2(t *testing.T, dir *client, uid int64) map[string]any {
	t.Helper()
	for _, p := range rowsOf(dir.ok("GET", "/api/payroll?month=2026-11", nil)) {
		if num(p["user_id"]) == uid {
			l := p["payments"].([]any)
			if len(l) == 0 {
				t.Fatal("нет выплат")
			}
			return l[0].(map[string]any)
		}
	}
	t.Fatal("нет строки")
	return nil
}

func TestDirectorLoginAsEmployee(t *testing.T) {
	setClock(t, "2026-12-07 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	docs := emp["docs"]
	path := func(r string) string { return fmt.Sprintf("/api/users/%d/login-as", ids[r]) }

	docs.no("POST", path("apply"), nil) // сотрудник не может
	dir.no("POST", path("director"), nil)
	dir.no("POST", "/api/users/99999/login-as", nil)
	wdBefore := *workdayOf(t, ids["docs"], "2026-12-07")
	docs.ok("POST", "/api/me/prefs/webtabs", map[string]any{"tabs": []any{map[string]any{"url": "https://mail.example.org/"}}})

	dir.ok("POST", path("docs"), nil)
	st := dir.ok("GET", "/api/state", nil)["user"].(map[string]any)
	if num(st["id"]) != ids["docs"] || num(st["as_by"]) != ids["director"] {
		t.Fatalf("директор под учёткой сотрудника: %v", st)
	}
	b := fmt.Sprint(dir.ok("GET", "/api/meta", nil)["me"])
	if strings.Contains(b, "pass") && strings.Contains(b, "passdocs") {
		t.Fatal("пароль не показывается")
	}
	dir.no("GET", "/api/payroll", nil) // права — сотрудника
	dir.no("POST", path("apply"), nil) // из чужой учётки дальше не входит
	dir.no("POST", "/api/password", map[string]string{"old": "x", "new": "yyyyyyyy"})
	dir.ok("POST", "/api/time/ping", nil)
	dir.ok("POST", "/api/time/out", nil) // не трогает время сотрудника
	if wd := workdayOf(t, ids["docs"], "2026-12-07"); *wd != wdBefore {
		t.Fatalf("время сотрудника изменилось: %+v → %+v", wdBefore, wd)
	}
	dir.ok("POST", "/api/me/prefs/webtabs", map[string]any{"tabs": []any{}})
	if v := docs.ok("GET", "/api/me/prefs/webtabs", nil); len(v["tabs"].([]any)) != 1 {
		t.Fatal("вкладки сотрудника не должны меняться")
	}
	dir.ok("POST", "/api/feed", map[string]any{"body": "проверка"}) // действие записывается с пометкой
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM messages WHERE room='dm' AND sender_id=? AND recipient_id=? AND body LIKE 'Директор зашёл в твою учётку%'`, ids["director"], ids["docs"]).Scan(&n)
	eq(t, "сотруднику пришло сообщение", n, 1)
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE user_id=? AND action='Вошёл под учёткой сотрудника'`, ids["director"]).Scan(&n)
	eq(t, "вход в журнале", n, 1)
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Написал в ленту' AND detail LIKE '%под учёткой сотрудника%'`).Scan(&n)
	eq(t, "действие с пометкой в журнале", n, 1)

	// вернуться к себе
	if r := dir.ok("POST", "/api/login-as/back", nil); r["back"] != true {
		t.Fatalf("возврат: %v", r)
	}
	if st := dir.ok("GET", "/api/state", nil)["user"].(map[string]any); num(st["id"]) != ids["director"] || st["as_by"] != nil {
		t.Fatalf("после возврата: %v", st)
	}
	db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE as_by IS NOT NULL`).Scan(&n)
	eq(t, "сессия под сотрудником удалена", n, 0)
	// «Выйти» под учёткой сотрудника тоже возвращает к себе
	dir.ok("POST", path("visa"), nil)
	if r := dir.ok("POST", "/api/logout", nil); r["back"] != true {
		t.Fatalf("выход под сотрудником: %v", r)
	}
	if st := dir.ok("GET", "/api/state", nil)["user"].(map[string]any); num(st["id"]) != ids["director"] {
		t.Fatalf("после выхода: %v", st)
	}
	docs.ok("GET", "/api/time/me", nil) // сам сотрудник остаётся в программе
}

func TestFeedReactions(t *testing.T) {
	_, emp := setupTeam(t)
	docs, apply, visa := emp["docs"], emp["apply"], emp["visa"]
	pid := num(docs.ok("POST", "/api/feed", map[string]any{"body": "Сдали документы!"})["id"])
	like := func(c *client, e string) {
		c.ok("POST", fmt.Sprintf("/api/feed/%d/like", pid), map[string]any{"emoji": e})
	}
	post := func(c *client) map[string]any {
		for _, p := range rowsOf(c.ok("GET", "/api/feed", nil)) {
			if num(p["id"]) == pid {
				return p
			}
		}
		t.Fatal("нет записи")
		return nil
	}
	like(apply, "🔥")
	like(visa, "👍")
	like(apply, "👍") // поменял реакцию
	p := post(apply)
	r := p["reactions"].([]any)
	if len(r) != 1 || r[0].(map[string]any)["emoji"] != "👍" || num(r[0].(map[string]any)["count"]) != 2 || p["my_reaction"] != "👍" {
		t.Fatalf("реакции: %v / %v", r, p["my_reaction"])
	}
	like(apply, "👍") // то же ещё раз — убрать
	if p := post(apply); p["my_reaction"] != "" || num(p["likes"]) != 1 {
		t.Fatalf("реакция должна убраться: %v", p)
	}
	apply.no("POST", fmt.Sprintf("/api/feed/%d/like", pid), map[string]any{"emoji": "<script>"})
	apply.ok("POST", fmt.Sprintf("/api/feed/%d/like", pid), nil) // старый клиент: ❤️
	if p := post(docs); p["my_reaction"] != "" || len(p["reactions"].([]any)) != 2 {
		t.Fatalf("сердечко от старой версии: %v", p["reactions"])
	}
}

func TestWebTabsPrefs(t *testing.T) {
	_, emp := setupTeam(t)
	docs, apply := emp["docs"], emp["apply"]
	if _, m, l := docs.do("GET", "/api/me/prefs/webtabs", nil); m != nil || l != nil {
		t.Fatalf("сначала пусто: %v %v", m, l)
	}
	tabs := map[string]any{"tabs": []any{map[string]any{"url": "https://www.google.com/", "title": "Google", "pinned": true}}, "cur": 0}
	docs.ok("POST", "/api/me/prefs/webtabs", tabs)
	if v := docs.ok("GET", "/api/me/prefs/webtabs", nil); len(v["tabs"].([]any)) != 1 {
		t.Fatalf("вкладки сохранились: %v", v)
	}
	if _, m, _ := apply.do("GET", "/api/me/prefs/webtabs", nil); m != nil {
		t.Fatal("вкладки у каждого свои")
	}
	docs.no("POST", "/api/me/prefs/passwords", tabs)
	docs.no("GET", "/api/me/prefs/passwords", nil)
	docs.no("POST", "/api/me/prefs/webtabs", strings.Repeat("я", 20000))
}

func TestExpenseReceiptRequired(t *testing.T) {
	dir, emp := setupTeam(t)
	docs := emp["docs"]
	if msg := dir.no("POST", "/api/expenses", map[string]any{"date": "2026-03-05", "category": "Аренда", "amount": 1000}); !strings.Contains(msg, "чек") {
		t.Fatalf("без чека не сохраняется: %q", msg)
	}
	other := receipt(docs) // чужой файл прикрепить нельзя
	dir.no("POST", "/api/expenses", map[string]any{"date": "2026-03-05", "category": "Аренда", "amount": 1000, "files": []int64{other}})
	if code, a := dir.attach("chek.mp4", []byte("\x00\x00\x00\x18ftypmp42 видео")); code == 200 { // видео вместо чека
		if msg := dir.no("POST", "/api/expenses", map[string]any{"date": "2026-03-05", "category": "Аренда", "amount": 1000, "files": []int64{num(a["id"])}}); !strings.Contains(msg, "фото или PDF") {
			t.Errorf("видео как чек: %q", msg)
		}
	}
	rid := receipt(dir)
	id := num(dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-03-05", "category": "Аренда", "amount": 1000, "files": []int64{rid}})["id"])
	rows := rowsOf(dir.ok("GET", "/api/expenses?month=2026-03", nil))
	if len(rows) != 1 || len(rows[0]["receipts"].([]any)) != 1 {
		t.Fatalf("чек у расхода: %v", rows)
	}
	dir.no("POST", "/api/expenses", map[string]any{"date": "2026-03-05", "category": "Аренда", "amount": 1000, "files": []int64{rid}}) // один чек — к одному расходу
	if st, _, _ := docs.get(fmt.Sprintf("/api/attachments/%d", rid), nil); st == 200 {
		t.Fatal("сотрудник не видит чеки расходов")
	}
	if st, _, _ := dir.get(fmt.Sprintf("/api/attachments/%d", rid), nil); st != 200 {
		t.Fatalf("директор открывает чек: %d", st)
	}
	// старый расход (из Бугмашины) без чека можно поправить
	db.Exec(`INSERT INTO expenses(date,period,category,amount,created_at,updated_at) VALUES('2026-03-06','2026-03','Таргет',500,'2026-03-06 10:00:00','2026-03-06 10:00:00')`)
	var old int64
	db.QueryRow(`SELECT id FROM expenses WHERE category='Таргет'`).Scan(&old)
	dir.ok("PATCH", fmt.Sprintf("/api/expenses/%d", old), map[string]any{"amount": 600})
	dir.ok("DELETE", fmt.Sprintf("/api/expenses/%d", id), nil)
	if st, _, _ := dir.get(fmt.Sprintf("/api/attachments/%d", rid), nil); st == 200 {
		t.Fatal("чек удаляется вместе с расходом")
	}
}

func TestHolidays(t *testing.T) {
	clock := setClock(t, "2026-12-16 11:30:00") // День Независимости, среда
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM violations WHERE kind='late'`).Scan(&n)
	eq(t, "в праздник нет опозданий", n, 0)
	if c, _ := liveOfStatus(emp["docs"].ok("GET", "/api/time/me", nil)["status"].(map[string]any)); c != "green" {
		t.Errorf("в праздник работает — зелёная: %s", c)
	}
	for _, r := range rowsOf(dir.ok("GET", "/api/time/day?date=2026-12-16", nil)) {
		if r["live"] == nil {
			t.Fatalf("нет полоски: %v", r)
		}
	}
	clock("2026-12-16 19:05:00")
	emp["docs"].ok("GET", "/api/time/me", nil)
	endOfDayKick()
	emp["docs"].ok("GET", "/api/time/me", nil) // в праздник в 19:00 не выводит
	eq(t, "рабочих дней в декабре 2026", workdaysInMonth(parseTS("2026-12-01 00:00:00")), 22)
	// работа в праздник — переработка
	emp["docs"].ok("POST", "/api/time/out", nil)
	days := emp["docs"].ok("GET", "/api/time/me?month=2026-12", nil)["days"].([]any)
	if d := days[0].(map[string]any); num(d["overtime_min"]) == 0 || num(d["overtime_min"]) != num(d["worked_min"]) {
		t.Errorf("праздник целиком переработка: %v", d)
	}
	_ = ids

	// настройка: неверная дата не сохраняется, и вместе с ней ничего не сохраняется
	if msg := dir.no("POST", "/api/settings", map[string]string{"holidays": "2027-01-01\n1 января", "fine_late": "7777"}); !strings.Contains(msg, "«1 января»") {
		t.Errorf("в ошибке вся строка: %q", msg)
	}
	eq(t, "неверные настройки не сохранились частично", setting("fine_late"), DefaultSettings["fine_late"])
	dir.ok("POST", "/api/settings", map[string]string{"holidays": "2027-01-07, 2027-01-01\n2027-01-01"})
	eq(t, "праздники по порядку без повторов", setting("holidays"), "2027-01-01\n2027-01-07")
	dir.no("POST", "/api/settings", map[string]string{"pay_day_to": "0"})
	dir.no("POST", "/api/settings", map[string]string{"pay_day_to": "31"})
}
