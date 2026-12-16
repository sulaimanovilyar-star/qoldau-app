package main

// Защита от двойного нажатия. Тот же запрос того же сотрудника (тот же адрес и те же данные),
// пришедший, пока первый ещё выполняется или в первые секунды после его успеха, второй раз не выполняется.
// Иначе двойной щелчок или повторное нажатие на медленной сети создают вторую оплату, расход, сделку,
// студента или задачу. Нужна ещё одна такая же запись — повторить через несколько секунд.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// repeatWindow: сколько после успеха такой же запрос считается повторным нажатием. 0 — защита выключена.
var repeatWindow = 5 * time.Second

const repeatMsg = "Это уже сделано: кнопку нажали два раза. Если нужна ещё одна такая же запись, подождите несколько секунд и повторите"

type repeatEntry struct {
	mu   sync.Mutex // такие же запросы идут по одному
	refs int        // сколько запросов сейчас держат запись (меняется под repeats)
	ok   time.Time  // когда такой же запрос прошёл успешно
}

var repeats = struct {
	sync.Mutex
	m map[string]*repeatEntry
}{m: map[string]*repeatEntry{}}

// noRepeat: обёртка для действий, которые создают запись или деньги.
func noRepeat(f func(http.ResponseWriter, *http.Request, *User)) func(http.ResponseWriter, *http.Request, *User) {
	return func(w http.ResponseWriter, r *http.Request, u *User) {
		win := repeatWindow
		if win <= 0 {
			f(w, r, u)
			return
		}
		// данные читаем заранее, чтобы сравнить; обработчик получает их целиком (и всё, что дальше предела)
		head, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			fail(w, 400, "Не получилось прочитать данные")
			return
		}
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(head), r.Body))
		sum := sha256.Sum256(append([]byte(r.Method+" "+r.URL.RequestURI()+"\n"), head...))
		key := strconv.FormatInt(u.ID, 10) + ":" + hex.EncodeToString(sum[:16])

		repeats.Lock()
		if len(repeats.m) > 256 { // уборка: старые записи, которые никто не держит
			for k, e := range repeats.m {
				if e.refs == 0 && time.Since(e.ok) >= win {
					delete(repeats.m, k)
				}
			}
		}
		e := repeats.m[key]
		if e == nil {
			e = &repeatEntry{}
			repeats.m[key] = e
		}
		e.refs++
		repeats.Unlock()
		defer func() {
			repeats.Lock()
			if e.refs--; e.refs == 0 && time.Since(e.ok) >= win {
				delete(repeats.m, key)
			}
			repeats.Unlock()
		}()

		e.mu.Lock()
		defer e.mu.Unlock()
		if time.Since(e.ok) < win {
			fail(w, 409, repeatMsg)
			return
		}
		rec := &statusRec{ResponseWriter: w}
		f(rec, r, u)
		if rec.code == 0 || rec.code < 300 {
			e.ok = time.Now()
		}
	}
}
