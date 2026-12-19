//go:build windows

package main

// Звонки продажника из WhatsApp внутри Qoldau (Илияр, 19.12.2026): запись, отправка на сервер, «Слушать» в чате.
//
// Порядок: страница Qoldau после входа продажника включает запись (op "calls") → callWatch пишет звонок и сжимает →
// готовый файл сразу кладётся на этот компьютер зашифрованным (DPAPI: откроет только эта учётка Windows) → страница
// забирает его (qoldauCallTake), отправляет на сервер и говорит «дошло» (qoldauCallDone) → файл удаляется.
// Нет сети или программу закрыли — запись ждёт здесь и уходит, когда этот же сотрудник снова войдёт.
//
// Пишем только звонки из вкладки WhatsApp и только пока запись включена; продажник видит, что она идёт.

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed wacalls.js
var waCallsJS string

const (
	wvAddPermission = 23 // add_PermissionRequested
	permGetURI      = 3
	permGetKind     = 4
	permPutState    = 7
	wv8IsPlaying    = 87 // ICoreWebView2_8::get_IsDocumentPlayingAudio

	callWorld = "qoldau"
	callBind  = "qoldauCall"
	callKeep  = 60 * 24 * time.Hour // сервер записи старше не берёт
	callPart  = 1500 << 10          // страница забирает файл кусками; делится на 3 — куски base64 складываются подряд
)

var iidCoreWebView2_8 = windows.GUID{Data1: 0xE9632730, Data2: 0x6E1E, Data3: 0x43AB, Data4: [8]byte{0xB7, 0xB8, 0x7B, 0x2C, 0x9E, 0x62, 0xE0, 0x94}}

// callMute: самопроверка — голос с микрофона заменяется тишиной.
var callMute = false

// waCalls — запись звонков в одном окне программы.
type waCalls struct {
	h     *webHost
	user  int64
	quit  chan struct{}
	ended chan struct{}
	wa    atomic.Bool // сейчас звук идёт из вкладки WhatsApp
	items string      // свои записи (JSON): где ставить «Слушать»
	state string      // что сейчас играет
	phone string      // кому звонят
	sure  bool        // точно ему: нажали «позвонить» в его чате
	taken struct {    // последняя прочитанная запись: страница забирает её кусками
		uid  string
		data []byte
	}
}

type callMeta struct {
	UID   string `json:"uid"`
	User  int64  `json:"user"`
	At    int64  `json:"at"` // начало, мс
	Sec   int    `json:"sec"`
	Mic   int    `json:"mic"`
	Far   int    `json:"far"`
	Phone string `json:"phone"`
	Sure  bool   `json:"sure"`
	Mime  string `json:"mime"`
	Size  int    `json:"size"`
}

var callUIDFile = regexp.MustCompile(`^[0-9a-f]{32}$`)

// callsTmpDir: записи, которые ещё не дошли до сервера.
func callsTmpDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau", "Calls") }

// ---------- файл на компьютере продажника ----------

func dpapi(in []byte, open bool) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("пусто")
	}
	src := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	var out windows.DataBlob
	var err error
	if open {
		err = windows.CryptUnprotectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptProtectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	runtime.KeepAlive(in)
	if err != nil {
		return nil, err
	}
	b := append([]byte(nil), unsafe.Slice(out.Data, out.Size)...)
	windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return b, nil
}

func callSave(m callMeta, data []byte) error {
	head, _ := json.Marshal(m)
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(head)))
	b = append(append(b, head...), data...)
	enc, err := dpapi(b, false)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(callsTmpDir(), 0o700); err != nil {
		return err
	}
	p := filepath.Join(callsTmpDir(), m.UID+".bin")
	if err := os.WriteFile(p+".tmp", enc, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func callLoad(uid string) (m callMeta, data []byte, err error) {
	if !callUIDFile.MatchString(uid) {
		return m, nil, errors.New("нет такой записи")
	}
	enc, err := os.ReadFile(filepath.Join(callsTmpDir(), uid+".bin"))
	if err != nil {
		return m, nil, err
	}
	b, err := dpapi(enc, true)
	if err != nil {
		return m, nil, err
	}
	if len(b) < 4 || int(binary.LittleEndian.Uint32(b)) > len(b)-4 {
		return m, nil, errors.New("запись повреждена")
	}
	n := int(binary.LittleEndian.Uint32(b)) + 4
	if err := json.Unmarshal(b[4:n], &m); err != nil {
		return m, nil, err
	}
	return m, b[n:], nil
}

// callPending: записи этого сотрудника, которые ещё не дошли до сервера. Совсем старые убираем.
func callPending(user int64) []callMeta {
	out := []callMeta{}
	l, _ := filepath.Glob(filepath.Join(callsTmpDir(), "*.bin"))
	for _, p := range l {
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > callKeep {
			os.Remove(p)
			continue
		}
		if m, _, err := callLoad(strings.TrimSuffix(filepath.Base(p), ".bin")); err == nil && m.User == user {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b callMeta) int { return int(a.At - b.At) })
	return out
}

// ---------- включить и выключить ----------

// callsSet: страница сообщила, чьи звонки записывать (user 0 — не записывать). На потоке окна.
func (h *webHost) callsSet(user int64) {
	if c := h.calls; c != nil {
		if c.user == user {
			h.callsPending()
			return
		}
		h.callsStop(0)
	}
	if user == 0 {
		return
	}
	c := &waCalls{h: h, user: user, quit: make(chan struct{}), ended: make(chan struct{})}
	h.calls = c
	go func() {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-c.quit:
				return
			case <-tick.C:
				h.w.Dispatch(func() { c.wa.Store(h.waPlaying()) })
			}
		}
	}()
	go func() {
		defer close(c.ended)
		callWatch(callMute, c.quit, c.wa.Load, c.started, c.done)
	}()
	h.callsPending()
}

// callsStop: сотрудник вышел или программа закрывается. Идущий звонок дописывается и сохраняется на компьютере.
func (h *webHost) callsStop(wait time.Duration) {
	c := h.calls
	if c == nil {
		return
	}
	h.calls = nil
	close(c.quit)
	if wait > 0 {
		select {
		case <-c.ended:
		case <-time.After(wait):
		}
	}
}

// waPlaying: идёт ли звук из вкладки WhatsApp. Старый движок не умеет ответить — считаем, что да.
func (h *webHost) waPlaying() bool {
	p := h.panes["wa"]
	if p == nil || p.wv == nil {
		return false
	}
	if p.wv8 == nil {
		if hr := p.wv.call(0, uintptr(unsafe.Pointer(&iidCoreWebView2_8)), uintptr(unsafe.Pointer(&p.wv8))); int32(hr) < 0 || p.wv8 == nil {
			return true
		}
	}
	return p.wv8.flag(wv8IsPlaying)
}

// started: точно звонок. Узнаём, кому звонят, и показываем продажнику, что запись идёт.
func (c *waCalls) started() {
	c.h.w.Dispatch(func() {
		c.phone, c.sure = "", false
		if p := c.h.panes["wa"]; p != nil && p.one {
			c.phone = p.phone
		}
		c.h.inWA("self.__qd ? __qd.who() : ''", func(v string) {
			var who struct {
				Phone string `json:"phone"`
				Sure  bool   `json:"sure"`
			}
			if json.Unmarshal([]byte(v), &who) == nil && waPhoneRe.MatchString(who.Phone) {
				c.phone, c.sure = who.Phone, who.Sure
			}
		})
		c.h.eval(map[string]any{"call": "rec", "on": true})
	})
}

func (c *waCalls) done(d callDone) {
	known := make(chan struct{}, 1)
	c.h.w.Dispatch(func() { known <- struct{}{} }) // телефон пишется в потоке окна
	m := callMeta{User: c.user, At: d.start.UnixMilli(), Sec: d.sec, Mic: d.mic, Far: d.far, Mime: d.mime, Size: len(d.data)}
	select {
	case <-known:
	case <-time.After(time.Second): // окно уже закрывается, в его потоке никого нет
	}
	m.Phone, m.Sure = c.phone, c.sure
	rb := make([]byte, 16)
	rand.Read(rb)
	m.UID = hex.EncodeToString(rb)
	err := d.err
	if len(d.data) > 0 { // оборвалась на середине — сохраняем, что есть
		err = callSave(m, d.data)
	}
	c.h.w.Dispatch(func() {
		ev := map[string]any{"call": "rec", "on": false}
		if err != nil {
			ev["error"] = err.Error()
		}
		c.h.eval(ev)
		c.h.callsPending()
	})
}

func (h *webHost) callsPending() {
	if h.calls != nil {
		h.eval(map[string]any{"call": "pending", "list": callPending(h.calls.user)}) // и пустой: страница знает, что ждать нечего
	}
}

// bindCalls: страница забирает запись кусками и подтверждает, что она на сервере.
func (h *webHost) bindCalls() {
	h.w.Bind("qoldauCallTake", func(uid string, off int) string {
		c := h.calls
		if c == nil {
			return ""
		}
		if c.taken.uid != uid {
			m, data, err := callLoad(uid)
			if err != nil || m.User != c.user {
				return ""
			}
			c.taken.uid, c.taken.data = uid, data
		}
		if off < 0 || off >= len(c.taken.data) {
			return ""
		}
		return base64.StdEncoding.EncodeToString(c.taken.data[off:min(len(c.taken.data), off+callPart)])
	})
	h.w.Bind("qoldauCallDone", func(uid string) {
		if c := h.calls; c != nil && callUIDFile.MatchString(uid) {
			if m, _, err := callLoad(uid); err == nil && m.User == c.user {
				os.Remove(filepath.Join(callsTmpDir(), uid+".bin"))
			}
			c.taken.uid, c.taken.data = "", nil
		}
	})
}

// ---------- «Слушать» в чате ----------

// waCallsHook: наша часть страницы WhatsApp. ready — можно открывать страницу.
func (h *webHost) waCallsHook(p *webPane, ready func()) {
	on := func(event string, fn func(js string)) {
		name := wstr(event)
		var rcv *comObj
		p.wv.call(wvGetDevToolsReceiver, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&rcv)))
		runtime.KeepAlive(name)
		if rcv != nil {
			var tok int64
			rcv.call(cdpRecvAdd, newHandler(func(_ uintptr, args *comObj) { fn(args.str(cdpArgsGetParams)) }).ptr(), uintptr(unsafe.Pointer(&tok)))
		}
	}
	on("Runtime.executionContextCreated", func(js string) {
		var ev struct {
			Context struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"context"`
		}
		if json.Unmarshal([]byte(js), &ev) == nil && ev.Context.Name == callWorld {
			p.ctx = ev.Context.ID
		}
	})
	on("Runtime.bindingCalled", func(js string) {
		var ev struct {
			Name    string `json:"name"`
			Payload string `json:"payload"`
			Ctx     int64  `json:"executionContextId"`
		}
		if json.Unmarshal([]byte(js), &ev) == nil && ev.Name == callBind && ev.Ctx == p.ctx {
			h.fromWA(ev.Payload)
		}
	})
	bind, _ := json.Marshal(map[string]any{"name": callBind, "executionContextName": callWorld})
	src, _ := json.Marshal(map[string]any{"source": waCallsJS, "worldName": callWorld, "runImmediately": true})
	h.cdp(p, "Page.enable", "{}", nil)
	h.cdp(p, "Runtime.enable", "{}", nil)
	h.cdp(p, "Runtime.addBinding", string(bind), nil)
	h.cdp(p, "Page.addScriptToEvaluateOnNewDocument", string(src), func(uintptr, string) { ready() }) // не вышло — WhatsApp работает как обычно, без кнопки
}

// inWA: выполнить js в нашем «мире» страницы WhatsApp.
func (h *webHost) inWA(js string, done func(val string)) {
	p := h.panes["wa"]
	if p == nil || p.wv == nil || p.ctx == 0 {
		return
	}
	b, _ := json.Marshal(map[string]any{"expression": js, "contextId": p.ctx, "returnByValue": true})
	h.cdp(p, "Runtime.evaluate", string(b), func(_ uintptr, res string) {
		if done != nil {
			var out struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			}
			json.Unmarshal([]byte(res), &out)
			done(out.Result.Value)
		}
	})
}

func (h *webHost) fromWA(payload string) {
	var m struct {
		Op    string  `json:"op"`
		ID    int64   `json:"id"`
		Msg   string  `json:"msg"`
		Phone string  `json:"phone"`
		At    float64 `json:"at"`
	}
	if json.Unmarshal([]byte(payload), &m) != nil || h.calls == nil {
		return
	}
	switch m.Op {
	case "ready":
		h.callsPaint()
	case "match":
		h.eval(map[string]any{"call": "match", "id": m.ID, "msg": trunc(m.Msg, 160), "phone": trunc(m.Phone, 20)})
	case "play":
		h.eval(map[string]any{"call": "play", "id": m.ID})
	case "seek":
		h.eval(map[string]any{"call": "seek", "id": m.ID, "at": m.At})
	}
}

// callsPaint: отдать странице WhatsApp список записей и что сейчас играет.
func (h *webHost) callsPaint() {
	if c := h.calls; c != nil {
		if c.items != "" {
			h.inWA("self.__qd && __qd.items("+c.items+")", nil)
		}
		if c.state != "" {
			h.inWA("self.__qd && __qd.state("+c.state+")", nil)
		}
	}
}

// waPermission: микрофон и камеру во вкладке WhatsApp разрешаем без вопроса — только самому WhatsApp.
func (h *webHost) waPermission(p *webPane) {
	var tok int64
	p.wv.call(wvAddPermission, newHandler(func(_ uintptr, args *comObj) {
		var kind int32
		args.call(permGetKind, uintptr(unsafe.Pointer(&kind)))
		if (kind == 1 || kind == 2) && waOwn(args.str(permGetURI)) {
			args.call(permPutState, 1)
		}
	}).ptr(), uintptr(unsafe.Pointer(&tok)))
}
