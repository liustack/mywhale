package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// RoundButton 是输入区和卡片上的圆按钮：停、发送、加号。k 和 Button 的一样：Plain 灰底，Prominent 强调色底，
// Quiet 平常没有底，鼠标停上去才有。会变的给一个函数，按钮还是那一颗，焦点不丢。draw 画里面的记号。
func RoundButton[V ui.StringValue, K Kind | func() Kind](label V, k K, draw func()) ui.Element {
	kind, _ := any(k).(func() Kind)
	if kind == nil {
		kind = func() Kind { return any(k).(Kind) }
	}
	lit := Lit()
	return ui.ButtonBase().Label(label).Style(s.Size(theme.HeightLarge), s.Radius(theme.RadiusRound), s.Shrink(0), s.Dynamic(func() s.Attr {
		switch kind() {
		case Prominent:
			return s.Of(s.Background(lit()), s.Pressed(s.Background(theme.Pushed)))
		case Quiet:
			return s.Of(s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
		}
		return s.Of(s.Background(theme.Fill), s.Pressed(s.Background(theme.Held)))
	}), s.Disabled(s.Background(theme.Fill))).Children(draw) // 按不了的主按钮和别的一样灰
}

// StopButton 是停下一件事的按钮：灰圆底上一个黑方块，和输入区那颗一样。
func StopButton(label string, do func()) ui.Element {
	return RoundButton(label, Plain, StopMark).Tooltip(label).OnClick(do)
}

// StopMark 是停的记号，一个黑方块。
func StopMark() {
	ui.Box().Style(s.Size(theme.StopSquare), s.Radius(theme.Hair), s.Background(theme.Label))
}
