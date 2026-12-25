package app_test

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// rowOf 是左栏里一头鲸鱼那一行的正中。
func rowOf(t *testing.T, d *desk, id int64) ui.Point {
	t.Helper()
	name := d.win.Roster.Peek(id).Name
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleListItem && a.Bounds.X < theme.SidebarWidth && strings.HasPrefix(a.Name, name) {
			return center(a.Bounds)
		}
	}
	t.Fatalf("左栏里找不到「%s」", name)
	return ui.Point{}
}

// 拖到左栏一头鲸鱼上，那行亮起来，松手就到它那里，东西在它的输入区里等着，没有发出去。
func TestDroppedFilesGoToTheWhaleInTheSidebar(t *testing.T) {
	d := open(t, setup{})
	dir := filepath.Join(t.TempDir(), "发票")
	os.Mkdir(dir, 0o700)
	row := rowOf(t, d, fake.Accounts)
	was := len(d.world.Services().Conversations.Entries(fake.Accounts, 0, 100))
	ground := func() color.RGBA { return d.Image().RGBAAt(int(row.X)*2, int(row.Y)*2+40) } // 名字和近况的底下，只有底色
	before := ground()
	if !d.DragFiles(row) {
		t.Fatal("拖到一头鲸鱼上不接")
	}
	d.Advance(300 * time.Millisecond)
	if ground() == before {
		t.Error("停在上面的那行应当亮起来")
	}
	d.DropFiles(row, dir)
	d.Advance(300 * time.Millisecond)
	if name := d.win.Roster.Peek(fake.Accounts).Name; !strings.Contains(d.title(t), name) {
		t.Errorf("松手以后停在「%s」，期望「%s」", d.title(t), name)
	}
	if ground() == before {
		t.Error("选中了的那行应当有底")
	}
	if r, ok := d.Find("发票"); !ok || r.X < theme.SidebarWidth {
		t.Errorf("应当在它的输入区里，现在在 %v（%v）", r, ok)
	}
	if n := len(d.world.Services().Conversations.Entries(fake.Accounts, 0, 100)); n != was {
		t.Errorf("对话从 %d 条变成 %d 条，替你发出去了", was, n)
	}
}

// 「等你处理」不是哪一头鲸鱼，不接。
func TestTheTrayTakesNoFiles(t *testing.T) {
	d := open(t, setup{})
	r, ok := d.Find("等你处理")
	if !ok || r.X > theme.SidebarWidth {
		t.Fatalf("左栏里找不到「等你处理」：%v", r)
	}
	if d.DragFiles(center(r)) {
		t.Error("「等你处理」接了文件")
	}
}

// 文件拖到对话上就给这头鲸鱼，拖着的时候说会怎样。右栏那边不接。
func TestDroppedFilesGoToTheChat(t *testing.T) {
	d := open(t, setup{})
	path := filepath.Join(t.TempDir(), "报价.xlsx")
	os.WriteFile(path, []byte("x"), 0o600)
	const toWhale = "放开就给小鲸"
	talk, side := ui.Point{X: 500, Y: 400}, ui.Point{X: theme.WindowWidth - 150, Y: 400}
	if d.DragFiles(side); d.HasText(toWhale) {
		t.Error("拖到右栏上也说会给鲸鱼")
	}
	if !d.DragFiles(talk) {
		t.Fatal("拖到对话上不接")
	}
	d.Advance(300 * time.Millisecond)
	if !d.HasText(toWhale) {
		t.Errorf("拖到对话上应当说「%s」：%q", toWhale, d.Texts())
	}
	d.DropFiles(talk, path)
	d.Advance(300 * time.Millisecond)
	if d.HasText(toWhale) {
		t.Error("放开了还亮着")
	}
	if r, ok := d.Find("报价.xlsx"); !ok || r.X > theme.WindowWidth-theme.InspectorWidth {
		t.Errorf("文件应当在对话的输入框上，现在在 %v（%v）", r, ok)
	}
}
