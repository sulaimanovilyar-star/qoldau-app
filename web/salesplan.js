'use strict';
// План отдела продаж (salesplan.go): общий план отдела и личные планы продажников на месяц.
// Выполнение — деньги, которые клиенты реально заплатили за месяц (не сумма договоров), и число продаж.
// Директор и администратор — «Продажи» → «План продаж», меняют в любой день. РОП — в «Отделе продаж»:
// план на следующий месяц ставит только в последние 5 дней месяца. Продажник видит свой план в «Мои продажи».

const spPlanPct = (fact, plan) => plan > 0 ? Math.round(fact * 100 / plan) : 0;

// salesPlanBlock: рисует план месяца в el. month — какой месяц открыть (пусто — текущий).
async function salesPlanBlock(el, month, opts = {}) {
  if (!el) return;
  const d = await api('GET', '/api/salesplan?month=' + (month || thisMonth())).catch(e => { el.innerHTML = `<p class="sub">${esc(e.message)}</p>`; return null; });
  if (!d || !el.isConnected) return;
  const M = d.month, edit = d.can_edit;
  const bar = (fact, plan) => plan > 0 ? `<div class="meter" style="max-width:220px"><i style="width:${Math.min(100, spPlanPct(fact, plan))}%"></i></div>` : '';
  const planCell = (x, attr) => edit
    ? `<input type="number" min="0" step="1000" value="${x.plan || ''}" placeholder="нет плана" ${attr} style="width:150px" aria-label="План, ₸">`
    : (x.plan ? money(x.plan) : '<span class="sub">нет плана</span>');
  const pct = x => x.plan > 0 ? `<b${spPlanPct(x.fact, x.plan) >= 100 ? ' style="color:var(--ok)"' : ''}>${spPlanPct(x.fact, x.plan)}%</b>` : '—';
  // по-простому (Iliyar, 2026-12-18): отдел продаж — общий план и сколько собрано, ниже продажники — план, собрано, процент
  const w = d.window || {};
  const note = d.rop && !d.full ? (edit ? `План на ${monthLabel(M)} можно поставить до ${fd(w.to)}.` : `План на ${monthLabel(M)} ставится с ${fd(w.from)} по ${fd(w.to)}.`) : '';
  el.innerHTML = `<div class="panel spplan">
    <div class="row" style="flex-wrap:wrap"><h3 style="margin:0">План продаж · ${esc(monthLabel(M))}</h3>
      <div class="smonth" style="margin-left:auto"><button class="btn sm" data-spm="-1" aria-label="Прошлый месяц">‹</button><button class="btn sm" data-spm="1" aria-label="Следующий месяц">›</button></div></div>
    <p class="sub" style="margin:6px 0 10px">Собрано — деньги, которые клиенты заплатили в этом месяце.${note ? ' ' + esc(note) : ''}</p>
    ${d.depts.map(dp => `<div class="spplan-d">
      <div class="row" style="flex-wrap:wrap;gap:12px;font-size:15px"><b>${esc(dp.name)}</b>
        ${dp.id ? `<span class="sub">общий план</span> ${planCell(dp, `data-pd="${dp.id}"`)} <span class="sub">собрано</span> <b>${money(dp.fact)}</b> ${pct(dp)}` : ''}</div>
      ${dp.id ? bar(dp.fact, dp.plan) : ''}
      <div class="tablewrap" style="margin-top:8px"><table><tr><th>Сотрудник</th><th>План</th><th class="n">Собрано</th><th class="n">%</th></tr>
      ${dp.members.map(m => `<tr><td>${esc(m.name)}${m.me ? ' <span class="tag">это ты</span>' : ''}</td><td>${planCell(m, `data-ps="${m.staff_id}"`)}</td>
        <td class="n">${money(m.fact)}</td><td class="n">${pct(m)}</td></tr>`).join('') || '<tr><td colspan="4" class="sub">Продажников нет</td></tr>'}</table></div></div>`).join('')
      || '<p class="sub">В отделе продаж пока нет продажников. Продажник — сотрудник с должностью «Менеджер продаж» в «Сотрудниках».</p>'}
  </div>`;
  $$('[data-spm]', el).forEach(b => b.onclick = () => salesPlanBlock(el, shiftMonth(M, +b.dataset.spm), opts));
  const save = (body, input) => run(async () => {
    await api('POST', '/api/salesplan', Object.assign({ month: M, amount: Math.max(0, Math.round(+input.value || 0)) }, body));
    toast('План сохранён'); salesPlanBlock(el, M, opts);
  })();
  $$('[data-pd]', el).forEach(i => i.onchange = () => save({ dept_id: +i.dataset.pd }, i));
  $$('[data-ps]', el).forEach(i => i.onchange = () => save({ staff_id: +i.dataset.ps }, i));
}

// «Продажи» → «План продаж» (директор и администратор)
async function viewSalesPlan() {
  $('#main').innerHTML = '<div class="bar"><div><h1>План продаж</h1></div></div><div id="spPlanBox"><p class="sub">Загрузка…</p></div>';
  await salesPlanBlock($('#spPlanBox'), S.spPlanMonth || thisMonth());
}
VIEWS.salesplan = viewSalesPlan;
NAV_ICON.salesplan = 'M3 3v18h18M7 15l4-4 3 3 5-6';

// для РОП: в последние 5 дней месяца сразу открыть следующий месяц (план на него ставится сейчас)
function spPlanDefaultMonth() {
  const t = new Date(), last = new Date(t.getFullYear(), t.getMonth() + 1, 0).getDate();
  return t.getDate() > last - 5 ? shiftMonth(thisMonth(), 1) : thisMonth();
}
