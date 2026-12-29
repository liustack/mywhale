package kit_test

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// TestAFocusedFieldShowsAnEdgeWideEnough 看框聚焦时强调色那条边有 FieldFocusWidth 宽，
// 多出来的在框外，框里的字不挪（这一点靠 glow 用影子而不加边宽）。
func TestAFocusedFieldShowsAnEdgeWideEnough(t *testing.T) {
	for _, dark := range []bool{false, true} {
		const left = 40 // 框的左边，在 Padding 里
		tt := ui.NewTesterWith(func() {
			theme.Apply(ui.Current())
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(left)).Children(func() {
				kit.Area(ui.NewSignal(""), "写点什么", 60)
			})
		}, 240, 140, ui.TesterOptions{Dark: dark})
		tt.SetScale(2)
		tt.Frame()
		if err := tt.Focus("写点什么"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		img := tt.Image()
		save(t, img, "field-focused", dark)
		k := img.Bounds().Dx() / 240
		y := 70 * k
		plain := img.At(4*k, y)
		inside := img.At((left+20)*k, y)
		// 从框外往里数：和底色不一样、也和框里不一样的那几个像素就是边。
		edge := 0
		for x := (left - 6) * k; x < (left+6)*k; x++ {
			c := img.At(x, y)
			if tinted(c, plain) && tinted(c, inside) {
				edge++
			}
		}
		if want := int(theme.FieldFocusWidth) * k; edge != want {
			t.Errorf("深色 %v：聚焦的边宽 %d 像素，应当是 %d", dark, edge, want)
		}
	}
}

// tinted 说两个颜色看得出不一样，三个通道一起算：强调色的边在深色底上红通道和底差得不多。
func tinted(a, b interface{ RGBA() (r, g, b, a uint32) }) bool {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	d := func(x, y uint32) uint32 { return max(x, y) - min(x, y) }
	return d(ar, br)+d(ag, bg)+d(ab, bb) > 0x2000
}
