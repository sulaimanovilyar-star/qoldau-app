
// ДЕМО: просмотр документов. В настоящей программе PDF рисует встроенный pdf.js, а фото
// приходят с сервера уже с водяным знаком. Здесь выдуманные документы рисуются как образец страницы.
window.__demoViewDoc = async function (id) {
  const isDir = S.me.role === 'director';
  const doc = S.card.docs.find(x => x.id === id); if (!doc) return;
  const info = (window.__demoDoc && window.__demoDoc(id)) || {};
  if (window.__demoAuditDoc) window.__demoAuditDoc(id);
  const sl = slot(doc.slot);
  const v = document.createElement('div');
  v.className = 'viewer';
  v.innerHTML = `<div class="vh"><div><b>${esc(sl ? sl.title : doc.name)}</b> <span class="sub">${esc(doc.name)} · версия ${doc.version}</span></div>
    <div class="row">${isDir ? '<button class="btn" data-dl>Скачать</button>' : '<span class="sub">Только просмотр. Скачивание и печать отключены.</span>'}<button class="btn" data-x>✕ Закрыть</button></div></div>
    <div class="vb"></div>`;
  document.body.appendChild(v);
  const close = () => { v.remove(); document.removeEventListener('keydown', esc1, true); };
  const esc1 = e => { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
  document.addEventListener('keydown', esc1, true);
  v.querySelector('[data-x]').onclick = close;
  if (v.querySelector('[data-dl]')) v.querySelector('[data-dl]').onclick = () => toast('В демо файлы не скачиваются. Директор в настоящей программе скачивает оригинал.');
  v.addEventListener('contextmenu', e => { if (!isDir) e.preventDefault(); });
  const body = v.querySelector('.vb');
  const wm = isDir ? '' : wmLine() + ' · 192.168.1.' + (20 + S.me.id % 30);
  const W = 900, H = 1270;
  const c = document.createElement('canvas'); c.width = W; c.height = H; c.style.width = Math.min(W, body.clientWidth - 40) + 'px';
  const ctx = c.getContext('2d');
  ctx.fillStyle = '#fff'; ctx.fillRect(0, 0, W, H);
  const blob = info.blob;
  if (blob && /^image\//.test(blob.type)) {
    const img = await new Promise((res, rej) => { const i = new Image(); i.onload = () => res(i); i.onerror = rej; i.src = URL.createObjectURL(blob); }).catch(() => null);
    if (img) { const k = Math.min(W / img.width, 1); c.height = Math.round(img.height * k); ctx.fillStyle = '#fff'; ctx.fillRect(0, 0, W, c.height); ctx.drawImage(img, (W - img.width * k) / 2, 0, img.width * k, img.height * k); }
  } else {
    // образец страницы документа
    ctx.fillStyle = '#1d2330'; ctx.font = 'bold 34px serif'; ctx.textAlign = 'center';
    ctx.fillText((sl ? sl.title : doc.name).toUpperCase(), W / 2, 110);
    ctx.font = '22px serif'; ctx.fillText(info.student || '', W / 2, 160);
    ctx.textAlign = 'left'; ctx.fillStyle = '#556';
    ctx.font = '18px serif';
    const lines = blob ? ['Это твой загруженный файл: ' + doc.name, 'В демо PDF и видео не рисуются, в настоящей программе', 'документ откроется здесь целиком, страница за страницей.'] : ['Образец страницы документа (данные выдуманные).', 'В настоящей программе здесь будет сам документ,', 'страница за страницей.'];
    lines.forEach((t, i) => ctx.fillText(t, 80, 240 + i * 34));
    ctx.fillStyle = '#c9ced8';
    for (let y = 380; y < H - 120; y += 34) ctx.fillRect(80, y, W - 160 - ((y * 7) % 180), 12);
    ctx.strokeStyle = '#2b4f9e'; ctx.lineWidth = 3; ctx.beginPath(); ctx.arc(W - 190, H - 200, 70, 0, Math.PI * 2); ctx.stroke();
  }
  if (wm) drawWM(ctx, c.width, c.height, wm);
  body.appendChild(c);
};
