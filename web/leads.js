'use strict';
// «Лиды» (Илияр, 19.12.2026, вид одобрен по снимкам): новые клиенты из рекламы ждут раздачи, руководитель отдаёт их
// продажникам своего отдела, ниже — розданные лиды по статусам. Директор и администратор видят все отделы (salesleads.go).

NAV_ICON.leads = 'M3 12h5l2 3h4l2-3h5M5 5h14l2 7v7H3v-7z';
const SL_COLOR = { new: '#4d8dff', work: '#d7f56a', touch: '#7af0c0', noans: '#ff8f8f', school: '#8fc4ff', master: '#d98cff', push: '#ffe14d', decide: '#ffb84d', won: '#34c77b', lost: '#b9bec6' };
const SL_MODES = [['hand', 'Вручную'], ['mix', 'Вручную + сама через 10 минут'], ['auto', 'Автоматически']];
const slF = () => S.leadsF && S.leadsF.uid === S.me.id ? S.leadsF : (S.leadsMine = false, S.leadsF = { uid: S.me.id, dept: 0, sel: new Set(), pick: {}, bulk: 0, st: '', seller: 0, q: '', rows: [], total: 0, d: null });
const slDot = k => `<i class="sl-dot" style="background:${SL_COLOR[k] || 'var(--mut)'}"></i>`;
const slName = l => l.name || 'Без имени';
const slStName = k => ((slF().d.statuses.find(x => x.key === k) || {}).name || '');
const slDate = s => new Date(String(s || '').replace(' ', 'T'));
const slLive = s => `<i class="sl-dot s" style="background:${({ green: 'var(--ok)', yellow: 'var(--warn)', red: 'var(--bad)' })[s.live.color] || 'var(--mut)'}"></i>${esc(s.live.color === 'green' ? 'на работе' : s.live.text || 'не на работе')}`;
const slSellersOf = dept => slF().d.sellers.filter(s => s.dept_id === dept && !s.gone);
const slOpts = (dept, cur, none) => `<option value="0">${none}</option>` + slSellersOf(dept).filter(s => s.sells || s.id === cur).map(s => `<option value="${s.id}" ${cur === s.id ? 'selected' : ''}>${esc(s.name)}${s.head ? ' (руководитель)' : s.live.color === 'green' ? '' : ' — не на работе'}</option>`).join('');

async function viewLeads() {
  const F = slF();
  F.d = await api('GET', '/api/leads' + (F.dept ? '?dept=' + F.dept : ''));
  if (S.view !== 'leads') return;
  if (F.dept && !F.d.depts.some(x => x.id === F.dept)) { F.dept = 0; return viewLeads(); }
  await slLoad();
  if (S.view !== 'leads') return;
  slDraw();
}

async function slLoad(more) {
  const F = slF(), p = new URLSearchParams({ dept: F.dept, seller: F.seller, status: F.st, q: F.q, offset: more ? F.rows.length : 0 });
  const r = await api('GET', '/api/leads/list?' + p);
  F.rows = more ? F.rows.concat(r.rows) : r.rows; F.total = r.total;
}

// сколько лид ждёт и когда программа отдаст его сама
function slWaitHTML(l) {
  const F = slF(), nowT = slDate(F.d.now), min = Math.max(0, Math.floor((nowT - slDate(l.created_at)) / 60000));
  const same = l.created_at.slice(0, 10) === F.d.now.slice(0, 10);
  const top = same ? (min < 1 ? 'только что' : `ждёт ${hmin(min)}`) : `ждёт с ${fdt(l.created_at)}`;
  const mode = (F.d.depts.find(x => x.id === l.dept_id) || {}).mode;
  let sub = '', hot = false;
  if (mode !== 'hand') {
    if (!l.auto_at) sub = `сама — с ${S.meta.work.start}`;
    else {
      const left = Math.ceil((slDate(l.auto_at) - nowT) / 60000);
      const at = slSellersOf(l.dept_id).some(s => s.sells && s.live.color === 'green');
      sub = left > 0 ? `сама отдаст через ${left} мин` : at ? 'сейчас отдаст сама' : 'никого нет на работе';
      hot = left < 3;
    }
  }
  return `<div>${top}</div>${sub ? `<div class="sl-sub ${hot ? 'hot' : ''}">${sub}</div>` : ''}`;
}

function slDraw() {
  const F = slF(), d = F.d, many = d.depts.length > 1;
  if (!d.depts.length) {
    $('#main').innerHTML = `<h1>Лиды</h1><div class="panel"><p style="margin:0">${d.all ? 'Отделов продаж пока нет.' : 'Тебе не поставлен отдел продаж. Попроси директора: «CRM» → «Лиды» → твой отдел → «Название и состав».'}</p>${d.all ? '<button class="btn p" id="slDeptNew" style="margin-top:12px">+ Добавить отдел</button>' : ''}</div>`;
    if ($('#slDeptNew')) $('#slDeptNew').onclick = () => slDeptForm(null);
    return;
  }
  const dept = F.dept || (many ? 0 : d.depts[0].id), D = d.depts.find(x => x.id === dept);
  if (!dept && d.all) return slOverview();
  const ids = new Set(d.wait.map(l => l.id)); for (const id of F.sel) if (!ids.has(id)) F.sel.delete(id);
  const picked = d.wait.filter(l => F.sel.has(l.id)), pd = [...new Set(picked.map(l => l.dept_id))];
  const nWait = d.depts.filter(x => !dept || x.id === dept).reduce((a, x) => a + x.wait, 0);
  const nm = id => (d.depts.find(x => x.id === id) || {}).name || '';
  const me = d.sellers.find(s => s.id === S.me.id), mine = me ? Object.values(me.counts).reduce((a, n) => a + n, 0) : 0; // руководитель взял лиды себе
  const sellers = d.sellers.filter(s => !dept || s.dept_id === dept);
  const cnt = k => sellers.filter(s => !F.seller || s.id === F.seller).reduce((a, s) => a + (s.counts[k] || 0), 0);
  const total = d.statuses.reduce((a, s) => a + cnt(s.key), 0);
  const row = l => `<div class="sl-row ${F.sel.has(l.id) ? 'sel' : ''}">
      <input type="checkbox" class="sl-cb" data-slsel="${l.id}" ${F.sel.has(l.id) ? 'checked' : ''} aria-label="Выбрать">
      <button type="button" class="sl-who" data-slopen="${l.id}"><span><b>${esc(slName(l))}</b><span class="sl-ph">${esc(l.phone)}</span></span><span class="sl-say">${esc(l.text || 'Текста нет')}</span></button>
      <div class="sl-wait">${slWaitHTML(l)}${many && !dept ? `<div class="sl-sub">${esc(nm(l.dept_id))}</div>` : ''}</div>
      <select data-slpick="${l.id}" aria-label="Кому отдать">${slOpts(l.dept_id, F.pick[l.id] || 0, 'Кому отдать')}</select>
      <button class="btn sm ${F.pick[l.id] ? 'p' : ''}" data-slgive="${l.id}">Отдать</button></div>`;
  $('#main').innerHTML = `<div class="bar"${d.all ? ' style="justify-content:flex-start;gap:12px 28px"' : ''}><div><h1>Новые лиды</h1><p class="sub">${nWait ? `${nWait} ${plural(nWait, 'ждёт', 'ждут', 'ждут')} раздачи` : 'Все лиды розданы'}${D ? ' · ' + esc(D.name) : ''}${D && D.head && d.all ? ' · руководитель: ' + esc(D.head) : ''}</p></div>
      <div class="row">${mine || S.me.rop_sells ? `<button class="btn" id="slMine">Мои лиды · ${mine}${me && me.counts.new ? ` <span class="cnt">${me.counts.new}</span>` : ''}</button>` : ''}${D && d.all ? '<button class="btn" id="slDeptEdit">Название и состав</button>' : ''}<button class="btn p" id="slAdd">+ Добавить лид</button></div></div>
    ${many ? slDeptTabs(dept) : ''}
    ${D ? `<div class="sl-mode"><span class="sub">Раздача</span><div class="sl-seg" role="group" aria-label="Раздача лидов">${SL_MODES.map(([k, t]) => `<button data-slmode="${k}" class="${D.mode === k ? 'on' : ''}" aria-pressed="${D.mode === k}">${t}</button>`).join('')}</div></div>` : ''}
    <div class="sl-g"><div class="sl-box">
      ${d.wait.length ? `<div class="sl-bulk">${picked.length ? `<b>Выбрано ${picked.length}</b>${pd.length === 1 ? `<select id="slBulk" aria-label="Кому отдать выбранные">${slOpts(pd[0], F.bulk, 'Кому отдать')}</select><button class="btn p sm" id="slBulkGo">Отдать ${picked.length} ${plural(picked.length, 'лид', 'лида', 'лидов')}</button>` : '<span class="sub">Отметь лиды одного отдела</span>'}` : dept ? `<label class="row sub" style="gap:8px"><input type="checkbox" class="sl-cb" id="slAll"> Выбрать все</label><span class="sub">или отдай по одному</span>` : '<span class="sub">Отметь несколько лидов одного отдела или отдай по одному</span>'}</div>${d.wait.map(row).join('')}`
      : '<p class="sub sl-empty">Новых лидов нет. Когда клиент напишет, он появится здесь.</p>'}</div>
      <div class="panel sl-team"><h3>${dept ? 'Продажники отдела' : 'Продажники'}</h3>${sellers.filter(s => s.sells || s.counts && Object.keys(s.counts).length).map(s => `<div class="sl-p"><span class="av" data-uid="${s.id}">${esc(initials(s.name))}</span><div><b>${esc(s.name)}</b>${s.head ? ' <span class="tag">руководитель</span>' : ''}<span class="sl-sub">${slLive(s)}</span>${idleTag(s.idle)}</div><div class="n">в работе <b>${s.counts.work || 0}</b><span class="sl-sub">новых ${s.counts.new || 0}</span></div></div>`).join('') || '<p class="sub">В отделе пока нет продажников. Их ставит директор: «Лиды» → отдел → «Название и состав».</p>'}</div></div>
    <div class="bar" style="margin-top:18px"><h2 style="margin:0">Розданные лиды</h2><div class="row"><select id="slSeller" style="width:230px" aria-label="Продажник"><option value="0">Все продажники</option>${sellers.map(s => `<option value="${s.id}" ${F.seller === s.id ? 'selected' : ''}>${esc(s.name)}${s.gone ? ' (не в отделе)' : ''}</option>`).join('')}</select>
      <input type="search" id="slQ" value="${esc(F.q)}" placeholder="Имя или телефон" style="width:200px" aria-label="Найти лид"></div></div>
    <div class="filters" style="margin-bottom:10px"><button data-slst="" class="${F.st ? '' : 'on'}">Все · ${total}</button>${d.statuses.map(s => `<button data-slst="${s.key}" class="${F.st === s.key ? 'on' : ''}">${slDot(s.key)}${esc(s.name)} · ${cnt(s.key)}</button>`).join('')}</div>
    <div id="slRows"></div>`;
  slRows();
  slBind(dept);
}

const slDeptTabs = cur => `<div class="filters" style="margin-bottom:12px">${[{ id: 0, name: 'Все отделы', wait: slF().d.depts.reduce((a, x) => a + x.wait, 0) }, ...slF().d.depts].map(x => `<button data-sldept="${x.id}" class="${cur === x.id ? 'on' : ''}">${esc(x.name)}${x.wait ? ` · ${x.wait}` : ''}</button>`).join('')}</div>`;

// директор, «Все отделы»: у какого продажника сколько клиентов в каждом статусе. Число нажимается — открываются эти клиенты
function slOverview() {
  const F = slF(), d = F.d, wait = d.depts.reduce((a, x) => a + x.wait, 0), team = d.sellers.filter(s => !s.gone && s.sells).length;
  const free = d.people.filter(p => !p.dept_id);
  const cell = (D, s, k, v) => `<td class="n">${v ? `<button class="sl-num" data-slgo="${D}|${s}|${k}">${v}</button>` : '<span class="sub">0</span>'}</td>`;
  $('#main').innerHTML = `<div class="bar" style="justify-content:flex-start;gap:12px 28px"><div><h1>Лиды</h1><p class="sub">${d.depts.length} ${plural(d.depts.length, 'отдел', 'отдела', 'отделов')} · ${team} ${plural(team, 'продажник', 'продажника', 'продажников')} · ${wait ? `${wait} ${plural(wait, 'лид ждёт', 'лида ждут', 'лидов ждут')} раздачи` : 'все лиды розданы'}</p></div>
      <div class="row"><button class="btn" id="slAdd">+ Добавить лид</button><button class="btn p" id="slDeptNew">+ Добавить отдел</button></div></div>
    ${slDeptTabs(0)}
    ${free.length ? `<div class="banner warn"><b>Без отдела: ${free.map(p => esc(p.name) + (p.head ? ' (руководитель)' : '')).join(', ')}.</b> Лиды им не раздаются${free.some(p => p.head) ? ', а руководитель без отдела лидов не видит' : ''}. Открой «Название и состав» нужного отдела и отметь их.</div>` : ''}
    ${d.depts.map(D => {
    const list = d.sellers.filter(s => s.dept_id === D.id && (s.sells || Object.keys(s.counts).length)), sum = k => list.reduce((a, s) => a + (s.counts[k] || 0), 0);
    return `<div class="sl-box sl-dp"><div class="sl-dh"><h2>${esc(D.name)}</h2><span class="sub">${D.head ? 'Руководитель: ' + esc(D.head) : ''}</span>${D.head ? '' : '<span class="tag bad">нет руководителя</span>'}${D.wait ? `<button class="tag warn sl-wt" data-slgo="${D.id}|0|">ждут раздачи: ${D.wait}</button>` : '<span class="tag ok">все розданы</span>'}<span class="row" style="margin-left:auto"><button class="btn sm" data-slcalls="${D.id}">Разговоры</button><button class="btn sm" data-sled="${D.id}">Название и состав</button><button class="btn sm bad" data-sldl="${D.id}">Удалить</button></span></div>
      ${list.length ? `<div style="overflow-x:auto"><table class="sl-tb"><tr><th>Продажник</th>${d.statuses.map(s => `<th class="n">${slDot(s.key)}<br>${esc(s.name)}</th>`).join('')}</tr>
      ${list.map(s => `<tr><td><b>${esc(s.name)}</b>${s.head ? ' <span class="tag">руководитель</span>' : ''}<span class="sl-sub">${slLive(s)}</span>${idleTag(s.idle)}</td>${d.statuses.map(k => cell(D.id, s.id, k.key, s.counts[k.key])).join('')}</tr>`).join('')}
      ${list.length > 1 ? `<tr class="sum"><td>Всего</td>${d.statuses.map(k => cell(D.id, 0, k.key, sum(k.key))).join('')}</tr>` : ''}</table></div>` : '<p class="sub sl-empty">В отделе пока нет продажников. Нажми «Название и состав» и отметь их.</p>'}</div>`;
  }).join('')}`;
  $('#slAdd').onclick = () => slForm(null, 0);
  $('#slDeptNew').onclick = () => slDeptForm(null);
  $$('[data-sled]').forEach(b => b.onclick = () => slDeptForm(d.depts.find(x => x.id === +b.dataset.sled)));
  $$('[data-sldl]').forEach(b => b.onclick = run(() => slDeptDel(d.depts.find(x => x.id === +b.dataset.sldl))));
  $$('[data-slcalls]').forEach(b => b.onclick = () => { Object.assign(clF(), { dept: +b.dataset.slcalls, seller: 0, open: 0 }); S.view = 'calls'; render(); });
  $$('[data-sldept]').forEach(b => b.onclick = run(() => { F.dept = +b.dataset.sldept; F.seller = 0; F.st = ''; return viewLeads(); }));
  $$('[data-slgo]').forEach(b => b.onclick = run(async () => {
    const [D, s, k] = b.dataset.slgo.split('|');
    Object.assign(F, { dept: +D, seller: +s, st: k, q: '' }); await viewLeads();
    if (k && $('#slRows')) $('#slRows').previousElementSibling.scrollIntoView({ block: 'center' }); else scrollTo(0, 0);
  }));
}

// новый отдел или состав прежнего: отметить, кто в нём. Человек бывает только в одном отделе
function slDeptForm(D) {
  const d = slF().d, nm = id => (d.depts.find(x => x.id === id) || {}).name || '';
  const line = p => `<label class="chk"><input type="checkbox" value="${p.id}" ${D && p.dept_id === D.id ? 'checked' : ''}><span>${esc(p.name)}${p.dept_id && !(D && p.dept_id === D.id) ? ` <span class="sub">сейчас: ${esc(nm(p.dept_id))}</span>` : p.dept_id ? '' : ' <span class="sub">без отдела</span>'}</span></label>`;
  const part = (t, l) => `<h3 style="margin:14px 0 2px">${t}</h3>${l.map(line).join('') || '<p class="sub">Никого нет. Сотрудника добавь в «Сотрудниках».</p>'}`;
  modal(`<h2>${D ? 'Отдел продаж' : 'Новый отдел продаж'}</h2><form id="slDf"><label class="f">Название<input name="name" required maxlength="200" value="${esc(D ? D.name : '')}" placeholder="Например: Отдел продаж 3"></label>
      <div style="max-height:46vh;overflow-y:auto">${part('Руководитель', d.people.filter(p => p.head))}${part('Продажники', d.people.filter(p => !p.head))}</div>
      <p class="sub" style="margin-top:10px">Отдел один и тот же для лидов, зарплаты и плана продаж: руководитель получает процент с продаж своего отдела. Клиенты переходят в новый отдел вместе с продажником.</p>
      <div class="row" style="margin-top:12px"><button class="btn p">${D ? 'Сохранить' : 'Добавить отдел'}</button><button type="button" class="btn" data-close>Отмена</button>${D ? '<button type="button" class="btn bad" id="slDfDel" style="margin-left:auto">Удалить отдел</button>' : ''}</div></form>`, (el, close) => {
    const f = $('#slDf', el); f.name.focus();
    if (D) $('#slDfDel', el).onclick = run(async () => { close(); await slDeptDel(D); });
    f.onsubmit = run(async e => {
      e.preventDefault();
      const people = $$('input[type=checkbox]:checked', f).map(x => +x.value);
      await api('POST', '/api/leads/dept', { id: D ? D.id : 0, name: f.name.value, people });
      close(); toast(D ? 'Сохранено' : 'Отдел добавлен'); viewLeads();
    });
  });
}

// удалить отдел: сначала показываем, что в нём есть и куда это перейдёт
async function slDeptDel(D) {
  const x = await api('GET', '/api/leads/dept/' + D.id), rest = slF().d.depts.filter(o => o.id !== D.id);
  const has = [x.people ? `${x.people} ${plural(x.people, 'продажник', 'продажника', 'продажников')}` : '', x.leads ? `${x.leads} ${plural(x.leads, 'клиент', 'клиента', 'клиентов')}` : ''].filter(Boolean).join(' и ');
  const stop = x.leads && !rest.length;
  modal(`<h2>Удалить «${esc(D.name)}»?</h2><form id="slDd">
      ${stop ? `<p>В отделе ${has}, а перенести их некуда: это единственный отдел. Сначала добавь другой.</p>` : has ? `<label class="f">В отделе ${has}. Куда их перенести<select name="to" required><option value="">Выбери отдел</option>${rest.map(o => `<option value="${o.id}">${esc(o.name)}</option>`).join('')}${x.leads ? '' : '<option value="0">Оставить без отдела</option>'}</select></label>` : '<p>В отделе никого нет.</p>'}
      ${x.others ? `<p class="sub">В этом отделе есть ещё ${x.others} ${plural(x.others, 'сотрудник', 'сотрудника', 'сотрудников')} не из продаж. Они и сам отдел останутся в «Зарплате», а из CRM отдел пропадёт.</p>` : x.deals ? `<p class="sub">По отделу есть ${x.deals} ${plural(x.deals, 'договор', 'договора', 'договоров')}. Они не удалятся, а перейдут в «Продажи» → «Архив», вместе с долгами по ним.</p>` : ''}
      <div class="row" style="margin-top:14px">${stop ? '' : '<button class="btn bad">Удалить отдел</button>'}<button type="button" class="btn" data-close>${stop ? 'Закрыть' : 'Отмена'}</button></div></form>`, (el, close) => {
    const f = $('#slDd', el);
    f.onsubmit = run(async e => {
      e.preventDefault();
      await api('POST', `/api/leads/dept/${D.id}/delete`, { to: f.to ? +f.to.value : 0 });
      slF().dept = 0; close(); toast('Отдел удалён'); viewLeads();
    });
  });
}

function slRows() {
  const F = slF(), el = $('#slRows'); if (!el) return;
  el.innerHTML = F.rows.length ? `<div class="tablewrap"><table><tr><th>Клиент</th><th>Продажник</th><th>Статус</th><th>Отдан</th></tr>${F.rows.map(l => `<tr class="click" data-slopen="${l.id}" tabindex="0"><td><b>${esc(slName(l))}</b><br><span class="sub">${esc(l.phone)}</span></td><td>${esc(l.seller)}</td><td><span class="sl-st">${slDot(l.status)}${esc(slStName(l.status))}</span></td><td class="sub">${fdt(l.given_at)}</td></tr>`).join('')}</table></div>
    ${F.rows.length < F.total ? `<div style="text-align:center;margin-top:10px"><button class="btn" id="slMore">Показать ещё (${F.total - F.rows.length})</button></div>` : ''}` : `<p class="sub">${F.q || F.st || F.seller ? 'Ничего не нашлось' : 'Розданных лидов пока нет'}</p>`;
  if ($('#slMore')) $('#slMore').onclick = run(async () => { await slLoad(true); slRows(); });
  $$('[data-slopen]', el).forEach(b => { b.onclick = run(() => slOpen(+b.dataset.slopen)); b.onkeydown = e => { if (e.key === 'Enter') b.click(); }; });
}

async function slGive(items, seller) {
  if (!seller) throw new Error('Выбери, кому отдать');
  const r = await api('POST', '/api/leads/give', { items, seller });
  const who = (slF().d.sellers.find(s => s.id === seller) || {}).name || '';
  if (r.done) toast(`${r.done === 1 ? 'Лид отдан' : `Отдано ${r.done} ${plural(r.done, 'лид', 'лида', 'лидов')}`}: ${who}`);
  if (r.late) toast(r.late === 1 ? 'Этот лид уже отдали другому продажнику' : `Уже отданы другим: ${r.late}`, true);
  items.forEach(x => { slF().sel.delete(x.id); delete slF().pick[x.id]; });
  tkPoll(true);
}

function slBind(dept) {
  const F = slF(), again = run(viewLeads);
  if ($('#slMine')) $('#slMine').onclick = () => { S.leadsMine = true; render(); };
  $('#slAdd').onclick = () => slForm(null, dept);
  if ($('#slDeptEdit')) $('#slDeptEdit').onclick = () => slDeptForm(F.d.depts.find(x => x.id === dept));
  $$('[data-sldept]').forEach(b => b.onclick = () => { F.dept = +b.dataset.sldept; F.seller = 0; F.sel.clear(); again(); });
  $$('[data-slmode]').forEach(b => b.onclick = run(async () => {
    if (b.classList.contains('on')) return;
    await api('POST', '/api/leads/mode', { dept_id: dept, mode: b.dataset.slmode });
    toast('Раздача: ' + b.textContent); viewLeads();
  }));
  $$('[data-slsel]').forEach(b => b.onchange = () => { const id = +b.dataset.slsel; b.checked ? F.sel.add(id) : F.sel.delete(id); slDraw(); });
  if ($('#slAll')) $('#slAll').onchange = () => { F.d.wait.forEach(l => F.sel.add(l.id)); slDraw(); };
  if ($('#slBulk')) $('#slBulk').onchange = e => { F.bulk = +e.target.value; };
  if ($('#slBulkGo')) $('#slBulkGo').onclick = run(async () => { await slGive(F.d.wait.filter(l => F.sel.has(l.id)).map(l => ({ id: l.id, from: 0 })), F.bulk); F.bulk = 0; viewLeads(); });
  $$('[data-slpick]').forEach(b => b.onchange = () => { F.pick[+b.dataset.slpick] = +b.value; const g = $(`[data-slgive="${b.dataset.slpick}"]`); if (g) g.classList.toggle('p', +b.value > 0); });
  $$('[data-slgive]').forEach(b => b.onclick = run(async () => { const id = +b.dataset.slgive; await slGive([{ id, from: 0 }], F.pick[id] || 0); viewLeads(); }));
  $$('.sl-who').forEach(b => b.onclick = run(() => slOpen(+b.dataset.slopen)));
  $$('[data-slst]').forEach(b => b.onclick = run(async () => { F.st = b.dataset.slst; await slLoad(); slDraw(); }));
  $('#slSeller').onchange = run(async e => { F.seller = +e.target.value; await slLoad(); slDraw(); });
  let t = 0;
  $('#slQ').oninput = e => { F.q = e.target.value; clearTimeout(t); t = setTimeout(run(async () => { await slLoad(); slRows(); }), 300); };
}

// карточка лида: статус, продажник, что написал и вся история
async function slOpen(id) {
  const { lead: l, log } = await api('GET', '/api/leads/' + id), F = slF();
  modal(`<h2 style="margin-bottom:2px">${esc(slName(l))}</h2><p class="sub">${esc(l.phone)}${l.source ? ' · ' + esc(l.source) : ''} · пришёл ${fdt(l.created_at)}</p>
    ${l.text ? `<div class="panel" style="white-space:pre-wrap;margin:8px 0 12px">${esc(l.text)}</div>` : ''}
    <div class="grid2"><label class="f">Продажник<select id="slTo">${slOpts(l.dept_id, l.seller_id, l.seller_id ? 'Не выбран' : 'Ждёт раздачи')}${l.seller_id && !slSellersOf(l.dept_id).some(s => s.id === l.seller_id) ? `<option value="${l.seller_id}" selected>${esc(l.seller)} (не в отделе)</option>` : ''}</select></label>
      ${l.seller_id ? `<label class="f">Статус<select id="slSt">${F.d.statuses.filter(s => s.key !== 'new' || l.status === 'new').map(s => `<option value="${s.key}" ${s.key === l.status ? 'selected' : ''}>${esc(s.name)}</option>`).join('')}</select></label>` : ''}</div>
    <h3 style="margin:14px 0 4px">Что было</h3><div class="sl-log">${log.map(x => `<div><span class="sub">${fdt(x.at)}</span><span>${esc(x.what)}${x.by ? ` <span class="sub">· ${esc(x.by)}</span>` : ''}</span></div>`).join('')}</div>
    <div class="row" style="margin-top:14px"><button class="btn p" id="slSave">Сохранить</button><button class="btn" id="slEdit">Изменить данные</button>${!l.seller_id || F.d.all ? '<button class="btn bad" id="slDel">Удалить</button>' : ''}<button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    $('#slSave', el).onclick = run(async () => {
      const to = +$('#slTo', el).value, st = $('#slSt', el) ? $('#slSt', el).value : l.status;
      if (st !== l.status) await api('POST', `/api/leads/${l.id}/status`, { status: st });
      if (to && to !== l.seller_id) await slGive([{ id: l.id, from: l.seller_id }], to);
      else if (st !== l.status) toast('Статус изменён');
      close(); viewLeads();
    });
    $('#slEdit', el).onclick = () => { close(); slForm(l, l.dept_id); };
    if ($('#slDel', el)) $('#slDel', el).onclick = run(async () => {
      if (!confirm(`Удалить лид «${slName(l)}, ${l.phone}»? Вернуть будет нельзя.`)) return;
      await api('DELETE', '/api/leads/' + l.id); close(); toast('Лид удалён'); viewLeads();
    });
  });
}

function slForm(l, dept) {
  const d = slF().d, x = l || { name: '', phone: '', text: '', source: '', dept_id: dept };
  const pick = d.depts.length > 1 && (!l || d.all); // в другой отдел готовый лид передаёт только директор
  modal(`<h2>${l ? 'Изменить лид' : 'Новый лид'}</h2><form id="slFm"><div class="grid2">
      <label class="f">Телефон<input type="tel" name="phone" required value="${esc(x.phone)}" placeholder="+7 700 123 45 67"></label>
      <label class="f">Имя<input name="name" maxlength="120" value="${esc(x.name)}" placeholder="Можно не писать"></label>
      ${pick ? `<label class="f">Отдел<select name="dept_id">${x.dept_id ? '' : '<option value="0">Выбери отдел</option>'}${d.depts.map(o => `<option value="${o.id}" ${o.id === x.dept_id ? 'selected' : ''}>${esc(o.name)}</option>`).join('')}</select></label>` : ''}
      ${l ? '' : '<label class="f">Откуда<input name="source" maxlength="60" placeholder="Например: реклама, Instagram"></label>'}</div>
      <label class="f" style="margin-top:10px">Что написал клиент<textarea name="text" maxlength="2000">${esc(x.text)}</textarea></label>
      ${l && pick ? '<p class="sub">Если сменить отдел, лид снова будет ждать раздачи — уже в другом отделе.</p>' : ''}
      <div class="row" style="margin-top:12px"><button class="btn p">${l ? 'Сохранить' : 'Добавить'}</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    const f = $('#slFm', el);
    f.onsubmit = run(async e => {
      e.preventDefault();
      const b = { name: f.name.value, phone: f.phone.value, text: f.text.value, dept_id: f.dept_id ? +f.dept_id.value : (l ? 0 : dept || 0) };
      if (!l) b.source = f.source.value;
      await api(l ? 'PATCH' : 'POST', '/api/leads' + (l ? '/' + l.id : ''), b);
      close(); toast(l ? 'Сохранено' : 'Лид добавлен'); viewLeads(); tkPoll(true);
    });
    f.phone.focus();
  });
}

// пока раздел открыт, он сам обновляется: новые лиды и время до раздачи. Не мешаем, когда человек выбирает или печатает
setInterval(() => {
  if (!S.me || S.view !== 'leads' || $('#mlRows') || document.hidden || $('.modal')) return;
  const a = document.activeElement;
  if (a && a.closest && a.closest('#main') && /^(INPUT|SELECT|TEXTAREA)$/.test(a.tagName) && a.type !== 'checkbox') return;
  viewLeads().catch(() => { });
}, 15000);
