'use strict';
// Библиотека документов (перенос раздела «Документы» из Бугмашины).
// Документы те же, что в карточке студента: здесь их можно найти, проверить, отметить сроки,
// посмотреть пакеты для поступления и журнал. Скачать нельзя — только просмотр с водяным знаком
// (скачивание и архив ZIP — только у директора).

const DL_TAB = [['studs', 'Студенты'], ['docs', 'Все документы'], ['packs', 'Пакеты по студентам'], ['log', 'Журнал']];
const DL_STATUS_CLS = { '': '', review: 'warn', accepted: 'ok', needs_fix: 'bad', rejected: 'bad' };
const DL_EXP = { soon: ['warn', 'истекает'], expired: ['bad', 'просрочен'], ok: ['ok', 'действует'] };

function dlState() {
  return S.dl || (S.dl = { tab: 'studs', sq: '', sflag: '', q: '', slot: '', group: '', status: '', exp: '', owner: '', all: '', dup: '', offset: 0, pack: '', flag: '', pq: '', archive: '', logOff: 0 });
}
const dlStatusTag = (d, meta) => `<span class="tag ${DL_STATUS_CLS[d.status] || ''}">${esc((meta.statuses.find(x => x.key === d.status) || {}).title || d.status)}</span>`;
const dlExpTag = d => d.exp && DL_EXP[d.exp] ? `<span class="tag ${DL_EXP[d.exp][0]}">${DL_EXP[d.exp][1]}</span>` : '';

async function viewDocLib() {
  const F = dlState();
  const isDir = fullRole(S.me.role);
  $('#main').innerHTML = `<div class="bar"><div><h1>Документы</h1></div>
    <div class="row">${isDir ? '<button class="btn" id="dlImp">Перенести из Бугмашины</button>' : ''}</div></div>
    <div class="tabs" style="margin-bottom:12px;padding:0">${DL_TAB.map(([k, t]) => `<button data-dlt="${k}" class="${F.tab === k ? 'on' : ''}">${t}</button>`).join('')}</div>
    <div id="dlBody"><p class="sub">Загрузка…</p></div>`;
  $$('[data-dlt]').forEach(b => b.onclick = () => { F.tab = b.dataset.dlt; viewDocLib(); });
  if ($('#dlImp')) $('#dlImp').onclick = () => dlImportDialog();
  if (F.tab === 'studs') return dlStuds();
  if (F.tab === 'packs') return dlPacks();
  if (F.tab === 'log') return dlLog();
  return dlDocs();
}

async function dlDocs() {
  const F = dlState(), isDir = fullRole(S.me.role);
  const keys = ['q', 'slot', 'group', 'status', 'exp', 'owner', 'all', 'dup', 'offset'];
  const qs = new URLSearchParams(keys.filter(k => F[k] !== '' && F[k] !== 0).map(k => [k, F[k]]));
  const d = await api('GET', '/api/doclib?' + qs);
  const m = d.meta, c = d.counts;
  const tile = (cls, name, n, ch, sub = '') => `<div class="tile ${n ? cls : ''}" data-dlf='${JSON.stringify(ch)}' style="cursor:pointer" title="Показать"><span class="sub">${name}</span><b>${n}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
  const tiles = tile('', 'Документов', c.total, {}, 'актуальные версии')
    + tile('warn', 'Нужна проверка', c.check, { status: 'check' }, 'загружены или на проверке')
    + tile('bad', 'Нужно исправить', c.needs_fix, { status: 'needs_fix' })
    + tile('bad', 'Отклонено', c.rejected, { status: 'rejected' })
    + tile('bad', 'Просрочено', c.expired, { exp: 'expired' })
    + tile('warn', 'Истекает', c.soon, { exp: 'soon' }, 'паспорт — меньше 1,5 лет')
    + (isDir ? tile('warn', 'Без студента', c.none, { owner: 'none' }, 'закрепи за студентом') : '')
    + (c.dup ? tile('warn', 'Одинаковые файлы', c.dup, { dup: '1' }) : '');
  const opt = (v, cur, label) => `<option value="${esc(v)}" ${String(v) === String(cur) ? 'selected' : ''}>${esc(label)}</option>`;
  const u = d.understood, uparts = [];
  if (F.q && (u.slot && u.slot !== F.slot || u.status && u.status !== F.status || u.exp && u.exp !== F.exp || u.owner && u.owner !== F.owner || u.dup && !F.dup)) {
    if (u.slot && u.slot !== F.slot) uparts.push('тип «' + (m.slots.find(x => x.key === u.slot) || {}).title + '»');
    if (u.status && u.status !== F.status) uparts.push(u.status === 'check' ? 'нужна проверка' : '«' + ((m.statuses.find(x => x.key === u.status) || {}).title || u.status) + '»');
    if (u.exp && u.exp !== F.exp) uparts.push(u.exp === 'soon' ? 'истекает' : 'просрочен');
    if (u.owner === 'none') uparts.push('без студента');
    if (u.dup) uparts.push('одинаковые файлы');
    if (u.q) uparts.push('текст «' + u.q + '»');
  }
  const owner = F.owner && F.owner !== 'none' ? d.rows[0] && d.rows[0].student_id === +F.owner ? d.rows[0].student : 'студент №' + F.owner : '';
  const rows = d.rows.map(x => `<tr data-dld="${x.id}" style="cursor:pointer">
      <td>${x.student_id ? `<b>${esc(x.student)}</b>${x.archived ? ' <span class="tag">архив</span>' : ''}` : '<span class="tag warn">без студента</span>'}</td>
      <td><b>${esc(x.slot_title)}</b>${x.current ? '' : ' <span class="tag">старая версия</span>'}${x.dup ? ' <span class="tag warn">одинаковый файл</span>' : ''}<br><span class="sub">${esc(x.title ? x.title + ' · ' : '')}${esc(x.name)} · v${x.version}</span></td>
      <td>${dlStatusTag(x, m)}${x.checked && x.status ? `<br><span class="sub">${esc(x.checked)}${x.checked_at ? ', ' + fd(x.checked_at) : ''}</span>` : ''}${x.status_note ? `<br><span class="sub">${esc(x.status_note)}</span>` : ''}</td>
      <td>${x.until ? fd(x.until) + ' ' + dlExpTag(x) : '<span class="sub">—</span>'}</td>
      <td class="sub">${esc(x.by || '')}<br>${fdt(x.at)}</td></tr>`).join('');
  const pager = d.total > 100 ? `<div class="row" style="margin-top:8px"><span class="sub">Показаны ${d.offset + 1}–${Math.min(d.offset + 100, d.total)} из ${d.total}</span>
      ${d.offset > 0 ? '<button class="btn sm" id="dlPrev">‹ Назад</button>' : ''}${d.offset + 100 < d.total ? '<button class="btn sm" id="dlNext">Дальше ›</button>' : ''}</div>` : '';
  $('#dlBody').innerHTML = `<div class="tiles">${tiles}</div>
    <form id="dlF" class="row" style="margin:12px 0;flex-wrap:wrap">
      <input type="text" name="q" value="${esc(F.q)}" placeholder="ФИО, файл или слова: «паспорт просрочен», «на проверке»" style="width:330px">
      <select name="slot" style="width:210px"><option value="">Все типы</option>${m.slots.map(s => opt(s.key, F.slot, s.title)).join('')}</select>
      <select name="group" style="width:170px"><option value="">Все группы</option>${m.groups.map(g => opt(g.key, F.group, g.title)).join('')}</select>
      <select name="status" style="width:170px"><option value="">Любой статус</option>${opt('check', F.status, 'Нужна проверка')}${m.statuses.map(s => opt(s.key || 'new', F.status, s.title)).join('')}</select>
      <select name="exp" style="width:150px"><option value="">Любой срок</option>${opt('any', F.exp, 'Истекает или просрочен')}${opt('soon', F.exp, 'Истекает')}${opt('expired', F.exp, 'Просрочен')}</select>
      <label class="chk" style="margin:0"><input type="checkbox" name="all" ${F.all ? 'checked' : ''}> старые версии</label>
      <button class="btn">Показать</button><button type="button" class="btn" id="dlReset">Сбросить</button></form>
    ${uparts.length ? `<p class="sub" style="margin:-4px 0 10px">Понял запрос так: ${uparts.map(esc).join(' · ')}</p>` : ''}
    ${owner ? `<div class="banner">Документы студента: <b>${esc(owner)}</b>. <a href="#" id="dlAllSt">Показать всех</a></div>` : ''}
    ${F.owner === 'none' ? '<div class="banner warn">Документы без студента: перенесены из Бугмашины, а студент в Qoldau не нашёлся. Открой документ и закрепи его за студентом. Сотрудники их не видят.</div>' : ''}
    <div class="tablewrap"><table><tr><th>Студент</th><th>Документ</th><th>Статус</th><th>Действует до</th><th>Загрузил</th></tr>
    ${rows || `<tr><td colspan="5" class="sub">${c.total ? 'По этому фильтру документов нет. Нажми «Сбросить».' : 'Документов пока нет. Они появятся, когда сотрудники загрузят их в карточках студентов.'}</td></tr>`}</table></div>${pager}`;
  const go = ch => { Object.assign(F, { offset: 0 }, ch); dlDocs(); };
  $$('[data-dlf]').forEach(t => t.onclick = () => go({ q: '', slot: '', group: '', status: '', exp: '', owner: '', dup: '', ...JSON.parse(t.dataset.dlf) }));
  $('#dlF').onsubmit = e => { e.preventDefault(); const f = new FormData(e.target); go({ q: (f.get('q') || '').trim(), slot: f.get('slot'), group: f.get('group'), status: f.get('status'), exp: f.get('exp'), all: f.get('all') ? '1' : '' }); };
  $('#dlReset').onclick = () => go({ q: '', slot: '', group: '', status: '', exp: '', owner: '', all: '', dup: '' });
  if ($('#dlAllSt')) $('#dlAllSt').onclick = e => { e.preventDefault(); go({ owner: '' }); };
  if ($('#dlPrev')) $('#dlPrev').onclick = () => { F.offset = Math.max(0, d.offset - 100); dlDocs(); };
  if ($('#dlNext')) $('#dlNext').onclick = () => { F.offset = d.offset + 100; dlDocs(); };
  $$('[data-dld]').forEach(r => r.onclick = () => dlDocDialog(+r.dataset.dld));
}

// Просмотр через общий просмотрщик карточки (водяной знак, без скачивания у сотрудников).
// viewDoc ищет документ в S.card.docs только в самом начале, поэтому подменяем список на одно мгновение.
function dlView(d) {
  const keep = S.card;
  S.card = { docs: [{ id: d.id, slot: d.slot, name: d.name, mime: d.mime, version: d.version }] };
  try { viewDoc(d.id); } finally { S.card = keep; }
}

async function dlDocDialog(id) {
  const isDir = fullRole(S.me.role);
  const [r, lg] = await Promise.all([api('GET', '/api/doclib/' + id), api('GET', '/api/doclib/log?doc=' + id)]);
  const d = r.doc, m = r.meta;
  const st = m.statuses;
  const statusForm = r.can_status ? `<form id="dlSt" class="grid2" style="margin-top:8px">
      <label class="f">Статус<select name="status">${st.map(s => `<option value="${s.key}" ${s.key === d.status ? 'selected' : ''}>${esc(s.title)}</option>`).join('')}</select></label>
      <label class="f">Что не так (обязательно для «Нужно исправить» и «Отклонён»)<input type="text" name="note" value="${esc(d.status_note)}" maxlength="1000"></label>
      <div class="row"><button class="btn p">Сохранить статус</button></div></form>
      ${r.self && !isDir ? '<p class="sub">Этот документ загрузил ты: принять или отклонить его может только другой сотрудник.</p>' : ''}`
    : '<p class="sub">Статус ставит сотрудник, который сейчас ведёт студента.</p>';
  const datesForm = r.can_dates ? `<form id="dlDt" class="row" style="margin-top:6px;flex-wrap:wrap">
      <label class="row sub" style="gap:4px">выдан <input type="date" name="issued" value="${esc(d.issued)}"></label>
      <label class="row sub" style="gap:4px">действует до <input type="date" name="expires" value="${esc(d.expires)}"></label>
      <button class="btn sm">Сохранить сроки</button></form>` : '';
  const vers = r.versions.length > 1 ? `<p class="sub" style="margin-top:8px">Версии: ${r.versions.map(v => v.id === d.id ? `<b>v${v.version}</b>` : `<a href="#" data-dlv="${v.id}">v${v.version} (${fd(v.at)})</a>`).join(' · ')}</p>` : '';
  const move = r.can_move ? `<div class="panel" style="margin-top:12px"><b>Разложить (видит только директор)</b>
      <form id="dlMv" class="grid2" style="margin-top:8px">
      <label class="f">Студент<select name="student_id" id="dlMvSt"><option value="0">— без студента —</option>${d.student_id ? `<option value="${d.student_id}" selected>${esc(d.student)}</option>` : ''}</select></label>
      <label class="f">Тип документа<select name="slot">${m.slots.map(s => `<option value="${s.key}" ${s.key === d.slot ? 'selected' : ''}>${esc(s.title)}${s.key === r.guess && s.key !== d.slot ? ' — подходит по имени файла' : ''}</option>`).join('')}</select></label>
      <label class="f" style="grid-column:1/-1">Название (необязательно)<input type="text" name="title" value="${esc(d.title)}" maxlength="200"></label>
      <div class="row"><button class="btn">Сохранить</button><button type="button" class="btn bad sm" id="dlDel" style="margin-left:auto">Удалить документ</button></div></form>
      ${r.guess && r.guess !== d.slot ? `<p class="sub">По имени файла похоже на «${esc((m.slots.find(x => x.key === r.guess) || {}).title)}».</p>` : ''}</div>` : '';
  const log = lg.rows.map(x => `<div class="cm"><span class="sub">${fdt(x.at)} · ${esc(x.who || '—')} · ${esc(x.action)}</span>${x.detail ? `<p>${esc(x.detail)}</p>` : ''}</div>`).join('') || '<p class="sub">Пока пусто</p>';
  modal(`<h2>${esc(d.slot_title)} — ${d.student_id ? esc(d.student) : 'без студента'}</h2>
    <p class="sub">${esc(d.title ? d.title + ' · ' : '')}${esc(d.name)} · версия ${d.version}${d.current ? '' : ' (не последняя)'} · ${esc(d.by)}, ${fdt(d.at)}</p>
    <div class="row"><button class="btn p" id="dlOpen">Открыть</button>${isDir ? `<a class="btn" href="/api/docs/${d.id}?dl=1">Скачать</a>` : ''}${d.student_id ? '<button class="btn" id="dlCard">Карточка студента</button>' : ''}<button class="btn" data-close style="margin-left:auto">Закрыть</button></div>
    <div class="panel" style="margin-top:12px"><b>Проверка</b> ${dlStatusTag(d, m)}${d.checked && d.status ? ` <span class="sub">проверил(а): ${esc(d.checked)}${d.checked_at ? ', ' + fdt(d.checked_at) : ''}</span>` : ''}
      ${d.status_note ? `<p>${esc(d.status_note)}</p>` : ''}${statusForm}</div>
    <div class="panel" style="margin-top:12px"><b>Срок действия</b> ${d.until ? fd(d.until) + ' ' + dlExpTag(d) : '<span class="sub">не указан</span>'}
      ${d.issued ? `<span class="sub"> · выдан ${fd(d.issued)}</span>` : ''}${datesForm}${vers}</div>
    ${move}
    <div class="panel" style="margin-top:12px"><b>Журнал и комментарии</b>
      <form id="dlNote" class="row" style="margin:8px 0"><input type="text" name="t" placeholder="Комментарий к документу: увидят все, кто видит документ" maxlength="2000" style="flex:1"><button class="btn sm">Добавить</button></form>
      <div style="max-height:260px;overflow:auto">${log}</div></div>`, (el, close) => {
    const again = () => { close(); dlDocDialog(id); refresh(); };
    const refresh = () => { if (S.view === 'doclib') viewDocLib(); };
    $('#dlOpen', el).onclick = () => dlView(d);
    if ($('#dlCard', el)) $('#dlCard', el).onclick = () => { close(); openStudent(d.student_id); };
    $$('[data-dlv]', el).forEach(a => a.onclick = e => { e.preventDefault(); close(); dlDocDialog(+a.dataset.dlv); });
    if ($('#dlSt', el)) $('#dlSt', el).onsubmit = run(async e => { e.preventDefault(); const f = new FormData(e.target); await api('POST', `/api/doclib/${id}/status`, { status: f.get('status'), note: f.get('note') }); toast('Статус сохранён'); again(); });
    if ($('#dlDt', el)) $('#dlDt', el).onsubmit = run(async e => { e.preventDefault(); const f = new FormData(e.target); await api('POST', `/api/doclib/${id}/dates`, { issued: f.get('issued'), expires: f.get('expires') }); toast('Сроки сохранены'); again(); });
    $('#dlNote', el).onsubmit = run(async e => { e.preventDefault(); const t = new FormData(e.target).get('t').trim(); if (!t) return; await api('POST', `/api/doclib/${id}/note`, { text: t }); again(); });
    if ($('#dlMv', el)) {
      api('GET', '/api/students').then(list => {
        const sel = $('#dlMvSt', el); if (!sel) return;
        sel.innerHTML = '<option value="0">— без студента —</option>' + list.sort((a, b) => a.name.localeCompare(b.name, 'ru')).map(s => `<option value="${s.id}" ${s.id === d.student_id ? 'selected' : ''}>${esc(s.name)}</option>`).join('');
      }).catch(() => { });
      $('#dlMv', el).onsubmit = run(async e => { e.preventDefault(); const f = new FormData(e.target); await api('POST', `/api/doclib/${id}/move`, { student_id: +f.get('student_id'), slot: f.get('slot'), title: f.get('title') }); toast('Сохранено'); again(); });
      $('#dlDel', el).onclick = () => modal(`<h2>Удалить документ?</h2><p>${esc(d.slot_title)} · ${esc(d.name)} · версия ${d.version}</p><p class="sub">Файл удалится насовсем (останется только в резервных копиях). Запись об удалении останется в журнале.</p>
        <div class="row"><button class="btn bad" id="dlDelOk">Удалить</button><button class="btn" data-close>Отмена</button></div>`, (el2, close2) => {
        $('#dlDelOk', el2).onclick = run(async () => { await api('DELETE', '/api/doclib/' + id); close2(); close(); toast('Документ удалён'); refresh(); });
      });
    }
  });
}

// ---------- студенты: список, нажал — вся информация и все документы студента ----------
async function dlStuds() {
  const F = dlState();
  const qs = new URLSearchParams(Object.entries({ flag: F.sflag, q: F.sq }).filter(([, v]) => v));
  const d = await api('GET', '/api/doclib/packs?' + qs);
  if (S.view !== 'doclib' || F.tab !== 'studs' || !$('#dlBody')) return;
  const c = d.counts;
  const chip = (k, t) => `<button class="chip ${F.sflag === k ? 'on' : ''}" data-dsf="${k}">${t} <span class="tj-n">${k ? c[k] : c.all}</span></button>`;
  $('#dlBody').innerHTML = `<div class="dls-top"><input type="search" id="dsQ" value="${esc(F.sq)}" placeholder="Найти студента по имени">
      <div class="chips">${chip('', 'Все')}${chip('incomplete', 'Не все документы')}${chip('fix', 'Нужно исправить')}${chip('expired', 'Просрочено')}${chip('ready', 'Всё готово')}</div></div>

    <div class="dls">${d.rows.map(r => {
      const pct = r.need ? Math.round(r.have / r.need * 100) : 100;
      const cls = r.ready ? 'ok' : r.fix || r.expired ? 'bad' : r.have < r.need ? 'warn' : 'ok';
      return `<button class="dls-row" data-dls="${r.id}"><span class="ava">${esc(initials(r.name))}</span>
        <span class="t"><b>${esc(r.name)}</b><span class="sub">${esc([r.stage, r.owner && r.owner !== r.stage ? r.owner : ''].filter(Boolean).join(' · '))}</span></span>
        <span class="dls-p"><span class="dls-bar"><i class="${cls}" style="width:${pct}%"></i></span><span class="sub">${r.ready ? 'все документы приняты' : `документов ${r.have} из ${r.need}`}</span></span>
        <span class="dls-t">${r.fix ? `<span class="tag bad">исправить: ${r.fix}</span>` : ''}${r.expired ? `<span class="tag bad">просрочено: ${r.expired}</span>` : ''}${r.soon ? `<span class="tag warn">истекает: ${r.soon}</span>` : ''}${r.ready ? '<span class="tag ok">готово</span>' : ''}</span>
        <span class="chev">›</span></button>`;
    }).join('') || '<div class="panel sub">Студентов не найдено.</div>'}</div>`;
  let tm;
  $('#dsQ').oninput = e => { clearTimeout(tm); tm = setTimeout(() => { F.sq = e.target.value.trim(); dlStuds().then(() => { const q = $('#dsQ'); if (q) { q.focus(); q.setSelectionRange(q.value.length, q.value.length); } }); }, 400); };
  $$('[data-dsf]').forEach(b => b.onclick = () => { F.sflag = b.dataset.dsf; dlStuds(); });
  $$('[data-dls]').forEach(b => b.onclick = run(() => dlStudent(+b.dataset.dls, d.rows.find(r => r.id === +b.dataset.dls))));
}

async function dlStudent(id, row = {}) {
  const isDir = fullRole(S.me.role);
  const d = await api('GET', '/api/students/' + id), s = d.student;
  const kv = (k, v) => v && v !== 'не назначен' ? `<div><span class="sub">${k}</span><b>${esc(v)}</b></div>` : '';
  const who = (n, p) => [n, p].filter(Boolean).join(', ');
  const keys = S.meta.slots.map(x => x.key).filter(k => d.docs.some(x => x.slot === k) || (slot(k).stage === 0 && (!slot(k).cond || s[slot(k).cond])))
    .sort((a, b) => d.docs.some(x => x.slot === b) - d.docs.some(x => x.slot === a)); // сначала то, что уже загружено;
  const have = keys.filter(k => d.docs.some(x => x.slot === k)).length;
  const tile = k => {
    const sl = slot(k), last = d.docs.find(x => x.slot === k);
    if (!last) return `<div class="dsd no"><span class="fi">—</span><b>${esc(sl.title)}</b><span class="sub">${sl.required && (!sl.cond || s[sl.cond]) ? 'ещё не загрузили' : 'необязательно'}</span></div>`;
    const ext = (last.name.split('.').pop() || '').slice(0, 4).toUpperCase();
    return `<button class="dsd" data-dsv="${last.id}" title="Открыть: ${esc(last.name)}"><span class="fi">${esc(ext || 'ФАЙЛ')}</span><b>${esc(sl.title)}</b><span class="sub">${fd(last.at)}${last.version > 1 ? ' · версия ' + last.version : ''}</span></button>`;
  };
  modal(`<div class="ucard-h"><span class="ava big">${esc(initials(s.name))}</span><div style="flex:1;min-width:0"><h2 style="margin:0">${esc(s.name)}</h2><p class="sub" style="margin:2px 0 0">${esc([row.stage, d.owner_name].filter(Boolean).join(' · '))}</p></div><button class="btn" data-close>✕</button></div>
    <h3 style="margin:16px 0 8px">Информация</h3>
    <div class="dsi">${kv('Телефон', s.phone)}${kv('Мама', who(s.mother_name, s.mother_phone))}${kv('Папа', who(s.father_name, s.father_phone))}${kv('Вуз', s.university)}${kv('Город', s.city)}${kv('Программа', s.program)}${kv('Набор', s.intake)}${kv('Пожелания', s.wish)}${kv('Ведёт', d.owner_name)}${kv('Собирает документы', d.collector_name)}${kv('Группа', d.group)}${kv('Дедлайн', s.deadline ? fd(s.deadline) : '')}</div>
    <h3 style="margin:18px 0 8px">Документы · ${have} из ${keys.length}</h3>
    <div class="dsds">${keys.map(tile).join('') || '<p class="sub">Документов пока нет.</p>'}</div>

    <div class="row" style="margin-top:14px"><button class="btn p" id="dsCard">Открыть карточку студента</button>${isDir ? `<a class="btn" href="/api/students/${id}/docs.zip">Скачать все документы (ZIP)</a>` : ''}<button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.classList.add('twide');
    $$('[data-dsv]', el).forEach(b => b.onclick = () => { const keep = S.card; S.card = d; try { viewDoc(+b.dataset.dsv); } finally { S.card = keep; } });
    $('#dsCard', el).onclick = () => { close(); openStudent(id); };
  });
}

async function dlPacks() {
  const F = dlState(), isDir = fullRole(S.me.role);
  const qs = new URLSearchParams(Object.entries({ pack: F.pack, flag: F.flag, q: F.pq, archive: F.archive }).filter(([, v]) => v));
  const d = await api('GET', '/api/doclib/packs?' + qs);
  const c = d.counts, packName = k => (d.meta.packs.find(p => p.key === k) || {}).title || k;
  const chip = (k, t) => `<button class="btn sm ${F.flag === k ? 'p' : ''}" data-dlflag="${k}">${t} <span class="sub">${c[k]}</span></button>`;
  $('#dlBody').innerHTML = `<p class="sub">Пакет «Китай» — это обязательные документы этапа «Сбор документов» (с учётом галочек «кандас» и «нет 18»), плюс приглашение и JW202. «Турция» — без мед. справки по форме КНР, прописки в Китае и JW202. «Готов» — все документы пакета приняты и не просрочены.</p>
    <div class="row" style="margin:10px 0;flex-wrap:wrap"><span class="sub">Пакет:</span>
      ${[['', 'по стране вуза'], ...d.meta.packs.map(p => [p.key, p.title])].map(([k, t]) => `<button class="btn sm ${F.pack === k ? 'p' : ''}" data-dlpack="${k}">${esc(t)}</button>`).join('')}
      <span class="sub" style="margin-left:10px">Показать:</span><button class="btn sm ${F.flag ? '' : 'p'}" data-dlflag="">все <span class="sub">${c.all}</span></button>
      ${chip('incomplete', 'неполный пакет')}${chip('fix', 'нужно исправить')}${chip('expired', 'просрочено')}${chip('soon', 'истекает')}${chip('ready', 'готов')}</div>
    <form id="dlPF" class="row" style="margin-bottom:10px"><input type="text" name="q" value="${esc(F.pq)}" placeholder="Поиск студента по ФИО" style="width:260px"><button class="btn">Найти</button>
      ${isDir ? `<label class="chk" style="margin:0 0 0 10px"><input type="checkbox" id="dlArch" ${F.archive ? 'checked' : ''}> архив</label>` : ''}</form>
    <div class="tablewrap"><table><tr><th>Студент</th><th>Пакет</th><th>Есть</th><th>Принято</th><th>Внимание</th><th>Не хватает</th>${isDir ? '<th></th>' : ''}</tr>
    ${d.rows.map(r => `<tr data-dlst="${r.id}" style="cursor:pointer"><td><b>${esc(r.name)}</b><br><span class="sub">${esc(r.stage)}${r.owner && r.owner !== r.stage ? " · " + esc(r.owner) : ""}</span></td>
      <td>${esc(packName(r.pack))}</td><td>${r.have} из ${r.need}</td>
      <td>${r.ready ? '<span class="tag ok">готов</span>' : `${r.accepted} из ${r.need}`}</td>
      <td>${r.fix ? `<span class="tag bad">исправить: ${r.fix}</span> ` : ''}${r.expired ? `<span class="tag bad">просрочено: ${r.expired}</span> ` : ''}${r.soon ? `<span class="tag warn">истекает: ${r.soon}</span>` : ''}</td>
      <td class="sub">${r.missing.map(esc).join(', ') || '—'}</td>
      ${isDir ? `<td><a class="btn sm" href="/api/students/${r.id}/docs.zip" data-zip title="Последние версии всех документов одним архивом">ZIP</a></td>` : ''}</tr>`).join('')
    || '<tr><td colspan="7" class="sub">Студентов по этому фильтру нет</td></tr>'}</table></div>`;
  $$('[data-dlpack]').forEach(b => b.onclick = () => { F.pack = b.dataset.dlpack; dlPacks(); });
  $$('[data-dlflag]').forEach(b => b.onclick = () => { F.flag = b.dataset.dlflag; dlPacks(); });
  $('#dlPF').onsubmit = e => { e.preventDefault(); F.pq = new FormData(e.target).get('q').trim(); dlPacks(); };
  if ($('#dlArch')) $('#dlArch').onchange = e => { F.archive = e.target.checked ? '1' : ''; dlPacks(); };
  $$('[data-zip]').forEach(a => a.onclick = e => e.stopPropagation());
  $$('[data-dlst]').forEach(r => r.onclick = () => { Object.assign(F, { tab: 'docs', owner: r.dataset.dlst, q: '', slot: '', group: '', status: '', exp: '', dup: '', offset: 0 }); viewDocLib(); });
}

async function dlLog() {
  const F = dlState();
  const d = await api('GET', '/api/doclib/log?offset=' + F.logOff);
  $('#dlBody').innerHTML = `<p class="sub">Кто и когда загрузил документ, поменял статус или сроки, оставил комментарий. Записи нельзя удалить.</p>
    <div class="tablewrap"><table><tr><th>Когда</th><th>Кто</th><th>Что сделал</th><th>Документ</th><th>Студент</th></tr>
    ${d.rows.map(x => `<tr ${x.doc ? `data-dld="${x.doc_id}" style="cursor:pointer"` : ''}><td class="sub">${fdt(x.at)}</td><td>${esc(x.who || '—')}</td><td>${esc(x.action)}${x.detail ? `<br><span class="sub">${esc(x.detail)}</span>` : ''}</td>
      <td>${esc(x.doc || 'удалён')}</td><td>${x.student_id ? esc(x.student) : '<span class="sub">без студента</span>'}</td></tr>`).join('') || '<tr><td colspan="5" class="sub">Пока пусто</td></tr>'}</table></div>
    ${d.total > 200 ? `<div class="row" style="margin-top:8px"><span class="sub">Записи ${d.offset + 1}–${Math.min(d.offset + 200, d.total)} из ${d.total}</span>
      ${d.offset > 0 ? '<button class="btn sm" id="dlLP">‹ Новее</button>' : ''}${d.offset + 200 < d.total ? '<button class="btn sm" id="dlLN">Старше ›</button>' : ''}</div>` : ''}`;
  $$('[data-dld]').forEach(r => r.onclick = () => dlDocDialog(+r.dataset.dld));
  if ($('#dlLP')) $('#dlLP').onclick = () => { F.logOff = Math.max(0, d.offset - 200); dlLog(); };
  if ($('#dlLN')) $('#dlLN').onclick = () => { F.logOff = d.offset + 200; dlLog(); };
}

// Перенос из Бугмашины: записи — из выгрузки таблицы documents, файлы — с флешки прямо на этом компьютере.
function dlImportDialog() {
  let file = null, audit = null;
  modal(`<h2>Перенос документов из Бугмашины</h2>
    <ol style="margin:0 0 10px 18px;padding:0;line-height:1.6">
      <li>Вставь флешку <b>в этот компьютер-сервер</b>. Сканы не отправляй через интернет, чат или мессенджеры.</li>
      <li>Выбери выгрузку таблицы <b>documents</b> (CSV или JSON). Если есть — и журнал <b>document_audit</b>.</li>
      <li>Впиши путь к папке или ZIP-архиву с файлами хранилища на флешке, например <code>E:\\documents</code>.</li>
      <li>Нажми «Проверить»: программа покажет, что найдено, и ничего не запишет.</li></ol>
    <div class="row"><label class="btn upl">Выгрузка documents<input type="file" id="dlFile" accept=".csv,.json"></label><span class="sub" id="dlFileN">не выбрано</span></div>
    <div class="row" style="margin-top:6px"><label class="btn upl">Журнал document_audit (необязательно)<input type="file" id="dlAud" accept=".csv,.json"></label><span class="sub" id="dlAudN"></span></div>
    <label class="f" style="margin-top:10px">Папка или ZIP с файлами на этом компьютере<input type="text" id="dlDir" placeholder="E:\\documents"></label>
    <div class="row" style="margin-top:10px"><button class="btn p" id="dlChk">Проверить</button><button class="btn" data-close>Закрыть</button></div>
    <div id="dlRes" style="margin-top:12px"></div>`, (el, close) => {
    const send = async commit => {
      if (!file) throw new Error('Выбери файл с выгрузкой таблицы documents');
      const fdata = new FormData(); fdata.append('file', file); if (audit) fdata.append('audit', audit);
      fdata.append('dir', $('#dlDir', el).value.trim()); if (commit) fdata.append('commit', '1');
      const r = await fetch('/api/doclib/import', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fdata, credentials: 'same-origin' });
      const res = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(res.error || 'Не получилось');
      return res;
    };
    $('#dlFile', el).onchange = e => { file = e.target.files[0] || null; $('#dlFileN', el).textContent = file ? file.name : 'не выбрано'; };
    $('#dlAud', el).onchange = e => { audit = e.target.files[0] || null; $('#dlAudN', el).textContent = audit ? audit.name : ''; };
    const show = (r, after) => {
      const t = (cls, name, v, sub = '') => `<div class="tile ${cls}"><span class="sub">${name}</span><b>${v}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
      const noDir = !$('#dlDir', el).value.trim();
      $('#dlRes', el).innerHTML = `${after ? `<div class="banner">Перенесено документов: <b>${r.imported}</b>${r.dups ? `, повторов пропущено: ${r.dups}` : ''}${r.log_added ? `, записей журнала: ${r.log_added}` : ''}.</div>` : ''}
        ${after && r.left ? `<div class="banner warn">Осталось ещё <b>${r.left}</b>: за один раз переносится не больше 300 файлов. Нажми «Перенести» ещё раз — продолжится с места остановки, дублей не будет.</div>` : ''}
        <div class="tiles">${t('', 'В выгрузке', r.total)}${t('ok', after ? 'Ещё не перенесено' : 'Перенесутся', after ? r.left : r.new)}${t('', 'Уже были', r.already)}
        ${t('', 'Найден студент', r.matched)}${t(r.no_student ? 'warn' : '', 'Без студента', r.no_student, 'закрепишь вручную')}
        ${noDir ? '' : t(r.no_file ? 'bad' : '', 'Нет файла на флешке', r.no_file, `файлов в папке: ${r.files_seen}`)}
        ${r.unviewable ? t('warn', 'Не открываются у сотрудников', r.unviewable, 'Word, Excel и т. п. — только директор скачает') : ''}
        ${r.notes ? t('', 'Комментарии и задачи', r.notes) : ''}${r.audit_rows ? t('', 'Строк журнала', r.audit_rows) : ''}</div>
        ${Object.keys(r.by_slot || {}).length ? `<p class="sub">По типам: ${Object.entries(r.by_slot).map(([k, v]) => `${esc(k)} — ${v}`).join(', ')}</p>` : ''}
        ${r.unmatched && r.unmatched.length ? `<p class="sub">Не нашлись в Qoldau (документы будут «без студента»): ${r.unmatched.map(esc).join(', ')}</p>` : ''}
        ${r.missing && r.missing.length ? `<div class="banner warn">Нет на флешке (эти документы пока пропускаются): ${r.missing.map(esc).join('<br>')}</div>` : ''}
        ${noDir ? '<div class="banner warn">Чтобы перенести, впиши путь к папке или ZIP с файлами и нажми «Проверить» ещё раз.</div>' : ''}
        ${!noDir && (after ? r.left : r.new) ? '<button class="btn p" id="dlGo">Перенести</button>' : ''}`;
      if ($('#dlGo', el)) $('#dlGo', el).onclick = run(async () => {
        $('#dlGo', el).disabled = true; $('#dlGo', el).textContent = 'Переношу и шифрую… не закрывай окно';
        const res = await send(true).catch(err => { $('#dlGo', el).disabled = false; $('#dlGo', el).textContent = 'Перенести'; throw err; });
        show(res, true); if (S.view === 'doclib') { S.dl.tab = 'docs'; }
      });
    };
    $('#dlChk', el).onclick = run(async () => {
      $('#dlChk', el).disabled = true;
      try { show(await send(false), false); } finally { $('#dlChk', el).disabled = false; }
    });
    el.closest('.modal').addEventListener('click', e => { if (e.target.closest('[data-close]') && S.view === 'doclib') viewDocLib(); });
  });
}
