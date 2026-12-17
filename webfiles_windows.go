//go:build windows

package main

// «Диск» (задача 3), проба: перехват «Скачать» и «Прикрепить файл» во вкладках WhatsApp и браузера.
// Пока включается только тестовой сборкой пробы (panetest_windows.go): в рабочей программе diskHooks == nil
// и вкладки работают как раньше.
//   - «Скачать»: событие DownloadStarting (ICoreWebView2_4). Файл скачивается в папку программы (не в
//     «Загрузки» Windows), окно загрузок браузера не показывается; когда скачался — отдаём его дальше
//     (onFile), а копию на компьютере удаляем;
//   - «Прикрепить файл»: DevTools-протокол движка. Page.setInterceptFileChooserDialog — окно выбора файлов
//     Windows не открывается, вместо него приходит Page.fileChooserOpened (номер поля в странице);
//     файлы кладём в поле через DOM.setFileInputFiles. Инструменты разработчика (F12) при этом выключены:
//     протокол — это вызовы программы, а не окно для человека.
// Номера методов — порядок в WebView2.h (он не меняется).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// diskHookSet — что делать со скачанными файлами и кто выбирает файл для сайта.
type diskHookSet struct {
	dlDir  string                                                                // сюда браузер скачивает, потом файл удаляется
	onFile func(p *webPane, name, path string, size int64)                       // файл скачан: забрать и удалить
	onPick func(p *webPane, mode string, node int64, reply func(paths []string)) // сайт просит файл; reply(nil) — отказ
	logf   func(format string, a ...any)
}

var diskHooks *diskHookSet

var iidCoreWebView2_4 = windows.GUID{Data1: 0x20d02d59, Data2: 0x6df2, Data3: 0x42dc, Data4: [8]byte{0xbd, 0x06, 0xf9, 0x8a, 0x69, 0x4b, 0x13, 0x02}}

const (
	wvCallDevTools         = 36 // CallDevToolsProtocolMethod
	wvGetDevToolsReceiver  = 42 // GetDevToolsProtocolEventReceiver
	wv4AddDownloadStarting = 75 // ICoreWebView2_4::add_DownloadStarting

	dlArgsGetOperation  = 3
	dlArgsGetResultPath = 6
	dlArgsPutResultPath = 7
	dlArgsPutHandled    = 9

	dlOpAddStateChanged = 7
	dlOpGetUri          = 9
	dlOpGetResultPath   = 15
	dlOpGetState        = 16
	dlOpGetInterrupt    = 17

	dlStateInterrupted = 1
	dlStateCompleted   = 2

	cdpRecvAdd       = 3 // ICoreWebView2DevToolsProtocolEventReceiver::add_DevToolsProtocolEventReceived
	cdpArgsGetParams = 3 // ...EventArgs::get_ParameterObjectAsJson
)

func diskLog(format string, a ...any) {
	if diskHooks != nil && diskHooks.logf != nil {
		diskHooks.logf(format, a...)
	}
}

// hookDiskFiles: перехват «Скачать» и «Прикрепить файл» для новой вкладки (вызывается из setup).
func (h *webHost) hookDiskFiles(p *webPane) {
	if diskHooks == nil {
		return
	}
	// «Скачать»
	var wv4 *comObj
	if hr := p.wv.call(0, uintptr(unsafe.Pointer(&iidCoreWebView2_4)), uintptr(unsafe.Pointer(&wv4))); int32(hr) < 0 || wv4 == nil {
		diskLog("%s: движок без ICoreWebView2_4 (код %08x) — скачивание не перехватить", p.name, uint32(hr))
	} else {
		var tok int64
		hr := wv4.call(wv4AddDownloadStarting, newHandler(func(_ uintptr, args *comObj) { h.onDownload(p, args) }).ptr(), uintptr(unsafe.Pointer(&tok)))
		diskLog("%s: перехват «Скачать» подключён (код %08x)", p.name, uint32(hr))
		wv4.release()
	}
	// «Прикрепить файл»
	h.cdp(p, "Page.enable", "{}", func(hr uintptr, _ string) { diskLog("%s: Page.enable (код %08x)", p.name, uint32(hr)) })
	h.cdp(p, "Page.setInterceptFileChooserDialog", `{"enabled":true}`, func(hr uintptr, res string) {
		diskLog("%s: перехват «Прикрепить файл» (код %08x) %s", p.name, uint32(hr), res)
	})
	name := wstr("Page.fileChooserOpened")
	var rcv *comObj
	hr := p.wv.call(wvGetDevToolsReceiver, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&rcv)))
	runtime.KeepAlive(name)
	if int32(hr) < 0 || rcv == nil {
		diskLog("%s: нет события Page.fileChooserOpened (код %08x)", p.name, uint32(hr))
		return
	}
	var tok int64
	rcv.call(cdpRecvAdd, newHandler(func(_ uintptr, args *comObj) {
		var ev struct {
			Mode          string `json:"mode"`
			BackendNodeID int64  `json:"backendNodeId"`
		}
		js := args.str(cdpArgsGetParams)
		json.Unmarshal([]byte(js), &ev)
		diskLog("%s: сайт просит файл: %s", p.name, js)
		if ev.BackendNodeID == 0 {
			// новый способ выбора файла (showOpenFilePicker) — без поля в странице: сайт уже получил отказ,
			// окно Windows не открылось; положить файл некуда
			diskLog("%s: выбор файла без поля (новый способ) — сайту отказано", p.name)
			return
		}
		reply := func(paths []string) {
			if paths == nil {
				paths = []string{} // отказ: поле остаётся пустым, как «Отмена» в окне Windows
			}
			b, _ := json.Marshal(map[string]any{"files": paths, "backendNodeId": ev.BackendNodeID})
			h.cdp(p, "DOM.setFileInputFiles", string(b), func(hr uintptr, res string) {
				diskLog("%s: файлы в поле (%d шт., код %08x) %s", p.name, len(paths), uint32(hr), res)
			})
		}
		if diskHooks.onPick == nil {
			reply(nil)
			return
		}
		diskHooks.onPick(p, ev.Mode, ev.BackendNodeID, reply)
	}).ptr(), uintptr(unsafe.Pointer(&tok)))
	rcv.release()
}

// cdp: вызов DevTools-протокола движка; done получает код и ответ (JSON).
func (h *webHost) cdp(p *webPane, method, params string, done func(hr uintptr, res string)) {
	if p.wv == nil || p.dead {
		return
	}
	hd := newHandler(func(a uintptr, b *comObj) {
		res := ""
		if b != nil {
			res = windows.UTF16PtrToString((*uint16)(unsafe.Pointer(b)))
		}
		if done != nil {
			done(a, res)
		}
	})
	m, ps := wstr(method), wstr(params)
	hr := p.wv.call(wvCallDevTools, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(ps)), hd.ptr())
	runtime.KeepAlive(m)
	runtime.KeepAlive(ps)
	if int32(hr) < 0 && done != nil {
		done(hr, "")
	}
}

// onDownload: сайт начал скачивание. Кладём файл в свою папку, окно загрузок не показываем, ждём конца.
func (h *webHost) onDownload(p *webPane, args *comObj) {
	var op *comObj
	if hr := args.call(dlArgsGetOperation, uintptr(unsafe.Pointer(&op))); int32(hr) < 0 || op == nil {
		diskLog("%s: скачивание без сведений (код %08x)", p.name, uint32(hr))
		return
	}
	name := diskSafeName(filepath.Base(args.str(dlArgsGetResultPath)))
	os.MkdirAll(diskHooks.dlDir, 0o700)
	dst := diskFreePath(filepath.Join(diskHooks.dlDir, name))
	d := wstr(dst)
	hr := args.call(dlArgsPutResultPath, uintptr(unsafe.Pointer(d)))
	runtime.KeepAlive(d)
	args.call(dlArgsPutHandled, 1) // окно загрузок браузера не показываем
	diskLog("%s: скачивание «%s» → %s (код %08x), адрес %s", p.name, name, dst, uint32(hr), trunc(op.str(dlOpGetUri), 80))
	op.addRef()
	var tok int64
	finished := false
	op.call(dlOpAddStateChanged, newHandler(func(uintptr, *comObj) {
		if finished {
			return
		}
		var st int32
		op.call(dlOpGetState, uintptr(unsafe.Pointer(&st)))
		switch st {
		case dlStateCompleted:
			finished = true
			path := op.str(dlOpGetResultPath)
			if path == "" {
				path = dst
			}
			var size int64
			if fi, err := os.Stat(path); err == nil {
				size = fi.Size()
			}
			if diskHooks.onFile != nil {
				diskHooks.onFile(p, name, path, size)
			}
			os.Remove(path) // копия на компьютере не остаётся
			op.release()
		case dlStateInterrupted:
			finished = true
			var why int32
			op.call(dlOpGetInterrupt, uintptr(unsafe.Pointer(&why)))
			diskLog("%s: скачивание «%s» прервано (причина %d)", p.name, name, why)
			os.Remove(dst)
			op.release()
		}
	}).ptr(), uintptr(unsafe.Pointer(&tok)))
}

// diskSafeName: имя файла без папок и запрещённых в Windows знаков.
func diskSafeName(n string) string {
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(n))
	n = strings.Trim(n, ". ")
	if n == "" {
		n = "файл"
	}
	if r := []rune(n); len(r) > 120 {
		ext := filepath.Ext(n)
		n = string(r[:120-len([]rune(ext))]) + ext
	}
	return n
}

// diskFreePath: путь, которого ещё нет (имя (2).pdf, имя (3).pdf…).
func diskFreePath(p string) string {
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; i < 1000; i++ {
		q := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(q); os.IsNotExist(err) {
			return q
		}
	}
	return p
}
