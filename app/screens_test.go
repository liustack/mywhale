package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/theme"
)

// screen 是应用里的一屏，怎么走到那里。数注意力和出图都走这一份清单，多了一屏就加在这里。
type screen struct {
	name  string
	whale int64   // 是哪头鲸鱼的，0 是不只一头
	side  float32 // 左边那一列多宽，不是主窗口的才写
	// own 是这一屏自己带着一件要你看的事：正在问「真的要删吗」，或者东西被传了出去。
	own bool
	// due 是自己另造了一份数据的那几屏，里面有几件要你定的事。
	due int
	// odd 是要凑齐的那一份数据才走得到的，平常的一天里没有。
	odd  bool
	show func(t testing.TB, world *fake.World) *ui.Tester
}

// high 是把一条对话和右栏从头到尾都摊开的高，一屏里看不到的也数进去。
const high float32 = 2600

// screens 是全部的屏。tall 是摊开了数，不然就是平常打开那么高。
func screens(tall bool) []screen {
	h := theme.WindowHeight
	if tall {
		h = high
	}
	// 先开得很高，要点的都露着，点完再回到要的高。
	window := func(world *fake.World, whale int64, t testing.TB, do func(d *desk)) *ui.Tester {
		d := open(t, setup{w: theme.WindowWidth, h: high, still: true, world: world, saved: app.Saved{Whale: whale}})
		if do != nil {
			do(d)
		}
		d.Resize(theme.WindowWidth, h)
		d.Advance(settle)
		return d.Tester
	}
	var out []screen
	names := []struct {
		id   int64
		name string
	}{{fake.Accounts, "每月对账"}, {fake.Main, "小鲸"}, {fake.Release, "1.4 发版"}, {fake.Tokyo, "东京之行"}, {fake.Practice, "练口语"}, {fake.Builds, "夜里的构建"}, {fake.Newborn, "Podcast"}}
	for _, k := range names {
		out = append(out, screen{name: k.name + "的对话", whale: k.id, odd: k.id == fake.Newborn, show: func(t testing.TB, w *fake.World) *ui.Tester { return window(w, k.id, t, nil) }})
	}
	add := func(name string, whale int64, do func(d *desk, t testing.TB)) {
		out = append(out, screen{name: name, whale: whale, show: func(t testing.TB, w *fake.World) *ui.Tester {
			return window(w, whale, t, func(d *desk) { do(d, t) })
		}})
	}
	tap := func(names ...string) func(d *desk, t testing.TB) {
		return func(d *desk, t testing.TB) {
			for _, n := range names {
				d.tap(t, n)
			}
		}
	}
	out = append(out, screen{name: "等你处理", show: func(t testing.TB, w *fake.World) *ui.Tester {
		return window(w, 0, t, func(d *desk) { d.press(ui.Cmd|ui.Shift, ui.KeyI) })
	}})
	add("右栏：后台任务的经过", fake.Tokyo, func(d *desk, t testing.TB) {
		d.ClickAt(d.named(ui.RoleButton, "看经过")[0])
		d.Advance(time.Second)
	})
	add("右栏：定时任务", fake.Builds, tap("跑一遍构建"))
	add("右栏：全部产物", fake.Main, tap("全部 7 个"))
	add("右栏：记忆", fake.Main, tap("记忆"))
	add("右栏：技能", fake.Main, tap("技能"))
	add("右栏：连接器", fake.Accounts, tap("连接器"))
	add("搜索面板", fake.Main, func(d *desk, t testing.TB) { d.press(ui.Cmd, ui.KeyK) })
	add("搜索面板，打了字", fake.Main, func(d *desk, t testing.TB) { d.press(ui.Cmd, ui.KeyK); d.Type("账"); d.Advance(settle) })

	for _, th := range things() {
		out = append(out, screen{name: th.name, whale: -1, due: th.own, show: func(t testing.TB, _ *fake.World) *ui.Tester {
			d := th.show(t, setup{w: theme.WindowWidth, h: high, still: true})
			d.Resize(theme.WindowWidth, h)
			d.Advance(settle)
			return d.Tester
		}})
	}

	for _, p := range []health.Problem{health.SignedOut, health.Offline, health.OutOfCredit, health.WhaleBroken, health.NoSearch, health.Uploaded, health.Missing} {
		add("出了事："+string(p), fake.Accounts, func(d *desk, t testing.TB) { d.world.SetProblem(p); d.Advance(settle) })
		out[len(out)-1].own = p == health.Uploaded
	}

	page := func(name string, at app.Pane, own bool, steps ...string) {
		out = append(out, screen{name: "设置：" + name, side: theme.SettingsSide, own: own, odd: len(steps) > 0 && steps[0] == "账本", show: func(t testing.TB, w *fake.World) *ui.Tester {
			d := prefs(t, prefsSetup{still: true, pane: at, world: w, h: high})
			for _, s := range steps {
				if err := d.Click(s); err != nil {
					t.Fatal(err)
				}
				d.Advance(settle)
			}
			if !tall {
				d.fitted(theme.SettingsHeight)
			}
			return d.Tester
		}})
	}
	page("通用", app.PaneGeneral, false)
	page("通知", app.PaneNotices, false)
	page("花费", app.PaneSpending, false)
	library := func(name string, open func(t testing.TB, o prefsSetup) *drawer, own bool, pick string, steps ...string) {
		out = append(out, screen{name: name, side: theme.LibrarySide, own: own, odd: pick == "账本", show: func(t testing.TB, w *fake.World) *ui.Tester {
			d := open(t, prefsSetup{still: true, world: w, h: high})
			if pick != "" {
				d.pick(t, pick)
			}
			for _, s := range steps {
				if err := d.Click(s); err != nil {
					t.Fatal(err)
				}
				d.Advance(settle)
			}
			if !tall {
				d.Resize(theme.LibraryWidth, theme.LibraryHeight)
				d.Advance(settle)
			}
			return d.Tester
		}})
	}
	library("技能窗口", skillsIn, false, "")
	library("技能窗口：一个没生效的", skillsIn, false, "发布前检查")
	library("技能窗口：新建", skillsIn, false, "", "新建技能…")
	page("连接器", app.PaneConnectors, false)
	page("一个连接器", app.PaneConnectors, false, "待办清单")
	page("连不上的连接器", app.PaneConnectors, false, "账本")
	page("要删连接器", app.PaneConnectors, true, "账本", "删掉连接器…")
	page("浏览器", app.PaneBrowser, false)
	page("操作电脑", app.PaneComputer, false)
	page("文件夹", app.PaneFolders, false)
	return out
}
