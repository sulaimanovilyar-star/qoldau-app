package main

import "golang.org/x/sys/windows"

// diskFree: свободное место на диске, где лежит path (байт).
func diskFree(path string) (int64, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	var free, total, totalFree uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree) != nil {
		return 0, false
	}
	return int64(free), true
}
