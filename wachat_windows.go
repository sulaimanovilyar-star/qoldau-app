//go:build windows

package main

// «Лиды» продажника: чат нужного клиента в той же вкладке WhatsApp, что и в меню (вход один, второй раз QR-код не нужен).
//   - op "chat": открыть чат по номеру. Сначала просим саму страницу — так быстро, без перезагрузки; если она ссылку
//     не поняла, открываем официальный адрес web.whatsapp.com/send?phone=… (загрузка заново, несколько секунд);
//   - one: рядом уже есть наш список клиентов, поэтому список чатов самого WhatsApp прячем и оставляем один чат, из которого
//     не выйти (wachat.js). В пункте меню «WhatsApp» всё видно как обычно.

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const wvExecuteScript = 29

var waPhoneRe = regexp.MustCompile(`^[0-9]{10,15}$`)

func waChatURL(phone string) string { return webHome["wa"] + "send?phone=" + phone }

// waOneSrc: наша часть страницы WhatsApp — открыть чат клиента и не выпускать из него. Ставится при каждой загрузке раньше
// самой страницы; перед командами вставляем ещё раз — второй раз она не запускается.
//
//go:embed wachat.js
var waOneSrc string

func waOneCall(js string) string { return waOneSrc + "\n;" + js }

// waLeave: адрес уводит из чата клиента в другой чат WhatsApp (в «Лидах» такие не открываем).
func waLeave(p *webPane, u string) bool {
	if p.name != "wa" || !p.one || p.phone == "" {
		return false
	}
	x, err := url.Parse(u)
	if err != nil {
		return false
	}
	ph := x.Query().Get("phone")
	switch host := strings.ToLower(x.Hostname()); {
	case host == "wa.me":
		ph = strings.Trim(x.Path, "/")
	case !waOwn(u) && x.Scheme != "whatsapp" && !strings.HasSuffix(host, ".whatsapp.com"):
		return false
	}
	return ph != "" && !strings.HasSuffix(p.phone, lastN(digits(ph), 8))
}

func lastN(s string, n int) string { return s[max(0, len(s)-n):] }

// waSettings: клавиши самого браузера во вкладке WhatsApp выключены (F5, Ctrl+R, «Назад»): они закрывают чат.
// Копировать, вставить и отменить работают. Старый движок этого не умеет — тогда чат вернёт wachat.js.
func waSettings(s *comObj) {
	for _, x := range []struct {
		iid *windows.GUID
		put int
	}{{&iidSettings3, 24}, {&iidSettings6, 32}} { // AreBrowserAcceleratorKeysEnabled, IsSwipeNavigationEnabled
		var o *comObj
		if hr := s.call(0, uintptr(unsafe.Pointer(x.iid)), uintptr(unsafe.Pointer(&o))); int32(hr) >= 0 && o != nil {
			o.call(x.put, 0)
			o.release()
		}
	}
}

var (
	iidSettings3 = windows.GUID{Data1: 0xfdb5ab74, Data2: 0xaf33, Data3: 0x4854, Data4: [8]byte{0x84, 0xf0, 0x0a, 0x63, 0x1d, 0xeb, 0x5e, 0xba}}
	iidSettings6 = windows.GUID{Data1: 0x11cb3acd, Data2: 0x9bc8, Data3: 0x43b8, Data4: [8]byte{0x83, 0xbf, 0xf4, 0x07, 0x53, 0x71, 0x4f, 0x87}}
)

// waSkinJS: чат WhatsApp в «Лидах» — в цветах Qoldau (Илияр, 19.12.2026: «не как веб-сайт»). У WhatsApp все цвета вынесены
// в переменные --WDS-…: подставляем свои, фон с рисунками убираем. Таблица стилей отдельная, страницу не меняем;
// null — убрать. Переменные переименуют — чат останется тёмным или светлым, как в Qoldau, но в цветах WhatsApp.
const waSkinJS = `(c=>{
  const st=window.__qoldauSkin||(window.__qoldauSkin={sheet:new CSSStyleSheet()});
  const on=()=>{if(!document.adoptedStyleSheets.includes(st.sheet))document.adoptedStyleSheets=[...document.adoptedStyleSheets,st.sheet]};
  if(!c){st.sheet.replaceSync('');return}
  const m={
    'surface-default':'win','surface-emphasized':'pan','surface-elevated-default':'win','surface-elevated-emphasized':'pan','surface-highlight':'trk','surface-pressed':'trk','components-surface-nav-bar':'win',
    'content-default':'ink','content-deemphasized':'mut','content-action-default':'mut','content-action-emphasized':'acct','content-external-link':'acct','content-read':'acct','content-on-accent':'onacc',
    'accent':'acc','accent-emphasized':'acct','accent-deemphasized':'acc2',
    'systems-chat-background-wallpaper':'bg','systems-chat-foreground-wallpaper':'bg','systems-chat-surface-composer':'inp','systems-chat-surface-tray':'win',
    'systems-bubble-surface-incoming':'win','systems-bubble-surface-outgoing':'acc2','systems-bubble-surface-overlay':'pan','systems-bubble-surface-system':'pan','systems-bubble-surface-e2e':'pan','systems-bubble-surface-business':'pan',
    'systems-bubble-content-deemphasized':'mut','systems-bubble-content-e2e':'mut','systems-bubble-content-business':'mut','systems-bubble-outline':'line'};
  let css='';
  for(const k in m){const v=c[m[k]];if(v)css+='--WDS-'+k+':rgb('+v.join(',')+')!important;--WDS-'+k+'-RGB:'+v.join(',')+'!important;'}
  css+='--qoldau-btn:rgb('+c.acc.join(',')+');--qoldau-btn-ink:rgb('+c.onacc.join(',')+');--qoldau-bg:rgb('+c.bg.join(',')+');--qoldau-ink:rgb('+c.ink.join(',')+');';
  st.sheet.replaceSync(':root,body{'+css+'}[data-asset-chat-background-light],[data-asset-chat-background-dark]{background-image:none!important}');
  on();if(!st.timer)st.timer=setInterval(on,3000)})`

// waSkin: цвета присылает страница Qoldau вместе с местом чата; тема (тёмная или светлая) — её же.
func (h *webHost) waSkin(p *webPane) {
	if p.name != "wa" || p.wv == nil || !waOwn(p.wv.str(wvGetSource)) {
		return
	}
	theme, c := "", "null"
	if p.one && p.skin != "" {
		theme, c = "light", p.skin
		if p.dark {
			theme = "dark"
		}
	}
	// WhatsApp с темой «Как в системе» сам станет тёмным или светлым вслед за Qoldau
	h.cdp(p, "Emulation.setEmulatedMedia", `{"features":[{"name":"prefers-color-scheme","value":"`+theme+`"}]}`, nil)
	h.exec(p, waSkinJS+"("+c+")", nil)
}

// waSkinOf: цвета из команды страницы — только числа 0–255, в страницу WhatsApp больше ничего не попадёт.
func waSkinOf(in map[string][3]uint8) string {
	for _, k := range []string{"bg", "win", "pan", "trk", "inp", "ink", "mut", "line", "acc", "acct", "acc2", "onacc"} {
		if _, ok := in[k]; !ok {
			return ""
		}
	}
	b, _ := json.Marshal(in)
	return string(b)
}

// exec: выполнить js на странице вкладки; done получает ответ (JSON).
func (h *webHost) exec(p *webPane, js string, done func(res string)) {
	if p.wv == nil || p.dead {
		return
	}
	hd := newHandler(func(_ uintptr, b *comObj) {
		if done != nil {
			res := ""
			if b != nil {
				res = windows.UTF16PtrToString((*uint16)(unsafe.Pointer(b)))
			}
			done(res)
		}
	})
	s := wstr(js)
	p.wv.call(wvExecuteScript, uintptr(unsafe.Pointer(s)), hd.ptr())
	runtime.KeepAlive(s)
}

func (h *webHost) waChat(phone string) {
	if !waPhoneRe.MatchString(phone) {
		return
	}
	p := h.pane("wa", "")
	if p == nil {
		return
	}
	p.phone = phone
	defer h.waOne(p)
	u := waChatURL(phone)
	if p.wv == nil || !waOwn(p.wv.str(wvGetSource)) || p.wv.str(wvGetSource) == "about:blank" {
		p.url = u // страница ещё не открывалась: откроется сразу с этим чатом
		h.navigate(p, u)
		return
	}
	b, _ := json.Marshal(phone)
	p.chat++
	n := p.chat
	h.exec(p, waOneCall("__qoldauOne.go("+string(b)+")"), func(res string) {
		if res != `"in"` && n == p.chat && !p.dead { // n — пока ждали ответа, не нажали другого клиента
			h.navigate(p, u)
		}
	})
}

// waOne: страница загрузилась заново или переключили вид — прячем или возвращаем список чатов.
func (h *webHost) waOne(p *webPane) {
	if p.name == "wa" && p.wv != nil && waOwn(p.wv.str(wvGetSource)) {
		on := "false"
		if p.one {
			on = "true"
		}
		ph, _ := json.Marshal(p.phone)
		h.exec(p, waOneCall("__qoldauOne.set("+on+","+string(ph)+")"), nil)
	}
}
