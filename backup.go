package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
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

// Копия каждый час (настройка backup_hours). Копии за последние 2 суток хранятся все,
// более старые — по одной на день, в течение backup_keep дней.
func maybeBackup() {
	last := setting("last_backup")
	every := settingInt("backup_hours")
	if every <= 0 {
		every = 1
	}
	if last != "" && now().Sub(parseTS(last)) < time.Duration(every)*time.Hour-2*time.Minute {
		return
	}
	if err := doBackup(); err != nil {
		log.Printf("Резервная копия не сделана: %v", err)
		return
	}
	// копии из прежних версий лежат открытыми: шифруем их в фоне, по одной, не задерживая работу
	go encryptOldBackups()
}

var oldBackupsMu sync.Mutex // шифрование старых копий идёт только одно

// encryptOldBackups шифрует копии базы из версий до шифрования копий (qoldau-….db) в обеих папках,
// в том числе на флешке, и удаляет открытые. Каждая копия — под backupMu: очередная копия
// ждёт не дольше одного файла. Что не получилось (флешку вынули, места нет), повторится после следующей копии.
func encryptOldBackups() {
	if fileKey == nil || !oldBackupsMu.TryLock() {
		return
	}
	defer oldBackupsMu.Unlock()
	done, failed := 0, 0
	var lastErr error
	for _, d := range []string{backupDir(), strings.TrimSpace(setting("backup_dir2"))} {
		if d == "" {
			continue
		}
		dbDir := filepath.Join(d, "db")
		backupMu.Lock()
		removeStaleTmp(dbDir)
		backupMu.Unlock()
		for _, n := range listBackups(dbDir) {
			if !strings.HasSuffix(n, backupExtPlain) {
				continue
			}
			backupMu.Lock()
			ok, err := encryptOldBackup(filepath.Join(dbDir, n))
			backupMu.Unlock()
			if err != nil {
				failed++
				lastErr = fmt.Errorf("%s: %v", n, err)
			} else if ok {
				done++
			}
		}
	}
	if done > 0 {
		log.Printf("Зашифровано старых копий базы: %d", done)
	}
	if failed > 0 {
		log.Printf("Не удалось зашифровать старых копий базы: %d (последняя ошибка %v), попробую после следующей копии", failed, lastErr)
	}
}

// encryptOldBackup шифрует одну старую копию qoldau-….db в qoldau-….db.enc. Открытую удаляет,
// только когда зашифрованная расшифровывается точно в такой же файл. true — открытой больше нет.
func encryptOldBackup(plain string) (bool, error) {
	if _, err := os.Stat(plain); err != nil {
		return false, nil // её уже убрала чистка
	}
	want, err := contentHash(plain)
	if err != nil {
		return false, err
	}
	enc := strings.TrimSuffix(plain, backupExtPlain) + backupExtEnc
	if _, err := os.Stat(enc); err == nil {
		// зашифрованная копия той же минуты уже есть: прошлый раз прервался перед удалением
		// открытой, или копию сделали дважды за минуту. Открытую удаляем, только если это та же копия.
		if got, err := contentHash(enc); err == nil && bytes.Equal(got, want) {
			return true, os.Remove(plain)
		}
		return false, nil // другая копия той же минуты: открытую уберёт обычная чистка
	}
	if err := encryptCopy(plain, enc); err != nil {
		return false, err
	}
	if got, err := contentHash(enc); err != nil || !bytes.Equal(got, want) {
		os.Remove(enc)
		if err == nil {
			err = errors.New("зашифрованная копия не совпала с открытой, открытая оставлена")
		}
		return false, err
	}
	return true, os.Remove(plain)
}

// contentHash: SHA-256 содержимого файла; зашифрованный сначала расшифровывается.
func contentHash(p string) ([]byte, error) {
	r, _, c, err := openDoc(p)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// removeStaleTmp удаляет обрывки записи копий (служба остановилась посреди копии).
// Вызывать под backupMu: тогда никакая копия в эту папку сейчас не пишется.
func removeStaleTmp(dbDir string) {
	entries, _ := os.ReadDir(dbDir)
	for _, e := range entries {
		if n := e.Name(); !e.IsDir() && strings.HasPrefix(n, backupPrefix) && strings.HasSuffix(n, ".tmp") {
			os.Remove(filepath.Join(dbDir, n))
		}
	}
}

// Имена копий базы: qoldau-2026-12-15_10-00.db.enc — зашифрованная (так делаются все новые),
// qoldau-2026-12-15_10-00.db — старая, из версий до шифрования копий. Восстановить можно обе.
const (
	backupPrefix   = "qoldau-"
	backupExtEnc   = ".db.enc"
	backupExtPlain = ".db"
)

// backupStamp: «qoldau-2026-12-15_10-00.db.enc» → «2026-12-15_10-00»; не копия базы → "".
func backupStamp(name string) string {
	if !strings.HasPrefix(name, backupPrefix) {
		return ""
	}
	s := name[len(backupPrefix):]
	switch {
	case strings.HasSuffix(s, backupExtEnc):
		s = strings.TrimSuffix(s, backupExtEnc)
	case strings.HasSuffix(s, backupExtPlain):
		s = strings.TrimSuffix(s, backupExtPlain)
	default:
		return ""
	}
	if len(s) < len("2006-01-02") {
		return ""
	}
	return s
}

// listBackups: копии базы в папке, сверху самая новая (зашифрованные и старые вперемешку, по времени).
func listBackups(dbDir string) []string {
	entries, _ := os.ReadDir(dbDir)
	var names []string
	for _, e := range entries {
		if !e.IsDir() && backupStamp(e.Name()) != "" {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := backupStamp(names[i]), backupStamp(names[j])
		if a != b {
			return a > b
		}
		return names[i] > names[j]
	})
	return names
}

// backupTo кладёт копию базы в dir\db и новые документы в dir\files.
// from = "" — копия снимается с работающей базы; иначе в папку копируется готовая копия from (вторая папка).
func backupTo(dir, from string) (string, int, error) {
	dbDir := filepath.Join(dir, "db")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		return "", 0, fmt.Errorf("не могу создать папку %s: %v", dir, err)
	}
	var target string
	var err error
	if from == "" {
		target, err = writeDBCopy(dbDir)
	} else {
		target = filepath.Join(dbDir, filepath.Base(from))
		err = copyFile(from, target)
	}
	if err != nil {
		return "", 0, fmt.Errorf("копия базы: %v", err)
	}
	copied, err := mirrorFiles(filesDir, filepath.Join(dir, "files"))
	if err != nil {
		return "", 0, fmt.Errorf("копия файлов: %v", err)
	}
	// файлы из карточек CRM (на диске зашифрованы так же, как документы)
	if _, err := os.Stat(crmFilesDir()); err == nil {
		n, err := mirrorFiles(crmFilesDir(), filepath.Join(dir, "crm_files"))
		if err != nil {
			return "", 0, fmt.Errorf("копия файлов CRM: %v", err)
		}
		copied += n
	}
	pruneBackups(dbDir, settingInt("backup_keep"))
	return target, copied, nil
}

// writeDBCopy снимает копию с работающей базы в папку dbDir и шифрует её ключом документов
// (data\secret.key): кто унесёт флешку или папку с копиями, базу не откроет.
// Открытая копия пишется рядом с самой базой (в data), а не в папку копий,
// поэтому на флешке не остаётся даже удалённого незашифрованного файла.
func writeDBCopy(dbDir string) (string, error) {
	stamp := now().Format("2006-01-02_15-04")
	if fileKey == nil {
		// ключ не загружен (директор уже видит предупреждение): шифровать нечем, а без копий
		// оставаться нельзя. Обычная копия — только в первую папку, вторую doBackup пропускает.
		target := filepath.Join(dbDir, backupPrefix+stamp+backupExtPlain)
		os.Remove(target)
		_, err := db.Exec(`VACUUM INTO ?`, target)
		return target, err
	}
	plain := filepath.Join(dataDir, "backup.tmp")
	os.Remove(plain)
	defer os.Remove(plain)
	if _, err := db.Exec(`VACUUM INTO ?`, plain); err != nil {
		return "", err
	}
	target := filepath.Join(dbDir, backupPrefix+stamp+backupExtEnc)
	return target, encryptCopy(plain, target)
}

func doBackup() error {
	backupMu.Lock()
	defer backupMu.Unlock()
	main, copied, err := backupTo(backupDir(), "")
	if err != nil {
		setSetting("last_backup_error", now().Format("02.01.2006 15:04")+": "+err.Error())
		return err
	}
	log.Printf("Резервная копия готова: %s (новых файлов %d)", main, copied)
	setSetting("last_backup", nowS())
	setSetting("last_backup_error", "")
	// вторая копия: другой диск, флешка или папка на другом компьютере
	if d2 := strings.TrimSpace(setting("backup_dir2")); d2 != "" {
		if !strings.HasSuffix(main, backupExtEnc) {
			// незашифрованную копию на флешку или чужой компьютер не кладём
			msg := "ключ шифрования не загружен, а без шифрования копию во вторую папку не кладём"
			setSetting("last_backup2_error", now().Format("02.01.2006 15:04")+": "+msg)
			log.Printf("Вторая копия не сделана: %s", msg)
		} else if _, _, err := backupTo(d2, main); err != nil {
			setSetting("last_backup2_error", now().Format("02.01.2006 15:04")+": "+err.Error())
			log.Printf("Вторая копия не сделана: %v", err)
		} else {
			setSetting("last_backup2", nowS())
			setSetting("last_backup2_error", "")
		}
	}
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
	names := listBackups(dir) // сверху самая новая; старые .db и новые .db.enc вместе
	cut := now().AddDate(0, 0, -keepDays).Format("2006-01-02")
	recent := now().Add(-48 * time.Hour).Format("2006-01-02_15-04")
	seenDay := map[string]bool{}
	// идём от новых к старым: последние 3 копии и копии за 2 суток не трогаем,
	// дальше оставляем самую позднюю копию каждого дня
	for i, n := range names {
		stamp := backupStamp(n)
		day := stamp[:10]
		keep := i < 3 || stamp >= recent
		if !keep && day >= cut && !seenDay[day] {
			keep = true
		}
		seenDay[day] = true
		if !keep {
			os.Remove(filepath.Join(dir, n))
		}
	}
}

func lastBackupInfo() map[string]any {
	return map[string]any{"last": setting("last_backup"), "error": setting("last_backup_error"), "dir": backupDir(),
		"dir2": setting("backup_dir2"), "last2": setting("last_backup2"), "error2": setting("last_backup2_error"),
		"key_saved": setting("key_saved") == "1", "key_error": keyErr, "enc": fileKey != nil}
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
	"backup_dir": "path", "backup_dir2": "path", "backup_hours": "int", "backup_keep": "int", "session_hours": "int", "company": "text",
	"web_allow": "sites", "adv_week_limit": "int", "ny_decor": "nydecor", "fin_tax_pct": "float", "fin_acc_salary": "finacc", "fin_acc_bonus": "finacc", "fin_acc_refund": "finacc",
	"warn_first_late": "bool", "warn_first_overdue": "bool", "warn_first_break": "bool", "salary_by_days": "bool",
	"fine_order": "fineorder", "pay_day_to": "int", "pay_track_from": "month", "holidays": "days",
}

func hSettings(w http.ResponseWriter, r *http.Request, u *User) {
	out := map[string]string{}
	for k := range editableSettings {
		out[k] = setting(k)
	}
	res := map[string]any{"settings": out, "backup": lastBackupInfo(), "version": Version}
	// адрес сервера, папка программы и строка установки — только администратору (а если его нет — директору):
	// по ним ставят программу и подключают компьютеры, сотрудникам и всем остальным их видеть незачем.
	// Из дома (teachnet.go) их не видно никому: адрес сервера в сети офиса через интернет не показываем.
	if passEditor(u) && !fromNet(r) {
		res["addresses"], res["port"], res["base"] = lanIPs(), cfg.Port, baseDir
	}
	writeJSON(w, res)
}

func hSaveSettings(w http.ResponseWriter, r *http.Request, u *User) {
	var in map[string]string
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if v, ok := in["ny_decor"]; ok && v != setting("ny_decor") && !nyEditor(u) {
		fail(w, 403, nyEditorOnly)
		return
	}
	// сначала проверяем всё, потом сохраняем: ошибка в одном поле не должна сохранить половину настроек
	save := map[string]string{}
	for k, v := range in {
		typ, ok := editableSettings[k]
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if k == "pay_day_to" {
			if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 28 {
				fail(w, 400, "Зарплату выплачиваем с 1 по … число: от 1 до 28")
				return
			}
		}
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
			if f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err != nil || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) || f > 1e12 {
				fail(w, 400, "Нужно число: "+k)
				return
			}
			v = strings.ReplaceAll(v, ",", ".")
		case "bool":
			if v != "1" {
				v = "0"
			}
		case "finacc":
			if !finAccOk(v) {
				v = ""
			}
		case "nydecor":
			if v != "on" && v != "off" {
				v = "auto"
			}
		case "fineorder":
			if v != "bonus" {
				v = "bonus_salary"
			}
		case "month":
			if !validDay(v + "-01") {
				fail(w, 400, "Месяц в формате ГГГГ-ММ")
				return
			}
		case "days":
			list, bad := normDays(v)
			if bad != "" {
				fail(w, 400, "Праздник: «"+bad+"» — не дата. Пишите по одной дате в строке, например 2027-01-01")
				return
			}
			v = strings.Join(list, "\n")
		case "sites":
			list, bad := normSites(v)
			if len(bad) > 0 {
				fail(w, 400, "Не похоже на адрес сайта: "+strings.Join(bad, ", ")+". Пишите латиницей, например cucas.cn")
				return
			}
			v = strings.Join(list, "\n")
		case "path":
			if v != "" {
				if err := os.MkdirAll(v, 0o755); err != nil {
					fail(w, 400, "Не могу создать папку для копий: "+err.Error())
					return
				}
			}
		}
		save[k] = v
	}
	for k, v := range save {
		setSetting(k, v)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// normDays: даты праздников по одной в строке (можно через запятую) → без повторов, по порядку.
func normDays(v string) ([]string, string) {
	seen := map[string]bool{}
	out := []string{}
	for _, line := range strings.Split(v, "\n") {
		for _, s := range strings.FieldsFunc(line, func(r rune) bool { return r == '\r' || r == ',' || r == ';' || r == ' ' || r == '\t' }) {
			if !validDay(s) {
				return nil, strings.TrimSpace(line) // показываем всю строку: «1 января», а не «1»
			}
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out, ""
}

// ---------- ключ шифрования ----------

// POST /api/security/key {password}: показать ключ директору (нужно ввести свой пароль).
func hShowKey(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct{ Password string }
	readJSON(r, &in)
	if m := checkOwnPassword(r, u, in.Password); m != "" {
		if m == "Пароль неверный" {
			m = "Неверный пароль"
		}
		fail(w, 400, m)
		return
	}
	if fileKey == nil {
		fail(w, 500, "Ключ не загружен: "+keyErr)
		return
	}
	k := hex.EncodeToString(fileKey)
	// группами по 8 символов, чтобы было удобно переписать
	var parts []string
	for i := 0; i < len(k); i += 8 {
		parts = append(parts, k[i:i+8])
	}
	writeJSON(w, map[string]any{"key": strings.Join(parts, " ")})
}

func hKeySaved(w http.ResponseWriter, r *http.Request, u *User) {
	setSetting("key_saved", "1")
	writeJSON(w, map[string]any{"ok": true})
}
