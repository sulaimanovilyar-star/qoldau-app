package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Номер договора подставляется сам: следующий по компании (у договоров сквозная нумерация 1, 2, 3…).
// Считаем по последним договорам, чтобы одна старая опечатка (например 1818 вместо 581) не сбила счёт.
// Номер можно поменять руками, но один номер у двух клиентов не сохраняется.

const contractRecent = 30 // сколько последних договоров смотреть при подсчёте следующего номера

type contractQ interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// contractKey — номер для сравнения: без «№», «#», пробелов и регистра.
func contractKey(s string) string {
	return strings.ToLower(strings.NewReplacer("№", "", "#", "", " ", "").Replace(strings.TrimSpace(s)))
}

// nextContractNo — следующий свободный номер: самый большой из последних договоров + 1.
func nextContractNo(q contractQ) string {
	rows, err := q.Query(`SELECT contract_no FROM deals WHERE contract_no<>'' ORDER BY date DESC, id DESC`)
	if err != nil {
		return ""
	}
	defer rows.Close()
	max, seen := 0, 0
	for rows.Next() && seen < contractRecent {
		var s string
		rows.Scan(&s)
		n, err := strconv.Atoi(contractKey(s))
		if err != nil || n <= 0 {
			continue
		}
		seen++
		if n > max {
			max = n
		}
	}
	rows.Close()
	next := max + 1
	for contractTaken(q, strconv.Itoa(next), 0) { // вдруг номер уже стоит у старого договора
		next++
	}
	return strconv.Itoa(next)
}

// contractTaken: есть ли такой номер у другой сделки (кроме exceptID).
func contractTaken(q contractQ, no string, exceptID int64) bool {
	key := contractKey(no)
	if key == "" {
		return false
	}
	rows, err := q.Query(`SELECT contract_no FROM deals WHERE contract_no<>'' AND id<>?`, exceptID)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		rows.Scan(&s)
		if contractKey(s) == key {
			return true
		}
	}
	return false
}

// pickContractNo решает, какой номер записать сделке id. auto — номер подставлен программой и не менялся:
// тогда занятый номер (кто-то успел раньше) молча меняется на следующий свободный.
func pickContractNo(tx *sql.Tx, id int64, v string, auto bool) (string, string) {
	if v == "" && auto {
		return nextContractNo(tx), ""
	}
	if v == "" {
		return "", ""
	}
	var old string
	tx.QueryRow(`SELECT contract_no FROM deals WHERE id=?`, id).Scan(&old)
	if contractKey(old) == contractKey(v) || !contractTaken(tx, v, id) {
		return v, ""
	}
	if auto {
		return nextContractNo(tx), ""
	}
	return "", fmt.Sprintf("Номер договора %s уже есть у другого клиента. Поставь другой номер", v)
}

// GET /api/deals/next-no — следующий номер договора для формы «Новая сделка» (директор, администратор, продажник).
func hNextContractNo(w http.ResponseWriter, r *http.Request, u *User) {
	if !salesRole(u.Role) && !fullRole(u.Role) {
		fail(w, 403, "Нет доступа")
		return
	}
	writeJSON(w, map[string]any{"next": nextContractNo(db)})
}
