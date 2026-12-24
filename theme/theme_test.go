package theme_test

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/liustack/mywhale/theme"
)

func luminance(c s.Color) float64 {
	ch := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrast(a, b s.Color) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// 每种会拿来写字的颜色，在它会出现的底色上都读得清。
func TestTextIsReadable(t *testing.T) {
	for _, c := range []struct {
		name   string
		ink    s.Color
		ground s.Color
		least  float64
	}{
		{"正文在对话底上", theme.Text, theme.Canvas, 7},
		{"二级在对话底上", theme.Secondary, theme.Canvas, 4.5},
		{"三级在对话底上", theme.Tertiary, theme.Canvas, 4.5},
		{"二级在卡片上", theme.Secondary, theme.Sheet, 4.5},
		{"三级在卡片上", theme.Tertiary, theme.Sheet, 4.2},
		{"你的话", theme.OnInk, theme.Ink, 7},
		{"在等你", theme.Buoy, theme.Canvas, 4.5},
		{"核对过了", theme.Moss, theme.Canvas, 4.5},
		{"出错了", theme.Coral, theme.Canvas, 4.5},
	} {
		il, id, _ := c.ink.Pair()
		gl, gd, _ := c.ground.Pair()
		if got := contrast(il, gl); got < c.least {
			t.Errorf("浅色，%s：对比度 %.2f，至少要 %.1f", c.name, got, c.least)
		}
		if got := contrast(id, gd); got < c.least {
			t.Errorf("深色，%s：对比度 %.2f，至少要 %.1f", c.name, got, c.least)
		}
	}
}
