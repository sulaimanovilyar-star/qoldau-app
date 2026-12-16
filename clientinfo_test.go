package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// TestScreenReasonsAndStaffList: директор видит, почему нет экрана сотрудника и у кого какая программа.
func TestScreenReasonsAndStaffList(t *testing.T) {
	oldVer := Version
	Version = "1.19.9" // версия сервера: окно 1.19.4 старее его
	t.Cleanup(func() { Version = oldVer })
	scrMu.Lock()
	scrs = map[int64]*scrSess{}
	scrMu.Unlock()
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	docs := ids["docs"]
	dir.ok("POST", fmt.Sprintf("/api/screen/%d/start", docs), nil)
	poll := func(q string) {
		t.Helper()
		if r := emp["docs"].ok("GET", "/api/screen/poll?"+q, nil); r["watch"] != true {
			t.Fatalf("показ не идёт: %v", r)
		}
	}
	state := func() (string, string) {
		m := dir.ok("GET", fmt.Sprintf("/api/screen/%d", docs), nil)
		return fmt.Sprint(m["state"]), fmt.Sprint(m["ver"])
	}
	appOf := func(id int64) map[string]any {
		for _, x := range dir.list("/api/users") {
			if u := x.(map[string]any); num(u["id"]) == id {
				a, _ := u["app"].(map[string]any)
				return a
			}
		}
		return nil
	}
	old := url.QueryEscape("1.19.4")
	for _, c := range []struct{ q, state, kind, ver string }{
		{"win=0&app=0&host=&kiosk=0&renew=0", "browser", "browser", ""},
		{"win=0", "browser", "browser", ""}, // страница старее этой версии сервера
		{"win=0&app=1&host=" + old + "&kiosk=0&renew=1", "old", "old", "1.19.4"},
		{"win=0&app=1&host=" + old + "&kiosk=1&renew=0", "oldkiosk", "oldkiosk", "1.19.4"},
		{"win=0&app=1&host=&kiosk=0&renew=0", "oldmanual", "oldmanual", ""},
		{"win=1&app=1&host=" + url.QueryEscape(Version) + "&kiosk=1&renew=1", "starting", "ok", Version},
	} {
		poll(c.q)
		if st, ver := state(); st != c.state || (c.ver != "" && ver != c.ver) {
			t.Errorf("%s: состояние %s (версия %s), нужно %s", c.q, st, ver, c.state)
		}
		if a := appOf(docs); a == nil || a["kind"] != c.kind || fmt.Sprint(a["ver"]) != c.ver && c.ver != "" {
			t.Errorf("%s: в «Сотрудниках» %v, нужно %s", c.q, a, c.kind)
		}
	}
	// версия окна — только цифры и точки: вредный текст не сохраняется
	poll("win=0&app=1&renew=1&host=" + url.QueryEscape(`<img src=x onerror=alert(1)>`))
	if _, ver := state(); ver != "" {
		t.Errorf("сохранилась вредная «версия»: %q", ver)
	}
	// сотрудник пропал больше чем на 2 минуты — в списке отметки нет
	setClock(t, "2026-12-16 11:03:00")
	if a := appOf(docs); a != nil {
		t.Errorf("сотрудник давно не на связи, а отметка есть: %v", a)
	}
	// директор свою программу не сообщает и в список не попадает
	dir.ok("GET", "/api/screen/poll?win=0&app=0", nil)
	if a := appOf(ids["director"]); a != nil {
		t.Errorf("директор попал в отметки: %v", a)
	}
}

// TestInstallLineOnlyAdmin: адрес сервера, папку программы и строку установки видит только администратор;
// пока администратора нет — директор. Сотрудник «Настройки» не открывает вовсе.
func TestInstallLineOnlyAdmin(t *testing.T) {
	dir, emp := setupTeam(t)
	has := func(c *client) bool {
		m := c.ok("GET", "/api/settings", nil)
		_, a := m["addresses"]
		_, b := m["base"]
		return a || b
	}
	if !has(dir) {
		t.Error("администратора нет, а директор не видит строку установки")
	}
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Строки", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, dir.srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	if has(dir) {
		t.Error("есть администратор, а директор видит адрес и папку программы")
	}
	if !has(adm) {
		t.Error("администратор не видит строку установки")
	}
	if st, _, _ := emp["docs"].do("GET", "/api/settings", nil); st != 403 {
		t.Errorf("сотрудник открыл настройки: %d", st)
	}
}

// TestRefusedColumn: колонка «Отказались (возврат)» — договоры, расторгнутые возвратом; частичный возврат
// с действующим договором туда не попадает; сотруднику список не отдаётся.
func TestRefusedColumn(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Отказ"})["id"])
	mk := func(client string) int64 {
		id := num(dir.ok("POST", "/api/deals", map[string]any{"client": client, "amount": 1_000_000, "date": "2026-12-01"})["id"])
		dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", id), map[string]any{"kind": "payment", "date": "2026-12-02", "amount": 500_000, "method": "kaspi"})
		return id
	}
	gone, partial, fine := mk("Клиент Отказ"), mk("Клиент Частично"), mk("Клиент Учится")
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/link", gone), map[string]any{"student_id": sid})
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", gone), map[string]any{"kind": "refund", "date": "2026-12-10", "amount": 400_000, "note": "передумал ехать"})
	dir.ok("POST", fmt.Sprintf("/api/deals/%d/items", partial), map[string]any{"kind": "refund", "date": "2026-12-11", "amount": 50_000, "note": "скидка"})
	dir.ok("PATCH", fmt.Sprintf("/api/deals/%d", partial), map[string]any{"refund_resolution": RefPartial})
	_ = fine
	_, _, l := dir.do("GET", "/api/deals/refused", nil)
	if len(l) != 1 {
		t.Fatalf("в колонке %d записей, нужна одна (расторгнутый договор): %v", len(l), l)
	}
	x := l[0].(map[string]any)
	if num(x["deal_id"]) != gone || num(x["student_id"]) != sid || x["name"] != "Студент Отказ" || num(x["refund"]) != 400_000 || x["date"] != "2026-12-10" || x["reason"] == "" {
		t.Errorf("запись колонки: %v", x)
	}
	if st, _, _ := emp["docs"].do("GET", "/api/deals/refused", nil); st != 403 {
		t.Errorf("сотрудник получил список отказавшихся с суммами: %d", st)
	}
}

// TestCRMOnlyAdmin: CRM видит только администратор (решение администратора); пока администратора нет — директор.
// Продажники, РОП и директор при администраторе CRM не открывают, пункта меню у них нет.
func TestCRMOnlyAdmin(t *testing.T) {
	dir, _ := setupTeam(t)
	crmStaffOpen = false
	t.Cleanup(func() { crmStaffOpen = true })
	login := func(lg, role, pass string) *client {
		dir.ok("POST", "/api/users", map[string]any{"login": lg, "name": "Проверка " + lg, "role": role, "password": pass})
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": lg, "password": pass})
		return c
	}
	sales, rop := login("usales", "sales", "Sales-pass-2026"), login("urop", "rop", "Rop-pass-2026x")
	can := func(c *client) (int, bool) {
		st, _, _ := c.do("GET", "/api/crm/me", nil)
		return st, c.ok("GET", "/api/meta", nil)["crm"] == true
	}
	if st, menu := can(dir); st != 200 || !menu {
		t.Errorf("администратора нет — директор должен видеть CRM: %d %v", st, menu)
	}
	adm := login("adm", "admin", "Adm-test-2026x")
	for name, c := range map[string]*client{"директор": dir, "продажник": sales, "РОП": rop} {
		if st, menu := can(c); st != 403 || menu {
			t.Errorf("%s видит CRM: ответ %d, пункт меню %v", name, st, menu)
		}
	}
	if st, menu := can(adm); st != 200 || !menu {
		t.Errorf("администратор не видит CRM: %d %v", st, menu)
	}
}

// TestClientsList: список компьютеров сотрудников — «ПК-N» по порядку первого входа, адрес, версия, отметка.
// Выключенные остаются в списке с той версией, что была. Видит администратор (а пока его нет — директор);
// сотрудники — нет.
func TestClientsList(t *testing.T) {
	oldVer := Version
	Version = "1.19.9"
	t.Cleanup(func() { Version = oldVer })
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	emp["docs"].ok("GET", "/api/screen/poll?win=1&app=1&kiosk=0&renew=1&host=1.19.9", nil)
	emp["visa"].ok("GET", "/api/screen/poll?win=0&app=1&kiosk=1&renew=0&host=1.19.4", nil)
	cl := dir.ok("GET", "/api/clients", nil)["clients"].([]any)
	if len(cl) != 2 {
		t.Fatalf("на связи %d компьютеров, нужно 2: %v", len(cl), cl)
	}
	first, second := cl[0].(map[string]any), cl[1].(map[string]any)
	if num(first["user_id"]) != ids["docs"] || num(first["no"]) != 1 || first["kind"] != "ok" || first["screen"] != true || first["online"] != true || first["login"] != "udocs" {
		t.Errorf("ПК-1 — первый вошедший, с новой программой: %v", first)
	}
	if num(second["user_id"]) != ids["visa"] || num(second["no"]) != 2 || second["kind"] != "oldkiosk" || second["ver"] != "1.19.4" || second["screen"] != false || second["ip"] != "127.0.0.1" || second["kiosk"] != true {
		t.Errorf("ПК-2 — заблокированный со старой программой: %v", second)
	}
	if st, _, _ := emp["docs"].do("GET", "/api/clients", nil); st != 403 {
		t.Errorf("сотрудник видит список компьютеров: %d", st)
	}
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Списка", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, dir.srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	if st, _, _ := dir.do("GET", "/api/clients", nil); st != 403 {
		t.Errorf("есть администратор, а директор видит список компьютеров: %d", st)
	}
	if st, _, _ := adm.do("GET", "/api/clients", nil); st != 200 {
		t.Errorf("администратор не видит список компьютеров: %d", st)
	}
	// давно не на связи — в списке остаются: «не в сети», с версией и временем, когда были
	setClock(t, "2026-12-16 11:05:00")
	cl = adm.ok("GET", "/api/clients", nil)["clients"].([]any)
	if len(cl) != 2 {
		t.Fatalf("выключенные компьютеры пропали из списка: %v", cl)
	}
	for _, x := range cl {
		m := x.(map[string]any)
		if m["online"] != false || m["kind"] != "" || m["seen"] != "2026-12-16 11:00:00" || m["can"] != false || num(m["pct"]) != -1 {
			t.Errorf("выключенный компьютер: %v", m)
		}
	}
	if m := cl[1].(map[string]any); m["ver"] != "1.19.4" || m["kiosk"] != true {
		t.Errorf("у выключенного видна версия, что была: %v", m)
	}
	// снова вошёл — тот же номер; уволенного в списке нет
	emp["visa"].ok("GET", "/api/screen/poll?win=1&app=1&kiosk=0&renew=1&host=1.19.9", nil)
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["docs"]), map[string]any{"active": false})
	cl = adm.ok("GET", "/api/clients", nil)["clients"].([]any)
	if len(cl) != 1 {
		t.Fatalf("уволенный сотрудник в списке компьютеров: %v", cl)
	}
	if m := cl[0].(map[string]any); num(m["no"]) != 2 || m["online"] != true || m["kind"] != "ok" || m["ver"] != "1.19.9" {
		t.Errorf("снова на связи, номер прежний, версия новая: %v", m)
	}
}

// TestClientsUpdateNow: «Обновить все» — окно со старой программой или страницей, которая ждёт, пока
// сотрудник освободится, получает upd (номер просьбы: страница выполняет её один раз); окно с новой
// программой — нет. Окно, которое уже не смогло обновиться, по новому нажатию пробует снова. Причина
// ошибки видна администратору одной строкой. Нажать может только администратор.
func TestClientsUpdateNow(t *testing.T) {
	oldVer := Version
	Version = "1.19.11"
	t.Cleanup(func() { Version = oldVer })
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	poll := func(who, q string) bool {
		t.Helper()
		return num(emp[who].ok("GET", "/api/screen/poll?"+q, nil)["upd"]) > 0
	}
	oldWin := "win=1&app=1&kiosk=0&renew=1&host=1.19.10"
	newWin := "win=1&app=1&kiosk=0&renew=1&host=1.19.11"
	bad := url.QueryEscape("не скачалась программа с сервера:\n\tсервер ответил 500 " + strings.Repeat("ж", 300))
	if poll("docs", oldWin) || poll("visa", newWin+"&wait=1") {
		t.Fatal("upd без нажатия «Обновить у всех сейчас»")
	}
	poll("apply", oldWin+"&rerr="+bad)
	if st, _, _ := emp["docs"].do("POST", "/api/clients/update", map[string]any{}); st != 403 {
		t.Errorf("сотрудник нажал «Обновить у всех»: %d", st)
	}
	r := dir.ok("POST", "/api/clients/update", map[string]any{})
	if num(r["n"]) != 3 {
		t.Errorf("обновлять надо троих (два старых окна и ждущую страницу), а насчитано %v", r["n"])
	}
	for _, c := range []struct {
		who, q string
		want   bool
	}{
		{"docs", oldWin, true},                   // старая программа
		{"visa", newWin + "&wait=1", true},       // программа новая, но страница ждёт, пока сотрудник освободится
		{"visa", newWin, false},                  // уже обновился
		{"apply", oldWin + "&rerr=" + bad, true}, // не смогло обновиться: по новому нажатию — ещё раз (страница — один раз за нажатие)
	} {
		if got := poll(c.who, c.q); got != c.want {
			t.Errorf("%s %s: upd=%v, нужно %v", c.who, c.q, got, c.want)
		}
	}
	var apply map[string]any
	for _, x := range dir.ok("GET", "/api/clients", nil)["clients"].([]any) {
		if m := x.(map[string]any); num(m["user_id"]) == ids["apply"] {
			apply = m
		}
	}
	if e, _ := apply["err"].(string); !strings.HasPrefix(e, "не скачалась программа с сервера: сервер ответил 500") || strings.ContainsAny(e, "\n\t") || len([]rune(e)) > 200 {
		t.Errorf("причина ошибки в списке: %q", apply["err"])
	}
	// через 5 минут команда больше не действует
	setClock(t, "2026-12-16 11:06:00")
	if poll("docs", oldWin) {
		t.Error("upd спустя 5 минут после нажатия")
	}
}
