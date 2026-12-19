'use strict';
// Нижняя панель заблокированного компьютера (Iliyar, 2026-12-19): у учётки Windows «Сотрудник» нет панели задач, и
// сотруднику негде поменять громкость и язык клавиатуры, посмотреть время и календарь. Панель есть только в окне
// заблокированного компьютера (window.qoldauKiosk), на всех экранах, и на входе тоже: там вводят пароль.
// Окно программы (kioskbar_windows.go): qoldauTray() → {vol, mute, sound, lang}, qoldauTraySet({vol, mute, lang}).

const KB_LANGS = [['ru', 'РУС', 'Русский'], ['kk', 'ҚАЗ', 'Қазақша'], ['en', 'ENG', 'English']];
const KB_IC = {
  check: 'M5 12.5l4.5 4.5L19 7.5',
  net: 'M2.5 9a14 14 0 0 1 19 0M5.8 12.6a9 9 0 0 1 12.4 0M9 16.1a4.4 4.4 0 0 1 6 0M12 19.6h.01',
  nonet: 'M2.5 9a14 14 0 0 1 5-3.2M21.5 9A14 14 0 0 0 12 5M5.8 12.6a9 9 0 0 1 4-2.3M9 16.1a4.4 4.4 0 0 1 6 0M12 19.6h.01M4 3l16 18',
  vol0: 'M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 9.5l5 5M21 9.5l-5 5',
  vol1: 'M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM15.5 9.3a4 4 0 0 1 0 5.4',
  vol2: 'M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM15.5 9.3a4 4 0 0 1 0 5.4M18.2 6.8a7.5 7.5 0 0 1 0 10.4',
};
const kbIc = n => `<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${KB_IC[n]}"/></svg>`;
const KB = { vol: 50, mute: false, sound: true, lang: 'ru', open: '', mon: null, drag: 0 };
const kbLoc = () => ({ ru: 'ru-RU', kz: 'kk-KZ', kk: 'kk-KZ', en: 'en-GB', zh: 'zh-CN', cn: 'zh-CN' })[LANG] || 'ru-RU';
const kbCap = s => s.charAt(0).toUpperCase() + s.slice(1);

function kbarStart() {
  if (!window.qoldauKiosk || !window.qoldauTray || $('#kbar')) return;
  document.body.classList.add('kbar');
  const b = document.createElement('div');
  b.id = 'kbar';
  b.innerHTML = `<span class="kbi kbnet" id="kbNet"></span>
    <button class="kbi" data-kb="vol" aria-haspopup="true"></button>
    <button class="kbi kblang" data-kb="lang" aria-haspopup="true"></button>
    <button class="kbi kbtime" data-kb="cal" aria-haspopup="true"></button>`;
  document.body.appendChild(b);
  $$('[data-kb]', b).forEach(x => x.onclick = () => kbOpen(KB.open === x.dataset.kb ? '' : x.dataset.kb));
  // нажали мимо — окошко закрывается
  document.addEventListener('pointerdown', e => { if (KB.open && !e.target.closest('#kbar, #kbpop')) kbOpen(''); }, true);
  document.addEventListener('keydown', e => {
    if (KB.open && e.key === 'Escape') { e.stopPropagation(); kbOpen(''); }
  }, true);
  window.addEventListener('blur', () => setTimeout(kbSync, 50));
  kbSync();
  setInterval(kbSync, 1000); // громкость и язык могли поменять кнопками на клавиатуре
}

async function kbSync() {
  try { const t = await window.qoldauTray(); if (Date.now() > KB.drag) Object.assign(KB, t); } catch (e) { }
  kbDraw();
}
function kbSet(o) {
  Object.assign(KB, o); KB.drag = Date.now() + 600; // пока двигают ползунок, старое значение из Windows не возвращаем
  kbDraw();
  window.qoldauTraySet(o).catch(() => { });
}

const kbVolIcon = () => kbIc(!KB.sound || KB.mute || !KB.vol ? 'vol0' : KB.vol < 45 ? 'vol1' : 'vol2');
function kbDraw() {
  const b = $('#kbar'); if (!b) return;
  const put = (el, html) => { if (el && el.dataset.h !== html) { el.dataset.h = html; el.innerHTML = html; } };
  const now = new Date(), on = navigator.onLine, l = KB_LANGS.find(x => x[0] === KB.lang) || KB_LANGS[0];
  put($('#kbNet'), kbIc(on ? 'net' : 'nonet'));
  $('#kbNet').title = on ? 'Сеть есть' : 'Нет сети'; $('#kbNet').classList.toggle('off', !on);
  const v = $('[data-kb=vol]', b), g = $('[data-kb=lang]', b), c = $('[data-kb=cal]', b);
  const vt = !KB.sound ? 'Звука на этом компьютере нет' : KB.mute ? 'Звук выключен' : `Громкость ${KB.vol}%`;
  put(v, kbVolIcon()); v.title = vt; v.setAttribute('aria-label', vt);
  put(g, l[1]); g.title = 'Язык клавиатуры: ' + l[2]; g.setAttribute('aria-label', g.title);
  put(c, `<b>${now.toLocaleTimeString(kbLoc(), { hour: '2-digit', minute: '2-digit' })}</b><span>${now.toLocaleDateString('ru-RU')}</span>`); c.title = 'Календарь';
  if (KB.open === 'vol' && $('#kbVol')) {
    if (document.activeElement !== $('#kbVol') || Date.now() > KB.drag) $('#kbVol').value = KB.vol;
    $('#kbVol').style.setProperty('--v', KB.vol + '%');
    put($('#kbMute'), kbVolIcon()); put($('#kbPct'), KB.mute ? 'выкл.' : KB.vol + '%');
    $('#kbMute').setAttribute('aria-label', KB.mute ? 'Включить звук' : 'Выключить звук');
  }
  if (KB.open === 'lang') $$('#kbpop [data-l]').forEach(x => x.setAttribute('aria-checked', String(x.dataset.l === KB.lang)));
  if (KB.open === 'cal') put($('#kbNow'), now.toLocaleTimeString(kbLoc(), { hour: '2-digit', minute: '2-digit', second: '2-digit' }));
}

function kbOpen(what) {
  const old = $('#kbpop'); if (old) old.remove();
  KB.open = what;
  $$('#kbar [data-kb]').forEach(x => { x.classList.toggle('on', x.dataset.kb === what); x.setAttribute('aria-expanded', String(x.dataset.kb === what)); });
  if (!what) return;
  const p = document.createElement('div');
  p.id = 'kbpop'; p.className = 'kbpop ' + what;
  document.body.appendChild(p);
  if (what === 'vol') {
    p.innerHTML = `<h3>Громкость</h3>${KB.sound ? `<div class="kbvol"><button class="kbmute" id="kbMute"></button><input type="range" id="kbVol" min="0" max="100" step="1" aria-label="Громкость"><span id="kbPct"></span></div>`
      : '<p class="sub" style="margin:0">На этом компьютере нет колонок или наушников.</p>'}`;
    if (KB.sound) {
      $('#kbVol').oninput = e => kbSet({ vol: +e.target.value, mute: false });
      $('#kbMute').onclick = () => kbSet({ mute: !KB.mute });
      $('#kbVol').value = KB.vol;
    }
  } else if (what === 'lang') {
    p.innerHTML = `<h3>Язык клавиатуры</h3><div role="radiogroup" aria-label="Язык клавиатуры">${KB_LANGS.map(([k, s, n]) => `<button class="kblg" role="radio" data-l="${k}"><b>${s}</b><span>${n}</span><i>${kbIc('check')}</i></button>`).join('')}</div>`;
    const back = KB.focus;
    $$('[data-l]', p).forEach(x => x.onclick = () => { kbSet({ lang: x.dataset.l }); kbOpen(''); if (back && back.isConnected) back.focus(); });
  } else { KB.mon = null; kbCal(p); }
  const b = $(`#kbar [data-kb=${what}]`).getBoundingClientRect();
  p.style.right = Math.max(10, Math.min(innerWidth - b.right, innerWidth - p.offsetWidth - 10)) + 'px';
  kbDraw();
}
// поле, в котором печатали: после выбора языка курсор возвращается туда
document.addEventListener('focusin', e => { if (e.target.matches('input, textarea, [contenteditable]') && !e.target.closest('#kbpop')) KB.focus = e.target; });

function kbCal(p) {
  const now = new Date(), m = KB.mon || new Date(now.getFullYear(), now.getMonth(), 1), loc = kbLoc();
  const first = (m.getDay() + 6) % 7, n = new Date(m.getFullYear(), m.getMonth() + 1, 0).getDate();
  const same = m.getFullYear() === now.getFullYear() && m.getMonth() === now.getMonth();
  const dows = [...Array(7)].map((_, i) => new Date(2024, 0, 1 + i).toLocaleDateString(loc, { weekday: 'short' }));
  p.innerHTML = `<div class="kbnow"><b id="kbNow"></b><span>${kbCap(now.toLocaleDateString(loc, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }))}</span></div>
    <div class="kbmh"><b>${kbCap(m.toLocaleDateString(loc, { month: 'long' }))} ${m.getFullYear()}</b>${same ? '' : '<button class="btn sm" data-m="0">Сегодня</button>'}<button class="kbar-a" data-m="-1" aria-label="Прошлый месяц">‹</button><button class="kbar-a" data-m="1" aria-label="Следующий месяц">›</button></div>
    <div class="kbgrid">${dows.map((d, i) => `<span class="dw${i > 4 ? ' we' : ''}">${d}</span>`).join('')}${'<span></span>'.repeat(first)}${[...Array(n)].map((_, i) => `<span class="dd${(first + i) % 7 > 4 ? ' we' : ''}${same && i + 1 === now.getDate() ? ' now' : ''}">${i + 1}</span>`).join('')}</div>`;
  delete p.dataset.h;
  $$('[data-m]', p).forEach(x => x.onclick = () => { KB.mon = +x.dataset.m ? new Date(m.getFullYear(), m.getMonth() + +x.dataset.m, 1) : null; kbCal(p); kbDraw(); });
}

document.addEventListener('DOMContentLoaded', kbarStart);
