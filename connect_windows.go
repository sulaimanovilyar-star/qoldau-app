//go:build windows

package main

// Подключение компьютера сотрудника к серверу директора по строке установки (getapp.go):
// сценарий с сервера запускает «Qoldau-setup.exe connect http://192.168.0.96:8080».
// Адрес сервера известен заранее, поэтому поиск по сети не нужен и ошибиться нельзя.
//
// Если на компьютере сотрудника по ошибке стоит свой сервер Qoldau (со своей пустой базой),
// программа там открывает его, и учётки, которые создал директор, не подходят. connect
// предлагает убрать такой сервер: служба, правило брандмауэра и общий ярлык удаляются,
// а папка C:\Qoldau с его базой остаётся на месте.

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// pointsHere: адрес ведёт на этот же компьютер (строку набрали на самом сервере).
func pointsHere(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	h := p.Hostname()
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, own := range lanIPs() {
		if own == ip.String() {
			return true
		}
	}
	return false
}

func cmdConnect(args []string) {
	sharpDPI()
	u, ok := "", false
	if len(args) > 0 {
		u, ok = connectURL(args[0])
	}
	if !ok {
		warn("Неверный адрес сервера Qoldau. Возьмите строку установки у директора: «Настройки» → «Адрес программы для сотрудников».")
		return
	}
	if pointsHere(u) {
		launcher() // это сам сервер: обычный запуск (обновить или открыть)
		return
	}
	if !reachable(u) {
		warn(fmt.Sprintf("Нет связи с сервером Qoldau %s.\n\n"+
			"Проверьте, что компьютер директора включён, а этот компьютер подключён к той же сети офиса (тот же Wi-Fi), и наберите строку ещё раз.", u))
		return
	}
	self, err := os.Executable()
	if err != nil {
		warn("Не получилось запустить: " + err.Error())
		return
	}
	if exists, _ := serviceState(); exists {
		if !ask(fmt.Sprintf("На этом компьютере по ошибке стоит отдельный сервер Qoldau со своей базой. "+
			"Поэтому здесь не подходят логины и пароли, которые создаёт директор.\n\n"+
			"Убрать этот лишний сервер и подключить компьютер к программе директора (%s)?\n\n"+
			"Ничего не удаляется: его база останется в папке C:\\Qoldau\\data. "+
			"Windows попросит разрешение администратора: нажмите «Да».", u)) {
			return
		}
		code, err := runElevatedWait(self, "remove-server "+u, 2*time.Minute)
		if errors.Is(err, windows.ERROR_CANCELLED) {
			warn("Без разрешения администратора убрать лишний сервер нельзя.\n\nНаберите строку ещё раз и в окне Windows нажмите «Да».")
			return
		}
		for i := 0; i < 20; i++ { // Windows удаляет службу не мгновенно
			if exists, _ := serviceState(); !exists {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if exists, _ := serviceState(); err != nil || code != 0 || exists {
			warn("Не получилось убрать лишний сервер Qoldau. Сфотографируйте это окно и отправьте тому, кто настраивает программу.")
			return
		}
	}
	if loadClient().Server == u {
		setupClient(u) // уже подключён: только обновить программу и ярлык
		openApp(clientFind)
		return
	}
	employeeSetup(self, u)
}

// employeeSetup: компьютер сотрудника — программа и ярлык, вопрос о блокировке, окно программы.
func employeeSetup(self, server string) {
	setupClient(server)
	if ask("Заблокировать этот компьютер, чтобы сотрудник работал только в Qoldau?\n\n" +
		"Появится учётка Windows «Сотрудник» без пароля: в ней сразу открывается Qoldau на весь экран, и выйти из программы нельзя. " +
		"Windows попросит разрешение администратора этого компьютера.\n\n" +
		"Это можно сделать и позже: войти в Qoldau директором → меню с именем → «Блокировка этого компьютера».") {
		elevateArg(self, "kiosk-on "+server, "Без разрешения администратора заблокировать компьютер нельзя.\n\nЭто можно сделать позже из меню Qoldau.")
	}
	openApp(clientFind)
}

// runElevatedWait запускает «exe args» с правами администратора без окна и ждёт, пока он закончит.
func runElevatedWait(exe, args string, wait time.Duration) (uint32, error) {
	info := shellExecuteInfo{Mask: 0x40, Verb: wstr("runas"), File: wstr(exe), Parameters: wstr(args), // SEE_MASK_NOCLOSEPROCESS
		Directory: wstr(filepath.Dir(exe)), Show: windows.SW_HIDE}
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, e := procShellExecEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0, e
	}
	defer windows.CloseHandle(info.Process)
	if ev, _ := windows.WaitForSingleObject(info.Process, uint32(wait.Milliseconds())); ev != windows.WAIT_OBJECT_0 {
		return 0, errors.New("не дождался окончания")
	}
	var code uint32
	windows.GetExitCodeProcess(info.Process, &code)
	return code, nil
}

// cmdRemoveServer: «qoldau.exe remove-server [адрес сервера директора]», с правами администратора.
// Убирает службу Qoldau с этого компьютера; файлы и база в C:\Qoldau остаются.
func cmdRemoveServer(args []string) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		os.Exit(2)
	}
	m, err := mgr.Connect()
	if err != nil {
		os.Exit(1)
	}
	if s, err := m.OpenService(serviceName); err == nil {
		s.Control(svc.Stop)
		waitState(s, svc.Stopped, 30*time.Second)
		err = s.Delete()
		s.Close()
		if err != nil {
			m.Disconnect()
			os.Exit(1)
		}
	}
	m.Disconnect()
	exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name=Qoldau").Run()
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_PublicDesktop, 0); err == nil {
		os.Remove(filepath.Join(dir, "Qoldau.lnk")) // ярлык открывал этот лишний сервер
		os.Remove(filepath.Join(dir, "Qoldau.url"))
	}
	// компьютер мог быть уже заблокирован с адресом лишнего сервера: учётка «Сотрудник» пойдёт к директору
	if len(args) > 0 {
		if u, ok := connectURL(args[0]); ok {
			if _, err := os.Stat(machineClientPath()); err == nil {
				saveMachineClient(u)
			}
		}
	}
	os.Exit(0)
}
