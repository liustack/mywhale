package kit_test

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// TestRowsInAGroupStayStillUnderThePointer 看组里点得动的行：鼠标停在上面不变色，按下去才变。
// 系统的分组列表就是这样，悬停就亮一条是网页的习惯，亮起来的那条还会顶到上下的分割线。
func TestRowsInAGroupStayStillUnderThePointer(t *testing.T) {
	rows := map[string]func(){
		"Line":        func() { kit.Line("行", theme.Row, func() {}, func() { ui.Spacer() }) },
		"EntryButton": func() { kit.EntryButton(theme.Row, "行", func() {}, func() {}, func() { ui.Spacer() }) },
		"EntryCheck": func() {
			kit.EntryCheck(theme.Row, "行", ui.NewSignal(false), func() {}, func() { ui.Spacer() })
		},
	}
	for name, row := range rows {
		for _, dark := range []bool{false, true} {
			tt := ui.NewTesterWith(func() {
				theme.Apply(ui.Current())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).Children(row)
			}, 200, 80, ui.TesterOptions{Dark: dark})
			tt.SetScale(2)
			// 行的右半边是空的，没有字也没有勾，量到的就是行的底。
			at := ui.Point{X: 150, Y: 12}
			look := func() interface{ RGBA() (r, g, b, a uint32) } {
				tt.Advance(time.Second)
				img := tt.Image()
				k := img.Bounds().Dx() / 200
				return img.At(int(at.X)*k, int(at.Y)*k)
			}
			plain := look()
			tt.MoveTo(at)
			if far(look(), plain) {
				t.Errorf("%s dark=%v：鼠标停在上面，行的底变了", name, dark)
			}
			tt.PressButton(at, 0, 1)
			if !far(look(), plain) {
				t.Errorf("%s dark=%v：按下去，行的底没变", name, dark)
			}
			tt.ReleaseButton(ui.Point{X: 150, Y: 70}, 0)
		}
	}
}
