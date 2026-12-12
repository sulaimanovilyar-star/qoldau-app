// bmdump — выгрузка таблиц из архива базы Бугмашины (pg_dump -Fc из Supabase) в JSON
// для импорта в Qoldau. Работает без интернета и ничего никуда не отправляет.
//
//	go run ./tools/bmdump -in E:\...\easy-pay-reports_261211.backup -list
//	go run ./tools/bmdump -in E:\...\easy-pay-reports_261211.backup -out E:\bugmashina-files\tables
//
// Каждая таблица — отдельный файл <таблица>.json: массив записей, как при экспорте таблицы из Supabase.
// Дополнительно: receipts_as_documents.json — чеки клиентов (client_receipts) в виде таблицы documents,
// чтобы их перенёс готовый импорт «Документы → Перенос из Бугмашины» (тип «Чек / оплата»).
// Распознанный текст документов (ocr_text, extracted — там данные паспортов) не выгружается без -keep-ocr.
// Таблицы Telegram-бота (qoldau_bot_*) и журнал audit_log не выгружаются: в Qoldau им некуда переноситься.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Колонки, которые не выгружаются (если не указан -keep-ocr).
var ocrCols = map[string]map[string]bool{
	"documents": {"ocr_text": true, "extracted": true},
}

// Не выгружаются: Telegram-бот (qoldau_bot_*) и внутренний журнал Бугмашины audit_log
// (сотни тысяч строк «до/после» без места в Qoldau — у Qoldau свой журнал). В архиве они остаются.
func skipTable(t string) bool { return strings.HasPrefix(t, "qoldau_bot_") || t == "audit_log" }

type tableData struct {
	name string
	cols []string
}

func main() {
	in := flag.String("in", "", "архив базы Бугмашины (.backup)")
	out := flag.String("out", "", "папка для JSON-файлов")
	list := flag.Bool("list", false, "только показать таблицы и число записей")
	keepOCR := flag.Bool("keep-ocr", false, "выгрузить и распознанный текст документов (ocr_text, extracted)")
	storage := flag.String("storage", "", "необязательно: папка с файлами хранилища (client-receipts/…) — найти файлы чеков без записи в базе")
	flag.Parse()
	if *in == "" || (*out == "" && !*list) {
		fmt.Fprintln(os.Stderr, "нужно: -in <архив .backup> и -out <папка> (или -list)")
		os.Exit(2)
	}
	if err := run(*in, *out, *storage, *list, *keepOCR); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run(in, out, storage string, list, keepOCR bool) error {
	f, err := os.Open(in)
	if err != nil {
		return err
	}
	defer f.Close()
	a, err := openArchive(f)
	if err != nil {
		return err
	}
	fmt.Printf("Архив: база %q, pg_dump %s, сжатие %s, записей в оглавлении: %d\n", a.DBName, a.Dumped, compName(a.comp), len(a.Toc))

	kinds := map[string]map[string]int{}
	data := map[int64]tableData{}
	for _, e := range a.Toc {
		switch e.Desc {
		case "ENCODING":
			if !strings.Contains(strings.ToUpper(e.Defn), "UTF8") {
				return errors.New("кодировка базы не UTF8: " + strings.TrimSpace(e.Defn))
			}
		case "TABLE":
			if e.Namespace == "public" {
				kinds[e.Tag] = columnKinds(e.Defn)
			}
		case "TABLE DATA":
			if e.Namespace == "public" && e.CopyStmt != "" {
				name, cols, err := parseCopyStmt(e.CopyStmt)
				if err != nil {
					return err
				}
				data[e.DumpID] = tableData{name, cols}
			}
		}
	}
	if !list {
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
	}

	type stat struct {
		rows    int
		written bool
	}
	stats := map[string]*stat{}
	err = a.eachData(func(id int64, b []byte) error {
		t, ok := data[id]
		if !ok {
			return nil
		}
		rows := copyRows(b)
		st := &stat{rows: len(rows)}
		stats[t.name] = st
		if list || skipTable(t.name) {
			return nil
		}
		drop := map[string]bool{}
		if !keepOCR {
			drop = ocrCols[t.name]
		}
		if err := writeTable(filepath.Join(out, t.name+".json"), t.name, t.cols, kinds[t.name], rows, drop); err != nil {
			return err
		}
		// то же в CSV (как выгружает Supabase): перенос обучения принимает только CSV
		if err := writeCSV(filepath.Join(out, "csv", t.name+".csv"), t.cols, kinds[t.name], rows, drop); err != nil {
			return fmt.Errorf("таблица %s, CSV: %w", t.name, err)
		}
		st.written = true
		return nil
	})
	if err != nil {
		return err
	}

	names := make([]string, 0, len(stats))
	for n := range stats {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s := stats[n]
		note := ""
		if !list && !s.written {
			note = "  (не выгружается)"
		}
		fmt.Printf("  %-32s %6d%s\n", n, s.rows, note)
	}
	if list {
		return nil
	}
	if s := stats["client_receipts"]; s != nil && s.written {
		rep, err := receiptsAsDocuments(filepath.Join(out, "client_receipts.json"), filepath.Join(out, "receipts_as_documents.json"), storage)
		if err != nil {
			return fmt.Errorf("чеки: %w", err)
		}
		fmt.Printf("Чеки для импорта документов: receipts_as_documents.json, %d шт.", rep.total)
		if rep.orphans > 0 {
			fmt.Printf(" (из них файлов без записи в базе, клиент — по папке: %d)", rep.orphans)
		}
		fmt.Println()
		for _, s := range rep.skipped {
			fmt.Println("  файл чека пропущен, клиента не определить:", s)
		}
	}
	fmt.Println("Готово:", out)
	return nil
}

func compName(c int) string {
	return map[int]string{compNone: "нет", compGzip: "gzip", compLZ4: "lz4", compZstd: "zstd"}[c]
}

// writeTable пишет записи таблицы в JSON-массив (поля — в порядке колонок).
func writeTable(path, table string, cols []string, kinds map[string]int, rows [][]string, drop map[string]bool) error {
	var b bytes.Buffer
	b.WriteString("[\n")
	for ri, r := range rows {
		if len(r) != len(cols) {
			return fmt.Errorf("таблица %s, запись %d: %d полей вместо %d", table, ri+1, len(r), len(cols))
		}
		if ri > 0 {
			b.WriteString(",\n")
		}
		b.WriteByte('{')
		first := true
		for i, c := range cols {
			if drop[c] {
				continue
			}
			if !first {
				b.WriteByte(',')
			}
			first = false
			k, _ := json.Marshal(c)
			b.Write(k)
			b.WriteByte(':')
			b.Write(jsonValue(kinds[c], r[i]))
		}
		b.WriteByte('}')
	}
	b.WriteString("\n]\n")
	if !json.Valid(b.Bytes()) {
		return fmt.Errorf("таблица %s: получился неверный JSON", table)
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// writeCSV пишет таблицу в CSV с заголовком: пусто — NULL, true/false, массивы и JSON — текстом JSON.
func writeCSV(path string, cols []string, kinds map[string]int, rows [][]string, drop map[string]bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	head := []string{}
	for _, c := range cols {
		if !drop[c] {
			head = append(head, c)
		}
	}
	w.Write(head)
	for _, r := range rows {
		rec := make([]string, 0, len(head))
		for i, c := range cols {
			if drop[c] {
				continue
			}
			v := ""
			if r[i] != `\N` {
				switch kinds[c] {
				case kText, kNum:
					v = unescapeCopy(r[i])
				default: // bool, json, массивы: из готового JSON-значения
					raw := jsonValue(kinds[c], r[i])
					var s string
					if json.Unmarshal(raw, &s) == nil {
						v = s
					} else {
						v = string(raw)
					}
				}
			}
			rec = append(rec, v)
		}
		w.Write(rec)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

type receiptsReport struct {
	total, orphans int
	skipped        []string
}

// receiptsAsDocuments превращает чеки клиентов в записи таблицы documents (тип «receipt»).
// id получают приставку «rcpt:», чтобы не совпасть с id документов; путь — с папкой хранилища client-receipts.
// Если указана папка хранилища, файлы чеков без записи в базе тоже попадают в список: Бугмашина кладёт чеки
// в папку клиента, поэтому клиент берётся у других чеков из той же папки (если он там один).
func receiptsAsDocuments(src, dst, storage string) (receiptsReport, error) {
	var rep receiptsReport
	raw, err := os.ReadFile(src)
	if err != nil {
		return rep, err
	}
	var rows []map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&rows); err != nil {
		return rep, err
	}
	str := func(v any) string {
		if s, ok := v.(string); ok {
			return s
		}
		return ""
	}
	type doc struct {
		ID             string `json:"id"`
		Title          string `json:"title"`
		Category       string `json:"category"`
		StoragePath    string `json:"storage_path"`
		Filename       string `json:"filename"`
		MimeType       string `json:"mime_type,omitempty"`
		SizeBytes      any    `json:"size_bytes,omitempty"`
		UploadedByName string `json:"uploaded_by_name,omitempty"`
		CreatedAt      string `json:"created_at,omitempty"`
		ClientID       string `json:"client_id,omitempty"`
		ClientName     string `json:"client_name,omitempty"`
	}
	out := []doc{}
	known := map[string]bool{} // путь внутри хранилища в нижнем регистре
	type who struct{ id, name string }
	byFolder := map[string]map[who]bool{}
	for _, r := range rows {
		id, sp := str(r["id"]), strings.TrimPrefix(str(r["storage_path"]), "/")
		if id == "" || sp == "" {
			continue
		}
		if !strings.HasPrefix(sp, "client-receipts/") {
			sp = "client-receipts/" + sp
		}
		known[strings.ToLower(sp)] = true
		if parts := strings.Split(sp, "/"); len(parts) == 3 {
			f := strings.ToLower(parts[1])
			if byFolder[f] == nil {
				byFolder[f] = map[who]bool{}
			}
			byFolder[f][who{str(r["client_id"]), str(r["client_name"])}] = true
		}
		out = append(out, doc{ID: "rcpt:" + id, Title: "Чек об оплате", Category: "receipt", StoragePath: sp,
			Filename: str(r["filename"]), MimeType: str(r["mime_type"]), SizeBytes: r["size_bytes"],
			UploadedByName: str(r["uploaded_by_name"]), CreatedAt: str(r["created_at"]),
			ClientID: str(r["client_id"]), ClientName: str(r["client_name"])})
	}
	if storage != "" {
		base := filepath.Join(storage, "client-receipts")
		err := filepath.WalkDir(base, func(p string, de os.DirEntry, err error) error {
			if err != nil || de.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(storage, p)
			rel = filepath.ToSlash(rel)
			if known[strings.ToLower(rel)] {
				return nil
			}
			parts := strings.Split(rel, "/")
			var owner []who
			if len(parts) == 3 {
				for w := range byFolder[strings.ToLower(parts[1])] {
					owner = append(owner, w)
				}
			}
			if len(owner) != 1 || owner[0].name == "" {
				rep.skipped = append(rep.skipped, rel)
				return nil
			}
			info, _ := de.Info()
			var size any
			if info != nil {
				size = info.Size()
			}
			out = append(out, doc{ID: "rcpt-file:" + rel, Title: "Чек об оплате (файл без записи в базе Бугмашины)", Category: "receipt",
				StoragePath: rel, Filename: parts[len(parts)-1], SizeBytes: size, ClientID: owner[0].id, ClientName: owner[0].name})
			rep.orphans++
			return nil
		})
		if err != nil {
			return rep, err
		}
	}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		return rep, err
	}
	rep.total = len(out)
	return rep, os.WriteFile(dst, append(b, '\n'), 0o644)
}
