'use strict';
// План отдела продаж (salesplan.go): общий план отдела и личные планы продажников на месяц.
// Выполнение — деньги, которые клиенты реально заплатили за месяц (не сумма договоров), и число продаж.
// Директор и администратор — «Продажи» → «План продаж», меняют в любой день. РОП — в «Отделе продаж»:
// план на следующий месяц ставит только в последние 5 дней месяца. Продажник видит свой план в «Мои продажи».
// График (Iliyar, 2026-12-18): собрано по дням нарастающим итогом против плана, темп и «нужно в день»;
// «Отчёт по месяцам» — план и собрано по всем месяцам, по продажникам.

const spPlanPct = (fact, plan) => plan > 0 ? Math.round(fact * 100 / plan) : 0;
const SP_MON = ['янв', 'фев', 'мар', 'апр', 'май', 'июн', 'июл', 'авг', 'сен', 'окт', 'ноя', 'дек'];
const spMon = m => { const [y, mo] = m.split('-'); return `${SP_MON[+mo - 1]} ${y.slice(2)}`; };
const spShort = n => { const a = Math.abs(n); return a >= 1e6 ? (n / 1e6).toFixed(a % 1e6 ? 1 : 0).replace('.', ',') + ' млн' : a >= 1e3 ? Math.round(n / 1e3) + ' тыс' : String(n); };
const spNice = v => { if (v <= 0) return 1; const p = 10 ** Math.floor(Math.log10(v)), s = v / p; return (s <= 1 ? 1 : s <= 2 ? 2 : s <= 2.5 ? 2.5 : s <= 5 ? 5 : 10) * p; };
// spTicks: ровные деления оси (0, 1 млн, 2 млн…): шаг — круглое число, верх — первое деление не ниже максимума
const spTicks = max => { const step = spNice(Math.max(1, max) / 4), top = Math.max(step, Math.ceil(max / step) * step), out = []; for (let v = 0; v <= top + step / 2; v += step) out.push(v); return { top, out }; };

// spPace: темп месяца — сколько рабочих дней прошло и осталось, нужно в день, прогноз
function spPace(days, today, plan, fact) {
  const work = days.filter(x => x.work);
  if (!work.length) return null;
  const done = work.filter(x => x.day < today).length, left = work.length - done; // сегодня ещё можно собрать
  const started = days[0].day <= today, over = days[days.length - 1].day < today;
  return { total: work.length, done, left, started, over,
    perDay: plan > fact && left > 0 ? Math.ceil((plan - fact) / left) : 0,
    forecast: started && !over && done > 0 ? Math.round(fact / done * work.length) : 0,
    timePct: Math.round(done * 100 / work.length) };
}

// spLineChart: собрано нарастающим итогом (сплошная) против плана по рабочим дням (пунктир), с подсказкой при наведении
function spLineChart(box, days, today, plan) {
  if (!days.length) { box.innerHTML = ''; return; }
  const W = 720, H = 230, L = 58, R = 96, T = 14, B = 26, n = days.length;
  const totalWork = days.filter(x => x.work).length || 1;
  let cum = 0, wk = 0;
  const pts = days.map(x => { cum += x.fact; if (x.work) wk++; return { day: x.day, fact: x.fact, cum, plan: Math.round(plan * wk / totalWork), past: x.day <= today }; });
  const shown = pts.filter(p => p.past), last = shown[shown.length - 1];
  const { top, out: ticks } = spTicks(Math.max(plan, ...pts.map(p => p.cum), 1));
  const X = i => L + (n === 1 ? 0 : i * (W - L - R) / (n - 1)), Y = v => T + (H - T - B) * (1 - Math.max(0, v) / top);
  const path = (arr, k) => arr.map((p, i) => `${i ? 'L' : 'M'}${X(pts.indexOf(p)).toFixed(1)},${Y(p[k]).toFixed(1)}`).join('');
  const xl = [0, Math.floor((n - 1) / 2), n - 1].map(i => `<text x="${X(i)}" y="${H - 6}" text-anchor="${i === 0 ? 'start' : i === n - 1 ? 'end' : 'middle'}">${fd(pts[i].day).slice(0, 5)}</text>`).join('');
  box.innerHTML = `<div class="spch-leg"><span><i class="spch-k1"></i>Собрано</span>${plan ? '<span><i class="spch-k2"></i>План по дням</span>' : ''}</div>
    <div class="spch" style="position:relative"><svg viewBox="0 0 ${W} ${H}" role="img" aria-label="Собрано по дням против плана">
      ${ticks.map(v => `<line x1="${L}" x2="${W - R}" y1="${Y(v)}" y2="${Y(v)}" class="spch-g"/><text x="${L - 6}" y="${Y(v) + 4}" text-anchor="end">${spShort(v)}</text>`).join('')}
      ${xl}
      ${plan ? `<path d="${path(pts, 'plan')}" class="spch-plan"/><text x="${W - R + 6}" y="${Y(plan) + 4}" class="spch-lab">План ${spShort(plan)}</text>` : ''}
      ${shown.length ? `<path d="${path(shown, 'cum')}" class="spch-fact"/><circle cx="${X(pts.indexOf(last))}" cy="${Y(last.cum)}" r="4" class="spch-dot"/>
        <text x="${Math.min(W - R + 6, X(pts.indexOf(last)) + 8)}" y="${Y(last.cum) - 8}" class="spch-lab">Собрано ${spShort(last.cum)}</text>` : ''}
      <line class="spch-x" y1="${T}" y2="${H - B}" x1="0" x2="0" style="display:none"/>
      <rect x="${L}" y="${T}" width="${W - L - R}" height="${H - T - B}" fill="transparent" class="spch-hit"/>
    </svg><div class="spch-tip" hidden></div></div>`;
  const svg = $('svg', box), tip = $('.spch-tip', box), xline = $('.spch-x', box);
  const show = e => {
    const r = svg.getBoundingClientRect(), x = (e.clientX - r.left) * W / r.width;
    const i = Math.max(0, Math.min(n - 1, Math.round((x - L) * (n - 1) / (W - L - R)))), p = pts[i];
    xline.setAttribute('x1', X(i)); xline.setAttribute('x2', X(i)); xline.style.display = '';
    tip.innerHTML = `<b>${fd(p.day)}</b>${p.past ? `<div>Собрано к этому дню: <b>${money(p.cum)}</b></div><div>За день: ${money(p.fact)}</div>` : '<div class="sub">день ещё не наступил</div>'}${plan ? `<div>По плану к этому дню: ${money(p.plan)}</div>` : ''}`;
    tip.hidden = false;
    const px = X(i) * r.width / W;
    tip.style.left = Math.min(r.width - 230, Math.max(0, px + 12)) + 'px'; tip.style.top = '8px';
  };
  const hit = $('.spch-hit', box);
  hit.onmousemove = show; hit.onmouseleave = () => { tip.hidden = true; xline.style.display = 'none'; };
}

// salesPlanBlock: рисует план месяца в el. month — какой месяц открыть (пусто — текущий).
async function salesPlanBlock(el, month, opts = {}) {
  if (!el) return;
  const d = await api('GET', '/api/salesplan?month=' + (month || thisMonth())).catch(e => { el.innerHTML = `<p class="sub">${esc(e.message)}</p>`; return null; });
  if (!d || !el.isConnected) return;
  const M = d.month, edit = d.can_edit, days = d.days || [], today = d.today || '';
  const bar = (fact, plan) => plan > 0 ? `<div class="meter" style="max-width:260px"><i style="width:${Math.min(100, spPlanPct(fact, plan))}%"></i></div>` : '';
  const planCell = (x, attr) => edit
    ? `<input type="number" min="0" step="1000" value="${x.plan || ''}" placeholder="нет плана" ${attr} style="width:150px" aria-label="План, ₸">`
    : (x.plan ? money(x.plan) : '<span class="sub">нет плана</span>');
  const pct = x => x.plan > 0 ? `<b${spPlanPct(x.fact, x.plan) >= 100 ? ' style="color:var(--ok)"' : ''}>${spPlanPct(x.fact, x.plan)}%</b>` : '—';
  const w = d.window || {}, own = !d.full && !d.rop; // продажник: только его личный план, без строки отдела
  const note = d.rop && !d.full ? (edit ? `План на ${monthLabel(M)} можно поставить до ${fd(w.to)}.` : `План на ${monthLabel(M)} ставится с ${fd(w.from)} по ${fd(w.to)}.`) : '';
  const plan = d.depts.reduce((a, x) => a + (x.id ? x.plan : 0), 0) || d.depts.reduce((a, x) => a + x.members.reduce((b, m) => b + m.plan, 0), 0);
  const fact = d.depts.reduce((a, x) => a + x.fact, 0);
  const pace = spPace(days, today, plan, fact);
  // темп: выполнено столько-то % плана при пройденных стольких-то % рабочих дней
  const paceLine = !pace || !plan ? '' : pace.over ? `<span class="sub">Месяц закончился: выполнено ${spPlanPct(fact, plan)}% плана.</span>`
    : !pace.started ? `<span class="sub">Месяц ещё не начался: чтобы выполнить план, нужно по ${money(Math.ceil(plan / pace.total))} в рабочий день (${pace.total} рабочих дней).</span>`
    : `<span class="tag ${spPlanPct(fact, plan) >= pace.timePct ? 'ok' : 'warn'}">${spPlanPct(fact, plan) >= pace.timePct ? 'идёте в плане' : 'отстаёте от плана'}</span>
      <span class="sub">выполнено ${spPlanPct(fact, plan)}% плана, прошло ${pace.timePct}% рабочих дней (${pace.done} из ${pace.total})</span>
      ${pace.perDay ? `<span>· нужно <b>${money(pace.perDay)}</b> в рабочий день ещё ${pace.left} дн.</span>` : fact >= plan ? '<span class="tag ok">план выполнен</span>' : ''}
      ${pace.forecast ? `<span class="sub">· прогноз на месяц ${money(pace.forecast)}</span>` : ''}`;
  const need = m => pace && pace.started && !pace.over && m.plan > m.fact && pace.left ? money(Math.ceil((m.plan - m.fact) / pace.left)) : '—';
  el.innerHTML = `<div class="panel spplan">
    <div class="row" style="flex-wrap:wrap"><h3 style="margin:0">${own ? 'Мой план' : 'План продаж'} · ${esc(monthLabel(M))}</h3>
      <div class="row" style="margin-left:auto"><button class="btn sm" id="spRep">Отчёт по месяцам</button>
      <div class="smonth"><button class="btn sm" data-spm="-1" aria-label="Прошлый месяц">‹</button><button class="btn sm" data-spm="1" aria-label="Следующий месяц">›</button></div></div></div>
    <p class="sub" style="margin:6px 0 10px">Собрано — деньги, которые клиенты заплатили в этом месяце.${note ? ' ' + esc(note) : ''}</p>
    ${d.depts.map(dp => `<div class="spplan-d">
      ${own ? '' : `<div class="row" style="flex-wrap:wrap;gap:12px;font-size:15px"><b>${esc(dp.name)}</b>
        ${dp.id ? `<span class="sub">общий план</span> ${planCell(dp, `data-pd="${dp.id}"`)} <span class="sub">собрано</span> <b>${money(dp.fact)}</b> ${pct(dp)}` : ''}</div>`}
      ${dp.id ? bar(dp.fact, dp.plan) : ''}
      <div class="tablewrap" style="margin-top:8px"><table><tr><th>Сотрудник</th><th>План</th><th class="n">Собрано</th><th class="n">%</th><th class="n">Нужно в день</th></tr>
      ${dp.members.map(m => `<tr><td>${esc(m.name)}${m.me ? ' <span class="tag">это ты</span>' : ''}</td><td>${planCell(m, `data-ps="${m.staff_id}"`)}</td>
        <td class="n">${money(m.fact)}</td><td class="n">${pct(m)}</td><td class="n">${need(m)}</td></tr>`).join('') || '<tr><td colspan="5" class="sub">Продажников нет</td></tr>'}</table></div></div>`).join('')
      || '<p class="sub">В отделе продаж пока нет продажников. Продажник — сотрудник с должностью «Менеджер продаж» в «Сотрудниках».</p>'}
    ${days.length && d.depts.length ? `<div class="spplan-pace row" style="flex-wrap:wrap;gap:8px;margin:14px 0 6px">${paceLine}</div><div id="spChart"></div>
      <details style="margin-top:6px"><summary class="sub">Таблица по дням</summary><div class="tablewrap" style="margin-top:6px"><table><tr><th>День</th><th class="n">Пришло</th></tr>
      ${days.filter(x => x.fact).map(x => `<tr><td>${fd(x.day)}</td><td class="n">${money(x.fact)}</td></tr>`).join('') || '<tr><td colspan="2" class="sub">Оплат в этом месяце ещё не было</td></tr>'}</table></div></details>` : ''}
  </div>`;
  if ($('#spChart', el)) spLineChart($('#spChart', el), days, today, plan);
  $$('[data-spm]', el).forEach(b => b.onclick = () => salesPlanBlock(el, shiftMonth(M, +b.dataset.spm), opts));
  $('#spRep', el).onclick = () => spMonthsReport(m => salesPlanBlock(el, m, opts));
  const save = (body, input) => run(async () => {
    await api('POST', '/api/salesplan', Object.assign({ month: M, amount: Math.max(0, Math.round(+input.value || 0)) }, body));
    toast('План сохранён'); salesPlanBlock(el, M, opts);
  })();
  $$('[data-pd]', el).forEach(i => i.onchange = () => save({ dept_id: +i.dataset.pd }, i));
  $$('[data-ps]', el).forEach(i => i.onchange = () => save({ staff_id: +i.dataset.ps }, i));
}

// spMonthsReport: «Отчёт по месяцам» — столбцы «собрано» по месяцам с отметкой плана, таблица месяцев и итоги по продажникам.
// «Последние 12 месяцев» или «Все месяцы». Нажал на месяц — открывается план этого месяца.
async function spMonthsReport(openMonth) {
  const d = await api('GET', '/api/salesplan/months');
  const all = (d.months || []).slice();
  let showAll = false;
  modal('<p class="sub">Загрузка…</p>', (el, close) => {
    el.style.width = 'min(940px,96vw)'; el.style.maxWidth = '940px';
    const draw = () => {
      const list = showAll ? all : all.slice(-12);
      const sum = k => list.reduce((a, x) => a + (x[k] || 0), 0);
      const people = {};
      list.forEach(x => x.people.forEach(p => { const q = people[p.staff_id] || (people[p.staff_id] = { name: p.name, plan: 0, fact: 0, sales: 0, deals: 0, amount: 0 });
        q.plan += p.plan; q.fact += p.fact; q.sales += p.sales; q.deals += p.deals; q.amount += p.amount; }));
      const ppl = Object.values(people).sort((a, b) => b.fact - a.fact);
      const pc = (f, p) => p > 0 ? `${spPlanPct(f, p)}%` : '—';
      el.innerHTML = `<div class="row" style="flex-wrap:wrap"><h2 style="margin:0">Отчёт по продажам</h2>
          <div class="row" style="margin-left:auto"><button class="btn sm ${showAll ? '' : 'p'}" data-rr="12">Последние 12 месяцев</button><button class="btn sm ${showAll ? 'p' : ''}" data-rr="all">Все месяцы</button></div></div>
        <p class="sub" style="margin:6px 0 4px">Собрано — деньги, которые клиенты заплатили в месяце; отметка над столбцом — ${S.me.role === 'sales' ? 'твой план' : 'план отдела'}. Нажми на месяц, чтобы открыть его план.</p>
        <div id="spBars"></div>
        <div class="tablewrap" style="margin-top:10px"><table><tr><th>Месяц</th><th class="n">План</th><th class="n">Собрано</th><th class="n">%</th><th class="n">Договоров</th><th class="n">На сумму</th><th class="n">Продаж</th></tr>
          ${list.slice().reverse().map(x => `<tr class="click" data-rm="${x.month}"><td>${esc(monthLabel(x.month))}</td><td class="n">${x.plan ? money(x.plan) : '—'}</td><td class="n"><b>${money(x.fact)}</b></td><td class="n">${pc(x.fact, x.plan)}</td><td class="n">${x.deals}</td><td class="n">${money(x.amount)}</td><td class="n">${x.sales}</td></tr>`).join('') || '<tr><td colspan="7" class="sub">Данных нет</td></tr>'}
          <tr class="total"><td>Итого${showAll ? ' за всё время' : ' за 12 месяцев'}</td><td class="n">${money(sum('plan'))}</td><td class="n">${money(sum('fact'))}</td><td class="n">${pc(sum('fact'), sum('plan'))}</td><td class="n">${sum('deals')}</td><td class="n">${money(sum('amount'))}</td><td class="n">${sum('sales')}</td></tr></table></div>
        ${ppl.length ? `<h3 style="margin:16px 0 6px">По продажникам</h3><div class="tablewrap"><table><tr><th>Сотрудник</th><th class="n">План</th><th class="n">Собрано</th><th class="n">%</th><th class="n">Договоров</th><th class="n">Продаж</th></tr>
          ${ppl.map(p => `<tr><td>${esc(p.name)}</td><td class="n">${p.plan ? money(p.plan) : '—'}</td><td class="n"><b>${money(p.fact)}</b></td><td class="n">${pc(p.fact, p.plan)}</td><td class="n">${p.deals}</td><td class="n">${p.sales}</td></tr>`).join('')}</table></div>` : ''}
        <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`;
      spBarChart($('#spBars', el), list, m => { close(); openMonth(m); });
      $$('[data-rr]', el).forEach(b => b.onclick = () => { showAll = b.dataset.rr === 'all'; draw(); });
      $$('[data-rm]', el).forEach(r => r.onclick = () => { close(); openMonth(r.dataset.rm); });
    };
    draw();
  });
}

// spBarChart: столбец «собрано» на месяц, короткая отметка — план; наведение — подсказка, нажатие — открыть месяц
function spBarChart(box, list, onPick) {
  if (!list.length) { box.innerHTML = ''; return; }
  const W = 880, H = 220, L = 58, R = 10, T = 12, B = 26, n = list.length;
  const { top, out: ticks } = spTicks(Math.max(1, ...list.map(x => Math.max(x.fact, x.plan))));
  const slot = (W - L - R) / n, bw = Math.max(4, Math.min(44, slot - 2)); // 2px просвет между столбцами
  const Y = v => T + (H - T - B) * (1 - Math.max(0, v) / top), x0 = i => L + i * slot + (slot - bw) / 2;
  const every = Math.ceil(n / 12);
  box.innerHTML = `<div class="spch-leg"><span><i class="spch-k1"></i>Собрано</span><span><i class="spch-k3"></i>План</span></div>
    <div class="spch" style="position:relative"><svg viewBox="0 0 ${W} ${H}" role="img" aria-label="Собрано по месяцам и план">
    ${ticks.map(v => `<line x1="${L}" x2="${W - R}" y1="${Y(v)}" y2="${Y(v)}" class="spch-g"/><text x="${L - 6}" y="${Y(v) + 4}" text-anchor="end">${spShort(v)}</text>`).join('')}
    ${list.map((x, i) => { const y = Y(x.fact), h = Math.max(0, Y(0) - y), r = Math.min(4, h / 2, bw / 2);
      const bar = h > 0 ? `<path d="M${x0(i)},${Y(0)}V${y + r}Q${x0(i)},${y} ${x0(i) + r},${y}H${x0(i) + bw - r}Q${x0(i) + bw},${y} ${x0(i) + bw},${y + r}V${Y(0)}Z" class="spch-bar"/>` : '';
      return `${bar}${x.plan ? `<line x1="${x0(i) - 3}" x2="${x0(i) + bw + 3}" y1="${Y(x.plan)}" y2="${Y(x.plan)}" class="spch-tick"/>` : ''}
        ${i % every === 0 || i === n - 1 ? `<text x="${x0(i) + bw / 2}" y="${H - 6}" text-anchor="middle">${spMon(x.month)}</text>` : ''}
        <rect x="${L + i * slot}" y="${T}" width="${slot}" height="${H - T - B}" fill="transparent" data-bi="${i}" style="cursor:pointer"/>`; }).join('')}
    </svg><div class="spch-tip" hidden></div></div>`;
  const svg = $('svg', box), tip = $('.spch-tip', box);
  $$('[data-bi]', box).forEach(rc => {
    const x = list[+rc.dataset.bi];
    rc.onmousemove = e => { const r = svg.getBoundingClientRect();
      tip.innerHTML = `<b>${esc(monthLabel(x.month))}</b><div>Собрано: <b>${money(x.fact)}</b></div><div>План: ${x.plan ? money(x.plan) + ` · ${spPlanPct(x.fact, x.plan)}%` : 'нет'}</div><div class="sub">договоров ${x.deals} · продаж ${x.sales}</div>`;
      tip.hidden = false; tip.style.left = Math.min(r.width - 230, Math.max(0, e.clientX - r.left + 12)) + 'px'; tip.style.top = '8px'; };
    rc.onmouseleave = () => { tip.hidden = true; };
    rc.onclick = () => onPick(x.month);
  });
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
