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
