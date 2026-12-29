package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
)

// verdict 是一张审批这会儿怎么样了。
func (d *desk) verdict(whale, id int64) (out approvals.Request) {
	for _, e := range d.world.Services().Conversations.Entries(whale, 0, 200) {
		if e.Request != nil && e.Request.ID == id {
			out = *e.Request
		}
	}
	return out
}

// tapIn 点一张卡片里的一颗按钮。
func (d *desk) tapIn(t *testing.T, card, name string) {
	t.Helper()
	all := d.AccessAll()
	for _, g := range all {
		if g.Role != ui.RoleGroup || g.Name != card {
			continue
		}
		for _, b := range all {
			if p := center(b.Bounds); b.Role == ui.RoleButton && b.Name == name && g.Bounds.Contains(p) {
				d.ClickAt(p)
				d.Advance(time.Second)
				return
			}
		}
	}
	t.Fatalf("「%s」里没有看得见的「%s」", card, name)
}

// 推迟的一张收成一行，写着什么时候回来。快捷键碰不到它，叫回来就又是原来那张。
func TestLaterFoldsACard(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Main}})
	const card = 601
	d.tapIn(t, "等你批准：把文档站默认换成英文", "以后再说")
	if r := d.verdict(fake.Main, card); !r.PutOff() {
		t.Fatalf("卡片是 %+v", r)
	}
	if !d.HasText("明天 09:00 再提醒你") {
		t.Errorf("没写什么时候回来：%q", d.Texts())
	}
	d.press(ui.Cmd, ui.KeyEnter)
	d.press(ui.Cmd, ui.KeyBackspace)
	if r := d.verdict(fake.Main, card); !r.PutOff() {
		t.Errorf("快捷键定了一张推迟了的：%+v", r)
	}
	d.tap(t, "现在处理")
	if r := d.verdict(fake.Main, card); !r.Open() {
		t.Errorf("叫回来以后是 %+v", r)
	}
	d.press(ui.Cmd, ui.KeyEnter)
	if r := d.verdict(fake.Main, card); r.Verdict != approvals.Approved {
		t.Errorf("批准以后是 %+v", r)
	}
	d.tidy(t)
}

// 「需要你的」里推迟一张，它就不在这里了，说一声什么时候回来，能反悔。
func TestLaterLeavesThePendingPage(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	was := d.world.Services().Pending.Items()
	d.tap(t, "以后再说")
	now := d.world.Services().Pending.Items()
	if len(now) != len(was)-1 || !d.HasText("明天 09:00 再提醒你") {
		t.Fatalf("原来 %d 件，现在 %d 件，屏幕上是 %q", len(was), len(now), d.Texts())
	}
	d.tap(t, "撤销")
	if n := len(d.world.Services().Pending.Items()); n != len(was) {
		t.Errorf("反悔以后有 %d 件", n)
	}
	d.tidy(t)
}

// tapAmong 点名字里带着 card 的那一组里的一颗按钮。
func (d *desk) tapAmong(t *testing.T, card, name string) {
	t.Helper()
	all := d.AccessAll()
	for _, g := range all {
		if g.Role != ui.RoleGroup || !strings.Contains(g.Name, card) {
			continue
		}
		for _, b := range all {
			if p := center(b.Bounds); b.Role == ui.RoleButton && b.Name == name && g.Bounds.Contains(p) {
				d.ClickAt(p)
				d.Advance(time.Second)
				return
			}
		}
	}
	t.Fatalf("「%s」里没有看得见的「%s」", card, name)
}

// 中断了的支线也能以后再说：「需要你的」里它不见了，说一声什么时候回来，能反悔。
// 对话里那一行收成什么时候回来和「现在处理」。
func TestLaterPutsOffAHaltedThread(t *testing.T) {
	const title = "把一年的构建日志按失败原因归类"
	d := open(t, setup{})
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	was := d.world.Services().Pending.Items()
	d.tapAmong(t, title, "以后再说")
	if n := len(d.world.Services().Pending.Items()); n != len(was)-1 || !d.HasText("明天 09:00 再提醒你") {
		t.Fatalf("原来 %d 件，现在 %d 件，屏幕上是 %q", len(was), n, d.Texts())
	}
	if k, _ := d.world.Services().Tasks.Task(fake.TaskSpent); !k.PutOff() {
		t.Fatalf("支线是 %+v", k)
	}
	d.tap(t, "撤销")
	if n := len(d.world.Services().Pending.Items()); n != len(was) {
		t.Errorf("反悔以后有 %d 件", n)
	}

	d = open(t, setup{saved: app.Saved{Whale: fake.Builds}})
	d.tapAmong(t, title, "以后再说")
	if !d.HasText("明天 09:00 再提醒你") {
		t.Fatalf("没写什么时候回来：%q", d.Texts())
	}
	if _, ok := d.AccessNamed("放宽上限"); ok {
		t.Error("推迟了的还摆着放宽上限")
	}
	d.tapAmong(t, title, "现在处理")
	if k, _ := d.world.Services().Tasks.Task(fake.TaskSpent); !k.Halted() {
		t.Errorf("叫回来以后是 %+v", k)
	}
	d.tidy(t)
}
