package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/theme"
)

// holds 是焦点在哪。
func (d *desk) holds() string {
	for _, a := range d.AccessAll() {
		if a.Focused {
			return a.Name
		}
	}
	return ""
}

// side 是小鲸最近的那一串。
func (d *desk) side(t *testing.T) chat.Side {
	t.Helper()
	all := d.world.Services().Threads.Threads(fake.Main)
	if len(all) == 0 {
		t.Fatal("假数据里没有消息串")
	}
	return all[0]
}

const aThread = "读完了。草稿里" // 右栏里最近那一串叫什么

// 打开一串就能在里面说，说的话只进那一串，Esc 关掉回到主对话。没发的字还在。
func TestThreadKeepsItsOwnTalk(t *testing.T) {
	d := open(t, setup{})
	sv := d.world.Services()
	root := d.side(t).Root
	main := len(sv.Conversations.Entries(fake.Main, 0, 500))
	if d.side(t).Unread == 0 {
		t.Fatal("打开之前应当有没看的")
	}
	d.tap(t, aThread)
	if got := d.holds(); got != "在这一串里说" {
		t.Fatalf("打开以后焦点在 %q", got)
	}
	if d.side(t).Unread != 0 {
		t.Error("打开看着了，还算没看")
	}
	d.Type("电池供电的也写上")
	d.press(0, ui.KeyEnter)
	es := sv.Threads.Entries(fake.Main, root, 0, 50)
	if last := es[len(es)-1]; last.Text != "电池供电的也写上" {
		t.Errorf("这句没进串里，最后一条是 %+v", last)
	}
	if n := len(sv.Conversations.Entries(fake.Main, 0, 500)); n != main {
		t.Errorf("串里说的话进了主对话，从 %d 条变成 %d 条", main, n)
	}
	d.step(30)
	if !d.command(t, "stop") {
		t.Fatal("串里在忙，应当停得下")
	}
	d.step(5)
	if pace := d.side(t).Pace; pace == chat.Busy {
		t.Error("停的不是这一串")
	}
	d.Type("还没想好")
	d.press(0, ui.KeyEscape)
	if d.HasText("消息串，关掉") || d.holds() != "跟小鲸说" {
		t.Errorf("Esc 以后焦点在 %q", d.holds())
	}
	d.tap(t, aThread)
	if !d.HasText("还没想好") {
		t.Error("写了一半的话丢了")
	}
}

// 推进来一页，正在读的主对话一个像素也不动。
func TestOpeningAPageNeverMovesTheTalk(t *testing.T) {
	for _, c := range []struct {
		name string
		w    float32
		hide bool
	}{{"平常", theme.WindowWidth, false}, {"很宽", 1720, false}, {"很宽，右栏收着", 1720, true}, {"窄", 900, false}} {
		d := open(t, setup{w: c.w, h: 820, saved: app.Saved{Whale: fake.Main, HideInspector: c.hide}})
		at := func() ui.Rect {
			r, ok := d.Find("把发布渠道换成 stable")
			if !ok {
				t.Fatalf("%s：找不到那张卡片", c.name)
			}
			return r
		}
		was := at()
		d.command(t, "aside")
		for i := range 40 {
			d.Frame()
			if now := at(); abs(now.X-was.X)+abs(now.Y-was.Y) > 0.01 {
				t.Fatalf("%s：第 %d 帧对话从 %v 挪到了 %v", c.name, i, was, now)
			}
		}
		if d.holds() != "在这一串里说" {
			t.Errorf("%s：没打开，焦点在 %q", c.name, d.holds())
		}
		d.Key(0, ui.KeyEscape)
		for i := range 40 {
			d.Frame()
			if now := at(); abs(now.X-was.X)+abs(now.Y-was.Y) > 0.01 {
				t.Fatalf("%s：关掉时第 %d 帧对话挪到了 %v", c.name, i, now)
			}
		}
		d.Advance(time.Second)
		if _, ok := d.starts("关掉这一串"); ok {
			t.Errorf("%s：Esc 没关掉", c.name)
		}
		if _, ok := d.starts("读完了"); ok == c.hide && c.w > 1000 {
			t.Errorf("%s：关掉以后右栏应当是打开之前的样子", c.name)
		}
	}
}

// 开着的一页跟着那头鲸鱼：切走再回来还在。点胶囊收起整栏，再点是详情。
func TestPageStaysWithItsWhale(t *testing.T) {
	d := open(t, setup{})
	d.tap(t, aThread)
	d.press(ui.Cmd, ui.Key2)
	if _, ok := d.starts("返回"); ok {
		t.Error("别的鲸鱼那里还开着小鲸的串")
	}
	d.press(ui.Cmd, ui.Key1)
	if _, ok := d.starts("返回"); !ok {
		t.Error("回来以后那一串没了")
	}
	if err := d.Click(d.title(t)); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if strings.HasSuffix(d.title(t), "收起右栏") {
		t.Error("点胶囊应当收起右栏")
	}
	if err := d.Click(d.title(t)); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if _, ok := d.starts("返回"); ok || !d.HasText("催问邮件.md") {
		t.Error("再点开应当是详情")
	}
}

// 一页的头写它自己的名字。从右栏里点进来的，左上角退回去，从对话里打开的，右端关掉，两样不同时有。
func TestPagesSayWhatTheyAreAndHowToLeave(t *testing.T) {
	const said = "读完了。草稿里有三处说得比测试结果满，我按实测改："
	for _, c := range []struct {
		name  string
		open  func(d *desk)
		title string
		back  bool
	}{
		{"右栏里的一串", func(d *desk) { d.tap(t, aThread) }, said, true},
		{"对话里的一串", func(d *desk) {
			d.Scroll(ui.Point{X: 620, Y: 420}, 0, -700)
			d.Advance(time.Second)
			d.tap(t, "消息串，4 条回复")
		}, said, false},
		{"例行任务", func(d *desk) { d.tap(t, "写日报") }, "写日报", true},
		{"全部产物", func(d *desk) { d.tap(t, "全部 7 个") }, "产物", true},
		{"命令打开的产物", func(d *desk) { d.command(t, "files"); d.Advance(time.Second) }, "产物", false},
	} {
		d := open(t, setup{})
		c.open(d)
		var head ui.Rect
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleHeading && a.Name == c.title && a.Bounds.Y < theme.BarHeight {
				head = a.Bounds
			}
		}
		if head.W == 0 {
			t.Errorf("%s：头上没写「%s」：%q", c.name, c.title, d.Texts())
			continue
		}
		back, ok := d.starts("返回")
		if _, shut := d.starts("关掉"); ok != c.back || shut == c.back {
			t.Errorf("%s：退回去 %v，关掉 %v", c.name, ok, shut)
		}
		if want := 1240 - theme.InspectorWidth + theme.PanelInset + map[bool]float32{true: 0, false: theme.MD}[c.title == said]; !c.back && head.X != want {
			t.Errorf("%s：名字从 %v 起，应当和底下的字一条线，%v", c.name, head.X, want)
		}
		if c.back {
			d.ClickAt(center(back.Bounds))
			d.Advance(time.Second)
			if !d.HasText("催问邮件.md") {
				t.Errorf("%s：退回去应当是详情", c.name)
			}
		}
	}
}

// 串里有事等你定：主对话那一行、右栏、等你处理都说得出来。点过去就到那一串，快捷键批的是它。
func TestThreadWaitsForYou(t *testing.T) {
	d := open(t, setup{})
	root := d.world.AskAside(fake.Main)
	d.Advance(time.Second)
	verdict := func() approvals.Verdict {
		es := d.world.Services().Threads.Entries(fake.Main, root, 0, 50)
		return es[len(es)-1].Request.Verdict
	}
	if !d.HasText("有事等你定") {
		t.Errorf("右栏里看不出串里在等：%q", d.Texts())
	}
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	if err := d.Focus("去那一串：读完了。草稿里有三处说得比测试结果满，我按实测改："); err != nil {
		t.Fatal(err)
	}
	d.press(0, ui.KeySpace)
	if _, ok := d.starts("关掉这一串"); !ok {
		t.Fatal("没有到那一串")
	}
	d.tap(t, "在这一串里说")
	d.press(ui.Cmd, ui.KeyEnter)
	if got := verdict(); got != approvals.Approved {
		t.Fatalf("焦点在串里，Cmd 回车应当批准串里那件，现在是 %q", got)
	}
	if d.request(t).Verdict != approvals.Pending {
		t.Error("把主对话里的也批了")
	}
	if d.holds() != "在这一串里说" {
		t.Errorf("批完焦点在 %q", d.holds())
	}
}

// 新鲸鱼没有话，开不了串。卡片上也不给。
func TestNoThreadWhereThereIsNothingToSay(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Newborn}})
	if d.command(t, "aside") {
		t.Error("一句话都没有，不该开得了串")
	}
}

// 批准拒绝以后，卡片收成一行，焦点回到输入框，不会丢。
func TestDecidingSendsFocusHome(t *testing.T) {
	for _, name := range []string{"批准", "拒绝"} {
		d := open(t, setup{saved: app.Saved{Whale: fake.Writer}})
		d.tap(t, name)
		if got := d.holds(); got != "跟写手说" {
			t.Errorf("%s以后焦点在 %q", name, got)
		}
	}
}

// 说技能的那一路：从对话里开始，写着的时候看得见，写好了能改，收下的是改过的。
func TestSavingASkill(t *testing.T) {
	d := open(t, setup{})
	lib := d.world.Services().Skills
	if !d.command(t, "learn") {
		t.Fatal("存不了技能")
	}
	d.Advance(time.Second)
	d.Type("发布说明怎么写")
	d.tap(t, "让它写")
	if ds := lib.Drafts(); ds[0].Hint != "发布说明怎么写" || ds[0].From == 0 || ds[0].To < ds[0].From {
		t.Fatalf("让它写的是 %+v", ds[0])
	}
	if !d.HasText("正在写") {
		t.Error("在写的时候右栏看不出来")
	}
	d.step(80)
	d.Advance(time.Second)
	if _, ok := d.starts("收下"); !ok {
		t.Fatalf("写好了没有卡片：%q", d.Texts())
	}
	d.tap(t, "改一改…")
	d.Type("，三步")
	d.tap(t, "存好")
	if !d.HasText("你改过") {
		t.Error("改过了卡片上看不出来")
	}
	d.press(ui.Cmd, ui.KeyEnter)
	got := lib.Skills()
	if !slices.ContainsFunc(got, func(k skills.Skill) bool { return k.Title == "发布说明怎么写，三步" }) {
		t.Errorf("收下的不是改过的样子：%+v", got)
	}
}

// 右栏里的技能和连接器：没到手的说为什么，能当场不给它用，还能反悔。
func TestWhatAWhaleHasInHand(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Linguist}, h: 1100, w: theme.WindowWidth})
	for _, want := range []string{"发布前检查", "文件写好了，DeepSeek Harness 却没认它", "任务清单", "少 1 个工具"} {
		if !d.HasText(want) {
			t.Errorf("右栏里没有「%s」", want)
		}
	}
	d.tap(t, "发布前检查")
	if err := d.ChooseMenuItem("不给它用"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if _, ok := d.starts("发布前检查"); ok {
		t.Error("不给它用了，右栏里还有")
	}
	d.tap(t, "撤销")
	if _, ok := d.starts("发布前检查"); !ok {
		t.Error("撤销没用")
	}

	var at app.Pane
	d.win.Settings = func(p app.Pane) { at = p }
	d.tap(t, "任务清单")
	if err := d.ChooseMenuItem("在设置里看…"); err != nil {
		t.Fatal(err)
	}
	if at != app.PaneConnectors {
		t.Errorf("连接器有毛病，去的是设置的「%s」", at)
	}
}

// 前面开着小窗口时，批准的快捷键不能定掉它后面那件事。
func TestDialogHoldsTheVerdict(t *testing.T) {
	for _, name := range []string{"routine", "learn"} {
		d := open(t, setup{})
		if !d.command(t, name) {
			t.Fatalf("「%s」现在用不了", name)
		}
		d.Advance(time.Second)
		if d.command(t, "approve") {
			t.Errorf("开着「%s」的小窗口，还能批准后面的事", name)
		}
	}
}

// 全部产物：分组，能搜，不在了的说清。
func TestAllArtifacts(t *testing.T) {
	d := open(t, setup{})
	d.tap(t, "全部 7 个")
	for _, want := range []string{"今天", "这周", "更早", "旧版首页截图.png", "不在了"} {
		if !d.HasText(want) {
			t.Errorf("没有「%s」", want)
		}
	}
	d.tap(t, "旧版首页截图.png，不在了")
	if !d.HasText("可能被挪走或删掉了") {
		t.Error("点了不在的文件，没说为什么打不开")
	}
	d.tap(t, "搜产物")
	d.Type("预算")
	d.Advance(time.Second)
	if d.HasText("会议记录-1215.md") || !d.HasText("这周") {
		t.Errorf("搜出来的是 %q", d.Texts())
	}
	d.Type("没有这个")
	d.Advance(time.Second)
	if !d.HasText("没找到") {
		t.Error("搜不到时没说")
	}
}
