//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Снимок окна программы для кнопки «Ошибка»: то, что сейчас видно в окне, точно как на экране.
// Окно на переднем плане (сотрудник только что нажал кнопку), поэтому копируем его место с экрана.

var (
	gdi32             = windows.NewLazySystemDLL("gdi32.dll")
	procGetDC         = user32.NewProc("GetDC")
	procReleaseDC     = user32.NewProc("ReleaseDC")
	procGetClientRect = user32.NewProc("GetClientRect")
	procClientToScr   = user32.NewProc("ClientToScreen")
	procCreateCDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSec  = gdi32.NewProc("CreateDIBSection")
	procGdiFlush      = gdi32.NewProc("GdiFlush")
	procSelectObj     = gdi32.NewProc("SelectObject")
	procBitBlt        = gdi32.NewProc("BitBlt")
	procDeleteObj     = gdi32.NewProc("DeleteObject")
	procDeleteDC      = gdi32.NewProc("DeleteDC")
)

type winRect struct{ L, T, R, B int32 }
type winPoint struct{ X, Y int32 }

type bmpInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
	Colors        [4]byte // место под таблицу цветов (для 32 бит не нужна)
}

// captureWindowPNG: снимок клиентской части окна hwnd в виде data:image/png;base64,…
func captureWindowPNG(hwnd uintptr) (string, error) {
	var rc winRect
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return "", errors.New("окно не найдено")
	}
	w, h := rc.R-rc.L, rc.B-rc.T
	if w <= 0 || h <= 0 || w > 16000 || h > 16000 {
		return "", errors.New("окно свёрнуто")
	}
	var p winPoint
	procClientToScr.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	scr, _, _ := procGetDC.Call(0)
	if scr == 0 {
		return "", errors.New("экран недоступен")
	}
	defer procReleaseDC.Call(0, scr)
	mem, _, _ := procCreateCDC.Call(scr)
	if mem == 0 {
		return "", errors.New("нет памяти для снимка")
	}
	defer procDeleteDC.Call(mem)
	// картинка-буфер в памяти, строки сверху вниз (-h), 32 бита на точку: пиксели читаем прямо из неё
	bi := bmpInfoHeader{Size: 40, Width: w, Height: -h, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer // адрес пикселей пишет Windows
	bmp, _, _ := procCreateDIBSec.Call(scr, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return "", errors.New("нет памяти для снимка")
	}
	defer procDeleteObj.Call(bmp)
	old, _, _ := procSelectObj.Call(mem, bmp)
	const srcCopy, captureBlt = 0x00CC0020, 0x40000000
	ok, _, _ := procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), scr, uintptr(p.X), uintptr(p.Y), srcCopy|captureBlt)
	procGdiFlush.Call()
	defer procSelectObj.Call(mem, old)
	if ok == 0 {
		return "", errors.New("снимок не получился")
	}
	buf := unsafe.Slice((*byte)(bits), int(w)*int(h)*4)
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	for i := 0; i+3 < len(buf); i += 4 { // BGRA → RGBA
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = buf[i+2], buf[i+1], buf[i], 255
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
