//go:build windows

package main

// Блокировка компьютера сотрудника (режим киоска) средствами Windows 10/11 Pro, без платных программ.
//
// «qoldau.exe kiosk-on» (нужны права администратора; директор запускает из меню программы):
//   - кладёт программу в C:\Program Files\Qoldau: обычный пользователь там ничего не изменит;
//   - заводит учётку Windows «Сотрудник» (имя для входа Qoldau) без пароля. Настоящий вход — логин и
//     пароль в самой Qoldau, у каждого сотрудника свои;
//   - в ветке реестра этой учётки вместо рабочего стола запускается «qoldau.exe kiosk», выключены
//     диспетчер задач, редактор реестра, командная строка, панель управления, запуск других программ,
//     запись на флешки, диски и телефоны. Сотрудник эти настройки только читает и изменить не может;
//   - другие учётки Windows не трогает, но предупреждает, если у какой-то из них нет пароля.
// «qoldau.exe kiosk-off» снимает запреты и отключает учётку «Сотрудник».
// «qoldau.exe kiosk» — окно Qoldau на весь экран без рамки (app_windows.go): его нельзя закрыть
// или свернуть, а если оно всё же закроется (сбой), открывается снова.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	kioskUser     = "Qoldau"    // имя учётки Windows (латиницей: так надёжнее для папки профиля)
	kioskFullName = "Сотрудник" // так она называется на экране входа
)

var (
	netapi32         = windows.NewLazySystemDLL("netapi32.dll")
	userenv          = windows.NewLazySystemDLL("userenv.dll")
	advapi32         = windows.NewLazySystemDLL("advapi32.dll")
	shell32          = windows.NewLazySystemDLL("shell32.dll")
	procNetUserAdd   = netapi32.NewProc("NetUserAdd")
	procNetUserSet   = netapi32.NewProc("NetUserSetInfo")
	procNetUserEnum  = netapi32.NewProc("NetUserEnum")
	procNetGroupAdd  = netapi32.NewProc("NetLocalGroupAddMembers")
	procNetBufFree   = netapi32.NewProc("NetApiBufferFree")
	procMakeProfile  = userenv.NewProc("CreateProfile")
	procLogonUser    = advapi32.NewProc("LogonUserW")
	procShellExecEx  = shell32.NewProc("ShellExecuteExW")
	procSetWinLong   = user32.NewProc("SetWindowLongPtrW")
	procCallWinProc  = user32.NewProc("CallWindowProcW")
	procSetWinPos    = user32.NewProc("SetWindowPos")
	procSysMetrics   = user32.NewProc("GetSystemMetrics")
	errNeedAdminLock = errors.New("нужны права администратора. Откройте Qoldau, войдите директором и выберите в меню с именем «Блокировка этого компьютера»")
)

// флаги учётки Windows (USER_INFO_1)
const (
	ufScript           = 0x0001
	ufAccountDisable   = 0x0002
	ufPasswdNotReqd    = 0x0020
	ufPasswdCantChange = 0x0040
	ufDontExpirePasswd = 0x10000
	kioskUserFlags     = ufScript | ufPasswdNotReqd | ufPasswdCantChange | ufDontExpirePasswd
)

type userInfo1 struct {
	Name, Password    *uint16
	PasswordAge, Priv uint32
	HomeDir, Comment  *uint16
	Flags             uint32
	ScriptPath        *uint16
}

type shellExecuteInfo struct {
	Size          uint32
	Mask          uint32
	Hwnd          uintptr
	Verb          *uint16
	File          *uint16
	Parameters    *uint16
	Directory     *uint16
	Show          int32
	InstApp       uintptr
	IDList        uintptr
	Class         *uint16
	KeyClass      uintptr
	HotKey        uint32
	IconOrMonitor uintptr
	Process       windows.Handle
}

func wstr(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return c
}

// ---------- где что лежит ----------

// kioskDir: C:\Program Files\Qoldau — программа для заблокированной учётки и её настройки.
func kioskDir() string {
	pf := os.Getenv("ProgramW6432")
	if pf == "" {
		pf = os.Getenv("ProgramFiles")
	}
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, "Qoldau")
}

// machineClientPath: адрес сервера для всех учёток этого компьютера (пишет kiosk-on).
func machineClientPath() string { return filepath.Join(kioskDir(), "client.json") }

// kioskSleep: прежние настройки спящего режима «от сети», чтобы вернуть их при снятии блокировки.
// Заблокированный компьютер не засыпает (ночные обновления, «в сети»), а после снятия — как было.
type kioskSleep struct {
	Saved     bool   `json:"saved,omitempty"`
	Standby   uint32 `json:"standby"`   // «спящий режим от сети», секунды (0 — никогда)
	Hibernate uint32 `json:"hibernate"` // «гибернация от сети», секунды
	Lid       uint32 `json:"lid"`       // «при закрытии крышки от сети» (0 — ничего не делать)
}

type kioskState struct {
	Locked  bool        `json:"locked"`
	Changed string      `json:"changed"`
	Power   *kioskSleep `json:"power,omitempty"` // прежний сон — вернуть при kiosk-off (в окно не отдаётся)
	// только для окна (window.qoldauPC), в kiosk.json не пишутся: программа учётки «Сотрудник» старая и сама
	// не обновится (kioskupd_windows.go checkKioskOld); checking — эта проверка ещё идёт
	Old      bool `json:"old,omitempty"`
	Checking bool `json:"checking,omitempty"`
}

func kioskStatePath() string { return filepath.Join(kioskDir(), "kiosk.json") }

func loadKioskState() (s kioskState) {
	if b, err := os.ReadFile(kioskStatePath()); err == nil {
		json.Unmarshal(b, &s)
	}
	return
}

func nowKiosk() string { return time.Now().Format("2006-01-02 15:04:05") }

func writeKioskState(s kioskState) {
	b, _ := json.MarshalIndent(s, "", "  ")
	os.WriteFile(kioskStatePath(), b, 0o644)
}

// saveKioskState меняет только отметку о блокировке, не теряя сохранённых настроек сна.
func saveKioskState(locked bool) {
	writeKioskState(kioskState{Locked: locked, Changed: nowKiosk(), Power: loadKioskState().Power})
}

// ---------- спящий режим: заблокированный компьютер не засыпает ----------

var reHexIdx = regexp.MustCompile(`0x([0-9a-fA-F]{1,8})`)

// parsePowerAC: значение «от сети» (AC) из вывода «powercfg /q». В выводе AC — предпоследнее
// шестнадцатеричное значение, DC — последнее. Так работает и на русской, и на английской Windows
// (не ищем переведённый текст: вывод powercfg в консоли идёт не в UTF-8, и слова не совпали бы).
func parsePowerAC(out string) (uint32, bool) {
	var vals []uint32
	for _, m := range reHexIdx.FindAllStringSubmatch(out, -1) {
		if n, err := strconv.ParseUint(m[1], 16, 32); err == nil {
			vals = append(vals, uint32(n))
		}
	}
	if len(vals) < 2 {
		return 0, false
	}
	return vals[len(vals)-2], true // предпоследнее = AC (последнее = DC)
}

// powercfgDisableArgs: выключить спящий режим и гибернацию «от сети» и действие «закрыть крышку».
func powercfgDisableArgs() [][]string {
	return [][]string{
		{"/change", "standby-timeout-ac", "0"},
		{"/change", "hibernate-timeout-ac", "0"},
		{"/setacvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "LIDACTION", "0"},
		{"/setactive", "SCHEME_CURRENT"},
	}
}

// powercfgRestoreArgs: вернуть прежние значения «от сети».
func powercfgRestoreArgs(p kioskSleep) [][]string {
	n := func(v uint32) string { return strconv.FormatUint(uint64(v), 10) }
	return [][]string{
		{"/setacvalueindex", "SCHEME_CURRENT", "SUB_SLEEP", "STANDBYIDLE", n(p.Standby)},
		{"/setacvalueindex", "SCHEME_CURRENT", "SUB_SLEEP", "HIBERNATEIDLE", n(p.Hibernate)},
		{"/setacvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "LIDACTION", n(p.Lid)},
		{"/setactive", "SCHEME_CURRENT"},
	}
}

func powercfgQueryAC(sub, setting string) (uint32, bool) {
	out, err := hiddenCmd("powercfg", "/q", "SCHEME_CURRENT", sub, setting).Output()
	if err != nil {
		return 0, false
	}
	return parsePowerAC(string(out))
}

func readSleepAC() kioskSleep {
	var p kioskSleep
	if v, ok := powercfgQueryAC("SUB_SLEEP", "STANDBYIDLE"); ok {
		p.Standby = v
	}
	if v, ok := powercfgQueryAC("SUB_SLEEP", "HIBERNATEIDLE"); ok {
		p.Hibernate = v
	}
	if v, ok := powercfgQueryAC("SUB_BUTTONS", "LIDACTION"); ok {
		p.Lid = v
	}
	return p
}

func runPowercfg(args []string) {
	if err := hiddenCmd("powercfg", args...).Run(); err != nil {
		// настройки сна — не главное: если не вышло, блокировку всё равно не срываем
		fmt.Println("Примечание: powercfg", strings.Join(args, " "), "—", err)
	}
}

// ensureSleepDisabled выключает спящий режим «от сети» и возвращает прежние значения для kiosk-off.
// При повторной блокировке прежние значения уже сохранены — их не перезаписываем (сейчас там уже «никогда»).
func ensureSleepDisabled() *kioskSleep {
	p := loadKioskState().Power
	if p == nil || !p.Saved {
		np := readSleepAC()
		np.Saved = true
		p = &np
	}
	for _, a := range powercfgDisableArgs() {
		runPowercfg(a)
	}
	return p
}

func restoreSleepAC(p kioskSleep) {
	for _, a := range powercfgRestoreArgs(p) {
		runPowercfg(a)
	}
}

// ---------- запреты для учётки «Сотрудник» ----------

type regVal struct {
	key, name string
	str       string // строковое значение; если пусто — число num
	num       uint32
}

const (
	polSystem    = `Software\Microsoft\Windows\CurrentVersion\Policies\System`
	polExplorer  = `Software\Microsoft\Windows\CurrentVersion\Policies\Explorer`
	polRemovable = `Software\Policies\Microsoft\Windows\RemovableStorageDevices\`
)

// Классы устройств, на которые нельзя записывать: флешки и внешние диски, CD/DVD, телефоны и плееры.
// Читать с них можно: клиент может принести документы на флешке.
var kioskNoWrite = []string{
	"{53f5630d-b6bf-11d0-94f2-00a0c91efb8b}",
	"{53f56308-b6bf-11d0-94f2-00a0c91efb8b}",
	"{6AC27878-A6FA-4155-BA85-F98F491D4F33}",
	"{F33FDC04-D1AC-4E8E-9A30-19BBD4B108AE}",
}

// kioskPolicies: те же настройки, что ставит редактор групповых политик, но только для одной учётки.
func kioskPolicies(exe string) []regVal {
	v := []regVal{
		{key: polSystem, name: "Shell", str: `"` + exe + `" kiosk`}, // вместо рабочего стола — Qoldau
		{key: polSystem, name: "DisableTaskMgr", num: 1},
		{key: polSystem, name: "DisableRegistryTools", num: 1},
		{key: polSystem, name: "DisableChangePassword", num: 1},
		{key: polExplorer, name: "NoRun", num: 1},
		{key: polExplorer, name: "NoWinKeys", num: 1},
		{key: polExplorer, name: "NoControlPanel", num: 1},
		{key: polExplorer, name: "RestrictRun", num: 1}, // запускать можно только то, что в списке ниже
		{key: polExplorer + `\RestrictRun`, name: "1", str: "qoldau.exe"},
		{key: `Software\Policies\Microsoft\Windows\System`, name: "DisableCMD", num: 1},
	}
	for _, g := range kioskNoWrite {
		v = append(v, regVal{key: polRemovable + g, name: "Deny_Write", num: 1})
	}
	return v
}

// enablePrivileges включает права администратора на чтение и восстановление файлов реестра:
// без них Windows не даёт открыть настройки другой учётки.
func enablePrivileges(names ...string) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	for _, n := range names {
		var luid windows.LUID
		if err := windows.LookupPrivilegeValue(nil, wstr(n), &luid); err != nil {
			return err
		}
		tp := windows.Tokenprivileges{PrivilegeCount: 1}
		tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
		if err := windows.AdjustTokenPrivileges(tok, false, &tp, 0, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// defaultUserHive: файл настроек, с которого Windows начинает каждую новую учётку.
func defaultUserHive() string {
	dir := os.Getenv("SystemDrive") + `\Users\Default`
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`, registry.QUERY_VALUE); err == nil {
		if p, _, err := k.GetStringValue("Default"); err == nil {
			if x, err := registry.ExpandString(p); err == nil {
				dir = x
			}
		}
		k.Close()
	}
	return filepath.Join(dir, "NTUSER.DAT")
}

func hideFile(p string) {
	if u, err := windows.UTF16PtrFromString(p); err == nil {
		windows.SetFileAttributes(u, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM)
	}
}

// ---------- учётка Windows «Сотрудник» ----------

func kioskAccount() string {
	if n, err := windows.ComputerName(); err == nil && n != "" {
		return n + `\` + kioskUser // полное имя: компьютер тоже может называться Qoldau
	}
	return kioskUser
}

func setKioskFlags(flags uint32) error {
	f := struct{ Flags uint32 }{flags}
	var parm uint32
	if r, _, _ := procNetUserSet.Call(0, uintptr(unsafe.Pointer(wstr(kioskUser))), 1008, uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&parm))); r != 0 {
		return fmt.Errorf("не получилось изменить учётку Windows «%s» (код %d)", kioskFullName, r)
	}
	return nil
}

// ensureKioskUser создаёт (или снова включает) учётку «Сотрудник» без пароля в группе «Пользователи».
func ensureKioskUser() (*windows.SID, error) {
	ui := userInfo1{Name: wstr(kioskUser), Password: wstr(""), Priv: 1, // USER_PRIV_USER: обычный пользователь
		Comment: wstr("Qoldau: на этом компьютере сотрудник работает только в программе Qoldau"), Flags: kioskUserFlags}
	var parm uint32
	r, _, _ := procNetUserAdd.Call(0, 1, uintptr(unsafe.Pointer(&ui)), uintptr(unsafe.Pointer(&parm)))
	switch r {
	case 0:
	case 2224: // NERR_UserExists: учётка уже есть (например, блокировку снимали) — включаем
		if err := setKioskFlags(kioskUserFlags); err != nil {
			return nil, err
		}
	case 2245: // NERR_PasswordTooShort
		return nil, errors.New("правила паролей Windows на этом компьютере не разрешают учётку без пароля. Обычно так бывает на рабочих компьютерах в домене; напишите, сделаю вариант с паролем")
	default:
		return nil, fmt.Errorf("не получилось создать учётку Windows «%s» (код %d)", kioskFullName, r)
	}
	fn := struct{ FullName *uint16 }{wstr(kioskFullName)}
	procNetUserSet.Call(0, uintptr(unsafe.Pointer(wstr(kioskUser))), 1011, uintptr(unsafe.Pointer(&fn)), uintptr(unsafe.Pointer(&parm)))

	sid, _, _, err := windows.LookupSID("", kioskAccount())
	if err != nil {
		return nil, fmt.Errorf("учётка создана, но Windows её не находит: %v", err)
	}
	// группа «Пользователи»: её имя зависит от языка Windows, поэтому ищем по номеру S-1-5-32-545
	usersSid, _ := windows.StringToSid("S-1-5-32-545")
	grp, _, _, err := usersSid.LookupAccount("")
	if err != nil {
		return nil, err
	}
	mi := struct{ Sid *windows.SID }{sid}
	if r, _, _ := procNetGroupAdd.Call(0, uintptr(unsafe.Pointer(wstr(grp))), 0, uintptr(unsafe.Pointer(&mi)), 1); r != 0 && r != 1378 { // 1378: уже в группе
		return nil, fmt.Errorf("не получилось добавить учётку в группу «%s» (код %d)", grp, r)
	}
	return sid, nil
}

// profilePath: папка учётки из списка профилей Windows ("" — профиля ещё нет).
func profilePath(sid string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+sid, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	p, _, err := k.GetStringValue("ProfileImagePath")
	if err != nil {
		return ""
	}
	if x, err := registry.ExpandString(p); err == nil {
		p = x
	}
	return p
}

// ensureProfile создаёт папку учётки заранее, без входа в неё: иначе некуда записать запреты.
func ensureProfile(sid *windows.SID) (string, error) {
	if p := profilePath(sid.String()); p != "" {
		return p, nil
	}
	buf := make([]uint16, windows.MAX_PATH)
	r, _, _ := procMakeProfile.Call(uintptr(unsafe.Pointer(wstr(sid.String()))), uintptr(unsafe.Pointer(wstr(kioskUser))),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return windows.UTF16ToString(buf), nil
	}
	if p := profilePath(sid.String()); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("не создалась папка учётки «%s» (код %#x)", kioskFullName, uint32(r))
}

// accountsWithoutPassword: включённые учётки Windows без пароля (кроме «Сотрудника»).
// В них сотрудник вошёл бы мимо блокировки.
func accountsWithoutPassword() []string {
	var buf unsafe.Pointer
	var read, total, resume uint32
	r, _, _ := procNetUserEnum.Call(0, 1, 2, // уровень 1, FILTER_NORMAL_ACCOUNT
		uintptr(unsafe.Pointer(&buf)), 0xFFFFFFFF, uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&resume)))
	if buf != nil {
		defer procNetBufFree.Call(uintptr(buf))
	}
	if r != 0 || buf == nil {
		return nil
	}
	var out []string
	for _, u := range unsafe.Slice((*userInfo1)(buf), read) {
		name := windows.UTF16PtrToString(u.Name)
		if u.Flags&ufAccountDisable != 0 || strings.EqualFold(name, kioskUser) {
			continue
		}
		var tok windows.Token
		ok, _, e := procLogonUser.Call(uintptr(unsafe.Pointer(wstr(name))), uintptr(unsafe.Pointer(wstr("."))), uintptr(unsafe.Pointer(wstr(""))),
			2, 0, uintptr(unsafe.Pointer(&tok))) // LOGON32_LOGON_INTERACTIVE, провайдер по умолчанию
		if ok != 0 {
			tok.Close()
			out = append(out, name)
		} else if e == syscall.Errno(1327) { // ERROR_ACCOUNT_RESTRICTION: пароль пустой, но Windows так входить по сети не даёт
			out = append(out, name)
		}
	}
	return out
}

// ---------- включить и снять блокировку ----------

// installKioskExe кладёт эту программу в C:\Program Files\Qoldau.
func installKioskExe() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := kioskDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dir, "qoldau.exe")
	if !strings.EqualFold(filepath.Clean(self), target) {
		if _, err := os.Stat(target); err == nil {
			// запущенный exe (сотрудник сейчас в Qoldau) перезаписать нельзя, а переименовать можно
			old := filepath.Join(dir, "qoldau.old.exe")
			os.Remove(old)
			if os.Rename(target, old) != nil {
				old = filepath.Join(dir, "qoldau.old-"+time.Now().Format("150405")+".exe")
				if err := os.Rename(target, old); err != nil {
					return "", err
				}
			}
		}
		if err := copyFile(self, target); err != nil {
			return "", err
		}
	}
	writeIcon(dir)
	return target, nil
}

// kioskHint: адрес сервера, переданный в «kiosk-on <адрес>».
var kioskHint string

// saveMachineClient: адрес сервера для всех учёток этого компьютера (нужны права администратора).
func saveMachineClient(server string) error {
	b, _ := json.MarshalIndent(clientConfig{Server: server}, "", "  ")
	os.MkdirAll(filepath.Dir(machineClientPath()), 0o755)
	return os.WriteFile(machineClientPath(), b, 0o644)
}

// kioskServer: адрес сервера Qoldau, который запомнит компьютер.
func kioskServer() string {
	if kioskHint != "" && reachable(kioskHint) {
		return kioskHint
	}
	if c := loadClient(); c.Server != "" && reachable(c.Server) {
		return c.Server
	}
	if exists, running := serviceState(); exists && running {
		loadConfigFrom(filepath.Join(installDir, "data"))
		return fmt.Sprintf("http://localhost:%d", cfg.Port) // это сам сервер
	}
	return clientFind()
}

// setMachineDefaults: при первом входе новой учётки Windows не показывает заставку и вопросы о конфиденциальности.
func setMachineDefaults() {
	if k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Policies\Microsoft\Windows\OOBE`, registry.SET_VALUE); err == nil {
		k.SetDWordValue("DisablePrivacyExperience", 1)
		k.Close()
	}
	if k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.SET_VALUE); err == nil {
		k.SetDWordValue("EnableFirstLogonAnimation", 0)
		k.Close()
	}
}

func kioskOn() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errNeedAdminLock
	}
	step("Кладу программу Qoldau " + Version + " в " + kioskDir() + " ...")
	exe, err := installKioskExe()
	if err != nil {
		return fmt.Errorf("не получилось скопировать программу: %v", err)
	}
	if s := kioskServer(); s != "" {
		saveMachineClient(s)
		step("Сервер Qoldau: " + s)
	} else {
		step("Сервер Qoldau сейчас не найден: программа поищет его сама, когда сотрудник войдёт.")
	}
	step("Создаю учётку Windows «" + kioskFullName + "» (без пароля, сразу открывает Qoldau)...")
	sid, err := ensureKioskUser()
	if err != nil {
		return err
	}
	profile, err := ensureProfile(sid)
	if err != nil {
		return err
	}
	step("Ставлю запреты: только Qoldau на весь экран; без рабочего стола, диспетчера задач, командной строки, панели управления и записи на флешки...")
	loggedIn, err := editKioskHive(sid.String(), profile, func(ed regEditor) error { return applyKioskPolicies(ed, true, exe, sid.String()) })
	if err != nil {
		return err
	}
	setMachineDefaults()
	step("Выключаю спящий режим от сети: заблокированный компьютер не должен засыпать (ночные обновления, «в сети»)...")
	pw := ensureSleepDisabled()
	writeKioskState(kioskState{Locked: true, Changed: nowKiosk(), Power: pw})

	fmt.Println()
	fmt.Println("ГОТОВО! Компьютер заблокирован для сотрудника.")
	fmt.Println("Сотрудник входит в Windows как «" + kioskFullName + "» (без пароля). Сразу открывается Qoldau,")
	fmt.Println("и там он входит под своим логином и паролем. Выйти из программы нельзя.")
	fmt.Println("Директору попасть в свою учётку Windows: Ctrl+Alt+Del → «Выйти» → выбрать свою учётку.")
	if loggedIn {
		fmt.Println("Учётка «" + kioskFullName + "» сейчас открыта: запреты включатся, когда в неё войдут в следующий раз.")
	}
	if names := accountsWithoutPassword(); len(names) > 0 {
		fmt.Println()
		fmt.Println("ВНИМАНИЕ! У этих учёток Windows нет пароля: " + strings.Join(names, ", "))
		fmt.Println("Через них сотрудник войдёт мимо блокировки. Поставьте им пароль, которого сотрудники не знают:")
		fmt.Println("войдите в такую учётку → Ctrl+Alt+Del → «Изменить пароль».")
	}
	fmt.Println()
	fmt.Println("Если сотрудник знает пароль другой учётки Windows на этом компьютере, смените его.")
	return nil
}

func kioskOff() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errNeedAdminLock
	}
	if st := loadKioskState(); st.Power != nil && st.Power.Saved {
		step("Возвращаю прежние настройки спящего режима...")
		restoreSleepAC(*st.Power)
	}
	sid, _, _, err := windows.LookupSID("", kioskAccount())
	if err != nil {
		writeKioskState(kioskState{Locked: false, Changed: nowKiosk()})
		step("Учётки «" + kioskFullName + "» на этом компьютере нет: снимать нечего.")
		return nil
	}
	if p := profilePath(sid.String()); p != "" {
		step("Снимаю запреты...")
		if _, err := editKioskHive(sid.String(), p, func(ed regEditor) error { return applyKioskPolicies(ed, false, "", sid.String()) }); err != nil {
			return err
		}
	}
	step("Отключаю учётку Windows «" + kioskFullName + "»: её не будет на экране входа...")
	if err := setKioskFlags(kioskUserFlags | ufAccountDisable); err != nil {
		return err
	}
	writeKioskState(kioskState{Locked: false, Changed: nowKiosk()})
	fmt.Println()
	fmt.Println("ГОТОВО! Блокировка снята. Сотрудник входит в Windows как раньше, в свою учётку.")
	fmt.Println("Заблокировать снова: Qoldau → меню с именем директора → «Блокировка этого компьютера».")
	return nil
}

type bothWriter struct{ a, b io.Writer }

// Write пишет в окно и в файл; ошибка окна (его могли закрыть) не мешает записи в файл.
func (x bothWriter) Write(p []byte) (int, error) {
	x.a.Write(p)
	x.b.Write(p)
	return len(p), nil
}

// teeToLog: всё, что пишется в окно, сохраняется и в C:\Program Files\Qoldau\kiosk-log.txt —
// этот файл можно прислать, если что-то пошло не так. Возвращает функцию, которая заканчивает запись.
func teeToLog() func() {
	if os.MkdirAll(kioskDir(), 0o755) != nil {
		return func() {}
	}
	f, err := os.OpenFile(filepath.Join(kioskDir(), "kiosk-log.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return func() {}
	}
	r, w, err := os.Pipe()
	if err != nil {
		f.Close()
		return func() {}
	}
	fmt.Fprintf(f, "\r\n===== %s, Qoldau %s =====\r\n", time.Now().Format("2006-01-02 15:04:05"), Version)
	con := os.Stdout
	os.Stdout = w
	done := make(chan struct{})
	go func() { io.Copy(bothWriter{con, f}, r); close(done) }()
	var once sync.Once
	return func() {
		once.Do(func() { os.Stdout = con; w.Close(); <-done; r.Close(); f.Close() })
	}
}

// cmdKioskSet: «qoldau.exe kiosk-on» и «kiosk-off» в своём окне с ходом работы.
func cmdKioskSet(on bool) {
	if len(os.Args) > 2 { // «kiosk-on http://сервер:8080» — адрес уже известен (строка установки, connect_windows.go)
		if u, ok := connectURL(os.Args[2]); ok {
			kioskHint = u
		}
	}
	attachConsole(true)
	finish := teeToLog()
	defer finish()
	fmt.Println("==============================================")
	if on {
		fmt.Println("   Qoldau: блокировка компьютера сотрудника")
	} else {
		fmt.Println("   Qoldau: снятие блокировки компьютера")
	}
	fmt.Println("==============================================")
	fmt.Println()
	var err error
	if on {
		err = kioskOn()
	} else {
		err = kioskOff()
	}
	if err != nil {
		fmt.Println()
		fmt.Println("ОШИБКА:", err)
		fmt.Println()
		finish()
		fmt.Println("Ход работы записан в файл " + filepath.Join(kioskDir(), "kiosk-log.txt"))
		fmt.Println("Нажмите Enter, чтобы закрыть окно.")
		fmt.Scanln()
		os.Exit(1)
	}
	finish()
	fmt.Println()
	fmt.Println("Прочитайте и нажмите Enter, чтобы закрыть окно (или оно закроется само через 2 минуты).")
	done := make(chan struct{})
	go func() { fmt.Scanln(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Minute):
	}
}

// startLockPC запускает kiosk-on/kiosk-off с правами администратора (Windows спросит разрешение).
// Ответ странице приходит в window.qoldauLockDone, когда окно с ходом работы закроется.
func startLockPC(w webview2.WebView, on bool) string {
	self, err := os.Executable()
	if err != nil {
		return err.Error()
	}
	arg := "kiosk-off"
	if on {
		arg = "kiosk-on"
	}
	info := shellExecuteInfo{Mask: 0x40, Verb: wstr("runas"), File: wstr(self), Parameters: wstr(arg), // SEE_MASK_NOCLOSEPROCESS
		Directory: wstr(filepath.Dir(self)), Show: 1}
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, e := procShellExecEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		if e == windows.ERROR_CANCELLED {
			return "Без разрешения администратора Windows это сделать нельзя."
		}
		return "Не получилось запустить: " + e.Error()
	}
	go func() {
		defer windows.CloseHandle(info.Process)
		windows.WaitForSingleObject(info.Process, windows.INFINITE)
		var code uint32
		windows.GetExitCodeProcess(info.Process, &code)
		checkKioskOld() // в учётке «Сотрудник» теперь эта программа: больше не предлагать её обновить
		res, _ := json.Marshal(map[string]any{"ok": code == 0, "locked": loadKioskState().Locked})
		w.Dispatch(func() { w.Eval("window.qoldauLockDone && window.qoldauLockDone(" + string(res) + ")") })
	}()
	return ""
}

// ---------- окно на весь экран ----------

var kioskPrevProc uintptr

// kioskWndProc не даёт закрыть, свернуть и сдвинуть окно (Alt+F4, Alt+пробел).
var kioskWndProc = windows.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x0312: // WM_HOTKEY: кнопки громкости на клавиатуре (kioskbar_windows.go)
		go kbHotkey(wp)
		return 0
	case 0x0010: // WM_CLOSE
		return 0
	case 0x0112: // WM_SYSCOMMAND
		switch wp & 0xFFF0 {
		case 0xF060, 0xF020, 0xF120, 0xF010, 0xF000: // закрыть, свернуть, восстановить, переместить, размер
			return 0
		}
	}
	r, _, _ := procCallWinProc.Call(kioskPrevProc, hwnd, msg, wp, lp)
	return r
})

func kioskFullscreen(hwnd uintptr) {
	cx, _, _ := procSysMetrics.Call(0)                                         // SM_CXSCREEN
	cy, _, _ := procSysMetrics.Call(1)                                         // SM_CYSCREEN
	procSetWinLong.Call(hwnd, ^uintptr(15), 0x80000000|0x10000000)             // GWL_STYLE = WS_POPUP | WS_VISIBLE: без рамки и кнопок
	procSetWinPos.Call(hwnd, 0, 0, 0, cx, cy, 0x0020|0x0040)                   // SWP_FRAMECHANGED | SWP_SHOWWINDOW
	kioskPrevProc, _, _ = procSetWinLong.Call(hwnd, ^uintptr(3), kioskWndProc) // GWLP_WNDPROC
}

// kioskPower: «Выключить компьютер» и «Выйти из Windows» из заблокированной учётки.
func kioskPower(a string) {
	switch a {
	case "off":
		hiddenCmd("shutdown.exe", "/s", "/t", "0").Start()
	case "logoff":
		hiddenCmd("shutdown.exe", "/l").Start()
	}
}

// cmdKiosk: «qoldau.exe kiosk» — так Windows запускает Qoldau вместо рабочего стола у учётки «Сотрудник».
func cmdKiosk() {
	sharpDPI()
	kioskCleanOld()
	for {
		if kioskHandOff() {
			return // работает новая проверенная версия окна из папки учётки (kioskupd_windows.go)
		}
		if !openWindow(clientFind, true) {
			warn("Не найден компонент Windows «Microsoft Edge WebView2», без него Qoldau не открыть. Позовите директора.\n\nСейчас будет выполнен выход из Windows.")
			kioskPower("logoff")
			return
		}
		time.Sleep(2 * time.Second) // окно закрылось: обновилось (передаём работу новой версии) или сбой — открываем снова
	}
}
