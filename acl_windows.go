//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// inheritACL убирает у файла собственные права и оставляет только права его папки.
// Файл, перенесённый (а не скопированный) из закрытой папки, сохраняет её права: так обновление
// из «Настроек» клало в C:\Qoldau программу, которую обычный пользователь не мог запустить.
func inheritACL(path string) error {
	// пустой список прав (только заголовок ACL: версия 2, размер 8 байт); всё остальное Windows возьмёт от папки
	empty := [8]byte{2, 0, 8, 0, 0, 0, 0, 0}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, (*windows.ACL)(unsafe.Pointer(&empty[0])), nil)
}
