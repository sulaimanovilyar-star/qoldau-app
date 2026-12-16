package main

// «Экран сотрудника»: директор или администратор видит экран компьютера сотрудника вживую
// (WhatsApp, WeChat, ChatGPT, браузер — всё, что там открыто) и, если включит «Управлять», нажимает
// и печатает у него. Работает, пока у сотрудника открыто окно программы Qoldau для Windows.
//
// Как это устроено:
//   - директор нажимает «Экран сотрудника» (карточка в «Сотрудниках» или пункт меню, когда он вошёл
//     в учётку сотрудника) — POST /api/screen/{id}/start;
//   - страница в окне сотрудника каждые 3 секунды спрашивает GET /api/screen/poll; узнав, что на неё
//     смотрят, снимает экран (функция окна qoldauScreen) и шлёт снимок POST /api/screen/frame,
//     в ответ получает нажатия и клавиши директора и передаёт их окну (qoldauInput);
//   - страница директора забирает снимки GET /api/screen/{id}/frame и шлёт нажатия POST /api/screen/{id}/input.
//
// Сотрудник всё время видит красную полосу «Директор смотрит экран», ему приходит сообщение,
// а начало и конец записываются в «Журнал». Снимки хранятся только в памяти, на диск не пишутся.
// Если директор закрыл экран или пропал больше чем на 30 секунд, показ прекращается сам.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	scrViewerGone = 30 * time.Second // директор не забирал снимки столько — показ закончен
	scrMaxLength  = 3 * time.Hour    // дольше одного раза подряд не показываем
	scrClientGone = 10 * time.Second // окно сотрудника молчит столько — «нет связи»
	scrMaxFrame   = 4 << 20          // один снимок, байт
	scrMaxEvents  = 300              // нажатий в очереди
)

// scrEvent — одно действие директора на экране сотрудника. X и Y — доля ширины и высоты снимка (0…1).
type scrEvent struct {
	T     string  `json:"t"`               // move, click, dbl, down, up, wheel, text, key
	X     float64 `json:"x"`               //
	Y     float64 `json:"y"`               //
	B     int     `json:"b,omitempty"`     // кнопка мыши: 0 левая, 2 правая
	D     int     `json:"d,omitempty"`     // колесо: сколько «щелчков», плюс — вниз
	Text  string  `json:"text,omitempty"`  // напечатать текст
	Key   string  `json:"key,omitempty"`   // особая клавиша: Enter, Backspace, Tab, Escape, стрелки…
	Ctrl  bool    `json:"ctrl,omitempty"`  //
	Shift bool    `json:"shift,omitempty"` //
}

// клавиши, которые директор может нажать у сотрудника (буквы и цифры — только вместе с Ctrl)
var scrKeys = map[string]bool{
	"Enter": true, "Backspace": true, "Tab": true, "Escape": true, "Delete": true, "Insert": true,
	"ArrowLeft": true, "ArrowRight": true, "ArrowUp": true, "ArrowDown": true,
	"Home": true, "End": true, "PageUp": true, "PageDown": true, " ": true,
	"F1": true, "F2": true, "F3": true, "F4": true, "F5": true, "F6": true, "F7": true, "F8": true, "F9": true, "F10": true, "F11": true, "F12": true,
}

func scrKeyOK(e scrEvent) bool {
	if scrKeys[e.Key] {
		return true
	}
	// Ctrl+буква или цифра: копировать, вставить, выделить всё, отменить…
	if e.Ctrl && len(e.Key) == 1 {
		c := e.Key[0]
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	return false
}

// scrClean проверяет и поправляет одно действие. false — выбросить.
func scrClean(e *scrEvent) bool {
	clamp := func(v float64) float64 {
		if v != v || v < 0 { // NaN или меньше нуля
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	e.X, e.Y = clamp(e.X), clamp(e.Y)
	switch e.T {
	case "move", "click", "dbl", "down", "up":
		if e.B != 0 && e.B != 2 {
			e.B = 0
		}
		e.Text, e.Key, e.D = "", "", 0
		return true
	case "wheel":
		if e.D == 0 {
			return false
		}
		if e.D > 20 {
			e.D = 20
		}
		if e.D < -20 {
			e.D = -20
		}
		e.Text, e.Key = "", ""
		return true
	case "text":
		if e.Text == "" || !utf8.ValidString(e.Text) {
			return false
		}
		e.Text = trunc(strings.ReplaceAll(e.Text, "\r", ""), 500)
		e.Key, e.Ctrl = "", false
		return true
	case "key":
		e.Text = ""
		return scrKeyOK(*e)
	}
	return false
}

type scrSess struct {
	by      int64  // кто смотрит (директор или администратор)
	byName  string //
	started time.Time
	viewAt  time.Time // директор последний раз забирал снимок
	pollAt  time.Time // окно сотрудника последний раз спрашивало
	win     bool      // у сотрудника окно программы (а не браузер или старое окно)
	frame   []byte
	frameAt time.Time
	seq     int64
	w, h    int
	events  []scrEvent
	control bool          // директор хоть раз управлял (для журнала)
	news    chan struct{} // закрывается, когда пришёл новый снимок
}

var (
	scrMu sync.Mutex
	scrs  = map[int64]*scrSess{} // по сотруднику
)

// scrLive: показ для сотрудника uid, если он ещё идёт (вызывать под scrMu). Кончившийся убирает.
func scrLive(uid int64) *scrSess {
	s := scrs[uid]
	if s == nil {
		return nil
	}
	if t := now(); t.Sub(s.viewAt) > scrViewerGone || t.Sub(s.started) > scrMaxLength {
		scrEnd(uid, s, "сам: директор закрыл экран")
		return nil
	}
	return s
}

// scrEnd убирает показ и пишет в журнал (вызывать под scrMu).
func scrEnd(uid int64, s *scrSess, how string) {
	delete(scrs, uid)
	if s.news != nil {
		close(s.news)
		s.news = nil
	}
	d := userLabel(&uid) + ", " + how
	if s.control {
		d += ", управлял"
	}
	writeAudit(s.by, "", "Закончил смотреть экран сотрудника", nil, d, true)
}

// scrViewer: кто может смотреть экран сотрудника id. Директор и администратор — любого работающего
// сотрудника (не директора и не администратора); директор, вошедший в учётку сотрудника, — его экран.
func scrViewer(w http.ResponseWriter, u *User, id int64) (by int64, byName string, ok bool) {
	if u.AsBy != 0 {
		if id != u.ID {
			fail(w, 403, "Под учёткой сотрудника виден только его экран")
			return 0, "", false
		}
		return u.AsBy, u.AsName, true
	}
	if !u.IsDirector() {
		fail(w, 403, "Экран сотрудника может смотреть только директор или администратор")
		return 0, "", false
	}
	t, err := loadUser(id)
	var deleted int
	if err == nil {
		db.QueryRow(`SELECT deleted FROM users WHERE id=?`, id).Scan(&deleted)
	}
	if err != nil || deleted == 1 || !t.Active || t.Role == "pending" || fullRole(t.Role) {
		fail(w, 400, "Смотреть можно только экран работающего сотрудника (не директора и не администратора)")
		return 0, "", false
	}
	return u.ID, u.Name, true
}

// POST /api/screen/{id}/start — начать смотреть экран сотрудника.
func hScreenStart(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	by, byName, ok := scrViewer(w, u, id)
	if !ok {
		return
	}
	scrMu.Lock()
	s := scrLive(id)
	fresh := s == nil || s.by != by
	if s == nil {
		s = &scrSess{started: now(), news: make(chan struct{})}
		scrs[id] = s
	}
	s.by, s.byName, s.viewAt = by, byName, now()
	scrMu.Unlock()
	if fresh {
		writeAudit(by, clientIP(r).String(), "Смотрит экран сотрудника", nil, userLabel(&id), true)
		who := "Директор"
		if d, err := loadUser(by); err == nil && d.Role == "admin" {
			who = "Администратор"
		}
		body := fmt.Sprintf("%s подключился к экрану твоего компьютера в %s, чтобы посмотреть или помочь с работой. Пока он смотрит, вверху горит красная полоса. Это записано в журнал.", who, now().Format("15:04"))
		db.Exec(`INSERT INTO messages(room,sender_id,recipient_id,body,important,created_at,sys) VALUES('dm',?,?,?,0,?,1)`, by, id, body, nowS())
	}
	writeJSON(w, map[string]any{"ok": true, "name": userLabel(&id)})
}

// POST /api/screen/{id}/stop — закончить.
func hScreenStop(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	by, _, ok := scrViewer(w, u, id)
	if !ok {
		return
	}
	scrMu.Lock()
	if s := scrs[id]; s != nil && s.by == by {
		scrEnd(id, s, "закрыл экран")
	}
	scrMu.Unlock()
	writeJSON(w, map[string]any{"ok": true})
}

// scrStateOf: что видно директору прямо сейчас (под scrMu). Почему экрана нет — по тому, что сообщило окно
// сотрудника (clientinfo.go): браузер, старое окно, которое обновится само, старое на заблокированном компьютере.
func scrStateOf(id int64, s *scrSess) string {
	t := now()
	switch {
	case s.frame != nil && t.Sub(s.frameAt) < scrClientGone:
		return "on" // снимки идут
	case t.Sub(s.pollAt) < scrClientGone && !s.win:
		if k := scrClients[id].kind(); k != "" && k != "ok" {
			return k // browser, old, oldkiosk, oldmanual
		}
		return "browser"
	case t.Sub(s.pollAt) < scrClientGone:
		return "starting"
	}
	return "wait" // окно сотрудника закрыто или компьютер выключен
}

// GET /api/screen/{id}/frame?after=N — следующий снимок (ждёт до 8 секунд). 204 — нового нет.
func hScreenFrame(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	by, _, ok := scrViewer(w, u, id)
	if !ok {
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	// пока снимков ещё нет, отвечаем чаще: директор сразу видит, почему экрана нет (браузер, старое окно)
	wait := 8 * time.Second
	scrMu.Lock()
	if s := scrs[id]; s != nil && s.frame == nil {
		wait = 2 * time.Second
	}
	scrMu.Unlock()
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		scrMu.Lock()
		s := scrLive(id)
		if s == nil || s.by != by {
			scrMu.Unlock()
			fail(w, 410, "Показ экрана закончен")
			return
		}
		s.viewAt = now()
		state, ver := scrStateOf(id, s), scrVer(id)
		if s.seq > after && s.frame != nil {
			frame, seq, fw, fh := s.frame, s.seq, s.w, s.h
			scrMu.Unlock()
			h := w.Header()
			h.Set("Content-Type", "image/jpeg")
			h.Set("Cache-Control", "no-store")
			h.Set("X-Seq", strconv.FormatInt(seq, 10))
			h.Set("X-W", strconv.Itoa(fw))
			h.Set("X-H", strconv.Itoa(fh))
			h.Set("X-State", state)
			h.Set("X-Ver", ver)
			w.Write(frame)
			return
		}
		news := s.news
		scrMu.Unlock()
		select {
		case <-news:
		case <-deadline.C:
			scrMu.Lock() // состояние на момент ответа, а не на начало ожидания
			if s := scrLive(id); s != nil && s.by == by {
				state, ver = scrStateOf(id, s), scrVer(id)
			}
			scrMu.Unlock()
			w.Header().Set("X-State", state)
			w.Header().Set("X-Ver", ver)
			w.WriteHeader(204)
			return
		case <-r.Context().Done():
			return
		}
	}
}

// GET /api/screen/{id} — состояние показа (для подписи над экраном).
func hScreenState(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	by, _, ok := scrViewer(w, u, id)
	if !ok {
		return
	}
	scrMu.Lock()
	defer scrMu.Unlock()
	s := scrLive(id)
	if s == nil || s.by != by {
		writeJSON(w, map[string]any{"state": "off"})
		return
	}
	s.viewAt = now()
	writeJSON(w, map[string]any{"state": scrStateOf(id, s), "ver": scrVer(id), "seq": s.seq, "w": s.w, "h": s.h})
}

// POST /api/screen/{id}/input {events:[…]} — нажатия и клавиши директора.
func hScreenInput(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	by, _, ok := scrViewer(w, u, id)
	if !ok {
		return
	}
	var in struct {
		Events []scrEvent `json:"events"`
	}
	if readJSON(r, &in) != nil || len(in.Events) > 100 {
		fail(w, 400, "Неверные данные")
		return
	}
	scrMu.Lock()
	defer scrMu.Unlock()
	s := scrLive(id)
	if s == nil || s.by != by {
		fail(w, 410, "Показ экрана закончен")
		return
	}
	s.viewAt = now()
	n := 0
	for _, e := range in.Events {
		if scrClean(&e) && len(s.events) < scrMaxEvents {
			s.events = append(s.events, e)
			n++
		}
	}
	if n > 0 && !s.control {
		s.control = true
		writeAudit(by, clientIP(r).String(), "Управляет экраном сотрудника", nil, userLabel(&id), true)
	}
	writeJSON(w, map[string]any{"ok": true, "queued": n})
}

// GET /api/screen/poll?win=1&app=1&host=…&kiosk=0&renew=1&wait=0&rerr=… — окно сотрудника спрашивает,
// смотрит ли на него директор, и заодно сообщает, что это за программа (clientinfo.go). upd — администратор
// нажал «Обновить у всех сейчас», а у этого окна старая страница или программа.
func hScreenPoll(w http.ResponseWriter, r *http.Request, u *User) {
	if u.AsBy != 0 || u.IsDirector() {
		writeJSON(w, map[string]any{"watch": false})
		return
	}
	c := readClientInfo(r)
	rememberPC(u.ID, c) // все компьютеры в «Обновлениях», и выключенные тоже (clientinfo.go)
	scrMu.Lock()
	defer scrMu.Unlock()
	scrClients[u.ID] = c // какая программа у сотрудника — для директора (clientinfo.go)
	notePoll(u.ID, c)    // проценты, если идёт обновление
	upd := updReq(u.ID, c)
	s := scrLive(u.ID)
	if s == nil {
		writeJSON(w, map[string]any{"watch": false, "upd": upd})
		return
	}
	s.pollAt, s.win = now(), c.Win
	writeJSON(w, map[string]any{"watch": true, "by": s.byName, "upd": upd})
}

// POST /api/screen/frame — снимок экрана сотрудника (JPEG; пустое тело — «я на связи»).
// В ответ — нажатия директора, которые окно должно выполнить.
func hScreenPush(w http.ResponseWriter, r *http.Request, u *User) {
	if u.AsBy != 0 || u.IsDirector() {
		// директор под учёткой сотрудника — это его собственный компьютер: его экран не отправляем
		writeJSON(w, map[string]any{"watch": false})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, scrMaxFrame+1))
	if err != nil || len(body) > scrMaxFrame {
		fail(w, 413, "Снимок слишком большой")
		return
	}
	if len(body) > 0 && !bytes.HasPrefix(body, []byte{0xFF, 0xD8, 0xFF}) {
		fail(w, 400, "Это не снимок JPEG")
		return
	}
	fw, _ := strconv.Atoi(r.Header.Get("X-W"))
	fh, _ := strconv.Atoi(r.Header.Get("X-H"))
	scrMu.Lock()
	defer scrMu.Unlock()
	s := scrLive(u.ID)
	if s == nil {
		writeJSON(w, map[string]any{"watch": false})
		return
	}
	s.pollAt, s.win = now(), true
	if len(body) > 0 {
		s.frame, s.frameAt, s.w, s.h = body, now(), fw, fh
		s.seq++
		close(s.news)
		s.news = make(chan struct{})
	}
	ev := s.events
	s.events = nil
	if ev == nil {
		ev = []scrEvent{}
	}
	b, _ := json.Marshal(ev)
	writeJSON(w, map[string]any{"watch": true, "by": s.byName, "events": json.RawMessage(b)})
}

// scrVer: версия окна сотрудника, как он её сообщил (под scrMu); "" — не знаем.
func scrVer(id int64) string {
	if c := scrClients[id]; c != nil {
		return c.Host
	}
	return ""
}
