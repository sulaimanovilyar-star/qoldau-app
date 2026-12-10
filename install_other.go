//go:build !windows

package main

import (
	"fmt"
	"time"
)

// На других системах нет ни установки службой, ни окна приложения: qoldau просто запускает сервер.
func launcher() bool { return false }

func cmdInstall() { fmt.Println("Установка службой есть только в Windows.") }

func attachConsole(alloc bool) {}

func cmdApp(args []string) {
	fmt.Println("Окно приложения есть только в Windows.")
}

func cmdKiosk() {
	fmt.Println("Блокировка компьютера есть только в Windows.")
}

func cmdKioskSet(on bool) { cmdKiosk() }

func cmdRenewClient() { cmdApp(nil) }

func cmdFind(args []string) {
	for _, u := range discoverServers(discoverPort, 2*time.Second) {
		fmt.Println(u)
	}
}

func cmdConnect(args []string) { cmdApp(args) }

func cmdRemoveServer(args []string) {
	fmt.Println("Убрать службу можно только в Windows.")
}
