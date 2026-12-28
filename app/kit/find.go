package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Finding 是在一样东西里找字：对话、PDF、文字和代码。
type Finding struct {
	Label string // 搜索框里的灰字，也是读屏念的名字
	Query *ui.Signal[string]
	// Place 是停在第几处、一共几处，从 1 数，往后（对话里是往新的）越来越大。
	Place func() (at, of int)
	Step  func(way int) // 1 去下一处，-1 去上一处
	Done  func()        // 收起来
	// Field 把搜索框交给自己管光标的那一边，比如编辑器。不用就是 nil。
	Field func(*ui.TextInputElement)
}

// FindBar 是查找条里的东西，全应用一种：搜索框，两颗箭头，第几处，「完成」。放在哪、垫什么底由用它的地方定。
// 回车去下一处，Shift 回车去上一处，Esc 按一次就收起来。
func FindBar(f Finding) ui.Element {
	return ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Role(ui.RoleToolbar).Label(f.Label).Children(func() {
		field := SearchField(f.Query, f.Label)
		field.AutoFocus()
		field.OnKey(func(k ui.KeyEvent) bool { // 搜索框自己拿 Esc 清空，得赶在它前面
			switch {
			case k.Key == ui.KeyEscape && k.Mods == 0:
				f.Done()
			case k.Key == ui.KeyEnter && k.Mods == 0:
				f.Step(1)
			case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
				f.Step(-1)
			default:
				return false
			}
			return true
		})
		if f.Field != nil {
			f.Field(field)
		}
		field.Style(s.Grow(3), s.MaxWidth(theme.Pt(theme.FindWidth)), s.MinWidth(0))
		Stepper(locales.FindPrevious(), locales.FindNext(), func() bool { _, of := f.Place(); return of > 0 }, f.Step)
		// 第几处写在两颗箭头后面，占的宽和字数无关，字多了也不会把箭头从鼠标底下挪走。
		ui.Text(func() string {
			switch at, of := f.Place(); {
			case f.Query.Get() == "":
				return ""
			case of == 0:
				return locales.CommonNotFound()
			default:
				return locales.FindPlace(at, of)
			}
		}).Style(theme.Note, theme.Figures, theme.OneLine, s.Grow(2), s.MinWidth(0)).Role(ui.RoleStatus)
		Button(locales.CommonDone, Plain, f.Done)
	})
}

// Stepper 是连在一起的两颗箭头，往上一个、往下一个，和常规按钮一样高。on 报告有没有得走。
func Stepper(above, below string, on func() bool, step func(way int)) ui.Element {
	return ui.Row().Style(s.Height(theme.Pt(theme.HeightRegular)), s.Radius(theme.RadiusControl), s.Background(theme.Fill), s.Overflow(s.Clip), s.Shrink(0)).Children(func() {
		one := func(icon, label string, way int) {
			RingInside(ui.ButtonBase().Label(label).Tooltip(label).OnClick(func() { step(way) })).Disabled(func() bool { return !on() }).
				Style(s.Width(theme.Pt(theme.HeightLarge)), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Pressed(s.Background(theme.Held)), s.Disabled(s.Opacity(theme.Dimmed))).
				Children(func() { Icon(icon, theme.IconTick, theme.Label) })
		}
		one(SymAbove, above, -1)
		ui.Box().Style(s.Width(theme.Line), s.Height(s.Fill), s.Background(theme.Separator))
		one(SymBelow, below, 1)
	})
}
