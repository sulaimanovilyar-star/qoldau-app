package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// CRM: кто входит, роли, «только свои», корзина, журнал, файлы, «что изменилось».
func TestCRM(t *testing.T) {
	dir, emp := setupTeam(t)
	srv := dir.srv
	mk := func(login, name, role string) *client {
		dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": role, "password": "pass-" + login})
		c := newClient(t, srv)
		c.ok("POST", "/api/login", map[string]string{"login": login, "password": "pass-" + login})
		return c
	}
	asel := mk("asel", "Асель", "sales")
	bek := mk("bek", "Бек", "sales")
	rop := mk("rop1", "Руслан", "rop")

	// не продажи — CRM закрыта; без входа — тоже
	emp["docs"].no("GET", "/api/crm/me", nil)
	newClient(t, srv).no("GET", "/api/crm/docs/deals", nil)

	roleOf := func(c *client) string { return c.ok("GET", "/api/crm/me", nil)["crmRole"].(string) }
	if roleOf(dir) != "admin" || roleOf(rop) != "head" || roleOf(asel) != "manager" {
		t.Fatal("роли CRM должны браться из должности Qoldau")
	}
	me := asel.ok("GET", "/api/crm/me", nil)
	if me["mgr"] != "Асель" || !strings.HasPrefix(me["id"].(string), "u") {
		t.Fatalf("me: %v", me)
	}

	// запись и чтение; by/updBy ставит сервер
	asel.ok("PUT", "/api/crm/docs/clients/c1", map[string]any{"name": "Клиент Асель", "manager": "Асель", "by": "u999"})
	asel.ok("PUT", "/api/crm/docs/deals/d1", map[string]any{"title": "Сделка Асель", "manager": "Асель", "client": "c1", "amount": 100})
	bek.ok("PUT", "/api/crm/docs/deals/d2", map[string]any{"title": "Сделка Бек", "manager": "Бек", "amount": 200})
	bek.ok("PUT", "/api/crm/docs/notes/n2", map[string]any{"ref": "deals/d2", "text": "звонил"})
	docs := dir.ok("GET", "/api/crm/docs/clients", nil)["docs"].([]any)
	c1 := docs[0].(map[string]any)["data"].(map[string]any)
	if c1["by"] != me["id"] {
		t.Fatalf("by должен ставить сервер, а не окно: %v", c1["by"])
	}

	// неверные адреса и разделы
	asel.no("PUT", "/api/crm/docs/hack/x", map[string]any{})
	asel.no("PUT", "/api/crm/docs/deals/a..b", map[string]any{})
	asel.no("GET", "/api/crm/docs/users", nil)

	// менеджер не удаляет сделки и не меняет настройки; руководитель удаляет
	asel.no("DELETE", "/api/crm/docs/deals/d2", nil)
	asel.no("PUT", "/api/crm/docs/settings/team", map[string]any{"ownOnly": false})
	asel.ok("PUT", "/api/crm/docs/settings/dupign", map[string]any{"list": []string{}})

	// пока «только свои» выключено — Асель видит обе сделки
	n := func(c *client, col string) int { return len(c.ok("GET", "/api/crm/docs/"+col, nil)["docs"].([]any)) }
	if n(asel, "deals") != 2 {
		t.Fatal("без «только свои» менеджер видит все сделки")
	}
	dir.ok("PUT", "/api/crm/docs/settings/team", map[string]any{"list": []any{}, "ownOnly": true})
	if n(asel, "deals") != 1 || n(asel, "notes") != 0 || n(bek, "deals") != 1 || n(rop, "deals") != 2 {
		t.Fatal("«только свои»: менеджер должен видеть только свои сделки и историю к ним")
	}
	if n(asel, "clients") != 1 {
		t.Fatal("контакт своей сделки менеджер видит")
	}
	asel.no("PUT", "/api/crm/docs/deals/d2", map[string]any{"title": "чужая", "manager": "Асель"})

	// «что изменилось»: чужая запись приходит как удалённая
	seq := int(dir.ok("GET", "/api/crm/docs/deals", nil)["seq"].(float64))
	bek.ok("PUT", "/api/crm/docs/deals/d2", map[string]any{"title": "Сделка Бек 2", "manager": "Бек"})
	ch := asel.ok("GET", fmt.Sprintf("/api/crm/changes?since=%d", seq), nil)["items"].([]any)
	if len(ch) != 1 || ch[0].(map[string]any)["deleted"] != true || ch[0].(map[string]any)["data"] != nil {
		t.Fatalf("чужое изменение не должно раскрываться: %v", ch)
	}
	ch = dir.ok("GET", fmt.Sprintf("/api/crm/changes?since=%d", seq), nil)["items"].([]any)
	if len(ch) != 1 || ch[0].(map[string]any)["data"].(map[string]any)["title"] != "Сделка Бек 2" {
		t.Fatalf("директор видит изменение: %v", ch)
	}
	rop.ok("DELETE", "/api/crm/docs/deals/d2", nil)
	ch = dir.ok("GET", fmt.Sprintf("/api/crm/changes?since=%d", seq), nil)["items"].([]any)
	if len(ch) != 1 || ch[0].(map[string]any)["deleted"] != true {
		t.Fatalf("удаление должно прийти как deleted: %v", ch)
	}

	// журнал: свой день — можно, чужой — нет; менеджеру корзину не видно
	asel.ok("PUT", "/api/crm/docs/audit/2026-12-15_"+me["id"].(string), map[string]any{"day": "2026-12-15", "items": []any{}})
	asel.no("PUT", "/api/crm/docs/audit/2026-12-15_u1", map[string]any{"day": "2026-12-15"})
	asel.ok("PUT", "/api/crm/docs/trash/t1", map[string]any{"col": "tasks", "at": 1})
	dir.ok("PUT", "/api/crm/docs/trash/t2", map[string]any{"col": "tasks", "at": 1})
	if n(asel, "trash") != 0 || n(dir, "trash") != 2 || n(asel, "audit") != 1 {
		t.Fatal("корзина и журнал менеджеру не видны (кроме своего журнала)")
	}
	asel.ok("DELETE", "/api/crm/docs/trash/t1", nil) // «Отменить» своё удаление
	asel.no("DELETE", "/api/crm/docs/trash/t2", nil)

	// сотрудники Qoldau для CRM
	ppl := asel.list("/api/crm/users?q=бе")
	if len(ppl) != 1 || ppl[0].(map[string]any)["name"] != "Бек" {
		t.Fatalf("поиск сотрудников: %v", ppl)
	}

	// файлы: загрузка, выдача, чужие типы отклоняются
	up := func(c *client, ct string, body []byte) (int, map[string]any) {
		req, _ := http.NewRequest("POST", srv.URL+"/api/crm/assets", bytes.NewReader(body))
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", ct)
		res, err := c.h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		m := map[string]any{}
		b, _ := io.ReadAll(res.Body)
		json.Unmarshal(b, &m)
		return res.StatusCode, m
	}
	if code, _ := up(asel, "text/html", []byte("<script>")); code == 200 {
		t.Fatal("HTML как файл карточки принимать нельзя")
	}
	code, f := up(asel, "application/pdf", []byte("%PDF-1.4 crm"))
	if code != 200 {
		t.Fatalf("загрузка: %d %v", code, f)
	}
	get := func(c *client, url string) (int, string, http.Header) {
		res, err := c.h.Get(srv.URL + url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	if code, body, h := get(bek, f["url"].(string)); code != 200 || body != "%PDF-1.4 crm" || h.Get("Content-Type") != "application/pdf" {
		t.Fatalf("выдача файла: %d %q %v", code, body, h)
	}
	if code, _, _ := get(newClient(t, srv), f["url"].(string)); code == 200 {
		t.Fatal("файл без входа отдавать нельзя")
	}
	if code, _, _ := get(emp["docs"], f["url"].(string)); code == 200 {
		t.Fatal("файл CRM не продажам отдавать нельзя")
	}
	bek.no("DELETE", "/api/crm/assets/"+f["id"].(string), nil)
	asel.ok("DELETE", "/api/crm/assets/"+f["id"].(string), nil)

	// страница CRM открывается в рамке своего сервера
	_, page, h := get(asel, "/crm/")
	if !strings.Contains(page, `src="host.js"`) || h.Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Fatalf("/crm/: %v", h)
	}
	if _, _, h := get(asel, "/"); h.Get("X-Frame-Options") != "DENY" {
		t.Fatal("главная страница по-прежнему не открывается в рамке")
	}
}
