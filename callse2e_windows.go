//go:build windows && panetest

package main

// Проверка звонков целиком: настоящее окно с тестовым сервером Qoldau, вместо WhatsApp — своя страница, которая «звонит».
//
//	set QOLDAU_POC_DIR=<папка>, LOCALAPPDATA=<папка> (чтобы не трогать настоящую программу на этом компьютере)
//	qpoc.exe callse2e http://127.0.0.1:8096
//
// Управление — с 127.0.0.1:9337: /js?e=… (выполнить в «WhatsApp»), /click (нажать «Слушать»), /shot?f=… (снимок вкладки),
// /quit (закрыть окно, как крестиком). Голос с микрофона не сохраняется (callMute).

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

const callFakeHTML = `<!doctype html><html lang="ru"><meta charset="utf-8"><title>WhatsApp</title><style>
body{margin:0;background:#0b141a;color:#e9edef;font:14.3px "Segoe UI",sans-serif}#app>div{display:flex;height:100vh}.l{flex:0 0 260px;background:#111b21}.r{flex:1;display:flex}
#main{flex:1;display:flex;flex-direction:column}header{display:flex;align-items:center;gap:12px;background:#202c33;padding:10px 16px;font-weight:600}header small{display:block;font-weight:400;color:#9fb0b8}.av{width:36px;height:36px;border-radius:50%%;background:#3b4a54;display:grid;place-items:center;font-size:13px}
#m{flex:1;display:flex;flex-direction:column;justify-content:flex-end;gap:7px;padding:16px 22px}[data-id]{display:flex}.out{justify-content:flex-end}.b{background:#202c33;border-radius:9px;padding:7px 10px;max-width:72%%}.out .b{background:#005c4b}
.b small{float:right;margin:8px 0 0 12px;color:#9fb0b8;font-size:11px}footer{background:#202c33;padding:10px 16px}footer div{background:#2a3942;border-radius:9px;padding:9px 13px;color:#8696a0}</style>
<div id="app"><div><div class="l"><div id="side">список чатов</div></div><div class="r" id="r"></div></div></div><script>
let n=Date.now(),phone='';const hm=()=>new Date().toTimeString().slice(0,5),$=s=>document.querySelector(s);
const row=(h,out)=>{const d=document.createElement('div');d.dataset.id=(out?'true_':'false_')+phone+'@c.us_3EB0'+(++n);d.className=out?'out':'';d.innerHTML='<div class="b">'+h+'<small>'+hm()+'</small></div>';$('#m').append(d)};
const text=(t,out)=>row('<span class="selectable-text">'+t+'</span>',out);
const show=p=>{phone=p;$('#r').innerHTML='<div id="main"><header><span class="av">ДО</span><div>Дамир Оразов<small>был(а) сегодня</small></div><button aria-label="Голосовой звонок" style="margin-left:auto" onclick="call(window.len||6)">☎</button></header><div id="m"></div><footer><div>Введите сообщение</div></footer></div>';
 text('Здравствуйте! Хочу в Китай на бакалавриат, компьютерные науки');text('Добрый день, Дамир! Я Сабина, ваш менеджер. Голосовой звонок удобно сейчас?',1);text('Да, звоните')};
const q=new URLSearchParams(location.search).get('phone');if(q)setTimeout(()=>show(q),200);
document.addEventListener('click',e=>{const a=e.target.closest&&e.target.closest('a');if(a&&a.href.startsWith('whatsapp://')){e.preventDefault();show(new URL(a.href).searchParams.get('phone'))}});
const mic=()=>navigator.mediaDevices.getUserMedia({audio:true});const wait=t=>new Promise(r=>setTimeout(r,t));
async function voice(s){const m=await mic();await wait(s*1000);m.getTracks().forEach(t=>t.stop());text('голосовое',1)}
async function call(s){const m=await mic(),ac=new AudioContext(),o=ac.createOscillator(),g=ac.createGain();o.frequency.value=440;g.gain.value=.02;o.connect(g).connect(ac.destination);o.start();await wait(s*1000);o.stop();await ac.close();m.getTracks().forEach(t=>t.stop());
 row('<div><span>Голосовой звонок</span><div style="font-size:12.5px;color:#b5d3cb">'+s+' сек.</div></div>',1);text('Спасибо, отправлю аттестат')}
</script></html>`

func init() {
	old := probeMain
	probeMain = func() bool {
		if len(os.Args) > 2 && os.Args[1] == "callse2e" {
			cmdCallsE2E(os.Args[2])
			return true
		}
		return old != nil && old()
	}
}

func cmdCallsE2E(server string) {
	runtime.LockOSThread()
	base := os.Getenv("QOLDAU_POC_DIR")
	if base == "" || os.Getenv("LOCALAPPDATA") == "" {
		os.Exit(2)
	}
	callMute = true
	mux := http.NewServeMux()
	go http.ListenAndServe("127.0.0.1:9337", mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, callFakeHTML)
	})
	waSites = append(waSites, "127.0.0.1")
	webHome["wa"] = "http://127.0.0.1:9337/"
	raw := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: filepath.Join(base, "main"), WindowOptions: webview2.WindowOptions{Title: "Проверка звонков", Width: 1600, Height: 940}})
	if raw == nil {
		os.Exit(3)
	}
	hwnd := uintptr(raw.Window())
	h := newWebHost(raw, hwnd)
	onWA := func(w http.ResponseWriter, f func(p *webPane, done chan string)) {
		ch := make(chan string, 1)
		raw.Dispatch(func() {
			if p := h.panes["wa"]; p != nil && p.wv != nil {
				f(p, ch)
			} else {
				ch <- "нет вкладки"
			}
		})
		select {
		case s := <-ch:
			fmt.Fprintln(w, s)
		case <-time.After(4 * time.Second):
			fmt.Fprintln(w, "нет ответа")
		}
	}
	mux.HandleFunc("/js", func(w http.ResponseWriter, r *http.Request) {
		onWA(w, func(p *webPane, done chan string) { h.exec(p, r.FormValue("e"), func(s string) { done <- s }) })
	})
	mux.HandleFunc("/click", func(w http.ResponseWriter, r *http.Request) {
		onWA(w, func(p *webPane, done chan string) {
			h.exec(p, `(()=>{const e=document.querySelector('[data-qoldau]');if(!e)return '';const r=e.getBoundingClientRect();return (r.left+45)+' '+(r.top+r.height/2)})()`, func(s string) {
				var pos string
				var x, y float64
				json.Unmarshal([]byte(s), &pos)
				if n, _ := fmt.Sscan(pos, &x, &y); n != 2 {
					done <- "кнопки нет"
					return
				}
				for _, t := range []string{"mousePressed", "mouseReleased"} {
					b, _ := json.Marshal(map[string]any{"type": t, "x": x, "y": y, "button": "left", "clickCount": 1})
					h.cdp(p, "Input.dispatchMouseEvent", string(b), nil)
				}
				done <- "нажата"
			})
		})
	})
	mux.HandleFunc("/shot", func(w http.ResponseWriter, r *http.Request) {
		onWA(w, func(p *webPane, done chan string) {
			h.cdp(p, "Page.captureScreenshot", `{"format":"png"}`, func(_ uintptr, res string) {
				var o struct{ Data string }
				json.Unmarshal([]byte(res), &o)
				b, _ := base64.StdEncoding.DecodeString(o.Data)
				os.WriteFile(filepath.Join(base, filepath.Base(r.FormValue("f"))), b, 0o600)
				done <- fmt.Sprint("снимок ", len(b))
			})
		})
	})
	mux.HandleFunc("/quit", func(w http.ResponseWriter, r *http.Request) { raw.Dispatch(raw.Terminate) })
	var rc [4]int32
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	raw.Init(appInitJS + hostJS())
	raw.Navigate(server + "/")
	raw.Run()
	h.callsStop(5 * time.Second)
}
