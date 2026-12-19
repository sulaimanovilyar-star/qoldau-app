//go:build windows

package main

// Окно приложения Qoldau: программа открывается в своём окне со своим значком, без браузера.
// Внутри окна движок Microsoft Edge WebView2, он уже есть в Windows 10 и 11.
//
// На компьютере директора (там, где стоит служба) окно открывает http://localhost:8080.
// На компьютере сотрудника приложение само находит сервер в сети (discover.go),
// запоминает его и кладёт ярлык «Qoldau» на рабочий стол.

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

//go:embed assets/icon.png
var iconPNG []byte

var (
	user32         = windows.NewLazySystemDLL("user32.dll")
	kernel32       = windows.NewLazySystemDLL("kernel32.dll")
	procShowWin    = user32.NewProc("ShowWindow")
	procFindWin    = user32.NewProc("FindWindowW")
	procSetFg      = user32.NewProc("SetForegroundWindow")
	procSendMsg    = user32.NewProc("SendMessageW")
	procIconFromRs = user32.NewProc("CreateIconFromResourceEx")
	procDpiCtx     = user32.NewProc("SetProcessDpiAwarenessContext")
	procAttachCon  = kernel32.NewProc("AttachConsole")
	procAllocCon   = kernel32.NewProc("AllocConsole")
	procSetThrExec = kernel32.NewProc("SetThreadExecutionState")
)

// setAwake: пока сотрудник работает в Qoldau, компьютер не уходит в спящий режим (экран гаснуть может).
// Нужно, чтобы программа обновлялась ночью и «в сети» показывало правду. Просьба Илияра 17.12.2026.
// Флаг у каждого потока свой: вызывать только на потоке окна (openWindow напрямую или через w.Dispatch).
const (
	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

func setAwake(on bool) {
	flags := uintptr(esContinuous)
	if on {
		flags |= esSystemRequired
	}
	procSetThrExec.Call(flags)
}

// sharpDPI: окна и текст чёткие при масштабе экрана 125–150% (иначе Windows растягивает картинку).
// Вызывать до первого окна, в том числе до вопросов MessageBox.
func sharpDPI() {
	if procDpiCtx.Find() == nil {
		procDpiCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	}
}

// setWindowIcon ставит значок Qoldau окну и кнопке на панели задач.
func setWindowIcon(hwnd uintptr) {
	h, _, _ := procIconFromRs.Call(uintptr(unsafe.Pointer(&iconPNG[0])), uintptr(len(iconPNG)), 1, 0x00030000, 0, 0, 0)
	if h == 0 {
		return
	}
	procSendMsg.Call(hwnd, 0x0080, 1, h) // WM_SETICON, ICON_BIG
	procSendMsg.Call(hwnd, 0x0080, 0, h) // ICON_SMALL
}

// writeIcon кладёт qoldau.ico рядом с программой: им рисуются ярлыки на рабочем столе.
// Формат ICO разрешает хранить картинку PNG как есть.
func writeIcon(dir string) string {
	var b bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&b, le, [3]uint16{0, 1, 1})                  // заголовок: значок, одна картинка
	b.Write([]byte{0, 0, 0, 0})                               // 256×256, без палитры
	binary.Write(&b, le, [2]uint16{1, 32})                    // плоскости, бит на точку
	binary.Write(&b, le, [2]uint32{uint32(len(iconPNG)), 22}) // размер и смещение картинки
	b.Write(iconPNG)
	p := filepath.Join(dir, "qoldau.ico")
	if os.WriteFile(p, b.Bytes(), 0o644) != nil {
		return ""
	}
	return p
}

// attachConsole: программа собрана как оконная (без чёрного окна при двойном щелчке).
// Командам вроде «qoldau.exe version» нужна консоль: берём консоль того, кто запустил,
// а для установки (alloc) открываем своё окно.
func attachConsole(alloc bool) {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != windows.InvalidHandle {
		return // вывод уже куда-то направлен (консоль или файл)
	}
	if r, _, _ := procAttachCon.Call(uintptr(^uint32(0))); r == 0 { // ATTACH_PARENT_PROCESS
		if !alloc {
			return
		}
		if r, _, _ := procAllocCon.Call(); r == 0 {
			return
		}
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
}

// ---------- окно ----------

// Защита от выноса данных: печать и сохранение страницы клавишами отключены,
// меню правой кнопки и инструменты разработчика выключены (Debug: false).
// Заголовок окна повторяет заголовок страницы. Новая страница сначала прячет WhatsApp и браузер:
// их снова покажет сама страница Qoldau, когда сотрудник войдёт и откроет нужный раздел.
const appInitJS = `(function () {
  if (window.qoldauWeb) window.qoldauWeb({ op: 'hide' });
  document.addEventListener('keydown', function (e) {
    var k = (e.key || '').toLowerCase();
    if ((e.ctrlKey || e.metaKey) && (k === 'p' || k === 's' || k === 'u')) { e.preventDefault(); e.stopPropagation(); }
  }, true);
  document.addEventListener('DOMContentLoaded', function () { if (window.qoldauTitle) window.qoldauTitle(document.title || 'Qoldau'); });
})();`

// hostJS: версия самого окна. Страница сравнивает её с версией сервера (renew_windows.go).
func hostJS() string { return "window.qoldauHostVersion = " + strconv.Quote(Version) + ";" }

const offlineHTML = `<!doctype html><html lang="ru"><head><meta charset="utf-8"><title>Qoldau — нет связи</title>
<style>
:root{color-scheme:light dark}
body{margin:0;height:100vh;display:flex;align-items:center;justify-content:center;font:15px/1.5 "Segoe UI",sans-serif;background:light-dark(#eef1f6,#0B0F19);color:light-dark(#15181e,#F8FAFC)}
.b{background:light-dark(#fff,#111827);padding:28px 32px;border-radius:12px;max-width:470px;box-shadow:0 6px 20px rgba(0,0,0,.12)}
h2{margin:0 0 10px;font-size:20px}.s{color:light-dark(#5f6470,#94A3B8);min-height:1.5em}
button{background:#0b5cd5;color:#fff;border:0;border-radius:8px;padding:10px 18px;font-size:15px;cursor:pointer}
</style></head><body><div class="b">
<h2>Нет связи с сервером Qoldau</h2>
<p>Проверьте, что компьютер директора включён и этот компьютер подключён к сети офиса.</p>
<p class="s" id="s"></p><button id="r">Повторить</button> <button id="off" style="display:none;background:#5f6470">Выключить компьютер</button></div>
<script>
var s = document.getElementById('s'), busy = false;
if (window.qoldauPower) { var o = document.getElementById('off'); o.style.display = ''; o.onclick = function () { window.qoldauPower('off'); }; }
function retry() {
  if (busy || !window.qoldauFind) return; busy = true; s.textContent = 'Ищу сервер…';
  window.qoldauFind().then(function (u) { busy = false; if (u) location.href = u; else s.textContent = 'Сервер пока не найден. Повторю сам через 15 секунд.'; },
                          function () { busy = false; s.textContent = 'Сервер пока не найден.'; });
}
document.getElementById('r').onclick = retry;
setInterval(retry, 15000);
</script></body></html>`

// окно и его цикл сообщений должны жить в одном потоке Windows
func init() { runtime.LockOSThread() }

// openApp открывает окно с программой. find возвращает рабочий адрес сервера или "" (нет связи).
func openApp(find func() string) {
	cleanOldClientLater() // старые версии программы сотрудника — долой (clientclean.go)
	openWindow(find, false)
	runRenew() // окно закрылось, чтобы открыться новой версией (renew_windows.go)
}

// openWindow: kiosk — окно для заблокированной учётки «Сотрудник» (kiosk_windows.go): на весь экран,
// не закрывается, в меню «Выключить компьютер». Возвращает false, если нет движка WebView2.
func openWindow(find func() string, kiosk bool) bool {
	// одно окно на компьютер: повторный запуск просто показывает уже открытое
	name, _ := windows.UTF16PtrFromString("Local\\QoldauAppWindow")
	mu, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		cls, _ := windows.UTF16PtrFromString("webview")
		if h, _, _ := procFindWin.Call(uintptr(unsafe.Pointer(cls)), 0); h != 0 {
			procShowWin.Call(h, 9) // SW_RESTORE
			procSetFg.Call(h)
		}
		return true
	}
	if mu != 0 {
		defer windows.CloseHandle(mu)
	}

	micAllow()
	dataPath := filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau", "WebView2")
	os.MkdirAll(dataPath, 0o755)
	raw := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataPath,
		WindowOptions: webview2.WindowOptions{
			Title: "Qoldau", Width: 1280, Height: 800, Center: true,
		},
	})
	if raw == nil {
		if kiosk {
			return false
		}
		// нет движка WebView2 (редко, на старой Windows 10): открываем в браузере
		warn("Не найден компонент Windows «Microsoft Edge WebView2», без него окно приложения не открыть.\n\n" +
			"Сейчас программа откроется в браузере. Компонент бесплатный, его можно установить с сайта Microsoft " +
			"(поиск: «WebView2 Runtime»).")
		if u := find(); u != "" {
			exec.Command("explorer.exe", u+"/").Start()
		}
		return true
	}
	defer raw.Destroy()
	// окно открывает только сервер Qoldau (его адрес даёт find, он может смениться) и свою страницу
	// «Нет связи»; функции окна — только им (mainsite.go)
	site := &mainSite{}
	findAny := find
	find = func() string {
		u := findAny()
		site.setServer(u)
		return u
	}
	w := guardMainWindow(raw, site, func(u string) {
		raw.Dispatch(func() {
			if !kiosk {
				openSystemBrowser(u)
			} else if webMain != nil {
				// у «Сотрудника» обычного браузера нет: во встроенный, там правила директора
				webMain.openInBrowser(u)
			}
		})
	})
	hwnd := uintptr(w.Window())
	setWindowIcon(hwnd)
	if kiosk {
		kioskFullscreen(hwnd)
	} else {
		procShowWin.Call(hwnd, 3) // SW_MAXIMIZE
	}
	w.Bind("qoldauTitle", func(t string) {
		t = strings.TrimSpace(t)
		if t == "" {
			t = "Qoldau"
		}
		w.Dispatch(func() { w.SetTitle(t) })
	})
	w.Bind("qoldauFind", func() string { return find() })
	// кнопка «Ошибка»: снимок этого окна (bugreport.js)
	w.Bind("qoldauShot", func() string {
		s, err := captureWindowPNG(hwnd)
		if err != nil {
			return ""
		}
		return s
	})
	bindScreen(w)       // «Экран сотрудника»: снимок экрана и нажатия директора (screen_windows.go)
	newWebHost(w, hwnd) // WhatsApp и браузер внутри окна (webpane_windows.go)
	if kiosk {
		setAwake(true) // заблокированный компьютер («только Qoldau») не должен засыпать, пока окно открыто
		w.Bind("qoldauPower", func(a string) { kioskPower(a) })
		// нижняя панель страницы: громкость, язык клавиатуры (kioskbar_windows.go, web/kioskbar.js)
		kbInit()
		kbHotkeys(hwnd)
		w.Bind("qoldauTray", func() trayState { return trayNow() })
		w.Bind("qoldauTraySet", func(in traySet) { trayApply(in) })
		// окно старее сервера: новая версия — в папку учётки, программа из Program Files передаст ей работу
		bindRenew(w, func() (*exec.Cmd, error) { return prepareKioskRenew(find) }) // kioskupd_windows.go
		w.Init(appInitJS + hostJS() + "window.qoldauKiosk = true;")
	} else {
		// директор блокирует этот компьютер для сотрудников из меню программы; если блокировка уже есть,
		// а программа учётки «Сотрудник» старая, страница предложит её обновить (kioskupd_windows.go)
		go checkKioskOld()
		w.Bind("qoldauPC", func() kioskState { return kioskInfo() })
		w.Bind("qoldauLockPC", func(on bool) string { return startLockPC(w, on) })
		// пока в окне работает сотрудник, компьютер не засыпает (страница включает это после входа)
		w.Bind("qoldauAwake", func(on bool) { w.Dispatch(func() { setAwake(on) }) })
		bindRenew(w, func() (*exec.Cmd, error) { return prepareRenew(find) }) // окно старее сервера: обновиться и открыться заново
		w.Init(appInitJS + hostJS())
	}
	if u := find(); u != "" {
		w.Navigate(u + "/")
	} else {
		site.openingOwnHTML()
		w.SetHtml(offlineHTML)
	}
	w.Run()
	if webMain != nil {
		webMain.callsStop(5 * time.Second) // окно закрыли во время звонка: запись сохраняется на компьютере
	}
	return true
}

// micAllow: голосовые сообщения. Микрофон в окне работает только на «защищённом» адресе: localhost
// такой всегда, а адрес сервера в локальной сети (http://192.168…) — только если сказать это движку окна.
// Флаг касается одного этого адреса, сайты в браузере внутри программы он не трогает.
func micAllow() {
	if os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") != "" {
		return
	}
	u, err := url.Parse(loadClient().Server)
	if err != nil || u.Scheme != "http" || u.Host == "" || strings.ContainsAny(u.Host, " ,;\"\\") {
		return
	}
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--unsafely-treat-insecure-origin-as-secure=http://"+u.Host)
}

// reachable: отвечает ли программа Qoldau по этому адресу.
func reachable(base string) bool {
	cl := &http.Client{Timeout: 3 * time.Second}
	res, err := cl.Get(base + "/api/state")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var st struct {
		Version string `json:"version"`
	}
	return res.StatusCode == 200 && json.NewDecoder(res.Body).Decode(&st) == nil && st.Version != ""
}

// ---------- компьютер сотрудника ----------

type clientConfig struct {
	Server string `json:"server"`
}

func clientConfigPath() string {
	return filepath.Join(os.Getenv("APPDATA"), "Qoldau", "client.json")
}

// loadClient: адрес, который запомнил этот пользователь, а если его нет — общий для компьютера
// (его записывает блокировка компьютера, kiosk_windows.go).
func loadClient() clientConfig {
	var c clientConfig
	for _, p := range []string{clientConfigPath(), machineClientPath()} {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &c)
			if c.Server != "" {
				break
			}
		}
	}
	return c
}

func saveClient(c clientConfig) {
	os.MkdirAll(filepath.Dir(clientConfigPath()), 0o755)
	b, _ := json.MarshalIndent(c, "", "  ")
	os.WriteFile(clientConfigPath(), b, 0o644)
}

// clientFind: запомненный сервер, а если он не отвечает (сменился адрес) — ищем заново.
func clientFind() string {
	c := loadClient()
	if c.Server != "" && reachable(c.Server) {
		return c.Server
	}
	for _, u := range discoverServers(discoverPort, 2*time.Second) {
		if reachable(u) {
			saveClient(clientConfig{Server: u})
			return u
		}
	}
	return ""
}

// setupClient: приложение сотрудника ставится в его папку программ (права администратора не нужны)
// и кладёт ярлык на рабочий стол. Прежнюю программу удалять не нужно: новая встаёт на её место,
// даже если старое окно ещё открыто (placeExe); вход и WhatsApp хранятся отдельно и остаются.
func setupClient(server string) {
	saveClient(clientConfig{Server: server})
	exe := clientExe()
	closeOldWindows() // окно прежней версии закрывается, иначе оно так и осталось бы открытым
	self, _ := os.Executable()
	if !strings.EqualFold(filepath.Clean(self), exe) {
		os.MkdirAll(filepath.Dir(exe), 0o755)
		if placeExe(self, exe) != nil {
			exe = self
		}
	}
	if desk, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil {
		makeShortcut(filepath.Join(desk, "Qoldau.lnk"), exe)
	}
}

// clientExe: где живёт программа сотрудника.
func clientExe() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Qoldau", "Qoldau.exe")
}

// healShortcut: ярлык «Qoldau» на рабочем столе ведёт на программу сотрудника. Раньше, если при установке
// старое окно было открыто, ярлык мог остаться на временном файле установки — после обновления окна
// чиним. Если ярлыка нет (сотрудник убрал его сам), не создаём.
func healShortcut(exe string) {
	desk, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return
	}
	lnk := filepath.Join(desk, "Qoldau.lnk")
	if _, err := os.Stat(lnk); err == nil {
		makeShortcut(lnk, exe)
	}
}

// makeShortcut создаёт ярлык Windows (.lnk) средствами самой Windows. Значок — qoldau.ico рядом с программой.
func makeShortcut(lnk, target string) error {
	icon := writeIcon(filepath.Dir(target))
	if icon == "" {
		icon = target
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	script := fmt.Sprintf("$s=(New-Object -ComObject WScript.Shell).CreateShortcut(%s);$s.TargetPath=%s;$s.WorkingDirectory=%s;$s.IconLocation=%s;$s.Description='Qoldau';$s.Save()",
		q(lnk), q(target), q(filepath.Dir(target)), q(icon+",0"))
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return c.Run()
}

// cmdApp: «qoldau.exe app [адрес]» — окно с программой по адресу (для проверки и ярлыков).
func cmdApp(args []string) {
	sharpDPI()
	if len(args) > 0 {
		u := strings.TrimRight(args[0], "/")
		openApp(func() string {
			if reachable(u) {
				return u
			}
			return ""
		})
		return
	}
	openApp(clientFind)
}

// cmdFind: «qoldau.exe find [порт]» — какие серверы Qoldau видны в сети.
func cmdFind(args []string) {
	port := discoverPort
	if len(args) > 0 {
		fmt.Sscan(args[0], &port)
	}
	list := discoverServers(port, 2*time.Second)
	if len(list) == 0 {
		fmt.Println("Серверов Qoldau в сети не найдено")
	}
	for _, u := range list {
		fmt.Println(u)
	}
}
