package main

// Правила для браузера, WhatsApp и ChatGPT внутри окна Qoldau (webpane_windows.go): какие сайты можно
// открывать сотрудникам. Список разрешённых сайтов директор задаёт в настройках (web_allow);
// пустой список — можно все сайты. На директора правила не действуют.

import (
	"net/url"
	"strings"
)

// webAlwaysOpen: без них не работают WhatsApp, поиск Google и вход в общий аккаунт Google.
var webAlwaysOpen = []string{"whatsapp.com", "whatsapp.net", "google.com", "google.kz", "gstatic.com", "googleusercontent.com", "accounts.youtube.com"}

// webAlwaysClosed: настройки общего аккаунта Google (пароль, телефон, выгрузка всех данных) — только директору.
var webAlwaysClosed = []string{"myaccount.google.com", "passwords.google.com", "takeout.google.com", "admin.google.com"}

// waSites: что открывается прямо во вкладке WhatsApp; остальные ссылки из чатов идут в браузер.
var waSites = []string{"whatsapp.com", "whatsapp.net"}

// waOwn: адрес самого WhatsApp (остальное из вкладки WhatsApp открывается в браузере).
func waOwn(raw string) bool {
	l := strings.ToLower(raw)
	return hostIn(siteHost(raw), waSites) || l == "about:blank" || strings.HasPrefix(l, "blob:https://web.whatsapp.com/")
}

// gptSites: что открывается прямо во вкладке ChatGPT: сам ChatGPT и страницы входа в аккаунт
// (Google, Microsoft, Apple). Остальные ссылки из ответов ChatGPT идут во встроенный браузер.
var gptSites = []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com", "accounts.google.com", "login.live.com", "login.microsoftonline.com", "appleid.apple.com"}

// gptOwn: адрес самого ChatGPT или входа в него.
func gptOwn(raw string) bool {
	l := strings.ToLower(raw)
	return hostIn(siteHost(raw), gptSites) || l == "about:blank" || strings.HasPrefix(l, "blob:https://chatgpt.com/")
}

// hostIn: сайт из списка или его поддомен (mail.google.com входит в google.com).
func hostIn(host string, list []string) bool {
	for _, d := range list {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// siteHost: имя сайта из адреса, маленькими буквами; "" — не сайт (file:, about: и т.п.).
func siteHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

// webAllowed: можно ли открыть адрес. free — директор, ему можно всё.
func webAllowed(raw string, free bool, allow []string) bool {
	if free {
		return true
	}
	l := strings.ToLower(raw)
	if l == "about:blank" || strings.HasPrefix(l, "blob:") {
		return true // пустая страница и файлы, которые показывает сам сайт (фото в WhatsApp)
	}
	h := siteHost(raw)
	if h == "" || hostIn(h, webAlwaysClosed) {
		return false // файлы компьютера (file:) и настройки общего аккаунта Google закрыты
	}
	return len(allow) == 0 || hostIn(h, webAlwaysOpen) || hostIn(h, allow)
}

// webAddress: что сотрудник набрал в строке адреса → адрес страницы. Не похоже на адрес — ищем в Google.
func webAddress(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return webHome["web"]
	}
	l := strings.ToLower(s)
	if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
		return s
	}
	if !strings.ContainsAny(s, " \t") && strings.Contains(strings.Trim(s, "."), ".") {
		return "https://" + s
	}
	return "https://www.google.com/search?q=" + url.QueryEscape(s)
}

var webHome = map[string]string{"wa": "https://web.whatsapp.com/", "gpt": "https://chatgpt.com/", "web": "https://www.google.com/"}

// normSites: «сайты по одному в строке» (можно через запятую, с http:// и www.) → список имён сайтов.
// bad — то, что на сайт не похоже (например, написано кириллицей).
func normSites(text string) (list, bad []string) {
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == ' ' || r == '\t'
	}) {
		raw := f
		if i := strings.Index(f, "://"); i >= 0 {
			f = f[i+3:]
		}
		if i := strings.IndexAny(f, "/?#"); i >= 0 {
			f = f[:i]
		}
		if i := strings.LastIndex(f, ":"); i >= 0 {
			f = f[:i] // порт
		}
		f = strings.TrimPrefix(strings.TrimPrefix(strings.Trim(f, "."), "*."), "www.")
		if !validSite(f) {
			bad = append(bad, raw)
			continue
		}
		if !seen[f] {
			seen[f] = true
			list = append(list, f)
		}
	}
	return list, bad
}

func validSite(s string) bool {
	if len(s) < 3 || len(s) > 253 || !strings.Contains(s, ".") || strings.Contains(s, "..") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

// webAllowList: разрешённые сайты из настроек директора.
func webAllowList() []string {
	l, _ := normSites(setting("web_allow"))
	if l == nil {
		l = []string{}
	}
	return l
}
