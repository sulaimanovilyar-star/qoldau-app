'use strict';
// «Аналитика» в CRM (Илияр, 19.12.2026): кто как работает. Директор и администратор видят все отделы и каждый отдельно,
// руководитель — свой. Нажал на отдел или продажника — всё на экране только про него (salesstat.go).

NAV_ICON.crmstat = 'M4 20V10M10 20V4M16 20v-7M22 20H2';
const csDay = (n, m) => { const d = new Date(); if (m !== undefined) { d.setDate(1); d.setMonth(d.getMonth() + m); if (n === 'end') { d.setMonth(d.getMonth() + 1); d.setDate(0); } } else d.setDate(d.getDate() - n); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };
const CS_PERIODS = [['day', 'Сегодня', () => [today(), today()]], ['week', '7 дней', () => [csDay(6), today()]], ['month', 'Этот месяц', () => [csDay(0, 0), today()]], ['prev', 'Прошлый месяц', () => [csDay(0, -1), csDay('end', -1)]]];
const csF = () => S.crmstatF && S.crmstatF.uid === S.me.id ? S.crmstatF : (S.crmstatF = { uid: S.me.id, dept: 0, seller: 0, per: 'month', from: csDay(0, 0), to: today(), met: 'leads', sort: 'idle', d: null });
const csMin = m => m < 0 ? '—' : m < 1 ? 'сразу' : m >= 1440 ? `${Math.round(m / 1440)} дн.` : hmin(m);
const csFor = m => m < 1 ? csMin(m) : 'за ' + csMin(m);
const csTalk = s => s ? hmin(Math.max(1, s / 60)) : '0 мин';
const csPct = (a, b) => b ? Math.round(a / b * 100) + '%' : '—';
// что на графике по дням: у каждого своя шкала, поэтому показывается одно
const CS_MET = [['leads', 'Лиды', v => `${v} ${plural(v, 'лид', 'лида', 'лидов')}`], ['calls', 'Звонки', v => `${v} ${plural(v, 'звонок', 'звонка', 'звонков')}`], ['paid', 'Оплаты', money], ['idle', 'Без звонков', v => v ? hmin(v) : 'нет']];
// столбцы таблицы: ключ, название, как показать, меньше — лучше
const CS_COLS = [['leads', 'Получил лидов'], ['open_min', 'Открывает лид за', csMin], ['active', 'В работе сейчас'], ['stuck', 'Без движения'], ['won', 'Успешно'], ['lost', 'Отказ'],
  ['calls', 'Звонков'], ['talk', 'Говорил', csTalk], ['idle', 'Без звонков', v => v < 0 ? '—' : v ? hmin(v) : '0 мин'], ['idle_n', () => `Раз дольше ${csF().d.idle_min} мин`], ['deals', 'Договоров'], ['paid', 'Оплачено', money], ['days', 'Дней на работе'], ['late', 'Опозданий']];

async function viewCrmStat() {
  const F = csF();
  const p = CS_PERIODS.find(x => x[0] === F.per); if (p) [F.from, F.to] = p[2](); // программа открыта через полночь — «Сегодня» остаётся сегодняшним
  const d = await api('GET', '/api/leads/stats?' + new URLSearchParams({ dept: F.dept, seller: F.seller, from: F.from, to: F.to }));
  if (S.view !== 'crmstat') return;
  if (F.dept && !d.names.some(x => x.id === F.dept)) { F.dept = F.seller = 0; return viewCrmStat(); }
  F.d = d; F.from = d.from; F.to = d.to;
  csDraw();
}

function csDraw() {
  const F = csF(), d = F.d, T = d.total, many = d.names.length > 1;
  if (!d.names.length) {
    $('#main').innerHTML = `<h1>Аналитика</h1><div class="panel"><p style="margin:0">${d.all ? 'Отделов продаж пока нет. Добавь отдел на вкладке «Лиды».' : 'Тебе не поставлен отдел продаж. Попроси директора: «CRM» → «Лиды» → твой отдел → «Название и состав».'}</p></div>`;
    return;
  }
  const one = F.seller && d.sellers.find(s => s.id === F.seller), D = d.names.find(x => x.id === F.dept) || (many ? null : d.names[0]);
  const tile = (name, v, sub, cls = '') => `<div class="tile cs-t ${cls}"><span class="sub">${name}</span><b>${v}</b><span class="sub">${sub}</span></div>`;
  $('#main').innerHTML = `<div class="bar"><div><h1>${one ? esc(one.name) : 'Аналитика'}</h1><p class="sub">${one ? (one.live ? slLive(one) : 'не в отделе') + (D ? ' · ' + esc(D.name) : '') : D ? esc(D.name) : 'Все отделы'} · ${F.from === F.to ? fd(F.from) : `${fd(F.from)} – ${fd(F.to)}`}</p></div>
      <div class="row">${one ? '<button class="btn" id="csAll">← Все продажники</button>' : ''}<div class="sl-seg" role="group" aria-label="За какое время">${CS_PERIODS.map(([k, t]) => `<button data-csper="${k}" class="${F.per === k ? 'on' : ''}" aria-pressed="${F.per === k}">${t}</button>`).join('')}</div>
        <label class="row sub" style="gap:6px">с <input type="date" id="csFrom" value="${F.from}" max="${today()}" style="width:150px"></label><label class="row sub" style="gap:6px">по <input type="date" id="csTo" value="${F.to}" max="${today()}" style="width:150px"></label></div></div>
    ${many && !one ? `<div class="filters" style="margin-bottom:12px">${[{ id: 0, name: 'Все отделы' }, ...d.names].map(x => `<button data-csdept="${x.id}" class="${F.dept === x.id ? 'on' : ''}">${esc(x.name)}</button>`).join('')}</div>` : ''}
    <div class="tiles cs-tiles">
      ${one ? tile('Получил лидов', T.leads, `открывает ${csFor(T.open_min)}`) : tile('Пришло лидов', T.new, T.wait ? `${T.wait} ${plural(T.wait, 'ждёт', 'ждут', 'ждут')} раздачи` : 'все розданы')}
      ${one ? '' : tile('Открывают новый лид', csFor(T.open_min), `раздают ${csFor(T.give_min)}`)}
      ${tile('Звонков', T.calls, `разговоров на ${csTalk(T.talk)}`)}
      ${tile('Без звонков', T.idle < 0 ? '—' : T.idle ? hmin(T.idle) : '0 мин', T.idle < 0 ? 'звонков в программе ещё не было' : `${T.idle_n} ${plural(T.idle_n, 'раз', 'раза', 'раз')} дольше ${d.idle_min} ${plural(d.idle_min, 'минуты', 'минут', 'минут')}`, T.idle > 0 ? 'bad' : '')}
      ${tile('Договоров', T.deals, `на ${money(T.amount)}`)}
      ${tile('Оплачено', money(T.paid), `успешно ${T.won}, отказ ${T.lost}`)}
      ${tile('Без движения', T.stuck, `из ${T.active} в работе, ${d.stuck_days} ${plural(d.stuck_days, 'день', 'дня', 'дней')} и больше`, T.stuck ? 'hot' : '')}
    </div>
    ${one ? '' : csNow()}
    <div class="cs-g"><div class="sl-box"><div class="sl-dh"><h2>По дням</h2><div class="sl-seg" role="group" aria-label="Что показать по дням" style="margin-left:auto">${CS_MET.map(([k, t]) => `<button data-csmet="${k}" class="${F.met === k ? 'on' : ''}" aria-pressed="${F.met === k}">${t}</button>`).join('')}</div></div><div class="cs-ch" id="csCh"></div></div>
      <div class="sl-box"><div class="sl-dh"><h2>Клиенты по статусам</h2><span class="sub">сейчас</span></div><div class="cs-st">${csStatus()}</div></div></div>
    ${one ? '' : `${d.all && !F.dept && d.depts.length > 1 ? csTable('Отделы', d.depts, 'csgo', 'Отдел') : ''}${csTable('Продажники', d.sellers.filter(s => !s.head || s.leads || s.active || s.calls || s.deals || s.paid), 'cswho', 'Продажник')}`}
    <p class="sub" style="margin:10px 2px 0">«Без движения» — клиент, у которого ${d.stuck_days} ${plural(d.stuck_days, 'день', 'дня', 'дней')} не меняли статус и кому не звонили из Qoldau. Договоры и оплаты — из «Продаж», возвраты вычтены. «Открывает лид за» — обычное время от раздачи до первого открытия.${d.idle_from ? ` «Без звонков» — рабочее время, когда ${d.idle_min} ${plural(d.idle_min, 'минуту', 'минуты', 'минут')} и дольше не было ни одного звонка из WhatsApp в Qoldau; обед и «Отойти» не считаются, звонки с телефона программа не видит. Считается с ${fd(d.idle_from)}: тогда записан первый звонок.` : ''}</p>`;
  csChart();
  const again = run(viewCrmStat);
  $$('[data-csper]').forEach(b => b.onclick = () => { F.per = b.dataset.csper; again(); });
  $('#csFrom').onchange = e => { if (!e.target.value) return; F.per = ''; F.from = e.target.value; if (F.from > F.to) F.to = F.from; again(); };
  $('#csTo').onchange = e => { if (!e.target.value) return; F.per = ''; F.to = e.target.value; if (F.to < F.from) F.from = F.to; again(); };
  $$('[data-csdept]').forEach(b => b.onclick = () => { F.dept = +b.dataset.csdept; F.seller = 0; again(); });
  $$('[data-csmet]').forEach(b => b.onclick = () => { F.met = b.dataset.csmet; csDraw(); });
  $$('[data-cssort]').forEach(b => b.onclick = () => { F.sort = b.dataset.cssort; csDraw(); });
  $$('[data-csgo]').forEach(b => b.onclick = () => { F.dept = +b.dataset.csgo; again(); scrollTo(0, 0); });
  $$('[data-cswho]').forEach(b => b.onclick = () => { [F.back, F.dept, F.seller] = [F.dept, ...b.dataset.cswho.split('|').map(Number)]; again(); scrollTo(0, 0); });
  if ($('#csIdle')) $('#csIdle').onclick = csIdleForm;
  if ($('#csAll')) $('#csAll').onclick = () => { F.seller = 0; F.dept = F.back || 0; again(); };
}

// таблица отделов или продажников; название столбца нажимается — самые большие числа сверху
function csTable(title, list, go, first) {
  const F = csF(), rows = [...list].sort((a, b) => (b[F.sort] - a[F.sort]) || a.name.localeCompare(b.name, 'ru')), T = F.d.total;
  const cell = (x, [k, , f]) => `<td class="n${!x[k] || x[k] < 0 ? ' z' : k === 'idle' || k === 'idle_n' ? ' bad' : k === 'stuck' || k === 'late' ? ' hot' : ''}">${f ? f(x[k]) : x[k]}</td>`;
  const dn = id => (F.d.names.find(n => n.id === id) || {}).name || '';
  return `<div class="sl-box sl-dp"><div class="sl-dh"><h2>${title}</h2><span class="sub">нажми на ${go === 'csgo' ? 'отдел' : 'имя'}, чтобы открыть подробно</span></div>${rows.length ? `<div style="overflow-x:auto"><table class="sl-tb cs-tb"><tr><th>${first}</th>${CS_COLS.map(([k, t]) => `<th class="n"><button data-cssort="${k}" class="${F.sort === k ? 'on' : ''}" title="Поставить самые большие сверху">${typeof t === 'function' ? t() : t}${F.sort === k ? ' ↓' : ''}</button></th>`).join('')}</tr>
    ${rows.map(x => `<tr><td><button class="cs-nm" data-${go}="${go === 'csgo' ? x.id : x.dept_id + '|' + x.id}">${esc(x.name)}</button>${x.head ? ' <span class="tag">руководитель</span>' : ''}${go === 'cswho' ? `<span class="sl-sub">${x.gone ? 'не в отделе' : slLive(x)}${!F.dept && F.d.names.length > 1 ? ' · ' + esc(dn(x.dept_id)) : ''}</span>` : ''}</td>${CS_COLS.map(c => cell(x, c)).join('')}</tr>`).join('')}
    ${rows.length > 1 ? `<tr class="sum"><td>Всего</td>${CS_COLS.map(c => cell(T, c)).join('')}</tr>` : ''}</table></div>` : '<p class="sub sl-empty">В отделе пока нет продажников.</p>'}</div>`;
}

// через сколько минут без звонка таймер краснеет: меняет только администратор
function csIdleForm() {
  const n = csF().d.idle_min;
  modal(`<h2>Таймер «Без звонка»</h2><form id="csIf"><label class="f">Через сколько минут становится красным<input type="number" name="min" min="1" max="240" step="1" required value="${n}"></label>
      <p class="sub" style="margin-top:10px">Одно время для всех отделов. Аналитика за прошлые дни тоже пересчитается по новому времени. Менять может только администратор.</p>
      <div class="row" style="margin-top:12px"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    const f = $('#csIf', el); f.min.select();
    f.onsubmit = run(async e => {
      e.preventDefault();
      const r = await api('POST', '/api/leads/idle', { min: +f.min.value });
      close(); toast(`Таймер станет красным через ${r.min} мин`); viewCrmStat();
    });
  });
}

// кто чем занят прямо сейчас: сверху те, кто дольше всех не звонит
function csNow() {
  const d = csF().d, l = d.sellers.filter(s => !s.head && !s.gone && s.live), rank = s => s.now ? (s.now.call ? 0 : 1 + s.now.min) : s.live.color === 'green' ? 0 : -1;
  if (!l.length) return '';
  const red = l.filter(s => s.now && s.now.red).length;
  return `<div class="sl-box sl-dp"><div class="sl-dh"><h2>Сейчас</h2><span class="sub">${red ? `${red} ${plural(red, 'продажник', 'продажника', 'продажников')} не ${plural(red, 'звонит', 'звонят', 'звонят')} ${d.idle_min} ${plural(d.idle_min, 'минуту', 'минуты', 'минут')} и дольше` : 'кто чем занят'}</span><span class="row sub" style="margin-left:auto;gap:10px">Таймер красный через ${d.idle_min} мин${d.idle_edit ? '<button class="btn sm" id="csIdle">Изменить</button>' : ''}</span></div><div class="cs-now">${l.sort((a, b) => rank(b) - rank(a)).map(s => `<button class="cs-w${s.now && s.now.red ? ' red' : ''}" data-cswho="${s.dept_id}|${s.id}"><span class="av" data-uid="${s.id}">${esc(initials(s.name))}</span><span><b>${esc(s.name)}</b><span class="sl-sub">${slLive(s)}</span>${idleTag(s.now)}</span><span class="n"><b>${s.today}</b><span class="sl-sub">${plural(s.today, 'звонок', 'звонка', 'звонков')} сегодня</span></span></button>`).join('')}</div></div>`;
}

function csStatus() {
  const d = csF().d, n = k => d.status[k] || 0, all = d.statuses.reduce((a, s) => a + n(s.key), 0), top = Math.max(1, ...d.statuses.map(s => n(s.key)));
  if (!all) return '<p class="sub" style="margin:0">Розданных клиентов пока нет</p>';
  return d.statuses.map(s => `<div class="cs-sr"><span>${slDot(s.key)}${esc(s.name)}</span><i><b style="width:${n(s.key) / top * 100}%"></b></i><span class="n">${n(s.key)}<span class="sub">${csPct(n(s.key), all)}</span></span></div>`).join('');
}

// столбики по дням: одна величина, одна шкала. Навёл или дошёл клавишей Tab — число и день
function csChart() {
  const F = csF(), el = $('#csCh'), h = F.met === 'idle' ? 60 : 1; if (!el) return; // время без звонков — в часах
  const [k, , f] = CS_MET.find(x => x[0] === F.met), list = F.d.days, max = Math.max(...list.map(x => x[k]), 0) / h, sum = list.reduce((a, x) => a + x[k], 0);
  if (!list.some(x => x[k])) { el.innerHTML = `<p class="sub" style="margin:0">За это время ничего нет</p>`; return; }
  const raw = max / 4, pw = 10 ** Math.floor(Math.log10(Math.max(raw, 1))), step = Math.max(1, [1, 2, 5, 10].map(x => x * pw).find(x => x >= raw) || raw), top = Math.ceil(max / step) * step;
  const short = v => h > 1 ? (v ? v + ' ч' : 0) : v >= 1e6 ? (v / 1e6).toLocaleString('ru-RU', { maximumFractionDigits: 1 }) + ' млн' : v >= 1e3 ? (v / 1e3).toLocaleString('ru-RU', { maximumFractionDigits: 1 }) + ' тыс.' : v;
  const lines = []; for (let v = 0; v <= top; v += step) lines.push(v);
  const every = Math.ceil(list.length / 12);
  el.innerHTML = `<p class="sub" style="margin:0 0 10px">Всего <b style="color:var(--ink)">${f(sum)}</b></p><div class="cs-pl"><div class="cs-y">${lines.map(v => `<span style="bottom:${v / top * 100}%">${short(v)}</span>`).join('')}</div>
    <div class="cs-bars">${lines.map(v => `<u style="bottom:${v / top * 100}%"></u>`).join('')}${list.map((x, i) => `<div class="cs-b" tabindex="0" data-i="${i}" aria-label="${fd(x.day)}: ${f(x[k])}"><b${h > 1 ? ' class="bad"' : ''} style="height:${Math.max(0, x[k]) / h / top * 100}%"></b>${i % every ? '' : `<span>${x.day.slice(8)}.${x.day.slice(5, 7)}</span>`}</div>`).join('')}<div class="cs-tip" hidden></div></div></div>`;
  const tip = $('.cs-tip', el), box = $('.cs-bars', el);
  const show = b => { const x = list[+b.dataset.i]; tip.innerHTML = `<b>${f(x[k])}</b><span class="sub">${fd(x.day)}</span>`; tip.hidden = false; const w = tip.offsetWidth; tip.style.left = Math.min(Math.max(0, b.offsetLeft + b.offsetWidth / 2 - w / 2), box.clientWidth - w) + 'px'; };
  $$('.cs-b', el).forEach(b => { b.onmouseenter = b.onfocus = () => show(b); b.onmouseleave = b.onblur = () => { tip.hidden = true; }; });
}
VIEWS.crmstat = viewCrmStat;
// пока раздел открыт и никто в нём не печатает, числа и таймеры обновляются сами
setInterval(() => {
  if (!S.me || S.view !== 'crmstat' || document.hidden || $('.modal') || $('.cs-tip:not([hidden])')) return;
  const a = document.activeElement; if (a && a.matches && a.matches('#main input')) return;
  viewCrmStat().catch(() => { });
}, 30000);
