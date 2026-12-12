package main

// Данные таблиц в архиве pg_dump — в текстовом формате COPY: строка на запись, поля через табуляцию,
// \N — пусто (NULL), спецсимволы экранированы обратной косой чертой.
// Чтобы выгрузка выглядела как экспорт таблицы из Supabase, значения получают типы из CREATE TABLE:
// числа — числами, да/нет — true/false, json/jsonb — вложенным JSON, массивы — массивами.

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Вид значения колонки.
const (
	kText = iota
	kNum
	kBool
	kJSON
	kArrText
	kArrNum
	kArrBool
)

var copyRe = regexp.MustCompile(`(?s)^COPY\s+(?:"?([A-Za-z0-9_]+)"?\.)?"?([A-Za-z0-9_]+)"?\s*\((.*)\)\s+FROM\s+stdin`)

// parseCopyStmt: «COPY public.documents (id, title, "position") FROM stdin;» → documents, [id title position].
func parseCopyStmt(s string) (string, []string, error) {
	m := copyRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", nil, errors.New("не понял COPY: " + s)
	}
	var cols []string
	for _, c := range splitTop(m[3]) {
		cols = append(cols, unquoteIdent(strings.TrimSpace(c)))
	}
	return m[2], cols, nil
}

func unquoteIdent(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return strings.ReplaceAll(s[1:len(s)-1], `""`, `"`)
	}
	return s
}

// scanTop проходит строку и вызывает fn для символов верхнего уровня — не внутри
// "имён" и 'строк' (удвоенная кавычка внутри — просто две смены состояния). depth — глубина скобок.
func scanTop(s string, fn func(i, depth int) bool) {
	depth := 0
	inD, inS := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inD:
			if c == '"' {
				inD = false
			}
			continue
		case inS:
			if c == '\'' {
				inS = false
			}
			continue
		case c == '"':
			inD = true
			continue
		case c == '\'':
			inS = true
			continue
		case c == '(':
			depth++
		case c == ')':
			depth--
		}
		if !fn(i, depth) {
			return
		}
	}
}

// splitTop делит по запятым верхнего уровня (не внутри скобок и кавычек).
func splitTop(s string) []string {
	var out []string
	start := 0
	scanTop(s, func(i, depth int) bool {
		if s[i] == ',' && depth == 0 {
			out = append(out, s[start:i])
			start = i + 1
		}
		return true
	})
	return append(out, s[start:])
}

// columnKinds разбирает «CREATE TABLE x (…);» и сообщает вид каждой колонки.
func columnKinds(defn string) map[string]int {
	out := map[string]int{}
	open, close := -1, -1
	scanTop(defn, func(i, depth int) bool {
		if defn[i] == '(' && depth == 1 && open < 0 {
			open = i
		}
		if defn[i] == ')' && depth == 0 && open >= 0 {
			close = i
			return false
		}
		return true
	})
	if open < 0 || close <= open {
		return out
	}
	for _, part := range splitTop(defn[open+1 : close]) {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		up := strings.ToUpper(p)
		if strings.HasPrefix(up, "CONSTRAINT ") || strings.HasPrefix(up, "PRIMARY KEY") || strings.HasPrefix(up, "UNIQUE") ||
			strings.HasPrefix(up, "CHECK") || strings.HasPrefix(up, "FOREIGN KEY") || strings.HasPrefix(up, "EXCLUDE") {
			continue
		}
		var name, rest string
		if p[0] == '"' {
			end := strings.Index(p[1:], `"`)
			if end < 0 {
				continue
			}
			name, rest = p[1:end+1], strings.TrimSpace(p[end+2:])
		} else {
			f := strings.Fields(p)
			if len(f) < 2 {
				continue
			}
			name, rest = f[0], strings.TrimSpace(p[len(f[0]):])
		}
		out[name] = typeKind(strings.ToLower(rest))
	}
	return out
}

func typeKind(t string) int {
	arr := false
	// тип — до DEFAULT / NOT NULL / GENERATED …
	s := " " + strings.ToLower(t) + " "
	cut := len(s)
	for _, stop := range []string{" default ", " not null ", " null ", " generated ", " collate ", " constraint ", " primary key ", " unique ", " references ", " check "} {
		if i := strings.Index(s, stop); i >= 0 && i < cut {
			cut = i
		}
	}
	t = strings.TrimSpace(s[:cut])
	if strings.HasSuffix(t, "[]") {
		arr, t = true, strings.TrimSuffix(t, "[]")
	}
	t = strings.TrimPrefix(t, "public.")
	k := kText
	switch {
	case t == "json" || t == "jsonb":
		k = kJSON
	case t == "boolean" || t == "bool":
		k = kBool
	case t == "smallint" || t == "integer" || t == "bigint" || t == "int" || t == "int2" || t == "int4" || t == "int8" ||
		t == "real" || t == "double precision" || t == "float4" || t == "float8" || strings.HasPrefix(t, "numeric") || strings.HasPrefix(t, "decimal"):
		k = kNum
	}
	if arr {
		switch k {
		case kNum:
			return kArrNum
		case kBool:
			return kArrBool
		}
		return kArrText
	}
	return k
}

// unescapeCopy раскрывает экранирование поля COPY.
func unescapeCopy(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		switch n := s[i]; n {
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'v':
			b.WriteByte('\v')
		case 'x':
			j := i + 1
			for j < len(s) && j < i+3 && isHex(s[j]) {
				j++
			}
			if j == i+1 {
				b.WriteByte('x')
				continue
			}
			v, _ := strconv.ParseUint(s[i+1:j], 16, 8)
			b.WriteByte(byte(v))
			i = j - 1
		default:
			if n >= '0' && n <= '7' {
				j := i
				for j < len(s) && j < i+3 && s[j] >= '0' && s[j] <= '7' {
					j++
				}
				v, _ := strconv.ParseUint(s[i:j], 8, 16)
				b.WriteByte(byte(v))
				i = j - 1
				continue
			}
			b.WriteByte(n) // \\ и любой другой символ — сам символ
		}
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// parsePGArray: {a,"b c",NULL} → элементы (nil — NULL). Многомерные массивы не разбираются (ok=false).
func parsePGArray(s string) ([]*string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return nil, false
	}
	body := s[1 : len(s)-1]
	var out []*string
	if strings.TrimSpace(body) == "" {
		return out, true
	}
	i := 0
	for i <= len(body) {
		if i < len(body) && body[i] == '{' {
			return nil, false
		}
		if i < len(body) && body[i] == '"' {
			var b strings.Builder
			i++
			for i < len(body) && body[i] != '"' {
				if body[i] == '\\' && i+1 < len(body) {
					i++
				}
				b.WriteByte(body[i])
				i++
			}
			if i >= len(body) {
				return nil, false
			}
			i++ // закрывающая кавычка
			v := b.String()
			out = append(out, &v)
		} else {
			j := i
			for j < len(body) && body[j] != ',' {
				j++
			}
			v := strings.TrimSpace(body[i:j])
			if v == "NULL" {
				out = append(out, nil)
			} else {
				out = append(out, &v)
			}
			i = j
		}
		if i >= len(body) {
			break
		}
		if body[i] != ',' {
			return nil, false
		}
		i++
	}
	return out, true
}

var numRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

func jsonScalar(kind int, v string) []byte {
	switch kind {
	case kNum:
		if numRe.MatchString(v) { // NaN, Infinity и т. п. останутся строкой
			return []byte(v)
		}
	case kBool:
		switch v {
		case "t", "true":
			return []byte("true")
		case "f", "false":
			return []byte("false")
		}
	case kJSON:
		if json.Valid([]byte(v)) {
			return []byte(v)
		}
	}
	b, _ := json.Marshal(v)
	return b
}

// jsonValue — значение поля COPY в JSON по виду колонки.
func jsonValue(kind int, raw string) []byte {
	if raw == `\N` {
		return []byte("null")
	}
	v := unescapeCopy(raw)
	switch kind {
	case kArrText, kArrNum, kArrBool:
		el, ok := parsePGArray(v)
		if !ok {
			b, _ := json.Marshal(v)
			return b
		}
		ek := map[int]int{kArrText: kText, kArrNum: kNum, kArrBool: kBool}[kind]
		var b bytes.Buffer
		b.WriteByte('[')
		for i, e := range el {
			if i > 0 {
				b.WriteByte(',')
			}
			if e == nil {
				b.WriteString("null")
			} else {
				b.Write(jsonScalar(ek, *e))
			}
		}
		b.WriteByte(']')
		return b.Bytes()
	}
	return jsonScalar(kind, v)
}

// copyRows делит данные COPY на записи и поля (поля ещё не раскрыты).
func copyRows(data []byte) [][]string {
	var rows [][]string
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line == `\.` {
			continue
		}
		rows = append(rows, strings.Split(line, "\t"))
	}
	return rows
}
