package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/locales"
)

// 能改东西、对方自己说既不删也不往外发的工具，审批卡片的「更多」里能让它以后直接用，这一张也就批了。
// 「更多」在按钮行最左，不和「批准」挨着。别的工具没有这颗。
func TestAToolIsLetGoFromTheMoreOfItsCard(t *testing.T) {
	const title = "用「账本」里的 note"
	d := calm(t, setup{still: true}, fake.Tokyo)
	id := d.world.Asks(fake.Tokyo, approvals.Request{Title: title, Trust: true})
	d.Advance(time.Second)
	more, ok := d.starts(locales.ApprovalMoreOf(title))
	if !ok {
		t.Fatalf("没有「更多」：%q", d.Texts())
	}
	var row []ui.AccessInfo
	for _, a := range d.AccessAll() {
		if (a.Role == ui.RoleButton || a.Role == more.Role) && a.Name != "" && a.Bounds.Y == more.Bounds.Y {
			row = append(row, a)
		}
	}
	slices.SortFunc(row, func(a, b ui.AccessInfo) int { return int(a.Bounds.X - b.Bounds.X) })
	if len(row) != 4 || row[0].Name != more.Name || row[3].Name != "批准" {
		t.Errorf("按钮行是 %v", row)
	}
	d.ClickAt(center(more.Bounds))
	d.Advance(time.Second)
	if err := d.ChooseMenuItem("以后这个工具直接用"); err != nil {
		t.Fatalf("%v：%q", err, d.Menu())
	}
	d.Advance(time.Second)
	if !slices.Equal(d.world.Trusted(), []int64{id}) || !d.HasText("已批准") || !d.HasText("已批准。以后这个工具直接用，在连接器里能改回。") {
		t.Errorf("让它以后直接用了 %v，写着 %q", d.world.Trusted(), d.Texts())
	}
	d.tidy(t)

	d = calm(t, setup{still: true}, fake.Tokyo)
	d.world.Asks(fake.Tokyo, approvals.Request{Title: "用「账本」里的 delete"})
	d.Advance(time.Second)
	if _, ok := d.starts(locales.ApprovalMoreOf("用「账本」里的 delete")); ok || !d.HasText("用「账本」里的 delete") {
		t.Error("说不清删不删、发不发的工具也有「更多」")
	}
}
