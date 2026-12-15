'use strict';
// Новогоднее оформление на всех страницах: падает снег, на шапке мигает гирлянда, на карточках лежит снег,
// у логотипа и у своей аватарки — новогодняя шапка, у названия страницы — ёлочка, внизу меню — сугроб со снеговиком,
// вверху — сколько дней до Нового года, на «Ленте» и «Сводке» — большое поздравление, после «Сохранено» — снежный салют.
// Включает и выключает только директор: «Настройки» → «Программа» → «Новогоднее оформление».
// «Само» — с 18 декабря по 14 января. Сотрудник у себя выключить не может.
// Все рисунки нарисованы здесь же (SVG), чужих картинок нет.

const NY = { from: '12-18', to: '01-14' };
const NY_WISH = ['Пусть все визы одобрят с первого раза!', 'Пусть каждый студент поступит в университет мечты!', 'Меньше дедлайнов, больше подарков!',
  'Пусть документы собираются сами!', 'Пусть клиенты платят вовремя!', 'Пусть перелёты будут без задержек!', 'Тёплых праздников вам и вашим близким!'];

function nyMode() {
  const m = S.meta && S.meta.ny;
  if (m) { try { localStorage.setItem('qoldau-ny', m); } catch (e) { } return m; } // для экрана входа: там настроек ещё нет
  try { return localStorage.getItem('qoldau-ny') || 'auto'; } catch (e) { return 'auto'; }
}
function nyDay(d = new Date()) {
  const md = String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
  return md >= NY.from || md <= NY.to;
}
function nyOn() { const m = nyMode(); return m === 'on' || (m === 'auto' && nyDay()); }
// какой год встречаем (в декабре) или уже встретили (в январе и позже)
function nyYear(d = new Date()) { return d.getMonth() === 11 ? d.getFullYear() + 1 : d.getFullYear(); }
function nyPlural(n, one, few, many) { const a = n % 10, b = n % 100; return a === 1 && b !== 11 ? one : a >= 2 && a <= 4 && (b < 12 || b > 14) ? few : many; }
function nyCountText(d = new Date()) {
  if (d.getMonth() !== 11) return `С Новым ${nyYear(d)} годом!`;
  const ny = new Date(d.getFullYear() + 1, 0, 1), days = Math.round((ny - new Date(d.getFullYear(), d.getMonth(), d.getDate())) / 864e5);
  if (days > 1) return `${days} ${nyPlural(days, 'день', 'дня', 'дней')} до Нового года`;
  const ms = ny - d;
  return `До Нового года ${Math.floor(ms / 36e5)} ч ${Math.floor(ms % 36e5 / 6e4)} мин`;
}

// ---------- рисунки ----------
const nyUrl = svg => `url("data:image/svg+xml,${encodeURIComponent(svg)}")`;
const NY_TREE = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 26"><path d="M12 3 17 10h-2.6l4.6 6h-3.4l5 6.5H3.4l5-6.5H5l4.6-6H7z" fill="#2e7d32"/><path d="M12 3 17 10h-2.6l4.6 6h-3.4l5 6.5H12z" fill="#1b5e20"/><rect x="10.6" y="22.5" width="2.8" height="3" fill="#795548"/><path d="m12 .2 1 2.1 2.3.3-1.7 1.6.4 2.3-2-1.1-2 1.1.4-2.3-1.7-1.6 2.3-.3z" fill="#fbc02d"/><circle cx="10" cy="12" r="1.1" fill="#e53935"/><circle cx="14.6" cy="14" r="1.1" fill="#fdd835"/><circle cx="8.6" cy="18.6" r="1.1" fill="#42a5f5"/><circle cx="15.4" cy="19.8" r="1.1" fill="#e53935"/><circle cx="12" cy="17" r="1" fill="#fff"/></svg>`;
const NY_HAT = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 32"><path d="M5 23C7 12 13 5 21 4c7-1 12 4 13 13l-3 1c-2-6-6-8-9-6 4 3 6 7 7 11z" fill="#d32f2f"/><path d="M21 4c7-1 12 4 13 13l-3 1c-2-6-6-8-9-6-1-3-1-6-1-8z" fill="#b71c1c"/><rect x="2.5" y="20" width="29" height="8.5" rx="4.2" fill="#fff" stroke="#d6dde6"/><circle cx="33" cy="19" r="4.3" fill="#fff" stroke="#d6dde6"/></svg>`;
const NY_CAP = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 14" preserveAspectRatio="none"><path d="M0 6C6 0 14 0 20 4c6-3 14-4 20 1 6-4 14-5 20 1v3c-4 0-5 4-8 4s-3-4-8-4c-6 0-8 2-13 2-4 0-5-3-11-3-5 0-6 4-10 4-3 0-4-3-10-3z" fill="#fff"/></svg>`;
const NY_WIRE = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 18"><path d="M0 3q24 8 48 0t48 0" fill="none" stroke="#3d4b40" stroke-width="1.3"/>` +
  [[12, '#e53935'], [36, '#fdd835'], [60, '#43a047'], [84, '#1e88e5']].map(([x, c]) => `<rect x="${x - 1.6}" y="5" width="3.2" height="3" rx=".6" fill="#555"/><ellipse cx="${x}" cy="11.6" rx="3.1" ry="4.2" fill="${c}"/><ellipse cx="${x - 1}" cy="10.2" rx="1" ry="1.6" fill="#fff" opacity=".65"/>`).join('') + '</svg>';
const NY_GLOW = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 18"><defs><filter id="b" x="-1" y="-1" width="3" height="3"><feGaussianBlur stdDeviation="2.2"/></filter></defs><g filter="url(#b)" fill="#fff3b0"><circle cx="12" cy="11.6" r="5.5"/><circle cx="60" cy="11.6" r="5.5"/></g></svg>`;
const NY_DRIFT = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 70" preserveAspectRatio="xMidYMax slice">
<g fill="#2e7d32"><path d="M28 14 40 34h-6l9 14H13l9-14h-6z"/><path d="M206 22 216 38h-5l8 12h-26l8-12h-5z"/></g>
<g fill="#fff"><path d="M28 14l4 6.5-4-1.5-4 1.5zM206 22l3.3 5.4-3.3-1.2-3.3 1.2z"/></g>
<path d="M0 50C30 38 60 40 92 48s70 6 100-6 38-4 48 0v28H0z" fill="#f1f6fb" stroke="#c3d2e2" stroke-width="1.2"/>
<g stroke="#c3d2e2" stroke-width="1"><circle cx="128" cy="47" r="12" fill="#fff"/><circle cx="128" cy="29" r="8.5" fill="#fff"/></g>
<rect x="121" y="15" width="14" height="7" rx="1" fill="#37474f"/><rect x="118" y="21" width="20" height="2.4" rx="1" fill="#37474f"/>
<circle cx="125" cy="27.5" r="1.1" fill="#263238"/><circle cx="131" cy="27.5" r="1.1" fill="#263238"/><path d="M128 30l7 1.6-7 1.2z" fill="#fb8c00"/>
<path d="M120 36q8 4 16 0l1 3q-9 4-18 0z" fill="#d32f2f"/><circle cx="128" cy="44" r="1.2" fill="#263238"/><circle cx="128" cy="49" r="1.2" fill="#263238"/>
<path d="M117 40l-9-6M139 40l9-6" stroke="#6d4c41" stroke-width="1.6" stroke-linecap="round"/></svg>`;
// бледные снежинки на фоне страницы: голубые на светлой теме, белые на тёмной
const nyFlakes = c => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 180 180" fill="${c}"><g fill="none" stroke="${c}" stroke-width="1.4" stroke-linecap="round">
<g transform="translate(40 46)"><path d="M0-11V11M-9.5-5.5 9.5 5.5M-9.5 5.5 9.5-5.5M-3-8 0-5 3-8M-3 8 0 5 3 8"/></g>
<g transform="translate(132 120) scale(.7)"><path d="M0-11V11M-9.5-5.5 9.5 5.5M-9.5 5.5 9.5-5.5M-3-8 0-5 3-8M-3 8 0 5 3 8"/></g></g>
<circle cx="120" cy="36" r="1.6"/><circle cx="58" cy="140" r="1.3"/><circle cx="160" cy="70" r="1.1"/></svg>`;

// большой рисунок для поздравления: горы Алатау в снегу, ёлка с огоньками, подарки
function nyScene() {
  const lights = [[66, 52, '#ffeb3b'], [84, 62, '#ff5252'], [56, 78, '#40c4ff'], [92, 86, '#ffeb3b'], [70, 96, '#69f0ae'], [48, 108, '#ff5252'], [100, 112, '#40c4ff'], [76, 122, '#ffeb3b'], [60, 134, '#ff80ab'], [92, 138, '#69f0ae']];
  return `<svg class="nyh-mnt" viewBox="0 0 800 120" preserveAspectRatio="none" aria-hidden="true"><path d="M0 120V96l80-12 70 8 80-14 70 10 70-18 60 10 70-28 60 18 60-36 60 28 40-12 80 22v48z" fill="#173867"/>
    <path d="M480 60 500 52 527 60 516 58 506 63 496 58 488 61zM597 48 620 34 650 48 638 46 628 52 616 46 606 50zM700 56 720 50 742 56 732 55 722 59 712 55zM351 75 370 70 400 75 388 74 378 77 366 74z" fill="#e8f1fc"/>
    <path d="M0 120v-18c90-16 180-14 270-2s190 16 280 0 170-14 250 0v20z" fill="#f4f8fd"/></svg>
  <svg class="nyh-tree" viewBox="0 0 150 170" aria-hidden="true">
    <path d="M75 18 108 64H94l26 36h-16l30 40H16l30-40H30l26-36H42z" fill="#2e7d32"/><path d="M75 18 108 64H94l26 36h-16l30 40H75z" fill="#1b5e20"/>
    <path d="M60 72q20 10 42 0M44 108q34 14 66 0" fill="none" stroke="#ffd54f" stroke-width="2" stroke-dasharray="1 5" stroke-linecap="round"/>
    <rect x="67" y="140" width="16" height="14" fill="#6d4c41"/>
    <path d="m75 2 4.3 9 9.9 1.3-7.2 6.9 1.8 9.8L75 24.3 66.2 29l1.8-9.8-7.2-6.9 9.9-1.3z" fill="#ffd54f" class="nyh-star"/>
    ${lights.map(([x, y, c], i) => `<circle cx="${x}" cy="${y}" r="3.6" fill="${c}" class="nyl" style="animation-delay:${(i * 0.37) % 1.8}s"/>`).join('')}
    <g><rect x="18" y="140" width="34" height="26" rx="2" fill="#e53935"/><rect x="32" y="140" width="6" height="26" fill="#ffd54f"/><rect x="18" y="149" width="34" height="6" fill="#ffd54f"/>
      <rect x="96" y="146" width="30" height="20" rx="2" fill="#1e88e5"/><rect x="108" y="146" width="6" height="20" fill="#fff"/><rect x="96" y="153" width="30" height="5" fill="#fff"/>
      <rect x="80" y="154" width="18" height="12" rx="2" fill="#8e24aa"/><rect x="87" y="154" width="4" height="12" fill="#ffd54f"/></g></svg>`;
}

// ---------- кусочки страницы ----------
function nyChip() {
  nySync();
  if (!nyOn()) return '';
  setTimeout(nyGreetMaybe, 700); // поздравление на весь экран — один раз (ниже)
  return `<div class="nychip"><span class="nyico"></span><span class="nyct">${esc(nyCountText())}</span></div>`;
}
function nyHero() {
  if (!nyOn() || !['feed', 'summary'].includes(S.view)) return '';
  const d = new Date(), wish = NY_WISH[Math.floor((d - new Date(d.getFullYear(), 0, 0)) / 864e5) % NY_WISH.length];
  return `<div class="nywrap"><section class="nyhero" aria-label="Новый год">${nyScene()}
    <div class="nyh-text"><h2><span class="g" translate="no">Жаңа жыл құтты болсын!</span> <span>С Новым ${nyYear(d)} годом!</span></h2>
      <p class="nyh-ct nyct">${esc(nyCountText(d))}</p>
      <p>${d.getMonth() === 11 ? 'Вся команда Qoldau Study — с наступающим!' : 'Вся команда Qoldau Study — с праздником!'}</p>
      <p class="nyh-wish">${esc(wish)}</p></div></section></div>`;
}
function nyLogin() {
  nySync();
  return nyOn() ? `<div class="nylogin"><span class="nyico"></span><span>${nyLeftDec() ? 'С наступающим Новым годом!' : `С Новым ${nyYear()} годом!`}</span></div>` : '';
}
function nyLeftDec() { return new Date().getMonth() === 11; }

// ---------- снег ----------
const nySnow = (() => {
  let cv, ctx, raf = 0, last = 0, w = 0, h = 0, n = 0, color = '#fff', line = '', slow = 1;
  const flakes = [];
  const mk = top => ({ x: Math.random() * w, y: top ? -6 : Math.random() * h, r: .9 + Math.random() * 2.3, v: .35 + Math.random() * .6, a: Math.random() * 6.3, o: .45 + Math.random() * .45, star: Math.random() < .16 });
  function paint() {
    const t = document.documentElement.dataset.theme, dark = t === 'night' || (!t && matchMedia('(prefers-color-scheme: dark)').matches);
    color = dark ? '#ffffff' : t === 'eye' ? '#ffffff' : '#c3d6ec';
    line = dark ? '' : t === 'eye' ? 'rgba(150,120,80,.45)' : 'rgba(90,125,170,.5)';
    slow = matchMedia('(prefers-reduced-motion: reduce)').matches ? .35 : 1;
  }
  function size() {
    const dpr = Math.min(devicePixelRatio || 1, 2);
    w = innerWidth; h = innerHeight; cv.width = w * dpr; cv.height = h * dpr; ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    n = Math.round(Math.min(120, Math.max(30, w * h / 14000)));
    while (flakes.length < n) flakes.push(mk(false));
    flakes.length = n;
    paint();
  }
  function frame(ts) {
    raf = requestAnimationFrame(frame);
    if (ts - last < 33) return; // 30 кадров в секунду хватает, процессор отдыхает
    const k = Math.min(3, (ts - last) / 33 || 1) * slow; last = ts;
    ctx.clearRect(0, 0, w, h);
    if (document.body.classList.contains('webv')) return; // открыт WhatsApp/WeChat — снег не нужен
    ctx.fillStyle = color; ctx.strokeStyle = line || color; ctx.lineWidth = .8;
    for (const f of flakes) {
      f.y += f.v * k * (1 + f.r / 3); f.a += .02 * k; f.x += Math.sin(f.a) * .45 * k;
      if (f.y > h + 8) Object.assign(f, mk(true));
      if (f.x > w + 8) f.x = -8; else if (f.x < -8) f.x = w + 8;
      ctx.globalAlpha = f.o;
      if (f.star) { // крупная снежинка с шестью лучами
        const R = f.r * 2.2; ctx.beginPath();
        for (let i = 0; i < 3; i++) { const an = f.a * .3 + i * Math.PI / 3, c = Math.cos(an) * R, s = Math.sin(an) * R; ctx.moveTo(f.x - c, f.y - s); ctx.lineTo(f.x + c, f.y + s); }
        ctx.lineWidth = 1.2; ctx.strokeStyle = line ? 'rgba(110,145,190,.85)' : color; ctx.stroke(); ctx.lineWidth = .8; ctx.strokeStyle = line || color;
      } else {
        ctx.beginPath(); ctx.arc(f.x, f.y, f.r, 0, 6.283); ctx.fill(); if (line) ctx.stroke();
      }
    }
    ctx.globalAlpha = 1;
  }
  return {
    start() {
      if (cv) return;
      cv = document.createElement('canvas'); cv.className = 'nysnow'; cv.setAttribute('aria-hidden', 'true');
      document.body.appendChild(cv); ctx = cv.getContext('2d');
      size(); addEventListener('resize', size); matchMedia('(prefers-color-scheme: dark)').addEventListener('change', paint);
      new MutationObserver(paint).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
      raf = requestAnimationFrame(frame);
    },
    stop() {
      if (!cv) return;
      cancelAnimationFrame(raf); removeEventListener('resize', size); cv.remove(); cv = null; flakes.length = 0;
    },
  };
})();

// ---------- снежный салют после удачного действия ----------
function nyBurst() {
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  const t = $('.toast'); if (!t) return;
  const r = t.getBoundingClientRect(), box = document.createElement('div');
  box.className = 'nyburst'; box.setAttribute('aria-hidden', 'true');
  box.style.left = (r.left + r.width / 2) + 'px'; box.style.top = r.top + 'px';
  const cols = ['#e53935', '#fdd835', '#43a047', '#42a5f5'];
  for (let i = 0; i < 16; i++) {
    const s = document.createElement('i'), an = Math.PI * (1.08 + .84 * i / 15) + (Math.random() - .5) * .2, d = 50 + Math.random() * 60;
    s.textContent = i % 3 ? '' : '❄';
    s.style.cssText = `--dx:${Math.cos(an) * d}px;--dy:${Math.sin(an) * d}px;--c:${cols[i % cols.length]};animation-delay:${Math.random() * .08}s`;
    box.appendChild(s);
  }
  document.body.appendChild(box);
  setTimeout(() => box.remove(), 1300);
}
const nyToast0 = toast;
toast = function (msg, err) { nyToast0(msg, err); if (!err && nyOn()) nyBurst(); }; // eslint-disable-line no-func-assign

// ---------- поздравление на весь экран (nygreet.go) ----------
// Каждый сотрудник видит его один раз: в первый новогодний день, когда зайдёт в программу, и ещё раз
// после 1 января. Администратор поставил новое фото — поздравление покажется всем ещё раз.
function nyGreetTag() { return `${nyYear()}-${nyLeftDec() ? 'pre' : 'new'}-${(S.meta && S.meta.ny_photo) || 0}`; }
function nyGreetMaybe() {
  if (!nyOn() || !S.me || S.me.as_by || !S.meta || $('.nygreet')) return; // под чужой учёткой не показываем
  const key = 'qoldau-nygreet-' + S.me.id;
  try { if (localStorage.getItem(key) === nyGreetTag()) return; } catch (e) { return; }
  nyGreet(() => { try { localStorage.setItem(key, nyGreetTag()); } catch (e) { } });
}
function nyGreet(onClose) {
  if ($('.nygreet')) return;
  const pre = nyLeftDec(), y = nyYear(), ph = S.meta && S.meta.ny_photo, wish = NY_WISH[Math.floor(Math.random() * NY_WISH.length)];
  const flakes = Array.from({ length: 48 }, () => `<i style="left:${(Math.random() * 100).toFixed(1)}%;--s:${(4 + Math.random() * 9).toFixed(0)}px;--t:${(7 + Math.random() * 9).toFixed(1)}s;--d:-${(Math.random() * 15).toFixed(1)}s;--x:${(Math.random() * 80 - 40).toFixed(0)}px"></i>`).join('');
  const box = document.createElement('div');
  box.className = 'nygreet';
  box.setAttribute('role', 'dialog'); box.setAttribute('aria-modal', 'true'); box.setAttribute('aria-label', 'Новогоднее поздравление');
  box.innerHTML = `<div class="nyg-snow" aria-hidden="true">${flakes}</div><div class="nyg-garland" aria-hidden="true"></div>
    <div class="nyg-card">
      <div class="nyg-photo">${ph ? `<img class="nyg-bg" src="/api/ny/photo?v=${encodeURIComponent(ph)}" alt="" aria-hidden="true"><img class="nyg-img" src="/api/ny/photo?v=${encodeURIComponent(ph)}" alt="">` : `<div class="nyhero nyg-art">${nyScene()}</div>`}</div>
      <div class="nyg-text">
        <img class="nyg-logo" src="logo.png" alt="Qoldau Study">
        <p class="nyg-kk" translate="no">Жаңа жылыңыз құтты болсын!</p>
        <h1>${pre ? `С наступающим Новым ${y} годом!` : `С Новым ${y} годом!`}</h1>
        <p class="nyg-ct nyct">${esc(nyCountText())}</p>
        <p><b>Дорогая команда Qoldau Study!</b></p>
        <p>${pre ? 'Спасибо за этот год: за каждого студента, который поедет учиться в Китай, за собранные документы, визы, звонки родителям и ваше терпение.'
          : 'Спасибо за прошлый год: за каждого студента, который поехал учиться в Китай, за документы, визы, звонки родителям и ваше терпение.'}</p>
        <p>Пусть новый год принесёт здоровье, тепло в семье, много довольных клиентов и только одобренные визы!</p>
        <p class="nyg-wish">${esc(wish)}</p>
        <button class="btn p nyg-go">${pre ? 'Спасибо! С наступающим!' : 'Спасибо! С Новым годом!'}</button>
      </div></div>`;
  document.body.appendChild(box);
  const onKey = e => { if (e.key === 'Escape') close(); };
  const close = () => {
    if (box.classList.contains('out')) return;
    document.removeEventListener('keydown', onKey);
    box.classList.add('out'); setTimeout(() => box.remove(), 350);
    if (onClose) onClose();
    toast(pre ? 'С наступающим!' : 'С Новым годом!');
  };
  document.addEventListener('keydown', onKey);
  $('.nyg-go', box).onclick = close;
  setTimeout(() => { const b = $('.nyg-go', box); if (b) b.focus(); }, 60);
}
// фото для поздравления: страница сама уменьшает его до 1600 точек и сохраняет как JPG (подойдёт и WEBP)
async function nyPhotoUpload(file) {
  let img;
  try { img = await createImageBitmap(file); } catch (e) { throw new Error('Это не фото. Подойдёт JPG, PNG или WEBP'); }
  const k = Math.min(1, 1600 / Math.max(img.width, img.height)), c = document.createElement('canvas');
  c.width = Math.round(img.width * k); c.height = Math.round(img.height * k);
  c.getContext('2d').drawImage(img, 0, 0, c.width, c.height);
  const blob = await new Promise(res => c.toBlob(res, 'image/jpeg', .88));
  let r;
  try { r = await fetch('/api/ny/photo', { method: 'POST', headers: { 'X-Qoldau': '1', 'Content-Type': 'image/jpeg' }, credentials: 'same-origin', body: blob }); }
  catch (e) { throw new Error('Нет связи с сервером. Проверь сеть или что сервер включён.'); }
  let d = null; try { d = await r.json(); } catch (e) { }
  if (!r.ok) throw new Error((d && d.error) || 'Ошибка ' + r.status);
  return d.photo;
}

// ---------- включить / выключить ----------
function nySync() {
  const on = nyOn(), root = document.documentElement;
  if (root.classList.contains('ny') === on && (!on || root.style.getPropertyValue('--ny-tree'))) return;
  root.classList.toggle('ny', on);
  if (on) {
    for (const [k, v] of [['tree', NY_TREE], ['hat', NY_HAT], ['cap', NY_CAP], ['wire', NY_WIRE], ['glow', NY_GLOW], ['drift', NY_DRIFT], ['flk-l', nyFlakes('rgba(70,120,190,.16)')], ['flk-d', nyFlakes('rgba(255,255,255,.07)')]]) root.style.setProperty('--ny-' + k, nyUrl(v));
    nySnow.start();
  } else nySnow.stop();
  if (typeof applyFest === 'function') applyFest(); // 16 Желтоқсан не показываем поверх Нового года
}
function setNyMode(m) {
  if (S.meta) S.meta.ny = m;
  try { localStorage.setItem('qoldau-ny', m); } catch (e) { }
  nySync();
}
nySync();
// раз в полминуты: отсчёт до Нового года, а в 00:00 18 декабря и 15 января оформление само появляется и уходит
setInterval(() => {
  const was = document.documentElement.classList.contains('ny');
  nySync();
  if (was !== nyOn() && S.me) { render(); return; }
  $$('.nyct').forEach(el => { const t = nyCountText(); if (el.dataset.ru !== t) { el.dataset.ru = t; el.textContent = t; } });
}, 30000);
