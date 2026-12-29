package approvals

import (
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

// StuckCard 画卡住、没守住的那张卡片。没有行不行的按钮：你回一句话或拖进文件，它就接着做。
// reply 不是 nil，卡片上就有回一句的那一格，交出去等于在它的对话里说了这句，交出去了返回 true。
// 「需要你的」里用它，那一页没有输入框。对话里是 nil，回一句用底下的输入框。
func StuckCard(r Request, desk Desk, reply func(text string) bool) {
	g := r.Stuck
	kit.Card(func() {
		kit.Ask(kit.Goal, about(r), r.Title, nil)
		line := func(fn func()) {
			kit.Entry(theme.Row, func() {}, fn)
		}
		if g.Need != "" {
			line(func() { ui.Text(locales.StuckNeeds(g.Need)).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
		}
		if reply != nil {
			replyLine(reply)
		} else {
			line(func() { kit.Plainly(locales.StuckHow) })
		}
		if g.Outside {
			line(func() { kit.Plainly(locales.GoalReadOutside) })
		}
		kit.Foot(func() { Later(r.ID, desk) })
	}).Role(ui.RoleGroup).Label(r.Label())
}

// replyLine 是卡片上回一句的那一格，和提问卡片上自己写一句的是同一种。写了字，右边才有「发送」。
func replyLine(reply func(text string) bool) { ReplyLine(locales.StuckReply(), reply) }

// ReplyLine 同 replyLine，hint 是格子里的占位字，读屏也念它。回复卡上的那一格也是它。reply 交出去了才清空。
func ReplyLine(hint string, reply func(text string) bool) {
	own := ui.NewSignal("")
	wrote := func() bool { return strings.TrimSpace(own.Get()) != "" }
	give := func() {
		if t := strings.TrimSpace(own.Peek()); t != "" && reply(t) {
			own.Set("")
		}
	}
	kit.Entry(theme.Row, func() {}, func() {
		f := kit.Field(own, hint).OnSubmit(give).Label(hint)
		f.Style(s.Grow(1), s.MinWidth(0), s.MarginLeft(-theme.SM))
		ui.Show(wrote, func() { kit.Button(locales.ChatSend(), kit.Plain, give) })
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
