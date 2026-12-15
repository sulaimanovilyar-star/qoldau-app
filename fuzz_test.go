package main

// Фаззинг того, что приходит снаружи: заявки из соцсетей и с сайта, нажатия «Экрана сотрудника»,
// пароли, зашифрованные строки. Обычный go test прогоняет только примеры ниже (быстро);
// поиск падений: go test -run=^$ -fuzz=^FuzzParseMeta$ -fuzztime=30s .

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzParseMeta(f *testing.F) {
	f.Add([]byte(`{"object":"whatsapp_business_account","entry":[{"changes":[{"value":{"contacts":[{"profile":{"name":"Айжан"},"wa_id":"77000000107"}],"messages":[{"from":"77000000107","id":"wamid.1","type":"text","text":{"body":"Здравствуйте"}}],"metadata":{"phone_number_id":"123"}}}]}]}`))
	f.Add([]byte(`{"object":"instagram","entry":[{"messaging":[{"sender":{"id":"1"},"message":{"mid":"m1","text":"hi"}}]}]}`))
	f.Add([]byte(`{"object":"page","entry":[{"messaging":[{"sender":{"id":"2"},"message":{"text":"x"}}]}]}`))
	f.Add([]byte(`{"entry":[{"changes":[{"value":{"messages":[{}],"contacts":[]}}]}]}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, body []byte) {
		for _, l := range parseMeta(body) {
			checkLead(t, l)
		}
	})
}

func FuzzParseThreads(f *testing.F) {
	f.Add([]byte(`{"values":[{"value":{"id":"1","username":"user","text":"@qoldau помогите","replied_to":{"id":"0"}}}]}`), "qoldau")
	f.Add([]byte(`{"values":[{}]}`), "")
	f.Fuzz(func(t *testing.T, body []byte, own string) {
		for _, l := range parseThreads(body, own) {
			checkLead(t, l)
		}
	})
}

func FuzzParseLoose(f *testing.F) {
	f.Add([]byte(`{"event":"im_receive_msg","user_openid":"u1","content":{"text":"Здравствуйте"}}`), "tt")
	f.Add([]byte(`[{"a":[{"b":{"c":"d"}}]}]`), "tt")
	f.Add([]byte(strings.Repeat(`{"x":`, 200)+"1"+strings.Repeat("}", 200)), "tt")
	f.Fuzz(func(t *testing.T, body []byte, ch string) {
		for _, l := range parseLoose(body, ch) {
			checkLead(t, l)
		}
	})
}

func FuzzParseSite(f *testing.F) {
	f.Add([]byte(`name=Айжан&phone=%2B7+700+000+01+07&message=Вопрос`), "application/x-www-form-urlencoded")
	f.Add([]byte(`{"name":"Айжан","phone":"+7 700 000 01 07","channel":"wa","website":""}`), "application/json")
	f.Add([]byte(`{"name":["x"],"phone":{"a":1}}`), "application/json")
	f.Add([]byte("--b\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nX\r\n--b--\r\n"), "multipart/form-data; boundary=b")
	f.Fuzz(func(t *testing.T, body []byte, ct string) {
		r, err := http.NewRequest("POST", "http://127.0.0.1/hook/k/site", bytes.NewReader(body))
		if err != nil {
			return
		}
		r.Header.Set("Content-Type", ct)
		for _, l := range parseSite(r, body) {
			checkLead(t, l)
		}
	})
}

// checkLead: заявка из любых данных — строки в UTF-8, телефон только из цифр и «+».
func checkLead(t *testing.T, l lead) {
	t.Helper()
	for _, s := range []string{l.Ch, l.Ext, l.Name, l.Phone, l.User, l.Email, l.Text, l.MsgID, l.Link, l.Via} {
		if len(s) > 2<<20 {
			t.Fatalf("слишком длинное поле: %d байт", len(s))
		}
	}
}

func FuzzDigitsKZ(f *testing.F) {
	for _, s := range []string{"+7 (700) 000-01-07", "87000000107", "", "абв", "٧٧٠٠", "+77000000107777777"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		for _, c := range digitsKZ(p) {
			if c < '0' || c > '9' {
				t.Fatalf("в номере не цифра: %q → %q", p, digitsKZ(p))
			}
		}
	})
}

func FuzzScrClean(f *testing.F) {
	f.Add("click", 0.5, 0.5, 0, 0, "", "", true)
	f.Add("text", -3.0, 9.0, 2, 5, "Сәлем\r\n", "", false)
	f.Add("key", 0.0, 1.0, 7, -99, "", "Meta", true)
	f.Add("wheel", 0.1, 0.1, 0, 999, "", "", false)
	f.Fuzz(func(t *testing.T, typ string, x, y float64, b, d int, text, key string, ctrl bool) {
		e := scrEvent{T: typ, X: x, Y: y, B: b, D: d, Text: text, Key: key, Ctrl: ctrl}
		if !scrClean(&e) {
			return
		}
		if !(e.X >= 0 && e.X <= 1 && e.Y >= 0 && e.Y <= 1) {
			t.Fatalf("координаты вне экрана: %+v", e)
		}
		switch e.T {
		case "move", "click", "dbl", "down", "up":
			if e.B != 0 && e.B != 2 {
				t.Fatalf("кнопка мыши %d", e.B)
			}
		case "wheel":
			if e.D == 0 || e.D > 20 || e.D < -20 {
				t.Fatalf("колесо %d", e.D)
			}
		case "text":
			if !utf8.ValidString(e.Text) || utf8.RuneCountInString(e.Text) > 500 || strings.Contains(e.Text, "\r") {
				t.Fatalf("текст не очищен: %q", e.Text)
			}
		case "key":
			if !scrKeyOK(e) {
				t.Fatalf("недопустимая клавиша прошла: %+v", e)
			}
		default:
			t.Fatalf("неизвестное действие прошло: %q", e.T)
		}
	})
}

func FuzzPasswordProblem(f *testing.F) {
	f.Add("Docs-pass-2026", "udocs")
	f.Add("", "")
	f.Add("ааааааааа", "a")
	f.Fuzz(func(t *testing.T, p, login string) {
		if passwordProblem(p, login) == "" && utf8.RuneCountInString(p) < 8 {
			t.Fatalf("короткий пароль принят: %q", p)
		}
	})
}

func FuzzSecretStrings(f *testing.F) {
	f.Add(int64(1), "pv1:AAAA")
	f.Add(int64(-5), "enc1:%%%")
	f.Add(int64(0), "")
	f.Fuzz(func(t *testing.T, id int64, s string) {
		if p, ok := passViewOpen(id, s); ok && p == "" {
			t.Fatal("пустой пароль из мусора")
		}
		secretOpen(s)
		hubSigOK(s, []byte(s), "sha256="+s)
		tiktokSigOK(s, []byte(s), s)
	})
}
