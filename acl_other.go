//go:build !windows

package main

// inheritACL: права файлов Windows; на других системах переименованный файл и так получает обычные права.
func inheritACL(path string) error { return nil }
