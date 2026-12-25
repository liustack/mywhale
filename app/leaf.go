package app

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/drafting"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/threads"
	"github.com/liustack/mywhale/theme"
)

// 右栏平常是这头鲸鱼的详情。点开一串消息、一件长活里的对话、一件例行任务或者全部产物，
// 就在详情上面推进来一页，关掉它又是详情。原来右栏收着的，关掉以后还收着。

type leafKind uint8

const (
	noLeaf    leafKind = iota
	asideLeaf          // 一条消息下面的串，id 是那条消息
	workLeaf           // 一件长活里的对话
	choreLeaf          // 一件例行任务
	filesLeaf          // 全部产物
)

// leaf 是推进来的一页是什么。
type leaf struct {
	kind leafKind
	id   int64
}

// sheaf 是右栏里推进来的那一页，和开它关它要记着的。
type sheaf struct {
	want  *ui.Signal[leaf] // 该开着哪一页，零值是没有
	drawn *ui.Signal[leaf] // 正画着哪一页，收走的路上还画着它
	in    *ui.Animated     // 推进来多少
	// aside 是开它的时候右栏收着、两边又空得下：它就在空着的地方打开，对话一动不动。
	aside *ui.Signal[bool]
	over  bool // 窄窗口里，开它之前右栏本来就盖着，关掉以后留着详情
	el    ui.Element
	kept  map[int64]leaf // 每头鲸鱼那边开着的一页，切走再回来还在
	talks map[int64]*chat.Thread
}

func newSheaf() sheaf {
	return sheaf{want: ui.NewSignal(leaf{}), drawn: ui.NewSignal(leaf{}), aside: ui.NewSignal(false), kept: map[int64]leaf{}, talks: map[int64]*chat.Thread{}}
}

// turn 推进来一页。
func (w *Window) turn(l leaf) {
	if !ui.Untrack(w.sides[1].fits) {
		if w.leaf.want.Peek() == (leaf{}) {
			w.leaf.over = w.over.Peek()
		}
		w.over.Set(true)
	}
	if w.leaf.want.Peek() == (leaf{}) && ui.Untrack(w.sides[1].away) {
		w.leaf.aside.Set(!w.right.Peek() && ui.Untrack(w.beside) >= theme.InspectorLeast)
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

// talking 是你正在哪条对话里：焦点在串里就是那一串，不然是主对话。停下、批准、改上一句都落在它上面。
func (w *Window) talking() *chat.Thread {
	if l := w.leaf.want.Get(); l.kind == asideLeaf && w.within() {
		return w.asideOf(w.whale.Get(), l.id)
	}
	return w.threadOf(w.whale.Get())
}

// asideOf 是一条消息下面的串。写了一半的话在这次开着应用的时候都还在。
func (w *Window) asideOf(whale, root int64) *chat.Thread {
	if t := w.leaf.talks[root]; t != nil {
		return t
	}
	t, _ := chat.NewThread(threads.Talk{Conversations: w.sv.Conversations, Sides: w.sv.Threads, Root: root}, whale, w.c.Post)
	t.Root = root
	w.leaf.talks[root] = t
	return t
}

// beside 是对话的正文居中以后，两边各空着多少，不算正文自己的留白。
func (w *Window) beside() float32 {
	free := w.c.Size().Get().Width
	if l := w.sides[0]; l.open.Get() && l.fits() {
		free -= l.width()
	}
	if w.right.Get() || !w.leaf.aside.Get() && w.leaf.drawn.Get() != (leaf{}) {
		free -= w.sides[1].base()
	}
	return (free - theme.Column*w.c.Theme().FontSize/theme.SizeBody - 2*theme.LG) / 2
}

// pageWidth 是推进来的一页多宽。平常和详情一样宽，对话两边有空就占一点空的，不挤对话。
func (w *Window) pageWidth() float32 {
	base, room := w.sides[1].base(), w.beside()
	if !w.sides[1].fits() {
		return base
	}
	if w.leaf.aside.Get() && room >= theme.InspectorLeast {
		return float32(math.Floor(float64(min(room, theme.PageWidth))))
	}
	return float32(math.Floor(float64(max(base, min(base+max(room, 0), theme.PageWidth)))))
}

// lean 是右栏占掉的地方里，有多少不该让对话跟着挪：正文左边垫上同样宽，它就停在原来的中线上。
func (w *Window) lean() float32 {
	right := w.sides[1]
	if !right.fits() || w.leaf.drawn.Get() == (leaf{}) {
		return 0
	}
	if w.leaf.aside.Get() {
		return min(right.room(), max(w.beside(), 0))
	}
	return max(right.room()-right.base(), 0)
}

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
			w.leaf.aside.Set(false)
		case now.open: // 底下是详情，这一页自己滑出去
			w.leaf.in.Set(0)
			if now.still {
				w.leaf.drawn.Set(none)
				w.leaf.aside.Set(false)
			}
		}
	})
}

// column 是右栏里的东西：底下一层详情，上面推进来的一页。
func (w *Window) column() {
	right := w.sides[1]
	none := func() bool { return w.leaf.drawn.Get() == (leaf{}) }
	covered := func() bool { return !none() && w.leaf.in.Get() > 0.998 }
	ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0), s.Width(right.base)).Hidden(covered).Children(w.inspector)
	paper := func() s.Color {
		if right.fits() {
			return theme.Canvas
		}
		return theme.Raised
	}
	el := ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(w.pageWidth), s.Background(paper), s.X(func() float32 {
		return right.whole((1 - w.leaf.in.Get()) * right.width())
	})).Hidden(none)
	el.Children(func() {
		ui.DynamicOn(w.leaf.drawn.Get, func(l leaf) {
			switch l.kind {
			case asideLeaf:
				w.asidePage(l.id, paper)
			case workLeaf:
				w.workPage(l.id, paper)
			case choreLeaf:
				w.chorePage(l.id, paper)
			case filesLeaf:
				w.filesPage(paper)
			}
		})
	})
	w.leaf.el = el
}

// lid 是推进来的一页的头：左边是什么，右端关掉它。和工具栏一样高，一条中线。
func (w *Window) lid(title func() string, shut string, paper func() s.Color) {
	kit.EdgeOn(func() float32 { return theme.BarHeight }, false, paper)
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight), s.Padding(0, theme.SM, 0, theme.PanelInset), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		ui.Text(title).Tooltip(title).Style(theme.Headline, theme.OneLine, s.Grow(1), s.MinWidth(0), kit.Recede()).Role(ui.RoleHeading)
		b := kit.IconButton("xmark", shut, func() { w.shut() }).Style(kit.Recede())
		b.Tooltip(shut + " " + ui.ShortcutText(0, ui.KeyEscape))
	})
}

// asidePage 是一条消息下面的串：那条消息在最上面，回复接着往下，底下是输入区。
func (w *Window) asidePage(root int64, paper func() s.Color) {
	whale := w.whale.Peek()
	t := w.asideOf(whale, root)
	v := w.stage.Beside(theme.Composer+theme.LG, theme.PanelInset, paper)
	v.Desk, v.Learn = deskThen{w.drafts, t.Focus}, w.learn
	w.seeing(whale, root)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label("消息串").Children(func() {
		w.talkIn(t, v, func() float32 { return 0 }, nil)
		w.lid(func() string { return "消息串" }, "关掉这一串", paper)
	})
}

// seeing 是正看着一串：窗口在前面时，里面的未读随到随清。
func (w *Window) seeing(whale, root int64) {
	active := w.c.WindowActive()
	all := kit.Follow(w.sv.Threads.Watch, func() []chat.Side { return w.sv.Threads.Threads(whale) })
	ui.Effect(func() {
		if !active.Get() {
			return
		}
		for _, sd := range all.Get() {
			if sd.Root == root && sd.Unread > 0 {
				w.c.Post(func() { w.sv.Threads.Seen(whale, root) })
			}
		}
	})
}

// workPage 是一件长活里的对话，只能看。
func (w *Window) workPage(task int64, paper func() s.Color) {
	k, _ := w.sv.Tasks.Task(task)
	t, stop := chat.NewThread(chat.Inside{Conversations: w.sv.Conversations, Task: task}, w.whale.Peek(), w.c.Post)
	ui.OnCleanup(stop)
	v := w.stage.Beside(0, theme.PanelInset, paper)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label("长活里的对话：" + k.Title).Children(func() {
		ui.Show(t.Empty, func() { kit.Blank(kit.Task, "它还没动手", "", nil) }, func() { chat.Timeline(t, v, func() float32 { return 0 }) })
		w.lid(func() string { return k.Title }, "关掉这段对话", paper)
	})
}

// chorePage 是一件例行任务的详情。
func (w *Window) chorePage(id int64, paper func() s.Color) {
	whale := w.whale.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		w.chores.Page(whale, id, func() float32 { return theme.BarHeight }, func(task int64) {
			k, _ := w.sv.Tasks.Task(task)
			w.show(whale, 0, k.Card)
		}, func(entry int64) { w.show(whale, w.where(whale, entry), entry) })
		w.lid(func() string { return "例行任务" }, "关掉这件例行任务", paper)
	})
	there := func() bool {
		return slices.ContainsFunc(w.sv.Routines.Routines(whale), func(r routines.Routine) bool { return r.ID == id })
	}
	ui.OnCleanup(w.sv.Routines.Watch(func() { // 删掉了就关上
		w.c.Post(func() {
			if w.leaf.want.Peek() == (leaf{choreLeaf, id}) && !there() {
				w.shut()
			}
		})
	}))
}

// filesPage 是全部产物。
func (w *Window) filesPage(paper func() s.Color) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label("全部产物").Children(func() {
		artifacts.Page(w.whale.Peek(), w.sv.Artifacts, w.Peek, w.sv.Now, chat.FileIcon, func() float32 { return theme.BarHeight })
		w.lid(func() string { return "产物" }, "关掉产物", paper)
	})
}

// where 是一条在哪条消息下面的串里，在主对话里就是 0。
func (w *Window) where(whale, entry int64) int64 {
	if _, ok := w.sv.Threads.Root(whale, entry); ok {
		return 0
	}
	for _, sd := range w.sv.Threads.Threads(whale) {
		if w.asideOf(whale, sd.Root).Has(entry) {
			return sd.Root
		}
	}
	return 0
}

// learn 从一条往回找你说过的话，问清楚再让鲸鱼写成技能。
func (w *Window) learn(t *chat.Thread, entry int64) {
	var turns []drafting.Turn
	for _, e := range t.Turns(entry, 8) {
		turns = append(turns, drafting.Turn{Entry: e.ID, Text: e.Text})
	}
	w.drafts.Learn(t.Whale, entry, turns)
}
