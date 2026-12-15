package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Сервер отдаёт сценарий установки со своим адресом и саму программу; чужой Host в сценарий не попадает.
func TestInstallFromServer(t *testing.T) {
	srv := setupServer(t)
	res, err := http.Get(srv.URL + "/install")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	if res.StatusCode != 200 || !strings.Contains(string(b), "DownloadFile('http://"+host+"/qoldau.exe'") || !strings.Contains(string(b), "-ArgumentList 'connect http://"+host+"'") {
		t.Fatalf("сценарий: %d %s", res.StatusCode, b)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/install", nil)
	req.Host = "evil.com');Remove-Item C:\\ -Recurse;('"
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 400 && res.StatusCode != 421 {
		t.Fatalf("странный адрес должен отклоняться: %v %v", res.StatusCode, err)
	}
	if got := installLine("192.168.0.96:8080"); got != "powershell irm 192.168.0.96:8080/install|iex" {
		t.Fatal(got)
	}

	res, err = http.Get(srv.URL + "/qoldau.exe")
	if err != nil {
		t.Fatal(err)
	}
	n, _ := io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if runtime.GOOS != "windows" {
		if res.StatusCode != 404 {
			t.Fatal("не под Windows программы для Windows нет")
		}
		return
	}
	// подписи нет: программу в тесте ставили не обновлением, и чужую подпись сервер не отдаёт
	os.MkdirAll(updateDir(), 0o755)
	os.WriteFile(filepath.Join(updateDir(), "qoldau.new.exe.sig"), []byte("bm90IGEgc2ln"), 0o644)
	if res, err := http.Get(srv.URL + "/qoldau.exe.sig"); err != nil || res.StatusCode != 404 {
		t.Fatalf("чужая подпись: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	self, _ := os.Executable()
	fi, _ := os.Stat(self)
	if res.StatusCode != 200 || n != fi.Size() || !strings.Contains(res.Header.Get("Content-Disposition"), "Qoldau-") {
		t.Fatalf("программа: %d, %d байт из %d", res.StatusCode, n, fi.Size())
	}
}

func TestConnectURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://192.168.0.96:8080":   "http://192.168.0.96:8080",
		" http://192.168.0.96:8080/": "http://192.168.0.96:8080",
		"http://server.local":        "http://server.local",
	} {
		if got, ok := connectURL(in); !ok || got != want {
			t.Errorf("%q → %q %v, ждали %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "192.168.0.96:8080", "https://x.kz", "http://a b", "http://x/../y", "http://x';calc;'", "file:///C:/x"} {
		if got, ok := connectURL(in); ok {
			t.Errorf("%q должен отклоняться, а получилось %q", in, got)
		}
	}
}
