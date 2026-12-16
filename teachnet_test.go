package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTeachNetGate: через вход из интернета входят только учителя; регистрация, установка и чужие
// имена сайта закрыты; сессия другого сотрудника здесь не работает; неверные пароли считаются
// по настоящему адресу посетителя (его сообщает туннель), а не по адресу туннеля.
func TestTeachNetGate(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	dir.ok("POST", "/api/users", map[string]any{"login": "uteach", "name": "Учитель Из Дома", "role": "teacher", "password": "Teach-pass-2026"})
	inet := httptest.NewServer(teachNetHandler())
	defer inet.Close()
	post := func(c *http.Client, path, body string, hdr map[string]string) (int, string) {
		req, _ := http.NewRequest("POST", inet.URL+path, strings.NewReader(body))
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			if k == "Host" {
				req.Host = v
				continue
			}
			req.Header.Set(k, v)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	teacher := newClient(t, inet)
	if st, b := post(teacher.h, "/api/login", `{"login":"udocs","password":"passdocs"}`, nil); st != 403 || !strings.Contains(b, "только учителя") {
		t.Errorf("не учитель вошёл из интернета: %d %s", st, b)
	}
	if st, _ := post(teacher.h, "/api/login", `{"login":"uteach","password":"Teach-pass-2026"}`, nil); st != 200 {
		t.Fatalf("учитель не вошёл из интернета: %d", st)
	}
	if st, _, _ := teacher.do("GET", "/api/meta", nil); st != 200 {
		t.Errorf("учитель из интернета не открыл программу: %d", st)
	}
	if st, _, _ := teacher.do("GET", "/api/teaching", nil); st != 200 {
		t.Errorf("учитель из интернета не открыл «Обучение»: %d", st)
	}
	for _, p := range []string{"/api/register", "/api/setup"} {
		if st, _ := post(http.DefaultClient, p, `{"login":"x","name":"Чужой","password":"Pass-word-2026"}`, nil); st != 404 {
			t.Errorf("из интернета открыт %s: %d", p, st)
		}
	}
	for _, p := range []string{"/install", "/qoldau.exe", "/qoldau.exe.sig", "/crm/"} {
		if st, _, _ := newClient(t, inet).get(p, nil); st != 404 {
			t.Errorf("из интернета открыт %s: %d", p, st)
		}
	}
	if st, _ := post(http.DefaultClient, "/api/login", `{"login":"uteach","password":"x"}`, map[string]string{"Host": "evil.example.com"}); st != http.StatusMisdirectedRequest {
		t.Errorf("вход ответил по чужому имени сайта: %d", st)
	}
	// сессия сотрудника отдела (тот же компьютер, куки общие) через вход из интернета не работает
	if st, _, _ := (&client{t, inet, emp["docs"].h}).do("GET", "/api/students", nil); st != 403 {
		t.Errorf("сессия сотрудника отдела сработала из интернета: %d", st)
	}
	// неверные пароли: закрывается вход только с адреса, с которого подбирали
	a, b := map[string]string{"Cf-Connecting-Ip": "203.0.113.5"}, map[string]string{"Cf-Connecting-Ip": "203.0.113.9"}
	for i := 0; i < 6; i++ {
		post(http.DefaultClient, "/api/login", `{"login":"uteach","password":"neverno-2026"}`, a)
	}
	if st, body := post(http.DefaultClient, "/api/login", `{"login":"uteach","password":"Teach-pass-2026"}`, a); st == 200 || !strings.Contains(body, "Слишком много") {
		t.Errorf("подбор с одного адреса не закрыл вход с него: %d %s", st, body)
	}
	if st, body := post(http.DefaultClient, "/api/login", `{"login":"uteach","password":"Teach-pass-2026"}`, b); st != 200 {
		t.Errorf("учитель с другого адреса не вошёл после чужого подбора: %d %s", st, body)
	}
}

// TestNetDirector: из дома входит и директор — видит всё, кроме файлов документов, договоров и выгрузок
// в Excel (они только в офисе). Администратор и сотрудники отделов из дома не входят. Подбор пароля
// директора из интернета закрывает только вход из интернета: в офисе директор входит как обычно.
func TestNetDirector(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Дома", "role": "admin", "password": "Adm-test-2026x"})
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Дома"})["id"])
	inet := httptest.NewServer(teachNetHandler())
	defer inet.Close()
	login := func(ip, login, pass string) (*client, int, string) {
		t.Helper()
		c := newClient(t, inet)
		req, _ := http.NewRequest("POST", inet.URL+"/api/login", strings.NewReader(fmt.Sprintf(`{"login":%q,"password":%q}`, login, pass)))
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", "application/json")
		if ip != "" {
			req.Header.Set("Cf-Connecting-Ip", ip)
		}
		res, err := c.h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return c, res.StatusCode, string(b)
	}
	for _, l := range [][2]string{{"adm", "Adm-test-2026x"}, {"udocs", "passdocs"}} {
		if _, st, b := login("", l[0], l[1]); st != 403 || !strings.Contains(b, "учителя и директор") {
			t.Errorf("%s вошёл из интернета: %d %s", l[0], st, b)
		}
	}
	home, st, b := login("", "Director", "Dir-test-2026x") // логин любыми буквами, как в офисе
	if st != 200 {
		t.Fatalf("директор не вошёл из дома: %d %s", st, b)
	}
	for _, p := range []string{"/api/meta", "/api/students", fmt.Sprintf("/api/students/%d", sid), "/api/deals", "/api/teaching"} {
		if st, _, _ := home.do("GET", p, nil); st != 200 {
			t.Errorf("директор из дома не открыл %s: %d", p, st)
		}
	}
	for _, p := range []string{"/api/docs/1", fmt.Sprintf("/api/students/%d/docs.zip", sid), "/api/contracts/1/docx", "/api/finance/excel", "/api/teaching/export"} {
		if st, _, _ := home.do("GET", p, nil); st != 403 {
			t.Errorf("из дома открылось %s: %d", p, st)
		}
	}
	// подбор пароля директора из интернета с разных адресов: вход из интернета закрывается, в офисе — нет
	for i := 0; i < 25; i++ {
		login(fmt.Sprintf("203.0.113.%d", i+1), "director", "neverno-2026")
	}
	if _, st, b := login("198.51.100.7", "director", "Dir-test-2026x"); st == 200 || !strings.Contains(b, "Слишком много") {
		t.Errorf("подбор из интернета не закрыл вход из интернета: %d %s", st, b)
	}
	office := newClient(t, dir.srv)
	if st, m, _ := office.do("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"}); st != 200 {
		t.Errorf("подбор из интернета закрыл директору вход в офисе: %d %v", st, m)
	}
}

// TestTunnelHelper — не проверка, а «программа туннеля» для TestTeachNetTunnel.
func TestTunnelHelper(t *testing.T) {
	if os.Getenv("QOLDAU_TUNNEL_HELPER") != "1" {
		t.Skip("запускается из TestTeachNetTunnel")
	}
	fmt.Fprintln(os.Stderr, "2026-12-16T11:00:00Z INF |  https://test-tunnel-abc.trycloudflare.com  |")
	time.Sleep(time.Minute)
}

// TestTeachNetTunnel: включили вход — Qoldau запускает туннель и узнаёт ссылку; вход отвечает только по ней;
// выключили — туннель и вход закрыты.
func TestTeachNetTunnel(t *testing.T) {
	setupServer(t)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	oldAddr, oldCmd := teachNetAddr, tunnelCommand
	teachNetAddr = ln.Addr().String()
	ln.Close()
	tunnelCommand = func(string) *exec.Cmd {
		c := exec.Command(os.Args[0], "-test.run=^TestTunnelHelper$")
		c.Env = append(os.Environ(), "QOLDAU_TUNNEL_HELPER=1")
		return c
	}
	t.Cleanup(func() {
		setSetting("teachnet_on", "")
		teachNetApply()
		teachNetAddr, tunnelCommand = oldAddr, oldCmd
	})
	os.MkdirAll(filepath.Dir(cloudflaredPath()), 0o755)
	os.WriteFile(cloudflaredPath(), []byte("программа туннеля"), 0o644) // уже «скачана»
	setSetting("teachnet_on", "1")
	teachNetApply()
	var url string
	for i := 0; i < 200 && url == ""; i++ {
		time.Sleep(50 * time.Millisecond)
		teachNet.Lock()
		url = teachNet.url
		teachNet.Unlock()
	}
	if url != "https://test-tunnel-abc.trycloudflare.com" {
		t.Fatalf("ссылка туннеля не появилась: %q", url)
	}
	if !teachNetHostOK("test-tunnel-abc.trycloudflare.com") || teachNetHostOK("other.trycloudflare.com") {
		t.Error("вход отвечает не только по своей ссылке")
	}
	res, err := http.Get("http://" + teachNetAddr + "/api/state")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("вход учителей не отвечает: %v", err)
	}
	res.Body.Close()
	setSetting("teachnet_on", "")
	teachNetApply()
	teachNet.Lock()
	url, srv := teachNet.url, teachNet.srv
	teachNet.Unlock()
	if url != "" || srv != nil {
		t.Errorf("выключили, а вход работает: %q %v", url, srv != nil)
	}
}

// TestFetchCloudflared: программа туннеля ставится, только если совпала с отпечатком SHA-256 с GitHub.
func TestFetchCloudflared(t *testing.T) {
	setupServer(t)
	good, digest := []byte("настоящая программа туннеля"), ""
	sum := sha256.Sum256(good)
	digest = "sha256:" + hex.EncodeToString(sum[:])
	body := good
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			fmt.Fprintf(w, `{"assets":[{"name":%q,"browser_download_url":%q,"digest":%q}]}`, cloudflaredAsset, "http://"+r.Host+"/file", digest)
		case "/file":
			w.Write(body)
		}
	}))
	defer srv.Close()
	old := cloudflaredAPI
	cloudflaredAPI = srv.URL + "/api"
	defer func() { cloudflaredAPI = old }()
	if err := fetchCloudflared(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(cloudflaredPath()); !bytes.Equal(b, good) {
		t.Fatal("программа туннеля не на месте")
	}
	os.Remove(cloudflaredPath())
	body = []byte("подменённая программа")
	if err := fetchCloudflared(); err == nil || !strings.Contains(err.Error(), "отпечат") {
		t.Errorf("подменённая программа прошла проверку: %v", err)
	}
	if _, err := os.Stat(cloudflaredPath()); err == nil {
		t.Error("подменённая программа поставлена")
	}
}
