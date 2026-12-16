'use strict';
// Раздел «Обучение» — языковая школа (ученики программы 4+1). Сервер: teaching.go.
// Учитель видит и отмечает только своих учеников. Директор и администратор видят всех,
// назначают учителей, смотрят уроки-кредиты учителей и переносят данные из Бугмашины.

const T_ST = [['present', 'П', 'Был'], ['late', 'О', 'Опоздал'], ['excused', 'У', 'Уважительная причина'], ['absent', 'Н', 'Не был']];
const T_RISK = { stable: 'ok', attention: 'warn', critical: 'bad', nodata: '' };
const T_WD = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'];

(function () {
  const st = document.createElement('style');
  st.textContent = `
.tq{display:flex;gap:3px;align-items:center;flex-wrap:nowrap}
.tq button{all:unset;box-sizing:border-box;min-width:26px;height:26px;padding:0 4px;text-align:center;border:1px solid var(--line);border-radius:6px;cursor:pointer;font-size:12px;font-weight:600;color:var(--mut);background:var(--win)}
.tq button:hover{background:var(--pan)}
.tq button[disabled]{opacity:.35;cursor:default}
/* «Контроль учителей»: всё видно, ничего не меняется — кнопки отметок не нажимаются, кнопок изменения нет */
body.t-ro .tq button{pointer-events:none}
body.t-ro .tq button:not(.on){opacity:.35}
body.t-ro #tNew,body.t-ro #tNewG,body.t-ro #tImp,body.t-ro .tsel,body.t-ro #tSelAll,body.t-ro [data-tsel],body.t-ro [data-tnote],body.t-ro [data-tclr],body.t-ro [data-cedit],body.t-ro [data-carch],body.t-ro [data-cdel],body.t-ro [data-cclr],body.t-ro #trf,body.t-ro [data-rdel],body.t-ro [data-glesson],body.t-ro [data-gedit],body.t-ro [data-gdel],body.t-ro #tRate{display:none!important}
.tq button.has{background:var(--acc2);color:var(--acct)}
.tq input,.tq select{width:auto;padding:3px 5px;font-size:12px;border-radius:6px}
.tq input{width:58px}
.tq .on.present,.tcal .present{background:var(--ok);border-color:var(--ok);color:var(--okt)}
.tq .on.late,.tcal .late{background:var(--warn);border-color:var(--warn);color:#fff}
.tq .on.excused,.tcal .excused{background:var(--acc);border-color:var(--acc);color:#fff}
.tq .on.absent,.tcal .absent{background:var(--bad);border-color:var(--bad);color:#fff}
.tbar{height:4px;width:64px;border-radius:2px;background:var(--pan);overflow:hidden;margin-top:3px}
.tbar i{display:block;height:100%}
.tbar i.ok{background:var(--ok)}.tbar i.warn{background:var(--warn)}.tbar i.bad{background:var(--bad)}
.tcal{display:grid;grid-template-columns:repeat(7,1fr);gap:4px;margin:8px 0}
.tcal .h{font-size:11px;color:var(--mut);text-align:center}
.tcal button{all:unset;box-sizing:border-box;height:38px;border:1px solid var(--line);border-radius:8px;text-align:center;cursor:pointer;font-size:13px;line-height:36px}
.tcal button.today{border:2px solid var(--ink);font-weight:700}
.tcal button.sel{outline:2px solid var(--acc);outline-offset:1px}
.tcal button.fut{opacity:.4;cursor:default}
.modal>div.twide{width:min(940px,100%)}
.tkv{display:grid;grid-template-columns:180px 1fr;gap:6px 12px;font-size:14px}
.tkv>span:nth-child(odd){color:var(--mut)}
.tsel{position:sticky;top:0;z-index:5;background:var(--acc2);border:1px solid var(--line);border-radius:var(--r);padding:8px 12px;margin-bottom:10px}
th[data-tsort]{cursor:pointer;user-select:none}
#tBody td:nth-child(2){min-width:170px}
.trep{border:1px solid var(--line);border-left:3px solid var(--acc);border-radius:8px;padding:10px 12px;margin-bottom:8px}
.trep b{display:block;font-size:12px;color:var(--mut);font-weight:600;margin-top:4px}
.trep p{margin:0;white-space:pre-wrap}
.tj-pick{display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-bottom:12px}
.tj-n{background:var(--pan);color:var(--mut);border-radius:999px;padding:0 7px;font-size:12px;font-weight:700}
.chip.on .tj-n{background:rgba(255,255,255,.25);color:#fff}
.tj-head{display:flex;gap:14px;align-items:center;flex-wrap:wrap}
.tj-mon{gap:8px;align-items:center}
.tj-mon b{min-width:120px;text-align:center}
.tj-groups{display:flex;gap:10px;flex-wrap:wrap}
.tj-gc{all:unset;box-sizing:border-box;display:grid;gap:3px;min-width:200px;padding:12px 14px;border-radius:14px;background:var(--win);box-shadow:var(--sh);cursor:pointer}
.tj-gc:hover{background:var(--pan)}
.tj-grid table{width:auto;min-width:100%}
.tj-grid th.tj-d{text-align:center;min-width:30px;padding:6px 2px;font-size:12px}
.tj-grid th.tj-d .sub{font-size:10px;font-weight:400}
.tj-c{text-align:center;padding:4px 2px}
.tj-st{min-width:170px;white-space:nowrap}
.tj-g td{background:var(--pan);font-weight:700;font-size:13px;color:var(--mut)}
.tj-m{display:inline-grid;place-items:center;width:24px;height:24px;border-radius:7px;font-size:12px;font-weight:700;color:#fff;background:var(--mut);cursor:default}
.tj-m.present{background:var(--ok)}.tj-m.late{background:var(--warn)}.tj-m.excused{background:var(--acc)}.tj-m.absent{background:var(--bad)}
.tj-m.oth{opacity:.45}
.tj-leg{display:flex;gap:14px;flex-wrap:wrap;align-items:center;margin-top:10px;font-size:13px}
.tj-leg>span{display:inline-flex;gap:6px;align-items:center}`;
  document.head.appendChild(st);
})();

function tState() {
  return S.teach || (S.teach = { month: thisMonth(), all: false, date: today(), tab: 'journal', q: '', teacher: '', group: '', program: '', level: '', status: 'active', sort: 'name', dir: 1, sel: new Set(), crMonth: '', jt: 0, jMonth: '' });
}
const tPeriod = F => F.all ? 'all' : F.month;
const tOpt = (v, cur, label = v) => `<option value="${esc(String(v))}" ${String(v) === String(cur) ? 'selected' : ''}>${esc(label)}</option>`;
const tPct = v => v == null ? '—' : v + '%';
const tAddDays = (s, n) => { const d = new Date(s + 'T00:00:00'); d.setDate(d.getDate() + n); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };
const tAddMonths = (s, n) => { const d = new Date(s + 'T00:00:00'); d.setMonth(d.getMonth() + n); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };
const tStudents = n => `${n} ${plural(n, 'ученик', 'ученика', 'учеников')}`;
const tRiskTag = (r, names) => `<span class="tag ${T_RISK[r] || ''}">${esc(names[r] || r || '—')}</span>`;
function tPlan(n, p, all) {
  const cls = n >= p ? 'ok' : n >= Math.ceil(p * 0.66) ? 'warn' : 'bad';
  return `<span class="tag ${cls}" title="Уроков за месяц: ${n} из ${p}. В зачёт учителю идёт не больше ${p}, недобор сгорает">${n}/${p}</span><div class="tbar"><i class="${cls}" style="width:${Math.min(100, Math.round(n / p * 100))}%"></i></div>`;
}

async function viewTeaching() {
  const F = tState();
  const d = await api('GET', `/api/teaching?period=${tPeriod(F)}&date=${F.date}`);
  if (S.view !== 'teaching') return;
  S.teachData = d;
  document.body.classList.toggle('t-ro', !!d.watch); // «Контроль учителей»: только смотреть
  if (d.is_dir && !d.watch) setBadge('teaching', d.tiles.unassigned || 0);
  tDraw();
}

// перерисовать, не теряя место на странице
async function tReload() {
  const se = document.scrollingElement, top = se ? se.scrollTop : 0, mt = $('#main') ? $('#main').scrollTop : 0;
  await viewTeaching();
  if (se) se.scrollTop = top;
  if ($('#main')) $('#main').scrollTop = mt;
}

function tDraw() {
  const F = tState(), d = S.teachData, t = d.tiles, isDir = d.is_dir;
  const per = F.all ? 'за всё время' : 'за ' + monthLabel(F.month);
  const tile = (cls, name, v, sub, flt) => `<div class="tile ${cls}" ${flt ? `data-tflt="${flt}" style="cursor:pointer" title="Показать этих учеников"` : ''}><span class="sub">${name}</span><b>${v}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
  const myCred = d.credits[String(S.me.id)] || 0;
  $('#main').innerHTML = `<div class="bar"><div><h1>Обучение</h1>${d.watch ? '<p class="sub">Контроль учителей: всё видно, менять нельзя</p>' : ''}</div>
    <div class="row">${isDir && !d.watch ? `<a class="btn" href="/api/teaching/export?period=${tPeriod(F)}" download>Скачать для Excel</a>` : ''}
      <button class="btn" id="tNewG">+ Группа</button><button class="btn p" id="tNew">+ Ученик</button></div></div>
    <div class="row" style="margin:0 0 12px;align-items:flex-end;gap:14px">
      <label class="f" style="width:180px">Месяц показателей<input type="month" id="tMonth" value="${F.month}" ${F.all ? 'disabled' : ''}></label>
      <label class="row" style="gap:6px;padding-bottom:8px;cursor:pointer"><input type="checkbox" id="tAll" ${F.all ? 'checked' : ''}> За всё время</label>
      <label class="f" style="width:180px">Дата урока для отметок<input type="date" id="tDate" value="${F.date}" max="${today()}"></label>
    </div>
    <div class="tiles">
      ${tile('', 'Учеников', t.total, isDir ? `${d.groups.filter(g => !g.archived).length} ${plural(d.groups.length, 'группа', 'группы', 'групп')}` : '', 'active')}
      ${isDir ? tile(t.unassigned ? 'warn' : '', 'Без учителя', t.unassigned, 'назначь учителя', 'unassigned') : tile('ok', 'Уроков в зачёт', myCred, monthLabel(d.month))}
      ${tile(t.day_not_marked ? 'warn' : 'ok', 'Не отмечены на ' + fd(d.date), t.day_not_marked, '', 'daynot')}
      ${tile(t.not_marked ? 'warn' : '', 'Нет отметок ' + per, t.not_marked, '', 'nomarks')}
      ${tile(t.attention ? 'bad' : '', 'Требуют внимания', t.attention, '', 'problem')}
      ${tile('', 'Ср. посещаемость', tPct(t.avg_att), `уроков ${t.lessons}, пропусков ${t.absent}`)}
      ${tile('', 'Ср. оценка', t.avg_score == null ? '—' : t.avg_score, `ДЗ выполнено: ${tPct(t.hw)}`)}
      ${tile(t.ending ? 'warn' : '', 'Заканчивают ≤ 30 дней', t.ending, '', 'ending')}
    </div>
    <div class="tabs" style="margin:4px 0 12px;padding:0"><button data-ttab="journal" class="${F.tab === 'journal' ? 'on' : ''}">${isDir ? 'Журнал учителя' : 'Мой журнал'}</button><button data-ttab="list" class="${F.tab === 'list' ? 'on' : ''}">Ученики</button><button data-ttab="groups" class="${F.tab === 'groups' ? 'on' : ''}">Группы и уроки</button>${isDir ? `<button data-ttab="teachers" class="${F.tab === 'teachers' ? 'on' : ''}">Учителя и уроки-кредиты</button>` : ''}</div>
    <div id="tBody"></div>`;
  $('#tMonth').onchange = e => { if (e.target.value) { F.month = e.target.value; F.crMonth = ''; tReload(); } };
  $('#tAll').onchange = e => { F.all = e.target.checked; tReload(); };
  $('#tDate').onchange = e => { if (e.target.value) { F.date = e.target.value; tReload(); } };
  $('#tNew').onclick = () => tStudentForm(null);
  $('#tNewG').onclick = () => tGroupForm(null);
  if ($('#tImp')) $('#tImp').onclick = tImportDialog;
  $$('[data-ttab]').forEach(b => b.onclick = () => { F.tab = b.dataset.ttab; tDraw(); });
  $$('[data-tflt]').forEach(b => b.onclick = () => { F.tab = 'list'; F.status = b.dataset.tflt; F.teacher = ''; F.group = ''; tDraw(); });
  if (F.tab === 'journal') tDrawJournal();
  else if (F.tab === 'groups') tDrawGroups();
  else if (F.tab === 'teachers' && isDir) tDrawTeachers();
  else tDrawList();
}

// ---------- список учеников ----------

function tFiltered() {
  const F = tState(), d = S.teachData, q = F.q.trim().toLowerCase(), td = today(), soon = tAddDays(td, 30);
  const L = d.students.filter(s => {
    if (F.status === 'archived') { if (!s.archived) return false; } else if (F.status !== 'all' && s.archived) return false;
    if (F.teacher === 'none' ? s.teacher_id : F.teacher && String(s.teacher_id) !== F.teacher) return false;
    if (F.group === 'none' ? s.group_id : F.group && String(s.group_id) !== F.group) return false;
    if (F.program && s.program !== F.program) return false;
    if (F.level && s.level !== F.level) return false;
    switch (F.status) {
      case 'stable': case 'attention': case 'critical': case 'nodata': if (s.risk !== F.status) return false; break;
      case 'problem': if (s.risk !== 'attention' && s.risk !== 'critical') return false; break;
      case 'daynot': if (s.mark) return false; break;
      case 'nomarks': if (s.stats.total) return false; break;
      case 'unassigned': if (s.teacher_id) return false; break;
      case 'ending': if (!(s.end_date && s.end_date >= td && s.end_date <= soon)) return false; break;
    }
    return !q || [s.name, s.parent_name, s.phone, s.parent_phone].some(x => (x || '').toLowerCase().includes(q));
  });
  const order = { critical: 0, attention: 1, nodata: 2, stable: 3 };
  const key = {
    name: s => s.name.toLowerCase(), teacher: s => (s.teacher || 'яяя').toLowerCase(), att: s => s.stats.total ? s.stats.att : -1,
    avg: s => s.stats.avg == null ? -1 : s.stats.avg, hw: s => s.stats.hw == null ? -1 : s.stats.hw, end: s => s.end_date || '9999',
    risk: s => order[s.risk], lessons: s => s.month_lessons,
  }[F.sort] || (s => s.name);
  return L.sort((a, b) => { const x = key(a), y = key(b); return (x < y ? -1 : x > y ? 1 : a.name.localeCompare(b.name, 'ru')) * F.dir; });
}

function tQuick(s) {
  if (s.archived) return '<span class="sub">в архиве</span>';
  const m = s.mark, dis = m ? '' : 'disabled', info = m ? [m.topic && 'Тема: ' + m.topic, m.note].filter(Boolean).join(' · ') : '';
  return `<div class="tq" data-sid="${s.id}">${T_ST.map(([k, l, t]) => `<button class="${m && m.status === k ? 'on ' + k : ''}" data-tst="${k}" title="${t}">${l}</button>`).join('')}
    <input type="number" min="1" max="10" placeholder="балл" data-tsc value="${m && m.score != null ? m.score : ''}" ${dis} title="Оценка от 1 до 10">
    <select data-thw ${dis} title="Домашнее задание"><option value="">ДЗ —</option><option value="1" ${m && m.homework === true ? 'selected' : ''}>сделал</option><option value="0" ${m && m.homework === false ? 'selected' : ''}>не сделал</option></select>
    <button data-tnote ${dis} class="${info ? 'has' : ''}" title="${esc(info || 'Тема урока и комментарий')}">${ic('edit')}</button>${m ? '<button data-tclr title="Снять отметку">✕</button>' : ''}</div>`;
}

function tDrawList() {
  const F = tState(), d = S.teachData, isDir = d.is_dir, L = tFiltered();
  const visible = new Set(L.map(s => s.id));
  F.sel = new Set([...F.sel].filter(id => visible.has(id)));
  const uniq = k => [...new Set(d.students.map(s => s[k]).filter(Boolean))].sort();
  const stOpts = [['active', 'Активные'], ['all', 'Все, с архивом'], ['archived', 'Архив'], ['problem', 'Требуют внимания и критично'], ['critical', 'Критично'], ['attention', 'Требует внимания'], ['stable', 'Стабильно'], ['nodata', 'Нет данных'],
    ['daynot', 'Не отмечены на дату урока'], ['nomarks', 'Нет отметок за период'], ...(isDir ? [['unassigned', 'Без учителя']] : []), ['ending', 'Заканчивают ≤ 30 дней']];
  const th = (k, label, cls = '') => `<th data-tsort="${k}" class="${cls}">${label}${F.sort === k ? (F.dir > 0 ? ' ▲' : ' ▼') : ''}</th>`;
  const sel = [...F.sel];
  const anyArch = d.students.some(s => F.sel.has(s.id) && s.archived);
  const td0 = today();
  const row = s => {
    const st = s.stats, left = s.end_date ? Math.round((new Date(s.end_date + 'T00:00:00') - new Date(td0 + 'T00:00:00')) / 864e5) : null;
    return `<tr><td><input type="checkbox" data-tsel="${s.id}" ${F.sel.has(s.id) ? 'checked' : ''}></td>
      <td><a href="#" data-tcard="${s.id}"><b>${esc(s.name)}</b></a>${s.phone ? `<br><span class="sub">${esc(s.phone)}</span>` : ''}${s.parent_name || s.parent_phone ? `<br><span class="sub">родитель: ${esc([s.parent_name, s.parent_phone].filter(Boolean).join(', '))}</span>` : ''}</td>
      ${isDir ? `<td>${s.teacher_id ? esc(s.teacher) : `<span class="tag warn">не назначен</span>${s.ext_teacher ? `<br><span class="sub">в Бугмашине: ${esc(s.ext_teacher)}</span>` : ''}`}</td>` : ''}
      <td>${esc(s.group || '—')}<br><span class="sub">${esc([s.program, s.level].filter(Boolean).join(' · '))}</span></td>
      <td>${tPlan(s.month_lessons, s.plan)}</td>
      <td>${s.start_date ? fd(s.start_date) : '—'}${s.end_date ? `<br><span class="${left < 0 ? 'tag bad' : left <= 14 ? 'tag warn' : 'sub'}">${left < 0 ? 'завершён ' + fd(s.end_date) : 'до ' + fd(s.end_date)}</span>` : ''}</td>
      <td>${tQuick(s)}</td>
      <td class="n">${st.total ? st.att + '%' : '—'}<br><span class="sub">${st.total} ур.</span></td><td class="n">${st.avg == null ? '—' : st.avg}</td><td class="n">${tPct(st.hw)}</td>
      <td>${tRiskTag(s.risk, d.risk_names)}</td></tr>`;
  };
  $('#tBody').innerHTML = `<div class="row" style="margin-bottom:10px">
      <input type="search" id="tQ" placeholder="ФИО, родитель, телефон…" value="${esc(F.q)}" style="width:230px">
      ${isDir ? `<select id="tFT" style="width:190px"><option value="">Все учителя</option>${tOpt('none', F.teacher, 'Без учителя')}${d.teachers.map(t => tOpt(t.id, F.teacher, t.name)).join('')}</select>` : ''}
      <select id="tFG" style="width:170px"><option value="">Все группы</option>${tOpt('none', F.group, 'Без группы')}${d.groups.map(g => tOpt(g.id, F.group, g.name)).join('')}</select>
      <select id="tFP" style="width:130px"><option value="">Все программы</option>${uniq('program').map(p => tOpt(p, F.program)).join('')}</select>
      <select id="tFL" style="width:130px"><option value="">Все уровни</option>${uniq('level').map(p => tOpt(p, F.level)).join('')}</select>
      <select id="tFS" style="width:230px">${stOpts.map(([k, v]) => tOpt(k, F.status, v)).join('')}</select>
      <span class="sub">Показано: ${L.length}</span></div>
    ${sel.length ? `<div class="tsel row"><b>Выбрано: ${sel.length}</b>
      <button class="btn sm p" id="tBP">Отметить «Был» на ${fd(d.date)}</button><button class="btn sm" id="tBR">Отметить за период…</button>
      ${isDir ? `<select id="tBT" style="width:190px"><option value="">— учитель —</option>${tOpt('0', '', 'снять учителя')}${d.teachers.map(t => tOpt(t.id, '', t.name)).join('')}</select><button class="btn sm" id="tBA">Назначить</button>` : ''}
      <button class="btn sm" id="tBX">${anyArch ? 'Вернуть из архива' : 'В архив'}</button><button class="btn sm" id="tB0">Снять выбор</button></div>` : ''}
    <p class="sub" style="margin:0 0 8px">Отметка урока: выбери дату сверху, нажми <b>П</b> (был), <b>О</b> (опоздал), <b>У</b> (уважительная причина) или <b>Н</b> (не был), затем поставь оценку и ДЗ. Карандаш — тема урока и комментарий.</p>
    <div class="tablewrap"><table><tr><th><input type="checkbox" id="tSelAll" ${L.length && sel.length === L.length ? 'checked' : ''} title="Выбрать всех"></th>${th('name', 'Ученик')}${isDir ? th('teacher', 'Учитель') : ''}<th>Группа</th>${th('lessons', 'План месяца')}${th('end', 'Сроки')}<th>Отметка на ${fd(d.date)}</th>${th('att', 'Посещ.', 'n')}${th('avg', 'Ср.', 'n')}${th('hw', 'ДЗ', 'n')}${th('risk', 'Состояние')}</tr>
    ${L.map(row).join('') || `<tr><td colspan="11" class="sub">${d.students.length ? 'Под фильтр никто не подходит' : isDir ? 'Учеников пока нет. Ученики из сделок 4+1 появляются сами; можно добавить вручную или перенести из Бугмашины.' : 'У тебя пока нет учеников. Их назначает директор, или добавь ученика сам.'}</td></tr>`}</table></div>`;
  const re = () => tDrawList();
  $('#tQ').oninput = e => { F.q = e.target.value; clearTimeout(tDrawList.t); tDrawList.t = setTimeout(() => { re(); const q = $('#tQ'); if (q) { q.focus(); q.setSelectionRange(q.value.length, q.value.length); } }, 250); };
  [['#tFT', 'teacher'], ['#tFG', 'group'], ['#tFP', 'program'], ['#tFL', 'level'], ['#tFS', 'status']].forEach(([id, k]) => { if ($(id)) $(id).onchange = e => { F[k] = e.target.value; re(); }; });
  $$('[data-tsort]').forEach(h => h.onclick = () => { const k = h.dataset.tsort; if (F.sort === k) F.dir = -F.dir; else { F.sort = k; F.dir = 1; } re(); });
  $('#tSelAll').onchange = e => { F.sel = e.target.checked ? new Set(L.map(s => s.id)) : new Set(); re(); };
  $$('[data-tsel]').forEach(c => c.onchange = () => { const id = +c.dataset.tsel; c.checked ? F.sel.add(id) : F.sel.delete(id); re(); });
  $$('[data-tcard]').forEach(a => a.onclick = e => { e.preventDefault(); tCard(+a.dataset.tcard); });
  if (sel.length) {
    $('#tBP').onclick = run(async () => {
      const r = await api('POST', '/api/teaching/marks/bulk', { ids: sel, from: d.date, status: 'present' });
      toast(`Отмечено: ${r.added}${r.added < sel.length ? ` (у остальных отметка уже стояла)` : ''}`); F.sel.clear(); tReload();
    });
    $('#tBR').onclick = () => tBulkDialog({ ids: sel });
    if ($('#tBA')) $('#tBA').onclick = run(async () => {
      const v = $('#tBT').value; if (v === '') throw new Error('Выбери учителя');
      const r = await api('POST', '/api/teaching/assign', { ids: sel, teacher_id: +v });
      toast(`Изменено: ${r.changed}`); F.sel.clear(); tReload();
    });
    $('#tBX').onclick = run(async () => {
      if (!confirm(`${anyArch ? 'Вернуть из архива' : 'Перенести в архив'}: ${tStudents(sel.length)}?`)) return;
      const r = await api('POST', '/api/teaching/archive', { ids: sel, archived: !anyArch });
      toast(`Готово: ${r.changed}`); F.sel.clear(); tReload();
    });
    $('#tB0').onclick = () => { F.sel.clear(); re(); };
  }
  // быстрые отметки
  const send = async (sid, body) => { await api('POST', '/api/teaching/marks', { student_id: sid, day: d.date, ...body }); await tReload(); };
  $$('.tq').forEach(q => {
    const sid = +q.dataset.sid, s = d.students.find(x => x.id === sid);
    $$('[data-tst]', q).forEach(b => b.onclick = run(() => send(sid, { status: b.dataset.tst })));
    const sc = $('[data-tsc]', q); if (sc) sc.onchange = run(() => send(sid, { score: sc.value === '' ? null : +sc.value }));
    const hw = $('[data-thw]', q); if (hw) hw.onchange = run(() => send(sid, { homework: hw.value === '' ? null : hw.value === '1' }));
    const nt = $('[data-tnote]', q); if (nt) nt.onclick = () => tNoteDialog(s, d.date, s.mark);
    const cl = $('[data-tclr]', q); if (cl) cl.onclick = run(async () => { await api('POST', '/api/teaching/marks/clear', { student_id: sid, day: d.date }); await tReload(); });
  });
}

function tNoteDialog(s, day, m, after) {
  modal(`<h2>Урок ${fd(day)}</h2><p class="sub">${esc(s.name)}</p><form id="tnf" style="display:grid;gap:10px">
    <label class="f">Тема урока<input type="text" name="topic" maxlength="300" value="${esc(m ? m.topic : '')}" placeholder="например: Иероглифы 1–20, тоны"></label>
    <label class="f">Комментарий<textarea name="note" rows="3" maxlength="1000" placeholder="что важно знать о занятии">${esc(m ? m.note : '')}</textarea></label>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#tnf', el).onsubmit = run(async e => {
      e.preventDefault(); const f = new FormData(e.target);
      await api('POST', '/api/teaching/marks', { student_id: s.id, day, topic: f.get('topic'), note: f.get('note') });
      close(); toast('Сохранено'); after ? after() : tReload();
    });
  });
}

// отметить сразу нескольких учеников или всю группу — за день или период
function tBulkDialog({ ids, group }) {
  const d = S.teachData;
  modal(`<h2>${group ? 'Урок группы «' + esc(group.name) + '»' : 'Отметить ' + tStudents(ids.length)}</h2>
    <form id="tbf" style="display:grid;gap:10px">
      <div class="row" style="flex-wrap:nowrap"><label class="f">С<input type="date" name="from" value="${d.date}" max="${today()}" required></label><label class="f">По<input type="date" name="to" value="${d.date}" max="${today()}" required></label></div>
      <label class="f">Отметка<select name="status">${T_ST.map(([k, , t]) => `<option value="${k}">${t}</option>`).join('')}</select></label>
      <label class="f">Тема урока (необязательно)<input type="text" name="topic" maxlength="300"></label>
      <label class="row" style="gap:6px"><input type="checkbox" name="weekdays" checked> Только будни (пн–пт)</label>
      <label class="row" style="gap:6px"><input type="checkbox" name="overwrite"> Заменить уже стоящие отметки</label>
      <p class="sub" style="margin:0">Уже стоящие отметки по умолчанию не меняются. Оценки и ДЗ потом поставь каждому в списке.</p>
      <div class="row"><button class="btn p">Отметить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#tbf', el).onsubmit = run(async e => {
      e.preventDefault(); const f = new FormData(e.target);
      const body = { from: f.get('from'), to: f.get('to'), status: f.get('status'), topic: f.get('topic'), weekdays: !!f.get('weekdays'), overwrite: !!f.get('overwrite') };
      if (group) body.group_id = group.id; else body.ids = ids;
      const r = await api('POST', '/api/teaching/marks/bulk', body);
      close(); toast(`Новых отметок: ${r.added}, изменено: ${r.changed}`); tState().sel.clear(); tReload();
    });
  });
}

// ---------- карточка ученика ----------

async function tCard(id, tab = 'info', month) {
  const c = await api('GET', `/api/teaching/students/${id}`);
  let closeFn = null;
  closeFn = modal('<div id="tCardBox"></div>', (el, close) => { el.classList.add('twide'); tCardDraw(el, c, tab, month || tState().month, close); });
  return closeFn;
}

function tCardDraw(el, c, tab, month, close) {
  const d = S.teachData || {}, isDir = fullRole(S.me.role), s = c.student, st = s.stats;
  const tabs = [['info', 'Сведения'], ['journal', 'Журнал уроков'], ['reports', `Отчёты (${c.reports.length})`], ['history', 'История учителей']];
  const again = (t = tab, m = month) => api('GET', `/api/teaching/students/${s.id}`).then(nc => { c = nc; tCardDraw(el, c, t, m, close); });
  const kv = (k, v) => v ? `<span>${k}</span><span>${v}</span>` : '';
  let body = '';
  if (tab === 'info') {
    body = `<div class="tkv">${kv('Программа', esc(s.program))}${kv('Уровень', esc(s.level))}${kv('Группа', esc(s.group))}
      ${kv('Учитель', s.teacher_id ? esc(s.teacher) : `<span class="tag warn">не назначен</span>${s.ext_teacher ? ' <span class="sub">в Бугмашине: ' + esc(s.ext_teacher) + '</span>' : ''}`)}
      ${kv('Начало', fd(s.start_date))}${kv('Завершение', fd(s.end_date))}${kv('Расписание', esc(s.schedule))}${kv('План уроков в месяц', String(s.plan))}
      ${kv('Телефон ученика', esc(s.phone))}${kv('Родитель', esc([s.parent_name, s.parent_phone].filter(Boolean).join(', ')))}${kv('Заметки', esc(s.notes).replace(/\n/g, '<br>'))}
      ${kv('Откуда', [s.deal_id ? 'из сделки 4+1 в «Продажах»' : '', s.imported ? 'перенесён из Бугмашины' : ''].filter(Boolean).join(', '))}</div>
      <h3 style="margin:16px 0 8px">За всё время</h3>
      <div class="tiles"><div class="tile"><span class="sub">Уроков</span><b>${st.total}</b><span class="sub">был ${st.present}, опоздал ${st.late}, ув. ${st.excused}, не был ${st.absent}</span></div>
        <div class="tile"><span class="sub">Посещаемость</span><b>${st.total ? st.att + '%' : '—'}</b></div><div class="tile"><span class="sub">Ср. оценка</span><b>${st.avg == null ? '—' : st.avg}</b></div>
        <div class="tile"><span class="sub">ДЗ выполнено</span><b>${tPct(st.hw)}</b></div><div class="tile ${T_RISK[s.risk] || ''}"><span class="sub">Состояние</span><b style="font-size:18px">${esc(c.risk_names[s.risk])}</b></div></div>`;
  } else if (tab === 'journal') {
    const [y, mo] = month.split('-').map(Number), first = new Date(y, mo - 1, 1), dim = new Date(y, mo, 0).getDate(), lead = (first.getDay() + 6) % 7;
    const by = {}; c.marks.forEach(m => by[m.day] = m);
    const inMonth = c.marks.filter(m => m.day.startsWith(month)), td = today(), sel = el.dataset.tday && el.dataset.tday.startsWith(month) ? el.dataset.tday : '';
    let cells = T_WD.map(w => `<div class="h">${w}</div>`).join('') + '<div></div>'.repeat(lead);
    for (let i = 1; i <= dim; i++) {
      const iso = `${month}-${pad(i)}`, m = by[iso];
      cells += `<button data-tday="${iso}" class="${m ? m.status : ''} ${iso === td ? 'today' : ''} ${iso > td ? 'fut' : ''} ${iso === sel ? 'sel' : ''}" title="${fd(iso)}${m ? ' · ' + esc(c.mark_names[m.status]) : ''}">${i}</button>`;
    }
    const sm = sel ? by[sel] : null;
    const shift = n => { const x = new Date(y, mo - 1 + n, 1); return `${x.getFullYear()}-${pad(x.getMonth() + 1)}`; };
    body = `<div class="bar" style="margin:0"><div class="row"><button class="btn sm" data-tmon="${shift(-1)}">‹</button><b style="min-width:130px;text-align:center">${monthLabel(month)}</b><button class="btn sm" data-tmon="${shift(1)}">›</button></div>
        <div>Проведено за месяц: ${tPlan(inMonth.length, s.plan)}</div></div>
      <div class="tcal">${cells}</div>
      ${s.archived ? '<p class="sub">Ученик в архиве: отмечать нельзя.</p>' : sel ? `<div class="panel" style="padding:10px 12px"><b>${fd(sel)}</b> <span class="sub">${sm ? esc(c.mark_names[sm.status]) : 'нет отметки'}</span>
        <div class="row" style="margin-top:6px"><div class="tq">${T_ST.map(([k, l, t]) => `<button class="${sm && sm.status === k ? 'on ' + k : ''}" data-cst="${k}" title="${t}">${l}</button>`).join('')}${sm ? '<button data-cclr title="Снять отметку">✕</button>' : ''}</div>
        ${sm ? '<button class="btn sm" data-cnote>Тема и комментарий</button>' : ''}</div></div>` : '<p class="sub">Нажми на день, чтобы поставить или снять отметку. Оценку и ДЗ удобнее ставить в списке учеников.</p>'}
      <h3 style="margin:14px 0 8px">Все уроки</h3>
      <div class="tablewrap"><table><tr><th>Дата</th><th>Отметка</th><th class="n">Оценка</th><th>ДЗ</th><th>Тема</th><th>Комментарий</th></tr>
      ${c.marks.slice().reverse().map(m => `<tr><td>${fd(m.day)}</td><td><span class="tag ${{ present: 'ok', late: 'warn', excused: 'acc', absent: 'bad' }[m.status]}">${esc(c.mark_names[m.status])}</span></td><td class="n">${m.score == null ? '—' : m.score}</td>
        <td>${m.homework == null ? '—' : m.homework ? 'сделал' : 'не сделал'}</td><td>${esc(m.topic)}</td><td>${esc(m.note)}</td></tr>`).join('') || '<tr><td colspan="6" class="sub">Отметок пока нет</td></tr>'}</table></div>`;
  } else if (tab === 'reports') {
    const n = new Date(), ms = `${n.getFullYear()}-${pad(n.getMonth() + 1)}-01`;
    const fld = (k, l) => `<label class="f">${l}<textarea name="${k}" rows="2" maxlength="4000"></textarea></label>`;
    const show = (k, l, v) => v ? `<b>${l}</b><p>${esc(v)}</p>` : '';
    body = `<form id="trf" class="panel" style="display:grid;gap:8px"><h3>Новый отчёт</h3>
        <div class="row" style="flex-wrap:nowrap"><label class="f">Период с<input type="date" name="period_start" value="${ms}" required></label><label class="f">по<input type="date" name="period_end" value="${today()}" required></label><label class="f">Общая оценка 1–10<input type="number" name="score" min="1" max="10"></label></div>
        ${fld('summary', 'Посещаемость (сводка)')}${fld('achievements', 'Достижения')}${fld('weaknesses', 'Слабые стороны')}${fld('behavior', 'Поведение')}${fld('recommendations', 'Рекомендации')}
        <div class="row"><button class="btn p">Сохранить отчёт</button><span class="sub">Отчёты попадают в досье для родителей.</span></div></form>
      ${c.reports.map(r => `<div class="trep"><div class="bar" style="margin:0"><div><b style="display:inline;color:var(--ink);font-size:14px">${fd(r.period_start)} — ${fd(r.period_end)}</b>${r.score != null ? ` <span class="tag acc">${r.score}/10</span>` : ''}<br><span class="sub">${esc(r.author)} · ${fdt(r.created_at)}</span></div>
        ${isDir || r.mine ? `<button class="btn sm bad" data-rdel="${r.id}">Удалить</button>` : ''}</div>
        ${show('summary', 'Посещаемость', r.summary)}${show('a', 'Достижения', r.achievements)}${show('w', 'Слабые стороны', r.weaknesses)}${show('b', 'Поведение', r.behavior)}${show('r', 'Рекомендации', r.recommendations)}</div>`).join('') || '<p class="sub">Отчётов пока нет.</p>'}`;
  } else {
    body = `<div class="tablewrap"><table><tr><th>Когда</th><th>Был учитель</th><th>Стал учитель</th><th>Кто изменил</th><th>Причина</th></tr>
      ${c.log.map(l => `<tr><td>${fdt(l.at)}</td><td>${esc(l.old_teacher || '—')}</td><td>${esc(l.new_teacher || '—')}</td><td>${esc(l.by)}</td><td>${esc(l.reason)}</td></tr>`).join('') || '<tr><td colspan="5" class="sub">Учитель не менялся</td></tr>'}</table></div>`;
  }
  el.innerHTML = `<div class="bar" style="margin-bottom:6px"><div><h2 style="margin:0">${esc(s.name)}</h2><span class="sub">${esc([s.teacher_id ? 'учитель ' + s.teacher : 'без учителя', s.group, s.level].filter(Boolean).join(' · '))}</span> ${tRiskTag(s.risk, c.risk_names)}${s.archived ? ' <span class="tag">архив</span>' : ''}</div>
      <div class="row"><button class="btn sm" data-cedit>Изменить</button><button class="btn sm" data-cdos>Досье для печати</button><button class="btn sm" data-carch>${s.archived ? 'Вернуть из архива' : 'В архив'}</button>${isDir ? '<button class="btn sm bad" data-cdel>Удалить</button>' : ''}<button class="btn sm" data-close>Закрыть</button></div></div>
    <div class="tabs" style="margin:0 0 12px;padding:0">${tabs.map(([k, t]) => `<button data-ctab="${k}" class="${tab === k ? 'on' : ''}">${t}</button>`).join('')}</div>${body}`;
  $$('[data-ctab]', el).forEach(b => b.onclick = () => tCardDraw(el, c, b.dataset.ctab, month, close));
  $$('[data-tmon]', el).forEach(b => b.onclick = () => tCardDraw(el, c, tab, b.dataset.tmon, close));
  $$('[data-tday]', el).forEach(b => b.onclick = () => { if (b.classList.contains('fut')) return; el.dataset.tday = b.dataset.tday; tCardDraw(el, c, tab, month, close); });
  const day = el.dataset.tday;
  $$('[data-cst]', el).forEach(b => b.onclick = run(async () => { await api('POST', '/api/teaching/marks', { student_id: s.id, day, status: b.dataset.cst }); await again(); tReloadQuiet(); }));
  const cc = $('[data-cclr]', el); if (cc) cc.onclick = run(async () => { await api('POST', '/api/teaching/marks/clear', { student_id: s.id, day }); await again(); tReloadQuiet(); });
  const cn = $('[data-cnote]', el); if (cn) cn.onclick = () => tNoteDialog(s, day, c.marks.find(m => m.day === day), () => { again(); tReloadQuiet(); });
  $('[data-cedit]', el).onclick = () => tStudentForm(s, () => { again(); tReloadQuiet(); });
  $('[data-cdos]', el).onclick = run(() => tDossier(s.id));
  $('[data-carch]', el).onclick = run(async () => { await api('POST', '/api/teaching/archive', { ids: [s.id], archived: !s.archived }); toast(s.archived ? 'Ученик возвращён из архива' : 'Ученик в архиве'); await again(); tReloadQuiet(); });
  const del = $('[data-cdel]', el); if (del) del.onclick = run(async () => {
    if (!confirm(`Удалить ученика «${s.name}»? Он пропадёт из списков, уроки перестанут считаться в кредиты. Если ученик просто закончил учёбу — лучше «В архив».`)) return;
    await api('DELETE', `/api/teaching/students/${s.id}`); close(); toast('Ученик удалён'); tReload();
  });
  const rf = $('#trf', el); if (rf) rf.onsubmit = run(async e => {
    e.preventDefault(); const f = new FormData(e.target), o = Object.fromEntries(f.entries());
    o.score = o.score ? +o.score : null;
    await api('POST', `/api/teaching/students/${s.id}/reports`, o); toast('Отчёт сохранён'); await again('reports');
  });
  $$('[data-rdel]', el).forEach(b => b.onclick = run(async () => { if (!confirm('Удалить отчёт?')) return; await api('DELETE', `/api/teaching/reports/${b.dataset.rdel}`); await again('reports'); }));
}

// обновить список под карточкой, если он открыт
function tReloadQuiet() { if (S.view === 'teaching') tReload().catch(() => { }); }

// ---------- добавить и изменить ученика ----------

function tStudentForm(s, after) {
  const d = S.teachData || { groups: [], teachers: [] }, isDir = fullRole(S.me.role), v = s || { program: '4+1', start_date: today(), end_date: tAddMonths(today(), 6), plan: 12 };
  const inp = (k, l, type = 'text', extra = '') => `<label class="f">${l}<input type="${type}" name="${k}" value="${esc(v[k] ?? '')}" ${extra}></label>`;
  modal(`<h2>${s ? 'Изменить ученика' : 'Новый ученик'}</h2><form id="tsf" style="display:grid;gap:10px">
    ${inp('name', 'ФИО ученика', 'text', 'required maxlength="200"')}
    <div class="row" style="flex-wrap:nowrap">${inp('phone', 'Телефон ученика', 'tel')}${inp('program', 'Программа')}</div>
    <div class="row" style="flex-wrap:nowrap">${inp('parent_name', 'Родитель')}${inp('parent_phone', 'Телефон родителя', 'tel')}</div>
    <div class="row" style="flex-wrap:nowrap">${inp('level', 'Уровень', 'text', 'placeholder="HSK1, A0…"')}
      <label class="f">Группа<select name="group_id"><option value="0">без группы</option>${d.groups.filter(g => !g.archived || g.id === v.group_id).map(g => tOpt(g.id, v.group_id, g.name)).join('')}</select></label></div>
    ${inp('schedule', 'Расписание', 'text', 'placeholder="Пн/Ср/Пт 18:00"')}
    <div class="row" style="flex-wrap:nowrap">${inp('start_date', 'Начало', 'date')}${inp('end_date', 'Завершение', 'date')}</div>
    ${isDir ? `<div class="row" style="flex-wrap:nowrap"><label class="f">Учитель<select name="teacher_id"><option value="0">— не назначен —</option>${d.teachers.map(t => tOpt(t.id, v.teacher_id, t.name)).join('')}</select></label>
      ${inp('plan', 'План уроков в месяц', 'number', 'min="1" max="60"')}</div>${s ? '<label class="f">Причина смены учителя (если меняешь)<input type="text" name="reason" maxlength="300"></label>' : ''}` : ''}
    <label class="f">Заметки<textarea name="notes" rows="3" maxlength="2000">${esc(v.notes || '')}</textarea></label>
    ${isDir ? '<p class="sub" style="margin:0">Ученик, записанный в группу, переходит к учителю этой группы. Новых учителей добавляй в «Сотрудники» с должностью «Учитель».</p>' : ''}
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#tsf', el).onsubmit = run(async e => {
      e.preventDefault(); const f = Object.fromEntries(new FormData(e.target).entries());
      const body = { ...f, group_id: +f.group_id };
      if (isDir) { body.teacher_id = +f.teacher_id; body.plan = +f.plan || 12; if (s && (s.teacher_id || 0) === body.teacher_id) delete body.teacher_id; }
      if (s && body.group_id === (s.group_id || 0)) delete body.group_id;
      if (s) await api('PATCH', `/api/teaching/students/${s.id}`, body); else await api('POST', '/api/teaching/students', body);
      close(); toast(s ? 'Сохранено' : 'Ученик добавлен'); after ? after() : tReload();
    });
  });
}

// ---------- группы ----------

function tDrawGroups() {
  const d = S.teachData, isDir = d.is_dir;
  $('#tBody').innerHTML = `<p class="sub" style="margin:0 0 10px">Группа — ученики, которые занимаются вместе у одного учителя. «Урок группы» отмечает всех сразу; потом поправь отметки, оценки и ДЗ в списке учеников.</p>
    ${d.groups.map(g => `<div class="panel"><div class="bar" style="margin:0"><div><h3>${esc(g.name)}${g.archived ? ' <span class="tag">архив</span>' : ''}</h3>
      <span class="sub">${esc([g.level, g.schedule, isDir ? (g.teacher_id ? 'учитель ' + g.teacher : 'без учителя') : '', tStudents(g.count)].filter(Boolean).join(' · '))}</span>${g.note ? `<br><span class="sub">${esc(g.note)}</span>` : ''}</div>
      <div class="row">${g.archived ? '' : `<button class="btn sm p" data-glesson="${g.id}">Урок группы</button>`}<button class="btn sm" data-gopen="${g.id}">Уроки и ученики</button><button class="btn sm" data-gedit="${g.id}">Изменить</button>${isDir ? `<button class="btn sm bad" data-gdel="${g.id}">Удалить</button>` : ''}</div></div></div>`).join('')
      || '<p class="sub">Групп пока нет. Нажми «+ Группа».</p>'}`;
  const G = id => d.groups.find(g => g.id === +id);
  $$('[data-glesson]').forEach(b => b.onclick = () => tBulkDialog({ group: G(b.dataset.glesson) }));
  $$('[data-gedit]').forEach(b => b.onclick = () => tGroupForm(G(b.dataset.gedit)));
  $$('[data-gopen]').forEach(b => b.onclick = run(() => tGroupCard(G(b.dataset.gopen))));
  $$('[data-gdel]').forEach(b => b.onclick = run(async () => {
    const g = G(b.dataset.gdel);
    if (!confirm(`Удалить группу «${g.name}»? Ученики останутся, просто без группы. Отметки уроков сохранятся.`)) return;
    await api('DELETE', `/api/teaching/groups/${g.id}`); toast('Группа удалена'); tReload();
  }));
}

function tGroupForm(g) {
  const d = S.teachData, isDir = d.is_dir, v = g || {};
  modal(`<h2>${g ? 'Изменить группу' : 'Новая группа'}</h2><form id="tgf" style="display:grid;gap:10px">
    <label class="f">Название<input type="text" name="name" required maxlength="100" value="${esc(v.name || '')}" placeholder="HSK1 вечер"></label>
    <div class="row" style="flex-wrap:nowrap"><label class="f">Уровень<input type="text" name="level" maxlength="50" value="${esc(v.level || '')}"></label><label class="f">Расписание<input type="text" name="schedule" maxlength="200" value="${esc(v.schedule || '')}" placeholder="Пн/Ср/Пт 18:00"></label></div>
    ${isDir ? `<label class="f">Учитель<select name="teacher_id"><option value="0">— не назначен —</option>${d.teachers.map(t => tOpt(t.id, v.teacher_id, t.name)).join('')}</select></label>
      ${g ? '<p class="sub" style="margin:0">Если сменить учителя, все ученики группы перейдут к новому учителю (это запишется в историю каждого ученика).</p>' : ''}` : ''}
    <label class="f">Заметка<textarea name="note" rows="2" maxlength="1000">${esc(v.note || '')}</textarea></label>
    ${g ? `<label class="row" style="gap:6px"><input type="checkbox" name="archived" ${v.archived ? 'checked' : ''}> Группа закончила занятия (в архив)</label>` : ''}
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#tgf', el).onsubmit = run(async e => {
      e.preventDefault(); const f = Object.fromEntries(new FormData(e.target).entries());
      const body = { name: f.name, level: f.level, schedule: f.schedule, note: f.note };
      if (isDir) body.teacher_id = +f.teacher_id;
      if (g) body.archived = !!f.archived;
      if (g) await api('PATCH', `/api/teaching/groups/${g.id}`, body); else await api('POST', '/api/teaching/groups', body);
      close(); toast('Сохранено'); tReload();
    });
  });
}

async function tGroupCard(g) {
  const F = tState(), r = await api('GET', `/api/teaching/groups/${g.id}?period=${tPeriod(F)}`);
  modal(`<div class="bar"><div><h2 style="margin:0">${esc(g.name)}</h2><span class="sub">${esc([g.level, g.schedule, g.teacher].filter(Boolean).join(' · '))}</span></div><button class="btn sm" data-close>Закрыть</button></div>
    <h3 style="margin:6px 0 8px">Уроки ${F.all ? 'за всё время' : 'за ' + monthLabel(F.month)}: ${r.lessons.length}</h3>
    <div class="tablewrap"><table><tr><th>Дата</th><th>Тема</th><th class="n">Был</th><th class="n">Опоздал</th><th class="n">Уваж.</th><th class="n">Не был</th></tr>
    ${r.lessons.map(l => `<tr><td>${fd(l.day)}</td><td>${esc(l.topic || '—')}</td><td class="n">${l.present}</td><td class="n">${l.late}</td><td class="n">${l.excused}</td><td class="n">${l.absent}</td></tr>`).join('') || '<tr><td colspan="6" class="sub">Уроков за период нет</td></tr>'}</table></div>
    <h3 style="margin:14px 0 8px">Ученики</h3>
    <div class="tablewrap"><table><tr><th>Ученик</th><th>Уровень</th><th>Телефон</th></tr>
    ${r.students.map(s => `<tr><td><a href="#" data-gs="${s.id}">${esc(s.name)}</a>${s.archived ? ' <span class="tag">архив</span>' : ''}</td><td>${esc(s.level)}</td><td>${esc(s.phone)}</td></tr>`).join('') || '<tr><td colspan="3" class="sub">В группе нет учеников. Запиши их через «Изменить» в карточке ученика.</td></tr>'}</table></div>`, (el, close) => {
    el.classList.add('twide');
    $$('[data-gs]', el).forEach(a => a.onclick = e => { e.preventDefault(); close(); tCard(+a.dataset.gs); });
  });
}

// ---------- журнал учителя: выбрал учителя — видишь его учеников, группы, время и отметки за месяц ----------

async function tDrawJournal() {
  const F = tState(), d = S.teachData, isDir = d.is_dir;
  if (!F.jMonth) F.jMonth = thisMonth();
  if (isDir && !d.teachers.some(t => t.id === F.jt)) F.jt = d.teachers.length ? d.teachers[0].id : 0;
  const j = await api('GET', `/api/teaching/journal?teacher=${F.jt || 0}&month=${F.jMonth}`);
  if (S.view !== 'teaching' || F.tab !== 'journal' || !$('#tBody')) return;
  const cnt = id => d.students.filter(s => !s.archived && s.teacher_id === id).length;
  const pick = isDir ? `<div class="tj-pick"><span class="sub">Выбери учителя:</span><div class="chips">${d.teachers.map(t => `<button class="chip ${t.id === F.jt ? 'on' : ''}" data-jt="${t.id}"><span class="ava sm">${esc(initials(t.name))}</span>${esc(t.name)} <span class="tj-n">${cnt(t.id)}</span></button>`).join('')
    || '<span class="sub">Учителей пока нет. Заведи сотрудника с должностью «Учитель» в разделе «Сотрудники».</span>'}</div></div>` : '';
  if (!j.teacher) { $('#tBody').innerHTML = pick; tJournalBind(); return; }
  const studs = j.students, days = j.days, marked = studs.filter(s => s.total);
  const avg = marked.length ? Math.round(marked.reduce((a, s) => a + s.att, 0) / marked.length) : null;
  const wd = s => T_WD[(new Date(s + 'T00:00:00').getDay() + 6) % 7];
  const L = { present: 'П', late: 'О', excused: 'У', absent: 'Н' };
  const cell = (s, day) => {
    const m = (j.marks[s.id] || {})[day];
    if (!m) return '<td class="tj-c"></td>';
    const t = [j.mark_names[m.status], m.score != null ? 'оценка ' + m.score : '', m.topic, m.other ? 'урок вёл другой учитель' : ''].filter(Boolean).join(' · ');
    return `<td class="tj-c"><span class="tj-m ${m.status} ${m.other ? 'oth' : ''}" title="${esc(fd(day) + ': ' + t)}">${L[m.status] || '?'}</span></td>`;
  };
  // ученики по группам: сначала группы учителя, потом остальные
  const sec = [];
  for (const s of studs) { const k = s.group || 'Без группы'; let x = sec.find(y => y.k === k); if (!x) sec.push(x = { k, l: [] }); x.l.push(s); }
  const row = s => `<tr><td class="tj-st"><a href="#" data-js="${s.id}">${esc(s.name)}</a>${s.moved ? ' <span class="tag" title="Сейчас занимается у другого учителя">перешёл</span>' : ''}${s.level ? `<div class="sub">${esc(s.level)}</div>` : ''}</td>
    ${days.map(day => cell(s, day)).join('')}
    <td class="n">${s.present + s.late}</td><td class="n">${s.absent ? `<b style="color:var(--bad)">${s.absent}</b>` : 0}</td>
    <td class="n">${s.total ? `<span class="tag ${s.att >= 85 ? 'ok' : s.att >= 70 ? 'warn' : 'bad'}">${s.att}%</span>` : '<span class="sub">нет отметок</span>'}</td></tr>`;
  const grid = studs.length ? `<div class="tablewrap tj-grid"><table><tr><th>Ученик</th>${days.map(day => `<th class="tj-d" title="${esc(fd(day))}">${+day.slice(8)}<div class="sub">${wd(day)}</div></th>`).join('')}<th class="n">Был</th><th class="n">Пропустил</th><th class="n">Посещаемость</th></tr>
    ${sec.map(x => (sec.length > 1 || x.k !== 'Без группы' ? `<tr class="tj-g"><td colspan="${days.length + 4}">${esc(x.k)}</td></tr>` : '') + x.l.map(row).join('')).join('')}</table></div>
    ${days.length ? '' : '<p class="sub">В этом месяце уроки ещё не отмечали.</p>'}
    <div class="tj-leg"><span><span class="tj-m present">П</span> был</span><span><span class="tj-m late">О</span> опоздал</span><span><span class="tj-m excused">У</span> уважительная причина</span><span><span class="tj-m absent">Н</span> не был</span></div>`
    : `<div class="panel sub">У ${isDir ? 'этого учителя' : 'тебя'} пока нет учеников.</div>`;
  $('#tBody').innerHTML = `${pick}
    <div class="panel tj-head"><span class="ava big">${esc(initials(j.name || S.me.name))}</span><div style="flex:1;min-width:0"><h2 style="margin:0">${esc(j.name || S.me.name)}</h2><span class="sub">Учитель</span></div>
      <div class="row tj-mon"><button class="btn" id="tjPrev" title="Прошлый месяц">‹</button><b>${esc(monthLabel(F.jMonth))}</b><button class="btn" id="tjNext" title="Следующий месяц" ${F.jMonth >= thisMonth() ? 'disabled' : ''}>›</button></div></div>
    <div class="tiles">
      <div class="tile"><span class="sub">Учеников</span><b>${studs.filter(s => !s.moved).length}</b></div>
      <div class="tile"><span class="sub">Дней с уроками</span><b>${days.length}</b><span class="sub">за ${esc(monthLabel(F.jMonth))}</span></div>
      <div class="tile ok"><span class="sub">Уроков в зачёт</span><b>${j.credits}</b><span class="sub">для бонуса учителю</span></div>
      <div class="tile ${avg == null ? '' : avg >= 85 ? 'ok' : avg >= 70 ? 'warn' : 'bad'}"><span class="sub">Посещаемость</span><b>${avg == null ? '—' : avg + '%'}</b><span class="sub">в среднем по ученикам</span></div>
    </div>
    <h3 style="margin:14px 0 8px">Группы и время занятий</h3>
    <div class="tj-groups">${j.groups.map(g => `<button class="tj-gc" data-jg="${g.id}"><b>${esc(g.name)}</b><span>${ic('clock')} ${esc(g.schedule || 'время не указано')}</span><span class="sub">${esc([g.level, tStudents(g.count)].filter(Boolean).join(' · '))}</span></button>`).join('')
      || `<p class="sub" style="margin:0">Групп нет. ${isDir ? 'Группу и время занятий задают во вкладке «Группы и уроки».' : 'Создай группу во вкладке «Группы и уроки».'}</p>`}</div>
    <h3 style="margin:18px 0 8px">Журнал за ${esc(monthLabel(F.jMonth))}</h3>
    ${grid}`;
  tJournalBind();
  $('#tjPrev').onclick = () => { F.jMonth = tAddMonths(F.jMonth + '-01', -1).slice(0, 7); tDrawJournal(); };
  $('#tjNext').onclick = () => { F.jMonth = tAddMonths(F.jMonth + '-01', 1).slice(0, 7); tDrawJournal(); };
  $$('[data-js]').forEach(a => a.onclick = run(async e => { e.preventDefault(); await tCard(+a.dataset.js); }));
  $$('[data-jg]').forEach(b => b.onclick = run(() => tGroupCard(d.groups.find(g => g.id === +b.dataset.jg) || j.groups.find(g => g.id === +b.dataset.jg))));
}
function tJournalBind() {
  $$('[data-jt]').forEach(b => b.onclick = () => { tState().jt = +b.dataset.jt; tDrawJournal(); });
}

// ---------- учителя и уроки-кредиты (директор) ----------

async function tDrawTeachers() {
  const F = tState(), d = S.teachData, month = F.crMonth || d.month;
  // «Контролю учителей» — только таблица контроля, без денег учителей (ставка и суммы — у директора)
  const cr = d.watch ? null : await api('GET', `/api/teaching/credits?month=${month}`);
  if (S.view !== 'teaching' || F.tab !== 'teachers' || !$('#tBody')) return;
  const ctl = d.control || [];
  $('#tBody').innerHTML = `<h3 style="margin:0 0 8px">Контроль учителей · ${F.all ? 'за всё время' : monthLabel(F.month)}</h3>
    <div class="tablewrap"><table><tr><th>Учитель</th><th class="n">Учеников</th><th class="n">С отметками</th><th class="n">Без отметок</th><th class="n">Ср. посещ.</th><th class="n">Ср. оценка</th><th class="n">Требуют внимания</th><th>Последняя отметка</th><th class="n">Уроков-кредитов за ${monthLabel(d.month)}</th></tr>
    ${ctl.map(x => `<tr><td><a href="#" data-tt="${x.id}">${esc(x.name)}</a></td><td class="n">${x.total}</td><td class="n">${x.total - x.not_marked}</td><td class="n">${x.not_marked ? `<span class="tag warn">${x.not_marked}</span>` : 0}</td>
      <td class="n">${tPct(x.avg_att)}</td><td class="n">${x.avg_score == null ? '—' : x.avg_score}</td><td class="n">${x.attention ? `<span class="tag bad">${x.attention}</span>` : 0}</td><td>${x.last_fill ? fd(x.last_fill) : '—'}</td><td class="n"><b>${x.credits}</b></td></tr>`).join('')
      || '<tr><td colspan="9" class="sub">Учителей нет. Заведи учётку в «Сотрудники» с должностью «Учитель».</td></tr>'}</table></div>
    ${cr ? `    <div class="bar" style="margin:18px 0 8px"><h3>Уроки-кредиты за месяц</h3>
      <div class="row"><label class="f" style="width:180px">Месяц<input type="month" id="tCrM" value="${month}"></label></div></div>
    <div class="tablewrap"><table><tr><th>Учитель</th><th class="n">Учеников</th><th class="n">Уроков в зачёт</th><th class="n">По ставке ${money(cr.rate)} за урок</th></tr>
    ${cr.teachers.map(t => `<tr><td><details><summary>${esc(t.name || 'учётка удалена')}</summary><div class="sub" style="margin-top:6px">${t.students.map(x => `${esc(x.name)}: в зачёт ${x.counted} из плана ${x.plan}${x.done > x.counted ? ` (всего уроков ${x.done})` : ''}`).join('<br>')}</div></details></td>
      <td class="n">${t.students.length}</td><td class="n"><b>${t.credits}</b></td><td class="n">${money(t.amount)}</td></tr>`).join('') || `<tr><td colspan="4" class="sub">За ${monthLabel(month)} уроков нет</td></tr>`}</table></div>
    <div class="panel" style="max-width:720px;margin-top:14px"><h3>Как считается</h3>
      <ul class="sub" style="margin:6px 0 12px;padding-left:18px"><li>Урок проведён, если у ученика стоит отметка на эту дату (прогул и уважительная причина — тоже урок: учитель был на месте).</li>
      <li>У каждого ученика в зачёт идут первые уроки месяца по его плану (обычно 12). Недобор сгорает, перебор не оплачивается.</li>
      <li>Урок засчитывается тому учителю, кто его провёл. Если ученика передали другому учителю, прежний свои уроки не теряет.</li>
      <li>Сумма «по ставке» — подсказка для бонуса. В зарплату бонус директор вносит сам (как и в Бугмашине).</li></ul>
      <form id="tRate" class="row"><label class="f" style="width:240px">Ставка за урок, ₸ (14 000 ₸ за 12 уроков ≈ 1 167 ₸)<input type="number" name="rate" min="0" step="1" value="${cr.rate}"></label><button class="btn p">Сохранить</button></form></div>` : ''}`;
  if (!cr) { $$('[data-tt]').forEach(a => a.onclick = e => { e.preventDefault(); F.tab = 'list'; F.teacher = a.dataset.tt; F.status = 'active'; tDraw(); }); return; }
  $('#tCrM').onchange = e => { if (e.target.value) { F.crMonth = e.target.value; tDrawTeachers(); } };
  $$('[data-tt]').forEach(a => a.onclick = e => { e.preventDefault(); F.tab = 'list'; F.teacher = a.dataset.tt; F.status = 'active'; tDraw(); });
  $('#tRate').onsubmit = run(async e => { e.preventDefault(); await api('POST', '/api/teaching/rate', { rate: +e.target.rate.value || 0 }); toast('Ставка сохранена'); tDrawTeachers(); });
}

// ---------- досье для родителей (печать) ----------

async function tDossier(id) {
  const c = await api('GET', `/api/teaching/students/${id}/dossier`), s = c.student, st = s.stats;
  const e = esc, row = (k, v) => `<tr><th>${k}</th><td>${e(v || '—')}</td></tr>`;
  const marks = c.marks.map((m, i) => `<tr><td>${i + 1}</td><td>${fd(m.day)}</td><td>${e(c.mark_names[m.status])}</td><td>${m.score == null ? '—' : m.score}</td><td>${m.homework == null ? '—' : m.homework ? '✓' : '✕'}</td><td>${e([m.topic, m.note].filter(Boolean).join(' · ') || '—')}</td></tr>`).join('');
  const reps = c.reports.map(r => `<div class="rep"><b>${fd(r.period_start)} — ${fd(r.period_end)}${r.score != null ? ` · оценка ${r.score}/10` : ''}</b>
    ${[['Посещаемость', r.summary], ['Достижения', r.achievements], ['Слабые стороны', r.weaknesses], ['Поведение', r.behavior], ['Рекомендации', r.recommendations]].filter(x => x[1]).map(([k, v]) => `<p><i>${k}:</i> ${e(v)}</p>`).join('')}</div>`).join('');
  const html = `<!doctype html><html lang="ru"><head><meta charset="utf-8"><title>Досье ${e(s.name)}</title><style>
    @page{size:A4;margin:14mm 12mm}body{font-family:Arial,sans-serif;font-size:11pt;color:#0f172a;margin:0}
    .top{display:flex;justify-content:space-between;border-bottom:3px solid #0f172a;padding-bottom:8px;margin-bottom:14px}.top b{letter-spacing:.12em}
    h1{font-size:22pt;margin:0 0 4px}h2{font-size:12pt;text-transform:uppercase;letter-spacing:.1em;border-bottom:1px solid #ddd;padding-bottom:4px;margin:18px 0 8px}
    table{border-collapse:collapse;width:100%}th,td{text-align:left;padding:5px 6px;border-bottom:1px solid #e5e7eb;vertical-align:top;font-size:10pt}
    .info th{width:38%;color:#6b7280;font-weight:normal}.log th{background:#f1f5f9}
    .stats{display:flex;gap:10px}.stats div{flex:1;border:1px solid #e5e7eb;border-left:3px solid #0f172a;padding:8px 10px}.stats b{display:block;font-size:18pt}
    .rep{border:1px solid #e5e7eb;border-left:3px solid #0f172a;padding:8px 10px;margin-bottom:8px;page-break-inside:avoid}.rep p{margin:4px 0;white-space:pre-wrap}
    .sign{margin-top:24px;display:flex;justify-content:space-between;font-size:10pt;color:#475569}</style></head><body>
    <div class="top"><b>${e((c.company || 'Qoldau Study').toUpperCase())}</b><span>Досье ученика · ${fd(today())}</span></div>
    <h1>${e(s.name)}</h1><div>${e([s.program && 'Программа ' + s.program, s.level && 'уровень ' + s.level, s.teacher_id && 'учитель ' + s.teacher].filter(Boolean).join(' · '))}</div>
    <h2>Общие сведения</h2><table class="info">${row('Программа', s.program)}${row('Уровень', s.level)}${row('Группа', s.group)}${row('Начало', fd(s.start_date))}${row('Завершение', fd(s.end_date))}${row('Расписание', s.schedule)}
      ${row('Преподаватель', s.teacher_id ? s.teacher : '')}${row('Телефон ученика', s.phone)}${row('Родитель', [s.parent_name, s.parent_phone].filter(Boolean).join(', '))}</table>
    <h2>Итоги</h2><div class="stats"><div>Посещаемость<b>${st.total ? st.att + '%' : '—'}</b></div><div>Всего уроков<b>${st.total}</b></div><div>Средняя оценка<b>${st.avg == null ? '—' : st.avg}</b></div><div>Домашние задания<b>${tPct(st.hw)}</b></div></div>
    <p>Был на уроке: ${st.present}, опоздал: ${st.late}, уважительная причина: ${st.excused}, пропустил: ${st.absent}.</p>
    <h2>Журнал уроков</h2><table class="log"><tr><th>№</th><th>Дата</th><th>Отметка</th><th>Оценка</th><th>ДЗ</th><th>Тема / комментарий</th></tr>${marks || '<tr><td colspan="6">Отметок пока нет</td></tr>'}</table>
    <h2>Отчёты преподавателя</h2>${reps || '<p>Письменных отчётов пока нет.</p>'}
    <div class="sign"><span>С уважением, ${e(s.teacher_id ? s.teacher : 'преподаватель ' + (c.company || 'Qoldau Study'))}</span><span>Сформировал: ${e(c.me)}, ${fd(today())}</span></div></body></html>`;
  const f = document.createElement('iframe');
  f.style.cssText = 'position:fixed;right:0;bottom:0;width:0;height:0;border:0';
  document.body.appendChild(f);
  const doc = f.contentDocument; doc.open(); doc.write(html); doc.close();
  setTimeout(() => { try { f.contentWindow.focus(); f.contentWindow.print(); } catch (err) { toast('Печать не открылась: ' + err.message, true); } setTimeout(() => f.remove(), 60000); }, 300);
  toast('Открылось окно печати: можно распечатать или сохранить в PDF');
}

// ---------- перенос из Бугмашины (директор) ----------

function tImportDialog() {
  let files = [];
  modal(`<h2>Перенос обучения из Бугмашины</h2>
    <p>В Бугмашине обучение хранится в отдельных таблицах. Выгрузи их в CSV (Supabase → Table editor → таблица → Export → CSV) и выбери все файлы сразу:</p>
    <ul class="sub" style="padding-left:18px;margin:4px 0 10px"><li><b>language_students</b> — ученики</li><li><b>language_attendance</b> — отметки уроков</li><li><b>language_student_reports</b> — отчёты учителей</li>
      <li><b>language_student_teacher_log</b> — смены учителей</li><li><b>user_profiles</b> или <b>employees</b> — чтобы узнать имена учителей (почта не сохраняется)</li></ul>
    <p class="sub">Сначала программа покажет, что будет перенесено, и ничего не запишет. Учителя находятся по ФИО среди сотрудников с должностью «Учитель». Кого нет — ученики останутся без учителя; заведи учётку и перенеси ещё раз, учитель назначится сам. Повтор не создаёт дублей. Саму Бугмашину перенос не меняет.</p>
    <div class="row"><label class="btn p upl">Выбрать файлы<input type="file" id="tbFile" accept=".csv" multiple></label><span class="sub" id="tbName"></span></div>
    <div id="tbRes" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.classList.add('twide');
    const send = async commit => {
      const fdata = new FormData(); files.forEach(f => fdata.append('file', f)); if (commit) fdata.append('commit', '1');
      const r = await fetch('/api/teaching/import', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fdata, credentials: 'same-origin' });
      const res = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(res.error || 'Не получилось прочитать файлы');
      return res;
    };
    $('#tbFile', el).onchange = run(async ev => {
      files = [...ev.target.files]; ev.target.value = ''; if (!files.length) return;
      $('#tbName', el).textContent = `${files.length} ${plural(files.length, 'файл', 'файла', 'файлов')} · читаю…`;
      const r = await send(false).finally(() => { $('#tbName', el).textContent = files.map(f => f.name).join(', '); });
      const n = r.students_new + r.marks_new + r.reports_new + r.log_new + r.students_joined;
      $('#tbRes', el).innerHTML = `<div class="tiles">
          <div class="tile ok"><span class="sub">Учеников</span><b>${r.students_new}</b><span class="sub">новых из ${r.students}${r.students_joined ? `, ещё ${r.students_joined} совпали с учениками из сделок` : ''}</span></div>
          <div class="tile ok"><span class="sub">Отметок уроков</span><b>${r.marks_new}</b><span class="sub">новых из ${r.marks}</span></div>
          <div class="tile"><span class="sub">Отчётов</span><b>${r.reports_new}</b><span class="sub">новых из ${r.reports}</span></div>
          <div class="tile"><span class="sub">Смен учителя</span><b>${r.log_new}</b><span class="sub">новых из ${r.log}</span></div></div>
        <p class="sub">Узнаны файлы: ${r.files.map(esc).join('; ') || '—'}${r.students_deal ? `. Связано со сделками в «Продажах»: ${r.students_deal}` : ''}</p>
        ${r.unknown.length ? `<div class="banner warn">Не похожи на таблицы обучения (пропущены): ${r.unknown.map(esc).join(', ')}</div>` : ''}
        ${r.marks_orphan ? `<div class="banner warn">Отметок без ученика: ${r.marks_orphan}. Добавь в загрузку файл language_students.</div>` : ''}
        ${r.teachers_matched.length ? `<p class="sub">Учителя найдены в Qoldau: ${r.teachers_matched.map(esc).join(', ')}</p>` : ''}
        ${r.teachers_unmatched.length ? `<div class="banner warn">Нет учётки в Qoldau (ученики будут без учителя): ${r.teachers_unmatched.map(esc).join(', ')}</div>` : ''}
        <button class="btn p" id="tbGo" ${n ? '' : 'disabled'}>Перенести</button>${n ? '' : ' <span class="sub">Всё уже перенесено</span>'}`;
      $('#tbGo', el).onclick = run(async () => {
        $('#tbGo', el).disabled = true;
        const res = await send(true).catch(err => { $('#tbGo', el).disabled = false; throw err; });
        close(); toast(`Перенесено: учеников ${res.students_new + res.students_joined}, отметок ${res.marks_new}, отчётов ${res.reports_new}`); tReload();
      });
    });
  });
}

VIEWS.teaching = viewTeaching;
// у учителя нет доски «Мои студенты»: вместо неё сразу открываются его ученики
{
  const viewMine0 = VIEWS.mine;
  VIEWS.mine = () => S.me && S.me.role === 'teacher' ? (S.view = 'teaching', render()) : viewMine0();
}
