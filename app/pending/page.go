package pending

import (
	"reflect"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Page 是「需要你的」这一页：每头鲸鱼要你决定的事排成一列，在这里就能办完。
// 有一件是「当前」的，带一圈焦点，上下键换，键盘上的批准和拒绝都落在它上面，办完自动到下一件。
type Page struct {
	Items   *ui.Signal[[]Item]
	Desk    approvals.Desk
	Replies *approvals.Replies
	Board   tasks.Board
	Roster  *whales.Roster
	Peek    *files.Peek
	// Peeks 让每件事头上的头像和名字点得开那头的概览，nil 就只画着。
	Peeks *whales.Peeks
	// Visit 去那头鲸鱼的对话，停在这一条。
	Visit func(whale, entry int64)
	// Work 推进来一个任务自己的那一页，任务里的事从这里去。nil 就只去对话。
	Work func(task int64)
	// Stopped 画一件被停用了的例行任务，和对话里的是同一张卡片。
	Stopped func(r approvals.Request, desk approvals.Desk)
	// Purse 和 Day 是花费：今天的上限到了、停下了几件时，这里多一张就地放宽的卡片。Day 是 nil 就没有它。
	Purse spending.Purse
	Day   func() spending.Today
	// Say 替你在一头鲸鱼的对话里说一句，带上 files，和在它的输入框里发出去是同一条路。没交出去就说一声，返回 false。
	Say func(whale int64, text string, files []string) bool
	// Take 收下拖到一张卡片上、要交给一头鲸鱼的，和拖到它的对话上一样：文件夹挂到它的目标上，
	// 应用自己的、读不了的说一声。给回要跟着话交出去的那些文件。
	Take func(whale int64, paths []string) []string
	// Halts 是挡住一头停住了的鲸鱼的那个毛病，它自己说了被什么卡住的是 None。
	// Fix 做它的下一步，和对话里那一行的按钮是同一件事。
	Halts func(whale int64) health.Problem
	Fix   func(whale int64, p health.Problem)
	// Instead 是换模型那张菜单，选的模型用不了时那颗按钮就是它。
	Instead func(whale int64) func(m *ui.Menu)

	at   *ui.Signal[spot]
	keys *ui.Signal[bool] // 键盘走到过当前那件，才给它画一圈
	// unfolded 是小鲸对话底下展开着的那张卡片是哪头鲸鱼的，0 是都收着。见 Digest。
	unfolded *ui.Signal[int64]
	// blocks 是每件事画出来的整块：谁在问的那一行，和底下的卡片。
	blocks map[spot]ui.Element
	list   ui.Element
	seen   *ui.ScrollState
	c      *ui.Context
	later  func() // 等收完再滚的那一次，叫它就不滚了
}

// NewPage 做一页，办到哪一件跟着窗口记着。
func NewPage(items *ui.Signal[[]Item], desk approvals.Desk, rs *approvals.Replies, board tasks.Board, r *whales.Roster) *Page {
	return &Page{Items: items, Desk: desk, Replies: rs, Board: board, Roster: r, at: ui.NewSignal(spot{}), keys: ui.NewSignal(false), unfolded: ui.NewSignal[int64](0), blocks: map[spot]ui.Element{}, seen: ui.NewScrollState()}
}

// spot 认得出这一页上的一件：要你定的那一件，被卡住的那头鲸鱼，或者今天的上限。
type spot struct {
	Key
	stuck int64
	day   bool
}

// errand 是这一页上的一件事：要你定的，或者一头被卡住的鲸鱼，那时三样都是 nil。
type errand struct {
	key spot
	Item
}

func (e errand) stuck() bool { return e.key.stuck != 0 }

// errands 是全部要办的，等得最久的在前。被卡住要你给东西的也一起算，
// 但要去它的对话里办，所以排在能当场定的后面。
func (p *Page) errands() []errand {
	var out []errand
	if p.Day != nil {
		if t := p.Day(); t.Over() && t.Held > 0 { // 一天只有一道，挡着好几件，排在最前
			out = append(out, errand{key: spot{day: true}})
		}
	}
	for _, it := range p.Items.Get() {
		out = append(out, errand{spot{Key: it.Key()}, it})
	}
	for _, k := range p.Roster.All.Get() {
		if k.State == whales.Blocked && k.Waiting == 0 && p.Roster.Wants(k) {
			out = append(out, errand{spot{stuck: k.ID}, Item{Whale: k.ID, At: k.LastAt}})
		}
	}
	slices.SortStableFunc(out, func(a, b errand) int {
		if a.stuck() != b.stuck() {
			return cmpBool(a.stuck(), b.stuck())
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

// Decides 报告当前那件是不是一句行不行。
// 卡住、没守住的不是，它们等你回一句。
func (p *Page) Decides() bool { r := p.current().Request; return r != nil && r.Answers() }

// Approves 报告快捷键能不能批准当前那件。批准了就收不回来的不行，要去点那颗红字的按钮。
func (p *Page) Approves() bool { return p.Decides() && !p.current().Request.Final() }

// Decide 替当前那件说行或不行。
func (p *Page) Decide(yes bool) error {
	r := ui.Untrack(p.current).Request
	p.keys.Set(true) // 接着办的下一件看得见是哪张
	switch {
	case r == nil || !r.Answers():
		return nil
	case yes:
		return p.Desk.Approve(r.ID)
	}
	return p.Desk.Deny(r.ID)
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
	p.keys.Set(true)
	p.to(open[min(max(i+by, 0), len(open)-1)].key, 0)
}

// cmpBool 把 false 排在 true 前面。
func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// Show 把一件换成当前的那件，露出来。这一页还没画过，打开时就停在它上面。
func (p *Page) Show(k Key) {
	if p.c == nil {
		p.at.Set(spot{Key: k})
		return
	}
	p.to(spot{Key: k}, theme.Settle)
}

// to 换到一件，连「谁在问」那一行一起露出来。本来就看得全的不滚，要滚就停在正中，
// 一屏放不下的从头露起。wait 是等多久再滚：上面那件正在收起来，底下的会自己顶上来，收完才知道差多少。
func (p *Page) to(key spot, wait time.Duration) {
	p.at.Set(key)
	if p.later != nil {
		p.later()
	}
	p.later = p.c.After(wait, func() { p.reveal(key) })
}

func (p *Page) reveal(key spot) {
	block, ok := p.blocks[key]
	if !ok {
		return
	}
	all, b := p.list.Bounds(), block.Bounds()
	b.H -= theme.XL // 底下那段留白不算
	top, room := all.Y+theme.BarHeight, all.H-theme.BarHeight
	if b.Y >= top+theme.SM && b.Y+b.H <= top+room-theme.SM {
		return
	}
	p.seen.ScrollTo(0, ui.Untrack(p.seen.Y)+b.Y-top-max((room-b.H)/2, theme.EdgeFade), theme.Slide)
}

// View 画这一页。
func (p *Page) View() {
	p.c = ui.Current()
	// 当前那件办完了，焦点落到顶上来的下一件。
	keys := ui.NewMemoFunc(func() []spot {
		var out []spot
		for _, e := range p.open() {
			out = append(out, e.key)
		}
		return out
	}, slices.Equal)
	ui.WatchFunc(keys.Get, func(now, was []spot) {
		at := p.at.Peek()
		if len(now) == 0 || slices.Contains(now, at) {
			return
		}
		i := slices.Index(was, at)
		if i < 0 { // 刚打开这一页，从头一件起，不用滚
			p.at.Set(now[0])
			return
		}
		p.to(now[min(i, len(now)-1)], theme.Shrunk)
	}, slices.Equal)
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
	all := ui.NewMemoFunc(func() []spot {
		var out []spot
		for _, e := range p.errands() {
			out = append(out, e.key)
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(all.Get()) == 0 }, func() { kit.Blank(kit.Inbox, locales.InboxEmpty(), "", nil) }, func() {
		p.list = ui.ScrollView().TrackScroll(p.seen).AlwaysBounce().ScrollPadding(func() (float32, float32) { return theme.BarHeight + theme.EdgeFade, theme.SM }).Label(locales.SidebarInbox).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(theme.BarHeight+theme.EdgeFade, theme.LG, theme.XL, theme.LG), s.Align(s.Center)).ScrollbarInsets(s.Pad(theme.BarHeight, 0, 0, 0))
		p.list.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column))).Children(func() {
				ui.For(all, func(k spot) spot { return k }, p.errand)
			})
		})
	})
}

// errand 是一件事：先说是谁、什么时候，再是和对话里一样的那张卡片。办完就收走，底下的顶上来。
func (p *Page) errand(key spot) {
	last := errand{}
	it := ui.NewMemoFunc(func() errand {
		for _, e := range p.errands() {
			if e.key == key {
				last = e
			}
		}
		return last // 办完了还要画着它收起来，给最后的样子
	}, func(a, b errand) bool { return reflect.DeepEqual(a, b) })
	block := ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.PaddingBottom(theme.XL),
		ui.Animate(&ui.Transition{Animation: theme.Slide, Opacity: true, Height: true}), s.Exit(s.Opacity(0), s.Collapse(true)))
	p.blocks[key] = block
	ui.OnCleanup(func() { delete(p.blocks, key) })
	block.Children(func() {
		from := ui.Untrack(it.Get)
		if !key.day { // 今天的上限不是哪头鲸鱼的事
			p.source(from.Item)
		}
		card := ui.Column().Style(s.Width(s.Fill), s.Radius(theme.RadiusCard))
		card.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress {
				p.at.Set(key)
				p.keys.Set(false)
			}
		})
		card.Children(func() { ui.DynamicOn(it.Get, p.card) })
		now := ui.NewMemo(func() bool { return p.current().key == key })
		ring := ui.NewMemo(func() bool { return now.Get() && p.keys.Get() }) // 鼠标来的不画，跟系统的焦点环一样
		on := ui.Untrack(ring.Get)
		card.DrawOver(func(g *ui.Painter, r ui.Rect) {
			if on {
				g.FocusRing(r, theme.RadiusCard)
			}
		})
		ui.Effect(func() { on = ring.Get(); card.Repaint() })
		card.AccessSelected(now.Get)
	})
}

// card 是一件事的那张卡片，和对话里的是同一张。在这里定和在对话里定是同一件事。
func (p *Page) card(e errand) {
	switch {
	case e.Request != nil && e.Request.Stopped != nil && p.Stopped != nil:
		p.Stopped(*e.Request, p.Desk)
	case e.Request != nil && e.Request.Stuck != nil && e.Request.Verdict == approvals.Pending:
		approvals.StuckCard(*e.Request, p.Desk, &approvals.Reply{
			Say:  func(text string, files []string) bool { return p.Say(e.Whale, text, files) },
			Take: func(paths []string) []string { return p.Take(e.Whale, paths) },
			Drop: func() string { return kit.Named(locales.WindowDrop, p.Roster.Find(e.Whale).Name) },
		})
	case e.Request != nil:
		approvals.RequestCard(*e.Request, p.Desk, p.Peek, false, func() {})
	case e.Question != nil:
		approvals.QuestionCard(*e.Question, p.Replies, false)
	case e.Task != nil:
		p.halted(e.Task.ID)
	case e.key.day:
		p.day()
	default:
		p.stuck(e.Whale)
	}
}

// source 说是谁、什么时候，是哪个后台任务里的事。头像和名字是一颗按钮，点了看一眼那头。
// 右边那一颗是别的部分：什么时候、哪条支线、「去对话」，点了去那里。两颗并排，不套着。
func (p *Page) source(it Item) {
	k := p.Roster.Peek(it.Whale)
	from, to, name := "", locales.InboxGoChat(), kit.Named(locales.InboxToChat, k.Name)
	if it.In != 0 {
		t, _ := p.Board.Task(it.In)
		from, to = t.Title, locales.InboxGoTask()
		if from != "" {
			name = locales.InboxToTask(from)
		}
	}
	var peek func()
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(theme.Pt(theme.FaceSmall)), s.Gap(theme.SM), s.Align(s.Center))
	if p.Peeks != nil {
		row.ContextMenu(p.Peeks.Menu(func() { peek() }))
	}
	row.Children(func() {
		peek = p.Peeks.Face(it.Whale, k.Look, k.Name, theme.FaceSmall, theme.Headline)
		jump := ui.ButtonBase().Label(name).OnClick(func() {
			p.Visit(it.Whale, it.Entry)
			if it.In != 0 && p.Work != nil {
				p.Work(it.In)
			}
		}).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(theme.Pt(theme.FaceSmall)), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.Start), s.Pressed(s.Opacity(theme.Dimmed)))
		jump.Children(func() {
			ui.Text(kit.When(it.At, p.Roster.Now())).Style(theme.Note, theme.Figures, s.Shrink(0))
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
				if from != "" {
					kit.Icon(kit.Task, theme.IconNote, theme.Secondary)
					ui.Text(from).Style(theme.Note, theme.OneLine, s.MinWidth(0))
				}
			})
			ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0)).Children(func() {
				ui.Text(to).Style(theme.Note)
				kit.Arrow()
			})
		})
	})
}

// day 是今天没人看着时的上限到了，停下了几件：用了多少，上限多少，就在这里放宽，停下的自己接着做。
func (p *Page) day() {
	held := func() string {
		t := p.Day()
		return locales.InboxDayHeld(t.Held, kit.Tokens(t.Spent), kit.Tokens(t.Limit))
	}
	kit.Card(func() {
		kit.Ask(kit.Halted, "day", locales.InboxDayTitle(), nil)
		kit.Entry(theme.Row, func() {}, func() { ui.Text(held).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
		kit.Foot(func() { spending.Widen(p.Purse, p.Day, kit.Prominent) })
	}).Role(ui.RoleGroup).Label(func() string { return locales.JoinColon(locales.InboxDayTitle(), held()) })
}

// halted 是一条停在半路的支线：为什么停在这里，和它那一页、对话里那一行一样的按钮。
func (p *Page) halted(id int64) {
	task := kit.Follow(p.Board.Watch, func() tasks.Task { k, _ := p.Board.Task(id); return k })
	tasks.Waits(task.Get, away{p.Board, ui.Current()})
}

// away 是「需要你的」里的 Board：先放着的那一件整张不见了，所以说一声，还能反悔。和审批卡片的以后再说一样。
type away struct {
	tasks.Board
	c *ui.Context
}

func (a away) PutOff(id int64) (time.Time, error) {
	until, err := a.Board.PutOff(id)
	if err == nil {
		a.c.AddToast(ui.Toast{Title: approvals.Back(until, a.c.Now()), Action: locales.CommonUndo(),
			OnAction: func() { kit.Tell(locales.CommonFailed(), a.Board.TakeUp(id)) }})
	}
	return until, err
}

// stuck 是一头被卡住的鲸鱼：被什么卡住，它最后说了什么。挡住它的是应用的毛病，
// 下一步那颗按钮就在这里，和它对话里那一行的一样。它自己说了被什么卡住的，要你做的在它的对话里。
func (p *Page) stuck(whale int64) {
	k := p.Roster.Peek(whale)
	why := func() string { return p.Roster.Stuck(p.Roster.Find(whale)) } // 挡住它的毛病后来才认出来，跟着换
	kit.Card(func() {
		kit.Ask(kit.Stuck, k.Name, why, nil)
		if k.Last != "" {
			kit.Entry(theme.Row, func() {}, func() { ui.Text(k.Last).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
		}
		ui.DynamicOn(func() health.Problem { return p.Halts(whale) }, func(h health.Problem) {
			switch next := health.Next(h); {
			case h == health.ModelGone:
				kit.Foot(func() { kit.MenuButton(next, kit.Prominent, p.Instead(whale)) })
			case next != "":
				kit.Foot(func() { kit.Button(next, kit.Prominent, func() { p.Fix(whale, h) }) })
			}
		})
	}).Role(ui.RoleGroup).Label(func() string { return locales.InboxWaiting(why()) })
}
