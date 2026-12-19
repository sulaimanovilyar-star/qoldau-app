//go:build windows && panetest

package main

// Проба «Запись звонка» (Илияр, 19.12.2026) — отдельная тестовая программа, в рабочую не входит:
//
//	go build -tags panetest -ldflags "-H windowsgui" -o Proba-zvonka.exe .
//
// Открытая без слов программа показывает одно окно: WhatsApp внутри, сверху — что происходит.
// Проверяем три вещи: звонок из WhatsApp внутри Qoldau идёт; в записи слышно обоих; кнопка «Слушать» встаёт в чате
// на сообщение об этом звонке. Вход в WhatsApp и записи — только в папке пробы на этом компьютере, никуда не отправляются;
// «Закончить и удалить всё» стирает папку.
//
// QOLDAU_POC_DIR — другая папка. QOLDAU_POC_FAKE=1 — вместо WhatsApp своя тестовая страница (calltest_fake.html):
// она сама «звонит», а программа проверяет кнопку; голос с микрофона при этом не сохраняется.

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

//go:embed calltest_chat.js
var callChatJS string

//go:embed calltest_fake.html
var callFakeHTML string

//go:embed calltest_top.html
var callTopHTML string

const (
	wvAddPermission  = 23 // add_PermissionRequested
	permGetURI       = 3
	permGetKind      = 4
	permPutState     = 7
	callTopH         = 190 // высота верхней полосы в точках страницы
	callWorld        = "qoldau"
	callBind         = "qoldauCall"
	callWhatsAppHost = "web.whatsapp.com"
)

// Запуск — из main, не из init: ответы Windows из чужих потоков Go отдаёт только после init.
func init() {
	probeMain = func() bool {
		if len(os.Args) == 1 || os.Args[1] == "calltest" { // без слов — всегда проба, даже если файл переименовали
			cmdCallTest()
			return true
		}
		if len(os.Args) > 1 && os.Args[1] == "calltest-wipe" {
			callTestWipe(os.Getenv("QOLDAU_POC_DIR"))
			return true
		}
		return false
	}
}

// callTestWipe стирает папку пробы: вход в WhatsApp, записи, журнал. Чужую папку не тронет: в папке пробы всегда есть rec и web.
func callTestWipe(base string) {
	for _, d := range []string{"rec", "web"} {
		if fi, err := os.Stat(filepath.Join(base, d)); base == "" || err != nil || !fi.IsDir() {
			return
		}
	}
	for i := 0; i < 40; i++ {
		if os.RemoveAll(base) == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

type callItem struct {
	ID     int     `json:"id"`
	From   int64   `json:"from"` // начало и конец, мс: по ним страница находит сообщение о звонке
	To     int64   `json:"to"`
	Sec    float64 `json:"sec"`
	Mic    bool    `json:"mic"` // слышно продажника
	Far    bool    `json:"far"` // слышно клиента
	HowMic string  `json:"how_mic"`
	HowFar string  `json:"how_far"`
	file   string
}

type callTest struct {
	base string
	raw  webview2.WebView
	h    *webHost
	fake bool
	logF *os.File

	mu    sync.Mutex
	items []*callItem
	ctx   int64 // наш отдельный «мир» внутри страницы WhatsApp: сама страница его не видит
	wipe  bool
}

func (c *callTest) logf(f string, a ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.logF != nil {
		fmt.Fprintln(c.logF, time.Now().Format("15:04:05 ")+fmt.Sprintf(f, a...))
	}
}

// top: сообщение верхней полосе.
func (c *callTest) top(m map[string]any) {
	b, _ := json.Marshal(m)
	c.raw.Dispatch(func() { c.raw.Eval("window.onProba && onProba(" + string(b) + ")") })
}

func cmdCallTest() {
	runtime.LockOSThread()
	sharpDPI()
	c := &callTest{base: os.Getenv("QOLDAU_POC_DIR"), fake: os.Getenv("QOLDAU_POC_FAKE") != ""}
	if c.base == "" {
		c.base = filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau-proba-zvonka")
	}
	for _, d := range []string{"rec", "web", "main"} {
		if os.MkdirAll(filepath.Join(c.base, d), 0o700) != nil {
			os.Exit(2)
		}
	}
	c.logF, _ = os.OpenFile(filepath.Join(c.base, "proba-log.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	webProfilesDir = filepath.Join(c.base, "web")
	if c.fake {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			c.logf("тестовая страница: %v", err)
			os.Exit(2)
		}
		go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'self' 'unsafe-inline'; media-src 'self' blob: data:") // строго, как у WhatsApp
			fmt.Fprint(w, callFakeHTML)
		}))
		waSites = append(waSites, "127.0.0.1")
		webHome["wa"] = "http://" + ln.Addr().String() + "/"
	}
	c.raw = webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true, DataPath: filepath.Join(c.base, "main"),
		WindowOptions: webview2.WindowOptions{Title: "Qoldau — проба записи звонка", Width: 1240, Height: 900, Center: true},
	})
	if c.raw == nil {
		c.logf("нет движка WebView2")
		os.Exit(2)
	}
	hwnd := uintptr(c.raw.Window())
	c.h = newWebHost(c.raw, hwnd)
	c.raw.Bind("probaPlay", func(id int) string { return c.data(id) })
	c.raw.Bind("probaLog", func(s string) { c.logf("окно: %s", trunc(s, 300)) })
	c.raw.Bind("probaEnd", func() { c.wipe = true; c.raw.Terminate() })
	c.raw.SetHtml(callTopHTML)
	c.logf("старт, тестовая страница: %v", c.fake)

	quit := make(chan struct{})
	go c.keepLayout(hwnd, quit)
	go c.attach(quit)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		callWatch(c.fake, quit, func() {
			c.logf("ЗВОНОК начался, запись идёт")
			c.top(map[string]any{"rec": true})
		}, c.done, c.logf)
	}()
	c.raw.Run()
	close(quit)
	select {
	case <-watched:
	case <-time.After(4 * time.Second):
	}
	c.logf("окно закрыто")
	if c.wipe {
		c.h.closeAll()
		c.raw.Destroy()
		c.logF.Close()
		c.logF = nil
		// движок отпускает файлы только после выхода программы: дочищает вторая копия без окна
		cmd := exec.Command(os.Args[0], "calltest-wipe")
		cmd.Env = append(os.Environ(), "QOLDAU_POC_DIR="+c.base)
		if cmd.Start() != nil {
			os.RemoveAll(c.base)
		}
	}
}

// keepLayout: WhatsApp занимает всё место под верхней полосой, в том числе когда окно растянули.
func (c *callTest) keepLayout(hwnd uintptr, quit <-chan struct{}) {
	last := [4]int32{}
	for {
		c.raw.Dispatch(func() {
			var rc [4]int32
			procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			if rc == last {
				return
			}
			last = rc
			c.logf("окно %dx%d", rc[2], rc[3])
			top := int32(callTopH)
			if dpi, _, _ := user32.NewProc("GetDpiForWindow").Call(hwnd); dpi > 0 {
				top = top * int32(dpi) / 96
			}
			c.h.do(webCmd{Op: "profile", Profile: "proba", Free: true})
			c.h.do(webCmd{Op: "show", Pane: "wa", X: 0, Y: float64(top), W: float64(rc[2]), H: float64(max(100, rc[3]-top))})
		})
		select {
		case <-quit:
			return
		case <-time.After(400 * time.Millisecond):
		}
	}
}

// attach: когда движок вкладки готов — разрешаем микрофон и ставим в страницу поиск сообщений о звонке.
func (c *callTest) attach(quit <-chan struct{}) {
	ready := make(chan bool, 1)
	for i := 0; i < 150; i++ {
		c.raw.Dispatch(func() {
			p := c.h.panes["wa"]
			ok := p != nil && p.wv != nil
			if i%10 == 0 || ok {
				c.logf("вкладка: есть %v, движок %v, среда %v (ждём %v)", p != nil, ok, c.h.env != nil, c.h.envWait)
			}
			if ok {
				c.hook(p)
			}
			ready <- ok
		})
		select {
		case <-quit:
			return
		case ok := <-ready:
			if ok {
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	c.logf("вкладка WhatsApp не открылась")
	c.top(map[string]any{"err": "WhatsApp не открылся. Закрой окно и открой пробу ещё раз."})
}

func (c *callTest) hook(p *webPane) {
	var tok int64
	p.wv.call(wvAddPermission, newHandler(func(_ uintptr, args *comObj) {
		var kind int32
		args.call(permGetKind, uintptr(unsafe.Pointer(&kind)))
		host := siteHost(args.str(permGetURI))
		ok := (kind == 1 || kind == 2) && (host == callWhatsAppHost || c.fake) // микрофон и камера — только WhatsApp
		if ok {
			args.call(permPutState, 1)
		}
		c.logf("сайт просит разрешение %d: %v", kind, ok)
	}).ptr(), uintptr(unsafe.Pointer(&tok)))

	c.on(p, "Runtime.executionContextCreated", func(js string) {
		var ev struct {
			Context struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"context"`
		}
		if json.Unmarshal([]byte(js), &ev) == nil && ev.Context.Name == callWorld {
			c.ctx = ev.Context.ID
			c.logf("страница готова")
			c.sendItems()
		}
	})
	c.on(p, "Runtime.bindingCalled", func(js string) {
		var ev struct {
			Name    string `json:"name"`
			Payload string `json:"payload"`
		}
		if json.Unmarshal([]byte(js), &ev) == nil && ev.Name == callBind {
			c.fromPage(p, ev.Payload)
		}
	})
	step := func(name string) func(uintptr, string) {
		return func(hr uintptr, res string) {
			if int32(hr) < 0 {
				c.logf("%s: код %08x %s", name, uint32(hr), trunc(res, 200))
			}
		}
	}
	src, _ := json.Marshal(map[string]any{"source": callChatJS, "worldName": callWorld, "runImmediately": true})
	bind, _ := json.Marshal(map[string]any{"name": callBind, "executionContextName": callWorld})
	c.h.cdp(p, "Page.enable", "{}", step("Page.enable"))
	c.h.cdp(p, "Runtime.enable", "{}", step("Runtime.enable"))
	c.h.cdp(p, "Runtime.addBinding", string(bind), step("addBinding"))
	c.h.cdp(p, "Page.addScriptToEvaluateOnNewDocument", string(src), func(hr uintptr, res string) {
		step("addScript")(hr, res)
		c.logf("часть для чата поставлена: %08x", uint32(hr))
		c.h.navigate(p, p.url) // заново: первая загрузка началась раньше, чем часть для чата встала на место
	})
}

// on: событие DevTools-протокола вкладки.
func (c *callTest) on(p *webPane, event string, fn func(js string)) {
	name := wstr(event)
	var rcv *comObj
	hr := p.wv.call(wvGetDevToolsReceiver, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&rcv)))
	runtime.KeepAlive(name)
	if int32(hr) < 0 || rcv == nil {
		c.logf("нет события %s (код %08x)", event, uint32(hr))
		return
	}
	var tok int64
	rcv.call(cdpRecvAdd, newHandler(func(_ uintptr, args *comObj) { fn(args.str(cdpArgsGetParams)) }).ptr(), uintptr(unsafe.Pointer(&tok)))
}

// inPage: выполнить js в нашем «мире» страницы. Вызывать на потоке окна.
func (c *callTest) inPage(js string, done func(val string)) {
	p := c.h.panes["wa"]
	if p == nil || p.wv == nil || c.ctx == 0 {
		return
	}
	b, _ := json.Marshal(map[string]any{"expression": js, "contextId": c.ctx, "returnByValue": true})
	c.h.cdp(p, "Runtime.evaluate", string(b), func(hr uintptr, res string) {
		if int32(hr) < 0 {
			c.logf("страница не приняла команду: код %08x", uint32(hr))
		}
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

func (c *callTest) sendItems() {
	c.mu.Lock()
	b, _ := json.Marshal(c.items)
	c.mu.Unlock()
	c.inPage("self.__qd && __qd.items("+string(b)+")", nil)
}

// fromPage: что сообщила наша часть страницы. Текста сообщений и имён в журнале нет — только «нашлось / не нашлось».
func (c *callTest) fromPage(p *webPane, payload string) {
	var m struct {
		Op  string `json:"op"`
		ID  int    `json:"id"`
		Msg string `json:"msg"`
		X   float64
		Y   float64
	}
	if json.Unmarshal([]byte(payload), &m) != nil {
		return
	}
	switch m.Op {
	case "in":
		c.logf("WhatsApp открыт, чаты видны")
		c.top(map[string]any{"in": true})
	case "qr":
		c.logf("WhatsApp открылся, просит войти по QR-коду")
	case "button":
		c.logf("кнопка «Слушать» поставлена на звонок %d", m.ID)
		c.top(map[string]any{"button": m.ID})
		if c.fake { // самопроверка: нажимаем настоящим щелчком мыши
			for _, t := range []string{"mousePressed", "mouseReleased"} {
				b, _ := json.Marshal(map[string]any{"type": t, "x": m.X, "y": m.Y, "button": "left", "clickCount": 1})
				c.h.cdp(p, "Input.dispatchMouseEvent", string(b), nil)
			}
		}
	case "play":
		c.logf("нажата «Слушать» в чате, звонок %d", m.ID)
		data := c.data(m.ID)
		const part = 1 << 20
		for i := 0; i < len(data); i += part {
			b, _ := json.Marshal(data[i:min(len(data), i+part)])
			c.inPage(fmt.Sprintf("__qd.part(%d,%s)", m.ID, b), nil)
		}
		c.inPage(fmt.Sprintf("__qd.ready(%d)", m.ID), nil)
	case "playing":
		c.logf("запись %d играет в чате", m.ID)
		c.top(map[string]any{"played": m.ID})
		if os.Getenv("QOLDAU_POC_FAKE") == "wipe" { // самопроверка «Закончить и удалить всё»
			time.AfterFunc(2*time.Second, func() { c.raw.Dispatch(func() { c.wipe = true; c.raw.Terminate() }) })
		}
	case "log":
		c.logf("страница: %s", trunc(m.Msg, 300))
	}
}

// data: запись для проигрывателя.
func (c *callTest) data(id int) string {
	c.mu.Lock()
	file := ""
	for _, x := range c.items {
		if x.ID == id {
			file = x.file
		}
	}
	c.mu.Unlock()
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}

// done: звонок кончился — сохраняем и говорим странице.
func (c *callTest) done(r *callRec) {
	mic, far := r.mic.heard(), r.far.heard()
	c.mu.Lock()
	it := &callItem{ID: len(c.items) + 1, From: r.start.UnixMilli(), To: time.Now().UnixMilli(), Sec: r.seconds(),
		Mic: mic > 0.02, Far: far > 0.02, HowMic: r.mic.how, HowFar: r.far.how}
	it.file = filepath.Join(c.base, "rec", fmt.Sprintf("zvonok-%d.wav", it.ID))
	c.items = append(c.items, it)
	c.mu.Unlock()
	err := os.WriteFile(it.file, r.wav(), 0o600)
	c.logf("ЗВОНОК кончился: %.1f с; продажник слышен %.0f%% времени (%s, пик %d, %v); клиент %.0f%% (%s, пик %d, %v); файл: %v",
		it.Sec, mic*100, r.mic.how, r.mic.peak, r.mic.err, far*100, r.far.how, r.far.peak, r.far.err, err)
	c.top(map[string]any{"rec": false, "item": it})
	c.raw.Dispatch(c.sendItems)
}
