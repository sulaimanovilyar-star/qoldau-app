package main

// Таймер «Без звонка» (Илияр, 19.12.2026): сколько продажник на работе никому не звонит. 15 минут и больше — красный
// (сколько минут, меняет только администратор); в «Аналитике» — сколько всего времени он так просидел и сколько раз.
//
// Считается только рабочее время: человек пришёл, идут рабочие часы, не обед и он не отмечал «Отойти». В выходной — если
// он вышел на работу. Звонок — любой набор из WhatsApp внутри Qoldau, клиент мог и не ответить; звонки с телефона
// программа не видит. Пока разговор идёт, программа продажника сообщает об этом сама (запись придёт позже).
// До самой первой записи в базе звонков программа не знала, поэтому то время не считается.

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// программа напоминает об идущем звонке каждые 45 секунд; замолчала — звонок кончился
const slCallFresh = 100 * time.Second

func init() { DefaultSettings["sales_idle_min"] = "15" }

// slIdleRed: через сколько времени без звонка таймер краснеет.
func slIdleRed() time.Duration {
	n := settingInt("sales_idle_min")
	if n < 1 {
		n = 15
	}
	return time.Duration(n) * time.Minute
}

// slIdleEditor: менять это время может только администратор — не директор и не РОП.
func slIdleEditor(u *User) bool { return u.Role == "admin" && u.AsBy == 0 }

// POST /api/leads/idle {min}
func hSaleIdleSet(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Min int `json:"min"`
	}
	if !slIdleEditor(u) {
		fail(w, 403, "Это время меняет только администратор")
		return
	}
	if readJSON(r, &in) != nil || in.Min < 1 || in.Min > 240 {
		fail(w, 400, "Поставь от 1 до 240 минут")
		return
	}
	setSetting("sales_idle_min", strconv.Itoa(in.Min))
	auditDetail(r, strconv.Itoa(in.Min)+" мин")
	writeJSON(w, map[string]any{"min": in.Min})
}

type slSpan struct{ a, b time.Time }

func spanCut(l []slSpan, a, b time.Time) []slSpan {
	if !b.After(a) {
		return l
	}
	out := []slSpan{}
	for _, s := range l {
		if x := (slSpan{s.a, minT(s.b, a)}); x.b.After(x.a) {
			out = append(out, x)
		}
		if x := (slSpan{maxT(s.a, b), s.b}); x.b.After(x.a) {
			out = append(out, x)
		}
	}
	return out
}

// spanIn: сколько рабочего времени попало между a и b.
func spanIn(l []slSpan, a, b time.Time) (sum time.Duration) {
	for _, s := range l {
		if x, y := maxT(s.a, a), minT(s.b, b); y.After(x) {
			sum += y.Sub(x)
		}
	}
	return
}

// ---------- звонок, который идёт сейчас ----------

type slCallNow struct {
	on          bool
	since, seen time.Time
}

var (
	slCallMu sync.Mutex
	slCalls  = map[int64]slCallNow{}
)

// slCallOf: последний звонок, о котором сообщила программа, и идёт ли он ещё.
func slCallOf(uid int64) (s slSpan, on bool) {
	slCallMu.Lock()
	c, ok := slCalls[uid]
	slCallMu.Unlock()
	if !ok {
		return
	}
	if c.on && now().Sub(c.seen) < slCallFresh {
		return slSpan{c.since, now()}, true
	}
	return slSpan{c.since, c.seen}, false
}

// POST /api/my/calls/live {on}: программа сообщает, что продажник сейчас звонит или закончил.
func hMyCallLive(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		On bool `json:"on"`
	}
	if !salesRole(u.Role) || u.AsBy != 0 {
		fail(w, 403, "Звонки — только у отдела продаж")
		return
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	t := now()
	slCallMu.Lock()
	c := slCalls[u.ID]
	switch {
	case in.On && (!c.on || t.Sub(c.seen) >= slCallFresh):
		slCalls[u.ID] = slCallNow{true, t, t}
	case c.on:
		c.on = in.On
		if t.Sub(c.seen) < slCallFresh {
			c.seen = t
		}
		slCalls[u.ID] = c
	}
	slCallMu.Unlock()
	writeJSON(w, myStatus(u.ID))
}

// ---------- счёт ----------

type slIdleNow struct {
	Min  int  `json:"min"`
	Red  bool `json:"red"`
	Call bool `json:"call"` // сейчас звонит
}

type slIdle struct {
	Idle time.Duration // время без звонков, только отрезки, когда таймер был красным
	N    int           // сколько таких отрезков
	day  map[string]time.Duration
	now  *slIdleNow // только за сегодня и только пока человек на работе
}

// slIdleFrom: с какого времени программа знает о звонках.
func slIdleFrom() time.Time {
	var at string
	db.QueryRow(`SELECT IFNULL(MIN(started_at),'') FROM sale_calls`).Scan(&at)
	return parseTS(at)
}

func slIdleOf(users []int64, from, to string) (map[int64]*slIdle, error) {
	out := map[int64]*slIdle{}
	if len(users) == 0 {
		return out, nil
	}
	var ids []string
	for _, id := range users {
		ids = append(ids, strconv.FormatInt(id, 10))
		out[id] = &slIdle{day: map[string]time.Duration{}}
	}
	in := ` user_id IN (` + strings.Join(ids, ",") + `)`
	type key struct {
		user int64
		day  string
	}
	t, today, first, red := now(), todayS(), slIdleFrom(), slIdleRed()
	ws, we, ls, le := setting("work_start"), setting("work_end"), setting("lunch_start"), setting("lunch_end")

	work, ends := map[key][]slSpan{}, map[key]time.Time{}
	rows, err := db.Query(`SELECT user_id,day,came,left_at,last_ping FROM workdays WHERE came<>'' AND day>=? AND day<=? AND`+in, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k key
		var came, left, ping string
		rows.Scan(&k.user, &k.day, &came, &left, &ping)
		end := parseTS(ping)
		if left != "" {
			end = parseTS(left)
		} else if k.day == today && t.Sub(end) <= 10*time.Minute {
			end = t
		}
		s := slSpan{maxT(parseTS(came), hm(k.day, ws)), minT(end, hm(k.day, we))}
		if s.b.After(s.a) {
			work[k], ends[k] = spanCut([]slSpan{s}, hm(k.day, ls), hm(k.day, le)), s.b
		}
	}
	rows.Close()
	rows, err = db.Query(`SELECT user_id,day,start,end_at FROM aways WHERE day>=? AND day<=? AND`+in, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k key
		var a, b string
		rows.Scan(&k.user, &k.day, &a, &b)
		end := parseTS(b)
		if b == "" {
			end = ends[k]
		}
		work[k] = spanCut(work[k], parseTS(a), end)
	}
	rows.Close()

	calls := map[key][]slSpan{}
	rows, err = db.Query(`SELECT user_id,started_at,sec FROM sale_calls WHERE started_at>=? AND started_at<? AND`+in, from, hm(to, "00:00").AddDate(0, 0, 1).Format(dayLayout))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k key
		var at string
		var sec int
		rows.Scan(&k.user, &at, &sec)
		a := parseTS(at)
		k.day = a.Format(dayLayout)
		calls[k] = append(calls[k], slSpan{a, a.Add(time.Duration(sec) * time.Second)})
	}
	rows.Close()

	for k, w := range work {
		l, calling := calls[k], false
		if k.day == today {
			var c slSpan
			if c, calling = slCallOf(k.user); !c.a.IsZero() && c.a.Format(dayLayout) == today {
				l = append(l, c)
			}
		}
		slices.SortFunc(l, func(a, b slSpan) int { return a.a.Compare(b.a) })
		x := out[k.user]
		last := hm(k.day, "00:00") // конец прошлого звонка
		known := w                 // время, за которое о звонках известно
		switch {
		case first.IsZero():
			known = nil
		case first.After(last):
			known = spanCut(w, last, first)
		}
		gap := func(a, b time.Time) {
			if d := spanIn(known, a, b); d >= red {
				x.Idle += d
				x.N++
				x.day[k.day] += d
			}
		}
		for _, c := range l {
			gap(last, c.a)
			last = maxT(last, c.b)
		}
		gap(last, hm(k.day, "00:00").AddDate(0, 0, 1))
		if k.day == today && len(w) > 0 && !t.Before(hm(today, ws)) && t.Before(hm(today, we)) && !(!t.Before(hm(today, ls)) && t.Before(hm(today, le))) {
			d := spanIn(w, last, t)
			x.now = &slIdleNow{Min: int(d.Minutes()), Red: !calling && d >= red, Call: calling}
		}
	}
	return out, nil
}

// slIdleLive: таймер этих продажников сейчас. nil — таймера нет: не на работе, обед, отошёл или запись звонков выключена.
func slIdleLive(users []int64, live func(int64) Live) map[int64]*slIdleNow {
	out := map[int64]*slIdleNow{}
	if !callsOn() {
		return out
	}
	l, err := slIdleOf(users, todayS(), todayS())
	if err != nil {
		return out
	}
	for id, x := range l {
		if x.now != nil && live(id).Color == "green" {
			out[id] = x.now
		}
	}
	return out
}

// slSetIdle ставит таймер продажникам отдела. Руководитель, который сам не продаёт, звонить не обязан — у него таймера нет.
func slSetIdle(l []*slSeller) {
	live := map[int64]Live{}
	var ids []int64
	for _, s := range l {
		if s.Sells && !s.Gone {
			live[s.ID] = s.Live
			ids = append(ids, s.ID)
		}
	}
	now := slIdleLive(ids, func(id int64) Live { return live[id] })
	for _, s := range l {
		if s.Sells && !s.Gone {
			s.Idle = now[s.ID]
		}
	}
}
