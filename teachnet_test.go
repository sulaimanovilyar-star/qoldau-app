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

// TestTeachNetGate: через вход из интернета по умолчанию входят учителя (и директор), сотрудник отдела —
// нет; регистрация, установка и чужие имена сайта закрыты; сессия сотрудника, которому из дома нельзя,
// здесь не работает; неверные пароли считаются по настоящему адресу посетителя (его сообщает туннель).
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
	if st, b := post(teacher.h, "/api/login", `{"login":"udocs","password":"passdocs"}`, nil); st != 403 || !strings.Contains(b, "закрыт") {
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
	// сессия сотрудника отдела (тот же компьютер, куки общие) через вход из интернета не работает:
	// программа показывает экран входа с причиной, а «состояние» — как будто не входил
	docsNet := &client{t, inet, emp["docs"].h}
	if st, m, _ := docsNet.do("GET", "/api/students", nil); st != 401 || !strings.Contains(fmt.Sprint(m["error"]), "закрыт") {
		t.Errorf("сессия сотрудника отдела сработала из интернета: %d %v", st, m)
	}
	if _, m, _ := docsNet.do("GET", "/api/state", nil); m["user"] != nil {
		t.Errorf("из интернета «состояние» показало вход сотрудника отдела: %v", m["user"])
	}
	// убирается только вход, метка компьютера остаётся: повторное «состояние» не выдаёт новую
	if mk := pcMarkOf(docsNet); !pcMarkRe.MatchString(mk) {
		t.Errorf("из интернета компьютер не получил метку: %q", mk)
	} else if docsNet.do("GET", "/api/state", nil); pcMarkOf(docsNet) != mk {
		t.Error("из интернета метка компьютера сменилась при повторном «состоянии»")
	}
	if st, _, _ := emp["docs"].do("GET", "/api/students", nil); st != 200 {
		t.Errorf("в офисе сотрудник отдела должен работать как раньше: %d", st)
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
// в Excel (они только в офисе). Администратор и сотрудники отделов, пока им не поставили галочку
// «Кому можно из дома», не входят. Подбор пароля директора из интернета закрывает только вход
// из интернета: в офисе директор входит как обычно.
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
		if _, st, b := login("", l[0], l[1]); st != 403 || !strings.Contains(b, "закрыт") {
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
	for _, p := range []string{"/api/docs/1", fmt.Sprintf("/api/students/%d/docs.zip", sid), fmt.Sprintf("/api/students/%d/photo", sid), "/api/contracts/1/docx", "/api/finance/excel", "/api/teaching/export"} {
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

// TestNetAccess: «Кому можно из дома». Администратор в офисе отмечает учётки: вход из дома открывается
// и закрывается, закрытого выкидывает при следующем действии, новые учителя получают вход сами, всё
// пишется в журнал. Из дома нельзя менять список, открыть ключ шифрования и пароли сотрудников,
// увидеть адрес сервера в сети офиса.
func TestNetAccess(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Проверка", "role": "admin", "password": "Adm-test-2026x"})
	adm := newClient(t, dir.srv)
	adm.ok("POST", "/api/login", map[string]string{"login": "adm", "password": "Adm-test-2026x"})
	adm.ok("POST", "/api/users", map[string]any{"login": "uteach", "name": "Учитель Один", "role": "teacher", "password": "Teach-pass-2026"})
	inet := httptest.NewServer(teachNetHandler())
	defer inet.Close()
	home := func(login, pass string) (*client, int, string) {
		t.Helper()
		c := newClient(t, inet)
		req, _ := http.NewRequest("POST", inet.URL+"/api/login", strings.NewReader(fmt.Sprintf(`{"login":%q,"password":%q}`, login, pass)))
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", "application/json")
		res, err := c.h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return c, res.StatusCode, string(b)
	}
	type acc struct {
		id   int64
		role string
		ok   bool
	}
	list := func() map[string]acc {
		t.Helper()
		out := map[string]acc{}
		for _, x := range adm.ok("GET", "/api/teachnet/access", nil)["users"].([]any) {
			m := x.(map[string]any)
			out[m["name"].(string)] = acc{int64(m["id"].(float64)), m["role"].(string), m["allowed"].(bool)}
		}
		return out
	}
	l := list()
	dirName := ""
	for n, a := range l {
		if a.role == "director" {
			dirName = n
		}
	}
	if dirName == "" || !l[dirName].ok || !l["Учитель Один"].ok || l["Админ Проверка"].ok || l["Сотрудник docs"].ok {
		t.Fatalf("по умолчанию из дома — учителя и директор: %v", l)
	}
	// менять список — только администратору: директору при администраторе и сотрудникам нельзя
	if m := dir.no("GET", "/api/teachnet/access", nil); !strings.Contains(m, "администратор") {
		t.Errorf("директор при администраторе открыл «Кому можно из дома»: %q", m)
	}
	emp["docs"].no("POST", "/api/teachnet/access", map[string]any{"allow": []int64{l["Сотрудник docs"].id}})

	teacher, st, b := home("uteach", "Teach-pass-2026")
	if st != 200 {
		t.Fatalf("учитель не вошёл из дома: %d %s", st, b)
	}
	for _, x := range [][2]string{{"adm", "Adm-test-2026x"}, {"udocs", "passdocs"}} {
		if _, st, b := home(x[0], x[1]); st != 403 || !strings.Contains(b, "закрыт") {
			t.Errorf("%s без галочки вошёл из дома: %d %s", x[0], st, b)
		}
	}

	// администратор открывает вход себе и сотруднику отдела, закрывает учителю
	adm.ok("POST", "/api/teachnet/access", map[string]any{"allow": []int64{l[dirName].id, l["Админ Проверка"].id, l["Сотрудник docs"].id}})
	l = list()
	if l["Учитель Один"].ok || !l["Админ Проверка"].ok || !l["Сотрудник docs"].ok || !l[dirName].ok {
		t.Fatalf("галочки не сохранились: %v", l)
	}
	var detail string
	db.QueryRow(`SELECT detail FROM audit WHERE action='Изменил, кому можно входить из дома' ORDER BY id DESC LIMIT 1`).Scan(&detail)
	if !strings.Contains(detail, "открыл: ") || !strings.Contains(detail, "Сотрудник docs") || !strings.Contains(detail, "закрыл: Учитель Один") {
		t.Errorf("в журнале не видно, кому открыли и кому закрыли: %q", detail)
	}
	// учителя выкидывает при следующем действии, войти из дома он больше не может
	if st, m, _ := teacher.do("GET", "/api/meta", nil); st != 401 || !strings.Contains(fmt.Sprint(m["error"]), "закрыт") {
		t.Errorf("закрытого учителя не выкинуло: %d %v", st, m)
	}
	if _, m, _ := teacher.do("GET", "/api/state", nil); m["user"] != nil {
		t.Errorf("закрытому учителю «состояние» показывает вход: %v", m["user"])
	}
	if _, st, _ := home("uteach", "Teach-pass-2026"); st != 403 {
		t.Errorf("закрытый учитель вошёл из дома: %d", st)
	}
	if _, st, b := home("udocs", "passdocs"); st != 200 {
		t.Errorf("сотрудник отдела с галочкой не вошёл из дома: %d %s", st, b)
	}
	admHome, st, b := home("adm", "Adm-test-2026x")
	if st != 200 {
		t.Fatalf("администратор с галочкой не вошёл из дома: %d %s", st, b)
	}
	if st, _, _ := admHome.do("GET", "/api/meta", nil); st != 200 {
		t.Errorf("администратор из дома не открыл программу: %d", st)
	}
	// из дома: ни списка, ни ключа шифрования, ни паролей сотрудников, ни адреса сервера
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/teachnet/access", nil},
		{"POST", "/api/teachnet/access", map[string]any{"allow": []int64{}}},
		{"GET", "/api/teachnet", nil},
		{"POST", "/api/teachnet", map[string]any{"on": false}},
		{"POST", "/api/security/key", map[string]string{"password": "Adm-test-2026x"}},
		{"POST", fmt.Sprintf("/api/users/%d/password-view", l["Сотрудник docs"].id), map[string]string{"password": "Adm-test-2026x"}},
	} {
		if st, _, _ := admHome.do(c.method, c.path, c.body); st != 403 {
			t.Errorf("из дома открылось %s %s: %d", c.method, c.path, st)
		}
	}
	if _, ok := admHome.ok("GET", "/api/settings", nil)["addresses"]; ok {
		t.Error("из дома виден адрес сервера в сети офиса")
	}
	if _, ok := adm.ok("GET", "/api/settings", nil)["addresses"]; !ok {
		t.Error("в офисе администратор должен видеть адрес сервера и строку установки")
	}
	if !list()["Админ Проверка"].ok {
		t.Error("попытка из дома не должна менять список")
	}

	// новый учитель получает вход сам; снятая у отдела галочка возвращает «как по должности»
	adm.ok("POST", "/api/users", map[string]any{"login": "uteach2", "name": "Учитель Два", "role": "teacher", "password": "Teach-pass-2027"})
	l = list()
	if !l["Учитель Два"].ok {
		t.Error("новый учитель должен получать вход из дома сам")
	}
	if _, st, b := home("uteach2", "Teach-pass-2027"); st != 200 {
		t.Errorf("новый учитель не вошёл из дома: %d %s", st, b)
	}
	adm.ok("POST", "/api/teachnet/access", map[string]any{"allow": []int64{l[dirName].id, l["Админ Проверка"].id, l["Учитель Два"].id}})
	for login, want := range map[string]string{"udocs": "", "uteach": "no", "uteach2": "", "adm": "yes"} {
		var got string
		db.QueryRow(`SELECT net_access FROM users WHERE login=?`, login).Scan(&got)
		if got != want {
			t.Errorf("%s: net_access=%q, ждали %q", login, got, want)
		}
	}
	if n := adm.ok("GET", "/api/teachnet", nil)["allowed"]; n != float64(3) {
		t.Errorf("«Кому можно из дома (N)»: %v, ждали 3", n)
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
