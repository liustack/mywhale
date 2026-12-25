package kit_test

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// 换页先量好再换：新的一页头一回画出来的时候，窗口已经知道它多高。
// 换到一半又点回去，停在原来那一页。
func TestAPageIsMeasuredBeforeItShows(t *testing.T) {
	tall := []float32{120, 480, 60}
	at, high := ui.NewSignal(0), ui.NewSignal[float32](0)
	painted := -1
	tt := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			kit.Pages(at, func() string { return "页" }, high, func(i int) {
				ui.Box().Style(s.Width(s.Fill), s.Height(tall[i])).Draw(func(_ *ui.Painter, _ ui.Rect) {
					if want := tall[i] + 2*theme.LG; painted >= 0 && high.Peek() != want {
						t.Errorf("画第 %d 页的时候，窗口以为它 %v 高，应当是 %v", i, high.Peek(), want)
					}
					painted = i
				})
			})
		})
	}, theme.SettingsWidth, 200)
	defer tt.Close()
	tt.Advance(time.Second)
	for _, i := range []int{1, 2, 0, 1} {
		at.Set(i)
		tt.Advance(time.Second)
		if painted != i {
			t.Errorf("换到第 %d 页，画的是第 %d 页", i, painted)
		}
	}
	at.Set(2)
	at.Set(1)
	tt.Advance(time.Second)
	if painted != 1 || high.Peek() != tall[1]+2*theme.LG {
		t.Errorf("点过去又点回来，画的是第 %d 页，%v 高", painted, high.Peek())
	}
}
