//go:build windows

package main

// Окно Qoldau после обновления.
//
// Сервер обновляется из «Настроек», и страница в открытых окнах сама переходит на новую версию.
// Но само окно (этот exe) остаётся прежним: новых вкладок окна, например ChatGPT, в нём нет,
// и раздел висит на «Открываю…». Страница видит это по window.qoldauHostVersion и вызывает
// window.qoldauRenew(): окно закрывается и открывается уже новой программой.
//
//   - Компьютер директора (здесь стоит служба): новая программа уже лежит в C:\Qoldau, её и запускаем.
//   - Компьютер сотрудника: берём программу у сервера вместе с подписью и проверяем подпись тем же
//     ключом, что и обновления. Без верной подписи ничего не запускается.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

var renewNext *exec.Cmd // что запустить, когда окно закроется

// bindRenew: window.qoldauRenew — скачать новую версию (prepare) и закрыть окно, чтобы открылась она.
func bindRenew(w webview2.WebView, prepare func() (*exec.Cmd, error)) {
	busy := false
	w.Bind("qoldauRenew", func() string {
		if busy {
			return ""
		}
		busy = true
		// скачивание идёт не в потоке окна, чтобы окно не замирало
		go func() {
			cmd, err := prepare()
			w.Dispatch(func() {
				busy = false
				if err != nil {
					w.Eval("window.qoldauRenewFail && window.qoldauRenewFail(" + strconv.Quote(err.Error()) + ")")
					return
				}
				renewNext = cmd
				if webMain != nil {
					webMain.closeAll() // WhatsApp и ChatGPT закрываем как положено: новое окно откроет их снова
				}
				w.Terminate()
			})
		}()
		return ""
	})
}

func prepareRenew(find func() string) (*exec.Cmd, error) {
	if exists, _ := serviceState(); exists {
		exe := installedExe()
		v := exeVersion(exe)
		if !newerVersion(v, Version) {
			return nil, fmt.Errorf("на этом компьютере нет программы новее окна (окно %s, программа %s). Закрой Qoldau и открой снова ярлыком", Version, v)
		}
		return exec.Command(exe), nil // как двойной щелчок: откроет окно установленной программы
	}
	base := find()
	if base == "" {
		return nil, errors.New("нет связи с сервером Qoldau")
	}
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Qoldau", "update")
	os.MkdirAll(dir, 0o755)
	if old, _ := filepath.Glob(filepath.Join(dir, "Qoldau-*")); len(old) > 0 {
		for _, f := range old {
			os.Remove(f) // запущенный файл не удалится, это не страшно
		}
	}
	exe := filepath.Join(dir, fmt.Sprintf("Qoldau-%d.exe", time.Now().UnixNano()))
	sig := exe + ".sig"
	bad := func(err error) (*exec.Cmd, error) {
		os.Remove(exe)
		os.Remove(sig)
		return nil, err
	}
	if err := fetchFile(base+"/qoldau.exe", exe, 200<<20); err != nil {
		return bad(fmt.Errorf("не скачалась программа с сервера: %v", hideAddr(err)))
	}
	if err := fetchFile(base+"/qoldau.exe.sig", sig, 4096); err != nil {
		return bad(errors.New("сервер не дал подпись программы. Программу на этом компьютере нужно обновить строкой установки"))
	}
	if err := verifySignature(exe, sig); err != nil {
		return bad(err)
	}
	v := exeVersion(exe)
	if !newerVersion(v, Version) {
		return bad(fmt.Errorf("на сервере та же версия программы (%s)", v))
	}
	return exec.Command(exe, "renew-client"), nil
}

func fetchFile(url, dst string, max int64) error {
	cl := &http.Client{Timeout: 5 * time.Minute}
	res, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("сервер ответил %s", res.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, max+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > max {
		err = errors.New("файл слишком большой")
	}
	return err
}

// runRenew: окно уже закрыто. Даём прежнему движку WebView2 закрыться (у нового окна та же папка
// со входом) и запускаем новую программу.
func runRenew() {
	if renewNext == nil {
		return
	}
	time.Sleep(1500 * time.Millisecond)
	if err := renewNext.Start(); err != nil {
		warn("Не получилось открыть новую версию Qoldau: " + err.Error() + "\n\nОткройте программу ярлыком «Qoldau».")
	}
}

// cmdRenewClient: «Qoldau-….exe renew-client» — проверенная новая программа, скачанная окном сотрудника.
// Кладём её на место прежней (прежнее окно ещё закрывается и держит файл — placeExe его отодвинет),
// чиним ярлык и открываем.
func cmdRenewClient() {
	sharpDPI()
	self, err := os.Executable()
	if err != nil {
		openApp(clientFind)
		return
	}
	target := clientExe()
	os.MkdirAll(filepath.Dir(target), 0o755)
	for i := 0; i < 40; i++ {
		if placeExe(self, target) == nil {
			if exec.Command(target).Start() == nil {
				healShortcut(target) // окно уже открывается, ярлык чиним следом
				return
			}
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	openApp(clientFind) // на место не встала: открываем окно отсюда, обновим в следующий раз
}

// hideAddr: ошибка без адреса сервера — сотрудник видит её на экране, а адрес сервера ему знать незачем.
func hideAddr(err error) string {
	return regexp.MustCompile(`https?://[^\s"']+`).ReplaceAllString(err.Error(), "сервер")
}
