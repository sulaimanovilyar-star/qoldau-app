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
  const isWeekday = s => { const d = parseDay(s); return d && d.getDay() !== 0 && d.getDay() !== 6 && !('\n' + (settings.holidays || '') + '\n').includes('\n' + s + '\n'); };
  const hm = (day, t) => new Date(`${day}T${t}:00`);
  const addWorkdays = (t, n) => { let d = new Date(t.getFullYear(), t.getMonth(), t.getDate()); while (n > 0) { d = addDays(d, 1); if (d.getDay() !== 0 && d.getDay() !== 6) n--; } return d; };

  class HttpErr extends Error { constructor(code, msg) { super(msg); this.code = code; } }
  const fail = (code, msg) => { throw new HttpErr(code, msg); };

  // ---------- данные ----------
  const D = { users: [], students: [], docs: [], comments: [], history: [], returns: [], groups: [], handoffs: [], workdays: [], aways: [], violations: [], audit: [], partners: [], apps: [], blobs: {}, seq: 100 };
  let keySaved = false, importRows = null;
  const VERSION = '1.19.0-демо';
  const settings = { work_start: '10:00', work_end: '19:00', lunch_start: '13:00', lunch_end: '14:00', late_after: '10:05', dl_docs: '6', dl_visa: '14', dl_travel: '7', limit_wc: '10', forgot_days: '3', limit_brk: '30', fine_late: '2000', fine_overdue: '5000', fine_break: '2000', overtime_coef: '1.5', backup_dir: 'D:\\QoldauBackup', backup_dir2: 'E:\\QoldauBackup', backup_hours: '1', backup_keep: '30', session_hours: '8', company: 'Qoldau Study', web_allow: '',
    warn_first_late: '0', warn_first_overdue: '1', warn_first_break: '1', fine_order: 'bonus_salary', salary_by_days: '1', pay_day_to: '7', holidays: '2026-12-16\n2027-01-01\n2027-01-04\n2027-01-07\n2027-03-08\n2027-03-22\n2027-03-23\n2027-03-24\n2027-05-03\n2027-05-07\n2027-05-10\n2027-07-06\n2027-08-30\n2027-10-25\n2027-12-16', pay_track_from: (d => d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0'))(new Date()) };
  const si = k => +settings[k];
  let lastBackup = tstr(new Date(now().setHours(13, 2, 0, 0) > Date.now() ? addDays(now(), -1).setHours(13, 2, 0, 0) : new Date().setHours(13, 2, 0, 0)));
  const id = () => ++D.seq;
  let me = null, asBy = null; // asBy — директор, который вошёл под учёткой сотрудника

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
  // заявки в вузы (как apps.go): приглашение и JW202 студента — документы выбранной заявки
  const chosenApp = sid => D.apps.find(a => a.student_id === sid && a.chosen);
  const stDoc = d => !d.app || d.app === (chosenApp(d.student_id) || {}).id;
  const has = (s, slot) => D.docs.some(d => d.student_id === s.id && d.slot === slot && stDoc(d));
  const needed = (s, sl) => sl.required && (!sl.cond || s[sl.cond]);
  const missing = (s, st) => META.slots.filter(sl => sl.stage === st && needed(s, sl) && !has(s, sl.key)).map(sl => sl.key);
  const requiredSlots = (s, st) => META.slots.filter(sl => sl.stage === st && needed(s, sl)).map(sl => sl.key);
  const retPending = s => D.returns.some(r => r.student_id === s.id && r.status === 'pending');
  // Сколько рабочих дней (пн–пт) прошло с момента t до сегодня (как workdaysSince в students.go).
  function workdaysSince(t) {
    if (!t || isNaN(t)) return 0;
    let d = new Date(t.getFullYear(), t.getMonth(), t.getDate()), n = 0;
    const today = parseDay(todayS());
    while (d < today && n < 1000) { d = addDays(d, 1); if (d.getDay() !== 0 && d.getDay() !== 6) n++; }
    return n;
  }
  // Последнее действие по студенту: данные, этап, документ или комментарий.
  function lastAct(s) {
    let a = s.updated_at;
    D.history.forEach(h => { if (h.student_id === s.id && h.created_at > a) a = h.created_at; });
    D.comments.forEach(c => { if (c.student_id === s.id && c.at > a) a = c.at; });
    D.docs.forEach(d => { if (d.student_id === s.id && d.at > a) a = d.at; });
    return a;
  }
  function view(s) {
    const o = { ...s, checks: { ...s.checks } };
    o.days = Math.floor((now() - parseTS(s.stage_since)) / 864e5);
    const dl = parseDay(s.deadline);
    o.days_left = dl && !s.archived ? Math.round((dl - parseDay(todayS())) / 864e5) : null;
    o.ret_pending = retPending(s);
    o.slots = [...new Set(D.docs.filter(d => d.student_id === s.id && stDoc(d)).map(d => d.slot))];
    o.need = missing(s, s.stage);
    o.price = s.price || 0; o.dir_note = s.dir_note || '';
    o.last_act = lastAct(s);
    o.idle = workdaysSince(parseTS(o.last_act));
    // учащихся не подсвечиваем: они годами без действий, это нормально
    o.forgotten = si('forgot_days') > 0 && !s.archived && s.stage < 4 && o.idle >= si('forgot_days');
    return o;
  }
  // Какие поля студента видит каждая должность (как roleFields в students.go). Остальное приходит пустым.
  const ROLE_FIELDS = {
    docs: ['phone', 'mother_name', 'mother_phone', 'father_name', 'father_phone', 'university', 'wish', 'manager'],
    apply: ['phone', 'university', 'wish', 'inv_univ', 'inv_no', 'inv_reg', 'inv_pay', 'inv_arr'],
    visa: ['phone', 'inv_univ', 'inv_no', 'inv_reg', 'inv_arr'],
    travel: ['phone', 'mother_name', 'mother_phone', 'father_name', 'father_phone', 'inv_univ', 'inv_arr', 'flight'],
    study: ['phone', 'mother_name', 'mother_phone', 'father_name', 'father_phone', 'inv_univ', 'inv_arr'],
  };
  const ALL_FIELDS = ['phone', 'mother_name', 'mother_phone', 'father_name', 'father_phone', 'university', 'wish', 'manager', 'inv_univ', 'inv_no', 'inv_reg', 'inv_pay', 'inv_arr', 'flight'];
  const visibleFields = u => u.role === 'director' ? [...ALL_FIELDS, 'price', 'dir_note'] : (ROLE_FIELDS[u.role] || []);
  function redact(u, o) {
    if (u.role === 'director') return o;
    const ok = ROLE_FIELDS[u.role] || [];
    ALL_FIELDS.forEach(f => { if (!ok.includes(f)) o[f] = ''; });
    o.price = 0; o.dir_note = '';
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
        const miss = [], ch = chosenApp(s.id);
        if (!ch) miss.push('выбранный вуз (в «Заявках в вузы» нажми «Выбрать этот вуз»)');
        else { if (!has(s, 'adm')) miss.push(`приглашение от «${ch.univ}»`); if (!has(s, 'jw')) miss.push(`JW202 от «${ch.univ}»`); }
        if (!s.checks.achk) miss.push('отметка проверки');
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
    return { came: w ? w.came : '', left: w ? w.left_at : '', away: a ? { kind: a.kind, title: META.away[a.kind], start: a.start } : null, break_used: breakMinutes(uid, todayS()), break_limit: si('limit_brk'), wc_limit: si('limit_wc'), overtime: false, live: liveOf(uid, todayS()) };
  }
  // цвет полоски статуса (как liveStatus в timework.go)
  function liveOf(uid, day) {
    if (day !== todayS()) return null;
    const w = wd(uid, day), t = now(), a = openAway(uid), hhmm = s => s.slice(11, 16);
    if (!w) {
      if (!isWeekday(day)) return { color: 'grey', text: 'выходной' };
      if (t < hm(day, settings.work_start)) return { color: 'grey', text: 'рабочий день ещё не начался' };
      if (t >= hm(day, settings.work_end)) return { color: 'red', text: 'не пришёл' };
      return { color: 'red', text: 'опаздывает: нет с ' + settings.work_start };
    }
    const came = parseTS(w.came), late = isWeekday(day) && came > new Date(hm(day, settings.late_after).getTime() + 59e3) && came < hm(day, settings.work_end) ? Math.round((came - hm(day, settings.work_start)) / 6e4) : 0;
    const L = (color, text) => ({ color, text, ...(late ? { late_min: late } : {}) });
    if (w.left_at) return isWeekday(day) && parseTS(w.left_at) < hm(day, settings.work_end) && t < hm(day, settings.work_end) ? L('red', 'ушёл в ' + hhmm(w.left_at)) : L('grey', 'ушёл домой в ' + hhmm(w.left_at));
    if (a) return L('yellow', `${META.away[a.kind].toLowerCase()}, ${Math.floor((t - parseTS(a.start)) / 6e4)} мин`);
    if (t - parseTS(w.last_ping) > 10 * 6e4) return L('red', 'отсутствует: программа закрыта с ' + hhmm(w.last_ping));
    if (isWeekday(day) && t >= hm(day, settings.lunch_start) && t < hm(day, settings.lunch_end)) return L('yellow', 'обед до ' + settings.lunch_end);
    return L('green', 'работает');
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
  function workdaysInMonth(t) { let n = 0; for (let d = new Date(t); d.getMonth() === t.getMonth(); d = addDays(d, 1)) if (isWeekday(dstr(d))) n++; return n; }
  // расчёт за месяц (как computePay в timework.go): штрафы по настройкам, оклад за отработанные дни, выплаты и долг
  const PAYS = [];
  const prevYM = ym => { const [y, m] = ym.split('-').map(Number); const d = new Date(y, m - 2, 1); return d.getFullYear() + '-' + pad(d.getMonth() + 1); };
  function computePay(uid, month, monthOnly) {
    const [from, to, mt] = monthRange(month), u = user(uid), ym = from.slice(0, 7);
    const tracked = !!settings.pay_track_from && ym >= settings.pay_track_from;
    const p = { user_id: uid, name: u.name, label: label(uid), role: u.role, salary: u.salary, bonus: u.bonus, salary_due: 0, days_paid: 0, days_month: workdaysInMonth(mt), by_days: false, fines: 0, deductions: 0, salary_fine: 0, fine_order: 'bonus', bonus_after: 0, overtime_min: 0, overtime_pay: 0, total: 0, advance: 0, to_pay: 0, carry: 0, due: 0, paid: 0, left: 0, payments: [], tracked, counts: {}, warnings: 0, days_worked: 0, on_time: 0, passed: 0, violations: [] };
    if (tracked && u.created_at && ym < u.created_at.slice(0, 7)) { p.salary = 0; p.bonus = 0; }
    const fines = { late: si('fine_late'), overdue: si('fine_overdue'), break: si('fine_break') }, seen = {}, warnFirst = { late: true, overdue: true, break: true };
    if (tracked) for (const k in warnFirst) warnFirst[k] = settings['warn_first_' + k] === '1';
    D.violations.filter(v => v.user_id === uid && v.day >= from && v.day <= to).sort((a, b) => a.created_at < b.created_at ? -1 : 1).forEach(v => {
      const x = { id: v.id, day: v.day, kind: v.kind, title: META.violations[v.kind], minutes: v.minutes, note: v.note, excused: v.excused, warning: false, amount: 0 };
      if (!v.excused) { p.counts[v.kind] = (p.counts[v.kind] || 0) + 1; if (!seen[v.kind] && warnFirst[v.kind]) { x.warning = true; p.warnings++; } else { x.amount = fines[v.kind]; p.fines += x.amount; } seen[v.kind] = 1; }
      p.violations.push(x);
    });
    userDays(uid, from, to).forEach(d => { p.days_worked++; p.overtime_min += d.overtime_min; if (isWeekday(d.day)) { p.days_paid++; if (!d.late) p.on_time++; } });
    p.salary_due = p.salary;
    if (tracked && settings.salary_by_days === '1' && p.days_month) { p.by_days = true; p.salary_due = Math.round(p.salary * Math.min(p.days_paid, p.days_month) / p.days_month); }
    if (tracked && settings.fine_order === 'bonus_salary') p.fine_order = 'bonus_salary';
    p.deductions = Math.min(p.fines, p.bonus);
    if (p.fines > p.bonus && p.fine_order === 'bonus_salary') p.salary_fine = Math.min(p.fines - p.bonus, p.salary_due);
    p.bonus_after = p.bonus - p.deductions;
    p.overtime_pay = Math.round(p.salary / (p.days_month * 8) * +settings.overtime_coef * p.overtime_min / 60);
    p.total = p.salary_due - p.salary_fine + p.bonus_after + p.overtime_pay;
    p.to_pay = p.total - p.advance;
    p.passed = D.history.filter(h => h.user_id === uid && h.action.startsWith('Готово:') && h.created_at >= from && h.created_at <= to + ' 23:59:59').length;
    if (tracked && !monthOnly) {
      p.carry = payCarry(uid, ym, 0);
      p.payments = PAYS.filter(x => x.user_id === uid && x.month === ym).sort((a, b) => a.paid_on < b.paid_on ? -1 : 1).map(x => ({ id: x.id, amount: x.amount, paid_on: x.paid_on, note: x.note }));
      p.paid = p.payments.reduce((a, x) => a + x.amount, 0);
    }
    p.due = p.to_pay + p.carry; p.left = tracked ? p.due - p.paid : 0;
    return p;
  }
  function payCarry(uid, ym, depth) {
    const prev = prevYM(ym);
    if (!settings.pay_track_from || prev < settings.pay_track_from || depth > 60) return 0;
    const p = computePay(uid, prev, true), paid = PAYS.filter(x => x.user_id === uid && x.month === prev).reduce((a, x) => a + x.amount, 0);
    return p.to_pay - paid + payCarry(uid, prev, depth + 1);
  }
  function presenceOn(day) {
    return D.users.filter(u => u.active && u.role !== 'director' && u.role !== 'pending').map(u => {
      const m = { id: u.id, name: u.name, label: label(u.id), role: u.role, came: '', left: '', status: 'absent', status_text: 'не пришёл', live: liveOf(u.id, day) };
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
  const route = (method, pattern, fn, opt = {}) => R.push({ method, key: method + ' ' + pattern, re: new RegExp('^' + pattern.replace(/\{(\w+)\}/g, '(?<$1>[^/]+)') + '$'), fn, ...opt });
  const pub = { pub: true }, dir = { dir: true };

  // ---------- журнал действий (как audit.go) ----------
  const AUDIT_NAMES = {
    'POST /api/password': 'Сменил свой пароль', 'POST /api/login-name': 'Сменил свой логин', 'POST /api/students': 'Добавил студента', 'GET /api/students/{id}': 'Открыл карточку студента',
    'PATCH /api/students/{id}': 'Изменил данные студента', 'POST /api/students/{id}/check': 'Отметил пункт чек-листа', 'POST /api/students/{id}/sub': 'Перенёс студента в другую колонку',
    'POST /api/students/{id}/done': 'Нажал «Готово» (передал дальше)', 'POST /api/students/{id}/return': 'Запросил возврат студента', 'POST /api/students/{id}/graduate': 'Отметил окончание учёбы',
    'POST /api/students/{id}/comments': 'Написал комментарий', 'POST /api/students/{id}/docs': 'Загрузил документ', 'GET /api/docs/{id}': 'Открыл документ',
    'POST /api/returns/{id}/{act}': 'Ответил на запрос возврата', 'POST /api/groups': 'Создал группу вылета', 'PATCH /api/groups/{id}': 'Изменил группу вылета', 'DELETE /api/groups/{id}': 'Удалил группу вылета',
    'POST /api/time/{act}': 'Учёт времени', 'POST /api/students/{id}/move': 'Перенёс студента (директор)', 'DELETE /api/students/{id}': 'Удалил студента',
    'GET /api/users': 'Смотрел список сотрудников', 'POST /api/users': 'Создал учётку сотрудника', 'PATCH /api/users/{id}': 'Изменил учётку сотрудника', 'DELETE /api/users/{id}': 'Удалил заявку на учётку',
    'GET /api/payroll': 'Смотрел зарплаты и премии', 'POST /api/violations/{id}/excuse': 'Простил / вернул нарушение', 'POST /api/settings': 'Изменил настройки', 'POST /api/backup': 'Сделал резервную копию',
    'POST /api/update/check': 'Проверил обновления', 'POST /api/update/apply': 'Запустил обновление программы', 'POST /api/update/settings': 'Изменил настройки обновления', 'POST /api/teachnet': 'Изменил вход из дома: включил, выключил или ссылку', 'POST /api/teachnet/access': 'Изменил, кому можно входить из дома',
    'GET /api/audit': 'Смотрел журнал действий', 'POST /api/import/commit': 'Импортировал студентов из Excel', 'POST /api/security/key': 'Смотрел ключ шифрования', 'POST /api/partners': 'Добавил вуз-партнёр', 'PATCH /api/partners/{id}': 'Изменил вуз-партнёр', 'DELETE /api/partners/{id}': 'Удалил вуз-партнёр',
    'POST /api/students/{id}/apps': 'Добавил заявку в вуз', 'PATCH /api/students/{id}/apps/{app}': 'Изменил заявку в вуз', 'POST /api/students/{id}/apps/{app}/choose': 'Выбрал вуз студента',
    'DELETE /api/students/{id}/apps/{app}': 'Удалил заявку в вуз', 'PUT /api/students/{id}/apply-note': 'Изменил закрытую заметку подачи',
  };
  const TIME_ACTS = { in: 'Отметил приход', out: 'Отметил уход', away: 'Отошёл', back: 'Вернулся' };
  // в демо у каждого сотрудника «свой компьютер»
  const ipOf = uid => { const i = D.users.findIndex(u => u.id === uid); if (!uid || i < 0) return '192.168.1.77'; return D.users[i].role === 'director' ? '192.168.1.10' : '192.168.1.' + (20 + i); };
  const writeAudit = (uid, action, sid, detail, ok, at) => D.audit.push({ id: id(), at: at || nowS(), user_id: uid, ip: ipOf(uid), action, student_id: sid ?? null, detail: detail || '', ok: ok !== false });
  function auditAfter(mt, status, started) {
    if (!mt || !me) return;
    let action = AUDIT_NAMES[mt.key]; if (!action) return;
    const P = mt.params;
    if (mt.key === 'POST /api/time/{act}') { action = TIME_ACTS[P.act]; if (!action) return; } // ping не пишем
    let sid = null, detail = '';
    if (mt.key.includes('/api/students/{id}')) sid = +P.id;
    if (sid != null && mt.method !== 'GET') { const h = D.history.filter(x => x.student_id === sid && x.user_id === me.id && x.created_at >= started).pop(); if (h) detail = h.action; }
    if (mt.key === 'POST /api/returns/{id}/{act}') { const r = D.returns.find(x => x.id === +P.id); if (r) sid = r.student_id; detail = P.act === 'approve' ? 'одобрил' : 'отклонил'; }
    if (mt.key === 'PATCH /api/users/{id}' || mt.key === 'DELETE /api/users/{id}') { const u = user(+P.id); detail = u ? u.name : ''; }
    const ok = status < 400;
    // повторное открытие той же карточки в течение 2 минут не дублируем
    if (mt.method === 'GET' && ok) { const lim = tstr(new Date(Date.now() - 12e4)); if (D.audit.some(a => a.user_id === me.id && a.action === action && (a.student_id || 0) === (sid || 0) && a.detail === detail && a.at > lim)) return; }
    writeAudit(me.id, action, sid, detail, ok);
  }
  function auditWho(uid, lb) {
    const u = user(uid);
    if (!uid) return 'неизвестный';
    if (lb[uid] && u && !lb[uid].includes(u.name)) return lb[uid] + ' (' + u.name + ')';
    return lb[uid] || (u ? u.name : '');
  }
  const isView = a => /^(Открыл|Смотрел|Скачал)/.test(a);

  route('GET', '/api/state', () => ({ setup: false, user: me ? { ...pubUser(me), ...(asBy ? { as_by: asBy.id, as_name: asBy.name } : {}) } : null, version: VERSION, company: 'Qoldau Study' }), pub);
  route('POST', '/api/login', (q, b) => {
    const login = String(b.login || '').trim().toLowerCase(), u = D.users.find(x => x.login === login);
    if (!u || !u.active || u.role === 'pending') {
      writeAudit(u ? u.id : 0, 'Неудачный вход', null, 'логин: ' + login.slice(0, 40), false);
      if (u && u.role === 'pending' && u.pass === b.password) fail(400, 'Учётка ещё не подтверждена. Попроси директора подтвердить её в разделе «Сотрудники».');
      fail(400, 'Неверный логин или пароль');
    }
    if (u.pass !== b.password) { writeAudit(u.id, 'Неудачный вход', null, 'неверный пароль', false); fail(400, 'Неверный логин или пароль'); }
    me = u; asBy = null; writeAudit(u.id, 'Вход в программу', null, '', true);
    if (!isDir(me)) clockIn(me); // рабочий день начинается со входа
    return { ok: true };
  }, pub);
  route('POST', '/api/logout', () => { if (asBy) return backFromAs(); if (me) writeAudit(me.id, 'Выход из программы', null, '', true); me = null; return { ok: true }; }, pub);
  route('POST', '/api/register', (q, b) => {
    const name = String(b.name || '').trim(), login = String(b.login || '').trim().toLowerCase();
    if (name.length < 2) fail(400, 'Напиши имя и фамилию');
    if (!/^[a-z0-9._-]{3,30}$/.test(login)) fail(400, 'Логин: от 3 до 30 латинских букв или цифр, без пробелов. Например: aigerim');
    if (String(b.password || '').length < 6) fail(400, 'Пароль должен быть не короче 6 символов');
    if (D.users.some(u => u.login === login)) fail(400, 'Такой логин уже занят, придумай другой');
    D.users.push({ id: id(), login, name, role: 'pending', pass: b.password, active: false, salary: 280000, bonus: 70000, created_at: nowS() });
    writeAudit(0, 'Заявка на новую учётку', null, name + ', логин ' + login, true);
    return { ok: true };
  }, pub);
  route('GET', '/api/meta', () => ({ ...META, limits: { wc: si('limit_wc'), brk: si('limit_brk'), dl_docs: si('dl_docs'), dl_visa: si('dl_visa'), dl_travel: si('dl_travel') }, work: { start: settings.work_start, end: settings.work_end, lunch_start: settings.lunch_start, lunch_end: settings.lunch_end, late_after: settings.late_after }, users: D.users.filter(u => u.role !== 'pending').map(u => ({ id: u.id, role: u.role, active: u.active, label: label(u.id), ...(isDir(me) ? { name: u.name } : {}) })), me: { ...pubUser(me), ...(asBy ? { as_by: asBy.id, as_name: asBy.name } : {}) }, web: { allow: settings.web_allow ? settings.web_allow.split('\n') : [] } }));
  route('POST', '/api/password', (q, b) => { if (b.old !== me.pass) fail(400, 'Старый пароль неверный'); if (String(b.new || '').length < 6) fail(400, 'Пароль должен быть не короче 6 символов'); me.pass = b.new; return { ok: true }; });
  route('POST', '/api/login-name', (q, b) => {
    if (me.role !== 'director') fail(403, 'Логин может сменить только директор');
    if (b.password !== me.pass) fail(400, 'Пароль неверный');
    const login = String(b.login || '').trim().toLowerCase();
    if (!/^[a-z0-9._-]{3,30}$/.test(login)) fail(400, 'Логин: от 3 до 30 латинских букв или цифр, без пробелов. Например: director');
    if (D.users.some(u => u.login === login && u.id !== me.id)) fail(400, 'Такой логин уже есть у сотрудника, придумай другой');
    me.login = login; return { ok: true, login };
  });

  route('GET', '/api/students', q => {
    const scope = q.get('scope'); let L;
    if (isDir(me) && scope === 'archive') L = D.students.filter(s => s.archived).sort((a, b) => a.updated_at < b.updated_at ? 1 : -1);
    else if (isDir(me) && scope !== 'mine') L = D.students.filter(s => !s.archived);
    else if (scope === 'collected') return D.students.filter(s => s.collector_id === me.id && !(s.stage === 0 && s.owner_id === me.id)).map(view).map(s => ({ id: s.id, name: s.name, university: s.university, updated_at: s.updated_at, slots: s.slots, kandas: s.kandas, minor: s.minor }));
    else L = D.students.filter(s => s.owner_id === me.id && !s.archived);
    return L.slice().sort((a, b) => b.id - a.id).map(view).map(o => redact(me, o));
  });
  // «Диск» (disk.go) — демо: личные «Мои загрузки» в памяти
  if (!D.disk) { D.diskSeq = 9100; D.disk = [
    { id: 9001, parent_id: 0, kind: 'folder', name: 'Паспорта', size: 0, mime: '', at: tstr(new Date()) },
    { id: 9002, parent_id: 0, kind: 'file', name: 'Приглашение BLCU.pdf', size: 240000, mime: 'application/pdf', at: tstr(new Date()) },
    { id: 9003, parent_id: 9001, kind: 'file', name: 'Паспорт студента.jpg', size: 180000, mime: 'image/jpeg', at: tstr(new Date(Date.now() - 864e5)) },
  ]; }
  route('GET', '/api/disk', q => { const f = +(q.folder || 0); return { folder: f, crumbs: [], nodes: D.disk.filter(n => n.parent_id === f) }; });
  route('POST', '/api/disk/folder', (q, b) => { const id = ++D.diskSeq; D.disk.push({ id, parent_id: +(b.parent || 0), kind: 'folder', name: String(b.name || 'Новая папка').slice(0, 120), size: 0, mime: '', at: tstr(new Date()) }); return { ok: true, id }; });
  route('PATCH', '/api/disk/{id}', (q, b, p) => { const n = D.disk.find(x => x.id === +p.id); if (!n) fail(404, 'Не найдено'); n.name = String(b.name || n.name).slice(0, 120); return { ok: true }; });
  route('POST', '/api/disk/{id}/move', (q, b, p) => { const n = D.disk.find(x => x.id === +p.id); if (!n) fail(404, 'Не найдено'); n.parent_id = +(b.parent || 0); return { ok: true }; });
  route('DELETE', '/api/disk/{id}', (q, b, p) => { const rm = new Set([+p.id]); let grew = true; while (grew) { grew = false; for (const n of D.disk) if (rm.has(n.parent_id) && !rm.has(n.id)) { rm.add(n.id); grew = true; } } D.disk = D.disk.filter(n => !rm.has(n.id)); return { ok: true }; });

  route('POST', '/api/students', (q, b) => {
    if (!isDir(me) && me.role !== 'docs') fail(403, 'Студентов добавляет сбор документов или директор');
    if (!String(b.name || '').trim()) fail(400, 'Укажи имя студента');
    let st = 0, owner = me.id, coll = me.role === 'docs' ? me.id : null;
    if (isDir(me)) { if (b.stage >= 0 && b.stage <= 4) st = b.stage; owner = b.owner_id ?? pickOwner(st); if (st === 0) coll = owner; }
    const s = { id: id(), name: '', phone: '', mother_name: '', mother_phone: '', father_name: '', father_phone: '', university: '', wish: '', manager: '', kandas: false, minor: false, stage: 0, sub: 0, owner_id: null, collector_id: coll, stage_since: nowS(), deadline: '', checks: {}, inv_univ: '', inv_no: '', inv_reg: '', inv_pay: '', inv_arr: '', flight: '', group_id: null, graduated: null, archived: false, created_at: nowS(), updated_at: nowS(), price: 0, dir_note: '' };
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
    // данные приглашения — те же и в выбранной заявке в вуз (как syncChosenFromStudent)
    const ch = chosenApp(s.id);
    if (inv && ch && ['inv_univ', 'inv_no', 'inv_reg', 'inv_pay', 'inv_arr'].some(k => b[k] !== undefined)) Object.assign(ch, { univ: s.inv_univ || ch.univ, inv_no: s.inv_no, inv_reg: s.inv_reg, inv_pay: s.inv_pay, inv_arr: s.inv_arr, updated_by: me.id, updated_at: nowS() });
    if (fl && b.flight !== undefined) s.flight = String(b.flight).trim();
    if (isDir(me) && b.dir_note !== undefined) s.dir_note = String(b.dir_note).trim();
    if (isDir(me) && b.price !== undefined) { const n = +b.price; if (!(n >= 0)) fail(400, 'Сумма не может быть меньше нуля'); s.price = Math.round(n); }
    s.updated_at = nowS();
  }
  route('GET', '/api/students/{id}', (q, b, p) => {
    const s = studentFor(me, +p.id), lb = labels(), v = redact(me, view(s));
    const seeApps = isDir(me) || me.role === 'apply' || me.role === 'visa', ch = chosenApp(s.id);
    // приглашения других вузов видят только те, кому видны заявки
    const docs = D.docs.filter(d => d.student_id === s.id && (seeApps || stDoc(d))).sort((a, b) => a.slot < b.slot ? -1 : a.slot > b.slot ? 1 : (a.app || 0) - (b.app || 0) || b.version - a.version)
      .map(d => ({ id: d.id, slot: d.slot, version: d.version, name: d.name, size: d.size, mime: mimeOf(d.name), by: lb[d.by], at: d.at, app: d.app || 0 }));
    const out = {
      student: v, docs, comments: D.comments.filter(c => c.student_id === s.id).map(c => ({ id: c.id, who: lb[c.user_id], text: c.text, at: c.at })),
      group: s.group_id ? (D.groups.find(g => g.id === s.group_id) || {}).name || '' : '', owner_name: label(s.owner_id), collector_name: label(s.collector_id),
      can_act: canAct(me, s), done_block: doneBlock(s), next_name: s.stage < 4 ? label(pickOwner(s.stage + 1)) : '',
      can_return: canAct(me, s) && s.stage >= 1 && s.stage <= 3 && !retPending(s), return_to: s.stage >= 1 && s.stage <= 3 ? label(prevOwner(s)) : 'не назначен', required: requiredSlots(s, s.stage),
      fields: visibleFields(me), chosen_app: ch ? ch.id : 0,
    };
    if (seeApps) Object.assign(out, { apps: appsOf(s.id).map(pubApp), apps_edit: canEditApps(me, s), apps_choose: canChooseApp(me, s) });
    if (canNote(me, s)) Object.assign(out, { note_ok: true, note_set: !!s.apply_note });
    if (isDir(me)) out.history = D.history.filter(h => h.student_id === s.id).slice().reverse().map(h => ({ id: h.id, who: lb[h.user_id], text: h.action, at: h.created_at }));
    return out;
  });

  // ---------- заявки в вузы и закрытая заметка подачи (как apps.go) ----------
  const APP_ST = { prep: 'Готовим', sent: 'Подано', wait: 'Ждём ответ', refused: 'Отказ', invited: 'Приглашение пришло' };
  const appsOf = sid => D.apps.filter(a => a.student_id === sid).sort((a, b) => (b.chosen - a.chosen) || a.id - b.id);
  const pubApp = a => { const lb = labels(); return { id: a.id, partner_id: a.partner_id, univ: a.univ, program: a.program, sent_at: a.sent_at, deadline: a.deadline, status: a.status, inv_no: a.inv_no, inv_reg: a.inv_reg, inv_pay: a.inv_pay, inv_arr: a.inv_arr, chosen: !!a.chosen, created_by: lb[a.created_by] || '', created_at: a.created_at, updated_by: lb[a.updated_by] || '', updated_at: a.updated_at }; };
  const canEditApps = (u, s) => isDir(u) || (u.role === 'apply' && s.owner_id === u.id && !s.archived);
  const canChooseApp = (u, s) => isDir(u) || (canEditApps(u, s) && s.stage === 1);
  const canNote = (u, s) => isDir(u) || (u.role === 'apply' && s.owner_id === u.id);
  const partnerByName = n => D.partners.find(p => p.name.trim().toLowerCase() === String(n || '').trim().toLowerCase());
  function appIn(a, b) {
    ['univ', 'program', 'inv_no'].forEach(k => { if (b[k] !== undefined) a[k] = String(b[k]).trim().slice(0, 200); });
    Object.entries({ sent_at: 'Дата подачи', deadline: 'Срок', inv_reg: 'Регистрация до', inv_pay: 'Оплата до', inv_arr: 'Заезд' }).forEach(([k, t]) => {
      if (b[k] === undefined) return;
      const v = String(b[k]).trim(); if (v && !parseDay(v)) fail(400, t + ': выбери дату в календаре'); a[k] = v;
    });
    if (b.status !== undefined) { if (!APP_ST[b.status]) fail(400, 'Неверный статус заявки'); a.status = b.status; }
    if (b.partner_id > 0) {
      const pr = D.partners.find(x => x.id === +b.partner_id); if (!pr) fail(400, 'Вуз-партнёр не найден');
      a.partner_id = pr.id; if (!a.univ) a.univ = pr.name; if (!a.deadline && b.deadline === undefined) a.deadline = pr.deadline || '';
    } else if (b.partner_id !== undefined) a.partner_id = 0;
    else if (b.univ !== undefined) { const pr = partnerByName(a.univ); a.partner_id = pr ? pr.id : 0; if (pr && !a.deadline && b.deadline === undefined) a.deadline = pr.deadline || ''; }
    if (!a.univ) fail(400, 'Напиши вуз');
  }
  function syncStudent(s, a) { Object.assign(s, { inv_univ: a.univ, inv_no: a.inv_no, inv_reg: a.inv_reg, inv_pay: a.inv_pay, inv_arr: a.inv_arr, updated_at: nowS() }); if (s.stage === 1) s.deadline = a.inv_reg; }
  function chooseApp(s, a, auto) { D.apps.forEach(x => { if (x.student_id === s.id) x.chosen = x.id === a.id; }); syncStudent(s, a); hist(s.id, me.id, 'Выбран вуз: ' + a.univ + (auto ? ' (пришло приглашение)' : '')); }
  const appFor = (s, aid) => { const a = D.apps.find(x => x.id === +aid && x.student_id === s.id); if (!a) fail(404, 'Заявка не найдена'); return a; };
  const noEdit = () => fail(403, 'Заявки в вузы ведёт сотрудник подачи в вузы или директор');
  // первая заявка из прежних полей студента (как legacyApp): студенты из Excel
  function legacyApp(s) {
    if (D.apps.some(a => a.student_id === s.id)) return;
    const docs = D.docs.filter(d => d.student_id === s.id && (d.slot === 'adm' || d.slot === 'jw'));
    if (!['university', 'inv_univ', 'inv_no', 'inv_reg', 'inv_pay', 'inv_arr'].some(k => String(s[k] || '').trim()) && !docs.length) return;
    const name = String(s.inv_univ || s.university || '').trim() || 'Вуз не указан', pr = partnerByName(name);
    const st = docs.length || String(s.inv_no || '').trim() || s.stage > 1 || (s.stage === 1 && s.sub >= 3) ? 'invited' : s.stage === 1 && s.sub === 2 ? 'sent' : 'prep';
    const a = { id: id(), student_id: s.id, partner_id: pr ? pr.id : 0, univ: name, program: s.program || '', sent_at: '', deadline: '', status: st, inv_no: s.inv_no || '', inv_reg: s.inv_reg || '',
      inv_pay: s.inv_pay || '', inv_arr: s.inv_arr || '', chosen: st === 'invited', created_by: me.id, created_at: nowS(), updated_by: me.id, updated_at: nowS() };
    D.apps.push(a); docs.forEach(d => { d.app = a.id; });
  }
  route('POST', '/api/students/{id}/apps', (q, b, p) => {
    const s = studentFor(me, +p.id); if (!canEditApps(me, s)) noEdit();
    const a = { id: 0, student_id: s.id, partner_id: 0, univ: '', program: '', sent_at: '', deadline: '', status: 'prep', inv_no: '', inv_reg: '', inv_pay: '', inv_arr: '', chosen: false, created_by: me.id, created_at: nowS(), updated_by: me.id, updated_at: nowS() };
    appIn(a, b); a.id = id(); D.apps.push(a); s.updated_at = nowS();
    hist(s.id, me.id, `Добавлена заявка в вуз «${a.univ}»: ${APP_ST[a.status]}`);
    if (a.status === 'invited' && !chosenApp(s.id) && canChooseApp(me, s)) chooseApp(s, a, true);
    return { ok: true, id: a.id };
  });
  route('PATCH', '/api/students/{id}/apps/{app}', (q, b, p) => {
    const s = studentFor(me, +p.id), a = appFor(s, p.app); if (!canEditApps(me, s)) noEdit();
    const old = { ...a }, tmp = { ...a }; appIn(tmp, b); Object.assign(a, tmp, { updated_by: me.id, updated_at: nowS() }); s.updated_at = nowS();
    const parts = [];
    if (a.univ !== old.univ) parts.push(`вуз «${old.univ}» → «${a.univ}»`);
    if (a.status !== old.status) parts.push(`статус «${APP_ST[old.status]}» → «${APP_ST[a.status]}»`);
    if (['program', 'sent_at', 'deadline', 'inv_no', 'inv_reg', 'inv_pay', 'inv_arr', 'partner_id'].some(k => a[k] !== old[k])) parts.push('данные заявки');
    if (parts.length) hist(s.id, me.id, `Заявка в вуз «${a.univ}»: ${parts.join('; ')}`);
    if (a.chosen && a.status === 'refused') { a.chosen = false; hist(s.id, me.id, `Вуз «${a.univ}» больше не выбран: отказ`); }
    else if (a.chosen) syncStudent(s, a);
    else if (a.status === 'invited' && old.status !== 'invited' && !chosenApp(s.id) && canChooseApp(me, s)) chooseApp(s, a, true);
    return { ok: true };
  });
  route('POST', '/api/students/{id}/apps/{app}/choose', (q, b, p) => {
    const s = studentFor(me, +p.id), a = appFor(s, p.app);
    if (!canChooseApp(me, s)) fail(403, canEditApps(me, s) ? 'Студент уже ушёл с подачи в вузы: сменить вуз может только директор или администратор' : 'Вуз выбирает сотрудник подачи в вузы или директор');
    if (a.status === 'refused') fail(400, 'Это отказ: выбери вуз, от которого пришло приглашение');
    if (!a.chosen) { chooseApp(s, a, false); Object.assign(a, { updated_by: me.id, updated_at: nowS() }); }
    return { ok: true };
  });
  route('DELETE', '/api/students/{id}/apps/{app}', (q, b, p) => {
    const s = studentFor(me, +p.id), a = appFor(s, p.app); if (!canEditApps(me, s)) noEdit();
    const docs = D.docs.filter(d => d.student_id === s.id && d.app === a.id);
    if (docs.length && !isDir(me)) fail(403, 'В заявке уже есть приглашение или JW202: такую заявку удаляет только директор или администратор');
    D.docs = D.docs.filter(d => !docs.includes(d)); docs.forEach(d => delete D.blobs[d.id]);
    D.apps = D.apps.filter(x => x !== a); s.updated_at = nowS();
    hist(s.id, me.id, `Удалена заявка в вуз «${a.univ}»` + (docs.length ? ` и её документы: ${docs.length}` : ''));
    return { ok: true };
  });
  // закрытая заметка: в демо хранится как есть (на сервере — зашифрованной); каждое открытие — в журнал
  route('GET', '/api/students/{id}/apply-note', (q, b, p) => {
    const s = studentFor(me, +p.id);
    if (!canNote(me, s)) { writeAudit(me.id, 'Посмотрел закрытую заметку подачи', s.id, 'нет прав', false); fail(403, 'Закрытую заметку видят только сотрудник подачи в вузы, директор и администратор'); }
    writeAudit(me.id, 'Посмотрел закрытую заметку подачи', s.id, '', true);
    return { note: s.apply_note || '' };
  });
  route('PUT', '/api/students/{id}/apply-note', (q, b, p) => {
    const s = studentFor(me, +p.id); if (!canNote(me, s)) fail(403, 'Закрытую заметку меняют только сотрудник подачи в вузы, директор и администратор');
    const note = String(b.note || '').trim(); if ([...note].length > 4000) fail(400, 'Заметка слишком длинная: не больше 4000 знаков');
    s.apply_note = note; s.updated_at = nowS(); hist(s.id, me.id, note ? 'Изменена закрытая заметка подачи' : 'Закрытая заметка подачи очищена');
    return { ok: true };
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
  route('DELETE', '/api/students/{id}', (q, b, p) => { const s = studentFor(me, +p.id); D.students = D.students.filter(x => x !== s); D.docs = D.docs.filter(d => d.student_id !== s.id); D.apps = D.apps.filter(a => a.student_id !== s.id); return { ok: true }; }, dir);
  route('GET', '/api/docs/{id}', () => fail(404, 'В демо файлы не скачиваются'));

  route('GET', '/api/groups', () => {
    if (!isDir(me) && me.role !== 'travel') return [];
    return D.groups.filter(g => isDir(me) || g.owner_id === me.id).sort((a, b) => a.flight_date < b.flight_date ? -1 : 1).map(g => ({ ...g, owner: label(g.owner_id), members: D.students.filter(s => s.group_id === g.id).sort((a, b) => a.name < b.name ? -1 : 1).map(s => ({ id: s.id, name: s.name, university: s.inv_univ, arrival: s.inv_arr, flew: s.stage > 3 })) }));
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
    if (asBy) return myStatus(me.id); // директор под учёткой сотрудника время сотрудника не трогает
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

  // ---------- 1.9: «Моя зарплата», выплаты, вход директора под учёткой сотрудника, вкладки браузера ----------
  const payWindow = ym => { const [y, m] = ym.split('-').map(Number), to = Math.min(Math.max(si('pay_day_to') || 7, 1), 28), last = dstr(new Date(y, m, to)); return { from: dstr(new Date(y, m, 1)), to: last, late: todayS() > last }; };
  const payFines = () => ({ late: si('fine_late'), overdue: si('fine_overdue'), break: si('fine_break') });
  function payRules() {
    const warn = ['late', 'overdue', 'break'].filter(k => settings['warn_first_' + k] === '1').map(k => META.violations[k].toLowerCase());
    return [`Рабочий день ${settings.work_start}–${settings.work_end}, обед ${settings.lunch_start}–${settings.lunch_end}`, 'Рабочий день начинается, когда утром входишь в программу по логину и паролю. Уходя, нажми «Закончить работу»',
      `В ${settings.work_end} программа сама выходит. Если войдёшь снова, это время считается переработкой`, `Опоздание считается после ${settings.late_after}`,
      `Короткий перерыв до ${si('limit_wc')} мин за раз, обычные перерывы до ${si('limit_brk')} мин в день (кнопка «Отойти»)`,
      warn.length ? 'Первый раз за месяц только предупреждение: ' + warn.join(', ') + '. Остальные нарушения — сразу штраф' : 'Каждое нарушение — сразу штраф, без предупреждения',
      settings.fine_order === 'bonus' ? 'Штрафы снимаются только с премии, оклад не уменьшается' : 'Штрафы снимаются сначала с премии, а когда премия закончилась — с оклада',
      ...(settings.salary_by_days === '1' ? ['Оклад начисляется за отработанные дни'] : []),
      `Зарплата за месяц выплачивается с 1 по ${si('pay_day_to')} число следующего месяца. Что не выплачено, переходит на следующий месяц`];
  }
  const payable = u => u && !u.deleted && !['director', 'admin', 'pending', 'sales'].includes(u.role);
  route('GET', '/api/payroll', q => {
    const rows = D.users.filter(payable).map(u => computePay(u.id, q.get('month'))), ym = monthRange(q.get('month'))[0].slice(0, 7), totals = {};
    rows.forEach(p => ['total', 'advance', 'to_pay', 'carry', 'due', 'paid', 'left', 'fines'].forEach(k => totals[k] = (totals[k] || 0) + p[k]));
    return { rows, totals, month: ym, window: payWindow(ym), fines: payFines(),
      rules: { track_from: settings.pay_track_from, by_days: settings.salary_by_days === '1', fine_order: settings.fine_order, warn_first: { late: settings.warn_first_late === '1', overdue: settings.warn_first_overdue === '1', break: settings.warn_first_break === '1' } } };
  }, dir);
  route('POST', '/api/payroll/pay', (q, b) => {
    const u = user(+b.user_id); if (!payable(u)) fail(400, 'Сотрудник не найден');
    if (!/^\d{4}-\d{2}$/.test(b.month || '')) fail(400, 'Не указан месяц');
    if (b.month < settings.pay_track_from) fail(400, 'Выплаты в программе ведутся с ' + monthLabelRu(settings.pay_track_from) + '. Этот месяц уже закрыт по-старому');
    if (b.month > dstr(new Date()).slice(0, 7)) fail(400, 'Этот месяц ещё не начался. Аванс отмечается в разделе «Аванс»');
    const a = Math.round(+b.amount); if (!(a > 0) || a > 1e8) fail(400, 'Укажите сумму выплаты больше нуля. Ошибочную отметку удалите крестиком');
    if (!parseDay(b.paid_on || '')) fail(400, 'Дата выплаты в формате ГГГГ-ММ-ДД');
    PAYS.push({ id: id(), user_id: u.id, month: b.month, amount: a, paid_on: b.paid_on, note: String(b.note || '').trim().slice(0, 300) });
    return computePay(u.id, b.month);
  }, dir);
  route('DELETE', '/api/payroll/pay/{id}', (q, b, p) => { const i = PAYS.findIndex(x => x.id === +p.id); if (i < 0) fail(404, 'Выплата не найдена'); PAYS.splice(i, 1); return { ok: true }; }, dir);
  route('GET', '/api/me/pay', q => {
    if (isDir(me) || me.role === 'admin') fail(404, 'Нет данных');
    if (me.role === 'sales') fail(400, 'Зарплата продажников — в разделе «Мои продажи»');
    const p = computePay(me.id, q.get('month'));
    return { pay: p, window: payWindow(monthRange(q.get('month'))[0].slice(0, 7)), rules: payRules(), fines: payFines() };
  });
  const monthLabelRu = ym => { const [y, m] = ym.split('-'); return ['январь', 'февраль', 'март', 'апрель', 'май', 'июнь', 'июль', 'август', 'сентябрь', 'октябрь', 'ноябрь', 'декабрь'][+m - 1] + ' ' + y; };
  route('POST', '/api/users/{id}/login-as', (q, b, p) => {
    if (asBy) fail(403, 'Сначала вернись к себе');
    const t = user(+p.id);
    if (!t || !t.active || t.deleted || ['director', 'admin', 'pending'].includes(t.role)) fail(400, 'Под этой учёткой войти нельзя');
    writeAudit(me.id, 'Вошёл под учёткой сотрудника', null, t.name, true);
    C.msgs.push({ id: id(), room: 'dm', sender_id: me.id, recipient_id: t.id, body: `Директор зашёл в твою учётку Qoldau в ${nowS().slice(11, 16)}, чтобы посмотреть или помочь с работой. Это записано в журнал.`, important: false, read_at: '', created_at: nowS(), deleted_at: '', deleted_by: null });
    asBy = me; me = t; return { ok: true };
  }, dir);
  function backFromAs() { writeAudit(asBy.id, 'Вышел из учётки сотрудника', null, me.name, true); me = asBy; asBy = null; return { back: true }; }
  route('POST', '/api/login-as/back', () => asBy ? backFromAs() : { back: false });
  const PREFS = {};
  route('GET', '/api/me/gpt-chat', () => ({ url: '' })); // свой чат ChatGPT (gptchat.go): в демо ChatGPT не открывается
  route('POST', '/api/me/gpt-chat', () => fail(400, 'В демо ChatGPT не открывается'));
  route('DELETE', '/api/users/{id}/gpt-chat', () => ({ ok: true }), dir);
  route('GET', '/api/me/prefs/{key}', (q, b, p) => { if (p.key !== 'webtabs') fail(404, 'Нет такой настройки'); return PREFS[me.id + ':' + p.key] ?? null; });
  route('POST', '/api/me/prefs/{key}', (q, b, p) => { if (p.key !== 'webtabs') fail(404, 'Нет такой настройки'); if (!asBy) PREFS[me.id + ':' + p.key] = b; return { ok: true }; });

  route('GET', '/api/users', () => D.users.filter(u => !u.deleted).map(pubUser), dir);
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
  route('DELETE', '/api/users/{id}', (q, b, p) => {
    const u = user(+p.id); if (!u || u.deleted) fail(404, 'Учётка не найдена');
    if (u.id === me.id || u.role === 'director') fail(400, 'Учётку директора удалить нельзя');
    if (u.role === 'pending') { D.users = D.users.filter(x => x !== u); return { ok: true }; }
    if (u.active) reassignFrom(u.id, me.id);
    u.active = false; u.deleted = true; u.login = u.login + '~' + u.id; u.pass = null;
    return { ok: true };
  }, dir);
  route('GET', '/api/summary', () => {
    const today = todayS(), soon = dstr(addDays(now(), 3));
    const forgot = D.students.filter(s => !s.archived && s.stage < 4).map(view).filter(v => v.forgotten);
    const users = D.users.filter(u => u.active && u.role !== 'director' && u.role !== 'pending').map(u => { const L = D.students.filter(s => s.owner_id === u.id && !s.archived); return { id: u.id, name: u.name, label: label(u.id), role: u.role, total: L.length, overdue: L.filter(s => s.deadline && s.deadline < today).length, soon: L.filter(s => s.deadline && s.deadline >= today && s.deadline <= soon).length, forgot: forgot.filter(v => v.owner_id === u.id).length }; });
    const stages = [0, 0, 0, 0, 0]; D.students.filter(s => !s.archived).forEach(s => stages[s.stage]++);
    const forgotten = forgot.map(v => ({ id: v.id, name: v.name, owner: label(v.owner_id), idle: v.idle })).sort((a, b) => b.idle - a.idle);
    return { users, stages, unassigned: D.students.filter(s => !s.archived && s.owner_id == null).length, pending_returns: D.returns.filter(r => r.status === 'pending').length, archived: D.students.filter(s => s.archived).length, pending_users: D.users.filter(u => u.role === 'pending').length, presence: presenceOn(today), backup: backupInfo(), forgotten, forgot_days: si('forgot_days') };
  }, dir);
  route('GET', '/api/time/day', q => { const d = parseDay(q.get('date')) ? q.get('date') : todayS(); return { day: d, rows: presenceOn(d) }; }, dir);

  route('POST', '/api/violations/{id}/excuse', (q, b, p) => { const v = D.violations.find(x => x.id === +p.id); if (v) v.excused = !!b.excused; return { ok: true }; }, dir);
  route('GET', '/api/settings', () => ({ settings: { ...settings }, backup: backupInfo(), addresses: ['192.168.1.10'], port: 8080, version: VERSION, base: 'C:\\Qoldau' }), dir);
  route('POST', '/api/settings', (q, b) => {
    for (const [k, v0] of Object.entries(b)) {
      if (!(k in settings)) continue; const v = String(v0).trim();
      if (/^(work_|lunch_|late_)/.test(k) && !/^([01]\d|2[0-3]):[0-5]\d$/.test(v)) fail(400, 'Время в формате ЧЧ:ММ, например 10:00');
      if (['dl_docs', 'dl_visa', 'dl_travel', 'limit_wc', 'forgot_days', 'limit_brk', 'fine_late', 'fine_overdue', 'fine_break', 'backup_keep', 'session_hours', 'backup_hours', 'pay_day_to'].includes(k) && !/^\d+$/.test(v)) fail(400, 'Нужно целое число: ' + k);
      if (k.startsWith('warn_first_') || k === 'salary_by_days') { settings[k] = v === '1' ? '1' : '0'; continue; }
      if (k === 'fine_order') { settings[k] = v === 'bonus' ? 'bonus' : 'bonus_salary'; continue; }
      if (k === 'pay_track_from' && !/^\d{4}-(0[1-9]|1[0-2])$/.test(v)) fail(400, 'Месяц в формате ГГГГ-ММ');
      if (k === 'pay_day_to' && !(+v >= 1 && +v <= 28)) fail(400, 'Зарплату выплачиваем с 1 по … число: от 1 до 28');
      if (k === 'holidays') { const l = v.split(/[\s,;]+/).filter(Boolean); const bad = v.split('\n').find(line => line.split(/[\s,;]+/).filter(Boolean).some(x => !parseDay(x))); if (bad) fail(400, 'Праздник: «' + bad.trim() + '» — не дата. Пишите по одной дате в строке, например 2027-01-01'); settings[k] = [...new Set(l)].sort().join('\n'); continue; }
      if (k === 'web_allow') { settings[k] = v.toLowerCase().split(/[\s,;]+/).map(x => x.replace(/^[a-z]+:\/\//, '').replace(/[\/?#:].*/, '').replace(/^(\*\.|www\.)/, '')).filter(Boolean).join('\n'); continue; }
      settings[k] = k === 'overtime_coef' ? v.replace(',', '.') : v;
    }
    return { ok: true };
  }, dir);
  route('GET', '/api/update', () => ({ current: VERSION, repo: 'sulaimanovilyar-star/qoldau-app', token_set: true, token_exp: '', available: '', notes: '', checked: lastBackup, check_error: '', error: '', done: '', service: true, auto: true }), dir);
  route('POST', '/api/update/check', () => fail(400, 'В демо обновления не проверяются'), dir);
  route('POST', '/api/update/settings', () => fail(400, 'В демо настройки обновлений не меняются'), dir);
  route('POST', '/api/update/apply', () => fail(400, 'В демо обновления не ставятся'), dir);
  route('POST', '/api/backup', () => { lastBackup = nowS(); return { last: lastBackup }; }, dir);
  // вход из дома (teachnet.go): в демо туннель не запускается, а «Кому можно из дома» работает как в программе
  const netRole = r => r === 'teacher' || r === 'director';
  const netAllowed = u => u.net_access === 'yes' || (u.net_access !== 'no' && netRole(u.role));
  const netUsers = () => D.users.filter(u => u.active && !u.deleted && u.role !== 'pending').sort((a, b) => a.name.localeCompare(b.name));
  const netList = () => netUsers().map(u => ({ id: u.id, name: u.name, role: u.role, allowed: netAllowed(u), by_role: netRole(u.role) }));
  route('GET', '/api/teachnet', () => ({ on: false, url: '', err: '', host: '', token_set: false, allowed: netList().filter(x => x.allowed).length }), dir);
  route('POST', '/api/teachnet', () => fail(400, 'В демо вход из дома не включается'), dir);
  route('GET', '/api/teachnet/access', () => ({ users: netList() }), dir);
  route('POST', '/api/teachnet/access', (q, b) => {
    const want = new Set((b.allow || []).map(Number));
    netUsers().forEach(u => { const w = want.has(u.id); if (w !== netAllowed(u)) u.net_access = w === netRole(u.role) ? '' : (w ? 'yes' : 'no'); });
    return { users: netList() };
  }, dir);

  function mimeOf(n) { const e = (n.split('.').pop() || '').toLowerCase(); return { pdf: 'application/pdf', jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', webp: 'image/webp', gif: 'image/gif', mp4: 'video/mp4', mov: 'video/quicktime', webm: 'video/webm' }[e] || 'application/octet-stream'; }
  function backupInfo() { return { last: lastBackup, error: '', dir: settings.backup_dir || 'C:\\Qoldau\\backups', dir2: settings.backup_dir2, last2: settings.backup_dir2 ? lastBackup : '', error2: '', key_saved: keySaved, key_error: '' }; }
  // просмотр документов (demo-viewer.js)
  window.__demoDoc = did => { const d = D.docs.find(x => x.id === did); if (!d) return null; const st = D.students.find(x => x.id === d.student_id); return { blob: D.blobs[did] || null, student: st ? st.name : '', name: d.name }; };
  window.__demoAuditDoc = did => { const d = D.docs.find(x => x.id === did); if (d && me) { const sl = META.slots.find(x => x.key === d.slot); writeAudit(me.id, 'Открыл документ', d.student_id, (sl ? sl.title + ' (' : '(') + d.name + ')', true); } };

  // ---------- ключ шифрования (как backup.go) ----------
  route('POST', '/api/security/key', (q, b) => { if (b.password !== me.pass) fail(400, 'Неверный пароль'); return { key: '3f9a1c7e 52b0d4a8 e61f2c93 7d4b8a05 c2e97f13 a8d6045b 19ce7f2a 6b30d58e' }; }, dir);
  route('POST', '/api/security/key-saved', () => { keySaved = true; return { ok: true }; }, dir);

  // ---------- импорт из Excel (как import.go; в демо CSV читается по-настоящему, Excel показывается примером) ----------
  const IMPORT_FIELDS = [['mother_phone', 'Телефон мамы', h => /мам|мать/.test(h) && /тел|номер/.test(h)], ['father_phone', 'Телефон папы', h => /пап|отец|отца/.test(h) && /тел|номер/.test(h)], ['mother_name', 'Мама', h => /мам|мать/.test(h)], ['father_name', 'Папа', h => /пап|отец|отца/.test(h)], ['manager', 'Продажник', h => /продаж|менеджер/.test(h)], ['university', 'Вуз (пожелание)', h => /вуз|универ/.test(h)], ['stage', 'Этап', h => /этап|статус/.test(h)], ['price', 'Сумма договора', h => /сумм|стоимост|цена/.test(h)], ['phone', 'Телефон студента', h => /тел|номер/.test(h)], ['name', 'ФИО студента', h => /фио|студент|имя|фамил/.test(h)]];
  const parseStage = v => { const h = String(v || '').toLowerCase().trim(); if (!h) return -1; if (/учит|учеб/.test(h)) return 4; if (/билет|вылет/.test(h)) return 3; if (/виз/.test(h)) return 2; if (/подач|вуз|приглаш/.test(h)) return 1; if (/документ|сбор|нов/.test(h)) return 0; return -2; };
  const nameKey = n => String(n).toLowerCase().replace(/ё/g, 'е').split(/\s+/).filter(Boolean).sort().join(' ');
  async function importPreview(file) {
    let table;
    if (/\.csv$/i.test(file.name)) {
      const t = (await file.text()).replace(/^\ufeff/, ''), first = t.split('\n')[0];
      const sep = (first.match(/;/g) || []).length > (first.match(/,/g) || []).length ? ';' : ',';
      table = t.split(/\r?\n/).filter(l => l.trim()).map(l => l.split(sep).map(x => x.replace(/^"|"$/g, '').trim()));
    } else {
      table = [['ФИО', 'Телефон', 'Мама', 'Тел. мамы', 'Вуз', 'Продажник', 'Этап', 'Сумма'], ['Нурпеисова Алия', '87000000101', 'Жанар', '87000000102', 'Пекинский университет', 'Асель', 'Сбор документов', '1 600 000'], ['Сейткали Данияр', '87000000103', 'Гаухар', '', 'Уханьский университет', 'Марат', 'виза', '1 450 000'], ['Ахметова Зарина', '87000000104', '', '', 'Харбинский политех', 'Асель', 'подача', ''], ['Омаров Ильяс', '87000000105', 'Сауле', '87000000106', 'Сычуаньский университет', 'Марат', '', '1 300 000']];
    }
    const hdr = table[0].map(h => h.toLowerCase()), cols = {}, used = {};
    hdr.forEach((h, j) => { for (const [k, , m] of IMPORT_FIELDS) if (!used[k] && h && m(h)) { cols[j] = k; used[k] = true; break; } });
    if (!used.name) fail(400, 'Не нашёл строку с заголовками. Нужен хотя бы столбец «ФИО студента». Можно скачать шаблон.');
    const titles = Object.fromEntries(IMPORT_FIELDS.map(([k, t]) => [k, t]));
    const exist = new Set(D.students.map(x => nameKey(x.name))), seen = new Set();
    const rows = table.slice(1).map((r, i) => {
      const vals = {}; Object.entries(cols).forEach(([j, k]) => vals[k] = r[j] || '');
      const row = { line: i + 2, vals, stage: parseStage(vals.stage), price: +String(vals.price || '').replace(/[^\d]/g, '') || 0, errors: [], dup: false };
      if (!vals.name) row.errors.push('нет ФИО'); if (row.stage === -2) row.errors.push('непонятный этап «' + vals.stage + '»');
      const k = nameKey(vals.name || ''); if (k && (exist.has(k) || seen.has(k))) row.dup = true; seen.add(k);
      return row;
    });
    importRows = rows;
    return { token: 'demo', mapping: table[0].map((h, j) => ({ header: h, field: cols[j] ? titles[cols[j]] : 'не используется' })), rows: rows.slice(0, 50), total: rows.length, ok: rows.filter(r => r.vals.name && !r.dup).length, dup: rows.filter(r => r.dup).length, bad: rows.filter(r => !r.vals.name).length, file: file.name };
  }
  route('POST', '/api/import/commit', (q, b) => {
    if (!importRows) fail(400, 'Загрузка устарела. Выбери файл ещё раз.');
    let created = 0, skipped = 0;
    importRows.forEach(r => {
      if (!r.vals.name || (r.dup && !b.with_dups)) { skipped++; return; }
      const st = r.stage >= 0 ? r.stage : (+b.default_stage || 0), owner = pickOwner(st);
      const x = { id: id(), name: r.vals.name, phone: r.vals.phone || '', mother_name: r.vals.mother_name || '', mother_phone: r.vals.mother_phone || '', father_name: r.vals.father_name || '', father_phone: r.vals.father_phone || '', university: r.vals.university || '', wish: '', manager: r.vals.manager || '', kandas: false, minor: false, stage: 0, sub: 0, owner_id: null, collector_id: st === 0 ? owner : null, stage_since: nowS(), deadline: '', checks: {}, inv_univ: '', inv_no: '', inv_reg: '', inv_pay: '', inv_arr: '', flight: '', group_id: null, graduated: null, archived: false, created_at: nowS(), updated_at: nowS(), price: r.price, dir_note: '' };
      D.students.push(x); moveTo(x, st, 0, owner, me.id, `Импортирован из Excel (строка ${r.line}): этап «${META.stages[st]}», ответственный ${label(owner)}`); legacyApp(x); created++;
    });
    importRows = null;
    return { created, skipped };
  }, dir);

  // ---------- вузы-партнёры (как partners.go) ----------
  const PFIELDS = ['program', 'name', 'city', 'deadline', 'price', 'specialties', 'about'];
  function partnerIn(b) {
    const p = {}; PFIELDS.forEach(k => p[k] = String(b[k] ?? '').trim().slice(0, 4000));
    if (!p.program) fail(400, 'Напиши название программы');
    if (!p.name) fail(400, 'Напиши название вуза');
    if (!p.city) fail(400, 'Напиши город');
    if (p.deadline && !parseDay(p.deadline)) fail(400, 'Дедлайн: выбери дату в календаре');
    return p;
  }
  // отдел продаж смотрит карточки; остальным — вуз, город, программа и срок для заявки в вуз
  route('GET', '/api/partners', () => D.partners.slice().sort((a, b) => a.program.localeCompare(b.program, 'ru')).map(p => isDir(me)
    ? { media: [], ...p, students: D.students.filter(s => !s.archived && (s.inv_univ.includes(p.name) || s.university.includes(p.name))).length }
    : me.role === 'sales' || me.role === 'rop' ? { media: [], ...p } : { id: p.id, program: p.program, name: p.name, city: p.city, deadline: p.deadline, media: [] }));
  route('POST', '/api/partners/{id}/media', () => fail(400, 'В демо фото и видео не сохраняются'), dir);
  route('POST', '/api/partners', (q, b) => { const p = { id: id(), ...partnerIn(b), created_at: nowS() }; D.partners.push(p); return { id: p.id }; }, dir);
  route('PATCH', '/api/partners/{id}', (q, b, p) => { const x = D.partners.find(y => y.id === +p.id); if (!x) fail(404, 'Программа не найдена'); Object.assign(x, partnerIn(b)); return { ok: true }; }, dir);
  route('DELETE', '/api/partners/{id}', (q, b, p) => { D.partners = D.partners.filter(y => y.id !== +p.id); return { ok: true }; }, dir);

  // ---------- продажи: в демо только пустой раздел (настоящие деньги — только на сервере) ----------
  const T0 = { count: 0, clients: 0, amount: 0, paid: 0, left: 0, refunded: 0, received: 0, retained: 0, flagged: 0 };
  route('GET', '/api/deals', q => ({ mode: q.get('mode') || 'main', deals: [], totals: T0, by_status: {}, counts: { main: 0, archive: 0, refunds: 0, all: 0 }, managers: [], programs: ['6+6', '4+6', '1', '4+1'],
    ...(q.get('mode') === 'archive' ? { archive: { '4+6': T0, '6+6': T0 } } : {}) }), dir);
  route('GET', '/api/deals/due', () => [], dir);
  route('GET', '/api/deals/control', () => [], dir);
  route('GET', '/api/deals/noseller', () => ({ groups: [], sellers: [], total: 0 }), dir);
  route('GET', '/api/search', q => { // в демо сделок нет: ищем только студентов по ФИО
    const v = (q.get('q') || '').toLowerCase().trim();
    if (v.length < 2) return { students: [], deals: [] };
    return { students: D.students.filter(s => String(s.name).toLowerCase().includes(v)).slice(0, 20).map(s => ({ id: s.id, name: s.name, stage: s.stage, archived: !!s.archived, contracts: [] })), deals: [] };
  }, dir);
  route('GET', '/api/deals/register', () => ({ rows: [], max: 0, numbers: 0, gaps: 0, dups: 0, no_file: 0, no_number: 0 }), dir);
  route('POST', '/api/deals', () => fail(400, 'В демо продажи не сохраняются'), dir);
  route('POST', '/api/deals/import', () => fail(400, 'В демо перенос из Бугмашины недоступен'), dir);
  route('GET', '/api/expenses', q => ({ mode: q.get('mode') || 'month', month: q.get('month') || '', rows: [], total: 0, count: 0, no_dept: 0, undated: 0, by_group: [], other_warn: false, months: [], departments: [], categories: [], groups: ['Аренда', 'Маркетинг', 'Зарплата', 'Прочее'], prev_total: 0 }), dir);
  route('POST', '/api/expenses', () => fail(400, 'В демо расходы не сохраняются'), dir);
  route('POST', '/api/expenses/import', () => fail(400, 'В демо перенос из Бугмашины недоступен'), dir);
  route('GET', '/api/admissions', () => ({ steps: [['prep', 'Подготовка'], ['docs', 'Сбор документов'], ['applied', 'Документы поданы'], ['invited', 'Приглашение'], ['jw202', 'JW202'], ['visa', 'Виза'], ['tickets', 'Билеты и вылет'], ['departed', 'Вылетел'], ['refused', 'Отказ']].map(([key, label]) => ({ key, label, next: '' })), counts: {}, rows: [], kpi: { total: 0, active: 0, enrolled: 0, departed: 0, refused: 0, rate: 0, stale: 0, overdue: 0, nouni: 0, nodocs: 0 }, universities: [], intakes: [], stale_days: 14 }), dir);
  route('POST', '/api/admissions/import', () => fail(400, 'В демо перенос из Бугмашины недоступен'), dir);
  const ADV_NAMES = { pending: 'Ждёт решения', approved: 'Одобрено', rejected: 'Отклонено', paid: 'Выплачено', cancelled: 'Отменена' };
  route('GET', '/api/advance/me', () => ({ state: { status: 'green', reason: '', blocked: false, week: '', can_ask: true, limit: 0, taken_week: 0 }, rows: [], status_names: ADV_NAMES }));
  route('POST', '/api/advance', () => fail(400, 'В демо заявки на аванс не сохраняются'));
  route('GET', '/api/advances', () => ({ rows: [], tiles: {}, week: '', month: new Date().toISOString().slice(0, 7), weeks: [], months: [], employees: [], status_names: ADV_NAMES, week_limit: 0 }), dir);
  route('POST', '/api/advances/import', () => fail(400, 'В демо перенос из Бугмашины недоступен'), dir);
  // ---------- обучение (языковая школа, как teaching.go): в демо пустой раздел ----------
  const TEACH_TILES = { total: 0, unassigned: 0, not_marked: 0, day_not_marked: 0, attention: 0, avg_att: null, avg_score: null, hw: null, lessons: 0, absent: 0, late: 0, ending: 0, last_fill: '' };
  route('GET', '/api/teaching', q => {
    const per = q.get('period') || todayS().slice(0, 7);
    return { period: per, date: q.get('date') || todayS(), month: per === 'all' ? todayS().slice(0, 7) : per, is_dir: true, students: [], groups: [], teachers: [], tiles: TEACH_TILES, control: [], credits: {}, rate: 1167,
      mark_names: { present: 'Был', late: 'Опоздал', excused: 'Уважительная причина', absent: 'Не был' }, risk_names: { stable: 'Стабильно', attention: 'Требует внимания', critical: 'Критично', nodata: 'Нет данных' } };
  }, dir);
  route('GET', '/api/teaching/credits', q => ({ month: q.get('month') || todayS().slice(0, 7), rate: 1167, teachers: [] }), dir);
  route('GET', '/api/teaching/journal', q => ({ teacher: 0, month: q.get('month') || todayS().slice(0, 7), teachers: [], students: [], groups: [], days: [], marks: {}, credits: 0,
    mark_names: { present: 'Был', late: 'Опоздал', excused: 'Уважительная причина', absent: 'Не был' } }));
  route('POST', '/api/teaching/students', () => fail(400, 'В демо ученики языковой школы не сохраняются'), dir);
  route('POST', '/api/teaching/groups', () => fail(400, 'В демо группы не сохраняются'), dir);
  route('POST', '/api/teaching/rate', () => fail(400, 'В демо ставка не сохраняется'), dir);
  route('POST', '/api/teaching/import', () => fail(400, 'В демо перенос из Бугмашины недоступен'), dir);
  // ---------- задачи, лента и сообщения (как tasks.go, feed.go, messages.go, упрощённо; файлы в демо не загружаются) ----------
  const TK_ST = { todo: 'Новая', accepted: 'Принята', in_progress: 'В работе', done: 'Выполнена', cancelled: 'Отменена' };
  const TK_IMP = { low: 'Низкая', normal: 'Обычная', high: 'Высокая', critical: 'Критическая' };
  const C = { tasks: [], log: [], posts: [], comments: [], likes: [], acks: [], msgs: [], chatRead: {}, seeded: false };
  const minS = () => nowS().slice(0, 16);
  const cUsers = () => D.users.filter(u => u.active && u.role !== 'pending').map(u => ({ id: u.id, label: label(u.id), role: u.role, me: u.id === me.id, ...(isDir(me) ? { name: u.name } : {}) }));
  function cSeed() {
    if (C.seeded) return; C.seeded = true;
    const dirU = D.users.find(u => u.role === 'director'), by = r => (D.users.find(u => u.role === r) || {}).id;
    if (!dirU) return;
    const ago = (d, h) => { const x = addDays(now(), -d); x.setHours(h, 0, 0, 0); return tstr(x).slice(0, 16); };
    const st = D.students.find(s => s.stage === 1);
    C.tasks.push({ id: id(), title: 'Проверить перевод аттестата', body: 'Перевод пришёл от переводчика, проверь даты и печать.', importance: 'high', status: 'todo', author_id: dirU.id, assignee_id: by('apply'), student_id: st ? st.id : null, due: ago(1, 18), seen_at: '', started_at: '', done_at: '', result: '', cancelled_at: '', created_at: ago(3, 10) + ':00', updated_at: ago(3, 10) + ':00' });
    C.tasks.push({ id: id(), title: 'Позвонить в посольство по записи', body: '', importance: 'normal', status: 'in_progress', author_id: dirU.id, assignee_id: by('visa'), student_id: null, due: tstr(addDays(now(), 2)).slice(0, 10) + ' 19:00', seen_at: ago(1, 11), started_at: ago(1, 12), done_at: '', result: '', cancelled_at: '', created_at: ago(1, 10) + ':00', updated_at: ago(1, 12) + ':00' });
    C.posts.push({ id: id(), kind: 'post', author_id: dirU.id, body: 'С понедельника приходим к 9:30: начинается приём документов на осенний набор.', important: true, pinned: true, mentions: [], student_id: null, repost_of: null, created_at: ago(2, 9) + ':00' });
    C.posts.push({ id: id(), kind: 'post', author_id: by('docs'), body: 'Кто знает, сколько сейчас делают апостиль в ЦОНе?', important: false, pinned: false, mentions: [], student_id: null, repost_of: null, created_at: ago(1, 15) + ':00' });
    C.msgs.push({ id: id(), room: 'all', sender_id: by('docs'), recipient_id: null, body: 'Всем доброе утро!', important: false, read_at: '', created_at: ago(0, 9) + ':05', deleted_at: '', deleted_by: null });
    C.msgs.push({ id: id(), room: 'dm', sender_id: dirU.id, recipient_id: by('apply'), body: 'Аружан, по Пекинскому университету есть новости?', important: false, read_at: '', created_at: ago(0, 10) + ':12', deleted_at: '', deleted_by: null });
  }
  const tkOut = t => {
    const s = t.student_id ? D.students.find(x => x.id === t.student_id) : null, open = t.status !== 'done' && t.status !== 'cancelled';
    return { ...t, author: label(t.author_id), assignee: label(t.assignee_id), student: s ? s.name : '', student_stage: s ? (META.stages[s.stage] || '') : '', can_open: !!s, client: '',
      open, overdue: open && !!t.due && t.due < minS(), mine: t.assignee_id === me.id, manage: t.author_id === me.id || isDir(me), imported: false };
  };
  const tkVisible = t => isDir(me) || t.author_id === me.id || t.assignee_id === me.id;
  const tkFor = tid => { cSeed(); const t = C.tasks.find(x => x.id === tid); if (!t || !tkVisible(t)) fail(404, 'Задача не найдена'); return t; };
  const tkLog = (t, text) => { C.log.push({ task_id: t.id, user_id: me.id, text, at: nowS() }); t.updated_at = nowS(); };
  function tkCounts() {
    cSeed();
    const l = C.tasks.map(tkOut), mine = l.filter(t => t.mine && t.open), given = l.filter(t => t.author_id === me.id && t.assignee_id !== me.id && t.open);
    const c = { mine_open: mine.length, mine_new: mine.filter(t => !t.seen_at).length, mine_overdue: mine.filter(t => t.overdue).length, given_open: given.length, given_overdue: given.filter(t => t.overdue).length, all_overdue: isDir(me) ? l.filter(t => t.overdue).length : 0 };
    c.badge = isDir(me) ? c.all_overdue + mine.filter(t => !t.seen_at && !t.overdue).length : c.mine_new + c.mine_overdue;
    return c;
  }
  const tkDueIn = v => { v = String(v || '').trim(); if (!v) return ''; if (/^\d{4}-\d{2}-\d{2}$/.test(v)) return v + ' ' + settings.work_end; if (!/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/.test(v)) fail(400, 'Неверный срок'); return v; };
  route('GET', '/api/tasks', q => {
    cSeed();
    const box = q.get('box') || 'mine', sid = +q.get('student') || 0;
    if ((box === 'all' || box === 'overdue') && !isDir(me)) fail(403, 'Это доступно только директору');
    let l = C.tasks.filter(tkVisible).map(tkOut);
    if (sid) l = l.filter(t => t.student_id === sid);
    else if (box === 'mine') l = l.filter(t => t.mine);
    else if (box === 'given') l = l.filter(t => t.author_id === me.id && t.assignee_id !== me.id);
    else if (box === 'overdue') l = l.filter(t => t.overdue);
    l.sort((a, b) => (b.open - a.open) || (a.due || '9').localeCompare(b.due || '9'));
    return sid ? { rows: l } : { box, rows: l, counts: tkCounts(), statuses: TK_ST, importances: TK_IMP, users: cUsers() };
  });
  route('POST', '/api/tasks', (q, b) => {
    cSeed();
    const title = String(b.title || '').trim(); if (!title) fail(400, 'Напиши, что нужно сделать');
    const a = user(+b.assignee_id); if (!a || !a.active || a.role === 'pending') fail(400, 'Выбери, кому поручить');
    if (!TK_IMP[b.importance || 'normal']) fail(400, 'Неверная важность');
    const t = { id: id(), title: title.slice(0, 300), body: String(b.body || '').slice(0, 5000), importance: b.importance || 'normal', status: 'todo', author_id: me.id, assignee_id: a.id, student_id: +b.student_id || null,
      due: tkDueIn(b.due), seen_at: a.id === me.id ? nowS() : '', started_at: '', done_at: '', result: '', cancelled_at: '', created_at: nowS(), updated_at: nowS() };
    C.tasks.push(t); tkLog(t, 'Поставил задачу для ' + label(a.id));
    if (t.student_id) hist(t.student_id, me.id, `Поставил задачу «${t.title}» для ${label(a.id)}`);
    return { id: t.id };
  });
  route('POST', '/api/tasks/seen', () => { cSeed(); C.tasks.forEach(t => { if (t.assignee_id === me.id && !t.seen_at && (t.importance === 'low' || t.importance === 'normal')) t.seen_at = nowS(); }); return { ok: true }; });
  route('GET', '/api/tasks/{id}', (q, b, p) => { const t = tkFor(+p.id); return { ...tkOut(t), log: C.log.filter(l => l.task_id === t.id).map(l => ({ at: l.at, who: label(l.user_id), text: l.text })) }; });
  route('PATCH', '/api/tasks/{id}', (q, b, p) => {
    const t = tkFor(+p.id), o = tkOut(t);
    if (!o.manage || !o.open) fail(403, 'Менять задачу может тот, кто её поставил, или директор');
    if (b.title !== undefined) { const v = String(b.title).trim(); if (!v) fail(400, 'Напиши, что нужно сделать'); t.title = v.slice(0, 300); }
    if (b.body !== undefined) t.body = String(b.body).slice(0, 5000);
    if (b.importance && TK_IMP[b.importance]) t.importance = b.importance;
    if (b.due !== undefined) t.due = tkDueIn(b.due);
    if (b.student_id !== undefined) t.student_id = +b.student_id || null;
    if (b.assignee_id && +b.assignee_id !== t.assignee_id) { t.assignee_id = +b.assignee_id; t.status = 'todo'; t.seen_at = ''; t.started_at = ''; }
    tkLog(t, 'Изменил задачу'); return { ok: true };
  });
  route('POST', '/api/tasks/{id}/{act}', (q, b, p) => {
    const t = tkFor(+p.id), o = tkOut(t);
    if (p.act === 'status' || p.act === 'ack') {
      if (!o.mine) fail(403, 'Статус меняет исполнитель');
      if (p.act === 'ack') { t.seen_at = t.seen_at || nowS(); tkLog(t, 'Подтвердил получение'); return { ok: true }; }
      const ok = { todo: ['accepted', 'in_progress', 'done'], accepted: ['in_progress', 'done'], in_progress: ['done'] }[t.status] || [];
      if (!ok.includes(b.status)) fail(400, 'Так статус поменять нельзя');
      t.status = b.status; t.seen_at = t.seen_at || nowS();
      if (b.status === 'in_progress') t.started_at = nowS();
      if (b.status === 'done') { t.done_at = nowS(); t.result = String(b.result || '').slice(0, 3000); if (t.student_id) hist(t.student_id, me.id, `Выполнена задача «${t.title}»${t.result ? ': ' + t.result : ''}`); }
      tkLog(t, TK_ST[b.status] + (t.result && b.status === 'done' ? ': ' + t.result : '')); return { ok: true, status: t.status };
    }
    if (!o.manage) fail(403, 'Это может тот, кто поставил задачу, или директор');
    if (p.act === 'cancel') { if (!o.open) fail(400, 'Задача уже закрыта'); t.status = 'cancelled'; t.cancelled_at = nowS(); tkLog(t, 'Отменил задачу' + (b.reason ? ': ' + b.reason : '')); return { ok: true }; }
    if (p.act === 'reopen') { if (o.open) fail(400, 'Задача и так открыта'); t.status = 'todo'; t.seen_at = ''; t.done_at = ''; t.cancelled_at = ''; if (b.clear_result) t.result = ''; tkLog(t, 'Вернул в работу' + (b.reason ? ': ' + b.reason : '')); return { ok: true }; }
    fail(404, 'Нет такого действия');
  });
  // лента
  const FEED_REACTS = ['👍', '👎', '❤️', '😂', '😮', '😢', '🔥', '👏'];
  const feOut = p => {
    const s = p.student_id ? D.students.find(x => x.id === p.student_id) : null, lk = C.likes.filter(l => l.post_id === p.id);
    const others = D.users.filter(u => u.active && u.role !== 'pending' && u.id !== p.author_id), acked = C.acks.filter(a => a.post_id === p.id).map(a => a.user_id);
    const rp = p.repost_of ? C.posts.find(x => x.id === p.repost_of) : null;
    return { id: p.id, kind: p.kind, author_id: p.author_id, author: p.author_id ? label(p.author_id) : '', body: p.body, important: p.important, pinned: p.pinned, mentions: p.mentions.map(i => ({ id: i, label: label(i) })),
      student_id: p.student_id, student: s ? s.name : '', can_open: !!s, created_at: p.created_at, likes: lk.length, liked: lk.some(l => l.user_id === me.id), liked_by: lk.map(l => label(l.user_id)),
      reactions: FEED_REACTS.map(e => { const l = lk.filter(x => (x.emoji || '❤️') === e); return l.length ? { emoji: e, count: l.length, by: l.map(x => label(x.user_id)) } : null; }).filter(Boolean),
      my_reaction: (lk.find(l => l.user_id === me.id) || {}).emoji || '',
      repost: p.repost_of ? (rp ? { ...feOut(rp), comments: [] } : { body: 'Исходная запись удалена', mentions: [], files: [], comments: [], liked_by: [] }) : undefined,
      comments: C.comments.filter(c => c.post_id === p.id).map(c => ({ id: c.id, parent_id: c.parent_id, author_id: c.author_id, author: label(c.author_id), body: c.body, mentions: c.mentions.map(i => ({ id: i, label: label(i) })), created_at: c.created_at, can_delete: isDir(me) || c.author_id === me.id })),
      files: [], acked: acked.includes(me.id), ...(isDir(me) && p.important ? { ack_yes: others.filter(u => acked.includes(u.id)).map(u => label(u.id)), ack_no: others.filter(u => !acked.includes(u.id)).map(u => label(u.id)) } : {}),
      can_delete: isDir(me) || (p.kind === 'post' && p.author_id === me.id), imported: false, limited: false };
  };
  const feFor = pid => { cSeed(); const p = C.posts.find(x => x.id === pid); if (!p) fail(404, 'Запись не найдена'); return p; };
  route('GET', '/api/feed', q => {
    cSeed();
    const k = q.get('kind') || 'all';
    let l = C.posts.slice().sort((a, b) => b.id - a.id);
    if (k === 'important') l = l.filter(p => p.important); else if (k === 'post' || k === 'event') l = l.filter(p => p.kind === k);
    else if (k === 'mine') l = l.filter(p => p.author_id === me.id || p.mentions.includes(me.id));
    return { pinned: l.filter(p => p.pinned).map(feOut), rows: l.filter(p => !p.pinned).map(feOut), more: false, users: cUsers() };
  });
  route('POST', '/api/feed', (q, b) => {
    cSeed();
    if ((b.files || []).length) fail(400, 'В демо файлы не прикрепляются');
    const body = String(b.body || '').trim(); if (!body && !b.repost_of) fail(400, 'Напиши текст');
    C.posts.push({ id: id(), kind: 'post', author_id: me.id, body: body.slice(0, 5000), important: isDir(me) && !!b.important, pinned: isDir(me) && !!b.pinned, mentions: (b.mentions || []).map(Number), student_id: null, repost_of: +b.repost_of || null, created_at: nowS() });
    return { ok: true };
  });
  route('DELETE', '/api/feed/{id}', (q, b, p) => { const x = feFor(+p.id); if (!feOut(x).can_delete) fail(403, 'Удалить может автор или директор'); C.posts = C.posts.filter(y => y !== x); return { ok: true }; });
  route('POST', '/api/feed/{id}/{act}', (q, b, p) => {
    const x = feFor(+p.id);
    if (p.act === 'like') {
      const e = FEED_REACTS.includes(b.emoji) ? b.emoji : '❤️', i = C.likes.findIndex(l => l.post_id === x.id && l.user_id === me.id);
      if (i >= 0) { const same = (C.likes[i].emoji || '❤️') === e; C.likes.splice(i, 1); if (same) return { ok: true }; }
      C.likes.push({ post_id: x.id, user_id: me.id, emoji: e }); return { ok: true };
    }
    if (p.act === 'comments') { const t = String(b.body || '').trim(); if (!t) fail(400, 'Пустой комментарий'); C.comments.push({ id: id(), post_id: x.id, parent_id: +b.parent_id || null, author_id: me.id, body: t.slice(0, 3000), mentions: (b.mentions || []).map(Number), created_at: nowS() }); return { ok: true }; }
    if (p.act === 'ack') { if (!C.acks.some(a => a.post_id === x.id && a.user_id === me.id)) C.acks.push({ post_id: x.id, user_id: me.id }); return { ok: true }; }
    if (p.act === 'pin') { if (!isDir(me)) fail(403, 'Это доступно только директору'); if (b.pinned !== undefined) x.pinned = !!b.pinned; if (b.important !== undefined) x.important = !!b.important; return { ok: true }; }
    fail(404, 'Нет такого действия');
  });
  route('DELETE', '/api/feed/comments/{id}', (q, b, p) => { const c = C.comments.find(x => x.id === +p.id); if (!c) fail(404, 'Комментарий не найден'); if (!isDir(me) && c.author_id !== me.id) fail(403, 'Удалить может автор или директор'); C.comments = C.comments.filter(x => x !== c); return { ok: true }; });
  // сообщения и общий чат
  const msNm = i => { const u = user(i), l = label(i); return u && u.name && (isDir(me) || l.endsWith(' (' + u.name + ')')) ? u.name : l; }; // как chatNames в messages.go
  const msOut = m => ({ id: m.id, room: m.room, sender_id: m.sender_id, sender: msNm(m.sender_id), recipient_id: m.recipient_id, recipient: m.recipient_id ? msNm(m.recipient_id) : '', body: m.deleted_at ? '' : m.body, important: m.important, read_at: m.read_at, created_at: m.created_at,
    deleted: !!m.deleted_at, deleted_by: m.deleted_by ? label(m.deleted_by) : '', mine: m.sender_id === me.id, can_delete: !m.deleted_at && (isDir(me) || (m.sender_id === me.id && Date.now() - parseTS(m.created_at) < 15 * 60000)), imported: false, files: [] });
  const msLast = m => m ? (m.deleted_at ? 'Сообщение удалено' : m.body.slice(0, 80)) : '';
  const msAllUnread = () => C.msgs.filter(m => m.room === 'all' && m.sender_id !== me.id && m.id > (C.chatRead[me.id] || 0)).length;
  const msDmUnread = () => C.msgs.filter(m => m.room === 'dm' && m.recipient_id === me.id && !m.read_at && !m.deleted_at).length;
  route('GET', '/api/chats', () => {
    cSeed();
    const contacts = D.users.filter(u => u.active && u.role !== 'pending' && u.id !== me.id).map(u => {
      const l = C.msgs.filter(m => m.room === 'dm' && ((m.sender_id === me.id && m.recipient_id === u.id) || (m.sender_id === u.id && m.recipient_id === me.id))), last = l[l.length - 1];
      return { id: u.id, label: label(u.id), ...(msNm(u.id) === u.name ? { name: u.name } : {}), role: u.role, unread: l.filter(m => m.recipient_id === me.id && !m.read_at && !m.deleted_at).length, last_at: last ? last.created_at : '', last_text: msLast(last) };
    });
    const la = C.msgs.filter(m => m.room === 'all').pop();
    const out = { me: me.id, contacts, all: { unread: msAllUnread(), ...(la ? { last_at: la.created_at, last_text: msNm(la.sender_id) + ': ' + msLast(la) } : {}) } };
    if (isDir(me)) {
      const pairs = {};
      C.msgs.filter(m => m.room === 'dm' && m.sender_id !== me.id && m.recipient_id !== me.id).forEach(m => { const [a, b2] = [m.sender_id, m.recipient_id].sort((x, y) => x - y), k = a + '|' + b2; pairs[k] = pairs[k] || { a: String(a), b: String(b2), a_label: msNm(a), b_label: msNm(b2), count: 0, last_at: '' }; pairs[k].count++; pairs[k].last_at = m.created_at; });
      out.pairs = Object.values(pairs);
    }
    return out;
  });
  const msSend = (room, to, b) => {
    if ((b.files || []).length) fail(400, 'В демо файлы не прикрепляются');
    const body = String(b.body || '').trim(); if (!body) fail(400, 'Пустое сообщение');
    C.msgs.push({ id: id(), room, sender_id: me.id, recipient_id: to, body: body.slice(0, 5000), important: isDir(me) && !!b.important, read_at: '', created_at: nowS(), deleted_at: '', deleted_by: null });
    return { ok: true };
  };
  route('GET', '/api/chats/all', () => { cSeed(); const l = C.msgs.filter(m => m.room === 'all'); C.chatRead[me.id] = l.length ? l[l.length - 1].id : 0; return { rows: l.map(msOut), more: false }; });
  route('POST', '/api/chats/all', (q, b) => { cSeed(); return msSend('all', null, b); });
  route('GET', '/api/chats/dm/{id}', (q, b, p) => {
    cSeed(); const peer = +p.id;
    const l = C.msgs.filter(m => m.room === 'dm' && ((m.sender_id === me.id && m.recipient_id === peer) || (m.sender_id === peer && m.recipient_id === me.id)));
    l.forEach(m => { if (m.recipient_id === me.id && !m.read_at) m.read_at = nowS(); });
    return { rows: l.map(msOut), more: false };
  });
  route('POST', '/api/chats/dm/{id}', (q, b, p) => { cSeed(); const u = user(+p.id); if (!u || !u.active || u.id === me.id) fail(400, 'Нельзя написать этому человеку'); return msSend('dm', u.id, b); });
  route('GET', '/api/chats/pair', q => { cSeed(); const a = +q.get('a'), b2 = +q.get('b'); return { rows: C.msgs.filter(m => m.room === 'dm' && ((m.sender_id === a && m.recipient_id === b2) || (m.sender_id === b2 && m.recipient_id === a))).map(msOut), more: false }; }, dir);
  route('DELETE', '/api/messages/{id}', (q, b, p) => {
    cSeed(); const m = C.msgs.find(x => x.id === +p.id);
    if (!m || (m.room === 'dm' && !isDir(me) && m.sender_id !== me.id && m.recipient_id !== me.id)) fail(404, 'Сообщение не найдено');
    if (!msOut(m).can_delete) fail(403, 'Удалить можно своё сообщение в первые 15 минут, директор — любое');
    m.deleted_at = nowS(); m.deleted_by = me.id; m.body = ''; return { ok: true };
  });
  route('GET', '/api/inbox', () => {
    cSeed();
    return { tasks: tkCounts(), msg_unread: msDmUnread() + msAllUnread(), dm_unread: msDmUnread(), chat_unread: msAllUnread(), feed_new: 0, tl: 0, ml: 0, fp: 0, fc: 0, task_events: [], msg_events: [], feed_events: [] };
  });
  route('POST', '/api/attachments', () => fail(400, 'В демо файлы не загружаются'));
  route('POST', '/api/bugreport', () => fail(400, 'В демо отчёт об ошибке не отправляется: в программе он придёт администратору в «Сообщения»'));
  route('GET', '/api/attachments/{id}', () => fail(404, 'В демо файлы не открываются'));
  route('POST', '/api/comms/import', () => fail(400, 'В демо перенос из Бугмашины недоступен'), dir);
  // ---------- зарплата продаж: в демо пустой раздел (настоящие деньги — только на сервере, salespay.go) ----------
  const SP_KINDS = { manager: 'Менеджер продаж', rop: 'Руководитель отдела продаж (РОП)', center: 'ЦЕНТР (30% от оплат)', teacher: 'Учитель языка (бонус вручную)', other: 'Без бонуса с продаж' };
  const SP0 = { salary: 0, sales: 0, manual: 0, deduction: 0, advance: 0, gross: 0, paid: 0, remaining: 0, overpaid: 0, debt: 0 };
  route('GET', '/api/salespay', q => ({ month: q.get('month') || todayS().slice(0, 7), rows: [], totals: SP0, weeks: [], closed: false, closed_at: '', closed_by: '', no_seller: [], orphan_refunds: { count: 0, refunds: 0 },
    auto_from: '2026-02', months: [], kinds: SP_KINDS, item_names: { bonus: 'Бонус', earning: 'Начисление', deduction: 'Удержание', advance: 'Аванс' }, status_names: { draft: 'Черновик', pending: 'Ожидает', paid: 'Проведён' }, today: todayS() }), dir);
  route('GET', '/api/salespay/report', () => ({ months: [], staff: [] }), dir);
  route('GET', '/api/salespay/journal', () => [], dir);
  route('GET', '/api/salespay/staff', () => ({ staff: [], depts: [], users: [], kinds: SP_KINDS, settings: { sp_auto_from: '2026-02', sp_sell_create: '1', sp_sell_pay: '1', sp_sell_salary: '1' } }), dir);
  ['/api/salespay/staff', '/api/salespay/depts', '/api/salespay/settings', '/api/salespay/items', '/api/salespay/import'].forEach(p => route('POST', p, () => fail(400, 'В демо зарплата продаж не сохраняется'), dir));
  route('GET', '/api/my/sales', () => fail(403, 'Раздел для менеджеров продаж'));
  route('GET', '/api/contracts/templates', () => ({ templates: [], requisites: [], req_missing: [], req_missing_kk: [] }), dir);
  route('GET', '/api/contracts', () => [], dir);
  route('POST', '/api/contracts/preview', () => fail(400, 'В демо договоры не составляются'), dir);

  // ---------- библиотека документов (как doclib.go, только просмотр) ----------
  const DL_META = () => ({ statuses: [['', 'Загружен'], ['review', 'На проверке'], ['accepted', 'Принят'], ['needs_fix', 'Нужно исправить'], ['rejected', 'Отклонён']].map(([key, title]) => ({ key, title })),
    groups: [['adm', 'Поступление'], ['visa', 'Приглашение и виза'], ['travel', 'Билеты'], ['money', 'Финансы'], ['other', 'Прочее']].map(([key, title]) => ({ key, title })),
    slots: META.slots.map(s => ({ key: s.key, title: s.title })), packs: [{ key: 'china', title: 'Китай' }, { key: 'turkey', title: 'Турция' }] });
  const dlGroup = k => { const sl = META.slots.find(x => x.key === k); return !sl ? 'other' : sl.stage === 0 ? 'adm' : sl.stage === 3 ? 'travel' : 'visa'; };
  const dlDocs = () => {
    const lb = labels();
    return D.docs.map(d => { const s = D.students.find(x => x.id === d.student_id); return { d, s }; }).filter(({ s }) => s && canSee(me, s)).map(({ d, s }) => {
      const sl = META.slots.find(x => x.key === d.slot);
      // актуальная — последняя версия своей заявки; приглашение и JW202 студента — выбранной заявки (как libCols)
      const cur = stDoc(d) && !D.docs.some(x => x.student_id === d.student_id && x.slot === d.slot && (x.app || 0) === (d.app || 0) && x.version > d.version);
      return { id: d.id, student_id: s.id, student: s.name, archived: s.archived, slot: d.slot, slot_title: sl ? sl.title : d.slot, group: dlGroup(d.slot), version: d.version, current: cur,
        name: d.name, title: '', size: d.size, mime: mimeOf(d.name), by: lb[d.by], at: d.at, status: '', status_note: '', checked: '', checked_at: '', issued: '', expires: '', until: '', exp: '', dup: false };
    }).sort((a, b) => a.at < b.at ? 1 : -1);
  };
  route('GET', '/api/doclib', q => {
    let L = dlDocs();
    const all = L.filter(x => x.current);
    if (q.get('all') !== '1') L = L.filter(x => x.current);
    ['slot', 'group'].forEach(k => { if (q.get(k)) L = L.filter(x => x[k] === q.get(k)); });
    if (q.get('owner') && q.get('owner') !== 'none') L = L.filter(x => x.student_id === +q.get('owner'));
    if (q.get('owner') === 'none' || ['needs_fix', 'rejected', 'accepted', 'review'].includes(q.get('status')) || q.get('exp') || q.get('dup')) L = [];
    const qq = (q.get('q') || '').trim().toLowerCase();
    if (qq) L = L.filter(x => (x.student + ' ' + x.name + ' ' + x.slot_title).toLowerCase().includes(qq));
    const off = +q.get('offset') || 0;
    return { rows: L.slice(off, off + 100), total: L.length, offset: off, meta: DL_META(), understood: { q: qq },
      counts: { total: all.length, check: all.length, needs_fix: 0, rejected: 0, expired: 0, soon: 0, none: 0, dup: 0 } };
  });
  route('GET', '/api/doclib/packs', () => {
    const docs = dlDocs().filter(x => x.current);
    const rows = D.students.filter(s => !s.archived && canSee(me, s)).map(s => {
      const need = [...requiredSlots(s, 0), 'adm', 'jw'], have = need.filter(k => docs.some(d => d.student_id === s.id && d.slot === k));
      return { id: s.id, name: s.name, stage: META.stages[s.stage], owner: label(s.owner_id), archived: false, pack: 'china', need: need.length, have: have.length, accepted: 0, fix: 0, expired: 0, soon: 0,
        missing: need.filter(k => !have.includes(k)).map(k => META.slots.find(x => x.key === k).title), ready: false };
    });
    return { rows, meta: DL_META(), counts: { all: rows.length, incomplete: rows.filter(r => r.have < r.need).length, fix: 0, expired: 0, soon: 0, ready: 0 } };
  });
  route('GET', '/api/doclib/log', q => {
    const doc = +q.get('doc') || 0;
    const rows = dlDocs().filter(x => !doc || x.id === doc).map(x => ({ at: x.at, who: x.by, action: 'загрузил', detail: 'версия ' + x.version, doc_id: x.id, doc: x.slot_title + ' · ' + x.name, student_id: x.student_id, student: x.student }));
    const off = +q.get('offset') || 0;
    return { rows: rows.slice(off, off + 200), total: rows.length, offset: off };
  });
  route('GET', '/api/doclib/{id}', (q, b, p) => {
    const d = dlDocs().find(x => x.id === +p.id); if (!d) fail(404, 'Документ не найден');
    return { doc: d, versions: dlDocs().filter(x => x.student_id === d.student_id && x.slot === d.slot).sort((a, b) => b.version - a.version), meta: DL_META(), can_status: false, can_dates: false, can_move: false, self: false };
  });
  ['status', 'dates', 'note', 'move'].forEach(a => route('POST', '/api/doclib/{id}/' + a, () => fail(400, 'В демо статусы, сроки и комментарии к документам не сохраняются')));
  route('POST', '/api/doclib/import', () => fail(400, 'В демо перенос из Бугмашины недоступен'), dir);

  // ---------- журнал действий: просмотр (как hAudit) ----------
  route('GET', '/api/audit', q => {
    let L = D.audit.slice();
    const uid = parseInt(q.get('user'), 10); if (!isNaN(uid)) L = L.filter(a => a.user_id === uid);
    const sname = a => { const s = a.student_id ? D.students.find(x => x.id === a.student_id) : null; return s ? s.name : ''; };
    const qq = (q.get('q') || '').trim().toLowerCase();
    if (qq) L = L.filter(a => sname(a).toLowerCase().includes(qq) || a.detail.toLowerCase().includes(qq) || a.action.toLowerCase().includes(qq));
    if (parseDay(q.get('from'))) L = L.filter(a => a.at >= q.get('from'));
    if (parseDay(q.get('to'))) L = L.filter(a => a.at < dstr(addDays(parseDay(q.get('to')), 1)));
    const k = q.get('kind');
    if (k === 'view') L = L.filter(a => isView(a.action));
    if (k === 'change') L = L.filter(a => !isView(a.action) && !/^(Вход|Выход)/.test(a.action) && !['Отметил приход', 'Отметил уход', 'Отошёл', 'Вернулся'].includes(a.action));
    if (k === 'delete') L = L.filter(a => a.action.startsWith('Удалил'));
    if (k === 'fail') L = L.filter(a => !a.ok);
    L.sort((a, b) => a.at < b.at ? 1 : a.at > b.at ? -1 : b.id - a.id);
    const off = Math.max(0, parseInt(q.get('offset'), 10) || 0), lb = labels();
    const rows = L.slice(off, off + 200).map(a => ({ id: a.id, at: a.at, who: auditWho(a.user_id, lb), ip: a.ip, action: a.action, student: a.student_id ? (sname(a) || 'удалён') : '', student_id: a.student_id, detail: a.detail, ok: a.ok }));
    return { rows, total: L.length, offset: off };
  }, dir);

  route('POST', '/api/me/weblog', () => ({ ok: true })); // в демо встроенного браузера нет, запись не вызывается
  route('GET', '/api/weblog', q => {
    if (!D.weblog) {
      const emp = D.users.filter(u => !u.deleted && u.role !== 'director' && u.role !== 'admin').slice(0, 2);
      const t = todayS(), y = dstr(addDays(parseDay(t), -1)); const S0 = []; let id = 1;
      emp.forEach((u, i) => {
        S0.push({ id: id++, at: t + ' 10:1' + i, user_id: u.id, host: 'web.whatsapp.com', title: 'WhatsApp', blocked: 0 });
        S0.push({ id: id++, at: t + ' 12:2' + i, user_id: u.id, host: 'youtube.com', title: 'YouTube', blocked: 0 });
        S0.push({ id: id++, at: y + ' 16:0' + i, user_id: u.id, host: 'vk.com', title: '', blocked: 1 });
      });
      D.weblog = S0;
    }
    let L = D.weblog.slice();
    const uid = parseInt(q.get('user'), 10); if (!isNaN(uid)) L = L.filter(a => a.user_id === uid);
    const qq = (q.get('q') || '').trim().toLowerCase();
    if (qq) L = L.filter(a => a.host.toLowerCase().includes(qq) || (a.title || '').toLowerCase().includes(qq));
    if (parseDay(q.get('from'))) L = L.filter(a => a.at >= q.get('from'));
    if (parseDay(q.get('to'))) L = L.filter(a => a.at < dstr(addDays(parseDay(q.get('to')), 1)));
    const k = q.get('kind');
    if (k === 'open') L = L.filter(a => !a.blocked);
    if (k === 'blocked') L = L.filter(a => a.blocked);
    L.sort((a, b) => a.at < b.at ? 1 : a.at > b.at ? -1 : b.id - a.id);
    const off = Math.max(0, parseInt(q.get('offset'), 10) || 0), lb = labels();
    const rows = L.slice(off, off + 200).map(a => ({ id: a.id, at: a.at, who: auditWho(a.user_id, lb), host: a.host, title: a.title, blocked: !!a.blocked }));
    return { rows, total: L.length, offset: off };
  }, dir);

  let lastMatch = null;
  function handle(method, url, body) {
    // без new URL: в предпросмотре файла и в песочнице адрес страницы бывает "about:srcdoc" или "null"
    const qi = url.indexOf('?'), pathname = qi < 0 ? url : url.slice(0, qi), params = new URLSearchParams(qi < 0 ? '' : url.slice(qi + 1));
    lastMatch = null;
    for (const r of R) {
      if (r.method !== method) continue;
      const m = pathname.match(r.re); if (!m) continue;
      if (!r.pub && !me) fail(401, 'Нужно войти заново');
      if (r.dir && !isDir(me)) fail(403, 'Это доступно только директору');
      lastMatch = { key: r.key, method, params: m.groups || {} };
      return r.fn(params, body || {}, m.groups || {});
    }
    fail(404, 'Нет такого адреса');
  }

  const realFetch = window.fetch.bind(window);
  window.fetch = async (url, opt = {}) => {
    const path = typeof url === 'string' ? url : url.url;
    if (!path.startsWith('/api/')) return realFetch(url, opt);
    let status = 200, data;
    const started = nowS();
    if ((opt.method || 'GET') === 'POST' && path === '/api/import/preview') {
      try { if (!me || !isDir(me)) fail(403, 'Это доступно только директору'); data = await importPreview(opt.body.get('file')); writeAudit(me.id, 'Загрузил Excel для импорта', null, data.file, true); }
      catch (e) { status = e.code || 400; data = { error: e.message }; }
      return new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
    }
    lastMatch = null;
    try { data = handle(opt.method || 'GET', path, opt.body ? JSON.parse(opt.body) : undefined); checkOverdue(); }
    catch (e) { if (!(e instanceof HttpErr)) { console.error(e); e = new HttpErr(500, 'Ошибка демо: ' + e.message); } status = e.code; data = { error: e.message }; }
    try { auditAfter(lastMatch, status, started); } catch (e) { console.error(e); }
    await new Promise(r => setTimeout(r, 60));
    return new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
  };

  // загрузка файла (в демо файл хранится в памяти браузера)
  window.__demoUpload = (sid, slot, file, onProgress, app) => new Promise((res, rej) => {
    try {
      const s = studentFor(me, sid), sl = META.slots.find(x => x.key === slot);
      if (!sl) fail(400, 'Неизвестный документ');
      const ok = isDir(me) || (!s.archived && ((sl.stage === 0 && me.role === 'docs' && (s.owner_id === me.id || s.collector_id === me.id)) || (s.owner_id === me.id && myStage(me) === sl.stage)));
      if (!ok) fail(403, 'Этот документ загружает другой сотрудник');
      if (!file.size) fail(400, 'Файл пустой');
      // приглашение и JW202 — к заявке в вуз (как hUpload)
      let ap = null;
      if (slot !== 'adm' && slot !== 'jw') app = 0;
      else if (app) { ap = D.apps.find(a => a.id === +app && a.student_id === s.id); if (!ap) fail(400, 'Заявка в вуз не найдена'); }
      else if (D.apps.some(a => a.student_id === s.id)) fail(400, 'Приглашение и JW202 загружаются к заявке: открой «Заявки в вузы» и загрузи в нужном вузе');
      let p = 0; const t = setInterval(() => { p += 34; onProgress && onProgress(Math.min(100, p)); if (p >= 100) {
        clearInterval(t);
        const ver = D.docs.filter(d => d.student_id === s.id && d.slot === slot && (d.app || 0) === (+app || 0)).length + 1, did = id();
        D.docs.push({ id: did, student_id: s.id, slot, version: ver, name: file.name, size: file.size, by: me.id, at: nowS(), app: +app || 0 });
        D.blobs[did] = file; s.updated_at = nowS();
        if (ap) Object.assign(ap, { updated_by: me.id, updated_at: nowS() });
        const what = (ver > 1 ? 'Новая версия ' + ver : 'Загружен') + ': ' + sl.title + (ap ? ` — «${ap.univ}»` : '') + ' (' + file.name + ')';
        hist(s.id, me.id, what); writeAudit(me.id, 'Загрузил документ', s.id, what, true);
        res({ ok: true, id: did });
      } }, 120);
    } catch (e) { rej(e); }
  });
  // ссылки на документы: открываем загруженный в демо файл, у выдуманных показываем подсказку
  document.addEventListener('click', e => {
    if (e.target.closest('a[href="/api/import/template"]')) { e.preventDefault(); window.__demoToast && window.__demoToast('В демо шаблон не скачивается. В настоящей программе скачается файл Excel с нужными столбцами.'); return; }
    const a = e.target.closest('a[href^="/api/docs/"]'); if (!a) return;
    e.preventDefault();
    const did = +a.getAttribute('href').split('/').pop().split('?')[0], doc = D.docs.find(d => d.id === did);
    if (doc && me) { const sl = META.slots.find(x => x.key === doc.slot); writeAudit(me.id, 'Открыл документ', doc.student_id, sl ? sl.title + ' (' + doc.name + ')' : '', true); }
    const blob = D.blobs[did];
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
    const FORGOT = [3, 10, 16]; // по этим студентам давно ничего не делали: «забытые клиенты»
    plan.forEach(([st, sub, d, left], i) => {
      const s = { id: id(), name: `${first[i]} ${last[i]}`, phone: `+7 70${i % 8} ${100 + i * 7} ${10 + i} ${20 + i}`, mother_name: 'Гульнара', mother_phone: `+7 701 555 ${10 + i} ${30 + i}`, father_name: 'Ерлан', father_phone: `+7 702 444 ${10 + i} ${40 + i}`, university: unis[i % unis.length], wish: i % 3 ? '' : 'общежитие на 2 человека', manager: ['Мадина', 'Сауле', 'Ержан'][i % 3], kandas: i === 2 || i === 9, minor: i === 4, stage: st, sub, owner_id: owners[st], collector_id: B, stage_since: ago(d, 11), deadline: left == null ? '' : dstr(addDays(T, left)), checks: {}, inv_univ: '', inv_no: '', inv_reg: '', inv_pay: '', inv_arr: '', flight: '', group_id: null, graduated: null, archived: false, created_at: ago(d + st * 12), updated_at: FORGOT.includes(i) ? ago(d, 11) : ago(Math.min(d, 1 + i % 2), 12), price: [1500000, 1800000, 2200000, 1650000][i % 4], dir_note: i === 1 ? 'Оплата в 2 части, вторая до вылета' : i === 7 ? 'Родители просили звонить только маме' : '' };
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
    // вузы-партнёры: карточка — программа обучения (выдуманные цены и сроки)
    [['Бакалавриат: международная торговля', 'Пекинский ун-т', 'Пекин', dstr(addDays(T, 60)), '3 500 000', 'Менеджер по закупкам\nЛогист', '4 года, английский язык. Общежитие на территории.'],
      ['Магистратура: архитектура', 'Уханьский ун-т', 'Ухань', dstr(addDays(T, 35)), '3 900 000', 'Архитектор\nГрадостроитель', '2 года, английский язык. Нужен диплом бакалавра.'],
      ['Бакалавриат: робототехника', 'Харбинский политех', 'Харбин', '', '3 200 000', 'Инженер\nПрограммист', 'Гранты для отличников.']]
      .forEach(r => { const p = { id: id(), created_at: ago(15) }; PFIELDS.forEach((k, j) => p[k] = r[j]); D.partners.push(p); });
    // заявки в вузы: у каждого, кого уже подавали, — заявка из прежних данных (как appsMigrate), у части — ещё и запасной вуз
    D.students.forEach((s, i) => {
      if (s.stage < 1) return;
      const docs = D.docs.filter(d => d.student_id === s.id && (d.slot === 'adm' || d.slot === 'jw'));
      const invited = docs.length > 0 || !!s.inv_no || s.stage > 1 || s.sub >= 3;
      const name = s.inv_univ || s.university.split(',')[0], pr = partnerByName(name);
      const a = { id: id(), student_id: s.id, partner_id: pr ? pr.id : 0, univ: name, program: s.university.includes(',') ? s.university.split(',')[1].trim() : '', sent_at: s.sub >= 2 || s.stage > 1 ? dstr(addDays(T, -10 - i)) : '',
        deadline: pr ? pr.deadline : '', status: invited ? 'invited' : s.sub === 2 ? 'sent' : 'prep', inv_no: s.inv_no, inv_reg: s.inv_reg, inv_pay: s.inv_pay, inv_arr: s.inv_arr,
        chosen: invited, created_by: A, created_at: s.stage_since, updated_by: A, updated_at: s.stage_since };
      D.apps.push(a); docs.forEach(d => { d.app = a.id; });
      // запасной вуз у тех, кто сейчас на подаче
      if (s.stage === 1 && s.sub >= 1 && i % 2 === 0) D.apps.push({ id: id(), student_id: s.id, partner_id: 0, univ: 'Шаньдунский ун-т', program: 'языковые курсы', sent_at: s.sub >= 2 ? dstr(addDays(T, -8)) : '', deadline: dstr(addDays(T, s.sub >= 2 ? -3 : 20)),
        status: s.sub >= 2 ? 'wait' : 'prep', inv_no: '', inv_reg: '', inv_pay: '', inv_arr: '', chosen: false, created_by: A, created_at: s.stage_since, updated_by: A, updated_at: s.stage_since });
    });
    // журнал действий за последние дни
    const from = ago(14, 0), plus = (s, min) => tstr(new Date(parseTS(s).getTime() + min * 6e4));
    D.workdays.forEach(w => {
      writeAudit(w.user_id, 'Вход в программу', null, '', true, plus(w.came, 1));
      D.students.filter(s => s.owner_id === w.user_id && !s.archived).slice(0, 3).forEach((s, k) => writeAudit(w.user_id, 'Открыл карточку студента', s.id, '', true, plus(w.came, 20 + k * 95)));
      if (w.left_at) writeAudit(w.user_id, 'Выход из программы', null, '', true, w.left_at);
    });
    D.history.filter(h => h.created_at >= from).forEach(h => {
      const a = h.action.startsWith('Готово:') ? 'Нажал «Готово» (передал дальше)' : h.action.startsWith('Добавлен в программу') ? 'Добавил студента' : null;
      if (a) writeAudit(h.user_id, a, h.student_id, h.action, true, h.created_at);
    });
    D.docs.filter(d => d.at >= from).forEach(d => { const sl = META.slots.find(x => x.key === d.slot); writeAudit(d.by, 'Загрузил документ', d.student_id, (d.version > 1 ? 'Новая версия ' + d.version : 'Загружен') + ': ' + sl.title + ' (' + d.name + ')', true, d.at); });
    D.comments.forEach(c => writeAudit(c.user_id, 'Написал комментарий', c.student_id, '', true, c.at));
    writeAudit(V, 'Открыл документ', S(15).id, 'Форма JW202 (JW202.pdf)', true, ago(0, 11, 12));
    writeAudit(V, 'Запросил возврат студента', S(15).id, 'Запрошен возврат → Подача в вузы: В JW202 опечатка в дате рождения, нужен исправленный бланк', true, ago(0, 11, 20));
    writeAudit(dirId, 'Вход в программу', null, '', true, ago(1, 10, 32));
    writeAudit(dirId, 'Смотрел зарплаты и премии', null, '', true, ago(1, 10, 40));
    writeAudit(dirId, 'Изменил учётку сотрудника', null, 'Нурсултан', true, ago(3, 15, 5));
    writeAudit(0, 'Неудачный вход', null, 'логин: admin', false, ago(2, 21, 47));
    writeAudit(V, 'Неудачный вход', null, 'неверный пароль', false, ago(4, 10, 14));
    D.audit = D.audit.filter(a => a.at <= nowS());
    checkOverdue();
    void dirId;
  }
  seed();
})();
