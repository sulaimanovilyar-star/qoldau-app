//go:build windows

package main

import (
	"strings"
	"testing"
)

// Снимок окна для кнопки «Ошибка»: берём окно рабочего стола (без экрана, например в службе, — пропуск).
func TestCaptureWindowPNG(t *testing.T) {
	desk, _, _ := user32.NewProc("GetDesktopWindow").Call()
	s, err := captureWindowPNG(desk)
	if err != nil {
		t.Skip("нет экрана: ", err)
	}
	if !strings.HasPrefix(s, "data:image/png;base64,iVBOR") || len(s) < 1000 {
		t.Fatalf("не похоже на PNG: %.60s… (%d)", s, len(s))
	}
}
