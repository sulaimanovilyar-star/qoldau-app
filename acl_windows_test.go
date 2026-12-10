//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// sidsOf: чьи разрешения записаны в правах файла.
func sidsOf(t *testing.T, p string) map[string]bool {
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatal("нет DACL", err)
	}
	out := map[string]bool{}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) == nil {
			out[(*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()] = true
		}
	}
	return out
}

// Программа, перенесённая из закрытой папки (как обновление из data\updates), получает права своей новой папки.
func TestInheritACLAfterMove(t *testing.T) {
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	closed, open := filepath.Join(base, "closed"), filepath.Join(base, "open")
	os.Mkdir(closed, 0o755)
	os.Mkdir(open, 0o755)
	only, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL, AccessMode: windows.GRANT_ACCESS,
		Inheritance: windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(me.User.Sid)},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(closed, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, only, nil); err != nil {
		t.Fatal(err)
	}
	src, dst := filepath.Join(closed, "qoldau.new.exe"), filepath.Join(open, "qoldau.exe")
	os.WriteFile(src, []byte("x"), 0o644)
	if err := os.Rename(src, dst); err != nil {
		t.Fatal(err)
	}
	system := "S-1-5-18"
	if !sidsOf(t, open)[system] {
		t.Skip("у временной папки нет прав SYSTEM, проверить нечем")
	}
	if sidsOf(t, dst)[system] {
		t.Fatal("ожидали, что перенесённый файл сохранит закрытые права (иначе тест ничего не проверяет)")
	}
	if err := inheritACL(dst); err != nil {
		t.Fatal(err)
	}
	if got := sidsOf(t, dst); !got[system] || !got[me.User.Sid.String()] {
		t.Fatalf("права папки не перешли к файлу: %v", got)
	}
}
