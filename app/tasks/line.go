package tasks

import (
	"path/filepath"
	"reflect"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Status 是一个任务此刻怎么样了，对话里那一行、右栏和它自己那一页说的都是这一句。
// 排着队的说排在谁后面。做完的改了文件才说改了几个，没核对上的照实说，从不说成做完了。
func Status(t Task) string {
	switch {
	case len(t.Left) > 0:
		return locales.TaskWontStop()
	case t.Stopping:
		return locales.TaskStopping()
	case t.Behind != "" && !t.Phase.Over():
		return locales.TaskBehind(t.Behind)
	}
	out := t.Word()
	if t.done() && t.Changed > 0 {
		out += " · " + locales.TaskChanged(t.Changed)
	}
	return out
}

// done 报告它这一轮做到头了：做完了、它说做完了、没做成。这样的还能接着同一件事再做。
func (t Task) done() bool {
	return t.Phase == Verified || t.Phase == Claimed || t.Phase == Failed
}

// Where 是它在哪个文件夹做，只写文件夹的名字。在它自己的文件夹里做的是空的。
func Where(t Task) string {
	if t.Folder == "" {
		return ""
	}
	return filepath.Base(t.Folder)
}

// Under 是一个任务名字下面那一行：在哪个文件夹，此刻怎么样了。对话里那一行和右栏写的都是它。
func Under(t Task) string {
	if w := Where(t); w != "" {
		return w + " · " + Status(t)
	}
	return Status(t)
}

// Line 是对话里的一个任务：一行卡片，在哪个文件夹做什么，后面是此刻怎么样了。点这一行推进来它自己的那一页。
// 中断了的、停不掉的，就在这张卡片上定接不接着做、再停一次，和它那一页、「需要你的」里定的是同一件事。
// 它要批准、要回答的，对话在这一行底下摆出同样的卡片。
func Line(task func() Task, b Board, look func(id int64)) {
	now := ui.NewMemoFunc(task, func(a, b Task) bool { return reflect.DeepEqual(a, b) })
	under := func() string { return Under(now.Get()) }
	type lead struct{ busy, halted bool }
	c := kit.Card(func() {
		kit.EntryButton(theme.RowTall, "", func() { look(ui.Untrack(now.Get).ID) }, func() {
			ui.DynamicOn(func() lead { t := now.Get(); return lead{t.working(), t.Halted()} }, func(l lead) {
				switch {
				case l.busy:
					kit.Busy(theme.SpinSmall)
				case l.halted:
					kit.AskMark(kit.Halted, ui.Untrack(now.Get).Title)
				default:
					kit.Icon(kit.Task, theme.IconHead, theme.Secondary)
				}
			})
		}, func() {
			kit.Two(func() {
				ui.Text(func() string { return now.Get().Title }).Style(theme.Headline, theme.OneLine).Role(ui.RoleHeading)
			}, func() { kit.Plainly(under).Style(theme.OneLine) })
			kit.Arrow()
		}).Label(func() string { t := now.Get(); return kit.Say(t.Title, Where(t), Status(t)) })
		ui.Show(func() bool { t := now.Get(); return t.Halted() || t.PutOff() }, func() { settle(now.Get, b, true) })
	})
	c.Role(ui.RoleGroup).Label(func() string { return locales.TaskLabel(now.Get().Title, Status(now.Get())) })
}

// working 报告它这会儿真在干活：没在排队，没在等你，也没在停。
func (t Task) working() bool {
	return t.Phase == Running && t.Behind == "" && !t.Stopping && len(t.Left) == 0
}
