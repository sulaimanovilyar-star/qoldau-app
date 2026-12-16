package main

// Что за программа у каждого сотрудника. Страница в окне сотрудника раз в 3 секунды спрашивает
// GET /api/screen/poll (screen.go) и заодно сообщает: это окно программы или браузер, версия окна,
// заблокирован ли компьютер («только Qoldau») и умеет ли окно обновиться само. Директор видит это
// в «Экране сотрудника» (точная причина, почему экрана нет) и в списке «Сотрудники» (у кого старая
// программа). Хранится только в памяти: после перезапуска сервера окна сообщат заново за секунды.

import (
	"net/http"
	"regexp"
	"time"
)

type clientInfo struct {
	At    time.Time
	App   bool   // окно программы Qoldau (а не браузер)
	Host  string // версия окна; "" — браузер или окно старее 1.6.0 (оно версию не сообщает)
	Kiosk bool   // заблокированный компьютер: учётка Windows «Сотрудник», только Qoldau на весь экран
	Renew bool   // окно умеет обновиться само
	Win   bool   // в окне есть «Экран сотрудника» (окно 1.19.5 и новее)
}

var (
	scrClients = map[int64]*clientInfo{} // по сотруднику, под scrMu
	hostVerRe  = regexp.MustCompile(`^[0-9A-Za-z.\-]{1,20}$`)
)

// clientGone: столько без вопросов от окна — сотрудник не на связи (окно закрыто, компьютер выключен).
const clientGone = 2 * time.Minute

// readClientInfo: что сообщила страница в запросе GET /api/screen/poll.
func readClientInfo(r *http.Request) *clientInfo {
	q := r.URL.Query()
	c := &clientInfo{At: now(), Win: q.Get("win") == "1", App: q.Get("app") == "1", Kiosk: q.Get("kiosk") == "1", Renew: q.Get("renew") == "1"}
	if h := q.Get("host"); hostVerRe.MatchString(h) {
		c.Host = h
	}
	if q.Get("app") == "" { // страница старее этой версии сервера: знает только про «Экран»
		c.App = c.Win
	}
	return c
}

// kind: «ok» — окно этой версии или новее; «old» — окно старое, но обновится само; «oldkiosk» — старое
// на заблокированном компьютере, само не обновится; «oldmanual» — окно старее 1.6.0, само не умеет;
// «browser» — Qoldau открыт в браузере; "" — сотрудник не на связи.
func (c *clientInfo) kind() string {
	if c == nil || now().Sub(c.At) > clientGone {
		return ""
	}
	switch {
	case !c.App:
		return "browser"
	case c.Host != "" && !newerVersion(Version, c.Host):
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
