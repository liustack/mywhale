package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// TabItem 是设置窗口顶上的一颗标签。
type TabItem struct {
	Icon string
	Name func() string
}

// Tabs 是设置窗口顶上的一条，照系统设置窗口的工具栏：标题在上，底下一排标签，图标在上字在下，整排居中，
// 选中的一颗垫一片玻璃，图标和字是强调色。左右键换页，Tab 只停一站。at 是选中的第几颗，label 是读屏念的这一排叫什么。
// 尺寸和颜色是对着 macOS 27.3 上一扇真的设置窗口的截图量的。
func Tabs(at *ui.Signal[int], label string, title func() string, items []TabItem) ui.Element {
	active := ui.Current().WindowActive()
	bar := ui.Column().DragWindow().Style(s.Width(s.Fill), s.Height(theme.TabBar), s.Shrink(0), s.Align(s.Center), s.Background(theme.TabGround)).DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - theme.Hairline, W: r.W, H: theme.Hairline}, theme.Separator, 0)
	})
	return bar.Children(func() {
		ui.Row().Style(s.Height(theme.TabTop), s.Align(s.Center), s.Shrink(0), Recede()).Children(func() {
			ui.Text(title).Style(theme.Headline, theme.OneLine).Role(ui.RoleHeading)
		})
		row := ui.TabsBase(at)
		row.List.Label(label).Style(s.Height(theme.TabHigh), Recede()).Children(func() {
			for i, it := range items {
				chosen := func() bool { return at.Get() == i }
				ink := func() s.Color {
					if chosen() && active.Get() {
						return theme.Accent
					}
					return theme.Secondary
				}
				tab := row.Tab().Label(it.Name)
				tab.Style(s.Direction(s.Vertical), s.MinWidth(theme.TabLeast), s.Height(s.Fill), s.Padding(0, theme.TabInset), s.Gap(theme.TabGap), s.Align(s.Center), s.Justify(s.Center), s.Radius(theme.RadiusRow), s.Pressed(s.Background(theme.Fill)))
				tab.Draw(func(p *ui.Painter, r ui.Rect) {
					if ui.Untrack(chosen) {
						pane(p, r)
					}
				})
				ui.Effect(func() { chosen(); tab.Repaint() })
				tab.Children(func() {
					ui.Row().Style(s.Height(theme.TabIcon), s.Align(s.Center)).Children(func() {
						ui.DynamicOn(ink, func(c s.Color) { Icon(it.Icon, theme.IconTool, c) })
					})
					ui.Text(it.Name).Style(theme.Note, theme.OneLine, s.TextColor(ink))
				})
			}
		})
	})
}

// pane 是选中那颗标签底下的玻璃：一层淡淡的底，上沿一道亮边，到半腰就没了。
func pane(p *ui.Painter, r ui.Rect) {
	p.Fill(r, theme.TabPane, theme.RadiusRow)
	const bands = 8
	h := r.H / 2 / bands
	for i := range bands { // 一段比一段淡，不在半腰断掉
		p.Clip(ui.Rect{X: r.X, Y: r.Y + h*float32(i), W: r.W, H: h}, 0, func() {
			p.Border(r, theme.TabRim.Alpha(1-float32(i)/bands), theme.Line, theme.RadiusRow)
		})
	}
	p.Border(r, theme.TabEdge, theme.Hairline, theme.RadiusRow)
}
