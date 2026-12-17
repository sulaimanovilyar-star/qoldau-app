package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Импорт текущих студентов из Excel (только директор).
// Шаг 1: директор загружает файл, программа сама узнаёт столбцы и показывает, что получится.
// Шаг 2: директор подтверждает, студенты создаются и уходят ответственным своих этапов.

type importField struct {
	Key   string
	Title string
	Match func(h string) bool
}

func has(h string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(h, p) {
			return true
		}
	}
	return false
}

// Порядок важен: более точные правила раньше общих.
var importFields = []importField{
	{"mother_phone", "Телефон мамы", func(h string) bool { return has(h, "мам", "мать") && has(h, "тел", "номер") }},
	{"father_phone", "Телефон папы", func(h string) bool { return has(h, "пап", "отец", "отца") && has(h, "тел", "номер") }},
	{"mother_name", "Мама", func(h string) bool { return has(h, "мам", "мать") }},
	{"father_name", "Папа", func(h string) bool { return has(h, "пап", "отец", "отца") }},
	{"inv_univ", "Вуз из приглашения", func(h string) bool { return has(h, "вуз") && has(h, "приглаш", "зачисл") }},
	{"inv_no", "Номер приглашения / JW202", func(h string) bool { return has(h, "jw", "номер приглаш") }},
	{"inv_reg", "Дата регистрации", func(h string) bool { return has(h, "регистрац") }},
	{"inv_arr", "Заезд", func(h string) bool { return has(h, "заезд", "прибыт", "приезд") }},
	{"flight", "Рейс", func(h string) bool { return has(h, "рейс", "билет") }},
	{"manager", "Продажник", func(h string) bool { return has(h, "продаж", "менеджер") }},
	{"wish", "Пожелание", func(h string) bool { return has(h, "пожелан", "коммент", "примечан") }},
	{"university", "Вуз (пожелание)", func(h string) bool { return has(h, "вуз", "университет", "универ") }},
	{"stage", "Этап", func(h string) bool { return has(h, "этап", "статус", "стадия") }},
	{"kandas", "Кандас", func(h string) bool { return has(h, "кандас") }},
	{"minor", "Нет 18 лет", func(h string) bool { return has(h, "18", "несовершен") }},
	{"price", "Сумма договора", func(h string) bool { return has(h, "сумм", "стоимост", "цена", "оплат") }},
	{"phone", "Телефон студента", func(h string) bool { return has(h, "тел", "номер", "whatsapp", "ватсап") }},
	{"name", "ФИО студента", func(h string) bool { return has(h, "фио", "студент", "имя", "фамил", "клиент") }},
}

var templateHeaders = []string{"ФИО студента", "Телефон студента", "Мама (имя)", "Телефон мамы", "Папа (имя)", "Телефон папы",
	"Вуз (пожелание)", "Пожелание", "Продажник", "Этап", "Кандас (да/нет)", "Нет 18 лет (да/нет)",
	"Вуз из приглашения", "Номер приглашения / JW202", "Дата регистрации", "Заезд", "Рейс", "Сумма договора"}

type importRow struct {
	Line   int               `json:"line"`
	Vals   map[string]string `json:"vals"`
	Stage  int               `json:"stage"` // -1 = не указан, возьмём этап по умолчанию
	Price  int               `json:"price"`
	Kandas bool              `json:"kandas"`
	Minor  bool              `json:"minor"`
	Dup    bool              `json:"dup"`
	Errors []string          `json:"errors"`
}

type importJob struct {
	rows    []*importRow
	created time.Time
	by      int64
}

var (
	importMu   sync.Mutex
	importJobs = map[string]*importJob{}
)

func hImportTemplate(w http.ResponseWriter, r *http.Request, u *User) {
	f := excelize.NewFile()
	defer f.Close()
	sh := "Студенты"
	f.SetSheetName("Sheet1", sh)
	for i, h := range templateHeaders {
		c, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sh, c, h)
	}
	ex := []any{"Сериккызы Айдана", "+7 700 000 00 13", "Гульмира", "+7 701 000 00 01", "Ерлан", "+7 701 000 00 02",
		"Пекинский университет", "бакалавр, экономика", "Асель", "Сбор документов", "нет", "да", "", "", "", "", "", 1500000}
	for i, v := range ex {
		c, _ := excelize.CoordinatesToCellName(i+1, 2)
		f.SetCellValue(sh, c, v)
	}
	st, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"DDEBFF"}, Pattern: 1}})
	f.SetCellStyle(sh, "A1", "R1", st)
	f.SetColWidth(sh, "A", "R", 20)
	f.SetPanes(sh, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+"Qoldau-import-shablon.xlsx")
	f.Write(w)
}

// xlsxUnzipLimit: сколько всего может занять таблица Excel после распаковки.
const xlsxUnzipLimit = 50 << 20

func readTable(name string, data []byte) ([][]string, error) {
	if strings.ToLower(filepath.Ext(name)) == ".csv" {
		s := string(data)
		s = strings.TrimPrefix(s, "\ufeff")
		sep := ','
		if first := strings.SplitN(s, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
			sep = ';' // Excel в русской Windows сохраняет CSV через точку с запятой
		}
		rd := csv.NewReader(strings.NewReader(s))
		rd.Comma = sep
		rd.FieldsPerRecord = -1
		rd.LazyQuotes = true
		return rd.ReadAll()
	}
	if err := xlsxShapeOK(data); err != nil {
		return nil, err
	}
	// предел распаковки: файл на 20 МБ из нулей раскрылся бы в гигабайты прямо в памяти (по умолчанию
	// библиотека разрешает 16 ГБ) — сервер с 8 ГБ упал бы целиком. Настоящий список студентов — несколько МБ.
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: xlsxUnzipLimit, UnzipXMLSizeLimit: 16 << 20})
	if err != nil {
		if strings.Contains(err.Error(), "unzip size") {
			return nil, errors.New("внутри таблица больше 50 МБ — это не обычный список. Сохраните в Excel только нужный лист и попробуйте ещё раз")
		}
		return nil, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, io.EOF
	}
	return f.GetRows(sheets[0], excelize.Options{RawCellValue: true})
}

func parseStage(v string) int {
	h := strings.ToLower(strings.TrimSpace(v))
	if h == "" {
		return -1
	}
	if n, err := strconv.Atoi(h); err == nil && n >= 1 && n <= 5 {
		return n - 1
	}
	for i, n := range StageNames {
		if strings.EqualFold(n, h) {
			return i
		}
	}
	switch {
	case has(h, "учит", "учеб", "учащ"):
		return StStudy
	case has(h, "билет", "вылет", "аэропорт"):
		return StTravel
	case has(h, "виз"):
		return StVisa
	case has(h, "подач", "вуз", "приглаш"):
		return StApply
	case has(h, "документ", "сбор", "нов"):
		return StDocs
	}
	return -2
}

func parseYes(v string) bool {
	h := strings.ToLower(strings.TrimSpace(v))
	return h == "да" || h == "1" || h == "yes" || h == "+" || h == "true" || h == "иә" || h == "иа"
}

// Даты из Excel приходят числом (дни с 1900 года) или текстом в разных видах.
func parseDateCell(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", true
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && f > 30000 && f < 80000 {
		t := time.Date(1899, 12, 30, 0, 0, 0, 0, time.Local).AddDate(0, 0, int(math.Floor(f)))
		return t.Format(dayLayout), true
	}
	for _, l := range []string{"02.01.2006", "2.1.2006", "2006-01-02", "02/01/2006", "2/1/2006", "02.01.06", "2006.01.02"} {
		if t, err := time.ParseInLocation(l, v, time.Local); err == nil {
			return t.Format(dayLayout), true
		}
	}
	return "", false
}

func parsePrice(v string) (int, bool) {
	v = strings.NewReplacer(" ", "", " ", "", "₸", "", "тг", "", "тенге", "", ",", ".").Replace(strings.ToLower(v))
	if v == "" {
		return 0, true
	}
	f, err := strconv.ParseFloat(v, 64)
	// «inf», «nan» и числа больше 10 млрд — не цена: при переводе в целое они стали бы отрицательными
	if err != nil || math.IsNaN(f) || f < 0 || f > 1e10 {
		return 0, false
	}
	return int(f), true
}

func hImportPreview(w http.ResponseWriter, r *http.Request, u *User) {
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "Файл не получен (не больше 20 МБ)")
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	if ext != ".xlsx" && ext != ".csv" {
		fail(w, 400, "Нужен файл Excel (.xlsx) или .csv. Старый формат .xls сохрани как .xlsx: Файл → Сохранить как.")
		return
	}
	data, _ := io.ReadAll(file)
	table, err := readTable(hdr.Filename, data)
	if err != nil {
		fail(w, 400, "Не получилось прочитать файл: "+err.Error())
		return
	}
	// строка заголовков: первая из первых 10, где узнали хотя бы 2 столбца, один из них — ФИО
	hdrRow, cols := -1, map[int]string{}
	for i := 0; i < len(table) && i < 10; i++ {
		m := map[int]string{}
		used := map[string]bool{}
		for j, cell := range table[i] {
			h := strings.ToLower(strings.TrimSpace(cell))
			if h == "" {
				continue
			}
			for _, f := range importFields {
				if !used[f.Key] && f.Match(h) {
					m[j], used[f.Key] = f.Key, true
					break
				}
			}
		}
		if len(m) >= 2 && used["name"] {
			hdrRow, cols = i, m
			break
		}
	}
	if hdrRow < 0 {
		fail(w, 400, "Не нашёл строку с заголовками. Нужен хотя бы столбец «ФИО студента» и ещё один (например «Телефон»). Можно скачать шаблон.")
		return
	}
	titles := map[string]string{}
	for _, f := range importFields {
		titles[f.Key] = f.Title
	}
	mapping := []map[string]string{}
	for j, h := range table[hdrRow] {
		if strings.TrimSpace(h) == "" {
			continue
		}
		t := "не используется"
		if k, ok := cols[j]; ok {
			t = titles[k]
		}
		mapping = append(mapping, map[string]string{"header": h, "field": t})
	}
	// существующие студенты, чтобы не завести второй раз
	exist := map[string]bool{}
	er, _ := db.Query(`SELECT name, phone FROM students`)
	for er.Next() {
		var n, p string
		er.Scan(&n, &p)
		exist[nameKey(n)] = true
		if d := digits(p); len(d) >= 7 {
			exist["tel:"+d] = true
		}
	}
	er.Close()
	var rows []*importRow
	seen := map[string]bool{}
	for i := hdrRow + 1; i < len(table); i++ {
		row := &importRow{Line: i + 1, Vals: map[string]string{}, Stage: -1, Errors: []string{}}
		empty := true
		for j, k := range cols {
			if j < len(table[i]) {
				v := strings.TrimSpace(table[i][j])
				if v != "" {
					empty = false
				}
				if utf8.RuneCountInString(v) > 500 {
					v = string([]rune(v)[:500])
				}
				row.Vals[k] = v
			}
		}
		if empty {
			continue
		}
		if row.Vals["name"] == "" {
			row.Errors = append(row.Errors, "нет ФИО")
		}
		row.Stage = parseStage(row.Vals["stage"])
		if row.Stage == -2 {
			row.Errors = append(row.Errors, "непонятный этап «"+row.Vals["stage"]+"»")
		}
		for _, k := range []string{"inv_reg", "inv_arr"} {
			if d, ok := parseDateCell(row.Vals[k]); ok {
				row.Vals[k] = d
			} else {
				row.Errors = append(row.Errors, "непонятная дата «"+row.Vals[k]+"»")
				row.Vals[k] = ""
			}
		}
		if p, ok := parsePrice(row.Vals["price"]); ok {
			row.Price = p
		} else {
			row.Errors = append(row.Errors, "непонятная сумма «"+row.Vals["price"]+"»")
		}
		row.Kandas, row.Minor = parseYes(row.Vals["kandas"]), parseYes(row.Vals["minor"])
		key := nameKey(row.Vals["name"])
		tel := digits(row.Vals["phone"])
		if exist[key] || (len(tel) >= 7 && exist["tel:"+tel]) || seen[key] {
			row.Dup = true
		}
		seen[key] = true
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		fail(w, 400, "В файле нет строк со студентами под заголовками")
		return
	}
	if len(rows) > 5000 {
		fail(w, 400, "Слишком много строк (больше 5000). Раздели файл на части.")
		return
	}
	tb := make([]byte, 12)
	rand.Read(tb)
	token := hex.EncodeToString(tb)
	importMu.Lock()
	for k, j := range importJobs {
		if time.Since(j.created) > 30*time.Minute {
			delete(importJobs, k)
		}
	}
	importJobs[token] = &importJob{rows: rows, created: time.Now(), by: u.ID}
	importMu.Unlock()
	ok, dup, bad := 0, 0, 0
	for _, x := range rows {
		switch {
		case len(x.Errors) > 0 && x.Vals["name"] == "":
			bad++
		case x.Dup:
			dup++
		default:
			ok++
		}
	}
	preview := rows
	if len(preview) > 50 {
		preview = preview[:50]
	}
	writeJSON(w, map[string]any{"token": token, "mapping": mapping, "rows": preview, "total": len(rows), "ok": ok, "dup": dup, "bad": bad, "file": hdr.Filename})
}

// nameKey: «Ким Диана» и «диана  КИМ» считаются одним человеком.
func nameKey(n string) string {
	w := strings.Fields(strings.ToLower(strings.ReplaceAll(n, "ё", "е")))
	sort.Strings(w)
	return strings.Join(w, " ")
}

func digits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	d := b.String()
	if len(d) == 11 && (d[0] == '8' || d[0] == '7') {
		d = d[1:]
	}
	return d
}

func hImportCommit(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Token        string `json:"token"`
		DefaultStage int    `json:"default_stage"`
		WithDups     bool   `json:"with_dups"`
	}
	if readJSON(r, &in) != nil {
		fail(w, 400, "Неверные данные")
		return
	}
	importMu.Lock()
	job := importJobs[in.Token]
	delete(importJobs, in.Token)
	importMu.Unlock()
	if job == nil || job.by != u.ID {
		fail(w, 400, "Загрузка устарела. Выбери файл ещё раз.")
		return
	}
	if in.DefaultStage < 0 || in.DefaultStage > StStudy {
		in.DefaultStage = StDocs
	}
	created, skipped := 0, 0
	for _, x := range job.rows {
		if x.Vals["name"] == "" || (x.Dup && !in.WithDups) {
			skipped++
			continue
		}
		stage := x.Stage
		if stage < 0 {
			stage = in.DefaultStage
		}
		owner := pickOwner(stage)
		var collector any
		if stage == StDocs && owner != nil {
			collector = *owner
		}
		res, err := db.Exec(`INSERT INTO students(name,stage_since,created_at,updated_at,collector_id) VALUES(?,?,?,?,?)`, x.Vals["name"], nowS(), nowS(), nowS(), collector)
		if err != nil {
			skipped++
			continue
		}
		id, _ := res.LastInsertId()
		v := func(k string) *string { s := x.Vals[k]; return &s }
		st := &studentIn{Phone: v("phone"), MotherName: v("mother_name"), MotherPhone: v("mother_phone"), FatherName: v("father_name"), FatherPhone: v("father_phone"),
			University: v("university"), Wish: v("wish"), Manager: v("manager"), Kandas: &x.Kandas, Minor: &x.Minor,
			InvUniv: v("inv_univ"), InvNo: v("inv_no"), InvReg: v("inv_reg"), InvArr: v("inv_arr"), Flight: v("flight"), Price: &x.Price}
		applyStudent(id, st, u, true)
		s, _ := loadStudent(id)
		moveTo(s, stage, 0, owner, u.ID, "Импортирован из Excel (строка "+strconv.Itoa(x.Line)+"): этап «"+StageNames[stage]+"», ответственный "+userLabel(owner))
		if stage == StApply && x.Vals["inv_reg"] != "" {
			db.Exec(`UPDATE students SET deadline=? WHERE id=?`, x.Vals["inv_reg"], id)
		}
		ensureLegacyApp(id) // вуз и приглашение из таблицы — первая заявка в вуз (apps.go)
		created++
	}
	writeJSON(w, map[string]any{"created": created, "skipped": skipped})
}

// Форма таблицы до чтения: маленький файл, где в каждой строке одна ячейка стоит в последнем столбце Excel
// (№16384), при чтении «как таблицы» превратился бы в 16 тысяч пустых ячеек на строку — гигабайты памяти,
// и сервер упал бы целиком. Поэтому листы сначала просматриваются потоком, без чтения в память.
const (
	xlsxMaxCols  = 300       // столбцов в списке студентов
	xlsxMaxRows  = 20000     // строк (в переносе всё равно не больше 5000)
	xlsxMaxCells = 2_000_000 // клеток, которые придётся создать при чтении, вместе с пустыми
)

func xlsxShapeOK(data []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil // не архив: ошибку покажет сама библиотека Excel
	}
	var total uint64
	for _, f := range zr.File {
		total += f.UncompressedSize64
	}
	if total > xlsxUnzipLimit {
		return errors.New("внутри таблица больше 50 МБ — это не обычный список. Сохраните в Excel только нужный лист и попробуйте ещё раз")
	}
	for _, f := range zr.File {
		name := strings.ToLower(strings.ReplaceAll(f.Name, "\\", "/"))
		if !strings.HasPrefix(name, "xl/worksheets/") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		err = xlsxSheetShape(rc)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func xlsxSheetShape(r io.Reader) error {
	d := xml.NewDecoder(r)
	row, col, rowMax, rows := 0, 0, 0, 0
	cells := 0
	attr := func(se xml.StartElement, k string) string {
		for _, a := range se.Attr {
			if a.Name.Local == k {
				return a.Value
			}
		}
		return ""
	}
	for {
		tok, err := d.RawToken()
		if err != nil {
			break // конец листа или испорченный лист: ошибку покажет сама библиотека Excel
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "row":
			cells += rowMax
			rows++
			n := row + 1
			if v, err := strconv.Atoi(attr(se, "r")); err == nil {
				n = v
			}
			row, col, rowMax = n, 0, 0
			if row > xlsxMaxRows || rows > xlsxMaxRows {
				return fmt.Errorf("в таблице больше %d строк — это не обычный список. Разделите файл на части", xlsxMaxRows)
			}
		case "c":
			n := col + 1
			if c, _, err := excelize.CellNameToCoordinates(attr(se, "r")); err == nil {
				n = c
			}
			col = n
			if col > xlsxMaxCols {
				return fmt.Errorf("в таблице есть ячейки дальше %d-го столбца — так много столбцов в списке не бывает. Сохраните в Excel только нужные столбцы", xlsxMaxCols)
			}
			if col > rowMax {
				rowMax = col
			}
		}
		if cells+rowMax > xlsxMaxCells {
			return errors.New("в таблице слишком много ячеек — это не обычный список. Разделите файл на части")
		}
	}
	return nil
}
