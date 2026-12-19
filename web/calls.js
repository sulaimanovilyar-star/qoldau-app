'use strict';
// «Разговоры» (Илияр, 19.12.2026, вид одобрен по снимку): записи звонков отдела. Слева продажники, справа звонки по датам.
// Руководитель слушает свой отдел, директор и администратор — все (salescalls.go). У продажника этого раздела нет.

NAV_ICON.calls = 'M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1 1 .4 1.9.7 2.8a2 2 0 0 1-.5 2.1L8.1 9.9a16 16 0 0 0 6 6l1.3-1.3a2 2 0 0 1 2.1-.4c.9.3 1.8.6 2.8.7a2 2 0 0 1 1.7 2z';
const clBack = n => { const d = new Date(); d.setDate(d.getDate() - n); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };
const clF = () => S.callsF && S.callsF.uid === S.me.id ? S.callsF : (S.callsF = { uid: S.me.id, dept: 0, seller: 0, from: clBack(6), to: today(), q: '', rows: [], d: null, open: 0 });
const clT = s => `${Math.floor(s / 60)}:${pad(Math.floor(s % 60))}`;
const clGB = b => b >= 1 << 30 ? (b / (1 << 30)).toFixed(1).replace('.', ',') + ' ГБ' : Math.max(b ? 1 : 0, Math.round(b / (1 << 20))) + ' МБ';

async function clLoad(more) {
  const F = clF(), p = new URLSearchParams({ dept: F.dept, seller: F.seller, from: F.from, to: F.to, q: F.q, offset: more ? F.rows.length : 0 });
  const d = await api('GET', '/api/calls?' + p);
  F.rows = more ? F.rows.concat(d.rows) : d.rows; F.d = d;
}

async function viewCalls() {
  await clLoad();
  if (S.view !== 'calls') return;
  const F = clF(), d = F.d;
  $('#main').innerHTML = `<div class="bar"><div><h1>Разговоры</h1><p class="sub">Записи звонков из WhatsApp${d.depts.length === 1 && !d.all ? ' · ' + esc(d.depts[0].name) : ''}${d.on ? '' : ' · <b style="color:var(--bad)">запись выключена</b>'}</p></div>
      <div class="row"><input type="search" id="clQ" value="${esc(F.q)}" placeholder="Клиент или телефон" style="width:210px" aria-label="Найти разговор"><label class="row sub" style="gap:6px">с <input type="date" id="clFrom" value="${F.from}" style="width:150px"></label><label class="row sub" style="gap:6px">по <input type="date" id="clTo" value="${F.to}" style="width:150px"></label>${d.all ? `<button class="btn" id="clSet">Настройки записи</button>` : ''}</div></div>
    ${d.depts.length > 1 ? `<div class="filters" style="margin-bottom:12px">${[{ id: 0, name: 'Все отделы' }, ...d.depts].map(x => `<button data-cldept="${x.id}" class="${F.dept === x.id ? 'on' : ''}">${esc(x.name)}</button>`).join('')}</div>` : ''}
    <div class="cl-g"><div class="sl-box" id="clWho"></div><div class="sl-box" id="clRows"></div></div>`;
  clDraw();
  const again = run(async () => { F.open = 0; clStop(); await clLoad(); clDraw(); });
  let t = 0;
  $('#clQ').oninput = e => { F.q = e.target.value; clearTimeout(t); t = setTimeout(again, 300); };
  $('#clFrom').onchange = e => { F.from = e.target.value; again(); };
  $('#clTo').onchange = e => { F.to = e.target.value; again(); };
  $$('[data-cldept]').forEach(b => b.onclick = run(async () => { F.dept = +b.dataset.cldept; F.seller = 0; clStop(); await viewCalls(); }));
  if ($('#clSet')) $('#clSet').onclick = clSettings;
}

function clDraw() {
  const F = clF(), d = F.d; if (!$('#clRows')) return;
  const all = d.sellers.reduce((a, s) => a + s.count, 0);
  $('#clWho').innerHTML = [{ id: 0, name: 'Все продажники', count: all }, ...d.sellers].map(s => `<button class="cl-p ${F.seller === s.id ? 'on' : ''}" data-clwho="${s.id}"><span class="av" ${s.id ? `data-uid="${s.id}"` : ''}>${s.id ? esc(initials(s.name)) : navIcon('users')}</span><b>${esc(s.name)}</b><span class="sub">${s.count}</span></button>`).join('');
  let day = '';
  const rows = F.rows.map(c => {
    const k = c.at.slice(0, 10), h = k === day ? '' : `<div class="cl-d">${k === today() ? 'Сегодня, ' : k === clBack(1) ? 'Вчера, ' : ''}${fd(k)}</div>`; day = k;
    const st = (d.statuses.find(x => x.key === c.status) || {}).name, quiet = c.sec > 15 ? c.mic < 2 ? 'не слышно продажника' : c.far < 2 ? 'не слышно клиента' : '' : '';
    return h + `<div class="cl-r ${F.open === c.id ? 'on' : ''}" data-clrow="${c.id}"><button class="cl-play" data-clplay="${c.id}" aria-label="Слушать">${crIcon(false)}</button><span>${ft(c.at)}</span><div class="cl-n"><b>${esc(c.name || c.phone || 'Клиент не определён')}</b>${c.name && c.phone ? `<span class="sl-ph">${esc(c.phone)}</span>` : ''}${F.seller ? '' : `<span class="sl-sub">${esc(c.seller)}</span>`}${quiet ? `<span class="sl-sub hot">${quiet}</span>` : ''}</div><span class="sl-st">${st ? slDot(c.status) + esc(st) : ''}</span><span class="n">${clT(c.sec)}</span>${d.all ? `<button class="btn ic sm" data-cldel="${c.id}" title="Удалить запись" aria-label="Удалить запись">${ic('trash')}</button>` : '<i></i>'}</div>${F.open === c.id ? '<div class="cl-pl" id="clPl"></div>' : ''}`;
  }).join('');
  $('#clRows').innerHTML = (rows || `<p class="sub sl-empty">${F.q ? 'Ничего не нашлось' : 'За эти дни разговоров нет'}</p>`) + (F.rows.length < d.total ? `<div style="text-align:center;padding:12px"><button class="btn" id="clMore">Показать ещё (${d.total - F.rows.length})</button></div>` : '');
  $$('[data-clwho]').forEach(b => b.onclick = run(async () => { F.seller = +b.dataset.clwho; F.open = 0; clStop(); await clLoad(); clDraw(); }));
  $$('[data-clplay]').forEach(b => b.onclick = () => clPlay(+b.dataset.clplay));
  $$('[data-cldel]').forEach(b => b.onclick = run(async () => {
    const c = F.rows.find(x => x.id === +b.dataset.cldel);
    if (!confirm(`Удалить запись разговора (${c.seller}, ${c.name || c.phone}, ${fdt(c.at)})? Вернуть будет нельзя.`)) return;
    if (F.open === c.id) { F.open = 0; clStop(); }
    await api('DELETE', '/api/calls/' + c.id); toast('Запись удалена'); await clLoad(); clDraw();
  }));
  if ($('#clMore')) $('#clMore').onclick = run(async () => { await clLoad(true); clDraw(); });
  clPlayer();
}

// проигрыватель: один на раздел, под открытой строкой
const CL = { au: null, id: 0, rate: 1 };
function clStop() { if (CL.au) { CL.au.pause(); CL.au.removeAttribute('src'); } CL.au = null; CL.id = 0; }
function clPlay(id) {
  const F = clF();
  if (CL.au && CL.id === id) { CL.au.paused ? CL.au.play() : CL.au.pause(); return; }
  clStop(); F.open = id; CL.id = id;
  const a = CL.au = new Audio(`/api/calls/${id}/audio`); a.playbackRate = CL.rate;
  a.onplay = a.onpause = a.onended = a.ontimeupdate = a.onloadedmetadata = clTick;
  a.onerror = () => { if (CL.au === a) { clStop(); F.open = 0; clDraw(); toast('Запись не открылась', true); } };
  clDraw(); a.play().catch(() => { });
}
function clPlayer() {
  const el = $('#clPl'), F = clF(), c = F.rows.find(x => x.id === F.open); if (!el || !c || !CL.au) return;
  el.innerHTML = `<span id="clNow">0:00</span><input type="range" id="clPos" min="0" max="1000" value="0" aria-label="Место в записи"><span class="sub">${clT(c.sec)}</span><button class="btn sm" id="clRate" title="Скорость">${String(CL.rate).replace('.', ',')}×</button>`;
  $('#clPos').oninput = e => { const a = CL.au; if (a) a.currentTime = e.target.value / 1000 * (isFinite(a.duration) && a.duration ? a.duration : c.sec); };
  $('#clRate').onclick = () => { CL.rate = CL.rate === 1 ? 1.5 : CL.rate === 1.5 ? 2 : 1; if (CL.au) CL.au.playbackRate = CL.rate; $('#clRate').textContent = String(CL.rate).replace('.', ',') + '×'; };
  clTick();
}
function clTick() {
  const a = CL.au, b = $(`[data-clplay="${CL.id}"]`); if (!a || !b) return;
  const on = !a.paused && !a.ended; b.innerHTML = crIcon(on); b.setAttribute('aria-label', on ? 'Пауза' : 'Слушать');
  const p = $('#clPos'); if (!p) return;
  const c = clF().rows.find(x => x.id === CL.id), dur = isFinite(a.duration) && a.duration ? a.duration : c ? c.sec : 1;
  if (!p.matches(':active')) p.value = Math.round(a.currentTime / dur * 1000);
  $('#clNow').textContent = clT(a.currentTime);
}

function clSettings() {
  const d = clF().d;
  modal(`<h2>Запись звонков</h2><form id="clSf"><label class="chk" style="border:0"><input type="checkbox" name="on" ${d.on ? 'checked' : ''}><span><b>Записывать звонки продажников</b><br><span class="sub">Пишутся звонки из WhatsApp внутри Qoldau. Продажник видит полоску «Идёт запись». Клиента о записи надо предупреждать.</span></span></label>
      <label class="f" style="margin-top:10px">Папка на сервере<input name="dir" value="${esc(d.dir)}" maxlength="240"></label>
      <p class="sub">Записано ${clGB(d.size)}, свободно на этом диске ${clGB(d.free)}. Час разговоров — около 20 МБ. Новую папку получат новые записи, старые останутся на месте. В резервную копию записи не входят и сами не удаляются.</p>
      <div class="row" style="margin-top:12px"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    const f = $('#clSf', el);
    f.onsubmit = run(async e => { e.preventDefault(); await api('POST', '/api/calls/settings', { on: f.on.checked, ...(f.dir.value.trim() !== d.dir ? { dir: f.dir.value.trim() } : {}) }); close(); toast('Сохранено'); viewCalls(); });
  });
}

VIEWS.calls = viewCalls;
setInterval(() => { if (CL.au && S.view !== 'calls') clStop(); }, 1000); // ушёл из раздела — звук не остаётся
