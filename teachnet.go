package main

// Вход из дома. Открывают ссылку в браузере (компьютер или телефон) и входят в Qoldau через интернет.
// Устроено так:
//   - отдельный вход слушает только этот компьютер (127.0.0.1:8095), наружу его выводит бесплатный туннель
//     Cloudflare: программу cloudflared Qoldau скачивает с GitHub по кнопке администратора и сверяет
//     с отпечатком, который публикует GitHub; адрес сервера в сети офиса снаружи не виден;
//   - через этот вход пускают только тех, кому можно из дома (netAllowed): по умолчанию учителей
//     и директора, а администратор в «Настройках» → «Вход из дома» → «Кому можно из дома» отмечает
//     любые учётки. Сняли галочку — человека выкидывает при следующем действии. Каждый видит то же,
//     что в офисе, кроме файлов документов (паспорта и прочее), договоров и выгрузок в Excel (netBlocked),
//     CRM, ключа шифрования, паролей сотрудников и настроек входа из дома (netOfficeOnly): это только в офисе;
//   - неверные пароли из интернета закрывают только вход из интернета: подбором снаружи нельзя закрыть
//     директору или учителю вход в офисе (auth.go, acctKey с «|net»);
//   - ссылка «быстрая» (без регистрации) меняется после перезапуска сервера; «постоянная» — если в Cloudflare
//     заведён свой туннель: его ключ и адрес вставляются в «Настройках».

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var teachNetAddr = "127.0.0.1:8095" // в тестах — свободный порт

var teachNet = struct {
	sync.Mutex
	srv  *http.Server
	cmd  *exec.Cmd
	url  string // ссылка для учителей (https://…)
	host string // её имя — только с ним вход отвечает
	err  string // что не так (или что сейчас происходит)
	gen  int
}{}

var quickURLRe = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

// teachNetHostOK: вход отвечает только по своей ссылке (и на самом сервере — для проверки).
func teachNetHostOK(h string) bool {
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	h = strings.ToLower(strings.TrimSpace(h))
	if h == "127.0.0.1" || h == "localhost" || h == "::1" {
		return true
	}
	teachNet.Lock()
	defer teachNet.Unlock()
	return h != "" && h == teachNet.host
}

// teachNetGate: правила входа из интернета (см. начало файла).
func teachNetGate(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// настоящий адрес посетителя сообщает туннель: сюда (127.0.0.1) приходит только он
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip"))); ip != nil {
			r.RemoteAddr = net.JoinHostPort(ip.String(), "0")
		}
		if !teachNetHostOK(r.Host) {
			http.Error(w, "Misdirected Request", http.StatusMisdirectedRequest)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), netReqKey{}, true))
		p := r.URL.Path
		switch {
		case p == "/install" || strings.HasPrefix(p, "/qoldau.exe") || strings.HasPrefix(p, "/crm") || strings.HasPrefix(p, "/_blob") ||
			p == "/api/register" || p == "/api/setup":
			http.NotFound(w, r)
			return
		case p == "/api/login":
			if !teachNetLoginOK(w, r) {
				return
			}
		case netBlocked(p):
			fail(w, 403, "Из дома документы, договоры и выгрузки в Excel не открываются — только в офисе")
			return
		case netOfficeOnly(p):
			fail(w, 403, "Из дома это не открывается — только в офисе")
			return
		case strings.HasPrefix(p, "/api/") && p != "/api/logout":
			if u := sessionUser(r); u != nil {
				switch {
				case u.AsBy != 0: // под учёткой сотрудника из дома не работают
					if p != "/api/state" {
						fail(w, 403, "Из дома нельзя работать под учёткой сотрудника")
						return
					}
				case !netAllowed(u.Role, u.NetAccess):
					// вход из дома этой учётке закрыли: программа покажет экран входа с причиной
					if p != "/api/state" {
						fail(w, 401, netClosedMsg)
						return
					}
					dropCookie(r, cookieName) // для «состояния» — как будто не входил (метка компьютера остаётся)
				}
			}
		}
		h.ServeHTTP(w, r)
	})
}

// netRole: кому можно из дома по должности, пока администратор не решил иначе: учителям и директору.
func netRole(role string) bool { return role == "teacher" || role == "director" }

// netAllowed: можно ли учётке входить из дома. users.net_access: yes / no — так решил администратор
// («Кому можно из дома»); пусто — как по должности (netRole): новые учителя получают вход сами.
func netAllowed(role, access string) bool {
	if role == "" || role == "pending" {
		return false
	}
	switch access {
	case "yes":
		return true
	case "no":
		return false
	}
	return netRole(role)
}

const netClosedMsg = "Вход из дома для этой учётки закрыт. Войди в офисе или попроси администратора открыть вход из дома."

// netOfficeOnly: что из дома не открывается даже тем, кому можно из дома: ключ шифрования, пароли
// сотрудников и настройки входа из дома (кто узнает чужой пароль, не откроет из дома доступ другим).
func netOfficeOnly(p string) bool {
	return p == "/api/security/key" || p == "/api/security/key-saved" || strings.HasPrefix(p, "/api/teachnet") ||
		p == "/api/leads" || strings.HasPrefix(p, "/api/leads/") || p == "/api/my/leads" || strings.HasPrefix(p, "/api/my/leads/") ||
		p == "/api/calls" || strings.HasPrefix(p, "/api/calls/") || p == "/api/my/calls" || strings.HasPrefix(p, "/api/my/calls/") || // лиды продаж, как и CRM, — телефоны клиентов
		p == "/api/weblog" || // журнал сайтов сотрудников смотрят только в офисе (weblog.go)
		(strings.HasPrefix(p, "/api/users/") && strings.HasSuffix(p, "/password-view")) ||
		(strings.HasPrefix(p, "/api/students/") && strings.HasSuffix(p, "/apply-note")) // закрытая заметка подачи (apps.go)
}

// netBlocked: что из дома не открывается никому: файлы документов студентов (паспорта и прочее), все
// документы студента одним архивом, договоры, выгрузки в Excel. Это остаётся в офисе.
func netBlocked(p string) bool {
	return strings.HasPrefix(p, "/api/docs/") || strings.HasSuffix(p, "/docs.zip") ||
		(strings.HasPrefix(p, "/api/students/") && strings.HasSuffix(p, "/photo")) || // фото 3×4 студента — тоже документ (stphoto.go)
		(strings.HasPrefix(p, "/api/contracts/") && strings.HasSuffix(p, "/docx")) ||
		p == "/api/finance/excel" || p == "/api/teaching/export"
}

// netReqKey: запрос пришёл через вход из дома (fromNet).
type netReqKey struct{}

func fromNet(r *http.Request) bool {
	v, _ := r.Context().Value(netReqKey{}).(bool)
	return v
}

// teachNetLoginOK: из интернета входят только те, кому можно из дома (netAllowed), остальные — из офиса.
// Проверяем до пароля: снаружи нельзя подбирать пароли учёток, которым вход из дома закрыт. Ответ для
// несуществующего логина тот же, что для закрытой учётки.
func teachNetLoginOK(w http.ResponseWriter, r *http.Request) bool {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Login string `json:"login"`
	}
	json.Unmarshal(body, &in)
	var role, access string
	db.QueryRow(`SELECT role,net_access FROM users WHERE login=? AND deleted=0`, strings.ToLower(strings.TrimSpace(in.Login))).Scan(&role, &access)
	if !netAllowed(role, access) {
		fail(w, 403, netClosedMsg)
		return false
	}
	return true
}

func teachNetHandler() http.Handler { return securityHeaders(teachNetGate(routes())) }

// ---------- программа туннеля ----------

var cloudflaredAPI = "https://api.github.com/repos/cloudflare/cloudflared/releases/latest"

const cloudflaredAsset = "cloudflared-windows-amd64.exe"

func cloudflaredPath() string { return filepath.Join(dataDir, "tunnel", "cloudflared.exe") }

// fetchCloudflared: скачать программу туннеля с GitHub (выпуск Cloudflare) и сверить с отпечатком SHA-256,
// который GitHub публикует для этого файла. Не совпал — файл не ставится.
func fetchCloudflared() error {
	res, err := ghGet(cloudflaredAPI, "application/vnd.github+json")
	if err != nil {
		return fmt.Errorf("нет связи с GitHub: %v", err)
	}
	var rel struct {
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&rel)
	res.Body.Close()
	if err != nil {
		return fmt.Errorf("GitHub ответил непонятно: %v", err)
	}
	var url, want string
	for _, a := range rel.Assets {
		if a.Name == cloudflaredAsset {
			url, want = a.URL, strings.TrimPrefix(strings.ToLower(a.Digest), "sha256:")
		}
	}
	if url == "" || len(want) != 64 {
		return errors.New("на GitHub нет программы туннеля с отпечатком для проверки")
	}
	res, err = httpClient.Get(url)
	if err != nil {
		return fmt.Errorf("программа туннеля не скачалась: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("программа туннеля не скачалась: %s", res.Status)
	}
	dst := cloudflaredPath()
	os.MkdirAll(filepath.Dir(dst), 0o755)
	tmp := dst + ".new"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	hsh := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, hsh), io.LimitReader(res.Body, 300<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(hsh.Sum(nil)) != want {
		err = errors.New("скачанная программа туннеля не совпала с отпечатком GitHub — не ставлю")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(dst)
	return os.Rename(tmp, dst)
}

// tunnelCommand: «быстрый» туннель (ссылка *.trycloudflare.com, без регистрации) или свой (ключ из Cloudflare).
var tunnelCommand = func(token string) *exec.Cmd {
	if token != "" {
		return exec.Command(cloudflaredPath(), "tunnel", "--no-autoupdate", "run", "--token", token)
	}
	return exec.Command(cloudflaredPath(), "tunnel", "--no-autoupdate", "--url", "http://"+teachNetAddr)
}

// teachNetApply: включить, выключить или перезапустить вход учителей по настройкам.
func teachNetApply() {
	teachNet.Lock()
	defer teachNet.Unlock()
	teachNet.gen++
	gen := teachNet.gen
	if teachNet.cmd != nil && teachNet.cmd.Process != nil {
		teachNet.cmd.Process.Kill()
	}
	teachNet.cmd, teachNet.url, teachNet.host, teachNet.err = nil, "", "", ""
	if setting("teachnet_on") != "1" {
		if teachNet.srv != nil {
			teachNet.srv.Close()
			teachNet.srv = nil
		}
		return
	}
	if teachNet.srv == nil {
		ln, err := net.Listen("tcp", teachNetAddr)
		if err != nil {
			teachNet.err = "вход учителей не запустился: " + err.Error()
			return
		}
		srv := &http.Server{Handler: teachNetHandler(), ReadHeaderTimeout: 20 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
		teachNet.srv = srv
		go srv.Serve(ln)
	}
	teachNet.err = "запускаю…"
	go teachNetLoop(gen, strings.TrimSpace(setting("teachnet_token")), strings.ToLower(strings.TrimSpace(setting("teachnet_host"))))
}

// teachNetLoop держит туннель: скачивает программу, запускает, узнаёт ссылку, при сбое перезапускает.
func teachNetLoop(gen int, token, host string) {
	set := func(f func()) bool {
		teachNet.Lock()
		defer teachNet.Unlock()
		if teachNet.gen != gen {
			return false
		}
		f()
		return true
	}
	wait := 5 * time.Second
	for {
		if _, err := os.Stat(cloudflaredPath()); err != nil {
			if !set(func() {
				teachNet.err = "скачиваю программу туннеля с GitHub (около 60 МБ)…"
			}) {
				return
			}
			if err := fetchCloudflared(); err != nil {
				if !set(func() { teachNet.err = err.Error() }) {
					return
				}
				time.Sleep(wait)
				wait = min(wait*2, 5*time.Minute)
				continue
			}
		}
		cmd := tunnelCommand(token)
		tunnelHide(cmd)
		out, err := cmd.StderrPipe()
		if err == nil {
			cmd.Stdout = cmd.Stderr
			err = cmd.Start()
		}
		if err != nil {
			if !set(func() { teachNet.err = "туннель не запустился: " + err.Error() }) {
				return
			}
			time.Sleep(wait)
			wait = min(wait*2, 5*time.Minute)
			continue
		}
		tunnelAttach(cmd.Process) // туннель закроется вместе с Qoldau
		if !set(func() { teachNet.cmd = cmd }) {
			cmd.Process.Kill()
			return
		}
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			line := sc.Text()
			if u := quickURLRe.FindString(line); u != "" && token == "" {
				set(func() { teachNet.url, teachNet.host, teachNet.err = u, strings.TrimPrefix(u, "https://"), "" })
				wait = 5 * time.Second
			}
			if token != "" && host != "" && strings.Contains(line, "Registered tunnel connection") {
				set(func() { teachNet.url, teachNet.host, teachNet.err = "https://"+host, host, "" })
				wait = 5 * time.Second
			}
		}
		cmd.Wait()
		if !set(func() {
			teachNet.url, teachNet.err = "", "туннель прервался, перезапускаю…"
		}) {
			return
		}
		time.Sleep(wait)
		wait = min(wait*2, 5*time.Minute)
	}
}

// ---------- настройки (администратор) ----------

// GET /api/teachnet — состояние входа учителей; POST — включить или выключить, свой туннель (ключ и адрес).
func hTeachNet(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Это настраивает администратор")
		return
	}
	if r.Method == http.MethodPost {
		var in struct {
			On    bool    `json:"on"`
			Token *string `json:"token"`
			Host  *string `json:"host"`
		}
		if readJSON(r, &in) != nil {
			fail(w, 400, "Неверные данные")
			return
		}
		if in.Host != nil {
			h := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(*in.Host, "https://"), "http://")))
			h = strings.TrimSuffix(h, "/")
			if h != "" && !regexp.MustCompile(`^[a-z0-9.-]{3,200}$`).MatchString(h) {
				fail(w, 400, "Адрес — как в Cloudflare, например teach.example.kz")
				return
			}
			setSetting("teachnet_host", h)
		}
		if in.Token != nil {
			t := strings.TrimSpace(*in.Token)
			if len(t) > 2000 || strings.ContainsAny(t, " \t\r\n\"") {
				fail(w, 400, "Ключ туннеля — одна строка из Cloudflare")
				return
			}
			setSetting("teachnet_token", t)
		}
		setSetting("teachnet_on", map[bool]string{true: "1", false: ""}[in.On])
		teachNetApply()
	}
	allowed := 0
	if list, err := netAccessList(); err == nil {
		for _, a := range list {
			if a.Allowed {
				allowed++
			}
		}
	}
	teachNet.Lock()
	defer teachNet.Unlock()
	writeJSON(w, map[string]any{"on": setting("teachnet_on") == "1", "url": teachNet.url, "err": teachNet.err,
		"host": setting("teachnet_host"), "token_set": setting("teachnet_token") != "", "allowed": allowed})
}

// ---------- кому можно из дома ----------

type netAcc struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Allowed bool   `json:"allowed"` // можно входить из дома
	ByRole  bool   `json:"by_role"` // так было бы по должности (учителя и директор)
}

// netAccessList: все рабочие учётки (без удалённых, выключенных и заявок) и можно ли им из дома.
func netAccessList() ([]netAcc, error) {
	rows, err := db.Query(`SELECT id,name,role,net_access FROM users WHERE deleted=0 AND active=1 AND role<>'pending' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []netAcc{}
	for rows.Next() {
		var a netAcc
		var access string
		if rows.Scan(&a.ID, &a.Name, &a.Role, &access) != nil {
			continue
		}
		a.Allowed, a.ByRole = netAllowed(a.Role, access), netRole(a.Role)
		out = append(out, a)
	}
	return out, rows.Err()
}

// GET /api/teachnet/access — учётки и галочки «Кому можно из дома»; POST {allow: [id…]} — сохранить галочки.
// Только администратору (а если его нет — директору) и только из офиса. Галочка, совпадающая с должностью,
// хранится пустой: новые учителя и сняв особое решение — снова как по должности.
func hTeachNetAccess(w http.ResponseWriter, r *http.Request, u *User) {
	if !passEditor(u) {
		fail(w, 403, "Это настраивает администратор")
		return
	}
	if fromNet(r) {
		fail(w, 403, "Кому можно из дома, меняется только в офисе")
		return
	}
	list, err := netAccessList()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if r.Method == http.MethodPost {
		var in struct {
			Allow []int64 `json:"allow"`
		}
		if readJSON(r, &in) != nil {
			fail(w, 400, "Неверные данные")
			return
		}
		want := map[int64]bool{}
		for _, id := range in.Allow {
			want[id] = true
		}
		var opened, closed []string
		for _, a := range list {
			if want[a.ID] == a.Allowed {
				continue
			}
			v := ""
			if want[a.ID] != a.ByRole {
				v = map[bool]string{true: "yes", false: "no"}[want[a.ID]]
			}
			if _, err := db.Exec(`UPDATE users SET net_access=? WHERE id=?`, v, a.ID); err != nil {
				fail(w, 500, err.Error())
				return
			}
			if want[a.ID] {
				opened = append(opened, a.Name)
			} else {
				closed = append(closed, a.Name)
			}
		}
		var d []string
		if len(opened) > 0 {
			d = append(d, "открыл: "+strings.Join(opened, ", "))
		}
		if len(closed) > 0 {
			d = append(d, "закрыл: "+strings.Join(closed, ", "))
		}
		if len(d) == 0 {
			d = append(d, "без изменений")
		}
		auditDetail(r, strings.Join(d, "; "))
		if list, err = netAccessList(); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, map[string]any{"users": list})
}
