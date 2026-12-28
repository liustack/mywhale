package app_test

import (
	"slices"
	"strings"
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
	want := []string{"目标", "支线", "自动化", "产物", "记忆与其他"}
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

// 小鲸和别的一样有目标，一直守着，所以没有「怎么才算」，编辑它的小窗口里也没有「更多」。
// 刚建的一头还没写，留一行让你写，空的支线和产物整组不出现。
func TestAWhaleHasAGoal(t *testing.T) {
	d := calm(t, setup{h: 1600, w: theme.WindowWidth}, fake.Main)
	duty := d.world.Services().Whales.Whales()[0].Duty
	if got := d.groups(); len(got) == 0 || got[0] != "目标" || !d.HasText(duty) || d.HasText("怎么才算") {
		t.Errorf("小鲸的右栏是 %q", got)
	}
	d.tap(t, "目标："+duty)
	if !d.HasText("编辑「小鲸」") || d.holds() != "目标" || d.HasText("更多") {
		t.Errorf("编辑小鲸的窗口里是 %q，焦点在 %q", d.Texts(), d.holds())
	}
	d.press(ui.Cmd, ui.KeyA)
	d.Type("家里的事")
	d.press(0, ui.KeyEnter)
	d.Advance(time.Second)
	if got := d.world.Services().Whales.Whales()[0].Duty; got != "家里的事" || !d.HasText("家里的事") {
		t.Errorf("改了以后它的目标是 %q", got)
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

// 没完的支线全在，完了的只露最近一件，别的点「全部」才摊开。
func TestInspectorKeepsOpenWorkInSight(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Main}, h: 1600, w: theme.WindowWidth})
	if _, ok := d.starts("把 README 译成英文，"); !ok {
		t.Error("最近做完的一件不见了")
	}
	if _, ok := d.starts("给旧截图统一裁边，"); ok {
		t.Error("更早完了的也露着")
	}
	d.tap(t, "全部 2 条")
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

// 一条自动化都没有，也有一行带你去建。
func TestNoRoutinesStillOffersOne(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1600, w: theme.WindowWidth})
	d.tap(t, "新建自动化…")
	if _, ok := d.starts("新建自动化"); !ok || !d.HasText("要它做的") {
		t.Errorf("没打开新建：%q", d.Texts())
	}
}

// 右栏的技能、连接器各一行，出了事写一句。点一下直接打开它们的窗口，停在出事的那一个上，
// 右栏不推进来一页，也没有开关。
func TestWhatAWhaleHasInHand(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Builds}, h: 1100, w: theme.WindowWidth})
	for _, want := range []string{"「chart-kit」没生效", "「待办清单」少 1 个工具"} {
		if !d.HasText(want) {
			t.Errorf("右栏里没有「%s」", want)
		}
	}
	var skill skills.At
	var plug connectors.At
	d.win.Skills = func(at skills.At) { skill = at }
	d.win.Connectors = func(at connectors.At) { plug = at }
	d.tap(t, "技能")
	d.tap(t, "连接器")
	if skill != (skills.At{ID: skills.InstalledID("chart-kit")}) || plug != (connectors.At{ID: 1102}) {
		t.Errorf("技能那一行打开 %+v，连接器那一行打开 %+v", skill, plug)
	}
	if _, ok := d.starts("返回"); ok || slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleSwitch }) {
		t.Errorf("右栏推进来了一页：%q", d.Texts())
	}
}

// 操作电脑给所有鲸鱼开着，系统却还没允许，右栏那一行说出来，点一下去那一页。单独关掉的那头不说。
func TestComputerNotAllowedShowsInHand(t *testing.T) {
	const said = "「操作电脑」系统设置里还没允许"
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1100, w: theme.WindowWidth, world: w})
	went := int64(0)
	d.win.Connectors = func(at connectors.At) { went = at.ID }
	if d.HasText(said) {
		t.Error("还没打开，就说没允许")
	}
	w.Operate(func(u *computer.Use) { u.On = true })
	d.Advance(time.Second)
	if !d.HasText(said) {
		t.Errorf("没说系统还没允许：%q", d.Texts())
	}
	if d.tap(t, "连接器"); went != connectors.ComputerID {
		t.Errorf("点了去的是 %d", went)
	}
	w.Operate(func(u *computer.Use) { u.Except = []int64{fake.Release} })
	d.Advance(time.Second)
	if d.HasText(said) {
		t.Error("这一头单独关掉了，还说没允许")
	}
	d.tidy(t)
}

// 鲸鱼要操作电脑，却用不了：对话里的卡片说差哪一步，只带你去那一页。都好了收成一行，查不到就说查不到。
func TestACardLeadsToTheComputerSwitch(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	went := connectors.At{}
	d.win.Connectors = func(at connectors.At) { went = at }
	for _, c := range []struct {
		set      func(*computer.Use)
		why, act string
	}{
		{func(u *computer.Use) { u.On = false }, "现在关着。打开以后它能在你的应用里点击和打字，每个应用先问你。", "去打开…"},
		{func(u *computer.Use) { u.On, u.Everyone, u.Except = true, true, []int64{fake.Tokyo} }, "开着，没给这头鲸鱼。谁能用由你定。", "去看看"},
		{func(u *computer.Use) { u.Except, u.Control, u.Screen = nil, computer.All, computer.None }, "开着，系统设置里还没允许全。", "去允许…"},
		{func(u *computer.Use) { u.Screen = computer.Unknown }, "这会儿查不到你允许了没有。", "去看看"},
	} {
		d.world.Operate(c.set)
		if went.ID == 0 {
			d.world.Offer(fake.Tokyo, computer.Name)
		}
		d.Advance(time.Second)
		if !d.HasText("让鲸鱼操作这台电脑") || !d.HasText(c.why) {
			t.Fatalf("没写「%s」：%q", c.why, d.Texts())
		}
		went = connectors.At{}
		d.tap(t, c.act)
		if went.ID != connectors.ComputerID {
			t.Errorf("「%s」去了 %+v", c.act, went)
		}
	}
	d.world.Operate(func(u *computer.Use) { u.Screen = computer.All })
	d.Advance(time.Second)
	if !d.HasText("能操作这台电脑了") || !d.HasText("再跟它说一声") || d.HasText("去允许…") {
		t.Errorf("都好了还写着 %q", d.Texts())
	}
	d.tidy(t)
}

// 写着的、没写成的草稿，右栏那一行也说，点一下打开技能窗口里的那一份。
func TestDraftsShowUpWithTheSkills(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Practice}, h: 1100, w: theme.WindowWidth, still: true})
	if !d.HasText("「怎么归类错句」没写成") {
		t.Errorf("右栏没说草稿没写成：%q", d.Texts())
	}
	var at skills.At
	d.win.Skills = func(to skills.At) { at = to }
	d.tap(t, "技能")
	if at != (skills.At{Draft: 1052}) {
		t.Errorf("打开的是 %+v", at)
	}
}

// 右栏数的是装着的加上以前存下、给了它的。别的鲸鱼没拿到的、技能自己写坏了的，不在这头鲸鱼这里说。
func TestAHandCountsWhatIsInstalled(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}, h: 1100, w: theme.WindowWidth})
	if _, ok := d.starts("技能"); !ok || !d.HasText("6 个") || d.HasText("「old-slides」没生效") || d.HasText("「chart-kit」没生效") {
		t.Errorf("右栏是 %q", d.Texts())
	}
	d.world.Install(skills.Installed{Name: "budget", When: "排预算时用"})
	d.Advance(time.Second)
	if !d.HasText("7 个") {
		t.Errorf("装了一个以后，右栏是 %q", d.Texts())
	}
}

// 一个技能都没有的时候，点技能那一行照样打开窗口，那里说怎么才有。
func TestEmptyHandOpensTheWindow(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}, h: 1100, w: theme.WindowWidth})
	d.world.Bare()
	opened := false
	d.win.Skills = func(to skills.At) { opened = to == skills.At{} }
	d.Advance(time.Second)
	d.tap(t, "技能")
	if !opened {
		t.Error("没打开技能窗口")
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

// 做成了的支线，点一下就把下次照做的表填好，或者记住这件活就这么做。没做成的，说一句就去做。
func TestFinishedWorkFillsTheNextForm(t *testing.T) {
	at := func(d *desk) {
		t.Helper()
		for range 12 { // 卡片在上面，滚到看得见
			if _, ok := d.starts("以后都照这样做"); ok {
				return
			}
			for _, a := range d.AccessAll() {
				if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "把 README 译成英文，MyWhale，做完了，已核对") && a.Bounds.X < 900 && a.Bounds.Y > theme.BarHeight && a.Bounds.Y < 700 {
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
	d.tap(t, "以后都照这样做")
	if es := d.world.Services().Conversations.Entries(fake.Main, 0, 1); es[0].Text != "以后「把 README 译成英文」都照这样做。" {
		t.Errorf("替你说的是 %q", es[0].Text)
	}

	d = open(t, setup{saved: app.Saved{Whale: fake.Accounts}})
	d.tap(t, "核对 12 月的账，对账，没做成") // 推进来它自己的那一页，再给它一份就是跟它说
	d.tap(t, "给它一份新的…")
	if d.holds() != "跟这条支线说" || !d.HasText("照这一份再做") {
		t.Errorf("焦点在 %q", d.holds())
	}
}
