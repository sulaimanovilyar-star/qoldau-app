package main

// Защита от взлома, общая для всей программы:
//   - hostCheck: сайт отвечает только по IP-адресу, localhost или имени этого компьютера. Чужой сайт
//     в интернете не может «прикинуться» сервером Qoldau через подмену DNS (DNS rebinding) и подбирать
//     пароли руками браузера сотрудника.
//   - limiter: после серии неверных паролей с одного компьютера, со всего адреса (или по одной учётке)
//     вход на время закрыт. Компьютер — адрес и метка qoldau_pc: за одним роутером много компьютеров.
//   - tokenKey: в базе хранится не сам ключ входа (cookie), а его отпечаток SHA-256: копия базы или
//     резервная копия не даёт войти под чужой учёткой.
//   - passwordProblem: новый пароль — от 8 знаков, не из списка самых частых и не равен логину.

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// ---------- адрес сайта (заголовок Host) ----------

// hostAllowed: по какому имени к нам обратились. IP-адрес, localhost, имя компьютера в сети офиса
// (без точки или с местным окончанием .local, .lan…) или имя из настройки «allowed_hosts» (через запятую).
func hostAllowed(host string) bool {
	h := strings.ToLower(host)
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	if h == "" {
		return false
	}
	if net.ParseIP(h) != nil || h == "localhost" {
		return true
	}
	// имя без точки (имя компьютера в сети офиса) и местные окончания: купить такое имя в интернете нельзя
	if !strings.Contains(h, ".") {
		return true
	}
	for _, s := range []string{".localhost", ".local", ".lan", ".home", ".internal", ".home.arpa"} {
		if strings.HasSuffix(h, s) {
			return true
		}
	}
	for _, a := range strings.Split(setting("allowed_hosts"), ",") {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" && a == h {
			return true
		}
	}
	return false
}

func hostCheck(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r.Host) {
			http.Error(w, "Qoldau открывается по адресу сервера, например http://192.168.0.96:8080", http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// ---------- подбор паролей ----------

type limitEntry struct {
	n     int       // неудачных попыток в окне
	since time.Time // начало окна
	until time.Time // закрыто до
}

// limiter считает неудачи по ключу (адрес или учётка): max неудач за window — закрыто на block.
type limiter struct {
	mu     sync.Mutex
	m      map[string]*limitEntry
	max    int
	window time.Duration
	block  time.Duration
}

func newLimiter(max int, window, block time.Duration) *limiter {
	return &limiter{m: map[string]*limitEntry{}, max: max, window: window, block: block}
}

// wait: сколько ещё ждать (0 — можно пробовать).
func (l *limiter) wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.m[key]; e != nil && now().Before(e.until) {
		return e.until.Sub(now())
	}
	return 0
}

// fail: неудачная попытка; true — теперь закрыто.
func (l *limiter) fail(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := now()
	if len(l.m) > 5000 { // не копим память: старые записи выбрасываем
		for k, e := range l.m {
			if t.Sub(e.since) > l.window && t.After(e.until) {
				delete(l.m, k)
			}
		}
	}
	e := l.m[key]
	if e == nil || t.Sub(e.since) > l.window {
		e = &limitEntry{since: t}
		l.m[key] = e
	}
	e.n++
	if e.n >= l.max {
		e.until, e.n, e.since = t.Add(l.block), 0, t
		return true
	}
	return false
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.m, key)
	l.mu.Unlock()
}

// resetPrefix: снять все записи, чей ключ начинается с prefix (все компьютеры одной учётки).
func (l *limiter) resetPrefix(prefix string) {
	l.mu.Lock()
	for k := range l.m {
		if strings.HasPrefix(k, prefix) {
			delete(l.m, k)
		}
	}
	l.mu.Unlock()
}

// loginUnlock: администратор поставил новый пароль — вход в учётку открыт со всех компьютеров.
func loginUnlock(id int64) {
	k := strconv.FormatInt(id, 10)
	acctLogins.reset(k)
	acctLogins.reset(k + "|net") // и вход из дома (teachnet.go)
	pcLogins.resetPrefix(k + "|")
}

var ipLogins, devLogins, userPass, ipRegister, pcLogins, acctLogins *limiter

func init() { resetLimiters() }

// resetLimiters: счётчики попыток с нуля (при запуске; в тестах — для каждой проверки).
func resetLimiters() {
	// неверные входы. Компьютер — это адрес и метка qoldau_pc (auth.go pcMark): за вторым роутером у всех
	// компьютеров офиса один адрес, и ошибки одного не должны закрывать вход остальным. С одного компьютера —
	// 15 за 15 минут; со всего адреса вместе — 50 (подбор с меткой, которую каждый раз меняют).
	devLogins = newLimiter(15, 15*time.Minute, 15*time.Minute)
	ipLogins = newLimiter(50, 15*time.Minute, 15*time.Minute)
	userPass = newLimiter(5, 15*time.Minute, 15*time.Minute) // неверный пароль при смене пароля, логина, показе ключа
	ipRegister = newLimiter(60, time.Hour, time.Hour)        // заявки на учётку с одного адреса: не больше 60 в час (вся команда разом помещается)
	// неверный пароль к учётке: 5 раз с одного компьютера (адрес и метка) — закрыт вход в неё только с этого
	// компьютера (иначе любой в офисе закрывал бы чужую учётку); 20 раз со всех компьютеров вместе за 15 минут —
	// закрыта сама учётка (подбор сразу с нескольких компьютеров)
	pcLogins = newLimiter(5, 15*time.Minute, 15*time.Minute)
	acctLogins = newLimiter(20, 15*time.Minute, 15*time.Minute)
	// двойные нажатия (norepeat.go): память о только что выполненных запросах
	repeats.Lock()
	repeats.m = map[string]*repeatEntry{}
	repeats.Unlock()
	scrMu.Lock()
	scrClients = map[int64]*clientInfo{} // какая программа у кого (clientinfo.go)
	updAllAt = time.Time{}               // «Обновить все» не тянется в следующий тест
	updOne = map[int64]time.Time{}
	updTracks = map[int64]*updTrack{}
	scrMu.Unlock()
	pcSaved.Lock()
	pcSaved.m = map[int64]pcNote{} // в новой базе компьютеры ещё не записаны
	pcSaved.Unlock()
}

// loginFail: неудачный вход с компьютера dev (адрес|метка) и с адреса ip. Возвращает приписку для журнала,
// если вход теперь закрыт.
func loginFail(ip, dev string) string {
	s := ""
	if devLogins.fail(dev) {
		s += "; с этого компьютера вход закрыт на 15 минут"
	}
	if ipLogins.fail(ip) {
		s += "; с этого адреса вход закрыт на 15 минут"
	}
	return s
}

func waitText(d time.Duration) string {
	m := int(d.Minutes()) + 1
	return "Слишком много неудачных попыток. Попробуй через " + strconv.Itoa(m) + " мин."
}

// checkOwnPassword: пароль самого пользователя для важного действия (смена пароля, логина, показ ключа).
// Неверный пароль 5 раз за 15 минут — эти действия закрыты на 15 минут. "" — пароль верный.
func checkOwnPassword(r *http.Request, u *User, pass string) string {
	key := "u" + strconv.FormatInt(u.ID, 10)
	if d := userPass.wait(key); d > 0 {
		return waitText(d)
	}
	var hash string
	db.QueryRow(`SELECT pass FROM users WHERE id=?`, u.ID).Scan(&hash)
	if hash == "" || !passOK(hash, pass) {
		time.Sleep(400 * time.Millisecond)
		locked := userPass.fail(key)
		d := "неверный пароль при подтверждении: " + r.URL.Path
		if locked {
			d += ", закрыто на 15 минут"
		}
		writeAudit(u.ID, clientIP(r).String(), "Неверный пароль", nil, d, false)
		return "Пароль неверный"
	}
	userPass.reset(key)
	return ""
}

// ---------- ключ входа в базе ----------

// tokenKey: что хранится в sessions.token для ключа из cookie.
func tokenKey(t string) string {
	s := sha256.Sum256([]byte(t))
	return "h" + hex.EncodeToString(s[:])
}

// sessionKey: запись входа для cookie этого запроса ("" — cookie нет). Входы, созданные до этой
// версии (в базе сам ключ), переписываются на отпечаток при первом обращении — заново входить не нужно.
func sessionKey(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" || len(c.Value) > 200 {
		return ""
	}
	k := tokenKey(c.Value)
	var n int
	if db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token=?`, k).Scan(&n) == nil && n == 0 && !strings.HasPrefix(c.Value, "h") {
		db.Exec(`UPDATE sessions SET token=? WHERE token=?`, k, c.Value)
		db.Exec(`UPDATE sessions SET back_token=? WHERE back_token=?`, k, c.Value)
	}
	return k
}

// ---------- пароли ----------

var commonPasswords = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`12345678 123456789 1234567890 0123456789 87654321 11111111 00000000 12341234 11223344
		qwerty123 qwertyui qwertyuiop 1q2w3e4r 1q2w3e4r5t q1w2e3r4 qazwsxedc 1qaz2wsx zaq12wsx asdfghjk asdf1234
		password password1 password123 passw0rd p@ssw0rd iloveyou admin123 administrator letmein1 welcome1
		qoldau123 qoldau2024 qoldau2025 qoldau2026 qoldaustudy director1 director123 almaty123 kazakhstan
		йцукенгш пароль123 12345qwe qwe12345 abc12345 abcd1234 aaaaaaaa`) {
		commonPasswords[p] = true
	}
}

// passwordProblem: что не так с новым паролем ("" — подходит).
func passwordProblem(p, login string) string {
	if utf8.RuneCountInString(p) < 8 {
		return "Пароль должен быть не короче 8 символов"
	}
	if utf8.RuneCountInString(p) > 128 {
		return "Пароль слишком длинный"
	}
	lp := strings.ToLower(p)
	if commonPasswords[lp] {
		return "Этот пароль слишком простой, его подбирают первым. Придумай другой"
	}
	if l := strings.ToLower(strings.TrimSpace(login)); l != "" && (lp == l || strings.Contains(lp, l) && utf8.RuneCountInString(lp) <= utf8.RuneCountInString(l)+3) {
		return "Пароль не должен повторять логин"
	}
	same, first := true, []rune(lp)[0]
	for _, c := range lp {
		if c != first {
			same = false
			break
		}
	}
	if same {
		return "Пароль из одного повторяющегося знака слишком простой"
	}
	return ""
}

func passOK(hash, pass string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) == nil
}

// fakeHash: для входа с несуществующим логином тоже тратим время на проверку пароля,
// иначе по скорости ответа можно узнать, какие логины есть.
var fakeHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("нет такой учётки"), bcrypt.DefaultCost)
	return h
})

// fromThisPC: запрос с самого сервера (localhost или один из адресов этого компьютера).
func fromThisPC(r *http.Request) bool {
	ip := clientIP(r)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}
