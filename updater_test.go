package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewerVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{{"v1.1.0", "1.0.0", true}, {"1.0.0", "1.0.0", false}, {"1.0.9", "1.0.10", false}, {"v2.0.0", "1.9.9", true}, {"1.10.0", "1.9.0", true}, {"v1.0.0-rc1", "1.0.0", false}, {"v1.2.0", "1.2.0-test", true}, {"1.2.0-test", "1.2.0-test", false}, {"v1.1.0", "1.2.0-test", false}}
	for _, c := range cases {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%s,%s)=%v", c.a, c.b, got)
		}
	}
}

// фальшивый GitHub с релизом
func fakeGitHub(t *testing.T, tag string, exe, sig []byte) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Query().Get("ref") != "updates" {
			w.WriteHeader(404)
			return
		}
		switch r.URL.Path {
		case "/repos/me/qoldau/contents/latest.json":
			json.NewEncoder(w).Encode(map[string]any{"version": tag, "notes": "Что нового: тест"})
		case "/repos/me/qoldau/contents/qoldau.exe":
			w.Write(exe)
		case "/repos/me/qoldau/contents/qoldau.exe.sig":
			w.Write(sig)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdateFlow(t *testing.T) {
	setupServer(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	oldKey := updatePublicKey
	updatePublicKey = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { updatePublicKey = oldKey; exePath = os.Executable; githubAPI = "https://api.github.com" })
	oldExeVersion := exeVersion
	t.Cleanup(func() { exeVersion = oldExeVersion })
	inFile := "9.0.0" // какую версию «говорит» скачанный файл
	exeVersion = func(string) string { return inFile }

	// «установленная» программа — временный файл
	exeDir := t.TempDir()
	cur := filepath.Join(exeDir, "qoldau.exe")
	os.WriteFile(cur, []byte("OLD"), 0o755)
	exePath = func() (string, error) { return cur, nil }

	newBin := []byte("NEW VERSION BINARY")
	goodSig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, newBin)))
	next := "v9.0.0"

	// 1) подпись чужим ключом — отказ, файл не тронут
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	badSig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(otherPriv, newBin)))
	gh := fakeGitHub(t, next, newBin, badSig)
	githubAPI = gh.URL
	setSetting("update_repo", "me/qoldau")
	setSetting("update_token", "wrong")
	if err := checkUpdate(); err == nil {
		t.Fatal("неверный ключ доступа должен дать ошибку")
	}
	setSetting("update_token", "tok")
	if err := checkUpdate(); err != nil || setting("update_available") != "9.0.0" {
		t.Fatalf("ожидали доступную 9.0.0: %v %q", err, setting("update_available"))
	}
	if _, err := applyUpdate(); err == nil {
		t.Fatal("чужая подпись должна отклоняться")
	}
	if b, _ := os.ReadFile(cur); string(b) != "OLD" {
		t.Fatal("при неверной подписи exe не должен меняться")
	}

	// 1б) подпись настоящая, но внутри старая версия (откат на сборку с уже закрытой дырой) — отказ
	gh1 := fakeGitHub(t, next, newBin, goodSig)
	githubAPI = gh1.URL
	inFile = "1.0.0"
	if _, err := applyUpdate(); err == nil || !strings.Contains(err.Error(), "не новее") {
		t.Fatalf("старая подписанная сборка под видом новой должна отклоняться: %v", err)
	}
	if b, _ := os.ReadFile(cur); string(b) != "OLD" {
		t.Fatal("при откате exe не должен меняться")
	}
	inFile = "9.0.0"

	// 2) правильная подпись — ставится, старая версия отложена, сделана копия
	gh2 := fakeGitHub(t, next, newBin, goodSig)
	githubAPI = gh2.URL
	to, err := applyUpdate()
	if err != nil || to != "9.0.0" {
		t.Fatalf("обновление не прошло: %v", err)
	}
	if b, _ := os.ReadFile(cur); string(b) != string(newBin) {
		t.Fatal("новая версия не на месте")
	}
	if b, _ := os.ReadFile(filepath.Join(exeDir, "qoldau.old.exe")); string(b) != "OLD" {
		t.Fatal("старая версия должна лежать рядом")
	}
	if setting("last_backup") == "" {
		t.Fatal("перед обновлением должна быть резервная копия")
	}
	st := readUpdateState()
	if st == nil || st.Status != "pending" || st.To != "9.0.0" {
		t.Fatalf("неверное состояние обновления: %+v", st)
	}

	// 3) новая версия дважды падает → на третий запуск откат
	oldVersion := Version
	Version = "9.0.0"
	t.Cleanup(func() { Version = oldVersion })
	for i := 1; i <= 2; i++ {
		if startupUpdateCheck() {
			t.Fatalf("на запуске %d откат рано", i)
		}
	}
	if !startupUpdateCheck() {
		t.Fatal("на третьем запуске должен быть откат")
	}
	if b, _ := os.ReadFile(cur); string(b) != "OLD" {
		t.Fatal("после отката должна стоять старая версия")
	}
	// старая версия запускается и видит, что был откат
	Version = oldVersion
	if startupUpdateCheck() {
		t.Fatal("старая версия не должна завершаться")
	}
	if pendingUpdateNote == "" || readUpdateState() != nil {
		t.Fatal("старая версия должна сообщить об откате и убрать состояние")
	}
	pendingUpdateNote = ""
}

func TestUpdateAPI(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	dir.no("POST", "/api/update/settings", map[string]any{"repo": "bad repo name/x/y"})
	info := dir.ok("POST", "/api/update/settings", map[string]any{"repo": "https://github.com/me/qoldau", "token": "secret-token"})
	if info["repo"] != "me/qoldau" || info["token_set"] != true {
		t.Fatalf("настройки обновления не сохранились: %v", info)
	}
	b, _ := json.Marshal(dir.ok("GET", "/api/update", nil))
	if string(b) == "" || contains(string(b), "secret-token") {
		t.Fatal("ключ GitHub не должен уходить в браузер")
	}
	dir.no("POST", "/api/update/apply", nil) // не служба Windows
	e := newClient(t, srv)
	dir.ok("POST", "/api/users", map[string]any{"login": "e1", "name": "С", "role": "docs", "password": "Secret-pass-1"})
	e.ok("POST", "/api/login", map[string]string{"login": "e1", "password": "Secret-pass-1"})
	e.no("GET", "/api/update", nil)
	e.no("POST", "/api/update/apply", nil)
	e.no("POST", "/api/update/settings", map[string]any{"token": "x"})

	// ключ доступа к GitHub — одна строка без пробелов
	dir.no("POST", "/api/update/settings", map[string]any{"token": "two words"})
	dir.no("POST", "/api/update/settings", map[string]any{"token": "a\nb"})
	// пока администратора нет, ключ ставит директор; когда он есть — только администратор
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Проверка", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	if m := dir.no("POST", "/api/update/settings", map[string]any{"token": "other"}); !strings.Contains(m, "администратор") {
		t.Fatalf("при администраторе директор не меняет ключ GitHub: %q", m)
	}
	if setting("update_token") != "secret-token" {
		t.Fatal("отказ не должен менять ключ")
	}
	dir.ok("POST", "/api/update/settings", map[string]any{"auto": false}) // ночное обновление директор переключает сам
	if autoUpdateOn() {
		t.Fatal("директор должен выключать ночное обновление")
	}
	setSetting("update_token_exp", "2027-03-01")
	adm.ok("POST", "/api/update/settings", map[string]any{"token": " test_pat_SECRET2 "})
	if setting("update_token") != "test_pat_SECRET2" || setting("update_token_exp") != "" {
		t.Fatalf("новый ключ: %q, срок прежнего должен забыться: %q", setting("update_token"), setting("update_token_exp"))
	}
	// ключ не уходит в браузер и не пишется в журнал
	for _, c := range []*client{dir, adm} {
		for _, path := range []string{"/api/update", "/api/settings", "/api/meta"} {
			if b, _ := json.Marshal(c.ok("GET", path, nil)); strings.Contains(string(b), "SECRET2") || strings.Contains(string(b), "secret-token") {
				t.Fatalf("ключ GitHub ушёл в браузер через %s", path)
			}
		}
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE detail LIKE '%SECRET2%' OR detail LIKE '%secret-token%' OR action LIKE '%SECRET2%'`).Scan(&n)
	if n > 0 {
		t.Fatal("ключ GitHub попал в журнал")
	}
	adm.ok("POST", "/api/update/settings", map[string]any{"token": ""})
	if setting("update_token") != "" || adm.ok("GET", "/api/update", nil)["token_set"] != false {
		t.Fatal("«Убрать ключ» должно убирать ключ")
	}
}

// Закрытый репозиторий: без ключа — понятная подсказка, с ключом — запоминаем, до какого дня он действует.
func TestUpdateTokenExpiry(t *testing.T) {
	setupServer(t)
	t.Cleanup(func() { githubAPI = "https://api.github.com" })
	exp := "2027-03-01 12:00:00 UTC"
	otherAuth := ""
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/cloudflare/cloudflared/releases/latest" { // чужой открытый репозиторий
			otherAuth = r.Header.Get("Authorization")
			w.Write([]byte("{}"))
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(404) // так GitHub отвечает про закрытый репозиторий без ключа
			return
		}
		if exp != "" {
			w.Header().Set("GitHub-Authentication-Token-Expiration", exp)
		}
		json.NewEncoder(w).Encode(map[string]any{"version": "0.0.1"})
	}))
	t.Cleanup(gh.Close)
	githubAPI = gh.URL
	setSetting("update_repo", "me/qoldau")
	setSetting("update_token", "")
	if err := checkUpdate(); err == nil || !strings.Contains(err.Error(), "закрытый") || !strings.Contains(err.Error(), "Ключ доступа к GitHub") {
		t.Fatalf("без ключа к закрытому репозиторию нужна подсказка, куда вставить ключ: %v", err)
	}
	setSetting("update_token", "other")
	if err := checkUpdate(); err == nil || !strings.Contains(err.Error(), "Read-only") {
		t.Fatalf("ключ без доступа к репозиторию: нужна подсказка про права: %v", err)
	}
	setSetting("update_token", "tok")
	if err := checkUpdate(); err != nil {
		t.Fatal(err)
	}
	if got := updateInfo()["token_exp"]; got != "2027-03-01" {
		t.Fatalf("срок ключа: %v", got)
	}
	// ключ уходит только в репозиторий обновлений, не в чужие (программа туннеля и прочее)
	if res, err := ghGet(githubAPI+"/repos/cloudflare/cloudflared/releases/latest", "application/vnd.github+json"); err != nil {
		t.Fatal(err)
	} else {
		res.Body.Close()
	}
	if otherAuth != "" {
		t.Fatal("ключ доступа к GitHub не должен уходить в чужой репозиторий")
	}
	exp = "" // бессрочный ключ: срока нет
	if err := checkUpdate(); err != nil {
		t.Fatal(err)
	}
	if got := updateInfo()["token_exp"]; got != "" {
		t.Fatalf("у бессрочного ключа срока быть не должно: %v", got)
	}
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// Ночное автообновление: в 00:00–00:30 программа сама ставит новую версию, один раз за ночь, — только ту,
// которую администратор одобрил («Обновить у всех ночью», canary.go); днём, при выключенной галочке и
// без одобрения не трогает ничего.
func TestAutoUpdateAtMidnight(t *testing.T) {
	setupServer(t)
	oldExeVersion := exeVersion
	exeVersion = func(string) string { return "9.0.0" } // скачанный файл «говорит» свою версию
	t.Cleanup(func() { exeVersion = oldExeVersion })
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	oldKey, oldNow, oldSvc, oldExit := updatePublicKey, now, isService, exitProcess
	updatePublicKey = base64.StdEncoding.EncodeToString(pub)
	exits := 0
	exitProcess = func(int) { exits++ }
	isService = true
	t.Cleanup(func() {
		updatePublicKey, now, isService, exitProcess = oldKey, oldNow, oldSvc, oldExit
		exePath = os.Executable
		githubAPI = "https://api.github.com"
	})
	exeDir := t.TempDir()
	cur := filepath.Join(exeDir, "qoldau.exe")
	os.WriteFile(cur, []byte("OLD"), 0o755)
	exePath = func() (string, error) { return cur, nil }
	newBin := []byte("NEW VERSION BINARY")
	gh := fakeGitHub(t, "v9.0.0", newBin, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, newBin))))
	githubAPI = gh.URL
	setSetting("update_repo", "me/qoldau")
	setSetting("update_token", "tok")
	at := func(h, m int) { now = func() time.Time { return time.Date(2026, 12, 16, h, m, 0, 0, time.Local) } }

	at(14, 0) // днём сама не ставит
	maybeAutoUpdate()
	setSetting("update_auto", "0") // выключено — и ночью не ставит
	at(0, 5)
	maybeAutoUpdate()
	if b, _ := os.ReadFile(cur); string(b) != "OLD" || exits != 0 {
		t.Fatal("обновилась днём или с выключенной галочкой")
	}
	setSetting("update_auto", "1")
	maybeAutoUpdate() // вышла, но не одобрена — сама не ставит
	if b, _ := os.ReadFile(cur); string(b) != "OLD" || exits != 0 {
		t.Fatal("ночью встала версия, которую администратор не одобрил")
	}
	setSetting("update_approved", "8.0.0") // одобрена другая (прежняя) версия — эту тоже не ставит
	setSetting("update_auto_tried", "")
	maybeAutoUpdate()
	if b, _ := os.ReadFile(cur); string(b) != "OLD" || exits != 0 {
		t.Fatal("ночью встала версия, одобрена была другая")
	}
	setSetting("update_approved", "9.0.0")
	setSetting("update_auto_tried", "")
	maybeAutoUpdate()
	if b, _ := os.ReadFile(cur); string(b) != string(newBin) || exits != 1 {
		t.Fatalf("ночью одобренная версия не встала: exits=%d", exits)
	}
}
