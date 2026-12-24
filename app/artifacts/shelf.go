package artifacts

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Thumb 是文件的小方块图标。
func Thumb(icon string) {
	ui.Box().Style(s.Size(theme.LineRow), s.Radius(theme.RadiusControl), s.Background(theme.Canvas), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).
		Children(func() { kit.Icon(icon, theme.IconBar, theme.Secondary) })
}
