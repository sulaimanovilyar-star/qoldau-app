package main

// Фаззинг файлов, которые директор загружает в программу (выгрузки Бугмашины, таблицы Excel и CSV),
// и разбора отдельных ячеек. Падение здесь — это 500 у директора, а «бомба» в таблице — память сервера.
// Поиск: go test -run=^$ -fuzz=^FuzzReadTable$ -fuzztime=60s .

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

func FuzzReadTable(f *testing.F) {
	x := excelize.NewFile()
	x.SetCellValue("Sheet1", "A1", "ФИО")
	x.SetCellValue("Sheet1", "B1", "Телефон")
	x.SetCellValue("Sheet1", "A2", "Студент Проверка")
	x.SetCellValue("Sheet1", "C5", 12345)
	b, _ := x.WriteToBuffer()
	f.Add(b.Bytes(), true)
	f.Add([]byte("ФИО;Телефон;Этап\nСтудент;+77010000000;Документы\n"), false)
	f.Add([]byte("\xef\xbb\xbfa,b\n\"x\"\"y\",2\n"), false)
	f.Fuzz(func(t *testing.T, data []byte, xlsx bool) {
		name := "a.csv"
		if xlsx {
			name = "a.xlsx"
		}
		rows, err := readTable(name, data)
		if err != nil || !xlsx {
			return
		}
		cells := 0
		for _, r := range rows {
			cells += len(r)
			if len(r) > xlsxMaxCols {
				t.Fatalf("строка шире предела: %d столбцов", len(r))
			}
		}
		if len(rows) > xlsxMaxRows || cells > xlsxMaxCells {
			t.Fatalf("таблица больше предела: %d строк, %d клеток", len(rows), cells)
		}
	})
}

func FuzzXlsxSheetShape(f *testing.F) {
	f.Add([]byte(`<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c><c r="XFD1"/></row></sheetData></worksheet>`))
	f.Add([]byte(`<x:worksheet xmlns:x="a"><x:sheetData><x:row><x:c/><x:c r="B9"/></x:row><x:row r="1048576"/></x:sheetData></x:worksheet>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		xlsxSheetShape(bytes.NewReader(data))
	})
}

func FuzzImportFiles(f *testing.F) {
	f.Add([]byte(`{"data":{"sales":[{"id":"s1","client":"Клиент","amount":"100 000","date":"2026-03-01"}],"departments":[{"id":"d1","name":"Центр"}],"expenses":[{"id":"e1","amount":1}]}}`))
	f.Add([]byte(`{"version":1,"state":{"weeks":[{"id":"w","start":"2026-03-02"}],"staff":[{"id":"s","name":"Имя"}]}}`))
	f.Add([]byte("ФИО;Телефон;Статус\nСтудент;+77010000000;Принят\n"))
	f.Add([]byte("id,name,phone,manager,created\n1,А,+7701,Б,2026-01-01\n"))
	f.Add([]byte(`[{"id":1,"name":"А","messages":[{"from":"x","text":"т"}]}]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		parseAdmissions(data)
		parseBugmashina(data)
		if rows, err := readBMRows(data); err == nil {
			parseBMDocs(rows)
		}
		parseSpState(data)
		readBmTable("a.csv", data)
		bmReadTable(data)
	})
}

func FuzzCellParsers(f *testing.F) {
	for _, s := range []string{"2026-03-05", "05.03.2026", "5/3/26", "46000", "1 500 000 ₸", "-5", "да", "Документы", "", "99999999999999999999", "31.02.2026"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		parseStage(s)
		parseYes(s)
		if d, ok := parseDateCell(s); ok && d != "" && !validDay(d) {
			t.Fatalf("дата ячейки %q разобрана в неверную %q", s, d)
		}
		if p, ok := parsePrice(s); ok && p < 0 {
			t.Fatalf("сумма %q разобрана в отрицательную %d", s, p)
		}
		parseDay(s)
		parseTS(s)
		normName(s)
		for _, k := range []string{"percent", "fixed", "plan", ""} {
			parseRule(s, k)
		}
	})
}

// TestNumbersDontOverflow: огромное число, «inf» и «nan» в таблице или выгрузке не становятся
// отрицательной ценой или суммой (при переводе в целое число они переполнялись).
func TestNumbersDontOverflow(t *testing.T) {
	for _, s := range []string{"99999999999999999999", "inf", "-inf", "nan", "1e300"} {
		if p, ok := parsePrice(s); ok || p < 0 {
			t.Errorf("цена %q: %d %v — нужен отказ", s, p, ok)
		}
	}
	if p, ok := parsePrice("1 500 000 ₸"); !ok || p != 1500000 {
		t.Errorf("обычная цена: %d %v", p, ok)
	}
	for raw, want := range map[string]int64{`1e20`: 0, `-1e20`: 0, `"100 000"`: 100000, `250000.4`: 250000, `null`: 0} {
		var n jnum
		if err := n.UnmarshalJSON([]byte(raw)); err != nil || n.money() != want {
			t.Errorf("сумма %s из выгрузки: %d, нужно %d", raw, n.money(), want)
		}
	}
}
