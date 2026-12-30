package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

const asks = "你的目标是什么？"

func (d *desk) pod() []whales.Whale { return d.world.Services().Whales.Whales() }

// made 是照小鲸的提议建好的「学做面包」，人在它那里。
func (d *desk) made() int64 {
	id := d.world.Goal()
	d.Advance(600 * time.Millisecond)
	d.win.Go(id)
	d.Advance(600 * time.Millisecond)
	return id
}

// value 是卡片上那一格眼下写着什么。
func (d *desk) value(t testing.TB, name string) string {
	t.Helper()
	a, ok := d.AccessByRole(ui.RoleTextField, name)
	if !ok {
		t.Fatalf("没有「%s」那一格：%q", name, d.Texts())
	}
	return a.Value
}

// 加号、Cmd+N、菜单都到小鲸那里，输入框前面挂着「新目标」，光标在输入框里。说一句发出去，新目标的卡片当场就在，
// 小鲸接着写上代号和目标。按「创建」就有了，人还在小鲸这里，左栏多了它那一行。
func TestANewGoalOpensAtLittleWhale(t *testing.T) {
	for name, start := range map[string]func(d *desk){
		"快捷键": func(d *desk) { d.press(ui.Cmd, ui.KeyN) },
		"左栏":  func(d *desk) { d.tap(t, "新目标") },
		"菜单":  func(d *desk) { d.command(t, "new"); d.Advance(time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}})
			was := len(d.pod())
			start(d)
			if got := d.title(t); !strings.HasPrefix(got, "小鲸") {
				t.Fatalf("应当在小鲸那里，在 %q", got)
			}
			if d.holds() != asks {
				t.Fatalf("光标不在挂着「新目标」的输入框里，在 %q", d.holds())
			}
			d.Type("想学会做天然酵种面包")
			d.press(0, ui.KeyEnter)
			if a, ok := d.AccessByRole(ui.RoleTextField, "代号"); !ok || a.Value != "" || a.Placeholder != "正在写…" {
				t.Errorf("卡片不是当场就在、等小鲸写：%+v %q", a, d.Texts())
			}
			if d.holds() == asks {
				t.Error("发出去了，「新目标」还挂在输入框上")
			}
			d.step(60)
			d.Advance(time.Second)
			if got := d.value(t, "代号"); got != "学做面包" {
				t.Fatalf("小鲸写上的代号是 %q：%q", got, d.Texts())
			}
			if got := d.value(t, "目标"); got != "教会我做天然酵种面包" {
				t.Errorf("小鲸写上的目标是 %q", got)
			}
			d.tap(t, "创建")
			all := d.pod()
			if len(all) != was+1 || all[len(all)-1].Name != "学做面包" {
				t.Fatalf("创建以后是 %+v", all)
			}
			if got := d.title(t); !strings.HasPrefix(got, "小鲸") {
				t.Errorf("创建以后应当还在小鲸这里，在 %q", got)
			}
			if got := d.win.Roster.Lit.Peek(); got != all[len(all)-1].ID {
				t.Errorf("左栏里亮的是 %d，不是新的那一行", got)
			}
			d.Advance(time.Second)
			if got := d.win.Roster.Lit.Peek(); got != 0 {
				t.Errorf("新的那一行一直亮着：%d", got)
			}
			d.tidy(t)
		})
	}
}

// 小鲸还在写卡片时，没有什么在等你：左栏、胶囊、「需要你的」都不说。写好了才算等你，说的是「等你创建」。
// 建好以后对话里那一行说「已创建」和代号，和按钮对得上。
func TestABlankCardIsNotWaitingForYou(t *testing.T) {
	d := open(t, setup{world: fake.Empty(func() time.Time { return noon })})
	was := len(d.world.Services().Pending.Items())
	d.press(ui.Cmd, ui.KeyN)
	d.Type("想学会做天然酵种面包")
	d.press(0, ui.KeyEnter)
	d.Advance(100 * time.Millisecond)
	row := func() string { return d.win.Roster.Describe(d.whale(fake.Main)) }
	if got := row(); strings.Contains(got, "等你") || len(d.world.Services().Pending.Items()) != was || strings.Contains(d.title(t), "等你") {
		t.Errorf("还在写，左栏写着 %q，胶囊是 %q，「需要你的」有 %d 件", row(), d.title(t), len(d.world.Services().Pending.Items()))
	}
	d.step(60)
	d.Advance(time.Second)
	if got := row(); !strings.Contains(got, "等你创建：学做面包") || len(d.world.Services().Pending.Items()) != was+1 {
		t.Errorf("写好了，左栏写着 %q，「需要你的」有 %d 件", got, len(d.world.Services().Pending.Items()))
	}
	d.tap(t, "创建")
	d.Advance(time.Second)
	if !d.HasText("已创建") || !d.HasText("学做面包") || d.HasText("已批准") {
		t.Errorf("建好以后对话里是 %q", d.Texts())
	}
}

// 卡片上的代号和目标你都能改，建出来的是你写的。代号宽过左栏的一行，当场说，建不了。
func TestTheNewGoalIsWhatYouWrite(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyN)
	d.Type("想学会做天然酵种面包")
	d.press(0, ui.KeyEnter)
	d.step(60)
	d.Advance(time.Second)
	field, _ := d.AccessByRole(ui.RoleTextField, "代号")
	d.ClickAt(center(field.Bounds))
	d.Key(ui.Cmd, ui.KeyA)
	d.Type(strings.Repeat("面", 11))
	d.Advance(time.Second)
	if !d.HasText("太长了，最多 10 个汉字或 20 个字母") {
		t.Errorf("太宽的代号没当场说：%q", d.Texts())
	}
	if b, ok := d.AccessByRole(ui.RoleButton, "创建"); !ok || !b.Disabled {
		t.Error("太宽的代号还能建")
	}
	d.Key(ui.Cmd, ui.KeyA)
	d.Type("面包")
	d.Advance(time.Second)
	d.tap(t, "创建")
	d.Advance(time.Second)
	all := d.pod()
	if got := all[len(all)-1]; got.Name != "面包" || got.Duty != "教会我做天然酵种面包" {
		t.Errorf("建出来的是 %+v", got)
	}
}

// 「新目标」能从输入框上拿掉，那句话就是平常说给小鲸的。熟手也可以在开头打 /新目标，不用按钮。
func TestTheNewGoalTokenComesAndGoes(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyN)
	d.tap(t, "移除 新目标")
	if d.holds() == asks {
		t.Fatal("拿掉了「新目标」，输入框还在问目标")
	}
	d.Type("今天天气怎么样")
	d.press(0, ui.KeyEnter)
	d.step(60)
	if _, ok := d.AccessByRole(ui.RoleTextField, "代号"); ok {
		t.Error("平常的一句话也开出了新目标")
	}
	d.Type("/新目标 想学会做天然酵种面包")
	d.press(0, ui.KeyEnter)
	if _, ok := d.AccessByRole(ui.RoleTextField, "代号"); !ok {
		t.Errorf("打 /新目标 没开出新目标：%q", d.Texts())
	}
	if d.HasText("/新目标 想学会做天然酵种面包") {
		t.Error("/新目标 留在了说的话里")
	}
}

// 拒绝就什么都不建，人还在小鲸这里。
func TestDiscardingANewGoalMakesNothing(t *testing.T) {
	d := open(t, setup{})
	was := len(d.pod())
	d.press(ui.Cmd, ui.KeyN)
	d.Type("想学会做天然酵种面包")
	d.press(0, ui.KeyEnter)
	d.tap(t, "不建了")
	d.step(60)
	if got := d.title(t); !strings.HasPrefix(got, "小鲸") || len(d.pod()) != was {
		t.Errorf("在 %q，有 %d 头", got, len(d.pod()))
	}
	if _, ok := d.AccessByRole(ui.RoleTextField, "代号"); ok {
		t.Error("不建了，卡片还开着")
	}
}

// 头一次打开直接就在小鲸的对话里，不问名字，打字就能说。引擎晚一步才建好它，也一样。
func TestFirstLaunchLandsInTheChat(t *testing.T) {
	for _, late := range []bool{false, true} {
		make := fake.Empty
		if late {
			make = fake.Nobody
		}
		world := make(func() time.Time { return noon })
		d := open(t, setup{world: world})
		if late {
			if d.HasText("需要你的") && d.HasText("都办完了") {
				t.Errorf("还没有鲸鱼时露出了别的页：%q", d.Texts())
			}
			world.Hatch()
			d.Advance(time.Second)
		}
		if got := d.title(t); !strings.HasPrefix(got, "小鲸") {
			t.Fatalf("应当在小鲸的对话里，在 %q", got)
		}
		if !d.HasText(locales.OneThingFirstGoal()) || !d.HasText(whales.Starters()[0]) {
			t.Errorf("小鲸的空对话里是 %q", d.Texts())
		}
		d.Type("你好")
		d.press(0, ui.KeyEnter)
		if !d.HasText("你好") {
			t.Error("打了字却没说出去")
		}
		d.tidy(t)
	}
}

// 没装 DeepSeek Harness 是唯一挡在前面的一步，装好了就在小鲸的对话里。
func TestWhatIsMissingComesFirst(t *testing.T) {
	world := fake.Empty(func() time.Time { return noon })
	world.SetProblem(health.Missing)
	d := open(t, setup{world: world})
	if !d.HasText("先装 DeepSeek Harness") {
		t.Fatalf("没说要先装什么：%q", d.Texts())
	}
	world.SetProblem(health.None)
	d.Advance(time.Second)
	if got := d.title(t); !strings.HasPrefix(got, "小鲸") {
		t.Fatalf("装好以后应当在小鲸的对话里，在 %q", got)
	}
}

// 小鲸自己提议的新目标，卡片一样。同意了它就开工：小鲸写的开头交到它的对话里，写明是小鲸写的，
// 不算你说的，输入框里什么都没留。人还在原来那一页，新目标的头一回在它自己的对话里说。
// 在对话里点、按快捷键、在「需要你的」里点，都一样开工。
func TestAgreeingToANewGoalSetsItGoing(t *testing.T) {
	const said = "想学会做天然酵种面包，从养酵种开始，家里只有一个小烤箱"
	for name, c := range map[string]struct {
		agree func(t *testing.T, d *desk)
		inbox bool
	}{
		"对话里":  {func(t *testing.T, d *desk) { d.tap(t, "创建") }, false},
		"快捷键":  {func(t *testing.T, d *desk) { d.press(ui.Cmd, ui.KeyEnter) }, false},
		"需要你的": {func(t *testing.T, d *desk) { d.press(ui.Cmd|ui.Shift, ui.KeyI); d.tap(t, "创建") }, true},
	} {
		t.Run(name, func(t *testing.T) {
			d := open(t, setup{world: fake.Empty(func() time.Time { return noon })})
			d.world.Propose()
			d.Advance(time.Second)
			if got := d.value(t, "代号"); got != "学做面包" {
				t.Fatalf("没有提议的卡片，代号是 %q：%q", got, d.Texts())
			}
			c.agree(t, d)
			d.Advance(time.Second)
			all := d.pod()
			made := all[len(all)-1].ID
			if got := d.world.Services().Conversations.Draft(made).Text; got != "" {
				t.Errorf("开工了，输入框里还有 %q", got)
			}
			opened := false
			for _, e := range d.world.Services().Conversations.Entries(made, 0, 9) {
				if e.Kind == chat.User {
					t.Errorf("小鲸写的开头成了你说的话：%+v", e)
				}
				opened = opened || e.Handover != nil && e.Handover.Opening && e.Handover.What == said
			}
			if !opened {
				t.Error("新鲸鱼的对话里没有小鲸写的开头")
			}
			switch {
			case c.inbox && !d.onInbox():
				t.Errorf("在「需要你的」里同意的，离开了那一页，在 %q", d.title(t))
			case !c.inbox && !strings.HasPrefix(d.title(t), "小鲸"):
				t.Errorf("同意以后应当还在小鲸这里，在 %q", d.title(t))
			}
			d.tidy(t)
		})
	}
}

// 小鲸提议的，不建也就留在原处，什么都没多。
func TestDecliningANewGoalChangesNothing(t *testing.T) {
	d := open(t, setup{world: fake.Empty(func() time.Time { return noon })})
	d.world.Propose()
	d.Advance(time.Second)
	d.tap(t, "不建了")
	if got := d.title(t); !strings.HasPrefix(got, "小鲸") || len(d.pod()) != 1 {
		t.Errorf("在 %q，有 %d 头", got, len(d.pod()))
	}
}

// 提议的那一回合你给了小鲸文件的，建好以后跟着开头一起到新鲸鱼那里，它对话里那一行底下就是它们。
func TestFilesGoAlongToANewWhale(t *testing.T) {
	d := open(t, setup{world: fake.Empty(func() time.Time { return noon })})
	d.world.Propose(chat.Attachment{Name: "配方.pdf", Path: "/Users/me/文稿/配方.pdf", Size: 2048})
	d.Advance(time.Second)
	d.tap(t, "创建")
	d.Advance(time.Second)
	all := d.pod()
	d.win.Go(all[len(all)-1].ID)
	d.Advance(time.Second)
	if !d.HasText("配方.pdf") {
		t.Errorf("跟过去的文件没画出来：%q", d.Texts())
	}
}
