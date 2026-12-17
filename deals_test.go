package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func num(v any) int64 {
	f, _ := v.(float64)
	return int64(f)
}

func (c *client) importDeals(name string, data []byte, commit bool) (int, map[string]any) {
	c.t.Helper()
	return c.importTo("/api/deals/import", name, data, commit)
}

func (c *client) importTo(path, name string, data []byte, commit bool) (int, map[string]any) {
	c.t.Helper()
	f := map[string]string{}
	if commit {
		f["commit"] = "1"
	}
	return c.importForm(path, name, data, f)
}

// importCreate: перенос поступления с галочкой «завести недостающих студентов».
func (c *client) importCreate(data []byte) (int, map[string]any) {
	c.t.Helper()
	return c.importForm("/api/admissions/import", "client_admissions.csv", data, map[string]string{"commit": "1", "create": "1"})
}

func (c *client) importForm(path, name string, data []byte, fields map[string]string) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	fw, _ := w.CreateFormFile("file", name)
	fw.Write(data)
	w.Close()
	req, _ := http.NewRequest("POST", c.srv.URL+path, &buf)
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func TestDealsOnlyDirector(t *testing.T) {
	dir, emp := setupTeam(t)
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Асан Асанов", "amount": 1_000_000, "date": "2026-03-05", "program": "Программа 4 + 1"})["id"])
	for _, c := range emp {
		for _, p := range []string{"/api/deals", fmt.Sprintf("/api/deals/%d", id), "/api/deals/due", "/api/deals/control"} {
			c.no("GET", p, nil)
		}
		c.no("POST", "/api/deals", map[string]any{"client": "x", "amount": 1})
		c.no("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "payment", "date": "2026-03-05", "amount": 1})
		c.no("DELETE", fmt.Sprintf("/api/deals/%d", id), nil)
	}
	d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", id), nil)
	if d["program"] != "Программа 4 + 1" { // неизвестное название не переделываем
		t.Errorf("программа: %v", d["program"])
	}
}

func TestDealFlow(t *testing.T) {
	dir, emp := setupTeam(t)
	// новая сделка сразу заводит студента на «Сборе документов»
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Бекзат Нурланов", "phone": "+7 700 000 00 00", "amount": 2_000_000, "date": "2026-03-05",
		"program": "4 + 6", "contract_no": "77", "manager": "Аружан", "first_payment": 500_000, "new_student": true})["id"])
	d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", id), nil)
	if d["program"] != "4+6" || num(d["paid"]) != 500_000 || num(d["left"]) != 1_500_000 || d["status"] != PayPartial || d["arch"] != "4+6" {
		t.Fatalf("сделка: %v", d)
	}
	sid := num(d["student_id"])
	if sid == 0 || d["student"] != "Бекзат Нурланов" {
		t.Fatalf("студент не создан: %v", d)
	}
	s := stu(student(dir, sid))
	if num(s["stage"]) != StDocs || num(s["price"]) != 2_000_000 {
		t.Fatalf("студент: этап %v, сумма %v", s["stage"], s["price"])
	}
	// сотрудник сбора документов видит студента, но не деньги
	m := emp["docs"].ok("GET", fmt.Sprintf("/api/students/%d", sid), nil)
	if _, ok := m["deals"]; ok {
		t.Fatal("сотруднику отдали сделки")
	}
	if es := stu(m); num(es["price"]) != 0 || es["pay"] != nil || es["debt"] != nil || es["paid"] != nil {
		t.Fatalf("сотруднику отдали деньги: %v", es)
	}
	for _, x := range emp["docs"].list("/api/students") {
		if r := x.(map[string]any); r["pay"] != nil || r["paid"] != nil || r["debt"] != nil {
			t.Fatal("в списке сотрудника есть статус оплаты или суммы")
		}
	}
	// у директора в списке есть долг и сколько оплачено («Оплачено» рядом с суммой договора в ветке студента)
	found := false
	for _, x := range dir.list("/api/students") {
		if r := x.(map[string]any); num(r["id"]) == sid {
			found = num(r["debt"]) == 1_500_000 && num(r["paid"]) == 500_000 && r["pay"] == PayPartial
		}
	}
	if !found {
		t.Fatal("в списке директора нет долга и оплаты по студенту")
	}
	// 4+6 не в активных, а в архиве
	if l := dir.ok("GET", "/api/deals", nil)["deals"].([]any); len(l) != 0 {
		t.Fatalf("4+6 в активных: %d", len(l))
	}
	if l := dir.ok("GET", "/api/deals?mode=archive", nil)["deals"].([]any); len(l) != 1 {
		t.Fatalf("4+6 нет в архиве: %d", len(l))
	}
	// обычная программа, график, оплаты
	dir.ok("PATCH", fmt.Sprintf("/api/deals/%d", id), map[string]any{"program": "1", "fix": true}) // программа после сохранения меняется только через «Исправить» (dealcard.go)
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "plan", "date": "2026-01-10", "amount": 700_000})
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "plan", "date": "2099-01-10", "amount": 800_000})
	due := dir.list("/api/deals/due")
	if len(due) != 2 || num(due[0].(map[string]any)["overdue_days"]) <= 0 {
		t.Fatalf("график: %v", due)
	}
	dir.no("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "payment", "date": "", "amount": 10})
	dir.no("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "payment", "date": "2026-03-06", "amount": -10})
	dir.no("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "bonus", "date": "2026-03-06", "amount": 10})
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "payment", "date": "2026-03-06", "amount": 700_000, "method": "kaspi"})
	l := dir.ok("GET", "/api/deals?month=2026-03", nil)
	tot := l["totals"].(map[string]any)
	if num(tot["paid"]) != 1_200_000 || num(tot["left"]) != 800_000 || num(l["flow"].(map[string]any)["received"]) != 1_200_000 {
		t.Fatalf("итоги: %v %v", tot, l["flow"])
	}
	if d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", id), nil); num(d["overdue"]) != 0 {
		t.Fatalf("после оплаты ранний пункт закрыт, а просрочка осталась: %v", d["overdue"])
	}
	// возврат расторгает договор; по галочке студент уходит в архив
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "refund", "date": "2026-03-20", "amount": 1_200_000, "note": "отказ", "archive_student": true})
	d = dir.ok("GET", fmt.Sprintf("/api/deals/%d", id), nil)
	if d["state"] != RefTerminated || num(d["left"]) != 0 || d["status"] != PayRefund {
		t.Fatalf("после возврата: %v", d)
	}
	if !stu(student(dir, sid))["archived"].(bool) {
		t.Fatal("студент не ушёл в архив")
	}
	if l := dir.ok("GET", "/api/deals?mode=refunds", nil)["deals"].([]any); len(l) != 1 {
		t.Fatal("нет в архиве возвратов")
	}
	// удаление оплаты и сделки
	pid := num(d["payments"].([]any)[0].(map[string]any)["id"])
	dir.ok("DELETE", fmt.Sprintf("/api/deals/%d/items/payment/%d", id, pid), nil)
	dir.no("DELETE", fmt.Sprintf("/api/deals/%d/items/payment/%d", id, pid), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/deals/%d", id), nil)
	dir.no("GET", fmt.Sprintf("/api/deals/%d", id), nil)
	// журнал записал работу с деньгами
	a := dir.ok("GET", "/api/audit?q=Бекзат", nil)
	if num(a["total"]) < 3 {
		t.Fatalf("журнал: %v", a["total"])
	}
}

func TestDealValidation(t *testing.T) {
	dir, _ := setupTeam(t)
	dir.no("POST", "/api/deals", map[string]any{"client": "  ", "amount": 1})
	dir.no("POST", "/api/deals", map[string]any{"client": "А", "amount": -1})
	dir.no("POST", "/api/deals", map[string]any{"client": "А", "date": "2026-13-40"})
	dir.no("POST", "/api/deals", map[string]any{"client": "А", "student_id": 999})
	id := num(dir.ok("POST", "/api/deals", map[string]any{"client": "А", "amount": 5})["id"])
	dir.no("PATCH", fmt.Sprintf("/api/deals/%d", id), map[string]any{"refund_resolution": "что-то"})
	dir.no("POST", fmt.Sprintf("/api/deals/%d/link", id), map[string]any{"student_id": 999})
	// после отвязки последней сделки сумма договора у студента не остаётся от неё
	sid := num(dir.ok("POST", "/api/students", map[string]any{"name": "Б"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/link", id), map[string]any{"student_id": sid})
	if p := num(stu(student(dir, sid))["price"]); p != 5 {
		t.Fatalf("сумма после связи: %d", p)
	}
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/link", id), map[string]any{"student_id": 0})
	if p := num(stu(student(dir, sid))["price"]); p != 0 {
		t.Fatalf("сумма после отвязки: %d", p)
	}
	// вторая сделка того же клиента получает тот же номер клиента
	id2 := num(dir.ok("POST", "/api/deals", map[string]any{"client": " а ", "amount": 5})["id"])
	c1 := dir.ok("GET", fmt.Sprintf("/api/deals/%d", id), nil)["client_id"]
	c2 := dir.ok("GET", fmt.Sprintf("/api/deals/%d", id2), nil)["client_id"]
	if c1 != c2 || c1 == "" {
		t.Fatalf("номер клиента: %v и %v", c1, c2)
	}
}

const bmExport = `[{"id":"singleton","data":{
 "employees":[{"id":"e1","name":"Аружан"},{"id":"e2","name":"Бауыржан"}],
 "sales":[
  {"id":"s1","periodId":"2026-03","date":"2026-03-05","employeeId":"e1","client":"Иванов Иван","amount":1000000,"productType":"1","paidModelV2":true,
   "payments":[{"id":"p1","date":"2026-03-05","amount":400000,"method":"kaspi"}],"balancePlan":[{"id":"b1","dueDate":"2026-04-01","amount":600000}]},
  {"id":"s2","periodId":"2026-03","date":"2026-03-07","employeeId":"e2","client":"иванов  иван","amount":"500 000","productType":"Программа 6 + 6","paidModelV2":true,"payments":[]},
  {"id":"s3","periodId":"2026-02","date":"2026-02-10T09:00:00Z","assignedEmployeeId":"e1","client":"Петров","amount":800000,"paidAmount":800000,
   "refunds":[{"id":"r1","date":"2026-03-01","amount":800000,"reason":"отказ"}]},
  {"id":"s4","periodId":"2026-01","date":"2026-01-10","client":"Старый","amount":300000},
  {"id":"s5","periodId":"2026-01","client":"","amount":100,"contractNo":12},
  {"id":"","client":"Без id","amount":1}
 ]}}]`

func TestImportBugmashina(t *testing.T) {
	dir, emp := setupTeam(t)
	// студент с тем же ФИО свяжется сам
	sid := num(dir.ok("POST", "/api/students", map[string]any{"name": "Петров"})["id"])
	if code, _ := emp["docs"].importDeals("app_state.json", []byte(bmExport), false); code == 200 {
		t.Fatal("сотрудник смог загрузить продажи")
	}
	if code, m := dir.importDeals("x.json", []byte(`{"foo":1}`), false); code != 400 || !strings.Contains(fmt.Sprint(m["error"]), "sales") {
		t.Fatalf("непонятный файл: %d %v", code, m)
	}
	code, rep := dir.importDeals("app_state.json", []byte(bmExport), false)
	if code != 200 || num(rep["total"]) != 5 || num(rep["new"]) != 5 || num(rep["link"]) != 1 || num(rep["archived"]) != 1 || num(rep["terminated"]) != 1 || num(rep["legacy"]) != 2 {
		t.Fatalf("предпросмотр: %d %v", code, rep)
	}
	if l := dir.ok("GET", "/api/deals?mode=all", nil)["deals"].([]any); len(l) != 0 {
		t.Fatal("предпросмотр записал сделки")
	}
	code, rep = dir.importDeals("app_state.json", []byte(bmExport), true)
	if code != 200 || rep["done"] != true {
		t.Fatalf("перенос: %d %v", code, rep)
	}
	all := dir.ok("GET", "/api/deals?mode=all", nil)["deals"].([]any)
	if len(all) != 5 {
		t.Fatalf("перенесено %d", len(all))
	}
	by := map[string]map[string]any{}
	for _, x := range all {
		m := x.(map[string]any)
		by[m["ext_id"].(string)] = m
	}
	s1, s2, s3, s4 := by["s1"], by["s2"], by["s3"], by["s4"]
	if s1["manager"] != "Аружан" || num(s1["paid"]) != 400_000 || num(s1["left"]) != 600_000 || len(s1["plan"].([]any)) != 1 {
		t.Errorf("s1: %v", s1)
	}
	if s1["client_id"] != "s1" || s2["client_id"] != "s1" || s3["client_id"] != "s3" {
		t.Errorf("номера клиентов: %v %v %v", s1["client_id"], s2["client_id"], s3["client_id"])
	}
	if s2["arch"] != "6+6" || num(s2["amount"]) != 500_000 || num(s2["paid"]) != 0 {
		t.Errorf("s2: %v", s2)
	}
	if s3["date"] != "2026-02-10" || s3["state"] != RefTerminated || num(s3["left"]) != 0 || num(s3["student_id"]) != sid {
		t.Errorf("s3: %v", s3)
	}
	if num(s4["paid"]) != 300_000 || s4["legacy_guess"] != true {
		t.Errorf("s4 (старая запись): %v", s4)
	}
	if by["s5"]["contract_no"] != "12" {
		t.Errorf("s5: %v", by["s5"])
	}
	// контроль данных находит старую запись, сделку без клиента и расторгнутый договор у студента в работе
	keys := map[string]int{}
	for _, x := range dir.list("/api/deals/control") {
		m := x.(map[string]any)
		keys[m["key"].(string)] = len(m["items"].([]any))
	}
	if keys["legacy"] != 2 || keys["noClient"] != 1 || keys["refundInWork"] != 1 {
		t.Errorf("контроль: %v", keys)
	}
	// правка в Qoldau защищает сделку от перезаписи; повторный перенос не дублирует
	dir.ok("PATCH", fmt.Sprintf("/api/deals/%d", num(s4["id"])), map[string]any{"note": "проверили: оплачено"})
	code, rep = dir.importDeals("app_state.json", []byte(bmExport), true)
	if code != 200 || num(rep["new"]) != 0 || num(rep["kept"]) != 1 || num(rep["update"]) != 4 {
		t.Fatalf("повторный перенос: %d %v", code, rep)
	}
	if l := dir.ok("GET", "/api/deals?mode=all", nil)["deals"].([]any); len(l) != 5 {
		t.Fatalf("после повторного переноса %d сделок", len(l))
	}
	if d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", num(s4["id"])), nil); d["note"] != "проверили: оплачено" {
		t.Fatal("повторный перенос затёр правку")
	}
	if d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", num(s3["id"])), nil); num(d["student_id"]) != sid {
		t.Fatal("повторный перенос потерял связь со студентом")
	}
	// CSV-выгрузка таблицы app_state тоже читается
	var arr []map[string]any
	json.Unmarshal([]byte(bmExport), &arr)
	inner, _ := json.Marshal(arr[0]["data"])
	csvData := "id,data,updated_at\nsingleton,\"" + strings.ReplaceAll(string(inner), `"`, `""`) + "\",2026-12-10\n"
	if code, rep := dir.importDeals("app_state.csv", []byte(csvData), false); code != 200 || num(rep["total"]) != 5 {
		t.Fatalf("CSV: %d %v", code, rep)
	}
}
