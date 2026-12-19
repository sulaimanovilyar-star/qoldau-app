package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Раздел «Сообщения» (перенос из Бугмашины): личная переписка двоих и общий чат, где пишут все
// активные учётки (отдел исполнения, продажники, директор, администратор). Всё остаётся внутри Qoldau:
// ни почты, ни Telegram, ни WhatsApp. Сотрудник видит только свои переписки и общий чат; директор
// и администратор видят и чужие переписки (только читают). Удалить сообщение может директор, а автор —
// своё в течение 15 минут. Файлы — только PDF, фото и видео: лежат зашифрованными, сотрудник смотрит
// их внутри программы с водяным знаком и не может скачать.
//
// Что исправлено по сравнению с Бугмашиной: там директор не видел переписку сотрудников, получатель
// мог исправить в базе чужое сообщение, а файлы скачивались по ссылке.

const msgPage = 80
const maxAttach = 100 << 20 // 100 МБ на файл

type Msg struct {
	ID        int64       `json:"id"`
	Room      string      `json:"room"`
	SenderID  *int64      `json:"sender_id"`
	Sender    string      `json:"sender"`
	Recipient string      `json:"recipient"`
	RecvID    *int64      `json:"recipient_id"`
	Body      string      `json:"body"`
	Important bool        `json:"important"`
	ReadAt    string      `json:"read_at"`
	CreatedAt string      `json:"created_at"`
	Deleted   bool        `json:"deleted"`
	DeletedBy string      `json:"deleted_by"`
	Mine      bool        `json:"mine"`
	CanDelete bool        `json:"can_delete"`
	Imported  bool        `json:"imported"`
	Files     []attachRef `json:"files"`
}

const msgCols = `id,room,sender_id,sender_name,recipient_id,recipient_name,body,important,read_at,created_at,deleted_at,deleted_by,ext_id<>''`

func loadMsgs(u *User, where string, args ...any) ([]*Msg, error) {
	rows, err := db.Query(`SELECT `+msgCols+` FROM messages WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lb := chatNames(u)
	out := []*Msg{}
	for rows.Next() {
		m := &Msg{}
		var s, rcp, delBy sql.NullInt64
		var delAt string
		if err := rows.Scan(&m.ID, &m.Room, &s, &m.Sender, &rcp, &m.Recipient, &m.Body, &m.Important, &m.ReadAt, &m.CreatedAt, &delAt, &delBy, &m.Imported); err != nil {
			return nil, err
		}
		if s.Valid {
			m.SenderID = &s.Int64
			if l := lb[s.Int64]; l != "" {
				m.Sender = l
			}
		}
		if rcp.Valid {
			m.RecvID = &rcp.Int64
			if l := lb[rcp.Int64]; l != "" {
				m.Recipient = l
			}
		}
		if m.Sender == "" {
			m.Sender = "сотрудник"
		}
		m.Mine = eqID(m.SenderID, u.ID)
		m.Deleted = delAt != ""
		if m.Deleted {
			m.Body = ""
			if delBy.Valid {
				m.DeletedBy = lb[delBy.Int64]
			}
		}
		m.CanDelete = !m.Deleted && (u.IsDirector() || (m.Mine && now().Sub(parseTS(m.CreatedAt)) < 15*time.Minute))
		m.Files = []attachRef{}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, m := range out {
		if !m.Deleted {
			m.Files = attachmentsOf("msg", m.ID)
		}
	}
	return out, nil
}

// page: сообщения по условию, новые снизу; before — для «показать раньше».
func msgPageOf(u *User, r *http.Request, where string, args ...any) ([]*Msg, bool, error) {
	if b, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64); b > 0 {
		where += ` AND id<?`
		args = append(args, b)
	}
	l, err := loadMsgs(u, where+` ORDER BY id DESC LIMIT ?`, append(args, msgPage+1)...)
	if err != nil {
		return nil, false, err
	}
	more := len(l) > msgPage
	if more {
		l = l[:msgPage]
	}
	for i, j := 0, len(l)-1; i < j; i, j = i+1, j-1 {
		l[i], l[j] = l[j], l[i]
	}
	return l, more, nil
}

type chatContact struct {
	ID       int64  `json:"id"`
	Label    string `json:"label"`
	Name     string `json:"name,omitempty"` // ФИО — крупно в списке, должность под ним; пусто — видна только должность (chatNames)
	Role     string `json:"role"`
	Unread   int    `json:"unread"`
	LastAt   string `json:"last_at"`
	LastText string `json:"last_text"`
}

type chatPair struct {
	A      string `json:"a"` // id учётки или «~имя» для перенесённых без учётки
	B      string `json:"b"`
	ALabel string `json:"a_label"`
	BLabel string `json:"b_label"`
	Count  int    `json:"count"`
	LastAt string `json:"last_at"`
}

func lastLine(body string, files int, deleted bool) string {
	switch {
	case deleted:
		return "сообщение удалено"
	case body != "":
		return trunc(strings.Join(strings.Fields(body), " "), 80)
	case files > 0:
		return "файл"
	}
	return ""
}

// chatNames: как подписан человек в «Сообщениях» — ФИО, должность отдельно (Iliyar, 2026-12-19). Кому чьё имя видно,
// не меняется: директору — все, сотруднику — если на должности несколько человек; иначе для него остаётся должность.
func chatNames(u *User) map[int64]string {
	out := labels()
	rows, err := db.Query(`SELECT id,name FROM users`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		rows.Scan(&id, &name)
		if name != "" && (u.IsDirector() || strings.HasSuffix(out[id], " ("+name+")")) {
			out[id] = name
		}
	}
	return out
}

// GET /api/chats: собеседники, непрочитанное, общий чат; директору — ещё и переписки сотрудников.
func hChats(w http.ResponseWriter, r *http.Request, u *User) {
	lb, who := labels(), chatNames(u)
	contacts := []*chatContact{}
	byID := map[int64]*chatContact{}
	rows, err := db.Query(`SELECT id,name,role FROM users WHERE active=1 AND deleted=0 AND role<>'pending' AND pass<>'' AND id<>? ORDER BY CASE role WHEN 'director' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, name`, u.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		c := &chatContact{}
		var name string
		rows.Scan(&c.ID, &name, &c.Role)
		c.Label = lb[c.ID]
		if who[c.ID] == name {
			c.Name = name
		}
		contacts = append(contacts, c)
		byID[c.ID] = c
	}
	rows.Close()
	// последнее сообщение и непрочитанные по каждому собеседнику
	rows, err = db.Query(`SELECT CASE WHEN sender_id=? THEN recipient_id ELSE sender_id END AS peer, MAX(id),
		COALESCE(SUM(recipient_id=? AND read_at='' AND deleted_at=''),0)
		FROM messages WHERE room='dm' AND (sender_id=? OR recipient_id=?) AND NOT (sys=1 AND sender_id=?) GROUP BY peer`, u.ID, u.ID, u.ID, u.ID, u.ID)
	if err == nil {
		type last struct {
			peer, id int64
			unread   int
		}
		var ls []last
		for rows.Next() {
			var x last
			var peer sql.NullInt64
			rows.Scan(&peer, &x.id, &x.unread)
			x.peer = peer.Int64
			ls = append(ls, x)
		}
		rows.Close()
		for _, x := range ls {
			c := byID[x.peer]
			if c == nil {
				continue // уволенный сотрудник: переписку видит директор в «Переписках сотрудников»
			}
			c.Unread = x.unread
			var body, delAt string
			var files int
			db.QueryRow(`SELECT body,created_at,deleted_at,(SELECT COUNT(*) FROM attachments WHERE owner_kind='msg' AND owner_id=messages.id) FROM messages WHERE id=?`, x.id).Scan(&body, &c.LastAt, &delAt, &files)
			c.LastText = lastLine(body, files, delAt != "")
		}
	}
	// общий чат
	all := map[string]any{"unread": chatUnread(u)}
	var lid int64
	var lbody, lat, ldel string
	var lsender sql.NullInt64
	if db.QueryRow(`SELECT id,sender_id,body,created_at,deleted_at FROM messages WHERE room='all' ORDER BY id DESC LIMIT 1`).Scan(&lid, &lsender, &lbody, &lat, &ldel) == nil {
		var files int
		db.QueryRow(`SELECT COUNT(*) FROM attachments WHERE owner_kind='msg' AND owner_id=?`, lid).Scan(&files)
		all["last_at"] = lat
		all["last_text"] = who[lsender.Int64] + ": " + lastLine(lbody, files, ldel != "")
	}
	out := map[string]any{"me": u.ID, "contacts": contacts, "all": all}
	if u.IsDirector() {
		out["pairs"] = chatPairs(u, who)
	}
	writeJSON(w, out)
}

func pairKey(id sql.NullInt64, name string) string {
	if id.Valid {
		return strconv.FormatInt(id.Int64, 10)
	}
	return "~" + name
}

// chatPairs: директору — переписки, в которых он сам не участвует.
func chatPairs(u *User, lb map[int64]string) []*chatPair {
	out := []*chatPair{}
	rows, err := db.Query(`SELECT sender_id,sender_name,recipient_id,recipient_name,COUNT(*),MAX(created_at) FROM messages
		WHERE room='dm' AND sys=0 AND IFNULL(sender_id,0)<>? AND IFNULL(recipient_id,0)<>? GROUP BY sender_id,sender_name,recipient_id,recipient_name`, u.ID, u.ID)
	if err != nil {
		return out
	}
	defer rows.Close()
	byKey := map[string]*chatPair{}
	for rows.Next() {
		var s, rc sql.NullInt64
		var sn, rn, at string
		var n int
		rows.Scan(&s, &sn, &rc, &rn, &n, &at)
		a, b := pairKey(s, sn), pairKey(rc, rn)
		al, bl := sn, rn
		if s.Valid && lb[s.Int64] != "" {
			al = lb[s.Int64]
		}
		if rc.Valid && lb[rc.Int64] != "" {
			bl = lb[rc.Int64]
		}
		if a > b {
			a, b, al, bl = b, a, bl, al
		}
		k := a + "|" + b
		p := byKey[k]
		if p == nil {
			p = &chatPair{A: a, B: b, ALabel: al, BLabel: bl}
			byKey[k] = p
			out = append(out, p)
		}
		p.Count += n
		if at > p.LastAt {
			p.LastAt = at
		}
	}
	// свежие переписки сверху
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].LastAt > out[j-1].LastAt; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// pairCond: условие SQL для одной стороны переписки по ключу (id или «~имя»).
func pairCond(col, key string) (string, any, bool) {
	if strings.HasPrefix(key, "~") {
		return col + `_id IS NULL AND ` + col + `_name=?`, key[1:], true
	}
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil || id <= 0 {
		return "", nil, false
	}
	return col + `_id=?`, id, true
}

func chatUnread(u *User) int {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM messages WHERE room='all' AND id>? AND IFNULL(sender_id,0)<>? AND deleted_at=''`, readMark(u.ID, "chat"), u.ID).Scan(&n)
	return n
}

func dmUnread(u *User) int {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM messages WHERE room='dm' AND recipient_id=? AND read_at='' AND deleted_at=''`, u.ID).Scan(&n)
	return n
}

// GET /api/chats/all: общий чат. Открыл — прочитал.
func hChatAll(w http.ResponseWriter, r *http.Request, u *User) {
	l, more, err := msgPageOf(u, r, `room='all'`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if r.URL.Query().Get("before") == "" {
		var last int64
		db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM messages WHERE room='all'`).Scan(&last)
		setReadMark(u.ID, "chat", last)
	}
	writeJSON(w, map[string]any{"rows": l, "more": more})
}

// GET /api/chats/dm/{uid}: моя переписка с этим человеком. Входящие становятся прочитанными.
func hChatDM(w http.ResponseWriter, r *http.Request, u *User) {
	peer := pathID(r)
	if peer == u.ID {
		fail(w, 400, "Это ты")
		return
	}
	// своё служебное «зашёл в твою учётку» отправитель не видит: он сам ничего не писал
	l, more, err := msgPageOf(u, r, `room='dm' AND NOT (sys=1 AND sender_id=?) AND ((sender_id=? AND recipient_id=?) OR (sender_id=? AND recipient_id=?))`, u.ID, u.ID, peer, peer, u.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	db.Exec(`UPDATE messages SET read_at=? WHERE room='dm' AND recipient_id=? AND sender_id=? AND read_at=''`, nowS(), u.ID, peer)
	writeJSON(w, map[string]any{"rows": l, "more": more})
}

// DELETE /api/chats/dm/{id}: директор удаляет всю свою переписку с сотрудником — у обоих, вместе с файлами.
func hDeleteChatDM(w http.ResponseWriter, r *http.Request, u *User) {
	peer := pathID(r)
	n := deleteMsgs(`room='dm' AND ((sender_id=? AND recipient_id=?) OR (sender_id=? AND recipient_id=?))`, u.ID, peer, peer, u.ID)
	writeJSON(w, map[string]any{"ok": true, "deleted": n})
}

// DELETE /api/chats/pair?a=&b=: директор удаляет переписку двух сотрудников (это пишется в журнал).
func hDeleteChatPair(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	ca, va, ok1 := pairCond("sender", q.Get("a"))
	cb, vb, ok2 := pairCond("recipient", q.Get("b"))
	ca2, va2, ok3 := pairCond("sender", q.Get("b"))
	cb2, vb2, ok4 := pairCond("recipient", q.Get("a"))
	if !ok1 || !ok2 || !ok3 || !ok4 {
		fail(w, 400, "Неверная переписка")
		return
	}
	n := deleteMsgs(`room='dm' AND ((`+ca+` AND `+cb+`) OR (`+ca2+` AND `+cb2+`))`, va, vb, va2, vb2)
	writeJSON(w, map[string]any{"ok": true, "deleted": n})
}

// deleteMsgs стирает сообщения насовсем (вместе с фото, видео и голосовыми) и говорит, сколько стёрто.
func deleteMsgs(where string, args ...any) int {
	rows, err := db.Query(`SELECT id FROM messages WHERE `+where, args...)
	if err != nil {
		return 0
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		removeAttachments("msg", id)
	}
	db.Exec(`DELETE FROM messages WHERE `+where, args...)
	return len(ids)
}

// GET /api/chats/pair?a=&b=: директор читает переписку двух сотрудников (это пишется в журнал).
func hChatPair(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	ca, va, ok1 := pairCond("sender", q.Get("a"))
	cb, vb, ok2 := pairCond("recipient", q.Get("b"))
	ca2, va2, ok3 := pairCond("sender", q.Get("b"))
	cb2, vb2, ok4 := pairCond("recipient", q.Get("a"))
	if !ok1 || !ok2 || !ok3 || !ok4 {
		fail(w, 400, "Неверная переписка")
		return
	}
	l, more, err := msgPageOf(u, r, `room='dm' AND sys=0 AND ((`+ca+` AND `+cb+`) OR (`+ca2+` AND `+cb2+`))`, va, vb, va2, vb2)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"rows": l, "more": more})
}

type msgIn struct {
	Body      string  `json:"body"`
	Important bool    `json:"important"`
	Files     []int64 `json:"files"`
}

func sendMsg(w http.ResponseWriter, r *http.Request, u *User, room string, to *int64) {
	var in msgIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	body := trunc(strings.TrimSpace(in.Body), 5000)
	if body == "" && len(in.Files) == 0 {
		fail(w, 400, "Напиши сообщение или прикрепи файл")
		return
	}
	if in.Important && !u.IsDirector() {
		in.Important = false // «важное» (красное) отправляет только директор
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	var toV any
	if to != nil {
		toV = *to
	}
	res, err := tx.Exec(`INSERT INTO messages(room,sender_id,recipient_id,body,important,created_at) VALUES(?,?,?,?,?,?)`, room, u.ID, toV, body, b2i(in.Important), nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	if e := bindAttachments(tx, u, "msg", id, in.Files); e != "" {
		fail(w, 400, e)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if room == "all" {
		setReadMark(u.ID, "chat", id)
	}
	writeJSON(w, map[string]any{"id": id})
}

func hSendAll(w http.ResponseWriter, r *http.Request, u *User) { sendMsg(w, r, u, "all", nil) }

func hSendDM(w http.ResponseWriter, r *http.Request, u *User) {
	to := pathID(r)
	if to == u.ID || !activeUser(to) {
		fail(w, 400, "Этому человеку написать нельзя: учётка выключена или удалена")
		return
	}
	sendMsg(w, r, u, "dm", &to)
}

// DELETE /api/messages/{id}: директор — любое; автор — своё в течение 15 минут.
// Текст и файлы удаляются насовсем, на месте сообщения остаётся «Сообщение удалено».
func hDeleteMsg(w http.ResponseWriter, r *http.Request, u *User) {
	l, err := loadMsgs(u, `id=?`, pathID(r))
	if err != nil || len(l) == 0 {
		fail(w, 404, "Сообщение не найдено")
		return
	}
	m := l[0]
	if !u.IsDirector() && m.Room == "dm" && !m.Mine && !eqID(m.RecvID, u.ID) {
		fail(w, 404, "Сообщение не найдено")
		return
	}
	if !m.CanDelete {
		fail(w, 403, "Удалить сообщение может директор, а автор — только в первые 15 минут")
		return
	}
	removeAttachments("msg", m.ID)
	db.Exec(`UPDATE messages SET body='', deleted_at=?, deleted_by=? WHERE id=?`, nowS(), u.ID, m.ID)
	writeJSON(w, map[string]any{"ok": true})
}

// commsAuditDetail: подробность для журнала — кому написано или чья переписка открыта.
func commsAuditDetail(r *http.Request) string {
	lb := labels()
	name := func(key string) string {
		if strings.HasPrefix(key, "~") {
			return key[1:]
		}
		id, _ := strconv.ParseInt(key, 10, 64)
		return lb[id]
	}
	if r.Pattern == "GET /api/chats/pair" || r.Pattern == "DELETE /api/chats/pair" {
		return name(r.URL.Query().Get("a")) + " ↔ " + name(r.URL.Query().Get("b"))
	}
	if r.Pattern == "DELETE /api/chats/dm/{id}" {
		return "с кем: " + lb[pathID(r)]
	}
	return "кому: " + lb[pathID(r)]
}

// ---------- значки и уведомления ----------

// GET /api/inbox?tl=&ml=&fp=&fc=: числа для значков в меню и новое для всплывающих уведомлений.
// tl, ml, fp, fc — последние номера событий, которые окно уже показало (без них — первый запрос, без уведомлений).
func hInbox(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	num := func(k string) int64 {
		n, err := strconv.ParseInt(q.Get(k), 10, 64)
		if err != nil {
			return -1 // первый запрос окна: без уведомлений о старом
		}
		return n
	}
	tl, tEvents := taskEvents(u, num("tl"))
	ml, mEvents := msgLatest(u, num("ml"))
	fp, fc, fEvents := feedLatest(u, num("fp"), num("fc"))
	tc := taskCounts(u)
	writeJSON(w, map[string]any{
		"tasks": tc, "msg_unread": dmUnread(u) + chatUnread(u), "dm_unread": dmUnread(u), "chat_unread": chatUnread(u), "feed_new": feedNew(u), "leads": slBadge(u), "leads_mine": slMineNew(u),
		"tl": tl, "ml": ml, "fp": fp, "fc": fc,
		"task_events": tEvents, "msg_events": mEvents, "feed_events": fEvents,
	})
}

// msgLatest: новые входящие сообщения (мне лично и в общий чат) после after.
func msgLatest(u *User, after int64) (int64, []map[string]any) {
	var last int64
	db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM messages WHERE IFNULL(sender_id,0)<>? AND (room='all' OR recipient_id=?)`, u.ID, u.ID).Scan(&last)
	out := []map[string]any{}
	if after < 0 || last <= after {
		return last, out
	}
	l, err := loadMsgs(u, `IFNULL(sender_id,0)<>? AND (room='all' OR recipient_id=?) AND id>? AND deleted_at='' ORDER BY id LIMIT 5`, u.ID, u.ID, after)
	if err != nil {
		return last, out
	}
	for _, m := range l {
		out = append(out, map[string]any{"room": m.Room, "from": m.Sender, "from_id": m.SenderID, "text": lastLine(m.Body, len(m.Files), false), "important": m.Important})
	}
	return last, out
}

// ---------- файлы в сообщениях и ленте ----------

type attachRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Kind string `json:"kind"` // image, pdf, video
}

func attachmentsOf(kind string, id int64) []attachRef {
	out := []attachRef{}
	rows, err := db.Query(`SELECT id,orig_name,size,mime FROM attachments WHERE owner_kind=? AND owner_id=? ORDER BY id`, kind, id)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a attachRef
		var mt string
		rows.Scan(&a.ID, &a.Name, &a.Size, &mt)
		a.Kind = docKind(mt)
		out = append(out, a)
	}
	return out
}

// bindAttachments привязывает загруженные пользователем файлы к сообщению или записи.
func bindAttachments(tx *sql.Tx, u *User, kind string, id int64, files []int64) string {
	if len(files) > 10 {
		return "Не больше 10 файлов за раз"
	}
	for _, f := range files {
		res, err := tx.Exec(`UPDATE attachments SET owner_kind=?, owner_id=? WHERE id=? AND uploaded_by=? AND owner_kind=''`, kind, id, f, u.ID)
		if err != nil {
			return err.Error()
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "Файл не найден. Прикрепи его ещё раз"
		}
	}
	return ""
}

func removeAttachments(kind string, id int64) {
	rows, err := db.Query(`SELECT path FROM attachments WHERE owner_kind=? AND owner_id=?`, kind, id)
	if err != nil {
		return
	}
	var paths []string
	for rows.Next() {
		var p string
		rows.Scan(&p)
		paths = append(paths, p)
	}
	rows.Close()
	for _, p := range paths {
		os.Remove(filepath.Join(filesDir, filepath.FromSlash(p)))
	}
	db.Exec(`DELETE FROM attachments WHERE owner_kind=? AND owner_id=?`, kind, id)
}

// cleanOrphanAttachments: файлы, которые загрузили, но так и не отправили (старше суток).
func cleanOrphanAttachments() {
	rows, err := db.Query(`SELECT id,path FROM attachments WHERE owner_kind='' AND uploaded_at<?`, now().Add(-24*time.Hour).Format(tsLayout))
	if err != nil {
		return
	}
	type x struct {
		id   int64
		path string
	}
	var l []x
	for rows.Next() {
		var a x
		rows.Scan(&a.id, &a.path)
		l = append(l, a)
	}
	rows.Close()
	for _, a := range l {
		os.Remove(filepath.Join(filesDir, filepath.FromSlash(a.path)))
		db.Exec(`DELETE FROM attachments WHERE id=?`, a.id)
	}
}

// POST /api/attachments (multipart, поле file): файл для сообщения или записи в ленте.
// Сразу шифруется на диске; привязывается к сообщению, когда его отправят.
func hUploadAttachment(w http.ResponseWriter, r *http.Request, u *User) {
	cleanOrphanAttachments()
	if !roomFor(w, r.ContentLength) {
		return
	}
	if fileKey == nil {
		fail(w, 500, "Файлы сейчас не сохраняются: "+keyErr)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAttach+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		fail(w, 400, "Файл не получен")
		return
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(w, 400, "Ошибка загрузки (файл больше 100 МБ?)")
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			continue
		}
		orig := trunc(filepath.Base(strings.ReplaceAll(part.FileName(), `\`, "/")), 200)
		ext := safeExt(orig)
		if !allowedExt[ext] {
			fail(w, 400, "Можно прикрепить только PDF, фото (JPG, PNG) и видео (MP4): они открываются внутри программы")
			return
		}
		rb := make([]byte, 8)
		rand.Read(rb)
		rel := filepath.Join("chat", now().Format("2006-01"), hex.EncodeToString(rb)+ext)
		full := filepath.Join(filesDir, rel)
		os.MkdirAll(filepath.Dir(full), 0o755)
		f, err := os.Create(full)
		if err != nil {
			fail(w, 500, "Не удалось сохранить файл на диск")
			return
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(part, head)
		head = head[:n]
		var size int64
		ew, err := newEncWriter(f)
		if err == nil {
			ew.Write(head)
			size, err = io.Copy(ew, io.LimitReader(part, maxAttach))
			if cerr := ew.Close(); err == nil {
				err = cerr
			}
		}
		f.Close()
		size += int64(n)
		if err == nil && size > maxAttach {
			err = io.ErrShortWrite
		}
		if err != nil || size == 0 {
			os.Remove(full)
			fail(w, 400, "Файл не загрузился (пустой или больше 100 МБ). Попробуй ещё раз")
			return
		}
		mt := mime.TypeByExtension(ext)
		if mt == "" {
			mt = http.DetectContentType(head)
		}
		res, err := db.Exec(`INSERT INTO attachments(orig_name,path,size,mime,uploaded_by,uploaded_at) VALUES(?,?,?,?,?,?)`, orig, filepath.ToSlash(rel), size, mt, u.ID, nowS())
		if err != nil {
			os.Remove(full)
			fail(w, 500, err.Error())
			return
		}
		id, _ := res.LastInsertId()
		writeJSON(w, attachRef{ID: id, Name: orig, Size: size, Kind: docKind(mt)})
		return
	}
	fail(w, 400, "Файл не получен")
}

// canSeeAttachment: файл виден тому, кто видит сообщение или запись, к которой он прикреплён.
func canSeeAttachment(u *User, kind string, owner sql.NullInt64, by int64) bool {
	switch kind {
	case "":
		return by == u.ID // ещё не отправлен
	case "msg":
		var room string
		var s, rc sql.NullInt64
		var del string
		if db.QueryRow(`SELECT room,sender_id,recipient_id,deleted_at FROM messages WHERE id=?`, owner.Int64).Scan(&room, &s, &rc, &del) != nil || del != "" {
			return false
		}
		return room == "all" || u.IsDirector() || (s.Valid && s.Int64 == u.ID) || (rc.Valid && rc.Int64 == u.ID)
	case "partner": // фото и видео программы («Вузы-партнёры»): директор, администратор и отдел продаж (partners.go)
		return seesPartners(u)
	case "expense": // чек расхода видит только директор
		return u.IsDirector()
	case "clcontract", "clreceipt": // договор и чеки клиента продажника (salesclients.go)
		return canSeeClientFile(u, owner.Int64)
	case "payreceipt": // фото чека к оплате по сделке
		return canSeePayReceipt(u, owner.Int64, by)
	case "post":
		cond, args := feedVisible(u)
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM feed_posts p WHERE p.id=? AND `+cond, append([]any{owner.Int64}, args...)...).Scan(&n)
		return n > 0
	}
	return false
}

// GET /api/attachments/{id}: посмотреть файл. Правила те же, что у документов студента (hDownload):
// директор может скачать (?dl=1), сотрудник только смотрит внутри программы, фото — с водяным знаком.
func hAttachment(w http.ResponseWriter, r *http.Request, u *User) {
	var kind, orig, path, mt string
	var owner sql.NullInt64
	var by int64
	if db.QueryRow(`SELECT owner_kind,owner_id,orig_name,path,mime,uploaded_by FROM attachments WHERE id=?`, pathID(r)).Scan(&kind, &owner, &orig, &path, &mt, &by) != nil ||
		!canSeeAttachment(u, kind, owner, by) {
		fail(w, 404, "Файл не найден")
		return
	}
	full := filepath.Join(filesDir, filepath.FromSlash(path))
	if _, err := os.Stat(full); err != nil {
		fail(w, 404, "Файл пропал с диска. Восстановите его из резервной копии.")
		return
	}
	rs, size, closer, err := openDoc(full)
	if err != nil {
		if keyErr != "" {
			fail(w, 500, "Файлы не открываются: "+keyErr)
		} else {
			fail(w, 500, "Не удалось открыть файл: "+err.Error())
		}
		return
	}
	defer closer.Close()
	k := docKind(mt)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	if u.IsDirector() {
		disp := "inline"
		if r.URL.Query().Get("dl") != "" || k == "other" {
			disp = "attachment"
		}
		ct := mt
		if disp == "attachment" {
			ct = "application/octet-stream"
		}
		if k == "pdf" && disp == "inline" {
			w.Header().Del("Content-Security-Policy")
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", disp+"; filename*=UTF-8''"+url.PathEscape(orig))
		http.ServeContent(w, r, "", time.Time{}, rs)
		return
	}
	dest := r.Header.Get("Sec-Fetch-Dest")
	switch k {
	case "image":
		if size > 80<<20 {
			fail(w, 413, "Фото слишком большое для просмотра")
			return
		}
		b, err := readAllLimit(rs, size)
		if err == nil && kind == "partner" { // фото вуза показывают клиенту — без знака с именем сотрудника
			w.Header().Set("Content-Type", mt)
			w.Header().Set("Content-Disposition", "inline")
			w.Write(b)
			return
		}
		if err == nil {
			b, err = watermarkImage(b, wmText(u, r))
		}
		if err != nil {
			fail(w, 500, "Не удалось открыть фото: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Disposition", "inline")
		w.Write(b)
	case "pdf":
		if dest != "empty" {
			fail(w, 403, "Файлы открываются только внутри программы")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "inline")
		http.ServeContent(w, r, "", time.Time{}, rs)
	case "video":
		if dest != "video" && dest != "audio" && dest != "empty" { // audio — голосовые в чате
			fail(w, 403, "Видео открывается только внутри программы")
			return
		}
		w.Header().Set("Content-Type", mt)
		w.Header().Set("Content-Disposition", "inline")
		http.ServeContent(w, r, "", time.Time{}, rs)
	default:
		fail(w, 403, "Этот формат не открывается в программе")
	}
}
