package main

// Установка программы на компьютер сотрудника одной строкой, без браузера и флешки.
// На компьютере сотрудника: Win+R → powershell irm 192.168.0.96:8080/install|iex → Enter.
//
// Браузеры и SmartScreen останавливают программы без платной цифровой подписи («скачивается редко»,
// «не удалось проверить»), и пройти эти окна директору сложно. Файл, который скачала сама Windows
// PowerShell с сервера в офисе, запускается без этих вопросов. Сервер отдаёт свою же программу:
// тот же файл работает и сервером, и приложением сотрудника (install_windows.go). Только из сети офиса.

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var hostPortRe = regexp.MustCompile(`^[A-Za-z0-9.\-]+(:[0-9]{1,5})?$`)

// installLine: что набрать на компьютере сотрудника (показывается директору в «Настройках»).
func installLine(host string) string { return "powershell irm " + host + "/install|iex" }

// hInstallScript отдаёт короткий сценарий PowerShell: скачать программу с этого сервера и запустить.
func hInstallScript(w http.ResponseWriter, r *http.Request) {
	host := r.Host // как компьютер сотрудника обратился к серверу, например 192.168.0.96:8080
	if !hostPortRe.MatchString(host) {
		http.Error(w, "bad host", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// «connect адрес»: программа сразу знает свой сервер, ничего не ищет в сети и уберёт
	// лишний сервер, если его здесь по ошибке поставили (connect_windows.go).
	fmt.Fprintf(w, `$ErrorActionPreference = 'Stop'
try {
  $f = Join-Path $env:TEMP 'Qoldau-setup.exe'
  Write-Host 'Qoldau: downloading from %[1]s ...'
  (New-Object Net.WebClient).DownloadFile('http://%[1]s/qoldau.exe', $f)
  Start-Process -FilePath $f -ArgumentList 'connect http://%[1]s'
} catch {
  (New-Object -ComObject WScript.Shell).Popup("Qoldau: could not download the program from %[1]s.`+"`n`n"+`$($_.Exception.Message)", 0, 'Qoldau', 16) | Out-Null
}
`, host)
}

// connectURL проверяет адрес сервера из «connect» и приводит его к виду http://хост:порт.
func connectURL(s string) (string, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	h, ok := strings.CutPrefix(s, "http://")
	if !ok || !hostPortRe.MatchString(h) {
		return "", false
	}
	return "http://" + h, true
}

// hAppExe отдаёт программу Qoldau (тот же файл, что работает на сервере).
func hAppExe(w http.ResponseWriter, r *http.Request) {
	self, err := os.Executable()
	if runtime.GOOS != "windows" || err != nil {
		http.Error(w, "Программа для Windows есть только на сервере под Windows", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="Qoldau-`+Version+`.exe"`)
	w.Header().Set("Cache-Control", "no-store")
	dl := &dlCounter{ResponseWriter: w}
	if st, err := os.Stat(self); err == nil {
		dl.total = st.Size()
	}
	if ip := clientIP(r); ip != nil {
		dl.ip = ip.String()
	}
	http.ServeFile(dl, r, self)
}

// dlCounter считает, сколько программы уже отдано компьютеру: проценты обновления в «Обновлениях»
// (clientinfo.go noteDownload). Не чаще раза в 0,3 секунды и в самом конце.
type dlCounter struct {
	http.ResponseWriter
	ip       string
	n, total int64
	last     time.Time
}

func (d *dlCounter) Write(p []byte) (int, error) {
	n, err := d.ResponseWriter.Write(p)
	d.n += int64(n)
	if d.n >= d.total || time.Since(d.last) > 300*time.Millisecond {
		d.last = time.Now()
		noteDownload(d.ip, d.n, d.total)
	}
	return n, err
}

// hAppSig отдаёт подпись программы, которую отдаёт /qoldau.exe. Подпись остаётся после обновления
// из «Настроек» (updater.go); отдаём её, только если она подходит к этой программе.
func hAppSig(w http.ResponseWriter, r *http.Request) {
	self, err := os.Executable()
	sig := filepath.Join(updateDir(), "qoldau.new.exe.sig")
	if err != nil || verifySignature(self, sig) != nil {
		http.Error(w, "Подписи нет: программу на сервере ставили не обновлением", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, sig)
}
