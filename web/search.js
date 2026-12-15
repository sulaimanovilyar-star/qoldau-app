'use strict';
// Поиск вверху программы (search.go): ФИО студента или клиента, № договора, телефон.
// Директор и админ: студент открывает карточку, договор — окно сделки.
// РОП: только договоры своего отдела, договор открывается в «Отделе продаж». Результаты появляются по мере набора.

const GS_WHERE = { archive: '4+6 и 6+6', refunds: 'возврат' };

function searchBox() {
  const rop = S.me.role === 'rop';
  return grouped() || rop ? `<div class="gsearch" role="search"><input type="search" id="gsQ" placeholder="Найти: ФИО студента или № договора" autocomplete="off" aria-label="${rop ? 'Поиск по договорам отдела' : 'Поиск по студентам и договорам'}" title="${rop ? 'Договоры твоего отдела: ФИО клиента или студента, номер договора или телефон' : 'ФИО студента или клиента, номер договора или телефон'}">
    <div class="gsres" id="gsRes" hidden></div></div>` : '';
}

function bindSearchBox() {
  const q = $('#gsQ'), res = $('#gsRes'); if (!q) return;
  let timer = 0, seq = 0, items = [];
  const close = () => { res.hidden = true; };
  const go = i => { const fn = items[i]; if (!fn) return; close(); fn(); };
  const again = () => { const v = VIEWS[S.view]; if (v) run(v)(); };
  const show = async () => {
    const v = q.value.trim(), my = ++seq;
    if (v.length < 2) { close(); return; }
    const d = await api('GET', '/api/search?q=' + encodeURIComponent(v)).catch(() => null);
    if (!d || my !== seq) return;
    items = [];
    const row = (html, fn) => { items.push(fn); return `<button type="button" class="gsit" data-gs="${items.length - 1}">${html}</button>`; };
    let html = '';
    if (d.students.length) html += '<div class="gshead">Студенты</div>' + d.students.map(s => row(`<b>${esc(s.name)}</b>
      <span class="sub">${esc(S.meta.stages[s.stage] || '')}${s.archived ? ' · в архиве' : ''}${s.contracts.length ? ' · договор №' + s.contracts.map(esc).join(', №') : ''}</span>`, () => openStudent(s.id))).join('');
    if (d.deals.length) html += '<div class="gshead">Договоры и сделки</div>' + d.deals.map(x => row(`<b>${x.contract_no ? '№' + esc(x.contract_no) + ' · ' : ''}${esc(x.client || 'без клиента')}</b>
      <span class="sub">${fd(x.date) || 'без даты'}${x.student ? ' · студент: ' + esc(x.student) : ''}${x.seller ? ' · продажник: ' + esc(x.seller) : ''}${x.program ? ' · ' + esc(x.program) : ''} · ${money(x.amount)}${GS_WHERE[x.where] ? ' · ' + GS_WHERE[x.where] : ''}</span>`, () => S.me.role === 'rop' ? openTeamDeal(x.id) : dealDialog(x.id, again))).join('');
    res.innerHTML = html || `<p class="sub" style="padding:10px 12px;margin:0">Ничего не нашлось${S.me.role === 'rop' ? ' в твоём отделе' : ''}. Попробуй часть фамилии или номер договора без букв.</p>`;
    res.hidden = false;
    $$('[data-gs]', res).forEach(b => b.onclick = () => go(+b.dataset.gs));
  };
  q.oninput = () => { clearTimeout(timer); timer = setTimeout(show, 250); };
  q.onfocus = () => { if (q.value.trim().length >= 2 && res.innerHTML) res.hidden = false; };
  q.onkeydown = e => {
    if (e.key === 'Enter') { e.preventDefault(); clearTimeout(timer); if (!res.hidden && items.length) go(0); else show(); }
    else if (e.key === 'Escape') { close(); q.blur(); }
    else if (e.key === 'ArrowDown' && !res.hidden) { e.preventDefault(); const b = $('[data-gs]', res); if (b) b.focus(); }
  };
  res.onkeydown = e => {
    const b = e.target.closest('[data-gs]'); if (!b) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const all = $$('[data-gs]', res), i = all.indexOf(b) + (e.key === 'ArrowDown' ? 1 : -1);
      if (i < 0) q.focus(); else if (all[i]) all[i].focus();
    } else if (e.key === 'Escape') { close(); q.focus(); }
  };
}

// щелчок мимо поиска закрывает список (один обработчик на всю страницу)
document.addEventListener('click', e => { if (!e.target.closest('.gsearch')) { const r = $('#gsRes'); if (r) r.hidden = true; } });
