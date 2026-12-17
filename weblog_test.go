package main

import (
	"fmt"
	"testing"
)

// «Журнал сайтов» (weblog.go): страница сотрудника пишет открытый (или закрытый правилами) сайт;
// тот же сайт в пределах 2 минут не плодит строк (обновляется только заголовок); под учёткой сотрудника
// не пишется; журнал видит только директор/администратор; фильтры по сотруднику, поиску и открытым/закрытым.
func TestWebLog(t *testing.T) {
	adv := setClock(t, "2026-12-17 10:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)

	get := func(qs string) map[string]any { return dir.ok("GET", "/api/weblog"+qs, nil) }
	total := func(qs string) int { return int(get(qs)["total"].(float64)) }

	// сотрудник пишет открытый сайт
	emp["docs"].ok("POST", "/api/me/weblog", map[string]any{"host": "youtube.com", "title": "YouTube"})
	if total("") != 1 {
		t.Fatalf("после первой записи строк %d, ждали 1", total(""))
	}

	// тот же сайт в пределах 2 минут — не новая строка, только заголовок обновляется
	adv("2026-12-17 10:01:00")
	emp["docs"].ok("POST", "/api/me/weblog", map[string]any{"host": "youtube.com", "title": "YouTube — видео"})
	if total("") != 1 {
		t.Fatalf("повтор того же сайта дал %d строк, ждали 1", total(""))
	}
	if r := get("")["rows"].([]any)[0].(map[string]any); r["title"] != "YouTube — видео" {
		t.Fatalf("заголовок не обновился: %v", r["title"])
	}

	// тот же сайт позже 2 минут — уже новая строка
	adv("2026-12-17 10:05:00")
	emp["docs"].ok("POST", "/api/me/weblog", map[string]any{"host": "youtube.com", "title": "YouTube"})
	if total("") != 2 {
		t.Fatalf("тот же сайт через 5 минут должен дать новую строку: %d", total(""))
	}

	// другой сотрудник: заблокированный сайт и обычный; домен из адреса (www. убираем)
	emp["apply"].ok("POST", "/api/me/weblog", map[string]any{"host": "vk.com", "blocked": true})
	emp["apply"].ok("POST", "/api/me/weblog", map[string]any{"host": "www.mail.ru", "title": "Почта"})
	if total("") != 4 {
		t.Fatalf("всего строк %d, ждали 4", total(""))
	}

	// фильтры
	if n := total(fmt.Sprintf("?user=%d", ids["apply"])); n != 2 {
		t.Fatalf("по сотруднику apply строк %d, ждали 2", n)
	}
	if n := total("?kind=blocked"); n != 1 {
		t.Fatalf("заблокированных %d, ждали 1", n)
	}
	if n := total("?kind=open"); n != 3 {
		t.Fatalf("открытых %d, ждали 3", n)
	}
	if n := total("?q=vk"); n != 1 {
		t.Fatalf("поиск vk дал %d, ждали 1", n)
	}
	// www. убран — ищется и находится как mail.ru
	rows := get(fmt.Sprintf("?user=%d&kind=open", ids["apply"]))["rows"].([]any)
	if rows[0].(map[string]any)["host"] != "mail.ru" {
		t.Fatalf("домен записан не как mail.ru: %v", rows[0])
	}

	// под учёткой сотрудника заход не пишется (это действует директор)
	before := total("")
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", ids["docs"]), nil)
	dir.ok("POST", "/api/me/weblog", map[string]any{"host": "secret.example", "title": "x"})
	dir.ok("POST", "/api/login-as/back", nil)
	if total("") != before {
		t.Fatalf("под учёткой сотрудника запись добавилась: %d → %d", before, total(""))
	}

	// сотрудник журнал сайтов не видит
	emp["visa"].no("GET", "/api/weblog", nil)
}
