//go:build windows

package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// cleanOldClientLater: окно сотрудника открылось — через несколько секунд (прежняя программа и файл
// обновления успеют закрыться) убрать старые версии (clientclean.go). На компьютере директора, где стоит
// сервер, ничего не трогаем: там свои файлы и выпуски.
func cleanOldClientLater() {
	go func() {
		time.Sleep(15 * time.Second)
		if exists, _ := serviceState(); exists {
			return
		}
		self, _ := os.Executable()
		d := clientDirs{
			Programs: filepath.Dir(clientExe()),
			Update:   filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau", "update"),
			Temp:     os.TempDir(),
		}
		for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Downloads, windows.FOLDERID_Desktop} {
			if p, err := windows.KnownFolderPath(id, 0); err == nil {
				d.User = append(d.User, p)
			}
		}
		for _, p := range oldClientFiles(d, self, Version, isQoldauExe) {
			if os.Remove(p) == nil {
				log.Printf("Удалена старая версия программы Qoldau: %s", p)
			}
		}
	}()
}

// closeOldWindows: при установке окна прежней версии программы сотрудника закрываются, иначе старое окно
// осталось бы работать (а повторный запуск показывает уже открытое окно — новая версия не открылась бы).
// Закрываются только программы Qoldau из папки программы сотрудника и из папки обновлений окна.
func closeOldWindows() {
	exe := clientExe()
	upd := filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau", "update") + string(filepath.Separator)
	old := func(p string) bool {
		p = filepath.Clean(p)
		return strings.EqualFold(p, exe) || strings.HasPrefix(strings.ToLower(p), strings.ToLower(exe+".old-")) ||
			strings.HasPrefix(strings.ToLower(p), strings.ToLower(upd))
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)
	self := uint32(os.Getpid())
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	closed := 0
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == self || !strings.HasPrefix(strings.ToLower(windows.UTF16ToString(pe.ExeFile[:])), "qoldau") {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, pe.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, windows.MAX_LONG_PATH)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil && old(windows.UTF16ToString(buf[:n])) {
			if windows.TerminateProcess(h, 0) == nil {
				closed++
			}
		}
		windows.CloseHandle(h)
	}
	if closed > 0 {
		time.Sleep(1500 * time.Millisecond) // файл прежней программы освобождается не мгновенно
	}
}
