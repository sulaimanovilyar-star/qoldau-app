//go:build !windows

package main

import "fmt"

// На других системах установки службой нет: qoldau просто запускает сервер.
func launcher() bool { return false }

func cmdInstall() { fmt.Println("Установка службой есть только в Windows.") }
