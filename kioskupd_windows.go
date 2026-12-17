//go:build windows

package main

// Обновление окна на заблокированном компьютере (учётка Windows «Сотрудник», только Qoldau на весь экран).
//
// Программа этой учётки лежит в C:\Program Files\Qoldau. Туда сама учётка ничего записать не может, и так
// задумано: подменить программу и выйти из блокировки нельзя. Поэтому раньше окно здесь не обновлялось
// никогда, и после обновления сервера в нём не было нового (например, «Экрана сотрудника»).
//
// Теперь окно, увидев, что сервер новее, скачивает новую программу с сервера вместе с подписью в папку
// учётки (%LOCALAPPDATA%\Qoldau\kiosk) и закрывается. Программа из Program Files — сразу и при каждом
// следующем входе — передаёт работу этой новой, только если её подпись верна (тот же ключ, что у обновлений)
// и она новее самой программы из Program Files. На время проверки и запуска файл открыт так, что записать
// или удалить его нельзя: подменить его между проверкой и запуском не выйдет. Чужую, испорченную или
// старую программу так не запустить.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// ---------- старая программа блокировки ----------
//
// Так обновляется только программа 1.19.9 и новее. Программа старше неё остаётся в учётке «Сотрудник»
// навсегда: записать в Program Files учётка не может. Заменить её можно только с правами администратора,
// поэтому обычное окно Qoldau (учётка директора на том же компьютере) при открытии смотрит её версию и,
// если она старая, предлагает обновить: тот же «kiosk-on», что и «Заблокировать», — он кладёт в
// Program Files эту программу и оставляет блокировку как была. Одна кнопка и «Да» в окне Windows.

// kioskSelfUpdateFrom: с этой версии программа заблокированного компьютера обновляется сама.
const kioskSelfUpdateFrom = "1.19.9"

var kioskOld struct {
	sync.Mutex
	done, old bool
}

// checkKioskOld: блокировка включена, а программа в C:\Program Files\Qoldau старше 1.19.9, или её нет, или она
// не отвечает. Версию говорит сама программа («qoldau.exe version», доли секунды): не в потоке окна.
func checkKioskOld() {
	old := loadKioskState().Locked && newerVersion(kioskSelfUpdateFrom, exeVersion(filepath.Join(kioskDir(), "qoldau.exe")))
	kioskOld.Lock()
	kioskOld.done, kioskOld.old = true, old
	kioskOld.Unlock()
}

// kioskInfo: ответ window.qoldauPC — заблокирован ли компьютер и не старая ли там программа.
func kioskInfo() kioskState {
	s := loadKioskState()
	s.Power = nil // внутренняя настройка сна окну не нужна
	kioskOld.Lock()
	s.Checking, s.Old = !kioskOld.done, s.Locked && kioskOld.old
	kioskOld.Unlock()
	return s
}

func kioskLocalExe() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau", "kiosk", "qoldau.exe")
}

// openLocked: файл для чтения; пока он открыт, записать, переименовать или удалить его не может никто.
func openLocked(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// kioskHandOffFailed: версии, которые уже не открылись в этот раз (упали сразу после запуска).
var kioskHandOffFailed = map[string]bool{}

// kioskHandOff: в папке учётки лежит проверенная новая версия окна — запускает её («kiosk») и говорит true.
// Если она закрылась в первые секунды (сбой), возвращает false: работает окно этой программы.
func kioskHandOff() bool {
	exe := kioskLocalExe()
	if self, err := os.Executable(); err == nil && strings.EqualFold(filepath.Clean(self), filepath.Clean(exe)) {
		return false // это она и есть
	}
	f, err := openLocked(exe)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 300<<20))
	if err != nil {
		return false
	}
	sig, err := os.ReadFile(exe + ".sig")
	if err != nil || verifySignatureData(data, sig) != nil {
		return false
	}
	v := exeVersion(exe)
	if !newerVersion(v, Version) || kioskHandOffFailed[v] {
		return false
	}
	if !kioskStart(exe) { // файл всё это время закрыт для записи (f)
		kioskHandOffFailed[v] = true // новая версия сразу закрылась — остаёмся на этой
		return false
	}
	return true
}

// kioskStart: запустить новую версию окна и убедиться, что она не закрылась в первые секунды.
var kioskStart = func(exe string) bool {
	cmd := exec.Command(exe, "kiosk")
	if cmd.Start() != nil {
		return false
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	select {
	case <-done:
		return false
	case <-time.After(8 * time.Second):
		return true
	}
}

// prepareKioskRenew: новая программа с сервера, проверенная, — в папку учётки. Запускать ничего не нужно:
// окно закроется, и cmdKiosk передаст работу ей (kioskHandOff).
func prepareKioskRenew(find func() string) (*exec.Cmd, error) {
	base := find()
	if base == "" {
		return nil, errors.New("нет связи с сервером Qoldau")
	}
	exe := kioskLocalExe()
	dir := filepath.Dir(exe)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	kioskCleanOld()
	tmp := filepath.Join(dir, fmt.Sprintf("new-%d.exe", time.Now().UnixNano()))
	defer os.Remove(tmp + ".sig")
	defer os.Remove(tmp)
	if err := fetchFile(base+"/qoldau.exe", tmp, 200<<20); err != nil {
		return nil, fmt.Errorf("не скачалась программа с сервера: %v", hideAddr(err))
	}
	if err := fetchFile(base+"/qoldau.exe.sig", tmp+".sig", 4096); err != nil {
		return nil, errors.New("сервер не дал подпись программы")
	}
	if err := verifySignature(tmp, tmp+".sig"); err != nil {
		return nil, err
	}
	if v := exeVersion(tmp); !newerVersion(v, Version) {
		return nil, fmt.Errorf("на сервере та же версия программы (%s)", v)
	}
	// запущенную программу Windows не даёт перезаписать, но даёт переименовать
	if _, err := os.Stat(exe); err == nil {
		if err := os.Rename(exe, filepath.Join(dir, fmt.Sprintf("old-%d.exe", time.Now().UnixNano()))); err != nil {
			return nil, fmt.Errorf("не получилось отложить прежнюю версию: %v", err)
		}
	}
	os.Remove(exe + ".sig")
	if err := os.Rename(tmp+".sig", exe+".sig"); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, exe); err != nil {
		return nil, err
	}
	return nil, nil
}

// kioskCleanOld убирает прежние версии из папки учётки (запущенная не удалится — это не страшно).
func kioskCleanOld() {
	dir := filepath.Dir(kioskLocalExe())
	for _, pat := range []string{"old-*.exe", "new-*.exe", "new-*.exe.sig"} {
		if l, _ := filepath.Glob(filepath.Join(dir, pat)); len(l) > 0 {
			for _, f := range l {
				os.Remove(f)
			}
		}
	}
}
