package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/browse"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// inspector 是右侧栏，从上到下：为什么有它，在做什么，以后自己会做什么，做出了什么，最后是它记得的和会的。
// 空的组不出现。工具栏那一排在右栏上面只有窗口右上角那颗开关，第一组从工具栏底下起，
// 它是谁已经写在左栏和胶囊里，这里不再写第三遍。
func (w *Window) inspector() {
	hidden := ui.Current().WindowHidden()
	head := func() float32 { return theme.BarHeight + theme.MD } // 第一组标题上面留多少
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
		w.about = at
		ui.ScrollView().TrackScroll(at).ScrollPadding(func() (float32, float32) { return theme.BarHeight, 0 }).Label(locales.InspectorAbout()).ScrollbarInsets(s.Pad(theme.BarHeight, 0, 0, 0)).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Dynamic(func() s.Attr {
			return s.Padding(head(), theme.PanelInset, theme.LG, theme.PanelInset)
		})).Children(func() {
			w.goal(id)
			computer.Panel(w.sv.Screen, id)
			browse.Panel(w.sv.Browsers, id, func() bool { return w.sides[1].open.Get() && !w.pushed() && !hidden.Get() })
			tasks.Panel(ts, w.sv.Now, w.openWork)
			w.chores.Panel(rs, id, func(routine int64) { w.into(choreLeaf, routine) })
			w.shelf(id).Panel(fs, func() { w.into(filesLeaf, 0) })
			w.knows(id, ms.Get, able, tools)
		})
		// 滚起来了才淡，停在顶上时第一组是完整的。
		kit.Edge(func() float32 { return theme.BarHeight }, false).Style(ui.LiveOpacity(func() float32 { return min(max(at.Y()/theme.EdgeFade, 0), 1) }))
	})
	// 拖窗口的那一条只到第一组标题上面，不盖住标题右端的按钮和底下的行。角上的开关排得比它高。
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(head))
}

// shelf 是画一头鲸鱼的产物要用到的。
func (w *Window) shelf(whale int64) artifacts.List {
	return artifacts.List{Shelf: w.sv.Artifacts, Peek: w.Peek, Now: w.sv.Now, Icon: kit.FileIcon, Visit: func(entry int64) { w.show(whale, entry) }}
}

// goal 是它的目标，一段话，点一下就能改。没写的留一行让你写。
// 有人说过怎么才算，底下收着「怎么才算」，点开是几行灰字。
func (w *Window) goal(id int64) {
	duty := func() string { return w.Roster.Find(id).Duty }
	counts := func() []string { return w.Roster.Find(id).Counts(w.sv.Now()) }
	kit.Block(locales.InspectorDuty(), "", func() {
		edit := func() { w.editing.EditDuty(w.Roster.Peek(id)) }
		ui.Show(func() bool { return duty() == "" }, func() {
			kit.AddLine(locales.InspectorJobEmpty(), edit)
		}, func() {
			kit.Line("", theme.Row, edit, func() {
				kit.Renamed(ui.Text(duty).Style(theme.Body, theme.Passage, s.Grow(1), s.MinWidth(0)))
			}).Label(func() string { return locales.InspectorJob(duty()) }).Tooltip(locales.CommonEdit)
		})
		ui.DynamicOn(func() string { return strings.Join(counts(), "\n") }, func(joined string) {
			if joined != "" {
				lines := strings.Split(joined, "\n")
				kit.Tuck(w.counts, locales.GoalCounts(), func() {
					for _, l := range lines {
						ui.Text(l).Style(theme.Note, theme.Passage, s.TextColor(theme.Secondary))
					}
				})
			}
		})
	})
}
