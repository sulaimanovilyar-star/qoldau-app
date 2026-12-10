package main

import (
	"net/http"
	"strings"
)

// Вузы-партнёры: контакты, цены, условия. Видит и меняет только директор.

type Partner struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	City       string `json:"city"`
	Programs   string `json:"programs"`
	Contact    string `json:"contact"`
	Phone      string `json:"phone"`
	Email      string `json:"email"`
	Price      string `json:"price"`
	Commission string `json:"commission"`
	Note       string `json:"note"`
	Students   int    `json:"students"`
}

func hPartners(w http.ResponseWriter, r *http.Request, u *User) {
	rows, err := db.Query(`SELECT id,name,city,programs,contact,phone,email,price,commission,note FROM partners ORDER BY name COLLATE NOCASE`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	out := []*Partner{}
	for rows.Next() {
		p := &Partner{}
		rows.Scan(&p.ID, &p.Name, &p.City, &p.Programs, &p.Contact, &p.Phone, &p.Email, &p.Price, &p.Commission, &p.Note)
		out = append(out, p)
	}
	rows.Close()
	// сколько студентов связано с вузом (по названию в приглашении или в пожелании)
	for _, p := range out {
		db.QueryRow(`SELECT COUNT(*) FROM students WHERE archived=0 AND (inv_univ LIKE ? OR university LIKE ?)`, "%"+p.Name+"%", "%"+p.Name+"%").Scan(&p.Students)
	}
	writeJSON(w, out)
}

func partnerIn(r *http.Request) (*Partner, string) {
	var p Partner
	if readJSON(r, &p) != nil {
		return nil, "Неверные данные"
	}
	for _, f := range []*string{&p.Name, &p.City, &p.Programs, &p.Contact, &p.Phone, &p.Email, &p.Price, &p.Commission, &p.Note} {
		*f = trunc(strings.TrimSpace(*f), 2000)
	}
	if p.Name == "" {
		return nil, "Напиши название вуза"
	}
	return &p, ""
}

func hCreatePartner(w http.ResponseWriter, r *http.Request, u *User) {
	p, m := partnerIn(r)
	if m != "" {
		fail(w, 400, m)
		return
	}
	res, err := db.Exec(`INSERT INTO partners(name,city,programs,contact,phone,email,price,commission,note,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		p.Name, p.City, p.Programs, p.Contact, p.Phone, p.Email, p.Price, p.Commission, p.Note, nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"id": id})
}

func hUpdatePartner(w http.ResponseWriter, r *http.Request, u *User) {
	p, m := partnerIn(r)
	if m != "" {
		fail(w, 400, m)
		return
	}
	res, _ := db.Exec(`UPDATE partners SET name=?,city=?,programs=?,contact=?,phone=?,email=?,price=?,commission=?,note=? WHERE id=?`,
		p.Name, p.City, p.Programs, p.Contact, p.Phone, p.Email, p.Price, p.Commission, p.Note, pathID(r))
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Вуз не найден")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func hDeletePartner(w http.ResponseWriter, r *http.Request, u *User) {
	db.Exec(`DELETE FROM partners WHERE id=?`, pathID(r))
	writeJSON(w, map[string]any{"ok": true})
}
