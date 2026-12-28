package chat

import (
	"cmp"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// tail 是对话末尾那一行的 Kind：这一轮还没完，别的行都没有动静，由它说还在干。它不是消息，只在画面里。
const tail Kind = "tail"

// tailID 不会和消息的号撞上，也不是 0。
const tailID = -1

// lastLine 是最后一条，没有就是 nil。
func (t *Thread) lastLine() *line {
	if ls := t.lines.Get(); len(ls) > 0 {
		return ls[len(ls)-1]
	}
	return nil
}

// alive 报告最后一条自己是不是就说着这一轮在干什么、在等什么。支线、试运行、转交的那几行转着，
// 说的是别的事，不算。
func (v *Stage) alive(t *Thread, l *line) bool {
	e := l.entry.Get()
	switch l.kind {
	case User: // 还没送到，底下写着在等什么
		return e.Delivery == Sending && v.Held != nil && v.Held(t.Whale) != ""
	case Whale:
		return !l.done.Get() && l.text.Get() == ""
	case Tool:
		return e.Activity.Running || t.drafts(l)
	case Progress:
		return t.leading() == l
	}
	return waits(e)
}

// drafts 报告它正写着的那一步是不是接在 l 这串动作上说。
func (t *Thread) drafts(l *line) bool {
	return l.kind == Tool && t.Pace.Get() == Busy && t.drafting.Get().Do != "" && t.lastLine() == l
}

// quietEnd 报告这一轮还没完，末尾却没有一行说得出来。
func (v *Stage) quietEnd(t *Thread) bool {
	l, p := t.lastLine(), t.Pace.Get()
	return l != nil && (p == Busy || p == Stopping) && !v.alive(t, l)
}

// rows 是要画的行：全部消息，再加末尾那一行占的地方。
func (t *Thread) rows() []*line {
	ls := t.lines.Get()
	if l := t.lastLine(); l == nil || t.room.Get() != l.id {
		return ls
	}
	return append(slices.Clone(ls), t.tail)
}

// attend 看着末尾，安静了 theme.TurnQuiet 就让那一行出来，一有动静马上收走。
// 出来过的地方留着，等下一条来占，这样它来去的时候上面的话都不动。
func (v *Stage) attend(t *Thread) {
	type now struct {
		quiet bool
		last  int64
		grown int // 最后一条写了多长
	}
	c := ui.Current()
	show := func(last int64) {
		if t.room.Peek() != last {
			l := t.byID[last]
			t.tail = newLine(Entry{ID: tailID, Kind: tail, At: l.entry.Peek().At}, l)
			t.room.Set(last)
		}
		t.hushed.Set(true)
	}
	first := true
	ui.Watch(func() now {
		n := now{quiet: v.quietEnd(t)}
		if l := t.lastLine(); l != nil {
			n.last, n.grown = l.id, len(l.text.Get())
		}
		return n
	}, func(n, _ now) {
		opening := first
		first = false
		switch {
		case !n.quiet:
			t.hushed.Set(false)
		case opening: // 点开时早就安静着，不用再等
			show(n.last)
		default:
			t.hushed.Set(false)
			ui.OnCleanup(c.After(theme.TurnQuiet, func() { show(n.last) }))
		}
	})
}

// ending 是末尾那一行。没话说的时候只占着地方，和一行字一样高。
func (v *Stage) ending(t *Thread) {
	ui.Column().Style(s.Width(s.Fill), s.MinHeight(theme.Pt(theme.SizeBody*theme.LeadPassage)), s.Justify(s.Center)).Children(func() {
		ui.Show(func() bool { return t.hushed.Get() && v.quietEnd(t) }, func() {
			v.busy(t, func() bool { return true }, func() string {
				return cmp.Or(t.drafting.Get().Doing(), locales.ChatThinking())
			}).Style(kit.Arrive)
		})
	})
}

// busy 是「在想」那一行：转圈加灰字。正在停就说正在停。
func (v *Stage) busy(t *Thread, spins func() bool, words func() string) ui.Element {
	return ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MaxWidth(s.Fill)).Role(ui.RoleStatus).Children(func() {
		ui.DynamicOn(t.Pace.Get, func(p Pace) {
			switch p {
			case Stopping:
				kit.Busy(theme.SpinSmall)
				ui.Text(locales.ChatStopping).Style(quiet)
				return
			case Unstopped: // 停不掉的写在卡片上
				return
			}
			ui.Show(spins, func() { kit.Busy(theme.SpinSmall) })
			ui.Text(words).Style(quiet, theme.OneLine, s.MinWidth(0))
		})
	})
}
