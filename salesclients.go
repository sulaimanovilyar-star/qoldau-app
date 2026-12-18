package main

// «Мои клиенты» у продажника.
//
// После договора продажник заполняет данные клиента (как в «Сборе документов»), прикрепляет договор и чеки
// и нажимает «Отправить в сбор документов». До отправки клиент — черновик: его видят только этот продажник
// и директор, в работу отдела он не попадает (нет студента, сроков, штрафов). При отправке программа заводит
// обычного студента на этапе «Сбор документов» (ответственный — по очереди), кладёт договор и чеки в его
// документы («Договор», «Чек / оплата») и привязывает сделку. Дальше всё идёт как обычно.
// После отправки продажник видит своего клиента, этап и свои файлы; паспорта и другие документы — нет.
//
// Файлы — это вложения (attachments, зашифрованы на диске):
//   clcontract / clreceipt — договор и чеки клиента (owner_id = sales_clients.id);
//   payreceipt — фото чека к оплате по сделке (owner_id = deal_payments.id).

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type clientForm struct {
	Name        string `json:"name"`
	Phone       string `json:"phone"`
	MotherName  string `json:"mother_name"`
	MotherPhone string `json:"mother_phone"`
	FatherName  string `json:"father_name"`
	FatherPhone string `json:"father_phone"`
	University  string `json:"university"`
	City        string `json:"city"`
	Program     string `json:"program"`
	Intake      string `json:"intake"`
	Wish        string `json:"wish"`
	Kandas      bool   `json:"kandas"`
	Minor       bool   `json:"minor"`
	School      bool   `json:"school"` // ещё учится в школе
}

func (f *clientForm) clean() {
	for _, p := range []*string{&f.Name, &f.Phone, &f.MotherName, &f.MotherPhone, &f.FatherName, &f.FatherPhone, &f.University, &f.City, &f.Program, &f.Intake} {
		*p = trunc(strings.TrimSpace(*p), 200)
	}
	f.Wish = trunc(strings.TrimSpace(f.Wish), 2000)
}

type clientFile struct {
	attachRef
	Type    string `json:"type"`              // contract | receipt
	Payment int64  `json:"payment,omitempty"` // чек к оплате по сделке
}

type salesClient struct {
	ID        int64        `json:"id"`
	DealID    *int64       `json:"deal_id"`
	Deal      string       `json:"deal"` // «ФИО №договора»
	StudentID *int64       `json:"student_id"`
	Form      clientForm   `json:"form"`
	Files     []clientFile `json:"files"`
	Stage     string       `json:"stage"` // где сейчас клиент (после отправки)
	CreatedAt string       `json:"created_at"`
	SentAt    string       `json:"sent_at"`
	Archived  string       `json:"archived_at"` // РОП убрал в архив (teamclients.go); «» — нет
}

// ---------- права ----------

// sellerOfDeal: продажник u ведёт эту сделку.
func sellerOfDeal(u *User, dealID int64) bool {
	if !salesRole(u.Role) {
		return false
	}
	sw, err := loadSpWorld()
	if err != nil {
		return false
	}
	st, d := sw.staffOfUser(u.ID), sw.dealByID[dealID]
	return st != nil && d != nil && d.Seller == st.ID
}

func canSeeClientFile(u *User, clientID int64) bool {
	if u.IsDirector() {
		return true
	}
	var uid int64
	db.QueryRow(`SELECT user_id FROM sales_clients WHERE id=?`, clientID).Scan(&uid)
	return uid != 0 && uid == u.ID
}

func canSeePayReceipt(u *User, paymentID, by int64) bool {
	if u.IsDirector() || by == u.ID {
		return true
	}
	var dealID int64
	db.QueryRow(`SELECT deal_id FROM deal_payments WHERE id=?`, paymentID).Scan(&dealID)
	return dealID != 0 && sellerOfDeal(u, dealID)
}

// ---------- чтение ----------

func attachList(kind string, owner int64) []attachRef {
	out := []attachRef{}
	rows, err := db.Query(`SELECT id,orig_name,size,mime FROM attachments WHERE owner_kind=? AND owner_id=? ORDER BY id`, kind, owner)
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

// dealReceipts: фото чеков по оплатам сделки (id оплаты → файлы).
func dealReceipts(dealID int64) map[int64][]attachRef {
	out := map[int64][]attachRef{}
	rows, err := db.Query(`SELECT a.id,a.orig_name,a.size,a.mime,a.owner_id FROM attachments a JOIN deal_payments p ON p.id=a.owner_id
		WHERE a.owner_kind='payreceipt' AND p.deal_id=? ORDER BY a.id`, dealID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a attachRef
		var mt string
		var pid int64
		rows.Scan(&a.ID, &a.Name, &a.Size, &mt, &pid)
		a.Kind = docKind(mt)
		out[pid] = append(out[pid], a)
	}
	return out
}

func loadSalesClient(id int64) (*salesClient, int64, error) {
	c := &salesClient{}
	var uid int64
	var deal, stu sql.NullInt64
	var data string
	err := db.QueryRow(`SELECT id,user_id,deal_id,student_id,data,created_at,sent_at,archived_at FROM sales_clients WHERE id=?`, id).
		Scan(&c.ID, &uid, &deal, &stu, &data, &c.CreatedAt, &c.SentAt, &c.Archived)
	if err != nil {
		return nil, 0, err
	}
	json.Unmarshal([]byte(data), &c.Form)
	if deal.Valid {
		c.DealID = &deal.Int64
		var client, no string
		db.QueryRow(`SELECT client,contract_no FROM deals WHERE id=?`, deal.Int64).Scan(&client, &no)
		c.Deal = client
		if no != "" {
			c.Deal += " №" + no
		}
	}
	if stu.Valid {
		c.StudentID = &stu.Int64
		var stage, archived int
		if db.QueryRow(`SELECT stage,archived FROM students WHERE id=?`, stu.Int64).Scan(&stage, &archived) != nil {
			c.Stage = "удалён директором"
		} else if archived == 1 {
			c.Stage = "в архиве"
		} else if stage >= 0 && stage < len(StageNames) {
			c.Stage = StageNames[stage]
		}
	}
	c.Files = []clientFile{}
	for _, t := range []string{"contract", "receipt"} {
		for _, a := range attachList("cl"+t, c.ID) {
			c.Files = append(c.Files, clientFile{attachRef: a, Type: t})
		}
	}
	if c.DealID != nil {
		for pid, l := range dealReceipts(*c.DealID) {
			for _, a := range l {
				c.Files = append(c.Files, clientFile{attachRef: a, Type: "receipt", Payment: pid})
			}
		}
	}
	return c, uid, nil
}

// myClient: клиент продажника u (иначе 404).
func myClient(w http.ResponseWriter, r *http.Request, u *User) *salesClient {
	if !salesRole(u.Role) {
		fail(w, 403, "Раздел для менеджеров продаж")
		return nil
	}
	c, uid, err := loadSalesClient(pathID(r))
	if err != nil || uid != u.ID {
		fail(w, 404, "Клиент не найден")
		return nil
	}
	return c
}

// GET /api/my/clients
func hMyClients(w http.ResponseWriter, r *http.Request, u *User) {
	if !salesRole(u.Role) {
		fail(w, 403, "Раздел для менеджеров продаж")
		return
	}
	var ids []int64
	rows, err := db.Query(`SELECT id FROM sales_clients WHERE user_id=? ORDER BY sent_at<>'', id DESC`, u.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	out := []*salesClient{}
	for _, id := range ids {
		if c, _, err := loadSalesClient(id); err == nil {
			out = append(out, c)
		}
	}
	writeJSON(w, out)
}

// ---------- черновик ----------

type clientIn struct {
	clientForm
	DealID *int64 `json:"deal_id"`
}

// checkClientDeal: сделку можно взять, если она своя, без студента и не занята другим клиентом.
func checkClientDeal(u *User, dealID *int64, clientID int64) string {
	if dealID == nil || *dealID == 0 {
		return ""
	}
	if !sellerOfDeal(u, *dealID) {
		return "Можно выбрать только свою сделку"
	}
	var sid sql.NullInt64
	db.QueryRow(`SELECT student_id FROM deals WHERE id=?`, *dealID).Scan(&sid)
	if sid.Valid && studentExists(sid.Int64) {
		return "По этой сделке студент уже заведён"
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM sales_clients WHERE deal_id=? AND id<>?`, *dealID, clientID).Scan(&n)
	if n > 0 {
		return "Эта сделка уже выбрана у другого клиента"
	}
	return ""
}

func dealArg(p *int64) any {
	if p == nil || *p == 0 {
		return nil
	}
	return *p
}

// POST /api/my/clients
func hMyClientCreate(w http.ResponseWriter, r *http.Request, u *User) {
	if !salesRole(u.Role) {
		fail(w, 403, "Раздел для менеджеров продаж")
		return
	}
	var in clientIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.clean()
	if in.Name == "" {
		fail(w, 400, "Укажи ФИО клиента")
		return
	}
	if m := checkClientDeal(u, in.DealID, 0); m != "" {
		fail(w, 400, m)
		return
	}
	b, _ := json.Marshal(in.clientForm)
	res, err := db.Exec(`INSERT INTO sales_clients(user_id,deal_id,data,created_at,updated_at) VALUES(?,?,?,?,?)`, u.ID, dealArg(in.DealID), string(b), nowS(), nowS())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"id": id})
}

// PATCH /api/my/clients/{id} — пока клиент не отправлен
func hMyClientUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	c := myClient(w, r, u)
	if c == nil {
		return
	}
	if c.SentAt != "" {
		fail(w, 400, "Клиент уже отправлен в сбор документов: данные меняет сотрудник сбора документов")
		return
	}
	var in clientIn
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	in.clean()
	if in.Name == "" {
		fail(w, 400, "Укажи ФИО клиента")
		return
	}
	if m := checkClientDeal(u, in.DealID, c.ID); m != "" {
		fail(w, 400, m)
		return
	}
	b, _ := json.Marshal(in.clientForm)
	db.Exec(`UPDATE sales_clients SET data=?, deal_id=?, updated_at=? WHERE id=?`, string(b), dealArg(in.DealID), nowS(), c.ID)
	writeJSON(w, map[string]any{"ok": true})
}

func removeAttachment(id int64) {
	var path string
	if db.QueryRow(`SELECT path FROM attachments WHERE id=?`, id).Scan(&path) == nil {
		os.Remove(filepath.Join(filesDir, filepath.FromSlash(path)))
		db.Exec(`DELETE FROM attachments WHERE id=?`, id)
	}
}

// DELETE /api/my/clients/{id} — удалить черновик
func hMyClientDelete(w http.ResponseWriter, r *http.Request, u *User) {
	c := myClient(w, r, u)
	if c == nil {
		return
	}
	if c.SentAt != "" {
		fail(w, 400, "Клиент уже отправлен: удалить его может только директор")
		return
	}
	deleteSalesClient(c)
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- файлы ----------

// takeAttachment: свежезагруженный (через /api/attachments) файл этого пользователя, ещё ни к чему не привязанный.
func takeAttachment(u *User, id int64) bool {
	var kind string
	var by int64
	return db.QueryRow(`SELECT owner_kind,uploaded_by FROM attachments WHERE id=?`, id).Scan(&kind, &by) == nil && kind == "" && by == u.ID
}

// POST /api/my/clients/{id}/files {attachment_id, type: contract|receipt}
func hMyClientFile(w http.ResponseWriter, r *http.Request, u *User) {
	c := myClient(w, r, u)
	if c == nil {
		return
	}
	var in struct {
		AttachmentID int64  `json:"attachment_id"`
		Type         string `json:"type"`
	}
	if readJSON(r, &in) != nil || (in.Type != "contract" && in.Type != "receipt") {
		fail(w, 400, "Укажи, что это: договор или чек")
		return
	}
	if !takeAttachment(u, in.AttachmentID) {
		fail(w, 400, "Файл не найден: загрузи его ещё раз")
		return
	}
	db.Exec(`UPDATE attachments SET owner_kind=?, owner_id=? WHERE id=?`, "cl"+in.Type, c.ID, in.AttachmentID)
	if c.StudentID != nil && studentExists(*c.StudentID) { // уже отправлен — файл сразу в документы студента
		copyAttachmentToDoc(in.AttachmentID, *c.StudentID, in.Type, u.ID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// DELETE /api/my/clients/{id}/files/{aid} — пока клиент не отправлен
func hMyClientFileDelete(w http.ResponseWriter, r *http.Request, u *User) {
	c := myClient(w, r, u)
	if c == nil {
		return
	}
	if c.SentAt != "" {
		fail(w, 400, "Клиент уже отправлен: файл остаётся в его документах")
		return
	}
	aid, _ := strconv.ParseInt(r.PathValue("aid"), 10, 64)
	for _, f := range c.Files {
		if f.ID == aid && f.Payment == 0 {
			removeAttachment(aid)
			writeJSON(w, map[string]any{"ok": true})
			return
		}
	}
	fail(w, 404, "Файл не найден")
}

// POST /api/deals/{id}/payments/{pid}/receipt {attachment_id} — фото чека к оплате (продажник своей сделки или директор)
func hPayReceipt(w http.ResponseWriter, r *http.Request, u *User) {
	dealID := pathID(r)
	pid, _ := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if !u.IsDirector() && !sellerOfDeal(u, dealID) {
		fail(w, 404, "Сделка не найдена")
		return
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM deal_payments WHERE id=? AND deal_id=?`, pid, dealID).Scan(&n)
	if n == 0 {
		fail(w, 404, "Оплата не найдена")
		return
	}
	var in struct {
		AttachmentID int64 `json:"attachment_id"`
	}
	if readJSON(r, &in) != nil || !takeAttachment(u, in.AttachmentID) {
		fail(w, 400, "Файл не найден: загрузи его ещё раз")
		return
	}
	db.Exec(`UPDATE attachments SET owner_kind='payreceipt', owner_id=? WHERE id=?`, pid, in.AttachmentID)
	var sid sql.NullInt64
	db.QueryRow(`SELECT student_id FROM deals WHERE id=?`, dealID).Scan(&sid)
	if sid.Valid && studentExists(sid.Int64) {
		copyAttachmentToDoc(in.AttachmentID, sid.Int64, "receipt", u.ID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

// GET /api/deals/{id}/receipts — фото чеков по оплатам сделки
func hDealReceipts(w http.ResponseWriter, r *http.Request, u *User) {
	dealID := pathID(r)
	if !u.IsDirector() && !sellerOfDeal(u, dealID) {
		fail(w, 404, "Сделка не найдена")
		return
	}
	out := map[string][]attachRef{}
	for pid, l := range dealReceipts(dealID) {
		out[strconv.FormatInt(pid, 10)] = l
	}
	writeJSON(w, out)
}

// copyAttachmentToDoc кладёт копию вложения в документы студента (слот contract / receipt).
// Файл на диске уже зашифрован тем же ключом, поэтому копируется как есть.
func copyAttachmentToDoc(aid, sid int64, slot string, by int64) error {
	var orig, path, mt string
	var size int64
	if err := db.QueryRow(`SELECT orig_name,path,size,mime FROM attachments WHERE id=?`, aid).Scan(&orig, &path, &size, &mt); err != nil {
		return err
	}
	src, err := os.Open(filepath.Join(filesDir, filepath.FromSlash(path)))
	if err != nil {
		return err
	}
	defer src.Close()
	rb := make([]byte, 6)
	rand.Read(rb)
	rel := filepath.Join(strconv.FormatInt(sid, 10), slot+"_"+now().Format("20060102-150405")+"_"+hex.EncodeToString(rb)+safeExt(orig))
	full := filepath.Join(filesDir, rel)
	os.MkdirAll(filepath.Dir(full), 0o755)
	dst, err := os.Create(full)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(full)
		return err
	}
	var ver int
	db.QueryRow(`SELECT COALESCE(MAX(version),0)+1 FROM docs WHERE student_id=? AND slot=? AND app_id=0`, sid, slot).Scan(&ver)
	if _, err := db.Exec(`INSERT INTO docs(student_id,slot,version,orig_name,path,size,mime,uploaded_by,uploaded_at,enc) VALUES(?,?,?,?,?,?,?,?,?,1)`,
		sid, slot, ver, orig, filepath.ToSlash(rel), size, mt, by, nowS()); err != nil {
		os.Remove(full)
		return err
	}
	addHistory(sid, by, "Загружен: "+slotTitle(slot)+" ("+orig+")")
	return nil
}

// ---------- отправка ----------

// POST /api/my/clients/{id}/send — отправить в «Сбор документов»
func hMyClientSend(w http.ResponseWriter, r *http.Request, u *User) {
	c := myClient(w, r, u)
	if c == nil {
		return
	}
	if c.SentAt != "" {
		fail(w, 400, "Клиент уже отправлен")
		return
	}
	var contracts, receipts int
	for _, f := range c.Files {
		if f.Type == "contract" {
			contracts++
		} else {
			receipts++
		}
	}
	var need []string
	if contracts == 0 {
		need = append(need, "договор")
	}
	if receipts == 0 {
		need = append(need, "хотя бы один чек")
	}
	if len(need) > 0 {
		fail(w, 400, "Прикрепи "+strings.Join(need, " и ")+", потом отправляй")
		return
	}
	if c.DealID != nil {
		if m := checkClientDeal(u, c.DealID, c.ID); m != "" {
			fail(w, 400, m+". Выбери другую сделку или спроси директора")
			return
		}
	}
	f := c.Form
	mgr := u.Name
	if sw, err := loadSpWorld(); err == nil {
		if st := sw.staffOfUser(u.ID); st != nil {
			mgr = st.Name
		}
	}
	owner := pickOwner(StDocs)
	res, err := db.Exec(`INSERT INTO students(name,stage_since,created_at,updated_at,collector_id) VALUES(?,?,?,?,?)`, f.Name, nowS(), nowS(), nowS(), owner)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	sid, _ := res.LastInsertId()
	in := studentIn{Name: &f.Name, Phone: &f.Phone, MotherName: &f.MotherName, MotherPhone: &f.MotherPhone, FatherName: &f.FatherName, FatherPhone: &f.FatherPhone,
		University: &f.University, City: &f.City, Program: &f.Program, Intake: &f.Intake, Wish: &f.Wish, Manager: &mgr, Kandas: &f.Kandas, Minor: &f.Minor, School: &f.School}
	applyStudent(sid, &in, u, true)
	s, err := loadStudent(sid)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := moveTo(s, StDocs, 0, owner, u.ID, fmt.Sprintf("Добавлен продажником (%s): этап «%s», ответственный %s", mgr, StageNames[StDocs], userLabel(owner))); err != nil {
		fail(w, 500, err.Error())
		return
	}
	db.Exec(`UPDATE sales_clients SET student_id=?, sent_at=?, archived_at='', updated_at=? WHERE id=?`, sid, nowS(), nowS(), c.ID)
	var failed int
	for _, fl := range c.Files {
		if copyAttachmentToDoc(fl.ID, sid, fl.Type, u.ID) != nil {
			failed++
		}
	}
	if c.DealID != nil {
		linkDeal(*c.DealID, sid, u.ID)
	}
	ownerName := ""
	if owner != nil {
		ownerName = userLabel(owner)
	}
	out := map[string]any{"ok": true, "student_id": sid, "owner": ownerName}
	if failed > 0 {
		out["warning"] = fmt.Sprintf("Клиент отправлен, но %d файл(ов) не скопировались в его документы. Скажи директору.", failed)
	}
	writeJSON(w, out)
}
