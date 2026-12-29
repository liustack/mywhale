package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
)

// 今天没人看着时的上限到了，停下了几件。对话里说这件事的那一行就能放宽，「需要你的」里也有一张，
// 两处是同一件事。放宽了，停下的自己接着做，提示条写放宽到多少、接着做了几件，两处都收走。
func TestTodaysLimitIsRaisedWhereItIsSaid(t *testing.T) {
	for _, where := range []string{"对话里", "需要你的"} {
		d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}})
		d.world.OverDay(fake.Tokyo, 3)
		d.Advance(time.Second)
		purse := d.world.Services().Spending
		was, _ := purse.Limits()
		if !d.HasText("今天没人看着时的花费到上限了") {
			t.Fatalf("对话里没说到了上限：%q", d.Texts())
		}
		if where == "需要你的" {
			d.press(ui.Cmd|ui.Shift, ui.KeyI)
			d.Advance(time.Second)
			if !d.HasText("今天的上限到了") || !d.HasText("停下了 3 件") {
				t.Fatalf("「需要你的」里没有今天的上限：%q", d.Texts())
			}
		}
		d.tap(t, "放宽今天的上限")
		items := d.Menu()
		if len(items) == 0 || !strings.HasPrefix(items[0], "放宽到 ") {
			t.Fatalf("%s：放宽的菜单是 %q", where, items)
		}
		if err := d.ChooseMenuItem(items[0]); err != nil {
			t.Fatal(err)
		}
		d.Advance(time.Second)
		now, _ := purse.Limits()
		if now.Day <= was.Day {
			t.Errorf("%s：一天的上限还是 %d", where, now.Day)
		}
		if today, _ := purse.Today(); today.Held != 0 {
			t.Errorf("%s：放宽以后还停着 %d 件", where, today.Held)
		}
		if !slices.ContainsFunc(d.Texts(), func(s string) bool { return strings.Contains(s, "接着做了 3 件") }) {
			t.Errorf("%s：没说接着做了几件：%q", where, d.Texts())
		}
		if _, ok := d.starts("放宽今天的上限"); ok {
			t.Errorf("%s：放宽了还留着那颗按钮", where)
		}
		if d.HasText("今天的上限到了") {
			t.Errorf("%s：「需要你的」里还有那张", where)
		}
	}
}
