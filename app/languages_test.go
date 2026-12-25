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
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/locales"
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
	screens["whale-new"] = at(fake.Main, command("new"))
	screens["whale-edit"] = at(fake.Writer, command("rename"))
	screens["leaf-thread"] = at(fake.Writer, command("aside"))
	screens["leaf-files"] = at(fake.Main, command("files"))
	screens["leaf-routine"] = at(fake.Main, func(t *testing.T, d *desk) { d.tap(t, "写日报") })
	screens["leaf-skills"] = at(fake.Writer, func(t *testing.T, d *desk) { d.click(t, locales.HandSkills()) })
	screens["leaf-connectors"] = at(fake.Writer, func(t *testing.T, d *desk) { d.click(t, locales.HandConnectors()) })
	screens["leaf-memory"] = at(fake.Writer, func(t *testing.T, d *desk) { d.click(t, locales.HandMemory()) })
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
