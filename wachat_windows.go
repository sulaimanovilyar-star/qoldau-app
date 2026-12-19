//go:build windows

package main

// «Лиды» продажника: чат нужного клиента в той же вкладке WhatsApp, что и в меню (вход один, второй раз QR-код не нужен).
//   - op "chat": открыть чат по номеру. Сначала просим саму страницу — так быстро, без перезагрузки; если она ссылку
//     не поняла, открываем официальный адрес web.whatsapp.com/send?phone=… (загрузка заново, несколько секунд);
//   - one: рядом уже есть наш список клиентов, поэтому список чатов самого WhatsApp прячем и оставляем один чат.
//     В пункте меню «WhatsApp» всё видно как обычно. Не нашли, что прятать (WhatsApp поменял страницу), — видно всё.

import (
	"encoding/json"
	"regexp"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const wvExecuteScript = 29

var waPhoneRe = regexp.MustCompile(`^[0-9]{10,15}$`)

func waChatURL(phone string) string { return webHome["wa"] + "send?phone=" + phone }

// waChatJS: ссылка на чат внутри страницы. "in" — страница открыла чат сама.
const waChatJS = `(phone=>{
  if(!document.querySelector('#side,#pane-side'))return 'no';
  for(const h of ['whatsapp://send?phone='+phone,'https://wa.me/'+phone]){
    const a=document.createElement('a');a.href=h;a.style.display='none';document.body.append(a);
    let hit=false;const end=e=>{if(e.target===a){hit=e.defaultPrevented;e.preventDefault()}};
    window.addEventListener('click',end);a.click();window.removeEventListener('click',end);a.remove();
    if(hit)return 'in';
  }
  return 'no'})`

// waOneJS: спрятать или вернуть список чатов WhatsApp. Пока чат не открыт, список виден — иначе было бы пусто.
const waOneJS = `(on=>{
  const st=window.__qoldauOne||(window.__qoldauOne={set:[]});st.on=on;
  const put=(e,k,v)=>{st.set.push([e,k]);e.style.setProperty(k,v,'important')};
  const clean=()=>{for(const [e,k] of st.set)e.style.removeProperty(k);st.set=[];st.a=st.b=null};
  const fit=st.fit=()=>{
    const side=document.querySelector('#side')||document.querySelector('#pane-side'),main=document.querySelector('#main');
    let c=st.on&&side&&main?main.parentElement:null;while(c&&!c.contains(side))c=c.parentElement;
    const a=c&&[...c.children].find(e=>e.contains(side)),b=c&&[...c.children].find(e=>e.contains(main));
    if(!a||!b||a===b){if(st.set.length)clean();return}
    if(a===st.a&&b===st.b)return;
    clean();st.a=a;st.b=b;
    put(a,'display','none');put(b,'flex','1 1 100%');put(b,'width','100%');put(b,'max-width','none');
    for(let e=c;e&&e!==document.documentElement;e=e.parentElement)put(e,'min-width','0');
  };
  if(!st.obs){st.obs=new MutationObserver(()=>{if(!st.t)st.t=setTimeout(()=>{st.t=0;st.fit()},150)});st.obs.observe(document.documentElement,{childList:true,subtree:true})}
  fit()})`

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
	u := waChatURL(phone)
	if p.wv == nil || !waOwn(p.wv.str(wvGetSource)) || p.wv.str(wvGetSource) == "about:blank" {
		p.url = u // страница ещё не открывалась: откроется сразу с этим чатом
		h.navigate(p, u)
		return
	}
	b, _ := json.Marshal(phone)
	p.chat++
	n := p.chat
	h.exec(p, waChatJS+"("+string(b)+")", func(res string) {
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
		h.exec(p, waOneJS+"("+on+")", nil)
	}
}
