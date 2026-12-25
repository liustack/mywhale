package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// inspector 是右侧栏，从上到下：它负责什么，在做什么，做出了什么，以后自己会做什么，最后三行是它记得的和会的。
// 空的组不出现。
// 它是谁已经写在左栏和胶囊里，这里不再写第三遍。
func (w *Window) inspector() {
	lid := func() float32 { return theme.BarHeight - w.sides[1].top() } // 盖在对话上时从工具栏底下起，头上不用再让
	ui.DynamicOn(w.whale.Get, func(id int64) {
		if id == 0 {
			return
		}
		ts := kit.Follow(w.sv.Tasks.Watch, func() []tasks.Task { return w.sv.Tasks.Tasks(id) })
		rs := kit.Follow(w.sv.Routines.Watch, func() []routines.Routine { return w.sv.Routines.Routines(id) })
		ms := kit.Follow(w.sv.Memories.Watch, func() []memories.Memory { return w.sv.Memories.Memories(id) })
		fs := kit.Follow(w.sv.Artifacts.Watch, func() []artifacts.File { return w.sv.Artifacts.Files(id) })
		able, tools := w.skillsOf(id), w.toolsOf(id)
		at := ui.NewScrollState()
		ui.ScrollView().TrackScroll(at).ScrollPadding(func() (float32, float32) { return lid(), 0 }).Label(locales.InspectorAbout()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Dynamic(func() s.Attr {
			return s.Padding(lid()+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)
		})).Children(func() {
			w.duty(id)
			tasks.Panel(ts, w.sv.Now, func(id int64) { w.show(w.whale.Peek(), w.thread().EntryOf(id)) })
			artifacts.Panel(fs, w.sv.Artifacts, w.Peek, w.sv.Now, chat.FileIcon, func() { w.into(filesLeaf, 0) })
			w.chores.Panel(rs, id, func(routine int64) { w.into(choreLeaf, routine) })
			w.knows(ms.Get, able, tools)
		})
		// 滚起来了才淡，停在顶上时第一组是完整的。
		ui.Show(w.sides[1].fits, func() {
			kit.Edge(func() float32 { return theme.BarHeight }, false).Style(ui.LiveOpacity(func() float32 { return min(max(at.Y()/theme.EdgeFade, 0), 1) }))
		})
	})
	ui.Show(w.sides[1].fits, func() {
		ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight))
	})
}

// duty 是它负责什么，一段话，点一下就能改。没写的留一行让你写，什么事都接的那头照实说。
func (w *Window) duty(id int64) {
	empty := func() bool { return w.Roster.Find(id).Job() == "" }
	words := func() string {
		if empty() {
			return locales.InspectorJobEmpty()
		}
		return w.Roster.Find(id).Job()
	}
	kit.Group(locales.InspectorDuty(), "", func() {
		kit.Line("", theme.Row, func() { w.editing.EditDuty(w.Roster.Peek(id)) }, func() {
			kit.Renamed(ui.Text(words).Style(theme.Body, theme.Passage, s.Grow(1), s.MinWidth(0), s.TextColor(func() s.Color {
				if empty() {
					return theme.Secondary
				}
				return theme.Label
			})))
			ui.Show(func() bool { return !empty() }, func() {
				ui.Text(locales.InspectorJobEdit()).Style(theme.Note, theme.Passage, theme.OneLine, s.TextColor(theme.Link), s.Shrink(0), s.Opacity(0),
					s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
			})
		}).Label(func() string {
			if empty() {
				return words()
			}
			return locales.InspectorJob(words())
		})
	})
}
