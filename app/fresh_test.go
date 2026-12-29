package app_test

import (
	"slices"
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
	"github.com/liustack/mywhale/theme"
)

const (
	asks = "你的目标是什么？"
	hint = "说说是什么事"
)

func (d *desk) pod() []whales.Whale { return d.world.Services().Whales.Whales() }

// blank 报告眼前是不是那张空白页，光标在输入框里。
func (d *desk) blank(t testing.TB) {
	t.Helper()
	if !d.HasText(asks) || d.holds() != hint {
		t.Fatalf("应当在空白页，光标在输入框里。焦点在 %q，窗口里是 %q", d.holds(), d.Texts())
	}
}

// 加号、Cmd+N、菜单都到同一张空白页，不弹窗，也不先建什么。发出第一句，鲸鱼才有。
func TestANewWhaleBeginsWithASentence(t *testing.T) {
	for name, start := range map[string]func(d *desk){
		"快捷键": func(d *desk) { d.press(ui.Cmd, ui.KeyN) },
		"加号":  func(d *desk) { d.tap(t, "新目标") },
		"菜单":  func(d *desk) { d.command(t, "new"); d.Advance(time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			d := open(t, setup{})
			was := d.pod()
			start(d)
			d.blank(t)
			d.Type("给爸妈挑一台洗衣机")
			d.Advance(time.Second)
			if len(d.pod()) != len(was) {
				t.Fatal("还没发就建出来了")
			}
			d.press(0, ui.KeyEnter)
			now := d.pod()
			if len(now) != len(was)+1 || d.HasText(asks) {
				t.Fatalf("发出去以后有 %d 头，窗口里是 %q", len(now), d.Texts())
			}
			made := now[len(now)-1]
			if got := d.title(t); !strings.HasPrefix(got, made.Name) {
				t.Errorf("应当在它的对话里，在 %q", got)
			}
			if es := d.world.Services().Conversations.Entries(made.ID, 0, 9); len(es) == 0 || es[0].Text != "给爸妈挑一台洗衣机" {
				t.Errorf("它的对话里是 %+v", es)
			}
			d.Type("要能塞进阳台")
			if got := d.world.Services().Conversations.Draft(made.ID); got != "要能塞进阳台" {
				t.Errorf("接着打的字去了别处，草稿是 %q", got)
			}
			d.press(ui.Cmd, ui.KeyN)
			d.blank(t)
			if d.HasText("给爸妈挑一台洗衣机") && d.win.Now().Fresh != "" {
				t.Error("发过的话又在空白页上")
			}
			d.tidy(t)
		})
	}
}

// 没发就走开，左栏不多一头。写了一半的回来还在，关了应用再开也在。
func TestLeavingTheBlankPageMakesNothing(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}})
	n := len(d.pod())
	d.press(ui.Cmd, ui.KeyN)
	d.Type("学做")
	d.press(0, ui.KeyEscape)
	if got := d.title(t); !strings.HasPrefix(got, "东京之行") {
		t.Errorf("Esc 应当回到来的地方，在 %q", got)
	}
	d.press(ui.Cmd, ui.KeyN)
	d.Type("面包")
	d.press(ui.Cmd, ui.Key1)
	if len(d.pod()) != n {
		t.Fatal("没发也建出来了")
	}
	saved := d.win.Now()
	if saved.Whale != fake.Main {
		t.Errorf("存着的是第 %d 头", saved.Whale)
	}
	d = open(t, setup{saved: saved})
	d.press(ui.Cmd, ui.KeyN)
	d.press(0, ui.KeyEnter)
	if all := d.pod(); len(all) != n+1 || all[n].Last != "学做面包" {
		t.Errorf("写了一半的没留住，最后一头是 %+v", all[len(all)-1])
	}
}

// 没建成，话还在输入框里，说清为什么。再发一次只有一头。
func TestASentenceThatDidNotGoOutStays(t *testing.T) {
	d := open(t, setup{})
	n := len(d.pod())
	d.press(ui.Cmd, ui.KeyN)
	d.Type("学做面包")
	d.world.RefuseNext()
	d.press(0, ui.KeyEnter)
	if len(d.pod()) != n || !d.HasText("没发出去") {
		t.Fatalf("没建成应当说出来：%q", d.Texts())
	}
	d.blank(t)
	d.press(0, ui.KeyEnter)
	if all := d.pod(); len(all) != n+1 || all[n].Last != "学做面包" {
		t.Errorf("再发一次，有 %d 头，原来 %d 头", len(all), n)
	}
}

// 三句示例点一下写进输入框，不替你发。
func TestTheExamplesFillTheField(t *testing.T) {
	d := open(t, setup{})
	n := len(d.pod())
	d.press(ui.Cmd, ui.KeyN)
	for _, say := range whales.Starters() {
		d.tap(t, say)
		if got := d.win.Now().Fresh; got != say || d.holds() != hint {
			t.Errorf("输入框里是 %q，焦点在 %q", got, d.holds())
		}
	}
	if len(d.pod()) != n {
		t.Error("点一下就发出去了")
	}
}

// 空白页上没有哪头鲸鱼：左栏没有选中的，顶上没有胶囊，右栏收着，和鲸鱼有关的命令都按不动。
func TestTheBlankPageIsNobodys(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyN)
	for _, a := range d.AccessAll() {
		if a.Selected {
			t.Errorf("「%s」是选中的", a.Name)
		}
		if a.Bounds.Y < theme.BarHeight && a.Bounds.X > theme.SidebarWidth && a.Bounds.W > 0 && strings.HasPrefix(a.Name, "小鲸") {
			t.Errorf("顶上还有「%s」", a.Name)
		}
	}
	if d.HasText("记忆") {
		t.Error("右栏还开着")
	}
	for _, id := range []string{"rename", "delete", "routine", "right", "stop", "find"} {
		if d.command(t, id) {
			t.Errorf("%s 还能用", id)
		}
	}
	d.PickFile(t)
}

// PickFile 在空白页上加一个文件再发，鲸鱼收到的话里有它。
func (d *desk) PickFile(t *testing.T) {
	t.Helper()
	d.win.PickFiles = func() []string { return []string{"fresh_test.go"} }
	if !d.command(t, "attach") {
		t.Fatal("空白页上加不了文件")
	}
	for range 100 {
		d.Advance(20 * time.Millisecond)
		if d.HasText("fresh_test.go") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	d.press(0, ui.KeyEnter)
	all := d.pod()
	if es := d.world.Services().Conversations.Entries(all[len(all)-1].ID, 0, 9); len(es) == 0 || len(es[0].Attachments) != 1 {
		t.Errorf("它收到的是 %+v", es)
	}
}

// 刚建的要等几秒才接得上，对话里、左栏里都说着在等什么。
func TestWaitingForItToSettle(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyN)
	d.Type("学做面包")
	d.press(0, ui.KeyEnter)
	d.Advance(time.Second)
	wait := locales.OneThingWaitJoining()
	n := 0
	for _, text := range d.Texts() {
		if text == wait {
			n++
		}
	}
	if n != 3 { // 左栏那一行，胶囊，和那句话底下
		t.Errorf("「%s」有 %d 处：%q", wait, n, d.Texts())
	}
	d.step(200)
	d.Advance(time.Second)
	if d.HasText(wait) {
		t.Error("接上了还在说等")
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
			if d.HasText(asks) || d.HasText("需要你的") && d.HasText("都办完了") {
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

// 没装 DeepSeek Harness 是唯一挡在前面的一步，装好了就在小鲸的对话里。空白页也让开它，写了一半的还在。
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
	d.press(ui.Cmd, ui.KeyN)
	d.Type("学做")
	world.SetProblem(health.Missing)
	d.Advance(time.Second)
	if d.HasText(asks) {
		t.Error("空白页盖住了要先装的东西")
	}
	world.SetProblem(health.None)
	d.Advance(time.Second)
	d.blank(t)
	if d.win.Now().Fresh != "学做" {
		t.Errorf("写了一半的没了，剩 %q", d.win.Now().Fresh)
	}
}

// 不用鼠标也走得通：示例能用 Tab 走到，按空格写进去。
func TestTheBlankPageByKeyboard(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyN)
	d.UseScreenReader()
	said := whales.Starters()
	for range 40 {
		d.press(ui.Shift, ui.KeyTab)
		if slices.Contains(said, d.holds()) {
			want := d.holds()
			d.press(0, ui.KeySpace)
			if d.win.Now().Fresh != want {
				t.Errorf("输入框里是 %q", d.win.Now().Fresh)
			}
			return
		}
	}
	t.Error("示例用键盘走不到")
}

// 提议的那一回合你给了小鲸文件的，同意以后跟着开头一起到新鲸鱼那里，它对话里那一行底下就是它们。
func TestFilesGoAlongToANewWhale(t *testing.T) {
	d := open(t, setup{world: fake.Empty(func() time.Time { return noon })})
	d.world.Propose(chat.Attachment{Name: "配方.pdf", Path: "/Users/me/文稿/配方.pdf", Size: 2048})
	d.Advance(time.Second)
	d.tap(t, "批准")
	d.Advance(time.Second)
	if got := d.title(t); !strings.HasPrefix(got, "学做面包") {
		t.Fatalf("应当在新鲸鱼那里，在 %q", got)
	}
	if !d.HasText("配方.pdf") {
		t.Errorf("跟过去的文件没画出来：%q", d.Texts())
	}
}

// 小鲸提议把一件事交给一头新鲸鱼。同意了它就开工：小鲸写的开头交到它的对话里，写明是小鲸写的，
// 不算你说的，输入框里什么都没留。在对话里同意的，人跟过去看它开工。在「需要你的」里同意的，人还在这一页。
// 在对话里点、按快捷键、在「需要你的」里点，都一样开工。
func TestAgreeingToANewWhaleSetsItGoing(t *testing.T) {
	const said = "想学会做天然酵种面包，从养酵种开始，家里只有一个小烤箱"
	for name, c := range map[string]struct {
		agree func(t *testing.T, d *desk)
		stay  bool
	}{
		"对话里":  {func(t *testing.T, d *desk) { d.tap(t, "批准") }, false},
		"快捷键":  {func(t *testing.T, d *desk) { d.press(ui.Cmd, ui.KeyEnter) }, false},
		"需要你的": {func(t *testing.T, d *desk) { d.press(ui.Cmd|ui.Shift, ui.KeyI); d.tap(t, "批准") }, true},
	} {
		t.Run(name, func(t *testing.T) {
			d := open(t, setup{world: fake.Empty(func() time.Time { return noon })})
			d.world.Propose()
			d.Advance(time.Second)
			if !d.HasText("把这件事交给一头新鲸鱼：学做面包") {
				t.Fatalf("没有提议的卡片：%q", d.Texts())
			}
			c.agree(t, d)
			d.Advance(time.Second)
			all := d.pod()
			made := all[len(all)-1].ID
			if got := d.world.Services().Conversations.Draft(made); got != "" {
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
			if c.stay {
				if !d.onInbox() {
					t.Errorf("在「需要你的」里同意的，离开了那一页，在 %q", d.title(t))
				}
				return
			}
			if got := d.title(t); !strings.HasPrefix(got, "学做面包") {
				t.Fatalf("应当在新鲸鱼那里，在 %q", got)
			}
			for _, w := range []string{"小鲸替你写的开头", said} {
				if !d.HasText(w) {
					t.Errorf("新鲸鱼那里没写「%s」：%q", w, d.Texts())
				}
			}
			if d.HasText(whales.Starters()[0]) {
				t.Error("已经开工了，还给示例")
			}
			d.tidy(t)
		})
	}
}

// 不同意就留在原处，什么都没多。
func TestDecliningANewWhaleChangesNothing(t *testing.T) {
	d := open(t, setup{world: fake.Empty(func() time.Time { return noon })})
	d.world.Propose()
	d.Advance(time.Second)
	d.tap(t, "拒绝")
	if got := d.title(t); !strings.HasPrefix(got, "小鲸") || len(d.pod()) != 1 {
		t.Errorf("在 %q，有 %d 头", got, len(d.pod()))
	}
}
