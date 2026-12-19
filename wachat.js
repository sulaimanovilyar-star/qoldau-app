// «Лиды»: из чата клиента не выйти (Илияр, 19.12.2026). Живёт в странице WhatsApp (wachat_windows.go) и ставится раньше
// самой страницы, поэтому клавиши видит первой. Пока раздел «Лиды» открыт (on):
//   - список чатов, значки и окна слева спрятаны; Esc и сочетания клавиш WhatsApp, которые уводят из чата, не работают;
//   - чат закрыли, удалили, страницу обновили — всё закрыто нашей заставкой, чат открывается снова сам;
//   - внутри открыли чужой чат (ссылка, карточка контакта, группа, уведомление) — он тут же закрывается, и чат клиента
//     возвращается. Чей чат открыт, узнаём по номеру в сообщениях или в заголовке, а если номера нет — по имени;
//   - не вышло несколько раз (например, номера нет в WhatsApp) — заставка с кнопкой, списка чатов всё равно не видно.
// В пункте меню «WhatsApp» (on=false) ничего этого нет. Вход по QR-коду не трогаем никогда.
(() => {
  if (window.top !== window || window.__qoldauOne) return;
  const KEY = 'qoldauOne', TRY = 'qoldauTry', WAIT = 2500, MAX = 4;
  const OVER = '[role=dialog],[aria-modal=true],[role=menu],[data-animate-modal-popup],[data-animate-media-viewer],[data-animate-dropdown-item]';
  const $ = s => document.querySelector(s), now = () => Date.now(), born = now();
  const side = () => $('#side') || $('#pane-side'), main = () => $('#main');
  const over = () => [...document.querySelectorAll(OVER)].find(e => e.getClientRects().length) || null;
  const digits = s => String(s || '').replace(/\D/g, ''), same = (a, b) => !!a && !!b && a.slice(-8) === b.slice(-8);
  const load = k => { try { return JSON.parse(sessionStorage.getItem(k)); } catch (e) { return null; } };
  const save = (k, v) => { try { sessionStorage.setItem(k, JSON.stringify(v)); } catch (e) { } };
  // номер в ссылке на чат: wa.me/…, whatsapp://send?phone=…, web.whatsapp.com/send?phone=…; null — не такая ссылка
  const linkPhone = u => {
    const m = String(u).match(/^(?:whatsapp:\/\/send|https?:\/\/(?:api|web|www)\.whatsapp\.com\/send|https?:\/\/wa\.me)\/?([^?#]*)(\?[^#]*)?/i);
    return m && (digits((m[2] || '').replace(/.*[?&]phone=([^&]*).*/, '$1')) || digits(m[1]));
  };

  const here = () => digits(new URLSearchParams(location.search).get('phone')); // чей номер в адресе этой страницы

  // names: как называется чат каждого клиента; ids — номера сообщений его чата (переименовали контакт — сообщения те же)
  const st = { on: false, phone: '', names: {}, ids: new Set(), go: 0, grace: 0, before: '', old: new Set(), changed: false, had: false, moved: false, dlg: false, gone: 0, wrong: false, fail: false, set: [], t: 0, esc: 0 };

  // ---------- чей чат открыт ----------
  const title = () => { const e = $('#main header span[dir=auto]') || $('#main header span[title]'); return e ? (e.getAttribute('title') || e.textContent || '').trim() : ''; };
  const ids = () => [...document.querySelectorAll('#main [data-id]')].map(e => e.dataset.id);
  function who() { // our, other или '' — не понять
    for (const id of ids()) {
      const m = id.match(/^(?:true|false)_(\d[\d-]*)@(c\.us|g\.us|lid|newsletter|broadcast)/);
      if (m && m[2] === 'c.us') return same(m[1], st.phone) ? 'our' : 'other';
      if (m && m[2] !== 'lid') return 'other';
    }
    const t = title();
    return /^\+?\d[\d\s()\-\u00a0]{8,22}\d$/.test(t) ? (same(digits(t), st.phone) ? 'our' : 'other') : '';
  }

  // ---------- открыть чат клиента ----------
  // ссылка на чат внутри страницы; in — WhatsApp открыл чат сам, без загрузки заново
  function open(phone) {
    if (!side()) return 'no';
    for (const h of ['whatsapp://send?phone=' + phone, 'https://wa.me/' + phone]) {
      const a = document.createElement('a'); a.href = h; a.style.display = 'none'; document.body.append(a);
      let hit = false; const end = e => { if (e.target === a) { hit = e.defaultPrevented; e.preventDefault(); } };
      window.addEventListener('click', end); a.click(); window.removeEventListener('click', end); a.remove();
      if (hit) return 'in';
    }
    return 'no';
  }
  const hard = () => { location.href = location.origin + '/send?phone=' + st.phone; };
  const begin = () => Object.assign(st, { go: now(), grace: now() + WAIT, before: title(), old: new Set(ids()), changed: false, had: false, dlg: false });
  function reopen(byAddress) {
    const q = load(TRY) || { n: 0, at: 0 }, n = now() - q.at < 60000 ? q.n : 0;
    if (n >= MAX) return fail();
    save(TRY, { n: n + 1, at: now() });
    begin(); paint();
    if (byAddress || open(st.phone) !== 'in') hard();
  }
  function settle() { // открыт чат нашего клиента
    const t = title(); if (t) st.names[st.phone] = t;
    Object.assign(st, { grace: 0, wrong: false, moved: false, dlg: false, ids: new Set(ids()) });
    if (load(TRY)) save(TRY, null);
    paint();
  }
  function fail() { Object.assign(st, { fail: true, grace: 0 }); paint(); }

  // ---------- что видно ----------
  const sheet = new CSSStyleSheet();
  sheet.replaceSync(`html[data-qoldau-one] #side,html[data-qoldau-one] #pane-side{visibility:hidden!important;pointer-events:none!important}
    html[data-qoldau-shut] body,html[data-qoldau-shut] body *{visibility:hidden!important}
    html[data-qoldau-shut] body :is(${OVER}),html[data-qoldau-shut] body :is(${OVER}) *{visibility:visible!important}`);
  const wear = () => { if (!document.adoptedStyleSheets.includes(sheet)) document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet]; };
  let cover = null, coverText = null, coverSub = null, coverBtn = null;
  function makeCover() {
    const el = (tag, css, text) => { const e = document.createElement(tag); e.style.cssText = css; if (text) e.textContent = text; return e; };
    const dark = matchMedia('(prefers-color-scheme: dark)').matches;
    cover = el('div', `position:fixed;inset:0;z-index:2147483000;display:none;flex-direction:column;align-items:center;justify-content:center;gap:8px;padding:24px;text-align:center;font:15px/1.45 "Segoe UI",system-ui,sans-serif;background:var(--qoldau-bg,${dark ? '#15171b' : '#f3f4f6'});color:var(--qoldau-ink,${dark ? '#eceef1' : '#111'})`);
    cover.dataset.qoldauCover = '1';
    coverText = el('b', 'font-size:16px'); coverSub = el('div', 'opacity:.75;max-width:420px');
    coverBtn = el('button', 'margin-top:8px;border:0;border-radius:10px;padding:10px 18px;font:600 15px "Segoe UI",system-ui,sans-serif;cursor:pointer;background:var(--qoldau-btn,#2563eb);color:var(--qoldau-btn-ink,#fff)', 'Открыть чат снова');
    coverBtn.onclick = () => { if (api.go(st.phone) !== 'in') hard(); };
    cover.append(coverText, coverSub, coverBtn);
  }
  function paint() {
    const root = document.documentElement; if (!root) return;
    wear();
    if (root.hasAttribute('data-qoldau-one') !== st.on) root.toggleAttribute('data-qoldau-one', st.on);
    const shut = st.on && !!(st.fail || side() && (st.gone || st.wrong) || st.grace && st.moved && main() && now() - st.go > 300);
    if (root.hasAttribute('data-qoldau-shut') !== shut) root.toggleAttribute('data-qoldau-shut', shut);
    const show = shut && !over();
    if (!show && !cover) return;
    if (!cover) makeCover();
    const text = st.fail ? 'Чат не открылся' : 'Открываем чат…', sub = st.fail ? 'Возможно, этого номера нет в WhatsApp. Проверь номер клиента справа.' : '';
    if (coverText.textContent !== text) { coverText.textContent = text; coverSub.textContent = sub; }
    coverBtn.style.display = st.fail ? '' : 'none';
    if (cover.parentNode !== root) root.append(cover);
    const d = show ? 'flex' : 'none'; if (cover.style.display !== d) cover.style.display = d;
  }

  // прячем всё, что слева от чата, и растягиваем чат. Панель справа (данные контакта, поиск) и окна поверх — остаются
  const has = (e, k) => st.set.some(x => x[0] === e && x[1] === k);
  const put = (e, k, v) => { if (!has(e, k)) st.set.push([e, k]); if (e.style.getPropertyValue(k) !== v) e.style.setProperty(k, v, 'important'); };
  const clean = () => { for (const [e, k] of st.set) e.style.removeProperty(k); st.set = []; };
  function fit() {
    if (!st.on) { if (st.set.length) clean(); return; }
    const s = side(), m = main(); if (!s || !m) return;
    let c = m.parentElement; while (c && !c.contains(s)) c = c.parentElement;
    const a = c && [...c.children].find(e => e.contains(s)), b = c && [...c.children].find(e => e.contains(m));
    if (!a || !b || a === b) return;
    put(a, 'display', 'none'); put(b, 'flex', '1 1 100%'); put(b, 'width', '100%'); put(b, 'max-width', 'none');
    for (let e = b; e.parentElement && e !== document.body; e = e.parentElement) {
      if (e !== b) put(e, 'min-width', '0');
      for (const x of e.parentElement.children) {
        if (x === e || /^(SCRIPT|STYLE|LINK)$/.test(x.tagName) || has(x, 'display')) continue;
        const r = x.getBoundingClientRect();
        if (r.width > 0 && r.height > innerHeight * .4 && r.left < innerWidth * .3 && r.right < innerWidth - 8) put(x, 'display', 'none');
      }
    }
  }

  // ---------- сторож ----------
  function light() { // сразу, до того как страница нарисуется: чата нет — ничего и не видно
    if (!st.on) return;
    const m = main(), gone = !!side() && !m;
    if (m) st.had = true;
    if (gone !== !!st.gone) st.gone = gone ? now() : 0;
    paint();
  }
  function step() {
    st.t = 0; light(); fit();
    if (!st.on || !st.phone || st.fail || !side() && !main()) return; // загрузка или QR-код
    if (over() && st.grace && (!st.had || st.moved && !st.changed && title())) st.dlg = true; // чат не открылся, а WhatsApp показал окно: скорее всего, номера нет
    if (st.gone) {
      if (over()) return;
      if (st.dlg) return fail();
      const self = same(here(), st.phone) && now() - born < 8000; // адрес с номером: WhatsApp откроет чат сам
      if (now() >= (st.grace && !st.had ? st.grace : st.gone + (self && !st.had ? 4000 : 60))) reopen();
      return;
    }
    const w = who(), t = title(), name = st.names[st.phone];
    if (st.grace) {
      const l = ids();
      if (!w && !t && !l.length && now() - st.go > 400) return settle(); // ни имени, ни сообщений не нашли (WhatsApp поменял страницу): чужой чат не узнаем, но и не мешаем
      // чат сменился: другое имя или совсем другие сообщения (просто новое сообщение — не смена)
      if (t !== st.before || l.length && st.old.size && !l.some(x => st.old.has(x))) st.changed = true;
      if (w === 'our' || !w && t && (t === name || st.changed && (st.moved || !name))) return settle();
      if (now() < st.grace) return;
      if (w === 'other') return st.dlg && !st.changed ? fail() : reopen();
      if (!t) return settle();
      if (st.changed) return reopen();
      if (st.moved) return st.dlg ? fail() : reopen(true); // чат не сменился: открываем адресом
      return settle(); // ничего не менялось — это и есть чат клиента, просто под новым именем
    }
    if (w === 'our' || !w && (!t || !name || t === name || ids().some(x => st.ids.has(x)))) {
      if (t && t !== name) st.names[st.phone] = t;
      const l = ids(); if (l.length) { if (st.ids.size > 2000) st.ids.clear(); l.forEach(x => st.ids.add(x)); }
      if (st.wrong) settle(); else if (load(TRY)) save(TRY, null); // чат на месте: попытки считаем заново
      return;
    }
    st.wrong = true; reopen();
  }
  new MutationObserver(() => { if (!st.on) return; light(); if (!st.t) st.t = setTimeout(step, 60); }).observe(document, { childList: true, subtree: true });
  let beat = 0;
  setInterval(() => { beat++; if (st.on && (st.grace || st.gone || st.wrong || beat % 10 === 0)) step(); }, 100);
  window.addEventListener('resize', () => { if (st.on) { clean(); fit(); } });

  // ---------- клавиши и ссылки ----------
  const stop = e => { e.preventDefault(); e.stopImmediatePropagation(); };
  const keys = e => {
    if (!st.on || !side() && !main() || cover && cover.contains(e.target)) return;
    const top = over();
    if (document.documentElement.hasAttribute('data-qoldau-shut') && !top) return stop(e); // под заставкой ничего не нажать
    if (e.key === 'Escape') { // закрывает только меню, окно или фото; второй раз подряд — уже нет, чтобы не закрыть и чат
      if (top && (e.type !== 'keydown' || now() - st.esc > 600)) { if (e.type === 'keydown') st.esc = now(); return; }
      return stop(e);
    }
    const gr = e.getModifierState && e.getModifierState('AltGraph'); // AltGr — это буквы (₸, €), не команда
    if (e.ctrlKey && e.altKey && !gr) { // из команд WhatsApp оставляем смайлики, GIF, стикеры и поиск внутри чата
      if (!e.shiftKey && /^Key[EGS]$/.test(e.code) || e.shiftKey && e.code === 'KeyF' || /^(Control|Alt|Shift)/.test(e.key)) return;
      return stop(e);
    }
    if (e.altKey && !e.ctrlKey && e.code === 'KeyK' || e.altKey && /^Arrow(Left|Right)$/.test(e.code) || /^Browser(Back|Forward|Home)$/.test(e.code)) stop(e);
  };
  for (const t of ['keydown', 'keypress', 'keyup']) window.addEventListener(t, keys, true);
  const links = e => { // ссылка на чат с другим номером; свои нажатия программы (isTrusted=false) не трогаем
    const a = st.on && e.isTrusted && e.target.closest && e.target.closest('a[href]'), p = a ? linkPhone(a.href) : null;
    if (p !== null && !same(p, st.phone)) stop(e);
  };
  for (const t of ['click', 'auxclick']) window.addEventListener(t, links, true);
  for (const t of ['mousedown', 'mouseup', 'pointerdown', 'pointerup']) window.addEventListener(t, e => { if (st.on && (e.button === 3 || e.button === 4)) stop(e); }, true); // боковые кнопки мыши

  // ---------- команды программы ----------
  const api = window.__qoldauOne = {
    // открыть чат клиента; no — страница ссылку не поняла, программа откроет адресом
    go(phone) {
      Object.assign(st, { moved: !!st.phone && !same(st.phone, phone), phone, fail: false, wrong: false });
      if (st.moved) st.ids = new Set();
      save(TRY, null); save(KEY, { on: st.on, phone });
      begin(); const r = open(phone); light(); return r;
    },
    state: () => JSON.stringify({ on: st.on, fail: st.fail, gone: !!st.gone, grace: st.grace - now(), had: st.had, dlg: st.dlg, wrong: st.wrong, moved: st.moved, tries: load(TRY), href: location.href }),
    // on — раздел «Лиды», иначе обычный WhatsApp
    set(on, phone) {
      if (phone !== st.phone) { Object.assign(st, { moved: !!st.phone, phone, fail: false, wrong: false, ids: new Set() }); begin(); }
      if (on !== st.on) { Object.assign(st, { on, gone: 0, wrong: false }); if (!on) st.fail = false; }
      save(KEY, { on, phone }); paint(); step();
    }
  };
  // страница загрузилась заново: помним, что было, и не ждём программу
  const was = load(KEY), at = here();
  if (was) Object.assign(st, { on: !!was.on, phone: String(was.phone || '') });
  else if (at) Object.assign(st, { on: true, phone: at }); // первый адрес с номером открывают только «Лиды»
  if (st.on && st.phone && at && !same(at, st.phone)) location.replace(location.origin + '/send?phone=' + st.phone); // обновили страницу, а в адресе прошлый клиент
  paint();
})();
