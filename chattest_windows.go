//go:build windows && panetest

package main

// Проверка «чат клиента в той же вкладке WhatsApp» (wachat_windows.go) на своей странице вместо WhatsApp:
//
//	set QOLDAU_POC_DIR=<папка>
//	qpoc.exe chattest
//
// Страница устроена похоже: список #side, чат #main, ссылки whatsapp:// понимает сама, а с ?plain=1 — нет.
// Итог — в <папка>\chat-log.txt: «ок» или «ПЛОХО» по каждому пункту.

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

const chatFakeHTML = `<!doctype html><html class="x"><meta charset="utf-8"><title>чат: нет</title><style>body{margin:0}#app>div{min-width:900px;display:flex;height:100vh}.l{flex:0 0 340px;background:#111b21}:root.x.x{--WDS-surface-default:rgb(255,255,255);--WDS-systems-chat-background-wallpaper:rgb(245,241,235)}.r{flex:1;max-width:60%%;background:var(--WDS-systems-chat-background-wallpaper)}</style>
<div id="app"><div style="position:relative"><header id="rail" style="flex:0 0 64px;height:100vh">значки</header><div id="drawer" style="position:absolute;left:64px;top:0;width:340px;height:100vh;border-right:1px solid red;pointer-events:none"></div><div class="l"><div id="side">список чатов</div></div><div class="r" id="r"></div></div></div><script>
const show=p=>{document.title='чат: '+p;document.getElementById('r').innerHTML='<div id="main">'+p+'</div>'};
const shut=()=>{document.title='чат: закрыт';document.getElementById('r').innerHTML=''}; // как Esc и «Закрыть чат» в WhatsApp
document.addEventListener('keydown',e=>{if(e.key!=='Escape')return;const d=document.querySelector('[role=dialog]');if(d)d.remove();else shut()});
const esc=()=>document.body.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}));
const dialog=()=>{const d=document.createElement('div');d.setAttribute('role','dialog');d.style.cssText='position:fixed;inset:0';document.getElementById('app').append(d)};
const info=()=>{const d=document.createElement('div');d.id='info';d.style.cssText='flex:0 0 200px;height:100vh';document.getElementById('r').parentElement.append(d)};
const q=new URLSearchParams(location.search).get('phone');if(q)setTimeout(()=>show(q+' заново'),300);
if(%v)document.addEventListener('click',e=>{const a=e.target.closest('a');if(a&&a.href.startsWith('whatsapp://')){e.preventDefault();show(new URL(a.href).searchParams.get('phone')+' сразу')}});
</script>`

func init() {
	old := probeMain
	probeMain = func() bool {
		if len(os.Args) > 1 && os.Args[1] == "chattest" {
			cmdChatTest()
			return true
		}
		return old != nil && old()
	}
}

func cmdChatTest() {
	runtime.LockOSThread()
	base := os.Getenv("QOLDAU_POC_DIR")
	if base == "" {
		os.Exit(2)
	}
	lf, err := os.Create(filepath.Join(base, "chat-log.txt"))
	if err != nil {
		os.Exit(2)
	}
	defer lf.Close()
	understands := true
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, chatFakeHTML, understands)
	}))
	waSites = append(waSites, "127.0.0.1")
	webHome["wa"] = "http://" + ln.Addr().String() + "/"
	webProfilesDir = filepath.Join(base, "web")
	raw := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: filepath.Join(base, "main"), WindowOptions: webview2.WindowOptions{Title: "Проверка чата", Width: 1200, Height: 800}})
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
		case <-time.After(3 * time.Second):
			return "нет ответа"
		}
	}
	want := func(what, js, exp string) {
		got := ""
		for i := 0; i < 40; i++ {
			if got = ask(js); got == exp {
				fmt.Fprintf(lf, "ок: %s\n", what)
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
		fmt.Fprintf(lf, "ПЛОХО: %s: %q, а надо %q\n", what, got, exp)
		fmt.Fprintln(lf, "   сторож:", ask(`__qoldauOne.state()`))
	}
	const (
		title = `document.title`
		list  = `document.querySelector('.l').getBoundingClientRect().width>0?'виден':'спрятан'`
		wide  = `document.querySelector('.r').getBoundingClientRect().width===innerWidth&&document.documentElement.scrollWidth<=innerWidth?'во всю ширину':'нет'`
	)
	skin := map[string][3]uint8{"bg": {21, 23, 27}, "win": {29, 32, 37}, "pan": {38, 42, 48}, "trk": {47, 52, 59}, "inp": {35, 39, 45}, "ink": {236, 238, 241}, "mut": {161, 168, 179}, "line": {74, 81, 91}, "acc": {77, 141, 255}, "acct": {126, 171, 255}, "acc2": {31, 42, 61}, "onacc": {255, 255, 255}}
	const (
		fon  = `getComputedStyle(document.getElementById('r')).backgroundColor`
		tema = `matchMedia('(prefers-color-scheme: dark)').matches?'тёмная':'светлая'`
	)
	show := webCmd{Op: "show", Pane: "wa", W: 600, H: 600, One: true, Skin: skin, Dark: true}
	go func() {
		time.Sleep(500 * time.Millisecond)
		do(webCmd{Op: "profile", Profile: "t", Free: true})
		do(show)
		do(webCmd{Op: "chat", Phone: "77000001241"}) // движок ещё не готов: чат откроется вместе с ним
		want("первый чат, вкладка ещё не была открыта", title, "чат: 77000001241 заново")
		want("список чатов WhatsApp спрятан", list, "спрятан")
		want("чат во всю ширину, без прокрутки вбок", wide, "во всю ширину")
		do(webCmd{Op: "chat", Phone: "77000003705"})
		want("чат в цветах Qoldau", fon, "rgb(21, 23, 27)")
		want("и тема тёмная", tema, "тёмная")
		want("второй чат — без перезагрузки", title, "чат: 77000003705 сразу")
		want("список всё ещё спрятан", list, "спрятан")
		hidden := func(id string) string {
			return `document.getElementById('` + id + `').getBoundingClientRect().width>0?'видно':'спрятано'`
		}
		want("полоса значков спрятана", hidden("rail"), "спрятано")
		want("пустая рамка слева спрятана", hidden("drawer"), "спрятано")
		ask(`esc()`)
		time.Sleep(700 * time.Millisecond)
		want("Esc не закрывает чат", title, "чат: 77000003705 сразу")
		ask(`dialog()`)
		ask(`esc()`)
		want("Esc закрывает окно поверх чата", `document.querySelector('[role=dialog]')?'открыто':'закрыто'`, "закрыто")
		want("и чат при этом на месте", title, "чат: 77000003705 сразу")
		ask(`info()`)
		time.Sleep(300 * time.Millisecond)
		want("данные контакта справа видны", hidden("info"), "видно")
		ask(`document.getElementById('info').remove()`)
		ask(`shut()`)
		time.Sleep(200 * time.Millisecond)
		want("закрыли через меню — чат открылся снова", title, "чат: 77000003705 сразу")
		want("и список снова спрятан", list, "спрятан")
		do(webCmd{Op: "chat", Phone: `1"+alert(1)+"`})
		time.Sleep(400 * time.Millisecond)
		want("кривой номер не открывается", title, "чат: 77000003705 сразу")
		do(webCmd{Op: "show", Pane: "wa", W: 1000, H: 600})
		want("в пункте меню WhatsApp список виден", list, "виден")
		want("и значки видны", hidden("rail"), "видно")
		want("и цвета там свои, WhatsApp", fon, "rgb(245, 241, 235)")
		ask(`esc()`)
		want("там Esc работает как обычно", title, "чат: закрыт")
		time.Sleep(900 * time.Millisecond)
		want("и сам чат там не открывается", title, "чат: закрыт")
		do(webCmd{Op: "chat", Phone: "77000003705"})
		do(show)
		want("снова в «Лидах» — спрятан", list, "спрятан")
		understands = false
		ask(`window.__old=1`)
		do(webCmd{Op: "reload", Pane: "wa"})
		want("страница загрузилась заново", `typeof window.__old`, "undefined")
		time.Sleep(600 * time.Millisecond)
		do(webCmd{Op: "chat", Phone: "77000008419"})
		want("страница ссылку не понимает — открыли адресом", title, "чат: 77000008419 заново")
		want("после перезагрузки список спрятан", list, "спрятан")
		want("и цвета снова Qoldau", fon, "rgb(21, 23, 27)")
		day := show
		day.Dark, day.Skin = false, map[string][3]uint8{}
		for k, v := range skin {
			day.Skin[k] = v
		}
		day.Skin["bg"] = [3]uint8{243, 244, 246}
		do(day)
		want("сменили тему Qoldau — чат сменил цвета", fon, "rgb(243, 244, 246)")
		ask(`document.title='был';shut()`)
		want("закрыли, а страница ссылку не понимает — чат открылся адресом", title, "чат: 77000008419 заново")
		fmt.Fprintln(lf, "вкладок открыто:", len(h.panes))
		raw.Dispatch(raw.Terminate)
	}()
	raw.Run()
}
