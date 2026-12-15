package main

// Авто-воронка CRM: человек пишет в соцсети — в CRM сразу появляются контакт, сделка на первом этапе
// и задача «Ответить», ответственный назначается сам. Каналы подключаются напрямую, через официальные API:
//   - WhatsApp Business Platform, Instagram, Facebook Messenger — вебхук Meta:  /hook/{ключ}/meta
//   - Threads — вебхук Threads: ответы и упоминания под постами (личных сообщений в API Threads нет): /hook/{ключ}/threads
//   - TikTok Business Messaging — вебхук:                                       /hook/{ключ}/tiktok
//   - Telegram — бот; сервер сам забирает сообщения, адрес из интернета не нужен
//   - формы на сайте и любые другие источники — JSON или форма:                  /hook/{ключ}/site
//
// Безопасность. Сам Qoldau открыт только в сети офиса (lanOnly), а вебхуки приходят из интернета.
// Поэтому заявки принимает отдельный порт, на котором нет ничего, кроме /hook/{ключ}/...;
// по умолчанию он слушает только этот компьютер (127.0.0.1), а наружу его выводит туннель
// (например, Cloudflare Tunnel). Ключ в адресе — длинный случайный; запросы Meta, Threads и TikTok
// дополнительно проверяются по подписи секретом приложения: без верной подписи заявка не принимается.
//
// Распределение: по очереди или тому, у кого меньше сделок в работе; можно только среди тех,
// кто сейчас на работе (зелёный статус в учёте времени). Если менеджер не взял заявку
// (не закрыл задачу «Ответить») за N минут — заявка уходит следующему, не больше 3 раз.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

func init() {
	schema = append(schema,
		`CREATE TABLE IF NOT EXISTS crm_leads_cfg(id INTEGER PRIMARY KEY, data TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS crm_leads_log(id INTEGER PRIMARY KEY AUTOINCREMENT,
			at TEXT NOT NULL, ch TEXT NOT NULL, who TEXT NOT NULL, text TEXT NOT NULL, result TEXT NOT NULL)`,
	)
}

// Каналы → источник сделки в CRM (SRC в web/crm/crm.js).
var leadChannels = map[string]string{
	"wa": "WhatsApp", "ig": "Instagram", "fb": "Facebook", "th": "Threads",
	"tt": "TikTok", "tg": "Telegram", "site": "Сайт",
}

type leadCfg struct {
	On         bool     `json:"on"`
	Port       int      `json:"port"`       // порт приёма заявок; не тот, на котором работает Qoldau
	Public     bool     `json:"public"`     // слушать все адреса компьютера, а не только 127.0.0.1
	Key        string   `json:"key"`        // случайная часть адреса /hook/{key}/...
	Pipe       string   `json:"pipe"`       // воронка; пусто — первая
	Mode       string   `json:"mode"`       // rr — по очереди, load — тому, у кого меньше сделок в работе
	AtWork     bool     `json:"atWork"`     // только тем, кто сейчас на работе
	Managers   []string `json:"managers"`   // имена менеджеров (как «Ответственный» в CRM)
	Escalate   int      `json:"escalate"`   // минут на ответ; 0 — не передавать
	RRi        int      `json:"rri"`        // чья очередь
	MetaVerif  string   `json:"metaVerify"` // Verify Token, который вы вписываете в настройках вебхука Meta
	MetaSec    string   `json:"metaSecret"` // App Secret приложения Meta (подпись X-Hub-Signature-256)
	MetaTok    string   `json:"metaToken"`  // токен страницы/Instagram — чтобы узнать имя написавшего (необязательно)
	ThSec      string   `json:"thSecret"`   // App Secret приложения Threads
	ThOwn      string   `json:"thOwn"`      // свой ник в Threads — свои ответы заявками не считаются
	TtSec      string   `json:"ttSecret"`   // Client Secret приложения TikTok
	TgTok      string   `json:"tgToken"`    // токен бота Telegram от @BotFather
	PubURL     string   `json:"pubUrl"`     // адрес туннеля снаружи (https://…) — только чтобы показать готовые ссылки
	WaPhone    string   `json:"waPhone"`    // ID номера WhatsApp в Meta (phone_number_id): подставляется сам из первой заявки
	WaTok      string   `json:"waToken"`    // постоянный токен WhatsApp Cloud API — чтобы отвечать клиентам из CRM
	ChanSigned bool     `json:"chanSigned"` // каналы старых контактов подписаны (crmChanSignOld); решает сервер, не окно
}

var (
	leadsMu  sync.Mutex // настройки, очередь и обработка заявок — по одной
	leadsSrv struct {
		sync.Mutex
		srv  *http.Server
		addr string
		err  string
	}
	leadsTg struct {
		sync.Mutex
		gen   int
		state string
	}
	leadsSeen = struct {
		sync.Mutex
		m     map[string]bool
		order []string
	}{m: map[string]bool{}}
	leadsHTTP = &http.Client{Timeout: 70 * time.Second}
)

func leadsLoad() leadCfg {
	c := leadCfg{Port: 8091, Mode: "rr", Escalate: 15}
	var raw string
	if db.QueryRow(`SELECT data FROM crm_leads_cfg WHERE id=1`).Scan(&raw) == nil {
		json.Unmarshal([]byte(raw), &c)
	}
	for _, p := range c.secrets() {
		*p = secretOpen(*p)
	}
	return c
}

// secrets — поля с ключами и токенами: в базе лежат зашифрованными, в окно настроек не отдаются.
func (c *leadCfg) secrets() map[string]*string {
	return map[string]*string{"metaSecret": &c.MetaSec, "metaToken": &c.MetaTok, "thSecret": &c.ThSec, "ttSecret": &c.TtSec, "tgToken": &c.TgTok, "waToken": &c.WaTok}
}

func leadsSave(c leadCfg) {
	for _, p := range c.secrets() {
		*p = secretSeal(*p)
	}
	b, _ := json.Marshal(c)
	db.Exec(`INSERT INTO crm_leads_cfg(id,data) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, string(b))
}

func leadRand(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func leadsLog(ch, who, text, result string) {
	db.Exec(`INSERT INTO crm_leads_log(at,ch,who,text,result) VALUES(?,?,?,?,?)`, nowS(), ch, leadCut(who, 120), leadCut(text, 300), leadCut(result, 200))
	db.Exec(`DELETE FROM crm_leads_log WHERE id <= (SELECT MAX(id) FROM crm_leads_log) - 300`)
}

func leadCut(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

/* ---------- запуск: порт приёма и бот Telegram ---------- */

func crmLeadsStart() {
	leadsMu.Lock()
	var n int
	if db.QueryRow(`SELECT COUNT(*) FROM crm_leads_cfg`).Scan(&n) == nil && n > 0 {
		leadsSave(leadsLoad()) // ключи, записанные до шифрования, шифруются
		crmChanSignOld()
	}
	leadsMu.Unlock()
	leadsApply()
	go func() {
		for {
			func() {
				defer func() {
					if e := recover(); e != nil {
						log.Printf("Заявки: передача упала: %v", e)
					}
				}()
				leadsEscalate()
			}()
			time.Sleep(time.Minute)
		}
	}()
}

// leadsApply запускает или перезапускает приём заявок по текущим настройкам.
func leadsApply() {
	c := leadsLoad()
	addr := ""
	if c.On && c.Port > 0 && c.Port < 65536 && c.Key != "" {
		host := "127.0.0.1"
		if c.Public {
			host = ""
		}
		addr = net.JoinHostPort(host, strconv.Itoa(c.Port))
	}
	leadsSrv.Lock()
	if leadsSrv.addr != addr || (addr != "" && leadsSrv.srv == nil) {
		if leadsSrv.srv != nil {
			leadsSrv.srv.Close()
			leadsSrv.srv = nil
		}
		leadsSrv.addr, leadsSrv.err = addr, ""
		if addr != "" {
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				leadsSrv.err = "Порт " + strconv.Itoa(c.Port) + " занят или недоступен: " + err.Error()
			} else {
				srv := &http.Server{Handler: leadsHookHandler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 32 << 10}
				leadsSrv.srv = srv
				go srv.Serve(ln)
			}
		}
	}
	leadsSrv.Unlock()

	leadsTg.Lock()
	leadsTg.gen++
	gen := leadsTg.gen
	if c.On && c.TgTok != "" {
		leadsTg.state = "подключение…"
		go leadsTelegram(gen, c.TgTok)
	} else {
		leadsTg.state = ""
	}
	leadsTg.Unlock()
}

/* ---------- вебхуки ---------- */

func leadsHookHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		c := leadsLoad()
		if len(parts) != 3 || parts[0] != "hook" || !c.On || c.Key == "" || !hmac.Equal([]byte(parts[1]), []byte(c.Key)) {
			http.NotFound(w, r)
			return
		}
		src := parts[2]
		if r.Method == http.MethodGet && (src == "meta" || src == "threads") {
			// проверка адреса при подключении вебхука в кабинете Meta
			q := r.URL.Query()
			if q.Get("hub.mode") == "subscribe" && c.MetaVerif != "" && hmac.Equal([]byte(q.Get("hub.verify_token")), []byte(c.MetaVerif)) {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				io.WriteString(w, q.Get("hub.challenge"))
				return
			}
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method", 405)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "body", 400)
			return
		}
		var leads []lead
		switch src {
		case "meta":
			if !hubSigOK(c.MetaSec, body, r.Header.Get("X-Hub-Signature-256")) {
				leadsLog("meta", "", "", "отклонено: неверная подпись Meta")
				http.Error(w, "signature", 403)
				return
			}
			leads = parseMeta(body)
		case "threads":
			if !hubSigOK(c.ThSec, body, r.Header.Get("X-Hub-Signature-256")) {
				leadsLog("th", "", "", "отклонено: неверная подпись Threads")
				http.Error(w, "signature", 403)
				return
			}
			leads = parseThreads(body, c.ThOwn)
		case "tiktok":
			if !tiktokSigOK(c.TtSec, body, r.Header.Get("TikTok-Signature")) {
				leadsLog("tt", "", "", "отклонено: неверная подпись TikTok")
				http.Error(w, "signature", 403)
				return
			}
			leads = parseLoose(body, "tt")
		case "site":
			// у формы сайта нет подписи: ключ виден в коде страницы. Защита — поле-ловушка и лимит по адресу.
			// Ловушка — раньше лимита: боты, попавшиеся в неё, не занимают лимит настоящих посетителей
			if leads = parseSite(r, body); len(leads) > 0 && !siteAllowed(leadClientIP(r)) {
				http.Error(w, "too many requests", 429)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		// платформы ждут ответ быстро и повторяют запрос при ошибке — отвечаем сразу, разбираем после
		w.WriteHeader(200)
		io.WriteString(w, "ok")
		for _, l := range leads {
			leadEnqueue(l)
		}
	})
}

func hubSigOK(secret string, body []byte, hdr string) bool {
	if secret == "" || !strings.HasPrefix(hdr, "sha256=") {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(strings.ToLower(strings.TrimPrefix(hdr, "sha256="))))
}

// TikTok-Signature: t=<время>,s=<HMAC-SHA256 от "t.тело" секретом приложения>; старше 5 минут — не принимаем.
func tiktokSigOK(secret string, body []byte, hdr string) bool {
	if secret == "" {
		return false
	}
	var ts, sig string
	for _, p := range strings.Split(hdr, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch k {
		case "t":
			ts = v
		case "s":
			sig = v
		}
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return false
	}
	if d := now().Unix() - t; d > 300 || d < -300 {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	return hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(strings.ToLower(sig)))
}

/* ---------- разбор сообщений ---------- */

type lead struct {
	Ch    string // wa, ig, fb, th, tt, tg, site
	Ext   string // кто написал в этом канале: номер, id, ник
	Name  string
	Phone string
	User  string // ник (Telegram, Instagram, Threads)
	Email string
	Text  string
	MsgID string // чтобы не завести одну заявку дважды, если платформа повторит запрос
	Link  string
	Via   string // WhatsApp: ID номера компании, на который написали (phone_number_id)
	Form  bool   // пришло с формы сайта: channel в форме — только подпись источника, а не адрес для ответа
}

func parseMeta(body []byte) []lead {
	var p struct {
		Object string `json:"object"`
		Entry  []struct {
			Changes []struct {
				Field string          `json:"field"`
				Value json.RawMessage `json:"value"`
			} `json:"changes"`
			Messaging []struct {
				Sender  struct{ ID string } `json:"sender"`
				Message *struct {
					Mid    string `json:"mid"`
					Text   string `json:"text"`
					IsEcho bool   `json:"is_echo"`
					Att    []any  `json:"attachments"`
				} `json:"message"`
				Postback *struct {
					Title string `json:"title"`
				} `json:"postback"`
			} `json:"messaging"`
		} `json:"entry"`
	}
	if json.Unmarshal(body, &p) != nil {
		return nil
	}
	var out []lead
	for _, e := range p.Entry {
		for _, ch := range e.Changes {
			if ch.Field != "messages" || p.Object != "whatsapp_business_account" {
				continue
			}
			var v struct {
				Contacts []struct {
					Profile struct{ Name string } `json:"profile"`
					WaID    string                `json:"wa_id"`
				} `json:"contacts"`
				Messages []map[string]any `json:"messages"`
				Metadata struct {
					PhoneNumberID string `json:"phone_number_id"`
				} `json:"metadata"`
			}
			if json.Unmarshal(ch.Value, &v) != nil {
				continue
			}
			names := map[string]string{}
			for _, c := range v.Contacts {
				names[c.WaID] = c.Profile.Name
			}
			for _, m := range v.Messages {
				from := str(m["from"])
				if from == "" {
					continue
				}
				out = append(out, lead{Ch: "wa", Ext: from, Phone: from, Name: names[from], Text: waText(m), MsgID: "wa:" + str(m["id"]), Via: v.Metadata.PhoneNumberID})
			}
		}
		for _, m := range e.Messaging {
			ch := map[string]string{"instagram": "ig", "page": "fb"}[p.Object]
			if ch == "" || m.Sender.ID == "" {
				continue
			}
			text, mid := "", ""
			if m.Message != nil {
				if m.Message.IsEcho {
					continue // это наш собственный ответ
				}
				text, mid = m.Message.Text, m.Message.Mid
				if text == "" && len(m.Message.Att) > 0 {
					text = "[вложение]"
				}
			} else if m.Postback != nil {
				text = m.Postback.Title
			} else {
				continue // прочтения, реакции и т. п.
			}
			l := lead{Ch: ch, Ext: m.Sender.ID, Text: text}
			if mid != "" {
				l.MsgID = ch + ":" + mid
			}
			out = append(out, l)
		}
	}
	return out
}

func waText(m map[string]any) string {
	get := func(path ...string) string {
		var cur any = m
		for _, k := range path {
			mm, ok := cur.(map[string]any)
			if !ok {
				return ""
			}
			cur = mm[k]
		}
		return str(cur)
	}
	for _, p := range [][]string{{"text", "body"}, {"button", "text"}, {"interactive", "button_reply", "title"}, {"interactive", "list_reply", "title"},
		{"image", "caption"}, {"video", "caption"}, {"document", "caption"}} {
		if s := get(p...); s != "" {
			return s
		}
	}
	if t := str(m["type"]); t != "" && t != "text" {
		return "[" + t + "]"
	}
	return ""
}

func parseThreads(body []byte, own string) []lead {
	var p struct {
		Values json.RawMessage `json:"values"`
	}
	if json.Unmarshal(body, &p) != nil {
		return nil
	}
	type val struct {
		Field string `json:"field"`
		Value struct {
			ID        string `json:"id"`
			Username  string `json:"username"`
			Text      string `json:"text"`
			Permalink string `json:"permalink"`
		} `json:"value"`
	}
	var vs []val
	if json.Unmarshal(p.Values, &vs) != nil {
		var one val
		if json.Unmarshal(p.Values, &one) != nil {
			return nil
		}
		vs = []val{one}
	}
	own = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(own), "@"))
	var out []lead
	for _, v := range vs {
		u := v.Value.Username
		if u == "" || (own != "" && strings.ToLower(u) == own) || (v.Field != "replies" && v.Field != "mentions") {
			continue
		}
		kind := "Ответ под постом"
		if v.Field == "mentions" {
			kind = "Упоминание"
		}
		out = append(out, lead{Ch: "th", Ext: u, User: u, Name: "@" + u, Text: kind + ": " + v.Value.Text, Link: v.Value.Permalink, MsgID: "th:" + v.Value.ID})
	}
	return out
}

// parseLoose — для источников без строгого формата (TikTok, свои формы): ищет привычные поля на любой глубине.
func parseLoose(body []byte, ch string) []lead {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return nil
	}
	find := func(keys ...string) string {
		var walk func(any, int) string
		walk = func(x any, d int) string {
			if d > 6 {
				return ""
			}
			switch t := x.(type) {
			case map[string]any:
				for _, k := range keys {
					switch s := t[k].(type) {
					case string:
						if s != "" {
							return s
						}
					case float64:
						return strconv.FormatInt(int64(s), 10)
					}
				}
				ks := make([]string, 0, len(t))
				for k := range t {
					ks = append(ks, k)
				}
				sort.Strings(ks)
				for _, k := range ks {
					if s := walk(t[k], d+1); s != "" {
						return s
					}
				}
			case []any:
				for _, y := range t {
					if s := walk(y, d+1); s != "" {
						return s
					}
				}
			}
			return ""
		}
		return walk(v, 0)
	}
	// своё сообщение (эхо) не заявка
	if e := find("is_echo", "from_me", "direction"); e == "outbound" || e == "true" {
		return nil
	}
	l := lead{Ch: ch,
		Ext:   find("conversation_id", "from_user_id", "sender_id", "open_id", "user_id", "from", "chat_id"),
		Name:  find("display_name", "nickname", "from_name", "name"),
		User:  find("username", "unique_id"),
		Phone: find("phone", "phone_number", "tel"),
		Email: find("email"),
		Text:  find("text", "content", "message", "body", "comment"),
		MsgID: find("message_id", "msg_id", "event_id"),
	}
	if l.Ext == "" {
		l.Ext = firstSet(l.Phone, l.User, l.Email)
	}
	if l.Ext == "" {
		return nil
	}
	if l.MsgID != "" {
		l.MsgID = ch + ":" + l.MsgID
	}
	return []lead{l}
}

func firstSet(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}

// parseSite — форма на сайте (обычная или JSON): name, phone, email, text/message/comment, channel (необязательно).
func parseSite(r *http.Request, body []byte) []lead {
	f := map[string]string{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var m map[string]any
		if json.Unmarshal(body, &m) != nil {
			return nil
		}
		for k, v := range m {
			switch t := v.(type) {
			case string:
				f[k] = t
			case float64:
				f[k] = strconv.FormatInt(int64(t), 10)
			}
		}
	} else {
		q, err := url.ParseQuery(string(body))
		if err != nil {
			return nil
		}
		for k := range q {
			f[k] = fromCP1251(q.Get(k))
		}
	}
	if f["website"] != "" || f["_hp"] != "" {
		return nil // поле-ловушка: человек его не видит и не заполняет, бот заполняет
	}
	ch := f["channel"]
	if leadChannels[ch] == "" {
		ch = "site"
	}
	l := lead{Ch: ch, Name: f["name"], Phone: f["phone"], Email: f["email"], Text: firstSet(f["text"], f["message"], f["comment"]), Form: true}
	if f["page"] != "" {
		l.Link = f["page"]
	}
	l.Ext = firstSet(digitsKZ(l.Phone), strings.ToLower(l.Email))
	if l.Ext == "" {
		return nil
	}
	return []lead{l}
}

// digitsKZ — как digits() в CRM: 8 777… и 777… → 7777…
func digitsKZ(p string) string {
	var b strings.Builder
	for _, r := range p {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 11 && d[0] == '8' {
		d = "7" + d[1:]
	}
	if len(d) == 10 {
		d = "7" + d
	}
	return d
}

func fmtPhoneKZ(d string) string {
	if len(d) == 11 && d[0] == '7' {
		return fmt.Sprintf("+7 %s %s %s %s", d[1:4], d[4:7], d[7:9], d[9:])
	}
	if d != "" {
		return "+" + d
	}
	return ""
}

/* ---------- Telegram: бот, сервер сам забирает сообщения ---------- */

func leadsTelegram(gen int, token string) {
	alive := func() bool { leadsTg.Lock(); defer leadsTg.Unlock(); return leadsTg.gen == gen }
	set := func(s string) {
		leadsTg.Lock()
		if leadsTg.gen == gen {
			leadsTg.state = s
		}
		leadsTg.Unlock()
	}
	offset := int64(0)
	for alive() {
		resp, err := leadsHTTP.Get("https://api.telegram.org/bot" + token + "/getUpdates?timeout=50&allowed_updates=%5B%22message%22%5D&offset=" + strconv.FormatInt(offset, 10))
		if err != nil {
			set("нет связи с Telegram, пробую снова")
			time.Sleep(15 * time.Second)
			continue
		}
		var p struct {
			OK     bool   `json:"ok"`
			Desc   string `json:"description"`
			Result []struct {
				ID      int64 `json:"update_id"`
				Message *struct {
					ID   int64 `json:"message_id"`
					Chat struct {
						ID   int64  `json:"id"`
						Type string `json:"type"`
					} `json:"chat"`
					From struct {
						First string `json:"first_name"`
						Last  string `json:"last_name"`
						User  string `json:"username"`
						Bot   bool   `json:"is_bot"`
					} `json:"from"`
					Text    string `json:"text"`
					Caption string `json:"caption"`
					Contact *struct {
						Phone string `json:"phone_number"`
					} `json:"contact"`
				} `json:"message"`
			} `json:"result"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&p)
		resp.Body.Close()
		if err != nil || !p.OK {
			if p.Desc != "" {
				set("Telegram: " + p.Desc)
			} else {
				set("Telegram не ответил, пробую снова")
			}
			time.Sleep(30 * time.Second)
			continue
		}
		set("работает")
		for _, u := range p.Result {
			offset = u.ID + 1
			m := u.Message
			if m == nil || m.Chat.Type != "private" || m.From.Bot || !alive() {
				continue
			}
			text := firstSet(m.Text, m.Caption)
			if text == "/start" {
				text = "Нажал «Старт» в боте"
			}
			l := lead{Ch: "tg", Ext: strconv.FormatInt(m.Chat.ID, 10), User: m.From.User,
				Name: strings.TrimSpace(m.From.First + " " + m.From.Last), Text: text, MsgID: "tg:" + strconv.FormatInt(m.Chat.ID, 10) + ":" + strconv.FormatInt(m.ID, 10)}
			if m.Contact != nil {
				l.Phone = m.Contact.Phone
				if l.Text == "" {
					l.Text = "Отправил свой номер"
				}
			}
			leadHandle(l)
		}
	}
}

// metaName — имя написавшего в Instagram или Messenger (в самом вебхуке его нет). Нужен токен; без него — пусто.
func metaName(ch, id, token string) (name, user string) {
	if token == "" || id == "" {
		return
	}
	fields := "name,username"
	if ch == "fb" {
		fields = "first_name,last_name"
	}
	cl := &http.Client{Timeout: 6 * time.Second}
	resp, err := cl.Get("https://graph.facebook.com/" + url.PathEscape(id) + "?fields=" + fields + "&access_token=" + url.QueryEscape(token))
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var p map[string]any
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&p) != nil {
		return
	}
	if ch == "fb" {
		return strings.TrimSpace(str(p["first_name"]) + " " + str(p["last_name"])), ""
	}
	return str(p["name"]), str(p["username"])
}

/* ---------- заявка → контакт, сделка, задача ---------- */

func leadSeen(id string) bool {
	if id == "" || strings.HasSuffix(id, ":") {
		return false
	}
	leadsSeen.Lock()
	defer leadsSeen.Unlock()
	if leadsSeen.m[id] {
		return true
	}
	leadsSeen.m[id] = true
	leadsSeen.order = append(leadsSeen.order, id)
	if len(leadsSeen.order) > 5000 {
		delete(leadsSeen.m, leadsSeen.order[0])
		leadsSeen.order = leadsSeen.order[1:]
	}
	return false
}

func leadHandle(l lead) {
	defer func() {
		if e := recover(); e != nil {
			log.Printf("Заявки: ошибка разбора: %v", e)
		}
	}()
	if leadSeen(l.MsgID) {
		return
	}
	l.Ext = leadCut(l.Ext, 100)
	if l.Ch == "wa" && leadDigitsRe.MatchString(l.Via) {
		leadsLearnWa(l.Via)
	}
	if (l.Ch == "ig" || l.Ch == "fb") && l.Name == "" {
		n, u := metaName(l.Ch, l.Ext, leadsLoad().MetaTok)
		l.Name, l.User = n, firstSet(l.User, u)
	}
	res := leadProcess(l)
	leadsLog(l.Ch, firstSet(l.Name, l.User, l.Phone, l.Ext), l.Text, res)
}

func crmScan(col string) []map[string]any {
	rows, err := db.Query(`SELECT data FROM crm_docs WHERE col=? AND deleted=0`, col)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(raw), &m) == nil && m != nil {
			out = append(out, m)
		}
	}
	return out
}

// crmSysPut — запись от имени самой CRM (заявки). Вызывать под crmMu.
// crmChanSignOld один раз подписывает каналы контактов, записанные до подписи (crmcard.go): тогда ответа из CRM
// ещё не было и подделывать каналы было незачем. Без настроек заявок каналы мог записать только не сервер — их не трогаем.
// Вызывать под leadsMu.
func crmChanSignOld() {
	c := leadsLoad()
	if c.ChanSigned || fileKey == nil {
		return
	}
	crmMu.Lock()
	for _, x := range crmScan("clients") {
		id := str(x["id"])
		if str(x["chanSig"]) == "" && crmChanSig(id, x) != "" {
			crmChanSign(id, x)
			out, _ := json.Marshal(x)
			seq := crmCurSeq() + 1
			if _, err := db.Exec(`UPDATE crm_docs SET data=?, seq=? WHERE col='clients' AND id=? AND deleted=0`, string(out), seq, id); err == nil {
				crmSeq = seq
			}
		}
	}
	crmMu.Unlock()
	c.ChanSigned = true
	leadsSave(c)
}

func crmSysPut(col, id string, m map[string]any) {
	m["id"] = id
	m["updBy"] = "leads"
	if m["by"] == nil {
		m["by"] = "leads"
	}
	m["updated"] = now().UnixMilli()
	out, _ := json.Marshal(m)
	seq := crmCurSeq() + 1
	if _, err := db.Exec(`INSERT INTO crm_docs(col,id,data,seq,deleted,updated_at,updated_by) VALUES(?,?,?,?,0,?,0)
		ON CONFLICT(col,id) DO UPDATE SET data=excluded.data, seq=excluded.seq, deleted=0, updated_at=excluded.updated_at, updated_by=0`,
		col, id, string(out), seq, nowS()); err == nil {
		crmSeq = seq
	}
}

// Первый этап выбранной воронки (как openSt() в CRM; без настроек — «Неразобранное»).
func leadFirstStage(pipeID string) (string, string) {
	p := crmGetDoc("settings", "pipeline")
	stageOf := func(st any) string {
		if a, ok := st.([]any); ok && len(a) > 0 {
			if s, ok := a[0].(map[string]any); ok && str(s["id"]) != "" {
				return str(s["id"])
			}
		}
		return ""
	}
	if p != nil {
		if ps, ok := p["pipes"].([]any); ok && len(ps) > 0 {
			pick, _ := ps[0].(map[string]any)
			for _, x := range ps {
				if m, ok := x.(map[string]any); ok && str(m["id"]) == pipeID {
					pick = m
				}
			}
			if pick != nil {
				if s := stageOf(pick["stages"]); s != "" {
					return str(pick["id"]), s
				}
				return str(pick["id"]), "inbox"
			}
		}
		if s := stageOf(p["stages"]); s != "" {
			return "main", s
		}
	}
	return "main", "inbox"
}

func dealOpen(d map[string]any) bool { s := str(d["stage"]); return s != "won" && s != "lost" }

func dealHasClient(d map[string]any, cid string) bool {
	if str(d["client"]) == cid {
		return true
	}
	if a, ok := d["contacts"].([]any); ok {
		for _, x := range a {
			if str(x) == cid {
				return true
			}
		}
	}
	return false
}

// Кто сейчас на работе (зелёный статус в учёте времени) — по имени, как оно записано в CRM.
func managerAtWork(name string) bool {
	rows, err := db.Query(`SELECT id FROM users WHERE active=1 AND name=?`, name)
	if err != nil {
		return false
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	day := todayS()
	for _, id := range ids {
		wd, ok := getWorkday(id, day)
		if liveStatus(id, day, wd, ok).Color == "green" {
			return true
		}
	}
	return false
}

// leadPick выбирает ответственного. exclude — кому уже не отдавать (при передаче). Под leadsMu и crmMu.
func leadPick(c *leadCfg, deals []map[string]any, exclude string, onlyWork bool) string {
	var cand []string
	for _, m := range c.Managers {
		m = strings.TrimSpace(m)
		if m != "" && m != exclude {
			cand = append(cand, m)
		}
	}
	if len(cand) == 0 {
		return ""
	}
	if onlyWork {
		var w []string
		for _, m := range cand {
			if managerAtWork(m) {
				w = append(w, m)
			}
		}
		if len(w) == 0 {
			if exclude != "" {
				return "" // передавать некому: никого нет на работе
			}
			w = cand // новую заявку не теряем: по очереди среди всех
		}
		cand = w
	}
	if c.Mode == "load" {
		n := map[string]int{}
		for _, d := range deals {
			if dealOpen(d) {
				n[str(d["manager"])]++
			}
		}
		best := ""
		for i := 0; i < len(cand); i++ {
			m := cand[(c.RRi+i)%len(cand)]
			if best == "" || n[m] < n[best] {
				best = m
			}
		}
		c.RRi++
		return best
	}
	m := cand[c.RRi%len(cand)]
	c.RRi++
	return m
}

func leadProcess(l lead) string {
	if leadChannels[l.Ch] == "" {
		return "неизвестный канал"
	}
	leadsMu.Lock()
	defer leadsMu.Unlock()
	c := leadsLoad()
	crmMu.Lock()
	defer crmMu.Unlock()
	ms := now().UnixMilli()
	chName := leadChannels[l.Ch]
	key := l.Ch + ":" + l.Ext
	if l.Form {
		key = "site:" + l.Ext // адрес из формы сайта не становится адресом WhatsApp или Instagram для ответа
	}
	ph := digitsKZ(l.Phone)
	if len(ph) < 10 {
		ph = ""
	}
	text := leadCut(l.Text, 2000)
	if l.Link != "" {
		text += "\n" + leadCut(l.Link, 300)
	}

	// 1. уже знакомый контакт? по каналу, номеру, нику Telegram
	clients := crmScan("clients")
	var cl map[string]any
	for _, x := range clients {
		if crmChanOK(x) { // каналы, дописанные не сервером, не считаются (crmcard.go)
			for _, e := range crmExtList(x["ext"]) {
				if e == key {
					cl = x
				}
			}
		}
		if cl == nil && ph != "" && (digitsKZ(str(x["phone"])) == ph || digitsKZ(str(x["phone2"])) == ph) {
			cl = x
		}
		if cl == nil && l.Ch == "tg" && l.User != "" && strings.EqualFold(strings.TrimPrefix(str(x["tg"]), "@"), l.User) {
			cl = x
		}
		if cl != nil {
			break
		}
	}
	deals := crmScan("deals")
	handle := ""
	if u := strings.TrimPrefix(strings.TrimSpace(l.User), "@"); u != "" {
		handle = "@" + u
	}
	who := leadCut(firstSet(l.Name, handle, fmtPhoneKZ(ph), l.Email, chName+" "+leadCut(l.Ext, 20)), 120)

	if cl != nil {
		cid := str(cl["id"])
		// помним этот канал у контакта (и номер компании, на который написали в WhatsApp) и подписываем каналы.
		// Каналы без верной подписи (дописаны из окна) не переносим; «imp:…» от переноса из старой CRM сохраняем
		valid := crmChanOK(cl)
		var ext []any
		has := false
		for _, e := range crmExtList(cl["ext"]) {
			if valid || !crmChanRe.MatchString(e) {
				ext = append(ext, e)
				has = has || e == key
			}
		}
		via := ""
		if l.Ch == "wa" && leadDigitsRe.MatchString(l.Via) {
			via = l.Via
		}
		if !has || !valid || (via != "" && str(cl["waVia"]) != via) {
			if !has {
				ext = append(ext, key)
			}
			cl["ext"] = ext
			if !valid {
				delete(cl, "waVia") // номер компании без верной подписи тоже не переносим
			}
			if via != "" {
				cl["waVia"] = via
			}
			if ph != "" && str(cl["phone"]) == "" {
				cl["phone"] = fmtPhoneKZ(ph)
			}
			crmChanSign(cid, cl)
			crmSysPut("clients", cid, cl)
		}
		var open map[string]any
		for _, d := range deals {
			if dealHasClient(d, cid) && dealOpen(d) && (open == nil || leadNum(d["created"]) > leadNum(open["created"])) {
				open = d
			}
		}
		if open != nil {
			did := str(open["id"])
			crmSysPut("notes", "ld"+leadRand(8), map[string]any{"ref": "deals/" + did, "type": "msg", "text": chName + ": " + text, "at": ms})
			// задача «Ответить», если открытой ещё нет
			hasTask := false
			for _, t := range crmScan("tasks") {
				if str(t["deal"]) == did && t["done"] != true && t["lead"] == true {
					hasTask = true
				}
			}
			mgr := str(open["manager"])
			if !hasTask {
				leadTask(did, cid, mgr, chName, ms)
			}
			return "новое сообщение в сделке «" + str(open["title"]) + "»" + leadIf(mgr != "", " · "+mgr, "")
		}
		// контакт есть, сделки в работе нет — новая сделка тому же ответственному, если он ещё в списке
		mgr := str(cl["manager"])
		inList := false
		for _, m := range c.Managers {
			inList = inList || m == mgr
		}
		if mgr == "" || !inList || (c.AtWork && !managerAtWork(mgr)) {
			mgr = leadPick(&c, deals, "", c.AtWork)
			leadsSave(c)
		}
		did := leadDeal(c, cid, who, chName, l.Ch, mgr, text, ms)
		leadTask(did, cid, mgr, chName, ms)
		return "повторное обращение → новая сделка" + leadIf(mgr != "", " · "+mgr, "")
	}

	// 2. новый человек: контакт, сделка, задача
	mgr := leadPick(&c, deals, "", c.AtWork)
	leadsSave(c)
	cid := "ld" + leadRand(8)
	nc := map[string]any{"name": who, "status": "lead", "source": l.Ch, "manager": mgr, "created": ms, "ext": []string{key}}
	if l.Ch == "wa" && leadDigitsRe.MatchString(l.Via) {
		nc["waVia"] = l.Via
	}
	crmChanSign(cid, nc)
	if ph != "" {
		nc["phone"] = fmtPhoneKZ(ph)
	}
	if l.Email != "" {
		nc["email"] = leadCut(l.Email, 200)
	}
	if l.Ch == "tg" && l.User != "" {
		nc["tg"] = l.User
	}
	if l.User != "" && l.Ch != "tg" {
		nc["note"] = chName + ": @" + strings.TrimPrefix(l.User, "@")
	}
	crmSysPut("clients", cid, nc)
	did := leadDeal(c, cid, who, chName, l.Ch, mgr, text, ms)
	leadTask(did, cid, mgr, chName, ms)
	return "новая сделка" + leadIf(mgr != "", " · "+mgr, " · без ответственного (добавьте менеджеров)")
}

func leadDeal(c leadCfg, cid, who, chName, ch, mgr, text string, ms int64) string {
	pid, st := leadFirstStage(c.Pipe)
	did := "ld" + leadRand(8)
	crmSysPut("deals", did, map[string]any{"title": chName + ": " + who, "client": cid, "manager": mgr, "amount": 0,
		"pipe": pid, "stage": st, "source": ch, "created": ms, "stageAt": ms, "lead": true})
	crmSysPut("notes", "ld"+leadRand(8), map[string]any{"ref": "deals/" + did, "type": "msg", "text": "Заявка из " + chName + ": " + text, "at": ms})
	return did
}

func leadTask(did, cid, mgr, chName string, ms int64) {
	t := now()
	crmSysPut("tasks", "ld"+leadRand(8), map[string]any{"text": "Ответить на заявку (" + chName + ")", "type": "call", "prio": "high",
		"deal": did, "client": cid, "manager": mgr, "due": t.Format("2006-01-02"), "time": t.Format("15:04"),
		"done": false, "created": ms, "lead": true, "leadAt": ms})
}

func leadNum(v any) float64 { f, _ := v.(float64); return f }

func leadIf(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

// leadsEscalate: заявку не взяли (задача «Ответить» не закрыта) за N минут — передаём следующему, кто на работе.
func leadsEscalate() {
	leadsMu.Lock()
	defer leadsMu.Unlock()
	c := leadsLoad()
	if !c.On || c.Escalate <= 0 || len(c.Managers) < 2 {
		return
	}
	crmMu.Lock()
	defer crmMu.Unlock()
	ms := now().UnixMilli()
	deals := crmScan("deals")
	byID := map[string]map[string]any{}
	for _, d := range deals {
		byID[str(d["id"])] = d
	}
	changed := false
	for _, t := range crmScan("tasks") {
		if t["lead"] != true || t["done"] == true || leadNum(t["esc"]) >= 3 || ms-int64(leadNum(t["leadAt"])) < int64(c.Escalate)*60000 {
			continue
		}
		old := str(t["manager"])
		nm := leadPick(&c, deals, old, true)
		changed = true
		if nm == "" {
			continue
		}
		t["manager"], t["esc"], t["leadAt"] = nm, leadNum(t["esc"])+1, ms
		crmSysPut("tasks", str(t["id"]), t)
		if d := byID[str(t["deal"])]; d != nil {
			if str(d["manager"]) == old {
				d["manager"] = nm
				crmSysPut("deals", str(d["id"]), d)
			}
			crmSysPut("notes", "ld"+leadRand(8), map[string]any{"ref": "deals/" + str(d["id"]), "type": "event",
				"text": fmt.Sprintf("Заявку не взяли за %d мин: %s → %s", c.Escalate, leadIf(old != "", old, "—"), nm), "at": ms})
		}
		if cl := crmGetDoc("clients", str(t["client"])); cl != nil && str(cl["manager"]) == old {
			cl["manager"] = nm
			crmSysPut("clients", str(t["client"]), cl)
		}
	}
	if changed {
		leadsSave(c)
	}
}

/* ---------- настройки в CRM (только администратор CRM: директор и администратор Qoldau) ---------- */

func leadsAdmin(w http.ResponseWriter, u *User) bool {
	if crmRoleOf(u) != "admin" {
		fail(w, 403, "Заявки из соцсетей настраивает директор")
		return false
	}
	return true
}

func leadsStatus(c leadCfg) map[string]any {
	leadsSrv.Lock()
	st := map[string]any{"listening": leadsSrv.srv != nil, "addr": leadsSrv.addr, "err": leadsSrv.err}
	leadsSrv.Unlock()
	leadsTg.Lock()
	st["tg"] = leadsTg.state
	leadsTg.Unlock()
	var logs []map[string]any
	rows, err := db.Query(`SELECT at,ch,who,text,result FROM crm_leads_log ORDER BY id DESC LIMIT 30`)
	if err == nil {
		for rows.Next() {
			var at, ch, who, text, res string
			if rows.Scan(&at, &ch, &who, &text, &res) == nil {
				logs = append(logs, map[string]any{"at": at, "ch": ch, "who": who, "text": text, "result": res})
			}
		}
		rows.Close()
	}
	set := map[string]bool{}
	for k, p := range c.secrets() {
		set[k] = *p != ""
		*p = "" // ключи и токены в окно не уходят: их видно только тому, кто вписал
	}
	return map[string]any{"cfg": c, "secretsSet": set, "status": st, "log": logs, "channels": leadChannels}
}

func hLeadsGet(w http.ResponseWriter, r *http.Request, u *User) {
	if !leadsAdmin(w, u) {
		return
	}
	writeJSON(w, leadsStatus(leadsLoad()))
}

func hLeadsPut(w http.ResponseWriter, r *http.Request, u *User) {
	if !leadsAdmin(w, u) {
		return
	}
	var body struct {
		leadCfg
		Clear []string `json:"clear"` // какие ключи стереть (пустое поле значит «не менять»)
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body) != nil {
		fail(w, 400, "Неверные настройки")
		return
	}
	in := body.leadCfg
	in.WaPhone = strings.TrimSpace(in.WaPhone)
	if in.WaPhone != "" && !leadDigitsRe.MatchString(in.WaPhone) {
		fail(w, 400, "ID номера WhatsApp — только цифры (Meta → WhatsApp → API Setup → Phone number ID)")
		return
	}
	if in.On && (in.Port < 1024 || in.Port > 65535 || in.Port == cfg.Port) {
		fail(w, 400, "Порт приёма заявок — от 1024 до 65535 и не тот, на котором работает Qoldau")
		return
	}
	if in.Mode != "load" {
		in.Mode = "rr"
	}
	if in.Escalate < 0 || in.Escalate > 1440 {
		in.Escalate = 0
	}
	var mg []string
	seen := map[string]bool{}
	for _, m := range in.Managers {
		m = leadCut(m, 80)
		if m != "" && !seen[m] {
			seen[m] = true
			mg = append(mg, m)
		}
	}
	in.Managers = mg
	in.PubURL = strings.TrimRight(leadCut(in.PubURL, 200), "/")
	if in.PubURL != "" && !strings.HasPrefix(in.PubURL, "https://") {
		fail(w, 400, "Публичный адрес должен начинаться с https:// — соцсети шлют заявки только на https")
		return
	}
	leadsMu.Lock()
	old := leadsLoad()
	in.RRi = old.RRi
	in.ChanSigned = true // настройки сохраняют после запуска, когда старые каналы уже подписаны (crmChanSignOld)
	clr := map[string]bool{}
	for _, k := range body.Clear {
		clr[k] = true
	}
	oldS := old.secrets()
	for k, p := range in.secrets() {
		if *p = leadCut(strings.TrimSpace(*p), 500); *p == "" && !clr[k] {
			*p = *oldS[k]
		}
	}
	if in.Key == "" || len(in.Key) < 24 {
		in.Key = leadRand(16)
	}
	leadsSave(in)
	leadsMu.Unlock()
	leadsApply()
	time.Sleep(150 * time.Millisecond) // порт успевает открыться — статус уже верный
	writeJSON(w, leadsStatus(leadsLoad()))
}

func hLeadsTest(w http.ResponseWriter, r *http.Request, u *User) {
	if !leadsAdmin(w, u) {
		return
	}
	var in struct {
		Ch string `json:"ch"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	if leadChannels[in.Ch] == "" {
		in.Ch = "ig"
	}
	l := lead{Ch: in.Ch, Ext: "test-" + leadRand(4), Name: "Тестовая заявка · " + leadChannels[in.Ch], Text: "Здравствуйте! Сколько стоит обучение?"}
	res := leadProcess(l)
	leadsLog(l.Ch, l.Name, l.Text, res+" (проверка)")
	writeJSON(w, map[string]any{"ok": true, "result": res})
}

// fromCP1251 — старые сайты присылают форму в Windows-1251; если строка не UTF-8, читаем её как 1251.
func fromCP1251(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case c >= 0xC0:
			b.WriteRune(rune(0x410 + int(c) - 0xC0))
		case c == 0xA8:
			b.WriteRune('Ё')
		case c == 0xB8:
			b.WriteRune('ё')
		case c == 0xB9:
			b.WriteRune('№')
		default:
			b.WriteRune(' ')
		}
	}
	return b.String()
}

/* ---------- очередь заявок и защита формы сайта ---------- */

// Заявки разбираются по одной в отдельном обработчике: поток с формы не плодит тысячи горутин,
// а запись в CRM и так идёт по очереди (crmMu). Если очередь переполнена, лишнее отбрасывается с записью в журнал.
var (
	leadQ     = make(chan lead, 500)
	leadQOnce sync.Once
	leadQFull atomic.Int64
)

func leadEnqueue(l lead) {
	leadQOnce.Do(func() {
		go func() {
			for l := range leadQ {
				leadHandle(l)
			}
		}()
	})
	select {
	case leadQ <- l:
	default:
		if leadQFull.Add(1)%100 == 1 {
			leadsLog(l.Ch, "", "", "отброшено: очередь заявок переполнена (слишком много заявок сразу)")
		}
	}
}

// leadClientIP — по какому адресу считать лимит формы сайта; пусто — настоящий адрес не узнать.
// Через туннель (Cloudflare Tunnel, ngrok…) запрос приходит с этого компьютера или из сети офиса, а адрес
// посетителя — в заголовке туннеля: Cf-Connecting-Ip, X-Real-Ip или последний адрес в X-Forwarded-For.
// Запросу прямо из интернета такие заголовки не помогут: их подделал бы кто угодно.
func leadClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip == nil || !(ip.IsLoopback() || ip.IsPrivate()) {
		return host
	}
	for _, h := range []string{r.Header.Get("Cf-Connecting-Ip"), r.Header.Get("X-Real-Ip")} {
		if h = strings.TrimSpace(h); net.ParseIP(h) != nil {
			return h
		}
	}
	if xs := strings.Split(r.Header.Get("X-Forwarded-For"), ","); len(xs) > 0 {
		if h := strings.TrimSpace(xs[len(xs)-1]); net.ParseIP(h) != nil {
			return h // последний адрес дописал сам туннель, первые мог прислать посетитель
		}
	}
	return "" // туннель не сказал, кто отправил: действует только общий предел
}

// С одного адреса — не больше 5 заявок за 10 минут, со всех — не больше 200 в час.
var siteRate = struct {
	sync.Mutex
	ip  map[string][]time.Time
	all []time.Time
}{ip: map[string][]time.Time{}}

func siteAllowed(ip string) bool {
	siteRate.Lock()
	defer siteRate.Unlock()
	t := now()
	keep := func(l []time.Time, d time.Duration) []time.Time {
		out := l[:0]
		for _, x := range l {
			if t.Sub(x) < d {
				out = append(out, x)
			}
		}
		return out
	}
	// общий предел — первым: отбитые запросы не заводят в памяти новых адресов
	if siteRate.all = keep(siteRate.all, time.Hour); len(siteRate.all) >= 200 {
		return false
	}
	if ip != "" {
		l := keep(siteRate.ip[ip], 10*time.Minute)
		if len(l) >= 5 {
			siteRate.ip[ip] = l
			return false
		}
		siteRate.ip[ip] = append(l, t)
	}
	siteRate.all = append(siteRate.all, t)
	if len(siteRate.ip) > 1000 { // старые адреса не копятся
		for k, v := range siteRate.ip {
			if v = keep(v, 10*time.Minute); len(v) == 0 {
				delete(siteRate.ip, k)
			} else {
				siteRate.ip[k] = v
			}
		}
	}
	return true
}
