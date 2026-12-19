package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID         int64  `json:"id"`
	Login      string `json:"login"`
	Name       string `json:"name"`
	Label      string `json:"label"`
	Role       string `json:"role"`
	Active     bool   `json:"active"`
	HasPass    bool   `json:"has_pass"`
	Created    string `json:"created_at"`
	Salary     int    `json:"salary,omitempty"`
	Bonus      int    `json:"bonus,omitempty"`
	AsBy       int64  `json:"as_by,omitempty"`       // директор вошёл под этой учёткой (loginas.go)
	AsName     string `json:"as_name,omitempty"`     // его имя — для плашки «Ты в учётке сотрудника»
	MustChange bool   `json:"must_change,omitempty"` // вошёл по временному паролю: сначала поставить свой
	SeeAll     bool   `json:"see_all,omitempty"`     // директор разрешил смотреть всех студентов (менять — только своих)
	StudEdit   bool   `json:"stud_edit,omitempty"`   // доступ «Смотреть и менять всех» (вместе с SeeAll): данные и документы любого студента
	StudMoney  bool   `json:"stud_money,omitempty"`  // «Видит сумму договора и оплаты» студентов
	RopSells   bool   `json:"rop_sells,omitempty"`   // РОП, который тоже продаёт: получает лиды, как продажник
	TeachWatch bool   `json:"teach_watch,omitempty"` // «Контроль учителей»: раздел «Обучение» целиком, только смотреть
	NetAccess  string `json:"-"`                     // вход из дома: yes / no / пусто — как по должности (teachnet.go, netAllowed)
}

// IsDirector: полный доступ — директор или администратор. Учётки директора меняет только сам директор (applyUser).
func (u *User) IsDirector() bool { return fullRole(u.Role) }

func fullRole(r string) bool { return r == "director" || r == "admin" }

// salesRole: менеджер продаж или руководитель отдела продаж — у обоих свои сделки, клиенты и зарплата продаж.
func salesRole(r string) bool { return r == "sales" || r == "rop" }

// Public — копия для отправки самому сотруднику: без зарплаты (её видит только директор).
func (u *User) Public() *User {
	if u == nil {
		return nil
	}
	c := *u
	if !c.IsDirector() {
		c.Salary, c.Bonus = 0, 0
	}
	return &c
}

// Этап, который ведёт сотрудник (-1 у директора); у визового отдела — первый из двух («Виза»).
func (u *User) Stage() int {
	if st := roleStages(u.Role); len(st) > 0 {
		return st[0]
	}
	return -1
}

const cookieName = "qoldau_session"

func newToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Метка компьютера: постоянная кука qoldau_pc в окне программы или в браузере. Её выдаёт /api/state при
// первом открытии Qoldau. Неверные входы считаются по адресу и метке (hLogin): компьютеры за вторым
// роутером приходят к серверу с одного адреса, и ошибки одного не должны закрывать вход остальным.
const pcCookie = "qoldau_pc"

var pcMarkRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// pcMark: метка компьютера из запроса; "" — метки нет или она не такая, какие выдаёт сервер.
func pcMark(r *http.Request) string {
	if c, err := r.Cookie(pcCookie); err == nil && pcMarkRe.MatchString(c.Value) {
		return c.Value
	}
	return ""
}

// givePCMark: выдать метку компьютеру, у которого её ещё нет. Браузеры держат куку не дольше ~400 дней,
// потом компьютер просто получит новую метку.
func givePCMark(w http.ResponseWriter, r *http.Request) {
	if pcMark(r) != "" {
		return
	}
	b := make([]byte, 16)
	rand.Read(b)
	http.SetCookie(w, &http.Cookie{Name: pcCookie, Value: hex.EncodeToString(b), Path: "/", MaxAge: 10 * 365 * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

// dropCookie: убрать из запроса одну куку, остальные (метку компьютера) оставить.
func dropCookie(r *http.Request, name string) {
	keep := r.Cookies()
	r.Header.Del("Cookie")
	for _, c := range keep {
		if c.Name != name {
			r.AddCookie(c)
		}
	}
}

func loadUser(id int64) (*User, error) {
	u := &User{}
	var pass string
	var active, must, seeAll, teachWatch, studEdit, studMoney, ropSells int
	err := db.QueryRow(`SELECT id,login,name,role,pass,active,salary,bonus,created_at,must_change,see_all,teach_watch,net_access,stud_edit,stud_money,rop_sells FROM users WHERE id=?`, id).
		Scan(&u.ID, &u.Login, &u.Name, &u.Role, &pass, &active, &u.Salary, &u.Bonus, &u.Created, &must, &seeAll, &teachWatch, &u.NetAccess, &studEdit, &studMoney, &ropSells)
	u.RopSells = ropSells == 1 && u.Role == "rop"
	u.Active = active == 1
	u.MustChange = must == 1 && fullRole(u.Role)                               // сотрудник свой пароль не меняет (passEditor)
	u.SeeAll = (seeAll == 1 || u.Role == "lawyer") && !fullRole(u.Role)        // директору и так видно всё; юрист видит всех студентов (возвраты)
	u.StudEdit = studEdit == 1 && seeAll == 1 && !fullRole(u.Role)             // «менять всех» — только вместе с «смотреть всех»
	u.StudMoney = studMoney == 1 && !fullRole(u.Role)                          // директору деньги и так видны
	u.TeachWatch = teachWatch == 1 && !fullRole(u.Role) && u.Role != "teacher" // директору и учителю «Обучение» и так открыто
	u.HasPass = pass != ""
	if err == nil {
		u.Label = userLabel(&u.ID)
	}
	return u, err
}

// Подпись сотрудника для других: должность, а имя — только если на должности несколько человек.
func labels() map[int64]string {
	type r struct {
		id         int64
		name, role string
		active     bool
	}
	var all []r
	rows, err := db.Query(`SELECT id,name,role,active FROM users`)
	if err != nil {
		return map[int64]string{}
	}
	cnt := map[string]int{}
	for rows.Next() {
		var x r
		var a int
		rows.Scan(&x.id, &x.name, &x.role, &a)
		x.active = a == 1
		all = append(all, x)
		if x.active {
			cnt[x.role]++
		}
	}
	rows.Close()
	out := map[int64]string{}
	for _, x := range all {
		t := RoleNames[x.role]
		if t == "" {
			t = x.name
		}
		if cnt[x.role] > 1 || !x.active {
			t += " (" + x.name + ")"
		}
		out[x.id] = t
	}
	return out
}

func userLabel(id *int64) string {
	if id == nil {
		return "не назначен"
	}
	if l, ok := labels()[*id]; ok {
		return l
	}
	return "?"
}

func sessionUser(r *http.Request) *User {
	u, _ := sessionUserWhy(r)
	return u
}

const sessionMaxAge = 30 * 24 * time.Hour

// sessionUserWhy: кто вошёл; если никто — почему (например, программа вышла сама в конце рабочего дня).
func sessionUserWhy(r *http.Request) (*User, string) {
	key := sessionKey(r)
	if key == "" {
		return nil, ""
	}
	var uid int64
	var last, kicked, created string
	var asBy sql.NullInt64
	if db.QueryRow(`SELECT user_id,last_seen,as_by,kicked,created_at FROM sessions WHERE token=?`, key).Scan(&uid, &last, &asBy, &kicked, &created) != nil {
		return nil, ""
	}
	if kicked != "" {
		db.Exec(`DELETE FROM sessions WHERE token=?`, key)
		return nil, kicked
	}
	hours := settingInt("session_hours")
	if hours <= 0 {
		hours = 8
	}
	if now().Sub(parseTS(last)) > time.Duration(hours)*time.Hour {
		db.Exec(`DELETE FROM sessions WHERE token=?`, key)
		return nil, ""
	}
	// общий предел: даже если программой пользуются каждый день, раз в 30 дней — войти заново
	// (украденный ключ входа не работает вечно)
	if c := parseTS(created); !c.IsZero() && now().Sub(c) > sessionMaxAge {
		db.Exec(`DELETE FROM sessions WHERE token=?`, key)
		return nil, ""
	}
	u, err := loadUser(uid)
	if err != nil || !u.Active || !u.HasPass || u.Role == "pending" {
		return nil, ""
	}
	if asBy.Valid {
		d, err := loadUser(asBy.Int64)
		if err != nil || !fullRole(d.Role) || !d.Active {
			db.Exec(`DELETE FROM sessions WHERE token=?`, key)
			return nil, ""
		}
		u.AsBy, u.AsName = d.ID, d.Name
	}
	// не трогаем last_seen чаще раза в минуту
	if now().Sub(parseTS(last)) > time.Minute {
		db.Exec(`UPDATE sessions SET last_seen=? WHERE token=?`, nowS(), key)
		// отметка «в сети» для списка «Сотрудники» (presence.go). Под учёткой сотрудника (as_by)
		// действует директор, а не сам сотрудник, — его «в сети» в этот момент не обновляем.
		if !asBy.Valid {
			db.Exec(`UPDATE users SET last_seen=? WHERE id=?`, nowS(), uid)
		}
	}
	return u, ""
}

// auth проверяет вход; для изменяющих запросов требует JSON или multipart с нашего же сайта.
func auth(f func(http.ResponseWriter, *http.Request, *User), directorOnly bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, why := sessionUserWhy(r)
		if u == nil {
			if why == "" {
				why = "Нужно войти заново"
			}
			fail(w, 401, why)
			return
		}
		// временный пароль: пока сотрудник не поставил свой, работает только смена пароля
		if u.MustChange && u.AsBy == 0 && r.URL.Path != "/api/password" {
			fail(w, 403, "Сначала придумай свой пароль")
			return
		}
		if directorOnly && !u.IsDirector() {
			fail(w, 403, "Это доступно только директору")
			return
		}
		if r.Method != "GET" && r.Header.Get("X-Qoldau") != "1" {
			fail(w, 403, "Запрос отклонён")
			return
		}
		auditWrap(f)(w, r, u)
	})
}

func setSession(w http.ResponseWriter, r *http.Request, uid int64) {
	t := newToken()
	db.Exec(`INSERT INTO sessions(token,user_id,created_at,last_seen,ip) VALUES(?,?,?,?,?)`, tokenKey(t), uid, nowS(), nowS(), clientIP(r).String())
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func hState(w http.ResponseWriter, r *http.Request) {
	givePCMark(w, r) // метка этого компьютера: по ней считаются неверные входы (hLogin)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='director' AND pass<>''`).Scan(&n)
	u := sessionUser(r)
	out := map[string]any{"setup": n == 0, "user": u.Public(), "version": Version, "company": setting("company")}
	if canaryMode {
		// новая версия только у администратора (canary.go): страница покажет полосу «пока только у тебя»
		out["canary"], out["canary_of"] = true, canaryOld
	}
	if n == 0 {
		out["director_login"] = directorLogin() // подставить в форму «Первый запуск»
	}
	writeJSON(w, out)
}

// directorLogin: логин директора (после сброса пароля остаётся прежним), для новой базы «director».
func directorLogin() string {
	var login string
	if db.QueryRow(`SELECT login FROM users WHERE role='director' ORDER BY id LIMIT 1`).Scan(&login) != nil || login == "" {
		return "director"
	}
	return login
}

func hashPass(p string) string {
	h, _ := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(h)
}

func hSetup(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Qoldau") != "1" {
		fail(w, 403, "Запрос отклонён")
		return
	}
	// Пока у директора нет пароля, задать его мог бы любой в сети офиса. Поэтому — только с самого сервера.
	if !fromThisPC(r) {
		fail(w, 403, "Пароль директора задают на самом сервере: откройте Qoldau на компьютере, где установлена программа")
		return
	}
	var in struct{ Name, Login, Password string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='director' AND pass<>''`).Scan(&n)
	if n > 0 {
		fail(w, 400, "Директор уже настроен")
		return
	}
	// логин директора можно выбрать свой; не указан — остаётся прежний (по умолчанию «director»)
	login := strings.ToLower(strings.TrimSpace(in.Login))
	if login == "" {
		login = directorLogin()
	}
	if !loginRe.MatchString(login) {
		fail(w, 400, "Логин: от 3 до 30 латинских букв или цифр, без пробелов. Например: director")
		return
	}
	if m := passwordProblem(in.Password, login); m != "" {
		fail(w, 400, m)
		return
	}
	var id int64
	if db.QueryRow(`SELECT id FROM users WHERE role='director' ORDER BY id LIMIT 1`).Scan(&id) != nil {
		res, _ := db.Exec(`INSERT INTO users(login,name,role,created_at) VALUES('director','Директор','director',?)`, nowS())
		id, _ = res.LastInsertId()
	}
	var taken int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE login=? AND id<>?`, login, id).Scan(&taken)
	if taken > 0 {
		fail(w, 400, "Такой логин уже есть у сотрудника, придумай другой")
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Директор"
	}
	db.Exec(`UPDATE users SET login=?, pass=?, name=?, active=1, failed=0, locked_until='' WHERE id=?`, login, hashPass(in.Password), name, id)
	setSession(w, r, id)
	writeJSON(w, map[string]any{"ok": true})
}

func hLogin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Qoldau") != "1" {
		fail(w, 403, "Запрос отклонён")
		return
	}
	var in struct{ Login, Password string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	ip := clientIP(r).String()
	// компьютер — адрес и метка: за вторым роутером у всех компьютеров офиса один адрес
	dev := ip + "|" + pcMark(r)
	if d := max(devLogins.wait(dev), ipLogins.wait(ip)); d > 0 {
		fail(w, 429, waitText(d))
		return
	}
	var id int64
	var pass, locked, role string
	var active, failed int
	// логины хранятся маленькими буквами: «Slnot» и «slnot» — один и тот же логин
	err := db.QueryRow(`SELECT id,pass,active,failed,locked_until,role FROM users WHERE login=?`, strings.ToLower(strings.TrimSpace(in.Login))).Scan(&id, &pass, &active, &failed, &locked, &role)
	if err == nil && role == "pending" {
		loginFail(ip, dev) // попытка всё равно считается: подбирать логины этим нельзя
		fail(w, 400, "Учётка ещё не подтверждена. Когда администратор её подтвердит, он скажет тебе пароль для входа.")
		return
	}
	if err != nil || active != 1 || pass == "" || role == "pending" {
		bcrypt.CompareHashAndPassword(fakeHash(), []byte(in.Password)) // столько же времени, сколько настоящая проверка
		d := "логин: " + trunc(in.Login, 40) + loginFail(ip, dev)
		writeAudit(id, ip, "Неудачный вход", nil, d, false)
		time.Sleep(400 * time.Millisecond)
		fail(w, 400, "Неверный логин или пароль")
		return
	}
	pcKey, acctKey := strconv.FormatInt(id, 10)+"|"+dev, strconv.FormatInt(id, 10) // учётка на этом компьютере: id|адрес|метка
	if fromNet(r) {
		// подбор из интернета закрывает только вход из интернета: директору и учителю в офисе он не мешает
		acctKey += "|net"
	}
	if d := max(pcLogins.wait(pcKey), acctLogins.wait(acctKey)); d > 0 {
		fail(w, 400, "Слишком много неверных паролей. Попробуй через "+strconv.Itoa(int(d.Minutes())+1)+" мин. или попроси администратора поставить новый пароль.")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(pass), []byte(in.Password)) != nil {
		pcLocked, acctLocked := pcLogins.fail(pcKey), acctLogins.fail(acctKey)
		d := "неверный пароль"
		if pcLocked {
			d += ", вход в эту учётку с этого компьютера закрыт на 15 минут"
		}
		if acctLocked {
			d += ", вход в учётку закрыт на 15 минут со всех компьютеров"
		}
		if pcLocked || acctLocked {
			securityAlert(id, ip, in.Login)
		}
		d += loginFail(ip, dev)
		writeAudit(id, ip, "Неудачный вход", nil, d, false)
		time.Sleep(400 * time.Millisecond)
		fail(w, 400, "Неверный логин или пароль")
		return
	}
	pcLogins.reset(pcKey) // вошёл — счёт неверных паролей с этого компьютера с нуля
	setSession(w, r, id)
	if !fullRole(role) {
		if lu, err := loadUser(id); err == nil {
			clockIn(lu) // рабочий день начинается со входа по логину и паролю
		}
	}
	writeAudit(id, clientIP(r).String(), "Вход в программу", nil, "", true)
	writeJSON(w, map[string]any{"ok": true})
}

var loginRe = regexp.MustCompile(`^[a-z0-9._-]{3,30}$`)

// Сотрудник сам создаёт учётку. Войти можно только после подтверждения директором.
func hRegister(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Qoldau") != "1" {
		fail(w, 403, "Запрос отклонён")
		return
	}
	// каждая заявка — тяжёлая проверка пароля: с одного адреса не больше 60 в час (вся команда разом помещается), иначе из сети офиса
	// можно загрузить сервер или забить все места для заявок
	ip := clientIP(r).String()
	if d := ipRegister.wait(ip); d > 0 {
		fail(w, 429, "Слишком много заявок с этого компьютера. Попробуй через "+strconv.Itoa(int(d.Minutes())+1)+" мин.")
		return
	}
	ipRegister.fail(ip)
	var in struct{ Name, Login, Password string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	name := strings.TrimSpace(in.Name)
	login := strings.ToLower(strings.TrimSpace(in.Login))
	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 60 {
		fail(w, 400, "Напиши имя и фамилию")
		return
	}
	if !loginRe.MatchString(login) {
		fail(w, 400, "Логин: от 3 до 30 латинских букв или цифр, без пробелов. Например: aigerim")
		return
	}
	var pending int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='pending'`).Scan(&pending)
	if pending >= 60 {
		fail(w, 400, "Слишком много неподтверждённых заявок. Попроси директора разобрать их.")
		return
	}
	// пароля в заявке нет: пароль для входа ставит администратор, когда одобряет заявку (passEditor)
	if _, err := db.Exec(`INSERT INTO users(login,name,role,pass,active,created_at) VALUES(?,?,'pending','',0,?)`, login, name, nowS()); err != nil {
		fail(w, 400, "Такой логин уже занят, придумай другой")
		return
	}
	writeAudit(0, ip, "Заявка на новую учётку", nil, name+", логин "+login, true)
	log.Printf("Новая заявка на учётку: %s (%s)", login, name)
	writeJSON(w, map[string]any{"ok": true})
}

func hLogout(w http.ResponseWriter, r *http.Request) {
	if u := sessionUser(r); u != nil {
		if u.AsBy != 0 { // директор выходит из учётки сотрудника — возвращается в свою
			loginAsBack(w, r, u)
			return
		}
		writeAudit(u.ID, clientIP(r).String(), "Выход из программы", nil, "", true)
		if !u.IsDirector() {
			stopOvertime(u.ID, now()) // вышел во время переработки — она закончилась
		}
	}
	if k := sessionKey(r); k != "" {
		db.Exec(`DELETE FROM sessions WHERE token=?`, k)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, map[string]any{"ok": true})
}

func hChangePassword(w http.ResponseWriter, r *http.Request, u *User) {
	if u.AsBy != 0 {
		fail(w, 403, "Пароль сотрудника меняется в разделе «Сотрудники» → «Пароль», а не из его учётки")
		return
	}
	if !fullRole(u.Role) {
		fail(w, 403, "Пароль тебе ставит администратор. Забыл пароль или нужен другой — скажи ему")
		return
	}
	var in struct{ Old, New string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if m := checkOwnPassword(r, u, in.Old); m != "" {
		if m == "Пароль неверный" {
			m = "Старый пароль неверный"
		}
		fail(w, 400, m)
		return
	}
	if m := passwordProblem(in.New, u.Login); m != "" {
		fail(w, 400, m)
		return
	}
	if u.MustChange && in.New == in.Old {
		fail(w, 400, "Придумай новый пароль, не временный")
		return
	}
	db.Exec(`UPDATE users SET pass=?, pass_view='', must_change=0 WHERE id=?`, hashPass(in.New), u.ID)
	// вход по старому паролю на других компьютерах и телефонах закрывается
	db.Exec(`DELETE FROM sessions WHERE user_id=? AND token<>?`, u.ID, sessionKey(r))
	writeJSON(w, map[string]any{"ok": true})
}

// hChangeLogin: директор меняет свой логин. Нужен текущий пароль, как при смене пароля.
// Сотрудникам логин не меняем: по нему директор их узнаёт в заявках и при выдаче пароля.
func hChangeLogin(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsDirector() {
		fail(w, 403, "Логин может сменить только директор")
		return
	}
	var in struct{ Login, Password string }
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if m := checkOwnPassword(r, u, in.Password); m != "" {
		fail(w, 400, m)
		return
	}
	login := strings.ToLower(strings.TrimSpace(in.Login))
	if !loginRe.MatchString(login) {
		fail(w, 400, "Логин: от 3 до 30 латинских букв или цифр, без пробелов. Например: director")
		return
	}
	var taken int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE login=? AND id<>?`, login, u.ID).Scan(&taken)
	if taken > 0 {
		fail(w, 400, "Такой логин уже есть у сотрудника, придумай другой")
		return
	}
	db.Exec(`UPDATE users SET login=? WHERE id=?`, login, u.ID)
	writeJSON(w, map[string]any{"ok": true, "login": login})
}

func hMeta(w http.ResponseWriter, r *http.Request, u *User) {
	users := []map[string]any{}
	lb := labels()
	rows, _ := db.Query(`SELECT id,name,role,active,photo_v,deleted FROM users WHERE role<>'pending' ORDER BY id`)
	for rows.Next() {
		var id, photoV int64
		var name, role string
		var active, deleted int
		rows.Scan(&id, &name, &role, &active, &photoV, &deleted)
		// photo: есть фото (profile.go); deleted: учётку удалили — она нужна только для подписей в истории,
		// в списки выбора сотрудников она не попадает
		m := map[string]any{"id": id, "role": role, "active": active == 1, "label": lb[id], "photo": photoV, "deleted": deleted == 1}
		if u.IsDirector() {
			m["name"] = name
		}
		users = append(users, m)
	}
	rows.Close()
	advPending := 0
	if u.IsDirector() {
		db.QueryRow(`SELECT COUNT(*) FROM advances WHERE status='pending'`).Scan(&advPending) // значок у «Аванса» в меню
	}
	upd := "" // вышла новая версия: директор видит кнопку «Обновить» вверху
	if u.IsDirector() {
		upd = setting("update_available")
	}
	writeJSON(w, map[string]any{
		"stages": StageNames, "stageRole": StageRole, "roleStages": map[string][]int{"docs": roleStages("docs"), "apply": roleStages("apply"), "visa": roleStages("visa"), "travel": roleStages("travel"), "study": roleStages("study")}, "roles": RoleNames, "cols": StageCols,
		"slots": Slots, "checks": Checks, "away": AwayKinds, "violations": ViolationNames,
		"users": users, "me": u.Public(), "web": map[string]any{"allow": webAllowList()}, "ny": setting("ny_decor"), "ny_photo": setting("ny_photo"), "ny_edit": nyEditor(u), "pass_edit": passEditor(u), "adv_pending": advPending, "update": upd, "refund_new": refundNewFor(u), "crm": crmRoleOf(u) != "", "leads": (u.IsDirector() || salesRole(u.Role)) && !fromNet(r), "calls_rec": callsRec(u, r),
		"work":   map[string]string{"start": setting("work_start"), "end": setting("work_end"), "lunch_start": setting("lunch_start"), "lunch_end": setting("lunch_end"), "late_after": setting("late_after")},
		"limits": map[string]int{"wc": settingInt("limit_wc"), "brk": settingInt("limit_brk"), "dl_docs": settingInt("dl_docs"), "dl_visa": settingInt("dl_visa"), "dl_travel": settingInt("dl_travel")},
	})
}

// ---------- сотрудники (директор) ----------

func hUsers(w http.ResponseWriter, r *http.Request, u *User) {
	type userRow struct { // директору — ещё почта и телефон из профиля (profile.go)
		*User
		Email    string   `json:"email"`
		Phone    string   `json:"phone"`
		Photo    int64    `json:"photo"`
		App      *appInfo `json:"app,omitempty"`       // какая программа сейчас у сотрудника (clientinfo.go)
		LastSeen string   `json:"last_seen,omitempty"` // когда программа была на связи (presence.go)
		Online   bool     `json:"online"`              // «в сети» прямо сейчас
	}
	var out []userRow
	rows, _ := db.Query(`SELECT id FROM users WHERE deleted=0 ORDER BY id`)
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		x, _ := loadUser(id)
		if x == nil {
			continue
		}
		row := userRow{User: x}
		db.QueryRow(`SELECT email,phone,photo_v,last_seen FROM users WHERE id=?`, id).Scan(&row.Email, &row.Phone, &row.Photo, &row.LastSeen)
		row.App = clientOf(id)
		row.Online = presenceOnline(row.LastSeen)
		out = append(out, row)
	}
	writeJSON(w, out)
}

type userIn struct {
	Login      *string `json:"login"`
	Name       *string `json:"name"`
	Role       *string `json:"role"`
	Active     *bool   `json:"active"`
	Salary     *int    `json:"salary"`
	Bonus      *int    `json:"bonus"`
	Password   *string `json:"password"`
	SeeAll     *bool   `json:"see_all"`     // «Видит всех студентов»: только смотреть
	RopSells   *bool   `json:"rop_sells"`   // РОП тоже продаёт
	TeachWatch *bool   `json:"teach_watch"` // «Контроль учителей»: «Обучение» целиком, только смотреть
	StudEdit   *bool   `json:"stud_edit"`   // доступ к «Студентам»: «Смотреть и менять всех» (вместе с see_all)
	StudMoney  *bool   `json:"stud_money"`  // «Видит сумму договора и оплаты»
	Email      *string `json:"email"`       // почта и телефон сотрудника — их меняют директор и администратор (profile.go)
	Phone      *string `json:"phone"`
}

func hCreateUser(w http.ResponseWriter, r *http.Request, u *User) {
	var in userIn
	if readJSON(r, &in) != nil || in.Login == nil || in.Name == nil || in.Role == nil {
		fail(w, 400, "Заполни логин, имя и роль")
		return
	}
	login := strings.ToLower(strings.TrimSpace(*in.Login))
	if login == "" || strings.ContainsAny(login, " \t") {
		fail(w, 400, "Логин без пробелов, например: aigerim")
		return
	}
	if _, ok := RoleNames[*in.Role]; !ok {
		fail(w, 400, "Неизвестная должность")
		return
	}
	needPass := fullRole(*in.Role) || passEditor(u) // сотруднику без пароля: его поставит администратор
	if needPass && (in.Password == nil || *in.Password == "") {
		fail(w, 400, "Задай пароль")
		return
	}
	if !needPass && in.Password != nil && *in.Password != "" {
		fail(w, 403, "Пароль сотруднику ставит администратор")
		return
	}
	if fullRole(*in.Role) && u.Role != "director" {
		fail(w, 403, "Учётки директора и администраторов заводит только директор")
		return
	}
	if nameTaken(*in.Name, 0) {
		fail(w, 400, nameTakenText)
		return
	}
	res, err := db.Exec(`INSERT INTO users(login,name,role,created_at) VALUES(?,?,?,?)`, login, strings.TrimSpace(*in.Name), *in.Role, nowS())
	if err != nil {
		fail(w, 400, "Такой логин уже есть")
		return
	}
	id, _ := res.LastInsertId()
	r2 := &userIn{Salary: in.Salary, Bonus: in.Bonus, Password: in.Password, SeeAll: in.SeeAll, RopSells: in.RopSells, TeachWatch: in.TeachWatch, StudEdit: in.StudEdit, StudMoney: in.StudMoney}
	if msg := applyUser(id, r2, u); msg != "" {
		fail(w, 400, msg)
		return
	}
	logStudAccess(r, u, nil, id)      // studaccess.go
	assignOrphans(id, *in.Role, u.ID) // студенты этапа без ответственного — новому сотруднику
	writeJSON(w, map[string]any{"id": id})
}

func hUpdateUser(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var in userIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	before, _ := loadUser(id)
	if msg := applyUser(id, &in, u); msg != "" {
		fail(w, 400, msg)
		return
	}
	logStudAccess(r, u, before, id) // studaccess.go
	writeJSON(w, map[string]any{"ok": true})
}

// Неподтверждённая заявка стирается совсем. Учётку сотрудника директор тоже удаляет, но запись не стираем:
// по ней остаются журнал, рабочее время и история студентов. Учётка пропадает из списка, вход закрывается,
// студенты уходят коллеге той же должности, а логин освобождается для новой учётки.
func hDeleteUser(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var role string
	if db.QueryRow(`SELECT role FROM users WHERE id=? AND deleted=0`, id).Scan(&role) != nil {
		fail(w, 404, "Учётка не найдена")
		return
	}
	if id == u.ID || role == "director" {
		fail(w, 400, "Учётку директора удалить нельзя")
		return
	}
	if role == "admin" && u.Role != "director" {
		fail(w, 403, "Учётку администратора удаляет только директор")
		return
	}
	if role == "pending" {
		db.Exec(`DELETE FROM users WHERE id=? AND role='pending'`, id)
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	off := false
	if msg := applyUser(id, &userIn{Active: &off}, u); msg != "" { // отключить и раздать студентов коллегам
		fail(w, 400, msg)
		return
	}
	db.Exec(`UPDATE users SET deleted=1, active=0, pass='', pass_view='', login=login||'~'||id WHERE id=?`, id)
	db.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
	archiveDeletedStaff() // его зарплатная карточка — в архив: пропадает у РОП и в новых месяцах зарплаты
	writeJSON(w, map[string]any{"ok": true})
}

func applyUser(id int64, in *userIn, me *User) string {
	var oldRole, oldLogin string
	var oldActive, deleted int
	if db.QueryRow(`SELECT role,active,deleted,login FROM users WHERE id=?`, id).Scan(&oldRole, &oldActive, &deleted, &oldLogin) != nil {
		return "Учётка не найдена"
	}
	if deleted == 1 {
		return "Учётка удалена: её нельзя изменить. Заведи новую"
	}
	// пароль сотруднику ставит только администратор (passEditor): сам сотрудник свой пароль не меняет
	if in.Password != nil && *in.Password != "" {
		tr := oldRole
		if in.Role != nil {
			tr = *in.Role
		}
		if !fullRole(tr) && !passEditor(me) {
			return "Пароль сотруднику ставит администратор"
		}
	}
	// Учётки директора и администраторов (кроме своей) меняет только директор: администратор не может
	// сменить директору пароль, роль или выключить его, и не может сделать себя или другого директором.
	if me.Role != "director" {
		if id != me.ID && fullRole(oldRole) {
			return "Учётки директора и администраторов меняет только директор"
		}
		if in.Role != nil && *in.Role == "director" {
			return "Сделать директором может только директор"
		}
		if in.Role != nil && *in.Role == "admin" && oldRole != "admin" {
			return "Сделать администратором может только директор"
		}
	}
	// почта и телефон: проверка до первой записи, чтобы ошибка не оставила изменение наполовину
	var email, phone string
	db.QueryRow(`SELECT email,phone FROM users WHERE id=?`, id).Scan(&email, &phone)
	if in.Email != nil {
		email = strings.TrimSpace(*in.Email)
	}
	if in.Phone != nil {
		phone = strings.TrimSpace(*in.Phone)
	}
	if in.Email != nil || in.Phone != nil {
		if m := contactProblem(email, phone); m != "" {
			return m
		}
	}
	var oldName string
	db.QueryRow(`SELECT name FROM users WHERE id=?`, id).Scan(&oldName)
	newName := oldName
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		newName = strings.TrimSpace(*in.Name)
	}
	activating := (oldRole == "pending" || oldActive == 0) && in.Active != nil && *in.Active
	if (normName(newName) != normName(oldName) || activating) && nameTaken(newName, id) {
		return nameTakenText
	}
	defer func() {
		var role string
		var active int
		if db.QueryRow(`SELECT role,active FROM users WHERE id=?`, id).Scan(&role, &active) != nil {
			return
		}
		// новая должность ведёт те же этапы (бывший «Вылет и сопровождение» → «Виза и вылет») — студенты остаются у него
		if oldActive == 1 && (active == 0 || role != oldRole && !stagesCovered(oldRole, role)) {
			reassignFrom(id, me.ID)
		}
		if active == 1 && (oldActive == 0 || role != oldRole) {
			assignOrphans(id, role, me.ID)
		}
	}()
	if in.Email != nil || in.Phone != nil {
		db.Exec(`UPDATE users SET email=?, phone=? WHERE id=?`, email, phone, id)
	}
	if newName != oldName {
		db.Exec(`UPDATE users SET name=? WHERE id=?`, newName, id)
		crmRenameManager(oldName, newName) // в CRM сделки привязаны к имени (crmrename.go)
	}
	if in.Login != nil {
		l := strings.ToLower(strings.TrimSpace(*in.Login))
		if l == "" || strings.ContainsAny(l, " \t") {
			return "Логин без пробелов"
		}
		if _, err := db.Exec(`UPDATE users SET login=? WHERE id=?`, l, id); err != nil {
			return "Такой логин уже есть"
		}
	}
	if in.Role != nil {
		if _, ok := RoleNames[*in.Role]; !ok {
			return "Неизвестная должность"
		}
		var cur string
		db.QueryRow(`SELECT role FROM users WHERE id=?`, id).Scan(&cur)
		if cur == "pending" {
			// подтверждение заявки: должность назначена — учётка включается
			db.Exec(`UPDATE users SET active=1 WHERE id=?`, id)
			db.Exec(`UPDATE users SET pass='', pass_view='' WHERE id=?`, id) // пароль для входа — от администратора (ниже или потом «Новый пароль»)
		}
		if id == me.ID && *in.Role != me.Role {
			// директор может стать администратором, только если в программе есть другой директор
			var others int
			db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='director' AND active=1 AND deleted=0 AND pass<>'' AND id<>?`, id).Scan(&others)
			if !(me.Role == "director" && *in.Role == "admin" && others > 0) {
				if me.Role == "director" && *in.Role == "admin" {
					return "Сначала заведи учётку нового директора (с паролем), потом смени себе роль на «Администратор»: без директора программа останется без хозяина"
				}
				return "Нельзя сменить роль самому себе"
			}
		}
		db.Exec(`UPDATE users SET role=? WHERE id=?`, *in.Role, id)
		if fullRole(*in.Role) {
			db.Exec(`UPDATE users SET pass_view='' WHERE id=?`, id) // пароли директора и администратора не показываются
		}
	}
	if in.Active != nil {
		if id == me.ID && !*in.Active {
			return "Нельзя отключить самого себя"
		}
		var cur string
		db.QueryRow(`SELECT role FROM users WHERE id=?`, id).Scan(&cur)
		if cur == "pending" && *in.Active && (in.Role == nil || *in.Role == "pending") {
			return "Сначала выбери должность"
		}
		a := 0
		if *in.Active {
			a = 1
		}
		db.Exec(`UPDATE users SET active=? WHERE id=?`, a, id)
		if a == 0 {
			db.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		}
	}
	if in.SeeAll != nil {
		db.Exec(`UPDATE users SET see_all=? WHERE id=?`, b2i(*in.SeeAll), id)
	}
	if in.RopSells != nil {
		db.Exec(`UPDATE users SET rop_sells=? WHERE id=?`, b2i(*in.RopSells), id)
	}
	if in.TeachWatch != nil {
		db.Exec(`UPDATE users SET teach_watch=? WHERE id=?`, b2i(*in.TeachWatch), id)
	}
	if in.StudEdit != nil {
		db.Exec(`UPDATE users SET stud_edit=? WHERE id=?`, b2i(*in.StudEdit), id)
	}
	if in.SeeAll != nil && !*in.SeeAll {
		db.Exec(`UPDATE users SET stud_edit=0 WHERE id=?`, id) // «менять всех» — только вместе с «смотреть всех»
	}
	if in.StudMoney != nil {
		db.Exec(`UPDATE users SET stud_money=? WHERE id=?`, b2i(*in.StudMoney), id)
	}
	if in.Salary != nil && *in.Salary >= 0 {
		db.Exec(`UPDATE users SET salary=? WHERE id=?`, *in.Salary, id)
	}
	if in.Bonus != nil && *in.Bonus >= 0 {
		db.Exec(`UPDATE users SET bonus=? WHERE id=?`, *in.Bonus, id)
	}
	if in.Password != nil && *in.Password != "" {
		login := oldLogin
		if in.Login != nil {
			login = *in.Login
		}
		if m := passwordProblem(*in.Password, login); m != "" {
			return m
		}
		db.Exec(`UPDATE users SET pass=?, pass_view=?, failed=0, locked_until='' WHERE id=?`, hashPass(*in.Password), passViewFor(id, *in.Password, me), id)
		loginUnlock(id)
		if id != me.ID {
			db.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		}
	}
	return ""
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// archiveDeletedStaff: зарплатные карточки удалённых сотрудников уходят в архив с этого месяца.
// В зарплате этого месяца человек остаётся, если ему уже что-то начислено или выплачено; прошлые
// месяцы не меняются. Запускается при удалении и в фоне (для тех, кого удалили до этой версии).
func archiveDeletedStaff() int {
	res, err := db.Exec(`UPDATE sp_staff SET archived_from=? WHERE archived_from='' AND user_id IN (SELECT id FROM users WHERE deleted=1)`, todayS()[:7])
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return int(n)
}

// securityAlert: учётку пытаются открыть подбором пароля (5 неверных подряд, вход закрыт на 15 минут).
// Администратору (или директору) приходит сообщение. Оно служебное: сам владелец учётки его не видит,
// поэтому тот, кто подбирает пароль, не узнаёт, что его заметили.
func securityAlert(uid int64, ip, login string) {
	to, _ := bugReportTo(uid)
	if to == 0 {
		return
	}
	body := fmt.Sprintf("⚠️ Защита Qoldau: к учётке «%s» 5 раз подряд ввели неверный пароль (компьютер %s, %s). Вход в неё закрыт на 15 минут. "+
		"Если это не сам сотрудник ошибся — спросите его и посмотрите «Журнал».", trunc(login, 40), ip, now().Format("15:04"))
	db.Exec(`INSERT INTO messages(room,sender_id,recipient_id,body,important,created_at,sys) VALUES('dm',?,?,?,1,?,1)`, uid, to, body, nowS())
}

// passEditor: кто ставит и сбрасывает пароли сотрудникам. Сами сотрудники свой пароль не меняют,
// поэтому администратор всегда знает их пароли (в базе всё равно хранится только отпечаток bcrypt).
// Администратор; директор — только если в программе нет работающего администратора.
func passEditor(u *User) bool {
	if u == nil || u.AsBy != 0 {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	if u.Role != "director" {
		return false
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='admin' AND active=1 AND deleted=0 AND pass<>''`).Scan(&n)
	return n == 0
}
