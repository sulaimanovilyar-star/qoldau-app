package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

// Водяной знак на фото документов для сотрудников: имя, должность, дата и компьютер
// впечатываются прямо в картинку на сервере. Если сотрудник сфотографирует экран
// или сохранит картинку, на ней будет видно, кто её открыл.

const maxViewSide = 2000 // сотрудникам отдаём уменьшенную копию (для работы хватает)

var (
	wmFontOnce sync.Once
	wmFont     *opentype.Font
)

func wmFace(size float64) font.Face {
	wmFontOnce.Do(func() { wmFont, _ = opentype.Parse(gobold.TTF) })
	f, _ := opentype.NewFace(wmFont, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	return f
}

// wmSlots: одновременно раскрывается не больше двух фото. Фото до 80 Мп занимает в памяти до 320 МБ и
// раскрывается заново при каждом просмотре: без очереди десяток одновременных просмотров (или нарочно
// сделанное «фото» из нулей на сотни килобайт, открытое 20 раз сразу) заняли бы всю память сервера.
var wmSlots = make(chan struct{}, 2)

// watermarkImage декодирует картинку, поворачивает по EXIF, уменьшает и наносит знак. Результат JPEG.
func watermarkImage(src []byte, text string) ([]byte, error) {
	// «бомба»: маленький файл, который при открытии занимает гигабайты памяти и роняет сервер
	if c, _, err := image.DecodeConfig(bytes.NewReader(src)); err != nil {
		return nil, err
	} else if c.Width <= 0 || c.Height <= 0 || c.Width > 20000 || c.Height > 20000 || int64(c.Width)*int64(c.Height) > 80_000_000 {
		return nil, errors.New("фото слишком большое (больше 80 мегапикселей)")
	}
	wmSlots <- struct{}{}
	defer func() { <-wmSlots }()
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	img = applyOrientation(img, exifOrientation(src))
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > maxViewSide || h > maxViewSide {
		if w >= h {
			h, w = h*maxViewSide/w, maxViewSide
		} else {
			w, h = w*maxViewSide/h, maxViewSide
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)

	size := float64(w) / 28
	if size < 14 {
		size = 14
	}
	face := wmFace(size)
	defer face.Close()
	tw := font.MeasureString(face, text).Ceil()
	stepX := tw + int(size*3)
	stepY := int(size * 4)
	// тёмный и светлый слой, чтобы знак был виден и на белом, и на тёмном
	dark := image.NewUniform(color.NRGBA{0, 0, 0, 60})
	light := image.NewUniform(color.NRGBA{255, 255, 255, 70})
	row := 0
	for y := int(size * 2); y < h+stepY; y += stepY {
		off := (row % 2) * stepX / 2
		for x := -stepX + off; x < w; x += stepX {
			for i, c := range []*image.Uniform{light, dark} {
				d := &font.Drawer{Dst: dst, Src: c, Face: face, Dot: fixed.P(x+i, y+i)}
				d.DrawString(text)
			}
		}
		row++
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// exifOrientation находит в JPEG тег ориентации (фото с телефона часто «лежат на боку»).
func exifOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			t := seg[6:]
			var bo binary.ByteOrder = binary.BigEndian
			if string(t[:2]) == "II" {
				bo = binary.LittleEndian
			}
			ifd := int(bo.Uint32(t[4:]))
			if ifd+2 > len(t) {
				return 1
			}
			n := int(bo.Uint16(t[ifd:]))
			for k := 0; k < n; k++ {
				e := ifd + 2 + k*12
				if e+12 > len(t) {
					return 1
				}
				if bo.Uint16(t[e:]) == 0x0112 {
					v := int(bo.Uint16(t[e+8:]))
					if v >= 1 && v <= 8 {
						return v
					}
					return 1
				}
			}
			return 1
		}
		i += 2 + size
	}
	return 1
}

func applyOrientation(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	if o >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.At(b.Min.X+x, b.Min.Y+y)
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			dst.Set(nx, ny, c)
		}
	}
	return dst
}

func readAllLimit(r io.Reader, n int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, n))
}
