package artifacts

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的产物。单击打开，空格快速查看，能拖到访达和别的应用。
func Panel(fs *ui.Signal[[]File], shelf Shelf, peek *Peek, now func() time.Time, icon func(name string) string) {
	kit.Section(kit.Artifact, "产物", func() int { return len(fs.Get()) }, func() {
		ui.For(fs, func(f File) int64 { return f.ID }, func(f File) {
			row := kit.Line("打开 "+f.Name, func() { kit.Tell("没打开", shelf.Open(f.ID)) }, func() {
				kit.Icon(icon(f.Name), theme.IconBar, theme.Secondary)
				ui.Text(f.Name).Style(theme.Label, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle()
				ui.Text(kit.When(f.At, now())).Style(theme.Caption, theme.Figures, s.Shrink(0))
			})
			Handle(row, f, shelf, peek, fs.Peek)
			peek.row(f.ID, row)
		})
	})
}
