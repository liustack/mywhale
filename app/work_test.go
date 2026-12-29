package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
)

const survey = "看 20 家酒店，挑出 3 家"

// workHead 是支线那一页的头：名字和返回。那一页画在最上面，头上的名字是工具栏那一排最后一个标题。
func (d *desk) workHead() (title, back ui.AccessInfo) {
	for _, a := range d.AccessAll() {
		switch {
		case a.Role == ui.RoleHeading && a.Bounds.Y < theme.BarHeight && a.Bounds.H > 0:
			title = a
		case a.Role == ui.RoleButton && a.Name == "返回" && a.Bounds.Y < theme.BarHeight && a.Bounds.H > 0:
			back = a
		}
	}
	return title, back
}

// 点对话里那一行，支线自己的那一页推进来，和画廊一样：从左栏右边起盖住中栏和右栏，左栏照旧在，
// 左上角返回，右上角开关右栏的按钮让开。Esc 退出来，又是目标的对话。
func TestATaskOpensAsAPagePushedIn(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}})
	d.tap(t, survey+"，在做")
	d.Advance(settle)
	title, back := d.workHead()
	if title.Name != survey || back.Bounds.W == 0 {
		t.Fatalf("页头是「%s」，返回在 %v。写着的是 %q", title.Name, back.Bounds, d.Texts())
	}
	if back.Bounds.X < theme.SidebarWidth {
		t.Errorf("返回在 %v，压在左栏上", back.Bounds)
	}
	if left, _ := d.shown(); !left {
		t.Error("支线那一页开着，左栏没了")
	}
	if _, ok := d.AccessNamed("隐藏右栏"); ok {
		t.Error("支线那一页盖着右栏，右上角还有开关右栏的按钮")
	}
	if !d.HasText("先收了 20 家：上野的 6 家，浅草和藏前的 14 家。浅草那边安静，也便宜一截，先从那边看起。") {
		t.Error("没有它自己的经过")
	}
	if _, ok := d.starts("跟这条支线说"); !ok {
		t.Error("底下没有跟它说话的输入框")
	}
	d.press(0, ui.KeyEscape)
	d.Advance(settle)
	if title, _ := d.workHead(); title.Name == survey {
		t.Error("Esc 没有退出支线那一页")
	}
	d.tap(t, survey+"，在做")
	d.Advance(settle)
	if !d.win.Shut(true) { // ⌘W 走菜单，先退这一页，窗口留着
		t.Error("⌘W 收起了窗口")
	}
	d.Advance(settle)
	if title, _ := d.workHead(); title.Name == survey {
		t.Error("⌘W 没有先退出支线那一页")
	}
}

// 在支线那一页说的话交给这条支线，记在它的经过里，不进目标的对话。
func TestTalkingToATaskOnItsPage(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}})
	d.tap(t, survey+"，在做")
	d.Advance(settle)
	d.Type("先看浅草那几家")
	d.press(0, ui.KeyEnter)
	d.step(20)
	d.Advance(settle)
	if !d.HasText("先看浅草那几家") {
		t.Fatalf("说的话没在它的经过里：%q", d.Texts())
	}
	d.press(0, ui.KeyEscape)
	d.Advance(settle)
	if d.HasText("先看浅草那几家") {
		t.Error("跟支线说的话跑到了目标的对话里")
	}
}

// 右栏的支线和对话里那一行写的是同一句，点一下也推进来它自己的那一页。
func TestTheInspectorListsTasksLikeTheChat(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	world.Work(fake.TaskAsking, func(k *tasks.Task) { k.Changed = -1 })
	d := open(t, setup{world: world, saved: app.Saved{Whale: fake.Builds}})
	lines := d.named(ui.RoleButton, "整理上周失败的构建，航海图，等你批准")
	if len(lines) != 2 {
		t.Fatalf("对话里和右栏里应当各一行，有 %d 行：%q", len(lines), d.Texts())
	}
	right := lines[0]
	for _, p := range lines {
		if p.X > right.X {
			right = p
		}
	}
	d.ClickAt(right)
	d.Advance(settle)
	if title, _ := d.workHead(); title.Name != "整理上周失败的构建" {
		t.Errorf("点右栏那一行，页头是「%s」", title.Name)
	}
	if !strings.Contains(strings.Join(d.Texts(), "\n"), "find .cache/build -mtime +30 -delete") {
		t.Error("要批准的那条命令应当在它的经过里")
	}
}

// 支线在等你，它那一页一开就停在等你定的那张卡片上，后面又说了多少话都一样。
func TestAWaitingTaskOpensAtWhatWaits(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	for range 30 {
		if err := world.Services().Conversations.TellInside(fake.TaskAsking, chat.Draft{Text: "日志都在 logs 里"}); err != nil {
			t.Fatal(err)
		}
	}
	d := open(t, setup{world: world, saved: app.Saved{Whale: fake.Builds}})
	k, _ := world.Services().Tasks.Task(fake.TaskAsking)
	d.opens(t, k)
	seen := false
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "批准" && a.Bounds.Y > theme.BarHeight && a.Bounds.Y+a.Bounds.H < theme.WindowHeight-theme.Composer {
			seen = true
		}
	}
	if !seen {
		t.Errorf("一开没停在要批准的那张上：%q", d.Texts())
	}
}

// 停不掉的那条支线，只有卡片上在转，能再停一次。输入框右端是平常的发送，不再也转一个。
func TestAStuckThreadSpinsInOnePlace(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}})
	k, _ := d.world.Services().Tasks.Task(fake.TaskStuck)
	d.opens(t, k)
	if _, ok := d.AccessNamed("再停一次"); !ok {
		t.Fatalf("没有停不掉的那张卡片：%q", d.Texts())
	}
	if n := len(d.named(ui.RoleButton, "正在停")); n != 0 {
		t.Errorf("输入框右端还转着 %d 个「正在停」", n)
	}
	if len(d.named(ui.RoleButton, "发送")) == 0 {
		t.Error("输入框右端应当是发送")
	}
}

// 改过文件夹的支线，它那一页上能放回原样：先看单子，后来又变过的没勾就没动，放完能撤销。
func TestFilesArePutBackFromItsPage(t *testing.T) {
	for _, dark := range []bool{false, true} {
		world := fake.New(func() time.Time { return noon }, 0)
		d := open(t, setup{world: world, dark: dark, saved: app.Saved{Whale: fake.Main}})
		k, _ := world.Services().Tasks.Task(fake.TaskReadme)
		d.opens(t, k)
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		d.shoot(t, "page"+tag)
		d.tap(t, "放回原样…")
		if !d.HasText("后来又变过的 1 个没勾，不会动。") {
			t.Errorf("没说有一个后来又变过：%q", d.Texts())
		}
		d.shoot(t, "page-list"+tag)
		d.tap(t, "放回 1 个文件")
		if !d.HasText("改了 2 个文件，放回了 1 个") {
			t.Errorf("放完以后写的是 %q", d.Texts())
		}
		d.tap(t, "撤销")
		if k, _ := world.Services().Tasks.Task(fake.TaskReadme); k.Rounds[0].Back != 0 {
			t.Errorf("撤销以后还算放回了 %d 个", k.Rounds[0].Back)
		}
	}
}

// 支线那一页顶上那一行带你回它来的那一处：另一头鲸鱼的对话里说它的那句，那一条在画面里。
// 最近几步点一下，经过滚到那一步。
func TestTheTopOfATaskPageLeadsBack(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	for range 30 { // 长得一屏放不下
		if err := world.Services().Conversations.TellInside(fake.TaskSurvey, chat.Draft{Text: "先看安静的"}); err != nil {
			t.Fatal(err)
		}
	}
	d := open(t, setup{world: world, saved: app.Saved{Whale: fake.Tokyo}})
	d.tap(t, survey+"，在做")
	d.Advance(settle)
	d.tap(t, "更早的 1 步")
	inView := func() (out []float32) { // 经过里的那一句，顶上那几行是按钮，名字带着时间
		for _, a := range d.AccessAll() {
			if a.Name == "在找浅草和上野的酒店" && a.Bounds.Y > theme.BarHeight && a.Bounds.Y < theme.WindowHeight-theme.Composer {
				out = append(out, a.Bounds.Y)
			}
		}
		return out
	}
	if at := inView(); len(at) != 0 {
		t.Fatalf("还没点就在画面里了：%v", at)
	}
	d.tap(t, "在找浅草和上野的酒店，")
	d.Advance(settle)
	if at := inView(); len(at) == 0 || at[0] < theme.BarHeight+5*theme.Row {
		t.Errorf("没滚到那一步，或者被顶上那几行盖着，那句话在 %v，写着 %q", at, d.Texts())
	}
	d.tap(t, "从小鲸转发来：另外酒店要能洗衣服")
	d.Advance(settle)
	if title, _ := d.workHead(); title.Name == survey {
		t.Error("点了来处，支线那一页还盖着")
	}
	said := false
	for _, a := range d.AccessAll() {
		if strings.Contains(a.Name, "另外酒店要能洗衣服") && a.Bounds.Y > theme.BarHeight && a.Bounds.Y < theme.WindowHeight-theme.Composer {
			said = true
		}
	}
	if d.win.Now().Whale != fake.Main || !said {
		t.Errorf("没回到小鲸那里你说它的那一句，写着 %q", d.Texts())
	}
}
