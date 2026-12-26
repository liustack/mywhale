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

// 左栏选中的那行一直是灰底，点了也不变蓝，访达的边栏就是这样。键盘走进这一列时那行里画一圈，整列不另画框。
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
	// ring 是选中那行贴着上沿的一点，焦点环画在这里。
	ring := func() color.RGBA {
		a, _ := d.starts("1.4 发版")
		return d.Image().RGBAAt(int(a.Bounds.X+a.Bounds.W/2)*2, int(a.Bounds.Y+1)*2)
	}
	if got := floor("1.4 发版"); !gray(got) {
		t.Errorf("键盘在这一列（%q），选中的那行应当还是灰底，是 %v", d.holds(), got)
	}
	if got := ring(); gray(got) {
		t.Errorf("键盘在这一列（%q），选中的那行里没有焦点环 %v", d.holds(), got)
	}
	if got := edge(); got != plain {
		t.Errorf("整列画了框：%v，本来是 %v", got, plain)
	}
	// 键盘上下换鲸鱼照旧。
	d.press(0, ui.KeyDown)
	if got := d.win.Now().Whale; got != fake.Tokyo {
		t.Errorf("按下箭头应当到东京之行，到了 %v", got)
	}
	d.press(0, ui.KeyUp)
	// 用鼠标点一行，换过去，还是灰底，也不画圈。
	a, _ := d.starts("东京之行")
	d.ClickAt(center(a.Bounds))
	d.Advance(time.Second)
	if got := floor("东京之行"); !gray(got) || got == bare {
		t.Errorf("点过的那行应当是灰底，是 %v", got)
	}
	b, _ := d.starts("东京之行")
	if got := d.Image().RGBAAt(int(b.Bounds.X+b.Bounds.W/2)*2, int(b.Bounds.Y+1)*2); !gray(got) {
		t.Errorf("点过的那行画了焦点环 %v", got)
	}
}
