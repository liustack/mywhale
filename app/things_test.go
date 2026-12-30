package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// thing 是「一头鲸鱼管一件事」那几屏：空白页、接事、归档。数注意力、每种语言走一遍、出图都用这一份。
type thing struct {
	name, file string
	// own 是这一屏自己带着几件要你定的事。
	own  int
	show func(t testing.TB, o setup) *desk
}

// bare 是第一次打开的窗口。
func bare(t testing.TB, o setup) *desk {
	o.world = fake.Empty(func() time.Time { return noon })
	return open(t, o)
}

// calm 是平常的一天，停在一头鲸鱼那里。
func calm(t testing.TB, o setup, whale int64) *desk {
	if o.world == nil {
		o.world = fake.Calm(func() time.Time { return noon }, 40)
	}
	o.saved.Whale = whale
	return open(t, o)
}

// wayPage 开着记住的一件活怎么做的那一篇。
func wayPage(t testing.TB, o setup) *desk {
	d := calm(t, o, fake.Tokyo)
	d.world.Learn(fake.Tokyo, fake.Weekly)
	d.Advance(time.Second)
	d.openKept(t)
	return d
}

func things() []thing {
	return []thing{
		{name: "头一次打开", file: "first", show: bare},
		{name: "新目标", file: "new-goal", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.press(ui.Cmd, ui.KeyN)
			return d
		}},
		{name: "新目标，写了字", file: "new-goal-typed", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.press(ui.Cmd, ui.KeyN)
			d.Type("想学会做天然酵种面包，从养酵种开始")
			return d
		}},
		{name: "新目标的卡片", file: "new-goal-card", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.press(ui.Cmd, ui.KeyN)
			d.Type("想学会做天然酵种面包，从养酵种开始")
			d.press(0, ui.KeyEnter)
			d.step(60)
			d.Advance(settle)
			return d
		}},
		{name: "小鲸底下的汇总", file: "digest", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.world.Stuck(fake.Tokyo, "订酒店要填护照号", "你的护照号", false, true)
			d.Advance(time.Second)
			return d
		}},
		{name: "汇总展开了一张", file: "digest-open", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.tap(t, locales.DigestOneWaits("把 1.4 的公告放上官网"))
			return d
		}},
		{name: "汇总里卡住了的那张", file: "digest-stuck", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.world.Stuck(fake.Tokyo, "订酒店要填护照号", "你的护照号", false, true)
			d.Advance(time.Second)
			d.tap(t, locales.DigestOneStuck("订酒店要填护照号"))
			return d
		}},
		{name: "鲸鱼改了代号", file: "named", show: func(t testing.TB, o setup) *desk { d, _ := taken(t, o); return d }},
		{name: "鼠标在起名那一行上", file: "named-hover", show: func(t testing.TB, o setup) *desk {
			d, _ := taken(t, o)
			a, _ := d.starts(whales.Matter{Name: "面包"}.Said())
			d.MoveTo(center(a.Bounds))
			return d
		}},
		{name: "就地改名", file: "renaming", show: func(t testing.TB, o setup) *desk {
			d, _ := taken(t, o)
			d.tap(t, whales.Matter{Name: "面包"}.Said())
			return d
		}},
		{name: "改名没成", file: "renaming-refused", show: func(t testing.TB, o setup) *desk {
			d, _ := taken(t, o)
			d.tap(t, whales.Matter{Name: "面包"}.Said())
			d.press(ui.Cmd, ui.KeyA)
			d.Type("小鲸")
			d.press(0, ui.KeyEnter)
			return d
		}},
		{name: "编辑鲸鱼", file: "edit", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Tokyo)
			d.command(t, "rename")
			return d
		}},
		{name: "编辑鲸鱼：怎么才算", file: "edit-counts", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Release)
			d.world.Counts(fake.Release, whales.Proven, "v1.4.0 的 tag 打好，安装包在 GitHub Releases 上")
			d.Advance(time.Second)
			d.command(t, "rename")
			return d
		}},
		{name: "它说做成了", file: "goal-reached", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Tokyo)
			d.world.ClaimDone(fake.Tokyo, "机票和酒店都订好了，行程表也排完了。", true,
				approvals.Proof{What: "五天行程.md", Passed: true}, approvals.Proof{What: "https://example.com/booking", Why: locales.TaskWhyLink()})
			return d
		}},
		{name: "它说卡住了", file: "goal-stuck", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Tokyo)
			d.world.Stuck(fake.Tokyo, "订酒店要填护照号", "你的护照号", false, true)
			return d
		}},
		{name: "它说没守住", file: "goal-missed", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Accounts)
			d.world.Counts(fake.Accounts, whales.Kept, "")
			d.world.Stuck(fake.Accounts, "12 月 5 号前没对上账", "一份不带密码的对账单", true, false)
			return d
		}},
		{name: "右栏里的怎么才算", file: "inspector-counts", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Release)
			d.world.Counts(fake.Release, whales.Proven, "v1.4.0 的 tag 打好，安装包在 GitHub Releases 上")
			d.Advance(time.Second)
			for _, a := range d.AccessAll() { // 窗口小了右栏收着，就没有
				if a.Name == locales.GoalCounts() && a.Role == ui.RoleButton {
					d.ClickAt(center(a.Bounds))
				}
			}
			return d
		}},
		{name: "做成并归档", file: "archived-done", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Builds)
			d.command(t, "archive-done")
			return d
		}},
		{name: "小鲸的右栏", file: "inspector-main", show: func(t testing.TB, o setup) *desk { return calm(t, o, fake.Main) }},
		{name: "有事的一头的右栏", file: "inspector-busy", show: func(t testing.TB, o setup) *desk { return calm(t, o, fake.Tokyo) }},
		{name: "刚归档", file: "archived", show: archived},
		{name: "已归档那一组开着", file: "archived-open", show: func(t testing.TB, o setup) *desk {
			d := archived(t, o)
			d.win.Go(fake.Builds)
			d.Advance(8 * time.Second) // 提示条走了
			return d
		}},
		{name: "回来了，问自动化", file: "stopped", show: func(t testing.TB, o setup) *desk {
			d := archived(t, o)
			d.win.Go(fake.Builds)
			d.Advance(8 * time.Second)
			d.press(ui.Cmd|ui.Ctrl, ui.KeyA)
			return d
		}},
		{name: "小鲸提议新开一头", file: "proposed", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.world.Propose()
			return d
		}},
		{name: "建议设成自动化", file: "offer", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Tokyo)
			d.world.Suggest(fake.Tokyo, weekly)
			return d
		}},
		{name: "记住了怎么做", file: "way-kept", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Tokyo)
			d.world.Learn(fake.Tokyo, fake.Weekly)
			return d
		}},
		{name: "以后都照这次来", file: "way-asked", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Tokyo)
			d.world.Wonder(fake.Tokyo, reports)
			return d
		}},
		{name: "以后也这样改", file: "way-change", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Tokyo)
			to := reports
			to.Memory = d.world.Learn(fake.Tokyo, fake.Weekly)
			to.Full = strings.Replace(to.Full, "每段不超过三条", "每段不超过两条", 1)
			d.world.Wonder(fake.Tokyo, to)
			return d
		}},
		{name: "右栏：记忆，记着怎么做一件活", file: "way-list", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.world.Learn(fake.Main, fake.Weekly)
			d.Advance(time.Second)
			if _, ok := d.starts(locales.HandMemory()); ok { // 窗口小了右栏收着，就没有
				d.tap(t, locales.HandMemory())
			}
			return d
		}},
		{name: "右栏：怎么做一件活", file: "way-page", show: wayPage},
		{name: "右栏：改怎么做一件活", file: "way-edit", show: func(t testing.TB, o setup) *desk {
			d := wayPage(t, o)
			d.Advance(time.Second)
			d.tap(t, locales.WayEdit())
			return d
		}},
		{name: "你不在时", file: "missed", own: 1, show: func(t testing.TB, o setup) *desk {
			d, _ := missed(t, o)
			d.win.Go(fake.Tokyo)
			return d
		}},
		{name: "以后再说", file: "later", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			for _, r := range d.world.Services().Pending.Items() {
				if r.Request != nil {
					d.world.Services().Desk.Later(r.Request.ID)
				}
			}
			return d
		}},
		{name: "自动化停用了", file: "given-up", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Builds)
			d.world.GiveUp()
			return d
		}},
		// 平常的一天里本来就等着一件，加上停用的这件。
		{name: "自动化停用了，放进「需要你的」", file: "given-up-tray", own: 2, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Builds)
			d.world.GiveUp()
			d.press(ui.Cmd|ui.Shift, ui.KeyI)
			return d
		}},
		{name: "同意了新开一头", file: "agreed", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.world.Propose()
			d.Advance(time.Second)
			d.press(ui.Cmd, ui.KeyEnter)
			return d
		}},
	}
}

// 这几屏在每种语言、浅色深色、字最大的最小窗口里都画得出来，画的时候不乱读乱写。
func TestTheThingsScreens(t *testing.T) {
	largest := theme.TextSizes[len(theme.TextSizes)-1]
	for _, th := range things() {
		for _, tag := range apptest.Languages {
			for _, o := range []struct {
				name string
				setup
			}{{"light", setup{}}, {"dark", setup{dark: true}}, {"small", setup{w: theme.WindowMinWidth, h: theme.WindowMinHeight, saved: app.Saved{TextSize: largest}}}} {
				t.Run(th.name+"/"+tag+"/"+o.name, func(t *testing.T) {
					apptest.In(t, tag)
					ui.NewTester(func() {}, 1, 1).Close() // 上一张图的界面定过的语言还记着，清掉
					o.lang, o.still = tag, true
					d := th.show(t, o.setup)
					d.Advance(time.Second)
					d.shoot(t, th.file+"-"+tag+"-"+o.name)
					d.tidy(t)
				})
			}
		}
	}
}
