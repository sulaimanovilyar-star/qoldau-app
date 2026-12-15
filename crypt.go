package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Шифрование документов на диске: AES-256-GCM кусками по 64 КБ.
// Кто скопирует папку data\files (или папку с резервными копиями), увидит только «мусор».
// Ключ лежит в data\secret.key. Без ключа документы не открыть, поэтому директор
// должен записать ключ (Настройки → Ключ шифрования) и хранить его отдельно.
//
// Формат файла: "QLDENC1\n" (8 байт) + 16 случайных байт, затем куски:
// каждый кусок = зашифрованные 64 КБ (последний короче) + 16 байт проверки.
// Номер куска и признак «последний» входят в проверку, поэтому куски нельзя переставить или обрезать.

const (
	encMagic  = "QLDENC1\n"
	encHeader = 8 + 16
	encChunk  = 64 * 1024
	encTag    = 16
)

var fileKey []byte // 32 байта
var keyErr string  // если ключ не загрузился, текст ошибки для директора

func keyPath() string { return filepath.Join(dataDir, "secret.key") }

// loadOrCreateKey читает ключ. Если ключа нет, создаёт новый, но только если на диске
// ещё нет зашифрованных файлов (иначе новый ключ их не откроет).
func loadOrCreateKey() error {
	b, err := os.ReadFile(keyPath())
	if err == nil {
		k, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(k) != 32 {
			return fmt.Errorf("файл ключа %s повреждён", keyPath())
		}
		fileKey = k
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	if anyEncryptedFile() || anyEncryptedBackup() {
		return fmt.Errorf("нет файла ключа %s, а документы или резервные копии зашифрованы. Положите файл ключа обратно (или введите ключ командой qoldau.exe set-key)", keyPath())
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return err
	}
	if err := os.WriteFile(keyPath(), []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
		return err
	}
	fileKey = k
	log.Printf("Создан новый ключ шифрования документов: %s", keyPath())
	return nil
}

func anyEncryptedFile() bool {
	found := false
	filepath.Walk(filesDir, func(p string, info os.FileInfo, err error) error {
		if found || err != nil || info.IsDir() {
			return nil
		}
		if isEncrypted(p) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// anyEncryptedBackup: есть ли зашифрованные копии базы. Тогда новый ключ создавать нельзя:
// им эти копии не открыть, нужен прежний (записанный) ключ.
func anyEncryptedBackup() bool {
	if db == nil {
		return false
	}
	for _, d := range []string{backupDir(), setting("backup_dir2")} {
		if d = strings.TrimSpace(d); d == "" {
			continue
		}
		for _, n := range listBackups(filepath.Join(d, "db")) {
			if strings.HasSuffix(n, backupExtEnc) {
				return true
			}
		}
	}
	return false
}

func isEncrypted(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := make([]byte, len(encMagic))
	if _, err := io.ReadFull(f, h); err != nil {
		return false
	}
	return string(h) == encMagic
}

func gcm() (cipher.AEAD, error) {
	if fileKey == nil {
		return nil, errors.New("ключ шифрования не загружен")
	}
	b, err := aes.NewCipher(fileKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func chunkNonce(prefix []byte, idx uint32) []byte {
	n := make([]byte, 12)
	copy(n, prefix[:8])
	binary.BigEndian.PutUint32(n[8:], idx)
	return n
}

func chunkAAD(prefix []byte, last bool) []byte {
	a := make([]byte, 17)
	copy(a, prefix)
	if last {
		a[16] = 1
	}
	return a
}

// ---------- запись ----------

type encWriter struct {
	w      io.Writer
	aead   cipher.AEAD
	prefix []byte
	buf    []byte
	idx    uint32
	closed bool
}

func newEncWriter(w io.Writer) (*encWriter, error) {
	a, err := gcm()
	if err != nil {
		return nil, err
	}
	p := make([]byte, 16)
	rand.Read(p)
	if _, err := w.Write(append([]byte(encMagic), p...)); err != nil {
		return nil, err
	}
	return &encWriter{w: w, aead: a, prefix: p, buf: make([]byte, 0, encChunk*2)}, nil
}

func (e *encWriter) seal(chunk []byte, last bool) error {
	out := e.aead.Seal(nil, chunkNonce(e.prefix, e.idx), chunk, chunkAAD(e.prefix, last))
	e.idx++
	_, err := e.w.Write(out)
	return err
}

func (e *encWriter) Write(p []byte) (int, error) {
	n := len(p)
	e.buf = append(e.buf, p...)
	// держим в буфере хотя бы один кусок: последний кусок помечается при Close
	for len(e.buf) > encChunk {
		if err := e.seal(e.buf[:encChunk], false); err != nil {
			return 0, err
		}
		e.buf = append(e.buf[:0], e.buf[encChunk:]...)
	}
	return n, nil
}

func (e *encWriter) Close() error {
	if e.closed {
		return nil
	}
	e.closed = true
	return e.seal(e.buf, true)
}

// encryptFile шифрует обычный файл на месте (через временный файл).
func encryptFile(path string) error {
	if isEncrypted(path) {
		return nil
	}
	return encryptCopy(path, path)
}

// encryptCopy записывает в dst зашифрованное содержимое src (через временный файл:
// половинки зашифрованного файла не бывает). dst может совпадать с src.
func encryptCopy(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".enc.tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	ew, err := newEncWriter(out)
	if err == nil {
		_, err = io.Copy(ew, in)
	}
	if err == nil {
		err = ew.Close()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	in.Close() // Windows не даёт заменить открытый файл
	return os.Rename(tmp, dst)
}

// decryptCopy записывает в dst расшифрованное содержимое src; незашифрованный src копирует как есть.
func decryptCopy(src, dst string) error {
	r, _, c, err := openDoc(src)
	if err != nil {
		return err
	}
	defer c.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
	}
	return err
}

// encryptExisting шифрует документы, загруженные до версии 1.2.
func encryptExisting() {
	rows, err := db.Query(`SELECT id,path FROM docs WHERE enc=0`)
	if err != nil {
		return
	}
	type d struct {
		id   int64
		path string
	}
	var list []d
	for rows.Next() {
		var x d
		rows.Scan(&x.id, &x.path)
		list = append(list, x)
	}
	rows.Close()
	n := 0
	for _, x := range list {
		full := filepath.Join(filesDir, filepath.FromSlash(x.path))
		if _, err := os.Stat(full); err != nil {
			continue
		}
		if err := encryptFile(full); err != nil {
			log.Printf("Не удалось зашифровать %s: %v", x.path, err)
			continue
		}
		db.Exec(`UPDATE docs SET enc=1 WHERE id=?`, x.id)
		n++
	}
	if n > 0 {
		log.Printf("Зашифровано старых документов: %d", n)
	}
}

// ---------- чтение ----------

// docReader читает расшифрованный документ с перемоткой (нужна для видео и PDF).
type docReader struct {
	f      *os.File
	aead   cipher.AEAD
	prefix []byte
	size   int64 // размер расшифрованного файла
	chunks int64
	pos    int64
	cIdx   int64
	cData  []byte
}

func plainSize(cipherSize int64) (size, chunks int64, err error) {
	body := cipherSize - encHeader
	full := int64(encChunk + encTag)
	if body < encTag {
		return 0, 0, errors.New("файл повреждён")
	}
	chunks = body / full
	rem := body % full
	size = chunks * encChunk
	if rem > 0 {
		if rem < encTag {
			return 0, 0, errors.New("файл повреждён")
		}
		size += rem - encTag
		chunks++
	}
	return size, chunks, nil
}

// openDoc открывает документ с диска: зашифрованный расшифровывает, старый незашифрованный отдаёт как есть.
func openDoc(path string) (io.ReadSeeker, int64, io.Closer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, nil, err
	}
	st, _ := f.Stat()
	h := make([]byte, encHeader)
	if n, _ := io.ReadFull(f, h); n < encHeader || string(h[:8]) != encMagic {
		f.Seek(0, io.SeekStart)
		return f, st.Size(), f, nil
	}
	a, err := gcm()
	if err != nil {
		f.Close()
		return nil, 0, nil, err
	}
	size, chunks, err := plainSize(st.Size())
	if err != nil {
		f.Close()
		return nil, 0, nil, err
	}
	r := &docReader{f: f, aead: a, prefix: append([]byte(nil), h[8:]...), size: size, chunks: chunks, cIdx: -1}
	return r, size, f, nil
}

func (r *docReader) load(idx int64) error {
	if idx == r.cIdx {
		return nil
	}
	full := int64(encChunk + encTag)
	off := encHeader + idx*full
	n := full
	if idx == r.chunks-1 {
		st, _ := r.f.Stat()
		n = st.Size() - off
	}
	buf := make([]byte, n)
	if _, err := r.f.ReadAt(buf, off); err != nil && err != io.EOF {
		return err
	}
	p, err := r.aead.Open(nil, chunkNonce(r.prefix, uint32(idx)), buf, chunkAAD(r.prefix, idx == r.chunks-1))
	if err != nil {
		return errors.New("документ повреждён или ключ шифрования не тот")
	}
	r.cIdx, r.cData = idx, p
	return nil
}

func (r *docReader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	idx := r.pos / encChunk
	if err := r.load(idx); err != nil {
		return 0, err
	}
	off := r.pos - idx*encChunk
	n := copy(p, r.cData[off:])
	r.pos += int64(n)
	return n, nil
}

func (r *docReader) Seek(offset int64, whence int) (int64, error) {
	var np int64
	switch whence {
	case io.SeekStart:
		np = offset
	case io.SeekCurrent:
		np = r.pos + offset
	case io.SeekEnd:
		np = r.size + offset
	}
	if np < 0 {
		return 0, errors.New("неверная позиция")
	}
	r.pos = np
	return np, nil
}

// cmdSetKey: qoldau.exe set-key — ввести записанный ключ (например, после переноса на новый сервер).
func cmdSetKey() {
	fmt.Println("Введите ключ шифрования (64 символа, как записан в «Настройках»):")
	var line string
	fmt.Scanln(&line)
	line = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(line), " ", ""))
	k, err := hex.DecodeString(line)
	if err != nil || len(k) != 32 {
		fmt.Println("Это не ключ: нужно ровно 64 символа (цифры 0-9 и буквы a-f).")
		os.Exit(1)
	}
	fileKey = k
	// проверяем ключ на первом зашифрованном файле
	ok, checked := true, false
	filepath.Walk(filesDir, func(p string, info os.FileInfo, err error) error {
		if checked || err != nil || info.IsDir() || !isEncrypted(p) {
			return nil
		}
		checked = true
		r, _, c, err := openDoc(p)
		if err != nil {
			ok = false
			return filepath.SkipAll
		}
		defer c.Close()
		if _, err := io.ReadAll(r); err != nil {
			ok = false
		}
		return filepath.SkipAll
	})
	if !ok {
		fmt.Println("Ключ не подходит к документам на этом сервере. Проверьте, что ключ записан без ошибок.")
		os.Exit(1)
	}
	if _, err := os.Stat(keyPath()); err == nil {
		os.Rename(keyPath(), keyPath()+".old")
	}
	os.MkdirAll(dataDir, 0o755)
	if err := os.WriteFile(keyPath(), []byte(line+"\n"), 0o600); err != nil {
		fmt.Println("Не удалось записать ключ:", err)
		os.Exit(1)
	}
	fmt.Println("Ключ сохранён. Перезапустите программу (Ostanovit.bat, затем Zapustit.bat).")
}
