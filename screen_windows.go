//go:build windows

package main

// «Экран сотрудника» в окне программы на компьютере сотрудника (screen.go — сервер):
//   - qoldauScreen() — снимок всего экрана (всех мониторов) в JPEG, не шире 1600 точек;
//   - qoldauInput(events) — выполнить нажатия и клавиши директора, как будто нажали мышью
//     и клавиатурой этого компьютера.
// Страница вызывает их, только пока сервер говорит, что директор смотрит экран (web/screen.js).

import (
	"bytes"
	"encoding/base64"
	"errors"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/image/draw"
)

var (
	procScrSendInput = user32.NewProc("SendInput")
	procScrCursorPos = user32.NewProc("GetCursorPos")
)

const (
	smXVirtual, smYVirtual, smCXVirtual, smCYVirtual = 76, 77, 78, 79
	scrMaxW                                          = 1600 // ширина снимка для директора
)

type scrShot struct {
	Data string `json:"data,omitempty"` // JPEG в base64
	W    int    `json:"w"`              // размер всего экрана в точках
	H    int    `json:"h"`
	Same bool   `json:"same,omitempty"` // экран не менялся с прошлого снимка
	Err  string `json:"err,omitempty"`
}

var scrLast struct {
	sync.Mutex
	hash uint64
	at   time.Time
}

func bindScreen(w webview2.WebView) {
	w.Bind("qoldauScreen", func() scrShot {
		s, err := captureScreen()
		if err != nil {
			return scrShot{Err: err.Error()}
		}
		return s
	})
	w.Bind("qoldauInput", func(evs []scrEvent) string {
		if err := scrInject(evs); err != nil {
			return err.Error()
		}
		return ""
	})
}

// virtualScreen: прямоугольник всех мониторов в точках экрана.
func virtualScreen() (x, y, w, h int32) {
	m := func(i uintptr) int32 { r, _, _ := procSysMetrics.Call(i); return int32(r) }
	return m(smXVirtual), m(smYVirtual), m(smCXVirtual), m(smCYVirtual)
}

func captureScreen() (scrShot, error) {
	vx, vy, w, h := virtualScreen()
	if w <= 0 || h <= 0 || w > 20000 || h > 20000 {
		return scrShot{}, errors.New("экран недоступен")
	}
	scr, _, _ := procGetDC.Call(0)
	if scr == 0 {
		return scrShot{}, errors.New("экран недоступен")
	}
	defer procReleaseDC.Call(0, scr)
	mem, _, _ := procCreateCDC.Call(scr)
	if mem == 0 {
		return scrShot{}, errors.New("нет памяти для снимка")
	}
	defer procDeleteDC.Call(mem)
	bi := bmpInfoHeader{Size: 40, Width: w, Height: -h, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSec.Call(scr, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return scrShot{}, errors.New("нет памяти для снимка")
	}
	defer procDeleteObj.Call(bmp)
	old, _, _ := procSelectObj.Call(mem, bmp)
	const srcCopy, captureBlt = 0x00CC0020, 0x40000000
	ok, _, _ := procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), scr, uintptr(vx), uintptr(vy), srcCopy|captureBlt)
	procGdiFlush.Call()
	defer procSelectObj.Call(mem, old)
	if ok == 0 {
		return scrShot{}, errors.New("снимок не получился (компьютер заблокирован?)")
	}
	buf := unsafe.Slice((*byte)(bits), int(w)*int(h)*4)
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	for i := 0; i+3 < len(buf); i += 4 { // BGRA → RGBA
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = buf[i+2], buf[i+1], buf[i], 255
	}
	// где сейчас мышь сотрудника: рисуем кружок (сам курсор на снимок не попадает)
	var cp winPoint
	if r, _, _ := procScrCursorPos.Call(uintptr(unsafe.Pointer(&cp))); r != 0 {
		drawCursor(img, int(cp.X-vx), int(cp.Y-vy))
	}
	return encodeShot(img)
}

// encodeShot уменьшает снимок до scrMaxW по ширине и сжимает в JPEG. Тот же экран, что в прошлый раз
// (меньше 5 секунд назад), не отправляется заново: Same.
func encodeShot(img *image.RGBA) (scrShot, error) {
	b := img.Bounds()
	out := image.Image(img)
	if b.Dx() > scrMaxW {
		dh := b.Dy() * scrMaxW / b.Dx()
		small := image.NewRGBA(image.Rect(0, 0, scrMaxW, dh))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), img, b, draw.Src, nil)
		out = small
	}
	pix := out.(*image.RGBA).Pix
	hs := fnv.New64a()
	for i := 0; i < len(pix); i += 64 { // каждая 16-я точка: быстро, а изменения видно
		hs.Write(pix[i : i+3])
	}
	sum := hs.Sum64()
	scrLast.Lock()
	same := sum == scrLast.hash && time.Since(scrLast.at) < 5*time.Second
	if !same {
		scrLast.hash, scrLast.at = sum, time.Now()
	}
	scrLast.Unlock()
	if same {
		return scrShot{W: b.Dx(), H: b.Dy(), Same: true}, nil
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, out, &jpeg.Options{Quality: 65}); err != nil {
		return scrShot{}, err
	}
	return scrShot{Data: base64.StdEncoding.EncodeToString(jb.Bytes()), W: b.Dx(), H: b.Dy()}, nil
}

func drawCursor(img *image.RGBA, cx, cy int) {
	red := color.RGBA{230, 40, 40, 255}
	white := color.RGBA{255, 255, 255, 255}
	for dy := -11; dy <= 11; dy++ {
		for dx := -11; dx <= 11; dx++ {
			d := dx*dx + dy*dy
			switch {
			case d >= 81 && d <= 121:
				img.SetRGBA(cx+dx, cy+dy, red)
			case d >= 64 && d < 81 || d > 121 && d <= 144:
				img.SetRGBA(cx+dx, cy+dy, white)
			}
		}
	}
}

// ---------- нажатия директора ----------

const (
	inputMouse, inputKeyboard = 0, 1

	mouseMove, mouseLeftDown, mouseLeftUp    = 0x0001, 0x0002, 0x0004
	mouseRightDown, mouseRightUp, mouseWheel = 0x0008, 0x0010, 0x0800
	mouseVirtualDesk, mouseAbsolute          = 0x4000, 0x8000
	keyExtended, keyUp, keyUnicode           = 0x0001, 0x0002, 0x0004
	vkShift, vkControl                       = 0x10, 0x11
	wheelDelta                               = 120
)

// раскладка как у INPUT в Windows: тип, затем объединение MOUSEINPUT / KEYBDINPUT
type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type keybdInput struct {
	Vk, Scan  uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
	_         [8]byte // до размера MOUSEINPUT
}

type inputMouseT struct {
	Type uint32
	Mi   mouseInput
}

type inputKeyT struct {
	Type uint32
	Ki   keybdInput
}

// особые клавиши: код и нужен ли признак «расширенной» клавиши
var scrVK = map[string][2]uint16{
	"Enter": {0x0D, 0}, "Backspace": {0x08, 0}, "Tab": {0x09, 0}, "Escape": {0x1B, 0}, " ": {0x20, 0},
	"Delete": {0x2E, 1}, "Insert": {0x2D, 1}, "Home": {0x24, 1}, "End": {0x23, 1},
	"PageUp": {0x21, 1}, "PageDown": {0x22, 1},
	"ArrowLeft": {0x25, 1}, "ArrowUp": {0x26, 1}, "ArrowRight": {0x27, 1}, "ArrowDown": {0x28, 1},
	"F1": {0x70, 0}, "F2": {0x71, 0}, "F3": {0x72, 0}, "F4": {0x73, 0}, "F5": {0x74, 0}, "F6": {0x75, 0},
	"F7": {0x76, 0}, "F8": {0x77, 0}, "F9": {0x78, 0}, "F10": {0x79, 0}, "F11": {0x7A, 0}, "F12": {0x7B, 0},
}

// scrKeyVK: код клавиши Windows для события «key» (0 — не нажимать).
func scrKeyVK(e scrEvent) (vk uint16, ext bool) {
	if k, ok := scrVK[e.Key]; ok {
		return k[0], k[1] == 1
	}
	if e.Ctrl && len(e.Key) == 1 {
		c := e.Key[0]
		switch {
		case c >= 'a' && c <= 'z':
			return uint16(c - 'a' + 'A'), false
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			return uint16(c), false
		}
	}
	return 0, false
}

// scrAbs: доля ширины или высоты (0…1) → координата для SendInput (0…65535 по всем мониторам).
func scrAbs(v float64) int32 {
	if v != v || v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	return int32(v*65535 + 0.5)
}

func sendInputs(mi []inputMouseT, ki []inputKeyT) error {
	if len(mi) > 0 {
		if n, _, err := procScrSendInput.Call(uintptr(len(mi)), uintptr(unsafe.Pointer(&mi[0])), unsafe.Sizeof(mi[0])); int(n) != len(mi) {
			return errors.New("мышь не нажалась: " + err.Error())
		}
	}
	if len(ki) > 0 {
		if n, _, err := procScrSendInput.Call(uintptr(len(ki)), uintptr(unsafe.Pointer(&ki[0])), unsafe.Sizeof(ki[0])); int(n) != len(ki) {
			return errors.New("клавиша не нажалась: " + err.Error())
		}
	}
	return nil
}

func mouseAt(x, y float64, flags uint32, data uint32) inputMouseT {
	return inputMouseT{Type: inputMouse, Mi: mouseInput{Dx: scrAbs(x), Dy: scrAbs(y), MouseData: data, Flags: flags | mouseMove | mouseAbsolute | mouseVirtualDesk}}
}

func keyEv(vk, scan uint16, flags uint32) inputKeyT {
	return inputKeyT{Type: inputKeyboard, Ki: keybdInput{Vk: vk, Scan: scan, Flags: flags}}
}

// scrInject выполняет действия директора по порядку.
func scrInject(evs []scrEvent) error {
	for _, e := range evs {
		if !scrClean(&e) {
			continue
		}
		down, up := uint32(mouseLeftDown), uint32(mouseLeftUp)
		if e.B == 2 {
			down, up = mouseRightDown, mouseRightUp
		}
		var err error
		switch e.T {
		case "move":
			err = sendInputs([]inputMouseT{mouseAt(e.X, e.Y, 0, 0)}, nil)
		case "click":
			err = sendInputs([]inputMouseT{mouseAt(e.X, e.Y, 0, 0), mouseAt(e.X, e.Y, down, 0), mouseAt(e.X, e.Y, up, 0)}, nil)
		case "dbl":
			err = sendInputs([]inputMouseT{mouseAt(e.X, e.Y, 0, 0), mouseAt(e.X, e.Y, down, 0), mouseAt(e.X, e.Y, up, 0), mouseAt(e.X, e.Y, down, 0), mouseAt(e.X, e.Y, up, 0)}, nil)
		case "down":
			err = sendInputs([]inputMouseT{mouseAt(e.X, e.Y, down, 0)}, nil)
		case "up":
			err = sendInputs([]inputMouseT{mouseAt(e.X, e.Y, up, 0)}, nil)
		case "wheel":
			// у браузера «плюс» — вниз, у Windows «плюс» — вверх
			err = sendInputs([]inputMouseT{mouseAt(e.X, e.Y, mouseWheel, uint32(int32(-e.D*wheelDelta)))}, nil)
		case "text":
			var ks []inputKeyT
			for _, u := range utf16.Encode([]rune(e.Text)) {
				if u == '\n' { // перевод строки — Shift+Enter (в WhatsApp обычный Enter отправляет сообщение)
					ks = append(ks, keyEv(vkShift, 0, 0), keyEv(0x0D, 0, 0), keyEv(0x0D, 0, keyUp), keyEv(vkShift, 0, keyUp))
					continue
				}
				ks = append(ks, keyEv(0, u, keyUnicode), keyEv(0, u, keyUnicode|keyUp))
			}
			err = sendInputs(nil, ks)
		case "key":
			vk, ext := scrKeyVK(e)
			if vk == 0 {
				continue
			}
			var f uint32
			if ext {
				f = keyExtended
			}
			var ks []inputKeyT
			if e.Ctrl {
				ks = append(ks, keyEv(vkControl, 0, 0))
			}
			if e.Shift {
				ks = append(ks, keyEv(vkShift, 0, 0))
			}
			ks = append(ks, keyEv(vk, 0, f), keyEv(vk, 0, f|keyUp))
			if e.Shift {
				ks = append(ks, keyEv(vkShift, 0, keyUp))
			}
			if e.Ctrl {
				ks = append(ks, keyEv(vkControl, 0, keyUp))
			}
			err = sendInputs(nil, ks)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
