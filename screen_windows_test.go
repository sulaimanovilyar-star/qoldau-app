//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"runtime"
	"testing"
	"unsafe"
)

// Раскладка нажатий должна совпадать с INPUT в Windows, иначе SendInput ничего не нажмёт.
// Сами нажатия здесь не выполняются: это двигало бы мышь и печатало на этом компьютере.
func TestScreenInputLayout(t *testing.T) {
	m, k := unsafe.Sizeof(inputMouseT{}), unsafe.Sizeof(inputKeyT{})
	if m != k {
		t.Fatalf("размер нажатия мыши %d, клавиши %d — должны совпадать", m, k)
	}
	want := uintptr(40) // INPUT на 64-битной Windows
	if runtime.GOARCH == "386" {
		want = 28
	}
	if m != want {
		t.Fatalf("размер INPUT %d, у Windows %d", m, want)
	}
	if off := unsafe.Offsetof(inputMouseT{}.Mi); off != unsafe.Sizeof(uintptr(0)) {
		t.Fatalf("данные мыши начинаются с %d", off)
	}
}

func TestScreenKeysAndCoords(t *testing.T) {
	for _, c := range []struct {
		e   scrEvent
		vk  uint16
		ext bool
	}{
		{scrEvent{Key: "Enter"}, 0x0D, false},
		{scrEvent{Key: "ArrowLeft"}, 0x25, true},
		{scrEvent{Key: "Delete"}, 0x2E, true},
		{scrEvent{Key: "c", Ctrl: true}, 'C', false},
		{scrEvent{Key: "V", Ctrl: true}, 'V', false},
		{scrEvent{Key: "1", Ctrl: true}, '1', false},
		{scrEvent{Key: "c"}, 0, false}, // буква без Ctrl — только текстом
		{scrEvent{Key: "Meta", Ctrl: true}, 0, false},
	} {
		vk, ext := scrKeyVK(c.e)
		if vk != c.vk || ext != c.ext {
			t.Errorf("%+v: клавиша %#x ext=%v, ждали %#x ext=%v", c.e, vk, ext, c.vk, c.ext)
		}
	}
	for v, want := range map[float64]int32{0: 0, 1: 65535, 0.5: 32768, -3: 0, 7: 65535} {
		if got := scrAbs(v); got != want {
			t.Errorf("scrAbs(%v) = %d, ждали %d", v, got, want)
		}
	}
	if scrAbs(math.NaN()) != 0 {
		t.Error("NaN должен стать 0")
	}
}

// Снимок: уменьшается до 1600 точек по ширине, сжимается в JPEG; тот же экран второй раз не отправляется.
func TestScreenEncode(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3200, 1800))
	for y := 0; y < 1800; y += 7 {
		for x := 0; x < 3200; x += 5 {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	drawCursor(img, 3199, 0) // у края: не падает
	s, err := encodeShot(img)
	if err != nil || s.Data == "" || s.W != 3200 || s.H != 1800 {
		t.Fatalf("снимок: %v %+v", err, s.W)
	}
	b, _ := base64.StdEncoding.DecodeString(s.Data)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != 1600 || cfg.Height != 900 {
		t.Fatalf("JPEG %dx%d (%v), ждали 1600x900", cfg.Width, cfg.Height, err)
	}
	if again, _ := encodeShot(img); !again.Same || again.Data != "" {
		t.Fatal("тот же экран отправился заново")
	}
	img.SetRGBA(0, 0, color.RGBA{1, 2, 3, 255})
	for x := 0; x < 3200; x++ {
		img.SetRGBA(x, 900, color.RGBA{255, 0, 0, 255})
	}
	if changed, _ := encodeShot(img); changed.Same || changed.Data == "" {
		t.Fatal("изменившийся экран не отправился")
	}
}
