package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// setupCanaryTeam: сервер с передачей запросов в новую версию (как в run), директор и сотрудник сбора документов.
func setupCanaryTeam(t *testing.T) (*httptest.Server, *client, *client) {
	t.Helper()
	dir := t.TempDir()
	baseDir = dir
	dataDir = filepath.Join(dir, "data")
	filesDir = filepath.Join(dataDir, "files")
	mustInit()
	resetLimiters()
	srv := httptest.NewServer(securityHeaders(lanOnly(hostCheck(canaryRoute(routes())))))
	t.Cleanup(func() { canaryStop("проверка закончилась"); srv.Close(); db.Close() })
	d := newClient(t, srv)
	d.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	d.ok("POST", "/api/users", map[string]any{"login": "udocs", "name": "Сотрудник Тестов", "role": "docs", "password": "passdocs"})
	e := newClient(t, srv)
	e.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
	return srv, d, e
}

func meID(t *testing.T, c *client) int64 {
	t.Helper()
	return num(c.ok("GET", "/api/meta", nil)["me"].(map[string]any)["id"])
}

func portOf(t *testing.T, raw string) int {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(u.Port())
	return p
}

// canarySetForTest: «новая версия запущена» у пользователя uid и слушает port (без настоящей программы).
func canarySetForTest(port int, secret string, uid int64) {
	canary.Lock()
	canary.on, canary.ver, canary.user, canary.started, canary.port, canary.secret = true, "9.9.9", uid, nowS(), port, secret
	canary.proxy, canary.stop = newCanaryProxy(port, secret), nil
	canary.gen++
	canary.Unlock()
}

// Новая версия на пробе запускает только веб-сервер: фоновых задач (штрафы, копии, напоминания, поиск
// сервера, вход из дома, заявки из соцсетей, обновления) у неё нет, без секрета прежней она никого не пускает.
func TestCanaryNoBackground(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir
	dataDir = filepath.Join(dir, "data")
	filesDir = filepath.Join(dataDir, "files")
	started := 0
	oldBG := startBackground
	startBackground = func(<-chan struct{}) { started++ }
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	t.Setenv("QOLDAU_CANARY", "1")
	t.Setenv("QOLDAU_CANARY_SECRET", "test-secret-0")
	t.Setenv("QOLDAU_CANARY_PORT", strconv.Itoa(port))
	t.Setenv("QOLDAU_CANARY_OLD", "1.19.17")
	stop, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		startBackground = oldBG
		canaryMode, canarySecret, canaryOld, canaryPort = false, "", "", canaryDefaultPort
		log.SetOutput(os.Stderr)
		if logFile != nil {
			logFile.Close()
			logFile = nil
		}
		db.Close()
	})
	go func() { run(stop); close(done) }()
	if err := canaryWaitReady(port, "test-secret-0", done, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if started != 0 {
		t.Fatal("новая версия на пробе запустила фоновые задачи")
	}
	if res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/state", port)); err != nil || res.StatusCode != 403 {
		t.Fatalf("без секрета прежней версии новая должна отказывать: %v %v", err, res)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "log-canary.txt")); err != nil {
		t.Fatal("у новой версии на пробе свой журнал data\\log-canary.txt")
	}
	close(stop)
	<-done
	if !canaryMode || canaryOld != "1.19.17" {
		t.Fatal("режим пробы и прежняя версия берутся из окружения")
	}
}

// Новая версия пускает только запросы с секретом прежней; адрес посетителя из заголовка — только вместе
// с секретом; то, чем управляет прежняя версия, новая не делает даже с секретом.
func TestCanaryGate(t *testing.T) {
	old := canarySecret
	canarySecret = "test-secret-1"
	t.Cleanup(func() { canarySecret = old })
	h := canaryGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, clientIP(r).String()) }))
	do := func(path string, hdr map[string]string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "127.0.0.1:5000"
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	if c, _ := do("/api/meta", map[string]string{"X-Qoldau-Client-IP": "192.168.0.77"}); c != 403 {
		t.Fatalf("без секрета: %d", c)
	}
	if c, _ := do("/api/meta", map[string]string{"X-Qoldau-Canary": "wrong", "X-Qoldau-Client-IP": "192.168.0.77"}); c != 403 {
		t.Fatalf("с чужим секретом: %d", c)
	}
	if c, b := do("/api/meta", map[string]string{"X-Qoldau-Canary": "test-secret-1", "X-Qoldau-Client-IP": "192.168.0.77"}); c != 200 || b != "192.168.0.77" {
		t.Fatalf("с секретом адрес посетителя — из заголовка: %d %q", c, b)
	}
	if c, b := do("/api/meta", map[string]string{"X-Qoldau-Canary": "test-secret-1", "X-Qoldau-Client-IP": "не адрес"}); c != 200 || b != "127.0.0.1" {
		t.Fatalf("непонятный адрес в заголовке не берётся: %d %q", c, b)
	}
	for _, p := range []string{"/api/update/apply", "/api/canary/start", "/api/screen/poll", "/api/clients", "/api/teachnet", "/api/crm/leads", "/api/backup", "/api/login", "/qoldau.exe"} {
		if c, _ := do(p, map[string]string{"X-Qoldau-Canary": "test-secret-1"}); c != 403 {
			t.Fatalf("%s — дело прежней версии, а новая его делает: %d", p, c)
		}
	}
	canarySecret = ""
	if c, _ := do("/api/meta", map[string]string{"X-Qoldau-Canary": ""}); c != 403 {
		t.Fatal("без секрета у новой версии не пускается никто")
	}
}

// Прежняя версия передаёт в новую только запросы того, кто её запустил (и его «под учёткой сотрудника»),
// со своим секретом и его адресом; живое и управление обслуживает сама; подменить заголовки нельзя.
func TestCanaryProxy(t *testing.T) {
	srv, dir, emp := setupCanaryTeam(t)
	ids := teamIDs(t, dir)
	dirID := meID(t, dir)
	var mu sync.Mutex
	var seen []map[string]string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, map[string]string{"path": r.URL.Path, "secret": r.Header.Get("X-Qoldau-Canary"), "ip": r.Header.Get("X-Qoldau-Client-IP"), "host": r.Host})
		mu.Unlock()
		writeJSON(w, map[string]any{"from": "canary"})
	}))
	t.Cleanup(fake.Close)
	last := func() map[string]string {
		mu.Lock()
		defer mu.Unlock()
		if len(seen) == 0 {
			return nil
		}
		return seen[len(seen)-1]
	}
	canarySetForTest(portOf(t, fake.URL), "test-secret-2", dirID)

	if m := dir.ok("GET", "/api/meta", nil); m["from"] != "canary" {
		t.Fatalf("запрос директора не попал в новую версию: %v", m)
	}
	if l := last(); l["secret"] != "test-secret-2" || l["ip"] != "127.0.0.1" || l["host"] != strings.TrimPrefix(srv.URL, "http://") {
		t.Fatalf("новая версия получила не то: %v", l)
	}
	// посетитель не может подставить свой секрет или чужой адрес
	req, _ := http.NewRequest("GET", srv.URL+"/api/meta", nil)
	req.Header.Set("X-Qoldau-Canary", "evil")
	req.Header.Set("X-Qoldau-Client-IP", "10.9.9.9")
	if res, err := dir.h.Do(req); err != nil {
		t.Fatal(err)
	} else {
		res.Body.Close()
	}
	if l := last(); l["secret"] != "test-secret-2" || l["ip"] != "127.0.0.1" {
		t.Fatalf("заголовки посетителя прошли в новую версию: %v", l)
	}
	n := len(seen)
	if m := emp.ok("GET", "/api/meta", nil); m["from"] == "canary" || m["me"] == nil {
		t.Fatalf("сотрудник должен остаться в прежней версии: %v", m)
	}
	for _, p := range []string{"/api/update", "/api/canary", "/api/clients", "/api/screen/poll", "/api/teachnet", "/api/crm/leads"} {
		if _, m, _ := dir.do("GET", p, nil); m != nil && m["from"] == "canary" {
			t.Fatalf("%s ушёл в новую версию, а его обслуживает прежняя", p)
		}
	}
	mu.Lock()
	if len(seen) != n {
		t.Fatalf("в новую версию ушло лишнее: %v", seen[n:])
	}
	mu.Unlock()
	// директор «под учёткой сотрудника» — тоже в новой версии
	canaryStop("проверка")
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", ids["docs"]), nil)
	canarySetForTest(portOf(t, fake.URL), "test-secret-2", dirID)
	if m := dir.ok("GET", "/api/meta", nil); m["from"] != "canary" {
		t.Fatalf("директор под учёткой сотрудника должен быть в новой версии: %v", m)
	}
	if m := emp.ok("GET", "/api/meta", nil); m["from"] == "canary" {
		t.Fatal("сам сотрудник — в прежней")
	}
}

// Новая версия перестала отвечать: проба закрывается, просмотр сразу обслуживает прежняя версия,
// изменение получает понятный отказ (повторить — пройдёт в прежней).
func TestCanaryDownFallback(t *testing.T) {
	_, dir, _ := setupCanaryTeam(t)
	dirID := meID(t, dir)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // никто не слушает
	canarySetForTest(port, "test-secret-3", dirID)
	code, m, _ := dir.do("POST", "/api/me/profile", map[string]string{"email": "test@example.kz", "phone": ""})
	if code != 502 || canaryOn() {
		t.Fatalf("изменение при упавшей новой версии: %d %v, проба закрыта: %v", code, m, !canaryOn())
	}
	dir.ok("POST", "/api/me/profile", map[string]string{"email": "test@example.kz", "phone": ""}) // повтор — уже в прежней
	canarySetForTest(port, "test-secret-3", dirID)
	if m := dir.ok("GET", "/api/meta", nil); m["me"] == nil || canaryOn() {
		t.Fatalf("просмотр при упавшей новой версии должна обслужить прежняя: %v", m)
	}
}

// Пробой управляют только директор и администратор; «ночью» — одобрение версии (и включённое ночное
// обновление); «сейчас» — только у службы Windows; всё пишется в журнал.
func TestCanaryRights(t *testing.T) {
	_, dir, emp := setupCanaryTeam(t)
	for _, p := range []string{"/api/canary/start", "/api/canary/stop", "/api/canary/promote"} {
		emp.no("POST", p, map[string]string{"when": "night"})
	}
	emp.no("GET", "/api/canary", nil)
	dir.ok("GET", "/api/canary", nil)
	dir.ok("POST", "/api/canary/stop", nil)
	dir.no("POST", "/api/canary/promote", map[string]string{"when": "когда-нибудь"})
	if e := dir.no("POST", "/api/canary/promote", map[string]string{"when": "night"}); !strings.Contains(e, "Новой версии нет") {
		t.Fatalf("одобрять нечего: %q", e)
	}
	setSetting("update_available", "9.9.9")
	setSetting("update_auto", "0")
	m := dir.ok("POST", "/api/canary/promote", map[string]string{"when": "night"})
	if setting("update_approved") != "9.9.9" || !autoUpdateOn() || m["auto_turned_on"] != true {
		t.Fatalf("ночью: одобрено %q, ночное обновление %v, ответ %v", setting("update_approved"), autoUpdateOn(), m)
	}
	if e := dir.no("POST", "/api/canary/promote", map[string]string{"when": "now"}); !strings.Contains(e, "служба") {
		t.Fatalf("сейчас — только у службы Windows: %q", e)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Обновил программу у всех' AND detail LIKE '%ночью%'`).Scan(&n)
	if n == 0 {
		t.Fatal("одобрение на ночь не записано в журнал")
	}
}

// «Обновить у себя» не запускает то, чего нет, и версии без режима пробы.
func TestCanaryStartRefuses(t *testing.T) {
	_, dir, _ := setupCanaryTeam(t)
	if e := dir.no("POST", "/api/canary/start", nil); !strings.Contains(e, "Новой версии нет") {
		t.Fatalf("новой версии нет: %q", e)
	}
	setSetting("update_available", "1.19.16")
	if e := dir.no("POST", "/api/canary/start", nil); !strings.Contains(e, "только всем сразу") {
		t.Fatalf("версия без режима пробы: %q", e)
	}
	if canaryOn() {
		t.Fatal("проба запущена, хотя не должна")
	}
}

// Весь путь «Обновить у себя»: скачать и проверить подпись, резервная копия, запуск новой версии с той же
// папкой; директор — в новой, сотрудник — в прежней; «Вернуться на старую»; «Обновить у всех» ставит ту
// же, уже проверенную программу, не скачивая заново.
func TestCanaryStartStop(t *testing.T) {
	_, dir, emp := setupCanaryTeam(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	oldKey, oldExe, oldLaunch := updatePublicKey, exeVersion, canaryLaunch
	updatePublicKey = base64.StdEncoding.EncodeToString(pub)
	exeVersion = func(string) string { return "1.19.20" }
	t.Cleanup(func() {
		updatePublicKey, exeVersion, canaryLaunch = oldKey, oldExe, oldLaunch
		githubAPI = "https://api.github.com"
		exePath = os.Executable
	})
	bin := []byte("NEW CANARY BINARY")
	gh := fakeGitHub(t, "v1.19.20", bin, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, bin))))
	githubAPI = gh.URL
	setSetting("update_repo", "me/qoldau")
	setSetting("update_token", "tok")
	setSetting("update_available", "1.19.20")
	var launched []string
	stopped := 0
	canaryLaunch = func(exe string, env []string) (func(), <-chan struct{}, error) {
		launched = env
		var port, secret string
		for _, e := range env {
			if v, ok := strings.CutPrefix(e, "QOLDAU_CANARY_PORT="); ok {
				port = v
			}
			if v, ok := strings.CutPrefix(e, "QOLDAU_CANARY_SECRET="); ok {
				secret = v
			}
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err != nil {
			return nil, nil, err
		}
		hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Qoldau-Canary") != secret {
				w.WriteHeader(403)
				return
			}
			writeJSON(w, map[string]any{"canary": true, "version": "1.19.20", "path": r.URL.Path})
		})}
		go hs.Serve(ln)
		done := make(chan struct{})
		var once sync.Once
		return func() { once.Do(func() { stopped++; hs.Close(); close(done) }) }, done, nil
	}
	st := dir.ok("POST", "/api/canary/start", nil)
	if st["on"] != true || st["ver"] != "1.19.20" {
		t.Fatalf("новая версия не запущена: %v", st)
	}
	env := strings.Join(launched, "\n")
	for _, want := range []string{"QOLDAU_DIR=" + baseDir, "QOLDAU_CANARY=1", "QOLDAU_CANARY_OLD=" + Version} {
		if !strings.Contains(env, want) {
			t.Fatalf("в окружении новой версии нет %q", want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(canaryDir(), "qoldau.exe")); string(b) != string(bin) {
		t.Fatal("проверенная программа новой версии не на месте")
	}
	if setting("last_backup") == "" {
		t.Fatal("перед запуском новой версии не сделана резервная копия")
	}
	if m := dir.ok("GET", "/api/state", nil); m["canary"] != true {
		t.Fatalf("директор должен быть в новой версии: %v", m)
	}
	if m := emp.ok("GET", "/api/state", nil); m["canary"] == true {
		t.Fatal("сотрудник должен остаться в прежней версии")
	}
	if m := dir.ok("GET", "/api/update", nil); m["canary"].(map[string]any)["ver"] != "1.19.20" || m["canary"].(map[string]any)["user_name"] == "" {
		t.Fatalf("в «Обновлениях» не видно пробы: %v", m["canary"])
	}
	dir.no("POST", "/api/canary/start", nil) // вторую не запустить
	dir.ok("POST", "/api/canary/stop", nil)
	if canaryOn() || stopped != 1 || setting("canary_ver") != "" {
		t.Fatalf("проба не закрылась: on=%v stopped=%d", canaryOn(), stopped)
	}
	if m := dir.ok("GET", "/api/state", nil); m["canary"] == true {
		t.Fatal("после «Вернуться на старую» директор должен быть в прежней версии")
	}

	// снова у себя, потом «Обновить у всех»: ставится та же программа, GitHub больше не нужен
	dir.ok("POST", "/api/canary/start", nil)
	githubAPI = "http://127.0.0.1:1" // скачать заново нельзя
	exeDir := t.TempDir()
	cur := filepath.Join(exeDir, "qoldau.exe")
	os.WriteFile(cur, []byte("OLD"), 0o755)
	exePath = func() (string, error) { return cur, nil }
	to, err := canaryPromoteNow("1.19.20")
	if err != nil || to != "1.19.20" {
		t.Fatalf("«Обновить у всех» не поставило проверенную программу: %q %v", to, err)
	}
	if b, _ := os.ReadFile(cur); string(b) != string(bin) || canaryOn() {
		t.Fatalf("на месте программы не новая версия или проба не закрыта: %q", b)
	}

	// на GitHub уже другая версия, не та, что проверяли, — ничего не ставится
	os.WriteFile(cur, []byte("OLD"), 0o755)
	githubAPI = gh.URL
	if _, err := canaryPromoteNow("1.19.19"); err == nil || !strings.Contains(err.Error(), "сначала попробуй") {
		t.Fatalf("непроверенная версия встала: %v", err)
	}
	if b, _ := os.ReadFile(cur); string(b) != "OLD" {
		t.Fatal("программа заменена непроверенной версией")
	}
}
