'use strict';
// «Зарплата продаж» (директор) и «Мои продажи» (менеджер продаж).
// Перенос из Бугмашины: «Система 2-х продаж», выплаты недель, ведомость, закрытые месяцы.
// Файл подключается после app.js и пользуется его помощниками: api, modal, money, esc, run, toast, monthLabel…
// Все суммы считает сервер (salespay.go); здесь только показ и кнопки.

NAV_ICON.spay = 'M3 17l6-6 4 4 8-8M14 7h7v7';
NAV_ICON.mysales = NAV_ICON.sales;

const SP_TABS = [['sheet', 'Ведомость'], ['weeks', 'Недели'], ['journal', 'Журнал бонусов'], ['report', 'По месяцам'], ['staff', 'Сотрудники и отделы']];
const SP_STATUS_TAG = { draft: '', pending: 'warn', paid: 'ok' };
const SP_ITEM = { bonus: 'Бонус', earning: 'Начисление', deduction: 'Удержание', advance: 'Аванс' };
const SP_DEPT_KINDS = { sales: 'Отдел продаж', center: 'ЦЕНТР', language: 'Языковой центр', other: 'Другой' };
const SP_PAYOUT = { bonus: 'Провести бонус', salary: 'Оклад', topup: 'Доплата' };
const spTile = (cls, name, v, sub = '') => `<div class="tile ${cls}"><span class="sub">${name}</span><b>${v}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
const spPct = p => String(Math.round((p || 0) * 100) / 100).replace('.', ',') + '%';
const spWeekName = w => `Неделя ${w.num} · ${weekLabel(w.week)}`;
const spDeals = n => `${n} ${plural(n, 'сделка', 'сделки', 'сделок')}`;

// ---------- директор ----------
async function viewSalesPay() {
  const F = S.spay || (S.spay = { tab: 'sheet', month: thisMonth() });
  const head = `<div class="bar"><div><h1>Зарплата продаж</h1></div>
    <div class="row">${['sheet', 'weeks', 'journal'].includes(F.tab) ? `<input type="month" id="spM" value="${esc(F.month)}" style="width:180px">` : ''}</div></div>
    <div class="tabs" style="margin-bottom:12px;padding:0">${SP_TABS.map(([k, t]) => `<button data-spt="${k}" class="${F.tab === k ? 'on' : ''}">${t}</button>`).join('')}</div>`;
  const bind = () => {
    $$('[data-spt]').forEach(b => b.onclick = () => { F.tab = b.dataset.spt; viewSalesPay(); });
    if ($('#spM')) $('#spM').onchange = e => { F.month = e.target.value || thisMonth(); viewSalesPay(); };
    if ($('#spImp')) $('#spImp').onclick = spImportDialog;
    // сделка без продажника: директор выбирает, чья продажа
    $$('[data-dseller]').forEach(s => s.onchange = run(async () => {
      if (!s.value) return;
      await api('POST', '/api/salespay/deal-seller', { deal_id: +s.dataset.dseller, staff_id: +s.value });
      toast('Продажник указан'); viewSalesPay();
    }));
  };
  const fn = { sheet: spSheet, weeks: spWeeks, journal: spJournal, report: spReport, staff: spStaff }[F.tab] || spSheet;
  await fn(F, head, bind);
}

async function spSheet(F, head, bind) {
  const d = await api('GET', '/api/salespay?month=' + F.month);
  const t = d.totals;
  const staffOpts = d.rows.map(r => `<option value="${r.staff_id}">${esc(r.name)}</option>`).join('');
  $('#main').innerHTML = head + `
    ${d.closed ? `<div class="banner">Месяц закрыт ${fdt(d.closed_at)}${d.closed_by ? ' · ' + esc(d.closed_by) : ''}. Цифры заморожены: новые оплаты и правки сделок их не меняют.
        <div class="row" style="margin-top:8px"><button class="btn sm" id="spRe">Сверить с нынешними данными</button><button class="btn sm" id="spOpen">Открыть месяц</button></div><div id="spDiff"></div></div>`
      : `<div class="row" style="margin-bottom:12px"><span class="sub">${F.month < d.auto_from ? `До ${monthLabel(d.auto_from)} бонус с продаж вносили вручную — он в «Ручных».` : 'Бонус с продаж считается сам по сделкам и оплатам из «Продаж».'}</span><button class="btn" id="spClose" style="margin-left:auto">Закрыть месяц</button></div>`}
    <div class="tiles">${spTile('', 'Начислено', money(t.gross), `оклады ${money(t.salary)}`)}${spTile('', 'Бонусы с продаж', money(t.sales), t.manual ? `ручные ${money(t.manual)}` : '')}
      ${spTile('ok', 'Выплачено', money(t.paid), t.advance ? `в том числе аванс ${money(t.advance)}` : '')}${spTile(t.remaining ? 'warn' : '', 'Осталось выплатить', money(t.remaining))}
      ${t.deduction ? spTile('', 'Удержания', money(t.deduction)) : ''}${t.debt ? spTile('bad', 'Долг по авансам', money(t.debt)) : ''}${t.overpaid ? spTile('bad', 'Переплата', money(t.overpaid)) : ''}</div>
    ${d.no_seller.length ? `<div class="banner warn"><b>Сделок без продажника: ${d.no_seller.length}.</b> Бонус по ним никому не начислен. Укажите, чья продажа:
      ${d.no_seller.map(x => `<div class="row" style="margin-top:6px"><span style="min-width:90px">${fd(x.date)}</span><span style="flex:1">${esc(x.client || 'без клиента')} · ${money(x.amount)}${x.manager ? ` · <span class="sub">в сделке: ${esc(x.manager)}</span>` : ''}</span>
        <select data-dseller="${x.id}" style="width:220px"><option value="">— выбрать —</option>${staffOpts}</select></div>`).join('')}</div>` : ''}
    ${d.orphan_refunds.count ? `<div class="banner warn">Возвраты по сделкам без продажника: ${d.orphan_refunds.count} на ${money(d.orphan_refunds.refunds)}. Бонус за них ни с кого не снят.</div>` : ''}
    <div class="tablewrap"><table><tr><th>Сотрудник</th><th class="n">Оклад</th><th class="n">Бонус с продаж</th><th class="n">Ручные</th><th class="n">Аванс</th><th class="n">Начислено</th><th class="n">Выплачено</th><th class="n">Осталось</th><th>Статус</th></tr>
    ${d.rows.map(r => `<tr class="click" data-sprow="${r.staff_id}"><td><b>${esc(r.name)}</b><br><span class="sub">${esc(d.kinds[r.kind] || r.kind)}${r.dept ? ' · ' + esc(r.dept) : ''}${r.user_id ? '' : ' · без учётки'}</span>${r.warnings.length ? `<br><span class="tag warn" title="${esc(r.warnings.join('\n'))}">проверьте: ${r.warnings.length}</span>` : ''}</td>
      <td class="n">${money(r.salary)}</td><td class="n">${money(r.sales_bonus)}${r.deals_n ? `<br><span class="sub">${spDeals(r.deals_n)}</span>` : ''}</td>
      <td class="n">${r.manual ? '+' + money(r.manual) : ''}${r.deduction ? `<br><span class="tag bad">−${money(r.deduction)}</span>` : ''}${!r.manual && !r.deduction ? '—' : ''}</td>
      <td class="n">${r.advance ? money(r.advance) : '—'}${r.carried_in ? `<br><span class="sub">долг ${money(r.carried_in)}</span>` : ''}</td>
      <td class="n"><b>${money(r.gross)}</b></td><td class="n">${money(r.settle.paid_total)}</td>
      <td class="n"><b>${money(r.settle.net_remaining)}</b>${r.settle.overpaid ? `<br><span class="tag bad">переплата ${money(r.settle.overpaid)}</span>` : ''}${r.settle.advance_debt ? `<br><span class="tag bad">долг ${money(r.settle.advance_debt)}</span>` : ''}</td>
      <td><span class="tag ${SP_STATUS_TAG[r.status] || ''}">${esc(d.status_names[r.status] || r.status)}</span>${r.frozen ? '<br><span class="sub">заморожено</span>' : ''}</td></tr>`).join('') || '<tr><td colspan="9" class="sub">Сотрудников продаж пока нет. Заведите учётку с должностью «Менеджер продаж» в «Сотрудниках» или перенесите из Бугмашины.</td></tr>'}</table></div>
    <p class="sub">Нажмите на строку: недели, записи ведомости и выплаты. «Аванс» — записи ведомости и выплаченные заявки из раздела «Аванс». Аванс сначала закрывает бонус, потом оклад; что сверх начисленного — долг, он гасится окладом следующего месяца.</p>`;
  bind();
  $$('[data-sprow]').forEach(tr => tr.onclick = () => spRowDialog(F.month, +tr.dataset.sprow));
  if ($('#spClose')) $('#spClose').onclick = run(async () => {
    if (!confirm(`Закрыть ${monthLabel(F.month)}? Цифры заморозятся, правки ведомости будут запрещены. Открыть можно в любой момент.`)) return;
    await api('POST', '/api/salespay/close', { month: F.month, closed: true }); toast('Месяц закрыт'); viewSalesPay();
  });
  if ($('#spOpen')) $('#spOpen').onclick = run(async () => {
    if (!confirm('Открыть месяц? Цифры снова будут считаться по нынешним сделкам и оплатам.')) return;
    await api('POST', '/api/salespay/close', { month: F.month, closed: false }); toast('Месяц открыт'); viewSalesPay();
  });
  if ($('#spRe')) $('#spRe').onclick = run(async () => {
    const r = await api('GET', '/api/salespay/recheck?month=' + F.month);
    $('#spDiff').innerHTML = r.diff.length ? `<div class="tablewrap" style="margin-top:8px"><table><tr><th>Сотрудник</th><th class="n">Начислено при закрытии</th><th class="n">Сейчас было бы</th><th class="n">Бонус был</th><th class="n">Бонус сейчас</th></tr>
      ${r.diff.map(x => `<tr><td>${esc(x.name)}</td><td class="n">${money(x.was)}</td><td class="n">${money(x.now)}</td><td class="n">${money(x.was_bonus)}</td><td class="n">${money(x.now_bonus)}</td></tr>`).join('')}</table></div>
      <p class="sub">Чтобы принять новые цифры, откройте месяц и закройте снова.</p>` : '<p class="sub" style="margin-top:8px">Расхождений нет.</p>';
  });
}

// окно сотрудника за месяц: недели, записи ведомости, выплаты и кнопки выплат
function spRowDialog(month, sid) {
  modal('<p class="sub">Загрузка…</p>', (el, close) => {
    el.style.width = 'min(960px,96vw)'; el.style.maxWidth = '960px';
    const draw = run(async () => {
      const d = await api('GET', '/api/salespay?month=' + month);
      const r = d.rows.find(x => x.staff_id === sid);
      if (!r) { el.innerHTML = '<p class="sub">Сотрудника нет в этом месяце</p><div class="row"><button class="btn" data-close>Закрыть</button></div>'; return; }
      const s = r.settle, ro = d.closed;
      const has = k => r.payouts.some(p => p.kind === k && p.month === month);
      const weeks = r.weeks.filter(w => w.bonus || w.count || w.claw || w.paid);
      const paidParts = [r.weekly_paid ? `неделями ${money(r.weekly_paid)}` : '', r.month_paid ? `бонусом ${money(r.month_paid)}` : '', s.salary_paid_eff ? `оклад ${money(s.salary_paid_eff)}` : '', s.advance_credit ? `аванс ${money(s.advance_credit)}` : ''].filter(Boolean).join(' · ');
      el.innerHTML = `<h2 style="margin-bottom:4px">${esc(r.name)} · ${monthLabel(month)}</h2>
        <p class="sub">${esc(d.kinds[r.kind] || r.kind)}${r.dept ? ' · ' + esc(r.dept) : ''}${ro ? ' · месяц закрыт, только просмотр' : ''}</p>
        ${r.warnings.map(w => `<div class="banner warn">${esc(w)}</div>`).join('')}
        <div class="tiles">${spTile('', 'Начислено', money(r.gross), `оклад ${money(r.salary)} + бонус ${money(r.sales_bonus)}${r.manual ? ' + ' + money(r.manual) : ''}${r.deduction ? ' − ' + money(r.deduction) : ''}`)}
          ${spTile('ok', 'Выплачено', money(s.paid_total), paidParts)}
          ${spTile(s.net_remaining ? 'warn' : '', 'Осталось', money(s.net_remaining), `бонус ${money(s.bonus_remaining)} · оклад ${money(s.salary_remaining)}`)}
          ${r.carried_in ? spTile('bad', 'Долг прошлых месяцев', money(r.carried_in), `погашено ${money(s.carried_repaid)}`) : ''}
          ${s.advance_debt ? spTile('bad', 'Долг на следующий месяц', money(s.advance_debt)) : ''}${s.overpaid ? spTile('bad', 'Переплата', money(s.overpaid)) : ''}</div>
        ${ro ? '' : `<div class="row" style="margin-bottom:12px">
          ${has('bonus') ? `<button class="btn" data-act="unbonus">Отменить «Провести бонус»</button>${s.net_remaining > 0 ? `<button class="btn p" data-act="topup">Доплата ${money(s.net_remaining)}</button>` : ''}${has('topup') ? '<button class="btn" data-act="untopup">Отменить доплату</button>' : ''}`
            : '<button class="btn p" data-act="bonus" title="Отмечает выплаченными прошедшие недели с бонусом и выплачивает остаток бонуса">Провести бонус</button>'}
          ${has('salary') ? '<button class="btn" data-act="unsalary">Отменить оплату оклада</button>' : s.salary_remaining > 0 ? `<button class="btn" data-act="salary">Оплатить оклад ${money(s.salary_remaining)}</button>` : ''}
          <select id="spSt" style="width:160px;margin-left:auto" title="Статус строки">${['draft', 'pending', 'paid'].map(k => `<option value="${k}" ${k === r.status ? 'selected' : ''}>${esc(d.status_names[k])}</option>`).join('')}</select></div>`}
        <h3>Недели</h3>
        <div class="tablewrap"><table><tr><th>Неделя</th><th class="n">Сделок</th><th class="n">${r.kind === 'center' ? 'Пришло денег' : 'Сумма договоров'}</th><th class="n">%</th><th class="n">Снято за возвраты</th><th class="n">Бонус</th><th>Выплата</th></tr>
        ${weeks.map(w => `<tr><td>${spWeekName(w)}${w.overridden ? ' <span class="tag">вручную</span>' : ''}${w.ended ? '' : ' <span class="sub">идёт</span>'}</td><td class="n">${w.count || '—'}${w.big ? `<br><span class="sub">крупных ${w.big}</span>` : ''}</td>
          <td class="n">${money(r.kind === 'center' ? w.money : w.gross)}</td><td class="n">${w.pct ? spPct(w.pct) : '—'}</td><td class="n">${w.claw ? `<span class="tag bad">−${money(w.claw)}</span>` : '—'}</td>
          <td class="n"><b>${money(w.bonus)}</b>${w.manual ? '<br><span class="sub">вручную</span>' : ''}</td>
          <td>${w.paid ? `<span class="tag ok">выплачено ${money(w.paid_amount)}</span><br><span class="sub">${fdt(w.paid_at)}${w.paid_by ? ' · ' + esc(w.paid_by) : ''}</span>${ro ? '' : ` <button class="btn sm" data-wk="${w.week}" data-on="0">Снять</button>`}`
            : ro || w.bonus <= 0 ? '—' : `<button class="btn sm" data-wk="${w.week}" data-on="1">Выплачено</button>`}</td></tr>`).join('') || '<tr><td colspan="7" class="sub">Бонусов за недели нет</td></tr>'}</table></div>
        ${r.extra_bonus ? `<p class="sub">Сверх недель: ${money(r.extra_bonus)} (доля выручки отдела или ставка по плану).</p>` : ''}
        <h3 style="margin-top:14px">Записи ведомости</h3>
        <div class="tablewrap"><table><tr><th>Дата</th><th>Вид</th><th class="n">Сумма</th><th>Заметка</th><th></th></tr>
        ${r.legacy ? `<tr><td>—</td><td>Из Бугмашины</td><td class="n">${r.legacy.bonus ? '+' + money(r.legacy.bonus) : ''} ${r.legacy.deduction ? '−' + money(r.legacy.deduction) : ''}</td><td class="sub">бонус и удержание из старых полей ведомости</td><td></td></tr>` : ''}
        ${r.items.map(it => `<tr><td>${fd(it.date)}</td><td>${esc(d.item_names[it.kind] || it.kind)}</td><td class="n">${it.kind === 'deduction' ? '−' : ''}${money(it.amount)}</td><td>${esc(it.note)}</td><td class="n">${ro ? '' : `<button class="btn sm bad" data-itdel="${it.id}" title="Удалить">✕</button>`}</td></tr>`).join('')}
        ${r.advance_qoldau ? `<tr><td>—</td><td>Аванс (раздел «Аванс»)</td><td class="n">${money(r.advance_qoldau)}</td><td class="sub">выплаченные заявки за месяц</td><td></td></tr>` : ''}
        ${!r.items.length && !r.legacy && !r.advance_qoldau ? '<tr><td colspan="5" class="sub">Записей нет</td></tr>' : ''}</table></div>
        ${ro ? '' : `<form id="spIt" class="row" style="margin-top:8px"><select name="kind" style="width:150px">${Object.keys(SP_ITEM).map(k => `<option value="${k}">${esc(d.item_names[k] || SP_ITEM[k])}</option>`).join('')}</select>
          <input type="number" name="amount" min="1" step="1" placeholder="Сумма, ₸" required style="width:140px"><input type="date" name="date" value="${today()}" style="width:160px"><input name="note" placeholder="Заметка" maxlength="300" style="width:220px"><button class="btn">Добавить</button></form>`}
        ${r.payouts.length ? `<h3 style="margin-top:14px">Выплаты</h3><div class="tablewrap"><table><tr><th>Когда</th><th>Что</th><th class="n">Сумма</th><th>Кто отметил</th></tr>
          ${r.payouts.map(p => `<tr><td>${fdt(p.paid_at)}</td><td>${p.kind === 'week' ? 'Неделя ' + weekLabel(p.week) : esc(SP_PAYOUT[p.kind] || p.kind)}</td><td class="n">${p.amount == null ? 'весь бонус недели' : money(p.amount)}</td><td>${esc(p.paid_by)}</td></tr>`).join('')}</table></div>` : ''}
        <label class="f" style="margin-top:12px">Заметка${ro ? `<span>${esc(r.note) || '—'}</span>` : `<textarea id="spNote" rows="2" maxlength="1000">${esc(r.note)}</textarea>`}</label>
        <div class="row" style="margin-top:12px">${ro ? '' : '<button class="btn" id="spNoteSave">Сохранить заметку</button>'}<button class="btn" data-close>Закрыть</button>${ro ? '' : '<button class="btn bad" id="spDel" style="margin-left:auto" title="Убрать из зарплаты продаж с этого месяца">Удалить</button>'}</div>`;
        // «Удалить» (Iliyar, 2026-12-18): человек уходит из зарплаты продаж с текущего месяца; прошлые месяцы, сделки и выплаты остаются
        if ($('#spDel', el)) $('#spDel', el).onclick = run(async () => {
          const from = thisMonth();
          if (!confirm(`Убрать «${r.name}» из зарплаты продаж с ${monthLabel(from)}? Прошлые месяцы, сделки и выплаты останутся. Вернуть можно в «Ведомость по неделям» → «Сотрудники» (поле «В архиве с месяца»).`)) return;
          await api('PATCH', `/api/salespay/staff/${sid}`, { archived_from: from });
          toast('Убран из зарплаты продаж'); close(); render();
        });
      const after = () => { draw(); (VIEWS[S.view] || viewSalesPay)(); };
      $$('[data-act]', el).forEach(b => b.onclick = run(async () => {
        const a = b.dataset.act;
        const ask = {
          bonus: 'Провести бонус? Прошедшие недели с бонусом отметятся выплаченными, остаток бонуса — одной выплатой.',
          unbonus: 'Отменить проведение бонуса? Недели, отмеченные этим нажатием, тоже снимутся.',
          salary: `Отметить оклад ${money(s.salary_remaining)} выплаченным?`, topup: `Отметить доплату ${money(s.net_remaining)}?`,
        }[a];
        if (ask && !confirm(ask)) return;
        const res = await api('POST', '/api/salespay/pay', { staff_id: sid, month, action: a });
        toast(res.amount ? `Готово: ${money(res.amount)}` : 'Готово'); after();
      }));
      $$('[data-wk]', el).forEach(b => b.onclick = run(async () => {
        await api('POST', '/api/salespay/week-pay', { staff_id: sid, week: b.dataset.wk, paid: b.dataset.on === '1' });
        after();
      }));
      $$('[data-itdel]', el).forEach(b => b.onclick = run(async () => {
        if (!confirm('Удалить запись?')) return;
        await api('DELETE', '/api/salespay/items/' + b.dataset.itdel); after();
      }));
      const it = $('#spIt', el);
      if (it) it.onsubmit = run(async e => {
        e.preventDefault();
        await api('POST', '/api/salespay/items', { staff_id: sid, month, kind: it.kind.value, amount: +it.amount.value || 0, date: it.date.value, note: it.note.value });
        toast('Запись добавлена'); after();
      });
      const st = $('#spSt', el);
      if (st) st.onchange = run(async () => { await api('POST', '/api/salespay/entry', { staff_id: sid, month, status: st.value }); toast('Статус сохранён'); after(); });
      const ns = $('#spNoteSave', el);
      if (ns) ns.onclick = run(async () => { await api('POST', '/api/salespay/entry', { staff_id: sid, month, note: $('#spNote', el).value }); toast('Заметка сохранена'); });
    });
    draw();
  });
}

async function spWeeks(F, head, bind) {
  const d = await api('GET', '/api/salespay?month=' + F.month);
  const rows = d.rows.filter(r => r.weeks.some(w => w.bonus || w.count || w.paid || w.claw));
  // неделя на стыке месяцев может относиться к любому из двух
  const both = w => w.week.slice(0, 7) === w.end.slice(0, 7) ? [] : [w.week.slice(0, 7), w.end.slice(0, 7)];
  $('#main').innerHTML = head + `<p class="sub">Неделя — с понедельника по воскресенье и относится к месяцу, на который приходится её воскресенье. Неделю на стыке месяцев можно отнести к другому месяцу (как «ручные недели» в Бугмашине).</p>
    <div class="tablewrap"><table><tr><th>Неделя</th><th>Месяц выплаты</th>${rows.map(r => `<th class="n">${esc(r.name)}</th>`).join('')}</tr>
    ${d.weeks.map(w => `<tr><td>${spWeekName(w)}${w.overridden ? ' <span class="tag">вручную</span>' : ''}</td>
      <td>${both(w).length && !d.closed ? `<select data-wm="${w.week}" style="width:150px">${both(w).map(m => `<option value="${m}" ${m === F.month ? 'selected' : ''}>${monthLabel(m)}</option>`).join('')}</select>${w.overridden ? ` <button class="btn sm" data-wreset="${w.week}">По правилу</button>` : ''}` : monthLabel(F.month)}</td>
      ${rows.map(r => { const x = r.weeks.find(y => y.week === w.week) || {}; return `<td class="n">${x.bonus ? money(x.bonus) : '—'}${x.count ? `<br><span class="sub">${spDeals(x.count)}${x.pct ? ' · ' + spPct(x.pct) : ''}</span>` : ''}${x.paid ? '<br><span class="tag ok">выплачено</span>' : ''}${x.claw ? `<br><span class="tag bad">−${money(x.claw)}</span>` : ''}</td>`; }).join('')}</tr>`).join('')}
    ${rows.length ? `<tr><td><b>Итого</b></td><td></td>${rows.map(r => `<td class="n"><b>${money(r.weeks_bonus)}</b></td>`).join('')}</tr>` : ''}</table></div>
    ${rows.length ? '' : '<p class="sub">В этом месяце бонусов за недели нет.</p>'}`;
  bind();
  $$('[data-wm]').forEach(s => s.onchange = run(async () => {
    await api('POST', '/api/salespay/weeks', { week: s.dataset.wm, month: s.value });
    toast(`Неделя отнесена к месяцу: ${monthLabel(s.value)}`); viewSalesPay();
  }));
  $$('[data-wreset]').forEach(b => b.onclick = run(async () => {
    await api('POST', '/api/salespay/weeks', { week: b.dataset.wreset, month: '' });
    toast('Неделя снова по правилу воскресенья'); viewSalesPay();
  }));
}

async function spJournal(F, head, bind) {
  const [rows, st] = await Promise.all([api('GET', '/api/salespay/journal?month=' + F.month), api('GET', '/api/salespay/staff')]);
  const staffOpts = st.staff.filter(s => !s.archived_from || s.archived_from > F.month).map(s => `<option value="${s.id}">${esc(s.name)}</option>`).join('');
  const sum = rows.reduce((a, x) => a + (x.bonus || 0), 0);
  $('#main').innerHTML = head + `<p class="sub">Каждая сделка месяца и что по ней начислено. Сделка даёт бонус, когда клиент заплатил: до 800 000 ₸ — половину суммы, дороже — сразу, 6+6 — 30%, 4+6 — любую оплату. Процент недели — 10%, с 2 сделок за неделю — 15%; сделка дороже 1 500 000 ₸ — фикс 200 000 ₸.</p>
    <div class="tiles">${spTile('', 'Сделок', rows.length)}${spTile('ok', 'В бонусе', rows.filter(x => x.eligible).length)}${spTile('', 'Бонус по сделкам', money(sum), 'ЦЕНТР и РОП — во вкладке «Недели»')}</div>
    <div class="tablewrap"><table><tr><th>Дата</th><th>Клиент</th><th>Программа</th><th>Продажник</th><th class="n">Сумма</th><th class="n">Оплачено</th><th class="n">Бонус</th><th>Почему</th></tr>
    ${rows.map(x => `<tr><td>${fd(x.date)}<br><span class="sub">${weekLabel(x.week)}</span></td><td><a href="#" data-jdeal="${x.deal_id}">${esc(x.client || 'без клиента')}</a>${x.contract_no ? ` <span class="sub">№${esc(x.contract_no)}</span>` : ''}</td><td>${esc(x.program || '—')}</td>
      <td>${x.seller ? esc(x.seller) : `<select data-dseller="${x.deal_id}" style="width:180px"><option value="">— чья продажа? —</option>${staffOpts}</select>`}</td>
      <td class="n">${money(x.amount)}</td><td class="n">${money(x.paid)}</td>
      <td class="n">${x.bonus ? `<b>${money(x.bonus)}</b>${x.fixed ? '<br><span class="sub">фикс</span>' : x.pct ? `<br><span class="sub">${spPct(x.pct)}</span>` : ''}` : x.eligible ? '<span class="tag ok">в бонусе</span>' : '—'}${x.week_paid ? '<br><span class="tag ok">неделя выплачена</span>' : ''}</td>
      <td class="sub">${esc(x.why)}</td></tr>`).join('') || '<tr><td colspan="8" class="sub">Сделок в этом месяце нет</td></tr>'}</table></div>`;
  bind();
  $$('[data-jdeal]').forEach(a => a.onclick = e => { e.preventDefault(); dealDialog(+a.dataset.jdeal, viewSalesPay); });
}

async function spReport(F, head, bind) {
  const d = await api('GET', '/api/salespay/report');
  $('#main').innerHTML = head + `<div class="tablewrap"><table><tr><th>Месяц</th><th class="n">Оклады</th><th class="n">Бонусы с продаж</th><th class="n">Ручные</th><th class="n">Удержания</th><th class="n">Авансы</th><th class="n">Начислено</th><th class="n">Выплачено</th><th class="n">Осталось</th><th class="n">Долг</th></tr>
    ${d.months.map(m => `<tr class="click" data-rm="${m.month}"><td><b>${monthLabel(m.month)}</b>${m.closed ? ' <span class="tag">закрыт</span>' : ''}</td><td class="n">${money(m.salary)}</td><td class="n">${money(m.sales)}</td><td class="n">${money(m.manual)}</td>
      <td class="n">${m.deduction ? '−' + money(m.deduction) : '—'}</td><td class="n">${money(m.advance)}</td><td class="n"><b>${money(m.gross)}</b></td><td class="n">${money(m.paid)}</td>
      <td class="n">${m.remaining ? `<b>${money(m.remaining)}</b>` : '—'}</td><td class="n">${m.debt ? `<span class="tag bad">${money(m.debt)}</span>` : '—'}</td></tr>`).join('') || '<tr><td colspan="10" class="sub">Пока пусто</td></tr>'}</table></div>
    ${d.staff.length ? `<h3 style="margin-top:16px">Начислено по сотрудникам</h3><div class="tablewrap"><table><tr><th>Сотрудник</th>${d.months.map(m => `<th class="n">${monthLabel(m.month)}</th>`).join('')}</tr>
      ${d.staff.map(n => `<tr><td>${esc(n)}</td>${d.months.map(m => `<td class="n">${m.by_staff[n] ? money(m.by_staff[n]) : '—'}</td>`).join('')}</tr>`).join('')}</table></div>` : ''}
    <p class="sub">Нажмите на месяц, чтобы открыть его ведомость.</p>`;
  bind();
  $$('[data-rm]').forEach(tr => tr.onclick = () => { F.month = tr.dataset.rm; F.tab = 'sheet'; viewSalesPay(); });
}

async function spStaff(F, head, bind) {
  const d = await api('GET', '/api/salespay/staff');
  const dept = id => (d.depts.find(x => x.id === id) || {}).name || '—';
  const set = d.settings;
  const chk = (k, t) => `<label class="chk"><input type="checkbox" name="${k}" ${set[k] === '1' ? 'checked' : ''}><span>${t}</span></label>`;
  $('#main').innerHTML = head + `<div class="panel" style="max-width:760px"><h3>Что может менеджер продаж</h3>
      <p class="sub">Учётку продажнику создаёт директор в «Сотрудниках» с должностью «Менеджер продаж» — карточка здесь появится сама. Продажник видит только свои сделки, оплаты, недели и бонусы; чужие деньги и студентов отдела не видит.</p>
      <form id="spSet" style="display:grid;gap:4px;margin-top:8px">
        ${chk('sp_sell_create', 'Сам заводит свои сделки')}${chk('sp_sell_pay', 'Сам вносит оплаты и график по своим сделкам')}${chk('sp_sell_salary', 'Видит свою зарплату: оклад, бонусы по неделям, аванс')}
        <label class="f" style="width:280px;margin-top:8px">Бонус с продаж считается сам с месяца<input type="month" name="sp_auto_from" value="${esc(set.sp_auto_from)}" required></label>
        <div class="row"><button class="btn p">Сохранить</button></div></form></div>
    <div class="bar" style="margin-top:6px"><h3>Сотрудники продаж</h3><button class="btn p" id="spAddS">+ Сотрудник</button></div>
    <div class="tablewrap"><table><tr><th>ФИО</th><th>Учётка Qoldau</th><th>Вид бонуса</th><th>Отдел</th><th class="n">Оклад</th><th>Принят</th><th></th></tr>
    ${d.staff.map(s => `<tr><td><b>${esc(s.name)}</b>${s.position ? `<br><span class="sub">${esc(s.position)}</span>` : ''}${s.archived_from ? `<br><span class="tag">в архиве с ${monthLabel(s.archived_from)}</span>` : ''}</td>
      <td>${s.user_id ? esc(s.user_name) + (s.user_role && s.user_role !== 'sales' ? `<br><span class="sub">${esc(S.meta.roles[s.user_role] || s.user_role)}</span>` : '') : '<span class="tag warn">нет — не сможет войти</span>'}</td>
      <td>${esc(d.kinds[s.kind] || s.kind)}${s.rule.skip_special ? '<br><span class="sub">без 4+6/6+6</span>' : ''}</td><td>${esc(dept(s.dept_id))}</td><td class="n">${money(s.salary)}</td><td>${fd(s.hire_date) || '—'}</td>
      <td class="n"><button class="btn sm" data-spe="${s.id}">Изменить</button></td></tr>`).join('') || '<tr><td colspan="7" class="sub">Пока никого</td></tr>'}</table></div>
    <div class="bar" style="margin-top:6px"><h3>Отделы</h3><button class="btn" id="spAddD">+ Отдел</button></div>
    <div class="tablewrap"><table><tr><th>Отдел</th><th>Тип</th><th class="n">План на месяц</th><th></th></tr>
    ${[...d.depts.filter(x => !x.archived), ...d.depts.filter(x => x.archived)].map(x => `<tr${x.archived ? ' style="opacity:.6"' : ''}><td>${esc(x.name)}${x.archived ? ' <span class="tag">в архиве — нигде не виден</span>' : ''}</td><td>${esc(SP_DEPT_KINDS[x.kind] || x.kind)}</td><td class="n">${x.plan ? money(x.plan) : '—'}</td>
      <td class="n" style="white-space:nowrap">${x.archived ? '' : `<button class="btn sm" data-spd="${x.id}">Изменить</button> `}<button class="btn sm" data-spda="${x.id}" data-on="${x.archived ? 0 : 1}">${x.archived ? 'Вернуть' : 'В архив'}</button></td></tr>`).join('') || '<tr><td colspan="4" class="sub">Отделов нет</td></tr>'}</table></div>
    <p class="sub">«В архив» — отдел и его люди пропадают из «Зарплаты», «Плана продаж» и «Отдела продаж»; вся история остаётся. «Вернуть» — всё снова на месте.</p>`;
  $$('[data-spda]').forEach(b => b.onclick = run(async () => {
    const x = d.depts.find(y => y.id === +b.dataset.spda), on = b.dataset.on === '1';
    if (on && !confirm(`Убрать отдел «${x.name}» в архив? Он и его люди пропадут из «Зарплаты», «Плана продаж» и «Отдела продаж». История останется, вернуть можно здесь же.`)) return;
    await api('PATCH', '/api/salespay/depts/' + x.id, { archived: on }); toast(on ? 'Отдел в архиве' : 'Отдел возвращён'); spStaff(F, head, bind);
  }));
  bind();
  const f = $('#spSet');
  f.onsubmit = run(async e => {
    e.preventDefault();
    const b = { sp_auto_from: f.sp_auto_from.value };
    ['sp_sell_create', 'sp_sell_pay', 'sp_sell_salary'].forEach(k => b[k] = f[k].checked ? '1' : '0');
    await api('POST', '/api/salespay/settings', b); toast('Сохранено');
  });
  $('#spAddS').onclick = () => spStaffDialog(null, d);
  $('#spAddD').onclick = () => spDeptDialog(null);
  $$('[data-spe]').forEach(b => b.onclick = () => spStaffDialog(d.staff.find(s => s.id === +b.dataset.spe), d));
  $$('[data-spd]').forEach(b => b.onclick = () => spDeptDialog(d.depts.find(x => x.id === +b.dataset.spd)));
}

function spStaffDialog(s, d) {
  const isNew = !s;
  s = s || { name: '', position: '', kind: 'manager', dept_id: null, user_id: null, salary: 0, hire_date: '', salary_from: '', archived_from: '', rule: {} };
  const r = s.rule || {};
  const taken = new Set(d.staff.filter(x => x.user_id && x.id !== s.id).map(x => x.user_id));
  const num = (name, label, v, step = '1', extra = '') => `<label class="f">${label}<input type="number" name="${name}" min="0" step="${step}" value="${v}" ${extra}></label>`;
  modal(`<h2>${isNew ? 'Новый сотрудник продаж' : esc(s.name)}</h2><form id="spSF" style="display:grid;gap:10px">
    <div class="grid2"><label class="f">ФИО<input name="name" required maxlength="200" value="${esc(s.name)}"></label><label class="f">Должность<input name="position" maxlength="200" value="${esc(s.position)}"></label></div>
    <div class="grid2"><label class="f">Учётка Qoldau (чтобы входил и видел своё)<select name="user_id"><option value="0">— нет —</option>${d.users.filter(u => !taken.has(u.id)).map(u => `<option value="${u.id}" ${u.id === s.user_id ? 'selected' : ''}>${esc(u.name)} · ${esc(S.meta.roles[u.role] || u.role)}</option>`).join('')}</select></label>
      <label class="f">Отдел<select name="dept_id"><option value="0">— нет —</option>${d.depts.filter(x => !x.archived || x.id === s.dept_id).map(x => `<option value="${x.id}" ${x.id === s.dept_id ? 'selected' : ''}>${esc(x.name)}</option>`).join('')}</select></label></div>
    <div class="grid2"><label class="f">Вид бонуса<select name="kind">${Object.entries(d.kinds).map(([k, v]) => `<option value="${k}" ${k === s.kind ? 'selected' : ''}>${esc(v)}</option>`).join('')}</select></label>${num('salary', 'Оклад в месяц, ₸', s.salary || 0, '1000')}</div>
    <div class="grid2"><label class="f">Дата найма<input type="date" name="hire_date" value="${esc(s.hire_date)}"></label><label class="f">Оклад с даты (если позже найма)<input type="date" name="salary_from" value="${esc(s.salary_from)}"></label></div>
    <label class="f" style="max-width:280px">В архиве с месяца (пусто — работает)<input type="month" name="archived_from" value="${esc(s.archived_from)}"></label>
    ${isNew ? '<p class="sub">Правила бонуса — по умолчанию для выбранного вида; поменять можно после сохранения.</p>' : `<details class="panel"><summary><b>Правила бонуса</b></summary><div style="display:grid;gap:10px;margin-top:10px">
      <label class="row sub" style="gap:6px"><input type="checkbox" name="weekly" ${r.weekly ? 'checked' : ''}> Недельный % с личных продаж</label>
      <div class="grid2">${num('low_pct', '% за неделю', r.low_pct ?? 10, '0.1', 'max="100"')}${num('high_pct', '% при многих сделках за неделю', r.high_pct ?? 15, '0.1', 'max="100"')}</div>
      <div class="grid2">${num('min_high', 'Сколько сделок за неделю для повышенного %', r.min_high || 2)}${num('big_from', 'Крупная сделка — дороже, ₸', r.big_from || 0, '1000')}</div>
      <div class="grid2">${num('big_bonus', 'Фикс за крупную сделку, ₸', r.big_bonus || 0, '1000')}${num('pct', s.kind === 'center' ? '% от оплат за неделю (ЦЕНТР)' : s.kind === 'rop' ? '% от договоров отдела за неделю (РОП)' : '% для ЦЕНТРА или РОПа', r.pct || 0, '0.1', 'max="100"')}</div>
      <div class="grid2">${num('dept_pct', '% от выручки отдела за месяц (делится поровну)', r.dept_pct || 0, '0.1', 'max="100"')}</div>
      <label class="row sub" style="gap:6px"><input type="checkbox" name="skip_special" ${r.skip_special ? 'checked' : ''}> Не начислять по 4+6, 6+6 и сделкам «без комиссии»</label>
      ${r.plan ? '<p class="sub">Есть ставка по плану отдела (перенесена из Бугмашины) — она сохраняется.</p>' : ''}
      <p class="sub">Если поменять вид бонуса, правила станут по умолчанию для нового вида.</p></div></details>`}
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#spSF', el).onsubmit = run(async e => {
      e.preventDefault(); const f = e.target;
      const body = { name: f.name.value, position: f.position.value, kind: f.kind.value, dept_id: +f.dept_id.value, user_id: +f.user_id.value, salary: +f.salary.value || 0, hire_date: f.hire_date.value, salary_from: f.salary_from.value, archived_from: f.archived_from.value };
      if (!isNew && f.kind.value === s.kind) {
        body.rule = { ...r, weekly: f.weekly.checked, low_pct: +f.low_pct.value || 0, high_pct: +f.high_pct.value || 0, min_high: +f.min_high.value || 2, big_from: +f.big_from.value || 0, big_bonus: +f.big_bonus.value || 0, pct: +f.pct.value || 0, dept_pct: +f.dept_pct.value || 0, skip_special: f.skip_special.checked };
      }
      if (isNew) await api('POST', '/api/salespay/staff', body); else await api('PATCH', '/api/salespay/staff/' + s.id, body);
      close(); toast('Сохранено'); viewSalesPay();
    });
  });
}

function spDeptDialog(x) {
  const isNew = !x;
  x = x || { name: '', kind: 'sales', plan: 0 };
  modal(`<h2>${isNew ? 'Новый отдел' : esc(x.name)}</h2><form id="spDF" style="display:grid;gap:10px">
    <label class="f">Название<input name="dname" required maxlength="200" value="${esc(x.name)}"></label>
    <div class="grid2"><label class="f">Тип<select name="kind">${Object.entries(SP_DEPT_KINDS).map(([k, v]) => `<option value="${k}" ${k === x.kind ? 'selected' : ''}>${v}</option>`).join('')}</select></label>
      <label class="f">План выручки на месяц, ₸<input type="number" name="plan" min="0" step="1000" value="${x.plan || 0}"></label></div>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#spDF', el).onsubmit = run(async e => {
      e.preventDefault(); const f = e.target;
      const body = { name: f.dname.value, kind: f.kind.value, plan: +f.plan.value || 0 };
      if (isNew) await api('POST', '/api/salespay/depts', body); else await api('PATCH', '/api/salespay/depts/' + x.id, body);
      close(); toast('Сохранено'); viewSalesPay();
    });
  });
}

const spImportReport = r => `<div class="tiles">${spTile('', 'Сотрудников', r.staff, `новых ${r.staff_new}${r.staff_kept ? ` · уже менялись в Qoldau: ${r.staff_kept}` : ''}`)}${spTile('', 'Отделов', r.depts)}
    ${spTile('', 'Месяцев ведомости', r.months, `записей ${r.items}, новых ${r.items_new}`)}${spTile('', 'Выплаты', r.payouts, `новых ${r.payouts_new}`)}
    ${spTile('', 'Выплаты недель', r.weeks, `новых ${r.weeks_new}`)}${spTile('', 'Сделкам укажется продажник', r.deals_seller, r.deals_missing ? `сделок нет в Qoldau: ${r.deals_missing}` : '')}</div>
  ${r.closed.length ? `<p>Закрытые месяцы: ${r.closed.map(monthLabel).join(', ')} — после переноса заморозятся.</p>` : ''}
  ${r.overrides || r.snapshots || r.adv_linked ? `<p class="sub">Ручных недель: ${r.overrides}, снимков месяцев: ${r.snapshots}, авансов связано с сотрудниками: ${r.adv_linked}.</p>` : ''}
  ${r.linked.length ? `<p class="sub">Привязаны к учёткам Qoldau по ФИО: ${r.linked.map(esc).join(', ')}</p>` : ''}
  ${r.unlinked.length ? `<div class="banner warn">Без учётки Qoldau (в зарплату попадут, но войти не смогут): ${r.unlinked.map(esc).join(', ')}</div>` : ''}
  ${r.problems.length ? `<div class="banner warn"><b>Проверьте:</b><ul style="margin:6px 0 0;padding-left:18px">${r.problems.map(p => `<li>${esc(p)}</li>`).join('')}</ul></div>` : ''}`;

function spImportDialog() {
  let file = null;
  modal(`<h2>Перенос зарплаты продаж из Бугмашины</h2>
    <p>Нужна та же выгрузка таблицы <b>app_state</b>, что и для сделок, расходов и авансов.</p>
    <p class="sub">Сначала перенесите сделки («Продажи» → «Перенести из Бугмашины») и авансы («Аванс»): по ним проставятся продажники у сделок и авансы в ведомости.
      Программа сначала покажет, что будет перенесено, и ничего не запишет. Сотрудники привязываются к учёткам Qoldau по ФИО, если совпадение однозначное, остальных директор привяжет в «Сотрудниках и отделах».
      Повторный перенос не создаёт дублей и не трогает то, что уже поменяли в Qoldau. Саму Бугмашину перенос не меняет.</p>
    <div class="row"><label class="btn p upl">Выбрать файл<input type="file" id="spFile" accept=".csv,.json"></label><span class="sub" id="spName"></span></div>
    <div id="spRes" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.width = 'min(820px,96vw)'; el.style.maxWidth = '820px';
    const send = async commit => {
      const fdata = new FormData(); fdata.append('file', file); if (commit) fdata.append('commit', '1');
      const r = await fetch('/api/salespay/import', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fdata, credentials: 'same-origin' });
      const res = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(res.error || 'Не получилось прочитать файл');
      return res;
    };
    $('#spFile', el).onchange = run(async ev => {
      file = ev.target.files[0]; ev.target.value = ''; if (!file) return;
      $('#spName', el).textContent = file.name + ' · читаю…';
      const r = await send(false).finally(() => { $('#spName', el).textContent = file.name; });
      $('#spRes', el).innerHTML = spImportReport(r) + '<button class="btn p" id="spGo">Перенести</button>';
      $('#spGo', el).onclick = run(async () => {
        $('#spGo', el).disabled = true;
        const res = await send(true).catch(err => { $('#spGo', el).disabled = false; throw err; });
        close(); toast(`Перенесено: сотрудников ${res.staff}, записей ведомости ${res.items}, выплат ${res.payouts + res.weeks}`);
        if (S.spay) S.spay.tab = 'sheet';
        viewSalesPay();
      });
    });
  });
}

// ---------- менеджер продаж: только своё ----------
async function viewMySales() {
  const F = S.mys || (S.mys = { month: thisMonth() });
  const d = S.mysData = await api('GET', '/api/my/sales' + (F.month ? '?month=' + F.month : ''));
  const t = d.totals, pm = d.perms;
  $('#main').innerHTML = `<div class="bar"><div><h1>Мои продажи</h1></div>
    <div class="row"><input type="month" id="myM" value="${esc(F.month)}" style="width:170px"><label class="row sub" style="gap:4px"><input type="checkbox" id="myAll" ${F.month ? '' : 'checked'}> все месяцы</label>${pm.create ? '<button class="btn p" id="myAdd">+ Сделка</button>' : ''}</div></div>
    <div class="tiles">${spTile('', 'Сделок', t.count)}${spTile('', 'Сумма договоров', money(t.amount))}${spTile('ok', 'Оплачено', money(t.paid))}${spTile(t.left ? 'warn' : '', 'Долг клиентов', money(t.left))}</div>
    ${d.pay ? mySalary(d.pay, d) : ''}
    <h3>Сделки</h3>
    <div class="tablewrap"><table><tr><th>Дата</th><th>Клиент</th><th>Программа</th><th class="n">Сумма</th><th class="n">Оплачено</th><th class="n">Долг</th><th>Статус</th><th>Бонус</th></tr>
    ${d.deals.map(x => `<tr class="click" data-myd="${x.id}"><td>${fd(x.date)}</td><td><b>${dealName(x)}</b></td><td>${esc(x.program || '—')}</td><td class="n">${money(x.amount)}</td><td class="n">${money(x.paid)}</td>
      <td class="n">${x.left ? money(x.left) : '—'}${x.overdue ? `<br><span class="tag bad">просрочка ${days(x.overdue)}</span>` : x.next_due ? `<br><span class="sub">до ${fd(x.next_due)}</span>` : ''}</td><td>${payTag(x.status)}</td>
      <td>${x.eligible ? '<span class="tag ok">в бонусе</span>' : '<span class="sub">ждёт оплаты</span>'}</td></tr>`).join('') || `<tr><td colspan="8" class="sub">${F.month ? 'В этом месяце сделок нет.' : 'Сделок пока нет.'}${pm.create ? ' Нажми «+ Сделка».' : ''}</td></tr>`}</table></div>
    <p class="sub">Сделка попадает в бонус, когда клиент заплатил: до 800 000 ₸ — половину суммы, дороже — сразу; 6+6 — 30%; 4+6 — любую оплату. Неделя — с понедельника по воскресенье, относится к месяцу своего воскресенья.</p>`;
  $('#myM').onchange = e => { F.month = e.target.value || thisMonth(); viewMySales(); };
  $('#myAll').onchange = e => { F.month = e.target.checked ? '' : thisMonth(); viewMySales(); };
  if ($('#myAdd')) $('#myAdd').onclick = () => myDealNew(d);
  $$('[data-myd]').forEach(r => r.onclick = () => myDealDialog(+r.dataset.myd));
  // свой личный план на месяц, без плана отдела (salesplan.js); РОП ставит планы в «Отделе продаж»
  if (S.me.role !== 'rop') { const box = document.createElement('div'); $('#main .bar').after(box); salesPlanBlock(box, F.month || thisMonth()); }
}

function mySalary(p, d) {
  const r = d.rule || {}, k = d.staff.kind;
  const rule = k === 'center' ? `${spPct(r.pct)} от оплат клиентов за неделю` : k === 'rop' ? `${spPct(r.pct)} от договоров отдела за неделю`
    : k === 'manager' && r.weekly ? `${spPct(r.low_pct)} за неделю, от ${r.min_high} ${plural(r.min_high, 'сделки', 'сделок', 'сделок')} за неделю — ${spPct(r.high_pct)}${r.big_bonus ? `; сделка дороже ${money(r.big_from)} — ${money(r.big_bonus)}` : ''}` : esc(d.staff.kind_name);
  const weeks = p.weeks.filter(w => w.bonus || w.count || w.claw || w.paid);
  return `<div class="panel"><div class="row"><h3 style="margin:0">Моя зарплата · ${monthLabel(p.month)}</h3>${p.frozen ? '<span class="tag">месяц закрыт</span>' : ''}<span class="sub" style="margin-left:auto">${rule}</span></div>
    <div class="tiles" style="margin-top:10px">${spTile('', 'Оклад', money(p.salary))}${spTile('', 'Бонус с продаж', money(p.sales_bonus))}${p.manual_bonus ? spTile('', 'Другие бонусы', money(p.manual_bonus)) : ''}${p.deduction ? spTile('bad', 'Удержания', '−' + money(p.deduction)) : ''}
      ${spTile('', 'Начислено', money(p.gross), p.advance ? `аванс ${money(p.advance)}` : '')}${spTile('ok', 'Выплачено', money(p.paid_total))}${spTile(p.remaining ? 'warn' : '', 'Осталось получить', money(p.remaining))}
      ${p.advance_debt ? spTile('bad', 'Долг по авансу', money(p.advance_debt), 'вычтется в следующем месяце') : ''}</div>
    <div class="tablewrap"><table><tr><th>Неделя</th><th class="n">Сделок в бонусе</th><th class="n">${k === 'center' ? 'Пришло денег' : 'Сумма'}</th><th class="n">%</th><th class="n">Снято за возвраты</th><th class="n">Бонус</th><th>Выплата</th></tr>
    ${weeks.map(w => `<tr><td>${spWeekName(w)}${w.ended ? '' : ' <span class="sub">идёт</span>'}</td><td class="n">${w.count || '—'}</td><td class="n">${money(k === 'center' ? w.money : w.gross)}</td><td class="n">${w.pct ? spPct(w.pct) : '—'}</td>
      <td class="n">${w.claw ? '−' + money(w.claw) : '—'}</td><td class="n"><b>${money(w.bonus)}</b></td><td>${w.paid ? `<span class="tag ok">выплачено ${money(w.paid_amount)}</span>` : '—'}</td></tr>`).join('') || '<tr><td colspan="7" class="sub">Бонусов за недели пока нет</td></tr>'}</table></div>
    ${p.items.length ? `<p class="sub" style="margin-top:8px">${p.items.map(it => `${fd(it.date)} · ${esc(SP_ITEM[it.kind] || it.kind)} ${it.kind === 'deduction' ? '−' : ''}${money(it.amount)}${it.note ? ' · ' + esc(it.note) : ''}`).join('<br>')}</p>` : ''}</div>`;
}

function myDealNew(d) {
  modal(`<h2>Новая сделка</h2><form id="mdF" style="display:grid;gap:10px">
    <div class="grid2"><label class="f">ФИО клиента<input name="client" required maxlength="200"></label><label class="f">Телефон<input name="phone" maxlength="50"></label></div>
    <div class="grid2"><label class="f">Дата договора<input type="date" name="date" value="${today()}" max="${today()}" required></label><label class="f">№ договора${CONTRACT_HINT}<input name="contract_no" maxlength="100"></label></div>
    <div class="grid2"><label class="f">Программа<input name="program" list="myProg" placeholder="1, 4+1, 4+6, 6+6 или своё"></label><label class="f">Сумма договора, ₸<input type="number" name="amount" min="0" step="1" required></label></div>
    ${d.perms.pay ? `<div class="grid2"><label class="f">Первая оплата, ₸<input type="number" name="first" min="0" step="1" placeholder="если уже заплатили"></label><label class="f">Способ оплаты<select name="method">${PAY_METHODS.map(([k, v]) => `<option value="${k}">${v}</option>`).join('')}</select></label></div>` : ''}
    <label class="f">Заметка<input name="note" maxlength="500"></label>
    <datalist id="myProg">${PROGRAMS.map(p => `<option value="${p}">`).join('')}</datalist>
    <p class="sub">Менеджером в сделке будешь ты. После «Создать» откроется карточка клиента: заполни данные, прикрепи договор и чеки и отправь в сбор документов.</p>
    <div class="row"><button class="btn p">Создать</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    fillContractNo($('#mdF', el).contract_no);
    $('#mdF', el).onsubmit = run(async e => {
      e.preventDefault(); const f = e.target;
      const body = { client: f.client.value, phone: f.phone.value, date: f.date.value, contract_no: f.contract_no.value, contract_auto: contractAuto(f.contract_no), program: f.program.value, amount: +f.amount.value || 0, note: f.note.value };
      if (f.first && +f.first.value) { body.first_payment = +f.first.value; body.payment_method = f.method.value; }
      const r = await api('POST', '/api/my/deals', body);
      close(); toast('Сделка создана. Теперь заполни данные клиента'); await viewMySales();
      clientDialog({ form: { name: body.client, phone: body.phone }, deal_id: r.id, _deal: { id: r.id, client: body.client, contract_no: body.contract_no, date: body.date, amount: body.amount } });
    });
  });
}

function myDealDialog(id) {
  const d = S.mysData, x = d && d.deals.find(y => y.id === id);
  if (!x) return;
  const pay = d.perms.pay;
  modal(`<h2 style="margin-bottom:4px">${dealName(x)}</h2>
    <div class="row" style="margin-bottom:10px">${payTag(x.status)}${x.refund ? `<span class="tag bad">возврат ${money(x.refund)}</span>` : ''}${x.eligible ? '<span class="tag ok">в бонусе</span>' : ''}</div>
    <div class="tiles">${spTile('', 'Сумма договора', money(x.amount))}${spTile('ok', 'Оплачено', money(x.paid))}${spTile(x.left ? 'warn' : '', 'Долг', money(x.left))}</div>
    <p class="sub">${fd(x.date)}${x.program ? ' · ' + esc(x.program) : ''}${x.phone ? ' · ' + esc(x.phone) : ''} · неделя ${weekLabel(x.week)}, месяц ${monthLabel(x.month)}</p>
    <h3>Оплаты</h3><div class="tablewrap"><table><tr><th>Дата</th><th class="n">Сумма</th><th>Способ</th><th>Заметка</th><th>Чек</th></tr>
      ${(x.payments || []).map(p => `<tr><td>${fd(p.date)}</td><td class="n">${money(p.amount)}</td><td>${esc(methodName(p.method))}</td><td>${esc(p.note)}</td><td data-prc="${p.id}"></td></tr>`).join('') || '<tr><td colspan="5" class="sub">Оплат нет</td></tr>'}</table></div>
    ${pay ? `<form id="myPay" class="row" style="margin-top:8px"><input type="date" name="date" value="${today()}" max="${today()}" required style="width:160px"><input type="number" name="amount" min="1" step="1" placeholder="Сумма, ₸" required style="width:140px">
      <select name="method" style="width:140px">${PAY_METHODS.map(([k, v]) => `<option value="${k}">${v}</option>`).join('')}</select><input name="note" placeholder="Заметка" maxlength="500" style="width:160px"><button class="btn">+ Оплата</button></form>` : ''}
    <h3 style="margin-top:14px">График оплат</h3><div class="tablewrap"><table><tr><th>Срок</th><th class="n">Сумма</th><th>Заметка</th></tr>
      ${(x.plan || []).map(p => `<tr><td>${fd(p.due)}</td><td class="n">${money(p.amount)}</td><td>${esc(p.note)}</td></tr>`).join('') || '<tr><td colspan="3" class="sub">Графика нет</td></tr>'}</table></div>
    ${pay ? `<form id="myPlan" class="row" style="margin-top:8px"><input type="date" name="date" required style="width:160px"><input type="number" name="amount" min="1" step="1" placeholder="Сумма, ₸" required style="width:140px"><input name="note" placeholder="Заметка" maxlength="500" style="width:160px"><button class="btn">+ Пункт графика</button></form>` : ''}
    <p class="sub" style="margin-top:10px">Исправить или удалить сделку и оплату может только директор.</p>
    <div class="row" style="margin-top:8px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.width = 'min(760px,96vw)'; el.style.maxWidth = '760px';
    dealReceiptsBind(el, x.id, true);
    const send = kind => run(async e => {
      e.preventDefault(); const f = e.target;
      await api('POST', `/api/my/deals/${x.id}/items`, { kind, date: f.date.value, amount: +f.amount.value || 0, method: f.method ? f.method.value : '', note: f.note.value });
      close(); toast(kind === 'plan' ? 'Пункт графика добавлен' : 'Оплата внесена');
      await viewMySales(); myDealDialog(x.id);
    });
    if ($('#myPay', el)) $('#myPay', el).onsubmit = send('payment');
    if ($('#myPlan', el)) $('#myPlan', el).onsubmit = send('plan');
  });
}

VIEWS.spay = viewSalesPay;
VIEWS.mysales = viewMySales;
