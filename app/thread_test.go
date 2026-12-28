package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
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

// 右栏开着的时候推进来一页，正在读的主对话一个像素也不动。右栏收着的，和打开右栏一样让一半，关掉又回来。
func TestOpeningAPageMovesTheTalkOnlyWithTheInspector(t *testing.T) {
	for _, c := range []struct {
		name string
		w    float32
		hide bool
		by   float32 // 对话往左让多少
	}{
		{"平常", theme.WindowWidth, false, 0}, {"平常，右栏收着", theme.WindowWidth, true, theme.InspectorWidth / 2},
		{"很宽", 1720, false, 0}, {"很宽，右栏收着", 1720, true, theme.InspectorWidth / 2}, {"窄", 900, false, 0},
	} {
		d := open(t, setup{w: c.w, h: 820, saved: app.Saved{Whale: fake.Main, HideInspector: c.hide}})
		at := func() ui.Rect {
			r, ok := d.Find("把文档站默认换成英文")
			if !ok {
				t.Fatalf("%s：找不到那张卡片", c.name)
			}
			return r
		}
		was := at()
		slide := func(when string, to float32) {
			t.Helper()
			last := at()
			for i := range 60 {
				d.Frame()
				now := at()
				if most := min(c.by, 24); abs(now.X-last.X) > most+0.01 || abs(now.Y-was.Y) > 0.01 {
					t.Fatalf("%s：%s第 %d 帧对话从 %v 到了 %v", c.name, when, i, last, now)
				}
				last = now
			}
			if abs(last.X-to) > 0.01 {
				t.Errorf("%s：%s以后对话停在 %v，应当在 %v", c.name, when, last.X, to)
			}
		}
		d.command(t, "files")
		slide("打开", was.X-c.by)
		if _, ok := d.starts("关上产物列表"); !ok {
			t.Errorf("%s：没打开", c.name)
		}
		d.Key(0, ui.KeyEscape)
		slide("关掉", was.X)
		d.Advance(time.Second)
		if _, ok := d.starts("关上产物列表"); ok {
			t.Errorf("%s：Esc 没关掉", c.name)
		}
		if _, ok := d.starts("写日报"); ok == c.hide && c.w > 1000 {
			t.Errorf("%s：关掉以后右栏应当是打开之前的样子", c.name)
		}
	}
}

// 开着的一页跟着那头鲸鱼：切走再回来还在。点右上角的按钮收起整栏，再点是详情。
func TestPageStaysWithItsWhale(t *testing.T) {
	d := open(t, setup{})
	d.tap(t, "写日报")
	d.press(ui.Cmd, ui.Key2)
	if _, ok := d.starts("返回"); ok {
		t.Error("别的鲸鱼那里还开着小鲸的那一页")
	}
	d.press(ui.Cmd, ui.Key1)
	if _, ok := d.starts("返回"); !ok {
		t.Error("回来以后那一页没了")
	}
	if err := d.Click("隐藏右栏"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if d.inspectorButton(t).Name != "显示右栏" {
		t.Error("点那颗按钮应当收起右栏")
	}
	if err := d.Click("显示右栏"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if _, ok := d.starts("返回"); ok || !d.HasText("催问邮件.md") {
		t.Error("再点开应当是详情")
	}
}

// 一页的头写它自己的名字。从右栏里点进来的，左上角退回去，从对话里打开的，同一个地方是个叉，两样不同时有。
// 支线那一页不在右栏里，见 work_test.go。
func TestPagesSayWhatTheyAreAndHowToLeave(t *testing.T) {
	for _, c := range []struct {
		name  string
		open  func(d *desk)
		title string
		back  bool
	}{
		{"自动化", func(d *desk) { d.tap(t, "写日报") }, "写日报", true},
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
		if _, shut := d.starts("关上"); ok != c.back || shut == c.back {
			t.Errorf("%s：退回去 %v，关掉 %v", c.name, ok, shut)
		}
		leave := back
		if !c.back {
			leave, _ = d.starts("关上")
		}
		if want := 1240 - theme.InspectorWidth + theme.SM; leave.Bounds.X != want || leave.Bounds.W != theme.Tool || head.X != want+theme.Tool+theme.XS {
			t.Errorf("%s：离开的那颗在 %+v，名字从 %v 起，箭头和叉应当都在 %v，名字跟在后面", c.name, leave.Bounds, head.X, want)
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

// 批准拒绝以后，卡片收成一行，焦点回到输入框，不会丢。
func TestDecidingSendsFocusHome(t *testing.T) {
	for _, name := range []string{"批准", "拒绝"} {
		d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
		d.tap(t, name)
		if got := d.holds(); got != "跟 1.4 发版说" {
			t.Errorf("%s以后焦点在 %q", name, got)
		}
	}
}

// 说技能的那一路：一按就办，不弹小窗口，在写的时候看得见，写好了一张卡片，点头以前谁也没有它。
func TestSavingASkill(t *testing.T) {
	d := open(t, setup{})
	lib := d.world.Services().Skills
	drafts, had := len(lib.Drafts()), len(lib.Skills())
	if !d.command(t, "learn") {
		t.Fatal("存不了技能")
	}
	d.Advance(time.Second)
	if (&drawer{desk: *d}).asked() {
		t.Fatalf("弹出了小窗口：%q", d.Texts())
	}
	if ds := lib.Drafts(); len(ds) != drafts+1 || ds[0].Whale != fake.Main || ds[0].From == 0 || ds[0].To != ds[0].From {
		t.Fatalf("让它写的是 %+v", ds[0])
	}
	if !d.HasText("小鲸在写了，写好了等你收下") || !d.HasText("正在写") {
		t.Errorf("按了以后看不出来：%q", d.Texts())
	}
	d.command(t, "learn") // 手快又按了一下
	if n := len(lib.Drafts()); n != drafts+1 {
		t.Errorf("同一段写了 %d 份", n-drafts)
	}
	d.step(80)
	d.Advance(time.Second)
	if _, ok := d.starts("收下"); !ok {
		t.Fatalf("写好了没有卡片：%q", d.Texts())
	}
	if _, ok := d.starts("编辑"); ok {
		t.Error("卡片上还有编辑")
	}
	if n := len(lib.Skills()); n != had {
		t.Error("还没点头就有了")
	}
	d.press(ui.Cmd, ui.KeyEnter)
	got := lib.Skills()
	i := slices.IndexFunc(got, func(k skills.Skill) bool { return k.Title == "刚才这套做法" })
	if i < 0 {
		t.Fatalf("收下以后是 %+v", got)
	}
	for _, u := range lib.Uses(got[i].ID) {
		if !got[i].Everyone || u.State == skills.Off {
			t.Errorf("收下的技能应当所有鲸鱼都有，%d 那里是 %+v", u.Whale, u)
		}
	}
}

// 前面开着小窗口时，批准的快捷键不能定掉它后面那件事。
func TestDialogHoldsTheVerdict(t *testing.T) {
	d := open(t, setup{})
	if !d.command(t, "routine") {
		t.Fatal("现在建不了自动化")
	}
	d.Advance(time.Second)
	if d.command(t, "approve") {
		t.Error("开着小窗口，还能批准后面的事")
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
	d.tap(t, "搜索产物")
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
