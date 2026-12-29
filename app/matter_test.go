package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// taken 是一头刚用一句话建好、已经给自己起了名字的鲸鱼。
func taken(t testing.TB, o setup) (d *desk, id int64) {
	d = calm(t, o, fake.Main)
	d.press(ui.Cmd, ui.KeyN)
	d.Type("想学会做天然酵种面包")
	d.press(0, ui.KeyEnter)
	all := d.pod()
	id = all[len(all)-1].ID
	d.world.TakeOn(id, "学做面包", "教会我做天然酵种面包")
	d.Advance(time.Second)
	return d, id
}

func (d *desk) whale(id int64) whales.Whale { return d.win.Roster.Peek(id) }

// 鲸鱼给自己起了名字，左栏、胶囊、右栏、输入框一起跟着变，对话里多安静的一行。你正打着的字和光标都不动。
func TestAWhaleNamesItself(t *testing.T) {
	d := calm(t, setup{}, fake.Main)
	d.press(ui.Cmd, ui.KeyN)
	d.Type("想学会做天然酵种面包")
	d.press(0, ui.KeyEnter)
	all := d.pod()
	id := all[len(all)-1].ID
	d.Type("家里只有一个")
	d.world.TakeOn(id, "学做面包", "教会我做天然酵种面包")
	for range 30 {
		d.Frame()
		if _, ok := d.focused(); !ok {
			t.Fatal("改名的时候焦点不见了")
		}
	}
	d.Type("小烤箱")
	if got := d.world.Services().Conversations.Draft(id); got != "家里只有一个小烤箱" {
		t.Errorf("正打着的字变成了 %q", got)
	}
	if d.holds() != "跟学做面包说" || !strings.HasPrefix(d.title(t), "学做面包") {
		t.Errorf("输入框是 %q，胶囊是 %q", d.holds(), d.title(t))
	}
	for _, want := range []string{"代号定为「学做面包」", "目标：教会我做天然酵种面包"} {
		if !d.HasText(want) {
			t.Errorf("对话里没有「%s」：%q", want, d.Texts())
		}
	}
	d.tidy(t)
}

// 那一行上点一下就地改，不开窗口。回车存，改完光标回到输入框。
func TestTheNamingLineIsEditedInPlace(t *testing.T) {
	d, id := taken(t, setup{})
	d.tap(t, "代号定为「学做面包」")
	if d.holds() != "代号" {
		t.Fatalf("焦点在 %q", d.holds())
	}
	d.press(ui.Cmd, ui.KeyA)
	d.Type("酵种")
	d.press(0, ui.KeyTab)
	d.press(ui.Cmd, ui.KeyA)
	d.Type("养一缸酵种")
	d.press(0, ui.KeyEnter)
	if k := d.whale(id); k.Name != "酵种" || k.Duty != "养一缸酵种" {
		t.Errorf("改成了 %+v", k)
	}
	if !d.HasText("代号定为「酵种」") || !d.HasText("目标：养一缸酵种") || d.HasText("代号定为「学做面包」") {
		t.Errorf("那一行写着 %q", d.Texts())
	}
	if d.holds() != "跟酵种说" {
		t.Errorf("改完焦点在 %q", d.holds())
	}
	d.tidy(t)
}

// 窗口再小、字再大，就地改的那张卡片打开时看得见：放得下就露全，放不下先露你要写的那一格。
func TestTheFormOpensInSight(t *testing.T) {
	for _, size := range []float32{0, theme.TextSizes[len(theme.TextSizes)-1]} {
		d, _ := taken(t, setup{w: theme.WindowMinWidth, h: theme.WindowMinHeight, saved: app.Saved{TextSize: size}})
		d.tap(t, "代号定为「学做面包」")
		d.Advance(settle)
		must := "存储"
		if size != 0 {
			must = "代号" // 整张放不下，先露你正写着的那一格
		}
		got, ok := d.starts(must)
		foot, _ := d.starts("跟学做面包说")
		if !ok || got.Bounds.Y < theme.BarHeight || got.Bounds.Y+got.Bounds.H > foot.Bounds.Y {
			t.Errorf("字号 %v，「%s」在 %v，输入框在 %v", size, must, got.Bounds, foot.Bounds)
		}
		if down, ok := d.starts("回到最新"); ok && size == 0 {
			t.Errorf("字号 %v，「回到最新」压在卡片上：%v", size, down.Bounds)
		}
	}
}

// 键盘在就地改的那张卡片里，⌘Return 是存，停在哪一格、哪颗按钮上都一样，旁边等着批准的那件不动。
// 键盘回到输入框，⌘Return 照旧是批准，卡片还开着。两样不会一起发生。
func TestCommandReturnGoesWhereTheKeyboardIs(t *testing.T) {
	start := func() (d *desk, menu *mygo.Menu) {
		world := fake.Empty(func() time.Time { return noon })
		world.TakeOn(fake.Main, "阿鲸", "日常的事不漏")
		d = openWith(t, setup{world: world}, func(w *app.Window) { menu = w.Menu(func(do func()) { do() }) })
		world.Propose() // 批准了就多一头鲸鱼
		d.Advance(time.Second)
		if menu.ItemByID("approve").Accelerator == "" {
			t.Fatal("等着批准一件事，菜单里的「批准」却没有键")
		}
		d.tap(t, "已改名为「阿鲸」")
		d.press(ui.Cmd, ui.KeyA)
		d.Type("小蓝")
		return d, menu
	}
	for tabs, at := range []string{"名字", "目标", "取消", "存储"} {
		d, menu := start()
		for range tabs {
			d.press(0, ui.KeyTab)
		}
		if d.holds() != at {
			t.Fatalf("应当停在「%s」上，在 %q", at, d.holds())
		}
		if got := menu.ItemByID("approve").Accelerator; got != "" || d.command(t, "approve") {
			t.Errorf("停在「%s」上，菜单里的「批准」还占着 %q", at, got)
		}
		d.press(ui.Cmd, ui.KeyEnter)
		if name := d.whale(fake.Main).Name; name != "小蓝" || len(d.pod()) != 1 {
			t.Errorf("停在「%s」上按 ⌘Return，名字是 %q，有 %d 头鲸鱼", at, name, len(d.pod()))
		}
		if d.holds() != "跟小蓝说" || menu.ItemByID("approve").Accelerator == "" {
			t.Errorf("存完以后焦点在 %q，「批准」的键是 %q", d.holds(), menu.ItemByID("approve").Accelerator)
		}
	}
	d, _ := start()
	foot, _ := d.starts("跟阿鲸说")
	d.ClickAt(ui.Point{X: foot.Bounds.X + 5, Y: foot.Bounds.Y + foot.Bounds.H/2})
	d.press(ui.Cmd, ui.KeyEnter)
	if name := d.whale(fake.Main).Name; name != "阿鲸" || len(d.pod()) != 2 {
		t.Errorf("键盘在输入框里按 ⌘Return，名字是 %q，有 %d 头鲸鱼，应当只批准", name, len(d.pod()))
	}
}

// Esc 是不改了，在哪一格、在按钮上按都一样。
func TestEscapeLeavesTheNameAlone(t *testing.T) {
	for tabs := range 4 {
		d, id := taken(t, setup{})
		d.tap(t, "代号定为「学做面包」")
		d.Type("乱写")
		for range tabs {
			d.press(0, ui.KeyTab)
		}
		on := d.holds()
		d.press(0, ui.KeyEscape)
		if k := d.whale(id); k.Name != "学做面包" || !d.HasText("代号定为「学做面包」") || d.holds() != "跟学做面包说" {
			t.Errorf("在「%s」按 Esc 以后叫 %q，焦点在 %q", on, k.Name, d.holds())
		}
	}
}

// 没改成不许显示成改成了：原因写在格子底下，写的字留着，别处还是原来的名字。
func TestANameThatWasRefused(t *testing.T) {
	d, id := taken(t, setup{})
	d.tap(t, "代号定为「学做面包」")
	d.press(ui.Cmd, ui.KeyA)
	d.Type("小鲸")
	d.press(0, ui.KeyEnter)
	if !d.HasText("已经有一个目标用这个代号了") {
		t.Fatalf("没说为什么：%q", d.Texts())
	}
	if d.whale(id).Name != "学做面包" || !strings.HasPrefix(d.title(t), "学做面包") || d.holds() != "代号" {
		t.Errorf("叫 %q，胶囊是 %q，焦点在 %q", d.whale(id).Name, d.title(t), d.holds())
	}
	d.press(ui.Cmd, ui.KeyA)
	d.Type("做面包")
	d.press(0, ui.KeyEnter)
	if d.whale(id).Name != "做面包" {
		t.Errorf("再存一次，叫 %q", d.whale(id).Name)
	}
}

// 你只改了目标，它这时候自己换了名字，存的时候不能把旧名字写回去。
func TestSavingOnlyWhatYouChanged(t *testing.T) {
	d, id := taken(t, setup{})
	d.tap(t, "代号定为「学做面包」")
	if err := d.world.Services().Whales.Rename(id, "欧包"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	d.press(0, ui.KeyTab)
	d.press(ui.Cmd, ui.KeyA)
	d.Type("只做欧包")
	d.press(0, ui.KeyEnter)
	if k := d.whale(id); k.Name != "欧包" || k.Duty != "只做欧包" {
		t.Errorf("存成了 %+v", k)
	}
}

// 后来又改过名，只有最近那一行能改，旧的是历史，写着当时的。
func TestOnlyTheLatestNamingLineIsLive(t *testing.T) {
	d, id := taken(t, setup{})
	d.world.TakeOn(id, "欧包", "")
	d.Advance(time.Second)
	if !d.HasText("代号定为「学做面包」") || !d.HasText("代号改成「欧包」") {
		t.Fatalf("对话里是 %q", d.Texts())
	}
	lines := slices.DeleteFunc(d.AccessAll(), func(a ui.AccessInfo) bool {
		return a.Role != ui.RoleButton || !strings.Contains(a.Name, "代号定为") && !strings.Contains(a.Name, "代号改成")
	})
	if len(lines) != 1 || !strings.HasPrefix(lines[0].Name, "代号改成「欧包」") {
		t.Errorf("能点的是 %+v", lines)
	}
}

// 不用鼠标也改得了：从输入框往回走到那一行，按空格。
func TestTheNamingLineByKeyboard(t *testing.T) {
	d, _ := taken(t, setup{})
	d.UseScreenReader()
	for range 12 {
		d.press(ui.Shift, ui.KeyTab)
		if strings.HasPrefix(d.holds(), "代号定为「学做面包」") {
			d.press(0, ui.KeySpace)
			if d.holds() != "代号" {
				t.Errorf("按空格以后焦点在 %q", d.holds())
			}
			return
		}
	}
	t.Error("键盘走不到那一行")
}

// 编辑鲸鱼那个窗口存不成也留着，代号最宽和引擎一样：打得再多也存不下宽过一行的。
func TestTheEditWindow(t *testing.T) {
	d := calm(t, setup{}, fake.Tokyo)
	d.command(t, "rename")
	d.Advance(time.Second)
	d.press(ui.Cmd, ui.KeyA)
	d.Type("小鲸")
	d.press(0, ui.KeyEnter)
	if !d.HasText("已经有一个目标用这个代号了") || !d.HasText("编辑「东京之行」") {
		t.Fatalf("没存成却关了，或者没说为什么：%q", d.Texts())
	}
	d.press(ui.Cmd, ui.KeyA)
	d.Type(strings.Repeat("长", 60))
	d.press(0, ui.KeyEnter)
	if got := d.whale(fake.Tokyo).Name; got != "东京之行" || !d.HasText("编辑「东京之行」") {
		t.Errorf("存成了 %q，屏幕上是 %q", got, d.Texts())
	}
}

// 鲸鱼后来改的，那一行底下有「改回」，点了回到原来的，那一行写「已改回」。头一次写下的没有「改回」，
// 要改点那一行就地改。后来又改过的改不回，照实说为什么。
func TestAChangeCanBeTakenBackFromItsLine(t *testing.T) {
	d, id := taken(t, setup{})
	if _, ok := d.starts("改回"); ok {
		t.Error("头一次写下的也有「改回」")
	}
	d.world.TakeOn(id, "", "做出一个能拉丝的面包")
	d.Advance(time.Second)
	d.tap(t, "改回")
	if k := d.whale(id); k.Duty != "教会我做天然酵种面包" {
		t.Errorf("改回以后目标是 %q", k.Duty)
	}
	if _, ok := d.starts("改回"); ok || !d.HasText("已改回") {
		t.Errorf("改回以后那一行写着 %q", d.Texts())
	}

	d.world.TakeOn(id, "", "一周烤两次")
	d.Advance(time.Second)
	d.tap(t, "目标：一周烤两次")
	d.press(0, ui.KeyTab)
	d.press(ui.Cmd, ui.KeyA)
	d.Type("一周烤三次")
	d.press(0, ui.KeyEnter)
	d.tap(t, "改回")
	if k := d.whale(id); k.Duty != "一周烤三次" || !d.HasText("后来又改过") {
		t.Errorf("后来又改过的改成了 %q，说的是 %q", k.Duty, d.Texts())
	}
	d.tidy(t)
}

// 鲸鱼补上了目标怎么才算，对话里一行写它补了什么。右栏目标底下收着「怎么才算」，点开是哪一种、怎么算成，
// 没有数字和进度条。没人说过的，那一段不出现。
func TestHowAGoalCountsIsShownQuietly(t *testing.T) {
	d, id := taken(t, setup{})
	if _, ok := d.starts("怎么才算"); ok {
		t.Error("没人说过怎么才算，右栏也有那一段")
	}
	d.world.Counts(id, whales.Proven, "烤出一个切开有大孔的面包")
	d.Advance(time.Second)
	for _, want := range []string{"怎么才算：有证据才算", "怎么算成：烤出一个切开有大孔的面包"} {
		if !d.HasText(want) {
			t.Errorf("对话里没有「%s」：%q", want, d.Texts())
		}
	}
	for _, a := range d.AccessAll() {
		if a.Name == "怎么才算" && a.Role == ui.RoleButton {
			d.ClickAt(center(a.Bounds))
		}
	}
	d.Advance(time.Second)
	for _, want := range []string{"有证据才算", "怎么算成：烤出一个切开有大孔的面包"} {
		if !d.HasText(want) {
			t.Errorf("右栏没有「%s」", want)
		}
	}
	for _, no := range []string{"%", "进度"} {
		if d.HasText(no) {
			t.Errorf("右栏写着「%s」", no)
		}
	}
	d.tidy(t)
}

// 鲸鱼说做成了，卡片上是它说的、证据、核对的结果。点了「做成了」才记下，接着归档。快捷键批不了这张，
// 拒绝的快捷键照常。
func TestShortcutsCannotSayItIsDone(t *testing.T) {
	d := calm(t, setup{}, fake.Tokyo)
	d.world.ClaimDone(fake.Tokyo, "机票和酒店都订好了", true, approvals.Proof{What: "行程.md", Passed: true}, approvals.Proof{What: "https://example.com", Why: "链接只能看，核对不了"})
	d.Advance(time.Second)
	for _, want := range []string{"它说做成了：三月底去东京五天", "机票和酒店都订好了", "行程.md", "说这话之前，它读过网页或文件。"} {
		if !d.HasText(want) {
			t.Errorf("卡片上没有「%s」：%q", want, d.Texts())
		}
	}
	d.press(ui.Cmd, ui.KeyEnter)
	d.Advance(time.Second)
	if k := d.whale(fake.Tokyo); !k.Reached.IsZero() || k.Archived {
		t.Fatalf("⌘Return 说了做成了：%+v", k)
	}
	d.tap(t, "做成了")
	if k := d.whale(fake.Tokyo); k.Reached.IsZero() || !k.Archived {
		t.Errorf("点了「做成了」：%+v", k)
	}
	d.tidy(t)
}

// 卡住的卡片没有按钮，快捷键碰不到。你回一句它就收成「接着做了」。
func TestAStuckCardWaitsForYourWords(t *testing.T) {
	d := calm(t, setup{}, fake.Tokyo)
	d.world.Stuck(fake.Tokyo, "订酒店", "你的护照号", false, true)
	d.Advance(time.Second)
	for _, want := range []string{"卡住了：订酒店", "要你给：你的护照号", "回一句或把文件拖进来，它就接着做。", "说这话之前，它读过网页或文件。"} {
		if !d.HasText(want) {
			t.Errorf("卡片上没有「%s」：%q", want, d.Texts())
		}
	}
	for _, k := range []ui.Key{ui.KeyEnter, ui.KeyBackspace} {
		d.press(ui.Cmd, k)
		d.Advance(time.Second)
	}
	if !d.HasText("卡住了：订酒店") || d.HasText("接着做了") {
		t.Fatalf("快捷键碰了卡住的卡片：%q", d.Texts())
	}
	d.Type("护照号是 E12345678")
	d.Key(0, ui.KeyEnter)
	d.Advance(time.Second)
	if !d.HasText("接着做了") || d.HasText("回一句或把文件拖进来，它就接着做。") {
		t.Errorf("回了一句，卡片还开着：%q", d.Texts())
	}
	d.tidy(t)
}

// 编辑窗口分两组：上面是这头鲸鱼的名字，隔开一段，下面是目标那一句和它怎么才算。怎么才算不再收进「更多」，
// 挑了哪一种，底下才多一格写那一种的样子，空着时框里写着要填什么。小鲸的目标一直守着，没有怎么才算。
func TestHowAGoalCountsIsEdited(t *testing.T) {
	d := calm(t, setup{}, fake.Release)
	d.command(t, "rename")
	d.Advance(time.Second)
	if _, ok := d.AccessByRole(ui.RoleButton, "更多"); ok {
		t.Error("怎么才算还收在「更多」里")
	}
	name, _ := d.AccessByRole(ui.RoleTextField, "代号")
	goal, _ := d.AccessByRole(ui.RoleTextField, "目标")
	counts, ok := d.starts("怎么才算，没定")
	if !ok {
		t.Fatalf("目标底下没有怎么才算：%q", d.Texts())
	}
	if apart, close := goal.Bounds.Y-(name.Bounds.Y+name.Bounds.H), counts.Bounds.Y-(goal.Bounds.Y+goal.Bounds.H); !(counts.Bounds.Y > goal.Bounds.Y && apart > close) {
		t.Errorf("名字和目标之间 %v，目标和怎么才算之间 %v：目标那一组没和名字分开", apart, close)
	}
	for _, no := range []string{"做成是什么样", "什么证据算做成", "守住是什么样"} {
		if _, ok := d.AccessByRole(ui.RoleTextField, no); ok {
			t.Errorf("还没定是哪一种，就有了「%s」那一格", no)
		}
	}
	for _, c := range []struct{ pick, field string }{{"一直守着", "守住是什么样"}, {"有证据才算", "什么证据算做成"}, {"你说成了才算", "做成是什么样"}} {
		d.tap(t, "怎么才算")
		if err := d.ChooseMenuItem(c.pick); err != nil {
			t.Fatal(err)
		}
		d.Advance(time.Second)
		area, ok := d.AccessByRole(ui.RoleTextField, c.field)
		if !ok {
			t.Fatalf("挑了「%s」，底下没有「%s」那一格：%q", c.pick, c.field, d.Texts())
		}
		if !d.HasText(c.field) {
			t.Errorf("「%s」空着，框里没写要填什么", c.field)
		}
		if area.Bounds.X < goal.Bounds.X-1 || area.Bounds.Y < counts.Bounds.Y {
			t.Errorf("「%s」不在怎么才算底下、和目标那一格对齐", c.field)
		}
	}
	area, _ := d.AccessByRole(ui.RoleTextField, "做成是什么样")
	d.ClickAt(center(area.Bounds))
	d.Type("安装包传上去，你看过发版页")
	d.tap(t, "存储")
	d.Advance(time.Second)
	if k := d.whale(fake.Release); k.Kind != whales.YouSay || k.DoneWhen != "安装包传上去，你看过发版页" {
		t.Errorf("存好以后：%+v", k)
	}
	d.press(ui.Cmd, ui.Key1)
	d.command(t, "rename")
	d.Advance(time.Second)
	if _, ok := d.starts("怎么才算"); ok {
		t.Error("小鲸的编辑窗口里有怎么才算")
	}
	d.tidy(t)
}

// 编辑窗口不碰鼠标走得完：Tab 从名字走到目标、怎么才算、底下那一格，再到取消和存储。Esc 关掉不存。
func TestTheEditWindowByKeyboard(t *testing.T) {
	d := calm(t, setup{}, fake.Accounts)
	d.world.Counts(fake.Accounts, whales.Kept, "")
	d.Advance(time.Second)
	d.UseScreenReader()
	d.command(t, "rename")
	d.Advance(time.Second)
	var got []string
	for range 6 {
		got = append(got, d.holds())
		d.press(0, ui.KeyTab)
	}
	want := []string{"代号", "目标", "怎么才算，一直守着", "守住是什么样", "取消", "存储"}
	if !slices.Equal(got, want) {
		t.Errorf("Tab 走过 %q，应当是 %q", got, want)
	}
	d.press(0, ui.KeyEscape)
	d.Advance(time.Second)
	if d.HasText("编辑「每月对账」") {
		t.Error("Esc 没关掉")
	}
}

// 代号最宽是左栏的一行：十个汉字放得下，第十一个一打进去，底下当场说为什么，存不了。删回十个就又能存。
// 小鲸那一格叫「名字」，别的鲸鱼的叫「代号」。
func TestACodenameFitsOneLineOfTheSidebar(t *testing.T) {
	d := calm(t, setup{}, fake.Accounts)
	d.command(t, "rename")
	d.Advance(time.Second)
	field, ok := d.AccessByRole(ui.RoleTextField, "代号")
	if !ok || !field.Focused {
		t.Fatalf("光标不在代号那一格：%q", d.holds())
	}
	d.press(ui.Cmd, ui.KeyA)
	d.Type(strings.Repeat("账", 11))
	d.Advance(time.Second)
	save, _ := d.AccessByRole(ui.RoleButton, "存储")
	if !d.HasText("太长了，最多 10 个汉字或 20 个字母") || !save.Disabled {
		t.Errorf("十一个汉字：存储能按 %v，屏幕上是 %q", !save.Disabled, d.Texts())
	}
	d.press(0, ui.KeyEnter)
	if d.whale(fake.Accounts).Name == strings.Repeat("账", 11) {
		t.Fatal("回车把放不下的代号存下了")
	}
	d.press(0, ui.KeyBackspace)
	d.Advance(time.Second)
	if d.HasText("太长了，最多 10 个汉字或 20 个字母") {
		t.Error("删回十个，那句还在")
	}
	d.press(0, ui.KeyEnter)
	d.Advance(time.Second)
	if got := d.whale(fake.Accounts).Name; got != strings.Repeat("账", 10) {
		t.Errorf("存成了 %q", got)
	}
	d.command(t, "rename")
	d.Advance(time.Second)
	if _, ok := d.AccessByRole(ui.RoleTextField, "名字"); ok {
		t.Error("别的鲸鱼也有名字那一格")
	}
	d.press(0, ui.KeyEscape)
	d.Advance(time.Second)
	d.win.Go(fake.Main)
	d.Advance(time.Second)
	d.command(t, "rename")
	d.Advance(time.Second)
	if _, ok := d.AccessByRole(ui.RoleTextField, "名字"); !ok {
		t.Errorf("小鲸那一格不叫名字：%q", d.holds())
	}
}
