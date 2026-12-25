package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 能新加一样的那一行，全应用一个样子：前面一个加号，字是正文的颜色，和同组别的行一样高。
// 写成说明文字的灰，看着就像点不动。
func TestAddLinesLookLikeSomethingToPress(t *testing.T) {
	world := func() *fake.World { return fake.New(func() time.Time { return noon }, 0) }
	hand := func(whale int64, row string) *desk {
		d := calm(t, setup{w: theme.WindowWidth, h: 1600}, whale)
		d.tap(t, row)
		return d
	}
	bare, id := taken(t, setup{h: 1600, w: theme.WindowWidth})
	if err := bare.world.Services().Whales.SetDuty(id, ""); err != nil {
		t.Fatal(err)
	}
	bare.Advance(time.Second)
	none := world()
	none.Bare()
	flush := theme.MD + theme.IconBar.Size + theme.SM
	for _, c := range []struct {
		d    *desk
		name string
		high float32
		word float32 // 字从哪起
	}{
		{bare, "新建例行任务…", theme.Row, flush},
		{bare, "写上它的目标…", theme.Row, flush},
		{hand(fake.Main, "技能"), "新建技能…", theme.RowTall, flush},
		{hand(fake.Accounts, "连接器"), "新建连接器…", theme.RowTall, flush},
		{&prefs(t, prefsSetup{still: true, pane: app.PaneFolders}).desk, "添加文件夹…", theme.RowTall, theme.Lead},
		{&connectorsIn(t, prefsSetup{still: true, world: none}).desk, "新建连接器…", theme.TrayRow, theme.SidebarLead - theme.SidebarInset + theme.LeadBox + theme.SM},
	} {
		at := c.d.named(ui.RoleButton, c.name)
		if len(at) == 0 {
			t.Errorf("没有「%s」这一行", c.name)
			continue
		}
		row := ui.Rect{}
		for _, a := range c.d.AccessAll() { // 标题右端那颗加号也叫这个，比它宽的才是这一行
			if a.Role == ui.RoleButton && a.Name == c.name && a.Bounds.W > row.W {
				row = a.Bounds
			}
		}
		// 加号在前，字在后。字从哪起看同组别的行：有图标的从 Lead 起，没有的紧跟着加号。
		part := func(from, to float32) inked {
			return inkIn(c.d.Image(), ui.Rect{X: row.X + from, Y: row.Y + 1, W: to - from, H: row.H - 2}, 2)
		}
		if part(theme.SM, c.word-1).sum == 0 {
			t.Errorf("「%s」前面没有加号", c.name)
		}
		if row.H != c.high {
			t.Errorf("「%s」那一行高 %v，应当是 %v", c.name, row.H, c.high)
		}
		want, got := faceInk(c.name, theme.Body), part(c.word-1, row.W-theme.XS)
		if d := got.sum - want.sum; d > 0.08*want.sum || d < -0.08*want.sum {
			t.Errorf("「%s」的字用墨 %.0f，正文是 %.0f", c.name, got.sum, want.sum)
		}
	}
}

// 一个连接器都没接时，怎么接就写在「接进来的」底下，不沉到窗口最下面。
func TestTheFirstConnectorIsAskedForUnderItsHeading(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := connectorsIn(t, prefsSetup{still: true, world: w})
	head, _ := d.AccessByRole(ui.RoleHeading, "接进来的")
	add := d.desk.named(ui.RoleButton, "新建连接器…")
	y := float32(0)
	for _, p := range add {
		y = max(y, p.Y)
	}
	if head.Bounds.H == 0 || y < head.Bounds.Y || y > head.Bounds.Y+3*theme.TrayRow {
		t.Errorf("标题在 %v，「新建连接器…」在 %v", head.Bounds.Y, y)
	}
}
