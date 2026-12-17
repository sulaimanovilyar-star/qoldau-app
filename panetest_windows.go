//go:build windows && panetest

package main

// Проба «Диска» (задача 3) — отдельная тестовая сборка, в рабочую программу не входит:
//
//	go build -tags panetest -o qpoc.exe .
//	set QOLDAU_POC_DIR=<папка пробы>   (обязательно: всё пробы — только там)
//	qpoc.exe panetest [адрес] [web|wa]
//
// Открывает окно с одной вкладкой — как «Браузер» или WhatsApp в Qoldau, но без входа в Qoldau, без поиска
// сервера и без установки — и включает перехват «Скачать» и «Прикрепить файл» (webfiles_windows.go):
//   - скачанный файл кладётся в <папка>\got (так проба показывает, что файл попал к программе), копия
//     в <папка>\dl удаляется;
//   - когда сайт просит файл, программа сама даёт ему тестовый файл (proba-1.txt, proba-2.txt).
// QOLDAU_POC_AUTO=1 — сама нажимает кнопки тестовой страницы (через DevTools-протокол движка) и проверяет,
// не открылось ли окно Windows. Всё пишется вверху окна и в <папка>\poc-log.txt.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

func init() {
	if len(os.Args) > 1 && os.Args[1] == "panetest" {
		cmdPaneTest()
		os.Exit(0)
	}
}

var (
	procEnumWindows     = user32.NewProc("EnumWindows")
	procGetClassNameW   = user32.NewProc("GetClassNameW")
	procGetWindowTextW  = user32.NewProc("GetWindowTextW")
	procGetAncestor     = user32.NewProc("GetAncestor")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
	procPostMessageW    = user32.NewProc("PostMessageW")
)

func cmdPaneTest() {
	base := os.Getenv("QOLDAU_POC_DIR")
	if base == "" {
		os.Exit(2) // без своей папки проба не запускается: ничего не пишем в папки программы
	}
	url, pane := "http://127.0.0.1:8099/", "web"
	if len(os.Args) > 2 && os.Args[2] != "" {
		url = os.Args[2]
	}
	if len(os.Args) > 3 && os.Args[3] == "wa" {
		pane = "wa"
	}
	for _, d := range []string{"dl", "got", "up", "web", "main"} {
		os.MkdirAll(filepath.Join(base, d), 0o700)
	}
	lf, _ := os.OpenFile(filepath.Join(base, "poc-log.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	var mu sync.Mutex
	var h *webHost
	logf := func(format string, a ...any) {
		line := time.Now().Format("15:04:05 ") + fmt.Sprintf(format, a...)
		mu.Lock()
		if lf != nil {
			fmt.Fprintln(lf, line)
		}
		mu.Unlock()
		if h != nil {
			b, _ := json.Marshal(line)
			h.w.Dispatch(func() { h.w.Eval("window.pocLog && pocLog(" + string(b) + ")") })
		}
	}
	webProfilesDir = filepath.Join(base, "web")
	diskHooks = &diskHookSet{
		dlDir: filepath.Join(base, "dl"),
		logf:  logf,
		onFile: func(p *webPane, name, path string, size int64) {
			dst := diskFreePath(filepath.Join(base, "got", name))
			err := pocCopy(path, dst)
			logf("СКАЧАНО: «%s», %d байт → забрано программой (%v); копия в папке скачивания удаляется", name, size, errText(err))
		},
		onPick: func(p *webPane, mode string, node int64, reply func(paths []string)) {
			n := 1
			if mode == "selectMultiple" {
				n = 2
			}
			var paths []string
			for i := 1; i <= n; i++ {
				f := filepath.Join(base, "up", fmt.Sprintf("proba-%d.txt", i))
				os.WriteFile(f, []byte(fmt.Sprintf("Проба Qoldau: файл %d из «Диска»\n", i)), 0o600)
				paths = append(paths, f)
			}
			// QOLDAU_POC_DELAY=секунды: ответ не сразу — как будто сотрудник выбирает файл в окне Qoldau
			if d, _ := time.ParseDuration(os.Getenv("QOLDAU_POC_DELAY") + "s"); d > 0 {
				logf("САЙТ ПРОСИТ ФАЙЛ (%s): отвечу через %v", mode, d)
				go func() {
					time.Sleep(d)
					h.w.Dispatch(func() { logf("даю %d тестовых после ожидания", n); reply(paths) })
				}()
			} else {
				logf("САЙТ ПРОСИТ ФАЙЛ (%s): даю %d тестовых", mode, n)
				reply(paths)
			}
			go func() { // расшифрованная копия живёт недолго
				time.Sleep(2 * time.Minute)
				for _, f := range paths {
					os.Remove(f)
				}
			}()
		},
	}

	raw := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(base, "main"),
		WindowOptions: webview2.WindowOptions{
			Title: "Qoldau — проба «Диска» (тестовая сборка)", Width: 1200, Height: 900, Center: true,
		},
	})
	if raw == nil {
		logf("нет движка WebView2")
		return
	}
	defer raw.Destroy()
	hwnd := uintptr(raw.Window())
	h = newWebHost(raw, hwnd)
	raw.SetHtml(`<!doctype html><meta charset="utf-8"><body style="margin:0;font:13px system-ui;background:#1f2430;color:#e8e8e8">
<div style="padding:6px 10px;font-weight:600">Проба «Диска» — тестовая сборка. Вкладка ниже работает как «Браузер» в Qoldau; «Скачать» и «Прикрепить файл» перехватываются.</div>
<pre id="l" style="margin:0;padding:0 10px;height:84px;overflow:auto;white-space:pre-wrap"></pre>
<script>window.pocLog = s => { const l = document.getElementById('l'); l.textContent += s + '\n'; l.scrollTop = 1e9; };</script></body>`)
	logf("старт: %s во вкладке «%s»", url, pane)
	raw.Dispatch(func() {
		var rc [4]int32
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		top := int32(120)
		h.do(webCmd{Op: "profile", Profile: "poc", Free: true})
		h.do(webCmd{Op: "show", Pane: pane, URL: url, X: 0, Y: float64(top), W: float64(rc[2]), H: float64(rc[3] - top)})
		if pane == "web" {
			if p := h.panes["web"]; p != nil {
				h.navigate(p, url)
			}
		}
	})
	if os.Getenv("QOLDAU_POC_AUTO") == "1" && pane == "web" {
		go pocAuto(raw, h, hwnd, logf)
	}
	raw.Run()
	logf("окно закрыто")
}

// pocAuto: нажимает кнопки тестовой страницы и после каждой смотрит, не открылось ли окно Windows.
func pocAuto(raw webview2.WebView, h *webHost, hwnd uintptr, logf func(string, ...any)) {
	time.Sleep(8 * time.Second)
	only := os.Getenv("QOLDAU_POC_STEPS") // например «f1,f2»: только эти кнопки
	extra, _ := time.ParseDuration(os.Getenv("QOLDAU_POC_DELAY") + "s")
	for _, step := range []struct{ id, what string }{
		{"dl1", "ссылка «Скачать PDF»"},
		{"dl2", "скачивание из страницы (как в WhatsApp)"},
		{"f1", "поле «Прикрепить один файл»"},
		{"f2", "поле «Прикрепить несколько»"},
		{"fsa", "новый способ выбора файла (showOpenFilePicker)"},
	} {
		if only != "" && !strings.Contains(","+only+",", ","+step.id+",") {
			continue
		}
		logf("ПРОБА: нажимаю %s", step.what)
		done := make(chan struct{})
		raw.Dispatch(func() { pocClick(h, step.id, logf, done) })
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		time.Sleep(4*time.Second + extra) // с ожиданием ответа — дольше
		pocDialogs(hwnd, logf)
	}
	logf("ПРОБА: всё нажато. Результаты страницы — в её отчёте; окно можно закрыть")
}

// pocClick: нажатие мышью по элементу страницы через DevTools-протокол (как настоящий щелчок пользователя).
func pocClick(h *webHost, id string, logf func(string, ...any), done chan struct{}) {
	p := h.panes["web"]
	if p == nil || p.wv == nil {
		logf("нет вкладки")
		close(done)
		return
	}
	expr := fmt.Sprintf(`JSON.stringify((r=>({x:r.left+r.width/2,y:r.top+r.height/2}))(document.getElementById(%q).getBoundingClientRect()))`, id)
	params, _ := json.Marshal(map[string]any{"expression": expr, "returnByValue": true})
	h.cdp(p, "Runtime.evaluate", string(params), func(hr uintptr, res string) {
		var out struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		json.Unmarshal([]byte(res), &out)
		var pt struct{ X, Y float64 }
		if json.Unmarshal([]byte(out.Result.Value), &pt) != nil {
			logf("не нашёл %s на странице (код %08x) %s", id, uint32(hr), trunc(res, 200))
			close(done)
			return
		}
		ev := func(t string) string {
			b, _ := json.Marshal(map[string]any{"type": t, "x": pt.X, "y": pt.Y, "button": "left", "clickCount": 1})
			return string(b)
		}
		h.cdp(p, "Input.dispatchMouseEvent", ev("mousePressed"), func(uintptr, string) {
			h.cdp(p, "Input.dispatchMouseEvent", ev("mouseReleased"), func(hr uintptr, _ string) {
				logf("нажато %s (код %08x)", id, uint32(hr))
				close(done)
			})
		})
	})
}

// pocDialogs: открытые окна Windows (класс #32770 — окна выбора и сохранения файлов) поверх пробы. Закрываем.
func pocDialogs(main uintptr, logf func(string, ...any)) {
	var found []uintptr
	cb := windows.NewCallback(func(w, _ uintptr) uintptr {
		if v, _, _ := procIsWindowVisible.Call(w); v == 0 {
			return 1
		}
		cls := make([]uint16, 64)
		procGetClassNameW.Call(w, uintptr(unsafe.Pointer(&cls[0])), 64)
		if windows.UTF16ToString(cls) != "#32770" {
			return 1
		}
		if owner, _, _ := procGetAncestor.Call(w, 3); owner == main { // GA_ROOTOWNER: окно открыто поверх пробы
			found = append(found, w)
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	if len(found) == 0 {
		logf("окно Windows не открылось ✓")
		return
	}
	for _, w := range found {
		t := make([]uint16, 200)
		procGetWindowTextW.Call(w, uintptr(unsafe.Pointer(&t[0])), 200)
		logf("ВНИМАНИЕ: открылось окно Windows «%s» — закрываю", windows.UTF16ToString(t))
		procPostMessageW.Call(w, 0x0010, 0, 0) // WM_CLOSE
	}
}

func pocCopy(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func errText(err error) string {
	if err == nil {
		return "ок"
	}
	return strings.TrimSpace(err.Error())
}
