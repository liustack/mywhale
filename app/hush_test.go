package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 在系统通知上关掉一类，人多半不在窗口前，那句话和「撤销」等窗口到了最前面才出来，等多久都行。
func TestTurningAKindOffOnItsNotification(t *testing.T) {
	d := open(t, setup{})
	bell := d.world.Services().Notices
	off := locales.NoticesIsOffTaskDone()
	d.SetWindowActive(false)
	d.hush(t, notices.TaskDone)
	d.Advance(time.Minute)
	if !bell.Muted(notices.TaskDone) || bell.Muted(notices.NeedsYou) || bell.Muted(notices.RoutineDone) {
		t.Error("没有当场关掉，或者关多了")
	}
	if d.HasText(off) {
		t.Error("窗口还在后面就说了")
	}
	d.SetWindowActive(true)
	d.Advance(time.Second)
	if !d.HasText(off) {
		t.Fatal("窗口到了最前面，没说关掉了什么")
	}
	d.click(t, locales.CommonUndo())
	if bell.Muted(notices.TaskDone) {
		t.Error("撤销了还关着")
	}
	d.SetWindowActive(false)
	d.SetWindowActive(true)
	d.Advance(time.Minute)
	if d.HasText(off) {
		t.Error("说了两遍")
	}
}

// 还没回到窗口就在设置里又打开了，不再说它关着。
func TestAKindTurnedOnAgainIsNotSaidToBeOff(t *testing.T) {
	d := open(t, setup{})
	d.SetWindowActive(false)
	d.hush(t, notices.RoutineDone)
	d.Advance(time.Second)
	if err := d.world.Services().Notices.Mute(notices.RoutineDone, false); err != nil {
		t.Fatal(err)
	}
	d.SetWindowActive(true)
	d.Advance(time.Second)
	if d.HasText(locales.NoticesIsOffRoutineDone()) {
		t.Error("开着却说关了")
	}
}

// hush 照真窗口外面那一层做：先关，再告诉窗口。
func (d *desk) hush(t *testing.T, k notices.Kind) {
	t.Helper()
	if err := d.world.Services().Notices.Mute(k, true); err != nil {
		t.Fatal(err)
	}
	d.win.Hushed(k, nil)
}

// 没关成要说，不能让人以为关了。
func TestAKindThatCouldNotBeTurnedOffIsTold(t *testing.T) {
	d := open(t, setup{})
	d.win.Hushed(notices.TaskDone, errors.New("磁盘满了"))
	d.Advance(time.Second)
	if !d.HasText(locales.CommonNotChanged()) || !d.HasText("磁盘满了") || d.HasText(locales.NoticesIsOffTaskDone()) {
		t.Error("没关成，没照实说")
	}
}

// 通知上点的没算数，也等回到窗口才说，说清为什么，点「去看看」就到那件事。
func TestAClickThatDidNotCountIsTold(t *testing.T) {
	d := open(t, setup{})
	d.SetWindowActive(false)
	looked := 0
	d.win.NotTaken(errors.New(locales.ErrorAskOver()), func() { looked++ })
	d.Advance(time.Minute)
	if d.HasText(locales.NoticesNotTaken()) {
		t.Error("窗口还在后面就说了")
	}
	d.SetWindowActive(true)
	d.Advance(time.Second)
	if !d.HasText(locales.NoticesNotTaken()) || !d.HasText(locales.ErrorAskOver()) {
		t.Fatal("没说没算数，或者没说为什么")
	}
	d.click(t, locales.NoticesLook())
	if looked != 1 {
		t.Errorf("去看了 %d 次", looked)
	}
}

// oldVersion 是小鲸在问的那个提问，选项底下能自己写一句。
const oldVersion = 701

// unsent 照真窗口外面那一层做：屏幕锁着时在通知上写了一句，没交出去。
func (d *desk) unsent(text string, waits func() bool) {
	d.win.NotSent(errors.New(locales.ErrorScreenLocked()), app.Unsent{Ask: oldVersion, Text: text, Waits: waits}, func() {})
}

func yes() bool { return true }

// toQuestion 让小鲸的那个提问露出来：底下有汇总的卡片时，它可能在看得到的地方上面。
func (d *desk) toQuestion(t *testing.T) {
	t.Helper()
	for _, e := range d.world.Services().Conversations.Entries(fake.Main, 0, 500) {
		if e.Question != nil && e.Question.ID == oldVersion {
			d.win.Visit(fake.Main, e.ID, 0)
			d.Advance(time.Second)
			return
		}
	}
	t.Fatal("小鲸的对话里没有那个提问")
}

// 通知上写的那句没算数，提问还等着：回到窗口，那句话在它的卡片里，按一下「回答」就交出去。自己不会交。
func TestWordsThatDidNotCountWaitOnTheCard(t *testing.T) {
	const words = "支持到年底"
	written := func(d *desk) string {
		a, _ := d.AccessByRole(ui.RoleTextField, locales.QuestionOwn())
		return a.Value
	}
	d := open(t, setup{saved: app.Saved{Whale: fake.Main}})
	d.SetWindowActive(false)
	d.unsent("  支持到\n年底 ", yes)
	d.Advance(time.Minute)
	if got := written(d); got != "" || d.HasText(locales.NoticesNotSent()) {
		t.Errorf("窗口还在后面，卡片里已经是 %q", got)
	}
	d.SetWindowActive(true)
	d.Advance(time.Second)
	if got := written(d); got != "支持到 年底" || !d.HasText(locales.NoticesNotSent()) || !d.HasText(locales.ErrorScreenLocked()) {
		t.Fatalf("卡片里是 %q，窗口里是 %q", got, d.Texts())
	}
	d.Advance(time.Minute)
	if !d.HasText("旧版本支持到什么时候，README 里怎么写？") || written(d) == "" {
		t.Fatal("没按就交出去了")
	}
	d.click(t, locales.QuestionAnswer())
	d.win.Settle() // 不等反悔的那几秒
	d.Advance(time.Second)
	if q := d.question(t); q.Reply != "支持到 年底" {
		t.Errorf("交出去的是 %+v", q)
	}

	// 等窗口到前面这一会儿已经不等了，就不放，照旧只说没算数。
	d = open(t, setup{saved: app.Saved{Whale: fake.Main}})
	d.unsent(words, func() bool { return false })
	d.Advance(time.Second)
	if got := written(d); got != "" || !d.HasText(locales.NoticesNotTaken()) {
		t.Errorf("不等了的，卡片里是 %q", got)
	}

	// 那一格里正写着的不丢，同一句不写两遍。
	d = open(t, setup{saved: app.Saved{Whale: fake.Main}})
	d.toQuestion(t)
	d.tap(t, locales.QuestionOwn())
	d.Type("我想想")
	d.unsent(words, yes)
	d.Advance(time.Second)
	if got := written(d); got != "我想想 "+words {
		t.Errorf("原来写了「我想想」，现在是 %q", got)
	}

	// 刚在卡片上答过、还能反悔的不动。
	d = open(t, setup{saved: app.Saved{Whale: fake.Main}})
	d.toQuestion(t)
	d.tap(t, "先不写")
	d.unsent(words, yes)
	d.Advance(time.Second)
	if d.HasText(locales.NoticesNotSent()) || !d.HasText(locales.NoticesNotTaken()) {
		t.Errorf("答过了还说放进了卡片：%q", d.Texts())
	}
	d.win.Settle() // 不等反悔的那几秒
	d.Advance(time.Second)
	if q := d.question(t); q.Reply != "" || len(q.Picked) != 1 {
		t.Errorf("交出去的是 %+v", q)
	}
}

// question 是小鲸那个提问现在的样子。
func (d *desk) question(t *testing.T) approvals.Question {
	t.Helper()
	for _, e := range d.world.Services().Conversations.Entries(fake.Main, 0, 100) {
		if e.Question != nil && e.Question.ID == oldVersion {
			return *e.Question
		}
	}
	t.Fatal("那个提问不见了")
	return approvals.Question{}
}

// 拍给人看，两种语言，深浅各一张。
func TestShootHush(t *testing.T) {
	for _, tag := range apptest.Languages {
		t.Run(tag, func(t *testing.T) {
			apptest.In(t, tag)
			for look, dark := range map[string]bool{"light": false, "dark": true} {
				d := open(t, setup{dark: dark, lang: tag})
				d.hush(t, notices.TaskDone)
				d.Advance(time.Second)
				if !d.HasText(locales.NoticesIsOffTaskDone()) {
					t.Errorf("%s：没说", tag)
				}
				d.shoot(t, "hush-"+look+"-"+tag)

				d = open(t, setup{dark: dark, lang: tag})
				d.win.NotTaken(errors.New(locales.ErrorAskOver()), func() {})
				d.Advance(time.Second)
				if !d.HasText(locales.NoticesLook()) {
					t.Errorf("%s：没给去看的地方", tag)
				}
				d.shoot(t, "not-taken-"+look+"-"+tag)

				d = open(t, setup{dark: dark, lang: tag, saved: app.Saved{Whale: fake.Main}})
				d.unsent("支持到年底", yes)
				d.Advance(time.Second)
				d.tap(t, locales.QuestionOwn())
				d.shoot(t, "not-sent-"+look+"-"+tag)

				d = open(t, setup{dark: dark, lang: tag, w: theme.WindowMinWidth, h: theme.WindowMinHeight, saved: app.Saved{Whale: fake.Main}})
				d.unsent("支持到年底", yes)
				d.Advance(time.Second)
				d.shoot(t, "not-sent-small-"+look+"-"+tag)
			}
		})
	}
}
