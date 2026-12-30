package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
)

// updater 是一个听测试话的更新器。
type updater struct {
	mu    sync.Mutex
	s     update.Status
	fns   []func(update.Status)
	calls []string
	until time.Time
	fail  error                  // 下一次 Restart 或 Check 返回它
	then  []func(*update.Status) // Check 走过的几步
	hold  chan struct{}          // 不是 nil 的话，Check 等它关上才回来
}

func (u *updater) Status() update.Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.s
}

func (u *updater) Subscribe(fn func(update.Status)) func() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.fns = append(u.fns, fn)
	fn(u.s)
	return func() {}
}

func (u *updater) set(fn func(*update.Status)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	fn(&u.s)
	for _, f := range u.fns {
		f(u.s)
	}
}

func (u *updater) called(what string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls = append(u.calls, what)
	err := u.fail
	u.fail = nil
	return err
}

func (u *updater) did(what string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Contains(u.calls, what)
}

func (u *updater) Check(context.Context) error {
	for _, fn := range u.then {
		u.set(fn)
	}
	err := u.called("check")
	if u.hold != nil {
		<-u.hold
	}
	u.set(func(s *update.Status) { s.Err = err })
	return err
}
func (u *updater) Restart(context.Context) error { return u.called("restart") }
func (u *updater) CancelRestart()                { u.called("cancel") }
func (u *updater) Skip() error                   { return u.called("skip") }
func (u *updater) SetAutomatic(on bool) error {
	if err := u.called("automatic"); err != nil {
		return err
	}
	u.set(func(s *update.Status) { s.Automatic = on })
	return nil
}
func (u *updater) Postpone(until time.Time) error {
	u.mu.Lock()
	u.until = until
	u.mu.Unlock()
	return u.called("postpone")
}

// updating 打开一个接着 u 的主窗口。
func updating(t *testing.T, u *updater, news updates.News) *desk {
	t.Helper()
	return updatingIn(t, "zh-CN", u, news)
}

func updatingIn(t *testing.T, lang string, u *updater, news updates.News) *desk {
	t.Helper()
	world := fake.New(func() time.Time { return noon }, 0)
	sv := world.Services()
	sv.Updates, sv.News = u, news
	d := &desk{world: world, win: app.NewWindow(sv, app.Saved{})}
	d.Tester = enter(d.win.View, theme.WindowWidth, theme.WindowHeight, lang, ui.TesterOptions{Now: noon})
	d.Advance(time.Second)
	t.Cleanup(d.Close)
	return d
}

// until 等别的协程把事情交回窗口。
func (d *desk) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		d.Advance(20 * time.Millisecond)
		if ok() {
			return
		}
	}
	t.Fatalf("等不到：%s，窗口里是 %q", what, d.Texts())
}

func (d *desk) click(t *testing.T, label string) {
	t.Helper()
	if err := d.Click(label); err != nil {
		t.Fatal(err)
	}
	d.Advance(600 * time.Millisecond)
}

// command 做菜单里的一件事，能做才做。
func (d *desk) command(t testing.TB, id string) bool {
	t.Helper()
	for _, g := range d.win.Commands() {
		for _, c := range g.Commands {
			if c.ID == id {
				ready := c.Ready == nil || ui.Untrack(c.Ready)
				if ready {
					c.Do()
				}
				return ready
			}
		}
	}
	t.Fatalf("没有 %s 这个命令", id)
	return false
}

func waits(s *update.Status) {
	s.Phase, s.Version, s.Notes = update.Ready, "1.1.0", map[string]string{"en": "Whales remember **better**", "zh-Hans": "鲸鱼记得**更牢**了"}
}

// 有新版只在角落里放一行，不弹窗。点开看得到改了什么，三个选择都到得了更新器。
func TestNewVersionWaitsQuietly(t *testing.T) {
	for _, c := range []struct{ button, call string }{{"重启更新", "restart"}, {"稍后", "postpone"}, {"跳过这一版", "skip"}} {
		t.Run(c.call, func(t *testing.T) {
			u := &updater{s: update.Status{Phase: update.Idle}}
			d := updating(t, u, updates.News{})
			if d.HasText("重启更新") {
				t.Fatal("没有新版却在说更新")
			}
			u.set(waits)
			d.Advance(time.Second)
			if !d.HasText("重启更新") || d.HasText("更牢") {
				t.Fatalf("应当只有一行，不弹出来：%q", d.Texts())
			}
			d.shoot(t, "update-row")
			d.click(t, "重启更新")
			if !d.HasText("更牢") || !d.HasText("MyWhale 1.1.0") {
				t.Fatalf("点开看不到改了什么：%q", d.Texts())
			}
			d.shoot(t, "update-notes")
			buttons := d.named(ui.RoleButton, c.button)
			d.ClickAt(buttons[len(buttons)-1])
			d.until(t, c.call, func() bool { return u.did(c.call) })
			if c.call == "restart" { // 接着在这一张上说
				if !d.HasText("更牢") || !d.HasText("正在重启") {
					t.Fatalf("点了重启，那张小窗口没接着说：%q", d.Texts())
				}
				return
			}
			d.until(t, "小窗口收起来", func() bool { return !d.HasText("更牢") })
			if c.call == "postpone" && !u.until.Equal(noon.Add(24*time.Hour)) {
				t.Errorf("推迟到了 %v，应当是明天这时候", u.until)
			}
		})
	}
}

// sheets 是开着的小窗口。
func (d *desk) sheets() (out []ui.AccessInfo) {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleDialog || a.Role == ui.RoleAlertDialog {
			out = append(out, a)
		}
	}
	return out
}

// toasts 是此刻有几条说更新的提示条。
func (d *desk) toasts() (n int) {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleAlert || a.Role == ui.RoleStatus {
			n++
		}
	}
	return n
}

// pressLast 按叫这个名字的最后一颗按钮：小窗口开着时，前一颗是工具栏上的。
func (d *desk) pressLast(t *testing.T, name string) {
	t.Helper()
	all := d.named(ui.RoleButton, name)
	if len(all) == 0 {
		t.Fatalf("没有「%s」这颗按钮：%q", name, d.Texts())
	}
	d.ClickAt(all[len(all)-1])
	d.Advance(300 * time.Millisecond)
}

// named 是叫这个名字的东西的正中，按读到的顺序。
func (d *desk) named(role ui.AccessRole, name string) []ui.Point {
	var out []ui.Point
	for _, a := range d.AccessAll() {
		if a.Role == role && a.Name == name {
			out = append(out, ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
		}
	}
	return out
}

// 改了什么用界面这种语言说。没有这种语言的说英文，英文也没有就不留空的一块。
func TestNotesAreInTheLanguageOfTheInterface(t *testing.T) {
	const english, chinese = "Whales remember better", "鲸鱼记得更牢了"
	both := map[string]string{"en": english, "zh-Hans": chinese}
	for name, c := range map[string]struct {
		lang  string
		notes map[string]string
		want  string // 空的是一块都没有
	}{
		"中文":      {"zh-CN", both, chinese},
		"英文":      {"en-GB", both, english},
		"没有中文的那份": {"zh-CN", map[string]string{"en": english}, english},
		"没有英文的那份": {"en-GB", map[string]string{"zh-Hans": chinese}, ""},
		"一份都没有":   {"zh-CN", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			u := &updater{}
			u.set(func(s *update.Status) { s.Phase, s.Version, s.Notes = update.Ready, "1.1.0", c.notes })
			d := updatingIn(t, c.lang, u, updates.News{})
			d.click(t, locales.UpdateRestart())
			if !d.HasText("MyWhale 1.1.0") {
				t.Fatalf("没点开：%q", d.Texts())
			}
			for _, text := range both {
				if d.HasText(text) != (text == c.want) {
					t.Errorf("要的是 %q，窗口里是 %q", c.want, d.Texts())
				}
			}
			if shown := slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Name == locales.UpdateNotes() }); shown != (c.want != "") {
				t.Errorf("说明那一块在不在：%v，要的是 %q", shown, c.want)
			}
		})
	}
}

// 开着的时候换了语言，说明跟着换。
func TestNotesFollowAChangeOfLanguage(t *testing.T) {
	u := &updater{}
	u.set(waits)
	d := updating(t, u, updates.News{})
	d.click(t, locales.UpdateRestart())
	d.SetLocale("en")
	d.Advance(time.Second)
	if !d.HasText("Whales remember better") || d.HasText("更牢") {
		t.Errorf("换成了英文，窗口里是 %q", d.Texts())
	}
}

func TestPostponedVersionStaysQuiet(t *testing.T) {
	u := &updater{}
	u.set(waits)
	u.set(func(s *update.Status) { s.Postponed = true })
	d := updating(t, u, updates.News{})
	if d.HasText("重启更新") {
		t.Fatal("说了稍后还在问")
	}
	if !d.command(t, "update") {
		t.Fatal("推迟以后，菜单里应当还能找到它")
	}
	d.Advance(time.Second)
	if !d.HasText("更牢") {
		t.Fatal("自己去检查更新，应当看得到等着的那一版")
	}
}

// 从点菜单到重启，都在同一张小窗口上说，不换地方：在查什么、发现了哪一版、改了什么、下载到哪、什么时候重启。
func TestAskingIsAnsweredInOnePlace(t *testing.T) {
	u := &updater{s: update.Status{Phase: update.Idle}, hold: make(chan struct{})}
	d := updating(t, u, updates.News{Version: "1.0.0"})
	sheet := func(when string, words ...string) {
		t.Helper()
		d.Advance(time.Second)
		if n := len(d.sheets()); n != 1 {
			t.Fatalf("%s，有 %d 张小窗口：%q", when, n, d.Texts())
		}
		if n := d.toasts(); n != 0 {
			t.Errorf("%s，又在提示条里说：%q", when, d.Texts())
		}
		for _, w := range words {
			if !d.HasText(w) {
				t.Errorf("%s，没说「%s」：%q", when, w, d.Texts())
			}
		}
	}
	d.command(t, "update")
	sheet("还没开始查", "正在检查更新", "现在用的是 1.0.0")
	u.set(func(s *update.Status) { s.Phase = update.Checking })
	sheet("在查", "正在检查更新", "现在用的是 1.0.0")
	d.shoot(t, "update-1-checking")

	both := map[string]string{"en": "Whales remember **better**", "zh-Hans": "鲸鱼记得**更牢**了"}
	u.set(func(s *update.Status) {
		s.Phase, s.Version, s.Notes, s.Downloaded, s.Total = update.Downloading, "1.1.0", both, 42, 100
	})
	sheet("在下载", "MyWhale 1.1.0", "现在用的是 1.0.0", "更牢", "正在下载 1.1.0，42%")
	heading := func() ui.Rect {
		a, _ := d.AccessByRole(ui.RoleHeading, "MyWhale 1.1.0")
		return a.Bounds
	}
	title := heading()
	d.shoot(t, "update-2-downloading")

	u.set(waits)
	close(u.hold)
	d.until(t, "说下载好了", func() bool { return d.HasText("下载好了，重启 MyWhale 就换上。") })
	sheet("下载好了", "MyWhale 1.1.0", "现在用的是 1.0.0", "更牢")
	if d.HasText("42%") {
		t.Error("下载好了，进度还在")
	}
	if at := heading(); at.X != title.X || at.W != title.W {
		t.Errorf("下载好了，标题从 %v 挪到了 %v", title, at)
	}
	d.shoot(t, "update-3-ready")

	d.pressLast(t, "重启更新")
	sheet("点了重启", "正在重启", "更牢")
	d.until(t, "去重启", func() bool { return u.did("restart") })
	u.set(func(s *update.Status) { s.Phase, s.WaitingFor = update.Waiting, "每月对账正在回话" })
	sheet("在等鲸鱼", "每月对账正在回话，完了就重启", "MyWhale 1.1.0", "更牢")
	d.shoot(t, "update-4-waiting")
	d.click(t, "取消重启")
	d.until(t, "反悔", func() bool { return u.did("cancel") })
	u.set(func(s *update.Status) { s.Phase, s.WaitingFor = update.Ready, "" })
	sheet("反悔了", "下载好了，重启 MyWhale 就换上。")

	u.set(func(s *update.Status) { s.Phase = update.Restarting })
	sheet("要退出了", "正在重启")
	d.shoot(t, "update-5-restarting")
}

// 用读屏的人，每换一步都听得到，进度不一格一格地念。
func TestEachStepIsReadOut(t *testing.T) {
	u := &updater{s: update.Status{Phase: update.Idle}, hold: make(chan struct{})}
	defer close(u.hold)
	d := updating(t, u, updates.News{Version: "1.0.0"})
	d.command(t, "update")
	d.Advance(time.Second)
	d.Announcements()
	hears := func(step string, want []string, fn func(*update.Status)) {
		t.Helper()
		u.set(fn)
		d.Advance(time.Second)
		if got := d.Announcements(); !slices.Equal(got, want) {
			t.Errorf("%s，念的是 %q，应当是 %q", step, got, want)
		}
	}
	hears("开始下载", []string{"正在下载 1.1.0，0%"}, func(s *update.Status) { s.Phase, s.Version, s.Total = update.Downloading, "1.1.0", 100 })
	hears("下载到一半", nil, func(s *update.Status) { s.Downloaded = 50 })
	hears("下载好了", []string{"1.1.0 下载好了"}, waits)
	hears("在等", []string{"小鲸正在回话，完了就重启"}, func(s *update.Status) { s.Phase, s.WaitingFor = update.Waiting, "小鲸正在回话" })
}

// 收起小窗口不耽误更新，缩回右上角那一颗。点那一颗，回到同一张。
func TestThePutAwaySheetGoesOnInThePill(t *testing.T) {
	u := &updater{s: update.Status{Phase: update.Idle}}
	u.then = []func(*update.Status){func(s *update.Status) {
		s.Phase, s.Version, s.Downloaded, s.Total = update.Downloading, "1.1.0", 42, 100
	}}
	d := updating(t, u, updates.News{Version: "1.0.0"})
	d.command(t, "update")
	d.until(t, "在下载", func() bool { return d.HasText("正在下载 1.1.0，42%") })
	if n := len(d.named(ui.RoleButton, "正在下载 1.1.0，42%")); n != 0 {
		t.Error("小窗口开着，右上角又说一遍")
	}
	d.click(t, "收起")
	if len(d.sheets()) != 0 || !d.HasText("42%") {
		t.Fatalf("收起以后，右上角应当看得到进度：%q", d.Texts())
	}
	d.click(t, "正在下载 1.1.0，42%")
	if len(d.sheets()) != 1 {
		t.Fatalf("点右上角那一颗，没回到小窗口：%q", d.Texts())
	}
	d.click(t, "收起")
	u.set(waits)
	d.Advance(time.Second)
	if !d.HasText("更新") || len(d.sheets()) != 0 || d.toasts() != 0 {
		t.Fatalf("收起以后下载好了，只该是右上角那一颗换了字：%q", d.Texts())
	}

	u.set(func(s *update.Status) { s.Phase, s.WaitingFor = update.Waiting, "每月对账正在回话" })
	d.Advance(time.Second)
	d.click(t, "每月对账正在回话，完了就重启")
	if len(d.sheets()) != 1 || !d.HasText("取消重启") {
		t.Fatalf("点「等着重启」，没回到小窗口：%q", d.Texts())
	}
}

// 收起以后才查完的，没有新版、没查成也要有个回话。
func TestTheAnswerComesEvenWhenTheSheetIsPutAway(t *testing.T) {
	for name, c := range map[string]struct {
		end  func(*update.Status)
		says string
	}{
		"没有新版":     {func(s *update.Status) { s.Phase = update.Idle }, "已经是最新的"},
		"没查成":      {func(s *update.Status) { s.Phase, s.Err = update.Idle, update.ErrNetwork }, "没查成"},
		"说过稍后的那一版": {func(s *update.Status) { waits(s); s.Postponed = true }, "1.1.0 下载好了"},
	} {
		t.Run(name, func(t *testing.T) {
			u := &updater{s: update.Status{Phase: update.Idle}, hold: make(chan struct{})}
			t.Cleanup(func() { close(u.hold) })
			d := updating(t, u, updates.News{Version: "1.0.0"})
			d.command(t, "update")
			u.set(func(s *update.Status) { s.Phase = update.Checking })
			d.Advance(time.Second)
			d.click(t, "收起")
			u.set(c.end)
			d.Advance(time.Second)
			if !d.HasText(c.says) || len(d.sheets()) != 0 {
				t.Errorf("应当在提示条里说「%s」：%q", c.says, d.Texts())
			}
		})
	}
}

// 已经是最新的，说出是哪一版，这一版改了什么点开看得到。
func TestTheLatestVersionIsNamed(t *testing.T) {
	d := updating(t, &updater{s: update.Status{Phase: update.Idle}}, updates.News{Version: "1.0.0", Notes: map[string]string{"zh-Hans": "鲸鱼学会了**等**"}})
	d.command(t, "update")
	d.until(t, "说已经最新", func() bool { return d.HasText("已经是最新的") })
	if !d.HasText("现在用的是 1.0.0") || d.HasText("学会了") {
		t.Fatalf("应当写着版本，说明先收着：%q", d.Texts())
	}
	d.shoot(t, "update-latest")
	d.click(t, "改了什么")
	if !d.HasText("学会了") {
		t.Errorf("点开看不到这一版改了什么：%q", d.Texts())
	}
	d.click(t, "完成")
	if len(d.sheets()) != 0 {
		t.Error("点了完成还不收")
	}
}

// 没成的在原地说，查和下载分得清，能再试。
func TestAFailureIsToldWhereItWasAsked(t *testing.T) {
	u := &updater{s: update.Status{Phase: update.Idle}, fail: fmt.Errorf("%w: no route", update.ErrNetwork)}
	d := updating(t, u, updates.News{Version: "1.0.0"})
	d.command(t, "update")
	d.until(t, "说没查成", func() bool { return d.HasText("没查成") && d.HasText("连不上更新服务器") })
	if d.HasText("no route") || d.toasts() != 0 {
		t.Errorf("把英文说给了用户，或者说到别处去了：%q", d.Texts())
	}
	d.shoot(t, "update-failed")
	d.click(t, "再试一次")
	d.until(t, "说已经最新", func() bool { return d.HasText("已经是最新的") })

	u.hold = make(chan struct{})
	defer close(u.hold)
	d.command(t, "update")
	u.set(func(s *update.Status) { s.Phase, s.Version, s.Total = update.Downloading, "1.1.0", 100 })
	u.set(func(s *update.Status) { *s = update.Status{Phase: update.Idle, Err: update.ErrArchive} })
	d.Advance(time.Second)
	if !d.HasText("1.1.0 没下载成") || !d.HasText("核对不上") || d.HasText("没查成") {
		t.Errorf("没下载成，说的是 %q", d.Texts())
	}
}

// 等的时候出了错，当场说出来，还能再点。
func TestFailedRestartIsTold(t *testing.T) {
	u := &updater{}
	u.set(waits)
	d := updating(t, u, updates.News{})
	u.set(func(s *update.Status) { s.Phase = update.Restarting })
	u.set(func(s *update.Status) { s.Phase, s.Err = update.Ready, update.ErrDidNotQuit })
	d.Advance(time.Second)
	if !d.HasText("没更新成") || !d.HasText("重启更新") {
		t.Fatalf("没退成却没说：%q", d.Texts())
	}
	d.Advance(time.Minute)

	u.fail = fmt.Errorf("%w: other team", update.ErrSigner)
	d.click(t, "重启更新")
	d.pressLast(t, "重启更新")
	d.until(t, "说核对不上", func() bool { return d.HasText("核对不上") })
	if d.HasText("other team") {
		t.Error("把给开发看的英文说给了用户")
	}
	if len(d.sheets()) != 1 || d.toasts() != 0 || d.HasText("正在重启") {
		t.Errorf("应当在同一张小窗口上说：%q", d.Texts())
	}
	d.shoot(t, "update-not-restarted")
	d.pressLast(t, "重启更新") // 还能再点
	d.Advance(time.Second)
	if d.HasText("核对不上") {
		t.Errorf("又点了一次，上次的错还在：%q", d.Texts())
	}
}

// 菜单里那一项跟着变：下载好了，写的是重启更新，点了看得到改了什么。
func TestTheMenuSaysThatAVersionWaits(t *testing.T) {
	u := &updater{s: update.Status{Phase: update.Idle}}
	d := updating(t, u, updates.News{})
	says := func() string {
		for _, g := range d.win.Commands() {
			for _, c := range g.Commands {
				if c.ID == "update" {
					return ui.Untrack(c.Title)
				}
			}
		}
		return ""
	}
	if says() != "检查更新…" {
		t.Errorf("平常写的是 %q", says())
	}
	u.set(waits)
	u.set(func(s *update.Status) { s.Postponed = true }) // 说了稍后，菜单里还找得到
	d.Advance(time.Second)
	if says() != "重启更新…" {
		t.Errorf("有一版等着，写的是 %q", says())
	}
}

// 后台查的结果不打扰人，自己点了检查的才说。
func TestOnlyAskedChecksSpeak(t *testing.T) {
	u := &updater{s: update.Status{Phase: update.Idle}}
	d := updating(t, u, updates.News{})
	u.set(func(s *update.Status) { s.Phase = update.Downloading; s.Version, s.Total = "1.1.0", 100 })
	d.Advance(time.Second)
	if d.HasText("正在下载") {
		t.Fatalf("后台下载打扰了人：%q", d.Texts())
	}
	u.set(func(s *update.Status) { s.Phase, s.Err = update.Idle, update.ErrNetwork })
	d.Advance(time.Second)
	if d.HasText("连不上") {
		t.Fatal("后台没查成也说了")
	}

	u.fail = fmt.Errorf("%w: no route", update.ErrNetwork)
	d.command(t, "update")
	d.until(t, "说连不上", func() bool { return d.HasText("连不上更新服务器") })
	d.Advance(10 * time.Second)

	d.command(t, "update")
	d.until(t, "说已经最新", func() bool { return d.HasText("已经是最新的") })
	d.Advance(10 * time.Second)

	u.set(func(s *update.Status) { s.NeedsOS = "16.0" })
	d.command(t, "update")
	d.until(t, "说要升级系统", func() bool { return d.HasText("macOS 16.0") })
	d.Advance(10 * time.Second)

	u.s.NeedsOS = ""
	u.then = []func(*update.Status){waits}
	d.command(t, "update")
	d.until(t, "说下载好了", func() bool { return d.HasText("下载好了，重启 MyWhale 就换上。") })
}

func TestAskedDownloadShowsProgress(t *testing.T) {
	u := &updater{s: update.Status{Phase: update.Idle}}
	d := updating(t, u, updates.News{})
	// 正好碰上后台在下载：Check 直接回来，进度照样看得到。
	u.then = []func(*update.Status){func(s *update.Status) {
		s.Phase, s.Version, s.Downloaded, s.Total = update.Downloading, "1.1.0", 42, 100
	}}
	d.command(t, "update")
	d.until(t, "看得到进度", func() bool { return d.HasText("42%") })
	u.set(waits)
	d.until(t, "说下载好了", func() bool { return d.HasText("下载好了，重启 MyWhale 就换上。") })
}

// 不能更新的地方说清怎么办。没有更新器的，菜单里那一项是灰的。
func TestPlacesWithoutUpdates(t *testing.T) {
	d := updating(t, &updater{s: update.Status{Phase: update.Off, Err: fmt.Errorf("%w: /Volumes/x", update.ErrPlace)}}, updates.News{})
	if !d.command(t, "update") {
		t.Fatal("放错了地方，点检查应当告诉怎么办")
	}
	d.until(t, "说挪到哪", func() bool { return d.HasText("应用程序") })

	d = open(t, setup{})
	if d.command(t, "update") {
		t.Error("演示数据里不该能检查更新")
	}
}

// 原因再长，摊开以后也在小窗口里滚，「知道了」一直按得到。
func TestALongReasonLeavesTheButtonInReach(t *testing.T) {
	d := updating(t, &updater{}, updates.News{Problem: strings.Repeat("rename MyWhale.app: operation not permitted\n", 90), Backups: "/data/backups"})
	d.click(t, "详情")
	box, _ := d.AccessByRole(ui.RoleAlertDialog, "更新出了问题。")
	if at := d.seen(t, "知道了"); at.Y+at.H > box.Bounds.Y+box.Bounds.H || box.Bounds.Y+box.Bounds.H > theme.WindowHeight {
		t.Errorf("窗口 %v 高，小窗口在 %v，「知道了」在 %v", theme.WindowHeight, box.Bounds, at)
	}
	d.click(t, "知道了")
	if d.HasText("更新出了问题。") {
		t.Error("知道了还不收起来")
	}
}

// 刚更新完、退回去了、退也退不回，打开时各说一次。
func TestLaunchNews(t *testing.T) {
	news := updates.News{Version: "1.1.0", Notes: map[string]string{"zh-Hans": "鲸鱼记得**更牢**了"}, Updated: true}
	d := updating(t, &updater{s: update.Status{Phase: update.Idle}}, news)
	d.until(t, "说更新到了哪", func() bool { return d.HasText("已更新到 1.1.0") })
	if len(d.sheets()) != 0 || d.HasText("更牢") {
		t.Fatalf("一打开就迎面弹了一张：%q", d.Texts())
	}
	d.shoot(t, "update-done")
	d.click(t, "看看")
	if len(d.sheets()) != 1 || !d.HasText("更牢") || !d.HasText("已更新到 1.1.0") {
		t.Fatalf("点了看看，没看到改了什么：%q", d.Texts())
	}
	d.shoot(t, "update-whats-new")
	d.click(t, "完成")
	d.command(t, "update") // 看过了，再点就是检查
	d.until(t, "说已经最新", func() bool { return d.HasText("已经是最新的") })

	d = updating(t, &updater{}, updates.News{Undone: &update.Undone{Version: "1.1.0", Reason: "migration 12 failed"}})
	if !d.HasText("换回来") || d.HasText("migration 12") {
		t.Fatalf("应当说换回来了，英文的原因先收着：%q", d.Texts())
	}
	d.shoot(t, "update-undone")
	// 「详情」是和别处一样就地摊开的一段：在那句话底下，读屏听得到收着还是开着，底下的按钮往下让。
	more := func() ui.AccessInfo {
		a, ok := d.AccessByRole(ui.RoleButton, "详情")
		all := d.Texts()
		if i := slices.Index(all, "详情"); !ok || i < 1 || all[i-1] != "chevron.right" {
			t.Fatalf("没有带箭头的「详情」：%q", all)
		}
		return a
	}
	shut, got := more(), d.seen(t, "知道了")
	if shut.Expanded || shut.Bounds.Y+shut.Bounds.H > got.Y {
		t.Errorf("收着的「详情」念成 %v，在 %v，按钮在 %v", shut.Expanded, shut.Bounds, got)
	}
	d.click(t, "详情")
	if !d.HasText("migration 12") {
		t.Error("点开详情看不到原因")
	}
	if now := more(); !now.Expanded || d.seen(t, "知道了").Y <= got.Y {
		t.Errorf("摊开的「详情」念成 %v，按钮从 %v 到了 %v", now.Expanded, got, d.seen(t, "知道了"))
	}
	d.shoot(t, "update-undone-open")
	d.click(t, "知道了")
	if d.HasText("换回来") {
		t.Error("知道了还不收起来")
	}

	d = updating(t, &updater{}, updates.News{Problem: "exchange: busy", Backups: "/data/backups"})
	if !d.HasText("更新出了问题。") || !d.HasText("/data/backups") {
		t.Fatalf("没说备份在哪：%q", d.Texts())
	}

	d = updating(t, &updater{s: update.Status{Phase: update.Idle, Err: errors.New("rename failed")}}, updates.News{})
	if !strings.Contains(strings.Join(d.Texts(), "\n"), "没装上") {
		t.Fatalf("上次没装上却没说：%q", d.Texts())
	}
}
