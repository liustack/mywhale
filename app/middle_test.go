package app_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// middles 是胶囊和对话各自的中线。对话看的是那张审批卡片，它和输入区一样宽。
func (d *desk) middles(t *testing.T) (capsule, talk float32) {
	t.Helper()
	capsule = center(d.capsule(t)).X
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleGroup && a.Name == "等你批准：把文档站默认换成英文" {
			talk = center(a.UnclippedBounds).X
		}
	}
	if capsule == 0 || talk == 0 {
		t.Fatalf("胶囊在 %v，对话在 %v，有一样没找到", capsule, talk)
	}
	return capsule, talk
}

// gaps 是对话的正文左右两边各空着多少，从两边栏的边算起，栏收着就从窗口的边算起。
func (d *desk) gaps(t *testing.T, width float32) (left, right float32) {
	t.Helper()
	lo, hi := float32(0), width
	var talk ui.Rect
	for _, a := range d.AccessAll() {
		switch {
		case a.Role == ui.RoleSplitter && a.Name == "左栏的宽":
			lo = max(center(a.UnclippedBounds).X, 0)
		case a.Role == ui.RoleSplitter && a.Name == "右栏的宽":
			hi = min(center(a.UnclippedBounds).X, hi)
		case a.Role == ui.RoleGroup && a.Name == "等你批准：把文档站默认换成英文":
			talk = a.UnclippedBounds
		}
	}
	if talk.W == 0 {
		t.Fatal("没找到对话里的那张卡片")
	}
	return talk.X - lo, hi - talk.X - talk.W
}

// 对话的正文在两边栏之间那块地方的正中，栏开没开、窗口多宽、右栏里推没推进来一页都一样。
func TestTalkSitsBetweenTheColumns(t *testing.T) {
	for _, width := range []float32{theme.WindowWidth, 1700} {
		for _, hideLeft := range []bool{true, false} {
			for _, hideRight := range []bool{false, true} {
				for _, page := range []bool{false, true} {
					d := open(t, setup{w: width, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideSidebar: hideLeft, HideInspector: hideRight}})
					if page {
						d.command(t, "files")
						d.Advance(settle)
					}
					if l, r := d.gaps(t, width); abs(l-r) > 0.5 {
						t.Errorf("宽 %v，左栏收着 %v，右栏收着 %v，推进来一页 %v：对话左边空 %v，右边空 %v", width, hideLeft, hideRight, page, l, r)
					}
					d.tidy(t)
					d.Close()
				}
			}
		}
	}
}

// 用快捷键开关右栏，右栏、胶囊和对话是一个动作：每一帧对话都在剩下那块地方的正中，胶囊都在对话的中线上。
// 走到一半反悔，就从此刻的位置折回去。
func TestInspectorAndTalkMoveAsOne(t *testing.T) {
	for _, width := range []float32{1240, 1400, 1536, 1720} {
		for _, hideLeft := range []bool{false, true} {
			for _, shut := range []bool{false, true} {
				d := open(t, setup{w: width, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideSidebar: hideLeft, HideInspector: shut}})
				_, home := d.middles(t)
				last := home
				slide := func(frames int) {
					t.Helper()
					d.Key(ui.Cmd|ui.Alt, ui.KeyI)
					for i := range frames {
						d.Frame()
						capsule, talk := d.middles(t)
						if abs(capsule-talk) > 0.5 {
							t.Fatalf("宽 %v，第 %d 帧胶囊在 %v，对话在 %v", width, i, capsule, talk)
						}
						if l, r := d.gaps(t, width); abs(l-r) > 1 { // 右栏收到只剩最后一个点就不画了
							t.Fatalf("宽 %v，第 %d 帧对话左边空 %v，右边空 %v", width, i, l, r)
						}
						if abs(talk-last) > 24 {
							t.Fatalf("宽 %v，第 %d 帧对话从 %v 跳到了 %v", width, i, last, talk)
						}
						last = talk
					}
				}
				slide(60)
				if moved := abs(last - home); moved != theme.InspectorWidth/2 {
					t.Errorf("宽 %v，右栏收着 %v，对话挪了 %v，应当是右栏的一半", width, shut, moved)
				}
				slide(8)
				if part := abs(last - home); part == 0 || part == theme.InspectorWidth/2 {
					t.Fatalf("宽 %v，8 帧以后对话应当还在半路，挪了 %v", width, part)
				}
				slide(60)
				slide(60)
				if last != home {
					t.Errorf("宽 %v，开关完对话从 %v 到了 %v", width, home, last)
				}
				d.Close()
			}
		}
	}
}

// 窄窗口里右栏盖在对话上，开关它，对话的框一动不动。
func TestTalkHoldsStillUnderAnInspectorThatCovers(t *testing.T) {
	d := open(t, setup{w: 900, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main}})
	card := func() ui.Rect {
		t.Helper()
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleGroup && a.Name == "等你批准：把文档站默认换成英文" {
				return a.UnclippedBounds
			}
		}
		t.Fatal("没找到对话里的那张卡片")
		return ui.Rect{}
	}
	was := card()
	for _, opens := range []bool{true, false} {
		d.Key(ui.Cmd|ui.Alt, ui.KeyI)
		for i := range 60 {
			d.Frame()
			if now := card(); now != was {
				t.Fatalf("右栏打开 %v，第 %d 帧对话从 %v 到了 %v", opens, i, was, now)
			}
		}
		if d.HasText("催问邮件.md") != opens {
			t.Fatalf("右栏应当开着 %v", opens)
		}
	}
}

// capsule 是胶囊此刻的框。它是工具栏上的标题，不是按钮。
func (d *desk) capsule(t *testing.T) ui.Rect {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleHeading && a.Bounds.Y < theme.BarHeight && a.UnclippedBounds.H == theme.Capsule {
			return a.UnclippedBounds
		}
	}
	t.Fatal("胶囊不见了")
	return ui.Rect{}
}

// inspectorButton 是窗口右上角开关右栏的那颗，名字说它此刻会做什么。
func (d *desk) inspectorButton(t *testing.T) ui.AccessInfo {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && (a.Name == "展开右栏" || a.Name == "收起右栏") {
			return a
		}
	}
	t.Fatal("没找到开关右栏的按钮")
	return ui.AccessInfo{}
}

// poke 在一点上按一下，鼠标留在那里。
func (d *desk) poke(at ui.Point) {
	d.PressButton(at, 0, 1)
	d.ReleaseButton(at, 0)
}

// 胶囊只是标题：点它、按住它，右栏不动，它自己也不缩。
func TestCapsuleIsOnlyATitle(t *testing.T) {
	for _, shut := range []bool{false, true} {
		d := open(t, setup{saved: app.Saved{Whale: fake.Main, HideInspector: shut}})
		was := d.capsule(t)
		at := center(was)
		d.PressButton(at, 0, 1)
		d.Advance(settle)
		if now := d.capsule(t); now != was {
			t.Errorf("收着 %v，按住胶囊，它从 %v 变成 %v", shut, was, now)
		}
		d.ReleaseButton(at, 0)
		d.Advance(settle)
		if d.HasText("催问邮件.md") == shut {
			t.Errorf("收着 %v，点了胶囊右栏跟着变了", shut)
		}
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleButton && a.UnclippedBounds == was {
				t.Errorf("胶囊还是个按钮：%q", a.Name)
			}
		}
		d.Close()
	}
}

// 窄窗口里右栏盖在对话上，对话不让位，胶囊也就从头到尾不动。
func TestCapsuleStaysUnderAnInspectorThatCovers(t *testing.T) {
	d := open(t, setup{w: 900, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main}})
	was := d.capsule(t)
	stay := func(when string) {
		t.Helper()
		for i := range 60 {
			d.Frame()
			if now := d.capsule(t); !near(center(now), center(was)) {
				t.Fatalf("%s第 %d 帧，胶囊从 %v 到了 %v", when, i, was, now)
			}
		}
	}
	d.poke(center(d.inspectorButton(t).Bounds))
	stay("点开以后")
	if !d.HasText("催问邮件.md") {
		t.Fatal("右栏没有盖上来")
	}
	d.MoveTo(ui.Point{X: 60, Y: 420})
	stay("鼠标走以后")
	d.press(ui.Cmd|ui.Alt, ui.KeyI)
	stay("收起以后")
}

// 拖窗口的边、收左栏的时候，胶囊跟着匀着走，不在哪个宽度上突然跳一截。
func TestCapsuleGlidesAsTheWindowGrows(t *testing.T) {
	d := open(t, setup{w: 1100, h: theme.WindowHeight})
	was, _ := d.middles(t)
	for w := float32(1104); w <= 1720; w += 4 {
		d.Resize(w, theme.WindowHeight)
		d.Frame()
		now, _ := d.middles(t)
		if now-was < 0 || now-was > 4 {
			t.Fatalf("窗口从 %v 拉到 %v，胶囊从 %v 到了 %v", w-4, w, was, now)
		}
		was = now
	}
	d.Resize(1400, theme.WindowHeight)
	d.Frame()
	was, _ = d.middles(t)
	d.Key(ui.Cmd|ui.Alt, ui.KeyS)
	for i := range 60 {
		d.Frame()
		now, _ := d.middles(t)
		if abs(now-was) > 24 {
			t.Fatalf("收左栏第 %d 帧，胶囊从 %v 跳到了 %v", i, was, now)
		}
		was = now
	}
}
