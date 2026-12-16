package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestClientUpdateOne: «Обновить» у одного компьютера — окно этого сотрудника получает просьбу, остальные
// нет. Не в сети, уже новая версия, заблокированный со старой программой, браузер — объясняем, что делать.
func TestClientUpdateOne(t *testing.T) {
	oldVer := Version
	Version = "1.19.13"
	t.Cleanup(func() { Version = oldVer })
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	poll := func(who, q string) int64 {
		t.Helper()
		return num(emp[who].ok("GET", "/api/screen/poll?"+q, nil)["upd"])
	}
	oldWin := "win=1&app=1&kiosk=0&renew=1&host=1.19.12"
	poll("docs", oldWin)
	poll("apply", oldWin)
	poll("visa", "win=1&app=1&kiosk=0&renew=1&host=1.19.13")
	poll("travel", "win=0&app=1&kiosk=1&renew=0&host=1.19.4")
	poll("study", "win=0&app=0&kiosk=0&renew=0&host=")
	upd := func(c *client, role string) (int, string) {
		t.Helper()
		st, m, _ := c.do("POST", fmt.Sprintf("/api/clients/%d/update", ids[role]), map[string]any{})
		e, _ := m["error"].(string)
		return st, e
	}
	if st, _ := upd(emp["docs"], "docs"); st != 403 {
		t.Errorf("сотрудник нажал «Обновить»: %d", st)
	}
	for role, want := range map[string]string{"visa": "последняя версия", "travel": "заблокирован", "study": "в браузере"} {
		if st, e := upd(dir, role); st != 409 || !strings.Contains(e, want) {
			t.Errorf("%s: %d %q, нужно 409 и «%s»", role, st, e, want)
		}
	}
	if st, _ := upd(dir, "docs"); st != 200 {
		t.Fatalf("старое окно не обновить по кнопке: %d", st)
	}
	if poll("docs", oldWin) == 0 {
		t.Error("окно, у которого нажали «Обновить», не получило просьбу")
	}
	if poll("apply", oldWin) != 0 {
		t.Error("просьбу получило окно, у которого «Обновить» не нажимали")
	}
	// не в сети
	setClock(t, "2026-12-16 11:10:00")
	if st, e := upd(dir, "apply"); st != 409 || !strings.Contains(e, "не в сети") {
		t.Errorf("выключенный компьютер: %d %q", st, e)
	}
	n := 0
	for _, x := range dir.ok("GET", "/api/audit", nil)["rows"].([]any) {
		if m, _ := x.(map[string]any); m != nil && m["action"] == "Обновить программу сотрудника сейчас" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("в журнале %d записей «Обновить программу сотрудника сейчас», нужна одна", n)
	}
}

// TestUpdateProgress: проценты обновления в списке. Кнопка (2%) → отсчёт у сотрудника → скачивание
// программы (сколько байт отдал сервер) → перезапуск (92%) → окно пришло новой версии (100%), это видно две
// минуты. Скачивание без кнопки (обновилось само) тоже показывает проценты.
func TestUpdateProgress(t *testing.T) {
	oldVer := Version
	Version = "1.19.13"
	t.Cleanup(func() { Version = oldVer })
	clock := setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	oldWin := "win=1&app=1&kiosk=0&renew=1&host=1.19.12"
	row := func(role string) map[string]any {
		t.Helper()
		for _, x := range dir.ok("GET", "/api/clients", nil)["clients"].([]any) {
			if m := x.(map[string]any); num(m["user_id"]) == ids[role] {
				return m
			}
		}
		t.Fatalf("%s нет в списке", role)
		return nil
	}
	pct := func(role string) (int64, string) {
		t.Helper()
		m := row(role)
		s, _ := m["stage"].(string)
		return num(m["pct"]), s
	}
	emp["docs"].ok("GET", "/api/screen/poll?"+oldWin, nil)
	if p, _ := pct("docs"); p != -1 {
		t.Fatalf("обновление не начиналось, а проценты %d", p)
	}
	if m := row("docs"); m["can"] != true || m["ver"] != "1.19.12" {
		t.Errorf("старая программа: видна версия и можно обновить: %v", m)
	}
	dir.ok("POST", fmt.Sprintf("/api/clients/%d/update", ids["docs"]), map[string]any{})
	if p, s := pct("docs"); p != 2 || !strings.Contains(s, "Жду") {
		t.Errorf("после кнопки: %d %q", p, s)
	}
	emp["docs"].ok("GET", "/api/screen/poll?"+oldWin+"&cd=15", nil)
	if p, s := pct("docs"); p != 6 || !strings.Contains(s, "15 сек") {
		t.Errorf("отсчёт у сотрудника: %d %q", p, s)
	}
	send := func(sent, total int64) {
		d := &dlCounter{ResponseWriter: httptest.NewRecorder(), ip: "127.0.0.1", total: total, n: sent - 1}
		d.Write([]byte{0})
	}
	send(500, 1000)
	if p, s := pct("docs"); p != 50 || !strings.Contains(s, "Скачивает") {
		t.Errorf("скачала половину: %d %q", p, s)
	}
	send(1000, 1000)
	if p, s := pct("docs"); p != 92 || !strings.Contains(s, "перезапускается") {
		t.Errorf("скачала всё: %d %q", p, s)
	}
	emp["docs"].ok("GET", "/api/screen/poll?"+oldWin+"&cd=20", nil) // запоздалый опрос — проценты назад не идут
	if p, _ := pct("docs"); p != 92 {
		t.Errorf("проценты пошли назад: %d", p)
	}
	emp["docs"].ok("GET", "/api/screen/poll?win=1&app=1&kiosk=0&renew=1&host=1.19.13", nil)
	if p, s := pct("docs"); p != 100 || !strings.Contains(s, "1.19.13") {
		t.Errorf("окно пришло новой версии: %d %q", p, s)
	}
	if m := row("docs"); m["kind"] != "ok" || m["can"] != false || m["ver"] != "1.19.13" {
		t.Errorf("после обновления: %v", m)
	}
	clock("2026-12-16 11:03:00")
	emp["docs"].ok("GET", "/api/screen/poll?win=1&app=1&kiosk=0&renew=1&host=1.19.13", nil)
	if p, _ := pct("docs"); p != -1 {
		t.Errorf("«Обновлено» висит дольше двух минут: %d", p)
	}
	// обновилось само, без кнопки: скачивание тоже видно; новое окно и заблокированный компьютер со старой
	// программой (её так не обновить) — без процентов
	emp["apply"].ok("GET", "/api/screen/poll?"+oldWin, nil)
	emp["travel"].ok("GET", "/api/screen/poll?win=0&app=1&kiosk=1&renew=0&host=1.19.4", nil)
	send(250, 1000)
	if p, _ := pct("apply"); p != 30 {
		t.Errorf("скачивание без кнопки: %d", p)
	}
	if p, _ := pct("docs"); p != -1 {
		t.Errorf("у компьютера с новой программой проценты от чужого скачивания: %d", p)
	}
	if p, _ := pct("travel"); p != -1 {
		t.Errorf("у заблокированного компьютера со старой программой проценты от скачивания: %d", p)
	}
	// окно не смогло обновиться — процентов нет, видна причина
	clock("2026-12-16 11:03:30")
	emp["apply"].ok("GET", "/api/screen/poll?"+oldWin+"&rerr=bad", nil)
	if m := row("apply"); num(m["pct"]) != -1 || m["err"] != "bad" || m["can"] != true {
		t.Errorf("ошибка обновления: %v", m)
	}
}
