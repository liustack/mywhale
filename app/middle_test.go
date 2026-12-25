package app_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// middles 是胶囊和对话各自的中线。对话看的是那张审批卡片，它和输入区一样宽。
func (d *desk) middles(t *testing.T) (capsule, talk float32) {
	t.Helper()
	for _, a := range d.AccessAll() {
		switch {
		case a.Role == ui.RoleButton && strings.HasSuffix(a.Name, "右栏"):
			capsule = center(a.UnclippedBounds).X
		case a.Role == ui.RoleGroup && a.Name == "等你批准：把发布渠道换成 stable":
			talk = center(a.UnclippedBounds).X
		}
	}
	if capsule == 0 || talk == 0 {
		t.Fatalf("胶囊在 %v，对话在 %v，有一样没找到", capsule, talk)
	}
	return capsule, talk
}

// 用快捷键开关右栏，胶囊和对话每一帧都在一条中线上，是一个动作。
// 对话一侧空得下整个右栏的窗口（默认的栏宽下是 1536 起），对话也一动不动，右栏开在空地上。
func TestInspectorOpensBesideTheTalk(t *testing.T) {
	for _, c := range []struct {
		width float32
		still bool // 对话动不动
	}{{1240, false}, {1400, false}, {1536, true}, {1720, true}} {
		for _, shut := range []bool{false, true} {
			d := open(t, setup{w: c.width, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideInspector: shut}})
			_, was := d.middles(t)
			slide := func() {
				t.Helper()
				last := was
				for i := range 60 {
					d.Frame()
					capsule, talk := d.middles(t)
					if abs(capsule-talk) > 0.5 {
						t.Fatalf("宽 %v，第 %d 帧胶囊在 %v，对话在 %v", c.width, i, capsule, talk)
					}
					if c.still && talk != was {
						t.Fatalf("宽 %v，第 %d 帧对话从 %v 挪到了 %v", c.width, i, was, talk)
					}
					if abs(talk-last) > 24 {
						t.Fatalf("宽 %v，第 %d 帧对话从 %v 跳到了 %v", c.width, i, last, talk)
					}
					last = talk
				}
			}
			d.Key(ui.Cmd|ui.Alt, ui.KeyI)
			slide()
			_, was = d.middles(t)
			d.Key(ui.Cmd|ui.Alt, ui.KeyI)
			slide()
			d.Close()
		}
	}
}

// capsule 是胶囊此刻的框。
func (d *desk) capsule(t *testing.T) ui.Rect {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasSuffix(a.Name, "右栏") {
			return a.UnclippedBounds
		}
	}
	t.Fatal("胶囊不见了")
	return ui.Rect{}
}

// poke 在一点上按一下，鼠标留在那里。
func (d *desk) poke(at ui.Point) {
	d.PressButton(at, 0, 1)
	d.ReleaseButton(at, 0)
}

var elsewhere = ui.Point{X: 640, Y: 420}

// free 是右端的按钮给胶囊留到哪，胶囊的右边不越过它。
func (d *desk) free(t *testing.T) float32 {
	t.Helper()
	find, ok := d.starts("在对话里找")
	if !ok {
		t.Fatal("没找到查找按钮")
	}
	return find.UnclippedBounds.X - theme.SM
}

// 点胶囊开关右栏，右栏和对话照常走，胶囊留在鼠标底下。鼠标离开了，它才滑到对话新的中线上。
// 1240 宽的时候，最宽的那种胶囊会碰到右端的按钮，差多少让多少。再宽一点就一个像素都不动。
func TestCapsuleWaitsForThePointerToLeave(t *testing.T) {
	for _, width := range []float32{1240, 1280, 1400, 1536, 1720} {
		for _, shut := range []bool{true, false} {
			for _, still := range []bool{false, true} {
				d := open(t, setup{w: width, h: theme.WindowHeight, still: still, saved: app.Saved{Whale: fake.Main, HideInspector: shut}})
				shoot := func(name string) {
					if width == theme.WindowWidth && shut && !still {
						d.shoot(t, name)
					}
				}
				was := d.capsule(t)
				shoot("capsule-1-closed")
				d.poke(center(was))
				for i := range 60 {
					d.Frame()
					// 按下时缩的那一点是绕着中点缩的，松手就长回来。
					want := min(center(was).X, d.free(t)-was.W/2)
					if width > theme.WindowWidth {
						want = center(was).X
					}
					if now := d.capsule(t); abs(center(now).X-want) > 0.01 {
						t.Fatalf("宽 %v，收着 %v，点完第 %d 帧胶囊从 %v 挪到了 %v", width, shut, i, was, now)
					}
				}
				if now := d.capsule(t); width > theme.WindowWidth && now != was {
					t.Errorf("宽 %v，收着 %v，鼠标没走，胶囊从 %v 变成了 %v", width, shut, was, now)
				}
				shoot("capsule-3-just-opened-pointer-on-it")
				last, talk := d.middles(t)
				if width < 1536 && abs(last-talk) < 1 {
					t.Errorf("宽 %v，收着 %v，对话没有让位", width, shut)
				}
				d.MoveTo(elsewhere)
				for i := range 60 {
					now, _ := d.middles(t)
					if still && now != talk {
						t.Fatalf("减弱动态效果，第 %d 帧胶囊在 %v，应当直接到 %v", i, now, talk)
					}
					if !still && abs(now-last) > 24 {
						t.Fatalf("宽 %v，鼠标走后第 %d 帧胶囊从 %v 跳到了 %v", width, i, last, now)
					}
					last = now
					d.Frame()
				}
				if now, talk := d.middles(t); abs(now-talk) > 0.5 {
					t.Errorf("宽 %v，收着 %v，鼠标走后胶囊停在 %v，对话在 %v", width, shut, now, talk)
				}
				shoot("capsule-4-pointer-gone")
				d.press(ui.Cmd|ui.Alt, ui.KeyI)
				if now, talk := d.middles(t); abs(now-talk) > 0.5 {
					t.Errorf("宽 %v，收着 %v，再用快捷键，胶囊停在 %v，对话在 %v", width, shut, now, talk)
				}
				d.press(ui.Cmd|ui.Alt, ui.KeyI)
				shoot("capsule-2-open")
				d.tidy(t)
				d.Close()
			}
		}
	}
}

// 连点两下点的是同一处：右栏回到原样，胶囊一直没动，鼠标走了也不用动。
func TestCapsuleTakesTwoClicksInOnePlace(t *testing.T) {
	for _, shut := range []bool{true, false} {
		for _, gap := range []int{0, 5, 60} { // 两下之间隔几帧
			d := open(t, setup{w: roomy, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideInspector: shut}})
			was := d.capsule(t)
			opens := func() bool { // 胶囊念的是「展开右栏」还是「收起右栏」
				return slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return strings.HasSuffix(a.Name, "，展开右栏") })
			}
			at := center(was)
			_, talk := d.middles(t)
			stay := func(n int) {
				t.Helper()
				for range n {
					d.Frame()
					if now := d.capsule(t); !near(center(now), at) {
						t.Fatalf("收着 %v，隔 %d 帧，胶囊从 %v 到了 %v", shut, gap, was, now)
					}
				}
			}
			d.poke(at)
			if opens() == shut {
				t.Fatal("第一下没有点中")
			}
			stay(gap)
			d.poke(at)
			if opens() != shut {
				t.Fatal("第二下没有点中")
			}
			stay(60)
			d.MoveTo(elsewhere)
			stay(60)
			if c, now := d.middles(t); now != talk || abs(c-talk) > 0.5 {
				t.Errorf("收着 %v，点了两下，对话从 %v 到了 %v，胶囊在 %v", shut, talk, now, c)
			}
			d.Close()
		}
	}
}

// roomy 是最宽的那种胶囊留在原地也碰不到右端按钮的窗口宽度。
const roomy = theme.WindowWidth + 40

// 胶囊还留在原地的时候换了鲸鱼、窗口变了大小、左栏开关了，不等鼠标离开就归位。
func TestCapsuleGoesHomeWhenThingsChangeAroundIt(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(*desk)
		same setup // 这么开一个新的窗口，胶囊该在哪就在哪
	}{
		{"换鲸鱼", func(d *desk) { d.win.Go(fake.Writer) }, setup{w: roomy, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Writer}}},
		{"窗口变宽", func(d *desk) { d.Resize(roomy+40, theme.WindowHeight) }, setup{w: roomy + 40, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main}}},
		{"窗口变矮", func(d *desk) { d.Resize(roomy, theme.WindowHeight-40) }, setup{w: roomy, h: theme.WindowHeight - 40, saved: app.Saved{Whale: fake.Main}}},
		{"收左栏", func(d *desk) { d.Key(ui.Cmd|ui.Alt, ui.KeyS) }, setup{w: roomy, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideSidebar: true}}},
	} {
		d := open(t, setup{w: roomy, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideInspector: true}})
		d.poke(center(d.capsule(t)))
		d.Advance(settle)
		last := center(d.capsule(t)).X
		if last != (theme.SidebarWidth+roomy)/2 {
			t.Fatalf("%s之前胶囊应当还在原地，到了 %v", c.name, last)
		}
		c.do(d)
		for i := range 60 {
			d.Frame()
			now := center(d.capsule(t)).X
			if abs(now-last) > 32 { // 左栏和欠着的那一步会赶在一起
				t.Fatalf("%s，第 %d 帧胶囊从 %v 跳到了 %v", c.name, i, last, now)
			}
			last = now
		}
		if want := center(open(t, c.same).capsule(t)).X; abs(last-want) > 0.5 {
			t.Errorf("%s以后，胶囊停在 %v，应当在 %v", c.name, last, want)
		}
		d.tidy(t)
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
	d.poke(center(was))
	stay("点开以后")
	if !d.HasText("催问邮件.md") {
		t.Fatal("右栏没有盖上来")
	}
	d.MoveTo(ui.Point{X: 60, Y: 420})
	stay("鼠标走以后")
	d.press(ui.Cmd|ui.Alt, ui.KeyI)
	stay("收起以后")
}

// 窗口刚放得下右栏的时候，留在原地的胶囊会被右栏压住：只往左让出压住的那一点，
// 右栏一收又回到原处。鼠标离开时从让到的地方接着走，不停顿也不跳。
func TestCapsuleGivesWayToTheInspector(t *testing.T) {
	const width = theme.SidebarWidth + theme.InspectorWidth + theme.TalkLeast
	d := open(t, setup{w: width, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideInspector: true}})
	was := d.capsule(t)
	at := center(was)
	d.poke(at)
	d.Advance(settle)
	now := d.capsule(t)
	if gap := d.free(t) - (now.X + now.W); abs(gap) > 0.5 || abs(now.W-was.W) > 0.01 {
		t.Errorf("胶囊从 %v 到了 %v，应当一样宽，右边到 %v", was, now, d.free(t))
	}
	if free := d.free(t); free+theme.SM+theme.Tool > width-theme.InspectorWidth {
		t.Errorf("胶囊的右边最多到 %v，查找按钮伸到了右栏上", free)
	}
	d.poke(at)
	d.Advance(settle)
	if back := d.capsule(t); back != was {
		t.Errorf("右栏收了，胶囊应当回到 %v，在 %v", was, back)
	}
	d.poke(at)
	d.Advance(settle)
	last := center(d.capsule(t)).X
	d.MoveTo(elsewhere)
	for i := range 60 {
		d.Frame()
		x := center(d.capsule(t)).X
		if x > last || last-x > 24 {
			t.Fatalf("鼠标走后第 %d 帧，胶囊从 %v 到了 %v", i, last, x)
		}
		if i == 3 && x == center(now).X {
			t.Error("鼠标走了几帧，胶囊还没动")
		}
		last = x
	}
	if c, talk := d.middles(t); abs(c-talk) > 0.5 {
		t.Errorf("胶囊停在 %v，对话在 %v", c, talk)
	}
}

// 胶囊正在滑的时候点它，它就停在鼠标底下那一处。
func TestCapsuleStopsWhereItIsCaught(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Main, HideInspector: true}})
	d.Key(ui.Cmd|ui.Alt, ui.KeyI)
	for range 6 {
		d.Frame()
	}
	at := center(d.capsule(t))
	d.PressButton(at, 0, 1)
	d.ReleaseButton(at, 0)
	d.Frame()
	caught := center(d.capsule(t))
	if abs(caught.X-at.X) > 40 {
		t.Fatalf("按下的时候在 %v，松手停在 %v", at, caught)
	}
	for i := range 60 {
		d.Frame()
		if now := center(d.capsule(t)); !near(now, caught) {
			t.Fatalf("接住以后第 %d 帧，胶囊从 %v 到了 %v", i, caught, now)
		}
	}
	d.MoveTo(elsewhere)
	d.Advance(settle)
	if c, talk := d.middles(t); abs(c-talk) > 0.5 {
		t.Errorf("胶囊停在 %v，对话在 %v", c, talk)
	}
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
