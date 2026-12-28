package kit_test

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// folded 是一页：几种就地展开的，底下垫一行，看它被推到哪。
func folded(t *testing.T, calm bool, draw func(open *ui.Signal[bool])) (d *ui.Tester, open *ui.Signal[bool], under func() float32) {
	open = ui.NewSignal(false)
	d = ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		ui.Column().Style(s.Width(400)).Children(func() {
			draw(open)
			ui.Text("底下").Role(ui.RoleStatus).Label("底下")
		})
	}, 400, 600, ui.TesterOptions{ReduceMotion: calm})
	t.Cleanup(d.Close)
	return d, open, func() float32 {
		a, ok := d.AccessByRole(ui.RoleStatus, "底下")
		if !ok {
			t.Fatal("底下那行不见了")
		}
		return a.Bounds.Y
	}
}

// 就地展开只有一种动法：底下的东西高度从零长到位，收起来照原路回去。不管是哪一处展开的。
func TestUnfoldingGrowsIntoPlace(t *testing.T) {
	inside := func() { ui.Box().Style(s.Width(s.Fill), s.Height(100)) }
	for name, draw := range map[string]func(open *ui.Signal[bool]){
		"Unfold":  func(open *ui.Signal[bool]) { kit.Unfold(open, "逐个设置", inside) },
		"Details": func(open *ui.Signal[bool]) { kit.Details(open, "详情", inside) },
		"More":    func(open *ui.Signal[bool]) { kit.More(open, inside) },
		"Tuck":    func(open *ui.Signal[bool]) { kit.Tuck(open, "怎么算做成", inside) },
		"Reveal":  func(open *ui.Signal[bool]) { kit.Reveal(open.Get, inside) },
		"Section": func(open *ui.Signal[bool]) {
			kit.Section("支线", func() []int { return []int{1, 2, 3, 4, 5} }, func(i int) int64 { return int64(i) },
				func(int) string { return "全部" }, func(int) { kit.Still(theme.Row, func() {}) })
		},
	} {
		d, open, under := folded(t, false, draw)
		was := false
		turn := func() {
			if name != "Section" {
				open.Set(!open.Peek())
				d.Frame()
				return
			}
			d.Click(map[bool]string{false: "全部", true: "收起"}[was])
			was = !was
			d.Frame()
		}
		shut := under()
		turn()
		start := under()
		d.Advance(theme.Settle)
		done := under()
		if start > shut+(done-shut)/2 || done < shut+2*theme.Row {
			t.Errorf("%s：从 %v 一下子跳到 %v，应当慢慢长到 %v", name, shut, start, done)
		}
		turn()
		back := under()
		d.Advance(theme.Settle)
		if back < shut+(done-shut)/2 || under() != shut {
			t.Errorf("%s：收起时从 %v 一下子跳到 %v，停在 %v，应当慢慢回到 %v", name, done, back, under(), shut)
		}
	}
}

// 开着「减少动态效果」，或者一画出来就是开着的，都直接在那里。
func TestUnfoldingIsAtOnceWhereMotionHasNoPlace(t *testing.T) {
	inside := func() { ui.Box().Style(s.Width(s.Fill), s.Height(100)) }
	d, open, under := folded(t, true, func(open *ui.Signal[bool]) { kit.Unfold(open, "逐个设置", inside) })
	open.Set(true)
	d.Frame()
	now := under()
	d.Advance(theme.Settle)
	if now != under() {
		t.Errorf("减少动态效果时停在半路 %v，应当直接到 %v", now, under())
	}
	d, _, under = folded(t, false, func(open *ui.Signal[bool]) {
		open.Set(true)
		kit.Unfold(open, "逐个设置", inside)
	})
	now = under()
	d.Advance(time.Second)
	if now != under() {
		t.Errorf("一打开就该摊着的，从 %v 长到 %v", now, under())
	}
}

// Excerpt 收着时露头几行，头上那一行和别处就地展开的一样：箭头，读屏听得到收着还是开着，高度慢慢长到位，点完还在鼠标底下。
func TestAnExcerptOpensLikeEverythingElse(t *testing.T) {
	const least = 100
	draw := func(tall float32) func(open *ui.Signal[bool]) {
		return func(open *ui.Signal[bool]) {
			kit.Excerpt(open, "怎么做", true, least, func() {}, func() { ui.Box().Style(s.Width(s.Fill), s.Height(tall)) })
		}
	}
	d, open, under := folded(t, false, draw(300))
	d.Advance(time.Second)
	head := func() ui.AccessInfo {
		a, ok := d.AccessByRole(ui.RoleButton, "怎么做")
		if !ok || !slices.Contains(d.Texts(), "chevron.right") {
			t.Fatalf("没有带箭头的头：%q", d.Texts())
		}
		return a
	}
	shut, was := under(), head()
	if was.Expanded || shut < least || shut > least+theme.Row+2*theme.MD {
		t.Errorf("收着时念成 %+v，底下那行在 %v", was, shut)
	}
	if err := d.Click("怎么做"); err != nil {
		t.Fatal(err)
	}
	start := under()
	d.Advance(theme.Settle)
	if now := head(); !open.Peek() || !now.Expanded || now.Bounds != was.Bounds {
		t.Errorf("点开以后念成 %+v，原来在 %v", now, was.Bounds)
	}
	if done := under(); done != shut+200 || start > shut+100 {
		t.Errorf("从 %v 到 %v，刚点完在 %v，应当慢慢长 200", shut, done, start)
	}
	open.Set(false)
	d.Advance(theme.Settle)
	if under() != shut {
		t.Errorf("收起来停在 %v，应当是 %v", under(), shut)
	}

	// 本来就放得下的没有这个头，猜错了也只错第一帧。
	d, _, under = folded(t, false, draw(80))
	d.Advance(time.Second)
	if _, ok := d.AccessByRole(ui.RoleButton, "怎么做"); ok || under() != 80+2*theme.MD+2*theme.XS {
		t.Errorf("都看得见了还能展开：%q，底下那行在 %v", d.Texts(), under())
	}
}
