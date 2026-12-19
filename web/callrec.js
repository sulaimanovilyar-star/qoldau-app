'use strict';
// Звонки продажника (Илияр, 19.12.2026). Записывает программа для Windows (wacalls_windows.go), здесь — всё остальное:
// полоска «Идёт запись», отправка готовой записи на сервер (salescalls.go) и проигрывание, когда нажали «Слушать» в чате.

const CR = { uid: 0, busy: false, items: [], au: null, id: 0, timer: 0, retry: 0, rec: false, gap: false, pend: [], again: false };
const crOn = () => hasWeb() && !!S.me && !S.me.as_by && !!S.meta.calls_rec && !hostOld();

// crProfile: вошёл другой человек, или директор включил / выключил запись (зовёт webProfile, app.js)
function crProfile() {
  const user = crOn() ? S.me.id : 0;
  webCall({ op: 'calls', user });
  if (CR.uid !== user) { CR.uid = user; CR.items = []; CR.rec = CR.gap = false; CR.pend = []; crStop(); crPill(false); if (user) run(crItems)(); }
}

// список своих записей: по нему программа ставит «Слушать» на сообщения о звонках
async function crItems() {
  if (!crOn()) return;
  CR.items = await api('GET', '/api/my/calls');
  crPush();
  if (S.view === 'leads' && $('#mlCard')) mlCalls();
}

// Чтобы сообщение о звонке не взяло чужую запись: hold — звонок идёт или только что кончился, кнопки пока не ставим;
// id 0 — запись ещё едет на сервер: её сообщение занято, кнопка встанет, когда запись дойдёт
const crPush = () => webCall({ op: 'callItems', js: { hold: CR.rec || CR.gap, list: [...CR.pend.map(x => ({ id: 0, from: x.at, to: x.at + x.sec * 1000, msg: '', phone: x.phone, sure: x.sure })).reverse(), ...CR.items.map(x => ({ id: x.id, from: x.from, to: x.to, sec: x.sec, msg: x.msg, phone: x.phone, sure: x.sure }))] } });

function crPill(on) {
  clearInterval(CR.timer); $$('.recpill').forEach(x => x.remove());
  if (!on) return;
  const el = document.createElement('div'), t0 = Date.now(); el.className = 'recpill'; el.setAttribute('role', 'status');
  const draw = () => { const s = Math.floor((Date.now() - t0) / 1000); el.innerHTML = `<i></i><span>Идёт запись звонка</span><b>${Math.floor(s / 60)}:${pad(s % 60)}</b>`; };
  draw(); CR.timer = setInterval(draw, 1000); document.body.appendChild(el);
}

// таймер «Без звонка» (salesidle.go): пока идёт разговор, сервер об этом знает
const crLive = () => api('POST', '/api/my/calls/live', { on: CR.rec }).then(setStatus).catch(() => { });
setInterval(() => { if (CR.rec && crOn()) crLive(); }, 45000);

// события от программы
window.crEvent = ev => {
  if (!crOn()) return;
  if (ev.call === 'rec') {
    if (ev.on && CR.au) CR.au.pause(); // позвонил — прослушивание останавливается
    CR.gap = !ev.on; CR.rec = !!ev.on; // кончился — запись сейчас придёт событием pending
    crPush(); crPill(ev.on); crLive();
    if (ev.error) toast('Этот звонок записался не полностью', true);
  }
  if (ev.call === 'pending') { CR.gap = false; CR.pend = ev.list; crPush(); crSend(ev.list); }
  if (ev.call === 'match') run(async () => { await api('POST', `/api/my/calls/${ev.id}/match`, { msg: ev.msg, phone: ev.phone }); await crItems(); })();
  if (ev.call === 'play') crPlay(ev.id);
  if (ev.call === 'seek' && CR.au && CR.id === ev.id && CR.au.duration) CR.au.currentTime = ev.at * CR.au.duration;
};

// записи, которые ждут на этом компьютере: по одной на сервер. Нет связи — попробуем через минуту
async function crSend(list) {
  if (CR.busy) { CR.again = true; return; } // закончился ещё один звонок, пока отправляется прошлый: возьмём его следом
  if (!list.length) return;
  CR.busy = true; clearTimeout(CR.retry);
  const me = S.me.id; let left = false;
  try {
    for (const m of list) {
      if (!crOn() || S.me.id !== me || m.user !== me) return;
      const parts = []; let got = 0;
      while (got < m.size) {
        const s = await window.qoldauCallTake(m.uid, got); if (!s) break;
        const bin = atob(s), u8 = new Uint8Array(bin.length); for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
        parts.push(u8); got += u8.length;
      }
      if (got !== m.size || !m.size) continue; // файл не прочитался — останется на компьютере
      const q = new URLSearchParams({ uid: m.uid, at: m.at, sec: m.sec, mic: m.mic, far: m.far, phone: m.phone, sure: m.sure ? 1 : 0 });
      const r = await fetch('/api/my/calls?' + q, { method: 'POST', headers: { 'X-Qoldau': '1', 'Content-Type': m.mime }, body: new Blob(parts) }).catch(() => null);
      if (r && r.ok) { CR.pend = CR.pend.filter(x => x.uid !== m.uid); await window.qoldauCallDone(m.uid); await crItems().catch(() => { }); } else left = true;
    }
  } finally {
    CR.busy = false;
    if (CR.again) { CR.again = false; crProfile(); }
    else if (left) CR.retry = setTimeout(crProfile, 60000);
  }
}

// «Слушать»: звук играет здесь, в окне Qoldau; кнопке в чате сообщаем, что происходит
function crState() {
  const a = CR.au;
  webCall({ op: 'callState', js: a ? { id: CR.id, on: !a.paused && !a.ended, t: a.currentTime, d: isFinite(a.duration) ? a.duration : 0 } : {} });
  $$('[data-crplay]').forEach(b => { const on = a && CR.id === +b.dataset.crplay && !a.paused; b.innerHTML = crIcon(on); b.setAttribute('aria-label', on ? 'Пауза' : 'Слушать'); });
}
const crIcon = on => `<svg viewBox="0 0 24 24" width="13" height="13" fill="currentColor" aria-hidden="true"><path d="${on ? 'M6 4h4v16H6zM14 4h4v16h-4z' : 'M7 4l14 8-14 8z'}"/></svg>`;
function crStop() { if (CR.au) { CR.au.pause(); CR.au.removeAttribute('src'); CR.au = null; CR.id = 0; crState(); } }
function crPlay(id) {
  if (CR.au && CR.id === id) { CR.au.paused ? CR.au.play().catch(() => { }) : CR.au.pause(); return; }
  crStop();
  const a = CR.au = new Audio(`/api/calls/${id}/audio`); CR.id = id;
  let last = 0;
  a.onplay = a.onpause = a.onended = a.onloadedmetadata = crState;
  a.ontimeupdate = () => { if (Date.now() - last > 300) { last = Date.now(); crState(); } };
  a.onerror = () => { if (CR.au === a) { crStop(); toast('Запись не открылась. Проверь связь с сервером', true); } };
  a.play().catch(e => { if (CR.au === a && e.name === 'NotAllowedError') { crState(); toast('Нажми «Слушать» ещё раз'); } });
}

// запасной вариант в карточке клиента: запись есть, а сообщение о звонке в чате не нашлось (WhatsApp поменял страницу)
function mlCalls() {
  const el = $('#mlCard'), l = mlF().lead; if (!el || !l) return;
  $$('.ml-calls', el).forEach(x => x.remove());
  const p = mlDigits(l.phone), list = CR.items.filter(x => !x.msg && x.phone === p && Date.now() - x.to > 15000);
  if (!list.length) return;
  const b = document.createElement('div'); b.className = 'ml-box ml-calls';
  b.innerHTML = `<h3>Разговоры</h3>${list.slice(0, 20).map(x => `<div class="ml-cl"><button class="cl-play" data-crplay="${x.id}" aria-label="Слушать">${crIcon(CR.au && CR.id === x.id && !CR.au.paused)}</button><span>${mlWhen(x.at)}</span><span class="sub">${Math.floor(x.sec / 60)}:${pad(x.sec % 60)}</span></div>`).join('')}`;
  el.appendChild(b);
  $$('[data-crplay]', b).forEach(x => x.onclick = () => crPlay(+x.dataset.crplay));
}
