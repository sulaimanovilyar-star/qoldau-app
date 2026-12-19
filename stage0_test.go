package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	mrand "math/rand"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// Сервер с директором и сотрудником каждой должности.
func setupTeam(t *testing.T) (dir *client, emp map[string]*client) {
	srv := setupServer(t)
	dir = newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"password": "Dir-test-2026x"})
	emp = map[string]*client{}
	for _, r := range []string{"docs", "apply", "visa", "travel", "study"} {
		dir.ok("POST", "/api/users", map[string]any{"login": "u" + r, "name": "Сотрудник " + r, "role": r, "password": "pass" + r})
		c := newClient(t, srv)
		c.ok("POST", "/api/login", map[string]string{"login": "u" + r, "password": "pass" + r})
		emp[r] = c
	}
	return
}

func TestFieldsByRole(t *testing.T) {
	dir, emp := setupTeam(t)
	r := emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Тест", "phone": "+7701", "mother_name": "Мама", "mother_phone": "+7702", "manager": "Продажник Асель", "university": "Пекинский"})
	sid := int64(r["id"].(float64))
	dir.ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"price": 1500000, "dir_note": "секрет", "inv_univ": "Уханьский", "inv_no": "JW-1"})
	// сотрудник не может поставить сумму
	emp["docs"].ok("PATCH", fmt.Sprintf("/api/students/%d", sid), map[string]any{"price": 1})
	s := stu(student(dir, sid))
	if s["price"].(float64) != 1500000 || s["dir_note"] != "секрет" {
		t.Fatalf("директор должен видеть сумму и заметку: %v", s)
	}
	b, _ := json.Marshal(student(emp["docs"], sid))
	if strings.Contains(string(b), "1500000") || strings.Contains(string(b), "секрет") || strings.Contains(string(b), "JW-1") {
		t.Fatalf("сбор документов видит лишнее: %s", b)
	}
	if !strings.Contains(string(b), "Продажник Асель") {
		t.Fatal("сбор документов должен видеть продажника")
	}
	// переводим студента к визовому отделу («Виза и вылет»: с 18.12.2026 ведёт и вылет — видит родителей), но не продажника и не сумму
	var visaID int64
	for _, x := range dir.list("/api/users") {
		if u := x.(map[string]any); u["role"] == "visa" {
			visaID = int64(u["id"].(float64))
		}
	}
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": 2, "sub": 0, "owner_id": visaID})
	b, _ = json.Marshal(student(emp["visa"], sid))
	for _, bad := range []string{"Продажник", "1500000", "секрет", "Пекинский"} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("визовый отдел видит %q: %s", bad, b)
		}
	}
	if !strings.Contains(string(b), "JW-1") {
		t.Fatal("визовый отдел должен видеть приглашение")
	}
	b, _ = json.Marshal(emp["visa"].list("/api/students"))
	if strings.Contains(string(b), "1500000") || strings.Contains(string(b), "Продажник") {
		t.Fatalf("в списке лишние поля: %s", b)
	}
	// вузы-партнёры: меняет только директор; не отдел продаж видит лишь вуз, город, программу и срок — без цены (partners.go)
	dir.ok("POST", "/api/partners", map[string]any{"program": "Бакалавриат: экономика", "name": "Уханьский", "city": "Ухань", "price": "3 500 000", "deadline": "2027-03-15", "specialties": "Экономист\nЮрист"})
	dir.no("POST", "/api/partners", map[string]any{"program": "Магистратура", "name": "Плохая дата", "city": "Ухань", "deadline": "15 марта"})
	if ep := emp["visa"].list("/api/partners"); len(ep) != 1 || ep[0].(map[string]any)["price"] != nil || ep[0].(map[string]any)["specialties"] != nil || ep[0].(map[string]any)["deadline"] != "2027-03-15" || ep[0].(map[string]any)["program"] != "Бакалавриат: экономика" {
		t.Fatalf("вузы глазами сотрудника: %v", ep)
	}
	emp["docs"].no("POST", "/api/partners", map[string]any{"program": "X", "name": "X", "city": "X"})
	p := dir.list("/api/partners")
	if len(p) != 1 || p[0].(map[string]any)["students"].(float64) != 1 {
		t.Fatalf("партнёры: %v", p)
	}
}

func TestAuditAndForgotten(t *testing.T) {
	dir, emp := setupTeam(t)
	r := emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Забытый"})
	sid := int64(r["id"].(float64))
	student(emp["docs"], sid)
	student(emp["docs"], sid) // повтор в течение 2 минут не дублируется
	emp["docs"].no("DELETE", fmt.Sprintf("/api/students/%d", sid), nil)
	bad := newClient(t, dir.srv)
	bad.no("POST", "/api/login", map[string]string{"login": "udocs", "password": "wrong"})

	a := dir.ok("GET", "/api/audit", nil)
	rows := a["rows"].([]any)
	count := map[string]int{}
	for _, x := range rows {
		m := x.(map[string]any)
		count[m["action"].(string)]++
	}
	if count["Открыл карточку студента"] != 1 || count["Добавил студента"] != 1 || count["Неудачный вход"] != 1 || count["Удалил студента"] != 0 {
		t.Fatalf("журнал: %v", count)
	}
	emp["docs"].no("GET", "/api/audit", nil)
	// отказ директорского действия сотруднику: проверка прав срабатывает раньше журнала, поэтому записи нет
	if f := dir.ok("GET", "/api/audit?kind=fail", nil); f["total"].(float64) != 1 {
		t.Fatalf("ошибки: %v", f)
	}

	// забытый клиент
	old := "2026-01-05 10:00:00"
	db.Exec(`UPDATE students SET updated_at=? WHERE id=?`, old, sid)
	db.Exec(`UPDATE history SET created_at=? WHERE student_id=?`, old, sid)
	s := stu(student(emp["docs"], sid))
	if s["forgotten"] != true {
		t.Fatalf("студент должен быть забытым: %v", s)
	}
	sum := dir.ok("GET", "/api/summary", nil)
	if len(sum["forgotten"].([]any)) != 1 {
		t.Fatalf("сводка: %v", sum["forgotten"])
	}
	emp["docs"].ok("POST", fmt.Sprintf("/api/students/%d/comments", sid), map[string]any{"text": "позвонила"})
	if stu(student(emp["docs"], sid))["forgotten"] == true {
		t.Fatal("после комментария студент больше не забытый")
	}
}

func (c *client) get(path string, hdr map[string]string) (int, []byte, http.Header) {
	req, _ := http.NewRequest("GET", c.srv.URL+path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header
}

func TestEncryptionRoundtrip(t *testing.T) {
	dir := t.TempDir()
	dataDir, filesDir = dir, dir
	fileKey = nil
	if err := loadOrCreateKey(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 100, encChunk - 1, encChunk, encChunk + 1, 3*encChunk + 777, 4 * encChunk} {
		plain := make([]byte, n)
		rand.Read(plain)
		p := filepath.Join(dir, fmt.Sprintf("f%d", n))
		os.WriteFile(p, plain, 0o644)
		if err := encryptFile(p); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(p)
		if bytes.Contains(raw, plain[:1]) && n > 1000 && bytes.Contains(raw, plain[:64]) {
			t.Fatal("на диске виден исходный текст")
		}
		rs, size, c, err := openDoc(p)
		if err != nil || size != int64(n) {
			t.Fatalf("n=%d size=%d err=%v", n, size, err)
		}
		got, err := io.ReadAll(rs)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("n=%d расшифровка не совпала: %v", n, err)
		}
		// случайная перемотка
		for i := 0; i < 20; i++ {
			off := mrand.Int63n(int64(n))
			rs.Seek(off, io.SeekStart)
			buf := make([]byte, 5000)
			k, _ := io.ReadFull(rs, buf)
			if !bytes.Equal(buf[:k], plain[off:off+int64(k)]) {
				t.Fatalf("n=%d перемотка на %d сломана", n, off)
			}
		}
		c.Close()
		// испорченный файл не открывается
		raw[len(raw)-1] ^= 1
		os.WriteFile(p, raw, 0o644)
		rs, _, c, _ = openDoc(p)
		if _, err := io.ReadAll(rs); err == nil {
			t.Fatal("испорченный файл должен давать ошибку")
		}
		c.Close()
	}
	// без ключа при зашифрованных файлах новый ключ не создаётся
	os.Remove(keyPath())
	fileKey = nil
	if err := loadOrCreateKey(); err == nil {
		t.Fatal("должна быть ошибка: ключа нет, а файлы зашифрованы")
	}
}

func testJPEG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for x := 0; x < 300; x++ {
		for y := 0; y < 200; y++ {
			img.Set(x, y, color.RGBA{200, 220, 255, 255})
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

func TestDocsViewOnly(t *testing.T) {
	dir, emp := setupTeam(t)
	docs := emp["docs"]
	r := docs.ok("POST", "/api/students", map[string]any{"name": "Док"})
	sid := int64(r["id"].(float64))
	pdf := []byte("%PDF-1.4 секретный паспорт 1234567")
	if code, m := docs.upload(sid, "b0", "pass.pdf", pdf); code != 200 {
		t.Fatal(m)
	}
	if code, _ := docs.upload(sid, "b1", "id.docx", []byte("PK...")); code == 200 {
		t.Fatal("docx не должен загружаться")
	}
	if code, m := docs.upload(sid, "b6", "photo.jpg", testJPEG()); code != 200 {
		t.Fatal(m)
	}
	// на диске зашифровано
	filepath.Walk(filesDir, func(p string, info os.FileInfo, err error) error {
		if !info.IsDir() {
			b, _ := os.ReadFile(p)
			if bytes.Contains(b, []byte("секретный")) || !bytes.HasPrefix(b, []byte(encMagic)) {
				t.Fatalf("файл %s не зашифрован", p)
			}
		}
		return nil
	})
	d := student(docs, sid)
	var pdfID, jpgID int64
	for _, x := range d["docs"].([]any) {
		m := x.(map[string]any)
		if m["slot"] == "b0" {
			pdfID = int64(m["id"].(float64))
		} else {
			jpgID = int64(m["id"].(float64))
		}
	}
	// сотрудник: прямая ссылка (новая вкладка) не открывает PDF
	if code, _, _ := docs.get(fmt.Sprintf("/api/docs/%d", pdfID), map[string]string{"Sec-Fetch-Dest": "document"}); code != 403 {
		t.Fatalf("PDF по прямой ссылке: %d", code)
	}
	if code, _, _ := docs.get(fmt.Sprintf("/api/docs/%d?dl=1", pdfID), nil); code != 403 {
		t.Fatalf("скачивание сотрудником: %d", code)
	}
	code, b, _ := docs.get(fmt.Sprintf("/api/docs/%d", pdfID), map[string]string{"Sec-Fetch-Dest": "empty"})
	if code != 200 || !bytes.Equal(b, pdf) {
		t.Fatalf("просмотр в программе: %d %q", code, b)
	}
	// фото приходит с водяным знаком (другие байты, JPEG)
	code, b, h := docs.get(fmt.Sprintf("/api/docs/%d", jpgID), map[string]string{"Sec-Fetch-Dest": "document"})
	if code != 200 || h.Get("Content-Type") != "image/jpeg" || bytes.Equal(b, testJPEG()) {
		t.Fatalf("фото с водяным знаком: %d %s", code, h.Get("Content-Type"))
	}
	// директор скачивает оригинал
	code, b, h = dir.get(fmt.Sprintf("/api/docs/%d?dl=1", pdfID), nil)
	if code != 200 || !bytes.Equal(b, pdf) || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Fatalf("директор: %d %s", code, h.Get("Content-Disposition"))
	}
	// перемотка (Range) работает на зашифрованном файле
	code, b, _ = dir.get(fmt.Sprintf("/api/docs/%d", pdfID), map[string]string{"Range": "bytes=5-7"})
	if code != 206 || string(b) != string(pdf[5:8]) {
		t.Fatalf("range: %d %q", code, b)
	}
	// просмотры записаны в журнал
	a := dir.ok("GET", "/api/audit?kind=view", nil)
	if a["total"].(float64) < 3 {
		t.Fatalf("журнал просмотров: %v", a["total"])
	}
}

func TestBackupHourlyAndSecondCopy(t *testing.T) {
	dir, _ := setupTeam(t)
	d2 := t.TempDir()
	dir.ok("POST", "/api/settings", map[string]string{"backup_dir2": d2})
	dir.ok("POST", "/api/backup", nil)
	m, _ := filepath.Glob(filepath.Join(d2, "db", "qoldau-*.db.enc"))
	if len(m) != 1 {
		t.Fatalf("во второй папке нет копии: %v", m)
	}
	// чистка: свежие все, старые по одной в день, очень старые удаляются
	pd := t.TempDir()
	mk := func(t0 time.Time) string {
		n := "qoldau-" + t0.Format("2006-01-02_15-04") + ".db"
		os.WriteFile(filepath.Join(pd, n), []byte("x"), 0o644)
		return n
	}
	n := now()
	fresh := []string{mk(n.Add(-1 * time.Hour)), mk(n.Add(-2 * time.Hour)), mk(n.Add(-30 * time.Hour))}
	d5a, d5b := mk(n.AddDate(0, 0, -5).Add(-1*time.Hour)), mk(n.AddDate(0, 0, -5).Add(-3*time.Hour))
	if d5a[7:17] != d5b[7:17] {
		d5b = mk(n.AddDate(0, 0, -5).Add(-1*time.Hour - time.Minute)) // тот же день
	}
	old := mk(n.AddDate(0, 0, -60))
	pruneBackups(pd, 30)
	exists := func(f string) bool { _, err := os.Stat(filepath.Join(pd, f)); return err == nil }
	for _, f := range fresh {
		if !exists(f) {
			t.Fatalf("свежая копия удалена: %s", f)
		}
	}
	if !exists(d5a) || exists(d5b) {
		t.Fatalf("за старый день должна остаться одна (поздняя) копия: %v %v", exists(d5a), exists(d5b))
	}
	if exists(old) {
		t.Fatal("копия старше 30 дней должна удалиться")
	}
}

func (c *client) uploadFile(path, name string, data []byte) (int, map[string]any) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", name)
	fw.Write(data)
	w.Close()
	req, _ := http.NewRequest("POST", c.srv.URL+path, &buf)
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func TestImportExcel(t *testing.T) {
	dir, emp := setupTeam(t)
	emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Уже Есть", "phone": "+7 700 000 00 14"})
	f := excelize.NewFile()
	rows := [][]any{
		{"Список студентов 2026"},
		{"№", "ФИО", "Номер телефона", "Мама", "Тел. мамы", "Вуз", "Менеджер продаж", "Статус", "Сумма", "Дата регистрации"},
		{1, "Ким Диана", "87000000011", "Ольга", "87010000001", "Уханьский", "Асель", "виза", "1 500 000", 46400},
		{2, "Оспанов Нурлан", "+7 700 000 00 12", "", "", "Харбин", "Марат", "", "", ""},
		{3, "уже есть", "87000000014", "", "", "", "", "Сбор документов", "", ""},
		{4, "", "87000000000", "", "", "", "", "", "", ""},
		{5, "Странный Этап", "", "", "", "", "", "космос", "abc", "32.13.2026"},
	}
	for i, r := range rows {
		for j, v := range r {
			c, _ := excelize.CoordinatesToCellName(j+1, i+1)
			f.SetCellValue("Sheet1", c, v)
		}
	}
	var b bytes.Buffer
	f.Write(&b)
	emp["docs"].no("POST", "/api/import/commit", map[string]any{"token": "x"})
	code, p := dir.uploadFile("/api/import/preview", "students.xlsx", b.Bytes())
	if code != 200 {
		t.Fatalf("preview: %d %v", code, p)
	}
	if p["total"].(float64) != 5 || p["dup"].(float64) != 1 || p["bad"].(float64) != 1 {
		t.Fatalf("итоги: total=%v dup=%v bad=%v", p["total"], p["dup"], p["bad"])
	}
	r0 := p["rows"].([]any)[0].(map[string]any)
	v := r0["vals"].(map[string]any)
	if v["mother_phone"] != "87010000001" || v["manager"] != "Асель" || r0["stage"].(float64) != 2 || r0["price"].(float64) != 1500000 || v["inv_reg"] != "2027-01-13" {
		t.Fatalf("строка 1 распознана неверно: %v", r0)
	}
	if errs := p["rows"].([]any)[4].(map[string]any)["errors"].([]any); len(errs) != 3 {
		t.Fatalf("ошибки строки 5: %v", errs)
	}
	res := dir.ok("POST", "/api/import/commit", map[string]any{"token": p["token"], "default_stage": 1})
	if res["created"].(float64) != 3 || res["skipped"].(float64) != 2 {
		t.Fatalf("импорт: %v", res)
	}
	dir.no("POST", "/api/import/commit", map[string]any{"token": p["token"]}) // второй раз нельзя
	all := dir.list("/api/students")
	found := false
	for _, x := range all {
		s := x.(map[string]any)
		if s["name"] == "Ким Диана" {
			found = true
			if s["stage"].(float64) != 2 || s["price"].(float64) != 1500000 || s["owner_id"] == nil {
				t.Fatalf("Ким Диана: %v", s)
			}
		}
		if s["name"] == "Оспанов Нурлан" && s["stage"].(float64) != 1 {
			t.Fatal("этап по умолчанию не применился")
		}
	}
	if !found {
		t.Fatal("студент не создан")
	}
	// CSV через точку с запятой (так сохраняет русский Excel)
	csvData := "\ufeffФИО студента;Телефон;Этап\nАбенов Тимур;87000000015;Учится\n"
	code, p = dir.uploadFile("/api/import/preview", "s.csv", []byte(csvData))
	if code != 200 || p["ok"].(float64) != 1 || p["rows"].([]any)[0].(map[string]any)["stage"].(float64) != 4 {
		t.Fatalf("csv: %d %v", code, p)
	}
	// шаблон скачивается
	if code, b, _ := dir.get("/api/import/template", nil); code != 200 || len(b) < 1000 {
		t.Fatalf("шаблон: %d", code)
	}
}
