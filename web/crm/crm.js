{
const $=s=>document.querySelector(s);
const $$=s=>[...document.querySelectorAll(s)];
const esc=v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const COLS=['clients','deals','tasks','companies','notes','settings','products','files'];
const S={audit:new Map,trash:new Map};for(const k of COLS)S[k]=new Map;
const ALLC=[...COLS,'audit','trash'];
const loaded=new Set;
const pref=(k,d)=>{try{return localStorage.getItem(k)??d}catch(e){return d}};
const setPref=(k,v)=>{try{localStorage.setItem(k,v)}catch(e){}};
let db=null,mode='wait',q='',mf='',view='desk',dview=pref('crm-dview','board'),period=pref('crm-period','all'),tf=pref('crm-tf','open'),tv=pref('crm-tv','list'),wk=0,cur=pref('crm-cur','₸'),dr=null,undoFn=null,toastT=0,setupDirty=false,sidePending=false,draft=null;
const sel=new Set;let lastIds=[];
let sortK={},fTag='',fSrc='',fMin='',fStar=false,ksort=pref('crm-ksort','upd');
let cseg='',pFrom='',pTo='',ctab='',pcat='',plow=false,moOff=0,pendingOpen=null,docKind='';
const APP_URL=window.QOLDAU_EMBED?location.origin+location.pathname:'https://claude.ai/artifact/EkVS6R8ZUbTfZUMM3HEaHp';
const EMB=!!window.QOLDAU_EMBED;
// внутри программы Qoldau данные лежат на её сервере, а не «в базе этой страницы»
if(EMB){const f=document.getElementById('ft');if(f)f.textContent=window.QOLDAU_DEMO?'Демо: данные живут только в этой вкладке и пропадут после перезагрузки.':'Данные CRM хранятся на сервере программы Qoldau и попадают в её резервные копии.'}
const DEF_CONTRACT=`ДОГОВОР № {номер}
г. ____________                                                    {дата}

{продавец}, БИН {бин}, в лице руководителя {руководитель}, именуемое в дальнейшем «Поставщик», с одной стороны, и {покупатель}, БИН/ИИН {бин_покупателя}, именуемое в дальнейшем «Покупатель», с другой стороны, заключили настоящий договор о нижеследующем.

1. ПРЕДМЕТ ДОГОВОРА
1.1. Поставщик обязуется передать (оказать), а Покупатель — принять и оплатить следующие товары (услуги):
{товары}
1.2. Общая сумма договора составляет {сумма}.

2. ПОРЯДОК РАСЧЁТОВ
2.1. Покупатель оплачивает счёт Поставщика в течение 5 (пяти) банковских дней с даты его выставления.
2.2. Оплата производится безналичным переводом на расчётный счёт Поставщика.

3. СРОКИ И УСЛОВИЯ ПОСТАВКИ
3.1. Поставка (оказание услуг) осуществляется в течение ___ рабочих дней с момента оплаты.

4. ОТВЕТСТВЕННОСТЬ СТОРОН
4.1. Стороны несут ответственность в соответствии с законодательством Республики Казахстан.

5. СРОК ДЕЙСТВИЯ
5.1. Договор вступает в силу с момента подписания и действует до полного исполнения обязательств.

6. РЕКВИЗИТЫ И ПОДПИСИ СТОРОН
Поставщик: {продавец}, БИН {бин}, {адрес}, {банк}, ИИК {иик}, БИК {бик}, Кбе {кбе}
_______________ / {руководитель}

Покупатель: {покупатель}, БИН/ИИН {бин_покупателя}, {адрес_покупателя}
_______________ / ____________`;
const VAT={'':'Без НДС',inc:'НДС 12% включён в цену',add:'НДС 12% сверху'};

const VIEWS={desk:'Рабочий стол',deals:'Сделки',chats:'Чаты',contacts:'Контакты',companies:'Компании',tasks:'Задачи',products:'Товары',analytics:'Аналитика',admin:'Управление',setup:'Настройки'};
const DEF_ST=[{id:'inbox',name:'Неразобранное',color:'#8fd3ff'},{id:'new',name:'Первичный контакт',color:'#7fb2ff',autoText:'Связаться с клиентом',autoType:'call',autoDays:0},{id:'talk',name:'Переговоры',color:'#ffd27a'},{id:'offer',name:'Принимают решение',color:'#c6a6ff',autoText:'Уточнить решение по предложению',autoType:'call',autoDays:2},{id:'contract',name:'Согласование договора',color:'#ff9fb8'}];
const WON={id:'won',name:'Успешно реализовано',color:'#7ee0b0'},LOST={id:'lost',name:'Закрыто и не реализовано',color:'#7d8fa3'};
const DEF_LOSS=['Дорого','Выбрали конкурента','Нет бюджета','Не выходит на связь','Неактуально'];
const DEF_TPL=[
  {name:'Приветствие',text:'Здравствуйте, {имя}! Меня зовут {менеджер}. Подготовил(а) для вас предложение по «{сделка}» на сумму {сумма}. Когда удобно обсудить?'},
  {name:'Напоминание',text:'Здравствуйте, {имя}! Напоминаю о нашей договорённости по «{сделка}». Подскажите, когда вам удобно продолжить?'},
  {name:'Спасибо за покупку',text:'{имя}, спасибо за покупку! Если появятся вопросы — пишите, всегда на связи. {менеджер}'}];
const SRC={'':'—',site:'Сайт',call:'Входящий звонок',wa:'WhatsApp',ig:'Instagram',tg:'Telegram',tt:'TikTok',fb:'Facebook',th:'Threads',ref:'Рекомендация',ads:'Реклама',event:'Выставка / встреча',social:'Соцсети',other:'Другое'};
const CST={lead:'Лид',client:'Клиент',archive:'Архив'};
const TT={task:'Задача',call:'Звонок',meet:'Встреча',mail:'Письмо'};
const FT={text:'Текст',number:'Число',date:'Дата',select:'Список'};
const ENT={deals:'Сделки',clients:'Контакты',companies:'Компании'};
const WD=['Пн','Вт','Ср','Чт','Пт','Сб','Вс'];

const pad=n=>String(n).padStart(2,'0');
const ymd=d=>d.getFullYear()+'-'+pad(d.getMonth()+1)+'-'+pad(d.getDate());
const today=()=>ymd(new Date());
const addDays=n=>{const d=new Date();d.setDate(d.getDate()+n);return ymd(d)};
const uid=()=>Date.now().toString(36)+Math.random().toString(36).slice(2,8);
const money=n=>Math.round(+n||0).toLocaleString('ru-RU')+' '+cur;
const fdate=s=>{if(!s)return'';const p=String(s).split('-');return p.length===3?`${p[2]}.${p[1]}.${p[0]}`:s};
const fstamp=t=>{if(!t)return'';const d=new Date(t);return `${pad(d.getDate())}.${pad(d.getMonth()+1)}.${d.getFullYear()} ${pad(d.getHours())}:${pad(d.getMinutes())}`};
const col_=c=>/^#[0-9a-f]{6}$/i.test(String(c||''))?c:'#8fd3ff';
const has=(...xs)=>!q||xs.flat().some(x=>String(x??'').toLowerCase().includes(q));
const cfv=r=>Object.keys(r).filter(k=>k.startsWith('cf_')).map(k=>r[k]);
const byM=r=>!mf||(mf==='__none'?!r.manager:(r.manager||'')===mf);
const mfM=()=>mf&&mf!=='__none'?mf:'';
const lineT=x=>(+x.qty||0)*(+x.price||0)*(1-Math.min(100,Math.max(0,+x.disc||0))/100);
const calc=d=>{const it=Array.isArray(d.items)?d.items:[];const sub=it.reduce((s,x)=>s+lineT(x),0);const disc=sub*Math.min(100,Math.max(0,+d.discount||0))/100;let total=sub-disc,vat=0;if(d.vat==='add'){vat=total*.12;total+=vat}else if(d.vat==='inc')vat=total*12/112;return {sub,disc,vat,total:Math.round(total)}};
const ksortFn=(x,y)=>(y.star?1:0)-(x.star?1:0)||(ksort==='amount'?(+y.amount||0)-(+x.amount||0):ksort==='created'?(y.created||0)-(x.created||0):ksort==='close'?String(x.closeDate||'9').localeCompare(String(y.closeDate||'9')):(y.updated||0)-(x.updated||0));
function srt(v,rows,acc,dk,dd){const s=sortK[v]||{k:dk,d:dd};const f=acc[s.k]||acc[dk];return rows.sort((a,b)=>{const x=f(a),y=f(b);return (typeof x==='number'&&typeof y==='number'?x-y:String(x).localeCompare(String(y),'ru'))*s.d})}
const th=(v,k,l,c,dk,dd)=>{const s=sortK[v]||{k:dk,d:dd};return `<th${c?` class="${c}"`:''}><button class="nm" style="font-weight:400;color:inherit" data-act="sort" data-v="${v}" data-k="${k}" data-dk="${dk}" data-dd="${dd}">${l}${s.k===k?(s.d>0?' ↑':' ↓'):''}</button></th>`};
const tags=r=>String(r.tags||'').split(',').map(s=>s.trim()).filter(Boolean);
const tagHtml=r=>{const t=tags(r);return t.length?`<div class="tags">${t.map(x=>`<span class="tag">${esc(x)}</span>`).join('')}</div>`:''};
const st=t=>{$('#st').textContent=t};
const vals=k=>[...S[k].values()];
const sum=a=>a.reduce((s,d)=>s+(+d.amount||0),0);
const digits=p=>{let d=String(p||'').replace(/\D/g,'');if(d.length===11&&d[0]==='8')d='7'+d.slice(1);if(d.length===10)d='7'+d;return d};
const opts=o=>Object.entries(o).map(([v,n])=>`<option value="${esc(v)}">${esc(n)}</option>`).join('');
const figs=a=>`<div class="figs">${a.map(([b,s,c])=>`<div class="${c||''}"><b>${esc(b)}</b><span>${esc(s)}</span></div>`).join('')}</div>`;

/* ---- настройки и воронки ---- */
const pipe=()=>S.settings.get('pipeline')||{};
const pipes=()=>{const p=pipe();if(Array.isArray(p.pipes)&&p.pipes.length)return p.pipes;return [{id:'main',name:'Основная воронка',stages:Array.isArray(p.stages)&&p.stages.length?p.stages:DEF_ST}]};
let curPipe=pref('crm-pipe','');
const cp=()=>pipes().some(p=>p.id===curPipe)?curPipe:pipes()[0].id;
const pipeOf=d=>pipes().some(p=>p.id===d.pipe)?d.pipe:pipes()[0].id;
const pName=id=>(pipes().find(p=>p.id===id)||pipes()[0]).name;
const openSt=pid=>{const p=pipes().find(x=>x.id===(pid||cp()))||pipes()[0];return Array.isArray(p.stages)&&p.stages.length?p.stages:DEF_ST};
const allSt=pid=>[...openSt(pid),WON,LOST];
const stOf=d=>{const p=pipeOf(d);return allSt(p).some(s=>s.id===d.stage)?d.stage:openSt(p)[0].id};
const stObj=(id,pid)=>allSt(pid).find(s=>s.id===id)||openSt(pid)[0];
const lossList=()=>{const l=pipe().loss;return Array.isArray(l)&&l.length?l:DEF_LOSS};
const tpls=()=>{const t=pipe().tpl;return Array.isArray(t)?t:DEF_TPL};
const cfs=col=>{const f=(pipe().fields||{})[col];return Array.isArray(f)?f:[]};
const planArr=()=>Array.isArray(pipe().plan)?pipe().plan:[];
const isOpen=d=>{const s=stOf(d);return s!=='won'&&s!=='lost'};
const pipeSel=()=>pipes().length>1?`<select id="pp" aria-label="Воронка">${pipes().map(p=>`<option value="${esc(p.id)}">${esc(p.name)}</option>`).join('')}</select>`:'';

const coName=id=>{const c=S.companies.get(id);return c?c.name:''};
const cCompany=c=>coName(c.companyId)||c.company||'';
const cname=id=>{const c=S.clients.get(id);return c?c.name:''};
const dname=id=>{const d=S.deals.get(id);return d?d.title:''};
const pname=id=>{const p=S.products.get(id);return p?p.name:''};
const refName=ref=>{const [c,i]=String(ref||'').split('/');return c==='deals'?dname(i):c==='clients'?cname(i):c==='companies'?coName(i):''};
const mgrs=()=>[...new Set(['clients','deals','tasks','companies'].flatMap(k=>vals(k).map(r=>String(r.manager||'').trim())).concat(planArr().map(p=>p.m)).filter(Boolean))].sort((a,b)=>a.localeCompare(b,'ru'));
const inPeriod=d=>{if(period==='all')return true;const c=d.created||0;const n=new Date();
  if(period==='custom'){const a=pFrom?new Date(pFrom+'T00:00:00').getTime():0,b=pTo?new Date(pTo+'T00:00:00').getTime()+864e5:Infinity;return c>=a&&c<b}
  if(period==='month')return c>=new Date(n.getFullYear(),n.getMonth(),1).getTime();
  if(period==='30')return c>=Date.now()-30*864e5;
  if(period==='7')return c>=Date.now()-7*864e5;return true};
const daysOn=d=>Math.floor((Date.now()-(d.stageAt||d.created||Date.now()))/864e5);

/* ---- хранение ---- */
const LK='crm-local-v1';
function loadLocal(){try{const o=JSON.parse(localStorage.getItem(LK)||'{}');for(const k of ALLC)for(const r of o[k]||[])S[k].set(r.id,r)}catch(e){}}
function saveLocal(){try{const o={};for(const k of ALLC)o[k]=vals(k);localStorage.setItem(LK,JSON.stringify(o))}catch(e){}}
async function put(col,r,quiet){
  const old=S[col].get(r.id);
  const noR=!!r._noRules;r={...r,updated:Date.now()};delete r._noRules;
  if(ME.id){if(!old&&!r.by)r.by=ME.id;r.updBy=ME.id}
  S[col].set(r.id,r);if(!quiet)render();
  if(AUD_COLS[col]&&!IMPORTING)auditChange(col,old,r);
  if(col==='deals'&&!old&&!noR&&!IMPORTING)setTimeout(()=>{const x=S.deals.get(r.id);if(x)runRules('new',x)},60);
  if(mode==='db'){try{await db.doc(col+'/'+r.id).set(r)}catch(e){toast('Не удалось сохранить: '+(e&&e.message||e))}}
  else saveLocal();
}
const PROTECT=['deals','clients','companies','products'];
const canDel=col=>!PROTECT.includes(col)||can('delete');
async function putX(col,r){S[col].set(r.id,r);if(mode==='db'){try{await db.doc(col+'/'+r.id).set(r)}catch(e){}}else saveLocal()}
async function delX(col,id){S[col].delete(id);if(mode==='db'){try{await db.doc(col+'/'+id).delete()}catch(e){}}else saveLocal()}
async function delMany(col,ids){
  if(!canDel(col)){toast('Удалять могут руководитель и администратор');return}
  const rs=ids.map(i=>S[col].get(i)).filter(Boolean);if(!rs.length)return;
  for(const r of rs)S[col].delete(r.id);render();
  const tids=[];
  if(col!=='files')for(const r of rs){const t={id:'t'+uid(),col,rid:r.id,data:r,at:Date.now(),by:ME.id||''};tids.push(t.id);putX('trash',t)}
  if(mode==='db'){for(const r of rs){try{await db.doc(col+'/'+r.id).delete()}catch(e){toast('Не удалось удалить');return}}}
  else saveLocal();
  if(AUD_COLS[col])audit('delete',rs.length>1?`Удалено (${AUD_COLS[col].toLowerCase()}): ${rs.length} — ${rs.slice(0,5).map(recTitle).join(', ')}`:`${AUD_COLS[col]} ${audV(col,'удалена','удалён')}: ${recTitle(rs[0])}`);
  toast(rs.length>1?`Удалено: ${rs.length} · в корзине`:'Удалено · в корзине',()=>{rs.forEach(r=>putX(col,r));tids.forEach(t=>delX('trash',t));audit('restore','Отменено удаление: '+rs.map(recTitle).slice(0,5).join(', '));render()});
}
const del=(col,id)=>delMany(col,[id]);
const log=(ref,text,type)=>put('notes',{id:uid(),ref,type:type||'event',text,at:Date.now()},true);
function sub(col){
  db.collection(col).onSnapshot(snap=>{
    const m=new Map;
    for(const d of snap.docs){const v=d.data();const id=v.id||d.id;m.set(id,{...v,id})}
    // новая заявка из соцсетей, назначенная мне (руководителю — любая): всплывающее сообщение
    if(col==='deals'&&loaded.has('deals')){const fresh=[...m.values()].filter(d=>d.lead&&!S.deals.has(d.id)&&(d.created||0)>Date.now()-10*60000&&(role()!=='manager'||d.manager===myMgr()));
      if(fresh.length){const d=fresh[0];setTimeout(()=>toast(`Новая заявка${fresh.length>1?' ('+fresh.length+')':''}: ${d.title}${d.manager?' → '+d.manager:''}`),0);try{if(document.hidden&&window.Notification&&Notification.permission==='granted')new Notification('Новая заявка',{body:d.title})}catch(e){}}}
    S[col]=m;
    if(!(snap.metadata&&snap.metadata.fromCache))loaded.add(col);
    if(loaded.size===COLS.length){clearTimeout(timer);st('Общая база · сохраняется автоматически')}
    render();
  },err=>st('Ошибка базы: '+(err&&err.message||err)));
}

/* ---- общая отрисовка ---- */
function render(){
  if(!viewOk(view)){view='desk';try{history.replaceState(null,'','#desk')}catch(e){}}
  const T=today();
  const due=vals('tasks').filter(t=>!t.done&&byM(t)&&t.due&&t.due<=T).length;
  document.body.dataset.role=role();if(role()==='manager'&&team().ownOnly&&myMgr()){mf=myMgr();$('#mf').disabled=true}else $('#mf').disabled=false;
  $('#nav').innerHTML=Object.entries(VIEWS).filter(([k])=>viewOk(k)).map(([k,n])=>`<a href="#${k}" class="${k===view?'on':''}">${n}${k==='tasks'&&due?`<i>${due}</i>`:''}${k==='chats'&&waUnread?`<i>${waUnread}</i>`:''}</a>`).join('');
  const ms=mgrs();if(mfM()&&!ms.includes(mf))ms.push(mf);
  const mo='<option value="">Все ответственные</option><option value="__none">Без ответственного</option>'+ms.map(m=>`<option value="${esc(m)}">${esc(m)}</option>`).join('');
  if($('#mf').dataset.o!==mo){$('#mf').innerHTML=mo;$('#mf').dataset.o=mo;$('#mf').value=mf}
  $('#mf').style.display=ms.length?'':'none';
  if(view==='setup'){if(!setupDirty)renderSetup()}
  else ({admin:renderAdmin,desk:renderDesk,deals:renderDeals,chats:renderChats,contacts:renderContacts,companies:renderCompanies,tasks:renderTasks,products:renderProducts,analytics:renderAnalytics})[view]();
  if(dr&&!dr.isNew)renderSide();
  if(pendingOpen)tryOpen();
  runIdle();prune();bdTasks();
}
const ready=()=>mode==='local'||loaded.size===COLS.length;
const periodSel=()=>`<select id="per" aria-label="Период"><option value="all">За всё время</option><option value="7">7 дней</option><option value="30">30 дней</option><option value="month">Этот месяц</option><option value="custom">Свой период</option></select>${period==='custom'?`<input type="date" id="pf" value="${esc(pFrom)}" aria-label="С даты" style="width:auto"><input type="date" id="pt" value="${esc(pTo)}" aria-label="По дату" style="width:auto">`:''}`;
function nextTask(id,key){return vals('tasks').filter(t=>!t.done&&t[key]===id).sort((a,b)=>(a.due||'9')<(b.due||'9')?-1:1)[0]}
const emptyBox=()=>ready()&&!S.deals.size&&!S.clients.size&&!S.tasks.size&&!q?`<div class="empty"><h2>Начните с первой сделки</h2><p>Добавьте сделку или контакт кнопками сверху.${EMB?'</p>':' Можно загрузить пример: компании, контакты, товары, сделки, задачи и историю — и удалить его, когда разберётесь.</p><button data-act="sample">Загрузить пример</button>'}</div>`:'';

/* ---- рабочий стол ---- */
function renderDesk(){
  const T=today(),n=new Date(),m0=new Date(n.getFullYear(),n.getMonth(),1).getTime();
  const ds=vals('deals').filter(byM),tk=vals('tasks').filter(t=>byM(t)&&!t.done);
  const late=tk.filter(t=>t.due&&t.due<T),tod=tk.filter(t=>t.due===T);
  const wonM=ds.filter(d=>stOf(d)==='won'&&(d.closedAt||d.updated||0)>=m0);
  const newM=ds.filter(d=>(d.created||0)>=m0);
  const pl=planArr(),pt=+pipe().planTotal||0;
  const planOf=m=>+((pl.find(p=>p.m===m)||{}).v)||0;
  const bdays=vals('clients').filter(byM).map(c=>{const p=String(c.birthday||'').split('-');if(p.length!==3)return null;const n0=new Date();n0.setHours(0,0,0,0);let d=new Date(n0.getFullYear(),+p[1]-1,+p[2]);if(d<n0)d=new Date(n0.getFullYear()+1,+p[1]-1,+p[2]);const k=Math.round((d-n0)/864e5);return k<=7?{c,k}:null}).filter(Boolean).sort((a,b)=>a.k-b.k);
  const planTotal=mfM()?planOf(mfM()):(pt||pl.reduce((s,p)=>s+(+p.v||0),0));
  const fact=sum(wonM);
  const noTask=ds.filter(d=>isOpen(d)&&!nextTask(d.id,'deal')).sort((a,b)=>(+b.amount||0)-(+a.amount||0));
  const stale=ds.filter(d=>isOpen(d)&&daysOn(d)>=7).sort((a,b)=>daysOn(b)-daysOn(a));
  const evs=vals('notes').filter(x=>x.type!=='event'||true).sort((a,b)=>(b.at||0)-(a.at||0)).slice(0,10);
  const people=[...new Set([...pl.map(p=>p.m),...wonM.map(d=>d.manager).filter(Boolean)])].filter(m=>!mfM()||m===mfM());
  const dl=(xs,extra)=>xs.slice(0,8).map(d=>`<li style="grid-template-columns:minmax(0,1fr) auto;padding:8px 12px"><div class="t" data-act="open" data-col="deals" data-id="${esc(d.id)}"><div>${esc(d.title)}</div><div class="m">${esc([cname(d.client),stObj(stOf(d),pipeOf(d)).name].filter(Boolean).join(' · '))}</div></div><span class="m">${esc(extra(d))}</span></li>`).join('');
  $('#main').innerHTML=emptyBox()+figs([
    [late.length+tod.length,late.length?`Задач на сегодня · ${late.length} просрочено`:'Задач на сегодня',late.length?'hot':''],
    [newM.length,'Новых сделок за месяц'],
    [money(fact),'Продажи за месяц'],
    [planTotal?Math.round(fact/planTotal*100)+'%':'—',planTotal?'Плана '+money(planTotal):'План не задан'],
    [noTask.length,'Сделок без задач',noTask.length?'hot':''],...(waState==='ok'?[[waUnread,'Непрочитанных в WhatsApp',waUnread?'hot':'']]:[])
  ])+`<div class="an">${bossBox()}${recentBox()}
    <div class="box"><div class="gh"><h3 style="margin:0">Задачи на сегодня</h3><button class="ic" data-act="new" data-col="tasks">+ Задача</button></div><ul class="tl">${[...late,...tod].map(t=>taskLi(t,T)).join('')||'<li style="display:block;padding:10px 14px" class="m">На сегодня всё сделано</li>'}</ul></div>
    <div class="box"><h3>План продаж на месяц</h3>${planTotal||people.length?`<div class="hb">${[...(mfM()?[]:[['Весь отдел',fact,planTotal]]),...people.map(m=>[m,sum(wonM.filter(d=>d.manager===m)),planOf(m)])].map(([nm,f,p])=>`<span>${esc(nm)}</span><div class="tr"><i style="width:${p?Math.min(100,f/p*100):0}%;--c:${p&&f>=p?'var(--ok)':'var(--acc)'}"></i></div><span class="rt">${esc(money(f))}<span class="m"> / ${p?esc(money(p)):'без плана'}</span></span>`).join('')}</div>`:'<p class="m">Задайте план в разделе <a href="#setup" style="color:var(--sky)">Настройки</a>.</p>'}</div>
    <div class="box"><h3>Сделки без задач</h3><ul class="tl">${dl(noTask,d=>money(d.amount))||'<li style="display:block;padding:10px 14px" class="m">У всех сделок есть задачи</li>'}</ul></div>
    <div class="box"><h3>Давно без движения</h3><ul class="tl">${dl(stale,d=>daysOn(d)+' дн. на этапе')||'<li style="display:block;padding:10px 14px" class="m">Нет сделок, застрявших дольше недели</li>'}</ul></div>
    <div class="box"><h3>Дни рождения на неделе</h3><ul class="tl">${bdays.map(({c,k})=>`<li style="grid-template-columns:minmax(0,1fr) auto;padding:8px 12px"><div class="t" data-act="open" data-col="clients" data-id="${esc(c.id)}"><div>${esc(c.name)}</div><div class="m">${esc(fdate(c.birthday).slice(0,5))}${c.phone?' · '+esc(c.phone):''}</div></div><span class="m ${k?'':'warn'}">${k?'через '+k+' дн.':'сегодня'}</span></li>`).join('')||'<li style="display:block;padding:10px 14px" class="m">В ближайшие 7 дней дней рождения нет</li>'}</ul></div>
    <div class="box"><h3>Последние события</h3><div class="feed" style="margin:0">${evs.map(x=>{const [c,i]=String(x.ref||'').split('/');return `<div class="ev ${esc(x.type||'event')}"><div class="m">${esc(fstamp(x.at))}${S[c]&&S[c].has(i)?` · <button class="nm" style="font-weight:400" data-act="open" data-col="${esc(c)}" data-id="${esc(i)}">${esc(refName(x.ref))}</button>`:''}</div><div class="x">${esc(x.text)}</div></div>`}).join('')||'<p class="m">Пока нет событий</p>'}</div></div>
  </div>`;
}

/* ---- сделки ---- */
function renderDeals(){
  const T=today(),P=cp();
  const all=vals('deals').filter(d=>byM(d)&&inPeriod(d)&&pipeOf(d)===P);
  const deals=all.filter(d=>has(d.title,cname(d.client),coName(d.companyId),d.note,d.manager,d.tags,SRC[d.source],cfv(d))&&(!fSrc||(d.source||'')===fSrc)&&(!fTag||tags(d).includes(fTag))&&(!fMin||(+d.amount||0)>=+fMin)&&(!fStar||d.star));
  const open=all.filter(isOpen),won=all.filter(d=>stOf(d)==='won'),lost=all.filter(d=>stOf(d)==='lost');
  const noTask=open.filter(d=>!nextTask(d.id,'deal')).length;
  let h=emptyBox();
  h+=`<div class="bar2"><div class="g">${pipes().map(p=>`<button data-act="pipe" data-v="${esc(p.id)}" class="${p.id===P?'on':''}">${esc(p.name)}</button>`).join('')}</div><a href="#setup" class="m" style="color:var(--sky)">Настроить воронки</a></div>`;
  h+=figs([[money(sum(open)),`В работе · ${open.length}`],[money(sum(won)),`Успешно · ${won.length}`],[won.length+lost.length?Math.round(won.length/(won.length+lost.length)*100)+'%':'—','Конверсия закрытых'],[won.length?money(sum(won)/won.length):'—','Средний чек'],[noTask,'Сделок без задач',noTask?'hot':'']]);
  h+=`<div class="bar2"><div class="g"><button data-act="dview" data-v="board" class="${dview==='board'?'on':''}">Воронка</button><button data-act="dview" data-v="list" class="${dview==='list'?'on':''}">Список</button></div><div class="g">${dview==='list'?'<button class="ghost" data-act="csv-deals">Копировать CSV</button>':''}<button class="ghost" data-act="imp2" data-e="deals">Перенос из amoCRM / Bitrix24</button>${periodSel()}</div></div>`;
  const allTags=[...new Set(vals('deals').flatMap(tags))].sort((a,b)=>a.localeCompare(b,'ru'));
  h+=`<div class="bar2"><div class="g"><select id="fsrc" aria-label="Источник">${opts({'':'Все источники',...Object.fromEntries(Object.entries(SRC).filter(([k])=>k))})}</select>${allTags.length?`<select id="ftag" aria-label="Тег"><option value="">Все теги</option>${allTags.map(t=>`<option value="${esc(t)}">${esc(t)}</option>`).join('')}</select>`:''}<input id="fmin" type="number" min="0" placeholder="Бюджет от" aria-label="Бюджет от" style="width:150px" value="${esc(fMin)}"><button data-act="fstar" class="${fStar?'on':''}">★ Избранные</button>${fSrc||fTag||fMin||fStar?'<button class="ghost" data-act="freset">Сбросить фильтры</button>':''}</div>${dview==='board'?`<select id="ksort" aria-label="Сортировка карточек"><option value="upd">Сначала изменённые</option><option value="amount">По бюджету</option><option value="created">Сначала новые</option><option value="close">По дате закрытия</option></select>`:''}</div>`;
  if(dview==='board'){
    h+=`<div class="scroll"><div id="board">${allSt(P).map((s,i,a)=>{
      const ds=deals.filter(d=>stOf(d)===s.id).sort(ksortFn);
      return `<section class="col" data-stage="${esc(s.id)}" style="--c:${col_(s.color)}"><header><div><b>${esc(s.name)}</b><span>${ds.length} · ${esc(money(sum(ds)))}</span></div>${s.id!=='won'&&s.id!=='lost'?`<button class="ic ghost" data-act="new" data-col="deals" data-stage="${esc(s.id)}" aria-label="Новая сделка на этапе">+</button>`:''}</header><div class="cards">${
        ds.map(d=>{const t=nextTask(d.id,'deal');const op=isOpen(d);const si=a.findIndex(x=>x.id===stOf(d));const dn=daysOn(d);
          return `<article class="card" draggable="true" data-id="${esc(d.id)}"><button class="ic ghost" data-act="star" data-id="${esc(d.id)}" aria-label="Избранное" style="float:right;min-height:28px;min-width:28px;padding:0;border:0;color:${d.star?'var(--wa)':'var(--mu)'}">${d.star?'★':'☆'}</button><h4 data-act="open" data-col="deals" data-id="${esc(d.id)}">${esc(d.title)}${bossCnt(d.id)?` <span class="bossb" title="Комментарий руководителя">💬 ${bossCnt(d.id)}</span>`:''}</h4>${d.client||d.companyId?`<div class="m">${esc([cname(d.client),coName(d.companyId)].filter(Boolean).join(' · '))}</div>`:''}<div class="a">${esc(money(d.amount))}</div>${d.closeDate&&op?`<div class="m ${d.closeDate<T?'late':''}">Закрытие: ${esc(fdate(d.closeDate))}</div>`:''}${tagHtml(d)}${op&&dn>=3?`<div class="m ${dn>=7?'warn':''}">${dn} дн. на этапе</div>`:''}<div class="r"><span class="m">${op?(t?`<span class="${t.due&&t.due<T?'late':''}">${esc(TT[t.type]||'Задача')}${t.due?' · '+esc(t.due===T?'сегодня':fdate(t.due)):''}</span>`:'<span class="warn">Нет задач</span>'):esc(d.manager||'')}</span><span>${si>0?`<button class="ic ghost" data-act="mv" data-id="${esc(d.id)}" data-d="-1" aria-label="На предыдущий этап">‹</button>`:''}${si<a.length-1?`<button class="ic ghost" data-act="mv" data-id="${esc(d.id)}" data-d="1" aria-label="На следующий этап">›</button>`:''}</span></div></article>`}).join('')||'<p class="none">Нет сделок</p>'
      }</div></section>`}).join('')}</div></div>`;
  }else{
    const rows=srt('deals',deals,{title:d=>d.title||'',client:d=>cname(d.client),amount:d=>+d.amount||0,stage:d=>allSt(P).findIndex(s=>s.id===stOf(d)),manager:d=>d.manager||'',created:d=>d.created||0},'created',-1);lastIds=rows.map(d=>d.id);
    for(const i of [...sel])if(!S.deals.has(i))sel.delete(i);
    if(sel.size)h+=`<div class="bulk"><b>Выбрано: ${sel.size}</b><select id="bst" aria-label="Новый этап">${opts(Object.fromEntries(allSt(P).map(s=>[s.id,s.name])))}</select><button data-act="b-stage">Сменить этап</button><input id="bmg" list="mgl2" placeholder="Ответственный" aria-label="Новый ответственный" style="width:190px"><datalist id="mgl2">${mgrs().map(m=>`<option value="${esc(m)}">`).join('')}</datalist><button data-act="b-mgr">Назначить</button><input id="btx" placeholder="Текст задачи" aria-label="Задача для выбранных" style="width:200px"><button data-act="b-task">Поставить задачу</button><button class="ghost" data-act="b-del" style="color:var(--pk)">Удалить</button><button class="ghost" data-act="b-clr">Снять выбор</button></div>`;
    h+=`<div class="scroll"><table class="stack"><thead><tr><th><input type="checkbox" id="selall" aria-label="Выбрать все" ${rows.length&&rows.every(d=>sel.has(d.id))?'checked':''}></th>${th('deals','title','Сделка','','created',-1)}${th('deals','client','Контакт','','created',-1)}${th('deals','amount','Бюджет','rt','created',-1)}${th('deals','stage','Этап','','created',-1)}${th('deals','manager','Ответственный','','created',-1)}${th('deals','created','Создана','','created',-1)}</tr></thead><tbody>${rows.map(d=>{const s=stObj(stOf(d),P);return `<tr><td><input type="checkbox" data-sel="${esc(d.id)}" aria-label="Выбрать сделку" ${sel.has(d.id)?'checked':''}></td><td><button class="nm" data-act="open" data-col="deals" data-id="${esc(d.id)}">${esc(d.title)}</button>${tagHtml(d)}</td><td>${esc(cname(d.client))}<div class="m">${esc(coName(d.companyId))}</div></td><td class="rt">${esc(money(d.amount))}</td><td><span class="dot" style="--c:${col_(s.color)}"></span>${esc(s.name)}</td><td>${esc(d.manager||'')}</td><td class="m">${esc(d.created?fstamp(d.created).slice(0,10):'')}</td></tr>`}).join('')||`<tr><td colspan="7" class="m">Сделок нет</td></tr>`}</tbody></table></div>`;
  }
  $('#main').innerHTML=h;$('#per').value=period;$('#fsrc').value=fSrc;if($('#ftag'))$('#ftag').value=fTag;if($('#ksort'))$('#ksort').value=ksort;
}

/* ---- контакты ---- */
function renderContacts(){
  const TM=touchMap(),now=Date.now(),idleD=c=>{const t=TM[c.id]||c.created||0;return t?Math.floor((now-t)/864e5):9999};
  const lazy=c=>c.status!=='archive'&&idleD(c)>=STALE;
  const dups=dupGroups();
  if(ctab==='dups'&&!dups.length)ctab='';
  const cl=vals('clients').filter(c=>byM(c)&&has(c.name,cCompany(c),c.phone,c.phone2,c.tg,c.email,c.note,c.manager,c.position,c.tags,SRC[c.source],cfv(c))&&(ctab!=='lazy'||lazy(c))&&(!cseg||(segMap()[c.id]||{}).s===cseg)).sort((a,b)=>(a.name||'').localeCompare(b.name||'','ru'));
  const nLazy=vals('clients').filter(c=>byM(c)&&lazy(c)).length;
  $('#main').innerHTML=`<div class="bar2"><h2>Контакты · ${cl.length}</h2><div class="g"><button class="${ctab==='lazy'?'on':'ghost'}" data-act="ctab" data-v="lazy">Давно не общались · ${nLazy}</button>${dups.length?`<button class="${ctab==='dups'?'on':'ghost'}" data-act="ctab" data-v="dups">Дубли · ${dups.length}</button>`:''}<select id="cseg" aria-label="Сегмент" style="width:auto"><option value="">Все сегменты</option>${Object.entries(SEG).map(([k,v])=>`<option value="${k}" ${cseg===k?'selected':''}>${esc(v[0])}</option>`).join('')}</select><button class="ghost" data-act="imp">Импорт</button><button class="ghost" data-act="imp2" data-e="clients">Перенос из amoCRM / Bitrix24</button><button class="ghost" data-act="csv">Копировать CSV</button><button data-act="new" data-col="clients">+ Контакт</button></div></div>
  ${ctab==='dups'?dupPanel(dups):''}${ctab==='lazy'?`<p class="m">Контакты, с которыми не было звонков, сообщений, примечаний и выполненных задач ${STALE}+ дней. Архивные не показываются.</p>`:''}
  <div class="scroll"><table class="stack"><thead><tr>${th('contacts','name','Имя','','name',1)}${th('contacts','company','Компания','','name',1)}<th>Телефон и email</th>${th('contacts','status','Статус и источник','','name',1)}${th('contacts','deals','Сделки','rt','name',1)}${th('contacts','touch','Последний контакт','rt','name',1)}${th('contacts','manager','Ответственный','','name',1)}</tr></thead><tbody>${srt('contacts',cl,{name:c=>c.name||'',company:c=>cCompany(c),status:c=>c.status||'',deals:c=>sum(vals('deals').filter(d=>hasCl(d,c.id)&&stOf(d)!=='lost')),touch:c=>-idleD(c),manager:c=>c.manager||''},'name',1).map(c=>{
    const ds=vals('deals').filter(d=>hasCl(d,c.id)&&stOf(d)!=='lost');const dd=idleD(c);
    return `<tr><td><button class="nm" data-act="open" data-col="clients" data-id="${esc(c.id)}">${esc(c.name)}</button>${segChip(c.id)}${c.position?`<div class="m">${esc(c.position)}</div>`:''}${tagHtml(c)}</td><td>${c.companyId&&S.companies.has(c.companyId)?`<button class="nm" style="font-weight:400" data-act="open" data-col="companies" data-id="${esc(c.companyId)}">${esc(coName(c.companyId))}</button>`:esc(c.company||'')}</td><td>${esc(c.phone||'')}<div class="m">${esc(c.email||'')}</div></td><td><span class="chip ${esc(c.status||'lead')}">${esc(CST[c.status]||'Лид')}</span>${c.source&&SRC[c.source]?`<div class="m">${esc(SRC[c.source])}</div>`:''}</td><td class="rt">${ds.length?esc(money(sum(ds)))+`<div class="m">${ds.length} сдел.</div>`:''}</td><td class="rt ${dd>=STALE&&c.status!=='archive'?'late':''}">${dd>=9999?'—':dd===0?'сегодня':dd+' дн. назад'}</td><td>${esc(c.manager||'')}</td></tr>`}).join('')||`<tr><td colspan="7" class="m">${q?'Ничего не найдено':ctab==='lazy'?'Со всеми контактами общались недавно':'Контактов пока нет'}</td></tr>`}</tbody></table></div>`;
}

/* ---- компании ---- */
function renderCompanies(){
  const co=vals('companies').filter(c=>byM(c)&&has(c.name,c.phone,c.email,c.site,c.address,c.bin,c.manager,c.tags,c.note,cfv(c))).sort((a,b)=>(a.name||'').localeCompare(b.name||'','ru'));
  const cdups=dupGroups('companies');if(ctab==='cdups'&&!cdups.length)ctab='';
  $('#main').innerHTML=`<div class="bar2"><h2>Компании · ${co.length}</h2><div class="g">${cdups.length?`<button class="${ctab==='cdups'?'on':'ghost'}" data-act="ctab" data-v="cdups">Дубли · ${cdups.length}</button>`:''}<button data-act="new" data-col="companies">+ Компания</button></div></div>${ctab==='cdups'?dupPanel(cdups,'companies'):''}
  <div class="scroll"><table class="stack"><thead><tr>${th('companies','name','Компания','','name',1)}<th>Контакты</th><th>Телефон и сайт</th>${th('companies','deals','Сделки','rt','name',1)}${th('companies','manager','Ответственный','','name',1)}</tr></thead><tbody>${srt('companies',co,{name:c=>c.name||'',deals:c=>sum(vals('deals').filter(d=>d.companyId===c.id&&stOf(d)!=='lost')),manager:c=>c.manager||''},'name',1).map(c=>{
    const cs=vals('clients').filter(x=>x.companyId===c.id);const ds=vals('deals').filter(d=>d.companyId===c.id&&stOf(d)!=='lost');
    return `<tr><td><button class="nm" data-act="open" data-col="companies" data-id="${esc(c.id)}">${esc(c.name)}</button>${c.bin?`<div class="m">БИН ${esc(c.bin)}</div>`:''}${tagHtml(c)}</td><td>${cs.map(x=>esc(x.name)).join(', ')}</td><td>${esc(c.phone||'')}<div class="m">${esc(c.site||'')}</div></td><td class="rt">${ds.length?esc(money(sum(ds)))+`<div class="m">${ds.length} сдел.</div>`:''}</td><td>${esc(c.manager||'')}</td></tr>`}).join('')||`<tr><td colspan="5" class="m">${q?'Ничего не найдено':'Компаний пока нет'}</td></tr>`}</tbody></table></div>`;
}

/* ---- товары ---- */
function renderProducts(){
  const cats=[...new Set(vals('products').map(p=>String(p.category||'').trim()).filter(Boolean))].sort((a,b)=>a.localeCompare(b,'ru'));
  if(pcat&&!cats.includes(pcat))pcat='';
  const tracked=p=>p.stock!==undefined&&p.stock!==''&&p.stock!==null;
  const low=p=>tracked(p)&&(+p.stock||0)<=(+p.minStock||0);
  const ps=vals('products').filter(p=>has(p.name,p.sku,p.note,p.category)&&(!pcat||p.category===pcat)&&(!plow||low(p)));
  const used=id=>vals('deals').filter(d=>Array.isArray(d.items)&&d.items.some(x=>x.pid===id));
  const stockVal=vals('products').filter(tracked).reduce((s,p)=>s+(+p.stock||0)*(+p.cost||+p.price||0),0);
  $('#main').innerHTML=`<div class="bar2"><h2>Товары и услуги · ${ps.length}</h2><div class="g">${cats.length?`<select id="pcat" aria-label="Категория"><option value="">Все категории</option>${cats.map(c=>`<option value="${esc(c)}">${esc(c)}</option>`).join('')}</select>`:''}<button data-act="plow" class="${plow?'on':''}">Мало на складе · ${vals('products').filter(low).length}</button><button data-act="new" data-col="products">+ Товар</button></div></div>
  ${figs([[vals('products').length,'Позиций в каталоге'],[money(stockVal),'Склад по себестоимости'],[vals('products').filter(low).length,'Заканчиваются',vals('products').some(low)?'hot':'']])}
  <div class="scroll"><table class="stack"><thead><tr>${th('products','name','Название','','name',1)}${th('products','sku','Артикул','','name',1)}${th('products','price','Цена','rt','name',1)}${th('products','stock','Остаток','rt','name',1)}<th class="rt">Продано</th></tr></thead><tbody>${srt('products',ps,{name:p=>p.name||'',sku:p=>p.sku||'',price:p=>+p.price||0,stock:p=>tracked(p)?+p.stock:-1},'name',1).map(p=>{
    const u=used(p.id);const sold=u.filter(d=>stOf(d)==='won').reduce((s,d)=>s+d.items.filter(x=>x.pid===p.id).reduce((a,x)=>a+(+x.qty||0),0),0);
    return `<tr><td><button class="nm" data-act="open" data-col="products" data-id="${esc(p.id)}">${esc(p.name)}</button>${p.category?`<div class="m">${esc(p.category)}</div>`:''}</td><td class="m">${esc(p.sku||'')}</td><td class="rt">${esc(money(p.price))}${p.unit?`<span class="m"> / ${esc(p.unit)}</span>`:''}${+p.price2?`<div class="m">опт ${esc(money(p.price2))}</div>`:''}${+p.cost?`<div class="m">себест. ${esc(money(p.cost))}</div>`:''}</td><td class="rt ${low(p)?'late':''}">${tracked(p)?esc(p.stock)+(p.unit?' '+esc(p.unit):''):'<span class="m">не учитывается</span>'}</td><td class="rt">${sold}${p.unit?' '+esc(p.unit):''}<div class="m">в ${u.length} сдел.</div></td></tr>`}).join('')||`<tr><td colspan="5" class="m">${q||pcat||plow?'Ничего не найдено':'Добавьте товары или услуги — потом их можно добавлять в сделки, и бюджет посчитается сам'}</td></tr>`}</tbody></table></div>`;
  if($('#pcat'))$('#pcat').value=pcat;
}

/* ---- задачи ---- */
function taskLi(t,T){
  const link=t.deal?dname(t.deal):t.client?cname(t.client):'';
  return `<li class="${t.done?'dn':''}"><input type="checkbox" data-act="done" data-id="${esc(t.id)}" ${t.done?'checked':''} aria-label="Выполнено"><div class="t" data-act="open" data-col="tasks" data-id="${esc(t.id)}"><div>${t.prio==='high'?'<span class="ty" style="color:var(--pk);border-color:var(--pk)">Важно</span>':''}<span class="ty">${esc(TT[t.type]||'Задача')}</span>${esc(t.text)}${t.repeat?' <span class="m" title="Повторяется">↻</span>':''}${taskBadges(t)}</div><div class="m">${[t.due?`<span class="${!t.done&&t.due<T?'late':''}">${t.due===T?'сегодня':esc(fdate(t.due))}${t.time?' '+esc(t.time):''}</span>`:'',esc(link),mf?'':esc(t.manager||'')].filter(Boolean).join(' · ')}</div>${t.done&&t.result?`<div class="m">Результат: ${esc(t.result)}</div>`:''}</div><button class="ic ghost" data-act="del" data-col="tasks" data-id="${esc(t.id)}" aria-label="Удалить задачу">✕</button></li>`;
}
function renderTasks(){
  const T=today(),TM=addDays(1);
  const ts=vals('tasks').filter(t=>byM(t)&&has(t.text,cname(t.client),dname(t.deal),t.manager,t.result)&&(tf==='all'||(tf==='done'?t.done:!t.done)))
    .sort((a,b)=>((b.prio==='high')-(a.prio==='high'))||(((a.due||'9')+(a.time||''))<((b.due||'9')+(b.time||''))?-1:1));
  let h=`<div class="bar2"><div class="g"><button data-act="tv" data-v="list" class="${tv==='list'?'on':''}">Список</button><button data-act="tv" data-v="week" class="${tv==='week'?'on':''}">Неделя</button><button data-act="tv" data-v="month" class="${tv==='month'?'on':''}">Месяц</button><select id="tf" aria-label="Фильтр задач"><option value="open">Открытые</option><option value="all">Все</option><option value="done">Выполненные</option></select></div><button data-act="new" data-col="tasks">+ Задача</button></div>`;
  if(tv==='month'){
    const m0=new Date();m0.setHours(12,0,0,0);m0.setDate(1);m0.setMonth(m0.getMonth()+moOff);
    const st0=new Date(m0);st0.setDate(1-((m0.getDay()+6)%7));
    const cells=[...Array(42)].map((_,i)=>{const d=new Date(st0);d.setDate(st0.getDate()+i);return d});
    const MN=['Январь','Февраль','Март','Апрель','Май','Июнь','Июль','Август','Сентябрь','Октябрь','Ноябрь','Декабрь'];
    h+=`<div class="bar2"><div class="g"><button class="ic" data-act="mo" data-d="-1" aria-label="Предыдущий месяц">‹</button><b>${MN[m0.getMonth()]} ${m0.getFullYear()}</b><button class="ic" data-act="mo" data-d="1" aria-label="Следующий месяц">›</button>${moOff?'<button class="ghost" data-act="mo" data-d="0">Сегодня</button>':''}</div><span class="m">Перетащите задачу на другой день, чтобы перенести</span></div>`;
    h+=`<div class="scroll"><div class="month">${WD.map(w=>`<div class="mh">${w}</div>`).join('')}${cells.map(d=>{const k=ymd(d);const xs=ts.filter(t=>t.due===k);return `<div class="mday ${k===T?'today':''} ${d.getMonth()!==m0.getMonth()?'out':''}" data-day="${k}"><div class="gh" style="margin:0"><b>${d.getDate()}</b><button class="ic ghost" data-act="new" data-col="tasks" data-due="${k}" aria-label="Задача на ${fdate(k)}">+</button></div>${xs.slice(0,4).map(t=>`<div class="wt ${t.done?'dn':''} ${t.prio==='high'?'hi':''}" draggable="true" data-tid="${esc(t.id)}" data-act="open" data-col="tasks" data-id="${esc(t.id)}">${esc(t.time?t.time+' ':'')}${esc(t.text)}</div>`).join('')}${xs.length>4?`<span class="m">ещё ${xs.length-4}</span>`:''}</div>`}).join('')}</div></div>`;
  }else if(tv==='week'){
    const d0=new Date();d0.setHours(12,0,0,0);d0.setDate(d0.getDate()-((d0.getDay()+6)%7)+wk*7);
    const days=[...Array(7)].map((_,i)=>{const d=new Date(d0);d.setDate(d0.getDate()+i);return d});
    h+=`<div class="bar2"><div class="g"><button class="ic" data-act="wk" data-d="-1" aria-label="Предыдущая неделя">‹</button><b>${pad(days[0].getDate())}.${pad(days[0].getMonth()+1)} — ${pad(days[6].getDate())}.${pad(days[6].getMonth()+1)}.${days[6].getFullYear()}</b><button class="ic" data-act="wk" data-d="1" aria-label="Следующая неделя">›</button>${wk?'<button class="ghost" data-act="wk" data-d="0">Сегодня</button>':''}</div>${ts.some(t=>!t.due)?`<span class="m">Без срока: ${ts.filter(t=>!t.due).length}</span>`:''}</div>`;
    h+=`<div class="scroll"><div class="week">${days.map((d,i)=>{const k=ymd(d);const xs=ts.filter(t=>t.due===k);return `<div class="day ${k===T?'today':''}" data-day="${k}"><div class="gh" style="margin:0"><b>${WD[i]} ${pad(d.getDate())}.${pad(d.getMonth()+1)}</b><button class="ic ghost" data-act="new" data-col="tasks" data-due="${k}" aria-label="Задача на этот день">+</button></div>${xs.map(t=>`<div class="wt ${t.done?'dn':''}" draggable="true" data-tid="${esc(t.id)}" data-act="open" data-col="tasks" data-id="${esc(t.id)}"><span class="m">${esc(t.time||'')}</span> <span class="ty">${esc(TT[t.type]||'Задача')}</span>${esc(t.text)}${t.deal?`<div class="m">${esc(dname(t.deal))}</div>`:''}</div>`).join('')}</div>`}).join('')}</div></div>`;
  }else{
    const G=tf==='open'?[['Просроченные',t=>t.due&&t.due<T,'late'],['Сегодня',t=>t.due===T],['Завтра',t=>t.due===TM],['Позже',t=>t.due&&t.due>TM],['Без срока',t=>!t.due]]:[[tf==='done'?'Выполненные':'Все задачи',()=>true]];
    h+=G.map(([n,f,c])=>{const xs=ts.filter(f);return xs.length?`<div class="gh" style="justify-content:flex-start"><h3 class="${c||''}">${n}</h3><span class="m">${xs.length}</span></div><ul class="tl">${xs.map(t=>taskLi(t,T)).join('')}</ul>`:''}).join('')||'<p class="m">Задач нет</p>';
  }
  $('#main').innerHTML=h;$('#tf').value=tf;
}

/* ---- аналитика ---- */
function bars(rows,fmt){const mx=Math.max(1,...rows.map(r=>r[1]));return `<div class="hb">${rows.map(([n,v,c,x])=>`<span>${esc(n)}</span><div class="tr"><i style="width:${v/mx*100}%;${c?'--c:'+(/^var\(--(ok|bad|warn|acc)\)$/.test(c)?c:col_(c)):''}"></i></div><span class="rt">${esc(fmt?fmt(v):v)}${x?` <span class="m">${esc(x)}</span>`:''}</span>`).join('')}</div>`}
function renderAnalytics(){
  const P=cp();
  const ds=vals('deals').filter(d=>byM(d)&&inPeriod(d)&&pipeOf(d)===P);
  const ost=openSt(P);
  const idx=d=>{const s=stOf(d);if(s==='won')return ost.length;const i=ost.findIndex(x=>x.id===s);return i<0?0:i};
  const reached=ost.map((s,i)=>[s.name,ds.filter(d=>stOf(d)==='won'||(stOf(d)!=='lost'&&idx(d)>=i)||(stOf(d)==='lost'&&(d.lostAt??0)>=i)).length,s.color]);
  reached.push([WON.name,ds.filter(d=>stOf(d)==='won').length,WON.color]);
  const first=reached[0][1]||1;
  const won=ds.filter(d=>stOf(d)==='won'),lost=ds.filter(d=>stOf(d)==='lost');
  const cyc=won.filter(d=>d.closedAt&&d.created);const avgCyc=cyc.length?Math.round(cyc.reduce((s,d)=>s+(d.closedAt-d.created),0)/cyc.length/864e5):null;
  const ms=[...new Set(ds.map(d=>d.manager||'Не назначен'))];
  const bySrc=Object.entries(ds.reduce((o,d)=>{const s=SRC[d.source||(S.clients.get(d.client)||{}).source||'']||'—';o[s]=(o[s]||0)+1;return o},{})).sort((a,b)=>b[1]-a[1]);
  const byLoss=Object.entries(lost.reduce((o,d)=>{const s=d.lossReason||'Не указана';o[s]=(o[s]||0)+1;return o},{})).sort((a,b)=>b[1]-a[1]);
  const byProd=Object.entries(won.reduce((o,d)=>{for(const x of Array.isArray(d.items)?d.items:[]){const n=pname(x.pid)||x.name||'—';o[n]=(o[n]||0)+lineT(x)}return o},{})).sort((a,b)=>b[1]-a[1]);
  const T=today(),tk=vals('tasks').filter(byM);
  const n_=new Date(),mk=n_.getFullYear()+'-'+pad(n_.getMonth()+1);
  const fc=vals('deals').filter(d=>byM(d)&&pipeOf(d)===P&&isOpen(d)&&String(d.closeDate||'').startsWith(mk)).sort((a,b)=>(+b.amount||0)-(+a.amount||0));
  const actv=Object.entries(tk.filter(t=>t.done&&inPeriod({created:t.doneAt})).reduce((o,t)=>{const m=t.manager||'Не назначен';o[m]=(o[m]||0)+1;return o},{})).sort((a,b)=>b[1]-a[1]);
  const allP=vals('deals').filter(d=>byM(d)&&pipeOf(d)===P);
  const probOf=d=>{const s=stObj(stOf(d),P);return +s.prob||0};
  const opn=allP.filter(isOpen),wsum=opn.reduce((s,d)=>s+(+d.amount||0)*probOf(d)/100,0),hasProb=ost.some(s=>+s.prob);
  const stT={};for(const d of allP)for(const x of Array.isArray(d.hist)?d.hist:[]){if(x.p&&x.p!==P)continue;const a=stT[x.s]||(stT[x.s]=[0,0]);a[0]+=Math.max(0,(x.to||0)-(x.from||0));a[1]++}
  for(const d of opn){const a=stT[stOf(d)]||(stT[stOf(d)]=[0,0]);a[0]+=Math.max(0,Date.now()-(d.stageAt||d.created||Date.now()));a[1]++}
  const stRows=ost.filter(s=>stT[s.id]).map(s=>[s.name,Math.round(stT[s.id][0]/stT[s.id][1]/864e5*10)/10,s.color]);
  const mStart=(o)=>{const x=new Date(n_.getFullYear(),n_.getMonth()+o,1);return x.getTime()};
  const wonIn=(a,b)=>allP.filter(d=>stOf(d)==='won'&&(d.closedAt||0)>=a&&(d.closedAt||0)<b);
  const cm=wonIn(mStart(0),mStart(1)),pm=wonIn(mStart(-1),mStart(0));
  const nm=allP.filter(d=>(d.created||0)>=mStart(0)).length,pnm=allP.filter(d=>(d.created||0)>=mStart(-1)&&(d.created||0)<mStart(0)).length;
  const dlt=(a,b)=>b?((a-b)/b*100>=0?'+':'')+Math.round((a-b)/b*100)+'%':'';
  const w0=new Date();w0.setHours(0,0,0,0);w0.setDate(w0.getDate()-((w0.getDay()+6)%7));
  const weeks=[...Array(8)].map((_,i)=>{const a=w0.getTime()-(7-i)*7*864e5,b=a+7*864e5;const d=new Date(a);return [pad(d.getDate())+'.'+pad(d.getMonth()+1),sum(wonIn(a,b)),'#8fd3ff']});
  const paidOf=d=>(Array.isArray(d.payments)?d.payments:[]).reduce((s,p)=>s+(+p.amount||0),0);
  const payIn=vals('deals').filter(byM).flatMap(d=>Array.isArray(d.payments)?d.payments:[]).filter(p=>inPeriod({created:p.at||new Date(p.date+'T12:00:00').getTime()})).reduce((s,p)=>s+(+p.amount||0),0);
  const debt=allP.filter(d=>stOf(d)==='won'&&(d.payments||[]).length&&paidOf(d)<(+d.amount||0));
  const margin=won.reduce((s,d)=>s+(Array.isArray(d.items)?d.items:[]).reduce((a,x)=>a+lineT(x)-(+x.qty||0)*(+(x.cost??(S.products.get(x.pid)||{}).cost)||0),0),0),hasMargin=won.some(d=>(d.items||[]).some(x=>+(x.cost??(S.products.get(x.pid)||{}).cost)));
  const rate=ms.map(m=>{const mine=ds.filter(d=>(d.manager||'Не назначен')===m);const w=mine.filter(d=>stOf(d)==='won'),l=mine.filter(d=>stOf(d)==='lost');return {m,rev:sum(w),w:w.length,cv:w.length+l.length?Math.round(w.length/(w.length+l.length)*100):null,avg:w.length?Math.round(sum(w)/w.length):0,tasks:tk.filter(t=>t.done&&(t.manager||'Не назначен')===m&&inPeriod({created:t.doneAt})).length}}).sort((a,b)=>b.rev-a.rev);
  $('#main').innerHTML=`<div class="bar2"><h2>Аналитика продаж</h2><div class="g">${pipeSel()}${periodSel()}</div></div>`+figs([[ds.length,'Новых сделок'],[money(sum(won)),'Выручка · '+won.length+' сдел.'],[won.length+lost.length?Math.round(won.length/(won.length+lost.length)*100)+'%':'—','Конверсия закрытых'],[avgCyc==null?'—':avgCyc+' дн.','Средний цикл сделки'],[tk.filter(t=>!t.done&&t.due&&t.due<T).length,'Просроченных задач','hot']])+`
  <div class="an">
    <div class="box"><h3>Воронка: сколько сделок дошло до этапа</h3>${bars(reached.map(([n,v,c])=>[n,v,c,Math.round(v/first*100)+'%']))}</div>
    <div class="box"><h3>Сейчас на этапах, по сумме</h3>${bars(allSt(P).map(s=>[s.name,sum(ds.filter(d=>stOf(d)===s.id)),s.color]),money)}</div>
    <div class="box"><h3>Менеджеры: выручка</h3>${ms.length?bars(ms.map(m=>{const mine=ds.filter(d=>(d.manager||'Не назначен')===m);return [m,sum(mine.filter(d=>stOf(d)==='won')),'',`${mine.filter(isOpen).length} в работе`]}).sort((a,b)=>b[1]-a[1]),money):'<p class="m">Нет данных</p>'}</div>
    <div class="box"><h3>Источники сделок</h3>${bySrc.length?bars(bySrc):'<p class="m">Нет данных</p>'}</div>
    <div class="box"><h3>Причины отказа</h3>${byLoss.length?bars(byLoss.map(([a,b])=>[a,b,'var(--bad)'])):'<p class="m">Проигранных сделок нет</p>'}</div>
    <div class="box"><h3>Прогноз: закрытие в этом месяце</h3>${fc.length?`<p style="margin:0 0 10px"><b style="font-size:28px;font-weight:300">${esc(money(sum(fc)))}</b> <span class="m">${fc.length} сдел. с плановой датой закрытия в этом месяце</span></p>`+bars(fc.slice(0,8).map(d=>[d.title,+d.amount||0]),money):'<p class="m">Укажите в сделках плановую дату закрытия — здесь появится прогноз.</p>'}</div>
    <div class="box"><h3>Этот месяц и прошлый</h3><div class="scroll"><table><thead><tr><th></th><th class="rt">Этот</th><th class="rt">Прошлый</th><th class="rt">Изменение</th></tr></thead><tbody><tr><td>Выручка</td><td class="rt">${esc(money(sum(cm)))}</td><td class="rt">${esc(money(sum(pm)))}</td><td class="rt">${esc(dlt(sum(cm),sum(pm)))}</td></tr><tr><td>Выиграно сделок</td><td class="rt">${cm.length}</td><td class="rt">${pm.length}</td><td class="rt">${esc(dlt(cm.length,pm.length))}</td></tr><tr><td>Новых сделок</td><td class="rt">${nm}</td><td class="rt">${pnm}</td><td class="rt">${esc(dlt(nm,pnm))}</td></tr><tr><td>Средний чек</td><td class="rt">${esc(money(cm.length?sum(cm)/cm.length:0))}</td><td class="rt">${esc(money(pm.length?sum(pm)/pm.length:0))}</td><td class="rt"></td></tr></tbody></table></div></div>
    <div class="box"><h3>Выручка по неделям</h3>${bars(weeks,money)}</div>
    <div class="box"><h3>Взвешенный прогноз</h3>${hasProb?`<p style="margin:0 0 10px"><b style="font-size:28px;font-weight:300">${esc(money(wsum))}</b> <span class="m">из ${esc(money(sum(opn)))} в работе — с учётом вероятности на этапах</span></p>${bars(ost.map(s=>[s.name+' · '+(+s.prob||0)+'%',opn.filter(d=>stOf(d)===s.id).reduce((a,d)=>a+(+d.amount||0)*(+s.prob||0)/100,0),s.color]),money)}`:'<p class="m">Задайте вероятность закрытия на этапах в «Настройках → Воронки» — здесь появится прогноз с учётом шансов.</p>'}</div>
    <div class="box"><h3>Сколько дней сделки проводят на этапе</h3>${stRows.length?bars(stRows,v=>v+' дн.'):'<p class="m">Данные появятся, когда сделки начнут переходить по этапам.</p>'}</div>
    <div class="box"><h3>Деньги</h3>${figs([[money(payIn),'Получено оплат за период'],[money(debt.reduce((s,d)=>s+(+d.amount||0)-paidOf(d),0)),'Долги по выигранным',debt.length?'hot':''],...(hasMargin?[[money(margin),'Маржа выигранных']]:[])])}${debt.length?`<ul class="tl" style="margin-top:10px">${debt.slice(0,6).map(d=>`<li><button class="nm" data-act="open" data-col="deals" data-id="${esc(d.id)}">${esc(d.title)}</button> <span class="late">${esc(money((+d.amount||0)-paidOf(d)))}</span></li>`).join('')}</ul>`:''}</div>
    <div class="box"><h3>Рейтинг менеджеров</h3>${rate.length?`<div class="scroll"><table><thead><tr><th>Менеджер</th><th class="rt">Выручка</th><th class="rt">Сделок</th><th class="rt">Конверсия</th><th class="rt">Средний чек</th><th class="rt">Задач</th></tr></thead><tbody>${rate.map((r,i)=>`<tr><td>${i<3&&r.rev?['🥇','🥈','🥉'][i]+' ':''}${esc(r.m)}</td><td class="rt">${esc(money(r.rev))}</td><td class="rt">${r.w}</td><td class="rt">${r.cv==null?'—':r.cv+'%'}</td><td class="rt">${esc(money(r.avg))}</td><td class="rt">${r.tasks}</td></tr>`).join('')}</tbody></table></div>`:'<p class="m">Нет данных</p>'}</div>
    <div class="box"><h3>Выполнено задач по менеджерам</h3>${actv.length?bars(actv):'<p class="m">Нет выполненных задач за период</p>'}</div>
    ${mgrMonths(P)}${segBox()}${abcBox(won)}${repeatBox()}${abcProdBox(byProd)}
    <div class="box"><h3>Продажи по товарам</h3>${byProd.length?bars(byProd.map(([a,b])=>[a,b,'var(--ok)']),money):'<p class="m">В выигранных сделках нет товаров</p>'}</div>
  </div>`;
  $('#per').value=period;if($('#pp'))$('#pp').value=P;
}

/* ---- настройки ---- */
function mkDraft(){
  const pl=planArr();
  return {pipes:pipes().map(p=>({id:p.id,name:p.name,stages:openSt(p.id).map(s=>({...s}))})),sel:Math.max(0,pipes().findIndex(p=>p.id===cp())),loss:lossList().join('\n'),
    fields:Object.fromEntries(Object.keys(ENT).map(k=>[k,cfs(k).map(f=>({...f}))])),fsel:'deals',
    plan:mgrs().map(m=>({m,v:+((pl.find(p=>p.m===m)||{}).v)||0})),planTotal:+pipe().planTotal||0,tpl:tpls().map(t=>({...t})),org:{...org()},contract:pipe().contract||DEF_CONTRACT,waAuto:!!pipe().waAuto,rrOn:!!(pipe().rr||{}).on,rrList:((pipe().rr||{}).list||[]).join(', ')};
}
function renderSetup(){
  if(!(draft&&setupDirty))draft=mkDraft();
  const P=draft.pipes[draft.sel];
  const n=id=>vals('deals').filter(d=>pipeOf(d)===P.id&&stOf(d)===id).length;
  const nd=pid=>vals('deals').filter(d=>pipeOf(d)===pid).length;
  const F_=draft.fields[draft.fsel];
  $('#main').innerHTML=`<div class="an">
  <div class="box"><h3>Воронки</h3>
    <div class="links">${draft.pipes.map((p,i)=>`<button type="button" data-act="pp-sel" data-i="${i}" class="${i===draft.sel?'on':''}">${esc(p.name)} · ${nd(p.id)}</button>`).join('')}<button type="button" class="ghost" data-act="pp-add">+ Воронка</button></div>
    <label style="margin-top:14px">Название воронки<input id="ppn" value="${esc(P.name)}"></label>
    <h3 style="margin:18px 0 4px">Этапы и автозадачи</h3><p class="m">Когда сделка попадает на этап, CRM сама ставит указанную задачу ответственному (через сколько дней — третье поле). Четвёртое поле — вероятность закрытия сделки на этом этапе в %, по ней считается взвешенный прогноз. Пустое поле — без автозадачи. «Успешно реализовано» и «Закрыто и не реализовано» есть в каждой воронке.</p>
    <div id="srows">${P.stages.map((s,i)=>`<div class="srow"><input type="color" data-i="${i}" data-k="color" value="${col_(s.color)}" aria-label="Цвет этапа"><input data-i="${i}" data-k="name" aria-label="Название этапа" value="${esc(s.name)}"><button type="button" class="ic ghost" data-act="st-mv" data-i="${i}" data-d="-1" aria-label="Выше">↑</button><button type="button" class="ic ghost" data-act="st-mv" data-i="${i}" data-d="1" aria-label="Ниже">↓</button><button type="button" class="ic ghost" data-act="st-del" data-i="${i}" aria-label="Удалить этап" ${P.stages.length<2?'disabled':''}>✕</button></div><div class="srow2"><input data-i="${i}" data-k="autoText" value="${esc(s.autoText||'')}" placeholder="Автозадача · ${n(s.id)} сдел. на этапе" aria-label="Автозадача при входе на этап"><select data-i="${i}" data-k="autoType" aria-label="Тип автозадачи">${opts(TT).replace(`value="${esc(s.autoType||'call')}"`,`value="${esc(s.autoType||'call')}" selected`)}</select><input type="number" min="0" data-i="${i}" data-k="autoDays" value="${esc(s.autoDays||0)}" aria-label="Через сколько дней"><input type="number" min="0" max="100" data-i="${i}" data-k="prob" value="${esc(s.prob||'')}" placeholder="%" aria-label="Вероятность закрытия на этапе, %"></div>`).join('')}</div>
    <div class="links"><button type="button" data-act="st-add">+ Этап</button><button type="button" class="ghost" data-act="pp-del" style="color:var(--pk)" ${draft.pipes.length<2?'disabled':''}>Удалить воронку</button></div>
    <p class="m">Сделки удалённого этапа попадут в первый этап, сделки удалённой воронки — в первую воронку.</p></div>
  <div class="box"><h3>План продаж на месяц</h3><p class="m">Считается по выигранным сделкам текущего месяца и показывается на рабочем столе.</p>
    <label>Общий план отдела (пусто — сумма планов менеджеров)<input type="number" min="0" id="plt" value="${draft.planTotal||''}"></label>
    <div style="display:grid;gap:8px;margin-top:10px">${draft.plan.map((p,i)=>`<label>${esc(p.m)}<input type="number" min="0" data-p="${i}" value="${p.v||''}"></label>`).join('')||'<p class="m">Менеджеры появятся здесь, когда вы укажете ответственных в сделках или контактах.</p>'}</div>
    <div class="links"><input id="pln" placeholder="Имя менеджера" aria-label="Новый менеджер" style="flex:1"><button type="button" data-act="pl-add">+ Менеджер</button></div></div>
  <div class="box"><h3>Дополнительные поля</h3><p class="m">Свои поля в карточках: например, «Город», «Дата доставки», «Тип оплаты».</p>
    <div class="links" style="margin-bottom:10px">${Object.entries(ENT).map(([k,v])=>`<button type="button" data-act="fs-sel" data-v="${k}" class="${k===draft.fsel?'on':''}">${v} · ${draft.fields[k].length}</button>`).join('')}</div>
    <div id="frows">${F_.map((f,i)=>`<div class="frow"><input data-fi="${i}" data-fk="name" value="${esc(f.name)}" aria-label="Название поля"><select data-fi="${i}" data-fk="type" aria-label="Тип поля">${opts(FT).replace(`value="${esc(f.type)}"`,`value="${esc(f.type)}" selected`)}</select><input data-fi="${i}" data-fk="opts" value="${esc(f.opts||'')}" placeholder="Варианты через запятую" aria-label="Варианты списка" ${f.type==='select'?'':'style="visibility:hidden"'}><button type="button" class="ic ghost" data-act="cf-del" data-i="${i}" aria-label="Удалить поле">✕</button></div>`).join('')||'<p class="m">Полей пока нет</p>'}</div>
    <button type="button" data-act="cf-add">+ Поле</button></div>
  <div class="box"><h3>Шаблоны сообщений</h3><p class="m">Подстановки: {имя}, {сделка}, {сумма}, {менеджер}, {компания}. Шаблоны выбираются в карточке сделки или контакта и открываются в WhatsApp.</p>
    <div id="trows">${draft.tpl.map((t,i)=>`<div class="trow"><div class="g"><input data-ti="${i}" data-tk="name" value="${esc(t.name)}" aria-label="Название шаблона" style="flex:1"><button type="button" class="ic ghost" data-act="tp-del" data-i="${i}" aria-label="Удалить шаблон">✕</button></div><textarea data-ti="${i}" data-tk="text" aria-label="Текст шаблона">${esc(t.text)}</textarea></div>`).join('')}</div>
    <button type="button" data-act="tp-add">+ Шаблон</button></div>
  <div class="box"><h3>Ваши реквизиты</h3><p class="m">Подставляются в счёт, акт и договор.</p><div style="display:grid;gap:8px;grid-template-columns:minmax(0,1fr) minmax(0,1fr)">${[['name','Название (ТОО «…» / ИП …)'],['bin','БИН / ИИН'],['director','Руководитель (ФИО)'],['phone','Телефон'],['address','Юридический адрес'],['bank','Банк'],['iik','ИИК (IBAN)'],['bik','БИК'],['kbe','Кбе'],['knp','Код назначения платежа']].map(([k,l])=>`<label>${l}<input data-o="${k}" value="${esc(draft.org[k]||'')}"></label>`).join('')}</div></div>
  ${docTplBox()}
  <div class="box"><h3>Шаблон договора</h3><p class="m">Подстановки: {номер}, {дата}, {продавец}, {бин}, {руководитель}, {адрес}, {банк}, {иик}, {бик}, {кбе}, {покупатель}, {бин_покупателя}, {адрес_покупателя}, {товары}, {сумма}.</p><textarea id="ctpl" aria-label="Шаблон договора" style="min-height:260px;font-size:14px">${esc(draft.contract)}</textarea></div>
  <div class="box"><h3>WhatsApp</h3><p class="m">Работает через ваш сервер-мост и коннектор claude.ai «${esc(WA)}». Состояние: ${!mcp?'коннекторы недоступны в этом просмотре':waState==='ok'?'подключено':esc(waErr||'подключение…')}.</p><label style="display:flex;gap:10px;align-items:center;color:var(--ink);font-size:15px;margin:8px 0"><input type="checkbox" id="waauto" ${draft.waAuto?'checked':''}> Новый номер в WhatsApp → сразу контакт и сделка (с распределением по очереди)</label></div>
  <div class="box"><h3>Распределение заявок</h3><p class="m">Новые сделки и заявки без ответственного по очереди достаются менеджерам из списка.</p><label style="display:flex;gap:10px;align-items:center;color:var(--ink);font-size:15px;margin:8px 0"><input type="checkbox" id="rron" ${draft.rrOn?'checked':''}> Включить распределение по очереди</label><label>Менеджеры через запятую<input id="rrl" value="${esc(draft.rrList)}" placeholder="${esc(mgrs().join(', ')||'Айгерим, Дмитрий')}"></label></div>
  <div class="box"><h3>Резервная копия</h3><p class="m">Скопируйте все данные CRM одним текстом и сохраните в файл. Чтобы восстановить, вставьте этот текст ниже: записи добавятся или обновятся, ничего не удалится.</p><div class="links"><button type="button" data-act="bk-copy">Копировать все данные</button></div><textarea id="bkin" placeholder="Вставьте резервную копию" aria-label="Резервная копия" style="margin-top:10px"></textarea><div class="links"><button type="button" data-act="bk-restore">Восстановить из копии</button></div></div>
  <div class="box"><h3>Причины отказа</h3><label for="loss">По одной на строку</label><textarea id="loss" rows="7">${esc(draft.loss)}</textarea>
    <h3 style="margin-top:18px">Валюта</h3><select id="cur" aria-label="Валюта" style="width:auto"><option>₸</option><option>₽</option><option>$</option><option>€</option><option>сом</option><option>сум</option></select></div>
  </div><div class="fa"><span></span><button type="button" class="ghost" data-act="st-reset">Сбросить изменения</button><button type="button" class="pri" data-act="st-save">Сохранить настройки</button></div>`;
  $('#cur').value=cur;
}
function readDraft(){
  const P=draft.pipes[draft.sel];
  for(const el of document.querySelectorAll('#srows [data-k]'))P.stages[+el.dataset.i][el.dataset.k]=el.value;
  for(const el of document.querySelectorAll('#frows [data-fk]'))draft.fields[draft.fsel][+el.dataset.fi][el.dataset.fk]=el.value;
  for(const el of document.querySelectorAll('[data-p]'))draft.plan[+el.dataset.p].v=+el.value||0;
  for(const el of document.querySelectorAll('#trows [data-tk]'))draft.tpl[+el.dataset.ti][el.dataset.tk]=el.value;
  const pn=$('#ppn');if(pn)P.name=pn.value;const l=$('#loss');if(l)draft.loss=l.value;const pt=$('#plt');if(pt)draft.planTotal=+pt.value||0;
  for(const el of document.querySelectorAll('[data-o]'))draft.org[el.dataset.o]=el.value;const ct=$('#ctpl');if(ct)draft.contract=ct.value;const ro=$('#rron');if(ro)draft.rrOn=ro.checked;const wq=$('#waauto');if(wq)draft.waAuto=wq.checked;const rl=$('#rrl');if(rl)draft.rrList=rl.value;
}
function setupAct(act,b){
  readDraft();const St=draft.pipes[draft.sel].stages,Fs=draft.fields[draft.fsel];
  if(act==='st-add')St.push({id:uid(),name:'Новый этап',color:'#8fd3ff'});
  else if(act==='st-del')St.splice(+b.dataset.i,1);
  else if(act==='st-mv'){const i=+b.dataset.i,j=i+ +b.dataset.d;if(j<0||j>=St.length)return;[St[i],St[j]]=[St[j],St[i]]}
  else if(act==='pp-sel')draft.sel=+b.dataset.i;
  else if(act==='pp-add'){draft.pipes.push({id:uid(),name:'Новая воронка',stages:[['Новая заявка','#8fd3ff'],['В работе','#ffd27a'],['Принимают решение','#c6a6ff']].map(([name,color])=>({id:uid(),name,color}))});draft.sel=draft.pipes.length-1}
  else if(act==='pp-del'){if(draft.pipes.length<2)return;draft.pipes.splice(draft.sel,1);draft.sel=0}
  else if(act==='fs-sel')draft.fsel=b.dataset.v;
  else if(act==='cf-add')Fs.push({id:uid(),name:'Новое поле',type:'text',opts:''});
  else if(act==='cf-del')Fs.splice(+b.dataset.i,1);
  else if(act==='tp-add')draft.tpl.push({name:'Новый шаблон',text:'Здравствуйте, {имя}! '});
  else if(act==='tp-del')draft.tpl.splice(+b.dataset.i,1);
  else if(act==='pl-add'){const v=$('#pln').value.trim();if(!v||draft.plan.some(p=>p.m===v))return;draft.plan.push({m:v,v:0})}
  else if(act==='st-reset'){setupDirty=false;draft=null;renderSetup();return}
  else if(act==='st-save'){if(!can('settings')){toast('Настройки меняет администратор');return}audit('settings','Изменены настройки CRM');
    const ps=draft.pipes.map(p=>({id:p.id,name:String(p.name).trim()||'Без названия',stages:p.stages.map(s=>({id:s.id,name:String(s.name).trim()||'Без названия',color:col_(s.color),autoText:String(s.autoText||'').trim(),autoType:TT[s.autoType]?s.autoType:'call',autoDays:Math.max(0,Math.round(+s.autoDays||0)),prob:Math.min(100,Math.max(0,Math.round(+s.prob||0)))}))}));
    const fields=Object.fromEntries(Object.keys(ENT).map(k=>[k,draft.fields[k].map(f=>({id:f.id,name:String(f.name).trim()||'Поле',type:FT[f.type]?f.type:'text',opts:String(f.opts||'').trim()}))]));
    const tpl=draft.tpl.map(t=>({name:String(t.name).trim()||'Шаблон',text:String(t.text||'')})).filter(t=>t.text.trim());
    const plan=draft.plan.filter(p=>p.v>0).map(p=>({m:p.m,v:p.v}));
    curPipe=ps[draft.sel]?ps[draft.sel].id:ps[0].id;setPref('crm-pipe',curPipe);
    put('settings',{...pipe(),id:'pipeline',pipes:ps,stages:ps[0].stages,loss:draft.loss.split('\n').map(s=>s.trim()).filter(Boolean),fields,tpl,plan,planTotal:draft.planTotal,org:Object.fromEntries(Object.entries(draft.org).map(([k,v])=>[k,String(v||'').trim()])),contract:draft.contract,waAuto:!!draft.waAuto,rr:{on:!!draft.rrOn,list:String(draft.rrList||'').split(',').map(s=>s.trim()).filter(Boolean),i:+(pipe().rr||{}).i||0}});
    setupDirty=false;draft=null;renderSetup();toast('Настройки сохранены');return}
  setupDirty=true;renderSetup();
}

/* ---- карточка ---- */
const F={
  deals:{t:'Сделка',f:[['title','Название сделки','text',1],['amount','Бюджет','number'],['pipe','Воронка','sel',()=>Object.fromEntries(pipes().map(p=>[p.id,p.name]))],['stage','Этап','sel',()=>Object.fromEntries(allSt().map(s=>[s.id,s.name]))],['client','Контакт','client'],['companyId','Компания','company'],['manager','Ответственный','mgr'],['source','Источник','sel',SRC],['closeDate','Плановая дата закрытия','date'],['discount','Скидка на товары, %','number'],['vat','НДС','sel',VAT],['lossReason','Причина отказа','sel',()=>({'':'—',...Object.fromEntries(lossList().map(x=>[x,x]))})],['tags','Теги','tags'],['note','Описание','area']]},
  clients:{t:'Контакт',f:[['name','Имя','text',1],['position','Должность'],['phone','Телефон','tel'],['phone2','Доп. телефон','tel'],['email','Email','email'],['tg','Telegram (ник без @)'],['birthday','День рождения','date'],['companyId','Компания','company'],['status','Статус','sel',CST],['source','Источник','sel',SRC],['manager','Ответственный','mgr'],['tags','Теги','tags'],['note','Заметка','area']]},
  companies:{t:'Компания',f:[['name','Название','text',1],['bin','БИН / ИИН'],['phone','Телефон','tel'],['email','Email','email'],['site','Сайт'],['address','Фактический адрес'],['legal','Юридический адрес'],['director','Руководитель'],['bank','Банк'],['iik','ИИК (IBAN)'],['bik','БИК'],['manager','Ответственный','mgr'],['tags','Теги','tags'],['note','Заметка','area']]},
  tasks:{t:'Задача',f:[['text','Что сделать','text',1],['type','Тип','sel',TT],['prio','Важность','sel',{'':'Обычная',high:'Высокая'}],['repeat','Повтор','sel',{'':'Не повторять',day:'Каждый день',week:'Каждую неделю',month:'Каждый месяц'}],['due','Дата','date'],['time','Время','time'],['deal','Сделка','deal'],['client','Контакт','client'],['manager','Ответственный','mgr'],['result','Результат','area']]},
  products:{t:'Товар',f:[['name','Название','text',1],['sku','Артикул'],['category','Категория'],['unit','Единица (шт., кг, час)'],['price','Цена (розница)','number'],['price2','Оптовая цена','number'],['cost','Себестоимость','number'],['stock','Остаток на складе (пусто — не учитывать)','text'],['minStock','Минимальный остаток','number'],['note','Описание','area']]}
};
const fieldsOf=col=>[...F[col].f.slice(0,-1),...cfs(col).map(f=>['cf_'+f.id,f.name,f.type==='select'?'sel':FT[f.type]&&f.type!=='text'?f.type:'text',f.type==='select'?{'':'—',...Object.fromEntries(String(f.opts||'').split(',').map(s=>s.trim()).filter(Boolean).map(x=>[x,x]))}:0]),F[col].f[F[col].f.length-1]];
const NEWT={deals:'Новая сделка',clients:'Новый контакт',companies:'Новая компания',tasks:'Новая задача',products:'Новый товар'};
function openDr(col,id,preset,back){
  const r=id?S[col].get(id):null;if(id&&!r)return;
  dr={col,id:r?r.id:uid(),isNew:!r,base:r||(preset&&preset.parent?{parent:preset.parent}:{}),back:back||null};if(r)addRecent(col,r.id);
  {const m=!r||col==='products'?'f':'s';$('#dr').dataset.m=m;for(const x of $$('#dr [data-act=mtab]'))x.classList.toggle('on',x.dataset.v===m)}
  $('#dt').textContent=r?(r.title||r.name||r.text||F[col].t):NEWT[col];
  const srt=(k,f)=>vals(k).sort((a,b)=>String(a[f]||'').localeCompare(String(b[f]||''),'ru'));
  const FL=fieldsOf(col);
  $('#ff').innerHTML=FL.map(([k,l,t,x])=>{
    const w=(t==='area'||x===1||t==='tags')?' class="w"':'';
    const o=typeof x==='function'?x():x;
    const inp=t==='area'?`<textarea id="f-${k}"></textarea>`
      :t==='sel'?`<select id="f-${k}">${opts(o)}</select>`
      :t==='client'?`<select id="f-${k}"><option value="">—</option>${srt('clients','name').map(c=>`<option value="${esc(c.id)}">${esc(c.name)}${cCompany(c)?' · '+esc(cCompany(c)):''}</option>`).join('')}</select>`
      :t==='company'?`<select id="f-${k}"><option value="">—</option>${srt('companies','name').map(c=>`<option value="${esc(c.id)}">${esc(c.name)}</option>`).join('')}</select>`
      :t==='deal'?`<select id="f-${k}"><option value="">—</option>${srt('deals','title').map(d=>`<option value="${esc(d.id)}">${esc(d.title)}</option>`).join('')}</select>`
      :t==='mgr'?`<input id="f-${k}" list="mgl" autocomplete="off" placeholder="Имя сотрудника"><datalist id="mgl">${mgrs().map(m=>`<option value="${esc(m)}">`).join('')}</datalist>`
      :t==='tags'?`<input id="f-${k}" placeholder="через запятую: VIP, опт">`
      :`<input id="f-${k}" type="${t||'text'}" ${t==='number'?'min="0" step="any" inputmode="decimal"':''} ${x===1?'required':''}>`;
    return `<label${w}>${esc(l)}${inp}</label>`}).join('');
  const pc=preset&&preset.client&&S.clients.get(preset.client);
  const v={...(col==='deals'?{pipe:cp(),stage:openSt()[0].id}:col==='clients'?{status:'lead'}:col==='tasks'?{type:'call',due:today()}:{}),...(mfM()?{manager:mfM()}:{}),...(pc&&pc.manager?{manager:pc.manager}:{}),...(pc&&pc.companyId&&col==='deals'?{companyId:pc.companyId}:{}),...(preset||{}),...(r||{})};
  if(r&&col==='deals'){v.pipe=pipeOf(r);v.stage=stOf(r)}
  for(const [k] of FL){const el=$('#f-'+k);if(v[k]!=null&&el)el.value=v[k]}
  const fp=$('#f-pipe'),fs=$('#f-stage');
  if(fp&&fs){
    const fill=pid=>{fs.innerHTML=opts(Object.fromEntries(allSt(pid).map(s=>[s.id,s.name])))};
    fill(fp.value);fs.value=allSt(fp.value).some(s=>s.id===v.stage)?v.stage:openSt(fp.value)[0].id;
    fp.addEventListener('change',()=>{fill(fp.value);fs.value=openSt(fp.value)[0].id});
    fp.closest('label').style.display=pipes().length>1?'':'none';
  }
  const fc=$('#f-client'),fm=$('#f-manager'),fco=$('#f-companyId');
  if(fc)fc.addEventListener('change',()=>{const c=S.clients.get(fc.value);if(!c)return;if(fm&&c.manager&&!fm.value)fm.value=c.manager;if(fco&&c.companyId&&!fco.value)fco.value=c.companyId});
  $('#fdel').style.visibility=r&&canDel(col)?'visible':'hidden';
  $('#dl').innerHTML=r?links(col,r):'';
  $('#dside').innerHTML='';sidePending=false;renderSide();
  if(!$('#dr').open)$('#dr').showModal();
  $('#dr .in').scrollTop=0;
}
function links(col,r){
  const L=[];
  if(col==='deals'){if(S.clients.has(r.client))L.push(['clients',r.client,'Контакт: '+cname(r.client)]);if(S.companies.has(r.companyId))L.push(['companies',r.companyId,'Компания: '+coName(r.companyId)])}
  if(col==='clients'&&S.companies.has(r.companyId))L.push(['companies',r.companyId,'Компания: '+coName(r.companyId)]);
  if(col==='tasks'){if(S.deals.has(r.deal))L.push(['deals',r.deal,'Сделка: '+dname(r.deal)]);if(S.clients.has(r.client))L.push(['clients',r.client,'Контакт: '+cname(r.client)])}
  return L.map(([c,i,n])=>`<button type="button" class="ghost" data-act="jump" data-col="${c}" data-id="${esc(i)}">${esc(n)}</button>`).join('')+(col==='deals'?'<button type="button" class="ghost" data-act="dup">Копировать сделку</button><button type="button" class="ghost" data-act="dlink">Ссылка на сделку</button>':'');
}
function fillTpl(text,ctx){
  const cx=ctx||dr;const r=S[cx.col].get(cx.id)||{};const deal=cx.col==='deals'?r:null;const c=cx.col==='clients'?r:S.clients.get(r.client)||{};
  return String(text).replace(/\{имя\}/g,c.name||'').replace(/\{сделка\}/g,deal?deal.title:'').replace(/\{сумма\}/g,deal?money(deal.amount):'').replace(/\{менеджер\}/g,r.manager||c.manager||'').replace(/\{компания\}/g,coName(r.companyId||c.companyId)||c.company||'');
}
function updWa(){const a=$('#wa'),m=$('#msg');if(a&&m)a.href=a.dataset.base+(m.value.trim()?'?text='+encodeURIComponent(m.value):'')}
function renderSide(force){
  const s=$('#dside');if(!dr||dr.isNew||dr.col==='products'){s.innerHTML='';return}
  const a=document.activeElement;if(!force&&a&&s.contains(a)&&/^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName)){sidePending=true;return}
  const keep={};for(const k of ['nt','ntt','msg','itp','itq','itpt','itd','pya','pyd','pyn','ckn','dcp','dlk','mgd','mgc'])if($('#'+k))keep[k]=$('#'+k).value;
  const {col,id}=dr,ref=col+'/'+id,T=today(),rec=S[col].get(id)||{};
  const key=col==='deals'?'deal':col==='clients'?'client':null;
  const tk=key?vals('tasks').filter(t=>t[key]===id):[];
  let h='';
  if(col==='deals'){
    const it=Array.isArray(rec.items)?rec.items:[];const c_=calc(rec),tot=c_.total;
    const pays=Array.isArray(rec.payments)?rec.payments:[];const paid=pays.reduce((s,p)=>s+(+p.amount||0),0);const due_=(+rec.amount||0)-paid;
    const mg=it.reduce((s,x)=>s+lineT(x)-(+x.qty||0)*(+(x.cost??(S.products.get(x.pid)||{}).cost)||0),0),hasCost=it.some(x=>+(x.cost??(S.products.get(x.pid)||{}).cost));
    h+=dealContacts(rec);h+=linkSec(rec);if(rec.client)h+=salesSec(rec.client);
    h+=`<div class="sec"><h3>Документы</h3><div class="links" style="margin:6px 0 16px"><button type="button" data-act="doc" data-t="inv">Счёт на оплату</button><button type="button" data-act="doc" data-t="ctr">Договор</button><button type="button" data-act="doc" data-t="act">Акт</button>${docTpls().map(x=>`<button type="button" data-act="doc" data-t="c:${esc(x.id)}">${esc(x.name||'Документ')}</button>`).join('')}${rec.docNo?`<span class="m" style="align-self:center">№ ${esc(rec.docNo)}</span>`:''}</div></div>`;
    h+=`<div class="sec"><h3>Оплаты</h3><div class="links" style="align-items:center;margin:6px 0 8px"><b>Оплачено ${esc(money(paid))}</b><span class="m">из ${esc(money(rec.amount))}</span>${due_>0&&paid>0?`<span class="warn">Осталось ${esc(money(due_))}</span>`:''}${paid>0&&due_<=0?'<span style="color:var(--ok)">Оплачено полностью</span>':''}</div>${pays.length?`<div class="scroll"><table><tbody>${pays.map((p,i)=>`<tr><td>${esc(fdate(p.date))}</td><td>${esc(p.note||'')}</td><td class="rt">${esc(money(p.amount))}</td><td class="rt"><button type="button" class="ic ghost" data-act="pay-del" data-i="${i}" aria-label="Удалить оплату">✕</button></td></tr>`).join('')}</tbody></table></div>`:''}<div class="comp" style="margin-top:8px"><div class="g"><input id="pya" type="number" min="0" placeholder="Сумма" aria-label="Сумма оплаты" style="width:140px"><input id="pyd" type="date" aria-label="Дата оплаты" style="width:auto"><input id="pyn" placeholder="Комментарий: Kaspi, наличные…" aria-label="Комментарий к оплате" style="flex:1"><button type="button" data-act="pay-add">Добавить оплату</button></div></div></div>`;
    h+=`<div class="sec"><h3>Товары и услуги</h3>${it.length?`<div class="scroll"><table><tbody>${it.map((x,i)=>`<tr><td>${esc(pname(x.pid)||x.name||'—')}${x.pt==='opt'?' <span class="m">опт</span>':''}</td><td class="rt">${esc(x.qty)} × ${esc(money(x.price))}${+x.disc?` <span class="m">−${esc(x.disc)}%</span>`:''}</td><td class="rt">${esc(money(lineT(x)))}</td><td class="rt"><button type="button" class="ic ghost" data-act="it-del" data-i="${i}" aria-label="Убрать товар">✕</button></td></tr>`).join('')}</tbody></table></div><div class="links" style="align-items:center">${c_.disc?`<span class="m">Сумма ${esc(money(c_.sub))}, скидка ${esc(rec.discount)}%: −${esc(money(c_.disc))}</span>`:''}${c_.vat?`<span class="m">${rec.vat==='add'?'НДС 12% сверху':'В т.ч. НДС 12%'}: ${esc(money(c_.vat))}</span>`:''}<b>Итого: ${esc(money(tot))}</b>${hasCost?`<span class="m">Маржа: ${esc(money(mg))}${c_.sub?' ('+Math.round(mg/c_.sub*100)+'%)':''}</span>`:''}<button type="button" class="ghost" data-act="kp">Коммерческое предложение</button>${(+rec.amount||0)!==tot?'<button type="button" class="ghost" data-act="it-budget">Записать в бюджет</button>':''}</div>`:''}
    ${S.products.size?`<div class="comp" style="margin-top:10px"><div class="g"><select id="itp" aria-label="Товар" style="flex:1">${vals('products').sort((x,y)=>(x.name||'').localeCompare(y.name||'','ru')).map(p=>`<option value="${esc(p.id)}">${esc(p.name)} · ${esc(money(p.price))}${p.stock!==undefined&&p.stock!==''?' · ост. '+esc(p.stock):''}</option>`).join('')}</select><input id="itq" type="number" min="1" value="1" aria-label="Количество" style="width:80px"><select id="itpt" aria-label="Цена"><option value="">Розница</option><option value="opt">Опт</option></select><input id="itd" type="number" min="0" max="100" placeholder="Скидка %" aria-label="Скидка на позицию, %" style="width:110px"><button type="button" data-act="it-add">Добавить</button></div></div>`:'<p class="m">Добавьте товары в разделе <a href="#products" style="color:var(--sky)">Товары</a>, чтобы выбирать их здесь.</p>'}</div>`;
  }
  if(col==='clients'||col==='companies'){
    const f=col==='clients'?'client':'companyId';
    const ds=vals('deals').filter(d=>col==='clients'?hasCl(d,id):d[f]===id);
    h+=`<div class="figs"><div><b>${esc(money(sum(ds.filter(d=>stOf(d)==='won'))))}</b><span>Куплено всего</span></div><div><b>${ds.filter(isOpen).length}</b><span>Сделок в работе</span></div></div>`;
    if(col==='clients'){h+=salesSec(id);h+=chatSec(id,ds)}
    h+=`<h3>Сделки · ${ds.length}</h3><div class="links" style="margin-bottom:14px">${ds.map(d=>`<button type="button" class="ghost" data-act="jump" data-col="deals" data-id="${esc(d.id)}">${esc(d.title)} · ${esc(money(d.amount))}</button>`).join('')}<button type="button" data-act="new" data-col="deals" data-${col==='clients'?'client':'company'}="${esc(id)}">+ Сделка</button></div>`;
    if(col==='companies'){const cs=vals('clients').filter(c=>c.companyId===id);h+=`<h3>Контакты · ${cs.length}</h3><div class="links" style="margin-bottom:14px">${cs.map(c=>`<button type="button" class="ghost" data-act="jump" data-col="clients" data-id="${esc(c.id)}">${esc(c.name)}</button>`).join('')}<button type="button" data-act="new" data-col="clients" data-company="${esc(id)}">+ Контакт</button></div>`}
  }
  if(col==='tasks')h+=taskExtra(rec);
  if(key)h+=`<div class="gh" style="margin-top:14px"><h3>Задачи</h3><button type="button" class="ic" data-act="new" data-col="tasks" data-${key}="${esc(id)}">+ Задача</button></div><ul class="tl">${tk.sort((a,b)=>(a.done-b.done)||((a.due||'9')<(b.due||'9')?-1:1)).map(t=>taskLi(t,T)).join('')||'<li style="display:block;padding:10px 14px" class="m warn">Нет задач</li>'}</ul>`;
  if(key){
    const c=col==='clients'?rec:S.clients.get(rec.client);const ph=c?digits(c.phone):'';
    h+=`<h3>Написать клиенту</h3><div class="comp" style="margin-top:8px">${tpls().length?`<div class="g">${tpls().map((t,i)=>`<button type="button" class="ghost" data-act="tpl" data-i="${i}">${esc(t.name)}</button>`).join('')}</div>`:''}<textarea id="msg" placeholder="Текст сообщения" aria-label="Текст сообщения"></textarea><div class="g">${ph.length>=10?`<a class="btn wa" id="wa" data-base="https://wa.me/${ph}" href="https://wa.me/${ph}" target="_blank" rel="noopener">Открыть в WhatsApp</a>`:''}${c&&c.tg?`<a class="btn" href="https://t.me/${encodeURIComponent(String(c.tg).replace(/^@/,''))}" target="_blank" rel="noopener">Telegram</a>`:''}${mcp&&waState==='ok'&&ph.length>=10?`<button type="button" class="pri" data-act="wa-dsend" data-wp="${ph}">Отправить в WhatsApp</button><button type="button" class="ghost" data-act="wa-chat" data-wp="${ph}">Чат</button>`:''}${c?rpChs(c).map(ch=>`<button type="button" class="pri" data-act="rp-send" data-ch="${ch}" data-cl="${esc(c.id)}">Ответить в ${esc(LCH[ch])}</button>`).join(''):''}<button type="button" data-act="msg-copy">Копировать</button><button type="button" class="ghost" data-act="msg-log">Записать в историю</button></div>${c&&(c.phone||c.email)?`<div class="m">${esc([c.phone,c.email].filter(Boolean).join(' · '))}</div>`:'<div class="m">У контакта нет телефона</div>'}</div>`;
  }
  const items=vals('notes').filter(n=>n.ref===ref).sort((a,b)=>(b.at||0)-(a.at||0));
  const TN={note:'Примечание',call:'Звонок',msg:'Сообщение',event:'Событие',boss:'Комментарий руководителя'};
  h+=`<h3>${col==='tasks'?'Комментарии':'История'}</h3><div class="comp" style="margin-top:8px"><textarea id="nt" placeholder="${col==='tasks'?'Комментарий к задаче':'Примечание: о чём договорились, что важно'}" aria-label="Примечание"></textarea><div class="g"><select id="ntt" aria-label="Тип записи"><option value="note">Примечание</option><option value="call">Звонок</option>${col==='deals'&&canBoss()?'<option value="boss">Комментарий руководителя</option>':''}</select><button type="button" class="pri" data-act="addnote">Добавить</button></div></div>
  <div class="feed">${items.map(n=>`<div class="ev ${esc(n.type||'event')}${n.out?' out':''}"><div class="m">${esc(fstamp(n.at))} · ${n.out?'Ответ'+(pname_(n.by)?' · '+esc(pname_(n.by)):''):TN[n.type]||'Событие'}</div><div class="x">${esc(n.text)}</div>${n.type==='boss'?(n.seen?`<div class="m">${esc(pname_(n.by)||'Руководитель')} · принято ${esc(fstamp(n.seen))}</div>`:`<div class="m">${esc(pname_(n.by)||'Руководитель')}</div><button type="button" class="ghost" data-act="boss-ok" data-id="${esc(n.id)}">Принято</button>`):''}</div>`).join('')}${dr.base.created?`<div class="ev"><div class="m">${esc(fstamp(dr.base.created))}</div><div class="x">Создано</div></div>`:''}</div>`;
  h+=filesSec(ref);
  s.innerHTML=h;
  for(const k in keep)if($('#'+k))$('#'+k).value=keep[k];
  if($('#pyd')&&!$('#pyd').value)$('#pyd').value=today();
  updWa();
}
$('#dside').addEventListener('focusout',()=>setTimeout(()=>{if(sidePending&&!$('#dside').contains(document.activeElement)){sidePending=false;renderSide()}},0));
$('#dside').addEventListener('input',e=>{if(e.target.id==='msg')updWa()});
function closeDr(){const b=dr&&dr.back;dr=null;if(b&&S[b.col].has(b.id))openDr(b.col,b.id);else $('#dr').close()}
function autoTask(r){
  const s=stObj(r.stage,pipeOf(r));if(!s||!s.autoText)return;
  put('tasks',{id:uid(),text:s.autoText,type:s.autoType||'call',deal:r.id,client:r.client||'',manager:r.manager||'',due:addDays(+s.autoDays||0),done:false,auto:true,created:Date.now()},true);
  log('deals/'+r.id,`Автозадача: ${TT[s.autoType]||'Задача'} — ${s.autoText}`);
}
function stageLog(old,r){
  const po=pipeOf(old),from=stObj(stOf(old),po),to=stObj(r.stage,pipeOf(r));
  log('deals/'+r.id,`Этап: ${from.name} → ${to.name}`);
  r.hist=[...(Array.isArray(old.hist)?old.hist:[]),{s:stOf(old),p:po,from:old.stageAt||old.created||Date.now(),to:Date.now()}].slice(-50);
  r.stageAt=Date.now();
  const wasWon=stOf(old)==='won',isWon=r.stage==='won';
  if(wasWon!==isWon)for(const x of Array.isArray(r.items)?r.items:[]){const p=S.products.get(x.pid);if(!p||p.stock===undefined||p.stock===''||p.stock===null)continue;const ns=(+p.stock||0)+(isWon?-1:1)*(+x.qty||0);put('products',{...p,stock:ns},true);log('deals/'+r.id,`Склад: ${p.name} ${isWon?'−':'+'}${x.qty}, остаток ${ns}`)}
  if(r.stage==='lost'){const i=openSt(po).findIndex(s=>s.id===stOf(old));r.lostAt=i<0?openSt(po).length:i}
  if(r.stage==='won'||r.stage==='lost')r.closedAt=Date.now();
  if(r.stage==='won'){const c=S.clients.get(r.client);if(c&&c.status!=='client'){put('clients',{...c,status:'client'},true);log('clients/'+c.id,`Статус: Клиент (выиграна сделка «${r.title}»)`)}}
  autoTask(r);
  setTimeout(()=>{const x=S.deals.get(r.id);if(x&&x.stage===r.stage)runRules('stage',x)},80);
}
$('#frm').addEventListener('submit',e=>{
  e.preventDefault();if(!dr)return;
  const {col,id,isNew}=dr;const base=S[col].get(id)||dr.base;const r={...base,id};
  for(const [k,,t] of fieldsOf(col)){const el=$('#f-'+k);if(!el)continue;const v=el.value;r[k]=t==='number'?(v===''?0:+v):v.trim()}
  if(col==='deals'&&Array.isArray(r.contacts))r.contacts=r.contacts.filter(x=>x&&x!==r.client);
  if(col==='products'&&r.stock!==''&&isNaN(+r.stock)){toast('Остаток — это число или пусто');return}
  if(col==='products'&&r.stock!=='')r.stock=+r.stock;
  for(const k of ['phone','phone2'])if(r[k])r[k]=fmtPhone(r[k]);
  if(r.email&&!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(r.email)){toast('Проверьте email: '+r.email);return}
  if(isNew)r.created=Date.now();
  if(isNew&&col==='deals'&&!r.manager)r.manager=nextMgr();
  let warn='';
  if(col==='deals'){
    const ref='deals/'+id;
    if(isNew){r.stageAt=Date.now();log(ref,'Сделка создана · '+(pipes().length>1?pName(r.pipe)+' · ':'')+stObj(r.stage,r.pipe).name);autoTask(r)}
    else{
      if(pipeOf(base)!==r.pipe)log(ref,`Воронка: ${pName(pipeOf(base))} → ${pName(r.pipe)}`);
      if(stOf(base)!==r.stage||pipeOf(base)!==r.pipe)stageLog(base,r);
      if((+base.amount||0)!==(+r.amount||0))log(ref,`Бюджет: ${money(base.amount)} → ${money(r.amount)}`);
      if((base.manager||'')!==(r.manager||''))log(ref,`Ответственный: ${base.manager||'—'} → ${r.manager||'—'}`);
    }
  }
  if(col==='clients'&&isNew){const d=digits(r.phone),em=String(r.email||'').toLowerCase();const dup=vals('clients').find(c=>c.id!==id&&((d.length>=10&&digits(c.phone)===d)||(em&&String(c.email||'').toLowerCase()===em)));if(dup)warn=`Внимание: похожий контакт уже есть — ${dup.name}`}
  if(col==='tasks'&&isNew&&r.deal)log('deals/'+r.deal,`Поставлена задача: ${TT[r.type]||'Задача'} — ${r.text}${r.due?' на '+fdate(r.due):''}`);
  put(col,r);
  if(col==='tasks'||col==='products'){closeDr();toast(warn||'Сохранено')}
  else if(isNew){openDr(col,id,null,dr.back);toast(warn||'Сохранено')}
  else{dr.base=S[col].get(id);$('#dt').textContent=r.title||r.name;$('#dl').innerHTML=links(col,r);toast('Сохранено')}
});
$('#dclose').addEventListener('click',closeDr);
$('#dr').addEventListener('cancel',e=>{e.preventDefault();closeDr()});
$('#fdel').addEventListener('click',()=>{if(!dr)return;const {col,id}=dr;dr.back=dr.back&&dr.back.id===id?null:dr.back;closeDr();del(col,id)});

/* ---- импорт ---- */
function parseImp(){
  const lines=$('#impt').value.split(/\r?\n/).map(l=>l.trim()).filter(Boolean);
  const sep=lines.some(l=>l.includes('\t'))?'\t':lines.some(l=>l.includes(';'))?';':',';
  const rows=lines.map(l=>l.split(sep).map(x=>x.trim().replace(/^"|"$/g,'')));
  if(rows.length&&/имя|name|фио/i.test(rows[0][0]||''))rows.shift();
  return rows.filter(r=>r[0]);
}
$('#impt').addEventListener('input',()=>{$('#impp').textContent='Строк к импорту: '+parseImp().length});
$('#impc').addEventListener('click',()=>$('#imp').close());
$('#i2c').addEventListener('click',()=>$('#imp2').close());
$('#i2go').addEventListener('click',()=>{if(!i2.rows.length)return;if(!i2.map.includes(i2.e==='clients'?'name':'title')&&!(i2.e==='clients'&&(i2.map.includes('last')||i2.map.includes('phone')))){toast(i2.e==='clients'?'Укажите столбец с именем':'Укажите столбец с названием сделки');return}i2Run()});
$('#i2e').addEventListener('change',e=>{i2.e=e.target.value;if(i2.head.length)i2Guess();i2Paint()});
$('#i2f').addEventListener('change',e=>{const f=e.target.files[0];if(f)i2Load(f);e.target.value=''});
$('#i2t').addEventListener('input',e=>{clearTimeout(i2.tm);i2.tm=setTimeout(()=>i2Text(e.target.value),300)});
$('#i2m').addEventListener('change',e=>{const s=e.target.closest('[data-i2]');if(!s)return;const k=s.value,i=+s.dataset.i2;if(k)i2.map=i2.map.map((x,j)=>x===k&&j!==i?'':x);i2.map[i]=k;i2Paint()});
$('#impgo').addEventListener('click',()=>{
  const rows=parseImp();let n=0,skip=0;
  const seenP=new Set(vals('clients').map(c=>digits(c.phone)).filter(d=>d.length>=10)),seenE=new Set(vals('clients').map(c=>String(c.email||'').toLowerCase()).filter(Boolean));
  for(const [name,phone,email,company,position] of rows){
    const d=digits(phone),em=String(email||'').toLowerCase();
    if((d.length>=10&&seenP.has(d))||(em&&seenE.has(em))){skip++;continue}
    if(d.length>=10)seenP.add(d);if(em)seenE.add(em);
    const co=company?vals('companies').find(c=>String(c.name||'').toLowerCase()===company.toLowerCase()):null;
    put('clients',{id:uid(),name,phone:phone?fmtPhone(phone):'',email:email||'',companyId:co?co.id:'',company:co?'':(company||''),position:position||'',status:'lead',source:'',manager:mfM(),created:Date.now()},true);n++;
  }
  render();$('#imp').close();$('#impt').value='';$('#impp').textContent='Строк: 0';
  toast(`Импортировано: ${n}${skip?`, дублей пропущено: ${skip}`:''}`);
});

/* ---- связи, дубли, «давно не общались» ---- */
const STALE=30;let IMPORTING=false;
const hasCl=(d,id)=>d.client===id||(Array.isArray(d.contacts)&&d.contacts.includes(id));
function touchMap(){
  const m={},bump=(id,t)=>{if(id&&t&&(!m[id]||t>m[id]))m[id]=t};
  const dealCl={};for(const d of vals('deals'))dealCl[d.id]=[d.client,...(Array.isArray(d.contacts)?d.contacts:[])].filter(Boolean);
  for(const n of vals('notes')){if(!['call','msg','note'].includes(n.type))continue;const [c,id]=String(n.ref||'').split('/');if(c==='clients')bump(id,n.at);else if(c==='deals')for(const x of dealCl[id]||[])bump(x,n.at)}
  for(const t of vals('tasks')){if(!t.done)continue;const at=t.doneAt||t.updated;if(t.client)bump(t.client,at);if(t.deal)for(const x of dealCl[t.deal]||[])bump(x,at)}
  return m;
}
const nName=s=>String(s||'').toLowerCase().replace(/ё/g,'е').replace(/[«»"'.,]/g,'').replace(/\b(тоо|ип|ао|ооо|llp|ltd)\b/g,'').replace(/\s+/g,' ').trim();
function dupGroups(col='clients'){
  const rs=vals(col),ign=new Set((S.settings.get('dupign')||{}).list||[]);
  const par={};const f=x=>par[x]===x?x:(par[x]=f(par[x]));rs.forEach(r=>par[r.id]=r.id);
  const join=(a,b)=>{if(ign.has([a,b].sort().join('|')))return;par[f(a)]=f(b)};
  const by={};const add=(k,id)=>{if(!k)return;(by[k]=by[k]||[]).push(id)};
  for(const r of rs){
    for(const p of [r.phone,r.phone2]){const d=digits(p);if(d.length>=10)add('p'+d,r.id)}
    const e=String(r.email||'').trim().toLowerCase();if(e)add('e'+e,r.id);
    if(col==='companies'&&r.bin)add('b'+String(r.bin).replace(/\D/g,''),r.id);
    const nm=nName(r.name);if(nm.length>=4&&(col==='companies'||nm.includes(' ')))add('n'+nm,r.id);
  }
  for(const ids of Object.values(by))for(let i=1;i<ids.length;i++)join(ids[0],ids[i]);
  const g={};for(const r of rs){const k=f(r.id);(g[k]=g[k]||[]).push(r)}
  return Object.values(g).filter(x=>x.length>1).map(x=>x.sort((a,b)=>(a.created||0)-(b.created||0)));
}
function dupPanel(groups,col='clients'){
  return `<div class="box" style="margin-bottom:14px"><h3>Похожие ${col==='clients'?'контакты':'компании'} · ${groups.length}</h3><p class="m">Совпадает телефон, email${col==='companies'?', БИН':''} или полное название. Выберите, какую запись оставить: в неё перейдут сделки, задачи, история, файлы и пустые поля из остальных. Остальные уйдут в корзину.</p>${groups.map((g,i)=>`<div class="dupg">${g.map((r,j)=>`<label class="chk"><input type="radio" name="mg${i}" value="${esc(r.id)}" ${j===0?'checked':''}> <b>${esc(r.name||'—')}</b> <span class="m">${esc([r.phone,r.email,col==='clients'?cCompany(r):r.bin,'создан '+fdate(r.created?ymd(new Date(r.created)):'')].filter(Boolean).join(' · '))}</span></label>`).join('')}<div class="g"><button type="button" data-act="merge" data-col="${col}" data-g="${i}">Объединить</button><button type="button" class="ghost" data-act="dup-ign" data-col="${col}" data-g="${i}">Это разные</button></div></div>`).join('')}</div>`;
}
async function mergeRecs(col,keepId,ids){
  if(!can('delete')){toast('Объединять может администратор или руководитель');return}
  const keep={...S[col].get(keepId)};if(!keep.id)return;const others=ids.filter(x=>x!==keepId).map(x=>S[col].get(x)).filter(Boolean);
  for(const o of others){
    for(const k in o){if(['id','created','updated','by','updBy'].includes(k))continue;const v=keep[k];if(v===undefined||v===null||v===''||(Array.isArray(v)&&!v.length))keep[k]=o[k]}
    if(col==='clients'&&o.phone&&digits(o.phone)!==digits(keep.phone)&&digits(o.phone)!==digits(keep.phone2)){if(!keep.phone2)keep.phone2=o.phone;else keep.note=[keep.note,'Телефон: '+o.phone].filter(Boolean).join('\n')}
    if(o.email&&keep.email&&o.email.toLowerCase()!==keep.email.toLowerCase())keep.note=[keep.note,'Email: '+o.email].filter(Boolean).join('\n');
    if(o.note&&keep.note!==o.note&&!String(keep.note||'').includes(o.note))keep.note=[keep.note,o.note].filter(Boolean).join('\n');
    keep.tags=[...new Set([...(Array.isArray(keep.tags)?keep.tags:[]),...(Array.isArray(o.tags)?o.tags:[])])];
    if(o.created&&(!keep.created||o.created<keep.created))keep.created=o.created;
  }
  const gone=new Set(others.map(o=>o.id));const ref=x=>{const [c,id]=String(x||'').split('/');return c===col&&gone.has(id)?col+'/'+keepId:x};
  IMPORTING=true;
  try{
    if(col==='clients'){
      for(const d of vals('deals')){let ch=false;const n={...d};if(gone.has(d.client)){n.client=keepId;ch=true}if(Array.isArray(d.contacts)&&d.contacts.some(x=>gone.has(x))){n.contacts=[...new Set(d.contacts.map(x=>gone.has(x)?keepId:x))].filter(x=>x!==n.client);ch=true}if(ch)put('deals',n,true)}
      for(const t of vals('tasks'))if(gone.has(t.client))put('tasks',{...t,client:keepId},true);
    }else{
      for(const d of vals('deals'))if(gone.has(d.companyId))put('deals',{...d,companyId:keepId},true);
      for(const c of vals('clients'))if(gone.has(c.companyId))put('clients',{...c,companyId:keepId},true);
    }
    for(const n of vals('notes'))if(ref(n.ref)!==n.ref)putX('notes',{...n,ref:ref(n.ref)});
    for(const f of vals('files'))if(ref(f.ref)!==f.ref)putX('files',{...f,ref:ref(f.ref)});
    put(col,keep,true);
  }finally{IMPORTING=false}
  for(const o of others){putX('trash',{id:'t'+uid(),col,rid:o.id,data:o,at:Date.now(),by:ME.id||''});delX(col,o.id)}
  const msg=`Объединено в «${keep.name}»: ${others.map(o=>o.name).join(', ')}`;log(col+'/'+keepId,msg);audit('merge',msg);toast(msg);render();
}
async function dupIgnore(g){const s=S.settings.get('dupign')||{id:'dupign',list:[]};const l=new Set(s.list||[]);for(let i=0;i<g.length;i++)for(let j=i+1;j<g.length;j++)l.add([g[i].id,g[j].id].sort().join('|'));await put('settings',{...s,id:'dupign',list:[...l].slice(-3000)})}

/* ---- контакты сделки ---- */
function dealContacts(rec){
  const ids=[rec.client,...(Array.isArray(rec.contacts)?rec.contacts:[])].filter((x,i,a)=>x&&a.indexOf(x)===i&&S.clients.has(x));
  const rest=vals('clients').filter(c=>!ids.includes(c.id)).sort((a,b)=>(a.name||'').localeCompare(b.name||'','ru'));
  return `<div class="sec"><h3>Контакты сделки · ${ids.length}</h3><div class="links" style="margin:6px 0 8px">${ids.map((id,i)=>{const c=S.clients.get(id);return `<span class="cpill"><button type="button" class="ghost" data-act="jump" data-col="clients" data-id="${esc(id)}">${esc(c.name)}${c.position?' · '+esc(c.position):''}${i===0?' <span class="m">основной</span>':''}</button>${i?`<button type="button" class="ic ghost" data-act="dc-main" data-id="${esc(id)}" title="Сделать основным" aria-label="Сделать основным">★</button>`:''}<button type="button" class="ic ghost" data-act="dc-del" data-id="${esc(id)}" aria-label="Убрать из сделки">✕</button></span>`}).join('')||'<span class="m">Контакт не выбран</span>'}</div>${rest.length?`<div class="comp"><div class="g"><select id="dcp" aria-label="Добавить контакт в сделку" style="flex:1">${rest.map(c=>`<option value="${esc(c.id)}">${esc(c.name)}${cCompany(c)?' · '+esc(cCompany(c)):''}</option>`).join('')}</select><button type="button" data-act="dc-add">Добавить контакт</button></div></div>`:''}</div>`;
}
function dcSet(fn){if(!dr||dr.col!=='deals')return;const d=S.deals.get(dr.id);if(!d)return;let ids=[d.client,...(Array.isArray(d.contacts)?d.contacts:[])].filter((x,i,a)=>x&&a.indexOf(x)===i);ids=fn(ids);put('deals',{...d,client:ids[0]||'',contacts:ids.slice(1)},true);if($('#f-client'))$('#f-client').value=ids[0]||'';dr.base={...dr.base,client:ids[0]||''};renderSide(true)}

/* ---- чек-лист и подзадачи ---- */
function taskExtra(rec){
  const ck=Array.isArray(rec.check)?rec.check:[];const sub=vals('tasks').filter(t=>t.parent===rec.id);const T=today();
  return `<div class="sec"><h3>Чек-лист${ck.length?` · ${ck.filter(x=>x.done).length} из ${ck.length}`:''}</h3>${ck.length?`<ul class="ckl">${ck.map((x,i)=>`<li><label class="chk"><input type="checkbox" data-act="ck-tog" data-i="${i}" ${x.done?'checked':''}> <span class="${x.done?'dn':''}">${esc(x.t)}</span></label><button type="button" class="ic ghost" data-act="ck-del" data-i="${i}" aria-label="Убрать пункт">✕</button></li>`).join('')}</ul>`:''}<div class="comp"><div class="g"><input id="ckn" placeholder="Новый пункт" aria-label="Новый пункт чек-листа" style="flex:1"><button type="button" data-act="ck-add">Добавить</button></div></div></div>
  <div class="gh" style="margin-top:14px"><h3>Подзадачи${sub.length?` · ${sub.filter(t=>t.done).length} из ${sub.length}`:''}</h3><button type="button" class="ic" data-act="new" data-col="tasks" data-parent="${esc(rec.id)}"${rec.deal?` data-deal="${esc(rec.deal)}"`:''}${rec.client?` data-client="${esc(rec.client)}"`:''} aria-label="Добавить подзадачу">+</button></div><ul class="tl">${sub.map(t=>taskLi(t,T)).join('')||'<li style="display:block;padding:10px 14px" class="m">Нет подзадач</li>'}</ul>${rec.parent&&S.tasks.has(rec.parent)?`<p class="m">Это подзадача для: <button type="button" class="nm" style="font-weight:400" data-act="jump" data-col="tasks" data-id="${esc(rec.parent)}">${esc(S.tasks.get(rec.parent).text)}</button></p>`:''}`;
}
function ckSet(fn){if(!dr||dr.col!=='tasks')return;const t=S.tasks.get(dr.id);if(!t)return;put('tasks',{...t,check:fn(Array.isArray(t.check)?t.check.map(x=>({...x})):[])},true);const f=document.activeElement&&document.activeElement.id;renderSide(true);render();if(f==='ckn'&&$('#ckn'))$('#ckn').focus()}
const taskBadges=t=>{const ck=Array.isArray(t.check)?t.check:[];const sub=vals('tasks').filter(x=>x.parent===t.id);return (ck.length?` <span class="m" title="Чек-лист">☑ ${ck.filter(x=>x.done).length}/${ck.length}</span>`:'')+(sub.length?` <span class="m" title="Подзадачи">↳ ${sub.filter(x=>x.done).length}/${sub.length}</span>`:'')+(t.parent?' <span class="m" title="Подзадача">↳</span>':'')};

/* ---- ABC и повторные продажи ---- */
function abcBox(won){
  const by={};for(const d of won){const k=d.client||d.companyId||'';if(!k)continue;by[k]=(by[k]||0)+(+d.amount||0)}
  const rows=Object.entries(by).sort((a,b)=>b[1]-a[1]),tot=rows.reduce((s,x)=>s+x[1],0);
  if(!rows.length||!tot)return '<div class="box"><h3>ABC-анализ клиентов</h3><p class="m">Нет выигранных сделок с клиентом за период</p></div>';
  let acc=0;const cls=rows.map(([k,v])=>{acc+=v;const p=acc/tot;const c=p<=.8||acc===v?'A':p<=.95?'B':'C';return [k,v,c]});
  const sumC=c=>cls.filter(x=>x[2]===c);const nm=k=>S.clients.has(k)?cname(k):coName(k)||'—';
  return `<div class="box"><h3>ABC-анализ клиентов</h3><p class="m" style="margin-top:0">A — дают 80% выручки, B — следующие 15%, C — остальные 5%.</p>${figs(['A','B','C'].map(c=>[c+': '+sumC(c).length,`клиентов · ${Math.round(sumC(c).reduce((s,x)=>s+x[1],0)/tot*100)}% выручки`]))}<div class="scroll" style="margin-top:10px"><table><tbody>${cls.slice(0,12).map(([k,v,c])=>`<tr><td><span class="abc ${c}">${c}</span> <button type="button" class="nm" style="font-weight:400" data-act="open" data-col="${S.clients.has(k)?'clients':'companies'}" data-id="${esc(k)}">${esc(nm(k))}</button></td><td class="rt">${esc(money(v))}</td><td class="rt m">${Math.round(v/tot*100)}%</td></tr>`).join('')}</tbody></table></div></div>`;
}
function abcProdBox(byProd){
  const tot=byProd.reduce((s,x)=>s+x[1],0);if(!tot)return '';let acc=0;
  const cls=byProd.map(([n,v])=>{acc+=v;const p=acc/tot;return [n,v,p<=.8||acc===v?'A':p<=.95?'B':'C']});
  return `<div class="box"><h3>ABC-анализ товаров</h3><div class="scroll"><table><tbody>${cls.slice(0,15).map(([n,v,c])=>`<tr><td><span class="abc ${c}">${c}</span> ${esc(n)}</td><td class="rt">${esc(money(v))}</td><td class="rt m">${Math.round(v/tot*100)}%</td></tr>`).join('')}</tbody></table></div></div>`;
}
function repeatBox(){
  const wins={};for(const d of vals('deals').filter(d=>byM(d)&&stOf(d)==='won'&&d.client)){(wins[d.client]=wins[d.client]||[]).push(d)}
  const buyers=Object.entries(wins);if(!buyers.length)return '<div class="box"><h3>Повторные продажи</h3><p class="m">Пока нет выигранных сделок</p></div>';
  const rep=buyers.filter(([,ds])=>ds.length>1);const at=d=>d.closedAt||d.updated||d.created||0;
  const gaps=[];for(const [,ds] of rep){const t=ds.map(at).sort((a,b)=>a-b);for(let i=1;i<t.length;i++)gaps.push((t[i]-t[i-1])/864e5)}
  const avgGap=gaps.length?Math.round(gaps.reduce((s,x)=>s+x,0)/gaps.length):null;
  const repRev=rep.reduce((s,[,ds])=>s+sum(ds.sort((a,b)=>at(a)-at(b)).slice(1)),0);
  const now=Date.now(),due=avgGap?buyers.map(([c,ds])=>[c,Math.max(...ds.map(at))]).filter(([c,t])=>(now-t)/864e5>avgGap&&!vals('deals').some(d=>hasCl(d,c)&&isOpen(d))).sort((a,b)=>a[1]-b[1]):[];
  return `<div class="box"><h3>Повторные продажи</h3>${figs([[Math.round(rep.length/buyers.length*100)+'%',`Купили повторно · ${rep.length} из ${buyers.length}`],[money(repRev),'Выручка с повторных'],[avgGap==null?'—':avgGap+' дн.','Между покупками в среднем']])}${due.length?`<h3 style="margin-top:14px">Пора предложить снова · ${due.length}</h3><p class="m" style="margin-top:0">Прошло больше среднего срока, открытых сделок нет.</p><ul class="tl">${due.slice(0,8).map(([c,t])=>`<li><div class="t"><button type="button" class="nm" data-act="open" data-col="clients" data-id="${esc(c)}">${esc(cname(c))}</button><div class="m">последняя покупка ${esc(fdate(ymd(new Date(t))))} · ${wins[c].length} покуп.</div></div><button type="button" class="ghost" data-act="new" data-col="deals" data-client="${esc(c)}">+ Сделка</button></li>`).join('')}</ul>`:''}</div>`;
}

/* ---- перенос из amoCRM и Bitrix24 ---- */
const I2F={
  clients:{name:'Имя / ФИО',last:'Фамилия',mid:'Отчество',phone:'Телефон',phone2:'Телефон 2',email:'Email',company:'Компания',position:'Должность',manager:'Ответственный',tags:'Теги',source:'Источник',created:'Дата создания',note:'Примечание',ext:'ID в старой CRM'},
  deals:{title:'Название сделки',amount:'Бюджет / сумма',stage:'Этап',pipe:'Воронка',manager:'Ответственный',contact:'Контакт',phone:'Телефон контакта',email:'Email контакта',company:'Компания',tags:'Теги',source:'Источник',created:'Дата создания',close:'Дата закрытия',note:'Примечание',ext:'ID в старой CRM'}
};
const I2RX=[['ext',/^(id|ид|идентификатор)$/],['title',/название сделки|^сделка$|^название$/],['amount',/бюджет|сумма|стоимость|^цена/],['pipe',/воронк|направлени/],['stage',/этап|стади|статус сделки|^статус$/],['manager',/ответствен/],['contact',/основной контакт|полное имя контакта|имя контакта|^контакт$|контакт:/],['last',/фамилия/],['mid',/отчество/],['name',/^(полное )?имя|фио|^контакт$/],['company',/компани|организаци/],['position',/должност/],['phone',/телефон|phone/],['email',/e-?mail|почта/],['tags',/тег/],['source',/источник/],['created',/дата создания|^создан/],['close',/дата закрытия|закрыт/],['note',/примечани|комментари|описани/]];
let i2={e:'clients',rows:[],head:[],map:[]};
function parseCSV(text){
  const t=text.replace(/^﻿/,'');const first=t.split(/\r?\n/,1)[0]||'';const sep=[';','\t',','].map(s=>[s,first.split(s).length]).sort((a,b)=>b[1]-a[1])[0][0];
  const rows=[];let row=[],f='',qt=false;
  for(let i=0;i<t.length;i++){const ch=t[i];
    if(qt){if(ch==='"'){if(t[i+1]==='"'){f+='"';i++}else qt=false}else f+=ch}
    else if(ch==='"'&&f==='')qt=true;else if(ch===sep){row.push(f);f=''}else if(ch==='\n'||ch==='\r'){if(ch==='\r'&&t[i+1]==='\n')i++;row.push(f);rows.push(row);row=[];f=''}else f+=ch}
  if(f!==''||row.length){row.push(f);rows.push(row)}
  return rows.map(r=>r.map(x=>x.trim())).filter(r=>r.some(Boolean));
}
function parseHTMLTable(text){const doc=new DOMParser().parseFromString(text,'text/html');return [...doc.querySelectorAll('tr')].map(tr=>[...tr.querySelectorAll('th,td')].map(c=>c.textContent.replace(/\s+/g,' ').trim())).filter(r=>r.some(Boolean))}
function i2Guess(){
  const used=new Set(),F=I2F[i2.e];
  i2.map=i2.head.map(h=>{const l=h.toLowerCase();for(const [k,rx] of I2RX){if(!F[k])continue;if(k==='phone'&&rx.test(l)){if(!used.has('phone')){used.add('phone');return 'phone'}if(F.phone2&&!used.has('phone2')){used.add('phone2');return 'phone2'}return ''}if(rx.test(l)&&!used.has(k)){used.add(k);return k}}return ''});
}
async function i2Load(file){
  const buf=await file.arrayBuffer();let text;try{text=new TextDecoder('utf-8',{fatal:true}).decode(buf)}catch(e){text=new TextDecoder('windows-1251').decode(buf)}
  if(/^PK/.test(text.slice(0,2))){toast('Это файл .xlsx. Сохраните его в Excel как «CSV UTF-8» и загрузите снова');return}
  i2Text(text);
}
function i2Text(text){
  const rows=/<table/i.test(text)?parseHTMLTable(text):parseCSV(text);
  if(rows.length<2){i2={...i2,rows:[],head:[],map:[]};i2Paint();toast('Не нашли строк: нужна первая строка с названиями столбцов');return}
  i2.head=rows[0];i2.rows=rows.slice(1);i2Guess();i2Paint();
}
function i2Paint(){
  const F=I2F[i2.e],box=$('#i2m');if(!box)return;
  if(!i2.head.length){box.innerHTML='';$('#i2go').disabled=true;return}
  box.innerHTML=`<p class="m">Строк: <b>${i2.rows.length}</b>. Проверьте, куда пойдёт каждый столбец:</p><div class="scroll"><table><thead><tr><th>Столбец в файле</th><th>Пример</th><th>Поле в Qoldau</th></tr></thead><tbody>${i2.head.map((h,i)=>`<tr><td>${esc(h)}</td><td class="m">${esc(String((i2.rows.find(r=>r[i])||[])[i]||'').slice(0,40))}</td><td><select data-i2="${i}" aria-label="Поле для столбца ${esc(h)}"><option value="">— не переносить —</option>${Object.entries(F).map(([k,v])=>`<option value="${k}" ${i2.map[i]===k?'selected':''}>${esc(v)}</option>`).join('')}</select></td></tr>`).join('')}</tbody></table></div>`;
  $('#i2go').disabled=false;
}
const i2Date=s=>{s=String(s||'').trim();let m=s.match(/^(\d{1,2})\.(\d{1,2})\.(\d{4})(?:\s+(\d{1,2}):(\d{2}))?/);if(m)return new Date(+m[3],+m[2]-1,+m[1],+(m[4]||12),+(m[5]||0)).getTime();m=s.match(/^(\d{4})-(\d{2})-(\d{2})/);if(m)return new Date(+m[1],+m[2]-1,+m[3],12).getTime();return null};
const i2Num=s=>{const v=parseFloat(String(s||'').replace(/\s| /g,'').replace(/[^\d.,-]/g,'').replace(',','.'));return isFinite(v)?v:0};
function i2Src(s){const l=String(s||'').toLowerCase();if(!l)return '';const k=Object.keys(SRC).find(k=>k&&(SRC[k].toLowerCase()===l||l.includes(SRC[k].toLowerCase())));if(k)return k;if(/сайт|site|форм/.test(l))return Object.keys(SRC).find(k=>/сайт/i.test(SRC[k]))||'';if(/звон|call/.test(l))return Object.keys(SRC).find(k=>/звон/i.test(SRC[k]))||'';if(/реклам|ads|google|yandex|instagram|facebook/.test(l))return Object.keys(SRC).find(k=>/реклам/i.test(SRC[k]))||'';if(/рекоменд|сарафан/.test(l))return Object.keys(SRC).find(k=>/рекоменд/i.test(SRC[k]))||'';return ''}
function i2Run(){
  const F=I2F[i2.e],get=(r,k)=>{const i=i2.map.indexOf(k);return i<0?'':String(r[i]||'').trim()};
  const exts=new Set(vals(i2.e).flatMap(x=>Array.isArray(x.ext)?x.ext:[x.ext]).filter(Boolean)); // ext — «imp:…» или список вместе с каналами заявок
  const byPhone={},byEmail={},byName={};const idx=c=>{const d=digits(c.phone);if(d.length>=10)byPhone[d]=c.id;const d2=digits(c.phone2);if(d2.length>=10)byPhone[d2]=c.id;if(c.email)byEmail[c.email.toLowerCase()]=c.id;if(c.name)byName[nName(c.name)]=c.id};vals('clients').forEach(idx);
  const coBy={};vals('companies').forEach(c=>coBy[nName(c.name)]=c.id);
  const coId=n=>{if(!n)return '';const k=nName(n);if(coBy[k])return coBy[k];const c={id:uid(),name:n,manager:'',created:Date.now()};put('companies',c,true);coBy[k]=c.id;nCo++;return c.id};
  const multi=v=>v.split(/[,;]\s*/).map(x=>x.trim()).filter(Boolean);
  let nNew=0,nSkip=0,nCo=0,nCl=0;const badSt=new Set(),badPipe=new Set();
  IMPORTING=true;
  try{
    for(const r of i2.rows){
      const ext=get(r,'ext');if(ext&&exts.has('imp:'+ext)){nSkip++;continue}
      const created=i2Date(get(r,'created'))||Date.now(),tags=multi(get(r,'tags')),mgr=get(r,'manager');
      if(i2.e==='clients'){
        const name=[get(r,'last'),get(r,'name'),get(r,'mid')].filter(Boolean).join(' ')||get(r,'phone')||get(r,'email');if(!name)continue;
        const phones=multi(get(r,'phone')),ph=phones[0]||'',ph2=get(r,'phone2')||phones[1]||'',em=multi(get(r,'email'))[0]||'';
        const dup=(digits(ph).length>=10&&byPhone[digits(ph)])||(em&&byEmail[em.toLowerCase()]);if(dup){nSkip++;continue}
        const co=get(r,'company');const c={id:uid(),name,phone:ph?fmtPhone(ph):'',phone2:ph2?fmtPhone(ph2):'',email:em,companyId:coId(co),company:'',position:get(r,'position'),status:'lead',source:i2Src(get(r,'source')),manager:mgr,tags,note:get(r,'note'),created,ext:ext?'imp:'+ext:''};
        put('clients',c,true);idx(c);nNew++;
      }else{
        const title=get(r,'title');if(!title){nSkip++;continue}
        const pn=get(r,'pipe');let P=pn?pipes().find(p=>nName(p.name)===nName(pn)):null;if(pn&&!P)badPipe.add(pn);P=P||pipes().find(p=>p.id===cp())||pipes()[0];
        const sn=get(r,'stage'),ln=nName(sn);let st=allSt(P.id).find(s=>nName(s.name)===ln);
        if(!st&&ln){if(/успешн|выигр|оплачен|сделка заключена|won/.test(ln))st=WON;else if(/не реализ|проигр|провал|отказ|lost|закрыто и не/.test(ln))st=LOST;else badSt.add(sn)}
        st=st||openSt(P.id)[0];
        const cn=get(r,'contact'),ph=multi(get(r,'phone'))[0]||'',em=multi(get(r,'email'))[0]||'',co=get(r,'company');
        let cid=(digits(ph).length>=10&&byPhone[digits(ph)])||(em&&byEmail[em.toLowerCase()])||(cn&&byName[nName(cn)])||'';
        const coid=co?coId(co):'';
        if(!cid&&(cn||ph||em)){const c={id:uid(),name:cn||ph||em,phone:ph?fmtPhone(ph):'',email:em,companyId:coid,company:'',position:'',status:st.id==='won'?'client':'lead',source:i2Src(get(r,'source')),manager:mgr,created};put('clients',c,true);idx(c);cid=c.id;nCl++}
        const close=i2Date(get(r,'close'));
        const d={id:uid(),title,amount:i2Num(get(r,'amount')),pipe:P.id,stage:st.id,client:cid,companyId:coid,manager:mgr,source:i2Src(get(r,'source')),tags,note:get(r,'note'),created,ext:ext?'imp:'+ext:'',stageAt:created,_noRules:true};
        if(st.id==='won'||st.id==='lost')d.closedAt=close||created;else if(close)d.closeDate=ymd(new Date(close));
        if(badSt.has(sn))d.note=[d.note,'Этап в старой CRM: '+sn].filter(Boolean).join('\n');
        put('deals',d,true);nNew++;
      }
    }
  }finally{IMPORTING=false}
  const what=i2.e==='clients'?'контактов':'сделок';
  const msg=`Перенесено ${what}: ${nNew}${nCl?`, новых контактов: ${nCl}`:''}${nCo?`, компаний: ${nCo}`:''}${nSkip?`, пропущено (уже есть или пусто): ${nSkip}`:''}`;
  audit('import',msg);$('#imp2').close();i2={e:i2.e,rows:[],head:[],map:[]};render();toast(msg);
  if(badSt.size||badPipe.size)setTimeout(()=>toast(`${badPipe.size?'Не нашли воронки: '+[...badPipe].slice(0,3).join(', ')+' — сделки в текущей. ':''}${badSt.size?'Не нашли этапы: '+[...badSt].slice(0,4).join(', ')+' — сделки на первом этапе, старый этап в примечании.':''}`),3500);
}
/* ---- сегменты клиентов (давность, частота, сумма) ---- */
const SEG={best:['Лучшие','3+ покупки, последняя до 90 дн.','#7ee0b0'],loyal:['Постоянные','2+ покупки, последняя до 180 дн.','#8fd3ff'],new:['Новые','1 покупка до 90 дн. назад','#7fb2ff'],once:['Разовые','1 покупка 90–180 дн. назад','#ffd27a'],risk:['Под угрозой ухода','2+ покупки, но больше 180 дн. тишины','#ff9f5c'],lost:['Потерянные','1 покупка больше 180 дн. назад','#7d8fa3'],none:['Без покупок','Выигранных сделок нет','#5d6b7a']};
let segCache=null;
function segMap(){
  const key=S.deals.size+':'+S.clients.size+':'+Math.max(0,...vals('deals').map(d=>d.updated||0));
  if(segCache&&segCache.key===key)return segCache.m;
  const w={},now=Date.now(),at=d=>d.closedAt||d.updated||d.created||0;
  for(const d of vals('deals'))if(stOf(d)==='won'&&d.client){const x=w[d.client]||(w[d.client]={f:0,m:0,last:0});x.f++;x.m+=+d.amount||0;x.last=Math.max(x.last,at(d))}
  const m={};for(const c of vals('clients')){const x=w[c.id];if(!x){m[c.id]={s:'none',f:0,m:0,r:null};continue}const r=Math.floor((now-x.last)/864e5);
    const s=x.f>=3&&r<=90?'best':x.f>=2&&r<=180?'loyal':x.f>=2?'risk':r<=90?'new':r<=180?'once':'lost';m[c.id]={s,f:x.f,m:x.m,r}}
  segCache={key,m};return m;
}
const segChip=id=>{const x=segMap()[id];if(!x||x.s==='none')return '';const [n,,c]=SEG[x.s];return ` <span class="seg" style="--c:${c}" title="${esc(SEG[x.s][1])}">${esc(n)}</span>`};
function segBox(){
  const sm=segMap(),cl=vals('clients').filter(byM);const cnt={},rev={};for(const c of cl){const x=sm[c.id];if(!x)continue;cnt[x.s]=(cnt[x.s]||0)+1;rev[x.s]=(rev[x.s]||0)+x.m}
  return `<div class="box"><h3>Сегменты клиентов</h3><p class="m" style="margin-top:0">По давности, частоте и сумме покупок. Нажмите сегмент, чтобы открыть список.</p><ul class="tl">${Object.keys(SEG).filter(k=>cnt[k]).map(k=>`<li style="grid-template-columns:minmax(0,1fr) auto;padding:8px 12px"><div class="t" data-act="seg-go" data-v="${k}"><div><span class="seg" style="--c:${SEG[k][2]}">${esc(SEG[k][0])}</span> · ${cnt[k]}</div><div class="m">${esc(SEG[k][1])}</div></div><span>${rev[k]?esc(money(rev[k])):''}</span></li>`).join('')||'<li class="m" style="display:block;padding:10px 14px">Нет контактов</li>'}</ul></div>`;
}

/* ---- связанные сделки ---- */
function linkSec(rec){
  const ln=(Array.isArray(rec.links)?rec.links:[]).filter(id=>S.deals.has(id));
  const same=vals('deals').filter(d=>d.id!==rec.id&&!ln.includes(d.id));const cl=rec.client;
  same.sort((a,b)=>((b.client===cl&&cl)?1:0)-((a.client===cl&&cl)?1:0)||(b.created||0)-(a.created||0));
  return `<div class="sec"><h3>Связанные сделки${ln.length?' · '+ln.length:''}</h3><div class="links" style="margin:6px 0 8px">${ln.map(id=>{const d=S.deals.get(id);return `<span class="cpill"><button type="button" class="ghost" data-act="jump" data-col="deals" data-id="${esc(id)}">${esc(d.title)} · ${esc(money(d.amount))} · ${esc(stObj(stOf(d),pipeOf(d)).name)}</button><button type="button" class="ic ghost" data-act="lk-del" data-id="${esc(id)}" aria-label="Убрать связь">✕</button></span>`}).join('')}<button type="button" class="ghost" data-act="lk-rep">Повторная сделка</button></div>${same.length?`<div class="comp"><div class="g"><select id="dlk" aria-label="Связать со сделкой" style="flex:1">${same.slice(0,300).map(d=>`<option value="${esc(d.id)}">${esc(d.title)}${d.client?' · '+esc(cname(d.client)):''} · ${esc(money(d.amount))}</option>`).join('')}</select><button type="button" data-act="lk-add">Связать</button></div></div>`:''}</div>`;
}
function linkSet(a,b,on){
  for(const [x,y] of [[a,b],[b,a]]){const d=S.deals.get(x);if(!d)continue;const l=new Set(Array.isArray(d.links)?d.links:[]);on?l.add(y):l.delete(y);put('deals',{...d,links:[...l]},true)}
  const A=S.deals.get(a),B=S.deals.get(b);if(A&&B)log('deals/'+a,(on?'Связана со сделкой: ':'Убрана связь со сделкой: ')+B.title);renderSide(true);
}
function repeatDeal(){
  if(!dr||dr.col!=='deals')return;const d=S.deals.get(dr.id);if(!d)return;
  const n={id:uid(),title:d.title.replace(/ \(повтор\)$/,'')+' (повтор)',amount:+d.amount||0,pipe:pipeOf(d),stage:openSt(pipeOf(d))[0].id,client:d.client||'',contacts:Array.isArray(d.contacts)?[...d.contacts]:[],companyId:d.companyId||'',manager:d.manager||'',source:d.source||'',tags:Array.isArray(d.tags)?[...d.tags]:[],items:Array.isArray(d.items)?d.items.map(x=>({...x})):[],discount:d.discount||0,vat:d.vat||'',links:[d.id],created:Date.now(),stageAt:Date.now()};
  put('deals',n,true);put('deals',{...d,links:[...new Set([...(Array.isArray(d.links)?d.links:[]),n.id])]},true);
  log('deals/'+n.id,'Повторная сделка по «'+d.title+'»');log('deals/'+d.id,'Создана повторная сделка: '+n.title);autoTask&&autoTask(n);
  openDr('deals',n.id,null,null);toast('Повторная сделка создана');render();
}

/* ---- комментарии руководителя ---- */
const canBoss=()=>['admin','head'].includes(role());
const bossOpen=()=>vals('notes').filter(n=>n.type==='boss'&&!n.seen).filter(n=>{const [c,id]=String(n.ref).split('/');const d=S[c]&&S[c].get(id);if(!d)return false;const me=myMgr();return me?d.manager===me:byM(d)});
function bossBox(){const l=bossOpen().sort((a,b)=>(b.at||0)-(a.at||0));if(!l.length)return '';
  return `<div class="box boss"><h3>Комментарии руководителя · ${l.length}</h3><ul class="tl">${l.slice(0,8).map(n=>{const [c,id]=n.ref.split('/');const d=S[c].get(id);return `<li style="grid-template-columns:minmax(0,1fr) auto;padding:8px 12px"><div class="t" data-act="open" data-col="${esc(c)}" data-id="${esc(id)}"><div>${esc(n.text)}</div><div class="m">${esc(d.title||d.name||'')} · ${esc(pname_(n.by)||'Руководитель')} · ${esc(fstamp(n.at))}</div></div><button type="button" class="ghost" data-act="boss-ok" data-id="${esc(n.id)}">Принято</button></li>`}).join('')}</ul></div>`}
const bossCnt=id=>vals('notes').filter(n=>n.type==='boss'&&!n.seen&&n.ref==='deals/'+id).length;

/* ---- недавно открытые ---- */
const recent=()=>{try{return JSON.parse(pref('crm-recent','[]')).filter(x=>S[x.c]&&S[x.c].has(x.id))}catch(e){return []}};
function addRecent(c,id){if(!['deals','clients','companies','tasks','products'].includes(c))return;const l=recent().filter(x=>!(x.c===c&&x.id===id));l.unshift({c,id});setPref('crm-recent',JSON.stringify(l.slice(0,12)))}
const RCN={deals:'Сделка',clients:'Контакт',companies:'Компания',tasks:'Задача',products:'Товар'};
function recentBox(){const l=recent();if(!l.length)return '';
  return `<div class="box"><h3>Недавно открытые</h3><div class="links">${l.slice(0,10).map(x=>{const r=S[x.c].get(x.id);return `<button type="button" class="ghost" data-act="open" data-col="${x.c}" data-id="${esc(x.id)}"><span class="m">${RCN[x.c]}:</span> ${esc(r.title||r.name||r.text||'')}</button>`}).join('')}</div></div>`}
/* ---- свои шаблоны документов ---- */
let docName='Документ';
const docTpls=()=>{const s=S.settings.get('docs');return Array.isArray(s&&s.list)?s.list:[]};
const extra=()=>S.settings.get('extra')||{id:'extra'};
function docTplBox(){
  return `<div class="box"><h3>Свои шаблоны документов</h3><p class="m">Доверенность, накладная, коммерческое письмо — любой текст с подстановками как в договоре: {номер}, {дата}, {продавец}, {бин}, {руководитель}, {покупатель}, {бин_покупателя}, {товары}, {сумма} и другие. Кнопка появится в карточке сделки рядом со счётом и актом. Сохраняется сразу.</p>${docTpls().map((x,i)=>`<div class="dtp"><div class="g"><input data-dt="${i}" data-k="name" value="${esc(x.name||'')}" aria-label="Название шаблона" placeholder="Название" style="flex:1"><button type="button" class="ghost" data-act="dt-del" data-i="${i}">Удалить</button></div><textarea data-dt="${i}" data-k="body" aria-label="Текст шаблона ${esc(x.name||'')}" style="min-height:180px;font-size:14px">${esc(x.body||'')}</textarea></div>`).join('')}<button type="button" data-act="dt-add">+ Шаблон документа</button></div>
  <div class="box"><h3>Дни рождения клиентов</h3><label class="chk"><input type="checkbox" id="bdon" ${extra().bdOff?'':'checked'}> Накануне дня рождения ставить ответственному задачу «Поздравить»</label><p class="m">Задача появляется за день до даты из карточки контакта. Сохраняется сразу.</p></div>`;
}
async function saveDocTpls(list,msg){await put('settings',{id:'docs',list},true);audit('settings',msg)}

/* ---- скачать документ: PDF и HTML ---- */
let dlNs=null,h2pP=null;
const loadH2P=()=>h2pP||(h2pP=new Promise((ok,no)=>{const s=document.createElement('script');s.src='https://cdnjs.cloudflare.com/ajax/libs/html2pdf.js/0.10.1/html2pdf.bundle.min.js';s.onload=()=>window.html2pdf?ok(window.html2pdf):no(new Error('no lib'));s.onerror=()=>{h2pP=null;no(new Error('load'))};document.head.appendChild(s)}));
const docFile=ext=>(docName||'Документ').replace(/[\\/:*?"<>|]+/g,' ').replace(/\s+/g,' ').trim().slice(0,120)+'.'+ext;
function docPaper(){const w=document.createElement('div');w.style.cssText='position:fixed;left:-10000px;top:0;width:180mm;background:#fff;color:#111;font:13px/1.5 Arial,sans-serif;padding:0';w.innerHTML=$('#docv').innerHTML;for(const el of w.querySelectorAll('*'))el.style.color=el.style.color||'#111';document.body.appendChild(w);return w}
async function dlSave(name,data){
  try{await dlNs.save({filename:name,data});toast('Файл сохранён: '+name)}
  catch(e){const c=e&&e.code;if(c==='declined')return;if(c==='rate_limited'){toast('Окно сохранения уже открыто');return}if(c==='host_unavailable'){toast('Здесь нельзя сохранять файлы — откройте CRM в браузере на компьютере');return}toast('Не удалось сохранить файл'+(c?' ('+c+')':''))}
}
async function docPdf(b){
  if(!dlNs)return;const old=b.textContent;b.disabled=true;b.textContent='Готовим PDF…';let w=null;
  try{const h2p=await loadH2P();w=docPaper();
    const blob=await h2p().set({margin:[12,14,14,14],image:{type:'jpeg',quality:.96},html2canvas:{scale:2,backgroundColor:'#ffffff',useCORS:false},jsPDF:{unit:'mm',format:'a4',orientation:'portrait'},pagebreak:{mode:['css','legacy']}}).from(w).outputPdf('blob');
    w.remove();w=null;b.textContent=old;b.disabled=false;await dlSave(docFile('pdf'),blob)}
  catch(e){toast('Не удалось собрать PDF. Скачайте HTML и сохраните его в PDF из браузера')}
  finally{if(w)w.remove();b.textContent=old;b.disabled=false}
}
function docHtmlFile(){
  const t=esc(docName||'Документ');
  return `<!DOCTYPE html><html lang="ru"><head><meta charset="utf-8"><title>${t}</title><style>body{font:14px/1.5 Arial,sans-serif;color:#111;background:#fff;max-width:190mm;margin:12mm auto;padding:0 8mm}@page{size:A4;margin:12mm}@media print{body{margin:0;padding:0}}</style></head><body>${$('#docv').innerHTML}<script>addEventListener('load',()=>setTimeout(()=>print(),300))<\/script></body></html>`;
}

/* ---- задачи на дни рождения ---- */
let bdLast=Date.now();
function bdTasks(){
  if(extra().bdOff||mode==='wait'||!S.clients.size)return;const nowT=Date.now();if(nowT-bdLast<60000)return;bdLast=nowT;
  const n0=new Date();n0.setHours(0,0,0,0);const gone=new Set(vals('trash').map(t=>t.rid));
  for(const c of vals('clients')){
    const p=String(c.birthday||'').split('-');if(p.length!==3||!+p[1]||!+p[2])continue;
    let d=new Date(n0.getFullYear(),+p[1]-1,+p[2]);if((d-n0)/864e5<-1)d=new Date(n0.getFullYear()+1,+p[1]-1,+p[2]);
    const k=Math.round((d-n0)/864e5);if(k<0||k>1)continue;
    const id='bd'+d.getFullYear()+'_'+c.id;if(S.tasks.has(id)||gone.has(id))continue;
    const age=+p[0]>1900?d.getFullYear()-+p[0]:0;
    put('tasks',{id,text:`Поздравить с днём рождения: ${c.name}${age?' ('+age+')':''}`,type:'call',due:ymd(d),client:c.id,manager:c.manager||'',created:Date.now(),auto:'bd'},true);
  }
}

/* ---- менеджеры по месяцам ---- */
function mgrMonths(P){
  const n=new Date(),ms=[];for(let i=5;i>=0;i--){const a=new Date(n.getFullYear(),n.getMonth()-i,1),b=new Date(n.getFullYear(),n.getMonth()-i+1,1);ms.push([a.getTime(),b.getTime(),a.toLocaleDateString('ru-RU',{month:'short'}).replace('.','')])}
  const won=vals('deals').filter(d=>byM(d)&&pipeOf(d)===P&&stOf(d)==='won');const at=d=>d.closedAt||d.updated||0;
  const mg=[...new Set(won.map(d=>d.manager||'Не назначен'))];
  if(!mg.length)return '<div class="box"><h3>Менеджеры по месяцам</h3><p class="m">Выигранных сделок пока нет</p></div>';
  const cell=(m,[a,b])=>won.filter(d=>(d.manager||'Не назначен')===m&&at(d)>=a&&at(d)<b);
  const rows=mg.map(m=>{const v=ms.map(x=>sum(cell(m,x)));return {m,v,c:ms.map(x=>cell(m,x).length)}}).sort((x,y)=>y.v[5]-x.v[5]||y.v.reduce((s,a)=>s+a,0)-x.v.reduce((s,a)=>s+a,0));
  const mx=Math.max(1,...rows.flatMap(r=>r.v));
  const dl=(a,b)=>!b?(a?'новое':''):Math.round((a-b)/b*100);
  return `<div class="box wide"><h3>Менеджеры по месяцам</h3><p class="m" style="margin-top:0">Выручка по выигранным сделкам за 6 месяцев, по дате закрытия. Последний столбец — этот месяц к прошлому.</p><div class="scroll"><table class="mm"><thead><tr><th>Менеджер</th>${ms.map(x=>`<th class="rt">${esc(x[2])}</th>`).join('')}<th class="rt">Изм.</th></tr></thead><tbody>${rows.map(r=>{const d=dl(r.v[5],r.v[4]);return `<tr><td>${esc(r.m)}</td>${r.v.map((v,i)=>`<td class="rt"><div class="hm" style="--p:${Math.round(v/mx*100)}%">${v?esc(money(v)):'—'}</div>${r.c[i]?`<div class="m">${r.c[i]} сдел.</div>`:''}</td>`).join('')}<td class="rt ${typeof d==='number'?(d>=0?'up':'dn2'):''}">${typeof d==='number'?(d>0?'+':'')+d+'%':esc(d)}</td></tr>`}).join('')}</tbody></table></div></div>`;
}
/* ---- сотрудники и роли ---- */
// Роли работают внутри CRM: скрывают кнопки и разделы. Технически участник с правом записи в базу может обойти их своим кодом.
let usr=null,ME={id:null,isOwner:false,canEdit:false},NAMES={},assetsNs=null,atab='team',audWho='',audQ='',ruleDraft=null;
const team=()=>S.settings.get('team')||{id:'team',list:[],ownOnly:false};
const myEntry=()=>ME.id?team().list.find(x=>x.uid===ME.id)||null:null;
const ROLES={admin:'Администратор',head:'Руководитель',manager:'Менеджер'};
function role(){if(EMB)return ME.crmRole||'manager';if(!usr||!ME.id||ME.isOwner)return 'admin';const l=team().list;if(!l.length)return 'admin';const e=myEntry();return e&&ROLES[e.role]?e.role:'manager'}
const CAN={admin:['delete','export','settings','admin','roles','rules'],head:['delete','export','admin','rules'],manager:[]};
const can=x=>CAN[role()].includes(x);
const myMgr=()=>EMB?(ME.mgr||''):(myEntry()||{}).mgr||'';
const pname_=id=>NAMES[id]||(id===ME.id?'Вы':'Сотрудник');
function needNames(ids){if(!usr)return;const miss=[...new Set(ids)].filter(i=>i&&!(i in NAMES));if(!miss.length)return;miss.forEach(i=>NAMES[i]='');usr.profiles(miss).then(ps=>{let ch=false;for(const i of miss){const n=(ps[i]&&ps[i].name)||'';if(n){NAMES[i]=n;ch=true}}if(ch&&view==='admin')render()}).catch(()=>{})}

/* ---- журнал действий: один документ на сотрудника в день ---- */
const AUD_COLS={deals:'Сделка',clients:'Контакт',companies:'Компания',tasks:'Задача',products:'Товар'};
const AUD_M={clients:1,products:1};const audV=(col,f,m)=>AUD_M[col]?m:f;
const AUD_SKIP=['updated','updBy','by','hist','stageAt','ruled','docNo','items','payments'];
const audN=v=>v===undefined||v===null||v===''||v===0?'':JSON.stringify(v);
const recTitle=r=>String((r&&(r.title||r.name||r.text))||'без названия').slice(0,80);
let audBuf=[],audT=0,audBusy=false;
function audit(act,text){audBuf.push({at:Date.now(),act,text:String(text).slice(0,300)});clearTimeout(audT);audT=setTimeout(audFlush,1200)}
async function audFlush(){
  if(audBusy||!audBuf.length||mode==='wait')return;audBusy=true;
  const day=today(),id=day+'_'+(ME.id||'local').replace(/[^\w.~:@+-]/g,'');
  const cur=S.audit.get(id);const items=[...(cur&&Array.isArray(cur.items)?cur.items:[]),...audBuf].slice(-1000);audBuf=[];
  await putX('audit',{id,day,uid:ME.id||'',items});
  audBusy=false;if(audBuf.length)audFlush();
}
function auditChange(col,old,r){
  const t=AUD_COLS[col];
  if(!old){audit('create',`${t} ${audV(col,'создана','создан')}: ${recTitle(r)}`);return}
  const lab=Object.fromEntries(fieldsOf(col).map(([k,l])=>[k,l]));
  const ch=[...new Set([...Object.keys(old),...Object.keys(r)])].filter(k=>!AUD_SKIP.includes(k)&&audN(old[k])!==audN(r[k]));
  if(col==='deals'){if(JSON.stringify(old.items||[])!==JSON.stringify(r.items||[]))ch.push('товары');if(JSON.stringify(old.payments||[])!==JSON.stringify(r.payments||[]))ch.push('оплаты')}
  if(!ch.length)return;
  const fmt=k=>{const l=lab[k]||k;if(k==='stage')return `${l}: ${stObj(stOf(old),pipeOf(old)).name} → ${stObj(r.stage,pipeOf(r)).name}`;if(['amount','manager','status','price','stock'].includes(k))return `${l}: ${old[k]??'—'} → ${r[k]??'—'}`;return l};
  audit('update',`${t} «${recTitle(r)}»: ${ch.slice(0,6).map(fmt).join('; ')}`);
}
function subQ(col,q){q.onSnapshot(snap=>{const m=new Map;for(const d of snap.docs){const v=d.data();const id=v.id||d.id;m.set(id,{...v,id})}S[col]=m;if(view==='admin')render()},()=>{})}
let pruned=false;
async function prune(){
  if(pruned||!can('roles')||!ready())return;pruned=true;
  const tcut=Date.now()-30*864e5;for(const t of vals('trash'))if((t.at||0)<tcut)delX('trash',t.id);
  const acut=ymd(new Date(Date.now()-90*864e5));
  if(mode==='db'){try{const s=await db.collection('audit').where('day','<',acut).limit(200).get();for(const d of s.docs)await db.doc('audit/'+d.id).delete()}catch(e){}}
  else for(const a of vals('audit'))if(a.day<acut)delX('audit',a.id);
}

/* ---- правила «если — то» ---- */
const rulesList=()=>{const r=S.settings.get('rules');return r&&Array.isArray(r.list)?r.list:[]};
const RULE_ACT={task:'Поставить задачу',tag:'Добавить тег',manager:'Назначить ответственного',status:'Сменить статус контакта',wa:'Отправить клиенту WhatsApp',note:'Записать примечание'};
const RULE_WHEN={new:'Создана новая сделка',stage:'Сделка перешла на этап',idle:'Сделка стоит на этапе дольше N дней'};
function ruleText(r){
  const w=r.when==='stage'?`Сделка перешла на этап «${stObj(r.stage,r.pipe).name}»${pipes().length>1?' ('+pName(r.pipe)+')':''}`:r.when==='idle'?`Сделка стоит на этапе ${r.days} дн. и больше${r.stage?' («'+stObj(r.stage,r.pipe).name+'»)':''}`:'Создана новая сделка';
  const c=[r.minAmt?`бюджет от ${money(r.minAmt)}`:'',r.src?`источник «${SRC[r.src]||r.src}»`:''].filter(Boolean).join(', ');
  const a=r.act==='task'?`задача «${r.text}» (${TT[r.type]||'Задача'}, через ${r.due||0} дн.)`:r.act==='tag'?`тег «${r.val}»`:r.act==='manager'?(r.val==='rr'?'ответственный по очереди':`ответственный ${r.val}`):r.act==='status'?`статус контакта «${CST[r.val]||r.val}»`:r.act==='wa'?`WhatsApp: «${String(r.text).slice(0,60)}»`:`примечание «${String(r.text).slice(0,60)}»`;
  return `Если: ${w}${c?', '+c:''} → ${a}`;
}
function runRules(trig,d){
  for(const r of rulesList()){
    if(!r.on||r.when!==trig)continue;
    if(trig==='stage'&&(r.stage!==d.stage||(r.pipe&&r.pipe!==pipeOf(d))))continue;
    if(r.minAmt&&(+d.amount||0)<+r.minAmt)continue;
    if(r.src&&d.source!==r.src)continue;
    applyRule(r,d,trig);
  }
}
function applyRule(r,d,trig){
  const ref='deals/'+d.id,c=S.clients.get(d.client),tag='Правило: ';
  if(r.act==='task'){const id=trig==='idle'?('r'+r.id+'_'+d.id+'_'+(d.stageAt||0)).replace(/[^\w-]/g,''):uid();if(S.tasks.has(id))return;putX('tasks',{id,text:fillTpl(r.text,{col:'deals',id:d.id}),type:r.type||'call',deal:d.id,client:d.client||'',manager:d.manager||'',due:addDays(+r.due||0),done:false,created:Date.now(),updated:Date.now()});log(ref,tag+'задача «'+r.text+'»')}
  else if(r.act==='tag'){const ts=String(d.tags||'').split(',').map(s=>s.trim()).filter(Boolean);if(ts.includes(r.val))return;putX('deals',{...S.deals.get(d.id),tags:[...ts,r.val].join(', ')});log(ref,tag+'тег «'+r.val+'»')}
  else if(r.act==='manager'){const m=r.val==='rr'?nextMgr():r.val;if(!m||d.manager===m)return;putX('deals',{...S.deals.get(d.id),manager:m});log(ref,tag+'ответственный '+m)}
  else if(r.act==='status'){if(!c||c.status===r.val)return;putX('clients',{...c,status:r.val});log('clients/'+c.id,tag+'статус «'+(CST[r.val]||r.val)+'»')}
  else if(r.act==='note')log(ref,tag+fillTpl(r.text,{col:'deals',id:d.id}));
  else if(r.act==='wa'){if(trig==='idle')return;const ph=c&&waNorm(c.phone);if(!mcp||waState!=='ok'||!ph||ph.length<11){log(ref,tag+'WhatsApp не отправлен — нет подключения или телефона');return}waSend(ph,fillTpl(r.text,{col:'deals',id:d.id}))}
  render();
}
let idleAt=0;
function runIdle(){
  if(Date.now()-idleAt<60000||!ready())return;idleAt=Date.now();
  const rs=rulesList().filter(r=>r.on&&r.when==='idle'&&+r.days>0);if(!rs.length)return;
  for(const d of vals('deals')){if(!isOpen(d))continue;
    for(const r of rs){if(r.pipe&&r.pipe!==pipeOf(d))continue;if(r.stage&&r.stage!==d.stage)continue;if(daysOn(d)<+r.days)continue;if(r.minAmt&&(+d.amount||0)<+r.minAmt)continue;if(r.src&&d.source!==r.src)continue;
      const k=d.stageAt||d.created||0;if(d.ruled&&d.ruled[r.id]===k)continue;
      putX('deals',{...S.deals.get(d.id),ruled:{...(d.ruled||{}),[r.id]:k}});applyRule(r,S.deals.get(d.id),'idle')}}
}

/* ---- файлы ---- */
const FTYPES={pdf:'application/pdf',png:'image/png',jpg:'image/jpeg',jpeg:'image/jpeg',gif:'image/gif',webp:'image/webp',svg:'image/svg+xml',mp4:'video/mp4',webm:'video/webm',csv:'text/csv',txt:'text/plain',md:'text/markdown',json:'application/json'};
const fsize=n=>n>1048576?(n/1048576).toFixed(1)+' МБ':Math.max(1,Math.round(n/1024))+' КБ';
const okAid=a=>/^[\w-]{1,64}$/.test(String(a||''));
function filesSec(ref){
  const fs=vals('files').filter(f=>f.ref===ref&&okAid(f.aid)).sort((a,b)=>(b.at||0)-(a.at||0));
  return `<div class="sec"><h3>Файлы · ${fs.length}</h3>${fs.length?`<div class="files">${fs.map(f=>`<div class="fil">${/^image\//.test(f.type)?`<a href="/_blob/${f.aid}" target="_blank" rel="noopener"><img src="/_blob/${f.aid}" alt="${esc(f.name)}" loading="lazy"></a>`:''}<a href="/_blob/${f.aid}" target="_blank" rel="noopener" class="fn">${esc(f.name)}</a><span class="m">${esc(fsize(+f.size||0))} · ${esc(fdate(ymd(new Date(f.at||0))))}</span><button type="button" class="ic ghost" data-act="f-del" data-id="${esc(f.id)}" aria-label="Удалить файл">✕</button></div>`).join('')}</div>`:''}${assetsNs?`<label class="btn up" style="margin-top:8px">+ Прикрепить файл<input type="file" id="fup" multiple accept=".pdf,.png,.jpg,.jpeg,.gif,.webp,.svg,.mp4,.webm,.csv,.txt,.md,.json" style="display:none"></label><div class="m">PDF, фото, видео, CSV, текст · до 32 МБ. Word и Excel сохраните как PDF.</div>`:`<p class="m">${mode==='db'?'Прикреплять файлы могут сотрудники с правом редактирования страницы.':'Файлы доступны, когда CRM открыта на claude.ai.'}</p>`}</div>`;
}
async function uploadFiles(list,ref){
  if(!assetsNs)return;
  for(const f of list){
    const ext=(f.name.split('.').pop()||'').toLowerCase();const type=Object.values(FTYPES).includes(f.type)?f.type:FTYPES[ext];
    if(!type){toast(`«${f.name}»: такой тип не поддерживается — сохраните как PDF`);continue}
    if(f.size>32*1048576){toast(`«${f.name}» больше 32 МБ`);continue}
    toast(`Загружаем «${f.name}»…`);
    try{const r=await assetsNs.upload(f,{type});await putX('files',{id:uid(),ref,aid:r.id,name:f.name.slice(0,200),type:r.contentType||type,size:r.sizeBytes||f.size,at:Date.now(),by:ME.id||''});log(ref,'Прикреплён файл: '+f.name);toast('Файл прикреплён');if(dr)renderSide()}
    catch(e){toast(e&&e.code==='unsupported_type'?e.message:e&&e.code==='too_large'?'Файл слишком большой':e&&e.code==='quota_or_state'?'Хранилище файлов заполнено — удалите ненужные файлы':'Не удалось загрузить файл: '+((e&&e.message)||(e&&e.code)||''))}
  }
}
async function deleteFile(id){
  const f=S.files.get(id);if(!f)return;
  await delX('files',id);log(f.ref,'Удалён файл: '+f.name);audit('delete','Удалён файл: '+f.name);
  if(assetsNs&&okAid(f.aid))assetsNs.delete(f.aid).catch(()=>{});
  if(dr)renderSide();toast('Файл удалён');
}

/* ---- раздел «Управление» ---- */
function renderAdmin(){
  if(!can('admin')){location.hash='#desk';return}
  const T=[['team','Сотрудники'],['rules','Правила'],...(role()==='admin'?[['leads','Заявки из соцсетей']]:[]),['log','Журнал действий'],['trash','Корзина · '+S.trash.size]];
  if(atab==='leads'&&role()!=='admin')atab='team';
  let h=`<div class="bar2"><h2>Управление</h2><div class="g">${T.map(([k,n])=>`<button data-act="atab" data-v="${k}" class="${atab===k?'on':''}">${n}</button>`).join('')}</div></div>`;
  if(atab==='team')h+=adminTeam();else if(atab==='rules')h+=adminRules();else if(atab==='leads')h+=adminLeads();else if(atab==='log')h+=adminLog();else h+=adminTrash();
  $('#main').innerHTML=h;
  if(atab==='log'&&$('#audw'))$('#audw').value=audWho;
}
/* ---- заявки из соцсетей (сервер Qoldau, crmleads.go) ---- */
let leadsSt=null,leadsBusy=false,leadsErr='',leadsClr=new Set();
const qapi=async(m,p,b)=>{const r=await fetch(p,{method:m,credentials:'same-origin',headers:{'X-Qoldau':'1','Content-Type':'application/json'},body:b?JSON.stringify(b):undefined});const j=await r.json().catch(()=>({}));if(!r.ok)throw new Error(j.error||('Ошибка '+r.status));return j};
function leadsLoad(){if(leadsBusy)return;leadsBusy=true;leadsErr='';Promise.all([qapi('GET','/api/crm/leads'),qapi('GET','/api/crm/users').catch(()=>[])]).then(([j,u])=>{leadsSt={...j,people:(Array.isArray(u)?u:(u.users||u.list||[])).map(x=>x.name).filter(Boolean)}}).catch(e=>{leadsErr=e.message}).finally(()=>{leadsBusy=false;if(view==='admin'&&atab==='leads')render()})}
const LCH={wa:'WhatsApp',ig:'Instagram',fb:'Facebook',th:'Threads',tt:'TikTok',tg:'Telegram',site:'Сайт'};
/* ---- единая карточка: ответ из CRM, переписка, договоры из «Продаж» (crmcard.go) ---- */
// куда этому контакту можно ответить из CRM: каналы, откуда он писал (TikTok, Threads и форма сайта — нельзя)
const rpChs=c=>{if(!EMB||!c||!Array.isArray(c.ext))return [];const s=new Set(c.ext.map(x=>String(x).split(':')).filter(([ch,to])=>['wa','ig','fb','tg'].includes(ch)&&to&&!to.startsWith('test-')).map(([ch])=>ch));return ['wa','ig','fb','tg'].filter(x=>s.has(x))};
function chatSec(id,ds){
  const refs=new Set(['clients/'+id,...ds.map(d=>'deals/'+d.id)]);
  const ms=vals('notes').filter(n=>n.type==='msg'&&refs.has(n.ref)).sort((a,b)=>(a.at||0)-(b.at||0)).slice(-40);
  if(!ms.length)return '';
  return `<div class="sec"><h3>Переписка · ${ms.length}</h3><div class="cchat">${ms.map(n=>`<div class="bub${n.out?' out':''}"><div class="x">${esc(String(n.text||'').replace(/^→ /,''))}</div><div class="m">${esc(fstamp(n.at))}${n.out?' · '+esc(pname_(n.by)):''}</div></div>`).join('')}</div></div>`;
}
const SALES=new Map(); // контакт → {at, data | err}; обновляется не чаще раза в минуту
// статусы и способы оплаты — как в разделе «Продажи» программы Qoldau (web/app.js PAY_TAG, PAY_METHODS)
const PAY_ST={unpaid:'bad',prepaid:'warn',partial:'warn',almost:'acc',paid:'ok',over:'acc',refund:'bad'};
const PAY_M={kaspi:'Kaspi',cash:'Наличные',card:'Карта',bank:'Банк',installment:'Рассрочка',other:'Другое'};
function salesLoad(cid){
  const e=SALES.get(cid);if(e&&(e.busy||Date.now()-e.at<60000))return;
  SALES.set(cid,{...(e||{}),busy:true,at:Date.now()});
  qapi('GET','/api/crm/clients/'+encodeURIComponent(cid)+'/sales').then(d=>SALES.set(cid,{at:Date.now(),data:d})).catch(er=>SALES.set(cid,{at:Date.now(),err:er.message}))
    .finally(()=>{if(dr&&!dr.isNew&&((dr.col==='clients'&&dr.id===cid)||(dr.col==='deals'&&(S.deals.get(dr.id)||{}).client===cid)))renderSide()});
}
function salesSec(cid){
  if(!EMB||!cid)return '';
  salesLoad(cid);const e=SALES.get(cid)||{};
  const head=`<div class="sec"><div class="gh"><h3>Договоры и оплаты · «Продажи»</h3>${e.data||e.err?'<button type="button" class="ic ghost" data-act="sl-reload" aria-label="Обновить договоры" title="Обновить">↻</button>':''}</div>`;
  if(e.err)return head+`<p class="warn">${esc(e.err)}</p></div>`;
  if(!e.data)return head+'<p class="m">Ищем договоры по телефону…</p></div>';
  const {sales,totals,phones}=e.data;
  if(!sales.length)return head+`<p class="m">${phones?'В «Продажах» договоров с этим телефоном нет'+(role()==='admin'?'':' (или их ведёт другой продажник)'):'У контакта нет телефона — договоры ищутся по телефону'}.</p></div>`;
  const st=s=>s.overdue?`<span class="late">просрочка ${s.overdue} дн.</span>`:s.left>0&&s.next_due?`<span class="m">следующий платёж ${esc(fdate(s.next_due))}: ${esc(money(s.next_amount))}</span>`:'';
  return head+(sales.length>1?`<div class="links" style="align-items:center;margin:4px 0 8px"><b>Всего ${esc(money(totals.amount))}</b><span>оплачено ${esc(money(totals.paid))}</span>${totals.left>0?`<span class="warn">долг ${esc(money(totals.left))}</span>`:''}</div>`:'')+
    sales.map(s=>`<div class="sale"><div class="links" style="align-items:center;margin:0"><b>${s.contract_no?'№ '+esc(s.contract_no):'Без номера'}${s.program?' · '+esc(s.program):''}</b><span class="m">${esc(fdate(s.date))}${s.manager?' · '+esc(s.manager):''}</span>${s.status_name?`<span class="st ${PAY_ST[s.status]||''}">${esc(s.status_name)}</span>`:''}</div>
      <div class="links" style="align-items:center;margin:4px 0">${esc(money(s.amount))}<span>оплачено ${esc(money(s.paid))}</span>${s.left>0?`<span class="warn">осталось ${esc(money(s.left))}</span>`:''}${s.refund?`<span class="m">возврат ${esc(money(s.refund))}</span>`:''}${st(s)}</div>
      ${s.student||s.match!=='договор'?`<div class="m">${s.student?`<span>Студент: ${esc(s.student)}</span>`:''}${s.student&&s.match!=='договор'?' · ':''}${s.match!=='договор'?`<span>найден по телефону: ${esc(s.match)}</span>`:''}</div>`:''}
      ${s.payments.length||s.plan.length?`<details><summary class="m">Оплаты (${s.payments.length})${s.plan.length?' и график ('+s.plan.length+')':''}</summary><div class="scroll"><table><tbody>${s.payments.map(p=>`<tr><td>${esc(fdate(p.date))}</td><td class="m">оплата${p.method?` · <span>${esc(PAY_M[p.method]||p.method)}</span>`:''}</td><td class="rt">${esc(money(p.amount))}</td></tr>`).join('')}${s.plan.map(p=>`<tr><td>${esc(fdate(p.due))}</td><td class="m">по графику${p.remaining>0?(p.overdue?' · <span class="late">просрочено</span>':' · ждём'):' · закрыто'}</td><td class="rt">${esc(money(p.amount))}</td></tr>`).join('')}</tbody></table></div></details>`:''}</div>`).join('')+'</div>';
}
function adminLeads(){
  if(!EMB)return `<div class="box"><p class="m" style="margin:0">Заявки из соцсетей принимает сервер программы Qoldau. Настройка доступна в CRM внутри Qoldau.</p></div>`;
  if(leadsErr)return `<div class="box"><p class="warn" style="margin:0 0 8px">${esc(leadsErr)}</p><button data-act="ld-reload">Повторить</button></div>`;
  if(!leadsSt){leadsLoad();return '<p class="m">Загрузка…</p>'}
  const c=leadsSt.cfg||{},s=leadsSt.status||{},pub=c.pubUrl||'',base=(pub||'https://ваш-адрес')+'/hook/'+(c.key||'(появится после сохранения)');
  const url=x=>`<div class="g" style="margin:6px 0"><input readonly value="${esc(base+'/'+x)}" aria-label="Адрес для ${x}" style="flex:1;font-family:monospace;font-size:13px"><button type="button" class="ghost" data-act="ld-copy" data-v="${esc(base+'/'+x)}">Копировать</button></div>`;
  const people=[...new Set([...(leadsSt.people||[]),...mgrs(),...(c.managers||[])])].sort((a,b)=>a.localeCompare(b,'ru'));
  // ключи и токены сервер не присылает: видно только, вписан ли ключ. Пустое поле — «не менять»
  const isSet=k=>(leadsSt.secretsSet||{})[k]&&!leadsClr.has(k);
  const sec=(k,l,ph)=>`<label>${l}<span class="g"><input type="password" autocomplete="off" id="ld-${k}" value="" placeholder="${esc(isSet(k)?'сохранён — оставьте пустым, чтобы не менять':leadsClr.has(k)?'будет стёрт при сохранении':(ph||''))}" style="flex:1">${isSet(k)?`<button type="button" class="ghost" data-act="ld-clr" data-k="${k}">Стереть</button>`:''}</span></label>`;
  const st=!c.on?'<span class="m">выключено</span>':s.err?`<span class="warn">${esc(s.err)}</span>`:s.listening?`<span style="color:var(--ok)">принимает заявки на ${esc(s.addr)}</span>`:'<span class="warn">не запущено: сохраните настройки</span>';
  return `${window.QOLDAU_DEMO?'<div class="box note"><p style="margin:0"><b>Демо.</b> Здесь заявки приходят сами, примерно раз в полминуты: WhatsApp, Instagram, TikTok, Telegram, Threads, сайт, Facebook. Смотрите, как они появляются в разделе «Сделки» и в задачах у менеджеров. Откройте сделку из WhatsApp, Instagram или Telegram — оттуда можно ответить клиенту. Кнопка «Тестовая заявка» внизу присылает ещё одну сразу. Адреса и ключи здесь не настоящие, сообщения никуда не уходят.</p></div>':''}<div class="an">
  <div class="box"><h3>Приём заявок</h3><p class="m">Человек пишет в WhatsApp, Instagram, Facebook, Threads, TikTok, Telegram или оставляет заявку на сайте — в CRM сразу появляются контакт, сделка на первом этапе и задача «Ответить», ответственный назначается сам. Если человек уже писал, сообщение попадает в его открытую сделку.</p>
    <label style="display:flex;gap:10px;align-items:center;font-size:15px;margin:8px 0"><input type="checkbox" id="ld-on" ${c.on?'checked':''}> Принимать заявки</label>
    <p style="margin:4px 0 10px">Состояние: ${st}</p>
    <div style="display:grid;gap:8px;grid-template-columns:minmax(0,1fr) minmax(0,2fr)"><label>Порт приёма<input type="number" id="ld-port" min="1024" max="65535" value="${esc(c.port||8091)}"></label><label>Публичный адрес туннеля<input id="ld-pub" value="${esc(pub)}" placeholder="https://leads.ваш-домен.kz"></label></div>
    <p class="m">Qoldau открыт только в сети офиса. Соцсети шлют заявки из интернета, поэтому они приходят на отдельный порт, где нет ничего, кроме приёма заявок. Наружу его выводит туннель (например, Cloudflare Tunnel) с этого компьютера на адрес http://localhost:${esc(c.port||8091)}. Все запросы Meta, Threads и TikTok проверяются по подписи.</p>
    <label style="display:flex;gap:10px;align-items:center;font-size:15px"><input type="checkbox" id="ld-public" ${c.public?'checked':''}> Туннель стоит на другом компьютере (слушать не только этот компьютер)</label></div>
  <div class="box"><h3>Распределение</h3>
    <div style="display:grid;gap:8px;grid-template-columns:minmax(0,1fr) minmax(0,1fr)"><label>Воронка<select id="ld-pipe">${pipes().map(p=>`<option value="${esc(p.id)}" ${p.id===(c.pipe||pipes()[0].id)?'selected':''}>${esc(p.name)}</option>`).join('')}</select></label>
    <label>Кому отдавать<select id="ld-mode"><option value="rr" ${c.mode!=='load'?'selected':''}>По очереди</option><option value="load" ${c.mode==='load'?'selected':''}>Тому, у кого меньше сделок в работе</option></select></label></div>
    <label style="display:flex;gap:10px;align-items:center;font-size:15px;margin:10px 0"><input type="checkbox" id="ld-work" ${c.atWork?'checked':''}> Только тем, кто сейчас на работе (по учёту времени Qoldau)</label>
    <label>Если не взяли заявку за, минут (0 — не передавать)<input type="number" id="ld-esc" min="0" max="1440" value="${esc(c.escalate??15)}"></label>
    <p class="m">Взять заявку — ответить клиенту из CRM или закрыть задачу «Ответить». Иначе заявка уходит следующему менеджеру, который на работе (не больше 3 раз).</p>
    <h3 style="margin:14px 0 6px">Менеджеры</h3><div id="ld-mgrs" style="display:grid;gap:6px">${people.map(m=>`<label style="display:flex;gap:10px;align-items:center;font-size:15px;color:var(--ink)"><input type="checkbox" value="${esc(m)}" ${(c.managers||[]).includes(m)?'checked':''}> ${esc(m)}</label>`).join('')||'<p class="m">Нет сотрудников отдела продаж</p>'}</div></div>
  <div class="box"><h3>WhatsApp, Instagram, Facebook</h3><p class="m">Приложение Meta for Developers → Webhooks. Адрес вебхука и Verify Token впишите в Meta; подпишитесь на messages (WhatsApp) и messages (Instagram, Messenger).</p>${url('meta')}
    <div class="g"><label style="flex:1">Verify Token<input id="ld-metaVerify" value="${esc(c.metaVerify||'')}" autocomplete="off"></label><button type="button" class="ghost" data-act="ld-gen" style="align-self:flex-end">Придумать</button></div>
    ${sec('metaSecret','App Secret (Настройки приложения → Основное)')}${sec('metaToken','Токен страницы / Instagram — имя написавшего и ответы в Instagram и Facebook из CRM','необязательно')}
    <h3 style="margin:14px 0 6px">Ответы в WhatsApp из CRM</h3><p class="m">Менеджер отвечает из карточки сделки, сообщение уходит с номера компании. Meta разрешает свободный ответ в течение 24 часов после последнего сообщения клиента.</p>
    <label>ID номера WhatsApp (WhatsApp → API Setup → Phone number ID; подставится сам после первой заявки)<input id="ld-waPhone" inputmode="numeric" value="${esc(c.waPhone||'')}" autocomplete="off"></label>${sec('waToken','Постоянный токен WhatsApp (системный пользователь в Business Manager)')}</div>
  <div class="box"><h3>Threads</h3><p class="m">Личных сообщений в API Threads нет: заявками станут ответы и упоминания под вашими постами (поля replies и mentions).</p>${url('threads')}
    ${sec('thSecret','App Secret приложения Threads')}<label>Ваш ник в Threads (свои ответы — не заявки)<input id="ld-thOwn" value="${esc(c.thOwn||'')}" placeholder="@qoldau"></label></div>
  <div class="box"><h3>TikTok</h3><p class="m">TikTok Business Messaging API: доступ по заявке в TikTok (нужен Advanced Access). Формат сообщений проверим, когда TikTok откроет доступ.</p>${url('tiktok')}${sec('ttSecret','Client Secret приложения TikTok')}</div>
  <div class="box"><h3>Telegram</h3><p class="m">Создайте бота у @BotFather и вставьте токен. Туннель для Telegram не нужен: сервер сам забирает сообщения.${isSet('tgToken')&&s.tg?' Состояние: <b>'+esc(s.tg)+'</b>':''}</p>${sec('tgToken','Токен бота','123456:ABC…')}</div>
  <div class="box"><h3>Сайт и формы</h3><p class="m">Форма на сайте отправляет POST на этот адрес с полями name, phone, email, message. Необязательное поле channel (wa, ig, tt…) — откуда пришёл человек.</p>${url('site')}<p class="m">Добавьте в форму скрытое поле website — ловушку для ботов: заявки, где оно заполнено, отбрасываются. С одного адреса принимается не больше 5 заявок за 10 минут.</p><p class="m">Ключ в адресе защищает приём заявок. Если адрес попал к посторонним, смените ключ — и обновите адреса в Meta, TikTok и на сайте.</p><button type="button" class="ghost" data-act="ld-newkey">Сменить ключ адреса</button></div>
  </div>
  <div class="fa"><span class="g"><select id="ld-tch" aria-label="Канал тестовой заявки" style="width:auto">${opts(LCH)}</select><button type="button" class="ghost" data-act="ld-test">Тестовая заявка</button></span><button type="button" class="ghost" data-act="ld-reload">Обновить</button><button type="button" class="pri" data-act="ld-save">Сохранить</button></div>
  <div class="box" style="margin-top:14px"><h3>Последние заявки</h3>${(leadsSt.log||[]).length?`<div class="scroll"><table><tbody>${leadsSt.log.map(x=>`<tr><td class="m">${esc(String(x.at).slice(5,16).replace('T',' '))}</td><td>${esc(LCH[x.ch]||x.ch)}</td><td>${esc(x.who)}<div class="m">${esc(x.text)}</div></td><td class="m">${esc(x.result)}</td></tr>`).join('')}</tbody></table></div>`:'<p class="m">Заявок ещё не было</p>'}</div>`;
}
async function leadsSave(){
  const v=id=>($('#ld-'+id)||{}).value||'';
  const c={...leadsSt.cfg,on:$('#ld-on').checked,port:+v('port')||0,pubUrl:v('pub').trim(),public:$('#ld-public').checked,pipe:v('pipe'),mode:v('mode'),atWork:$('#ld-work').checked,escalate:+v('esc')||0,
    managers:[...document.querySelectorAll('#ld-mgrs input:checked')].map(x=>x.value),metaVerify:v('metaVerify').trim(),metaSecret:v('metaSecret').trim(),metaToken:v('metaToken').trim(),thSecret:v('thSecret').trim(),thOwn:v('thOwn').trim(),ttSecret:v('ttSecret').trim(),tgToken:v('tgToken').trim(),waPhone:v('waPhone').trim(),waToken:v('waToken').trim(),clear:[...leadsClr]};
  if(c.on&&!c.managers.length){toast('Отметьте менеджеров, которым раздавать заявки');return}
  try{const j=await qapi('PUT','/api/crm/leads',c);leadsClr.clear();leadsSt={...j,people:leadsSt.people};audit('settings','Изменены настройки заявок из соцсетей');render();toast(j.status&&j.status.err?'Сохранено, но порт не открылся':'Сохранено')}catch(e){toast(e.message)}
}
function adminTeam(){
  const tm=team(),ed=can('roles');needNames([...tm.list.map(x=>x.uid),ME.id].filter(Boolean));
  if(!usr||!ME.id)return `<div class="box"><p class="m">Вход сотрудников работает, когда CRM открыта на claude.ai под аккаунтом. Сейчас все действия выполняются без имени, и у всех права администратора.</p></div>`;
  const ms=mgrs();
  return `<div class="box"><p style="margin:0 0 6px">Вы: <b>${esc(NAMES[ME.id]||'вы')}</b> · ${ROLES[role()]}${myMgr()?' · в CRM: '+esc(myMgr()):''}${ME.isOwner?' · владелец страницы':''}</p>
  <p class="m">Администратор — всё. Руководитель — всё, кроме настроек и ролей. Менеджер — без удаления, экспорта, настроек и этого раздела. Пока список пуст, у всех права администратора; владелец страницы всегда администратор. Кто открыл CRM, но не добавлен в список, работает как менеджер.</p>
  <p class="m">Роли ограничивают кнопки и разделы внутри CRM. Полностью закрыть доступ можно только настройками доступа к странице на claude.ai.</p></div>
  <div class="box"><h3>Сотрудники · ${tm.list.length}</h3>${tm.list.length?`<div class="scroll"><table><thead><tr><th>Сотрудник</th><th>Имя в CRM (ответственный)</th><th>Роль</th><th></th></tr></thead><tbody>${tm.list.map((x,i)=>`<tr><td>${esc(NAMES[x.uid]||'Сотрудник')}${x.uid===ME.id?' <span class="m">(вы)</span>':''}</td><td>${ed?`<input data-tm="${i}" data-k="mgr" value="${esc(x.mgr||'')}" list="mgrl" aria-label="Имя в CRM">`:esc(x.mgr||'—')}</td><td>${ed?`<select data-tm="${i}" data-k="role" aria-label="Роль">${Object.entries(ROLES).map(([k,n])=>`<option value="${k}" ${x.role===k?'selected':''}>${n}</option>`).join('')}</select>`:ROLES[x.role]||'Менеджер'}</td><td class="rt">${ed?`<button class="ic ghost" data-act="tm-del" data-i="${i}" aria-label="Убрать сотрудника">✕</button>`:''}</td></tr>`).join('')}</tbody></table></div><datalist id="mgrl">${ms.map(m=>`<option value="${esc(m)}">`).join('')}</datalist>`:'<p class="m">Список пуст.</p>'}
  ${ed?`<div class="g" style="margin-top:10px;position:relative"><input id="tms" placeholder="Найти коллегу по имени или email" aria-label="Найти коллегу" autocomplete="off" style="flex:1"></div><div id="tmr" class="tmr"></div>
  <label style="display:flex;gap:10px;align-items:center;font-size:15px;margin-top:12px"><input type="checkbox" id="ownonly" ${tm.ownOnly?'checked':''}> Менеджер видит только свои сделки, контакты и задачи</label>`:''}</div>`;
}
function adminRules(){
  const rs=rulesList(),ed=can('rules');
  const P=ruleDraft&&ruleDraft.pipe||cp();
  const stOpts=allSt(P).map(s=>`<option value="${esc(s.id)}">${esc(s.name)}</option>`).join('');
  return `<div class="box"><p class="m" style="margin:0">Правила срабатывают сами: при создании сделки, при переходе на этап или когда сделка слишком долго стоит на месте. В текстах можно писать {имя}, {сделка}, {сумма}, {менеджер}, {компания}.</p></div>
  <div class="box"><h3>Правила · ${rs.length}</h3>${rs.length?`<ul class="tl">${rs.map(r=>`<li style="grid-template-columns:auto minmax(0,1fr) auto;padding:8px 12px"><input type="checkbox" data-act="rl-on" data-id="${esc(r.id)}" ${r.on?'checked':''} ${ed?'':'disabled'} aria-label="Правило включено"><span class="${r.on?'':'m'}">${esc(ruleText(r))}</span>${ed?`<button class="ic ghost" data-act="rl-del" data-id="${esc(r.id)}" aria-label="Удалить правило">✕</button>`:''}</li>`).join('')}</ul>`:'<p class="m">Правил пока нет. Примеры: «Сделка перешла на этап Принимают решение → задача Позвонить через 2 дня», «Новая сделка из Instagram → тег instagram», «Стоит 5 дней → задача Напомнить о себе».</p>'}</div>
  ${ed?`<div class="box"><h3>Новое правило</h3><div class="rform">
   <label>Когда<select id="rw">${Object.entries(RULE_WHEN).map(([k,n])=>`<option value="${k}">${n}</option>`).join('')}</select></label>
   ${pipes().length>1?`<label>Воронка<select id="rp">${pipes().map(p=>`<option value="${esc(p.id)}" ${p.id===P?'selected':''}>${esc(p.name)}</option>`).join('')}</select></label>`:''}
   <label>Этап<select id="rs"><option value="">Любой</option>${stOpts}</select></label>
   <label>Дней на этапе (для «дольше N дней»)<input id="rd" type="number" min="1" value="5"></label>
   <label>Только если бюджет от<input id="rm" type="number" min="0" placeholder="не важно"></label>
   <label>Только из источника<select id="rsrc">${Object.entries(SRC).map(([k,n])=>`<option value="${k}">${k?esc(n):'Любой'}</option>`).join('')}</select></label>
   <label>То<select id="ra">${Object.entries(RULE_ACT).map(([k,n])=>`<option value="${k}">${n}</option>`).join('')}</select></label>
   <label>Текст задачи, сообщения или примечания<input id="rt" placeholder="Позвонить {имя} и уточнить решение"></label>
   <label>Тип задачи<select id="rty">${Object.entries(TT).map(([k,n])=>`<option value="${k}">${esc(n)}</option>`).join('')}</select></label>
   <label>Срок задачи, дней<input id="rdue" type="number" min="0" value="1"></label>
   <label>Значение: тег, имя ответственного (или «по очереди») или статус<input id="rv" list="rvl" placeholder="напр. VIP, Айгерим, по очереди, client"><datalist id="rvl"><option value="по очереди">${mgrs().map(m=>`<option value="${esc(m)}">`).join('')}${Object.entries(CST).map(([k,n])=>`<option value="${esc(k)}">${esc(n)}</option>`).join('')}</datalist></label>
  </div><div class="links" style="margin-top:10px"><button class="pri" data-act="rl-add">Добавить правило</button></div><p class="m">Сообщение WhatsApp отправляется только при создании сделки или смене этапа и только если подключён WhatsApp.</p></div>`:''}`;
}
function adminLog(){
  const all=vals('audit').flatMap(d=>(Array.isArray(d.items)?d.items:[]).map(x=>({...x,uid:d.uid}))).sort((a,b)=>b.at-a.at);
  const who=[...new Set(all.map(x=>x.uid))];needNames(who);
  const qq=audQ.toLowerCase();
  const xs=all.filter(x=>(!audWho||x.uid===audWho)&&(!qq||String(x.text).toLowerCase().includes(qq))).slice(0,400);
  const AC={create:'Создание',update:'Изменение',delete:'Удаление',restore:'Восстановление',export:'Экспорт',settings:'Настройки',team:'Сотрудники',rules:'Правила'};
  return `<div class="bar2"><div class="g"><select id="audw" aria-label="Сотрудник"><option value="">Все сотрудники</option>${who.map(u=>`<option value="${esc(u)}">${esc(u?pname_(u):'Без имени')}</option>`).join('')}</select><input id="audq" placeholder="Поиск по журналу" aria-label="Поиск по журналу" value="${esc(audQ)}"></div><span class="m">Хранится 90 дней</span></div>
  <div class="box"><ul class="tl">${xs.map(x=>`<li style="grid-template-columns:9em minmax(0,1fr);padding:8px 12px"><span class="m">${esc(fdate(ymd(new Date(x.at))))} ${esc(waTime(x.at).slice(-5))}</span><span><b>${esc(x.uid?pname_(x.uid):'Без имени')}</b> · <span class="m">${esc(AC[x.act]||x.act)}</span><br>${esc(x.text)}</span></li>`).join('')||'<li class="m" style="display:block;padding:10px 14px">Записей нет</li>'}</ul></div>`;
}
function adminTrash(){
  const ts=vals('trash').sort((a,b)=>(b.at||0)-(a.at||0));needNames(ts.map(t=>t.by));
  const CN={deals:'Сделка',clients:'Контакт',companies:'Компания',tasks:'Задача',products:'Товар',notes:'Примечание'};
  return `<div class="box"><div class="gh"><p class="m" style="margin:0">Удалённое хранится 30 дней, потом стирается.</p>${ts.length&&can('roles')?`<button class="ghost" data-act="tr-empty" style="color:var(--pk)">Очистить корзину</button>`:''}</div><ul class="tl">${ts.map(t=>`<li style="grid-template-columns:minmax(0,1fr) auto;padding:8px 12px"><span><b>${esc(recTitle(t.data))}</b> <span class="m">· ${esc(CN[t.col]||t.col)} · удалил(а) ${esc(t.by?pname_(t.by):'—')} ${esc(fdate(ymd(new Date(t.at||0))))}</span></span><span class="g"><button data-act="tr-rest" data-id="${esc(t.id)}">Восстановить</button>${can('roles')?`<button class="ic ghost" data-act="tr-del" data-id="${esc(t.id)}" aria-label="Удалить навсегда">✕</button>`:''}</span></li>`).join('')||'<li class="m" style="display:block;padding:10px 14px">Корзина пуста</li>'}</ul></div>`;
}
const viewOk=k=>EMB&&k==='chats'?false:k==='setup'?can('settings'):k==='admin'?can('admin'):true;
async function tmSearch(q){
  if(!usr)return;const hits=await usr.search(q);const box=$('#tmr');if(!box)return;const have=new Set(team().list.map(x=>x.uid));
  box.innerHTML='';for(const p of hits){if(!p.id||have.has(p.id))continue;NAMES[p.id]=p.name||NAMES[p.id]||'';const bt=document.createElement('button');bt.type='button';bt.className='ghost';bt.dataset.act='tm-add';bt.dataset.uid=p.id;bt.dataset.n=p.name||'';bt.textContent='+ '+(p.name||'Коллега')+(p.guest?' (гость)':'');box.appendChild(bt)}
  if(!box.children.length&&q)box.innerHTML='<span class="m">Никого не нашли</span>';
}
async function saveTeam(list,ownOnly,msg){const t=team();await putX('settings',{...t,id:'team',list,ownOnly:ownOnly??t.ownOnly,updated:Date.now()});audit('team',msg);render()}
async function saveRules(list,msg){await putX('settings',{id:'rules',list,updated:Date.now()});audit('rules',msg);render()}

/* ---- казахский язык интерфейса ---- */
let lang=pref('crm-lang','ru');
// внутри программы Qoldau язык CRM — тот, что выбран в Qoldau («Настройки» или меню профиля, web/i18n.js):
// қазақша — по-казахски, остальные — по-русски (английского и китайского в CRM пока нет). Свой переключатель тогда скрыт
if(EMB){let q=null;try{q=localStorage.getItem('qoldau-lang')}catch(e){}lang=q==='kk'?'kk':'ru'}
const KK={'Рабочий стол':'Жұмыс үстелі','Сделки':'Мәмілелер','Чаты':'Чаттар','Контакты':'Байланыстар','Компании':'Компаниялар','Задачи':'Тапсырмалар','Товары':'Тауарлар','Аналитика':'Талдау','Настройки':'Баптаулар','Управление':'Басқару',
'+ Заявка':'+ Өтінім','+ Сделка':'+ Мәміле','+ Контакт':'+ Байланыс','+ Задача':'+ Тапсырма','+ Товар':'+ Тауар','+ Воронка':'+ Воронка','+ Этап':'+ Кезең','+ Менеджер':'+ Менеджер',
'Сохранить':'Сақтау','Удалить':'Жою','Закрыть':'Жабу','Отмена':'Болдырмау','Добавить':'Қосу','Копировать':'Көшіру','Отправить':'Жіберу','Восстановить':'Қалпына келтіру','Импорт':'Импорт','Сохранить настройки':'Баптауларды сақтау','Сбросить изменения':'Өзгерістерді болдырмау',
'Все ответственные':'Барлық жауаптылар','Без ответственного':'Жауаптысыз','Воронка':'Воронка','Список':'Тізім','Неделя':'Апта','Месяц':'Ай','Сегодня':'Бүгін','Завтра':'Ертең','Позже':'Кейінірек','Просроченные':'Мерзімі өткен','Без срока':'Мерзімсіз','Открытые':'Ашық','Все':'Барлығы','Выполненные':'Орындалған',
'Задачи на сегодня':'Бүгінгі тапсырмалар','Задач на сегодня':'Бүгінгі тапсырмалар','Новых сделок за месяц':'Айдағы жаңа мәмілелер','Продажи за месяц':'Айдағы сатылым','План не задан':'Жоспар берілмеген','Сделок без задач':'Тапсырмасыз мәмілелер','Непрочитанных в WhatsApp':'WhatsApp-та оқылмаған',
'План продаж на месяц':'Айлық сату жоспары','Сделки без задач':'Тапсырмасыз мәмілелер','Давно без движения':'Ұзақ уақыт қозғалыссыз','Дни рождения на неделе':'Аптадағы туған күндер','Последние события':'Соңғы оқиғалар','На сегодня всё сделано':'Бүгінге бәрі орындалды',
'Название':'Атауы','Бюджет':'Бюджет','Этап':'Кезең','Контакт':'Байланыс','Компания':'Компания','Ответственный':'Жауапты','Источник':'Дереккөз','Теги':'Тегтер','Телефон':'Телефон','Статус':'Мәртебе','Должность':'Лауазымы','Заметка':'Ескертпе','Цена':'Баға','Артикул':'Артикул','Остаток':'Қалдық','Продано':'Сатылды','Создана':'Құрылған',
'Лид':'Лид','Клиент':'Клиент','Архив':'Мұрағат','Звонок':'Қоңырау','Встреча':'Кездесу','Письмо':'Хат','Задача':'Тапсырма','Важно':'Маңызды',
'Неразобранное':'Талданбаған','Первичный контакт':'Алғашқы байланыс','Переговоры':'Келіссөздер','Принимают решение':'Шешім қабылдауда','Согласование договора':'Шартты келісу','Успешно реализовано':'Сәтті аяқталды','Закрыто и не реализовано':'Жабылды, жүзеге аспады',
'Товары и услуги':'Тауарлар мен қызметтер','Документы':'Құжаттар','Счёт на оплату':'Төлем шоты','Договор':'Шарт','Акт':'Акт','Оплаты':'Төлемдер','Добавить оплату':'Төлем қосу','Коммерческое предложение':'Коммерциялық ұсыныс','Записать в бюджет':'Бюджетке жазу','Копировать сделку':'Мәмілені көшіру','Ссылка на сделку':'Мәміле сілтемесі',
'Написать клиенту':'Клиентке жазу','Открыть в WhatsApp':'WhatsApp-та ашу','Отправить в WhatsApp':'WhatsApp-қа жіберу','Чат':'Чат','Записать в историю':'Тарихқа жазу','История':'Тарих','Примечание':'Ескертпе','Файлы':'Файлдар','+ Прикрепить файл':'+ Файл тіркеу',
'Чаты WhatsApp':'WhatsApp чаттары','Поиск по чатам':'Чаттар бойынша іздеу','Написать по номеру':'Нөмір бойынша жазу','Создать заявку':'Өтінім құру','Выберите чат слева':'Сол жақтан чатты таңдаңыз','Сообщение клиенту':'Клиентке хабарлама','Отправить шаблон':'Үлгіні жіберу',
'Аналитика продаж':'Сату талдауы','За всё время':'Барлық уақыт','7 дней':'7 күн','30 дней':'30 күн','Этот месяц':'Осы ай','Новых сделок':'Жаңа мәмілелер','Конверсия закрытых':'Жабылғандар конверсиясы','Средний цикл сделки':'Мәміленің орташа циклі','Просроченных задач':'Мерзімі өткен тапсырмалар',
'Источники сделок':'Мәміле дереккөздері','Причины отказа':'Бас тарту себептері','Продажи по товарам':'Тауарлар бойынша сатылым','Рейтинг менеджеров':'Менеджерлер рейтингі','Выручка по неделям':'Апталар бойынша түсім','Взвешенный прогноз':'Өлшенген болжам','Деньги':'Ақша','Этот месяц и прошлый':'Осы ай және өткен ай',
'Сотрудники':'Қызметкерлер','Правила':'Ережелер','Журнал действий':'Әрекеттер журналы','Корзина':'Себет','Новое правило':'Жаңа ереже','Добавить правило':'Ереже қосу','Администратор':'Әкімші','Руководитель':'Басшы','Менеджер':'Менеджер','Корзина пуста':'Себет бос','Записей нет':'Жазбалар жоқ','Все сотрудники':'Барлық қызметкерлер',
'Мало на складе':'Қоймада аз','Позиций в каталоге':'Каталогтағы позициялар','Склад по себестоимости':'Өзіндік құн бойынша қойма','Заканчиваются':'Таусылып жатыр','Все категории':'Барлық санаттар',
'Начните с первой сделки':'Алғашқы мәміледен бастаңыз','Загрузить пример':'Мысалды жүктеу','Ничего не найдено':'Ештеңе табылмады','Задач нет':'Тапсырмалар жоқ','Нет данных':'Деректер жоқ',
'Выполнено':'Орындалды','Поиск':'Іздеу','Поиск по списку':'Тізім бойынша іздеу','Текст сообщения':'Хабарлама мәтіні','Ваши реквизиты':'Сіздің деректемелеріңіз','Шаблон договора':'Шарт үлгісі','Распределение заявок':'Өтінімдерді бөлу','Резервная копия':'Сақтық көшірме','Валюта':'Валюта',
'Удалено · в корзине':'Жойылды · себетте','Отменить':'Болдырмау','Отправлено в WhatsApp':'WhatsApp-қа жіберілді','Файл прикреплён':'Файл тіркелді','Сохранено':'Сақталды',
'Основная воронка':'Негізгі воронка','Объединить':'Біріктіру','Это разные':'Бұлар әртүрлі','Чек-лист':'Тексеру тізімі','Подзадачи':'Ішкі тапсырмалар','Комментарии':'Пікірлер','Повторные продажи':'Қайталама сатылымдар','ABC-анализ клиентов':'Клиенттердің ABC-талдауы','ABC-анализ товаров':'Тауарлардың ABC-талдауы','Перенос из amoCRM / Bitrix24':'amoCRM / Bitrix24-тен көшіру','Добавить контакт':'Байланыс қосу','Последний контакт':'Соңғы байланыс','Настроить воронки':'Воронкаларды баптау','Средний чек':'Орташа чек','Выручка':'Түсім','Менеджеры: выручка':'Менеджерлер: түсім','Прогноз: закрытие в этом месяце':'Болжам: осы айда жабылатындар','Выполнено задач по менеджерам':'Менеджерлер орындаған тапсырмалар','Карточки':'Карточкалар','Все источники':'Барлық дереккөздер','Все теги':'Барлық тегтер','Избранные':'Таңдаулылар','Сначала новые':'Алдымен жаңалары','Копировать CSV':'CSV көшіру','Быстрая заявка':'Жылдам өтінім','Имя':'Аты','Комментарий':'Түсініктеме','Сумма':'Сома','Дата':'Күні','Срок':'Мерзімі','Тип':'Түрі','Описание':'Сипаттама','Сайт':'Сайт','Входящий звонок':'Кіріс қоңырау','Рекомендация':'Ұсыным','Реклама':'Жарнама','Другое':'Басқа','Скидка, %':'Жеңілдік, %','Без НДС':'ҚҚС-сыз','Поиск по сделкам, контактам, компаниям, задачам и товарам':'Мәмілелер, байланыстар, компаниялар, тапсырмалар және тауарлар бойынша іздеу'};
const KKP=[[/^Давно не общались · (\d+)$/,'Көптен сөйлеспегендер · $1'],[/^Дубли · (\d+)$/,'Қайталанулар · $1'],[/^Контакты сделки · (\d+)$/,'Мәміле байланыстары · $1'],[/^В работе · (\d+)$/,'Жұмыста · $1'],[/^Успешно · (\d+)$/,'Сәтті · $1'],[/^Сделки · (\d+)$/,'Мәмілелер · $1'],[/^Задачи · (\d+)$/,'Тапсырмалар · $1'],[/^Задач на сегодня · (\d+) просрочено$/,'Бүгінгі тапсырмалар · $1 мерзімі өткен'],[/^Плана (.+)$/,'Жоспар $1'],[/^(\d+) дн\. на этапе$/,'Кезеңде $1 күн'],[/^Нет задач$/,'Тапсырма жоқ'],[/^Выбрано: (\d+)$/,'Таңдалды: $1'],[/^Товары и услуги · (\d+)$/,'Тауарлар мен қызметтер · $1'],[/^Контакты · (\d+)$/,'Байланыстар · $1'],[/^Компании · (\d+)$/,'Компаниялар · $1'],[/^Файлы · (\d+)$/,'Файлдар · $1'],[/^Корзина · (\d+)$/,'Себет · $1'],[/^Сотрудники · (\d+)$/,'Қызметкерлер · $1'],[/^Правила · (\d+)$/,'Ережелер · $1'],[/^Итого: (.+)$/,'Барлығы: $1'],[/^Оплачено (.+)$/,'Төленді $1'],[/^Мало на складе · (\d+)$/,'Қоймада аз · $1']];
Object.assign(KK,{
'Локальный режим: данные хранятся только в этом браузере':'Жергілікті режим: деректер тек осы браузерде сақталады','Общая база недоступна, поэтому данные сохраняются только в этом браузере.':'Ортақ база қолжетімсіз, сондықтан деректер тек осы браузерде сақталады.',
'сегодня':'бүгін','Весь отдел':'Бүкіл бөлім','/ без плана':'/ жоспарсыз','У всех сделок есть задачи':'Барлық мәмілелерде тапсырма бар','В ближайшие 7 дней дней рождения нет':'Алдағы 7 күнде туған күн жоқ','Сделка создана':'Мәміле құрылды','Создано':'Құрылды',
'Горячие клавиши: / — поиск, N — новая сделка, Z — быстрая заявка, Esc — закрыть карточку.':'Жылдам пернелер: / — іздеу, N — жаңа мәміле, Z — жылдам өтінім, Esc — карточканы жабу.',
'Перенос из amoCRM или Bitrix24':'amoCRM немесе Bitrix24-тен көшіру','Что переносим':'Не көшіреміз','Как выгрузить файл':'Файлды қалай түсіруге болады','Выбрать файл CSV или XLS':'CSV немесе XLS файлын таңдау','или вставьте таблицу вместе со строкой заголовков:':'немесе кестені тақырып жолымен бірге қойыңыз:','Перенести':'Көшіру','Импорт контактов':'Байланыстарды импорттау','Строк: 0':'Жолдар: 0','Импортировать':'Импорттау','Импорт':'Импорт',
'Копировать для Word / Google Документов':'Word / Google Құжаттар үшін көшіру','Копировать текст':'Мәтінді көшіру','Имя клиента':'Клиенттің аты','Телефон':'Телефон','Что нужно клиенту':'Клиентке не керек','Бюджет':'Бюджет','Выставка / встреча':'Көрме / кездесу','Соцсети':'Әлеуметтік желілер','Создать':'Құру',
'Удалить задачу':'Тапсырманы жою','Таблица для переноса':'Көшіруге арналған кесте','Данные для импорта':'Импорт деректері','Период':'Кезең','Тег':'Тег','Бюджет от':'Бюджет бастап','Сортировка карточек':'Карточкаларды сұрыптау','Новая сделка на этапе':'Кезеңдегі жаңа мәміле','Избранное':'Таңдаулы','На следующий этап':'Келесі кезеңге','На предыдущий этап':'Алдыңғы кезеңге',
'Свой период':'Өз кезеңі','опт':'көтерме','★ Избранные':'★ Таңдаулылар','Сначала изменённые':'Алдымен өзгертілгендер','По бюджету':'Бюджет бойынша','По дате закрытия':'Жабылу күні бойынша','Нет сделок':'Мәміле жоқ',
'Все сегменты':'Барлық сегменттер','Лучшие':'Ең жақсылар','Постоянные':'Тұрақтылар','Новые':'Жаңалар','Разовые':'Бір реттік','Под угрозой ухода':'Кету қаупі бар','Потерянные':'Жоғалғандар','Без покупок':'Сатып алусыз','Сегмент':'Сегмент',
'Компания':'Компания','Телефон и email':'Телефон және email','Статус и источник':'Мәртебе және дереккөз','Клиент':'Клиент','Лид':'Лид','Архив':'Мұрағат','+ Компания':'+ Компания','Телефон и сайт':'Телефон және сайт','Апта':'Апта','Фильтр задач':'Тапсырмалар сүзгісі',
'Артикул':'Артикул','не учитывается':'есепке алынбайды','Категория':'Санат','Оборудование':'Жабдық','Услуги':'Қызметтер',
'Воронка: сколько сделок дошло до этапа':'Воронка: кезеңге қанша мәміле жетті','Сейчас на этапах, по сумме':'Қазір кезеңдерде, сома бойынша','Укажите в сделках плановую дату закрытия — здесь появится прогноз.':'Мәмілелерде жоспарлы жабылу күнін көрсетіңіз — мұнда болжам пайда болады.','Этот':'Осы','Прошлый':'Өткен','Изменение':'Өзгеріс','Выиграно сделок':'Ұтылған мәмілелер',
'Сколько дней сделки проводят на этапе':'Мәмілелер кезеңде неше күн болады','Получено оплат за период':'Кезеңде түскен төлемдер','Долги по выигранным':'Ұтылған мәмілелер бойынша қарыз','Менеджер':'Менеджер','Сделок':'Мәміле саны','Конверсия':'Конверсия','Задач':'Тапсырма саны','Нет выполненных задач за период':'Кезеңде орындалған тапсырма жоқ',
'Сегменты клиентов':'Клиент сегменттері','По давности, частоте и сумме покупок. Нажмите сегмент, чтобы открыть список.':'Сатып алудың ескілігі, жиілігі және сомасы бойынша. Тізімді ашу үшін сегментті басыңыз.','Выигранных сделок нет':'Ұтылған мәміле жоқ',
'A — дают 80% выручки, B — следующие 15%, C — остальные 5%.':'A — түсімнің 80%-ы, B — келесі 15%, C — қалған 5%.','Выручка с повторных':'Қайталамалардан түсім','Между покупками в среднем':'Сатып алулар арасы орташа','В выигранных сделках нет товаров':'Ұтылған мәмілелерде тауар жоқ','Пора предложить снова':'Қайта ұсыну уақыты',
'Вы:':'Сіз:','Администратор':'Әкімші','Руководитель':'Басшы','Список пуст.':'Тізім бос.','Менеджер видит только свои сделки, контакты и задачи':'Менеджер тек өз мәмілелерін, байланыстарын және тапсырмаларын көреді','Найти коллегу по имени или email':'Әріптесті аты немесе email бойынша табу','Найти коллегу':'Әріптесті табу',
'Воронки':'Воронкалар','+ Воронка':'+ Воронка','Название воронки':'Воронка атауы','Этапы и автозадачи':'Кезеңдер және автотапсырмалар','Удалить воронку':'Воронканы жою','Общий план отдела (пусто — сумма планов менеджеров)':'Бөлімнің жалпы жоспары (бос — менеджерлер жоспарларының сомасы)','+ Менеджер':'+ Менеджер','Дополнительные поля':'Қосымша өрістер','Полей пока нет':'Әзірге өріс жоқ','+ Поле':'+ Өріс','Шаблоны сообщений':'Хабарлама үлгілері','+ Шаблон':'+ Үлгі','Подставляются в счёт, акт и договор.':'Шотқа, актіге және шартқа қойылады.',
'Название (ТОО «…» / ИП …)':'Атауы (ЖШС «…» / ЖК …)','БИН / ИИН':'БСН / ЖСН','Руководитель (ФИО)':'Басшы (аты-жөні)','Юридический адрес':'Заңды мекенжай','Банк':'Банк','Код назначения платежа':'Төлем мақсатының коды',
'Включить распределение по очереди':'Кезекпен бөлуді қосу','Менеджеры через запятую':'Менеджерлер үтір арқылы','Копировать все данные':'Барлық деректерді көшіру','Восстановить из копии':'Көшірмеден қалпына келтіру','По одной на строку':'Әр жолға біреуден','Валюта':'Валюта',
'Цвет этапа':'Кезең түсі','Название этапа':'Кезең атауы','Выше':'Жоғарыға','Ниже':'Төменге','Удалить этап':'Кезеңді жою','Автозадача при входе на этап':'Кезеңге кіргендегі автотапсырма','Тип автозадачи':'Автотапсырма түрі','Через сколько дней':'Неше күннен кейін','Вероятность закрытия на этапе, %':'Кезеңде жабылу ықтималдығы, %','Имя менеджера':'Менеджердің аты','Новый менеджер':'Жаңа менеджер','Название шаблона':'Үлгі атауы','Удалить шаблон':'Үлгіні жою','Текст шаблона':'Үлгі мәтіні','Вставьте резервную копию':'Сақтық көшірмені қойыңыз',
'Название сделки':'Мәміле атауы','Плановая дата закрытия':'Жоспарлы жабылу күні','Скидка на товары, %':'Тауарларға жеңілдік, %','НДС':'ҚҚС','НДС 12% включён в цену':'ҚҚС 12% бағаға кіреді','НДС 12% сверху':'ҚҚС 12% үстінен','Причина отказа':'Бас тарту себебі','Выбрали конкурента':'Бәсекелесті таңдады','Нет бюджета':'Бюджет жоқ','Не выходит на связь':'Байланысқа шықпайды','Неактуально':'Өзекті емес',
'основной':'негізгі','Связанные сделки':'Байланысты мәмілелер','Повторная сделка':'Қайталама мәміле','Связать':'Байланыстыру','Розница':'Бөлшек','Опт':'Көтерме','Приветствие':'Сәлемдесу','Напоминание':'Еске салу','Спасибо за покупку':'Сатып алғаныңызға рақмет','Чат':'Чат','Комментарий руководителя':'Басшының пікірі','Принято':'Қабылданды',
'PDF, фото, видео, CSV, текст · до 32 МБ. Word и Excel сохраните как PDF.':'PDF, фото, бейне, CSV, мәтін · 32 МБ дейін. Word пен Excel-ді PDF ретінде сақтаңыз.','Имя сотрудника':'Қызметкердің аты','через запятую: VIP, опт':'үтір арқылы: VIP, көтерме','Убрать из сделки':'Мәміледен алып тастау','Добавить контакт в сделку':'Мәмілеге байланыс қосу','Связать со сделкой':'Мәмілемен байланыстыру',
'Сумма оплаты':'Төлем сомасы','Дата оплаты':'Төлем күні','Комментарий: Kaspi, наличные…':'Түсініктеме: Kaspi, қолма-қол…','Комментарий к оплате':'Төлемге түсініктеме','Убрать товар':'Тауарды алып тастау','Товар':'Тауар','Количество':'Саны','Скидка %':'Жеңілдік %','Скидка на позицию, %':'Позицияға жеңілдік, %','Примечание: о чём договорились, что важно':'Ескертпе: не туралы келістіңіздер, не маңызды','Тип записи':'Жазба түрі',
'Что сделать':'Не істеу керек','Важность':'Маңыздылығы','Обычная':'Қалыпты','Высокая':'Жоғары','Повтор':'Қайталау','Не повторять':'Қайталамау','Каждый день':'Күн сайын','Каждую неделю':'Апта сайын','Каждый месяц':'Ай сайын','Время':'Уақыт','Сделка':'Мәміле','Результат':'Нәтиже','Нет подзадач':'Ішкі тапсырма жоқ','Новый пункт':'Жаңа тармақ','Новый пункт чек-листа':'Тексеру тізімінің жаңа тармағы','Добавить подзадачу':'Ішкі тапсырма қосу','Комментарий к задаче':'Тапсырмаға пікір',
'Доп. телефон':'Қосымша телефон','Telegram (ник без @)':'Telegram (@-сыз ник)','День рождения':'Туған күн','Куплено всего':'Барлығы сатып алынды','Сделок в работе':'Жұмыстағы мәмілелер','Недавно открытые':'Жақында ашылғандар','Комментарии руководителя':'Басшының пікірлері','Нет задач':'Тапсырма жоқ','Добавить':'Қосу','Удалить':'Жою','Сохранить':'Сақтау','Отмена':'Болдырмау','Закрыть':'Жабу','Файлы':'Файлдар','Оплаты':'Төлемдер','Документы':'Құжаттар','Товары и услуги':'Тауарлар мен қызметтер','Счёт на оплату':'Төлем шоты','Договор':'Шарт','Коммерческое предложение':'Коммерциялық ұсыныс','Записать в бюджет':'Бюджетке жазу','Добавить оплату':'Төлем қосу','Копировать':'Көшіру','Записать в историю':'Тарихқа жазу','Отправить в WhatsApp':'WhatsApp-қа жіберу'
});
KKP.push([/^(\d+) сдел\.$/,'$1 мәміле'],[/^(\d+) дн\. назад$/,'$1 күн бұрын'],[/^(\d+) дн\.$/,'$1 күн'],[/^Компаниялар · (\d+)$/,'Компаниялар · $1'],[/^Связанные сделки · (\d+)$/,'Байланысты мәмілелер · $1'],[/^Комментарии руководителя · (\d+)$/,'Басшының пікірлері · $1'],[/^Чек-лист · (\d+) из (\d+)$/,'Тексеру тізімі · $1 / $2'],[/^Подзадачи · (\d+) из (\d+)$/,'Ішкі тапсырмалар · $1 / $2'],[/^Купили повторно · (\d+) из (\d+)$/,'Қайта сатып алғандар · $1 / $2'],[/^клиентов · (\d+)% выручки$/,'клиент · түсімнің $1%'],[/^Выручка · (\d+) сдел\.$/,'Түсім · $1 мәміле'],[/^(\d+) в работе$/,'$1 жұмыста'],[/^в (\d+) сдел\.$/,'$1 мәміледе'],[/^Строк: (\d+)$/,'Жолдар: $1'],[/^из (.+)$/,'$1 ішінен'],[/^Маржа: (.+)$/,'Маржа: $1'],[/^Обновлено в (\d\d:\d\d) · новые сообщения подтягиваются каждые 30 секунд$/,'$1-де жаңартылды · жаңа хабарламалар әр 30 секунд сайын келеді'],[/^(.+) · нет в CRM$/,'$1 · CRM-де жоқ'],[/^(\d+) покупка до 90 дн\. назад$/,'$1 сатып алу, 90 күннен аз бұрын']);
/* казахский перевод: единая карточка, ответ клиенту, заявки из соцсетей (добавляются только недостающие слова) */
const KMON='\\d[\\d\\s]*\\s(?:₸|₽|\\$|€|сом|сум)'; // сумма, как её пишет money(): пробелы в ней неразрывные
for(const [k,v] of Object.entries({
'Загрузка…':'Жүктелуде…','Повторить':'Қайталап көру','Обновить':'Жаңарту','Стереть':'Өшіру','необязательно':'міндетті емес','Состояние:':'Күйі:','Менеджеры':'Менеджерлер','Распределение':'Бөлу',
'Данные CRM хранятся на сервере программы Qoldau и попадают в её резервные копии.':'CRM деректері Qoldau бағдарламасының серверінде сақталады және оның сақтық көшірмелеріне кіреді.',
'Демо: данные живут только в этой вкладке и пропадут после перезагрузки.':'Демо: деректер тек осы қойындыда тұрады, бетті қайта жүктегенде жоғалады.',
'Договоры и оплаты · «Продажи»':'Келісімшарттар мен төлемдер · «Сатылым»','Обновить договоры':'Келісімшарттарды жаңарту','Ищем договоры по телефону…':'Келісімшарттарды телефон бойынша іздеп жатырмыз…',
'В «Продажах» договоров с этим телефоном нет.':'«Сатылымда» осы телефонмен келісімшарт жоқ.','В «Продажах» договоров с этим телефоном нет (или их ведёт другой продажник).':'«Сатылымда» осы телефонмен келісімшарт жоқ (немесе оларды басқа сатушы жүргізеді).',
'У контакта нет телефона — договоры ищутся по телефону.':'Байланыстың телефоны жоқ — келісімшарттар телефон бойынша ізделеді.','Без номера':'Нөмірсіз',
'оплата':'төлем','оплата ·':'төлем ·','Наличные':'Қолма-қол','Карта':'Карта','Рассрочка':'Бөліп төлеу','по графику · ждём':'кесте бойынша · күтілуде','по графику · закрыто':'кесте бойынша · жабылды','по графику ·':'кесте бойынша ·','просрочено':'мерзімі өтті',
'найден по телефону: мама':'анасының телефоны бойынша табылды','найден по телефону: папа':'әкесінің телефоны бойынша табылды','найден по телефону: студент':'студенттің телефоны бойынша табылды',
'Не платил':'Төлемеген','Предоплата':'Алдын ала төлем','Оплачено частично':'Ішінара төленді','Почти оплачено':'Толыққа жуық төленді','Оплачено полностью':'Толық төленді','Переплата':'Артық төлем','Возврат':'Қайтарым',
'Напишите текст сообщения':'Хабарлама мәтінін жазыңыз',
'Заявки из соцсетей':'Әлеуметтік желілерден өтінімдер','Заявки из соцсетей принимает сервер программы Qoldau. Настройка доступна в CRM внутри Qoldau.':'Әлеуметтік желілерден өтінімдерді Qoldau бағдарламасының сервері қабылдайды. Баптау Qoldau ішіндегі CRM-де қолжетімді.',
'сохранён — оставьте пустым, чтобы не менять':'сақталған — өзгертпеу үшін бос қалдырыңыз','будет стёрт при сохранении':'сақтағанда өшіріледі','выключено':'өшірулі','не запущено: сохраните настройки':'іске қосылмаған: баптауларды сақтаңыз',
'Здесь заявки приходят сами, примерно раз в полминуты: WhatsApp, Instagram, TikTok, Telegram, Threads, сайт, Facebook. Смотрите, как они появляются в разделе «Сделки» и в задачах у менеджеров. Откройте сделку из WhatsApp, Instagram или Telegram — оттуда можно ответить клиенту. Кнопка «Тестовая заявка» внизу присылает ещё одну сразу. Адреса и ключи здесь не настоящие, сообщения никуда не уходят.':'Мұнда өтінімдер өздігінен, шамамен жарты минут сайын келеді: WhatsApp, Instagram, TikTok, Telegram, Threads, сайт, Facebook. Олардың «Мәмілелер» бөлімінде және менеджерлердің тапсырмаларында қалай пайда болатынын қараңыз. WhatsApp, Instagram немесе Telegram-нан келген мәмілені ашыңыз — сол жерден клиентке жауап беруге болады. Төмендегі «Сынақ өтінімі» батырмасы тағы біреуін бірден жібереді. Мұндағы мекенжайлар мен кілттер жалған, хабарламалар ешқайда кетпейді.',
'Приём заявок':'Өтінімдерді қабылдау','Человек пишет в WhatsApp, Instagram, Facebook, Threads, TikTok, Telegram или оставляет заявку на сайте — в CRM сразу появляются контакт, сделка на первом этапе и задача «Ответить», ответственный назначается сам. Если человек уже писал, сообщение попадает в его открытую сделку.':'Адам WhatsApp, Instagram, Facebook, Threads, TikTok, Telegram арқылы жазса немесе сайтта өтінім қалдырса — CRM-де бірден байланыс, бірінші кезеңдегі мәміле және «Жауап беру» тапсырмасы пайда болады, жауапты өзі тағайындалады. Адам бұрын жазған болса, хабарлама оның ашық мәмілесіне түседі.',
'Принимать заявки':'Өтінімдерді қабылдауды қосу','Порт приёма':'Қабылдау порты','Публичный адрес туннеля':'Туннельдің жария мекенжайы','Туннель стоит на другом компьютере (слушать не только этот компьютер)':'Туннель басқа компьютерде тұр (тек осы компьютерді тыңдамау)',
'Кому отдавать':'Кімге беру','По очереди':'Кезекпен','Тому, у кого меньше сделок в работе':'Жұмыстағы мәмілесі азырақ адамға','Только тем, кто сейчас на работе (по учёту времени Qoldau)':'Тек қазір жұмыста жүргендерге (Qoldau уақыт есебі бойынша)',
'Если не взяли заявку за, минут (0 — не передавать)':'Өтінімді неше минутта алмаса, келесіге беру (0 — бермеу)','Взять заявку — ответить клиенту из CRM или закрыть задачу «Ответить». Иначе заявка уходит следующему менеджеру, который на работе (не больше 3 раз).':'Өтінімді алу — клиентке CRM-нен жауап беру немесе «Жауап беру» тапсырмасын жабу. Әйтпесе өтінім жұмыстағы келесі менеджерге кетеді (3 реттен көп емес).',
'Нет сотрудников отдела продаж':'Сату бөлімінің қызметкерлері жоқ',
'Приложение Meta for Developers → Webhooks. Адрес вебхука и Verify Token впишите в Meta; подпишитесь на messages (WhatsApp) и messages (Instagram, Messenger).':'Meta for Developers қосымшасы → Webhooks. Вебхук мекенжайы мен Verify Token-ді Meta-ға жазыңыз; messages (WhatsApp) және messages (Instagram, Messenger) өрістеріне жазылыңыз.',
'Придумать':'Жасау','App Secret (Настройки приложения → Основное)':'App Secret (Қосымша баптаулары → Негізгі)','Токен страницы / Instagram — имя написавшего и ответы в Instagram и Facebook из CRM':'Бет / Instagram токені — жазған адамның аты және CRM-нен Instagram мен Facebook-та жауап беру',
'Ответы в WhatsApp из CRM':'CRM-нен WhatsApp-та жауап беру','Менеджер отвечает из карточки сделки, сообщение уходит с номера компании. Meta разрешает свободный ответ в течение 24 часов после последнего сообщения клиента.':'Менеджер мәміле карточкасынан жауап береді, хабарлама компания нөмірінен кетеді. Meta клиенттің соңғы хабарламасынан кейін 24 сағат ішінде еркін жауап беруге рұқсат етеді.',
'ID номера WhatsApp (WhatsApp → API Setup → Phone number ID; подставится сам после первой заявки)':'WhatsApp нөмірінің ID-і (WhatsApp → API Setup → Phone number ID; алғашқы өтінімнен кейін өзі қойылады)','Постоянный токен WhatsApp (системный пользователь в Business Manager)':'WhatsApp тұрақты токені (Business Manager-дегі жүйелік пайдаланушы)',
'Личных сообщений в API Threads нет: заявками станут ответы и упоминания под вашими постами (поля replies и mentions).':'Threads API-да жеке хабарламалар жоқ: өтінімге посттарыңыздың астындағы жауаптар мен атаулар айналады (replies және mentions өрістері).','App Secret приложения Threads':'Threads қосымшасының App Secret-і','Ваш ник в Threads (свои ответы — не заявки)':'Threads-тегі никіңіз (өз жауаптарыңыз өтінім болып саналмайды)',
'TikTok Business Messaging API: доступ по заявке в TikTok (нужен Advanced Access). Формат сообщений проверим, когда TikTok откроет доступ.':'TikTok Business Messaging API: қолжетімділік TikTok-қа өтінім арқылы беріледі (Advanced Access керек). Хабарлама пішімін TikTok қолжетімділік ашқанда тексереміз.','Client Secret приложения TikTok':'TikTok қосымшасының Client Secret-і',
'Создайте бота у @BotFather и вставьте токен. Туннель для Telegram не нужен: сервер сам забирает сообщения.':'@BotFather-де бот жасап, токенін қойыңыз. Telegram үшін туннель керек емес: сервер хабарламаларды өзі алады.','Создайте бота у @BotFather и вставьте токен. Туннель для Telegram не нужен: сервер сам забирает сообщения. Состояние:':'@BotFather-де бот жасап, токенін қойыңыз. Telegram үшін туннель керек емес: сервер хабарламаларды өзі алады. Күйі:','Токен бота':'Бот токені',
'Сайт и формы':'Сайт және формалар','Форма на сайте отправляет POST на этот адрес с полями name, phone, email, message. Необязательное поле channel (wa, ig, tt…) — откуда пришёл человек.':'Сайттағы форма осы мекенжайға name, phone, email, message өрістерімен POST жібереді. Міндетті емес channel өрісі (wa, ig, tt…) — адамның қайдан келгені.',
'Добавьте в форму скрытое поле website — ловушку для ботов: заявки, где оно заполнено, отбрасываются. С одного адреса принимается не больше 5 заявок за 10 минут.':'Формаға жасырын website өрісін қосыңыз — бұл боттарға арналған қақпан: ол толтырылған өтінімдер қабылданбайды. Бір мекенжайдан 10 минутта 5-тен артық өтінім қабылданбайды.',
'Ключ в адресе защищает приём заявок. Если адрес попал к посторонним, смените ключ — и обновите адреса в Meta, TikTok и на сайте.':'Мекенжайдағы кілт өтінім қабылдауды қорғайды. Мекенжай бөгде адамдарға тараса, кілтті ауыстырыңыз — және Meta, TikTok пен сайттағы мекенжайларды жаңартыңыз.','Сменить ключ адреса':'Мекенжай кілтін ауыстыру',
'Канал тестовой заявки':'Сынақ өтінімінің арнасы','Тестовая заявка':'Сынақ өтінімі','Последние заявки':'Соңғы өтінімдер','Заявок ещё не было':'Әзірге өтінім болған жоқ','Адрес скопирован':'Мекенжай көшірілді','Сохранено, но порт не открылся':'Сақталды, бірақ порт ашылмады',
'Сменить ключ? Старые адреса перестанут принимать заявки, их нужно будет заменить в Meta, TikTok и на сайте.':'Кілтті ауыстырасыз ба? Ескі мекенжайлар өтінім қабылдамайды, оларды Meta, TikTok және сайтта ауыстыру керек болады.',
'https://leads.ваш-домен.kz':'https://leads.сіздің-домен.kz','У контакта нет телефона':'Байланыстың телефоны жоқ','новая сделка':'жаңа мәміле','повторное обращение → новая сделка':'қайта өтініш → жаңа мәміле','неизвестный канал':'белгісіз арна',
'новая сделка · без ответственного (добавьте менеджеров)':'жаңа мәміле · жауаптысыз (менеджерлерді қосыңыз)','отброшено: очередь заявок переполнена (слишком много заявок сразу)':'алынып тасталды: өтінімдер кезегі толып кетті (бір мезгілде тым көп өтінім)'
}))if(KK[k]===undefined)KK[k]=v;
KKP.push([/^Переписка · (\d+)$/,'Хат алмасу · $1'],[/^Ответить в (WhatsApp|Instagram|Facebook|Telegram)$/,'$1 арқылы жауап беру'],[/^(\d\d\.\d\d\.\d{4} \d\d:\d\d) · Ответ( · .+)?$/,'$1 · Жауап$2'],[/^Отправлено в (WhatsApp|Instagram|Facebook|Telegram)$/,'$1 арқылы жіберілді'],
  // суммы — только с валютой CRM: так шаблон не трогает текст сообщений и заметок («Всего хорошего»)
  [/^просрочка (\d+) дн\.$/,'мерзімі $1 күнге өтті'],[new RegExp('^следующий платёж (\\d\\d\\.\\d\\d\\.\\d{4}: '+KMON+')$'),'келесі төлем $1'],[new RegExp('^Всего ('+KMON+')$'),'Барлығы $1'],[new RegExp('^оплачено ('+KMON+')$'),'төленді $1'],[new RegExp('^осталось ('+KMON+')$'),'қалды $1'],[new RegExp('^долг ('+KMON+')$'),'қарыз $1'],[new RegExp('^возврат ('+KMON+')$'),'қайтарылды $1'],
  [/^Оплаты \((\d+)\) и график \((\d+)\)$/,'Төлемдер ($1) және кесте ($2)'],[/^Оплаты \((\d+)\)$/,'Төлемдер ($1)'],[/^Адрес для (meta|threads|tiktok|site)$/,'$1 үшін мекенжай'],[/^принимает заявки на ([\w.:\[\]]+)$/,'$1 мекенжайында өтінімдерді қабылдайды'],[/^Тестовая заявка: (.+)$/,'Сынақ өтінімі: $1'],[/^сегодня (\d\d?:\d\d)$/,'бүгін $1'],[/^завтра (\d\d?:\d\d)$/,'ертең $1'],
  [/^новая сделка · (.+)$/,'жаңа мәміле · $1'],[/^повторное обращение → новая сделка · (.+)$/,'қайта өтініш → жаңа мәміле · $1'],[/^новое сообщение в сделке «(.+)»$/,'«$1» мәмілесіне жаңа хабарлама'],[/^новое сообщение в сделке «(.+)» · (.+)$/,'«$1» мәмілесіне жаңа хабарлама · $2'],[/^отклонено: неверная подпись (.+)$/,'қабылданбады: $1 қолтаңбасы қате'],
  [/^Qoldau открыт только в сети офиса\. Соцсети шлют заявки из интернета, поэтому они приходят на отдельный порт, где нет ничего, кроме приёма заявок\. Наружу его выводит туннель \(например, Cloudflare Tunnel\) с этого компьютера на адрес (http:\/\/localhost:\d+)\. Все запросы Meta, Threads и TikTok проверяются по подписи\.$/,'Qoldau тек кеңсе желісінде ашық. Әлеуметтік желілер өтінімдерді интернеттен жібереді, сондықтан олар өтінім қабылдаудан басқа ештеңесі жоқ бөлек портқа келеді. Оны сыртқа осы компьютерден $1 мекенжайына туннель (мысалы, Cloudflare Tunnel) шығарады. Meta, Threads және TikTok сұрауларының бәрі қолтаңба бойынша тексеріледі.']);
// для окон confirm(): их текст переводчик страницы не видит
const trUI=s=>lang==='kk'?(trStr(s,'kk')||s):s;
const RUS={};for(const k in KK)if(RUS[KK[k]]===undefined)RUS[KK[k]]=k;
function trStr(s,to){const t=s.trim();if(!t)return null;const d=to==='kk'?KK:RUS;if(d[t]!==undefined)return s.replace(t,d[t]);if(to==='kk')for(const [re,rep] of KKP)if(re.test(t))return s.replace(t,t.replace(re,rep));return null}
let trBusy=false;
function trTree(root){
  if(lang!=='kk'||trBusy)return;trBusy=true;
  try{const w=document.createTreeWalker(root,NodeFilter.SHOW_TEXT,{acceptNode:n=>n.parentElement&&n.parentElement.closest('#docv,textarea,script,style,.wmsg,.nt,.bub .x')?NodeFilter.FILTER_REJECT:NodeFilter.FILTER_ACCEPT});
    let n;while(n=w.nextNode()){const v=trStr(n.nodeValue,'kk');if(v!==null&&v!==n.nodeValue)n.nodeValue=v}
    for(const el of (root.querySelectorAll?root.querySelectorAll('[placeholder],[aria-label]'):[]))for(const a of ['placeholder','aria-label']){const v0=el.getAttribute(a);if(v0){const v=trStr(v0,'kk');if(v!==null&&v!==v0)el.setAttribute(a,v)}}
  }finally{trBusy=false}
}
const trObs=new MutationObserver(ms=>{if(lang!=='kk'||trBusy)return;for(const m of ms){if(m.type==='characterData'){if(m.target.parentNode)trTree(m.target.parentNode)}else for(const x of m.addedNodes){if(x.nodeType===1)trTree(x);else if(x.nodeType===3&&x.parentNode)trTree(x.parentNode)}}});
function setLang(l){lang=l;setPref('crm-lang',l);document.documentElement.lang=l==='kk'?'kk':'ru';$('#lng').textContent=l==='kk'?'Рус':'Қаз';if(l==='kk'){trTree(document.body);trObs.observe(document.body,{childList:true,subtree:true,characterData:true})}else{trObs.disconnect();render();for(const id of ['q']){const e=$('#'+id);if(e&&RUS[e.placeholder])e.placeholder=RUS[e.placeholder]}// обратно на русский — вся страница: подвал, подсказки в полях и подписи для экранного диктора тоже
{const w=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT,{acceptNode:n=>n.parentElement&&n.parentElement.closest('#docv,textarea,script,style,.wmsg,.nt,.bub .x')?NodeFilter.FILTER_REJECT:NodeFilter.FILTER_ACCEPT});let n;while(n=w.nextNode()){const v=trStr(n.nodeValue,'ru');if(v!==null)n.nodeValue=v}
for(const el of document.querySelectorAll('[placeholder],[aria-label]'))for(const a of ['placeholder','aria-label']){const v0=el.getAttribute(a);if(v0){const v=trStr(v0,'ru');if(v!==null)el.setAttribute(a,v)}}}}}

/* ---- WhatsApp через коннектор «Qoldau WhatsApp» ---- */
const WA='Qoldau WhatsApp';
let mcp=null,waState='wait',waErr='',waChats=[],waUnread=0,waAt=0,waOpen='',waMsgs=null,waMsgErr='',waUnsub=null,waMsgUnsub=null,waBusy=false,waQ='';
const waNorm=s=>{let d=String(s||'').replace(/\D/g,'');if(d.length===11&&d[0]==='8')d='7'+d.slice(1);if(d.length===10)d='7'+d;return d};
const waClient=p=>{const d=waNorm(p);return d.length<10?null:vals('clients').find(c=>waNorm(c.phone)===d||waNorm(c.phone2)===d)||null};
const waPay=r=>{let p=r&&r.payload;if(typeof p==='string'){try{p=JSON.parse(p)}catch(e){p=null}}return p&&typeof p==='object'?p:{}};
const WA_ERR={server_not_connected:'Коннектор «'+WA+'» не подключён. Добавьте его в claude.ai → Настройки → Коннекторы (инструкция ниже).',needs_reauth:'Переподключите коннектор «'+WA+'» в claude.ai → Настройки → Коннекторы.',not_in_manifest:'Доступ к WhatsApp для этой страницы выключен. Разрешите коннектор «'+WA+'» в настройках страницы.',approval_required:'Нужно ваше разрешение на доступ к WhatsApp.',blocked_by_policy:'Коннектор WhatsApp недоступен для этой страницы.',selection_required:'У вас несколько коннекторов с именем «'+WA+'» — выберите один в окне claude.ai.',server_unavailable:'Сервер WhatsApp не отвечает. Проверьте, что мост запущен.',held_export:'WhatsApp недоступен в этом просмотре.',not_granted:'WhatsApp недоступен в этом просмотре.',capability_disabled:'WhatsApp недоступен в этом просмотре.'};
const waErrText=e=>e&&e.code==='tool_error'?(e.message||'Ошибка WhatsApp'):(WA_ERR[e&&e.code]||('Ошибка WhatsApp: '+((e&&e.message)||(e&&e.code)||'неизвестно')));
function waStart(){
  if(!mcp||waUnsub)return;
  waUnsub=mcp.watchTool(WA,'wa_list_chats',{limit:300},ev=>{
    if(ev.type==='data'){const p=waPay(ev.result);waChats=Array.isArray(p.chats)?p.chats:[];waUnread=+p.unreadTotal||0;waAt=(ev.result.cache&&ev.result.cache.storedAt)||Date.now();waState='ok';waErr='';waAuto();waRefresh()}
    else{const c=ev.error&&ev.error.code;if(['needs_reauth','server_not_connected','blocked_by_policy','approval_required','not_in_manifest','selection_required','held_export','not_granted','capability_disabled'].includes(c)){waChats=[];waUnread=0}waState='err';waErr=waErrText(ev.error);waRefresh()}
  },{refetchInterval:30000});
}
function waWatchChat(){
  if(waMsgUnsub){waMsgUnsub();waMsgUnsub=null}
  waMsgs=null;waMsgErr='';
  if(!mcp||!waOpen)return;
  waMsgUnsub=mcp.watchTool(WA,'wa_get_messages',{phone:waOpen,limit:100},ev=>{
    if(ev.type==='data'){const p=waPay(ev.result);waMsgs=Array.isArray(p.messages)?p.messages:[];waMsgErr=''}else waMsgErr=waErrText(ev.error);
    if(view==='chats')waPaint(true)
  },{refetchInterval:30000});
}
function waRefresh(){
  const n=$('#nav a[href="#chats"] i');const want=waUnread?String(waUnread):'';
  if(view==='chats')waPaint(false);else if(view==='desk')render();else if((n?n.textContent:'')!==want)render();
}
// Автозаявка: новый номер без контакта → контакт + сделка. Id детерминированы, поэтому два открытых окна не создадут дубли.
function waAuto(){
  if(!pipe().waAuto||!ready())return;
  for(const c of waChats){
    const d=waNorm(c.phone);if(d.length<10||waClient(d)||c.lastDir!=='in')continue;
    const cid='wa'+d;if(S.clients.has(cid))continue;
    const m=nextMgr();const P=cp();
    put('clients',{id:cid,name:c.name||fmtPhone(d),phone:fmtPhone(d),status:'lead',source:'wa',manager:m,created:Date.now()},true);
    put('deals',{id:'wa'+d,title:'WhatsApp: '+(c.name||fmtPhone(d)),client:cid,manager:m,amount:0,pipe:P,stage:openSt(P)[0].id,source:'wa',created:Date.now(),stageAt:Date.now()},true);
    log('deals/wa'+d,'Заявка из WhatsApp: '+String(c.lastText||'').slice(0,200));
  }
}
const waTime=ts=>{if(!ts)return'';const d=new Date(ts),n=new Date();return d.toDateString()===n.toDateString()?pad(d.getHours())+':'+pad(d.getMinutes()):pad(d.getDate())+'.'+pad(d.getMonth()+1)+' '+pad(d.getHours())+':'+pad(d.getMinutes())};
const WA_ST={sent:'✓',delivered:'✓✓',read:'✓✓ прочитано',failed:'не доставлено'};
function renderChats(){
  $('#main').innerHTML=`<div class="bar2"><h2>Чаты WhatsApp</h2><div class="g"><input id="waq" placeholder="Поиск по чатам" aria-label="Поиск по чатам" value="${esc(waQ)}"><button data-act="wa-new">Написать по номеру</button></div></div><div id="wab"></div><div class="chat"><div id="wal" class="wal"></div><div id="wam" class="wam"></div></div>`;
  waPaint(false);
}
function waPaint(onlyMsgs){
  if(view!=='chats'||!$('#wal'))return;
  const ban=$('#wab');
  if(!onlyMsgs){
    ban.innerHTML=!mcp?waHelp('WhatsApp работает через ваш сервер-мост и коннектор claude.ai. В этом просмотре коннекторы недоступны — откройте CRM на claude.ai.'):waState==='err'?waHelp(waErr):waState==='wait'?'<p class="m">Подключаемся к WhatsApp…</p>':`<p class="m" style="margin:0 0 8px">Обновлено в ${esc(waTime(waAt))} · новые сообщения подтягиваются каждые 30 секунд</p>`;
    const qq=waQ.toLowerCase();
    const cs=waChats.filter(c=>{if(!qq)return true;const cl=waClient(c.phone);return [c.name,c.phone,c.lastText,cl&&cl.name].some(x=>String(x||'').toLowerCase().includes(qq))});
    $('#wal').innerHTML=cs.map(c=>{const cl=waClient(c.phone);return `<button type="button" class="wci ${waNorm(c.phone)===waOpen?'on':''}" data-act="wa-open" data-wp="${esc(waNorm(c.phone))}"><span class="wn">${esc(cl?cl.name:(c.name||fmtPhone(c.phone)))}${c.unread?`<i>${esc(c.unread)}</i>`:''}</span><span class="m">${c.lastDir==='out'?'Вы: ':''}${esc(String(c.lastText||'').slice(0,80))}</span><span class="m wt2">${esc(waTime(c.lastAt))}${cl?'':' · нет в CRM'}</span></button>`}).join('')||`<p class="m" style="padding:10px">${waState==='ok'?(qq?'Ничего не найдено':'Пока нет переписок. Как только клиент напишет на ваш номер WhatsApp, чат появится здесь.'):''}</p>`;
  }
  const box=$('#wam');
  if(!waOpen){box.innerHTML='<p class="m" style="padding:16px">Выберите чат слева</p>';return}
  const chat=waChats.find(c=>waNorm(c.phone)===waOpen)||{phone:waOpen};
  const cl=waClient(waOpen);
  const deals=cl?vals('deals').filter(d=>d.client===cl.id&&isOpen(d)):[];
  const inWin=!!chat.inWindow;
  let head=`<div class="wah"><div><b>${esc(cl?cl.name:(chat.name||fmtPhone(waOpen)))}</b><div class="m">${esc(fmtPhone(waOpen))}${cl&&cl.manager?' · '+esc(cl.manager):''}</div></div><div class="g">${cl?`<button type="button" class="ghost" data-act="open" data-col="clients" data-id="${esc(cl.id)}">Контакт</button>${deals.map(d=>`<button type="button" class="ghost" data-act="open" data-col="deals" data-id="${esc(d.id)}">${esc(d.title)}</button>`).join('')}`:`<button type="button" data-act="wa-lead">Создать заявку</button>`}</div></div>`;
  const list=waMsgErr?`<p class="warn" style="padding:12px">${esc(waMsgErr)}</p>`:waMsgs===null?'<p class="m" style="padding:12px">Загружаем переписку…</p>':waMsgs.length?waMsgs.map(m=>`<div class="wmsg ${m.dir==='out'?'out':'in'}"><div>${esc(m.text||'')}</div><div class="m">${esc(waTime(m.ts))}${m.dir==='out'?' · '+esc(WA_ST[m.status]||m.status||''):''}${m.by?' · '+esc(m.by):''}${m.error?' · '+esc(m.error):''}</div></div>`).join(''):'<p class="m" style="padding:12px">Сообщений пока нет</p>';
  const keep=$('#wat')?$('#wat').value:'',kt=$('#wtn')?$('#wtn').value:'',kp=$('#wtp')?$('#wtp').value:'',foc=document.activeElement&&document.activeElement.id;
  const sc=$('#wml'),atBottom=!sc||sc.scrollHeight-sc.scrollTop-sc.clientHeight<40;
  box.innerHTML=head+`<div id="wml" class="wml">${list}</div><div class="wac">${inWin?`${tpls().length?`<div class="g">${tpls().map((t,i)=>`<button type="button" class="ghost" data-act="wa-tpl" data-i="${i}">${esc(t.name)}</button>`).join('')}</div>`:''}<textarea id="wat" placeholder="Сообщение клиенту" aria-label="Сообщение клиенту"></textarea><div class="g"><button type="button" class="pri" data-act="wa-send" ${waBusy?'disabled':''}>Отправить</button><span class="m">Ctrl+Enter — отправить</span></div>`:`<p class="m" style="margin:0">Клиент не писал больше 24 часов — WhatsApp разрешает написать первым только одобренным шаблоном из Meta.</p><div class="g"><input id="wtn" placeholder="Имя шаблона в Meta, напр. hello_client" aria-label="Имя шаблона" style="flex:1"><input id="wtp" placeholder="Значения {{1}}, {{2}} через |" aria-label="Значения переменных шаблона" style="flex:1"><button type="button" class="pri" data-act="wa-tsend" ${waBusy?'disabled':''}>Отправить шаблон</button></div>`}</div>`;
  if($('#wat'))$('#wat').value=keep;if($('#wtn'))$('#wtn').value=kt;if($('#wtp'))$('#wtp').value=kp;
  if(foc&&$('#'+foc))$('#'+foc).focus();
  const l=$('#wml');if(l&&atBottom)l.scrollTop=l.scrollHeight;
}
function waHelp(msg){return `<div class="box" style="margin-bottom:12px"><p class="warn" style="margin:0 0 6px">${esc(msg)}</p><details><summary>Как подключить WhatsApp</summary><ol class="m" style="margin:8px 0 0;padding-left:20px"><li>Запустите на своём сервере мост «Qoldau WhatsApp» (папка whatsapp-bridge, инструкция в README).</li><li>В Meta for Developers укажите вебхук https://ваш-домен/webhook и подпишитесь на поле messages.</li><li>В claude.ai → Настройки → Коннекторы → «Добавить свой коннектор»: имя <b>${esc(WA)}</b> (точно так), адрес https://ваш-домен/mcp/ВАШ_СЕКРЕТ.</li><li>Откройте этот раздел снова и разрешите странице доступ к коннектору.</li></ol></details></div>`}
async function waOpenChat(p){
  waOpen=waNorm(p);waWatchChat();
  if(view!=='chats'){location.hash='#chats';return}
  waPaint(false);
  const c=waChats.find(x=>waNorm(x.phone)===waOpen);
  if(mcp&&c&&c.unread){c.unread=0;waUnread=waChats.reduce((n,x)=>n+(+x.unread||0),0);waPaint(false);try{await mcp.callTool(WA,'wa_mark_read',{phone:waOpen});mcp.invalidate(WA,'wa_list_chats').catch(()=>{})}catch(e){}}
}
async function waSend(phone,text,tpl){
  if(!mcp){toast('WhatsApp недоступен в этом просмотре');return false}
  if(waBusy)return false;waBusy=true;if(view==='chats')waPaint(true);
  const by=mfM()||'';const p=waNorm(phone);
  try{
    if(tpl)await mcp.callTool(WA,'wa_send_template',{phone:p,template:tpl.name,lang:'ru',params:tpl.params,by});
    else await mcp.callTool(WA,'wa_send',{phone:p,text,by});
    const cl=waClient(p);
    if(cl){const d=vals('deals').filter(x=>x.client===cl.id&&isOpen(x)).sort((a,b)=>(b.created||0)-(a.created||0))[0];log(d?'deals/'+d.id:'clients/'+cl.id,'WhatsApp отправлено: '+(tpl?'шаблон '+tpl.name:text).slice(0,500),'msg')}
    toast('Отправлено в WhatsApp');
    mcp.invalidate(WA).catch(()=>{});
    return true;
  }catch(e){
    toast(e&&(e.code==='server_unavailable'||e.code==='upstream_error')?'Нет ответа от сервера — проверьте чат, прежде чем отправлять снова':waErrText(e));return false;
  }finally{waBusy=false;if(view==='chats')waPaint(true)}
}

/* ---- распределение, телефоны ---- */
function nextMgr(){const rr=pipe().rr;if(!rr||!rr.on||!Array.isArray(rr.list)||!rr.list.length)return '';const i=(+rr.i||0);const m=rr.list[i%rr.list.length];put('settings',{...pipe(),id:'pipeline',rr:{...rr,i:i+1}},true);return m}
function fmtPhone(v){const d=digits(v);return d.length===11&&d[0]==='7'?`+7 ${d.slice(1,4)} ${d.slice(4,7)}-${d.slice(7,9)}-${d.slice(9)}`:String(v).trim()}

/* ---- документы ---- */
const org=()=>pipe().org||{};
function buyer(d){const co=S.companies.get(d.companyId),c=S.clients.get(d.client)||{};return co?{name:co.name,bin:co.bin||'',addr:co.legal||co.address||'',dir:co.director||''}:{name:c.name||'',bin:'',addr:'',dir:c.name||''}}
function docNo(d){if(d.docNo)return d.docNo;const n=Math.max(0,...vals('deals').map(x=>+x.docNo||0))+1;put('deals',{...d,docNo:n},true);return n}
const ce='style="border:1px solid #999;padding:4px 6px"',cr='style="border:1px solid #999;padding:4px 6px;text-align:right"';
function itemsTable(d){const it=Array.isArray(d.items)?d.items:[];const c=calc(d);
  return `<table style="border-collapse:collapse;width:100%;font-size:13px;margin:10px 0"><tr><th ${ce}>№</th><th ${ce}>Наименование</th><th ${ce}>Кол-во</th><th ${ce}>Ед.</th><th ${ce}>Цена</th><th ${ce}>Скидка</th><th ${ce}>Сумма</th></tr>${it.length?it.map((x,i)=>{const p=S.products.get(x.pid)||{};return `<tr><td ${ce}>${i+1}</td><td ${ce}>${esc(p.name||x.name||'')}</td><td ${cr}>${esc(x.qty)}</td><td ${ce}>${esc(p.unit||'шт.')}</td><td ${cr}>${esc(money(x.price))}</td><td ${cr}>${+x.disc?esc(x.disc)+'%':''}</td><td ${cr}>${esc(money(lineT(x)))}</td></tr>`}).join(''):`<tr><td ${ce}>1</td><td ${ce}>${esc(d.title)}</td><td ${cr}>1</td><td ${ce}>усл.</td><td ${cr}>${esc(money(d.amount))}</td><td ${ce}></td><td ${cr}>${esc(money(d.amount))}</td></tr>`}</table>
  <div style="text-align:right">${c.disc?`Скидка ${esc(d.discount)}%: −${esc(money(c.disc))}<br>`:''}${c.vat?(d.vat==='add'?'НДС 12%: ':'В том числе НДС 12%: ')+esc(money(c.vat))+'<br>':'Без НДС<br>'}<b>Итого к оплате: ${esc(money(it.length?c.total:d.amount))}</b></div>`}
function openDoc(kind){
  const d=S.deals.get(dr&&dr.id);if(!d)return;docKind=kind;const o=org(),b=buyer(d),n=docNo(d),dt=fdate(today()),c=calc(d),total=(d.items||[]).length?c.total:+d.amount||0;
  const need=!o.name?'<p style="color:#b00020;margin:0 0 10px">Заполните свои реквизиты в разделе «Настройки → Ваши реквизиты», чтобы они попали в документ.</p>':'';
  let h='';
  if(kind==='inv'){
    h=`${need}<table style="border-collapse:collapse;width:100%;font-size:13px"><tr><td ${ce}>Бенефициар: <b>${esc(o.name||'________')}</b><br>БИН: ${esc(o.bin||'')}</td><td ${ce}>ИИК<br><b>${esc(o.iik||'')}</b></td><td ${ce}>Кбе<br><b>${esc(o.kbe||'')}</b></td></tr><tr><td ${ce}>Банк бенефициара: ${esc(o.bank||'')}</td><td ${ce}>БИК<br><b>${esc(o.bik||'')}</b></td><td ${ce}>Код назначения платежа<br><b>${esc(o.knp||'')}</b></td></tr></table>
    <h2 style="font-size:18px;margin:16px 0 8px">Счёт на оплату № ${n} от ${dt}</h2>
    <p style="margin:2px 0">Поставщик: <b>${esc(o.name||'')}</b>, БИН ${esc(o.bin||'')}, ${esc(o.address||'')}${o.phone?', тел. '+esc(o.phone):''}</p>
    <p style="margin:2px 0">Покупатель: <b>${esc(b.name)}</b>${b.bin?', БИН/ИИН '+esc(b.bin):''}${b.addr?', '+esc(b.addr):''}</p>
    <p style="margin:2px 0">Основание: ${esc(d.title)}</p>${itemsTable(d)}
    <p>Всего наименований ${(d.items||[]).length||1}, на сумму ${esc(money(total))}</p>
    <p style="margin-top:28px">Руководитель _______________ / ${esc(o.director||'')}</p>`;
  }else if(kind==='act'){
    h=`${need}<h2 style="font-size:18px;margin:0 0 8px">Акт выполненных работ (оказанных услуг) № ${n} от ${dt}</h2>
    <p style="margin:2px 0">Исполнитель: <b>${esc(o.name||'')}</b>, БИН ${esc(o.bin||'')}</p><p style="margin:2px 0">Заказчик: <b>${esc(b.name)}</b>${b.bin?', БИН/ИИН '+esc(b.bin):''}</p>
    ${itemsTable(d)}<p>Вышеперечисленные работы (услуги) выполнены полностью и в срок. Заказчик претензий по объёму, качеству и срокам не имеет.</p>
    <table style="width:100%;margin-top:28px;font-size:13px"><tr><td>Исполнитель:<br><br>_______________ / ${esc(o.director||'')}</td><td>Заказчик:<br><br>_______________ / ${esc(b.dir||'')}</td></tr></table>`;
  }else{
    const items=(d.items||[]).length?(d.items||[]).map((x,i)=>`${i+1}) ${pname(x.pid)||x.name} — ${x.qty} × ${money(x.price)}${+x.disc?' − '+x.disc+'%':''} = ${money(lineT(x))}`).join('\n'):`1) ${d.title} — ${money(d.amount)}`;
    const ctpl=kind.startsWith('c:')?(docTpls().find(x=>'c:'+x.id===kind)||{}).body||'':pipe().contract||DEF_CONTRACT;
    const t=String(ctpl).replace(/\{номер\}/g,n).replace(/\{дата\}/g,dt).replace(/\{продавец\}/g,o.name||'________').replace(/\{бин\}/g,o.bin||'________').replace(/\{руководитель\}/g,o.director||'________').replace(/\{адрес\}/g,o.address||'').replace(/\{банк\}/g,o.bank||'').replace(/\{иик\}/g,o.iik||'').replace(/\{бик\}/g,o.bik||'').replace(/\{кбе\}/g,o.kbe||'').replace(/\{покупатель\}/g,b.name||'________').replace(/\{бин_покупателя\}/g,b.bin||'________').replace(/\{адрес_покупателя\}/g,b.addr||'').replace(/\{товары\}/g,items).replace(/\{сумма\}/g,money(total)+(d.vat==='add'?' с учётом НДС':d.vat==='inc'?', в том числе НДС 12%':', без НДС'));
    h=`${need}${kind.startsWith('c:')?'':'<p style="color:#666;margin:0 0 10px;font-size:12px">Шаблон договора — проверьте текст у юриста. Изменить шаблон можно в «Настройках».</p>'}<div style="white-space:pre-wrap">${esc(t)}</div>`;
  }
  $('#docv').innerHTML=h;$('#doct').textContent=kind==='inv'?'Счёт на оплату':kind==='act'?'Акт выполненных работ':kind.startsWith('c:')?((docTpls().find(x=>'c:'+x.id===kind)||{}).name||'Документ'):'Договор';docName=$('#doct').textContent+' № '+n;
  log('deals/'+d.id,`Сформирован документ: ${$('#doct').textContent} № ${n}`);
  for(const x of $$('#doc [data-act=doc-pdf],#doc [data-act=doc-htmlf]'))x.hidden=!dlNs;$('#dochint').textContent=dlNs?'PDF собирается как картинка страниц: текст в нём не выделяется. Чтобы править документ, скопируйте его в Word или Google Документы.':'Вставьте документ в Word или Google Документы, там его можно распечатать или сохранить в PDF.';
  $('#doc').showModal();
}
async function copyDoc(html){
  const el=$('#docv');
  if(html&&window.ClipboardItem){try{await navigator.clipboard.write([new ClipboardItem({'text/html':new Blob(['<div style="font-family:Arial,sans-serif;font-size:14px;color:#111">'+el.innerHTML+'</div>'],{type:'text/html'}),'text/plain':new Blob([el.innerText],{type:'text/plain'})})]);toast('Скопировано с оформлением — вставьте в Word или Google Документы');return}catch(e){}}
  copy(el.innerText,'Текст документа скопирован');
}

/* ---- быстрая заявка ---- */
$('#qs').innerHTML=opts(SRC);
$('#docc').addEventListener('click',()=>$('#doc').close());
$('#lng').addEventListener('click',()=>setLang(lang==='kk'?'ru':'kk'));
document.addEventListener('focusin',e=>{if(e.target.id==='tms'&&!e.target.value)tmSearch('')});
$('#qlc').addEventListener('click',()=>$('#ql').close());
$('#qlf').addEventListener('submit',e=>{
  e.preventDefault();const name=$('#qn').value.trim();if(!name)return;
  const ph=$('#qp').value.trim(),dg=digits(ph),src=$('#qs').value;
  let c=dg.length>=10?vals('clients').find(x=>digits(x.phone)===dg||digits(x.phone2)===dg):null;const found=!!c;
  if(!c){c={id:uid(),name,phone:ph?fmtPhone(ph):'',status:'lead',source:src,manager:mfM(),created:Date.now()};put('clients',c,true)}
  if(!c.manager){const m=mfM()||nextMgr();if(m){c={...c,manager:m};put('clients',c,true)}}
  const P=cp(),d={id:uid(),title:$('#qt').value.trim()||('Заявка: '+name),client:c.id,companyId:c.companyId||'',manager:c.manager,amount:+$('#qa').value||0,pipe:P,stage:openSt(P)[0].id,source:src,created:Date.now(),stageAt:Date.now()};
  log('deals/'+d.id,'Заявка создана'+(found?' · контакт найден по телефону: '+c.name:''));autoTask(d);put('deals',d);
  $('#ql').close();$('#qlf').reset();openDr('deals',d.id);toast(found?'Контакт уже был — сделка привязана к нему':'Заявка создана');
});
addEventListener('keydown',e=>{
  if(e.ctrlKey||e.metaKey||e.altKey)return;const t=e.target;
  if(/^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)||t.isContentEditable||document.querySelector('dialog[open]'))return;
  const k=e.key.toLowerCase();
  if(k==='/'){e.preventDefault();$('#q').focus()}
  else if(k==='n'||k==='т'){e.preventDefault();openDr('deals')}
  else if(k==='z'||k==='я'){e.preventDefault();$('#ql').showModal();$('#qn').focus()}
});

/* ---- уведомление ---- */
function toast(msg,undo){
  undoFn=undo||null;$('#tm').textContent=msg;$('#tu').style.display=undo?'':'none';
  $('#toast').classList.add('on');clearTimeout(toastT);toastT=setTimeout(()=>$('#toast').classList.remove('on'),5000);
}
$('#tu').addEventListener('click',()=>{if(undoFn)undoFn();undoFn=null;$('#toast').classList.remove('on')});

/* ---- действия ---- */
function moveDeal(id,stage,quiet){
  const d=S.deals.get(id);if(!d||stOf(d)===stage)return;
  const r={...d,stage};stageLog(d,r);put('deals',r);
  if(!quiet&&stage==='lost'&&!d.lossReason)openDr('deals',id);
}
async function copy(text,ok){try{await navigator.clipboard.writeText(text);toast(ok)}catch(e){toast('Браузер не разрешил копирование')}}
const csvCell=v=>'"'+String(v??'').replace(/"/g,'""')+'"';
document.addEventListener('click',e=>{
  const b=e.target.closest('[data-act]');if(!b)return;
  const {act,col,id}=b.dataset;
  const cur_=dr&&!dr.isNew?{col:dr.col,id:dr.id}:null;
  if(act==='new'){const p={};for(const k of ['client','deal','stage','due','parent'])if(b.dataset[k])p[k]=b.dataset[k];if(b.dataset.company)p.companyId=b.dataset.company;openDr(col,null,p,b.closest('#dr')?cur_:null)}
  else if(act==='open'){if(e.target.closest('input'))return;openDr(col,id,null,b.closest('#dr')?cur_:null)}
  else if(act==='jump')openDr(col,id,null,cur_);
  else if(act==='del')del(col,id);
  else if(act==='mv'){const d=S.deals.get(id);if(!d)return;const a=allSt(pipeOf(d));const i=a.findIndex(s=>s.id===stOf(d));const n=a[Math.max(0,Math.min(a.length-1,i+ +b.dataset.d))];moveDeal(id,n.id)}
  else if(act==='sample'&&!EMB)sample();
  else if(act==='dview'){dview=b.dataset.v;setPref('crm-dview',dview);render()}
  else if(act==='tv'){tv=b.dataset.v;setPref('crm-tv',tv);render()}
  else if(act==='wk'){wk=+b.dataset.d===0?0:wk+ +b.dataset.d;render()}
  else if(act==='mo'){moOff=+b.dataset.d===0?0:moOff+ +b.dataset.d;render()}
  else if(act==='pipe'){curPipe=b.dataset.v;setPref('crm-pipe',curPipe);sel.clear();render()}
  else if(act==='addnote'){const t=$('#nt').value.trim();if(!t||!dr)return;const ty=$('#ntt').value;$('#nt').value='';put('notes',{id:uid(),ref:dr.col+'/'+dr.id,type:ty,text:t,at:Date.now()})}
  else if(act==='tpl'){const t=tpls()[+b.dataset.i];if(t){$('#msg').value=fillTpl(t.text);updWa()}}
  else if(act==='rp-send'){const m=$('#msg'),t=m?m.value.trim():'',ch=b.dataset.ch;if(!t){toast('Напишите текст сообщения');return}if(!dr)return;
    b.disabled=true;qapi('POST','/api/crm/reply',{client:b.dataset.cl,ref:dr.col+'/'+dr.id,ch,text:t}).then(()=>{toast('Отправлено в '+LCH[ch]);const x=$('#msg');if(x){x.value='';updWa()}}).catch(e=>toast(e.message)).finally(()=>{b.disabled=false})}
  else if(act==='sl-reload'){const rec=dr&&S[dr.col].get(dr.id);const cid=dr&&(dr.col==='clients'?dr.id:rec&&rec.client);if(cid){SALES.delete(cid);renderSide(true)}}
  else if(act==='msg-copy'){const t=$('#msg').value.trim();if(t)copy(t,'Текст скопирован')}
  else if(act==='msg-log'){const t=$('#msg').value.trim();if(!t||!dr)return;$('#msg').value='';put('notes',{id:uid(),ref:dr.col+'/'+dr.id,type:'msg',text:t,at:Date.now()})}
  else if(act==='it-add'){const d=S.deals.get(dr.id),p=S.products.get($('#itp').value);if(!d||!p)return;const qty=Math.max(1,+$('#itq').value||1),pt=$('#itpt').value==='opt'&&+p.price2?'opt':'',disc=Math.min(100,Math.max(0,+$('#itd').value||0));$('#itq').value=1;$('#itd').value='';log('deals/'+d.id,`Добавлен товар: ${p.name} × ${qty}${pt?' (опт)':''}${disc?', скидка '+disc+'%':''}`);put('deals',{...d,items:[...(Array.isArray(d.items)?d.items:[]),{pid:p.id,name:p.name,qty,price:pt?+p.price2:+p.price||0,pt,disc,cost:+p.cost||0}]})}
  else if(act==='pay-add'){const d=S.deals.get(dr.id);const a=+$('#pya').value;if(!d||!(a>0))return;const p={amount:a,date:$('#pyd').value||today(),note:$('#pyn').value.trim(),at:Date.now()};$('#pya').value='';$('#pyn').value='';log('deals/'+d.id,`Оплата: ${money(a)}${p.note?' · '+p.note:''}`);put('deals',{...d,payments:[...(Array.isArray(d.payments)?d.payments:[]),p]})}
  else if(act==='pay-del'){const d=S.deals.get(dr.id);if(!d)return;const ps=[...(d.payments||[])];const [x]=ps.splice(+b.dataset.i,1);log('deals/'+d.id,`Удалена оплата: ${money(x&&x.amount)}`);put('deals',{...d,payments:ps})}
  else if(act==='doc')openDoc(b.dataset.t);
  else if(act==='doc-html')copyDoc(true);
  else if(act==='doc-pdf')docPdf(b);
  else if(act==='doc-htmlf'){if(dlNs)dlSave(docFile('html'),docHtmlFile())}
  else if(act==='dt-add'&&can('settings')){saveDocTpls([...docTpls(),{id:uid(),name:'Новый документ',body:'{продавец}, БИН {бин}\n\n{покупатель}\n\nДокумент № {номер} от {дата}\n\n{товары}\n\nИтого: {сумма}'}],'Добавлен шаблон документа');setTimeout(render,50)}
  else if(act==='dt-del'&&can('settings')){if(b.dataset.sure!=='1'){b.dataset.sure='1';b.textContent='Точно удалить?';return}const l=[...docTpls()];const [x]=l.splice(+b.dataset.i,1);saveDocTpls(l,'Удалён шаблон документа: '+(x&&x.name||''));setTimeout(render,50)}
  else if(act==='mtab'){$('#dr').dataset.m=b.dataset.v;for(const x of $$('#dr [data-act=mtab]'))x.classList.toggle('on',x.dataset.v===b.dataset.v)}
  else if(act==='doc-txt')copyDoc(false);
  else if(act==='plow'){plow=!plow;render()}
  else if(act==='atab'){atab=b.dataset.v;if(atab==='leads')leadsSt=null;render()}
  else if(act==='ld-save')leadsSave();
  else if(act==='ld-clr'){const k=b.dataset.k;leadsClr.add(k);const i=$('#ld-'+k);if(i){i.value='';i.placeholder='будет стёрт при сохранении'}b.remove()}
  else if(act==='ld-newkey'){if(confirm(trUI('Сменить ключ? Старые адреса перестанут принимать заявки, их нужно будет заменить в Meta, TikTok и на сайте.'))){leadsSt.cfg={...leadsSt.cfg,key:''};leadsSave()}}
  else if(act==='ld-reload'){leadsSt=null;leadsErr='';leadsClr.clear();render()}
  else if(act==='ld-copy')copy(b.dataset.v,'Адрес скопирован');
  else if(act==='ld-gen'){const a=new Uint8Array(12);crypto.getRandomValues(a);$('#ld-metaVerify').value=[...a].map(x=>x.toString(16).padStart(2,'0')).join('')}
  else if(act==='ld-test'){qapi('POST','/api/crm/leads/test',{ch:$('#ld-tch').value}).then(j=>{toast('Тестовая заявка: '+j.result);leadsSt=null;render()}).catch(e=>toast(e.message))}
  else if(act==='seg-go'){cseg=b.dataset.v;ctab='';if(location.hash==='#contacts')render();else location.hash='#contacts'}
  else if(act==='lk-add'){const v=$('#dlk')&&$('#dlk').value;if(v&&dr)linkSet(dr.id,v,true)}
  else if(act==='lk-del'){if(dr)linkSet(dr.id,b.dataset.id,false)}
  else if(act==='lk-rep')repeatDeal();
  else if(act==='boss-ok'){const n=S.notes.get(b.dataset.id);if(!n)return;put('notes',{...n,seen:Date.now(),seenBy:ME.id||''});if(dr)renderSide(true)}
  else if(act==='ctab'){ctab=ctab===b.dataset.v?'':b.dataset.v;render()}
  else if(act==='imp2'){i2={e:b.dataset.e||'clients',rows:[],head:[],map:[]};$('#i2e').value=i2.e;$('#i2t').value='';i2Paint();$('#imp2').showModal()}
  else if(act==='merge'||act==='dup-ign'){const col=b.dataset.col,g=dupGroups(col)[+b.dataset.g];if(!g)return;if(act==='dup-ign'){dupIgnore(g);return}const keep=(document.querySelector(`input[name="mg${b.dataset.g}"]:checked`)||{}).value||g[0].id;mergeRecs(col,keep,g.map(r=>r.id))}
  else if(act==='dc-add'){const v=$('#dcp')&&$('#dcp').value;if(v)dcSet(ids=>[...ids,v])}
  else if(act==='dc-del')dcSet(ids=>ids.filter(x=>x!==b.dataset.id));
  else if(act==='dc-main')dcSet(ids=>[b.dataset.id,...ids.filter(x=>x!==b.dataset.id)]);
  else if(act==='ck-add'){const v=$('#ckn').value.trim();if(!v)return;$('#ckn').value='';ckSet(l=>[...l,{t:v.slice(0,300),done:false}]);setTimeout(()=>$('#ckn')&&$('#ckn').focus(),0)}
  else if(act==='ck-del')ckSet(l=>l.filter((x,i)=>i!==+b.dataset.i));
  else if(act==='tm-add'&&can('roles')){const u=b.dataset.uid;const l=team().list;if(!u||l.some(x=>x.uid===u))return;NAMES[u]=b.dataset.n||NAMES[u]||'';const self_=!l.length&&ME.id&&u!==ME.id?[{uid:ME.id,mgr:myMgr(),role:'admin'}]:[];saveTeam([...self_,...l,{uid:u,mgr:'',role:'manager'}],null,'Добавлен сотрудник: '+(b.dataset.n||''))}
  else if(act==='tm-del'&&can('roles')){const l=[...team().list];if(l[+b.dataset.i]&&l[+b.dataset.i].uid===ME.id&&!ME.isOwner){toast('Нельзя убрать себя из списка');return}const [x]=l.splice(+b.dataset.i,1);saveTeam(l,null,'Убран сотрудник: '+pname_(x&&x.uid))}
  else if(act==='rl-del'&&can('rules')){const r=rulesList().find(x=>x.id===b.dataset.id);saveRules(rulesList().filter(x=>x.id!==b.dataset.id),'Удалено правило: '+(r?ruleText(r):''))}
  else if(act==='rl-add'&&can('rules')){
    const g=i=>$('#'+i)?$('#'+i).value.trim():'';const when=g('rw'),a=g('ra');let val=g('rv');const text=g('rt');
    if(when==='stage'&&!g('rs')){toast('Выберите этап');return}
    if(['task','wa','note'].includes(a)&&!text){toast('Напишите текст');return}
    if(a==='manager'){if(/^по очереди$/i.test(val))val='rr';if(!val){toast('Укажите ответственного или «по очереди»');return}}
    if(a==='status'){const k=Object.keys(CST).find(k=>k===val||CST[k].toLowerCase()===val.toLowerCase());if(!k){toast('Статус: '+Object.values(CST).join(', '));return}val=k}
    if(a==='tag'&&!val){toast('Укажите тег');return}
    const r={id:'r'+uid(),on:true,when,pipe:g('rp')||cp(),stage:g('rs'),days:Math.max(1,+g('rd')||1),minAmt:+g('rm')||0,src:g('rsrc'),act:a,text,type:g('rty')||'call',due:Math.max(0,+g('rdue')||0),val};
    saveRules([...rulesList(),r],'Добавлено правило: '+ruleText(r));toast('Правило добавлено')}
  else if(act==='tr-rest'){const t=S.trash.get(b.dataset.id);if(!t||!S[t.col])return;putX(t.col,t.data);delX('trash',t.id);audit('restore','Восстановлено из корзины: '+recTitle(t.data));toast('Восстановлено');render()}
  else if(act==='tr-del'&&can('roles')){const t=S.trash.get(b.dataset.id);if(!t)return;if(b.dataset.sure!=='1'){b.dataset.sure='1';b.textContent='Точно?';b.style.width='auto';return}delX('trash',t.id);audit('delete','Удалено навсегда: '+recTitle(t.data));render()}
  else if(act==='tr-empty'&&can('roles')){if(b.dataset.sure!=='1'){b.dataset.sure='1';b.textContent='Точно очистить? Восстановить будет нельзя';return}const ts=vals('trash');ts.forEach(t=>delX('trash',t.id));audit('delete','Корзина очищена: '+ts.length);render()}
  else if(act==='f-del'){if(b.dataset.sure!=='1'){b.dataset.sure='1';b.textContent='Удалить?';b.style.width='auto';return}deleteFile(b.dataset.id)}
  else if(act==='wa-open')waOpenChat(b.dataset.wp);
  else if(act==='wa-chat'){dr=null;$('#dr').close();waOpenChat(b.dataset.wp)}
  else if(act==='wa-send'){const t=$('#wat').value.trim();if(!t||!waOpen)return;waSend(waOpen,t).then(ok=>{if(ok&&$('#wat'))$('#wat').value=''})}
  else if(act==='wa-tsend'){const n=$('#wtn').value.trim();if(!/^[a-z0-9_]{1,512}$/.test(n)){toast('Имя шаблона — латиница, цифры и _ как в Meta');return}const ps=$('#wtp').value.split('|').map(s=>s.trim()).filter(Boolean);waSend(waOpen,'',{name:n,params:ps})}
  else if(act==='wa-dsend'){const t=$('#msg').value.trim();if(!t){toast('Напишите текст сообщения');return}waSend(b.dataset.wp,t).then(ok=>{if(ok&&$('#msg')){$('#msg').value='';updWa()}})}
  else if(act==='wa-tpl'){const t=tpls()[+b.dataset.i];const cl=waClient(waOpen);if(!t)return;const d=cl&&vals('deals').filter(x=>x.client===cl.id&&isOpen(x)).sort((a,b)=>(b.created||0)-(a.created||0))[0];$('#wat').value=cl?fillTpl(t.text,d?{col:'deals',id:d.id}:{col:'clients',id:cl.id}):t.text.replace(/\{[^}]+\}/g,'');$('#wat').focus()}
  else if(act==='wa-lead'){if(!waOpen||waClient(waOpen))return;const ch=waChats.find(c=>waNorm(c.phone)===waOpen)||{};const m=mfM()||nextMgr(),P=cp(),cid=uid();const nm=ch.name||fmtPhone(waOpen);put('clients',{id:cid,name:nm,phone:fmtPhone(waOpen),status:'lead',source:'wa',manager:m,created:Date.now()},true);const did=uid();put('deals',{id:did,title:'WhatsApp: '+nm,client:cid,manager:m,amount:0,pipe:P,stage:openSt(P)[0].id,source:'wa',created:Date.now(),stageAt:Date.now()});log('deals/'+did,'Заявка из WhatsApp: '+String(ch.lastText||'').slice(0,200));autoTask(S.deals.get(did));toast('Заявка создана');waPaint(true)}
  else if(act==='wa-new'){const box=$('#wab');box.innerHTML=`<div class="box" style="margin-bottom:12px"><div class="g"><input id="wnp" placeholder="Номер, напр. +7 701 123 45 67" aria-label="Номер телефона" style="flex:1"><button data-act="wa-new-go">Открыть чат</button></div></div>`;$('#wnp').focus()}
  else if(act==='wa-new-go'){const p=waNorm($('#wnp').value);if(p.length!==11){toast('Проверьте номер');return}waOpenChat(p)}
  else if(act==='dlink')copy(APP_URL+'#d-'+dr.id,'Ссылка на сделку скопирована');
  else if(act==='it-del'){const d=S.deals.get(dr.id);if(!d)return;const it=[...(d.items||[])];const [x]=it.splice(+b.dataset.i,1);log('deals/'+d.id,`Убран товар: ${x?pname(x.pid)||x.name:''}`);put('deals',{...d,items:it})}
  else if(act==='star'){const d=S.deals.get(id);if(d)put('deals',{...d,star:!d.star})}
  else if(act==='fstar'){fStar=!fStar;render()}
  else if(act==='freset'){fStar=false;fSrc='';fTag='';fMin='';render()}
  else if(act==='sort'){const v=b.dataset.v,k=b.dataset.k,c0=sortK[v]||{k:b.dataset.dk,d:+b.dataset.dd};sortK[v]={k,d:c0.k===k?-c0.d:1};render()}
  else if(act==='ql'){$('#ql').showModal();$('#qn').focus()}
  else if(act==='dup'){const d=S.deals.get(dr&&dr.id);if(!d)return;const n={...d,id:uid(),title:d.title+' (копия)',stage:openSt(pipeOf(d))[0].id,created:Date.now(),stageAt:Date.now(),closedAt:null,lossReason:'',lostAt:null,star:false};log('deals/'+n.id,`Создана копией сделки «${d.title}»`);put('deals',n);openDr('deals',n.id);toast('Сделка скопирована')}
  else if(act==='kp'){const d=S.deals.get(dr&&dr.id);if(!d)return;const c=calc(d),cl=S.clients.get(d.client)||{};
    const L=['Коммерческое предложение',`для ${[cl.name,coName(d.companyId)].filter(Boolean).join(', ')||'клиента'}`,`«${d.title}»`,'',...(d.items||[]).map((x,i)=>`${i+1}. ${pname(x.pid)||x.name} — ${x.qty} × ${money(x.price)} ${+x.disc?` − ${x.disc}%`:''} = ${money(lineT(x))}`),'',...(c.disc?[`Скидка ${d.discount}%: −${money(c.disc)}`]:[]),...(c.vat?[d.vat==='add'?`НДС 12%: ${money(c.vat)}`:`В т.ч. НДС 12%: ${money(c.vat)}`]:[]),`Итого: ${money(c.total)}`,...(d.manager?['',`Менеджер: ${d.manager}`]:[])];
    $('#msg').value=L.join('\n');updWa();$('#msg').scrollIntoView({block:'center'});toast('КП готово — скопируйте или отправьте в WhatsApp')}
  else if(act==='b-task'){const tx=$('#btx').value.trim();if(!tx)return;const n=sel.size;[...sel].forEach(i=>{const d=S.deals.get(i);if(!d)return;put('tasks',{id:uid(),text:tx,type:'call',deal:i,client:d.client||'',manager:d.manager||'',due:today(),done:false,created:Date.now()},true);log('deals/'+i,'Поставлена задача: '+tx)});toast('Задачи поставлены: '+n);sel.clear();render()}
  else if(act==='bk-copy'&&!can('export'))toast('Экспорт доступен руководителю и администратору');
  else if(act==='bk-copy')audit('export','Скопирована резервная копия всех данных'),copy(JSON.stringify({app:'qoldau-crm',v:1,at:Date.now(),data:Object.fromEntries(COLS.map(k=>[k,vals(k)]))}),'Копия скопирована — вставьте в текстовый файл и сохраните');
  else if(act==='bk-restore'){let o;try{o=JSON.parse($('#bkin').value)}catch(x){toast('Это не похоже на резервную копию');return}const data=o&&o.data;if(!data||typeof data!=='object'){toast('Это не похоже на резервную копию');return}let n=0;for(const k of COLS)for(const r of Array.isArray(data[k])?data[k]:[])if(r&&typeof r.id==='string'&&/^[\w-]{1,64}$/.test(r.id)){put(k,r,true);n++}$('#bkin').value='';setupDirty=false;draft=null;render();toast('Восстановлено записей: '+n)}
  else if(act==='it-budget'){const d=S.deals.get(dr.id);if(!d)return;const tot=calc(d).total;log('deals/'+d.id,`Бюджет: ${money(d.amount)} → ${money(tot)}`);put('deals',{...d,amount:tot});const fa=$('#f-amount');if(fa)fa.value=tot;dr.base=S.deals.get(d.id)}
  else if(act==='b-stage'){const s=$('#bst').value;[...sel].forEach(i=>moveDeal(i,s,true));toast('Этап изменён: '+sel.size);sel.clear();render()}
  else if(act==='b-mgr'){const m=$('#bmg').value.trim();[...sel].forEach(i=>{const d=S.deals.get(i);if(d&&(d.manager||'')!==m){log('deals/'+i,`Ответственный: ${d.manager||'—'} → ${m||'—'}`);put('deals',{...d,manager:m},true)}});toast('Ответственный назначен');sel.clear();render()}
  else if(act==='b-del'){const ids=[...sel];sel.clear();delMany('deals',ids)}
  else if(act==='b-clr'){sel.clear();render()}
  else if(act==='imp'){$('#imp').showModal();$('#impt').focus()}
  else if((act==='csv'||act==='csv-deals')&&!can('export'))toast('Экспорт доступен руководителю и администратору');
  else if(act==='csv')audit('export','Экспорт контактов в CSV'),copy([['Имя','Должность','Компания','Телефон','Email','Статус','Источник','Ответственный','Теги','Заметка',...cfs('clients').map(f=>f.name)],...vals('clients').map(c=>[c.name,c.position,cCompany(c),c.phone,c.email,CST[c.status]||'',c.source?SRC[c.source]||'':'',c.manager,c.tags,c.note,...cfs('clients').map(f=>c['cf_'+f.id])])].map(r=>r.map(csvCell).join(';')).join('\n'),'CSV скопирован — вставьте в Excel или Google Таблицы');
  else if(act==='csv-deals'){audit('export','Экспорт сделок в CSV');const P=cp();copy([['Сделка','Бюджет','Воронка','Этап','Контакт','Компания','Ответственный','Источник','Причина отказа','Теги','Создана',...cfs('deals').map(f=>f.name)],...vals('deals').filter(d=>pipeOf(d)===P).map(d=>[d.title,d.amount,pName(pipeOf(d)),stObj(stOf(d),P).name,cname(d.client),coName(d.companyId),d.manager,d.source?SRC[d.source]||'':'',d.lossReason,d.tags,d.created?fstamp(d.created):'',...cfs('deals').map(f=>d['cf_'+f.id])])].map(r=>r.map(csvCell).join(';')).join('\n'),'CSV сделок скопирован')}
  else if(act&&/^(st|pp|cf|fs|tp|pl)-/.test(act))setupAct(act,b);
});
document.addEventListener('change',e=>{
  const t=e.target;
  if(t.matches('[data-act=done]')){const k=S.tasks.get(t.dataset.id);if(!k)return;
    if(k.deal&&t.checked)log('deals/'+k.deal,`Задача выполнена: ${TT[k.type]||'Задача'} — ${k.text}`);
    if(t.checked&&k.repeat&&k.due&&!k.repeated){const nd=new Date(k.due+'T12:00:00');if(k.repeat==='day')nd.setDate(nd.getDate()+1);else if(k.repeat==='week')nd.setDate(nd.getDate()+7);else nd.setMonth(nd.getMonth()+1);put('tasks',{...k,id:uid(),due:ymd(nd),done:false,doneAt:null,result:'',repeated:false,created:Date.now()},true)}
    put('tasks',{...k,done:t.checked,doneAt:t.checked?Date.now():null,repeated:k.repeated||(t.checked&&!!k.repeat)})}
  else if(t.id==='fsrc'){fSrc=t.value;render()}
  else if(t.id==='ftag'){fTag=t.value;render()}
  else if(t.id==='fmin'){fMin=t.value;render()}
  else if(t.id==='ksort'){ksort=t.value;setPref('crm-ksort',ksort);render()}
  else if(t.dataset.sel){t.checked?sel.add(t.dataset.sel):sel.delete(t.dataset.sel);render()}
  else if(t.id==='selall'){if(t.checked)lastIds.forEach(i=>sel.add(i));else sel.clear();render()}
  else if(t.id==='pp'){curPipe=t.value;setPref('crm-pipe',curPipe);render()}
  else if(t.id==='per'){period=t.value;setPref('crm-period',period);render()}
  else if(t.id==='pf'||t.id==='pt'){if(t.id==='pf')pFrom=t.value;else pTo=t.value;render()}
  else if(t.id==='tf'){tf=t.value;setPref('crm-tf',tf);render()}
  else if(t.id==='pcat'){pcat=t.value;render()}
  else if(t.id==='cseg'){cseg=t.value;render()}
  else if(t.dataset.dt!==undefined&&can('settings')){const l=docTpls().map(x=>({...x}));const x=l[+t.dataset.dt];if(!x)return;x[t.dataset.k]=t.dataset.k==='name'?t.value.trim().slice(0,80):t.value.slice(0,20000);saveDocTpls(l,'Изменён шаблон документа: '+x.name);toast('Шаблон сохранён')}
  else if(t.id==='bdon'&&can('settings')){put('settings',{...extra(),id:'extra',bdOff:!t.checked},true);audit('settings',t.checked?'Включены задачи на дни рождения':'Выключены задачи на дни рождения');bdLast=0;if(t.checked)bdTasks()}
  else if(t.matches('[data-act=ck-tog]'))ckSet(l=>{if(l[+t.dataset.i])l[+t.dataset.i].done=t.checked;return l});
  else if(t.id==='fup'){if(dr&&t.files&&t.files.length)uploadFiles([...t.files],dr.col+'/'+dr.id);t.value=''}
  else if(t.dataset.tm!==undefined&&can('roles')){const l=team().list.map(x=>({...x}));const x=l[+t.dataset.tm];if(!x)return;if(x.uid===ME.id&&!ME.isOwner&&t.dataset.k==='role'&&t.value!=='admin'){toast('Нельзя снять права администратора с себя');render();return}x[t.dataset.k]=t.dataset.k==='role'&&!ROLES[t.value]?'manager':t.value.trim();saveTeam(l,null,`Сотрудник ${pname_(x.uid)}: ${t.dataset.k==='role'?'роль '+ROLES[x.role]:'имя в CRM '+x.mgr}`)}
  else if(t.id==='ownonly'&&can('roles'))saveTeam(team().list,t.checked,t.checked?'Менеджеры видят только свои записи':'Менеджеры видят все записи');
  else if(t.id==='audw'){audWho=t.value;render()}
  else if(t.id==='rp'){ruleDraft={pipe:t.value};const keep={};for(const i of ['rw','ra','rt','rv','rd','rm','rsrc','rty','rdue'])if($('#'+i))keep[i]=$('#'+i).value;render();for(const i in keep)if($('#'+i))$('#'+i).value=keep[i]}
  else if(t.matches('[data-act=rl-on]')&&can('rules')){const l=rulesList().map(r=>r.id===t.dataset.id?{...r,on:t.checked}:r);const r=l.find(x=>x.id===t.dataset.id);saveRules(l,(t.checked?'Включено':'Выключено')+' правило: '+(r?ruleText(r):''))}
  else if(t.id==='cur'){cur=t.value;setPref('crm-cur',cur)}
  else if(t.dataset.fk==='type'){readDraft();setupDirty=true;renderSetup()}
});
document.addEventListener('input',e=>{if(e.target.id==='waq'){waQ=e.target.value.trim();waPaint(false);return}
  if(e.target.id==='audq'){audQ=e.target.value.trim();const p=e.target.selectionStart;render();const n=$('#audq');if(n){n.focus();n.setSelectionRange(p,p)}return}
  if(e.target.id==='tms'){tmSearch(e.target.value);return}if(view==='setup'&&e.target.closest('#main'))setupDirty=true});
document.addEventListener('keydown',e=>{if(e.target.id==='ckn'&&e.key==='Enter'){e.preventDefault();$('[data-act=ck-add]').click();return}if(e.target.id==='wat'&&e.key==='Enter'&&(e.ctrlKey||e.metaKey)){e.preventDefault();$('[data-act=wa-send]')&&$('[data-act=wa-send]').click()}if(e.target.id==='wnp'&&e.key==='Enter'){e.preventDefault();$('[data-act=wa-new-go]').click()}});
const main=$('#main');
main.addEventListener('dragstart',e=>{const w=e.target.closest('[data-tid]');if(w){e.dataTransfer.setData('text/plain','task:'+w.dataset.tid);e.dataTransfer.effectAllowed='move';return}const c=e.target.closest('.card');if(c){e.dataTransfer.setData('text/plain',c.dataset.id);e.dataTransfer.effectAllowed='move'}});
main.addEventListener('dragover',e=>{const dy=e.target.closest('[data-day]');if(dy){e.preventDefault();for(const x of main.querySelectorAll('.over'))if(x!==dy)x.classList.remove('over');dy.classList.add('over');return}});
main.addEventListener('drop',e=>{const dy=e.target.closest('[data-day]');if(!dy)return;e.preventDefault();e.stopImmediatePropagation();dy.classList.remove('over');const v=e.dataTransfer.getData('text/plain');if(!v.startsWith('task:'))return;const t=S.tasks.get(v.slice(5));if(!t||t.due===dy.dataset.day)return;if(t.deal)log('deals/'+t.deal,`Задача «${t.text}» перенесена на ${fdate(dy.dataset.day)}`);put('tasks',{...t,due:dy.dataset.day})});
main.addEventListener('dragover',e=>{const c=e.target.closest('.col');if(c){e.preventDefault();for(const x of main.querySelectorAll('.over'))if(x!==c)x.classList.remove('over');c.classList.add('over')}});
main.addEventListener('dragleave',e=>{const c=e.target.closest('.col');if(c&&!c.contains(e.relatedTarget))c.classList.remove('over')});
main.addEventListener('drop',e=>{const c=e.target.closest('.col');if(!c)return;e.preventDefault();c.classList.remove('over');moveDeal(e.dataTransfer.getData('text/plain'),c.dataset.stage)});
$('#q').addEventListener('input',e=>{q=e.target.value.trim().toLowerCase();render()});
$('#mf').addEventListener('change',e=>{mf=e.target.value;render()});

/* ---- пример данных (только по кнопке) ---- */
function sample(){
  const now=Date.now(),D=864e5;
  const pr=[['Стеллаж складской 2 м','ST-200',60000,'шт.','Стеллажи',52000,38000,120,20],['Монтаж оборудования','SRV-01',15000,'час','Услуги',0,6000,'',0],['Кассовый терминал','POS-10',140000,'шт.','Оборудование',125000,98000,4,5]].map(([name,sku,price,unit,category,price2,cost,stock,minStock])=>({id:uid(),name,sku,price,unit,category,price2,cost,stock,minStock,created:now}));
  pr.forEach(x=>put('products',x,true));
  const co=[['ТОО «Дала Логистик»','180540012345','+7 727 555-10-20','dala.example.kz','Дмитрий'],['ИП «Береке Маркет»','900101300123','+7 717 555-30-40','','Айгерим']].map(([name,bin,phone,site,manager])=>({id:uid(),name,bin,phone,site,manager,created:now}));
  co.forEach(x=>put('companies',x,true));
  const cl=[['Айбек Нурланов','Директор',0,'+7 701 555-12-34','aibek@example.kz','client','ref','Дмитрий'],['Сауле Ахметова','Закупщик',0,'+7 702 555-45-67','saule@example.kz','client','site','Дмитрий'],['Ерлан Касымов','Владелец',1,'+7 705 555-78-90','','lead','wa','Айгерим'],['Мария Ким','Маркетолог','','+7 707 555-11-22','maria@example.kz','lead','ig','Айгерим']].map(([name,position,ci,phone,email,status,source,manager])=>({id:uid(),name,position,companyId:ci===''?'':co[ci].id,phone,email,status,source,manager,created:now}));
  cl.forEach(x=>put('clients',x,true));
  const ds=[['Поставка стеллажей',0,2400000,'talk',5,'ref','опт',[[0,40]]],['Годовое обслуживание',0,850000,'won',20,'ref','VIP',[]],['Оборудование для склада',1,1600000,'offer',9,'site','',[]],['Кассовые терминалы',2,420000,'inbox',1,'wa','',[[2,3]]],['Рекламная кампания',3,300000,'new',2,'ig','',[]],['Доставка по городу',2,180000,'lost',12,'wa','',[]]].map(([title,ci,amount,stage,ago,source,tg,its])=>{const c=cl[ci];return {id:uid(),title,client:c.id,companyId:c.companyId,manager:c.manager,amount,stage,source,tags:tg,items:its.map(([pi,qty])=>({pid:pr[pi].id,name:pr[pi].name,qty,price:pr[pi].price})),created:now-ago*D,stageAt:now-ago*D,...(stage==='won'?{closedAt:now-2*D}:{}),...(stage==='lost'?{lossReason:'Дорого',lostAt:2,closedAt:now-D}:{})}});
  ds.forEach(x=>{put('deals',x,true);log('deals/'+x.id,'Сделка создана')});
  put('notes',{id:uid(),ref:'deals/'+ds[0].id,type:'call',text:'Обсудили объём: 40 стеллажей, ждут смету до пятницы.',at:now-D},true);
  [['Отправить смету',0,'mail',1],['Перезвонить по условиям оплаты',2,'call',-1],['Демонстрация терминала',3,'meet',3],['Уточнить бюджет',4,'call',0]].forEach(([text,di,type,d])=>{const x=ds[di];put('tasks',{id:uid(),text,type,deal:x.id,client:x.client,manager:x.manager,due:addDays(d),done:false,created:now},true)});
  render();
}

/* ---- маршруты и запуск ---- */
function tryOpen(){if(!pendingOpen||!S.deals.has(pendingOpen))return;const id=pendingOpen;pendingOpen=null;openDr('deals',id)}
function go(){let h=location.hash.slice(1);if(/^d-[\w-]{1,64}$/.test(h)){pendingOpen=h.slice(2);h='deals';try{history.replaceState(null,'','#deals')}catch(e){}}view=VIEWS[h]&&viewOk(h)?h:'desk';setTimeout(tryOpen);if(view!=='setup'){setupDirty=false;draft=null}sel.clear();render()}
addEventListener('hashchange',go);
const timer=setTimeout(()=>{if(mode==='db'&&loaded.size<COLS.length)st('База отвечает медленно — данные появятся, как только загрузятся')},10000);
st('Подключение к базе…');go();if(lang==='kk')setLang('kk');
(async()=>{
  let d=null;try{d=await (window.claude&&window.claude.use?window.claude.use('db'):null)}catch(e){}
  if(d){db=d;mode='db';COLS.forEach(sub)}
  else{mode='local';clearTimeout(timer);loadLocal();st('Локальный режим: данные хранятся только в этом браузере');$('#ft').textContent='Общая база недоступна, поэтому данные сохраняются только в этом браузере.';render()}
  const useC=n=>window.claude&&window.claude.use?window.claude.use(n).catch(()=>null):Promise.resolve(null);
  [mcp,usr,assetsNs,dlNs]=await Promise.all([useC('mcp'),useC('user'),useC('assets'),useC('downloads')]);
  if(usr){try{const m=await usr.me();ME={id:m.id,isOwner:!!m.isOwner,canEdit:!!m.canEdit,crmRole:m.crmRole,mgr:m.mgr||''};if(m.id&&m.name)NAMES[m.id]=m.name}catch(e){}}
  if(mode==='db'){try{subQ('audit',db.collection('audit').orderBy('day','desc').limit(60));subQ('trash',db.collection('trash').orderBy('at','desc').limit(300))}catch(e){}}
  go();if(dr&&!dr.isNew)renderSide(); // go(), а не render(): раздел из адреса (например, #admin) доступен только после того, как известна роль
  if(mcp)waStart();else{waState='off';if(view==='chats')waPaint(false)}
})();
}
