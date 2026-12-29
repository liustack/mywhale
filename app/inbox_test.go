package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// asker 是「需要你的」里一件事上面「谁、什么时候」那一行，和它是不是整个露在外面。
func (d *desk) asker(t *testing.T, it pending.Item, h float32) (who ui.AccessInfo, whole bool) {
	t.Helper()
	card := float32(-1)
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleGroup && (strings.HasSuffix(a.Name, "："+title(it)) || it.Task != nil && strings.HasPrefix(a.Name, "支线："+title(it)+"，")) {
			card = a.UnclippedBounds.Y
		}
	}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "去") && a.UnclippedBounds.X > theme.SidebarWidth && a.UnclippedBounds.Y < card {
			who = a
		}
	}
	if who.Name == "" {
		t.Fatalf("「%s」上面没有写谁在问", title(it))
	}
	b := who.UnclippedBounds
	return who, b.Y >= theme.BarHeight && b.Y+b.H <= h
}

// 办完一件跳到下一件，或者用上下键换过去，都看得见是谁在问。看不见谁在问就批，会批错。
func TestInboxShowsWhoIsAsking(t *testing.T) {
	for _, h := range []float32{theme.WindowHeight, 560} {
		d := open(t, setup{w: theme.WindowWidth, h: h})
		d.press(ui.Cmd|ui.Shift, ui.KeyI)
		all := d.world.Services().Pending.Items()
		see := func(it pending.Item, how string) {
			t.Helper()
			d.Advance(time.Second)
			if a, ok := d.asker(t, it, h); !ok {
				t.Errorf("窗口高 %v，%s，「%s」在 %v，没露全", h, how, a.Name, a.UnclippedBounds)
			}
		}
		for _, it := range all[1:] {
			d.press(0, ui.KeyDown)
			see(it, "往下换一件")
		}
		for i := len(all) - 2; i >= 0; i-- {
			d.press(0, ui.KeyUp)
			see(all[i], "往上换一件")
		}
		for i, it := range all[:len(all)-1] {
			if it.Task != nil { // 停在半路的支线没有快捷键，按它卡片上的按钮
				d.settleHalted(t, it)
			} else if it.Request != nil && it.Request.Loses {
				d.press(ui.Cmd, ui.KeyBackspace) // 会删东西的，快捷键只能拒绝
			} else if it.Request != nil {
				d.press(ui.Cmd, ui.KeyEnter)
			} else if d.press(0, ui.Key1); it.Question.Multi {
				d.press(0, ui.KeyEnter)
			}
			see(all[i+1], "办完「"+title(it)+"」")
		}
	}
}

// onInbox 报告眼前是不是「需要你的」那一页。
func (d *desk) onInbox() bool {
	for _, a := range d.AccessAll() {
		if a.Name == "需要你的" && a.Role != ui.RoleButton && a.Bounds.X >= theme.SidebarWidth {
			return true
		}
	}
	return false
}

func title(it pending.Item) string {
	switch {
	case it.Request != nil:
		return it.Request.Title
	case it.Task != nil:
		return it.Task.Title
	}
	return it.Question.Ask
}

// settleHalted 在「需要你的」里按一条停在半路的支线卡片上的按钮：中断了的不做了，停不掉的再停一次。
// 假的停不掉一直停不掉，按完替它停下来。
func (d *desk) settleHalted(t *testing.T, it pending.Item) {
	t.Helper()
	name := "不做了"
	if len(it.Task.Left) > 0 {
		name = "再停一次"
	}
	var card ui.AccessInfo
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleGroup && strings.HasPrefix(a.Name, "支线："+it.Task.Title+"，") && a.Bounds.X > theme.SidebarWidth {
			card = a
		}
	}
	for _, a := range d.AccessAll() {
		b, c := a.Bounds, card.Bounds
		if a.Role == ui.RoleButton && a.Name == name && b.Y >= c.Y && b.Y+b.H <= c.Y+c.H && b.H > 0 {
			d.ClickAt(center(b))
			d.Advance(time.Second)
			if len(it.Task.Left) > 0 {
				d.world.Work(it.Task.ID, func(k *tasks.Task) { k.Left, k.Stopping, k.Phase = nil, false, tasks.Stopped })
			}
			return
		}
	}
	t.Fatalf("「%s」那张卡片上没有「%s」", it.Task.Title, name)
}

// 停在半路的支线和审批、提问一样在「需要你的」里：写着来自哪头鲸鱼、哪条支线，为什么停在这里，
// 按钮和它那一页的一样。在这里接着做，它就退出去，当前的换到下一件。
func TestNeedYouSettlesAHaltedThread(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	all := d.world.Services().Pending.Items()
	at := slices.IndexFunc(all, func(it pending.Item) bool { return it.Key() == pending.Key{Task: fake.TaskLost} })
	if at < 0 {
		t.Fatal("「需要你的」里没有中断了的「补齐 11 月缺的发票」")
	}
	lost := all[at]
	for range at {
		d.press(0, ui.KeyDown)
	}
	d.Advance(time.Second)
	for _, w := range []string{"中断了：应用关过一次，做到一半断了", "它不记得做到哪了，接着做会从头看起"} {
		if !d.HasText(w) {
			t.Errorf("没写「%s」", w)
		}
	}
	if who, _ := d.asker(t, lost, theme.WindowHeight); who.Name != "去看支线：补齐 11 月缺的发票" {
		t.Errorf("上面那一行是 %q", who.Name)
	}
	var cont ui.AccessInfo
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "接着做" && a.Bounds.X > theme.SidebarWidth && a.Bounds.H > 0 {
			cont = a
		}
	}
	if cont.Name == "" {
		t.Fatal("卡片上没有「接着做」")
	}
	d.ClickAt(center(cont.Bounds))
	d.Advance(settle)
	if k, _ := d.world.Services().Tasks.Task(fake.TaskLost); k.Phase != tasks.Running {
		t.Errorf("按了接着做，它是 %s", k.Phase)
	}
	if slices.ContainsFunc(d.world.Services().Pending.Items(), func(it pending.Item) bool { return it.Key() == lost.Key() }) {
		t.Error("接着做了还在「需要你的」里")
	}
}

// 目标的对话里，支线那一行上就能定：中断了的接着做，要批准的那张卡片就摆在那一行底下。
// 不用推进来支线那一页，定了的「需要你的」里也跟着收走。
func TestTheGoalChatSettlesItsThreads(t *testing.T) {
	d := open(t, setup{history: 0, saved: app.Saved{Whale: fake.Accounts}})
	var cont ui.AccessInfo
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "接着做" && a.Bounds.H > 0 {
			cont = a
		}
	}
	if cont.Name == "" {
		t.Fatalf("对话里那一行上没有「接着做」：%q", d.Texts())
	}
	d.ClickAt(center(cont.Bounds))
	d.Advance(settle)
	if _, back := d.workHead(); back.Name != "" {
		t.Error("推进来了支线那一页")
	}
	if k, _ := d.world.Services().Tasks.Task(fake.TaskLost); k.Phase != tasks.Running {
		t.Errorf("按了接着做，它是 %s", k.Phase)
	}
	if slices.ContainsFunc(d.world.Services().Pending.Items(), func(it pending.Item) bool { return it.Key() == pending.Key{Task: fake.TaskLost} }) {
		t.Error("在对话里接着做了，「需要你的」里还有它")
	}

	d = open(t, setup{history: 0, saved: app.Saved{Whale: fake.Builds}})
	if !d.inTalk("删掉 30 天前的构建缓存") {
		t.Fatalf("支线要批准的那张卡片不在对话里：%q", d.Texts())
	}
}

// 停住了的鲸鱼，按钮就在「需要你的」那张卡片上：和它对话里那一行是同一颗，按了还在这一页。
// 底下那一行不再重说一遍。
func TestNeedYouFixesAHaltedWhale(t *testing.T) {
	for _, c := range []struct {
		p    health.Problem
		want string
	}{{health.ModelError, "再试一次"}, {health.SignedOut, "去登录"}} {
		d := haltPractice(t, c.p)
		card := "需要你：" + health.Short(c.p)
		d.tapIn(t, card, c.want)
		if p := d.world.Services().Health.Problem(); p != health.None {
			t.Errorf("%s：按了「%s」，问题还是 %s", c.p, c.want, p)
		}
		if !d.onInbox() {
			t.Errorf("%s：按了「%s」离开了「需要你的」", c.p, c.want)
		}
	}
	d := haltPractice(t, health.SignedOut)
	n := 0
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "去登录" && a.Bounds.H > 0 {
			n++
		}
	}
	if n != 1 {
		t.Errorf("「需要你的」里有 %d 颗「去登录」，应当只在那张卡片上有一颗", n)
	}
}

// haltPractice 让「练口语」被应用的毛病挡住停下来，打开「需要你的」，一路往下走到它那张卡片。
func haltPractice(t *testing.T, p health.Problem) *desk {
	t.Helper()
	d := open(t, setup{})
	d.world.Alter(fake.Practice, func(k *whales.Whale) { k.State, k.Doing, k.Unread = whales.Blocked, "", 0 })
	d.world.SetProblem(p)
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	for range len(d.world.Services().Pending.Items()) + 1 { // 停住了的鲸鱼排在最后
		d.press(0, ui.KeyDown)
	}
	d.Advance(time.Second)
	return d
}
