package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Файлы ленты и сообщений из хранилища Бугмашины: прикрепляются из папки, повтор не дублирует.
func TestCommsImportFiles(t *testing.T) {
	dir, emp := setupTeam(t)
	id := teamIDs(t, dir)
	profiles := `[{"id":"u-dir","email":"director@x.kz","full_name":"Директор Бугмашины"},{"id":"u-docs","email":"udocs@x.kz","full_name":"Сотрудник docs"}]`
	dms := `[{"id":"m1","sender_id":"u-dir","recipient_id":"u-docs","body":"Посмотри файлы","priority":"normal","created_at":"2026-07-19 09:00:00+00",
		"attachments":[{"kind":"file","mime":"application/pdf","name":"скан.pdf","path":"u1/a-1.pdf","size":9},{"kind":"image","name":"потерян.jpg","path":"u1/нет.jpg"}]}]`
	posts := `[{"id":"p1","author_id":"u-docs","author_name":"Сотрудник docs","body":"Фото с выезда","created_at":"2026-08-01 09:00:00+00",
		"media":[{"kind":"image","mime":"image/jpeg","name":"выезд.jpg","path":"u2/b-2.jpg","size":5}]}]`
	pdf := []byte("%PDF-1.4 тестовый файл")
	jpg := []byte("\xff\xd8\xff\xe0 тест")
	store := t.TempDir()
	for p, b := range map[string][]byte{"message-files/u1/a-1.pdf": pdf, "feed-media/u2/b-2.jpg": jpg, "documents/other/x.pdf": pdf} {
		os.MkdirAll(filepath.Dir(filepath.Join(store, p)), 0o755)
		os.WriteFile(filepath.Join(store, p), b, 0o644)
	}
	send := func(commit bool, folder string, tables map[string]string) map[string]any {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		if commit {
			w.WriteField("commit", "1")
		}
		w.WriteField("dir", folder)
		for name, data := range tables {
			fw, _ := w.CreateFormFile("file", name)
			fw.Write([]byte(data))
		}
		w.Close()
		req, _ := http.NewRequest("POST", dir.srv.URL+"/api/comms/import", &buf)
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", w.FormDataContentType())
		res, err := dir.h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		jsonDecode(res, &m)
		if res.StatusCode != 200 {
			t.Fatalf("перенос: %d %v", res.StatusCode, m)
		}
		return m
	}
	count := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM attachments`).Scan(&n)
		return
	}
	dmBody := func() string {
		dm := rowsOf(emp["docs"].ok("GET", fmt.Sprintf("/api/chats/dm/%d", id["director"]), nil))
		if len(dm) != 1 {
			t.Fatalf("переписка: %v", dm)
		}
		return fmt.Sprint(dm[0]["body"])
	}

	// 1) сообщения перенесли раньше без папки: в тексте пометка обо всех файлах
	send(true, "", map[string]string{"user_profiles.json": profiles, "direct_messages.json": dms})
	if b := dmBody(); !strings.Contains(b, "скан.pdf") || !strings.Contains(b, "потерян.jpg") || count() != 0 {
		t.Fatalf("без папки: %q, файлов %d", b, count())
	}

	// неверная папка — понятная ошибка, ничего не записано
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("dir", "не/полный/путь")
	fw, _ := w.CreateFormFile("file", "feed_posts.json")
	fw.Write([]byte(posts))
	w.Close()
	req, _ := http.NewRequest("POST", dir.srv.URL+"/api/comms/import", &buf)
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	if res, _ := dir.h.Do(req); res.StatusCode != 400 {
		t.Fatalf("неполный путь: %d", res.StatusCode)
	}

	all := map[string]string{"user_profiles.json": profiles, "direct_messages.json": dms, "feed_posts.json": posts}
	// 2) предпросмотр с папкой: два файла нашлись, один нет; ничего не записано
	rep := send(false, store, all)
	if num(rep["files_found"]) != 2 || num(rep["files_left"]) != 1 || num(rep["dir_files"]) != 3 || rep["done"] == true || count() != 0 {
		t.Fatalf("предпросмотр с папкой: %v, файлов %d", rep, count())
	}
	files, _ := os.ReadDir(filepath.Join(filesDir, "chat"))
	if len(files) != 0 {
		t.Fatal("предпросмотр записал файлы на диск")
	}

	// 3) перенос: файл прикреплён к старому сообщению (пометка о нём ушла) и к новой записи ленты
	rep = send(true, store, all)
	if num(rep["files_attached"]) != 2 || count() != 2 {
		t.Fatalf("перенос с папкой: %v, файлов %d", rep, count())
	}
	if b := dmBody(); b != "Посмотри файлы\n[файл не перенесён: потерян.jpg]" {
		t.Fatalf("пометка в сообщении: %q", b)
	}
	var msgAtt, postAtt int64
	db.QueryRow(`SELECT a.id FROM attachments a JOIN messages m ON m.id=a.owner_id WHERE a.owner_kind='msg' AND m.ext_id='m1'`).Scan(&msgAtt)
	db.QueryRow(`SELECT a.id FROM attachments a JOIN feed_posts p ON p.id=a.owner_id WHERE a.owner_kind='post' AND p.ext_id='p1'`).Scan(&postAtt)
	if msgAtt == 0 || postAtt == 0 {
		t.Fatal("файлы прикреплены не к тем записям")
	}
	var body string
	db.QueryRow(`SELECT body FROM feed_posts WHERE ext_id='p1'`).Scan(&body)
	if body != "Фото с выезда" {
		t.Fatalf("текст записи ленты: %q", body)
	}
	// на диске зашифровано, директор открывает исходный файл, получатель видит файл в сообщении
	var rel string
	db.QueryRow(`SELECT path FROM attachments WHERE id=?`, msgAtt).Scan(&rel)
	onDisk, _ := os.ReadFile(filepath.Join(filesDir, filepath.FromSlash(rel)))
	if len(onDisk) == 0 || bytes.Contains(onDisk, []byte("тестовый файл")) {
		t.Fatal("файл на диске не зашифрован")
	}
	if code, b := dir.raw(fmt.Sprintf("/api/attachments/%d", msgAtt), ""); code != 200 || !bytes.Equal(b, pdf) {
		t.Fatalf("директор открывает файл: %d", code)
	}
	if code, b := emp["docs"].raw(fmt.Sprintf("/api/attachments/%d", msgAtt), "empty"); code != 200 || !bytes.Equal(b, pdf) {
		t.Fatalf("получатель открывает файл: %d", code)
	}
	if code, _ := emp["apply"].raw(fmt.Sprintf("/api/attachments/%d", msgAtt), "empty"); code != 404 {
		t.Fatalf("чужой сотрудник не видит файл из чужой переписки: %d", code)
	}

	// 4) повтор: ничего не прикрепляется ещё раз
	rep = send(true, store, all)
	if num(rep["files_found"]) != 0 || num(rep["files_already"]) != 2 || count() != 2 {
		t.Fatalf("повторный перенос: %v, файлов %d", rep, count())
	}
	if b := dmBody(); b != "Посмотри файлы\n[файл не перенесён: потерян.jpg]" {
		t.Fatalf("пометка после повтора: %q", b)
	}

	// 5) ZIP вместо папки (файлы внутри ещё одной папки): новая запись ленты находит свой файл
	zp := filepath.Join(t.TempDir(), "хранилище.zip")
	zf, _ := os.Create(zp)
	zw := zip.NewWriter(zf)
	fw, _ = zw.Create("storage/feed-media/u3/c-3.png")
	fw.Write([]byte("\x89PNG тест"))
	zw.Close()
	zf.Close()
	posts2 := `[{"id":"p2","author_id":"u-docs","body":"Ещё фото","created_at":"2026-08-02 09:00:00+00","media":[{"name":"c.png","path":"u3/c-3.png"}]}]`
	rep = send(true, zp, map[string]string{"user_profiles.json": profiles, "feed_posts.json": posts2})
	if num(rep["files_attached"]) != 1 || count() != 3 {
		t.Fatalf("из ZIP: %v, файлов %d", rep, count())
	}
}
