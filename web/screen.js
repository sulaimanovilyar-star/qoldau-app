// «Экран сотрудника» (сервер — screen.go, окно — screen_windows.go).
// Директор или администратор видит экран компьютера сотрудника вживую: WhatsApp, WeChat, ChatGPT,
// браузер — всё, что там открыто, и, включив «Управлять», нажимает и печатает у него.
// У сотрудника, пока на него смотрят, вверху горит красная полоса.

// ---------- у сотрудника: окно программы присылает снимки ----------
const SCR = { on: false };
const scrSleep = ms => new Promise(r => setTimeout(r, ms));

function scrBar(by) {
  let b = $('.scr-bar');
  if (!b) { b = document.createElement('div'); b.className = 'scr-bar'; document.body.appendChild(b); }
  b.innerHTML = `👁 <b>${esc(by || T('Директор'))}</b> <span>${T('смотрит экран этого компьютера')}</span>`;
}
const scrBarOff = () => { const b = $('.scr-bar'); if (b) b.remove(); };

function scrBlob(b64) {
  const s = atob(b64), a = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) a[i] = s.charCodeAt(i);
  return new Blob([a], { type: 'image/jpeg' });
}

// scrInfo: что это за программа — директор видит это в «Экране» и в «Сотрудниках» (clientinfo.go).
// wait=1 — страница ждёт, пока сотрудник освободится, чтобы перейти на новую версию; rerr — почему окно
// не обновилось; cd — сколько секунд осталось до обновления; rn=1 — окно скачивает новую программу.
function scrInfo() {
  const app = !!(window.qoldauHostVersion || window.qoldauShot || window.qoldauWeb); // окно программы, а не браузер
  return 'win=' + (window.qoldauScreen ? 1 : 0) + '&app=' + (app ? 1 : 0) + '&kiosk=' + (window.qoldauKiosk ? 1 : 0) +
    '&renew=' + (window.qoldauRenew ? 1 : 0) + '&host=' + encodeURIComponent(window.qoldauHostVersion || '') +
    '&wait=' + (updPending ? 1 : 0) + (renewErr ? '&rerr=' + encodeURIComponent(renewErr) : '') +
    (updLeft ? '&cd=' + updLeft : '') + (renewing ? '&rn=1' : ''); // отсчёт перед обновлением и «окно обновляется» — проценты у администратора
}

async function scrPoll() {
  if (!S.me || S.me.as_by || fullRole(S.me.role) || SCR.on) return;
  try {
    const r = await api('GET', '/api/screen/poll?' + scrInfo());
    if (r.upd && r.upd !== updSeen) { updSeen = r.upd; renewErr = ''; updNow(); } // администратор нажал «Обновить»: каждую просьбу — один раз
    if (r.watch && window.qoldauScreen) scrRun(r.by);
    else if (r.watch && updPending) reloadForUpdate(); // старая страница в старом окне: перейти, а окно обновится при входе
    else if (r.watch) checkHost('now'); // окно старое: директор ждёт экран — обновиться сразу
  } catch (e) { }
}

async function scrRun(by) {
  SCR.on = true;
  scrBar(by);
  const uid = S.me.id;
  let fails = 0;
  while (SCR.on && S.me && S.me.id === uid && !S.me.as_by) {
    const t0 = Date.now();
    let shot = null;
    try { shot = await window.qoldauScreen(); } catch (e) { }
    const hdr = { 'X-Qoldau': '1' };
    let body = new Blob([]);
    if (shot && shot.data) {
      body = scrBlob(shot.data);
      hdr['Content-Type'] = 'image/jpeg'; hdr['X-W'] = String(shot.w); hdr['X-H'] = String(shot.h);
    }
    let evs = [];
    try {
      const res = await fetch('/api/screen/frame', { method: 'POST', headers: hdr, body, credentials: 'same-origin' });
      const j = await res.json();
      if (!res.ok || !j.watch) break;
      if (j.by) scrBar(j.by);
      evs = j.events || [];
      if (evs.length && window.qoldauInput) await window.qoldauInput(evs);
      fails = 0;
    } catch (e) {
      if (++fails > 5) break;
    }
    // пока директор нажимает — чаще, чтобы он сразу видел результат
    await scrSleep(Math.max(60, (evs.length ? 200 : 500) - (Date.now() - t0)));
  }
  SCR.on = false;
  scrBarOff();
}
setInterval(scrPoll, 3000);
setTimeout(scrPoll, 2000);

// ---------- у директора: смотреть и управлять ----------
const SCR_KEYS = new Set(['Enter', 'Backspace', 'Tab', 'Escape', 'Delete', 'Insert', 'ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown',
  'Home', 'End', 'PageUp', 'PageDown', 'F1', 'F2', 'F3', 'F4', 'F5', 'F6', 'F7', 'F8', 'F9', 'F10', 'F11', 'F12']);
const SCR_STATE = {
  starting: 'Подключаюсь к компьютеру сотрудника…',
  wait: 'Ждём окно программы у сотрудника. Если долго ничего нет: у него закрыта программа Qoldau или выключен компьютер.',
  browser: 'Сотрудник открыл Qoldau в браузере, а не в программе Qoldau: из браузера экран не виден. Попросите его закрыть браузер и открыть ярлык «Qoldau» на рабочем столе.',
  old: 'У сотрудника старая программа Qoldau, в ней «Экрана» ещё нет. Она уже обновляется: окно у сотрудника закроется и через несколько секунд откроется само. Если через минуту экрана нет, попросите сотрудника закрыть Qoldau и открыть снова.',
  oldkiosk: 'Компьютер сотрудника заблокирован («только Qoldau»), а программа на нём старая и сама не обновится. Нужно один раз подойти к этому компьютеру: Ctrl+Alt+Del → «Выйти» → войдите в Windows своей учёткой (не «Сотрудник») → откройте Qoldau и войдите → нажмите «Обновить» и «Да». Дальше программа будет обновляться сама.',
  oldmanual: 'У сотрудника очень старая программа Qoldau: обновляться сама она не умеет. Обновите её один раз строкой установки (администратору: «Настройки» → «Как поставить программу сотруднику»). Дальше она будет обновляться сама.',
  on: 'Видно вживую',
};

// scrOpen: экран сотрудника uid. inMain — внутри страницы (пункт меню под учёткой сотрудника), иначе на весь экран;
// ctlOn — сразу с включённым «Управлять» (кнопка «Открыть и управлять» в списке компьютеров).
let SCR_V = null; // открытый сейчас показ
async function scrOpen(uid, name, inMain, ctlOn) {
  if (SCR_V) { SCR_V.quiet = SCR_V.id === uid; SCR_V.close(); }
  await api('POST', `/api/screen/${uid}/start`);
  const V = { id: uid, seq: 0, open: true, q: [], text: '', url: '', ac: new AbortController() };
  SCR_V = V;
  const on = { signal: V.ac.signal };
  const html = `<div class="scr-top"><b>${T('Экран')}: ${esc(name)}</b><span class="sub" id="scrSt">${T(SCR_STATE.starting)}</span>
      <label class="chk" title="${T('Нажимать и печатать на компьютере сотрудника')}"><input type="checkbox" id="scrCtl" ${ctlOn ? 'checked' : ''}> ${T('Управлять')}</label>
      ${inMain ? '' : `<button class="btn" id="scrClose">${T('Закрыть')}</button>`}</div>
    <div class="scr-box" id="scrBox" tabindex="0"><img id="scrImg" alt="" draggable="false" hidden><div class="scr-msg" id="scrMsg">${T(SCR_STATE.starting)}</div></div>
    <p class="sub scr-help">${T('Сотрудник видит вверху красную полосу, что вы смотрите его экран. Начало и конец показа записываются в «Журнал».')}
      ${T('Чтобы управлять: включите «Управлять», нажмите на экран и печатайте. Вставить свой текст: Ctrl+V.')}</p>`;
  let root;
  if (inMain) {
    $('#main').innerHTML = `<div class="scr-main">${html}</div>`;
    root = $('#main .scr-main');
  } else {
    root = document.createElement('div');
    root.className = 'scr-ov';
    root.innerHTML = html;
    document.body.appendChild(root);
  }
  const img = $('#scrImg', root), box = $('#scrBox', root), st = $('#scrSt', root), msg = $('#scrMsg', root), ctl = $('#scrCtl', root);
  const close = () => {
    if (!V.open) return;
    V.open = false;
    clearInterval(V.flushT);
    V.ac.abort(); // все обработчики мыши и клавиш этого показа
    if (V.url) URL.revokeObjectURL(V.url);
    if (!V.quiet) api('POST', `/api/screen/${uid}/stop`).catch(() => { });
    if (SCR_V === V) SCR_V = null;
    if (!inMain) root.remove();
  };
  V.close = close;
  const onEsc = e => { if (e.key === 'Escape' && !ctl.checked && !inMain) close(); };
  document.addEventListener('keydown', onEsc, { capture: true, signal: V.ac.signal });
  if (!inMain) $('#scrClose', root).onclick = close;

  // нажатия: копим и отправляем раз в 100 мс
  // набранный текст уходит раньше следующего нажатия: порядок как у директора
  const push = e => {
    if (!ctl.checked || !V.open) return;
    if (V.text) { V.q.push({ t: 'text', text: V.text }); V.text = ''; }
    V.q.push(e);
  };
  const flush = () => {
    if (V.text) { V.q.push({ t: 'text', text: V.text }); V.text = ''; }
    if (!V.q.length || !V.open) return;
    const events = V.q.splice(0, 100);
    api('POST', `/api/screen/${uid}/input`, { events }).catch(e => toast(e.message, true));
  };
  V.flushT = setInterval(flush, 100);
  const pos = e => { const r = img.getBoundingClientRect(); return { x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)) }; };
  ctl.onchange = () => { box.classList.toggle('ctl', ctl.checked); if (ctl.checked) box.focus(); };

  // мышь: щелчок, двойной щелчок, правая кнопка, перетаскивание, колесо
  let down = null, clickT = 0, wheel = 0, wheelT = 0;
  img.addEventListener('mousedown', e => { if (!ctl.checked || e.button !== 0) return; e.preventDefault(); box.focus(); down = { ...pos(e), cx: e.clientX, cy: e.clientY, drag: false, lastMove: 0 }; });
  window.addEventListener('mousemove', e => {
    if (!down) return;
    if (!down.drag && Math.hypot(e.clientX - down.cx, e.clientY - down.cy) > 6) { down.drag = true; push({ t: 'down', x: down.x, y: down.y }); }
    if (down.drag && Date.now() - down.lastMove > 60) { down.lastMove = Date.now(); push({ t: 'move', ...pos(e) }); }
  }, on);
  window.addEventListener('mouseup', e => {
    if (!down) return;
    const d = down; down = null;
    if (d.drag) { push({ t: 'up', ...pos(e) }); return; }
    // одиночный щелчок ждёт 250 мс: вдруг это двойной
    if (clickT) { clearTimeout(clickT); clickT = 0; push({ t: 'dbl', x: d.x, y: d.y }); return; }
    clickT = setTimeout(() => { clickT = 0; push({ t: 'click', x: d.x, y: d.y }); }, 250);
  }, on);
  img.addEventListener('contextmenu', e => { if (!ctl.checked) return; e.preventDefault(); push({ t: 'click', b: 2, ...pos(e) }); });
  img.addEventListener('wheel', e => {
    if (!ctl.checked) return;
    e.preventDefault();
    wheel += e.deltaY;
    const p = pos(e);
    if (!wheelT) wheelT = setTimeout(() => { const n = Math.round(wheel / 100) || Math.sign(wheel); wheel = 0; wheelT = 0; if (n) push({ t: 'wheel', d: n, ...p }); }, 120);
  }, { passive: false });

  // клавиатура: буквы — текстом (любая раскладка), особые клавиши и Ctrl+буква — клавишей
  box.addEventListener('keydown', e => {
    if (!ctl.checked) return;
    if (e.ctrlKey && e.code === 'KeyV') return; // вставка своего текста — через paste
    if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); V.text += e.key; return; }
    if (SCR_KEYS.has(e.key) || (e.ctrlKey && e.code && /^(Key[A-Z]|Digit\d)$/.test(e.code))) {
      e.preventDefault();
      if (V.text) { V.q.push({ t: 'text', text: V.text }); V.text = ''; }
      const key = SCR_KEYS.has(e.key) ? e.key : e.code.slice(-1).toLowerCase();
      push({ t: 'key', key, ctrl: e.ctrlKey, shift: e.shiftKey });
    }
  });
  box.addEventListener('paste', e => {
    if (!ctl.checked) return;
    e.preventDefault();
    const t = (e.clipboardData && e.clipboardData.getData('text')) || '';
    if (t) V.text += t.slice(0, 2000);
  });

  // снимки: каждый следующий сервер отдаёт, как только он пришёл от сотрудника
  const showState = (s, ver) => {
    const t = T(SCR_STATE[s] || SCR_STATE.starting) + (ver && /^old/.test(s) ? ' (' + T('версия') + ' ' + ver + ')' : '');
    st.textContent = t;
    msg.textContent = t;
    msg.hidden = s === 'on' || !img.hidden; // надпись по центру — только пока снимка ещё нет
  };
  while (V.open) {
    if (inMain && !root.isConnected) { close(); break; } // директор ушёл из раздела
    try {
      const res = await fetch(`/api/screen/${uid}/frame?after=${V.seq}`, { cache: 'no-store', credentials: 'same-origin' });
      if (!V.open) break;
      if (res.status === 410) { st.textContent = T('Показ закончен'); msg.hidden = false; msg.textContent = T('Показ закончен'); break; }
      const s = res.headers.get('X-State') || 'wait';
      if (res.status === 200) {
        const b = await res.blob();
        V.seq = +res.headers.get('X-Seq') || V.seq + 1;
        const u = URL.createObjectURL(b);
        img.src = u; img.hidden = false;
        if (V.url) URL.revokeObjectURL(V.url);
        V.url = u;
      } else if (!res.ok) {
        st.textContent = T('Нет связи с сервером'); await scrSleep(1500); continue;
      }
      showState(s, res.headers.get('X-Ver') || '');
    } catch (e) {
      if (!V.open) break;
      st.textContent = T('Нет связи с сервером');
      await scrSleep(1500);
    }
  }
}

// пункт меню «Экран сотрудника» под учёткой сотрудника: его экран внутри страницы
function viewScreenAs() {
  if (!S.me || !S.me.as_by) { S.view = 'feed'; render(); return; }
  scrOpen(S.me.id, S.me.name, true).catch(e => { $('#main').innerHTML = `<div class="banner bad">${esc(e.message)}</div>`; });
}
