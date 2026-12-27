package kit_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// 收着的时候又来了几行，「全部」那一行看见的和听见的都是现在的数。
func TestTheNameOfAllFollowsTheCount(t *testing.T) {
	var n *ui.Signal[int]
	d := ui.NewTester(func() {
		theme.Apply(ui.Current())
		n = ui.NewSignal(4)
		items := func() []int64 {
			out := make([]int64, n.Get())
			for i := range out {
				out[i] = int64(i + 1)
			}
			return out
		}
		kit.Section("支线", items, func(v int64) int64 { return v }, func(n int) string { return fmt.Sprintf("全部 %d 个", n) }, func(v int64) {
			ui.Text(fmt.Sprint(v))
		})
	}, 400, 600)
	d.Frame()
	n.Set(6)
	d.Advance(time.Second)
	if all := d.AccessAll(); !slices.ContainsFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleButton && a.Name == "全部 6 个" }) {
		t.Errorf("读屏听到的是 %+v", all)
	}
}

// 左右两栏的分组标题是同一种小字，和第二行的字一样高，比底下的内容矮。
func TestSectionTitlesAreSmall(t *testing.T) {
	d := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Column().Children(func() {
			kit.Section("有几行的", func() []int64 { return []int64{1} }, func(v int64) int64 { return v }, nil, func(int64) { ui.Text("内容") })
			kit.SectionWith("带加号的", func() []int64 { return nil }, func(v int64) int64 { return v }, nil, kit.SectionMore{Add: func() {}, AddName: "加", Empty: "加一个"}, func(int64) {})
			kit.Block("一段话的", "", func() { ui.Text("内容") })
			ui.Text("小字").Style(theme.Note)
		})
	}, 400, 600)
	d.Frame()
	for _, name := range []string{"有几行的", "带加号的", "一段话的"} {
		all, _ := d.AccessByRole(ui.RoleGroup, name)
		title, _ := d.AccessByRole(ui.RoleHeading, name)
		// 标题那一行高 SectionRow，字在里面居中。右端有没有按钮，这一行都一样高。
		if mid := title.Bounds.Y + title.Bounds.H/2 - all.Bounds.Y; mid < theme.SectionRow/2-0.5 || mid > theme.SectionRow/2+0.5 {
			t.Errorf("「%s」标题的中线离这一组的顶 %v，应当是 %v，右端有没有按钮都该一样", name, mid, theme.SectionRow/2)
		}
	}
	small, _ := d.Find("小字")
	for _, name := range []string{"有几行的", "一段话的"} {
		a, ok := d.AccessByRole(ui.RoleHeading, name)
		if !ok || a.Bounds.H != small.H {
			t.Errorf("「%s」是 %+v，应当 %v 高", name, a.Bounds, small.H)
		}
	}
}

// 「全部」只有一种：标题右端一颗按钮。就地摊开的，点完它变成「收起」还在鼠标底下，
// 去整页的也在同一个地方，底下不再多一行。
func TestAllIsOneButtonBesideTheTitle(t *testing.T) {
	five := func() []int64 { return []int64{1, 2, 3, 4, 5} }
	same := func(v int64) int64 { return v }
	row := func(v int64) { kit.Still(theme.Row, func() { ui.Text(fmt.Sprint("第", v, "行")) }) }
	went := false
	d := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Column().Style(s.PaddingTop(theme.LG)).Children(func() { // 贴着顶按钮会被裁掉一截
			kit.Section("支线", five, same, func(n int) string { return fmt.Sprintf("全部 %d 条", n) }, row)
			kit.SectionWith("产物", five, same, func(n int) string { return fmt.Sprintf("全部 %d 个", n) }, kit.SectionMore{All: func() { went = true }}, row)
		})
	}, 400, 900)
	d.Frame()
	seen := func(name string) (ui.Rect, bool) {
		a, ok := d.AccessByRole(ui.RoleButton, name)
		return a.Bounds, ok
	}
	beside := func(title, name string) (ui.Rect, float32) {
		t.Helper()
		head, _ := d.AccessByRole(ui.RoleHeading, title)
		more, ok := seen(name)
		if mid := more.Y + more.H/2; !ok || mid < head.Bounds.Y || mid > head.Bounds.Y+head.Bounds.H {
			t.Fatalf("「%s」在 %+v，应当和标题「%s」%+v 一行", name, more, title, head.Bounds)
		}
		return more, more.Y - head.Bounds.Y
	}
	more, high := beside("支线", "全部 5 条")
	away, level := beside("产物", "全部 5 个")
	if away.X+away.W != more.X+more.W || away.H != more.H || level != high {
		t.Errorf("去整页的「全部」在 %+v，应当和就地摊开的 %+v 一个样", away, more)
	}
	click := func(r ui.Rect) {
		d.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		d.Advance(time.Second)
	}
	if click(away); !went {
		t.Error("点了「产物」的「全部」没过去")
	}
	click(more)
	less, ok := seen("收起")
	if !ok || less.X+less.W != more.X+more.W || less.Y != more.Y || !d.HasText("第5行") {
		t.Errorf("摊开以后「收起」在 %+v，应当和「全部」%+v 一个地方", less, more)
	}
	click(less)
	if again, _ := seen("全部 5 条"); again != more {
		t.Errorf("收起以后「全部」在 %+v，应当回到 %+v", again, more)
	}
}
