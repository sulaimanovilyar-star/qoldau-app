package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// РОП: клиента продажника своего отдела — в архив и обратно, черновик — удалить; чужой отдел — нельзя.
func TestRopClientArchiveDelete(t *testing.T) {
	setClock(t, "2026-12-15 11:00:00")
	dir, _ := setupTeam(t)
	s1 := addSeller(t, dir, "asel", "Асель Тестова")
	s3 := addSeller(t, dir, "other3", "Чужой Отделов")
	dir.ok("POST", "/api/users", map[string]any{"login": "rustem", "name": "Рустем Руководов", "role": "rop", "password": "passrustem", "salary": 300000})
	rop := newClient(t, dir.srv)
	rop.ok("POST", "/api/login", map[string]string{"login": "rustem", "password": "passrustem"})
	rop.ok("GET", "/api/my/sales", nil) // карточка РОП
	dept := func(name string) int64 {
		res, _ := db.Exec(`INSERT INTO sp_depts(name,kind,created_at) VALUES(?,'sales',?)`, name, nowS())
		id, _ := res.LastInsertId()
		return id
	}
	a, b := dept("Отдел А"), dept("Отдел Б")
	for login, d := range map[string]int64{"rustem": a, "asel": a, "other3": b} {
		db.Exec(`UPDATE sp_staff SET dept_id=? WHERE user_id=(SELECT id FROM users WHERE login=?)`, d, login)
	}
	draft := num(s1.ok("POST", "/api/my/clients", map[string]any{"name": "Черновик Асели"})["id"])
	sent := num(s1.ok("POST", "/api/my/clients", map[string]any{"name": "Отправленный Асели"})["id"])
	db.Exec(`UPDATE sales_clients SET sent_at=? WHERE id=?`, nowS(), sent)
	other := num(s3.ok("POST", "/api/my/clients", map[string]any{"name": "Черновик Чужого"})["id"])
	path := func(id int64) string { return fmt.Sprintf("/api/team/clients/%d", id) }

	rop.ok("POST", path(draft)+"/archive", map[string]any{"archived": true})
	m := rop.ok("GET", "/api/team/sales?month=2026-12", nil)
	raw, _ := json.Marshal(m["clients"])
	if !strings.Contains(string(raw), `"archived":true`) {
		t.Fatalf("РОП не видит, что клиент в архиве: %s", raw)
	}
	_, _, list := s1.do("GET", "/api/my/clients", nil)
	mine, _ := json.Marshal(list)
	if !strings.Contains(string(mine), `"archived_at":"2026-12-15`) {
		t.Fatalf("продажник не видит, что клиент в архиве: %s", mine)
	}
	rop.ok("POST", path(draft)+"/archive", map[string]any{"archived": false})
	// отправленного — только в архив, удалить нельзя
	if e := rop.no("DELETE", path(sent), nil); !strings.Contains(e, "Убери его в архив") {
		t.Fatalf("удаление отправленного: %q", e)
	}
	rop.ok("POST", path(sent)+"/archive", map[string]any{"archived": true})
	// черновик — удалить
	rop.ok("DELETE", path(draft), nil)
	if db.QueryRow(`SELECT 1 FROM sales_clients WHERE id=?`, draft).Scan(new(int)) == nil {
		t.Fatal("черновик не удалён")
	}
	// чужой отдел и не РОП — нельзя
	rop.no("POST", path(other)+"/archive", map[string]any{"archived": true})
	rop.no("DELETE", path(other), nil)
	s1.no("POST", path(sent)+"/archive", map[string]any{"archived": false})
	s1.no("DELETE", path(sent), nil)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action LIKE 'РОП%' AND detail LIKE '%Асели%'`).Scan(&n)
	if n < 4 {
		t.Fatalf("в журнале записей РОП: %d", n)
	}
}
