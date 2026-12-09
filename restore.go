package main

import (
	"bufio"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Восстановление из резервной копии: qoldau.exe restore
// Перед запуском служба должна быть остановлена (это делает Vosstanovit.bat).
func cmdRestore() {
	in := bufio.NewReader(os.Stdin)
	ask := func(q string) string {
		fmt.Print(q)
		s, _ := in.ReadString('\n')
		return strings.TrimSpace(s)
	}
	mustInit()
	bdir := backupDir()
	db.Close()

	dbDir := filepath.Join(bdir, "db")
	entries, _ := os.ReadDir(dbDir)
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "qoldau-") && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) == 0 {
		fmt.Println("В папке", dbDir, "нет резервных копий.")
		return
	}
	if len(names) > 20 {
		names = names[:20]
	}
	fmt.Println("Резервные копии (сверху самая новая):")
	for i, n := range names {
		fmt.Printf("  %2d) %s\n", i+1, strings.TrimSuffix(strings.TrimPrefix(n, "qoldau-"), ".db"))
	}
	k, err := strconv.Atoi(ask("\nВведите номер копии и нажмите Enter: "))
	if err != nil || k < 1 || k > len(names) {
		fmt.Println("Неверный номер, ничего не изменено.")
		return
	}
	src := filepath.Join(dbDir, names[k-1])

	// проверяем, что копия целая
	test, err := sql.Open("sqlite", "file:"+src+"?mode=ro")
	var n int
	if err == nil {
		err = test.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
		var ok string
		if err == nil {
			test.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
			if ok != "ok" {
				err = fmt.Errorf("копия повреждена: %s", ok)
			}
		}
		test.Close()
	}
	if err != nil {
		fmt.Println("Эту копию нельзя использовать:", err)
		return
	}
	switch strings.ToLower(ask("Текущие данные будут заменены копией " + names[k-1] + ". Продолжить? Напишите Y и нажмите Enter: ")) {
	case "да", "д", "da", "y", "yes":
	default:
		fmt.Println("Отменено, ничего не изменено.")
		return
	}

	// текущую базу не удаляем, а откладываем в сторону
	aside := filepath.Join(dataDir, "before-restore-"+now().Format("2006-01-02_15-04-05"))
	os.MkdirAll(aside, 0o755)
	for _, suf := range []string{"", "-wal", "-shm"} {
		p := filepath.Join(dataDir, "qoldau.db"+suf)
		if _, err := os.Stat(p); err == nil {
			if err := os.Rename(p, filepath.Join(aside, "qoldau.db"+suf)); err != nil {
				fmt.Println("Не удалось отложить текущую базу (служба точно остановлена?):", err)
				return
			}
		}
	}
	if err := copyFile(src, filepath.Join(dataDir, "qoldau.db")); err != nil {
		fmt.Println("Ошибка копирования:", err)
		return
	}
	// возвращаем файлы документов, которых нет на месте
	restored, _ := mirrorFiles(filepath.Join(bdir, "files"), filesDir)
	fmt.Printf("\nГотово. База восстановлена из %s, возвращено файлов: %d.\n", names[k-1], restored)
	fmt.Println("Прежняя база сохранена в", aside)
}
