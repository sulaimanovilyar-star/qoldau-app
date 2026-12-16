package main

// Старая версия программы сотрудника удаляется полностью. После установки или обновления окна на
// компьютере сотрудника остаётся одна программа — %LOCALAPPDATA%\Programs\Qoldau\Qoldau.exe. Убираются:
//   - отодвинутая прежняя программа (Qoldau.exe.old-…, placeExe) и недописанная копия (Qoldau.exe.tmp);
//   - скачанные окном обновления (%LOCALAPPDATA%\Qoldau\update);
//   - файл установки, который строка установки скачала во временную папку (%TEMP%\Qoldau-setup.exe);
//   - старые установочные файлы Qoldau-<версия>.exe в «Загрузках» и на рабочем столе — только не новее
//     этой версии и только если это действительно программа Qoldau (видно по сведениям о сборке внутри
//     файла; файл при этом не запускается).
// Вход в программу и WhatsApp — данные сотрудника, а не программа: они остаются.
// Окна прежней версии закрываются при установке (closeOldWindows, clientclean_windows.go).

import (
	"debug/buildinfo"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var installerName = regexp.MustCompile(`(?i)^Qoldau-(\d+\.\d+\.\d+)(-[0-9a-z.]+)?( \(\d+\))?\.exe$`)

// clientDirs: где на компьютере сотрудника лежат файлы программы.
type clientDirs struct {
	Programs string   // папка программы сотрудника
	Update   string   // скачанные окном обновления
	Temp     string   // временная папка (файл установки)
	User     []string // «Загрузки» и рабочий стол: старые установочные файлы
}

// oldClientFiles: что удалить. self — запущенная сейчас программа (её не трогаем), cur — её версия,
// ours — файл действительно программа Qoldau.
func oldClientFiles(d clientDirs, self, cur string, ours func(string) bool) []string {
	var out []string
	add := func(p string) {
		if !strings.EqualFold(filepath.Clean(p), filepath.Clean(self)) {
			out = append(out, p)
		}
	}
	glob := func(pattern string) []string {
		m, _ := filepath.Glob(pattern)
		return m
	}
	exe := filepath.Join(d.Programs, "Qoldau.exe")
	for _, p := range glob(exe + ".old-*") {
		add(p)
	}
	if _, err := os.Stat(exe + ".tmp"); err == nil {
		add(exe + ".tmp")
	}
	if d.Update != "" {
		for _, p := range glob(filepath.Join(d.Update, "Qoldau-*")) {
			add(p) // папку update пишет только окно Qoldau
		}
	}
	if d.Temp != "" {
		for _, p := range glob(filepath.Join(d.Temp, "Qoldau-setup*.exe")) {
			if ours(p) {
				add(p)
			}
		}
	}
	for _, dir := range d.User {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			m := installerName.FindStringSubmatch(e.Name())
			if m == nil || e.IsDir() || newerVersion(m[1]+m[2], cur) { // новее этой: её ещё будут ставить
				continue
			}
			if p := filepath.Join(dir, e.Name()); ours(p) {
				add(p)
			}
		}
	}
	return out
}

// isQoldauExe: файл — сборка этой программы (модуль qoldau). Сведения о сборке читаются из файла,
// сам файл не запускается.
func isQoldauExe(p string) bool {
	bi, err := buildinfo.ReadFile(p)
	return err == nil && bi.Main.Path == "qoldau"
}
