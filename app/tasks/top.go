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

const (
	long = 10 * time.Minute // 头一步到现在过了这么久，才算做了好一会儿
	few  = 3                // 先亮出最近几步
)

// steps 是此刻值得放在顶上的几步。经过里本来一句一行都写着，刚开始的时候看那里就够了。
func (t Task) steps(now time.Time) []Step {
	if len(t.Trail) < 2 || now.Sub(t.Trail[0].At) < long {
		return nil
	}
	return t.Trail
}

// Top 是任务那一页顶上的一小块：从哪来的一行，做了好一会儿的再有最近几步，各写着什么时候。
// 鲸鱼看过结果、没出声的，最后一行灰字说为什么。点来处就 back 回那一处，点一步就 look 到经过里
// 那一条。三样都没有就什么都不画。
func Top(task func() Task, now func() time.Time, back func(From), look func(entry int64)) {
	from := ui.NewMemoFunc(func() From { return task().From }, func(a, b From) bool { return a == b })
	steps := ui.NewMemoFunc(func() []Step { return task().steps(now()) }, slices.Equal)
	quiet := ui.NewMemoFunc(func() Quiet {
		if q := task().Quiet; q != nil {
			return *q
		}
		return Quiet{}
	}, func(a, b Quiet) bool { return a == b })
	open := ui.NewSignal(false)
	ui.Show(func() bool { return from.Get().Kind != "" || len(steps.Get()) > 0 || quiet.Get().Text != "" }, func() {
		kit.Card(func() {
			ui.DynamicOn(from.Get, func(f From) {
				if f.Kind != "" {
					origin(f, now, back)
				}
			})
			earlier := func() []Step { all := steps.Get(); return all[:max(0, len(all)-few)] }
			ui.Show(func() bool { return len(earlier()) > 0 }, func() {
				count := func() string { return locales.TaskEarlier(len(earlier())) }
				kit.Opener("", open.Get, func() { open.Set(!open.Peek()) }, func() {
					ui.Text(count).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
				}).Label(count)
				kit.Reveal(open.Get, func() {
					ui.ScrollView().Label(count).Style(s.Width(s.Fill), s.MaxHeight(theme.BackHeight), s.MinHeight(0)).Children(func() {
						list(earlier, now, look)
					})
				})
			})
			list(func() []Step { all := steps.Get(); return all[max(0, len(all)-few):] }, now, look)
			ui.DynamicOn(quiet.Get, func(q Quiet) {
				if q.Text != "" {
					hushed(q, now)
				}
			})
		}).Role(ui.RoleGroup).Label(locales.TaskTop)
	})
}

func list(steps func() []Step, now func() time.Time, look func(entry int64)) {
	ui.For(steps, func(st Step) int64 { return st.Entry }, func(st Step) {
		at := kit.When(st.At, now())
		kit.EntryButton(theme.Row, kit.Say(st.Text, at), func() { look(st.Entry) }, func() {}, func() {
			ui.Text(st.Text).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
			ui.Text(at).Style(theme.Note, theme.Figures, s.Shrink(0))
		})
	})
}

// hushed 是没出声的那一行，只给人看，点不了。
func hushed(q Quiet, now func() time.Time) {
	at := kit.When(q.At, now())
	height := theme.Row
	if q.Said != "" {
		height = theme.RowTall
	}
	kit.Entry(height, func() {}, func() {
		kit.Two(func() {
			ui.Text(q.Text).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.MinWidth(0))
		}, func() {
			if q.Said != "" {
				ui.Text(q.Said).Style(theme.Note, theme.OneLine, s.TextColor(theme.Secondary), s.MinWidth(0))
			}
		})
		ui.Text(at).Style(theme.Note, theme.Figures, s.Shrink(0))
	}).Label(kit.Say(q.Text, q.Said, at))
}

// sources 是每一种来处的图标，和对话里那一处用的一样。
var sources = map[FromKind]string{FromSaid: kit.SymVisit, FromRun: kit.Routine, FromForward: kit.HandIn, FromWhale: kit.HandIn}

func origin(f From, now func() time.Time, back func(From)) {
	words, icon, at := f.words(), sources[f.Kind], kit.When(f.At, now())
	if f.Kind == FromSaid && f.Text == "" {
		icon = kit.SymAttach
	}
	kit.EntryButton(theme.Row, kit.Say(words, at), func() { back(f) }, func() { kit.Icon(icon, theme.IconRow, theme.Secondary) }, func() {
		ui.Text(words).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
		ui.Text(at).Style(theme.Note, theme.Figures, s.Shrink(0))
		kit.Arrow()
	})
}

// words 是来处那一行写的：你说的话，没说话只给了文件的写文件名，自动化写名字，别的鲸鱼来的写是谁。
func (f From) words() string {
	switch {
	case f.Kind == FromRun:
		return locales.TaskFromRun(f.Text)
	case f.Kind == FromForward:
		return kit.Named(func(name string) string { return locales.TaskFromForward(name, f.Text) }, f.Name)
	case f.Kind == FromWhale:
		return kit.Named(func(name string) string { return locales.TaskFromWhale(name, f.Text) }, f.Name)
	case f.Text == "":
		return locales.TaskFromFiles(f.Files)
	}
	return locales.TaskFromSaid(f.Text)
}
