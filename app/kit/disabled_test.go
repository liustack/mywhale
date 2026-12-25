package kit_test

import (
	"image/color"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// 按不了的按钮和系统的一样：底淡一档，字是浅灰，主按钮也变灰。数是系统的按钮在屏幕上量的。
func TestDisabledButtonsLookLikeTheSystems(t *testing.T) {
	for dark, want := range map[bool][2]int{false: {246, 182}, true: {39, 95}} {
		tt := ui.NewTesterWith(func() {
			theme.Apply(ui.Current())
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(theme.LG), s.Gap(theme.LG)).Children(func() {
				kit.Button("存存存存", kit.Plain, func() {}).Disabled(true).Style(s.Width(100))
				kit.Button("存存存存", kit.Prominent, func() {}).Disabled(true).Style(s.Width(100))
			})
		}, 300, 80, ui.TesterOptions{Dark: dark})
		tt.SetScale(2)
		tt.Advance(time.Second)
		im := tt.Image()
		for i, x0 := range []int{40, 280} {
			fill := im.RGBAAt(x0+30, 68)
			ink := fill
			for x := x0 + 40; x < x0+160; x++ {
				for y := 50; y < 86; y++ {
					if c := im.RGBAAt(x, y); off(c, fill) > off(ink, fill) {
						ink = c
					}
				}
			}
			if d := int(fill.G) - want[0]; d < -4 || d > 4 || fill.R != fill.B {
				t.Errorf("深色 %v 第 %d 颗，底是 %v，应当在 %d 上下", dark, i, fill, want[0])
			}
			if d := int(ink.G) - want[1]; d < -8 || d > 8 {
				t.Errorf("深色 %v 第 %d 颗，字是 %v，应当在 %d 上下", dark, i, ink, want[1])
			}
		}
		tt.Close()
	}
}

func off(a, b color.RGBA) int { return max(int(a.G)-int(b.G), int(b.G)-int(a.G)) }
