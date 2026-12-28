package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 右栏平常是这头鲸鱼的详情。点开一件例行任务或者全部产物，
// 就在详情上面推进来一页，关掉它又是详情。原来右栏收着的，关掉以后还收着。
// 这一页和详情一样宽，右栏开着的时候推进来，对话不用再挪一次。

type leafKind uint8

const (
	noLeaf    leafKind = iota
	choreLeaf          // 一件例行任务
	filesLeaf          // 全部产物
	bookLeaf           // 它记住的
	wayLeaf            // 它记住的一件活怎么做
)

// leaf 是推进来的一页是什么。
type leaf struct {
	kind leafKind
	id   int64
	back bool // 从右栏里点进来的，关掉它是退回去
	over bool // 从记忆那一页点进来的，退回去是那一页
}

func (l leaf) is(kind leafKind, id int64) bool { return l.kind == kind && l.id == id }

// sheaf 是右栏里推进来的那一页，和开它关它要记着的。
type sheaf struct {
	want  *ui.Signal[leaf] // 该开着哪一页，零值是没有
	drawn *ui.Signal[leaf] // 正画着哪一页，收走的路上还画着它
	in    *ui.Animated     // 推进来多少
	el    ui.Element
	kept  map[int64]leaf // 每头鲸鱼那边开着的一页，切走再回来还在
}

func newSheaf() sheaf {
	return sheaf{want: ui.NewSignal(leaf{}), drawn: ui.NewSignal(leaf{}), kept: map[int64]leaf{}}
}

// into 从右栏里推进来一页，它左上角是退回去的箭头。
func (w *Window) into(kind leafKind, id int64) { w.turn(leaf{kind: kind, id: id, back: true}) }

// turn 推进来一页。
func (w *Window) turn(l leaf) {
	if !ui.Untrack(w.sides[1].open.Get) {
		w.reveal(1)
	}
	w.leaf.want.Set(l)
}

// shut 关掉推进来的一页，返回本来有没有。焦点在里面的，回到主对话的输入框。
func (w *Window) shut() bool {
	if w.leaf.want.Peek() == (leaf{}) {
		return false
	}
	inside := ui.Untrack(w.within)
	w.leaf.want.Set(leaf{})
	if inside {
		w.thread().Focus()
	}
	return true
}

// retreat 离开推进来的一页：从记忆那一页点进来的退到那一页，还停在那一条上，别的都关掉。
func (w *Window) retreat() {
	if l := w.leaf.want.Peek(); l.over {
		w.turn(leaf{kind: bookLeaf, id: l.id, back: l.back})
		return
	}
	w.shut()
}

// unwrite 是正改着一篇怎么做时按 Esc：不改了，返回有没有在改。
func (w *Window) unwrite() bool {
	l := w.leaf.want.Peek()
	return l.kind == wayLeaf && w.ways.Cancel(w.whale.Peek(), l.id)
}

// recall 打开它记住的一件活怎么做的那一篇。
func (w *Window) recall(whale, id int64) {
	m, ok := w.sv.Memories.Find(whale, id)
	if !ok {
		w.c.Toast(locales.ErrorMemoryGone())
		return
	}
	w.Go(whale)
	w.turn(leaf{kind: wayLeaf, id: m.ID})
}

// within 报告焦点在不在推进来的那一页里。
func (w *Window) within() bool {
	return w.leaf.want.Get() != (leaf{}) && w.leaf.el != (ui.Element{}) && w.leaf.el.FocusWithin()
}

// typing 是光标在对话的输入框里。这时候按数字打出来的是字，选不了选项。
func (w *Window) typing() bool { return w.at.Get() != 0 && w.talking().Typing() }

// binds 让画着的那一页跟着该开的走：打开当场换上，关掉的等它滑出去再撤。
func (w *Window) binds(right *panel) {
	w.leaf.in = ui.NewAnimated(0, theme.Slide)
	type state struct {
		want              leaf
		open, away, still bool
	}
	ui.Watch(func() state {
		return state{w.leaf.want.Get(), right.open.Get(), right.away(), w.leaf.in.Get() < 0.002}
	}, func(now, _ state) {
		none := leaf{}
		switch {
		case now.want != none:
			w.leaf.drawn.Set(now.want)
			if now.away {
				w.leaf.in.Jump(1)
			} else {
				w.leaf.in.Set(1)
			}
		case now.away || w.leaf.drawn.Peek() == none:
			w.leaf.in.Jump(0)
			w.leaf.drawn.Set(none)
		case now.open: // 底下是详情，这一页自己滑出去
			w.leaf.in.Set(0)
			if now.still {
				w.leaf.drawn.Set(none)
			}
		}
	})
}

// column 是右栏里的东西：底下一层详情，上面推进来的一页。
func (w *Window) column() {
	right := w.sides[1]
	none := func() bool { return w.leaf.drawn.Get() == (leaf{}) }
	covered := func() bool { return !none() && w.leaf.in.Get() > 0.998 }
	ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0), s.Width(right.width)).Hidden(covered).AccessHidden(w.pushed).Children(w.inspector)
	el := ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(right.width), s.Background(theme.Canvas), s.X(func() float32 {
		return right.whole((1 - w.leaf.in.Get()) * right.width())
	})).Hidden(none).AccessHidden(w.pushed)
	el.Children(func() {
		ui.DynamicOn(w.leaf.drawn.Get, func(l leaf) {
			switch l.kind {
			case choreLeaf:
				w.chorePage(l.id)
			case filesLeaf:
				w.filesPage()
			case bookLeaf:
				w.bookPage(l.id)
			case wayLeaf:
				w.wayPage(l.id)
			}
		})
	})
	w.leaf.el = el
}

// lid 是推进来的一页的头：这样东西叫什么，怎么离开这一页，act 是右端能做的事，可以没有。
// 从右栏里点进来的，左上角一个箭头退回去。从对话里直接打开的，底下没有上一层，同一个地方是个叉。
func (w *Window) lid(title func() string, shut string, act func()) {
	kit.Edge(func() float32 { return theme.BarHeight }, false)
	if l := w.leaf.drawn.Peek(); l.back || l.over {
		shut = ""
	}
	// 这一条就在工具栏上，窗口右上角钉着开关右栏的按钮，给它让开。
	kit.PageHead(kit.PageTop{Name: title, Trail: func() float32 { return w.nook() + theme.XS }, Back: w.retreat, Shut: shut, Tools: act})
}

// chorePage 是一件例行任务的详情。
func (w *Window) chorePage(id int64) {
	whale := w.whale.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		w.chores.Page(whale, id, func() float32 { return theme.BarHeight }, func(task int64) {
			k, _ := w.sv.Tasks.Task(task)
			w.show(whale, k.Card)
		}, func(entry int64) { w.show(whale, entry) })
		w.lid(w.chores.Name(whale, id), locales.LeafCloseRoutine(), func() {
			kit.Button(locales.CommonEdit, kit.Plain, func() { w.chores.EditOf(whale, id) })
		})
	})
	there := func() bool {
		return slices.ContainsFunc(w.sv.Routines.Routines(whale), func(r routines.Routine) bool { return r.ID == id })
	}
	ui.OnCleanup(w.sv.Routines.Watch(func() { // 删掉了就关上
		w.c.Post(func() {
			if w.leaf.want.Peek().is(choreLeaf, id) && !there() {
				w.shut()
			}
		})
	}))
}

// filesPage 是全部产物。
func (w *Window) filesPage() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(locales.MenuAllFiles()).Children(func() {
		whale := w.whale.Peek()
		w.shelf(whale).Page(whale, func() float32 { return theme.BarHeight })
		w.lid(locales.LeafFiles, locales.LeafCloseFiles(), nil)
	})
}

// wayPage 是它记住的一件活怎么做。
func (w *Window) wayPage(id int64) {
	whale := w.whale.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(locales.HandPageMemory()).Children(func() {
		w.ways.Page(whale, id, func() float32 { return theme.BarHeight })
		w.lid(w.ways.Name(whale, id), locales.LeafCloseWay(), func() { w.ways.Tools(whale, id) })
	})
}

// learn 让鲸鱼记住到这一条为止是怎么做的，以后都照着来。这是替你说的一句话，在对话里看得见。
// 从哪句算起、记成新的还是改已有的，它自己看。name 是做的这件事叫什么，不知道就空着。
func (w *Window) learn(whale, entry int64, name string) {
	say := locales.WayKeepSay()
	if name != "" {
		say = locales.WayKeepSayOf(name)
	}
	what := struct{ whale, entry int64 }{whale, entry}
	last := w.sv.Conversations.Entries(whale, 0, 1)
	// 手快又按了一下：那句刚说出去，它还没接话，不再说一遍。
	again := len(last) == 1 && last[0].Kind == chat.User && last[0].Text == say && last[0].Delivery != chat.Unsent &&
		(w.learnt == what || w.learnt.whale == whale && last[0].ID == entry)
	if !again {
		if err := w.sv.Memories.Keep(whale, entry, say); err != nil {
			kit.Tell(locales.CommonFailed(), err)
			return
		}
		w.learnt = what
	}
	w.c.Toast(kit.Named(locales.WayNoting, w.Roster.Peek(whale).Name))
}
