package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/theme"
)

// groups 是右栏从上到下有哪几组。
func (d *desk) groups() []string {
	var out []string
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleHeading && a.Bounds.X == theme.WindowWidth-theme.InspectorWidth+theme.PanelInset+theme.MD && a.Bounds.Y >= 0 {
			out = append(out, a.Name)
		}
	}
	return out
}

// 右栏从上到下：为什么有它，在做什么，以后自己会做什么，做出了什么，最后是它记得的和会的。
// 第一组的标题从工具栏底下起。
func TestInspectorPutsWhatMattersFirst(t *testing.T) {
	want := []string{"目标", "任务", "自动化", "产物", "记忆与其他"}
	d := calm(t, setup{h: 1600, w: theme.WindowWidth}, fake.Tokyo)
	if got := d.groups(); !slices.Equal(got, want) {
		t.Errorf("右栏是 %q，应当是 %q", got, want)
	}
	// middle 是第一组标题的中线该在哪。标题那一行高 SectionRow，字在里面居中。
	middle := func(want float32) {
		t.Helper()
		if a, ok := d.AccessByRole(ui.RoleHeading, "目标"); !ok || abs(a.Bounds.Y+a.Bounds.H/2-want) > 0.5 {
			t.Errorf("第一组的标题在 %v 到 %v，中线应当在 %v", a.Bounds.Y, a.Bounds.Y+a.Bounds.H, want)
		}
	}
	// 工具栏那一排在右栏上面只有窗口右上角的开关，第一组从工具栏底下起，留出 MD。
	middle(theme.BarHeight + theme.MD + theme.SectionRow/2)
	// 窄窗口里左栏收着，它还是贴着窗口，落在同一处。
	d = calm(t, setup{h: 820, w: 900}, fake.Tokyo)
	middle(theme.BarHeight + theme.MD + theme.SectionRow/2)
}

// 小鲸什么都接，没有目标这一组，编辑它的小窗口里也没有。刚建的一头还没写，留一行让你写，空的后台任务和产物整组不出现。
func TestAWhaleHasAGoal(t *testing.T) {
	d := calm(t, setup{h: 1600, w: theme.WindowWidth}, fake.Main)
	if got := d.groups(); len(got) == 0 || got[0] != "任务" {
		t.Errorf("小鲸的右栏是 %q", got)
	}
	d.command(t, "rename")
	d.Advance(time.Second)
	if !d.HasText("编辑「小鲸」") || slices.Contains(d.Texts(), "目标") {
		t.Errorf("编辑小鲸的窗口里是 %q", d.Texts())
	}
	d, id := taken(t, setup{h: 1600, w: theme.WindowWidth})
	if got := d.groups(); !slices.Equal(got, []string{"目标", "自动化", "记忆与其他"}) {
		t.Errorf("刚接了事的右栏是 %q", got)
	}
	if err := d.world.Services().Whales.SetDuty(id, ""); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	d.tap(t, "写上它的目标…")
	if d.holds() != "目标" {
		t.Errorf("焦点在 %q", d.holds())
	}
}

// 右栏里没有开关，停用的那件写着字。点开它的一页有开关，右键也停得了。
func TestRoutinesAreQuietInTheInspector(t *testing.T) {
	d := calm(t, setup{h: 1600, w: theme.WindowWidth}, fake.Builds)
	rs := d.world.Services().Routines
	r := rs.Routines(fake.Builds)[0]
	switches := func() (n int) {
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleSwitch {
				n++
			}
		}
		return n
	}
	if switches() != 0 || d.HasText("已停用") {
		t.Fatalf("右栏里有 %d 个开关，字是 %q", switches(), d.Texts())
	}
	for _, step := range []struct {
		item string
		off  bool
	}{{"停用", true}, {"启用", false}} {
		if err := d.RightClick(r.Title); err != nil {
			t.Fatal(err)
		}
		if err := d.ChooseMenuItem(step.item); err != nil {
			t.Fatal(err)
		}
		d.Advance(time.Second)
		if off := rs.Routines(fake.Builds)[0].Paused; off != step.off || d.HasText("已停用") != step.off {
			t.Errorf("点了%s，停着 %v，画面上写着已停用 %v", step.item, off, d.HasText("已停用"))
		}
	}
	d.tap(t, r.Title)
	if switches() != 1 {
		t.Errorf("点开的一页有 %d 个开关", switches())
	}
}

// 没完的后台任务全在，完了的只露最近一件，别的点「全部」才摊开。
func TestInspectorKeepsOpenWorkInSight(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Main}, h: 1600, w: theme.WindowWidth})
	if _, ok := d.starts("把 README 译成英文，"); !ok {
		t.Error("最近做完的一件不见了")
	}
	if _, ok := d.starts("给旧截图统一裁边，"); ok {
		t.Error("更早完了的也露着")
	}
	d.tap(t, "全部 2 个")
	if _, ok := d.starts("给旧截图统一裁边，"); !ok {
		t.Error("点了全部还是没有")
	}
	d = open(t, setup{saved: app.Saved{Whale: fake.Builds}, h: 1600, w: theme.WindowWidth})
	for _, name := range []string{"整理上周失败的构建，", "把一年的构建日志按失败原因归类，"} {
		if _, ok := d.starts(name); !ok {
			t.Errorf("还没完的「%s」不在", name)
		}
	}
}

// 一件例行任务都没有，也有一行带你去建。
func TestNoRoutinesStillOffersOne(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1600, w: theme.WindowWidth})
	d.tap(t, "新建自动化…")
	if _, ok := d.starts("新建自动化"); !ok || !d.HasText("要它做的") {
		t.Errorf("没打开新建：%q", d.Texts())
	}
}

// 右栏里收成一行的技能和连接器，出了事当场看得见，点开的一页能关也能开，点一项去设置里的那一项。
func TestWhatAWhaleHasInHand(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Builds}, h: 1100, w: theme.WindowWidth})
	for _, want := range []string{"「发布前检查」没生效", "「待办清单」少 1 个工具"} {
		if !d.HasText(want) {
			t.Errorf("右栏里没有「%s」", want)
		}
	}
	var item int64
	d.win.Connectors = func(at connectors.At) { item = at.ID }
	d.win.Skills = func(at skills.At) { item = at.ID }
	sv := d.world.Services()
	skill := func(id int64) skills.State {
		all := sv.Skills.OfWhale(fake.Builds).Uses
		return all[slices.IndexFunc(all, func(u skills.Use) bool { return u.Skill == id })].State
	}
	tool := func(id int64) connectors.State {
		all := sv.Connectors.OfWhale(fake.Builds)
		return all[slices.IndexFunc(all, func(u connectors.Use) bool { return u.Connector == id })].State
	}
	flip := func(name string) {
		t.Helper()
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleSwitch && a.Name == name {
				d.ClickAt(center(a.Bounds))
				d.Advance(time.Second)
				return
			}
		}
		t.Fatalf("没有「%s」的开关", name)
	}

	d.tap(t, "技能")
	if !d.HasText("没生效：没装上") {
		t.Error("没说为什么没生效")
	}
	flip("发布前检查")
	flip("对账")
	if skill(1002) != skills.Off || skill(1003) == skills.Off {
		t.Errorf("关了发布前检查是 %v，开了对账是 %v", skill(1002), skill(1003))
	}
	d.tap(t, "周报")
	if item != 1001 {
		t.Errorf("点周报去了技能窗口的第 %d 个", item)
	}
	d.tap(t, "返回")

	d.tap(t, "连接器")
	flip("待办清单")
	flip("浏览器")
	if tool(1102) != connectors.Off || !sv.Connectors.Browser(fake.Builds).On {
		t.Errorf("关了待办清单是 %v，浏览器开没开 %v", tool(1102), sv.Connectors.Browser(fake.Builds).On)
	}
	d.tap(t, "待办清单")
	if item != 1102 {
		t.Errorf("点待办清单去了连接器窗口的第 %d 个", item)
	}
}

// switchOf 是叫这个名字的开关。
func (d *desk) switchOf(t *testing.T, name string) ui.AccessInfo {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleSwitch && a.Name == name {
			return a
		}
	}
	t.Fatalf("没有「%s」的开关，窗口里是 %q", name, d.Texts())
	return ui.AccessInfo{}
}

func (d *desk) flip(t *testing.T, name string) {
	t.Helper()
	d.ClickAt(center(d.switchOf(t, name).Bounds))
	d.Advance(50 * time.Millisecond)
}

// 浏览器和操作电脑固定在连接器那一页的最上面，没建过也在，后果写在开关底下，关着的时候就看得见。
func TestTheBuiltInTwoAreAlwaysInHand(t *testing.T) {
	const ask, sees = "点什么、填什么，每次先问你", "看得到你的屏幕，能点、能打字。答应一个应用，它在里面做什么都不再问"
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1100, w: theme.WindowWidth, world: w})
	d.tap(t, "连接器")
	for _, want := range []string{"自带的", "接进来的", ask, sees, "新建连接器…", "开关只管「1.4 发版」这一头。"} {
		if !d.HasText(want) {
			t.Errorf("连接器那一页没写「%s」：%q", want, d.Texts())
		}
	}
	sv := w.Services()
	d.flip(t, "浏览器")
	if !sv.Connectors.Browser(fake.Release).On || sv.Connectors.Browser(fake.Main).On {
		t.Errorf("拨开以后，浏览器是 %+v，别的鲸鱼是 %+v", sv.Connectors.Browser(fake.Release), sv.Connectors.Browser(fake.Main))
	}
	d.tidy(t)
}

// 操作电脑在它那一页给所有鲸鱼打开，右栏里只能单独关掉这一头。没打开时点那一行就去那一页。
func TestComputerInHandLeavesOneWhaleOut(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1100, w: theme.WindowWidth, world: w})
	went := int64(0)
	d.win.Connectors = func(at connectors.At) { went = at.ID }
	d.tap(t, "连接器")
	if _, ok := d.AccessByRole(ui.RoleSwitch, "操作电脑"); ok || !d.HasText("还没打开，所有鲸鱼都用不了") {
		t.Errorf("还没打开，却有开关，或者没说没打开：%q", d.Texts())
	}
	if d.tap(t, "操作电脑"); went != connectors.ComputerID {
		t.Errorf("点了去的是 %d", went)
	}
	sv := w.Services()
	if err := sv.Computer.Set(true); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if !d.HasText("下次说话时生效") {
		t.Errorf("没写什么时候生效：%q", d.Texts())
	}
	d.step(60)
	d.Advance(time.Second)
	if d.HasText("下次说话时生效") || !d.HasText("系统设置里还没允许") {
		t.Errorf("换上了，缺的授权没说：%q", d.Texts())
	}
	d.flip(t, "操作电脑")
	d.step(60)
	d.Advance(time.Second)
	if u := sv.Computer.Computer(); u.Has(fake.Release) || !u.Has(fake.Main) || d.HasText("系统设置里还没允许") {
		t.Errorf("关掉这一头以后 %+v，写着 %q", u, d.Texts())
	}
	d.tidy(t)
}

// 有工具改成直接用了，浏览器底下那句跟着改口。普通的连接器也写着有几个直接用。
func TestHandSaysWhatWontAsk(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1100, w: theme.WindowWidth, still: true})
	d.tap(t, "连接器")
	if !d.HasText("没连上") && !d.HasText("连不上") {
		t.Errorf("待办清单在它这里掉了线，没说：%q", d.Texts())
	}
	rack := d.world.Services().Connectors
	if err := rack.SetTool(1101, "browser_navigate", connectors.ToolDirect); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if !d.HasText("「打开网页」不会先问你") {
		t.Errorf("浏览器底下还是老话：%q", d.Texts())
	}
	d = open(t, setup{saved: app.Saved{Whale: fake.Main}, h: 1100, w: theme.WindowWidth, still: true})
	d.tap(t, "连接器")
	if !d.HasText("3 个工具，1 个直接用") {
		t.Errorf("待办清单没说有几个直接用：%q", d.Texts())
	}
}

// 系统太旧，或者动手的那个小程序不在，操作电脑没有开关，底下写着为什么。
func TestComputerThatCannotBeOpened(t *testing.T) {
	for want, change := range map[string]func(*fake.World){
		"要 macOS 14 或更新的。": (*fake.World).AgeSystem,
		"暂时用不了":            func(w *fake.World) { w.Operate(func(u *computer.Use) { u.Usable = false }) },
	} {
		w := fake.New(func() time.Time { return noon }, 0)
		change(w)
		d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1100, w: theme.WindowWidth, world: w})
		d.tap(t, "连接器")
		if _, ok := d.AccessByRole(ui.RoleSwitch, "操作电脑"); ok || !d.HasText(want) {
			t.Errorf("还拨得动，或者没说「%s」：%q", want, d.Texts())
		}
	}
}

// 写着的、没写成的草稿都在技能那一页，右栏那一行也说。
func TestDraftsShowUpWithTheSkills(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Practice}, h: 1100, w: theme.WindowWidth, still: true})
	if !d.HasText("「怎么归类错句」没写成") {
		t.Errorf("右栏没说草稿没写成：%q", d.Texts())
	}
	d.tap(t, "技能")
	d.tap(t, "怎么归类错句")
	if err := d.ChooseMenuItem("不要了"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if d.HasText("怎么归类错句") {
		t.Error("不要了还在")
	}
}

// 拨开关，开关自己不动，底下那句话长了短了都一样。
func TestSwitchOfAHandStaysPut(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Builds}, h: 1100, w: theme.WindowWidth})
	d.tap(t, "技能")
	find := func() ui.Rect {
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleSwitch && a.Name == "发布前检查" {
				return a.Bounds
			}
		}
		t.Fatal("开关不见了")
		return ui.Rect{}
	}
	was := find()
	d.ClickAt(center(was))
	for i := range 60 {
		d.step(1)
		if now := find(); !near(center(now), center(was)) {
			t.Fatalf("第 %d 帧它从 %v 挪到了 %v", i, was, now)
		}
	}
}

// 应用里一个都没有的时候，说清它是什么，给去设置新建的入口。
func TestEmptyHandLeadsToSettings(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}, h: 1100, w: theme.WindowWidth})
	lib := d.world.Services().Skills
	for _, k := range lib.Skills() {
		if err := lib.Delete(k.ID); err != nil {
			t.Fatal(err)
		}
	}
	var at skills.At
	d.win.Skills = func(to skills.At) { at = to }
	d.Advance(time.Second)
	d.tap(t, "技能")
	d.tap(t, "新建技能…")
	if !at.New {
		t.Error("没弹出新建技能")
	}
}

// 记忆那一页是全部，能搜，能去看整理记录。
func TestAllMemories(t *testing.T) {
	d := open(t, setup{})
	if d.HasText("早上九点前不谈工作") {
		t.Error("右栏里应当只有几条的数")
	}
	d.tap(t, "记忆")
	if !d.HasText("早上九点前不谈工作") {
		t.Fatalf("记忆那一页不全：%q", d.Texts())
	}
	d.tap(t, "搜索记忆")
	d.Type("预算")
	d.Advance(time.Second)
	if !d.HasText("预算上限 ¥12,000，超出要重新批") || d.HasText("早上九点前不谈工作") {
		t.Errorf("搜出来的是 %q", d.Texts())
	}
	d.tap(t, "整理记录…")
	if !d.HasText("小鲸的整理记录") {
		t.Error("没打开整理记录")
	}
}

// 做成了的后台任务，点一下就把下次照做的表填好。没做成的，说一句就去做。
func TestFinishedWorkFillsTheNextForm(t *testing.T) {
	at := func(d *desk) {
		t.Helper()
		for range 12 { // 卡片在上面，滚到看得见
			if _, ok := d.starts("存成技能…"); ok {
				return
			}
			for _, a := range d.AccessAll() {
				if a.Role == ui.RoleButton && a.Name == "把 README 译成英文，做完了，已核对" && a.Bounds.X < 900 && a.Bounds.Y > theme.BarHeight && a.Bounds.Y < 700 {
					d.ClickAt(center(a.Bounds))
					d.Advance(time.Second)
				}
			}
			d.Scroll(ui.Point{X: 620, Y: 420}, 0, -100)
			d.Advance(time.Second)
		}
		t.Fatal("找不到那张卡片")
	}
	d := open(t, setup{})
	at(d)
	d.tap(t, "设成自动化…")
	if !d.HasText("新建自动化") || !d.HasText("把 README 译成英文") {
		t.Errorf("没打开填好的表：%q", d.Texts())
	}
	d.press(0, ui.KeyEscape)
	d.tap(t, "存成技能…")
	d.tap(t, "让它写")
	if got := d.world.Services().Skills.Drafts()[0].Hint; got != "把 README 译成英文" {
		t.Errorf("要点填的是 %q", got)
	}

	d = open(t, setup{saved: app.Saved{Whale: fake.Accounts}})
	d.tap(t, "核对 12 月的账，没做成")
	d.tap(t, "给它一份新的…")
	if d.holds() != "跟每月对账说" || !d.HasText("照这一份再做") && d.world.Services().Conversations.Draft(fake.Accounts) == "" {
		t.Errorf("焦点在 %q", d.holds())
	}
}
