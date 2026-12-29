package chat

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// still 是你不在时来的、这会儿还等你定的：要你批准、回答的，和停在半路的支线。定了的、推迟了的不再说。
type still struct{ asks, halted []int64 }

func (l still) count() int { return len(l.asks) + len(l.halted) }

func (v *Stage) waiting(t *Thread) (out still) {
	m := t.missed.Get()
	for _, ask := range m.Waiting {
		if v.Due(ask) {
			out.asks = append(out.asks, ask)
		}
	}
	for _, task := range m.Halted {
		if v.Halts(task) {
			out.halted = append(out.halted, task)
		}
	}
	return out
}

// leftAt 报告「你不在时」那一行是不是在 l 上面：它是你离开以后的头一条，而且还有事可说。
func (v *Stage) leftAt(t *Thread, l *line) bool {
	m := t.missed.Get()
	if m.After >= l.id {
		return false
	}
	if prev := l.prev.Get(); prev != nil && prev.id > m.After {
		return false
	}
	return m.Threads.Count+m.Runs.Count+m.Failed.Count > 0 || v.waiting(t).count() > 0
}

// whileAway 是你离开的那一处的一行：几条支线有结果了，自动化跑了几次，几件没做成，几件等你定。
// 数是应用数的，每个都点得动，带你去头一件那里。
func (v *Stage) whileAway(t *Thread, l *line) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.Center), s.Align(s.Center), s.Gap(theme.MD), s.Dynamic(func() s.Attr {
		if apart(l.prev.Get(), l) { // 底下的时间自己留了白
			return s.PaddingBottom(0)
		}
		return s.PaddingBottom(theme.LG)
	})).Role(ui.RoleGroup).Label(locales.AwayTitle()).Children(func() {
		ui.Text(locales.AwayTitle).Style(theme.Note).Unselectable()
		m := t.missed.Peek()
		for _, c := range []struct {
			words func(int) string
			came  int
			first int64
		}{{locales.AwayThreads, m.Threads.Count, m.Threads.First}, {locales.AwayRuns, m.Runs.Count, m.Runs.First}, {locales.AwayFailed, m.Failed.Count, m.Failed.First}} {
			if c.came > 0 {
				kit.Button(c.words(c.came), kit.Quiet, func() { t.Reveal(c.first) })
			}
		}
		ui.Show(func() bool { return v.waiting(t).count() > 0 }, func() {
			kit.Button(func() string { return locales.AwayWaiting(v.waiting(t).count()) }, kit.Quiet, func() {
				switch l := ui.Untrack(func() still { return v.waiting(t) }); {
				case len(l.asks) > 0:
					v.Settle(l.asks[0])
				case len(l.halted) > 0:
					v.SettleTask(l.halted[0])
				}
			})
		})
	})
}
