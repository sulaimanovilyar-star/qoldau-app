// «Сотрудники» → «Учётки из Бугмашины» (bmusers.go): учётки всем сотрудникам, перенесённым из Бугмашины.
// Программа сама придумывает логин и временный пароль; при первом входе сотрудник ставит свой.
// Кто уже зарегистрировался сам, тому учётку не создаём: привязываем его к карточке из Бугмашины (тогда видны его сделки).

async function bmUsersDialog() {
  const d = await api('GET', '/api/users/bm');
  if (!d.cards.length) return modal(`<h2>Учётки из Бугмашины</h2><p>Все сотрудники из Бугмашины уже с учётками.</p><div class="row"><button class="btn" data-close>Закрыть</button></div>`);
  const roles = Object.entries(d.roles).filter(([k]) => !fullRole(k) && k !== 'pending');
  const act = c => c.match_id ? 'u' + c.match_id : c.role ? 'create' : 'skip';
  const row = c => `<tr data-bm="${c.staff_id}">
    <td><b>${esc(c.name)}</b><br><span class="sub">${esc(c.position || 'без должности')}${c.salary ? ' · ' + money(c.salary) : ''}</span></td>
    <td><select data-act style="min-width:210px"><option value="create" ${act(c) === 'create' ? 'selected' : ''}>Создать учётку</option>
      <optgroup label="Уже зарегистрировался сам:">${d.accounts.map(a => `<option value="u${a.id}" ${act(c) === 'u' + a.id ? 'selected' : ''}>Это ${esc(a.name)}</option>`).join('')}</optgroup>
      <option value="skip" ${act(c) === 'skip' ? 'selected' : ''}>Пропустить</option>
      <option value="archive">Его больше нет — убрать в архив</option></select>
      ${c.match_id ? '<br><span class="sub">похоже, это он: проверь</span>' : ''}</td>
    <td><select data-role><option value="">— выбери —</option>${roles.map(([k, t]) => `<option value="${k}" ${k === c.role ? 'selected' : ''}>${t}</option>`).join('')}</select></td>
    <td><input data-login value="${esc(c.login)}" maxlength="30" style="width:150px"></td></tr>`;
  modal(`<h2>Учётки из Бугмашины</h2>
    <p class="sub">Тут сотрудники из Бугмашины, у которых ещё нет учётки. Программа придумает каждому временный пароль. При первом входе он сам поставит свой.
    Если человек уже зарегистрировался сам, выбери «Это …»: тогда новая учётка не создаётся, а его старые сделки появятся у него в «Моих продажах». Если человека больше нет, выбери «Его больше нет — убрать в архив».</p>
    <div class="tablewrap" style="max-height:55vh;overflow:auto"><table><tr><th>Из Бугмашины</th><th>Что сделать</th><th>Должность</th><th>Логин</th></tr>${d.cards.map(row).join('')}</table></div>
    <div class="row" style="margin-top:12px"><button class="btn p" id="bmGo">Готово</button><button class="btn" data-close>Отмена</button><span class="sub" id="bmCnt"></span></div>`, (el, close) => {
    el.style.width = 'min(1000px,96vw)'; el.style.maxWidth = '1000px';
    const rows = () => $$('[data-bm]', el);
    const sync = () => {
      let n = 0, l = 0, g = 0;
      rows().forEach(r => {
        const a = $('[data-act]', r).value;
        $('[data-role]', r).disabled = $('[data-login]', r).disabled = a !== 'create';
        if (a === 'create') n++; else if (a === 'archive') g++; else if (a !== 'skip') l++;
      });
      $('#bmCnt', el).textContent = `Создать: ${n} · привязать: ${l}${g ? ` · в архив: ${g}` : ''}`;
    };
    rows().forEach(r => {
      $('[data-act]', r).onchange = sync;
      $('[data-role]', r).onchange = e => { if (e.target.value && $('[data-act]', r).value === 'skip') $('[data-act]', r).value = 'create'; sync(); };
    });
    sync();
    $('#bmGo', el).onclick = run(async () => {
      const items = [];
      for (const r of rows()) {
        const a = $('[data-act]', r).value, name = $('b', r).textContent;
        if (a === 'skip') continue;
        if (a === 'archive') { items.push({ staff_id: +r.dataset.bm, action: 'archive' }); continue; }
        if (a === 'create') {
          if (!$('[data-role]', r).value) throw new Error(`${name}: выбери должность или «Пропустить»`);
          items.push({ staff_id: +r.dataset.bm, action: 'create', role: $('[data-role]', r).value, login: $('[data-login]', r).value });
        } else items.push({ staff_id: +r.dataset.bm, action: 'link', user_id: +a.slice(1) });
      }
      if (!items.length) throw new Error('Никого не выбрал');
      const res = await api('POST', '/api/users/bm', { items });
      close(); viewUsers(); bmUsersResult(res, d.roles);
    });
  });
}

function bmUsersResult(res, roles) {
  const text = res.created.map(c => `${c.name} (${roles[c.role] || c.role}): логин ${c.login}, временный пароль ${c.password}`).join('\n');
  modal(`<h2>Готово</h2>
    ${res.created.length ? `<p><b>Создано учёток: ${res.created.length}.</b> Пароли видны только сейчас: скопируй и разошли каждому его строку. При первом входе он сам поставит свой пароль.</p>
      <div class="tablewrap" style="max-height:40vh;overflow:auto"><table><tr><th>Сотрудник</th><th>Должность</th><th>Логин</th><th>Временный пароль</th></tr>
      ${res.created.map(c => `<tr><td>${esc(c.name)}</td><td>${esc(roles[c.role] || c.role)}</td><td><b>${esc(c.login)}</b></td><td><b style="font-family:monospace;font-size:15px">${esc(c.password)}</b></td></tr>`).join('')}</table></div>
      <textarea id="bmTxt" readonly style="width:100%;height:90px;margin-top:8px">${esc(text)}</textarea>
      <div class="row"><button class="btn p" id="bmCopy">Скопировать всё</button></div>` : ''}
    ${res.linked.length ? `<p><b>Привязано к своим учёткам: ${res.linked.length}</b> (${res.linked.map(esc).join(', ')}). Их сделки из Бугмашины теперь видны у них в «Моих продажах».</p>` : ''}
    ${(res.archived || []).length ? `<p><b>Убрано в архив: ${res.archived.length}</b> (${res.archived.map(esc).join(', ')}). Их больше нет в «Отделе продаж» у РОП и в новых месяцах зарплаты; прошлые начисления и выплаты остаются.</p>` : ''}
    ${res.failed.length ? `<p class="err"><b>Не получилось:</b><br>${res.failed.map(f => `${esc(f.name)}: ${esc(f.error)}`).join('<br>')}</p>` : ''}
    <div class="row" style="margin-top:10px"><button class="btn" data-close>Закрыть</button></div>`, el => {
    el.style.width = 'min(860px,96vw)'; el.style.maxWidth = '860px';
    if ($('#bmCopy', el)) $('#bmCopy', el).onclick = async () => {
      const t = $('#bmTxt', el);
      try { await navigator.clipboard.writeText(t.value); } catch (e) { t.select(); document.execCommand('copy'); }
      toast('Скопировано');
    };
  });
}
