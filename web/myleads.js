'use strict';
// «Лиды» у продажника (Илияр, 19.12.2026, вид одобрен по снимку): слева статусы и свои клиенты, в середине чат в том же
// WhatsApp, что и в меню, справа карточка и смена статуса. Нажал на новый лид — он сам переходит в «В работе» (myleads.go).
// Чат показывает программа для Windows поверх #webpane (wachat_windows.go); в обычном браузере чата нет.

const mlF = () => S.my && S.my.uid === S.me.id ? S.my : (S.my = { uid: S.me.id, st: '', q: '', rows: [], total: 0, counts: {}, statuses: [], lead: null });
// экран продажника (а не раздача): занимает всё окно, как WhatsApp в меню
const mlOn = () => S.view === 'leads' && (S.me.role === 'sales' || (S.me.role === 'rop' && !!S.leadsMine));
// цвета нынешней темы Qoldau числами: программа красит ими чат WhatsApp, чтобы он не выглядел чужим сайтом
function mlSkin() {
  const t = document.createElement('i'), skin = {}; t.style.display = 'none'; document.body.appendChild(t);
  for (const k of ['bg', 'win', 'pan', 'trk', 'inp', 'ink', 'mut', 'line', 'acc', 'acct', 'acc2']) {
    t.style.color = `var(--${k})`;
    const m = getComputedStyle(t).color.match(/[\d.]+/g); if (m && m.length >= 3) skin[k] = m.slice(0, 3).map(x => Math.round(+x));
  }
  t.remove(); skin.onacc = [255, 255, 255];
  const [r, g, b] = skin.bg || [255, 255, 255];
  return { skin, dark: (r * 3 + g * 6 + b) / 10 < 128 };
}
const mlCnt = k => mlF().counts[k] || 0;
const mlStName = k => (mlF().statuses.find(x => x.key === k) || {}).name || '';
const mlDigits = p => String(p || '').replace(/\D/g, '');
const mlWhen = s => !s ? '' : s.slice(0, 10) === today() ? ft(s) : fd(s).slice(0, 5);

async function mlLoad(more) {
  const M = mlF(), p = new URLSearchParams({ status: M.st || 'new', q: M.q, offset: more ? M.rows.length : 0 });
  const r = await api('GET', '/api/my/leads?' + p);
  Object.assign(M, { rows: more ? M.rows.concat(r.rows) : r.rows, total: r.total, counts: r.counts, statuses: r.statuses });
  if (!M.st) { M.st = mlCnt('new') || !mlCnt('work') ? 'new' : 'work'; if (M.st !== 'new') return mlLoad(); }
  if (S.me.role === 'sales') setBadge('leads', INB.leads = mlCnt('new'));
}

async function viewMyLeads() {
  await mlLoad();
  if (S.view !== 'leads') return;
  $('#main').innerHTML = `<div class="ml"><div class="ml-st" id="mlSt"></div>
    <div class="ml-list"><div class="ml-q">${S.me.role === 'rop' ? '<button class="btn sm" id="mlBack">‹ Раздача лидов</button>' : ''}<select id="mlSel" aria-label="Статус"></select><input type="search" id="mlQ" value="${esc(mlF().q)}" placeholder="Имя или телефон" aria-label="Найти клиента"></div><div class="ml-rows" id="mlRows"></div></div>
    <div class="ml-chat" id="mlChat"></div><div class="ml-card" id="mlCard"></div></div>`;
  if ($('#mlBack')) $('#mlBack').onclick = () => { S.leadsMine = false; render(); };
  $('#mlSel').onchange = e => mlPick(e.target.value);
  let t = 0;
  $('#mlQ').oninput = e => { mlF().q = e.target.value; clearTimeout(t); t = setTimeout(run(async () => { await mlLoad(); mlSide(); }), 300); };
  mlSide(); mlCard(); mlChat(true);
}

const mlPick = run(async k => { const M = mlF(); M.st = k; M.q = ''; if ($('#mlQ')) $('#mlQ').value = ''; await mlLoad(); mlSide(); });

// статусы и список клиентов; чат при этом не трогаем
function mlSide() {
  const M = mlF(); if (!$('#mlSt')) return;
  const cur = M.q ? '' : M.st;
  $('#mlSt').innerHTML = `<div class="ml-h">Мои лиды</div>${M.statuses.map(s => `<button data-mlst="${s.key}" class="${cur === s.key ? 'on' : ''}">${slDot(s.key)}<span>${esc(s.name)}</span>${s.key === 'new' && mlCnt('new') ? `<span class="cnt">${mlCnt('new')}</span>` : `<b>${mlCnt(s.key)}</b>`}</button>`).join('')}`;
  $('#mlSel').innerHTML = (cur ? '' : '<option selected disabled>Поиск по всем статусам</option>') + M.statuses.map(s => `<option value="${s.key}" ${cur === s.key ? 'selected' : ''}>${esc(s.name)} · ${mlCnt(s.key)}</option>`).join('');
  $('#mlRows').innerHTML = M.rows.map(l => `<button class="ml-it ${M.lead && M.lead.id === l.id ? 'on' : ''}" data-ml="${l.id}"><span class="t"><b>${esc(slName(l))}</b><span>${mlWhen(l.given_at)}</span></span><span class="p">${esc(l.phone)}${M.q ? ` · ${esc(mlStName(l.status))}` : ''}</span>${l.text ? `<span class="p">${esc(l.text)}</span>` : ''}</button>`).join('')
    + (M.rows.length < M.total ? `<button class="btn sm" id="mlMore" style="margin:10px 12px">Показать ещё (${M.total - M.rows.length})</button>` : '')
    || `<p class="sub" style="padding:14px">${M.q ? 'Ничего не нашлось' : M.st === 'new' ? 'Новых лидов нет. Когда руководитель отдаст тебе клиента, он появится здесь.' : 'Здесь пока никого нет'}</p>`;
  $$('[data-mlst]').forEach(b => b.onclick = () => mlPick(b.dataset.mlst));
  $$('[data-ml]').forEach(b => b.onclick = run(() => mlOpen(+b.dataset.ml)));
  if ($('#mlMore')) $('#mlMore').onclick = run(async () => { await mlLoad(true); mlSide(); });
}

async function mlOpen(id) {
  const M = mlF(), was = M.rows.find(x => x.id === id);
  const { lead } = await api('POST', `/api/my/leads/${id}/open`);
  M.lead = lead;
  if (was && was.status === 'new' && lead.status !== 'new') { M.st = lead.status; M.q = ''; if ($('#mlQ')) $('#mlQ').value = ''; tkPoll(true); } // ушёл из «Новых» — показываем, где он теперь
  await mlLoad();
  if (S.view !== 'leads') return;
  mlSide(); mlCard(); mlChat(true);
}

// середина: чат клиента. go — попросить программу открыть именно его чат
function mlChat(go) {
  const el = $('#mlChat'), l = mlF().lead; if (!el) return;
  const help = h => { el.innerHTML = `<div class="webpane">${h}</div>`; };
  if (!l) return help('<p><b>Выбери клиента слева</b></p><p class="sub">Здесь откроется чат с ним в твоём рабочем WhatsApp.</p>');
  if (S.me.as_by) return help('<p><b>Чат здесь не показывается</b></p><p class="sub">Ты в учётке сотрудника: его WhatsApp открыт только на его компьютере.</p>');
  if (!hasWeb()) return help(`<p><b>Чат открывается в программе Qoldau</b></p><p class="sub">Открой Qoldau на рабочем компьютере. Здесь можно написать клиенту через обычный WhatsApp.</p><p style="margin-top:10px"><a class="btn p" href="https://wa.me/${mlDigits(l.phone)}" target="_blank" rel="noopener">Написать в WhatsApp</a></p>`);
  if (hostOld()) return help(hostHelp());
  if (!$('#webpane', el)) {
    el.innerHTML = `<div id="webpane" class="webpane" data-pane="wa" data-one="1"><p><b>Открываю чат…</b></p><p class="sub">Если WhatsApp покажет QR-код: на рабочем телефоне открой WhatsApp → «Настройки» → «Связанные устройства» → «Привязка устройства» и наведи камеру.</p></div>`;
    webLast = ''; webSoon();
  }
  if (go) webCall({ op: 'chat', phone: mlDigits(l.phone) });
}

function mlCard() {
  const el = $('#mlCard'), M = mlF(), l = M.lead; if (!el) return;
  if (!l) { el.innerHTML = ''; return; }
  el.innerHTML = `<div class="ml-box"><div class="row" style="justify-content:space-between;flex-wrap:nowrap;align-items:flex-start"><h3>${esc(slName(l))}</h3><button class="btn ic sm" id="mlName" title="Записать имя" aria-label="Записать имя">${ic('edit')}</button></div>
      <div class="ml-ph">${esc(l.phone)}</div><div class="sub">${l.source ? esc(l.source) + ' · ' : ''}получен ${fdt(l.given_at)}</div>
      ${l.text ? `<div class="ml-say">${esc(l.text)}</div>` : ''}${hasWeb() && !S.me.as_by ? '<button class="btn sm" id="mlAgain" style="margin-top:10px">Открыть чат ещё раз</button>' : ''}</div>
    <div class="ml-box"><h3>Статус</h3><div class="ml-ss" role="group" aria-label="Статус клиента">${M.statuses.filter(s => s.key !== 'new').map(s => `<button data-mlset="${s.key}" class="${l.status === s.key ? 'on' : ''}" aria-pressed="${l.status === s.key}">${slDot(s.key)}${esc(s.name)}</button>`).join('')}</div></div>`;
  mlCalls();
  if ($('#mlAgain')) $('#mlAgain').onclick = () => mlChat(true);
  $$('[data-mlset]', el).forEach(b => b.onclick = run(async () => {
    const st = b.dataset.mlset; if (st === l.status) return;
    await api('POST', `/api/my/leads/${l.id}/status`, { status: st });
    l.status = st; toast(`${slName(l)}: ${mlStName(st)}`);
    await mlLoad(); mlSide(); mlCard();
  }));
  $('#mlName').onclick = () => modal(`<h2>Как зовут клиента</h2><form id="mlNf"><input name="name" maxlength="120" required value="${esc(l.name)}" style="width:100%" aria-label="Имя клиента"><div class="row" style="margin-top:12px"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (m, close) => {
    const f = $('#mlNf', m); f.name.focus();
    f.onsubmit = run(async e => { e.preventDefault(); const n = f.name.value.trim().replace(/\s+/g, ' '); await api('PATCH', '/api/my/leads/' + l.id, { name: n }); l.name = n; close(); await mlLoad(); mlSide(); mlCard(); });
  });
}

// раздел один, экраны разные: продажнику — свои клиенты, руководителю — раздача (и «Мои лиды», если взял себе), директору — все отделы
VIEWS.leads = () => mlOn() ? viewMyLeads() : viewLeads();
setInterval(() => { // новые лиды появляются сами; чат и набранный текст не трогаем
  if (!S.me || S.view !== 'leads' || !$('#mlRows') || document.hidden || $('.modal') || document.activeElement === $('#mlQ')) return;
  if (mlF().rows.length > 100) return; // листает длинный список — не сбрасываем
  mlLoad().then(() => { if ($('#mlRows')) mlSide(); }).catch(() => { });
}, 15000);
