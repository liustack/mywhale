package kit_test

import (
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
