'use strict';
// «Продажи» → «Договоры» → «Реестр договоров»: все номера по порядку с №1. Новый договор попадает сюда сам,
// как только у сделки есть номер. «Не найден» — номер, для которого в программе нет сделки.

const REG_FILE = { student: 'в документах студента', client: 'прикрепил продажник', made: 'составлен в программе' };
const REG_WHERE = { archive: '4+6 и 6+6', refunds: 'Возвраты' };
const REG_SHOW = [['', 'Все'], ['gaps', 'Не найдены'], ['nofile', 'Без файла договора'], ['dups', 'Номер повторяется']];

async function salesRegister(head, bindHead) {
  const F = salesF(), d = await api('GET', '/api/deals/register');
  const show = F.reg || '';
  const nums = { gaps: d.gaps, nofile: d.no_file, dups: d.dups };
  const rows = d.rows.filter(r => !show
    || show === 'gaps' && !r.deals
    || show === 'dups' && r.deals && r.deals.length > 1
    || show === 'nofile' && r.deals && r.deals.some(x => !x.file));
  const tile = (cls, name, v, sub = '') => `<div class="tile ${cls}"><span class="sub">${name}</span><b>${v}</b>${sub ? `<span class="sub">${sub}</span>` : ''}</div>`;
  const loose = r => (r.loose || []).map(f => `<br><a href="#" data-loose="${esc(r.no)}" title="Открыть в «Документах»">${ic('file')} похоже, его файл лежит без студента: ${esc(f)}</a>`).join('');
  const no = r => `№${esc(r.no)}${r.to ? '–' + esc(r.to) : ''}`;
  const html = rows.map(r => {
    if (!r.deals) {
      const many = r.to ? +r.to - +r.no + 1 : 1;
      return `<tr style="background:var(--warnb)"><td style="white-space:nowrap"><b>${no(r)}</b></td><td colspan="7"><span class="tag warn">не найден</span>
        <span class="sub">${many > 1 ? `${many} номеров подряд: ` : ''}сделки с таким номером в программе нет</span>${loose(r)}</td></tr>`;
    }
    return r.deals.map((x, i) => `<tr data-deal="${x.id}" class="${r.deals.length > 1 ? 'badrow' : ''}" style="cursor:pointer">
      <td style="white-space:nowrap">${i ? '' : `<b>${no(r)}</b>`}${r.deals.length > 1 && !i ? '<br><span class="tag bad">номер повторяется</span>' : ''}</td>
      <td>${fd(x.date) || '—'}</td><td><b>${esc(x.client || '—')}</b></td><td>${esc(x.manager || '—')}</td><td>${esc(x.program || '—')}</td>
      <td class="n">${money(x.amount)}</td>
      <td>${x.file ? `<span class="tag ok">есть</span> <span class="sub">${REG_FILE[x.file] || ''}</span>` : `<span class="tag warn">нет файла</span>${i ? '' : loose(r)}`}</td>
      <td>${REG_WHERE[x.where] ? `<span class="sub">${REG_WHERE[x.where]}</span>` : ''}</td></tr>`).join('');
  }).join('');
  $('#main').innerHTML = head + `<p class="sub">Все договоры по номерам, начиная с №1. Новый договор попадает сюда сам, как только у сделки есть номер.
      «Не найден» — номер, для которого в программе нет сделки: найди договор и внеси сделку с этим номером (или поставь номер нужной сделке).</p>
    <div class="tiles">${tile('', 'Номеров в реестре', d.numbers, d.max ? `последний №${d.max}` : '')}${tile(d.gaps ? 'warn' : 'ok', 'Не найдены', d.gaps, 'номера без сделки')}
      ${tile(d.no_file ? 'warn' : 'ok', 'Без файла договора', d.no_file, 'сделка есть, файла нет')}${tile(d.dups ? 'bad' : 'ok', 'Номер повторяется', d.dups)}
      ${d.no_number ? tile('', 'Сделок без номера', d.no_number, 'в реестр не попали') : ''}</div>
    <div class="row" style="margin:4px 0 10px;gap:6px">${REG_SHOW.map(([k, t]) => `<button class="btn sm ${show === k ? 'p' : ''}" data-reg="${k}">${t}${k && nums[k] ? ` (${nums[k]})` : ''}</button>`).join('')}</div>
    <div class="tablewrap"><table><tr><th>№</th><th>Дата</th><th>Клиент</th><th>Менеджер</th><th>Программа</th><th class="n">Сумма</th><th>Файл договора</th><th>Где</th></tr>
    ${html || `<tr><td colspan="8" class="sub">${d.rows.length ? 'По этому фильтру ничего нет.' : 'Пока нет ни одной сделки с номером договора.'}</td></tr>`}</table></div>`;
  bindHead();
  const again = () => (VIEWS[S.view] || viewSales)(); // реестр открыт в «Продажи → Договоры»
  $$('[data-reg]').forEach(b => b.onclick = () => { F.reg = b.dataset.reg; again(); });
  $$('[data-deal]').forEach(r => r.onclick = e => { if (e.target.closest('a,button')) return; dealDialog(+r.dataset.deal, again); });
  $$('[data-loose]').forEach(a => a.onclick = e => {
    e.preventDefault();
    Object.assign(dlState(), { tab: 'docs', owner: 'none', q: a.dataset.loose, slot: '', group: '', status: '', exp: '', all: '', dup: '', offset: 0 });
    S.view = 'doclib'; render();
  });
}
