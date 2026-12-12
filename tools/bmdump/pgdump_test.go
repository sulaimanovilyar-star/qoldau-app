package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// ---------- сборка маленького архива pg_dump -Fc для проверки ----------

type aw struct{ bytes.Buffer }

func (w *aw) int(v int64) {
	if v < 0 {
		w.WriteByte(1)
		v = -v
	} else {
		w.WriteByte(0)
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	w.Write(b[:])
}

func (w *aw) str(s string) { w.int(int64(len(s))); w.WriteString(s) }
func (w *aw) null()        { w.int(-1) }

type testEntry struct {
	id                         int64
	tag, desc, defn, copy, nsp string
}

func (w *aw) entry(e testEntry) {
	w.int(e.id)
	if e.desc == "TABLE DATA" {
		w.int(1)
	} else {
		w.int(0)
	}
	w.str("0")
	w.str("0")
	w.str(e.tag)
	w.str(e.desc)
	w.int(2) // section
	w.str(e.defn)
	w.str("")     // drop
	w.str(e.copy) // copyStmt
	w.str(e.nsp)
	w.str("")      // tablespace
	w.str("heap")  // tableam
	w.int(114)     // relkind 'r'
	w.str("owner") // owner
	w.str("false")
	w.str("1") // зависимость
	w.null()
	w.WriteByte(3) // нет данных по смещению
	w.Write(make([]byte, 8))
}

// zstdRaw — кадр zstd из одного несжатого блока (так проще всего получить настоящий zstd без кодировщика).
func zstdRaw(p []byte) []byte {
	if len(p) > 255 {
		panic("слишком длинно для теста")
	}
	b := []byte{0x28, 0xb5, 0x2f, 0xfd, 0x20, byte(len(p))}
	h := uint32(1 | len(p)<<3) // последний блок, тип Raw
	b = append(b, byte(h), byte(h>>8), byte(h>>16))
	return append(b, p...)
}

func buildArchive(t *testing.T, comp byte, tables map[int64][]byte, entries []testEntry) []byte {
	var w aw
	w.WriteString("PGDMP")
	w.Write([]byte{1, 16, 0, 4, 8, 1, comp})
	for i := 0; i < 7; i++ {
		w.int(1)
	}
	w.str("postgres")
	w.str("17.0")
	w.str("18.7")
	w.int(int64(len(entries)))
	for _, e := range entries {
		w.entry(e)
	}
	for _, e := range entries {
		data, ok := tables[e.id]
		if !ok {
			continue
		}
		var packed []byte
		switch comp {
		case compNone:
			packed = data
		case compGzip:
			var z bytes.Buffer
			zw := zlib.NewWriter(&z)
			zw.Write(data)
			zw.Close()
			packed = z.Bytes()
		case compZstd:
			packed = zstdRaw(data)
		}
		w.WriteByte(blkData)
		w.int(e.id)
		// данные кусками, как пишет pg_dump
		for len(packed) > 0 {
			n := min(len(packed), 7)
			w.int(int64(n))
			w.Write(packed[:n])
			packed = packed[n:]
		}
		w.int(0)
	}
	return w.Bytes()
}

const testDefn = `CREATE TABLE public.docs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    n integer,
    ok boolean DEFAULT false NOT NULL,
    meta jsonb DEFAULT '{"a": "x, (y)"}'::jsonb,
    tags text[],
    "position" text,
    sum numeric(12,2)
);`

func TestArchiveToJSON(t *testing.T) {
	copyData := "1\t5\tt\t{\"k\": [1, 2]}\t{a,\"b c\",NULL}\tтекст\\tс табом\\nи строкой\t12.50\n" +
		"2\t\\N\tf\t\\N\t{}\t\\\\слэш\t-3\n"
	entries := []testEntry{
		{id: 1, tag: "ENCODING", desc: "ENCODING", defn: "SET client_encoding = 'UTF8';\n"},
		{id: 2, tag: "docs", desc: "TABLE", defn: testDefn, nsp: "public"},
		{id: 3, tag: "docs", desc: "TABLE DATA", copy: `COPY public.docs (id, n, ok, meta, tags, "position", sum) FROM stdin;` + "\n", nsp: "public"},
	}
	want := `[{"id":"1","n":5,"ok":true,"meta":{"k":[1,2]},"tags":["a","b c",null],"position":"текст\tс табом\nи строкой","sum":12.50},` +
		`{"id":"2","n":null,"ok":false,"meta":null,"tags":[],"position":"\\слэш","sum":-3}]`
	var wantV any
	if err := json.Unmarshal([]byte(want), &wantV); err != nil {
		t.Fatal(err)
	}
	for _, comp := range []byte{compNone, compGzip, compZstd} {
		arch := buildArchive(t, comp, map[int64][]byte{3: []byte(copyData)}, entries)
		dir := t.TempDir()
		in := filepath.Join(dir, "x.backup")
		os.WriteFile(in, arch, 0o644)
		out := filepath.Join(dir, "out")
		if err := run(in, out, "", false, false); err != nil {
			t.Fatalf("сжатие %d: %v", comp, err)
		}
		got, err := os.ReadFile(filepath.Join(out, "docs.json"))
		if err != nil {
			t.Fatal(err)
		}
		c, err := os.ReadFile(filepath.Join(out, "csv", "docs.csv"))
		wantCSV := "id,n,ok,meta,tags,position,sum\n" +
			"1,5,true,\"{\"\"k\"\": [1, 2]}\",\"[\"\"a\"\",\"\"b c\"\",null]\",\"текст\tс табом\nи строкой\",12.50\n" +
			"2,,false,,[],\\слэш,-3\n"
		if err != nil || string(c) != wantCSV {
			t.Fatalf("сжатие %d, CSV:\n%q\nждали\n%q", comp, c, wantCSV)
		}
		var gotV any
		if err := json.Unmarshal(got, &gotV); err != nil {
			t.Fatalf("сжатие %d: неверный JSON: %v\n%s", comp, err, got)
		}
		if !reflect.DeepEqual(gotV, wantV) {
			t.Fatalf("сжатие %d:\nполучено %s\nожидали  %s", comp, got, want)
		}
	}
}

func TestArchiveErrors(t *testing.T) {
	if _, err := openArchive(strings.NewReader("NOTPG")); err == nil {
		t.Fatal("не архив — должна быть ошибка")
	}
	old := []byte("PGDMP\x01\x0b\x00\x04\x08\x01")
	if _, err := openArchive(bytes.NewReader(old)); err == nil || !strings.Contains(err.Error(), "не поддерживается") {
		t.Fatalf("старая версия: %v", err)
	}
	// обрезанный архив
	arch := buildArchive(t, compNone, map[int64][]byte{3: []byte("1\n")}, []testEntry{
		{id: 2, tag: "docs", desc: "TABLE", defn: testDefn, nsp: "public"},
		{id: 3, tag: "docs", desc: "TABLE DATA", copy: "COPY public.docs (id) FROM stdin;", nsp: "public"},
	})
	a, err := openArchive(bytes.NewReader(arch[:len(arch)-3]))
	if err == nil {
		err = a.eachData(func(int64, []byte) error { return nil })
	}
	if err == nil {
		t.Fatal("обрезанный архив — должна быть ошибка")
	}
	// не та кодировка
	enc := buildArchive(t, compNone, nil, []testEntry{{id: 1, tag: "ENCODING", desc: "ENCODING", defn: "SET client_encoding = 'WIN1251';"}})
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x"), enc, 0o644)
	if err := run(filepath.Join(dir, "x"), filepath.Join(dir, "o"), "", false, false); err == nil {
		t.Fatal("кодировка не UTF8 — должна быть ошибка")
	}
}

func TestDropAndSkip(t *testing.T) {
	entries := []testEntry{
		{id: 2, tag: "documents", desc: "TABLE", defn: "CREATE TABLE public.documents (id text, ocr_text text, extracted jsonb);", nsp: "public"},
		{id: 3, tag: "documents", desc: "TABLE DATA", copy: "COPY public.documents (id, ocr_text, extracted) FROM stdin;", nsp: "public"},
		{id: 4, tag: "qoldau_bot_messages", desc: "TABLE", defn: "CREATE TABLE public.qoldau_bot_messages (id text);", nsp: "public"},
		{id: 5, tag: "qoldau_bot_messages", desc: "TABLE DATA", copy: "COPY public.qoldau_bot_messages (id) FROM stdin;", nsp: "public"},
	}
	arch := buildArchive(t, compNone, map[int64][]byte{3: []byte("d1\tпаспорт 123\t{\"iin\": \"1\"}\n"), 5: []byte("m1\n")}, entries)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x"), arch, 0o644)
	out := filepath.Join(dir, "o")
	if err := run(filepath.Join(dir, "x"), out, "", false, false); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(out, "documents.json"))
	if strings.Contains(string(got), "паспорт") || strings.Contains(string(got), "iin") || !strings.Contains(string(got), `"d1"`) {
		t.Fatalf("распознанный текст не должен выгружаться: %s", got)
	}
	if _, err := os.Stat(filepath.Join(out, "qoldau_bot_messages.json")); err == nil {
		t.Fatal("таблицы бота не выгружаются")
	}
}

func TestUnescapeCopy(t *testing.T) {
	for in, want := range map[string]string{
		`a\tb\nc\\d`: "a\tb\nc\\d",
		`\101\x42`:   "AB",
		`\r\b\f\v`:   "\r\b\f\v",
		`без`:        "без",
		`x\`:         `x\`,
		`\q`:         "q",
	} {
		if got := unescapeCopy(in); got != want {
			t.Errorf("%q → %q, ждали %q", in, got, want)
		}
	}
}

func TestPGArray(t *testing.T) {
	s := func(v string) *string { return &v }
	cases := []struct {
		in   string
		want []*string
		ok   bool
	}{
		{`{}`, nil, true},
		{`{a,b}`, []*string{s("a"), s("b")}, true},
		{`{"a,b","c\"d",NULL,"NULL"}`, []*string{s("a,b"), s(`c"d`), nil, s("NULL")}, true},
		{`{{1,2},{3,4}}`, nil, false},
		{`not`, nil, false},
	}
	for _, c := range cases {
		got, ok := parsePGArray(c.in)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v", c.in, got, ok)
		}
	}
}

func TestColumnKinds(t *testing.T) {
	got := columnKinds(testDefn)
	want := map[string]int{"id": kText, "n": kNum, "ok": kBool, "meta": kJSON, "tags": kArrText, "position": kText, "sum": kNum}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	name, cols, err := parseCopyStmt(`COPY public.employees (id, "position", salary) FROM stdin;`)
	if err != nil || name != "employees" || !reflect.DeepEqual(cols, []string{"id", "position", "salary"}) {
		t.Fatalf("%s %v %v", name, cols, err)
	}
}

func TestReceiptsAsDocuments(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "client_receipts.json")
	os.WriteFile(src, []byte(`[
		{"id":"r1","client_id":"s1","client_name":"Клиент Один","storage_path":"c_aa/1.jpeg","filename":"чек.jpeg","mime_type":"image/jpeg","size_bytes":10,"created_at":"2026-01-02 10:00:00+00"},
		{"id":"r2","client_id":"s2","client_name":"Клиент Два","storage_path":"client-receipts/c_bb/2.pdf","filename":"2.pdf"}
	]`), 0o644)
	st := filepath.Join(dir, "storage", "client-receipts")
	for _, f := range []string{"c_aa/1.jpeg", "c_aa/забытый.jpeg", "c_bb/2.pdf", "test-client/x.pdf"} {
		os.MkdirAll(filepath.Dir(filepath.Join(st, f)), 0o755)
		os.WriteFile(filepath.Join(st, f), []byte("x"), 0o644)
	}
	dst := filepath.Join(dir, "out.json")
	rep, err := receiptsAsDocuments(src, dst, filepath.Join(dir, "storage"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.total != 3 || rep.orphans != 1 || len(rep.skipped) != 1 || rep.skipped[0] != "client-receipts/test-client/x.pdf" {
		t.Fatalf("%+v", rep)
	}
	var docs []map[string]any
	b, _ := os.ReadFile(dst)
	json.Unmarshal(b, &docs)
	byID := map[string]map[string]any{}
	for _, d := range docs {
		byID[d["id"].(string)] = d
	}
	if d := byID["rcpt:r1"]; d["storage_path"] != "client-receipts/c_aa/1.jpeg" || d["category"] != "receipt" || d["client_id"] != "s1" {
		t.Fatalf("%v", d)
	}
	if d := byID["rcpt:r2"]; d["storage_path"] != "client-receipts/c_bb/2.pdf" {
		t.Fatalf("путь с папкой не должен удваиваться: %v", d)
	}
	if d := byID["rcpt-file:client-receipts/c_aa/забытый.jpeg"]; d == nil || d["client_id"] != "s1" || d["client_name"] != "Клиент Один" {
		t.Fatalf("файл без записи — клиент по папке: %v", byID)
	}
}
