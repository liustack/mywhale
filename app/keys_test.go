package app_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// title 是工具栏上的标题念出来的话，说明你正看着谁。
func (d *desk) title(t *testing.T) string {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Bounds.Y < theme.BarHeight && (a.Role == ui.RoleHeading && a.Name == "需要你的" || a.Bounds.H == theme.Capsule && a.Bounds.W > theme.Capsule && (a.Role == ui.RoleButton || a.Role == ui.RoleHeading)) {
			return a.Name
		}
	}
	t.Fatal("工具栏上没有标题")
	return ""
}

// request 是 1.4 发版最近那张审批现在的样子。
func (d *desk) request(t *testing.T) approvals.Request {
	t.Helper()
	es := d.world.Services().Conversations.Entries(fake.Release, 0, 100)
	for i := len(es) - 1; i >= 0; i-- {
		if es[i].Kind == chat.Approval {
			return *es[i].Request
		}
	}
	t.Fatal("1.4 发版那里没有审批")
	return approvals.Request{}
}

func (d *desk) press(m ui.Modifiers, k ui.Key) {
	d.Key(m, k)
	d.Advance(600 * time.Millisecond)
}

func TestNumberKeysSwitchWhales(t *testing.T) {
	d := open(t, setup{})
	all := d.world.Services().Whales.Whales()
	keys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7}
	for i, k := range all {
		d.press(ui.Cmd, keys[i])
		if got := d.title(t); !strings.HasPrefix(got, k.Name) {
			t.Errorf("第 %d 个快捷键到了 %q，期望 %s", i+1, got, k.Name)
		}
	}
	d.press(ui.Cmd, ui.Key9)
	if got := d.title(t); !strings.HasPrefix(got, all[6].Name) {
		t.Errorf("没有第九头鲸鱼，应当原地不动，到了 %q", got)
	}
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	if got := d.title(t); got != "需要你的" {
		t.Errorf("应当在「需要你的」，在 %q", got)
	}
}

func TestJumpFindsWhalesCommandsAndWords(t *testing.T) {
	d := open(t, setup{history: 40})
	d.press(ui.Cmd, ui.KeyK)
	d.Type("每月对账")
	d.press(0, ui.KeyEnter)
	if got := d.title(t); !strings.HasPrefix(got, "每月对账") {
		t.Fatalf("跳到了 %q", got)
	}
	d.press(ui.Cmd, ui.KeyK)
	d.Type("右栏")
	d.press(0, ui.KeyEnter)
	if d.HasText("催问邮件.md") {
		t.Error("跳转面板里收右栏没有生效")
	}
	d.press(ui.Cmd, ui.KeyK)
	d.Type("限流那条")
	d.press(0, ui.KeyEnter)
	if got := d.title(t); !strings.HasPrefix(got, "小鲸") {
		t.Fatalf("说过的话在小鲸那里，跳到了 %q", got)
	}
	if !d.HasText("限流那条你再催一下。") {
		t.Error("应当停在那一句上")
	}
	d.press(ui.Cmd, ui.KeyK)
	d.press(0, ui.KeyEscape)
	d.Type("还在原处")
	if got := d.world.Services().Conversations.Draft(fake.Main).Text; got != "还在原处" {
		t.Errorf("按 Esc 关掉以后焦点应当回到输入框，草稿是 %q", got)
	}
}

// 目标被你清空的鲸鱼，空对话里有三句能点的话，点了写进输入框，不替你发。有了目标就不再给。右栏一开始就有。
func TestNewbornOffersAFirstMove(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Newborn}})
	if !d.HasText("记忆与其他") {
		t.Error("还没说过话就没有右栏")
	}
	say := whales.Starters()[2]
	d.tap(t, say)
	if got := d.world.Services().Conversations.Draft(fake.Newborn).Text; got != say {
		t.Errorf("输入框里是 %q，应当是 %q", got, say)
	}
	if d.holds() != "跟 Podcast 说" {
		t.Errorf("焦点在 %q", d.holds())
	}
	if n := len(d.world.Services().Conversations.Entries(fake.Newborn, 0, 9)); n != 0 {
		t.Error("点一下就发出去了")
	}
	if err := d.world.Services().Whales.SetDuty(fake.Newborn, "每月一期播客"); err != nil {
		t.Fatal(err)
	}
	d.Advance(settle)
	if _, ok := d.AccessByRole(ui.RoleGroup, locales.HelloSuggestions()); ok || d.HasText(whales.Starters()[0]) {
		t.Error("接了事还在给示例")
	}
}

// 目标在右栏里点一下就能改，菜单里那一项连名字一起改。
func TestDutyCanBeChanged(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Builds}})
	now := func() whales.Whale { return d.win.Roster.Peek(fake.Builds) }
	d.tap(t, "目标：每晚跑一遍构建，坏了第二天早上告诉我")
	d.press(ui.Cmd, ui.KeyA)
	d.Type("每晚跑一遍构建和备份")
	d.press(0, ui.KeyEnter)
	if now().Duty != "每晚跑一遍构建和备份" || now().Name != "夜里的构建" || !d.HasText("每晚跑一遍构建和备份") {
		t.Errorf("改成了 %+v", now())
	}
	d.command(t, "rename")
	d.Advance(time.Second)
	if !d.HasText("编辑「夜里的构建」") || !slices.Contains(d.Texts(), "目标") {
		t.Errorf("标题不对：%q", d.Texts())
	}
	d.press(ui.Cmd, ui.KeyA)
	d.Type("值班员")
	d.press(0, ui.KeyEnter)
	if now().Duty != "每晚跑一遍构建和备份" || now().Name != "值班员" {
		t.Errorf("改成了 %+v", now())
	}
}

func TestStopKey(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyPeriod)
	if got := d.world.Pace(fake.Main); got != chat.Stopping {
		t.Fatalf("按了停下，它还是 %s", got)
	}
	if _, ok := d.AccessByRole(ui.RoleButton, "正在停"); !ok {
		t.Error("正在停的时候看不出来")
	}
	d.step(40)
	d.Advance(time.Second)
	if !d.HasText("已停") {
		t.Error("停了没有说")
	}
}

func TestFindInTheConversation(t *testing.T) {
	d := open(t, setup{history: 70})
	d.press(ui.Cmd, ui.KeyF)
	d.Type("书面答复")
	d.Advance(time.Second)
	at := func(n int, why string) {
		t.Helper()
		if want := locales.FindPlace(n, 10); !d.HasText(want) {
			t.Errorf("%s，应当是「%s」：%q", why, want, d.Texts())
		}
	}
	at(10, "一开始停在最近的一处")
	d.press(ui.Shift, ui.KeyEnter)
	at(9, "Shift 回车往旧的找")
	d.press(0, ui.KeyEnter)
	at(10, "回车往新的找")
	d.press(ui.Cmd|ui.Shift, ui.KeyG)
	at(9, "⇧⌘G 和 Shift 回车一样")
	d.press(ui.Cmd, ui.KeyG)
	at(10, "⌘G 和回车一样")
	d.press(ui.Cmd, ui.KeyG)
	at(1, "到头了从另一头接着找")
	d.press(0, ui.KeyEscape)
	if d.HasText("，共 10 处") {
		t.Error("Esc 应当收起查找")
	}
	if d.command(t, "find-next") {
		t.Error("没在找，「查找下一个」还点得动")
	}
	d.Type("接着写")
	if got := d.world.Services().Conversations.Draft(fake.Main).Text; got != "接着写" {
		t.Errorf("收起查找以后焦点应当回到输入框，草稿是 %q", got)
	}
}

func TestApprovalKeys(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
	d.press(ui.Cmd, ui.KeyEnter)
	if got := d.request(t).Verdict; got != approvals.Approved {
		t.Fatalf("Cmd 回车应当批准，现在是 %q", got)
	}

	d = open(t, setup{saved: app.Saved{Whale: fake.Release}})
	d.press(ui.Cmd, ui.KeyBackspace)
	if got := d.request(t).Verdict; got != approvals.Denied {
		t.Fatalf("Cmd 删除应当拒绝，现在是 %q", got)
	}
}

// Cmd+Delete 在文字框里是删到行首。谁在打字就归谁，不能顺手替你拒绝一件事。
func TestApprovalKeysStayOutOfYourTyping(t *testing.T) {
	for name, begin := range map[string]func(d *desk){
		"输入框": func(d *desk) {},
		"查找":  func(d *desk) { d.press(ui.Cmd, ui.KeyF) },
		"跳转":  func(d *desk) { d.press(ui.Cmd, ui.KeyK) },
		"新目标": func(d *desk) { d.press(ui.Cmd, ui.KeyN) },
		"编辑":  func(d *desk) { d.command(t, "rename"); d.Advance(time.Second) },
	} {
		d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
		begin(d)
		for _, k := range []ui.Key{ui.KeyBackspace, ui.KeyEnter} {
			d.Type("写了一半")
			d.Key(ui.Cmd, k)
			if got := d.request(t).Verdict; got != approvals.Pending {
				t.Errorf("在%s里打字时按快捷键，审批变成了 %q", name, got)
			}
		}
	}
}

// 会删东西的，Cmd 回车批不动，菜单里也是灰的，连着按也一样。拒绝照旧。
func TestApprovalKeyNeverDeletes(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
	verdict := func() approvals.Verdict {
		t.Helper()
		for _, e := range d.world.Services().Conversations.Entries(fake.Release, 0, 100) {
			if e.Kind == chat.Approval && e.Request.Loses {
				return e.Request.Verdict
			}
		}
		t.Fatal("1.4 发版那里没有会删东西的审批")
		return ""
	}
	d.press(ui.Cmd, ui.KeyBackspace) // 底下那件先拒掉，轮到会删东西的
	d.Advance(time.Second)
	for range 3 {
		d.press(ui.Cmd, ui.KeyEnter)
	}
	if got := verdict(); got != approvals.Pending {
		t.Fatalf("应当还等着，现在是 %q", got)
	}
	if d.command(t, "approve") {
		t.Error("菜单里的「批准」应当是灰的")
	}
	d.press(ui.Cmd, ui.KeyBackspace)
	if got := verdict(); got != approvals.Denied {
		t.Errorf("Cmd 删除应当拒绝，现在是 %q", got)
	}
}

// 右端永远是让它往下走的那颗，但它不认回车：没有默认按钮，手快的人不会误批。
func TestApprovalHasNoDefault(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
	no, ok := d.AccessNamed("拒绝")
	yes, ok2 := d.AccessNamed("批准")
	if !ok || !ok2 {
		t.Fatalf("卡片上应当有批准和拒绝：%q", d.Texts())
	}
	if no.Bounds.X >= yes.Bounds.X {
		t.Error("批准应当在右端")
	}
	d.press(0, ui.KeyEnter)
	if got := d.request(t).Verdict; got != approvals.Pending {
		t.Errorf("回车定了一张审批：%q", got)
	}
}

// 「需要你的」整页能用键盘办完：上下换，批准拒绝落在带焦点圈的那件上，办完到下一件。
func TestInboxByKeyboard(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	sv := d.world.Services()
	first := sv.Pending.Items()[0]
	if first.Request == nil || first.In == 0 {
		t.Fatal("等得最久的应当是支线里的一件审批")
	}
	d.press(0, ui.Key1) // 当前那件不是提问，数字键不起作用
	waits := func() bool {
		k, _ := sv.Tasks.Task(first.In)
		return slices.ContainsFunc(k.Requests, func(r approvals.Request) bool { return r.ID == first.ID })
	}
	d.press(ui.Cmd, ui.KeyEnter)
	if !waits() {
		t.Fatal("它会删东西，Cmd 回车不能批准它")
	}
	for range 40 { // 键盘照样办得了：走到那颗「批准」上再按空格
		if d.Focused("批准") {
			break
		}
		d.press(0, ui.KeyTab)
	}
	d.press(0, ui.KeySpace)
	if waits() {
		t.Error("焦点在「批准」上，空格应当批准它，那条支线还在等")
	}
	for _, it := range sv.Pending.Items() { // 停在半路的支线没有快捷键，替它定了
		if it.Task == nil {
			continue
		}
		if len(it.Task.Left) > 0 {
			d.world.Work(it.Task.ID, func(k *tasks.Task) { k.Left, k.Stopping, k.Phase = nil, false, tasks.Stopped })
		} else if err := sv.Tasks.Stop(it.Task.ID); err != nil {
			t.Fatal(err)
		}
	}
	d.Advance(time.Second)
	for range len(sv.Pending.Items()) {
		d.press(0, ui.Key1)
		d.press(ui.Cmd, ui.KeyBackspace)
	}
	d.win.Settle()
	d.Advance(time.Second)
	if left := sv.Pending.Items(); len(left) != 0 {
		t.Errorf("还剩 %d 件没办完：%+v", len(left), left)
	}
	d.press(0, ui.KeyEnter) // 剩下的是被卡住的每月对账，回车去它那里
	if got := d.title(t); !strings.HasPrefix(got, "每月对账") {
		t.Errorf("回车应当去被卡住的那头，在 %q", got)
	}
}

// 当前那件的一圈只在键盘走到时画，用鼠标的人看不到。读屏一直念得出哪张是当前的。
func TestInboxRingIsForTheKeyboard(t *testing.T) {
	d := open(t, setup{still: true, h: 1400, w: theme.WindowWidth})
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	d.Advance(settle)
	now := func() ui.AccessInfo {
		for _, a := range d.AccessAll() {
			if a.Selected && a.Bounds.X > theme.SidebarWidth && a.Bounds.W > 300 {
				return a
			}
		}
		t.Fatal("没有当前那一张")
		return ui.AccessInfo{}
	}
	first := now().Bounds
	plain := d.around(first, 2)
	d.press(0, ui.KeyDown)
	d.press(0, ui.KeyUp)
	d.Advance(settle)
	if now().Bounds != first {
		t.Fatalf("下去又上来，当前那张在 %v，原来在 %v", now().Bounds, first)
	}
	if bytes.Equal(d.around(first, 2), plain) {
		t.Error("鼠标来的时候就画着一圈，或者键盘走到了也没画")
	}
	d.ClickAt(ui.Point{X: first.X + first.W/2, Y: first.Y + 8})
	d.Advance(settle)
	if !bytes.Equal(d.around(first, 2), plain) {
		t.Error("鼠标点过以后那一圈还在")
	}
}

// 翻到上面看旧话时，快捷键不能替你定一件看不见的事。先带你过去，再按一次才算。
func TestApprovalKeyNeverDecidesWhatYouCannotSee(t *testing.T) {
	d := open(t, setup{history: 100})
	last := func() approvals.Request {
		es := d.world.Services().Conversations.Entries(fake.Main, 0, 40)
		for i := len(es) - 1; i >= 0; i-- {
			if es[i].Kind == chat.Approval {
				return *es[i].Request
			}
		}
		return approvals.Request{}
	}
	d.Scroll(ui.Point{X: 620, Y: 400}, 0, -4000)
	d.Advance(time.Second)
	d.press(ui.Cmd, ui.KeyEnter)
	if got := last().Verdict; got != approvals.Pending {
		t.Fatalf("没看见就定了：%q", got)
	}
	d.press(ui.Cmd, ui.KeyEnter)
	if got := last().Verdict; got != approvals.Approved {
		t.Errorf("已经看见了，再按一次应当批准，现在是 %q", got)
	}
}

func TestPanelsFoldAndComeBack(t *testing.T) {
	d := open(t, setup{})
	for _, c := range []struct {
		key  ui.Key
		text string
	}{{ui.KeyS, "Podcast"}, {ui.KeyI, "催问邮件.md"}} { // 底下汇总的卡片上有别的几头，Podcast 没有事
		if !d.HasText(c.text) {
			t.Fatalf("一开始应当看得到%s", c.text)
		}
		d.press(ui.Cmd|ui.Alt, c.key)
		if d.HasText(c.text) {
			t.Errorf("收起以后还看得到%s", c.text)
		}
		d.press(ui.Cmd|ui.Alt, c.key)
		if !d.HasText(c.text) {
			t.Errorf("展开以后看不到%s", c.text)
		}
	}
}

// 开到一半反悔，要从当下的位置折回去，不能跳。
func TestInspectorTurnsBackMidway(t *testing.T) {
	d := open(t, setup{})
	edge := func() float32 {
		r, ok := d.Find("自动化")
		if !ok {
			t.Fatal("找不到右栏")
		}
		return r.X
	}
	rest := edge()
	d.Key(ui.Cmd|ui.Alt, ui.KeyI)
	for range 6 {
		d.Frame()
	}
	away := edge()
	if away <= rest+20 {
		t.Fatalf("收了 6 帧才动了 %v", away-rest)
	}
	d.Key(ui.Cmd|ui.Alt, ui.KeyI)
	last, most := away, float32(0)
	for range 60 {
		d.Frame()
		x := edge()
		most = max(most, max(x-last, last-x))
		last = x
	}
	if most > 60 {
		t.Errorf("反悔时一帧跳了 %v", most)
	}
	if last != rest {
		t.Errorf("回来以后停在 %v，原来在 %v", last, rest)
	}
}

// 哪一栏都不盖在对话上，Esc 和点对话也就没有什么可收的：开着的两栏原样留着。
func TestEscapeAndClicksLeaveTheColumnsAlone(t *testing.T) {
	for _, w := range []float32{theme.WindowMinWidth, 900, theme.WindowWidth} {
		d := open(t, setup{w: w, h: 700})
		left, right := d.shown()
		d.press(0, ui.KeyEscape)
		d.poke(ui.Point{X: w / 2, Y: 350})
		d.Advance(settle)
		d.columns(t, "宽 "+number(w)+"，按 Esc、点对话以后", left, right)
		d.Close()
	}
}

func TestSwitchingKeepsDraftAndPlace(t *testing.T) {
	d := open(t, setup{history: 200})
	d.Type("写了一半的话")
	mid := ui.Point{X: 620, Y: 400}
	d.Scroll(mid, 0, -2400)
	d.Advance(time.Second)
	was := d.rows()
	d.press(ui.Cmd, ui.Key3)
	if d.HasText("写了一半的话") {
		t.Error("草稿跟到了别的鲸鱼那里")
	}
	d.press(ui.Cmd, ui.Key1)
	if !d.HasText("写了一半的话") {
		t.Error("回来以后草稿不见了")
	}
	if now := d.rows(); now != was {
		t.Errorf("回来以后不在原处：%q 变成 %q", was, now)
	}

	// 关掉再开，也还在。
	path := filepath.Join(t.TempDir(), "窗口", "window.json")
	d.press(ui.Cmd|ui.Alt, ui.KeyI)
	was = d.rows()
	if err := d.win.Now().Save(path); err != nil {
		t.Fatal(err)
	}
	saved, err := app.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	again := open(t, setup{world: d.world, saved: saved})
	if !again.HasText("写了一半的话") {
		t.Error("重开以后草稿不见了")
	}
	if again.HasText("催问邮件.md") {
		t.Error("重开以后右栏应当还收着")
	}
	if now := again.rows(); now != was {
		t.Errorf("重开以后不在原处：%q 变成 %q", was, now)
	}
}

// rows 是这会儿看得见的第一行和它的位置。
func (d *desk) rows() string {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleListItem && a.Bounds.X > theme.SidebarWidth+20 && a.Bounds.Y > theme.BarHeight {
			return fmt.Sprintf("%s@%.0f", a.Name, a.Bounds.Y)
		}
	}
	return ""
}

func TestFirstRunAndBrokenFile(t *testing.T) {
	dir := t.TempDir()
	v, err := app.Load(filepath.Join(dir, "没有.json"))
	if err != nil || v.Summon == "" {
		t.Errorf("第一次打开应当给一份全新的，得到 %+v %v", v, err)
	}
	bad := filepath.Join(dir, "坏.json")
	os.WriteFile(bad, []byte("{"), 0o600)
	if _, err := app.Load(bad); err == nil {
		t.Error("文件坏了应当说出来")
	}
}

func TestDroppedFilesGoToTheWhaleInFront(t *testing.T) {
	d := open(t, setup{})
	path := filepath.Join(t.TempDir(), "报价.xlsx")
	os.WriteFile(path, []byte("x"), 0o600)
	mid := ui.Point{X: 620, Y: 400}
	if !d.DragFiles(mid) {
		t.Fatal("文件拖进来不接")
	}
	d.Advance(300 * time.Millisecond)
	if !d.HasText("放开就给小鲸") {
		t.Error("拖着文件时应当说放开会怎样")
	}
	d.DropFiles(mid, path)
	d.Advance(300 * time.Millisecond)
	if !d.HasText("报价.xlsx") || d.HasText("放开就给小鲸") {
		t.Errorf("放开以后文件应当在输入框上：%q", d.Texts())
	}
	own := t.TempDir()
	d.world.Keep(own)
	d.DropFiles(mid, own)
	d.Advance(300 * time.Millisecond)
	if !d.HasText("有 1 个加不进来") {
		t.Error("应用自己的文件夹加不进来，应当说一声")
	}
}

// 拖到一个目标上的文件夹只挂给这个目标。撤销只从它这里拿走，别的目标上挂着的同一个文件夹还在。
func TestADroppedFolderHangsOnThisGoalOnly(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
	dir := t.TempDir()
	cab := d.world.Services().Folders
	if err := cab.Add(fake.Tokyo, dir); err != nil {
		t.Fatal(err)
	}
	d.DropFiles(ui.Point{X: 620, Y: 400}, dir)
	d.Advance(300 * time.Millisecond)
	on := func() (whales []int64) {
		for _, f := range cab.Folders() {
			if f.Path == dir {
				whales = f.Whales
			}
		}
		return whales
	}
	if got := on(); !slices.Equal(got, []int64{fake.Tokyo, fake.Release}) {
		t.Fatalf("拖进来以后挂在 %v 上", got)
	}
	d.tap(t, "撤销")
	d.Advance(time.Second)
	if got := on(); !slices.Equal(got, []int64{fake.Tokyo}) {
		t.Errorf("撤销以后挂在 %v 上，东京之行的应当还在", got)
	}
}

// 出毛病时先说是什么，再给一个能按的下一步。
func TestEveryProblemHasAWayOut(t *testing.T) {
	for p, want := range map[health.Problem]string{
		health.Missing: "去下载", health.SignedOut: "去登录", health.OutOfCredit: "充值", health.ModelError: "再试", health.NoMemory: "再试", health.NoKit: "再试",
		health.NotFound: "再试", health.Unfamiliar: "再试", health.Broken: "再试", health.RateLimited: "再试", health.ServerError: "再试", health.WhaleBroken: "再试",
		health.Uploaded: "重开", health.ModelGone: "换模型", health.NoSearch: "知道了", health.NoNotices: "打开系统设置…",
	} {
		at := fake.Main
		if p.Alone() { // 只关一头鲸鱼的，在它那里说
			at = fake.Accounts
		}
		d := open(t, setup{saved: app.Saved{Whale: at}})
		d.world.SetProblem(p)
		d.Advance(time.Second)
		found := false
		for _, a := range d.AccessAll() {
			found = found || (a.Role == ui.RoleButton || a.Role == ui.RoleMenuButton || a.Role == ui.RolePopUpButton) && strings.Contains(a.Name, want) // 换模型是一张菜单
		}
		if !found {
			t.Errorf("%s 时没有写着%s的按钮：%q", p, want, d.Texts())
		}
	}
}

// 一头鲸鱼自己的问题不打扰别的对话，也不出现在「需要你的」。
func TestOneWhalesProblemStaysWithIt(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Accounts}})
	d.world.SetProblem(health.WhaleBroken)
	d.Advance(time.Second)
	const said = "它的工具没接上，别的鲸鱼不受影响。"
	if !d.HasText(said) {
		t.Fatalf("被卡住的那头应当说出来：%q", d.Texts())
	}
	d.click(t, "需要你的")
	if d.HasText(said) {
		t.Error("「需要你的」底下不该说")
	}
	d.click(t, "小鲸")
	if d.HasText(said) {
		t.Error("别的鲸鱼那里不该说")
	}
}

// 这个账号没有联网搜索，说一次就够，重开也不再说。
func TestNoSearchIsSaidOnce(t *testing.T) {
	d := open(t, setup{})
	d.world.SetProblem(health.NoSearch)
	d.Advance(time.Second)
	d.click(t, "知道了")
	if d.HasText("知道了") || !d.win.Now().NoSearch {
		t.Error("知道了以后应当收走，并且记住")
	}
	d = open(t, setup{saved: d.win.Now()})
	d.world.SetProblem(health.NoSearch)
	d.Advance(time.Second)
	if d.HasText("知道了") {
		t.Error("说过一次就不再说")
	}
}

func TestEverythingPressableHasAName(t *testing.T) {
	for _, id := range []int64{fake.Main, fake.Release, fake.Tokyo, fake.Accounts, fake.Newborn} {
		d := open(t, setup{history: 20, saved: app.Saved{Whale: id}})
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == "" {
				t.Errorf("鲸鱼 %d 的画面里有个没名字的按钮，在 %+v", id, a.Bounds)
			}
		}
	}
}

func TestMenuListsEveryCommandOnce(t *testing.T) {
	d := open(t, setup{})
	ids, keys := map[string]bool{}, map[string]string{}
	for _, g := range d.win.Commands() {
		for _, k := range g.Commands {
			if k.ID == "" {
				continue
			}
			if ids[k.ID] {
				t.Errorf("命令 %s 出现了两次", k.ID)
			}
			ids[k.ID] = true
			if k.Key.IsZero() {
				continue
			}
			if was := keys[k.Key.Accelerator()]; was != "" {
				t.Errorf("%s 和 %s 抢同一个快捷键 %s", was, k.ID, k.Key)
			}
			keys[k.Key.Accelerator()] = k.ID
		}
	}
}

func TestDeletingAWhaleAsksAndHasNoDefault(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Practice}})
	ask := func() {
		t.Helper()
		if err := d.RightClick("它说做完了，文件没核对上"); err != nil {
			t.Fatal(err)
		}
		if err := d.ChooseMenuItem("删除…"); err != nil {
			t.Fatal(err)
		}
		d.Advance(time.Second)
	}
	ask()
	d.press(0, ui.KeyEnter)
	if n := len(d.world.Services().Whales.Whales()); n != 7 {
		t.Fatalf("回车就删掉了，还剩 %d 头", n)
	}
	d.press(0, ui.KeyEscape)
	if d.HasText("取消") {
		t.Fatal("Esc 应当是取消")
	}
	ask()
	if err := d.Click("删除"); err != nil {
		t.Fatal(err)
	}
	d.until(t, "从列表里走掉", func() bool { return !d.HasText("练口语") })
	if got := d.title(t); !strings.HasPrefix(got, "小鲸") {
		t.Errorf("正看着的那头删掉以后应当回到主鲸鱼，在 %q", got)
	}
}

func TestDecidedCardFoldsInsteadOfJumping(t *testing.T) {
	d := open(t, setup{history: 40})
	d.world.Stream()
	below := func() float32 {
		r, ok := d.Find("已批准")
		if !ok {
			t.Fatal("批准以后应当写着已批准")
		}
		return r.Y
	}
	d.Key(ui.Cmd, ui.KeyEnter)
	d.Frame()
	last, most := below(), float32(0)
	from := last
	for range 60 {
		d.Frame()
		y := below()
		most = max(most, max(y-last, last-y))
		last = y
	}
	if most > 60 {
		t.Errorf("一帧跳了 %v", most)
	}
	if last == from {
		t.Error("卡片收成一行，画面应当跟着收")
	}
}

func TestTextSizeKeysChangeTheWordsAndStay(t *testing.T) {
	d := open(t, setup{history: 40})
	tall := func(what string) float32 {
		t.Helper()
		r, ok := d.Find(what)
		if !ok {
			t.Fatalf("找不到 %s", what)
		}
		return r.H
	}
	const said = "是，要改两个文件，再把链接查一遍。改动在下面，你看过我再动。"
	theirs, card, row := tall(said), tall("make docs-check"), tall("等你批准：删掉 旧版公告.md，改 2 个文件")
	d.Key(ui.Cmd, ui.KeyEqual)
	d.Key(ui.Cmd|ui.Shift, ui.KeyEqual)
	d.Advance(settle)
	for what, was := range map[string]float32{said: theirs, "make docs-check": card, "等你批准：删掉 旧版公告.md，改 2 个文件": row} {
		if now := tall(what); now < was*1.2 {
			t.Errorf("放大两档以后「%s」高 %v，原来 %v", what, now, was)
		}
	}
	saved := d.win.Now()
	again := open(t, setup{history: 40, saved: saved})
	if r, ok := again.Find(said); !ok || r.H < theirs*1.2 {
		t.Errorf("重开以后字又小了：%v，原来放大到 %v", r.H, tall(said))
	}
	d.Key(ui.Cmd, ui.Key0)
	d.Advance(settle)
	if now := tall(said); now != theirs {
		t.Errorf("回到标准大小应当是 %v，得到 %v", theirs, now)
	}
	d.Key(ui.Cmd, ui.KeyMinus)
	d.Advance(settle)
	if now := tall(said); now >= theirs {
		t.Errorf("缩小以后是 %v，原来 %v", now, theirs)
	}
	for range 9 {
		d.Key(ui.Cmd, ui.KeyMinus)
	}
	d.Advance(settle)
	if tall(said) < theirs*0.8 {
		t.Error("最小的那档还得看得清")
	}
}

func TestTextSizeIsAlsoInSettings(t *testing.T) {
	d := open(t, setup{history: 40})
	sheet := prefs(t, prefsSetup{text: d.win.Text})
	sheet.choose(t, "文字大小，标准", "大")
	if got := d.win.Text.Peek(); got != 15 {
		t.Errorf("选了大，正文应当是 15，得到 %v", got)
	}
	d.Key(ui.Cmd, ui.Key0)
	sheet.Advance(settle)
	if got := d.win.Text.Peek(); got != theme.SizeBody {
		t.Errorf("Cmd+0 应当回到标准，得到 %v", got)
	}
}

// 分段照系统的样子：高 24，几段一样宽，方向键能换。
func TestSegmentsAreEven(t *testing.T) {
	sheet := connectorsIn(t, prefsSetup{})
	sheet.do(t, "新建连接器…")
	var wide []float32
	for _, a := range sheet.AccessAll() {
		if a.Role == ui.RoleRadio {
			wide = append(wide, a.Bounds.W)
			if a.Bounds.H != theme.HeightRegular || a.Checked != (a.Name == "一个网址") {
				t.Errorf("「%s」高 %v，选中 %v", a.Name, a.Bounds.H, a.Checked)
			}
		}
	}
	if len(wide) != 2 || slices.Max(wide)-slices.Min(wide) > 0.01 {
		t.Errorf("几段的宽是 %v", wide)
	}
	sheet.do(t, "一个网址")
	sheet.Key(0, ui.KeyRight)
	sheet.Advance(settle)
	if a, ok := sheet.AccessByRole(ui.RoleRadio, "这台电脑上的程序"); !ok || !a.Checked {
		t.Errorf("按了右键，没换到下一段：%+v", a)
	}
}

func TestTextSizeKeepsYourPlace(t *testing.T) {
	d := open(t, setup{history: 200})
	d.Scroll(ui.Point{X: 620, Y: 400}, 0, -2500)
	d.Advance(settle)
	was := d.win.Now().Places[fake.Main].Entry
	for range 3 {
		d.Key(ui.Cmd, ui.KeyEqual)
	}
	d.Advance(settle)
	if now := d.win.Now().Places[fake.Main].Entry; now != was {
		t.Errorf("放大以后，画面顶上从第 %d 条变成第 %d 条", was, now)
	}
}

// 栏边上的线能拖，双击回到原来的宽，窗口再开还是你拖成的样子。对话始终留得下。
// 右栏从窗口右上角那颗按钮开关：点它、聚焦以后按空格和回车都行，念得出它此刻会做什么。
// 没有右栏的地方没有这颗按钮。
func TestInspectorButtonOpensTheInspector(t *testing.T) {
	d := open(t, setup{})
	shown := func() bool { return d.HasText("催问邮件.md") }
	click := func() {
		t.Helper()
		d.poke(center(d.inspectorButton(t).Bounds))
		d.Advance(time.Second)
	}
	if got := d.inspectorButton(t); got.Name != "隐藏右栏" || got.Bounds.X+got.Bounds.W != theme.WindowWidth-theme.SM {
		t.Errorf("右栏开着时那颗按钮念成 %q，在 %v，应当贴着窗口右边", got.Name, got.Bounds)
	}
	click()
	if got := d.inspectorButton(t).Name; shown() || got != "显示右栏" {
		t.Errorf("点一下应当收起右栏，按钮念成 %q", got)
	}
	if !d.inspectorButton(t).Focused {
		t.Fatal("点完焦点不在按钮上")
	}
	for _, k := range []ui.Key{ui.KeySpace, ui.KeyEnter} {
		was := shown()
		d.press(0, k)
		if shown() == was {
			t.Errorf("聚焦在按钮上按 %v 没有开关右栏", k)
		}
	}
	for _, a := range d.AccessAll() {
		if a.Name == "右栏" || a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "在对话里找") {
			t.Errorf("还有别的按钮：%v %q", a.Role, a.Name)
		}
	}
	for _, k := range []struct {
		where string
		mods  ui.Modifiers
		key   ui.Key
	}{{"需要你的", ui.Cmd | ui.Shift, ui.KeyI}} {
		d.press(k.mods, k.key)
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasSuffix(a.Name, "右栏") {
				t.Errorf("%s还有 %q", k.where, a.Name)
			}
		}
	}

	d = open(t, setup{w: theme.WindowMinWidth, h: 700})
	click()
	if !shown() {
		t.Fatal("窄窗口里点那颗按钮，右栏应当开出来")
	}
	click()
	if shown() {
		t.Error("再点应当收起，不是收起又点开")
	}
	click()
	d.poke(ui.Point{X: 60, Y: 350})
	d.Advance(time.Second)
	if !shown() {
		t.Error("点对话不该收起右栏，它没盖着什么")
	}
}

// 点按钮开关右栏，按钮一个像素都不动：开合之前、动到一半、动到一半反悔、动完，各种窗口宽度都一样。
// 点完鼠标还在它上面，焦点也还在它身上。
func TestInspectorButtonHoldsStill(t *testing.T) {
	for w := theme.WindowMinWidth; w <= 1720; w += 20 {
		d := open(t, setup{w: w, h: 700})
		here := func() ui.AccessInfo {
			t.Helper()
			return d.inspectorButton(t)
		}
		was := here().Bounds
		at := center(was)
		d.MoveTo(at)
		stay := func(when string) {
			t.Helper()
			for i := range 40 {
				d.Frame()
				got := here()
				if !near(center(got.UnclippedBounds), at) || abs(got.Bounds.W-got.UnclippedBounds.W) > 0.01 {
					t.Fatalf("宽 %v，%s第 %d 帧按钮到了 %v，露出来的是 %v，原来在 %v", w, when, i, got.UnclippedBounds, got.Bounds, was)
				}
			}
		}
		click := func() { d.PressButton(at, 0, 1); d.ReleaseButton(at, 0) }
		name := here().Name
		click()
		stay("点一下以后")
		if here().Name == name {
			t.Errorf("宽 %v，点了按钮右栏没动", w)
		}
		if !here().Focused {
			t.Errorf("宽 %v，点完焦点不在按钮上", w)
		}
		click()
		for range 5 {
			d.Frame()
		}
		click()
		stay("动到一半又点一下以后")
		if here().Bounds != was {
			t.Errorf("宽 %v，停下以后按钮在 %v，原来在 %v", w, here().Bounds, was)
		}
		d.Close()
	}
}

// 胶囊停在对话此刻的中线上，就是两边栏之间那一段的正中。旁边的东西都不压着它。
func TestCapsuleSitsInTheMiddle(t *testing.T) {
	for _, c := range []struct {
		name        string
		width, text float32
		left, right bool // 收起来的栏
	}{
		{name: "平常", width: theme.WindowWidth, text: theme.SizeBody},
		{name: "右栏收着", width: theme.WindowWidth, text: theme.SizeBody, right: true},
		{name: "左栏收着", width: theme.WindowWidth, text: theme.SizeBody, left: true},
		{name: "很宽", width: 1700, text: theme.SizeBody},
		{name: "两边都收着", width: theme.WindowWidth, text: theme.SizeBody, left: true, right: true},
		{name: "窄到右栏刚放得下", width: theme.SidebarWidth + theme.InspectorWidth + theme.TalkLeast, text: theme.SizeBody},
		{name: "最窄", width: theme.WindowMinWidth, text: theme.SizeBody},
		{name: "最大的字", width: theme.WindowWidth, text: 20},
		{name: "最窄加最大的字", width: theme.WindowMinWidth, text: 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := open(t, setup{w: c.width, h: theme.WindowHeight, saved: app.Saved{TextSize: c.text, HideSidebar: c.left, HideInspector: c.right}})
			lo, hi := float32(0), c.width
			for _, a := range d.AccessAll() {
				switch {
				case a.Role == ui.RoleSplitter && a.Name == "左栏的宽":
					lo = a.Bounds.X + a.Bounds.W/2
				case a.Role == ui.RoleSplitter && a.Name == "右栏的宽":
					hi = a.Bounds.X + a.Bounds.W/2
				}
			}
			var capsule ui.Rect
			look := func() {
				var rest []ui.AccessInfo
				for _, a := range d.AccessAll() {
					if a.Bounds.Y <= 0 || a.Bounds.Y >= theme.BarHeight || a.Bounds.X < lo || a.Bounds.H > theme.BarHeight || under(a) {
						continue
					}
					if a.Role == ui.RoleHeading && a.Bounds.H == theme.Capsule && a.Bounds.W > theme.Capsule {
						capsule = a.Bounds
					} else if a.Role == ui.RoleButton || a.Role == ui.RoleToolbar {
						rest = append(rest, a)
					}
				}
				for _, a := range rest {
					own := a.Bounds.X >= capsule.X && a.Bounds.X+a.Bounds.W <= capsule.X+capsule.W // 胶囊自己那颗去看等你的事
					if !own && a.Bounds.X < capsule.X+capsule.W && a.Bounds.X+a.Bounds.W > capsule.X {
						t.Errorf("「%s」%v 压着胶囊 %v", a.Name, a.Bounds, capsule)
					}
				}
			}
			look()
			if at, want := capsule.X+capsule.W/2, (lo+hi)/2; abs(at-want) > 1 {
				t.Errorf("胶囊的中线在 %v，应当在 %v", at, want)
			}
			d.press(ui.Cmd, ui.KeyF)
			look()
			if capsule.W < theme.Capsule {
				t.Errorf("查找时胶囊只剩 %v 宽", capsule.W)
			}
		})
	}
}

func TestColumnsDragAndStay(t *testing.T) {
	d := open(t, setup{history: 40})
	seam := func(name string) ui.AccessInfo {
		t.Helper()
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleSplitter && a.Name == name {
				return a
			}
		}
		t.Fatalf("找不到%s", name)
		return ui.AccessInfo{}
	}
	mid := func(name string) ui.Point {
		b := seam(name).Bounds
		return ui.Point{X: b.X + b.W/2, Y: 300}
	}
	drag := func(name string, by float32) float32 {
		at := mid(name)
		d.Drag(at, ui.Point{X: at.X + by, Y: at.Y})
		d.Advance(time.Second)
		return mid(name).X
	}
	if x := mid("左栏的宽").X; x != theme.SidebarWidth {
		t.Fatalf("左栏的边在 %v，期望 %v", x, theme.SidebarWidth)
	}
	if x := drag("左栏的宽", 60); x != theme.SidebarWidth+60 {
		t.Errorf("往右拖 60，左栏的边在 %v", x)
	}
	if x := drag("左栏的宽", -500); x != theme.SidebarLeast {
		t.Errorf("拖到底，左栏的边在 %v，期望停在 %v", x, theme.SidebarLeast)
	}
	if x := drag("右栏的宽", -900); x != theme.WindowWidth-theme.InspectorMost {
		t.Errorf("往左拖到底，右栏的边在 %v，期望停在 %v", x, theme.WindowWidth-theme.InspectorMost)
	}
	drag("左栏的宽", 900)
	left, right := mid("左栏的宽").X, mid("右栏的宽").X
	if right-left < theme.TalkLeast {
		t.Errorf("对话只剩 %v 宽", right-left)
	}
	again := open(t, setup{history: 40, saved: d.win.Now()})
	d = again
	if x := mid("左栏的宽").X; x != left {
		t.Errorf("再开以后左栏的边在 %v，关之前是 %v", x, left)
	}
	d.PressButton(mid("左栏的宽"), 0, 2)
	d.ReleaseButton(mid("左栏的宽"), 0)
	d.Advance(time.Second)
	if x := mid("左栏的宽").X; x != theme.SidebarWidth {
		t.Errorf("双击以后左栏的边在 %v，期望回到 %v", x, theme.SidebarWidth)
	}
}
