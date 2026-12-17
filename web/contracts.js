'use strict';
// Раздел «Договоры» (перенесён из Бугмашины): договор или квитанция по шаблону, файл Word.
// Отдельный файл, подключается после app.js и пользуется его общими функциями.

const CTR_EMPTY = () => ({
  contract_no: '', date: today(), client_fio: '', client_iin: '', client_phone: '', amount: 0, gender: '',
  candidate_fio: '', candidate_iin: '', candidate_phone: '', b1: 0, b2: 0, b3: 0, b1_date: '', b2_date: '', b3_date: '',
  receipt_no: '', ref_contract_no: '', previously_paid: 0, purpose: '', payment_form: 'both', installment_bank: '',
});
const CTR_FORMS = { both: 'Наличными / переводом', cash: 'Наличными', transfer: 'Переводом', installment: 'Рассрочка' };
const CTR_LANG = { ru: 'Русский', kk: 'Қазақша' };

function ctrState() {
  return S.ctr || (S.ctr = { tab: 'reg', template: 'lang1', lang: 'ru', id: 0, deal_id: null, deal: '', fields: CTR_EMPTY(), q: '' });
}

// contractFromDeal: открыть «Договоры» с полями из сделки (kind: contract или receipt).
async function contractFromDeal(dealId, kind, keep) {
  const p = await api('GET', '/api/contracts/prefill?deal=' + dealId);
  const F = ctrState();
  const rec = kind === 'receipt';
  // keep: переключение «договор ↔ квитанция» по той же сделке — вписанное руками (ИИН, кандидат) не теряется
  const typed = keep ? Object.fromEntries(Object.entries(F.fields).filter(([, v]) => v !== '' && v !== 0)) : {};
  const pre = Object.fromEntries(Object.entries(rec ? p.receipt : p.contract).filter(([, v]) => v !== '' && v !== 0 && v != null));
  Object.assign(F, { tab: 'new', id: 0, deal_id: p.deal_id, deal: (rec ? p.receipt : p.contract).client_fio, lang: 'ru', deal_paid: p.receipt.amount > 0,
    template: rec ? 'receipt' : (p.template || (F.template !== 'receipt' ? F.template : 'lang1')),
    fields: Object.assign(CTR_EMPTY(), typed, pre) });
  if (!rec && !p.template) toast('Программа сделки не подсказывает шаблон: выбери его сам');
  S.view = 'contracts';
  render();
}

// contractForStudent: «Договоры» с полями из карточки студента — когда сделки в «Продажах» у него нет.
function contractForStudent(s) {
  const F = ctrState();
  Object.assign(F, { tab: 'new', id: 0, deal_id: null, deal: '', lang: 'ru', template: F.template !== 'receipt' ? F.template : 'lang1',
    fields: Object.assign(CTR_EMPTY(), { client_fio: s.name || '', client_phone: s.phone || '', candidate_fio: s.name || '', candidate_phone: s.phone || '', amount: s.price || 0 }) });
  toast('Сделки в «Продажах» у студента нет: договор не привяжется к сделке. Шаблон выбери сам');
  S.view = 'contracts';
  render();
}

async function viewContracts() {
  const F = ctrState();
  if (!S.ctrMeta) S.ctrMeta = await api('GET', '/api/contracts/templates');
  const tpls = S.ctrMeta.templates;
  const head = `<div class="bar"><div><h1>Договоры</h1></div>
    <div class="row"><button class="btn" id="ctNew">Новый договор</button></div></div>
    <div class="tabs" style="margin:12px 0 0;padding:0"><button data-ctt="reg" class="${F.tab === 'reg' ? 'on' : ''}">Реестр договоров</button><button data-ctt="new" class="${F.tab === 'new' ? 'on' : ''}">${F.id ? 'Исправление договора' : 'Составить'}</button><button data-ctt="hist" class="${F.tab === 'hist' ? 'on' : ''}">История</button><button data-ctt="req" class="${F.tab === 'req' ? 'on' : ''}">Реквизиты ИП${S.ctrMeta.req_missing.length ? ' <span class="tag warn">не заполнены</span>' : ''}</button></div>`;
  if (F.tab === 'reg') return salesRegister(head + '<div style="height:12px"></div>', () => {
    $$('[data-ctt]').forEach(b => b.onclick = () => { F.tab = b.dataset.ctt; viewContracts(); });
    $('#ctNew').onclick = () => { Object.assign(F, { tab: 'new', id: 0, deal_id: null, deal: '', fields: CTR_EMPTY() }); viewContracts(); };
  });
  if (F.tab === 'hist') return ctrHistory(head);
  if (F.tab === 'req') return ctrRequisites(head);
  if (!tpls.length) { $('#main').innerHTML = head + '<p class="sub">Шаблонов договоров нет.</p>'; return; }

  const t = tpls.find(x => x.id === F.template) || tpls[0];
  F.template = t.id;
  const rec = t.kind === 'receipt', f = F.fields;
  const lang = t.ru_only ? 'ru' : F.lang;
  const inp = (name, label, attrs = '', val = f[name]) => `<label class="f">${label}<input name="${name}" value="${esc(val ?? '')}" ${attrs}></label>`;
  const money0 = name => f[name] ? f[name] : '';
  const order = [...tpls.filter(x => x.kind !== 'receipt' && x.id !== 'restoration'), ...tpls.filter(x => x.kind === 'receipt'), ...tpls.filter(x => x.id === 'restoration')];
  const cards = order.map(x => `<button type="button" class="ctcard ${x.id === t.id ? 'on' : ''}" data-ctpl="${x.id}"><b>${esc(x.title)}</b><span>${esc(x.subtitle)}</span></button>`).join('');
  const gender = f.gender || t.gender || 'm';
  const form = rec ? `
      <div class="grid2">${inp('receipt_no', '№ квитанции *', 'placeholder="например, 416/2"')}${inp('date', 'Дата', 'type="date"')}</div>
      <div class="grid2">${inp('ref_contract_no', 'Договор-основание № *', 'placeholder="например, 416"')}${inp('client_phone', 'Телефон', 'placeholder="+7 ___ ___ __ __"')}</div>
      ${inp('client_fio', 'ФИО плательщика *', 'placeholder="Иванов Иван Иванович"')}
      <div class="grid2">${inp('amount', 'Принятая сумма, ₸ *', 'type="number" min="0" step="1"', money0('amount'))}${inp('previously_paid', 'Ранее оплачено, ₸', 'type="number" min="0" step="1"', money0('previously_paid'))}</div>
      <p class="sub" id="ctWords"></p>
      ${inp('purpose', 'Назначение платежа', 'placeholder="например, второй транш по договору №416"')}
      <div class="grid2"><label class="f">Форма оплаты<select name="payment_form">${Object.entries(CTR_FORMS).map(([k, v]) => `<option value="${k}" ${f.payment_form === k ? 'selected' : ''}>${v}</option>`).join('')}</select></label>
        <label class="f" id="ctBank" ${f.payment_form === 'installment' ? '' : 'hidden'}>Банк рассрочки *<input name="installment_bank" value="${esc(f.installment_bank)}" placeholder="например, Halyk Bank"></label></div>` : `
      <div class="grid2">${inp('contract_no', '№ договора *', 'placeholder="например, 24"')}${inp('date', 'Дата', 'type="date"')}</div>
      ${inp('client_fio', 'ФИО заказчика *', 'placeholder="Иванов Иван Иванович"')}
      <div class="grid2">${inp('client_iin', 'ИИН заказчика *', 'inputmode="numeric" maxlength="12" placeholder="12 цифр"')}${inp('client_phone', 'Телефон', 'placeholder="+7 ___ ___ __ __"')}</div>
      <div class="grid2">${inp('amount', 'Сумма договора, ₸ *', 'type="number" min="0" step="1"', money0('amount'))}
        <label class="f">Заказчик в тексте<select name="gender"><option value="m" ${gender === 'm' ? 'selected' : ''}>«именуемый» (мужчина)</option><option value="f" ${gender === 'f' ? 'selected' : ''}>«именуемая» (женщина)</option></select></label></div>
      <p class="sub" id="ctWords"></p>
      ${t.id === 'bachelor' ? `<b>Три платежа (сумма должна равняться стоимости)</b>
        <div class="grid3">${inp('b1', 'После подписания, ₸ *', 'type="number" min="0" step="1"', money0('b1'))}${inp('b2', 'После зачисления, ₸ *', 'type="number" min="0" step="1"', money0('b2'))}${inp('b3', 'После визовых документов, ₸ *', 'type="number" min="0" step="1"', money0('b3'))}</div>
        <div class="grid3">${inp('b1_date', 'Не позднее *', 'type="date"')}${inp('b2_date', 'Не позднее *', 'type="date"')}${inp('b3_date', 'Не позднее *', 'type="date"')}</div>` : ''}
      ${t.needs_candidate ? `<b>Кандидат (студент)${t.id === 'bachelor' ? ' *' : ''}</b>${inp('candidate_fio', 'ФИО кандидата')}
        <div class="grid2">${inp('candidate_iin', 'ИИН кандидата', 'inputmode="numeric" maxlength="12" placeholder="12 цифр"')}${inp('candidate_phone', 'Телефон кандидата')}</div>` : ''}`;
  $('#main').innerHTML = head + `
    ${F.deal_id ? `<div class="banner">Из сделки: <b>${esc(F.deal)}</b>. Договор сохранится в этой сделке. <a href="#" id="ctUnDeal">Не привязывать к сделке</a> · ${rec || F.deal_paid ? `<a href="#" id="ctDealAlt">${rec ? 'Договор по этой сделке' : 'Квитанция по последней оплате'}</a>` : '<span class="sub">оплат по сделке нет — квитанции нет</span>'}</div>`
    : `<div class="panel" style="margin-top:12px"><div class="row"><b>Из сделки</b><input id="ctDealQ" placeholder="ФИО клиента, телефон или № договора из «Продаж»" aria-label="Найти сделку, чтобы взять из неё поля" autocomplete="off" style="flex:1;min-width:240px"><span class="sub">поля возьмутся из сделки</span></div><div id="ctDealRes" aria-live="polite"></div></div>`}
    ${(lang === 'kk' ? S.ctrMeta.req_missing_kk : S.ctrMeta.req_missing).length ? `<div class="banner bad">Не заполнены реквизиты ИП для договора: ${(lang === 'kk' ? S.ctrMeta.req_missing_kk : S.ctrMeta.req_missing).map(esc).join(', ')}. <a href="#" id="ctToReq">Заполнить</a></div>` : ''}
    ${F.id ? `<div class="banner warn">Исправляешь ${rec ? `сохранённую квитанцию №${esc(f.receipt_no)}` : `сохранённый договор №${esc(f.contract_no)}`}: при скачивании запись в истории обновится.</div>` : ''}
    <div class="ctcards">${cards}</div>
    <div class="ctwrap"><form id="ctF" class="panel" style="display:grid;gap:10px;align-content:start" autocomplete="off">
      <h3 style="margin:0">${rec ? 'Реквизиты квитанции' : 'Реквизиты договора'}</h3>${form}
      <div class="row">${t.ru_only ? '<span class="sub">Этот договор есть только на русском</span>' : Object.entries(CTR_LANG).map(([k, v]) => `<button type="button" class="btn sm ${lang === k ? 'p' : ''}" data-ctl="${k}">${v}</button>`).join('')}</div>
      ${lang === 'kk' ? '<div class="banner warn">Казахский текст — автоперевод из Бугмашины. Перед подписанием проверь формулировки.</div>' : ''}
      <div id="ctMiss" class="sub"></div>
      <div class="row"><button class="btn p" id="ctDl">Скачать Word</button><button type="button" class="btn" id="ctPrint">Печать</button></div>
    </form>
    <div class="panel ctprev"><div class="sub" style="margin-bottom:6px">Предпросмотр — так будет в файле</div><div id="ctPrev"><p class="sub">Загрузка…</p></div></div></div>`;

  $$('[data-ctt]').forEach(b => b.onclick = () => { F.tab = b.dataset.ctt; viewContracts(); });
  $('#ctNew').onclick = () => { Object.assign(F, { tab: 'new', id: 0, deal_id: null, deal: '', fields: CTR_EMPTY() }); viewContracts(); };
  if ($('#ctToReq')) $('#ctToReq').onclick = e => { e.preventDefault(); F.tab = 'req'; viewContracts(); };
  if ($('#ctUnDeal')) $('#ctUnDeal').onclick = e => { e.preventDefault(); F.deal_id = null; F.deal = ''; viewContracts(); };
  // договор и квитанция по сделке: раньше — кнопки в карточке сделки, теперь сделка выбирается здесь (Iliyar, 2026-12-18)
  if ($('#ctDealAlt')) $('#ctDealAlt').onclick = run(async e => { e.preventDefault(); read(); await contractFromDeal(F.deal_id, rec ? 'contract' : 'receipt', true); });
  const dealQ = $('#ctDealQ');
  if (dealQ) {
    let dTimer = 0, dSeq = 0;
    dealQ.oninput = () => {
      clearTimeout(dTimer);
      const q = dealQ.value.trim(), my = ++dSeq;
      if (q.length < 2) { $('#ctDealRes').innerHTML = ''; return; }
      dTimer = setTimeout(async () => {
        let html;
        try {
          const all = (await api('GET', '/api/deals?' + new URLSearchParams({ mode: 'all', q }))).deals || [], list = all.slice(0, 8);
          html = list.length ? `<div class="tablewrap" style="margin-top:8px"><table>${list.map(x => `<tr><td>${esc(x.client || 'без клиента')}${x.contract_no ? ` <span class="sub">№${esc(x.contract_no)}</span>` : ''}<br><span class="sub">${fd(x.date) || 'без даты'}${x.program ? ' · ' + esc(x.program) : ''}</span></td>
            <td class="n">${money(x.amount)}</td><td>${x.state === 'terminated' ? '<span class="tag bad">расторгнут</span>' : payTag(x.status)}</td>
            <td class="n" style="white-space:nowrap"><button type="button" class="btn sm p" data-ctdeal="${x.id}">Договор</button> <button type="button" class="btn sm" data-ctrec="${x.id}" ${(x.payments || []).length ? '' : 'disabled title="В сделке нет оплат"'}>Квитанция по последней оплате</button></td></tr>`).join('')}</table></div>
            ${all.length > list.length ? `<p class="sub" style="margin:6px 0 0">Показаны первые ${list.length} из ${all.length} — уточни запрос</p>` : ''}`
            : '<p class="sub" style="margin:8px 0 0">Сделок не найдено</p>';
        } catch (e) { html = `<p class="sub" style="margin:8px 0 0">${esc(e.message)}</p>`; }
        const box = $('#ctDealRes');
        if (my !== dSeq || !box) return; // пока искали, набрали другое или ушли со страницы
        box.innerHTML = html;
        $$('[data-ctdeal]', box).forEach(b => b.onclick = run(() => contractFromDeal(+b.dataset.ctdeal, 'contract')));
        $$('[data-ctrec]', box).forEach(b => b.onclick = run(() => contractFromDeal(+b.dataset.ctrec, 'receipt')));
      }, 300);
    };
  }
  $$('[data-ctpl]').forEach(b => b.onclick = () => {
    const nt = tpls.find(x => x.id === b.dataset.ctpl);
    if ((nt.kind === 'receipt') !== rec) F.id = 0; // договор и квитанция — разные записи
    if (nt.kind === 'receipt' && !f.ref_contract_no) f.ref_contract_no = f.contract_no;
    if (nt.id !== t.id) f.gender = '';
    F.template = nt.id;
    viewContracts();
  });
  $$('[data-ctl]').forEach(b => b.onclick = () => { F.lang = b.dataset.ctl; viewContracts(); });

  const form$ = $('#ctF');
  const nums = ['amount', 'previously_paid', 'b1', 'b2', 'b3'];
  const read = () => {
    for (const el of form$.elements) {
      if (!el.name) continue;
      let v = el.value;
      if (el.name.endsWith('_iin')) { v = v.replace(/\D/g, '').slice(0, 12); if (el.value !== v) el.value = v; }
      f[el.name] = nums.includes(el.name) ? Math.max(0, Math.round(+v || 0)) : v;
    }
    if ($('#ctBank')) $('#ctBank').hidden = f.payment_form !== 'installment';
  };
  const body = () => ({ id: F.id || 0, template: t.id, lang, deal_id: F.deal_id, unlink: !F.deal_id, fields: f });
  let timer = 0, seq = 0;
  const preview = async () => {
    const my = ++seq;
    try {
      const p = await api('POST', '/api/contracts/preview', body());
      if (my !== seq || !$('#ctPrev')) return;
      $('#ctPrev').innerHTML = p.html;
      $('#ctWords').textContent = p.words ? 'Прописью: ' + p.words : '';
      $('#ctMiss').innerHTML = p.missing && p.missing.length ? `<span style="color:var(--bad)">Не заполнено: ${p.missing.map(esc).join(', ')}</span>` : '<span style="color:var(--ok)">Все обязательные поля заполнены</span>';
      $('#ctDl').disabled = !!(p.missing && p.missing.length);
    } catch (e) { if (my === seq && $('#ctPrev')) $('#ctPrev').innerHTML = `<p class="sub">${esc(e.message)}</p>`; }
  };
  form$.oninput = () => { read(); clearTimeout(timer); timer = setTimeout(preview, 300); };
  form$.onchange = form$.oninput;
  form$.noValidate = true; // ошибки показывает сервер списком «Не заполнено», а не всплывашка браузера
  form$.onsubmit = run(async e => {
    e.preventDefault();
    read();
    const r = await api('POST', '/api/contracts', body());
    F.id = r.id;
    const a = document.createElement('a');
    a.href = r.url; a.download = r.file;
    document.body.appendChild(a); a.click(); a.remove();
    toast('Договор сохранён, файл скачивается: ' + r.file);
    viewContracts();
  });
  $('#ctPrint').onclick = () => ctrPrint($('#ctPrev').innerHTML);
  preview();
}

// ctrRequisites: реквизиты ИП для шапки и подписи договора. Хранятся только на сервере Qoldau
// (в настройках), в коде программы их нет: код лежит в открытом доступе.
function ctrRequisites(head) {
  const F = ctrState(), fl = S.ctrMeta.requisites;
  const row = x => `<label class="f">${esc(x.label)}<input name="${x.key}" value="${esc(x.value)}" placeholder="${esc(x.hint)}"></label>`;
  $('#main').innerHTML = head + `<form id="ctR" class="panel" style="max-width:760px;display:grid;gap:10px;margin-top:12px" autocomplete="off">
    <p class="sub" style="margin:0">Данные ИП, которые печатаются в договоре: вступление, реквизиты исполнителя и подпись. Вписываются один раз и хранятся только на сервере Qoldau.</p>
    <div class="grid2">${fl.filter(x => !x.key.includes('_kk')).map(row).join('')}</div>
    <h3 style="margin:6px 0 0">Для договоров на казахском</h3>
    <div class="grid2">${fl.filter(x => x.key.includes('_kk')).map(row).join('')}</div>
    <div class="row"><button class="btn p">Сохранить</button></div></form>`;
  $$('[data-ctt]').forEach(b => b.onclick = () => { F.tab = b.dataset.ctt; viewContracts(); });
  $('#ctNew').onclick = () => { Object.assign(F, { tab: 'new', id: 0, deal_id: null, deal: '', fields: CTR_EMPTY() }); viewContracts(); };
  $('#ctR').onsubmit = run(async e => {
    e.preventDefault();
    const body = {};
    for (const el of e.target.elements) if (el.name) body[el.name] = el.value.trim();
    await api('POST', '/api/settings', body);
    S.ctrMeta = null;
    toast('Реквизиты сохранены');
    F.tab = 'new';
    viewContracts();
  });
}

// ctrPrint: печать предпросмотра (там же можно выбрать «Сохранить как PDF»).
function ctrPrint(html) {
  const fr = document.createElement('iframe');
  fr.style.cssText = 'position:fixed;width:0;height:0;border:0;right:0;bottom:0';
  document.body.appendChild(fr);
  const css = `@page{size:A4;margin:20mm 15mm 20mm 25mm}body{font-family:"Times New Roman",serif;font-size:12pt;color:#000;margin:0}${CTR_DOC_CSS}.cdoc{box-shadow:none;padding:0;max-width:none}`;
  fr.contentDocument.open();
  fr.contentDocument.write(`<!doctype html><html lang="ru"><head><meta charset="utf-8"><title>Договор</title><style>${css}</style></head><body>${html}</body></html>`);
  fr.contentDocument.close();
  setTimeout(() => { fr.contentWindow.focus(); fr.contentWindow.print(); setTimeout(() => fr.remove(), 1000); }, 200);
}

// оформление документа: и на экране, и при печати
const CTR_DOC_CSS = `.cdoc{font-family:"Times New Roman",serif;font-size:12pt;line-height:1.45;color:#111;background:#fff;padding:24px 28px;max-width:760px;margin:0 auto}
.cdoc .ctop{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #1f2937;padding-bottom:6px;margin-bottom:10px}.cdoc .ctop span{font-weight:700;font-size:10pt;color:#555}
.cdoc p{margin:4px 0}.cdoc .c-title{font-size:15pt;font-weight:700;text-align:center;margin:6px 0 2px}.cdoc .c-sub{font-weight:700;text-align:center;margin:2px 0}
.cdoc .c-section{font-size:13pt;text-align:center;margin:14px 0 6px;break-after:avoid}.cdoc .c-party{margin:12px 0 4px;break-after:avoid}.cdoc .c-kv{margin:2px 0}
.cdoc .cind{text-indent:1cm}.cdoc .ca-both{text-align:justify}.cdoc .ca-center{text-align:center}.cdoc .ca-left{text-align:left}.cdoc .ca-right{text-align:right}
.cdoc hr{border:0;border-top:1px solid #1f2937;margin:6px 0}.cdoc .ctab{display:flex;justify-content:space-between;gap:16px;margin:6px 0}.cdoc .csp{height:18px}.cdoc .cg{color:#555;font-size:11pt}`;

async function ctrHistory(head) {
  const F = ctrState();
  const rows = await api('GET', '/api/contracts?' + new URLSearchParams({ q: F.q || '' }));
  $('#main').innerHTML = head + `<form id="ctQ" class="row" style="margin:12px 0"><input name="q" placeholder="Поиск по клиенту или номеру" value="${esc(F.q || '')}" style="width:320px"><button class="btn">Найти</button></form>
    <div class="tablewrap"><table><tr><th>Сохранён</th><th>№</th><th>Клиент</th><th>Шаблон</th><th>Язык</th><th class="n">Сумма</th><th>Кто</th><th></th></tr>
    ${rows.map(c => `<tr><td>${fdt(c.updated_at)}</td><td>${esc(c.number)}</td><td>${esc(c.client)}${c.deal_id ? '<br><span class="sub">из сделки</span>' : ''}</td><td>${esc(c.title || c.template)}</td>
      <td>${CTR_LANG[c.lang] || c.lang}</td><td class="n">${money(c.amount)}</td><td>${esc(c.by)}</td>
      <td class="n" style="white-space:nowrap"><a class="btn sm p" href="/api/contracts/${c.id}/docx" download>Скачать</a> <button class="btn sm" data-cte="${c.id}">Исправить</button> <button class="btn sm bad" data-ctd="${c.id}">✕</button></td></tr>`).join('')
      || '<tr><td colspan="8" class="sub">Договоров пока нет. Их создают во вкладке «Составить».</td></tr>'}</table></div>`;
  $$('[data-ctt]').forEach(b => b.onclick = () => { F.tab = b.dataset.ctt; viewContracts(); });
  $('#ctNew').onclick = () => { Object.assign(F, { tab: 'new', id: 0, deal_id: null, deal: '', fields: CTR_EMPTY() }); viewContracts(); };
  $('#ctQ').onsubmit = e => { e.preventDefault(); F.q = e.target.q.value.trim(); ctrHistory(head); };
  $$('[data-cte]').forEach(b => b.onclick = () => {
    const c = rows.find(x => String(x.id) === b.dataset.cte);
    Object.assign(F, { tab: 'new', id: c.id, template: c.template, lang: c.lang, deal_id: c.deal_id, deal: c.deal_id ? c.client : '', fields: Object.assign(CTR_EMPTY(), c.fields) });
    viewContracts();
  });
  $$('[data-ctd]').forEach(b => b.onclick = run(async () => {
    if (!confirm('Удалить договор из истории? Файлы, которые уже скачаны, останутся у тебя.')) return;
    await api('DELETE', '/api/contracts/' + b.dataset.ctd);
    if (F.id === +b.dataset.ctd) F.id = 0;
    ctrHistory(head);
  }));
}

VIEWS.contracts = viewContracts;
// лист с подписью: пункт стоит в меню слева рядом с «Документами», значки должны различаться
NAV_ICON.contracts = 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8zM14 2v6h6M8 12h5M8 17c1.5-2 2.5 1 4 0s2-2 4 0';
document.head.insertAdjacentHTML('beforeend', `<style>${CTR_DOC_CSS}
.ctcards{display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:8px;margin:12px 0}
.ctcard{display:flex;flex-direction:column;gap:4px;text-align:left;border:1px solid var(--line);background:var(--win);border-radius:10px;padding:10px 12px;cursor:pointer;font:inherit;color:inherit}
.ctcard span{font-size:12px;color:var(--mut)}.ctcard.on{border-color:var(--acc);box-shadow:0 0 0 1px var(--acc) inset;background:var(--acc2)}
.ctwrap{display:grid;grid-template-columns:minmax(320px,440px) 1fr;gap:12px;align-items:start}.ctprev{max-height:calc(100vh - 160px);overflow:auto;background:var(--pan)}
.grid3{display:grid;grid-template-columns:repeat(3,1fr);gap:10px}
@media (max-width:1000px){.ctwrap{grid-template-columns:1fr}}</style>`);
