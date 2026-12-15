package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// РОП меняет продажника и закрепляет ничьи договоры — только в своём отделе; всё пишется в журнал.
func TestRopChangesSeller(t *testing.T) {
	setClock(t, "2026-12-15 11:00:00")
	dir, _ := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	addSeller(t, dir, "bota2", "Ботагоз Пробная")
	s3 := addSeller(t, dir, "other3", "Чужой Отделов")
	dir.ok("POST", "/api/users", map[string]any{"login": "rustem", "name": "Рустем Руководов", "role": "rop", "password": "passrustem", "salary": 300000})
	rop := newClient(t, dir.srv)
	rop.ok("POST", "/api/login", map[string]string{"login": "rustem", "password": "passrustem"})
	rop.ok("GET", "/api/my/sales", nil) // карточка РОП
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
	staff := func(name string) int64 {
		var id int64
		db.QueryRow(`SELECT id FROM sp_staff WHERE name=?`, name).Scan(&id)
		return id
	}
	asel, bota, other := staff("Асель Тестова"), staff("Ботагоз Пробная"), staff("Чужой Отделов")
	dA := num(s1.ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Асели", "amount": 1_000_000, "date": "2026-12-08"})["id"])
	dB := num(s3.ok("POST", "/api/my/deals", map[string]any{"client": "Секретный Чужой", "amount": 777_777, "date": "2026-12-09"})["id"])
	nOur := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Ничей Наш", "amount": 300_000, "date": "2026-12-02", "manager": "Асель Т."})["id"])
	nOther := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Ничей Чужой", "amount": 200_000, "date": "2026-12-03", "manager": "Чужой О."})["id"])
	dir.ok("POST", "/api/deals", map[string]any{"client": "Совсем Ничей", "amount": 100_000, "date": "2026-12-04"})

	// РОП видит ничьи своего отдела и без имени; похожие на продажника другого отдела — нет
	r := rop.ok("GET", "/api/deals/noseller", nil)
	raw, _ := json.Marshal(r)
	if num(r["total"]) != 2 || strings.Contains(string(raw), "Ничей Чужой") || strings.Contains(string(raw), "Чужой Отделов") {
		t.Fatalf("РОП: ничьи договоры %s", raw)
	}
	if d := num(dir.ok("GET", "/api/deals/noseller", nil)["total"]); d != 3 {
		t.Fatalf("директор: ничьих %d", d)
	}
	// закрепить можно только за своим отделом и только свои ничьи
	rop.no("POST", "/api/deals/assign-seller", map[string]any{"ids": []int64{nOur}, "staff_id": other})
	if x := rop.ok("POST", "/api/deals/assign-seller", map[string]any{"ids": []int64{nOur, nOther}, "staff_id": bota}); num(x["n"]) != 1 {
		t.Fatalf("РОП закрепил: %v", x)
	}
	var mgr string
	var edited int
	db.QueryRow(`SELECT manager,edited FROM deals WHERE id=?`, nOur).Scan(&mgr, &edited)
	if mgr != "Ботагоз Пробная" || edited != 1 {
		t.Fatalf("после закрепления: %q, edited=%d", mgr, edited)
	}
	if db.QueryRow(`SELECT 1 FROM deals WHERE id=? AND staff_id IS NULL`, nOther).Scan(new(int)) != nil {
		t.Fatal("РОП закрепил договор, похожий на продажника другого отдела")
	}

	// сменить продажника в сделке своего отдела
	path := func(id int64) string { return fmt.Sprintf("/api/deals/%d/seller", id) }
	if x := rop.ok("POST", path(dA), map[string]any{"staff_id": bota}); x["effect"] != "bonus" || x["month"] != "2026-12" {
		t.Fatalf("смена продажника: %v", x)
	}
	m := rop.ok("GET", "/api/team/sales?month=2026-12", nil)
	found := false
	for _, x := range m["deals"].([]any) {
		d := x.(map[string]any)
		if num(d["id"]) == dA {
			found = d["seller"] == "Ботагоз Пробная"
		}
	}
	if !found {
		t.Fatal("в «Отделе продаж» продажник не сменился")
	}
	if as, _ := json.Marshal(m["assignable"]); strings.Contains(string(as), "Чужой") || !strings.Contains(string(as), "Рустем Руководов") {
		t.Fatalf("кого РОП может выбрать: %s", as)
	}
	var detail string
	db.QueryRow(`SELECT detail FROM audit WHERE action='Сменил продажника в сделке' ORDER BY id DESC LIMIT 1`).Scan(&detail)
	if !strings.Contains(detail, "Клиент Асели") || !strings.Contains(detail, "«Асель Тестова» → «Ботагоз Пробная»") {
		t.Fatalf("журнал: %q", detail)
	}
	db.QueryRow(`SELECT detail FROM audit WHERE action='Закрепил договоры за продажником' ORDER BY id DESC LIMIT 1`).Scan(&detail)
	if !strings.Contains(detail, "Ничей Наш") {
		t.Fatalf("журнал закрепления: %q", detail)
	}
	// чужой отдел и чужой продажник — нельзя; суммы и удаление — по-прежнему только директор
	rop.no("POST", path(dB), map[string]any{"staff_id": bota})
	rop.no("POST", path(dA), map[string]any{"staff_id": other})
	rop.no("POST", path(nOther), map[string]any{"staff_id": bota})
	rop.no("PATCH", fmt.Sprintf("/api/deals/%d", dA), map[string]any{"amount": 1})
	rop.no("DELETE", fmt.Sprintf("/api/deals/%d", dA), nil)
	s1.no("POST", path(dA), map[string]any{"staff_id": asel})
	s1.no("GET", "/api/deals/noseller", nil)
	// директор меняет любого
	dir.ok("POST", path(dB), map[string]any{"staff_id": asel})
	var sid int64
	db.QueryRow(`SELECT staff_id FROM deals WHERE id=?`, dB).Scan(&sid)
	if sid != asel {
		t.Fatalf("директор не сменил продажника: %d", sid)
	}

	// поиск вверху у РОП: только договоры своего отдела, без студентов
	find := func(c *client, q string) string {
		b, _ := json.Marshal(c.ok("GET", "/api/search?q="+url.QueryEscape(q), nil))
		return string(b)
	}
	if s := find(rop, "Клиент Асели"); !strings.Contains(s, `"seller":"Ботагоз Пробная"`) {
		t.Fatalf("РОП не нашёл договор своего отдела: %s", s)
	}
	s3.ok("POST", "/api/my/deals", map[string]any{"client": "Тайный Другой", "amount": 500_000, "date": "2026-12-10"})
	if s := find(rop, "Тайный Другой"); strings.Contains(s, "Тайный") {
		t.Fatalf("РОП нашёл договор другого отдела: %s", s)
	}
	sid2 := num(dir.ok("POST", "/api/students", map[string]any{"name": "Асель Студентка"})["id"])
	if s := find(rop, "Асель"); strings.Contains(s, "Студентка") || strings.Contains(s, fmt.Sprintf(`"id":%d,"name"`, sid2)) {
		t.Fatalf("РОП ищет по студентам: %s", s)
	}
	if s := find(dir, "Асель Студентка"); !strings.Contains(s, "Асель Студентка") {
		t.Fatalf("директор не нашёл студента: %s", s)
	}
	s1.no("GET", "/api/search?q=Клиент", nil)
}
