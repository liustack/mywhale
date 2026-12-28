package kit_test

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// TestRowsInAGroupStayStillUnderThePointer 看组里点得动的行：鼠标停在上面、按下去都不变色，点了照样做事。
// 系统设置里的分组列表就是这样，亮起来的那条会顶到上下的分割线。
func TestRowsInAGroupStayStillUnderThePointer(t *testing.T) {
	done := 0
	do := func() { done++ }
	rows := map[string]func(){
		"Line":        func() { kit.Line("行", theme.Row, do, func() { ui.Spacer() }) },
		"EntryButton": func() { kit.EntryButton(theme.Row, "行", do, func() {}, func() { ui.Spacer() }) },
		"EntryCheck": func() {
			kit.EntryCheck(theme.Row, "行", ui.NewSignal(false), do, func() { ui.Spacer() })
		},
	}
	for name, row := range rows {
		for _, dark := range []bool{false, true} {
			done = 0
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
			if far(look(), plain) {
				t.Errorf("%s dark=%v：按下去，行的底变了", name, dark)
			}
			tt.ReleaseButton(at, 0)
			tt.Advance(time.Second)
			if done != 1 {
				t.Errorf("%s dark=%v：点了一下，做了 %d 次", name, dark, done)
			}
		}
	}
}

// 一行字的行都是 Row，两行字的都是 RowTall，右边有没有按钮、是哪一种都一样高，字放大缩小也一样。
// 一组里有的行高出几点，看着就是歪的。
func TestRowsAreTheSameHeightWhateverTheyHold(t *testing.T) {
	do, menu := func() {}, func(*ui.Menu) {}
	name := func() { ui.Text("一行").Style(theme.Body, theme.OneLine, s.Grow(1)) }
	ends := map[string]func(){
		"什么都没有":         do,
		"Button":        func() { kit.Button("启用", kit.Plain, do) },
		"MenuButton":    func() { kit.MenuButton("更多", kit.Plain, menu) },
		"PopUp":         func() { kit.PopUp("改文件", func() string { return "只看不改" }, menu) },
		"Toggle":        func() { kit.Toggle(ui.NewSignal(true), "开", do) },
		"Segments":      func() { kit.Segments(ui.NewSignal(0), "类型", "做事", "提醒") },
		"QuietIcon":     func() { kit.QuietIcon("plus", "添加", do) },
		"Field":         func() { kit.Field(ui.NewSignal(""), "名字") },
		"TimeOfDay":     func() { kit.TimeOfDay(ui.NewSignal(now)) },
		"ShortcutField": func() { kit.ShortcutField(ui.NewSignal(ui.KeyShortcut{}), "快捷键", func(bool) {}, do) },
	}
	for _, size := range theme.TextSizes {
		for end, fn := range ends {
			rows := map[string]struct {
				want float32
				draw func()
			}{
				"Still":       {theme.Row, func() { kit.Still(theme.Row, func() { name(); fn() }) }},
				"Entry":       {theme.Row, func() { kit.Entry(theme.Row, do, func() { name(); fn() }) }},
				"Setting":     {theme.Row, func() { kit.Setting("一行", func() string { return "" }, fn) }},
				"Setting，两行字": {theme.RowTall, func() { kit.Setting("一行", func() string { return "底下一句" }, fn) }},
			}
			for row, c := range rows {
				tt := ui.NewTesterWith(func() {
					theme.ApplyAt(ui.Current(), func() float32 { return size })
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleGroup).Label("这一行").Children(c.draw)
					})
				}, 600, 200, ui.TesterOptions{})
				a, _ := tt.AccessByRole(ui.RoleGroup, "这一行")
				if want := c.want * size / theme.SizeBody; a.Bounds.H < want-0.5 || a.Bounds.H > want+0.5 {
					t.Errorf("%s 里放 %s，%v 号字：高 %v，应当是 %v", row, end, size, a.Bounds.H, want)
				}
				tt.Close()
			}
		}
	}
}

// 只读的名字配值，后面那一点放不下就换到下一行，不把值挤没。
func TestAPairKeepsItsValueWhole(t *testing.T) {
	for _, wide := range []float32{400, 160} {
		tt := ui.NewTester(func() {
			theme.Apply(ui.Current())
			ui.Column().Style(s.Width(wide)).Children(func() {
				kit.Pair(func() string { return "Limit" }, func() string { return "2M tokens" }, theme.Body, theme.FormLabel, func() {
					ui.Text("Usual limit").Style(theme.Note, theme.OneLine, s.Shrink(0))
				})
			})
		}, 400, 200)
		value, _ := tt.Find("2M tokens")
		more, _ := tt.Find("Usual limit")
		if value.H > theme.SizeBody*1.5 || value.W < 50 {
			t.Errorf("%v 宽的一栏里，值被挤成 %v", wide, value)
		}
		if beside := more.X > value.X+value.W; beside != (wide == 400) || !beside && (more.X != value.X || more.Y < value.Y+value.H) {
			t.Errorf("%v 宽的一栏里，值在 %v，后面那一点在 %v", wide, value, more)
		}
		tt.Close()
	}
}
