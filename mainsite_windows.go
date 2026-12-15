//go:build windows

package main

// Окно Qoldau открывает только страницы своего сервера (правила — mainsite.go).
//
// Библиотека go-webview2 не даёт событий переходов и не говорит функции окна, какая страница её
// вызвала. Поэтому, как и для WhatsApp и браузера (webpane_windows.go), здесь прямые вызовы WebView2:
//   - NavigationStarting: переход окна на чужой адрес отменяется, сайт открывается в обычном браузере;
//   - NewWindowRequested: новое окно с чужим сайтом — тоже в обычный браузер;
//   - каждая функция окна (Bind) сначала смотрит адрес страницы в окне (Source).
// Если до движка окна добраться не вышло, функции окна закрыты совсем.

import (
	"reflect"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// guardedView — окно, у которого каждая функция для страницы (Bind) сначала спрашивает ok().
type guardedView struct {
	webview2.WebView
	ok func() bool
}

func (g guardedView) Bind(name string, f any) error {
	return g.WebView.Bind(name, guardFunc(f, g.ok))
}

// mainChromium: движок окна go-webview2. Библиотека прячет его в поле browser, достаём через reflect.
// Версия библиотеки закреплена в go.mod; если поле пропадёт, будет nil, и функции окна закроются.
func mainChromium(w webview2.WebView) *edge.Chromium {
	v := reflect.ValueOf(w)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return nil
	}
	f := v.Elem().FieldByName("browser")
	if !f.IsValid() || !f.CanAddr() {
		return nil
	}
	c, _ := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface().(*edge.Chromium)
	return c
}

// guardMainWindow подключает правила к окну и отдаёт окно, через которое страницам даются функции.
// outside открывает чужой сайт вне окна.
func guardMainWindow(w webview2.WebView, site *mainSite, outside func(string)) webview2.WebView {
	wv := hookMainWindow(w, site, outside)
	if wv == nil {
		warn("Не включилась защита окна Qoldau, поэтому функции компьютера в окне выключены " +
			"(WhatsApp, браузер, блокировка компьютера, снимок для «Ошибки»).\n\nСообщите разработчику программы.")
	}
	return guardedView{WebView: w, ok: func() bool {
		return wv != nil && site.callAllowed(wv.str(wvGetSource))
	}}
}

// hookMainWindow: события переходов главного окна. Возвращает движок окна (ICoreWebView2) или nil.
func hookMainWindow(w webview2.WebView, site *mainSite, outside func(string)) *comObj {
	c := mainChromium(w)
	if c == nil {
		return nil
	}
	ctl := c.GetController()
	if ctl == nil {
		return nil
	}
	var wv *comObj
	(*comObj)(unsafe.Pointer(ctl)).call(ctlGetCoreWebView2, uintptr(unsafe.Pointer(&wv)))
	if wv == nil {
		return nil
	}
	on := func(idx int, fn func(a uintptr, b *comObj)) bool {
		var tok int64
		return int32(wv.call(idx, newHandler(fn).ptr(), uintptr(unsafe.Pointer(&tok)))) >= 0
	}
	ok := on(wvAddNavigationStarting, func(_ uintptr, args *comObj) {
		args.call(navArgsPutCancel, 1) // сначала «нельзя»: если ниже что-то сломается, чужое не откроется
		u := args.str(navArgsGetURI)
		switch site.navigation(u) {
		case navAllow:
			args.call(navArgsPutCancel, 0)
		case navOutside:
			outside(u)
		}
	}) && on(wvAddNewWindowRequested, func(_ uintptr, args *comObj) {
		args.call(newWinPutHandled, 1) // «окно не нужно»: window.open получит null
		u := args.str(newWinGetURI)
		switch site.newWindow(u) {
		case navAllow:
			args.call(newWinPutHandled, 0) // как раньше: окно откроет сам WebView2
		case navOutside:
			outside(u)
		}
	}) && on(wvAddSourceChanged, func(uintptr, *comObj) {
		site.shown(wv.str(wvGetSource))
	})
	if !ok {
		return nil
	}
	return wv
}

// openSystemBrowser открывает сайт в браузере Windows (Edge, Chrome — какой выбран по умолчанию).
// Только http и https: другие виды адресов Windows может открыть программой, а не браузером.
func openSystemBrowser(u string) {
	if siteOrigin(u) == "" {
		return
	}
	windows.ShellExecute(0, wstr("open"), wstr(u), nil, nil, windows.SW_SHOWNORMAL)
}
