//go:build windows

package main

// Запись запретов в настройки (ветку реестра) учётки «Сотрудник».
//
// Учётка сейчас в Windows — её ветка уже открыта как HKEY_USERS\<SID>, пишем обычным образом.
// Учётка не в Windows — правим её файл NTUSER.DAT напрямую библиотекой offreg.dll (есть в Windows 10 и 11).
// Обычная загрузка файла в реестр (reg load) здесь не годится: новая учётка — копия шаблона Windows,
// и у неё тот же номер журнала изменений реестра, что у открытой учётки директора; Windows отвечает
// «параметр задан неверно». offreg читает файл сам и сохраняет новый, чистый файл с теми же настройками.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// regEditor — куда пишутся запреты: открытая ветка реестра или файл учётки.
type regEditor interface {
	setDWord(key, name string, v uint32) error
	setString(key, name, v string) error
	deleteValue(key, name string)
	deleteKey(key string)
	protect(key string, sd *windows.SECURITY_DESCRIPTOR) error // ветка и всё внутри неё
}

// kioskSDDL: ветки с запретами принадлежат администраторам, сотрудник их только читает.
func kioskSDDL(sid string) string {
	return "O:BAD:P(A;CI;KA;;;SY)(A;CI;KA;;;BA)(A;CI;KR;;;" + sid + ")"
}

// kioskProtected: ветки, которые сотрудник только читает.
var kioskProtected = []string{`Software\Microsoft\Windows\CurrentVersion\Policies`, `Software\Policies`}

// applyKioskPolicies ставит (on) или снимает запреты.
func applyKioskPolicies(ed regEditor, on bool, exe, sid string) error {
	for _, v := range kioskPolicies(exe) {
		if !on {
			ed.deleteValue(v.key, v.name)
			continue
		}
		var err error
		if v.str != "" {
			err = ed.setString(v.key, v.name, v.str)
		} else {
			err = ed.setDWord(v.key, v.name, v.num)
		}
		if err != nil {
			return fmt.Errorf("не получилось записать настройку %s: %v", v.name, err)
		}
	}
	if !on {
		ed.deleteKey(polExplorer + `\RestrictRun`)
		for _, g := range kioskNoWrite {
			ed.deleteKey(polRemovable + g)
		}
		return nil
	}
	sd, err := windows.SecurityDescriptorFromString(kioskSDDL(sid))
	if err != nil {
		return err
	}
	for _, k := range kioskProtected {
		if err := ed.protect(k, sd); err != nil {
			return fmt.Errorf("не получилось закрыть настройки от изменения: %v", err)
		}
	}
	return nil
}

// editKioskHive открывает настройки учётки и вызывает f.
// loggedIn — учётка сейчас в Windows (запреты включатся при её следующем входе).
func editKioskHive(sid, profile string, f func(regEditor) error) (loggedIn bool, err error) {
	if k, err := registry.OpenKey(registry.USERS, sid, registry.ALL_ACCESS); err == nil {
		defer k.Close()
		return true, f(liveHive{root: k, name: `USERS\` + sid})
	}
	return false, editHiveFile(filepath.Join(profile, "NTUSER.DAT"), f)
}

// ---------- открытая ветка реестра ----------

type liveHive struct {
	root registry.Key
	name string // для прав: USERS\<SID>
}

func (l liveHive) set(key string, f func(k registry.Key) error) error {
	k, _, err := registry.CreateKey(l.root, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return f(k)
}

func (l liveHive) setDWord(key, name string, v uint32) error {
	return l.set(key, func(k registry.Key) error { return k.SetDWordValue(name, v) })
}

func (l liveHive) setString(key, name, v string) error {
	return l.set(key, func(k registry.Key) error { return k.SetStringValue(name, v) })
}

func (l liveHive) deleteValue(key, name string) {
	if k, err := registry.OpenKey(l.root, key, registry.SET_VALUE); err == nil {
		k.DeleteValue(name)
		k.Close()
	}
}

func (l liveHive) deleteKey(key string) { registry.DeleteKey(l.root, key) }

func (l liveHive) protect(key string, sd *windows.SECURITY_DESCRIPTOR) error {
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	owner, _, _ := sd.Owner()
	name := l.name + `\` + key
	// права на ветку Windows сама переносит на всё, что внутри
	err = windows.SetNamedSecurityInfo(name, windows.SE_REGISTRY_KEY,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, dacl, nil)
	if err != nil {
		err = windows.SetNamedSecurityInfo(name, windows.SE_REGISTRY_KEY,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	}
	return err
}

// ---------- файл учётки через offreg.dll ----------

var (
	offreg           = windows.NewLazySystemDLL("offreg.dll")
	procOROpenHive   = offreg.NewProc("OROpenHive")
	procORCloseHive  = offreg.NewProc("ORCloseHive")
	procORSaveHive   = offreg.NewProc("ORSaveHive")
	procOROpenKey    = offreg.NewProc("OROpenKey")
	procORCreateKey  = offreg.NewProc("ORCreateKey")
	procORCloseKey   = offreg.NewProc("ORCloseKey")
	procORDeleteKey  = offreg.NewProc("ORDeleteKey")
	procORSetValue   = offreg.NewProc("ORSetValue")
	procORGetValue   = offreg.NewProc("ORGetValue")
	procORDeleteVal  = offreg.NewProc("ORDeleteValue")
	procORSetKeySec  = offreg.NewProc("ORSetKeySecurity")
	procORGetKeySec  = offreg.NewProc("ORGetKeySecurity")
	procOREnumKey    = offreg.NewProc("OREnumKey")
	errOffregMissing = errors.New("в этой Windows нет библиотеки offreg.dll для правки настроек учётки. Напишите, сделаю другой способ")
)

func orErr(r uintptr) error {
	if r == 0 {
		return nil
	}
	return fmt.Errorf("%v (код %d)", syscall.Errno(r), r)
}

type offHive struct{ root uintptr }

func (o offHive) open(key string, create bool) (uintptr, error) {
	if !create {
		var h uintptr
		r, _, _ := procOROpenKey.Call(o.root, uintptr(unsafe.Pointer(wstr(key))), uintptr(unsafe.Pointer(&h)))
		return h, orErr(r)
	}
	// offreg создаёт за раз только одну ветку: идём по пути по одной
	cur := o.root
	for _, part := range strings.Split(key, `\`) {
		var h uintptr
		var disp uint32
		r, _, _ := procORCreateKey.Call(cur, uintptr(unsafe.Pointer(wstr(part))), 0, 0, 0, uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(&disp)))
		if cur != o.root {
			procORCloseKey.Call(cur)
		}
		if r != 0 {
			return 0, orErr(r)
		}
		cur = h
	}
	return cur, nil
}

func (o offHive) setValue(key, name string, typ uint32, data []byte) error {
	h, err := o.open(key, true)
	if err != nil {
		return err
	}
	defer procORCloseKey.Call(h)
	r, _, _ := procORSetValue.Call(h, uintptr(unsafe.Pointer(wstr(name))), uintptr(typ), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	return orErr(r)
}

func (o offHive) setDWord(key, name string, v uint32) error {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return o.setValue(key, name, registry.DWORD, b)
}

func (o offHive) setString(key, name, v string) error {
	u := utf16.Encode([]rune(v + "\x00"))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[i*2:], c)
	}
	return o.setValue(key, name, registry.SZ, b)
}

func (o offHive) deleteValue(key, name string) {
	if h, err := o.open(key, false); err == nil {
		procORDeleteVal.Call(h, uintptr(unsafe.Pointer(wstr(name))))
		procORCloseKey.Call(h)
	}
}

func (o offHive) deleteKey(key string) {
	procORDeleteKey.Call(o.root, uintptr(unsafe.Pointer(wstr(key))))
}

// protect ставит права на ветку и на каждую ветку внутри: offreg сам их вниз не переносит.
func (o offHive) protect(key string, sd *windows.SECURITY_DESCRIPTOR) error {
	h, err := o.open(key, true)
	if err != nil {
		return err
	}
	defer procORCloseKey.Call(h)
	return o.protectTree(h, sd, 0)
}

func (o offHive) protectTree(h uintptr, sd *windows.SECURITY_DESCRIPTOR, depth int) error {
	if r, _, _ := procORSetKeySec.Call(h, uintptr(windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION), uintptr(unsafe.Pointer(sd))); r != 0 {
		return orErr(r)
	}
	if depth > 30 {
		return nil
	}
	var names []string
	for i := uint32(0); ; i++ {
		buf := make([]uint16, 512)
		n := uint32(len(buf))
		r, _, _ := procOREnumKey.Call(h, uintptr(i), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), 0, 0, 0)
		if r != 0 {
			break // ERROR_NO_MORE_ITEMS
		}
		names = append(names, windows.UTF16ToString(buf[:n]))
	}
	for _, n := range names {
		var c uintptr
		if r, _, _ := procOROpenKey.Call(h, uintptr(unsafe.Pointer(wstr(n))), uintptr(unsafe.Pointer(&c))); r != 0 {
			continue
		}
		err := o.protectTree(c, sd, depth+1)
		procORCloseKey.Call(c)
		if err != nil {
			return err
		}
	}
	return nil
}

// editHiveFile правит файл настроек учётки (её сейчас нет в Windows): offreg открывает файл,
// f пишет запреты, offreg сохраняет новый файл, и он встаёт на место старого. Старый файл и его
// журналы откладываются рядом с пометкой .qoldau-old-… (журналы от старого файла к новому не подходят).
func editHiveFile(hive string, f func(regEditor) error) error {
	if procOROpenHive.Find() != nil {
		return errOffregMissing
	}
	if !fileExists(hive) {
		// папка учётки есть, а файла настроек нет: берём его у шаблона новых учёток, как делает сама Windows
		if err := copyFile(defaultUserHive(), hive); err != nil {
			return fmt.Errorf("в папке учётки нет файла настроек %s, и скопировать его не получилось: %v", hive, err)
		}
	}
	var h uintptr
	if r, _, _ := procOROpenHive.Call(uintptr(unsafe.Pointer(wstr(hive))), uintptr(unsafe.Pointer(&h))); r != 0 {
		return fmt.Errorf("не открылся файл настроек учётки: %v; %s", orErr(r), hiveFiles(filepath.Dir(hive)))
	}
	if err := f(offHive{root: h}); err != nil {
		procORCloseHive.Call(h)
		return err
	}
	tmp := hive + ".qoldau-new"
	os.Remove(tmp)
	var serr error
	for _, v := range [][2]uintptr{{10, 0}, {6, 3}, {6, 1}} { // версия Windows, для которой сохранить файл
		r, _, _ := procORSaveHive.Call(h, uintptr(unsafe.Pointer(wstr(tmp))), v[0], v[1])
		if serr = orErr(r); serr == nil {
			break
		}
		os.Remove(tmp)
	}
	procORCloseHive.Call(h)
	if serr != nil {
		return fmt.Errorf("не сохранился файл настроек учётки: %v", serr)
	}
	copyFileSecurity(hive, tmp)

	dir := filepath.Dir(hive)
	stamp := ".qoldau-old-" + time.Now().Format("2006-01-02_150405")
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := strings.ToUpper(e.Name())
		if strings.Contains(n, ".QOLDAU-") || !(n == "NTUSER.DAT" || strings.HasPrefix(n, "NTUSER.DAT.") || strings.HasPrefix(n, "NTUSER.DAT{")) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if err := os.Rename(p, p+stamp); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("файл настроек учётки занят (%s): %v. Перезагрузите компьютер и повторите", e.Name(), err)
		}
	}
	if err := os.Rename(tmp, hive); err != nil {
		os.Rename(hive+stamp, hive) // вернуть старый, чтобы учётка не осталась без настроек
		return fmt.Errorf("не получилось поставить новый файл настроек: %v", err)
	}
	hideFile(hive)
	return nil
}

// copyFileSecurity: новому файлу настроек — те же владелец и права, что у старого.
func copyFileSecurity(from, to string) {
	sd, err := windows.GetNamedSecurityInfo(from, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.GROUP_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return
	}
	owner, _, _ := sd.Owner()
	group, _, _ := sd.Group()
	dacl, _, _ := sd.DACL()
	enablePrivileges("SeRestorePrivilege") // чтобы владельцем стал сотрудник, а не администратор
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if owner != nil {
		info |= windows.OWNER_SECURITY_INFORMATION
	}
	if group != nil {
		info |= windows.GROUP_SECURITY_INFORMATION
	}
	if windows.SetNamedSecurityInfo(to, windows.SE_FILE_OBJECT, info, owner, group, dacl, nil) != nil {
		windows.SetNamedSecurityInfo(to, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// hiveFiles: файлы настроек в папке учётки с размерами и заголовком NTUSER.DAT — для поиска причины по kiosk-log.txt.
func hiveFiles(profile string) string {
	ents, err := os.ReadDir(profile)
	if err != nil {
		return "папка не читается: " + err.Error()
	}
	var out []string
	for _, e := range ents {
		if !strings.HasPrefix(strings.ToUpper(e.Name()), "NTUSER") {
			continue
		}
		s := e.Name()
		if fi, err := e.Info(); err == nil {
			s += fmt.Sprintf(" (%d байт)", fi.Size())
		}
		out = append(out, s)
	}
	if f, err := os.Open(filepath.Join(profile, "NTUSER.DAT")); err == nil {
		b := make([]byte, 32)
		if n, _ := f.Read(b); n >= 28 {
			out = append(out, fmt.Sprintf("заголовок %q, seq %d/%d, формат %d.%d", b[:4],
				binary.LittleEndian.Uint32(b[4:]), binary.LittleEndian.Uint32(b[8:]), binary.LittleEndian.Uint32(b[20:]), binary.LittleEndian.Uint32(b[24:])))
		}
		f.Close()
	}
	return "в папке учётки: " + strings.Join(out, "; ")
}

// readHiveValue читает значение из файла настроек (для проверок): строка или число.
func readHiveValue(hive, key, name string) (string, error) {
	if procOROpenHive.Find() != nil {
		return "", errOffregMissing
	}
	var h uintptr
	if r, _, _ := procOROpenHive.Call(uintptr(unsafe.Pointer(wstr(hive))), uintptr(unsafe.Pointer(&h))); r != 0 {
		return "", orErr(r)
	}
	defer procORCloseHive.Call(h)
	var typ, n uint32
	buf := make([]byte, 2048)
	n = uint32(len(buf))
	r, _, _ := procORGetValue.Call(h, uintptr(unsafe.Pointer(wstr(key))), uintptr(unsafe.Pointer(wstr(name))),
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return "", orErr(r)
	}
	if typ == registry.DWORD && n >= 4 {
		return fmt.Sprint(binary.LittleEndian.Uint32(buf)), nil
	}
	u := make([]uint16, n/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(buf[i*2:])
	}
	return windows.UTF16ToString(u), nil
}

// readHiveSDDL: права на ветку в файле настроек (для проверок).
func readHiveSDDL(hive, key string) (string, error) {
	var h, k uintptr
	if r, _, _ := procOROpenHive.Call(uintptr(unsafe.Pointer(wstr(hive))), uintptr(unsafe.Pointer(&h))); r != 0 {
		return "", orErr(r)
	}
	defer procORCloseHive.Call(h)
	if r, _, _ := procOROpenKey.Call(h, uintptr(unsafe.Pointer(wstr(key))), uintptr(unsafe.Pointer(&k))); r != 0 {
		return "", orErr(r)
	}
	defer procORCloseKey.Call(k)
	buf := make([]byte, 4096)
	n := uint32(len(buf))
	if r, _, _ := procORGetKeySec.Call(k, uintptr(windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		return "", orErr(r)
	}
	sd := (*windows.SECURITY_DESCRIPTOR)(unsafe.Pointer(&buf[0]))
	return sd.String(), nil
}
