package main

// Вход из дома: учителя и директор. Открывают ссылку в браузере (компьютер или телефон) и входят в Qoldau
// через интернет. Устроено так:
//   - отдельный вход слушает только этот компьютер (127.0.0.1:8095), наружу его выводит бесплатный туннель
//     Cloudflare: программу cloudflared Qoldau скачивает с GitHub по кнопке администратора и сверяет
//     с отпечатком, который публикует GitHub; адрес сервера в сети офиса снаружи не виден;
//   - через этот вход пускают только учителей и директора: администратор и остальные сотрудники входят
//     только из офиса. Учитель видит то же, что в офисе: своих учеников, задачи, сообщения, зарплату.
//     Директор видит всё, кроме файлов документов (паспорта и прочее), договоров и выгрузок в Excel:
//     они открываются только в офисе (netBlocked);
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
		case strings.HasPrefix(p, "/api/") && p != "/api/state" && p != "/api/logout":
			if u := sessionUser(r); u != nil && (!netRole(u.Role) || u.AsBy != 0) {
				fail(w, 403, "Из интернета открыт только вход учителей и директора")
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// netRole: кто входит из дома. Администратор и остальные сотрудники — только из офиса.
func netRole(role string) bool { return role == "teacher" || role == "director" }

// netBlocked: что из дома не открывается никому: файлы документов студентов (паспорта и прочее), все
// документы студента одним архивом, договоры, выгрузки в Excel. Это остаётся в офисе.
func netBlocked(p string) bool {
	return strings.HasPrefix(p, "/api/docs/") || strings.HasSuffix(p, "/docs.zip") ||
		(strings.HasPrefix(p, "/api/contracts/") && strings.HasSuffix(p, "/docx")) ||
		p == "/api/finance/excel" || p == "/api/teaching/export"
}

// netReqKey: запрос пришёл через вход из дома (fromNet).
type netReqKey struct{}

func fromNet(r *http.Request) bool {
	v, _ := r.Context().Value(netReqKey{}).(bool)
	return v
}

// teachNetLoginOK: из интернета входят только учителя и директор (остальные — из офиса).
func teachNetLoginOK(w http.ResponseWriter, r *http.Request) bool {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Login string `json:"login"`
	}
	json.Unmarshal(body, &in)
	var role string
	db.QueryRow(`SELECT role FROM users WHERE login=? AND deleted=0`, strings.ToLower(strings.TrimSpace(in.Login))).Scan(&role)
	if !netRole(role) {
		fail(w, 403, "Из интернета входят только учителя и директор. Остальные сотрудники — из офиса.")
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
	teachNet.Lock()
	defer teachNet.Unlock()
	writeJSON(w, map[string]any{"on": setting("teachnet_on") == "1", "url": teachNet.url, "err": teachNet.err,
		"host": setting("teachnet_host"), "token_set": setting("teachnet_token") != ""})
}
