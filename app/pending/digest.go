package pending

import (
	"reflect"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Card 是小鲸对话底下的一张卡片：一个目标要你动手的、有结果了的、卡住了的，收成一张。
// 一样都没有的目标没有卡片。小鲸只知道有哪几张，见引擎的 DigestText，卡片上的东西不进它的上下文。
type Card struct {
	Whale int64
	Name  string
	Waits []Thing // 要你批准、回答的，停在半路等你说接不接着做的支线
	Done  []Thing // 有结果了、你还没看过的支线，和鲸鱼说做成了的目标
	Stuck []Thing // 鲸鱼说卡住了、没守住的
}

// Thing 是卡片上的一件。要你定的那件 Key 不是零，和「需要你的」里的是同一件，在哪里定都一样。
// 有结果了的支线 Key 是零，Task 是它。
type Thing struct {
	Key   Key
	Task  int64 // 是哪条支线的，0 是对话里的
	Entry int64 // 在它对话里的哪一条
	Title string
	At    time.Time
}

// Digest 是小鲸对话底下的那些卡片，排在左栏目标的次序。和告诉小鲸的那份是同一处来的。
type Digest interface {
	Cards() []Card
	Watch(fn func()) (stop func())
}

// size 是一张卡片上一共几件。
func (c Card) size() int { return len(c.Waits) + len(c.Done) + len(c.Stuck) }

// Digest 画小鲸对话底下的卡片：一个目标一张，只有一行，头上是那个目标的 token，点得开看一眼。
// 点那一行，在它上面浮出一块：要你定的那几张，和「需要你的」里的同一张，在这里定了处处都定了，
// 还有有结果了的支线，和回一句的那一格。浮在上面，底下这几行一动不动，点的东西不会从手底下跑掉。
// 一次只开一张。定了、看过了的收走，一张都不剩就什么也不画。seen 说那头鲸鱼有结果了的支线你看过了。
func (p *Page) Digest(cards func() []Card, seen func(whale int64)) {
	ids := ui.NewMemoFunc(func() []int64 {
		var out []int64
		for _, c := range cards() {
			out = append(out, c.Whale)
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(ids.Get()) > 0 }, func() {
		ui.ScrollView().Label(locales.DigestLabel()).Style(s.Width(s.Fill), s.MaxHeight(theme.Pt(theme.DigestFolded)), s.MinHeight(0), s.Shrink(1), kit.Grow).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.PaddingBottom(theme.SM)).Children(func() {
				ui.For(ids, func(id int64) int64 { return id }, func(id int64) { p.goal(id, cards, seen) })
			})
		})
	})
}

// goal 是一个目标的那张卡片，和点开以后浮在它上面的那一块。
func (p *Page) goal(id int64, cards func() []Card, seen func(whale int64)) {
	last := Card{}
	card := ui.NewMemoFunc(func() Card {
		for _, c := range cards() {
			if c.Whale == id {
				last = c
			}
		}
		return last // 收走的时候还画着最后的样子
	}, func(a, b Card) bool { return reflect.DeepEqual(a, b) })
	open := ui.NewSignal(false)
	ui.Watch(open.Get, func(on, _ bool) {
		if on {
			p.unfolded.Set(id)
		} else if p.unfolded.Peek() == id {
			p.unfolded.Set(0)
		}
	})
	ui.Watch(p.unfolded.Get, func(at, _ int64) { // 开了另一张，这一张收起来
		if at != id && open.Peek() {
			open.Set(false)
		}
	})
	el := kit.Card(func() { p.head(card.Get, open) }).Style(kit.Grow)
	size := el.Size()
	ui.PopoverBase(el, open, func(panel ui.Element) {
		panel.Style(s.Width(func() float32 { return size.Get().Width })).Label(func() string { return card.Get().Name })
		kit.Raise(ui.ScrollView(), theme.Float).Style(s.Width(s.Fill), s.MaxHeight(theme.Pt(theme.DigestOpen))).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.SM), s.Gap(theme.SM)).Children(func() { p.inside(id, card.Get, seen) })
		})
	}, ui.Placement{Side: ui.SideTop, Offset: theme.XS})
}

// inside 是一张卡片点开以后浮出来的那一块。
func (p *Page) inside(id int64, card func() Card, seen func(whale int64)) {
	keys := ui.NewMemoFunc(func() []Key {
		var out []Key
		c := card()
		for _, part := range [][]Thing{c.Waits, c.Stuck, c.Done} {
			for _, t := range part {
				if _, ok := p.item(t.Key); t.Key != (Key{}) && ok {
					out = append(out, t.Key)
				}
			}
		}
		return out
	}, slices.Equal)
	ui.For(keys, func(k Key) Key { return k }, func(k Key) {
		ui.Column().Style(s.Width(s.Fill), kit.Grow).Children(func() {
			ui.DynamicOn(func() errand { it, _ := p.item(k); return errand{spot{Key: k}, it} }, p.card)
		})
	})
	p.results(id, card, seen)
	// 卡住了的那张自己带着回一句的那一格，这里就不再给一格。
	answers := func() bool {
		return slices.ContainsFunc(card().Stuck, func(t Thing) bool { it, ok := p.item(t.Key); return ok && it.Request != nil })
	}
	ui.Show(func() bool { return !answers() }, func() {
		kit.Card(func() {
			name := ui.Untrack(card).Name
			approvals.ReplyLine(kit.Named(locales.ChatHint, name), func(text string) bool { return p.Say(id, text, nil) })
		})
	})
}

// Errand 画「需要你的」里的一件，和这一页上的是同一张，在哪里定了处处都定了。定了、推迟了就什么也不画。
// 文件那一页的输入框上面用它。
func (p *Page) Errand(k Key) {
	ui.Show(func() bool { _, ok := p.item(k); return ok }, func() {
		ui.Column().Style(s.Width(s.Fill), kit.Grow).Children(func() {
			ui.DynamicOn(func() errand { it, _ := p.item(k); return errand{spot{Key: k}, it} }, p.card)
		})
	})
}

// item 是「需要你的」里的那一件。推迟了的不在那里，这里也不画。
func (p *Page) item(k Key) (Item, bool) {
	all := p.Items.Get()
	if i := slices.IndexFunc(all, func(it Item) bool { return it.Key() == k }); i >= 0 {
		return all[i], true
	}
	return Item{}, false
}

// head 是卡片那一行：目标的 token，一句说上面有什么，和朝上的箭头。token 和后面那颗按钮并排，不套着。
func (p *Page) head(card func() Card, open *ui.Signal[bool]) {
	c := ui.Untrack(card)
	k := p.Roster.Peek(c.Whale)
	gist := func() string { return p.gist(card()) }
	var peek func()
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(theme.Pt(theme.Row)), s.Padding(0, theme.MD), s.Gap(theme.SM), s.Align(s.Center))
	if p.Peeks != nil {
		row.ContextMenu(p.Peeks.Menu(func() { peek() }))
	}
	row.Children(func() {
		peek = p.Peeks.Face(c.Whale, k.Look, c.Name, theme.FaceSmall, theme.Headline)
		b := ui.ButtonBase().Label(gist).OnClick(func() { open.Set(!open.Peek()) }).Expanded(open).
			Style(s.Grow(1), s.MinWidth(0), s.MinHeight(theme.Pt(theme.Row)), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.Start), s.Pressed(s.Opacity(theme.Dimmed)))
		b.Children(func() {
			ui.Text(gist).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
			kit.Opens()
		})
	})
}

// gist 是收着的卡片上那一句。只有一件就说是什么，几件就数一数。
func (p *Page) gist(c Card) string {
	if c.size() == 1 {
		switch {
		case len(c.Waits) == 1:
			return locales.DigestOneWaits(c.Waits[0].Title)
		case len(c.Done) == 1:
			return locales.DigestOneDone(c.Done[0].Title)
		}
		if it, ok := p.item(c.Stuck[0].Key); ok && it.Request != nil && it.Request.Stuck != nil && it.Request.Stuck.Missed {
			return locales.DigestOneMissed(c.Stuck[0].Title)
		}
		return locales.DigestOneStuck(c.Stuck[0].Title)
	}
	var out string
	add := func(part string) {
		if out == "" {
			out = part
			return
		}
		out = locales.JoinPause(out, part)
	}
	if n := len(c.Waits); n > 0 {
		add(locales.DigestWaits(n))
	}
	if n := len(c.Done); n > 0 {
		add(locales.DigestDone(n))
	}
	if n := len(c.Stuck); n > 0 {
		add(locales.DigestStuck(n))
	}
	return out
}

// results 是有结果了的支线，一条一行，点了去看它。底下「知道了」把它们从卡片上收走。
// 鲸鱼说目标做成了的那张要你定，和别的要你定的画在一起，不在这里。
func (p *Page) results(whale int64, card func() Card, seen func(whale int64)) {
	done := ui.NewMemoFunc(func() []Thing {
		return slices.DeleteFunc(slices.Clone(card().Done), func(t Thing) bool { return t.Key != (Key{}) })
	}, func(a, b []Thing) bool { return reflect.DeepEqual(a, b) })
	ui.Show(func() bool { return len(done.Get()) > 0 }, func() {
		kit.Card(func() {
			ui.For(done, func(t Thing) int64 { return t.Task }, func(t Thing) {
				kit.EntryButton(theme.Row, locales.InboxToTask(t.Title), func() {
					p.Visit(whale, t.Entry)
					if p.Work != nil {
						p.Work(t.Task)
					}
				}, func() { kit.Tick(theme.IconRow, theme.Secondary, false) }, func() {
					ui.Text(t.Title).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
					ui.Text(locales.InboxGoTask()).Style(theme.Note, s.Shrink(0))
					kit.Arrow()
				})
			})
			kit.Foot(func() { kit.Button(locales.DigestSeen(), kit.Plain, func() { seen(whale) }) })
		})
	})
}
