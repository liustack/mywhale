package approvals

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Regret 是点了选项以后多久能反悔，过了才真的交出去。
const Regret = 5 * time.Second

// Replies 收你的回答，先留一会儿，能反悔。对话里和「需要你的」里的同一个问题共用一份，
// 所以它跟着窗口活，不跟着卡片：卡片滚出去了，勾到一半的还在，答案照样交得出去。
type Replies struct {
	desk   Desk
	post   func(func())
	held   *ui.Signal[map[int64]reply]
	stop   map[int64]func() bool
	drafts map[int64]*draft
	// Given 在你刚答完一个问题时叫，卡片正要收成一行。nil 就不叫。
	Given func()
	// Typing 报告光标是不是在旁边的输入框里，在的话选项的数字淡掉。一开始是一直不在。
	Typing func() bool
}

type reply struct {
	picked []int
	own    string
}

// draft 是一个问题还没交的回答：勾了哪几个，写了什么。
type draft struct {
	marks *ui.Signal[[]int] // 从小到大
	own   *ui.Signal[string]
}

// NewReplies 把回答交给 desk，post 把计时到点的事送回界面的协程。
func NewReplies(desk Desk, post func(func())) *Replies {
	return &Replies{desk: desk, post: post, held: ui.NewSignalFunc(map[int64]reply{}, nil), stop: map[int64]func() bool{}, drafts: map[int64]*draft{}, Typing: func() bool { return false }}
}

func (r *Replies) draft(id int64) *draft {
	d := r.drafts[id]
	if d == nil {
		d = &draft{ui.NewSignalFunc([]int(nil), slices.Equal), ui.NewSignal("")}
		r.drafts[id] = d
	}
	return d
}

// Keep 把别处写了、没交出去的一句放进这个问题自己写的那一格，等你看过再交。格里已经写了的不动，接在后面。
// 刚在卡片上答过、还能反悔的不收，返回 false。
func (r *Replies) Keep(id int64, text string) bool {
	text = strings.Join(strings.Fields(text), " ") // 那一格只有一行
	if text == "" || ui.Untrack(func() bool { return r.Held(id) }) {
		return false
	}
	own := r.draft(id).own
	if was := strings.TrimSpace(own.Peek()); was != "" && was != text {
		text = was + " " + text
	}
	own.Set(text)
	return true
}

// mark 勾上或去掉第 i 个。
func (d *draft) mark(i int, on bool) {
	now := slices.DeleteFunc(slices.Clone(d.marks.Peek()), func(j int) bool { return j == i })
	if on {
		now = append(now, i)
		slices.Sort(now)
	}
	d.marks.Set(now)
}

// Held 报告这个问题刚答过、还没交出去。
func (r *Replies) Held(id int64) bool { _, ok := r.held.Get()[id]; return ok }

// give 记下一个回答，过一会儿交出去。
func (r *Replies) give(id int64, a reply) {
	if _, ok := r.held.Peek()[id]; ok {
		return
	}
	now := maps.Clone(r.held.Peek())
	now[id] = a
	r.held.Set(now)
	if r.Given != nil {
		r.Given()
	}
	r.stop[id] = time.AfterFunc(Regret, func() { r.post(func() { r.send(id) }) }).Stop
}

// Undo 收回还没交出去的回答。勾过的、写过的都还在，接着改。
func (r *Replies) Undo(id int64) {
	if stop := r.stop[id]; stop != nil {
		stop()
		r.drop(id)
	}
}

// Flush 把还留着的都交出去，退出之前叫。
func (r *Replies) Flush() {
	for id := range maps.Clone(r.held.Peek()) {
		r.stop[id]()
		r.send(id)
	}
}

func (r *Replies) send(id int64) {
	a, ok := r.held.Peek()[id]
	if !ok {
		return // 刚好在到点的时候撤了
	}
	err := r.desk.Answer(id, a.picked, a.own)
	if err == nil {
		delete(r.drafts, id)
	}
	r.drop(id)
	kit.Tell(locales.QuestionFailed(), err)
}

func (r *Replies) drop(id int64) {
	delete(r.stop, id)
	now := maps.Clone(r.held.Peek())
	delete(now, id)
	r.held.Set(now)
}

// takes 报告这个问题这会儿还收不收回答。
func (r *Replies) takes(q Question) bool {
	return !q.Answered() && !q.Lapsed && !ui.Untrack(func() bool { return r.Held(q.ID) })
}

// Pick 是按数字键选第 n 个，从 1 起，没有这一个就返回 false。能选好几个的，是勾上或去掉它。
func (r *Replies) Pick(q Question, n int) bool {
	if n < 1 || n > len(q.Options) || !r.takes(q) {
		return false
	}
	if q.Multi {
		d := r.draft(q.ID)
		d.mark(n-1, !slices.Contains(d.marks.Peek(), n-1))
	} else {
		r.give(q.ID, reply{picked: []int{n - 1}})
	}
	return true
}

// Submit 交出能选好几个的问题里勾了的和写了的，什么都还没有就返回 false。
func (r *Replies) Submit(q Question) bool {
	if !q.Multi || !r.takes(q) {
		return false
	}
	d := r.draft(q.ID)
	a := reply{d.marks.Peek(), strings.TrimSpace(d.own.Peek())}
	if len(a.picked) == 0 && a.own == "" {
		return false
	}
	r.give(q.ID, a)
	return true
}

// Digit 是数字键按的是几，不是数字键就是 0。
func Digit(k ui.KeyEvent) int {
	if k.Mods != 0 {
		return 0
	}
	keys := [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, one := range keys {
		if k.Key == one {
			return i + 1
		}
	}
	return 0
}

// QuestionCard 画一个选择题。只能选一个的，点一下就算答了。能选好几个的，勾完按「回答」。
// 答了留一会儿能撤，也可以自己写。
func QuestionCard(q Question, rs *Replies, fresh bool) {
	said := func(picked []int, own string) string {
		var all []string
		for _, i := range picked {
			all = append(all, q.Options[i].Title)
		}
		if own != "" {
			all = append(all, own)
		}
		return kit.List(all...)
	}
	switch {
	case q.Answered():
		kit.Outcome("", fresh, q.Ask, said(q.Picked, q.Reply), func() {})
		return
	case q.Lapsed:
		kit.Outcome(kit.SymLapsed, fresh, locales.QuestionGone(), q.Ask, func() {})
		return
	}
	ui.DynamicOn(func() bool { return rs.Held(q.ID) }, func(held bool) {
		if held {
			a := rs.held.Peek()[q.ID]
			kit.Outcome("", true, q.Ask, said(a.picked, a.own), func() { kit.Button(locales.CommonUndo(), kit.Quiet, func() { rs.Undo(q.ID) }) })
			return
		}
		kit.Card(func() { asking(q, rs) }).Role(ui.RoleGroup).Label(locales.QuestionLabel(q.Ask))
	})
}

// QuestionPart 是后台任务卡片里的一个提问，没有自己的底。答了就在原处收成一行，留一会儿能撤。
func QuestionPart(q Question, rs *Replies) {
	ui.DynamicOn(func() bool { return rs.Held(q.ID) }, func(held bool) {
		if held {
			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.SM, theme.MD)).Children(func() { QuestionCard(q, rs, true) })
			return
		}
		ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleGroup).Label(locales.QuestionLabel(q.Ask)).Children(func() { asking(q, rs) })
	})
}

func asking(q Question, rs *Replies) {
	d := rs.draft(q.ID)
	own := d.own
	wrote := func() bool { return strings.TrimSpace(own.Get()) != "" }
	give := func() {
		if q.Multi {
			rs.Submit(q)
		} else if t := strings.TrimSpace(own.Peek()); t != "" {
			rs.give(q.ID, reply{own: t})
		}
	}
	typing := ui.NewSignal(false)
	kit.Ask(kit.SymQuestion, "question "+strconv.FormatInt(q.ID, 10), q.Ask, nil)
	if s := q.suggested(); s != "" {
		suggests(locales.QuestionSuggests(s))
	}
	for _, n := range q.Notes {
		note(n)
	}
	// 选项之间不画线，靠行高和一点空分开，和系统的单选组一样。
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS)).Children(func() {
		for i, o := range q.Options {
			height := theme.RowTall
			if o.Detail == "" {
				height = theme.Row
			}
			number := func() {
				ui.Text(strconv.Itoa(i+1)).Style(theme.Body, theme.Figures, s.TextColor(theme.Secondary), ui.Animate(&ui.Transition{Animation: theme.Fade, Opacity: true}), s.Opacity(func() float32 {
					if typing.Get() || rs.Typing() { // 光标在字里，按数字打出来的是字
						return 0
					}
					return 1
				})).AccessHidden(true)
			}
			words := func() {
				kit.Two(func() { ui.Text(o.Title).Style(theme.Body) }, func() {
					if o.Detail != "" {
						ui.Text(o.Detail).Style(theme.Note)
					}
				})
			}
			var row ui.Element
			if q.Multi {
				on := kit.Mirror(func() bool { return slices.Contains(d.marks.Get(), i) })
				row = kit.EntryCheck(height, o.Title, on, func() { d.mark(i, on.Peek()) }, func() { words(); number() })
			} else {
				row = kit.EntryRadio(height, o.Title, func() { rs.Pick(q, i+1) }, func() { words(); number() })
			}
			row.Description(o.Detail).OnKey(func(k ui.KeyEvent) bool {
				return k.Mods == 0 && k.Key == ui.KeyEnter && rs.Submit(q) || rs.Pick(q, Digit(k))
			})
		}
	})
	if !q.Closed {
		ownWords(q, own, typing, wrote, give)
	}
	kit.Foot(func() {
		Later(q.ID, rs.desk)
		if q.Multi {
			kit.Button(locales.QuestionAnswer(), kit.Prominent, give).Disabled(func() bool { return len(d.marks.Get()) == 0 && !wrote() })
		}
	})
}

// suggested 是鲸鱼说它建议的那几个，没说就是空的。
func (q Question) suggested() string {
	var all []string
	for _, o := range q.Options {
		if o.Suggested {
			all = append(all, o.Title)
		}
	}
	return kit.List(all...)
}

// ownWords 是选项底下自己写一句的那一格。
func ownWords(q Question, own *ui.Signal[string], typing *ui.Signal[bool], wrote func() bool, give func()) {
	// 自己写的那一句是一个看得出能打字的框。框的边往左探出一点，里面的字和选项的字对齐。
	kit.Entry(theme.Row, func() {}, func() {
		f := kit.Field(own, locales.QuestionOwn()).OnSubmit(give).Label(locales.QuestionOwn)
		f.OnFocus(typing.Set)
		f.Style(s.Grow(1), s.MinWidth(0), s.MarginLeft(-theme.SM))
		ui.Show(func() bool { return !q.Multi && (typing.Get() || own.Get() != "") }, func() {
			kit.Button(locales.QuestionAnswer(), kit.Plain, give).Disabled(func() bool { return !wrote() })
		})
	})
}
