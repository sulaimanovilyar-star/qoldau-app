package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Авто-воронка: заявки из WhatsApp, Instagram, Threads, TikTok, сайта → контакт, сделка, задача, распределение.
func TestCRMLeads(t *testing.T) {
	dir, _ := setupTeam(t)
	srv := dir.srv
	mk := func(login, name, role string) *client {
		dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": role, "password": "pass-" + login})
		c := newClient(t, srv)
		c.ok("POST", "/api/login", map[string]string{"login": login, "password": "pass-" + login})
		return c
	}
	asel := mk("asel", "Асель", "sales")
	mk("bek", "Бек", "sales")

	// настраивает только директор
	asel.no("GET", "/api/crm/leads", nil)
	asel.no("PUT", "/api/crm/leads", map[string]any{"on": true})
	dir.no("PUT", "/api/crm/leads", map[string]any{"on": true, "port": 80})

	st := dir.ok("PUT", "/api/crm/leads", map[string]any{"on": true, "port": 18555, "managers": []string{"Асель", "Бек", "Асель"}, "mode": "rr",
		"metaVerify": "vt-1", "metaSecret": "meta-sec", "thSecret": "th-sec", "thOwn": "@qoldau", "ttSecret": "tt-sec", "escalate": 15})
	cfgOut := st["cfg"].(map[string]any)
	key := cfgOut["key"].(string)
	if len(key) < 24 || len(cfgOut["managers"].([]any)) != 2 {
		t.Fatalf("настройки: %v", cfgOut)
	}
	if s := st["status"].(map[string]any); s["listening"] != true || !strings.HasPrefix(s["addr"].(string), "127.0.0.1:") {
		t.Fatalf("порт приёма должен слушать только этот компьютер: %v", s)
	}
	defer dir.ok("PUT", "/api/crm/leads", map[string]any{"on": false, "port": 18555})

	hook := httptest.NewServer(leadsHookHandler())
	defer hook.Close()
	sign := func(sec, body string) string {
		m := hmac.New(sha256.New, []byte(sec))
		m.Write([]byte(body))
		return hex.EncodeToString(m.Sum(nil))
	}
	post := func(path, body string, hdr map[string]string) int {
		req, _ := http.NewRequest("POST", hook.URL+path, strings.NewReader(body))
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	metaPost := func(body string) int {
		return post("/hook/"+key+"/meta", body, map[string]string{"X-Hub-Signature-256": "sha256=" + sign("meta-sec", body)})
	}
	docs := func(col string) []map[string]any {
		var out []map[string]any
		for _, d := range dir.ok("GET", "/api/crm/docs/"+col, nil)["docs"].([]any) {
			out = append(out, d.(map[string]any)["data"].(map[string]any))
		}
		return out
	}
	waitN := func(col string, n int) []map[string]any {
		for i := 0; i < 100; i++ {
			if ds := docs(col); len(ds) >= n {
				return ds
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("%s: ждали %d записей, есть %d", col, n, len(docs(col)))
		return nil
	}

	// проверка адреса Meta; чужой ключ — как будто адреса нет
	get := func(u string) (int, string) {
		resp, err := http.Get(hook.URL + u)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b)
	}
	if c, b := get("/hook/" + key + "/meta?hub.mode=subscribe&hub.verify_token=vt-1&hub.challenge=42"); c != 200 || b != "42" {
		t.Fatalf("verify: %d %q", c, b)
	}
	if c, _ := get("/hook/" + key + "/meta?hub.mode=subscribe&hub.verify_token=no&hub.challenge=42"); c != 403 {
		t.Fatal("чужой verify token должен получить отказ")
	}
	if c, _ := get("/hook/wrong-key/meta?hub.mode=subscribe&hub.verify_token=vt-1&hub.challenge=1"); c != 404 {
		t.Fatal("неверный ключ в адресе — 404")
	}

	// WhatsApp: без подписи — отказ; с подписью — контакт, сделка, задача, первая в очереди Асель
	wa := `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"contacts":[{"profile":{"name":"Айгерим"},"wa_id":"77011234567"}],"messages":[{"from":"77011234567","id":"wamid.1","type":"text","text":{"body":"Здравствуйте, сколько стоит?"}}]}}]}]}`
	if c := post("/hook/"+key+"/meta", wa, nil); c != 403 {
		t.Fatalf("без подписи: %d", c)
	}
	if c := post("/hook/"+key+"/meta", wa, map[string]string{"X-Hub-Signature-256": "sha256=" + sign("wrong", wa)}); c != 403 {
		t.Fatalf("чужая подпись: %d", c)
	}
	if c := metaPost(wa); c != 200 {
		t.Fatalf("WhatsApp: %d", c)
	}
	d := waitN("deals", 1)[0]
	if d["manager"] != "Асель" || d["source"] != "wa" || d["stage"] != "inbox" || d["title"] != "WhatsApp: Айгерим" {
		t.Fatalf("сделка: %v", d)
	}
	cl := waitN("clients", 1)[0]
	if cl["phone"] != "+7 701 123 45 67" || cl["manager"] != "Асель" || cl["status"] != "lead" {
		t.Fatalf("контакт: %v", cl)
	}
	tk := waitN("tasks", 1)[0]
	if tk["deal"] != d["id"] || tk["manager"] != "Асель" || tk["lead"] != true || tk["done"] != false {
		t.Fatalf("задача: %v", tk)
	}
	// продажник видит свою заявку
	if n := len(asel.ok("GET", "/api/crm/docs/deals", nil)["docs"].([]any)); n != 1 {
		t.Fatalf("Асель видит сделок: %d", n)
	}

	// тот же номер пишет снова — новой сделки нет, сообщение в истории; повтор того же сообщения не дублируется
	wa2 := strings.Replace(strings.Replace(wa, "wamid.1", "wamid.2", 1), "сколько стоит?", "А рассрочка есть?", 1)
	metaPost(wa2)
	metaPost(wa2)
	metaPost(wa)
	time.Sleep(300 * time.Millisecond)
	if n := len(docs("deals")); n != 1 {
		t.Fatalf("повторное сообщение не должно заводить сделку: %d", n)
	}
	msgs := 0
	for _, n := range docs("notes") {
		if n["ref"] == "deals/"+d["id"].(string) {
			msgs++
		}
	}
	if msgs != 2 {
		t.Fatalf("в истории сделки должно быть 2 сообщения, есть %d", msgs)
	}
	if n := len(docs("tasks")); n != 1 {
		t.Fatalf("вторая задача «Ответить» не нужна, пока первая открыта: %d", n)
	}

	// Instagram — следующему по очереди; своё эхо не заявка
	ig := `{"object":"instagram","entry":[{"messaging":[{"sender":{"id":"1789"},"recipient":{"id":"55"},"message":{"mid":"m-1","text":"Хочу на курсы"}}]}]}`
	echo := `{"object":"instagram","entry":[{"messaging":[{"sender":{"id":"55"},"recipient":{"id":"1789"},"message":{"mid":"m-2","text":"Здравствуйте!","is_echo":true}}]}]}`
	metaPost(echo)
	metaPost(ig)
	ds := waitN("deals", 2)
	time.Sleep(100 * time.Millisecond)
	if len(docs("deals")) != 2 {
		t.Fatal("эхо своего сообщения не должно становиться заявкой")
	}
	var igd map[string]any
	for _, x := range ds {
		if x["source"] == "ig" {
			igd = x
		}
	}
	if igd == nil || igd["manager"] != "Бек" {
		t.Fatalf("Instagram — по очереди Беку: %v", ds)
	}

	// Threads: ответ под постом — заявка; свой ответ — нет; подпись обязательна
	th := `{"app_id":"1","values":[{"field":"replies","value":{"id":"t1","username":"dana_k","text":"Сколько стоит?","permalink":"https://www.threads.net/@qoldau/post/x"}},{"field":"replies","value":{"id":"t2","username":"qoldau","text":"Напишите в директ"}}]}`
	if c := post("/hook/"+key+"/threads", th, nil); c != 403 {
		t.Fatalf("Threads без подписи: %d", c)
	}
	post("/hook/"+key+"/threads", th, map[string]string{"X-Hub-Signature-256": "sha256=" + sign("th-sec", th)})
	waitN("deals", 3)
	time.Sleep(100 * time.Millisecond)
	if len(docs("deals")) != 3 {
		t.Fatal("свой ответ в Threads не заявка")
	}

	// TikTok: подпись t.тело; старая подпись — отказ
	tt := `{"event":"im_receive_msg","content":{"conversation_id":"tt-c1","from_user":{"display_name":"Ерлан"},"message":{"text":"Есть места?"},"message_id":"tm1"}}`
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	if c := post("/hook/"+key+"/tiktok", tt, map[string]string{"TikTok-Signature": "t=" + ts + ",s=" + sign("tt-sec", ts+"."+tt)}); c != 200 {
		t.Fatalf("TikTok: %d", c)
	}
	old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	if c := post("/hook/"+key+"/tiktok", tt, map[string]string{"TikTok-Signature": "t=" + old + ",s=" + sign("tt-sec", old+"."+tt)}); c != 403 {
		t.Fatalf("TikTok со старой подписью: %d", c)
	}
	ds = waitN("deals", 4)
	found := false
	for _, x := range ds {
		found = found || (x["source"] == "tt" && x["title"] == "TikTok: Ерлан")
	}
	if !found {
		t.Fatalf("TikTok: %v", ds)
	}

	// форма на сайте; номер уже есть в CRM (Айгерим) — заявка в её открытую сделку
	form := url.Values{"name": {"Айгерим"}, "phone": {"8 701 123-45-67"}, "message": {"Перезвоните"}}.Encode()
	post("/hook/"+key+"/site", form, map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	form2 := url.Values{"name": {"Марат"}, "phone": {"+7 702 000 11 22"}, "message": {"Консультация"}}.Encode()
	post("/hook/"+key+"/site", form2, map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	ds = waitN("deals", 5)
	time.Sleep(150 * time.Millisecond)
	if n := len(docs("deals")); n != 5 {
		t.Fatalf("Айгерим с сайта — в её сделку, Марат — новая: сделок %d", n)
	}

	// тестовая заявка из настроек; журнал заявок виден директору
	res := dir.ok("POST", "/api/crm/leads/test", map[string]any{"ch": "tg"})
	if !strings.Contains(res["result"].(string), "новая сделка") {
		t.Fatalf("тест: %v", res)
	}
	lg := dir.ok("GET", "/api/crm/leads", nil)["log"].([]any)
	if len(lg) < 6 {
		t.Fatalf("журнал заявок: %d", len(lg))
	}

	// передача: через час задачи «Ответить» не закрыты — заявка уходит другому менеджеру (оба вошли — на работе)
	before := map[string]string{}
	for _, x := range docs("tasks") {
		before[x["id"].(string)] = x["manager"].(string)
	}
	// задачи «состариваем» на час, а не переводим часы: в 23:30 час вперёд — это уже другие сутки, где на работе никого
	if _, err := db.Exec(`UPDATE crm_docs SET data=json_set(data,'$.leadAt',?) WHERE col='tasks' AND json_extract(data,'$.lead')=1`, time.Now().Add(-time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	leadsEscalate()
	moved := 0
	dm := map[string]string{}
	for _, x := range docs("deals") {
		dm[x["id"].(string)] = str(x["manager"])
	}
	for _, x := range docs("tasks") {
		if x["esc"] == nil {
			continue
		}
		moved++
		if x["manager"] == before[x["id"].(string)] || dm[x["deal"].(string)] != x["manager"] {
			t.Fatalf("передача: задача и сделка должны перейти к другому менеджеру: %v", x)
		}
	}
	if moved == 0 {
		t.Fatal("невзятые заявки должны передаваться")
	}
}

// По нагрузке: новая заявка — тому, у кого меньше сделок в работе.
func TestLeadPickLoad(t *testing.T) {
	c := leadCfg{Mode: "load", Managers: []string{"А", "Б", "В"}}
	deals := []map[string]any{{"manager": "А", "stage": "new"}, {"manager": "А", "stage": "new"}, {"manager": "Б", "stage": "new"}, {"manager": "В", "stage": "won"}, {"manager": "В", "stage": "new"}}
	if m := leadPick(&c, deals, "", false); m != "Б" && m != "В" {
		t.Fatalf("меньше всего в работе у Б и В: %s", m)
	}
	if m := leadPick(&c, deals, "Б", false); m != "В" {
		t.Fatalf("без Б — В: %s", m)
	}
	r := leadCfg{Mode: "rr", Managers: []string{"А", "Б"}}
	if leadPick(&r, nil, "", false) != "А" || leadPick(&r, nil, "", false) != "Б" || leadPick(&r, nil, "", false) != "А" {
		t.Fatal("по очереди")
	}
	if digitsKZ("8 (701) 123-45-67") != "77011234567" || fmtPhoneKZ("77011234567") != "+7 701 123 45 67" {
		t.Fatal("номер")
	}
}

func TestLeadCP1251(t *testing.T) {
	if fromCP1251(string([]byte{0xC4, 0xE0, 0xED, 0xE0})) != "Дана" || fromCP1251("Дана") != "Дана" {
		t.Fatal("кодировка формы")
	}
}
