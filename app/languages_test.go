package app_test

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
)

var han = regexp.MustCompile(`\p{Han}`)

// TestScreensInEveryLanguage 把换成从目录取的画面用每种语言各走一遍，设了 MYWHALE_SHOTS 就各拍一张，
// 名字后面带着语言。走到一个画面靠 locales 里的名字，不写死哪种语言。
// 英文里还看得到汉字的，就是漏了没换。还掺着别的字的画面标上 mixed，换完了再去掉。
func TestScreensInEveryLanguage(t *testing.T) {
	notes := map[string]string{"en": "- Whales remember **better**\n- Search is faster", "zh-Hans": "- 鲸鱼记得**更牢**了\n- 搜得更快"}
	ready := func(s *update.Status) { s.Phase, s.Version, s.Notes = update.Ready, "1.1.0", notes }
	type screen struct {
		show  func(t *testing.T, tag string) *ui.Tester
		mixed bool // 画面里有假数据的中文，或者还没换完的部分，不查汉字
	}
	// in 是设置、技能、连接器里的一个窗口，pane 是设置里的一页。高 0 是窗口本来的高，change 改假数据，then 是打开以后再点几下。
	// 用到 locales 里的名字要在开了窗口以后，那时才是这种语言。
	in := func(open func(t testing.TB, o prefsSetup) *drawer, h float32, mixed bool, change func(w *fake.World), then ...func(t *testing.T, d *drawer)) screen {
		return screen{mixed: mixed, show: func(t *testing.T, tag string) *ui.Tester {
			w := fake.New(func() time.Time { return noon }, 0)
			if change != nil {
				change(w)
			}
			d := open(t, prefsSetup{still: true, world: w, h: h, lang: tag})
			for _, step := range then {
				step(t, d)
				d.Advance(settle)
			}
			return d.Tester
		}}
	}
	pane := func(p app.Pane, h float32, mixed bool, change func(w *fake.World), then ...func(t *testing.T, d *drawer)) screen {
		return in(func(t testing.TB, o prefsSetup) *drawer { o.pane = p; return prefs(t, o) }, h, mixed, change, then...)
	}
	screens := map[string]screen{
		"general": {show: func(t *testing.T, tag string) *ui.Tester {
			return prefs(t, prefsSetup{pane: app.PaneGeneral, lang: tag}).Tester
		}},
		"general-largest": {show: func(t *testing.T, tag string) *ui.Tester {
			return prefs(t, prefsSetup{pane: app.PaneGeneral, lang: tag, text: ui.NewSignal[float32](20), dark: true}).Tester
		}},
		// 设置里的几页。假数据里技能、连接器和鲸鱼的名字是中文，按名字点它们。
		"general-blocked": pane(app.PaneGeneral, 0, false, (*fake.World).SilenceNotices),
		"spending":        pane(app.PaneSpending, 0, true, nil),
		"spending-empty":  pane(app.PaneSpending, 0, true, (*fake.World).Bare),
		"spending-over": pane(app.PaneSpending, 0, true, func(w *fake.World) {
			w.Spend(fake.Tokyo, "把近几年的东京游记全部读一遍", 21_300_000, 1_250_000)
		}),
		"skills":       in(skillsIn, 0, true, nil),
		"skills-empty": in(skillsIn, 0, false, (*fake.World).Bare),
		"skills-none": in(skillsIn, 0, true, nil, func(t *testing.T, d *drawer) {
			d.Key(ui.Cmd, ui.KeyF)
			d.Type("zzz")
		}),
		"skill":     in(skillsIn, 900, true, nil, func(t *testing.T, d *drawer) { d.pick(t, "发布前检查") }),
		"skill-new": in(skillsIn, 900, true, nil, func(t *testing.T, d *drawer) { d.do(t, locales.SkillsNew(), locales.CommonMore()) }),
		"skill-unsaved": in(skillsIn, 0, true, nil, func(t *testing.T, d *drawer) {
			d.pick(t, "周报")
			d.do(t, locales.CommonEdit())
			d.Key(ui.Cmd, ui.KeyA)
			d.Type("周报和月报")
			d.do(t, locales.CommonCancel())
		}),
		"connectors-empty": in(connectorsIn, 0, false, (*fake.World).Bare),
		"connector": in(connectorsIn, 1240, true, nil, func(t *testing.T, d *drawer) {
			d.pick(t, "待办清单")
			d.do(t, locales.ToolsEach())
		}),
		"connector-broken": in(connectorsIn, 0, true, nil, func(t *testing.T, d *drawer) { d.pick(t, "账本") }),
		"connector-delete": in(connectorsIn, 0, true, nil, func(t *testing.T, d *drawer) {
			d.pick(t, "账本")
			d.do(t, locales.ConnectorsDelete())
		}),
		"connector-new": in(connectorsIn, 900, true, nil, func(t *testing.T, d *drawer) {
			d.do(t, locales.ConnectorsNew(), locales.CommonMore(), locales.ConnectorFormSecretAdd())
		}),
		"connector-new-program": in(connectorsIn, 900, true, nil, func(t *testing.T, d *drawer) {
			d.do(t, locales.ConnectorsNew(), locales.ConnectorFormLocal(), locales.ConnectorFormSecretAdd())
		}),
		"browser": in(connectorsIn, 1400, true, nil, func(t *testing.T, d *drawer) {
			d.more(t)
			d.do(t, locales.ToolsEach())
		}),
		"browser-nochrome": in(connectorsIn, 900, true, (*fake.World).LoseChrome),
		"computer":         in(connectorsIn, 900, true, nil, func(t *testing.T, d *drawer) { d.pick(t, locales.SettingsComputer()) }),
		"computer-on": in(connectorsIn, 1100, true, func(w *fake.World) {
			w.Operate(func(u *computer.Use) { u.On, u.Control, u.Screen = true, computer.Some, computer.Unknown })
		}, func(t *testing.T, d *drawer) { d.pick(t, locales.SettingsComputer()); d.do(t, locales.CommonMore()) }),
		"computer-unusable": in(connectorsIn, 900, true, func(w *fake.World) { w.Operate(func(u *computer.Use) { u.Usable = false }) },
			func(t *testing.T, d *drawer) { d.pick(t, locales.SettingsComputer()) }),
		"computer-old":  in(connectorsIn, 900, true, (*fake.World).AgeSystem, func(t *testing.T, d *drawer) { d.pick(t, locales.SettingsComputer()) }),
		"folders":       pane(app.PaneFolders, 0, true, nil),
		"folders-empty": pane(app.PaneFolders, 0, true, (*fake.World).Bare),
		"skill-ask": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := open(t, setup{lang: tag})
			d.command(t, "learn")
			return d.Tester
		}},
		"skill-draft": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := open(t, setup{lang: tag})
			d.command(t, "learn")
			d.Advance(time.Second)
			d.tap(t, locales.DraftWrite())
			d.step(80)
			return d.Tester
		}},
		"skill-fix": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := open(t, setup{lang: tag})
			d.command(t, "learn")
			d.Advance(time.Second)
			d.tap(t, locales.DraftWrite())
			d.step(80)
			d.Advance(time.Second)
			d.tap(t, locales.CommonEdit())
			return d.Tester
		}},
		"main": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			return open(t, setup{lang: tag, history: 40}).Tester
		}},
		"main-delete": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := open(t, setup{lang: tag, saved: app.Saved{Whale: fake.Accounts}})
			if !d.command(t, "delete") {
				t.Fatal("这头鲸鱼应当删得掉")
			}
			return d.Tester
		}},
		"update-pill": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			u := &updater{}
			u.set(ready)
			return updatingIn(t, tag, u, updates.News{}).Tester
		}},
		"update-notes": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			u := &updater{}
			u.set(ready)
			d := updatingIn(t, tag, u, updates.News{})
			d.click(t, locales.UpdateRestart())
			return d.Tester
		}},
		"update-waiting": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			u := &updater{}
			u.set(ready)
			d := updatingIn(t, tag, u, updates.News{})
			u.set(func(s *update.Status) {
				s.Phase, s.WaitingFor = update.Waiting, locales.BusyTask("Blue", "Sort the invoices")
			})
			d.Advance(settle)
			d.click(t, locales.UpdateWaitThen(locales.BusyTask("Blue", "Sort the invoices")))
			return d.Tester
		}},
		"update-downloading": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			u := &updater{s: update.Status{Phase: update.Idle}, then: []func(*update.Status){func(s *update.Status) {
				ready(s)
				s.Phase, s.Downloaded, s.Total = update.Downloading, 42, 100
			}}}
			d := updatingIn(t, tag, u, updates.News{Version: "1.0.0"})
			d.command(t, "update")
			d.until(t, "在下载", func() bool { return d.HasText("42%") })
			return d.Tester
		}},
		"update-latest": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := updatingIn(t, tag, &updater{s: update.Status{Phase: update.Idle}}, updates.News{Version: "1.0.0", Notes: map[string]string{"en": "Whales remember better", "zh-Hans": "鲸鱼记得更牢了"}})
			d.command(t, "update")
			d.until(t, "已是最新", func() bool { return d.HasText(locales.UpdateLatest()) })
			return d.Tester
		}},
		"update-failed": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := updatingIn(t, tag, &updater{s: update.Status{Phase: update.Idle}, fail: update.ErrNetwork}, updates.News{Version: "1.0.0"})
			d.command(t, "update")
			d.until(t, "没查成", func() bool { return d.HasText(locales.UpdateErrorNetwork()) })
			return d.Tester
		}},
		"update-undone": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			return updatingIn(t, tag, &updater{}, updates.News{Undone: &update.Undone{Version: "1.1.0", Reason: "exit status 2"}}).Tester
		}},
		"update-broken": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			return updatingIn(t, tag, &updater{}, updates.News{Problem: "exit status 2", Backups: "/Users/you/Library/Application Support/mywhale/backups"}).Tester
		}},
	}
	// 对话和它带出来的几页。窗口开得高，卡片都露着。
	talk := func(t *testing.T, tag string, whale int64) *desk {
		return open(t, setup{lang: tag, w: theme.WindowWidth, h: high, still: true, saved: app.Saved{Whale: whale}})
	}
	for name, whale := range map[string]int64{"main": fake.Main, "ledger": fake.Accounts, "writer": fake.Release, "scout": fake.Tokyo, "keeper": fake.Builds, "newborn": fake.Newborn} {
		screens["chat-"+name] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester { return talk(t, tag, whale).Tester }}
	}
	// 窗口最小、字号最大，输入区和卡片上的按钮放不放得下。
	screens["chat-smallest"] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
		largest := theme.TextSizes[len(theme.TextSizes)-1]
		return open(t, setup{lang: tag, w: theme.WindowMinWidth, h: theme.WindowMinHeight, still: true, saved: app.Saved{Whale: fake.Release, TextSize: largest}}).Tester
	}}
	screens["chat-steps"] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
		d := talk(t, tag, fake.Accounts)
		d.click(t, locales.StepReadFailed("12 月对账单.pdf")) // 列表的行也叫这个名字，点里面那颗按钮
		return d.Tester
	}}
	screens["inbox"] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
		d := talk(t, tag, fake.Main)
		d.press(ui.Cmd|ui.Shift, ui.KeyI)
		return d.Tester
	}}
	screens["files"] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
		d := talk(t, tag, fake.Main)
		d.command(t, "files")
		return d.Tester
	}}
	screens["memories"] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
		d := talk(t, tag, fake.Main)
		// 右栏那一行的名字换没换成目录里的，都走得到。
		name := locales.HandMemory()
		if _, ok := d.starts(name); !ok {
			name = "记忆"
		}
		d.tap(t, name)
		d.tap(t, "预算上限 ¥12,000，超出要重新批")
		return d.Tester
	}}
	screens["tidied"] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
		d := open(t, setup{lang: tag, history: 20, still: true})
		d.command(t, "tidies")
		return d.Tester
	}}
	// 主窗口里走得到的每一页：打开一头鲸鱼，做一两步。
	at := func(whale int64, steps func(t *testing.T, d *desk)) screen {
		return screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := open(t, setup{lang: tag, history: 40, saved: app.Saved{Whale: whale}})
			steps(t, d)
			return d.Tester
		}}
	}
	command := func(id string) func(t *testing.T, d *desk) {
		return func(t *testing.T, d *desk) {
			if !d.command(t, id) {
				t.Fatalf("%s 现在做不了", id)
			}
		}
	}
	screens["hello"] = at(fake.Newborn, func(*testing.T, *desk) {})
	screens["jump"] = at(fake.Main, command("jump"))
	screens["jump-found"] = at(fake.Main, func(t *testing.T, d *desk) {
		command("jump")(t, d)
		d.Advance(time.Second)
		d.Type("周报")
	})
	screens["find"] = at(fake.Main, func(t *testing.T, d *desk) {
		command("find")(t, d)
		d.Advance(time.Second)
		d.Type("周报")
	})
	screens["whale-edit"] = at(fake.Release, command("rename"))
	screens["leaf-files"] = at(fake.Main, command("files"))
	screens["leaf-routine"] = at(fake.Main, func(t *testing.T, d *desk) { d.tap(t, "写日报") })
	screens["leaf-routine-tried"] = at(fake.Main, func(t *testing.T, d *desk) { d.tap(t, "收拾下载文件夹") })
	screens["leaf-skills"] = at(fake.Release, func(t *testing.T, d *desk) { d.click(t, locales.HandSkills()) })
	screens["leaf-connectors"] = at(fake.Release, func(t *testing.T, d *desk) { d.click(t, locales.HandConnectors()) })
	screens["leaf-memory"] = at(fake.Release, func(t *testing.T, d *desk) { d.click(t, locales.HandMemory()) })
	// 支线的卡片和自动化。假数据的时间说法在造数据时就定了，所以先定语言。
	said := func(t *testing.T, tag string) {
		apptest.In(t, tag)
		ui.NewTester(func() {}, 1, 1).Close() // 上一张图的界面定过的语言还记着，清掉
	}
	tall := func(t *testing.T, tag string, whale int64) *desk {
		said(t, tag)
		return open(t, setup{w: theme.WindowWidth, h: high, still: true, lang: tag, saved: app.Saved{Whale: whale}})
	}
	// unfold 点对话里那条支线的一行，推进来它自己的那一页。右栏里有一行同名的，不点它。
	unfold := func(t *testing.T, d *desk, id int64) {
		t.Helper()
		k, _ := d.world.Services().Tasks.Task(id)
		for _, at := range d.named(ui.RoleButton, kit.Say(k.Title, tasks.Where(k), tasks.Status(k))) {
			if at.X < theme.WindowWidth-theme.InspectorWidth {
				d.ClickAt(at)
				d.Advance(settle)
				return
			}
		}
		t.Fatalf("对话里没有支线 %d 的卡片", id)
	}
	for name, c := range map[string]struct {
		whale int64
		open  []int64
	}{
		"tasks-running": {whale: fake.Tokyo},
		"tasks-checked": {fake.Main, []int64{fake.TaskReadme}},
		"tasks-claimed": {fake.Practice, []int64{fake.TaskClaimed}},
		"tasks-failed":  {fake.Accounts, []int64{fake.TaskFailed}},
		"tasks-lost":    {fake.Accounts, []int64{fake.TaskLost}},
		"tasks-asking":  {whale: fake.Builds},
	} {
		screens[name] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := tall(t, tag, c.whale)
			for _, id := range c.open {
				unfold(t, d, id)
			}
			return d.Tester
		}}
	}
	routine := func(name string, whale int64, do func(t *testing.T, d *desk)) {
		screens[name] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			said(t, tag)
			d := open(t, setup{still: true, lang: tag, saved: app.Saved{Whale: whale}})
			do(t, d)
			d.Advance(settle)
			return d.Tester
		}}
	}
	routine("routine-detail", fake.Builds, func(t *testing.T, d *desk) { d.tap(t, "跑一遍构建") })
	routine("routine-over", fake.Builds, func(t *testing.T, d *desk) { d.tap(t, "Dependency Digest") })
	routine("routine-delete", fake.Builds, func(t *testing.T, d *desk) {
		d.tap(t, "跑一遍构建")
		d.tap(t, locales.RoutineDelete())
	})
	routine("routine-edit", fake.Builds, func(t *testing.T, d *desk) {
		d.tap(t, "Dependency Digest")
		d.tap(t, locales.RoutineRaise())
	})
	routine("reminder-detail", fake.Tokyo, func(t *testing.T, d *desk) { d.tap(t, "看房价") })
	routine("reminder-edit", fake.Tokyo, func(t *testing.T, d *desk) {
		d.tap(t, "看房价")
		d.tap(t, locales.CommonEdit())
	})
	routine("routine-new-reminder", fake.Builds, func(t *testing.T, d *desk) {
		d.tap(t, locales.RoutineAdd())
		d.click(t, locales.RoutineReminder())
	})
	routine("routine-new-wait", fake.Builds, func(t *testing.T, d *desk) {
		d.tap(t, locales.RoutineAdd())
		d.tap(t, locales.RoutineFormWhen())
		if err := d.ChooseMenuItem(locales.RoutineOnFolder()); err != nil {
			t.Fatal(err)
		}
		d.Advance(settle)
		d.click(t, locales.RoutineFormSingle())
		d.tap(t, locales.RoutineFormLatest())
		if err := d.ChooseMenuItem(locales.RoutineUntilThen()); err != nil {
			t.Fatal(err)
		}
	})
	for name, rhythm := range map[string]func() string{
		"routine-new": nil, "routine-new-weekly": locales.RoutineWeekly, "routine-new-monthly": locales.RoutineMonthly,
		"routine-new-hourly": locales.RoutineHourly, "routine-new-once": locales.RoutineOnce, "routine-new-folder": locales.RoutineOnFolder,
	} {
		routine(name, fake.Builds, func(t *testing.T, d *desk) {
			d.tap(t, locales.RoutineAdd())
			if rhythm != nil {
				d.tap(t, locales.RoutineFormWhen())
				if err := d.ChooseMenuItem(rhythm()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	for _, p := range []health.Problem{health.Missing, health.NotFound, health.Unfamiliar, health.Broken, health.SignedOut, health.Offline, health.OutOfCredit, health.ModelError, health.NoMemory, health.NoKit,
		health.RateLimited, health.ServerError, health.Uploaded, health.WhaleBroken, health.NoSearch, health.NoSkill, health.NoConnector, health.ModelGone, health.NoNotices} {
		screens["health-"+string(p)] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			who := fake.Practice
			if p.Alone() {
				who = fake.Accounts
			}
			d := open(t, setup{lang: tag, saved: app.Saved{Whale: who}})
			d.world.SetProblem(p)
			return d.Tester
		}}
	}
	for name, sc := range screens {
		for _, tag := range apptest.Languages {
			t.Run(name+"-"+tag, func(t *testing.T) {
				d := &desk{Tester: sc.show(t, tag)}
				d.Advance(time.Second)
				d.shoot(t, name+"-"+tag)
				d.tidy(t)
				d.sized(t)
				if tag != "en" || sc.mixed {
					return
				}
				if left := slices.DeleteFunc(d.Texts(), func(s string) bool { return !han.MatchString(s) }); len(left) > 0 {
					t.Errorf("英文的画面里还有 %q", left)
				}
			})
		}
	}
}
