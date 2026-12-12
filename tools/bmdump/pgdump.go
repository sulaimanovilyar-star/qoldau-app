package main

// Чтение архива pg_dump в формате custom (pg_dump -Fc) — так Бугмашина (Supabase) выгружает базу.
// Устройство формата: pg_backup_archiver.c и pg_backup_custom.c в исходниках PostgreSQL.
// Поддерживаются архивы версий 1.12–1.16 (PostgreSQL 11–17), сжатие: нет, gzip (zlib), zstd.

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"

	"qoldau/tools/bmdump/zstd"
)

func mkVer(maj, min, rev byte) int { return int(maj)<<16 | int(min)<<8 | int(rev) }

var (
	v1_3  = mkVer(1, 3, 0)
	v1_5  = mkVer(1, 5, 0)
	v1_6  = mkVer(1, 6, 0)
	v1_7  = mkVer(1, 7, 0)
	v1_8  = mkVer(1, 8, 0)
	v1_9  = mkVer(1, 9, 0)
	v1_10 = mkVer(1, 10, 0)
	v1_11 = mkVer(1, 11, 0)
	v1_12 = mkVer(1, 12, 0)
	v1_14 = mkVer(1, 14, 0)
	v1_15 = mkVer(1, 15, 0)
	v1_16 = mkVer(1, 16, 0)
)

// Сжатие данных в архиве.
const (
	compNone = 0
	compGzip = 1
	compLZ4  = 2
	compZstd = 3
)

const (
	blkData  = 1
	blkBlobs = 3
)

type tocEntry struct {
	DumpID    int64
	HadDumper bool
	Tag       string // имя таблицы
	Desc      string // TABLE, TABLE DATA, ENCODING, …
	Namespace string
	Defn      string // CREATE TABLE …
	CopyStmt  string // COPY public.x (a, b) FROM stdin;
}

type archive struct {
	r       *bufio.Reader
	ver     int
	intSize int
	offSize int
	comp    int
	Toc     []tocEntry
	DBName  string
	Dumped  string // версия pg_dump
}

func (a *archive) byte1() (byte, error) {
	b, err := a.r.ReadByte()
	if err == io.EOF {
		return 0, io.ErrUnexpectedEOF
	}
	return b, err
}

func (a *archive) readInt() (int64, error) {
	sign, err := a.byte1()
	if err != nil {
		return 0, err
	}
	var v uint64
	for i := 0; i < a.intSize; i++ {
		b, err := a.byte1()
		if err != nil {
			return 0, err
		}
		v |= uint64(b) << (8 * i)
	}
	if sign != 0 {
		return -int64(v), nil
	}
	return int64(v), nil
}

// readStr: длина (-1 — NULL) и байты.
func (a *archive) readStr() (string, bool, error) {
	l, err := a.readInt()
	if err != nil {
		return "", false, err
	}
	if l < 0 {
		return "", false, nil
	}
	if l > 1<<30 {
		return "", false, fmt.Errorf("строка в архиве длиной %d байт — архив повреждён?", l)
	}
	b := make([]byte, l)
	if _, err := io.ReadFull(a.r, b); err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

func (a *archive) str() (string, error) {
	s, _, err := a.readStr()
	return s, err
}

func (a *archive) readOffset() error {
	if _, err := a.byte1(); err != nil { // флаг: позиция известна / неизвестна / нет данных
		return err
	}
	for i := 0; i < a.offSize; i++ {
		if _, err := a.byte1(); err != nil {
			return err
		}
	}
	return nil
}

// openArchive читает заголовок и оглавление. Данные таблиц идут следом — их читает eachData.
func openArchive(r io.Reader) (*archive, error) {
	a := &archive{r: bufio.NewReaderSize(r, 1<<20)}
	magic := make([]byte, 5)
	if _, err := io.ReadFull(a.r, magic); err != nil || string(magic) != "PGDMP" {
		return nil, errors.New("это не архив pg_dump (нет подписи PGDMP)")
	}
	vb := make([]byte, 3)
	if _, err := io.ReadFull(a.r, vb); err != nil {
		return nil, err
	}
	a.ver = mkVer(vb[0], vb[1], vb[2])
	if a.ver < v1_12 || a.ver > mkVer(1, 16, 255) {
		return nil, fmt.Errorf("версия архива %d.%d.%d не поддерживается (умею 1.12–1.16)", vb[0], vb[1], vb[2])
	}
	is, err := a.byte1()
	if err != nil {
		return nil, err
	}
	osz, err := a.byte1()
	if err != nil {
		return nil, err
	}
	a.intSize, a.offSize = int(is), int(osz)
	if a.intSize < 1 || a.intSize > 8 || a.offSize < 1 || a.offSize > 8 {
		return nil, errors.New("архив повреждён (размеры чисел)")
	}
	format, err := a.byte1()
	if err != nil {
		return nil, err
	}
	if format != 1 {
		return nil, fmt.Errorf("архив не в формате custom (-Fc), а в формате %d", format)
	}
	if a.ver >= v1_15 {
		c, err := a.byte1()
		if err != nil {
			return nil, err
		}
		a.comp = int(c)
	} else {
		c, err := a.readInt()
		if err != nil {
			return nil, err
		}
		if c != 0 { // -1 — сжатие по умолчанию, 1…9 — уровень: везде zlib
			a.comp = compGzip
		}
	}
	for i := 0; i < 7; i++ { // дата создания
		if _, err := a.readInt(); err != nil {
			return nil, err
		}
	}
	if a.DBName, err = a.str(); err != nil {
		return nil, err
	}
	if _, err = a.str(); err != nil { // версия сервера
		return nil, err
	}
	if a.Dumped, err = a.str(); err != nil {
		return nil, err
	}
	n, err := a.readInt()
	if err != nil {
		return nil, err
	}
	if n < 0 || n > 1000000 {
		return nil, errors.New("архив повреждён (оглавление)")
	}
	for i := int64(0); i < n; i++ {
		var e tocEntry
		if e.DumpID, err = a.readInt(); err != nil {
			return nil, err
		}
		hd, err := a.readInt()
		if err != nil {
			return nil, err
		}
		e.HadDumper = hd != 0
		if a.ver >= v1_8 {
			if _, err = a.str(); err != nil { // tableoid
				return nil, err
			}
			if _, err = a.str(); err != nil { // oid
				return nil, err
			}
		}
		if e.Tag, err = a.str(); err != nil {
			return nil, err
		}
		if e.Desc, err = a.str(); err != nil {
			return nil, err
		}
		if a.ver >= v1_11 {
			if _, err = a.readInt(); err != nil { // section
				return nil, err
			}
		}
		if e.Defn, err = a.str(); err != nil {
			return nil, err
		}
		if _, err = a.str(); err != nil { // dropStmt
			return nil, err
		}
		if a.ver >= v1_3 {
			if e.CopyStmt, err = a.str(); err != nil {
				return nil, err
			}
		}
		if a.ver >= v1_6 {
			if e.Namespace, err = a.str(); err != nil {
				return nil, err
			}
		}
		if a.ver >= v1_10 {
			if _, err = a.str(); err != nil { // tablespace
				return nil, err
			}
		}
		if a.ver >= v1_14 {
			if _, err = a.str(); err != nil { // tableam
				return nil, err
			}
		}
		if a.ver >= v1_16 {
			if _, err = a.readInt(); err != nil { // relkind
				return nil, err
			}
		}
		if _, err = a.str(); err != nil { // owner
			return nil, err
		}
		if a.ver >= v1_9 {
			if _, err = a.str(); err != nil { // with oids: "false"
				return nil, err
			}
		}
		if a.ver >= v1_5 {
			for k := 0; ; k++ { // зависимости, список заканчивается NULL
				_, ok, err := a.readStr()
				if err != nil {
					return nil, err
				}
				if !ok {
					break
				}
				if k > 100000 {
					return nil, errors.New("архив повреждён (зависимости)")
				}
			}
		}
		if a.ver >= v1_7 {
			if err = a.readOffset(); err != nil {
				return nil, err
			}
		}
		a.Toc = append(a.Toc, e)
	}
	return a, nil
}

func (a *archive) chunks() ([]byte, error) {
	var buf bytes.Buffer
	for {
		l, err := a.readInt()
		if err != nil {
			return nil, err
		}
		if l == 0 {
			return buf.Bytes(), nil
		}
		if l < 0 || l > 1<<30 {
			return nil, errors.New("архив повреждён (блок данных)")
		}
		if _, err := io.CopyN(&buf, a.r, l); err != nil {
			return nil, err
		}
	}
}

func (a *archive) decompress(b []byte) ([]byte, error) {
	switch a.comp {
	case compNone:
		return b, nil
	case compGzip:
		zr, err := zlib.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		return io.ReadAll(zr)
	case compZstd:
		return io.ReadAll(zstd.NewReader(bytes.NewReader(b)))
	case compLZ4:
		return nil, errors.New("архив сжат lz4 — этот вид сжатия не поддерживается")
	}
	return nil, fmt.Errorf("неизвестное сжатие %d", a.comp)
}

// eachData проходит блоки данных по порядку и отдаёт распакованные данные каждой записи оглавления.
// Большие объекты (BLOBS) пропускаются: в Бугмашине их нет.
func (a *archive) eachData(fn func(dumpID int64, data []byte) error) error {
	for {
		t, err := a.r.ReadByte()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		id, err := a.readInt()
		if err != nil {
			return err
		}
		switch t {
		case blkData:
			raw, err := a.chunks()
			if err != nil {
				return err
			}
			data, err := a.decompress(raw)
			if err != nil {
				return fmt.Errorf("данные записи %d не распаковались: %w", id, err)
			}
			if err := fn(id, data); err != nil {
				return err
			}
		case blkBlobs:
			for {
				oid, err := a.readInt()
				if err != nil {
					return err
				}
				if oid == 0 {
					break
				}
				if _, err := a.chunks(); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("архив повреждён (тип блока %d)", t)
		}
	}
}
