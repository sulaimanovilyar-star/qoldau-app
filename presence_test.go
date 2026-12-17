package main

import (
	"fmt"
	"testing"
)

// «В сети» и «был в сети» в списке «Сотрудники» (presence.go, hUsers):
//   - обычный запрос сотрудника обновляет его last_seen;
//   - под учёткой сотрудника (login-as) last_seen сотрудника НЕ меняется (это действует директор);
//   - «в сети» — пока запрос был недавно, потом гаснет;
//   - сотрудникам список (и отметка «в сети») не виден.
func TestPresence(t *testing.T) {
	adv := setClock(t, "2026-12-17 10:00:00")

	// чистая функция
	if presenceOnline("") {
		t.Fatal("пустой last_seen — не в сети")
	}
	if !presenceOnline("2026-12-17 09:59:30") {
		t.Fatal("30 секунд назад — должен быть в сети")
	}
	if presenceOnline("2026-12-17 09:58:00") {
		t.Fatal("2 минуты назад — не в сети")
	}

	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)

	lastSeen := func(id int64) string {
		var s string
		db.QueryRow(`SELECT last_seen FROM users WHERE id=?`, id).Scan(&s)
		return s
	}
	online := func(id int64) bool {
		for _, x := range dir.list("/api/users") {
			u := x.(map[string]any)
			if num(u["id"]) == id {
				b, _ := u["online"].(bool)
				return b
			}
		}
		t.Fatalf("сотрудник %d не найден в списке", id)
		return false
	}

	// обычный запрос сотрудника (позже чем через минуту после входа) ставит отметку «в сети»
	adv("2026-12-17 10:02:00")
	emp["docs"].ok("GET", "/api/meta", nil)
	if ls := lastSeen(ids["docs"]); ls == "" {
		t.Fatal("после запроса сотрудника его last_seen пуст")
	}
	if !online(ids["docs"]) {
		t.Fatal("сотрудник только что обращался — должен быть в сети")
	}

	// прошло больше окна без запросов — уже не в сети
	adv("2026-12-17 10:05:00")
	if online(ids["docs"]) {
		t.Fatal("через 3 минуты без запросов сотрудник не в сети")
	}

	// под учёткой сотрудника (login-as) его last_seen не трогаем: это действует директор
	before := lastSeen(ids["docs"])
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", ids["docs"]), nil)
	adv("2026-12-17 10:08:00")
	dir.ok("GET", "/api/meta", nil) // запрос идёт как «докс», но as_by — отметку сотрудника не меняет
	if ls := lastSeen(ids["docs"]); ls != before {
		t.Fatalf("под учёткой сотрудника его last_seen изменился: %q → %q", before, ls)
	}
	dir.ok("POST", "/api/login-as/back", nil)

	// сотрудник список сотрудников (и чужую отметку «в сети») не видит
	emp["apply"].no("GET", "/api/users", nil)
}
