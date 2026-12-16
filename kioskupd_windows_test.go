//go:build windows

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kioskTestKey: свой ключ подписи на время теста (настоящего закрытого ключа в тестах нет).
func kioskTestKey(t *testing.T) func([]byte) []byte {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	oldKey, oldVer, oldExeVer, oldStart := updatePublicKey, Version, exeVersion, kioskStart
	updatePublicKey = base64.StdEncoding.EncodeToString(pub)
	Version = "1.19.9"
	t.Cleanup(func() {
		updatePublicKey, Version, exeVersion, kioskStart = oldKey, oldVer, oldExeVer, oldStart
		kioskHandOffFailed = map[string]bool{}
	})
	t.Setenv("LOCALAPPDATA", t.TempDir())
	return func(b []byte) []byte { return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b))) }
}

// TestKioskHandOff: программа заблокированного компьютера передаёт работу только проверенной новой версии.
func TestKioskHandOff(t *testing.T) {
	sign := kioskTestKey(t)
	ver := "1.20.0"
	exeVersion = func(string) string { return ver }
	var started []string
	starts := true
	kioskStart = func(exe string) bool { started = append(started, exe); return starts }
	exe := kioskLocalExe()
	os.MkdirAll(filepath.Dir(exe), 0o755)
	data := []byte("новая программа")

	if kioskHandOff() {
		t.Fatal("файла нет, а работа передана")
	}
	os.WriteFile(exe, data, 0o644)
	os.WriteFile(exe+".sig", sign([]byte("другая программа")), 0o644)
	if kioskHandOff() {
		t.Fatal("подпись от другой программы, а работа передана")
	}
	os.Remove(exe + ".sig")
	if kioskHandOff() {
		t.Fatal("подписи нет, а работа передана")
	}
	os.WriteFile(exe+".sig", sign(data), 0o644)
	ver = "1.19.9"
	if kioskHandOff() {
		t.Fatal("версия не новее, а работа передана")
	}
	ver = "1.19.3"
	if kioskHandOff() {
		t.Fatal("версия старее (откат), а работа передана")
	}
	if len(started) != 0 {
		t.Fatalf("что-то запущено без права: %v", started)
	}
	ver = "1.20.0"
	if !kioskHandOff() || len(started) != 1 || started[0] != exe {
		t.Fatalf("проверенная новая версия не запущена: %v", started)
	}
	// новая версия закрылась сразу после запуска — второй раз её не запускаем, работает своё окно
	ver, starts = "1.20.1", false
	if kioskHandOff() || kioskHandOff() || len(started) != 2 {
		t.Fatalf("упавшую версию запускают снова: %v", started)
	}
}

// TestOpenLockedBlocksSwap: пока программа открыта для проверки и запуска, подменить её нельзя.
func TestOpenLockedBlocksSwap(t *testing.T) {
	p := filepath.Join(t.TempDir(), "qoldau.exe")
	os.WriteFile(p, []byte("проверенная"), 0o644)
	f, err := openLocked(p)
	if err != nil {
		t.Fatal(err)
	}
	if os.WriteFile(p, []byte("подмена"), 0o644) == nil {
		t.Error("файл перезаписан, пока он открыт для проверки")
	}
	if os.Rename(p, p+".x") == nil {
		t.Error("файл переименован, пока он открыт для проверки")
	}
	if os.Remove(p) == nil {
		t.Error("файл удалён, пока он открыт для проверки")
	}
	if b, _ := os.ReadFile(p); string(b) != "проверенная" {
		t.Errorf("содержимое изменилось: %q", b)
	}
	f.Close()
	if err := os.Rename(p, p+".x"); err != nil {
		t.Errorf("после проверки файл не переименовать: %v", err)
	}
}

// TestPrepareKioskRenew: окно заблокированного компьютера скачивает новую программу с подписью в папку
// учётки; неверная подпись или не новая версия ничего не меняют.
func TestPrepareKioskRenew(t *testing.T) {
	sign := kioskTestKey(t)
	exeVersion = func(string) string { return "1.20.0" }
	data, sig := []byte("новая программа 1.20.0"), []byte{}
	sig = sign(data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/qoldau.exe":
			w.Write(data)
		case "/qoldau.exe.sig":
			w.Write(sig)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	find := func() string { return srv.URL }
	exe := kioskLocalExe()
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, []byte("прежняя версия"), 0o644) // прежняя скачанная версия откладывается
	if _, err := prepareKioskRenew(find); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, data) || verifySignature(exe, exe+".sig") != nil {
		t.Fatalf("новая версия не на месте или без подписи: %q", got)
	}
	// сервер отдал чужую подпись — программа в папке учётки не меняется
	data, sig = []byte("подмена"), sign([]byte("что-то другое"))
	if _, err := prepareKioskRenew(find); err == nil || !strings.Contains(err.Error(), "подпись") {
		t.Errorf("неверная подпись, а обновление прошло: %v", err)
	}
	// на сервере не новее этой программы
	data, sig = []byte("та же"), sign([]byte("та же"))
	exeVersion = func(string) string { return "1.19.9" }
	if _, err := prepareKioskRenew(find); err == nil {
		t.Error("версия на сервере не новее, а обновление прошло")
	}
	if got, _ := os.ReadFile(exe); string(got) != "новая программа 1.20.0" {
		t.Errorf("после отказов программа в папке учётки изменилась: %q", got)
	}
	if l, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "new-*")); len(l) != 0 {
		t.Errorf("остались недокачанные файлы: %v", l)
	}
}

// TestKioskOld: обычное окно на заблокированном компьютере узнаёт, что программа учётки «Сотрудник» старше
// 1.19.9 и сама не обновится, и страница предлагает её обновить. Без блокировки и с новой программой — нет.
func TestKioskOld(t *testing.T) {
	oldExeVer := exeVersion
	reset := func() {
		kioskOld.Lock()
		kioskOld.done, kioskOld.old = false, false
		kioskOld.Unlock()
	}
	t.Cleanup(func() { exeVersion = oldExeVer; reset() })
	pf := t.TempDir()
	t.Setenv("ProgramW6432", pf)
	var asked []string
	ver := "1.19.4"
	exeVersion = func(p string) string { asked = append(asked, p); return ver }

	reset()
	if s := kioskInfo(); !s.Checking || s.Old {
		t.Fatalf("до проверки окно должно сказать «ещё проверяю»: %+v", s)
	}
	checkKioskOld()
	if s := kioskInfo(); s.Checking || s.Locked || s.Old || len(asked) != 0 {
		t.Fatalf("без блокировки программу не спрашиваем и обновить не предлагаем: %+v %v", s, asked)
	}
	os.MkdirAll(kioskDir(), 0o755)
	saveKioskState(true)
	for _, c := range []struct {
		ver string
		old bool
	}{{"1.19.4", true}, {"1.3.0", true}, {"1.19.8", true}, {"", true}, {"1.19.9", false}, {"1.19.12", false}, {"1.20.0", false}} {
		ver = c.ver
		checkKioskOld()
		if s := kioskInfo(); !s.Locked || s.Old != c.old || s.Checking {
			t.Fatalf("программа %q: %+v, ждали old=%v", c.ver, s, c.old)
		}
	}
	if want := filepath.Join(pf, "Qoldau", "qoldau.exe"); len(asked) == 0 || asked[0] != want {
		t.Fatalf("спросили не ту программу: %v", asked)
	}
	// в kiosk.json пишутся только блокировка и время
	if b, _ := os.ReadFile(kioskStatePath()); strings.Contains(string(b), "old") || strings.Contains(string(b), "checking") {
		t.Fatalf("лишнее в kiosk.json: %s", b)
	}
	saveKioskState(false)
	checkKioskOld()
	if s := kioskInfo(); s.Locked || s.Old {
		t.Fatalf("блокировку сняли — обновлять нечего: %+v", s)
	}
}
