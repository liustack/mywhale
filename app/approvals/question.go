package approvals

import (
	"maps"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Regret 是点了选项以后多久能反悔，过了才真的交出去。
const Regret = 5 * time.Second

// Replies 收你的回答，先留一会儿，能反悔。对话里和「等你处理」里的同一个问题共用一份，
// 所以它跟着窗口活，不跟着卡片：卡片滚出去了，答案照样交得出去。
type Replies struct {
	desk Desk
	post func(func())
	held *ui.Signal[map[int64]reply]
	stop map[int64]func() bool
}

type reply struct {
	picked int
	own    string
}

// NewReplies 把回答交给 desk，post 把计时到点的事送回界面的协程。
func NewReplies(desk Desk, post func(func())) *Replies {
	return &Replies{desk: desk, post: post, held: ui.NewSignalFunc(map[int64]reply{}, nil), stop: map[int64]func() bool{}}
}

// Held 报告这个问题刚答过、还没交出去。
func (r *Replies) Held(id int64) bool { _, ok := r.held.Get()[id]; return ok }

// Give 记下一个回答，过一会儿交出去。
func (r *Replies) Give(id int64, picked int, own string) {
	if _, ok := r.held.Peek()[id]; ok {
		return
	}
	now := maps.Clone(r.held.Peek())
	now[id] = reply{picked, own}
	r.held.Set(now)
	r.stop[id] = time.AfterFunc(Regret, func() { r.post(func() { r.send(id) }) }).Stop
}

// Undo 收回还没交出去的回答。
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
	r.drop(id)
	kit.Tell("没答上", err)
}

func (r *Replies) drop(id int64) {
	delete(r.stop, id)
	now := maps.Clone(r.held.Peek())
	delete(now, id)
	r.held.Set(now)
}

// Pick 是按数字键选第 n 个，从 1 起。没有这一个就返回 false。
func (r *Replies) Pick(q Question, n int) bool {
	if n < 1 || n > len(q.Options) || q.Answered() || q.Lapsed || ui.Untrack(func() bool { return r.Held(q.ID) }) {
		return false
	}
	r.Give(q.ID, n-1, "")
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

// QuestionCard 画一个选择题。点一下就算答了，留一会儿能撤，也可以自己写。
func QuestionCard(q Question, rs *Replies, fresh bool) {
	said := func(picked int, own string) string {
		if picked >= 0 {
			return q.Options[picked].Title
		}
		return own
	}
	switch {
	case q.Answered():
		outcome("", fresh, q.Ask, said(q.Picked, q.Reply), func() {})
		return
	case q.Lapsed:
		outcome("clock.badge.xmark.fill", fresh, "不用答了", q.Ask, func() {})
		return
	}
	ui.DynamicOn(func() bool { return rs.Held(q.ID) }, func(held bool) {
		if held {
			a := rs.held.Peek()[q.ID]
			outcome("", true, q.Ask, said(a.picked, a.own), func() { kit.Button("撤销", kit.Quiet, func() { rs.Undo(q.ID) }) })
			return
		}
		asking(q, rs)
	})
}

func asking(q Question, rs *Replies) {
	own := ui.NewSignal("")
	give := func() {
		if t := strings.TrimSpace(own.Peek()); t != "" {
			rs.Give(q.ID, -1, t)
		}
	}
	kit.Card(func() {
		kit.Head("questionmark.bubble", theme.Waiting, q.Ask, nil)
		kit.Rule(theme.MD)
		for i, o := range q.Options {
			height := theme.RowTall
			if o.Detail == "" {
				height = theme.Row
			}
			kit.EntryButton(height, o.Title, func() { rs.Give(q.ID, i, "") }, func() {
				ui.Text(strconv.Itoa(i+1)).Style(theme.Body, theme.Figures, s.TextColor(theme.Secondary)).AccessHidden(true)
			}, func() {
				kit.Two(func() { ui.Text(o.Title).Style(theme.Body) }, func() {
					if o.Detail != "" {
						ui.Text(o.Detail).Style(theme.Note)
					}
				})
			}).Description(o.Detail).OnKey(func(k ui.KeyEvent) bool { return rs.Pick(q, Digit(k)) })
			kit.Rule(theme.Lead)
		}
		typing := ui.NewSignal(false)
		line := kit.Entry(theme.Row, func() {}, func() {
			f := ui.TextInput(own).Placeholder("自己写一句").OnSubmit(give).Label("自己写一句").FocusRing(false)
			f.OnFocus(typing.Set)
			f.Style(s.Grow(1), s.MinWidth(0), s.Height(theme.Pt(theme.ControlSmall)), s.Background(s.Transparent), s.BorderWidth(0), s.Radius(0), s.Padding(0),
				theme.Body, s.PlaceholderColor(theme.Secondary))
			ui.Show(func() bool { return typing.Get() || own.Get() != "" }, func() {
				kit.SmallButton("回答", give).Disabled(func() bool { return strings.TrimSpace(own.Get()) == "" })
			})
		})
		// 焦点圈画在整行上，一看就知道这一行能打字。
		line.Draw(func(p *ui.Painter, r ui.Rect) {
			if typing.Peek() {
				p.FocusRing(ui.Rect{X: r.X + theme.XS, Y: r.Y + theme.XS, W: r.W - 2*theme.XS, H: r.H - 2*theme.XS}, theme.RadiusRow)
			}
		})
		ui.Watch(typing.Get, func(bool, bool) { line.Repaint() })
	}).Role(ui.RoleGroup).Label("在问你：" + q.Ask)
}
