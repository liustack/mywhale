package approvals

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Goal 是一张新目标的卡片上写的：代号，目标那一句。
// Blank 是你按了「新目标」，鲸鱼还没写上。
type Goal struct {
	Codename, Goal string
	Blank          bool
}

// GoalCard 是一张新目标：代号和目标两格，鲸鱼写好了你还能改，按「创建」就有了。
// 两格都要写，代号宽过左栏的一行就当场说，建不了。
func GoalCard(r Request, desk Desk) {
	g := *r.Goal
	name, duty, wrong := ui.NewSignal(g.Codename), ui.NewSignal(g.Goal), ui.NewSignal("")
	hint := ""
	if g.Blank {
		hint = locales.ApprovalGoalWriting()
	}
	ready := func() bool {
		n := strings.TrimSpace(name.Get())
		return n != "" && engine.NameWidth(n) <= engine.MaxNameWidth && strings.TrimSpace(duty.Get()) != ""
	}
	create := func() {
		if !ui.Untrack(ready) {
			return
		}
		n, d := strings.TrimSpace(name.Peek()), strings.Join(strings.Fields(duty.Peek()), " ")
		if g.Blank || n != g.Codename || d != g.Goal {
			if err := desk.AmendProposal(r.ID, n, d); err != nil {
				wrong.Set(err.Error())
				return
			}
		}
		kit.Tell(locales.CommonFailed(), desk.Approve(r.ID))
	}
	ui.Watch(func() bool { return engine.NameWidth(strings.TrimSpace(name.Get())) > engine.MaxNameWidth }, func(over, _ bool) {
		switch {
		case over:
			wrong.Set(locales.OneThingNameTooLong())
		case wrong.Peek() == locales.OneThingNameTooLong():
			wrong.Set("")
		}
	})
	kit.Card(func() {
		kit.Ask(kit.SymCompose, about(r), locales.ApprovalGoal(), nil)
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.MD), s.Gap(theme.MD)).Children(func() {
			above(locales.WhaleFieldCodename(), func() {
				kit.Field(name, hint).MaxLength(engine.MaxNameWidth).OnSubmit(create).Label(locales.WhaleFieldCodename()).Style(s.Width(s.Fill))
			})
			above(locales.WhaleJob(), func() {
				kit.Area(duty, hint, theme.AreaShort).OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 { // 一句话的事，回车就是建
						create()
						return true
					}
					return false
				}).Label(locales.WhaleJob())
			})
			kit.Refused(wrong)
		})
		kit.Foot(func() {
			Later(r.ID, desk)
			kit.Button(locales.ApprovalGoalDrop(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), desk.Deny(r.ID)) })
			kit.Button(locales.ApprovalGoalCreate(), kit.Prominent, create).Disabled(func() bool { return !ready() })
		})
	}).Role(ui.RoleGroup).Label(r.Label())
}

// above 是格名写在格子上面的一格：卡片窄，左边排不下一列格名。
func above(what string, fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS)).Children(func() {
		ui.Text(what).Style(theme.Note)
		fn()
	})
}
