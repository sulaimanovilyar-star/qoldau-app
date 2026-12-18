package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"testing"
)

func diskStaff(t *testing.T, dir *client, login, role string) (*client, int64) {
	t.Helper()
	m := dir.ok("POST", "/api/users", map[string]any{"login": login, "name": "Сотр " + login, "role": role, "password": "Parol-" + login + "-2026"})
	c := newClient(t, dir.srv)
	c.ok("POST", "/api/login", map[string]string{"login": login, "password": "Parol-" + login + "-2026"})
	return c, num(m["id"])
}

func (c *client) diskUpload(folder int64, name string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("folder", fmt.Sprint(folder))
	fw, _ := w.CreateFormFile("file", name)
	fw.Write(data)
	w.Close()
	req, _ := http.NewRequest("POST", c.srv.URL+"/api/disk/upload", &buf)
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

// «Диск»: личные «Мои загрузки» — папки, файлы, права, журнал.
func TestDisk(t *testing.T) {
	diskUploadOpen = true // кладём файлы в «Диск» для проверки; кнопки «Загрузить файл» у сотрудников нет с 18.12.2026
	t.Cleanup(func() { diskUploadOpen = false })
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Ерлан", "password": "Dir-test-2026x"})

	c1, _ := diskStaff(t, dir, "bota", "docs")
	c2, _ := diskStaff(t, dir, "aruzhan", "apply")

	// пусто в начале
	if d := c1.ok("GET", "/api/disk", nil); len(d["nodes"].([]any)) != 0 {
		t.Fatalf("новый диск не пуст: %v", d["nodes"])
	}

	// создать папку
	fid := int64(num(c1.ok("POST", "/api/disk/folder", map[string]any{"parent": 0, "name": "Паспорта"})["id"]))
	if fid == 0 {
		t.Fatal("папка не создалась")
	}
	// папка видна
	if d := c1.ok("GET", "/api/disk", nil); len(d["nodes"].([]any)) != 1 {
		t.Fatalf("папка не появилась: %v", d["nodes"])
	}

	// загрузить файл в папку
	if code, m := c1.diskUpload(fid, "scan.pdf", []byte("%PDF-1.4 hello disk")); code != 200 {
		t.Fatalf("загрузка в папку → %d %v", code, m)
	}
	// файл виден внутри папки, но не в корне
	if d := c1.ok("GET", fmt.Sprintf("/api/disk?folder=%d", fid), nil); len(d["nodes"].([]any)) != 1 {
		t.Fatalf("файл не в папке: %v", d["nodes"])
	}
	if d := c1.ok("GET", "/api/disk", nil); len(d["nodes"].([]any)) != 1 { // только папка
		t.Fatalf("в корне лишнее: %v", d["nodes"])
	}

	// неверное имя папки — отказ
	c1.no("POST", "/api/disk/folder", map[string]any{"parent": 0, "name": "плохое/имя"})

	// переименовать папку
	c1.ok("PATCH", fmt.Sprintf("/api/disk/%d", fid), map[string]any{"name": "Документы"})

	// загрузить файл в корень и перенести в папку
	_, mf := c1.diskUpload(0, "invite.pdf", []byte("%PDF-1.4 invite"))
	docID := int64(num(mf["id"]))
	c1.ok("POST", fmt.Sprintf("/api/disk/%d/move", docID), map[string]any{"parent": fid})
	if d := c1.ok("GET", fmt.Sprintf("/api/disk?folder=%d", fid), nil); len(d["nodes"].([]any)) != 2 {
		t.Fatalf("после переноса в папке не 2 файла: %v", d["nodes"])
	}

	// папку нельзя перенести в саму себя
	c1.no("POST", fmt.Sprintf("/api/disk/%d/move", fid), map[string]any{"parent": fid})

	// чужой сотрудник не видит и не трогает
	if d := c2.ok("GET", "/api/disk", nil); len(d["nodes"].([]any)) != 0 {
		t.Fatalf("сотрудник видит чужие загрузки: %v", d["nodes"])
	}
	c2.no("PATCH", fmt.Sprintf("/api/disk/%d", fid), map[string]any{"name": "Взлом"})
	c2.no("DELETE", fmt.Sprintf("/api/disk/%d", docID), nil)

	// директор видит чужие загрузки через ?user
	var u1 int64
	db.QueryRow(`SELECT owner_id FROM disk_nodes WHERE id=?`, fid).Scan(&u1)
	if d := dir.ok("GET", fmt.Sprintf("/api/disk?user=%d", u1), nil); len(d["nodes"].([]any)) != 1 {
		t.Fatalf("директор не видит загрузки сотрудника: %v", d["nodes"])
	}

	// удалить папку — вместе с файлами внутри
	c1.ok("DELETE", fmt.Sprintf("/api/disk/%d", fid), nil)
	var left int
	db.QueryRow(`SELECT COUNT(*) FROM disk_nodes WHERE owner_id=?`, u1).Scan(&left)
	if left != 0 {
		t.Fatalf("после удаления папки осталось узлов: %d", left)
	}

	// действия записаны в журнал
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action LIKE 'Диск:%'`).Scan(&n)
	if n < 4 {
		t.Fatalf("журнал «Диска» пуст или неполон: %d записей", n)
	}
}

// «Загрузить файл» в «Диске» убран (Iliyar, 2026-12-18): файл с компьютера не принимается ни у сотрудника, ни у директора.
func TestDiskUploadClosed(t *testing.T) {
	srv := setupServer(t)
	dir := newClient(t, srv)
	dir.ok("POST", "/api/setup", map[string]string{"name": "Ерлан", "password": "Dir-test-2026x"})
	c1, _ := diskStaff(t, dir, "bota", "docs")
	for _, c := range []*client{c1, dir} {
		if code, m := c.diskUpload(0, "scan.pdf", []byte("%PDF-1.4 hello disk")); code != 403 {
			t.Fatalf("загрузка с компьютера принята: %d %v", code, m)
		}
		if d := c.ok("GET", "/api/disk", nil); len(d["nodes"].([]any)) != 0 {
			t.Fatalf("в «Диске» появился файл: %v", d["nodes"])
		}
	}
	// папки создавать можно
	c1.ok("POST", "/api/disk/folder", map[string]any{"parent": 0, "name": "Паспорта"})
}
