package main

// Двойные нажатия везде: каждое действие, которое создаёт запись или деньги, нажимается
// 6 раз одновременно (медленная сеть) и 2 раза подряд (двойной щелчок). Запись должна появиться одна.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

// fire: n одинаковых запросов; сразу — все одновременно, иначе — один за другим с паузой gap.
func fire(c *client, method, path string, body any, n int, together bool, gap time.Duration) []int {
	b, _ := json.Marshal(body)
	one := func() int {
		req, _ := http.NewRequest(method, c.srv.URL+path, bytes.NewReader(b))
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", "application/json")
		res, err := c.h.Do(req)
		if err != nil {
			return 0
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res.StatusCode
	}
	out := make([]int, n)
	if !together {
		for i := range out {
			out[i] = one()
			time.Sleep(gap)
		}
		return out
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			out[i] = one()
		}(i)
	}
	close(start)
	wg.Wait()
	return out
}

func tableCount(t string) int {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM ` + t).Scan(&n)
	return n
}

type dblCase struct {
	name, table string
	who         *client
	method      string
	path        func(k int) string
	body        func(k int) any
}

func doubleClickCases(t *testing.T) []dblCase {
	dir, emp := setupTeam(t)
	srv := dir.srv
	for _, ro := range []string{"sales", "teacher"} {
		dir.ok("POST", "/api/users", map[string]any{"login": "u" + ro, "name": "Сотрудник " + ro, "role": ro, "password": "pass" + ro + "-2026"})
		c := newClient(t, srv)
		c.ok("POST", "/api/login", map[string]string{"login": "u" + ro, "password": "pass" + ro + "-2026"})
		emp[ro] = c
	}
	ids := teamIDs(t, dir)
	fix := func(p string) func(int) string { return func(int) string { return p } }
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Нажатий"})["id"])
	myDeal := num(emp["sales"].ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Нажатий", "amount": 10_000_000, "date": "2026-12-15"})["id"])
	dirDeal := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент Директора", "amount": 10_000_000, "date": "2026-12-15"})["id"])
	dir.ok("POST", "/api/finance/moves", map[string]any{"kind": "open", "date": "2026-11-01", "to": "kaspi", "amount": 10_000_000})
	return []dblCase{
		{"студент (сотрудник)", "students", emp["docs"], "POST", fix("/api/students"), func(k int) any { return map[string]any{"name": fmt.Sprintf("Двойной Студент %d", k)} }},
		{"комментарий к студенту", "comments", emp["docs"], "POST", fix(fmt.Sprintf("/api/students/%d/comments", sid)), func(k int) any { return map[string]any{"text": fmt.Sprintf("комментарий %d", k)} }},
		{"задача (директор)", "tasks", dir, "POST", fix("/api/tasks"), func(k int) any {
			return map[string]any{"title": fmt.Sprintf("Двойная задача %d", k), "assignee_id": ids["docs"]}
		}},
		{"запись в ленте", "feed_posts", emp["docs"], "POST", fix("/api/feed"), func(k int) any { return map[string]any{"body": fmt.Sprintf("запись %d", k)} }},
		{"сделка продажника", "deals", emp["sales"], "POST", fix("/api/my/deals"), func(k int) any {
			return map[string]any{"client": fmt.Sprintf("Двойной Клиент %d", k), "amount": 100000, "date": "2026-12-15"}
		}},
		{"оплата продажника", "deal_payments", emp["sales"], "POST", fix(fmt.Sprintf("/api/my/deals/%d/items", myDeal)), func(k int) any {
			return map[string]any{"kind": "payment", "date": "2026-12-15", "amount": 1000 + k}
		}},
		{"клиент продажника", "sales_clients", emp["sales"], "POST", fix("/api/my/clients"), func(k int) any { return map[string]any{"name": fmt.Sprintf("Клиент Сборщика %d", k)} }},
		{"ученик курсов", "lang_students", emp["teacher"], "POST", fix("/api/teaching/students"), func(k int) any {
			return map[string]any{"name": fmt.Sprintf("Ученик Двойной %d", k), "phone": fmt.Sprintf("+770000%05d", k)}
		}},
		{"группа вылета", "groups_", emp["travel"], "POST", fix("/api/groups"), func(k int) any { return map[string]any{"name": fmt.Sprintf("Рейс %d", k), "route": "ALA-PEK"} }},
		{"расход", "expenses", dir, "POST", fix("/api/expenses"), func(k int) any {
			rid := receipt(dir)
			return map[string]any{"date": "2026-12-08", "category": "Аренда", "amount": 4000 + k, "note": "двойной", "files": []int64{rid}}
		}},
		{"перевод между счетами", "fin_moves", dir, "POST", fix("/api/finance/moves"), func(k int) any {
			return map[string]any{"kind": "move", "date": "2026-12-10", "from": "kaspi", "to": "bank", "amount": 1000 + k}
		}},
		{"выплата зарплаты", "salary_payments", dir, "POST", fix("/api/payroll/pay"), func(k int) any {
			return map[string]any{"user_id": ids["docs"], "month": "2026-12", "amount": 1000 + k, "paid_on": "2026-12-08"}
		}},
		{"сделка директора", "deals", dir, "POST", fix("/api/deals"), func(k int) any {
			return map[string]any{"client": fmt.Sprintf("Клиент Д %d", k), "amount": 1000, "date": "2026-12-01"}
		}},
		{"оплата у директора", "deal_payments", dir, "POST", fix(fmt.Sprintf("/api/deals/%d/items", dirDeal)), func(k int) any {
			return map[string]any{"kind": "payment", "date": "2026-12-15", "amount": 2000 + k}
		}},
		{"партнёр", "partners", dir, "POST", fix("/api/partners"), func(k int) any {
			return map[string]any{"program": "Бакалавриат", "name": fmt.Sprintf("Университет %d", k), "city": "Ухань"}
		}},
		{"группа курсов", "lang_groups", dir, "POST", fix("/api/teaching/groups"), func(k int) any { return map[string]any{"name": fmt.Sprintf("HSK %d", k)} }},
		{"сотрудник в зарплате продаж", "sp_staff", dir, "POST", fix("/api/salespay/staff"), func(k int) any { return map[string]any{"name": fmt.Sprintf("Продажник Двойной %d", k)} }},
		{"отдел в зарплате продаж", "sp_depts", dir, "POST", fix("/api/salespay/depts"), func(k int) any { return map[string]any{"name": fmt.Sprintf("Отдел %d", k)} }},
	}
}

// TestDoubleClickEverywhere: 6 одинаковых нажатий сразу и 2 подряд дают одну запись; другой сотрудник
// и то же самое через несколько секунд — проходят; неудачная попытка повтору не мешает.
func TestDoubleClickEverywhere(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	cases := doubleClickCases(t)
	old := repeatWindow
	repeatWindow = 5 * time.Second
	defer func() { repeatWindow = old }()
	k := 0
	for _, c := range cases {
		for _, mode := range []string{"сразу", "подряд"} {
			k++
			before := tableCount(c.table)
			var st []int
			if mode == "сразу" {
				st = fire(c.who, c.method, c.path(k), c.body(k), 6, true, 0)
			} else {
				st = fire(c.who, c.method, c.path(k), c.body(k), 2, false, 150*time.Millisecond)
			}
			okN, dup := 0, 0
			for _, s := range st {
				switch s {
				case 200:
					okN++
				case 409:
					dup++
				}
			}
			if grew := tableCount(c.table) - before; grew != 1 || okN != 1 || okN+dup != len(st) {
				t.Errorf("%s, %s: ответы %v, записей %d — нужна ровно одна", c.name, mode, st, grew)
			}
		}
	}
	// через несколько секунд такая же запись — уже не повтор, а новая
	repeatWindow = 300 * time.Millisecond
	c := cases[0]
	k++
	before := tableCount(c.table)
	st := fire(c.who, c.method, c.path(k), c.body(k), 2, false, 400*time.Millisecond)
	if grew := tableCount(c.table) - before; grew != 2 || st[0] != 200 || st[1] != 200 {
		t.Errorf("та же запись через паузу: ответы %v, записей %d — нужны обе", st, grew)
	}
	// неудачная попытка не считается: повтор получает свою ошибку, а не «уже сделано»
	repeatWindow = 5 * time.Second
	dir := cases[0].who // сотрудник документов: свою неудачу повторяет сам
	before = tableCount("students")
	if st := fire(dir, "POST", "/api/students", map[string]any{"name": ""}, 2, false, 50*time.Millisecond); st[0] != 400 || st[1] != 400 {
		t.Errorf("пустое имя дважды: %v — оба раза нужен отказ 400, а не «уже сделано»", st)
	}
	if tableCount("students") != before {
		t.Error("пустое имя записалось")
	}
}

// TestDoubleClickOtherUsers: одинаковые данные от двух разных сотрудников — две разные записи.
func TestDoubleClickOtherUsers(t *testing.T) {
	dir, emp := setupTeam(t)
	old := repeatWindow
	repeatWindow = 5 * time.Second
	defer func() { repeatWindow = old }()
	before := tableCount("students")
	body := map[string]any{"name": "Одинаковое Имя"}
	a := fire(emp["docs"], "POST", "/api/students", body, 1, false, 0)
	b := fire(dir, "POST", "/api/students", body, 1, false, 0)
	if a[0] != 200 || b[0] != 200 || tableCount("students")-before != 2 {
		t.Errorf("два сотрудника с одинаковыми данными: %v %v", a, b)
	}
}

// TestSlowBodyHoldsNoQueue: сотрудник шлёт данные «Вернуть» по своему студенту или оплаты по своей сделке
// по байту и не заканчивает.
// Пока он «висит», действия других с этим студентом и договором не должны его ждать.
func TestSlowBodyHoldsNoQueue(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	dir.ok("POST", "/api/users", map[string]any{"login": "usales", "name": "Сотрудник sales", "role": "sales", "password": "passsales-2026"})
	emp["sales"] = newClient(t, dir.srv)
	emp["sales"].ok("POST", "/api/login", map[string]string{"login": "usales", "password": "passsales-2026"})
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Очереди"})["id"])
	did := num(emp["sales"].ok("POST", "/api/my/deals", map[string]any{"client": "Клиент Очереди", "amount": 1_000_000, "date": "2026-12-15"})["id"])
	u, _ := url.Parse(dir.srv.URL)
	cookieOf := func(c *client) string {
		s := ""
		for _, x := range c.h.Jar.Cookies(u) {
			s += x.Name + "=" + x.Value + "; "
		}
		return s
	}
	cases := []struct {
		who              *client
		slow, victimPath string
		victimBody       any
	}{
		{emp["docs"], fmt.Sprintf("/api/students/%d/return", sid), fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": 1}},
		{emp["sales"], fmt.Sprintf("/api/my/deals/%d/items", did), fmt.Sprintf("/api/deals/%d/items", did), map[string]any{"kind": "payment", "date": "2026-12-15", "amount": 1000}},
	}
	for _, c := range cases {
		conn, err := net.Dial("tcp", u.Host)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nCookie: %s\r\nX-Qoldau: 1\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n{", c.slow, u.Host, cookieOf(c.who))
		time.Sleep(300 * time.Millisecond) // медленный запрос уже у обработчика и ждёт остальные данные
		got := make(chan []int, 1)
		go func() { got <- fire(dir, "POST", c.victimPath, c.victimBody, 1, false, 0) }()
		select {
		case st := <-got:
			if st[0] == 0 {
				t.Errorf("%s: действие директора оборвалось", c.victimPath)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("медленные данные %s держат очередь: %s ждёт больше 5 секунд", c.slow, c.victimPath)
		}
		conn.Close()
	}
}

// TestClientSendOnce: «Передать клиента сборщику», нажатое 6 раз сразу, создаёт одного студента.
func TestClientSendOnce(t *testing.T) {
	setClock(t, "2026-12-15 10:00:00")
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	old := repeatWindow
	repeatWindow = 5 * time.Second
	defer func() { repeatWindow = old }()
	seller := addSeller(t, dir, "asel", "Асель Тестова")
	cid := num(seller.ok("POST", "/api/my/clients", map[string]any{"name": "Клиент Двух Нажатий", "wish": "общежитие"})["id"])
	for _, typ := range []string{"contract", "receipt"} {
		code, m := seller.uploadFile("/api/attachments", typ+".pdf", []byte("%PDF-1.4 тест"))
		if code != 200 {
			t.Fatalf("загрузка: %d %v", code, m)
		}
		seller.ok("POST", fmt.Sprintf("/api/my/clients/%d/files", cid), map[string]any{"attachment_id": num(m["id"]), "type": typ})
	}
	before := tableCount("students")
	st := fire(seller, "POST", fmt.Sprintf("/api/my/clients/%d/send", cid), nil, 6, true, 0)
	if n := tableCount("students") - before; n != 1 {
		t.Errorf("6 нажатий «Передать» сразу: ответы %v, студентов %d — нужен один", st, n)
	}
}
