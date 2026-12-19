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

// Карточка раздела «Вузы-партнёры» — одна программа обучения (Iliyar, 2026-12-19): название программы крупно, вуз,
// город, дедлайн подачи, цена (за сколько продавать продажнику), специальности (какие профессии есть), описание, фото и
// видео. Заполняют директор и администратор, отдел продаж (менеджеры и РОП) только смотрит. Остальным сотрудникам
// раздела нет: для заявки в вуз им отдаются только название вуза, город, программа и срок подачи.
// Контакты, комиссия и заметка убраны 19.12.2026; прежние колонки в базе остаются, но не показываются.
type Partner struct {
	ID          int64       `json:"id"`
	Program     string      `json:"program"`
	Name        string      `json:"name"` // вуз
	City        string      `json:"city"`
	Deadline    string      `json:"deadline"`
	Price       string      `json:"price,omitempty"` // за сколько продавать
	Specialties string      `json:"specialties,omitempty"`
	About       string      `json:"about,omitempty"`
	Students    int         `json:"students,omitempty"`
	Media       []attachRef `json:"media"`
}

// seesPartners: раздел «Вузы-партнёры» целиком — директор, администратор и отдел продаж.
func seesPartners(u *User) bool { return u.IsDirector() || salesRole(u.Role) }

// GET /api/partners — отдел продаж, директор и администратор: карточки целиком; остальным — только вуз, город,
// программа и срок подачи (подсказки в заявке в вуз, web/app.js appDialog).
func hPartners(w http.ResponseWriter, r *http.Request, u *User) {
	rows, err := db.Query(`SELECT id,program,programs,name,city,deadline,price,specialties,about FROM partners ORDER BY program COLLATE NOCASE, name COLLATE NOCASE, id`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	out := []*Partner{}
	byID := map[int64]*Partner{}
	for rows.Next() {
		p := &Partner{Media: []attachRef{}}
		var programs string
		rows.Scan(&p.ID, &p.Program, &programs, &p.Name, &p.City, &p.Deadline, &p.Price, &p.Specialties, &p.About)
		if p.Program == "" { // карточка, заполненная до 19.12.2026: программы были списком через запятую
			if i := strings.IndexAny(programs, ",;\n"); i >= 0 {
				programs = programs[:i]
			}
			p.Program = strings.TrimSpace(programs)
		}
		out = append(out, p)
		byID[p.ID] = p
	}
	rows.Close()
	if !seesPartners(u) {
		for _, p := range out {
			p.Price, p.Specialties, p.About = "", "", ""
		}
		writeJSON(w, out)
		return
	}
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
	if u.IsDirector() {
		for _, p := range out {
			// сколько студентов связано с вузом (по названию в приглашении или в пожелании)
			db.QueryRow(`SELECT COUNT(*) FROM students WHERE archived=0 AND (inv_univ LIKE ? OR university LIKE ?)`, "%"+p.Name+"%", "%"+p.Name+"%").Scan(&p.Students)
		}
	}
	writeJSON(w, out)
}

func partnerIn(r *http.Request) (*Partner, string) {
	var p Partner
	if readJSON(r, &p) != nil {
		return nil, "Неверные данные"
	}
	for _, f := range []*string{&p.Program, &p.Name, &p.City, &p.Deadline, &p.Price, &p.Specialties, &p.About} {
		*f = trunc(strings.TrimSpace(*f), 4000)
	}
	switch {
	case p.Program == "":
		return nil, "Напиши название программы"
	case p.Name == "":
		return nil, "Напиши название вуза"
	case p.City == "":
		return nil, "Напиши город"
	}
	if p.Deadline != "" {
		if _, ok := parseDay(p.Deadline); !ok {
			return nil, "Дедлайн: выбери дату в календаре"
		}
	}
	return &p, ""
}

// label — как программа называется в «Журнале».
func (p *Partner) label() string { return p.Program + " · " + p.Name }

func hCreatePartner(w http.ResponseWriter, r *http.Request, u *User) {
	p, m := partnerIn(r)
	if m != "" {
		fail(w, 400, m)
		return
	}
	res, err := db.Exec(`INSERT INTO partners(program,programs,name,city,deadline,price,specialties,about,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		p.Program, p.Program, p.Name, p.City, p.Deadline, p.Price, p.Specialties, p.About, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	auditDetail(r, p.label())
	writeJSON(w, map[string]any{"id": id})
}

func hUpdatePartner(w http.ResponseWriter, r *http.Request, u *User) {
	p, m := partnerIn(r)
	if m != "" {
		fail(w, 400, m)
		return
	}
	res, err := db.Exec(`UPDATE partners SET program=?,programs=?,name=?,city=?,deadline=?,price=?,specialties=?,about=? WHERE id=?`,
		p.Program, p.Program, p.Name, p.City, p.Deadline, p.Price, p.Specialties, p.About, pathID(r))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Программа не найдена")
		return
	}
	auditDetail(r, p.label())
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
