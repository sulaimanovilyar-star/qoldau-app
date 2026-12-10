//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// Запреты пишутся прямо в файл настроек учётки (копия шаблона Windows, как у новой учётки «Сотрудник»):
// значения на месте, ветки с запретами сотрудник только читает, старый файл и журналы отложены,
// снятие блокировки убирает значения. Прав администратора не нужно.
func TestKioskHiveFile(t *testing.T) {
	if procOROpenHive.Find() != nil {
		t.Skip("нет offreg.dll")
	}
	tmpl := defaultUserHive()
	if !fileExists(tmpl) {
		t.Skip("нет шаблона учётки " + tmpl)
	}
	dir := t.TempDir()
	hive := filepath.Join(dir, "NTUSER.DAT")
	if err := copyFile(tmpl, hive); err != nil {
		t.Skip("шаблон не читается: ", err)
	}
	os.WriteFile(filepath.Join(dir, "ntuser.dat.LOG1"), []byte("old log"), 0o644)
	os.WriteFile(filepath.Join(dir, "ntuser.ini"), []byte("keep"), 0o644)

	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := tu.User.Sid.String()
	exe := `C:\Program Files\Qoldau\qoldau.exe`
	if err := editHiveFile(hive, func(ed regEditor) error { return applyKioskPolicies(ed, true, exe, sid) }); err != nil {
		t.Fatal(err)
	}
	if v, err := readHiveValue(hive, polSystem, "Shell"); err != nil || v != `"`+exe+`" kiosk` {
		t.Fatalf("оболочка: %q %v", v, err)
	}
	if v, err := readHiveValue(hive, polExplorer+`\RestrictRun`, "1"); err != nil || v != "qoldau.exe" {
		t.Fatalf("список разрешённых программ: %q %v", v, err)
	}
	if v, err := readHiveValue(hive, `Software\Policies\Microsoft\Windows\System`, "DisableCMD"); err != nil || v != "1" {
		t.Fatalf("командная строка: %q %v", v, err)
	}
	for _, k := range []string{`Software\Microsoft\Windows\CurrentVersion\Policies`, polSystem, polExplorer + `\RestrictRun`, polRemovable + kioskNoWrite[0]} {
		s, err := readHiveSDDL(hive, k)
		if err != nil {
			t.Fatal(k, err)
		}
		if !strings.Contains(s, "(A;CI;KR;;;"+sid+")") || strings.Contains(s, "KA;;;"+sid) || !strings.Contains(s, "D:P") {
			t.Fatalf("права на %s: %s", k, s)
		}
	}
	// старый файл и журнал отложены, ntuser.ini не тронут
	ents, _ := os.ReadDir(dir)
	var old, logOld bool
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, "NTUSER.DAT.qoldau-old-") {
			old = true
		}
		if strings.HasPrefix(n, "ntuser.dat.LOG1.qoldau-old-") {
			logOld = true
		}
	}
	if !old || !logOld || !fileExists(filepath.Join(dir, "ntuser.ini")) || fileExists(filepath.Join(dir, "ntuser.dat.LOG1")) {
		t.Fatalf("старые файлы: %v", ents)
	}
	b, _ := os.ReadFile(hive)
	if len(b) < 512 || string(b[:4]) != "regf" {
		t.Fatal("новый файл настроек не похож на файл реестра")
	}
	t.Logf("%s; номера журнала: %q", hiveFiles(dir), b[0xA4:0xA8])

	// снятие блокировки
	if err := editHiveFile(hive, func(ed regEditor) error { return applyKioskPolicies(ed, false, "", sid) }); err != nil {
		t.Fatal(err)
	}
	if _, err := readHiveValue(hive, polSystem, "Shell"); err == nil {
		t.Fatal("оболочка должна быть убрана")
	}
	if _, err := readHiveValue(hive, polExplorer+`\RestrictRun`, "1"); err == nil {
		t.Fatal("список разрешённых программ должен быть убран")
	}
}
