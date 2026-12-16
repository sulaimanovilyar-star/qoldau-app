package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestPlaceExe: новая программа сотрудника встаёт на место прежней, даже если прежнюю нельзя
// перезаписать (открытое окно; здесь — файл «только чтение»: Windows его тоже не даёт заменить, но даёт
// переименовать). Отодвинутая копия убирается при следующей установке, временных файлов не остаётся.
func TestPlaceExe(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "Qoldau-setup.exe"), filepath.Join(dir, "Programs", "Qoldau", "Qoldau.exe")
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(src, []byte("новая"), 0o644)
	read := func() string {
		b, _ := os.ReadFile(dst)
		return string(b)
	}
	if err := placeExe(src, dst); err != nil || read() != "новая" {
		t.Fatalf("на пустое место: %v %q", err, read())
	}
	os.WriteFile(dst, []byte("старая"), 0o644)
	os.Chmod(dst, 0o444) // как открытое окно: заменить нельзя, переименовать можно
	if err := placeExe(src, dst); err != nil || read() != "новая" {
		t.Fatalf("прежняя занята: %v %q", err, read())
	}
	old, _ := filepath.Glob(dst + ".old-*")
	if runtime.GOOS == "windows" && len(old) != 1 {
		t.Errorf("прежняя программа должна быть отодвинута в сторону: %v", old)
	}
	if _, err := os.Stat(dst + ".tmp"); err == nil {
		t.Error("остался временный файл")
	}
	// следующая установка (или обновление окна) убирает отодвинутую копию
	if err := placeExe(src, dst); err != nil || read() != "новая" {
		t.Fatalf("повторная установка: %v %q", err, read())
	}
	if old, _ := filepath.Glob(dst + ".old-*"); len(old) != 0 {
		t.Errorf("отодвинутая копия не убрана: %v", old)
	}
}
