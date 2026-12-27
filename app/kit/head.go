package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// PageTop 是推进来的一页的头。它占整条工具栏，和系统设置里推进去的一页一样：没有第二条栏，底下也不画线，
// 页的内容就从工具栏底下起。画廊和单独打开的网页都用它。
type PageTop struct {
	// Lead 是左边让出多宽，给红绿灯和开关左栏的按钮。
	Lead func() float32
	// Name 是这一页的名字，About 是名字底下那一行灰字，nil 就只有名字。
	Name, About func() string
	Back        func()
	// Says 放在名字右边、按钮左边，说这一页这会儿怎么了，可以是 nil。
	Says func()
	// Tools 是右边这一页能做的事，一件一颗 ToolButton。
	Tools func()
}

// PageTalk 是在推进来的一页上跟鲸鱼说正看着的那个文件。零值是说不了。
type PageTalk struct {
	// Foot 在一页底下画给 path 的输入框，没有谁可说就什么都不画。back 把键盘还给那一页。
	Foot func(path string, back func())
	// Sign 在头上画一颗小按钮，说过话以后才有：鲸鱼在回了，点它去对话。
	Sign func()
}

// FillTool 是让一页铺满窗口、再还原的按钮。
func FillTool(filled func() bool, do func()) ui.Element {
	return FlipTool(filled, Face{"arrow.up.left.and.arrow.down.right", locales.FilesFill}, Face{"arrow.down.right.and.arrow.up.left", locales.FilesUnfill}, do)
}

// PageFoot 是推进来的一页底下那一块，贴着底，高矮由 fill 定，记在 high 里，上面的东西照着让开。
func PageFoot(high *ui.Signal[float32], fill func()) ui.Element {
	foot := ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0))
	foot.Children(fill)
	size := foot.Size()
	ui.Watch(func() ui.Size { return size.Get() }, func(now, _ ui.Size) {
		if now.Width > 0 { // 还没排过，先照原来的
			high.Set(now.Height)
		}
	})
	return foot
}

// PageHead 画 h。名字底下的一行和名字一起装在工具栏那么高里，放得下，不挪到悬停提示里。
func PageHead(h PageTop) ui.Element {
	back := locales.CommonBack()
	row := ui.Row().DragWindow().Role(ui.RoleToolbar).Label(h.Name).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight),
		s.Align(s.Center), s.Gap(theme.XS), s.PaddingRight(theme.SM), s.PaddingLeft(h.Lead), Recede())
	return row.Children(func() {
		ToolButton("chevron.left", back, h.Back).Tooltip(back + " " + ui.ShortcutText(0, ui.KeyEscape))
		ui.Column().PassThrough(true).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(h.Name).TruncateMiddle().Style(theme.Headline, theme.OneLine).Role(ui.RoleHeading)
			if h.About != nil {
				ui.Text(h.About).Style(theme.Note, theme.OneLine, theme.Figures, s.TextColor(theme.Secondary))
			}
		})
		if h.Says != nil {
			h.Says()
		}
		h.Tools()
	})
}
