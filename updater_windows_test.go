//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Окно Qoldau, открытое до прошлого обновления, держит qoldau.old.exe: удалить его нельзя.
// freeOldExe должна отодвинуть его, чтобы текущая версия встала на это имя (ошибка 1.3.2 «Access is denied»).
func TestFreeOldExeWhileRunning(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "qoldau.old.exe")
	if err := copyFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe"), old); err != nil {
		t.Skip("нет ping.exe:", err)
	}
	busy := exec.Command(old, "-n", "30", "127.0.0.1")
	if err := busy.Start(); err != nil {
		t.Fatal(err)
	}
	defer busy.Process.Kill()
	time.Sleep(300 * time.Millisecond)
	stale := filepath.Join(dir, "qoldau.old-1.exe")
	os.WriteFile(stale, []byte("x"), 0o644)
	cur := filepath.Join(dir, "qoldau.exe")
	os.WriteFile(cur, []byte("текущая"), 0o644)

	if os.Remove(old) == nil {
		t.Fatal("ожидали, что запущенный файл не удалить (иначе тест ничего не проверяет)")
	}
	got := freeOldExe(dir)
	if got != old {
		t.Fatalf("имя %s", got)
	}
	if err := os.Rename(cur, old); err != nil {
		t.Fatalf("текущая версия не встала на место old: %v", err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("старая отодвинутая копия не удалена")
	}
	moved, _ := filepath.Glob(filepath.Join(dir, "qoldau.old-*.exe"))
	if len(moved) != 1 {
		t.Errorf("запущенная копия должна лежать отдельно: %v", moved)
	}
}
