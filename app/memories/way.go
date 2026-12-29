package memories

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// pen 是就地改一篇：标题那一行，和怎么做。存下才算数。
type pen struct {
	was        Memory // 开始改的时候它是什么样
	line, full *ui.Signal[string]
}

func (p *pen) dirty() bool { return p.line.Get() != p.was.Text || p.full.Get() != p.was.Full }

// lacking 是有一样空着，存不了。
func (p *pen) lacking() bool { return blank(p.line.Get()) || blank(p.full.Get()) }

func blank(text string) bool { return strings.TrimSpace(text) == "" }

// Pages 是「怎么做一件活」的那几篇，一条记忆一篇。写到一半离开，回来还是写到一半的样子，
// 所以改着的都记在这里，不跟着页面走。
type Pages struct {
	Book Book
	Now  func() time.Time
	// Open 打开一篇，Shut 离开它，Show 去对话里的那句话。
	Open func(whale, id int64)
	Shut func(whale, id int64)
	Show func(whale, entry int64)

	pens *ui.Signal[map[int64]*pen]
}

// NewPages 做一个。
func NewPages(book Book, now func() time.Time) *Pages {
	return &Pages{Book: book, Now: now, pens: ui.NewSignalFunc(map[int64]*pen{}, nil)}
}

func (p *Pages) pen(id int64) *pen { return p.pens.Get()[id] }

func (p *Pages) hold(id int64, now *pen) {
	next := map[int64]*pen{}
	for k, v := range p.pens.Peek() {
		next[k] = v
	}
	if next[id] = now; now == nil {
		delete(next, id)
	}
	p.pens.Set(next)
}

// Name 是一篇说的是哪件活。
func (p *Pages) Name(whale, id int64) func() string {
	last := ""
	return func() string {
		if m, ok := p.Book.Find(whale, id); ok {
			last = m.Job
		}
		return last
	}
}

// Tools 是一篇右上角的按钮：平常是「编辑」，改着的时候是「取消」「存储」。
func (p *Pages) Tools(whale, id int64) {
	ui.DynamicOn(func() *pen { return p.pen(id) }, func(now *pen) {
		if now == nil {
			kit.Button(locales.WayEdit(), kit.Plain, func() {
				if m, ok := p.Book.Find(whale, id); ok {
					p.start(id, m, m.Text, m.Full)
				}
			})
			return
		}
		kit.Button(locales.CommonCancel(), kit.Plain, func() { p.Cancel(whale, id) })
		kit.Button(locales.CommonSave(), kit.Prominent, func() { p.save(id) }).Disabled(now.lacking)
	})
}

// start 开始改，存着的是 was，写着的字是 line 和 full。
func (p *Pages) start(id int64, was Memory, line, full string) {
	p.hold(id, &pen{was: was, line: ui.NewSignal(line), full: ui.NewSignal(full)})
}

// Cancel 不改了，返回有没有在改。写过字的给一条能回来接着写的提示。
func (p *Pages) Cancel(whale, id int64) bool {
	now := p.pens.Peek()[id]
	if now == nil {
		return false
	}
	p.hold(id, nil)
	if !ui.Untrack(now.dirty) {
		return true
	}
	ui.Current().ToastAction(locales.WayUnsaved(), locales.WayResume(), func() {
		m, ok := p.Book.Find(whale, id) // 可能又变过了，接着写是看过以后的事
		if !ok {
			ui.Current().Toast(locales.ErrorMemoryGone())
			return
		}
		p.Open(whale, id)
		p.start(id, m, now.line.Peek(), now.full.Peek())
	})
	return true
}

// save 存下。这会儿它在别处也被改过的不盖掉，说清楚，字还留着。
func (p *Pages) save(id int64) {
	now := p.pens.Peek()[id]
	if now == nil || ui.Untrack(now.lacking) { // 按 ⌘S 也走这里
		return
	}
	if ui.Untrack(now.dirty) {
		if err := p.Book.Rewrite(now.was, now.line.Peek(), now.full.Peek()); err != nil {
			kit.Tell(locales.WayNotSaved(), err)
			return
		}
	}
	p.hold(id, nil)
}

// Page 是一篇：标题是它时时记着的那一行，下面是怎么做，再下面是从哪来、改过几次。改的时候字原地变成能写的，别的都不动。
func (p *Pages) Page(whale, id int64, top func() float32) {
	type state struct {
		m  Memory
		ok bool
	}
	all := kit.Follow(p.Book.Watch, func() state { m, ok := p.Book.Find(whale, id); return state{m, ok} })
	ui.Watch(func() bool { return all.Get().ok }, func(there, _ bool) {
		if !there {
			p.hold(id, nil)
			p.Shut(whale, id)
		}
	})
	now := func() Memory { return all.Get().m }
	editing := func() *pen { return p.pen(id) }
	ui.ScrollView().ScrollPadding(func() (float32, float32) { return top(), 0 }).Label(locales.HandMemory()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Dynamic(func() s.Attr {
		return s.Padding(top()+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)
	})).ScrollbarInsets(s.Pad(top(), 0, 0, 0)).Children(func() {
		ui.DynamicOn(editing, func(on *pen) {
			passage(func() {
				if on != nil {
					ui.Shortcut(ui.Cmd, ui.KeyS, func() { p.save(id) })
					kit.Words(on.line, locales.WayLine(), theme.PageTitle, true)
					return
				}
				ui.Text(func() string { return now().Text }).Style(theme.PageTitle).Selectable()
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Shrink(0)).Children(func() {
			p.body(id, func() string { return now().Full })
			ui.Show(func() bool { on := editing(); return on != nil && on.dirty() }, func() {
				passage(func() { ui.Text(kit.NextTalk).Style(theme.Note, s.LineHeight(theme.LeadPassage)) })
			})
		})
		// 时时记着只有菜单要它，打开菜单时再看，不为它重画。
		ui.DynamicOn(func() Memory { m := now(); m.Resident = false; return m }, func(m Memory) {
			kit.Panel(func() { p.origin(whale, m, func() bool { return now().Resident }) })
		})
		p.before(now, func() bool { return editing() != nil })
	})
}

// origin 是一篇从哪来：你那句原话，哪天谁记的。能做的几件事在行尾的「更多」里，和列表里那一行是同一张菜单。
func (p *Pages) origin(whale int64, m Memory, resident func() bool) {
	menu := actions(m, p.Book, resident, func(entry int64) { p.Show(whale, entry) })
	when := func() { ui.Text(from(m, p.Now())).Style(theme.Note, theme.Figures) }
	kit.Still(theme.Row, func() {
		if m.Source == "" {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(when)
		} else {
			kit.Two(func() {
				ui.Text(locales.MemoryQuote(m.Source)).Style(theme.Note, s.TextColor(theme.Label)).Selectable()
			}, when)
		}
		kit.QuietMore(locales.MemoryMoreOf(m.Text), menu)
	}).Style(kit.TallWhen(func() bool { return m.Source != "" })).ContextMenu(menu)
}

// passage 是一页里不装框的一段字，和组里的行左对齐。
func passage(fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.MD), s.Shrink(0)).Children(fn)
}

// body 是怎么做。改的时候至少和看的时候一样高，底下的不往上跳。
func (p *Pages) body(id int64, full func() string) {
	high := float32(0)
	ui.DynamicOn(func() *pen { return p.pen(id) }, func(on *pen) {
		passage(func() {
			if on != nil {
				w := kit.Words(on.full, locales.WayHow(), s.Of(theme.Body, theme.Passage), false)
				w.Style(s.MinHeight(high + 2*theme.XS))
				w.AutoFocus()
				w.SetTextSelection(0, 0)
				return
			}
			ui.DynamicOn(full, func(text string) {
				// 照着原文的每一行排，改的时候字才还在原来的地方。
				v := written(text)
				ui.Watch(v.Size().Get, func(z, _ ui.Size) { high = z.Height })
			})
		})
	})
}

func written(text string) ui.Element {
	return markdown.View(text, &markdown.Options{PreserveLineBreaks: true, Theme: theme.Steps()}).Style(s.Width(s.Fill))
}

// before 是它以前的样子，收着，没改过的没有。正改着的时候不能换回去。
func (p *Pages) before(now func() Memory, busy func() bool) {
	type past struct {
		all []Version
		err error
	}
	vs := kit.Follow(p.Book.Watch, func() past { all, err := p.Book.Versions(ui.Untrack(now).ID); return past{all, err} })
	open := ui.NewSignal(false)
	ui.DynamicOn(func() string { return why(vs.Get().err) }, func(why string) {
		if why != "" {
			passage(func() { kit.Plainly(why) })
		}
	})
	ui.DynamicOn(func() int { return len(vs.Get().all) - 1 }, func(n int) {
		if n < 1 {
			return
		}
		kit.Unfold(open, locales.WayChanged(n), func() {
			kit.Panel(func() {
				for _, v := range vs.Peek().all[1:] {
					title := locales.WayByIt(kit.Day(v.At, p.Now()))
					if v.Mine {
						title = locales.WayByYou(kit.Day(v.At, p.Now()))
					}
					kit.Tuck(ui.NewSignal(false), title, func() {
						ui.Text(v.Text).Style(theme.Headline).Selectable()
						written(v.Full)
						ui.Row().Style(s.PaddingTop(theme.SM)).Children(func() {
							kit.SmallButton(locales.WayUseThis(), func() {
								kit.Tell(locales.WayUsing(), p.Book.Rewrite(ui.Untrack(now), v.Text, v.Full))
							}).Disabled(busy)
						})
					})
				}
			})
		})
	})
}

func why(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// forget 忘掉一条，能撤销。
func forget(m Memory, book Book) {
	if err := book.Forget(m.ID); err != nil {
		kit.Tell(locales.MemoryNotForgotten(), err)
		return
	}
	ui.Current().ToastAction(locales.MemoryForgotten(m.Text), locales.CommonUndo(), func() { kit.Tell(locales.CommonNotRestored(), book.Restore(m.ID)) })
}
