package app_test

import (
	"image/color"
	"testing"

	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// 被卡住就是在等你：那一行右端一个橙点，和别的在等你的一样。左栏里哪里都没有红的。
func TestAStuckWhaleIsWaitingForYou(t *testing.T) {
	d := open(t, setup{still: true})
	img := d.Image()
	k := float32(img.Bounds().Dx()) / theme.WindowWidth
	row, ok := d.starts("每月对账")
	if !ok {
		t.Fatal("左栏里没有每月对账")
	}
	top := row.Bounds
	count := func(from, to float32, hit func(c color.RGBA) bool) (n int) {
		for y := int(top.Y * k); y < int((top.Y+top.H)*k); y++ {
			for x := int(from * k); x < int(to*k); x++ {
				if hit(img.RGBAAt(x, y)) {
					n++
				}
			}
		}
		return n
	}
	end := theme.SidebarWidth - theme.SidebarLead
	if n := count(end-theme.Dot-1, end+1, func(c color.RGBA) bool { return c.R > 240 && c.G > 120 && c.G < 170 && c.B < 80 }); n < 100 {
		t.Errorf("行的右端只有 %d 个橙的像素，橙点不在那里", n)
	}
	if n := count(theme.SidebarLead+theme.FaceRow, end+1, func(c color.RGBA) bool { return c.R > 240 && c.G < 90 && c.B < 90 }); n > 0 {
		t.Errorf("行里还有 %d 个红的像素", n)
	}
}

// 断了网会自己好，不是在等你：左栏没有点，「需要你的」里也没有这一件，只写着没有网络。
func TestWaitingForTheNetworkIsNotWaitingForYou(t *testing.T) {
	d := open(t, setup{still: true})
	tray := func() string {
		a, ok := d.starts("需要你的")
		if !ok {
			t.Fatal("左栏里没有「需要你的」")
		}
		return a.Name
	}
	d.world.Alter(fake.Accounts, func(k *whales.Whale) { k.Doing = "" })
	d.world.Work(fake.TaskLost, func(k *tasks.Task) { k.Phase = tasks.Stopped }) // 它那条中断了的支线也在等你，先不做了
	d.Advance(settle)
	was := tray()
	d.world.SetProblem(health.Offline)
	d.Advance(settle)
	if was != "需要你的，9 件" || tray() != "需要你的，8 件" {
		t.Errorf("断网前是 %s，断网后是 %s，被断网卡住的那头不该算", was, tray())
	}
}
