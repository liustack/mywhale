package app_test

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// page 是画廊那一页看得见的几样：底下一排缩略图、头上的返回和「拷贝路径」、那一排里标着的那一格。
type page struct {
	column, back, more ui.AccessInfo
	marked             []string
	cells              []ui.AccessInfo
}

func (d *desk) galleryPage(t *testing.T) page {
	t.Helper()
	var p page
	for _, a := range d.AccessAll() {
		switch {
		case a.Role == ui.RoleList && a.Name == "缩略图":
			p.column = a
		case a.Role == ui.RoleListItem && a.Bounds.X >= p.column.Bounds.X && p.column.Bounds.W > 0 && a.Bounds.X < p.column.Bounds.X+p.column.Bounds.W:
			p.cells = append(p.cells, a)
			if a.Selected {
				p.marked = append(p.marked, a.Name)
			}
		case a.Role == ui.RoleButton && a.Name == "返回" && a.Bounds.Y < theme.BarHeight && a.Bounds.H > 0:
			p.back = a
		case a.Role == ui.RoleButton && a.Name == "拷贝路径" && a.Bounds.Y < theme.BarHeight && a.Bounds.H > 0:
			p.more = a
		}
	}
	if p.column.Bounds.W == 0 || p.back.Bounds.W == 0 || p.more.Bounds.W == 0 {
		t.Fatalf("画廊那一页不全：缩略图 %v，返回 %v，拷贝路径 %v。写着的是 %q", p.column.Bounds, p.back.Bounds, p.more.Bounds, d.Texts())
	}
	return p
}

// 画廊是推进来的一页：从左栏右边起，盖住中栏和右栏一直到窗口右边，左栏照旧在。
// 底下一排缩略图，从左栏右边铺到窗口右边，再底下是输入框，标着正在看的那个，方向键和点一下都换文件。头占整条工具栏，
// 胶囊和开关右栏的按钮让开。Esc 先退这一页。
func TestTheGalleryIsAPagePushedIn(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world, gallery: true, saved: app.Saved{Whale: fake.Release}})
	d.press(ui.Cmd, ui.KeyY)
	d.Advance(settle)
	if !d.inGallery() {
		t.Fatal("Cmd+Y 没有打开画廊")
	}
	p := d.galleryPage(t)
	if b := p.column.Bounds; b.X < theme.SidebarWidth-1 || b.X > theme.SidebarWidth+1 || b.X+b.W < theme.WindowWidth-1 {
		t.Errorf("缩略图那一排在 %v，应当从左栏右边 %v 铺到窗口右边", b, theme.SidebarWidth)
	}
	if field, ok := d.AccessNamed("跟 1.4 发版说说这个文件"); !ok || field.Bounds.Y < p.column.Bounds.Y+p.column.Bounds.H {
		t.Errorf("输入框在 %v，应当在缩略图 %v 底下", field.Bounds, p.column.Bounds)
	}
	if p.back.Bounds.X < theme.SidebarWidth {
		t.Errorf("返回在 %v，压在左栏上", p.back.Bounds)
	}
	if end := p.more.Bounds.X + p.more.Bounds.W; end < theme.WindowWidth-theme.SM-1 {
		t.Errorf("「拷贝路径」右边到 %v，这一页没有盖到窗口右边 %v", end, theme.WindowWidth)
	}
	if left, _ := d.shown(); !left {
		t.Error("画廊开着，左栏没了")
	}
	if _, ok := d.AccessNamed("隐藏右栏"); ok {
		t.Error("画廊盖着右栏，右上角还有开关右栏的按钮")
	}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleHeading && a.Bounds.Y < theme.BarHeight && a.UnclippedBounds.H == theme.Capsule {
			t.Errorf("画廊开着，工具栏上还有胶囊「%s」", a.Name)
		}
	}
	now := func() string { return filepath.Base(ui.Untrack(d.win.Gallery.Path)) }
	marked := func(when string) {
		t.Helper()
		if m := d.galleryPage(t).marked; len(m) != 1 || m[0] != now() {
			t.Errorf("%s：那一排里标着 %q，正在看的是 %q", when, m, now())
		}
	}
	marked("刚打开")
	if len(p.cells) < 3 {
		t.Fatalf("那一排只有 %d 个文件", len(p.cells))
	}
	was := now()
	d.press(0, ui.KeyRight)
	d.Advance(settle)
	if now() == was {
		t.Error("右方向键没有换文件")
	}
	marked("按了右方向键")
	d.press(0, ui.KeyLeft)
	d.Advance(settle)
	if now() != was {
		t.Errorf("左方向键回到了 %q，应当是 %q", now(), was)
	}
	marked("按了左方向键")
	last := d.galleryPage(t).cells[2]
	d.ClickAt(center(last.Bounds))
	d.Advance(settle)
	if now() != last.Name {
		t.Errorf("点了那一排里的 %q，看的是 %q", last.Name, now())
	}
	marked("点了一格")
	d.press(0, ui.KeyEscape)
	d.Advance(settle)
	if d.inGallery() {
		t.Error("Esc 没有退出这一页")
	}
	if _, ok := d.AccessNamed("隐藏右栏"); !ok {
		t.Error("退出画廊，右上角开关右栏的按钮没回来")
	}
}

// 窗口窄了左栏照常收起，这一页从窗口左边起，头上给红绿灯和开关左栏的按钮让开。那颗按钮还在上面，
// 点它展开左栏，这一页跟着让到左栏右边。
func TestTheGalleryPageInANarrowWindow(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world, gallery: true, w: rightFit, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Release}})
	if left, _ := d.shown(); left {
		t.Fatal("窗口这么窄，左栏没有收起")
	}
	d.press(ui.Cmd, ui.KeyY)
	d.Advance(settle)
	p := d.galleryPage(t)
	if x := p.column.Bounds.X; x > 1 {
		t.Errorf("左栏收着，缩略图那一排从 %v 起，应当从窗口左边起", x)
	}
	if lights := theme.SM + 78 + theme.Tool; p.back.Bounds.X < lights {
		t.Errorf("返回在 %v，压着红绿灯和开关左栏的按钮（到 %v）", p.back.Bounds.X, lights)
	}
	d.ClickAt(center(d.seen(t, "显示左栏")))
	d.Advance(settle)
	if left, _ := d.shown(); !left {
		t.Fatal("点了开关左栏的按钮，左栏没有展开")
	}
	if !d.inGallery() {
		t.Fatal("展开左栏把画廊关了")
	}
	if x := d.galleryPage(t).column.Bounds.X; x < theme.SidebarWidth-1 {
		t.Errorf("左栏展开了，缩略图那一排还在 %v", x)
	}
}
