package app_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

const (
	bothFit  = theme.SidebarWidth + theme.InspectorWidth + theme.TalkLeast
	rightFit = theme.InspectorWidth + theme.TalkLeast
)

// shown 报告两栏此刻开着没有，看的是拖宽用的那根线在不在。
func (d *desk) shown() (left, right bool) {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleSplitter {
			left = left || a.Name == "左栏的宽"
			right = right || a.Name == "右栏的宽"
		}
	}
	return left, right
}

func (d *desk) columns(t *testing.T, when string, left, right bool) {
	t.Helper()
	if l, r := d.shown(); l != left || r != right {
		t.Errorf("%s：左栏开着 %v，右栏开着 %v，应当是 %v 和 %v", when, l, r, left, right)
	}
}

// monitor 是假的屏幕：记下应用要多宽，最多给到 most。真窗口的尺寸晚一步才到，测试里自己改。
type monitor struct {
	most  float32
	asked []float32
}

func (s *monitor) open(t *testing.T, width float32, saved app.Saved) *desk {
	t.Helper()
	saved.Whale = fake.Main
	var now *desk
	wide := width
	now = openWith(t, setup{w: width, h: theme.WindowHeight, saved: saved}, func(w *app.Window) {
		w.Grow = func(need float32) float32 {
			s.asked = append(s.asked, need)
			wide = max(wide, min(need, s.most))
			return wide
		}
	})
	return now
}

// toggle 按一次开关那一栏的快捷键，再让窗口变到应用要到的宽。
func (s *monitor) toggle(d *desk, key ui.Key, width float32) {
	d.press(ui.Cmd|ui.Alt, key)
	if len(s.asked) > 0 {
		d.Resize(max(width, min(s.asked[len(s.asked)-1], s.most)), theme.WindowHeight)
	}
	d.Advance(settle)
}

// 窄下来先收左栏，再收右栏，收了的不会又冒出来。拉宽时右栏先回来，然后是左栏。
func TestNarrowWindowFoldsLeftBeforeRight(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Main}})
	at := func(width float32, left, right bool) {
		t.Helper()
		d.Resize(width, 700)
		d.Advance(settle)
		d.columns(t, "宽 "+number(width), left, right)
	}
	at(bothFit, true, true)
	at(bothFit-1, false, true)
	at(rightFit, false, true)
	at(rightFit-1, false, false)
	at(theme.SidebarWidth+theme.TalkLeast, false, false)
	at(theme.WindowMinWidth, false, false)
	at(rightFit, false, true)
	at(bothFit-1, false, true)
	at(bothFit, true, true)
	// 右栏本来就不要看，左栏放得下就一直在。
	d = open(t, setup{saved: app.Saved{Whale: fake.Main, HideInspector: true}})
	at(theme.SidebarWidth+theme.TalkLeast, true, false)
	at(theme.SidebarWidth+theme.TalkLeast-1, false, false)
}

// 放不下时点开一栏，先把窗口撑宽到正好放得下，两栏都在。
func TestOpeningAColumnGrowsTheWindow(t *testing.T) {
	for _, c := range []struct {
		name  string
		saved app.Saved
		key   ui.Key
	}{
		{"开右栏", app.Saved{HideInspector: true}, ui.KeyI},
		{"开左栏", app.Saved{}, ui.KeyS},
	} {
		s := &monitor{most: 1440}
		d := s.open(t, 900, c.saved)
		s.toggle(d, c.key, 900)
		if !slices.Equal(s.asked, []float32{bothFit}) {
			t.Errorf("%s：要的宽是 %v，应当是 %v", c.name, s.asked, bothFit)
		}
		d.columns(t, c.name, true, true)
		if now := d.win.Now(); now.HideSidebar || now.HideInspector {
			t.Errorf("%s：撑得开就不该替用户收起哪一栏：%+v", c.name, now)
		}
		d.Close()
	}
}

// 从菜单推进来一页也是开右栏，一样先撑宽。
func TestPushingAPageGrowsTheWindow(t *testing.T) {
	s := &monitor{most: 1440}
	d := s.open(t, 900, app.Saved{HideInspector: true})
	d.command(t, "files")
	d.Resize(bothFit, theme.WindowHeight)
	d.Advance(settle)
	if !slices.Equal(s.asked, []float32{bothFit}) {
		t.Errorf("要的宽是 %v，应当是 %v", s.asked, bothFit)
	}
	d.columns(t, "推进来一页", true, true)
}

// 屏幕不够宽，撑到头也放不下两栏，就收起另一栏，记成用户收的。
func TestOpeningAColumnFoldsTheOtherWhenTheScreenIsFull(t *testing.T) {
	s := &monitor{most: 900}
	d := s.open(t, 900, app.Saved{HideInspector: true})
	d.columns(t, "开右栏之前", true, false)
	s.toggle(d, ui.KeyI, 900)
	d.columns(t, "开了右栏", false, true)
	if now := d.win.Now(); !now.HideSidebar || now.HideInspector {
		t.Errorf("开右栏应当把左栏记成收起：%+v", now)
	}
	s.toggle(d, ui.KeyS, 900)
	d.columns(t, "再开左栏", true, false)
	if now := d.win.Now(); now.HideSidebar || !now.HideInspector {
		t.Errorf("开左栏应当把右栏记成收起：%+v", now)
	}
}

// 右栏要看、只是太窄没露出来时点开左栏，也得真的开出来。
func TestOpeningTheSidebarWhereNeitherColumnShows(t *testing.T) {
	s := &monitor{most: rightFit - 1}
	d := s.open(t, rightFit-1, app.Saved{})
	d.columns(t, "开之前", false, false)
	s.toggle(d, ui.KeyS, rightFit-1)
	d.columns(t, "开了左栏", true, false)
}

// 连这一栏自己都放不下，照样打开，对话窄一点，但不盖住它。窗口再窄就照规矩收起。
func TestAColumnOpensEvenWhenItAloneDoesNotFit(t *testing.T) {
	s := &monitor{most: 600}
	d := s.open(t, 600, app.Saved{})
	d.columns(t, "开之前", false, false)
	s.toggle(d, ui.KeyI, 600)
	d.columns(t, "开了右栏", false, true)
	d.apart(t, "开了右栏", 600)
	s.toggle(d, ui.KeyI, 600)
	d.columns(t, "又收起", false, false)
	s.toggle(d, ui.KeyS, 600)
	d.columns(t, "开了左栏", true, false)
	d.apart(t, "开了左栏", 600)
	d.Resize(theme.WindowMinWidth, theme.WindowHeight)
	d.Advance(settle)
	d.columns(t, "再窄", false, false)
}

// 收起一栏从不改窗口的宽。
func TestClosingAColumnKeepsTheWindow(t *testing.T) {
	s := &monitor{most: 1440}
	d := s.open(t, theme.WindowWidth, app.Saved{})
	s.toggle(d, ui.KeyI, theme.WindowWidth)
	s.toggle(d, ui.KeyS, theme.WindowWidth)
	if len(s.asked) != 0 {
		t.Errorf("收起两栏时要过宽：%v", s.asked)
	}
}

// apart 查对话的框在两栏之间，哪一栏都没压着它。对话看的是输入框和审批卡片。
func (d *desk) apart(t *testing.T, when string, width float32) {
	t.Helper()
	lo, hi := float32(0), width
	var talk []ui.AccessInfo
	for _, a := range d.AccessAll() {
		switch {
		case a.Role == ui.RoleSplitter && a.Name == "左栏的宽":
			lo = a.UnclippedBounds.X + a.UnclippedBounds.W/2
		case a.Role == ui.RoleSplitter && a.Name == "右栏的宽":
			hi = a.UnclippedBounds.X + a.UnclippedBounds.W/2
		case a.Role == ui.RoleGroup && a.Name == "等你批准：把文档站默认换成英文", a.Role == ui.RoleTextField && a.Bounds.Y > theme.WindowHeight/2:
			talk = append(talk, a)
		}
	}
	if len(talk) == 0 {
		t.Fatalf("%s：没找到对话", when)
	}
	for _, a := range talk {
		if b := a.UnclippedBounds; b.X < lo-0.5 || b.X+b.W > hi+0.5 {
			t.Errorf("%s：对话里的 %q 从 %v 到 %v，两栏之间是 %v 到 %v", when, a.Name, b.X, b.X+b.W, lo, hi)
		}
	}
}

// 各种宽度、开关两栏的每一帧，对话都不在任何一栏底下。
func TestTheTalkNeverLiesUnderAColumn(t *testing.T) {
	for _, width := range []float32{theme.WindowMinWidth, 700, rightFit, 900, bothFit, theme.WindowWidth} {
		d := open(t, setup{w: width, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main}})
		d.apart(t, "宽 "+number(width), width)
		for _, key := range []ui.Key{ui.KeyI, ui.KeyS, ui.KeyI, ui.KeyS} {
			d.Key(ui.Cmd|ui.Alt, key)
			for range 60 {
				d.Frame()
				d.apart(t, "宽 "+number(width)+"，开关中", width)
			}
		}
		d.Close()
	}
}

func number(v float32) string { return strconv.Itoa(int(v)) }
