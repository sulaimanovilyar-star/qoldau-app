// Демо: CRM без сервера. Вместо web/crm/host.js — записи в памяти страницы (сбрасываются при перезагрузке),
// роль берётся из того, кто вошёл в демо Qoldau. При первом открытии CRM подставляется пример данных.
(function () {
  'use strict';
  const P = window.parent || window;
  const store = P.__demoCrmStore || (P.__demoCrmStore = {});
  const listeners = new Set();
  const col = c => store[c] || (store[c] = new Map());
  const snap = (c, q) => {
    let d = [...col(c).values()];
    if (q && q.where) d = d.filter(x => q.where.op === '<' ? x[q.where.f] < q.where.v : q.where.op === '>' ? x[q.where.f] > q.where.v : x[q.where.f] === q.where.v);
    if (q && q.order) { const { f, dir } = q.order; d.sort((a, b) => (a[f] < b[f] ? -1 : a[f] > b[f] ? 1 : 0) * (dir === 'desc' ? -1 : 1)); }
    if (q && q.limit) d = d.slice(0, q.limit);
    return { docs: d.map(x => ({ id: x.id, data: () => x })), metadata: { fromCache: false } };
  };
  const emit = c => { for (const l of listeners) if (l.c === c) try { l.fn(snap(c, l.q)); } catch (e) { console.error(e); } };
  const query = (c, q) => ({
    where: (f, op, v) => query(c, { ...q, where: { f, op, v } }),
    orderBy: (f, dir) => query(c, { ...q, order: { f, dir } }),
    limit: n => query(c, { ...q, limit: n }),
    get: () => Promise.resolve(snap(c, q)),
    onSnapshot(fn) { const l = { c, fn, q }; listeners.add(l); setTimeout(() => listeners.has(l) && fn(snap(c, q))); return () => listeners.delete(l); },
  });
  const me = P.__crmMe || { id: 1, name: 'Директор', role: 'director' };
  const uid = 'u' + me.id;
  const crmRole = me.role === 'director' || me.role === 'admin' ? 'admin' : me.role === 'rop' ? 'head' : 'manager';
  const db = {
    collection: c => query(c, null),
    doc(path) {
      const [c, id] = String(path).split('/');
      return {
        set(d) { const o = col(c).get(id); col(c).set(id, { ...JSON.parse(JSON.stringify(d)), id, by: (o && o.by) || uid, updBy: uid }); emit(c); return Promise.resolve(); },
        delete() { col(c).delete(id); emit(c); return Promise.resolve(); },
        get() { const d = col(c).get(id); return Promise.resolve({ id, exists: !!d, data: () => d }); },
      };
    },
  };
  const user = {
    me: () => Promise.resolve({ id: uid, name: me.name, isOwner: crmRole === 'admin', canEdit: true, crmRole, mgr: me.name, embedded: true }),
    profiles: ids => Promise.resolve(Object.fromEntries(ids.filter(i => i === uid).map(i => [i, { id: i, name: me.name }]))),
    search: () => Promise.resolve([]),
  };
  const blobs = {};
  const assets = {
    upload: (b, o) => { const id = 'b' + Date.now().toString(36) + Math.random().toString(36).slice(2, 8); blobs[id] = URL.createObjectURL(b); return Promise.resolve({ id, url: blobs[id], sizeBytes: b.size, contentType: (o && o.type) || b.type }); },
    delete: id => { if (blobs[id]) URL.revokeObjectURL(blobs[id]); delete blobs[id]; return Promise.resolve({ deleted: true }); },
  };
  const downloads = {
    save({ filename, data }) {
      const a = document.createElement('a'); a.href = URL.createObjectURL(data instanceof Blob ? data : new Blob([data])); a.download = filename || 'file';
      document.body.appendChild(a); a.click(); a.remove(); return Promise.resolve({ ok: true });
    },
  };
  // CRM в демо живёт в srcdoc-рамке: ссылка href="#deals" там считается от адреса самой страницы демо
  // и открыла бы в рамке всё демо заново (экран входа). Переходы по разделам делаем сами.
  document.addEventListener('click', e => {
    const a = e.target.closest && e.target.closest('a[href^="#"]');
    if (!a || e.defaultPrevented) return;
    e.preventDefault();
    const h = a.getAttribute('href');
    if (location.hash !== h) location.hash = h; else dispatchEvent(new HashChangeEvent('hashchange'));
  }, true);
  // Заявки из соцсетей: в настоящей программе их принимает сервер (crmleads.go).
  // В демо сервера нет — здесь его упрощённая копия: заявки «приходят» сами и раздаются менеджерам.
  const CH = { wa: 'WhatsApp', ig: 'Instagram', fb: 'Facebook', th: 'Threads', tt: 'TikTok', tg: 'Telegram', site: 'Сайт' };
  const L = P.__demoLeads || (P.__demoLeads = {
    cfg: { on: true, port: 8091, public: false, key: Math.random().toString(16).slice(2) + Math.random().toString(16).slice(2), pipe: '', mode: 'rr', atWork: true, managers: ['Айгерим', 'Дмитрий'], escalate: 15, rri: 0, pubUrl: 'https://leads.ваш-домен.kz', metaVerify: 'qoldau-demo', thOwn: '@qoldau' },
    log: [], n: 0,
  });
  const INBOX = [
    ['wa', 'Аружан', '+7 701 234 56 78', 'Здравствуйте! Сколько стоит кассовый терминал?', 'wa1'],
    ['ig', 'Данияр', '', 'Есть доставка в Шымкент?', 'ig1'],
    ['tt', 'Мадина', '', 'Увидела ваше видео в TikTok, хочу консультацию', 'tt1'],
    ['wa', 'Аружан', '+7 701 234 56 78', 'И рассрочка у вас есть?', 'wa1'],
    ['tg', 'Сабина', '', 'Добрый день, нужен счёт на ТОО за стеллажи', 'tg1'],
    ['th', 'Арман', '', 'Интересует монтаж, напишите мне', 'th1'],
    ['site', 'Ольга', '+7 777 345 67 89', 'Оставила заявку на сайте: нужен склад под ключ', 'site1'],
    ['fb', 'Нурлан', '', 'Какие сроки поставки?', 'fb1'],
  ];
  const NAMES = ['Алия', 'Тимур', 'Жанна', 'Ербол', 'Камила', 'Руслан'];
  const pad = n => String(n).padStart(2, '0');
  const day = d => d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate());
  const sysPut = (c, d) => { col(c).set(d.id, { ...d, by: 'leads', updBy: 'leads', updated: Date.now() }); emit(c); };
  const newId = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
  function leadPipe() {
    const p = (col('settings').get('pipeline')) || {};
    const ps = Array.isArray(p.pipes) && p.pipes.length ? p.pipes : [{ id: 'main', stages: Array.isArray(p.stages) && p.stages.length ? p.stages : [{ id: 'inbox' }] }];
    const pp = ps.find(x => x.id === L.cfg.pipe) || ps[0];
    return { pipe: pp.id, stage: ((pp.stages || [])[0] || { id: 'inbox' }).id };
  }
  function leadPick() {
    const m = L.cfg.managers.filter(Boolean); if (!m.length) return '';
    if (L.cfg.mode === 'load') {
      const open = x => [...col('deals').values()].filter(d => d.manager === x && d.stage !== 'won' && d.stage !== 'lost').length;
      return m.slice().sort((a, b) => open(a) - open(b))[0];
    }
    const r = m[L.cfg.rri % m.length]; L.cfg.rri = (L.cfg.rri + 1) % m.length; return r;
  }
  function leadIn(ch, who, phone, text, ext) {
    const now = Date.now(), key = ch + ':' + ext, at = new Date(now);
    const res = msg => { L.log.unshift({ at: day(at) + 'T' + pad(at.getHours()) + ':' + pad(at.getMinutes()), ch, who, text, result: msg }); L.log.length = Math.min(L.log.length, 50); return msg; };
    let cl = [...col('clients').values()].find(c => (c.ext || []).includes(key) || (phone && String(c.phone || '').replace(/\D/g, '') === phone.replace(/\D/g, '')));
    const open = cl && [...col('deals').values()].find(d => d.client === cl.id && d.stage !== 'won' && d.stage !== 'lost');
    if (open) {
      sysPut('notes', { id: newId(), ref: 'deals/' + open.id, type: 'msg', text: CH[ch] + ': ' + text, at: now });
      return res('новое сообщение в сделке «' + open.title + '»' + (open.manager ? ' · ' + open.manager : '')); // как пишет сервер (crmleads.go)
    }
    const mgr = leadPick(), { pipe, stage } = leadPipe();
    if (!cl) { cl = { id: newId(), name: who, status: 'lead', source: ch, manager: mgr, created: now, ext: [key], note: text }; if (phone) cl.phone = phone; sysPut('clients', cl); }
    const deal = { id: newId(), title: CH[ch] + ': ' + who, client: cl.id, manager: mgr, amount: 0, pipe, stage, source: ch, created: now, stageAt: now, lead: true };
    sysPut('deals', deal);
    sysPut('notes', { id: newId(), ref: 'deals/' + deal.id, type: 'msg', text: CH[ch] + ': ' + text, at: now });
    sysPut('tasks', { id: newId(), text: 'Ответить на заявку (' + CH[ch] + ')', type: 'call', prio: 'high', deal: deal.id, client: cl.id, manager: mgr, due: day(at), time: pad(at.getHours()) + ':' + pad(at.getMinutes()), done: false, created: now, lead: true, leadAt: now });
    return res('новая сделка' + (mgr ? ' · ' + mgr : ' · без ответственного (добавьте менеджеров)'));
  }
  // выдуманные договоры «Продаж» для карточек примера (по телефону)
  const DEMO_SALES = {
    '77015551234': [{ id: 1, contract_no: '512', date: '2026-10-14', program: 'Обучение в Корее', client: 'Айбек Нурланов', manager: 'Дмитрий', amount: 2400000, paid: 1600000, left: 800000, status: 'partial', status_name: 'Оплачено частично', next_due: '2026-12-25', next_amount: 400000, match: 'договор',
      payments: [{ date: '2026-10-14', amount: 1000000, method: 'kaspi' }, { date: '2026-11-20', amount: 600000, method: 'cash' }], plan: [{ due: '2026-12-25', amount: 400000, remaining: 400000 }, { due: '2027-01-25', amount: 400000, remaining: 400000 }] }],
    '77055557890': [{ id: 2, contract_no: '498', date: '2026-09-02', program: 'Языковые курсы', client: 'Ерлан Касымов', manager: 'Айгерим', amount: 450000, paid: 300000, left: 150000, status: 'partial', status_name: 'Оплачено частично', overdue: 12, next_due: '2026-12-03', next_amount: 150000, student: 'Ерлан Касымов', match: 'мама',
      payments: [{ date: '2026-09-02', amount: 300000, method: 'kaspi' }], plan: [{ due: '2026-12-03', amount: 150000, remaining: 150000, overdue: 12 }] }],
  };
  const leadsState = () => ({ cfg: L.cfg, secretsSet: { metaSecret: false, metaToken: false, thSecret: false, ttSecret: false, tgToken: false, waToken: false }, status: { listening: L.cfg.on, addr: (L.cfg.public ? '0.0.0.0' : '127.0.0.1') + ':' + L.cfg.port, err: '', tg: L.cfg.tgToken ? 'бот подключён' : '' }, log: L.log, channels: CH });
  // заявки приходят сами: первая через 8 секунд, дальше примерно раз в 40 секунд
  // рамку CRM создают заново при каждом входе в раздел; таймеры рамки исчезают вместе с ней, счётчик заявок — в родителе
  const tick = () => { if (L.cfg.on && L.n < INBOX.length && Date.now() - (L.last || 0) > 30000) { L.last = Date.now(); const [ch, who, ph, text, ext] = INBOX[L.n++]; try { leadIn(ch, who, ph, text, ext); } catch (e) { console.error(e); } } };
  setTimeout(tick, 8000); setInterval(tick, 5000);
  const realFetch = window.fetch.bind(window);
  window.fetch = async (url, opt = {}) => {
    const p = typeof url === 'string' ? url : url.url, m = (opt.method || 'GET').toUpperCase();
    if (!p.startsWith('/api/crm/')) return realFetch(url, opt);
    const out = (code, d) => new Response(JSON.stringify(d), { status: code, headers: { 'Content-Type': 'application/json' } });
    await new Promise(r => setTimeout(r, 80));
    const b = opt.body ? JSON.parse(opt.body) : {};
    // единая карточка: договоры из «Продаж» (в демо — выдуманные, по телефону контакта)
    const sm = p.match(/^\/api\/crm\/clients\/([\w-]{1,100})\/sales$/);
    if (sm && m === 'GET') {
      const c = col('clients').get(sm[1]); if (!c) return out(404, { error: 'Контакт не найден' });
      const dg = String(c.phone || '').replace(/\D/g, '').replace(/^8/, '7');
      const sales = (DEMO_SALES[dg] || []).map(s => ({ ...s }));
      const sum = k => sales.reduce((a, s) => a + s[k], 0);
      return out(200, { sales, phones: dg.length >= 10 ? 1 : 0, totals: { amount: sum('amount'), paid: sum('paid'), left: sum('left') } });
    }
    // ответ клиенту: в демо сообщение никуда не уходит, а через несколько секунд «клиент» отвечает
    if (p === '/api/crm/reply' && m === 'POST') {
      const c = col('clients').get(b.client); if (!c) return out(404, { error: 'Контакт не найден' });
      const text = String(b.text || '').trim(); if (!text) return out(400, { error: 'Напишите текст сообщения' });
      const has = (c.ext || []).some(k => String(k).startsWith(b.ch + ':'));
      if (!['wa', 'ig', 'fb', 'tg'].includes(b.ch) || !has) return out(400, { error: 'Ответить можно туда, откуда пришла заявка' });
      const [rc, rid] = String(b.ref || '').split('/');
      if (!(rc === 'clients' && rid === b.client) && !(rc === 'deals' && (col('deals').get(rid) || {}).client === b.client)) return out(400, { error: 'Неверная карточка' });
      const t0 = Date.now(), nid = 'rp' + newId();
      col('notes').set(nid, { id: nid, ref: rc + '/' + rid, type: 'msg', out: true, ch: b.ch, text: '→ ' + CH[b.ch] + ': ' + text, at: t0, by: uid, updBy: uid, updated: t0 }); emit('notes');
      // ответили — заявка взята: задача «Ответить на заявку» закрывается
      for (const t of [...col('tasks').values()]) if (t.lead && !t.done && t.client === b.client) col('tasks').set(t.id, { ...t, done: true, doneAt: t0, updBy: uid, updated: t0 });
      emit('tasks');
      const ans = ['Спасибо, поняла!', 'Хорошо, жду договор', 'А можно в рассрочку?', 'Отлично, завтра приду в офис'][Math.floor(Math.random() * 4)];
      setTimeout(() => sysPut('notes', { id: 'ld' + newId(), ref: rc + '/' + rid, type: 'msg', text: CH[b.ch] + ': ' + ans, at: Date.now() }), 4000);
      return out(200, { ok: true });
    }
    if (crmRole !== 'admin') return out(403, { error: 'Это доступно только директору' });
    if (p === '/api/crm/users') return out(200, [{ name: 'Айгерим' }, { name: 'Дмитрий' }]);
    if (p === '/api/crm/leads' && m === 'GET') return out(200, leadsState());
    if (p === '/api/crm/leads' && m === 'PUT') {
      if (!(b.port >= 1024 && b.port <= 65535)) return out(400, { error: 'Порт должен быть от 1024 до 65535' });
      if (b.pubUrl && !/^https:\/\//.test(b.pubUrl)) return out(400, { error: 'Публичный адрес должен начинаться с https://' });
      L.cfg = { ...b, managers: [...new Set(b.managers || [])], rri: L.cfg.rri, key: b.key && b.key.length >= 24 ? b.key : Math.random().toString(16).slice(2) + Math.random().toString(16).slice(2) };
      return out(200, leadsState());
    }
    if (p === '/api/crm/leads/test' && m === 'POST') {
      const ch = CH[b.ch] ? b.ch : 'wa', who = NAMES[Math.floor(Math.random() * NAMES.length)];
      return out(200, { result: leadIn(ch, who, '', 'Тестовая заявка: хочу узнать цену', 'test' + newId()) });
    }
    return out(404, { error: 'Нет такого адреса' });
  };
  const NS = { db, user, assets, downloads };
  window.claude = { use: n => NS[n] ? Promise.resolve(NS[n]) : Promise.reject(new Error('нет в демо')) };
  window.QOLDAU_EMBED = true;
  window.QOLDAU_DEMO = true;
  // первый раз — пример данных, чтобы было что посмотреть
  if (!P.__demoCrmSeeded) {
    P.__demoCrmSeeded = true;
    addEventListener('load', () => setTimeout(() => { const b = document.querySelector('[data-act="sample"]'); if (b) b.click(); }, 600));
  }
})();
