package memories_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

var noon = time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC)

// one 是只记着一件事的本子，记下你对它做了什么。
type one struct {
	memories.Book
	m    memories.Memory
	done *[]string
}

func (b one) Memories(int64) []memories.Memory { return []memories.Memory{b.m} }
func (b one) Watch(func()) func()              { return func() {} }
func (b one) Forget(int64) error               { *b.done = append(*b.done, "forget"); return nil }
func (b one) Confirm(int64) error              { *b.done = append(*b.done, "confirm"); return nil }
func (b one) SetResident(_ int64, on bool) error {
	*b.done = append(*b.done, map[bool]string{true: "resident", false: "not resident"}[on])
	return nil
}

// page 开着只有 m 一条的那一页，宽 width。shown 是点了「看原话」去的那一条。
func page(t *testing.T, m memories.Memory, width float32) (tt *ui.Tester, done *[]string, shown *int64) {
	t.Helper()
	done, shown = &[]string{}, new(int64)
	if m.ID == 0 {
		m.ID = 1
	}
	if m.At.IsZero() {
		m.At = noon
	}
	tt = ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		memories.Page(1, 0, one{m: m, done: done}, func() time.Time { return noon }, func(entry int64) { *shown = entry }, func(int64) {}, func() float32 { return 0 })
	}, width, 400, ui.TesterOptions{Now: noon})
	t.Cleanup(tt.Close)
	tt.Advance(time.Second)
	return tt, done, shown
}

// 不是用户说的，不能写成用户说的。来由不用点开就在正文底下。
func TestPanelSaysWhereAMemoryCameFrom(t *testing.T) {
	for _, c := range []struct {
		m    memories.Memory
		want string
	}{
		{memories.Memory{Origin: memories.Said, Source: "周五发"}, "你今天说的：「周五发」"},
		{memories.Memory{Origin: memories.Said, Source: "周五发", Confirmed: true}, "你今天说的，你确认过：「周五发」"},
		{memories.Memory{Origin: memories.Said}, "你今天写的"},
		{memories.Memory{Origin: memories.Inferred}, "它今天自己推断的"},
		{memories.Memory{Origin: memories.Inferred, Confirmed: true, Resident: true}, "它今天自己推断的，你确认过"},
		{memories.Memory{Origin: memories.External}, "它今天记下的，不一定是你说的"},
	} {
		c.m.Text = "周五发版"
		tt, _, _ := page(t, c.m, theme.InspectorWidth)
		if !tt.HasExactText(c.want) {
			t.Errorf("期望写着 %q，得到 %q", c.want, tt.Texts())
		}
		if tt.HasText("「」") {
			t.Error("没有原话，不该画一对空引号")
		}
	}
}

// 右栏最窄的时候，一条记忆上的每个控件都整个在栏里，都有名字。
func TestARowFitsTheNarrowestInspector(t *testing.T) {
	m := memories.Memory{Origin: memories.Inferred, Entry: 7, Text: "用户想每天早上花 20 分钟练西班牙语，早上几点开始还没定。"}
	for _, tag := range apptest.Languages {
		t.Run(tag, func(t *testing.T) {
			apptest.In(t, tag)
			tt, _, _ := page(t, m, theme.InspectorLeast)
			_ = tt.Click(m.Text) // 以前要点开才有按钮
			tt.Advance(time.Second)
			for _, b := range tt.AccessAll() {
				if !slices.Contains([]ui.AccessRole{ui.RoleButton, ui.RoleMenuButton, ui.RoleSwitch, ui.RoleToggleButton, ui.RolePopUpButton}, b.Role) {
					continue
				}
				if b.Name == "" {
					t.Errorf("有一个控件没有名字：%+v", b.Bounds)
				}
				if at := b.UnclippedBounds; at.X < 0 || at.X+at.W > theme.InspectorLeast+0.5 {
					t.Errorf("「%s」从 %v 到 %v，右栏才 %v 宽", b.Name, at.X, at.X+at.W, theme.InspectorLeast)
				}
			}
		})
	}
}

// 能对一条记忆做的事都在行尾那颗「更多」里，键盘和读屏都走得到，和右键菜单是同一张。
func TestEveryActionIsInTheMoreMenu(t *testing.T) {
	m := memories.Memory{Origin: memories.Inferred, Entry: 7, Text: "周五发版"}
	tt, done, shown := page(t, m, theme.InspectorLeast)
	more := locales.MemoryMoreOf(m.Text)
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, more); !ok {
		t.Fatalf("没有「%s」这颗按钮", more)
	}
	// 它自己推断的还没确认，时时记着不会成，「没错」就是让它时时记着。
	want := []string{locales.MemoryRight(), locales.CommonSeeOriginal(), "-", locales.MemoryForget()}
	if err := tt.Click(more); err != nil {
		t.Fatal(err)
	}
	if got := tt.Menu(); !slices.Equal(got, want) {
		t.Errorf("「更多」里是 %q，期望 %q", got, want)
	}
	tt.CloseMenu()
	if err := tt.RightClick(m.Text); err != nil {
		t.Fatal(err)
	}
	if got := tt.Menu(); !slices.Equal(got, want) {
		t.Errorf("右键菜单里是 %q，期望 %q", got, want)
	}
	for _, item := range []string{locales.CommonSeeOriginal(), locales.MemoryRight(), locales.MemoryForget()} {
		tt.CloseMenu()
		if err := tt.Click(more); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	if *shown != 7 || !slices.Equal(*done, []string{"confirm", "forget"}) {
		t.Errorf("去了 %d，做了 %q", *shown, *done)
	}
}

// 你说的那条能拨时时记着，菜单里勾着现在的样子。
func TestAlwaysInMindIsTickedInTheMenu(t *testing.T) {
	m := memories.Memory{Origin: memories.Said, Source: "周五发", Resident: true, Confirmed: true, Text: "周五发版"}
	tt, done, _ := page(t, m, theme.InspectorWidth)
	if err := tt.Click(locales.MemoryMoreOf(m.Text)); err != nil {
		t.Fatal(err)
	}
	ticked := false
	for _, it := range tt.SystemMenu().Items {
		ticked = ticked || it.Label == locales.MemoryAlwaysItem() && it.Checked
	}
	if !ticked {
		t.Fatalf("菜单里没勾着「%s」：%q", locales.MemoryAlwaysItem(), tt.Menu())
	}
	if err := tt.ChooseMenuItem(locales.MemoryAlwaysItem()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*done, []string{"not resident"}) {
		t.Errorf("做了 %q", *done)
	}
}

// 不一定是你说的，点「没错」和时时记着都不会成，就不给。
func TestAMemoryNotFromYouOffersOnlyWhatWorks(t *testing.T) {
	m := memories.Memory{Origin: memories.External, Entry: 7, Text: "周五发版"}
	tt, _, _ := page(t, m, theme.InspectorWidth)
	if err := tt.Click(locales.MemoryMoreOf(m.Text)); err != nil {
		t.Fatal(err)
	}
	if got, want := tt.Menu(), []string{locales.CommonSeeOriginal(), "-", locales.MemoryForget()}; !slices.Equal(got, want) {
		t.Errorf("菜单里是 %q，期望 %q", got, want)
	}
}
