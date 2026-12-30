package app_test

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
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
	// 放进去的和打的字一样算草稿，关了窗口再开还在输入区里。
	if got := d.world.Services().Conversations.Draft(fake.Accounts); len(got.Attachments) != 1 || got.Attachments[0].Path != dir {
		t.Errorf("草稿是 %+v", got)
	}
	again := open(t, setup{world: d.world, saved: app.Saved{Whale: fake.Accounts}})
	if r, ok := again.Find("发票"); !ok || r.X < theme.SidebarWidth {
		t.Errorf("重开以后输入区里没有它：%q", again.Texts())
	}
}

// 「需要你的」不是哪一头鲸鱼，不接。
func TestTheTrayTakesNoFiles(t *testing.T) {
	d := open(t, setup{})
	r, ok := d.Find("需要你的")
	if !ok || r.X > theme.SidebarWidth {
		t.Fatalf("左栏里找不到「需要你的」：%v", r)
	}
	if d.DragFiles(center(r)) {
		t.Error("「需要你的」接了文件")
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

// count 是画出来几处正好是 text 的字。
func count(d *desk, text string) (n int) {
	for _, t := range d.Texts() {
		if t == text {
			n++
		}
	}
	return n
}

// 从 Dock 和「打开方式」送来的，放进眼前的输入区。停在「需要你的」就回到上次那头。都不发出去。
func TestFilesFromTheDockGoToTheComposer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "报价.xlsx")
	os.WriteFile(path, []byte("x"), 0o600)
	for name, c := range map[string]struct {
		to    func(d *desk)
		whale int64
	}{
		"眼前这头": {func(*desk) {}, fake.Accounts},
		"需要你的": {func(d *desk) { d.press(ui.Cmd|ui.Shift, ui.KeyI) }, fake.Accounts},
		"新目标":  {func(d *desk) { d.press(ui.Cmd, ui.KeyN) }, fake.Main},
	} {
		t.Run(name, func(t *testing.T) {
			d := calm(t, setup{}, fake.Accounts)
			pod := len(d.pod())
			was := len(d.world.Services().Conversations.Entries(fake.Accounts, 0, 100))
			c.to(d)
			d.win.Take([]string{path, path})
			d.Advance(settle)
			if n := count(d, "报价.xlsx"); n != 1 {
				t.Errorf("输入区里有 %d 个：%q", n, d.Texts())
			}
			if name := d.win.Roster.Peek(c.whale).Name; !strings.Contains(d.title(t), name) {
				t.Errorf("停在「%s」，期望「%s」", d.title(t), name)
			}
			if n := len(d.world.Services().Conversations.Entries(fake.Accounts, 0, 100)); n != was || len(d.pod()) != pod {
				t.Error("替你发出去了")
			}
		})
	}
}

// 头一次打开，小鲸还没建好就送来的，等它一出来放进它的输入区，只放一次。
func TestFilesFromTheDockWaitForTheFirstWhale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "报价.xlsx")
	os.WriteFile(path, []byte("x"), 0o600)
	d := open(t, setup{world: fake.Nobody(func() time.Time { return noon })})
	d.win.Take([]string{path})
	d.Advance(settle)
	d.world.Hatch()
	d.Advance(settle)
	if n := count(d, "报价.xlsx"); n != 1 {
		t.Errorf("输入区里有 %d 个：%q", n, d.Texts())
	}
}
