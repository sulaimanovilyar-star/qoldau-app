// «Слушать» в чате WhatsApp (wacalls_windows.go). Живёт в странице WhatsApp в отдельном «мире»: страница её не видит.
// Находит сообщение о записанном звонке и ставит в него кнопку. Сам звук играет в окне Qoldau, в WhatsApp он не попадает.
// Программе сообщает только: какой номер у сообщения о звонке, телефон открытого чата и «нажали». Тексты не отправляет.
(() => {
  if (window.top !== window || self.__qd) return;
  const say = m => { try { self.qoldauCall(JSON.stringify(m)); } catch (e) { } };
  let items = [], state = {}, hold = false, pressed = null;
  const CALL = /звон(ок|ка)|қоңырау|\b(voice|video|audio|missed) call\b/i;
  const TIME = /(^|\D)(\d{1,2}):(\d{2})(\D|$)/;
  const PHONE = /(?:^|_)(\d{10,15})@c\.us/;

  // сообщение о звонке: в нём есть слово «звонок» и нет обычного текста (его WhatsApp даёт выделять мышью)
  const isCall = r => !r.querySelector('.selectable-text') && CALL.test(r.innerText || '');
  function rowTime(r) { // часы и минуты на сообщении → минуты от начала дня
    const t = (r.innerText || '').split('\n').map(s => s.trim()).filter(s => /^\d{1,2}:\d{2}(\s?[AP]M)?$/i.test(s)).pop() || ((r.innerText || '').match(TIME) || [])[0];
    const m = t && t.match(/(\d{1,2}):(\d{2})/); if (!m) return null;
    let h = +m[1]; if (/PM/i.test(t) && h < 12) h += 12; if (/AM/i.test(t) && h === 12) h = 0;
    return h * 60 + +m[2];
  }
  const mins = ms => { const d = new Date(ms); return d.getHours() * 60 + d.getMinutes(); };
  const isToday = ms => new Date(ms).toDateString() === new Date().toDateString();
  // номер сообщения ещё неизвестен: сегодняшний звонок с тем же временем (WhatsApp пишет время начала или конца)
  // Продажник сам звонил из чата клиента (sure) — только в чат этого клиента
  const fits = (it, t, cp) => !it.msg && !(it.sure && it.phone && cp && it.phone !== cp) && isToday(it.from) && t != null && t >= mins(it.from) - 1 && t <= mins(it.to) + 1;

  // телефон открытого чата: из номеров сообщений, иначе из заголовка (у незаписанного контакта там сам номер)
  function chatPhone() {
    for (const r of document.querySelectorAll('#main [data-id]')) { const m = r.dataset.id.match(PHONE); if (m) return m[1]; }
    const h = document.querySelector('#main header'), m = h && (h.innerText || '').match(/\+?\d[\d\s()\-]{9,20}\d/);
    return m ? m[0].replace(/\D/g, '') : '';
  }

  // нажали «позвонить» (трубка вверху чата, пункт меню или само сообщение о звонке): запоминаем, в чьём чате
  document.addEventListener('click', e => {
    const b = e.target.closest && e.target.closest('button,[role=button],[role=menuitem],li,[data-id]'); if (!b || e.target.closest('[data-qoldau]')) return;
    const s = [b.getAttribute('aria-label'), b.title, ...[...b.querySelectorAll('[data-icon],[aria-label]')].map(x => (x.dataset.icon || '') + ' ' + (x.getAttribute('aria-label') || '')), (b.innerText || '').slice(0, 60)].join(' ');
    if (/звон|қоңырау|call|phone/i.test(s)) { const p = chatPhone(); if (p) pressed = { p, at: Date.now() }; }
  }, true);

  function scan() {
    if (!items.length) return;
    const rows = [...document.querySelectorAll('#main [data-id]')].filter(isCall); if (!rows.length) return;
    const used = new Set(items.map(x => x.msg).filter(Boolean)), cp = chatPhone(), way = new Set();
    for (const r of rows.slice().reverse()) {
      const id = r.dataset.id;
      let it = items.find(x => x.id && x.msg === id);
      if (!it && !hold && !used.has(id)) { // hold — звонок идёт: ждём его запись, чтобы не взять чужую
        const t = rowTime(r); it = items.find(x => !way.has(x) && fits(x, t, cp)); // items — новые первыми
        if (it && !it.id) { way.add(it); continue; } // эта запись ещё едет на сервер
        if (it) { it.msg = id; used.add(id); say({ op: 'match', id: it.id, msg: id, phone: cp }); }
      }
      if (it && !r.querySelector('[data-qoldau]')) put(r, it);
    }
  }

  const css = `:host{all:initial;display:block;margin:6px 0 2px;font:14px system-ui,"Segoe UI",sans-serif;color:inherit}
    .r{display:flex;align-items:center;gap:10px}
    button{all:unset;display:inline-flex;align-items:center;gap:7px;background:var(--qoldau-btn,#e7fff7);color:var(--qoldau-btn-ink,#00473a);font-weight:600;font-size:13.5px;border-radius:16px;padding:6px 13px 6px 11px;cursor:pointer;white-space:nowrap}
    button:hover{filter:brightness(1.08)} button:focus-visible{outline:2px solid #fff}
    svg{width:13px;height:13px;fill:currentColor} input{flex:1;min-width:110px;accent-color:var(--qoldau-btn,#00a884)} span{font-size:12.5px;opacity:.85;white-space:nowrap}
    input[hidden],span[hidden]{display:none}`;
  const I = { play: '<svg viewBox="0 0 24 24"><path d="M7 4l14 8-14 8z"/></svg>', pause: '<svg viewBox="0 0 24 24"><path d="M6 4h4v16H6zM14 4h4v16h-4z"/></svg>' };
  const ms = s => Math.floor(s / 60) + ':' + String(Math.floor(s % 60)).padStart(2, '0');

  function put(row, it) {
    // место — внутри пузыря: поднимаемся от слова «звонок», пока в элементе не окажется и время
    let box = [...row.querySelectorAll('*')].reverse().find(e => CALL.test(e.textContent || '')) || row;
    while (box !== row && box.parentElement && !TIME.test(box.innerText || '')) box = box.parentElement;
    const host = document.createElement('div'); host.dataset.qoldau = it.id;
    const sh = host.attachShadow({ mode: 'closed' });
    sh.innerHTML = `<style>${css}</style><div class="r"><button type="button"></button><input type="range" min="0" max="1000" value="0" aria-label="Место в записи" hidden><span hidden></span></div>`;
    const b = sh.querySelector('button'), pos = sh.querySelector('input'), tm = sh.querySelector('span');
    host.draw = () => {
      const s = state.id === it.id ? state : null;
      b.innerHTML = s && s.on ? I.pause + 'Пауза' : I.play + 'Слушать';
      pos.hidden = tm.hidden = !s;
      if (s) { const d = s.d || it.sec || 1; if (!pos.matches(':active')) pos.value = Math.round(s.t / d * 1000); tm.textContent = ms(s.t) + ' / ' + ms(d); }
    };
    ['click', 'mousedown', 'mouseup', 'pointerdown', 'keydown', 'dblclick'].forEach(t => host.addEventListener(t, e => e.stopPropagation())); // чтобы WhatsApp не принял нажатие за своё
    b.onclick = () => say({ op: 'play', id: it.id });
    pos.onchange = () => say({ op: 'seek', id: it.id, at: pos.value / 1000 });
    host.draw();
    box.appendChild(host);
  }

  self.__qd = {
    who() { const p = pressed && Date.now() - pressed.at < 120000 ? pressed : null; pressed = null; return JSON.stringify(p ? { phone: p.p, sure: true } : { phone: chatPhone(), sure: false }); },
    items(m) { items = m.list || []; hold = !!m.hold; scan(); },
    state(s) { state = s || {}; document.querySelectorAll('#main [data-qoldau]').forEach(h => h.draw && h.draw()); }
  };
  let wait = 0;
  const start = () => { new MutationObserver(() => { if (!wait) wait = setTimeout(() => { wait = 0; scan(); }, 250); }).observe(document.documentElement, { childList: true, subtree: true }); setInterval(scan, 3000); say({ op: 'ready' }); };
  document.documentElement ? start() : addEventListener('DOMContentLoaded', start);
})();
