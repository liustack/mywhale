package pending

import (
	"cmp"
	"reflect"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// Page 是「等你处理」这一页：每头鲸鱼要你决定的事排成一列，在这里就能办完。
// 有一件是「当前」的，带一圈焦点，上下键换，键盘上的批准和拒绝都落在它上面，办完自动到下一件。
type Page struct {
	Items   *ui.Signal[[]Item]
	Desk    approvals.Desk
	Replies *approvals.Replies
	Board   tasks.Board
	Roster  *whales.Roster
	// Visit 去那头鲸鱼的对话，停在这一条。
	Visit func(whale, entry int64)

	at    *ui.Signal[int64]
	cards map[int64]ui.Element
}

// NewPage 做一页，办到哪一件跟着窗口记着。
func NewPage(items *ui.Signal[[]Item], desk approvals.Desk, rs *approvals.Replies, board tasks.Board, r *whales.Roster, visit func(whale, entry int64)) *Page {
	return &Page{Items: items, Desk: desk, Replies: rs, Board: board, Roster: r, Visit: visit, at: ui.NewSignal[int64](0), cards: map[int64]ui.Element{}}
}

// errand 是这一页上的一件事：要你定的，或者一头被卡住的鲸鱼，那时三样都是 nil。
type errand struct {
	key int64 // 被卡住的用鲸鱼的编号取负，和要你定的不会撞
	Item
}

func (e errand) stuck() bool { return e.key < 0 }

// errands 是全部要办的，等得最久的在前。被卡住的也要你动手才走得下去，一起算，
// 但要去它的对话里办，所以排在能当场定的后面。
func (p *Page) errands() []errand {
	var out []errand
	for _, it := range p.Items.Get() {
		out = append(out, errand{it.ID, it})
	}
	for _, k := range p.Roster.All.Get() {
		if k.State == whales.Blocked && k.Waiting == 0 {
			out = append(out, errand{-k.ID, Item{Whale: k.ID, At: k.LastAt}})
		}
	}
	slices.SortStableFunc(out, func(a, b errand) int {
		if a.stuck() != b.stuck() {
			return cmp.Compare(b.key, a.key)
		}
		return a.At.Compare(b.At)
	})
	return out
}

// Count 是一共几件。
func (p *Page) Count() int { return len(p.errands()) }

// open 是还能动手的那些：刚答过、还能反悔的不算。
func (p *Page) open() []errand {
	return slices.DeleteFunc(p.errands(), func(e errand) bool { return e.Question != nil && p.Replies.Held(e.Question.ID) })
}

// current 是当前那一件，都办完了就是零值。
func (p *Page) current() errand {
	open := p.open()
	if i := slices.IndexFunc(open, func(e errand) bool { return e.key == p.at.Get() }); i >= 0 {
		return open[i]
	}
	if len(open) > 0 {
		return open[0]
	}
	return errand{}
}

// Decides 报告当前那件是不是一句行不行：审批，或者等你验收。
func (p *Page) Decides() bool {
	e := p.current()
	return e.Request != nil || e.Task != nil
}

// Reviews 报告当前那件是不是等你验收。
func (p *Page) Reviews() bool { return p.current().Task != nil }

// Decide 替当前那件说行或不行。
func (p *Page) Decide(yes bool) error {
	e := ui.Untrack(p.current)
	switch {
	case e.Request != nil && yes:
		return p.Desk.Approve(e.Request.ID)
	case e.Request != nil:
		return p.Desk.Deny(e.Request.ID)
	case e.Task != nil && yes:
		return p.Board.Accept(e.Task.ID)
	case e.Task != nil:
		return p.Board.Return(e.Task.ID)
	}
	return nil
}

// Pick 是按数字键选当前这个问题的第 n 个。
func (p *Page) Pick(n int) {
	if q := ui.Untrack(p.current).Question; q != nil {
		p.Replies.Pick(*q, n)
	}
}

// step 换到上一件或下一件，并让它露出来。
func (p *Page) step(by int) {
	open := ui.Untrack(p.open)
	if len(open) == 0 {
		return
	}
	now := ui.Untrack(p.current).key
	i := slices.IndexFunc(open, func(e errand) bool { return e.key == now })
	p.to(open[min(max(i+by, 0), len(open)-1)].key)
}

func (p *Page) to(key int64) {
	p.at.Set(key)
	if card, ok := p.cards[key]; ok {
		card.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center, Animation: &theme.Slide})
	}
}

// View 画这一页。
func (p *Page) View() {
	// 当前那件办完了，焦点落到顶上来的下一件。
	keys := ui.NewMemoFunc(func() []int64 {
		var out []int64
		for _, e := range p.open() {
			out = append(out, e.key)
		}
		return out
	}, slices.Equal)
	var was []int64
	ui.Effect(func() {
		now, at := keys.Get(), p.at.Peek()
		i := slices.Index(was, at)
		was = now
		if len(now) == 0 || slices.Contains(now, at) {
			return
		}
		if i < 0 { // 刚打开这一页，从头一件起，不用滚
			p.at.Set(now[0])
			return
		}
		p.to(now[min(i, len(now)-1)])
	})
	ui.Shortcut(0, ui.KeyUp, func() { p.step(-1) })
	ui.Shortcut(0, ui.KeyDown, func() { p.step(1) })
	ui.Shortcut(0, ui.KeyEnter, func() { // 行不行的不认回车。被卡住的是去它那里，勾好了的是交
		switch e := ui.Untrack(p.current); {
		case e.stuck():
			p.Visit(e.Whale, e.Entry)
		case e.Question != nil:
			p.Replies.Submit(*e.Question)
		}
	})
	all := ui.NewMemoFunc(func() []int64 {
		var out []int64
		for _, e := range p.errands() {
			out = append(out, e.key)
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(all.Get()) == 0 }, func() { kit.Blank(kit.Inbox, "没有等你处理的事", "", nil) }, func() {
		ui.ScrollView().AlwaysBounce().ScrollPadding(func() (float32, float32) { return theme.BarHeight + theme.EdgeFade, theme.SM }).Label("等你处理").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(theme.BarHeight+theme.EdgeFade, theme.LG, theme.XL, theme.LG), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column))).Children(func() {
				ui.For(all, func(k int64) int64 { return k }, p.errand)
			})
		})
	})
}

// errand 是一件事：先说是谁、什么时候，再是和对话里一样的那张卡片。办完就收走，底下的顶上来。
func (p *Page) errand(key int64) {
	last := errand{}
	it := ui.NewMemoFunc(func() errand {
		for _, e := range p.errands() {
			if e.key == key {
				last = e
			}
		}
		return last // 办完了还要画着它收起来，给最后的样子
	}, func(a, b errand) bool { return reflect.DeepEqual(a, b) })
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.PaddingBottom(theme.XL),
		ui.Animate(&ui.Transition{Animation: theme.Slide, Opacity: true, Height: true}), s.Exit(s.Opacity(0), s.Collapse(true))).Children(func() {
		from := ui.Untrack(it.Get)
		p.source(from.Whale, from.Entry, from.At)
		card := ui.Column().Style(s.Width(s.Fill), s.Radius(theme.RadiusCard))
		p.cards[key] = card
		ui.OnCleanup(func() { delete(p.cards, key) })
		card.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress {
				p.at.Set(key)
			}
		})
		card.Children(func() {
			ui.DynamicOn(it.Get, func(e errand) {
				switch {
				case e.Request != nil:
					approvals.RequestCard(*e.Request, p.Desk, false, func() {})
				case e.Question != nil:
					approvals.QuestionCard(*e.Question, p.Replies, false)
				case e.Task != nil:
					tasks.Card(func() tasks.Task { return *e.Task }, p.Board, p.Roster.Now, ui.NewSignal(true), func() {})
				default:
					p.stuck(e.Whale)
				}
			})
		})
		ring := ui.NewMemo(func() bool { return p.current().key == key })
		on := ui.Untrack(ring.Get)
		card.DrawOver(func(g *ui.Painter, r ui.Rect) {
			if on {
				g.FocusRing(r, theme.RadiusCard)
			}
		})
		ui.Effect(func() { on = ring.Get(); card.Repaint() })
		card.AccessSelected(ring.Get)
	})
}

// source 说是谁、什么时候，右端去它的对话。
func (p *Page) source(whale, entry int64, at time.Time) {
	k := p.Roster.Peek(whale)
	who := ui.ButtonBase().Label("去"+k.Name+"的对话").OnClick(func() { p.Visit(whale, entry) }).Group().
		Style(s.Width(s.Fill), s.Height(theme.Pt(theme.FaceSmall)), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.Start), s.Pressed(s.Opacity(theme.Dimmed)))
	who.Children(func() {
		whales.Still(k.Look, k.Name, func() whales.State { return p.Roster.Find(whale).State }, theme.FaceSmall)
		ui.Text(k.Name).Style(theme.Headline, theme.OneLine, s.MinWidth(0))
		ui.Text(kit.When(at, p.Roster.Now())).Style(theme.Note, theme.Figures, s.Shrink(0))
		ui.Spacer()
		ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0)).Children(func() {
			ui.Text("去对话").Style(theme.Note)
			kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
		})
	})
}

// stuck 是一头被卡住的鲸鱼：被什么卡住，它最后说了什么。要你做的在它的对话里。
func (p *Page) stuck(whale int64) {
	k := p.Roster.Peek(whale)
	kit.Card(func() {
		kit.Head("exclamationmark.circle.fill", theme.Bad, p.Roster.Stuck(k), nil)
		if k.Last != "" {
			kit.Rule(theme.MD)
			kit.Entry(theme.Row, func() {}, func() { ui.Text(k.Last).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
		}
	}).Role(ui.RoleGroup).Label("被卡住：" + p.Roster.Stuck(k))
}
