//go:build windows

package main

// Установка одним файлом. Двойной щелчок по qoldau.exe:
//   - программа не установлена: предлагает установить и делает то же, что 1-Ustanovit.bat
//     (C:\Qoldau, служба Windows, закрытая папка data, порт в брандмауэре, ярлык на рабочем столе);
//   - установлена более старая версия: предлагает обновить (с копией базы и откатом, как Obnovit.bat);
//   - уже установлена и работает: просто открывает программу в браузере.
// Сервер в обычном окне, как раньше: qoldau.exe run (или с переменной QOLDAU_DIR).

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

//go:embed windows/*.bat windows/INSTRUKCIYA.html
var winFiles embed.FS

const (
	installDir  = `C:\Qoldau`
	serviceName = "QoldauApp"
	idYes       = 6
)

func installedExe() string { return filepath.Join(installDir, "qoldau.exe") }

// launcher вызывается при запуске без параметров, когда это не служба.
// Возвращает true, если всё сделано и сервер в этом окне запускать не нужно.
func launcher() bool {
	if os.Getenv("QOLDAU_DIR") != "" {
		return false // разработка и проверки: сервер в окне
	}
	sharpDPI()
	self, err := os.Executable()
	if err != nil {
		return false
	}
	isInstalled := strings.EqualFold(filepath.Clean(self), installedExe())
	exists, running := serviceState()
	installed := ""
	if exists {
		installed = exeVersion(installedExe())
	}

	switch {
	case installed == "":
		// здесь сервера нет: это компьютер сотрудника или программу ещё не ставили
		if loadClient().Server != "" {
			openApp(clientFind)
			return true
		}
		found := discoverServers(discoverPort, 2*time.Second)
		if len(found) > 0 {
			if ask(fmt.Sprintf("В сети найдена программа Qoldau: %s\n\n"+
				"Это компьютер сотрудника? Нажмите «Да», и программа откроется. На рабочем столе появится ярлык «Qoldau».\n\n"+
				"Если это компьютер директора и программу нужно установить сюда, нажмите «Нет».", found[0])) {
				employeeSetup(self, found[0])
				return true
			}
			// второй сервер — своя пустая база: учётки и студенты директора в ней не появятся
			if !askNo(fmt.Sprintf("В сети уже работает программа Qoldau: %s\n\n"+
				"Второй сервер сделает на этом компьютере отдельную пустую базу: сотрудники и студенты, которых добавил директор, в ней не появятся.\n\n"+
				"Всё равно установить отдельный сервер на этот компьютер?", found[0])) {
				return true
			}
		}
		if ask(fmt.Sprintf("Установить Qoldau %s на этот компьютер?\n\n"+
			"Это делается один раз на компьютере директора: там хранится вся база, а сотрудники подключаются к нему по сети.\n\n"+
			"Программа встанет в папку C:\\Qoldau, будет работать как служба Windows и сама запускаться при включении компьютера. "+
			"Windows попросит разрешение администратора: нажмите «Да».\n\n"+
			"Если это компьютер сотрудника, нажмите «Нет»: сервер в сети не найден. Проверьте, что компьютер директора включён, и запустите файл ещё раз.", Version)) {
			elevate(self)
		}
	case !isInstalled && newerVersion(Version, installed):
		if ask(fmt.Sprintf("На этом компьютере стоит Qoldau %s.\n\nОбновить до версии %s?\n\n"+
			"Данные сохранятся, перед обновлением будет сделана копия базы. "+
			"Пока идёт обновление (около минуты), программа у сотрудников не откроется.", installed, Version)) {
			elevate(self)
		}
	case !isInstalled && running && newerVersion(installed, Version):
		// старый файл (например, с рабочего стола): открываем окно установленной новой программой
		if exec.Command(installedExe()).Start() != nil {
			openLocalApp()
		}
	case running:
		openLocalApp()
	default:
		if ask("Qoldau установлена, но сейчас не работает.\n\nЗапустить её?") {
			elevate(installedExe()) // запускаем установленную, а не этот файл: он может быть старее
		}
	}
	return true
}

// cmdInstall: «qoldau.exe install», запускается с правами администратора в своём окне.
func cmdInstall() {
	attachConsole(true)
	fmt.Println("==============================================")
	fmt.Println("   Установка программы Qoldau", Version)
	fmt.Println("==============================================")
	fmt.Println()
	if err := doInstall(); err != nil {
		fmt.Println()
		fmt.Println("ОШИБКА:", err)
		fmt.Println()
		fmt.Println("Нажмите Enter, чтобы закрыть окно.")
		fmt.Scanln()
		os.Exit(1)
	}
	fmt.Println()
	fmt.Println("Это окно закроется само через 15 секунд.")
	time.Sleep(15 * time.Second)
}

func step(s string) { fmt.Println("•", s) }

func doInstall() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("нужны права администратора. Запустите qoldau.exe двойным щелчком и нажмите «Да» в окне Windows")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	target := installedExe()
	fromSelf := !strings.EqualFold(filepath.Clean(self), target)
	baseDir = installDir
	dataDir = filepath.Join(baseDir, "data")
	filesDir = filepath.Join(dataDir, "files")

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("нет доступа к службам Windows: %v", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	exists := err == nil
	if exists {
		defer s.Close()
		if st, err := s.Query(); err == nil && st.State != svc.Stopped {
			step("Останавливаю работающую программу...")
			s.Control(svc.Stop)
			if !waitState(s, svc.Stopped, 30*time.Second) {
				return errors.New("программа не остановилась за 30 секунд. Перезагрузите компьютер и запустите установку ещё раз")
			}
		}
	}

	// порт должен быть свободен: часто его держит окно Qoldau, открытое вручную
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	loadConfig()
	if ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port)); err != nil {
		return fmt.Errorf("порт %d занят другой программой. Скорее всего, открыто чёрное окно Qoldau, запущенное раньше: "+
			"закройте его и запустите установку ещё раз", cfg.Port)
	} else {
		ln.Close()
	}

	old := filepath.Join(installDir, "qoldau.old.exe")
	hasOld := false
	if fromSelf {
		if _, err := os.Stat(target); err == nil {
			ts := time.Now().Format("2006-01-02_15-04")
			step("Сохраняю копию базы в data\\before-update-" + ts + " ...")
			dir := filepath.Join(dataDir, "before-update-"+ts)
			os.MkdirAll(dir, 0o755)
			for _, n := range []string{"qoldau.db", "qoldau.db-wal", "qoldau.db-shm"} {
				if _, err := os.Stat(filepath.Join(dataDir, n)); err == nil {
					if err := copyFile(filepath.Join(dataDir, n), filepath.Join(dir, n)); err != nil {
						return fmt.Errorf("не получилось сохранить копию базы, установка отменена: %v", err)
					}
				}
			}
			// Перезаписать exe, пока он запущен (открыто окно Qoldau с ярлыка), Windows не даёт,
			// а переименовать даёт. Поэтому прежнюю версию откладываем в qoldau.old.exe.
			old = freeOldExe(installDir) // прежний old.exe может быть ещё открыт (updater.go)
			if err := os.Rename(target, old); err != nil {
				return fmt.Errorf("не получилось отложить прежнюю версию, установка отменена: %v", err)
			}
			hasOld = true
		}
		step("Копирую программу в " + installDir + " ...")
		if err := copyFile(self, target); err != nil {
			if hasOld {
				os.Remove(target)
				os.Rename(old, target)
			}
			return fmt.Errorf("не получилось скопировать программу (возможно, её заблокировал антивирус): %v", err)
		}
	}
	// служебные файлы: инструкция и bat-файлы для директора
	fs.WalkDir(winFiles, "windows", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, err := winFiles.ReadFile(p); err == nil {
				os.WriteFile(filepath.Join(installDir, filepath.Base(p)), b, 0o644)
			}
		}
		return nil
	})

	if !exists {
		step("Регистрирую службу Windows, чтобы программа запускалась сама при включении компьютера...")
		s, err = m.CreateService(serviceName, target, mgr.Config{
			StartType:   mgr.StartAutomatic,
			DisplayName: "Qoldau Study App",
			Description: "Programma otdela ispolneniya Qoldau Study",
		})
		if err != nil {
			return fmt.Errorf("не получилось создать службу: %v", err)
		}
		defer s.Close()
	}
	// программа сама перезапускается после обновления или сбоя
	s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 86400)
	s.SetRecoveryActionsOnNonCrashFailures(true)

	// Папка C:\Qoldau досталась бы правами от диска C:, а там любой пользователь может менять файлы,
	// в том числе qoldau.exe, который служба запускает от имени системы. Пользователям — только запуск.
	step("Закрываю папку программы от изменений: обычные пользователи могут её только запускать...")
	exec.Command("icacls", installDir, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F", "*S-1-5-32-545:(OI)(CI)RX").Run()
	step("Закрываю папки с данными и копиями: их видят только система и администраторы...")
	for _, d := range []string{dataDir, filepath.Join(installDir, "backups")} {
		os.MkdirAll(d, 0o755)
		exec.Command("icacls", d, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F").Run()
	}

	step(fmt.Sprintf("Открываю порт %d в брандмауэре Windows (TCP — программа, UDP — поиск сервера сотрудниками)...", cfg.Port))
	exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name=Qoldau").Run()
	for _, proto := range []string{"TCP", "UDP"} {
		exec.Command("netsh", "advfirewall", "firewall", "add", "rule", "name=Qoldau", "dir=in", "action=allow",
			"protocol="+proto, fmt.Sprintf("localport=%d", cfg.Port), "profile=any").Run()
	}

	step("Запускаю программу...")
	if err := startAndWait(s); err != nil {
		if hasOld {
			step("Новая версия не запустилась, возвращаю прежнюю...")
			s.Control(svc.Stop)
			waitState(s, svc.Stopped, 15*time.Second)
			os.Remove(target)
			if os.Rename(old, target) == nil && startAndWait(s) == nil {
				return fmt.Errorf("новая версия не запустилась (%v). Прежняя версия снова работает. Пришлите файл %s\\data\\log.txt", err, installDir)
			}
		}
		return fmt.Errorf("программа не запустилась (%v). Пришлите файл %s\\data\\log.txt", err, installDir)
	}

	link := desktopLink()
	fmt.Println()
	fmt.Println("ГОТОВО! Qoldau", Version, "установлена и работает.")
	printAddresses()
	fmt.Println("Сотрудникам: скопируйте этот же файл Qoldau на их компьютеры и запустите двойным щелчком,")
	fmt.Println("программа сама найдёт этот компьютер в сети. Можно и через браузер по адресу выше.")
	if link != "" {
		fmt.Println("На рабочем столе появился ярлык «Qoldau».")
	}
	fmt.Println("Сейчас откроется окно программы.")
	// окно открываем от имени обычного пользователя, а не администратора: через проводник
	exec.Command("explorer.exe", target).Start()
	return nil
}

func waitState(s *mgr.Service, want svc.State, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		if st, err := s.Query(); err == nil && st.State == want {
			return true
		}
	}
	return false
}

// startAndWait запускает службу и ждёт, пока программа начнёт отвечать в браузере.
func startAndWait(s *mgr.Service) error {
	if err := s.Start(); err != nil {
		return err
	}
	url := fmt.Sprintf("http://localhost:%d/api/state", cfg.Port)
	cl := &http.Client{Timeout: 2 * time.Second}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		if st, err := s.Query(); err == nil && st.State == svc.Stopped {
			return errors.New("служба остановилась сразу после запуска")
		}
		if res, err := cl.Get(url); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return nil
			}
		}
	}
	return errors.New("программа не ответила за 30 секунд")
}

// desktopLink кладёт на общий рабочий стол ярлык «Qoldau», который открывает окно программы.
func desktopLink() string {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_PublicDesktop, 0)
	if err != nil {
		return ""
	}
	os.Remove(filepath.Join(dir, "Qoldau.url")) // ярлык на сайт из версии 1.2.3
	p := filepath.Join(dir, "Qoldau.lnk")
	if makeShortcut(p, installedExe()) != nil {
		return ""
	}
	return p
}

// openLocalApp открывает окно с программой, установленной на этом компьютере.
func openLocalApp() {
	loadConfigFrom(filepath.Join(installDir, "data"))
	u := fmt.Sprintf("http://localhost:%d", cfg.Port)
	openApp(func() string {
		if reachable(u) {
			return u
		}
		return ""
	})
}

// loadConfigFrom только читает порт установленной программы: ничего не создаёт и не меняет.
// Без прав администратора папка data не читается, тогда порт по умолчанию.
func loadConfigFrom(dir string) {
	cfg = Config{Port: 8080, AllowOnlyLAN: true}
	if b, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil {
		json.Unmarshal(b, &cfg)
	}
	if cfg.Port == 0 {
		cfg.Port = 8080
	}
}

func serviceState() (exists, running bool) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return
	}
	defer windows.CloseServiceHandle(m)
	name, _ := windows.UTF16PtrFromString(serviceName)
	h, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return
	}
	defer windows.CloseServiceHandle(h)
	var st windows.SERVICE_STATUS
	if windows.QueryServiceStatus(h, &st) != nil {
		return true, false
	}
	return true, st.CurrentState == windows.SERVICE_RUNNING
}

func exeVersion(p string) string {
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	out, err := exec.Command(p, "version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func ask(text string) bool {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("Qoldau")
	r, _ := windows.MessageBox(0, t, c, windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_TOPMOST)
	return r == idYes
}

// askNo: как ask, но выбрана кнопка «Нет» (Enter не согласится случайно).
func askNo(text string) bool {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("Qoldau")
	r, _ := windows.MessageBox(0, t, c, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2|windows.MB_TOPMOST)
	return r == idYes
}

func warn(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("Qoldau")
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONERROR|windows.MB_TOPMOST)
}

// elevate запускает «exe install» с правами администратора: Windows покажет свой вопрос.
func elevate(exe string) {
	elevateArg(exe, "install", "Без разрешения администратора установить программу нельзя.\n\nЗапустите qoldau.exe ещё раз и нажмите «Да».")
}

// elevateArg: «exe arg» с правами администратора; cancelled — что сказать, если в окне Windows нажали «Нет».
func elevateArg(exe, arg, cancelled string) {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	args, _ := windows.UTF16PtrFromString(arg)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	err := windows.ShellExecute(0, verb, file, args, dir, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		warn(cancelled)
	} else if err != nil {
		warn("Не получилось запустить: " + err.Error())
	}
}
