package main

import (
	"fmt"
	"testing"
)

// «Вузы-партнёры» (Iliyar, 2026-12-19): карточка — программа обучения; директор и администратор ведут, отдел продаж
// только смотрит (с ценой, фото и видео), остальным — лишь вуз, город, программа и срок для заявки в вуз.
func TestPartnerCards(t *testing.T) {
	dir, emp := setupTeam(t)
	login := func(login, role string) *client {
		dir.ok("POST", "/api/users", map[string]any{"login": login, "name": "Сотрудник " + login, "role": role, "password": "Pass-" + login + "-26"})
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": login, "password": "Pass-" + login + "-26"})
		return c
	}
	sales, rop, admin := login("prodag", "sales"), login("ropov", "rop"), login("adminov", "admin")
	card := map[string]any{"program": "Бакалавриат: компьютерные науки", "name": "Тестовый вуз", "city": "Ухань", "price": "3 500 000", "deadline": "2027-03-15",
		"specialties": "Программист\nАналитик", "about": "Английский язык", "contact": "Ли", "commission": "10%"}
	// программа, вуз и город обязательны
	for _, k := range []string{"program", "name", "city"} {
		c := map[string]any{}
		for x, v := range card {
			c[x] = v
		}
		c[k] = " "
		dir.no("POST", "/api/partners", c)
	}
	pid := num(dir.ok("POST", "/api/partners", card)["id"])
	path := fmt.Sprintf("/api/partners/%d", pid)
	card["price"] = "3 700 000"
	admin.ok("PATCH", path, card)

	code, f := dir.uploadFile("/api/attachments", "kampus.png", []byte("\x89PNG\r\n\x1a\nкампус"))
	if code != 200 {
		t.Fatalf("фото не загрузилось: %d %v", code, f)
	}
	aid := num(f["id"])
	file := fmt.Sprintf("/api/attachments/%d", aid)
	sales.no("POST", path+"/media", map[string]any{"attachment_id": aid})
	dir.ok("POST", path+"/media", map[string]any{"attachment_id": aid})
	dir.no("POST", path+"/media", map[string]any{"attachment_id": aid}) // второй раз тот же файл не прикрепить
	_, pdf := dir.uploadFile("/api/attachments", "dogovor.pdf", []byte("%PDF-1.4 тест"))
	dir.no("POST", path+"/media", map[string]any{"attachment_id": num(pdf["id"])}) // в карточку только фото и видео

	for who, c := range map[string]*client{"продажник": sales, "РОП": rop} {
		p := c.list("/api/partners")[0].(map[string]any)
		if m := p["media"].([]any); p["program"] != "Бакалавриат: компьютерные науки" || p["price"] != "3 700 000" || p["about"] != "Английский язык" || len(m) != 1 || m[0].(map[string]any)["kind"] != "image" {
			t.Fatalf("%s: карточка %v", who, p)
		}
		if p["contact"] != nil || p["commission"] != nil {
			t.Fatalf("%s: контакты и комиссия убраны: %v", who, p)
		}
		// фото — как загрузили, без водяного знака: его показывают клиенту
		if st, b := c.raw(file, "image"); st != 200 || string(b) != "\x89PNG\r\n\x1a\nкампус" {
			t.Fatalf("%s: фото %d, %d байт", who, st, len(b))
		}
		c.no("POST", "/api/partners", card)
		c.no("PATCH", path, card)
		c.no("DELETE", path, nil)
		c.no("DELETE", path+fmt.Sprintf("/media/%d", aid), nil)
	}
	visa := emp["visa"]
	if p := visa.list("/api/partners")[0].(map[string]any); p["name"] != "Тестовый вуз" || p["price"] != nil || p["about"] != nil || len(p["media"].([]any)) != 0 {
		t.Fatalf("не отдел продаж видит лишнее: %v", p)
	}
	if c, _, _ := visa.do("GET", file, nil); c != 404 {
		t.Fatalf("не отдел продаж открывает фото: %d", c)
	}
	dir.ok("DELETE", path+fmt.Sprintf("/media/%d", aid), nil)
	if c, _, _ := sales.do("GET", file, nil); c != 404 {
		t.Fatalf("убранное фото всё ещё открывается: %d", c)
	}

	// у вуза две программы: срок заявки берётся из той же программы, без программы — из первой
	dir.ok("POST", "/api/partners", map[string]any{"program": "Магистратура", "name": "Тестовый вуз", "city": "Ухань", "deadline": "2027-05-01"})
	for prog, want := range map[string]string{"магистратура": "2027-05-01", "": "2027-03-15", "Другая": "2027-03-15"} {
		if id, dl := partnerByName(db, " тестовый ВУЗ ", prog); id == 0 || dl != want {
			t.Fatalf("срок для «%s»: %d %s, ждали %s", prog, id, dl, want)
		}
	}
	// карточка, заполненная до 19.12.2026: название программы — первая из списка
	db.Exec(`INSERT INTO partners(name,programs,created_at) VALUES('Старый вуз','бакалавриат, магистратура','2026-01-01')`)
	db.Exec(`INSERT INTO partners(name,created_at) VALUES('Вуз без программ','2026-01-01')`)
	got := map[string]any{}
	for _, x := range sales.list("/api/partners") {
		got[x.(map[string]any)["name"].(string)] = x.(map[string]any)["program"]
	}
	if got["Старый вуз"] != "бакалавриат" || got["Вуз без программ"] != "" {
		t.Fatalf("прежние карточки: %v", got)
	}
	dir.ok("DELETE", path, nil)
}

// ChatGPT: у сотрудника один свой чат; запомненный не меняется, чужой не взять, новый даёт только директор.
func TestGptChat(t *testing.T) {
	dir, emp := setupTeam(t)
	docs, visa := emp["docs"], emp["visa"]
	const a, b = "https://chatgpt.com/c/6789abcd-0000-1111-2222-333344445555", "https://chatgpt.com/c/aaaabbbb-0000-1111-2222-333344445555"
	if r := docs.ok("GET", "/api/me/gpt-chat", nil); r["url"] != "" {
		t.Fatalf("чат уже есть: %v", r)
	}
	docs.no("POST", "/api/me/gpt-chat", map[string]any{"url": "https://evil.example/c/6789abcd-0000"})
	if r := docs.ok("POST", "/api/me/gpt-chat", map[string]any{"url": a}); r["url"] != a {
		t.Fatalf("чат не запомнился: %v", r)
	}
	if r := docs.ok("POST", "/api/me/gpt-chat", map[string]any{"url": b}); r["url"] != a {
		t.Fatalf("запомненный чат сменился: %v", r)
	}
	visa.no("POST", "/api/me/gpt-chat", map[string]any{"url": a}) // чат коллеги не взять
	docs.no("POST", "/api/me/prefs/gptchat", map[string]any{"url": b})
	var docsID int64
	db.QueryRow(`SELECT id FROM users WHERE login='udocs'`).Scan(&docsID)
	visa.no("DELETE", fmt.Sprintf("/api/users/%d/gpt-chat", docsID), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d/gpt-chat", docsID), nil)
	if r := docs.ok("POST", "/api/me/gpt-chat", map[string]any{"url": b}); r["url"] != b {
		t.Fatalf("после сброса новый чат не запомнился: %v", r)
	}
}
