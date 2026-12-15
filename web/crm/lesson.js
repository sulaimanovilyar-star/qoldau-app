// Урок «Как пользоваться CRM» прямо в программе и подсказки «Что здесь» в каждом разделе.
// Урок — картинки с подсветкой нужного места, крупный простой текст и голос (web/crm/lesson/).
// «Смотреть со звуком» — идёт сам, как видео; «Назад» и «Далее» — в своём темпе.
// Отдельный файл: crm.js не меняется. Язык — как у CRM (crm-lang): ru или kk. Голос — на русском.
(() => {
  const kk = () => (localStorage.getItem('crm-lang') || 'ru') === 'kk';
  const tr = (ru, kz) => (kk() ? kz : ru);

  const STEPS = [
    { img: '', snd: 'a00', t: ['CRM в Qoldau', 'Qoldau-дағы CRM'],
      x: ['Урок для менеджеров продаж: заявки, сделки, задачи. Нажмите «Смотреть со звуком» или листайте кнопкой «Далее».',
        'Сату менеджерлеріне арналған сабақ: өтінімдер, мәмілелер, тапсырмалар. «Дауыспен қарау» батырмасын басыңыз немесе «Әрі қарай» арқылы парақтаңыз.'] },
    { img: 's01', snd: 'a01', t: ['Где найти CRM', 'CRM қайда'],
      x: ['CRM — место, где вы ведёте каждого клиента: от первой заявки до договора и оплаты. Она открывается в меню слева: пункт «CRM».',
        'CRM — әр клиентті алғашқы өтінімнен келісімшарт пен төлемге дейін жүргізетін орын. Ол сол жақтағы мәзірде: «CRM» тармағы.'] },
    { img: 's02', snd: 'a02', t: ['Рабочий стол', 'Жұмыс үстелі'],
      x: ['Начинайте день с рабочего стола: задачи на сегодня, просроченные дела и сделки, которые давно стоят на месте.',
        'Күнді жұмыс үстелінен бастаңыз: бүгінгі тапсырмалар, мерзімі өткен істер және көптен бері қозғалмаған мәмілелер.'] },
    { img: 's03a', snd: 'a03', t: ['Новая заявка', 'Жаңа өтінім'],
      x: ['Клиент написал или позвонил? Нажмите «+ Заявка», впишите имя, телефон, что нужно клиенту и откуда он пришёл, и нажмите «Создать».',
        'Клиент жазды ма, қоңырау шалды ма? «+ Өтінім» батырмасын басып, атын, телефонын, клиентке не керек екенін және қайдан келгенін жазыңыз да, «Құру» батырмасын басыңыз.'] },
    { img: 's03b', snd: 'a04', t: ['Заявка в воронке', 'Өтінім воронкада'],
      x: ['Программа сама создаст контакт и сделку. Новая сделка появится на первом этапе — «Неразобранное».',
        'Бағдарлама контакт пен мәмілені өзі құрады. Жаңа мәміле бірінші кезеңде — «Талданбаған» бөлімінде пайда болады.'] },
    { img: 's04', snd: 'a05', t: ['Этапы сделок', 'Мәміле кезеңдері'],
      x: ['Во вкладке «Сделки» сделки разложены по этапам. Клиент продвинулся — перетащите карточку на следующий этап или нажмите стрелку на карточке.',
        '«Мәмілелер» қойындысында барлық мәміле кезеңдер бойынша тұр. Клиент алға жылжыса — картаны келесі кезеңге сүйреңіз немесе картадағы бағыттаманы басыңыз.'] },
    { img: 's05a', snd: 'a06', t: ['Карточка сделки', 'Мәміле картасы'],
      x: ['Нажмите на сделку — откроется карточка: сумма, этап, контакт, ответственный и откуда пришёл клиент.',
        'Мәмілені басыңыз — карта ашылады: сомасы, кезеңі, контакт, жауапты адам және клиент қайдан келгені.'] },
    { img: 's05b', snd: 'a07', t: ['Переписка и история', 'Хат алмасу және тарих'],
      x: ['Ниже — кнопка, чтобы написать клиенту в WhatsApp, и вся история: звонки, сообщения, договорённости. Записывайте сюда всё важное.',
        'Төменде — клиентке WhatsApp-та жазу батырмасы және бүкіл тарих: қоңыраулар, хабарламалар, уағдаластықтар. Маңыздының бәрін осында жазыңыз.'] },
    { img: 's06', snd: 'a08', t: ['Договор и оплаты', 'Келісімшарт және төлемдер'],
      x: ['Если с клиентом уже есть договор в «Продажах», он виден прямо в карточке: сколько клиент заплатил и сколько осталось.',
        'Егер клиентпен «Сатулар» бөлімінде келісімшарт бар болса, ол картада көрінеді: клиент қанша төледі және қанша қалды.'] },
    { img: 's07', snd: 'a09', t: ['Задачи', 'Тапсырмалар'],
      x: ['Во вкладке «Задачи» — все ваши дела со сроками. Сделали — поставьте галочку. Просроченные отмечены красным.',
        '«Тапсырмалар» қойындысында — мерзімі бар барлық істеріңіз. Орындадыңыз ба — белгі қойыңыз. Мерзімі өткендері қызылмен белгіленген.'] },
    { img: 's08', snd: 'a10', t: ['Контакты и поиск', 'Контактілер және іздеу'],
      x: ['«Контакты» — база ваших клиентов. Найти человека можно поиском сверху: по имени, телефону или названию сделки.',
        '«Контактілер» — клиенттеріңіздің базасы. Адамды жоғарыдағы іздеу арқылы табуға болады: аты, телефоны немесе мәміле атауы бойынша.'] },
    { img: 's09', snd: 'a11', t: ['Аналитика', 'Аналитика'],
      x: ['«Аналитика» показывает, сколько денег в работе, сколько сделок закрыто и как работает каждый менеджер.',
        '«Аналитика» жұмыстағы ақшаны, жабылған мәмілелерді және әр менеджердің жұмысын көрсетеді.'] },
    { img: 's10', snd: 'a12', t: ['Заявки из соцсетей — для директора', 'Әлеуметтік желілерден өтінімдер — директорға'],
      x: ['Директор подключает заявки из WhatsApp, Instagram, Telegram и с сайта: «Управление» → «Заявки из соцсетей». Тогда новые обращения сами появятся в CRM.',
        'Директор WhatsApp, Instagram, Telegram және сайттан өтінімдерді қоса алады: «Басқару» → «Әлеуметтік желілерден өтінімдер». Сонда жаңа өтініштер CRM-ге өзі түседі.'] },
    { img: 's11', snd: 'a13', t: ['Главное правило', 'Басты ереже'],
      x: ['Каждый клиент — в CRM, у каждой сделки — следующая задача. Тогда ни один клиент не потеряется.',
        'Әр клиент — CRM-де, әр мәмілеге — келесі тапсырма. Сонда бірде-бір клиент жоғалмайды.'] },
  ];

  // «Что здесь» — одна простая строчка для каждого раздела CRM
  const HINTS = {
    desk: ['Здесь всё на сегодня: задачи, просроченные дела и сделки без движения. Начинайте день отсюда.',
      'Мұнда бүгінгінің бәрі: тапсырмалар, мерзімі өткен істер және қозғалыссыз мәмілелер. Күнді осыдан бастаңыз.'],
    deals: ['Каждая карточка — один клиент и его покупка. Клиент продвинулся — перетащите карточку вправо или нажмите стрелку «›».',
      'Әр карта — бір клиент және оның сатып алуы. Клиент алға жылжыса — картаны оңға сүйреңіз немесе «›» бағыттамасын басыңыз.'],
    contacts: ['Здесь все ваши клиенты. Нажмите на человека — увидите телефон, сделки и всю историю.',
      'Мұнда барлық клиенттеріңіз. Адамды басыңыз — телефоны, мәмілелері және бүкіл тарихы көрінеді.'],
    companies: ['Если клиент — организация, здесь её данные и люди, с которыми вы общаетесь.',
      'Егер клиент — ұйым болса, мұнда оның деректері және сіз сөйлесетін адамдар.'],
    tasks: ['Ваши дела со сроками. Сделали — поставьте галочку. Красным — то, что просрочено.',
      'Мерзімі бар істеріңіз. Орындадыңыз ба — белгі қойыңыз. Қызылмен — мерзімі өткендер.'],
    products: ['Услуги и цены. Их можно добавить в сделку, и сумма посчитается сама.',
      'Қызметтер мен бағалар. Оларды мәмілеге қосуға болады, сома өзі есептеледі.'],
    analytics: ['Цифры: сколько денег в работе, сколько продали и как работает каждый менеджер.',
      'Сандар: жұмыстағы ақша, сатылғаны және әр менеджердің жұмысы.'],
    admin: ['Для руководителя: сотрудники, правила, журнал действий и корзина удалённого.',
      'Басшыға: қызметкерлер, ережелер, әрекеттер журналы және жойылғандар себеті.'],
    setup: ['Для директора: воронки, этапы и шаблоны сообщений.',
      'Директорға: воронкалар, кезеңдер және хабарлама үлгілері.'],
  };

  const css = document.createElement('style');
  css.textContent = `
  .lsn-hint{display:flex;align-items:center;gap:10px;flex-wrap:wrap;margin:10px 0 0;padding:9px 14px;border-radius:12px;background:var(--acc2);color:var(--ink);font-size:14px;line-height:1.45}
  .lsn-hint b{color:var(--acct)}
  .lsn-hint .sp{flex:1;min-width:220px}
  .lsn-hint button{padding:5px 12px;font-size:13px}
  .lsn-new{background:var(--warnb)}
  .lsn{position:fixed;inset:0;z-index:2147483000;background:rgba(5,8,15,.72);display:flex;align-items:center;justify-content:center;padding:14px}
  .lsn-box{background:var(--win);color:var(--ink);border-radius:18px;width:min(1100px,100%);height:min(100%,860px);display:flex;flex-direction:column;overflow:hidden;box-shadow:0 18px 60px rgba(0,0,0,.45);padding:14px 22px 16px}
  .lsn-box>*{flex:none}
  .lsn-top{display:flex;align-items:center;gap:12px;margin-bottom:10px}
  .lsn-top .n{color:var(--mut);font-size:14px;flex:1}
  .lsn-box>.lsn-pic{flex:1 1 auto;min-height:140px}
  .lsn-pic{position:relative;border-radius:12px;overflow:hidden;background:#0b1220;display:flex;align-items:center;justify-content:center}
  .lsn-pic img{max-width:100%;max-height:100%;width:auto;height:auto;object-fit:contain;display:block}
  .lsn-cover{color:#fff;text-align:center;padding:20px}
  .lsn-cover img{width:110px;height:110px;object-fit:contain;margin-bottom:14px}
  .lsn-cover h3{font-size:34px;margin:0 0 8px}
  .lsn-t{font-size:24px;margin:12px 0 4px}
  .lsn-x{font-size:19px;line-height:1.5;margin:0}
  .lsn-dots{display:flex;gap:6px;justify-content:center;margin:10px 0 2px;flex-wrap:wrap}
  .lsn-dots i{width:9px;height:9px;border-radius:50%;background:var(--line);cursor:pointer}
  .lsn-dots i.on{background:var(--acc);transform:scale(1.25)}
  .lsn-btns{display:flex;gap:10px;justify-content:center;flex-wrap:wrap;margin-top:8px}
  .lsn-btns button{font-size:16px;padding:10px 18px;min-width:130px}
  .lsn-note{color:var(--mut);font-size:13px;text-align:center;margin-top:8px}
  @media (max-width:700px){.lsn-x{font-size:17px}.lsn-t{font-size:21px}.lsn-btns button{min-width:0;flex:1}}`;
  document.head.appendChild(css);

  // ---------- урок ----------
  let box = null, cur = 0, playing = false, audio = null, advanceT = 0;
  const seen = () => localStorage.getItem('crm-lesson-seen') === '1';
  const markSeen = () => { try { localStorage.setItem('crm-lesson-seen', '1'); } catch (e) { } paintHint(); };

  function stopAudio() {
    clearTimeout(advanceT);
    if (audio) { audio.onended = null; audio.pause(); audio = null; }
  }
  function show(i) {
    stopAudio();
    cur = Math.max(0, Math.min(STEPS.length - 1, i));
    const s = STEPS[cur], L = kk() ? 1 : 0;
    const pic = s.img
      ? `<img src="lesson/${s.img}.jpg" alt="">`
      : `<div class="lsn-cover"><img src="/logo.png" alt=""><h3>${s.t[L]}</h3></div>`;
    box.querySelector('.lsn-pic').innerHTML = pic;
    box.querySelector('.lsn-t').textContent = s.t[L];
    box.querySelector('.lsn-x').textContent = s.x[L];
    box.querySelector('.n').textContent = cur === 0 ? tr('Урок: как пользоваться CRM', 'Сабақ: CRM-мен қалай жұмыс істеу')
      : tr(`Шаг ${cur} из ${STEPS.length - 1}`, `${STEPS.length - 1} қадамның ${cur}-сі`);
    box.querySelectorAll('.lsn-dots i').forEach((d, k) => d.classList.toggle('on', k === cur));
    box.querySelector('[data-l="prev"]').disabled = cur === 0;
    box.querySelector('[data-l="next"]').textContent = cur === STEPS.length - 1 ? tr('Готово ✓', 'Дайын ✓') : tr('Далее →', 'Әрі қарай →');
    if (cur === STEPS.length - 1) markSeen();
    if (playing) playStep();
  }
  function playStep() {
    stopAudio();
    audio = new Audio(`lesson/${STEPS[cur].snd}.webm`);
    audio.onended = () => {
      if (!playing) return;
      if (cur < STEPS.length - 1) advanceT = setTimeout(() => show(cur + 1), 900);
      else setPlay(false);
    };
    audio.play().catch(() => setPlay(false));
  }
  function setPlay(on) {
    playing = on;
    const b = box && box.querySelector('[data-l="play"]');
    if (b) b.textContent = on ? tr('❚❚ Пауза', '❚❚ Үзіліс') : tr('▶ Смотреть со звуком', '▶ Дауыспен қарау');
    if (on) playStep(); else stopAudio();
  }
  function close() {
    setPlay(false);
    if (box) box.remove();
    box = null;
    markSeen();
    removeEventListener('keydown', onKey, true);
  }
  function onKey(e) {
    if (!box) return;
    if (['Escape', 'ArrowLeft', 'ArrowRight', ' '].includes(e.key)) { e.preventDefault(); e.stopPropagation(); }
    if (e.key === 'Escape') close();
    else if (e.key === 'ArrowRight') show(cur + 1);
    else if (e.key === 'ArrowLeft') show(cur - 1);
    else if (e.key === ' ') setPlay(!playing);
  }
  function open(auto) {
    if (box) return;
    box = document.createElement('div');
    box.className = 'lsn';
    box.setAttribute('role', 'dialog');
    box.setAttribute('aria-modal', 'true');
    box.innerHTML = `<div class="lsn-box">
      <div class="lsn-top"><b>🎓</b><span class="n"></span><button type="button" class="ghost" data-l="close">${tr('Закрыть', 'Жабу')}</button></div>
      <div class="lsn-pic"></div><h2 class="lsn-t"></h2><p class="lsn-x"></p>
      <div class="lsn-dots">${STEPS.map((_, k) => `<i data-k="${k}" title="${k}"></i>`).join('')}</div>
      <div class="lsn-btns"><button type="button" data-l="prev">${tr('← Назад', '← Артқа')}</button>
        <button type="button" class="pri" data-l="play"></button><button type="button" class="pri" data-l="next"></button></div>
      ${kk() ? '<p class="lsn-note">Дауыс — орыс тілінде.</p>' : ''}</div>`;
    document.body.appendChild(box);
    box.addEventListener('click', e => {
      if (e.target === box) return close();
      const l = e.target.closest('[data-l]'), d = e.target.closest('[data-k]');
      if (d) return show(+d.dataset.k);
      if (!l) return;
      if (l.dataset.l === 'close') close();
      else if (l.dataset.l === 'prev') show(cur - 1);
      else if (l.dataset.l === 'play') setPlay(!playing);
      else if (l.dataset.l === 'next') { if (cur === STEPS.length - 1) close(); else show(cur + 1); }
    });
    addEventListener('keydown', onKey, true);
    playing = false;
    show(0);
    setPlay(!!auto);
  }
  window.crmLesson = open;

  // ---------- «Что здесь» и «Впервые в CRM?» ----------
  const viewOf = () => { const h = location.hash.slice(1); return /^d-/.test(h) ? 'deals' : (HINTS[h] ? h : 'desk'); };
  function paintHint() {
    document.querySelectorAll('[data-lesson]').forEach(b => { b.textContent = '🎓 ' + tr('Урок', 'Сабақ'); });
    const el = document.getElementById('lsnHint');
    if (!el) return;
    if (!seen()) {
      el.className = 'lsn-hint lsn-new';
      el.hidden = false;
      el.innerHTML = `<span class="sp"><b>${tr('Впервые в CRM?', 'CRM-де алғаш рет пе?')}</b> ${tr('Посмотрите урок — 3 минуты, со звуком. Всё по шагам, с картинками.', 'Сабақты қараңыз — 3 минут, дауыспен. Бәрі қадам бойынша, суреттермен.')}</span>
        <button type="button" class="pri" data-lsn="play">${tr('▶ Смотреть урок', '▶ Сабақты қарау')}</button><button type="button" class="ghost" data-lsn="later">${tr('Не сейчас', 'Қазір емес')}</button>`;
      return;
    }
    if (localStorage.getItem('crm-hints-off') === '1') { el.hidden = true; return; }
    const h = HINTS[viewOf()];
    el.className = 'lsn-hint';
    el.hidden = false;
    el.innerHTML = `<span class="sp"><b>${tr('Что здесь:', 'Мұнда не бар:')}</b> ${kk() ? h[1] : h[0]}</span>
      <button type="button" class="ghost" data-lsn="open">🎓 ${tr('Урок', 'Сабақ')}</button><button type="button" class="ghost" data-lsn="off" title="${tr('Подсказки можно вернуть кнопкой «Урок»', 'Кеңестерді «Сабақ» батырмасымен қайтаруға болады')}">${tr('Скрыть', 'Жасыру')}</button>`;
  }
  document.addEventListener('click', e => {
    const b = e.target.closest('[data-lsn],[data-lesson]');
    if (!b) return;
    const a = b.dataset.lsn || 'open';
    if (a === 'play') open(true);
    else if (a === 'open') { localStorage.removeItem('crm-hints-off'); open(false); }
    else if (a === 'later') markSeen();
    else if (a === 'off') { try { localStorage.setItem('crm-hints-off', '1'); } catch (er) { } paintHint(); }
  });
  addEventListener('hashchange', paintHint);
  addEventListener('storage', e => { if (e.key === 'crm-lang') paintHint(); });
  const lb = document.getElementById('lng');
  if (lb) lb.addEventListener('click', () => setTimeout(paintHint, 50));
  paintHint();
})();
