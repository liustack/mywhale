package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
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
	for _, w := range []string{"中断了：应用关过一次，做到一半断了", "它不记得做到哪了，接着做会从头看起。"} {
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

// 「卡住了」在「需要你的」里就能回一句：写在卡片上那一格交出去，等于在它的对话里说了这句，
// 卡片收走，还在这一页。空着交不出去。对话里那张照旧用输入框，没有这一格。
func TestNeedYouAnswersAStuckGoal(t *testing.T) {
	d := open(t, setup{})
	id := d.world.Stuck(fake.Tokyo, "订酒店", "你的护照号", false, false)
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	all := d.world.Services().Pending.Items()
	at := slices.IndexFunc(all, func(it pending.Item) bool { return it.ID == id })
	if at < 0 {
		t.Fatal("「需要你的」里没有「卡住了：订酒店」")
	}
	for range at {
		d.press(0, ui.KeyDown)
	}
	d.Advance(time.Second)
	field, ok := d.AccessByRole(ui.RoleTextField, "回一句或把文件拖进来，它就接着做")
	if !ok {
		t.Fatalf("卡片上没有回一句的那一格：%q", d.Texts())
	}
	d.ClickAt(center(field.Bounds))
	d.Key(0, ui.KeyEnter)
	d.Advance(time.Second)
	if r := d.verdict(fake.Tokyo, id); !r.Open() {
		t.Fatalf("空着交出去了：%+v", r)
	}
	d.Type("护照号是 E12345678")
	d.Key(0, ui.KeyEnter)
	d.Advance(time.Second)
	said := false
	for _, e := range d.world.Services().Conversations.Entries(fake.Tokyo, 0, 200) {
		said = said || e.Kind == chat.User && e.Text == "护照号是 E12345678"
	}
	if !said {
		t.Error("那句话没进东京之行的对话")
	}
	if r := d.verdict(fake.Tokyo, id); r.Open() {
		t.Errorf("回了一句，卡片还开着：%+v", r)
	}
	if !d.onInbox() {
		t.Error("回了一句，离开了「需要你的」")
	}

	d = calm(t, setup{}, fake.Tokyo)
	d.world.Stuck(fake.Tokyo, "订酒店", "你的护照号", false, false)
	d.Advance(time.Second)
	if _, ok := d.AccessByRole(ui.RoleTextField, "回一句或把文件拖进来，它就接着做"); ok {
		t.Error("对话里那张也多了一格，该用输入框")
	}
	// 对话里那张说「把文件拖进来」：拖到卡片上，文件落在底下的输入框上，等你发。
	path := filepath.Join(t.TempDir(), "护照.jpg")
	os.WriteFile(path, []byte("x"), 0o600)
	card, ok := d.AccessByRole(ui.RoleGroup, "卡住了：订酒店")
	if !ok {
		t.Fatalf("对话里没有那张卡片")
	}
	d.DropFiles(center(card.Bounds), path)
	d.Advance(time.Second)
	card, _ = d.AccessByRole(ui.RoleGroup, "卡住了：订酒店")
	if r, ok := d.Find("护照.jpg"); !ok || r.Y < card.Bounds.Y+card.Bounds.H {
		t.Errorf("拖到卡片上的文件应当在底下的输入框上，现在在 %v（%v），卡片在 %v", r, ok, card.Bounds)
	}
}

// 「卡住了」要你给一份文件，在「需要你的」里就拖得进那张卡片：拖着经过时亮起来，放开先排在卡片上，
// 能去掉，不自己发出去。交出去时连同那一句进它的对话，卡片收走，还在这一页。只拖文件不写字也交得出去。
func TestNeedYouTakesAFileForAStuckGoal(t *testing.T) {
	d := open(t, setup{})
	id := d.world.Stuck(fake.Tokyo, "订酒店", "护照首页的照片", false, false)
	dir := t.TempDir()
	passport, other := filepath.Join(dir, "护照.jpg"), filepath.Join(dir, "签证.pdf")
	os.WriteFile(passport, []byte("x"), 0o600)
	os.WriteFile(other, []byte("x"), 0o600)
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	all := d.world.Services().Pending.Items()
	at := slices.IndexFunc(all, func(it pending.Item) bool { return it.ID == id })
	for range at {
		d.press(0, ui.KeyDown)
	}
	d.Advance(time.Second)
	field, ok := d.AccessByRole(ui.RoleTextField, "回一句或把文件拖进来，它就接着做")
	if !ok {
		t.Fatalf("卡片上没有回一句的那一格：%q", d.Texts())
	}
	on := center(field.Bounds)
	if !d.DragFiles(on) {
		t.Fatal("卡片不接拖进来的文件")
	}
	d.Advance(300 * time.Millisecond)
	if !d.HasText("放开就给东京之行") {
		t.Errorf("拖着经过时没说会怎样：%q", d.Texts())
	}
	d.DropFiles(on, passport, other)
	d.Advance(time.Second)
	if !d.HasText("护照.jpg") || !d.HasText("签证.pdf") {
		t.Fatalf("放开以后卡片上没有那两个文件：%q", d.Texts())
	}
	if r := d.verdict(fake.Tokyo, id); !r.Open() {
		t.Fatalf("拖进来就交出去了：%+v", r)
	}
	d.tap(t, "移除 签证.pdf")
	if d.HasText("签证.pdf") {
		t.Error("去不掉")
	}
	d.tap(t, "发送")
	var sent *chat.Entry
	for _, e := range d.world.Services().Conversations.Entries(fake.Tokyo, 0, 200) {
		if e.Kind == chat.User && len(e.Attachments) > 0 {
			sent = &e
		}
	}
	if sent == nil || len(sent.Attachments) != 1 || sent.Attachments[0].Path != passport {
		t.Fatalf("交给东京之行的是 %+v", sent)
	}
	if r := d.verdict(fake.Tokyo, id); r.Open() {
		t.Errorf("交了文件，卡片还开着：%+v", r)
	}
	if !d.onInbox() {
		t.Error("交了文件，离开了「需要你的」")
	}
}
