// «Отдел продаж» у руководителя отдела продаж (salesteam.go): продажники, сделки, клиенты и зарплата своего отдела.
// РОП может сменить продажника в сделке своего отдела и закрепить ничьи договоры (dealseller.go).
// Суммы и оплаты исправляет директор.

NAV_ICON.salesteam = NAV_ICON.users;

async function viewSalesTeam() {
  const F = S.team || (S.team = { month: thisMonth(), seller: 0, showHidden: false });
  const all = !F.month; // «все месяцы»: все договоры отдела, зарплата — только по месяцам
  const [d, ns] = await Promise.all([api('GET', '/api/team/sales?month=' + (all ? 'all' : F.month)),
    api('GET', '/api/deals/noseller').catch(() => null)]); // ничьи договоры, которые можно закрепить за отделом
  S.teamData = d;
  const gone = x => x.gone ? ' <span class="tag" title="Сотрудник удалён. Его договоры остаются видны">ушёл</span>' : '';
  const nHidden = d.sellers.filter(s => s.hidden).length;
  const sellers = d.sellers.filter(s => F.showHidden || !s.hidden); // скрытые (старые сотрудники) не мешают
  const sum = k => sellers.filter(s => !s.hidden).reduce((a, s) => a + (s[k] || 0), 0);
  const deals = d.deals.filter(x => (F.showHidden || !x.hidden) && (!F.seller || x.seller_id === F.seller));
  const nArch = d.clients.filter(c => (F.showHidden || !c.hidden) && c.archived).length;
  const clients = d.clients.filter(c => (F.showHidden || !c.hidden) && (F.showArch || !c.archived)); // архив (teamclients.go) — по галочке
  const pay = (s, k) => s.pay ? money(s.pay[k] || 0) : '—';
  $('#main').innerHTML = `<div class="bar"><div><h1>Отдел продаж</h1><p class="sub">${esc(d.dept)} · ${all ? 'все месяцы' : monthLabel(d.month)}</p></div>
    <div class="row"><input type="month" id="tmM" value="${esc(F.month || thisMonth())}" style="width:170px" ${all ? 'disabled' : ''}><label class="row sub" style="gap:4px"><input type="checkbox" id="tmAll" ${all ? 'checked' : ''}> все месяцы</label></div></div>
    ${ns && ns.total ? nsHTML(ns) : ''}
    <div class="tiles">${spTile('', 'Сделок', sum('deals'))}${spTile('', 'Сумма договоров', money(sum('amount')))}${spTile('ok', 'Оплачено', money(sum('paid')))}${spTile(sum('left') ? 'warn' : '', 'Долг клиентов', money(sum('left')))}${spTile(sum('overdue') ? 'bad' : '', 'Сделок с просрочкой', sum('overdue'))}</div>
    <h3>Продажники</h3>
    <div class="tablewrap"><table><tr><th>Продажник</th><th class="n">Сделок</th><th class="n">Сумма</th><th class="n">Оплачено</th><th class="n">Долг</th><th class="n">Просрочки</th><th class="n">В бонусе</th><th class="n">Оклад</th><th class="n">Бонус</th><th class="n">Начислено</th><th class="n">Выплачено</th><th class="n">Осталось</th></tr>
    ${all ? '<tr><td colspan="12" class="sub" style="padding:6px 10px">Оклад, бонус и выплаты — по месяцам: сними галочку «все месяцы» и выбери месяц.</td></tr>' : ''}
    ${sellers.map(s => `<tr class="click" data-tms="${s.id}" style="${s.hidden ? 'opacity:.55;' : ''}${F.seller === s.id ? 'background:var(--sel,rgba(37,99,235,.08))' : ''}"><td><b>${esc(s.name)}</b>${s.me ? ' <span class="tag">это ты</span>' : ''}${gone(s)}<br><span class="sub">${esc(s.kind || '')}</span>${s.me ? '' : `<br><button class="btn sm" style="margin-top:4px" data-hide="${s.id}" data-h="${s.hidden ? 0 : 1}" title="${s.hidden ? 'Вернуть в список' : 'Старый сотрудник: убрать из списка'}">${s.hidden ? 'Вернуть' : 'Скрыть'}</button>`}</td>
      <td class="n">${s.deals || '—'}</td><td class="n">${money(s.amount)}</td><td class="n">${money(s.paid)}</td><td class="n">${s.left ? money(s.left) : '—'}</td>
      <td class="n">${s.overdue ? `<span class="tag bad">${s.overdue}</span>` : '—'}</td><td class="n">${s.eligible || '—'}</td>
      <td class="n">${pay(s, 'salary')}</td><td class="n">${pay(s, 'sales_bonus')}</td><td class="n"><b>${pay(s, 'gross')}</b></td><td class="n">${pay(s, 'paid_total')}</td><td class="n">${pay(s, 'remaining')}</td></tr>`).join('') || '<tr><td colspan="12" class="sub">В отделе пока никого нет. Директор ставит отдел в «Зарплата продаж → Сотрудники».</td></tr>'}</table></div>
    <div class="row" style="margin-top:6px"><span class="sub">Нажми на продажника, чтобы оставить только его сделки. Ещё раз — показать всех. «Скрыть» убирает старого сотрудника только из этого списка: в зарплате и у директора ничего не меняется.</span>${nHidden ? `<label class="row sub" style="gap:4px;margin-left:auto"><input type="checkbox" id="tmHid" ${F.showHidden ? 'checked' : ''}> показать скрытых (${nHidden})</label>` : ''}</div>
    <h3 style="margin-top:16px">Сделки${F.seller ? ': ' + esc((d.sellers.find(s => s.id === F.seller) || {}).name || '') : ''}</h3>
    <div class="tablewrap"><table><tr><th>Дата</th><th>Клиент</th><th>Продажник</th><th>Программа</th><th class="n">Сумма</th><th class="n">Оплачено</th><th class="n">Долг</th><th>Статус</th><th>Бонус</th></tr>
    ${deals.map(x => `<tr class="click" data-tmd="${x.id}"><td>${fd(x.date)}</td><td><b>${dealName(x)}</b></td><td>${esc(x.seller)}${gone(x)}</td><td>${esc(x.program || '—')}</td><td class="n">${money(x.amount)}</td><td class="n">${money(x.paid)}</td>
      <td class="n">${x.left ? money(x.left) : '—'}${x.overdue ? `<br><span class="tag bad">просрочка ${days(x.overdue)}</span>` : x.next_due ? `<br><span class="sub">до ${fd(x.next_due)}</span>` : ''}</td><td>${payTag(x.status)}</td>
      <td>${x.eligible ? '<span class="tag ok">в бонусе</span>' : '<span class="sub">ждёт оплаты</span>'}</td></tr>`).join('') || `<tr><td colspan="9" class="sub">${all ? 'Сделок нет.' : 'В этом месяце сделок нет.'}</td></tr>`}</table></div>
    <h3 style="margin-top:16px">Клиенты продажников</h3>
    <div class="tablewrap"><table><tr><th>Клиент</th><th>Продажник</th><th>Сделка</th><th>Файлы</th><th>Где сейчас</th><th></th></tr>
    ${clients.map(c => `<tr style="${c.archived ? 'opacity:.6' : ''}"><td><b>${esc(c.name)}</b>${c.archived ? ' <span class="tag">в архиве</span>' : ''}</td><td>${esc(c.seller)}</td><td>${c.deal ? esc(c.deal) : '<span class="sub">не выбрана</span>'}</td>
      <td>${c.has_contract ? '<span class="tag ok">договор</span>' : '<span class="tag warn">нет договора</span>'} ${c.receipts ? `<span class="tag ok">чеков: ${c.receipts}</span>` : '<span class="tag warn">нет чека</span>'}</td>
      <td>${c.sent_at ? `<span class="tag">${esc(c.stage || '—')}</span><br><span class="sub">отправлен ${fd(c.sent_at.slice(0, 10))}</span>` : `<span class="tag warn">черновик</span><br><span class="sub">с ${fd(c.created_at.slice(0, 10))}</span>`}</td>
      <td class="n"><div class="row" style="justify-content:flex-end;gap:6px;flex-wrap:nowrap"><button class="btn sm" data-cla="${c.id}" data-a="${c.archived ? 0 : 1}">${c.archived ? 'Вернуть' : 'В архив'}</button>${c.sent_at ? '' : `<button class="btn sm bad" data-cld="${c.id}">Удалить</button>`}</div></td></tr>`).join('') || '<tr><td colspan="6" class="sub">Клиентов пока нет.</td></tr>'}</table></div>
    <div class="row" style="margin-top:6px"><span class="sub">«В архив» убирает клиента из списка здесь и у продажника (у него — в «Мои клиенты» → «В архиве»). Удалить можно только черновик: отправленный клиент уже в работе у сбора документов.</span>${nArch ? `<label class="row sub" style="gap:4px;margin-left:auto"><input type="checkbox" id="tmArch" ${F.showArch ? 'checked' : ''}> показать архив (${nArch})</label>` : ''}</div>`;
  $('#tmM').onchange = e => { F.month = e.target.value || thisMonth(); viewSalesTeam(); };
  $('#tmAll').onchange = e => { F.month = e.target.checked ? '' : ($('#tmM').value || thisMonth()); viewSalesTeam(); };
  $$('[data-hide]').forEach(b => b.onclick = run(async e => {
    e.stopPropagation();
    await api('POST', '/api/team/hide', { staff_id: +b.dataset.hide, hidden: b.dataset.h === '1' });
    if (F.seller === +b.dataset.hide) F.seller = 0;
    viewSalesTeam();
  }));
  if ($('#tmHid')) $('#tmHid').onchange = e => { F.showHidden = e.target.checked; viewSalesTeam(); };
  if ($('#tmArch')) $('#tmArch').onchange = e => { F.showArch = e.target.checked; viewSalesTeam(); };
  $$('[data-cla]').forEach(b => b.onclick = run(async () => {
    await api('POST', `/api/team/clients/${b.dataset.cla}/archive`, { archived: b.dataset.a === '1' });
    toast(b.dataset.a === '1' ? 'Клиент в архиве' : 'Клиент возвращён из архива'); viewSalesTeam();
  }));
  $$('[data-cld]').forEach(b => b.onclick = run(async () => {
    const c = d.clients.find(x => x.id === +b.dataset.cld);
    if (!confirm(`Удалить черновик клиента «${c ? c.name : ''}» вместе с его файлами? Вернуть будет нельзя.`)) return;
    await api('DELETE', `/api/team/clients/${b.dataset.cld}`); toast('Черновик удалён'); viewSalesTeam();
  }));
  $$('[data-tms]').forEach(r => r.onclick = () => { F.seller = F.seller === +r.dataset.tms ? 0 : +r.dataset.tms; viewSalesTeam(); });
  $$('[data-tmd]').forEach(r => r.onclick = () => teamDealDialog(d.deals.find(x => x.id === +r.dataset.tmd)));
  if (ns && ns.total) nsBind(ns, viewSalesTeam);
  if (F.open) { const x = d.deals.find(y => y.id === F.open); F.open = 0; if (x) teamDealDialog(x); } // из поиска вверху
  // план отдела и личные планы (salesplan.js): в последние 5 дней месяца сразу следующий месяц — план на него ставится сейчас
  const box = document.createElement('div'); $('#main .bar').after(box); salesPlanBlock(box, spPlanDefaultMonth());
}

// openTeamDeal: договор из поиска вверху (search.js) — открыть в «Отделе продаж» за все месяцы
function openTeamDeal(id) {
  const F = S.team || (S.team = { month: thisMonth(), seller: 0, showHidden: false });
  F.month = ''; F.seller = 0; F.open = id;
  S.view = 'salesteam'; render();
}

function teamDealDialog(x) {
  if (!x) return;
  modal(`<h2 style="margin-bottom:4px">${dealName(x)}</h2>
    <div class="row" style="margin-bottom:10px">${payTag(x.status)}${x.refund ? `<span class="tag bad">возврат ${money(x.refund)}</span>` : ''}${x.eligible ? '<span class="tag ok">в бонусе</span>' : ''}</div>
    <div class="panel row" style="flex-wrap:wrap;margin-bottom:12px"><b>Продажник</b>
      <select id="tdSeller" style="width:280px" aria-label="Продажник">${(S.teamData.assignable || []).map(s => `<option value="${s.id}" ${s.id === x.seller_id ? 'selected' : ''}>${esc(s.name)}${s.gone ? ' (ушёл)' : ''}</option>`).join('')}</select>
      <button class="btn sm p" id="tdSellerSave">Сменить продажника</button>
      <span class="sub">сейчас: ${esc(x.seller)}${x.gone ? ' (ушёл)' : ''}</span></div>
    <div class="tiles">${spTile('', 'Сумма договора', money(x.amount))}${spTile('ok', 'Оплачено', money(x.paid))}${spTile(x.left ? 'warn' : '', 'Долг', money(x.left))}</div>
    <p class="sub">${fd(x.date)}${x.program ? ' · ' + esc(x.program) : ''}${x.phone ? ' · ' + esc(x.phone) : ''} · неделя ${weekLabel(x.week)}, месяц ${monthLabel(x.month)}</p>
    <h3>Оплаты</h3><div class="tablewrap"><table><tr><th>Дата</th><th class="n">Сумма</th><th>Способ</th><th>Заметка</th></tr>
      ${(x.payments || []).map(p => `<tr><td>${fd(p.date)}</td><td class="n">${money(p.amount)}</td><td>${esc(methodName(p.method))}</td><td>${esc(p.note)}</td></tr>`).join('') || '<tr><td colspan="4" class="sub">Оплат нет</td></tr>'}</table></div>
    <h3 style="margin-top:14px">График оплат</h3><div class="tablewrap"><table><tr><th>Срок</th><th class="n">Сумма</th><th>Заметка</th></tr>
      ${(x.plan || []).map(p => `<tr><td>${fd(p.due)}</td><td class="n">${money(p.amount)}</td><td>${esc(p.note)}</td></tr>`).join('') || '<tr><td colspan="3" class="sub">Графика нет</td></tr>'}</table></div>
    <p class="sub" style="margin-top:10px">Суммы и оплаты исправляет директор.</p>
    <div class="row" style="margin-top:8px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.width = 'min(760px,96vw)'; el.style.maxWidth = '760px';
    $('#tdSellerSave', el).onclick = run(async () => {
      const v = +$('#tdSeller', el).value;
      if (v === x.seller_id) throw new Error('Выбери другого продажника');
      const who = (S.teamData.assignable || []).find(s => s.id === v);
      if (!confirm(`Сменить продажника: ${x.seller} → ${who ? who.name : ''}?\n${sellerEffect(x.effect, x.month)}\nЗапись останется в журнале.`)) return;
      await api('POST', `/api/deals/${x.id}/seller`, { staff_id: v });
      close(); toast('Продажник сменён'); viewSalesTeam();
    });
  });
}

VIEWS.salesteam = viewSalesTeam;
