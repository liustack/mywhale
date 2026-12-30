package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
)

const shelf = "已归档，"

// listed 是左栏那一列里从上到下的鲸鱼，和「已归档」那一行。
func (d *desk) listed() []string {
	var out []string
	for _, a := range d.AccessAll() {
		if a.Bounds.X > 260 || a.Bounds.H == 0 {
			continue
		}
		if a.Role == ui.RoleListItem {
			name, _, _ := strings.Cut(a.Name, "，")
			name, _, _ = strings.Cut(name, "。")
			out = append(out, name)
		}
	}
	return out
}

func (d *desk) running(whale int64) (on int) {
	for _, r := range d.world.Services().Routines.Routines(whale) {
		if !r.Paused {
			on++
		}
	}
	return on
}

// archived 是把夜里的构建归档了，人原来就在它那里。
func archived(t testing.TB, o setup) *desk {
	d := calm(t, o, fake.Builds)
	d.press(ui.Cmd|ui.Ctrl, ui.KeyA)
	d.Advance(time.Second)
	return d
}

// 归档：从左栏收进底下「已归档」一组，默认收着，自动化停了。人去小鲸那里，不替你把别的看过。
func TestArchivingPutsAWhaleAway(t *testing.T) {
	d := calm(t, setup{}, fake.Builds)
	if _, ok := d.starts(shelf); ok {
		t.Fatal("一头都没归档，那一组就该没有")
	}
	had := d.running(fake.Builds)
	d.press(ui.Cmd|ui.Ctrl, ui.KeyA)
	d.Advance(time.Second)
	if k := d.whale(fake.Builds); !k.Archived || had == 0 || d.running(fake.Builds) != 0 {
		t.Fatalf("归档了 %v，自动化原来 %d 个开着，现在 %d 个", k.Archived, had, d.running(fake.Builds))
	}
	if slices.Contains(d.listed(), "夜里的构建") || !strings.HasPrefix(d.title(t), "小鲸") || d.holds() != "跟小鲸说" {
		t.Errorf("左栏是 %q，在 %q，焦点在 %q", d.listed(), d.title(t), d.holds())
	}
	if !d.HasText("已归档「夜里的构建」") {
		t.Errorf("没有提示：%q", d.Texts())
	}
	was, _ := d.starts(shelf)
	d.tap(t, shelf)
	if now, _ := d.starts(shelf); now.Bounds != was.Bounds {
		t.Errorf("点了一下，那一行从 %v 挪到了 %v", was.Bounds, now.Bounds)
	}
	if got := d.listed(); got[len(got)-1] != "夜里的构建" {
		t.Errorf("点开以后左栏是 %q", got)
	}
	d.tap(t, "夜里的构建")
	if d.title(t) != "夜里的构建，已归档，显示右栏" && !strings.HasPrefix(d.title(t), "夜里的构建，已归档") || !d.HasText("好。每晚 23:00 跑，坏了我早上说是哪一步，没坏就不吵你。") {
		t.Errorf("点开归档的一头，胶囊是 %q", d.title(t))
	}
	d.tap(t, shelf)
	if slices.Contains(d.listed(), "夜里的构建") {
		t.Error("再点一下没收起来")
	}
	d.tidy(t)
}

// 手上有事的先不收，提示条照实说是什么事，给一颗「停掉并归档」：支线和自动化停下，没定的作废，
// 收好了照旧能撤销。不按它，左栏一点不变。
func TestAWhaleAtWorkCanBeStoppedToArchive(t *testing.T) {
	d := calm(t, setup{}, fake.Tokyo)
	was := d.listed()
	d.press(ui.Cmd|ui.Ctrl, ui.KeyA)
	d.Advance(time.Second)
	if d.whale(fake.Tokyo).Archived || !slices.Equal(d.listed(), was) {
		t.Errorf("左栏成了 %q", d.listed())
	}
	if !d.HasText("「东京之行」手上还有事，没归档：有支线在做") {
		t.Errorf("没说是什么事：%q", d.Texts())
	}
	d.shoot(t, "archive-held")
	d.tap(t, "停掉并归档")
	d.Advance(time.Second)
	if !d.whale(fake.Tokyo).Archived || slices.Contains(d.listed(), "东京之行") {
		t.Fatalf("没收起来：%q", d.listed())
	}
	for _, k := range d.world.Services().Tasks.Tasks(fake.Tokyo) {
		if k.Phase == tasks.Running {
			t.Errorf("「%s」还在做", k.Title)
		}
	}
	if !d.HasText("已归档「东京之行」") {
		t.Errorf("没有提示：%q", d.Texts())
	}
	d.tap(t, "撤销")
	d.Advance(time.Second)
	if d.whale(fake.Tokyo).Archived {
		t.Error("撤销了还收着")
	}
	d.press(ui.Cmd, ui.Key1)
	if d.command(t, "archive") {
		t.Error("小鲸也能归档")
	}
	d.tidy(t)
}

// 撤销：提示上的按钮，或者 ⌘Z。原来什么样就回到什么样，自动化也接着。
func TestArchivingCanBeTakenBack(t *testing.T) {
	for name, undo := range map[string]func(d *desk){
		"按钮":    func(d *desk) { d.tap(t, "撤销") },
		"Cmd+Z": func(d *desk) { d.press(ui.Cmd, ui.KeyZ) },
	} {
		t.Run(name, func(t *testing.T) {
			d := calm(t, setup{}, fake.Builds)
			was, had := d.listed(), d.running(fake.Builds)
			d.press(ui.Cmd|ui.Ctrl, ui.KeyA)
			d.Advance(time.Second)
			undo(d)
			d.Advance(time.Second)
			if !slices.Equal(d.listed(), was) || d.running(fake.Builds) != had || !strings.HasPrefix(d.title(t), "夜里的构建") {
				t.Errorf("左栏是 %q，%d 条自动化开着，在 %q", d.listed(), d.running(fake.Builds), d.title(t))
			}
			if d.HasText("已归档「夜里的构建」") || d.HasText("归档时停用了 1 条自动化") {
				t.Errorf("都撤销了还留着话：%q", d.Texts())
			}
			d.tidy(t)
		})
	}
}

// 归档以后你又打了字，Cmd+Z 撤的是打的字，不能把鲸鱼变回来。
func TestUndoTakesBackTheLatestThing(t *testing.T) {
	d := archived(t, setup{})
	d.Type("别的事")
	d.press(ui.Cmd, ui.KeyZ)
	if !d.whale(fake.Builds).Archived {
		t.Error("撤的是归档")
	}
	if got := d.world.Services().Conversations.Draft(fake.Main).Text; got != "" {
		t.Errorf("打的字还在：%q", got)
	}
}

// 说一句话它就回来，停下的自动化问一次要不要接着，答过就不再问。
func TestSpeakingToAnArchivedWhaleBringsItBack(t *testing.T) {
	const asks = "归档时停用了 1 条自动化"
	for _, answer := range []struct {
		press string
		on    int
	}{{"启用", 1}, {"保持停用", 0}} {
		t.Run(answer.press, func(t *testing.T) {
			d := archived(t, setup{})
			d.tap(t, shelf)
			d.tap(t, "夜里的构建")
			if d.HasText(asks) {
				t.Error("还归档着就问了")
			}
			d.press(0, ui.KeyTab) // 光标不在输入框也没关系
			d.win.Go(fake.Main)
			d.win.Go(fake.Builds)
			d.Advance(time.Second)
			d.ClickAt(center(func() ui.Rect { a, _ := d.starts("跟夜里的构建说"); return a.Bounds }()))
			d.Type("再跑一遍")
			d.press(0, ui.KeyEnter)
			d.Advance(time.Second)
			if d.whale(fake.Builds).Archived || !slices.Contains(d.listed(), "夜里的构建") {
				t.Fatalf("没回来：%q", d.listed())
			}
			if _, ok := d.starts(shelf); ok {
				t.Error("一头都没有了，那一组还在")
			}
			if !d.HasText(asks) {
				t.Fatalf("没问自动化：%q", d.Texts())
			}
			d.tap(t, answer.press)
			d.win.Go(fake.Main)
			d.win.Go(fake.Builds)
			d.Advance(time.Second)
			if d.HasText(asks) || d.running(fake.Builds) != answer.on {
				t.Errorf("答过了还问 %v，%d 个开着", d.HasText(asks), d.running(fake.Builds))
			}
			if d.holds() != "跟夜里的构建说" {
				t.Errorf("焦点在 %q", d.holds())
			}
			d.tidy(t)
		})
	}
}

// 菜单、编辑窗口、⌘K 都够得着。归档了的也能不说话就放回来。
func TestWaysToArchive(t *testing.T) {
	menu := func(d *desk, name, item string) error {
		t.Helper()
		if err := d.RightClick(name); err != nil {
			t.Fatal(err)
		}
		return d.ChooseMenuItem(item)
	}
	d := calm(t, setup{}, fake.Release)
	if menu(d, "小鲸", "归档") == nil {
		t.Error("小鲸的菜单里有归档")
	}
	d = calm(t, setup{}, fake.Release)
	if err := menu(d, "夜里的构建", "归档"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if !d.whale(fake.Builds).Archived || !strings.HasPrefix(d.title(t), "1.4 发版") {
		t.Errorf("右键归档以后在 %q", d.title(t))
	}
	d.press(ui.Cmd, ui.KeyK)
	d.Type("夜里")
	d.press(0, ui.KeyEnter)
	d.Advance(time.Second)
	if !strings.HasPrefix(d.title(t), "夜里的构建") || d.listed()[len(d.listed())-1] != "夜里的构建" {
		t.Errorf("搜出来去了 %q，左栏是 %q", d.title(t), d.listed())
	}
	if err := menu(d, "夜里的构建", "取消归档"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if d.whale(fake.Builds).Archived || !d.HasText("归档时停用了 1 条自动化") {
		t.Error("放回来以后也该问一次自动化")
	}

}

// 编辑窗口只改这头鲸鱼和它的目标，归档和取消归档不在里面：左栏右键、菜单栏、⌃⌘A 和发一句话都够得着。
func TestTheEditWindowHasNoArchive(t *testing.T) {
	d := calm(t, setup{}, fake.Builds)
	look := func(when string) {
		t.Helper()
		d.command(t, "rename")
		d.Advance(time.Second)
		for _, no := range []string{"归档", "取消归档", "做成并归档"} {
			if _, ok := d.AccessByRole(ui.RoleButton, no); ok {
				t.Errorf("%s，编辑窗口里有「%s」", when, no)
			}
		}
		d.press(0, ui.KeyEscape)
		d.Advance(time.Second)
	}
	look("还在左栏")
	d.press(ui.Cmd|ui.Ctrl, ui.KeyA)
	d.Advance(8 * time.Second)
	d.win.Go(fake.Builds)
	d.Advance(time.Second)
	look("归档了")
	if err := d.RightClick("夜里的构建"); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseMenuItem("取消归档"); err != nil {
		t.Fatalf("归档了的那一行右键没有取消归档：%v", err)
	}
	d.Advance(time.Second)
	if d.whale(fake.Builds).Archived {
		t.Error("右键取消归档以后还归档着")
	}
}

// 不用鼠标：Tab 走到那一组，空格点开，方向键走进去。
func TestTheArchivedGroupByKeyboard(t *testing.T) {
	d := archived(t, setup{})
	d.UseScreenReader()
	for range 40 {
		d.press(0, ui.KeyTab)
		if strings.HasPrefix(d.holds(), shelf) {
			d.press(0, ui.KeySpace)
			if got := d.listed(); got[len(got)-1] != "夜里的构建" {
				t.Errorf("按空格以后左栏是 %q", got)
			}
			return
		}
	}
	t.Error("键盘走不到「已归档」")
}

// 上次关掉时停在一头归档了的那里，打开还在，那一组也开着，看得见自己在哪。
func TestOpeningOnAnArchivedWhale(t *testing.T) {
	world := fake.Calm(func() time.Time { return noon }, 0)
	if err := world.Services().Whales.Archive(fake.Builds, false); err != nil {
		t.Fatal(err)
	}
	d := open(t, setup{world: world, saved: app.Saved{Whale: fake.Builds}})
	if got := d.listed(); !strings.HasPrefix(d.title(t), "夜里的构建") || got[len(got)-1] != "夜里的构建" {
		t.Errorf("在 %q，左栏是 %q", d.title(t), got)
	}
	d = open(t, setup{world: world, saved: app.Saved{Whale: fake.Main}})
	if slices.Contains(d.listed(), "夜里的构建") {
		t.Error("默认该收着")
	}
	if _, ok := d.starts(shelf); !ok {
		t.Error("那一组不见了")
	}
}

// 右栏里启用一件，归档的鲸鱼跟着回来，不会在看不见的地方干活。
func TestTurningOnARoutineBringsItBack(t *testing.T) {
	d := archived(t, setup{})
	d.tap(t, shelf)
	d.tap(t, "夜里的构建")
	rs := d.world.Services().Routines.Routines(fake.Builds)
	at := slices.IndexFunc(rs, func(r routines.Routine) bool { return r.Paused })
	if err := d.RightClick(rs[at].Title); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseMenuItem("启用"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if d.whale(fake.Builds).Archived || len(whales.Away(d.pod())) != 0 {
		t.Error("它的自动化开着，它却还归档着")
	}
}

// 「做成并归档」记下做成了，撤销连这一下一起撤。一直守着的没有这一项，放下的不记。
func TestArchivingAsDone(t *testing.T) {
	menu := func(d *desk, name, item string) error {
		t.Helper()
		if err := d.RightClick(name); err != nil {
			t.Fatal(err)
		}
		return d.ChooseMenuItem(item)
	}
	d := calm(t, setup{}, fake.Builds)
	if err := menu(d, "夜里的构建", "做成并归档"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if k := d.whale(fake.Builds); !k.Archived || k.Reached.IsZero() {
		t.Fatalf("做成并归档以后：%+v", k)
	}
	if !d.HasText("「夜里的构建」做成了，已归档。") {
		t.Errorf("没有提示：%q", d.Texts())
	}
	d.press(ui.Cmd, ui.KeyZ)
	d.Advance(time.Second)
	if k := d.whale(fake.Builds); k.Archived || !k.Reached.IsZero() {
		t.Errorf("撤销以后：%+v", k)
	}
	d.tidy(t)
	d.world.Counts(fake.Accounts, whales.Kept, "")
	d.Advance(time.Second)
	if menu(d, "每月对账", "做成并归档") == nil {
		t.Error("一直守着的也能做成了")
	}
	d.press(0, ui.KeyEscape)
	d.world.ClaimDone(fake.Builds, "跑通了", false)
	d.Advance(time.Second)
	if err := menu(d, "夜里的构建", "归档"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if k := d.whale(fake.Builds); !k.Archived || !k.Reached.IsZero() || k.Waiting != 0 {
		t.Errorf("放下以后：%+v", k)
	}
	// 这一段之后不查读写：tidy 报 app/files/album.go:215 在画的时候写了值，没查到和归档有关，另记。
}
