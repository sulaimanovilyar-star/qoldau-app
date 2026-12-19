package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// slTeam: два отдела, у каждого руководитель и продажники. Все вошли в 10:00 — на работе.
func slTeam(t *testing.T, dir *client) (map[string]*client, map[string]int64, map[string]int64) {
	t.Helper()
	c, ids, depts := map[string]*client{}, map[string]int64{}, map[string]int64{}
	for _, d := range []string{"А", "Б"} {
		res, _ := db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES(?,'sales',?)`, "Отдел "+d, nowS())
		depts[d], _ = res.LastInsertId()
	}
	for _, x := range [][4]string{{"ropa", "Руслан Первый", "rop", "А"}, {"sela1", "Алина Первая", "sales", "А"}, {"sela2", "Болат Второй", "sales", "А"},
		{"ropb", "Гульнара Вторая", "rop", "Б"}, {"selb1", "Диана Чужая", "sales", "Б"}} {
		ids[x[0]] = num(dir.ok("POST", "/api/users", map[string]any{"login": x[0], "name": x[1], "role": x[2], "password": "pass" + x[0], "salary": 100000})["id"])
		ensureSalesStaff()
		if _, err := db.Exec(`UPDATE sp_staff SET dept_id=? WHERE user_id=?`, depts[x[3]], ids[x[0]]); err != nil {
			t.Fatal(err)
		}
		c[x[0]] = newClient(t, dir.srv)
		c[x[0]].ok("POST", "/api/login", map[string]string{"login": x[0], "password": "pass" + x[0]})
	}
	return c, ids, depts
}

func slPing(t *testing.T, c map[string]*client, who ...string) {
	t.Helper()
	for _, w := range who {
		c[w].ok("POST", "/api/time/ping", nil)
	}
}

func slAdd(t *testing.T, c *client, name, phone string, dept int64) int64 {
	t.Helper()
	return num(c.ok("POST", "/api/leads", map[string]any{"name": name, "phone": phone, "text": "Хочу в Китай", "dept_id": dept})["id"])
}

func slSellerOf(id int64) (n int64) {
	db.QueryRow(`SELECT IFNULL(seller_id,0) FROM sale_leads WHERE id=?`, id).Scan(&n)
	return
}

// Руководитель видит и раздаёт только свой отдел, директор — все, остальным закрыто.
func TestSaleLeadsRights(t *testing.T) {
	setClock(t, "2026-12-14 10:00:00")
	dir, emp := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	a := slAdd(t, c["ropa"], "Дамир Клиент", "8 700 000 12 41", 0) // отдел один — ставится сам
	b := slAdd(t, c["ropb"], "Секретный Чужой", "+7 700 000 99 99", 0)

	m := c["ropa"].ok("GET", "/api/leads", nil)
	raw, _ := json.Marshal(m)
	for _, bad := range []string{"Секретный Чужой", "Отдел Б", "Диана Чужая", "99 99"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("руководитель видит чужой отдел (%s): %s", bad, raw)
		}
	}
	w := m["wait"].([]any)
	if len(w) != 1 || w[0].(map[string]any)["phone"] != "+7 700 000 12 41" {
		t.Fatalf("лиды отдела А: %v", w)
	}
	eq(t, "руководитель подписан", m["depts"].([]any)[0].(map[string]any)["head"], any("Руслан Первый"))
	eq(t, "директор видит оба отдела", len(dir.ok("GET", "/api/leads", nil)["wait"].([]any)), 2)

	// чужой лид: не открыть, не отдать, не изменить, не удалить
	for _, x := range [][3]any{{"GET", fmt.Sprintf("/api/leads/%d", b), nil},
		{"POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": b, "from": 0}}, "seller": ids["sela1"]}},
		{"PATCH", fmt.Sprintf("/api/leads/%d", b), map[string]any{"name": "x", "phone": "+77000000001"}},
		{"DELETE", fmt.Sprintf("/api/leads/%d", b), nil},
		{"POST", "/api/leads/mode", map[string]any{"dept_id": depts["Б"], "mode": "auto"}},
		{"POST", "/api/leads", map[string]any{"name": "x", "phone": "+77000000002", "dept_id": depts["Б"]}},
		{"POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": a, "from": 0}}, "seller": ids["selb1"]}}, // свой лид чужому продажнику
	} {
		c["ropa"].no(x[0].(string), x[1].(string), x[2])
	}
	eq(t, "чужой лид остался ждать", slSellerOf(b), 0)
	if msg := c["ropa"].no("POST", "/api/leads", map[string]any{"name": "Он же", "phone": "87000009999"}); strings.Contains(msg, "Диана") || !strings.Contains(msg, "другого отдела") {
		t.Fatalf("повтор номера из чужого отдела: %q", msg)
	}
	// продажнику, сборщику документов и остальным раздел закрыт
	for _, x := range []*client{c["sela1"], emp["docs"], emp["visa"]} {
		for _, p := range []string{"/api/leads", "/api/leads/list", fmt.Sprintf("/api/leads/%d", a)} {
			x.no("GET", p, nil)
		}
		x.no("POST", "/api/leads", map[string]any{"name": "x", "phone": "+77000000003"})
		x.no("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": a, "from": 0}}, "seller": ids["sela1"]})
	}
	if !netOfficeOnly("/api/leads") || !netOfficeOnly("/api/leads/list") {
		t.Fatal("лиды из дома закрыты, как CRM")
	}
}

func TestSaleLeadsGive(t *testing.T) {
	setClock(t, "2026-12-14 10:00:00")
	dir, _ := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	rop := c["ropa"]
	a, b := slAdd(t, rop, "Дамир", "+77000001241", 0), slAdd(t, rop, "", "+77000001242", 0)
	give := func(id, from int64, to string) map[string]any {
		return rop.ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": id, "from": from}}, "seller": ids[to]})
	}
	if msg := rop.no("POST", "/api/leads", map[string]any{"phone": "8 (700) 000-12-41"}); !strings.Contains(msg, "ждёт раздачи") {
		t.Fatalf("повтор номера: %q", msg)
	}
	rop.no("POST", "/api/leads", map[string]any{"phone": "12345"})
	eq(t, "число у пункта меню", num(rop.ok("GET", "/api/inbox", nil)["leads"]), 2)
	// два сразу
	m := rop.ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": a, "from": 0}, map[string]any{"id": b, "from": 0}}, "seller": ids["sela1"]})
	eq(t, "отдано", num(m["done"]), 2)
	// у второго окна лид ещё «ждёт»: он уже ушёл, второй раз не отдаётся
	if m := give(a, 0, "sela2"); num(m["late"]) != 1 || slSellerOf(a) != ids["sela1"] {
		t.Fatalf("лид отдан дважды: %v", m)
	}
	// статус и передача: статус остаётся, у нового продажника лид снова «новый»
	rop.ok("POST", fmt.Sprintf("/api/leads/%d/status", a), map[string]any{"status": "push"})
	rop.no("POST", fmt.Sprintf("/api/leads/%d/status", a), map[string]any{"status": "office"})
	list := func(q string) []any { return rop.ok("GET", "/api/leads/list?"+q, nil)["rows"].([]any) }
	eq(t, "в «Дожим»", len(list("status=push")), 1)
	eq(t, "передан", num(give(a, ids["sela1"], "sela2")["done"]), 1)
	eq(t, "у нового — в «Новых»", len(list("status=new&seller="+fmt.Sprint(ids["sela2"]))), 1)
	eq(t, "поиск по имени без больших букв", len(list("q=дамир")), 1)
	eq(t, "поиск по телефону с 8", len(list("q=87000001242")), 1)
	eq(t, "поиск знаков SQL", len(list("q=%25")), 0)
	h := rop.ok("GET", fmt.Sprintf("/api/leads/%d", a), nil)["log"].([]any)
	if len(h) != 4 || h[0].(map[string]any)["what"] != "Передан продажнику: Болат Второй" || h[0].(map[string]any)["by"] != "Руслан Первый" {
		t.Fatalf("история: %v", h)
	}
	// розданный лид руководитель не удаляет, директор — может; в другой отдел передаёт директор
	rop.no("DELETE", fmt.Sprintf("/api/leads/%d", b), nil)
	rop.no("PATCH", fmt.Sprintf("/api/leads/%d", b), map[string]any{"phone": "+77000001242", "dept_id": depts["Б"]})
	dir.ok("PATCH", fmt.Sprintf("/api/leads/%d", b), map[string]any{"name": "Айару", "phone": "+77000001242", "dept_id": depts["Б"]})
	eq(t, "в другом отделе ждёт раздачи", num(c["ropb"].ok("GET", "/api/inbox", nil)["leads"]), 1)
	rop.no("GET", fmt.Sprintf("/api/leads/%d", b), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/leads/%d", b), nil)
	// продажник ушёл: его лиды видны, чтобы передать
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", ids["sela2"]), nil)
	gone := false
	for _, x := range rop.ok("GET", "/api/leads", nil)["sellers"].([]any) {
		s := x.(map[string]any)
		gone = gone || num(s["id"]) == ids["sela2"] && s["gone"] == true
	}
	if !gone {
		t.Fatal("лиды ушедшего продажника пропали с экрана")
	}
	rop.no("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": a, "from": ids["sela1"]}}, "seller": ids["sela2"]})
	eq(t, "забрали у ушедшего", num(give(a, ids["sela2"], "sela1")["done"]), 1)
}

// Программа отдаёт сама: через 10 минут рабочего времени, по очереди, только тем, кто на работе.
func TestSaleLeadsAuto(t *testing.T) {
	clock := setClock(t, "2026-12-14 10:00:00") // понедельник
	dir, _ := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	rop := c["ropa"]
	tick := func(at string) {
		t.Helper()
		clock(at)
		slPing(t, c, "ropa", "sela1", "sela2")
		if err := slAutoTick(); err != nil {
			t.Fatal(err)
		}
	}
	a := slAdd(t, rop, "Первый", "+77000000001", 0)
	b := slAdd(t, rop, "Второй", "+77000000002", 0)
	tick("2026-12-14 10:09:00")
	eq(t, "10 минут не прошло", slSellerOf(a), 0)
	tick("2026-12-14 10:10:30")
	if x, y := slSellerOf(a), slSellerOf(b); x == y || x == 0 || y == 0 || x == ids["ropa"] || y == ids["ropa"] {
		t.Fatalf("по очереди двум продажникам, не руководителю: %d %d", x, y)
	}
	// вручную — сама не отдаёт
	rop.ok("POST", "/api/leads/mode", map[string]any{"dept_id": depts["А"], "mode": "hand"})
	d := slAdd(t, rop, "Третий", "+77000000003", 0)
	tick("2026-12-14 10:40:00")
	eq(t, "вручную", slSellerOf(d), 0)
	// автоматически — сразу, но только тем, кто на работе: Болат отошёл
	rop.ok("POST", "/api/leads/mode", map[string]any{"dept_id": depts["А"], "mode": "auto"})
	rop.no("POST", "/api/leads/mode", map[string]any{"dept_id": depts["А"], "mode": "x"})
	c["sela2"].ok("POST", "/api/time/away", map[string]any{"kind": "wc"})
	e := slAdd(t, rop, "Четвёртый", "+77000000004", 0)
	clock("2026-12-14 10:41:00")
	if err := slAutoTick(); err != nil {
		t.Fatal(err)
	}
	if slSellerOf(d) != ids["sela1"] || slSellerOf(e) != ids["sela1"] {
		t.Fatalf("отошедшему не отдаём: %d %d", slSellerOf(d), slSellerOf(e))
	}
	// ночной лид: ночью ждёт, утром у руководителя снова 10 минут
	rop.ok("POST", "/api/leads/mode", map[string]any{"dept_id": depts["А"], "mode": "mix"})
	n := slAdd(t, rop, "Ночной", "+77000000005", 0)
	db.Exec(`UPDATE sale_leads SET created_at='2026-12-14 23:30:00' WHERE id=?`, n)
	if _, ok := slAutoAt("mix", "2026-12-14 10:00:00"); !ok {
		t.Fatal("днём время раздачи известно")
	}
	clock("2026-12-14 23:50:00")
	if err := slAutoTick(); err != nil {
		t.Fatal(err)
	}
	eq(t, "ночью не отдаём", slSellerOf(n), 0)
	clock("2026-12-15 10:05:00")
	if at, ok := slAutoAt("mix", "2026-12-14 23:30:00"); !ok || at.Format("15:04") != "10:10" {
		t.Fatalf("утром 10 минут с начала дня: %v %v", at, ok)
	}
}

// Директор добавляет отдел и меняет состав; клиенты переходят в новый отдел вместе с продажником.
func TestSaleLeadsDept(t *testing.T) {
	setClock(t, "2026-12-14 10:00:00")
	dir, emp := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	a := slAdd(t, c["ropa"], "Дамир", "+77000001241", 0)
	w := slAdd(t, c["ropa"], "Ждёт", "+77000001242", 0)
	c["ropa"].ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": a, "from": 0}}, "seller": ids["sela1"]})
	free := num(dir.ok("POST", "/api/users", map[string]any{"login": "ropc", "name": "Новый Руководитель", "role": "rop", "password": "passropc"})["id"])
	c["ropc"] = newClient(t, dir.srv)
	c["ropc"].ok("POST", "/api/login", map[string]string{"login": "ropc", "password": "passropc"})
	if m := c["ropc"].ok("GET", "/api/leads", nil); len(m["depts"].([]any)) != 0 || len(m["wait"].([]any)) != 0 || m["people"] != nil {
		t.Fatalf("руководитель без отдела видит чужие лиды: %v", m)
	}
	seen := false // новый сотрудник сразу виден директору как «без отдела», «Зарплату» открывать не нужно
	for _, x := range dir.ok("GET", "/api/leads", nil)["people"].([]any) {
		p := x.(map[string]any)
		seen = seen || num(p["id"]) == free && num(p["dept_id"]) == 0 && p["head"] == true
	}
	if !seen {
		t.Fatal("нового руководителя нет в списке без отдела")
	}
	// отделы из «Зарплаты», где нет продажников, в лидах не показываются; новый пустой отдел — показывается
	for _, n := range []string{"Отдел исполнители", "Отдел маркетинга"} {
		db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES(?,'sales',?)`, n, nowS())
	}
	names := func() (l []string) {
		for _, x := range dir.ok("GET", "/api/leads", nil)["depts"].([]any) {
			l = append(l, x.(map[string]any)["name"].(string))
		}
		return
	}
	eq(t, "только отделы продаж", strings.Join(names(), ", "), "Отдел А, Отдел Б")
	dir.ok("POST", "/api/leads/dept", map[string]any{"name": "Пустой пока", "people": []int64{}})
	dir.ok("POST", "/api/leads/dept", map[string]any{"name": "отдел маркетинга", "people": []int64{}}) // решили, что маркетинг тоже продаёт
	eq(t, "новый пустой и взятый из «Зарплаты»", strings.Join(names(), ", "), "Отдел А, Отдел Б, Пустой пока, отдел маркетинга")
	var same int
	db.QueryRow(`SELECT COUNT(*) FROM sp_depts WHERE name LIKE '%маркетинга'`).Scan(&same)
	eq(t, "второго отдела с тем же именем нет", same, 1)
	body := map[string]any{"name": "Отдел продаж 3", "people": []int64{free, ids["sela1"]}}
	c["ropa"].no("POST", "/api/leads/dept", body)
	dir.no("POST", "/api/leads/dept", map[string]any{"name": "  ", "people": []int64{}})
	dir.no("POST", "/api/leads/dept", map[string]any{"name": "отдел а", "people": []int64{}})
	dir.no("POST", "/api/leads/dept", map[string]any{"name": "С чужим", "people": []int64{teamIDs(t, dir)["docs"]}})
	_ = emp
	id := num(dir.ok("POST", "/api/leads/dept", body)["id"])
	of := func(lead int64) (d int64) {
		db.QueryRow(`SELECT dept_id FROM sale_leads WHERE id=?`, lead).Scan(&d)
		return
	}
	eq(t, "клиент ушёл с продажником", of(a), id)
	eq(t, "нераспределённый остался в своём отделе", of(w), depts["А"])
	m := c["ropc"].ok("GET", "/api/leads", nil)
	eq(t, "новый руководитель видит свой отдел", len(m["depts"].([]any)), 1)
	eq(t, "и клиента продажника", len(c["ropc"].ok("GET", "/api/leads/list", nil)["rows"].([]any)), 1)
	eq(t, "прежний — уже нет", len(c["ropa"].ok("GET", "/api/leads/list", nil)["rows"].([]any)), 0)
	eq(t, "у продажника клиент на месте", len(c["sela1"].ok("GET", "/api/my/leads?status=new", nil)["rows"].([]any)), 1)
	// переименовать и убрать человека из отдела: он остаётся без отдела, его клиенты — в отделе
	dir.ok("POST", "/api/leads/dept", map[string]any{"id": id, "name": "Магистратура", "people": []int64{free}})
	people := dir.ok("GET", "/api/leads", nil)["people"].([]any)
	for _, x := range people {
		if p := x.(map[string]any); num(p["id"]) == ids["sela1"] && num(p["dept_id"]) != 0 {
			t.Fatalf("не убран из отдела: %v", p)
		}
	}
	eq(t, "клиент остался в отделе", of(a), id)
	db.Exec(`UPDATE users SET rop_sells=1 WHERE id=?`, free)
	eq(t, "передать другому можно", num(dir.ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": a, "from": ids["sela1"]}}, "seller": free})["done"]), 1)
}

// РОП, который тоже продаёт: галочка у должности в «Сотрудниках». Без неё лиды ему не отдать, с ней он как продажник.
func TestRopSells(t *testing.T) {
	setClock(t, "2026-12-14 10:30:00")
	dir, _ := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	rop := c["ropa"]
	slPing(t, c, "ropa")
	db.Exec(`DELETE FROM workdays WHERE user_id<>?`, ids["ropa"]) // на работе только он
	db.Exec(`UPDATE workdays SET came='2026-12-14 10:00:00'`)
	a := slAdd(t, rop, "Дамир", "+77000001241", 0)
	give := func(lead int64) map[string]any {
		return map[string]any{"items": []any{map[string]any{"id": lead, "from": 0}}, "seller": ids["ropa"]}
	}
	me := func() map[string]any {
		for _, v := range rop.ok("GET", "/api/leads", nil)["sellers"].([]any) {
			if s := v.(map[string]any); num(s["id"]) == ids["ropa"] {
				return s
			}
		}
		t.Fatal("руководителя нет в отделе")
		return nil
	}
	flag := func() (n int) { db.QueryRow(`SELECT rop_sells FROM users WHERE id=?`, ids["ropa"]).Scan(&n); return }
	eq(t, "сначала не продаёт", me()["sells"], any(false))
	rop.no("POST", "/api/leads/give", give(a))
	dir.no("POST", "/api/leads/give", give(a))
	eq(t, "лид ждёт", slSellerOf(a), int64(0))
	if _, ok := rop.ok("POST", "/api/time/ping", nil)["idle"]; ok {
		t.Fatal("у руководителя, который не продаёт, таймера быть не должно")
	}
	db.Exec(`INSERT INTO sale_lead_depts(dept_id,mode) VALUES(?,'auto') ON CONFLICT(dept_id) DO UPDATE SET mode='auto'`, depts["А"])
	slAutoTick()
	eq(t, "сама программа ему не отдаёт", slSellerOf(a), int64(0))

	user := fmt.Sprintf("/api/users/%d", ids["ropa"])
	rop.no("PATCH", user, map[string]any{"rop_sells": true}) // сам себе не поставит
	dir.ok("PATCH", user, map[string]any{"rop_sells": true})
	eq(t, "галочка стоит", flag(), 1)
	eq(t, "теперь продаёт", me()["sells"], any(true))
	eq(t, "видит галочку", rop.ok("GET", "/api/meta", nil)["me"].(map[string]any)["rop_sells"], any(true))
	if m, _ := rop.ok("POST", "/api/time/ping", nil)["idle"].(map[string]any); m == nil || num(m["min"]) != 30 {
		t.Fatalf("таймер «Без звонка»: %v", m)
	}
	slAutoTick()
	eq(t, "сама программа отдаёт и ему", slSellerOf(a), ids["ropa"])
	b := slAdd(t, rop, "Айару", "+77000001242", 0)
	if slSellerOf(b) == 0 {
		eq(t, "и вручную", num(rop.ok("POST", "/api/leads/give", give(b))["done"]), int64(1))
	}
	in := rop.ok("GET", "/api/inbox", nil)
	eq(t, "новых ему", num(in["leads_mine"]), int64(2))
	eq(t, "число раздела", num(in["leads"]), int64(2))
	eq(t, "открывает как продажник", num(rop.ok("POST", fmt.Sprintf("/api/my/leads/%d/open", a), nil)["lead"].(map[string]any)["id"]), a)
	seen := false
	for _, v := range dir.ok("GET", "/api/leads/stats", nil)["sellers"].([]any) {
		s := v.(map[string]any)
		seen = seen || num(s["id"]) == ids["ropa"] && s["sells"] == true && num(s["leads"]) == 2 && s["now"] != nil
	}
	eq(t, "в аналитике с лидами и таймером", seen, true)

	// галочку сняли: новые не отдать, прежние клиенты остались
	dir.ok("PATCH", user, map[string]any{"rop_sells": false})
	x := slAdd(t, rop, "Ещё", "+77000001243", 0)
	dir.no("POST", "/api/leads/give", give(x))
	eq(t, "прежний клиент у него", slSellerOf(a), ids["ropa"])
	// новому сотруднику — сразу при выборе должности; у другой должности галочка ничего не значит
	id := num(dir.ok("POST", "/api/users", map[string]any{"login": "ropn", "name": "Новый Руководитель", "role": "rop", "password": "passropn", "rop_sells": true})["id"])
	n, err := loadUser(id)
	eq(t, "новому сразу", n.RopSells && err == nil, true)
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", id), map[string]any{"role": "sales"})
	n, _ = loadUser(id)
	eq(t, "продажнику она не нужна", n.RopSells, false)
}
