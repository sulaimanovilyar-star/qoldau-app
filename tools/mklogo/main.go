// mklogo рисует значок программы из логотипа Qoldau Study, который лежит в шаблонах договоров
// (assets/contract-logo.jpg: чёрная птица над рукой и надпись QOLDAU STUDY на белом):
// белый логотип на оранжево-красном квадрате со скруглёнными углами.
//
//	go run ./tools/mklogo
//
// Пишет assets/icon.png (значок окна и ярлыков) и web/logo.png (вверху слева и на экране входа).
// Если появится логотип в лучшем качестве, положите его вместо contract-logo.jpg и запустите снова.
package main

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"

	"golang.org/x/image/draw"
)

var bg = color.NRGBA{0xD9, 0x50, 0x2B, 0xFF} // тот же оранжево-красный, что у прежнего значка

func main() {
	f, err := os.Open("assets/contract-logo.jpg")
	if err != nil {
		fail(err)
	}
	src, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		fail(err)
	}
	// маска: тёмное — логотип, белое — фон
	b := src.Bounds()
	mask := image.NewGray(b)
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			l := color.GrayModel.Convert(src.At(x, y)).(color.Gray).Y
			a := (235 - float64(l)) / (235 - 70)
			a = math.Max(0, math.Min(1, a))
			mask.SetGray(x, y, color.Gray{uint8(a * 255)})
			if a > 0.15 {
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x+1), max(maxY, y+1)
			}
		}
	}
	crop := image.Rect(minX, minY, maxX, maxY)
	const S = 1024 // рисуем крупно, потом уменьшаем — края получаются ровные
	w := S * 78 / 100
	h := w * crop.Dy() / crop.Dx()
	if h > S*62/100 {
		h = S * 62 / 100
		w = h * crop.Dx() / crop.Dy()
	}
	big := image.NewGray(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(big, big.Bounds(), mask, crop, draw.Src, nil)
	out := image.NewNRGBA(image.Rect(0, 0, S, S))
	ox, oy := (S-w)/2, (S-h)/2+S/50
	r := float64(S) * 0.2 // скругление углов
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			cov := corner(float64(x)+0.5, float64(y)+0.5, float64(S), r)
			if cov <= 0 {
				continue
			}
			c := bg
			if x >= ox && x < ox+w && y >= oy && y < oy+h {
				a := float64(big.GrayAt(x-ox, y-oy).Y) / 255
				a = smooth(0.3, 0.7, a) // чёткие края после увеличения
				c.R = uint8(float64(c.R)*(1-a) + 255*a)
				c.G = uint8(float64(c.G)*(1-a) + 255*a)
				c.B = uint8(float64(c.B)*(1-a) + 255*a)
			}
			c.A = uint8(255 * cov)
			out.SetNRGBA(x, y, c)
		}
	}
	for _, t := range []struct {
		path string
		size int
	}{{"assets/icon.png", 256}, {"web/logo.png", 256}} {
		dst := image.NewNRGBA(image.Rect(0, 0, t.size, t.size))
		draw.CatmullRom.Scale(dst, dst.Bounds(), out, out.Bounds(), draw.Src, nil)
		g, err := os.Create(t.path)
		if err != nil {
			fail(err)
		}
		if err := png.Encode(g, dst); err != nil {
			fail(err)
		}
		g.Close()
		fmt.Println("готово:", t.path)
	}
}

// corner: какая доля точки внутри квадрата со скруглёнными углами (сглаживание края).
func corner(x, y, s, r float64) float64 {
	cx := math.Max(r-x, math.Max(0, x-(s-r)))
	cy := math.Max(r-y, math.Max(0, y-(s-r)))
	if cx <= 0 || cy <= 0 {
		if x < 0 || y < 0 || x > s || y > s {
			return 0
		}
		return 1
	}
	d := math.Hypot(cx, cy)
	return math.Max(0, math.Min(1, r-d+0.5))
}

func smooth(a, b, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-a)/(b-a)))
	return t * t * (3 - 2*t)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
