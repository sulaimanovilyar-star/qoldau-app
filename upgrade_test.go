package main

import (
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Проверка обновления базы прошлой версии. Запускается только по просьбе, на копии:
//
//	QOLDAU_UPGRADE_FROM=<папка со старой базой, внутри data\qoldau.db> go test -run TestUpgradeFromOld .
//
// Папка не меняется: тест копирует её во временную и открывает копию новой версией.
// Ожидает тестовые данные, которые создаёт генератор базы 1.8.0 (логины udocs, uapply…).
func TestUpgradeFromOld(t *testing.T) {
	src := os.Getenv("QOLDAU_UPGRADE_FROM")
	if src == "" {
		t.Skip("QOLDAU_UPGRADE_FROM не задан")
	}
	setClock(t, "2026-12-14 10:05:00") // понедельник после обновления
	dst := t.TempDir()
	copyTree(t, filepath.Join(src, "data"), filepath.Join(dst, "data"))
	baseDir = dst
	dataDir = filepath.Join(dst, "data")
	filesDir = filepath.Join(dataDir, "files")
	mustInit()
	srv := httptest.NewServer(securityHeaders(lanOnly(routes())))
	t.Cleanup(func() { srv.Close(); db.Close() })

	var ok string
	db.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
	eq(t, "база целая", ok, "ok")
	eq(t, "выплаты ведутся с месяца обновления", setting("pay_track_from"), "2026-12")
	if !strings.Contains(setting("holidays"), "2027-01-01") {
		t.Errorf("праздники вписаны при обновлении: %q", setting("holidays"))
	}
	if fileKey == nil {
		t.Fatal("старый ключ шифрования не подхватился: " + keyErr)
	}

	dir := newClient(t, srv)
	dir.ok("POST", "/api/login", map[string]string{"login": "director", "password": "Dir-test-2026x"})
	docs := newClient(t, srv)
	docs.ok("POST", "/api/login", map[string]string{"login": "udocs", "password": "passdocs"})
	ids := map[string]int64{}
	for _, x := range dir.list("/api/users") {
		u := x.(map[string]any)
		ids[fmt.Sprint(u["login"])] = num(u["id"])
	}

	// вход с утра = приход; старые сотрудники работают как раньше
	if wd := workdayOf(t, ids["udocs"], "2026-12-14"); wd.Came == "" {
		t.Error("вход после обновления не отметил приход")
	}
	// старые лайки стали реакциями ❤️
	feed := docs.ok("GET", "/api/feed", nil)
	found := false
	for _, p := range rowsOf(feed) {
		if p["body"] == "Старая запись ленты" {
			found = true
			if r := fmt.Sprint(p["reactions"]); !strings.Contains(r, "❤") || !strings.Contains(r, "2") {
				t.Errorf("старые лайки → реакции ❤️ ×2: %v", p["reactions"])
			}
		}
	}
	if !found {
		t.Error("старая запись ленты пропала")
	}
	// старый расход без чека виден и правится
	var exp int64
	for _, r := range rowsOf(dir.ok("GET", "/api/expenses?month=2026-11", nil)) {
		if r["note"] == "старый расход без чека" {
			exp = num(r["id"])
		}
	}
	if exp == 0 {
		t.Fatal("старый расход пропал")
	}
	dir.ok("PATCH", fmt.Sprintf("/api/expenses/%d", exp), map[string]any{"amount": 260000})
	// прошлый месяц — по старым правилам, выплату в него не отметить
	dir.no("POST", "/api/payroll/pay", map[string]any{"user_id": ids["udocs"], "month": "2026-11", "amount": 1000})
	nov := dir.ok("GET", "/api/payroll?month=2026-11", nil)
	for _, r := range rowsOf(nov) {
		if num(r["user_id"]) == ids["udocs"] && (num(r["carry"]) != 0 || num(r["left"]) != 0) {
			t.Errorf("ноябрь закрыт по-старому, долга нет: %v", r)
		}
	}
	// декабрь — по новым правилам
	dir.ok("POST", "/api/payroll/pay", map[string]any{"user_id": ids["udocs"], "month": "2026-12", "amount": 1000, "paid_on": "2026-12-14"})
	my := docs.ok("GET", "/api/me/pay?month=2026-12", nil)["pay"].(map[string]any)
	eq(t, "сотрудник видит выплату", num(my["paid"]), int64(1000))
	// остальное на месте
	for path, want := range map[string]string{
		"/api/students": "Студент Обновления",
		"/api/tasks":    "Старая задача",
		fmt.Sprintf("/api/chats/dm/%d", ids["director"]): "Старое сообщение",
		"/api/advance/me": "30",
	} {
		if _, body, _ := docs.get(path, nil); !strings.Contains(string(body), want) {
			t.Errorf("%s: нет %q", path, want)
		}
	}
	// вкладки и вход под сотрудником работают на старой базе
	docs.ok("POST", "/api/me/prefs/webtabs", map[string]any{"tabs": []any{}})
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", ids["udocs"]), nil)
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
