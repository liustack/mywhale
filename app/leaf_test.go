package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
)

// TestTourLeaves 拍右栏里推进来的每一页，给人看。
func TestTourLeaves(t *testing.T) {
	tour(t, func(tag string, at func(whale int64, w float32) *desk) {
		d := at(fake.Main, 0)
		d.Scroll(ui.Point{X: 620, Y: 420}, 0, -700)
		d.Advance(time.Second)
		d.shoot(t, "thread-0-rows"+tag)
		d.tap(t, "消息串，4 条回复")
		d.shoot(t, "thread-1-open"+tag)
	})
}

func tour(t *testing.T, fn func(tag string, at func(whale int64, w float32) *desk)) {
	t.Helper()
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		fn(tag, func(whale int64, w float32) *desk {
			return open(t, setup{dark: dark, w: w, h: 820, history: 60, saved: app.Saved{Whale: whale}})
		})
	}
}

// tap 按名字头几个字找到一颗按钮，点它的正中。
func (d *desk) tap(t testing.TB, name string) {
	t.Helper()
	a, ok := d.starts(name)
	if !ok {
		var all []string
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleButton {
				all = append(all, a.Name)
			}
		}
		t.Fatalf("没有「%s」，有的是 %q", name, all)
	}
	d.ClickAt(center(a.Bounds))
	d.Advance(time.Second)
}
