package main

// Учётки всем сотрудникам из Бугмашины («Сотрудники» → «Учётки из Бугмашины»).
//
// Сотрудники Бугмашины уже лежат в Qoldau карточками «Зарплаты продаж» (sp_staff с ext_id, перенос
// salespay_import.go). У кого карточка без учётки, директор одним окном:
//   - создаёт учётку: логин по имени, пароль придумывает программа, должность и оклад — из Бугмашины;
//     сотрудник свой пароль не меняет: этот пароль и есть его пароль, его знает администратор (passEditor);
//   - или привязывает карточку к учётке, которую сотрудник уже завёл сам (ФИО в Qoldau написано иначе,
//     поэтому привязка не сработала сама: «Тестовой» и «Тестов»). Тогда его старые сделки видны в «Моих продажах».
// Пароли видны директору один раз, в ответе на создание: в базе хранится только их хэш.

import (
	"crypto/rand"
	"database/sql"
	"math/big"
	"net/http"
	"strconv"
	"strings"
)

var translit = map[rune]string{
	'а': "a", 'ә': "a", 'б': "b", 'в': "v", 'г': "g", 'ғ': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z",
	'и': "i", 'і': "i", 'й': "y", 'к': "k", 'қ': "k", 'л': "l", 'м': "m", 'н': "n", 'ң': "n", 'о': "o", 'ө': "o",
	'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ұ': "u", 'ү': "u", 'ф': "f", 'х': "kh", 'һ': "h", 'ц': "ts",
	'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

func latin(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteString(translit[r])
		}
	}
	return b.String()
}

// suggestLogin: «Тестов Ерлан Қайратұлы» → erlan.testov (имя.фамилия); занятый — с цифрой.
func suggestLogin(name string, taken map[string]bool) string {
	w := strings.Fields(name)
	base := ""
	switch {
	case len(w) >= 2:
		base = latin(w[1]) + "." + latin(w[0])
	case len(w) == 1:
		base = latin(w[0])
	}
	if len(base) > 26 {
		base = base[:26]
	}
	if len(base) < 3 {
		base = "user" + base
	}
	login := base
	for i := 2; taken[login]; i++ {
		login = base + strconv.Itoa(i)
	}
	taken[login] = true
	return login
}

// tempPassword: 8 знаков без похожих букв и цифр (0/o, 1/l).
func tempPassword() string {
	const abc = "abcdefghijkmnpqrstuvwxyz23456789"
	b := make([]byte, 8)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(abc))))
		b[i] = abc[n.Int64()]
	}
	return string(b)
}

// roleFromPosition: должность в Бугмашине → должность в Qoldau; "" — пусть выберет директор.
func roleFromPosition(p string) string {
	p = strings.ToLower(p)
	switch {
	case strings.Contains(p, "руководитель") && strings.Contains(p, "продаж"):
		return "rop"
	case strings.Contains(p, "продаж") || strings.Contains(p, "консультант") || strings.Contains(p, "стажер") || strings.Contains(p, "стажёр"):
		return "sales"
	case strings.Contains(p, "учител") || strings.Contains(p, "обучени"):
		return "teacher"
	case strings.Contains(p, "маркетолог") || strings.Contains(p, "seo") || strings.Contains(p, "smm"):
		return "marketing"
	}
	return ""
}

// nameWords: слова ФИО маленькими буквами, казахские буквы — как русские (Үсенұлы = Усенулы).
func nameWords(s string) []string {
	r := strings.NewReplacer("ә", "а", "ғ", "г", "қ", "к", "ң", "н", "ө", "о", "ұ", "у", "ү", "у", "һ", "х", "і", "и", "ё", "е")
	return strings.Fields(r.Replace(strings.ToLower(s)))
}

// sameName: похоже ли ФИО. Слово совпадает, если равно или одно начинается с другого (Тестов — Тестовой, от 4 букв).
// Похоже — когда совпали хотя бы два слова (имя и фамилия в любом порядке).
func sameName(a, b string) bool {
	wa, wb := nameWords(a), nameWords(b)
	used := map[int]bool{}
	n := 0
	for _, x := range wa {
		for j, y := range wb {
			if used[j] {
				continue
			}
			short, long := x, y
			if len([]rune(short)) > len([]rune(long)) {
				short, long = long, short
			}
			if x == y || (len([]rune(short)) >= 4 && strings.HasPrefix(long, short)) {
				used[j] = true
				n++
				break
			}
		}
	}
	return n >= 2 || (n == 1 && len(wa) == 1 && len(wb) == 1)
}

type bmCard struct {
	StaffID   int64  `json:"staff_id"`
	Name      string `json:"name"`
	Position  string `json:"position"`
	Salary    int64  `json:"salary"`
	Role      string `json:"role"`       // предложенная должность ("" — выбрать)
	Login     string `json:"login"`      // предложенный логин
	MatchID   int64  `json:"match_id"`   // похоже, учётка уже есть
	MatchName string `json:"match_name"` // её ФИО
}

type bmAccount struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func takenLogins() map[string]bool {
	taken := map[string]bool{}
	rows, err := db.Query(`SELECT login FROM users`)
	if err != nil {
		return taken
	}
	defer rows.Close()
	for rows.Next() {
		var l string
		rows.Scan(&l)
		taken[l] = true
	}
	return taken
}

// GET /api/users/bm — карточки из Бугмашины без учётки и учётки без карточки из Бугмашины.
func hBmUsers(w http.ResponseWriter, r *http.Request, u *User) {
	accounts := []bmAccount{}
	rows, err := db.Query(`SELECT u.id,u.name,u.role FROM users u WHERE u.deleted=0 AND u.role<>'pending'
		AND NOT EXISTS(SELECT 1 FROM sp_staff s WHERE s.user_id=u.id AND s.ext_id<>'') ORDER BY u.name`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var a bmAccount
		rows.Scan(&a.ID, &a.Name, &a.Role)
		accounts = append(accounts, a)
	}
	rows.Close()
	cards := []bmCard{}
	rows, err = db.Query(`SELECT id,name,position,salary FROM sp_staff WHERE ext_id<>'' AND user_id IS NULL AND archived_from='' ORDER BY name`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var c bmCard
		rows.Scan(&c.StaffID, &c.Name, &c.Position, &c.Salary)
		cards = append(cards, c)
	}
	rows.Close()
	taken := takenLogins()
	for i := range cards {
		c := &cards[i]
		c.Role = roleFromPosition(c.Position)
		c.Login = suggestLogin(c.Name, taken)
		var hits []bmAccount
		for _, a := range accounts {
			if sameName(c.Name, a.Name) {
				hits = append(hits, a)
			}
		}
		if len(hits) == 1 {
			c.MatchID, c.MatchName = hits[0].ID, hits[0].Name
		}
	}
	writeJSON(w, map[string]any{"cards": cards, "accounts": accounts, "roles": RoleNames})
}

type bmUserIn struct {
	StaffID int64  `json:"staff_id"`
	Action  string `json:"action"` // create | link
	Role    string `json:"role"`
	Login   string `json:"login"`
	UserID  int64  `json:"user_id"`
}

type bmCreated struct {
	Name     string `json:"name"`
	Login    string `json:"login"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type bmFailed struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// POST /api/users/bm {items:[...]} — создать учётки и привязать карточки.
func hBmUsersApply(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Items []bmUserIn `json:"items"`
	}
	if readJSON(r, &in) != nil || len(in.Items) == 0 || len(in.Items) > 300 {
		fail(w, 400, "Выбери, кому создать учётку")
		return
	}
	created, linked, archived, failed := []bmCreated{}, []string{}, []string{}, []bmFailed{}
	for _, it := range in.Items {
		var name string
		var ext string
		var uid sql.NullInt64
		if db.QueryRow(`SELECT name,ext_id,user_id FROM sp_staff WHERE id=?`, it.StaffID).Scan(&name, &ext, &uid) != nil || ext == "" {
			failed = append(failed, bmFailed{"карточка " + strconv.FormatInt(it.StaffID, 10), "не найдена"})
			continue
		}
		if uid.Valid {
			failed = append(failed, bmFailed{name, "у этой карточки уже есть учётка"})
			continue
		}
		switch it.Action {
		case "link":
			if m := linkBmCard(it.StaffID, it.UserID); m != "" {
				failed = append(failed, bmFailed{name, m})
			} else {
				linked = append(linked, name)
			}
		case "archive":
			// человека больше нет: карточка уходит в архив с этого месяца (история и выплаченное остаются)
			db.Exec(`UPDATE sp_staff SET archived_from=? WHERE id=? AND user_id IS NULL AND archived_from=''`, todayS()[:7], it.StaffID)
			archived = append(archived, name)
		case "create":
			c, m := createBmUser(it, name, u)
			if m != "" {
				failed = append(failed, bmFailed{name, m})
			} else {
				created = append(created, c)
			}
		default:
			failed = append(failed, bmFailed{name, "непонятно, что сделать"})
		}
	}
	if len(archived) > 0 {
		auditDetail(r, "в архив: "+strings.Join(archived, ", "))
	}
	writeJSON(w, map[string]any{"created": created, "linked": linked, "archived": archived, "failed": failed})
}

func createBmUser(it bmUserIn, name string, me *User) (bmCreated, string) {
	if _, ok := RoleNames[it.Role]; !ok || fullRole(it.Role) {
		return bmCreated{}, "выбери должность"
	}
	login := strings.ToLower(strings.TrimSpace(it.Login))
	if !loginRe.MatchString(login) {
		return bmCreated{}, "логин: 3–30 латинских букв, цифр, точка, дефис"
	}
	var salary int
	db.QueryRow(`SELECT salary FROM sp_staff WHERE id=?`, it.StaffID).Scan(&salary)
	res, err := db.Exec(`INSERT INTO users(login,name,role,created_at) VALUES(?,?,?,?)`, login, strings.TrimSpace(name), it.Role, nowS())
	if err != nil {
		return bmCreated{}, "логин " + login + " уже занят"
	}
	id, _ := res.LastInsertId()
	pass := tempPassword()
	if m := applyUser(id, &userIn{Salary: &salary, Password: &pass}, me); m != "" {
		db.Exec(`DELETE FROM users WHERE id=?`, id)
		return bmCreated{}, m
	}
	if fullRole(it.Role) { // сотрудник свой пароль не меняет: временный пароль и есть его пароль (знает администратор)
		db.Exec(`UPDATE users SET must_change=1 WHERE id=?`, id)
	}
	assignOrphans(id, it.Role, me.ID)
	if _, err := db.Exec(`UPDATE sp_staff SET user_id=?, updated_at=? WHERE id=? AND user_id IS NULL`, id, nowS(), it.StaffID); err != nil {
		return bmCreated{}, err.Error()
	}
	writeAudit(me.ID, "", "Учётка из Бугмашины", nil, name+" → "+login, true)
	return bmCreated{Name: name, Login: login, Password: pass, Role: it.Role}, ""
}

// linkBmCard привязывает карточку из Бугмашины к учётке, которую сотрудник завёл сам.
// Его пустая карточка «Зарплаты продаж» (создана при регистрации) убирается, её сделки переходят на старую.
func linkBmCard(staffID, userID int64) string {
	var deleted int
	if db.QueryRow(`SELECT deleted FROM users WHERE id=?`, userID).Scan(&deleted) != nil || deleted == 1 {
		return "учётка не найдена"
	}
	tx, err := db.Begin()
	if err != nil {
		return err.Error()
	}
	defer tx.Rollback()
	var nid int64
	var next string
	switch err := tx.QueryRow(`SELECT id,ext_id FROM sp_staff WHERE user_id=?`, userID).Scan(&nid, &next); {
	case err == sql.ErrNoRows:
	case err != nil:
		return err.Error()
	case next != "":
		return "эта учётка уже привязана к другой карточке из Бугмашины"
	default:
		var n int
		tx.QueryRow(`SELECT (SELECT COUNT(*) FROM sp_entries WHERE staff_id=?)+(SELECT COUNT(*) FROM sp_items WHERE staff_id=?)+(SELECT COUNT(*) FROM sp_payouts WHERE staff_id=?)`, nid, nid, nid).Scan(&n)
		if n > 0 {
			return "у новой карточки уже есть начисления или выплаты: привяжи вручную в «Зарплата продаж → Сотрудники»"
		}
		if _, err := tx.Exec(`UPDATE deals SET staff_id=? WHERE staff_id=?`, staffID, nid); err != nil {
			return err.Error()
		}
		if _, err := tx.Exec(`DELETE FROM sp_staff WHERE id=?`, nid); err != nil {
			return err.Error()
		}
	}
	if _, err := tx.Exec(`UPDATE sp_staff SET user_id=?, updated_at=? WHERE id=? AND user_id IS NULL`, userID, nowS(), staffID); err != nil {
		return err.Error()
	}
	if err := tx.Commit(); err != nil {
		return err.Error()
	}
	return ""
}
