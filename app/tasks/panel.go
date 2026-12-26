package tasks

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Group 是一件后台任务要你做什么：等你、在做、做完了。右栏按这个分组，等你的在最上。
type Group int

const (
	NeedsYou Group = iota // 等你批准、等你回答，或者中断了等你说接不接着做
	Working
	Over // 做完、没做成、停了
)

// Group 是这一件在哪一组。
func (t Task) Group() Group {
	switch t.Phase {
	case AwaitingApproval, AwaitingAnswer, Interrupted:
		return NeedsYou
	}
	if t.Phase.Over() {
		return Over
	}
	return Working
}

// Name 是这一组叫什么。
func (g Group) Name() string {
	switch g {
	case NeedsYou:
		return locales.TaskGroupNeedsYou()
	case Working:
		return locales.TaskGroupWorking()
	}
	return locales.TaskGroupOver()
}

// ordered 是右栏里的次序：一组一组排，组里原样，做完的最近的在前。
func ordered(ts []Task) []Task {
	out := slices.Clone(ts)
	slices.SortStableFunc(out, func(a, b Task) int {
		switch {
		case a.Group() != b.Group():
			return int(a.Group()) - int(b.Group())
		case a.Group() == Over:
			return b.Ended.Compare(a.Ended)
		}
		return 0
	})
	return out
}

// shown 是先亮出几件：没做完的全亮，做完的只露最近一件。
func shown(ts []Task) int {
	o := ordered(ts)
	if i := slices.IndexFunc(o, func(t Task) bool { return t.Group() == Over }); i >= 0 {
		return i + 1
	}
	return len(o)
}

// Panel 是右侧栏里的后台任务：正在做的写做到哪，停下来的写结果。点一下到对话里那张卡片。
// 按要你做什么分组，空的组不出现：等你的，在做的，做完的先只露最近一件。不止一组时每组上面一行组名。
func Panel(ts *ui.Signal[[]Task], now func() time.Time, show func(id int64)) {
	order := func() []Task { return ordered(ts.Get()) }
	few := func() int { return shown(ts.Get()) }
	// heads 是每一组打头的那一件，它上面写组名。只有一组时不写，一看就知道。
	heads := func() map[int64]Group {
		out := map[int64]Group{}
		last := Group(-1)
		for _, t := range order() {
			if g := t.Group(); g != last {
				out[t.ID], last = g, g
			}
		}
		if len(out) < 2 {
			return nil
		}
		return out
	}
	kit.SectionWith(locales.TaskHeading(), order, func(t Task) int64 { return t.ID }, func(n int) string { return locales.TaskAll(n) }, kit.SectionMore{Few: few}, func(t Task) {
		ui.DynamicOn(func() string {
			if g, ok := heads()[t.ID]; ok {
				return g.Name()
			}
			return ""
		}, func(name string) {
			if name != "" {
				ui.Text(name).Style(theme.Note, s.TextColor(theme.Secondary), s.Padding(theme.SM, theme.MD, 0, theme.MD))
			}
		})
		kit.Line(kit.Say(t.Title, t.Word()), theme.RowTall, func() { show(t.ID) }, func() {
			kit.Two(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
					ui.Text(t.Title).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
					at := t.Ended
					if at.IsZero() {
						at = t.Started
					}
					ui.Text(kit.When(at, now())).Style(theme.Note, theme.Figures, s.Shrink(0))
				})
			}, func() {
				line := t.Word()
				switch {
				case len(t.Left) > 0:
					line = locales.TaskWontStop()
				case t.Phase == Running && t.Doing != "":
					line = t.Doing
				}
				kit.Plainly(line).Style(theme.OneLine)
			})
		})
	})
}
