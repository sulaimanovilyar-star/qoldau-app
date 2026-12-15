package main

// Единая карточка клиента в CRM и ответ клиенту прямо из CRM.
//
//  1. GET /api/crm/clients/{id}/sales — договоры, оплаты, график и долг этого человека из раздела «Продажи».
//     Ищем по телефону: телефон в договоре, у студента или у его родителей. Кто что видит — как в «Продажах»:
//     директор и администратор — всё, РОП — договоры своего отдела, продажник — только свои.
//  2. POST /api/crm/reply — ответить в WhatsApp, Instagram, Facebook или Telegram через официальные API.
//     Кому писать, сервер берёт из карточки контакта (то, что записал приём заявок, crmleads.go):
//     адрес получателя из окна не принимается, поэтому написать на чужой номер или id нельзя.
//     Ответ записывается в историю сделки или контакта.

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

func init() {
	auditNames["GET /api/crm/clients/{id}/sales"] = "Смотрел договоры и оплаты клиента в CRM"
	auditNames["POST /api/crm/reply"] = "Ответил клиенту из CRM"
	auditNames["PUT /api/crm/leads"] = "Изменил настройки заявок из соцсетей"
}

/* ---------- ключи и токены в базе ---------- */

const secretPrefix = "enc1:"

// secretSeal шифрует ключ ключом документов (data\secret.key). Ключ документов лежит отдельно от базы,
// поэтому копия базы без него токенов не раскрывает. Без загруженного ключа значение остаётся как есть.
func secretSeal(s string) string {
	if s == "" || strings.HasPrefix(s, secretPrefix) {
		return s
	}
	a, err := gcm()
	if err != nil {
		return s
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return s
	}
	return secretPrefix + base64.RawStdEncoding.EncodeToString(a.Seal(nonce, nonce, []byte(s), []byte("qoldau-secret")))
}

// secretOpen — обратно. Если расшифровать нельзя (нет ключа), значение не теряется: остаётся зашифрованным.
func secretOpen(s string) string {
	if !strings.HasPrefix(s, secretPrefix) {
		return s
	}
	a, err := gcm()
	if err != nil {
		return s
	}
	b, err := base64.RawStdEncoding.DecodeString(s[len(secretPrefix):])
	if err != nil || len(b) < a.NonceSize() {
		return s
	}
	out, err := a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], []byte("qoldau-secret"))
	if err != nil {
		return s
	}
	return string(out)
}

var leadDigitsRe = regexp.MustCompile(`^[0-9]{5,25}$`)

// leadsLearnWa подставляет ID номера WhatsApp из первой заявки, если его ещё не вписали; вписанный не меняется.
// Отвечают клиенту с того номера компании, на который он сам написал (waVia в контакте), а этот ID — запасной.
func leadsLearnWa(id string) {
	leadsMu.Lock()
	defer leadsMu.Unlock()
	c := leadsLoad()
	if c.WaPhone != "" {
		return
	}
	c.WaPhone = id
	leadsSave(c)
}

/* ---------- каналы контакта: подпись сервера ---------- */

// Каналы контакта — откуда человек писал (wa:…, ig:…, tg:… в поле ext) и номер компании для ответа в WhatsApp (waVia) —
// записывает приём заявок. По ним уходят ответы из CRM и находится знакомый контакт, поэтому сервер подписывает их
// своим ключом вместе с ID контакта. Окно может вернуть запись как была (отмена удаления, корзина), но дописать
// чужой адрес или перенести подпись на другой контакт не может: такие каналы не считаются.
var crmChanRe = regexp.MustCompile(`^(wa|ig|fb|tg|tt|th|site):`)

var chanTmp struct {
	sync.Once
	k []byte
}

func crmChanKey() []byte {
	if fileKey != nil {
		return fileKey
	}
	chanTmp.Do(func() { chanTmp.k = make([]byte, 32); rand.Read(chanTmp.k) }) // без ключа шифрования — до перезапуска
	return chanTmp.k
}

// crmExtList — значения ext списком: строка от переноса из старой CRM («imp:…») или список каналов.
func crmExtList(v any) []string {
	var out []string
	switch x := v.(type) {
	case string:
		if x != "" {
			out = append(out, x)
		}
	case []string:
		out = append(out, x...)
	case []any:
		for _, e := range x {
			if s := str(e); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func crmChanSig(id string, c map[string]any) string {
	var keys []string
	for _, s := range crmExtList(c["ext"]) {
		if crmChanRe.MatchString(s) {
			keys = append(keys, s)
		}
	}
	if len(keys) == 0 || id == "" {
		return ""
	}
	sort.Strings(keys)
	m := hmac.New(sha256.New, crmChanKey())
	io.WriteString(m, "qoldau-chan\n"+id+"\n"+str(c["waVia"])+"\n"+strings.Join(keys, "\n"))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// crmChanSign подписывает каналы перед тем, как сервер запишет контакт.
func crmChanSign(id string, c map[string]any) {
	if s := crmChanSig(id, c); s != "" {
		c["chanSig"] = s
	} else {
		delete(c, "chanSig")
	}
}

// crmChanOK: каналы контакта записал сервер, и с тех пор их не меняли.
func crmChanOK(c map[string]any) bool {
	s := crmChanSig(str(c["id"]), c)
	return s != "" && hmac.Equal([]byte(s), []byte(str(c["chanSig"])))
}

/* ---------- договоры и оплаты клиента ---------- */

type crmSalePay struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
	Method string `json:"method,omitempty"`
}

type crmSalePlan struct {
	Due       string `json:"due"`
	Amount    int64  `json:"amount"`
	Remaining int64  `json:"remaining"`
	Overdue   int    `json:"overdue,omitempty"`
}

type crmSale struct {
	ID         int64         `json:"id"`
	ContractNo string        `json:"contract_no"`
	Date       string        `json:"date"`
	Program    string        `json:"program"`
	Client     string        `json:"client"`
	Manager    string        `json:"manager"`
	Amount     int64         `json:"amount"`
	Paid       int64         `json:"paid"`
	Left       int64         `json:"left"`
	Refund     int64         `json:"refund,omitempty"`
	Status     string        `json:"status"`
	StatusName string        `json:"status_name"`
	Overdue    int           `json:"overdue,omitempty"`
	NextDue    string        `json:"next_due,omitempty"`
	NextAmount int64         `json:"next_amount,omitempty"`
	Student    string        `json:"student,omitempty"`
	Match      string        `json:"match"` // по какому телефону нашли: договор, студент, мама, папа
	Payments   []crmSalePay  `json:"payments"`
	Plan       []crmSalePlan `json:"plan"`
}

// crmPhonesOf — телефоны контакта CRM (11 цифр, 7…), включая номер WhatsApp из заявки.
func crmPhonesOf(c map[string]any) map[string]bool {
	out := map[string]bool{}
	add := func(s string) {
		if d := digitsKZ(s); len(d) == 11 {
			out[d] = true
		}
	}
	add(str(c["phone"]))
	add(str(c["phone2"]))
	if l, ok := c["ext"].([]any); ok {
		for _, x := range l {
			if k := str(x); strings.HasPrefix(k, "wa:") {
				add(k[3:])
			}
		}
	}
	return out
}

// salesScopeOf: какие договоры «Продаж» видит сотрудник. all — все; иначе только сделки продажников из ids.
type salesScope struct {
	all bool
	ids map[int64]bool
	sw  *spWorld
}

func salesScopeOf(u *User) (*salesScope, error) {
	if fullRole(u.Role) {
		return &salesScope{all: true}, nil
	}
	if !salesRole(u.Role) {
		return &salesScope{}, nil
	}
	sw, err := loadSpWorld()
	if err != nil {
		return nil, err
	}
	sc := &salesScope{ids: map[int64]bool{}, sw: sw}
	me := sw.staffOfUser(u.ID)
	if me == nil {
		return sc, nil // нет карточки продажника — ни одного договора
	}
	if u.Role == "rop" {
		sc.ids = ropScope(sw, me).ids
	} else {
		sc.ids[me.ID] = true
	}
	return sc, nil
}

func (sc *salesScope) sees(id int64) bool {
	if sc.all {
		return true
	}
	if sc.sw == nil {
		return false
	}
	d := sc.sw.dealByID[id]
	return d != nil && d.Seller != 0 && sc.ids[d.Seller]
}

// crmSalesFor ищет договоры по телефонам. Возвращает и то, по какому телефону нашли.
func crmSalesFor(phones map[string]bool) (map[int64]string, error) {
	found := map[int64]string{}
	if len(phones) == 0 {
		return found, nil
	}
	rows, err := db.Query(`SELECT id,phone FROM deals WHERE phone<>''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var ph string
		if rows.Scan(&id, &ph) == nil && phones[digitsKZ(ph)] {
			found[id] = "договор"
		}
	}
	rows.Close()
	// студент или родители: договор часто оформлен на родителя, а пишет сам студент — или наоборот
	srows, err := db.Query(`SELECT d.id,s.phone,s.mother_phone,s.father_phone FROM deals d JOIN students s ON s.id=d.student_id`)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var id int64
		var p, m, f string
		if srows.Scan(&id, &p, &m, &f) != nil || found[id] != "" {
			continue
		}
		switch {
		case phones[digitsKZ(p)]:
			found[id] = "студент"
		case phones[digitsKZ(m)]:
			found[id] = "мама"
		case phones[digitsKZ(f)]:
			found[id] = "папа"
		}
	}
	srows.Close()
	return found, nil
}

// crmClientFor — контакт CRM, если сотруднику его можно видеть (nil — ответ с ошибкой уже отправлен).
func crmClientFor(w http.ResponseWriter, u *User, id string) (map[string]any, *crmAccess) {
	if !crmIDRe.MatchString(id) {
		fail(w, 400, "Неверный контакт")
		return nil, nil
	}
	ac := crmAccessFor(u)
	var raw string
	if db.QueryRow(`SELECT data FROM crm_docs WHERE col='clients' AND id=? AND deleted=0`, id).Scan(&raw) != nil || !ac.canSee("clients", id, []byte(raw)) {
		fail(w, 404, "Контакт не найден")
		return nil, nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		fail(w, 404, "Контакт не найден")
		return nil, nil
	}
	return m, ac
}

func hCrmClientSales(w http.ResponseWriter, r *http.Request, u *User) {
	c, _ := crmClientFor(w, u, r.PathValue("id"))
	if c == nil {
		return
	}
	phones := crmPhonesOf(c)
	found, err := crmSalesFor(phones)
	if err != nil {
		fail(w, 500, "Не получилось прочитать договоры")
		log.Printf("CRM: договоры клиента: %v", err)
		return
	}
	out := []crmSale{}
	if len(found) > 0 {
		sc, err := salesScopeOf(u)
		if err != nil {
			fail(w, 500, "Не получилось прочитать договоры")
			log.Printf("CRM: права на договоры: %v", err)
			return
		}
		ids := make([]any, 0, len(found))
		qs := make([]string, 0, len(found))
		for id := range found {
			if sc.sees(id) {
				ids = append(ids, id)
				qs = append(qs, "?")
			}
		}
		if len(ids) > 0 {
			ds, err := loadDeals(`WHERE id IN (`+strings.Join(qs, ",")+`)`, ids...)
			if err != nil {
				fail(w, 500, "Не получилось прочитать договоры")
				log.Printf("CRM: договоры клиента: %v", err)
				return
			}
			names, today := studentNames(), todayS()
			for _, d := range ds {
				v := viewOf(d, names, today)
				s := crmSale{ID: d.ID, ContractNo: d.ContractNo, Date: d.Date, Program: d.Program, Client: d.Client, Manager: d.Manager,
					Amount: d.Amount, Paid: v.Paid, Left: v.Left, Refund: v.Refund, Status: v.Status, StatusName: PayStatusNames[v.Status],
					Overdue: v.Overdue, NextDue: v.NextDue, NextAmount: v.NextAmount, Student: v.Student, Match: found[d.ID],
					Payments: []crmSalePay{}, Plan: []crmSalePlan{}}
				for _, p := range d.Payments {
					s.Payments = append(s.Payments, crmSalePay{Date: p.Date, Amount: p.Amount, Method: p.Method})
				}
				for _, p := range v.PlanSt {
					s.Plan = append(s.Plan, crmSalePlan{Due: p.Due, Amount: p.Amount, Remaining: p.Remaining, Overdue: p.OverdueDays})
				}
				out = append(out, s)
			}
			sort.Slice(out, func(i, j int) bool { return out[i].Date > out[j].Date })
		}
	}
	var sum, paid, left int64
	for _, s := range out {
		sum += s.Amount
		paid += s.Paid
		left += s.Left
	}
	auditDetail(r, "Контакт: "+trunc(str(c["name"]), 80))
	writeJSON(w, map[string]any{"sales": out, "phones": len(phones), "totals": map[string]int64{"amount": sum, "paid": paid, "left": left}})
}

/* ---------- ответ клиенту ---------- */

// Адреса API. В тестах подменяются локальным сервером.
var (
	metaGraphURL = "https://graph.facebook.com/v21.0"
	tgAPIURL     = "https://api.telegram.org"
)

var replyHTTP = &http.Client{
	Timeout: 15 * time.Second,
	// API отвечают сами; на переадресации не идём — запрос с токеном уходит только туда, куда задумано
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var replyToRe = regexp.MustCompile(`^-?[0-9A-Za-z_]{1,64}$`)

// Каналы, куда можно ответить из CRM. TikTok, Threads и сайт — нет: у них нет API для личных ответов.
var replyChannels = map[string]bool{"wa": true, "ig": true, "fb": true, "tg": true}

// replyTargets — куда можно ответить этому контакту: канал → адрес в канале (из записей приёма заявок).
func replyTargets(c map[string]any) map[string]string {
	out := map[string]string{}
	if !crmChanOK(c) {
		return out // каналы дописаны не сервером — по ним не отвечаем
	}
	for _, x := range crmExtList(c["ext"]) {
		ch, to, ok := strings.Cut(x, ":")
		if ok && replyChannels[ch] && replyToRe.MatchString(to) && !strings.HasPrefix(to, "test-") {
			out[ch] = to // последний записанный адрес — самый свежий
		}
	}
	return out
}

// replySend отправляет текст. Ошибку возвращает понятную человеку и без токенов.
func replySend(c leadCfg, ch, to, text string) error {
	var u string
	var body any
	hdr := map[string]string{}
	switch ch {
	case "wa":
		if c.WaTok == "" || c.WaPhone == "" {
			return fmt.Errorf("WhatsApp не настроен: впишите токен и ID номера в «Управление → Заявки из соцсетей»")
		}
		u = metaGraphURL + "/" + url.PathEscape(c.WaPhone) + "/messages"
		hdr["Authorization"] = "Bearer " + c.WaTok
		body = map[string]any{"messaging_product": "whatsapp", "recipient_type": "individual", "to": to, "type": "text",
			"text": map[string]any{"preview_url": false, "body": text}}
	case "ig", "fb":
		if c.MetaTok == "" {
			return fmt.Errorf("Нет токена страницы Meta: впишите его в «Управление → Заявки из соцсетей»")
		}
		u = metaGraphURL + "/me/messages"
		hdr["Authorization"] = "Bearer " + c.MetaTok
		body = map[string]any{"recipient": map[string]string{"id": to}, "messaging_type": "RESPONSE", "message": map[string]string{"text": text}}
	case "tg":
		if c.TgTok == "" {
			return fmt.Errorf("Бот Telegram не подключён")
		}
		u = tgAPIURL + "/bot" + c.TgTok + "/sendMessage"
		body = map[string]any{"chat_id": to, "text": text}
	default:
		return fmt.Errorf("В этот канал ответить из CRM нельзя")
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", u, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("Не отправилось")
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := replyHTTP.Do(req)
	if err != nil {
		// в тексте ошибки сети может быть адрес с токеном (Telegram) — наружу его не отдаём
		log.Printf("CRM: ответ в %s не ушёл: нет связи с сервером %s", ch, leadChannels[ch])
		return fmt.Errorf("Нет связи с %s. Проверьте интернет и попробуйте ещё раз", leadChannels[ch])
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 == 2 {
		if ch == "tg" {
			var t struct {
				OK bool `json:"ok"`
			}
			if json.Unmarshal(rb, &t) == nil && !t.OK {
				return fmt.Errorf("Telegram не принял сообщение")
			}
		}
		return nil
	}
	return replyErr(ch, resp.StatusCode, rb)
}

func replyErr(ch string, code int, rb []byte) error {
	if ch == "tg" {
		var t struct {
			Desc string `json:"description"`
		}
		json.Unmarshal(rb, &t)
		if code == 403 {
			return fmt.Errorf("Клиент остановил бота в Telegram: написать ему можно, только когда он снова напишет боту")
		}
		return fmt.Errorf("Telegram: %s", leadCut(t.Desc, 200))
	}
	var m struct {
		Error struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
			Sub     int    `json:"error_subcode"`
		} `json:"error"`
	}
	json.Unmarshal(rb, &m)
	switch {
	case m.Error.Code == 131047 || m.Error.Code == 10 && m.Error.Sub == 2018278 || m.Error.Sub == 2534022:
		return fmt.Errorf("Прошло больше 24 часов после последнего сообщения клиента: Meta разрешает писать первым только утверждённым шаблоном. Позвоните клиенту или напишите с телефона")
	case m.Error.Code == 190:
		return fmt.Errorf("Токен Meta устарел или неверный: впишите новый в «Управление → Заявки из соцсетей»")
	case m.Error.Code == 131026:
		return fmt.Errorf("Этот номер не может получить сообщение WhatsApp")
	}
	if m.Error.Message != "" {
		return fmt.Errorf("%s: %s", leadChannels[ch], leadCut(m.Error.Message, 200))
	}
	return fmt.Errorf("%s ответил ошибкой %d", leadChannels[ch], code)
}

// Не больше 20 ответов в минуту от одного сотрудника: защита от случайной рассылки и от блокировки номера Meta.
var replyRate = struct {
	sync.Mutex
	m map[int64][]time.Time
}{m: map[int64][]time.Time{}}

func replyAllowed(uid int64) bool {
	replyRate.Lock()
	defer replyRate.Unlock()
	t := now()
	l := replyRate.m[uid][:0]
	for _, x := range replyRate.m[uid] {
		if t.Sub(x) < time.Minute {
			l = append(l, x)
		}
	}
	if len(l) >= 20 {
		replyRate.m[uid] = l
		return false
	}
	replyRate.m[uid] = append(l, t)
	return true
}

func hCrmReply(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Client string `json:"client"`
		Ref    string `json:"ref"` // куда записать ответ: deals/{id} или clients/{id}
		Ch     string `json:"ch"`
		Text   string `json:"text"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверный запрос")
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		fail(w, 400, "Напишите текст сообщения")
		return
	}
	if utf8Len(in.Text) > 4000 {
		fail(w, 400, "Сообщение длиннее 4000 знаков")
		return
	}
	c, ac := crmClientFor(w, u, in.Client)
	if c == nil {
		return
	}
	// записать ответ можно в сам контакт или в его сделку, которую сотрудник видит
	col, rid, _ := strings.Cut(in.Ref, "/")
	switch {
	case col == "clients" && rid == in.Client:
	case col == "deals" && crmIDRe.MatchString(rid):
		var raw string
		if db.QueryRow(`SELECT data FROM crm_docs WHERE col='deals' AND id=? AND deleted=0`, rid).Scan(&raw) != nil || !ac.canSee("deals", rid, []byte(raw)) {
			fail(w, 404, "Сделка не найдена")
			return
		}
		var d map[string]any
		json.Unmarshal([]byte(raw), &d)
		ok := str(d["client"]) == in.Client
		if l, isL := d["contacts"].([]any); isL {
			for _, x := range l {
				ok = ok || str(x) == in.Client
			}
		}
		if !ok {
			fail(w, 400, "Этот контакт не из этой сделки")
			return
		}
	default:
		fail(w, 400, "Неверная карточка")
		return
	}
	to := replyTargets(c)[in.Ch]
	if to == "" {
		fail(w, 400, "Этот человек не писал в "+firstSet(leadChannels[in.Ch], "этот канал")+": ответить можно туда, откуда пришла заявка")
		return
	}
	// у площадок свои пределы длины: Instagram — 1000 знаков, Messenger — 2000, WhatsApp и Telegram — 4096
	if lim := map[string]int{"ig": 1000, "fb": 2000}[in.Ch]; lim > 0 && utf8Len(in.Text) > lim {
		fail(w, 400, fmt.Sprintf("%s принимает сообщения до %d знаков, а здесь %d", leadChannels[in.Ch], lim, utf8Len(in.Text)))
		return
	}
	if !replyAllowed(u.ID) {
		fail(w, 429, "Слишком много сообщений подряд: подождите минуту")
		return
	}
	cfg := leadsLoad()
	if v := str(c["waVia"]); in.Ch == "wa" && leadDigitsRe.MatchString(v) {
		cfg.WaPhone = v // с того номера компании, на который клиент написал (подписан вместе с каналами)
	}
	if err := replySend(cfg, in.Ch, to, in.Text); err != nil {
		auditDetail(r, "Не отправлено ("+leadChannels[in.Ch]+"): "+trunc(str(c["name"]), 80))
		fail(w, 502, err.Error())
		return
	}
	ms := now().UnixMilli()
	note := map[string]any{"ref": col + "/" + rid, "type": "msg", "out": true, "ch": in.Ch, "text": "→ " + leadChannels[in.Ch] + ": " + in.Text, "at": ms, "by": crmUID(u)}
	crmMu.Lock()
	crmPutAs("notes", "rp"+leadRand(8), note, u)
	// клиенту ответили — заявка взята: задача «Ответить на заявку» закрывается и никому не передаётся.
	// Закрываются только задачи, которые сотрудник мог бы закрыть и сам (при «только свои» — свои)
	closed := 0
	for _, t := range crmScan("tasks") {
		if t["lead"] == true && t["done"] != true && str(t["client"]) == in.Client && str(t["id"]) != "" && ac.canWrite("tasks", str(t["id"]), t, false) == "" {
			t["done"], t["doneAt"] = true, ms
			crmPutAs("tasks", str(t["id"]), t, u)
			closed++
		}
	}
	crmMu.Unlock()
	auditDetail(r, leadChannels[in.Ch]+": "+trunc(str(c["name"]), 80))
	writeJSON(w, map[string]any{"ok": true, "note": note, "tasksClosed": closed})
}

// crmPutAs — запись от имени сотрудника (как PUT из окна CRM). Вызывать под crmMu.
func crmPutAs(col, id string, m map[string]any, u *User) {
	m["id"] = id
	if m["by"] == nil {
		m["by"] = crmUID(u) // автор записи не меняется, когда её правит другой
	}
	m["updBy"] = crmUID(u)
	m["updated"] = now().UnixMilli()
	out, _ := json.Marshal(m)
	seq := crmCurSeq() + 1
	if _, err := db.Exec(`INSERT INTO crm_docs(col,id,data,seq,deleted,updated_at,updated_by) VALUES(?,?,?,?,0,?,?)
		ON CONFLICT(col,id) DO UPDATE SET data=excluded.data, seq=excluded.seq, deleted=0, updated_at=excluded.updated_at, updated_by=excluded.updated_by`,
		col, id, string(out), seq, nowS(), u.ID); err == nil {
		crmSeq = seq
	} else {
		log.Printf("CRM: запись %s/%s: %v", col, id, err)
	}
}

func utf8Len(s string) int { return len([]rune(s)) }
