//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// Запреты для учётки «Сотрудник»: вместо рабочего стола — Qoldau, запускать можно только qoldau.exe,
// запись на флешки, диски и телефоны закрыта.
func TestKioskPolicies(t *testing.T) {
	exe := `C:\Program Files\Qoldau\qoldau.exe`
	got := map[string]regVal{}
	for _, v := range kioskPolicies(exe) {
		got[v.key+`|`+v.name] = v
	}
	if v := got[polSystem+`|Shell`]; v.str != `"C:\Program Files\Qoldau\qoldau.exe" kiosk` {
		t.Fatalf("оболочка: %q", v.str)
	}
	for _, n := range []string{"DisableTaskMgr", "DisableRegistryTools", "DisableChangePassword"} {
		if got[polSystem+`|`+n].num != 1 {
			t.Fatalf("нет запрета %s", n)
		}
	}
	if got[polExplorer+`|RestrictRun`].num != 1 || got[polExplorer+`\RestrictRun|1`].str != "qoldau.exe" {
		t.Fatal("запускать можно только qoldau.exe")
	}
	if got[`Software\Policies\Microsoft\Windows\System|DisableCMD`].num != 1 {
		t.Fatal("командная строка должна быть закрыта")
	}
	n := 0
	for k, v := range got {
		if strings.HasPrefix(k, polRemovable) && v.name == "Deny_Write" && v.num == 1 {
			n++
		}
	}
	if n != len(kioskNoWrite) || n < 4 {
		t.Fatalf("запрет записи на устройства: %d из %d", n, len(kioskNoWrite))
	}
}

// Права на ветки с запретами: администраторы и система — всё, сотрудник — только чтение.
func TestKioskSDDL(t *testing.T) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := tu.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString(kioskSDDL(sid))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := sd.DACL(); err != nil {
		t.Fatal(err)
	}
	s := sd.String()
	for _, want := range []string{"O:BA", "D:P", "(A;CI;KR;;;" + sid + ")", ";;;SY)", ";;;BA)"} {
		if !strings.Contains(s, want) {
			t.Fatalf("в правах нет %q: %s", want, s)
		}
	}
	if strings.Contains(s, "KA;;;"+sid) {
		t.Fatal("сотрудник не должен менять запреты")
	}
}

// Адрес сервера: сначала свой у пользователя, иначе общий для компьютера (его пишет блокировка).
func TestLoadClientMachineFallback(t *testing.T) {
	pf, app := t.TempDir(), t.TempDir()
	t.Setenv("ProgramW6432", pf)
	t.Setenv("APPDATA", app)
	if loadClient().Server != "" {
		t.Fatal("адреса ещё нет")
	}
	os.MkdirAll(filepath.Join(pf, "Qoldau"), 0o755)
	os.WriteFile(filepath.Join(pf, "Qoldau", "client.json"), []byte(`{"server":"http://192.168.0.96:8080"}`), 0o644)
	if s := loadClient().Server; s != "http://192.168.0.96:8080" {
		t.Fatalf("общий адрес не прочитан: %q", s)
	}
	saveClient(clientConfig{Server: "http://10.0.0.5:8080"})
	if s := loadClient().Server; s != "http://10.0.0.5:8080" {
		t.Fatalf("свой адрес пользователя важнее общего: %q", s)
	}
	saveKioskState(true)
	if !loadKioskState().Locked {
		t.Fatal("отметка о блокировке не сохранилась")
	}
}

// Ход блокировки пишется и в окно, и в файл kiosk-log.txt (его можно прислать при ошибке).
func TestKioskLog(t *testing.T) {
	pf := t.TempDir()
	t.Setenv("ProgramW6432", pf)
	finish := teeToLog()
	fmt.Println("Создаю учётку Windows «Сотрудник»...")
	finish()
	finish() // второй вызов ничего не ломает
	b, err := os.ReadFile(filepath.Join(pf, "Qoldau", "kiosk-log.txt"))
	if err != nil || !strings.Contains(string(b), "Создаю учётку Windows «Сотрудник»") || !strings.Contains(string(b), "Qoldau "+Version) {
		t.Fatalf("в журнале блокировки нет хода работы: %q %v", b, err)
	}
}
