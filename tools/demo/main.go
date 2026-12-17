// Собирает демо-версию: один HTML-файл с настоящим интерфейсом (web/) и имитацией сервера (demo/demo-api.js).
// Запуск из корня проекта: go run ./tools/demo <выходной файл>
package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const quick = `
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
`

const extraCSS = `
.demo-bar{background:#1d2330;color:#fff;font-size:13px;padding:6px 16px;text-align:center}
.demo-bar b{color:#ffcf5a}
.demo-quick{display:flex;flex-direction:column;gap:6px;padding-bottom:12px;margin-bottom:4px;border-bottom:1px solid var(--line)}
.demo-quick .btn{text-align:left}
`

func read(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Не могу прочитать", p, err)
		os.Exit(1)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "Запуск: go run ./tools/demo <выходной файл>")
		os.Exit(2)
	}
	out := os.Args[1]

	meta := read(filepath.Join("demo", "meta.json"))
	if !json.Valid([]byte(meta)) {
		fmt.Fprintln(os.Stderr, "demo/meta.json: неверный JSON")
		os.Exit(1)
	}
	css := read(filepath.Join("web", "style.css"))
	app := read(filepath.Join("web", "app.js"))
	mock := read(filepath.Join("demo", "demo-api.js"))

	// загрузка файлов в демо идёт в память браузера, а не на сервер
	old := "function upload(sid, slot, file, onProgress, app) {"
	if !strings.Contains(app, old) {
		fmt.Fprintln(os.Stderr, "В web/app.js не найдена функция upload: сборщик демо нужно поправить")
		os.Exit(1)
	}
	app = strings.Replace(app, old, old+"\n  return window.__demoUpload(sid, slot, file, onProgress, app);", 1)
	// логотип Qoldau Study: демо — один файл, поэтому картинка встраивается в страницу
	logo, err := os.ReadFile(filepath.Join("web", "logo.png"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "Не могу прочитать web/logo.png", err)
		os.Exit(1)
	}
	if l := "const LOGO = '/logo.png';"; strings.Contains(app, l) {
		app = strings.Replace(app, l, "const LOGO = 'data:image/png;base64,"+base64.StdEncoding.EncodeToString(logo)+"';", 1)
	} else {
		fmt.Fprintln(os.Stderr, "В web/app.js не найден LOGO: сборщик демо нужно поправить")
		os.Exit(1)
	}
	// задачи, лента и сообщения (web/tasks.js): в демо файлы к ним не загружаются
	tasks := read(filepath.Join("web", "tasks.js"))
	if t := "function tkUpload(file, onProgress) {"; strings.Contains(tasks, t) {
		tasks = strings.Replace(tasks, t, t+"\n  return Promise.reject(new Error('В демо файлы не загружаются'));", 1)
	}
	app += "\n" + tasks
	app += "\nwindow.__demoToast = toast;\n"
	// остальные скрипты разделов (подключены в web/index.html после app.js)
	for _, m := range regexp.MustCompile(`<script src="([a-z0-9_-]+\.js)"></script>`).FindAllStringSubmatch(read(filepath.Join("web", "index.html")), -1) {
		if m[1] != "app.js" && m[1] != "tasks.js" { // tasks.js уже добавлен выше, с заглушкой загрузки
			app += "\n" + read(filepath.Join("web", m[1]))
		}
	}
	// CRM (web/crm/): страница со своими скриптами встраивается в файл целиком, вместо host.js — demo/crm-demo-host.js
	if _, err := os.Stat(filepath.Join("web", "crm", "index.html")); err == nil {
		crm := read(filepath.Join("web", "crm", "index.html"))
		for tag, file := range map[string]string{
			`<script src="labels.js"></script>`: filepath.Join("web", "crm", "labels.js"),
			`<script src="host.js"></script>`:   filepath.Join("demo", "crm-demo-host.js"),
			`<script src="crm.js"></script>`:    filepath.Join("web", "crm", "crm.js"),
		} {
			if !strings.Contains(crm, tag) {
				fmt.Fprintln(os.Stderr, "В web/crm/index.html не найден "+tag+": сборщик демо нужно поправить")
				os.Exit(1)
			}
			js := read(file)
			if strings.Contains(strings.ToLower(js), "</script") {
				fmt.Fprintln(os.Stderr, file+": содержит </script>, страница CRM сломается")
				os.Exit(1)
			}
			crm = strings.Replace(crm, tag, "<script>"+js+"</script>", 1)
		}
		b, _ := json.Marshal(crm) // json.Marshal кодирует < и > (как u003c, u003e), поэтому закрывающего тега script в файле не будет
		app += "\nwindow.__demoCrmDoc = " + string(b) + ";\n"
	}
	// просмотр документов: в демо нет pdf.js, документы рисуются образцом страницы с водяным знаком
	if v := "async function viewDoc(id) {"; strings.Contains(app, v) {
		app = strings.Replace(app, v, v+"\n  if (window.__demoViewDoc) return window.__demoViewDoc(id);", 1)
		app += read(filepath.Join("demo", "demo-viewer.js"))
	}

	for name, s := range map[string]string{"meta.json": meta, "app.js": app, "demo-api.js": mock} {
		if strings.Contains(strings.ToLower(s), "</script") {
			fmt.Fprintln(os.Stderr, name+": содержит </script>, страница сломается")
			os.Exit(1)
		}
	}

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Qoldau — демо</title>
<style>` + css + extraCSS + `</style>
</head>
<body>
<div class="demo-bar"><b>ДЕМО</b> · настоящий интерфейс программы. Вход: логин director, bota, aruzhan, dulat, eldar или nursultan, пароль demo123. Данные выдуманные и сбрасываются при перезагрузке страницы. Файлы, которые ты загрузишь, никуда не отправляются.</div>
<div id="app"></div>
<script>window.__DEMO_META__ = ` + meta + `;</script>
<script>` + mock + `</script>
<script>` + quick + `</script>
<script>` + app + `</script>
</body>
</html>
`
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil && filepath.Dir(out) != "." {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(out, []byte(html), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Готово:", out, len(html), "байт")
}
