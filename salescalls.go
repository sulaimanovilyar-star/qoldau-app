package main

// Записи звонков отдела продаж (Илияр, 19.12.2026). Программа на компьютере продажника сама записывает звонок из
// WhatsApp (wacalls_windows.go), страница отдаёт готовый файл сюда. Файл шифруется тем же ключом, что и документы.
//
// Кто слушает: продажник — только свои разговоры (кнопкой «Слушать» в чате, отдельного раздела у него нет);
// руководитель — разговоры своего отдела; директор и администратор — все. Лид передали другому — записи остаются
// у того, кто говорил. Каждое прослушивание руководителем и директором пишется в журнал.
//
// Записи лежат отдельно от документов (папку выбирает директор) и в часовые резервные копии не входят: их много.
// Сами они не удаляются, удалить может только директор.

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func init() {
	DefaultSettings["calls_on"], DefaultSettings["calls_dir"] = "1", ""
	schema = append(schema,
		`CREATE TABLE IF NOT EXISTS sale_calls(
			id INTEGER PRIMARY KEY AUTOINCREMENT, uid TEXT NOT NULL UNIQUE, user_id INTEGER NOT NULL, dept_id INTEGER NOT NULL DEFAULT 0,
			phone TEXT NOT NULL DEFAULT '', sure INTEGER NOT NULL DEFAULT 0, started_at TEXT NOT NULL, sec INTEGER NOT NULL, mic INTEGER NOT NULL DEFAULT 0, far INTEGER NOT NULL DEFAULT 0,
			file TEXT NOT NULL, size INTEGER NOT NULL, mime TEXT NOT NULL, msg_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS sale_calls_user ON sale_calls(user_id,started_at)`,
		`CREATE INDEX IF NOT EXISTS sale_calls_dept ON sale_calls(dept_id,started_at)`,
	)
}

const callMax = 150 << 20 // больше 6 часов разговора

var (
	callUIDRe = regexp.MustCompile(`^[0-9a-f]{16,64}$`)
	callMsgRe = regexp.MustCompile(`^[\w@.:\-]{3,160}$`) // номер сообщения WhatsApp
)

// isMP3: начало файла как у MP3 — метка ID3 или кадр MPEG.
func isMP3(b []byte) bool {
	return len(b) > 3 && (string(b[:3]) == "ID3" || b[0] == 0xFF && b[1]&0xE6 == 0xE2)
}

// callsRec: записывать ли звонки этого человека. Под учёткой сотрудника и из дома — нет.
func callsOn() bool { return setting("calls_on") == "1" }

func callsRec(u *User, r *http.Request) bool {
	return salesRole(u.Role) && u.AsBy == 0 && !fromNet(r) && callsOn()
}

func callsDir() string {
	if d := setting("calls_dir"); d != "" {
		return d
	}
	return filepath.Join(dataDir, "calls")
}

// callPhone: телефон из программы; не телефон — пусто.
func callPhone(s string) string {
	if d := digitsKZ(s); len(d) >= 10 && len(d) <= 15 {
		return d
	}
	return ""
}

// POST /api/my/calls?uid=&at=&sec=&mic=&far=&phone=&sure=: запись звонка (тело — MP3 или WAV). uid придумывает программа:
// если ответ потерялся и она шлёт запись ещё раз, второй копии не будет.
// sure=1 — продажник сам нажал «позвонить» в чате этого телефона; иначе телефон — предположение (например, позвонили ему).
func hMyCallAdd(w http.ResponseWriter, r *http.Request, u *User) {
	if !salesRole(u.Role) || u.AsBy != 0 {
		fail(w, 403, "Записи звонков — только у отдела продаж")
		return
	}
	q := r.URL.Query()
	uid := q.Get("uid")
	at, _ := strconv.ParseInt(q.Get("at"), 10, 64)
	num := func(k string, top int) int { n, _ := strconv.Atoi(q.Get(k)); return max(0, min(top, n)) }
	start := time.UnixMilli(at).In(now().Location())
	if !callUIDRe.MatchString(uid) || start.After(now().Add(10*time.Minute)) || start.Before(now().AddDate(0, 0, -60)) {
		fail(w, 400, "Неверные данные")
		return
	}
	var id, owner int64
	if db.QueryRow(`SELECT id,user_id FROM sale_calls WHERE uid=?`, uid).Scan(&id, &owner) == nil {
		if owner != u.ID {
			fail(w, 400, "Неверные данные")
			return
		}
		writeJSON(w, map[string]any{"id": id})
		return
	}
	if fileKey == nil {
		fail(w, 500, "Файлы сейчас не сохраняются: "+keyErr)
		return
	}
	dir := filepath.Join(callsDir(), start.Format("2006-01"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail(w, 500, "Папка для записей недоступна. Скажи директору")
		return
	}
	if free, ok := diskFree(dir); ok && free-max(0, r.ContentLength) < diskReserve {
		fail(w, 507, "На диске для записей почти не осталось места. Скажи директору")
		return
	}
	body := http.MaxBytesReader(w, r.Body, callMax)
	head := make([]byte, 16)
	n, _ := io.ReadFull(body, head)
	head = head[:n]
	mt := ""
	switch {
	case isMP3(head):
		mt = "audio/mpeg"
	case n >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		mt = "audio/wav"
	default:
		fail(w, 400, "Это не запись звонка")
		return
	}
	rb := make([]byte, 12)
	rand.Read(rb)
	full := filepath.Join(dir, hex.EncodeToString(rb)+".qcall")
	f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		fail(w, 500, "Запись не сохранилась на диск")
		return
	}
	size := int64(n)
	ew, err := newEncWriter(f)
	if err == nil {
		ew.Write(head)
		var c int64
		c, err = io.Copy(ew, body)
		size += c
		if cerr := ew.Close(); err == nil {
			err = cerr
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		var dept int64
		db.QueryRow(`SELECT IFNULL(dept_id,0) FROM sp_staff WHERE user_id=?`, u.ID).Scan(&dept)
		var res sql.Result
		res, err = db.Exec(`INSERT INTO sale_calls(uid,user_id,dept_id,phone,sure,started_at,sec,mic,far,file,size,mime,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			uid, u.ID, dept, callPhone(q.Get("phone")), num("sure", 1), start.Format(tsLayout), num("sec", 24*3600), num("mic", 100), num("far", 100), full, size, mt, nowS())
		if err == nil {
			id, _ = res.LastInsertId()
		}
	}
	if err != nil {
		os.Remove(full)
		if db.QueryRow(`SELECT id FROM sale_calls WHERE uid=? AND user_id=?`, uid, u.ID).Scan(&id) == nil { // та же запись пришла дважды сразу
			writeJSON(w, map[string]any{"id": id})
			return
		}
		fail(w, 400, "Запись не загрузилась. Программа попробует ещё раз")
		return
	}
	auditDetail(r, fmt.Sprintf("%s, %d:%02d", start.Format("02.01 15:04"), num("sec", 24*3600)/60, num("sec", 24*3600)%60))
	writeJSON(w, map[string]any{"id": id})
}

// GET /api/my/calls: свои записи за 60 дней — по ним программа ставит «Слушать» в чат.
func hMyCalls(w http.ResponseWriter, r *http.Request, u *User) {
	if !salesRole(u.Role) {
		fail(w, 403, "Записи звонков — только у отдела продаж")
		return
	}
	rows, err := db.Query(`SELECT id,phone,sure,started_at,sec,msg_id FROM sale_calls WHERE user_id=? AND started_at>=? ORDER BY id DESC LIMIT 3000`, u.ID, now().AddDate(0, 0, -60).Format(tsLayout))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, sec int64
		var phone, at, msg string
		var sure bool
		rows.Scan(&id, &phone, &sure, &at, &sec, &msg)
		t := parseTS(at)
		out = append(out, map[string]any{"id": id, "phone": phone, "sure": sure, "at": at, "from": t.UnixMilli(), "to": t.Add(time.Duration(sec) * time.Second).UnixMilli(), "sec": sec, "msg": msg})
	}
	writeJSON(w, out)
}

// POST /api/my/calls/{id}/match {msg, phone}: программа нашла в чате сообщение об этом звонке. Номер сообщения
// запоминаем — в другой день кнопка встанет на то же место; телефон чата точнее того, что был известен при звонке.
func hMyCallMatch(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Msg   string `json:"msg"`
		Phone string `json:"phone"`
	}
	if readJSON(r, &in) != nil || !callMsgRe.MatchString(in.Msg) {
		fail(w, 400, "Неверные данные")
		return
	}
	if !salesRole(u.Role) || u.AsBy != 0 {
		fail(w, 403, "Записи звонков — только у отдела продаж")
		return
	}
	res, err := db.Exec(`UPDATE sale_calls SET msg_id=?,phone=CASE WHEN ?<>'' THEN ? ELSE phone END WHERE id=? AND user_id=? AND msg_id=''`,
		in.Msg, callPhone(in.Phone), callPhone(in.Phone), pathID(r), u.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	n, _ := res.RowsAffected()
	writeJSON(w, map[string]any{"ok": n > 0})
}

type saleCall struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Seller string `json:"seller"`
	Phone  string `json:"phone"`
	Name   string `json:"name"`
	Status string `json:"status"`
	At     string `json:"at"`
	Sec    int64  `json:"sec"`
	Mic    int    `json:"mic"` // сколько процентов времени слышно продажника
	Far    int    `json:"far"` // и клиента
}

// GET /api/calls?dept=&seller=&from=&to=&q=&offset=: «Разговоры» — руководителю свой отдел, директору все.
func hSaleCalls(w http.ResponseWriter, r *http.Request, u *User) {
	depts := slScope(w, u)
	if depts == nil {
		return
	}
	q := r.URL.Query()
	num := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return max(0, n) }
	var ids []string
	for _, d := range depts {
		if want := num("dept"); want == 0 || d.ID == want {
			ids = append(ids, strconv.FormatInt(d.ID, 10))
		}
	}
	where, args := `c.dept_id IN (`+strings.Join(ids, ",")+`)`, []any{}
	if u.IsDirector() && num("dept") == 0 {
		where = `1=1` // и те, у кого отдела не было
	}
	for k, op := range map[string]string{"from": ">=", "to": "<"} {
		if d, err := time.ParseInLocation(dayLayout, q.Get(k), now().Location()); err == nil {
			if k == "to" {
				d = d.AddDate(0, 0, 1)
			}
			where += ` AND c.started_at` + op + `?`
			args = append(args, d.Format(tsLayout))
		}
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		cond := `instr(IFNULL(l.name_lc,''),?)>0`
		args = append(args, strings.ToLower(s))
		if d := onlyDigits(s); len(d) >= 3 {
			if len(d) > 10 && d[0] == '8' {
				d = "7" + d[1:]
			}
			cond += ` OR c.phone LIKE ?`
			args = append(args, "%"+d+"%")
		}
		where += ` AND (` + cond + `)`
	}
	const from = ` FROM sale_calls c LEFT JOIN users u ON u.id=c.user_id LEFT JOIN sale_leads l ON l.phone=c.phone AND c.phone<>'' WHERE `
	rows, err := db.Query(`SELECT c.user_id,IFNULL(u.name,'?'),COUNT(*),SUM(c.sec)`+from+where+` GROUP BY c.user_id ORDER BY u.name COLLATE NOCASE`, args...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	sellers, total := []map[string]any{}, 0
	for rows.Next() {
		var id, sec int64
		var name string
		var n int
		rows.Scan(&id, &name, &n, &sec)
		sellers = append(sellers, map[string]any{"id": id, "name": name, "count": n, "sec": sec})
		if s := num("seller"); s == 0 || s == id {
			total += n
		}
	}
	rows.Close()
	if s := num("seller"); s != 0 {
		where += ` AND c.user_id=?`
		args = append(args, s)
	}
	rows, err = db.Query(`SELECT c.id,c.user_id,IFNULL(u.name,'?'),c.phone,IFNULL(l.name,''),IFNULL(CASE WHEN l.opened_at='' THEN 'new' ELSE l.status END,''),c.started_at,c.sec,c.mic,c.far`+
		from+where+` ORDER BY c.started_at DESC,c.id DESC LIMIT ? OFFSET ?`, append(args, slPage, num("offset"))...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	list := []*saleCall{}
	for rows.Next() {
		c := &saleCall{}
		rows.Scan(&c.ID, &c.UserID, &c.Seller, &c.Phone, &c.Name, &c.Status, &c.At, &c.Sec, &c.Mic, &c.Far)
		c.Phone = fmtPhoneKZ(c.Phone)
		list = append(list, c)
	}
	out := map[string]any{"rows": list, "total": total, "sellers": sellers, "statuses": slStatusList(), "depts": depts, "all": u.IsDirector(), "on": setting("calls_on") == "1"}
	if u.IsDirector() {
		var size sql.NullInt64
		db.QueryRow(`SELECT SUM(size) FROM sale_calls`).Scan(&size)
		dir := callsDir()
		os.MkdirAll(dir, 0o700)
		free, _ := diskFree(dir)
		out["dir"], out["size"], out["free"] = dir, size.Int64, free
	}
	writeJSON(w, out)
}

// callFor: запись, которую человеку можно слушать; nil — ответ с ошибкой уже отправлен.
func callFor(w http.ResponseWriter, r *http.Request, u *User) (file, mt, what string, own bool, ok bool) {
	var user, dept int64
	var name, phone, at string
	err := db.QueryRow(`SELECT c.user_id,c.dept_id,c.file,c.mime,IFNULL(u.name,'?'),c.phone,c.started_at FROM sale_calls c LEFT JOIN users u ON u.id=c.user_id WHERE c.id=?`, pathID(r)).
		Scan(&user, &dept, &file, &mt, &name, &phone, &at)
	own = salesRole(u.Role) && user == u.ID
	if err == nil && !own && !u.IsDirector() {
		if u.Role != "rop" {
			err = sql.ErrNoRows
		} else if depts, e := slDeptsOf(u); e != nil || slFind(depts, dept) == nil {
			err = sql.ErrNoRows
		}
	}
	if err != nil {
		fail(w, 404, "Запись не найдена")
		return
	}
	return file, mt, name + ", " + fmtPhoneKZ(phone) + ", " + parseTS(at).Format("02.01.2006 15:04"), own, true
}

// GET /api/calls/{id}/audio: слушать. Только внутри программы: ссылкой как файл не открывается.
func hSaleCallAudio(w http.ResponseWriter, r *http.Request, u *User) {
	file, mt, what, own, ok := callFor(w, r, u)
	if !ok {
		return
	}
	if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "audio" && d != "video" && d != "empty" {
		fail(w, 403, "Разговор можно слушать только внутри программы")
		return
	}
	rs, _, closer, err := openDoc(file)
	if err != nil {
		fail(w, 404, "Файл записи не найден на диске")
		return
	}
	defer closer.Close()
	if rng := r.Header.Get("Range"); !own && (rng == "" || strings.HasPrefix(rng, "bytes=0-")) {
		writeAudit(u.ID, clientIP(r).String(), "Слушал разговор", nil, what, true)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", mt)
	w.Header().Set("Content-Disposition", "inline")
	http.ServeContent(w, r, "", time.Time{}, rs)
}

// DELETE /api/calls/{id}: только директор и администратор.
func hSaleCallDelete(w http.ResponseWriter, r *http.Request, u *User) {
	file, _, what, _, ok := callFor(w, r, u)
	if !ok {
		return
	}
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		fail(w, 500, "Файл записи не удалился: "+err.Error())
		return
	}
	db.Exec(`DELETE FROM sale_calls WHERE id=?`, pathID(r))
	auditDetail(r, what)
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/calls/settings {on, dir}: записывать ли звонки и в какую папку сервера. Старые записи остаются, где были.
func hSaleCallSettings(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		On  *bool   `json:"on"`
		Dir *string `json:"dir"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if in.Dir != nil {
		d := strings.TrimSpace(*in.Dir)
		if d != "" {
			d = filepath.Clean(d)
			if !filepath.IsAbs(d) || strings.HasPrefix(d, `\\`) || filepath.Dir(d) == d {
				fail(w, 400, `Напиши папку на диске сервера целиком, например E:\Qoldau-zapisi`)
				return
			}
			if os.MkdirAll(d, 0o700) != nil {
				fail(w, 400, "Такую папку создать не получилось. Проверь букву диска")
				return
			}
			t := filepath.Join(d, "qoldau-proverka.tmp")
			if os.WriteFile(t, []byte("ok"), 0o600) != nil {
				fail(w, 400, "В эту папку программа не может писать. Выбери другую")
				return
			}
			os.Remove(t)
		}
		setSetting("calls_dir", d)
	}
	if in.On != nil {
		setSetting("calls_on", strconv.Itoa(b2i(*in.On)))
	}
	auditDetail(r, fmt.Sprintf("запись: %v, папка: %s", setting("calls_on") == "1", callsDir()))
	writeJSON(w, map[string]any{"ok": true})
}
