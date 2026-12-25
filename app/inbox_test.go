package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/theme"
)

// asker 是「等你处理」里一件事上面「谁、什么时候」那一行，和它是不是整个露在外面。
func (d *desk) asker(t *testing.T, it pending.Item, h float32) (who ui.AccessInfo, whole bool) {
	t.Helper()
	card := float32(-1)
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleGroup && strings.HasSuffix(a.Name, "："+title(it)) {
			card = a.UnclippedBounds.Y
		}
	}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "去") && a.UnclippedBounds.X > theme.SidebarWidth && a.UnclippedBounds.Y < card {
			who = a
		}
	}
	if who.Name == "" {
		t.Fatalf("「%s」上面没有写谁在问", title(it))
	}
	b := who.UnclippedBounds
	return who, b.Y >= theme.BarHeight && b.Y+b.H <= h
}

// 办完一件跳到下一件，或者用上下键换过去，都看得见是谁在问。看不见谁在问就批，会批错。
func TestInboxShowsWhoIsAsking(t *testing.T) {
	for _, h := range []float32{theme.WindowHeight, 560} {
		d := open(t, setup{w: theme.WindowWidth, h: h})
		d.press(ui.Cmd|ui.Shift, ui.KeyI)
		all := d.world.Services().Pending.Items()
		see := func(it pending.Item, how string) {
			t.Helper()
			d.Advance(time.Second)
			if a, ok := d.asker(t, it, h); !ok {
				t.Errorf("窗口高 %v，%s，「%s」在 %v，没露全", h, how, a.Name, a.UnclippedBounds)
			}
		}
		for _, it := range all[1:] {
			d.press(0, ui.KeyDown)
			see(it, "往下换一件")
		}
		for i := len(all) - 2; i >= 0; i-- {
			d.press(0, ui.KeyUp)
			see(all[i], "往上换一件")
		}
		for i, it := range all[:len(all)-1] {
			if it.Request != nil && it.Request.Loses {
				d.press(ui.Cmd, ui.KeyBackspace) // 会删东西的，快捷键只能拒绝
			} else if it.Request != nil {
				d.press(ui.Cmd, ui.KeyEnter)
			} else if d.press(0, ui.Key1); it.Question.Multi {
				d.press(0, ui.KeyEnter)
			}
			see(all[i+1], "办完「"+title(it)+"」")
		}
	}
}

func title(it pending.Item) string {
	if it.Request != nil {
		return it.Request.Title
	}
	return it.Question.Ask
}
