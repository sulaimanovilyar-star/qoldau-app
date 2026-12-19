package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func callPost(t *testing.T, c *client, q string, body []byte) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", c.srv.URL+"/api/my/calls?"+q, bytes.NewReader(body))
	req.Header.Set("X-Qoldau", "1")
	res, err := c.h.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	m := map[string]any{}
	json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func callGet(t *testing.T, c *client, id int64, hdr map[string]string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/calls/%d/audio", c.srv.URL, id), nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.h.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestSaleCalls(t *testing.T) {
	clock := setClock(t, "2026-12-14 10:00:00")
	dir, emp := setupTeam(t)
	c, ids, depts := slTeam(t, dir)
	s1, s2, ropA, ropB := c["sela1"], c["sela2"], c["ropa"], c["ropb"]
	lead := slAdd(t, ropA, "Дамир Оразов", "+77000001241", 0)
	ropA.ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": lead, "from": 0}}, "seller": ids["sela1"]})
	mp3 := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), bytes.Repeat([]byte("разговор продажника с клиентом "), 5000)...)
	at := parseTS("2026-12-14 12:41:00")
	clock("2026-12-14 12:50:00")
	q := func(uid string) string {
		return fmt.Sprintf("uid=%s&at=%d&sec=372&mic=40&far=35&phone=87000001241", uid, at.UnixMilli())
	}
	code, m := callPost(t, s1, q("aaaaaaaaaaaaaaaa"), mp3)
	if code != 200 {
		t.Fatalf("запись не принята: %d %v", code, m)
	}
	id := num(m["id"])
	// та же запись ещё раз (ответ потерялся) — второй копии нет; чужой номер записи не занять
	if code, m := callPost(t, s1, q("aaaaaaaaaaaaaaaa"), mp3); code != 200 || num(m["id"]) != id {
		t.Fatalf("повтор: %d %v", code, m)
	}
	for _, x := range []struct {
		c    *client
		q    string
		body []byte
	}{{s2, q("aaaaaaaaaaaaaaaa"), mp3}, {s1, q("bbbbbbbbbbbbbbbb"), []byte("<html>не звук")}, {s1, q("../../x"), mp3}, {emp["docs"], q("cccccccccccccccc"), mp3}, {dir, q("cccccccccccccccc"), mp3},
		{s1, "uid=dddddddddddddddd&at=0&sec=1", mp3}} {
		if code, m := callPost(t, x.c, x.q, x.body); code == 200 {
			t.Fatalf("приняли лишнее (%s): %v", x.q, m)
		}
	}
	// на диске — только зашифрованное, в папке записей, не среди документов
	var file string
	db.QueryRow(`SELECT file FROM sale_calls WHERE id=?`, id).Scan(&file)
	raw, err := os.ReadFile(file)
	if err != nil || bytes.Contains(raw, []byte("разговор")) || !isEncrypted(file) || !strings.HasPrefix(file, filepath.Join(dataDir, "calls")) {
		t.Fatalf("файл записи: %s %v", file, err)
	}
	eq(t, "лишних файлов не осталось", len(mustGlob(t, filepath.Join(dataDir, "calls", "*", "*"))), 1)

	// слушают: сам продажник, его руководитель, директор. Остальные — нет, даже после передачи лида
	ropA.ok("POST", "/api/leads/give", map[string]any{"items": []any{map[string]any{"id": lead, "from": ids["sela1"]}}, "seller": ids["sela2"]})
	for n, x := range map[string]*client{"продажник": s1, "руководитель": ropA, "директор": dir} {
		if code, b := callGet(t, x, id, nil); code != 200 || !bytes.Equal(b, mp3) {
			t.Fatalf("%s не слышит: %d, %d байт", n, code, len(b))
		}
	}
	for n, x := range map[string]*client{"другой продажник, которому передали лид": s2, "чужой руководитель": ropB, "чужой продажник": c["selb1"], "сбор документов": emp["docs"]} {
		if code, _ := callGet(t, x, id, nil); code != 404 {
			t.Fatalf("%s слышит чужой разговор: %d", n, code)
		}
	}
	if code, b := callGet(t, s1, id, map[string]string{"Range": "bytes=3-9"}); code != 206 || len(b) != 7 {
		t.Fatalf("перемотка: %d %d", code, len(b))
	}
	if code, _ := callGet(t, dir, id, map[string]string{"Sec-Fetch-Dest": "document"}); code != 403 {
		t.Fatalf("открылась ссылкой: %d", code)
	}
	var heard int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Слушал разговор'`).Scan(&heard)
	eq(t, "в журнале руководитель и директор, сам продажник — нет", heard, 2)

	// «Слушать» в чате: номер сообщения запоминается один раз, телефон чата точнее
	if x := s1.list("/api/my/calls")[0].(map[string]any); x["sure"] != false {
		t.Fatalf("телефон без подтверждения: %v", x)
	}
	mine := func() map[string]any {
		l := s1.list("/api/my/calls")
		if len(l) != 1 {
			t.Fatalf("свои записи: %v", l)
		}
		return l[0].(map[string]any)
	}
	if x := mine(); x["msg"] != "" || int64(x["from"].(float64)) != at.UnixMilli() || int64(x["to"].(float64)) != at.Add(372*time.Second).UnixMilli() {
		t.Fatalf("время звонка: %v", x)
	}
	mp := fmt.Sprintf("/api/my/calls/%d/match", id)
	s1.no("POST", mp, map[string]any{"msg": `"><script>`})
	eq(t, "чужая запись", s2.ok("POST", mp, map[string]any{"msg": "true_x@c.us_AA"})["ok"], any(false))
	s1.ok("POST", mp, map[string]any{"msg": "true_77000001241@c.us_3EB0AA", "phone": "77000001241"})
	eq(t, "второй раз не меняется", s1.ok("POST", mp, map[string]any{"msg": "true_other_BB"})["ok"], any(false))
	eq(t, "номер сообщения", mine()["msg"], any("true_77000001241@c.us_3EB0AA"))

	// «Разговоры»
	s1.no("GET", "/api/calls", nil)
	emp["docs"].no("GET", "/api/calls", nil)
	x := ropA.ok("GET", "/api/calls?from=2026-12-14&to=2026-12-14&q=дамир", nil)
	row := x["rows"].([]any)[0].(map[string]any)
	if num(x["total"]) != 1 || row["name"] != "Дамир Оразов" || row["seller"] != "Алина Первая" || x["dir"] != nil {
		t.Fatalf("разговоры отдела: %v", x)
	}
	eq(t, "вчера пусто", num(ropA.ok("GET", "/api/calls?to=2026-12-13", nil)["total"]), 0)
	eq(t, "другой отдел пуст", num(ropB.ok("GET", "/api/calls", nil)["total"]), 0)
	eq(t, "директор", num(dir.ok("GET", fmt.Sprintf("/api/calls?dept=%d&seller=%d", depts["А"], ids["sela1"]), nil)["total"]), 1)

	// настройки и удаление — директор
	ropA.no("POST", "/api/calls/settings", map[string]any{"on": false})
	ropA.no("DELETE", fmt.Sprintf("/api/calls/%d", id), nil)
	for _, bad := range []string{"calls", `\\server\share`, "relative/x"} {
		dir.no("POST", "/api/calls/settings", map[string]any{"dir": bad})
	}
	other := filepath.Join(t.TempDir(), "zapisi")
	dir.ok("POST", "/api/calls/settings", map[string]any{"dir": other})
	if code, _ := callPost(t, s1, q("eeeeeeeeeeeeeeee"), mp3); code != 200 || len(mustGlob(t, filepath.Join(other, "*", "*.qcall"))) != 1 {
		t.Fatal("новая запись должна лечь в новую папку")
	}
	if code, _ := callGet(t, s1, id, nil); code != 200 {
		t.Fatal("старая запись после смены папки пропала")
	}
	eq(t, "пишем", s1.ok("GET", "/api/meta", nil)["calls_rec"], any(true))
	dir.ok("POST", "/api/calls/settings", map[string]any{"on": false})
	eq(t, "выключили", s1.ok("GET", "/api/meta", nil)["calls_rec"], any(false))
	dir.ok("DELETE", fmt.Sprintf("/api/calls/%d", id), nil)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("файл удалённой записи остался")
	}
	for _, p := range []string{"/api/calls", "/api/calls/5/audio", "/api/my/calls"} {
		if !netOfficeOnly(p) {
			t.Fatal("из дома закрыто: " + p)
		}
	}
}

func mustGlob(t *testing.T, p string) []string {
	t.Helper()
	l, err := filepath.Glob(p)
	if err != nil {
		t.Fatal(err)
	}
	return l
}
