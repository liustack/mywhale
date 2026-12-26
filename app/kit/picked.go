package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// 左栏和技能、连接器窗口的左列，选中的那行一个做法：一直是灰底，字照旧，点了也不变蓝，访达的边栏就是这样。
// 键盘从 Tab 走进这一列时，那行里画一圈焦点环（KeyRing），用鼠标点的不画。

// Picked 是边栏里一行的底：lit（拖着文件停在上面）是强调色，选中了是灰的，别的没有底。
func Picked(chosen, lit func() bool) func() s.Color {
	return func() s.Color {
		switch {
		case !chosen():
			return s.Transparent
		case lit():
			return theme.Chosen
		}
		return theme.Parked
	}
}

// KeyRing 在边栏选中的那行里画一圈焦点环，写在那一行的 Children 里。keys 是列表的 FocusVisible，
// 键盘从 Tab 和方向键走进这一列才是真的。行是强调色底（lit）、窗口在后面时不画。
// 焦点在列表上，不在这一行，系统的焦点环画不到这里，照它的宽和颜色自己画，贴着行的边画在里面。
func KeyRing(row ui.ListRow, keys, lit func() bool) {
	active := ui.Current().WindowActive()
	ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Radius(theme.RadiusRow),
		s.BorderWidth(theme.FocusWidth), s.BorderColor(func() s.Color {
			if row.Focused() && keys() && !lit() && active.Get() {
				return theme.Halo
			}
			return s.Transparent
		}))
}
