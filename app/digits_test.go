package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 光标在输入框里时按数字打出来的是字，选项右边的数字就不露。离开了输入框它们才在，也才管用。
func TestNumbersShowOnlyWhenTheyWork(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Main}})
	const first = "写具体日期"
	ink := func() (n int) {
		a, ok := d.starts(first)
		if !ok {
			t.Fatalf("选项不在：%q", d.Texts())
		}
		img := d.Image()
		x, y := int(a.Bounds.X+a.Bounds.W-40)*2, int(a.Bounds.Y+a.Bounds.H/2)*2
		paper := img.RGBAAt(x, y)
		for i := x; i < x+76; i++ {
			for j := y - 16; j < y+16; j++ {
				if img.RGBAAt(i, j) != paper {
					n++
				}
			}
		}
		return n
	}
	for range 20 {
		if a, ok := d.starts(first); ok && a.Bounds.Y > theme.BarHeight+20 && a.Bounds.Y < 600 {
			break
		}
		d.Scroll(ui.Point{X: 620, Y: 420}, 0, -100)
		d.Advance(time.Second)
	}
	if d.holds() != "跟小鲸说" {
		t.Fatalf("光标应当在输入框里，在 %q", d.holds())
	}
	if n := ink(); n != 0 {
		t.Errorf("正打着字，选项的数字还露着（%d 点）", n)
	}
	d.press(ui.Shift, ui.KeyTab)
	d.Advance(time.Second)
	if d.holds() == "跟小鲸说" || ink() == 0 {
		t.Errorf("光标离开了输入框（在 %q），数字应当露出来", d.holds())
	}
}
