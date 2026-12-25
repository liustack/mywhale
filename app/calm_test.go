package app_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/kit/kittest"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// 注意力的预算，规矩在 docs/design.md 的「状态标记和图标」。静止的一屏里：
//
//   - 左栏之外，带颜色的标记不多过这一屏里正等你定的事，一件都没有就是零处。
//   - 红色的警报最多一处。收不回来的那颗「批准」是红字，那是这个动作自己的样子，不算警报：
//     一屏上有两张会删东西的审批，两颗都红。它照样占一件等你定的事。
//   - 一件事最多一处。
//   - 左栏一行最多一个点，而且没有红的。
//
// 数的是真画出来的，不是代码里写了几处。新加一屏就写进 screens。
func TestNothingShoutsMoreThanItNeedsTo(t *testing.T) {
	for day, make := range map[string]func(func() time.Time, int) *fake.World{"平常": fake.Calm, "凑齐": fake.New} {
		for _, tall := range []bool{false, true} {
			for _, sc := range screens(tall) {
				if sc.odd && day == "平常" {
					continue
				}
				name := fmt.Sprintf("%s/%s/摊开=%v", day, sc.name, tall)
				t.Run(name, func(t *testing.T) {
					world := make(func() time.Time { return noon }, 0)
					tt := sc.show(t, world)
					due := waiting(world, sc) + sc.due
					if sc.own {
						due++
					}
					side := theme.SidebarWidth
					if sc.prefs {
						side = theme.SettingsSide
					}
					left, rest := budget(t, kittest.Flags(tt), side, due)
					t.Logf("左栏 %d，别处 %d，等你定的 %d", left, rest, due)
				})
			}
		}
	}
}

// waiting 是这一屏里正等你定的有几件。
func waiting(world *fake.World, sc screen) (n int) {
	if sc.prefs {
		return 0
	}
	sv := world.Services()
	for _, it := range sv.Pending.Items() {
		if sc.whale == 0 || it.Whale == sc.whale {
			n++
		}
	}
	for _, k := range sv.Whales.Whales() {
		if k.State == whales.Blocked && (sc.whale == 0 || k.ID == sc.whale) {
			n++
		}
	}
	return n
}

// budget 照上面的几条查一屏，返回左栏和别处各有几处。
func budget(t *testing.T, flags []kit.Flag, side float32, due int) (left, rest int) {
	t.Helper()
	rows, told, red := map[float32]string{}, map[string]bool{}, 0
	for _, f := range flags {
		if f.At.X < side {
			left++
			if was, ok := rows[f.At.Y]; ok {
				t.Errorf("左栏一行里有两个点：%s 和 %s", was, f.Of)
			}
			if rows[f.At.Y] = f.Of; f.Tone == kit.Alarm || f.Tone == kit.Gone {
				t.Errorf("左栏里「%s」是红的", f.Of)
			}
			continue
		}
		rest++
		if f.Tone == kit.Alarm {
			red++
		}
		if told[f.Of] {
			t.Errorf("「%s」不止一处带颜色", f.Of)
		}
		told[f.Of] = true
	}
	if rest > due {
		t.Errorf("带颜色的有 %d 处，正等你定的只有 %d 件：%v", rest, due, flags)
	}
	if red > 1 {
		t.Errorf("红色的警报有 %d 处", red)
	}
	return left, rest
}

// 「等你处理」里同时有两张会删东西的审批，两颗「批准」都是红字，一颗都不能因为别处红过了就画成平常的。
func TestEveryDeletionIsRed(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	d := open(t, setup{w: theme.WindowWidth, h: high, still: true, world: world})
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	var want, got []string
	for _, it := range world.Services().Pending.Items() {
		if it.Request != nil && it.Request.Loses {
			want = append(want, fmt.Sprintf("request %d", it.Request.ID))
		}
	}
	for _, f := range kittest.Flags(d.Tester) {
		if f.Tone == kit.Gone {
			got = append(got, f.Of)
		}
	}
	if len(want) < 2 || !slices.Equal(got, want) {
		t.Errorf("红字的是 %q，会删东西的是 %q", got, want)
	}
}

// 平常的一天，小鲸那一屏一处颜色都没有。整个窗口就两个点：1.4 发版等你批准，练口语有新的。
func TestAnOrdinaryDayIsQuiet(t *testing.T) {
	d := open(t, setup{still: true, world: fake.Calm(func() time.Time { return noon }, 40)})
	var got []string
	for _, f := range kittest.Flags(d.Tester) {
		got = append(got, fmt.Sprintf("%s %d", f.Of, f.Tone))
	}
	if want := []string{fmt.Sprintf("1.4 发版 %d", kit.Asks), fmt.Sprintf("练口语 %d", kit.News)}; !slices.Equal(got, want) {
		t.Errorf("带颜色的是 %q，应当是 %q", got, want)
	}
}

// 批准了却没做，红一处。连着两次也只红最后一次，你接着说了话，它就退成和别的一样。
func TestAnAlarmStepsBackOnceYouHaveSpoken(t *testing.T) {
	world := fake.Calm(func() time.Time { return noon }, 0)
	d := open(t, setup{still: true, world: world, saved: app.Saved{Whale: fake.Main}})
	red := func() (n int) {
		for _, f := range kittest.Flags(d.Tester) {
			if f.Tone == kit.Alarm {
				n++
			}
		}
		return n
	}
	for range 2 {
		world.Overrule(fake.Main)
		d.Advance(settle)
		if n := red(); n != 1 {
			t.Fatalf("该红一处，红了 %d 处", n)
		}
	}
	d.Type("知道了，再试一次")
	d.Key(0, ui.KeyEnter)
	d.Advance(settle)
	if n := red(); n != 0 {
		t.Errorf("说过话了还红着 %d 处", n)
	}
	if !d.HasText("你批准了，DeepSeek Harness 却没让它做") {
		t.Error("那句话不该没了")
	}
}
