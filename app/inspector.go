package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/threads"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// inspector 是右侧栏，从上到下：职责、长活、例行任务、产物、消息串，最后是它知道的和能用的。空的组不出现。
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
		ds := kit.Follow(w.sv.Threads.Watch, func() []chat.Side { return w.sv.Threads.Threads(id) })
		able, tools := w.skillsOf(id), w.toolsOf(id)
		first := w.fresh(ds)
		at := ui.NewScrollState()
		ui.ScrollView().TrackScroll(at).ScrollPadding(func() (float32, float32) { return lid(), 0 }).Label(locales.InspectorAbout()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Dynamic(func() s.Attr {
			return s.Padding(lid()+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)
		})).Children(func() {
			w.duty(id)
			tasks.Panel(ts, w.sv.Now, func(id int64) { w.show(w.whale.Peek(), 0, w.thread().EntryOf(id)) })
			strings := func() {
				threads.Panel(ds, func(root int64) string { return w.said1(id, root) }, func(sd chat.Side) string { return kit.When(sd.At, w.sv.Now()) }, func(root int64) { w.into(asideLeaf, root) })
			}
			ui.Show(first, strings)
			w.chores.Panel(rs, id, func(routine int64) { w.into(choreLeaf, routine) })
			artifacts.Panel(fs, w.sv.Artifacts, w.Peek, w.sv.Now, chat.FileIcon, func() { w.into(filesLeaf, 0) })
			ui.Show(func() bool { return !first() }, strings)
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

// duty 是它替你管什么，一段字，点一下就能改。
func (w *Window) duty(id int64) {
	ui.DynamicOn(func() string { return w.Roster.Find(id).Duty }, func(duty string) {
		words, ink, label := duty, theme.Label, locales.InspectorJob(duty)
		if duty == "" {
			words, ink, label = locales.InspectorJobEmpty(), theme.Secondary, locales.InspectorJobEmpty()
		}
		b := kit.RingInside(ui.ButtonBase().Label(label).OnClick(func() { w.naming.EditDuty(w.Roster.Peek(id)) })).Group().
			Style(s.Width(s.Fill), s.Padding(theme.XS, theme.MD), s.Gap(theme.SM), s.Align(s.Start), s.Justify(s.Start), s.Radius(theme.RadiusRow), s.Pressed(s.Opacity(theme.Dimmed)))
		b.Children(func() {
			ui.Text(words).Style(theme.Body, theme.Passage, s.TextColor(ink), s.Grow(1), s.MinWidth(0))
			if duty != "" {
				ui.Text(locales.InspectorJobEdit()).Style(theme.Note, theme.Passage, theme.OneLine, s.TextColor(theme.Link), s.Shrink(0), s.Opacity(0),
					s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
			}
		})
	})
}

// fresh 说消息串该不该排到前面去：有没读的就该。右栏开着的时候不挪，不然你刚要点的东西就换了地方。
func (w *Window) fresh(ds *ui.Signal[[]chat.Side]) func() bool {
	unread := func() bool { return slices.ContainsFunc(ds.Get(), func(sd chat.Side) bool { return sd.Unread > 0 }) }
	first := ui.NewSignal(ui.Untrack(unread))
	ui.Watch(func() [2]bool { return [2]bool{unread(), w.sides[1].open.Get()} }, func(now, _ [2]bool) {
		if !now[1] {
			first.Set(now[0])
		}
	})
	return first.Get
}
