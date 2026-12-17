package main

import (
	"fmt"
	"testing"
)

func TestAdmStepMapping(t *testing.T) {
	g1, g0 := 1, 0
	for _, c := range []struct {
		s    Student
		term bool
		want string
	}{
		{Student{Stage: StDocs}, false, "docs"},
		{Student{Stage: StApply, Sub: 0}, false, "applied"},
		{Student{Stage: StApply, Sub: 2}, false, "applied"},
		{Student{Stage: StApply, Sub: 3}, false, "invited"},
		{Student{Stage: StVisa, Sub: 0}, false, "jw202"},
		{Student{Stage: StVisa, Sub: 4}, false, "visa"},
		{Student{Stage: StTravel}, false, "tickets"},
		{Student{Stage: StStudy}, false, "departed"},
		{Student{Stage: StStudy, Archived: true, Graduated: &g1}, false, "departed"},
		{Student{Stage: StStudy, Archived: true, Graduated: &g0}, false, "departed"},
		{Student{Stage: StApply, Archived: true}, false, "refused"},
		{Student{Stage: StVisa}, true, "refused"},
	} {
		eq(t, fmt.Sprintf("%+v", c), admStep(&c.s, c.term), c.want)
	}
	eq(t, "Турция", admCountry("Стамбул", ""), "Турция")
	eq(t, "Китай", admCountry("Ухань", "Wuhan University"), "Китай")
	k := admKPIs([]*AdmRow{{Step: "prep"}, {Step: "docs", Kind: "student"}, {Step: "invited", Kind: "student", University: "У"}, {Step: "departed", Kind: "student", University: "У"}, {Step: "refused", Kind: "student", University: "У"}})
	if k.Total != 5 || k.Active != 2 || k.Enrolled != 2 || k.Departed != 1 || k.Refused != 1 || k.Rate != 50 || k.NoUni != 1 {
		t.Errorf("показатели: %+v", k)
	}
}

func TestAdmissionsFunnel(t *testing.T) {
	dir, emp := setupTeam(t)
	for _, c := range emp {
		c.no("GET", "/api/admissions", nil)
		if st, _ := c.importTo("/api/admissions/import", "a.csv", []byte("client_name,status\nА,виза\n"), false); st != 403 {
			t.Errorf("перенос поступления сотрудником: %d", st)
		}
	}
	// продано без студента → «Подготовка»
	dir.ok("POST", "/api/deals", map[string]any{"client": "Ерлан Без Студента", "amount": 1000, "date": "2026-03-01"})
	// студент с вузом и набором; сотрудник сбора документов видит и меняет новые поля
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Айгерим", "university": "Wuhan University", "city": "Ухань", "program": "Бакалавриат", "intake": "Сентябрь 2027"})["id"])
	s := stu(student(emp["docs"], sid))
	if s["city"] != "Ухань" || s["program"] != "Бакалавриат" || s["intake"] != "Сентябрь 2027" {
		t.Fatalf("новые поля: %v", s)
	}
	if s := stu(student(dir, sid)); s["city"] != "Ухань" {
		t.Fatalf("директор не видит город: %v", s)
	}
	// второй — на приглашении, третий — в архиве без окончания (отказ)
	s2 := num(dir.ok("POST", "/api/students", map[string]any{"name": "Болат", "university": "Стамбульский ун-т", "city": "Стамбул"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", s2), map[string]any{"stage": StApply, "sub": 3})
	s3 := num(dir.ok("POST", "/api/students", map[string]any{"name": "Отказник"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", s3), map[string]any{"stage": StDocs, "archived": true})
	// договор расторгнут возвратом, карточки студента нет — тоже «Отказ» (раньше в «Поступление» не попадал вовсе,
	// и поиск его не находил)
	gone := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Аружан Возврат", "amount": 1000, "date": "2026-03-01"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", gone), map[string]any{"kind": "payment", "date": "2026-03-02", "amount": 500, "method": "kaspi"})
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", gone), map[string]any{"kind": "refund", "date": "2026-04-10", "amount": 400, "note": "передумал"})

	a := dir.ok("GET", "/api/admissions", nil)
	c := a["counts"].(map[string]any)
	if num(c["prep"]) != 1 || num(c["docs"]) != 1 || num(c["invited"]) != 1 || num(c["refused"]) != 2 {
		t.Fatalf("воронка: %v", c)
	}
	k := a["kpi"].(map[string]any)
	if num(k["total"]) != 5 || num(k["enrolled"]) != 1 || num(k["refused"]) != 2 || num(k["rate"]) != 25 || num(k["nouni"]) != 1 || num(k["nodocs"]) != 2 {
		t.Errorf("показатели: %v", k)
	}
	refusedDeal := false
	for _, x := range a["rows"].([]any) {
		r := x.(map[string]any)
		if r["name"] == "Аружан Возврат" {
			refusedDeal = r["kind"] == "deal" && r["step"] == "refused" && num(r["id"]) == gone
		}
		if r["name"] == "Болат" && r["country"] != "Турция" {
			t.Errorf("страна: %v", r)
		}
		if r["name"] == "Айгерим" && (r["owner"] == "" || num(r["docs_need"]) == 0) {
			t.Errorf("ответственный или документы: %v", r)
		}
	}
	if !refusedDeal {
		t.Error("расторгнутый договор без студента не виден в «Поступлении» как «Отказ»")
	}
	if len(a["universities"].([]any)) != 2 || len(a["intakes"].([]any)) != 1 {
		t.Errorf("вузы и наборы: %v %v", a["universities"], a["intakes"])
	}
}

func TestImportAdmissions(t *testing.T) {
	dir, _ := setupTeam(t)
	sid := num(dir.ok("POST", "/api/students", map[string]any{"name": "Мамет Айгерим", "city": "Пекин"})["id"])
	dir.ok("POST", "/api/deals", map[string]any{"client": "Новый Клиент", "amount": 1000, "date": "2026-03-01"})
	file := []byte("\xEF\xBB\xBFclient_key;client_name;client_id;university;city;program;intake;status;note\n" +
		"мамет айгерим;Мамет Айгерим;;Sui Hua University;Суйхуа;языковой;2027-03;подали документы;\n" +
		"новый клиент;Новый Клиент;;Xian Fanyi;Сиань;языковой;;jw202;приехал с мамой\n" +
		"новый клиент;Новый Клиент;;Xian Fanyi;Сиань;;;jw202;\n" +
		"ждёт;Ждёт Подачи;;;;;;не подавали;\n" +
		"отказ;Отказался;;;;;;отказ;\n")
	st, rep := dir.importTo("/api/admissions/import", "client_admissions.csv", file, false)
	if st != 200 || num(rep["total"]) != 5 || num(rep["matched"]) != 1 || num(rep["fill"]) != 1 || num(rep["create"]) != 1 || len(rep["skipped"].([]any)) != 2 || len(rep["mismatch"].([]any)) != 1 {
		t.Fatalf("предпросмотр: %d %v", st, rep)
	}
	// без галочки только заполняет поля; город, который уже есть, не трогает
	_, rep = dir.importTo("/api/admissions/import", "client_admissions.csv", file, true)
	if num(rep["filled"]) != 1 || num(rep["created"]) != 0 {
		t.Fatalf("перенос: %v", rep)
	}
	s := stu(student(dir, sid))
	if s["university"] != "Sui Hua University" || s["city"] != "Пекин" || s["intake"] != "2027-03" {
		t.Errorf("поля: %v", s)
	}
	// с галочкой заводит недостающего на этапе визы и связывает с его сделкой
	st, rep = dir.importCreate(file)
	if st != 200 || num(rep["created"]) != 1 {
		t.Fatalf("заведение: %d %v", st, rep)
	}
	a := dir.ok("GET", "/api/admissions", nil)
	var found bool
	for _, x := range a["rows"].([]any) {
		r := x.(map[string]any)
		if r["name"] == "Новый Клиент" {
			found = true
			if r["kind"] != "student" || r["step"] != "jw202" || r["university"] != "Xian Fanyi" {
				t.Errorf("заведённый: %v", r)
			}
		}
	}
	if !found {
		t.Fatal("не заведён")
	}
	if c := a["counts"].(map[string]any); num(c["prep"]) != 0 {
		t.Errorf("сделка осталась без студента: %v", c)
	}
	// повторный перенос с галочкой дублей не делает
	if _, rep = dir.importCreate(file); num(rep["created"]) != 0 || num(rep["matched"]) != 3 {
		t.Errorf("повтор: %v", rep)
	}
	if st, _ := dir.importTo("/api/admissions/import", "x.csv", []byte("a,b\n1,2\n"), false); st != 400 {
		t.Errorf("чужой файл: %d", st)
	}
}
