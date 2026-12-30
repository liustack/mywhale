package app_test

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 滚动条照系统的来：两头的淡出盖不到它，它的轨道从工具栏下面起，到输入框上面止。
func TestTheChatScrollerStaysClearOfTheEdgeFades(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d := open(t, setup{dark: dark, history: 40})
		mid := ui.Point{X: theme.SidebarWidth + 300, Y: 420}
		d.Scroll(mid, 0, -900)
		d.Advance(time.Second)
		right := float32(theme.WindowWidth - theme.InspectorWidth)
		d.Scroll(mid, 0, -20)
		d.MoveTo(ui.Point{X: right - 8, Y: 420})
		d.Advance(200 * time.Millisecond)
		img := d.Image()
		// 轨道那一列，和它左边什么都没有的一列。图是两倍的。
		at := func(x, y float32) color.Color { return img.At(int(x*2), int(y*2)) }
		track := func(y float32) color.Color { return at(right-9, y) }
		bare := func(y float32) bool { return track(y) == at(right-19, y) }
		full := track(300)
		if full == at(right-19, 300) {
			t.Fatal("没量到滚动条的轨道")
		}
		if y := float32(theme.BarHeight + 6); track(y) != full {
			t.Errorf("dark=%v: 工具栏下沿的轨道被淡出盖住了：%v，应该是 %v", dark, track(y), full)
		}
		if y := float32(theme.BarHeight / 2); !bare(y) {
			t.Errorf("dark=%v: 轨道伸到了工具栏底下", dark)
		}
		field, ok := d.Find("跟小鲸说")
		if !ok {
			t.Fatal("没找到输入框")
		}
		// 小鲸底下有汇总的卡片时，底下那一截从卡片起，「回到最新」贴在它上面，影子落在轨道上，量它下面那一点。
		top, above := field.Y, float32(24)
		if cards, ok := d.Find(locales.DigestLabel()); ok {
			top, above = cards.Y, 12
		}
		if y := top - above; track(y) != full {
			t.Errorf("dark=%v: 输入框上沿的轨道被淡出盖住了：%v，应该是 %v", dark, track(y), full)
		}
		if y := top + 4; !bare(y) {
			t.Errorf("dark=%v: 轨道伸到了汇总的卡片底下", dark)
		}
		if y := field.Y + field.H/2; !bare(y) {
			t.Errorf("dark=%v: 轨道伸到了输入框底下", dark)
		}
	}
}
