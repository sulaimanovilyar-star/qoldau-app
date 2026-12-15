package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// pushFrame: окно сотрудника присылает снимок (пустой body — «я на связи»).
func pushFrame(t *testing.T, c *client, body []byte, w, h int) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", c.srv.URL+"/api/screen/frame", bytes.NewReader(body))
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", "image/jpeg")
	req.Header.Set("X-W", fmt.Sprint(w))
	req.Header.Set("X-H", fmt.Sprint(h))
	res, err := c.h.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func getFrame(t *testing.T, c *client, uid int64, after int64) (*http.Response, []byte) {
	t.Helper()
	res, err := c.h.Get(fmt.Sprintf("%s/api/screen/%d/frame?after=%d", c.srv.URL, uid, after))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, b
}

func TestEmployeeScreen(t *testing.T) {
	scrMu.Lock()
	scrs = map[int64]*scrSess{}
	scrMu.Unlock()
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	visa, docs := ids["visa"], ids["docs"]
	dir.ok("POST", "/api/users", map[string]any{"login": "adm", "name": "Админ Проверка", "role": "admin", "password": "Adm-test-2026x"})
	ids = teamIDs(t, dir)

	// сотрудник чужой экран не смотрит; директора и администратора смотреть нельзя
	if st, _, _ := emp["docs"].do("POST", fmt.Sprintf("/api/screen/%d/start", visa), nil); st != 403 {
		t.Fatalf("сотрудник начал смотреть чужой экран: %d", st)
	}
	if st, _, _ := dir.do("POST", fmt.Sprintf("/api/screen/%d/start", ids["admin"]), nil); st != 400 {
		t.Fatalf("директор смотрит экран администратора: %d", st)
	}
	// пока никто не смотрит — окно сотрудника ничего не шлёт
	if r := emp["visa"].ok("GET", "/api/screen/poll?win=1", nil); r["watch"] != false {
		t.Fatalf("никто не смотрит, а poll говорит watch: %v", r)
	}
	if st, r := pushFrame(t, emp["visa"], []byte{0xFF, 0xD8, 0xFF, 1}, 10, 10); st != 200 || r["watch"] != false {
		t.Fatalf("снимок без показа принят: %d %v", st, r)
	}

	dir.ok("POST", fmt.Sprintf("/api/screen/%d/start", visa), nil)
	// сотрудник знает: ему пришло сообщение, в журнале запись
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM messages WHERE recipient_id=? AND sys=1 AND body LIKE '%подключился к экрану%'`, visa).Scan(&n)
	if n != 1 {
		t.Fatalf("сотруднику не пришло сообщение о показе экрана: %d", n)
	}
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Смотрит экран сотрудника' AND ok=1`).Scan(&n)
	if n != 1 {
		t.Fatalf("в журнале нет начала показа: %d", n)
	}
	// повторное «начать» (директор открыл экран заново) — второго сообщения нет
	dir.ok("POST", fmt.Sprintf("/api/screen/%d/start", visa), nil)
	db.QueryRow(`SELECT COUNT(*) FROM messages WHERE recipient_id=? AND sys=1 AND body LIKE '%подключился к экрану%'`, visa).Scan(&n)
	if n != 1 {
		t.Fatalf("повторное открытие прислало ещё сообщение: %d", n)
	}

	if r := emp["visa"].ok("GET", "/api/screen/poll?win=1", nil); r["watch"] != true || r["by"] == "" {
		t.Fatalf("окно сотрудника не узнало о показе: %v", r)
	}
	if r := emp["docs"].ok("GET", "/api/screen/poll?win=1", nil); r["watch"] != false {
		t.Fatalf("другому сотруднику сказали, что на него смотрят: %v", r)
	}
	if st := dir.ok("GET", fmt.Sprintf("/api/screen/%d", visa), nil)["state"]; st != "starting" {
		t.Fatalf("состояние до первого снимка: %v", st)
	}

	// не JPEG — отказ; JPEG — директор получает ровно его
	if st, _ := pushFrame(t, emp["visa"], []byte("<html>"), 10, 10); st != 400 {
		t.Fatalf("не снимок принят: %d", st)
	}
	frame := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte(strings.Repeat("кадр", 50))...)
	if st, r := pushFrame(t, emp["visa"], frame, 1920, 1080); st != 200 || r["watch"] != true {
		t.Fatalf("снимок не принят: %d %v", st, r)
	}
	res, body := getFrame(t, dir, visa, 0)
	if res.StatusCode != 200 || !bytes.Equal(body, frame) || res.Header.Get("X-Seq") != "1" || res.Header.Get("X-W") != "1920" || res.Header.Get("X-State") != "on" {
		t.Fatalf("директор получил не тот снимок: %d seq=%s w=%s state=%s", res.StatusCode, res.Header.Get("X-Seq"), res.Header.Get("X-W"), res.Header.Get("X-State"))
	}
	// сотрудник не может забрать снимок и не может нажимать за директора
	if st, _, _ := emp["docs"].do("GET", fmt.Sprintf("/api/screen/%d/frame", visa), nil); st != 403 {
		t.Fatalf("сотрудник открыл экран коллеги: %d", st)
	}
	if st, _, _ := emp["docs"].do("POST", fmt.Sprintf("/api/screen/%d/input", visa), map[string]any{"events": []any{map[string]any{"t": "click", "x": 0.5, "y": 0.5}}}); st != 403 {
		t.Fatalf("сотрудник нажимает на чужом экране: %d", st)
	}

	// следующий снимок директор ждёт, пока он не придёт
	done := make(chan []byte)
	go func() { _, b := getFrame(t, dir, visa, 1); done <- b }()
	time.Sleep(150 * time.Millisecond)
	frame2 := append([]byte{0xFF, 0xD8, 0xFF, 0xE1}, []byte("второй")...)
	pushFrame(t, emp["visa"], frame2, 1920, 1080)
	select {
	case b := <-done:
		if !bytes.Equal(b, frame2) {
			t.Fatalf("ожидание снимка вернуло не тот: %q", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ожидание нового снимка не закончилось")
	}

	// нажатия директора: лишнее выброшено, координаты поправлены, приходят окну сотрудника
	r := dir.ok("POST", fmt.Sprintf("/api/screen/%d/input", visa), map[string]any{"events": []any{
		map[string]any{"t": "click", "x": 0.25, "y": 1.7},
		map[string]any{"t": "text", "text": "Сәлем, клиент!\r\nВторая строка"},
		map[string]any{"t": "key", "key": "Enter"},
		map[string]any{"t": "key", "key": "c", "ctrl": true},
		map[string]any{"t": "key", "key": "Meta"},                  // нет такой клавиши
		map[string]any{"t": "key", "key": "x"},                     // буква без Ctrl — только текстом
		map[string]any{"t": "format_c", "x": 0.1},                  // неизвестное действие
		map[string]any{"t": "wheel", "x": 0.5, "y": 0.5, "d": 999}, // колесо — не больше 20
		map[string]any{"t": "click", "x": 0.5, "y": 0.5, "b": 7},   // странная кнопка — левая
	}})
	if num(r["queued"]) != 6 {
		t.Fatalf("принято нажатий %v, ждали 6", r["queued"])
	}
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Управляет экраном сотрудника'`).Scan(&n)
	if n != 1 {
		t.Fatalf("в журнале нет записи об управлении: %d", n)
	}
	_, got := pushFrame(t, emp["visa"], nil, 0, 0)
	evs, _ := got["events"].([]any)
	if len(evs) != 6 {
		t.Fatalf("окно сотрудника получило %d нажатий: %v", len(evs), got)
	}
	e0 := evs[0].(map[string]any)
	if e0["t"] != "click" || e0["y"].(float64) != 1 || e0["x"].(float64) != 0.25 {
		t.Fatalf("координаты не поправлены: %v", e0)
	}
	if e1 := evs[1].(map[string]any); e1["text"] != "Сәлем, клиент!\nВторая строка" {
		t.Fatalf("текст: %v", e1)
	}
	if e4 := evs[4].(map[string]any); num(e4["d"]) != 20 {
		t.Fatalf("колесо не ограничено: %v", e4)
	}
	if e5 := evs[5].(map[string]any); e5["b"] != nil {
		t.Fatalf("странная кнопка мыши осталась: %v", e5)
	}
	// второй раз те же нажатия не приходят
	if _, again := pushFrame(t, emp["visa"], nil, 0, 0); len(again["events"].([]any)) != 0 {
		t.Fatalf("нажатия пришли повторно: %v", again)
	}

	// директор закрыл экран — окно сотрудника перестаёт слать, снимки больше не отдаются
	dir.ok("POST", fmt.Sprintf("/api/screen/%d/stop", visa), nil)
	if r := emp["visa"].ok("GET", "/api/screen/poll?win=1", nil); r["watch"] != false {
		t.Fatalf("после «Закрыть» окно сотрудника всё ещё показывает: %v", r)
	}
	if res, _ := getFrame(t, dir, visa, 0); res.StatusCode != 410 {
		t.Fatalf("после «Закрыть» снимок отдаётся: %d", res.StatusCode)
	}
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Закончил смотреть экран сотрудника' AND detail LIKE '%управлял%'`).Scan(&n)
	if n != 1 {
		t.Fatalf("в журнале нет конца показа: %d", n)
	}

	// директор пропал (закрыл вкладку): через 30 секунд показ заканчивается сам
	dir.ok("POST", fmt.Sprintf("/api/screen/%d/start", docs), nil)
	if r := emp["docs"].ok("GET", "/api/screen/poll?win=0", nil); r["watch"] != true {
		t.Fatal("показ не начался")
	}
	if st := dir.ok("GET", fmt.Sprintf("/api/screen/%d", docs), nil)["state"]; st != "browser" {
		t.Fatalf("сотрудник в браузере, а состояние %v", st)
	}
	setClock(t, "2026-12-16 11:00:45")
	if r := emp["docs"].ok("GET", "/api/screen/poll?win=1", nil); r["watch"] != false {
		t.Fatalf("директор пропал, а показ идёт: %v", r)
	}
}

// Директор вошёл в учётку сотрудника: виден экран только этого сотрудника, а свой экран директора
// (он сидит за своим компьютером) никуда не отправляется.
func TestEmployeeScreenFromLoginAs(t *testing.T) {
	scrMu.Lock()
	scrs = map[int64]*scrSess{}
	scrMu.Unlock()
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	visa := ids["visa"]
	dir.ok("POST", fmt.Sprintf("/api/users/%d/login-as", visa), nil)
	if me := dir.ok("GET", "/api/meta", nil)["me"].(map[string]any); num(me["as_by"]) == 0 {
		t.Fatal("директор не вошёл в учётку сотрудника")
	}
	dir.ok("POST", fmt.Sprintf("/api/screen/%d/start", visa), nil)
	if st, _, _ := dir.do("POST", fmt.Sprintf("/api/screen/%d/start", ids["docs"]), nil); st != 403 {
		t.Fatalf("под учёткой одного сотрудника открылся экран другого: %d", st)
	}
	// окно директора (под учёткой сотрудника) не считается окном сотрудника
	if r := dir.ok("GET", "/api/screen/poll?win=1", nil); r["watch"] != false {
		t.Fatalf("окно директора под учёткой сотрудника начало бы слать свой экран: %v", r)
	}
	if _, r := pushFrame(t, dir, []byte{0xFF, 0xD8, 0xFF, 2}, 10, 10); r["watch"] != false {
		t.Fatalf("снимок с компьютера директора принят как экран сотрудника: %v", r)
	}
	// а настоящее окно сотрудника — шлёт, и директор его видит
	if r := emp["visa"].ok("GET", "/api/screen/poll?win=1", nil); r["watch"] != true {
		t.Fatalf("окно сотрудника не узнало о показе: %v", r)
	}
	pushFrame(t, emp["visa"], []byte{0xFF, 0xD8, 0xFF, 3}, 800, 600)
	if res, b := getFrame(t, dir, visa, 0); res.StatusCode != 200 || len(b) != 4 {
		t.Fatalf("директор под учёткой сотрудника не видит его экран: %d", res.StatusCode)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Смотрит экран сотрудника' AND user_id=?`, ids["director"]).Scan(&n)
	if n != 1 {
		t.Fatalf("в журнале показ записан не на директора: %d", n)
	}
}
