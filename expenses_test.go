package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestExpenseGroups(t *testing.T) {
	for in, want := range map[string]string{
		"Аренда офиса":            "Аренда",
		"аренда":                  "Аренда",
		"Таргет Instagram":        "Маркетинг",
		"Общежитие Чунцин":        "Общежитие",
		"Возврат клиенту Ахметов": "Возвраты клиентам",
		"Перевод и нотариус":      "Документы/переводы/нотариус",
		"Авиабилеты":              "Билеты/логистика/трансфер",
		"Kaspi комиссия":          "Банковские комиссии",
		"Налоги":                  "Налоги",
		"IT/сервисы":              "IT/сервисы",
		"Подписка на хостинг":     "IT/сервисы",
		"Канцтовары":              "Прочее",
		"":                        "Прочее",
	} {
		eq(t, in, expenseGroup(in), want)
	}
	eq(t, "прошлый месяц", prevMonth("2026-01"), "2025-12")
	eq(t, "csv-формула", csvSafe("=1+1"), "'=1+1")
}

// receipt: загрузить чек (файл) и вернуть его номер для нового расхода
func receipt(c *client) int64 {
	c.t.Helper()
	code, a := c.attach("chek.pdf", []byte("%PDF-1.4 чек"))
	if code != 200 {
		c.t.Fatalf("чек не загрузился: %d %v", code, a)
	}
	return num(a["id"])
}

func TestExpensesOnlyDirector(t *testing.T) {
	dir, emp := setupTeam(t)
	id := num(dir.ok("POST", "/api/expenses", map[string]any{"date": "2026-03-05", "category": "Аренда", "amount": 300000, "files": []int64{receipt(dir)}})["id"])
	for _, c := range emp {
		c.no("GET", "/api/expenses", nil)
		c.no("POST", "/api/expenses", map[string]any{"date": "2026-03-05", "category": "x", "amount": 1})
		c.no("PATCH", fmt.Sprintf("/api/expenses/%d", id), map[string]any{"amount": 1})
		c.no("DELETE", fmt.Sprintf("/api/expenses/%d", id), nil)
		if st, _ := c.importTo("/api/expenses/import", "a.json", []byte(`{}`), false); st != 403 {
			t.Errorf("перенос расходов сотрудником: %d", st)
		}
	}
}

func TestExpensesFlow(t *testing.T) {
	dir, _ := setupTeam(t)
	add := func(date, cat string, amount int, dept string) int64 {
		return num(dir.ok("POST", "/api/expenses", map[string]any{"date": date, "category": cat, "amount": amount, "department": dept, "item": "что-то", "vendor": "ТОО Ромашка", "files": []int64{receipt(dir)}})["id"])
	}
	add("2026-03-05", "Аренда офиса", 300000, "Центр")
	add("2026-03-10", "Таргет", 150000, "")
	add("2026-03-20", "Канцтовары", 50000, "Центр")
	feb := add("2026-02-10", "Аренда", 280000, "Центр")

	m := dir.ok("GET", "/api/expenses?month=2026-03", nil)
	if num(m["total"]) != 500000 || num(m["count"]) != 3 || num(m["no_dept"]) != 1 || num(m["prev_total"]) != 280000 {
		t.Fatalf("март: %v", m)
	}
	groups := m["by_group"].([]any)
	if g := groups[0].(map[string]any); g["group"] != "Аренда" || num(g["sum"]) != 300000 || num(g["pct"]) != 60 {
		t.Errorf("первая группа: %v", g)
	}
	if m["other_warn"] != true { // «Прочее» 10% > 5%
		t.Errorf("нет предупреждения о «Прочее»")
	}
	if all := dir.ok("GET", "/api/expenses?mode=all", nil); num(all["total"]) != 780000 || len(all["months"].([]any)) != 2 {
		t.Errorf("за всё время: %v", all["total"])
	}
	if r := dir.ok("GET", "/api/expenses?mode=range&from=2026-03-01&to=2026-03-15", nil); num(r["total"]) != 450000 {
		t.Errorf("свой период: %v", r["total"])
	}
	if r := dir.ok("GET", "/api/expenses?mode=all&q=%D1%82%D0%B0%D1%80%D0%B3%D0%B5%D1%82", nil); num(r["count"]) != 1 { // «таргет»
		t.Errorf("поиск: %v", r["count"])
	}
	if r := dir.ok("GET", "/api/expenses?mode=all&group=%D0%90%D1%80%D0%B5%D0%BD%D0%B4%D0%B0&dept=%D0%A6%D0%B5%D0%BD%D1%82%D1%80&min=290000", nil); num(r["count"]) != 1 { // Аренда, Центр, от 290 000
		t.Errorf("фильтры: %v", r["count"])
	}
	if r := dir.ok("GET", "/api/expenses?mode=all&dept=-", nil); num(r["count"]) != 1 {
		t.Errorf("без отдела: %v", r["count"])
	}

	// правка и проверки
	dir.ok("PATCH", fmt.Sprintf("/api/expenses/%d", feb), map[string]any{"amount": 290000, "date": "2026-03-01"})
	if m := dir.ok("GET", "/api/expenses?month=2026-03", nil); num(m["total"]) != 790000 || num(m["prev_total"]) != 0 {
		t.Errorf("после переноса в март: %v / %v", m["total"], m["prev_total"])
	}
	dir.no("PATCH", fmt.Sprintf("/api/expenses/%d", feb), map[string]any{"amount": 0})
	dir.no("PATCH", fmt.Sprintf("/api/expenses/%d", feb), map[string]any{"category": " "})
	dir.no("PATCH", fmt.Sprintf("/api/expenses/%d", feb), map[string]any{"date": "вчера"})
	dir.no("POST", "/api/expenses", map[string]any{"category": "Аренда", "amount": 1})
	dir.no("PATCH", "/api/expenses/9999", map[string]any{"amount": 1})

	// выгрузка для Excel
	st, body, _ := dir.get("/api/expenses?mode=all&csv=1", nil)
	if st != 200 || !strings.Contains(string(body), "Аренда офиса") || !strings.HasPrefix(string(body), string([]byte{0xEF, 0xBB, 0xBF})) {
		t.Errorf("csv: %d %q", st, body)
	}
	dir.ok("DELETE", fmt.Sprintf("/api/expenses/%d", feb), nil)
	dir.no("DELETE", fmt.Sprintf("/api/expenses/%d", feb), nil)
}

func TestImportExpenses(t *testing.T) {
	dir, _ := setupTeam(t)
	exp := []byte(`{"data":{"sales":[],"departments":[{"id":"d1","name":"Центр"}],"expenses":[
		{"id":"e1","periodId":"2026-03","date":"2026-03-05","departmentId":"d1","category":"Аренда","amount":"300 000","vendor":"ТОО Офис"},
		{"id":"e2","periodId":"2026-03","category":"Таргет","amount":150000},
		{"category":"без id","amount":1}]}}`)
	st, rep := dir.importTo("/api/expenses/import", "app_state.json", exp, false)
	if st != 200 || num(rep["total"]) != 2 || num(rep["new"]) != 2 || num(rep["undated"]) != 1 || num(rep["sum"]) != 450000 || len(rep["problems"].([]any)) != 1 {
		t.Fatalf("предпросмотр: %d %v", st, rep)
	}
	if m := dir.ok("GET", "/api/expenses?mode=all", nil); num(m["count"]) != 0 {
		t.Fatal("предпросмотр записал данные")
	}
	dir.importTo("/api/expenses/import", "app_state.json", exp, true)
	m := dir.ok("GET", "/api/expenses?month=2026-03", nil)
	if num(m["total"]) != 450000 || num(m["undated"]) != 1 {
		t.Fatalf("после переноса: %v", m)
	}
	var e1 map[string]any
	for _, r := range m["rows"].([]any) {
		if r.(map[string]any)["ext_id"] == "e1" {
			e1 = r.(map[string]any)
		}
	}
	if e1["department"] != "Центр" || e1["vendor"] != "ТОО Офис" {
		t.Errorf("отдел или получатель: %v", e1)
	}
	// исправленный в Qoldau расход повторный перенос не трогает, остальные обновляет без дублей
	dir.ok("PATCH", fmt.Sprintf("/api/expenses/%d", num(e1["id"])), map[string]any{"amount": 310000})
	_, rep = dir.importTo("/api/expenses/import", "app_state.json", exp, true)
	if num(rep["kept"]) != 1 || num(rep["update"]) != 1 || num(rep["new"]) != 0 {
		t.Errorf("повторный перенос: %v", rep)
	}
	if m := dir.ok("GET", "/api/expenses?mode=all", nil); num(m["total"]) != 460000 || num(m["count"]) != 2 {
		t.Errorf("после повторного переноса: %v %v", m["total"], m["count"])
	}
	if st, _ := dir.importTo("/api/expenses/import", "x.json", []byte(`{"a":1}`), false); st != 400 {
		t.Errorf("чужой файл: %d", st)
	}
}
