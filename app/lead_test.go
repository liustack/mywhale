package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 字放大了，卡片里没有图标的几行也跟着往右让，和有图标的行一条线。
func TestCardLinesUpAtEverySize(t *testing.T) {
	for _, size := range []float32{12, theme.SizeBody, 20} {
		d := open(t, setup{h: 3000, w: theme.WindowWidth, saved: app.Saved{Whale: fake.Release, TextSize: size}})
		at := func(words string) ui.Rect {
			t.Helper()
			r, ok := d.Find(words)
			if !ok {
				t.Fatalf("%v 号字找不到「%s」：%q", size, words, d.Texts())
			}
			return r
		}
		same := func(a, b string) {
			t.Helper()
			if x, y := at(a).X, at(b).X; x < y-0.5 || x > y+0.5 {
				t.Errorf("%v 号字，「%s」从 %v 起，「%s」从 %v 起", size, a, x, b, y)
			}
		}
		same("3 行没变", "删掉 旧版公告.md，改 2 个文件")
		es := d.world.Services().Conversations.Entries(fake.Release, 0, 1)
		if err := d.world.Services().Skills.Ask(fake.Release, es[0].ID, es[0].ID, "写周报的办法", 0); err != nil {
			t.Fatal(err)
		}
		d.step(80)
		d.Advance(time.Second)
		same("1.", "存成技能：写周报的办法")
	}
}
