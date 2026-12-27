package kit_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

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
		kit.Section("后台任务", items, func(v int64) int64 { return v }, func(n int) string { return fmt.Sprintf("全部 %d 个", n) }, func(v int64) {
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

// 就地摊开和收起是标题右端同一颗按钮，点完它还在鼠标底下。去别处的「全部」是最后一行，行尾带箭头。
func TestAllAndLessAreOneButton(t *testing.T) {
	five := func() []int64 { return []int64{1, 2, 3, 4, 5} }
	same := func(v int64) int64 { return v }
	all := func(n int) string { return fmt.Sprintf("全部 %d 个", n) }
	row := func(v int64) { kit.Still(theme.Row, func() { ui.Text(fmt.Sprint("第", v, "行")) }) }
	went := false
	d := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Column().Children(func() {
			kit.Section("支线", five, same, all, row)
			kit.SectionWith("产物", five, same, func(int) string { return "全部产物" }, kit.SectionMore{All: func() { went = true }}, row)
		})
	}, 400, 900)
	d.Frame()
	seen := func(name string) (ui.Rect, bool) {
		a, ok := d.AccessByRole(ui.RoleButton, name)
		return a.Bounds, ok
	}
	head, _ := d.AccessByRole(ui.RoleHeading, "支线")
	more, ok := seen("全部 5 个")
	if mid := more.Y + more.H/2; !ok || mid < head.Bounds.Y || mid > head.Bounds.Y+head.Bounds.H {
		t.Fatalf("「全部」在 %+v，应当和标题 %+v 一行", more, head.Bounds)
	}
	click := func(r ui.Rect) {
		d.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		d.Advance(time.Second)
	}
	click(more)
	less, ok := seen("收起")
	if !ok || less.X+less.W != more.X+more.W || less.Y != more.Y || !d.HasText("第5行") {
		t.Errorf("摊开以后「收起」在 %+v，应当和「全部」%+v 一个地方", less, more)
	}
	click(less)
	if again, _ := seen("全部 5 个"); again != more {
		t.Errorf("收起以后「全部」在 %+v，应当回到 %+v", again, more)
	}
	last, _ := seen("全部产物")
	if last.H != theme.Row {
		t.Errorf("去别处的「全部产物」应当是一行，现在是 %+v", last)
	}
	if click(last); !went {
		t.Error("点了「全部产物」没过去")
	}
}
