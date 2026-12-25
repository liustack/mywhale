package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// StopButton 是停下一件事的按钮：灰圆底上一个黑方块，和输入区那颗一样。
func StopButton(label string, do func()) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).OnClick(do).Style(
		s.Size(theme.HeightLarge), s.Radius(theme.RadiusRound), s.Shrink(0), s.Background(theme.Fill), s.Pressed(s.Background(theme.Held)))
	b.Children(func() { ui.Box().Style(s.Size(theme.StopSquare), s.Radius(theme.Hair), s.Background(theme.Label)) })
	return b
}
