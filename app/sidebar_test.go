package app_test

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 左栏选中的那行说键盘在哪：在这一列是强调色，在别处是灰的。整列不另画框。
func TestWhaleListSaysWhereTheKeysAre(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
	floor := func(prefix string) color.RGBA { // 一行左边那点留白，没有字也没有头像
		a, ok := d.starts(prefix)
		if !ok {
			t.Fatalf("左栏没有「%s」", prefix)
		}
		return d.Image().RGBAAt(int(a.Bounds.X+3)*2, int(a.Bounds.Y+a.Bounds.H/2)*2)
	}
	gray := func(c color.RGBA) bool { return c.R == c.G && c.G == c.B }
	bare := floor("每月对账")
	if got := floor("1.4 发版"); !gray(got) || got == bare {
		t.Errorf("键盘在输入框里，选中的那行应当是灰底，是 %v，没选中的是 %v", got, bare)
	}
	edge := func() color.RGBA { // 整列的左边沿，框要是有就画在这里
		a, _ := d.starts("Podcast")
		return d.Image().RGBAAt(int(a.Bounds.X-1)*2, int(a.Bounds.Y+a.Bounds.H+60)*2)
	}
	plain := edge()
	for range 30 {
		if a, ok := d.starts(d.holds()); ok && a.Bounds.X < theme.SidebarWidth && a.Bounds.Y > 130 {
			break
		}
		d.press(0, ui.KeyTab)
	}
	d.Advance(time.Second)
	if got := floor("1.4 发版"); gray(got) {
		t.Errorf("键盘在这一列（%q），选中的那行还是灰的 %v", d.holds(), got)
	}
	if got := edge(); got != plain {
		t.Errorf("整列画了框：%v，本来是 %v", got, plain)
	}
}
