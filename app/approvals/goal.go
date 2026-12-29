package approvals

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Reached 是鲸鱼说它守着的目标做成了：它说的话，它给的证据，应用核对的结果。你点了「做成了」才算。
type Reached struct {
	Goal    string // 提的时候的目标
	Summary string
	Proofs  []Proof
	// Outside 是提的那一回合它读过网页或外来的文件。
	Outside bool
}

// Proof 是一样证据：是什么，核对过没有，没过是为什么。
type Proof struct {
	What, Why string
	Passed    bool
}

// Stuck 是鲸鱼说它在目标上卡住了要你给什么，或者守着的没守住。
type Stuck struct {
	Goal   string // 说的时候的目标
	Missed bool
	What   string // 卡在哪，或者哪里没守住
	Need   string // 要你给的，可以空着
	// Outside 是说的那一回合它读过网页或外来的文件。
	Outside bool
}

// Reply 是「需要你的」里卡住的那张卡片上回一句的那一格。那一页没有输入框，这一格和拖进卡片的文件替它。
type Reply struct {
	// Say 把写的那一句和拖进来的文件交出去，等于在它的对话里说了这句、带了这些文件。交出去了返回 true。
	Say func(text string, files []string) bool
	// Take 收下拖进来的，给回要排在卡片上的那些文件。文件夹挂到目标上，应用自己的、读不了的不收，都由它说一声。
	Take func(paths []string) []string
	// Drop 是拖着经过时说放开会怎样。
	Drop func() string
}

// StuckCard 画卡住、没守住的那张卡片。没有行不行的按钮：你回一句话或拖进文件，它就接着做。
// reply 不是 nil，卡片上就有回一句的那一格，拖进卡片的文件先排在那一格上面，和那一句一起交出去。
// 「需要你的」里用它，那一页没有输入框。对话里是 nil，回一句、拖文件都落在底下的输入框。
func StuckCard(r Request, desk Desk, reply *Reply) {
	g := r.Stuck
	var held *ui.Signal[[]string]
	if reply != nil {
		held = ui.NewSignalFunc([]string(nil), slices.Equal)
	}
	c := kit.Card(func() {
		kit.Ask(kit.Goal, about(r), r.Title, nil)
		line := func(fn func()) {
			kit.Entry(theme.Row, func() {}, fn)
		}
		if g.Need != "" {
			line(func() { ui.Text(locales.StuckNeeds(g.Need)).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
		}
		if reply != nil {
			heldFiles(held)
			ReplyWith(locales.StuckReply(), func() bool { return len(held.Get()) > 0 }, func(text string) bool {
				if reply.Say(text, held.Peek()) {
					held.Set(nil)
					return true
				}
				return false
			})
		} else {
			line(func() { kit.Plainly(locales.StuckHow) })
		}
		if g.Outside {
			line(func() { kit.Plainly(locales.GoalReadOutside) })
		}
		kit.Foot(func() { Later(r.ID, desk) })
	}).Role(ui.RoleGroup).Label(r.Label())
	if reply == nil {
		return
	}
	over := ui.NewSignal(false)
	c.Style(s.Position(s.Relative))
	c.OnFileDrop(func(paths []string) {
		add := slices.Clone(held.Peek())
		for _, p := range reply.Take(paths) {
			if !slices.Contains(add, p) {
				add = append(add, p)
			}
		}
		held.Set(add)
	})
	c.OnFileDragOver(over.Set)
	c.Children(func() { ui.Show(over, func() { kit.DropHint(kit.SymAttach, reply.Drop, 0) }) })
}

// heldFiles 是拖进卡片、还没交出去的文件，一个一行，行尾能去掉。
func heldFiles(held *ui.Signal[[]string]) {
	ui.For(held, func(p string) string { return p }, func(p string) {
		name := filepath.Base(p)
		kit.Entry(theme.Row, func() { kit.Icon(kit.FileIcon(name), theme.IconRow, theme.Secondary) }, func() {
			ui.Text(name).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle()
			kit.ToolButton(kit.SymClose, locales.CommonRemoveNamed(name), func() {
				held.Set(slices.DeleteFunc(slices.Clone(held.Peek()), func(x string) bool { return x == p }))
			})
		})
	})
}

// ReplyLine 是卡片上回一句的那一格，和提问卡片上自己写一句的是同一种。写了字，右边才有「发送」。
// hint 是格子里的占位字，读屏也念它。回复卡上的那一格也是它。reply 交出去了才清空。
func ReplyLine(hint string, reply func(text string) bool) {
	ReplyWith(hint, func() bool { return false }, func(text string) bool { return text != "" && reply(text) })
}

// ReplyWith 同 ReplyLine，more 为真时一个字没写也有「发送」：卡片上还放着别的要交出去的。
// reply 收到的字可能是空的。
func ReplyWith(hint string, more func() bool, reply func(text string) bool) {
	own := ui.NewSignal("")
	ready := func() bool { return strings.TrimSpace(own.Get()) != "" || more() }
	give := func() {
		if t := strings.TrimSpace(own.Peek()); (t != "" || ui.Untrack(more)) && reply(t) {
			own.Set("")
		}
	}
	kit.Entry(theme.Row, func() {}, func() {
		f := kit.Field(own, hint).OnSubmit(give).Label(hint)
		f.Style(s.Grow(1), s.MinWidth(0), s.MarginLeft(-theme.SM))
		ui.Show(ready, func() { kit.Button(locales.ChatSend(), kit.Plain, give) })
	})
}

// ReachedCard 画鲸鱼说做成了的那张卡片。底下是「还没有」和「做成了」，都没有默认按钮。
func ReachedCard(r Request, desk Desk) {
	g := r.Reached
	kit.Card(func() {
		kit.Ask(kit.Goal, about(r), r.Title, nil)
		line := func(lead, fn func()) {
			kit.Entry(theme.Row, lead, fn)
		}
		if g.Summary != "" {
			line(func() {}, func() { ui.Text(g.Summary).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
		}
		if len(g.Proofs) == 0 {
			line(func() {}, func() { kit.Plainly(locales.ReachedNothingToCheck) })
		}
		for i, p := range g.Proofs {
			lead := func() {}
			if p.Passed {
				lead = func() { kit.Seal(about(r)+" proof "+strconv.Itoa(i), func() bool { return false }) }
			}
			line(lead, func() {
				ui.Text(kit.Because(p.What, p.Why)).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
			})
		}
		if g.Outside {
			line(func() {}, func() { kit.Plainly(locales.GoalReadOutside) })
		}
		kit.Foot(func() {
			Later(r.ID, desk)
			kit.Button(locales.ReachedNotYet(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), desk.Deny(r.ID)) })
			kit.Button(locales.ReachedDone(), kit.Prominent, func() { kit.Tell(locales.CommonFailed(), desk.Approve(r.ID)) })
		})
	}).Role(ui.RoleGroup).Label(r.Label())
}
