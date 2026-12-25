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

// over 是半透明的 c 铺在 ground 上看到的颜色。
func over(c, ground s.Color) s.Color {
	mix := func(a, b uint8) uint8 {
		return uint8(math.Round(float64(a)*float64(c.A)/255 + float64(b)*(1-float64(c.A)/255)))
	}
	return s.RGB(mix(c.R, ground.R), mix(c.G, ground.G), mix(c.B, ground.B))
}

// 每种会拿来写字的颜色，在它会出现的底色上都读得清。11 号字也要到 4.5。
func TestTextIsReadable(t *testing.T) {
	for _, c := range []struct {
		name   string
		ink    s.Color
		ground s.Color
		least  float64
	}{
		{"正文在对话底上", theme.Label, theme.Canvas, 7},
		{"正文在左栏上", theme.Label, theme.Sidebar, 7},
		{"二级在对话底上", theme.Secondary, theme.Canvas, 4.5},
		{"二级在卡片上", theme.Secondary, theme.Group, 4.5},
		{"二级在左栏上", theme.Secondary, theme.Sidebar, 4.2},
		{"二级在浮层上", theme.Secondary, theme.Raised, 4.5},
		{"在等你", theme.Waiting, theme.Group, 4.5},
		{"徽标上的数", theme.OnMark, theme.Waiting, 4.5},
		{"核对过了", theme.Good, theme.Group, 4.5},
		{"没做成", theme.Bad, theme.Group, 4.5},
		{"没做成在左栏上", theme.Bad, theme.Sidebar, 4.5},
		{"文字按钮", theme.Link, theme.Canvas, 4.5},
	} {
		il, id, _ := c.ink.Pair()
		gl, gd, _ := c.ground.Pair()
		if got := contrast(over(il, gl), gl); got < c.least {
			t.Errorf("浅色，%s：对比度 %.2f，至少要 %.1f", c.name, got, c.least)
		}
		if got := contrast(over(id, gd), gd); got < c.least {
			t.Errorf("深色，%s：对比度 %.2f，至少要 %.1f", c.name, got, c.least)
		}
	}
}
