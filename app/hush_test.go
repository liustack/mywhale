package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/locales"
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
			}
		})
	}
}
