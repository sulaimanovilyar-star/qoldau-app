package main

import (
	"errors"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Нижняя панель заблокированного компьютера (Iliyar, 2026-12-19): у учётки «Сотрудник» вместо рабочего стола — Qoldau,
// панели задач нет, и громкость, язык клавиатуры и время было негде посмотреть и поменять. Панель рисует страница
// (web/kioskbar.js), здесь — громкость и раскладка Windows. Больше панель ничего в Windows не открывает.

// trayState — ответ window.qoldauTray().
type trayState struct {
	Vol   int    `json:"vol"` // 0–100
	Mute  bool   `json:"mute"`
	Sound bool   `json:"sound"` // есть колонки или наушники
	Lang  string `json:"lang"`  // ru | kk | en
}

// traySet — просьба страницы: меняется только то, что прислали.
type traySet struct {
	Vol  *int   `json:"vol"`
	Mute *bool  `json:"mute"`
	Lang string `json:"lang"`
}

func trayNow() trayState {
	s := trayState{Lang: kbLangNow()}
	if v, m, err := soundGet(); err == nil {
		s.Sound, s.Vol, s.Mute = true, v, m
	}
	return s
}

func trayApply(in traySet) {
	if in.Vol != nil || in.Mute != nil {
		soundSet(in.Vol, in.Mute)
	}
	if in.Lang != "" {
		kbLangSet(in.Lang)
	}
}

// ---------- громкость (Core Audio: устройство вывода по умолчанию) ----------

var (
	ole32            = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInst = ole32.NewProc("CoCreateInstance")

	clsidDeviceEnum  = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidDeviceEnum    = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidEndpointVol   = windows.GUID{Data1: 0x5CDF2C82, Data2: 0x841E, Data3: 0x4546, Data4: [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}
	errNoSound       = errors.New("нет устройства звука")
	errSoundBusy     = errors.New("звук Windows не ответил")
	soundJobs        = make(chan soundJob)
	soundWorkerStart = make(chan struct{}, 1)
)

type soundJob struct {
	do   func(v *comObj) error
	done chan error
}

// soundDo выполняет do с громкостью устройства по умолчанию. Core Audio живёт в своём потоке: окно программы не ждёт
// дольше полсекунды, даже если драйвер звука завис. Устройство берётся заново: наушники могли воткнуть только что.
func soundDo(do func(v *comObj) error) error {
	select {
	case soundWorkerStart <- struct{}{}:
		go soundWorker()
	default: // уже запущен
	}
	j := soundJob{do: do, done: make(chan error, 1)}
	wait := time.NewTimer(500 * time.Millisecond)
	defer wait.Stop()
	select {
	case soundJobs <- j:
	case <-wait.C:
		return errSoundBusy
	}
	select {
	case err := <-j.done:
		return err
	case <-wait.C:
		return errSoundBusy
	}
}

func soundWorker() {
	runtime.LockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	for j := range soundJobs {
		j.done <- withEndpoint(j.do)
	}
}

func withEndpoint(do func(v *comObj) error) error {
	var enum, dev, vol *comObj
	const clsctxAll = 0x17
	if hr, _, _ := procCoCreateInst.Call(uintptr(unsafe.Pointer(&clsidDeviceEnum)), 0, clsctxAll, uintptr(unsafe.Pointer(&iidDeviceEnum)), uintptr(unsafe.Pointer(&enum))); int32(hr) < 0 || enum == nil {
		return errNoSound
	}
	defer enum.release()
	// IMMDeviceEnumerator::GetDefaultAudioEndpoint(eRender, eMultimedia)
	if hr := enum.call(4, 0, 1, uintptr(unsafe.Pointer(&dev))); int32(hr) < 0 || dev == nil {
		return errNoSound
	}
	defer dev.release()
	// IMMDevice::Activate(IAudioEndpointVolume)
	if hr := dev.call(3, uintptr(unsafe.Pointer(&iidEndpointVol)), clsctxAll, 0, uintptr(unsafe.Pointer(&vol))); int32(hr) < 0 || vol == nil {
		return errNoSound
	}
	defer vol.release()
	return do(vol)
}

func soundGet() (vol int, mute bool, err error) {
	var r struct {
		f float32
		m bool
	}
	err = soundDo(func(v *comObj) error {
		if hr := v.call(9, uintptr(unsafe.Pointer(&r.f))); int32(hr) < 0 { // GetMasterVolumeLevelScalar
			return syscall.Errno(hr)
		}
		r.m = v.flag(15) // GetMute
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return int(math.Round(float64(r.f) * 100)), r.m, nil
}

func soundSet(vol *int, mute *bool) error {
	return soundDo(func(v *comObj) error {
		if vol != nil {
			f := float32(min(100, max(0, *vol))) / 100
			if hr := v.call(7, uintptr(math.Float32bits(f)), 0); int32(hr) < 0 { // SetMasterVolumeLevelScalar
				return syscall.Errno(hr)
			}
		}
		if mute != nil {
			if hr := v.call(14, uintptr(b2i(*mute)), 0); int32(hr) < 0 { // SetMute
				return syscall.Errno(hr)
			}
		}
		return nil
	})
}

// ---------- язык клавиатуры ----------

var (
	procLoadKbd      = user32.NewProc("LoadKeyboardLayoutW")
	procGetKbd       = user32.NewProc("GetKeyboardLayout")
	procGUIThread    = user32.NewProc("GetGUIThreadInfo")
	procPostMsg      = user32.NewProc("PostMessageW")
	procWndThread    = user32.NewProc("GetWindowThreadProcessId")
	procTopWin       = user32.NewProc("GetAncestor")
	procEnumChildWin = user32.NewProc("EnumChildWindows")
	procRegHotKey    = user32.NewProc("RegisterHotKey")
	kbLayouts        = map[string]string{"ru": "00000419", "kk": "0000043F", "en": "00000409"}
	wmInputLangReq   = uintptr(0x0050) // WM_INPUTLANGCHANGEREQUEST
	klfSubstituteOK  = uintptr(0x2)
	klfNoTellShell   = uintptr(0x80)
	primaryLangNames = map[uint16]string{0x19: "ru", 0x3F: "kk", 0x09: "en"}
)

// hklLang: язык раскладки — младшие 10 бит её номера (любой английский — «en»). Другой язык — русский на кнопке.
func hklLang(hkl uintptr) string {
	if l := primaryLangNames[uint16(hkl)&0x3FF]; l != "" {
		return l
	}
	return "ru"
}

// kbInit: у новой учётки «Сотрудник» может быть одна раскладка — добавляем русскую, казахскую и английскую.
func kbInit() {
	for _, l := range []string{"ru", "kk", "en"} {
		kbLoad(l)
	}
}

func kbLoad(lang string) uintptr {
	id, ok := kbLayouts[lang]
	if !ok {
		return 0
	}
	h, _, _ := procLoadKbd.Call(uintptr(unsafe.Pointer(wstr(id))), klfSubstituteOK|klfNoTellShell)
	return h
}

type guiThreadInfo struct {
	Size, Flags                                  uint32
	Active, Focus, Capture, Menu, MoveSize, Care uintptr
	Rect                                         [4]int32
}

// kbFocus: окно, в котором сейчас печатают (страница Qoldau, WhatsApp или браузер — у каждого своя раскладка).
func kbFocus() uintptr {
	gi := guiThreadInfo{}
	gi.Size = uint32(unsafe.Sizeof(gi))
	if r, _, _ := procGUIThread.Call(0, uintptr(unsafe.Pointer(&gi))); r == 0 {
		return 0
	}
	if gi.Focus != 0 {
		return gi.Focus
	}
	return gi.Active
}

func kbLangOf(hwnd uintptr) string {
	if hwnd == 0 {
		return "ru"
	}
	tid, _, _ := procWndThread.Call(hwnd, 0)
	hkl, _, _ := procGetKbd.Call(tid)
	return hklLang(hkl)
}

func kbLangNow() string { return kbLangOf(kbFocus()) }

// kbLangSet меняет язык там, где печатают, и во всех вложенных окнах программы (страница, WhatsApp, браузер): у каждого
// своя раскладка, а сотрудник выбрал одну на всё.
func kbLangSet(lang string) {
	f := kbFocus()
	if f == 0 {
		return
	}
	top, _, _ := procTopWin.Call(f, 2) // GA_ROOT
	if top == 0 {
		top = f
	}
	kbChildrenMu.Lock()
	kbChildren = append(kbChildren[:0], top)
	procEnumChildWin.Call(top, kbChildProc, 0)
	wins := append([]uintptr(nil), kbChildren...)
	kbChildrenMu.Unlock()
	for _, w := range wins {
		kbSwitch(w, lang)
	}
}

var (
	kbChildrenMu sync.Mutex
	kbChildren   []uintptr
	kbChildProc  = windows.NewCallback(func(w, _ uintptr) uintptr { // вызывается только внутри EnumChildWindows, под kbChildrenMu
		kbChildren = append(kbChildren, w)
		return 1
	})
)

// kbSwitch просит окно перейти на раскладку — так же, как это делает сама Windows по Alt+Shift.
func kbSwitch(hwnd uintptr, lang string) bool {
	h := kbLoad(lang)
	if hwnd == 0 || h == 0 {
		return false
	}
	r, _, _ := procPostMsg.Call(hwnd, wmInputLangReq, 0, h)
	return r != 0
}

// ---------- кнопки громкости на клавиатуре ----------

// Без рабочего стола Windows сама их не слышит. Занимаем их для окна программы: работают и в WhatsApp, и в браузере.
const (
	hkVolMute = 0x7101 + iota
	hkVolDown
	hkVolUp
)

func kbHotkeys(hwnd uintptr) {
	for i, vk := range []uintptr{0xAD, 0xAE, 0xAF} { // VK_VOLUME_MUTE, _DOWN, _UP
		procRegHotKey.Call(hwnd, uintptr(hkVolMute+i), 0, vk)
	}
}

// kbHotkey: нажали кнопку громкости (WM_HOTKEY). Панель на странице увидит новое значение сама.
var kbHotMu sync.Mutex // частые нажатия — по очереди: каждое добавляет свой шаг

func kbHotkey(id uintptr) {
	kbHotMu.Lock()
	defer kbHotMu.Unlock()
	v, m, err := soundGet()
	if err != nil {
		return
	}
	if id == hkVolMute {
		m = !m
		soundSet(nil, &m)
		return
	}
	v, m = volStep(v, id == hkVolUp), false
	soundSet(&v, &m)
}

// volStep: шаг 4% — около 25 нажатий от тишины до полной громкости.
func volStep(v int, up bool) int {
	if up {
		return min(100, v+4)
	}
	return max(0, v-4)
}
