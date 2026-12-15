package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestWebAllowed(t *testing.T) {
	allow := []string{"cucas.cn", "visa.kz"}
	cases := []struct {
		url         string
		free, open  bool
		openNoAllow bool // при пустом списке (все сайты)
	}{
		{"https://www.cucas.cn/apply?x=1", false, true, true},
		{"https://cucas.cn/", false, true, true},
		{"https://evilcucas.cn/", false, false, true},
		{"https://visa.kz.evil.com/", false, false, true},
		{"https://web.whatsapp.com/", false, true, true},
		{"https://mail.google.com/mail/u/0/", false, true, true},
		{"https://accounts.google.com/signin", false, true, true},
		{"https://myaccount.google.com/security", false, false, false},
		{"https://myaccount.google.com/security", true, true, true},
		{"https://takeout.google.com/", false, false, false},
		{"https://mail.ru/", false, false, true},
		{"https://mail.ru/", true, true, true},
		{"file:///C:/Users/", false, false, false},
		{"file:///C:/Users/", true, true, true},
		{"about:blank", false, true, true},
		{"blob:https://web.whatsapp.com/1234", false, true, true},
		{"ftp://cucas.cn/", false, false, false},
	}
	for _, c := range cases {
		if got := webAllowed(c.url, c.free, allow); got != c.open {
			t.Errorf("со списком %s (директор %v): %v, ждали %v", c.url, c.free, got, c.open)
		}
		if got := webAllowed(c.url, c.free, nil); got != c.openNoAllow {
			t.Errorf("без списка %s (директор %v): %v, ждали %v", c.url, c.free, got, c.openNoAllow)
		}
	}
}

func TestWaOwn(t *testing.T) {
	for u, want := range map[string]bool{
		"https://web.whatsapp.com/":                 true,
		"https://static.whatsapp.net/x.js":          true,
		"blob:https://web.whatsapp.com/abc":         true,
		"about:blank":                               true,
		"https://cucas.cn/":                         false,
		"https://web.whatsapp.com.evil.com/":        false,
		"https://www.google.com/url?q=whatsapp.com": false,
	} {
		if waOwn(u) != want {
			t.Errorf("%s: ждали %v", u, want)
		}
	}
}

func TestWxOwn(t *testing.T) {
	for u, want := range map[string]bool{
		"https://web.wechat.com/":                 true,
		"https://wx2.qq.com/?lang=ru":             true,
		"https://login.weixin.qq.com/qrcode/abc":  true,
		"https://mmbiz.qpic.cn/x.jpg":             true,
		"blob:https://wx2.qq.com/abc":             true,
		"about:blank":                             true,
		"https://www.qq.com/":                     false,
		"https://cucas.cn/":                       false,
		"https://web.wechat.com.evil.com/":        false,
		"blob:https://evil.com/abc":               false,
		"https://www.google.com/url?q=wechat.com": false,
	} {
		if wxOwn(u) != want {
			t.Errorf("%s: ждали %v", u, want)
		}
	}
	if webHomeOK := webHome["wx"]; !wxOwn(webHomeOK) {
		t.Errorf("стартовая страница WeChat %q не открывается во вкладке WeChat", webHomeOK)
	}
}

func TestGptOwn(t *testing.T) {
	for u, want := range map[string]bool{
		"https://chatgpt.com/":                      true,
		"https://chatgpt.com/c/123":                 true,
		"https://auth.openai.com/log-in":            true,
		"https://cdn.oaistatic.com/x.js":            true,
		"https://accounts.google.com/o/oauth2/auth": true,
		"blob:https://chatgpt.com/abc":              true,
		"about:blank":                               true,
		"https://cucas.cn/":                         false,
		"https://chatgpt.com.evil.com/":             false,
		"https://mail.google.com/":                  false,
		"https://www.google.com/url?q=chatgpt.com":  false,
		"file:///C:/Qoldau/data/qoldau.db":          false,
	} {
		if gptOwn(u) != want {
			t.Errorf("%s: ждали %v", u, want)
		}
	}
}

func TestWebAddress(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "https://www.google.com/",
		"cucas.cn":              "https://cucas.cn",
		"  https://visa.kz/a  ": "https://visa.kz/a",
		"HTTP://Example.com":    "HTTP://Example.com",
		"виза в китай":          "https://www.google.com/search?q=%D0%B2%D0%B8%D0%B7%D0%B0+%D0%B2+%D0%BA%D0%B8%D1%82%D0%B0%D0%B9",
		"пекинский университет": "https://www.google.com/search?q=" + "%D0%BF%D0%B5%D0%BA%D0%B8%D0%BD%D1%81%D0%BA%D0%B8%D0%B9+%D1%83%D0%BD%D0%B8%D0%B2%D0%B5%D1%80%D1%81%D0%B8%D1%82%D0%B5%D1%82",
		"hsk": "https://www.google.com/search?q=hsk",
	} {
		if got := webAddress(in); got != want {
			t.Errorf("%q → %q, ждали %q", in, got, want)
		}
	}
}

func TestNormSites(t *testing.T) {
	list, bad := normSites("https://www.Cucas.cn/apply\nvisa.kz, *.edu.cn ; cucas.cn\r\n\nlocalhost:8080 сайт.кз")
	if want := []string{"cucas.cn", "visa.kz", "edu.cn"}; !reflect.DeepEqual(list, want) {
		t.Fatalf("список %v, ждали %v", list, want)
	}
	if want := []string{"localhost:8080", "сайт.кз"}; !reflect.DeepEqual(bad, want) {
		t.Fatalf("непонятые %v, ждали %v", bad, want)
	}
}

// Директор задаёт разрешённые сайты в настройках, программа сотрудника получает их в /api/meta.
func TestWebAllowSetting(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Ерлан", "password": "Dir-test-2026x"})
	if m := dir.ok("GET", "/api/meta", nil); len(m["web"].(map[string]any)["allow"].([]any)) != 0 {
		t.Fatal("по умолчанию список должен быть пустым (все сайты)")
	}
	if msg := dir.no("POST", "/api/settings", map[string]string{"web_allow": "cucas.cn\nсайт.кз"}); !strings.Contains(msg, "сайт.кз") {
		t.Fatalf("ждали ошибку про сайт.кз, получили %q", msg)
	}
	dir.ok("POST", "/api/settings", map[string]string{"web_allow": "https://www.Cucas.cn/apply, visa.kz"})
	if s := dir.ok("GET", "/api/settings", nil)["settings"].(map[string]any)["web_allow"]; s != "cucas.cn\nvisa.kz" {
		t.Fatalf("сохранилось %q", s)
	}
	got := dir.ok("GET", "/api/meta", nil)["web"].(map[string]any)["allow"]
	if !reflect.DeepEqual(got, []any{"cucas.cn", "visa.kz"}) {
		t.Fatalf("в meta %v", got)
	}
}
