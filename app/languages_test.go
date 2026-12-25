package app_test

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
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
	const notes = "- Whales remember **better**\n- Search is faster"
	ready := func(s *update.Status) { s.Phase, s.Version, s.Notes = update.Ready, "1.1.0", notes }
	type screen struct {
		show  func(t *testing.T, tag string) *ui.Tester
		mixed bool // 画面里有假数据的中文，或者还没换完的部分，不查汉字
	}
	screens := map[string]screen{
		"general": {show: func(t *testing.T, tag string) *ui.Tester {
			return prefs(t, prefsSetup{pane: app.PaneGeneral, lang: tag}).Tester
		}},
		"general-largest": {show: func(t *testing.T, tag string) *ui.Tester {
			return prefs(t, prefsSetup{pane: app.PaneGeneral, lang: tag, text: ui.NewSignal[float32](20), dark: true}).Tester
		}},
		"main": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			return open(t, setup{lang: tag, history: 40}).Tester
		}},
		"main-delete": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			d := open(t, setup{lang: tag, saved: app.Saved{Whale: fake.Ledger}})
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
		"update-undone": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			return updatingIn(t, tag, &updater{}, updates.News{Undone: &update.Undone{Version: "1.1.0", Reason: "exit status 2"}}).Tester
		}},
		"update-broken": {mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			return updatingIn(t, tag, &updater{}, updates.News{Problem: "exit status 2", Backups: "/Users/you/Library/Application Support/mywhale/backups"}).Tester
		}},
	}
	// 长活的卡片和例行任务。假数据的时间说法在造数据时就定了，所以先定语言。
	said := func(t *testing.T, tag string) {
		apptest.In(t, tag)
		ui.NewTester(func() {}, 1, 1).Close() // 上一张图的界面定过的语言还记着，清掉
	}
	tall := func(t *testing.T, tag string, whale int64) *desk {
		said(t, tag)
		return open(t, setup{w: theme.WindowWidth, h: high, still: true, lang: tag, saved: app.Saved{Whale: whale}})
	}
	// unfold 点开对话里那张完了的卡片。右栏里有一行同名的，不点它。
	unfold := func(t *testing.T, d *desk, id int64) {
		t.Helper()
		k, _ := d.world.Services().Tasks.Task(id)
		for _, at := range d.named(ui.RoleButton, kit.Say(k.Title, k.Word())) {
			if at.X < theme.WindowWidth-theme.InspectorWidth {
				d.ClickAt(at)
				d.Advance(settle)
				return
			}
		}
		t.Fatalf("对话里没有长活 %d 的卡片", id)
	}
	for name, c := range map[string]struct {
		whale int64
		open  []int64
	}{
		"tasks-running": {whale: fake.Scout},
		"tasks-checked": {fake.Main, []int64{fake.TaskRelease}},
		"tasks-claimed": {fake.Linguist, []int64{fake.TaskClaimed}},
		"tasks-failed":  {fake.Ledger, []int64{fake.TaskFailed, fake.TaskLost}},
		"tasks-asking":  {whale: fake.Keeper},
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
	routine("routine-detail", fake.Keeper, func(t *testing.T, d *desk) { d.tap(t, "看夜里的构建") })
	routine("routine-over", fake.Keeper, func(t *testing.T, d *desk) { d.tap(t, "Release Notes Digest") })
	routine("routine-delete", fake.Keeper, func(t *testing.T, d *desk) {
		d.tap(t, "看夜里的构建")
		d.tap(t, locales.RoutineDelete())
	})
	routine("routine-edit", fake.Keeper, func(t *testing.T, d *desk) {
		d.tap(t, "Release Notes Digest")
		d.tap(t, locales.RoutineRaise())
	})
	for name, rhythm := range map[string]func() string{
		"routine-new": nil, "routine-new-weekly": locales.RoutineWeekly, "routine-new-monthly": locales.RoutineMonthly,
		"routine-new-hourly": locales.RoutineHourly, "routine-new-once": locales.RoutineOnce, "routine-new-folder": locales.RoutineOnFolder,
	} {
		routine(name, fake.Keeper, func(t *testing.T, d *desk) {
			d.tap(t, locales.RoutineAdd())
			if rhythm != nil {
				d.tap(t, locales.RoutineFormWhen())
				if err := d.ChooseMenuItem(rhythm()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	for _, p := range []health.Problem{health.Missing, health.Unfamiliar, health.Broken, health.SignedOut, health.Offline, health.OutOfCredit, health.ModelError, health.NoMemory,
		health.RateLimited, health.ServerError, health.Uploaded, health.WhaleBroken, health.NoSearch, health.NoSkill, health.NoConnector, health.NoNotices} {
		screens["health-"+string(p)] = screen{mixed: true, show: func(t *testing.T, tag string) *ui.Tester {
			who := fake.Linguist
			if p.Alone() {
				who = fake.Ledger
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
