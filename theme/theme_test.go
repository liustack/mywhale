package theme_test

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
		// 写字的红和绿用系统给增强对比度的那一档，平常那档 11 号字看不清，只画图标和圆点。
		{"差异里加的", theme.GoodInk, theme.Canvas, 4.5},
		{"差异里加的，在卡片上", theme.GoodInk, theme.Group, 4.2},
		{"差异里减的", theme.BadInk, theme.Canvas, 4.5},
		{"差异里减的，在卡片上", theme.BadInk, theme.Group, 4.2},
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

// 聚焦圈、选中的字、按下的主按钮都跟着系统的强调色走。选中的字的底和系统报的只差一级以内。
func TestAccentIsFollowed(t *testing.T) {
	for _, c := range []struct {
		name         string
		accent       string
		dark, strong bool
		halo         s.Color
		marked       string
		pushed       string
	}{
		{"蓝，浅色", "#007aff", false, false, s.RGBA(27, 105, 249, 0.5), "#b3d7ff", "#006ee6"},
		{"蓝，深色", "#007aff", true, false, s.RGBA(44, 170, 255, 0.5), "#3f648c", "#2d87ff"},
		{"橙，浅色", "#f7821b", false, false, s.RGBA(247, 130, 27, 0.5), "#fddabb", "#de7518"},
		{"紫，深色", "#a550a7", true, false, s.RGBA(165, 80, 167, 0.5), "#715771", "#b269b3"},
		{"增强对比度，圈不透明", "#f7821b", false, true, s.RGB(247, 130, 27), "#fddabb", "#de7518"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var cx *ui.Context
			tt := ui.NewTesterWith(func() { cx = ui.Current(); theme.Apply(cx) }, 100, 100, ui.TesterOptions{Dark: c.dark})
			defer tt.Close()
			tt.SetPreferences(ui.Preferences{Accent: s.Hex(c.accent), HighContrast: c.strong})
			tt.Frame()
			for _, k := range []struct {
				name      string
				got, want s.Color
			}{{"聚焦圈", theme.Halo, c.halo}, {"选中的字", s.Palette.Selection, s.Hex(c.marked)}, {"按下的主按钮", theme.Pushed, s.Hex(c.pushed)}} {
				if got := cx.Theme().Resolve(k.got); got != k.want {
					t.Errorf("%s是 %v，应当是 %v", k.name, got, k.want)
				}
			}
		})
	}
}

// 滚动条和悬停提示照系统的，窗口退到后面、换了强调色也不变回去。
func TestSystemBarsAndTips(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var cx *ui.Context
		tt := ui.NewTesterWith(func() { cx = ui.Current(); theme.Apply(cx) }, 100, 100, ui.TesterOptions{Dark: dark})
		tt.SetPreferences(ui.Preferences{Accent: s.Hex("#8f3fff")})
		tt.Frame()
		got := cx.Theme()
		if got.ScrollbarStyle != ui.MacScrollbar(dark) {
			t.Errorf("深色 %v：滚动条是 %+v", dark, got.ScrollbarStyle)
		}
		if got.TooltipDelay != theme.TipWait || got.TooltipWarm != theme.TipWarm {
			t.Errorf("深色 %v：提示等 %v，下一个等到 %v", dark, got.TooltipDelay, got.TooltipWarm)
		}
		tt.Close()
	}
}
