'use strict';
// Qoldau Study. Интерфейс без сборщиков: обычный JS.

const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const money = n => (Math.round(n || 0)).toLocaleString('ru-RU').replace(/,/g, ' ') + '\u00a0₸'; // ₸ не отрывается от суммы на узком экране (планшет)
const pad = n => String(n).padStart(2, '0');
const LOGO = '/logo.png'; // логотип Qoldau Study (рисует tools/mklogo)
const fullRole = r => r === 'director' || r === 'admin'; // полный доступ: директор или администратор
const salesRole = r => r === 'sales' || r === 'rop'; // менеджер продаж или руководитель отдела продаж
const fd = s => { if (!s) return ''; const [y, m, d] = s.slice(0, 10).split('-'); return `${d}.${m}.${y}`; };
const ft = s => s ? s.slice(11, 16) : '';
const fdt = s => s ? `${fd(s)} ${ft(s)}` : '';
const hmin = m => { m = Math.max(0, Math.round(m || 0)); return m >= 60 ? `${Math.floor(m / 60)} ч ${pad(m % 60)} мин` : `${m} мин`; };
const thisMonth = () => { const d = new Date(); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}`; };
const today = () => { const d = new Date(); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };
const plural = (n, a, b, c) => { n = Math.abs(n) % 100; const n1 = n % 10; if (n > 10 && n < 20) return c; if (n1 > 1 && n1 < 5) return b; if (n1 === 1) return a; return c; };
const days = n => `${n} ${plural(n, 'день', 'дня', 'дней')}`;
const since = n => n > 0 ? days(n) : 'меньше дня';

const S = {
  meta: null, me: null, view: '', q: '', flt: 'all', open: null, card: null,
  month: thisMonth(), day: today(), status: null, returns: [], ownerFlt: '',
};

// ---------- сеть ----------
async function api(method, url, body) {
  const opt = { method, headers: { 'X-Qoldau': '1' }, credentials: 'same-origin' };
  if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
  let r;
  try { r = await fetch(url, opt); } catch (e) { throw new Error('Нет связи с сервером. Проверь сеть или что сервер включён.'); }
  let data = null;
  try { data = await r.json(); } catch (e) { }
  if (r.status === 401 && !url.startsWith('/api/login')) {
    // программа вышла сама (конец рабочего дня) — показываем почему на экране входа
    S.kickMsg = data && data.error && data.error !== 'Нужно войти заново' ? data.error : '';
    S.me = null; boot(); throw new Error('Нужно войти заново');
  }
  if (!r.ok) throw new Error((data && data.error) || 'Ошибка ' + r.status);
  return data;
}

// app — заявка в вуз, к которой приглашение или JW202 (apps.go); идёт до файла
function upload(sid, slot, file, onProgress, app) {
  return new Promise((res, rej) => {
    const fdata = new FormData();
    fdata.append('slot', slot);
    if (app) fdata.append('app', app);
    fdata.append('file', file);
    const x = new XMLHttpRequest();
    x.open('POST', `/api/students/${sid}/docs`);
    x.setRequestHeader('X-Qoldau', '1');
    x.upload.onprogress = e => e.lengthComputable && onProgress && onProgress(Math.round(e.loaded / e.total * 100));
    uploading++; // пока идёт загрузка, страница не перезагрузится ради новой версии
    x.onloadend = () => { uploading--; };
    x.onload = () => { let d = {}; try { d = JSON.parse(x.responseText); } catch (e) { } x.status < 300 ? res(d) : rej(new Error(d.error || 'Ошибка загрузки')); };
    x.onerror = () => rej(new Error('Нет связи с сервером'));
    x.send(fdata);
  });
}

let toastT;
function toast(msg, err) {
  let t = $('.toast');
  if (!t) { t = document.createElement('div'); document.body.appendChild(t); }
  t.className = 'toast' + (err ? ' err' : '');
  t.textContent = msg;
  clearTimeout(toastT);
  toastT = setTimeout(() => t.remove(), err ? 6000 : 3000);
}
// Ошибка в программе (например, кнопка не сработала): показываем её внизу красным, с файлом и строкой.
// Сотрудник или директор присылает снимок, и причину видно сразу. Не чаще раза в 5 секунд.
let pageErrAt = 0;
function pageError(msg, file, line) {
  msg = String(msg || '');
  if (!msg || /ResizeObserver loop|Script error\.?$/.test(msg) || Date.now() - pageErrAt < 5000) return;
  pageErrAt = Date.now();
  const where = file ? ` (${String(file).split('/').pop().split('?')[0]}${line ? ':' + line : ''})` : '';
  toast(T('Ошибка в программе') + ': ' + msg + where, true);
}
window.addEventListener('error', e => pageError(e.message, e.filename, e.lineno));
window.addEventListener('unhandledrejection', e => { const r = e.reason; if (r && r.name === 'AbortError') return; pageError(r && r.message || r); });
// run: обработчик кнопки или формы. Пока он работает, повторное нажатие ничего не делает
// (двойной щелчок не создаёт две выплаты, два расхода или две задачи). Повторная отправка формы
// всё равно отменяется, иначе браузер отправит её сам и перезагрузит страницу.
const noSubmit = e => {
  if (!e || typeof e.preventDefault !== 'function') return;
  const b = e.type === 'click' && e.target && e.target.closest ? e.target.closest('button, input[type=submit]') : null;
  if (e.type === 'submit' || (b && b.type === 'submit' && b.form)) e.preventDefault();
};
const run = fn => { let busy = false; return async (...a) => { if (busy) { noSubmit(a[0]); return; } busy = true; try { await fn(...a); } catch (e) { toast(e.message, true); } finally { busy = false; } }; };
// once: то же для форм входа, регистрации и первого запуска (ошибка показывается в самой форме)
const once = fn => { let busy = false; return async e => { e.preventDefault(); if (busy) return; busy = true; try { await fn(e); } finally { busy = false; } }; };

// ---------- оформление: день, ночь, защита глаз ----------
// Выбор хранится в браузере этого компьютера, у каждого сотрудника свой.
const THEMES = [['day', 'День'], ['night', 'Ночь'], ['eye', 'Защита глаз'], ['auto', 'Как в Windows']];
const THEME_ICON = {
  day: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>',
  night: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/></svg>',
  eye: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/></svg>',
  auto: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="9"/><path d="M12 3a9 9 0 0 1 0 18z" fill="currentColor"/></svg>',
};
function getTheme() {
  let t = 'auto';
  try { t = localStorage.getItem('qoldau-theme') || 'auto'; } catch (e) { }
  return THEME_ICON[t] ? t : 'auto';
}
function applyTheme(t) {
  if (t === 'auto') delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = t;
}
function themeButton() {
  const t = getTheme(), name = THEMES.find(x => x[0] === t)[1];
  return `<button class="btn ic" id="themeBtn" title="Оформление: ${name}" aria-label="Оформление: ${name}">${THEME_ICON[t]}</button>`;
}
function setTheme(t) {
  try { localStorage.setItem('qoldau-theme', t); } catch (e) { }
  applyTheme(t);
  const b = $('#themeBtn');
  if (b) { b.parentElement.innerHTML = themeButton(); bindThemeButton(); }
}
function bindThemeButton() {
  const b = $('#themeBtn');
  if (b) b.onclick = () => {
    const cur = getTheme();
    menu(b, [...THEMES.map(([k, t]) => [(k === cur ? '✓ ' : '') + t, () => setTheme(k)])]);
  };
}
applyTheme(getTheme());

// Пока в окне программы работает сотрудник, компьютер не уходит в спящий режим (app_windows.go qoldauAwake):
// нужно для ночных обновлений и чтобы «в сети» было правдой. В браузере и под учёткой директора — ничего.
let awakeOn = null;
function keepAwake(on) {
  on = !!on;
  if (awakeOn === on) return;
  awakeOn = on;
  try { if (typeof window.qoldauAwake === 'function') window.qoldauAwake(on); } catch (e) { }
}

// ---------- запуск ----------
async function boot() {
  const st = await api('GET', '/api/state').catch(e => ({ error: e.message }));
  if (st.error) { $('#app').innerHTML = `<div class="login"><form><div class="logo">Qoldau</div><p class="err">${esc(st.error)}</p></form></div>`; return; }
  // версию запоминаем один раз: это версия кода, который сейчас загружен в браузер
  if (!pageVersion) { pageVersion = st.version || ''; verCheckedAt = Date.now(); }
  // «Обновить у себя» (canary.go): эта страница — новая версия только у администратора, сотрудники в прежней
  S.canary = st.canary ? { ver: st.version, of: st.canary_of || '' } : null;
  if (st.setup) return renderSetup(st);
  if (!st.user) { const m = S.kickMsg; S.kickMsg = ''; return renderLogin(m); }
  if (st.user.must_change) return renderNewPass(st.user);
  S.meta = await api('GET', '/api/meta');
  S.me = S.meta.me;
  document.body.classList.toggle('emp', !fullRole(S.me.role));
  keepAwake(!fullRole(S.me.role) && !S.me.as_by); // сотрудник работает — компьютеру не давать заснуть
  // после обновления возвращаем сотрудника в тот же раздел (а ниже — в ту же карточку студента)
  if (afterUpdate && afterUpdate.uid && afterUpdate.uid !== S.me.id) afterUpdate = null; // вошёл другой сотрудник
  if (afterUpdate && !S.view && navItems().some(([k]) => k === afterUpdate.view)) S.view = afterUpdate.view;
  if (!S.view) S.view = 'feed'; // главный экран после входа — «Лента»
  if (!fullRole(S.me.role)) { await refreshStatus(); }
  if (fullRole(S.me.role)) S.badges.advances = S.meta.adv_pending || 0;
  S.badges.refunds = S.meta.refund_new || 0; // возвраты ждут юриста (refunds.go)
  webProfile(true);
  render();
  canaryBar();
  // окно старее сервера — сначала обновляется само окно: оно откроется заново и вернёт сюда же
  if (!checkHost('boot')) {
    if (afterUpdate) {
      const open = afterUpdate.open;
      afterUpdate = null;
      toast('Программа обновлена до версии ' + pageVersion);
      if (open) openStudent(open);
    }
    kioskOldCheck(); // заблокированный компьютер, а программа для сотрудника старая — предложить обновить её
  }
}

function renderLogin(msg) {
  S.me = null; webProfile(); keepAwake(false); // вышел — его WhatsApp и браузер закрываются, компьютер снова может спать
  document.body.classList.remove('webv');
  $('#app').innerHTML = `<div class="login"><form id="lf">
    <img class="login-logo" src="${LOGO}" alt="Qoldau Study">${typeof nyLogin === "function" ? nyLogin() : ""}<div class="sub" style="text-align:center">Вход в программу. С этого входа начинается рабочий день.</div>
    <label class="f">Логин<input type="text" name="login" autocomplete="username" autofocus required></label>
    <label class="f">Пароль<input type="password" name="password" autocomplete="current-password" required></label>
    <div class="${/закончил|Хорошего/.test(msg || '') ? 'okmsg' : 'err'}">${esc(msg || '')}</div>
    <button class="btn p">Войти</button>
    <span class="sub">Забыл пароль? Попроси директора задать новый.</span>
    <hr style="border:0;border-top:1px solid var(--line);width:100%"><button type="button" class="btn" id="toReg">Я новый сотрудник: подать заявку</button>
    ${window.qoldauKiosk ? '<button type="button" class="btn" id="pwrOff">Выключить компьютер</button>' : ''}</form></div>`;
  $('#toReg').onclick = renderRegister;
  if ($('#pwrOff')) $('#pwrOff').onclick = powerOff;
  $('#lf').onsubmit = once(async e => {
    const f = new FormData(e.target);
    try { await api('POST', '/api/login', { login: f.get('login'), password: f.get('password') }); tempPass = f.get('password'); S.view = ''; boot(); }
    catch (er) { const x = $('.err'); if (x) x.textContent = er.message; }
  });
}

// Первый вход по временному паролю от директора (учётки из Бугмашины): сотрудник сам ставит свой пароль.
let tempPass = ''; // что ввели при входе — чтобы не спрашивать временный пароль второй раз
function renderNewPass(u) {
  $('#app').innerHTML = `<div class="login"><form id="npf">
    <img class="login-logo" src="${LOGO}" alt="Qoldau Study">
    <div style="text-align:center"><b>Здравствуй, ${esc(u.name)}!</b><div class="sub">Ты вошёл по временному паролю от директора. Придумай свой пароль: дальше входи только с ним.</div></div>
    ${tempPass ? '' : '<label class="f">Временный пароль<input type="password" name="o" required></label>'}
    <label class="f">Новый пароль (не короче 8 символов)<input type="password" name="n" required minlength="8" autocomplete="new-password" autofocus></label>
    <label class="f">Новый пароль ещё раз<input type="password" name="n2" required autocomplete="new-password"></label>
    <div class="err"></div>
    <button class="btn p">Сохранить и войти</button>
    <button type="button" class="btn" id="npOut">Выйти</button></form></div>`;
  $('#npOut').onclick = async () => { await api('POST', '/api/logout').catch(() => { }); tempPass = ''; boot(); };
  $('#npf').onsubmit = once(async e => {
    const f = new FormData(e.target);
    try {
      if (f.get('n') !== f.get('n2')) throw new Error('Пароли не совпадают');
      await api('POST', '/api/password', { old: tempPass || f.get('o'), new: f.get('n') });
      tempPass = ''; toast('Пароль сохранён. Дальше входи с ним'); boot();
    } catch (er) { const x = $('.err'); if (x) x.textContent = er.message; }
  });
}

function renderRegister() {
  $('#app').innerHTML = `<div class="login"><form id="rf">
    <div class="logo">Заявка на учётку</div>
    <p class="sub">Заполни заявку: ФИО и логин. Должность, зарплату и пароль для входа назначит администратор: он скажет тебе пароль, когда одобрит заявку.</p>
    <label class="f">Фамилия, имя и отчество полностью, как в удостоверении<input type="text" name="name" required autofocus placeholder="Например: Серікова Айгерім Нұрланқызы"></label>
    <label class="f">Логин (латинские буквы и цифры, например aigerim)<input type="text" name="login" required autocomplete="username"></label>
    <div class="err"></div><button class="btn p">Отправить заявку</button><button type="button" class="btn" id="toLogin">Назад ко входу</button></form></div>`;
  $('#toLogin').onclick = () => renderLogin();
  $('#rf').onsubmit = once(async e => {
    const f = new FormData(e.target);
    try {
      await api('POST', '/api/register', { name: f.get('name'), login: f.get('login') });
      $('#app').innerHTML = `<div class="login"><form><div class="logo">Заявка отправлена</div><p>Заявка ушла администратору. Он назначит тебе должность и зарплату, а когда одобрит заявку, скажет тебе пароль. Логин для входа: <b>${esc(String(f.get('login')).trim().toLowerCase())}</b>.</p><button type="button" class="btn p" id="toLogin">Ко входу</button></form></div>`;
      $('#toLogin').onclick = () => renderLogin();
    } catch (er) { const x = $('.err'); if (x) x.textContent = er.message; }
  });
}

function renderSetup(st) {
  $('#app').innerHTML = `<div class="login"><form id="sf">
    <div class="logo">Первый запуск</div>
    <p class="sub">Задай логин и пароль директора. Запиши их и храни в надёжном месте.</p>
    <label class="f">Имя директора<input type="text" name="name" placeholder="Например: Ерлан Серикович"></label>
    <label class="f">Логин директора (латинские буквы и цифры)<input type="text" name="login" required minlength="3" maxlength="30" autocomplete="username" value="${esc((st && st.director_login) || 'director')}"></label>
    <label class="f">Пароль (не короче 8 символов)<input type="password" name="p1" required minlength="8"></label>
    <label class="f">Пароль ещё раз<input type="password" name="p2" required minlength="8"></label>
    <div class="err"></div><button class="btn p">Сохранить и войти</button></form></div>`;
  $('#sf').onsubmit = once(async e => {
    const f = new FormData(e.target);
    if (f.get('p1') !== f.get('p2')) { $('.err').textContent = 'Пароли не совпадают'; return; }
    try { await api('POST', '/api/setup', { name: f.get('name'), login: f.get('login'), password: f.get('p1') }); boot(); }
    catch (er) { const x = $('.err'); if (x) x.textContent = er.message; }
  });
}

// ---------- каркас ----------
function navItems() {
  const n = navItems0();
  if (S.me.see_all && !fullRole(S.me.role) && !n.some(x => x[0] === 'all')) n.splice(n.findIndex(x => x[0] === 'mine') + 1 || 1, 0, ['all', 'Все студенты']);
  return n;
}
function navItems0() {
  const r = S.me.role;
  // WhatsApp и браузер есть только в программе для Windows. Директору под учёткой сотрудника вместо них —
  // «Экран сотрудника»: его WhatsApp и всё остальное живут на его компьютере, там их и видно (web/screen.js)
  const web = S.me.as_by ? [['screen', 'Экран сотрудника']] : hasWeb() ? Object.entries(WEBV) : [];
  // «Контроль учителей» (директор включил галочку): раздел «Обучение» целиком, только смотреть
  const tw = !fullRole(r) && S.me.teach_watch ? [['teaching', 'Обучение']] : [];
  // «Лента» — главный экран у всех, первым пунктом. «Моё время» открывается нажатием на полоску статуса вверху.
  if (fullRole(r)) return [['feed', 'Новости'], ['summary', 'Отчёты'], ['all', 'Студенты'], ['refunds', 'Возвраты'], ['tasks', 'Задачи'], ['messages', 'Сообщения'], ['doclib', 'Документы'], ['disk', 'Диск'], ['sales', 'Продажи'], ...(S.meta.crm ? [['crm', 'CRM']] : []), ['contracts', 'Договоры'], ['salesplan', 'План продаж'], ['admissions', 'Поступление'], ['teaching', 'Обучение'], ['expenses', 'Бухгалтерия'], ...web, ['time', 'Рабочее время'], ['pay', 'Зарплата и премии'], ['spay', 'Зарплата продаж'], ['advances', 'Аванс'], ['groups', 'Группы вылета'], ['archive', 'Архив'], ['partners', 'Вузы-партнёры'], ['users', 'Сотрудники'], ['audit', 'Журнал'], ['sitelog', 'Журнал сайтов'], ['settings', 'Настройки']];
  // учитель языковой школы: свои ученики (раздел «Обучение», web/teaching.js), задачи и сообщения, зарплата и аванс
  if (r === 'teacher') return [['feed', 'Новости'], ['teaching', 'Мои ученики'], ['tasks', 'Задачи'], ['messages', 'Сообщения'], ...web, ['advance', 'Аванс']];
  // менеджер продаж: только свои сделки и зарплата (web/salespay.js), задачи и сообщения, аванс
  if (r === 'sales' || r === 'rop') return [['feed', 'Новости'], ...tw, ...(r === 'rop' ? [['salesteam', 'Отдел продаж']] : []), ['mysales', 'Мои продажи'], ['myclients', 'Мои клиенты'], ...(S.meta.crm ? [['crm', 'CRM']] : []), ['partners', 'Вузы'], ['tasks', 'Задачи'], ['messages', 'Сообщения'], ...web, ['advance', 'Аванс']];
  // юрист: возвраты (отказы) и все студенты — только смотреть (refunds.go), задачи и сообщения, зарплата и аванс
  if (r === 'lawyer') return [['feed', 'Новости'], ['refunds', 'Возвраты'], ['all', 'Студенты'], ...tw, ['tasks', 'Задачи'], ['messages', 'Сообщения'], ...web, ['advance', 'Аванс']];
  // маркетолог: лента, задачи и сообщения, своя зарплата и аванс; студентов и деньги клиентов не видит
  if (r === 'marketing') return [['feed', 'Новости'], ...tw, ['tasks', 'Задачи'], ['messages', 'Сообщения'], ...web, ['advance', 'Аванс']];
  const n = [['feed', 'Новости'], ['mine', 'Мои студенты']];
  if (r === 'docs') n.push(['collected', 'Собранные']);
  n.push(...tw);
  n.push(['tasks', 'Задачи'], ['messages', 'Сообщения']); // tasks.js
  n.push(['doclib', 'Документы']);
  n.push(['disk', 'Диск']);
  n.push(...web);
  if (r === 'travel' || r === 'visa') n.push(['groups', 'Группы вылета']); // билеты и вылет ведёт визовый отдел («Виза и вылет»)
  n.push(['stats', 'Мои показатели'], ['advance', 'Аванс']);
  return n;
}

// ---------- меню директора и админа: пункты по группам, внутри некоторых пунктов вкладки ----------
// navItems() — все разделы (по ним проверяются права и подписи); слева у директора их меньше:
// бывшие отдельные пункты стали вкладками над разделом (#gtabs). Третий элемент вкладки — режим «Продаж».
const NAV_TABS = {
  all: [['all', 'Студенты'], ['admissions', 'Поступление'], ['groups', 'Группы вылета'], ['archive', 'Архив'], ['refunds', 'Возвраты']],
  // «Договоры» — отдельным пунктом слева (Iliyar, 2026-12-18): раньше были вкладкой здесь
  sales: [['sales', 'Все сделки', 'deals'], ['sales', 'Кто должен заплатить', 'due'], ['salesplan', 'План продаж'], ['sales', 'Ошибки в сделках', 'control']],
  pay: [['pay', 'Зарплата'], ['payexec', 'Отдел исполнения'], ['spay', 'Продажники'], ['advances', 'Аванс']],
  users: [['users', 'Список'], ['time', 'Рабочее время'], ['audit', 'Журнал'], ['sitelog', 'Журнал сайтов']],
  settings: [['settings', 'Настройки'], ['partners', 'Вузы-партнёры']],
};
const grouped = () => !!S.me && fullRole(S.me.role);
const salesF = () => S.sales || (S.sales = { mode: 'main', month: thisMonth(), q: '', status: '', commission: '', manager: '', link: '' });
const SALES_DEAL_MODES = ['main', 'archive', 'refunds', 'all'];
const salesTab = () => { const m = salesF().mode; return m === 'due' || m === 'control' ? m : 'deals'; };
function navMenu() {
  const items = navItems();
  if (!grouped()) return [['', items]];
  const label = { all: 'Студенты', pay: 'Зарплата', users: 'Сотрудники' };
  const pick = keys => keys.filter(k => items.some(([x]) => x === k)).map(k => [k, label[k] || items.find(([x]) => x === k)[1]]);
  return [
    ['Каждый день', pick(['feed', 'summary', 'tasks', 'messages'])],
    ['Клиенты', pick(['all', 'sales', 'contracts', 'crm', 'teaching', 'doclib', 'disk'])],
    ['Деньги', pick(['pay', 'expenses'])],
    ['Программы', items.filter(([k]) => WEBV[k])],
    ['Управление', pick(['users', 'settings'])],
  ].filter(([, l]) => l.length);
}
// navGroupOf: пункт меню, под которым лежит раздел (Поступление → Студенты)
function navGroupOf(v) {
  if (!grouped()) return v;
  for (const [g, tabs] of Object.entries(NAV_TABS)) if (tabs.some(t => t[0] === v)) return g;
  return v;
}
const tabOn = ([v, , sub]) => S.view === v && (!sub || salesTab() === sub);
const tabBadge = ([v, , sub]) => sub ? (sub === 'due' ? S.badges.sales || 0 : 0) : (S.badges[v] || 0);
function goTab([v, , sub]) {
  if (sub) { const F = salesF(); F.mode = sub === 'deals' ? (SALES_DEAL_MODES.includes(F.mode) ? F.mode : 'main') : sub; F.status = ''; }
  S.view = v; S.flt = 'all'; S.q = ''; render();
}
function navTitle() {
  const g = navGroupOf(S.view), tabs = grouped() && NAV_TABS[g];
  if (tabs) {
    const t = tabs.find(tabOn), gl = (navMenu().flatMap(([, l]) => l).find(([k]) => k === g) || [])[1] || '';
    return t ? (gl && gl !== t[1] ? gl + ' · ' + t[1] : t[1]) : gl;
  }
  return (navItems().find(([k]) => k === S.view) || [])[1] || (S.view === 'mytime' ? 'Моё время' : '');
}
// вкладки над разделом: Студенты · Поступление · Группы вылета · Архив и т. п.
function drawTabs() {
  const el = $('#gtabs'); if (!el) return;
  // у «Зарплаты» вкладок над разделом нет (Iliyar, 2026-12-18): один список, авансы и подробные таблицы — кнопками в нём
  if (grouped() && navGroupOf(S.view) === 'pay' && S.view !== 'pay') {
    el.hidden = false; // авансы, подробные таблицы: одна кнопка обратно в «Зарплату»
    el.innerHTML = '<div class="row" style="padding:10px 0"><button class="btn" id="gtBack">← Назад в «Зарплату»</button></div>';
    $('#gtBack', el).onclick = () => { S.view = 'pay'; render(); };
    return;
  }
  const tabs = grouped() && navGroupOf(S.view) !== 'pay' && NAV_TABS[navGroupOf(S.view)];
  el.hidden = !tabs;
  if (!tabs) { el.innerHTML = ''; return; }
  el.innerHTML = `<div class="tabs" role="tablist">${tabs.map((t, i) => { const n = tabBadge(t); return `<button data-gt="${i}" role="tab" aria-selected="${tabOn(t)}" class="${tabOn(t) ? 'on' : ''}">${esc(t[1])}${n ? ` <span class="cnt">${n}</span>` : ''}</button>`; }).join('')}</div>`;
  $$('[data-gt]', el).forEach(b => b.onclick = () => goTab(tabs[+b.dataset.gt]));
}

// значки меню слева (рисуются линией, цвет берут от текста)
const NAV_ICON = {
  screen: 'M3 4h18v12H3zM8 20h8M12 16v4',
  summary: 'M3 10l9-7 9 7v10a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z',
  all: 'M4 4h4v16H4zM10 4h4v10h-4zM16 4h4v13h-4z', mine: 'M4 4h4v16H4zM10 4h4v10h-4zM16 4h4v13h-4z',
  collected: 'M9 11l3 3 8-8M20 12v7a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h9',
  doclib: 'M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9zM14 3v6h6M8 13h8M8 17h5',
  disk: 'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
  time: 'M12 7v5l3 3M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z', mytime: 'M12 7v5l3 3M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z',
  pay: 'M12 2v20M17 6H9.5a3.5 3.5 0 0 0 0 7h5a3.5 3.5 0 0 1 0 7H6', mypay: 'M12 2v20M17 6H9.5a3.5 3.5 0 0 0 0 7h5a3.5 3.5 0 0 1 0 7H6',
  advance: 'M3 7h18v10H3zM12 14a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM6 10v.01M18 14v.01', advances: 'M3 7h18v10H3zM12 14a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM6 10v.01M18 14v.01',
  sales: 'M6 2h12v20l-3-2-3 2-3-2-3 2zM9 7h6M9 11h6M9 15h4',  expenses: 'M3 6h18v12H3zM3 10h18M7 15h3',
  admissions: 'M2 9l10-5 10 5-10 5zM6 11v5c3 2 9 2 12 0v-5',
  teaching: 'M4 19.5A2.5 2.5 0 0 1 6.5 17H20V3H6.5A2.5 2.5 0 0 0 4 5.5zM4 19.5A2.5 2.5 0 0 0 6.5 22H20v-5M8 7h8M8 11h6',
  groups: 'M22 2L11 13M22 2l-7 20-4-9-9-4z',
  archive: 'M3 4h18v4H3zM5 8v12h14V8M10 12h4',
  refunds: 'M9 14 4 9l5-5M4 9h10.5a5.5 5.5 0 0 1 0 11H11', // стрелка назад: отказ и возврат денег
  partners: 'M2 9l10-5 10 5-10 5zM6 11v5c3 2 9 2 12 0v-5',
  users: 'M16 20v-1a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v1M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM22 20v-1a4 4 0 0 0-3-3.9M16 3.1a4 4 0 0 1 0 7.8',
  audit: 'M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01',
  settings: 'M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6',
  stats: 'M3 3v18h18M7 15l4-4 3 3 5-6',
  tasks: 'M3 5l2 2 4-4M3 12l2 2 4-4M3 19l2 2 4-4M13 6h8M13 13h8M13 20h8',
  messages: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2zM8 9h8M8 13h5',
  feed: 'M4 11a9 9 0 0 1 9 9M4 4a16 16 0 0 1 16 16M5 19h.01',
  wa: 'M21 11.5a8.4 8.4 0 0 1-12.4 7.4L3 21l2.1-5.5A8.5 8.5 0 1 1 21 11.5z',
  wx: 'M9.5 4C5.4 4 2 6.8 2 10.2c0 1.9 1.1 3.6 2.8 4.8L4.2 17.5l2.9-1.5c.8.2 1.6.3 2.4.3M15.8 9.5c3.4 0 6.2 2.3 6.2 5.2 0 1.6-.9 3-2.2 4l.5 2-2.4-1.2c-.7.2-1.4.3-2.1.3-3.4 0-6.2-2.3-6.2-5.1s2.8-5.2 6.2-5.2zM7 8.8h.01M11.5 8.8h.01M13.8 13.8h.01M17.8 13.8h.01',
  gpt: 'M12 3l1.8 4.9L19 9.7l-5.2 1.8L12 16.4l-1.8-4.9L5 9.7l5.2-1.8zM19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8z',
  web: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM3 12h18M12 3c2.5 2.6 3.6 5.6 3.6 9s-1.1 6.4-3.6 9c-2.5-2.6-3.6-5.6-3.6-9s1.1-6.4 3.6-9z',
};
// значки интерфейса (линии, как в меню слева) — вместо эмодзи
const IC = {
  clip: 'M21.4 11.1l-9.2 9.2a6 6 0 0 1-8.5-8.5l9.2-9.2a4 4 0 0 1 5.7 5.7l-9.2 9.2a2 2 0 0 1-2.8-2.8l8.5-8.5',
  mic: 'M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3zM19 10v2a7 7 0 0 1-14 0v-2M12 19v3',
  image: 'M3 5h18v14H3zM8.5 10.5a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3zM21 15l-5-5L5 19',
  clock: 'M12 7v5l3 3M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z',
  comment: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z',
  share: 'M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8M16 6l-4-4-4 4M12 2v13',
  like: 'M7 10v12M15 5.9L14 10h5.8a2 2 0 0 1 1.9 2.6l-2.3 7A2 2 0 0 1 17.5 21H4a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2h2.8a2 2 0 0 0 1.8-1.1L12 2a3.1 3.1 0 0 1 3 3.9z',
  dislike: 'M17 14V2M9 18.1L10 14H4.2a2 2 0 0 1-1.9-2.6l2.3-7A2 2 0 0 1 6.5 3H20a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-2.8a2 2 0 0 0-1.8 1.1L12 22a3.1 3.1 0 0 1-3-3.9z',
  smile: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM8 14s1.5 2 4 2 4-2 4-2M9 9h.01M15 9h.01',
  pin: 'M12 17v5M9 3h6M10 3v6.5L7 13v2h10v-2l-3-3.5V3',
  bell: 'M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9M10.3 21a1.9 1.9 0 0 0 3.4 0',
  belloff: 'M13.7 21a2 2 0 0 1-3.4 0M18.6 13A17.9 17.9 0 0 1 18 8M6.3 6.3A5.9 5.9 0 0 0 6 8c0 7-3 9-3 9h14M18 8a6 6 0 0 0-9.3-5M2 2l20 20',
  alert: 'M12 9v4M12 17h.01M10.3 3.9L1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z',
  eye: 'M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z',
  bug: 'M9 7.1V6a3 3 0 1 1 6 0v1.1M12 20c-3.3 0-6-2.7-6-6v-3a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v3c0 3.3-2.7 6-6 6zM12 20v-9M6.5 13H3M21 13h-3.5M6 9.5L3.5 8M18 9.5L20.5 8M6 17l-3 1.5M18 17l3 1.5',
  video: 'M22 7l-6 5 6 5zM2 6h14v12H2z',
  file: 'M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9zM14 3v6h6',
  edit: 'M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z',
};
const ic = (n, cls = '') => `<svg class="i ${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${IC[n] || ''}"/></svg>`;
// имя для приветствия: «Серікова Айгерім Нұрланқызы» → «Айгерім», «Мадина Учитель» → «Мадина»
function firstName(n) {
  const w = String(n || '').trim().split(/\s+/).filter(Boolean);
  if (!w.length || w.length === 1 && S.meta && Object.values(S.meta.roles || {}).includes(w[0])) return '';
  if (w.length >= 3) return w[1];
  const sur = /(ов|ова|ев|ева|ёв|ёва|ин|ина|ын|ына|ский|ская|енко|ұлы|улы|қызы|кызы)$/i;
  return w.length === 2 && sur.test(w[0]) && !sur.test(w[1]) ? w[1] : w[0];
}
function hello() {
  const h = new Date().getHours(), n = firstName(S.me && S.me.name);
  return T(h >= 5 && h < 12 ? 'Доброе утро' : h >= 12 && h < 18 ? 'Добрый день' : h >= 18 && h < 23 ? 'Добрый вечер' : 'Доброй ночи') + (n ? ', ' + n : '');
}
const todayLong = () => longDate(new Date());
// цветные аватарки: у каждого человека свой цвет (по буквам), во всех разделах одинаковый
const AVA_HUES = [217, 262, 330, 14, 152, 188, 38, 292, 352, 199, 100, 245];
// фото сотрудника из «Моего профиля» (profile.go); адрес меняется вместе с фото
const photoOf = id => { const u = id && S.meta && (S.meta.users || []).find(x => x.id === +id); return u && u.photo ? `/api/users/${u.id}/photo?v=${u.photo}` : ''; };
function paintAvatars(root) {
  const els = root.matches && root.matches('.av,.ava,.fe-ava') ? [root] : [];
  els.push(...root.querySelectorAll('.av,.ava,.fe-ava'));
  for (const el of els) {
    const ph = photoOf(el.dataset.uid || el.dataset.prof); // аватарка с data-uid (или профиль в Ленте) — фото вместо букв
    if (ph) { if (el.dataset.ph !== ph) { el.dataset.ph = ph; el.classList.remove('hue'); el.classList.add('pic'); el.style.backgroundImage = `url("${ph}")`; } continue; }
    if (el.dataset.h || el.classList.contains('ev') || el.querySelector('svg,img')) continue;
    const s = (el.dataset.name || el.textContent || '').trim(); if (!s) continue;
    let h = 7; for (const ch of s) h = (h * 31 + ch.codePointAt(0)) >>> 0;
    el.dataset.h = 1; el.classList.add('hue'); el.style.setProperty('--ah', AVA_HUES[h % AVA_HUES.length]);
  }
}
// «Посмотреть фото» (Iliyar, 2026-12-18): нажал на любое фото — сотрудника (аватарки в карточках, списках, Ленте,
// сообщениях, «Мой профиль») или студента (фото 3×4 в списке «Студенты») — выходит меню «Посмотреть фото», фото
// открывается крупно. Если нажатие на это место раньше что-то открывало (профиль, ветку, строку) — в меню есть «Открыть».
let photoPass = false; // «Открыть» повторяет нажатие уже без меню
function photoView(url, title) {
  modal(`<div style="text-align:center"><img src="${esc(url)}" alt="${esc(title ? 'Фото: ' + title : 'Фото')}" style="width:min(360px,86vw);height:auto;max-height:72vh;object-fit:contain;border-radius:12px;display:block;margin:0 auto">
    ${title ? `<p style="margin:10px 0 0"><b>${esc(title)}</b></p>` : ''}<div class="row" style="justify-content:center;margin-top:12px"><button class="btn" data-close>Закрыть</button></div></div>`);
}
document.addEventListener('click', e => {
  if (photoPass || !S.me) return;
  const a = e.target.closest('.av.pic, .ava.pic, .fe-ava.pic, .prof-ava.pic, .srow-av');
  if (!a || a.closest('#meBtn, .top, .menu')) return;
  let url = '', title = '';
  if (a.classList.contains('srow-av')) { // студент: фото 3×4 целиком, крупнее (stphoto.go size=big)
    const img = a.querySelector('img'), row = a.closest('.srow[data-sid]');
    if (!img || !row) return;
    url = `/api/students/${row.dataset.sid}/photo?size=big&v=${encodeURIComponent((img.src.split('v=')[1] || ''))}`;
    title = ($('.srow-main b', row) || {}).textContent || '';
  } else {
    url = a.dataset.ph || photoOf(a.dataset.uid || a.dataset.prof);
    const u = (S.meta.users || []).find(x => x.id === +(a.dataset.uid || a.dataset.prof));
    title = u ? (u.name || u.label || '') : '';
  }
  if (!url) return;
  e.preventDefault(); e.stopPropagation();
  const items = [['Посмотреть фото', () => photoView(url, title)]];
  if (a.matches('[data-prof], [data-open], [role=button], button, a') || a.closest('button, a, .click, [data-prof], [data-open], [data-exp], [role=button], [data-pk], .urow, .card, .ms-it, .tkr'))
    items.push(['Открыть', () => { photoPass = true; try { a.click(); } finally { photoPass = false; } }]);
  menu(a, items, { at: { x: e.clientX, y: e.clientY + 6 }, cls: 'phmenu' });
}, true);

// крупные цифры (суммы в плитках и «Сводке») сами уменьшаются, если не влезают в рамку: 65 000 000 ₸ на планшете и телефоне тоже
const FIT_SEL = '.tile b, .rp-big';
function fitNums(root) {
  const els = root.matches && root.matches(FIT_SEL) ? [root] : [];
  els.push(...(root.querySelectorAll ? root : document).querySelectorAll(FIT_SEL));
  for (const el of els) {
    if (el.dataset.fs0 == null) el.dataset.fs0 = el.style.fontSize || '';
    el.style.fontSize = el.dataset.fs0;
    if (!el.clientWidth) continue; // ещё не видно (скрытая вкладка, окно не открыто)
    let fs = parseFloat(getComputedStyle(el).fontSize), n = 0;
    while (el.scrollWidth > el.clientWidth + 1 && fs > 12 && n++ < 30) { fs -= 1; el.style.fontSize = fs + 'px'; }
  }
}
let fitQ = null;
const fitSoon = root => { if (fitQ) { fitQ.add(root); return; } fitQ = new Set([root]); requestAnimationFrame(() => { const q = fitQ; fitQ = null; for (const r of q) if (r.isConnected) fitNums(r); }); };
// ---------- суммы в тенге: пробелы между разрядами прямо в поле, пока печатаешь (100000 → 100 000) ----------
// Поле суммы (подпись с «₸» или «Сумма», name="amount") становится текстовым с цифровой клавиатурой.
// Для кода программы ничего не меняется: .value и FormData отдают число без пробелов.
const VAL = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
function isMoneyInput(el) {
  if (el.tagName !== 'INPUT' || el.type !== 'number' || el.dataset.mon || el.dataset.money === '0' || /\./.test(el.step || '')) return false;
  const lab = el.closest('label'), t = (lab ? lab.textContent : '') + ' ' + (el.placeholder || '') + ' ' + (el.title || '');
  return !/%/.test(t) && (/₸|сумм/i.test(t) || el.name === 'amount');
}
const moneyRaw = (s, neg) => { let t = String(s ?? '').replace(/[^\d-]/g, ''); const m = neg && t.startsWith('-'); t = t.replace(/-/g, '').replace(/^0+(?=\d)/, ''); return (m ? '-' : '') + t; };
const moneyFmt = (s, neg) => { const r = moneyRaw(s, neg); return r.replace(/\B(?=(\d{3})+(?!\d))/g, ' '); };
function moneyInput(el) {
  const neg = el.min === '' || +el.min < 0, v = VAL.get.call(el);
  el.dataset.mon = '1'; el.type = 'text'; el.inputMode = 'numeric'; el.autocomplete = 'off'; el.spellcheck = false;
  Object.defineProperty(el, 'value', { configurable: true, get() { return moneyRaw(VAL.get.call(this), neg); }, set(x) { VAL.set.call(this, moneyFmt(x, neg)); } });
  VAL.set.call(el, moneyFmt(v, neg));
  const tidy = () => { // курсор остаётся после той же цифры
    const s = VAL.get.call(el), pos = el.selectionStart == null ? s.length : el.selectionStart;
    const before = s.slice(0, pos).replace(/[^\d-]/g, '').length, f = moneyFmt(s, neg);
    if (f === s) return;
    VAL.set.call(el, f);
    let i = 0;
    for (let n = 0; i < f.length && n < before; i++) if (/[\d-]/.test(f[i])) n++;
    if (document.activeElement === el) el.setSelectionRange(i, i);
  };
  el.addEventListener('input', tidy);
  el.addEventListener('blur', tidy);
}
function moneyInputs(root) {
  if (isMoneyInput(root)) moneyInput(root);
  if (root.querySelectorAll) root.querySelectorAll('input[type=number]').forEach(el => { if (isMoneyInput(el)) moneyInput(el); });
}
// FormData(форма) берёт текст поля как есть — подменяем на число без пробелов
{
  const NativeFD = window.FormData;
  window.FormData = class extends NativeFD {
    constructor(form, ...rest) {
      super(form, ...rest);
      if (!(form instanceof HTMLFormElement)) return;
      const names = new Set([...form.querySelectorAll('input[data-mon]')].filter(i => i.name && !i.disabled).map(i => i.name));
      for (const n of names) {
        const vals = this.getAll(n), els = [...form.elements].filter(e => e.name === n && !e.disabled && ((e.type !== 'checkbox' && e.type !== 'radio') || e.checked));
        if (vals.length !== els.length) continue;
        this.delete(n);
        els.forEach((e, i) => this.append(n, e.dataset && e.dataset.mon ? e.value : vals[i]));
      }
    }
  };
}
new MutationObserver(ms => { for (const m of ms) for (const n of m.addedNodes) if (n.nodeType === 1) { paintAvatars(n); moneyInputs(n); if (n.matches(FIT_SEL) || n.querySelector(FIT_SEL)) fitSoon(n); } }).observe(document.documentElement, { childList: true, subtree: true });
// Ctrl+V с фото (скопированным снимком экрана или картинкой): кладём его в ближайшую кнопку «Фото / файл»
// того же блока — Лента, Сообщения, чеки, фото вузов и т. д. Если рядом несколько мест загрузки
// (документы студента), не угадываем, а просим нажать нужное.
const acceptOK = (inp, f) => {
  const acc = (inp.accept || '').split(',').map(s => s.trim().toLowerCase()).filter(Boolean);
  if (!acc.length) return true;
  const ext = '.' + (f.name.split('.').pop() || '').toLowerCase(), mt = (f.type || '').toLowerCase();
  return acc.some(a => a === ext || a === mt || (a.endsWith('/*') && mt.startsWith(a.slice(0, -1))) || (a === '.jpg' && mt === 'image/jpeg'));
};
document.addEventListener('paste', e => {
  const files = [...((e.clipboardData && e.clipboardData.files) || [])];
  if (!files.length) return;
  const n = new Date(), p2 = x => String(x).padStart(2, '0');
  const stamp = `${n.getFullYear()}${p2(n.getMonth() + 1)}${p2(n.getDate())}-${p2(n.getHours())}${p2(n.getMinutes())}${p2(n.getSeconds())}`;
  const fs = files.map((f, i) => /^image\.\w+$/i.test(f.name) || !f.name ? new File([f], `фото-${stamp}${i ? '-' + i : ''}.${(f.type.split('/')[1] || 'png').replace('jpeg', 'jpg')}`, { type: f.type }) : f);
  const stop = '.modal,.panel,.fe-post,form,#main';
  let box = e.target instanceof Element ? e.target : null;
  if (!box || box === document.body) box = document.querySelector('.modal') || document.getElementById('main');
  for (; box && box !== document.documentElement; box = box.parentElement) {
    const ins = [...box.querySelectorAll('input[type=file]')].filter(i => !i.disabled && fs.every(f => acceptOK(i, f)));
    if (ins.length > 1) { e.preventDefault(); toast('Куда вставить фото? Нажми на нужное поле загрузки и выбери файл', true); return; }
    if (ins.length === 1) {
      e.preventDefault();
      const dt = new DataTransfer(); (ins[0].multiple ? fs : fs.slice(0, 1)).forEach(f => dt.items.add(f));
      ins[0].files = dt.files; ins[0].dispatchEvent(new Event('change', { bubbles: true }));
      return;
    }
    if (box.matches(stop)) return; // дальше этого блока не ищем: фото не уйдёт в чужое место
  }
});
let fitT = 0;
addEventListener('resize', () => { clearTimeout(fitT); fitT = setTimeout(() => fitNums(document), 150); });
const navIcon = k => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${NAV_ICON[k] || ''}"/></svg>`;
// красные счётчики в меню: разделы сами обновляют своё число, когда загружают данные
S.badges = {};
function navCount(k) {
  const tabs = grouped() && NAV_TABS[k]; // у пункта с вкладками — сумма их счётчиков
  return k === 'mine' ? S.returns.filter(x => x.incoming).length + (S.badges.mine || 0) : tabs ? tabs.reduce((a, t) => a + tabBadge(t), 0) : (S.badges[k] || 0);
}
function navBadge(k) {
  const n = navCount(k);
  return n ? `<span class="cnt">${n}</span>` : '';
}
function drawNav() {
  const nav = $('#nav'); if (!nav) return;
  const cur = navGroupOf(S.view);
  // группы меню — ветки (Iliyar, 2026-12-18): нажал на «Каждый день», «Клиенты»… — пункты раскрылись, ещё раз — свернулись.
  // Выбор запоминается на этом компьютере; пока группу не трогали, раскрыта та, где открытый раздел. Свёрнута — её числа на названии
  let open = {}; try { open = JSON.parse(localStorage.getItem('qoldau-nav-open') || '{}'); } catch (e) { }
  const item = ([k, t]) => `<button data-nav="${k}" class="${cur === k ? 'on' : ''}"><span class="nl">${navIcon(k)}<span>${t}</span></span>${navBadge(k)}</button>`;
  nav.innerHTML = navMenu().map(([h, list]) => {
    if (!h) return list.map(item).join('');
    const here = list.some(([k]) => k === cur), shown = h in open ? open[h] : here, n = list.reduce((a, [k]) => a + navCount(k), 0);
    return `<button class="nhead ngh${shown ? ' open' : ''}" data-ng="${esc(h)}" aria-expanded="${shown}"><span>${esc(h)}</span><span class="row" style="gap:6px">${!shown && n ? `<span class="cnt">${n}</span>` : ''}<span class="ngh-chev" aria-hidden="true">›</span></span></button>
      <div class="ngrp"${shown ? '' : ' hidden'}>${list.map(item).join('')}</div>`;
  }).join('');
  $$('[data-ng]', nav).forEach(b => b.onclick = () => {
    const g = b.nextElementSibling, show = g.hidden;
    open[b.dataset.ng] = show;
    try { localStorage.setItem('qoldau-nav-open', JSON.stringify(open)); } catch (e) { }
    g.hidden = !show; b.classList.toggle('open', show); b.setAttribute('aria-expanded', String(show));
    const c = b.querySelector('.cnt'); if (c && show) c.remove();
  });
  $$('[data-nav]', nav).forEach(b => b.onclick = () => {
    if (b.dataset.nav === 'contracts') { // «Договоры» из меню — сразу составление нового; реестр и история — вкладками внутри
      const F = ctrState(); F.tab = 'new';
      if (F.id) Object.assign(F, { id: 0, deal_id: null, deal: '', fields: CTR_EMPTY() }); // скачанный договор не открываем на исправление
    }
    if (b.dataset.nav === 'all') S.stageFlt = ''; // этап из «Сводки» не остаётся, когда «Студенты» открыты из меню
    S.view = b.dataset.nav; S.flt = 'all'; S.q = ''; render();
  });
  // на телефоне меню спрятано за кнопкой ☰: на ней — сумма красных счётчиков
  const hc = $('#hambCnt');
  if (hc) { const n = navMenu().reduce((a, [, l]) => a + l.reduce((b, [k]) => b + navCount(k), 0), 0); hc.textContent = n; hc.hidden = !n; }
  drawTabs();
  drawDirBan();
}

// «Важное» — окошко справа только у директора (Iliyar, 2026-12-18): заявки на аванс, его задачи, сообщения и то, что
// ждёт решения, — чтобы не забыл заглянуть. Появляется при входе в программу; крестик убирает до следующего входа.
// Числа те же, что красные на пунктах меню, обновляются вместе с ними.
const DIR_BAN = [['advances', 'Заявки на аванс'], ['tasks', 'Задачи'], ['messages', 'Новые сообщения'], ['users', 'Заявки на учётку'],
  ['all', 'Просроченные студенты'], ['sales', 'Клиенты просрочили оплату'], ['refunds', 'Возвраты ждут юриста'], ['wa', 'WhatsApp: непрочитанные']];
function drawDirBan() {
  let el = $('#dirBan');
  const off = (() => { try { return sessionStorage.getItem('qoldau-dirban-off') === '1'; } catch (e) { return false; } })();
  const items = S.me && S.me.role === 'director' && !S.me.as_by && !off ? DIR_BAN.map(([k, t]) => [k, t, S.badges[k] || 0]).filter(x => x[2] > 0) : [];
  if (!items.length) { if (el) el.remove(); return; }
  if (!el) { el = document.createElement('div'); el.id = 'dirBan'; el.className = 'dir-ban'; el.setAttribute('role', 'status'); document.body.appendChild(el); }
  el.innerHTML = `<div class="row" style="justify-content:space-between"><b>Важное</b><button class="dir-ban-x" aria-label="Закрыть" title="Убрать до следующего входа">✕</button></div>
    ${items.map(([k, t, n]) => `<button class="dir-ban-i" data-dbv="${k}"><span>${t}</span><span class="cnt">${n}</span></button>`).join('')}`;
  $('.dir-ban-x', el).onclick = () => { try { sessionStorage.setItem('qoldau-dirban-off', '1'); } catch (e) { } el.remove(); };
  $$('[data-dbv]', el).forEach(b => b.onclick = () => { const k = b.dataset.dbv; S.view = k; S.flt = k === 'all' ? 'bad' : 'all'; S.q = '';
    if (k === 'sales') { const F = salesF(); F.mode = 'due'; } render(); });
}
const setBadge = (k, n) => { if ((S.badges[k] || 0) !== n) { S.badges[k] = n; drawNav(); } };
// буквы в кружке: «Учитель (Мадина Учитель)» → «МУ» (имя в скобках важнее должности), без скобок и знаков
const initials = n => { let s = String(n || '?').trim(); const m = s.match(/\(([^)]+)\)/); if (m) s = m[1]; return s.split(/\s+/).map(x => (x.match(/\p{L}|\d/u) || [''])[0]).join('').slice(0, 2).toUpperCase() || '?'; };

function render() {
  const isDir = fullRole(S.me.role), as = !!S.me.as_by;
  const title = navTitle();
  document.body.classList.toggle('webv', !!WEBV[S.view]);
  document.body.classList.remove('navopen');
  const sb = searchBox();
  clearTimeout(render.enterT); render.enterT = setTimeout(() => { const m = $('#main'); if (m) m.classList.remove('enter'); }, 1500);
  $('#app').innerHTML = `<div class="shell"><aside class="side" id="side">
      <div class="brand"><img class="bico" src="${LOGO}" alt=""><span><b>Qoldau Study</b>${(t => t ? `<small>${t}</small>` : '')(salesRole(S.me.role) ? 'Отдел продаж' : S.me.role === 'marketing' ? 'Отдел маркетинга' : '')}</span></div>
      <nav class="snav" id="nav" aria-label="Разделы"></nav><div class="sp"></div>
      <div class="sfoot">${isDir ? `${esc(S.meta.roles[S.me.role] || '')} · полный доступ` : `${esc(S.meta.roles[S.me.role] || '')}<br>${S.me.role === 'rop' ? 'Видишь свой отдел продаж' : S.me.role === 'sales' ? 'Видишь только свои продажи' : S.me.role === 'marketing' ? 'Новости, задачи и сообщения' : S.me.role === 'lawyer' ? 'Возвраты; всех студентов — только смотреть' : 'Видишь только своих студентов'}`}</div></aside>
    <div class="navbg" id="navbg"></div>
    <div class="mainw">${as ? `<div class="asbar"><span>Ты в учётке сотрудника <b>${esc(S.me.name)}</b>. Сотруднику пришло сообщение, что ты зашёл. Всё, что ты здесь делаешь, пишется в журнал от твоего имени.</span><button class="btn sm" id="asBack">Вернуться к себе</button></div>` : ''}
    <header class="top"><button class="btn ic hamb" id="hamb" aria-label="Меню" aria-controls="side" aria-expanded="false">${HAMB_ICON}<span class="cnt" id="hambCnt" hidden></span></button>
    <div class="crumb">${esc(title)}</div>${typeof nyChip === 'function' ? nyChip() : ''}${sb}${sb ? `<button class="btn ic gsbtn" id="gsBtn" aria-label="Поиск" title="Поиск">${SEARCH_ICON}</button>` : ''}
    <div class="who">${isDir ? '' : `<span class="wt"><button class="live" id="liveBtn" title="Моё время сегодня"></button>${as ? '' : `<span style="position:relative"><button class="btn" id="awayBtn">Отойти ▾</button></span><button class="btn" id="endBtn">Закончить<span class="lbl"> работу</span></button>`}</span>`}
      ${isDir && S.meta.update && !as && !S.canary ? `<button class="btn p updpill" id="updPill" title="Вышла новая версия ${esc(S.meta.update)}">Обновить<span class="lbl"> до ${esc(S.meta.update)}</span></button>` : ''}
      ${S.me.role === 'admin' && !as ? '' : '<button class="btn" id="bugBtn" title="Сообщить администратору об ошибке: снимок экрана приложится сам" aria-label="Сообщить об ошибке">' + ic('bug') + '<span class="lbl"> Ошибка</span></button>'}
      <span style="position:relative">${themeButton()}</span>
      <span style="position:relative"><button class="btn me" id="meBtn" aria-label="${esc(S.me.name)}"><span class="av" data-uid="${S.me.id}">${esc(initials(S.me.name))}</span><span class="lbl">${esc(S.me.name)} ▾</span></button></span></div></header>
    ${typeof nyHero === 'function' ? nyHero() : ''}<div class="gtabs" id="gtabs" hidden></div>
    <main class="main enter" id="main"><p class="sub">Загрузка…</p></main></div></div>`;
  drawNav();
  bindNavDrawer();
  if ($('#updPill')) $('#updPill').onclick = () => updateNow(S.meta.update);
  bindThemeButton();
  if ($('#bugBtn')) $('#bugBtn').onclick = run(bugReportDialog);
  bindSearchBox();
  drawLive();
  const back = run(async () => { const r = await api('POST', '/api/login-as/back'); S.me = null; S.view = r.back ? 'users' : ''; boot(); });
  $('#meBtn').onclick = e => menu(e.currentTarget, as ? [['Вернуться к себе', back]] : [['Мой профиль', () => { S.view = 'profile'; render(); }], ...(fullRole(S.me.role) ? [['Сменить логин', changeLogin]] : []), ...(fullRole(S.me.role) ? [['Сменить пароль', changePassword]] : []), [T('Язык') + ': ' + LANGS.find(x => x[0] === LANG)[1], langDialog], ...pcMenu(), ['Выйти', run(async () => { await api('POST', '/api/logout'); S.me = null; S.view = ''; boot(); })]]);
  if ($('#asBack')) $('#asBack').onclick = back;
  if ($('#liveBtn')) $('#liveBtn').onclick = () => { S.view = 'mytime'; render(); };
  if ($('#endBtn')) $('#endBtn').onclick = endWorkDialog;
  if ($('#awayBtn')) $('#awayBtn').onclick = e => menu(e.target, Object.entries(S.meta.away).map(([k, t]) => [t + (k === 'wc' ? ` (до ${S.meta.limits.wc} мин)` : k === 'brk' ? ` (осталось ${Math.max(0, S.meta.limits.brk - (S.status?.break_used || 0))} мин)` : ''), run(() => goAway(k))]));
  renderAwayOverlay();
  const v = VIEWS[S.view] || VIEWS.feed;
  run(v)();
}

// ---------- телефон и планшет (экран уже 900 точек, style.css) ----------
// Меню слева превращается в шторку: открывается кнопкой ☰, закрывается выбором раздела, нажатием мимо или «Назад» (Esc).
// Строка поиска на телефоне прячется за кнопкой с лупой.
const HAMB_ICON = '<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16"/></svg>';
const SEARCH_ICON = '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM21 21l-5-5"/></svg>';
function setNavOpen(on) {
  document.body.classList.toggle('navopen', on);
  const h = $('#hamb'); if (h) h.setAttribute('aria-expanded', on ? 'true' : 'false');
  if (on) { const b = $('#nav button.on') || $('#nav button'); if (b) b.focus({ preventScroll: true }); }
}
function bindNavDrawer() {
  $('#hamb').onclick = () => setNavOpen(!document.body.classList.contains('navopen'));
  $('#navbg').onclick = () => setNavOpen(false);
  const g = $('#gsBtn');
  if (g) g.onclick = () => { const t = $('.top'), on = t.classList.toggle('srch'); g.setAttribute('aria-expanded', on ? 'true' : 'false'); if (on) $('#gsQ').focus(); };
}
document.addEventListener('keydown', e => { if (e.key === 'Escape' && document.body.classList.contains('navopen')) { setNavOpen(false); $('#hamb') && $('#hamb').focus(); } });
// подсказки прошлых вводов браузера (выпадающий список под полем) не показываем: компьютер бывает общий,
// а в них имена студентов и телефоны, которые вводили другие. Поля входа со своим autocomplete не трогаем.
document.addEventListener('focusin', e => {
  const t = e.target;
  if ((t.tagName === 'INPUT' || t.tagName === 'TEXTAREA') && !t.hasAttribute('autocomplete')) t.setAttribute('autocomplete', 'off');
}, true);

// полоска статуса вверху: зелёная — работаешь, жёлтая — обед или отошёл, красная — опоздание или нет на месте
function drawLive() {
  const b = $('#liveBtn'); if (!b) return;
  const l = (S.status && S.status.live) || { color: 'grey', text: '' };
  b.className = 'live ' + l.color;
  b.innerHTML = `<i aria-hidden="true"></i><span>${esc(l.text ? l.text[0].toUpperCase() + l.text.slice(1) : 'Статус')}${l.late_min ? ` · <b class="late">опоздание ${hmin(l.late_min)}</b>` : ''}</span>`;
}
const setStatus = st => { if (st) { S.status = st; drawLive(); } };

// «Закончить работу (ушёл домой)»: отмечаем уход и выходим из программы
function endWorkDialog() {
  const ot = S.status && S.status.overtime;
  modal(`<h2>${ot ? 'Закончить переработку?' : 'Закончить рабочий день?'}</h2><p>Время ухода: <b>${new Date().toTimeString().slice(0, 5)}</b>. Программа выйдет из учётки.</p>
    <p class="sub">Если вернёшься сегодня до ${esc(S.meta.work.end)}, просто войди снова. После ${esc(S.meta.work.end)} повторный вход считается переработкой.</p>
    <div class="row"><button class="btn p" id="y">${ot ? 'Да, закончить' : 'Да, ухожу домой'}</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    $('#y', el).onclick = run(async () => {
      await api('POST', '/api/time/out');
      await api('POST', '/api/logout').catch(() => { });
      close(); S.me = null; S.view = '';
      renderLogin('Рабочий день закончен. Хорошего вечера!');
    });
  });
}

// opt.at — открыть у курсора (правая кнопка мыши), opt.cls — доп. класс (emo: реакции в ряд)
function menu(anchor, items, opt = {}) {
  $$('.menu').forEach(m => m.remove());
  const m = document.createElement('div');
  m.className = 'menu' + (opt.cls ? ' ' + opt.cls : '');
  m.innerHTML = items.map(([t], i) => `<button data-i="${i}">${esc(t)}</button>`).join('');
  if (opt.at) { m.style.cssText = `position:fixed;left:${Math.min(opt.at.x, innerWidth - 240)}px;top:${opt.at.y}px;right:auto;margin:0`; document.body.appendChild(m); }
  else if (getComputedStyle(anchor.parentElement).position === 'static') {
    // у родителя кнопки нет своей позиции — меню улетало в угол страницы («⋯» в Ленте, Iliyar 2026-12-18): ставим прямо у кнопки
    const r = anchor.getBoundingClientRect();
    m.style.cssText = `position:fixed;top:${r.bottom + 6}px;right:${Math.max(8, document.documentElement.clientWidth - r.right)}px;left:auto;margin:0;z-index:80`;
    document.body.appendChild(m);
    if (m.getBoundingClientRect().bottom > innerHeight - 8) m.style.top = Math.max(8, r.top - m.offsetHeight - 6) + 'px'; // внизу места нет — над кнопкой
    const gone = () => { m.remove(); removeEventListener('scroll', gone, true); };
    addEventListener('scroll', gone, true); // прокрутили страницу — меню у кнопки больше не стоит, закрываем
  } else anchor.parentElement.appendChild(m);
  m.onclick = e => { const b = e.target.closest('button'); if (!b) return; m.remove(); items[+b.dataset.i][1](); };
  setTimeout(() => document.addEventListener('click', function h(e) { if (!m.contains(e.target)) { m.remove(); document.removeEventListener('click', h); } }), 0);
}

function modal(html, onReady) {
  const m = document.createElement('div');
  m.className = 'modal';
  m.innerHTML = `<div>${html}</div>`;
  document.body.appendChild(m);
  const close = () => m.remove();
  m.addEventListener('click', e => { if (e.target === m || e.target.closest('[data-close]')) close(); });
  onReady && onReady(m.firstElementChild, close);
  return close;
}

function changePassword() {
  modal(`<h2>Сменить пароль</h2><form id="pf" style="display:grid;gap:10px">
    <label class="f">Старый пароль<input type="password" name="o" required></label>
    <label class="f">Новый пароль (не короче 8 символов)<input type="password" name="n" required minlength="8"></label>
    <label class="f">Новый пароль ещё раз<input type="password" name="n2" required></label>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#pf', el).onsubmit = run(async e => {
      e.preventDefault(); const f = new FormData(e.target);
      if (f.get('n') !== f.get('n2')) throw new Error('Новые пароли не совпадают');
      await api('POST', '/api/password', { old: f.get('o'), new: f.get('n') }); close(); toast('Пароль изменён');
    });
  });
}

// ---------- блокировка компьютера сотрудника (только в окне программы Qoldau для Windows) ----------
// window.qoldauKiosk — это заблокированная учётка «Сотрудник»; window.qoldauPC — обычное окно программы.
function pcMenu() {
  if (window.qoldauKiosk) return [...(fullRole(S.me?.role) ? [['Выйти из Windows', () => window.qoldauPower('logoff')]] : []), ['Выключить компьютер', powerOff]];
  if (window.qoldauPC && fullRole(S.me?.role)) return [['Блокировка этого компьютера', run(lockPC)]];
  return [];
}

function powerOff() {
  modal(`<h2>Выключить компьютер?</h2><p class="sub">Всё, что ты сделал в Qoldau, уже сохранено.</p>
    <div class="row"><button class="btn p" id="yes">Выключить</button><button class="btn" data-close>Отмена</button></div>`, el => {
    $('#yes', el).onclick = () => window.qoldauPower('off');
  });
}

// pcNow: window.qoldauPC, дождавшись проверки версии программы для сотрудника (она идёт доли секунды после открытия окна)
async function pcNow() {
  let st = await window.qoldauPC();
  for (let i = 0; st.checking && i < 15; i++) {
    await new Promise(r => setTimeout(r, 1000));
    st = await window.qoldauPC();
  }
  return st;
}

// kioskOldDlg: компьютер заблокирован, а в учётке «Сотрудник» старая программа, которая сама не обновляется
// (kioskupd_windows.go). «Обновить» — та же блокировка ещё раз, уже с этой программой: запреты остаются.
// withOff — открыто из меню «Блокировка этого компьютера»: там можно и снять блокировку.
function kioskOldDlg(withOff) {
  modal(`<h2>Обновить Qoldau для сотрудника?</h2>
    <p>Этот компьютер заблокирован для сотрудника, но в учётке Windows «Сотрудник» осталась старая программа Qoldau. Сама она не обновляется.</p>
    <p>Нажмите «Обновить», потом «Да» в окне Windows. Блокировка останется, а программа дальше будет обновляться сама.</p>
    <div class="row"><button class="btn p" id="yes">Обновить</button><button class="btn" data-close>Позже</button>${withOff ? '<button class="btn bad" id="off">Снять блокировку</button>' : ''}</div>`, (el, close) => {
    const go = on => run(async () => {
      window.qoldauLockDone = r => {
        if (!r.ok) return toast('Не получилось. Причина написана в окне с ходом работы.', true);
        if (!on) return toast('Блокировка снята');
        modal(`<h2>Готово</h2><p>Программа для сотрудника обновлена. Теперь выйдите из Windows: Ctrl+Alt+Del → «Выйти». Сотрудник войдёт как обычно, а дальше программа будет обновляться сама.</p>
          <div class="row"><button class="btn p" data-close>Понятно</button></div>`);
      };
      const err = await window.qoldauLockPC(on);
      if (err) throw new Error(err);
      close(); toast('Идёт настройка компьютера: следи за окном с ходом работы');
    });
    $('#yes', el).onclick = go(true);
    if (withOff) $('#off', el).onclick = go(false);
  });
}

// kioskOldCheck: директор или администратор открыл Qoldau в своей учётке Windows на заблокированном компьютере,
// где программа для сотрудника старая, — сразу предлагаем её обновить (раз за открытие окна).
let kioskOldAsked = false;
async function kioskOldCheck() {
  if (kioskOldAsked || !window.qoldauPC || !fullRole(S.me?.role)) return;
  kioskOldAsked = true;
  try {
    const st = await pcNow();
    if (st.locked && st.old) kioskOldDlg(false);
  } catch (e) { }
}

async function lockPC() {
  const st = await pcNow();
  if (st.locked && st.old) return kioskOldDlg(true);
  const on = !st.locked;
  modal(on ? `<h2>Заблокировать этот компьютер для сотрудника?</h2>
    <p>На компьютере появится учётка Windows <b>«Сотрудник»</b> без пароля. В ней сразу открывается Qoldau на весь экран, а дальше сотрудник входит своим логином и паролем.</p>
    <ul class="sub"><li>Нет рабочего стола, меню «Пуск» и диспетчера задач. Qoldau нельзя закрыть или свернуть.</li>
    <li>Другие программы, командная строка и панель управления не запускаются. На флешку и телефон ничего не записать.</li>
    <li>Выключить компьютер: меню с именем → «Выключить компьютер».</li>
    <li>Директору вернуться в свою учётку Windows: Ctrl+Alt+Del → «Выйти».</li></ul>
    <p><b>Важно:</b> у других учёток Windows на этом компьютере должен быть пароль, которого сотрудник не знает. Иначе он войдёт в них мимо блокировки. Программа проверит и предупредит.</p>
    <p class="sub">Windows спросит разрешение администратора, потом откроется окно с ходом работы.</p>
    <div class="row"><button class="btn p" id="yes">Заблокировать</button><button class="btn" data-close>Отмена</button></div>`
    : `<h2>Снять блокировку с этого компьютера?</h2>
    <p>Компьютер заблокирован${st.changed ? ' с ' + esc(fdt(st.changed)) : ''}. Запреты пропадут, а учётка Windows «Сотрудник» отключится: сотрудник будет входить в Windows как раньше.</p>
    <p class="sub">Windows спросит разрешение администратора.</p>
    <div class="row"><button class="btn bad" id="yes">Снять блокировку</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    $('#yes', el).onclick = run(async () => {
      window.qoldauLockDone = r => toast(!r.ok ? 'Не получилось. Причина написана в окне с ходом работы.' : r.locked ? 'Компьютер заблокирован для сотрудника' : 'Блокировка снята');
      const err = await window.qoldauLockPC(on);
      if (err) throw new Error(err);
      close(); toast('Идёт настройка компьютера: следи за окном с ходом работы');
    });
  });
}

function changeLogin() {
  modal(`<h2>Сменить логин</h2><p class="sub">Сейчас логин: <b>${esc(S.me.login || '')}</b>. После смены входить нужно с новым логином, пароль прежний.</p>
    <form id="lf" style="display:grid;gap:10px">
    <label class="f">Новый логин (латинские буквы и цифры, от 3 символов)<input type="text" name="l" required minlength="3" maxlength="30" autocomplete="off"></label>
    <label class="f">Ваш пароль (для подтверждения)<input type="password" name="p" required></label>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#lf', el).onsubmit = run(async e => {
      e.preventDefault(); const f = new FormData(e.target);
      const r = await api('POST', '/api/login-name', { login: f.get('l'), password: f.get('p') });
      S.me.login = r.login; close(); toast('Логин изменён: ' + r.login);
    });
  });
}

// ---------- WhatsApp и браузер внутри окна (только в программе Qoldau для Windows) ----------
// Сами страницы показывает программа (webpane_windows.go) поверх места #webpane. Здесь решаем, когда
// их показать: открыт раздел WhatsApp или «Браузер» и сверху нет окна, меню или «Ты отошёл».
// У каждого сотрудника свой вход в WhatsApp и Google; сайты для сотрудников задаёт директор в настройках.
const WEBV = { wa: 'WhatsApp', wx: 'WeChat', gpt: 'ChatGPT', web: 'Браузер' };
const hasWeb = () => typeof window.qoldauWeb === 'function';
const webState = { wa: {}, wx: {}, gpt: {}, web: {} };
let webLast = '', webRaf = 0;
function webCall(o) { if (hasWeb()) window.qoldauWeb(o).catch(() => { }); }

// webProfile: кто вошёл и какие сайты ему можно; start — сразу запустить WhatsApp, чтобы видеть новые сообщения.
function webProfile(start) {
  if (!hasWeb()) return;
  webLast = '';
  const wtUser = S.me && !S.me.as_by ? S.me.id : 0;
  if (WT.user !== wtUser) { WT.user = wtUser; WT.loaded = false; WT.tabs = []; WT.cur = 'web'; } // вкладки браузера у каждого сотрудника свои
  if (!S.me || S.me.as_by) { webCall({ op: 'profile', profile: '' }); S.badges.wa = 0; S.badges.wx = 0; return; } // под учёткой сотрудника его WhatsApp не открываем
  webCall({ op: 'profile', profile: 'u' + S.me.id, free: fullRole(S.me.role), allow: (S.meta.web && S.meta.web.allow) || [], tabs: wtOK(), gpt_one: gptOne() });
  if (gptOne() && S.gptFor !== S.me.id) { S.gptFor = S.me.id; S.gptChat = undefined; api('GET', '/api/me/gpt-chat').then(r => { S.gptChat = r.url || ''; if (webState.gpt.url) gptGuard(webState.gpt); }).catch(() => { S.gptFor = 0; }); }
  if (start) setTimeout(() => S.me && webCall({ op: 'start', pane: 'wa' }), 2000);
  webSoon();
}

function webSync() {
  if (!hasWeb()) return;
  const el = $('#webpane');
  let msg = { op: 'hide' };
  if (el && S.me && WEBV[S.view] && !document.hidden && !$('.modal, .ov, .viewer, .menu, .away-ov')) {
    const r = el.getBoundingClientRect(), d = window.devicePixelRatio || 1;
    let pane = S.view, url = '';
    if (pane === 'web') { const t = wtCur(); if (t) { pane = t.id; url = t.url || ''; } }
    if (r.width > 20 && r.height > 20) msg = { op: 'show', pane, url, x: Math.round(r.left * d), y: Math.round(r.top * d), w: Math.round(r.width * d), h: Math.round(r.height * d) };
  }
  const k = JSON.stringify(Object.assign({}, msg, { url: '' })); // адрес нужен только при первом показе вкладки
  if (k !== webLast) { webLast = k; window.qoldauWeb(msg).catch(() => { }); }
}
const webSoon = () => { if (!webRaf) webRaf = requestAnimationFrame(() => { webRaf = 0; webSync(); }); };
if (hasWeb()) {
  new MutationObserver(webSoon).observe(document.body, { childList: true, subtree: true });
  window.addEventListener('resize', webSoon);
  document.addEventListener('visibilitychange', webSoon);
  // правила директора о сайтах могли поменяться: раз в 10 минут берём свежие
  setInterval(() => { if (S.me) api('GET', '/api/meta').then(m => { S.meta.web = m.web; if (S.me && fullRole(S.me.role)) setBadge('advances', m.adv_pending || 0); webProfile(); }).catch(() => { }); }, 600000);
}

// события от программы: адрес и заголовок страницы, новые сообщения WhatsApp, закрытый сайт, новая вкладка
window.qoldauWebEvent = ev => {
  if (!S.me) return;
  if (ev.newtab) { wtNew(ev.newtab); return; }
  if (ev.open) { if (S.view !== ev.open) { S.view = ev.open; render(); } return; }
  const st = webState[ev.pane] = Object.assign(webState[ev.pane] || {}, ev);
  if (ev.pane === 'gpt' && ev.url) gptGuard(ev);
  if ((ev.pane === 'wa' || ev.pane === 'wx') && ev.unread != null) { // новые сообщения WhatsApp и WeChat
    const before = S.badges[ev.pane] || 0;
    setBadge(ev.pane, ev.unread);
    if (ev.unread > before && S.view !== ev.pane) toast(`${WEBV[ev.pane]}: ${ev.unread} ${plural(ev.unread, 'новое сообщение', 'новых сообщения', 'новых сообщений')}`);
  }
  if (ev.blocked) { toast(`Сайт ${ev.blocked} закрыт директором. Если он нужен для работы, попроси директора добавить его в настройках.`, true); wlLog(ev.blocked, '', true); }
  const isTab = /^web(-\d+)?$/.test(ev.pane || '');
  if (ev.error && $('#webpane') && (S.view === ev.pane || (S.view === 'web' && isTab && ev.pane === WT.cur))) $('#webpane').innerHTML = `<p class="err">${esc(ev.error)}</p>`;
  if (isTab) {
    const t = WT.tabs.find(x => x.id === ev.pane);
    if (t && (ev.url || ev.title)) {
      const changed = (ev.url && ev.url !== t.url) || (ev.title && ev.title !== t.title);
      if (ev.url && !/^about:/.test(ev.url)) t.url = ev.url;
      if (ev.title) t.title = ev.title;
      if (changed) { wtSave(); drawWebTabs(); }
      wlLog(wtHost(t.url), t.title, false); // журнал сайтов: домен открытой вкладки (weblog.go)
    }
    if (ev.pane === WT.cur) drawWebBar(st);
  }
};

// ---------- окно программы старее сервера ----------
// После обновления из «Настроек» страница уже новая, а само окно (программа на компьютере) прежнее:
// новых вкладок окна (ChatGPT) в нём нет. Окно с версии 1.6.0 говорит свою версию и умеет обновиться само.
const hostVer = window.qoldauHostVersion || '';
const verNum = v => String(v || '').replace(/^v/, '').split('-')[0].split('.').map(n => parseInt(n, 10) || 0);
function verNewer(a, b) { const x = verNum(a), y = verNum(b); for (let i = 0; i < 3; i++) if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) > (y[i] || 0); return false; }
// пока администратор пробует новую версию «у себя» (canary.go), окно не обновляется: программу окна раздаёт
// прежняя версия, и окно обновится вместе со всеми после «Обновить у всех»
const hostOld = () => hasWeb() && !!pageVersion && !S.canary && (!hostVer || verNewer(pageVersion, hostVer));
function hostHelp() {
  if (/^(localhost|127\.0\.0\.1|\[::1\])$/.test(location.hostname)) return 'Окно программы осталось от прежней версии, поэтому новое в нём не работает. Закрой Qoldau (крестик справа вверху) и открой снова ярлыком «Qoldau».';
  // сотруднику — без команд и адресов: обновляет администратор (строка установки есть только у него)
  return 'Программа на этом компьютере старой версии и сама обновиться не может, поэтому новое в ней не работает. Скажи директору или администратору: они обновят её один раз, дальше она будет обновляться сама.';
}
function hostBar(html, closable = true) {
  let b = $('.host-bar');
  if (!b) { b = document.createElement('div'); b.className = 'upd-bar host-bar'; document.body.appendChild(b); }
  b.innerHTML = `<span>${html}</span>${closable ? '<button class="btn sm">Понятно</button>' : ''}`;
  if (closable) $('button', b).onclick = () => b.remove();
}
// checkHost: окно старее сервера — обновиться самому. Пробует при входе, потом раз в минуту проверяет снова
// (не чаще попытки в 10 минут и только когда сотрудник ничего не вводит), а если директор открыл «Экран»
// этого сотрудника — сразу (mode 'now'). При входе ('boot') — не дожидаясь паузы во вводе.
// Так окно обновляется у всех, даже если первая попытка сорвалась.
// На заблокированном компьютере окно тоже обновляется само (kioskupd_windows.go).
// true — окно начало обновляться (закроется и откроется само, в том же разделе и карточке).
let hostHelpShown = false;
function checkHost(mode) {
  if (!S.me || !hostOld()) return false;
  const force = mode === 'force', now = force || mode === 'now'; // force — администратор нажал «Обновить»: сразу, даже после неудачи
  if (window.qoldauRenew) {
    let last = 0;
    try { last = +localStorage.getItem('qoldau-renew') || 0; } catch (e) { }
    if ((force || Date.now() - last > (now ? 2 : 10) * 60000) && (mode || !busyNow())) { // если не вышло, не перезапускаемся по кругу
      try { localStorage.setItem('qoldau-renew', String(Date.now())); } catch (e) { }
      saveUpdState(afterUpdate && afterUpdate.open);
      hostBar(`Обновляю окно программы до версии ${esc(pageVersion)}. Окно закроется и через несколько секунд откроется само.`, false);
      renewing = true; // администратор видит «скачивает, перезапускается» (screen.js scrInfo)
      window.qoldauRenew().catch(() => { });
      return true;
    }
    return false;
  }
  if (!hostHelpShown) { hostHelpShown = true; hostBar(hostHelp()); }
  return false;
}
setInterval(() => checkHost(false), 60000);
// окно не обновилось: сотрудник видит причину, директор — тоже, в списке компьютеров (screen.js → clientinfo.go)
window.qoldauRenewFail = msg => {
  renewing = false;
  renewErr = String(msg || 'неизвестная ошибка').slice(0, 200);
  try { localStorage.removeItem('qoldau-updated'); } catch (e) { }
  hostBar(`Окно программы не обновилось: ${esc(renewErr)}.`);
};

// webWait: если раздел окна долго не открывается, говорим, что делать, а не висим на «Открываю…»
function webWait(pane) {
  setTimeout(() => {
    const el = $('#webpane'), st = webState[pane === 'web' && wtOK() ? WT.cur : pane] || {};
    if (S.view !== pane || !el || st.url || st.error || st.loading != null) return;
    el.innerHTML = `<p><b>${esc(WEBV[pane])} не открывается</b></p><p class="sub">${hostOld() ? hostHelp() : 'Закрой Qoldau (крестик справа вверху) и открой снова ярлыком «Qoldau». Если не помогло, перезагрузи компьютер.'}</p>`;
  }, 15000);
}

function viewWA() {
  $('#main').innerHTML = `<div id="webpane" class="webpane"><p><b>Открываю WhatsApp…</b></p>
    <p class="sub">В первый раз WhatsApp покажет QR-код. На телефоне открой WhatsApp → «Настройки» → «Связанные устройства» → «Привязка устройства» и наведи камеру на код.</p></div>`;
  webLast = ''; webSoon(); webWait('wa');
}

// WeChat — как WhatsApp: веб-версия WeChat в своей вкладке окна, вход по QR-коду с телефона.
// Ссылки из чатов открываются во встроенном браузере (webrules.go wxOwn).
function viewWX() {
  $('#main').innerHTML = `<div id="webpane" class="webpane"><p><b>Открываю WeChat…</b></p>
    <p class="sub">В первый раз WeChat покажет QR-код. На телефоне открой WeChat → «+» справа вверху → «Сканировать» и наведи камеру на код, потом подтверди вход на телефоне.</p>
    <p class="sub">Если WeChat напишет, что этот аккаунт не может входить в веб-версию, — это ограничение самого WeChat, не программы.</p></div>`;
  webLast = ''; webSoon(); webWait('wx');
}

// ChatGPT. Директор подключает всем один общий аккаунт. У сотрудника один свой чат: первый начатый чат
// запоминается (gptchat.go), на любой другой чат или «Новый чат» программа возвращает его в свой.
// Список чатов окно прячет (webrules.go gptOneJS). Директор и администратор видят ChatGPT целиком.
const gptOne = () => !!S.me && !S.me.as_by && !fullRole(S.me.role);
const gptG = { saving: false, tries: [] };
function gptGuard(ev) {
  if (!gptOne() || !ev.url || S.gptChat === undefined) return;
  let u; try { u = new URL(ev.url); } catch (e) { return; }
  if (u.hostname !== 'chatgpt.com') return;
  const p = u.pathname.replace(/\/+$/, '') || '/', isChat = /^\/(g\/[\w-]+\/)?c\/[\w-]{8,80}$/.test(p);
  const back = to => { // не больше 3 раз за 20 секунд: если свой чат не открывается (не вошли в аккаунт), не крутимся
    const t = Date.now(); gptG.tries = gptG.tries.filter(x => t - x < 20000);
    if (gptG.tries.length >= 3) return;
    gptG.tries.push(t); webCall({ op: 'go', pane: 'gpt', url: to });
  };
  if (!S.gptChat) {
    if (!isChat || gptG.saving) return;
    gptG.saving = true;
    api('POST', '/api/me/gpt-chat', { url: u.origin + p })
      .then(r => { S.gptChat = r.url || ''; if (S.gptChat && S.gptChat !== u.origin + p) back(S.gptChat); else toast('Это твой чат ChatGPT. Он сохранится и всегда будет открываться здесь.'); })
      .catch(e => { toast(e.message); back('https://chatgpt.com/'); })
      .finally(() => { gptG.saving = false; });
    return;
  }
  let mine = ''; try { mine = new URL(S.gptChat).pathname; } catch (e) { return; }
  if (p !== mine && (p === '/' || isChat || /^\/(g\/|gpts|library|images|codex|project|search)/.test(p))) back(S.gptChat);
}
function viewGPT() {
  const one = gptOne();
  $('#main').innerHTML = `<div class="wbar gptwarn">${one ? 'Это твой личный чат с ChatGPT: он сохраняется, его видишь только ты. ' : ''}Не вставляй сюда паспорта, ИИН, телефоны и документы клиентов: всё, что пишешь, уходит в OpenAI.</div>
    <div id="webpane" class="webpane"><p><b>Открываю ChatGPT…</b></p>
    <p class="sub">${one ? 'Если ChatGPT просит войти, позови директора: он один раз подключит аккаунт на этом компьютере.' : 'В первый раз нажми «Войти» и войди в аккаунт ChatGPT. Программа запомнит вход.'}</p></div>`;
  webLast = ''; webSoon(); webWait('gpt');
}

// ---------- вкладки «Браузера» ----------
// Как в обычном браузере: «+» — новая вкладка, × — закрыть, щелчок — переключиться, правая кнопка — закрепить.
// Закреплённые вкладки маленькие и стоят слева. Вкладки у каждого сотрудника свои и хранятся на сервере,
// поэтому остаются после перезапуска и есть на любом компьютере. Каждая вкладка — свой движок браузера
// в окне программы (webpane_windows.go); окно умеет вкладки с версии 1.9.0.
const WT = { tabs: [], cur: 'web', loaded: false, n: 1, saveT: 0, user: 0 };
const wtOK = () => hasWeb() && !!hostVer && !verNewer('1.9.0', hostVer);
const wtCur = () => WT.tabs.find(t => t.id === WT.cur) || WT.tabs[0];
const wtHost = u => { try { return new URL(u).hostname.replace(/^www\./, ''); } catch (e) { return ''; } };
async function wtLoad() {
  if (WT.loaded) return;
  WT.loaded = true;
  let d = null;
  if (wtOK()) d = await api('GET', '/api/me/prefs/webtabs').catch(() => null);
  const saved = d && Array.isArray(d.tabs) ? d.tabs.filter(t => t && typeof t.url === 'string').slice(0, 20) : [];
  WT.n = 1;
  WT.tabs = saved.map((t, i) => ({ id: i ? 'web-' + (++WT.n) : 'web', url: t.url.slice(0, 2000), title: String(t.title || '').slice(0, 200), pinned: !!t.pinned }));
  if (!WT.tabs.length) WT.tabs = [{ id: 'web', url: '', title: '', pinned: false }];
  WT.cur = (WT.tabs[Math.max(0, Math.min(+(d && d.cur) || 0, WT.tabs.length - 1))] || WT.tabs[0]).id;
  wtSort();
}
// закреплённые — слева
function wtSort() { WT.tabs = WT.tabs.filter(t => t.pinned).concat(WT.tabs.filter(t => !t.pinned)); }
function wtSave() {
  if (!wtOK()) return;
  clearTimeout(WT.saveT);
  WT.saveT = setTimeout(() => {
    const tabs = WT.tabs.map(t => ({ url: t.url, title: t.title, pinned: t.pinned }));
    api('POST', '/api/me/prefs/webtabs', { tabs, cur: Math.max(0, WT.tabs.findIndex(t => t.id === WT.cur)) }).catch(() => { });
  }, 800);
}
// wlLog: записать открытый (или закрытый правилами) сайт в «Журнал сайтов» на сервере (weblog.go).
// Шлём только домен и заголовок вкладки — ни адреса целиком, ни содержимого. Повтор того же домена
// сервер не дублирует. Дебаунс по домену — чтобы дождаться заголовка, который приходит чуть позже.
const wlT = {};
function wlLog(host, title, blocked) {
  if (!host || !wtOK() || !S.me) return;
  if (blocked) { api('POST', '/api/me/weblog', { host, title: '', blocked: true }).catch(() => { }); return; }
  clearTimeout(wlT[host]);
  wlT[host] = setTimeout(() => { delete wlT[host]; api('POST', '/api/me/weblog', { host, title: title || '', blocked: false }).catch(() => { }); }, 1200);
}
function wtSwitch(id) {
  if (!WT.tabs.some(t => t.id === id)) return;
  WT.cur = id; webLast = ''; wtSave();
  drawWebTabs(); drawWebBar(webState[id] || {}); webSoon();
}
async function wtNew(url) {
  await wtLoad();
  if (!wtOK()) { webCall({ op: 'go', pane: 'web', url }); S.view = 'web'; render(); return; }
  if (WT.tabs.length >= 20) { toast('Открыто 20 вкладок — больше нельзя. Закрой ненужные.', true); return; }
  const t = { id: 'web-' + (++WT.n), url: url || '', title: '', pinned: false };
  WT.tabs.push(t); WT.cur = t.id; wtSave();
  if (S.view !== 'web') { S.view = 'web'; render(); return; }
  drawWebTabs(); drawWebBar({}); webLast = ''; webSoon();
  if (!url && $('#wurl')) $('#wurl').focus();
}
function wtClose(id) {
  const i = WT.tabs.findIndex(t => t.id === id);
  if (i < 0) return;
  webCall({ op: 'close', pane: id });
  webState[id] = {};
  WT.tabs.splice(i, 1);
  if (!WT.tabs.length) WT.tabs.push({ id: 'web-' + (++WT.n), url: '', title: '', pinned: false });
  if (WT.cur === id) WT.cur = (WT.tabs[Math.min(i, WT.tabs.length - 1)]).id;
  wtSave(); drawWebTabs(); drawWebBar(webState[WT.cur] || {}); webLast = ''; webSoon();
}
function wtPin(id) {
  const t = WT.tabs.find(x => x.id === id); if (!t) return;
  t.pinned = !t.pinned; wtSort(); wtSave(); drawWebTabs();
}
function drawWebTabs() {
  const el = $('#wtabs'); if (!el) return;
  el.innerHTML = WT.tabs.map(t => {
    const name = t.title || wtHost(t.url) || 'Новая вкладка', h = wtHost(t.url);
    const fav = `<span class="fav" aria-hidden="true">${esc((h || 'G')[0].toUpperCase())}</span>`;
    return `<div class="wtab ${t.pinned ? 'pin' : ''} ${t.id === WT.cur ? 'on' : ''}" data-tab="${t.id}" title="${esc(name)}${t.pinned ? ' (закреплена)' : ''} · правая кнопка мыши — закрепить" role="tab" tabindex="0">${fav}${t.pinned ? '' : `<span class="tt">${esc(name)}</span><button class="x" data-tx="${t.id}" title="Закрыть вкладку" aria-label="Закрыть вкладку">×</button>`}</div>`;
  }).join('') + '<button class="wtab add" id="wtAdd" title="Новая вкладка" aria-label="Новая вкладка">+</button>';
  $$('[data-tab]', el).forEach(b => {
    b.onclick = e => { if (!e.target.closest('[data-tx]')) wtSwitch(b.dataset.tab); };
    b.onkeydown = e => { if (e.key === 'Enter') wtSwitch(b.dataset.tab); };
    b.onauxclick = e => { if (e.button === 1) { e.preventDefault(); wtClose(b.dataset.tab); } }; // колёсико мыши — закрыть
    b.oncontextmenu = e => {
      e.preventDefault();
      const t = WT.tabs.find(x => x.id === b.dataset.tab);
      menu(b, [[t.pinned ? 'Открепить вкладку' : 'Закрепить вкладку', () => wtPin(t.id)], ['Закрыть вкладку', () => wtClose(t.id)]], { at: { x: e.clientX, y: e.clientY } });
    };
  });
  $$('[data-tx]', el).forEach(b => b.onclick = e => { e.stopPropagation(); wtClose(b.dataset.tx); });
  $('#wtAdd').onclick = () => wtNew('');
}

async function viewWeb() {
  const ic = d => `<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${d}"/></svg>`;
  await wtLoad();
  if (S.view !== 'web') return;
  const tabs = wtOK();
  $('#main').innerHTML = `${tabs ? '<div class="wtabs" id="wtabs" role="tablist" aria-label="Вкладки браузера"></div>' : ''}<div class="wbar">
    <button class="btn ic" data-w="back" title="Назад" aria-label="Назад">${ic('M15 18l-6-6 6-6')}</button><button class="btn ic" data-w="fwd" title="Вперёд" aria-label="Вперёд">${ic('M9 18l6-6-6-6')}</button>
    <button class="btn ic" data-w="reload" title="Обновить страницу" aria-label="Обновить страницу">${ic('M21 12a9 9 0 1 1-2.6-6.4M21 4v5h-5')}</button><button class="btn ic" data-w="home" title="На главную (Google)" aria-label="На главную">${ic('M3 11l9-8 9 8M5 10v10h5v-6h4v6h5V10')}</button>
    <form id="wurlf"><span class="wsico" aria-hidden="true">${ic('M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16zM21 21l-4.3-4.3')}</span><input type="text" id="wurl" placeholder="Напиши адрес сайта или что найти" autocomplete="off" spellcheck="false" aria-label="Адрес сайта"><span class="wload" id="wload" hidden>загрузка…</span></form></div>
    <div id="webpane" class="webpane"><p><b>Открываю браузер…</b></p></div>`;
  const pane = () => tabs ? WT.cur : 'web';
  $$('[data-w]').forEach(b => b.onclick = () => webCall({ op: b.dataset.w, pane: pane() }));
  $('#wurlf').onsubmit = e => { e.preventDefault(); const v = $('#wurl').value.trim(); if (v) { webCall({ op: 'go', pane: pane(), url: v }); $('#wurl').blur(); } };
  $('#wurl').onfocus = e => e.target.select();
  drawWebTabs();
  drawWebBar(webState[pane()] || {});
  webLast = ''; webSoon(); webWait('web');
}

function drawWebBar(st) {
  const u = $('#wurl'); if (!u || !st) return;
  if (document.activeElement !== u) u.value = st.url || (wtCur() && wtCur().url) || '';
  $('[data-w="back"]').disabled = !st.back;
  $('[data-w="fwd"]').disabled = !st.fwd;
  $('#wload').hidden = !st.loading;
}

// ---------- «Отойти» и учёт времени ----------
async function refreshStatus() {
  S.status = await api('GET', '/api/time/me?month=' + thisMonth()).then(d => d.status).catch(() => S.status);
  S.returns = await api('GET', '/api/returns').catch(() => []);
}

async function goAway(kind) {
  setStatus(await api('POST', '/api/time/away', { kind }));
  renderAwayOverlay();
}

let awayTimer;
function renderAwayOverlay() {
  clearInterval(awayTimer);
  $$('.away-ov').forEach(x => x.remove());
  const a = S.status && S.status.away;
  if (!a || (S.me && S.me.as_by)) return; // директору под учёткой сотрудника экран «Ты отошёл» не мешает
  const el = document.createElement('div');
  el.className = 'away-ov';
  document.body.appendChild(el);
  const start = new Date(a.start.replace(' ', 'T'));
  const lim = a.kind === 'wc' ? S.meta.limits.wc * 60 : a.kind === 'brk' ? Math.max(0, S.meta.limits.brk - (S.status.break_used || 0)) * 60 + Math.round((Date.now() - start) / 1000) : 0;
  const tick = () => {
    const s = Math.max(0, Math.round((Date.now() - start) / 1000));
    const over = lim && s > lim;
    el.innerHTML = `<div><div style="font-size:20px">Ты отошёл: ${esc(a.title)}</div>
      <div class="big ${over ? 'over' : ''}">${pad(Math.floor(s / 60))}:${pad(s % 60)}</div>
      <div style="margin-bottom:18px">${lim ? (over ? 'Лимит превышен, время сверх лимита считается нарушением' : `Лимит: ${Math.round(lim / 60)} мин`) : 'Без лимита'}</div>
      <button class="btn p" id="backBtn" style="font-size:18px;padding:12px 28px">Я вернулся</button></div>`;
    $('#backBtn', el).onclick = run(async () => { setStatus(await api('POST', '/api/time/back')); renderAwayOverlay(); toast('С возвращением'); });
  };
  tick();
  awayTimer = setInterval(tick, 1000);
}

setInterval(() => { if (S.me && !fullRole(S.me.role)) api('POST', '/api/time/ping').then(setStatus).catch(() => { }); }, 60000);
// сразу обновить полоску статуса (приход отмечается при входе по паролю)
const firstPing = () => S.me && !fullRole(S.me.role) && api('POST', '/api/time/ping').then(setStatus).catch(() => { });

// ---------- новая версия программы ----------
// Раз в минуту сверяем версию на сервере. Если сервер обновили, страница сама переходит на новую версию.
// Если сотрудник занят (открыты карточка, окно или документ, идёт загрузка файла, печатал меньше минуты
// назад), ждём, но не дольше UPD_WAIT: потом на плашке отсчёт, и страница переходит сама. Пока сотрудник
// печатает или грузит файл, отсчёт не доходит до конца. После перехода раздел и открытая карточка
// студента возвращаются. Администратор может не ждать: «Обновить у всех сейчас» (clientinfo.go).
const UPD_WAIT = 3 * 60000;
let pageVersion = '', updPending = '', verCheckedAt = 0, lastInput = 0, uploading = 0;
let updSince = 0, updLeft = 0, updForce = false, renewErr = '', updSeen = 0, renewing = false;
// saveUpdState: где сотрудник был до обновления. localStorage, а не sessionStorage: окно программы после
// своего обновления открывается заново, и сессия страницы у него новая.
function saveUpdState(open) {
  const v = { view: S.view, open: open || S.open || null, uid: S.me ? S.me.id : 0, at: Date.now() };
  try { localStorage.setItem('qoldau-updated', JSON.stringify(v)); } catch (e) { }
}
function takeUpdState() {
  let v = null;
  try {
    v = JSON.parse(localStorage.getItem('qoldau-updated') || sessionStorage.getItem('qoldau-updated') || 'null');
    localStorage.removeItem('qoldau-updated');
    sessionStorage.removeItem('qoldau-updated');
  } catch (e) { }
  return v && (!v.at || Date.now() - v.at < 5 * 60000) ? v : null;
}
let afterUpdate = takeUpdState();
document.addEventListener('input', () => { lastInput = Date.now(); }, true);
const busyNow = () => uploading > 0 || !!$('.modal, .ov, .viewer') || Date.now() - lastInput < 60000;
function reloadForUpdate() {
  saveUpdState();
  location.reload();
}
function updBar(text, go) {
  let b = $('.page-bar');
  if (!b) {
    b = document.createElement('div');
    b.className = 'upd-bar page-bar';
    b.innerHTML = '<span></span><button class="btn sm">Обновить сейчас</button>';
    document.body.appendChild(b);
  }
  $('span', b).textContent = text;
  $('button', b).onclick = go;
}
// updCountdown: сотрудник так и не освободился — отсчёт на плашке, потом go (переход на новую версию
// или перезапуск окна). Печатает или грузит файл — отсчёт держится, чтобы ничего не потерялось.
function updCountdown(go, secs, text) {
  if (updLeft) return;
  updLeft = secs;
  const done = () => { updLeft = 0; go(); };
  const tick = () => {
    if (!busyNow()) return done();
    const hold = uploading > 0 ? 5 : Date.now() - lastInput < 15000 ? 15 : 0;
    updLeft = Math.max(updLeft - 1, hold);
    if (updLeft <= 0) return done();
    updBar(text(updLeft), done);
    setTimeout(tick, 1000);
  };
  tick();
}
const updPageText = n => `Программу обновили. Через ${n} сек. страница перейдёт на новую версию: допиши и сохрани то, что пишешь.`;
async function checkVersion() {
  if (!pageVersion) return;
  if (!updPending) {
    verCheckedAt = Date.now();
    const st = await api('GET', '/api/state').catch(() => null); // сервер может перезапускаться
    if (!st || !st.version || st.version === pageVersion) return;
    updPending = st.version;
    updSince = Date.now();
  }
  if (!busyNow()) return reloadForUpdate();
  if (updForce || Date.now() - updSince >= UPD_WAIT) return updCountdown(reloadForUpdate, updForce ? 30 : 60, updPageText);
  if (!updLeft) updBar('Программу обновили. Страница перейдёт на новую версию, когда ты закроешь карточку или окно, но не позже чем через 3 минуты.', reloadForUpdate);
}
// updNow: администратор нажал «Обновить» или «Обновить все» — без трёх минут ожидания. Страница старая —
// отсчёт и переход; страница новая, а окно старое — отсчёт и перезапуск окна. Каждую просьбу страница
// выполняет один раз (screen.js scrPoll): окно, которое не обновилось, пробует снова только по новому нажатию.
function updNow() {
  if (updLeft || renewErr) return;
  updForce = true;
  if (hostOld() && window.qoldauRenew) {
    updCountdown(() => { const b = $('.page-bar'); if (b) b.remove(); checkHost('force'); }, 30,
      n => `Директор обновляет программу. Через ${n} сек. окно Qoldau перезапустится: допиши и сохрани то, что пишешь.`);
    return;
  }
  checkVersion();
}
setInterval(() => { if (updPending || Date.now() - verCheckedAt > 60000) checkVersion(); }, 5000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) checkVersion(); });

// ---------- общие куски ----------
const slot = k => S.meta.slots.find(s => s.key === k);
const uname = id => (S.meta.users.find(u => u.id === id) || {}).label || 'не назначен';
const ulabel = u => `${esc(u.label)}${u.name && u.label.indexOf(u.name) < 0 ? `<br><span class="sub">${esc(u.name)}</span>` : ''}`;
const uopt = u => esc(u.label) + (u.name && u.label.indexOf(u.name) < 0 ? ' — ' + esc(u.name) : '');
const roleOf = id => (S.meta.users.find(u => u.id === id) || {}).role;

function dlTag(s) {
  if (s.days_left == null) return '';
  const d = s.days_left;
  if (d < 0) return `<span class="tag bad">просрочено на ${days(-d)}</span>`;
  if (d === 0) return `<span class="tag bad">срок сегодня</span>`;
  if (d <= 3) return `<span class="tag warn">осталось ${days(d)}</span>`;
  return `<span class="tag">до ${fd(s.deadline)}</span>`;
}
const lvl = s => s.days_left == null ? '' : s.days_left < 0 ? 'bad' : s.days_left <= 3 ? 'warn' : 'ok';
const urgency = s => s.days_left == null ? 9999 : s.days_left;

const FILTERS = [['all', 'Все'], ['bad', 'Просрочено'], ['soon', 'Срок ≤3 дн'], ['forgot', 'Забытые'], ['new', 'Новые']];
const fltFn = { all: () => true, bad: s => s.days_left != null && s.days_left < 0, soon: s => s.days_left != null && s.days_left >= 0 && s.days_left <= 3, new: s => s.days <= 1, forgot: s => s.forgotten };
function filterBar() {
  return `<div class="row"><div class="filters">${FILTERS.map(([k, t]) => `<button data-flt="${k}" class="${S.flt === k ? 'on' : ''}">${t}</button>`).join('')}</div>
    <input type="search" id="q" placeholder="Поиск по имени" value="${esc(S.q)}" style="width:220px" autocomplete="off"></div>`;
}
function bindFilters(rerender) {
  $$('[data-flt]').forEach(b => b.onclick = () => { S.flt = b.dataset.flt; rerender(); });
  const q = $('#q');
  if (q) q.oninput = () => { S.q = q.value; const pos = q.selectionStart; rerender(); const n = $('#q'); n.focus(); n.setSelectionRange(pos, pos); };
}
// поиск по имени: слова в любом порядке («Али Аружан» найдёт и «Аружан Али»), большие и маленькие буквы
// одинаковы, казахские буквы как русские
const qNorm = s => String(s || '').toLowerCase().replace(/ё/g, 'е').replace(/[әғқңөұүһі]/g, c => ({ ә: 'а', ғ: 'г', қ: 'к', ң: 'н', ө: 'о', ұ: 'у', ү: 'у', һ: 'х', і: 'и' })[c]);
const nameHas = (name, q) => { const n = qNorm(name); return qNorm(q).split(/\s+/).filter(Boolean).every(w => n.includes(w)); };
const applyFilters = list => list.filter(fltFn[S.flt] || fltFn.all).filter(s => !S.q || nameHas(s.name, S.q));

function studentCard(s, opts = {}) {
  const need = S.meta.slots.filter(x => x.stage === 0 && x.required && (!x.cond || s[x.cond]));
  const have = need.filter(x => s.slots.includes(x.key)).length;
  const isNew = s.days <= 1 && s.days_left == null;
  return `<div class="card ${lvl(s) || (isNew ? 'new' : '')}${s.forgotten ? ' forgot' : ''}" data-open="${s.id}">
    <b>${esc(s.name)}</b><span class="u">${esc(s.inv_univ || s.university || '—')}</span>
    <div class="m"><span>${opts.stageText || (s.days ? `у тебя ${days(s.days)}` : 'пришёл сегодня')}</span>${dlTag(s)}</div>
    ${opts.owner ? `<div class="m"><span>${esc(uname(s.owner_id))}</span>${s.stage === 0 ? `<span>док. ${have}/${need.length}</span>` : ''}</div>` : ''}
    ${s.stage === 0 && !opts.owner ? `<div class="m"><span>документы ${have} из ${need.length}</span></div><div class="meter"><i style="width:${need.length ? have / need.length * 100 : 0}%"></i></div>` : ''}
    ${s.stage === 1 && s.sub === 3 ? `<div class="m"><span class="tag ${s.slots.includes('adm') ? 'ok' : ''}">приглашение</span><span class="tag ${s.slots.includes('jw') ? 'ok' : ''}">JW202</span><span class="tag ${s.checks.achk ? 'ok' : ''}">проверено</span></div>` : ''}
    ${s.pay ? `<div class="m">${s.debt ? `<span class="tag ${PAY_TAG[s.pay] || ''}" title="Долг по договору">долг ${money(s.debt)}</span>` : payTag(s.pay)}</div>` : ''}
${s.refund ? `<div class="m"><span class="tag bad">${s.refund === 'new' ? 'отказ: ждёт юриста' : 'отказ: у юриста'}</span></div>` : ''}
    ${s.ret_pending ? '<div class="m"><span class="tag warn">ждёт ответа на возврат</span></div>' : ''}
    ${s.forgotten ? `<div class="m"><span class="tag bad" title="По студенту ничего не делали: ни документов, ни комментариев, ни изменений">забыт: ${days(s.idle)} без действий</span></div>` : ''}
  </div>`;
}
function bindOpen(root = document) { $$('[data-open]', root).forEach(c => c.onclick = () => openStudent(+c.dataset.open)); }

// ---------- возвраты: отказ студента и возврат денег ведёт юрист (refunds.go) ----------
// Юрист, директор и администратор: кто ждёт юриста, кто в работе, чем закончились прошлые.
async function viewRefunds() {
  const d = await api('GET', '/api/refunds');
  const me = S.me, lawyer = me.role === 'lawyer', isDir = fullRole(me.role);
  setBadge('refunds', d.open.filter(c => c.status === 'new').length);
  const wait = d.open.filter(c => c.status === 'new'), work = d.open.filter(c => c.status === 'work');
  const row = c => {
    const mine = lawyer && (!c.lawyer_id || c.lawyer_id === me.id);
    const btns = c.status === 'new' && lawyer ? `<button class="btn sm p" data-rtake="${c.id}">Взять</button>`
      : (c.status === 'new' || c.status === 'work') && (mine || isDir) ? `<button class="btn sm bad" data-rdone="${c.id}">Возврат оформлен</button><button class="btn sm" data-rstay="${c.id}">Студент остался</button>` : '';
    return `<div class="rp-r rf-row"><span style="flex:1;min-width:0"><a href="#" data-open="${c.student_id}"><b>${esc(c.student)}</b></a>
      <span class="sub">${esc(S.meta.stages[c.stage] || '')}${c.archived ? ' · в архиве' : ''}</span><br>
      ${c.reason ? esc(c.reason) + '<br>' : ''}<span class="sub">отправил ${esc(c.sent_by || '—')} · ${fdt(c.created_at)}${c.lawyer ? ' · юрист ' + esc(c.lawyer) : ''}${c.closed_at ? ' · закрыт ' + fdt(c.closed_at) : ''}</span>
      ${c.note ? `<br><span class="sub">Итог: ${esc(c.note)}</span>` : ''}</span>
      <span class="row" style="gap:6px;flex:none">${c.closed_at ? `<span class="tag ${c.status === 'done' ? 'bad' : 'ok'}">${esc(d.names[c.status])}</span>` : btns}</span></div>`;
  };
  const block = (title, l, empty) => `<div class="panel"><h3>${title} <span class="sub">${l.length}</span></h3>${l.map(row).join('') || `<p class="sub">${empty}</p>`}</div>`;
  $('#main').innerHTML = `<div class="bar"><div><h1>Возвраты</h1><p class="sub">Студенты, которые отказываются. Отправить юристу можно из карточки студента; юрист может взять студента и сам.</p></div></div>
    ${block('Ждут юриста', wait, 'Никто не ждёт')}${block('У юриста', work, 'Сейчас возвратов в работе нет')}${block('Закрытые', d.closed, 'Пока ни одного')}`;
  bindOpen($('#main'));
  $$('[data-open]', $('#main')).forEach(a => a.addEventListener('click', e => e.preventDefault()));
  $$('[data-rtake]').forEach(b => b.onclick = run(async () => { await api('POST', `/api/refunds/${b.dataset.rtake}/take`); toast('Возврат у тебя'); viewRefunds(); }));
  const close = (attr, result) => $$(`[${attr}]`).forEach(b => b.onclick = run(async () => {
    const note = prompt(result === 'done' ? 'Возврат оформлен. Коротко: сумма и условия. Директору придёт задача внести возврат денег в «Продажи», студент уйдёт в архив.' : 'Студент остался. Коротко: о чём договорились?', '');
    if (note === null) return;
    await api('POST', `/api/refunds/${b.getAttribute(attr)}/close`, { result, note });
    toast(result === 'done' ? 'Возврат оформлен, студент в архиве' : 'Студент остался'); viewRefunds();
  }));
  close('data-rdone', 'done');
  close('data-rstay', 'stay');
}

// ---------- мои студенты ----------
async function viewMine() {
  const [list, rets] = await Promise.all([api('GET', '/api/students?scope=mine'), api('GET', '/api/returns')]);
  S.returns = rets;
  const role = S.me.role, myStages = (S.meta.roleStages || {})[role] || [S.meta.stageRole.indexOf(role)], stage = myStages[0];
  // визовый отдел ведёт два этапа — «Виза» и «Билеты и вылет»: колонки обоих этапов подряд
  const cols = myStages.length > 1 ? myStages.flatMap(st => S.meta.cols[st] ? S.meta.cols[st].map((c, k) => ({ ...c, st, k, title: `${S.meta.stages[st]}: ${c.title}` }))
    : [{ title: S.meta.stages[st], hint: st === 3 ? 'Билеты, группа вылета, рейс' : '', st, k: -1 }]) : S.meta.cols[stage];
  setBadge('mine', list.filter(fltFn.bad).length);
  const draw = () => {
    const L = applyFilters(list).sort((a, b) => urgency(a) - urgency(b) || b.id - a.id);
    const inc = rets.filter(r => r.incoming), out = rets.filter(r => r.mine);
    $('#main').innerHTML = `
      ${inc.map(r => `<div class="banner warn"><b>«${esc(r.from)}» просит вернуть тебе студента ${esc(r.student)}</b><br>Причина: ${esc(r.reason)}
        <div class="row" style="margin-top:8px"><button class="btn ok sm" data-ret="${r.id}" data-a="approve">Принять, студент вернётся ко мне</button><button class="btn sm" data-ret="${r.id}" data-a="reject">Отклонить</button><button class="btn sm" data-open="${r.student_id}">Открыть студента</button></div></div>`).join('')}
      ${out.map(r => `<div class="banner">Ты попросил(а) «${esc(r.to)}» принять обратно студента <b>${esc(r.student)}</b>. Ждём ответа. <button class="btn sm" data-ret="${r.id}" data-a="cancel">Отменить</button></div>`).join('')}
      ${list.some(fltFn.forgot) ? `<div class="banner bad"><b>Забытые студенты: ${list.filter(fltFn.forgot).length}.</b> По ним давно ничего не делали, директор это видит. Открой каждого и сделай следующий шаг или напиши комментарий. <button class="btn sm" data-flt="forgot">Показать их</button></div>` : ''}
      ${role === 'docs' ? `<div style="margin-bottom:12px"><button class="btn p" id="addSt">+ Добавить студента</button></div>` : ''}
      <div class="bar"><div><h1>Мои студенты</h1><p class="sub">${L.length} из ${list.length} · просрочено ${list.filter(fltFn.bad).length}</p></div>${filterBar()}</div>
      ${cols ? `<div class="kb">${cols.map((c, k) => { const C = L.filter(s => c.st !== undefined ? s.stage === c.st && (c.k < 0 || s.sub === c.k) : s.sub === k); return `<div class="col"><h3><span>${esc(c.title)}<small>${esc(c.hint)}</small></span><span>${C.length}</span></h3>${C.map(s => studentCard(s)).join('') || '<p class="sub">Пусто</p>'}</div>`; }).join('')}</div>`
        : `<div class="cards">${L.map(s => studentCard(s, stage === 4 ? { stageText: `учится ${since(s.days)}` } : {})).join('') || '<p class="sub">У тебя пока нет студентов</p>'}</div>`}`;
    bindFilters(draw); bindOpen();
    $$('[data-ret]').forEach(b => b.onclick = run(async () => { await api('POST', `/api/returns/${b.dataset.ret}/${b.dataset.a}`); toast({ approve: 'Студент вернулся к тебе', reject: 'Возврат отклонён', cancel: 'Запрос отменён' }[b.dataset.a]); render(); }));
    if ($('#addSt')) $('#addSt').onclick = () => addStudentForm();
  };
  draw();
  firstPing();
}

function studentFields(s = {}, withFlags = true) {
  const f = (n, t, type = 'text', ph = '') => `<label class="f">${t}<input type="${type}" name="${n}" value="${esc(s[n] || '')}" placeholder="${ph}"></label>`;
  return `<div class="grid2">${f('name', 'Имя и фамилия студента *', 'text', 'Имя Фамилия')}${f('phone', 'Номер студента', 'tel', '+7 7__ ___ __ __')}
    ${f('mother_name', 'Как зовут маму')}${f('mother_phone', 'Номер мамы', 'tel', '+7 7__ ___ __ __')}
    ${f('father_name', 'Как зовут отца')}${f('father_phone', 'Номер отца', 'tel', '+7 7__ ___ __ __')}
    ${f('university', 'Вуз, куда хочет', 'text', 'Например: Пекинский ун-т')}${f('city', 'Город вуза', 'text', 'Например: Ухань')}
    ${f('program', 'Программа', 'text', 'Языковой, бакалавриат, магистратура…')}${f('intake', 'Набор', 'text', 'Например: сентябрь 2027')}
    ${f('manager', 'Продажник')}</div>
    <label class="f" style="margin-top:10px">Пожелание студента (необязательно)<input type="text" name="wish" value="${esc(s.wish || '')}" placeholder="Например: общежитие на 2 человека"></label>
    ${withFlags ? `<label class="chk"><input type="checkbox" name="kandas" ${s.kandas ? 'checked' : ''}> Студент кандас (нужна прописка в Китае)</label>
    <label class="chk"><input type="checkbox" name="minor" ${s.minor ? 'checked' : ''}> Студенту нет 18 лет (нужны удостоверения мамы и папы)</label>
    <label class="chk"><input type="checkbox" name="school" ${s.school ? 'checked' : ''}> Студент ещё учится в школе (нужны справка из школы и табель за 11 класс)</label>` : ''}`;
}
function readStudentForm(form) {
  const f = new FormData(form), o = {};
  ['name', 'phone', 'mother_name', 'mother_phone', 'father_name', 'father_phone', 'university', 'city', 'program', 'intake', 'manager', 'wish'].forEach(k => { if (f.has(k)) o[k] = f.get(k); });
  if (form.kandas) o.kandas = form.kandas.checked;
  if (form.minor) o.minor = form.minor.checked;
  if (form.school) o.school = form.school.checked;
  return o;
}

function addStudentForm() {
  const isDir = fullRole(S.me.role);
  const users = S.meta.users.filter(u => u.active && !fullRole(u.role));
  modal(`<h2>Новый студент</h2><form id="nf">${studentFields()}
    ${isDir ? `<div class="grid2" style="margin-top:10px"><label class="f">Этап<select name="stage">${S.meta.stages.map((t, i) => `<option value="${i}">${t}</option>`).join('')}</select></label>
      <label class="f">Ответственный<select name="owner"><option value="">автоматически</option>${users.map(u => `<option value="${u.id}">${uopt(u)}</option>`).join('')}</select></label></div>
      <p class="sub">Этап нужен, чтобы перенести студентов, которые уже в работе.</p>` : `<p class="sub">Документы загрузишь в карточке студента. Срок на сбор: ${S.meta.limits.dl_docs} рабочих дней.</p>`}
    <div class="row" style="margin-top:12px"><button class="btn p">Добавить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    el.parentElement.firstElementChild.style.width = 'min(760px,100%)';
    $('#nf', el).onsubmit = run(async e => {
      e.preventDefault();
      const o = readStudentForm(e.target);
      if (isDir) { o.stage = +e.target.stage.value; if (e.target.owner.value) o.owner_id = +e.target.owner.value; }
      const r = await api('POST', '/api/students', o);
      close(); toast('Студент добавлен'); render(); openStudent(r.id);
    });
  });
}

// ---------- собранные (Бота) ----------
async function viewCollected() {
  const list = await api('GET', '/api/students?scope=collected');
  const draw = () => {
    const L = list.filter(s => !S.q || s.name.toLowerCase().includes(S.q.toLowerCase()));
    $('#main').innerHTML = `<div class="bar"><div><h1>Собранные</h1><p class="sub">Кого ты уже собрал и передал дальше</p></div>
      <input type="search" id="q" placeholder="Поиск по имени" value="${esc(S.q)}" style="width:220px" autocomplete="off"></div>
      <div class="tablewrap"><table><tr><th>Студент</th><th>Вуз</th><th>Обновлён</th></tr>
      ${L.map(s => `<tr class="click" data-open="${s.id}"><td>${esc(s.name)}</td><td>${esc(s.university)}</td><td>${fdt(s.updated_at)}</td></tr>`).join('') || '<tr><td colspan="3" class="sub">Пока пусто</td></tr>'}</table></div>`;
    bindFilters(draw); bindOpen();
  };
  draw();
}

// ---------- карточка студента ----------
// Карточка открывается отдельным окном: слева коротко о студенте, справа вкладки.
async function openStudent(id) {
  if (S.open !== id) { S.tab = ''; S.cpos = null; }
  S.open = id;
  let ov = $('.ov');
  if (!ov) {
    ov = document.createElement('div');
    ov.className = 'ov';
    ov.innerHTML = '<div class="cwin" role="dialog" aria-label="Карточка студента"><div class="ctb"><div class="t"><span class="ico"></span>Карточка студента</div></div><p class="sub" style="padding:18px">Загрузка…</p></div>';
    document.body.appendChild(ov);
    ov.addEventListener('mousedown', e => { if (e.target === ov) closeStudent(); });
  }
  const d = await api('GET', '/api/students/' + id).catch(e => { toast(e.message, true); closeStudent(); });
  if (!d) return;
  S.card = d;
  drawCard();
}
function closeStudent() { $$('.ov').forEach(x => x.remove()); S.open = null; S.card = null; render(); }
document.addEventListener('keydown', e => { if (e.key === 'Escape' && $('.ov') && !$('.modal')) closeStudent(); });

// документ студента: приглашение и JW202 — только выбранной заявки в вуз, у других заявок они в «Заявках в вузы»
const stDoc = (d, x) => !x.app || x.app === d.chosen_app;
function docBlock(d, keys, canUp, opts = {}) {
  const st = d.student;
  return keys.map(k => {
    const sl = slot(k); if (!sl) return '';
    const vs = d.docs.filter(x => x.slot === k && stDoc(d, x));
    const last = vs[0];
    const needed = sl.required && (!sl.cond || st[sl.cond]);
    const ext = last ? (last.name.split('.').pop() || '').slice(0, 4).toUpperCase() : '';
    return `<div class="doc"><span class="fi ${last ? '' : needed && opts.markNeed ? 'need' : 'no'}">${last ? esc(ext || 'ФАЙЛ') : '—'}</span>
      <span><b>${esc(sl.title)}</b>${needed ? '' : ' <span class="tag">необязательно</span>'}<br><span class="sub">${last ? `<a href="#" data-view="${last.id}">${esc(last.name)}</a>${opts.del ? ` · <a href="#" data-docdel="${last.id}" style="color:var(--bad)">Удалить</a>` : ''} · версия ${last.version} · ${esc(last.by)}, ${fdt(last.at)}` : esc(sl.desc)}</span></span>
      ${canUp ? `<label class="btn sm upl">${last ? 'Новая версия' : 'Загрузить'}<input type="file" data-up="${k}" accept=".pdf,.jpg,.jpeg,.png,.webp,.gif,.mp4,.mov,.webm"></label>` : '<span></span>'}
      ${vs.length > 1 ? `<div class="vers">Старые версии: ${vs.slice(1).map(v => `<a href="#" data-view="${v.id}">v${v.version} (${fd(v.at)})</a>`).join('')}</div>` : ''}
      <div class="vers prog" data-prog="${k}"></div></div>`;
  }).join('');
}

// ---------- просмотр документов ----------
// Сотрудник только смотрит документ внутри программы: без скачивания и печати, с водяным знаком.
// Фото сервер присылает уже с впечатанным знаком, на PDF и видео знак рисуется поверх.
const docKind = mt => /^image\/(jpeg|png|gif|webp)/.test(mt) ? 'image' : /^application\/pdf/.test(mt) ? 'pdf' : /^video\//.test(mt) ? 'video' : 'other';
function wmLine() {
  const lb = S.meta.roles[S.me.role] || '';
  return `${S.me.name}${lb && lb !== S.me.name ? ' · ' + lb : ''} · ${new Date().toLocaleString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })}`;
}
function drawWM(ctx, w, h, text) {
  ctx.save();
  const size = Math.max(14, Math.round(w / 32));
  ctx.font = `bold ${size}px sans-serif`;
  ctx.translate(w / 2, h / 2); ctx.rotate(-Math.PI / 7); ctx.translate(-w, -h);
  const tw = ctx.measureText(text).width + size * 3;
  for (let y = 0, row = 0; y < h * 2; y += size * 4, row++) {
    for (let x = (row % 2) * tw / 2 - tw; x < w * 2; x += tw) {
      ctx.fillStyle = 'rgba(255,255,255,.35)'; ctx.fillText(text, x + 1, y + 1);
      ctx.fillStyle = 'rgba(0,0,0,.22)'; ctx.fillText(text, x, y);
    }
  }
  ctx.restore();
}
let pdfjsLib = null;
async function viewDoc(id) {
  const isDir = fullRole(S.me.role);
  const doc = S.card.docs.find(x => x.id === id); if (!doc) return;
  const sl = slot(doc.slot), kind = docKind(doc.mime), url = '/api/docs/' + id;
  const v = document.createElement('div');
  v.className = 'viewer';
  v.innerHTML = `<div class="vh"><div><b>${esc(sl ? sl.title : doc.name)}</b> <span class="sub">${esc(doc.name)} · версия ${doc.version}</span></div>
    <div class="row">${isDir ? `<a class="btn" href="${url}?dl=1">Скачать</a>` : '<span class="sub">Только просмотр. Скачивание и печать отключены.</span>'}<button class="btn" data-x>✕ Закрыть</button></div></div>
    <div class="vb"><p class="sub" style="color:#ccc">Загрузка…</p></div>`;
  document.body.appendChild(v);
  const close = () => { v.remove(); document.removeEventListener('keydown', esc1, true); };
  const esc1 = e => { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
  document.addEventListener('keydown', esc1, true);
  v.querySelector('[data-x]').onclick = close;
  v.addEventListener('contextmenu', e => { if (!isDir) e.preventDefault(); });
  v.addEventListener('dragstart', e => { if (!isDir) e.preventDefault(); });
  const body = v.querySelector('.vb');
  const wm = isDir ? '' : wmLine();
  const overlay = () => {
    if (!wm) return;
    const c = document.createElement('canvas'); c.width = 900; c.height = 500;
    drawWM(c.getContext('2d'), c.width, c.height, wm);
    const o = document.createElement('div'); o.className = 'wm'; o.style.backgroundImage = `url(${c.toDataURL()})`;
    body.appendChild(o);
  };
  try {
    if (kind === 'image') {
      body.innerHTML = `<img src="${url}" alt="">`; // знак уже впечатан сервером
    } else if (kind === 'video') {
      body.innerHTML = `<video src="${url}" controls controlsList="nodownload noremoteplayback" disablePictureInPicture></video>`;
      overlay();
    } else if (kind === 'pdf') {
      if (!pdfjsLib) {
        pdfjsLib = await import('/pdfjs/pdf.min.mjs');
        pdfjsLib.GlobalWorkerOptions.workerSrc = '/pdfjs/pdf.worker.min.mjs';
      }
      const r = await fetch(url, { credentials: 'same-origin' });
      if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || 'Документ не открылся');
      const pdf = await pdfjsLib.getDocument({ data: await r.arrayBuffer(), cMapUrl: '/pdfjs/cmaps/', cMapPacked: true, standardFontDataUrl: '/pdfjs/standard_fonts/', isEvalSupported: false }).promise;
      body.innerHTML = '';
      const width = Math.min(body.clientWidth - 40, 1100);
      for (let i = 1; i <= pdf.numPages; i++) {
        if (!v.isConnected) return;
        const page = await pdf.getPage(i);
        const vp1 = page.getViewport({ scale: 1 });
        const scale = width / vp1.width, dpr = window.devicePixelRatio || 1;
        const vp = page.getViewport({ scale: scale * dpr });
        const c = document.createElement('canvas');
        c.width = vp.width; c.height = vp.height; c.style.width = (vp.width / dpr) + 'px';
        body.appendChild(c);
        await page.render({ canvasContext: c.getContext('2d'), viewport: vp }).promise;
        if (wm) drawWM(c.getContext('2d'), c.width, c.height, wm);
      }
    } else {
      body.innerHTML = isDir ? '<p style="color:#ddd">Этот формат нельзя посмотреть в программе. Нажми «Скачать».</p>' : '<p style="color:#ddd">Этот формат не открывается в программе. Попроси загрузить PDF или фото.</p>';
    }
  } catch (e) {
    body.innerHTML = `<p style="color:#fbb">${esc(e.message || String(e))}</p>`;
  }
}

function drawCard() {
  const d = S.card, s = d.student, me = S.me, isDir = fullRole(me.role);
  const act = d.can_act, stage = s.stage, myStages = (S.meta.roleStages || {})[me.role] || [S.meta.stageRole.indexOf(me.role)];
  const asOwner = act && (isDir || myStages.includes(stage));
  const canInfo = isDir || d.stud_edit || (me.role === 'docs' && (s.owner_id === me.id || s.collector_id === me.id));
  const bKeys = S.meta.slots.filter(x => x.stage === 0).map(x => x.key).filter(k => { const sl = slot(k); return !sl.cond || s[sl.cond]; });
  let work = '';

  if (asOwner && !s.archived) {
    if (stage === 0) {
      const req = d.required, have = req.filter(k => s.slots.includes(k)).length;
      work = `<h2>Пакет документов · ${have} из ${req.length}</h2>
        <label class="chk"><input type="checkbox" data-flag="kandas" ${s.kandas ? 'checked' : ''}> Кандас (+ прописка в Китае)</label>
        <label class="chk"><input type="checkbox" data-flag="minor" ${s.minor ? 'checked' : ''}> Нет 18 лет (+ удостоверения мамы и папы)</label>
        <label class="chk"><input type="checkbox" data-flag="school" ${s.school ? 'checked' : ''}> Ещё учится в школе (+ справка из школы и табель за 11 класс)</label>
        ${docBlock(d, bKeys, true, { markNeed: true })}`;
    } else if (stage === 1) {
      const cols = S.meta.cols[1];
      const ck = S.meta.checks.filter(c => c.stage === 1 && c.key !== 'achk');
      let body = '';
      // заявки в вузы (apps.go): у каждого вуза свой статус, приглашение и JW202; выбранный вуз идёт на визу
      if (s.sub === 0) body = `<p>Посмотри документы во вкладке «Документы» и возьми студента в работу.</p><button class="btn p" data-sub="1">Взять в работу</button>`;
      else if (s.sub === 1) body = `<p>Добавь вузы в «Заявки в вузы» ниже, подготовь и отправь заявки.${s.university ? ` Пожелание студента: <b>${esc(s.university)}</b>.` : ''}</p>
        ${ck.map(c => `<label class="chk"><input type="checkbox" data-ck="${c.key}" ${s.checks[c.key] ? 'checked' : ''}> ${esc(c.title)}</label>`).join('')}
        <div class="row" style="margin-top:10px"><button class="btn p" data-sub="2" ${ck.every(c => s.checks[c.key]) ? '' : 'disabled'}>Подала документы в вузы</button></div>
        ${ck.every(c => s.checks[c.key]) ? '' : '<p class="sub">Отметь все пункты, и кнопка станет активной.</p>'}`;
      else if (s.sub === 2) body = `<p>Заявки отправлены. Отмечай ответы вузов в «Заявках в вузы». Когда придёт приглашение, нажми кнопку ниже.</p><div class="row" style="margin-top:10px"><button class="btn p" data-sub="3">Пришло приглашение</button></div>`;
      else body = `<p>Выбери вуз, куда едет студент, прикрепи к нему приглашение и JW202, проверь и отправь дальше.</p>
        <label class="chk"><input type="checkbox" data-ck="achk" ${s.checks.achk ? 'checked' : ''}> ${esc(S.meta.checks.find(c => c.key === 'achk').title)}</label>`;
      work = `<h2>Подача в вузы</h2><div class="steps">${cols.map((c, i) => `<span class="${i === s.sub ? 'on' : i < s.sub ? 'done' : ''}">${esc(c.title)}</span>`).join('')}</div>${body}
        ${s.sub > 0 ? `<div class="row" style="margin-top:10px"><button class="btn sm" data-sub="${s.sub - 1}">← Назад в «${esc(cols[s.sub - 1].title)}»</button></div>` : ''}
        ${appsBlock(d)}${noteBlock(d)}`;
    } else if (stage === 2) {
      const cols = S.meta.cols[2];
      const hints = ['Проверь приглашение и JW202 во вкладке «Документы» и возьми студента в работу.', 'Собери то, чего не хватает для визы: анкета, фото, запись.', 'Анкета подана онлайн. Когда назначат дату, переходи к офлайн-подаче.', 'Документы сданы в визовый центр. Ждём визу.', 'Загрузи скан визы, проверь данные и отправь дальше.'];
      work = `<h2>Виза</h2><div class="steps">${cols.map((c, i) => `<span class="${i === s.sub ? 'on' : i < s.sub ? 'done' : ''}">${esc(c.title)}</span>`).join('')}</div>
        <p>${hints[s.sub] || ''}</p>${invView(s)}
        ${docBlock(d, ['v0', 'v1', 'v2', 'v3', 'v4', 'vx'], true, { markNeed: s.sub === 4 })}
        <div class="row" style="margin-top:10px">${s.sub > 0 ? `<button class="btn" data-sub="${s.sub - 1}">← Назад</button>` : ''}${s.sub < cols.length - 1 ? `<button class="btn p" data-sub="${s.sub + 1}">Дальше: «${esc(cols[s.sub + 1].title)}» →</button>` : ''}</div>`;
    } else if (stage === 3) {
      const ck = S.meta.checks.filter(c => c.stage === 3);
      work = `<h2>Чек-лист вылета</h2>${invView(s)}
        ${docBlock(d, ['tk'], true, { markNeed: true })}
        <label class="f" style="margin:10px 0">Рейс (номер, дата, время)<input type="text" id="flight" value="${esc(s.flight)}" placeholder="Например: CZ 6014, 27.02.2027 23:40"></label>
        ${ck.map(c => `<label class="chk"><input type="checkbox" data-ck="${c.key}" ${s.checks[c.key] ? 'checked' : ''}> ${esc(c.title)}</label>`).join('')}
        ${d.group ? `<p>Группа вылета: <b>${esc(d.group)}</b></p>` : '<p class="sub">Студент пока не в группе вылета. Группы собираются во вкладке «Группы вылета».</p>'}`;
    } else if (stage === 4) {
      work = `<h2>Учится</h2>${invView(s)}<p>Когда студент закончит учёбу, отметь результат. Студент уйдёт в архив.</p>
        <div class="row"><button class="btn ok" data-grad="1">Окончил</button><button class="btn" data-grad="0">Не окончил</button></div>`;
    }
  } else if (me.role === 'docs' && !isDir) {
    work = `<h2>Документы</h2><p class="sub">Студент уже передан дальше. Можно загрузить новую версию документа.</p>${docBlock(d, bKeys, true)}`;
  }
  if (s.archived) work = `<div class="banner">Студент в архиве: ${s.graduated === 1 ? 'окончил учёбу' : s.graduated === 0 ? 'не окончил учёбу' : 'закрыт'}.
    ${isDir || s.owner_id === me.id ? `<button class="btn sm" data-grad="null">Вернуть в работу</button>` : ''}</div>`;

  const actions = asOwner && !s.archived && stage < 4 ? `<div class="panel" style="margin-top:14px">
      ${s.ret_pending ? '<p class="sub">Ждём ответа на запрос о возврате.</p>' : ''}
      <div class="row"><button class="btn p" id="doneBtn" ${d.done_block ? 'disabled' : ''}>${stage === 3 ? 'Готово, студент улетел' : stage === 0 ? 'Готово, отправить пакет дальше' : 'Готово, передать дальше'}${d.next_name && d.next_name !== 'не назначен' && isDir ? ': ' + esc(d.next_name) : ''}</button>
      ${d.can_return ? `<button class="btn" id="retBtn">Вернуть: ${esc(d.return_to)}</button>` : ''}</div>
      ${d.done_block ? `<p class="sub" style="margin:6px 0 0">${esc(d.done_block)}</p>` : ''}</div>` : '';

  // отказ и возврат денег ведёт юрист (refunds.go): открытый — плашка и кнопки юриста; иначе — «Отправить юристу»
  const rf = d.refund || {}, rc = rf.case;
  const refundBox = rc ? `<div class="banner" style="border-color:var(--bad);margin-bottom:12px"><b>${rc.status === 'new' ? 'Отказ: ждёт юриста' : 'Отказ: у юриста' + (rc.lawyer ? ' — ' + esc(rc.lawyer) : '')}</b>${rc.reason ? ` · ${esc(rc.reason)}` : ''}
      <br><span class="sub">отправил ${esc(rc.sent_by || '—')} · ${fdt(rc.created_at)}</span>
      ${rf.can_take || rf.can_close ? `<div class="row" style="margin-top:8px">${rf.can_take ? '<button class="btn p" id="rfTake">Взять на возврат</button>' : ''}${rf.can_close ? '<button class="btn bad" id="rfDone">Возврат оформлен</button><button class="btn" id="rfStay">Студент остался</button>' : ''}</div>` : ''}</div>`
    : rf.can_send ? `<div class="row" style="margin:0 0 12px"><button class="btn sm bad" id="rfSend">${me.role === 'lawyer' ? 'Взять на возврат' : 'Отправить юристу: отказ, возврат денег'}</button></div>` : '';

  const dirCtl = isDir ? `<div class="panel"><b>Управление (видит только директор)</b>
      <div class="grid2" style="margin-top:8px"><label class="f">Этап<select id="mvStage">${S.meta.stages.map((t, i) => `<option value="${i}" ${i === stage ? 'selected' : ''}>${t}</option>`).join('')}</select></label>
      <label class="f">Колонка<select id="mvSub"></select></label>
      <label class="f">Ответственный<select id="mvOwner"><option value="">не назначен</option>${S.meta.users.filter(u => u.active && !fullRole(u.role)).map(u => `<option value="${u.id}" ${u.id === s.owner_id ? 'selected' : ''}>${uopt(u)}</option>`).join('')}</select></label></div>
      <div class="grid2" style="margin-top:8px"><label class="f">Сумма договора, ₸<input type="number" id="dPrice" min="0" step="1" value="${s.price || ''}" placeholder="видит только директор" ${d.deals && d.deals.length ? 'disabled title="Считается по сделкам: вкладка «Договор и оплаты»"' : ''}></label>
      <label class="f">Заметка директора<input type="text" id="dNote" value="${esc(s.dir_note || '')}" placeholder="видит только директор"></label></div>
      <div class="row" style="margin-top:8px"><button class="btn" id="mvBtn">Применить</button><button class="btn" id="dSave">Сохранить сумму и заметку</button><button class="btn bad sm" id="delBtn" style="margin-left:auto">Удалить студента</button></div>
      <p class="sub" style="margin:6px 0 0">Сейчас: ${esc(S.meta.stages[stage])} · ${esc(d.owner_name)} · на этапе ${since(s.days)}${s.deadline ? ' · срок ' + fd(s.deadline) : ''}</p></div>` : '';

  const allKeys =S.meta.slots.map(x => x.key).filter(k => d.docs.some(x => x.slot === k && stDoc(d, x)) || (slot(k).stage === 0 && (!slot(k).cond || s[slot(k).cond])) || (d.up_all && !((d.apps || []).length && ['adm', 'jw'].includes(k))));
  const hasInv = !!(s.inv_no || s.inv_univ || s.inv_arr);

  // вкладки: содержимое всех вкладок в окне сразу, видна одна (формы не теряют введённое при переключении)
  const tabs = [];
  if (refundBox || dirCtl || work || actions) tabs.push(['work', isDir ? 'Этап' : S.meta.stages[stage], `${refundBox}${dirCtl}${work}${actions}`]);
  tabs.push(['info', 'Студент и родители', canInfo ? `<form id="infoF" class="panel">${studentFields(s, false)}<div class="row" style="margin-top:10px"><button class="btn">Сохранить данные</button></div></form>`
    : `<div class="panel grid2">${[['phone', 'Телефон студента', s.phone], ['mother_phone', 'Мама', s.mother_name + (s.mother_phone ? ', ' + s.mother_phone : '')], ['father_phone', 'Отец', s.father_name + (s.father_phone ? ', ' + s.father_phone : '')], ['university', 'Вуз (пожелание)', s.university], ['wish', 'Пожелание', s.wish], ['manager', 'Продажник', s.manager]].filter(([k]) => (d.fields || []).includes(k)).map(([, a, b]) => `<div><span class="sub">${a}</span><br>${esc(b || '—')}</div>`).join('') || '<p class="sub">Данные студента тебе не видны</p>'}</div>`]);
  const appsInWork = asOwner && !s.archived && stage === 1; // заявки уже в работе этапа подачи
  if (d.apps && !appsInWork) tabs.push(['apps', `Заявки в вузы${d.apps.length ? ` <span class="tn">${d.apps.length}</span>` : ''}`, `${appsBlock(d)}${noteBlock(d)}`]);
  if (hasInv && !appsInWork) tabs.push(['inv', 'Приглашение', invView(s) + (d.apps ? '<p class="sub">Это данные выбранного вуза. Меняются они в «Заявках в вузы».</p>' : '')]);
  tabs.push(['docs', 'Документы', `<div class="panel">${d.up_all ? '<p class="sub" style="margin:0 0 8px">Можно прикрепить любой документ или новую версию.</p>' : ''}${docBlock(d, allKeys, !!d.up_all, { del: d.doc_del }) || '<p class="sub">Документов пока нет</p>'}</div>`]);
  tabs.push(['notes', `Комментарии${d.comments.length ? ` <span class="tn">${d.comments.length}</span>` : ''}`, `${d.view_only ? '' : `<form id="cmF" style="margin:6px 0 12px"><textarea name="t" placeholder="Что сделано по студенту, что дальше: увидят коллеги"></textarea><button class="btn" style="margin-top:6px">Отправить</button></form>`}
    ${d.comments.map(c => `<div class="cm"><span class="sub">${esc(c.who)} · ${fdt(c.at)}</span><p>${esc(c.text)}</p></div>`).join('') || '<p class="sub">Пока нет комментариев</p>'}`]);
  if (d.deals) tabs.push(['money', `Договор и оплаты${d.deals.length ? ` <span class="tn">${d.deals.length}</span>` : ''}`, `<div class="panel"><div class="row"><b>Сделки клиента</b>${isDir ? '<button class="btn sm" id="dNew" style="margin-left:auto">+ Сделка</button>' : ''}</div>
    ${d.deals.length ? `<table style="margin-top:8px"><tr><th>Дата</th><th>Программа</th><th class="n">Сумма</th><th class="n">Оплачено</th><th class="n">Долг</th><th>Статус</th></tr>
    ${d.deals.map(x => `<tr ${isDir ? `data-deal="${x.id}" style="cursor:pointer"` : ''}><td>${fd(x.date) || '—'}${x.contract_no ? ` <span class="sub">№${esc(x.contract_no)}</span>` : ''}</td><td>${esc(x.program || '—')}</td><td class="n">${money(x.amount)}</td><td class="n">${money(x.paid)}</td>
      <td class="n">${x.left ? money(x.left) : '—'}${x.overdue ? ` <span class="tag bad">просрочка ${days(x.overdue)}</span>` : x.next_due ? `<br><span class="sub">следующая до ${fd(x.next_due)}</span>` : ''}</td><td>${payTag(x.status)}</td></tr>`).join('')}</table>`
    : '<p class="sub">Сделка не связана. Создай её здесь или свяжи в «Продажах».</p>'}</div>`]);
  if (isDir && d.history) tabs.push(['hist', 'История', d.history.map(h => `<div class="cm"><span class="sub">${fdt(h.at)} · ${esc(h.who)}</span><p>${esc(h.text)}</p></div>`).join('') || '<p class="sub">Пусто</p>']);
  if (!tabs.some(t => t[0] === S.tab)) S.tab = tabs[0][0];

  // слева: главное о студенте и, у директора, путь по этапам
  const info = [['Телефон', s.phone], ['Вуз', [s.inv_univ || s.university, s.city].filter(Boolean).join(' · ')], ['Программа', [s.program, s.intake].filter(Boolean).join(' · ')], ['Продажник', s.manager], ['Договор', s.contract_no ? `№ ${s.contract_no}${s.contract_date ? ' от ' + fd(s.contract_date) : ''}` : ''],
    ...(!isDir && moneyOK() ? [['Сумма договора', s.price ? money(s.price) : ''], ['Долг по договору', debtText(d.deals || [])]] : []),
    ...(isDir ? [['Сейчас ведёт', d.owner_name], ['Сумма договора', s.price ? money(s.price) : ''], ['Долг по договору', debtText(d.deals)], ['Заезд', fd(s.inv_arr)], ['Группа вылета', d.group]] : [])].filter(([, v]) => v);
  const path = isDir && !s.archived ? `<b>Путь студента</b><div class="path">${S.meta.stages.map((t, i) => `<div class="${i < stage ? 'd' : i === stage ? 'c' : 'f'}"><span>${i < stage ? '✓ ' : ''}${esc(t)}</span><span>${i === stage ? since(s.days) : ''}</span></div>`).join('')}</div>` : '';
  const html = `<div class="ctb" id="ctb"><div class="t"><span class="ico"></span>Карточка студента — ${esc(s.name)}</div><button id="closeCard" title="Закрыть (Esc)" aria-label="Закрыть">✕</button></div>
    <div class="cbody"><div class="info"><h1>${esc(s.name)}</h1>
      <div class="row" style="margin-top:6px">${d.view_only ? '<span class="tag">только смотреть</span>' : ''}${s.archived ? '<span class="tag">в архиве</span>' : ''}${!s.archived && (isDir || s.owner_id === me.id) ? `<span class="tag">${isDir ? 'на этапе' : 'у тебя'} ${since(s.days)}</span>` : ''}${s.owner_id === me.id || isDir ? dlTag(s) : ''}${s.ret_pending ? '<span class="tag warn">ждёт ответа на возврат</span>' : ''}</div>
      <dl>${info.map(([a, b]) => `<dt>${a}</dt><dd>${esc(b)}</dd>`).join('')}</dl>${path}</div>
    <div class="cright"><div class="tabs" role="tablist">${tabs.map(([k, t]) => `<button role="tab" data-tab="${k}" aria-selected="${S.tab === k}" class="${S.tab === k ? 'on' : ''}">${t}</button>`).join('')}</div>
      <div class="pane">${tabs.map(([k, , body]) => `<div class="tp" data-tp="${k}" ${S.tab === k ? '' : 'hidden'}>${body}</div>`).join('')}</div></div></div>`;
  const dr = $('.ov .cwin');
  const pane = $('.pane', dr), scroll = pane ? pane.scrollTop : 0;
  dr.innerHTML = html;
  $('.pane', dr).scrollTop = scroll;
  if (S.cpos) dr.style.transform = `translate(${S.cpos.x}px,${S.cpos.y}px)`;
  if (s.ret_pending) $$('[data-sub]', dr).forEach(b => { b.disabled = true; b.title = 'Ждём ответа на возврат'; });
  $$('[data-tab]', dr).forEach(b => b.onclick = () => {
    S.tab = b.dataset.tab;
    $$('[data-tab]', dr).forEach(x => { x.classList.toggle('on', x === b); x.setAttribute('aria-selected', x === b); });
    $$('[data-tp]', dr).forEach(x => { x.hidden = x.dataset.tp !== S.tab; });
    $('.pane', dr).scrollTop = 0;
  });
  dragWindow(dr, $('#ctb', dr));
  bindCard(dr);
  if (isDir) {
    const reload = () => openStudent(s.id);
    $$('[data-deal]', dr).forEach(r => r.onclick = () => dealDialog(+r.dataset.deal, reload));
    if ($('#dNew', dr)) $('#dNew', dr).onclick = () => newDealDialog({ student_id: s.id, client: s.name, phone: s.phone, after: reload });
  }
}

// окно карточки можно сдвинуть за заголовок, как обычное окно Windows
function dragWindow(win, bar) {
  bar.onmousedown = e => {
    if (e.button !== 0 || e.target.closest('button') || matchMedia('(max-width:900px)').matches) return;
    e.preventDefault();
    const p0 = S.cpos || { x: 0, y: 0 }, x0 = e.clientX, y0 = e.clientY;
    const mv = ev => { S.cpos = { x: p0.x + ev.clientX - x0, y: Math.max(-20, p0.y + ev.clientY - y0) }; win.style.transform = `translate(${S.cpos.x}px,${S.cpos.y}px)`; };
    const up = () => { document.removeEventListener('mousemove', mv); document.removeEventListener('mouseup', up); };
    document.addEventListener('mousemove', mv); document.addEventListener('mouseup', up);
  };
}

// ---------- заявки в вузы (apps.go) ----------
// Студента подают сразу в несколько вузов. У каждой заявки свои статус, сроки, приглашение и JW202.
// Выбранный вуз — куда студент едет: его данные в карточке студента, его приглашение и JW202 идут на визу.
const APP_ST = [['prep', 'Готовим'], ['sent', 'Подано'], ['wait', 'Ждём ответ'], ['refused', 'Отказ'], ['invited', 'Приглашение пришло']];
const APP_TAG = { sent: 'warn', wait: 'warn', refused: 'bad', invited: 'ok' };
const appStName = k => (APP_ST.find(x => x[0] === k) || [k, k])[1];
function appsBlock(d) {
  const apps = d.apps || [], edit = d.apps_edit && !d.view_only, choose = d.apps_choose && !d.view_only, t = today();
  const docLine = (a, k) => {
    const vs = d.docs.filter(x => x.slot === k && x.app === a.id), last = vs[0];
    return `<div class="row" style="margin-top:6px;gap:8px;align-items:center"><span class="tag ${last ? 'ok' : ''}">${k === 'adm' ? 'Приглашение' : 'JW202'}</span>
      ${last ? `<a href="#" data-view="${last.id}">${esc(last.name)}</a><span class="sub">версия ${last.version}</span>` : '<span class="sub">не загружено</span>'}
      ${vs.length > 1 ? `<span class="sub">старые: ${vs.slice(1).map(v => `<a href="#" data-view="${v.id}">v${v.version}</a>`).join(' ')}</span>` : ''}
      ${edit ? `<label class="btn sm upl">${last ? 'Новая версия' : 'Загрузить'}<input type="file" data-appup="${k}" data-app="${a.id}" accept=".pdf,.jpg,.jpeg,.png,.webp,.gif"></label>` : ''}
      <span class="sub" data-aprog="${a.id}-${k}"></span></div>`;
  };
  const card = a => {
    const late = a.deadline && a.deadline < t && (a.status === 'prep' || a.status === 'sent');
    const what = [a.program && esc(a.program), a.sent_at && 'подано ' + fd(a.sent_at)].filter(Boolean).join(' · ');
    const inv = [a.inv_no && 'приглашение ' + esc(a.inv_no), a.inv_reg && 'регистрация до ' + fd(a.inv_reg), a.inv_pay && 'оплата до ' + fd(a.inv_pay), a.inv_arr && 'заезд ' + fd(a.inv_arr)].filter(Boolean).join(' · ');
    return `<div class="panel" style="margin-top:8px${a.chosen ? ';border-color:var(--ok)' : ''}">
      <div class="row" style="gap:8px;align-items:center"><b>${esc(a.univ)}</b>${a.chosen ? '<span class="tag ok">выбран</span>' : ''}<span class="tag ${APP_TAG[a.status] || ''}">${esc(appStName(a.status))}</span>
        <span class="row" style="margin-left:auto;gap:6px">${choose && !a.chosen && a.status === 'invited' ? `<button class="btn sm p" data-achoose="${a.id}">Выбрать этот вуз</button>` : ''}${edit ? `<button class="btn sm" data-aedit="${a.id}">Изменить</button><button class="btn sm bad" data-adel="${a.id}">Удалить</button>` : ''}</span></div>
      <div class="sub" style="margin-top:4px">${what || 'программа и дата подачи не указаны'}${a.deadline ? ` · <span class="${late ? 'tag bad' : ''}">срок ${fd(a.deadline)}</span>` : ''}</div>
      ${inv ? `<div style="margin-top:4px">${inv}</div>` : ''}
      ${docLine(a, 'adm')}${docLine(a, 'jw')}
      <div class="sub" style="margin-top:6px">изменил: ${esc(a.updated_by || a.created_by || '—')}, ${fdt(a.updated_at || a.created_at)}</div></div>`;
  };
  const invited = apps.filter(a => a.status === 'invited');
  return `<div style="margin-top:14px"><div class="row" style="align-items:center"><h3 style="margin:0">Заявки в вузы</h3>${edit ? '<button class="btn sm" id="appNew" style="margin-left:auto">+ Заявка</button>' : ''}</div>
    ${apps.length ? apps.map(card).join('') : '<p class="sub">Заявок пока нет. Добавь вузы, куда подаём студента.</p>'}
    ${invited.length > 1 && !apps.some(a => a.chosen) ? '<p class="sub">Приглашений несколько: выбери вуз, куда едет студент. Его данные и документы пойдут на визу.</p>' : ''}</div>`;
}
// закрытая заметка подачи: логины и пароли порталов вузов, почты. Показывается только по кнопке.
function noteBlock(d) {
  if (!d.note_ok) return '';
  return `<div class="panel" style="margin-top:12px"><b>Закрытая заметка подачи</b>
    <p class="sub" style="margin:2px 0 8px">Логины и пароли порталов вузов, почты и другие данные от студента. Видят только подача в вузы, директор и администратор. Каждое открытие записывается в журнал.</p>
    <div id="noteBody">${d.note_set ? '<button class="btn sm" id="noteShow">Показать</button>' : '<span class="sub">Заметки пока нет.</span> <button class="btn sm" id="noteNew">Написать</button>'}</div></div>`;
}
async function appDialog(d, a) {
  const s = d.student, isNew = !a;
  a = a || { status: 'prep' };
  if (!S.partners) S.partners = await api('GET', '/api/partners').catch(() => null);
  const P = S.partners || [];
  const partnerOf = name => P.find(p => p.name.trim().toLowerCase() === String(name || '').trim().toLowerCase());
  const progsOf = name => { const p = partnerOf(name); return p ? String(p.programs || '').split(/\n|,|;/).map(x => x.trim()).filter(Boolean) : []; };
  const f = (n, t, type = 'text', ph = '') => `<label class="f">${t}<input type="${type}" name="${n}" value="${esc(a[n] || '')}" placeholder="${ph}"${n === 'univ' ? ' list="apUnivs" required' : n === 'program' ? ' list="apProgs"' : ''}></label>`;
  modal(`<h2>${isNew ? 'Новая заявка в вуз' : 'Заявка в вуз: ' + esc(a.univ)}</h2><form id="apF">
    <div class="grid2">${f('univ', 'Вуз *', 'text', 'Выбери из списка или впиши')}${f('program', 'Программа', 'text', 'Языковой, бакалавриат…')}
    ${f('sent_at', 'Дата подачи', 'date')}${f('deadline', 'Срок подачи', 'date')}
    <label class="f">Статус<select name="status">${APP_ST.map(([k, t]) => `<option value="${k}" ${k === a.status ? 'selected' : ''}>${t}</option>`).join('')}</select></label>
    ${f('inv_no', 'Номер приглашения / JW202', 'text', 'JW202 № ')}${f('inv_reg', 'Регистрация до (срок для тебя)', 'date')}${f('inv_pay', 'Оплата до', 'date')}${f('inv_arr', 'Заезд', 'date')}</div>
    <datalist id="apUnivs">${P.map(p => `<option value="${esc(p.name)}">`).join('')}</datalist><datalist id="apProgs"></datalist>
    <p class="sub">Вуз из «Вузов-партнёров» подставит срок подачи. Когда пришло приглашение, поставь статус «Приглашение пришло». Данные выбранного вуза попадают в карточку студента и идут на визу.</p>
    <div class="row" style="margin-top:10px"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    el.parentElement.firstElementChild.style.width = 'min(760px,100%)';
    const F = $('#apF', el);
    const fillProgs = () => { $('#apProgs', el).innerHTML = progsOf(F.univ.value).map(x => `<option value="${esc(x)}">`).join(''); };
    fillProgs();
    F.univ.onchange = () => { const p = partnerOf(F.univ.value); if (p && p.deadline && !F.deadline.value) F.deadline.value = p.deadline; fillProgs(); };
    F.onsubmit = run(async e => {
      e.preventDefault();
      const o = {};
      ['univ', 'program', 'sent_at', 'deadline', 'status', 'inv_no', 'inv_reg', 'inv_pay', 'inv_arr'].forEach(k => o[k] = F[k].value);
      if (isNew) await api('POST', `/api/students/${s.id}/apps`, o);
      else await api('PATCH', `/api/students/${s.id}/apps/${a.id}`, o);
      close(); await openStudent(s.id); toast('Заявка сохранена');
    });
  });
}
function invView(s) {
  if (!s.inv_univ && !s.inv_no && !s.inv_arr) return '';
  return `<div class="panel grid2">${[['Вуз', s.inv_univ], ['Приглашение', s.inv_no], ['Оплата до', fd(s.inv_pay)], ['Заезд', fd(s.inv_arr)]].map(([a, b]) => `<div><span class="sub">${a}</span><br>${esc(b || '—')}</div>`).join('')}</div>`;
}

function bindCard(dr) {
  const d = S.card, s = d.student, id = s.id;
  const reload = async msg => { if (msg) toast(msg); await openStudent(id); };
  $('#closeCard', dr).onclick = closeStudent;
  $$('[data-view]', dr).forEach(a => a.onclick = e => { e.preventDefault(); viewDoc(+a.dataset.view); });
  $$('[data-up]', dr).forEach(inp => inp.onchange = run(async () => {
    const f = inp.files[0]; if (!f) return;
    const pr = $(`[data-prog="${inp.dataset.up}"]`, dr);
    await upload(id, inp.dataset.up, f, p => { if (pr) pr.textContent = `Загрузка ${p}%…`; });
    await reload('Файл загружен');
  }));
  $$('[data-flag]', dr).forEach(c => c.onchange = run(async () => { await api('PATCH', '/api/students/' + id, { [c.dataset.flag]: c.checked }); await reload(); }));
  // удалить документ — только учётка «Администратор» (то же удаление, что в разделе «Документы»: запись в журнале документа и истории)
  $$('[data-docdel]', dr).forEach(a => a.onclick = run(async e => {
    e.preventDefault();
    const doc = d.docs.find(x => x.id === +a.dataset.docdel);
    if (!confirm(`Удалить документ «${doc ? doc.name : ''}»? Файл удалится насовсем, в истории студента останется запись.`)) return;
    await api('DELETE', '/api/doclib/' + a.dataset.docdel);
    await reload('Документ удалён');
  }));
  $$('[data-ck]', dr).forEach(c => c.onchange = run(async () => { await api('POST', `/api/students/${id}/check`, { key: c.dataset.ck, value: c.checked }); await reload(); }));
  $$('[data-sub]', dr).forEach(b => b.onclick = run(async () => { await api('POST', `/api/students/${id}/sub`, { sub: +b.dataset.sub }); await reload('Готово'); }));
  // заявки в вузы (apps.go)
  if ($('#appNew', dr)) $('#appNew', dr).onclick = run(() => appDialog(d, null));
  $$('[data-aedit]', dr).forEach(b => b.onclick = run(() => appDialog(d, (d.apps || []).find(a => a.id === +b.dataset.aedit))));
  $$('[data-achoose]', dr).forEach(b => b.onclick = run(async () => { await api('POST', `/api/students/${id}/apps/${b.dataset.achoose}/choose`); await reload('Вуз выбран: его данные и документы пойдут на визу'); }));
  $$('[data-adel]', dr).forEach(b => b.onclick = () => {
    const a = (d.apps || []).find(x => x.id === +b.dataset.adel); if (!a) return;
    const nd = d.docs.filter(x => x.app === a.id).length;
    modal(`<h2>Удалить заявку в «${esc(a.univ)}»?</h2><p>${nd ? `Вместе с ней удалятся её документы: ${nd}. Такую заявку удаляет только директор или администратор.` : 'В истории студента останется запись об удалении.'}</p>
      <div class="row"><button class="btn bad" id="yes">Да, удалить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
      $('#yes', el).onclick = run(async () => { await api('DELETE', `/api/students/${id}/apps/${a.id}`); close(); await reload('Заявка удалена'); });
    });
  });
  $$('[data-appup]', dr).forEach(inp => inp.onchange = run(async () => {
    const f = inp.files[0]; if (!f) return;
    const pr = $(`[data-aprog="${inp.dataset.app}-${inp.dataset.appup}"]`, dr);
    await upload(id, inp.dataset.appup, f, p => { if (pr) pr.textContent = `Загрузка ${p}%…`; }, +inp.dataset.app);
    await reload('Файл загружен');
  }));
  // закрытая заметка подачи: текст приходит только по кнопке, каждое открытие пишется в журнал
  const noteBody = $('#noteBody', dr);
  const noteEdit = text => {
    noteBody.innerHTML = `<textarea id="noteT" maxlength="4000" translate="no" placeholder="Логины и пароли порталов вузов, почты, другие данные от студента">${esc(text)}</textarea>
      <div class="row" style="margin-top:6px"><button class="btn sm p" id="noteSave">Сохранить</button><button class="btn sm" id="noteCancel">Отмена</button></div>`;
    $('#noteSave', dr).onclick = run(async () => { await api('PUT', `/api/students/${id}/apply-note`, { note: $('#noteT', dr).value }); await reload('Заметка сохранена'); });
    $('#noteCancel', dr).onclick = () => drawCard();
  };
  if ($('#noteShow', dr)) $('#noteShow', dr).onclick = run(async () => {
    const r = await api('GET', `/api/students/${id}/apply-note`);
    noteBody.innerHTML = `<pre translate="no" style="white-space:pre-wrap;margin:0;font:inherit">${esc(r.note || '')}</pre>
      <div class="row" style="margin-top:6px"><button class="btn sm" id="noteEdit">Изменить</button><button class="btn sm" id="noteHide">Скрыть</button></div>`;
    $('#noteEdit', dr).onclick = () => noteEdit(r.note || '');
    $('#noteHide', dr).onclick = () => drawCard();
  });
  if ($('#noteNew', dr)) $('#noteNew', dr).onclick = () => noteEdit('');
  $$('[data-grad]', dr).forEach(b => b.onclick = run(async () => {
    const v = b.dataset.grad === 'null' ? null : +b.dataset.grad;
    const go = async () => { await api('POST', `/api/students/${id}/graduate`, { value: v }); await reload(v === null ? 'Студент снова в работе' : 'Отмечено, студент в архиве'); };
    if (v === null) return go();
    modal(`<h2>${v ? 'Окончил учёбу' : 'Не окончил учёбу'}?</h2><p>${esc(s.name)} уйдёт в архив. Если ошибся, директор вернёт его в работу.</p>
      <div class="row"><button class="btn p" id="y">Да, отметить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => { $('#y', el).onclick = run(async () => { close(); await go(); }); });
  }));
  if ($('#flight', dr)) $('#flight', dr).onchange = run(async e => { await api('PATCH', '/api/students/' + id, { flight: e.target.value }); toast('Рейс сохранён'); });
  // отказ и возврат денег: отправить юристу, взять, закрыть (refunds.go)
  const rcase = (d.refund || {}).case;
  if ($('#rfSend', dr)) $('#rfSend', dr).onclick = run(async () => {
    let reason = '';
    if (S.me.role !== 'lawyer') {
      reason = prompt('Почему студент отказывается? Это увидит юрист.', '');
      if (reason === null) return;
      if (!reason.trim()) throw new Error('Напиши причину: юристу это нужно');
    }
    await api('POST', `/api/students/${id}/refund`, { reason });
    await reload(S.me.role === 'lawyer' ? 'Возврат у тебя' : 'Отправлено юристу');
  });
  if ($('#rfTake', dr)) $('#rfTake', dr).onclick = run(async () => { await api('POST', `/api/refunds/${rcase.id}/take`); await reload('Возврат у тебя'); });
  const rfClose = result => run(async () => {
    const note = prompt(result === 'done' ? 'Возврат оформлен. Коротко: сумма и условия. Директору придёт задача внести возврат денег в «Продажи», студент уйдёт в архив.' : 'Студент остался. Коротко: о чём договорились?', '');
    if (note === null) return;
    await api('POST', `/api/refunds/${rcase.id}/close`, { result, note });
    await reload(result === 'done' ? 'Возврат оформлен, студент в архиве' : 'Студент остался');
  });
  if ($('#rfDone', dr)) $('#rfDone', dr).onclick = rfClose('done');
  if ($('#rfStay', dr)) $('#rfStay', dr).onclick = rfClose('stay');
  if ($('#doneBtn', dr)) $('#doneBtn', dr).onclick = run(async () => {
    const r = await api('POST', `/api/students/${id}/done`);
    toast(`Готово. Студент передан: «${r.to}»`);
    closeStudent();
  });
  if ($('#retBtn', dr)) $('#retBtn', dr).onclick = () => modal(`<h2>Вернуть студента: «${esc(d.return_to)}»</h2>
    <p class="sub">«${esc(d.return_to)}» должен подтвердить возврат. Пока не подтвердит, студент остаётся у тебя.</p>
    <form id="rf"><textarea name="r" required placeholder="Причина: что не так, что нужно исправить"></textarea>
    <div class="row" style="margin-top:10px"><button class="btn p">Отправить запрос</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#rf', el).onsubmit = run(async e => { e.preventDefault(); const r = await api('POST', `/api/students/${id}/return`, { reason: e.target.r.value }); close(); await reload('Запрос отправлен: ' + r.to); });
  });
  if ($('#infoF', dr)) $('#infoF', dr).onsubmit = run(async e => { e.preventDefault(); await api('PATCH', '/api/students/' + id, readStudentForm(e.target)); await reload('Данные сохранены'); });
  if ($('#cmF', dr)) $('#cmF', dr).onsubmit = run(async e => { e.preventDefault(); const t = e.target.t.value.trim(); if (!t) return; await api('POST', `/api/students/${id}/comments`, { text: t }); await reload(); });
  // директор
  const fillSub = () => { const st = +$('#mvStage', dr).value, cols = S.meta.cols[st] || [{ title: '—' }]; $('#mvSub', dr).innerHTML = cols.map((c, i) => `<option value="${i}" ${st === s.stage && i === s.sub ? 'selected' : ''}>${esc(c.title)}</option>`).join(''); };
  if ($('#mvStage', dr)) {
    fillSub();
    $('#mvStage', dr).onchange = () => {
      fillSub();
      const st = +$('#mvStage', dr).value, role = S.meta.stageRole[st];
      const o = $('#mvOwner', dr), cand = S.meta.users.find(u => u.active && u.role === role);
      if (cand && roleOf(+o.value) !== role) o.value = cand.id;
    };
    $('#mvBtn', dr).onclick = run(async () => {
      const ow = $('#mvOwner', dr).value;
      await api('POST', `/api/students/${id}/move`, { stage: +$('#mvStage', dr).value, sub: +$('#mvSub', dr).value, owner_id: ow ? +ow : null });
      await reload('Изменено');
    });
    $('#dSave', dr).onclick = run(async () => {
      await api('PATCH', '/api/students/' + id, $('#dPrice', dr).disabled ? { dir_note: $('#dNote', dr).value } : { price: +($('#dPrice', dr).value || 0), dir_note: $('#dNote', dr).value });
      await reload('Сохранено');
    });
    $('#delBtn', dr).onclick = () => modal(`<h2>Удалить студента?</h2><p>${esc(s.name)} и все его документы будут удалены с сервера. В резервных копиях они останутся.</p>
      <div class="row"><button class="btn bad" id="yes">Да, удалить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
      $('#yes', el).onclick = run(async () => { await api('DELETE', '/api/students/' + id); close(); toast('Удалено'); closeStudent(); });
    });
  }
}

// ---------- список студентов у директора: строка + раскрывающаяся веточка вниз ----------
// Доску по этапам у директора/администратора заменил простой список. Карточка студента
// раскрывается веточкой прямо под строкой, большое окно не открывается. «Документы» — отдельное окно.
function sInitials(name) { return (name || '').trim().split(/\s+/).slice(0, 2).map(w => (w[0] || '').toUpperCase()).join('') || '—'; }
// деньги студентов (сумма договора, оплаты) видны директору, администратору и тем, кому разрешено «Видит сумму договора и оплаты»
const moneyOK = () => fullRole(S.me.role) || !!S.me.stud_money;
function studentRow(s) {
  const uni = s.inv_univ || s.university || '—';
  const stage = S.meta.stages[s.stage] || '';
  const bcl = s.refund ? 'bad' : s.stage === 4 ? 'ok' : 'acc';
  const need = S.meta.slots.filter(x => x.stage === 0 && x.required && (!x.cond || s[x.cond]));
  const have = need.filter(x => s.slots.includes(x.key)).length;
  const flags = [s.forgotten ? '<span class="tag bad">забыт</span>' : '', s.refund ? '<span class="tag bad">отказ</span>' : '', s.ret_pending ? '<span class="tag warn">ждёт возврат</span>' : '', s.pay ? payTag(s.pay) : ''].filter(Boolean).join(' ') || '—';
  // оплата — по сделкам из «Продаж»: сколько внесено и сколько осталось. Сделки нет — сумму вписал директор, оплат программа не знает.
  // Договор расторгнут возвратом — так и пишем: «0 ₸» читалось бы как «клиент ничего не платил»
  const paid = s.pay === 'refund' ? '<span class="sub">договор расторгнут, возврат</span>'
    : s.pay ? `${money(s.paid || 0)}${s.debt ? ` <span style="color:var(--bad);white-space:nowrap">· остаток ${money(s.debt)}</span>` : ''}` : '<span class="sub">сделки в «Продажах» нет</span>';
  // аватарка — фото 3×4 из документов студента (stphoto.go); фото нет или оно не открылось — инициалы
  const av = s.photo ? `<img src="/api/students/${s.id}/photo?v=${s.photo}" alt="" loading="lazy" data-ini="${esc(sInitials(s.name))}">` : esc(sInitials(s.name));
  // в строке сразу видно срочное: срок этапа (список — сверху новые договоры), «забыт», «ждёт возврат»; цветная полоска слева — как у карточек на доске
  const hot = [s.pay === 'refund' ? '<span class="tag bad">договор расторгнут</span>' : '', dlTag(s), s.forgotten ? '<span class="tag bad">забыт</span>' : '', s.ret_pending ? '<span class="tag warn">ждёт возврат</span>' : ''].filter(Boolean).join('');
  const open = (S.sOpen || new Set()).has(s.id); // раскрытые ветки остаются раскрытыми после «Полной карточки»
  return `<div class="srow ${lvl(s)}${open ? ' open' : ''}" data-sid="${s.id}">
    <div class="srow-h" data-exp="${s.id}" role="button" tabindex="0" aria-expanded="${open}" title="${esc(s.name)}">
      <span class="srow-av" aria-hidden="true">${av}</span>
      <span class="srow-main"><span class="srow-nm"><b>${esc(s.name)}</b>${s.contract_no ? `<span class="srow-no" title="${esc('Договор последней сделки' + (s.contract_date ? ' от ' + fd(s.contract_date) : ''))}">№ ${esc(s.contract_no)}</span>` : ''}</span><span class="srow-u">${esc(uni)}${s.city ? ' · ' + esc(s.city) : ''}</span></span>
      ${hot ? `<span class="srow-hot">${hot}</span>` : ''}
      <span class="tag ${bcl}">${esc(stage)}</span>
      <span class="srow-ph">${esc(s.phone || '—')}</span>
      <span class="srow-chev" aria-hidden="true">›</span>
    </div>
    <div class="srow-b" ${open ? '' : 'hidden'}>
      <div class="srow-grid">
        <div><span class="sub">Телефон</span><div>${esc(s.phone || '—')}</div></div>
        <div><span class="sub">Вуз</span><div>${esc(uni)}${s.city ? ' · ' + esc(s.city) : ''}</div></div>
        <div><span class="sub">Программа</span><div>${esc([s.program, s.intake].filter(Boolean).join(' · ') || '—')}</div></div>
        <div><span class="sub">Продажник</span><div>${esc(s.manager || '—')}</div></div>
        <div><span class="sub">Сейчас ведёт</span><div>${s.owner_id ? esc(uname(s.owner_id)) : '<span style="color:var(--bad)">не назначен</span>'}</div></div>
        <div><span class="sub">Этап</span><div>${esc(stage)}${!s.archived ? ' · ' + since(s.days) : ''}${s.days_left != null ? ` · срок ${fd(s.deadline)}` : ''}</div></div>
        ${moneyOK() ? `<div><span class="sub">Сумма договора</span><div>${s.price ? money(s.price) : '—'}</div></div>
        <div><span class="sub">Оплачено</span><div>${paid}</div></div>` : ''}
        <div><span class="sub">Пакет документов</span><div>${have} из ${need.length}</div></div>
        <div><span class="sub">Флаги</span><div>${flags}</div></div>
      </div>
      <div class="row" style="margin-top:10px">
        <button class="btn p" data-docs="${s.id}">Документы</button>
        <button class="btn" data-ctr="${s.id}">Договор</button>
        <button class="btn" data-full="${s.id}">Полная карточка</button>
      </div>
    </div>
  </div>`;
}
function bindStudentList() {
  // картинка не загрузилась (в слоте «Фото 3×4» лежит не фото) — вместо неё инициалы; error не всплывает, ловим на погружении
  const sl = $('.slist');
  if (sl) sl.addEventListener('error', e => { const i = e.target; if (i && i.tagName === 'IMG' && i.dataset.ini) i.replaceWith(i.dataset.ini); }, true);
  const opened = S.sOpen || (S.sOpen = new Set());
  $$('.slist .srow-h[data-exp]').forEach(h => {
    const toggle = () => {
      const row = h.closest('.srow'), b = row.querySelector('.srow-b'), open = b.hasAttribute('hidden');
      if (open) b.removeAttribute('hidden'); else b.setAttribute('hidden', '');
      row.classList.toggle('open', open);
      h.setAttribute('aria-expanded', open ? 'true' : 'false');
      if (open) opened.add(+row.dataset.sid); else opened.delete(+row.dataset.sid);
    };
    h.onclick = e => { if (e.detail > 1) return; toggle(); }; // двойной щелчок не закрывает только что открытую ветку
    h.onkeydown = e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggle(); } };
  });
  $$('.slist [data-docs]').forEach(b => b.onclick = run(async e => { e.stopPropagation(); await studentDocsWindow(+b.dataset.docs); }));
  // после «Полной карточки» список рисуется заново: запоминаем, где он был прокручен (viewAll вернёт на место)
  $$('.slist [data-full]').forEach(b => b.onclick = e => { e.stopPropagation(); S.sScroll = window.scrollY; openStudent(+b.dataset.full); });
  $$('.slist [data-ctr]').forEach(b => b.onclick = run(async e => { e.stopPropagation(); await studentContract(+b.dataset.ctr); }));
}
// «Договор» в ветке студента (Iliyar, 2026-12-18: «чтобы выходил договор с клиентом — файл, который был прикреплён»):
// открывается файл договора из документов студента. У студента файла нет, а продажник прикрепил договор в карточке
// клиента — сервер переносит его к студенту (contractfile.go). Файлов несколько — список, новые сверху. Нет совсем —
// «Прикрепить файл» (директор) или «Составить по сделке» (как кнопка работала раньше: studentContractMake).
async function studentContract(id) {
  const isDir = fullRole(S.me.role);
  let d = await api('GET', '/api/students/' + id);
  const files = () => (d.docs || []).filter(x => x.slot === 'contract').sort((a, b) => (b.at || '').localeCompare(a.at || '') || b.id - a.id);
  if (!files().length && isDir) {
    const r = await api('POST', `/api/students/${id}/contract-pull`, {}).catch(() => null);
    if (r && r.copied) d = await api('GET', '/api/students/' + id);
  }
  const s = d.student, list = files();
  /* viewDoc ищет документ в S.card — подставляем карточку этого студента только на время открытия (как studentDocsWindow) */
  const open = doc => { const keep = S.card; S.card = d; try { viewDoc(doc.id); } finally { S.card = keep; } };
  if (list.length === 1) return open(list[0]);
  modal(`<h2>Договор — ${esc(s.name)}</h2>
    ${list.length ? `<p class="sub">Прикреплено файлов договора: ${list.length}. Нажми на файл — он откроется.</p>
      <table><tr><th>Файл</th><th>Загружен</th></tr>${list.map(x => `<tr data-ctf="${x.id}" style="cursor:pointer" tabindex="0" role="button"><td>${esc(x.name)}</td>
        <td>${esc(fdt(x.at))}${x.by ? ` <span class="sub">${esc(x.by)}</span>` : ''}</td></tr>`).join('')}</table>`
      : '<p class="sub">Файл договора с клиентом не прикреплён — ни в документах студента, ни в карточке клиента у продажника.</p>'}
    <div class="row" style="margin-top:12px">${isDir ? '<label class="btn p">Прикрепить файл<input type="file" id="ctfUp" accept=".pdf,.jpg,.jpeg,.png,.webp" hidden></label>' : ''}
      <button class="btn" id="ctfMake">Составить по сделке</button><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.width = 'min(600px,95vw)';
    $$('[data-ctf]', el).forEach(r => {
      r.onclick = () => open(list.find(x => x.id === +r.dataset.ctf));
      r.onkeydown = e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); r.click(); } };
    });
    $('#ctfMake', el).onclick = run(async () => { close(); await studentContractMake(id); });
    const up = $('#ctfUp', el);
    if (up) up.onchange = run(async () => {
      const f = up.files[0]; if (!f) return;
      await upload(id, 'contract', f);
      toast('Договор прикреплён');
      close();
      await studentContract(id);
    });
    const first = $('[data-ctf]', el); if (first) first.focus();
  });
}
// «Составить по сделке»: поля берутся из сделки студента в «Продажах» (как выбор сделки в разделе «Договоры»).
// Сделок несколько — спрашиваем, по какой; сделки нет — поля из карточки студента.
async function studentContractMake(id) {
  const d = await api('GET', '/api/students/' + id);
  const s = d.student, deals = d.deals || [];
  const live = deals.filter(x => x.state !== 'terminated'); // расторгнутый возвратом договор заново не составляют
  if (!live.length) {
    if (deals.length) toast('Договор студента расторгнут возвратом: новый договор — с полями из карточки студента');
    return contractForStudent(s);
  }
  if (live.length === 1) return contractFromDeal(live[0].id, 'contract');
  modal(`<h2>Договор — ${esc(s.name)}</h2><p class="sub">У студента ${live.length} действующих сделки. По какой составить договор?</p>
    <table><tr><th>Дата</th><th>Программа</th><th class="n">Сумма</th><th>Оплата</th></tr>
    ${live.map(x => `<tr data-pick="${x.id}" style="cursor:pointer" tabindex="0" role="button"><td>${fd(x.date) || '—'}${x.contract_no ? ` <span class="sub">№${esc(x.contract_no)}</span>` : ''}</td><td>${esc(x.program || '—')}</td>
      <td class="n">${money(x.amount)}</td><td>${payTag(x.status)}</td></tr>`).join('')}</table>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    el.style.width = 'min(640px,95vw)';
    $$('[data-pick]', el).forEach(r => {
      r.onclick = run(async () => { await contractFromDeal(+r.dataset.pick, 'contract'); close(); });
      r.onkeydown = e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); r.click(); } };
    });
    const first = $('[data-pick]', el); if (first) first.focus();
  });
}
async function studentDocsWindow(id) {
  const d = await api('GET', '/api/students/' + id).catch(e => toast(e.message, true));
  if (!d) return;
  const s = d.student;
  const allKeys = S.meta.slots.map(x => x.key).filter(k => d.docs.some(x => x.slot === k && stDoc(d, x)) || (slot(k).stage === 0 && (!slot(k).cond || s[slot(k).cond])));
  modal(`<h2>Документы — ${esc(s.name)}</h2>
    <div class="panel" style="max-height:62vh;overflow:auto;margin:0">${docBlock(d, allKeys, false) || '<p class="sub">Документов пока нет</p>'}</div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, el => {
    el.style.width = 'min(640px,95vw)';
    // viewDoc ищет документ в S.card — подставляем карточку этого студента только на время открытия (как doclib.js)
    $$('[data-view]', el).forEach(a => a.onclick = e => { e.preventDefault(); const keep = S.card; S.card = d; try { viewDoc(+a.dataset.view); } finally { S.card = keep; } });
  });
}

// ---------- директор: студенты ----------
async function viewAll() {
  const isDir = fullRole(S.me.role);
  // сотруднику — по разрешению директора, только смотреть; директору — ещё кто отказался (договор расторгнут возвратом);
  // директору и юристу — кто сейчас у юриста (refunds.go)
  const lawyer = S.me.role === 'lawyer';
  // директору колонка отказов не нужна (список, отказы — в «Возвратах»): ждём только студентов
  const [list, refused, rcases] = await Promise.all([api('GET', isDir ? '/api/students' : '/api/students?scope=all'), [],
    lawyer ? api('GET', '/api/refunds').then(r => r.open).catch(() => []) : []]);
  if (S.view !== 'all') return; // пока ждали ответа, открыли другой раздел — его не затираем
  // колонка «Отказались (возврат)»: не этап — сюда не перетаскивают; карточка открывает студента, если договор с ним связан.
  // Поиск по имени действует и здесь. «Просрочено», «Срок», «Забытые», «Новые» — про сроки этапов, у отказавшихся их нет:
  // с ними колонка пустая. Выбран сотрудник — его дела у юриста (он юрист или он отправил).
  const refCol = () => {
    if (!(isDir || lawyer)) return '';
    const stageFlt = S.flt && S.flt !== 'all';
    const rc = stageFlt ? [] : rcases.filter(c => (!S.q || nameHas(c.student, S.q)) && (!S.ownerFlt || String(c.lawyer_id) === S.ownerFlt || String(c.sent_by_id) === S.ownerFlt));
    const rf = stageFlt || S.ownerFlt ? [] : refused.filter(x => !S.q || nameHas(x.name, S.q));
    return `<div class="col kb-ref"><h3><span>Отказались (возврат)<small>у юриста и расторгнутые договоры</small></span><span>${rc.length + rf.length}</span></h3>
    ${rc.map(c => `<div class="card bad" data-open="${c.student_id}"><b>${esc(c.student)}</b><span class="u">${esc(S.meta.stages[c.stage] || '')}</span>
      <div class="m"><span class="tag bad">${c.status === 'new' ? 'ждёт юриста' : 'у юриста'}</span>${c.lawyer ? `<span>${esc(c.lawyer)}</span>` : ''}</div>${c.reason ? `<div class="m"><span>${esc(c.reason)}</span></div>` : ''}</div>`).join('')}
    ${rf.map(x => `<div class="card bad"${x.student_id ? ` data-open="${x.student_id}"` : ''}><b>${esc(x.name)}</b><span class="u">${esc(x.program || '—')}</span>
      <div class="m"><span class="tag bad">возврат ${money(x.refund)}</span>${x.date ? `<span>${fd(x.date)}</span>` : ''}</div>${x.reason ? `<div class="m"><span>${esc(x.reason)}</span></div>` : ''}
      <div class="m"><span class="sub">${x.student_id ? (x.archived ? 'в архиве' : 'ещё в работе — уберите в архив') : 'без карточки студента'}</span></div></div>`).join('')}${rc.length + rf.length ? '' : `<p class="sub">${S.q || stageFlt || S.ownerFlt ? 'Никого не нашли' : 'Пусто'}</p>`}</div>`;
  };
  const draw = () => {
    let L = applyFilters(list);
    if (isDir && S.stageFlt) L = L.filter(s => String(s.stage) === S.stageFlt); // этап — выбор «Все этапы» или строка «Сводки»
    if (S.ownerFlt) L = L.filter(s => S.ownerFlt === 'none' ? !s.owner_id : String(s.owner_id) === S.ownerFlt); // none — без ответственного
    // сверху — самые новые договоры (Iliyar, 2026-12-18): дата договора последней сделки; без договора — в конце, по сроку
    L.sort((a, b) => (b.contract_date || '').localeCompare(a.contract_date || '') || urgency(a) - urgency(b) || b.id - a.id);
    // в фильтре — работающие сотрудники; отключённые — только если за ними ещё числятся студенты; удалённые — никогда
    const owners = new Set(list.map(s => s.owner_id).filter(Boolean));
    const users = S.meta.users.filter(u => !fullRole(u.role) && !u.deleted && (u.active || owners.has(u.id)));
    const bar = `<div class="bar"><div><h1>${isDir ? 'Студенты' : 'Цепочка: у кого сейчас каждый студент'}</h1><p class="sub">${L.length} студентов · ${L.filter(fltFn.bad).length} с просроченным сроком</p></div>
      <div class="row">${isDir ? '<button class="btn p" id="addSt">+ Добавить студента</button><button class="btn" id="impBtn">Импорт из Excel</button>' : ''}${isDir ? `<select id="stF" style="width:170px" aria-label="Этап"><option value="">Все этапы</option>${S.meta.stages.map((t, i) => `<option value="${i}" ${String(i) === S.stageFlt ? 'selected' : ''}>${esc(t)}</option>`).join('')}</select>` : ''}<select id="ownF" style="width:180px"><option value="">Все сотрудники</option><option value="none" ${S.ownerFlt === 'none' ? 'selected' : ''}>Без ответственного</option>${users.map(u => `<option value="${u.id}" ${String(u.id) === S.ownerFlt ? 'selected' : ''}>${uopt(u)}${u.active ? '' : ' — отключён'}</option>`).join('')}</select>${filterBar()}</div></div>`;
    if (isDir) {
      // директор/администратор: простой список, карточка раскрывается веточкой вниз (доска по этапам убрана)
      $('#main').innerHTML = `${bar}
      <p class="sub" style="margin:-4px 0 10px">Сверху — самые новые договоры, справа от имени — № договора. Нажми на студента — карточка раскроется ниже. Этап показан меткой справа, нужный этап — в списке «Все этапы». Договор расторгнут возвратом — красная метка в строке; дела у юриста — в разделе «Возвраты».</p>
      <div class="slist">${L.map(s => studentRow(s)).join('') || '<p class="sub" style="padding:14px">Пусто</p>'}</div>`;
      bindFilters(draw);
      $('#ownF').onchange = e => { S.ownerFlt = e.target.value; draw(); };
      $('#stF').onchange = e => { S.stageFlt = e.target.value; draw(); };
      $('#addSt').onclick = () => addStudentForm();
      $('#impBtn').onclick = () => importDialog();
      bindStudentList();
      // вернулись из «Полной карточки» — список на том же месте, где был
      if (S.sScroll != null) { const y = S.sScroll; S.sScroll = null; requestAnimationFrame(() => window.scrollTo(0, y)); }
      return;
    }
    // сотрудник/юрист: прежняя доска по этапам (только просмотр)
    $('#main').innerHTML = `${bar}
      <p class="sub" style="margin:-4px 0 10px">Нажми на карточку, чтобы посмотреть. Здесь можно только смотреть — своих студентов меняй в «Мои студенты».</p>
      <div class="kb">${S.meta.stages.map((t, i) => { const C = L.filter(s => s.stage === i); return `<div class="col" data-col="${i}"><h3><span>${t}</span><span>${C.length}</span></h3>
        ${C.map(s => studentCard(s, { owner: true, stageText: `${i === 4 ? 'учится' : 'на этапе'} ${since(s.days)}` })).join('') || '<p class="sub">Пусто</p>'}</div>`; }).join('')}${refCol()}</div>`;
    bindFilters(draw); bindOpen();
    $('#ownF').onchange = e => { S.ownerFlt = e.target.value; draw(); };
  };
  setBadge('all', list.filter(fltFn.bad).length);
  draw();
}

function moveDialog(s, st) {
  const cands = S.meta.users.filter(u => u.active && !fullRole(u.role));
  const def = cands.find(u => u.role === S.meta.stageRole[st]);
  modal(`<h2>Перенести на этап «${esc(S.meta.stages[st])}»?</h2>
    <p><b>${esc(s.name)}</b> сейчас на этапе «${esc(S.meta.stages[s.stage])}». При переносе чек-листы и документы этапа не проверяются, поэтому переноси, только если студент правда уже там.</p>
    <label class="f">Ответственный<select id="mvO"><option value="">не назначен</option>${cands.map(u => `<option value="${u.id}" ${def && u.id === def.id ? 'selected' : ''}>${uopt(u)}</option>`).join('')}</select></label>
    <div class="row" style="margin-top:12px"><button class="btn p" id="mvY">Перенести</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    $('#mvY', el).onclick = run(async () => {
      const o = $('#mvO', el).value;
      await api('POST', `/api/students/${s.id}/move`, { stage: st, sub: 0, owner_id: o ? +o : null });
      close(); toast(`${s.name}: «${S.meta.stages[st]}»`); render();
    });
  });
}

async function viewArchive() {
  const list = await api('GET', '/api/students?scope=archive');
  $('#main').innerHTML = `<h1>Архив</h1><p class="sub">Окончили или не окончили учёбу</p>
    <div class="tablewrap"><table><tr><th>Студент</th><th>Вуз</th><th>Результат</th><th>Дата</th></tr>
    ${list.map(s => `<tr class="click" data-open="${s.id}"><td>${esc(s.name)}</td><td>${esc(s.inv_univ || s.university)}</td><td>${s.graduated === 1 ? '<span class="tag ok">окончил</span>' : s.graduated === 0 ? '<span class="tag bad">не окончил</span>' : '<span class="tag">закрыт</span>'}</td><td>${fd(s.updated_at)}</td></tr>`).join('') || '<tr><td colspan="4" class="sub">Пусто</td></tr>'}</table></div>`;
  bindOpen();
}

// ---------- директор: «Сводка» — все отчёты на одной странице ----------
// Карточка = один раздел: главная цифра и 2–4 строки. Нажал на карточку — открылся раздел за тот же месяц.
async function viewSummary() {
  const M = S.sumMonth || (S.sumMonth = thisMonth());
  const [d, rets, list, R] = await Promise.all([api('GET', '/api/summary'), api('GET', '/api/returns'), api('GET', '/api/students'),
    api('GET', '/api/summary/reports?month=' + M).catch(() => ({}))]);
  if (S.view !== 'summary') return;
  const b = d.backup;
  const bOld = !b.last || (Date.now() - new Date(b.last.replace(' ', 'T'))) > 48 * 3600e3;
  const late = list.filter(fltFn.bad).sort((a, x) => a.days_left - x.days_left);
  const weekAgo = (() => { const t = new Date(Date.now() - 7 * 864e5); return `${t.getFullYear()}-${pad(t.getMonth() + 1)}-${pad(t.getDate())}`; })();
  const work = list.filter(s => s.stage < 4).length, soon = list.filter(fltFn.soon).length;
  const fresh = list.filter(s => (s.created_at || '').slice(0, 10) >= weekAgo).length;
  const by = S.meta.stages.map((t, i) => d.stages[i] || 0), mx = Math.max(1, ...by);
  const urow = Object.fromEntries(d.users.map(u => [u.id, u]));
  const hour = new Date().getHours();
  setBadge('all', late.length); setBadge('users', d.pending_users || 0); setBadge('sales', (d.money || {}).overdue || 0);

  // карточки отчётов
  const row = (name, v, cls = '') => `<div class="rp-r"><span>${name}</span><b class="${cls}">${v}</b></div>`;
  const card = (go, ic, title, when, big, bigSub, rows) => `<div class="rp" data-rep="${go}" role="link" tabindex="0">
      <div class="rp-h"><span class="rp-ic">${navIcon(ic)}</span><span class="rp-t">${title}</span><span class="rp-when">${when}</span></div>
      <div class="rp-big">${big}</div><div class="rp-sub">${bigSub}</div>
      <div class="rp-rows">${rows.filter(Boolean).join('')}</div><span class="rp-go">Открыть →</span></div>`;
  const pct = v => v == null ? '—' : v + '%';
  const mon = 'за ' + monthLabel(M).toLowerCase(), now = 'сейчас';
  const cards = [];
  const mo = d.money || {};
  if (R.sales && R.sales.totals) {
    const t = R.sales.totals, f = R.sales.flow || {};
    cards.push(card('sales', 'sales', 'Продажи', mon, money(t.amount), `${t.count} сделок · ${t.clients} клиентов`, [
      row('Пришло денег', money((f.received || 0) - (f.refunded || 0)), 'ok'),
      row('Долг по этим сделкам', money(t.left), t.left ? 'warn' : ''),
      mo.overdue ? row('Просрочено по графику', `${mo.overdue} · ${money(mo.overdue_sum)}`, 'bad') : '']));
  }
  if (R.expenses) {
    const e = R.expenses, cash = e.cash ? e.cash.received - e.cash.refunded : null;
    const cmp = e.prev_total > 0 ? Math.round((e.total - e.prev_total) * 100 / e.prev_total) : null;
    cards.push(card('expenses', 'expenses', 'Расходы', mon, money(e.total), cmp == null ? 'потрачено' : `потрачено · ${cmp > 0 ? '+' : ''}${cmp}% к прошлому месяцу`, [
      cash != null ? row('Пришло от клиентов', money(cash), 'ok') : '',
      cash != null ? row('Пришло − расходы', money(cash - e.total), cash - e.total >= 0 ? 'ok' : 'bad') : '']));
  }
  if (R.payroll && R.payroll.totals) {
    const T = R.payroll.totals, W = R.payroll.window || {};
    cards.push(card('pay', 'pay', 'Зарплата', mon, money(T.total), 'начислено отделу исполнения', [
      row('Выплачено', money(T.paid), 'ok'),
      row('Осталось выплатить', money(T.left), T.left > 0 ? (W.late ? 'bad' : 'warn') : 'ok')]));
  }
  if (R.salespay && R.salespay.people && R.salespay.totals) {
    const T = R.salespay.totals;
    cards.push(card('spay', 'stats', 'Зарплата продаж', mon, money(T.gross), `начислено продажникам (${R.salespay.people})`, [
      row('Выплачено', money(T.paid), 'ok'),
      row('Осталось выплатить', money(T.remaining), T.remaining > 0 ? 'warn' : 'ok')]));
  }
  if (R.advances && R.advances.tiles) {
    const a = R.advances.tiles;
    cards.push(card('advances', 'advance', 'Авансы', now, a.pending_n || 0, 'заявок ждут решения', [
      row('На сумму', money(a.pending), a.pending_n ? 'warn' : ''),
      row('Одобрено, ещё не выдано', money(a.approved), '')]));
  }
  cards.push(card('all', 'all', 'Студенты', now, work, 'в работе', [
    row('Просрочили срок', late.length, late.length ? 'bad' : ''),
    row('Срок в ближайшие 3 дня', soon, soon ? 'warn' : ''),
    row('Новых за неделю', fresh),
    row('Уже учатся в Китае', by[4] || 0, 'ok')]));
  if (R.admissions && R.admissions.kpi) {
    const k = R.admissions.kpi;
    cards.push(card('admissions', 'admissions', 'Поступление', now, k.active, 'в работе', [
      row('Зачислены', k.enrolled, 'ok'),
      row('Процент зачисления', pct(k.rate)),
      row('Не хватает документов', k.nodocs, k.nodocs ? 'warn' : ''),
      k.overdue ? row('Просрочено', k.overdue, 'bad') : '']));
  }
  if (R.teaching && R.teaching.tiles) {
    const t = R.teaching.tiles;
    cards.push(card('teaching', 'teaching', 'Обучение', mon, t.total, 'учеников', [
      row('Посещаемость', pct(t.avg_att), t.avg_att != null && t.avg_att < 80 ? 'warn' : ''),
      row('Требуют внимания', t.attention, t.attention ? 'warn' : ''),
      row('Не отмечены сегодня', t.day_not_marked, t.day_not_marked ? 'warn' : ''),
      t.ending ? row('Обучение кончается за 30 дней', t.ending) : '']));
  }
  if (R.tasks) cards.push(card('tasks', 'tasks', 'Задачи', now, R.tasks.open, 'открытых задач', [row('Просрочено', R.tasks.overdue, R.tasks.overdue ? 'bad' : 'ok')]));
  const pres = d.presence || [];
  const came = pres.filter(p => p.came).length, lateN = pres.filter(p => p.late).length;
  cards.push(card('time', 'time', 'Рабочее время', 'сегодня', `${came} из ${pres.length}`, 'сотрудников пришли', [
    row('Опоздали', lateN, lateN ? 'warn' : ''),
    row('Не пришли', pres.length - came, pres.length - came ? 'bad' : '')]));

  $('#main').innerHTML = `<div class="bar"><div><h1>${esc(hello())}!</h1>
      <p class="sub">${todayLong()} · ${pad(new Date().getHours())}:${pad(new Date().getMinutes())}</p></div>
      <div class="smonth"><button class="btn" id="smPrev" aria-label="Прошлый месяц">‹</button><b>${esc(monthLabel(M))}</b><button class="btn" id="smNext" aria-label="Следующий месяц" ${M >= thisMonth() ? 'disabled' : ''}>›</button></div></div>
    ${b.error ? `<div class="banner bad"><b>Резервная копия не сделана.</b> ${esc(b.error)}. Проверь папку в «Настройках».</div>` : bOld ? `<div class="banner warn">Последняя резервная копия: ${b.last ? esc(fdt(b.last)) : 'ещё не было'}. Проверь «Настройки» → «Резервные копии».</div>` : ''}
    ${b.key_error ? `<div class="banner bad"><b>Документы не открываются.</b> ${esc(b.key_error)}</div>` : !b.key_saved ? `<div class="banner warn">Запиши ключ шифрования на бумагу: без него не открыть ни документы, ни резервные копии. <a href="#" id="goKey">Открыть «Настройки»</a></div>` : ''}
    ${b.error2 ? `<div class="banner warn"><b>Вторая копия не сделана.</b> ${esc(b.error2)}</div>` : ''}
    ${d.update ? `<div class="banner">Вышла новая версия программы ${esc(d.update)}. <a href="#" id="goUpd">Открыть «Настройки» → «Обновить»</a>.</div>` : ''}
    ${d.pending_users ? `<div class="banner warn">Новые заявки на учётку: ${d.pending_users}. <a href="#" id="goUsers">Открыть «Сотрудники»</a>, подтвердить и выбрать должность.</div>` : ''}
    ${mo.overdue ? `<div class="banner bad"><b>Просрочены оплаты по графику: ${mo.overdue}</b> на ${money(mo.overdue_sum)}. <a href="#" id="goDue">Открыть «Продажи» → «Оплаты по графику»</a></div>` : ''}
    ${d.unassigned ? `<div class="banner warn">${d.unassigned} студентов без ответственного. <a href="#" data-go="all">Открыть «Студенты»</a> и назначить.</div>` : ''}
    ${rets.length ? `<div class="banner">Запросы на возврат: ${rets.map(r => `<a href="#" data-open="${r.student_id}">${esc(r.student)}</a> (${esc(r.from)} → ${esc(r.to)})`).join(', ')}</div>` : ''}
    ${d.forgotten.length ? `<div class="banner bad"><b>Забытые клиенты: ${d.forgotten.length}.</b> По ним ${d.forgot_days}+ рабочих дней ничего не делали.<br>${d.forgotten.slice(0, 12).map(f => `<a href="#" data-open="${f.id}">${esc(f.name)}</a> <span class="sub">(${esc(f.owner)}, ${f.idle} дн.)</span>`).join(', ')}${d.forgotten.length > 12 ? ' …' : ''}</div>` : ''}
    <div class="rps">${cards.join('')}</div>
    <div class="cols2">
      <section><h2>Студенты по этапам</h2>${S.meta.stages.map((t, i) => {
        const us = S.meta.users.filter(u => u.active && u.role === S.meta.stageRole[i]);
        return `<button class="hrow" data-go="all" data-stage-go="${i}"><span>${esc(t)}<br><span class="sub">${us.length ? us.map(u => esc(u.name)).join(', ') : '<span style="color:var(--bad)">нет сотрудника</span>'}</span></span><span class="hbar"><i style="width:${by[i] / mx * 100}%;${i === 4 ? 'background:var(--ok)' : ''}"></i></span><b>${by[i]}</b></button>`;
      }).join('')}</section>
      <section><h2>Сотрудники сейчас</h2>${pres.map(p => { const u = urow[p.id] || {}; return `<button class="hrow wide" data-go="time"><span>${ulabel(p)}<br><span class="sub"><span class="dot ${p.status}"></span>${esc(p.status_text)}${p.came ? ' · пришёл ' + esc(String(p.came).slice(11, 16)) : ''}${p.late ? ' · <span style="color:var(--bad)">опоздал</span>' : ''}</span></span>
        <span class="sub">${u.total || 0} студ. ${u.overdue ? `<span class="tag bad">${u.overdue} просроч.</span>` : ''} ${u.soon ? `<span class="tag warn">${u.soon} срок ≤3 дн</span>` : ''} ${u.forgot ? `<span class="tag bad">${u.forgot} забыт.</span>` : ''}</span><span class="sub">→</span></button>`; }).join('') || '<p class="sub">Сотрудников пока нет.</p>'}</section>
    </div>
    ${late.length ? `<section><h2>Требуют внимания сейчас</h2>${late.slice(0, 8).map(s => `<div class="alrt" data-open="${s.id}" tabindex="0"><span class="pulse"></span><div><b>${esc(s.name)}</b><div class="sub">${esc(S.meta.stages[s.stage])} · ${esc((S.meta.users.find(u => u.id === s.owner_id) || {}).name || 'без ответственного')} · просрочено на ${Math.abs(s.days_left)} дн.</div></div></div>`).join('')}
        ${late.length > 8 ? `<button class="btn" data-go="all" data-flt-go="bad" style="margin-top:8px">Все просрочки (${late.length})</button>` : ''}</section>` : ''}`;
  bindOpen();
  $$('.alrt[data-open]').forEach(a => a.onkeydown = e => { if (e.key === 'Enter') openStudent(+a.dataset.open); });
  $$('[data-go]').forEach(x => x.onclick = e => { e.preventDefault(); S.view = x.dataset.go; S.flt = x.dataset.fltGo || 'all'; S.q = ''; S.stageFlt = x.dataset.stageGo ?? ''; render(); });
  const openRep = k => {
    if (k === 'sales') S.sales = { mode: 'main', month: M, q: '', status: '', commission: '', manager: '', link: '' };
    if (k === 'expenses') { S.exp = { mode: 'month', month: M, from: '', to: '', q: '', group: '', dept: '', min: '', max: '', nodate: '' }; finF().tab = 'list'; }
    if (k === 'pay') S.month = M;
    if (k === 'spay') S.spay = { tab: 'sheet', month: M };
    if (k === 'all') { S.flt = 'all'; S.q = ''; }
    S.view = k; render();
  };
  $$('[data-rep]').forEach(c => { c.onclick = () => openRep(c.dataset.rep); c.onkeydown = e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); openRep(c.dataset.rep); } }; });
  $('#smPrev').onclick = () => { S.sumMonth = shiftMonth(M, -1); viewSummary(); };
  $('#smNext').onclick = () => { if (M < thisMonth()) { S.sumMonth = shiftMonth(M, 1); viewSummary(); } };
  if ($('#goKey')) $('#goKey').onclick = e => { e.preventDefault(); S.view = 'settings'; render(); };
  if ($('#goUpd')) $('#goUpd').onclick = e => { e.preventDefault(); S.view = 'settings'; render(); };
  if ($('#goUsers')) $('#goUsers').onclick = e => { e.preventDefault(); S.view = 'users'; render(); };
  if ($('#goDue')) $('#goDue').onclick = e => { e.preventDefault(); S.sales = { mode: 'due', month: thisMonth(), q: '', status: '', commission: '', manager: '', link: '' }; S.view = 'sales'; render(); };
}

// ---------- директор: импорт из Excel ----------
function importDialog() {
  modal(`<h2>Импорт студентов из Excel</h2>
    <p>Подойдёт твоя текущая таблица: программа сама узнает столбцы по заголовкам (ФИО, телефон, мама, папа, вуз, продажник, этап…). Обязателен только столбец с ФИО.</p>
    <p><a href="/api/import/template">Скачать шаблон таблицы</a> · файлы .xlsx или .csv</p>
    <div class="row"><label class="btn p upl">Выбрать файл<input type="file" id="impFile" accept=".xlsx,.csv"></label><span class="sub" id="impName"></span></div>
    <div id="impRes" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.maxWidth = '1100px'; el.style.width = '95vw';
    $('#impFile', el).onchange = run(async e => {
      const f = e.target.files[0]; if (!f) return;
      $('#impName', el).textContent = f.name + ' · читаю…';
      const fd = new FormData(); fd.append('file', f);
      const r = await fetch('/api/import/preview', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fd, credentials: 'same-origin' });
      const d = await r.json().catch(() => ({}));
      e.target.value = '';
      if (!r.ok) { $('#impName', el).textContent = f.name; throw new Error(d.error || 'Не получилось прочитать файл'); }
      $('#impName', el).textContent = f.name;
      const stageName = i => i >= 0 ? S.meta.stages[i] : '<span class="sub">по умолчанию</span>';
      $('#impRes', el).innerHTML = `<div class="panel"><b>Столбцы:</b> ${d.mapping.map(m => `<span class="tag ${m.field === 'не используется' ? '' : 'ok'}" title="${esc(m.field)}">${esc(m.header)} → ${esc(m.field)}</span>`).join(' ')}</div>
        <p>Строк: <b>${d.total}</b> · будет добавлено <b>${d.ok}</b>${d.dup ? ` · уже есть в программе: <b>${d.dup}</b>` : ''}${d.bad ? ` · без ФИО (пропустим): <b>${d.bad}</b>` : ''}</p>
        <div class="tablewrap" style="max-height:340px;overflow:auto"><table><tr><th>Стр.</th><th>ФИО</th><th>Телефон</th><th>Вуз</th><th>Этап</th><th>Замечания</th></tr>
        ${d.rows.map(x => `<tr class="${x.dup || !x.vals.name ? 'badrow' : ''}"><td>${x.line}</td><td>${esc(x.vals.name || '—')}</td><td>${esc(x.vals.phone || '')}</td><td>${esc(x.vals.inv_univ || x.vals.university || '')}</td><td>${stageName(x.stage)}</td>
          <td>${x.dup ? '<span class="tag warn">уже есть</span> ' : ''}${x.errors.map(esc).join(', ')}</td></tr>`).join('')}</table></div>
        ${d.total > d.rows.length ? `<p class="sub">Показаны первые ${d.rows.length} строк из ${d.total}.</p>` : ''}
        <div class="grid2" style="margin-top:10px"><label class="f">Этап для строк, где он не указан<select id="impStage">${S.meta.stages.map((t, i) => `<option value="${i}">${t}</option>`).join('')}</select></label>
        ${d.dup ? '<label class="chk" style="align-self:end"><input type="checkbox" id="impDup"> Добавить и тех, кто уже есть (будут повторы)</label>' : ''}</div>
        <p class="sub">Студенты уйдут ответственным своих этапов. Сумму договора увидит только директор.</p>
        <button class="btn p" id="impGo" ${d.ok || d.dup ? '' : 'disabled'}>Импортировать</button>`;
      $('#impGo', el).onclick = run(async () => {
        $('#impGo', el).disabled = true;
        const res = await api('POST', '/api/import/commit', { token: d.token, default_stage: +$('#impStage', el).value, with_dups: !!($('#impDup', el) && $('#impDup', el).checked) });
        close(); toast(`Добавлено студентов: ${res.created}${res.skipped ? `, пропущено: ${res.skipped}` : ''}`); render();
      });
    });
  });
}

// ---------- директор: вузы-партнёры ----------
// ---------- вузы ----------
// Директор заполняет карточку вуза (дедлайн, программы, специальности, фото и видео), продажники её смотрят.
// Контакты вуза, комиссию и заметку видит только директор (partners.go).
const pnList = s => String(s || '').split(/\n|,|;/).map(x => x.trim()).filter(Boolean);
const pnDays = d => d ? Math.round((new Date(d + 'T00:00:00') - new Date(today() + 'T00:00:00')) / 86400000) : null;
const pnDeadline = d => {
  const n = pnDays(d);
  if (n == null) return '<span class="pdl none">дедлайн не указан</span>';
  if (n < 0) return `<span class="pdl gone">дедлайн прошёл ${fd(d)}</span>`;
  return `<span class="pdl ${n <= 14 ? 'soon' : ''}">дедлайн ${fd(d)} · ${n === 0 ? 'сегодня' : `осталось ${n} ${plural(n, 'день', 'дня', 'дней')}`}</span>`;
};
async function viewPartners() {
  const list = await api('GET', '/api/partners');
  if (S.view !== 'partners') return;
  const dir = fullRole(S.me.role), q = (S.pnQ || '').toLowerCase();
  const shown = list.filter(p => !q || (p.name + ' ' + p.city + ' ' + p.programs + ' ' + p.specialties).toLowerCase().includes(q));
  const cover = p => { const im = p.media.find(m => m.kind === 'image'); return im ? `<img src="/api/attachments/${im.id}" alt="" loading="lazy">` : `<span>${esc((p.name || '?')[0].toUpperCase())}</span>`; };
  $('#main').innerHTML = `<div class="bar"><div><h1>${dir ? 'Вузы-партнёры' : 'Вузы'}</h1></div>
    ${dir ? '<button class="btn p" id="addP">+ Добавить вуз</button>' : ''}</div>
    ${list.length > 6 ? `<input type="search" id="pnQ" class="uq" value="${esc(S.pnQ || '')}" placeholder="Найти вуз, город, программу или специальность">` : ''}
    <div class="pgrid">${shown.map(p => `<button class="pcard" data-pn="${p.id}"><span class="pcover">${cover(p)}</span>
      <span class="pbody"><b>${esc(p.name)}</b>${p.city ? `<span class="sub">${esc(p.city)}</span>` : ''}${pnDeadline(p.deadline)}
      <span class="pchips">${pnList(p.programs).slice(0, 4).map(x => `<span class="tag">${esc(x)}</span>`).join('')}</span>
      <span class="sub">${[p.media.filter(m => m.kind === 'image').length ? `фото: ${p.media.filter(m => m.kind === 'image').length}` : '', p.media.filter(m => m.kind === 'video').length ? `видео: ${p.media.filter(m => m.kind === 'video').length}` : '', dir && p.students ? `студентов: ${p.students}` : ''].filter(Boolean).join(' · ')}</span></span></button>`).join('')
      || `<p class="sub">${list.length ? 'Ничего не нашлось.' : dir ? 'Пока пусто. Нажми «+ Добавить вуз».' : 'Директор ещё не добавил вузы.'}</p>`}</div>`;
  const form = (p = {}) => modal(`<h2>${p.id ? 'Изменить вуз' : 'Новый вуз'}</h2><form id="pF" style="display:grid;gap:10px">
    <div class="grid2"><label class="f">Название вуза<input name="name" required value="${esc(p.name || '')}"></label><label class="f">Город<input name="city" value="${esc(p.city || '')}"></label></div>
    <div class="grid2"><label class="f">Дедлайн подачи<input type="date" name="deadline" value="${esc(p.deadline || '')}"></label><label class="f">Цена обучения<input name="price" value="${esc(p.price || '')}" placeholder="например: 25 000 юаней в год"></label></div>
    <label class="f">Программы (через запятую)<input name="programs" value="${esc(p.programs || '')}" placeholder="бакалавриат, магистратура, языковой курс"></label>
    <label class="f">Специальности (по одной в строке)<textarea name="specialties" rows="4" placeholder="Международная торговля&#10;Компьютерные науки">${esc(p.specialties || '')}</textarea></label>
    <label class="f">О вузе: что рассказать клиенту<textarea name="about" rows="4">${esc(p.about || '')}</textarea></label>
    <details class="setmore"><summary>Только для директора: контакты и комиссия</summary>
      <div class="grid2"><label class="f">Контактное лицо<input name="contact" value="${esc(p.contact || '')}"></label><label class="f">Телефон / WeChat<input name="phone" value="${esc(p.phone || '')}"></label></div>
      <div class="grid2"><label class="f">Почта<input name="email" value="${esc(p.email || '')}"></label><label class="f">Комиссия / условия для нас<input name="commission" value="${esc(p.commission || '')}"></label></div>
      <label class="f">Заметка<input name="note" value="${esc(p.note || '')}"></label></details>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button>${p.id ? '<button type="button" class="btn bad sm" id="pDel" style="margin-left:auto">Удалить вуз</button>' : ''}</div></form>`, (el, close) => {
    $('#pF', el).onsubmit = run(async e => {
      e.preventDefault(); const o = Object.fromEntries(new FormData(e.target));
      const r = await api(p.id ? 'PATCH' : 'POST', '/api/partners' + (p.id ? '/' + p.id : ''), o); close();
      toast(p.id ? 'Сохранено' : 'Вуз добавлен. Теперь добавь фото и видео'); S.pnOpen = p.id || r.id; viewPartners();
    });
    if ($('#pDel', el)) $('#pDel', el).onclick = run(async () => { if (!confirm(`Удалить вуз «${p.name}» вместе с его фото и видео?`)) return; await api('DELETE', '/api/partners/' + p.id); close(); toast('Удалено'); viewPartners(); });
  });
  // карточка вуза: всё, что нужно рассказать клиенту
  const card = p => modal(`<div class="pdhead"><div><h2 style="margin:0">${esc(p.name)}</h2>${p.city ? `<p class="sub" style="margin:2px 0 0">${esc(p.city)}</p>` : ''}</div>${dir ? '<button class="btn" id="pdEdit">Изменить</button>' : ''}</div>
    <div class="pdline">${pnDeadline(p.deadline)}${p.price ? `<span class="pdl none">цена: ${esc(p.price)}</span>` : ''}</div>
    ${p.media.length || dir ? `<div class="pmedia">${p.media.map(m => `<div class="pm">${m.kind === 'video' ? `<video src="/api/attachments/${m.id}" controls preload="metadata" controlslist="nodownload"></video>` : `<img src="/api/attachments/${m.id}" alt="${esc(m.name)}" data-pimg="${m.id}">`}${dir ? `<button class="pmx" data-pmdel="${m.id}" title="Убрать" aria-label="Убрать">×</button>` : ''}</div>`).join('')}
      ${dir ? `<label class="pm padd"><input type="file" id="pdUp" accept="image/*,video/mp4,video/quicktime,video/webm" multiple hidden><span>+ Фото или видео</span></label>` : ''}</div><div id="pdProg" class="sub"></div>` : ''}
    ${pnList(p.programs).length ? `<h3>Программы</h3><div class="pchips">${pnList(p.programs).map(x => `<span class="tag acc">${esc(x)}</span>`).join('')}</div>` : ''}
    ${pnList(p.specialties).length ? `<h3>Специальности</h3><ul class="pspec">${pnList(p.specialties).map(x => `<li>${esc(x)}</li>`).join('')}</ul>` : ''}
    ${p.about ? `<h3>О вузе</h3><p style="white-space:pre-wrap">${esc(p.about)}</p>` : ''}
    ${dir ? `<div class="pdir"><h3>Только для директора</h3><div class="rp-rows">${[['Контакт', p.contact], ['Телефон / WeChat', p.phone], ['Почта', p.email], ['Комиссия', p.commission], ['Заметка', p.note], ['Студентов сейчас', String(p.students || 0)]]
      .map(([k, v]) => `<div class="rp-r"><span>${k}</span><b>${esc(v || '—')}</b></div>`).join('')}</div></div>` : ''}
    <div class="row" style="margin-top:14px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.width = 'min(980px,96vw)'; el.style.maxWidth = '980px';
    $$('[data-pimg]', el).forEach(i => i.onclick = () => tkViewFile(p.media.find(m => m.id === +i.dataset.pimg)));
    if ($('#pdEdit', el)) $('#pdEdit', el).onclick = () => { close(); form(p); };
    $$('[data-pmdel]', el).forEach(b => b.onclick = run(async () => { if (!confirm('Убрать это фото или видео из карточки вуза?')) return; await api('DELETE', `/api/partners/${p.id}/media/${b.dataset.pmdel}`); close(); S.pnOpen = p.id; viewPartners(); }));
    if ($('#pdUp', el)) $('#pdUp', el).onchange = run(async e => {
      const files = [...e.target.files], prog = $('#pdProg', el);
      for (const [i, f] of files.entries()) {
        const r = await tkUpload(f, pct => { prog.textContent = `Загружаю ${i + 1} из ${files.length}: ${pct}%`; });
        await api('POST', `/api/partners/${p.id}/media`, { attachment_id: r.id });
      }
      close(); toast('Готово'); S.pnOpen = p.id; viewPartners();
    });
  });
  if ($('#addP')) $('#addP').onclick = () => form();
  $$('[data-pn]').forEach(b => b.onclick = () => card(list.find(p => p.id === +b.dataset.pn)));
  if ($('#pnQ')) { let t; $('#pnQ').oninput = e => { clearTimeout(t); t = setTimeout(() => { S.pnQ = e.target.value.trim(); viewPartners(); }, 400); }; if (S.pnQ && document.activeElement === document.body) { const i = $('#pnQ'); i.focus(); i.setSelectionRange(i.value.length, i.value.length); } }
  if (S.pnOpen) { const p = list.find(x => x.id === S.pnOpen); S.pnOpen = 0; if (p) card(p); }
}

// ---------- директор: журнал действий ----------
async function viewAudit() {
  const A = S.audit || (S.audit = { user: '', q: '', kind: '', from: '', to: '', offset: 0, per: '' });
  const qs = new URLSearchParams(Object.entries(A).filter(([k, v]) => k !== 'per' && v !== '' && v !== 0)).toString();
  const d = await api('GET', '/api/audit' + (qs ? '?' + qs : ''));
  const users = S.meta.users;
  const kinds = [['', 'Всё'], ['view', 'Что смотрел'], ['change', 'Что менял'], ['delete', 'Что удалял'], ['fail', 'Где отказано']];
  const dd = n => { const t = new Date(); t.setDate(t.getDate() - n); return t.toISOString().slice(0, 10); };
  const pers = [['', 'Всё время', '', ''], ['today', 'Сегодня', today(), today()], ['yest', 'Вчера', dd(1), dd(1)], ['week', '7 дней', dd(6), today()], ['month', 'Этот месяц', today().slice(0, 8) + '01', today()], ['own', 'Свой период']];
  const who = A.user ? users.find(u => String(u.id) === A.user) : null;
  const dayName = s => s === today() ? 'Сегодня' : s === dd(1) ? 'Вчера' : fd(s);
  let lastDay = '';
  $('#main').innerHTML = `<div class="bar"><div><h1>Журнал действий</h1><p class="sub">Записи удалить нельзя</p></div></div>
    <div class="aupick"><span class="aulbl">Кто</span><div class="chips">${[{ id: '', name: 'Все сотрудники' }, ...users].map(u => `<button class="chip ${String(u.id) === A.user ? 'on' : ''}" data-au="${u.id}">${u.id ? `<span class="ava sm">${esc(initials(u.name))}</span>` : ''}${esc(u.name)}</button>`).join('')}</div></div>
    <div class="aupick"><span class="aulbl">Что</span><div class="chips">${kinds.map(([k, t]) => `<button class="chip ${k === A.kind ? 'on' : ''}" data-ak="${k}">${t}</button>`).join('')}</div></div>
    <div class="aupick"><span class="aulbl">Когда</span><div class="chips">${pers.map(([k, t]) => `<button class="chip ${k === A.per ? 'on' : ''}" data-ap="${k}">${t}</button>`).join('')}
      ${A.per === 'own' ? `<input type="date" id="auFrom" value="${A.from}" title="С даты" style="width:150px"> — <input type="date" id="auTo" value="${A.to}" title="По дату" style="width:150px">` : ''}</div></div>
    <input type="search" id="auQ" class="uq" value="${esc(A.q)}" placeholder="Найти: студент, документ, файл">
    <h3 style="margin:6px 0 10px">${who ? esc(who.name) : 'Все сотрудники'} · найдено записей: ${d.total}</h3>
    <div class="aulist">${d.rows.map(a => { const day = String(a.at).slice(0, 10), head = day !== lastDay ? `<div class="auday">${dayName(day)}</div>` : ''; lastDay = day;
      return `${head}<div class="aurow ${a.ok ? '' : 'bad'}"><span class="autime">${ft(a.at)}</span><span class="auwhat"><b>${esc(a.action)}</b>${a.ok ? '' : ' <span class="tag bad">отказано</span>'}
        ${a.student_id && a.student !== 'удалён' ? ` · <a href="#" data-open="${a.student_id}">${esc(a.student)}</a>` : a.student ? ` · ${esc(a.student)}` : ''}${a.detail ? `<br><span class="sub">${esc(a.detail)}</span>` : ''}</span>
        ${who ? '' : `<span class="auwho">${esc(a.who)}</span>`}<span class="auip sub" title="Компьютер">${esc(a.ip)}</span></div>`; }).join('') || '<p class="sub">Ничего не найдено. Выбери другого сотрудника или другое время.</p>'}</div>
    <div class="row" style="margin-top:10px">${d.offset > 0 ? '<button class="btn" id="auPrev">← Новее</button>' : ''}${d.offset + d.rows.length < d.total ? '<button class="btn" id="auNext">Старее →</button>' : ''}</div>`;
  bindOpen();
  const go = ch => { Object.assign(A, ch, { offset: 0 }); viewAudit(); };
  $$('[data-au]').forEach(b => b.onclick = () => go({ user: b.dataset.au }));
  $$('[data-ak]').forEach(b => b.onclick = () => go({ kind: b.dataset.ak }));
  $$('[data-ap]').forEach(b => b.onclick = () => { const p = pers.find(x => x[0] === b.dataset.ap); go(p[0] === 'own' ? { per: 'own' } : { per: p[0], from: p[2], to: p[3] }); });
  if ($('#auFrom')) { $('#auFrom').onchange = e => go({ from: e.target.value }); $('#auTo').onchange = e => go({ to: e.target.value }); }
  let qT; $('#auQ').oninput = e => { clearTimeout(qT); qT = setTimeout(() => go({ q: e.target.value.trim() }), 600); };
  if (A.q && document.activeElement === document.body) { const q = $('#auQ'); q.focus(); q.setSelectionRange(q.value.length, q.value.length); }
  if ($('#auPrev')) $('#auPrev').onclick = () => { A.offset = Math.max(0, d.offset - 200); viewAudit(); };
  if ($('#auNext')) $('#auNext').onclick = () => { A.offset = d.offset + 200; viewAudit(); };
}

// «Журнал сайтов»: какие сайты сотрудники открывали во встроенном браузере (weblog.go). Только директор/админ.
async function viewSiteLog() {
  const A = S.sitelog || (S.sitelog = { user: '', q: '', kind: '', from: '', to: '', offset: 0, per: '' });
  const qs = new URLSearchParams(Object.entries(A).filter(([k, v]) => k !== 'per' && v !== '' && v !== 0)).toString();
  const d = await api('GET', '/api/weblog' + (qs ? '?' + qs : ''));
  const users = S.meta.users;
  const kinds = [['', 'Все'], ['open', 'Открытые'], ['blocked', 'Заблокированные']];
  const dd = n => { const t = new Date(); t.setDate(t.getDate() - n); return t.toISOString().slice(0, 10); };
  const pers = [['', 'Всё время', '', ''], ['today', 'Сегодня', today(), today()], ['yest', 'Вчера', dd(1), dd(1)], ['week', '7 дней', dd(6), today()], ['month', 'Этот месяц', today().slice(0, 8) + '01', today()], ['own', 'Свой период']];
  const who = A.user ? users.find(u => String(u.id) === A.user) : null;
  const dayName = s => s === today() ? 'Сегодня' : s === dd(1) ? 'Вчера' : fd(s);
  let lastDay = '';
  $('#main').innerHTML = `<div class="bar"><div><h1>Журнал сайтов</h1><p class="sub">Какие сайты открывали во встроенном браузере. Только адрес сайта, без содержимого страниц и переписок.</p></div></div>
    <div class="aupick"><span class="aulbl">Кто</span><div class="chips">${[{ id: '', name: 'Все сотрудники' }, ...users].map(u => `<button class="chip ${String(u.id) === A.user ? 'on' : ''}" data-au="${u.id}">${u.id ? `<span class="ava sm">${esc(initials(u.name))}</span>` : ''}${esc(u.name)}</button>`).join('')}</div></div>
    <div class="aupick"><span class="aulbl">Что</span><div class="chips">${kinds.map(([k, t]) => `<button class="chip ${k === A.kind ? 'on' : ''}" data-ak="${k}">${t}</button>`).join('')}</div></div>
    <div class="aupick"><span class="aulbl">Когда</span><div class="chips">${pers.map(([k, t]) => `<button class="chip ${k === A.per ? 'on' : ''}" data-ap="${k}">${t}</button>`).join('')}
      ${A.per === 'own' ? `<input type="date" id="auFrom" value="${A.from}" title="С даты" style="width:150px"> — <input type="date" id="auTo" value="${A.to}" title="По дату" style="width:150px">` : ''}</div></div>
    <input type="search" id="auQ" class="uq" value="${esc(A.q)}" placeholder="Найти сайт">
    <h3 style="margin:6px 0 10px">${who ? esc(who.name) : 'Все сотрудники'} · найдено: ${d.total}</h3>
    <div class="aulist">${d.rows.map(a => { const day = String(a.at).slice(0, 10), head = day !== lastDay ? `<div class="auday">${dayName(day)}</div>` : ''; lastDay = day;
      return `${head}<div class="aurow ${a.blocked ? 'bad' : ''}"><span class="autime">${ft(a.at)}</span><span class="auwhat"><b>${esc(a.host)}</b>${a.blocked ? ' <span class="tag bad">заблокировано</span>' : ''}${a.title ? `<br><span class="sub">${esc(a.title)}</span>` : ''}</span>
        ${who ? '' : `<span class="auwho">${esc(a.who)}</span>`}</div>`; }).join('') || '<p class="sub">Ничего не найдено. Выбери другого сотрудника или другое время.</p>'}</div>
    <div class="row" style="margin-top:10px">${d.offset > 0 ? '<button class="btn" id="auPrev">← Новее</button>' : ''}${d.offset + d.rows.length < d.total ? '<button class="btn" id="auNext">Старее →</button>' : ''}</div>`;
  const go = ch => { Object.assign(A, ch, { offset: 0 }); viewSiteLog(); };
  $$('[data-au]').forEach(b => b.onclick = () => go({ user: b.dataset.au }));
  $$('[data-ak]').forEach(b => b.onclick = () => go({ kind: b.dataset.ak }));
  $$('[data-ap]').forEach(b => b.onclick = () => { const p = pers.find(x => x[0] === b.dataset.ap); go(p[0] === 'own' ? { per: 'own' } : { per: p[0], from: p[2], to: p[3] }); });
  if ($('#auFrom')) { $('#auFrom').onchange = e => go({ from: e.target.value }); $('#auTo').onchange = e => go({ to: e.target.value }); }
  let qT; $('#auQ').oninput = e => { clearTimeout(qT); qT = setTimeout(() => go({ q: e.target.value.trim() }), 600); };
  if (A.q && document.activeElement === document.body) { const q = $('#auQ'); q.focus(); q.setSelectionRange(q.value.length, q.value.length); }
  if ($('#auPrev')) $('#auPrev').onclick = () => { A.offset = Math.max(0, d.offset - 200); viewSiteLog(); };
  if ($('#auNext')) $('#auNext').onclick = () => { A.offset = d.offset + 200; viewSiteLog(); };
}


// ---------- директор: рабочее время ----------
async function viewTime() {
  const d = await api('GET', '/api/time/day?date=' + S.day);
  const W = S.meta.work, isToday = S.day === today();
  const mins = t => { const m = /(\d\d):(\d\d)/.exec(ft(t) || ''); return m ? +m[1] * 60 + +m[2] : null; };
  const lateBy = p => { const c = mins(p.came), [h, m] = String(W.start).split(':').map(Number); return p.late && c != null ? Math.max(0, c - (h * 60 + m)) : 0; };
  const counts = { green: 0, yellow: 0, red: 0 };
  d.rows.forEach(p => { if (p.live && counts[p.live.color] != null) counts[p.live.color]++; });
  const gone = p => (p.breaks || 0) + (p.idle_min || 0); // перерывы плюс сейчас: программа закрыта
  const leftTxt = p => p.left ? '' : !p.came ? '—' : !isToday ? 'не отметил уход' : p.idle_min ? 'нет на месте' : 'ещё на работе';
  const now = p => p.live ? `<span class="live ${p.live.color}"><i aria-hidden="true"></i><span>${esc(p.live.text)}</span></span>` : `<span class="sub">${esc(p.status_text)}</span>`;
  $('#main').innerHTML = `<div class="bar"><div><h1>Рабочее время</h1></div>
    <div class="smonth"><button class="btn" id="tdPrev" aria-label="Прошлый день">‹</button><input type="date" id="dayP" value="${S.day}" style="width:170px"><button class="btn" id="tdNext" aria-label="Следующий день" ${isToday ? 'disabled' : ''}>›</button></div></div>
    ${isToday ? `<div class="tiles"><div class="tile ok"><span class="sub">Работают</span><b>${counts.green}</b></div><div class="tile warn"><span class="sub">Обед или отошли</span><b>${counts.yellow}</b></div><div class="tile ${counts.red ? 'bad' : ''}"><span class="sub">Нет на месте</span><b>${counts.red}</b></div></div>` : ''}
    <div class="tablewrap"><table class="ttbl"><tr><th>Сотрудник</th>${isToday ? '<th>Сейчас</th>' : ''}<th>Пришёл</th><th>Ушёл</th><th class="n">Не было на месте</th><th class="n">Отработал</th><th class="n">Штрафы за ${esc(monthLabel(S.day.slice(0, 7)).toLowerCase())}</th></tr>
    ${d.rows.map((p, i) => `<tr class="click" data-ti="${i}"><td><span class="tname"><span class="ava">${esc(initials(p.name))}</span><span><b>${esc(p.name)}</b><br><span class="sub">${esc(S.meta.roles[p.role] || p.role || '')}</span></span></span></td>
      ${isToday ? `<td>${now(p)}</td>` : ''}
      <td>${p.came ? `<b>${ft(p.came)}</b>${lateBy(p) ? `<br><span class="badt">опоздал на ${hmin(lateBy(p))}</span>` : ''}` : '<span class="sub">не пришёл</span>'}</td>
      <td>${p.left ? `<b>${ft(p.left)}</b>${p.auto_left ? '<br><span class="sub" title="Не нажал «Закончить работу»: взято время последней активности или конец дня">сам не отметил</span>' : ''}` : `<span class="sub">${leftTxt(p)}</span>`}</td>
      <td class="n">${gone(p) ? `<b class="${p.idle_min ? 'badt' : ''}">${hmin(gone(p))}</b>${p.idle_min ? `<br><span class="sub">программа закрыта с ${ft(p.idle_from)}</span>` : (p.aways || []).length ? `<br><span class="sub">отходил ${p.aways.length} ${plural(p.aways.length, 'раз', 'раза', 'раз')}</span>` : ''}` : p.came ? '0' : '—'}</td>
      <td class="n">${p.worked_min != null ? hmin(p.worked_min) : '—'}${p.overtime_min ? `<br><span class="sub">+${hmin(p.overtime_min)} сверх</span>` : ''}</td>
      <td class="n">${p.fines_month ? `<b class="badt">${money(p.fines_month)}</b>` : '<span class="sub">нет</span>'}</td></tr>`).join('') || `<tr><td colspan="7" class="sub">Сотрудников пока нет.</td></tr>`}</table></div>`;
  const day = n => { const t = new Date(S.day + 'T12:00:00'); t.setDate(t.getDate() + n); S.day = t.toISOString().slice(0, 10); if (S.day > today()) S.day = today(); viewTime(); };
  $('#dayP').onchange = e => { S.day = e.target.value || today(); viewTime(); };
  $('#tdPrev').onclick = () => day(-1); $('#tdNext').onclick = () => day(1);
  // нажал на сотрудника — его профиль (общий для всей программы), а в нём рабочий день, отлучки и штрафы за месяц
  $$('[data-ti]').forEach(r => r.onclick = run(async () => {
    const p = d.rows[+r.dataset.ti], vn = S.meta.violations || {};
    const fc = Object.entries(p.fine_counts || {}).filter(([, n]) => n).map(([k, n]) => `${esc(vn[k] || k)}: ${n}`).join(', ');
    const html = `<h3 style="margin:4px 0 0">${T('Рабочий день')} ${fd(S.day)}${isToday && p.live ? ' · ' + esc(p.live.text) : ''}</h3>
      <div class="rp-rows" style="margin:8px 0 12px">${[['Пришёл', p.came ? ft(p.came) + (lateBy(p) ? ` <span class="badt">(опоздал на ${hmin(lateBy(p))})</span>` : '') : 'не пришёл'],
        ['Ушёл', p.left ? ft(p.left) : leftTxt(p)], ['Отработал', p.worked_min != null ? hmin(p.worked_min) : '—'],
        ['Не было на месте', gone(p) ? hmin(gone(p)) + (p.idle_min ? ` (программа закрыта с ${ft(p.idle_from)})` : '') : '0'], [`Штрафы за ${esc(monthLabel(S.day.slice(0, 7)).toLowerCase())}`, p.fines_month ? `<span class="badt">${money(p.fines_month)}</span>` : 'нет']]
        .map(([k, v]) => `<div class="rp-r"><span>${k}</span><b>${v}</b></div>`).join('')}</div>
      ${(p.aways || []).length ? `<h3>Когда отходил</h3>${p.aways.map(a => `<div class="sub">${ft(a.start)} — ${esc(a.title.toLowerCase())}, ${a.minutes} мин</div>`).join('')}` : ''}
      ${fc ? `<p class="sub" style="margin-top:10px">За месяц: ${fc}.</p>` : ''}`;
    await openProfile(p.id, { html, acts: [['Штрафы и зарплата', '', () => { S.month = S.day.slice(0, 7); S.view = 'payexec'; render(); }]] });
  }));
}


// ---------- директор: «Зарплата» — кому сколько платить (отдел исполнения и продажники вместе) ----------
// Главное — сколько осталось выплатить каждому. Нажал на человека — подробности: оклад, премия, штрафы,
// у продажника — недели и проценты с продаж.
async function viewPayAll() {
  const M = S.month || (S.month = thisMonth());
  const [d, s] = await Promise.all([api('GET', '/api/payroll?month=' + M), api('GET', '/api/salespay?month=' + M).catch(() => null)]);
  if (S.view !== 'pay') return;
  const W = d.window || {};
  // «Зарплата» одним списком (Iliyar, 2026-12-18): сотрудники по отделам; в строке — из чего сумма, выплачено (вместе
  // с авансами) и осталось; нажал — ниже раскрывается карточка: дни, оклад, премия (только отдел исполнения), итог начислений.
  const ex = d.rows.map((p, i) => ({ i, key: 'e' + i, kind: 'ex', uid: p.user_id, name: p.name, label: p.label, p, group: S.meta.roles[p.role] || p.label || 'Отдел исполнения',
    what: `оклад ${money(p.salary_due)} + премия ${money(p.bonus_after)}${p.overtime_pay ? ` + переработка ${money(p.overtime_pay)}` : ''}${p.fines ? ` − штрафы ${money(p.fines)}` : ''}`,
    total: p.total, cash: p.tracked ? p.paid : 0, paid: (p.tracked ? p.paid : 0) + (p.advance || 0), left: p.tracked ? p.left : p.to_pay,
    grid: [['Отработано дней', `${p.days_paid} из ${p.days_month}`],
      ['Оклад', money(p.salary_due) + (p.salary_due !== p.salary ? ` <span class="sub">из ${money(p.salary)}</span>` : '')],
      ['Премия', money(p.bonus_after) + (p.bonus !== p.bonus_after ? ` <span class="sub">из ${money(p.bonus)}</span>` : '')],
      p.fines ? ['Штрафы', `<span style="color:var(--bad)">−${money(p.fines)}</span>`] : null,
      p.overtime_pay ? ['Переработка', `${hmin(p.overtime_min)} · ${money(p.overtime_pay)}`] : null,
      ['Итог начислений', `<b>${money(p.total)}</b>`],
      p.advance ? ['Аванс за месяц', money(p.advance)] : null] }));
  // продажники: оклад + бонус с продаж (премии нет); меньше 2 продаж за месяц — оклад не начисляется (salespay.go spMinSales)
  const sl = (s ? s.rows : []).map(r => ({ key: 's' + r.staff_id, kind: 'sl', sid: r.staff_id, uid: r.user_id, name: r.name, group: 'Продажники',
    role: (s.kinds || {})[r.kind] || 'Продажник',
    what: `${r.salary_lost ? 'оклад не начислен' : `оклад ${money(r.salary)}`} + бонус ${money(r.sales_bonus)}${r.deals_n ? ` (${spDeals(r.deals_n)})` : ''}${r.manual ? ` + ${money(r.manual)}` : ''}${r.deduction ? ` − ${money(r.deduction)}` : ''}`,
    total: r.gross, paid: r.settle.paid_total, left: r.settle.net_remaining,
    grid: [r.min_sales ? ['Продаж за месяц', `${r.sales} из ${r.min_sales} нужных` + (r.sales < r.min_sales ? ' <span class="tag bad">мало</span>' : '')] : null,
      ['Оклад', r.salary_lost ? `<span style="color:var(--bad)">не начислен</span> <span class="sub">— меньше ${r.min_sales} продаж; оклад ${money(r.salary_lost)}</span>` : money(r.salary)],
      ['Бонус с продаж', money(r.sales_bonus) + (r.deals_n ? ` <span class="sub">${spDeals(r.deals_n)}</span>` : '')],
      r.manual ? ['Начисления', money(r.manual)] : null,
      r.deduction ? ['Удержания', `<span style="color:var(--bad)">−${money(r.deduction)}</span>`] : null,
      ['Итог начислений', `<b>${money(r.gross)}</b>`],
      r.advance ? ['Аванс за месяц', money(r.advance)] : null] }));
  const sum = (l, k) => l.reduce((a, x) => a + (x[k] || 0), 0);
  const all = [...ex, ...sl], leftAll = sum(all, 'left');
  const groups = [];
  // в списке — люди из «Сотрудников» (Iliyar: «очень много сотрудников», «кто добавляется в Сотрудники — сюда»).
  // Карточки зарплаты продаж без учётки в программе (перенесены из Бугмашины, ушедшие) — внизу, свёрнуто;
  // там же те, кому в этом месяце ничего не начислено, не выплачено и не должно
  /* «здесь лишние сотрудники» (Iliyar, 1.19.20): в основном списке — только работающие из «Сотрудников». Уволенные и
     удалённые отдела исполнения приходят с сервера, только если им должны или были выплаты (timework.go hPayroll) */
  const staffIds = new Set((S.meta.users || []).filter(u => u.active && !u.deleted).map(u => u.id));
  const noAcc = [...ex.filter(x => x.p.gone), ...sl.filter(x => !x.uid || !staffIds.has(x.uid))];
  const idle = all.filter(x => !noAcc.includes(x) && !x.total && !x.paid && !x.left);
  for (const x of all) { if (idle.includes(x) || noAcc.includes(x)) continue; let g = groups.find(([t]) => t === x.group); if (!g) groups.push(g = [x.group, []]); g[1].push(x); }
  const opened = S.payOpen || (S.payOpen = new Set());
  const ava = x => { const ph = photoOf(x.uid); return ph ? `<img src="${ph}" alt="">` : esc(sInitials(x.name)); };
  const leftCell = x => x.left > 0 ? `<b class="${W.late ? 'badt' : ''}">${money(x.left)}</b>` : x.left < 0 ? `<span class="tag acc">переплата ${money(-x.left)}</span>` : '<span class="tag ok">выплачено</span>';
  const row = x => { const open = opened.has(x.key); return `<div class="srow${open ? ' open' : ''}" data-pk="${x.key}">
    <div class="srow-h" role="button" tabindex="0" aria-expanded="${open}">
      <span class="srow-av" aria-hidden="true">${ava(x)}</span>
      <span class="srow-main"><b>${esc(x.name)}</b><span class="srow-u">${x.role ? esc(x.role) + ' · ' : ''}${x.what}</span></span>
      <span class="pay-n"><span class="sub">Выплачено</span><b>${money(x.paid)}</b></span>
      <span class="pay-n"><span class="sub">Осталось</span>${leftCell(x)}</span>
      <span class="pay-btn">${x.left > 0 ? `<button class="btn sm p" data-pay="${x.key}">Выплатить</button>` : ''}</span>
      <span class="srow-chev" aria-hidden="true">›</span>
    </div>
    <div class="srow-b" ${open ? '' : 'hidden'}><div class="srow-grid">${x.grid.filter(Boolean).map(([k, v]) => `<div><span class="sub">${k}</span><div>${v}</div></div>`).join('')}</div>
      <div class="row" style="margin-top:10px"><button class="btn" data-more="${x.key}">Подробно</button>${x.uid ? `<button class="btn" data-adv="${x.key}">Аванс</button>` : ''}</div></div></div>`; };
  const advN = S.badges.advances || 0;
  $('#main').innerHTML = `<div class="bar"><div><h1>Зарплата</h1><p class="sub">Начислено ${money(sum(all, 'total'))} · выплачено ${money(sum(all, 'paid'))} · осталось <b>${money(leftAll)}</b>${W.from ? ` · срок выплаты ${fd(W.from).slice(0, 5)}–${fd(W.to)}${W.late && leftAll > 0 ? ' <span class="tag bad">срок прошёл</span>' : ''}` : ''}</p></div>
      <div class="row"><button class="btn" id="paAdv">Заявки на аванс${advN ? ` <span class="cnt">${advN}</span>` : ''}</button>
      <div class="smonth"><button class="btn" id="paPrev" aria-label="Прошлый месяц">‹</button><b>${esc(monthLabel(M))}</b><button class="btn" id="paNext" aria-label="Следующий месяц">›</button></div></div></div>
    ${groups.map(([t, l]) => `<div class="pay-grp"><h3>${esc(t)}</h3><span class="sub">${l.length} · осталось ${money(sum(l, 'left'))}</span>${t === 'Продажники' ? '<a href="#" data-go="spay">Ведомость по неделям</a>' : ''}</div>
      <div class="slist">${l.map(row).join('')}</div>`).join('')}
    ${noAcc.length ? `<details class="pay-idle" data-pi="acc" ${S.payNoAccOpen ? 'open' : ''}><summary>Уволены и нет в «Сотрудниках» (${noAcc.length})${noAcc.some(x => x.left > 0) ? ` · <span style="color:var(--bad)">кому-то из них должны ${money(sum(noAcc.filter(x => x.left > 0), 'left'))}</span>` : ''}</summary>
      <p class="sub" style="margin:6px 0">Уволенные (отключены или удалены в «Сотрудниках») — здесь, только пока им должны или в этом месяце им платили; за месяцы, когда они не работали, ничего не начисляется. Карточки продаж без учётки — перенесены из Бугмашины: убрать насовсем — «Подробно» → «Удалить». Если человек работает — заведи или включи его в «Сотрудниках».</p>
      <div class="slist">${noAcc.map(row).join('')}</div></details>` : ''}
    ${idle.length ? `<details class="pay-idle" data-pi="idle" ${S.payIdleOpen ? 'open' : ''}><summary>Без начислений в этом месяце (${idle.length})</summary>
      <p class="sub" style="margin:6px 0">Им ничего не начислено и не выплачено. Ушедших продажников можно убрать: «Подробно» → «Удалить».</p>
      <div class="slist">${idle.map(row).join('')}</div></details>` : ''}
    ${!all.length ? '<p class="sub">Сотрудников с зарплатой пока нет. Оклад задаётся в «Сотрудниках».</p>' : ''}
    <p class="sub" style="margin-top:12px">Нажми на сотрудника — ниже раскроется расчёт. «Выплачено» — вместе с авансами. Подробная таблица отдела исполнения (дни, штрафы, переработка) — <a href="#" data-go="payexec">здесь</a>.</p>`;
  const exDetail = x => modal(`<h2>${esc(x.label || x.name)} · ${esc(monthLabel(M))}</h2><p class="sub">${esc(x.name)}</p>
      <div class="rp-rows" style="border:0;padding:0">${[
        ['Отработано дней', `${x.p.days_paid} из ${x.p.days_month}`],
        ['Оклад', money(x.p.salary_due) + (x.p.salary_due !== x.p.salary ? ` <span class="sub">из ${money(x.p.salary)}</span>` : '')],
        ['Премия', money(x.p.bonus_after) + (x.p.bonus !== x.p.bonus_after ? ` <span class="sub">из ${money(x.p.bonus)}</span>` : '')],
        x.p.fines ? ['Штрафы', `<span style="color:var(--bad)">−${money(x.p.fines)}</span>`] : null,
        x.p.overtime_pay ? ['Переработка', `${hmin(x.p.overtime_min)} · ${money(x.p.overtime_pay)}`] : null,
        ['Итого начислено', `<b>${money(x.p.total)}</b>`],
        x.p.advance ? ['Аванс уже выдан', `−${money(x.p.advance)}`] : null,
        x.p.carry ? ['Долг прошлых месяцев', money(x.p.carry)] : null,
        ['Выплачено', money(x.cash)],
        ['Осталось выплатить', `<b>${money(x.left)}</b>`]].filter(Boolean).map(([k, v]) => `<div class="rp-r"><span>${k}</span><b>${v}</b></div>`).join('')}</div>
      ${x.p.violations && x.p.violations.length ? `<h3 style="margin-top:14px">Нарушения</h3>${x.p.violations.map(v => `<div class="sub">${fd(v.day)} · ${esc(v.title)}${v.excused ? ' (отменено)' : v.warning ? ' (предупреждение)' : ` · −${money(v.amount)}`}</div>`).join('')}` : ''}
      <div class="row" style="margin-top:14px">${x.left > 0 && x.p.tracked ? '<button class="btn p" id="pdPay">Выплатить</button>' : ''}<button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    if ($('#pdPay', el)) $('#pdPay', el).onclick = () => { close(); salaryPayDialog(x.p, d.month); };
  });
  const byKey = k => all.find(x => x.key === k);
  $$('.slist .srow-h').forEach(h => {
    const toggle = () => {
      const row = h.closest('.srow'), b = row.querySelector('.srow-b'), open = b.hasAttribute('hidden');
      if (open) b.removeAttribute('hidden'); else b.setAttribute('hidden', '');
      row.classList.toggle('open', open); h.setAttribute('aria-expanded', open ? 'true' : 'false');
      if (open) opened.add(row.dataset.pk); else opened.delete(row.dataset.pk);
    };
    h.onclick = e => { if (e.target.closest('button,a') || e.detail > 1) return; toggle(); };
    h.onkeydown = e => { if (e.target === h && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); toggle(); } };
  });
  // картинка сотрудника не открылась — инициалы
  $$('.slist .srow-av img').forEach(i => i.onerror = () => { const x = byKey(i.closest('.srow').dataset.pk); i.replaceWith(sInitials(x ? x.name : '')); });
  $$('[data-pay]').forEach(b => b.onclick = e => {
    e.stopPropagation(); const x = byKey(b.dataset.pay);
    if (x.kind === 'ex') { if (x.p.tracked) salaryPayDialog(x.p, d.month); else exDetail(x); } else spRowDialog(M, x.sid);
  });
  $$('[data-more]').forEach(b => b.onclick = () => { const x = byKey(b.dataset.more); if (x.kind === 'ex') exDetail(x); else spRowDialog(M, x.sid); });
  $('#paAdv').onclick = () => { S.view = 'advances'; render(); };
  $$('.pay-idle').forEach(d => d.ontoggle = () => { if (d.dataset.pi === 'acc') S.payNoAccOpen = d.open; else S.payIdleOpen = d.open; });
  // «Аванс»: директор сам записывает выданный аванс (сотрудник забыл попросить, дали лично) — сразу «выплачено»
  $$('[data-adv]').forEach(b => b.onclick = () => { const x = byKey(b.dataset.adv); modal(`<h2>Аванс: ${esc(x.name)}</h2>
      <p class="sub">Запишется как уже выданный и вычтется из зарплаты за ${esc(monthLabel(M))}. Ошибся — «Заявки на аванс» → «Отменить выплату».</p>
      <form id="gaF" style="display:grid;gap:10px"><label class="f">Сумма, ₸<input type="number" name="amount" min="1" step="1" required></label>
        <label class="f">Как выдали<select name="method"><option value="cash">Наличными</option><option value="kaspi">Переводом на Kaspi</option></select></label>
        <label class="f">Комментарий<input name="comment" maxlength="200" placeholder="Например: попросил лично"></label>
        <div class="row"><button class="btn p">Записать аванс</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
      $('[name=amount]', el).focus();
      $('#gaF', el).onsubmit = run(async e => { e.preventDefault(); const f = e.target;
        await api('POST', '/api/advances/give', { user_id: x.uid, amount: +f.amount.value, method: f.method.value, comment: f.comment.value, month: M });
        close(); toast('Аванс записан'); viewPayAll(); });
    }); });
  $$('[data-go]').forEach(a => a.onclick = e => { e.preventDefault(); S.view = a.dataset.go; if (a.dataset.go === 'spay') S.spay = { tab: 'sheet', month: M }; render(); });
  $('#paPrev').onclick = () => { S.month = shiftMonth(M, -1); viewPayAll(); };
  $('#paNext').onclick = () => { S.month = shiftMonth(M, 1); viewPayAll(); };
}

// ---------- директор: зарплата отдела исполнения (дни, штрафы, переработка) ----------
async function viewPay() {
  const d = await api('GET', '/api/payroll?month=' + S.month);
  const vname = S.meta.violations, T = d.totals || {}, W = d.window || {}, R = d.rules || {};
  const tracked = d.rows.some(p => p.tracked);
  const fineOrder = R.fine_order === 'bonus' ? 'только с премии (оклад не уменьшается)' : 'сначала с премии, когда премия кончилась — с оклада';
  const warnKinds = Object.entries(R.warn_first || {}).filter(([, v]) => v).map(([k]) => (vname[k] || k).toLowerCase());
  const neg = n => n ? `<span class="tag bad">−${money(n)}</span>` : '0';
  const left = p => p.left > 0 ? `<b class="${W.late ? 'badt' : ''}">${money(p.left)}</b>` : p.left < 0 ? `<span class="tag acc" title="Выплачено больше, чем начислено: уменьшит следующий месяц">переплата ${money(-p.left)}</span>` : '<span class="tag ok">выплачено</span>';
  $('#main').innerHTML = `<div class="bar"><div><h1>Зарплата и премии</h1><p class="sub">Видит только директор. Штрафы снимаются ${fineOrder}. ${warnKinds.length ? 'Первое нарушение за месяц — предупреждение: ' + esc(warnKinds.join(', ')) + '.' : 'Предупреждений нет: каждое нарушение — сразу штраф.'} ${R.by_days ? 'Оклад начисляется за отработанные дни.' : ''} Правила меняются в «Настройках».</p></div>
    <input type="month" id="mP" value="${S.month}" style="width:180px"></div>
    <div class="tiles"><div class="tile"><span class="sub">Всем за ${esc(monthLabel(d.month).toLowerCase())}</span><b>${money(T.total)}</b><span class="sub">начислено</span></div>
      ${tracked ? `<div class="tile"><span class="sub">К выплате с долгами и авансами</span><b>${money(T.due)}</b></div>
      <div class="tile ok"><span class="sub">Выплачено</span><b>${money(T.paid)}</b></div>
      <div class="tile ${T.left > 0 ? (W.late ? 'bad' : 'warn') : 'ok'}"><span class="sub">Осталось выплатить</span><b>${money(T.left)}</b></div>` : ''}
      <div class="tile ${W.late && T.left > 0 ? 'bad' : ''}"><span class="sub">Срок выплаты</span><b>${fd(W.from).slice(0, 5)}–${fd(W.to)}</b><span class="sub">${W.late && T.left > 0 ? 'срок прошёл' : 'с 1 по ' + (+String(W.to).slice(8)) + ' число'}</span></div></div>
    ${!tracked ? `<div class="banner">Выплаты в программе ведутся с ${esc(monthLabel(R.track_from).toLowerCase())}. Этот месяц посчитан по прежним правилам.</div>` : ''}
    <div class="tablewrap"><table><tr><th>Сотрудник</th><th class="n">Дни</th><th class="n">Оклад</th><th class="n">Премия</th><th class="n">Штрафы</th><th class="n">Переработка</th><th class="n">Итого</th><th class="n">Аванс</th>${tracked ? '<th class="n">Долг прошлых месяцев</th><th class="n">К выплате</th><th class="n">Выплачено</th><th class="n">Осталось</th><th></th>' : '<th class="n">К выплате</th>'}</tr>
    ${d.rows.map((p, i) => `<tr class="click" data-pi="${i}"><td>${ulabel(p)}${p.gone ? ' <span class="tag">уволен</span>' : ''}</td>
      <td class="n">${p.days_paid}<span class="sub"> из ${p.days_month}</span></td>
      <td class="n">${money(p.salary_due)}${p.by_days && p.salary_due !== p.salary ? `<br><span class="sub">из ${money(p.salary)}</span>` : ''}</td>
      <td class="n">${money(p.bonus_after)}<br><span class="sub">из ${money(p.bonus)}</span></td>
      <td class="n">${p.fines ? `${neg(p.fines)}${p.salary_fine ? `<br><span class="sub">с оклада ${money(p.salary_fine)}</span>` : ''}` : '0'}${Object.keys(p.counts).length ? `<br><span class="sub" title="${esc(Object.entries(p.counts).map(([k, n]) => `${vname[k]}: ${n}`).join(', '))}">нарушений: ${Object.values(p.counts).reduce((a, n) => a + n, 0)}</span>` : ''}</td>
      <td class="n">${p.overtime_min ? hmin(p.overtime_min) + '<br>' + money(p.overtime_pay) : '—'}</td><td class="n"><b>${money(p.total)}</b></td><td class="n">${p.advance ? `<span class="tag warn">−${money(p.advance)}</span>` : '0'}</td>
      ${p.tracked ? `<td class="n">${p.carry ? (p.carry > 0 ? `<span class="tag warn">+${money(p.carry)}</span>` : `<span class="tag acc">−${money(-p.carry)}</span>`) : '0'}</td><td class="n"><b>${money(p.due)}</b></td><td class="n">${money(p.paid)}</td><td class="n">${left(p)}</td>
        <td class="n"><button class="btn sm ${p.left > 0 ? 'p' : ''}" data-paypi="${i}">Выплата</button></td>` : tracked ? '<td colspan="5"></td>' : `<td class="n"><b>${money(p.to_pay)}</b></td>`}</tr>
      <tr class="hidden" data-pd="${i}"><td colspan="${tracked ? 13 : 9}" style="background:var(--pan)">
        ${p.payments.length ? `<div style="margin-bottom:8px"><b>Выплаты за месяц:</b> ${p.payments.map(x => `<span class="row" style="display:inline-flex;gap:6px;margin-right:12px">${fd(x.paid_on)} — ${money(x.amount)}${x.note ? ` <span class="sub">(${esc(x.note)})</span>` : ''}<button class="btn sm" data-pdel="${x.id}" title="Удалить ошибочную отметку">✕</button></span>`).join('')}</div>` : ''}
        ${p.violations.length ? p.violations.map(v => `<div class="row" style="padding:3px 0"><span style="min-width:90px">${fd(v.day)}</span><span style="flex:1">${esc(v.title)}${v.minutes ? `, ${v.minutes} мин` : ''} · <span class="sub">${esc(v.note)}</span></span>
        ${v.excused ? '<span class="tag">отменено</span>' : v.warning ? '<span class="tag warn">предупреждение</span>' : `<span class="tag bad">−${money(v.amount)}</span>`}
        <button class="btn sm" data-ex="${v.id}" data-v="${v.excused ? 0 : 1}">${v.excused ? 'Вернуть' : 'Отменить (уважительная причина)'}</button></div>`).join('') : '<span class="sub">Нарушений нет</span>'}</td></tr>`).join('')}
    <tr class="total"><td><b>Итого всем</b></td><td></td><td class="n">${money(d.rows.reduce((a, p) => a + p.salary_due, 0))}</td><td class="n">${money(d.rows.reduce((a, p) => a + p.bonus_after, 0))}</td><td class="n">${T.fines ? neg(T.fines) : '0'}</td><td class="n">${money(d.rows.reduce((a, p) => a + p.overtime_pay, 0))}</td><td class="n"><b>${money(T.total)}</b></td><td class="n">${T.advance ? '−' + money(T.advance) : '0'}</td>
      ${tracked ? `<td class="n">${money(T.carry)}</td><td class="n"><b>${money(T.due)}</b></td><td class="n">${money(T.paid)}</td><td class="n"><b>${money(T.left)}</b></td><td></td>` : `<td class="n"><b>${money(T.to_pay)}</b></td>`}</tr></table></div>
    <p class="sub">Штрафы: опоздание ${money(d.fines.late)}, просрочка ${money(d.fines.overdue)}, перерыв сверх лимита ${money(d.fines.break)}. Нажми на строку, чтобы увидеть нарушения и выплаты. «Долг прошлых месяцев» — то, что не выплачено раньше: он прибавляется к этому месяцу. Свой расчёт сотрудник не видит: раздела «Моя зарплата» у сотрудников нет.</p>
    <p class="sub"><b>Покажите схему бухгалтеру.</b> По Трудовому кодексу РК штрафовать работника из зарплаты нельзя: можно не доплачивать премию по положению о премировании. Порядок списания меняется в «Настройках» → «Штрафы и зарплата».</p>`;
  $('#mP').onchange = e => { S.month = e.target.value || thisMonth(); viewPay(); };
  $$('[data-pi]').forEach(r => r.onclick = e => { if (e.target.closest('button')) return; $(`[data-pd="${r.dataset.pi}"]`).classList.toggle('hidden'); });
  $$('[data-ex]').forEach(b => b.onclick = run(async e => { e.stopPropagation(); await api('POST', `/api/violations/${b.dataset.ex}/excuse`, { excused: b.dataset.v === '1' }); viewPay(); }));
  $$('[data-pdel]').forEach(b => b.onclick = run(async e => { e.stopPropagation(); if (!confirm('Удалить отметку о выплате? Сумма снова станет невыплаченной.')) return; await api('DELETE', '/api/payroll/pay/' + b.dataset.pdel); toast('Отметка удалена'); viewPay(); }));
  $$('[data-paypi]').forEach(b => b.onclick = e => { e.stopPropagation(); salaryPayDialog(d.rows[+b.dataset.paypi], d.month); });
}

// «Выплата»: директор отмечает, сколько выплатил — всё или часть. Остаток перейдёт долгом на следующий месяц.
function salaryPayDialog(p, month) {
  modal(`<h2>Выплата: ${esc(p.name)}</h2>
    <p>За ${esc(monthLabel(month).toLowerCase())} к выплате <b>${money(p.due)}</b>${p.carry ? ` (из них долг прошлых месяцев ${money(p.carry)})` : ''}. Уже выплачено ${money(p.paid)}, осталось <b>${money(p.left)}</b>.</p>
    <form id="spF" style="display:grid;gap:10px">
      <div class="grid2"><label class="f">Сколько выплатил, ₸<input type="number" name="amount" step="1" min="1" required value="${Math.max(0, p.left)}"></label>
      <label class="f">Когда<input type="date" name="paid_on" value="${today()}" required></label></div>
      <label class="f">Примечание (необязательно)<input type="text" name="note" maxlength="300" placeholder="Kaspi, наличными…"></label>
      <p class="sub" id="spLeft"></p>
      <div class="row"><button class="btn p">Отметить выплату</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    const f = $('#spF', el);
    const hint = () => { const a = Math.round(+f.amount.value || 0), rest = p.left - a; $('#spLeft', el).textContent = a <= 0 ? '' : rest > 0 ? `Выплатил ${money(a)}, осталось ${money(rest)} — перейдёт долгом на следующий месяц.` : rest < 0 ? `Это на ${money(-rest)} больше, чем осталось: переплата уменьшит следующий месяц.` : 'Месяц будет выплачен полностью.'; };
    f.amount.oninput = hint; hint();
    f.onsubmit = run(async e => {
      e.preventDefault();
      await api('POST', '/api/payroll/pay', { user_id: p.user_id, month, amount: Math.round(+f.amount.value), paid_on: f.paid_on.value, note: f.note.value });
      close(); toast('Выплата отмечена'); (VIEWS[S.view] || viewPay)();
    });
  });
}

// ---------- сотрудник: моя зарплата ----------
async function viewMyPay() {
  const d = await api('GET', '/api/me/pay?month=' + S.month);
  const p = d.pay, W = d.window || {}, vn = S.meta.violations;
  const row = (t, v, sub = '') => `<tr><td>${t}${sub ? `<br><span class="sub">${sub}</span>` : ''}</td><td class="n">${v}</td></tr>`;
  $('#main').innerHTML = `<div class="bar"><div><h1>Моя зарплата</h1><p class="sub">Видишь только ты и директор. Зарплата за месяц выплачивается с ${fd(W.from)} по ${fd(W.to)}.</p></div><input type="month" id="mP" value="${S.month}" style="width:180px"></div>
    <div class="tiles"><div class="tile"><span class="sub">Начислено за месяц</span><b>${money(p.total)}</b></div>
      ${p.advance ? `<div class="tile warn"><span class="sub">Аванс</span><b>−${money(p.advance)}</b></div>` : ''}
      ${p.carry ? `<div class="tile ${p.carry > 0 ? 'warn' : ''}"><span class="sub">${p.carry > 0 ? 'Долг с прошлых месяцев' : 'Переплата прошлых месяцев'}</span><b>${money(Math.abs(p.carry))}</b></div>` : ''}
      ${p.tracked ? `<div class="tile"><span class="sub">К выплате</span><b>${money(p.due)}</b></div>
      <div class="tile ok"><span class="sub">Выплачено</span><b>${money(p.paid)}</b></div>
      <div class="tile ${p.left > 0 ? 'bad' : 'ok'}"><span class="sub">Осталось получить</span><b>${money(Math.max(0, p.left))}</b></div>` : `<div class="tile"><span class="sub">К выплате</span><b>${money(p.to_pay)}</b></div>`}</div>
    <div class="grid2" style="grid-template-columns:repeat(auto-fit,minmax(320px,1fr))">
      <div class="panel"><h3>Как посчитано</h3><table class="plain">
        ${row('Оклад', money(p.salary_due), p.by_days ? `за ${p.days_paid} из ${p.days_month} рабочих дней, полный оклад ${money(p.salary)}` : '')}
        ${row('Премия', money(p.bonus_after), p.deductions ? `из ${money(p.bonus)}, снято ${money(p.deductions)}` : '')}
        ${p.salary_fine ? row('Штраф с оклада', '−' + money(p.salary_fine), 'премии не хватило на все штрафы') : ''}
        ${p.overtime_pay ? row('Переработка', money(p.overtime_pay), hmin(p.overtime_min)) : ''}
        ${row('<b>Итого за месяц</b>', '<b>' + money(p.total) + '</b>')}
        ${p.advance ? row('Аванс', '−' + money(p.advance)) : ''}
        ${p.carry ? row(p.carry > 0 ? 'Не выплачено за прошлые месяцы' : 'Переплата за прошлые месяцы', (p.carry > 0 ? '+' : '−') + money(Math.abs(p.carry))) : ''}
        ${p.tracked ? row('<b>К выплате</b>', '<b>' + money(p.due) + '</b>') : ''}</table></div>
      <div class="panel"><h3>Выплаты</h3>${p.payments.length ? `<table class="plain">${p.payments.map(x => row(fd(x.paid_on) + (x.note ? ` <span class="sub">${esc(x.note)}</span>` : ''), money(x.amount))).join('')}</table>` : '<p class="sub">Пока не было.</p>'}
        ${p.tracked ? `<p>Осталось получить: <b>${money(Math.max(0, p.left))}</b></p><p class="sub">Что не выплачено за месяц, переходит на следующий.</p>` : ''}</div></div>
    <div class="panel"><h3>Правила</h3><ul>${(d.rules || []).map(x => `<li>${esc(x)}</li>`).join('')}</ul></div>
    <h2>Нарушения за месяц</h2><div class="tablewrap"><table><tr><th>Дата</th><th>Что</th><th class="n">Штраф</th></tr>
    ${p.violations.map(v => `<tr><td>${fd(v.day)}</td><td>${esc(vn[v.kind])}${v.minutes ? `, ${v.minutes} мин` : ''}<br><span class="sub">${esc(v.note)}</span></td><td class="n">${v.excused ? '<span class="tag">отменено директором</span>' : v.warning ? '<span class="tag warn">предупреждение</span>' : `<span class="tag bad">−${money(v.amount)}</span>`}</td></tr>`).join('') || '<tr><td colspan="3" class="sub">Нарушений нет</td></tr>'}</table></div>`;
  $('#mP').onchange = e => { S.month = e.target.value || thisMonth(); viewMyPay(); };
  firstPing();
}

// ---------- аванс (перенос из Бугмашины) ----------
// Сотрудник просит часть зарплаты заранее, директор одобряет и отмечает «Выплачено».
// Выплаченный аванс вычитается из зарплаты месяца («Зарплата и премии» → «К выплате»).
const ADV_TAG = { pending: 'warn', approved: '', rejected: 'bad', paid: 'ok', cancelled: '' };
const weekLabel = w => {
  if (!w) return '';
  const a = new Date(w + 'T00:00:00'), b = new Date(a); b.setDate(a.getDate() + 6);
  const p = x => String(x).padStart(2, '0');
  return `${p(a.getDate())}.${p(a.getMonth() + 1)}–${p(b.getDate())}.${p(b.getMonth() + 1)}`;
};
const advTag = (a, names) => `<span class="tag ${ADV_TAG[a.status] || ''}">${esc(names[a.status] || a.status)}</span>`;
const advWay = a => a.method === 'kaspi' ? `Kaspi${a.kaspi_phone ? `<br><span class="sub">${esc(a.kaspi_phone)}</span>` : ''}` : 'Наличные';

async function viewMyAdvance() {
  const d = await api('GET', '/api/advance/me');
  const st = d.state, color = { green: '', yellow: 'warn', red: 'bad' }[st.status];
  $('#main').innerHTML = `<div class="bar"><div><h1>Аванс</h1><p class="sub">Попроси часть зарплаты заранее, её вычтут из зарплаты этого месяца</p></div></div>
    <div class="banner ${color}">${st.status === 'green' ? 'Можно попросить аванс.' : esc(st.reason)}</div>
    ${st.can_ask ? `<form id="avF" class="panel" style="display:grid;gap:10px;max-width:520px">
      <h3>Новая заявка</h3>
      <label class="f">Сумма, ₸<input type="number" name="amount" min="1" step="1" required></label>
      <div class="row"><label class="chk"><input type="radio" name="method" value="cash" checked> <span>Наличными</span></label><label class="chk"><input type="radio" name="method" value="kaspi"> <span>Переводом на Kaspi</span></label></div>
      <label class="f" id="avK" hidden>Номер Kaspi<input type="tel" name="kaspi" placeholder="+7 7__ ___ __ __" maxlength="30"></label>
      <label class="f">Комментарий<input type="text" name="comment" maxlength="300" placeholder="Необязательно"></label>
      <label class="chk"><input type="checkbox" name="urgent"> <span>Срочно</span></label>
      <div class="row"><button class="btn p">Отправить заявку</button></div></form>` : ''}
    <h3 style="margin-top:16px">Мои заявки</h3>
    <div class="tablewrap"><table><tr><th>Дата</th><th class="n">Сумма</th><th>Способ</th><th>Комментарий</th><th>Статус</th><th></th></tr>
    ${d.rows.map(a => `<tr><td>${fdt(a.created_at)}</td><td class="n">${money(a.amount)}</td><td>${advWay(a)}</td><td>${esc(a.comment)}${a.urgent ? ' <span class="tag warn">срочно</span>' : ''}</td>
      <td>${advTag(a, d.status_names)}${a.status === 'paid' && a.paid_at ? `<br><span class="sub">${fdt(a.paid_at)}</span>` : ''}${a.reason ? `<br><span class="sub">${esc(a.reason)}</span>` : ''}</td>
      <td class="n">${a.status === 'pending' ? `<button class="btn sm" data-avc="${a.id}">Отменить</button>` : ''}</td></tr>`).join('') || '<tr><td colspan="6" class="sub">Заявок пока нет</td></tr>'}</table></div>`;
  const f = $('#avF');
  if (f) {
    $$('[name=method]', f).forEach(r => r.onchange = () => { $('#avK').hidden = f.method.value !== 'kaspi'; });
    f.onsubmit = run(async e => {
      e.preventDefault();
      await api('POST', '/api/advance', { amount: +f.amount.value, method: f.method.value, kaspi_phone: f.kaspi.value, comment: f.comment.value, urgent: f.urgent.checked });
      toast('Заявка отправлена директору'); viewMyAdvance();
    });
  }
  $$('[data-avc]').forEach(b => b.onclick = run(async () => { await api('POST', `/api/advance/${b.dataset.avc}/cancel`); toast('Заявка отменена'); viewMyAdvance(); }));
}

async function viewAdvances() {
  const F = S.adv || (S.adv = { tab: 'req', user: '', status: '', month: '', week: '' });
  const qs = new URLSearchParams(Object.entries({ user: F.user, status: F.status, month: F.month, week: F.week }).filter(([, v]) => v !== ''));
  const d = await api('GET', '/api/advances?' + qs);
  const t = d.tiles;
  setBadge('advances', t.pending_n || 0);
  const tile = (cls, name, v, sub = '') => `<div class="tile ${cls}"><span class="sub">${name}</span><b>${v}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
  const n = k => t[k + '_n'] || 0;
  const opt = (v, cur, label = v) => `<option value="${esc(String(v))}" ${String(v) === String(cur) ? 'selected' : ''}>${esc(label)}</option>`;
  const act = a => ({
    pending: [['approve', 'Одобрить', ''], ['pay', 'Выплачено', 'p'], ['reject', 'Отклонить', 'bad']],
    approved: [['pay', 'Выплачено', 'p'], ['reject', 'Отклонить', 'bad']],
    paid: [['unpay', 'Отменить выплату', '']],
  }[a.status] || []).map(([k, l, c]) => `<button class="btn sm ${c}" data-ava="${a.id}:${k}">${l}</button>`).join(' ');
  const req = `<form id="avFl" class="row" style="margin:12px 0">
      <select name="user" style="width:220px"><option value="">Все сотрудники</option>${d.employees.map(e => opt(e.id, F.user, e.name)).join('')}</select>
      <select name="status" style="width:170px"><option value="">Все статусы</option>${Object.entries(d.status_names).map(([k, v]) => opt(k, F.status, v)).join('')}</select>
      <select name="month" style="width:170px"><option value="">Все месяцы</option>${d.months.map(m => opt(m, F.month, monthLabel(m))).join('')}</select>
      <select name="week" style="width:150px"><option value="">Все недели</option>${d.weeks.map(w => opt(w, F.week, weekLabel(w))).join('')}</select>
      <button type="button" class="btn" id="avReset">Сбросить</button></form>
    <div class="tablewrap"><table><tr><th>Дата</th><th>Сотрудник</th><th>Неделя</th><th>Месяц</th><th class="n">Сумма</th><th>Способ</th><th>Комментарий</th><th>Статус</th><th></th></tr>
    ${d.rows.map(a => `<tr><td>${fdt(a.created_at)}</td><td>${esc(a.name)}${a.user_id ? '' : '<br><span class="sub">не сотрудник Qoldau</span>'}</td><td>${weekLabel(a.week)}</td><td>${monthLabel(a.month)}</td>
      <td class="n"><b>${money(a.amount)}</b></td><td>${advWay(a)}</td><td>${esc(a.comment)}${a.urgent ? ' <span class="tag warn">срочно</span>' : ''}</td>
      <td>${advTag(a, d.status_names)}${a.decided_by || a.paid_at ? `<br><span class="sub">${a.status === 'paid' ? fdt(a.paid_at) : fdt(a.decided_at)}${a.decided_by ? ' · ' + esc(a.decided_by) : ''}</span>` : ''}${a.reason ? `<br><span class="sub">${esc(a.reason)}</span>` : ''}</td>
      <td class="n" style="white-space:nowrap">${act(a)}</td></tr>`).join('') || '<tr><td colspan="9" class="sub">Заявок нет</td></tr>'}</table></div>`;
  const rules = `<div class="panel" style="max-width:640px"><h3>Правила</h3>
      <ul class="sub" style="margin:6px 0 12px;padding-left:18px"><li>Сотрудник сам пишет сумму и способ: наличными или переводом на Kaspi.</li><li>Пока одна заявка ждёт решения, вторую отправить нельзя.</li>
      <li>Сумма любая: лимитов нет, решает директор, одобряя заявку.</li>
      <li>«Выплачено» вычитает аванс из зарплаты месяца. «Отменить выплату» возвращает заявку в «Одобрено».</li></ul>
</div>
    <h3>Сотрудники</h3>
    <div class="tablewrap"><table><tr><th>Сотрудник</th><th>Должность</th><th>Последняя заявка</th><th class="n">Выплачено за ${monthLabel(d.month)}</th><th>Аванс</th><th></th></tr>
    ${d.employees.map(e => `<tr><td>${esc(e.name)}</td><td>${esc(S.meta.roles[e.role] || e.role)}</td><td>${e.last ? fdt(e.last) : '—'}</td><td class="n">${money(e.paid_month)}</td>
      <td>${e.blocked ? `<span class="tag bad">закрыт</span>${e.reason ? `<br><span class="sub">${esc(e.reason)}</span>` : ''}` : '<span class="tag ok">можно</span>'}</td>
      <td class="n"><button class="btn sm" data-avb="${e.id}" data-on="${e.blocked ? 0 : 1}">${e.blocked ? 'Открыть' : 'Закрыть аванс'}</button></td></tr>`).join('') || '<tr><td colspan="6" class="sub">Сотрудников нет</td></tr>'}</table></div>`;
  $('#main').innerHTML = `<div class="bar"><div><h1>Аванс сотрудников</h1></div>
    </div>
    <div class="tiles">${tile(n('pending') ? 'warn' : '', 'Ждут решения', money(t.pending), `${n('pending')} ${plural(n('pending'), 'заявка', 'заявки', 'заявок')}`)}
      ${tile('', 'Одобрено, не выплачено', money(t.approved), `${n('approved')} ${plural(n('approved'), 'заявка', 'заявки', 'заявок')}`)}
      ${tile('ok', `Выплачено за неделю ${weekLabel(d.week)}`, money(t.paid_week), `${n('paid_week')} ${plural(n('paid_week'), 'выплата', 'выплаты', 'выплат')}`)}
      ${tile('ok', `Выплачено за ${monthLabel(d.month)}`, money(t.paid_month), `${n('paid_month')} ${plural(n('paid_month'), 'выплата', 'выплаты', 'выплат')}`)}</div>
    <div class="tabs" style="margin:12px 0 0;padding:0"><button data-avt="req" class="${F.tab === 'req' ? 'on' : ''}">Заявки</button><button data-avt="rules" class="${F.tab === 'rules' ? 'on' : ''}">Правила и сотрудники</button></div>
    ${F.tab === 'req' ? req : rules}`;
  $$('[data-avt]').forEach(b => b.onclick = () => { F.tab = b.dataset.avt; viewAdvances(); });
  if ($('#avImp')) $('#avImp').onclick = importAdvancesDialog;
  const fl = $('#avFl');
  if (fl) {
    $$('select', fl).forEach(s => s.onchange = () => { F[s.name] = s.value; viewAdvances(); });
    $('#avReset').onclick = () => { Object.assign(F, { user: '', status: '', month: '', week: '' }); viewAdvances(); };
  }
  $$('[data-ava]').forEach(b => b.onclick = run(async () => {
    const [id, action] = b.dataset.ava.split(':');
    let reason = '';
    if (action === 'reject') { reason = prompt('Причина отказа (необязательно, сотрудник её увидит):', ''); if (reason === null) return; }
    if (action === 'unpay' && !confirm('Отменить выплату? Аванс перестанет вычитаться из зарплаты, заявка вернётся в «Одобрено».')) return;
    await api('POST', `/api/advances/${id}/decide`, { action, reason });
    toast({ approve: 'Одобрено', pay: 'Отмечено: выплачено', reject: 'Отклонено', unpay: 'Выплата отменена' }[action]);
    viewAdvances();
  }));
  $$('[data-avb]').forEach(b => b.onclick = run(async () => {
    const on = b.dataset.on === '1';
    let reason = '';
    if (on) { reason = prompt('Почему закрыть аванс? Сотрудник увидит эту причину.', ''); if (reason === null) return; }
    await api('POST', `/api/users/${b.dataset.avb}/advance-block`, { blocked: on, reason });
    viewAdvances();
  }));
}

function importAdvancesDialog() {
  let file = null;
  modal(`<h2>Перенос авансов из Бугмашины</h2>
    <p>Нужна та же выгрузка таблицы <b>app_state</b>, что и для сделок и расходов.</p>
    <p class="sub">Сначала программа покажет, что будет перенесено, и ничего не запишет. Сотрудники находятся по ФИО. Кого нет в Qoldau, тот останется в истории под своим именем, но в зарплату не попадёт. Повторный перенос не создаёт дублей. Саму Бугмашину перенос не меняет.</p>
    <div class="row"><label class="btn p upl">Выбрать файл<input type="file" id="bmFile" accept=".csv,.json"></label><span class="sub" id="bmName"></span></div>
    <div id="bmRes" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    const send = async commit => {
      const fdata = new FormData(); fdata.append('file', file); if (commit) fdata.append('commit', '1');
      const r = await fetch('/api/advances/import', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fdata, credentials: 'same-origin' });
      const res = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(res.error || 'Не получилось прочитать файл');
      return res;
    };
    $('#bmFile', el).onchange = run(async ev => {
      file = ev.target.files[0]; ev.target.value = ''; if (!file) return;
      $('#bmName', el).textContent = file.name + ' · читаю…';
      const r = await send(false).finally(() => { $('#bmName', el).textContent = file.name; });
      $('#bmRes', el).innerHTML = `<div class="tiles"><div class="tile"><span class="sub">Заявок в файле</span><b>${r.total}</b><span class="sub">выплачено ${money(r.paid)}</span></div>
        <div class="tile ok"><span class="sub">Новых</span><b>${r.new}</b></div><div class="tile"><span class="sub">Сотрудник найден в Qoldau</span><b>${r.matched}</b></div></div>
        ${r.unmatched.length ? `<div class="banner warn">Нет в Qoldau (останутся только в истории): ${r.unmatched.map(esc).join(', ')}</div>` : ''}
        <button class="btn p" id="bmGo" ${r.new ? '' : 'disabled'}>Перенести</button>`;
      $('#bmGo', el).onclick = run(async () => {
        $('#bmGo', el).disabled = true;
        const res = await send(true).catch(err => { $('#bmGo', el).disabled = false; throw err; });
        close(); toast(`Перенесено заявок: ${res.new}`); viewAdvances();
      });
    });
  });
}

// ---------- группы вылета ----------
async function viewGroups() {
  const isDir = fullRole(S.me.role);
  const [gs, mine] = await Promise.all([api('GET', '/api/groups'), api('GET', isDir ? '/api/students' : '/api/students?scope=mine')]);
  const free = mine.filter(s => s.stage === 3 && !s.group_id);
  const pick = (name) => free.map(s => `<label class="chk"><input type="checkbox" name="${name}" value="${s.id}"> <span>${esc(s.name)}<br><span class="sub">${s.inv_arr ? 'заезд ' + fd(s.inv_arr) + ' · ' : ''}${esc(s.inv_univ || s.university)}</span></span></label>`).join('') || '<p class="sub">Все студенты на этапе вылета уже в группах</p>';
  $('#main').innerHTML = `<div class="bar"><div><h1>Группы вылета</h1><p class="sub">Кто летит вместе</p></div><button class="btn p" id="gNew">+ Собрать группу</button></div>
    ${gs.map(g => `<div class="panel"><div class="bar" style="margin:0"><div><h3>${esc(g.name)}</h3><span class="sub">${g.flight_date ? 'вылет ' + fd(g.flight_date) : 'дата не указана'}${g.route ? ' · ' + esc(g.route) : ''}${isDir ? ' · ведёт ' + esc(g.owner) : ''}</span></div>
      <div class="row"><button class="btn sm" data-gadd="${g.id}">+ Добавить студентов</button><button class="btn sm" data-gedit="${g.id}">Изменить</button><button class="btn sm bad" data-gdel="${g.id}">Удалить группу</button></div></div>
      <table style="margin-top:8px">${g.members.map(m => `<tr><td><a href="#" data-open="${m.id}">${esc(m.name)}</a></td><td class="sub">${esc(m.university)}</td><td>${m.flew ? '<span class="tag ok">улетел</span>' : ''}</td><td class="n"><button class="btn sm" data-grm="${g.id}:${m.id}">Убрать</button></td></tr>`).join('') || '<tr><td class="sub">В группе пока никого нет</td></tr>'}</table></div>`).join('') || '<p class="sub">Групп пока нет</p>'}`;
  bindOpen();
  $('#gNew').onclick = () => modal(`<h2>Собрать группу вылета</h2><form id="gf" style="display:grid;gap:10px">
    <label class="f">Название<input type="text" name="n" required placeholder="Например: Вылет в Пекин 28.02"></label>
    <label class="f">Маршрут<input type="text" name="r" placeholder="Алматы → Пекин"></label>
    <label class="f">Дата вылета<input type="date" name="d"></label>
    <b>Отметь студентов (${free.length} без группы)</b><div>${pick('pk')}</div>
    <div class="row"><button class="btn p">Создать группу</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#gf', el).onsubmit = run(async e => { e.preventDefault(); const f = e.target; await api('POST', '/api/groups', { name: f.n.value, route: f.r.value, flight_date: f.d.value, add: $$('[name=pk]:checked', f).map(x => +x.value) }); close(); toast('Группа создана'); viewGroups(); });
  });
  $$('[data-gadd]').forEach(b => b.onclick = () => modal(`<h2>Добавить в группу</h2><form id="ga">${pick('pk')}<div class="row" style="margin-top:10px"><button class="btn p">Добавить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#ga', el).onsubmit = run(async e => { e.preventDefault(); await api('PATCH', '/api/groups/' + b.dataset.gadd, { add: $$('[name=pk]:checked', e.target).map(x => +x.value) }); close(); viewGroups(); });
  }));
  $$('[data-gedit]').forEach(b => b.onclick = () => { const g = gs.find(x => x.id === +b.dataset.gedit); modal(`<h2>Изменить группу</h2><form id="ge" style="display:grid;gap:10px">
    <label class="f">Название<input type="text" name="n" value="${esc(g.name)}" required></label><label class="f">Маршрут<input type="text" name="r" value="${esc(g.route)}"></label><label class="f">Дата вылета<input type="date" name="d" value="${esc(g.flight_date)}"></label>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#ge', el).onsubmit = run(async e => { e.preventDefault(); const f = e.target; await api('PATCH', '/api/groups/' + g.id, { name: f.n.value, route: f.r.value, flight_date: f.d.value }); close(); viewGroups(); });
  }); });
  $$('[data-gdel]').forEach(b => b.onclick = () => modal(`<h2>Удалить группу?</h2><p>Студенты останутся, просто будут без группы.</p><div class="row"><button class="btn bad" id="y">Удалить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    $('#y', el).onclick = run(async () => { await api('DELETE', '/api/groups/' + b.dataset.gdel); close(); viewGroups(); });
  }));
  $$('[data-grm]').forEach(b => b.onclick = run(async () => { const [g, s] = b.dataset.grm.split(':'); await api('PATCH', '/api/groups/' + g, { remove: [+s] }); viewGroups(); }));
}

// ---------- моё время ----------
async function viewMyTime() {
  const d = await api('GET', '/api/time/me?month=' + S.month);
  setStatus(d.status);
  const st = d.status, as = !!S.me.as_by;
  const worked = d.days.reduce((a, x) => a + x.worked_min, 0), ot = d.days.reduce((a, x) => a + x.overtime_min, 0);
  $('#main').innerHTML = `<h1>Моё время</h1><p class="sub">График ${S.meta.work.start}–${S.meta.work.end}, обед ${S.meta.work.lunch_start}–${S.meta.work.lunch_end}. Рабочий день начинается, когда утром входишь в программу по логину и паролю. В ${S.meta.work.end} программа выходит сама; если войдёшь снова, это время запишется как переработка.</p>
    <div class="tiles"><div class="tile"><span class="sub">Сегодня пришёл</span><b>${st.came ? ft(st.came) : '—'}</b></div>
      <div class="tile"><span class="sub">Перерывы сегодня</span><b>${st.break_used} мин</b><span class="sub">из ${st.break_limit}</span></div>
      <div class="tile"><span class="sub">Отработано за месяц</span><b>${Math.round(worked / 60)} ч</b></div>
      <div class="tile"><span class="sub">Переработка за месяц</span><b>${hmin(ot)}</b></div></div>
    ${as ? '' : `<div class="panel"><div class="row"><button class="btn" id="tOut">${st.overtime ? 'Закончить переработку' : 'Закончить работу (ушёл домой)'}</button>
      ${Object.entries(S.meta.away).map(([k, t]) => `<button class="btn" data-aw="${k}">Отойти: ${esc(t.toLowerCase())}</button>`).join('')}</div>
      <p class="sub">Короткий перерыв до ${S.meta.limits.wc} мин за раз, обычные перерывы до ${S.meta.limits.brk} мин в день. Звонок и помощь коллеге без лимита.</p>
      ${d.aways.length ? `<b>Сегодня отходил(а):</b> ${d.aways.map(a => `${ft(a.start)} ${esc(a.title.toLowerCase())} ${a.minutes} мин`).join(', ')}` : ''}</div>`}
    <div class="bar"><h2>По дням</h2><input type="month" id="mP" value="${S.month}" style="width:180px"></div>
    <div class="tablewrap"><table><tr><th>День</th><th>Пришёл</th><th>Ушёл</th><th class="n">Отработал</th><th class="n">Перерывы</th><th class="n">Переработка</th></tr>
    ${d.days.slice().reverse().map(x => `<tr><td>${fd(x.day)}</td><td>${ft(x.came)}${x.late ? ' <span class="tag bad">опоздание</span>' : ''}</td><td>${x.left ? ft(x.left) + (x.auto_left ? ' <span class="tag">авто</span>' : '') : '—'}</td><td class="n">${hmin(x.worked_min)}</td><td class="n">${x.breaks_min} мин</td><td class="n">${x.overtime_min ? hmin(x.overtime_min) : '—'}</td></tr>`).join('') || '<tr><td colspan="6" class="sub">Нет данных</td></tr>'}</table></div>`;
  if ($('#tOut')) $('#tOut').onclick = endWorkDialog;
  $$('[data-aw]').forEach(b => b.onclick = run(() => goAway(b.dataset.aw)));
  $('#mP').onchange = e => { S.month = e.target.value || thisMonth(); viewMyTime(); };
}

// ---------- мои показатели ----------
async function viewStats() {
  const d = await api('GET', '/api/me/stats?month=' + S.month);
  const vn = S.meta.violations;
  $('#main').innerHTML = `<div class="bar"><div><h1>Мои показатели</h1></div><input type="month" id="mP" value="${S.month}" style="width:180px"></div>
    <div class="tiles"><div class="tile ok"><span class="sub">Пришёл вовремя</span><b>${d.on_time}</b><span class="sub">из ${d.days_worked} дн</span></div>
      <div class="tile ${d.counts.late ? 'bad' : ''}"><span class="sub">Опоздания</span><b>${d.counts.late || 0}</b></div>
      <div class="tile ${d.counts.overdue ? 'bad' : ''}"><span class="sub">Просрочки</span><b>${d.counts.overdue || 0}</b></div>
      <div class="tile ${d.counts.break ? 'bad' : ''}"><span class="sub">Перерывы сверх лимита</span><b>${d.counts.break || 0}</b></div>
      <div class="tile"><span class="sub">Предупреждения</span><b>${d.warnings}</b></div>
      <div class="tile"><span class="sub">Переработка</span><b>${hmin(d.overtime_min)}</b></div>
      <div class="tile ok"><span class="sub">Передал дальше</span><b>${d.passed}</b></div></div>
    <div class="grid2" style="grid-template-columns:repeat(auto-fit,minmax(300px,1fr))">
      <div class="panel"><h3>Что получается хорошо</h3><ul>${d.good.map(x => `<li>${esc(x)}</li>`).join('') || '<li class="sub">Пока мало данных</li>'}</ul></div>
      <div class="panel"><h3>Над чем поработать</h3><ul>${d.work.map(x => `<li>${esc(x)}</li>`).join('') || '<li>Всё отлично, так держать</li>'}</ul></div></div>
    <div class="panel"><h3>Правила</h3><ul>${d.rules.map(x => `<li>${esc(x)}</li>`).join('')}</ul></div>
    <h2>Нарушения за месяц</h2><div class="tablewrap"><table><tr><th>Дата</th><th>Что</th><th></th></tr>
    ${d.violations.map(v => `<tr><td>${fd(v.day)}</td><td>${esc(vn[v.kind])}${v.minutes ? `, ${v.minutes} мин` : ''}<br><span class="sub">${esc(v.note)}</span></td><td>${v.excused ? '<span class="tag">отменено директором</span>' : v.warning ? '<span class="tag warn">предупреждение</span>' : '<span class="tag bad">нарушение</span>'}</td></tr>`).join('') || '<tr><td colspan="3" class="sub">Нарушений нет</td></tr>'}</table></div>`;
  $('#mP').onchange = e => { S.month = e.target.value || thisMonth(); viewStats(); };
  firstPing();
}

// ---------- директор: сотрудники ----------
// Какая программа сейчас у сотрудников (clientinfo.go): у кого старая и почему — чтобы у всех была одна версия.
function appTag(u) {
  const a = u.app;
  if (!a || fullRole(u.role)) return '';
  const v = a.ver ? ' ' + esc(a.ver) : '';
  switch (a.kind) {
    case 'old': return `<span class="tag" title="${esc(T('Старая программа: обновится сама в ближайшие минуты'))}">${T('обновляется')}${v}</span>`;
    case 'oldkiosk': return `<span class="tag bad" title="${esc(T('Заблокированный компьютер со старой программой: сама она не обновится. Один раз на нём: Ctrl+Alt+Del → «Выйти», войдите в Windows своей учёткой, откройте Qoldau и нажмите «Обновить»'))}">${T('старая программа')}${v}</span>`;
    case 'oldmanual': return `<span class="tag bad" title="${esc(T('Очень старая программа: обновите один раз строкой установки (у администратора в «Настройках»)'))}">${T('старая программа')}${v}</span>`;
    case 'browser': return `<span class="tag warn" title="${esc(T('Сотрудник открыл Qoldau в браузере, а не в программе'))}">${T('в браузере')}</span>`;
  }
  return '';
}
function appSummary(list) {
  const on = list.filter(u => u.app && u.active && !fullRole(u.role)), bad = on.filter(u => u.app.kind !== 'ok');
  if (!on.length) return '';
  return `<p class="sub" style="margin:0 0 10px">${T('Программа Qoldau у сотрудников на связи')}: ${on.length}. ` +
    (bad.length ? `<b>${T('Старая или открыта в браузере')}: ${bad.length}</b> — ${T('отметки в списке ниже')}.` : `${T('У всех новая версия')} ${esc(pageVersion)}.`) + '</p>';
}
// appHint: что делать, если программа у сотрудника старая (в профиле и в списке компьютеров)
const appHint = a => ({
  old: 'Обновится сама в ближайшие минуты, когда сотрудник закроет карточку или допишет. Не ждать — кнопка «Обновить у всех сейчас».',
  oldkiosk: 'Компьютер заблокирован, а программа на нём старая и сама не обновится. Один раз на этом компьютере: Ctrl+Alt+Del → «Выйти» → войдите в Windows своей учёткой (не «Сотрудник») → откройте Qoldau и войдите → «Обновить» → «Да». Дальше — сама.',
  oldmanual: 'Очень старая программа (до версии 1.6.0): обновляться сама она не умеет. Один раз запустите на этом компьютере строку установки («Настройки» → «Как поставить программу сотруднику»). Дальше — сама.',
  browser: 'Qoldau открыт в браузере: пусть сотрудник закроет браузер и откроет ярлык «Qoldau» на рабочем столе.',
})[a && a.kind] || '';

// pcList: все компьютеры сотрудников в «Обновлениях» (clientinfo.go): «ПК-N», кто, какая версия стоит, «Обновить»
// у каждого и «Обновить все» вверху; пока идёт обновление — полоска с процентами. Выключенные — с той версией,
// что была при последнем входе. Только администратору (а без него — директору).
let pcT = 0;
const pcNext = ms => { clearTimeout(pcT); pcT = setTimeout(() => { if (!$('#pcList')) return; if (SCR_V) return pcNext(15000); pcList(); }, ms); };
async function pcList() {
  clearTimeout(pcT);
  if (!$('#pcList') || !S.meta.pass_edit) return; // список видит тот же, кто ставит пароли (passEditor)
  const d = await api('GET', '/api/clients').catch(() => null);
  const el = $('#pcList');
  if (!d || !el) return;
  const L = d.clients, on = L.filter(c => c.online), ok = on.filter(c => c.kind === 'ok').length;
  const going = c => c.pct >= 0 && c.pct < 100; // обновляется прямо сейчас
  const can = L.filter(c => c.can && !going(c)).length; // можно обновить кнопкой
  const ver = c => c.ver ? esc(c.ver) : c.kind === 'oldmanual' ? 'старше 1.6.0' : '—';
  const state = c => c.pct >= 0 ? `<span class="pc-prog"><span class="meter"><i style="width:${c.pct}%"></i></span><b>${c.pct}%</b></span>`
    : !c.online ? '<span class="tag">не в сети</span>'
    : c.err ? '<span class="tag bad">не обновилось</span>'
    : c.kind === 'ok' ? '<span class="tag ok">✓ последняя</span>'
    : c.kind === 'browser' ? '<span class="tag warn">в браузере</span>'
    : c.kind === 'old' ? `<span class="tag warn">${c.wait ? 'ждёт сотрудника' : 'старая'}</span>`
    : '<span class="tag bad">старая: нужно подойти</span>'; // заблокированный или очень старое окно
  const note = c => c.pct >= 0 ? c.stage
    : !c.online ? `Был на связи ${fdt(c.seen)}. Обновится сам, когда сотрудник откроет программу.`
    : c.err ? `Окно не обновилось: ${c.err}. Нажмите «Обновить», чтобы попробовать ещё раз.`
    : c.wait ? 'Ждёт, пока сотрудник закроет карточку или допишет: не дольше 3 минут. Не ждать — «Обновить».'
    : c.kind === 'old' ? 'Обновится сама в ближайшие минуты. Не ждать — «Обновить».'
    : c.kind === 'ok' ? '' : appHint(c);
  el.innerHTML = `<div class="pc-head"><div><b>Компьютеры сотрудников: ${L.length}</b>
      <span class="sub">${on.length ? `В сети: ${on.length}. С последней версией ${esc(d.version)}: ${ok} из ${on.length}.` : 'Сейчас никого нет в сети.'}</span></div>
      <button class="btn ${can ? 'p' : ''}" id="pcUpdAll" ${can ? '' : 'disabled'}>Обновить все${can ? ` (${can})` : ''}</button></div>
    ${L.length ? `<div class="pc-rows">${L.map(c => `<div class="pc-r${c.online ? '' : ' off'}">
      <span class="pc-no">${c.no ? 'ПК-' + c.no : 'ПК'}</span>
      <span class="pc-who"><b>${esc(c.name)}</b> <span class="sub">(${esc(c.login)})</span><br><span class="sub">${esc(S.meta.roles[c.role] || '')}${c.ip ? ' · ' + esc(c.ip) : ''}</span>${note(c) ? `<br><span class="sub pc-note">${esc(note(c))}</span>` : ''}</span>
      <span class="pc-ver">версия <b>${ver(c)}</b></span>
      <span class="pc-st">${state(c)}</span>
      <span class="pc-act">${c.can && !going(c) ? `<button class="btn sm p" data-pcupd="${c.user_id}">Обновить</button>` : ''}${c.online && (c.kind === 'ok' || c.kind === 'old') ? `<button class="btn sm" data-pcscr="${c.user_id}">${c.screen ? 'Открыть и управлять' : 'Обновить и открыть'}</button>` : ''}</span></div>`).join('')}</div>
    <p class="sub" style="margin-top:8px">«Обновить»: у сотрудника появится отсчёт 30 секунд, чтобы дописать, потом программа обновится сама и откроет ту же карточку.</p>`
      : '<p class="sub">Пока ни один компьютер сотрудника не подключался.</p>'}`;
  $$('[data-pcscr]', el).forEach(b => b.onclick = run(async () => { const c = L.find(x => x.user_id === +b.dataset.pcscr); if (c) await scrOpen(c.user_id, c.name, false, true); }));
  $$('[data-pcupd]', el).forEach(b => b.onclick = run(async () => {
    const c = L.find(x => x.user_id === +b.dataset.pcupd);
    await api('POST', `/api/clients/${b.dataset.pcupd}/update`, {});
    toast(`Обновляю ${c && c.no ? 'ПК-' + c.no : 'компьютер'}${c ? ': ' + c.name : ''}`);
    pcList();
  }));
  $('#pcUpdAll', el).onclick = run(async () => {
    const r = await api('POST', '/api/clients/update', {});
    toast(r.n ? `Обновляю компьютеры: ${r.n}` : 'Сейчас обновлять некого');
    pcList();
  });
  pcNext(L.some(going) ? 2000 : 15000); // пока идёт обновление — проценты каждые 2 секунды
}

// tnDraw: «Вход из дома» (teachnet.go) — включить, ссылка, кому можно из дома, своя постоянная ссылка.
async function tnDraw() {
  if (!$('#tnBox')) return;
  const d = await api('GET', '/api/teachnet').catch(() => null);
  const el = $('#tnBox');
  if (!d || !el) return;
  el.innerHTML = `<h3 style="margin:18px 0 6px">Вход из дома</h3>
    <p class="sub" style="margin:0 0 8px">По ссылке из дома входят те, кому ты разрешил, — кнопка «Кому можно из дома». Сначала это учителя и директор. Каждый входит своим логином и паролем и видит то же, что в офисе, кроме файлов документов (паспорта и прочее), договоров, выгрузок в Excel, CRM, ключа шифрования и паролей сотрудников — они открываются только в офисе. Адрес сервера в сети офиса по ссылке не виден.</p>
    ${d.on ? (d.url ? `<p>Ссылка для входа из дома: <b>${esc(d.url)}</b> <button class="btn sm" id="tnCopy">Скопировать</button></p>
        <p class="sub" style="margin:0 0 8px">${d.token_set ? 'Ссылка постоянная.' : 'Ссылка меняется после перезапуска сервера (обновление, перезагрузка компьютера) — тогда пришлите новую тем, кому можно из дома. Постоянная ссылка — ниже.'}</p>`
      : `<p class="sub">${esc(d.err || 'Запускаю…')}</p>`) : '<p class="sub">Сейчас выключено.</p>'}
    <div class="row"><button class="btn ${d.on ? '' : 'p'}" id="tnOn">${d.on ? 'Выключить вход из дома' : 'Включить вход из дома'}</button>
      <button class="btn" id="tnWho">Кому можно из дома${d.allowed != null ? ` (${d.allowed})` : ''}</button></div>
    ${d.on && !d.url && /скачиваю/.test(d.err || '') ? '<p class="sub">Первый раз Qoldau скачивает бесплатную программу туннеля Cloudflare с GitHub (около 60 МБ) и проверяет её отпечаток. Это пара минут.</p>' : ''}
    <details class="setmore" style="margin-top:10px"><summary>Постоянная ссылка (необязательно)</summary>
      <p class="sub">Нужен бесплатный аккаунт Cloudflare и свой адрес сайта в нём. В Cloudflare: Zero Trust → Networks → Tunnels → Create tunnel → скопируйте ключ (token); в Public Hostname укажите адрес, например teach.ваш-сайт.kz, и сервис <b>http://127.0.0.1:8095</b>. Вставьте ключ и адрес сюда.</p>
      <form id="tnF" style="display:grid;gap:8px;max-width:560px"><label class="f">Ключ туннеля (token)<input type="password" name="token" placeholder="${d.token_set ? 'сохранён — вставьте новый, чтобы заменить' : 'вставьте ключ из Cloudflare'}" autocomplete="off"></label>
        <label class="f">Адрес<input type="text" name="host" value="${esc(d.host || '')}" placeholder="teach.ваш-сайт.kz"></label>
        <div class="row"><button class="btn p">Сохранить</button>${d.token_set ? '<button type="button" class="btn" id="tnClear">Убрать постоянную ссылку</button>' : ''}</div></form></details>`;
  $('#tnOn', el).onclick = run(async () => { await api('POST', '/api/teachnet', { on: !d.on }); toast(d.on ? 'Вход из дома выключен' : 'Включаю вход из дома'); tnDraw(); });
  $('#tnWho', el).onclick = run(netAccessDlg);
  if ($('#tnCopy', el)) $('#tnCopy', el).onclick = () => { navigator.clipboard ? navigator.clipboard.writeText(d.url).then(() => toast('Ссылка скопирована')) : prompt('Скопируйте ссылку:', d.url); };
  $('#tnF', el).onsubmit = run(async e => {
    e.preventDefault();
    const body = { on: d.on, host: e.target.host.value };
    if (e.target.token.value.trim()) body.token = e.target.token.value.trim();
    await api('POST', '/api/teachnet', body); toast('Сохранено'); tnDraw();
  });
  if ($('#tnClear', el)) $('#tnClear', el).onclick = run(async () => { await api('POST', '/api/teachnet', { on: d.on, token: '', host: '' }); toast('Постоянная ссылка убрана'); tnDraw(); });
  if (d.on && !d.url) setTimeout(() => { if ($('#tnBox')) tnDraw(); }, 4000); // пока запускается — смотрим снова
}

// «Кому можно из дома»: все учётки по отделам с галочками (teachnet.go, hTeachNetAccess). Меняет только
// администратор и только из офиса. Сняли галочку — человека выкидывает при следующем действии.
const NET_ROLE_ORDER = ['director', 'admin', 'teacher', 'docs', 'apply', 'visa', 'travel', 'study', 'sales', 'rop', 'lawyer', 'marketing'];
async function netAccessDlg() {
  const d = await api('GET', '/api/teachnet/access');
  const groups = {};
  d.users.forEach(x => (groups[x.role] = groups[x.role] || []).push(x));
  const roles = [...NET_ROLE_ORDER.filter(r => groups[r]), ...Object.keys(groups).filter(r => !NET_ROLE_ORDER.includes(r))];
  modal(`<h2>Кому можно из дома</h2>
    <p class="sub">Галочка — человек может входить по ссылке из дома. Снимешь галочку — его выкинет при следующем действии. Новые учителя получают галочку сами.</p>
    <p class="sub">Из дома никому не открываются файлы документов, договоры, выгрузки в Excel, CRM, ключ шифрования и пароли сотрудников.</p>
    <div class="netacc">${roles.map(r => `<div><h4>${esc(S.meta.roles[r] || r)}</h4>${groups[r].map(x => `<label class="chk"><input type="checkbox" data-na="${x.id}" ${x.allowed ? 'checked' : ''}><span>${esc(x.name)}</span></label>`).join('')}
      ${r === 'admin' ? '<p class="sub">Кто узнает пароль администратора, войдёт из интернета с его правами.</p>' : ''}</div>`).join('') || '<p class="sub">Учёток пока нет.</p>'}</div>
    <div class="row" style="margin-top:14px"><button class="btn p" id="naSave">Сохранить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    $('#naSave', el).onclick = run(async () => {
      const allow = $$('[data-na]', el).filter(c => c.checked).map(c => +c.dataset.na);
      await api('POST', '/api/teachnet/access', { allow });
      close(); toast('Сохранено'); tnDraw();
    });
  });
}

// ---------- профиль сотрудника: одно окно, где бы на сотрудника ни нажали ----------
// «Сотрудники», «Рабочее время», «Сообщения» (имя вверху и правая кнопка мыши), «Лента», «Задачи» — везде
// открывается этот профиль. Директору и администратору — всё о сотруднике и все действия с ним, остальным —
// имя, должность, «Написать» и «Дать задачу». extra — что добавить из раздела, откуда открыли:
// extra.html (например, рабочий день) и extra.acts — свои кнопки [надпись, класс, функция(u)].
const ucAmDirector = () => S.me.role === 'director';
const ucLocked = u => !ucAmDirector() && u.id !== S.me.id && fullRole(u.role); // учётки директора и администраторов меняет только директор
async function ucRefresh(msg) { S.meta = await api('GET', '/api/meta'); toast(msg); render(); }
// директора и администратора может назначить только директор
const ucRoleSel = r => `<select name="role">${Object.entries(S.meta.roles).filter(([k]) => k === r || ((!fullRole(k) || ucAmDirector()) && k !== 'travel')) /* «Вылет и сопровождение» закрыт */.map(([k, t]) => `<option value="${k}" ${k === r ? 'selected' : ''}>${t}</option>`).join('')}</select>`;
const ucForm = (u = {}) => `<form id="uf" style="display:grid;gap:10px"><label class="f">Имя и фамилия<input type="text" name="name" value="${esc(u.name || '')}" required></label>
  <label class="f">Логин (латиницей, без пробелов)<input type="text" name="login" value="${esc(u.login || '')}" required></label>
  <label class="f">Должность${ucRoleSel(u.role || 'docs')}</label>
  <div class="grid2"><label class="f">Оклад, ₸<input type="number" name="salary" min="0" value="${u.salary ?? 280000}"></label><label class="f" data-bonus>Премия, ₸<input type="number" name="bonus" min="0" value="${u.bonus ?? 70000}"></label></div>
  ${u.id ? `<label class="chk"><input type="checkbox" name="active" ${u.active ? 'checked' : ''} ${u.id === S.me.id ? 'disabled' : ''}> Работает (сними галочку, если сотрудник уволился: войти он больше не сможет, история останется)</label>` : `<label class="f" data-pw>Пароль (не короче 8 символов)<input type="text" name="password" required minlength="8" value="${genPass()}"></label><p class="sub" data-nopw hidden>Пароль сотруднику поставит администратор.</p>`}
  <div data-seeall style="display:grid;gap:6px"><label class="f">Доступ к «Студентам»<select name="stud_access">
    <option value="own" ${!u.see_all ? 'selected' : ''}>Только свои студенты («Мои студенты»)</option>
    <option value="view" ${u.see_all && !u.stud_edit ? 'selected' : ''}>Смотреть всех (менять — только своих)</option>
    <option value="edit" ${u.see_all && u.stud_edit ? 'selected' : ''}>Смотреть и менять всех: данные и документы</option></select></label>
    <label class="chk"><input type="checkbox" name="stud_money" ${u.stud_money ? 'checked' : ''}> Видит сумму договора и оплаты</label></div>
  <label class="chk" data-teachw><input type="checkbox" name="teach_watch" ${u.teach_watch ? 'checked' : ''}> Контроль учителей: раздел «Обучение» целиком — все учителя, ученики, журналы (только смотреть, без денег учителей)</label>
  <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`;
const ucRead = f => ({ name: f.name.value, login: f.login.value, role: f.role.value, salary: +f.salary.value, bonus: +f.bonus.value, see_all: !fullRole(f.role.value) && f.stud_access.value !== 'own', stud_edit: !fullRole(f.role.value) && f.stud_access.value === 'edit', stud_money: !fullRole(f.role.value) && f.stud_money.checked,
  teach_watch: !fullRole(f.role.value) && f.role.value !== 'teacher' && f.teach_watch.checked });
// галочка «Видит всех» нужна только сотрудникам: директор и так видит всё
const ucSeeAllShow = el => { const f = $('#uf', el); if (!f) return; const upd = () => {
  $('[data-seeall]', f).hidden = fullRole(f.role.value);
  $('[data-teachw]', f).hidden = fullRole(f.role.value) || f.role.value === 'teacher'; // директору и учителю «Обучение» и так открыто
  $('[data-bonus]', f).hidden = ['sales', 'rop'].includes(f.role.value); // у продажников премии нет: оклад + бонус с продаж
  // пароль сотруднику ставит только администратор (директор — если администратора нет): S.meta.pass_edit
  const pw = $('[data-pw]', f), need = S.meta.pass_edit || fullRole(f.role.value);
  if (pw) { pw.hidden = !need; $('input', pw).required = need; $('[data-nopw]', f).hidden = need; }
}; f.role.addEventListener('change', upd); upd(); };
const ucEdit = u => { modal('<h2>Изменить сотрудника</h2>' + ucForm(u), (el, close) => {
  ucSeeAllShow(el);
  $('#uf', el).onsubmit = run(async e => { e.preventDefault(); const o = ucRead(e.target); if (u.id !== S.me.id) o.active = e.target.active.checked; else if (o.role === u.role) delete o.role;
    if (u.id === S.me.id && o.role && !confirm(`Сменить себе должность на «${S.meta.roles[o.role]}»?${o.role === 'admin' ? ' Учётки директора после этого сможет менять только директор.' : ''}`)) return;
    await api('PATCH', '/api/users/' + u.id, o); close(); if (u.id === S.me.id && o.role) { location.reload(); return; } await ucRefresh('Сохранено'); });
}); };
const ucPass = u => { modal(`<h2>Новый пароль: ${esc(u.name)}</h2><p class="sub">Логин: <b>${esc(u.login)}</b>. ${fullRole(u.role) ? 'Скажи пароль лично, потом он сможет сменить его сам (меню с именем → «Сменить пароль»).' : 'Скажи пароль сотруднику лично. Сам он пароль не меняет: если забудет — поставь новый здесь.'}</p>
  <form id="pf" style="display:grid;gap:10px"><label class="f">Новый пароль<input type="text" name="p" required minlength="8" value="${genPass()}"></label><p class="sub" style="margin:0">Скопируй пароль сейчас и скажи сотруднику: потом посмотреть его будет нельзя.</p><div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
  $('#pf', el).onsubmit = run(async e => { e.preventDefault(); await api('PATCH', '/api/users/' + u.id, { password: e.target.p.value }); close(); toast('Пароль задан'); render(); });
}); };
// фото, почта и телефон сотрудника: сам сотрудник их не меняет (Iliyar, 2026-12-18) — меняют администратор и директор здесь
const ucContacts = u => { modal(`<h2>Фото, почта, телефон: ${esc(u.name)}</h2>
  <div class="prof-h" style="margin-bottom:12px"><span class="ava prof-ava" data-uid="${u.id}">${esc(initials(u.name))}</span>
    <div class="row"><label class="btn upl">${ic('image')} ${u.photo ? 'Поменять фото' : 'Поставить фото'}<input type="file" id="ucPh" accept=".jpg,.jpeg,.png,.webp,image/jpeg,image/png,image/webp"></label>${u.photo ? '<button type="button" class="btn" id="ucPhDel">Убрать фото</button>' : ''}</div></div>
  <form id="ucCF" style="display:grid;gap:10px"><label class="f">Почта<input name="email" type="email" maxlength="100" value="${esc(u.email || '')}" placeholder="name@gmail.com"></label>
    <label class="f">Телефон<input name="phone" type="tel" maxlength="25" value="${esc(u.phone || '')}" placeholder="+7 701 123 45 67"></label>
    <p class="sub" style="margin:0">Фото видят все коллеги, почту и телефон — только директор и администратор. Фото можно вставить через Ctrl+V.</p>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
  $('#ucPh', el).onchange = run(async e => {
    const f = e.target.files[0]; e.target.value = ''; if (!f) return;
    if (!/^image\/(jpeg|png|webp|gif)$/.test(f.type)) throw new Error('Это не фото. Подойдёт JPG или PNG');
    await api('POST', `/api/users/${u.id}/photo`, { image: await photoSquare(f) }); close(); await ucRefresh('Фото поставлено');
  });
  if ($('#ucPhDel', el)) $('#ucPhDel', el).onclick = run(async () => { await api('DELETE', `/api/users/${u.id}/photo`); close(); await ucRefresh('Фото убрано'); });
  $('#ucCF', el).onsubmit = run(async e => {
    e.preventDefault(); const fd = new FormData(e.target);
    await api('PATCH', '/api/users/' + u.id, { email: fd.get('email'), phone: fd.get('phone') }); close(); await ucRefresh('Сохранено');
  });
}); };
const ucDel = u => { modal(`<h2>Удалить учётку: ${esc(u.name)}?</h2>
  <p>Сотрудник больше не сможет войти, учётка пропадёт из списка. Его студенты перейдут коллеге той же должности, а если коллеги нет, останутся без ответственного (это видно в «Отчётах»).</p>
  <p class="sub">Журнал действий, рабочее время и история студентов останутся с его именем. Логин <b>${esc(u.login)}</b> освободится для новой учётки.</p>
  <div class="row"><button class="btn bad" id="yes">Да, удалить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
  $('#yes', el).onclick = run(async () => { await api('DELETE', '/api/users/' + u.id); close(); await ucRefresh('Учётка удалена'); });
}); };

async function openProfile(id, extra) {
  id = +id;
  if (!id || !S.me) return;
  if (!fullRole(S.me.role) || S.me.as_by) { staffProfile(id); return; }
  const u = (await api('GET', '/api/users')).find(x => x.id === id);
  if (!u) { staffProfile(id); return; }
  userCard(u, extra);
}

function userCard(u, extra = {}) {
  const me = u.id === S.me.id, locked = ucLocked(u);
  const acts = locked ? [] : [['Изменить: имя, должность, оклад', 'p', ucEdit], ['Фото, почта, телефон', '', ucContacts], ...(fullRole(u.role) || S.meta.pass_edit ? [['Новый пароль', '', ucPass]] : []),
    ...(u.active && !fullRole(u.role) && !S.me.as_by ? [['Экран сотрудника: смотреть и управлять', 'p', run(async x => { await scrOpen(x.id, x.name); })]] : [])];
  if (u.active && !me) acts.push(['Дать задачу', '', run(async x => { await tkForm({ assignee: x.id, after: () => toast('Задача появилась у сотрудника в «Задачах»') }); })],
    ['Написать сообщение', '', x => msOpen(x.id)]);
  acts.push(...(extra.acts || []));
  if (!locked && u.role !== 'director' && !me) acts.push(['Удалить учётку', 'bad', ucDel]);
  const app = appTag(u);
  const rows = [['Логин', esc(u.login)], ...(u.email ? [['Почта', esc(u.email)]] : []), ...(u.phone ? [['Телефон', esc(u.phone)]] : []),
    ...(fullRole(u.role) ? [] : [['Оклад в месяц', money(u.salary)], ...(['sales', 'rop'].includes(u.role) ? [] : [['Премия в месяц', money(u.bonus)]])]),
    ['Сейчас', u.active ? '<span class="tag ok">работает</span>' : '<span class="tag">отключён</span>'],
    ...(u.active ? [['В сети', u.online ? `<span class="tag ok">${T('в сети')}</span>` : esc(presText(u))]] : []), ...(app ? [['Программа', app]] : [])];
  modal(`<div class="ucard-h"><span class="ava big" data-uid="${u.id}">${esc(initials(u.name))}</span><div><h2 style="margin:0">${esc(u.name)}</h2><p class="sub" style="margin:2px 0 0">${esc(S.meta.roles[u.role] || u.role)}</p></div></div>
    <div class="rp-rows" style="margin:12px 0">${rows.map(([k, v]) => `<div class="rp-r"><span>${k}</span><b>${v}</b></div>`).join('')}</div>
    ${u.app && u.app.kind !== 'ok' && appHint(u.app) ? `<p class="sub" style="margin:-4px 0 12px">${esc(appHint(u.app))}</p>` : ''}
    ${extra.html || ''}${locked ? '<p class="sub">Эту учётку меняет только директор.</p>' : ''}
    <div class="ucard-acts">${acts.map(([t, c], i) => `<button class="btn ${c}" data-ua="${i}">${t}</button>`).join('')}<button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    $$('[data-ua]', el).forEach(b => b.onclick = () => { close(); acts[+b.dataset.ua][2](u); });
  });
}

// staffProfile: профиль коллеги для сотрудника — фото, имя и должность; написать ему или дать задачу.
function staffProfile(id) {
  const u = (S.meta.users || []).find(x => x.id === id);
  if (!u) return;
  const nm = u.name || u.label, me = id === S.me.id;
  modal(`<div class="ucard-h"><span class="ava big" data-uid="${id}">${esc(initials(nm))}</span><div><h2 style="margin:0">${esc(nm)}</h2><p class="sub" style="margin:2px 0 0">${esc(S.meta.roles[u.role] || '')}</p></div></div>
    <div class="ucard-acts" style="margin-top:16px">${me ? '<p class="sub">Это ты.</p>' : '<button class="btn p" id="pfMsg">Написать сообщение</button><button class="btn" id="pfTask">Дать задачу</button>'}<button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    if ($('#pfMsg', el)) $('#pfMsg', el).onclick = () => { close(); msOpen(id); };
    if ($('#pfTask', el)) $('#pfTask', el).onclick = run(async () => { close(); await tkForm({ assignee: id, after: () => toast('Задача отправлена') }); });
  });
}

// presence (presence.go): «в сети» — зелёный кружок; иначе серый и «был(а) в сети …». Только у директора/админа.
function presText(u) {
  if (u.online) return T('в сети');
  if (!u.last_seen) return T('ещё не заходил(а)');
  const day = u.last_seen.slice(0, 10), hm = ft(u.last_seen);
  const d = new Date(); d.setDate(d.getDate() - 1);
  const yest = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  const when = day === today() ? T('сегодня') : day === yest ? T('вчера') : fd(day);
  return `${T('был(а) в сети')}: ${when} ${hm}`;
}
function presDot(u) { return `<span class="pres ${u.online ? 'on' : ''}" title="${esc(presText(u))}"></span>`; }

async function viewUsers() {
  const all = await api('GET', '/api/users');
  const pend = all.filter(u => u.role === 'pending'), list = all.filter(u => u.role !== 'pending');
  const roles = Object.entries(S.meta.roles), amDirector = S.me.role === 'director';
  const locked = u => !amDirector && u.id !== S.me.id && fullRole(u.role); // учётки директора и администраторов меняет только директор
  const order = Object.keys(S.meta.roles), byName = (a, b) => a.name.localeCompare(b.name, 'ru');
  // у одного человека две работающие учётки (например, старая с другой должностью) — подсветить, чтобы лишнюю удалить
  const nm = u => u.name.trim().toLowerCase().replace(/\s+/g, ' '), nameCnt = {};
  list.filter(u => u.active).forEach(u => { nameCnt[nm(u)] = (nameCnt[nm(u)] || 0) + 1; });
  const dupTag = u => u.active && nameCnt[nm(u)] > 1 ? `<span class="tag bad" title="${esc(T('У этого человека две работающие учётки: лишнюю удалите или отключите'))}">${T('две учётки')}</span>` : '';
  const uGroups = [['Руководство', list.filter(u => u.active && fullRole(u.role)).sort(byName)],
    ...order.filter(r => !fullRole(r)).map(r => [S.meta.roles[r], list.filter(u => u.active && u.role === r).sort(byName)]),
    ['Отключены (уволены)', list.filter(u => !u.active).sort(byName)]].filter(([, us]) => us.length);
  $('#main').innerHTML = `${pend.length ? `<div class="panel" style="border-color:var(--warn)"><h3>Новые заявки на учётку (${pend.length})</h3><p class="sub">Сотрудник сам заполнил заявку на странице входа: ФИО и логин. Пароль для входа ставит администратор при одобрении. Проверь, что это ваш сотрудник, выбери должность, впиши оклад и премию и нажми «Одобрить». Чужую заявку — «Отказать».</p>
      ${pend.map(u => `<div class="row" style="padding:8px 0;border-top:1px solid var(--line);align-items:flex-end"><span style="flex:1;min-width:200px"><b>${esc(u.name)}</b><br><span class="sub">логин ${esc(u.login)} · заявка ${fdt(u.created_at)}</span></span>
        <label class="f" style="width:220px">Должность<select data-prole="${u.id}"><option value="">— выбери —</option>${roles.filter(([k]) => (!fullRole(k) || amDirector) && k !== 'travel').map(([k, t]) => `<option value="${k}">${t}</option>`).join('')}</select></label>
        <label class="f" style="width:120px">Оклад, ₸<input type="number" min="0" step="1000" data-psal="${u.id}" value="280000"></label>
        <label class="f" style="width:110px">Премия, ₸<input type="number" min="0" step="1000" data-pbon="${u.id}" value="70000"></label>
        <button class="btn ok sm" data-pok="${u.id}">Одобрить</button><button class="btn bad sm" data-pdel="${u.id}">Отказать</button></div>`).join('')}</div>` : ''}
    <div class="bar"><div><h1>Сотрудники</h1></div><div class="row"><button class="btn" id="uBm">Учётки из Бугмашины</button><button class="btn p" id="uNew">+ Добавить сотрудника</button></div></div>
    ${appSummary(list)}
    ${list.length > 8 ? '<input type="search" id="uQ" class="uq" placeholder="Найти сотрудника: имя или логин">' : ''}
    <div class="ulist">${uGroups.map(([t, us]) => `<h3 class="ugrp">${esc(t)} <span class="sub">${us.length}</span></h3>${us.map(u => `<button class="urow" data-uc="${u.id}" data-uq="${esc((u.name + ' ' + u.login).toLowerCase())}">
        <span class="ava-wrap"><span class="ava" data-uid="${u.id}">${esc(initials(u.name))}</span>${u.active ? presDot(u) : ''}</span><span class="un"><b>${esc(u.name)}</b><span class="sub">${esc(S.meta.roles[u.role] || u.role)} · логин ${esc(u.login)}${!fullRole(u.role) && (u.see_all || u.stud_money) && u.role !== 'lawyer' ? ` · ${u.see_all ? (u.stud_edit ? 'меняет всех студентов' : 'видит всех студентов') : 'свои студенты'}${u.stud_money ? ', видит оплаты' : ''}` : ''}</span>${u.active ? `<span class="sub pres-txt ${u.online ? 'on' : ''}">${esc(presText(u))}</span>` : ''}</span>
        <span class="usal">${fullRole(u.role) ? '' : `${money(u.salary)}${u.bonus ? `<span class="sub">+ премия ${money(u.bonus)}</span>` : ''}`}</span>
        ${u.active && !u.has_pass && !fullRole(u.role) ? `<span class="tag warn" title="${esc(T('Пароль сотруднику ставит администратор'))}">${T('нет пароля')}</span>` : ''}${appTag(u)}${dupTag(u)}${u.active ? '' : '<span class="tag">отключён</span>'}<span class="uarr" aria-hidden="true">›</span></button>`).join('')}`).join('')}</div>`;
  const refresh = async msg => { S.meta = await api('GET', '/api/meta'); toast(msg); viewUsers(); };
  $('#uBm').onclick = run(bmUsersDialog);
  $('#uNew').onclick = () => modal('<h2>Новый сотрудник</h2>' + ucForm(), (el, close) => {
    ucSeeAllShow(el);
    $('#uf', el).onsubmit = run(async e => { e.preventDefault(); await api('POST', '/api/users', { ...ucRead(e.target), password: $('[data-pw]', e.target).hidden ? '' : e.target.password.value }); close(); await refresh('Сотрудник добавлен. Скажи ему логин и пароль.'); });
  });
  $$('[data-pok]').forEach(b => b.onclick = run(async () => {
    const role = $(`[data-prole="${b.dataset.pok}"]`).value;
    if (!role) throw new Error('Сначала выбери должность');
    const salary = Math.max(0, +$(`[data-psal="${b.dataset.pok}"]`).value || 0), bonus = Math.max(0, +$(`[data-pbon="${b.dataset.pok}"]`).value || 0);
    const u = pend.find(x => x.id === +b.dataset.pok);
    if (!S.meta.pass_edit) { // пароль поставит администратор
      await api('PATCH', '/api/users/' + b.dataset.pok, { role, active: true, salary, bonus });
      await refresh(T('Заявка одобрена. Пароль сотруднику поставит администратор'));
      return;
    }
    const password = genPass();
    await api('PATCH', '/api/users/' + b.dataset.pok, { role, active: true, salary, bonus, password });
    await refresh(T('Заявка одобрена'));
    modal(`<h2>${T('Пароль для входа')}</h2><p>${T('Скажи сотруднику лично, сам он пароль не меняет.')}</p>
      <div class="rp-rows" style="margin:12px 0"><div class="rp-r"><span>${T('Сотрудник')}</span><b>${esc(u ? u.name : '')}</b></div><div class="rp-r"><span>${T('Логин')}</span><b>${esc(u ? u.login : '')}</b></div><div class="rp-r"><span>${T('Пароль')}</span><b style="font-family:monospace;font-size:17px">${esc(password)}</b></div></div>
      <div class="row"><button class="btn" data-close>${T('Готово')}</button></div>`);
  }));
  $$('[data-pdel]').forEach(b => b.onclick = run(async () => { const u = pend.find(x => x.id === +b.dataset.pdel); if (!confirm(`Отказать в заявке: ${u ? u.name : ''}? Войти по ней будет нельзя.`)) return; await api('DELETE', '/api/users/' + b.dataset.pdel); await refresh('В заявке отказано'); }));
  $$('[data-uc]').forEach(r => r.onclick = () => userCard(list.find(x => x.id === +r.dataset.uc)));
  if ($('#uQ')) $('#uQ').oninput = e => { const q = e.target.value.trim().toLowerCase(); $$('[data-uc]').forEach(r => r.hidden = !!q && !r.dataset.uq.includes(q)); $$('.ugrp').forEach(h => { let n = h.nextElementSibling, any = false; while (n && n.classList.contains('urow')) { if (!n.hidden) any = true; n = n.nextElementSibling; } h.hidden = !any; }); };
}

function genPass() { const a = 'abcdefghkmnpqrstuvwxyz23456789'; let s = ''; const r = crypto.getRandomValues(new Uint8Array(8)); r.forEach(x => s += a[x % a.length]); return s; }

// ---------- директор: настройки ----------
function updatePanel(u) {
  const c = u.canary || {}, mine = !!S.canary;
  const night = !!u.available && u.approved === u.available;
  return `<div class="panel upd" id="updP"><h3>Обновления</h3>
    ${c.on ? `<div class="banner warn" style="margin-bottom:10px"><div><b>Новая версия ${esc(c.ver)} на пробе.</b> <span>Пробует:</span> <b>${esc(c.user_name || '?')}</b></div>
        <div>Сотрудники работают в версии ${esc(u.current)}. Проверил — нажми «Обновить у всех».</div>
        <div class="row" style="margin-top:8px"><button type="button" class="btn p" id="cnAll2">Обновить у всех</button><button type="button" class="btn" id="cnBack2">Вернуться на старую</button></div></div>` : ''}
    ${u.available ? `<div class="upd-new"><div><b>Вышла новая версия ${esc(u.available)}</b><span class="sub">Сейчас у всех ${esc(u.current)}</span></div>
        <div class="row">${!c.on && u.canary_ok ? '<button type="button" class="btn p" id="cnStart">Обновить у себя</button>' : ''}
        <button type="button" class="btn${!c.on && u.canary_ok ? '' : ' p'}" id="updGo">Обновить у всех сейчас</button>
        <button type="button" class="btn" id="updNight">Обновить у всех ночью</button></div></div>
        ${!c.on && u.canary_ok ? '<p class="sub">«Обновить у себя»: новая версия сначала только у тебя, на рабочих данных — работаешь в ней, пишешь сотрудникам. Сотрудники пока в прежней. Всё в порядке — «Обновить у всех».</p>' : ''}
        ${night ? `<p class="sub">✓ Ночью в 00:00 версия ${esc(u.approved)} встанет у всех.</p>` : ''}
        ${u.notes ? `<details class="setmore"><summary>Что нового</summary><div style="white-space:pre-wrap;margin-top:6px">${esc(u.notes)}</div></details>` : ''}`
      : `<div class="upd-ok"><span class="upd-dot"></span><div><b>Стоит последняя версия ${esc(mine && c.ver ? c.ver : u.current)}</b>${u.checked ? `<span class="sub">проверено ${fdt(u.checked)}</span>` : ''}</div>
        <button type="button" class="btn sm" id="updCheck">Проверить</button></div>`}
    ${u.error ? `<div class="banner bad" style="margin-top:10px">${esc(u.error)}</div>` : ''}
    ${u.check_error ? `<div class="banner warn" style="margin-top:10px">Не получилось проверить: ${esc(u.check_error)}</div>` : ''}
    <label class="chk upd-auto"><input type="checkbox" id="updAuto" ${u.auto ? 'checked' : ''}> Обновлять ночью в 00:00 — только версию, которую ты одобрил</label>
    ${u.done ? `<p class="sub" style="margin:6px 0 0">Последнее: ${esc(u.done)}</p>` : ''}${updKeyBlock(u)}<div id="pcList"></div></div>`;
}

// ключ доступа к GitHub: нужен серверу, когда репозиторий программы закрытый (updater.go, update_token).
// Сотрудникам он не нужен: программу и обновления они берут с этого сервера. Видит только администратор.
function updKeyBlock(u) {
  if (!S.meta.pass_edit) return '';
  const days = u.token_set && u.token_exp ? Math.ceil((new Date(u.token_exp + 'T23:59:59') - new Date()) / 864e5) : null;
  const soon = days !== null && days <= 14;
  const open = soon || /ключ|не пускает/.test(u.check_error || '');
  return `${soon ? `<div class="banner ${days < 1 ? 'bad' : 'warn'}" style="margin-top:10px">${days < 1 ? `Срок ключа доступа к GitHub кончился ${fd(u.token_exp)}: сервер не видит новые версии.` : `Ключ доступа к GitHub кончится ${fd(u.token_exp)} (через ${days} дн.).`} Сделай новый ключ на GitHub и вставь его ниже.</div>` : ''}
    <details class="setmore" style="margin-top:10px" ${open ? 'open' : ''}><summary>Ключ доступа к GitHub: ${u.token_set ? 'вставлен' : 'не вставлен'}</summary>
      <p class="sub">Нужен, только если репозиторий программы${u.repo ? ` <b>${esc(u.repo)}</b>` : ''} закрытый: без ключа сервер не увидит новые версии. Сотрудникам ключ не нужен — программу и обновления они берут с этого сервера.${u.token_set && u.token_exp ? ` Ключ действует до ${fd(u.token_exp)}.` : ''}</p>
      <p class="sub">Как сделать ключ: на GitHub — Settings → Developer settings → Personal access tokens → Fine-grained tokens → Generate new token. В «Repository access» выбери «Only select repositories» и этот репозиторий, в «Permissions» у «Contents» поставь «Read-only». Больше прав не давай. Срок поставь самый долгий: когда он будет кончаться, здесь появится предупреждение.</p>
      <form id="updTokF" class="row"><input type="password" name="token" autocomplete="off" spellcheck="false" placeholder="${u.token_set ? 'вставлен — вставьте новый, чтобы заменить' : 'вставьте ключ из GitHub'}" style="flex:1;min-width:220px">
        <button class="btn p">Сохранить и проверить</button>${u.token_set ? '<button type="button" class="btn" id="updTokDel">Убрать ключ</button>' : ''}</form></details>`;
}

// ---------- «Мой профиль»: фото, почта, телефон (profile.go) ----------
// фото: середина снимка квадратом 256×256 JPEG — маленькое, быстро грузится на всех аватарках
async function photoSquare(file) {
  const img = await createImageBitmap(file);
  const n = Math.min(img.width, img.height), c = document.createElement('canvas'); c.width = c.height = 256;
  const x = c.getContext('2d'); x.fillStyle = '#fff'; x.fillRect(0, 0, 256, 256);
  x.drawImage(img, (img.width - n) / 2, (img.height - n) / 2, n, n, 0, 0, 256, 256);
  return c.toDataURL('image/jpeg', 0.88);
}
async function viewProfile() {
  const p = await api('GET', '/api/me/profile');
  const meta = async msg => { S.meta = await api('GET', '/api/meta'); if (msg) toast(msg); render(); };
  $('#main').innerHTML = `<h1>Мой профиль</h1>
    <div class="panel prof"><div class="prof-h"><span class="ava prof-ava" data-uid="${p.id}">${esc(initials(p.name))}</span>
      <div class="prof-who"><h2>${esc(p.name)}</h2><p class="sub">${esc(S.meta.roles[p.role] || p.role)} · логин ${esc(p.login)}</p>
        ${p.can_edit ? `<div class="row"><label class="btn upl">${ic('image')} ${p.photo ? 'Поменять фото' : 'Поставить фото'}<input type="file" id="prPhoto" accept=".jpg,.jpeg,.png,.webp,image/jpeg,image/png,image/webp"></label>${p.photo ? '<button class="btn" id="prDel">Убрать фото</button>' : ''}</div>` : ''}</div></div>
      ${p.can_edit ? `<form id="prF" class="prof-f">
        <label class="f">Почта<input name="email" type="email" maxlength="100" value="${esc(p.email)}" placeholder="name@gmail.com" autocomplete="email"></label>
        <label class="f">Телефон<input name="phone" type="tel" maxlength="25" value="${esc(p.phone)}" placeholder="+7 701 123 45 67" autocomplete="tel"></label>
        <p class="sub">Почту и телефон видишь ты и директор. Фото видят все коллеги. Можно вставить снимок через Ctrl+V.</p>
        <div class="row"><button class="btn p">Сохранить</button></div></form>`
    // сотрудник свой профиль только смотрит (Iliyar, 2026-12-18): фото, почту и телефон меняют администратор и директор в «Сотрудниках»
    : `<div class="prof-f"><div><span class="sub">Почта</span><br>${esc(p.email || '—')}</div><div><span class="sub">Телефон</span><br>${esc(p.phone || '—')}</div>
        <p class="sub">Фото, имя, почту и телефон меняет администратор или директор. Нужно поправить — скажи ему.</p></div>`}</div>
    <div class="panel"><h3>Язык</h3>${langButtons()}</div>
    <div class="panel"><h3>Вход</h3><div class="row">${fullRole(S.me.role) ? '<button class="btn" id="prPass">Сменить пароль</button>' : '<span class="sub">Пароль тебе ставит администратор. Забыл пароль или нужен другой — скажи ему.</span>'}${fullRole(S.me.role) && !S.me.as_by ? '<button class="btn" id="prLogin">Сменить логин</button>' : ''}</div></div>`;
  if ($('#prPhoto')) $('#prPhoto').onchange = run(async e => {
    const f = e.target.files[0]; e.target.value = ''; if (!f) return;
    if (!/^image\/(jpeg|png|webp|gif)$/.test(f.type)) throw new Error('Это не фото. Подойдёт JPG или PNG');
    await api('POST', '/api/me/photo', { image: await photoSquare(f) }); await meta('Фото поставлено');
  });
  if ($('#prDel')) $('#prDel').onclick = run(async () => { await api('DELETE', '/api/me/photo'); await meta('Фото убрано'); });
  if ($('#prF')) $('#prF').onsubmit = run(async e => {
    e.preventDefault(); const fd = new FormData(e.target);
    await api('POST', '/api/me/profile', { email: fd.get('email'), phone: fd.get('phone') }); toast('Сохранено');
  });
  $$('[data-lang]').forEach(b => b.onclick = () => setLang(b.dataset.lang));
  if ($('#prPass')) $('#prPass').onclick = changePassword;
  if ($('#prLogin')) $('#prLogin').onclick = changeLogin;
}

// выбор языка: русский, қазақша, English, 中文 (web/i18n.js); хранится на этом компьютере
const langButtons = () => `<div class="langs" translate="no">${LANGS.map(([k, n]) => `<button type="button" class="chip ${k === LANG ? 'on' : ''}" data-lang="${k}">${n}</button>`).join('')}</div>`;
function langDialog() {
  modal(`<h2>Язык</h2>${langButtons()}<div class="row" style="margin-top:16px"><button class="btn" data-close>Закрыть</button></div>`, el => {
    $$('[data-lang]', el).forEach(b => b.onclick = () => setLang(b.dataset.lang));
  });
}

// ---------- «Обновить у себя» (canary.go): новая версия сначала только у администратора ----------
// полоса внизу страницы новой версии: «пока только у тебя» и две кнопки
function canaryBar() {
  let b = $('.canary-bar');
  if (!S.canary || !S.me) { if (b) b.remove(); return; }
  if (!b) { b = document.createElement('div'); b.className = 'canary-bar'; document.body.appendChild(b); }
  b.innerHTML = `<span><b>Новая версия ${esc(S.canary.ver)} — пока только у тебя.</b>${S.canary.of ? ` <span>Сотрудники работают в версии ${esc(S.canary.of)}.</span>` : ''}</span>
    <button type="button" class="btn sm p" id="cnAll">Обновить у всех</button><button type="button" class="btn sm" id="cnBack">Вернуться на старую</button>`;
  $('#cnAll', b).onclick = () => canaryPromote(S.canary.ver);
  $('#cnBack', b).onclick = run(canaryBack);
}
function canaryStart(ver) {
  modal(`<h2>Обновить у себя до ${esc(ver)}?</h2>
    <p>Новая версия запустится рядом с прежней и придёт только к тебе: ты работаешь в ней с настоящими студентами и пишешь сотрудникам, а у них пока всё как было.</p>
    <p class="sub">Перед запуском программа сама сделает резервную копию. Новая версия может сразу дописать базу — прежняя этого не заметит. Скачать и запустить — до пары минут.</p>
    <div class="row"><button class="btn p" id="y">Обновить у себя</button><button class="btn" data-close>Не сейчас</button></div>`, (el, close) => {
    $('#y', el).onclick = run(async () => {
      $('#y', el).disabled = true; $('#y', el).textContent = 'Скачиваю и запускаю…';
      try { await api('POST', '/api/canary/start'); } catch (er) { close(); throw er; }
      location.reload(); // страница откроется уже в новой версии
    });
  });
}
function canaryPromote(ver) {
  modal(`<h2>Обновить у всех до ${esc(ver)}?</h2>
    <p>Сейчас — программа перезапустится и будет недоступна у всех секунд 10, дальше у сотрудников обновится сама. Ночью — в 00:00, когда никто не работает.</p>
    <div class="row"><button class="btn p" id="pNow">Сейчас</button><button class="btn" id="pNight">Ночью в 00:00</button><button class="btn" data-close>Не сейчас</button></div>`, (el, close) => {
    $('#pNight', el).onclick = run(async () => {
      const r = await api('POST', '/api/canary/promote', { when: 'night' });
      close();
      toast(`Ночью в 00:00 версия ${r.approved} встанет у всех${r.auto_turned_on ? '. Ночное обновление включено' : ''}`);
      if (S.view === 'settings') viewSettings();
    });
    $('#pNow', el).onclick = run(async () => {
      $('#pNow', el).disabled = true; $('#pNow', el).textContent = 'Ставлю…';
      try { await api('POST', '/api/canary/promote', { when: 'now' }); } catch (er) { close(); throw er; }
      el.innerHTML = '<h2>Готово</h2><p>Программа перезапускается у всех, страница обновится сама.</p>';
      const wait = async () => { try { const st = await fetch('/api/state').then(r => r.json()); if (st.version === ver && !st.canary) { location.reload(); return; } } catch (e) { } setTimeout(wait, 2000); };
      setTimeout(wait, 4000);
    });
  });
}
async function canaryBack() {
  if (!confirm(T('Вернуться на прежнюю версию? Новая закроется, у всех останется прежняя.'))) return;
  await api('POST', '/api/canary/stop');
  location.reload(); // страница откроется в прежней версии
}
async function canaryNight() {
  const r = await api('POST', '/api/canary/promote', { when: 'night' });
  toast(`Ночью в 00:00 версия ${r.approved} встанет у всех${r.auto_turned_on ? '. Ночное обновление включено' : ''}`);
  viewSettings();
}

// обновить программу у всех сейчас (кнопка в «Настройках» и вверху у директора)
function updateNow(ver) {
  modal(`<h2>Обновить у всех до ${esc(ver)}?</h2><p>Программа перезапустится, у всех она будет недоступна секунд 10. Перед этим сама сделает резервную копию.</p>
    <div class="row"><button class="btn p" id="y">Обновить</button><button class="btn" data-close>Не сейчас</button></div>`, (el, close) => {
    $('#y', el).onclick = run(async () => {
      $('#y', el).disabled = true; $('#y', el).textContent = 'Скачиваю…';
      try { await api('POST', '/api/update/apply'); } catch (er) { close(); throw er; }
      el.innerHTML = '<h2>Готово</h2><p>Программа перезапускается, страница обновится сама.</p>';
      const wait = async () => { try { const st = await fetch('/api/state').then(r => r.json()); if (st.version === ver) { location.reload(); return; } } catch (e) { } setTimeout(wait, 2000); };
      setTimeout(wait, 4000);
    });
  });
}


async function viewSettings() {
  const [d, upd] = await Promise.all([api('GET', '/api/settings'), api('GET', '/api/update')]);
  const s = d.settings;
  const f = (k, t, type = 'text', hint = '') => `<label class="f">${t}<input type="${type}" name="${k}" value="${esc(s[k])}">${hint ? `<span class="sub">${hint}</span>` : ''}</label>`;
  const sel = (k, t, opts) => `<label class="f">${t}<select name="${k}">${opts.map(([v, n]) => `<option value="${v}" ${String(s[k]) === v ? 'selected' : ''}>${esc(n)}</option>`).join('')}</select></label>`;
  const b = d.backup;
  const secs = [['main', 'Программа'], ['work', 'Рабочий день'], ['fines', 'Штрафы и зарплата'], ['safe', 'Копии и защита'], ['web', 'Сайты']];
  const sec = S.setSec = secs.some(([k]) => k === S.setSec) ? S.setSec : (upd.available ? 'main' : 'work');
  $('#main').innerHTML = `<div class="bar"><div><h1>Настройки</h1></div></div>
    <div class="chips" style="margin-bottom:14px">${secs.map(([k, t]) => `<button class="chip ${k === sec ? 'on' : ''}" data-sec-go="${k}">${t}${k === 'main' && upd.available ? ' •' : ''}</button>`).join('')}</div>
    <div data-sec="main"><div class="panel"><h3>Язык</h3>${langButtons()}</div>
    <div class="panel"><h3>Новогоднее оформление</h3><p class="sub">Снег, гирлянда, ёлка и поздравление — у всех сотрудников. Сами они его не выключат.</p>
      <div class="chips">${[['auto', 'Само: с 18 декабря по 14 января'], ['on', 'Включено'], ['off', 'Выключено']].map(([k, t]) => `<button class="chip ${nyMode() === k ? 'on' : ''}" data-ny="${k}" ${S.meta.ny_edit ? '' : 'disabled'}>${t}</button>`).join('')}</div>
      <p class="sub">${nyOn() ? 'Сейчас: включено' : 'Сейчас: выключено'}${S.meta.ny_edit ? '' : ' · <span>Менять может только администратор</span>'}</p>
      <h4 style="margin:16px 0 4px">Поздравление на весь экран</h4>
      <p class="sub">Каждый сотрудник увидит его один раз, когда зайдёт в программу в первый новогодний день, и ещё раз после 1 января.</p>
      <div class="row nyg-set">${S.meta.ny_photo ? `<img class="nyg-thumb" src="/api/ny/photo?v=${encodeURIComponent(S.meta.ny_photo)}" alt="Фото поздравления">` : ''}
        ${S.meta.ny_edit ? `<label class="btn upl">${S.meta.ny_photo ? 'Заменить фото' : 'Поставить фото'}<input type="file" id="nyPh" accept="image/*"></label>${S.meta.ny_photo ? '<button class="btn" id="nyPhDel">Убрать фото</button>' : ''}` : ''}
        <button class="btn" id="nyPrev">Посмотреть поздравление</button></div>
      ${S.meta.ny_edit ? '<p class="sub">Если поставить новое фото, поздравление покажется всем ещё раз.</p>' : ''}</div>${updatePanel(upd)}
    ${d.addresses ? `<div class="panel"><h3>Как поставить программу сотруднику</h3><p class="sub">${S.me.role === 'admin' ? 'Этот блок видит только администратор: сотрудники и директор его не видят.' : 'Этот блок видите только вы: администратора в программе нет.'}</p><p>${d.addresses.map(ip => `<b>http://${ip}:${d.port}</b>`).join(' или ') || 'не найден'}</p><p class="sub">Версия ${esc(d.version)} · папка программы ${esc(d.base)}</p>
      ${d.addresses.length ? `<p><b>Поставить программу сотруднику:</b> на его компьютере нажмите вместе клавиши <b>Windows</b> и <b>R</b>, наберите строку ниже и нажмите Enter. Программа скачается с этого сервера и откроется сама. Если спросит «Заблокировать этот компьютер…?», нажмите «Нет» (если блокировать не нужно). Старую программу удалять не нужно: новая встанет на её место, вход и WhatsApp сохранятся. Строку набирайте только на компьютере сотрудника, не на этом.</p>
      ${d.addresses.map(ip => `<p><code class="cmdl">powershell irm ${esc(ip)}:${d.port}/install|iex</code></p>`).join('')}` : ''}<div id="tnBox"></div></div>` : `<div class="panel"><h3>Программа</h3><p class="sub">Версия ${esc(d.version)}</p></div>`}</div>
    <form id="setF">
    <div class="panel" data-sec="work"><h3>Рабочий график</h3><div class="grid2">${f('work_start', 'Начало дня', 'time')}${f('work_end', 'Конец дня', 'time')}${f('lunch_start', 'Обед с', 'time')}${f('lunch_end', 'Обед до', 'time')}${f('late_after', 'Опоздание считается после', 'time')}</div></div>
    <div class="panel" data-sec="work"><h3>Сколько дней на каждый этап</h3><div class="grid2">${f('dl_docs', 'Сбор документов, рабочих дней', 'number')}${f('dl_visa', 'Виза, дней', 'number')}${f('dl_travel', 'Билеты и вылет, дней', 'number')}${f('forgot_days', '«Забытый клиент»: рабочих дней без действий (0 = выключить)', 'number')}</div><p class="sub">У подачи в вузы срок = дедлайн регистрации из приглашения. Новые сроки применяются к студентам, которые придут на этап после изменения.</p></div>
    <div class="panel" data-sec="fines"><h3>Перерывы и штрафы</h3><div class="grid2">${f('limit_wc', 'Короткий перерыв, минут за раз', 'number')}${f('limit_brk', 'Перерывы, минут в день', 'number')}${f('fine_late', 'Штраф за опоздание, ₸', 'number')}${f('fine_overdue', 'Штраф за просрочку, ₸', 'number')}${f('fine_break', 'Штраф за перерыв сверх лимита, ₸', 'number')}${f('overtime_coef', 'Переработка, коэффициент', 'text', 'например 1.5')}</div></div>
    <div class="panel" data-sec="fines"><h3>Как считать зарплату</h3><div class="grid2">
      ${sel('fine_order', 'Откуда снимать штрафы', [['bonus_salary', 'Сначала с премии, когда премия кончилась — с оклада'], ['bonus', 'Только с премии (оклад не уменьшается)']])}
      ${sel('salary_by_days', 'Оклад начисляется', [['1', 'За отработанные дни'], ['0', 'Полностью, сколько бы ни отработал']])}
      ${sel('warn_first_late', 'Первое опоздание за месяц', [['0', 'Сразу штраф'], ['1', 'Только предупреждение']])}
      ${sel('warn_first_overdue', 'Первая просрочка за месяц', [['0', 'Сразу штраф'], ['1', 'Только предупреждение']])}
      ${sel('warn_first_break', 'Первый перерыв сверх лимита за месяц', [['0', 'Сразу штраф'], ['1', 'Только предупреждение']])}
      ${f('pay_day_to', 'Зарплату выплачиваем с 1 по … число следующего месяца', 'number')}
      ${f('pay_track_from', 'Выплаты в программе ведутся с месяца', 'month', 'Прошлые месяцы считаются выплаченными. Новые правила действуют с этого месяца.')}
      <label class="f">Праздники и нерабочие дни (по одной дате в строке)<textarea name="holidays" rows="5" spellcheck="false" placeholder="2027-01-01">${esc(s.holidays || '')}</textarea><span class="sub">В эти дни нет опозданий и выхода в 19:00, они не входят в рабочие дни месяца, а работа в праздник считается переработкой. Праздники РК уже вписаны; переносы выходных, которые объявляет правительство, добавьте сами.</span></label></div>
      <p class="sub"><b>Покажите бухгалтеру.</b> По Трудовому кодексу РК штрафы из зарплаты как наказание запрещены: законно не доплачивать премию по положению о премировании. Если бухгалтер скажет, что так нельзя, выберите «Только с премии».</p></div>
    <div class="panel" data-sec="safe"><h3>Резервные копии</h3><p>Последняя копия: <b>${b.last ? fdt(b.last) : 'ещё не было'}</b>${b.error ? `<br><span class="err">${esc(b.error)}</span>` : ''}
      ${b.dir2 ? `<br>Вторая копия: <b>${b.last2 ? fdt(b.last2) : 'ещё не было'}</b>${b.error2 ? `<br><span class="err">${esc(b.error2)}</span>` : ''}` : ''}</p>
      <div class="grid2">${f('backup_dir', 'Папка для копий', 'text', 'Лучше другой диск, например D:\\QoldauBackup. Пусто = папка backups рядом с программой.')}
      ${f('backup_dir2', 'Вторая папка для копий (другой диск, флешка или компьютер)', 'text', 'Например E:\\QoldauBackup или \\\\PC-BUH\\QoldauBackup. Пусто = без второй копии.')}
      ${f('backup_hours', 'Делать копию каждые, часов', 'number')}${f('backup_keep', 'Хранить копии, дней', 'number', 'Копии за последние 2 суток хранятся все, старше — по одной на день.')}</div>
      <p class="sub">Сейчас копии лежат в: ${esc(b.dir)}${b.dir2 ? ' и ' + esc(b.dir2) : ''}.</p>
      ${b.enc ? '<p>🔒 <b>Копии зашифрованы.</b> База и документы в копиях открываются только ключом шифрования. Кто унесёт флешку или папку с копиями, ничего не прочитает.</p>'
        : '<p class="err"><b>Копии сейчас не шифруются:</b> ключ шифрования не загружен. Копия делается только в первую папку, во вторую не кладётся, пока ключ не вернут.</p>'}
      <p><b>Без ключа копию не открыть.</b> Если сервер сломается, данные из копии вернутся только с записанным ключом.</p>
      ${b.key_saved ? '<p class="sub">✓ Ключ записан.</p>' : '<p class="err">Ключ ещё не записан. Запиши его ниже, в «Ключ шифрования документов и копий», и храни на бумаге отдельно от сервера.</p>'}
      <button type="button" class="btn" id="bkNow">Сделать копию сейчас</button></div>
    <div class="panel" data-sec="safe"><h3>Ключ шифрования документов и копий</h3>
      ${b.key_error ? `<p class="err">${esc(b.key_error)}</p>` : ''}
      <p>Документы на сервере, а в резервных копиях и база, и документы хранятся в зашифрованном виде. Кто скопирует папку с документами или копиями, ничего не сможет открыть.</p>
      <p><b>Важно:</b> если сервер сломается и ключ потеряется, ни документы, ни копии базы не открыть. Перепиши ключ на бумагу и храни в сейфе, отдельно от сервера.</p>
      <div id="keyBox">${b.key_saved ? '<p class="sub">✓ Ты отметил, что ключ записан.</p>' : '<p class="err">Ключ ещё не записан.</p>'}
      <div class="row"><input type="password" id="keyPass" placeholder="Твой пароль" style="width:200px"><button type="button" class="btn" id="keyShow">Показать ключ</button></div></div></div>
    <div class="panel" data-sec="safe"><h3>Безопасность</h3><div class="grid2">${f('session_hours', 'Выход из программы после бездействия, часов', 'number')}</div></div>
    <div class="panel" data-sec="web"><h3>Какие сайты можно сотрудникам</h3>
      <label class="f">Какие сайты можно открывать сотрудникам, по одному в строке<textarea name="web_allow" rows="5" placeholder="Например:&#10;cucas.cn&#10;visa.kz">${esc(s.web_allow)}</textarea></label>
      <p class="sub">Пусто — можно все сайты. WhatsApp, ChatGPT (в своей вкладке) и Google (поиск, почта, вход в аккаунт) открыты всегда. Настройки общего аккаунта Google (пароль, телефон, выгрузка данных) сотрудникам закрыты всегда. На тебя ограничения не действуют. Сайт открывается вместе со всеми его разделами: cucas.cn — это и www.cucas.cn, и apply.cucas.cn.</p>
      <p class="sub">Общий аккаунт Google: на каждом компьютере сотрудника открой «Браузер» под его входом в Qoldau и войди в Google сам. Пароль сотрудникам не говори: браузер его не запоминает, а вход сохраняется.</p></div>
    <div class="setsave" data-sec="work fines safe web"><button class="btn p">Сохранить</button></div></form>`;
  $$('[data-ny]').forEach(b => b.onclick = run(async () => { await api('POST', '/api/settings', { ny_decor: b.dataset.ny }); setNyMode(b.dataset.ny); render(); toast('Сохранено'); }));
  if ($('#nyPh')) $('#nyPh').onchange = run(async e => { const f = e.target.files[0]; if (!f) return; S.meta.ny_photo = await nyPhotoUpload(f); try { localStorage.setItem('qoldau-nygreet-' + S.me.id, nyGreetTag()); } catch (e) { } render(); toast('Фото поставлено'); }); // кто поставил, тому не показываем сразу: для этого есть «Посмотреть поздравление»
  if ($('#nyPhDel')) $('#nyPhDel').onclick = run(async () => { await api('DELETE', '/api/ny/photo'); S.meta.ny_photo = ''; render(); toast('Фото убрано'); });
  if ($('#nyPrev')) $('#nyPrev').onclick = () => nyGreet();
  const showSec = k => { S.setSec = k; $$('[data-sec]').forEach(el => el.hidden = !el.dataset.sec.split(' ').includes(k)); $$('[data-sec-go]').forEach(b => b.classList.toggle('on', b.dataset.secGo === k)); };
  showSec(sec);
  $$('[data-sec-go]').forEach(b => b.onclick = () => showSec(b.dataset.secGo));
  pcList(); // все компьютеры сотрудников в «Обновлениях»: версия, «Обновить», проценты — только администратору
  tnDraw(); // вход из дома: ссылка и кому можно (teachnet.go)
  $('#setF').onsubmit = run(async e => { e.preventDefault(); const o = {}; new FormData(e.target).forEach((v, k) => o[k] = v); await api('POST', '/api/settings', o); S.meta = await api('GET', '/api/meta'); webProfile(); toast('Настройки сохранены'); viewSettings(); });
  $$('[data-lang]').forEach(b => b.onclick = () => setLang(b.dataset.lang));
  $('#updAuto').onchange = run(async e => { await api('POST', '/api/update/settings', { auto: e.target.checked }); toast(e.target.checked ? 'Ночью в 00:00 встанет одобренная версия' : 'Ночное обновление выключено'); });
  if ($('#updCheck')) $('#updCheck').onclick = run(async e => { e.target.disabled = true; e.target.textContent = 'Проверяю…'; try { await api('POST', '/api/update/check'); } finally { viewSettings(); } });
  if ($('#updGo')) $('#updGo').onclick = () => updateNow(upd.available);
  if ($('#updNight')) $('#updNight').onclick = run(canaryNight);
  if ($('#cnStart')) $('#cnStart').onclick = () => canaryStart(upd.available);
  if ($('#cnAll2')) $('#cnAll2').onclick = () => canaryPromote(upd.canary.ver);
  if ($('#cnBack2')) $('#cnBack2').onclick = run(canaryBack);
  if ($('#updTokF')) $('#updTokF').onsubmit = run(async e => {
    e.preventDefault();
    const t = e.target.token.value.trim();
    if (!t) { toast('Вставьте ключ из GitHub', true); return; }
    await api('POST', '/api/update/settings', { token: t });
    let ok = true;
    try { await api('POST', '/api/update/check'); } catch (er) { ok = false; }
    toast(ok ? 'Ключ сохранён, GitHub его принял' : 'Ключ сохранён, но проверка не прошла: причина — в рамке выше', !ok);
    viewSettings();
  });
  if ($('#updTokDel')) $('#updTokDel').onclick = run(async () => {
    if (!confirm('Убрать ключ доступа к GitHub? Если репозиторий закрытый, сервер перестанет видеть новые версии.')) return;
    await api('POST', '/api/update/settings', { token: '' });
    toast('Ключ убран'); viewSettings();
  });
  $('#keyShow').onclick = run(async () => {
    const r = await api('POST', '/api/security/key', { password: $('#keyPass').value });
    $('#keyBox').innerHTML = `<p style="font:600 20px monospace;letter-spacing:1px;background:#fff8e1;color:#3a2a00;padding:12px;border-radius:8px">${esc(r.key)}</p>
      <p class="sub">Перепиши все 64 символа (цифры и буквы a–f). Не фотографируй и не сохраняй на компьютер.</p>
      <button type="button" class="btn ok" id="keyOk">Я записал ключ</button>`;
    $('#keyOk').onclick = run(async () => { await api('POST', '/api/security/key-saved'); toast('Отмечено'); viewSettings(); });
  });
  $('#bkNow').onclick = run(async e => { e.target.disabled = true; e.target.textContent = 'Делаю копию…'; try { await api('POST', '/api/backup'); toast('Резервная копия готова'); } finally { viewSettings(); } });
}

// ---------- директор: продажи (перенос из Бугмашины) ----------
// Деньги видит только директор. Правила те же, что в Бугмашине: 4+6/6+6 и расторгнутые
// возвратом договоры живут в своих архивах и не попадают в обычные итоги.
const PAY_TAG = { unpaid: 'bad', prepaid: 'warn', partial: 'warn', almost: 'acc', paid: 'ok', over: 'acc', refund: 'bad' };
const PAY_NAME = { unpaid: 'Не платил', prepaid: 'Предоплата', partial: 'Оплачено частично', almost: 'Почти оплачено', paid: 'Оплачено полностью', over: 'Переплата', refund: 'Возврат' };
const payTag = st => st ? `<span class="tag ${PAY_TAG[st] || ''}">${PAY_NAME[st] || esc(st)}</span>` : '';
const PAY_METHODS = [['', '—'], ['kaspi', 'Kaspi'], ['cash', 'Наличные'], ['card', 'Карта'], ['bank', 'Банк'], ['installment', 'Рассрочка'], ['other', 'Другое']];
const methodName = m => (PAY_METHODS.find(([k]) => k === m) || [, m || ''])[1];
const PROGRAMS = ['1', '4+1', '4+6', '6+6', 'Бакалавриат'];
const SALES_SHOW = [['main', 'Обычные'], ['archive', 'Старые 4+6 и 6+6'], ['refunds', 'Возвраты'], ['all', 'Все вместе']];
const debtText = deals => { if (!deals || !deals.length) return ''; const n = deals.reduce((a, x) => a + x.left, 0); return n ? money(n) : 'нет'; };
// одно и то же ФИО (без учёта регистра и лишних пробелов): клиент в договоре — это и есть студент
const sameName = (a, b) => String(a || '').trim().replace(/\s+/g, ' ').toLowerCase() === String(b || '').trim().replace(/\s+/g, ' ').toLowerCase();
const dealName = d =>esc(d.client || 'без клиента') + (d.contract_no ? ` <span class="sub">№${esc(d.contract_no)}</span>` : '');

async function viewSales() {
  const F = salesF();
  if (F.mode === 'register') { F.mode = 'main'; ctrState().tab = 'reg'; S.view = 'contracts'; return render(); } // реестр переехал в «Договоры»
  const head = `<div class="bar"><div><h1>Продажи</h1></div>
    <div class="row"><button class="btn p" id="slAdd">+ Сделка</button></div></div>`;
  const bindHead = () => {
    $('#slAdd').onclick = () => newDealDialog();
    if ($('#slImp')) $('#slImp').onclick = () => importDealsDialog();
  };
  if (F.mode === 'due') return salesDue(head, bindHead);
  if (F.mode === 'register') return salesRegister(head, bindHead);
  if (F.mode === 'control') return salesControl(head, bindHead);
  const qs = new URLSearchParams({ mode: F.mode, ...Object.fromEntries(['month', 'q', 'status', 'commission', 'manager', 'link'].filter(k => F[k]).map(k => [k, F[k]])) });
  const d = await api('GET', '/api/deals?' + qs);
  const t = d.totals, arch = F.mode === 'archive' || F.mode === 'refunds';
  const tile = (cls, name, v, sub = '') => `<div class="tile ${cls}"><span class="sub">${name}</span><b>${v}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
  let tiles;
  if (F.mode === 'refunds') tiles = tile('', 'Расторгнуто договоров', t.count, `на ${money(t.amount)}`) + tile('', 'Было получено', money(t.received)) + tile('bad', 'Возвращено', money(t.refunded)) + tile('ok', 'Осталось у компании', money(t.retained)) + (t.flagged ? tile('warn', 'Проверить данные', t.flagged) : '');
  else tiles = tile('', 'Договоров', t.count, `клиентов: ${t.clients}`) + tile('', 'На сумму', money(t.amount)) + tile('ok', 'Клиенты заплатили', money(t.paid)) + tile(t.left ? 'warn' : '', 'Клиенты должны', money(t.left))
    + (d.flow ? tile('ok', `Пришло денег за ${monthLabel(F.month).toLowerCase()}`, money(d.flow.received), `по всем сделкам${d.flow.refunded ? ` · вернули: ${money(d.flow.refunded)}` : ''}`) : '');
  const archTbl = d.archive ? `<div class="tablewrap" style="margin-bottom:14px"><table><tr><th>Программа</th><th class="n">Сделок</th><th class="n">Клиентов</th><th class="n">Сумма</th><th class="n">Оплачено</th><th class="n">Долг</th></tr>
    ${['4+6', '6+6'].map(k => { const a = d.archive[k]; return `<tr><td><b>${k}</b></td><td class="n">${a.count}</td><td class="n">${a.clients}</td><td class="n">${money(a.amount)}</td><td class="n">${money(a.paid)}</td><td class="n">${money(a.left)}</td></tr>`; }).join('')}</table></div>` : '';
  const stOpts = [['', 'Любой статус'], ['debt', 'Есть долг'], ['overdue', 'Просрочен график'], ...Object.entries(PAY_NAME)];
  const moreOn = F.mode !== 'main' || F.status || F.commission || F.link;
  $('#main').innerHTML = head + `<form id="slF" class="slf">
      <div class="row">
        ${arch ? '' : F.month ? `<div class="smonth"><button type="button" class="btn" id="slPrev" aria-label="Прошлый месяц">‹</button><b>${esc(monthLabel(F.month))}</b><button type="button" class="btn" id="slNext" aria-label="Следующий месяц">›</button></div>
          <button type="button" class="btn sm" id="slAllM">Все месяцы</button>` : `<b>Все месяцы</b> <button type="button" class="btn sm" id="slThisM">По месяцам</button>`}
        <input type="search" name="q" value="${esc(F.q)}" placeholder="Найти: клиент, № договора, телефон" title="Ищет по всем месяцам" class="slq">
        <select name="manager" aria-label="Продажник"><option value="">Все продажники</option>${d.managers.map(m => `<option ${m === F.manager ? 'selected' : ''}>${esc(m)}</option>`).join('')}</select>
        <button type="button" class="btn ${moreOn ? 'on' : ''}" id="slMore" aria-expanded="${moreOn ? 'true' : 'false'}">Ещё фильтры${moreOn ? ' •' : ''}</button>
      </div>
      <div class="row slmore" id="slMoreBox" ${moreOn ? '' : 'hidden'}>
        <label class="f">Какие сделки<select name="mode" id="slMode">${SALES_SHOW.map(([k, v]) => `<option value="${k}" ${k === F.mode ? 'selected' : ''}>${v}${d.counts[k] != null ? ` (${d.counts[k]})` : ''}</option>`).join('')}</select></label>
        <label class="f">Оплата<select name="status">${stOpts.map(([k, v]) => `<option value="${k}" ${k === F.status ? 'selected' : ''}>${v}${k && d.by_status[k] ? ` (${d.by_status[k]})` : ''}</option>`).join('')}</select></label>
        <label class="f">Комиссия продажнику<select name="commission">${[['', 'Все'], ['no', 'Без комиссии'], ['yes', 'С комиссией']].map(([k, v]) => `<option value="${k}" ${k === F.commission ? 'selected' : ''}>${v}</option>`).join('')}</select></label>
        <label class="f">Студент<select name="link">${[['', 'Все'], ['none', 'Студент не заведён'], ['yes', 'Студент заведён']].map(([k, v]) => `<option value="${k}" ${k === F.link ? 'selected' : ''}>${v}</option>`).join('')}</select></label>
        <p class="sub" style="flex-basis:100%;margin:0">«Обычные» — без старых 4+6 и 6+6 и без договоров, расторгнутых возвратом: их видно в «Какие сделки».</p>
      </div></form>
    <div class="tiles">${tiles}</div>${archTbl}
    <div class="tablewrap"><table><tr><th>Дата</th><th>Студент</th><th>Программа</th><th>Продажник</th><th class="n">Сумма договора</th><th class="n">Заплатил</th><th class="n">Должен</th><th>Оплата</th></tr>
    ${d.deals.map(x => `<tr data-deal="${x.id}" style="cursor:pointer"><td>${fd(x.date) || '—'}</td>
      <td><b>${dealName(x)}</b>${x.no_commission ? ' <span class="tag">без комиссии</span>' : ''}${x.flags.length ? ` <span class="tag warn" title="${esc(x.flags.join('; '))}">проверьте данные</span>` : ''}${x.legacy_guess ? ' <span class="tag warn" title="Старая запись Бугмашины без списка оплат">старая запись</span>' : ''}
      <div style="margin-top:4px">${x.student_id ? `<a href="#" class="btn sm" data-open="${x.student_id}">${sameName(x.student, x.client) ? 'Карточка студента' : esc(x.student)}</a>${x.student_archived ? ' <span class="tag">архив</span>' : ''}` : `<button class="btn sm" data-mkstu="${x.id}" title="Завести студента на «Сбор документов»">Завести студента</button>`}</div></td>
      <td>${esc(x.program || '—')}</td><td>${esc(x.manager || '—')}</td><td class="n">${money(x.amount)}</td><td class="n">${money(x.paid)}</td>
      <td class="n">${x.left ? money(x.left) : '—'}${x.overdue ? `<br><span class="tag bad">просрочка ${days(x.overdue)}</span>` : x.next_due ? `<br><span class="sub">до ${fd(x.next_due)}</span>` : ''}</td><td>${payTag(x.status)}${x.amount > 0 && x.paid > 0 && x.paid < x.amount ? `<br><span class="sub">${Math.round(x.paid * 100 / x.amount)}%</span>` : ''}</td></tr>`).join('') || `<tr><td colspan="8" class="sub">${d.counts.all ? 'Ничего не найдено. Измени фильтр или выбери «все месяцы».' : 'Сделок пока нет. Нажми «+ Сделка» или «Перенести из Бугмашины».'}</td></tr>`}</table></div>`;
  bindHead();
  const apply = () => { const f = new FormData($('#slF')); ['q', 'status', 'manager', 'commission', 'link'].forEach(k => F[k] = f.get(k) || ''); viewSales(); };
  $('#slMode').onchange = e => { F.mode = e.target.value; F.status = ''; viewSales(); };
  $$('#slF select:not(#slMode)').forEach(s => s.onchange = apply);
  $('#slF').onsubmit = e => { e.preventDefault(); apply(); };
  let qT; $('#slF [name=q]').oninput = () => { clearTimeout(qT); qT = setTimeout(apply, 600); };
  $('#slMore').onclick = () => { const b = $('#slMoreBox'); b.hidden = !b.hidden; $('#slMore').setAttribute('aria-expanded', String(!b.hidden)); };
  if ($('#slPrev')) { $('#slPrev').onclick = () => { F.month = shiftMonth(F.month, -1); viewSales(); }; $('#slNext').onclick = () => { F.month = shiftMonth(F.month, 1); viewSales(); }; }
  if ($('#slAllM')) $('#slAllM').onclick = () => { F.month = ''; viewSales(); };
  if ($('#slThisM')) $('#slThisM').onclick = () => { F.month = thisMonth(); viewSales(); };
  if (F.q && document.activeElement === document.body) { const q = $('#slF [name=q]'); q.focus(); q.setSelectionRange(q.value.length, q.value.length); }
  $$('[data-deal]').forEach(r => r.onclick = e => { if (e.target.closest('a,button')) return; dealDialog(+r.dataset.deal, viewSales); });
  $$('[data-mkstu]').forEach(b => b.onclick = run(async () => {
    b.disabled = true; const r = await api('POST', `/api/deals/${b.dataset.mkstu}/link`, { new: true });
    toast('Студент заведён на «Сбор документов»'); openStudent(r.student_id);
  }));
  bindOpen();
}

async function salesDue(head, bindHead) {
  const all = await api('GET', '/api/deals/due');
  const rows = all.filter(r => r.kind !== 'debt'), debts = all.filter(r => r.kind === 'debt'); // по графику / не доплатили без графика
  const late = rows.filter(r => r.overdue_days > 0), sum = l => l.reduce((a, r) => a + r.remaining, 0);
  setBadge('sales', late.length);
  const who = r => `<td><b>${esc(r.client || r.student || '—')}</b>${r.contract_no ? ` <span class="sub">№${esc(r.contract_no)}</span>` : ''}${r.student && !sameName(r.student, r.client) ? `<br><span class="sub">${esc(r.student)}</span>` : ''}</td>`;
  $('#main').innerHTML = head + `<p class="sub">Все, кто ещё не заплатил полностью. Когда клиент платит, программа сама закрывает самый ранний платёж по графику.</p>
    <div class="tiles"><div class="tile ${late.length ? 'bad' : 'ok'}"><span class="sub">Не заплатили вовремя</span><b>${late.length}</b><span class="sub">${money(sum(late))}</span></div>
      <div class="tile"><span class="sub">Ждём по графику</span><b>${rows.length}</b><span class="sub">${money(sum(rows))}</span></div>
      <div class="tile ${debts.length ? 'warn' : ''}"><span class="sub">Долг без графика</span><b>${debts.length}</b><span class="sub">${money(sum(debts))}</span></div>
      <div class="tile"><span class="sub">Должны всего</span><b>${money(sum(all))}</b><span class="sub"><span>клиентов:</span> ${new Set(all.map(r => r.deal_id)).size}</span></div></div>
    <h3>По графику оплат</h3>
    <div class="tablewrap"><table><tr><th>Когда заплатить</th><th>Студент</th><th>Программа</th><th class="n">Сколько по графику</th><th class="n">Ещё не заплатил</th><th>Заметка</th></tr>
    ${rows.map(r => `<tr data-deal="${r.deal_id}" class="${r.overdue_days ? 'badrow' : ''}" style="cursor:pointer"><td>${fd(r.due)}${r.overdue_days ? `<br><span class="tag bad">просрочка ${days(r.overdue_days)}</span>` : ''}</td>
      ${who(r)}<td>${esc(r.program || '—')}</td>
      <td class="n">${money(r.amount)}</td><td class="n">${money(r.remaining)}</td><td>${esc(r.note || '')}</td></tr>`).join('') || '<tr><td colspan="6" class="sub">Нет ожидаемых оплат. График добавляется в окне сделки.</td></tr>'}</table></div>
    <h3>Не заплатили полностью, графика нет</h3><p class="sub">Открой сделку и добавь график — программа сама напомнит, когда клиент должен платить.</p>
    <div class="tablewrap"><table><tr><th>Дата договора</th><th>Студент</th><th>Программа</th><th>Продажник</th><th class="n">Сумма договора</th><th class="n">Заплатил</th><th class="n">Ещё должен</th><th>Последняя оплата</th></tr>
    ${debts.map(r => { const planned = r.total - r.paid - r.remaining; return `<tr data-deal="${r.deal_id}" style="cursor:pointer"><td>${r.date ? fd(r.date) : '—'}</td>
      ${who(r)}<td>${esc(r.program || '—')}</td><td>${esc(r.manager || '—')}</td><td class="n">${money(r.total)}</td><td class="n">${money(r.paid)}</td>
      <td class="n"><b>${money(r.remaining)}</b>${planned > 0 ? `<br><span class="sub"><span>ещё по графику:</span> ${money(planned)}</span>` : ''}</td><td>${r.last_pay ? fd(r.last_pay) : '<span class="sub">не платил</span>'}</td></tr>`; }).join('') || '<tr><td colspan="8" class="sub">Таких нет: у всех, кто должен, есть график.</td></tr>'}</table></div>`;
  bindHead();
  $$('[data-deal]').forEach(r => r.onclick = () => dealDialog(+r.dataset.deal, viewSales));
}

async function salesControl(head, bindHead) {
  const [checks, ns] = await Promise.all([api('GET', '/api/deals/control'), api('GET', '/api/deals/noseller')]);
  const bad = checks.filter(c => c.items.length);
  $('#main').innerHTML = head + nsHTML(ns) + `<h3>Что проверить в сделках</h3><p class="sub">Программа только показывает, где может быть ошибка. Сама ничего не исправляет: открой сделку и проверь.</p>
    ${bad.length ? '' : '<div class="banner">Всё чисто: замечаний нет.</div>'}
    ${bad.map(c => `<div class="panel"><b>${esc(c.title)}: ${c.items.length}</b> <span class="sub">${esc(c.hint)}</span>
      <div style="margin-top:6px">${c.items.slice(0, 50).map(i => `<div><a href="#" data-deal="${i.deal_id}">${esc(i.label)}</a>${i.detail ? ` <span class="sub">— ${esc(i.detail)}</span>` : ''}</div>`).join('')}${c.items.length > 50 ? `<p class="sub">и ещё ${c.items.length - 50}</p>` : ''}</div></div>`).join('')}`;
  bindHead();
  $$('[data-deal]').forEach(a => a.onclick = e => { e.preventDefault(); dealDialog(+a.dataset.deal, viewSales); });
  nsBind(ns, viewSales);
}

// поле «студент» в форме сделки: создать нового, выбрать из списка или не связывать
async function studentPicker(cur) {
  const list = await api('GET', '/api/students');
  return `<option value="">— не связывать —</option><option value="new">+ завести нового на «Сбор документов»</option>
    ${cur && !list.some(s => s.id === cur) ? `<option value="${cur}" selected>текущий студент (в архиве)</option>` : ''}
    ${list.map(s => `<option value="${s.id}" ${s.id === cur ? 'selected' : ''}>${esc(s.name)} — ${esc(S.meta.stages[s.stage] || '')}</option>`).join('')}`;
}

// «№ договора» в новой сделке: программа подставляет следующий номер по компании, его можно поменять
async function fillContractNo(input) {
  const r = await api('GET', '/api/deals/next-no').catch(() => null);
  if (r && r.next && !input.value) { input.value = r.next; input.dataset.auto = r.next; }
}
const contractAuto = input => !!input.dataset.auto && input.value.trim() === input.dataset.auto;
const CONTRACT_HINT = ' <span class="sub" style="font-weight:400">(подставлен сам, можно поменять)</span>';

async function newDealDialog(pre = {}) {
  const stuOpts = pre.student_id ? '' : await studentPicker();
  modal(`<h2>Новая сделка</h2><form id="ndF" style="display:grid;gap:10px">
    <div class="grid2"><label class="f">ФИО клиента<input name="client" required value="${esc(pre.client || '')}"></label><label class="f">Телефон<input name="phone" value="${esc(pre.phone || '')}"></label></div>
    <div class="grid2"><label class="f">Дата договора<input type="date" name="date" value="${today()}" required></label><label class="f">№ договора${CONTRACT_HINT}<input name="contract_no"></label></div>
    <div class="grid2"><label class="f">Программа<input name="program" list="progL" placeholder="1, 4+1, 4+6, 6+6 или своё"></label><label class="f">Сумма договора, ₸<input type="number" name="amount" min="0" step="1" required></label></div>
    <div class="grid2"><label class="f">Первая оплата, ₸<input type="number" name="first" min="0" step="1" placeholder="если уже заплатили"></label><label class="f">Способ оплаты<select name="method">${PAY_METHODS.map(([k, v]) => `<option value="${k}">${v}</option>`).join('')}</select></label></div>
    <div class="grid2"><label class="f">Продажник<input name="manager"></label>${pre.student_id ? `<label class="f">Студент<input value="${esc(pre.client || '')}" disabled></label>` : `<label class="f">Студент в отделе<select name="stu">${stuOpts}</select></label>`}</div>
    <label class="row sub" style="gap:6px"><input type="checkbox" name="nc"> Без комиссии (бонус менеджеру не начисляется)</label>
    <label class="f">Заметка<input name="note"></label>
    <datalist id="progL">${PROGRAMS.map(p => `<option value="${p}">`).join('')}</datalist>
    <div class="row"><button class="btn p">Создать</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    fillContractNo($('[name=contract_no]', el));
    $('#ndF', el).onsubmit = run(async e => {
      e.preventDefault(); const f = Object.fromEntries(new FormData(e.target));
      const body = { client: f.client, phone: f.phone, date: f.date, contract_no: f.contract_no, contract_auto: contractAuto(e.target.contract_no), program: f.program, amount: +f.amount || 0, manager: f.manager, note: f.note, no_commission: !!f.nc, payment_method: f.method };
      if (+f.first) body.first_payment = +f.first;
      if (pre.student_id) body.student_id = pre.student_id; else if (f.stu === 'new') body.new_student = true; else if (f.stu) body.student_id = +f.stu;
      const r = await api('POST', '/api/deals', body);
      close(); toast(r.warning || 'Сделка создана', !!r.warning);
      if (pre.after) pre.after(); else viewSales();
      dealDialog(r.id, pre.after || viewSales);
    });
  });
}

// что будет с зарплатой после смены продажника (payEffect в dealseller.go)
function sellerEffect(effect, month) {
  const m = monthLabel(month);
  return effect === 'closed' ? `${m}: месяц закрыт, зарплата не изменится.`
    : effect === 'manual' ? `${m}: бонус тогда вносили вручную, зарплата не изменится.`
    : `Бонус за ${m} перейдёт к новому продажнику.`;
}

// окно сделки: данные, студент, оплаты, возвраты, график. after() обновляет то, что под окном.
function dealDialog(id, after) {
  modal('<p class="sub">Загрузка…</p>', (el, close) => {
    el.style.width = 'min(900px,96vw)'; el.style.maxWidth = '900px';
    const refresh = async () => { await draw(); after && after(); };
    const draw = run(async () => {
      const d = await api('GET', '/api/deals/' + id);
      const row = (cells) => `<tr>${cells.map(c => `<td>${c}</td>`).join('')}</tr>`;
      // дата, № договора и программа после сохранения заперты: ошибку исправляют кнопкой «Исправить» (dealcard.go)
      const lk = v => v ? 'readonly data-lock title="Поменять — кнопка «Исправить»"' : '';
      const locked = !!(d.date || d.contract_no || d.program);
      const CH_NAME = { amount: 'Сумма договора', date: 'Дата договора', contract_no: '№ договора', program: 'Программа' };
      const chVal = (f, v) => f === 'amount' ? money(+v) : f === 'date' ? fd(v) || '—' : esc(v || '—');
      const changes = (d.changes || []).map(c => `<li><span class="sub">${fdt(c.at)}${c.by ? ' · ' + esc(c.by) : ''}:</span> ${CH_NAME[c.field] || esc(c.field)} ${chVal(c.field, c.old)} → <b>${chVal(c.field, c.new)}</b></li>`).join('');
      const amountCh = (d.changes || []).find(c => c.field === 'amount');
      const del = (k, iid) => `<button class="btn sm bad" data-delit="${k}/${iid}" title="Удалить">✕</button>`;
      el.innerHTML = `<h2 style="margin-bottom:4px">${dealName(d)}</h2>
        <div class="row" style="margin-bottom:12px">${payTag(d.status)}${d.arch ? `<span class="tag">архив ${d.arch}</span>` : ''}${d.state === 'terminated' ? '<span class="tag bad">договор расторгнут возвратом</span>' : d.state === 'partial_active' ? '<span class="tag warn">частичный возврат, договор действует</span>' : ''}${d.ext_id ? '<span class="tag" title="Перенесена из Бугмашины">из Бугмашины</span>' : ''}${d.flags.map(f => `<span class="tag warn">${esc(f)}</span>`).join('')}</div>
        <div class="tiles"><div class="tile"><span class="sub">Сумма договора</span><b>${money(d.amount)}</b></div><div class="tile ok"><span class="sub">Оплачено</span><b>${money(d.paid)}</b><span class="sub">${d.pct}%${d.refund ? ` · возвраты ${money(d.refund)}` : ''}</span></div>
          <div class="tile ${d.left ? 'warn' : ''}"><span class="sub">Долг</span><b>${money(d.left)}</b>${d.overdue ? `<span class="sub" style="color:var(--bad)">просрочка ${days(d.overdue)}</span>` : ''}</div></div>
        ${d.legacy_paid ? `<div class="banner warn">Из Бугмашины пришла оплата ${money(d.legacy_paid)} без списка платежей${d.legacy_guess ? ' (там она считалась равной сумме договора — проверьте)' : ''}. Она учтена в «Оплачено».</div>` : ''}
        <div class="panel row" style="flex-wrap:wrap"><b>Продажник</b>
          <select id="dlSeller" style="width:300px" aria-label="Продажник">
            ${d.seller_id ? '' : `<option value="">${d.manager ? `«${esc(d.manager)}» не найден` : '— не выбран —'}</option>`}
            ${(d.sellers || []).map(s => `<option value="${s.id}" ${s.id === d.seller_id ? 'selected' : ''}>${esc(s.name)}${s.archived ? ' (в архиве)' : ''}</option>`).join('')}</select>
          <button class="btn sm p" id="dlSellerSave">Сохранить продажника</button>
          ${d.seller_id ? '<span class="sub">ему идёт бонус по этой сделке</span>' : '<span class="tag warn">не выбран: бонус никому не идёт, сделку не видит ни продажник, ни РОП</span>'}</div>
        <details ${d.client ? '' : 'open'} class="panel"><summary><b>Данные сделки</b></summary><form id="dlF" style="display:grid;gap:10px;margin-top:10px">
          <div class="grid2"><label class="f">ФИО клиента<input name="client" required value="${esc(d.client)}"></label><label class="f">Телефон<input name="phone" value="${esc(d.phone)}"></label></div>
          <div class="grid2"><label class="f">Дата договора<input type="date" name="date" value="${esc(d.date)}" ${lk(d.date)}></label><label class="f">№ договора<input name="contract_no" value="${esc(d.contract_no)}" ${lk(d.contract_no)}></label></div>
          <div class="grid2"><label class="f">Программа<input name="program" list="progL2" value="${esc(d.program)}" ${lk(d.program)}></label><label class="f">Сумма договора, ₸<input type="number" name="amount" min="0" step="1" value="${d.amount}"></label></div>
          ${locked ? `<p class="sub" id="dlLockNote" style="margin:0">Дату, № договора и программу после сохранения не меняют. Ошибка — <button type="button" class="btn sm" id="dlFix">Исправить</button></p>` : ''}
          ${changes ? `<div><span class="sub">Изменения</span><ul class="dl-ch">${changes}</ul></div>` : ''}
          ${d.refund ? `<div class="grid2"><label class="f">Что с договором после возврата<select name="res"><option value="">Расторгнут</option><option value="partial_active" ${d.refund_resolution === 'partial_active' ? 'selected' : ''}>Частичный возврат, договор действует</option></select></label></div>` : ''}
          <label class="row sub" style="gap:6px"><input type="checkbox" name="nc" ${d.no_commission ? 'checked' : ''}> Без комиссии</label>
          <label class="f">Заметка<textarea name="note" rows="2">${esc(d.note)}</textarea></label>
          <datalist id="progL2">${PROGRAMS.map(p => `<option value="${p}">`).join('')}</datalist>
          <div class="row"><button class="btn p">Сохранить</button></div></form></details>
        <div class="panel"><b>Оплата по договору</b>
          <p style="margin:8px 0 4px">Сумма договора: <b>${money(d.amount)}</b>${amountCh ? ` <span class="sub">· изменена ${fd(amountCh.at.slice(0, 10))}, было ${money(+amountCh.old)}</span>` : ''}</p>
          <h4 style="margin:12px 0 0">График оплаты</h4>
          <table style="margin:6px 0">${d.plan_status.map(p => row([fd(p.due), money(p.amount), p.remaining ? `осталось ${money(p.remaining)}${p.overdue_days ? ` <span class="tag bad">просрочка ${days(p.overdue_days)}</span>` : ''}` : '<span class="tag ok">закрыт</span>', esc(p.note), del('plan', p.id)])).join('') || '<tr><td class="sub">Графика нет</td></tr>'}</table>
          ${d.unscheduled ? `<form id="dlSplit" class="row"><span>Долг без даты: <b>${money(d.unscheduled)}</b> — разбить на</span>
            <select name="parts" aria-label="Сколько платежей" style="width:130px"><option value="2">2 платежа</option><option value="3" selected>3 платежа</option></select>
            <label class="row sub" style="gap:6px">первый платёж<input type="date" name="first" required style="width:160px" value="${today()}"></label><button class="btn p">Разбить</button></form>
            <p class="sub" style="margin:4px 0 0">Следующие платежи — раз в месяц в тот же день, последний — остаток. Договор «Бакалавриат» по этой сделке составляет график сам.</p>` : ''}
          <details style="margin-top:8px"><summary class="sub">Добавить пункт графика вручную</summary>
          <form id="dlPlan" class="row" style="margin-top:8px"><input type="date" name="date" required style="width:160px"><input type="number" name="amount" min="1" step="1" placeholder="Сумма" required style="width:140px" value="${d.unscheduled || ''}"><input name="note" placeholder="Например: после приглашения" style="width:220px"><button class="btn">+ В график</button></form></details>
          <h4 style="margin:14px 0 0">Оплаты</h4>
          <table style="margin:6px 0">${d.payments.map(p => row([fd(p.date) || '<span class="tag warn">без даты</span>', money(p.amount), esc(methodName(p.method)) + (p.installment ? ' · рассрочка' : ''), esc(p.note), del('payment', p.id)])).join('') || '<tr><td class="sub">Оплат ещё не было</td></tr>'}</table>
          <form id="dlPay" class="row"><input type="date" name="date" value="${today()}" required style="width:160px"><input type="number" name="amount" min="1" step="1" placeholder="Сумма" required style="width:140px">
          <select name="method" style="width:140px">${PAY_METHODS.map(([k, v]) => `<option value="${k}">${v}</option>`).join('')}</select><input name="note" placeholder="Заметка" style="width:160px"><button class="btn">+ Оплата</button></form></div>
        <div class="panel"><div class="row"><b>Возвраты</b><button type="button" class="btn sm bad" id="dlRefBtn" style="margin-left:auto" aria-expanded="false" aria-controls="dlRefBox">Возврат</button></div>
          <table style="margin:8px 0">${d.refunds.map(r => row([fd(r.date) || '<span class="tag warn">без даты</span>', money(r.amount), esc(r.reason), del('refund', r.id)])).join('') || '<tr><td class="sub">Возвратов не было</td></tr>'}</table>
          <div id="dlRefBox" hidden><form id="dlRef" class="row"><input type="date" name="date" value="${today()}" required style="width:160px"><input type="number" name="amount" min="1" step="1" placeholder="Сумма" required style="width:140px"><input name="note" placeholder="Причина" style="width:200px">
          ${d.student_id && !d.student_archived ? '<label class="row sub" style="gap:4px"><input type="checkbox" name="arch" checked> убрать студента в архив</label>' : ''}<button class="btn bad">Записать возврат</button></form>
          <p class="sub" style="margin:6px 0 0">Возврат расторгает договор: сделка уходит в возвраты («Сделки» → «Показать: Возвраты»), долга больше нет. Если договор продолжается — после возврата выбери «Частичный возврат, договор действует».</p></div></div>
        <div class="row"><button class="btn" data-close>Закрыть</button><button type="button" class="btn bad" id="dlDel">Удалить сделку</button></div>`;
      $('#dlF', el).onsubmit = run(async e => {
        e.preventDefault(); const f = Object.fromEntries(new FormData(e.target));
        const body = { client: f.client, phone: f.phone, contract_no: f.contract_no, program: f.program, amount: +f.amount || 0, note: f.note, no_commission: !!f.nc };
        if (f.date) body.date = f.date;
        if ('res' in f) body.refund_resolution = f.res;
        if (e.target.dataset.fix) body.fix = true;
        await api('PATCH', '/api/deals/' + id, body); toast('Сохранено'); refresh();
      });
      if ($('#dlFix', el)) $('#dlFix', el).onclick = () => {
        if (!confirm('Исправить дату, № договора или программу? Что было и что стало, останется в карточке сделки.')) return;
        $$('[data-lock]', el).forEach(i => { i.readOnly = false; i.removeAttribute('title'); });
        $('#dlF', el).dataset.fix = '1';
        $('#dlLockNote', el).textContent = 'Исправление: поменяй нужное поле и нажми «Сохранить». Исправление запишется в «Изменения».';
        const first = $('[data-lock]', el); if (first) first.focus();
      };
      if ($('#dlSplit', el)) $('#dlSplit', el).onsubmit = run(async e => {
        e.preventDefault(); const f = Object.fromEntries(new FormData(e.target));
        await api('POST', `/api/deals/${id}/plan-split`, { parts: +f.parts, first: f.first });
        toast('График составлен'); refresh();
      });
      $('#dlRefBtn', el).onclick = e => {
        const box = $('#dlRefBox', el), open = box.hidden;
        box.hidden = !open; e.currentTarget.setAttribute('aria-expanded', String(open));
        if (open) $('#dlRef [name=amount]', el).focus();
      };
      $('#dlSellerSave', el).onclick = run(async () => {
        const v = +$('#dlSeller', el).value;
        if (!v) throw new Error('Выбери продажника');
        const r = await api('POST', `/api/deals/${id}/seller`, { staff_id: v });
        toast(r.same ? 'Продажник уже этот' : 'Продажник сохранён. ' + sellerEffect(r.effect, r.month)); refresh();
      });
      // «Удалить сделку» — внизу, рядом с «Закрыть» (Iliyar, 2026-12-18: «добавь функцию удалить»; раньше кнопка пряталась
      // в свёрнутых «Данных сделки»). Удаляют директор и администратор; что пропадёт вместе со сделкой — в вопросе.
      $('#dlDel', el).onclick = run(async () => {
        const what = `«${d.client || 'без имени'}»${d.contract_no ? ' №' + d.contract_no : ''}`;
        const paidWarn = d.paid ? `\n\nВ сделке оплаты на ${money(d.paid)} — они удалятся вместе со сделкой и пропадут из «Продаж», «Отчётов» и бонуса продажника.` : '';
        if (!confirm(`Удалить сделку ${what} вместе с оплатами, возвратами и графиком? Вернуть будет нельзя.${paidWarn}${d.student_id ? '\n\nКарточка студента останется.' : ''}`)) return;
        await api('DELETE', '/api/deals/' + id); close(); toast('Сделка удалена'); after && after();
      });
      // договор и квитанция по сделке — в разделе «Договоры» слева: там сделка выбирается поиском (contracts.js), из карточки убраны.
      // «Студент в отделе» (связать / отвязать вручную) убран по просьбе Iliyar, 2026-12-18: новая сделка сама заводит студента
      const add = (form, kind) => $(form, el).onsubmit = run(async e => {
        e.preventDefault(); const f = Object.fromEntries(new FormData(e.target));
        await api('POST', `/api/deals/${id}/items`, { kind, date: f.date, amount: +f.amount, method: f.method || '', installment: f.method === 'installment', note: f.note || '', archive_student: !!f.arch });
        toast('Записано'); refresh();
      });
      add('#dlPay', 'payment'); add('#dlPlan', 'plan'); add('#dlRef', 'refund');
      $$('[data-delit]', el).forEach(b => b.onclick = run(async () => {
        if (!confirm('Удалить эту запись?')) return;
        await api('DELETE', `/api/deals/${id}/items/${b.dataset.delit}`); toast('Удалено'); refresh();
      }));
    });
    draw();
  });
}

function importDealsDialog() {
  let file = null;
  modal(`<h2>Перенос сделок из Бугмашины</h2>
    <p>Нужна выгрузка таблицы <b>app_state</b> из Supabase: Table Editor → app_state → Export → CSV (или JSON). В ней все сделки, оплаты, возвраты и графики.</p>
    <p class="sub">Сначала программа покажет, что будет перенесено, и ничего не запишет. Повторный перенос не создаёт дублей и не трогает сделки, которые уже изменили здесь. Файл никуда не сохраняется. Саму Бугмашину перенос не меняет.</p>
    <div class="row"><label class="btn p upl">Выбрать файл<input type="file" id="bmFile" accept=".csv,.json"></label><span class="sub" id="bmName"></span></div>
    <div id="bmRes" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.width = 'min(900px,95vw)'; el.style.maxWidth = '900px';
    const send = async commit => {
      const fd = new FormData(); fd.append('file', file); if (commit) fd.append('commit', '1');
      const r = await fetch('/api/deals/import', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fd, credentials: 'same-origin' });
      const d = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(d.error || 'Не получилось прочитать файл');
      return d;
    };
    $('#bmFile', el).onchange = run(async e => {
      file = e.target.files[0]; e.target.value = ''; if (!file) return;
      $('#bmName', el).textContent = file.name + ' · читаю…';
      const d = await send(false).finally(() => { $('#bmName', el).textContent = file.name; });
      $('#bmRes', el).innerHTML = `<div class="tiles"><div class="tile"><span class="sub">Сделок в файле</span><b>${d.total}</b></div><div class="tile ok"><span class="sub">Новых</span><b>${d.new}</b></div>
        <div class="tile"><span class="sub">Обновятся</span><b>${d.update}</b></div>${d.kept ? `<div class="tile warn"><span class="sub">Изменены здесь — не трогаем</span><b>${d.kept}</b></div>` : ''}
        <div class="tile"><span class="sub">Свяжутся со студентом по ФИО</span><b>${d.link}</b></div></div>
        <p>Оплат: <b>${d.payments}</b> · возвратов: <b>${d.refunds}</b> · в архив 4+6/6+6: <b>${d.archived}</b> · расторгнуто возвратом: <b>${d.terminated}</b></p>
        ${d.problems.length ? `<div class="banner warn">${d.problems.map(esc).join('<br>')}</div>` : ''}
        <div class="tablewrap"><table><tr><th>Клиент</th><th>Дата</th><th>Программа</th><th class="n">Сумма</th><th class="n">Оплачено</th><th class="n">Долг</th><th>Статус</th></tr>
        ${d.sample.map(x => `<tr><td>${esc(x.client || '—')}</td><td>${fd(x.date)}</td><td>${esc(x.program)}</td><td class="n">${money(x.amount)}</td><td class="n">${money(x.paid)}</td><td class="n">${money(x.left)}</td><td>${payTag(x.status)}</td></tr>`).join('')}</table></div>
        <p class="sub">Показаны последние ${d.sample.length} сделок. Сверь цифры с Бугмашиной.</p>
        <button class="btn p" id="bmGo" ${d.new + d.update ? '' : 'disabled'}>Перенести</button>`;
      $('#bmGo', el).onclick = run(async () => {
        $('#bmGo', el).disabled = true;
        const res = await send(true).catch(err => { $('#bmGo', el).disabled = false; throw err; });
        close(); toast(`Перенесено: новых ${res.new}, обновлено ${res.update}${res.kept ? `, не тронуто ${res.kept}` : ''}`);
        S.sales = null; if (S.view === 'sales') viewSales();
      });
    });
  });
}

// ---------- Расходы (перенос из Бугмашины): затраты компании по категориям, только директор ----------
const MONTHS_RU = ['Январь', 'Февраль', 'Март', 'Апрель', 'Май', 'Июнь', 'Июль', 'Август', 'Сентябрь', 'Октябрь', 'Ноябрь', 'Декабрь'];
const monthLabel = ym => { const [y, m] = (ym || '').split('-'); return MONTHS_RU[+m - 1] ? `${T(MONTHS_RU[+m - 1])} ${y}` : ym || ''; };
const shiftMonth = (ym, n) => { const [y, m] = ym.split('-').map(Number); const d = new Date(y, m - 1 + n, 1); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}`; };
const EXP_TABS = [['month', 'За месяц'], ['all', 'За всё время'], ['range', 'Свой период']];

// ---------- Бухгалтерия (finance.go): отчёт за месяц, за год, расходы, счета ----------
const FIN_TABS = [['month', 'Отчёт за месяц'], ['year', 'За год'], ['list', 'Расходы'], ['acc', 'Счета']];
const FIN_ACCS = [['cash', 'Касса'], ['kaspi', 'Kaspi'], ['bank', 'Банк']];
const MONTHS_SHORT = ['Янв', 'Фев', 'Мар', 'Апр', 'Май', 'Июн', 'Июл', 'Авг', 'Сен', 'Окт', 'Ноя', 'Дек'];
const finAccLabel = k => (FIN_ACCS.find(([x]) => x === k) || [, 'Не указано'])[1];
const finAccOpts = (cur, none = true) => (none ? `<option value="" ${!cur ? 'selected' : ''}>не указано</option>` : '') + FIN_ACCS.map(([k, t]) => `<option value="${k}" ${k === cur ? 'selected' : ''}>${t}</option>`).join('');
const finF = () => S.fin || (S.fin = { tab: 'month', month: thisMonth(), year: thisMonth().slice(0, 4) });
const finHead = (extra = '') => `<div class="bar"><div><h1>Бухгалтерия</h1></div><div class="row">${extra}</div></div>
  <div class="tabs" style="margin-bottom:12px;padding:0">${FIN_TABS.map(([k, t]) => `<button data-fint="${k}" class="${finF().tab === k ? 'on' : ''}">${t}</button>`).join('')}</div>`;
function finBindHead() { $$('[data-fint]').forEach(b => b.onclick = () => { finF().tab = b.dataset.fint; viewExpenses(); }); }
const finTile = (cls, name, v, sub = '') => `<div class="tile ${cls}"><span class="sub">${name}</span><b>${money(v)}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
const finCmp = (a, b, m) => b ? `${a >= b ? '+' : ''}${Math.round((a - b) * 100 / Math.abs(b))}% к ${monthLabel(shiftMonth(m, -1))}` : '';
const finPct = p => String(p).replace('.', ',');

async function viewFinMonth() {
  const F = finF();
  const d = await api('GET', '/api/finance/month?month=' + F.month), r = d.report, p = d.prev, ty = d.tax_year, pct = finPct(r.tax_pct);
  const accs = [...FIN_ACCS, ['', 'Не указано']].filter(([k]) => r.income_by_acc[k]).map(([k, t]) => `<span>${t}</span> ${money(r.income_by_acc[k])}`).join(' · ');
  $('#main').innerHTML = finHead(`<a class="btn" href="/api/finance/excel?month=${F.month}" download>Скачать в Excel</a>`) + `
    <div class="row" style="margin-bottom:10px"><button class="btn" id="fmPrev" aria-label="Прошлый месяц" style="font-size:18px;line-height:1;padding:5px 13px">‹</button><input type="month" id="fmMonth" value="${F.month}" style="width:170px"><button class="btn" id="fmNext" aria-label="Следующий месяц" style="font-size:18px;line-height:1;padding:5px 13px">›</button></div>
    <div class="tiles">${finTile('ok', 'Пришло от клиентов', r.income, finCmp(r.income, p.income, F.month))}${finTile('', 'Расходы', r.expenses, finCmp(r.expenses, p.expenses, F.month))}${finTile('warn', `Налог ${pct}%`, r.tax_accrued, 'от прихода минус возвраты')}${finTile(r.profit >= 0 ? 'ok' : 'bad', r.profit >= 0 ? 'Прибыль' : 'Убыток', r.profit, 'после налога')}</div>
    ${r.skipped.length ? `<div class="banner"><b>${r.skipped.map(esc).join(', ')}</b> — за этот месяц уже записаны в расходах вручную, поэтому программа не добавила их сама: так ничего не посчитано дважды.</div>` : ''}
    <div class="fin2"><div class="panel"><h3>Отчёт за ${esc(monthLabel(F.month))}</h3>
      <table class="fintbl"><tr class="fsum"><td>Пришло от клиентов</td><td class="n">${money(r.income)}</td></tr>
        ${accs ? `<tr><td class="sub" colspan="2">${accs}</td></tr>` : ''}
        <tr class="fhead"><td colspan="2">Расходы</td></tr>
        ${r.lines.map(l => `<tr><td>${esc(l.name)}${l.auto ? ' <span class="tag" title="Программа добавила сама: из «Зарплаты», «Аванса», «Зарплаты продаж» и возвратов в «Продажах»">сама</span>' : ''}</td><td class="n">${money(l.amount)}</td></tr>`).join('') || '<tr><td class="sub" colspan="2">Расходов нет</td></tr>'}
        <tr class="fsum"><td>Расходы всего</td><td class="n">${money(r.expenses)}</td></tr>
        <tr><td>Прибыль до налога</td><td class="n">${money(r.profit_before)}</td></tr>
        <tr><td>Налог ${pct}% <span class="sub"><span>от суммы</span> ${money(r.tax_base)}</span></td><td class="n">${money(-r.tax_accrued)}</td></tr>
        <tr class="fsum"><td>${r.profit >= 0 ? 'Прибыль' : 'Убыток'} после налога</td><td class="n ${r.profit >= 0 ? 'okc' : 'badc'}">${money(r.profit)}</td></tr></table>
      <p class="sub">«Сама» — программа добавила сама из других разделов. Если зарплату, бонусы или возвраты за месяц записать в расходы вручную, программа их сама добавлять не будет.</p></div>
    <div><div class="panel"><h3>Налог с начала года</h3>
        <div class="finkv"><span>Начислено</span><b>${money(ty.accrued)}</b><span>Уплачено</span><b>${money(ty.paid)}</b><span>${ty.left >= 0 ? 'Осталось заплатить' : 'Переплата'}</span><b class="${ty.left > 0 ? 'warnc' : 'okc'}">${money(Math.abs(ty.left))}</b></div>
        <p class="sub">Когда платите налог, запишите расход с категорией «Налог 4%»: программа зачтёт его здесь и не посчитает расходом второй раз.</p></div>
      <div class="panel"><h3>По отделам</h3>
        <table class="fintbl"><tr><th>Отдел</th><th class="n">Пришло</th><th class="n">Расходы</th><th class="n">Итог</th></tr>
        ${r.depts.map(x => `<tr><td>${esc(x.name)}</td><td class="n">${x.income ? money(x.income) : '—'}</td><td class="n">${money(x.expense)}</td><td class="n ${x.result >= 0 ? 'okc' : 'badc'}">${money(x.result)}</td></tr>`).join('') || '<tr><td colspan="4" class="sub">Пусто</td></tr>'}</table>
        <p class="sub">Отдел расхода — как записан в расходе; зарплата и авансы — по должности сотрудника.</p></div></div></div>`;
  finBindHead();
  const go = m => { F.month = m; viewExpenses(); };
  $('#fmPrev').onclick = () => go(shiftMonth(F.month, -1));
  $('#fmNext').onclick = () => go(shiftMonth(F.month, 1));
  $('#fmMonth').onchange = e => e.target.value && go(e.target.value);
}

async function viewFinYear() {
  const F = finF();
  const d = await api('GET', '/api/finance/year?year=' + F.year), ms = d.months;
  const names = [...new Set(ms.flatMap(m => m.lines.map(l => l.name)))].sort((a, b) => a.localeCompare(b, 'ru'));
  const row = (title, get, cls = '', col = false) => {
    const vals = ms.map(get), t = vals.reduce((a, v) => a + v, 0);
    return `<tr class="${cls}"><td>${title}</td>${vals.map(v => `<td class="n ${col ? (v >= 0 ? 'okc' : 'badc') : ''}">${v ? money(v) : '—'}</td>`).join('')}<td class="n"><b>${money(t)}</b></td></tr>`;
  };
  const xl = F.year === thisMonth().slice(0, 4) ? thisMonth() : F.year + '-12';
  $('#main').innerHTML = finHead(`<a class="btn" href="/api/finance/excel?month=${xl}&year=${F.year}" download>Скачать в Excel</a>`) + `
    <div class="row" style="margin-bottom:10px"><button class="btn" id="fyPrev" aria-label="Прошлый год" style="font-size:18px;line-height:1;padding:5px 13px">‹</button><b style="font-size:18px">${esc(F.year)}</b><button class="btn" id="fyNext" aria-label="Следующий год" style="font-size:18px;line-height:1;padding:5px 13px">›</button></div>
    <div class="tiles">${finTile('ok', 'Пришло за год', ms.reduce((a, m) => a + m.income, 0))}${finTile('', 'Расходы за год', ms.reduce((a, m) => a + m.expenses, 0))}${finTile('warn', 'Налог за год', ms.reduce((a, m) => a + m.tax_accrued, 0))}${(p => finTile(p >= 0 ? 'ok' : 'bad', p >= 0 ? 'Прибыль за год' : 'Убыток за год', p, 'после налога'))(ms.reduce((a, m) => a + m.profit, 0))}</div>
    <div class="tablewrap"><table class="fintbl finyear"><tr><th></th>${ms.map((m, i) => `<th class="n"><a href="#" data-fmon="${m.month}">${MONTHS_SHORT[i]}</a></th>`).join('')}<th class="n">Итого</th></tr>
      ${row('Пришло от клиентов', m => m.income, 'fsum')}
      <tr class="fhead"><td colspan="14">Расходы</td></tr>
      ${names.map(n => row(esc(n), m => m.lines.filter(l => l.name === n).reduce((a, l) => a + l.amount, 0))).join('')}
      ${row('Расходы всего', m => m.expenses, 'fsum')}
      ${row('Прибыль до налога', m => m.profit_before)}
      ${row('Налог', m => m.tax_accrued)}
      ${row('Прибыль после налога', m => m.profit, 'fsum', true)}
      ${row('Налог уплачен', m => m.tax_paid)}</table></div>
    <p class="sub">Нажми на месяц, чтобы открыть его отчёт.</p>`;
  finBindHead();
  const go = y => { F.year = String(y); viewExpenses(); };
  $('#fyPrev').onclick = () => go(+F.year - 1);
  $('#fyNext').onclick = () => go(+F.year + 1);
  $$('[data-fmon]').forEach(a => a.onclick = e => { e.preventDefault(); F.month = a.dataset.fmon; F.tab = 'month'; viewExpenses(); });
}

async function viewFinAcc() {
  const d = await api('GET', '/api/finance/accounts'), none = d.accounts.find(a => !a.key) || { in: 0, out: 0 }, s = d.settings;
  $('#main').innerHTML = finHead(`<button class="btn" id="faOpen">Остаток на начало</button><button class="btn p" id="faMove">Перевод между счетами</button>`) + `
    <div class="tiles">${d.accounts.filter(a => a.key).map(a => `<div class="tile ${a.balance < 0 ? 'bad' : ''}"><span class="sub">${esc(a.name)}</span><b>${money(a.balance)}</b><span class="sub">${a.open_date ? `<span>остаток на</span> ${fd(a.open_date)}: ${money(a.open)}` : 'остаток на начало не записан'}</span></div>`).join('')}</div>
    ${none.in || none.out ? `<div class="banner warn"><b>Не указано, на какой счёт:</b> <span>пришло</span> ${money(none.in)} · <span>ушло</span> ${money(none.out)}. <span>Укажите «Откуда заплатили» в расходах и способ оплаты в сделках, а ниже — откуда обычно платите зарплату, бонусы и возвраты.</span></div>` : ''}
    <div class="fin2"><div class="panel"><h3>Как считаются остатки</h3>
        <p class="sub">Остаток = остаток на начало + всё, что пришло на счёт, − всё, что ушло, начиная с даты остатка. Оплаты клиентов идут на счёт по способу оплаты в сделке: Kaspi — на Kaspi, наличные — в кассу, карта и банк — в банк. Расходы — по полю «Откуда заплатили». Аванс — как его выдали: наличными или на Kaspi.</p>
        <form id="faSet"><div class="grid2">
          <label class="f">Зарплату обычно платим из<select name="fin_acc_salary">${finAccOpts(s.fin_acc_salary)}</select></label>
          <label class="f">Бонусы продажников — из<select name="fin_acc_bonus">${finAccOpts(s.fin_acc_bonus)}</select></label>
          <label class="f">Возвраты клиентам — из<select name="fin_acc_refund">${finAccOpts(s.fin_acc_refund)}</select></label>
          <label class="f">Налог, % от прихода<input name="fin_tax_pct" value="${esc(s.fin_tax_pct)}" inputmode="decimal" maxlength="5"></label></div>
          <div class="row" style="margin-top:10px"><button class="btn p">Сохранить</button></div></form></div>
      <div class="panel"><h3>Остатки и переводы</h3>
        <table class="fintbl"><tr><th>Дата</th><th>Что</th><th class="n">Сумма</th><th></th></tr>
        ${d.moves.map(m => `<tr><td>${fd(m.date)}</td><td>${m.kind === 'open' ? `<span>Остаток на начало:</span> ${esc(finAccLabel(m.to))}` : `${esc(finAccLabel(m.from))} → ${esc(finAccLabel(m.to))}`}${m.note ? `<br><span class="sub">${esc(m.note)}</span>` : ''}</td><td class="n">${money(m.amount)}</td><td class="n"><button class="btn sm" data-mvdel="${m.id}" aria-label="Удалить" title="Удалить">✕</button></td></tr>`).join('') || '<tr><td colspan="4" class="sub">Пока пусто. Запишите остаток на начало по каждому счёту: сколько денег было в кассе, на Kaspi и в банке в какой-то день.</td></tr>'}</table></div></div>`;
  finBindHead();
  $('#faSet').onsubmit = run(async e => {
    e.preventDefault(); const f = new FormData(e.target);
    await api('POST', '/api/settings', Object.fromEntries(['fin_acc_salary', 'fin_acc_bonus', 'fin_acc_refund', 'fin_tax_pct'].map(k => [k, String(f.get(k) || '').trim()])));
    toast('Сохранено'); viewExpenses();
  });
  const moveDialog = kind => modal(`<h2>${kind === 'open' ? 'Остаток на начало' : 'Перевод между счетами'}</h2>
    ${kind === 'open' ? '<p class="sub">Сколько денег было на счёте в этот день. Всё, что раньше этой даты, программа для этого счёта не считает.</p>' : '<p class="sub">Например, сдали наличные из кассы в банк или перевели с Kaspi на счёт в банке.</p>'}
    <form id="mvF" style="display:grid;gap:10px;grid-template-columns:1fr 1fr">
      ${kind === 'open' ? `<label class="f">Счёт<select name="to">${finAccOpts('', false)}</select></label>` : `<label class="f">Откуда<select name="from">${finAccOpts('cash', false)}</select></label><label class="f">Куда<select name="to">${finAccOpts('bank', false)}</select></label>`}
      <label class="f">Дата<input type="date" name="date" value="${today()}" required></label>
      <label class="f">Сумма, ₸<input type="number" name="amount" ${kind === 'open' ? '' : 'min="1"'} step="1" required></label>
      <label class="f" style="grid-column:1/-1">Заметка<input name="note" maxlength="300"></label>
      <div class="row" style="grid-column:1/-1"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#mvF', el).onsubmit = run(async e => {
      e.preventDefault(); const f = Object.fromEntries(new FormData(e.target));
      await api('POST', '/api/finance/moves', { kind, date: f.date, from: f.from || '', to: f.to, amount: Math.round(+f.amount), note: f.note || '' });
      close(); toast('Сохранено'); viewExpenses();
    });
  });
  $('#faOpen').onclick = () => moveDialog('open');
  $('#faMove').onclick = () => moveDialog('move');
  $$('[data-mvdel]').forEach(b => b.onclick = run(async () => {
    if (!confirm('Удалить эту запись?')) return;
    await api('DELETE', '/api/finance/moves/' + b.dataset.mvdel); toast('Удалено'); viewExpenses();
  }));
}

async function viewExpenses() {
  const FT = finF();
  if (FT.tab === 'month') return viewFinMonth();
  if (FT.tab === 'year') return viewFinYear();
  if (FT.tab === 'acc') return viewFinAcc();
  const F = S.exp || (S.exp = { mode: 'month', month: thisMonth(), from: '', to: '', q: '', group: '', dept: '', min: '', max: '', nodate: '' });
  const qs = new URLSearchParams(Object.entries(F).filter(([, v]) => v !== ''));
  const d = await api('GET', '/api/expenses?' + qs);
  const tile = (cls, name, v, sub = '', attr = '') => `<div class="tile ${cls}" ${attr}><span class="sub">${name}</span><b>${v}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
  const period = F.nodate ? 'без даты' : F.mode === 'month' ? monthLabel(F.month) : F.mode === 'all' ? 'за всё время' : `${fd(F.from) || '…'} — ${fd(F.to) || '…'}`;
  let cmp = '';
  if (d.prev_total != null && d.prev_total > 0) { const p = Math.round((d.total - d.prev_total) * 100 / d.prev_total); cmp = `${p > 0 ? '+' : ''}${p}% к ${monthLabel(shiftMonth(F.month, -1))}`; }
  const cash = d.cash ? d.cash.received - d.cash.refunded : null;
  const tiles = tile('', `Потратили · ${esc(period)}`, money(d.total), cmp || `${d.count} записей`)
    + (cash != null ? tile('ok', 'Пришло от клиентов', money(cash), 'минус возвраты') + tile(cash - d.total >= 0 ? 'ok' : 'bad', cash - d.total >= 0 ? 'Осталось' : 'Потратили больше, чем пришло', money(cash - d.total), 'пришло − потратили') : '');
  const moreOn = !!(F.dept || F.min || F.max || F.acc);
  const groups = d.by_group.map(g => `<div class="exg" data-grp="${esc(g.group)}" title="Показать только «${esc(g.group)}»"><span>${esc(g.group)}</span><span class="exbar"><i style="width:${Math.max(g.pct, 1)}%"></i></span><b>${money(g.sum)}</b><span class="sub">${g.pct}%</span></div>`).join('');
  const opt = (v, cur, label = v) => `<option value="${esc(v)}" ${v === cur ? 'selected' : ''}>${esc(label)}</option>`;
  $('#main').innerHTML = `${finHead(`<a class="btn" href="/api/expenses?${qs}&csv=1" download>Скачать для Excel</a><button class="btn p" id="exAdd">+ Расход</button>`)}
    <div class="tabs" style="margin-bottom:12px;padding:0">${EXP_TABS.map(([k, t]) => `<button data-em="${k}" class="${F.mode === k && !F.nodate ? 'on' : ''}">${t}</button>`).join('')}</div>
    ${F.mode === 'month' && !F.nodate ? `<div class="row" style="margin-bottom:10px"><button class="btn" id="exPrev" aria-label="Прошлый месяц" style="font-size:18px;line-height:1;padding:5px 13px">‹</button><input type="month" id="exMonth" value="${esc(F.month)}" style="width:170px"><button class="btn" id="exNext" style="font-size:18px;line-height:1;padding:5px 13px" aria-label="Следующий месяц">›</button></div>` : ''}
    ${F.mode === 'range' && !F.nodate ? `<div class="row" style="margin-bottom:10px"><label class="row sub" style="gap:4px">с <input type="date" id="exFrom" value="${esc(F.from)}"></label><label class="row sub" style="gap:4px">по <input type="date" id="exTo" value="${esc(F.to)}"></label></div>` : ''}
    ${F.nodate ? `<div class="banner warn">Показаны расходы без даты: открой каждый и поставь дату. <a href="#" id="exAll">Вернуться</a></div>` : ''}
    ${d.undated && !F.nodate ? `<div class="banner bad">Расходов без даты: ${d.undated}. Они не попадают ни в один месяц. <a href="#" id="exNoDate">Показать и поставить дату</a></div>` : ''}
    <div class="tiles">${tiles}</div>
    ${d.other_warn ? '<div class="banner warn">Больше 5% расходов попало в «Прочее». Открой их и укажи понятную категорию: так итоги по группам будут точнее.</div>' : ''}
    ${groups ? `<div class="panel exgroups"><h2 style="margin-top:0">Куда ушли деньги${F.group ? ` <button class="btn sm" id="exGrpAll">показать все группы</button>` : ''}</h2>${groups}</div>` : ''}
    ${d.months.length ? `<h3 style="margin:6px 0 8px">По месяцам</h3><div class="exmonths">${d.months.slice(0, 18).map(m => `<button class="btn sm ${m.period === F.month && F.mode === 'month' ? 'p' : ''}" data-mon="${m.period}">${monthLabel(m.period)} <span class="sub">${money(m.total)}</span></button>`).join('')}</div>` : ''}
    <h3 style="margin:16px 0 8px">Все расходы${F.group ? ` · ${esc(F.group)}` : ''}</h3>
    <form id="exF" class="slf">
      <div class="row"><input type="search" name="q" value="${esc(F.q)}" placeholder="Найти: что куплено, кому заплатили" class="slq">
      <select name="group" aria-label="Группа"><option value="">Все группы</option>${d.groups.map(g => opt(g, F.group)).join('')}</select>
      <button type="button" class="btn ${moreOn ? 'on' : ''}" id="exMore">Ещё фильтры${moreOn ? ' •' : ''}</button>
      ${F.q || F.group || moreOn ? '<button type="button" class="btn" id="exReset">Сбросить</button>' : ''}</div>
      <div class="row slmore" id="exMoreBox" ${moreOn ? '' : 'hidden'}>
        <label class="f">Отдел<select name="dept"><option value="">Все отделы</option>${opt('-', F.dept, 'Без отдела')}${d.departments.map(x => opt(x, F.dept)).join('')}</select></label>
        <label class="f">Откуда заплатили<select name="acc"><option value="">Все счета</option>${opt('-', F.acc || '', 'Не указано')}${FIN_ACCS.map(([k, t]) => opt(k, F.acc || '', t)).join('')}</select></label>
        <label class="f">Сумма от<input type="number" name="min" value="${esc(F.min)}" min="0" step="1"></label>
        <label class="f">Сумма до<input type="number" name="max" value="${esc(F.max)}" min="0" step="1"></label>
        <button class="btn">Показать</button></div></form>
    <div class="tablewrap"><table><tr><th>Дата</th><th>На что</th><th>Что куплено</th><th>Кому заплатили</th><th>Отдел</th><th>Откуда</th><th class="n">Сумма</th><th>Заметка</th></tr>
    ${d.rows.map(e => `<tr data-exp="${e.id}" style="cursor:pointer"><td>${e.date ? fd(e.date) : '<span class="tag bad">нет даты</span>'}</td>
      <td><b>${esc(e.category)}</b>${e.group !== e.category ? `<br><span class="sub">${esc(e.group)}</span>` : ''}</td><td>${esc(e.item || '')}</td><td>${esc(e.vendor || '')}</td>
      <td>${e.department ? esc(e.department) : '<span class="sub">без отдела</span>'}</td><td>${e.account ? esc(finAccLabel(e.account)) : '<span class="sub">—</span>'}</td><td class="n"><b>${money(e.amount)}</b></td><td class="sub">${(e.receipts || []).length ? '<span class="tag ok" title="Чек прикреплён">чек</span> ' : ''}${esc(e.note || '')}</td></tr>`).join('')
      || `<tr><td colspan="8" class="sub">${d.months.length ? `Расходов ${F.mode === 'month' ? 'за ' + esc(monthLabel(F.month)) : ''} нет. Измени фильтр или нажми «+ Расход».` : 'Расходов пока нет. Нажми «+ Расход» или «Перенести из Бугмашины».'}</td></tr>`}
    ${d.rows.length ? `<tr><td colspan="6"><b>Итого по фильтру</b></td><td class="n"><b>${money(d.total)}</b></td><td></td></tr>` : ''}</table></div>`;
  const go = ch => { Object.assign(F, ch); viewExpenses(); };
  $$('[data-em]').forEach(b => b.onclick = () => go({ mode: b.dataset.em, nodate: '' }));
  $$('[data-mon]').forEach(b => b.onclick = () => go({ mode: 'month', month: b.dataset.mon, nodate: '' }));
  $$('[data-grp]').forEach(b => b.onclick = () => go({ group: F.group === b.dataset.grp ? '' : b.dataset.grp }));
  if ($('#exPrev')) { $('#exPrev').onclick = () => go({ month: shiftMonth(F.month, -1) }); $('#exNext').onclick = () => go({ month: shiftMonth(F.month, 1) }); $('#exMonth').onchange = e => e.target.value && go({ month: e.target.value }); }
  if ($('#exFrom')) { $('#exFrom').onchange = e => go({ from: e.target.value }); $('#exTo').onchange = e => go({ to: e.target.value }); }
  if ($('#exNoDate')) $('#exNoDate').onclick = e => { e.preventDefault(); go({ nodate: '1' }); };
  if ($('#exAll')) $('#exAll').onclick = e => { e.preventDefault(); go({ nodate: '' }); };
  const exApply = () => { const f = new FormData($('#exF')); go(Object.fromEntries(['q', 'group', 'dept', 'acc', 'min', 'max'].map(k => [k, (f.get(k) || '').trim()]))); };
  $('#exF').onsubmit = e => { e.preventDefault(); exApply(); };
  $$('#exF select').forEach(s => s.onchange = exApply);
  let exT; $('#exF [name=q]').oninput = () => { clearTimeout(exT); exT = setTimeout(exApply, 600); };
  if (F.q && document.activeElement === document.body) { const q = $('#exF [name=q]'); q.focus(); q.setSelectionRange(q.value.length, q.value.length); }
  $('#exMore').onclick = () => { const b = $('#exMoreBox'); b.hidden = !b.hidden; };
  if ($('#exGrpAll')) $('#exGrpAll').onclick = () => go({ group: '' });
  if ($('#exReset')) $('#exReset').onclick = () => go({ q: '', group: '', dept: '', acc: '', min: '', max: '', nodate: '' });
  finBindHead();
  $('#exAdd').onclick = () => expenseDialog(null, d);
  if ($('#exImp')) $('#exImp').onclick = () => importExpensesDialog();
  $$('[data-exp]').forEach(r => r.onclick = () => expenseDialog(d.rows.find(x => x.id === +r.dataset.exp), d));
}

function expenseDialog(e, d) {
  const v = e || { date: today(), category: '', item: '', amount: '', vendor: '', department: '', note: '', receipts: [] };
  const cats = [...new Set([...d.groups, ...d.categories, 'Налог 4%'])];
  const have = v.receipts || [], files = []; // чеки уже есть / загружаются сейчас
  modal(`<h2>${e ? 'Изменить расход' : 'Новый расход'}</h2><form id="exD" style="display:grid;gap:10px;grid-template-columns:1fr 1fr">
    <label class="f">Дата *<input type="date" name="date" value="${esc(v.date)}" required></label>
    <label class="f">Сумма, ₸ *<input type="number" name="amount" value="${esc(v.amount)}" min="1" step="1" required></label>
    <label class="f" style="grid-column:1/-1">Категория *<input type="text" name="category" value="${esc(v.category)}" list="exCats" placeholder="Аренда, Маркетинг, Общежитие…" required maxlength="100"></label>
    <datalist id="exCats">${cats.map(c => `<option value="${esc(c)}">`).join('')}</datalist>
    <label class="f" style="grid-column:1/-1">Что куплено<input type="text" name="item" value="${esc(v.item)}" maxlength="300"></label>
    <label class="f">Получатель<input type="text" name="vendor" value="${esc(v.vendor)}" maxlength="200"></label>
    <label class="f">Отдел<input type="text" name="department" value="${esc(v.department)}" list="exDeps" placeholder="пусто — общий расход" maxlength="100"></label>
    <datalist id="exDeps">${d.departments.map(c => `<option value="${esc(c)}">`).join('')}</datalist>
    <label class="f">Откуда заплатили<select name="account">${finAccOpts(v.account || '')}</select></label>
    <label class="f" style="grid-column:1/-1">Примечание<textarea name="note" rows="2" maxlength="1000">${esc(v.note)}</textarea></label>
    <div class="f" style="grid-column:1/-1"><span>Чек${e ? '' : ' *'} <span class="sub">(фото или PDF)</span></span>
      <div class="row" style="margin-top:4px"><label class="btn sm upl">${ic('clip')} ${have.length ? 'Добавить ещё чек' : 'Прикрепить чек'}<input type="file" id="exFile" multiple accept=".pdf,.jpg,.jpeg,.png,.webp"></label><span id="exChips" class="fe-chips"></span></div>
      ${have.length ? `<div style="margin-top:6px">${tkFiles(have)}</div>` : e ? '<p class="sub" style="margin:4px 0 0">У этого расхода нет чека (перенесён из Бугмашины или добавлен до версии 1.9.0).</p>' : ''}</div>
    <p class="sub" style="grid-column:1/-1">Поля со звёздочкой обязательны: без чека новый расход не сохраняется. Группа для итогов («Аренда», «Маркетинг»…) определяется по категории сама.</p>
    <div class="row" style="grid-column:1/-1"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button>${e ? '<button type="button" class="btn bad" id="exDel" style="margin-left:auto">Удалить</button>' : ''}</div></form>`, (el, close) => {
    el.style.width = 'min(640px,95vw)';
    tkBindFiles(el);
    const chips = () => {
      const c = $('#exChips', el); if (!c) return;
      c.innerHTML = files.map((x, i) => `<span class="fe-chip">${ic('clip')} ${esc(x.name)}${x.id ? '' : ` · ${x.p}%`}<button type="button" data-fx="${i}" title="Убрать">✕</button></span>`).join('');
      $$('[data-fx]', c).forEach(b => b.onclick = () => { files.splice(+b.dataset.fx, 1); chips(); });
    };
    $('#exFile', el).onchange = ev => { feAddFiles([...ev.target.files], chips, files); ev.target.value = ''; };
    $('#exD', el).onsubmit = run(async ev => {
      ev.preventDefault(); const f = new FormData(ev.target);
      if (files.some(x => !x.id)) throw new Error('Подожди, чек ещё загружается');
      if (!e && !files.length) throw new Error('Прикрепи чек: фото или PDF. Без чека расход не сохраняется');
      const body = Object.fromEntries(['date', 'category', 'item', 'vendor', 'department', 'note', 'account'].map(k => [k, (f.get(k) || '').trim()]));
      body.amount = Math.round(+f.get('amount'));
      body.files = files.map(x => x.id);
      await api(e ? 'PATCH' : 'POST', e ? `/api/expenses/${e.id}` : '/api/expenses', body);
      close(); toast(e ? 'Расход изменён' : 'Расход добавлен'); viewExpenses();
    });
    if (e) $('#exDel', el).onclick = run(async () => {
      if (!confirm(`Удалить расход «${e.category}» на ${money(e.amount)}? Чек удалится вместе с ним.`)) return;
      await api('DELETE', `/api/expenses/${e.id}`); close(); toast('Расход удалён'); viewExpenses();
    });
  });
}

function importExpensesDialog() {
  let file = null;
  modal(`<h2>Перенос расходов из Бугмашины</h2>
    <p>Нужна та же выгрузка таблицы <b>app_state</b>, что и для сделок (Supabase: Table Editor → app_state → Export → CSV или JSON).</p>
    <p class="sub">Сначала программа покажет, что будет перенесено, и ничего не запишет. Повторный перенос не создаёт дублей и не трогает расходы, которые уже изменили здесь. Саму Бугмашину перенос не меняет.</p>
    <div class="row"><label class="btn p upl">Выбрать файл<input type="file" id="bmFile" accept=".csv,.json"></label><span class="sub" id="bmName"></span></div>
    <div id="bmRes" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    const send = async commit => {
      const fdata = new FormData(); fdata.append('file', file); if (commit) fdata.append('commit', '1');
      const r = await fetch('/api/expenses/import', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fdata, credentials: 'same-origin' });
      const res = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(res.error || 'Не получилось прочитать файл');
      return res;
    };
    $('#bmFile', el).onchange = run(async ev => {
      file = ev.target.files[0]; ev.target.value = ''; if (!file) return;
      $('#bmName', el).textContent = file.name + ' · читаю…';
      const r = await send(false).finally(() => { $('#bmName', el).textContent = file.name; });
      $('#bmRes', el).innerHTML = `<div class="tiles"><div class="tile"><span class="sub">Расходов в файле</span><b>${r.total}</b><span class="sub">${money(r.sum)}</span></div><div class="tile ok"><span class="sub">Новых</span><b>${r.new}</b></div>
        <div class="tile"><span class="sub">Обновятся</span><b>${r.update}</b></div>${r.kept ? `<div class="tile warn"><span class="sub">Изменены здесь — не трогаем</span><b>${r.kept}</b></div>` : ''}${r.undated ? `<div class="tile bad"><span class="sub">Без даты</span><b>${r.undated}</b></div>` : ''}</div>
        ${r.problems.length ? `<div class="banner warn">${r.problems.map(esc).join('<br>')}</div>` : ''}
        <button class="btn p" id="bmGo" ${r.new + r.update ? '' : 'disabled'}>Перенести</button>`;
      $('#bmGo', el).onclick = run(async () => {
        $('#bmGo', el).disabled = true;
        const res = await send(true).catch(err => { $('#bmGo', el).disabled = false; throw err; });
        close(); toast(`Перенесено расходов: новых ${res.new}, обновлено ${res.update}${res.kept ? `, не тронуто ${res.kept}` : ''}`);
        S.exp = null; if (S.view === 'expenses') viewExpenses();
      });
    });
  });
}

// ---------- Поступление (перенос из Бугмашины): воронка от продажи до вылета, только директор ----------
// Этап считается сам по этапу студента в цепочке; менять его — в карточке студента или на «Студентах».
const ADM_FLT = [['all', 'Все'], ['problems', 'Требуют внимания'], ['stale', 'Застряли'], ['overdue', 'Просрочен шаг'], ['nodocs', 'Неполные документы'], ['nouni', 'Без вуза']];
const ADM_COLOR = { prep: 'var(--mut)', docs: '#0ea5e9', applied: '#0b5cd5', invited: '#7c3aed', jw202: '#7c3aed', visa: '#9333ea', tickets: '#a855f7', departed: 'var(--ok)', refused: 'var(--bad)' };
const admActive = r => !['prep', 'departed', 'refused'].includes(r.step);
const admNoDocs = r => admActive(r) && r.docs_have < r.docs_need;
const admFltFn = {
  all: () => true, stale: r => r.stale, overdue: r => r.overdue, nodocs: admNoDocs, nouni: r => r.kind === 'student' && !r.university,
  problems: r => r.stale || r.overdue || admNoDocs(r) || (admActive(r) && !r.university),
};

async function viewAdmissions() {
  const F = S.adm || (S.adm = { view: 'board', q: '', uni: '', intake: '', country: '', flt: 'all', step: '' });
  const d = await api('GET', '/api/admissions');
  const draw = () => {
    const q = F.q.trim(); // слова в любом порядке, казахские буквы как русские (nameHas)
    const L = d.rows.filter(r => admFltFn[F.flt](r) && (!F.uni || r.university === F.uni) && (!F.intake || r.intake === F.intake) && (!F.country || r.country === F.country)
      && (!F.step || r.step === F.step) && (!q || nameHas([r.name, r.university, r.city, r.program, r.intake, r.manager].join(' '), q)));
    const k = d.kpi, steps = d.steps;
    const kt = (name, v, cls = '', flt = '', hint = '') => `<div class="tile ${cls}" ${flt ? `data-aflt="${flt}" style="cursor:pointer"` : ''} title="${esc(hint)}"><span class="sub">${name}</span><b>${v}</b></div>`;
    const docBar = r => r.docs_need ? `<span class="exbar admdoc" title="Документы сбора: ${r.docs_have} из ${r.docs_need}"><i style="width:${Math.round(r.docs_have * 100 / r.docs_need)}%;background:${r.docs_have < r.docs_need ? 'var(--warn)' : 'var(--ok)'}"></i></span><span class="sub">${r.docs_have}/${r.docs_need}</span>` : '';
    const card = r => `<div class="card admc" data-ar="${r.kind}:${r.id}" style="cursor:pointer"><b>${esc(r.name || 'без имени')}</b>
      <div class="sub">${esc([r.university, r.city].filter(Boolean).join(' · ') || (r.kind === 'deal' ? (r.step === 'refused' ? 'договор расторгнут возвратом' : 'продано, студента ещё нет') : 'вуз не выбран'))}</div>
      ${r.program || r.intake ? `<div class="sub">${esc([r.program, r.intake].filter(Boolean).join(' · '))}</div>` : ''}
      ${r.kind === 'student' && admActive(r) ? `<div class="row" style="gap:6px;margin-top:4px">${docBar(r)}</div>` : ''}
      <div class="row" style="gap:6px;margin-top:4px;flex-wrap:wrap"><span class="sub">${r.kind === 'deal' ? (r.step === 'refused' ? 'студента нет' : `продано ${since(r.days)}`) : r.step === 'departed' ? (r.graduated === 1 ? 'окончил' : r.graduated === 0 ? 'не окончил' : 'учится') : r.step === 'refused' ? '' : `на этапе ${since(r.days)}`}</span>
        ${r.stale ? '<span class="tag warn">застрял</span>' : ''}${r.overdue ? '<span class="tag bad">срок прошёл</span>' : ''}${r.kind === 'student' && !r.university && r.step !== 'refused' ? '<span class="tag">без вуза</span>' : ''}
        ${r.kind === 'deal' && r.step !== 'refused' ? `<button class="btn sm" data-mkstu="${r.id}">+ студент</button>` : ''}</div>
      ${r.owner ? `<div class="sub">ведёт: ${esc(r.owner)}</div>` : ''}</div>`;
    const board = `<div class="kb admkb">${steps.map(s => { const C = L.filter(r => r.step === s.key); return `<div class="col"><h3 style="border-top:3px solid ${ADM_COLOR[s.key]}"><span>${esc(s.label)}<small>${esc(s.next)}</small></span><span>${C.length}</span></h3>${C.map(card).join('') || '<p class="sub">Пусто</p>'}</div>`; }).join('')}</div>`;
    const table = `<div class="tablewrap"><table><tr><th>Студент</th><th>Этап</th><th>Вуз</th><th>Программа</th><th>Набор</th><th>Документы</th><th>Ведёт</th><th class="n">Дней</th></tr>
      ${L.map(r => `<tr data-ar="${r.kind}:${r.id}" style="cursor:pointer"><td><b>${esc(r.name)}</b>${r.kind === 'deal' ? (r.step === 'refused' ? ' <span class="tag bad">возврат</span>' : ' <span class="tag">нет студента</span>') : ''}</td><td>${esc(steps.find(s => s.key === r.step).label)}${r.overdue ? ' <span class="tag bad">срок прошёл</span>' : ''}</td>
        <td>${esc(r.university || '—')}${r.city ? `<span class="sub"> · ${esc(r.city)}</span>` : ''}</td><td>${esc(r.program || '—')}</td><td>${esc(r.intake || '—')}</td>
        <td>${r.kind === 'student' ? `<div class="row" style="gap:6px">${docBar(r)}</div>` : ''}</td><td>${esc(r.owner || '—')}</td><td class="n ${r.stale ? 'warnt' : ''}">${r.days}</td></tr>`).join('') || '<tr><td colspan="8" class="sub">Ничего не найдено</td></tr>'}</table></div>`;
    const opt = (v, cur, label = v) => `<option value="${esc(v)}" ${v === cur ? 'selected' : ''}>${esc(label)}</option>`;
    $('#main').innerHTML = `<div class="bar"><div><h1>Поступление</h1><p class="sub">Кто куда поступает и что делать дальше</p></div>
      <div class="row"><div class="seg"><button class="btn ${F.view === 'board' ? 'p' : ''}" data-av="board">Доска</button><button class="btn ${F.view === 'table' ? 'p' : ''}" data-av="table">Таблица</button></div></div></div>
      <div class="tiles">${kt('Всего студентов', k.total)}${kt('В процессе', k.active)}${kt('Зачислены', k.enrolled, 'ok', '', 'Дошли до приглашения и дальше')}${kt('Вылетели', k.departed, 'ok')}
        ${kt('Конверсия', k.rate + '%', '', '', 'Зачислены среди всех, кто начал (не в «Подготовке»)')}${kt('Отказы', k.refused, k.refused ? 'bad' : '')}${kt('Застряли', k.stale, k.stale ? 'warn' : '', 'stale', `На одном этапе больше ${d.stale_days} дней`)}${kt('Просрочен шаг', k.overdue, k.overdue ? 'bad' : '', 'overdue', 'Срок этапа прошёл')}</div>
      <div class="admsteps">${steps.map(s => `<button class="tile ${F.step === s.key ? 'on' : ''}" data-astep="${s.key}" style="border-color:${ADM_COLOR[s.key]}"><span class="sub">${esc(s.label)}</span><b>${d.counts[s.key] || 0}</b></button>`).join('')}</div>
      <form id="adF" class="row" style="margin:12px 0">
        <input type="text" name="q" value="${esc(F.q)}" placeholder="Поиск: ФИО, вуз, город, программа" style="width:260px">
        <select name="uni" style="width:200px"><option value="">Все вузы</option>${d.universities.map(u => opt(u.name, F.uni)).join('')}</select>
        <select name="intake" style="width:160px"><option value="">Все наборы</option>${d.intakes.map(x => opt(x, F.intake)).join('')}</select>
        <select name="country" style="width:140px"><option value="">Все страны</option>${opt('Китай', F.country)}${opt('Турция', F.country)}</select>
        <button class="btn">Показать</button></form>
      <div class="row" style="margin-bottom:12px;flex-wrap:wrap">${ADM_FLT.map(([key, t]) => { const n = key === 'all' ? d.rows.length : d.rows.filter(admFltFn[key]).length; return `<button class="btn sm ${F.flt === key ? 'p' : ''}" data-aflt="${key}">${t} (${n})</button>`; }).join('')}
        ${F.step ? `<button class="btn sm" id="adStepX">Этап: ${esc(steps.find(s => s.key === F.step).label)} ✕</button>` : ''}</div>
      ${F.view === 'board' ? board : table}
      ${d.universities.length ? `<div class="panel" style="margin-top:14px"><h3>Вузы</h3><div class="admunis">${d.universities.slice(0, 12).map(u => `<button class="tile ${F.uni === u.name ? 'on' : ''}" data-auni="${esc(u.name)}"><b style="font-size:14px">${esc(u.name)}</b><span class="sub">Студентов: ${u.total} · зачислено: ${u.enrolled}</span></button>`).join('')}</div></div>` : ''}`;
    $$('[data-av]').forEach(b => b.onclick = () => { F.view = b.dataset.av; draw(); });
    $$('[data-aflt]').forEach(b => b.onclick = () => { F.flt = F.flt === b.dataset.aflt ? 'all' : b.dataset.aflt; draw(); });
    $$('[data-astep]').forEach(b => b.onclick = () => { F.step = F.step === b.dataset.astep ? '' : b.dataset.astep; draw(); });
    $$('[data-auni]').forEach(b => b.onclick = () => { F.uni = F.uni === b.dataset.auni ? '' : b.dataset.auni; draw(); });
    if ($('#adStepX')) $('#adStepX').onclick = () => { F.step = ''; draw(); };
    $('#adF').onsubmit = e => { e.preventDefault(); const f = new FormData(e.target); ['q', 'uni', 'intake', 'country'].forEach(k => F[k] = f.get(k) || ''); draw(); };
    if ($('#adImp')) $('#adImp').onclick = () => importAdmissionsDialog();
    $$('[data-ar]').forEach(c => c.onclick = e => {
      if (e.target.closest('button')) return;
      const [kind, id] = c.dataset.ar.split(':');
      if (kind === 'deal') dealDialog(+id, viewAdmissions); else openStudent(+id);
    });
    $$('[data-mkstu]').forEach(b => b.onclick = run(async () => {
      b.disabled = true; const r = await api('POST', `/api/deals/${b.dataset.mkstu}/link`, { new: true });
      toast('Студент заведён на «Сбор документов»'); openStudent(r.student_id);
    }));
  };
  draw();
}

function importAdmissionsDialog() {
  let file = null;
  modal(`<h2>Перенос поступления из Бугмашины</h2>
    <p>Нужна выгрузка таблицы <b>client_admissions</b> из Supabase: Table Editor → client_admissions → Export → CSV (или JSON).</p>
    <p class="sub">Этапы в Qoldau не меняются: их ведут сотрудники. В пустые поля студентов переносятся вуз, город, программа и набор. Сначала программа покажет, что будет сделано, и ничего не запишет. Саму Бугмашину перенос не меняет.</p>
    <div class="row"><label class="btn p upl">Выбрать файл<input type="file" id="bmFile" accept=".csv,.json"></label><span class="sub" id="bmName"></span></div>
    <div id="bmRes" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    el.style.width = 'min(820px,95vw)'; el.style.maxWidth = '820px';
    const send = async (commit, create) => {
      const fdata = new FormData(); fdata.append('file', file); if (commit) fdata.append('commit', '1'); if (create) fdata.append('create', '1');
      const r = await fetch('/api/admissions/import', { method: 'POST', headers: { 'X-Qoldau': '1' }, body: fdata, credentials: 'same-origin' });
      const res = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(res.error || 'Не получилось прочитать файл');
      return res;
    };
    $('#bmFile', el).onchange = run(async ev => {
      file = ev.target.files[0]; ev.target.value = ''; if (!file) return;
      $('#bmName', el).textContent = file.name + ' · читаю…';
      const r = await send(false).finally(() => { $('#bmName', el).textContent = file.name; });
      $('#bmRes', el).innerHTML = `<div class="tiles"><div class="tile"><span class="sub">Записей в файле</span><b>${r.total}</b></div><div class="tile ok"><span class="sub">Нашлись в Qoldau</span><b>${r.matched}</b></div>
        <div class="tile"><span class="sub">Заполнятся пустые поля</span><b>${r.fill}</b></div><div class="tile warn"><span class="sub">Нет в Qoldau</span><b>${r.create}</b></div></div>
        ${r.create ? `<label class="chk"><input type="checkbox" id="bmCreate"> Завести этих ${r.create} студентов на их этап (сбор документов, подача, виза, вылет или «Учится»): ответственный назначится по очереди, как обычно</label>` : ''}
        ${r.mismatch.length ? `<details style="margin-top:8px"><summary>Этап в Бугмашине и в Qoldau различается: ${r.mismatch.length}</summary><div class="tablewrap"><table><tr><th>Студент</th><th>В Бугмашине</th><th>В Qoldau</th></tr>${r.mismatch.map(m => `<tr><td>${esc(m.name)}</td><td>${esc(m.bm)}</td><td>${esc(m.qoldau)}</td></tr>`).join('')}</table></div><p class="sub">Программа их не двигает: проверь и при необходимости передвинь студента вручную в карточке.</p></details>` : ''}
        ${r.skipped.length ? `<details style="margin-top:8px"><summary>Не переносятся: ${r.skipped.length}</summary><p class="sub">${r.skipped.map(esc).join('<br>')}</p></details>` : ''}
        <button class="btn p" id="bmGo" style="margin-top:10px" ${r.fill + r.create ? '' : 'disabled'}>Перенести</button>`;
      $('#bmGo', el).onclick = run(async () => {
        $('#bmGo', el).disabled = true;
        const create = !!($('#bmCreate', el) && $('#bmCreate', el).checked);
        const res = await send(true, create).catch(err => { $('#bmGo', el).disabled = false; throw err; });
        close(); toast(`Готово: заполнены данные у ${res.filled}${res.created ? `, заведено студентов ${res.created}` : ''}`);
        if (S.view === 'admissions') viewAdmissions();
      });
    });
  });
}

// ---------- «Диск»: внутренний проводник (disk.go) ----------
// Два корня: «Мои загрузки» (личные файлы сотрудника на сервере) и «Документы студентов» (их документы
// из карточек). Файлы лежат только на сервере, зашифрованы; на компьютере сотрудника их нет.
const DISK = () => S.disk || (S.disk = { root: 'down', folder: 0, stack: [], user: '' });
function diskSizeH(n) { if (!n) return ''; if (n < 1024) return n + ' Б'; if (n < 1048576) return Math.round(n / 1024) + ' КБ'; return (n / 1048576).toFixed(1).replace('.0', '') + ' МБ'; }
function diskTypeH(node) { if (node.kind === 'folder') return 'Папка'; const m = node.mime || ''; if (m.startsWith('image/')) return 'Фото'; if (m === 'application/pdf') return 'PDF'; if (m.startsWith('video/')) return 'Видео'; const e = (node.name.match(/\.([a-z0-9]+)$/i) || [, ''])[1]; return e ? 'Файл ' + e.toUpperCase() : 'Файл'; }
const diskDd = n => { const t = new Date(); t.setDate(t.getDate() - n); return t.toISOString().slice(0, 10); };
function diskDayName(s) { const d = String(s).slice(0, 10); if (d === today()) return 'Сегодня'; if (d === diskDd(1)) return 'Вчера'; if (d >= diskDd(6)) return 'Ранее на этой неделе'; return fd(d); }

async function viewDisk() {
  const D = DISK();
  const dir = fullRole(S.me.role);
  const side = `<div class="disk-side">
    <button class="disk-root ${D.root === 'down' ? 'on' : ''}" data-root="down">${svgIcon('disk')} Мои загрузки</button>
    <button class="disk-root ${D.root === 'stud' ? 'on' : ''}" data-root="stud">${svgIcon('collected')} Документы студентов</button>
    ${dir ? `<div class="disk-who">Чьи загрузки:<br><select id="diskWho"><option value="">Мои</option>${(S.meta.users || []).filter(x => x.active && !fullRole(x.role)).map(x => `<option value="${x.id}" ${String(x.id) === D.user ? 'selected' : ''}>${esc(x.name)}</option>`).join('')}</select></div>` : ''}</div>`;
  $('#main').innerHTML = `<div class="bar"><div><h1>Диск</h1><p class="sub">Файлы хранятся в программе, на компьютере их нет</p></div></div>
    <div class="disk">${side}<div class="disk-r" id="diskR"><p class="sub">Загрузка…</p></div></div>`;
  $$('[data-root]').forEach(b => b.onclick = () => { D.root = b.dataset.root; D.folder = 0; D.stack = []; viewDisk(); });
  if ($('#diskWho')) $('#diskWho').onchange = e => { D.user = e.target.value; D.folder = 0; D.stack = []; viewDisk(); };
  try { if (D.root === 'down') await diskDown(); else await diskStud(); }
  catch (e) { $('#diskR').innerHTML = `<p class="err">${esc(e.message)}</p>`; }
}
function svgIcon(k) { return NAV_ICON[k] ? `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="width:18px;height:18px;vertical-align:-4px"><path d="${NAV_ICON[k]}"/></svg>` : ''; }

async function diskDown() {
  const D = DISK();
  const q = new URLSearchParams(); if (D.folder) q.set('folder', D.folder); if (D.user) q.set('user', D.user);
  const d = await api('GET', '/api/disk' + (q.toString() ? '?' + q : ''));
  const crumbs = [{ id: 0, name: 'Мои загрузки' }, ...(d.crumbs || [])];
  let lastDay = '';
  const rows = d.nodes.map(n => {
    const day = diskDayName(n.at), head = day !== lastDay ? `<div class="disk-day">${day}</div>` : ''; lastDay = day;
    const icon = n.kind === 'folder' ? '📁' : (n.mime || '').startsWith('image/') ? '🖼' : (n.mime === 'application/pdf') ? '📄' : (n.mime || '').startsWith('video/') ? '🎬' : '📎';
    return `${head}<div class="disk-row" draggable="true" data-id="${n.id}" data-kind="${n.kind}">
      <span class="disk-n">${icon} ${esc(n.name)}</span><span class="disk-c">${fd(n.at)} ${ft(n.at)}</span><span class="disk-c">${esc(diskTypeH(n))}</span><span class="disk-c">${diskSizeH(n.size)}</span>
      <button class="disk-more" data-more="${n.id}" title="Действия">⋯</button></div>`;
  }).join('') || '<p class="sub" style="padding:14px">Пусто. Файлы с компьютера сюда не загружаются.</p>';
  $('#diskR').innerHTML = `<div class="disk-bar">
      <div class="disk-crumbs">${crumbs.map((c, i) => `${i ? ' / ' : ''}<a href="#" data-crumb="${c.id}">${esc(c.name)}</a>`).join('')}</div>
      <div class="row"><button class="btn sm" id="diskNew">Создать папку</button></div></div>
    <div class="disk-head"><span class="disk-n">Имя</span><span class="disk-c">Дата</span><span class="disk-c">Тип</span><span class="disk-c">Размер</span><span></span></div>
    <div class="disk-list">${rows}</div>`;
  $$('[data-crumb]').forEach(a => a.onclick = e => { e.preventDefault(); const id = +a.dataset.crumb; D.stack = D.stack.slice(0, D.stack.findIndex(x => x === id) + 1); D.folder = id; D.stack = id ? D.stack : []; viewDisk(); });
  $$('.disk-row').forEach(rowEl => {
    const id = +rowEl.dataset.id, kind = rowEl.dataset.kind;
    rowEl.onclick = e => { if (e.target.closest('[data-more]')) return; if (kind === 'folder') { D.stack.push(D.folder); D.folder = id; viewDisk(); } else diskView(id); };
    rowEl.ondragstart = e => e.dataTransfer.setData('text/id', String(id));
    if (kind === 'folder') {
      rowEl.ondragover = e => { e.preventDefault(); rowEl.classList.add('drop'); };
      rowEl.ondragleave = () => rowEl.classList.remove('drop');
      rowEl.ondrop = run(async e => { e.preventDefault(); rowEl.classList.remove('drop'); const from = +e.dataTransfer.getData('text/id'); if (from && from !== id) { await api('POST', `/api/disk/${from}/move`, { parent: id }); viewDisk(); } });
    }
  });
  $$('[data-more]').forEach(b => b.onclick = e => { e.stopPropagation(); const id = +b.dataset.more, node = d.nodes.find(n => n.id === id); menu(b, [['Переименовать', () => diskRename(node)], ['Удалить', () => diskDelete(node)]], { at: { x: e.clientX, y: e.clientY } }); });
  $('#diskNew').onclick = () => diskNewFolder();
}

function diskNewFolder() {
  const D = DISK();
  modal(`<h2>Новая папка</h2><form id="nf" style="display:grid;gap:10px"><label class="f">Название<input name="name" required maxlength="120" autofocus></label>
    <div class="row"><button class="btn p">Создать</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#nf', el).onsubmit = run(async ev => { ev.preventDefault(); const name = new FormData(ev.target).get('name'); await api('POST', '/api/disk/folder', { parent: D.folder, name }); close(); viewDisk(); });
  });
}
function diskRename(node) {
  modal(`<h2>Переименовать</h2><form id="rf" style="display:grid;gap:10px"><label class="f">Название<input name="name" required maxlength="120" value="${esc(node.name)}" autofocus></label>
    <div class="row"><button class="btn p">Сохранить</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#rf', el).onsubmit = run(async ev => { ev.preventDefault(); const name = new FormData(ev.target).get('name'); await api('PATCH', '/api/disk/' + node.id, { name }); close(); viewDisk(); });
  });
}
function diskDelete(node) {
  const what = node.kind === 'folder' ? 'папку со всем, что внутри' : 'файл';
  modal(`<h2>Удалить ${what}?</h2><p>«${esc(node.name)}»</p><p class="sub">Это нельзя отменить.</p>
    <div class="row"><button class="btn bad" id="yes">Удалить</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    $('#yes', el).onclick = run(async () => { await api('DELETE', '/api/disk/' + node.id); close(); viewDisk(); });
  });
}
// «Загрузить файл» в «Диске» убран (Iliyar, 2026-12-18): кнопка открывала окно Windows с папками компьютера, а у
// сотрудников доступа к папкам быть не должно. Файлы в «Мои загрузки» будут попадать из «Скачать» во встроенном
// браузере и WhatsApp (следующий шаг «Диска»), не с компьютера. Сервер загрузку тоже не принимает (disk.go).

async function diskStud() {
  const list = await api('GET', '/api/students');
  const arr = (list.students || list || []).filter(s => !s.archived);
  $('#diskR').innerHTML = `<div class="disk-bar"><div class="disk-crumbs">Документы студентов</div><input type="search" id="diskSq" class="uq" placeholder="Найти студента"></div>
    <div class="disk-head"><span class="disk-n">Студент</span><span class="disk-c">Этап</span><span></span><span></span><span></span></div>
    <div class="disk-list" id="diskStudList"></div>`;
  const draw = q => {
    const show = arr.filter(s => !q || String(s.name).toLowerCase().includes(q.toLowerCase()));
    $('#diskStudList').innerHTML = show.map(s => `<div class="disk-row" data-open="${s.id}"><span class="disk-n">📁 ${esc(s.name)}</span><span class="disk-c">${esc((S.meta.stages || [])[s.stage] || '')}</span><span></span><span></span><span></span></div>`).join('') || '<p class="sub" style="padding:14px">Никого не нашли.</p>';
    $$('#diskStudList [data-open]').forEach(r => r.onclick = () => openStudent(+r.dataset.open));
  };
  draw('');
  $('#diskSq').oninput = e => draw(e.target.value);
}

async function diskView(id) {
  const url = '/api/disk/' + id + '/file', isDir = fullRole(S.me.role);
  const r = await api('GET', '/api/disk?folder=' + DISK().folder + (DISK().user ? '&user=' + DISK().user : '')).catch(() => null);
  const node = r && r.nodes.find(n => n.id === id); if (!node) return;
  const kind = docKind(node.mime);
  const v = document.createElement('div'); v.className = 'viewer';
  v.innerHTML = `<div class="vh"><div><b>${esc(node.name)}</b></div>
    <div class="row">${isDir ? `<a class="btn" href="${url}?dl=1">Скачать</a>` : '<span class="sub">Только просмотр. Скачивание и печать отключены.</span>'}<button class="btn" data-x>✕ Закрыть</button></div></div>
    <div class="vb"><p class="sub" style="color:#ccc">Загрузка…</p></div>`;
  document.body.appendChild(v);
  const close = () => { v.remove(); document.removeEventListener('keydown', esc1, true); };
  const esc1 = e => { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
  document.addEventListener('keydown', esc1, true);
  v.querySelector('[data-x]').onclick = close;
  if (!isDir) { v.addEventListener('contextmenu', e => e.preventDefault()); v.addEventListener('dragstart', e => e.preventDefault()); }
  const body = v.querySelector('.vb');
  try {
    if (kind === 'image') body.innerHTML = `<img src="${url}" alt="">`;
    else if (kind === 'video') body.innerHTML = `<video src="${url}" controls controlsList="nodownload noremoteplayback" disablePictureInPicture></video>`;
    else if (kind === 'pdf') {
      if (!pdfjsLib) { pdfjsLib = await import('/pdfjs/pdf.min.mjs'); pdfjsLib.GlobalWorkerOptions.workerSrc = '/pdfjs/pdf.worker.min.mjs'; }
      const rr = await fetch(url, { credentials: 'same-origin' });
      if (!rr.ok) throw new Error((await rr.json().catch(() => ({}))).error || 'Файл не открылся');
      const pdf = await pdfjsLib.getDocument({ data: await rr.arrayBuffer(), cMapUrl: '/pdfjs/cmaps/', cMapPacked: true, standardFontDataUrl: '/pdfjs/standard_fonts/', isEvalSupported: false }).promise;
      body.innerHTML = '';
      for (let i = 1; i <= pdf.numPages; i++) { const page = await pdf.getPage(i); const vp = page.getViewport({ scale: 1.4 }); const c = document.createElement('canvas'); c.width = vp.width; c.height = vp.height; c.className = 'pdfpage'; body.appendChild(c); await page.render({ canvasContext: c.getContext('2d'), viewport: vp }).promise; }
    } else body.innerHTML = '<p class="sub" style="color:#ccc;padding:20px">Этот файл открывается только у директора (кнопка «Скачать»).</p>';
  } catch (e) { body.innerHTML = `<p class="err" style="padding:20px">${esc(e.message)}</p>`; }
}

const VIEWS = { profile: viewProfile, refunds: viewRefunds, screen: () => viewScreenAs(), mine: viewMine, collected: viewCollected, all: viewAll, doclib: () => viewDocLib(), disk: viewDisk, archive: viewArchive, partners: viewPartners, summary: viewSummary, sales: viewSales, admissions: viewAdmissions, expenses: viewExpenses, time: viewTime, pay: viewPayAll, payexec: viewPay, advance: viewMyAdvance, advances: viewAdvances, groups: viewGroups, mytime: viewMyTime, mypay: viewMyPay, stats: viewStats, users: viewUsers, audit: viewAudit, sitelog: viewSiteLog, settings: viewSettings, wa: viewWA, wx: viewWX, gpt: viewGPT, web: viewWeb,
  tasks: () => viewTasks(), messages: () => viewMessages(), feed: () => viewFeed() }; // разделы из tasks.js

// запуск — когда загружены все файлы страницы (tasks.js, bugreport.js и др.): на быстром сервере ответ приходил раньше,
// и первая отрисовка падала с «viewFeed is not defined» / «bugReportDialog is not defined»
if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot); else boot();
