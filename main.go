package main

import (
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed web
var webFS embed.FS

// Version задаётся при сборке: -ldflags "-X main.Version=1.1.0"
var Version = "1.9.0"

var (
	baseDir  string
	dataDir  string
	filesDir string
	db       *sql.DB
	cfg      Config
)

type Config struct {
	Port         int  `json:"port"`
	AllowOnlyLAN bool `json:"allow_only_lan"`
}

// probeMain: тестовая сборка (метка panetest) открывает свою пробу вместо программы; в рабочей программе — nil.
var probeMain func() bool

func main() {
	if probeMain != nil && probeMain() {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	baseDir = filepath.Dir(exe)
	if d := os.Getenv("QOLDAU_DIR"); d != "" {
		baseDir = d
	}
	dataDir = filepath.Join(baseDir, "data")
	filesDir = filepath.Join(dataDir, "files")

	if len(os.Args) > 1 {
		// exe оконный: для команд берём консоль того, кто запустил (или открываем свою)
		attachConsole(os.Args[1] == "run" || os.Args[1] == "install")
		switch os.Args[1] {
		case "kiosk":
			// окно на весь экран вместо рабочего стола у учётки Windows «Сотрудник» (kiosk_windows.go)
			cmdKiosk()
			return
		case "kiosk-on", "kiosk-off":
			// заблокировать компьютер для сотрудника или снять блокировку (нужны права администратора)
			cmdKioskSet(os.Args[1] == "kiosk-on")
			return
		case "app":
			// окно программы по адресу (или найти сервер в сети): qoldau.exe app [http://адрес:8080]
			cmdApp(os.Args[2:])
			return
		case "find":
			cmdFind(os.Args[2:])
			return
		case "renew-client":
			// новая программа, скачанная окном сотрудника после обновления сервера (renew_windows.go)
			cmdRenewClient()
			return
		case "connect":
			// компьютер сотрудника: подключиться к серверу директора (так запускает строка установки, getapp.go)
			cmdConnect(os.Args[2:])
			return
		case "remove-server":
			// убрать лишний сервер с компьютера сотрудника (с правами администратора, connect_windows.go)
			cmdRemoveServer(os.Args[2:])
			return
		case "address":
			loadConfig()
			printAddresses()
			return
		case "version":
			fmt.Println(Version)
			return
		case "install":
			// установка или обновление службы (Windows): то же, что двойной щелчок и «Да»
			cmdInstall()
			return
		case "run":
			// сервер в этом окне, без установки
			run(nil)
			return
		case "restore":
			cmdRestore()
			return
		case "set-key":
			cmdSetKey()
			return
		case "reset-director":
			// Аварийный сброс пароля директора: следующий вход попросит задать новый.
			mustInit()
			_, err := db.Exec(`UPDATE users SET pass='' WHERE role='director'`)
			if err != nil {
				log.Fatal(err)
			}
			db.Exec(`DELETE FROM sessions`)
			fmt.Println("Пароль директора сброшен. Откройте программу в браузере и задайте новый.")
			return
		}
	}

	if runAsService() {
		return
	}
	// двойной щелчок по qoldau.exe: установить, обновить или открыть программу (install_windows.go)
	if launcher() {
		return
	}
	run(nil)
}

func mustInit() {
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		log.Fatal(err)
	}
	loadConfig()
	var err error
	db, err = openDB(filepath.Join(dataDir, "qoldau.db"))
	if err != nil {
		log.Fatal(err)
	}
	if err := migrate(); err != nil {
		log.Fatal(err)
	}
	keyErr = ""
	if err := loadOrCreateKey(); err != nil {
		// программа работает, но документы не открываются, пока ключ не вернут
		keyErr = err.Error()
		log.Printf("ВНИМАНИЕ: %s", keyErr)
	}
	appsMigrate() // один раз: старые вуз и приглашение студентов → первая заявка в вуз (apps.go)
}

func setupLog() { setupLogTo("log.txt") }

// setupLogTo: журнал программы в data\<name> (у новой версии на пробе — свой файл, canary.go).
func setupLogTo(name string) {
	os.MkdirAll(dataDir, 0o755)
	p := filepath.Join(dataDir, name)
	if st, err := os.Stat(p); err == nil && st.Size() > 5<<20 {
		os.Rename(p, p+".old")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		// сначала файл: у службы Windows нет консоли, запись в stderr там не удаётся,
		// и MultiWriter со stderr первым не дописывал бы журнал в файл
		log.SetOutput(io.MultiWriter(f, quietWriter{os.Stderr}))
		if logFile != nil {
			logFile.Close()
		}
		logFile = f
	}
}

// logFile — открытый файл журнала (закрывается при смене файла и в проверках).
var logFile *os.File

// quietWriter пишет, сколько получится, и никогда не возвращает ошибку.
type quietWriter struct{ w io.Writer }

func (q quietWriter) Write(p []byte) (int, error) {
	if q.w != nil {
		q.w.Write(p)
	}
	return len(p), nil
}

// startBackground: фоновые задачи службы. У новой версии на пробе («Обновить у себя», canary.go) их нет:
// штрафы, напоминания, копии, обновления, поиск сервера, вход из дома и заявки из соцсетей ведёт прежняя.
// Переменная — чтобы проверить, что новая версия на пробе их не запускает.
var startBackground = func(stop <-chan struct{}) {
	go encryptExisting()
	go confirmUpdateHealthy()

	go backgroundLoop()
	go minuteLoop()
	crmRemoveSamples()                // пример данных CRM в общей базе не нужен: удаляется один раз (crmsample.go)
	go slStart()                      // лиды продаж: раздача, если руководитель не успел (salesleads.go)
	go crmLeadsStart()                // заявки из соцсетей → сделки CRM (crmleads.go)
	go teachNetApply()                // вход из дома через интернет, если администратор его включил (teachnet.go)
	go serveDiscovery(stop, cfg.Port) // приложения сотрудников находят сервер сами (discover.go)
}

// run запускает веб-сервер. stop закрывается, когда служба Windows останавливается.
func run(stop <-chan struct{}) {
	loadCanaryEnv()
	if canaryMode {
		// новая версия «только у администратора»: её запустила прежняя (canary.go) — только веб, без фоновых задач
		runCanary(stop)
		return
	}
	setupLog()
	if startupUpdateCheck() {
		exitProcess(3) // откат на прежнюю версию: служба перезапустит её
	}
	mustInit()
	log.Printf("Qoldau %s запускается, папка %s", Version, baseDir)
	canaryCleanup() // проба новой версии, запущенная до перезапуска, закрылась вместе с ним (canary.go)
	startBackground(stop)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           securityHeaders(lanOnly(hostCheck(canaryRoute(routes())))), // запросы того, кто пробует новую версию, — в неё (canary.go)
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	go func() {
		if stop != nil {
			<-stop
			if canaryOn() {
				canaryStop("программа остановлена")
			}
			srv.Close()
		}
	}()
	printAddresses()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Printf("Ошибка сервера: %v", err)
		if stop == nil {
			fmt.Println("Нажмите Enter, чтобы закрыть окно.")
			fmt.Scanln()
		}
		os.Exit(1)
	}
}

func loadConfig() {
	cfg = Config{Port: 8080, AllowOnlyLAN: true}
	p := filepath.Join(dataDir, "config.json")
	b, err := os.ReadFile(p)
	if err == nil {
		json.Unmarshal(b, &cfg)
	} else {
		os.MkdirAll(dataDir, 0o755)
		b, _ := json.MarshalIndent(cfg, "", "  ")
		os.WriteFile(p, b, 0o644)
	}
	if cfg.Port == 0 {
		cfg.Port = 8080
	}
}

func lanIPs() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.To4() == nil || ipn.IP.IsLoopback() || ipn.IP.IsLinkLocalUnicast() {
			continue
		}
		out = append(out, ipn.IP.String())
	}
	sort.Strings(out)
	return out
}

func printAddresses() {
	fmt.Println("")
	fmt.Println("Адрес программы для сотрудников (вводить в браузере):")
	for _, ip := range lanIPs() {
		fmt.Printf("    http://%s:%d\n", ip, cfg.Port)
	}
	fmt.Printf("На самом сервере: http://localhost:%d\n\n", cfg.Port)
}

// ---------- безопасность ----------

var privateNets []*net.IPNet

func init() {
	for _, c := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10", "::1/128", "fc00::/7", "fe80::/10"} {
		_, n, _ := net.ParseCIDR(c)
		privateNets = append(privateNets, n)
	}
}

func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

func lanOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cfg.AllowOnlyLAN {
			ip := clientIP(r)
			ok := false
			for _, n := range privateNets {
				if ip != nil && n.Contains(ip) {
					ok = true
					break
				}
			}
			if !ok {
				http.Error(w, "Доступ только из сети офиса", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "geolocation=(), microphone=(self), camera=(), payment=(), usb=()")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/crm/") {
			// CRM открывается внутри окна Qoldau (раздел «CRM»): рамка — только со своего сервера
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; frame-src 'self' blob:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'self'")
		} else if !strings.HasPrefix(r.URL.Path, "/api/docs/") {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; frame-src 'self'; object-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		}
		h.ServeHTTP(w, r)
	})
}

func routes() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	static := http.FileServer(http.FS(sub))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	}))

	// без входа
	mux.HandleFunc("GET /install", hInstallScript) // установка у сотрудника одной строкой (getapp.go)
	mux.HandleFunc("GET /qoldau.exe", hAppExe)
	mux.HandleFunc("GET /qoldau.exe.sig", hAppSig) // подпись этой программы: окно сотрудника проверяет её перед обновлением
	mux.HandleFunc("GET /api/state", hState)
	mux.HandleFunc("POST /api/setup", hSetup)
	mux.HandleFunc("POST /api/login", hLogin)
	mux.HandleFunc("POST /api/register", hRegister)
	mux.HandleFunc("POST /api/logout", hLogout)

	// все сотрудники
	a := func(p string, f func(http.ResponseWriter, *http.Request, *User)) { mux.Handle(p, auth(f, false)) }
	d := func(p string, f func(http.ResponseWriter, *http.Request, *User)) { mux.Handle(p, auth(f, true)) }
	crmRoutes(a) // CRM отдела продаж (crm.go, web/crm/)

	a("GET /api/meta", hMeta)
	a("POST /api/password", hChangePassword)
	a("POST /api/login-name", hChangeLogin)
	a("GET /api/students", hStudents)
	a("POST /api/students", noRepeat(hCreateStudent))
	a("GET /api/students/{id}", hStudent)
	a("GET /api/students/{id}/photo", hStudentPhoto) // аватарка — фото 3×4 из документов (stphoto.go)
	a("PATCH /api/students/{id}", hUpdateStudent)
	a("POST /api/students/{id}/check", hCheck)
	a("POST /api/students/{id}/sub", hSub)
	a("POST /api/students/{id}/done", hDone)
	a("POST /api/students/{id}/return", hReturn)
	a("POST /api/students/{id}/refund", noRepeat(hRefundSend)) // отправить юристу на возврат или взять самому (refunds.go)
	a("GET /api/refunds", hRefunds)
	a("POST /api/refunds/{id}/take", hRefundTake)
	a("POST /api/refunds/{id}/close", hRefundClose)
	a("POST /api/students/{id}/graduate", hGraduate)
	a("POST /api/students/{id}/comments", noRepeat(hComment))
	a("POST /api/students/{id}/docs", hUpload)
	d("POST /api/students/{id}/contract-pull", hContractPull) // contractfile.go: повтор безопасен — копирует, только пока договора нет
	// заявки в вузы и закрытая заметка подачи (apps.go)
	a("POST /api/students/{id}/apps", noRepeat(hAppCreate))
	a("PATCH /api/students/{id}/apps/{app}", hAppUpdate)
	a("POST /api/students/{id}/apps/{app}/choose", hAppChoose)
	a("DELETE /api/students/{id}/apps/{app}", hAppDelete)
	a("GET /api/students/{id}/apply-note", hApplyNote)
	a("PUT /api/students/{id}/apply-note", hSetApplyNote)
	a("GET /api/docs/{id}", hDownload)
	// «Диск»: личные «Мои загрузки» (disk.go). Документы студентов проводник берёт из /api/students*.
	a("GET /api/disk", hDisk)
	a("POST /api/disk/folder", noRepeat(hDiskFolder))
	a("PATCH /api/disk/{id}", hDiskRename)
	a("POST /api/disk/{id}/move", hDiskMove)
	a("DELETE /api/disk/{id}", hDiskDelete)
	a("POST /api/disk/upload", hDiskUpload)
	a("GET /api/disk/{id}/file", hDiskFile)
	a("GET /api/returns", hReturns)
	a("POST /api/returns/{id}/{act}", hReturnResolve)
	a("GET /api/groups", hGroups)
	a("POST /api/groups", noRepeat(hCreateGroup))
	a("PATCH /api/groups/{id}", hUpdateGroup)
	a("DELETE /api/groups/{id}", hDeleteGroup)
	a("GET /api/time/me", hMyTime)
	a("POST /api/time/{act}", hTimeAct)
	a("GET /api/me/stats", hMyStats)
	a("GET /api/me/pay", hMyPay)         // своя зарплата: начислено, выплачено, осталось (paypay.go)
	a("GET /api/me/profile", hMyProfile) // «Мой профиль»: фото, почта, телефон (profile.go)
	a("POST /api/me/profile", hSetMyProfile)
	a("POST /api/me/photo", hSetMyPhoto)
	a("DELETE /api/me/photo", hDeleteMyPhoto)
	a("GET /api/ny/photo", hNYPhoto)     // фото новогоднего поздравления (nygreet.go)
	d("POST /api/ny/photo", hNYPhotoPut) // меняет только администратор: проверка внутри
	d("DELETE /api/ny/photo", hNYPhotoDelete)
	a("GET /api/users/{id}/photo", hUserPhoto)
	d("POST /api/users/{id}/photo", hSetUserPhoto) // фото сотрудника ставят директор и администратор (profile.go)
	d("DELETE /api/users/{id}/photo", hDeleteUserPhoto)
	a("GET /api/me/prefs/{key}", hGetPref) // вкладки браузера (prefs.go)
	a("POST /api/me/prefs/{key}", hPutPref)
	a("POST /api/me/weblog", hWebLogPut)  // страница сотрудника пишет, какой сайт открыла (weblog.go)
	a("GET /api/me/gpt-chat", hMyGptChat) // свой постоянный чат ChatGPT (gptchat.go)
	a("POST /api/me/gpt-chat", hSetMyGptChat)
	d("DELETE /api/users/{id}/gpt-chat", hResetGptChat)
	a("POST /api/login-as/back", hLoginAsBack) // директор возвращается из учётки сотрудника (loginas.go)
	// «Экран сотрудника» (screen.go): директор и администратор смотрят экран сотрудника и управляют им;
	// окно сотрудника присылает снимки и получает нажатия. Права проверяются внутри.
	a("POST /api/screen/{id}/start", hScreenStart)
	a("POST /api/screen/{id}/stop", hScreenStop)
	a("GET /api/screen/{id}", hScreenState)
	a("GET /api/screen/{id}/frame", hScreenFrame)
	a("POST /api/screen/{id}/input", hScreenInput)
	a("GET /api/screen/poll", hScreenPoll)
	a("POST /api/screen/frame", hScreenPush)

	// только директор
	d("POST /api/students/{id}/move", hMove)
	d("DELETE /api/students/{id}", hDeleteStudent)
	d("GET /api/users", hUsers)
	d("GET /api/clients", hClients)                   // компьютеры сотрудников на связи и их программа (clientinfo.go)
	d("POST /api/clients/update", hClientsUpdate)     // «Обновить все»
	d("POST /api/clients/{id}/update", hClientUpdate) // «Обновить» у одного компьютера
	d("GET /api/teachnet", hTeachNet)                 // вход из дома (teachnet.go): включить, ссылка — только администратору
	d("POST /api/teachnet", hTeachNet)
	d("GET /api/teachnet/access", hTeachNetAccess) // «Кому можно из дома»: только администратору и только из офиса
	d("POST /api/teachnet/access", hTeachNetAccess)
	d("POST /api/users", noRepeat(hCreateUser))
	d("GET /api/users/bm", hBmUsers)
	d("POST /api/users/bm", hBmUsersApply)
	d("PATCH /api/users/{id}", hUpdateUser)
	d("DELETE /api/users/{id}", hDeleteUser)
	d("GET /api/summary", hSummary)
	d("GET /api/summary/reports", hSummaryReports) // все отчёты за месяц для «Сводки» (reports.go)
	d("GET /api/time/day", hTimeDay)
	d("GET /api/payroll", hPayroll)
	d("POST /api/payroll/pay", noRepeat(hSalaryPay))
	d("DELETE /api/payroll/pay/{id}", hSalaryPayDelete)
	d("POST /api/users/{id}/login-as", hLoginAs)
	d("POST /api/users/{id}/password-view", hPassView) // «Показать пароль» сотрудника — только администратору, после своего пароля (passview.go)
	d("POST /api/violations/{id}/excuse", hExcuse)
	d("GET /api/settings", hSettings)
	d("POST /api/settings", hSaveSettings)
	d("POST /api/backup", hBackupNow)
	d("GET /api/update", hUpdateInfo)
	d("POST /api/update/check", hUpdateCheck)
	d("POST /api/update/apply", hUpdateApply)
	d("POST /api/update/settings", hUpdateSettings)
	// «Обновить у себя»: новая версия только у администратора, сотрудники в прежней (canary.go)
	d("GET /api/canary", hCanaryStatus)
	d("POST /api/canary/start", hCanaryStart)
	d("POST /api/canary/stop", hCanaryStop)
	d("POST /api/canary/promote", hCanaryPromote)
	d("GET /api/audit", hAudit)
	d("GET /api/weblog", hWebLog) // журнал сайтов: директор/администратор (weblog.go)
	d("POST /api/security/key", hShowKey)
	d("POST /api/security/key-saved", hKeySaved)
	d("GET /api/import/template", hImportTemplate)
	d("POST /api/import/preview", hImportPreview)
	d("POST /api/import/commit", hImportCommit)
	a("GET /api/partners", hPartners) // вузы: продажники смотрят карточки, без контактов и комиссии (partners.go)
	d("POST /api/partners/{id}/media", hAddPartnerMedia)
	d("DELETE /api/partners/{id}/media/{mid}", hDeletePartnerMedia)
	d("POST /api/partners", noRepeat(hCreatePartner))
	d("PATCH /api/partners/{id}", hUpdatePartner)
	d("DELETE /api/partners/{id}", hDeletePartner)
	d("GET /api/deals", hDeals)
	d("POST /api/deals", noRepeat(hCreateDeal))
	a("GET /api/deals/next-no", hNextContractNo)
	d("GET /api/deals/register", hContractRegister) // реестр договоров с №1
	d("GET /api/deals/due", hDealsDue)
	d("GET /api/deals/refused", hDealsRefused) // колонка «Отказались (возврат)» на доске «Студенты»
	d("GET /api/deals/control", hDealsControl)
	a("GET /api/deals/noseller", hDealsNoSeller)           // договоры без продажника
	a("POST /api/deals/{id}/seller", hDealSeller)          // директор, админ; РОП — только свой отдел (dealseller.go)
	a("GET /api/search", hSearch)                          // директор и админ — всё; РОП — договоры своего отдела                          // поиск вверху программы: ФИО студента, № договора, телефон
	a("POST /api/deals/assign-seller", hDealsAssignSeller) // закрепить их за продажником
	d("POST /api/deals/import", hDealsImport)
	d("GET /api/deals/{id}", hDeal)
	d("PATCH /api/deals/{id}", hUpdateDeal)
	d("DELETE /api/deals/{id}", hDeleteDeal)
	d("POST /api/deals/{id}/items", noRepeat(hDealItem))
	d("POST /api/deals/{id}/plan-split", noRepeat(hDealPlanSplit)) // «Разбить на 2 / 3» (dealcard.go)
	d("DELETE /api/deals/{id}/items/{kind}/{iid}", hDealItemDelete)
	d("POST /api/deals/{id}/link", hDealLink)
	d("GET /api/expenses", hExpenses)
	d("POST /api/expenses", noRepeat(hCreateExpense))
	d("POST /api/expenses/import", hExpensesImport)
	d("PATCH /api/expenses/{id}", hUpdateExpense)
	d("DELETE /api/expenses/{id}", hDeleteExpense)
	d("GET /api/finance/month", hFinMonth)
	d("GET /api/finance/year", hFinYear)
	d("GET /api/finance/accounts", hFinAccounts)
	d("POST /api/finance/moves", noRepeat(hFinMove))
	d("DELETE /api/finance/moves/{id}", hFinMoveDelete)
	d("GET /api/finance/excel", hFinExcel)
	d("GET /api/admissions", hAdmissions)
	d("POST /api/admissions/import", hAdmissionsImport)
	a("GET /api/advance/me", hMyAdvance)
	a("POST /api/advance", noRepeat(hAskAdvance))
	a("POST /api/advance/{id}/cancel", hCancelAdvance)
	d("GET /api/advances", hAdvances)
	d("POST /api/advances/import", hAdvancesImport)
	d("POST /api/advances/give", noRepeat(hGiveAdvance)) // директор сам записывает выданный аванс (advance.go)
	d("POST /api/advances/{id}/decide", hAdvanceDecide)
	d("POST /api/users/{id}/advance-block", hAdvanceBlock)
	// обучение (teaching.go): учитель видит только своих учеников, директор и администратор — всё
	a("GET /api/teaching", hTeaching)
	a("POST /api/teaching/students", noRepeat(hTeachCreate))
	a("GET /api/teaching/students/{id}", hTeachStudent)
	a("GET /api/teaching/students/{id}/dossier", hTeachStudent) // то же, что карточка, но в журнал пишется «досье»
	a("PATCH /api/teaching/students/{id}", hTeachUpdate)
	d("DELETE /api/teaching/students/{id}", hTeachDelete)
	a("POST /api/teaching/students/{id}/reports", noRepeat(hTeachReport))
	a("DELETE /api/teaching/reports/{id}", hTeachReportDelete)
	a("POST /api/teaching/marks", hTeachMark)
	a("POST /api/teaching/marks/clear", hTeachMarkClear)
	a("POST /api/teaching/marks/bulk", hTeachMarkBulk)
	a("POST /api/teaching/archive", hTeachArchive)
	d("POST /api/teaching/assign", hTeachAssign)
	a("POST /api/teaching/groups", noRepeat(hTeachGroupCreate))
	a("GET /api/teaching/groups/{id}", hTeachGroup)
	a("GET /api/teaching/journal", hTeachJournal)
	a("PATCH /api/teaching/groups/{id}", hTeachGroupUpdate)
	d("DELETE /api/teaching/groups/{id}", hTeachGroupDelete)
	d("GET /api/teaching/credits", hTeachCredits)
	d("POST /api/teaching/rate", hTeachRate)
	d("GET /api/teaching/export", hTeachExport)
	d("POST /api/teaching/import", hTeachImport)

	// задачи, лента, сообщения (tasks.go, feed.go, messages.go): каждый видит своё, директор — всё
	a("GET /api/inbox", hInbox)
	a("GET /api/tasks", hTasks)
	a("POST /api/tasks", noRepeat(hCreateTask))
	a("POST /api/tasks/seen", hTasksSeen)
	a("GET /api/tasks/{id}", hTask)
	a("PATCH /api/tasks/{id}", hUpdateTask)
	a("POST /api/tasks/{id}/status", hTaskStatus)
	a("POST /api/tasks/{id}/ack", hTaskAck)
	a("POST /api/tasks/{id}/cancel", hTaskCancel)
	a("POST /api/tasks/{id}/reopen", hTaskReopen)
	a("GET /api/feed", hFeed)
	a("POST /api/feed", noRepeat(hCreatePost))
	a("DELETE /api/feed/{id}", hDeletePost)
	a("POST /api/feed/{id}/like", hLikePost)
	a("POST /api/feed/{id}/comments", noRepeat(hCommentPost))
	a("POST /api/feed/{id}/ack", hAckPost)
	d("POST /api/feed/{id}/pin", hPinPost)
	a("DELETE /api/feed/comments/{id}", hDeleteFeedComment)
	a("GET /api/chats", hChats)
	a("GET /api/chats/all", hChatAll)
	a("POST /api/chats/all", hSendAll)
	a("GET /api/chats/dm/{id}", hChatDM)
	a("POST /api/chats/dm/{id}", hSendDM)
	d("GET /api/chats/pair", hChatPair)
	d("DELETE /api/chats/dm/{id}", hDeleteChatDM) // удалить всю переписку (только директор и администратор)
	d("DELETE /api/chats/pair", hDeleteChatPair)
	a("DELETE /api/messages/{id}", hDeleteMsg)
	a("POST /api/attachments", hUploadAttachment)
	a("POST /api/bugreport", noRepeat(hBugReport)) // кнопка «Ошибка»: отчёт со снимком экрана — админу
	a("GET /api/attachments/{id}", hAttachment)
	d("POST /api/comms/import", hCommsImport)
	// зарплата и бонусы продажников (salespay_api.go): директор — всё, продажник — только своё
	d("GET /api/salespay", hSalesPay)
	d("GET /api/salespay/report", hSalesPayReport)
	d("GET /api/salespay/journal", hSalesPayJournal)
	d("GET /api/salespay/recheck", hSalesRecheck)
	d("GET /api/salespay/staff", hSalesStaff)
	d("POST /api/salespay/staff", noRepeat(hSalesStaffCreate))
	d("PATCH /api/salespay/staff/{id}", hSalesStaffUpdate)
	d("POST /api/salespay/depts", noRepeat(hSalesDeptCreate))
	d("PATCH /api/salespay/depts/{id}", hSalesDeptUpdate)
	d("POST /api/salespay/settings", hSalesPaySettings)
	d("POST /api/salespay/deal-seller", hSalesDealSeller)
	d("POST /api/salespay/week-pay", hSalesWeekPay)
	d("POST /api/salespay/pay", noRepeat(hSalesPayAct))
	d("POST /api/salespay/items", noRepeat(hSalesItem))
	d("DELETE /api/salespay/items/{id}", hSalesItemDelete)
	d("POST /api/salespay/entry", noRepeat(hSalesEntry))
	d("POST /api/salespay/weeks", hSalesWeekMonth)
	d("POST /api/salespay/close", hSalesClose)
	d("POST /api/salespay/import", hSalesPayImport)
	a("GET /api/my/sales", hMySales)
	a("POST /api/my/deals", noRepeat(hMyDealCreate))
	a("POST /api/my/deals/{id}/items", noRepeat(hMyDealPay))
	a("GET /api/team/sales", hTeamSales)
	a("GET /api/salesplan", hSalesPlan)               // план отдела продаж: директор, администратор, РОП, продажник (salesplan.go)
	a("POST /api/salesplan", noRepeat(hSetSalesPlan)) // ставят директор и администратор; РОП — в последние 5 дней месяца
	a("GET /api/salesplan/months", hSalesPlanMonths)  // отчёт по месяцам: план, собрано, договоры, продажи
	a("POST /api/team/hide", hTeamHide)
	a("GET /api/leads", hSaleLeads) // лиды отдела продаж: раздача руководителем (salesleads.go)
	a("GET /api/leads/list", hSaleLeadsList)
	a("GET /api/leads/{id}", hSaleLead)
	a("POST /api/leads", noRepeat(hSaleLeadAdd))
	a("POST /api/leads/give", hSaleLeadGive)
	a("POST /api/leads/mode", hSaleLeadMode)
	d("POST /api/leads/dept", noRepeat(hSaleLeadDept)) // новый отдел продаж или состав
	d("GET /api/leads/dept/{id}", hSaleLeadDeptUse)
	d("POST /api/leads/dept/{id}/delete", hSaleLeadDeptDelete)
	a("POST /api/leads/idle", hSaleIdleSet) // через сколько минут таймер красный: только администратор
	a("GET /api/leads/stats", hSaleStats)   // «Аналитика»: кто как работает (salesstat.go)
	a("POST /api/leads/{id}/status", hSaleLeadStatus)
	a("PATCH /api/leads/{id}", hSaleLeadEdit)
	a("DELETE /api/leads/{id}", hSaleLeadDelete)
	a("GET /api/my/leads", hMyLeads) // свои лиды продажника (myleads.go)
	a("POST /api/my/leads/{id}/open", hMyLeadOpen)
	a("POST /api/my/leads/{id}/status", hMyLeadStatus)
	a("PATCH /api/my/leads/{id}", hMyLeadName)
	a("POST /api/my/calls", hMyCallAdd) // записи звонков отдела продаж (salescalls.go)
	a("GET /api/my/calls", hMyCalls)
	a("POST /api/my/calls/live", hMyCallLive) // «сейчас звоню»: таймер «Без звонка» (salesidle.go)
	a("POST /api/my/calls/{id}/match", hMyCallMatch)
	a("GET /api/calls", hSaleCalls)
	a("GET /api/calls/{id}/audio", hSaleCallAudio)
	d("DELETE /api/calls/{id}", hSaleCallDelete)
	d("POST /api/calls/settings", hSaleCallSettings)
	a("POST /api/team/clients/{id}/archive", hTeamClientArchive) // РОП: клиент продажника своего отдела — в архив или обратно
	a("DELETE /api/team/clients/{id}", hTeamClientDelete)        // РОП: удалить черновик клиента своего отдела
	a("GET /api/my/clients", hMyClients)
	a("POST /api/my/clients", noRepeat(hMyClientCreate))
	a("PATCH /api/my/clients/{id}", hMyClientUpdate)
	a("DELETE /api/my/clients/{id}", hMyClientDelete)
	a("POST /api/my/clients/{id}/files", hMyClientFile)
	a("DELETE /api/my/clients/{id}/files/{aid}", hMyClientFileDelete)
	a("POST /api/my/clients/{id}/send", noRepeat(hMyClientSend))
	a("GET /api/deals/{id}/receipts", hDealReceipts)
	a("POST /api/deals/{id}/payments/{pid}/receipt", hPayReceipt)
	d("GET /api/contracts/templates", hContractTemplates)
	d("GET /api/contracts/prefill", hContractPrefill)
	d("GET /api/contracts", hContracts)
	d("POST /api/contracts/preview", hContractPreview)
	d("POST /api/contracts", noRepeat(hSaveContract))
	d("GET /api/contracts/{id}/docx", hContractFile)
	d("DELETE /api/contracts/{id}", hDeleteContract)
	// библиотека документов (doclib.go): сотрудник видит только документы своих студентов
	a("GET /api/doclib", hDocLib)
	a("GET /api/doclib/packs", hDocLibPacks)
	a("GET /api/doclib/log", hDocLibLog)
	a("GET /api/doclib/{id}", hDocLibOne)
	a("POST /api/doclib/{id}/status", hDocLibStatus)
	a("POST /api/doclib/{id}/dates", hDocLibDates)
	a("POST /api/doclib/{id}/note", hDocLibNote)
	d("POST /api/doclib/{id}/move", hDocLibMove)
	d("DELETE /api/doclib/{id}", hDocLibDelete)
	d("POST /api/doclib/import", hDocLibImport)
	d("GET /api/students/{id}/docs.zip", hDocLibZip)
	for _, add := range testRoutes {
		add(mux, d)
	}
	return mux
}

// testRoutes: пути только для проверочных сборок (файлы с отдельным тегом сборки, например canary_e2e.go).
// В рабочей программе список пуст.
var testRoutes []func(mux *http.ServeMux, d func(string, func(http.ResponseWriter, *http.Request, *User)))

// ---------- утилиты ----------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

const tsLayout = "2006-01-02 15:04:05"
const dayLayout = "2006-01-02"

// now — текущее время; в тестах подменяется, чтобы проверить конец рабочего дня и переработку.
var now = time.Now

func nowS() string   { return now().Format(tsLayout) }
func todayS() string { return now().Format(dayLayout) }
func parseTS(s string) time.Time {
	t, _ := time.ParseInLocation(tsLayout, s, time.Local)
	return t
}
func parseDay(s string) (time.Time, bool) {
	t, err := time.ParseInLocation(dayLayout, s, time.Local)
	return t, err == nil
}
