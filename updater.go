package main

// Обновление программы из закрытого репозитория GitHub.
// Версии лежат в отдельной ветке репозитория (по умолчанию «updates»): файлы latest.json
// ({"version":"1.2.0","notes":"что нового"}), qoldau.exe и qoldau.exe.sig.
// Раздел Releases не нужен: ветку можно обновлять обычной отправкой кода.
//
// Как это работает:
//  1. Раз в день программа спрашивает GitHub, какая версия последняя. Если новее текущей,
//     директор видит в «Настройках» кнопку «Обновить». Сама программа ничего не ставит.
//  2. По кнопке: скачивает qoldau.exe и qoldau.exe.sig, проверяет подпись ed25519
//     (секретный ключ есть только у того, кто собирает версии), делает резервную копию,
//     кладёт новую версию на место старой (старая остаётся как qoldau.old.exe) и
//     перезапускается. Служба Windows поднимает программу снова через 5 секунд.
//  3. Если новая версия дважды не смогла запуститься, она сама возвращает старую.

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Публичный ключ подписи сборок. Подделать подпись без секретного ключа нельзя.
// С версии 1.2.2 ключ новый: секретная половина хранится только на ПК директора
// (%USERPROFILE%\.qoldau\signing.key). Версии, подписанные прежним ключом, программа не ставит.
var updatePublicKey = "i9vsohd5+dVGbn/sR2+2cddj42JO42ao8Nwk53ZMhbA="

var (
	updateMu    sync.Mutex
	githubAPI   = "https://api.github.com"
	isService   bool
	exitProcess = os.Exit
	httpClient  = &http.Client{Timeout: 10 * time.Minute}
)

type ghRelease struct {
	Tag    string `json:"tag_name"`
	Name   string `json:"name"`
	Body   string `json:"body"`
	Draft  bool   `json:"draft"`
	Pre    bool   `json:"prerelease"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// newerVersion: true, если a новее b (формат 1.2.3, «v» в начале допускается).
// Тестовая сборка «1.2.0-test» старше официальной «1.2.0»: сервер с тестовой сборкой увидит официальную.
func newerVersion(a, b string) bool {
	pa, pb := verParts(a), verParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return isPrerelease(b) && !isPrerelease(a)
}

func isPrerelease(v string) bool { return strings.Contains(strings.TrimSpace(v), "-") }

func verParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v = strings.SplitN(v, "-", 2)[0]
	var out [3]int
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

func ghGet(url, accept string) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "qoldau-updater")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	// ключ доступа — только для репозитория обновлений: программе туннеля (teachnet.go) и прочему он не нужен
	upd, tok := false, ""
	if repo, _, err := updateRepo(); err == nil && strings.HasPrefix(url, githubAPI+"/repos/"+repo+"/") {
		upd, tok = true, strings.TrimSpace(setting("update_token"))
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("нет связи с GitHub (есть ли на сервере интернет?): %v", err)
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		switch {
		case upd && res.StatusCode == 401:
			return nil, errors.New("GitHub не принял ключ доступа: он неверный или у него кончился срок. Вставь новый ниже, в «Ключ доступа к GitHub»")
		case upd && res.StatusCode == 404 && tok == "": // закрытый репозиторий без ключа GitHub отвечает «не найден»
			return nil, errors.New("GitHub не пускает к репозиторию обновлений. Если репозиторий закрытый, нужен ключ доступа: вставь его ниже, в «Ключ доступа к GitHub»")
		case upd && res.StatusCode == 404:
			return nil, errors.New("репозиторий не найден или у ключа нет к нему доступа: ключ должен быть выдан на этот репозиторий с правом Contents: Read-only")
		}
		return nil, fmt.Errorf("GitHub ответил ошибкой %d", res.StatusCode)
	}
	if tok != "" {
		noteTokenExpiry(res.Header.Get("GitHub-Authentication-Token-Expiration"))
	}
	return res, nil
}

// noteTokenExpiry запоминает, до какого дня действует ключ доступа к GitHub: GitHub пишет срок
// в каждом ответе на запрос с ключом. Пусто — ключ бессрочный (или GitHub срок не сообщил).
func noteTokenExpiry(h string) {
	day := ""
	h = strings.TrimSpace(h)
	for _, layout := range []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700", time.RFC3339} {
		if t, err := time.Parse(layout, h); err == nil {
			day = t.UTC().Format("2006-01-02")
			break
		}
	}
	if day != setting("update_token_exp") {
		setSetting("update_token_exp", day)
	}
}

func updateRepo() (string, string, error) {
	repo := strings.Trim(strings.TrimSpace(setting("update_repo")), "/")
	if repo == "" || strings.Count(repo, "/") != 1 {
		return "", "", errors.New("не указан репозиторий обновлений (вида владелец/название)")
	}
	br := strings.TrimSpace(setting("update_branch"))
	if br == "" {
		br = "updates"
	}
	return repo, br, nil
}

// contentsURL — ссылка на файл в ветке обновлений (GitHub отдаёт файл целиком, до 100 МБ).
func contentsURL(repo, branch, name string) string {
	return githubAPI + "/repos/" + repo + "/contents/" + name + "?ref=" + url.QueryEscape(branch)
}

func fetchLatest() (*ghRelease, error) {
	repo, br, err := updateRepo()
	if err != nil {
		return nil, err
	}
	res, err := ghGet(contentsURL(repo, br, "latest.json"), "application/vnd.github.raw+json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var info struct {
		Version string `json:"version"`
		Notes   string `json:"notes"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&info); err != nil || info.Version == "" {
		return nil, fmt.Errorf("непонятный файл latest.json в ветке %s", br)
	}
	rel := &ghRelease{Tag: info.Version, Body: info.Notes}
	for _, n := range []string{"qoldau.exe", "qoldau.exe.sig"} {
		rel.Assets = append(rel.Assets, struct {
			Name string `json:"name"`
			URL  string `json:"url"`
			Size int64  `json:"size"`
		}{Name: n, URL: contentsURL(repo, br, n)})
	}
	return rel, nil
}

// checkUpdate спрашивает GitHub и запоминает результат в настройках.
func checkUpdate() error {
	setSetting("update_checked", nowS())
	rel, err := fetchLatest()
	if err != nil {
		setSetting("update_check_error", err.Error())
		return err
	}
	setSetting("update_check_error", "")
	if newerVersion(rel.Tag, Version) {
		setSetting("update_available", strings.TrimPrefix(rel.Tag, "v"))
		setSetting("update_notes", rel.Body)
	} else {
		setSetting("update_available", "")
		setSetting("update_notes", "")
	}
	return nil
}

// maybeCheckUpdate: раз в 2 часа спрашивает GitHub, нет ли новой версии (к закрытому репозиторию — с ключом update_token),
// чтобы кнопка «Обновить» появилась у директора вскоре после выхода версии.
func maybeCheckUpdate() {
	if strings.TrimSpace(setting("update_repo")) == "" {
		return
	}
	if last := setting("update_checked"); last != "" && now().Sub(parseTS(last)) < 2*time.Hour {
		return
	}
	if err := checkUpdate(); err != nil {
		log.Printf("Проверка обновлений: %v", err)
	}
}

func downloadAsset(rel *ghRelease, name, dst string, max int64) error {
	for _, a := range rel.Assets {
		if a.Name != name {
			continue
		}
		res, err := ghGet(a.URL, "application/vnd.github.raw+json")
		if err != nil {
			return err
		}
		defer res.Body.Close()
		f, err := os.Create(dst)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, io.LimitReader(res.Body, max+1))
		f.Close()
		if err != nil {
			return fmt.Errorf("скачивание прервалось: %v", err)
		}
		if n > max {
			return errors.New("файл обновления слишком большой")
		}
		return nil
	}
	return fmt.Errorf("в версии %s нет файла %s", rel.Tag, name)
}

func verifySignature(exe, sigFile string) error {
	data, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(sigFile)
	if err != nil {
		return err
	}
	return verifySignatureData(data, raw)
}

// verifySignatureData: та же проверка для уже прочитанной программы и текста подписи.
func verifySignatureData(data, raw []byte) error {
	pub, err := base64.StdEncoding.DecodeString(updatePublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("в программе нет ключа проверки")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || !ed25519.Verify(pub, data, sig) {
		return errors.New("подпись не совпала: файл не наш или испорчен, обновление отменено")
	}
	return nil
}

type updateState struct {
	From     string `json:"from"`
	To       string `json:"to"`
	At       string `json:"at"`
	Attempts int    `json:"attempts"`
	Status   string `json:"status"` // pending / rolledback
}

func updateDir() string       { return filepath.Join(dataDir, "update") }
func updateStatePath() string { return filepath.Join(updateDir(), "state.json") }

var exePath = os.Executable

func readUpdateState() *updateState {
	b, err := os.ReadFile(updateStatePath())
	if err != nil {
		return nil
	}
	var s updateState
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

func writeUpdateState(s *updateState) {
	os.MkdirAll(updateDir(), 0o755)
	b, _ := json.Marshal(s)
	os.WriteFile(updateStatePath(), b, 0o644)
}

// applyUpdate скачивает, проверяет и ставит новую версию. Возвращает номер версии.
func applyUpdate() (string, error) {
	if !updateMu.TryLock() {
		return "", errors.New("обновление уже идёт")
	}
	defer updateMu.Unlock()
	newExe := filepath.Join(updateDir(), "qoldau.new.exe")
	to, err := fetchVerified(newExe)
	if err != nil {
		return "", err
	}
	return installVerified(newExe, to)
}

// fetchVerified скачивает последнюю версию в dst (подпись — в dst+".sig"), проверяет подпись и номер
// версии внутри файла. Возвращает номер версии. Так скачиваются и обновление, и новая версия «у себя» (canary.go).
func fetchVerified(dst string) (string, error) {
	rel, err := fetchLatest()
	if err != nil {
		return "", err
	}
	if !newerVersion(rel.Tag, Version) {
		return "", fmt.Errorf("новее версии нет (сейчас %s, последняя %s)", Version, rel.Tag)
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	sig := dst + ".sig"
	os.Remove(dst)
	os.Remove(sig)
	if err := downloadAsset(rel, "qoldau.exe", dst, 200<<20); err != nil {
		return "", err
	}
	if err := downloadAsset(rel, "qoldau.exe.sig", sig, 4096); err != nil {
		return "", err
	}
	if err := verifySignature(dst, sig); err != nil {
		os.Remove(dst)
		return "", err
	}
	// версия внутри подписанного файла, а не только в описании выпуска: старую подписанную сборку
	// не выдать за новую (откат на версию с уже закрытой дырой)
	if v := exeVersion(dst); !newerVersion(v, Version) {
		os.Remove(dst)
		return "", fmt.Errorf("скачанная программа не новее этой (в файле версия %q, сейчас %s): обновление отменено", v, Version)
	}
	return strings.TrimPrefix(rel.Tag, "v"), nil
}

// installVerified ставит уже проверенную программу newExe версии to на место текущей: резервная копия,
// прежняя версия — в qoldau.old.exe на случай отката. После этого программу нужно перезапустить.
func installVerified(newExe, to string) (string, error) {
	if err := doBackup(); err != nil {
		return "", fmt.Errorf("резервная копия перед обновлением не получилась, обновление отменено: %v", err)
	}
	cur, err := exePath()
	if err != nil {
		return "", err
	}
	old := freeOldExe(filepath.Dir(cur))
	// Windows разрешает переименовать запущенный exe, но не перезаписать его.
	if err := os.Rename(cur, old); err != nil {
		return "", fmt.Errorf("не получилось отложить текущую версию: %v", err)
	}
	if err := moveFile(newExe, cur); err != nil {
		os.Rename(old, cur)
		return "", fmt.Errorf("не получилось поставить новую версию: %v", err)
	}
	// новая версия скачана в закрытую папку data и перенесена оттуда с её правами: даём ей права C:\Qoldau,
	// иначе ярлык «Qoldau» у директора не откроется
	if err := inheritACL(cur); err != nil {
		log.Printf("Не получилось выдать новой версии права папки: %v", err)
	}
	writeUpdateState(&updateState{From: Version, To: to, At: nowS(), Status: "pending"})
	setSetting("update_available", "")
	log.Printf("Обновление %s → %s установлено, перезапуск", Version, to)
	return to, nil
}

// freeOldExe освобождает имя qoldau.old.exe (туда ляжет текущая версия на случай отката).
// Прежний qoldau.old.exe может быть запущен: окно Qoldau, открытое ещё до прошлого обновления.
// Удалить запущенный файл Windows не даёт, а переименовать даёт, поэтому он отодвигается
// в qoldau.old-<время>.exe. Отодвинутые раньше копии, которые уже никто не держит, удаляются.
func freeOldExe(dir string) string {
	if names, _ := filepath.Glob(filepath.Join(dir, "qoldau.old-*.exe")); len(names) > 0 {
		for _, n := range names {
			os.Remove(n) // занятые останутся до следующего раза
		}
	}
	old := filepath.Join(dir, "qoldau.old.exe")
	if os.Remove(old) != nil {
		if _, err := os.Stat(old); err == nil {
			os.Rename(old, filepath.Join(dir, "qoldau.old-"+time.Now().Format("20060102-150405")+".exe"))
		}
	}
	return old
}

// placeExe кладёт программу src на место dst (программа сотрудника: строка установки, обновление окна).
// Запущенную программу Windows заменить не даёт, а переименовать даёт: если прежнее окно ещё открыто,
// его файл отодвигается в dst.old-<время> (удалится в следующий раз), и новая встаёт на место. Иначе ярлык
// пришлось бы вести на временный файл установки, который Windows потом вычистит.
func placeExe(src, dst string) error {
	if names, _ := filepath.Glob(dst + ".old-*"); len(names) > 0 {
		for _, n := range names {
			os.Remove(n) // занятые останутся до следующего раза
		}
	}
	if copyFile(src, dst) == nil {
		return nil
	}
	os.Remove(dst + ".tmp")
	moved := dst + ".old-" + time.Now().Format("20060102-150405.000")
	if err := os.Rename(dst, moved); err != nil {
		return err
	}
	if err := copyFile(src, dst); err != nil {
		os.Remove(dst + ".tmp")
		os.Rename(moved, dst)
		return err
	}
	return nil
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

// startupUpdateCheck вызывается при каждом запуске до открытия базы.
// Возвращает true, если программа должна сразу завершиться (идёт откат).
func startupUpdateCheck() bool {
	s := readUpdateState()
	if s == nil {
		return false
	}
	switch {
	case s.Status == "pending" && s.To == Version:
		s.Attempts++
		if s.Attempts > 2 {
			// новая версия дважды не запустилась — возвращаем старую
			cur, err := exePath()
			if err == nil {
				old := filepath.Join(filepath.Dir(cur), "qoldau.old.exe")
				if _, err := os.Stat(old); err == nil {
					failed := filepath.Join(filepath.Dir(cur), "qoldau.failed.exe")
					os.Remove(failed)
					if os.Rename(cur, failed) == nil && os.Rename(old, cur) == nil {
						s.Status = "rolledback"
						writeUpdateState(s)
						log.Printf("Версия %s не запускается, возвращаю %s", s.To, s.From)
						return true
					}
				}
			}
		}
		writeUpdateState(s)
	case s.Status == "rolledback" || (s.Status == "pending" && s.To != Version):
		// мы — старая версия после отката (или новую так и не поставили)
		pendingUpdateNote = fmt.Sprintf("Обновление до %s не запустилось, программа вернулась к версии %s. Пришлите файл data\\log.txt.", s.To, Version)
		os.Remove(updateStatePath())
	}
	return false
}

var pendingUpdateNote string

// confirmUpdateHealthy: новая версия проработала минуту — обновление удачное.
func confirmUpdateHealthy() {
	if pendingUpdateNote != "" {
		setSetting("update_error", pendingUpdateNote)
		pendingUpdateNote = ""
	}
	s := readUpdateState()
	if s == nil || s.Status != "pending" || s.To != Version {
		return
	}
	time.Sleep(time.Minute)
	os.Remove(updateStatePath())
	setSetting("update_error", "")
	setSetting("update_done", fmt.Sprintf("%s: обновлено с %s до %s", now().Format("02.01.2006 15:04"), s.From, s.To))
	log.Printf("Обновление до %s прошло успешно", s.To)
}

// ---------- API для директора ----------

func updateInfo() map[string]any {
	return map[string]any{
		"current": Version, "repo": setting("update_repo"), "token_set": strings.TrimSpace(setting("update_token")) != "", "token_exp": setting("update_token_exp"),
		"available": setting("update_available"), "notes": setting("update_notes"), "checked": setting("update_checked"),
		"check_error": setting("update_check_error"), "error": setting("update_error"), "done": setting("update_done"),
		"service": isService,
		"auto":    autoUpdateOn(),
		// «Обновить у себя» (canary.go): запущена ли новая версия на пробе, можно ли так запустить вышедшую,
		// и какую версию администратор одобрил на ночь
		"canary": canaryStatus(), "canary_ok": canaryOK(setting("update_available")), "approved": setting("update_approved"),
	}
}

func hUpdateInfo(w http.ResponseWriter, r *http.Request, u *User) { writeJSON(w, updateInfo()) }

func hUpdateCheck(w http.ResponseWriter, r *http.Request, u *User) {
	if err := checkUpdate(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, updateInfo())
}

func hUpdateApply(w http.ResponseWriter, r *http.Request, u *User) {
	if !isService {
		fail(w, 400, "Программа запущена не как служба Windows, автообновление недоступно. Обновите через Obnovit.bat.")
		return
	}
	update := applyUpdate
	if canaryOn() {
		// идёт проба новой версии: ставится последняя вышедшая — та же программа, если на пробе она
		update = func() (string, error) { return canaryPromoteNow(setting("update_available")) }
	}
	to, err := update()
	if err != nil {
		setSetting("update_error", now().Format("02.01.2006 15:04")+": "+err.Error())
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "to": to})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		db.Close()
		exitProcess(3) // служба Windows сама запустит новую версию
	}()
}

func hUpdateSettings(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Repo  *string `json:"repo"`
		Token *string `json:"token"`
		Auto  *bool   `json:"auto"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	// откуда брать обновления и ключ к GitHub — как адрес сервера и строка установки: только администратору
	// (а если его нет — директору). Ночное обновление включает и выключает и директор.
	if (in.Repo != nil || in.Token != nil) && !passEditor(u) {
		fail(w, 403, "Репозиторий и ключ доступа к GitHub настраивает администратор")
		return
	}
	repo, tok := "", ""
	if in.Repo != nil {
		repo = strings.Trim(strings.TrimSpace(*in.Repo), "/")
		repo = strings.TrimPrefix(strings.TrimPrefix(repo, "https://github.com/"), "github.com/")
		if repo != "" && strings.Count(repo, "/") != 1 {
			fail(w, 400, "Репозиторий пишется так: владелец/название, например iliyar/qoldau")
			return
		}
	}
	if in.Token != nil {
		tok = strings.TrimSpace(*in.Token)
		if len(tok) > 500 || strings.ContainsAny(tok, " \t\r\n\"'") {
			fail(w, 400, "Ключ доступа к GitHub — одна строка без пробелов, как его выдал GitHub")
			return
		}
	}
	if in.Repo != nil {
		setSetting("update_repo", repo)
		setSetting("update_checked", "")
	}
	if in.Token != nil {
		setSetting("update_token", tok)
		setSetting("update_token_exp", "") // срок нового ключа GitHub сообщит при первой проверке
		setSetting("update_checked", "")
	}
	if in.Auto != nil {
		v := "0"
		if *in.Auto {
			v = "1"
		}
		setSetting("update_auto", v)
	}
	writeJSON(w, updateInfo())
}

// ---------- автообновление ночью ----------

// autoUpdateOn: обновляться самой каждую ночь в 00:00 (по умолчанию включено, директор может выключить).
func autoUpdateOn() bool { return setting("update_auto") != "0" }

// maybeAutoUpdate: в первые полчаса после полуночи, раз за ночь, программа сама проверяет GitHub и, если
// новая версия одобрена администратором («Обновить у всех ночью», canary.go), ставит её (с резервной
// копией и откатом, как по кнопке). Неодобренную версию сама не ставит: администратор сначала пробует её
// у себя. Ночью никто не работает, поэтому перезапуск никому не мешает. Вызывается из фонового цикла
// каждые 5 минут.
func maybeAutoUpdate() {
	t := now()
	if !isService || !autoUpdateOn() || t.Hour() != 0 || t.Minute() >= 30 || strings.TrimSpace(setting("update_repo")) == "" {
		return
	}
	day := t.Format("2006-01-02")
	if setting("update_auto_tried") == day {
		return
	}
	setSetting("update_auto_tried", day)
	if err := checkUpdate(); err != nil {
		log.Printf("Ночное обновление: проверка не удалась: %v", err)
		return
	}
	avail := setting("update_available")
	if avail == "" {
		return
	}
	if setting("update_approved") != avail {
		log.Printf("Ночное обновление: версия %s не одобрена («Обновить у всех ночью»), не ставлю", avail)
		return
	}
	update := applyUpdate
	if canaryOn() {
		// идёт проба: ставится одобренная версия — та же программа, если на пробе она
		update = func() (string, error) { return canaryPromoteNow(avail) }
	}
	to, err := update()
	if err != nil {
		setSetting("update_error", t.Format("02.01.2006 15:04")+" (ночью, само): "+err.Error())
		log.Printf("Ночное обновление не удалось: %v", err)
		return
	}
	log.Printf("Ночное обновление до %s поставлено, перезапуск", to)
	db.Close()
	exitProcess(3) // служба Windows сама запустит новую версию
}

// exeVersion: версия, которую говорит сама программа (qoldau.exe version); "" — не запустилась.
// Переменная — чтобы в тестах подставить ответ вместо запуска файла.
var exeVersion = func(p string) string {
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	out, err := exec.Command(p, "version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
