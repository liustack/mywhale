package artifacts

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的产物。单击打开，右键能在访达里显示。
func Panel(fs *ui.Signal[[]File], shelf Shelf, now func() time.Time, icon func(name string) string) {
	kit.Section(kit.Artifact, "产物", func() int { return len(fs.Get()) }, func() {
		ui.For(fs, func(f File) int64 { return f.ID }, func(f File) {
			kit.Line("打开 "+f.Name, func() { kit.Tell("没打开", shelf.Open(f.ID)) }, func() {
				kit.Icon(icon(f.Name), theme.IconBar, theme.Secondary)
				ui.Text(f.Name).Style(theme.Label, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle()
				ui.Text(kit.When(f.At, now())).Style(theme.Caption, theme.Figures, s.Shrink(0))
			}).ContextMenu(func(m *ui.Menu) {
				m.Item("打开").OnClick(func() { kit.Tell("没打开", shelf.Open(f.ID)) })
				m.Item("在访达里显示").OnClick(func() { kit.Tell("没打开", shelf.Reveal(f.ID)) })
			})
		})
	})
}
