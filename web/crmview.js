// Раздел «CRM» (crm.go, web/crm/): воронки, сделки, контакты, задачи отдела продаж.
// Сама CRM — отдельная страница /crm/, здесь она открывается внутри окна программы.
// Видят директор и администратор (в CRM — администратор), РОП (руководитель) и продажники (менеджер).
// В демо (tools/demo) страницы /crm/ нет: CRM встроена в файл (window.__demoCrmDoc) и открывается через srcdoc.

NAV_ICON.crm = NAV_ICON.leads || NAV_ICON.sales; // значок всего раздела CRM: лиды, разговоры, воронки (app.js, CRM_TABS)
const crmAllowed = () => !!S.me && (fullRole(S.me.role) || salesRole(S.me.role));

function viewCrm() {
  if (!crmAllowed()) { $('#main').innerHTML = '<p class="err">CRM доступна отделу продаж и директору.</p>'; return; }
  $('#main').innerHTML = `<iframe id="crmFrame" title="CRM"
    style="display:block;width:100%;height:calc(100vh - 120px);min-height:520px;border:0;border-radius:12px;background:var(--bg,#fff)"></iframe>`;
  const f = $('#crmFrame');
  if (window.__demoCrmDoc) { window.__crmMe = S.me; f.srcdoc = window.__demoCrmDoc; } else f.src = '/crm/';
}
VIEWS.crm = viewCrm;
