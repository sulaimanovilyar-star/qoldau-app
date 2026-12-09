"""Собирает демо-версию: один HTML-файл с настоящим интерфейсом (web/) и имитацией сервера (demo-api.js).
Запуск: python3 demo/build_demo.py <meta.json> <выходной файл>"""
import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
meta = json.load(open(sys.argv[1]))
out = sys.argv[2]

css = open(os.path.join(ROOT, 'web/style.css')).read()
app = open(os.path.join(ROOT, 'web/app.js')).read()
mock = open(os.path.join(ROOT, 'demo/demo-api.js')).read()

old = "function upload(sid, slot, file, onProgress) {"
assert old in app
app = app.replace(old, old + "\n  return window.__demoUpload(sid, slot, file, onProgress);", 1)
app += "\nwindow.__demoToast = toast;\n"

quick = r"""
(function () {
  // В предпросмотре файла страница открыта в песочнице, где браузер не отправляет формы.
  // Поэтому кнопки форм и Enter вызывают обработчик формы напрямую.
  function fireSubmit(form) {
    if (form.reportValidity && !form.reportValidity()) return;
    form.dispatchEvent(new Event('submit', { cancelable: true }));
  }
  document.addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b || !b.form || (b.getAttribute('type') || 'submit') !== 'submit') return;
    e.preventDefault(); fireSubmit(b.form);
  }, true);
  document.addEventListener('keydown', e => {
    if (e.key !== 'Enter' || e.isComposing) return;
    const t = e.target; if (!t.form || t.tagName === 'TEXTAREA' || t.tagName === 'BUTTON') return;
    e.preventDefault(); fireSubmit(t.form);
  }, true);
})();
"""

extra_css = """
.demo-bar{background:#1d2330;color:#fff;font-size:13px;padding:6px 16px;text-align:center}
.demo-bar b{color:#ffcf5a}
.demo-quick{display:flex;flex-direction:column;gap:6px;padding-bottom:12px;margin-bottom:4px;border-bottom:1px solid var(--line)}
.demo-quick .btn{text-align:left}
"""

html = f"""<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Qoldau — демо версии 1</title>
<meta name="claude:search" content="Демо рабочей программы отдела исполнения образовательного центра: цепочка студентов от сбора документов до учёбы в Китае. Вход под каждой должностью и директором, доски студентов, карточки с документами, учёт рабочего времени, премии. Данные выдуманные, живут до перезагрузки страницы.">
<style>{css}{extra_css}</style>
</head>
<body>
<div class="demo-bar"><b>ДЕМО</b> · это настоящий интерфейс версии 1, но данные выдуманные и сбрасываются при перезагрузке страницы. Файлы, которые ты загрузишь, никуда не отправляются.</div>
<div id="app"></div>
<script>window.__DEMO_META__ = {json.dumps(meta, ensure_ascii=False)};</script>
<script>{mock}</script>
<script>{quick}</script>
<script>{app}</script>
</body>
</html>
"""
open(out, 'w').write(html)
print('ok', len(html))
