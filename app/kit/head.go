package kit

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// PageTop 是推进来的一页的头。它占整条工具栏，和系统设置里推进去的一页一样：没有第二条栏，底下也不画线，
// 页的内容就从工具栏底下起。画廊、网页、支线、右栏里推进来的页都用它。
type PageTop struct {
	// Lead 是左边让出多宽，给红绿灯和开关左栏的按钮，nil 就是平常的 SM。
	// Trail 是右边让出多宽，给钉在窗口右上角的按钮。
	Lead, Trail func() float32
	// Name 是这一页的名字，About 是名字底下那一行灰字，nil 就只有名字。
	Name, About func() string
	// File 是说名字是个文件名：写不下截中间，留着扩展名。别的名字写不下折成两行，还不下才截尾。
	File bool
	// Back 离开这一页。
	Back func()
	// Shut 是底下没有上一层时怎么叫离开它（「关上产物列表」）：左边那颗就是叉，不是箭头，位置不变。
	Shut string
	// Says 放在名字右边、按钮左边，说这一页这会儿怎么了，可以是 nil。
	Says func()
	// Tools 是右边这一页能做的事，一件一颗 ToolButton，没有好图标的用一颗文字按钮，可以是 nil。
	Tools func()
}

// PageHead 画 h。名字底下的一行和名字一起装在工具栏那么高里，放得下，不挪到悬停提示里。
func PageHead(h PageTop) ui.Element {
	row := ui.Row().DragWindow().Role(ui.RoleToolbar).Label(h.Name).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight),
		s.Align(s.Center), s.Gap(theme.XS), s.Dynamic(func() s.Attr { return s.Padding(0, max(gap(h.Trail), theme.SM), 0, max(gap(h.Lead), theme.SM)) }), Recede())
	return row.Children(func() {
		symbol, leave := "chevron.left", cmp.Or(h.Shut, locales.CommonBack())
		if h.Shut != "" {
			symbol = "xmark"
		}
		ToolButton(symbol, leave, h.Back).Tooltip(leave + " " + ui.ShortcutText(0, ui.KeyEscape))
		ui.Column().PassThrough(true).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			name := ui.Text(h.Name).Style(theme.PageTitle).Role(ui.RoleHeading)
			switch {
			case h.File:
				name.TruncateMiddle().Style(theme.OneLine)
			case h.About != nil:
				name.Style(theme.OneLine)
			default:
				name.Style(s.MaxLines(func() int { // 字放大以后两行比这一条还高，只好截断
					if 2*theme.PageLine*theme.Ratio() > theme.BarHeight {
						return 1
					}
					return 2
				}))
			}
			name.TooltipTruncated()
			if h.About != nil {
				ui.Text(h.About).Style(theme.Note, theme.OneLine, theme.Figures, s.TextColor(theme.Secondary))
			}
		})
		if h.Says != nil {
			h.Says()
		}
		if h.Tools != nil {
			h.Tools()
		}
	})
}

func gap(of func() float32) float32 {
	if of == nil {
		return 0
	}
	return of()
}
