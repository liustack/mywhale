package kit_test

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// 卡片底下的按钮离右边和底边一样远，角上看着才匀。没有按钮的卡片，最后一行底下也不多出一截。
func TestCardButtonsSitEvenlyInTheCorner(t *testing.T) {
	d := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Column().Style(s.Width(400), s.Gap(theme.LG)).Children(func() {
			kit.Card(func() {
				kit.Still(theme.RowHead, func() { ui.Text("删掉 build").Style(theme.Headline) })
				kit.Foot(func() { kit.Button("批准", kit.Prominent, func() {}) })
			}).Role(ui.RoleGroup).Label("有按钮的")
			kit.Card(func() { kit.Still(theme.Row, func() { ui.Text("已批准") }) }).Role(ui.RoleGroup).Label("没有按钮的")
		})
	}, 400, 300)
	t.Cleanup(d.Close)
	card, _ := d.AccessByRole(ui.RoleGroup, "有按钮的")
	b, _ := d.AccessByRole(ui.RoleButton, "批准")
	right, under := card.Bounds.X+card.Bounds.W-b.Bounds.X-b.Bounds.W, card.Bounds.Y+card.Bounds.H-b.Bounds.Y-b.Bounds.H
	if right != theme.MD || under != theme.MD {
		t.Errorf("按钮离右边 %v，离底边 %v，都应当是 %v", right, under, theme.MD)
	}
	if bare, _ := d.AccessByRole(ui.RoleGroup, "没有按钮的"); bare.Bounds.H != theme.Row {
		t.Errorf("只有一行的卡片高 %v，应当就是一行 %v", bare.Bounds.H, theme.Row)
	}
}

// 小窗口底下那一排都是大号的按钮，没有不带底的文字按钮。写成 Quiet 当场就知道。
func TestNoTextButtonsAtTheBottomOfASheet(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("小窗口底下收下了一颗 Quiet")
		}
	}()
	d := ui.NewTester(func() {
		kit.Choices(func(big kit.Large) { big.Button("跳过", kit.Quiet, func() {}) })
	}, 200, 100)
	d.Close()
}
