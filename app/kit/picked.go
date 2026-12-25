package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/liustack/mywhale/theme"
)

// Picked 是左栏里一行的底：选中了而键盘正在它上面是强调色，键盘在别处是灰的，没选中就没有底。
func Picked(chosen, focused func() bool) func() s.Color {
	return func() s.Color {
		switch {
		case !chosen():
			return s.Transparent
		case focused():
			return theme.Chosen
		}
		return theme.Parked
	}
}
