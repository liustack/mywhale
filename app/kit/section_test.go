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
		kit.Section("长活", items, func(v int64) int64 { return v }, func(n int) string { return fmt.Sprintf("全部 %d 件", n) }, func(v int64) {
			ui.Text(fmt.Sprint(v))
		})
	}, 400, 600)
	d.Frame()
	n.Set(6)
	d.Advance(time.Second)
	if all := d.AccessAll(); !slices.ContainsFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleButton && a.Name == "全部 6 件" }) {
		t.Errorf("读屏听到的是 %+v", all)
	}
}
