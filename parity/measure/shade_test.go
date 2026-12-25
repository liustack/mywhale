package measure_test

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/liustack/mywhale/parity/measure"
)

func TestReadShade(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	win := image.Rect(100, 80, 300, 280)
	for y := range 400 {
		for x := range 400 {
			dx, dy := max(win.Min.X-x, x-win.Max.X+1, 0), max(win.Min.Y-y, y-win.Max.Y+1, 0)
			a := 0.5 * (1 - math.Hypot(float64(dx), float64(dy))/50)
			if dx == 0 && dy == 0 {
				a = 1
			}
			img.SetNRGBA(x, y, color.NRGBA{A: uint8(255 * max(a, 0))})
		}
	}
	s := measure.ReadShade(img)
	for name, got := range map[string]int{"left": s.Left, "top": s.Top, "right": s.Right, "bottom": s.Bottom} {
		if got < 47 || got > 50 {
			t.Errorf("the shadow goes %d pixels to the %s, want about 49", got, name)
		}
	}
	if math.Abs(s.Near-0.47) > 0.02 || math.Abs(s.Away-0.09) > 0.02 {
		t.Errorf("the shadow is %.2f close by and %.2f away, want about 0.47 and 0.09", s.Near, s.Away)
	}
	if s.Corner != 0 {
		t.Errorf("a square corner is %d round", s.Corner)
	}
}
