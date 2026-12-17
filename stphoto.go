package main

import (
	"bytes"
	"errors"
	"hash/fnv"
	"image"
	"image/draw"
	"image/jpeg"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"

	xdraw "golang.org/x/image/draw"
)

// Аватарка студента — его фото 3×4 из документов (слот «Фото 3×4 на белом фоне»). Отдельно её никто
// не загружает: сбор документов прикрепил фото — и оно само встало рядом с ФИО в списке «Студенты».
//
// Файл документа лежит на диске зашифрованным и весит мегабайты, а аватарка нужна маленькая и сразу
// на весь список. Поэтому готовые аватарки хранятся в памяти сервера (в базу и на диск не пишутся),
// а браузер держит их у себя: адрес меняется вместе с фото (?v=).

const (
	stPhotoSlot = "b6"     // «Фото 3×4 на белом фоне» (meta.go)
	stPhotoSide = 160      // сторона аватарки, точек (в списке она меньше — запас для чётких экранов)
	stPhotoMax  = 40 << 20 // файл больше — это не фото 3×4, аватарку из него не делаем
	stPhotoKeep = 3000     // столько аватарок держим в памяти (около 20 МБ), дальше начинаем заново
)

var stPhotoSlot1 = make(chan struct{}, 1) // аватарки раскрываются по одной (stPhotoMake)

var stPhotos = struct {
	sync.Mutex
	m map[string][]byte // путь файла документа → аватарка (JPEG); пустая — из этого файла её не сделать
}{m: map[string][]byte{}}

// stPhotoMark: отметка фото для адреса картинки. Путь файла у каждой загрузки свой, поэтому новая
// загрузка — новая отметка; сам путь наружу не отдаётся.
func stPhotoMark(path string) string {
	h := fnv.New64a()
	h.Write([]byte(path))
	return strconv.FormatUint(h.Sum64(), 16)
}

// fillPhotos отмечает, у кого в документах есть фото 3×4 картинкой. Берётся последняя версия слота:
// если фото заменили на PDF, старая картинка аватаркой не остаётся (её могли заменить как ошибочную).
func fillPhotos(idx map[int64]*Student, in string) {
	rows, err := db.Query(`SELECT d.student_id, d.path, d.mime FROM docs d
		WHERE d.student_id IN (` + in + `) AND d.slot='` + stPhotoSlot + `' AND d.app_id=0 AND d.path<>''
		AND NOT EXISTS(SELECT 1 FROM docs x WHERE x.student_id=d.student_id AND x.slot=d.slot AND x.app_id=0 AND x.version>d.version)
		ORDER BY d.id`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var sid int64
		var path, mt string
		rows.Scan(&sid, &path, &mt)
		s := idx[sid]
		if s == nil {
			continue
		}
		if docKind(mt) == "image" {
			s.photoPath, s.Photo = path, stPhotoMark(path)
		} else {
			s.photoPath, s.Photo = "", ""
		}
	}
}

// hStudentPhoto: аватарка студента. Видит её тот, кому виден сам студент.
func hStudentPhoto(w http.ResponseWriter, r *http.Request, u *User) {
	s, err := loadStudent(pathID(r))
	// size=big — «Посмотреть фото»: фото 3×4 целиком, крупнее (до 720 точек). Только директору и администратору:
	// сотрудники открывают сам документ — с водяным знаком и записью в журнал (files.go hDownload)
	big := r.URL.Query().Get("size") == "big"
	if err != nil || !canView(u, s) || s.photoPath == "" || big && !u.IsDirector() {
		fail(w, 404, "Фото нет")
		return
	}
	data := stPhoto(s.photoPath, big)
	if len(data) == 0 {
		fail(w, 404, "Фото нет")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=2592000")
	w.Header().Set("ETag", `"`+s.Photo+`"`)
	w.Write(data)
}

// stPhoto: готовая аватарка по пути файла документа; nil — аватарки нет.
func stPhoto(rel string, big bool) []byte {
	key := rel
	if big {
		key += "#big"
	}
	stPhotos.Lock()
	data, ok := stPhotos.m[key]
	stPhotos.Unlock()
	if ok {
		return data
	}
	rs, size, closer, err := openDoc(filepath.Join(filesDir, filepath.FromSlash(rel)))
	if err != nil {
		return nil // файла сейчас нет или не открылся ключ: не запоминаем, в следующий раз попробуем снова
	}
	var raw []byte
	if size <= stPhotoMax {
		raw, err = readAllLimit(rs, size)
	}
	closer.Close()
	if err != nil {
		return nil
	}
	if raw != nil {
		if data, err = stPhotoMake(raw, big); err != nil {
			data = nil
		}
	}
	// неудачу тоже запоминаем: испорченный или огромный файл не раскрываем заново при каждом показе списка
	stPhotos.Lock()
	if len(stPhotos.m) >= stPhotoKeep {
		stPhotos.m = map[string][]byte{}
	}
	stPhotos.m[key] = data
	stPhotos.Unlock()
	return data
}

// stPhotoMake: из файла фото — квадратная аватарка (JPEG). На фото 3×4 лицо в верхней части, поэтому
// квадрат берётся ближе к верху: срезаются плечи, а не макушка.
func stPhotoMake(raw []byte, big bool) ([]byte, error) {
	// «бомба»: маленький файл, который при открытии занимает гигабайты памяти (как в watermark.go)
	c, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if c.Width < 16 || c.Height < 16 || c.Width > 20000 || c.Height > 20000 || int64(c.Width)*int64(c.Height) > 80_000_000 {
		return nil, errors.New("фото не подходит по размеру")
	}
	// своя очередь на одно фото: аватарки всего списка не займут оба места общей очереди (wmSlots),
	// и сотрудники открывают документы без ожидания
	stPhotoSlot1 <- struct{}{}
	defer func() { <-stPhotoSlot1 }()
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	// сначала уменьшаем (до 480 точек по длинной стороне, «Посмотреть фото» — до 720), потом поворачиваем:
	// поворот большого фото с телефона попиксельно — секунды, маленького — мгновенно
	side := 480
	if big {
		side = 720
	}
	if b := img.Bounds(); b.Dx() > side || b.Dy() > side {
		w, h := side, b.Dy()*side/b.Dx()
		if b.Dy() > b.Dx() {
			w, h = b.Dx()*side/b.Dy(), side
		}
		small := image.NewRGBA(image.Rect(0, 0, max(w, 1), max(h, 1)))
		draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
		xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, b, draw.Over, nil)
		img = small
	}
	img = applyOrientation(img, exifOrientation(raw)) // фото с телефона часто «лежит на боку»
	if big {                                          // целиком, без обрезки; прозрачный PNG — на белом
		full := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
		draw.Draw(full, full.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(full, full.Bounds(), img, img.Bounds().Min, draw.Over)
		var out bytes.Buffer
		if err := jpeg.Encode(&out, full, &jpeg.Options{Quality: 88}); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	b := img.Bounds()
	n := b.Dx()
	if b.Dy() < n {
		n = b.Dy()
	}
	x0, y0 := b.Min.X+(b.Dx()-n)/2, b.Min.Y+(b.Dy()-n)/5
	dst := image.NewRGBA(image.Rect(0, 0, stPhotoSide, stPhotoSide))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src) // прозрачный PNG — на белом
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, image.Rect(x0, y0, x0+n, y0+n), draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 86}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
