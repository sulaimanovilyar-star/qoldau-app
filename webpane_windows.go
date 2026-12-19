//go:build windows

package main

// WhatsApp и браузер внутри окна Qoldau.
//
// Это ещё два движка WebView2 в том же окне, каждый в своём дочернем окне поверх правой части
// (меню Qoldau слева остаётся видно). Где их показать, говорит страница Qoldau (web/app.js)
// через window.qoldauWeb; что происходит внутри (адрес, заголовок, новые сообщения WhatsApp),
// Go сообщает странице через window.qoldauWebEvent.
//
// Вход в WhatsApp и в Google (куки) свой у каждого сотрудника Qoldau на этом компьютере:
// папка %LOCALAPPDATA%\Qoldau\Web\u<номер сотрудника>. Пароли браузер не запоминает.
// Какие сайты можно открывать — webrules.go.
//
// Библиотека go-webview2 умеет только одно окно и не даёт нужных событий, поэтому здесь
// прямые вызовы WebView2 (COM): номера методов — порядок в WebView2.h, он не меняется.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// ---------- COM: объекты WebView2 и наши обработчики событий ----------

type comObj struct{ vtbl *[128]uintptr } // 128: у ICoreWebView2_4 методов больше 64 (webfiles_windows.go)

// Адреса переменных в a держим на месте до конца вызова (так же объявлен LazyProc.Call).
//
//go:uintptrescapes
func (o *comObj) call(i int, a ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, a...)...)
	return r
}

func (o *comObj) addRef()  { o.call(1) }
func (o *comObj) release() { o.call(2) }

// str: метод вида get_X(LPWSTR*), строку отдаёт и освобождает.
func (o *comObj) str(i int) string {
	var p *uint16
	if hr := o.call(i, uintptr(unsafe.Pointer(&p))); int32(hr) < 0 || p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	windows.CoTaskMemFree(unsafe.Pointer(p))
	return s
}

// flag: метод вида get_X(BOOL*).
func (o *comObj) flag(i int) bool {
	var b int32
	o.call(i, uintptr(unsafe.Pointer(&b)))
	return b != 0
}

// comHandler — обработчик события для WebView2. У всех нужных нам обработчиков один вид:
// Invoke(this, a, b): для «готово» a — код результата, b — объект; для событий a — источник, b — подробности.
type comHandler struct {
	vtbl *[4]uintptr
	fn   func(a uintptr, b *comObj)
}

var comHandlerVtbl = [4]uintptr{
	windows.NewCallback(func(this *comHandler, iid, out *uintptr) uintptr {
		if out != nil {
			*out = uintptr(unsafe.Pointer(this))
		}
		return 0
	}),
	windows.NewCallback(func(this *comHandler) uintptr { return 1 }),
	windows.NewCallback(func(this *comHandler) uintptr { return 1 }),
	windows.NewCallback(func(this *comHandler, a uintptr, b *comObj) uintptr {
		defer func() { recover() }() // ошибка в одном событии не должна закрыть программу
		this.fn(a, b)
		return 0
	}),
}

var comKeep []*comHandler // WebView2 держит ссылки на обработчики: живут до конца программы

func newHandler(fn func(a uintptr, b *comObj)) *comHandler {
	h := &comHandler{vtbl: &comHandlerVtbl, fn: fn}
	comKeep = append(comKeep, h)
	return h
}

func (h *comHandler) ptr() uintptr { return uintptr(unsafe.Pointer(h)) }

const (
	envCreateController = 3

	ctlPutIsVisible      = 4
	ctlPutBounds         = 6
	ctlMoveFocus         = 12
	ctlNotifyParentMoved = 23
	ctlClose             = 24
	ctlGetCoreWebView2   = 25

	wvGetSettings             = 3
	wvGetSource               = 4
	wvNavigate                = 5
	wvAddNavigationStarting   = 7
	wvAddSourceChanged        = 11
	wvAddHistoryChanged       = 13
	wvAddNavigationCompleted  = 15
	wvAddScriptOnCreated      = 27 // AddScriptToExecuteOnDocumentCreated
	wvReload                  = 31
	wvGetCanGoBack            = 38
	wvGetCanGoForward         = 39
	wvGoBack                  = 40
	wvGoForward               = 41
	wvStop                    = 43
	wvAddNewWindowRequested   = 44
	wvAddDocumentTitleChanged = 46
	wvGetDocumentTitle        = 48

	setPutIsWebMessageEnabled   = 6
	setPutAreDevToolsEnabled    = 12
	setPutAreHostObjectsAllowed = 16

	navArgsGetURI    = 3
	navArgsPutCancel = 8

	newWinGetURI      = 3
	newWinPutHandled  = 6
	newWinGetFeatures = 10
	featHasSize       = 4
)

// ---------- окна-подложки ----------

var (
	procCreateWinEx = user32.NewProc("CreateWindowExW")
	procRegClassEx  = user32.NewProc("RegisterClassExW")
	procDestroyWin  = user32.NewProc("DestroyWindow")
	procDefWinProc  = user32.NewProc("DefWindowProcW")
	paneClass       *uint16
)

type wndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

// newPaneWindow: пустое дочернее окно внутри окна Qoldau, в нём живёт движок WhatsApp или браузера.
func newPaneWindow(parent uintptr) uintptr {
	var inst windows.Handle
	windows.GetModuleHandleEx(0, nil, &inst)
	if paneClass == nil {
		paneClass = wstr("QoldauWebPane")
		wc := wndClassEx{wndProc: procDefWinProc.Addr(), instance: uintptr(inst), className: paneClass}
		wc.size = uint32(unsafe.Sizeof(wc))
		procRegClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	}
	const style = 0x40000000 | 0x04000000 | 0x02000000 // WS_CHILD | WS_CLIPSIBLINGS | WS_CLIPCHILDREN, пока скрыто
	h, _, _ := procCreateWinEx.Call(0, uintptr(unsafe.Pointer(paneClass)), 0, style, 0, 0, 100, 100, parent, 0, uintptr(inst), 0)
	return h
}

// ---------- WhatsApp и браузер ----------

type webPane struct {
	name    string // "wa", "gpt", "web" или "web-<номер>" (вкладки браузера)
	host    uintptr
	ctl, wv *comObj
	url     string // открыть, когда движок будет готов
	dead    bool
	one     bool   // WhatsApp в «Лидах»: виден один чат, без списка (wachat_windows.go)
	chat    int    // номер последней просьбы открыть чат
	phone   string // чей чат просили открыть последним
	skin    string // цвета Qoldau для чата в «Лидах» (JSON), пусто — цвета WhatsApp
	dark    bool
	ctx     int64   // наш «мир» в странице WhatsApp (wacalls_windows.go)
	wv8     *comObj // тот же движок, умеет сказать, идёт ли звук
}

type webHost struct {
	w       webview2.WebView
	parent  uintptr
	profile string // папка со входом в WhatsApp и Google; "" — в Qoldau никто не вошёл
	free    bool   // директор: сайты без ограничений
	gptOne  bool   // в ChatGPT только свой чат: список чатов спрятан (gptOneJS)
	allow   []string
	tabs    bool // страница Qoldau умеет вкладки браузера (1.9.0): новые окна открываются новой вкладкой
	env     *comObj
	envWait bool
	gen     int // растёт при смене сотрудника: ответы WebView2 для прежнего не применяются
	panes   map[string]*webPane
	cur     string   // какая видна сейчас
	shown   string   // какая была видна в прошлый раз (чтобы передать ей клавиатуру один раз)
	rect    [4]int32 // где показывать: x, y, ширина, высота в точках окна
	calls   *waCalls // запись звонков продажника; nil — не записываем (wacalls_windows.go)
}

// webCmd — команда от страницы Qoldau (web/app.js, window.qoldauWeb).
type webCmd struct {
	Op      string              `json:"op"`
	Pane    string              `json:"pane"`
	Profile string              `json:"profile"`
	Free    bool                `json:"free"`
	GptOne  bool                `json:"gpt_one"` // сотрудник: в ChatGPT только свой чат (gptchat.go)
	Allow   []string            `json:"allow"`
	Tabs    bool                `json:"tabs"`
	URL     string              `json:"url"`
	Phone   string              `json:"phone"` // op "chat": чей чат открыть в WhatsApp
	One     bool                `json:"one"`   // op "show": WhatsApp без списка чатов
	Skin    map[string][3]uint8 `json:"skin"`  // op "show": цвета Qoldau для этого чата
	Dark    bool                `json:"dark"`
	User    int64               `json:"user"` // op "calls": чьи звонки записывать
	JS      json.RawMessage     `json:"js"`   // op "callItems", "callState": записи и что играет — для «Слушать» в чате
	X       float64             `json:"x"`
	Y       float64             `json:"y"`
	W       float64             `json:"w"`
	H       float64             `json:"h"`
}

var (
	webMain     *webHost
	webPrevProc uintptr
	// окно Qoldau сдвинули или вернулись в него: WebView2 нужно знать, где оно (выпадающие списки),
	// а клавиатура должна вернуться в открытый WhatsApp или браузер
	webWndProc = windows.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		r, _, _ := procCallWinProc.Call(webPrevProc, hwnd, msg, wp, lp)
		if h := webMain; h != nil {
			switch msg {
			case 0x0003, 0x0216: // WM_MOVE, WM_MOVING
				h.parentMoved()
			case 0x0006: // WM_ACTIVATE
				if wp&0xFFFF != 0 {
					h.focus()
				}
			}
		}
		return r
	})
)

// newWebHost готовит WhatsApp и браузер для окна Qoldau. Сами движки запускаются, когда их впервые откроют.
func newWebHost(w webview2.WebView, parent uintptr) *webHost {
	h := &webHost{w: w, parent: parent, panes: map[string]*webPane{}}
	webMain = h
	webPrevProc, _, _ = procSetWinLong.Call(parent, ^uintptr(3), webWndProc) // GWLP_WNDPROC
	w.Bind("qoldauWeb", func(c webCmd) { w.Dispatch(func() { h.do(c) }) })
	h.bindCalls()
	return h
}

var profileRe = regexp.MustCompile(`[^a-z0-9_-]`)

// webProfilesDir: где вкладки хранят вход в WhatsApp и Google. Пусто — %LOCALAPPDATA%\Qoldau\Web;
// тестовая сборка пробы (panetest_windows.go) кладёт их в свою папку.
var webProfilesDir string

func (h *webHost) do(c webCmd) {
	switch c.Op {
	case "profile": // кто вошёл в Qoldau и какие сайты ему можно
		p := profileRe.ReplaceAllString(strings.ToLower(c.Profile), "")
		if len(p) > 40 {
			p = p[:40]
		}
		h.free, h.allow, h.tabs = c.Free, c.Allow, c.Tabs
		if p != h.profile || c.GptOne != h.gptOne {
			h.closeAll()
			h.profile = p
		}
		h.gptOne = c.GptOne
	case "start": // запустить заранее (WhatsApp — чтобы видеть новые сообщения в меню)
		h.pane(c.Pane, "")
	case "show":
		if p := h.pane(c.Pane, c.URL); p != nil {
			if skin := waSkinOf(c.Skin); p.name == "wa" && (p.one != c.One || p.skin != skin || p.dark != c.Dark) {
				was := p.one
				p.one, p.skin, p.dark = c.One, skin, c.Dark
				if was != p.one {
					h.waOne(p)
				}
				h.waSkin(p)
			}
			h.cur = p.name
			h.rect = [4]int32{int32(c.X), int32(c.Y), int32(c.W), int32(c.H)}
			h.layout()
		}
	case "chat": // «Лиды»: чат клиента
		h.waChat(c.Phone)
	case "calls": // продажник вошёл (или вышел): записывать его звонки
		h.callsSet(c.User)
	case "callItems", "callState":
		if h.calls != nil && json.Valid(c.JS) {
			if c.Op == "callItems" {
				h.calls.items = string(c.JS)
			} else {
				h.calls.state = string(c.JS)
			}
			h.callsPaint()
		}
	case "hide":
		h.cur = ""
		h.layout()
	case "close": // закрыть вкладку браузера
		if p := h.panes[c.Pane]; p != nil && isWebTab(p.name) {
			h.closePane(p)
			if h.cur == p.name {
				h.cur = ""
			}
			h.layout()
		}
	case "go", "home":
		if p := h.pane(c.Pane, ""); p != nil {
			u := webHomeFor(p.name)
			if c.Op == "go" {
				u = webAddress(c.URL)
			}
			h.navigate(p, u)
		}
	case "back", "fwd", "reload", "stop":
		if p := h.panes[c.Pane]; p != nil && p.wv != nil {
			p.wv.call(map[string]int{"back": wvGoBack, "fwd": wvGoForward, "reload": wvReload, "stop": wvStop}[c.Op])
		}
	}
}

// isWebTab: вкладка «Браузера» — "web" (первая) или "web-<номер>".
func isWebTab(name string) bool { return name == "web" || strings.HasPrefix(name, "web-") }

// webHomeFor: что открыть в новой панели. Новые вкладки браузера начинаются с Google.
func webHomeFor(name string) string {
	if isWebTab(name) {
		if len(name) > 12 {
			return ""
		}
		return webHome["web"]
	}
	return webHome[name]
}

const maxWebTabs = 20 // больше движков браузера в одном окне держать тяжело

// pane: WhatsApp, ChatGPT или вкладка браузера этого сотрудника; если ещё нет — запускаем.
// start — адрес для новой вкладки (вкладки, сохранённые с прошлого раза, открываются там, где были).
func (h *webHost) pane(name, start string) *webPane {
	home := webHomeFor(name)
	if h.profile == "" || home == "" {
		return nil
	}
	if p := h.panes[name]; p != nil {
		return p
	}
	if isWebTab(name) {
		n := 0
		for k := range h.panes {
			if isWebTab(k) {
				n++
			}
		}
		if n >= maxWebTabs {
			return nil
		}
		if start != "" {
			home = webAddress(start)
		}
	}
	p := &webPane{name: name, host: newPaneWindow(h.parent), url: home}
	h.panes[name] = p
	if h.env != nil {
		h.createController(p)
	} else {
		h.startEnv()
	}
	return p
}

func (h *webHost) startEnv() {
	if h.envWait {
		return
	}
	root := webProfilesDir
	if root == "" {
		root = filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau", "Web")
	}
	dir := filepath.Join(root, h.profile)
	os.MkdirAll(dir, 0o700)
	gen := h.gen
	done := newHandler(func(res uintptr, env *comObj) {
		if gen != h.gen {
			return // сотрудник уже сменился
		}
		h.envWait = false
		if int32(res) < 0 || env == nil {
			h.failAll(fmt.Sprintf("Не запустился движок браузера (код %08x). Закройте Qoldau и откройте снова.", uint32(res)))
			return
		}
		env.addRef()
		h.env = env
		for _, p := range h.panes {
			if p.ctl == nil {
				h.createController(p)
			}
		}
	})
	h.envWait = true
	hr, err := webviewloader.CreateCoreWebView2EnvironmentWithOptions(nil, wstr(dir), 0, done.ptr())
	if err != nil || int32(hr) < 0 {
		h.envWait = false
		h.failAll("Не запустился движок браузера: " + fmt.Sprint(err, " ", hr))
	}
}

func (h *webHost) createController(p *webPane) {
	gen := h.gen
	done := newHandler(func(res uintptr, ctl *comObj) {
		if gen != h.gen || p.dead {
			if ctl != nil && int32(res) >= 0 {
				ctl.call(ctlClose)
			}
			return
		}
		if int32(res) < 0 || ctl == nil {
			h.emit(p, map[string]any{"error": fmt.Sprintf("Не открылось (код %08x). Закройте Qoldau и откройте снова.", uint32(res))})
			return
		}
		ctl.addRef()
		p.ctl = ctl
		ctl.call(ctlGetCoreWebView2, uintptr(unsafe.Pointer(&p.wv)))
		if p.wv == nil {
			return
		}
		h.setup(p)
		h.layout()
		if p.name == "gpt" && h.gptOne {
			// сначала прячем список чатов, потом открываем ChatGPT
			u := p.url
			opened := newHandler(func(uintptr, *comObj) {
				if gen == h.gen && !p.dead {
					h.navigate(p, u)
				}
			})
			if int32(p.wv.call(wvAddScriptOnCreated, uintptr(unsafe.Pointer(wstr(gptOneJS))), opened.ptr())) >= 0 {
				return
			}
		}
		if p.name == "wa" {
			// сначала наши части страницы (чат, из которого не выйти; «Слушать» на звонках), потом открываем WhatsApp
			start := func() {
				if gen == h.gen && !p.dead {
					h.navigate(p, p.url)
				}
			}
			calls := func() {
				if h.calls != nil && !p.dead {
					h.waCallsHook(p, start)
				} else {
					start()
				}
			}
			if int32(p.wv.call(wvAddScriptOnCreated, uintptr(unsafe.Pointer(wstr(waOneSrc))), newHandler(func(uintptr, *comObj) { calls() }).ptr())) < 0 {
				calls()
			}
			return
		}
		h.navigate(p, p.url)
	})
	if hr := h.env.call(envCreateController, p.host, done.ptr()); int32(hr) < 0 {
		h.emit(p, map[string]any{"error": fmt.Sprintf("Не открылось (код %08x). Закройте Qoldau и откройте снова.", uint32(hr))})
	}
}

// setup: настройки и события нового движка.
func (h *webHost) setup(p *webPane) {
	var s *comObj
	if p.wv.call(wvGetSettings, uintptr(unsafe.Pointer(&s))) == 0 && s != nil {
		s.call(setPutAreDevToolsEnabled, 0) // F12 не открывает инструменты разработчика
		s.call(setPutAreHostObjectsAllowed, 0)
		s.call(setPutIsWebMessageEnabled, 0)
		if p.name == "wa" {
			waSettings(s)
		}
		s.release()
	}
	var tok int64
	on := func(idx int, fn func(a uintptr, b *comObj)) {
		p.wv.call(idx, newHandler(fn).ptr(), uintptr(unsafe.Pointer(&tok)))
	}
	on(wvAddNavigationStarting, func(_ uintptr, args *comObj) {
		u := args.str(navArgsGetURI)
		switch {
		case waLeave(p, u) && u != p.wv.str(wvGetSource): // «Лиды»: адрес чужого чата; обновить страницу можно (wachat.js)
			args.call(navArgsPutCancel, 1)
		case p.name == "wa" && !waOwn(u):
			// ссылка из чата: открываем в браузере, WhatsApp остаётся на месте
			args.call(navArgsPutCancel, 1)
			h.openInBrowser(u)
		case p.name == "wx" && !wxOwn(u):
			// ссылка из чата WeChat: открываем в браузере, WeChat остаётся на месте
			args.call(navArgsPutCancel, 1)
			h.openInBrowser(u)
		case p.name == "gpt" && !gptOwn(u):
			// ссылка из ответа ChatGPT: открываем в браузере (там действуют правила директора)
			args.call(navArgsPutCancel, 1)
			h.openInBrowser(u)
		case isWebTab(p.name) && !webAllowed(u, h.free, h.allow):
			args.call(navArgsPutCancel, 1)
			h.emit(p, map[string]any{"blocked": siteHost(u)})
		default:
			h.emit(p, map[string]any{"loading": true})
		}
	})
	on(wvAddNewWindowRequested, func(_ uintptr, args *comObj) {
		u := args.str(newWinGetURI)
		var f *comObj
		popup := false
		if args.call(newWinGetFeatures, uintptr(unsafe.Pointer(&f))) == 0 && f != nil {
			popup = f.flag(featHasSize) // маленькое окно входа (например «Войти через Google») — пусть откроется само
			f.release()
		}
		if popup && (webAllowed(u, h.free, h.allow) || p.name == "gpt" && gptOwn(u) || p.name == "wx" && wxOwn(u)) {
			return
		}
		args.call(newWinPutHandled, 1) // новые окна и вкладки — в наш браузер
		if waLeave(p, u) {
			return
		}
		h.openInBrowser(u)
	})
	changed := func(uintptr, *comObj) { h.emit(p, nil) }
	on(wvAddSourceChanged, changed)
	on(wvAddHistoryChanged, changed)
	on(wvAddDocumentTitleChanged, changed)
	on(wvAddNavigationCompleted, func(uintptr, *comObj) {
		h.waOne(p)
		h.waSkin(p)
		h.emit(p, map[string]any{"loading": false})
	})
	if p.name == "wa" {
		h.waPermission(p)
	}
	h.hookDiskFiles(p) // «Диск»: перехват «Скачать» и «Прикрепить файл» — пока только в пробе (webfiles_windows.go)
}

func (h *webHost) navigate(p *webPane, u string) {
	if p.wv == nil {
		p.url = u // откроется, когда движок будет готов
		return
	}
	p.wv.call(wvNavigate, uintptr(unsafe.Pointer(wstr(u))))
}

// openInBrowser: открыть адрес во встроенном браузере и показать его.
// Страница с вкладками (1.9.0) открывает для него новую вкладку сама.
func (h *webHost) openInBrowser(u string) {
	if u == "" || u == "about:blank" {
		return
	}
	if h.tabs {
		h.eval(map[string]any{"newtab": u})
		return
	}
	if p := h.pane("web", ""); p != nil {
		h.navigate(p, u)
		h.eval(map[string]any{"open": "web"})
	}
}

// layout показывает нужную панель на её месте и прячет остальные.
func (h *webHost) layout() {
	for name, p := range h.panes {
		if name == h.cur && p.ctl != nil && h.rect[2] > 0 && h.rect[3] > 0 {
			r := h.rect
			procSetWinPos.Call(p.host, 0, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]), uintptr(r[3]), 0x0040|0x0010) // HWND_TOP, SWP_SHOWWINDOW|SWP_NOACTIVATE
			b := [4]int32{0, 0, r[2], r[3]}
			p.ctl.call(ctlPutBounds, uintptr(unsafe.Pointer(&b)))
			p.ctl.call(ctlPutIsVisible, 1)
			p.ctl.call(ctlNotifyParentMoved)
			if h.shown != name {
				h.shown = name
				p.ctl.call(ctlMoveFocus, 0) // печатать можно сразу
			}
		} else {
			procShowWin.Call(p.host, 0) // SW_HIDE
			if p.ctl != nil {
				p.ctl.call(ctlPutIsVisible, 0)
			}
			if h.shown == name {
				h.shown = ""
			}
		}
	}
}

func (h *webHost) focus() {
	if p := h.panes[h.cur]; p != nil && p.ctl != nil && h.shown == p.name {
		p.ctl.call(ctlMoveFocus, 0)
	}
}

func (h *webHost) parentMoved() {
	for _, p := range h.panes {
		if p.ctl != nil {
			p.ctl.call(ctlNotifyParentMoved)
		}
	}
}

// closeAll: сотрудник вышел из Qoldau или вошёл другой — закрываем его WhatsApp и браузер.
func (h *webHost) closeAll() {
	h.callsStop(0)
	h.gen++
	for _, p := range h.panes {
		h.closePane(p)
	}
	h.panes = map[string]*webPane{}
	if h.env != nil {
		h.env.release()
		h.env = nil
	}
	h.envWait, h.cur, h.shown = false, "", ""
}

var waUnreadRe = regexp.MustCompile(`^\((\d+)\)`)

// wxUnreadRe: WeChat пишет число новых сообщений в заголовке в скобках, например «Weixin (3)».
var wxUnreadRe = regexp.MustCompile(`\((\d+)\)`)

// emit сообщает странице Qoldau, что в панели: адрес, заголовок, можно ли назад, новые сообщения WhatsApp.
func (h *webHost) emit(p *webPane, extra map[string]any) {
	ev := map[string]any{"pane": p.name}
	if p.wv != nil && !p.dead {
		title := p.wv.str(wvGetDocumentTitle)
		ev["url"], ev["title"] = p.wv.str(wvGetSource), title
		ev["back"], ev["fwd"] = p.wv.flag(wvGetCanGoBack), p.wv.flag(wvGetCanGoForward)
		if p.name == "wa" || p.name == "wx" {
			re := waUnreadRe
			if p.name == "wx" {
				re = wxUnreadRe
			}
			n := 0
			if m := re.FindStringSubmatch(title); m != nil {
				n, _ = strconv.Atoi(m[1])
			}
			ev["unread"] = n
		}
	}
	for k, v := range extra {
		ev[k] = v
	}
	h.eval(ev)
}

func (h *webHost) failAll(msg string) {
	for _, p := range h.panes {
		h.emit(p, map[string]any{"error": msg})
	}
}

func (h *webHost) eval(ev map[string]any) {
	b, _ := json.Marshal(ev)
	js := "window.qoldauWebEvent && window.qoldauWebEvent(" + string(b) + ")"
	h.w.Dispatch(func() { h.w.Eval(js) })
}

// closePane закрывает один движок (вкладку браузера) и его окно-подложку.
func (h *webHost) closePane(p *webPane) {
	p.dead = true
	if p.ctl != nil {
		p.ctl.call(ctlClose)
		p.ctl.release()
		p.ctl = nil
	}
	if p.wv8 != nil {
		p.wv8.release()
		p.wv8 = nil
	}
	if p.wv != nil {
		p.wv.release()
		p.wv = nil
	}
	procDestroyWin.Call(p.host)
	delete(h.panes, p.name)
	if h.shown == p.name {
		h.shown = ""
	}
}
