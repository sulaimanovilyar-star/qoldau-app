package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var backupMu sync.Mutex

func backupDir() string {
	d := strings.TrimSpace(setting("backup_dir"))
	if d == "" {
		d = filepath.Join(baseDir, "backups")
	}
	return d
}

func setSetting(k, v string) {
	db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
}

// Раз в день после 13:00 (или сразу, если пропустили больше суток).
func maybeBackup() {
	last := setting("last_backup")
	t := now()
	if last != "" {
		lt := parseTS(last)
		if lt.Format(dayLayout) == t.Format(dayLayout) {
			return
		}
		if t.Hour() < 13 && t.Sub(lt) < 36*time.Hour {
			return
		}
	} else if t.Hour() < 13 {
		// первая копия — сразу после установки, чтобы проверить, что всё работает
	}
	if err := doBackup(); err != nil {
		log.Printf("Резервная копия не сделана: %v", err)
	}
}

func doBackup() error {
	backupMu.Lock()
	defer backupMu.Unlock()
	dir := backupDir()
	err := func() error {
		dbDir := filepath.Join(dir, "db")
		if err := os.MkdirAll(dbDir, 0o755); err != nil {
			return fmt.Errorf("не могу создать папку %s: %v", dir, err)
		}
		name := filepath.Join(dbDir, "qoldau-"+now().Format("2006-01-02_15-04")+".db")
		os.Remove(name)
		if _, err := db.Exec(`VACUUM INTO ?`, name); err != nil {
			return fmt.Errorf("копия базы: %v", err)
		}
		copied, err := mirrorFiles(filesDir, filepath.Join(dir, "files"))
		if err != nil {
			return fmt.Errorf("копия файлов: %v", err)
		}
		pruneBackups(dbDir, settingInt("backup_keep"))
		log.Printf("Резервная копия готова: %s (новых файлов %d)", name, copied)
		return nil
	}()
	if err != nil {
		setSetting("last_backup_error", now().Format("02.01.2006 15:04")+": "+err.Error())
		return err
	}
	setSetting("last_backup", nowS())
	setSetting("last_backup_error", "")
	return nil
}

// Файлы документов никогда не меняются (новая версия = новый файл), поэтому копируем только новые.
func mirrorFiles(src, dst string) (int, error) {
	n := 0
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if st, err := os.Stat(target); err == nil && st.Size() == info.Size() {
			return nil
		}
		if err := copyFile(p, target); err != nil {
			return err
		}
		n++
		return nil
	})
	return n, err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	return os.Rename(tmp, dst)
}

func pruneBackups(dir string, keepDays int) {
	if keepDays <= 0 {
		keepDays = 30
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "qoldau-") && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	cut := now().AddDate(0, 0, -keepDays).Format("2006-01-02")
	for i, n := range names {
		if i >= len(names)-3 { // последние три копии не трогаем никогда
			break
		}
		if n[len("qoldau-"):len("qoldau-")+10] < cut {
			os.Remove(filepath.Join(dir, n))
		}
	}
}

func lastBackupInfo() map[string]any {
	return map[string]any{"last": setting("last_backup"), "error": setting("last_backup_error"), "dir": backupDir()}
}

func hBackupNow(w http.ResponseWriter, r *http.Request, u *User) {
	if err := doBackup(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, lastBackupInfo())
}

// ---------- настройки ----------

var editableSettings = map[string]string{
	"work_start": "time", "work_end": "time", "lunch_start": "time", "lunch_end": "time", "late_after": "time",
	"dl_docs": "int", "dl_visa": "int", "dl_travel": "int", "limit_wc": "int", "forgot_days": "int", "limit_brk": "int",
	"fine_late": "int", "fine_overdue": "int", "fine_break": "int", "overtime_coef": "float",
	"backup_dir": "path", "backup_keep": "int", "session_hours": "int", "company": "text",
}

func hSettings(w http.ResponseWriter, r *http.Request, u *User) {
	out := map[string]string{}
	for k := range editableSettings {
		out[k] = setting(k)
	}
	writeJSON(w, map[string]any{"settings": out, "backup": lastBackupInfo(), "addresses": lanIPs(), "port": cfg.Port, "version": Version, "base": baseDir})
}

func hSaveSettings(w http.ResponseWriter, r *http.Request, u *User) {
	var in map[string]string
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	for k, v := range in {
		typ, ok := editableSettings[k]
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch typ {
		case "time":
			if _, err := time.Parse("15:04", v); err != nil {
				fail(w, 400, "Время в формате ЧЧ:ММ, например 10:00")
				return
			}
		case "int":
			if n, err := strconv.Atoi(v); err != nil || n < 0 {
				fail(w, 400, "Нужно целое число: "+k)
				return
			}
		case "float":
			if f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err != nil || f < 0 {
				fail(w, 400, "Нужно число: "+k)
				return
			}
			v = strings.ReplaceAll(v, ",", ".")
		case "path":
			if v != "" {
				if err := os.MkdirAll(v, 0o755); err != nil {
					fail(w, 400, "Не могу создать папку для копий: "+err.Error())
					return
				}
			}
		}
		setSetting(k, v)
	}
	writeJSON(w, map[string]any{"ok": true})
}
