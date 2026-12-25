package app

import (
	"cmp"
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
	"github.com/liustack/mywhale/locales"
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
	if w.leaf.want.Peek() == (leaf{}) && ui.Untrack(w.sides[1].away) {
		w.leaf.aside.Set(!w.right.Peek() && ui.Untrack(w.spare) >= theme.InspectorLeast)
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

// typing 是光标在主对话或者开着的那一串的输入框里。这时候按数字打出来的是字，选不了选项。
func (w *Window) typing() bool {
	if w.at.Get() == 0 {
		return false
	}
	l := w.leaf.want.Get()
	return w.threadOf(w.whale.Get()).Typing() || l.kind == asideLeaf && w.asideOf(w.whale.Get(), l.id).Typing()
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

// spare 是右栏收着、对话居中的时候，它两边各空着多少。正文自己的留白不算空。
func (w *Window) spare() float32 {
	return max((w.c.Size().Get().Width-w.sides[0].room()-theme.Column*w.Text.Get()/theme.SizeBody-2*theme.LG)/2, 0)
}

// yield 是右栏开到 wide 那么宽时，对话的中线要往左挪多少。旁边空得下就不挪，不够多少才挪多少，
// 挪到顶了还不够，对话才变窄。
func (w *Window) yield(wide float32) float32 {
	return min(max(wide-w.spare(), 0), wide/2)
}

// pageWidth 是推进来的一页多宽。平常和详情一样宽，对话旁边空得下就占空着的，不挤对话。
func (w *Window) pageWidth() float32 {
	base, room := w.sides[1].base(), float32(math.Floor(float64(w.spare())))
	switch {
	case !w.sides[1].fits():
	case room >= base:
		return max(base, min(room, theme.PageWidth))
	case w.leaf.aside.Get() && room >= theme.InspectorLeast:
		return room
	}
	return base
}

// lean 是右栏占掉的地方里，有多少不该让对话跟着挪：正文左边垫上同样宽，它就停在该在的中线上。
func (w *Window) lean() float32 { return w.sides[1].room() - w.pull(w.sides[1].at.Get()) }

// pull 是右栏开到 at 那么多时，对话右边实际让出多宽，中线往左挪它的一半。
func (w *Window) pull(at float32) float32 {
	right := w.sides[1]
	if !right.fits() {
		return 0
	}
	room, wide := right.roomAt(at), right.width()
	if w.leaf.aside.Get() { // 就为了不动对话才开在空处的
		return right.whole(2 * w.yield(room))
	}
	return right.whole(2 * w.yield(wide) * room / wide)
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
	case l.kind == asideLeaf, l.kind == workLeaf:
		lead = theme.PanelInset
	}
	end := theme.SM
	if back { // 右端是一颗带底的按钮，或者什么都没有，和底下的组齐
		end = theme.PanelInset
	}
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight), s.Padding(0, end, 0, lead), s.Gap(theme.XS), s.Align(s.Center), kit.Recede()).Children(func() {
		if back {
			kit.IconButton("chevron.left", locales.CommonBack(), func() { w.shut() }).Tooltip(locales.CommonBack() + esc)
		}
		ui.Text(title).Tooltip(title).Style(theme.PageTitle, theme.OneLine, s.Grow(1), s.MinWidth(0)).Role(ui.RoleHeading)
		if act != nil {
			act()
		}
		if !back {
			kit.IconButton("xmark", shut, func() { w.shut() }).Tooltip(shut + esc)
		}
	})
}

// asidePage 是一条消息下面的串：那条消息在最上面，回复接着往下，底下是输入区。
func (w *Window) asidePage(root int64, paper func() s.Color) {
	whale := w.whale.Peek()
	t := w.asideOf(whale, root)
	v := w.stage.Beside(theme.Composer+theme.LG, theme.PanelInset, paper)
	v.Desk, v.Learn = deskThen{w.drafts, t.Focus}, w.learn
	w.seeing(whale, root)
	page := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(locales.LeafThread())
	w.catches(page, func() *chat.Thread { return t }, func() string { return locales.WindowDropThread() }, func() {
		w.talkIn(t, v, func() float32 { return 0 }, nil)
		w.lid(func() string { return cmp.Or(w.said1(whale, root), locales.LeafThread()) }, locales.LeafCloseThread(), paper, nil)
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
			w.show(whale, 0, k.Card)
		}, func(entry int64) { w.show(whale, w.where(whale, entry), entry) })
		w.lid(w.chores.Name(whale, id), locales.LeafCloseRoutine(), paper, func() {
			kit.SmallButton(locales.CommonEdit, func() { w.chores.EditOf(whale, id) })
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
		artifacts.Page(w.whale.Peek(), w.sv.Artifacts, w.Peek, w.sv.Now, chat.FileIcon, func() float32 { return theme.BarHeight })
		w.lid(locales.LeafFiles, locales.LeafCloseFiles(), paper, nil)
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
func (w *Window) learn(t *chat.Thread, entry int64) { w.learnAs(t, entry, "") }

// learnAs 同 learn，hint 是先替你填上的要点。
func (w *Window) learnAs(t *chat.Thread, entry int64, hint string) {
	var turns []drafting.Turn
	for _, e := range t.Turns(entry, 8) {
		turns = append(turns, drafting.Turn{Entry: e.ID, Text: e.Text})
	}
	w.drafts.Learn(t.Whale, entry, turns, hint)
}
