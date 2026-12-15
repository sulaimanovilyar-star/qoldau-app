// «Мои клиенты» у менеджера продаж (salesclients.go).
// После договора продажник заполняет данные клиента, прикрепляет договор и чеки и отправляет клиента в «Сбор документов».
// До отправки клиент — черновик, его видит только сам продажник (и директор). После — только этап, без паспортов и других документов.

NAV_ICON.myclients = NAV_ICON.users;

async function viewMyClients() {
  const [list, sales] = await Promise.all([api('GET', '/api/my/clients'), api('GET', '/api/my/sales').catch(() => null)]);
  S.mycl = { list, deals: sales ? sales.deals : [] };
  const arch = list.filter(c => c.archived_at), live = list.filter(c => !c.archived_at); // в архив убирает РОП (teamclients.go)
  const drafts = live.filter(c => !c.sent_at), sent = live.filter(c => c.sent_at);
  const files = c => {
    const k = c.files.filter(f => f.type === 'contract').length, r = c.files.filter(f => f.type === 'receipt').length;
    return `${k ? '<span class="tag ok">договор</span>' : '<span class="tag warn">нет договора</span>'} ${r ? `<span class="tag ok">чеков: ${r}</span>` : '<span class="tag warn">нет чека</span>'}`;
  };
  const row = c => `<tr class="click" data-cl="${c.id}"><td><b>${esc(c.form.name)}</b>${c.form.phone ? `<br><span class="sub">${esc(c.form.phone)}</span>` : ''}</td>
    <td>${c.deal ? esc(c.deal) : '<span class="sub">не выбрана</span>'}</td><td>${files(c)}</td>
    <td>${c.sent_at ? `<span class="tag">${esc(c.stage || '—')}</span><br><span class="sub">отправлен ${fd(c.sent_at.slice(0, 10))}</span>` : '<span class="tag warn">черновик</span>'}</td></tr>`;
  const table = (l, empty) => `<div class="tablewrap"><table><tr><th>Клиент</th><th>Сделка</th><th>Файлы</th><th>Где сейчас</th></tr>
    ${l.map(row).join('') || `<tr><td colspan="4" class="sub">${empty}</td></tr>`}</table></div>`;
  $('#main').innerHTML = `<div class="bar"><div><h1>Мои клиенты</h1><p class="sub">После договора: заполни данные клиента, прикрепи договор и чеки и нажми «Отправить в сбор документов».</p></div>
    <div class="row"><button class="btn p" id="clAdd">+ Клиент</button></div></div>
    <h3>Ещё не отправлены</h3>${table(drafts, 'Черновиков нет. Нажми «+ Клиент».')}
    <h3 style="margin-top:18px">Отправлены в сбор документов</h3>${table(sent, 'Пока никого не отправил.')}
    ${arch.length ? `<details style="margin-top:18px"><summary class="sub" style="cursor:pointer">В архиве (${arch.length}) — убрал руководитель отдела продаж</summary>${table(arch, '')}</details>` : ''}
    <p class="sub" style="margin-top:10px">После отправки клиентом занимается сбор документов. Здесь видно, на каком он этапе. Паспорта и другие документы видят только сотрудники отделов.</p>`;
  $('#clAdd').onclick = () => clientDialog(null);
  $$('[data-cl]').forEach(r => r.onclick = () => clientDialog(list.find(c => c.id === +r.dataset.cl)));
}

// c — клиент из списка; null — новый; {form, deal_id} — новый с подставленными данными (из «+ Сделка»)
function clientDialog(c) {
  const isNew = !c || !c.id, sent = !!(c && c.sent_at);
  c = c || { form: {}, files: [] };
  c.files = c.files || [];
  const used = new Set(((S.mycl && S.mycl.list) || []).filter(x => x.id !== c.id && x.deal_id).map(x => x.deal_id));
  const deals = ((S.mycl && S.mycl.deals) || (S.mysData && S.mysData.deals) || []).filter(d => d.id === c.deal_id || (!d.has_student && !used.has(d.id)));
  if (c._deal && !deals.some(d => d.id === c._deal.id)) deals.unshift(c._deal); // только что созданная сделка
  const fileList = t => {
    const l = c.files.filter(f => f.type === t);
    return l.length ? l.map(f => `<div class="row" style="gap:6px">${tkFiles([f])}${f.payment ? '<span class="sub">из оплаты в сделке</span>' : ''}${!sent && !f.payment ? `<button type="button" class="btn" data-rmf="${f.id}" title="Убрать файл">✕</button>` : ''}</div>`).join('')
      : `<p class="sub">${t === 'contract' ? 'Договор ещё не прикреплён' : 'Чеков ещё нет'}</p>`;
  };
  const filesBlock = isNew ? '<p class="sub">Сначала нажми «Сохранить», потом прикрепи договор и чеки.</p>' : `
    <div class="grid2" style="margin-top:6px">
      <div><b>Договор</b>${fileList('contract')}<label class="btn" style="margin-top:6px">${ic('clip')} Прикрепить договор<input type="file" data-up="contract" accept=".pdf,.jpg,.jpeg,.png,.webp" multiple hidden></label></div>
      <div><b>Чеки</b>${fileList('receipt')}<label class="btn" style="margin-top:6px">${ic('clip')} Прикрепить чек<input type="file" data-up="receipt" accept=".pdf,.jpg,.jpeg,.png,.webp" multiple hidden></label></div>
    </div><p class="sub" id="clProg"></p>`;
  modal(`<h2 style="margin-bottom:4px">${isNew ? 'Новый клиент' : esc(c.form.name)}</h2>
    ${sent ? `<div class="row" style="margin-bottom:10px"><span class="tag">${esc(c.stage || '—')}</span><span class="sub">отправлен в сбор документов ${fd(c.sent_at.slice(0, 10))}</span></div>` : ''}
    <form id="clF"><fieldset style="border:0;padding:0;margin:0" ${sent ? 'disabled' : ''}>${studentFields(c.form)}
      <label class="f" style="margin-top:10px">Сделка (договор с этим клиентом)<select name="deal_id"><option value="">— выбрать позже —</option>
        ${deals.map(d => `<option value="${d.id}" ${d.id === c.deal_id ? 'selected' : ''}>${esc(d.client)}${d.contract_no ? ' №' + esc(d.contract_no) : ''} · ${fd(d.date)} · ${money(d.amount)}</option>`).join('')}</select></label></fieldset>
      <h3 style="margin-top:14px">Договор и чеки</h3>${filesBlock}
      ${sent ? '<p class="sub">Данные клиента теперь меняет сбор документов. Новый чек можно прикрепить: он сразу попадёт в документы клиента.</p>' : ''}
      <div class="row" style="margin-top:12px">${sent ? '' : `<button class="btn">Сохранить</button>${isNew ? '' : '<button type="button" class="btn p" id="clSend">Отправить в сбор документов →</button><button type="button" class="btn" id="clDel" style="margin-left:auto">Удалить черновик</button>'}`}
        <button type="button" class="btn" data-close>Закрыть</button></div></form>`, (el, close) => {
    el.style.width = 'min(820px,96vw)'; el.style.maxWidth = '820px';
    const mgr = $('[name=manager]', el); if (mgr) mgr.closest('label').style.display = 'none'; // продажник — это ты, подставится сам
    tkBindFiles(el);
    const reopen = async id => { close(); if (S.view !== 'myclients') { S.view = 'myclients'; render(); } await viewMyClients(); const x = S.mycl.list.find(y => y.id === id); if (x) clientDialog(x); };
    const body = () => { const f = $('#clF', el); const o = readStudentForm(f); delete o.manager; return { ...o, deal_id: +f.deal_id.value || null }; };
    $('#clF', el).onsubmit = run(async e => {
      e.preventDefault();
      if (isNew) { const r = await api('POST', '/api/my/clients', body()); toast('Сохранено. Теперь прикрепи договор и чеки'); return reopen(r.id); }
      await api('PATCH', '/api/my/clients/' + c.id, body()); toast('Сохранено'); reopen(c.id);
    });
    $$('[data-up]', el).forEach(inp => inp.onchange = run(async () => {
      const prog = $('#clProg', el);
      if (!sent) await api('PATCH', '/api/my/clients/' + c.id, body()); // чтобы не потерять то, что уже набрано в форме
      for (const file of inp.files) {
        const a = await tkUpload(file, p => { prog.textContent = `${file.name}: ${p}%`; });
        await api('POST', `/api/my/clients/${c.id}/files`, { attachment_id: a.id, type: inp.dataset.up });
      }
      toast(inp.dataset.up === 'contract' ? 'Договор прикреплён' : 'Чек прикреплён'); reopen(c.id);
    }));
    $$('[data-rmf]', el).forEach(b => b.onclick = run(async () => {
      if (!confirm('Убрать этот файл?')) return;
      await api('DELETE', `/api/my/clients/${c.id}/files/${b.dataset.rmf}`); reopen(c.id);
    }));
    if ($('#clSend', el)) $('#clSend', el).onclick = run(async () => {
      await api('PATCH', '/api/my/clients/' + c.id, body());
      if (!confirm(`Отправить «${$('#clF', el).name.value}» в сбор документов? После этого данные меняет уже сбор документов.`)) return;
      const r = await api('POST', `/api/my/clients/${c.id}/send`);
      toast(r.warning || (r.owner ? `Отправлен. Документы собирает: ${r.owner}` : 'Отправлен. Сотрудника сбора документов назначит директор'), !!r.warning); close(); viewMyClients();
    });
    if ($('#clDel', el)) $('#clDel', el).onclick = run(async () => {
      if (!confirm('Удалить черновик клиента вместе с прикреплёнными файлами?')) return;
      await api('DELETE', '/api/my/clients/' + c.id); toast('Черновик удалён'); close(); viewMyClients();
    });
  });
}

// Фото чеков к оплатам в окне сделки (salespay.js → myDealDialog): колонка «Чек» и кнопка 📎.
async function dealReceiptsBind(el, dealID, canAdd) {
  const rec = await api('GET', `/api/deals/${dealID}/receipts`).catch(() => ({}));
  $$('[data-prc]', el).forEach(td => {
    const pid = td.dataset.prc, l = rec[pid] || [];
    td.innerHTML = tkFiles(l) + (canAdd ? '<label class="btn" title="Прикрепить фото чека">' + ic('clip') + ' Чек<input type="file" accept=".pdf,.jpg,.jpeg,.png,.webp" hidden></label>' : (l.length ? '' : '<span class="sub">—</span>'));
    tkBindFiles(td);
    const inp = $('input[type=file]', td);
    if (inp) inp.onchange = run(async () => {
      const a = await tkUpload(inp.files[0]);
      await api('POST', `/api/deals/${dealID}/payments/${pid}/receipt`, { attachment_id: a.id });
      toast('Чек прикреплён'); dealReceiptsBind(el, dealID, canAdd);
    });
  });
}

VIEWS.myclients = viewMyClients;
