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

// waOneJS: в «Лидах» из чата клиента не выйти (Илияр, 19.12.2026: «нажал Esc, и она вышла с чата»).
//   - прячем всё, что слева от чата: список чатов, полосу значков, выезжающие слева окна. Панель справа (данные
//     контакта, поиск) и окна поверх страницы остаются;
//   - Esc чат не закрывает; окно, просмотр фото или меню — закрывает, как обычно;
//   - закрыли чат через меню — он сам открывается снова (phone).
//
// Пока чат не открыт (или WhatsApp просит войти), ничего не прячем — иначе было бы пусто. on=false — всё как было.
const waOneJS = `((on,phone,open)=>{
  const st=window.__qoldauOne||(window.__qoldauOne={set:[],had:false,tries:0});st.on=on;st.open=open;
  if(st.phone!==phone){st.phone=phone;st.had=false;st.tries=0}
  const has=(e,k)=>st.set.some(x=>x[0]===e&&x[1]===k);
  const put=(e,k,v)=>{if(!has(e,k))st.set.push([e,k]);if(e.style.getPropertyValue(k)!==v)e.style.setProperty(k,v,'important')};
  const clean=()=>{for(const [e,k] of st.set)e.style.removeProperty(k);st.set=[]};
  const fit=st.fit=()=>{
    const side=document.querySelector('#side')||document.querySelector('#pane-side'),main=document.querySelector('#main');
    if(!st.on){if(st.set.length)clean();return}
    if(!main){
      if(st.set.length)clean();
      // чат был открыт и пропал — открываем снова; не больше трёх раз подряд (номер мог не открыться)
      if(side&&st.had&&st.phone&&st.tries<3&&!st.back){st.back=setTimeout(()=>{st.back=0;if(st.on&&!document.querySelector('#main')){st.tries++;if(st.open(st.phone)!=='in')location.href=location.origin+'/send?phone='+st.phone}},350)}
      return;
    }
    st.had=true;clearTimeout(st.calm);st.calm=setTimeout(()=>{if(document.querySelector('#main'))st.tries=0},4000);
    if(!side)return;
    let c=main.parentElement;while(c&&!c.contains(side))c=c.parentElement;
    const a=c&&[...c.children].find(e=>e.contains(side)),b=c&&[...c.children].find(e=>e.contains(main));
    if(!a||!b||a===b)return;
    put(a,'display','none');put(b,'flex','1 1 100%');put(b,'width','100%');put(b,'max-width','none');
    for(let e=b;e.parentElement&&e!==document.body;e=e.parentElement){
      if(e!==b)put(e,'min-width','0');
      for(const x of e.parentElement.children){
        if(x===e||/^(SCRIPT|STYLE|LINK)$/.test(x.tagName)||has(x,'display'))continue;
        const r=x.getBoundingClientRect();
        if(r.width>0&&r.height>innerHeight*.4&&r.left<innerWidth*.3&&r.right<innerWidth-8)put(x,'display','none');
      }
    }
  };
  if(!st.obs){
    st.obs=new MutationObserver(()=>{if(!st.t)st.t=setTimeout(()=>{st.t=0;st.fit()},120)});st.obs.observe(document.documentElement,{childList:true,subtree:true});
    window.addEventListener('resize',()=>{if(st.on){clean();fit()}});
    window.addEventListener('keydown',e=>{
      if(!st.on||!document.querySelector('#main'))return;
      const over=document.querySelector('[role=dialog],[aria-modal=true],[role=menu],[data-animate-modal-popup],[data-animate-media-viewer],[data-animate-dropdown-item]');
      const leave=e.key==='Escape'&&!over||e.ctrlKey&&e.altKey&&(e.key==='Tab'||e.key==='Backspace'); // следующий чат, удалить чат
      if(leave){e.preventDefault();e.stopImmediatePropagation()}
    },true);
  }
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
	defer h.waOne(p) // «чат закрылся — открыть снова» теперь про этого клиента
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
		ph, _ := json.Marshal(p.phone)
		h.exec(p, waOneJS+"("+on+","+string(ph)+","+waChatJS+")", nil)
	}
}
