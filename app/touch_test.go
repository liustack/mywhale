package app_test

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
)

// pull 用两指在一点上拉 n 帧，每帧 dy，不松手。
func (d *desk) pull(at ui.Point, n int, dy float32) {
	d.SendScroll(at, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	for range n {
		d.SendScroll(at, ui.ScrollEvent{DY: dy, Precise: true, Phase: ui.ScrollMoved})
		d.Frame()
	}
}

func (d *desk) lift(at ui.Point) {
	d.SendScroll(at, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	d.Advance(settle)
}

func TestTouchpadPullsPastTheEndAndComesBack(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("回弹只在 macOS 上有")
	}
	talk, side := ui.Point{X: 620, Y: 400}, ui.Point{X: 130, Y: 500}
	for _, c := range []struct {
		name  string
		whale int64
		at    ui.Point
		mark  string // 看它的位置
	}{
		{"长对话的底", fake.Main, talk, "make release-check"},
		{"不满一屏的对话", fake.Linguist, talk, "README 译成英文，别翻译腔。"},
		{"鲸鱼列表", fake.Main, side, "等你批准：删掉 旧版首页.md，改 2 个文件"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := open(t, setup{history: 40, saved: app.Saved{Whale: c.whale}})
			y := func() float32 {
				r, ok := d.Find(c.mark)
				if !ok {
					t.Fatalf("找不到 %s", c.mark)
				}
				return r.Y
			}
			rest := y()
			d.pull(c.at, 20, 20)
			if moved := rest - y(); moved < 10 {
				t.Errorf("拉过头 400，内容只动了 %v", moved)
			}
			if _, ok := d.AccessNamed("回到最新"); ok {
				t.Error("在底部拉过头，不该冒出回到最新")
			}
			d.lift(c.at)
			if y() != rest {
				t.Errorf("松手以后停在 %v，原来在 %v", y(), rest)
			}
		})
	}
}
