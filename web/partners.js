'use strict';
// «Вузы-партнёры» (Iliyar, 2026-12-19): слева в меню, группа «Каждый день». Карточка — одна программа обучения:
// название программы крупно, вуз и город, за сколько продавать, дедлайн подачи, профессии, описание, фото и видео.
// Директор и администратор добавляют и меняют, отдел продаж (менеджеры и РОП) только смотрит (partners.go).

const pnList = s => String(s || '').split(/\n|;/).map(x => x.trim()).filter(Boolean);
// цена: одни цифры — сумма в тенге с пробелами; с буквами («25 000 юаней в год») — как написали
const pnPrice = s => { const t = String(s || '').trim(); return /^[\d\s\u00a0]+$/.test(t) ? money(+t.replace(/\D/g, '')) : t; };
const pnDays = d => d ? Math.round((new Date(d + 'T00:00:00') - new Date(today() + 'T00:00:00')) / 86400000) : null;
const pnLeft = d => {
  const n = pnDays(d);
  if (n == null) return ['none', 'срок не указан'];
  if (n < 0) return ['gone', 'приём закончился'];
  return [n <= 14 ? 'soon' : 'ok', n === 0 ? 'последний день' : `осталось ${n} ${plural(n, 'день', 'дня', 'дней')}`];
};
const pnWhere = p => [p.name, p.city].filter(Boolean).join(' · ');
const pnImgs = p => p.media.filter(m => m.kind === 'image');
const pnVids = p => p.media.filter(m => m.kind === 'video');

async function viewPartners() {
  const list = await api('GET', '/api/partners');
  if (S.view !== 'partners') return;
  S.partners = null; // подсказки в заявках в вуз (appDialog) возьмут свежий список
  const dir = fullRole(S.me.role);
  $('#main').innerHTML = `<div class="bar"><div><h1>Вузы-партнёры</h1><p class="sub">${list.length ? `${list.length} ${plural(list.length, 'программа', 'программы', 'программ')}` : ''}</p></div>
    ${dir ? '<button class="btn p" id="pnAdd">+ Добавить программу</button>' : ''}</div>
    ${list.length > 3 ? `<input type="search" id="pnQ" class="uq" value="${esc(S.pnQ || '')}" placeholder="Программа, вуз, город или профессия" aria-label="Найти программу">` : ''}
    <div class="pgrid" id="pnGrid"></div>`;
  const draw = () => {
    const q = (S.pnQ || '').trim().toLowerCase();
    const shown = list.filter(p => !q || [p.program, p.name, p.city, p.specialties].join(' ').toLowerCase().includes(q));
    $('#pnGrid').innerHTML = shown.map(p => pnCard(p)).join('')
      || `<p class="sub">${list.length ? 'Ничего не нашлось.' : dir ? 'Пока пусто. Нажми «+ Добавить программу».' : 'Директор ещё не добавил программы.'}</p>`;
    $$('#pnGrid [data-pn]').forEach(b => b.onclick = () => pnOpen(list.find(p => p.id === +b.dataset.pn), dir));
  };
  draw();
  if ($('#pnQ')) $('#pnQ').oninput = e => { S.pnQ = e.target.value; draw(); };
  if ($('#pnAdd')) $('#pnAdd').onclick = () => pnForm();
  if (S.pnShow) { const p = list.find(x => x.id === S.pnShow); S.pnShow = 0; if (p) pnOpen(p, dir); }
}

// карточка в списке
function pnCard(p) {
  const im = pnImgs(p), vd = pnVids(p), [cls, left] = pnLeft(p.deadline);
  return `<button class="pcard" data-pn="${p.id}">
    <span class="pcover">${im[0] ? `<img src="/api/attachments/${im[0].id}" alt="" loading="lazy">` : `<span class="pnone">${navIcon('partners')}</span>`}
      ${im.length + vd.length > 1 || vd.length ? `<span class="pcnt">${[im.length ? `${im.length} фото` : '', vd.length ? `${vd.length} видео` : ''].filter(Boolean).join(' · ')}</span>` : ''}</span>
    <span class="pbody"><b class="pprog">${esc(p.program || p.name)}</b><span class="puni">${esc(pnWhere(p))}</span>
      <span class="pfoot">${p.price ? `<span class="pprice"><small>Продавать за</small>${esc(pnPrice(p.price))}</span>` : '<span></span>'}
        <span class="pleft ${cls}">${p.deadline ? `до ${fd(p.deadline)}<small>${left}</small>` : left}</span></span></span></button>`;
}

// карточка целиком: то, что продажник рассказывает клиенту
function pnOpen(p, dir) {
  const im = pnImgs(p), [cls, left] = pnLeft(p.deadline), prof = pnList(p.specialties);
  modal(`<article class="pv">
    <header class="pvh ${im[0] ? '' : 'bare'}">${im[0] ? `<img src="/api/attachments/${im[0].id}" alt="">` : ''}
      <button class="pvx" data-close aria-label="Закрыть">×</button>
      <div class="pvt"><h2>${esc(p.program || p.name)}</h2><p>${esc(pnWhere(p))}</p></div></header>
    <div class="pvin">
      <div class="pvf">
        <div class="pvp"><span>Продавать за</span><b>${p.price ? esc(pnPrice(p.price)) : '—'}</b></div>
        <div class="pvd ${cls}"><span>Подать документы до</span><b>${p.deadline ? fd(p.deadline) : '—'}</b><em>${left}</em></div>
        ${dir && p.students ? `<div class="pvs"><span>Наши студенты в этом вузе</span><b>${p.students}</b></div>` : ''}
      </div>
      ${prof.length ? `<section><h3>Какие профессии есть</h3><ul class="pvprof">${prof.map(x => `<li>${esc(x)}</li>`).join('')}</ul></section>` : ''}
      ${p.about ? `<section><h3>О программе</h3><p class="pvabout">${esc(p.about)}</p></section>` : ''}
      ${p.media.length ? `<section><h3>Фото и видео</h3><div class="pvg">${p.media.map((m, i) => `<button class="pvm" data-pm="${i}" aria-label="${m.kind === 'video' ? 'Открыть видео' : 'Открыть фото'}">${m.kind === 'video'
        ? `<video src="/api/attachments/${m.id}#t=0.5" preload="metadata" muted playsinline></video><span class="pvplay">▶</span>` : `<img src="/api/attachments/${m.id}" alt="" loading="lazy">`}</button>`).join('')}</div></section>` : ''}
      <div class="row pvact"><button class="btn" data-close>Закрыть</button>${dir ? '<button class="btn p" id="pvEdit">Изменить</button><button class="btn bad" id="pvDel" style="margin-left:auto">Удалить программу</button>' : ''}</div>
    </div></article>`, (el, close) => {
    el.classList.add('pvbox');
    $$('[data-pm]', el).forEach(b => b.onclick = () => pnShow(p.media, +b.dataset.pm));
    if (im[0]) $('.pvh img', el).onclick = () => pnShow(p.media, p.media.indexOf(im[0]));
    if ($('#pvEdit', el)) $('#pvEdit', el).onclick = () => { close(); pnForm(p); };
    if ($('#pvDel', el)) $('#pvDel', el).onclick = run(async () => {
      if (!confirm(`Удалить программу «${p.program || p.name}» вместе с фото и видео? Вернуть будет нельзя.`)) return;
      await api('DELETE', '/api/partners/' + p.id); close(); toast('Программа удалена'); viewPartners();
    });
  });
}

// фото и видео крупно; ← → — следующее
function pnShow(media, i) {
  const v = document.createElement('div');
  v.className = 'viewer pnview';
  document.body.appendChild(v);
  const close = () => { v.remove(); document.removeEventListener('keydown', key, true); };
  const go = n => { i = (i + n + media.length) % media.length; draw(); };
  const draw = () => {
    const m = media[i], url = '/api/attachments/' + m.id;
    v.innerHTML = `<div class="vh"><b>${i + 1} из ${media.length}</b><div class="row">${media.length > 1 ? '<button class="btn" data-go="-1" aria-label="Предыдущее">←</button><button class="btn" data-go="1" aria-label="Следующее">→</button>' : ''}<button class="btn" data-x>Закрыть</button></div></div>
      <div class="vb">${m.kind === 'video' ? `<video src="${url}" controls autoplay controlsList="nodownload noremoteplayback" disablePictureInPicture></video>` : `<img src="${url}" alt="">`}</div>`;
    v.querySelector('[data-x]').onclick = close;
    v.querySelectorAll('[data-go]').forEach(b => b.onclick = () => go(+b.dataset.go));
  };
  const key = e => {
    if (e.key === 'Escape') { e.stopPropagation(); close(); }
    if (media.length > 1 && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) { e.preventDefault(); go(e.key === 'ArrowLeft' ? -1 : 1); }
  };
  document.addEventListener('keydown', key, true);
  draw();
}

// форма директора: всё в одном окне, фото и видео — тут же
function pnForm(p = { media: [] }) {
  const add = [], del = new Set(); // выбранные новые файлы; убранные прежние
  modal(`<h2>${p.id ? 'Изменить программу' : 'Новая программа'}</h2><form id="pF" class="pnf">
    <label class="f pnbig">Название программы *<input name="program" required maxlength="200" value="${esc(p.program || '')}" placeholder="Бакалавриат: компьютерные науки"></label>
    <div class="pn2"><label class="f">Название вуза *<input name="name" required maxlength="200" value="${esc(p.name || '')}" placeholder="Уханьский университет"></label>
      <label class="f">Город *<input name="city" required maxlength="100" value="${esc(p.city || '')}" placeholder="Ухань"></label>
      <label class="f">Цена — за сколько продавать<input name="price" maxlength="100" value="${esc(p.price || '')}" placeholder="3 500 000"></label>
      <label class="f">Дедлайн подачи<input type="date" name="deadline" value="${esc(p.deadline || '')}"></label></div>
    <label class="f">Специальности — какие профессии есть, по одной в строке<textarea name="specialties" rows="4" placeholder="Программист&#10;Аналитик данных&#10;Инженер по робототехнике">${esc(p.specialties || '')}</textarea></label>
    <label class="f">Описание — что рассказать клиенту<textarea name="about" rows="5" placeholder="Язык обучения, общежитие, стипендия, что входит в цену">${esc(p.about || '')}</textarea></label>
    <div class="f">Фото и видео<div class="pvg pnup" id="pfG"></div></div>
    <p class="sub" style="margin:0">Первое фото станет обложкой карточки.</p>
    <div class="row"><button class="btn p" id="pfS">Сохранить</button><button type="button" class="btn" data-close>Отмена</button><span class="sub" id="pfP"></span></div></form>`, (el, close) => {
    el.style.width = 'min(760px,100%)';
    const draw = () => {
      $('#pfG', el).innerHTML = p.media.filter(m => !del.has(m.id)).map(m => `<span class="pvm">${m.kind === 'video' ? `<video src="/api/attachments/${m.id}#t=0.5" preload="metadata" muted></video><span class="pvplay">▶</span>` : `<img src="/api/attachments/${m.id}" alt="">`}<button type="button" class="pmx" data-rm="${m.id}" aria-label="Убрать">×</button></span>`).join('')
        + add.map((f, i) => `<span class="pvm">${f.type.startsWith('video') ? `<video src="${f.url}#t=0.5" preload="metadata" muted></video><span class="pvplay">▶</span>` : `<img src="${f.url}" alt="">`}<button type="button" class="pmx" data-ra="${i}" aria-label="Убрать">×</button></span>`).join('')
        + '<label class="pvm pvadd"><input type="file" accept="image/jpeg,image/png,image/webp,video/mp4,video/quicktime,video/webm" multiple hidden><span>+ Фото или видео</span></label>';
      $$('[data-rm]', el).forEach(b => b.onclick = () => { del.add(+b.dataset.rm); draw(); });
      $$('[data-ra]', el).forEach(b => b.onclick = () => { URL.revokeObjectURL(add.splice(+b.dataset.ra, 1)[0].url); draw(); });
      $('.pvadd input', el).onchange = e => { for (const f of e.target.files) { f.url = URL.createObjectURL(f); add.push(f); } draw(); };
    };
    draw();
    const pr = el.querySelector('[name=price]');
    pr.onblur = () => { if (/^[\d\s\u00a0]+$/.test(pr.value.trim())) pr.value = (+pr.value.replace(/\D/g, '')).toLocaleString('ru-RU'); };
    $('#pF', el).onsubmit = run(async e => {
      e.preventDefault();
      const b = $('#pfS', el); if (b.disabled) return;
      b.disabled = true;
      try {
        const o = Object.fromEntries(['program', 'name', 'city', 'price', 'deadline', 'specialties', 'about'].map(k => [k, e.target.elements[k].value]));
        const id = p.id || (await api('POST', '/api/partners', o)).id;
        if (p.id) await api('PATCH', '/api/partners/' + p.id, o);
        else p = { ...o, id, media: [] }; // файл не загрузился — «Сохранить» ещё раз не заведёт вторую карточку
        for (const m of [...del]) { await api('DELETE', `/api/partners/${id}/media/${m}`); p.media = p.media.filter(x => x.id !== m); del.delete(m); }
        const total = add.length;
        while (add.length) {
          const r = await tkUpload(add[0], pct => { $('#pfP', el).textContent = `Загружаю ${total - add.length + 1} из ${total}: ${pct}%`; });
          await api('POST', `/api/partners/${id}/media`, { attachment_id: r.id });
          URL.revokeObjectURL(add.shift().url);
        }
        close(); toast('Программа сохранена'); S.pnShow = id; viewPartners();
      } finally { b.disabled = false; $('#pfP', el).textContent = ''; }
    });
  });
}
