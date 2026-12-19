package main

import (
	"fmt"
	"testing"
)

// «Аналитика»: числа по продажнику, отделу и всем отделам сходятся; руководитель видит только свой отдел.
func TestSaleStats(t *testing.T) {
	set := setClock(t, "2026-12-10 10:00:00")
	dir, emp := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	give := func(who string, lead, from int64, seller string) {
		t.Helper()
		c[who].ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": lead, "from": from}}, "seller": ids[seller]})
	}
	open := func(who string, lead int64) {
		t.Helper()
		c[who].ok("POST", fmt.Sprintf("/api/my/leads/%d/open", lead), nil)
	}
	a := slAdd(t, c["ropa"], "Первый", "+77000000001", 0)
	b := slAdd(t, c["ropa"], "Второй", "+77000000002", 0)
	slAdd(t, c["ropa"], "Ждёт", "+77000000003", 0)
	x := slAdd(t, c["ropb"], "Чужой", "+77000000004", 0)
	set("2026-12-10 10:06:00")
	give("ropa", a, 0, "sela1")
	give("ropa", b, 0, "sela1")
	give("ropb", x, 0, "selb1")
	set("2026-12-10 10:10:00")
	open("sela1", a)
	open("sela1", b)
	c["sela1"].ok("POST", fmt.Sprintf("/api/my/leads/%d/status", b), map[string]any{"status": "won"})
	// звонок первому клиенту 12-го: 14-го он не «завис», а чужой клиент, которого так и не открыли, — завис
	call := func(user string, dept int64, phone, at string, sec int) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO sale_calls(uid,user_id,dept_id,phone,started_at,sec,file,size,mime,created_at) VALUES(?,?,?,?,?,?,'x',1,'audio/mpeg',?)`,
			user+at, ids[user], dept, phone, at, sec, at); err != nil {
			t.Fatal(err)
		}
	}
	var phone string
	db.QueryRow(`SELECT phone FROM sale_leads WHERE id=?`, a).Scan(&phone)
	call("sela1", depts["А"], phone, "2026-12-12 11:00:00", 300)
	call("sela2", depts["А"], "", "2026-12-13 23:59:59", 60)
	call("sela2", depts["А"], "", "2026-11-30 12:00:00", 999) // прошлый месяц
	deal := func(user, date string, amount, paid, back int64) {
		t.Helper()
		id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент " + date, "amount": amount, "date": date})["id"])
		db.Exec(`UPDATE deals SET staff_id=(SELECT id FROM sp_staff WHERE user_id=?),dept_id=(SELECT dept_id FROM sp_staff WHERE user_id=?) WHERE id=?`, ids[user], ids[user], id)
		if _, err := db.Exec(`INSERT INTO deal_payments(deal_id,date,amount) VALUES(?,?,?)`, id, date, paid); err != nil {
			t.Fatal(err)
		}
		if back > 0 {
			if _, err := db.Exec(`INSERT INTO deal_refunds(deal_id,date,amount) VALUES(?,?,?)`, id, date, back); err != nil {
				t.Fatal(err)
			}
			db.Exec(`UPDATE deals SET resolution='partial_active' WHERE id=?`, id)
		}
	}
	deal("sela1", "2026-12-11", 1_000_000, 400_000, 100_000)
	deal("sela1", "2026-11-11", 900_000, 900_000, 0) // прошлый месяц
	deal("selb1", "2026-12-11", 500_000, 500_000, 0)
	db.Exec(`DELETE FROM workdays`)
	for _, d := range [][2]string{{"2026-12-10", "09:55"}, {"2026-12-11", "10:05"}, {"2026-12-14", "10:06"}, {"2026-12-12", "12:00"}} { // 12-е — суббота
		db.Exec(`INSERT INTO workdays(user_id,day,came) VALUES(?,?,?)`, ids["sela1"], d[0], d[0]+" "+d[1]+":00")
	}
	set("2026-12-14 10:30:00")
	db.Exec(`UPDATE sessions SET created_at=?,last_seen=?`, nowS(), nowS()) // за четыре дня вход устарел

	const month = "from=2026-12-01&to=2026-12-31"
	get := func(who *client, q string) map[string]any {
		t.Helper()
		return who.ok("GET", "/api/leads/stats?"+q, nil)
	}
	row := func(m map[string]any, list, name string) map[string]any {
		t.Helper()
		for _, v := range m[list].([]any) {
			if r := v.(map[string]any); r["name"] == name {
				return r
			}
		}
		t.Fatalf("нет строки %s: %v", name, m[list])
		return nil
	}
	want := func(what string, r map[string]any, kv map[string]int64) {
		t.Helper()
		for k, v := range kv {
			eq(t, what+" "+k, num(r[k]), v)
		}
	}
	m := get(dir, month)
	eq(t, "будущих дней нет", m["to"], "2026-12-14")
	eq(t, "дней на графике", len(m["days"].([]any)), 14)
	alina := map[string]int64{"leads": 2, "open_min": 4, "active": 1, "stuck": 0, "won": 1, "lost": 0, "calls": 1, "talk": 300, "deals": 1, "amount": 1_000_000, "paid": 300_000, "days": 4, "late": 1}
	want("Алина", row(m, "sellers", "Алина Первая"), alina)
	want("Болат", row(m, "sellers", "Болат Второй"), map[string]int64{"leads": 0, "open_min": -1, "calls": 1, "talk": 60, "paid": 0})
	want("Диана", row(m, "sellers", "Диана Чужая"), map[string]int64{"leads": 1, "active": 1, "stuck": 1, "open_min": -1, "paid": 500_000})
	want("отдел А", row(m, "depts", "Отдел А"), map[string]int64{"new": 3, "wait": 1, "give_min": 6, "leads": 2, "calls": 2, "paid": 300_000})
	want("всего", m["total"].(map[string]any), map[string]int64{"new": 4, "wait": 1, "leads": 3, "active": 2, "stuck": 1, "calls": 2, "deals": 2, "paid": 800_000, "late": 1})
	var leads, paid, calls int64
	for _, v := range m["days"].([]any) {
		d := v.(map[string]any)
		leads, paid, calls = leads+num(d["leads"]), paid+num(d["paid"]), calls+num(d["calls"])
	}
	eq(t, "по дням столько же", fmt.Sprint(leads, paid, calls), "4 800000 2")
	st := m["status"].(map[string]any)
	eq(t, "статусы сейчас", fmt.Sprint(st["new"], st["work"], st["won"]), "1 1 1")

	// один продажник и один отдел — те же числа
	m = get(dir, fmt.Sprintf("%s&dept=%d", month, depts["А"]))
	eq(t, "только свой отдел", len(m["depts"].([]any)), 1)
	want("отдел А отдельно", m["total"].(map[string]any), map[string]int64{"new": 3, "leads": 2, "calls": 2, "paid": 300_000})
	m = get(dir, fmt.Sprintf("%s&dept=%d&seller=%d", month, depts["А"], ids["sela1"]))
	eq(t, "один человек", len(m["sellers"].([]any)), 1)
	want("Алина отдельно", m["total"].(map[string]any), alina)

	// руководитель: свой отдел; чужой по номеру не открывается; продажнику и остальным закрыто
	m = get(c["ropa"], month)
	eq(t, "у руководителя один отдел", len(m["names"].([]any)), 1)
	want("у руководителя", m["total"].(map[string]any), map[string]int64{"new": 3, "paid": 300_000})
	m = get(c["ropa"], fmt.Sprintf("%s&dept=%d", month, depts["Б"]))
	eq(t, "чужой отдел пуст", len(m["sellers"].([]any)), 0)
	want("чужой отдел", m["total"].(map[string]any), map[string]int64{"new": 0, "paid": 0})
	c["sela1"].no("GET", "/api/leads/stats", nil)
	emp["docs"].no("GET", "/api/leads/stats", nil)

	// перешёл в другой отдел: звонки остались в прежнем, клиенты и деньги — в новом, всего столько же
	db.Exec(`UPDATE sp_staff SET dept_id=? WHERE user_id=?`, depts["Б"], ids["sela1"])
	db.Exec(`UPDATE sale_leads SET dept_id=? WHERE seller_id=?`, depts["Б"], ids["sela1"])
	m = get(dir, month)
	want("отдел А после перехода", row(m, "depts", "Отдел А"), map[string]int64{"leads": 0, "calls": 2, "paid": 0, "days": 0})
	want("отдел Б после перехода", row(m, "depts", "Отдел Б"), map[string]int64{"leads": 3, "calls": 0, "paid": 800_000, "days": 4})
	want("всего после перехода", m["total"].(map[string]any), map[string]int64{"leads": 3, "calls": 2, "paid": 800_000})
	// неверные даты — с начала месяца по сегодня
	m = get(dir, "from=2026-99-99&to=завтра")
	eq(t, "даты по умолчанию", fmt.Sprint(m["from"], " ", m["to"]), "2026-12-01 2026-12-14")
}

// Удаление отдела: клиенты и люди не теряются, отдел со сделками уходит в архив, зарплата других сотрудников не задета.
func TestSaleDeptDelete(t *testing.T) {
	setClock(t, "2026-12-14 10:00:00")
	dir, _ := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	a := slAdd(t, c["ropa"], "Клиент", "+77000000001", 0)
	c["ropa"].ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": a, "from": 0}}, "seller": ids["sela1"]})
	w := slAdd(t, c["ropa"], "Ждёт", "+77000000002", 0)
	path := func(id int64) string { return fmt.Sprintf("/api/leads/dept/%d", id) }
	del := func(id, to int64) string {
		t.Helper()
		return dir.ok("POST", path(id)+"/delete", map[string]any{"to": to})["state"].(string)
	}
	dept := func(user string) (n int64) {
		db.QueryRow(`SELECT IFNULL(dept_id,0) FROM sp_staff WHERE user_id=?`, ids[user]).Scan(&n)
		return
	}
	left := func(id int64) (n, arch int) {
		db.QueryRow(`SELECT COUNT(*),IFNULL(MAX(archived),0) FROM sp_depts WHERE id=?`, id).Scan(&n, &arch)
		return
	}
	c["ropa"].no("POST", path(depts["Б"])+"/delete", map[string]any{"to": 0})
	c["ropa"].no("GET", path(depts["А"]), nil)
	use := dir.ok("GET", path(depts["А"]), nil)
	eq(t, "что в отделе", fmt.Sprint(use["people"], use["leads"], use["deals"], use["others"]), "3 2 0 0")
	dir.no("POST", path(depts["А"])+"/delete", map[string]any{"to": 0})          // клиентов бросать нельзя
	dir.no("POST", path(depts["А"])+"/delete", map[string]any{"to": depts["А"]}) // сам в себя
	dir.no("POST", path(depts["А"])+"/delete", map[string]any{"to": 99999})
	dir.no("POST", path(99999)+"/delete", map[string]any{"to": 0})
	eq(t, "после отказов всё на месте", dept("sela1"), depts["А"])

	eq(t, "пустой след — стирается", del(depts["А"], depts["Б"]), "deleted")
	n, _ := left(depts["А"])
	eq(t, "отдела нет", n, 0)
	eq(t, "продажник перешёл", dept("sela1"), depts["Б"])
	for _, id := range []int64{a, w} {
		var d int64
		db.QueryRow(`SELECT dept_id FROM sale_leads WHERE id=?`, id).Scan(&d)
		eq(t, "клиент перешёл", d, depts["Б"])
	}
	eq(t, "клиент у своего продажника", slSellerOf(a), ids["sela1"])

	// отдел со сделкой — в архив, люди без отдела; второй раз не удаляется
	v := num(dir.ok("POST", "/api/leads/dept", map[string]any{"name": "Отдел В", "people": []int64{ids["sela2"]}})["id"])
	deal := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент", "amount": 1000, "date": "2026-12-01"})["id"])
	db.Exec(`UPDATE deals SET dept_id=? WHERE id=?`, v, deal)
	eq(t, "со сделкой — архив", del(v, 0), "archived")
	n, arch := left(v)
	eq(t, "в архиве", fmt.Sprint(n, arch), "1 1")
	eq(t, "без отдела", dept("sela2"), int64(0))
	dir.no("POST", path(v)+"/delete", map[string]any{"to": 0})

	// в отделе есть не продажник: отдел и его зарплата остаются, из «Лидов» отдел пропадает
	g := num(dir.ok("POST", "/api/leads/dept", map[string]any{"name": "Маркетинг", "people": []int64{ids["sela2"]}})["id"])
	res, err := db.Exec(`INSERT INTO sp_staff(name,kind,dept_id,created_at,updated_at) VALUES('Маркетолог','manager',?,?,?)`, g, nowS(), nowS())
	if err != nil {
		t.Fatal(err)
	}
	staff, _ := res.LastInsertId()
	eq(t, "есть другие", num(dir.ok("GET", path(g), nil)["others"]), int64(1))
	eq(t, "остаётся в «Зарплате»", del(g, 0), "kept")
	n, arch = left(g)
	eq(t, "отдел цел", fmt.Sprint(n, arch), "1 0")
	var d int64
	db.QueryRow(`SELECT IFNULL(dept_id,0) FROM sp_staff WHERE id=?`, staff).Scan(&d)
	eq(t, "маркетолог в своём отделе", d, g)
	for _, x := range dir.ok("GET", "/api/leads", nil)["depts"].([]any) {
		if num(x.(map[string]any)["id"]) == g {
			t.Fatal("удалённый отдел остался в «Лидах»")
		}
	}
}

// Таймер «Без звонка»: рабочее время без звонков, 15 минут — красный; обед, «Отойти» и время после работы не считаются.
func TestSaleIdle(t *testing.T) {
	set := setClock(t, "2026-12-14 09:50:00") // понедельник; день с 10:00, обед с 13:00 до 14:00, конец в 19:00
	dir, _ := setupTeam(t)
	for k, v := range map[string]string{"work_start": "10:00", "work_end": "19:00", "lunch_start": "13:00", "lunch_end": "14:00", "calls_on": "1"} {
		db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
	}
	c, ids, _ := slTeam(t, dir)
	me := c["sela1"]
	at := func(hm string) { t.Helper(); set("2026-12-14 " + hm + ":00"); slPing(t, c, "sela1", "ropa") }
	idle := func() string { // минуты, красный, звонит
		t.Helper()
		m, _ := me.ok("POST", "/api/time/ping", nil)["idle"].(map[string]any)
		if m == nil {
			return "нет"
		}
		return fmt.Sprint(m["min"], m["red"], m["call"])
	}
	live := func(on bool) { t.Helper(); me.ok("POST", "/api/my/calls/live", map[string]any{"on": on}) }
	saved := func(hm string, sec int) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO sale_calls(uid,user_id,dept_id,started_at,sec,file,size,mime,created_at) SELECT ?,user_id,dept_id,?,?,'x',1,'audio/mpeg',? FROM sp_staff WHERE user_id=?`,
			"i"+hm, "2026-12-14 "+hm+":00", sec, nowS(), ids["sela1"]); err != nil {
			t.Fatal(err)
		}
	}
	slPing(t, c, "sela1", "ropa")
	eq(t, "до начала дня таймера нет", idle(), "нет")
	at("10:14")
	eq(t, "14 минут", idle(), "14 false false")
	at("10:15")
	eq(t, "15 минут — красный", idle(), "15 true false")
	live(true)
	eq(t, "звонит", idle(), "0 false true")
	at("10:16")
	live(true)
	at("10:17")
	live(false)
	saved("10:15", 120)
	at("10:27")
	eq(t, "после звонка заново", idle(), "10 false false")
	// программа закрылась посреди звонка: через полторы минуты звонок кончился сам
	live(true)
	at("10:40")
	eq(t, "без напоминаний звонок кончился", idle(), "13 false false")
	saved("12:50", 60)
	at("13:30")
	eq(t, "обед", idle(), "нет")
	at("14:05")
	eq(t, "обед не считается", idle(), "14 false false")
	me.ok("POST", "/api/time/away", map[string]any{"kind": "brk"})
	at("14:35")
	eq(t, "отошёл", idle(), "нет")
	me.ok("POST", "/api/time/back", nil)
	at("14:36")
	eq(t, "вернулся", idle(), "15 true false")
	rows := c["ropa"].ok("GET", "/api/leads", nil)["sellers"].([]any)
	for _, v := range rows {
		s := v.(map[string]any)
		m, _ := s["idle"].(map[string]any)
		switch num(s["id"]) {
		case ids["sela1"]:
			eq(t, "видит руководитель", fmt.Sprint(m["min"], m["red"]), "15 true")
		default:
			eq(t, "у тех, кто не на работе, и у руководителя таймера нет", m == nil, true)
		}
	}
	saved("14:40", 600)
	at("18:59")
	stat := func() (map[string]any, map[string]any) {
		t.Helper()
		m := c["ropa"].ok("GET", "/api/leads/stats?from=2026-12-01&to=2026-12-14", nil)
		for _, v := range m["sellers"].([]any) {
			if s := v.(map[string]any); num(s["id"]) == ids["sela1"] {
				return m, s
			}
		}
		t.Fatal("нет строки")
		return nil, nil
	}
	// известно о звонках с 10:15. 10:17–10:27 мало; 10:27–12:50 — 143 мин; 12:51–14:40 без обеда и отлучки — 19; 14:50–18:59 — 249
	m, s := stat()
	eq(t, "без звонков", fmt.Sprint(s["idle"], s["idle_n"], s["today"]), "411 3 3")
	eq(t, "с какого дня считаем", m["idle_from"], "2026-12-14")
	total := m["total"].(map[string]any)
	eq(t, "в отделе столько же", fmt.Sprint(total["idle"], total["idle_n"]), "411 3")
	eq(t, "по дням", num(m["days"].([]any)[13].(map[string]any)["idle"]), int64(411))
	at("19:30")
	eq(t, "после работы таймера нет", idle(), "нет")
	_, s = stat()
	eq(t, "вечер не добавился", num(s["idle"]), int64(412))
	// другое время ставит только администратор: ни директор, ни руководитель, ни продажник
	set("2026-12-14 18:59:00")
	db.Exec(`UPDATE sessions SET created_at=?,last_seen=?`, nowS(), nowS())
	adm := num(dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Главный Админ", "role": "admin", "password": "Adm-test-2026x"})["id"])
	if adm == 0 {
		t.Fatal("нет администратора")
	}
	root := newClient(t, dir.srv)
	root.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	for _, who := range []*client{dir, c["ropa"], me} {
		who.no("POST", "/api/leads/idle", map[string]any{"min": 20})
	}
	for _, bad := range []any{0, -5, 241, "двадцать"} {
		root.no("POST", "/api/leads/idle", map[string]any{"min": bad})
	}
	m, _ = stat()
	eq(t, "пока 15, руководитель менять не может", fmt.Sprint(m["idle_min"], m["idle_edit"]), "15 false")
	eq(t, "директор тоже", dir.ok("GET", "/api/leads/stats", nil)["idle_edit"], any(false))
	eq(t, "администратор может", root.ok("GET", "/api/leads/stats", nil)["idle_edit"], any(true))
	root.ok("POST", "/api/leads/idle", map[string]any{"min": 20})
	m, s = stat() // отрезок в 19 минут больше не считается: 143 + 249
	eq(t, "аналитика по новому времени", fmt.Sprint(m["idle_min"], s["idle"], s["idle_n"]), "20 392 2")
	saved("18:40", 60)
	eq(t, "18 минут — ещё не красный", idle(), "18 false false")
	root.ok("POST", "/api/leads/idle", map[string]any{"min": 18})
	eq(t, "18 минут — красный", idle(), "18 true false")
	root.ok("POST", "/api/leads/idle", map[string]any{"min": 15})

	// запись звонков выключена: о звонках программа не знает, таймера нет
	set("2026-12-15 11:00:00")
	db.Exec(`UPDATE sessions SET created_at=?,last_seen=?`, nowS(), nowS())
	slPing(t, c, "sela1")
	db.Exec(`UPDATE workdays SET came='2026-12-15 10:00:00' WHERE day='2026-12-15'`)
	eq(t, "новый день с начала", idle(), "60 true false")
	db.Exec(`UPDATE settings SET value='0' WHERE key='calls_on'`)
	eq(t, "запись выключена", idle(), "нет")
	c["ropa"].no("POST", "/api/leads/dept/1/delete", nil)
	dir.no("POST", "/api/my/calls/live", map[string]any{"on": true})
}
