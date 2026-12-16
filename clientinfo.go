package main

// Что за программа у каждого сотрудника. Страница в окне сотрудника раз в 3 секунды спрашивает
// GET /api/screen/poll (screen.go) и заодно сообщает: это окно программы или браузер, версия окна,
// заблокирован ли компьютер («только Qoldau») и умеет ли окно обновиться само. Директор видит это
// в «Экране сотрудника» (точная причина, почему экрана нет), в списке «Сотрудники» (у кого старая
// программа) и в «Настройках» → «Обновления»: все компьютеры, версия у каждого, «Обновить» и проценты.
// Что окно сообщает — только в памяти; сами компьютеры (кто, адрес, версия, когда был) — ещё и в базе
// (client_pcs), чтобы в списке были и выключенные.

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type clientInfo struct {
	At    time.Time
	App   bool   // окно программы Qoldau (а не браузер)
	Host  string // версия окна; "" — браузер или окно старее 1.6.0 (оно версию не сообщает)
	Kiosk bool   // заблокированный компьютер: учётка Windows «Сотрудник», только Qoldau на весь экран
	Renew bool   // окно умеет обновиться само
	Win   bool   // в окне есть «Экран сотрудника» (окно 1.19.5 и новее)
	IP    string // адрес компьютера в сети офиса
	Wait  bool   // страница ждёт, пока сотрудник закроет карточку или допишет, чтобы перейти на новую версию
	Err   string // почему окно не обновилось (последняя неудачная попытка; сотрудник видит то же)
	Cd    int    // у сотрудника идёт отсчёт перед обновлением: сколько секунд осталось
	Rn    bool   // окно начало обновляться: скачивает новую программу и перезапустится
}

var (
	scrClients = map[int64]*clientInfo{} // по сотруднику, под scrMu
	hostVerRe  = regexp.MustCompile(`^[0-9A-Za-z.\-]{1,20}$`)
	// «Обновить все» и «Обновить» у одного компьютера: когда администратор нажал (под scrMu). Пять минут
	// окна со старой страницей или программой узнают об этом из опроса и обновляются после короткого
	// отсчёта (web/app.js updNow), не дожидаясь, пока сотрудник закроет карточку.
	updAllAt time.Time
	updOne   = map[int64]time.Time{}
	// как идёт обновление у каждого сотрудника — проценты в списке (под scrMu)
	updTracks = map[int64]*updTrack{}
)

const updAllFor = 5 * time.Minute

// canUpd: окно обновится по кнопке (под scrMu): старая программа или страница, которая ждёт сотрудника.
// Заблокированный компьютер со старой программой, окно старее 1.6.0 и браузер так не обновить.
func (c *clientInfo) canUpd() bool {
	k := c.kind()
	return k == "old" || (k != "" && c.Wait)
}

// updReq: окну пора обновиться сейчас (под scrMu) — номер просьбы администратора (время нажатия) или 0.
// Страница выполняет каждую просьбу один раз (web/screen.js): окно, которое не смогло обновиться,
// пробует снова только по новому нажатию, а не по кругу.
func updReq(uid int64, c *clientInfo) int64 {
	if c == nil || !c.canUpd() {
		return 0
	}
	var at time.Time
	if t, ok := updOne[uid]; ok && now().Sub(t) <= updAllFor {
		at = t
	}
	if !updAllAt.IsZero() && now().Sub(updAllAt) <= updAllFor && updAllAt.After(at) {
		at = updAllAt
	}
	if at.IsZero() {
		return 0
	}
	return at.UnixMilli()
}

// ---------- проценты обновления ----------

// updTrack: как идёт обновление программы у сотрудника. Шаги: администратор нажал «Обновить» (2%) →
// у сотрудника отсчёт (до 10%) → окно скачивает новую программу (10–90%, сколько байт отдал сервер,
// hAppExe) → скачала и перезапускается (92%) → окно пришло уже новой версии (100%).
type updTrack struct {
	start time.Time
	pct   int    // только растёт
	stage string // что сейчас происходит, простыми словами
	done  time.Time
}

// trackUpd: следующий шаг обновления (под scrMu). Проценты не уменьшаются; закончившееся обновление
// начинается заново (следующая версия).
func trackUpd(uid int64, pct int, stage string) {
	t := updTracks[uid]
	if t == nil || !t.done.IsZero() {
		t = &updTrack{start: now()}
		updTracks[uid] = t
	}
	if pct >= t.pct {
		t.pct, t.stage = pct, stage
	}
}

// notePoll: что сообщило окно сотрудника в опросе — шаг обновления (под scrMu).
func notePoll(uid int64, c *clientInfo) {
	t := updTracks[uid]
	active := t != nil && t.done.IsZero()
	switch {
	case active && c.kind() == "ok":
		t.pct, t.stage, t.done = 100, "Обновлено до "+Version, now()
	case active && c.Err != "" && now().Sub(t.start) > 10*time.Second: // свежая кнопка: окно ещё не успело сбросить прошлую ошибку
		delete(updTracks, uid) // почему не обновилось, список показывает сам
	case c.Cd > 0:
		trackUpd(uid, 2+(30-min(c.Cd, 30))*8/30, fmt.Sprintf("У сотрудника отсчёт: %d сек.", c.Cd))
	case c.Rn:
		trackUpd(uid, 10, "Скачивает новую версию")
	}
}

// noteDownload: компьютер ip скачивает программу (/qoldau.exe): проценты у сотрудников на нём, чьё окно
// так обновляется — старое окно само или очень старое строкой установки. Заблокированный компьютер со
// старой программой так не обновится (её меняет только «Обновить» в учётке директора), поэтому ему — нет.
func noteDownload(ip string, sent, total int64) {
	if total <= 0 || ip == "" {
		return
	}
	scrMu.Lock()
	defer scrMu.Unlock()
	for uid, c := range scrClients {
		if k := c.kind(); c.IP != ip || (k != "old" && k != "oldmanual") {
			continue
		}
		if sent >= total {
			trackUpd(uid, 92, "Скачала, перезапускается")
		} else {
			trackUpd(uid, 10+int(80*sent/total), "Скачивает новую версию")
		}
	}
}

// progressOf: проценты для списка (под scrMu); -1 — сейчас не обновляется. Закончившееся обновление
// видно две минуты, зависшее (больше 15 минут без конца) забывается.
func progressOf(uid int64) (int, string) {
	t := updTracks[uid]
	if t == nil {
		return -1, ""
	}
	if (!t.done.IsZero() && now().Sub(t.done) > 2*time.Minute) || (t.done.IsZero() && now().Sub(t.start) > 15*time.Minute) {
		delete(updTracks, uid)
		return -1, ""
	}
	return t.pct, t.stage
}

// ---------- все компьютеры, и выключенные тоже ----------

// pcSaved: что о компьютере сотрудника уже записано в базу — чтобы не писать каждые 3 секунды.
var pcSaved = struct {
	sync.Mutex
	m map[int64]pcNote
}{m: map[int64]pcNote{}}

type pcNote struct {
	ip, ver, kind string
	kiosk         bool
	at            time.Time
}

// rememberPC: записать компьютер сотрудника (адрес, версия, когда был) — если что-то поменялось или
// прошло 5 минут. Номер «ПК-N» даётся один раз, при первом входе.
func rememberPC(uid int64, c *clientInfo) {
	n := pcNote{ip: c.IP, ver: c.Host, kind: c.kind(), kiosk: c.Kiosk, at: now()}
	pcSaved.Lock()
	old, ok := pcSaved.m[uid]
	if ok && old.ip == n.ip && old.ver == n.ver && old.kind == n.kind && old.kiosk == n.kiosk && n.at.Sub(old.at) < 5*time.Minute {
		pcSaved.Unlock()
		return
	}
	pcSaved.m[uid] = n
	pcSaved.Unlock()
	if _, err := db.Exec(`INSERT INTO client_pcs(user_id,no,ip,ver,kind,kiosk,seen) VALUES(?,(SELECT COALESCE(MAX(no),0)+1 FROM client_pcs),?,?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET ip=excluded.ip, ver=excluded.ver, kind=excluded.kind, kiosk=excluded.kiosk, seen=excluded.seen`,
		uid, n.ip, n.ver, n.kind, b2i(n.kiosk), n.at.Format(tsLayout)); err != nil {
		pcSaved.Lock()
		delete(pcSaved.m, uid) // запишем в следующий раз
		pcSaved.Unlock()
	}
}

// cleanRenewErr: причина из окна сотрудника — одна строка, не длиннее 200 знаков.
func cleanRenewErr(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}

// clientGone: столько без вопросов от окна — сотрудник не на связи (окно закрыто, компьютер выключен).
const clientGone = 2 * time.Minute

// readClientInfo: что сообщила страница в запросе GET /api/screen/poll.
func readClientInfo(r *http.Request) *clientInfo {
	q := r.URL.Query()
	c := &clientInfo{At: now(), Win: q.Get("win") == "1", App: q.Get("app") == "1", Kiosk: q.Get("kiosk") == "1", Renew: q.Get("renew") == "1",
		Wait: q.Get("wait") == "1", Err: cleanRenewErr(q.Get("rerr")), Rn: q.Get("rn") == "1"}
	if cd, err := strconv.Atoi(q.Get("cd")); err == nil && cd > 0 && cd <= 600 {
		c.Cd = cd
	}
	if ip := clientIP(r); ip != nil {
		c.IP = ip.String()
	}
	if h := q.Get("host"); hostVerRe.MatchString(h) {
		c.Host = h
	}
	if q.Get("app") == "" { // страница старее этой версии сервера: знает только про «Экран»
		c.App = c.Win
	}
	return c
}

// kind: «ok» — окно этой версии или новее; «old» — окно старое (или страница ещё ждёт, пока сотрудник
// освободится), но обновится само; «oldkiosk» — старое на заблокированном компьютере, само не обновится;
// «oldmanual» — окно старее 1.6.0, само не умеет; «browser» — Qoldau открыт в браузере; "" — не на связи.
func (c *clientInfo) kind() string {
	if c == nil || now().Sub(c.At) > clientGone {
		return ""
	}
	switch {
	case !c.App:
		return "browser"
	case c.Host != "" && !newerVersion(Version, c.Host):
		if c.Wait {
			return "old"
		}
		return "ok"
	case c.Renew:
		return "old"
	case c.Kiosk:
		return "oldkiosk"
	}
	return "oldmanual"
}

// appInfo: для списка «Сотрудники».
type appInfo struct {
	Kind string `json:"kind"`
	Ver  string `json:"ver,omitempty"`
}

func clientOf(uid int64) *appInfo {
	scrMu.Lock()
	defer scrMu.Unlock()
	c := scrClients[uid]
	k := c.kind()
	if k == "" {
		return nil
	}
	return &appInfo{Kind: k, Ver: c.Host}
}

// GET /api/clients — все компьютеры сотрудников: «ПК-N», кто, адрес, какая версия, на связи ли, идёт ли
// обновление (проценты). Выключенные — с тем, что было при последнем входе (за 30 дней). Видит тот же, кто
// видит строку установки (администратор, а без него — директор): там же «Открыть и управлять».
func hClients(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Это видит администратор")
		return
	}
	type row struct {
		No     int    `json:"no"` // «ПК-N»: номер по порядку первого входа; 0 — ещё не записан
		UserID int64  `json:"user_id"`
		Name   string `json:"name"`
		Login  string `json:"login"`
		Role   string `json:"role"`
		IP     string `json:"ip"`
		Ver    string `json:"ver"`
		Kind   string `json:"kind"` // "" — не в сети
		Online bool   `json:"online"`
		Kiosk  bool   `json:"kiosk"`
		Screen bool   `json:"screen"` // в окне есть «Экран сотрудника»
		Seen   string `json:"seen"`   // когда был на связи
		Wait   bool   `json:"wait"`   // страница ждёт, пока сотрудник освободится
		Err    string `json:"err"`    // почему окно не обновилось
		Can    bool   `json:"can"`    // обновится по кнопке «Обновить»
		Pct    int    `json:"pct"`    // проценты обновления; -1 — сейчас не обновляется
		Stage  string `json:"stage"`
	}
	type prog struct {
		pct   int
		stage string
	}
	scrMu.Lock()
	on := map[int64]clientInfo{}
	for id, c := range scrClients {
		if c.kind() != "" {
			on[id] = *c
		}
	}
	pr := map[int64]prog{}
	for id := range updTracks {
		if p, s := progressOf(id); p >= 0 {
			pr[id] = prog{p, s}
		}
	}
	scrMu.Unlock()
	out := []row{}
	have := map[int64]bool{}
	rows, err := db.Query(`SELECT p.user_id,p.no,p.ip,p.ver,p.kiosk,p.seen,u.name,u.login,u.role FROM client_pcs p JOIN users u ON u.id=p.user_id
		WHERE u.active=1 AND p.seen>=? ORDER BY p.no`, now().AddDate(0, 0, -30).Format(tsLayout))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		x := row{Pct: -1}
		var kiosk int
		if rows.Scan(&x.UserID, &x.No, &x.IP, &x.Ver, &kiosk, &x.Seen, &x.Name, &x.Login, &x.Role) != nil {
			continue
		}
		x.Kiosk = kiosk == 1
		out = append(out, x)
		have[x.UserID] = true
	}
	rows.Close()
	for id := range on { // на связи, но в базу ещё не записан
		if have[id] {
			continue
		}
		if x, err := loadUser(id); err == nil && x.Active {
			out = append(out, row{UserID: id, Name: x.Name, Login: x.Login, Role: x.Role, Pct: -1})
		}
	}
	for i := range out {
		x := &out[i]
		if c, ok := on[x.UserID]; ok {
			x.Online, x.Kind, x.IP, x.Ver, x.Kiosk, x.Screen = true, c.kind(), c.IP, c.Host, c.Kiosk, c.Win
			x.Seen, x.Wait, x.Err, x.Can = c.At.Format(tsLayout), c.Wait, c.Err, c.canUpd()
		}
		if p, ok := pr[x.UserID]; ok {
			x.Pct, x.Stage = p.pct, p.stage
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].No == 0) != (out[j].No == 0) {
			return out[j].No == 0
		}
		if out[i].No != out[j].No {
			return out[i].No < out[j].No
		}
		return out[i].Name < out[j].Name
	})
	writeJSON(w, map[string]any{"version": Version, "clients": out})
}

// POST /api/clients/update — «Обновить все»: окна со старой страницей или программой обновляются после
// короткого отсчёта, не дожидаясь, пока сотрудник закроет карточку (updReq).
func hClientsUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Это может администратор")
		return
	}
	scrMu.Lock()
	updAllAt = now()
	n := 0
	for id, c := range scrClients {
		if c.canUpd() {
			n++
			trackUpd(id, 2, "Жду ответа от компьютера")
		}
	}
	scrMu.Unlock()
	writeAudit(u.ID, clientIP(r).String(), "Обновить программу у всех сотрудников сейчас", nil, fmt.Sprintf("окон со старой версией на связи: %d", n), true)
	writeJSON(w, map[string]any{"ok": true, "n": n})
}

// POST /api/clients/{id}/update — «Обновить» у одного компьютера: окно сотрудника обновится сейчас, после
// короткого отсчёта. Если по кнопке не обновить — говорим, что делать.
func hClientUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Это может администратор")
		return
	}
	id := pathID(r)
	x, err := loadUser(id)
	if err != nil || !x.Active {
		fail(w, 404, "Сотрудник не найден")
		return
	}
	scrMu.Lock()
	c := scrClients[id]
	k, msg := c.kind(), ""
	switch {
	case k == "":
		msg = "Компьютер сейчас не в сети. Программа обновится сама, когда сотрудник её откроет."
	case c.canUpd():
		updOne[id] = now()
		trackUpd(id, 2, "Жду ответа от компьютера")
	case k == "ok":
		msg = "Здесь уже последняя версия " + Version + "."
	case k == "oldkiosk":
		msg = "Компьютер заблокирован, а программа на нём старая: по кнопке её не обновить. Один раз на этом компьютере: Ctrl+Alt+Del → «Выйти» → войдите в Windows своей учёткой → откройте Qoldau и войдите → «Обновить» → «Да»."
	case k == "oldmanual":
		msg = "Очень старая программа: по кнопке её не обновить. Один раз запустите на этом компьютере строку установки (ниже, в «Как поставить программу сотруднику»)."
	default:
		msg = "Сотрудник открыл Qoldau в браузере: обновлять нечего. Пусть откроет программу ярлыком «Qoldau» на рабочем столе."
	}
	scrMu.Unlock()
	if msg != "" {
		fail(w, 409, msg)
		return
	}
	writeAudit(u.ID, clientIP(r).String(), "Обновить программу сотрудника сейчас", nil, x.Name, true)
	writeJSON(w, map[string]any{"ok": true})
}
