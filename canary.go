package main

// «Обновить у себя»: новая версия сначала приходит только администратору, на рабочей базе, а сотрудники
// работают в прежней. Когда он всё проверил — «Обновить у всех» (сейчас или ночью в 00:00).
//
// Как это устроено:
//   - Прежняя версия (служба на :8080) скачивает новую, проверяет подпись, делает резервную копию и
//     запускает её рядом: «qoldau.exe run» с QOLDAU_CANARY=1 на 127.0.0.1:<порт>, с той же папкой данных.
//     Новая версия при запуске дописывает базу (migrate) и дальше только отвечает на запросы: фоновых задач
//     (штрафы, напоминания, копии, поиск сервера, вход из дома, заявки из соцсетей, обновления) у неё нет.
//   - Прежняя версия передаёт в новую запросы того, кто её запустил (по его сессии, в том числе «под
//     учёткой сотрудника»), остальные обслуживает сама. Живое из памяти прежней версии и всё, что
//     управляет программами и портами, не передаётся никогда: canaryLocalPath.
//   - Новая версия принимает только запросы с секретом от прежней (X-Qoldau-Canary) и берёт адрес
//     посетителя из X-Qoldau-Client-IP — для журнала, пределов входа и fromThisPC.
//   - Процесс новой версии живёт в объекте задания Windows (canary_windows.go): если служба
//     остановится или упадёт, он закроется сам.
//   - Пока идёт проба, обе версии работают с одной базой. Поэтому изменения базы — только добавочные (db.go).

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// canaryMinVersion: с этой версии программа умеет быть «новой версией только у администратора».
// Версии старше так не запустить: у них нет режима без фоновых задач, они бы штрафовали и слали заявки
// вместе с прежней.
const canaryMinVersion = "1.19.17"

// canaryDefaultPort: порт новой версии на этом компьютере (занят — берём свободный).
const canaryDefaultPort = 8081

// ---------- новая версия: режим «только для администратора» ----------

var (
	canaryMode   bool   // эту программу запустила прежняя версия как новую на пробе
	canarySecret string // секрет запросов от прежней версии
	canaryPort   = canaryDefaultPort
	canaryOld    string // версия, в которой работают сотрудники
)

// loadCanaryEnv читает режим из переменных окружения, которые ставит прежняя версия (canaryEnv).
func loadCanaryEnv() {
	canaryMode = os.Getenv("QOLDAU_CANARY") == "1"
	canarySecret = os.Getenv("QOLDAU_CANARY_SECRET")
	if p, err := strconv.Atoi(os.Getenv("QOLDAU_CANARY_PORT")); err == nil && p > 0 && p < 65536 {
		canaryPort = p
	}
	canaryOld = os.Getenv("QOLDAU_CANARY_OLD")
}

// runCanary: новая версия на пробе — только веб-сервер на 127.0.0.1, без фоновых задач (startBackground
// не вызывается) и без своих обновлений (их ведёт служба). Журнал — отдельный файл: data\log-canary.txt.
// stop (в проверках) останавливает сервер.
func runCanary(stop <-chan struct{}) {
	setupLogTo("log-canary.txt")
	if canarySecret == "" {
		log.Fatal("новую версию на пробе запускает только прежняя версия: нет QOLDAU_CANARY_SECRET")
	}
	mustInit() // дописать базу — ради этого проба и запускается на рабочих данных
	log.Printf("Qoldau %s: новая версия только для администратора (сотрудники в %s), порт %d, папка %s", Version, canaryOld, canaryPort, baseDir)
	srv := &http.Server{
		Addr:              net.JoinHostPort("127.0.0.1", strconv.Itoa(canaryPort)),
		Handler:           canaryGate(securityHeaders(lanOnly(hostCheck(routes())))),
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	if stop != nil {
		go func() { <-stop; srv.Close() }()
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Printf("Новая версия не запустилась: %v", err)
		os.Exit(1)
	}
}

// canaryGate: в новую версию пускаются только запросы прежней (с секретом). Адрес посетителя прежняя
// версия сообщает заголовком — ему верим только вместе с секретом. Чем управляет прежняя версия
// (обновления, проба, туннель, приём заявок…), новая не делает, даже если попросить её напрямую.
func canaryGate(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Qoldau-Canary")
		if canarySecret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(canarySecret)) != 1 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		r.Header.Del("X-Qoldau-Canary")
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Qoldau-Client-IP"))); ip != nil {
			r.RemoteAddr = net.JoinHostPort(ip.String(), "0")
		}
		r.Header.Del("X-Qoldau-Client-IP")
		if canaryLocalPath(r.URL.Path) {
			fail(w, 403, "Это делает прежняя версия программы")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// ---------- прежняя версия: какие запросы не передаются в новую ----------

// Не передаются в новую версию (обслуживает прежняя):
//   - /api/canary…, /api/update… — проба и обновления: ими управляет служба;
//   - /api/screen/… — «Экран сотрудника» и опрос окон: снимки, нажатия и сведения об окнах живут в
//     памяти прежней версии (screen.go, clientinfo.go);
//   - /api/clients… — список компьютеров, «Обновить все» и «Обновить» у одного (clientinfo.go);
//   - /api/teachnet… — вход из дома: туннель и его порт (teachnet.go);
//   - /api/crm/leads… — приём заявок из соцсетей: порт вебхуков и бот Telegram (crmleads.go);
//   - /api/backup — резервные копии делает служба;
//   - вход, выход, первый запуск и заявка на учётку — общая база, их обслуживает прежняя;
//   - /install, /qoldau.exe, /qoldau.exe.sig — программа для компьютеров сотрудников.
var canaryLocalPrefixes = []string{"/api/canary", "/api/update", "/api/screen/", "/api/clients", "/api/teachnet", "/api/crm/leads"}

var canaryLocalExact = map[string]bool{
	"/api/backup": true, "/api/login": true, "/api/logout": true, "/api/setup": true, "/api/register": true,
	"/install": true, "/qoldau.exe": true, "/qoldau.exe.sig": true,
}

func canaryLocalPath(p string) bool {
	if canaryLocalExact[p] {
		return true
	}
	for _, pre := range canaryLocalPrefixes {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

// ---------- прежняя версия: запущенная проба ----------

var canary struct {
	sync.Mutex
	on      bool
	ver     string
	user    int64
	started string
	port    int
	secret  string
	stop    func()
	proxy   *httputil.ReverseProxy
	gen     int
}

// canaryLaunch запускает программу новой версии (canary_windows.go). Переменная — для проверок.
var canaryLaunch = startCanaryProcess

// canaryLocal — обычная обработка запросов прежней версией: сюда идёт запрос, если новая не ответила.
var canaryLocal http.Handler

func canaryDir() string { return filepath.Join(updateDir(), "canary") }

func canaryOn() bool {
	canary.Lock()
	defer canary.Unlock()
	return canary.on
}

// canaryRoute: запросы того, кто запустил новую версию, идут в неё; остальные — как обычно.
func canaryRoute(next http.Handler) http.Handler {
	canaryLocal = next
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := canaryProxyFor(r); p != nil {
			// свои заголовки защиты пришлёт новая версия: не повторяем их дважды
			for _, h := range []string{"X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Permissions-Policy", "Cross-Origin-Opener-Policy", "Content-Security-Policy"} {
				w.Header().Del(h)
			}
			p.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// canaryProxyFor: передать ли этот запрос в новую версию. Да — если она запущена, запрос не из списка
// прежней версии, и сессия принадлежит тому, кто её запустил (или он работает «под учёткой сотрудника»).
func canaryProxyFor(r *http.Request) *httputil.ReverseProxy {
	canary.Lock()
	on, user, p := canary.on, canary.user, canary.proxy
	canary.Unlock()
	if !on || p == nil || canaryLocalPath(r.URL.Path) || fromNet(r) {
		return nil
	}
	key := sessionKey(r)
	if key == "" {
		return nil
	}
	var uid int64
	var asBy sql.NullInt64
	if db.QueryRow(`SELECT user_id,as_by FROM sessions WHERE token=?`, key).Scan(&uid, &asBy) != nil {
		return nil
	}
	if uid != user && !(asBy.Valid && asBy.Int64 == user) {
		return nil
	}
	return p
}

func newCanaryProxy(port int, secret string) *httputil.ReverseProxy {
	target := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	return &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			ip := clientIP(req)
			req.URL.Scheme, req.URL.Host = "http", target
			// Host остаётся прежним (адрес сервера): новая версия проверяет его так же (hostCheck)
			req.Header.Del("X-Qoldau-Canary")
			req.Header.Del("X-Qoldau-Client-IP")
			req.Header.Set("X-Qoldau-Canary", secret)
			if ip != nil {
				req.Header.Set("X-Qoldau-Client-IP", ip.String())
			}
		},
		FlushInterval: 200 * time.Millisecond,
		ErrorHandler:  canaryProxyError,
	}
}

// canaryProxyError: новая версия не ответила. Если её процесса уже нет или она не слушает порт — проба
// закрывается, и дальше всё снова обслуживает прежняя версия; просмотр (GET) она обслужит сразу.
func canaryProxyError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return // посетитель сам закрыл страницу
	}
	var op *net.OpError
	down := errors.As(err, &op) && op.Op == "dial"
	if down {
		log.Printf("Новая версия не отвечает (%s %s): %v", r.Method, r.URL.Path, err)
		canaryStop("новая версия перестала отвечать")
	}
	if down && (r.Method == "GET" || r.Method == "HEAD") && canaryLocal != nil {
		// r — уже запрос «в новую версию»: возвращаем ему прежний вид
		lr := r.Clone(r.Context())
		lr.URL.Scheme, lr.URL.Host = "", ""
		lr.Header.Del("X-Qoldau-Canary")
		lr.Header.Del("X-Qoldau-Client-IP")
		canaryLocal.ServeHTTP(w, lr)
		return
	}
	if down {
		fail(w, 502, "Новая версия остановилась. Повтори действие — теперь оно пройдёт в прежней версии.")
		return
	}
	fail(w, 502, "Новая версия не ответила. Повтори действие.")
}

// canaryStop закрывает пробу: процесс новой версии — долой, запросы снова обслуживает прежняя.
func canaryStop(reason string) {
	canary.Lock()
	stop, was := canary.stop, canary.on
	canary.on, canary.ver, canary.user, canary.started, canary.port, canary.secret = false, "", 0, "", 0, ""
	canary.stop, canary.proxy = nil, nil
	canary.gen++
	canary.Unlock()
	if stop != nil {
		stop()
	}
	canaryForget()
	if was {
		log.Printf("Новая версия на пробе закрыта: %s", reason)
	}
}

func canaryForget() {
	for _, k := range []string{"canary_ver", "canary_user", "canary_started", "canary_port"} {
		setSetting(k, "")
	}
}

// canaryCleanup при запуске службы: проба, запущенная до перезапуска, закрылась вместе с прежней
// службой (объект задания) — убираем её следы.
func canaryCleanup() {
	if setting("canary_ver") != "" {
		log.Printf("Проба новой версии %s закрылась вместе с прежним запуском программы", setting("canary_ver"))
		canaryForget()
	}
	os.RemoveAll(canaryDir())
}

type canaryInfo struct {
	On       bool   `json:"on"`
	Ver      string `json:"ver,omitempty"`
	User     int64  `json:"user,omitempty"`
	UserName string `json:"user_name,omitempty"`
	Started  string `json:"started,omitempty"`
}

func canaryStatus() canaryInfo {
	canary.Lock()
	c := canaryInfo{On: canary.on, Ver: canary.ver, User: canary.user, Started: canary.started}
	canary.Unlock()
	if c.On {
		if u, err := loadUser(c.User); err == nil {
			c.UserName = u.Name
		}
	}
	return c
}

// canaryOK: эту версию можно запустить «у себя» (в ней есть режим пробы).
func canaryOK(ver string) bool { return ver != "" && !newerVersion(canaryMinVersion, ver) }

// ---------- запуск ----------

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// freeCanaryPort: нужный порт свободен — он, занят — любой свободный.
func freeCanaryPort(want int) int {
	if ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(want))); err == nil {
		ln.Close()
		return want
	}
	if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		p := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		return p
	}
	return want
}

// canaryEnv: окружение для новой версии — та же папка программы и данных, режим пробы, порт и секрет.
func canaryEnv(port int, secret string) []string {
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(strings.ToUpper(e), "QOLDAU_") {
			continue
		}
		env = append(env, e)
	}
	return append(env, "QOLDAU_DIR="+baseDir, "QOLDAU_CANARY=1", "QOLDAU_CANARY_PORT="+strconv.Itoa(port),
		"QOLDAU_CANARY_SECRET="+secret, "QOLDAU_CANARY_OLD="+Version)
}

// canaryWaitReady ждёт, пока новая версия ответит (она в это время дописывает базу).
func canaryWaitReady(port int, secret string, exited <-chan struct{}, wait time.Duration) error {
	cl := &http.Client{Timeout: 3 * time.Second}
	addr := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + "/api/state"
	end := time.Now().Add(wait)
	for time.Now().Before(end) {
		select {
		case <-exited:
			return errors.New("программа новой версии закрылась сразу после запуска")
		default:
		}
		req, _ := http.NewRequest("GET", addr, nil)
		req.Header.Set("X-Qoldau-Canary", secret)
		if res, err := cl.Do(req); err == nil {
			var st struct {
				Canary bool `json:"canary"`
			}
			json.NewDecoder(res.Body).Decode(&st)
			res.Body.Close()
			if res.StatusCode == 200 && st.Canary {
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("новая версия не ответила за %d мин", int(wait.Minutes()))
}

// canaryStartWith запускает уже проверенную программу exe версии ver «только у» пользователя uid.
func canaryStartWith(exe, ver string, uid int64) error {
	port := freeCanaryPort(canaryDefaultPort)
	secret := randHex(32)
	stop, exited, err := canaryLaunch(exe, canaryEnv(port, secret))
	if err != nil {
		return fmt.Errorf("новая версия не запустилась: %v", err)
	}
	if err := canaryWaitReady(port, secret, exited, 3*time.Minute); err != nil {
		stop()
		return fmt.Errorf("%v. Подробности — в файле data\\log-canary.txt", err)
	}
	canary.Lock()
	canary.on, canary.ver, canary.user, canary.started, canary.port, canary.secret = true, ver, uid, nowS(), port, secret
	canary.stop, canary.proxy = stop, newCanaryProxy(port, secret)
	canary.gen++
	gen, started := canary.gen, canary.started
	canary.Unlock()
	setSetting("canary_ver", ver)
	setSetting("canary_user", strconv.FormatInt(uid, 10))
	setSetting("canary_started", started)
	setSetting("canary_port", strconv.Itoa(port))
	go func() {
		<-exited
		canary.Lock()
		same := canary.on && canary.gen == gen
		canary.Unlock()
		if same {
			canaryStop("программа новой версии закрылась сама")
		}
	}()
	log.Printf("Новая версия %s запущена только у пользователя %d (порт %d)", ver, uid, port)
	return nil
}

// hCanaryStart: «Обновить у себя».
func hCanaryStart(w http.ResponseWriter, r *http.Request, u *User) {
	if canaryMode {
		fail(w, 400, "Это новая версия на пробе: пробой управляет прежняя версия")
		return
	}
	if u.AsBy != 0 {
		fail(w, 403, "Вернись в свою учётку: новую версию запускают из своей")
		return
	}
	avail := setting("update_available")
	if avail == "" || !newerVersion(avail, Version) {
		fail(w, 400, "Новой версии нет. Нажми «Проверить», если она только что вышла")
		return
	}
	if !canaryOK(avail) {
		fail(w, 400, fmt.Sprintf("Версию %s можно поставить только всем сразу: «Обновить у себя» работает с версии %s", avail, canaryMinVersion))
		return
	}
	if c := canaryStatus(); c.On {
		fail(w, 400, fmt.Sprintf("Новая версия %s уже работает у %s", c.Ver, c.UserName))
		return
	}
	if !updateMu.TryLock() {
		fail(w, 400, "Обновление уже идёт")
		return
	}
	defer updateMu.Unlock()
	os.RemoveAll(canaryDir())
	exe := filepath.Join(canaryDir(), "qoldau.exe")
	ver, err := fetchVerified(exe)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if v := exeVersion(exe); !canaryOK(v) {
		fail(w, 400, fmt.Sprintf("Скачанная версия %q так не умеет: поставь её всем сразу («Обновить у всех»)", v))
		return
	}
	if err := doBackup(); err != nil {
		fail(w, 400, "Резервная копия не получилась, новая версия не запущена: "+err.Error())
		return
	}
	if err := canaryStartWith(exe, ver, u.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, canaryStatus())
}

// hCanaryStop: «Вернуться на старую» — новая версия закрывается, у всех прежняя.
func hCanaryStop(w http.ResponseWriter, r *http.Request, u *User) {
	if canaryMode {
		fail(w, 400, "Это новая версия на пробе: пробой управляет прежняя версия")
		return
	}
	canaryStop("вернули прежнюю версию: " + u.Name)
	writeJSON(w, map[string]any{"ok": true})
}

func hCanaryStatus(w http.ResponseWriter, r *http.Request, u *User) {
	writeJSON(w, map[string]any{"canary": canaryStatus(), "approved": setting("update_approved"),
		"available": setting("update_available"), "canary_ok": canaryOK(setting("update_available"))})
}

// canaryPromoteNow ставит всем версию want. Если она и запущена на пробе — ставится та же, уже
// проверенная программа (подпись проверяется ещё раз), без нового скачивания. Иначе скачивается последняя;
// если на GitHub уже другая версия, не та, что проверяли, — не ставим ничего: сначала её стоит попробовать.
func canaryPromoteNow(want string) (string, error) {
	if !updateMu.TryLock() {
		return "", errors.New("обновление уже идёт")
	}
	defer updateMu.Unlock()
	canary.Lock()
	ver := canary.ver
	canary.Unlock()
	newExe := filepath.Join(updateDir(), "qoldau.new.exe")
	os.MkdirAll(updateDir(), 0o755)
	tried := ""
	if ver != "" && ver == want {
		exe := filepath.Join(canaryDir(), "qoldau.exe")
		os.Remove(newExe)
		os.Remove(newExe + ".sig")
		if copyFile(exe, newExe) == nil && copyFile(exe+".sig", newExe+".sig") == nil {
			tried = ver
		}
	}
	canaryStop("ставим новую версию всем")
	if tried != "" && verifySignature(newExe, newExe+".sig") == nil && exeVersion(newExe) == tried && newerVersion(tried, Version) {
		return installVerified(newExe, tried)
	}
	to, err := fetchVerified(newExe)
	if err != nil {
		return "", err
	}
	if want != "" && to != want {
		os.Remove(newExe)
		return "", fmt.Errorf("на GitHub уже версия %s, а проверяли %s: сначала попробуй её у себя («Обновить у себя»)", to, want)
	}
	return installVerified(newExe, to)
}

// hCanaryPromote: «Обновить у всех» — сейчас или ночью в 00:00.
func hCanaryPromote(w http.ResponseWriter, r *http.Request, u *User) {
	if canaryMode {
		fail(w, 400, "Это новая версия на пробе: пробой управляет прежняя версия")
		return
	}
	var in struct {
		When string `json:"when"`
	}
	if readJSON(r, &in) != nil || (in.When != "now" && in.When != "night") {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.When == "night" {
		ver := canaryStatus().Ver
		if ver == "" {
			ver = setting("update_available")
		}
		if ver == "" || !newerVersion(ver, Version) {
			fail(w, 400, "Новой версии нет")
			return
		}
		setSetting("update_approved", ver)
		turnedOn := !autoUpdateOn()
		if turnedOn {
			setSetting("update_auto", "1") // просили ночью — значит, ночное обновление нужно
		}
		auditDetail(r, "версия "+ver+", ночью в 00:00")
		writeJSON(w, map[string]any{"ok": true, "approved": ver, "auto_turned_on": turnedOn})
		return
	}
	if !isService {
		fail(w, 400, "Программа запущена не как служба Windows, автообновление недоступно. Обновите через Obnovit.bat.")
		return
	}
	want := canaryStatus().Ver // проверенная на пробе версия; пробы нет — последняя вышедшая
	if want == "" {
		want = setting("update_available")
	}
	to, err := canaryPromoteNow(want)
	if err != nil {
		setSetting("update_error", now().Format("02.01.2006 15:04")+": "+err.Error())
		fail(w, 400, err.Error())
		return
	}
	auditDetail(r, "версия "+to+", сейчас")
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

// canaryAddr — для проверок: адрес новой версии.
func canaryAddr() string {
	canary.Lock()
	defer canary.Unlock()
	if !canary.on {
		return ""
	}
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(canary.port))}).String()
}
