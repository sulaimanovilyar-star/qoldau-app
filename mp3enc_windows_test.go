//go:build windows

package main

import (
	"math"
	"os"
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Минута разговора сжимается средствами Windows, файл маленький и начинается как MP3.
func TestMP3Enc(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	e, err := newMP3Enc()
	if err != nil {
		t.Skip("на этом компьютере нет сжатия MP3: ", err)
	}
	t0 := time.Now()
	for s := 0; s < 60; s++ {
		l, r := make([]int16, recRate), make([]int16, recRate)
		for i := range l {
			x := float64(s*recRate+i) / recRate
			l[i] = int16(4000 * math.Sin(2*math.Pi*300*x) * (1 + math.Sin(x*3)) / 2)
			r[i] = int16(4000 * math.Sin(2*math.Pi*500*x) * (1 + math.Cos(x*2)) / 2)
		}
		if err := e.write(l, r); err != nil {
			t.Fatal(err)
		}
	}
	b, err := e.finish()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("минута: %d КБ за %v, %d байт/с", len(b)>>10, time.Since(t0), e.rate)
	if len(b) < 60*1000 || len(b) > 60*mp3MaxBytes*11/10 || !isMP3(b) {
		t.Fatalf("размер %d, начало % x", len(b), b[:min(8, len(b))])
	}
	if f := os.Getenv("ZZMP3"); f != "" {
		os.WriteFile(f, b, 0o600)
	}
}
