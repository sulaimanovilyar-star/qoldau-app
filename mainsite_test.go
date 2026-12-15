package main

import (
	"errors"
	"testing"
)

const testServer = "http://192.168.0.96:8080"

func TestSameSite(t *testing.T) {
	for _, c := range []struct {
		u, server string
		want      bool
	}{
		{"http://192.168.0.96:8080/", testServer, true},
		{"http://192.168.0.96:8080/api/state?x=1#top", testServer, true},
		{"HTTP://192.168.0.96:8080/", testServer, true},
		{"http://LocalHost:8080/", "http://localhost:8080", true},
		{"http://srv/", "http://srv:80", true},
		{"https://srv/", "https://srv:443/", true},
		{"http://[::1]:8080/", "http://[::1]:8080", true},
		{"blob:http://192.168.0.96:8080/0b1c-4d", testServer, true}, // файл, собранный самой страницей Qoldau

		{"http://192.168.0.96:8081/", testServer, false},  // другой порт — другая программа
		{"https://192.168.0.96:8080/", testServer, false}, // другая схема
		{"http://192.168.0.97:8080/", testServer, false},  // другой компьютер
		{"http://192.168.0.96.evil.example:8080/", testServer, false},
		{"http://192.168.0.96:8080.evil.example/", testServer, false},
		{"http://192.168.0.96:8080@evil.example/", testServer, false},
		{"http://user@192.168.0.96:8080/", testServer, false}, // Qoldau так не пишет: на всякий случай чужой
		{"blob:https://evil.example/0b1c", testServer, false},
		{"//192.168.0.96:8080/", testServer, false},
		{"file:///C:/Windows/win.ini", testServer, false},
		{"javascript:alert(1)", testServer, false},
		{"about:blank", testServer, false},
		{"data:text/html,hi", testServer, false},
		{"", testServer, false},
		{"http://192.168.0.96:8080/", "", false}, // сервер ещё не найден: своих страниц нет
		{"", "", false},
	} {
		if got := sameSite(c.u, c.server); got != c.want {
			t.Errorf("sameSite(%q, %q) = %v, нужно %v", c.u, c.server, got, c.want)
		}
	}
}

func TestMainNav(t *testing.T) {
	for _, c := range []struct {
		u       string
		ownHTML bool
		want    navVerdict
	}{
		{"http://192.168.0.96:8080/", false, navAllow},
		{"http://192.168.0.96:8080/api/docs/5?dl=1", false, navAllow},
		{"blob:http://192.168.0.96:8080/0b1c", false, navAllow},
		{"https://evil.example/", false, navOutside},
		{"http://192.168.0.97:8080/", false, navOutside},
		{"HTTPS://wa.me/77001112233", false, navOutside},
		{"file:///C:/Windows/win.ini", false, navBlock},
		{"javascript:alert(1)", false, navBlock},
		{"mailto:a@b.example", false, navBlock},
		{"ms-settings:", false, navBlock},
		{"blob:https://evil.example/0b1c", false, navBlock},
		{"", false, navBlock},
		// своя страница «Нет связи» (SetHtml): только когда окно само её открывает
		{"about:blank", false, navBlock},
		{"data:text/html;charset=utf-8;base64,PGI+", false, navBlock},
		{"about:blank", true, navAllow},
		{"data:text/html;charset=utf-8;base64,PGI+", true, navAllow},
		{"", true, navAllow},
		{"https://evil.example/", true, navOutside},
	} {
		if got := mainNav(c.u, testServer, c.ownHTML); got != c.want {
			t.Errorf("mainNav(%q, ownHTML=%v) = %v, нужно %v", c.u, c.ownHTML, got, c.want)
		}
	}
	if got := mainNav(testServer+"/", "", false); got != navOutside {
		t.Errorf("сервер не найден, а окно открывает его адрес: %v, нужно navOutside", got)
	}
}

func TestMainNewWindow(t *testing.T) {
	for _, c := range []struct {
		u    string
		want navVerdict
	}{
		{"http://192.168.0.96:8080/api/docs/5", navAllow}, // как раньше: своё окно WebView2
		{"about:blank", navAllow},                         // окно для печати, его пишет сама страница
		{"", navAllow},
		{"https://evil.example/", navOutside},
		{"http://192.168.0.97:8080/", navOutside},
		{"file:///C:/Windows/win.ini", navBlock},
		{"javascript:alert(1)", navBlock},
		{"data:text/html,hi", navBlock},
		{"blob:https://evil.example/0b1c", navBlock},
	} {
		if got := mainNewWindow(c.u, testServer); got != c.want {
			t.Errorf("mainNewWindow(%q) = %v, нужно %v", c.u, got, c.want)
		}
	}
}

func TestMainSiteServerChange(t *testing.T) {
	var m mainSite
	if m.navigation(testServer+"/") != navOutside {
		t.Fatal("до первого поиска сервера своих страниц нет")
	}
	m.setServer(testServer)
	if m.navigation(testServer+"/") != navAllow {
		t.Fatal("страница найденного сервера должна открываться")
	}
	m.setServer("") // сервер не ответил: прежний адрес остаётся
	if m.navigation(testServer+"/") != navAllow {
		t.Fatal("пустой ответ поиска не должен забывать сервер")
	}
	m.setServer("http://192.168.0.50:8080")
	if m.navigation(testServer+"/") != navOutside {
		t.Fatal("старый адрес сервера после смены — уже чужой")
	}
	if m.navigation("http://192.168.0.50:8080/") != navAllow {
		t.Fatal("новый адрес сервера должен открываться")
	}
}

func TestMainSiteOwnPage(t *testing.T) {
	var m mainSite
	m.setServer(testServer)
	if m.navigation("about:blank") != navBlock {
		t.Fatal("about:blank без SetHtml окна должен быть закрыт")
	}
	m.openingOwnHTML()
	if m.navigation("data:text/html;charset=utf-8;base64,PGI+") != navAllow {
		t.Fatal("своя страница «Нет связи» должна открыться")
	}
	if m.navigation("about:blank") != navAllow {
		t.Fatal("пока в окне страница «Нет связи», WebView2 может звать её и about:blank")
	}
	if !m.callAllowed("about:blank") || !m.callAllowed("data:text/html;base64,PGI+") {
		t.Fatal("страница «Нет связи» ищет сервер и выключает компьютер: ей функции окна нужны")
	}
	if m.navigation(testServer+"/") != navAllow {
		t.Fatal("со страницы «Нет связи» окно переходит на сервер")
	}
	if !m.callAllowed("about:blank") {
		t.Fatal("переход на сервер мог не случиться (сервер замолчал): страница «Нет связи» должна работать дальше")
	}
	m.shown(testServer + "/") // в окне уже страница сервера
	if m.navigation("about:blank") != navBlock {
		t.Fatal("после страницы сервера пустая страница в окне уже не своя")
	}
	if m.callAllowed("about:blank") || m.callAllowed("data:text/html,hi") {
		t.Fatal("после страницы сервера пустой странице функции окна не положены")
	}
}

func TestMainSiteServerPageEndsOwnMode(t *testing.T) {
	var m mainSite
	m.setServer(testServer)
	m.openingOwnHTML()
	if !m.callAllowed(testServer + "/") {
		t.Fatal("страница сервера должна пользоваться функциями окна")
	}
	if m.callAllowed("about:blank") {
		t.Fatal("страница сервера уже в окне: о странице «Нет связи» можно забыть")
	}
}

func TestMainSiteShownIgnoresOthers(t *testing.T) {
	var m mainSite
	m.setServer(testServer)
	m.openingOwnHTML()
	m.shown("https://evil.example/")
	m.shown("")
	if !m.callAllowed("about:blank") {
		t.Fatal("только страница сервера заканчивает режим страницы «Нет связи»")
	}
}

func TestMainSiteCallAllowed(t *testing.T) {
	var m mainSite
	if m.callAllowed(testServer + "/") {
		t.Fatal("сервер ещё не найден: функции окна закрыты")
	}
	m.setServer(testServer)
	for _, c := range []struct {
		src  string
		want bool
	}{
		{testServer + "/", true},
		{testServer + "/#/students/5", true},
		{"https://evil.example/", false},
		{"http://192.168.0.97:8080/", false},
		{"about:blank", false},
		{"data:text/html,hi", false},
		{"", false},
	} {
		if got := m.callAllowed(c.src); got != c.want {
			t.Errorf("callAllowed(%q) = %v, нужно %v", c.src, got, c.want)
		}
	}
}

type pcState struct{ Locked bool }

func TestGuardFunc(t *testing.T) {
	open := false
	ok := func() bool { return open }
	called := 0

	str := guardFunc(func(s string) string { called++; return "ok:" + s }, ok).(func(string) string)
	if got := str("x"); got != "" || called != 0 {
		t.Fatalf("закрыто: ответ %q, вызовов %d; нужно пусто и 0", got, called)
	}
	open = true // проверка при каждом вызове, а не один раз при Bind
	if got := str("x"); got != "ok:x" || called != 1 {
		t.Fatalf("открыто: ответ %q, вызовов %d", got, called)
	}

	open = false
	st := guardFunc(func() pcState { called++; return pcState{Locked: true} }, ok).(func() pcState)
	if got := st(); got.Locked || called != 1 {
		t.Fatalf("закрыто: %+v, вызовов %d", got, called)
	}

	act := guardFunc(func(on bool) { called++ }, ok).(func(bool))
	act(true)
	if called != 1 {
		t.Fatal("закрыто: функция без ответа не должна выполняться")
	}

	withErr := guardFunc(func() (int, error) { called++; return 7, nil }, ok).(func() (int, error))
	if n, err := withErr(); n != 0 || err == nil || called != 1 {
		t.Fatalf("закрыто: (%d, %v), вызовов %d; нужна ошибка", n, err, called)
	}
	onlyErr := guardFunc(func() error { called++; return nil }, ok).(func() error)
	if err := onlyErr(); !errors.Is(err, errNotOwnPage) || called != 1 {
		t.Fatalf("закрыто: %v, вызовов %d; нужна errNotOwnPage", err, called)
	}

	open = true
	sum := guardFunc(func(a int, b ...int) int {
		for _, x := range b {
			a += x
		}
		return a
	}, ok).(func(int, ...int) int)
	if got := sum(1, 2, 3); got != 6 {
		t.Fatalf("функция с переменным числом аргументов: %d, нужно 6", got)
	}

	if got := guardFunc("не функция", ok); got != "не функция" {
		t.Fatalf("не функцию не трогаем: %v", got)
	}
}
