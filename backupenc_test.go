package main

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// студент с приметным именем: по нему видно, читается ли база в копии
func backupTestStudent(t *testing.T, emp map[string]*client, name string) int64 {
	t.Helper()
	r := emp["docs"].ok("POST", "/api/students", map[string]any{"name": name})
	return int64(r["id"].(float64))
}

func studentName(t *testing.T, id int64) string {
	t.Helper()
	var n string
	if err := db.QueryRow(`SELECT name FROM students WHERE id=?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// restoreForTest делает то же, что «Vosstanovit-iz-kopii.bat» после ответа «Y».
func restoreForTest(t *testing.T, src string) string {
	t.Helper()
	db.Close()
	tmp, err := prepareRestore(src)
	if err != nil {
		t.Fatalf("копия не прошла проверку: %v", err)
	}
	aside, err := finishRestore(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if db, err = openDB(filepath.Join(dataDir, "qoldau.db")); err != nil {
		t.Fatal(err)
	}
	return aside
}

func TestBackupEncryptedRoundtrip(t *testing.T) {
	dir, emp := setupTeam(t)
	d2 := t.TempDir()
	dir.ok("POST", "/api/settings", map[string]string{"backup_dir2": d2})
	const secret = "Студент Для Проверки Шифра"
	sid := backupTestStudent(t, emp, secret)
	dir.ok("POST", "/api/backup", nil)

	var main string
	for _, d := range []string{backupDir(), d2} {
		m, _ := filepath.Glob(filepath.Join(d, "db", "qoldau-*"))
		if len(m) != 1 || !strings.HasSuffix(m[0], ".db.enc") {
			t.Fatalf("в %s должна быть одна зашифрованная копия: %v", d, m)
		}
		raw, _ := os.ReadFile(m[0])
		if !bytes.HasPrefix(raw, []byte(encMagic)) || bytes.Contains(raw, []byte("SQLite format 3")) || bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("копия %s не зашифрована", m[0])
		}
		// программа для баз SQLite её не открывает
		c, err := sql.Open("sqlite", "file:"+m[0]+"?mode=ro")
		if err == nil {
			var n int
			err = c.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
			c.Close()
		}
		if err == nil {
			t.Fatalf("зашифрованная копия %s открылась как база SQLite", m[0])
		}
		if main == "" {
			main = m[0]
		}
	}
	// незашифрованная промежуточная копия не остаётся ни в папке копий, ни рядом с базой
	if left, _ := filepath.Glob(filepath.Join(dataDir, "*.tmp")); len(left) > 0 {
		t.Fatalf("остались временные файлы: %v", left)
	}
	info := dir.ok("GET", "/api/settings", nil)["backup"].(map[string]any)
	if info["enc"] != true {
		t.Fatalf("«Настройки» должны показывать, что копии зашифрованы: %v", info)
	}

	// после копии данные поменялись; восстановление возвращает их как в копии
	var users int
	db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users)
	db.Exec(`UPDATE students SET name='Изменено после копии' WHERE id=?`, sid)
	aside := restoreForTest(t, main)
	if got := studentName(t, sid); got != secret {
		t.Fatalf("после восстановления имя %q, ждали %q", got, secret)
	}
	var users2 int
	db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users2)
	if users2 != users {
		t.Fatalf("сотрудников было %d, после восстановления %d", users, users2)
	}
	if _, err := os.Stat(filepath.Join(aside, "qoldau.db")); err != nil {
		t.Fatalf("прежняя база должна лежать в %s: %v", aside, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dataDir, "restore.tmp*")); len(left) > 0 {
		t.Fatalf("остались временные файлы: %v", left)
	}
}

func TestBackupOldPlainCopyRestores(t *testing.T) {
	_, emp := setupTeam(t)
	const name = "Студент Из Старой Копии"
	sid := backupTestStudent(t, emp, name)
	dbDir := filepath.Join(backupDir(), "db")
	os.MkdirAll(dbDir, 0o755)
	// старая копия, как их делали до шифрования: обычный файл базы
	old := filepath.Join(dbDir, "qoldau-"+now().Add(-time.Hour).Format("2006-01-02_15-04")+".db")
	if _, err := db.Exec(`VACUUM INTO ?`, old); err != nil {
		t.Fatal(err)
	}
	if err := doBackup(); err != nil {
		t.Fatal(err)
	}
	list := listBackups(dbDir)
	if len(list) != 2 || !strings.HasSuffix(list[0], ".db.enc") || list[1] != filepath.Base(old) {
		t.Fatalf("в списке сверху новая зашифрованная копия, под ней старая: %v", list)
	}
	db.Exec(`UPDATE students SET name='Изменено' WHERE id=?`, sid)
	restoreForTest(t, old)
	if got := studentName(t, sid); got != name {
		t.Fatalf("старая копия восстановилась неверно: %q", got)
	}
}

func TestBackupWrongOrMissingKey(t *testing.T) {
	dir, _ := setupTeam(t)
	d2 := t.TempDir()
	dir.ok("POST", "/api/settings", map[string]string{"backup_dir2": d2})
	if err := doBackup(); err != nil {
		t.Fatal(err)
	}
	dbDir := filepath.Join(backupDir(), "db")
	enc := filepath.Join(dbDir, listBackups(dbDir)[0])
	good := fileKey
	t.Cleanup(func() { fileKey, keyErr = good, "" })

	// чужой ключ: копия не восстанавливается, текущая база не тронута, подсказка про set-key
	fileKey = make([]byte, 32)
	rand.Read(fileKey)
	if _, err := prepareRestore(enc); err == nil || !strings.Contains(err.Error(), "set-key") {
		t.Fatalf("с чужим ключом должна быть ошибка с подсказкой set-key: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dataDir, "restore.tmp*")); len(left) > 0 {
		t.Fatalf("остались временные файлы: %v", left)
	}

	// ключ пропал, а копии зашифрованы: новый ключ не создаётся (иначе копии больше не открыть)
	fileKey = nil
	os.Rename(keyPath(), keyPath()+".away")
	if err := loadOrCreateKey(); err == nil || fileKey != nil {
		t.Fatal("ключа нет, а копии зашифрованы: новый ключ создавать нельзя")
	}
	if _, err := os.Stat(keyPath()); err == nil {
		t.Fatal("новый файл ключа не должен появиться")
	}

	// без ключа копия всё равно делается, но только в первую папку и обычным файлом;
	// на второй диск (флешку) незашифрованная копия не кладётся
	old := now
	now = func() time.Time { return old().Add(2 * time.Minute) }
	t.Cleanup(func() { now = old })
	if err := doBackup(); err != nil {
		t.Fatal(err)
	}
	if l := listBackups(dbDir); len(l) != 2 || !strings.HasSuffix(l[0], ".db") || strings.HasSuffix(l[0], ".enc") {
		t.Fatalf("без ключа в первой папке должна появиться обычная копия: %v", l)
	}
	if l := listBackups(filepath.Join(d2, "db")); len(l) != 1 {
		t.Fatalf("без ключа во вторую папку ничего не кладём: %v", l)
	}
	if setting("last_backup2_error") == "" {
		t.Fatal("директор должен видеть, что вторая копия не сделана")
	}
	if info := dir.ok("GET", "/api/settings", nil)["backup"].(map[string]any); info["enc"] != false {
		t.Fatalf("«Настройки» должны показать, что копии не шифруются: %v", info)
	}
}

func TestEncryptOldBackups(t *testing.T) {
	dir, emp := setupTeam(t)
	d2 := t.TempDir()
	dir.ok("POST", "/api/settings", map[string]string{"backup_dir2": d2})
	const name = "Студент Из Открытой Копии"
	sid := backupTestStudent(t, emp, name)
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	plainCopy := func(p string) {
		t.Helper()
		if _, err := db.Exec(`VACUUM INTO ?`, p); err != nil {
			t.Fatal(err)
		}
	}
	n := now()
	stamp := func(ago time.Duration) string { return n.Add(-ago).Format("2006-01-02_15-04") }
	// открытые копии из прежних версий: в первой папке и на «флешке»
	var plains []string
	for i, d := range []string{backupDir(), d2} {
		dbDir := filepath.Join(d, "db")
		os.MkdirAll(dbDir, 0o755)
		for _, ago := range []time.Duration{time.Hour, 26 * time.Hour, 5 * 24 * time.Hour} {
			p := filepath.Join(dbDir, "qoldau-"+stamp(ago+time.Duration(i)*time.Minute)+".db")
			plainCopy(p)
			plains = append(plains, p)
		}
	}
	dbDir := filepath.Join(backupDir(), "db")
	// прошлый раз прервался после шифрования, но до удаления открытой: открытую можно удалить
	sameP := filepath.Join(dbDir, "qoldau-"+stamp(3*time.Hour)+".db")
	plainCopy(sameP)
	if err := encryptCopy(sameP, sameP+".enc"); err != nil {
		t.Fatal(err)
	}
	// в ту же минуту есть другая зашифрованная копия: открытую не трогаем, её уберёт обычная чистка
	otherP := filepath.Join(dbDir, "qoldau-"+stamp(4*time.Hour)+".db")
	plainCopy(otherP)
	other := filepath.Join(t.TempDir(), "other")
	os.WriteFile(other, []byte("другая копия"), 0o644)
	if err := encryptCopy(other, otherP+".enc"); err != nil {
		t.Fatal(err)
	}
	// обрывок прерванной записи
	stale := filepath.Join(d2, "db", "qoldau-"+stamp(2*time.Hour)+".db.enc.enc.tmp")
	os.WriteFile(stale, []byte("half"), 0o644)

	// без ключа ничего не трогаем
	good := fileKey
	fileKey = nil
	encryptOldBackups()
	fileKey = good
	for _, p := range plains {
		if !exists(p) || exists(p+".enc") {
			t.Fatalf("без ключа старые копии не трогаем: %s", p)
		}
	}

	encryptOldBackups()
	for _, p := range plains {
		if exists(p) {
			t.Fatalf("открытая копия осталась: %s", p)
		}
		raw, err := os.ReadFile(p + ".enc")
		if err != nil || !bytes.HasPrefix(raw, []byte(encMagic)) || bytes.Contains(raw, []byte("SQLite format 3")) || bytes.Contains(raw, []byte(name)) {
			t.Fatalf("копия %s не зашифрована: %v", p, err)
		}
	}
	if exists(sameP) || !exists(sameP+".enc") {
		t.Fatal("открытая копия, у которой уже есть такая же зашифрованная, должна удалиться")
	}
	if !exists(otherP) || !exists(otherP+".enc") {
		t.Fatal("копии одной минуты с разным содержимым не трогаем")
	}
	if exists(stale) {
		t.Fatal("обрывок прерванной записи должен удалиться")
	}
	if left, _ := filepath.Glob(filepath.Join(dbDir, "*.tmp")); len(left) > 0 {
		t.Fatalf("остались временные файлы: %v", left)
	}
	// зашифрованная старая копия восстанавливается с теми же данными
	db.Exec(`UPDATE students SET name='Изменено' WHERE id=?`, sid)
	restoreForTest(t, plains[len(plains)-1]+".enc")
	if got := studentName(t, sid); got != name {
		t.Fatalf("после восстановления имя %q, ждали %q", got, name)
	}
}

func TestPruneMixedBackups(t *testing.T) {
	setupTeam(t)
	pd := t.TempDir()
	mk := func(t0 time.Time, ext string) string {
		n := "qoldau-" + t0.Format("2006-01-02_15-04") + ext
		os.WriteFile(filepath.Join(pd, n), []byte("x"), 0o644)
		return n
	}
	n := now()
	fresh := []string{mk(n.Add(-time.Hour), ".db.enc"), mk(n.Add(-2*time.Hour), ".db.enc"), mk(n.Add(-30*time.Hour), ".db")}
	day := n.AddDate(0, 0, -5)
	day = time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, day.Location())
	lateEnc, earlyPlain := mk(day.Add(time.Hour), ".db.enc"), mk(day, ".db")
	oldEnc, oldPlain := mk(n.AddDate(0, 0, -60), ".db.enc"), mk(n.AddDate(0, 0, -61), ".db")
	other := "qoldau-notes.txt"
	os.WriteFile(filepath.Join(pd, other), []byte("x"), 0o644)
	pruneBackups(pd, 30)
	exists := func(f string) bool { _, err := os.Stat(filepath.Join(pd, f)); return err == nil }
	for _, f := range append(fresh, lateEnc, other) {
		if !exists(f) {
			t.Fatalf("удалено лишнее: %s", f)
		}
	}
	for _, f := range []string{earlyPlain, oldEnc, oldPlain} {
		if exists(f) {
			t.Fatalf("должна удалиться: %s", f)
		}
	}
}
