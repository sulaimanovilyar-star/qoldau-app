package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// Раздел «Лента» (перенос из Бугмашины): объявления директора, записи сотрудников с комментариями,
// отметками «нравится» и упоминанием коллег, и события цепочки (студента передали на следующий этап).
// Важное объявление директора сотрудник подтверждает кнопкой «Ознакомлен», а директор видит, кто ещё нет.
// Событие о студенте видят только те, кто с ним работал (и директор): имена студентов не расходятся по офису.
// Файлы в записях — только PDF, фото и видео, лежат зашифрованными и смотрятся без скачивания.

const feedPage = 30

type FeedPost struct {
	ID        int64          `json:"id"`
	Kind      string         `json:"kind"` // post или event
	AuthorID  *int64         `json:"author_id"`
	Author    string         `json:"author"`
	Body      string         `json:"body"`
	Important bool           `json:"important"`
	Pinned    bool           `json:"pinned"`
	Mentions  []userRef      `json:"mentions"`
	StudentID *int64         `json:"student_id"`
	Student   string         `json:"student"`
	CanOpen   bool           `json:"can_open"`
	Repost    *FeedPost      `json:"repost,omitempty"`
	CreatedAt string         `json:"created_at"`
	Likes     int            `json:"likes"`
	Liked     bool           `json:"liked"`
	LikedBy   []string       `json:"liked_by"`
	Reactions []*Reaction    `json:"reactions"` // реакции по видам
	MyReact   string         `json:"my_reaction"`
	Comments  []*FeedComment `json:"comments"`
	Files     []attachRef    `json:"files"`
	Acked     bool           `json:"acked"`      // я подтвердил «Ознакомлен»
	AckYes    []string       `json:"ack_yes"`    // директору: кто ознакомился
	AckNo     []string       `json:"ack_no"`     // директору: кто ещё нет
	CanDelete bool           `json:"can_delete"` // автор или директор
	Imported  bool           `json:"imported"`   // перенесено из Бугмашины
	Audience  bool           `json:"limited"`    // видна не всем
	repostOf  sql.NullInt64  `json:"-"`
	audience  string         `json:"-"`
	mentions  string         `json:"-"`
}

type FeedComment struct {
	ID        int64     `json:"id"`
	ParentID  *int64    `json:"parent_id"`
	AuthorID  *int64    `json:"author_id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	Mentions  []userRef `json:"mentions"`
	CreatedAt string    `json:"created_at"`
	CanDelete bool      `json:"can_delete"`
}

type userRef struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
}

// feedVisible: условие SQL «запись видна пользователю» (p — feed_posts).
func feedVisible(u *User) (string, []any) {
	if u.IsDirector() {
		return "1=1", nil
	}
	return `(p.audience='' OR EXISTS (SELECT 1 FROM json_each(p.audience) WHERE value=?))`, []any{u.ID}
}

func idList(s string) []int64 {
	var ids []int64
	json.Unmarshal([]byte(s), &ids)
	return ids
}

func idJSON(ids []int64) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

// cleanMentions оставляет только живые учётки, без повторов.
func cleanMentions(ids []int64, me int64) []int64 {
	out, seen := []int64{}, map[int64]bool{}
	for _, id := range ids {
		if id == me || seen[id] || !activeUser(id) {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= 30 {
			break
		}
	}
	return out
}

const feedCols = `p.id,p.kind,p.author_id,p.author_name,p.body,p.important,p.pinned,p.mentions,p.audience,p.student_id,COALESCE(s.name,''),p.repost_of,p.created_at,p.ext_id<>''`

func scanPosts(u *User, rows *sql.Rows, lb map[int64]string) ([]*FeedPost, error) {
	defer rows.Close()
	out := []*FeedPost{}
	for rows.Next() {
		p := &FeedPost{}
		var author, sid sql.NullInt64
		var authorName string
		if err := rows.Scan(&p.ID, &p.Kind, &author, &authorName, &p.Body, &p.Important, &p.Pinned, &p.mentions, &p.audience, &sid, &p.Student, &p.repostOf, &p.CreatedAt, &p.Imported); err != nil {
			return nil, err
		}
		p.Author = authorName
		if author.Valid {
			p.AuthorID = &author.Int64
			if l := lb[author.Int64]; l != "" {
				p.Author = l
			}
		}
		if p.Author == "" {
			if p.Kind == "event" {
				p.Author = "Qoldau"
			} else {
				p.Author = "сотрудник"
			}
		}
		if sid.Valid {
			p.StudentID = &sid.Int64
		}
		p.Audience = p.audience != ""
		p.CanDelete = u.IsDirector() || (p.Kind == "post" && eqID(p.AuthorID, u.ID))
		p.Mentions = userRefs(idList(p.mentions), lb)
		p.Comments, p.Files, p.LikedBy, p.AckYes, p.AckNo = []*FeedComment{}, []attachRef{}, []string{}, nil, nil
		out = append(out, p)
	}
	return out, rows.Err()
}

func userRefs(ids []int64, lb map[int64]string) []userRef {
	out := []userRef{}
	for _, id := range ids {
		out = append(out, userRef{id, lb[id]})
	}
	return out
}

// fillPosts добавляет комментарии, отметки, файлы, подтверждения и цитату репоста.
func fillPosts(u *User, list []*FeedPost, lb map[int64]string) {
	if len(list) == 0 {
		return
	}
	ids := make([]string, len(list))
	byID := map[int64]*FeedPost{}
	for i, p := range list {
		ids[i] = strconv.FormatInt(p.ID, 10)
		byID[p.ID] = p
	}
	in := strings.Join(ids, ",") // только числа из базы
	if rows, err := db.Query(`SELECT id,post_id,parent_id,author_id,author_name,body,mentions,created_at FROM feed_comments WHERE post_id IN (` + in + `) ORDER BY id`); err == nil {
		for rows.Next() {
			c := &FeedComment{}
			var pid int64
			var parent, author sql.NullInt64
			var ment string
			rows.Scan(&c.ID, &pid, &parent, &author, &c.Author, &c.Body, &ment, &c.CreatedAt)
			if parent.Valid {
				c.ParentID = &parent.Int64
			}
			if author.Valid {
				c.AuthorID = &author.Int64
				if l := lb[author.Int64]; l != "" {
					c.Author = l
				}
			}
			if c.Author == "" {
				c.Author = "сотрудник"
			}
			c.Mentions = userRefs(idList(ment), lb)
			c.CanDelete = u.IsDirector() || eqID(c.AuthorID, u.ID)
			if p := byID[pid]; p != nil {
				p.Comments = append(p.Comments, c)
			}
		}
		rows.Close()
	}
	if rows, err := db.Query(`SELECT post_id,user_id,emoji FROM feed_likes WHERE post_id IN (` + in + `) ORDER BY rowid`); err == nil {
		for rows.Next() {
			var pid, uid int64
			var emoji string
			rows.Scan(&pid, &uid, &emoji)
			if p := byID[pid]; p != nil {
				p.Likes++
				p.Liked = p.Liked || uid == u.ID
				p.LikedBy = append(p.LikedBy, lb[uid])
				p.addReaction(emoji, lb[uid], uid == u.ID)
			}
		}
		rows.Close()
	}
	for _, p := range list {
		p.Files = attachmentsOf("post", p.ID)
	}
	// «Ознакомлен» у важных объявлений
	acked := map[int64]map[int64]bool{}
	if rows, err := db.Query(`SELECT post_id,user_id FROM feed_acks WHERE post_id IN (` + in + `)`); err == nil {
		for rows.Next() {
			var pid, uid int64
			rows.Scan(&pid, &uid)
			if acked[pid] == nil {
				acked[pid] = map[int64]bool{}
			}
			acked[pid][uid] = true
		}
		rows.Close()
	}
	var team []int64
	if u.IsDirector() {
		if rows, err := db.Query(`SELECT id FROM users WHERE active=1 AND deleted=0 AND role NOT IN ('pending','director','admin') AND pass<>'' ORDER BY id`); err == nil { // директор и администратор видят список, сами не подтверждают
			for rows.Next() {
				var id int64
				rows.Scan(&id)
				team = append(team, id)
			}
			rows.Close()
		}
	}
	for _, p := range list {
		if !p.Important {
			continue
		}
		p.Acked = acked[p.ID][u.ID]
		if u.IsDirector() {
			p.AckYes, p.AckNo = []string{}, []string{}
			for _, id := range team {
				if eqID(p.AuthorID, id) {
					continue
				}
				if acked[p.ID][id] {
					p.AckYes = append(p.AckYes, lb[id])
				} else {
					p.AckNo = append(p.AckNo, lb[id])
				}
			}
		}
	}
	// цитата репоста (только если исходная запись видна этому пользователю)
	for _, p := range list {
		if !p.repostOf.Valid {
			continue
		}
		cond, args := feedVisible(u)
		rows, err := db.Query(`SELECT `+feedCols+` FROM feed_posts p LEFT JOIN students s ON s.id=p.student_id WHERE p.id=? AND `+cond, append([]any{p.repostOf.Int64}, args...)...)
		if err != nil {
			continue
		}
		if l, err := scanPosts(u, rows, lb); err == nil && len(l) == 1 {
			l[0].Files = attachmentsOf("post", l[0].ID)
			l[0].CanDelete = false
			p.Repost = l[0]
		} else {
			p.Repost = &FeedPost{Body: "Исходная запись удалена", Comments: []*FeedComment{}, Files: []attachRef{}, Mentions: []userRef{}, LikedBy: []string{}}
		}
	}
	// карточку студента из события можно открыть, только если пользователь его видит
	for _, p := range list {
		if p.StudentID == nil {
			continue
		}
		if u.IsDirector() {
			p.CanOpen = true
		} else if s, err := loadStudent(*p.StudentID); err == nil {
			p.CanOpen = canView(u, s)
		}
	}
}

// GET /api/feed?before=ID&kind=all|important|post|event
func hFeed(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	cond, args := feedVisible(u)
	where := []string{cond}
	switch q.Get("kind") {
	case "important":
		where = append(where, "(p.important=1 OR p.pinned=1)")
	case "post":
		where = append(where, "p.kind='post'")
	case "event":
		where = append(where, "p.kind='event'")
	case "mine":
		where = append(where, "(p.author_id=? OR EXISTS (SELECT 1 FROM json_each(p.mentions) WHERE value=?))")
		args = append(args, u.ID, u.ID)
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	lb := labels()
	var pinned []*FeedPost
	if before <= 0 {
		// закреплённые объявления — всегда сверху первой страницы
		rows, err := db.Query(`SELECT `+feedCols+` FROM feed_posts p LEFT JOIN students s ON s.id=p.student_id WHERE p.pinned=1 AND `+strings.Join(where, " AND ")+` ORDER BY p.id DESC LIMIT 10`, args...)
		if err == nil {
			pinned, _ = scanPosts(u, rows, lb)
		}
		where = append(where, "p.pinned=0")
	} else {
		where = append(where, "p.id<?")
		args = append(args, before)
	}
	rows, err := db.Query(`SELECT `+feedCols+` FROM feed_posts p LEFT JOIN students s ON s.id=p.student_id WHERE `+strings.Join(where, " AND ")+` ORDER BY p.id DESC LIMIT ?`, append(args, feedPage+1)...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	list, err := scanPosts(u, rows, lb)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	more := len(list) > feedPage
	if more {
		list = list[:feedPage]
	}
	all := append(pinned, list...)
	fillPosts(u, all, lb)
	if before <= 0 {
		feedMarkRead(u)
	}
	writeJSON(w, map[string]any{"pinned": pinned, "rows": list, "more": more, "users": taskUsers(u)})
}

// feedMarkRead: пользователь открыл ленту — значок в меню гаснет.
func feedMarkRead(u *User) {
	var p, c int64
	db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM feed_posts`).Scan(&p)
	db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM feed_comments`).Scan(&c)
	setReadMark(u.ID, "feed", p)
	setReadMark(u.ID, "feedc", c)
}

func setReadMark(uid int64, box string, id int64) {
	db.Exec(`INSERT INTO read_marks(user_id,box,last_id) VALUES(?,?,?) ON CONFLICT(user_id,box) DO UPDATE SET last_id=MAX(last_id,excluded.last_id)`, uid, box, id)
}

func readMark(uid int64, box string) int64 {
	var id int64
	db.QueryRow(`SELECT last_id FROM read_marks WHERE user_id=? AND box=?`, uid, box).Scan(&id)
	return id
}

// feedNew: сколько нового в ленте для значка: записи коллег и комментарии к моим записям или с упоминанием меня.
func feedNew(u *User) int {
	cond, args := feedVisible(u)
	lp, lc := readMark(u.ID, "feed"), readMark(u.ID, "feedc")
	var posts, comments int
	db.QueryRow(`SELECT COUNT(*) FROM feed_posts p WHERE p.id>? AND p.kind='post' AND IFNULL(p.author_id,0)<>? AND `+cond, append([]any{lp, u.ID}, args...)...).Scan(&posts)
	db.QueryRow(`SELECT COUNT(*) FROM feed_comments c JOIN feed_posts p ON p.id=c.post_id WHERE c.id>? AND IFNULL(c.author_id,0)<>?
		AND (p.author_id=? OR EXISTS (SELECT 1 FROM json_each(c.mentions) WHERE value=?)) AND `+cond, append([]any{lc, u.ID, u.ID, u.ID}, args...)...).Scan(&comments)
	return posts + comments
}

// feedLatest: последние новые записи и комментарии для всплывающего уведомления (после after).
func feedLatest(u *User, afterPost, afterComment int64) (int64, int64, []string) {
	cond, args := feedVisible(u)
	var lp, lc int64
	db.QueryRow(`SELECT COALESCE(MAX(p.id),0) FROM feed_posts p WHERE p.kind='post' AND IFNULL(p.author_id,0)<>? AND `+cond, append([]any{u.ID}, args...)...).Scan(&lp)
	db.QueryRow(`SELECT COALESCE(MAX(c.id),0) FROM feed_comments c JOIN feed_posts p ON p.id=c.post_id WHERE IFNULL(c.author_id,0)<>? AND (p.author_id=? OR EXISTS (SELECT 1 FROM json_each(c.mentions) WHERE value=?)) AND `+cond,
		append([]any{u.ID, u.ID, u.ID}, args...)...).Scan(&lc)
	out := []string{}
	lb := labels()
	if afterPost >= 0 && lp > afterPost {
		rows, err := db.Query(`SELECT p.author_id,p.body,p.important,p.mentions FROM feed_posts p WHERE p.id>? AND p.kind='post' AND IFNULL(p.author_id,0)<>? AND `+cond+` ORDER BY p.id LIMIT 3`, append([]any{afterPost, u.ID}, args...)...)
		if err == nil {
			for rows.Next() {
				var a sql.NullInt64
				var body, ment string
				var imp bool
				rows.Scan(&a, &body, &imp, &ment)
				who := lb[a.Int64]
				pre := "Новости"
				if imp {
					pre = "Важное объявление"
				}
				for _, id := range idList(ment) {
					if id == u.ID {
						pre = "Тебя отметили в ленте"
					}
				}
				out = append(out, pre+" — "+who+": "+trunc(body, 100))
			}
			rows.Close()
		}
	}
	if afterComment >= 0 && lc > afterComment {
		rows, err := db.Query(`SELECT c.author_id,c.body FROM feed_comments c JOIN feed_posts p ON p.id=c.post_id WHERE c.id>? AND IFNULL(c.author_id,0)<>? AND (p.author_id=? OR EXISTS (SELECT 1 FROM json_each(c.mentions) WHERE value=?)) AND `+cond+` ORDER BY c.id LIMIT 3`,
			append([]any{afterComment, u.ID, u.ID, u.ID}, args...)...)
		if err == nil {
			for rows.Next() {
				var a sql.NullInt64
				var body string
				rows.Scan(&a, &body)
				out = append(out, "Комментарий в ленте — "+lb[a.Int64]+": "+trunc(body, 100))
			}
			rows.Close()
		}
	}
	return lp, lc, out
}

// postFor: запись, которую пользователь видит.
func postFor(w http.ResponseWriter, r *http.Request, u *User) *FeedPost {
	cond, args := feedVisible(u)
	rows, err := db.Query(`SELECT `+feedCols+` FROM feed_posts p LEFT JOIN students s ON s.id=p.student_id WHERE p.id=? AND `+cond, append([]any{pathID(r)}, args...)...)
	if err == nil {
		if l, err := scanPosts(u, rows, labels()); err == nil && len(l) == 1 {
			return l[0]
		}
	}
	fail(w, 404, "Запись не найдена")
	return nil
}

// POST /api/feed {body, important, pinned, mentions, repost_of, files}
func hCreatePost(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Body      string  `json:"body"`
		Important bool    `json:"important"`
		Pinned    bool    `json:"pinned"`
		Mentions  []int64 `json:"mentions"`
		RepostOf  int64   `json:"repost_of"`
		Files     []int64 `json:"files"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	body := trunc(strings.TrimSpace(in.Body), 5000)
	if body == "" && len(in.Files) == 0 && in.RepostOf == 0 {
		fail(w, 400, "Напиши текст или прикрепи файл")
		return
	}
	if !u.IsDirector() && (in.Important || in.Pinned) {
		fail(w, 403, "Важные и закреплённые объявления публикует директор")
		return
	}
	var repost any
	if in.RepostOf > 0 {
		// делиться можно только записями, которые видны всем (событие о студенте не разойдётся по офису)
		var aud string
		if db.QueryRow(`SELECT audience FROM feed_posts WHERE id=?`, in.RepostOf).Scan(&aud) != nil {
			fail(w, 404, "Запись не найдена")
			return
		}
		if aud != "" {
			fail(w, 400, "Этой записью нельзя поделиться: она видна не всем")
			return
		}
		repost = in.RepostOf
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO feed_posts(kind,author_id,body,important,pinned,mentions,repost_of,created_at) VALUES('post',?,?,?,?,?,?,?)`,
		u.ID, body, b2i(in.Important), b2i(in.Pinned), idJSON(cleanMentions(in.Mentions, u.ID)), repost, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	if e := bindAttachments(tx, u, "post", id, in.Files); e != "" {
		fail(w, 400, e)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"id": id})
}

// DELETE /api/feed/{id}: автор или директор (события — только директор).
func hDeletePost(w http.ResponseWriter, r *http.Request, u *User) {
	p := postFor(w, r, u)
	if p == nil {
		return
	}
	if !p.CanDelete {
		fail(w, 403, "Удалить запись может её автор или директор")
		return
	}
	removeAttachments("post", p.ID)
	db.Exec(`DELETE FROM feed_posts WHERE id=?`, p.ID)
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/feed/{id}/like: поставить или снять «нравится».
// Реакции на запись: у каждого одна реакция, повторное нажатие той же убирает её.
var feedReactions = []string{"👍", "👎", "❤️", "😂", "😮", "😢", "🔥", "👏"}

func hLikePost(w http.ResponseWriter, r *http.Request, u *User) {
	p := postFor(w, r, u)
	if p == nil {
		return
	}
	var in struct {
		Emoji string `json:"emoji"`
	}
	readJSON(r, &in)
	if in.Emoji == "" {
		in.Emoji = "❤️"
	}
	ok := false
	for _, e := range feedReactions {
		ok = ok || e == in.Emoji
	}
	if !ok {
		fail(w, 400, "Такой реакции нет")
		return
	}
	var cur string
	db.QueryRow(`SELECT emoji FROM feed_likes WHERE post_id=? AND user_id=?`, p.ID, u.ID).Scan(&cur)
	db.Exec(`DELETE FROM feed_likes WHERE post_id=? AND user_id=?`, p.ID, u.ID)
	liked := cur != in.Emoji
	if liked {
		db.Exec(`INSERT INTO feed_likes(post_id,user_id,emoji) VALUES(?,?,?)`, p.ID, u.ID, in.Emoji)
	}
	writeJSON(w, map[string]any{"ok": true, "liked": liked})
}

// POST /api/feed/{id}/comments {body, parent_id, mentions}
func hCommentPost(w http.ResponseWriter, r *http.Request, u *User) {
	p := postFor(w, r, u)
	if p == nil {
		return
	}
	var in struct {
		Body     string  `json:"body"`
		ParentID int64   `json:"parent_id"`
		Mentions []int64 `json:"mentions"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	body := trunc(strings.TrimSpace(in.Body), 3000)
	if body == "" {
		fail(w, 400, "Напиши комментарий")
		return
	}
	var parent any
	if in.ParentID > 0 {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM feed_comments WHERE id=? AND post_id=?`, in.ParentID, p.ID).Scan(&n)
		if n == 0 {
			fail(w, 400, "Комментарий, на который ты отвечаешь, удалён")
			return
		}
		parent = in.ParentID
	}
	res, err := db.Exec(`INSERT INTO feed_comments(post_id,parent_id,author_id,body,mentions,created_at) VALUES(?,?,?,?,?,?)`,
		p.ID, parent, u.ID, body, idJSON(cleanMentions(in.Mentions, u.ID)), nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"id": id})
}

// DELETE /api/feed/comments/{id}: автор комментария или директор.
func hDeleteFeedComment(w http.ResponseWriter, r *http.Request, u *User) {
	var pid int64
	var author sql.NullInt64
	if db.QueryRow(`SELECT post_id,author_id FROM feed_comments WHERE id=?`, pathID(r)).Scan(&pid, &author) != nil {
		fail(w, 404, "Комментарий не найден")
		return
	}
	if !u.IsDirector() && !(author.Valid && author.Int64 == u.ID) {
		fail(w, 403, "Удалить комментарий может его автор или директор")
		return
	}
	db.Exec(`DELETE FROM feed_comments WHERE id=?`, pathID(r))
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/feed/{id}/ack: «Ознакомлен» с важным объявлением.
func hAckPost(w http.ResponseWriter, r *http.Request, u *User) {
	p := postFor(w, r, u)
	if p == nil {
		return
	}
	if !p.Important {
		fail(w, 400, "Подтверждать нужно только важные объявления")
		return
	}
	db.Exec(`INSERT OR IGNORE INTO feed_acks(post_id,user_id,at) VALUES(?,?,?)`, p.ID, u.ID, nowS())
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/feed/{id}/pin {pinned, important}: директор закрепляет или открепляет объявление.
func hPinPost(w http.ResponseWriter, r *http.Request, u *User) {
	p := postFor(w, r, u)
	if p == nil {
		return
	}
	var in struct {
		Pinned    *bool `json:"pinned"`
		Important *bool `json:"important"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	if p.Audience && in.Pinned != nil && *in.Pinned {
		fail(w, 400, "Закрепить можно только запись, которая видна всем")
		return
	}
	if in.Pinned != nil {
		db.Exec(`UPDATE feed_posts SET pinned=? WHERE id=?`, b2i(*in.Pinned), p.ID)
	}
	if in.Important != nil {
		db.Exec(`UPDATE feed_posts SET important=? WHERE id=?`, b2i(*in.Important), p.ID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// feedEvent: событие в ленте. audience — кому видно (директор видит всё); пусто — всем.
func feedEvent(body string, sid *int64, audience []int64) {
	var s any
	if sid != nil {
		s = *sid
	}
	seen, aud := map[int64]bool{}, []int64{}
	for _, id := range audience {
		if id > 0 && !seen[id] {
			seen[id] = true
			aud = append(aud, id)
		}
	}
	a := ""
	if len(aud) > 0 {
		a = idJSON(aud)
	} else if sid != nil {
		a = "[0]" // событие о студенте без участников видит только директор
	}
	db.Exec(`INSERT INTO feed_posts(kind,body,student_id,audience,created_at) VALUES('event',?,?,?,?)`, body, s, a, nowS())
}

// feedStageEvent: студента передали на другой этап (вызывается из moveTo).
// Видят прежний и новый ответственный и директор. Имя студента в тексте не хранится:
// оно берётся из карточки, поэтому после удаления студента пропадает и из ленты.
func feedStageEvent(sid int64, from, to int, oldOwner, newOwner *int64, by int64) {
	if from == to || from < 0 || to < 0 || from >= len(StageNames) || to >= len(StageNames) {
		return
	}
	lb := labels()
	text := StageNames[from] + " → " + StageNames[to]
	if newOwner != nil {
		text += " · теперь ведёт " + lb[*newOwner]
	} else {
		text += " · ответственный не назначен"
	}
	if to == StStudy {
		text = "Студент начал учиться в Китае. " + text
	}
	aud := []int64{}
	for _, p := range []*int64{oldOwner, newOwner} {
		if p != nil {
			aud = append(aud, *p)
		}
	}
	if u, err := loadUser(by); err == nil && !u.IsDirector() {
		aud = append(aud, by)
	}
	feedEvent(text, &sid, aud)
}

type Reaction struct {
	Emoji string   `json:"emoji"`
	Count int      `json:"count"`
	By    []string `json:"by"`
}

func (p *FeedPost) addReaction(emoji, who string, mine bool) {
	if mine {
		p.MyReact = emoji
	}
	for _, x := range p.Reactions {
		if x.Emoji == emoji {
			x.Count++
			x.By = append(x.By, who)
			return
		}
	}
	p.Reactions = append(p.Reactions, &Reaction{Emoji: emoji, Count: 1, By: []string{who}})
}
