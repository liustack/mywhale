package folders

import (
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Given 是右栏「高级」里加给一头鲸鱼的那几个文件夹，每个能拿掉，末尾能再加一个。只列它自己的，
// 设置里那一页列的是所有鲸鱼的。add 打开系统的选文件夹窗口，不是在真窗口里就是 nil。
func Given(cab Cabinet, whale int64, add func()) {
	c := ui.Current()
	have := kit.Follow(cab.Watch, func() []string {
		var out []string
		for _, f := range cab.Folders() {
			if slices.Contains(f.Whales, whale) {
				out = append(out, f.Path)
			}
		}
		return out
	})
	drop := func(path string) {
		if err := cab.Drop(whale, path); err != nil {
			kit.Tell(locales.FoldersNotRemoved(), err)
			return
		}
		c.ToastAction(locales.FoldersRemoved(filepath.Base(path)), locales.CommonUndo(), func() {
			kit.Tell(locales.FoldersNotReturned(), cab.Add(whale, path))
		})
	}
	ui.For(have.Get, func(path string) string { return path }, func(path string) {
		name := filepath.Base(path)
		kit.Entry(theme.Row, func() { kit.Icon(kit.SymFolder, theme.IconRow, theme.Secondary) }, func() {
			ui.Text(name).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle().Tooltip(path)
			kit.TakeOut(name, func() { drop(path) })
		})
	})
	if add != nil {
		kit.AddLine(locales.FoldersAdd(), add)
	}
}
