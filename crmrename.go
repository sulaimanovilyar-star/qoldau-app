package main

// CRM связывает сделки, контакты, компании и задачи с менеджером по имени (поле manager), план
// продаж и раздача заявок — тоже по имени. Поэтому:
//   - у двух работающих сотрудников не может быть одинакового ФИО (иначе при «только свои» каждый
//     видит сделки другого) — nameTaken;
//   - при переименовании сотрудника его имя меняется во всех записях CRM — crmRenameManager
//     (иначе он перестаёт видеть свои сделки).

import (
	"encoding/json"
	"strings"
)

// nameTaken: у другого работающего сотрудника (не except) уже такое ФИО.
func nameTaken(name string, except int64) bool {
	n := normName(name)
	if n == "" {
		return false
	}
	rows, err := db.Query(`SELECT id,name FROM users WHERE id<>? AND active=1 AND deleted=0 AND role<>'pending'`, except)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var nm string
		if rows.Scan(&id, &nm) == nil && normName(nm) == n {
			return true
		}
	}
	return false
}

const nameTakenText = "Сотрудник с таким ФИО уже работает. Чтобы их не путали (в CRM сделки привязаны к имени), впиши ФИО полностью или добавь отличие, например «(2)»"

// crmRenameManager меняет имя менеджера old → new во всех записях CRM и в раздаче заявок.
// Возвращает, сколько записей изменено.
func crmRenameManager(old, new string) int {
	if normName(old) == "" || normName(old) == normName(new) {
		return 0
	}
	is := func(v any) bool { s, ok := v.(string); return ok && normName(s) == normName(old) }
	// заменяет имя в полях, где CRM хранит менеджера: manager, mgr, m (план продаж) и списки managers
	var walk func(v any) (any, bool)
	walk = func(v any) (any, bool) {
		changed := false
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				switch {
				case (k == "manager" || k == "mgr" || k == "m") && is(x):
					t[k] = new
					changed = true
				case k == "managers":
					if a, ok := x.([]any); ok {
						for i := range a {
							if is(a[i]) {
								a[i] = new
								changed = true
							}
						}
					}
				default:
					if y, c := walk(x); c {
						t[k] = y
						changed = true
					}
				}
			}
		case []any:
			for i := range t {
				if y, c := walk(t[i]); c {
					t[i] = y
					changed = true
				}
			}
		}
		return v, changed
	}
	n := crmRenameDocs(old, new, walk)
	// раздача заявок из соцсетей: список менеджеров — тоже имена. Замок заявок — уже после замка CRM
	// (обработка заявок берёт их в порядке «заявки → CRM», обратный порядок здесь мог бы всё повесить)
	leadsMu.Lock()
	c := leadsLoad()
	ch := false
	for i, x := range c.Managers {
		if normName(x) == normName(old) {
			c.Managers[i] = new
			ch = true
		}
	}
	if ch {
		leadsSave(c)
	}
	leadsMu.Unlock()
	return n
}

func crmRenameDocs(old, new string, walk func(any) (any, bool)) int {
	crmMu.Lock()
	defer crmMu.Unlock()
	rows, err := db.Query(`SELECT col,id,data FROM crm_docs WHERE deleted=0 AND instr(lower(data), lower(?))>0`, strings.TrimSpace(old))
	if err != nil {
		return 0
	}
	type doc struct{ col, id, data string }
	var docs []doc
	for rows.Next() {
		var d doc
		if rows.Scan(&d.col, &d.id, &d.data) == nil {
			docs = append(docs, d)
		}
	}
	rows.Close()
	n := 0
	for _, d := range docs {
		var m any
		if json.Unmarshal([]byte(d.data), &m) != nil {
			continue
		}
		if _, c := walk(m); !c {
			continue
		}
		out, err := json.Marshal(m)
		if err != nil {
			continue
		}
		seq := crmCurSeq() + 1 // окна CRM узнают об изменении, как обычно
		if _, err := db.Exec(`UPDATE crm_docs SET data=?, seq=? WHERE col=? AND id=?`, string(out), seq, d.col, d.id); err == nil {
			crmSeq = seq
			n++
		}
	}
	return n
}
