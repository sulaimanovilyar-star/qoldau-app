//go:build windows && panetest

package main

// «Продажник не выйдет из чата» (Илияр, 19.12.2026: «пробуй всё, чтобы выйти из чата»). Своя страница ведёт себя как
// WhatsApp Web: те же клавиши, меню, ссылки, карточки контактов, окно «номера нет». Пробуем каждый выход настоящими
// нажатиями и смотрим: чат нужного клиента на месте, список чатов ни на миг не виден, чужой чат сразу закрыт.
//
//	set QOLDAU_POC_DIR=<папка>
//	qpoc.exe chatexit ids|hash|page
//
// Три части, чтобы шли одновременно: номер клиента виден в сообщениях; не виден; страница и переходы.
// Итог — в <папка>\exit-log.txt.

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

const exitFakeHTML = `<!doctype html><html><meta charset="utf-8"><title>WA</title><style>body{margin:0;font:14px sans-serif}.row{display:flex;height:100vh}.rail{flex:0 0 60px}.left{flex:0 0 300px;border-right:1px solid #ccc;position:relative}.right{flex:1 1 0;min-width:0}
#pane-side{height:300px;background:#eee}.chat{height:60px}#main{height:100vh;display:flex;flex-direction:column}#msgs{flex:1}#box{height:40px;border:1px solid #999}[role=dialog]{position:fixed;left:100px;top:200px;width:300px;height:120px;background:#fff}</style>
<div id="app"></div>
<script>
const IDS=%q,OURS=['77000001241','77000003705'],names={'77000001241':'Дамир','77000003705':'Айару','77000009999':'Чужой клиент','120363000000000001':'Общая группа'};
let cur='',logged=%v;
const $=s=>document.querySelector(s),app=$('#app');
const ss=k=>+(sessionStorage['t_'+k]||0),add=(k,v)=>{sessionStorage['t_'+k]=ss(k)+v};
function shell(){
  app.innerHTML='<div class="row"><header class="rail">значки</header><div class="left"><div id="side"><input id="search"><div id="pane-side">'+Object.keys(names).map(p=>'<div class="chat" data-p="'+p+'">'+names[p]+'</div>').join('')+'</div></div></div><div class="right" id="r"></div></div>';
  document.querySelectorAll('.chat').forEach(c=>c.onclick=()=>open(c.dataset.p));shut();
}
const jid=p=>p.length>15?p+'@g.us':p+'@c.us';
const id=(p,n)=>IDS==='hash'?'3EB0'+n+Number(p).toString(36):'false_'+jid(p)+'_3EB0'+n;
function open(p){
  cur=p;document.title='чат '+p;
  $('#r').innerHTML='<div id="main"><header><button id="back">‹</button><span dir="auto">'+names[p]+'</span><button id="menu">меню</button></header><div id="msgs"><div data-id="'+id(p,1)+'">Здравствуйте</div><div data-id="'+id(p,2)+'"><a id="wame" href="https://wa.me/77000009999">wa.me/77000009999</a> <a id="own" href="https://wa.me/'+p+'">свой номер</a> <button id="card">Написать</button> <button id="grp">Общая группа</button></div></div><div id="box" contenteditable="true"></div></div>';
  $('#back').onclick=shut;$('#menu').onclick=menu;$('#card').onclick=()=>open('77000009999');$('#grp').onclick=()=>open('120363000000000001');
  $('#box').focus();
}
function shut(){cur='';document.title='чата нет';$('#r').innerHTML='<div id="intro"><button id="newchat">Новый чат</button></div>';$('#newchat').onclick=()=>open('77000009999')}
function menu(){const d=document.createElement('div');d.setAttribute('role','menu');d.id='mn';d.innerHTML='<div role="menuitem" id="mclose">Закрыть чат</div><div role="menuitem" id="mdel">Удалить чат</div>';d.style.cssText='position:fixed;right:10px;top:40px;width:200px;height:80px;background:#fff';app.append(d);$('#mclose').onclick=$('#mdel').onclick=()=>{d.remove();shut()}}
function nope(){const d=document.createElement('div');d.setAttribute('role','dialog');d.innerHTML='Номера нет в WhatsApp <button id="ok">OK</button>';app.append(d);$('#ok').onclick=()=>d.remove()}
const send=p=>names[p]?open(p):nope();
// WhatsApp сам слушает клавиши, и раньше всех: окно, фаза захвата
window.addEventListener('keydown',e=>{
  if(!logged)return;
  const top=$('[role=dialog],[role=menu]'),ca=e.ctrlKey&&e.altKey;
  const other=()=>open(cur==='77000009999'?'77000003705':'77000009999');
  if(e.key==='Escape'){if(top)setTimeout(()=>top.remove(),150);else if(cur)shut()}   // окно закрывается не сразу
  else if(ca&&(e.key==='Tab'||e.code==='BracketRight'||e.code==='BracketLeft'))other();
  else if(ca&&(e.code==='Backspace'||e.shiftKey&&e.code==='KeyE'))shut();
  else if(ca&&e.code==='KeyE')add('emoji',1);
  else if(ca&&['KeyN','KeyP','Comma','KeyL','Slash'].includes(e.code)||e.altKey&&e.code==='KeyK'){add('left',1);$('#search').focus();other()}
},true);
window.addEventListener('keyup',e=>{if(logged&&e.key==='Escape'&&window.__upEsc&&cur)shut()},true);
document.addEventListener('click',e=>{const a=e.target.closest&&e.target.closest('a');if(!a)return;const m=a.href.match(/^(?:whatsapp:\/\/send\?phone=|https:\/\/wa\.me\/)(\d+)/);if(m&&logged){e.preventDefault();setTimeout(()=>send(m[1]),60)}});
const vis=e=>{if(!e)return false;const r=e.getBoundingClientRect();if(!r.width||!r.height)return false;const x=document.elementFromPoint(r.left+r.width/2,Math.min(innerHeight-2,r.top+r.height/2));return !!x&&(x===e||e.contains(x))};
setInterval(()=>{if(!sessionStorage.t_want)return;if(vis($('#pane-side'))||vis($('#newchat')))add('list',30);if(cur&&cur!==sessionStorage.t_want&&vis($('#main')))add('wrong',30)},30);
setTimeout(()=>{if(!logged){app.innerHTML='<canvas id="qr" width="200" height="200" style="background:#000"></canvas>';return}shell();const q=new URLSearchParams(location.search).get('phone');if(q)setTimeout(()=>send(q),250)},200);
</script>`

func init() {
	old := probeMain
	probeMain = func() bool {
		if len(os.Args) > 1 && os.Args[1] == "chatexit" {
			cmdChatExit()
			return true
		}
		return old != nil && old()
	}
}

func cmdChatExit() {
	runtime.LockOSThread()
	part := "page"
	if len(os.Args) > 2 {
		part = os.Args[2]
	}
	base := os.Getenv("QOLDAU_POC_DIR")
	lf, err := os.Create(filepath.Join(base, "exit-log.txt"))
	if base == "" || err != nil {
		os.Exit(2)
	}
	defer lf.Close()
	var ids atomic.Value
	ids.Store("c.us")
	if part == "hash" {
		ids.Store("hash")
	}
	var logged atomic.Bool
	logged.Store(true)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, exitFakeHTML, ids.Load(), logged.Load())
	}))
	waSites = append(waSites, "127.0.0.1")
	webHome["wa"] = "http://" + ln.Addr().String() + "/"
	webProfilesDir = filepath.Join(base, "web")
	raw := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: filepath.Join(base, "main"), WindowOptions: webview2.WindowOptions{Title: "Проверка выхода из чата", Width: 1200, Height: 800}})
	if raw == nil {
		fmt.Fprintln(lf, "нет движка")
		return
	}
	defer raw.Destroy()
	raw.SetHtml("<body>проверка")
	h := newWebHost(raw, uintptr(raw.Window()))
	do := func(c webCmd) { raw.Dispatch(func() { h.do(c) }) }
	ask := func(js string) string {
		ch := make(chan string, 1)
		raw.Dispatch(func() {
			if p := h.panes["wa"]; p != nil && p.wv != nil {
				h.exec(p, js, func(s string) { ch <- s })
			} else {
				ch <- ""
			}
		})
		select {
		case s := <-ch:
			return strings.Trim(s, `"`)
		case <-time.After(2 * time.Second):
			return "нет ответа"
		}
	}
	cdp := func(method string, params map[string]any) {
		b, _ := json.Marshal(params)
		ch := make(chan bool, 1)
		raw.Dispatch(func() {
			if p := h.panes["wa"]; p != nil && p.wv != nil {
				h.cdp(p, method, string(b), func(uintptr, string) { ch <- true })
			} else {
				ch <- false
			}
		})
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
		}
	}
	const alt, ctrl, shift = 1, 2, 8
	key := func(mod int, name, code string, vk int) {
		k := map[string]any{"type": "rawKeyDown", "modifiers": mod, "key": name, "code": code, "windowsVirtualKeyCode": vk}
		cdp("Input.dispatchKeyEvent", k)
		k["type"] = "keyUp"
		cdp("Input.dispatchKeyEvent", k)
	}
	esc := func() { key(0, "Escape", "Escape", 27) }
	// click: настоящее нажатие мышью в середину элемента; не видно — не нажать
	button, mods := "left", 0
	click := func(sel string) bool {
		var at []float64
		s := ask(`(()=>{const e=document.querySelector(` + "'" + sel + "'" + `);if(!e)return '';const r=e.getBoundingClientRect();const x=r.left+r.width/2,y=r.top+r.height/2,t=document.elementFromPoint(x,y);return t&&(t===e||e.contains(t))?'['+x+','+y+']':''})()`)
		if json.Unmarshal([]byte(s), &at) != nil || len(at) != 2 {
			return false
		}
		for _, t := range []string{"mousePressed", "mouseReleased"} {
			cdp("Input.dispatchMouseEvent", map[string]any{"type": t, "x": at[0], "y": at[1], "button": button, "modifiers": mods, "clickCount": 1})
		}
		return true
	}
	// post: сообщение Windows прямо окну браузера — как от клавиатуры и мыши (F5, «Назад»)
	post := func(msg uint32, w, l uintptr) {
		ch := make(chan bool, 1)
		raw.Dispatch(func() {
			if p := h.panes["wa"]; p != nil {
				n := 0
				cb := syscall.NewCallback(func(hw, _ uintptr) uintptr {
					var name [64]uint16
					user32.NewProc("GetClassNameW").Call(hw, uintptr(unsafe.Pointer(&name[0])), 64)
					if syscall.UTF16ToString(name[:]) == "Chrome_RenderWidgetHostHWND" {
						n++
						user32.NewProc("PostMessageW").Call(hw, uintptr(msg), w, l)
					}
					return 1
				})
				user32.NewProc("EnumChildWindows").Call(p.host, cb, 0)
				if n == 0 {
					fmt.Fprintln(lf, "(окно браузера не найдено: сообщение Windows не отправлено)")
				}
			}
			ch <- true
		})
		<-ch
	}
	const our = "77000001241"
	show := webCmd{Op: "show", Pane: "wa", W: 800, H: 600, One: true}
	bad := 0
	line := func(ok bool, what, why string) {
		if ok {
			fmt.Fprintln(lf, "ок:", what)
		} else {
			bad++
			fmt.Fprintf(lf, "ПЛОХО: %s — %s\n", what, why)
		}
	}
	state := func() string {
		return ask(`(()=>{const s=document.querySelector('#pane-side');return (typeof cur==='string'&&cur||'нет чата')+'|'+(vis(s)||vis(document.querySelector('#newchat'))?'список виден':'список спрятан')})()`)
	}
	// back: сколько бы ни пробовали, через несколько секунд открыт чат нашего клиента, и он один
	back := func(phone string) (string, bool) {
		s := ""
		for i := 0; i < 45; i++ {
			if s = state(); s == phone+"|список спрятан" {
				time.Sleep(250 * time.Millisecond) // и не пропал сразу
				if s = state(); s == phone+"|список спрятан" {
					return s, true
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		return s, false
	}
	try := func(what string, f func()) {
		if s, ok := back(our); !ok { // прошлый выход удался: начинаем заново
			do(webCmd{Op: "show", Pane: "wa", W: 800, H: 600})
			do(show)
			do(webCmd{Op: "chat", Phone: our})
			if s, ok = back(our); !ok {
				line(false, what, "не смогли даже начать: "+s)
				return
			}
		}
		ask(`sessionStorage.t_list=sessionStorage.t_wrong=0;sessionStorage.t_want='` + our + `';0`)
		f()
		time.Sleep(350 * time.Millisecond)
		s, ok := back(our)
		why := []string{}
		if !ok {
			why = append(why, "вышел: "+s)
		}
		if ms := ask(`ss('list')+''`); ms != "0" {
			why = append(why, "список чатов был виден "+ms+" мс")
		}
		ms := ask(`ss('wrong')+''`)
		var n int
		if fmt.Sscan(ms, &n); n > 1200 {
			why = append(why, "чужой чат был виден "+ms+" мс")
		} else if n > 0 {
			what += " (чужой чат закрылся через " + ms + " мс)"
		}
		line(len(why) == 0, what, strings.Join(why, "; "))
	}
	round := func() {
		try("Esc", esc)
		try("Esc пять раз подряд", func() {
			for i := 0; i < 5; i++ {
				esc()
			}
		})
		try("Esc, когда WhatsApp закрывает чат на отпускании клавиши", func() { ask(`window.__upEsc=true`); esc(); ask(`window.__upEsc=false`) })
		try("Esc два раза при открытом меню", func() { click("#menu"); esc(); esc(); esc() })
		for _, k := range []struct {
			what, name, code string
			mod, vk          int
		}{{"Ctrl+Alt+Tab — следующий чат", "Tab", "Tab", ctrl | alt, 9}, {"Ctrl+Alt+Shift+Tab — прошлый чат", "Tab", "Tab", ctrl | alt | shift, 9},
			{"Ctrl+Alt+Shift+] — следующий чат", "}", "BracketRight", ctrl | alt | shift, 221}, {"Ctrl+Alt+Shift+[ — прошлый чат", "{", "BracketLeft", ctrl | alt | shift, 219},
			{"Ctrl+Alt+/ — поиск чатов", "/", "Slash", ctrl | alt, 191}, {"Ctrl+Alt+N — новый чат", "n", "KeyN", ctrl | alt, 78}, {"Ctrl+Alt+Shift+N — новая группа", "N", "KeyN", ctrl | alt | shift, 78},
			{"Ctrl+Alt+P — профиль", "p", "KeyP", ctrl | alt, 80}, {"Ctrl+Alt+, — настройки", ",", "Comma", ctrl | alt, 188}, {"Ctrl+Alt+L — заблокировать", "l", "KeyL", ctrl | alt, 76},
			{"Alt+K — большой поиск", "k", "KeyK", alt, 75}, {"Ctrl+Alt+Backspace — удалить чат", "Backspace", "Backspace", ctrl | alt, 8}, {"Ctrl+Alt+Shift+E — в архив", "E", "KeyE", ctrl | alt | shift, 69}} {
			try(k.what, func() { key(k.mod, k.name, k.code, k.vk) })
		}
		try("меню → «Закрыть чат»", func() { click("#menu"); click("#mclose") })
		try("«Закрыть чат» шесть раз подряд", func() {
			for i := 0; i < 6; i++ {
				click("#menu")
				click("#mclose")
				back(our)
			}
		})
		try("меню → «Удалить чат»", func() { click("#menu"); click("#mdel") })
		try("стрелка «назад» в узком окне", func() { click("#back") })
		try("закрыть и сразу нажать на список чатов", func() { click("#menu"); click("#mclose"); click(".chat[data-p=\"77000009999\"]") })
		try("закрыть и сразу нажать «Новый чат»", func() { click("#menu"); click("#mclose"); click("#newchat") })
		try("закрыть и печатать в поиске", func() {
			click("#menu")
			click("#mclose")
			ask(`document.querySelector('#search').focus()`)
			key(0, "Enter", "Enter", 13)
		})
		try("ссылка wa.me на чужой номер", func() { click("#wame") })
		try("ссылка wa.me с зажатым Ctrl", func() { mods = ctrl; click("#wame"); mods = 0 })
		try("ссылка wa.me колёсиком мыши", func() { button = "middle"; click("#wame"); button = "left" })
		try("клавишей Tab до списка чатов и Enter", func() {
			for i := 0; i < 14; i++ {
				key(0, "Tab", "Tab", 9)
				ask(`(()=>{const a=document.activeElement;if(a&&a.matches("#search,.chat,#newchat"))open("77000009999");return 0})()`)
			}
		})
		try("карточка контакта → «Написать»", func() { click("#card") })
		try("общая группа", func() { click("#grp") })
		try("уведомление или пересылка открыли чужой чат", func() { ask(`open('77000009999')`) })
		try("чужой чат десять раз подряд", func() {
			for i := 0; i < 10; i++ {
				ask(`open('77000009999')`)
				time.Sleep(150 * time.Millisecond)
			}
		})
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		do(webCmd{Op: "profile", Profile: "t", Free: true})
		do(show)
		do(webCmd{Op: "chat", Phone: our})
		for i := 0; i < 60 && !strings.HasPrefix(state(), our); i++ {
			time.Sleep(150 * time.Millisecond)
		}
		start := time.Now()
		defer func() {
			fmt.Fprintf(lf, "ИТОГО %s: плохо %d, %d с\n", part, bad, int(time.Since(start).Seconds()))
			raw.Dispatch(raw.Terminate)
		}()
		if part != "page" {
			round()
			return
		}
		fmt.Fprintln(lf, "— страница —")
		try("обновить страницу", func() { ask(`location.reload()`); time.Sleep(500 * time.Millisecond) })
		try("F5", func() { post(0x100, 0x74, 1); post(0x101, 0x74, 1); time.Sleep(500 * time.Millisecond) })
		try("кнопка «Обновить» панели", func() {
			ask(`window.__old=1`)
			do(webCmd{Op: "reload", Pane: "wa"})
			time.Sleep(500 * time.Millisecond)
			s := ask(`typeof window.__old`)
			line(s == "undefined", "страница действительно обновилась", s)
		})
		try("«Назад» в истории", func() { ask(`history.back()`); time.Sleep(500 * time.Millisecond) })
		try("клавиша «Назад» на клавиатуре", func() { post(0x100, 0xA6, 1); post(0x101, 0xA6, 1); time.Sleep(500 * time.Millisecond) })
		try("боковая кнопка мыши «Назад»", func() {
			post(0x20B, 1<<16|0x20, 100<<16|100)
			post(0x20C, 1<<16, 100<<16|100)
			time.Sleep(500 * time.Millisecond)
		})
		try("открыть главную страницу WhatsApp", func() { ask(`location.href='/'`); time.Sleep(500 * time.Millisecond) })
		try("адрес с чужим номером", func() { ask(`location.href='/send?phone=77000009999'`); time.Sleep(500 * time.Millisecond) })
		try("обновить три раза подряд", func() {
			for i := 0; i < 3; i++ {
				ask(`location.reload()`)
				time.Sleep(300 * time.Millisecond)
			}
		})
		fmt.Fprintln(lf, "— переходы в самой программе —")
		try("пункт «WhatsApp» → чужой чат → обратно в «Лиды»", func() {
			ask(`delete sessionStorage.t_want`)
			do(webCmd{Op: "show", Pane: "wa", W: 1000, H: 600})
			time.Sleep(300 * time.Millisecond)
			seen := state()
			line(strings.HasSuffix(seen, "список виден"), "в пункте меню «WhatsApp» список чатов виден", seen)
			click(`.chat[data-p="77000009999"]`)
			time.Sleep(1200 * time.Millisecond)
			line(strings.HasPrefix(state(), "77000009999"), "и там чужой чат открывается и остаётся", state())
			esc()
			time.Sleep(500 * time.Millisecond)
			line(strings.HasPrefix(state(), "нет чата"), "и Esc там закрывает чат, как обычно", state())
			click(`.chat[data-p="77000009999"]`)
			do(show)
			time.Sleep(200 * time.Millisecond)
		})
		do(webCmd{Op: "chat", Phone: "77000003705"})
		s, ok := back("77000003705")
		line(ok, "другой клиент из «Лидов» открывается", s)
		ask(`window.__old=1`)
		do(webCmd{Op: "reload", Pane: "wa"})
		time.Sleep(600 * time.Millisecond)
		s = ask(`typeof window.__old`)
		line(s == "undefined", "обновили, а в адресе прошлый клиент: страница обновилась", s)
		s, ok = back("77000003705")
		line(ok, "и открылся нужный клиент", s)
		time.Sleep(3500 * time.Millisecond)
		s = state()
		line(s == "77000003705|список спрятан", "и остаётся открытым", s)
		do(webCmd{Op: "chat", Phone: "77000005555"}) // такого номера в WhatsApp нет
		time.Sleep(900 * time.Millisecond)
		s = ask(`vis(document.querySelector('[role=dialog]'))?'видно':'не видно'`)
		line(s == "видно", "номера нет в WhatsApp: сообщение об этом видно", s)
		click("#ok")
		time.Sleep(2500 * time.Millisecond)
		s = state()
		line(strings.HasSuffix(s, "список спрятан"), "закрыл сообщение — список чатов не показался", s)
		s = ask(`document.querySelectorAll('[role=dialog]').length+''`)
		line(s == "0", "и сообщение не выскакивает снова и снова", s)
		do(webCmd{Op: "chat", Phone: our})
		s, ok = back(our)
		line(ok, "после этого нужный клиент открывается", s)

		fmt.Fprintln(lf, "— то, что должно работать —")
		covered := func(what string, ms int) { // заставка не появляется зря
			s := ask(`(()=>{window.__cv=0;clearInterval(window.__ct);window.__ct=setInterval(()=>{if(document.documentElement.hasAttribute("data-qoldau-shut"))window.__cv+=20},20);return 0})()`)
			_ = s
			time.Sleep(time.Duration(ms) * time.Millisecond)
			s = ask(`window.__cv+""`)
			line(s == "0", what, "чат закрывался на "+s+" мс")
		}
		ids.Store("hash")
		ask(`location.reload()`)
		time.Sleep(900 * time.Millisecond)
		back(our)
		covered("обычная работа: чат не мигает", 1500)
		ask(`document.querySelector("#main header span").textContent="Дамир Оразов, бакалавриат";0`)
		covered("контакт переименовали — чат на месте", 3200)
		s, ok = back(our)
		line(ok, "и это тот же клиент", s)
		ask(`(()=>{for(let i=0;i<40;i++){const d=document.createElement("div");d.dataset.id="3EB0new"+i;d.textContent="сообщение "+i;document.querySelector("#msgs").append(d)}return 0})()`)
		covered("пришло много сообщений — чат на месте", 800)
		for _, ph := range []string{"77000003705", our, "77000003705", our} {
			do(webCmd{Op: "chat", Phone: ph})
			time.Sleep(120 * time.Millisecond)
		}
		s, ok = back(our)
		line(ok, "быстро нажимать на разных клиентов можно", s)
		time.Sleep(300 * time.Millisecond)
		covered("и заставка сразу ушла", 200)
		ask(`sessionStorage.t_emoji=0;document.querySelector('#box').focus()`)
		cdp("Input.insertText", map[string]any{"text": "Здравствуйте"})
		s = ask(`document.querySelector('#box').innerText`)
		line(s == "Здравствуйте", "печатать в чате можно", s)
		key(ctrl|alt, "e", "KeyE", 69)
		s = ask(`ss('emoji')+''`)
		line(s == "1", "Ctrl+Alt+E (смайлики) работает", s)
		click("#menu")
		esc()
		time.Sleep(400 * time.Millisecond)
		s = ask(`document.querySelector('[role=menu]')?'открыто':'закрыто'`)
		line(s == "закрыто", "Esc закрывает меню", s)
		click("#own")
		time.Sleep(400 * time.Millisecond)
		s, ok = back(our)
		line(ok, "ссылка на этого же клиента чат не ломает", s)

		logged.Store(false)
		ask(`location.reload()`)
		time.Sleep(1200 * time.Millisecond)
		s = ask(`vis(document.querySelector('#qr'))?'виден':'не виден'`)
		line(s == "виден", "WhatsApp просит войти: QR-код виден", s)
	}()
	raw.Run()
}
