'use strict';
// Праздничное оформление ко Дню Независимости (16 Желтоқсан). Само включается 15–17 декабря и само уходит.
// Тёмно-синий фон, золото и цвета флага; вверху значок праздника, на «Ленте» и «Сводке» — поздравление.
// Каждый может выключить его у себя: кнопка «Оформление» → «Праздничное: 16 Желтоқсан» (хранится на этом компьютере, до следующего года).
// Фото ночной Астаны с Байтереком и флаг — с Wikimedia Commons, свободные лицензии: web/fest/CREDITS.txt.
// Автора фото по лицензии CC BY-SA нужно указывать: он во всплывающей подсказке на поздравлении (наводишь мышку) и в CREDITS.txt.

const FEST = { from: '12-15', to: '12-17', year: 1991 };
const FEST_DAYS = ['жексенбі', 'дүйсенбі', 'сейсенбі', 'сәрсенбі', 'бейсенбі', 'жұма', 'сенбі'];
const FEST_FLAG = 'fest/flag-kz.svg';

function festDay(d = new Date()) {
  const md = String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
  return md >= FEST.from && md <= FEST.to;
}
function festOff() { try { return localStorage.getItem('qoldau-fest-off') === String(new Date().getFullYear()); } catch (e) { return false; } }
function festOn() { return festDay() && !festOff() && !(typeof nyOn === 'function' && nyOn()); } // Новый год важнее
function setFestOff(off) {
  try { if (off) localStorage.setItem('qoldau-fest-off', String(new Date().getFullYear())); else localStorage.removeItem('qoldau-fest-off'); } catch (e) { }
  applyFest();
  if (S.me) render();
}

// орнамент «қошқар мүйіз» для золотых каёмок (рамка 40×40)
const FEST_ORN = '<path d="M20 37V21M13 37H27M20 21C20 11 30 7 34 13C37 18 32 23 28 20C26 18 28 15 30 16M20 21C20 11 10 7 6 13C3 18 8 23 12 20C14 18 12 15 10 16" fill="none" stroke="#E5B64B" stroke-width="2" stroke-linecap="round"/>';

function festBadge() {
  if (!festOn()) return '';
  return `<div class="festbadge" title="16 Желтоқсан — Қазақстан Республикасының Тәуелсіздік күні">
    <img class="fb-flag" src="${FEST_FLAG}" alt="Флаг Казахстана"><b>16</b>
    <span class="fb-t"><i>ЖЕЛТОҚСАН</i><small>ТӘУЕЛСІЗДІК КҮНІ</small></span></div>`;
}

function festHero() {
  if (!festOn() || !['feed', 'summary'].includes(S.view)) return '';
  const d = new Date();
  return `<div class="festwrap"><section class="festhero" aria-label="Тәуелсіздік күні" title="Фото: Matti Blume, CC BY-SA 4.0, Wikimedia Commons">
    <img class="fh-flag" src="${FEST_FLAG}" alt="Флаг Казахстана">
    <div class="fh-text"><h2><span class="fh-orn"></span><span class="g">16 Желтоқсан —</span> Қазақстан Республикасының Тәуелсіздік күні!</h2>
      <p>Тәуелсіздікке ${d.getFullYear() - FEST.year} жыл! Мерекеңіз құтты болсын! · С Днём Независимости Республики Казахстан!</p>
      <p class="fh-date">${FEST_DAYS[d.getDay()]}, ${d.getDate()} желтоқсан</p></div></section></div>`;
}

// строка поздравления на экране входа
function festLogin() {
  return festOn() ? `<div class="festlogin"><img src="${FEST_FLAG}" alt="Флаг Казахстана"><span><b>16 Желтоқсан</b> — Тәуелсіздік күні құтты болсын!</span></div>` : '';
}

function applyFest() {
  const on = festOn(), root = document.documentElement;
  root.classList.toggle('fest', on);
  if (on && !root.style.getPropertyValue('--fest-orn')) {
    const url = svg => `url("data:image/svg+xml,${encodeURIComponent(svg)}")`;
    root.style.setProperty('--fest-orn', url(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40">${FEST_ORN}</svg>`));
    root.style.setProperty('--fest-band', url(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 20"><g transform="scale(.5)">${FEST_ORN}</g><g transform="translate(20 0) scale(.5)">${FEST_ORN}</g></svg>`));
  }
}
applyFest();
// праздник может начаться или закончиться, пока программа открыта: раз в 10 минут проверяем дату
setInterval(() => { if (document.documentElement.classList.contains('fest') !== festOn()) { applyFest(); if (S.me) render(); } }, 600000);
