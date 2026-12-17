// Мост CRM ↔ сервер Qoldau (crm.go).
// CRM написана под window.claude.use(...) — здесь то же самое, только данные идут на сервер Qoldau:
// db — записи CRM, user — сотрудники Qoldau, assets — файлы в карточках, downloads — сохранение файлов.
// WhatsApp в программе Qoldau есть свой (раздел WhatsApp), поэтому mcp здесь нет.
(function () {
  'use strict';
  // подсказки прошлых вводов браузера не показываем (как в Qoldau, app.js): в них чужие имена и телефоны
  document.addEventListener('focusin', e => {
    const t = e.target;
    if ((t.tagName === 'INPUT' || t.tagName === 'TEXTAREA') && !t.hasAttribute('autocomplete')) t.setAttribute('autocomplete', 'off');
  }, true);
  const H = { 'X-Qoldau': '1' };
  async function req(method, url, body, headers) {
    const r = await fetch(url, { method, credentials: 'same-origin', headers: { ...H, ...(headers || {}) }, body });
    let j = null; try { j = await r.json(); } catch (e) { }
    if (r.status === 401) { try { parent.location.reload(); } catch (e) { } }
    if (!r.ok) throw new Error((j && j.error) || ('Ошибка ' + r.status));
    return j;
  }
  const json = b => JSON.stringify(b);
  const JH = { 'Content-Type': 'application/json' };

  /* ---------- db: копия записей в памяти + «что изменилось» раз в 4 секунды ---------- */
  const store = {}; // col -> Map(id -> data)
  const loaded = {}; // col -> Promise
  let seq = 0, polling = false, timer = null;
  const listeners = new Set(); // {col, fn, q}

  function snapOf(col, q) {
    let docs = [...(store[col] || new Map()).values()];
    if (q && q.where) docs = docs.filter(d => { const v = d[q.where.f]; return q.where.op === '<' ? v < q.where.v : q.where.op === '>' ? v > q.where.v : q.where.op === '==' ? v === q.where.v : true; });
    if (q && q.order) { const { f, dir } = q.order; docs.sort((a, b) => (a[f] < b[f] ? -1 : a[f] > b[f] ? 1 : 0) * (dir === 'desc' ? -1 : 1)); }
    if (q && q.limit) docs = docs.slice(0, q.limit);
    return { docs: docs.map(d => ({ id: d.id, data: () => d })), metadata: { fromCache: false, hasPendingWrites: false } };
  }
  function emit(cols) { for (const l of listeners) if (!cols || cols.has(l.col)) { try { l.fn(snapOf(l.col, l.q)); } catch (e) { console.error(e); } } }

  function load(col) {
    if (!loaded[col]) loaded[col] = req('GET', '/api/crm/docs/' + encodeURIComponent(col)).then(r => {
      const m = new Map(); for (const d of r.docs) m.set(d.id, { ...d.data, id: d.id });
      store[col] = m; if (!seq || r.seq < seq) seq = seq || r.seq;
      startPoll(); return m;
    }).catch(e => { delete loaded[col]; throw e; });
    return loaded[col];
  }
  function startPoll() { if (!timer) timer = setInterval(poll, 4000); }
  async function poll() {
    if (polling || document.hidden && Math.random() < 0.7) return; polling = true;
    try {
      const r = await req('GET', '/api/crm/changes?since=' + seq);
      if (r.reset) { // изменений слишком много — перечитать всё
        const cols = Object.keys(loaded); for (const c of cols) delete loaded[c];
        await Promise.all(cols.map(load)); seq = r.seq; emit(); return;
      }
      const ch = new Set();
      for (const it of r.items || []) {
        if (!store[it.col]) continue;
        if (it.deleted) store[it.col].delete(it.id); else store[it.col].set(it.id, { ...it.data, id: it.id });
        ch.add(it.col);
      }
      seq = r.seq; if (ch.size) emit(ch);
    } catch (e) { } finally { polling = false; }
  }
  // seq: берём наименьший из загруженных, чтобы не пропустить изменения между запросами
  function query(col, q) {
    return {
      where: (f, op, v) => query(col, { ...q, where: { f, op, v } }),
      orderBy: (f, dir) => query(col, { ...q, order: { f, dir } }),
      limit: n => query(col, { ...q, limit: n }),
      get: () => load(col).then(() => snapOf(col, q)),
      onSnapshot(fn, err) {
        const l = { col, fn, q }; listeners.add(l);
        load(col).then(() => { if (listeners.has(l)) fn(snapOf(col, q)); }).catch(e => err && err(e));
        return () => listeners.delete(l);
      },
    };
  }
  const db = {
    collection: col => query(col, null),
    doc(path) {
      const [col, id] = String(path).split('/');
      const url = '/api/crm/docs/' + encodeURIComponent(col) + '/' + encodeURIComponent(id);
      return {
        async set(data) {
          const r = await req('PUT', url, json(data), JH);
          if (store[col]) { store[col].set(id, { ...data, id }); emit(new Set([col])); }
          return r;
        },
        async delete() {
          const r = await req('DELETE', url);
          if (store[col]) { store[col].delete(id); emit(new Set([col])); }
          return r;
        },
        async get() { await load(col); const d = store[col].get(id); return { id, exists: !!d, data: () => d }; },
      };
    },
  };

  /* ---------- user ---------- */
  const user = {
    me: () => req('GET', '/api/crm/me'),
    profiles: ids => req('POST', '/api/crm/profiles', json({ ids }), JH),
    search: q => req('GET', '/api/crm/users?q=' + encodeURIComponent(q || '')),
  };

  /* ---------- assets ---------- */
  const assets = {
    upload: (blob, o) => req('POST', '/api/crm/assets', blob, { 'Content-Type': (o && o.type) || blob.type || 'application/octet-stream' }),
    delete: id => req('DELETE', '/api/crm/assets/' + encodeURIComponent(id)),
  };

  /* ---------- downloads: обычное сохранение файла ---------- */
  const downloads = {
    async save({ filename, data }) {
      const blob = data instanceof Blob ? data : new Blob([data]);
      const a = document.createElement('a'); a.href = URL.createObjectURL(blob); a.download = filename || 'file';
      document.body.appendChild(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(a.href), 30000);
      return { ok: true };
    },
  };

  const NS = { db, user, assets, downloads };
  window.claude = { use: n => NS[n] ? Promise.resolve(NS[n]) : Promise.reject(new Error('Нет в программе Qoldau: ' + n)) };
  window.QOLDAU_EMBED = true;
})();
