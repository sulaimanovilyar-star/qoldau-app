package main

// Окно Qoldau открывает только страницы своего сервера.
//
// У окна есть функции компьютера (window.qoldau…: снимок окна, блокировка компьютера, выключение
// компьютера «Сотрудника», встроенный браузер и его правила, обновление окна). Вызвать их может любая
// страница, открытая в окне. Поэтому окно открывает только страницы сервера Qoldau (адрес даёт поиск
// сервера, он может смениться) и свою страницу «Нет связи», а другие сайты открывает в обычном
// браузере. И каждая функция окна перед работой ещё раз смотрит, чья страница сейчас в окне.
// Подключение к окну — mainsite_windows.go.

import (
	"errors"
	"net"
	"net/url"
	"reflect"
	"strings"
	"sync"
)

type navVerdict int

const (
	navAllow   navVerdict = iota // своя страница: открыть в окне
	navOutside                   // другой сайт: не в окне, а в обычном браузере
	navBlock                     // не сайт (файл, javascript: и т.п.): не открывать
)

func (v navVerdict) String() string {
	switch v {
	case navAllow:
		return "navAllow"
	case navOutside:
		return "navOutside"
	}
	return "navBlock"
}

// siteOrigin: «схема://хост:порт» адреса http или https, иначе "".
// Адрес с именем перед хостом (http://имя@хост) Qoldau не пишет: такой считаем чужим.
func siteOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil {
		return ""
	}
	port := u.Port()
	switch strings.ToLower(u.Scheme) {
	case "http":
		if port == "" {
			port = "80"
		}
	case "https":
		if port == "" {
			port = "443"
		}
	default:
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + net.JoinHostPort(host, port)
}

// sameSite: адрес u — страница сервера server (та же схема, хост и порт).
// blob: — файл, собранный страницей; он того сайта, что указан после «blob:».
func sameSite(u, server string) bool {
	s := siteOrigin(server)
	if s == "" {
		return false
	}
	if len(u) > 5 && strings.EqualFold(u[:5], "blob:") {
		u = u[5:]
	}
	return siteOrigin(u) == s
}

// ownHTMLAddr: так WebView2 называет страницу, которую окно дало само (SetHtml): about:blank или data:.
func ownHTMLAddr(u string) bool {
	l := strings.ToLower(u)
	return l == "" || l == "about:blank" || strings.HasPrefix(l, "about:blank#") ||
		strings.HasPrefix(l, "about:blank?") || strings.HasPrefix(l, "data:")
}

// mainNav: открывать ли адрес u в окне. ownHTML — в окне своя страница «Нет связи».
func mainNav(u, server string, ownHTML bool) navVerdict {
	switch {
	case sameSite(u, server):
		return navAllow
	case ownHTML && ownHTMLAddr(u):
		return navAllow
	case siteOrigin(u) != "":
		return navOutside
	}
	return navBlock
}

// mainNewWindow: страница просит новое окно (window.open, ссылка в новой вкладке).
// Своё и пустое окно (например, для печати) WebView2 открывает, как раньше; другие сайты — в обычном браузере.
func mainNewWindow(u, server string) navVerdict {
	switch {
	case sameSite(u, server), u == "", strings.EqualFold(u, "about:blank"):
		return navAllow
	case siteOrigin(u) != "":
		return navOutside
	}
	return navBlock
}

// mainSite: что сейчас можно окну. Поиск сервера идёт и не в потоке окна (обновление окна), отсюда замок.
type mainSite struct {
	mu      sync.Mutex
	server  string // адрес сервера: последний, что нашёл поиск
	ownHTML bool   // в окне своя страница «Нет связи»: до первой страницы сервера
}

// setServer: поиск нашёл сервер. Пустой ответ (сервер молчит) прежний адрес не стирает.
func (m *mainSite) setServer(u string) {
	if siteOrigin(u) == "" {
		return
	}
	m.mu.Lock()
	m.server = u
	m.mu.Unlock()
}

// openingOwnHTML: окно сейчас откроет свою страницу «Нет связи».
func (m *mainSite) openingOwnHTML() {
	m.mu.Lock()
	m.ownHTML = true
	m.mu.Unlock()
}

// shown: в окне открылась страница src. Страница сервера заканчивает режим страницы «Нет связи».
func (m *mainSite) shown(src string) {
	m.mu.Lock()
	if m.ownHTML && sameSite(src, m.server) {
		m.ownHTML = false
	}
	m.mu.Unlock()
}

// navigation: окно собирается открыть u.
func (m *mainSite) navigation(u string) navVerdict {
	m.mu.Lock()
	defer m.mu.Unlock()
	return mainNav(u, m.server, m.ownHTML)
}

// newWindow: страница просит новое окно с адресом u.
func (m *mainSite) newWindow(u string) navVerdict {
	m.mu.Lock()
	defer m.mu.Unlock()
	return mainNewWindow(u, m.server)
}

// callAllowed: можно ли странице src (она сейчас в окне) пользоваться функциями окна.
func (m *mainSite) callAllowed(src string) bool {
	m.shown(src)
	m.mu.Lock()
	defer m.mu.Unlock()
	return sameSite(src, m.server) || m.ownHTML && ownHTMLAddr(src)
}

var errNotOwnPage = errors.New("функции окна Qoldau доступны только страницам сервера Qoldau")

// guardFunc оборачивает функцию окна: если ok() говорит «нельзя», функция не выполняется
// и отвечает пустым значением (или ошибкой, если она умеет её вернуть).
// Вид функции тот же: go-webview2 разбирает её через reflect.
func guardFunc(f any, ok func() bool) any {
	v := reflect.ValueOf(f)
	if v.Kind() != reflect.Func {
		return f
	}
	t := v.Type()
	errType := reflect.TypeOf((*error)(nil)).Elem()
	return reflect.MakeFunc(t, func(args []reflect.Value) []reflect.Value {
		if !ok() {
			out := make([]reflect.Value, t.NumOut())
			for i := range out {
				out[i] = reflect.Zero(t.Out(i))
			}
			if n := len(out); n > 0 && t.Out(n-1) == errType {
				out[n-1] = reflect.ValueOf(&errNotOwnPage).Elem()
			}
			return out
		}
		if t.IsVariadic() {
			return v.CallSlice(args)
		}
		return v.Call(args)
	}).Interface()
}
