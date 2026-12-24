package pending

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// Page 是「等你处理」这一页：每头鲸鱼要你决定的事排成一列，在这里就能办完。
type Page struct {
	Items  *ui.Signal[[]Item]
	Desk   approvals.Desk
	Board  tasks.Board
	Roster *whales.Roster
	// Visit 去那头鲸鱼的对话，停在这一条。
	Visit func(whale, entry int64)
}

// View 画这一页。
func (p *Page) View() {
	ui.Show(func() bool { return len(p.Items.Get()) == 0 }, p.clear, func() {
		ui.ScrollView().AlwaysBounce().Label("等你处理").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(theme.BarHeight+theme.XL, theme.XL, theme.XXL, theme.XL), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column))).Children(func() {
				ui.For(p.Items, func(it Item) int64 { return it.ID }, p.item)
			})
		})
	})
}

func (p *Page) clear() {
	kit.Blank(kit.Inbox, "没有要你处理的事", "")
}

// item 是一件事：先说是谁、什么时候，再是和对话里一样的那张卡片。办完就收走，底下的顶上来。
func (p *Page) item(it Item) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.PaddingBottom(theme.XL),
		ui.Animate(&ui.Transition{Animation: theme.Slide, Opacity: true, Height: true}), s.Exit(s.Opacity(0), s.Collapse(true))).Children(func() {
		k := p.Roster.Peek(it.Whale)
		who := ui.ButtonBase().Label("去"+k.Name+"的对话").OnClick(func() { p.Visit(it.Whale, it.Entry) }).
			Style(s.Gap(theme.SM), s.Height(theme.Pt(theme.Control)), s.Padding(0, theme.SM), s.Margin(0, 0, 0, -theme.SM), s.Radius(theme.RadiusControl), s.AlignSelf(s.Start), s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed)))
		who.Children(func() {
			whales.Face(k.Look, k.Name, func() whales.State { return p.Roster.Find(it.Whale).State }, theme.FaceInline)
			ui.Text(k.Name).Style(theme.Small, s.FontWeight(s.Medium), s.TextColor(theme.Text))
			ui.Text(kit.When(it.At, p.Roster.Now())).Style(theme.Caption, theme.Figures)
			kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
		})
		switch {
		case it.Request != nil:
			approvals.RequestCard(*it.Request, p.Desk, false, func() bool { return false })
		case it.Question != nil:
			approvals.QuestionCard(*it.Question, p.Desk, false)
		default:
			tasks.Card(func() tasks.Task { return *it.Task }, p.Board, p.Roster.Now)
		}
	})
}
