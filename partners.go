package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Вузы-партнёры. Директор заполняет карточку вуза: город, дедлайн подачи, программы, специальности,
// что рассказать клиенту, цену, фото и видео. Продажники открывают карточку в разделе «Вузы»,
// чтобы рассказать клиенту о вузе. Контакты вуза, комиссию, заметку и число студентов видит только директор.

type Partner struct {
	ID          int64       `json:"id"`
	Name        string      `json:"name"`
	City        string      `json:"city"`
	Deadline    string      `json:"deadline"`
	Programs    string      `json:"programs"`
	Specialties string      `json:"specialties"`
	About       string      `json:"about"`
	Price       string      `json:"price"`
	Contact     string      `json:"contact"`
	Phone       string      `json:"phone"`
	Email       string      `json:"email"`
	Commission  string      `json:"commission"`
	Note        string      `json:"note"`
	Students    int         `json:"students"`
	Media       []attachRef `json:"media"`
}

// GET /api/partners — все сотрудники; не директору без контактов, комиссии и заметки.
func hPartners(w http.ResponseWriter, r *http.Request, u *User) {
	rows, err := db.Query(`SELECT id,name,city,deadline,programs,specialties,about,price,contact,phone,email,commission,note FROM partners ORDER BY name COLLATE NOCASE`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	out := []*Partner{}
	byID := map[int64]*Partner{}
	for rows.Next() {
		p := &Partner{Media: []attachRef{}}
		rows.Scan(&p.ID, &p.Name, &p.City, &p.Deadline, &p.Programs, &p.Specialties, &p.About, &p.Price, &p.Contact, &p.Phone, &p.Email, &p.Commission, &p.Note)
		out = append(out, p)
		byID[p.ID] = p
	}
	rows.Close()
	if ar, err := db.Query(`SELECT owner_id,id,orig_name,size,mime FROM attachments WHERE owner_kind='partner' ORDER BY id`); err == nil {
		for ar.Next() {
			var pid int64
			var a attachRef
			var mt string
			ar.Scan(&pid, &a.ID, &a.Name, &a.Size, &mt)
			a.Kind = docKind(mt)
			if p := byID[pid]; p != nil {
				p.Media = append(p.Media, a)
			}
		}
		ar.Close()
	}
	full := u.IsDirector()
	for _, p := range out {
		if !full {
			p.Contact, p.Phone, p.Email, p.Commission, p.Note = "", "", "", "", ""
			continue
		}
		// сколько студентов связано с вузом (по названию в приглашении или в пожелании)
		db.QueryRow(`SELECT COUNT(*) FROM students WHERE archived=0 AND (inv_univ LIKE ? OR university LIKE ?)`, "%"+p.Name+"%", "%"+p.Name+"%").Scan(&p.Students)
	}
	writeJSON(w, out)
}

func partnerIn(r *http.Request) (*Partner, string) {
	var p Partner
	if readJSON(r, &p) != nil {
		return nil, "Неверные данные"
	}
	for _, f := range []*string{&p.Name, &p.City, &p.Deadline, &p.Programs, &p.Specialties, &p.About, &p.Price, &p.Contact, &p.Phone, &p.Email, &p.Commission, &p.Note} {
		*f = trunc(strings.TrimSpace(*f), 4000)
	}
	if p.Name == "" {
		return nil, "Напиши название вуза"
	}
	if p.Deadline != "" {
		if _, ok := parseDay(p.Deadline); !ok {
			return nil, "Дедлайн: выбери дату в календаре"
		}
	}
	return &p, ""
}

func hCreatePartner(w http.ResponseWriter, r *http.Request, u *User) {
	p, m := partnerIn(r)
	if m != "" {
		fail(w, 400, m)
		return
	}
	res, err := db.Exec(`INSERT INTO partners(name,city,deadline,programs,specialties,about,price,contact,phone,email,commission,note,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.Name, p.City, p.Deadline, p.Programs, p.Specialties, p.About, p.Price, p.Contact, p.Phone, p.Email, p.Commission, p.Note, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	auditDetail(r, p.Name)
	writeJSON(w, map[string]any{"id": id})
}

func hUpdatePartner(w http.ResponseWriter, r *http.Request, u *User) {
	p, m := partnerIn(r)
	if m != "" {
		fail(w, 400, m)
		return
	}
	res, _ := db.Exec(`UPDATE partners SET name=?,city=?,deadline=?,programs=?,specialties=?,about=?,price=?,contact=?,phone=?,email=?,commission=?,note=? WHERE id=?`,
		p.Name, p.City, p.Deadline, p.Programs, p.Specialties, p.About, p.Price, p.Contact, p.Phone, p.Email, p.Commission, p.Note, pathID(r))
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Вуз не найден")
		return
	}
	auditDetail(r, p.Name)
	writeJSON(w, map[string]any{"ok": true})
}

func hDeletePartner(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r)
	var name string
	db.QueryRow(`SELECT name FROM partners WHERE id=?`, id).Scan(&name)
	auditDetail(r, name)
	if rows, err := db.Query(`SELECT id FROM attachments WHERE owner_kind='partner' AND owner_id=?`, id); err == nil {
		var ids []int64
		for rows.Next() {
			var a int64
			rows.Scan(&a)
			ids = append(ids, a)
		}
		rows.Close()
		for _, a := range ids {
			removePartnerMedia(id, a)
		}
	}
	db.Exec(`DELETE FROM partners WHERE id=?`, id)
	writeJSON(w, map[string]any{"ok": true})
}

// POST /api/partners/{id}/media {attachment_id} — директор: фото или видео (загружено через /api/attachments) — в карточку вуза.
func hAddPartnerMedia(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		AttachmentID int64 `json:"attachment_id"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	pid := pathID(r)
	var name, mt string
	if db.QueryRow(`SELECT name FROM partners WHERE id=?`, pid).Scan(&name) != nil {
		fail(w, 404, "Вуз не найден")
		return
	}
	if db.QueryRow(`SELECT mime FROM attachments WHERE id=? AND uploaded_by=? AND owner_kind=''`, in.AttachmentID, u.ID).Scan(&mt) != nil {
		fail(w, 404, "Файл не найден: загрузи его ещё раз")
		return
	}
	if k := docKind(mt); k != "image" && k != "video" {
		fail(w, 400, "Сюда можно только фото и видео")
		return
	}
	db.Exec(`UPDATE attachments SET owner_kind='partner', owner_id=? WHERE id=?`, pid, in.AttachmentID)
	auditDetail(r, name)
	writeJSON(w, map[string]any{"ok": true})
}

// DELETE /api/partners/{id}/media/{mid} — директор: убрать фото или видео из карточки вуза.
func hDeletePartnerMedia(w http.ResponseWriter, r *http.Request, u *User) {
	pid := pathID(r)
	var name string
	db.QueryRow(`SELECT name FROM partners WHERE id=?`, pid).Scan(&name)
	mid, _ := strconv.ParseInt(r.PathValue("mid"), 10, 64)
	if !removePartnerMedia(pid, mid) {
		fail(w, 404, "Файл не найден")
		return
	}
	auditDetail(r, name)
	writeJSON(w, map[string]any{"ok": true})
}

func removePartnerMedia(pid, aid int64) bool {
	var path string
	if db.QueryRow(`SELECT path FROM attachments WHERE id=? AND owner_kind='partner' AND owner_id=?`, aid, pid).Scan(&path) != nil {
		return false
	}
	db.Exec(`DELETE FROM attachments WHERE id=?`, aid)
	if path != "" {
		os.Remove(filepath.Join(filesDir, filepath.FromSlash(path)))
	}
	return true
}
