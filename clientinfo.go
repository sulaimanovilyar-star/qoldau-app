package main

// Что за программа у каждого сотрудника. Страница в окне сотрудника раз в 3 секунды спрашивает
// GET /api/screen/poll (screen.go) и заодно сообщает: это окно программы или браузер, версия окна,
// заблокирован ли компьютер («только Qoldau») и умеет ли окно обновиться само. Директор видит это
// в «Экране сотрудника» (точная причина, почему экрана нет) и в списке «Сотрудники» (у кого старая
// программа). Хранится только в памяти: после перезапуска сервера окна сообщат заново за секунды.

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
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
}

var (
	scrClients = map[int64]*clientInfo{} // по сотруднику, под scrMu
	hostVerRe  = regexp.MustCompile(`^[0-9A-Za-z.\-]{1,20}$`)
	// «Обновить у всех сейчас»: когда администратор нажал (под scrMu). Пять минут окна со старой
	// страницей или программой узнают об этом из опроса и обновляются после короткого отсчёта
	// (web/app.js updNow), не дожидаясь, пока сотрудник закроет карточку.
	updAllAt time.Time
)

const updAllFor = 5 * time.Minute

// needsUpd: сказать окну «обновись сейчас» (под scrMu). Окну, которое уже не смогло обновиться, — нет:
// причину администратор видит в списке, а отсчёт по кругу сотруднику только мешает.
func (c *clientInfo) needsUpd() bool {
	if updAllAt.IsZero() || now().Sub(updAllAt) > updAllFor || c.Err != "" {
		return false
	}
	k := c.kind()
	return k == "old" || (k != "" && c.Wait)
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
		Wait: q.Get("wait") == "1", Err: cleanRenewErr(q.Get("rerr"))}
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

// GET /api/clients — компьютеры сотрудников на связи: кто, с какого компьютера, какая программа. Видит тот же,
// кто видит строку установки (администратор, а без него — директор): там же «Открыть и управлять».
func hClients(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Это видит администратор")
		return
	}
	type row struct {
		UserID int64  `json:"user_id"`
		Name   string `json:"name"`
		Role   string `json:"role"`
		IP     string `json:"ip"`
		Ver    string `json:"ver"`
		Kind   string `json:"kind"`
		Kiosk  bool   `json:"kiosk"`
		Screen bool   `json:"screen"` // в окне есть «Экран сотрудника»
		Seen   string `json:"seen"`
		Wait   bool   `json:"wait"` // страница ждёт, пока сотрудник освободится
		Err    string `json:"err"`  // почему окно не обновилось
	}
	scrMu.Lock()
	snap := map[int64]clientInfo{}
	for id, c := range scrClients {
		if c.kind() != "" {
			snap[id] = *c
		}
	}
	scrMu.Unlock()
	out := []row{}
	for id, c := range snap {
		x, err := loadUser(id)
		if err != nil || !x.Active {
			continue
		}
		out = append(out, row{UserID: id, Name: x.Name, Role: x.Role, IP: c.IP, Ver: c.Host, Kind: c.kind(), Kiosk: c.Kiosk, Screen: c.Win, Seen: c.At.Format(tsLayout),
			Wait: c.Wait, Err: c.Err})
	}
	// сначала те, у кого старая программа или браузер, — их надо обновить
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Kind == "ok") != (out[j].Kind == "ok") {
			return out[j].Kind == "ok"
		}
		return out[i].Name < out[j].Name
	})
	writeJSON(w, map[string]any{"version": Version, "clients": out})
}

// POST /api/clients/update — «Обновить у всех сейчас»: окна со старой страницей или программой
// обновляются после короткого отсчёта, не дожидаясь, пока сотрудник закроет карточку (needsUpd).
func hClientsUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Это может администратор")
		return
	}
	scrMu.Lock()
	updAllAt = now()
	n := 0
	for _, c := range scrClients {
		if c.needsUpd() {
			n++
		}
	}
	scrMu.Unlock()
	writeAudit(u.ID, clientIP(r).String(), "Обновить программу у всех сотрудников сейчас", nil, fmt.Sprintf("окон со старой версией на связи: %d", n), true)
	writeJSON(w, map[string]any{"ok": true, "n": n})
}
