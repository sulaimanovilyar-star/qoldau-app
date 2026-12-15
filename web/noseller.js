'use strict';
// «Продажи» → «Проверка» → «Без продажника» (noseller.go): договоры, которые программа не смогла закрепить
// за продажником — имя в сделке не совпало ни с одной карточкой. Они не попадают ни к продажнику, ни в отдел,
// и бонус по ним никому не начислен. Директор (и РОП — за свой отдел, вверху «Отдела продаж») выбирает продажника сразу для всей группы.

const NS_EFFECT = {
  bonus: m => `<span class="tag warn">бонус за ${esc(monthLabel(m))} пересчитается</span>`,
  closed: m => `<span class="sub">${esc(monthLabel(m))}: месяц закрыт, зарплата не изменится</span>`,
  manual: m => `<span class="sub">${esc(monthLabel(m))}: бонус тогда вносили вручную</span>`,
};

function nsHTML(ns) {
  if (!ns.total) return '<div class="banner">Без продажника договоров нет: все договоры закреплены за продажниками.</div>';
  const full = fullRole(S.me.role);
  const byID = Object.fromEntries(ns.sellers.map(s => [s.id, s]));
  const opt = s => `<option value="${s.id}">${esc(s.name)}${s.gone ? ' (ушёл)' : ''}</option>`;
  return `<div class="panel" style="margin-bottom:14px"><h3 style="margin-top:0">Без продажника: ${ns.total}</h3>
    <p class="sub">Программа не узнала продажника по имени в сделке. Такие договоры не попадают ни к продажнику, ни в «Отдел продаж», и бонус по ним никому не начислен.
      Выбери продажника и нажми «Закрепить»: договоры сразу появятся у него в «Мои продажи» и в «Отделе продаж». Снятая галочка — этот договор не трогать.
      ${full ? '' : 'Здесь только договоры, которые можно закрепить за твоим отделом; похожие на продажника другого отдела закрепляет директор.'}</p>
    ${ns.groups.map((g, i) => {
      const sug = g.suggest.map(id => byID[id]).filter(Boolean);
      return `<div class="nsgrp" style="border-top:1px solid var(--line);padding:10px 0">
      <div class="row" style="flex-wrap:wrap;gap:8px"><b style="min-width:180px">${g.manager ? '«' + esc(g.manager) + '»' : '<span class="sub">имя в сделке не указано</span>'}</b>
        <span class="sub">договоров: ${g.deals.length} · ${money(g.amount)}</span>
        <select data-nss="${i}" style="width:260px;margin-left:auto"><option value="">— чья продажа? —</option>
          ${sug.length ? `<optgroup label="Похожие">${sug.map(opt).join('')}</optgroup>` : ''}
          <optgroup label="Все продажники">${ns.sellers.map(opt).join('')}</optgroup></select>
        <button class="btn sm p" data-nsa="${i}">Закрепить (<span data-nsn="${i}">${g.deals.length}</span>)</button></div>
      ${sug.length ? `<p class="sub" style="margin:4px 0 0">Похоже: ${sug.map(s => esc(s.name)).join(', ')}</p>` : ''}
      <details style="margin-top:6px"><summary class="sub" style="cursor:pointer">Показать договоры (${g.deals.length})</summary>
        <div class="tablewrap" style="margin-top:6px"><table><tr><th><input type="checkbox" data-nsall="${i}" checked aria-label="Отметить все договоры" title="Отметить все договоры или снять все"></th><th>Дата</th><th>Клиент</th><th>Программа</th><th class="n">Сумма</th><th>Зарплата</th></tr>
        ${g.deals.map(x => `<tr><td><input type="checkbox" data-nsd="${i}" value="${x.id}" checked aria-label="Закрепить этот договор"></td><td>${fd(x.date) || '—'}</td>
          <td>${full ? `<a href="#" data-nsdeal="${x.id}">${dealName(x)}</a>` : dealName(x)}</td><td>${esc(x.program || '—')}</td><td class="n">${money(x.amount)}</td><td>${(NS_EFFECT[x.effect] || (() => ''))(x.month)}</td></tr>`).join('')}</table></div>
      </details></div>`;
    }).join('')}</div>`;
}

function nsBind(ns, again) {
  $$('[data-nsdeal]').forEach(a => a.onclick = e => { e.preventDefault(); dealDialog(+a.dataset.nsdeal, again); });
  // галочка в заголовке: отметить все договоры группы или снять все; на кнопке — сколько отмечено
  const nsCount = i => {
    const l = $$(`[data-nsd="${i}"]`), n = l.filter(c => c.checked).length, all = $(`[data-nsall="${i}"]`);
    if (all) { all.checked = n === l.length; all.indeterminate = n > 0 && n < l.length; }
    const s = $(`[data-nsn="${i}"]`); if (s) s.textContent = n;
  };
  $$('[data-nsall]').forEach(a => a.onchange = () => { $$(`[data-nsd="${a.dataset.nsall}"]`).forEach(c => c.checked = a.checked); nsCount(a.dataset.nsall); });
  $$('[data-nsd]').forEach(c => c.onchange = () => nsCount(c.dataset.nsd));
  $$('[data-nsa]').forEach(b => b.onclick = run(async () => {
    const i = +b.dataset.nsa, g = ns.groups[i];
    const staff = +($(`[data-nss="${i}"]`).value || 0);
    if (!staff) throw new Error('Выбери продажника');
    const ids = $$(`[data-nsd="${i}"]`).filter(c => c.checked).map(c => +c.value);
    if (!ids.length) throw new Error('Отметь хотя бы один договор');
    const who = ns.sellers.find(s => s.id === staff);
    const months = [...new Set(g.deals.filter(x => ids.includes(x.id) && x.effect === 'bonus').map(x => x.month))].sort();
    modal(`<h2>Закрепить договоры за продажником?</h2>
      <p><b>${ids.length}</b> ${ids.length === 1 ? 'договор' : 'договоров'} с именем ${g.manager ? '«' + esc(g.manager) + '»' : 'без имени'} → <b>${esc(who.name)}</b>${who.gone ? ' (ушёл)' : ''}.</p>
      <p>${months.length ? `Бонус продажника пересчитается за: <b>${months.map(m => esc(monthLabel(m))).join(', ')}</b>. ${fullRole(S.me.role) ? 'Проверь потом «Зарплата → Зарплата продаж».' : ''}`
        : 'Зарплата не изменится: эти месяцы закрыты или бонус тогда вносили вручную.'}</p>
      <p class="sub">Имя менеджера в этих сделках станет «${esc(who.name)}». Договоры появятся у продажника в «Мои продажи» и в «Отделе продаж». Запись останется в журнале.</p>
      <div class="row"><button class="btn p" id="nsYes">Закрепить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
      $('#nsYes', el).onclick = run(async () => {
        const r = await api('POST', '/api/deals/assign-seller', { ids, staff_id: staff });
        close(); toast(`Закреплено договоров: ${r.n}`); again();
      });
    });
  }));
}
