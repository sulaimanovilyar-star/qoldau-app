// Проба записи звонка: часть, которая живёт в странице WhatsApp в отдельном «мире» (страница её не видит).
// Находит сообщение о звонке по времени и ставит в него «Слушать». Ничего не отправляет и тексты чатов не читает дальше
// этой проверки: программе уходит только «кнопка поставлена» и «нажали».
(() => {
  if (window.top !== window || self.__qd) return;
  const say = m => { try { self.qoldauCall(JSON.stringify(m)); } catch (e) { } };
  let items = [], seen = false, qr = false, told = 0;
  const done = new Map();   // номер записи → id сообщения
  const parts = new Map(), urls = new Map(), audio = new Map();
  const CALL = /звон(ок|ка)|қоңырау|\b(voice|video|audio|missed) call\b/i;
  const TIME = /(^|\D)(\d{1,2}):(\d{2})(\D|$)/;

  // сообщение о звонке: в нём есть слово «звонок» и нет обычного текста (его WhatsApp даёт выделять мышью)
  const isCall = r => !r.querySelector('.selectable-text') && CALL.test(r.innerText || '');
  function rowTime(r) { // часы и минуты на сообщении → минуты от начала дня
    const t = (r.innerText || '').split('\n').map(s => s.trim()).filter(s => /^\d{1,2}:\d{2}(\s?[AP]M)?$/i.test(s)).pop() || ((r.innerText || '').match(TIME) || [])[0];
    const m = t && t.match(/(\d{1,2}):(\d{2})/); if (!m) return null;
    let h = +m[1]; if (/PM/i.test(t) && h < 12) h += 12; if (/AM/i.test(t) && h === 12) h = 0;
    return h * 60 + +m[2];
  }
  const mins = ms => { const d = new Date(ms); return d.getHours() * 60 + d.getMinutes(); };
  const fits = (it, t) => t != null && t >= mins(it.from) - 1 && t <= mins(it.to) + 1;

  function scan() {
    if (!seen && document.querySelector('#pane-side, #side')) { seen = true; say({ op: 'in' }); }
    if (!seen && !qr && document.querySelector('canvas')) { qr = true; say({ op: 'qr' }); }
    const rows = [...document.querySelectorAll('#main [data-id]')].filter(isCall);
    for (const it of items) {
      let id = done.get(it.id);
      if (!id) { // ещё не нашли: самое новое сообщение о звонке с подходящим временем, которое никому не отдано
        const used = new Set(done.values());
        const r = rows.filter(x => !used.has(x.dataset.id) && fits(it, rowTime(x))).pop();
        if (!r) continue;
        done.set(it.id, id = r.dataset.id);
      }
      const r = rows.find(x => x.dataset.id === id);
      if (r && !r.querySelector('[data-qoldau]')) put(r, it);
    }
    // для журнала пробы: запись есть, а места для кнопки не нашлось — сколько сообщений о звонках видно
    const lost = items.filter(x => !done.has(x.id) && Date.now() - x.to > 8000).length;
    if (lost && told !== lost) { told = lost; say({ op: 'log', msg: `без кнопки записей: ${lost}; сообщений в чате ${document.querySelectorAll('#main [data-id]').length}, о звонках ${rows.length}` }); }
  }

  const css = `:host{all:initial;display:block;margin:6px 0 2px;font:14px system-ui,"Segoe UI",sans-serif;color:inherit}
    .r{display:flex;align-items:center;gap:10px}
    button{all:unset;display:inline-flex;align-items:center;gap:7px;background:#e7fff7;color:#00473a;font-weight:600;font-size:13.5px;border-radius:16px;padding:6px 13px 6px 11px;cursor:pointer;white-space:nowrap}
    button:hover{background:#cff5e7} button:focus-visible{outline:2px solid #fff}
    svg{width:13px;height:13px;fill:currentColor} input{flex:1;min-width:110px;accent-color:#00a884} span{font-size:12.5px;opacity:.85}`;
  const I = { play: '<svg viewBox="0 0 24 24"><path d="M7 4l14 8-14 8z"/></svg>', pause: '<svg viewBox="0 0 24 24"><path d="M6 4h4v16H6zM14 4h4v16h-4z"/></svg>' };
  const ms = s => Math.floor(s / 60) + ':' + String(Math.floor(s % 60)).padStart(2, '0');

  function put(row, it) {
    // место — внутри зелёного или серого пузыря: поднимаемся от слова «звонок», пока в элементе не окажется и время
    let box = [...row.querySelectorAll('*')].reverse().find(e => CALL.test(e.textContent || '')) || row;
    while (box !== row && box.parentElement && !TIME.test(box.innerText || '')) box = box.parentElement;
    const host = document.createElement('div'); host.dataset.qoldau = it.id;
    const sh = host.attachShadow({ mode: 'closed' });
    sh.innerHTML = `<style>${css}</style><div class="r"><button type="button"></button><input type="range" min="0" max="1000" value="0" aria-label="Место в записи" hidden><span hidden></span></div>`;
    const b = sh.querySelector('button'), pos = sh.querySelector('input'), tm = sh.querySelector('span');
    const draw = () => {
      const a = audio.get(it.id), on = a && !a.paused;
      b.innerHTML = on ? I.pause + 'Пауза' : I.play + 'Слушать';
      if (a) { pos.hidden = tm.hidden = false; const d = a.duration && isFinite(a.duration) ? a.duration : it.sec; pos.value = Math.round(a.currentTime / d * 1000); tm.textContent = ms(a.currentTime) + ' / ' + ms(d); }
    };
    host.draw = draw;
    ['click', 'mousedown', 'mouseup', 'pointerdown', 'keydown', 'dblclick'].forEach(t => host.addEventListener(t, e => e.stopPropagation())); // чтобы WhatsApp не принял нажатие за своё
    b.onclick = () => {
      const a = audio.get(it.id);
      if (!a) { b.textContent = 'Открываю…'; parts.set(it.id, []); say({ op: 'play', id: it.id }); return; }
      a.paused ? a.play() : a.pause();
    };
    pos.oninput = () => { const a = audio.get(it.id); if (a) a.currentTime = pos.value / 1000 * (a.duration || it.sec); };
    draw();
    box.appendChild(host);
    const r = b.getBoundingClientRect();
    say({ op: 'button', id: it.id, X: r.left + r.width / 2, Y: r.top + r.height / 2 });
  }
  const redraw = id => document.querySelectorAll(`[data-qoldau="${id}"]`).forEach(h => h.draw && h.draw());

  self.__qd = {
    items(l) { items = l || []; scan(); },
    part(id, s) { (parts.get(id) || []).push(s); },
    ready(id) {
      const s = (parts.get(id) || []).join(''); parts.delete(id);
      if (!s) { say({ op: 'log', msg: 'запись пустая' }); redraw(id); return; }
      const bin = atob(s), u8 = new Uint8Array(bin.length); for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
      urls.set(id, URL.createObjectURL(new Blob([u8], { type: 'audio/wav' })));
      const a = new Audio(urls.get(id)); audio.set(id, a);
      a.onplaying = () => { for (const [k, x] of audio) if (k !== id) x.pause(); say({ op: 'playing', id }); };
      a.onplay = a.onpause = a.onended = a.ontimeupdate = () => redraw(id);
      a.play().catch(e => { say({ op: 'log', msg: 'не играет: ' + e.name }); redraw(id); });
    }
  };
  let wait = 0;
  const start = () => { new MutationObserver(() => { if (!wait) wait = setTimeout(() => { wait = 0; scan(); }, 250); }).observe(document.documentElement, { childList: true, subtree: true }); setInterval(scan, 3000); scan(); };
  document.documentElement ? start() : addEventListener('DOMContentLoaded', start);
})();
