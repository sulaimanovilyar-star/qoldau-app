package main

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	names := listBackups(dbDir) // зашифрованные .db.enc и старые .db
	if len(names) == 0 {
		fmt.Println("В папке", dbDir, "нет резервных копий.")
		return
	}
	if len(names) > 20 {
		names = names[:20]
	}
	fmt.Println("Резервные копии (сверху самая новая):")
	for i, n := range names {
		fmt.Printf("  %2d) %s\n", i+1, backupStamp(n))
	}
	k, err := strconv.Atoi(ask("\nВведите номер копии и нажмите Enter: "))
	if err != nil || k < 1 || k > len(names) {
		fmt.Println("Неверный номер, ничего не изменено.")
		return
	}
	// расшифровываем во временный файл и проверяем, что копия целая
	tmp, err := prepareRestore(filepath.Join(dbDir, names[k-1]))
	if err != nil {
		fmt.Println("Эту копию нельзя использовать:", err)
		return
	}
	defer removeDBFiles(tmp) // после восстановления его уже нет: он стал базой
	switch strings.ToLower(ask("Текущие данные будут заменены копией " + backupStamp(names[k-1]) + ". Продолжить? Напишите Y и нажмите Enter: ")) {
	case "да", "д", "da", "y", "yes":
	default:
		fmt.Println("Отменено, ничего не изменено.")
		return
	}
	aside, err := finishRestore(tmp)
	if err != nil {
		fmt.Println(err)
		return
	}
	// возвращаем файлы документов, которых нет на месте
	restored, _ := mirrorFiles(filepath.Join(bdir, "files"), filesDir)
	if _, err := os.Stat(filepath.Join(bdir, "crm_files")); err == nil {
		n, _ := mirrorFiles(filepath.Join(bdir, "crm_files"), crmFilesDir())
		restored += n
	}
	fmt.Printf("\nГотово. База восстановлена из копии %s, возвращено файлов: %d.\n", backupStamp(names[k-1]), restored)
	fmt.Println("Прежняя база сохранена в", aside)
}

// prepareRestore кладёт копию src рядом с базой (data\restore.tmp): зашифрованную расшифровывает,
// старую незашифрованную просто копирует. Потом проверяет, что это целая база Qoldau.
func prepareRestore(src string) (string, error) {
	tmp := filepath.Join(dataDir, "restore.tmp")
	removeDBFiles(tmp)
	if err := decryptCopy(src, tmp); err != nil {
		removeDBFiles(tmp)
		if isEncrypted(src) {
			// чаще всего это новый сервер, где ещё не введён записанный ключ
			return "", fmt.Errorf("копия зашифрована, а ключ шифрования на этом сервере другой или не загружен (%v).\n"+
				"Введите записанный ключ: запустите от администратора %s set-key, затем восстановление ещё раз",
				err, filepath.Join(baseDir, "qoldau.exe"))
		}
		return "", err
	}
	if err := checkDBFile(tmp); err != nil {
		removeDBFiles(tmp)
		return "", err
	}
	return tmp, nil
}

// checkDBFile: файл открывается как база, в нём есть сотрудники и он не повреждён.
func checkDBFile(p string) error {
	test, err := sql.Open("sqlite", "file:"+p+"?mode=ro")
	if err != nil {
		return err
	}
	defer test.Close()
	var n int
	if err := test.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	var ok string
	test.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
	if ok != "ok" {
		return fmt.Errorf("копия повреждена: %s", ok)
	}
	return nil
}

// finishRestore откладывает текущую базу в data\before-restore-… и ставит на её место проверенную копию tmp.
func finishRestore(tmp string) (string, error) {
	// текущую базу не удаляем, а откладываем в сторону
	aside := filepath.Join(dataDir, "before-restore-"+now().Format("2006-01-02_15-04-05"))
	os.MkdirAll(aside, 0o755)
	var moved []string
	putBack := func() {
		for _, suf := range moved {
			os.Rename(filepath.Join(aside, "qoldau.db"+suf), filepath.Join(dataDir, "qoldau.db"+suf))
		}
	}
	for _, suf := range []string{"", "-wal", "-shm"} {
		p := filepath.Join(dataDir, "qoldau.db"+suf)
		if _, err := os.Stat(p); err == nil {
			if err := os.Rename(p, filepath.Join(aside, "qoldau.db"+suf)); err != nil {
				putBack()
				return "", fmt.Errorf("Не удалось отложить текущую базу (служба точно остановлена?): %v", err)
			}
			moved = append(moved, suf)
		}
	}
	os.Remove(tmp + "-wal") // проверка копии только читала её: эти файлы пустые
	os.Remove(tmp + "-shm")
	if err := os.Rename(tmp, filepath.Join(dataDir, "qoldau.db")); err != nil {
		putBack()
		return "", errors.New("Ошибка восстановления: " + err.Error())
	}
	return aside, nil
}

// removeDBFiles удаляет файл базы вместе с её -wal и -shm.
func removeDBFiles(p string) {
	for _, suf := range []string{"", "-wal", "-shm"} {
		os.Remove(p + suf)
	}
}
