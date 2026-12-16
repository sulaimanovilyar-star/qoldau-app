package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestOldClientFiles: после установки новой версии у сотрудника удаляется всё от старой: отодвинутая
// программа, недописанная копия, скачанные обновления, файл установки из временной папки, старые
// установочные файлы в «Загрузках» и на рабочем столе. Остаются: сама программа, запущенный сейчас файл,
// установочный файл новее этой версии, чужие файлы и ярлык.
func TestOldClientFiles(t *testing.T) {
	root := t.TempDir()
	mk := func(rel string) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	d := clientDirs{
		Programs: filepath.Join(root, "Programs", "Qoldau"),
		Update:   filepath.Join(root, "Qoldau", "update"),
		Temp:     filepath.Join(root, "Temp"),
		User:     []string{filepath.Join(root, "Downloads"), filepath.Join(root, "Desktop")},
	}
	want := []string{
		mk("Programs/Qoldau/Qoldau.exe.old-20261216-101500.123"),
		mk("Programs/Qoldau/Qoldau.exe.tmp"),
		mk("Qoldau/update/Qoldau-1765870000.exe"),
		mk("Qoldau/update/Qoldau-1765870000.exe.sig"),
		mk("Temp/Qoldau-setup.exe"),
		mk("Downloads/Qoldau-1.3.2.exe"),
		mk("Downloads/Qoldau-1.19.11 (1).exe"), // та же версия, вторая загрузка браузером
		mk("Desktop/Qoldau-1.5.0-test.exe"),
	}
	keep := []string{
		mk("Programs/Qoldau/Qoldau.exe"),
		mk("Downloads/Qoldau-1.20.0.exe"), // новее этой версии: её ещё будут ставить
		mk("Downloads/Qoldau-1.4.0.exe"),  // не программа Qoldau
		mk("Downloads/Qoldau-1.2.0.exe.txt"),
		mk("Downloads/Qoldau-отчёт.exe"),
		mk("Temp/Qoldau-setup-chuzhoy.exe"), // не программа Qoldau
		mk("Desktop/Qoldau.lnk"),
	}
	running := mk("Qoldau/update/Qoldau-1765879999.exe") // запущенная сейчас программа
	ours := func(p string) bool { return !strings.Contains(p, "1.4.0") && !strings.Contains(p, "chuzhoy") }
	got := oldClientFiles(d, running, "1.19.11", ours)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("удаляется:\n%s\n\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, p := range append(keep, running) {
		for _, g := range got {
			if g == p {
				t.Errorf("удаляется то, что должно остаться: %s", p)
			}
		}
	}
}

// TestIsQoldauExe: программа Qoldau узнаётся по сведениям о сборке внутри файла, без запуска.
func TestIsQoldauExe(t *testing.T) {
	self, err := os.Executable() // тестовая сборка этого же модуля
	if err != nil {
		t.Skip(err)
	}
	if !isQoldauExe(self) {
		t.Errorf("сборка Qoldau не узнана: %s", self)
	}
	other := filepath.Join(t.TempDir(), "Qoldau-1.0.0.exe")
	os.WriteFile(other, []byte("MZ не программа"), 0o644)
	if isQoldauExe(other) {
		t.Error("чужой файл принят за программу Qoldau")
	}
}
