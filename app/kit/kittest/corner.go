package kittest

import (
	"image"
	"image/color"
	"math"

	"github.com/egoist/mygo/ui"
)

// Corners 量画出来的几颗按钮左上角各有多圆：按那一角缺了多少面积算。rs 是按钮在哪，底要是一整块纯色。
// 整个窗口放大画一遍很慢，几颗一起量，只画一遍。
func Corners(tt *ui.Tester, rs ...ui.Rect) []float32 {
	tt.SetScale(zoom)
	im := tt.Image()
	tt.SetScale(2)
	var out []float32
	for _, r := range rs {
		out = append(out, corner(im, r))
	}
	return out
}

const zoom = 4

func corner(im *image.RGBA, r ui.Rect) float32 {
	const k = zoom
	at := func(x, y float32) color.RGBA { return im.RGBAAt(int(x*k), int(y*k)) }
	ground, face := at(r.X-1, r.Y-1), at(r.X+r.H/2, r.Y+2)
	far := func(a, b color.RGBA) float64 {
		return math.Abs(float64(a.R)-float64(b.R)) + math.Abs(float64(a.G)-float64(b.G)) + math.Abs(float64(a.B)-float64(b.B))
	}
	whole := far(face, ground)
	if whole == 0 {
		return 0
	}
	lack, half := 0.0, int(r.H/2*k)
	left, top := int(math.Round(float64(r.X*k))), int(math.Round(float64(r.Y*k)))
	for y := range half {
		for x := range half {
			lack += 1 - min(far(im.RGBAAt(left+x, top+y), ground)/whole, 1)
		}
	}
	return float32(math.Sqrt(lack/(1-math.Pi/4)) / k)
}
