//go:build windows

package main

import (
	"os"
	"testing"
	"unsafe"
)

// Язык на кнопке — по номеру раскладки Windows: любой английский — ENG, незнакомый — РУС.
func TestKbLangNames(t *testing.T) {
	for hkl, want := range map[uintptr]string{0x04190419: "ru", 0x043F043F: "kk", 0x04090409: "en", 0x08090809: "en", 0xF0C00409: "en", 0x04070407: "ru", 0: "ru"} {
		if got := hklLang(hkl); got != want {
			t.Errorf("раскладка %#x: %s, ждали %s", hkl, got, want)
		}
	}
	if kbLoad("de") != 0 || kbSwitch(0, "ru") {
		t.Error("незнакомый язык или нет окна — менять нечего")
	}
	if n := unsafe.Sizeof(guiThreadInfo{}); n != 72 { // GUITHREADINFO на 64-битной Windows, иначе Windows не ответит
		t.Errorf("размер GUITHREADINFO %d", n)
	}
	_ = kbLangNow()
	// кнопки громкости на клавиатуре: шаг 4%, за края не выходит
	for _, c := range [][3]int{{50, 1, 54}, {50, 0, 46}, {98, 1, 100}, {2, 0, 0}} {
		if got := volStep(c[0], c[1] == 1); got != c[2] {
			t.Errorf("громкость %d: %d, ждали %d", c[0], got, c[2])
		}
	}
}

// Громкость читается и пишется; в тесте ставим ту же, что была: звук на этом компьютере не меняется.
func TestSoundRoundTrip(t *testing.T) {
	v, m, err := soundGet()
	if err != nil {
		t.Skip("звука на этом компьютере нет:", err)
	}
	if v < 0 || v > 100 {
		t.Fatalf("громкость %d", v)
	}
	if err := soundSet(&v, &m); err != nil {
		t.Fatal(err)
	}
	v2, m2, err := soundGet()
	if err != nil || v2 != v || m2 != m {
		t.Fatalf("было %d %v, стало %d %v (%v)", v, m, v2, m2, err)
	}
	if os.Getenv("QOLDAU_SOUND_TEST") != "" { // проверка вручную: сдвинуть на 1% и вернуть
		w := v - 1
		if v == 0 {
			w = 1
		}
		soundSet(&w, nil)
		got, _, _ := soundGet()
		soundSet(&v, &m)
		if got != w {
			t.Fatalf("просили %d, стало %d", w, got)
		}
		t.Logf("громкость %d → %d → %d", v, got, v)
	}
}
