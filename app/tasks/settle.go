package tasks

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Halted 报告它停在半路等你定一件事，又不是审批或提问：中断了的接不接着做，停不掉的要不要再停一次。
// 你说了以后再说的，就不算，见 PutOff。
func (t Task) Halted() bool { return t.stuck() && t.Later.IsZero() }

// PutOff 报告它中断了或停不掉，你说了以后再说，还没到时候。停不掉的命令照旧在跑。
func (t Task) PutOff() bool { return t.stuck() && !t.Later.IsZero() }

// stuck 报告它中断了，或者停不掉。
func (t Task) stuck() bool { return t.Phase == Interrupted || len(t.Left) > 0 }

// Wants 是它在等你定的那件事，一句话，左栏、胶囊和读屏说的都是它。没在等就是空的。
func (t Task) Wants() string {
	switch {
	case !t.Halted():
		return ""
	case len(t.Left) > 0:
		return locales.TaskWontStopWaiting(t.Title)
	}
	return locales.TaskCutOffWaiting(t.Title)
}

// settle 是定那件事的几行：为什么停在这里（why 为真才写，标题已经说了的不再写），和那几颗按钮。
// 对话里那一行、「需要你的」那张卡片和它自己那一页定的是同一件事，叫的是同一个 Board。
func settle(task func() Task, b Board, why bool) {
	type shape struct {
		phase Phase
		left  bool
		later time.Time
	}
	ui.DynamicOn(func() shape { t := task(); return shape{t.Phase, len(t.Left) > 0, t.Later} }, func(sh shape) {
		t := ui.Untrack(task)
		switch {
		case t.PutOff():
			putOff(t, b)
		case sh.left:
			restop(task, b)
		case sh.phase == Interrupted:
			if why && t.Summary != "" {
				kit.Entry(theme.Row, func() {}, func() {
					ui.Text(func() string { return task().Summary }).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
				})
			}
			resume(t, b)
		}
	})
}

// putOff 是你说了以后再说的那一行：什么时候再提醒你，行尾「现在处理」叫它回来。和推迟了的审批收成的那一行一样。
func putOff(t Task, b Board) {
	back := approvals.Back(t.Later, ui.Current().Now())
	kit.Entry(theme.Row, func() { kit.Icon(kit.SymLater, theme.IconRow, theme.Secondary) }, func() {
		ui.Text(back).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
		kit.Button(locales.ApprovalTakeUp(), kit.Quiet, func() { kit.Tell(locales.CommonFailed(), b.TakeUp(t.ID)) })
	}).Label(locales.ApprovalPutOffLabel(t.Title, back))
}

// restop 是停不掉的：还在跑的命令一行一个，底下能以后再说、再停一次。
func restop(task func() Task, b Board) {
	left := ui.NewMemoFunc(func() []string { return task().Left }, slices.Equal)
	ui.For(left, func(l string) string { return l }, func(l string) {
		kit.Entry(theme.Row, func() { kit.Icon(kit.SymCommand, theme.IconRow, theme.Secondary) }, func() {
			ui.Text(l).Style(theme.Code, s.Grow(1), s.MinWidth(0), s.MaxLines(3)).Selectable()
		})
	})
	kit.Foot(func() {
		later(ui.Untrack(task).ID, b)
		ui.Spacer()
		kit.Button(locales.TaskStopAgain(), kit.Plain, func() { kit.Tell(locales.ChatNotStopped(), b.Stop(ui.Untrack(task).ID)) })
	})
}

// later 是一排最左的「以后再说」，和审批卡片上的一样。
func later(id int64, b Board) {
	kit.Button(locales.ApprovalLater(), kit.Plain, func() {
		_, err := b.PutOff(id)
		kit.Tell(locales.CommonFailed(), err)
	})
}

// Waits 是「需要你的」里一条支线的卡片：标题说它停在哪，底下和对话里那一行一样能定。
func Waits(task func() Task, b Board) {
	title := func() string {
		if t := task(); len(t.Left) == 0 {
			return Result(t)
		}
		return Status(task())
	}
	kit.Card(func() {
		kit.Ask(kit.Halted, ui.Untrack(task).Title, title, nil)
		settle(task, b, false)
	}).Role(ui.RoleGroup).Label(func() string { return locales.TaskLabel(task().Title, title()) })
}
