// Загружается в <head>, до первой отрисовки страницы CRM.

// Оформление как у окна Qoldau (web/app.js applyTheme): «Как в Windows», «День», «Ночь», «Защита глаз».
// CRM открыта внутри окна программы — тема берётся у окна и меняется вместе с ним;
// открыта отдельной вкладкой — из того же выбора сотрудника (qoldau-theme в этом браузере).
(function () {
  const de = document.documentElement, OK = ['day', 'night', 'eye'];
  let host = null;
  try { if (window.parent !== window && parent.document) host = parent.document.documentElement; } catch (e) { }
  if (window.parent !== window) de.classList.add('emb');
  const pick = () => {
    let t = '';
    if (host) t = host.dataset.theme || '';
    else try { t = localStorage.getItem('qoldau-theme') || ''; } catch (e) { }
    return OK.includes(t) ? t : '';
  };
  const apply = () => { const t = pick(); if (t) de.dataset.theme = t; else delete de.dataset.theme; };
  apply();
  if (host) {
    const mo = new MutationObserver(apply);
    mo.observe(host, { attributes: true, attributeFilter: ['data-theme'] });
    addEventListener('pagehide', () => mo.disconnect());
  } else addEventListener('storage', e => { if (e.key === 'qoldau-theme') apply(); });
})();

// Таблицы на телефоне: у каждой ячейки подпись из заголовка столбца (.stack td::before)
new MutationObserver(()=>{for(const c of document.querySelectorAll('.stack td:not([data-l])')){let i=0,p=c;while(p=p.previousElementSibling)i+=p.colSpan;c.dataset.l=c.closest('table').rows[0].cells[i]?.textContent||''}}).observe(document,{childList:true,subtree:true})
