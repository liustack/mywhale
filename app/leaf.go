package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/drafting"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 右栏平常是这头鲸鱼的详情。点开一个后台任务里的对话、一件例行任务或者全部产物，
// 就在详情上面推进来一页，关掉它又是详情。原来右栏收着的，关掉以后还收着。
// 这一页和详情一样宽，右栏开着的时候推进来，对话不用再挪一次。

type leafKind uint8

const (
	noLeaf    leafKind = iota
	workLeaf           // 一个后台任务里的对话
	choreLeaf          // 一件例行任务
	filesLeaf          // 全部产物
	bookLeaf           // 它记住的
	skillLeaf          // 它的技能
	toolLeaf           // 它的连接器
)

// leaf 是推进来的一页是什么。
type leaf struct {
	kind leafKind
	id   int64
	back bool // 从右栏里点进来的，关掉它是退回去
}

func (l leaf) is(kind leafKind, id int64) bool { return l.kind == kind && l.id == id }

// sheaf 是右栏里推进来的那一页，和开它关它要记着的。
type sheaf struct {
	want  *ui.Signal[leaf] // 该开着哪一页，零值是没有
	drawn *ui.Signal[leaf] // 正画着哪一页，收走的路上还画着它
	in    *ui.Animated     // 推进来多少
	over  bool             // 窄窗口里，开它之前右栏本来就盖着，关掉以后留着详情
	el    ui.Element
	kept  map[int64]leaf // 每头鲸鱼那边开着的一页，切走再回来还在
	talk  *chat.Thread   // 画着的是一个后台任务里的对话，就是它
}

func newSheaf() sheaf {
	return sheaf{want: ui.NewSignal(leaf{}), drawn: ui.NewSignal(leaf{}), kept: map[int64]leaf{}}
}

// into 从右栏里推进来一页，它左上角是退回去的箭头。
func (w *Window) into(kind leafKind, id int64) { w.turn(leaf{kind, id, true}) }

// turn 推进来一页。
func (w *Window) turn(l leaf) {
	if !ui.Untrack(w.sides[1].fits) {
		if w.leaf.want.Peek() == (leaf{}) {
			w.leaf.over = w.over.Peek()
		}
		w.over.Set(true)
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
	if !ui.Untrack(w.sides[1].fits) {
		w.over.Set(w.leaf.over)
	}
	if inside {
		w.thread().Focus()
	}
	return true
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
	ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0), s.Width(right.width)).Hidden(covered).Children(w.inspector)
	paper := func() s.Color {
		if right.fits() {
			return theme.Canvas
		}
		return theme.Raised
	}
	el := ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(right.width), s.Background(paper), s.X(func() float32 {
		return right.whole((1 - w.leaf.in.Get()) * right.width())
	})).Hidden(none)
	el.Children(func() {
		ui.DynamicOn(w.leaf.drawn.Get, func(l leaf) {
			switch l.kind {
			case workLeaf:
				w.workPage(l.id, paper)
			case choreLeaf:
				w.chorePage(l.id, paper)
			case filesLeaf:
				w.filesPage(paper)
			case bookLeaf:
				w.bookPage(l.id, paper)
			case skillLeaf:
				w.skillPage(paper)
			case toolLeaf:
				w.toolPage(paper)
			}
		})
	})
	w.leaf.el = el
}

// lid 是推进来的一页的头：这样东西叫什么，怎么离开这一页，act 是右端能做的事，可以没有。
// 从右栏里点进来的，左上角一个箭头退回去。从对话里直接打开的，底下没有上一层，右端一个叉关掉它。
func (w *Window) lid(title func() string, shut string, paper func() s.Color, act func()) {
	kit.EdgeOn(func() float32 { return theme.BarHeight }, false, paper)
	esc, l, lead := " "+ui.ShortcutText(0, ui.KeyEscape), w.leaf.drawn.Peek(), theme.PanelInset+theme.MD
	back := l.back
	switch { // 名字和底下的字一条线：底下是组的从组里的字起，是对话的从话起
	case back:
		lead = theme.PanelInset - theme.SM
	case l.kind == workLeaf:
		lead = theme.PanelInset
	}
	end := theme.SM
	if back { // 右端是一颗带底的按钮，或者什么都没有，和底下的组齐
		end = theme.PanelInset
	}
	// 右栏贴着窗口时这一条就在工具栏上，窗口右上角钉着开关右栏的按钮，给它让开。
	room := func() s.Attr {
		if w.sides[1].fits() {
			return s.Padding(0, max(end, w.nook()+theme.XS), 0, lead)
		}
		return s.Padding(0, end, 0, lead)
	}
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight), s.Dynamic(room), s.Gap(theme.XS), s.Align(s.Center), kit.Recede()).Children(func() {
		if back {
			kit.IconButton("chevron.left", locales.CommonBack(), func() { w.shut() }).Tooltip(locales.CommonBack() + esc)
		}
		// 一行写不下就折成两行。字放大以后两行比这一条还高，只好截断。
		name := ui.Text(title).Style(theme.PageTitle, s.Grow(1), s.MinWidth(0), s.MaxLines(func() int {
			if 2*theme.PageLine*theme.Ratio() > theme.BarHeight {
				return 1
			}
			return 2
		})).Role(ui.RoleHeading)
		name.TooltipTruncated()
		if act != nil {
			act()
		}
		if !back {
			kit.IconButton("xmark", shut, func() { w.shut() }).Tooltip(shut + esc)
		}
	})
}

// workPage 是一个后台任务里的对话，只能看。
func (w *Window) workPage(task int64, paper func() s.Color) {
	k, _ := w.sv.Tasks.Task(task)
	t, stop := chat.NewThread(chat.Inside{Conversations: w.sv.Conversations, Task: task}, w.whale.Peek(), w.c.Post)
	w.leaf.talk = t
	ui.OnCleanup(func() {
		stop()
		if w.leaf.talk == t { // 换成另一件时，新的那段可能先画上了
			w.leaf.talk = nil
		}
	})
	v := w.stage.Beside(theme.PanelInset)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(locales.LeafTaskChat(k.Title)).Children(func() {
		ui.Show(t.Empty, func() { kit.Blank(kit.Task, locales.LeafTaskEmpty(), "", nil) }, func() { chat.Timeline(t, v, func() float32 { return 0 }) })
		w.lid(func() string { return k.Title }, locales.LeafCloseTask(), paper, nil)
	})
}

// chorePage 是一件例行任务的详情。
func (w *Window) chorePage(id int64, paper func() s.Color) {
	whale := w.whale.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		w.chores.Page(whale, id, func() float32 { return theme.BarHeight }, func(task int64) {
			k, _ := w.sv.Tasks.Task(task)
			w.show(whale, k.Card)
		}, func(entry int64) { w.show(whale, entry) })
		w.lid(w.chores.Name(whale, id), locales.LeafCloseRoutine(), paper, func() {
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
func (w *Window) filesPage(paper func() s.Color) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(locales.MenuAllFiles()).Children(func() {
		whale := w.whale.Peek()
		w.shelf(whale).Page(whale, func() float32 { return theme.BarHeight })
		w.lid(locales.LeafFiles, locales.LeafCloseFiles(), paper, nil)
	})
}

// learn 从一条往回找你说过的话，问清楚再让鲸鱼写成技能。
func (w *Window) learn(t *chat.Thread, entry int64) { w.learnAs(t, entry, "") }

// learnAs 同 learn，hint 是先替你填上的要点。
func (w *Window) learnAs(t *chat.Thread, entry int64, hint string) {
	var turns []drafting.Turn
	for _, e := range t.Turns(entry, 8) {
		turns = append(turns, drafting.Turn{Entry: e.ID, Text: e.Text})
	}
	w.drafts.Learn(t.Whale, entry, turns, hint)
}
