'use strict';
// Задачи, лента и сообщения (перенос из Бугмашины; сервер — tasks.go, feed.go, messages.go).
// Подключается после app.js и пользуется его помощниками: api, modal, run, toast, esc, fd, fdt, $, $$,
// plural, fullRole, setBadge, openStudent. Каждый видит только своё, директор и администратор — всё.
// Ничего не уходит наружу: ни почты, ни Telegram, ни WhatsApp. Файлы смотрятся внутри программы.

(function tkStyle() {
  const st = document.createElement('style');
  st.textContent = `
.tk-list{display:grid;gap:10px}
.tkq{display:flex;gap:8px;flex-wrap:wrap;align-items:center;padding:12px;margin-bottom:16px;background:var(--win);border-radius:14px;box-shadow:var(--sh)}
.tkq input[name=title]{flex:1 1 280px;min-width:0}
.tkq select{flex:0 1 220px;width:auto}
.tkq-due{display:flex;align-items:center;gap:6px;color:var(--mut);font-size:13px}.tkq-due input{width:auto}
.tk-fl{margin-bottom:10px;align-items:center}.tk-fl input[type=search]{max-width:240px;margin-left:auto}
.tkl{display:flex;flex-direction:column;background:var(--win);border-radius:14px;box-shadow:var(--sh);overflow:hidden}
.tkr{display:grid;grid-template-columns:minmax(0,1fr) auto auto auto;gap:14px;align-items:center;padding:12px 16px;border-bottom:1px solid var(--line);cursor:pointer}
.tkr:last-child{border-bottom:0}
.tkr:hover{background:var(--pan)}.tkr:focus-visible{outline:2px solid var(--acc);outline-offset:-2px}
.tkr.od{box-shadow:inset 3px 0 var(--bad)}
.tkr.closed .tkr-t{color:var(--mut);text-decoration:line-through}
.tkr-t{font-weight:600;overflow-wrap:anywhere}
.tkr-who{display:flex;align-items:center;gap:6px;flex-wrap:wrap;margin-top:4px;font-size:13px;color:var(--mut)}
.tkr-who b{color:var(--ink);font-weight:600}.tkr-arr{color:var(--mut)}
.av.sm{width:20px;height:20px;font-size:9px}
.tkr-due{font-size:13px;color:var(--mut);white-space:nowrap}.tkr-due.bad{color:var(--bad);font-weight:600}
.tkr-acts:empty{display:none}
.empty{padding:28px 16px;text-align:center;color:var(--mut)}
@media (max-width:700px){.tkr{grid-template-columns:minmax(0,1fr) auto;gap:6px 10px}.tkr-due{grid-column:1}.tkr-acts{grid-column:1/-1}.tkq select,.tkq-due,.tkq-due input{flex:1 1 100%}.tk-fl input[type=search]{max-width:none;margin-left:0}}
.tk{border:1px solid var(--line);background:var(--win);border-radius:var(--r);padding:12px 14px}
.tk.od{border-color:var(--bad);background:var(--badb)}
.tk.closed{opacity:.75}
.tk h3{font-size:16px;margin:6px 0 0;cursor:pointer}
.tk h3:hover{color:var(--acct)}
.tk-body{white-space:pre-wrap;margin-top:4px}
.tk-meta{display:flex;flex-wrap:wrap;gap:4px 16px;color:var(--mut);font-size:13px;margin-top:8px}
.tk-meta .bad{color:var(--bad);font-weight:600}
.tk-acts{display:flex;gap:6px;flex-wrap:wrap;margin-top:10px}
.tk-res{margin-top:8px;padding:6px 10px;background:var(--okb);border-radius:8px;white-space:pre-wrap}
.tk-log{border-left:2px solid var(--line);padding-left:10px;margin-top:8px}
.tk-log div{padding:3px 0}
.tk-contact{border:1px solid var(--bad);border-radius:var(--r);padding:10px 14px;margin-bottom:12px;background:var(--win)}
.tk-tabs{display:flex;gap:6px;flex-wrap:wrap;margin-bottom:10px}
.tk-tabs button{border:1px solid var(--line);background:var(--win);border-radius:8px;padding:7px 14px;cursor:pointer}
.tk-tabs button.on{background:var(--acc2);border-color:var(--acc);color:var(--acct);font-weight:600}
.fe-post{background:var(--win);border-radius:16px;padding:14px 16px 10px;margin-bottom:14px;box-shadow:var(--sh);max-width:760px}
.fe-post.imp{box-shadow:inset 4px 0 0 var(--bad),var(--sh)}
.fe-post.pin{box-shadow:inset 0 3px 0 var(--acc),var(--sh)}
.fe-post.ev{background:var(--pan);box-shadow:none;padding-bottom:12px}
.fe-head{display:flex;gap:10px;align-items:center}
.fe-ava{width:42px;height:42px;flex:none;border:0;padding:0;border-radius:50%;background:var(--acc2);color:var(--acct);display:grid;place-items:center;font:700 15px/1 inherit;cursor:pointer}
span.fe-ava{cursor:default}
.fe-ava.sm{width:32px;height:32px;font-size:12px}
.fe-ava.ev{background:var(--trk);color:var(--mut)}
.fe-name{color:var(--ink);font-weight:700;text-decoration:none}
.fe-name:hover{text-decoration:underline}
.fe-act{display:inline-flex;align-items:center;justify-content:center;gap:6px;flex:1;border:0;background:none;border-radius:10px;padding:8px 10px;color:var(--mut);font:600 13.5px/1 inherit;cursor:pointer;white-space:nowrap}
.fe-act:hover{background:var(--pan);color:var(--ink)}
.fe-act.on{color:var(--acc);background:var(--acc2)}
.fe-head .fe-act{flex:none;font-size:18px;padding:6px 10px}
.fe-acts{display:flex;gap:4px;margin-top:6px;padding-top:4px;border-top:1px solid var(--line)}
.fe-acts .fe-act:last-child{flex:none}
.fe-sum{display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-top:10px;color:var(--mut);font-size:13px}
.fe-emo1{border:0;background:var(--pan);border-radius:999px;padding:2px 9px;cursor:pointer;font-size:13px}
.fe-emo1.on{background:var(--acc2);color:var(--acct)}
.fe-cms{margin-top:6px}
.fe-cmb{flex:1;min-width:0}
.fe-bub{display:inline-block;max-width:100%;background:var(--pan);border-radius:14px;padding:7px 12px}
.fe-bub p{margin:2px 0 0}
.fe-new{max-width:760px;border-radius:16px}
/* «Лента» на широком экране: справа колонка с задачами и быстрыми действиями — без пустого места */
.fe-grid{display:grid;grid-template-columns:minmax(0,3fr) minmax(300px,1fr);gap:22px;align-items:start}
.fe-col .fe-post,.fe-col .fe-new{max-width:none}
.fe-side{position:sticky;top:12px;display:grid;gap:14px;min-width:0}
.fe-sbox{margin:0;min-width:0;overflow:hidden}
.fe-sbox h3{margin:0 0 8px;font-size:15px}
.fe-sitem{display:flex;gap:8px;align-items:center;width:100%;border:0;background:none;padding:7px 6px;border-radius:8px;text-align:left;color:var(--ink);cursor:pointer;font:inherit}
.fe-sitem:hover{background:var(--pan)}
.fe-sitem .tt{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.fe-sitem .ava{width:28px;height:28px;flex:none;border-radius:50%;background:var(--acc2);color:var(--acct);display:grid;place-items:center;font-weight:700;font-size:11px;overflow:hidden}
.fe-quick{display:grid;gap:8px}
.fe-sbox .btn.sm{margin-top:6px}
@media (max-width:1150px){.fe-grid{grid-template-columns:minmax(0,1fr)}.fe-side{display:none}}
.fe-newrow{display:flex;gap:10px;align-items:flex-start}
.fe-newrow textarea{flex:1;min-height:56px;border:1px solid var(--fld);background:var(--pan);border-radius:14px;padding:10px 14px;resize:vertical}
.fe-newbar{margin-top:10px;align-items:center}
@media (max-width:600px){.fe-act span{display:none}.fe-act{padding:9px 6px}}
.fe-head .t{flex:1;min-width:0}
.fe-body{white-space:pre-wrap;word-wrap:break-word;margin-top:8px}
.fe-ment{color:var(--acct);font-weight:600}
.fe-quote{border-left:3px solid var(--line);padding:6px 10px;margin-top:8px;background:var(--pan);border-radius:6px}
.fe-files{display:flex;gap:6px;flex-wrap:wrap;margin-top:8px}
.fe-file{border:1px solid var(--line);background:var(--pan);border-radius:8px;padding:5px 10px;cursor:pointer;font-size:13px;max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.fe-file:hover{border-color:var(--acc)}
.fe-bar{display:flex;gap:6px;flex-wrap:wrap;align-items:center;margin-top:10px}
.fe-like.on{color:var(--acct);border-color:var(--acc);background:var(--accb,var(--pan));font-weight:700}
.fe-imgs{display:flex;gap:8px;flex-wrap:wrap;margin-top:8px}
.fe-imgs img{max-width:min(100%,420px);max-height:360px;border-radius:10px;border:1px solid var(--line);cursor:zoom-in;object-fit:cover;background:var(--pan)}
.fe-vids{display:flex;flex-direction:column;gap:10px;margin-top:8px}
.fe-vid{position:relative;max-width:min(100%,720px)}
.fe-vid video{display:block;width:100%;aspect-ratio:16/9;max-height:70vh;border-radius:10px;background:#000;object-fit:contain}
.fe-vid video:focus-visible{outline:2px solid var(--acc);outline-offset:2px}
.fe-vid .fe-play{position:absolute;left:50%;top:calc(50% - 28px);transform:translate(-50%,-50%);width:68px;height:48px;border-radius:14px;background:rgba(0,0,0,.72);pointer-events:none;display:grid;place-items:center;transition:opacity .15s}
.fe-vid .fe-play::before{content:'';border-left:20px solid #fff;border-top:12px solid transparent;border-bottom:12px solid transparent;margin-left:5px}
.fe-vid.playing .fe-play{opacity:0}
.fe-vid .wm{position:absolute;left:0;right:0;top:0;bottom:56px;pointer-events:none;background-repeat:repeat;opacity:.9;border-radius:10px 10px 0 0}
.fe-vid .sub{display:block;margin-top:4px;font-size:12px}
.fe-cm{display:flex;gap:8px;align-items:flex-start;margin-top:8px}
.fe-cm.reply{margin-left:40px}
.fe-cm p{margin:2px 0 0;white-space:pre-wrap;word-wrap:break-word}
.fe-cf{display:flex;gap:8px;margin-top:10px;align-items:center}
.fe-cf input{flex:1;border:0;background:var(--pan);border-radius:999px;padding:9px 14px}
.fe-ack{margin-top:8px;padding:6px 10px;border-radius:8px;background:var(--warnb);font-size:13px}
.fe-chips{display:flex;gap:6px;flex-wrap:wrap;margin-top:6px}
.fe-chip{border:1px solid var(--line);border-radius:12px;padding:2px 8px;font-size:12px;background:var(--pan)}
.fe-chip button{all:unset;cursor:pointer;margin-left:4px;color:var(--mut)}
.ms{display:grid;grid-template-columns:300px minmax(0,1fr);height:calc(100vh - 150px);min-height:440px;border:1px solid var(--line);border-radius:var(--r);background:var(--win);overflow:hidden}
.ms-side{border-right:1px solid var(--line);overflow-y:auto;display:flex;flex-direction:column}
.ms-side .srch{padding:8px;border-bottom:1px solid var(--line)}
.ms-srch{display:flex;gap:6px;align-items:center}.ms-srch input{flex:1;min-width:0}.ms-srch .btn{white-space:nowrap}
.ms-newl{max-height:55vh;overflow-y:auto;border:1px solid var(--line);border-radius:10px}.ms-newl .ms-it:last-child{border-bottom:0}
.ms-sec{padding:10px 12px 4px;font-size:12px;color:var(--mut);text-transform:uppercase;letter-spacing:.04em}
.ms-it{all:unset;box-sizing:border-box;display:flex;gap:8px;align-items:center;width:100%;padding:9px 12px;border-bottom:1px solid var(--line);cursor:pointer}
.ms-it:hover{background:var(--pan)}
.ms-it.on{background:var(--acc2)}
.ms-it .t{flex:1;min-width:0}
.ms-it .t b,.ms-it .t i,.ms-it .t span{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ms-it .t span{font-size:12px;color:var(--mut)}
.ms-it .t i{font-style:normal;font-size:12.5px;color:var(--acct)}
.ms-it .t b.u{font-weight:700}
.ms-main{display:flex;flex-direction:column;min-height:0}
.ms-head{display:flex;gap:8px;align-items:center;padding:9px 14px;border-bottom:1px solid var(--line)}
.ms-head .t{flex:1;min-width:0;font-weight:600}
.ms-prof{border:0;background:none;padding:0;font:inherit;color:inherit;cursor:pointer;text-align:left}
.ms-prof:hover{text-decoration:underline}
.ms-msgs{flex:1;overflow-y:auto;padding:12px 14px;display:flex;flex-direction:column;gap:6px;background:var(--bg)}
.ms-b{max-width:74%;padding:8px 12px;border-radius:16px 16px 16px 4px;background:var(--win);box-shadow:var(--sh);word-wrap:break-word;align-self:flex-start;position:relative}
.ms-b.me{align-self:flex-end;background:var(--acc2);border-radius:16px 16px 4px 16px;box-shadow:none}
.ms-b.imp{border-color:var(--bad);background:var(--badb)}
.ms-b.del{font-style:italic;color:var(--mut)}
.ms-b .who{font-size:12px;font-weight:600;color:var(--acct);margin-bottom:2px}
.ms-t{white-space:pre-wrap}
.ms-b .tm{font-size:11px;color:var(--mut);text-align:right;margin-top:2px}
.ms-b .x{all:unset;cursor:pointer;position:absolute;top:2px;right:6px;font-size:12px;color:var(--mut);display:none}
.ms-b:hover .x{display:block}
.ms-day{align-self:center;font-size:12px;color:var(--mut);padding:4px 0}
.ms-form{border-top:1px solid var(--line);padding:8px}
.ms-form .row{align-items:flex-end;flex-wrap:nowrap}
.ms-form textarea{resize:none;height:46px;min-height:46px;flex:1;border:1px solid var(--fld);background:var(--pan);border-radius:22px;padding:12px 16px}
.ms-form .row{align-items:center;gap:8px}
.ms-ic{width:44px;height:44px;padding:0;border:0;border-radius:50%;display:grid;place-items:center;font-size:20px;background:var(--pan);cursor:pointer}
.ms-ic:hover{background:var(--trk)}
.ms-chips{display:flex;gap:8px;flex-wrap:wrap;margin-bottom:6px}
.ms-chips:empty{display:none}
.ms-thumb{position:relative;width:84px;height:84px;border-radius:12px;overflow:hidden;background:var(--pan)}
.ms-thumb img{width:100%;height:100%;object-fit:cover}
.ms-thumb i{position:absolute;inset:0;display:grid;place-items:center;background:rgba(0,0,0,.45);color:#fff;font-style:normal;font-weight:700}
.ms-thumb button{position:absolute;top:4px;right:4px;width:22px;height:22px;border:0;border-radius:50%;background:rgba(0,0,0,.6);color:#fff;cursor:pointer;font-size:12px;line-height:1}
.ms-rec{display:flex;gap:10px;align-items:center;padding:6px 4px}
.ms-rec[hidden],#msRow[hidden]{display:none}
.ms-rec .sub{flex:1}
.ms-recdot{width:12px;height:12px;border-radius:50%;background:var(--bad);animation:livepulse 1.2s ease-in-out infinite}
.ms-imgs{display:grid;gap:4px;margin:2px 0 4px;max-width:340px}
.ms-imgs.many{grid-template-columns:1fr 1fr}
.ms-imgs img{width:100%;max-height:340px;object-fit:cover;border-radius:10px;cursor:zoom-in;background:var(--pan)}
.ms-imgs.many img{height:150px}
.ms-vid{width:100%;max-width:340px;max-height:300px;border-radius:10px;background:#000;margin:2px 0 4px}
.ms-voice{display:flex;align-items:center;gap:6px;margin:2px 0}
.ms-voice audio{height:36px;max-width:260px}
.ms-empty{flex:1;display:grid;place-items:center;color:var(--mut)}
@media (max-width:900px){.ms{grid-template-columns:1fr;height:auto}.ms-side{max-height:260px}.ms-msgs{min-height:320px}}
`;
  document.head.appendChild(st);
})();

// ---------- общие помощники ----------
const tkIsDir = () => fullRole(S.me.role);
const tkAgo = s => {
  if (!s) return '';
  const t = new Date(s.replace(' ', 'T')), m = Math.floor((Date.now() - t) / 60000);
  if (m < 1) return 'только что';
  if (m < 60) return `${m} мин назад`;
  if (m < 24 * 60 && t.getDate() === new Date().getDate()) return 'сегодня в ' + s.slice(11, 16);
  return fdt(s);
};
// «осталось 3 дня» / «просрочено 2 часа»
function tkSpan(ms) {
  const min = Math.max(1, Math.round(ms / 60000));
  if (min < 60) return T(`${min} мин`);
  const h = Math.round(min / 60);
  if (h < 48) return T(`${h} ${plural(h, 'час', 'часа', 'часов')}`);
  const d = Math.round(h / 24);
  return T(`${d} ${plural(d, 'день', 'дня', 'дней')}`);
}
function tkDue(t) {
  if (!t.due) return 'без срока';
  const at = `${fd(t.due)} ${t.due.slice(11, 16)}`;
  if (!t.open) return 'срок ' + at;
  const diff = new Date(t.due.replace(' ', 'T')) - Date.now();
  return diff < 0 ? `${T('просрочено')} ${tkSpan(-diff)} (${T('срок')} ${at})` : `${T('срок')} ${at}, ${T('осталось')} ${tkSpan(diff)}`;
}
const TK_ALLOWED = /\.(pdf|jpe?g|png|webp|gif|mp4|mov|webm)$/i;
const TK_MAX = 100 * 1024 * 1024;
const tkSize = n => n > 1048576 ? (n / 1048576).toFixed(1) + ' МБ' : Math.max(1, Math.round(n / 1024)) + ' КБ';
const tkFileIcon = k => ic(k === 'image' ? 'image' : k === 'video' ? 'video' : 'file');
const tkFiles = files => files && files.length ? `<div class="fe-files">${files.map(f => `<button class="fe-file" data-file='${esc(JSON.stringify(f))}' title="Открыть в программе">${tkFileIcon(f.kind)} ${esc(f.name)} <span class="sub">${tkSize(f.size)}</span></button>`).join('')}</div>` : '';
function tkBindFiles(root) { $$('[data-file]', root).forEach(b => b.onclick = e => { e.preventDefault(); tkViewFile(JSON.parse(b.dataset.file)); }); feVideoMarks(root || document); }

// загрузка файла в зашифрованное хранилище (прикрепится к сообщению или записи при отправке)
function tkUpload(file, onProgress) {
  return new Promise((res, rej) => {
    if (!TK_ALLOWED.test(file.name)) return rej(new Error(`${file.name}: можно только PDF, фото (JPG, PNG) и видео (MP4)`));
    if (file.size > TK_MAX) return rej(new Error(`${file.name}: файл больше 100 МБ`));
    const fdata = new FormData();
    fdata.append('file', file);
    const x = new XMLHttpRequest();
    x.open('POST', '/api/attachments');
    x.setRequestHeader('X-Qoldau', '1');
    x.upload.onprogress = e => e.lengthComputable && onProgress && onProgress(Math.round(e.loaded / e.total * 100));
    uploading++; // пока идёт загрузка, страница не перезагрузится ради новой версии (app.js)
    x.onloadend = () => { uploading--; };
    x.onload = () => { let d = {}; try { d = JSON.parse(x.responseText); } catch (e) { } x.status < 300 ? res(d) : rej(new Error(d.error || 'Файл не загрузился')); };
    x.onerror = () => rej(new Error('Нет связи с сервером'));
    x.send(fdata);
  });
}

// просмотр файла: как документы студента — без скачивания и печати, с водяным знаком (директор может скачать)
async function tkViewFile(f) {
  const isDir = tkIsDir(), url = '/api/attachments/' + f.id;
  const v = document.createElement('div');
  v.className = 'viewer';
  v.innerHTML = `<div class="vh"><div><b>${esc(f.name)}</b></div>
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
  try {
    if (f.kind === 'image') {
      body.innerHTML = `<img src="${url}" alt="">`; // знак впечатан сервером
    } else if (f.kind === 'video') {
      body.innerHTML = `<video src="${url}" controls controlsList="nodownload noremoteplayback" disablePictureInPicture></video>`;
      if (wm) {
        const c = document.createElement('canvas'); c.width = 900; c.height = 500;
        drawWM(c.getContext('2d'), c.width, c.height, wm);
        const o = document.createElement('div'); o.className = 'wm'; o.style.backgroundImage = `url(${c.toDataURL()})`;
        body.appendChild(o);
      }
    } else if (f.kind === 'pdf') {
      if (!pdfjsLib) {
        pdfjsLib = await import('/pdfjs/pdf.min.mjs');
        pdfjsLib.GlobalWorkerOptions.workerSrc = '/pdfjs/pdf.worker.min.mjs';
      }
      const r = await fetch(url, { credentials: 'same-origin' });
      if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || 'Файл не открылся');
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
      body.innerHTML = '<p style="color:#ddd">Этот формат не открывается в программе.</p>';
    }
  } catch (e) {
    body.innerHTML = `<p style="color:#fbb">${esc(e.message || String(e))}</p>`;
  }
}

// ---------- значки в меню и уведомления ----------
// Раз в 15 секунд (в «Сообщениях» — раз в 5) спрашиваем сервер, что нового: задачи, сообщения, лента.
const INB = { uid: 0, tl: '', ml: '', fp: '', fc: '', busy: false, at: 0 };
const tkMuted = () => { try { return localStorage.getItem('qoldau-mute') === '1'; } catch (e) { return false; } };
function tkBeep() {
  if (tkMuted()) return;
  try {
    const a = new (window.AudioContext || window.webkitAudioContext)();
    const o = a.createOscillator(), g = a.createGain();
    o.type = 'sine'; o.frequency.value = 880;
    g.gain.setValueAtTime(0.0001, a.currentTime);
    g.gain.exponentialRampToValueAtTime(0.15, a.currentTime + 0.02);
    g.gain.exponentialRampToValueAtTime(0.0001, a.currentTime + 0.35);
    o.connect(g).connect(a.destination);
    o.start(); o.stop(a.currentTime + 0.4);
    setTimeout(() => a.close(), 700);
  } catch (e) { }
}
async function tkPoll(force) {
  if (!S.me || INB.busy) return;
  if (INB.uid !== S.me.id) Object.assign(INB, { uid: S.me.id, tl: '', ml: '', fp: '', fc: '', leads: null, mine: null }); // вошёл другой человек
  const every = S.view === 'messages' ? 5000 : 15000;
  if (!force && Date.now() - INB.at < every) return;
  INB.busy = true; INB.at = Date.now();
  try {
    const r = await api('GET', `/api/inbox?tl=${INB.tl}&ml=${INB.ml}&fp=${INB.fp}&fc=${INB.fc}`);
    if (!S.me || INB.uid !== S.me.id) return;
    Object.assign(INB, { tl: r.tl, ml: r.ml, fp: r.fp, fc: r.fc });
    setBadge('tasks', r.tasks.badge || 0);
    setBadge('messages', r.msg_unread || 0);
    setBadge('feed', S.view === 'feed' ? 0 : (r.feed_new || 0));
    const notes = [];
    if (S.meta.leads) { // новый лид ждёт раздачи (leads.js)
      const mine = r.leads_mine || 0, wait = r.leads - mine; // у РОП: отданные ему самому и те, что ждут раздачи
      if (INB.leads != null && wait > INB.leads && S.view !== 'leads') notes.push(S.me.role === 'sales' ? `Тебе отдали новый лид. Новых: ${wait}` : `Новый лид. Ждут: ${wait}`);
      if (INB.mine != null && mine > INB.mine && !(S.view === 'leads' && S.leadsMine)) notes.push(`Тебе отдали новый лид. Новых: ${mine}`);
      INB.leads = wait; INB.mine = mine; setBadge('leads', r.leads || 0);
    }
    let msgNew = false;
    for (const m of r.msg_events || []) {
      msgNew = true;
      // открыт этот же чат — сообщение и так видно
      if (S.view === 'messages' && !document.hidden && ((m.room === 'all' && MS.sel === 'all') || (m.room === 'dm' && String(MS.sel) === String(m.from_id)))) continue;
      notes.push(`${m.important ? '❗ ' : ''}${m.room === 'all' ? 'Общий чат' : 'Сообщение'} — ${m.from}: ${m.text}`);
    }
    notes.push(...(r.task_events || []).map(t => 'Задача — ' + t));
    notes.push(...(r.feed_events || []));
    if (msgNew) tkBeep();
    if (notes.length) toast(notes.length > 2 ? `${notes[0]} (и ещё ${notes.length - 1})` : notes.join(' · '));
    if (S.view === 'messages' && msgNew && $('#msMsgs')) msRefresh();
    if (S.view === 'tasks' && (r.task_events || []).length && $('#tkList') && !$('.modal')) viewTasks();
  } catch (e) { } finally { INB.busy = false; }
}
setInterval(() => tkPoll(false), 5000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) tkPoll(true); });
setTimeout(() => tkPoll(true), 1500);

// ---------- Задачи ----------
const TK = { box: '', flt: 'open', q: '', person: '', data: null };
const TK_ST_CLS = { todo: 'acc', accepted: 'acc', in_progress: 'warn', done: 'ok', cancelled: '' };
const tkUrgent = t => t.importance === 'high' || t.importance === 'critical';

function tkCardHTML(t, opts = {}) {
  const st = (TK.data && TK.data.statuses) || { todo: 'Новая', accepted: 'Принята', in_progress: 'В работе', done: 'Выполнена', cancelled: 'Отменена' };
  const imp = (TK.data && TK.data.importances) || { low: 'Низкая', normal: 'Обычная', high: 'Высокая', critical: 'Критическая' };
  const acts = [];
  if (t.mine && t.open && tkUrgent(t) && !t.seen_at) acts.push(`<button class="btn sm p" data-ta="ack">Подтверждаю получение</button>`);
  if (t.mine && t.status === 'todo') acts.push(`<button class="btn sm" data-ta="accepted">Принять</button>`);
  if (t.mine && (t.status === 'todo' || t.status === 'accepted')) acts.push(`<button class="btn sm" data-ta="in_progress">Начать</button>`);
  if (t.mine && t.open) acts.push(`<button class="btn sm ok" data-ta="done">Готово</button>`);
  if (t.manage && t.open) acts.push(`<button class="btn sm" data-ta="edit">Изменить</button>`, `<button class="btn sm bad" data-ta="cancel">Отменить</button>`);
  if (t.manage && !t.open) acts.push(`<button class="btn sm" data-ta="reopen">Вернуть в работу</button>`);
  if (t.student_id && t.can_open && !opts.inCard) acts.push(`<button class="btn sm" data-ta="student">Карточка студента</button>`);
  acts.push(`<button class="btn sm" data-ta="more">Подробнее</button>`);
  const ack = tkUrgent(t) && t.open ? `<div class="sub" style="margin-top:6px;${t.seen_at ? 'color:var(--ok)' : 'color:var(--bad)'}">${t.seen_at ? '✓ Получение подтверждено ' + fdt(t.seen_at) : 'Получение ещё не подтверждено'}</div>` : '';
  return `<div class="tk ${t.overdue ? 'od' : ''} ${t.open ? '' : 'closed'}" data-tk="${t.id}">
    <div class="row" style="gap:6px"><span class="tag ${TK_ST_CLS[t.status] || ''}">${esc(st[t.status] || t.status)}</span>
      ${tkUrgent(t) ? `<span class="tag bad">${esc(imp[t.importance])}</span>` : t.importance === 'low' ? '<span class="tag">не срочно</span>' : ''}
      ${t.overdue ? '<span class="tag bad">просрочена</span>' : ''}${t.imported ? '<span class="tag">из Бугмашины</span>' : ''}</div>
    <h3 data-ta="more">${esc(t.title)}</h3>
    ${t.body ? `<div class="tk-body">${esc(t.body)}</div>` : ''}
    <div class="tk-meta"><span>От: ${esc(t.author)}</span><span>Кому: ${esc(t.assignee)}</span><span class="${t.overdue ? 'bad' : ''}">${esc(tkDue(t))}</span>
      ${t.student && !opts.inCard ? `<span>Студент: <b>${esc(t.student)}</b>${t.student_stage ? ` (${esc(t.student_stage)})` : ''}</span>` : ''}${t.client ? `<span>${esc(t.client)}</span>` : ''}</div>
    ${ack}
    ${t.status === 'done' ? `<div class="tk-res">Выполнена ${fdt(t.done_at)}${t.result ? ': ' + esc(t.result) : ''}</div>` : ''}
    <div class="tk-acts">${acts.join('')}</div></div>`;
}

// кнопки на карточках задач; after — что обновить после действия
function tkBind(root, list, after) {
  $$('[data-tk]', root).forEach(el => {
    const t = list.find(x => x.id === +el.dataset.tk); if (!t) return;
    $$('[data-ta]', el).forEach(b => b.onclick = run(async () => {
      const a = b.dataset.ta;
      if (a === 'more') return tkDetails(t.id, after);
      if (a === 'student') return openStudent(t.student_id);
      if (a === 'edit') return tkForm({ task: t, after });
      if (a === 'ack') { await api('POST', `/api/tasks/${t.id}/ack`); toast('Получение подтверждено'); return after(); }
      if (a === 'accepted' || a === 'in_progress') { await api('POST', `/api/tasks/${t.id}/status`, { status: a }); toast(a === 'accepted' ? 'Задача принята' : 'Задача в работе'); return after(); }
      if (a === 'done') return tkDone(t, after);
      if (a === 'cancel') return tkReason(t, 'cancel', after);
      if (a === 'reopen') return tkReason(t, 'reopen', after);
    }));
  });
}

function tkDone(t, after) {
  modal(`<h2>Задача выполнена</h2><p><b>${esc(t.title)}</b></p>
    <label class="f">Что сделано (необязательно)<textarea id="tkRes" placeholder="Например: документы проверены, отправила в вуз"></textarea></label>
    <p class="sub">После отметки вернуть задачу в работу сможет только тот, кто её поставил, или директор.</p>
    <div class="row"><button class="btn ok" id="y">Отметить выполненной</button><button class="btn" data-close>Отмена</button></div>`, (el, close) => {
    $('#y', el).onclick = run(async () => { await api('POST', `/api/tasks/${t.id}/status`, { status: 'done', result: $('#tkRes', el).value }); close(); toast('Задача выполнена'); after(); });
  });
}

function tkReason(t, kind, after) {
  const re = kind === 'reopen';
  modal(`<h2>${re ? 'Вернуть задачу в работу?' : 'Отменить задачу?'}</h2><p><b>${esc(t.title)}</b> · ${esc(t.assignee)}</p>
    <label class="f">${re ? 'Что ещё нужно сделать' : 'Причина'} (необязательно)<textarea id="tkWhy"></textarea></label>
    ${re && t.result ? '<label class="chk"><input type="checkbox" id="tkClr"> Стереть прежний результат исполнителя</label>' : ''}
    <div class="row" style="margin-top:10px"><button class="btn ${re ? 'p' : 'bad'}" id="y">${re ? 'Вернуть в работу' : 'Отменить задачу'}</button><button class="btn" data-close>Назад</button></div>`, (el, close) => {
    $('#y', el).onclick = run(async () => {
      await api('POST', `/api/tasks/${t.id}/${kind}`, { reason: $('#tkWhy', el).value, clear_result: !!($('#tkClr', el) || {}).checked });
      close(); toast(re ? 'Задача снова в работе' : 'Задача отменена'); after();
    });
  });
}

async function tkDetails(id, after) {
  const t = await api('GET', '/api/tasks/' + id);
  modal(`<h2>${esc(t.title)}</h2>${tkCardHTML(t, {})}
    <b style="display:block;margin-top:12px">Что происходило</b>
    <div class="tk-log">${t.log.map(l => `<div><span class="sub">${fdt(l.at)} · ${esc(l.who || '')}</span><br>${esc(l.text)}</div>`).join('') || '<p class="sub">Пусто</p>'}</div>
    <div class="row" style="margin-top:12px">${!t.mine && t.assignee_id ? `<button class="btn" id="tkMsgA">Написать исполнителю</button>` : ''}${t.mine && t.author_id && t.author_id !== S.me.id ? `<button class="btn" id="tkMsgB">Написать постановщику</button>` : ''}<button class="btn" data-close style="margin-left:auto">Закрыть</button></div>`, (el, close) => {
    const box = el.querySelector('[data-tk]');
    $$('[data-ta="more"]', box).forEach(b => b.remove());
    tkBind(el, [t], () => { close(); after(); });
    if ($('#tkMsgA', el)) $('#tkMsgA', el).onclick = () => { close(); msOpen(t.assignee_id); };
    if ($('#tkMsgB', el)) $('#tkMsgB', el).onclick = () => { close(); msOpen(t.author_id); };
  });
}

// форма задачи: новая (opts.student — заранее выбранный студент) или изменение (opts.task)
async function tkForm(opts) {
  const t = opts.task;
  const [ul, studs] = await Promise.all([
    TK.data && TK.data.users ? TK.data.users : api('GET', '/api/tasks?box=given').then(d => d.users),
    api('GET', '/api/students').catch(() => []),
  ]);
  const stuList = (Array.isArray(studs) ? studs : []).map(s => ({ id: s.id, name: s.name })).sort((a, b) => a.name.localeCompare(b.name, 'ru'));
  const curStu = t ? t.student_id : opts.student && opts.student.id;
  if (curStu && !stuList.some(s => s.id === curStu)) stuList.unshift({ id: curStu, name: (t && t.student) || (opts.student && opts.student.name) || 'студент' });
  const defA = t ? t.assignee_id : (opts.assignee || S.me.id);
  const due = t && t.due ? t.due : (opts.day || '');
  const workEnd = (S.meta.work && S.meta.work.end) || '19:00';
  const imp = (TK.data && TK.data.importances) || { low: 'Низкая', normal: 'Обычная', high: 'Высокая', critical: 'Критическая' };
  modal(`<h2>${t ? 'Изменить задачу' : 'Поставить задачу'}</h2><form id="tkF" style="display:grid;gap:10px">
    <label class="f">Что нужно сделать<input type="text" name="title" required maxlength="300" value="${esc(t ? t.title : opts.title || '')}" placeholder="Например: проверить перевод аттестата"></label>
    <label class="f">Подробности (необязательно)<textarea name="body" maxlength="5000">${esc(t ? t.body : '')}</textarea></label>
    <label class="f">Кому<select name="assignee">${ul.map(u => `<option value="${u.id}" ${u.id === defA ? 'selected' : ''}>${esc(u.label)}${u.name && u.label.indexOf(u.name) < 0 ? ' — ' + esc(u.name) : ''}${u.me ? ' (я)' : ''}</option>`).join('')}</select></label>
    <div class="grid2"><label class="f">Срок: день<input type="date" name="day" value="${esc(due.slice(0, 10))}"></label><label class="f">Время<input type="time" name="time" value="${esc(due.slice(11, 16) || workEnd)}"></label></div>
    <label class="f">Важность<select name="importance">${Object.entries(imp).map(([k, v]) => `<option value="${k}" ${(t ? t.importance : 'normal') === k ? 'selected' : ''}>${esc(v)}</option>`).join('')}</select></label>
    <p class="sub" style="margin:-4px 0 0">Высокую и критическую исполнитель должен подтвердить кнопкой «Подтверждаю получение».</p>
    <label class="f">По студенту (необязательно)<select name="student"><option value="0">— без студента —</option>${stuList.map(s => `<option value="${s.id}" ${s.id === curStu ? 'selected' : ''}>${esc(s.name)}</option>`).join('')}</select></label>
    <p class="sub" style="margin:-4px 0 0">Задача по студенту попадёт в его историю и во вкладку «Задачи» в карточке.</p>
    <div class="row"><button class="btn p">${t ? 'Сохранить' : 'Поставить задачу'}</button><button type="button" class="btn" data-close>Отмена</button></div></form>`, (el, close) => {
    $('#tkF', el).onsubmit = run(async e => {
      e.preventDefault();
      const f = new FormData(e.target);
      const body = { title: f.get('title'), body: f.get('body'), assignee_id: +f.get('assignee'), importance: f.get('importance'), student_id: +f.get('student'),
        due: f.get('day') ? `${f.get('day')} ${f.get('time') || workEnd}` : '' };
      if (t) await api('PATCH', '/api/tasks/' + t.id, body);
      else await api('POST', '/api/tasks', body);
      close(); toast(t ? 'Задача изменена' : 'Задача поставлена');
      opts.after && opts.after();
    });
  });
}

// строка задачи в списке: что сделать, кто → кому, срок, статус; нажал — открылась задача целиком
function tkRowHTML(t) {
  const st = (TK.data && TK.data.statuses) || { todo: 'Новая', accepted: 'Принята', in_progress: 'В работе', done: 'Выполнена', cancelled: 'Отменена' };
  const av = n => `<span class="av sm" aria-hidden="true">${esc(initials(n))}</span>`;
  const acts = [];
  if (t.mine && t.open && tkUrgent(t) && !t.seen_at) acts.push(`<button class="btn sm p" data-ta="ack">Подтверждаю</button>`);
  else if (t.mine && t.open) acts.push(`<button class="btn sm ok" data-ta="done">Готово</button>`);
  return `<div class="tkr ${t.overdue ? 'od' : ''} ${t.open ? '' : 'closed'}" data-tk="${t.id}" tabindex="0">
    <div class="tkr-main">
      <div class="tkr-t">${esc(t.title)}${tkUrgent(t) ? ' <span class="tag bad">срочно</span>' : ''}</div>
      <div class="tkr-who">${av(t.author)}<span>${esc(t.author)}</span><span class="tkr-arr">→</span>${av(t.assignee)}<b>${esc(t.assignee)}</b>${t.student ? `<span class="sub">· студент ${esc(t.student)}</span>` : ''}</div>
    </div>
    <div class="tkr-due ${t.overdue ? 'bad' : ''}">${esc(tkDue(t))}</div>
    <span class="tag ${t.overdue ? 'bad' : TK_ST_CLS[t.status] || ''}">${t.overdue ? 'просрочена' : esc(st[t.status] || t.status)}</span>
    <div class="tkr-acts">${acts.join('')}</div></div>`;
}

async function viewTasks() {
  const isDir = tkIsDir();
  if (!TK.box || TK.uid !== S.me.id) Object.assign(TK, { box: isDir ? 'all' : 'mine', uid: S.me.id, person: '', q: '' }); // директор сразу видит все задачи
  if (TK.box === 'overdue' || (!isDir && TK.box === 'all')) TK.box = isDir ? 'all' : 'mine';
  const d = await api('GET', '/api/tasks?box=' + TK.box);
  if (S.view !== 'tasks') return;
  TK.data = d;
  const c = d.counts;
  setBadge('tasks', c.badge);
  if (TK.box === 'mine' && c.mine_new) api('POST', '/api/tasks/seen').then(() => tkPoll(true)).catch(() => { });
  const tabs = [['mine', 'Мне поручили', c.mine_open, c.mine_overdue], ['given', 'Я поручил', c.given_open, c.given_overdue], ...(isDir ? [['all', 'Все задачи', 0, c.all_overdue]] : [])];
  const odN = d.rows.filter(t => t.overdue).length;
  const flts = [['open', 'Нужно сделать'], ['overdue', `Просрочены${odN ? ` (${odN})` : ''}`], ['done', 'Выполнены'], ['all', 'Все, и отменённые']];
  const showPerson = TK.box !== 'mine';
  const people = [...new Map(d.rows.filter(t => t.assignee_id).map(t => [t.assignee_id, t.assignee])).entries()].sort((a, b) => a[1].localeCompare(b[1], 'ru'));
  const users = d.users || [];
  $('#main').innerHTML = `<div class="bar"><div><h1>Задачи</h1></div>
    ${isDir ? '<div class="row"><button class="btn" id="tkImp">Перенос из Бугмашины</button></div>' : ''}</div>
    <form class="tkq" id="tkQuick" autocomplete="off">
      <input type="text" name="title" required maxlength="300" placeholder="Новая задача: что нужно сделать?">
      <select name="assignee" required aria-label="Кому"><option value="">Кому?</option>${users.map(u => `<option value="${u.id}">${u.me ? 'Себе' : esc(u.label) + (u.name && u.label.indexOf(u.name) < 0 ? ' — ' + esc(u.name) : '')}</option>`).join('')}</select>
      <label class="tkq-due">Срок<input type="date" name="day" min="${today()}"></label>
      <button class="btn p">Поручить</button>
      <button type="button" class="btn" id="tkNew" title="Подробности, важность, студент, время">Подробнее…</button>
    </form>
    <div class="tk-tabs">${tabs.map(([k, t, n, od]) => `<button data-box="${k}" class="${TK.box === k ? 'on' : ''}">${t}${n ? ` <span class="tag ${od ? 'bad' : ''}">${n}</span>` : od ? ` <span class="tag bad">${od} просроч.</span>` : ''}</button>`).join('')}</div>
    <div id="tkContact"></div>
    <div class="row tk-fl"><div class="filters">${flts.map(([k, t]) => `<button data-flt="${k}" class="${TK.flt === k ? 'on' : ''}">${t}</button>`).join('')}</div>
      ${showPerson ? `<select id="tkPerson" style="width:auto" aria-label="Исполнитель"><option value="">Все исполнители</option>${people.map(([id, n]) => `<option value="${id}" ${String(id) === TK.person ? 'selected' : ''}>${esc(n)}</option>`).join('')}</select>` : ''}
      <input type="search" id="tkQ" placeholder="Найти задачу" value="${esc(TK.q)}"></div>
    <div class="tkl" id="tkList"></div>`;
  const draw = () => {
    const q = TK.q.trim().toLowerCase();
    const l = d.rows.filter(t => {
      if (TK.flt === 'open' && !t.open) return false;
      if (TK.flt === 'overdue' && !t.overdue) return false;
      if (TK.flt === 'done' && t.status !== 'done') return false;
      if (showPerson && TK.person && String(t.assignee_id) !== TK.person) return false;
      return !q || [t.title, t.body, t.student, t.author, t.assignee, t.client, t.result].some(v => (v || '').toLowerCase().includes(q));
    });
    const cancelled = d.rows.filter(t => t.status === 'cancelled').length;
    $('#tkList').innerHTML = l.map(tkRowHTML).join('') || `<div class="empty">${TK.flt === 'open' ? 'Задач нет — всё сделано. Новую задачу можно поставить в строке выше.' : 'Здесь пусто.'}${TK.flt === 'open' && cancelled ? ` Отменённые (${cancelled}) — во «Все, и отменённые».` : ''}</div>`;
    tkBind($('#tkList'), l, viewTasks);
    $$('.tkr', $('#tkList')).forEach(r => {
      r.onclick = e => { if (!e.target.closest('button,a')) tkDetails(+r.dataset.tk, viewTasks); };
      r.onkeydown = e => { if (e.key === 'Enter' && e.target === r) tkDetails(+r.dataset.tk, viewTasks); };
    });
  };
  // «Нужно связаться»: у кого срочные без подтверждения или просрочки (для постановщика и директора)
  if (TK.box !== 'mine') {
    const by = new Map();
    for (const t of d.rows) {
      if (!t.open || !t.assignee_id) continue;
      const un = tkUrgent(t) && !t.seen_at, od = t.overdue;
      if (!un && !od) continue;
      const e = by.get(t.assignee_id) || { name: t.assignee, un: 0, od: 0 };
      if (un) e.un++; if (od) e.od++;
      by.set(t.assignee_id, e);
    }
    if (by.size) $('#tkContact').innerHTML = `<div class="banner bad"><b>Нужно связаться:</b> ${[...by.entries()].map(([id, e]) => `<a href="#" data-person="${id}">${esc(e.name)}</a> <span class="sub">(${[e.od ? `просрочено ${e.od}` : '', e.un ? `не подтвердил срочных ${e.un}` : ''].filter(Boolean).join(', ')})</span> <a href="#" data-chat="${id}">написать</a>`).join(' · ')}</div>`;
    $$('[data-person]').forEach(a => a.onclick = e => { e.preventDefault(); TK.person = a.dataset.person; TK.flt = 'open'; viewTasks(); });
    $$('[data-chat]').forEach(a => a.onclick = e => { e.preventDefault(); msOpen(+a.dataset.chat); });
  }
  draw();
  $$('[data-box]').forEach(b => b.onclick = () => { TK.box = b.dataset.box; TK.person = ''; TK.flt = 'open'; viewTasks(); });
  $$('[data-flt]').forEach(b => b.onclick = () => { TK.flt = b.dataset.flt; $$('[data-flt]').forEach(x => x.classList.toggle('on', x === b)); draw(); });
  $('#tkQ').oninput = e => { TK.q = e.target.value; draw(); };
  if ($('#tkPerson')) $('#tkPerson').onchange = e => { TK.person = e.target.value; draw(); };
  const workEnd = (S.meta.work && S.meta.work.end) || '19:00';
  $('#tkQuick').onsubmit = run(async e => {
    e.preventDefault();
    const f = new FormData(e.target);
    await api('POST', '/api/tasks', { title: f.get('title'), body: '', assignee_id: +f.get('assignee'), importance: 'normal', student_id: 0, due: f.get('day') ? `${f.get('day')} ${workEnd}` : '' });
    toast('Задача поставлена');
    if (TK.box === 'mine' && +f.get('assignee') !== S.me.id) TK.box = 'given';
    TK.flt = 'open'; viewTasks();
  });
  $('#tkNew').onclick = run(() => {
    const f = new FormData($('#tkQuick'));
    return tkForm({ title: f.get('title'), assignee: +f.get('assignee') || undefined, day: f.get('day'), after: () => { TK.box = isDir ? 'all' : 'given'; viewTasks(); } });
  });
  if ($('#tkImp')) $('#tkImp').onclick = commsImportDialog;
}

// вкладка «Задачи» в карточке студента (карточку рисует app.js, мы добавляем вкладку после неё)
if (typeof drawCard === 'function') {
  const tkDrawCard = drawCard;
  drawCard = function () {
    const want = S.tab;
    tkDrawCard();
    try { tkCardTab(want); } catch (e) { }
  };
}
function tkCardTab(want) {
  const dr = $('.ov .cwin'); if (!dr || !S.card) return;
  const tabsEl = $('.tabs', dr), pane = $('.pane', dr); if (!tabsEl || !pane) return;
  const s = S.card.student;
  const b = document.createElement('button');
  b.setAttribute('role', 'tab'); b.dataset.tab = 'tasks'; b.innerHTML = 'Задачи <span class="tn" hidden></span>';
  tabsEl.appendChild(b);
  const tp = document.createElement('div');
  tp.className = 'tp'; tp.dataset.tp = 'tasks'; tp.hidden = true; tp.innerHTML = '<p class="sub">Загрузка…</p>';
  pane.appendChild(tp);
  const activate = () => {
    S.tab = 'tasks';
    $$('[data-tab]', dr).forEach(x => { x.classList.toggle('on', x === b); x.setAttribute('aria-selected', x === b); });
    $$('[data-tp]', dr).forEach(x => { x.hidden = x.dataset.tp !== 'tasks'; });
  };
  b.onclick = () => { activate(); pane.scrollTop = 0; };
  if (want === 'tasks') activate();
  const load = async () => {
    const d = await api('GET', '/api/tasks?student=' + s.id).catch(e => ({ error: e.message }));
    if (!tp.isConnected) return;
    if (d.error) { tp.innerHTML = `<p class="err">${esc(d.error)}</p>`; return; }
    const open = d.rows.filter(t => t.open).length;
    const n = $('.tn', b); n.hidden = !open; n.textContent = open;
    tp.innerHTML = `<div class="row" style="margin:4px 0 10px"><span class="sub">${tkIsDir() ? 'Все задачи по студенту.' : 'Твои задачи по студенту (которые ты поставил или получил).'}</span>
      ${s.archived ? '' : '<button class="btn sm p" id="tkCardNew" style="margin-left:auto">+ Задача по студенту</button>'}</div>
      <div class="tk-list">${d.rows.map(t => tkCardHTML(t, { inCard: true })).join('') || '<p class="sub">Задач по этому студенту нет.</p>'}</div>`;
    tkBind(tp, d.rows, load);
    if ($('#tkCardNew', tp)) $('#tkCardNew', tp).onclick = run(() => tkForm({ student: { id: s.id, name: s.name }, assignee: s.owner_id || S.me.id, after: load }));
  };
  load();
}

// «Сводка» директора: просроченные задачи рядом с просрочками студентов
if (VIEWS.summary) {
  const tkSummary = VIEWS.summary;
  VIEWS.summary = async () => {
    await tkSummary();
    if (!tkIsDir() || S.view !== 'summary') return;
    const d = await api('GET', '/api/tasks?box=overdue').catch(() => null);
    if (!d || S.view !== 'summary' || !d.rows.length) return;
    const el = document.createElement('div');
    el.className = 'banner bad';
    el.innerHTML = `<b>Просрочены задачи: ${d.rows.length}.</b> ${d.rows.slice(0, 10).map(t => `<a href="#" data-tko="${t.id}">${esc(t.title)}</a> <span class="sub">(${esc(t.assignee)}, ${esc(tkDue(t).split(' (')[0])})</span>`).join(', ')}${d.rows.length > 10 ? ` и ещё ${d.rows.length - 10}.` : ''} <a href="#" id="tkGoOd">Открыть «Задачи» → «Просрочено»</a>`;
    const bar = $('#main .bar');
    if (bar) bar.after(el);
    $$('[data-tko]', el).forEach(a => a.onclick = e => { e.preventDefault(); tkDetails(+a.dataset.tko, () => render()); });
    $('#tkGoOd', el).onclick = e => { e.preventDefault(); TK.box = 'overdue'; TK.flt = 'overdue'; TK.uid = S.me.id; S.view = 'tasks'; render(); };
  };
}

// ---------- перенос из Бугмашины (директор) ----------
function commsImportDialog() {
  modal(`<h2>Перенос задач, ленты и сообщений из Бугмашины</h2>
    <p class="sub">В Бугмашине они лежат в отдельных таблицах Supabase. Выгрузи их (CSV или JSON) и выбери все файлы сразу:
    <b>direct_messages</b> (сообщения и задачи), <b>feed_posts</b>, <b>feed_comments</b>, <b>feed_likes</b> и <b>user_profiles</b> (имена сотрудников).</p>
    <label class="f">Папка или ZIP с файлами ленты и сообщений на этом компьютере (необязательно)<input type="text" id="ciDir" placeholder="E:\\bugmashina-files\\storage"></label>
    <p class="sub" style="margin-top:4px">Там должны быть папки <b>feed-media</b> и <b>message-files</b> из хранилища Бугмашины. Укажи её до выбора таблиц. Без папки файлы не переносятся, в тексте остаётся пометка.</p>
    <label class="btn upl">Выбрать файлы<input type="file" id="ciF" multiple accept=".csv,.json,.txt"></label>
    <div id="ciOut" style="margin-top:12px"></div>
    <div class="row" style="margin-top:12px"><button class="btn p" id="ciGo" disabled>Перенести</button><button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    let files = [];
    const send = async commit => {
      const fdata = new FormData();
      files.forEach(f => fdata.append('file', f));
      fdata.append('dir', $('#ciDir', el).value.trim());
      if (commit) fdata.append('commit', '1');
      const r = await fetch('/api/comms/import', { method: 'POST', body: fdata, headers: { 'X-Qoldau': '1' }, credentials: 'same-origin' });
      const d = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(d.error || 'Ошибка ' + r.status);
      return d;
    };
    const show = d => {
      $('#ciOut', el).innerHTML = `<div class="panel" style="margin:0">
        <div class="sub">${d.files.map(esc).join('<br>')}</div>
        <p>${d.done ? '<b style="color:var(--ok)">Перенесено.</b>' : '<b>Предпросмотр, ничего не записано.</b>'}</p>
        <ul style="margin:0;padding-left:18px">
          <li>Задачи: ${d.tasks} (новых ${d.tasks_new}, открытых ${d.tasks_open}${d.students_linked ? `, привязано к студентам ${d.students_linked}` : ''})</li>
          <li>Сообщения: ${d.msgs} (новых ${d.msgs_new})</li>
          <li>Записи ленты: ${d.posts} (новых ${d.posts_new}), комментарии: ${d.comments} (новых ${d.comments_new}), «нравится»: ${d.likes}</li></ul>
        ${d.no_profiles ? '<p class="err">Нет выгрузки user_profiles: имена людей в сообщениях и задачах будут неизвестны. Добавь её и проверь ещё раз.</p>' : ''}
        ${d.dir_files ? `<p class="sub">В папке файлов: ${d.dir_files}.</p>` : ''}
        ${d.files_found ? `<p>Файлы: ${d.done ? `прикреплено <b>${d.files_attached}</b>` : `нашлись и будут прикреплены <b>${d.files_found}</b>`} (зашифрованы, смотрятся только в программе).</p>` : ''}
        ${d.files_already ? `<p class="sub">Файлов уже прикреплено раньше: ${d.files_already}.</p>` : ''}
        ${d.files_left ? `<p class="sub">Файлов не нашлось${d.dir_files ? ' в папке' : ' (папка не указана)'}: ${d.files_left}. В тексте останется пометка с названием файла.</p>` : ''}
        ${d.matched.length ? `<p class="sub"><b>Нашлись в Qoldau:</b> ${d.matched.map(esc).join(', ')}</p>` : ''}
        ${d.unmatched.length ? `<p class="sub"><b>Не нашлись (их записи увидит только директор):</b> ${d.unmatched.map(esc).join(', ')}</p>` : ''}
        <p class="sub">Повторный перенос не создаёт дублей.</p></div>`;
    };
    $('#ciF', el).onchange = run(async e => {
      files = [...e.target.files];
      if (!files.length) return;
      $('#ciOut', el).innerHTML = '<p class="sub">Проверяю…</p>';
      const d = await send(false).catch(er => { $('#ciOut', el).innerHTML = `<p class="err">${esc(er.message)}</p>`; return null; });
      if (!d) return;
      show(d);
      $('#ciGo', el).disabled = !(d.tasks_new + d.msgs_new + d.posts_new + d.comments_new + d.likes + d.files_found);
    });
    $('#ciGo', el).onclick = run(async () => {
      $('#ciGo', el).disabled = true;
      const d = await send(true);
      show(d);
      toast('Перенос из Бугмашины выполнен');
      if (S.view === 'tasks') viewTasks();
    });
  });
}

// ---------- Лента ----------
const FE = { kind: 'all', rows: [], pinned: [], more: false, users: [], files: [], ment: [], reply: {} };
// реакции на записи (как в feed.go: feedReactions); у каждого одна, повторное нажатие убирает
const FE_REACTS = ['❤️', '😂', '😮', '😢', '🔥', '👏']; // 👍 и 👎 — отдельные кнопки под записью
const feUser = id => FE.users.find(u => u.id === id);
const feAva = (name, id, cls = '') => id ? `<button class="fe-ava ${cls}" data-prof="${id}" title="Профиль: ${esc(name)}">${esc(initials(name))}</button>` : `<span class="fe-ava ${cls}"${name === S.me.name ? ` data-uid="${S.me.id}"` : ''}>${esc(initials(name))}</span>`; // своя аватарка — с фото из профиля
const feWho = (name, id) => id ? `<a href="#" class="fe-name" data-prof="${id}">${esc(name)}</a>` : `<b>${esc(name)}</b>`;
const feRole = id => { const u = id && feUser(id); return u && S.meta.roles[u.role] ? S.meta.roles[u.role] : ''; };
// профиль коллеги: имя, должность, написать, дать задачу
// feSide: правая колонка «Ленты» — чтобы на широком экране не было пустого места: свои открытые задачи,
// быстрые действия, а директору и администратору — кто из сотрудников сейчас в программе и у кого она старая.
async function feSide() {
  if (!$('#feSide')) return;
  const full = fullRole(S.me.role) && !S.me.as_by;
  const [tk, us] = await Promise.all([api('GET', '/api/tasks').catch(() => null), full ? api('GET', '/api/users').catch(() => null) : null]);
  const el = $('#feSide');
  if (!el || S.view !== 'feed') return; // уже ушли со страницы
  const open = tk ? tk.rows.filter(t => ['todo', 'accepted', 'in_progress'].includes(t.status)) : [];
  const dueTag = t => t.due ? `<span class="sub${t.due.slice(0, 10) < today() ? ' badt' : ''}">${fd(t.due)}</span>` : '';
  let html = `<div class="panel fe-sbox"><h3>${T('Мои задачи')}${open.length ? ` <span class="sub">${open.length}</span>` : ''}</h3>
    ${open.slice(0, 6).map(t => `<button class="fe-sitem" data-ftask="${t.id}"><span class="tt">${esc(t.title)}</span>${dueTag(t)}</button>`).join('') || `<p class="sub">${T('Открытых задач нет')}</p>`}
    <button class="btn sm" id="feAllTasks">${T('Все задачи')}</button></div>
    <div class="panel fe-sbox"><h3>${T('Быстро')}</h3><div class="fe-quick"><button class="btn" id="feQTask">${T('Дать задачу')}</button><button class="btn" id="feQMsg">${T('Написать сообщение')}</button></div></div>`;
  if (us) {
    const on = us.filter(u => u.app && u.active && !fullRole(u.role)), bad = on.filter(u => u.app.kind !== 'ok');
    html += `<div class="panel fe-sbox"><h3>${T('Сотрудники на связи')} <span class="sub">${on.length}</span></h3>
      ${on.slice(0, 12).map(u => `<button class="fe-sitem" data-fuser="${u.id}"><span class="ava" data-uid="${u.id}">${esc(initials(u.name))}</span><span class="tt">${esc(u.name)}</span>${appTag(u)}</button>`).join('') || `<p class="sub">${T('Сейчас никого нет в программе')}</p>`}
      ${bad.length ? `<p class="sub" style="margin:6px 0 0">${T('Старая программа или браузер')}: ${bad.length}</p>` : ''}</div>`;
  }
  el.innerHTML = html;
  $$('[data-ftask]', el).forEach(b => b.onclick = run(async () => { await tkDetails(+b.dataset.ftask, () => feSide()); }));
  $$('[data-fuser]', el).forEach(b => b.onclick = run(async () => { await openProfile(+b.dataset.fuser); }));
  $('#feAllTasks', el).onclick = () => { S.view = 'tasks'; render(); };
  $('#feQTask', el).onclick = run(async () => { await tkForm({ after: () => { toast('Задача отправлена'); feSide(); } }); });
  $('#feQMsg', el).onclick = () => { S.view = 'messages'; render(); };
}

function feProfile(id) {
  const u = feUser(id); if (!u) return;
  const nm = u.name || u.label;
  modal(`<div class="ucard-h"><span class="ava big" data-uid="${id}">${esc(initials(nm))}</span><div><h2 style="margin:0">${esc(nm)}</h2><p class="sub" style="margin:2px 0 0">${esc(S.meta.roles[u.role] || '')}</p></div></div>
    <div class="ucard-acts" style="margin-top:16px">${u.me ? '<p class="sub">Это ты.</p>' : '<button class="btn p" id="pfMsg">Написать сообщение</button><button class="btn" id="pfTask">Дать задачу</button>'}<button class="btn" data-close>Закрыть</button></div>`, (el, close) => {
    if ($('#pfMsg', el)) $('#pfMsg', el).onclick = () => { close(); msOpen(u.id); };
    if ($('#pfTask', el)) $('#pfTask', el).onclick = run(async () => { close(); await tkForm({ assignee: u.id, after: () => toast('Задача отправлена') }); });
  });
}
// фото в записи видны сразу (с водяным знаком для сотрудников), остальные файлы — кнопками
// видео в Ленте — сразу плеером: запуск, пауза, громкость, перемотка (Iliyar, 2026-12-18). Скачивание выключено;
// сотрудникам поверх — водяной знак, как в окне просмотра (feVideoMarks)
const feMedia = files => {
  const fs = files || [], im = fs.filter(f => f.kind === 'image'), vd = fs.filter(f => f.kind === 'video');
  return (im.length ? `<div class="fe-imgs">${im.map(f => `<img src="/api/attachments/${f.id}" alt="${esc(f.name)}" loading="lazy" data-file='${esc(JSON.stringify(f))}'>`).join('')}</div>` : '')
    + (vd.length ? `<div class="fe-vids">${vd.map(f => `<div class="fe-vid"><video src="/api/attachments/${f.id}" controls preload="metadata" playsinline tabindex="0" controlsList="nodownload noremoteplayback" disablePictureInPicture aria-label="${esc(f.name)}"></video><span class="fe-play" aria-hidden="true"></span><span class="sub">${tkFileIcon('video')} ${esc(f.name)} · ${tkSize(f.size)}</span></div>`).join('')}</div>` : '')
    + tkFiles(fs.filter(f => f.kind !== 'image' && f.kind !== 'video'));
};
function feVideoMarks(root) {
  const wm = tkIsDir() ? '' : wmLine();
  $$('.fe-vid', root).forEach(box => {
    const v = box.querySelector('video');
    if (v && !tkIsDir()) v.oncontextmenu = e => e.preventDefault(); // без «Сохранить видео как»
    if (v && !v.dataset.yt) { // как у Ютуба: большая кнопка, клавиши, одно видео играет за раз
      v.dataset.yt = 1;
      v.onplay = () => { box.classList.add('playing'); $$('.fe-vid video').forEach(o => { if (o !== v && !o.paused) o.pause(); }); };
      v.onpause = v.onended = () => box.classList.remove('playing');
      v.onkeydown = e => {
        const k = e.key.toLowerCase();
        if (k === ' ' || k === 'k') { v.paused ? v.play() : v.pause(); }
        else if (k === 'arrowright' || k === 'l') v.currentTime = Math.min(v.duration || 0, v.currentTime + (k === 'l' ? 10 : 5));
        else if (k === 'arrowleft' || k === 'j') v.currentTime = Math.max(0, v.currentTime - (k === 'j' ? 10 : 5));
        else if (k === 'arrowup') v.volume = Math.min(1, v.volume + 0.1);
        else if (k === 'arrowdown') v.volume = Math.max(0, v.volume - 0.1);
        else if (k === 'm') v.muted = !v.muted;
        else if (k === 'f') { document.fullscreenElement ? document.exitFullscreen() : v.requestFullscreen && v.requestFullscreen(); }
        else return;
        e.preventDefault(); e.stopPropagation();
      };
    }
    if (!wm || box.querySelector('.wm')) return;
    const c = document.createElement('canvas'); c.width = 900; c.height = 500;
    drawWM(c.getContext('2d'), c.width, c.height, wm);
    const o = document.createElement('div'); o.className = 'wm'; o.style.backgroundImage = `url(${c.toDataURL()})`;
    box.appendChild(o);
  });
}

function feText(body, mentions) {
  let h = esc(body);
  for (const m of (mentions || []).slice().sort((a, b) => b.label.length - a.label.length)) {
    if (!m.label) continue;
    h = h.split(esc('@' + m.label)).join(`<span class="fe-ment">${esc('@' + m.label)}</span>`);
  }
  return h;
}

function fePostHTML(p) {
  const isDir = tkIsDir();
  if (p.kind === 'event') {
    return `<div class="fe-post ev" data-post="${p.id}"><div class="fe-head"><span class="fe-ava ev">Q</span><div class="t"><b>Событие в программе</b><div class="sub">${tkAgo(p.created_at)}</div></div>
      ${p.can_delete ? '<button class="fe-act" data-pa="del" title="Удалить">✕</button>' : ''}</div>
      <div class="fe-body">${p.student ? `Студент: ${p.can_open ? `<a href="#" data-open="${p.student_id}"><b>${esc(p.student)}</b></a>` : `<b>${esc(p.student)}</b>`}. ` : ''}${esc(p.body)}</div></div>`;
  }
  const top = p.comments.filter(c => !c.parent_id || !p.comments.some(x => x.id === c.parent_id));
  const rootOf = c => { let x = c; for (let i = 0; i < 20 && x.parent_id; i++) { const n = p.comments.find(y => y.id === x.parent_id); if (!n) break; x = n; } return x.id; };
  const cm = c => `<div class="fe-cm ${c.parent_id ? 'reply' : ''}">${feAva(c.author, c.author_id, 'sm')}<div class="fe-cmb"><div class="fe-bub">${feWho(c.author, c.author_id)}<p>${feText(c.body, c.mentions)}</p></div>
    <span class="sub">${tkAgo(c.created_at)} · <a href="#" data-reply="${c.id}" data-rname="${esc(c.author)}">Ответить</a>${c.can_delete ? ` · <a href="#" data-cdel="${c.id}">Удалить</a>` : ''}</span></div></div>`;
  const comments = top.map(c => cm(c) + p.comments.filter(r => r.id !== c.id && rootOf(r) === c.id).map(cm).join('')).join('');
  const reply = FE.reply[p.id];
  const rc = e => (p.reactions || []).find(r => r.emoji === e) || { count: 0, by: [] };
  const like = rc('👍'), dis = rc('👎'), others = (p.reactions || []).filter(r => r.emoji !== '👍' && r.emoji !== '👎');
  const role = feRole(p.author_id);
  return `<div class="fe-post ${p.important ? 'imp' : ''} ${p.pinned ? 'pin' : ''}" data-post="${p.id}">
    <div class="fe-head">${feAva(p.author, p.author_id)}<div class="t">${feWho(p.author, p.author_id)}
      ${p.pinned ? ' <span class="tag acc">' + ic('pin') + ' закреплено</span>' : ''}${p.important ? ' <span class="tag bad">важное</span>' : ''}${p.imported ? ' <span class="tag">из Бугмашины</span>' : ''}
      <div class="sub">${role ? esc(role) + ' · ' : ''}${tkAgo(p.created_at)}</div></div>
      ${isDir || p.can_delete ? '<button class="fe-act" data-pa="more" title="Ещё" aria-label="Ещё">⋯</button>' : ''}</div>
    ${p.body ? `<div class="fe-body">${feText(p.body, p.mentions)}</div>` : ''}
    ${p.repost ? `<div class="fe-quote"><span class="sub">${p.repost.author ? `<b>${esc(p.repost.author)}</b> · ${tkAgo(p.repost.created_at)}` : ''}</span><div class="fe-body" style="margin-top:2px">${feText(p.repost.body, p.repost.mentions)}</div>${tkFiles(p.repost.files)}</div>` : ''}
    ${feMedia(p.files)}
    ${p.mentions.length ? `<div class="sub" style="margin-top:6px">Отмечены: ${p.mentions.map(m => esc(m.label)).join(', ')}</div>` : ''}
    ${p.important ? (p.ack_yes ? `<div class="fe-ack">Прочитали (${p.ack_yes.length}): ${esc(p.ack_yes.join(', ') || '—')}<br><b>Ещё не прочитали (${p.ack_no.length}):</b> ${esc(p.ack_no.join(', ') || 'все прочитали')}</div>`
      : p.author_id === S.me.id ? '' : p.acked ? '<div class="fe-ack" style="background:var(--okb)">✓ Ты прочитал</div>' : '<div class="fe-ack">Директор просит подтвердить, что ты прочитал. <button class="btn sm p" data-pa="ack">Я прочитал</button></div>') : ''}
    ${like.count || dis.count || others.length || p.comments.length ? `<div class="fe-sum">${like.count ? `<span class="fe-n" title="${esc(like.by.join(', '))}">${ic('like')} ${like.count}</span>` : ''}${dis.count ? `<span class="fe-n" title="${esc(dis.by.join(', '))}">${ic('dislike')} ${dis.count}</span>` : ''}
      ${others.map(r => `<button class="fe-emo1 ${p.my_reaction === r.emoji ? 'on' : ''}" data-react="${esc(r.emoji)}" title="${esc(r.by.join(', '))}">${esc(r.emoji)} ${r.count}</button>`).join('')}
      ${p.comments.length ? `<span style="margin-left:auto">${p.comments.length} ${plural(p.comments.length, 'комментарий', 'комментария', 'комментариев')}</span>` : ''}</div>` : ''}
    <div class="fe-acts">
      <button class="fe-act ${p.my_reaction === '👍' ? 'on' : ''}" data-react="👍">${ic('like')} <span>Нравится</span></button>
      <button class="fe-act ${p.my_reaction === '👎' ? 'on' : ''}" data-react="👎">${ic('dislike')} <span>Не нравится</span></button>
      <button class="fe-act" data-pa="cm">${ic('comment')} <span>Комментировать</span></button>
      ${!p.limited ? `<button class="fe-act" data-pa="share">${ic('share')} <span>Поделиться</span></button>` : ''}
      <button class="fe-act" data-pa="react" title="Другие реакции" aria-label="Другие реакции">${ic('smile')}</button></div>
    ${comments ? `<div class="fe-cms">${comments}</div>` : ''}
    <form class="fe-cf" data-cf="${p.id}">${feAva(S.me.name, 0, 'sm')}<input type="text" name="t" maxlength="3000" placeholder="${reply ? 'Ответ для ' + esc(reply.name) : 'Напиши комментарий…'}">${reply ? '<button type="button" class="btn sm" data-noreply title="Не отвечать">✕</button>' : ''}<button class="btn sm p">Отправить</button></form></div>`;
}


async function feLoad(more) {
  const last = FE.rows[FE.rows.length - 1];
  const d = await api('GET', `/api/feed?kind=${FE.kind}${more && last ? '&before=' + last.id : ''}`);
  if (more) FE.rows = FE.rows.concat(d.rows);
  else { FE.rows = d.rows; FE.pinned = d.pinned || []; FE.users = d.users || []; }
  FE.more = d.more;
}

async function viewFeed() {
  const isDir = tkIsDir();
  await feLoad(false);
  if (S.view !== 'feed') return;
  setBadge('feed', 0);
  const kinds = [['all', 'Всё'], ['important', 'Объявления'], ['post', 'Записи'], ['event', 'События'], ['mine', 'Мои и где меня отметили']];
  $('#main').innerHTML = `<div class="bar"><div><h1>${esc(hello())}!</h1><p class="sub">${todayLong()}</p></div></div>
    <div class="fe-grid"><div class="fe-col"><div class="panel fe-new"><div class="fe-newrow">${feAva(S.me.name, 0)}<textarea id="feBody" maxlength="5000" placeholder="${isDir ? 'Что нового? Объявление, новость, поздравление…' : (firstName(S.me.name) ? `${T('Что нового')}, ${esc(firstName(S.me.name))}?` : 'Что нового?')}"></textarea></div>
      <div class="fe-chips" id="feChips"></div>
      <div class="row fe-newbar">
        <label class="btn sm upl">${ic('image')} Фото или файл<input type="file" id="feFile" multiple accept=".pdf,.jpg,.jpeg,.png,.webp,.gif,.mp4,.mov,.webm"></label>
        <select id="feMent" style="width:auto"><option value="">@ Отметить коллегу</option>${FE.users.filter(u => !u.me).map(u => `<option value="${u.id}">${esc(u.label)}</option>`).join('')}</select>
        ${isDir ? '<label class="chk" style="border:0;padding:0"><input type="checkbox" id="feImp"> Важное: все должны отметить «Я прочитал»</label><label class="chk" style="border:0;padding:0"><input type="checkbox" id="fePin"> Закрепить сверху</label>' : ''}
        <button class="btn p" id="feSend" style="margin-left:auto">Опубликовать</button></div></div>
    <div class="filters" style="margin-bottom:10px">${kinds.map(([k, t]) => `<button data-kind="${k}" class="${FE.kind === k ? 'on' : ''}">${t}</button>`).join('')}</div>
    <div id="feList"></div></div><aside class="fe-side" id="feSide"></aside></div>`;
  feChips();
  feDraw();
  feSide();
  $$('[data-kind]').forEach(b => b.onclick = run(async () => { FE.kind = b.dataset.kind; await feLoad(false); $$('[data-kind]').forEach(x => x.classList.toggle('on', x === b)); feDraw(); }));
  $('#feMent').onchange = e => {
    const u = FE.users.find(x => x.id === +e.target.value); e.target.value = '';
    if (!u || FE.ment.some(m => m.id === u.id)) return;
    FE.ment.push({ id: u.id, label: u.label });
    const ta = $('#feBody'); ta.value += (ta.value && !/\s$/.test(ta.value) ? ' ' : '') + '@' + u.label + ' '; ta.focus();
    feChips();
  };
  $('#feFile').onchange = e => { feAddFiles([...e.target.files], feChips); e.target.value = ''; };
  $('#feSend').onclick = run(async () => {
    if (FE.files.some(f => !f.id)) throw new Error('Подожди, файл ещё загружается');
    const body = $('#feBody').value.trim();
    if (!body && !FE.files.length) throw new Error('Напиши текст или прикрепи файл');
    await api('POST', '/api/feed', { body, mentions: FE.ment.filter(m => body.includes('@' + m.label)).map(m => m.id), files: FE.files.map(f => f.id),
      important: !!($('#feImp') || {}).checked, pinned: !!($('#fePin') || {}).checked });
    FE.files = []; FE.ment = [];
    toast('Опубликовано');
    viewFeed();
  });
}

// загрузка файлов с прогрессом; список хранится в target (FE.files или MS.files)
function feAddFiles(list, redraw, target = FE.files) {
  for (const file of list) {
    const item = { name: file.name, p: 0 };
    if (/^image\/(jpeg|png|webp|gif)$/.test(file.type)) item.url = URL.createObjectURL(file); // превью фото до отправки
    target.push(item);
    tkUpload(file, p => { item.p = p; redraw(); })
      .then(d => { item.id = d.id; redraw(); })
      .catch(e => { target.splice(target.indexOf(item), 1); toast(e.message, true); redraw(); });
  }
  redraw();
}
function feChips() {
  const el = $('#feChips'); if (!el) return;
  el.innerHTML = FE.files.map((f, i) => f.url ? `<span class="ms-thumb"><img src="${f.url}" alt="">${f.id ? '' : `<i>${f.p}%</i>`}<button data-fx="${i}" title="Убрать">✕</button></span>` : `<span class="fe-chip">${ic('clip')} ${esc(f.name)}${f.id ? '' : ` · ${f.p}%`}<button data-fx="${i}" title="Убрать">✕</button></span>`).join('')
    + FE.ment.map((m, i) => `<span class="fe-chip">@${esc(m.label)}<button data-mx="${i}" title="Убрать">✕</button></span>`).join('');
  $$('[data-fx]', el).forEach(b => b.onclick = () => { FE.files.splice(+b.dataset.fx, 1); feChips(); });
  $$('[data-mx]', el).forEach(b => b.onclick = () => { FE.ment.splice(+b.dataset.mx, 1); feChips(); });
}

function feDraw() {
  const el = $('#feList'); if (!el) return;
  const all = FE.pinned.concat(FE.rows);
  el.innerHTML = all.map(fePostHTML).join('') + (FE.more ? '<button class="btn" id="feMore">Показать ещё</button>' : '') + (all.length ? '' : '<div class="panel sub">Здесь пока пусто.</div>');
  tkBindFiles(el);
  bindOpen(el);
  $$('[data-prof]', el).forEach(b => b.onclick = e => { e.preventDefault(); run(async () => { await openProfile(+b.dataset.prof); })(); }); // общий профиль (app.js)
  const isDir = tkIsDir();
  const refresh = async () => { const y = window.scrollY; await feLoad(false); feDraw(); window.scrollTo(0, y); };
  if ($('#feMore')) $('#feMore').onclick = run(async () => { await feLoad(true); feDraw(); });
  $$('[data-post]', el).forEach(pe => {
    const id = +pe.dataset.post, p = all.find(x => x.id === id); if (!p) return;
    $$('[data-pa]', pe).forEach(b => b.onclick = run(async () => {
      const a = b.dataset.pa;
      if (a === 'react') return menu(b, FE_REACTS.map(r => [r, run(async () => { await api('POST', `/api/feed/${id}/like`, { emoji: r }); refresh(); })]), { cls: 'emo' });
      if (a === 'cm') { const inp = $(`[data-cf="${id}"] input`, pe); if (inp) inp.focus(); return; }
      if (a === 'more') return menu(b, [...(isDir ? [[p.pinned ? 'Открепить' : 'Закрепить сверху', () => b.dispatchEvent(new CustomEvent('fe', { detail: 'pin' }))], [p.important ? 'Снять «важное»' : 'Сделать важным', () => b.dispatchEvent(new CustomEvent('fe', { detail: 'imp' }))]] : []),
        ...(p.can_delete ? [['Удалить запись', () => b.dispatchEvent(new CustomEvent('fe', { detail: 'del' }))]] : [])]);
      if (a === 'ack') { await api('POST', `/api/feed/${id}/ack`); toast('Спасибо, отмечено'); return refresh(); }
      if (a === 'pin') { await api('POST', `/api/feed/${id}/pin`, { pinned: !p.pinned }); return refresh(); }
      if (a === 'imp') { await api('POST', `/api/feed/${id}/pin`, { important: !p.important }); return refresh(); }
      if (a === 'del') return modal(`<h2>Удалить запись?</h2><p class="sub">Запись, комментарии и файлы удалятся насовсем.</p><div class="row"><button class="btn bad" id="y">Удалить</button><button class="btn" data-close>Отмена</button></div>`,
        (m, close) => { $('#y', m).onclick = run(async () => { await api('DELETE', '/api/feed/' + id); close(); toast('Запись удалена'); refresh(); }); });
      if (a === 'share') return modal(`<h2>Поделиться записью</h2><div class="fe-quote">${feText(p.body, p.mentions)}</div><label class="f" style="margin-top:10px">Твой комментарий (необязательно)<textarea id="shT"></textarea></label>
        <div class="row" style="margin-top:10px"><button class="btn p" id="y">Поделиться</button><button class="btn" data-close>Отмена</button></div>`,
        (m, close) => { $('#y', m).onclick = run(async () => { await api('POST', '/api/feed', { body: $('#shT', m).value, repost_of: id }); close(); toast('Опубликовано'); viewFeed(); }); });
    }));
    $$('[data-pa="more"]', pe).forEach(b => b.addEventListener('fe', e => { b.dataset.pa = e.detail; b.click(); b.dataset.pa = 'more'; }));
    $$('[data-react]', pe).forEach(b => b.onclick = run(async () => { await api('POST', `/api/feed/${id}/like`, { emoji: b.dataset.react }); refresh(); }));
    $$('[data-reply]', pe).forEach(a => a.onclick = e => { e.preventDefault(); FE.reply[id] = { id: +a.dataset.reply, name: a.dataset.rname }; feDraw(); const inp = $(`[data-cf="${id}"] input`); if (inp) inp.focus(); });
    $$('[data-cdel]', pe).forEach(a => a.onclick = run(async e => { e.preventDefault(); await api('DELETE', '/api/feed/comments/' + a.dataset.cdel); refresh(); }));
    const cf = $(`[data-cf="${id}"]`, pe);
    if (cf) {
      if ($('[data-noreply]', cf)) $('[data-noreply]', cf).onclick = () => { delete FE.reply[id]; feDraw(); };
      cf.onsubmit = run(async e => {
        e.preventDefault();
        const t = cf.t.value.trim(); if (!t) return;
        const r = FE.reply[id];
        const ment = FE.users.filter(u => t.includes('@' + u.label)).map(u => u.id);
        await api('POST', `/api/feed/${id}/comments`, { body: r ? `@${r.name} ${t}` : t, parent_id: r ? r.id : 0, mentions: ment });
        delete FE.reply[id];
        refresh();
      });
    }
  });
}

// ---------- Сообщения и общий чат ----------
const MS = { sel: 'all', list: null, rows: [], more: false, files: [], imp: false, q: '', lastKey: '' };

function msOpen(uid) { MS.sel = uid; S.view = 'messages'; render(); }

async function viewMessages() {
  MS.list = await api('GET', '/api/chats');
  if (S.view !== 'messages') return;
  const isDir = tkIsDir();
  $('#main').innerHTML = `<div class="bar"><div><h1>Сообщения</h1><p class="sub">${isDir ? ' Ты видишь и переписку сотрудников (только читаешь, это пишется в журнал).' : ''}</p></div>
    <button class="btn sm" id="msMute">${tkMuted() ? ic('belloff') + ' Звук выключен' : ic('bell') + ' Звук включён'}</button></div>
    <div class="ms"><div class="ms-side"><div class="srch ms-srch"><input type="search" id="msQ" placeholder="Найти сотрудника" value="${esc(MS.q)}"><button class="btn p sm" id="msNew" title="Начать переписку с сотрудником">${ic('edit')} Написать</button></div><div id="msSide"></div></div>
      <div class="ms-main" id="msMain"></div></div>`;
  $('#msMute').onclick = () => { try { localStorage.setItem('qoldau-mute', tkMuted() ? '0' : '1'); } catch (e) { } $('#msMute').innerHTML = tkMuted() ? ic('belloff') + ' Звук выключен' : ic('bell') + ' Звук включён'; };
  $('#msQ').oninput = e => { MS.q = e.target.value; msSide(); };
  $('#msNew').onclick = msNew;
  msSide();
  await msChat(true);
}

function msSide() {
  const L = MS.list, el = $('#msSide'); if (!el || !L) return;
  const q = MS.q.trim().toLowerCase();
  const hit = c => !q || (c.label + ' ' + (c.name || '')).toLowerCase().includes(q);
  // в списке только те, с кем есть переписка (и кого сейчас открыли); остальным — кнопка «Написать» или поиск
  const talk = c => !!(c.last_at || c.unread || c.id === MS.sel);
  const others = q ? L.contacts.filter(c => !talk(c) && hit(c)) : [];
  const cs = L.contacts.filter(c => talk(c) && hit(c))
    .sort((a, b) => (b.unread > 0) - (a.unread > 0) || (b.last_at || '').localeCompare(a.last_at || '') || msWho(a).localeCompare(msWho(b), 'ru'));
  const it = (key, av, title, sub, unread) => `<button class="ms-it ${String(MS.sel) === String(key) ? 'on' : ''}" data-sel="${esc(key)}"><span class="av"${/^\d+$/.test(String(key)) ? ` data-uid="${key}"` : ''}>${av}</span><span class="t"><b class="${unread ? 'u' : ''}">${title}</b>${sub}</span>${unread ? `<span class="cnt">${unread}</span>` : ''}</button>`;
  el.innerHTML = it('all', ic('comment'), 'Общий чат', `<span>${esc(L.all.last_text || 'Пишут все сотрудники')}</span>`, L.all.unread)
    + `<div class="ms-sec">Переписки</div>`
    + (cs.map(c => it(c.id, esc(initials(msWho(c))), esc(msWho(c)), msSub(c, esc(c.last_text)), c.unread)).join('')
      || `<p class="sub" style="padding:8px 12px">${q ? (others.length ? 'Переписки нет' : 'Никого не найдено') : 'Пока ни с кем не переписывались. Нажмите «Написать».'}</p>`)
    + (others.length ? `<div class="ms-sec">Написать новому</div>` + others.map(c => it(c.id, esc(initials(msWho(c))), esc(msWho(c)), msSub(c, 'Ещё не переписывались'), 0)).join('') : '')
    + (L.pairs && L.pairs.length ? `<div class="ms-sec">Переписки сотрудников</div>` + L.pairs.map(p => it('pair:' + p.a + '|' + p.b, ic('eye'), esc(p.a_label) + ' ↔ ' + esc(p.b_label), `<span>${p.count} ${plural(p.count, 'сообщение', 'сообщения', 'сообщений')} · ${tkAgo(p.last_at)}</span>`, 0)).join('') : '');
  $$('[data-sel]', el).forEach(b => b.onclick = run(async () => {
    const v = b.dataset.sel;
    MS.sel = /^\d+$/.test(v) ? +v : v; MS.files = []; MS.imp = false;
    msSide();
    await msChat(true);
  }));
  // правая кнопка мыши на сотруднике: его профиль, а директору — ещё «Удалить чат»
  $$('[data-sel]', el).forEach(b => {
    if (!/^\d+$/.test(b.dataset.sel)) return;
    const id = +b.dataset.sel;
    b.oncontextmenu = e => {
      e.preventDefault();
      menu(b, [['Профиль', run(async () => { await openProfile(id); })], ...(tkIsDir() ? [['Удалить чат', run(async () => { await msDelChat(id); })]] : [])], { at: { x: e.clientX, y: e.clientY } });
    };
  });
}

// msDelChat: удалить всю переписку с сотрудником (директор): у обоих, вместе с фото и файлами.
async function msDelChat(id) {
  if (!confirm('Удалить всю переписку с этим сотрудником? Она удалится и у вас, и у него вместе с фото и файлами. Вернуть нельзя.')) return;
  await api('DELETE', `/api/chats/dm/${id}`);
  toast('Переписка удалена');
  if (String(MS.sel) === String(id)) { MS.sel = 'all'; MS.files = []; MS.imp = false; }
  MS.list = await api('GET', '/api/chats');
  msSide();
  await msChat(true);
}

// в «Сообщениях» крупно ФИО, под ним должность (Iliyar, 2026-12-19); имени не видно — крупно должность
const msWho = c => c.name || c.label;
const msRole = c => c.name ? (S.meta.roles[c.role] || '') : '';
const msSub = (c, t) => (msRole(c) ? `<i>${esc(msRole(c))}</i>` : '') + `<span>${t || '&nbsp;'}</span>`;

// «Написать»: выбрать любого сотрудника и открыть переписку с ним
function msNew() {
  const L = MS.list; if (!L) return;
  modal(`<h2>Написать</h2><p class="sub">Кому написать?</p>
    <input type="search" id="msNewQ" placeholder="Найти сотрудника" style="width:100%;margin:6px 0 10px">
    <div class="ms-newl" id="msNewL"></div>
    <div class="row" style="margin-top:12px"><button type="button" class="btn" data-close>Отмена</button></div>`, (el, close) => {
    const draw = () => {
      const q = $('#msNewQ', el).value.trim().toLowerCase();
      const cs = L.contacts.filter(c => !q || (c.label + ' ' + (c.name || '')).toLowerCase().includes(q));
      $('#msNewL', el).innerHTML = cs.map(c => `<button class="ms-it" data-to="${c.id}"><span class="av" data-uid="${c.id}">${esc(initials(msWho(c)))}</span><span class="t"><b>${esc(msWho(c))}</b>${msSub(c, c.last_at ? esc(c.last_text) : 'Ещё не переписывались')}</span></button>`).join('')
        || '<p class="sub" style="padding:10px 12px">Никого не найдено</p>';
      $$('[data-to]', el).forEach(b => b.onclick = run(async () => {
        close();
        MS.sel = +b.dataset.to; MS.files = []; MS.imp = false; MS.q = '';
        if ($('#msQ')) $('#msQ').value = '';
        msSide();
        await msChat(true);
      }));
    };
    $('#msNewQ', el).oninput = draw;
    draw();
    $('#msNewQ', el).focus();
  });
}

function msURL(before) {
  const b = before ? 'before=' + before : '';
  if (MS.sel === 'all') return '/api/chats/all' + (b ? '?' + b : '');
  if (String(MS.sel).startsWith('pair:')) {
    const [a, c] = String(MS.sel).slice(5).split('|');
    return `/api/chats/pair?a=${encodeURIComponent(a)}&b=${encodeURIComponent(c)}${b ? '&' + b : ''}`;
  }
  return `/api/chats/dm/${MS.sel}${b ? '?' + b : ''}`;
}

async function msChat(first) {
  const main = $('#msMain'); if (!main) return;
  if (first && MS.rec) msVoiceStop(false); // открыл другой чат — запись не отправляем
  const L = MS.list, isDir = tkIsDir();
  const pair = String(MS.sel).startsWith('pair:');
  let title = 'Общий чат', role = '', sub = 'Видят и пишут все сотрудники, директор и администратор';
  if (pair) { const p = (L.pairs || []).find(x => 'pair:' + x.a + '|' + x.b === MS.sel); title = p ? `${p.a_label} ↔ ${p.b_label}` : 'Переписка'; sub = 'Только чтение'; }
  else if (MS.sel !== 'all') {
    const c = L.contacts.find(x => x.id === MS.sel);
    if (!c) { MS.sel = 'all'; return msChat(first); }
    title = msWho(c); role = msRole(c); sub = 'Личная переписка: видите вы двое и директор';
  }
  if (first) {
    // личная переписка: имя вверху — кнопка, открывает профиль сотрудника (app.js, openProfile)
    const prof = !pair && MS.sel !== 'all';
    main.innerHTML = `<div class="ms-head"><div class="t">${prof ? `<button type="button" class="ms-prof" id="msProf" title="Открыть профиль">${esc(title)}</button>` : esc(title)}<div class="sub" style="font-weight:400">${role ? `<span>${esc(role)}</span> · ` : ''}<span>${esc(sub)}</span></div></div>${isDir && MS.sel !== 'all' ? '<button class="btn sm" id="msDelChat" title="Удалить всю переписку">Удалить переписку</button>' : ''}</div>
      <div class="ms-msgs" id="msMsgs"><p class="sub">Загрузка…</p></div>
      ${pair ? '' : `<div class="ms-form"><div class="ms-chips" id="msChips"></div>
        <div class="ms-rec" id="msRecBar" hidden><span class="ms-recdot"></span><b id="msRecT">0:00</b><span class="sub">Идёт запись голосового…</span>
          <button class="btn" id="msRecX">Отмена</button><button class="btn p" id="msRecGo">Отправить голосовое</button></div>
        <div class="row" id="msRow">
        <label class="btn ic upl ms-ic" title="Фото, видео или PDF">${ic('clip')}<input type="file" id="msFile" multiple accept=".pdf,.jpg,.jpeg,.png,.webp,.gif,.mp4,.mov,.webm"></label>
        <textarea id="msText" maxlength="5000" placeholder="Напиши сообщение…"></textarea>
        ${msCanVoice() ? '<button class="btn ic ms-ic" id="msMic" title="Записать голосовое сообщение" aria-label="Записать голосовое">' + ic('mic') + '</button>' : ''}
        <div style="display:grid;gap:4px">${isDir && MS.sel !== 'all' ? `<label class="sub" style="display:flex;gap:4px;align-items:center"><input type="checkbox" id="msImp" ${MS.imp ? 'checked' : ''}> Важное</label>` : ''}<button class="btn p" id="msSend">Отправить</button></div></div></div>`}`;
    if ($('#msProf')) $('#msProf').onclick = run(async () => { await openProfile(MS.sel); });
    if ($('#msDelChat')) $('#msDelChat').onclick = run(async () => {
      if (!confirm(pair ? 'Удалить всю переписку этих сотрудников? Она удалится у обоих вместе с фото и файлами. Вернуть нельзя.'
        : 'Удалить всю переписку с этим сотрудником? Она удалится и у вас, и у него вместе с фото и файлами. Вернуть нельзя.')) return;
      await api('DELETE', msURL());
      toast('Переписка удалена');
      MS.sel = 'all'; MS.files = []; MS.imp = false;
      MS.list = await api('GET', '/api/chats');
      msSide();
      await msChat(true);
    });
    if (!pair) {
      const send = run(async () => {
        if (MS.files.some(f => !f.id)) throw new Error('Подожди, файл ещё загружается');
        const body = $('#msText').value.trim();
        if (!body && !MS.files.length) return;
        const url = MS.sel === 'all' ? '/api/chats/all' : `/api/chats/dm/${MS.sel}`;
        $('#msSend').disabled = true;
        try { await api('POST', url, { body, files: MS.files.map(f => f.id), important: !!($('#msImp') || {}).checked }); }
        finally { if ($('#msSend')) $('#msSend').disabled = false; }
        $('#msText').value = ''; MS.files.forEach(f => f.url && URL.revokeObjectURL(f.url)); MS.files = []; MS.imp = false; if ($('#msImp')) $('#msImp').checked = false;
        msChipsDraw();
        await msRefresh(true);
      });
      $('#msSend').onclick = send;
      $('#msText').onkeydown = e => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send(); } };
      $('#msFile').onchange = e => { feAddFiles([...e.target.files], msChipsDraw, MS.files); e.target.value = ''; };
      if ($('#msMic')) $('#msMic').onclick = run(() => msVoiceStart(MS.sel === 'all' ? '/api/chats/all' : `/api/chats/dm/${MS.sel}`));
      $('#msRecX').onclick = () => msVoiceStop(false);
      $('#msRecGo').onclick = () => msVoiceStop(true);
      if ($('#msImp')) $('#msImp').onchange = e => { MS.imp = e.target.checked; };
      msChipsDraw();
      $('#msText').focus();
    }
  }
  const d = await api('GET', msURL());
  MS.rows = d.rows; MS.more = d.more;
  msDraw(true);
  // открыл чат — прочитал: обновляем счётчики
  if (!pair) { msMarkRead(); tkPoll(true); }
}

function msMarkRead() {
  const L = MS.list; if (!L) return;
  if (MS.sel === 'all') L.all.unread = 0;
  else { const c = L.contacts.find(x => x.id === MS.sel); if (c) c.unread = 0; }
  msSide();
}

function msChipsDraw() {
  const el = $('#msChips'); if (!el) return;
  el.innerHTML = MS.files.map((f, i) => f.url ? `<span class="ms-thumb"><img src="${f.url}" alt="">${f.id ? '' : `<i>${f.p}%</i>`}<button data-fx="${i}" title="Убрать">✕</button></span>`
    : `<span class="fe-chip">${ic('clip')} ${esc(f.name)}${f.id ? '' : ` · ${f.p}%`}<button data-fx="${i}" title="Убрать">✕</button></span>`).join('');
  $$('[data-fx]', el).forEach(b => b.onclick = () => { const [f] = MS.files.splice(+b.dataset.fx, 1); if (f && f.url) URL.revokeObjectURL(f.url); msChipsDraw(); });
  const t = $('#msText'); if (t) t.placeholder = MS.files.some(f => f.url) ? 'Подпись к фото (можно не писать)…' : 'Напиши сообщение…';
}
// голосовые: запись с микрофона (webm), отправляется файлом voice-….webm и играет прямо в чате.
// Микрофон есть только на защищённом адресе: в окне программы (app_windows.go) и на сервере.
const msCanVoice = () => !!(navigator.mediaDevices && navigator.mediaDevices.getUserMedia && window.MediaRecorder);
async function msVoiceStart(url) {
  if (MS.rec) return;
  let stream;
  try { stream = await navigator.mediaDevices.getUserMedia({ audio: true }); }
  catch (e) { throw new Error(e && e.name === 'NotFoundError' ? 'Микрофон не найден. Подключи микрофон или наушники с микрофоном.' : 'Нет доступа к микрофону. Разреши микрофон для Qoldau и попробуй ещё раз.'); }
  const type = MediaRecorder.isTypeSupported('audio/webm;codecs=opus') ? 'audio/webm;codecs=opus' : 'audio/webm';
  const rec = new MediaRecorder(stream, { mimeType: type }), parts = [];
  const R = MS.rec = { rec, url, t0: Date.now(), send: false };
  rec.ondataavailable = e => { if (e.data && e.data.size) parts.push(e.data); };
  rec.onstop = async () => {
    stream.getTracks().forEach(t => t.stop()); clearInterval(R.timer);
    if (MS.rec === R) MS.rec = null;
    msRecDraw();
    if (!R.send) return;
    if (Date.now() - R.t0 < 1000) return toast('Голосовое слишком короткое: нажми на микрофон и говори', true);
    const d = new Date(), p2 = n => String(n).padStart(2, '0');
    const file = new File([new Blob(parts, { type: 'audio/webm' })], `voice-${d.getFullYear()}${p2(d.getMonth() + 1)}${p2(d.getDate())}-${p2(d.getHours())}${p2(d.getMinutes())}${p2(d.getSeconds())}.webm`, { type: 'audio/webm' });
    try { const f = await tkUpload(file); await api('POST', R.url, { body: '', files: [f.id] }); await msRefresh(true); }
    catch (e) { toast(e.message, true); }
  };
  R.timer = setInterval(() => { msRecDraw(); if (Date.now() - R.t0 > 5 * 60000) msVoiceStop(true); }, 250); // не длиннее 5 минут
  rec.start(250);
  msRecDraw();
}
function msVoiceStop(send) { const R = MS.rec; if (!R) return; R.send = send; if (R.rec.state !== 'inactive') R.rec.stop(); }
function msRecDraw() {
  const bar = $('#msRecBar'), row = $('#msRow'); if (!bar || !row) return;
  bar.hidden = !MS.rec; row.hidden = !!MS.rec;
  if (MS.rec) { const s = Math.floor((Date.now() - MS.rec.t0) / 1000); $('#msRecT').textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`; }
}
// фото и видео прямо в сообщении, голосовые — плеером, остальные файлы — кнопками
const msIsVoice = f => f.kind === 'video' && /^voice-/.test(f.name);
function msMedia(files) {
  const fs = files || [], im = fs.filter(f => f.kind === 'image'), vo = fs.filter(msIsVoice), vid = fs.filter(f => f.kind === 'video' && !msIsVoice(f));
  return (im.length ? `<div class="ms-imgs ${im.length > 1 ? 'many' : ''}">${im.map(f => `<img src="/api/attachments/${f.id}" alt="${esc(f.name)}" loading="lazy" data-file='${esc(JSON.stringify(f))}'>`).join('')}</div>` : '')
    + vid.map(f => `<video class="ms-vid" src="/api/attachments/${f.id}" controls preload="metadata" controlslist="nodownload"></video>`).join('')
    + vo.map(f => `<div class="ms-voice">${ic('mic')}<audio src="/api/attachments/${f.id}" controls preload="metadata" controlslist="nodownload"></audio></div>`).join('')
    + tkFiles(fs.filter(f => f.kind !== 'image' && f.kind !== 'video'));
}

function msDraw(toBottom) {
  const el = $('#msMsgs'); if (!el) return;
  const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
  const showWho = MS.sel === 'all' || String(MS.sel).startsWith('pair:');
  let day = '';
  const html = MS.rows.map(m => {
    let sep = '';
    if (m.created_at.slice(0, 10) !== day) { day = m.created_at.slice(0, 10); sep = `<div class="ms-day">${day === today() ? 'Сегодня' : fd(day)}</div>`; }
    if (m.deleted) return sep + `<div class="ms-b del ${m.mine ? 'me' : ''}">Сообщение удалено${m.deleted_by ? ` (${esc(m.deleted_by)})` : ''}<div class="tm">${ft(m.created_at)}</div></div>`;
    const ticks = m.room === 'dm' && m.mine ? (m.read_at ? ' ✓✓' : ' ✓') : '';
    return sep + `<div class="ms-b ${m.mine ? 'me' : ''} ${m.important ? 'imp' : ''}" data-mid="${m.id}">
      ${m.can_delete ? `<button class="x" data-mdel="${m.id}" title="Удалить сообщение">✕</button>` : ''}
      ${showWho && !m.mine ? `<div class="who">${esc(m.sender)}${String(MS.sel).startsWith('pair:') ? ' → ' + esc(m.recipient) : ''}</div>` : ''}
      ${m.important ? `<div class="who" style="color:var(--bad)">${ic('alert')} Важное</div>` : ''}${m.imported ? '<div class="sub">из Бугмашины</div>' : ''}${msMedia(m.files)}${m.body ? `<div class="ms-t">${esc(m.body)}</div>` : ''}
      <div class="tm">${ft(m.created_at)}${ticks}</div></div>`;
  }).join('');
  el.innerHTML = (MS.more ? '<div style="text-align:center"><button class="btn sm" id="msOlder">Показать раньше</button></div>' : '') + (html || '<div class="ms-empty">Сообщений пока нет. Напиши первым.</div>');
  tkBindFiles(el);
  if (toBottom || atBottom) {
    el.scrollTop = el.scrollHeight;
    // фото и видео догружаются позже и растягивают чат: остаёмся внизу, у последнего сообщения
    $$('img, video', el).forEach(x => x.addEventListener(x.tagName === 'IMG' ? 'load' : 'loadedmetadata', () => { el.scrollTop = el.scrollHeight; }, { once: true }));
  }
  if ($('#msOlder')) $('#msOlder').onclick = run(async () => {
    const h = el.scrollHeight;
    const d = await api('GET', msURL(MS.rows[0].id));
    MS.rows = d.rows.concat(MS.rows); MS.more = d.more;
    msDraw(false);
    el.scrollTop = el.scrollHeight - h;
  });
  $$('[data-mdel]', el).forEach(b => b.onclick = () => modal(`<h2>Удалить сообщение?</h2><p class="sub">Текст и файлы удалятся насовсем, на месте сообщения будет «Сообщение удалено».</p>
    <div class="row"><button class="btn bad" id="y">Удалить</button><button class="btn" data-close>Отмена</button></div>`, (m, close) => {
    $('#y', m).onclick = run(async () => { await api('DELETE', '/api/messages/' + b.dataset.mdel); close(); await msRefresh(); });
  }));
}

// обновить открытый чат и список собеседников, не трогая то, что человек печатает
async function msRefresh(toBottom) {
  if (S.view !== 'messages' || !$('#msMsgs') || document.hidden) return;
  const pair = String(MS.sel).startsWith('pair:');
  const [L, d] = await Promise.all([api('GET', '/api/chats'), pair ? null : api('GET', msURL())]);
  if (S.view !== 'messages') return;
  MS.list = L;
  msSide();
  if (d) {
    // уже загруженные ранние сообщения не теряем
    const older = MS.rows.filter(m => d.rows.length && m.id < d.rows[0].id);
    MS.rows = older.concat(d.rows);
    if (!older.length) MS.more = d.more;
    msDraw(toBottom);
    msMarkRead();
  }
}
// пока открыт раздел «Сообщения», чат обновляется сам (на случай, если окно пропустило уведомление)
setInterval(() => { if (S.me && S.view === 'messages' && !$('.modal') && !document.hidden) msRefresh(); }, 20000);
