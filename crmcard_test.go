package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func crmMkSales(t *testing.T, dir *client, login, name, role string) (*client, int64) {
	dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": role, "password": "pass-" + login})
	c := newClient(t, dir.srv)
	c.ok("POST", "/api/login", map[string]string{"login": login, "password": "pass-" + login})
	var uid int64
	db.QueryRow(`SELECT id FROM users WHERE login=?`, login).Scan(&uid)
	ensureSalesStaff()
	var card int64
	if err := db.QueryRow(`SELECT id FROM sp_staff WHERE user_id=?`, uid).Scan(&card); err != nil {
		t.Fatalf("карточка продажника %s: %v", login, err)
	}
	return c, card
}

// Единая карточка: договоры и оплаты из «Продаж» по телефону — и только те, что сотруднику положено видеть.
func TestCRMCardSales(t *testing.T) {
	dir, _ := setupTeam(t)
	asel, aselCard := crmMkSales(t, dir, "asel", "Асель", "sales")
	bek, bekCard := crmMkSales(t, dir, "bek", "Бек", "sales")

	d1 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Аружан Сапарова", "phone": "8 701 111 22 33", "amount": 1_000_000, "date": "2026-12-01", "first_payment": 300_000, "payment_method": "kaspi"})["id"])
	d2 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Чужой Клиент", "phone": "+7 702 999 88 77", "amount": 500_000, "date": "2026-12-02"})["id"])
	// договор на маму: в договоре другой телефон, а мама пишет со своего
	d3 := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Ерлан Сапаров", "phone": "+7 705 000 00 01", "amount": 700_000, "date": "2026-12-03"})["id"])
	res, err := db.Exec(`INSERT INTO students(name,phone,mother_phone,stage_since,created_at,updated_at) VALUES('Ерлан Сапаров','+77050000001','87011112233',?,?,?)`, nowS(), nowS(), nowS())
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := res.LastInsertId()
	db.Exec(`UPDATE deals SET student_id=? WHERE id=?`, sid, d3)
	db.Exec(`UPDATE deals SET staff_id=? WHERE id=?`, aselCard, d1)
	db.Exec(`UPDATE deals SET staff_id=? WHERE id=?`, bekCard, d3)
	db.Exec(`UPDATE deals SET staff_id=? WHERE id=?`, bekCard, d2)

	dir.ok("PUT", "/api/crm/docs/clients/c1", map[string]any{"name": "Аружан Сапарова", "phone": "+7 701 111 22 33", "manager": "Асель"})

	ids := func(c *client) map[int64]string {
		out := map[int64]string{}
		for _, x := range c.ok("GET", "/api/crm/clients/c1/sales", nil)["sales"].([]any) {
			s := x.(map[string]any)
			out[num(s["id"])] = s["match"].(string)
		}
		return out
	}
	all := ids(dir)
	if len(all) != 2 || all[d1] != "договор" || all[d3] != "мама" {
		t.Fatalf("директор должен видеть договор по телефону и договор, где это телефон мамы: %v", all)
	}
	r := dir.ok("GET", "/api/crm/clients/c1/sales", nil)
	tot := r["totals"].(map[string]any)
	if num(tot["amount"]) != 1_700_000 || num(tot["paid"]) != 300_000 || num(tot["left"]) != 1_400_000 {
		t.Fatalf("итоги: %v", tot)
	}
	for _, x := range r["sales"].([]any) {
		s := x.(map[string]any)
		if num(s["id"]) == d1 && (len(s["payments"].([]any)) != 1 || s["status_name"] == "") {
			t.Fatalf("оплаты договора: %v", s)
		}
	}
	if a := ids(asel); len(a) != 1 || a[d1] == "" {
		t.Fatalf("продажник видит только свои договоры: %v", a)
	}
	if b := ids(bek); len(b) != 1 || b[d3] == "" {
		t.Fatalf("Бек видит только свой договор (мамин): %v", b)
	}
	dir.no("GET", "/api/crm/clients/nope/sales", nil)
	dir.no("GET", "/api/crm/clients/..%2F..%2Fx/sales", nil)

	// «только свои»: чужой контакт не открыть даже по id
	dir.ok("PUT", "/api/crm/docs/settings/team", map[string]any{"ownOnly": true, "list": []any{}})
	bek.no("GET", "/api/crm/clients/c1/sales", nil)
	if a := ids(asel); len(a) != 1 {
		t.Fatalf("своему менеджеру контакт по-прежнему открыт: %v", a)
	}
	_ = d2
}

// Менеджер при «только свои» не может привязать к своей сделке чужой контакт и так его открыть.
func TestCRMRefsOwnOnly(t *testing.T) {
	dir, _ := setupTeam(t)
	_, _ = crmMkSales(t, dir, "asel", "Асель", "sales")
	bek, _ := crmMkSales(t, dir, "bek", "Бек", "sales")
	dir.ok("PUT", "/api/crm/docs/clients/ca", map[string]any{"name": "Клиент Асель", "manager": "Асель"})
	dir.ok("PUT", "/api/crm/docs/settings/team", map[string]any{"ownOnly": true, "list": []any{}})

	if m := bek.no("PUT", "/api/crm/docs/deals/db1", map[string]any{"title": "Моя", "manager": "Бек", "client": "ca"}); !strings.Contains(m, "другого менеджера") {
		t.Fatalf("привязка чужого контакта: %q", m)
	}
	bek.no("PUT", "/api/crm/docs/notes/n1", map[string]any{"ref": "clients/ca", "text": "x"})
	// своё — можно; запись, которой ещё нет (окно сохраняет сделку и историю почти одновременно), — тоже
	bek.ok("PUT", "/api/crm/docs/notes/n2", map[string]any{"ref": "deals/db2", "text": "Сделка создана"})
	bek.ok("PUT", "/api/crm/docs/clients/cb", map[string]any{"name": "Клиент Бека", "manager": "Бек"})
	bek.ok("PUT", "/api/crm/docs/deals/db2", map[string]any{"title": "Моя", "manager": "Бек", "client": "cb"})
	// уже стоящая ссылка не мешает править запись (её поставил руководитель)
	dir.ok("PUT", "/api/crm/docs/deals/db3", map[string]any{"title": "Общая", "manager": "Бек", "client": "ca"})
	bek.ok("PUT", "/api/crm/docs/deals/db3", map[string]any{"title": "Общая, правка", "manager": "Бек", "client": "ca"})
}

// Ответ клиенту из CRM: адрес берётся из карточки, токены не уходят в окно и лежат в базе зашифрованными.
func TestCRMReply(t *testing.T) {
	dir, _ := setupTeam(t)
	asel, _ := crmMkSales(t, dir, "asel", "Асель", "sales")
	if fileKey == nil {
		k := make([]byte, 32)
		rand.Read(k)
		fileKey = k
		defer func() { fileKey = nil }()
	}

	type call struct {
		path, auth string
		body       map[string]any
	}
	var mu sync.Mutex
	var calls []call
	fail131047 := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		mu.Lock()
		calls = append(calls, call{r.URL.Path, r.Header.Get("Authorization"), m})
		f := fail131047
		mu.Unlock()
		if f {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Re-engagement message","code":131047}}`)
			return
		}
		io.WriteString(w, `{"ok":true,"messages":[{"id":"wamid.1"}]}`)
	}))
	defer api.Close()
	oldG, oldT := metaGraphURL, tgAPIURL
	metaGraphURL, tgAPIURL = api.URL+"/v21.0", api.URL
	defer func() { metaGraphURL, tgAPIURL = oldG, oldT }()
	last := func() call {
		mu.Lock()
		defer mu.Unlock()
		if len(calls) == 0 {
			t.Fatal("запроса к API не было")
		}
		return calls[len(calls)-1]
	}

	st := dir.ok("PUT", "/api/crm/leads", map[string]any{"on": false, "port": 18557, "waToken": "wa-tok-SECRET", "waPhone": "123456789",
		"metaToken": "page-tok-SECRET", "tgToken": "111:tg-SECRET"})
	b, _ := json.Marshal(st)
	if strings.Contains(string(b), "SECRET") {
		t.Fatalf("токены не должны уходить в окно: %s", b)
	}
	if s := st["secretsSet"].(map[string]any); s["waToken"] != true || s["metaSecret"] != false {
		t.Fatalf("окно должно знать только, вписан ли ключ: %v", s)
	}
	var raw string
	db.QueryRow(`SELECT data FROM crm_leads_cfg WHERE id=1`).Scan(&raw)
	if strings.Contains(raw, "SECRET") || !strings.Contains(raw, secretPrefix) {
		t.Fatalf("в базе токены должны лежать зашифрованными: %s", raw)
	}
	// пустое поле — «не менять»
	dir.ok("PUT", "/api/crm/leads", map[string]any{"on": false, "port": 18557, "waPhone": "123456789"})
	if c := leadsLoad(); c.WaTok != "wa-tok-SECRET" || c.TgTok != "111:tg-SECRET" {
		t.Fatalf("пустое поле стёрло токен: %+v", c)
	}
	dir.no("PUT", "/api/crm/leads", map[string]any{"on": false, "port": 18557, "waPhone": "12ab"})

	// каналы контакта записывает приём заявок и подписывает их (как в leadProcess)
	sysClient := func(id string, m map[string]any) {
		crmMu.Lock()
		crmChanSign(id, m)
		crmSysPut("clients", id, m)
		crmMu.Unlock()
	}
	sysClient("c2", map[string]any{"name": "Айгерим", "manager": "Асель", "waVia": "998877",
		"ext": []any{"wa:77011112233", "tg:555", "ig:IG1", "site:77011112233", "tt:tk1"}})
	dir.ok("PUT", "/api/crm/docs/deals/dl2", map[string]any{"title": "WhatsApp: Айгерим", "client": "c2", "manager": "Асель"})
	dir.ok("PUT", "/api/crm/docs/clients/c3", map[string]any{"name": "Другой", "manager": "Асель"})
	dir.ok("PUT", "/api/crm/docs/deals/dl3", map[string]any{"title": "Чужая сделка", "client": "c3", "manager": "Асель"})

	dir.ok("PUT", "/api/crm/docs/tasks/t1", map[string]any{"text": "Ответить на заявку (WhatsApp)", "lead": true, "done": false, "client": "c2", "deal": "dl2", "manager": "Асель"})
	dir.ok("PUT", "/api/crm/docs/tasks/t2", map[string]any{"text": "Чужая заявка", "lead": true, "done": false, "client": "c3", "manager": "Асель"})
	if r := asel.ok("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "wa", "text": "Здравствуйте! Стоимость — 1 200 000 ₸"}); num(r["tasksClosed"]) != 1 {
		t.Fatalf("ответ клиенту закрывает его задачу «Ответить на заявку»: %v", r)
	}
	for _, x := range dir.ok("GET", "/api/crm/docs/tasks", nil)["docs"].([]any) {
		d := x.(map[string]any)["data"].(map[string]any)
		if (d["id"] == "t1") != (d["done"] == true) {
			t.Fatalf("закрыта должна быть только задача этого клиента: %v", d)
		}
		if d["id"] == "t1" && d["by"] == nil {
			t.Fatalf("автор задачи потерялся: %v", d)
		}
	}
	c := last()
	// с того номера компании, на который клиент написал (waVia), а не с номера из настроек
	if c.path != "/v21.0/998877/messages" || c.auth != "Bearer wa-tok-SECRET" || c.body["to"] != "77011112233" || c.body["text"].(map[string]any)["body"] != "Здравствуйте! Стоимость — 1 200 000 ₸" {
		t.Fatalf("WhatsApp: %+v", c)
	}
	sysClient("c4", map[string]any{"name": "Без номера компании", "manager": "Асель", "ext": []any{"wa:77015550000"}})
	asel.ok("POST", "/api/crm/reply", map[string]any{"client": "c4", "ref": "clients/c4", "ch": "wa", "text": "Добрый день"})
	if c := last(); c.path != "/v21.0/123456789/messages" || c.body["to"] != "77015550000" {
		t.Fatalf("WhatsApp без waVia — номер из настроек: %+v", c)
	}
	// номер из настроек не меняется заявками: подставляется, только пока пуст
	leadsLearnWa("5550001")
	if p := leadsLoad().WaPhone; p != "123456789" {
		t.Fatalf("вписанный ID номера WhatsApp заменён заявкой: %s", p)
	}
	asel.ok("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "clients/c2", "ch": "tg", "text": "Привет"})
	if c := last(); c.path != "/bot111:tg-SECRET/sendMessage" || c.body["chat_id"] != "555" {
		t.Fatalf("Telegram: %+v", c)
	}
	asel.ok("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "ig", "text": "Да"})
	if c := last(); c.path != "/v21.0/me/messages" || c.auth != "Bearer page-tok-SECRET" || c.body["recipient"].(map[string]any)["id"] != "IG1" {
		t.Fatalf("Instagram: %+v", c)
	}
	// ответ записан в историю сделки — от имени сотрудника
	n := 0
	for _, x := range asel.ok("GET", "/api/crm/docs/notes", nil)["docs"].([]any) {
		d := x.(map[string]any)["data"].(map[string]any)
		if d["out"] == true && d["ref"] == "deals/dl2" {
			n++
			if !strings.HasPrefix(d["by"].(string), "u") {
				t.Fatalf("автор ответа: %v", d)
			}
		}
	}
	if n != 2 {
		t.Fatalf("в истории сделки должно быть 2 ответа, а не %d", n)
	}

	// чего нельзя
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "fb", "text": "x"})   // в Facebook он не писал
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "tt", "text": "x"})   // в TikTok ответить нельзя
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "site", "text": "x"}) // форма сайта — не адрес
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl3", "ch": "wa", "text": "x"})   // чужая сделка
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/zzz", "ch": "wa", "text": "x"})
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "clients/c3", "ch": "wa", "text": "x"})
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "wa", "text": "   "})
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "wa", "text": strings.Repeat("я", 4001)})
	if m := asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "ig", "text": strings.Repeat("я", 1001)}); !strings.Contains(m, "до 1000 знаков") {
		t.Fatalf("предел Instagram: %q", m)
	}
	// адрес из окна не принимается: сообщение уходит только тому, кто писал
	asel.ok("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "wa", "to": "79990000000", "text": "x"})
	if c := last(); c.body["to"] != "77011112233" {
		t.Fatalf("получатель подменён из окна: %+v", c)
	}
	// каналы, дописанные из окна, не работают: ни на новом контакте, ни с чужой подписью, ни после правки своего
	asel.ok("PUT", "/api/crm/docs/clients/c9", map[string]any{"name": "Подделка", "manager": "Асель", "ext": []any{"tg:-100777"}})
	if m := asel.no("POST", "/api/crm/reply", map[string]any{"client": "c9", "ref": "clients/c9", "ch": "tg", "text": "x"}); !strings.Contains(m, "не писал") {
		t.Fatalf("канал из окна: %q", m)
	}
	var c2doc map[string]any
	for _, x := range dir.ok("GET", "/api/crm/docs/clients", nil)["docs"].([]any) {
		if d := x.(map[string]any)["data"].(map[string]any); d["id"] == "c2" {
			c2doc = d
		}
	}
	if c2doc == nil || c2doc["chanSig"] == nil {
		t.Fatalf("контакт c2 с подписью каналов: %v", c2doc)
	}
	asel.ok("PUT", "/api/crm/docs/clients/c9", map[string]any{"name": "Подделка", "manager": "Асель", "ext": c2doc["ext"], "waVia": c2doc["waVia"], "chanSig": c2doc["chanSig"]})
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c9", "ref": "clients/c9", "ch": "tg", "text": "x"}) // подпись чужого контакта
	bad := map[string]any{}
	for k, v := range c2doc {
		bad[k] = v
	}
	bad["ext"] = append(append([]any{}, c2doc["ext"].([]any)...), "tg:999")
	asel.ok("PUT", "/api/crm/docs/clients/c2", bad)
	asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "clients/c2", "ch": "tg", "text": "x"}) // дописали адрес в свой контакт
	// удалили и вернули как было (отмена, корзина) — подпись цела, отвечать можно
	dir.ok("DELETE", "/api/crm/docs/clients/c2", nil)
	dir.ok("PUT", "/api/crm/docs/clients/c2", c2doc)
	asel.ok("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "clients/c2", "ch": "tg", "text": "Вернулись"})
	if c := last(); c.body["chat_id"] != "555" {
		t.Fatalf("после восстановления: %+v", c)
	}
	// приём заявок не цепляется к подделанному каналу: человек из tg:-100777 — новый контакт, а не «Подделка»
	if res := leadProcess(lead{Ch: "tg", Ext: "-100777", Name: "Посторонний", Text: "привет"}); !strings.HasPrefix(res, "новая сделка") {
		t.Fatalf("заявка прицепилась к контакту с подделанным каналом: %s", res)
	}
	found := false
	for _, x := range crmScan("clients") {
		if x["id"] != "c9" && crmChanOK(x) && replyTargets(x)["tg"] == "-100777" {
			found = true
		}
	}
	if !found {
		t.Fatal("новый контакт из заявки должен получить подписанный канал")
	}
	// контакт с подделанным каналом, найденный по телефону: подделка не переносится, настоящий канал подписывается,
	// «imp:…» от переноса из старой CRM остаётся (по нему повторный перенос не создаёт копий)
	asel.ok("PUT", "/api/crm/docs/clients/c9", map[string]any{"name": "Подделка", "manager": "Асель", "phone": "+7 701 777 66 55", "ext": []any{"tg:-100777", "imp:42"}, "waVia": "111"})
	leadProcess(lead{Ch: "wa", Ext: "77017776655", Phone: "77017776655", Via: "998877", Name: "Подделка", Text: "здравствуйте"})
	c9 := crmGetDoc("clients", "c9")
	if l := strings.Join(crmExtList(c9["ext"]), ","); !crmChanOK(c9) || c9["waVia"] != "998877" || strings.Contains(l, "tg:-100777") || !strings.Contains(l, "imp:42") || replyTargets(c9)["wa"] != "77017776655" {
		t.Fatalf("канал из окна перенесён или потерян ID переноса: %v", c9)
	}
	// «только свои»: ответ закрывает задачи «Ответить на заявку», которые сотрудник мог бы закрыть сам
	dir.ok("PUT", "/api/crm/docs/settings/team", map[string]any{"ownOnly": true, "list": []any{}})
	dir.ok("PUT", "/api/crm/docs/tasks/t5", map[string]any{"text": "Ответить на заявку (WhatsApp)", "lead": true, "done": false, "client": "c2", "manager": "Бек"})
	dir.ok("PUT", "/api/crm/docs/tasks/t6", map[string]any{"text": "Ответить на заявку (WhatsApp)", "lead": true, "done": false, "client": "c2", "manager": "Асель"})
	if r := asel.ok("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "wa", "text": "Здравствуйте"}); num(r["tasksClosed"]) != 1 {
		t.Fatalf("при «только свои» закрывается только своя задача: %v", r)
	}
	for _, x := range dir.ok("GET", "/api/crm/docs/tasks", nil)["docs"].([]any) {
		if d := x.(map[string]any)["data"].(map[string]any); (d["id"] == "t5" && d["done"] == true) || (d["id"] == "t6" && d["done"] != true) {
			t.Fatalf("чужая задача закрыта или своя открыта: %v", d)
		}
	}
	dir.ok("PUT", "/api/crm/docs/settings/team", map[string]any{"ownOnly": false, "list": []any{}})

	// окно 24 часа Meta — понятная ошибка
	mu.Lock()
	fail131047 = true
	mu.Unlock()
	if m := asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "deals/dl2", "ch": "wa", "text": "x"}); !strings.Contains(m, "24 час") {
		t.Fatalf("ошибка окна 24 часов: %q", m)
	}
	// нет связи — без токена в тексте ошибки
	api.Close()
	if m := asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "clients/c2", "ch": "tg", "text": "x"}); strings.Contains(m, "SECRET") || !strings.Contains(m, "Нет связи") {
		t.Fatalf("ошибка сети: %q", m)
	}
	// стереть токен Telegram
	dir.ok("PUT", "/api/crm/leads", map[string]any{"on": false, "port": 18557, "waPhone": "123456789", "clear": []string{"tgToken"}})
	if m := asel.no("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "clients/c2", "ch": "tg", "text": "x"}); !strings.Contains(m, "не подключён") {
		t.Fatalf("после очистки токена: %q", m)
	}
	// лимит: не больше 20 сообщений в минуту
	saved := now
	defer func() { now = saved }()
	base := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	now = func() time.Time { return base }
	replyRate.Lock()
	replyRate.m = map[int64][]time.Time{}
	replyRate.Unlock()
	got429 := false
	for i := 0; i < 22 && !got429; i++ {
		code, _, _ := asel.do("POST", "/api/crm/reply", map[string]any{"client": "c2", "ref": "clients/c2", "ch": "wa", "text": "x"})
		got429 = code == 429
	}
	if !got429 {
		t.Fatal("лимит сообщений в минуту не сработал")
	}
}

// Форма сайта: поле-ловушка, лимит с одного адреса, адрес из формы не становится адресом для ответа.
func TestLeadsSiteGuard(t *testing.T) {
	siteRate.Lock()
	siteRate.ip, siteRate.all = map[string][]time.Time{}, nil
	siteRate.Unlock()
	defer func() {
		siteRate.Lock()
		siteRate.ip, siteRate.all = map[string][]time.Time{}, nil
		siteRate.Unlock()
	}()
	for i := 0; i < 5; i++ {
		if !siteAllowed("203.0.113.7") {
			t.Fatalf("заявка %d с одного адреса должна пройти", i+1)
		}
	}
	if siteAllowed("203.0.113.7") {
		t.Fatal("шестая заявка за 10 минут с одного адреса должна отбиваться")
	}
	if !siteAllowed("203.0.113.8") {
		t.Fatal("другой адрес не должен страдать")
	}
	req := httptest.NewRequest("POST", "/hook/k/site", strings.NewReader("name=Bot&phone=87011112233&website=http://spam"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if l := parseSite(req, []byte("name=Bot&phone=87011112233&website=http://spam")); l != nil {
		t.Fatalf("бот заполнил ловушку — заявки нет: %v", l)
	}
	l := parseSite(req, []byte("name=Ann&phone=87011112233&channel=wa"))
	if len(l) != 1 || l[0].Ch != "wa" || !l[0].Form {
		t.Fatalf("канал из формы — только подпись источника: %+v", l)
	}
	// адрес отправителя: заголовку Cloudflare верим, только если запрос пришёл с этого компьютера (через туннель)
	r1 := httptest.NewRequest("POST", "/", nil)
	r1.RemoteAddr = "127.0.0.1:5000"
	r1.Header.Set("Cf-Connecting-Ip", "198.51.100.4")
	r2 := httptest.NewRequest("POST", "/", nil)
	r2.RemoteAddr = "192.168.1.20:5000"
	r2.Header.Set("Cf-Connecting-Ip", "198.51.100.4")
	r3 := httptest.NewRequest("POST", "/", nil) // прямо из интернета: заголовку не верим
	r3.RemoteAddr = "203.0.113.9:5000"
	r3.Header.Set("Cf-Connecting-Ip", "198.51.100.4")
	r4 := httptest.NewRequest("POST", "/", nil) // ngrok и другие туннели: последний адрес в X-Forwarded-For
	r4.RemoteAddr = "127.0.0.1:5000"
	r4.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7")
	r5 := httptest.NewRequest("POST", "/", nil) // туннель без заголовка: адрес не узнать
	r5.RemoteAddr = "127.0.0.1:5000"
	// туннель на другом компьютере офиса (192.168.…) — тоже туннель, а не один посетитель
	if a, b, c, d, e := leadClientIP(r1), leadClientIP(r2), leadClientIP(r3), leadClientIP(r4), leadClientIP(r5); a != "198.51.100.4" || b != "198.51.100.4" || c != "203.0.113.9" || d != "198.51.100.7" || e != "" {
		t.Fatalf("адрес отправителя: %q %q %q %q %q", a, b, c, d, e)
	}
	// без адреса действует только общий предел: все посетители не упираются в 5 заявок за 10 минут
	for i := 0; i < 10; i++ {
		if !siteAllowed("") {
			t.Fatalf("заявка %d без адреса", i+1)
		}
	}
	// общий предел: отбитые запросы не заводят новых адресов в памяти
	siteRate.Lock()
	for len(siteRate.all) < 200 {
		siteRate.all = append(siteRate.all, now())
	}
	n0 := len(siteRate.ip)
	siteRate.Unlock()
	for i := 0; i < 50; i++ {
		if siteAllowed(fmt.Sprintf("2001:db8::%x", i)) {
			t.Fatal("общий предел — 200 заявок в час")
		}
	}
	siteRate.Lock()
	n1 := len(siteRate.ip)
	// уборка старых адресов сжимает списки, а не размножает отметки
	siteRate.ip, siteRate.all = map[string][]time.Time{}, nil
	old := now().Add(-time.Hour)
	for i := 0; i < 1001; i++ {
		siteRate.ip[fmt.Sprintf("10.0.%d.%d", i/250, i%250)] = []time.Time{old}
	}
	siteRate.ip["198.51.100.50"] = []time.Time{old, now()}
	siteRate.Unlock()
	siteAllowed("198.51.100.51")
	siteRate.Lock()
	got, left := len(siteRate.ip["198.51.100.50"]), len(siteRate.ip)
	siteRate.Unlock()
	if n1 != n0 || got != 1 || left != 2 {
		t.Fatalf("память лимита: адресов %d→%d, отметок %d, осталось адресов %d", n0, n1, got, left)
	}
}

// Окно сохраняет контакт, сделку, задачу и историю одновременно, и список видимого мог составиться до записи соседней:
// своя свежая запись всё равно своя, чужая — нет, к товару привязывать можно.
func TestCRMRefsFresh(t *testing.T) {
	setupTeam(t)
	u := &User{ID: 77, Name: "Асель"}
	ac := &crmAccess{u: u, role: "manager", uid: crmUID(u), ownOnly: true, vis: map[string]bool{}}
	crmMu.Lock()
	crmSysPut("clients", "cOwn", map[string]any{"name": "Свой", "manager": "Асель"})
	crmSysPut("clients", "cMine", map[string]any{"name": "Создал я", "manager": "Бек", "by": ac.uid})
	crmSysPut("clients", "cOther", map[string]any{"name": "Чужой", "manager": "Бек"})
	crmSysPut("products", "p1", map[string]any{"name": "Товар"})
	defer crmMu.Unlock()
	if why := ac.refsOK("deals", map[string]any{"client": "cOwn"}, nil); why != "" {
		t.Fatalf("свой контакт: %s", why)
	}
	if why := ac.refsOK("tasks", map[string]any{"client": "cMine"}, nil); why != "" {
		t.Fatalf("контакт, который я создал: %s", why)
	}
	if why := ac.refsOK("deals", map[string]any{"client": "cOther"}, nil); why == "" {
		t.Fatal("чужой контакт привязывать нельзя")
	}
	if why := ac.refsOK("files", map[string]any{"ref": "products/p1"}, nil); why != "" {
		t.Fatalf("файл к товару: %s", why)
	}
	if why := ac.canWrite("clients", "cMine", crmGetDoc("clients", "cMine"), false); why != "" {
		t.Fatalf("свою свежую запись менять можно: %s", why)
	}
	if why := ac.canWrite("clients", "cOther", crmGetDoc("clients", "cOther"), false); why == "" {
		t.Fatal("чужую запись менять нельзя")
	}
}

func TestSecretSeal(t *testing.T) {
	saved := fileKey
	defer func() { fileKey = saved }()
	fileKey = nil
	if secretSeal("abc") != "abc" {
		t.Fatal("без ключа значение остаётся как есть")
	}
	k := make([]byte, 32)
	rand.Read(k)
	fileKey = k
	s := secretSeal("token-1")
	if !strings.HasPrefix(s, secretPrefix) || strings.Contains(s, "token-1") || secretSeal(s) != s {
		t.Fatalf("шифрование: %q", s)
	}
	if secretOpen(s) != "token-1" || secretOpen("plain") != "plain" {
		t.Fatal("расшифровка")
	}
	fileKey = make([]byte, 32) // чужой ключ: значение не теряется и не превращается в мусор
	if secretOpen(s) != s {
		t.Fatal("с чужим ключом должно вернуться зашифрованное значение как есть")
	}
}

// Резервная копия забирает и файлы из карточек CRM.
func TestBackupHasCRMFiles(t *testing.T) {
	setupServer(t)
	if err := os.MkdirAll(crmFilesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(crmFilesDir(), "b123"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if _, _, err := backupTo(dst, ""); err != nil { // копия с работающей базы, как в doBackup
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "crm_files", "b123")); err != nil {
		t.Fatalf("файла CRM нет в копии: %v", err)
	}
}

// Оформление CRM — как у программы: строки с цветами и темами из web/style.css лежат в web/crm/index.html дословно,
// а тема окна Qoldau («День», «Ночь», «Защита глаз») переходит в CRM.
func TestCRMStyleTokens(t *testing.T) {
	read := func(p ...string) string {
		b, err := os.ReadFile(filepath.Join(p...))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	css, page := read("web", "style.css"), read("web", "crm", "index.html")
	re := regexp.MustCompile(`(?m)^(?::root(?:\[data-theme=[a-z]+\](?:,:root\[data-theme=[a-z]+\])*)?\{|@media \(prefers-color-scheme:[a-z]+\)\{:root(?::not\(\[data-theme(?:=[a-z]+)?\]\))*\{).*$`)
	lines := re.FindAllString(css, -1)
	if len(lines) < 5 {
		t.Fatalf("в web/style.css не нашлись строки с цветами: %d", len(lines))
	}
	for _, l := range lines {
		if !strings.Contains(page, l) {
			t.Errorf("оформление Qoldau поменялось в web/style.css — перенесите строку в web/crm/index.html: %.100s", l)
		}
	}
	if lab, app := read("web", "crm", "labels.js"), read("web", "app.js"); !strings.Contains(lab, "'qoldau-theme'") ||
		!strings.Contains(lab, "attributeFilter: ['data-theme']") || !strings.Contains(app, "localStorage.getItem('qoldau-theme')") ||
		!strings.Contains(app, "document.documentElement.dataset.theme = t") {
		t.Fatal("тема окна Qoldau должна переходить в CRM: web/crm/labels.js следит за data-theme окна и за выбором qoldau-theme")
	}
	// и язык: внутри Qoldau CRM берёт выбор языка программы (web/i18n.js), а свой переключатель прячет
	if i18n, js := read("web", "i18n.js"), read("web", "crm", "crm.js"); !strings.Contains(i18n, "localStorage.getItem('qoldau-lang')") ||
		!strings.Contains(js, "localStorage.getItem('qoldau-lang')") || !strings.Contains(page, ".emb #lng{display:none}") {
		t.Fatal("язык CRM внутри Qoldau должен браться из выбора языка программы (qoldau-lang)")
	}
	if strings.Contains(page, "#0a2540") || strings.Contains(page, "--pk:#") {
		t.Fatal("в web/crm/index.html остались цвета прежней тёмно-синей темы")
	}
}
