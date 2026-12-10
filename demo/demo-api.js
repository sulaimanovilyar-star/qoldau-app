'use strict';
// ДЕМО: имитация сервера Qoldau прямо в браузере. Данные выдуманные и живут до перезагрузки страницы.
// Логика повторяет настоящий сервер (students.go, timework.go) в упрощённом виде.
(function () {
  const META = window.__DEMO_META__;
  const pad = n => String(n).padStart(2, '0');
  const dstr = d => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  const tstr = d => `${dstr(d)} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  const now = () => new Date();
  const nowS = () => tstr(now());
  const todayS = () => dstr(now());
  const addDays = (d, n) => { const x = new Date(d); x.setDate(x.getDate() + n); return x; };
  const parseTS = s => new Date(s.replace(' ', 'T'));
  const parseDay = s => /^\d{4}-\d{2}-\d{2}$/.test(s || '') ? new Date(s + 'T00:00:00') : null;
  const isWeekday = s => { const d = parseDay(s); return d && d.getDay() !== 0 && d.getDay() !== 6; };
  const hm = (day, t) => new Date(`${day}T${t}:00`);
  const addWorkdays = (t, n) => { let d = new Date(t.getFullYear(), t.getMonth(), t.getDate()); while (n > 0) { d = addDays(d, 1); if (d.getDay() !== 0 && d.getDay() !== 6) n--; } return d; };

  class HttpErr extends Error { constructor(code, msg) { super(msg); this.code = code; } }
  const fail = (code, msg) => { throw new HttpErr(code, msg); };

  // ---------- данные ----------
  const D = { users: [], students: [], docs: [], comments: [], history: [], returns: [], groups: [], handoffs: [], workdays: [], aways: [], violations: [], blobs: {}, seq: 100 };
  const settings = { work_start: '10:00', work_end: '19:00', lunch_start: '13:00', lunch_end: '14:00', late_after: '10:05', dl_docs: '6', dl_visa: '14', dl_travel: '7', limit_wc: '10', limit_brk: '30', fine_late: '2000', fine_overdue: '5000', fine_break: '2000', overtime_coef: '1.5', backup_dir: 'D:\\QoldauBackup', backup_keep: '30', session_hours: '8', company: 'Qoldau Study' };
  const si = k => +settings[k];
  let lastBackup = tstr(new Date(now().setHours(13, 2, 0, 0) > Date.now() ? addDays(now(), -1).setHours(13, 2, 0, 0) : new Date().setHours(13, 2, 0, 0)));
  const id = () => ++D.seq;
  let me = null;

  const user = uid => D.users.find(u => u.id === uid);
  const labels = () => {
    const cnt = {};
    D.users.forEach(u => { if (u.active) cnt[u.role] = (cnt[u.role] || 0) + 1; });
    const out = {};
    D.users.forEach(u => { let t = META.roles[u.role] || u.name; if (cnt[u.role] > 1 || !u.active) t += ` (${u.name})`; out[u.id] = t; });
    return out;
  };
  const label = uid => uid == null ? 'не назначен' : (labels()[uid] || '?');
  const pubUser = u => ({ id: u.id, login: u.login, name: u.name, label: label(u.id), role: u.role, active: u.active, has_pass: true, created_at: u.created_at, ...(me && me.role === 'director' ? { salary: u.salary, bonus: u.bonus } : {}) });
  const hist = (sid, uid, action, at) => D.history.push({ id: id(), student_id: sid, user_id: uid, action, created_at: at || nowS() });

  // ---------- студенты ----------
  const has = (s, slot) => D.docs.some(d => d.student_id === s.id && d.slot === slot);
  const needed = (s, sl) => sl.required && (!sl.cond || s[sl.cond]);
  const missing = (s, st) => META.slots.filter(sl => sl.stage === st && needed(s, sl) && !has(s, sl.key)).map(sl => sl.key);
  const requiredSlots = (s, st) => META.slots.filter(sl => sl.stage === st && needed(s, sl)).map(sl => sl.key);
  const retPending = s => D.returns.some(r => r.student_id === s.id && r.status === 'pending');
  function view(s) {
    const o = { ...s, checks: { ...s.checks } };
    o.days = Math.floor((now() - parseTS(s.stage_since)) / 864e5);
    const dl = parseDay(s.deadline);
    o.days_left = dl && !s.archived ? Math.round((dl - parseDay(todayS())) / 864e5) : null;
    o.ret_pending = retPending(s);
    o.slots = [...new Set(D.docs.filter(d => d.student_id === s.id).map(d => d.slot))];
    o.need = missing(s, s.stage);
    return o;
  }
  const isDir = u => u.role === 'director';
  const myStage = u => META.stageRole.indexOf(u.role);
  const canSee = (u, s) => isDir(u) || s.owner_id === u.id || (u.role === 'docs' && s.collector_id === u.id) || D.returns.some(r => r.student_id === s.id && r.to_user === u.id && r.status === 'pending');
  const canAct = (u, s) => isDir(u) || (s.owner_id === u.id && !s.archived);
  function doneBlock(s) {
    if (s.archived) return 'Студент в архиве';
    if (retPending(s)) return 'Ждём ответа на возврат';
    switch (s.stage) {
      case 0: { const m = missing(s, 0); if (m.length) return `Не хватает документов: ${m.length}`; break; }
      case 1: {
        if (s.sub < 3) return 'Сначала дойди до колонки «Приглашение пришло»';
        const miss = []; if (!has(s, 'adm')) miss.push('приглашение'); if (!has(s, 'jw')) miss.push('JW202'); if (!s.checks.achk) miss.push('отметка проверки');
        if (miss.length) return 'Не хватает: ' + miss.join(', '); break;
      }
      case 2: if (s.sub < 4) return 'Сначала дойди до колонки «Виза получена»'; if (!has(s, 'v4')) return 'Сначала загрузи скан готовой визы'; break;
      case 3: if (!has(s, 'tk')) return 'Сначала загрузи билет'; if (!['e0', 'e1', 'e2', 'e3'].every(k => s.checks[k])) return 'Отметь все пункты чек-листа'; break;
      case 4: return 'Это последний этап: отметь «окончил» или «не окончил»';
    }
    return '';
  }
  function deadlineFor(s, st) {
    if (st === 0) return dstr(addWorkdays(now(), si('dl_docs')));
    if (st === 1) return s.inv_reg;
    if (st === 2) return dstr(addDays(now(), si('dl_visa')));
    if (st === 3) return dstr(addDays(now(), si('dl_travel')));
    return '';
  }
  function pickOwner(st) {
    const c = D.users.filter(u => u.role === META.stageRole[st] && u.active);
    if (!c.length) return null;
    c.sort((a, b) => D.students.filter(s => s.owner_id === a.id && !s.archived).length - D.students.filter(s => s.owner_id === b.id && !s.archived).length || a.id - b.id);
    return c[0].id;
  }
  function moveTo(s, st, sub, owner, by, action) {
    Object.assign(s, { stage: st, sub, owner_id: owner, stage_since: nowS(), updated_at: nowS() });
    s.deadline = deadlineFor(s, st);
    D.handoffs.push({ student_id: s.id, stage: st, owner_id: owner });
    hist(s.id, by, action);
  }
  function prevOwner(s) {
    const h = D.handoffs.filter(x => x.student_id === s.id && x.stage === s.stage - 1 && x.owner_id != null).pop();
    if (h && user(h.owner_id) && user(h.owner_id).active) return h.owner_id;
    return pickOwner(s.stage - 1);
  }
  function studentFor(u, sid) { const s = D.students.find(x => x.id === sid); if (!s || !canSee(u, s)) fail(404, 'Студент не найден'); return s; }

  // ---------- время ----------
  const wd = (uid, day) => D.workdays.find(w => w.user_id === uid && w.day === day);
  const openAway = uid => D.aways.find(a => a.user_id === uid && !a.end_at);
  const addViol = (uid, day, kind, minutes, sid, ref, note) => D.violations.push({ id: id(), user_id: uid, day, kind, minutes, student_id: sid, ref, note, excused: false, created_at: nowS() });
  function clockIn(u) {
    const day = todayS(), w = wd(u.id, day);
    if (!w) {
      D.workdays.push({ user_id: u.id, day, came: nowS(), left_at: '', last_ping: nowS() });
      const t = now();
      if (isWeekday(day) && t > new Date(hm(day, settings.late_after).getTime() + 59e3) && t < hm(day, settings.work_end))
        addViol(u.id, day, 'late', Math.round((t - hm(day, settings.work_start)) / 6e4), null, '', `Пришёл в ${pad(t.getHours())}:${pad(t.getMinutes())}`);
      return;
    }
    if (w.left_at) { w.left_at = ''; w.last_ping = nowS(); }
  }
  function breakMinutes(uid, day) { return Math.floor(D.aways.filter(a => a.user_id === uid && a.day === day && a.kind === 'brk').reduce((t, a) => t + ((a.end_at ? parseTS(a.end_at) : now()) - parseTS(a.start)) / 6e4, 0)); }
  function closeAway(uid) {
    const a = openAway(uid); if (!a) return;
    a.end_at = nowS();
    const dur = Math.floor((parseTS(a.end_at) - parseTS(a.start)) / 6e4);
    if (a.kind === 'wc' && dur > si('limit_wc')) addViol(uid, a.day, 'break', dur - si('limit_wc'), null, '', `Короткий перерыв ${dur} мин (лимит ${si('limit_wc')})`);
    if (a.kind === 'brk') { const tot = breakMinutes(uid, a.day); if (tot > si('limit_brk')) addViol(uid, a.day, 'break', Math.min(dur, tot - si('limit_brk')), null, '', `Перерывы за день ${tot} мин (лимит ${si('limit_brk')})`); }
  }
  function myStatus(uid) {
    const w = wd(uid, todayS()), a = openAway(uid);
    return { came: w ? w.came : '', left: w ? w.left_at : '', away: a ? { kind: a.kind, title: META.away[a.kind], start: a.start } : null, break_used: breakMinutes(uid, todayS()), break_limit: si('limit_brk'), wc_limit: si('limit_wc') };
  }
  function awaysOf(uid, day) { return D.aways.filter(a => a.user_id === uid && a.day === day).map(a => ({ kind: a.kind, title: META.away[a.kind], start: a.start, end: a.end_at, minutes: Math.floor(((a.end_at ? parseTS(a.end_at) : now()) - parseTS(a.start)) / 6e4) })); }
  function userDays(uid, from, to) {
    return D.workdays.filter(w => w.user_id === uid && w.day >= from && w.day <= to).sort((a, b) => a.day < b.day ? -1 : 1).map(w => {
      const d = { day: w.day, came: w.came, left: w.left_at, auto_left: false, worked_min: 0, overtime_min: 0, breaks_min: 0, late: false };
      if (!d.left && d.day < todayS()) { d.left = w.last_ping; d.auto_left = true; }
      const came = parseTS(d.came), left = d.left ? parseTS(d.left) : now();
      if (left > came) {
        let ms = left - came; const ls = hm(d.day, settings.lunch_start), le = hm(d.day, settings.lunch_end);
        const a = Math.max(came, ls), b = Math.min(left, le); if (b > a) ms -= b - a;
        d.worked_min = Math.floor(ms / 6e4);
        if (isWeekday(d.day)) { const end = hm(d.day, settings.work_end); if (left > end && d.left) d.overtime_min = Math.floor((left - Math.max(end, came)) / 6e4); }
        else if (d.left) d.overtime_min = d.worked_min;
      }
      d.breaks_min = breakMinutes(uid, d.day);
      d.late = isWeekday(d.day) && came > new Date(hm(d.day, settings.late_after).getTime() + 59e3);
      return d;
    });
  }
  function monthRange(m) { const t = /^\d{4}-\d{2}$/.test(m || '') ? new Date(m + '-01T00:00:00') : new Date(now().getFullYear(), now().getMonth(), 1); const e = new Date(t.getFullYear(), t.getMonth() + 1, 0); return [dstr(t), dstr(e), t]; }
  function workdaysInMonth(t) { let n = 0; for (let d = new Date(t); d.getMonth() === t.getMonth(); d = addDays(d, 1)) if (d.getDay() !== 0 && d.getDay() !== 6) n++; return n; }
  function computePay(uid, month) {
    const [from, to, mt] = monthRange(month), u = user(uid);
    const p = { user_id: uid, name: u.name, label: label(uid), role: u.role, salary: u.salary, bonus: u.bonus, deductions: 0, bonus_after: 0, overtime_min: 0, overtime_pay: 0, total: 0, counts: {}, warnings: 0, days_worked: 0, on_time: 0, passed: 0, violations: [] };
    const fines = { late: si('fine_late'), overdue: si('fine_overdue'), break: si('fine_break') }, seen = {};
    D.violations.filter(v => v.user_id === uid && v.day >= from && v.day <= to).sort((a, b) => a.created_at < b.created_at ? -1 : 1).forEach(v => {
      const x = { id: v.id, day: v.day, kind: v.kind, title: META.violations[v.kind], minutes: v.minutes, note: v.note, excused: v.excused, warning: false, amount: 0 };
      if (!v.excused) { p.counts[v.kind] = (p.counts[v.kind] || 0) + 1; if (!seen[v.kind]) { x.warning = true; seen[v.kind] = 1; p.warnings++; } else { x.amount = fines[v.kind]; p.deductions += x.amount; } }
      p.violations.push(x);
    });
    p.deductions = Math.min(p.deductions, p.bonus); p.bonus_after = p.bonus - p.deductions;
    userDays(uid, from, to).forEach(d => { p.days_worked++; p.overtime_min += d.overtime_min; if (!d.late && isWeekday(d.day)) p.on_time++; });
    p.overtime_pay = Math.round(p.salary / (workdaysInMonth(mt) * 8) * +settings.overtime_coef * p.overtime_min / 60);
    p.total = p.salary + p.bonus_after + p.overtime_pay;
    p.passed = D.history.filter(h => h.user_id === uid && h.action.startsWith('Готово:') && h.created_at >= from && h.created_at <= to + ' 23:59:59').length;
    return p;
  }
  function presenceOn(day) {
    return D.users.filter(u => u.active && u.role !== 'director' && u.role !== 'pending').map(u => {
      const m = { id: u.id, name: u.name, label: label(u.id), role: u.role, came: '', left: '', status: 'absent', status_text: 'не пришёл' };
      const w = wd(u.id, day); if (!w) return m;
      Object.assign(m, { came: w.came, left: w.left_at, late: isWeekday(day) && parseTS(w.came) > new Date(hm(day, settings.late_after).getTime() + 59e3), breaks: breakMinutes(u.id, day), aways: awaysOf(u.id, day) });
      const d = userDays(u.id, day, day)[0];
      if (d) { m.worked_min = d.worked_min; m.overtime_min = d.overtime_min; if (d.auto_left) { m.left = d.left; m.auto_left = true; } }
      const a = openAway(u.id);
      if (w.left_at) { m.status = 'left'; m.status_text = 'ушёл'; }
      else if (day === todayS()) {
        if (a) { m.status = 'away'; m.status_text = `${META.away[a.kind].toLowerCase()}, ${Math.floor((now() - parseTS(a.start)) / 6e4)} мин`; }
        else if (now() - parseTS(w.last_ping) > 10 * 6e4) { m.status = 'idle'; m.status_text = 'программа закрыта с ' + w.last_ping.slice(11, 16); }
        else { m.status = 'here'; m.status_text = 'на месте'; }
      } else { m.status = 'left'; m.status_text = 'день закрыт'; }
      return m;
    });
  }
  function checkOverdue() {
    D.students.filter(s => !s.archived && s.stage < 4 && s.owner_id != null && s.deadline && s.deadline < todayS() && !retPending(s) && !D.violations.some(v => v.kind === 'overdue' && v.student_id === s.id && v.ref === s.stage_since))
      .forEach(s => addViol(s.owner_id, todayS(), 'overdue', 0, s.id, s.stage_since, `${s.name} — срок этапа «${META.stages[s.stage]}» прошёл`));
  }
  function reassignFrom(uid, by) {
    D.students.filter(s => s.owner_id === uid && !s.archived).forEach(s => { const o = pickOwner(s.stage); if (o === uid) return; s.owner_id = o; D.handoffs.push({ student_id: s.id, stage: s.stage, owner_id: o }); hist(s.id, by, 'Ответственный сменился (сотрудник ушёл с должности): ' + label(o)); });
    D.returns.filter(r => r.status === 'pending' && r.to_user === uid).forEach(r => r.status = 'cancelled');
  }
  function assignOrphans(uid, role, by) {
    const st = META.stageRole.indexOf(role); if (st < 0) return;
    D.students.filter(s => s.owner_id == null && s.stage === st && !s.archived).forEach(s => { s.owner_id = uid; if (st === 0 && s.collector_id == null) s.collector_id = uid; D.handoffs.push({ student_id: s.id, stage: st, owner_id: uid }); hist(s.id, by, 'Назначен ответственный: ' + label(uid)); });
  }

  // ---------- маршруты ----------
  const R = [];
  const route = (method, pattern, fn, opt = {}) => R.push({ method, re: new RegExp('^' + pattern.replace(/\{(\w+)\}/g, '(?<$1>[^/]+)') + '$'), fn, ...opt });
  const pub = { pub: true }, dir = { dir: true };

  route('GET', '/api/state', () => ({ setup: false, user: me ? pubUser(me) : null, version: '1.0.0-демо', company: 'Qoldau Study' }), pub);
  route('POST', '/api/login', (q, b) => {
    const u = D.users.find(x => x.login === String(b.login || '').trim().toLowerCase());
    if (u && u.role === 'pending' && u.pass === b.password) fail(400, 'Учётка ещё не подтверждена. Попроси директора подтвердить её в разделе «Сотрудники».');
    if (!u || !u.active || u.pass !== b.password) fail(400, 'Неверный логин или пароль');
    me = u; return { ok: true };
  }, pub);
  route('POST', '/api/logout', () => { me = null; return { ok: true }; }, pub);
  route('POST', '/api/register', (q, b) => {
    const name = String(b.name || '').trim(), login = String(b.login || '').trim().toLowerCase();
    if (name.length < 2) fail(400, 'Напиши имя и фамилию');
    if (!/^[a-z0-9._-]{3,30}$/.test(login)) fail(400, 'Логин: от 3 до 30 латинских букв или цифр, без пробелов. Например: aigerim');
    if (String(b.password || '').length < 6) fail(400, 'Пароль должен быть не короче 6 символов');
    if (D.users.some(u => u.login === login)) fail(400, 'Такой логин уже занят, придумай другой');
    D.users.push({ id: id(), login, name, role: 'pending', pass: b.password, active: false, salary: 280000, bonus: 70000, created_at: nowS() });
    return { ok: true };
  }, pub);
  route('GET', '/api/meta', () => ({ ...META, limits: { wc: si('limit_wc'), brk: si('limit_brk'), dl_docs: si('dl_docs'), dl_visa: si('dl_visa'), dl_travel: si('dl_travel') }, work: { start: settings.work_start, end: settings.work_end, lunch_start: settings.lunch_start, lunch_end: settings.lunch_end, late_after: settings.late_after }, users: D.users.filter(u => u.role !== 'pending').map(u => ({ id: u.id, role: u.role, active: u.active, label: label(u.id), ...(isDir(me) ? { name: u.name } : {}) })), me: pubUser(me) }));
  route('POST', '/api/password', (q, b) => { if (b.old !== me.pass) fail(400, 'Старый пароль неверный'); if (String(b.new || '').length < 6) fail(400, 'Пароль должен быть не короче 6 символов'); me.pass = b.new; return { ok: true }; });

  route('GET', '/api/students', q => {
    const scope = q.get('scope'); let L;
    if (isDir(me) && scope === 'archive') L = D.students.filter(s => s.archived).sort((a, b) => a.updated_at < b.updated_at ? 1 : -1);
    else if (isDir(me) && scope !== 'mine') L = D.students.filter(s => !s.archived);
    else if (scope === 'collected') return D.students.filter(s => s.collector_id === me.id && !(s.stage === 0 && s.owner_id === me.id)).map(view).map(s => ({ id: s.id, name: s.name, university: s.university, updated_at: s.updated_at, slots: s.slots, kandas: s.kandas, minor: s.minor }));
    else L = D.students.filter(s => s.owner_id === me.id && !s.archived);
    return L.slice().sort((a, b) => b.id - a.id).map(view);
  });
  route('POST', '/api/students', (q, b) => {
    if (!isDir(me) && me.role !== 'docs') fail(403, 'Студентов добавляет сбор документов или директор');
    if (!String(b.name || '').trim()) fail(400, 'Укажи имя студента');
    let st = 0, owner = me.id, coll = me.role === 'docs' ? me.id : null;
    if (isDir(me)) { if (b.stage >= 0 && b.stage <= 4) st = b.stage; owner = b.owner_id ?? pickOwner(st); if (st === 0) coll = owner; }
    const s = { id: id(), name: '', phone: '', mother_name: '', mother_phone: '', father_name: '', father_phone: '', university: '', wish: '', manager: '', kandas: false, minor: false, stage: 0, sub: 0, owner_id: null, collector_id: coll, stage_since: nowS(), deadline: '', checks: {}, inv_univ: '', inv_no: '', inv_reg: '', inv_pay: '', inv_arr: '', flight: '', group_id: null, graduated: null, archived: false, created_at: nowS(), updated_at: nowS() };
    D.students.push(s); applyStudent(s, b, true);
    moveTo(s, st, 0, owner, me.id, `Добавлен в программу: этап «${META.stages[st]}», ответственный ${label(owner)}`);
    return { id: s.id };
  });
  function applyStudent(s, b, isNew) {
    const info = isNew || isDir(me) || (me.role === 'docs' && (s.owner_id === me.id || s.collector_id === me.id));
    const inv = isDir(me) || (me.role === 'apply' && s.owner_id === me.id);
    const fl = isDir(me) || (me.role === 'travel' && s.owner_id === me.id);
    if (info && b.name !== undefined && !String(b.name).trim()) fail(400, 'Имя не может быть пустым');
    ['name', 'phone', 'mother_name', 'mother_phone', 'father_name', 'father_phone', 'university', 'wish', 'manager'].forEach(k => { if (info && b[k] !== undefined) s[k] = String(b[k]).trim(); });
    ['kandas', 'minor'].forEach(k => { if (info && b[k] !== undefined) s[k] = !!b[k]; });
    ['inv_univ', 'inv_no', 'inv_pay', 'inv_arr'].forEach(k => { if (inv && b[k] !== undefined) s[k] = String(b[k]).trim(); });
    if (inv && b.inv_reg !== undefined) { const v = String(b.inv_reg).trim(); if (v && !parseDay(v)) fail(400, 'Неверная дата регистрации'); s.inv_reg = v; if (s.stage === 1) s.deadline = v; }
    if (fl && b.flight !== undefined) s.flight = String(b.flight).trim();
    s.updated_at = nowS();
  }
  route('GET', '/api/students/{id}', (q, b, p) => {
    const s = studentFor(me, +p.id), lb = labels(), v = view(s);
    const docs = D.docs.filter(d => d.student_id === s.id).sort((a, b) => a.slot < b.slot ? -1 : a.slot > b.slot ? 1 : b.version - a.version).map(d => ({ id: d.id, slot: d.slot, version: d.version, name: d.name, size: d.size, mime: '', by: lb[d.by], at: d.at }));
    const out = {
      student: v, docs, comments: D.comments.filter(c => c.student_id === s.id).map(c => ({ id: c.id, who: lb[c.user_id], text: c.text, at: c.at })),
      group: s.group_id ? (D.groups.find(g => g.id === s.group_id) || {}).name || '' : '', owner_name: label(s.owner_id), collector_name: label(s.collector_id),
      can_act: canAct(me, s), done_block: doneBlock(s), next_name: s.stage < 4 ? label(pickOwner(s.stage + 1)) : '',
      can_return: canAct(me, s) && s.stage >= 1 && s.stage <= 3 && !retPending(s), return_to: s.stage >= 1 && s.stage <= 3 ? label(prevOwner(s)) : 'не назначен', required: requiredSlots(s, s.stage),
    };
    if (isDir(me)) out.history = D.history.filter(h => h.student_id === s.id).slice().reverse().map(h => ({ id: h.id, who: lb[h.user_id], text: h.action, at: h.created_at }));
    return out;
  });
  route('PATCH', '/api/students/{id}', (q, b, p) => { const s = studentFor(me, +p.id); if (!canAct(me, s) && !(me.role === 'docs' && s.collector_id === me.id)) fail(403, 'Нет прав менять этого студента'); applyStudent(s, b, false); hist(s.id, me.id, 'Изменены данные студента'); return { ok: true }; });
  route('POST', '/api/students/{id}/check', (q, b, p) => {
    const s = studentFor(me, +p.id), c = META.checks.find(x => x.key === b.key);
    if (!c || !canAct(me, s) || (!isDir(me) && c.stage !== s.stage)) fail(403, 'Нельзя отметить этот пункт');
    s.checks[b.key] = !!b.value; s.updated_at = nowS(); hist(s.id, me.id, (b.value ? 'отмечено: ' : 'снята отметка: ') + c.title); return { ok: true };
  });
  route('POST', '/api/students/{id}/sub', (q, b, p) => {
    const s = studentFor(me, +p.id); if (!canAct(me, s) || retPending(s)) fail(403, 'Сейчас нельзя двигать этого студента');
    const cols = META.cols[s.stage]; if (!cols || b.sub < 0 || b.sub >= cols.length) fail(400, 'Неверная колонка');
    if (s.stage === 1 && b.sub >= 2 && s.sub < 2 && !isDir(me) && !['a0', 'a1', 'a2', 'a3'].every(k => s.checks[k])) fail(400, 'Сначала отметь все пункты подачи');
    s.sub = b.sub; s.updated_at = nowS(); hist(s.id, me.id, `Колонка: «${cols[b.sub].title}»`); return { ok: true };
  });
  route('POST', '/api/students/{id}/done', (q, b, p) => {
    const s = studentFor(me, +p.id); if (!canAct(me, s)) fail(403, 'Это не твой студент');
    const bl = doneBlock(s); if (bl) fail(400, bl);
    const nx = s.stage + 1, o = pickOwner(nx), from = META.stages[s.stage];
    moveTo(s, nx, 0, o, me.id, `Готово: «${from}» → «${META.stages[nx]}», передан: ${label(o)}`);
    return { ok: true, to: label(o) };
  });
  route('POST', '/api/students/{id}/return', (q, b, p) => {
    const s = studentFor(me, +p.id), reason = String(b.reason || '').trim();
    if (!canAct(me, s) || s.stage < 1 || s.stage > 3 || retPending(s)) fail(403, 'Сейчас вернуть нельзя');
    if (!reason) fail(400, 'Напиши причину возврата');
    const to = prevOwner(s); if (to == null) fail(400, 'Некому вернуть: нет сотрудника на предыдущем шаге');
    D.returns.push({ id: id(), student_id: s.id, from_user: s.owner_id ?? me.id, to_user: to, from_stage: s.stage, to_stage: s.stage - 1, reason, status: 'pending', created_at: nowS() });
    hist(s.id, me.id, `Запрошен возврат → ${label(to)}: ${reason}`); return { ok: true, to: label(to) };
  });
  route('GET', '/api/returns', () => {
    const lb = labels();
    return D.returns.filter(r => r.status === 'pending' && (isDir(me) || r.to_user === me.id || r.from_user === me.id)).map(r => ({ id: r.id, student_id: r.student_id, student: D.students.find(s => s.id === r.student_id).name, from: lb[r.from_user], to: lb[r.to_user], reason: r.reason, at: r.created_at, incoming: r.to_user === me.id || isDir(me), mine: r.from_user === me.id }));
  });
  route('POST', '/api/returns/{id}/{act}', (q, b, p) => {
    const r = D.returns.find(x => x.id === +p.id); if (!r || r.status !== 'pending') fail(404, 'Запрос не найден');
    if (p.act === 'cancel' && (r.from_user === me.id || isDir(me))) { r.status = 'cancelled'; hist(r.student_id, me.id, 'Запрос на возврат отменён'); }
    else if (p.act === 'reject' && (r.to_user === me.id || isDir(me))) { r.status = 'rejected'; hist(r.student_id, me.id, 'Возврат отклонён'); }
    else if (p.act === 'approve' && (r.to_user === me.id || isDir(me))) {
      r.status = 'approved'; const s = D.students.find(x => x.id === r.student_id);
      moveTo(s, r.to_stage, (META.cols[r.to_stage] || []).length > 1 ? 1 : 0, r.to_user, me.id, `Возврат принят: студент снова у ${label(r.to_user)} (этап «${META.stages[r.to_stage]}»)`);
    } else fail(403, 'Нет прав');
    return { ok: true };
  });
  route('POST', '/api/students/{id}/graduate', (q, b, p) => {
    const s = studentFor(me, +p.id); if (!(isDir(me) || (s.owner_id === me.id && s.stage === 4))) fail(403, 'Нет прав');
    if (b.value == null) { s.graduated = null; s.archived = false; hist(s.id, me.id, 'Снята отметка об окончании, студент вернулся в список'); }
    else { s.graduated = b.value ? 1 : 0; s.archived = true; s.deadline = ''; hist(s.id, me.id, b.value ? 'Отмечено: окончил учёбу' : 'Отмечено: не окончил учёбу'); }
    s.updated_at = nowS(); return { ok: true };
  });
  route('POST', '/api/students/{id}/comments', (q, b, p) => { const s = studentFor(me, +p.id), t = String(b.text || '').trim(); if (!t) fail(400, 'Пустой комментарий'); D.comments.push({ id: id(), student_id: s.id, user_id: me.id, text: t.slice(0, 4000), at: nowS() }); return { ok: true }; });
  route('POST', '/api/students/{id}/move', (q, b, p) => {
    const s = studentFor(me, +p.id); const st = b.stage; if (!(st >= 0 && st <= 4)) fail(400, 'Неверный этап');
    const sub = b.sub >= 0 && b.sub < Math.max(1, (META.cols[st] || []).length) ? b.sub : 0;
    if (st === s.stage) { if (s.owner_id !== b.owner_id) D.handoffs.push({ student_id: s.id, stage: st, owner_id: b.owner_id }); s.sub = sub; s.owner_id = b.owner_id; hist(s.id, me.id, 'Директор изменил: ответственный ' + label(b.owner_id)); }
    else moveTo(s, st, sub, b.owner_id, me.id, `Директор перевёл на этап «${META.stages[st]}», ответственный ${label(b.owner_id)}`);
    if (st === 0 && b.owner_id != null) s.collector_id = b.owner_id;
    D.returns.filter(r => r.student_id === s.id && r.status === 'pending').forEach(r => r.status = 'cancelled');
    return { ok: true };
  }, dir);
  route('DELETE', '/api/students/{id}', (q, b, p) => { const s = studentFor(me, +p.id); D.students = D.students.filter(x => x !== s); D.docs = D.docs.filter(d => d.student_id !== s.id); return { ok: true }; }, dir);
  route('GET', '/api/docs/{id}', () => fail(404, 'В демо файлы не скачиваются'));

  route('GET', '/api/groups', () => {
    if (!isDir(me) && me.role !== 'travel') return [];
    return D.groups.filter(g => isDir(me) || g.owner_id === me.id).sort((a, b) => a.flight_date < b.flight_date ? -1 : 1).map(g => ({ ...g, owner: label(g.owner_id), members: D.students.filter(s => s.group_id === g.id).sort((a, b) => a.name < b.name ? -1 : 1).map(s => ({ id: s.id, name: s.name, university: s.university, arrival: s.inv_arr, flew: s.stage > 3 })) }));
  });
  function groupMembers(g, b) {
    (b.add || []).forEach(sid => { const s = D.students.find(x => x.id === sid); if (s && s.stage === 3 && !s.archived && (isDir(me) || s.owner_id === me.id)) { s.group_id = g.id; hist(sid, me.id, 'Добавлен в группу вылета'); } });
    (b.remove || []).forEach(sid => { const s = D.students.find(x => x.id === sid); if (s && s.group_id === g.id) { s.group_id = null; hist(sid, me.id, 'Убран из группы вылета'); } });
  }
  const groupFor = gid => { const g = D.groups.find(x => x.id === gid); if (!g || (!isDir(me) && g.owner_id !== me.id)) fail(404, 'Группа не найдена'); return g; };
  route('POST', '/api/groups', (q, b) => { if (!isDir(me) && me.role !== 'travel') fail(403, 'Группы ведёт сотрудник по билетам'); if (!String(b.name || '').trim()) fail(400, 'Укажи название группы'); const g = { id: id(), name: b.name.trim(), route: (b.route || '').trim(), flight_date: b.flight_date || '', owner_id: me.id, created_at: nowS() }; D.groups.push(g); groupMembers(g, b); return { id: g.id }; });
  route('PATCH', '/api/groups/{id}', (q, b, p) => { const g = groupFor(+p.id); if (b.name && b.name.trim()) g.name = b.name.trim(); if (b.route !== undefined) g.route = b.route.trim(); if (b.flight_date !== undefined) g.flight_date = b.flight_date; groupMembers(g, b); return { ok: true }; });
  route('DELETE', '/api/groups/{id}', (q, b, p) => { const g = groupFor(+p.id); D.students.forEach(s => { if (s.group_id === g.id) s.group_id = null; }); D.groups = D.groups.filter(x => x !== g); return { ok: true }; });

  route('GET', '/api/time/me', q => { const [f, t] = monthRange(q.get('month')); return { status: myStatus(me.id), days: userDays(me.id, f, t), aways: awaysOf(me.id, todayS()) }; });
  route('POST', '/api/time/{act}', (q, b, p) => {
    const day = todayS();
    if (p.act === 'ping') { const w = wd(me.id, day); if (!w) { if (!isDir(me)) clockIn(me); } else if (!w.left_at) w.last_ping = nowS(); }
    else if (p.act === 'in') clockIn(me);
    else if (p.act === 'out') { closeAway(me.id); const w = wd(me.id, day); if (w) { w.left_at = nowS(); w.last_ping = nowS(); } }
    else if (p.act === 'away') { if (!META.away[b.kind]) fail(400, 'Неизвестная причина'); if (!wd(me.id, day)) clockIn(me); closeAway(me.id); D.aways.push({ id: id(), user_id: me.id, day, kind: b.kind, start: nowS(), end_at: '' }); }
    else if (p.act === 'back') closeAway(me.id);
    else fail(404, 'Неизвестное действие');
    return myStatus(me.id);
  });
  route('GET', '/api/me/stats', q => {
    const p = computePay(me.id, q.get('month')); p.violations.forEach(v => v.amount = 0);
    const good = [], work = [];
    if (!p.counts.late && p.days_worked) good.push('Приходишь вовремя'); else if (p.counts.late) work.push(`Опоздания: ${p.counts.late}. Старайся быть на месте к ${settings.work_start}`);
    if (!p.counts.overdue) good.push('Нет просрочек по студентам'); else work.push(`Просрочки: ${p.counts.overdue}. Смотри на срочных студентов сверху списка`);
    if (!p.counts.break) good.push('Укладываешься в перерывы'); else work.push('Перерывы сверх лимита: ' + p.counts.break);
    if (p.passed) good.push('Передал дальше студентов: ' + p.passed);
    return { counts: p.counts, warnings: p.warnings, days_worked: p.days_worked, on_time: p.on_time, overtime_min: p.overtime_min, passed: p.passed, violations: p.violations, good, work,
      rules: [`Рабочий день ${settings.work_start}–${settings.work_end}, обед ${settings.lunch_start}–${settings.lunch_end}`, `Опоздание считается после ${settings.late_after}`, `Короткий перерыв до ${si('limit_wc')} мин за раз, обычные перерывы до ${si('limit_brk')} мин в день (кнопка «Отойти»)`, 'Первое нарушение каждого вида за месяц — только предупреждение', 'Нарушения влияют только на премию, оклад не уменьшается', 'Работа после конца дня считается переработкой'] };
  });

  route('GET', '/api/users', () => D.users.map(pubUser), dir);
  route('POST', '/api/users', (q, b) => {
    const login = String(b.login || '').trim().toLowerCase();
    if (!login || /\s/.test(login)) fail(400, 'Логин без пробелов, например: aigerim');
    if (!META.roles[b.role]) fail(400, 'Неизвестная должность');
    if (!b.password) fail(400, 'Задай пароль');
    if (String(b.password).length < 6) fail(400, 'Пароль должен быть не короче 6 символов');
    if (D.users.some(u => u.login === login)) fail(400, 'Такой логин уже есть');
    const u = { id: id(), login, name: String(b.name || '').trim(), role: b.role, pass: b.password, active: true, salary: b.salary ?? 280000, bonus: b.bonus ?? 70000, created_at: nowS() };
    D.users.push(u); assignOrphans(u.id, u.role, me.id); return { id: u.id };
  }, dir);
  route('PATCH', '/api/users/{id}', (q, b, p) => {
    const u = user(+p.id); if (!u) fail(404, 'Нет такого сотрудника');
    const oldRole = u.role, oldActive = u.active;
    if (b.role !== undefined) { if (!META.roles[b.role]) fail(400, 'Неизвестная должность'); if (u.id === me.id && b.role !== 'director') fail(400, 'Нельзя снять роль директора с самого себя'); if (u.role === 'pending') u.active = true; }
    if (b.active === false && u.id === me.id) fail(400, 'Нельзя отключить самого себя');
    if (b.active === true && u.role === 'pending' && !b.role) fail(400, 'Сначала выбери должность');
    if (b.login !== undefined) { const l = String(b.login).trim().toLowerCase(); if (!l || /\s/.test(l)) fail(400, 'Логин без пробелов'); if (D.users.some(x => x.login === l && x !== u)) fail(400, 'Такой логин уже есть'); u.login = l; }
    if (b.password) { if (String(b.password).length < 6) fail(400, 'Пароль должен быть не короче 6 символов'); u.pass = b.password; }
    if (b.name && b.name.trim()) u.name = b.name.trim();
    if (b.role !== undefined) u.role = b.role;
    if (b.active !== undefined) u.active = !!b.active;
    if (b.salary >= 0) u.salary = b.salary; if (b.bonus >= 0) u.bonus = b.bonus;
    if (oldActive && (!u.active || u.role !== oldRole)) reassignFrom(u.id, me.id);
    if (u.active && (!oldActive || u.role !== oldRole)) assignOrphans(u.id, u.role, me.id);
    return { ok: true };
  }, dir);
  route('DELETE', '/api/users/{id}', (q, b, p) => { const u = user(+p.id); if (!u || u.role !== 'pending') fail(400, 'Удалить можно только неподтверждённую заявку. Уволенного сотрудника отключи галочкой.'); D.users = D.users.filter(x => x !== u); return { ok: true }; }, dir);
  route('GET', '/api/summary', () => {
    const today = todayS(), soon = dstr(addDays(now(), 3));
    const users = D.users.filter(u => u.active && u.role !== 'director' && u.role !== 'pending').map(u => { const L = D.students.filter(s => s.owner_id === u.id && !s.archived); return { id: u.id, name: u.name, label: label(u.id), role: u.role, total: L.length, overdue: L.filter(s => s.deadline && s.deadline < today).length, soon: L.filter(s => s.deadline && s.deadline >= today && s.deadline <= soon).length }; });
    const stages = [0, 0, 0, 0, 0]; D.students.filter(s => !s.archived).forEach(s => stages[s.stage]++);
    return { users, stages, unassigned: D.students.filter(s => !s.archived && s.owner_id == null).length, pending_returns: D.returns.filter(r => r.status === 'pending').length, archived: D.students.filter(s => s.archived).length, pending_users: D.users.filter(u => u.role === 'pending').length, presence: presenceOn(today), backup: { last: lastBackup, error: '', dir: settings.backup_dir } };
  }, dir);
  route('GET', '/api/time/day', q => { const d = parseDay(q.get('date')) ? q.get('date') : todayS(); return { day: d, rows: presenceOn(d) }; }, dir);
  route('GET', '/api/payroll', q => ({ rows: D.users.filter(u => u.role !== 'director' && u.role !== 'pending').map(u => computePay(u.id, q.get('month'))), fines: { late: si('fine_late'), overdue: si('fine_overdue'), break: si('fine_break') } }), dir);
  route('POST', '/api/violations/{id}/excuse', (q, b, p) => { const v = D.violations.find(x => x.id === +p.id); if (v) v.excused = !!b.excused; return { ok: true }; }, dir);
  route('GET', '/api/settings', () => ({ settings: { ...settings }, backup: { last: lastBackup, error: '', dir: settings.backup_dir || 'C:\\Qoldau\\backups' }, addresses: ['192.168.1.10'], port: 8080, version: '1.0.0-демо', base: 'C:\\Qoldau' }), dir);
  route('POST', '/api/settings', (q, b) => {
    for (const [k, v0] of Object.entries(b)) {
      if (!(k in settings)) continue; const v = String(v0).trim();
      if (/^(work_|lunch_|late_)/.test(k) && !/^([01]\d|2[0-3]):[0-5]\d$/.test(v)) fail(400, 'Время в формате ЧЧ:ММ, например 10:00');
      if (['dl_docs', 'dl_visa', 'dl_travel', 'limit_wc', 'limit_brk', 'fine_late', 'fine_overdue', 'fine_break', 'backup_keep', 'session_hours'].includes(k) && !/^\d+$/.test(v)) fail(400, 'Нужно целое число: ' + k);
      settings[k] = k === 'overtime_coef' ? v.replace(',', '.') : v;
    }
    return { ok: true };
  }, dir);
  route('GET', '/api/update', () => ({ current: '1.1.0-демо', repo: 'sulaimanovilyar-star/qoldau-app', token_set: true, available: '', notes: '', checked: lastBackup, check_error: '', error: '', done: '', service: true }), dir);
  route('POST', '/api/update/check', () => fail(400, 'В демо обновления не проверяются'), dir);
  route('POST', '/api/update/settings', () => fail(400, 'В демо настройки обновлений не меняются'), dir);
  route('POST', '/api/update/apply', () => fail(400, 'В демо обновления не ставятся'), dir);
  route('POST', '/api/backup', () => { lastBackup = nowS(); return { last: lastBackup }; }, dir);

  function handle(method, url, body) {
    // без new URL: в предпросмотре файла и в песочнице адрес страницы бывает "about:srcdoc" или "null"
    const qi = url.indexOf('?'), pathname = qi < 0 ? url : url.slice(0, qi), params = new URLSearchParams(qi < 0 ? '' : url.slice(qi + 1));
    for (const r of R) {
      if (r.method !== method) continue;
      const m = pathname.match(r.re); if (!m) continue;
      if (!r.pub && !me) fail(401, 'Нужно войти заново');
      if (r.dir && !isDir(me)) fail(403, 'Это доступно только директору');
      return r.fn(params, body || {}, m.groups || {});
    }
    fail(404, 'Нет такого адреса');
  }

  const realFetch = window.fetch.bind(window);
  window.fetch = async (url, opt = {}) => {
    const path = typeof url === 'string' ? url : url.url;
    if (!path.startsWith('/api/')) return realFetch(url, opt);
    let status = 200, data;
    try { data = handle(opt.method || 'GET', path, opt.body ? JSON.parse(opt.body) : undefined); checkOverdue(); }
    catch (e) { if (!(e instanceof HttpErr)) { console.error(e); e = new HttpErr(500, 'Ошибка демо: ' + e.message); } status = e.code; data = { error: e.message }; }
    await new Promise(r => setTimeout(r, 60));
    return new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
  };

  // загрузка файла (в демо файл хранится в памяти браузера)
  window.__demoUpload = (sid, slot, file, onProgress) => new Promise((res, rej) => {
    try {
      const s = studentFor(me, sid), sl = META.slots.find(x => x.key === slot);
      if (!sl) fail(400, 'Неизвестный документ');
      const ok = isDir(me) || (!s.archived && ((sl.stage === 0 && me.role === 'docs' && (s.owner_id === me.id || s.collector_id === me.id)) || (s.owner_id === me.id && myStage(me) === sl.stage)));
      if (!ok) fail(403, 'Этот документ загружает другой сотрудник');
      if (!file.size) fail(400, 'Файл пустой');
      let p = 0; const t = setInterval(() => { p += 34; onProgress && onProgress(Math.min(100, p)); if (p >= 100) {
        clearInterval(t);
        const ver = D.docs.filter(d => d.student_id === s.id && d.slot === slot).length + 1, did = id();
        D.docs.push({ id: did, student_id: s.id, slot, version: ver, name: file.name, size: file.size, by: me.id, at: nowS() });
        D.blobs[did] = file; s.updated_at = nowS();
        hist(s.id, me.id, (ver > 1 ? 'Новая версия ' + ver : 'Загружен') + ': ' + sl.title + ' (' + file.name + ')');
        res({ ok: true, id: did });
      } }, 120);
    } catch (e) { rej(e); }
  });
  // ссылки на документы: открываем загруженный в демо файл, у выдуманных показываем подсказку
  document.addEventListener('click', e => {
    const a = e.target.closest('a[href^="/api/docs/"]'); if (!a) return;
    e.preventDefault();
    const blob = D.blobs[+a.getAttribute('href').split('/').pop()];
    if (blob) { let w = null; try { w = window.open(URL.createObjectURL(blob), '_blank'); } catch (er) { } if (!w && window.__demoToast) window.__demoToast('Файл загружен. В этом режиме просмотра браузер не даёт его открыть, в настоящей программе он откроется.'); }
    else window.__demoToast && window.__demoToast('В демо выдуманные документы не открываются. Загрузи свой файл, и он откроется.');
  }, true);

  // ---------- выдуманные данные ----------
  function seed() {
    const T = now(), ago = (d, h = 11, m = 0) => { const x = addDays(T, -d); x.setHours(h, m, 0, 0); return tstr(x); };
    const mk = (login, name, role) => { const u = { id: id(), login, name, role, pass: 'demo123', active: role !== 'pending', salary: 280000, bonus: 70000, created_at: ago(20) }; D.users.push(u); return u.id; };
    const dirId = mk('director', 'Директор', 'director');
    const B = mk('bota', 'Бота', 'docs'), A = mk('aruzhan', 'Аружан', 'apply'), V = mk('dulat', 'Дулат', 'visa'), E = mk('eldar', 'Елдар', 'travel'), N = mk('nursultan', 'Нурсултан', 'study');
    mk('aigerim', 'Айгерим Новенькая', 'pending');
    const owners = [B, A, V, E, N];
    const first = ['Айдана', 'Нурлан', 'Диана', 'Арман', 'Мадина', 'Тимур', 'Асель', 'Ерасыл', 'Камила', 'Санжар', 'Алина', 'Данияр', 'Жанель', 'Бекзат', 'Томирис', 'Алихан', 'Аружан', 'Ислам', 'Дана', 'Ернур', 'Сабина', 'Алмас', 'Инкар', 'Мирас', 'Айсулу', 'Олжас', 'Карина', 'Батыр'];
    const last = ['Серикова', 'Оспанов', 'Ким', 'Жумабаев', 'Ергалиева', 'Абенов', 'Нургалиева', 'Тулегенов', 'Исаева', 'Муратов', 'Ибраева', 'Сейткали', 'Омарова', 'Куанышев', 'Ахметова', 'Беков', 'Сапарова', 'Нуртаев', 'Касымова', 'Ермеков', 'Алиева', 'Досмагамбетов', 'Жаксылыкова', 'Рахимов', 'Утепова', 'Бекмуханов', 'Тайжанова', 'Есенов'];
    const unis = ['Пекинский ун-т, бакалавр', 'Харбинский политех', 'Уханьский ун-т', 'Чжэцзянский ун-т', 'Шаньдунский ун-т', 'Сычуаньский ун-т', 'Нанкинский ун-т', 'Фуданьский ун-т', 'Тяньцзиньский ун-т'];
    // [этап, колонка, дней на этапе, дней до срока (null — нет)]
    const plan = [[0, 0, 1, 5], [0, 0, 3, 3], [0, 0, 5, 1], [0, 0, 8, -2], [0, 0, 0, 6],
      [1, 0, 0, null], [1, 0, 1, null], [1, 1, 4, null], [1, 1, 6, null], [1, 2, 10, null], [1, 2, 14, null], [1, 3, 18, 9], [1, 3, 20, 2], [1, 3, 22, -1],
      [2, 0, 1, 13], [2, 1, 4, 10], [2, 2, 8, 6], [2, 3, 11, 3], [2, 4, 13, 1],
      [3, 0, 2, 5], [3, 0, 3, 4], [3, 0, 5, 2], [3, 0, 7, -1],
      [4, 0, 40, null], [4, 0, 120, null], [4, 0, 300, null]];
    const bkeys = META.slots.filter(s => s.stage === 0).map(s => s.key);
    plan.forEach(([st, sub, d, left], i) => {
      const s = { id: id(), name: `${first[i]} ${last[i]}`, phone: `+7 70${i % 8} ${100 + i * 7} ${10 + i} ${20 + i}`, mother_name: 'Гульнара', mother_phone: `+7 701 555 ${10 + i} ${30 + i}`, father_name: 'Ерлан', father_phone: `+7 702 444 ${10 + i} ${40 + i}`, university: unis[i % unis.length], wish: i % 3 ? '' : 'общежитие на 2 человека', manager: ['Мадина', 'Сауле', 'Ержан'][i % 3], kandas: i === 2 || i === 9, minor: i === 4, stage: st, sub, owner_id: owners[st], collector_id: B, stage_since: ago(d, 11), deadline: left == null ? '' : dstr(addDays(T, left)), checks: {}, inv_univ: '', inv_no: '', inv_reg: '', inv_pay: '', inv_arr: '', flight: '', group_id: null, graduated: null, archived: false, created_at: ago(d + st * 12), updated_at: ago(Math.max(0, d - 1)) };
      D.students.push(s);
      for (let k = 0; k <= st; k++) D.handoffs.push({ student_id: s.id, stage: k, owner_id: owners[k] });
      hist(s.id, B, 'Добавлен в программу: этап «Сбор документов», ответственный Сбор документов', s.created_at);
      const nb = st > 0 ? bkeys.length : [9, 3, 12, 14, 0][i];
      bkeys.slice(0, nb).forEach(k => { const sl = META.slots.find(x => x.key === k); if (st > 0 && sl.cond && !s[sl.cond]) return; D.docs.push({ id: id(), student_id: s.id, slot: k, version: 1, name: sl.title.replace(/[^\wа-яё ]/gi, '').trim().replace(/ +/g, '_') + (k === 'b13' ? '.mp4' : '.pdf'), size: 250000, by: B, at: ago(d + 1, 12) }); });
      if (st >= 1) {
        if (st > 1 || sub >= 1) s.checks.a0 = true;
        if (st > 1 || sub >= 2) Object.assign(s.checks, { a1: true, a2: true, a3: true });
        if (st > 1 || sub === 3) {
          Object.assign(s, { inv_univ: s.university.split(',')[0], inv_no: 'JW202 № ' + (2300 + i) + ' ' + (1100 + i * 13), inv_reg: dstr(addDays(T, st > 1 ? -20 : left)), inv_pay: dstr(addDays(T, st > 1 ? -10 : left + 5)), inv_arr: dstr(addDays(T, st === 4 ? -d + 3 : 70 + i)) });
          if (st === 1) s.deadline = s.inv_reg;
          if (st > 1 || i !== 13) D.docs.push({ id: id(), student_id: s.id, slot: 'adm', version: 1, name: 'Admission_Notice.pdf', size: 180000, by: A, at: ago(d, 15) });
          if (st > 1) { D.docs.push({ id: id(), student_id: s.id, slot: 'jw', version: 1, name: 'JW202.pdf', size: 120000, by: A, at: ago(d, 15) }); s.checks.achk = true; }
        }
      }
      if (st >= 2) {
        const vdone = st > 2 ? 5 : sub;
        ['v0', 'v1', 'v2', 'v3'].slice(0, vdone).forEach(k => D.docs.push({ id: id(), student_id: s.id, slot: k, version: 1, name: META.slots.find(x => x.key === k).title + '.pdf', size: 90000, by: V, at: ago(d, 16) }));
        if (st > 2) D.docs.push({ id: id(), student_id: s.id, slot: 'v4', version: 1, name: 'Виза_скан.jpg', size: 300000, by: V, at: ago(d, 16) });
      }
      if (st >= 3 && (st > 3 || i === 19)) { D.docs.push({ id: id(), student_id: s.id, slot: 'tk', version: 1, name: 'Билет.pdf', size: 80000, by: E, at: ago(d, 12) }); if (st > 3) Object.assign(s.checks, { e0: true, e1: true, e2: true, e3: true }); else s.checks.e0 = true; }
      if (st > 0) hist(s.id, owners[st - 1], `Готово: «${META.stages[st - 1]}» → «${META.stages[st]}», передан: ${META.roles[META.stageRole[st]]}`, s.stage_since);
    });
    const S = i => D.students[i];
    // новая версия паспорта у одного студента
    D.docs.push({ id: id(), student_id: S(0).id, slot: 'b0', version: 2, name: 'Паспорт_новый.pdf', size: 260000, by: B, at: ago(0, 10, 40) });
    // возврат от визы к подаче
    D.returns.push({ id: id(), student_id: S(15).id, from_user: V, to_user: A, from_stage: 2, to_stage: 1, reason: 'В JW202 опечатка в дате рождения, нужен исправленный бланк', status: 'pending', created_at: ago(0, 11, 20) });
    // группа вылета
    const g = { id: id(), name: 'Вылет в Пекин', route: 'Алматы → Пекин', flight_date: dstr(addDays(T, 6)), owner_id: E, created_at: ago(2) };
    D.groups.push(g); S(19).group_id = g.id; S(20).group_id = g.id; S(19).flight = 'CZ 6014, 23:40';
    // комментарии
    D.comments.push({ id: id(), student_id: S(0).id, user_id: B, text: 'Мама обещала донести справку о несудимости в пятницу.', at: ago(1, 16) });
    D.comments.push({ id: id(), student_id: S(12).id, user_id: A, text: 'Вуз прислал приглашение на почту, JW202 придёт курьером.', at: ago(0, 12) });
    D.comments.push({ id: id(), student_id: S(17).id, user_id: V, text: 'Запись в визовый центр на четверг 10:30.', at: ago(0, 10, 30) });
    // рабочее время за последние две недели
    const startOfMonth = new Date(T.getFullYear(), T.getMonth(), 1);
    owners.forEach((uid, k) => {
      for (let d = 13; d >= 1; d--) {
        const day = addDays(T, -d); if (day < startOfMonth || day.getDay() === 0 || day.getDay() === 6) continue;
        const lateMin = (k === 2 && d % 4 === 0) ? 25 : (k === 0 && d === 6) ? 12 : 0;
        const came = new Date(day); came.setHours(9, 50 + (k * 3) % 10 + lateMin, 0, 0);
        const left = new Date(day); left.setHours(19, (k === 1 && d % 3 === 0) ? 75 : 5 + k, 0, 0);
        D.workdays.push({ user_id: uid, day: dstr(day), came: tstr(came), left_at: tstr(left), last_ping: tstr(left) });
        if (came > new Date(hm(dstr(day), settings.late_after).getTime() + 59e3)) D.violations.push({ id: id(), user_id: uid, day: dstr(day), kind: 'late', minutes: Math.round((came - hm(dstr(day), '10:00')) / 6e4), student_id: null, ref: '', note: `Пришёл в ${pad(came.getHours())}:${pad(came.getMinutes())}`, excused: false, created_at: tstr(came) });
        const b = new Date(day); b.setHours(16, 0, 0, 0); const be = new Date(b.getTime() + (k === 3 && d === 2 ? 42 : 15) * 6e4);
        D.aways.push({ id: id(), user_id: uid, day: dstr(day), kind: 'brk', start: tstr(b), end_at: tstr(be) });
        if (k === 3 && d === 2) D.violations.push({ id: id(), user_id: uid, day: dstr(day), kind: 'break', minutes: 12, student_id: null, ref: '', note: 'Перерывы за день 42 мин (лимит 30)', excused: false, created_at: tstr(be) });
      }
    });
    // сегодня: трое пришли, один отошёл, один ещё нет
    const today = todayS(), at = (h, m) => { const x = new Date(T); x.setHours(h, m, 0, 0); return x > T ? T : x; };
    [[B, 9, 55], [A, 10, 2], [V, 10, 18], [E, 9, 58]].forEach(([uid, h, m]) => D.workdays.push({ user_id: uid, day: today, came: tstr(at(h, m)), left_at: '', last_ping: nowS() }));
    if (T > hm(today, '10:06')) D.violations.push({ id: id(), user_id: V, day: today, kind: 'late', minutes: 18, student_id: null, ref: '', note: 'Пришёл в 10:18', excused: false, created_at: tstr(at(10, 18)) });
    D.aways.push({ id: id(), user_id: E, day: today, kind: 'call', start: tstr(new Date(T.getTime() - 7 * 6e4)), end_at: '' });
    checkOverdue();
    void dirId;
  }
  seed();
})();
