'use strict';
// Кнопка «Ошибка» в верхней строке: программа делает снимок экрана, сотрудник пишет, что случилось,
// и всё приходит администратору личным сообщением в «Сообщения» (bugreport.go).

// снимок: в окне программы Qoldau — точный снимок окна (app_windows.go), в браузере — копия страницы
async function bugShot() {
  try {
    if (window.qoldauShot) { const s = await window.qoldauShot(); if (s) return s; }
  } catch (e) { }
  try { return await bugPageShot(); } catch (e) { return ''; }
}

// копия видимой части страницы через SVG: стили, введённые значения и картинки переносятся в копию
async function bugPageShot() {
  const W = innerWidth, H = innerHeight;
  let css = '';
  for (const s of document.styleSheets) { try { for (const r of s.cssRules) css += r.cssText + '\n'; } catch (e) { } }
  const body = document.body.cloneNode(true);
  const pairs = (sel) => [document.body.querySelectorAll(sel), body.querySelectorAll(sel)];
  const [fa, fb] = pairs('input,textarea,select');
  fa.forEach((el, i) => {
    const c = fb[i]; if (!c) return;
    if (el.type === 'password' || el.type === 'file') c.setAttribute('value', '');
    else if (el.type === 'checkbox' || el.type === 'radio') el.checked ? c.setAttribute('checked', '') : c.removeAttribute('checked');
    else if (el.tagName === 'SELECT') [...c.options].forEach((o, j) => j === el.selectedIndex ? o.setAttribute('selected', '') : o.removeAttribute('selected'));
    else if (el.tagName === 'TEXTAREA') c.textContent = el.value;
    else c.setAttribute('value', el.value);
  });
  const [ia, ib] = pairs('img');
  ia.forEach((im, i) => {
    try {
      const cv = document.createElement('canvas'); cv.width = im.naturalWidth; cv.height = im.naturalHeight;
      cv.getContext('2d').drawImage(im, 0, 0); ib[i].setAttribute('src', cv.toDataURL());
    } catch (e) { ib[i].removeAttribute('src'); }
  });
  const [ca, cb] = pairs('canvas');
  ca.forEach((c, i) => { try { const im = document.createElement('img'); im.src = c.toDataURL(); im.style.cssText = c.style.cssText; im.width = c.width; im.height = c.height; cb[i].replaceWith(im); } catch (e) { } });
  body.querySelectorAll('script,iframe,video,object,embed,.toast').forEach(n => n.remove());
  // прокрутка: меню и верхняя строка стоят на месте, сдвигаем только содержимое
  const main = body.querySelector('#main'); if (main && scrollY) main.style.marginTop = -scrollY + 'px';
  const attrs = [...document.documentElement.attributes].map(a => ` ${a.name}="${esc(a.value)}"`).join('');
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${H}"${attrs}><style><![CDATA[${css.replace(/]]>/g, '')}]]></style>`
    + `<foreignObject x="0" y="0" width="${W}" height="${H}">${new XMLSerializer().serializeToString(body)}</foreignObject></svg>`;
  const img = new Image();
  img.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
  await img.decode();
  const cv = document.createElement('canvas'); cv.width = W; cv.height = H;
  const g = cv.getContext('2d');
  g.fillStyle = getComputedStyle(document.body).backgroundColor || '#fff'; g.fillRect(0, 0, W, H);
  g.drawImage(img, 0, 0);
  return cv.toDataURL('image/png');
}

// data:-ссылка → файл (fetch(data:) запрещён защитой страницы, поэтому разбираем сами)
function bugBlob(url) {
  const [head, b64] = url.split(','), bin = atob(b64), a = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) a[i] = bin.charCodeAt(i);
  return new Blob([a], { type: head.slice(5).split(';')[0] || 'image/png' });
}

async function bugReportDialog() {
  const where = ($('.top .crumb') || {}).textContent || '';
  let shot = await bugShot(); // снимаем до того, как откроется окно
  modal(`<h2>Сообщить об ошибке</h2>
    <p class="sub">Опиши, что ты делал и что пошло не так. Снимок экрана приложится сам — его и описание получит администратор в «Сообщениях».</p>
    <form id="bgF" style="display:grid;gap:10px">
      <label class="f">Что случилось? *<textarea name="text" rows="4" required placeholder="Например: нажал «Сохранить» в паспорте, а программа написала «Ошибка»"></textarea></label>
      <div id="bgShot"></div>
      <p class="sub" style="margin:0">Свой снимок тоже можно: нажми Win+Shift+S, выдели нужное и вставь сюда Ctrl+V.</p>
      <div class="row"><button class="btn p" id="bgGo">Отправить</button><button type="button" class="btn" data-close>Отмена</button></div>
    </form>`, (el, close) => {
    const draw = () => {
      $('#bgShot', el).innerHTML = shot
        ? `<label class="row sub" style="gap:6px"><input type="checkbox" id="bgUse" checked> приложить снимок экрана</label>
           <img src="${shot}" alt="Снимок экрана" style="display:block;max-width:100%;max-height:240px;margin-top:6px;border:1px solid var(--line);border-radius:8px">`
        : '<p class="sub">Снимок экрана не получился — можно вставить свой (Ctrl+V).</p>';
    };
    draw();
    // вставка своего снимка из буфера обмена
    el.addEventListener('paste', e => {
      const it = [...(e.clipboardData || {}).items || []].find(x => x.type.startsWith('image/'));
      if (!it) return;
      e.preventDefault();
      const fr = new FileReader(); fr.onload = () => { shot = fr.result; draw(); toast('Снимок вставлен'); }; fr.readAsDataURL(it.getAsFile());
    });
    $('textarea', el).focus();
    $('#bgF', el).onsubmit = run(async e => {
      e.preventDefault();
      const text = e.target.text.value.trim();
      if (!text) throw new Error('Опиши, что случилось');
      $('#bgGo', el).disabled = true;
      try {
        const files = [];
        if (shot && $('#bgUse', el) && $('#bgUse', el).checked) {
          const blob = bugBlob(shot);
          const ext = blob.type === 'image/jpeg' ? 'jpg' : 'png';
          const f = await tkUpload(new File([blob], `oshibka-${today()}.${ext}`, { type: blob.type || 'image/png' }));
          files.push(f.id);
        }
        const r = await api('POST', '/api/bugreport', { text, view: where, files });
        close(); toast(`Отправлено: ${r.to} получит в «Сообщениях»`);
      } finally { const b = $('#bgGo', el); if (b) b.disabled = false; }
    });
  });
}
