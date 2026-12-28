package tasks

import (
	"maps"
	"path"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 放回原样：支线改了你文件夹里的文件，改坏了能放回去。卡片上一行说改了几个、原来的留到哪天，
// 按钮打开一张单子，先看清哪些会变，再放。支线做完以后又变过的单独列着，不勾就不动。

// Round 是一轮活在你的文件夹里改了文件，原来的样子还在不在。
type Round struct {
	Number int
	Files  int       // 改了、新建、删掉了几个
	Back   int       // 其中几个已经放回原样
	Bytes  int64     // 留着的原件多大
	Ended  time.Time // 什么时候改完的
	Until  time.Time // 原件留到什么时候
	// Open 是还没看完改了哪些。Expired 是到期清掉了。
	Open, Expired bool
	// Unkept 是没留下原件的原因，空着就是留了。
	Unkept string
	// Commits 是这一轮里 git 有了新的提交，那些不动。
	Commits bool
}

// can 报告这一轮的单子能不能打开看。
func (r Round) can() bool { return !r.Open && !r.Expired && r.Unkept == "" && r.Files > 0 }

// ChangeKind 是一个文件被怎么了。
type ChangeKind string

const (
	FileChanged ChangeKind = "changed"
	FileMade    ChangeKind = "made"
	FileGone    ChangeKind = "gone"
)

// Change 是单子上的一样：一个文件，或者整个新建、整个删掉的文件夹。
type Change struct {
	Path   string // 从那个文件夹算起
	Kind   ChangeKind
	Folder bool
	Files  int    // 文件夹里有几个，文件是 1
	Since  bool   // 支线做完以后又变过
	Unkept string // 原件没留下来的原因，空着就是能放回
}

// Left 是没动的一样，和为什么。
type Left struct{ Path, Why string }

// PutBackDone 是放回去或者撤销以后怎么样了。
type PutBackDone struct {
	Files int
	Left  []Left
}

// Restorer 把一轮活改过的文件放回原样。每一样都可能要等，不在画界面的那个协程里叫。
type Restorer interface {
	// PutBackPlan 是现在放回去会动哪些。
	PutBackPlan(id int64, round int) ([]Change, error)
	// PutBack 放回 paths 这几样。做完以后又变过的，over 里也点了名才动。没动的都在 Left 里。
	PutBack(id int64, round int, paths, over []string) (PutBackDone, error)
	// UndoPutBack 撤销放回去的，又是支线改过的样子。
	UndoPutBack(id int64, round int) (PutBackDone, error)
}

// standing 是卡片上那一行：说什么，有没有那两颗按钮。空的就没有这一行。
type standing struct {
	title, under string
	offer, undo  bool
	round        int // 说的是哪一轮
}

// kept 是一个任务改过的文件此刻怎么样了。还没看完改了哪些的时候先不说。
func kept(t Task) (out standing) {
	if len(t.Rounds) == 0 || t.Rounds[0].Open {
		return out
	}
	r := t.Rounds[0]
	out.round = r.Number
	out.offer = slices.ContainsFunc(t.Rounds, func(r Round) bool { return r.can() && r.Back < r.Files })
	switch {
	case r.Unkept != "":
		if t.Changed == 0 && !out.offer { // 什么都没改，用不着说
			return standing{}
		}
		out.title, out.under = locales.PutBackUnkept(), r.Unkept
	case r.Expired:
		out.title, out.under = locales.PutBackChanged(r.Files), locales.PutBackExpired(kit.Date(r.Until))
	case r.Back >= r.Files:
		out.title, out.under, out.undo = locales.PutBackAll(r.Back), locales.PutBackUndoUntil(kit.Date(r.Until)), true
	case r.Back > 0:
		out.title, out.under, out.undo = locales.PutBackSome(r.Back, r.Files), locales.PutBackKept(kit.Date(r.Until)), true
	default:
		out.title, out.under = locales.PutBackChanged(r.Files), locales.PutBackKept(kit.Date(r.Until))
	}
	return out
}

// putBack 是卡片上的那一行，和它打开的单子。
func putBack(task func() Task, h Hands) {
	b := &back{task: task, h: h, c: ui.Current(), open: ui.NewSignal(false), at: ui.NewSignal(0), step: ui.NewSignal(reading), failed: ui.NewSignal(""),
		plan: ui.NewSignalFunc([]Change(nil), nil), picked: ui.NewSignalFunc(map[string]bool{}, nil), done: ui.NewSignalFunc(PutBackDone{}, nil)}
	ui.DynamicOn(func() standing { return kept(task()) }, func(now standing) {
		if now == (standing{}) {
			return
		}
		kit.Entry(theme.RowTall, func() { kit.Icon(kit.SymUndo, theme.IconRow, theme.Secondary) }, func() {
			kit.Two(func() { ui.Text(now.title).Style(theme.Body) }, func() { ui.Text(now.under).Style(theme.Note, theme.Figures) })
			if now.undo {
				kit.Button(locales.CommonUndo(), kit.Plain, func() { b.undo(now.round) }).Disabled(b.busy)
			}
			if now.offer {
				kit.Button(locales.PutBackOpen(), kit.Plain, b.show).Disabled(b.busy)
			}
		})
	})
	b.dialog()
}

// step 是单子走到哪一步。
type step int

const (
	reading step = iota // 在看哪些变过
	picking             // 等你挑
	working             // 在放
	undoing             // 在撤销
	leaving             // 放完了，有几样没动
	unmade              // 撤销完了，有几样没动
)

// back 是一张单子。
type back struct {
	task func() Task
	h    Hands
	c    *ui.Context

	open   *ui.Signal[bool]
	at     *ui.Signal[int] // 看的是哪一轮
	step   *ui.Signal[step]
	plan   *ui.Signal[[]Change]
	picked *ui.Signal[map[string]bool] // 勾上的
	done   *ui.Signal[PutBackDone]
	failed *ui.Signal[string]
	asked  int // 第几次去看，晚到的不算
}

func (b *back) busy() bool { s := b.step.Get(); return s == working || s == undoing }

// rounds 是能打开看的那几轮，新的在前。
func (b *back) rounds() []Round {
	return slices.DeleteFunc(slices.Clone(b.task().Rounds), func(r Round) bool { return !r.can() })
}

// round 是正看着的那一轮。
func (b *back) round() Round {
	for _, r := range b.task().Rounds {
		if r.Number == b.at.Get() {
			return r
		}
	}
	return Round{}
}

// aside 在旁边做一件要等的事，做完了回来接着。
func (b *back) aside(do func() (then func())) {
	run := func() { b.c.Post(do()) }
	if b.h.Aside != nil {
		b.h.Aside(run)
		return
	}
	go run()
}

// show 打开单子，停在最近还有没放回的那一轮。
func (b *back) show() {
	all := ui.Untrack(b.rounds)
	i := slices.IndexFunc(all, func(r Round) bool { return r.Back < r.Files })
	if i < 0 {
		return
	}
	b.failed.Set("")
	b.open.Set(true)
	b.look(all[i].Number)
}

// look 去看一轮现在放回去会动哪些。后来又变过的先不勾。
func (b *back) look(round int) {
	b.at.Set(round)
	b.step.Set(reading)
	b.asked++
	asked, id := b.asked, ui.Untrack(b.task).ID
	b.aside(func() func() {
		plan, err := b.h.Board.PutBackPlan(id, round)
		return func() {
			if asked != b.asked {
				return
			}
			if err != nil {
				b.open.Set(false)
				kit.Tell(locales.PutBackNotRead(), err)
				return
			}
			picked := map[string]bool{}
			for _, c := range plan {
				picked[c.Path] = c.group() == fresh
			}
			b.picked.Set(picked)
			b.plan.Set(plan)
			b.step.Set(picking)
		}
	})
}

// put 放回勾上的那几样。
func (b *back) put() {
	var paths, over []string
	for _, c := range b.plan.Peek() {
		if b.picked.Peek()[c.Path] {
			paths = append(paths, c.Path)
			if c.Since {
				over = append(over, c.Path)
			}
		}
	}
	id, round := ui.Untrack(b.task).ID, b.at.Peek()
	b.failed.Set("")
	b.step.Set(working)
	b.aside(func() func() {
		done, err := b.h.Board.PutBack(id, round, paths, over)
		return func() {
			if err != nil { // 可能已经放回了几样，重新看一遍再说
				b.failed.Set(err.Error())
				b.open.Set(true)
				b.look(round)
				return
			}
			b.finish(done, leaving, locales.PutBackAll(done.Files), round)
		}
	})
}

// undo 把一轮放回去的撤销掉。
func (b *back) undo(round int) {
	id := ui.Untrack(b.task).ID
	b.at.Set(round)
	b.failed.Set("")
	b.step.Set(undoing)
	b.aside(func() func() {
		done, err := b.h.Board.UndoPutBack(id, round)
		return func() {
			if err != nil {
				b.step.Set(picking)
				b.open.Set(false)
				kit.Tell(locales.PutBackNotUndone(), err)
				return
			}
			b.finish(done, unmade, locales.PutBackUndone(done.Files), round)
		}
	})
}

// finish 说做完了。有没动的就留在窗口里一样样说清是哪个、为什么，都动了才只给一句提示。
func (b *back) finish(done PutBackDone, with step, said string, round int) {
	b.done.Set(done)
	if b.step.Set(with); len(done.Left) > 0 {
		b.open.Set(true)
		return
	}
	b.open.Set(false)
	if with == leaving {
		b.c.ToastAction(said, locales.CommonUndo(), func() { b.undo(round) })
	} else {
		b.c.Toast(said)
	}
}

// group 是单子上的三组。
type group int

const (
	fresh  group = iota // 支线做完以后没再变过，先勾上
	since               // 后来又变过，不勾就不动
	cannot              // 原件没留下
)

func (c Change) group() group {
	switch {
	case c.Unkept != "":
		return cannot
	case c.Since:
		return since
	}
	return fresh
}

// line 是单子里的一行。
type line struct {
	key   string
	head  string  // 组的标题
	about string  // 标题底下的一句
	every []int   // 这一组全部，是 plan 里的第几个
	file  *Change // 一个文件
	left  *Left   // 没动的一样
}

// lines 把单子排成一行行。
func lines(plan []Change) (out []line) {
	var of [3][]int
	for i, c := range plan {
		of[c.group()] = append(of[c.group()], i)
	}
	for g, all := range of {
		if len(all) == 0 {
			continue
		}
		switch group(g) {
		case since:
			out = append(out, line{key: "since", head: locales.PutBackSince()}, line{key: "since about", about: locales.PutBackSinceAbout()})
		case cannot:
			out = append(out, line{key: "cannot", head: locales.PutBackCannot()})
		}
		if len(all) > 1 && group(g) != cannot {
			out = append(out, line{key: "every " + string(rune('0'+g)), every: all})
		}
		for _, i := range all {
			out = append(out, line{key: "file " + plan[i].Path, file: &plan[i]})
		}
	}
	return out
}

// many 是到这么多行就只画看得见的。
const many = 60

// first 是单子比底下那几句小字先缩多少倍，等于单子缩到头了才轮到它们。
const first = 1000

// roll 是一列行，短的有多高占多高，长的滚。窗口矮了先缩它，缩到还看得见一行为止：看不见要动哪些就不该按得下去。
func roll(all []line, label string, row func(l line)) {
	in := s.Of(s.Width(s.Fill), s.Background(theme.Group), s.Radius(theme.RadiusCard)) // 不能再加 Overflow，加了就滚不动
	one := func() float32 { return theme.Row*theme.Ratio() + 2*theme.XS }
	if len(all) <= many {
		ui.ScrollView().Label(label).Style(in, s.MaxHeight(theme.BackHeight), s.MinHeight(one), s.Shrink(first), s.Padding(theme.XS, 0)).Children(func() {
			for _, l := range all {
				row(l)
			}
		})
		return
	}
	ui.List(all, func(l line) string { return l.key }, func(l line, _ ui.ListRow) { row(l) }).EstimatedRowHeight(theme.Row).Label(label).
		Style(in, s.Height(theme.BackHeight), s.Shrink(first), s.MinHeight(one), s.Padding(theme.XS, 0))
}

// dialog 画那个窗口。
func (b *back) dialog() {
	kit.Dialog(b.open, theme.EditorWidth, func(panel ui.Element) {
		title := func() string {
			switch n := len(b.done.Get().Left); b.step.Get() {
			case leaving:
				return locales.PutBackLeft(n)
			case unmade:
				return locales.PutBackUndoLeft(n)
			}
			return locales.PutBackTitle()
		}
		over := func() bool { s := b.step.Get(); return s == leaving || s == unmade }
		panel.Label(title)
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		ui.DynamicOn(over, func(over bool) {
			if over {
				b.leftovers()
			} else {
				b.list()
			}
		})
	})
}

// leftovers 是放完以后没动的那几样。
func (b *back) leftovers() {
	done, undone := b.done.Peek(), b.step.Peek() == unmade
	if done.Files > 0 {
		said := locales.PutBackAll(done.Files)
		if undone {
			said = locales.PutBackUndone(done.Files)
		}
		ui.Text(said).Style(theme.Body, s.TextColor(theme.Secondary))
	}
	var all []line
	for i := range done.Left {
		all = append(all, line{key: done.Left[i].Path, left: &done.Left[i]})
	}
	roll(all, locales.PutBackCannot(), func(l line) {
		kit.Still(theme.RowTall, func() { reason(l.left.Path, l.left.Why) })
	})
	round := b.at.Peek()
	kit.Choices(func(big kit.Large) {
		if done.Files > 0 && !undone {
			big.Button(locales.CommonUndo(), kit.Plain, func() { b.undo(round) })
			ui.Spacer()
		}
		big.Button(locales.CommonDone(), kit.Prominent, func() { b.open.Set(false) })
	})
}

// list 是挑哪些放回去的那一页。
func (b *back) list() {
	ui.Text(locales.PutBackAbout()).Style(theme.Note, s.LineHeight(theme.LeadPassage))
	ui.Show(func() bool { return len(b.rounds()) > 1 }, func() {
		kit.PopUp(locales.PutBackRound(), func() string { return b.name(b.round()) }, func(m *ui.Menu) {
			for _, r := range ui.Untrack(b.rounds) {
				kit.Pick(m, b.name(r), r.Number == b.at.Peek(), func() { b.look(r.Number) })
			}
		})
	})
	ui.DynamicOn(func() bool { return b.step.Get() == reading }, func(on bool) {
		if on {
			waits(locales.PutBackReading)
			return
		}
		plan := b.plan.Peek()
		if len(plan) == 0 {
			ui.Text(locales.PutBackNothing()).Style(theme.Body, s.TextColor(theme.Secondary)).Role(ui.RoleStatus)
			return
		}
		roll(lines(plan), locales.PutBackTitle(), func(l line) { b.row(plan, l) })
	})
	ui.ScrollView().Label(locales.PutBackAbout).Style(s.Width(s.Fill), s.Gap(theme.XS), s.MinHeight(0), s.Shrink(1)).Children(func() {
		note := func(text string) { ui.Text(text).Style(theme.Note, theme.Figures, s.LineHeight(theme.LeadPassage)) }
		ui.Show(func() bool { return b.later() > 0 }, func() { // 单子长的时候那一组在底下，这里先说一声
			ui.Text(func() string { return locales.PutBackLater(b.later()) }).Style(theme.Note, theme.Figures, s.LineHeight(theme.LeadPassage))
		})
		ui.DynamicOn(b.round, func(r Round) {
			if r.Commits {
				note(locales.PutBackCommits())
			}
			note(locales.PutBackOutside())
			if !r.Until.IsZero() {
				note(locales.PutBackRoom(kit.Date(r.Until), kit.Bytes(r.Bytes)))
			}
		})
		kit.Refused(b.failed)
	})
	kit.Choices(func(big kit.Large) {
		ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(b.step.Get, func(at step) {
				switch at {
				case working:
					waits(locales.PutBackWorking)
				case undoing:
					waits(locales.PutBackUndoing)
				case picking:
					ui.Show(func() bool { return b.round().Back > 0 }, func() {
						big.Button(locales.CommonUndo(), kit.Plain, func() { b.undo(b.at.Peek()) })
					})
				}
			})
		})
		big.Button(locales.CommonCancel(), kit.Plain, func() { b.open.Set(false) }).Disabled(b.busy)
		big.Button(func() string { return locales.PutBackDo(b.count()) }, kit.Prominent, b.put).Disabled(func() bool { return b.step.Get() != picking || b.count() == 0 })
	})
}

// waits 是正在做的一件要等的事。
func waits(what func() string) {
	ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MinHeight(theme.Pt(theme.Row))).Role(ui.RoleStatus).Children(func() {
		kit.Busy(theme.SpinSmall)
		ui.Text(what).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary))
	})
}

// name 是一轮叫什么：什么时候改完的，几个文件。
func (b *back) name(r Round) string {
	return locales.PutBackRoundOf(kit.DayTime(r.Ended, b.h.Now()), r.Files)
}

// count 是勾上的一共几个文件。
func (b *back) count() (n int) {
	picked := b.picked.Get()
	for _, c := range b.plan.Get() {
		if picked[c.Path] {
			n += c.Files
		}
	}
	return n
}

// later 是后来又变过、还没勾上的有几个。
func (b *back) later() (n int) {
	picked := b.picked.Get()
	for _, c := range b.plan.Get() {
		if c.group() == since && !picked[c.Path] {
			n += c.Files
		}
	}
	return n
}

func (b *back) pick(on bool, paths ...string) {
	next := maps.Clone(b.picked.Peek())
	for _, p := range paths {
		next[p] = on
	}
	b.picked.Set(next)
}

// row 画单子里的一行。
func (b *back) row(plan []Change, l line) {
	switch {
	case l.head != "":
		ui.Text(l.head).Style(theme.Section, s.Padding(theme.MD, theme.MD, theme.XS, theme.MD)).Role(ui.RoleHeading)
	case l.about != "":
		ui.Text(l.about).Style(theme.Note, s.LineHeight(theme.LeadPassage), s.Padding(0, theme.MD, theme.XS, theme.MD))
	case l.every != nil:
		n, paths := 0, make([]string, len(l.every))
		for i, at := range l.every {
			n, paths[i] = n+plan[at].Files, plan[at].Path
		}
		on := kit.Mirror(func() bool {
			picked := b.picked.Get()
			return !slices.ContainsFunc(paths, func(p string) bool { return !picked[p] })
		})
		label := locales.PutBackEvery(n)
		kit.EntryCheck(theme.Row, label, on, func() { b.pick(on.Peek(), paths...) }, func() {
			ui.Text(label).Style(theme.Body, theme.OneLine, theme.Figures)
		})
	case l.file.group() == cannot:
		kit.Entry(theme.RowTall, func() {}, func() { reason(called(*l.file), l.file.Unkept) }) // 和上面能勾的对齐
	default:
		b.file(*l.file)
	}
}

// file 是一个能勾的文件：叫什么、在哪，右端写勾上会怎么样。
func (b *back) file(c Change) {
	on := kit.Mirror(func() bool { return b.picked.Get()[c.Path] })
	what := map[ChangeKind]func() string{FileChanged: locales.PutBackDoChanged, FileMade: locales.PutBackDoMade, FileGone: locales.PutBackDoGone}[c.Kind]()
	name, under := called(c), ""
	if c.Folder {
		under = locales.PutBackFolderOf(c.Files)
	} else if dir := path.Dir(c.Path); dir != "." {
		name, under = path.Base(c.Path), dir
	}
	kit.EntryCheck(theme.Row, kit.Say(name, under, what), on, func() { b.pick(on.Peek(), c.Path) }, func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			ui.Text(name).Style(theme.Body, theme.OneLine, s.MinWidth(0))
			if under != "" {
				ui.Text(under).Style(theme.Note, theme.OneLine, theme.Figures, s.MinWidth(0))
			}
		})
		kit.Plainly(what).Style(s.Shrink(0))
	})
}

// called 是一样东西在单子上叫什么，文件夹后面带一道斜杠。
func called(c Change) string {
	if c.Folder {
		return c.Path + "/"
	}
	return c.Path
}

// reason 是没动、放不回去的一样，底下写为什么。
func reason(name, why string) {
	kit.Two(func() { ui.Text(name).Style(theme.Body, theme.OneLine) }, func() { ui.Text(why).Style(theme.Note, s.LineHeight(theme.LeadPassage)) })
}
