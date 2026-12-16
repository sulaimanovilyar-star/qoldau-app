package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// xlsxBomb: настоящая таблица Excel и внутри ещё один файл из нулей: в архиве он сжат до долей мегабайта,
// а распакованный занимает size байт.
func xlsxBomb(t *testing.T, size int) []byte {
	t.Helper()
	f := excelize.NewFile()
	f.SetCellValue("Sheet1", "A1", "ФИО")
	f.SetCellValue("Sheet1", "A2", "Студент Бомба")
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, e := range zr.File {
		if err := zw.Copy(e); err != nil {
			t.Fatal(err)
		}
	}
	w, _ := zw.Create("xl/media/bomb.bin")
	chunk := make([]byte, 1<<20)
	for i := 0; i < size>>20; i++ {
		w.Write(chunk)
	}
	zw.Close()
	return out.Bytes()
}

// TestXLSXBombRejected: файл Excel на сотни килобайт, который при открытии раздувается до сотен мегабайт
// (а поддельный — до гигабайтов: сервер с 8 ГБ памяти упал бы целиком), отклоняется, не занимая память.
func TestXLSXBombRejected(t *testing.T) {
	bomb := xlsxBomb(t, 300<<20)
	if len(bomb) > 2<<20 {
		t.Fatalf("бомба получилась большой: %d байт", len(bomb))
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := readTable("bomb.xlsx", bomb)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 100<<20 {
		t.Errorf("файл %d КБ занял при чтении %d МБ памяти", len(bomb)>>10, used>>20)
	}
	if err == nil {
		t.Error("раздутый файл прочитан как обычная таблица")
	}
	// обычная таблица читается как раньше
	small := xlsxBomb(t, 0)
	rows, err := readTable("small.xlsx", small)
	if err != nil || len(rows) != 2 || rows[1][0] != "Студент Бомба" {
		t.Errorf("обычная таблица: %v %v", rows, err)
	}
}

// TestXLSXWideRowsBomb: в каждой строке одна ячейка в последнем столбце Excel (XFD, №16384): файл маленький,
// а чтение «как таблицы» создало бы по 16 тысяч пустых ячеек на строку — гигабайты памяти.
func TestXLSXWideRowsBomb(t *testing.T) {
	f := excelize.NewFile()
	f.SetCellValue("Sheet1", "A1", "ФИО")
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	sw.SetRow("A1", []any{"ФИО"})
	for i := 2; i <= 3000; i++ {
		cell, _ := excelize.CoordinatesToCellName(16384, i)
		sw.SetRow(cell, []any{"x"})
	}
	sw.Flush()
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	rows, err := readTable("wide.xlsx", buf.Bytes())
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 200<<20 {
		t.Errorf("файл %d КБ занял при чтении %d МБ памяти (строк %d)", buf.Len()>>10, used>>20, len(rows))
	}
	if err == nil {
		t.Error("таблица с ячейками в последнем столбце прочитана")
	}
	// одна ячейка в миллионной строке
	f2 := excelize.NewFile()
	f2.SetCellValue("Sheet1", "A1", "ФИО")
	f2.SetCellValue("Sheet1", "A1000000", "x")
	b2, _ := f2.WriteToBuffer()
	if _, err := readTable("tall.xlsx", b2.Bytes()); err == nil {
		t.Error("таблица с миллионной строкой прочитана")
	}
	// обычный широкий список: 40 столбцов, 200 строк — читается
	f3 := excelize.NewFile()
	for rw := 1; rw <= 200; rw++ {
		for c := 1; c <= 40; c++ {
			cell, _ := excelize.CoordinatesToCellName(c, rw)
			f3.SetCellValue("Sheet1", cell, "v")
		}
	}
	b3, _ := f3.WriteToBuffer()
	if rows, err := readTable("normal.xlsx", b3.Bytes()); err != nil || len(rows) != 200 || len(rows[0]) != 40 {
		t.Errorf("обычный список 40×200: %d строк, %v", len(rows), err)
	}
}

// pngBomb: картинка PNG w×h из нулей. Файл — сотни килобайт, раскрытая в памяти — w*h*4 байт.
func pngBomb(w, h int) []byte {
	var z bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&z, zlib.BestSpeed)
	row := make([]byte, 1+w*4) // байт фильтра и пиксели RGBA
	for i := 0; i < h; i++ {
		zw.Write(row)
	}
	zw.Close()
	var out bytes.Buffer
	out.Write([]byte("\x89PNG\r\n\x1a\n"))
	chunk := func(typ string, data []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(data)))
		out.Write(n[:])
		c := crc32.NewIEEE()
		c.Write([]byte(typ))
		c.Write(data)
		out.Write([]byte(typ))
		out.Write(data)
		binary.BigEndian.PutUint32(n[:], c.Sum32())
		out.Write(n[:])
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8], ihdr[9] = 8, 6 // 8 бит, RGBA
	chunk("IHDR", ihdr)
	chunk("IDAT", z.Bytes())
	chunk("IEND", nil)
	return out.Bytes()
}

// TestPhotoViewsMemory: сотрудник загрузил «фото» на 30 Мп (файл — сотни КБ) и открывает его 8 раз сразу.
// Каждое открытие раскрывает фото в памяти (120 МБ), чтобы наложить знак: без очереди 8 просмотров — гигабайт,
// а 20 просмотров фото на 80 Мп — больше 6 ГБ, и сервер с 8 ГБ упал бы целиком.
func TestPhotoViewsMemory(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(25)) // мерить раскрытые фото, а не мусор, который ещё не убран
	_, emp := setupTeam(t)
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Фото"})["id"])
	img := pngBomb(5500, 5500)
	if st, m := emp["docs"].upload(sid, "b0", "photo.png", img); st != 200 {
		t.Fatalf("загрузка фото %d КБ: %d %v", len(img)>>10, st, m)
	}
	var docID int64
	db.QueryRow(`SELECT id FROM docs WHERE student_id=? ORDER BY id DESC LIMIT 1`, sid).Scan(&docID)
	var peak uint64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var m runtime.MemStats
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				runtime.ReadMemStats(&m)
				if m.HeapInuse > peak {
					peak = m.HeapInuse
				}
			}
		}
	}()
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var views sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		views.Add(1)
		go func(i int) {
			defer views.Done()
			st, _, _ := emp["docs"].get(fmt.Sprintf("/api/docs/%d", docID), map[string]string{"Sec-Fetch-Dest": "image"})
			codes[i] = st
		}(i)
	}
	views.Wait()
	close(stop)
	wg.Wait()
	grew := int64(peak) - int64(base.HeapInuse)
	t.Logf("фото %d КБ, 8 просмотров сразу: ответы %v, память выросла на %d МБ", len(img)>>10, codes, grew>>20)
	if grew > 600<<20 { // без очереди — больше гигабайта
		t.Errorf("8 одновременных просмотров одного фото заняли %d МБ памяти", grew>>20)
	}
}

// TestUploadKeepsDiskReserve: когда на диске с данными остаётся меньше запаса, новые файлы не принимаются (507),
// а остальная работа идёт; место освободилось — файлы снова принимаются.
func TestUploadKeepsDiskReserve(t *testing.T) {
	_, emp := setupTeam(t)
	if _, ok := diskFree(dataDir); !ok {
		t.Skip("свободное место на этом компьютере не узнать")
	}
	sid := num(emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент Диска"})["id"])
	old := diskReserve
	diskReserve = 1 << 62 // «диск почти полный»
	st, _ := emp["docs"].upload(sid, "b0", "a.pdf", []byte("%PDF-1.4 диск"))
	code, _ := emp["docs"].attach("b.pdf", []byte("%PDF-1.4 вложение"))
	emp["docs"].ok("POST", "/api/students", map[string]any{"name": "Студент При Полном Диске"})
	diskReserve = old
	if st != 507 || code != 507 {
		t.Errorf("диск почти полный: документ %d, вложение %d — нужен отказ 507", st, code)
	}
	if st, m := emp["docs"].upload(sid, "b0", "a.pdf", []byte("%PDF-1.4 диск")); st != 200 {
		t.Errorf("место есть, а документ не принят: %d %v", st, m)
	}
}
