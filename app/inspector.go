package app

import (
	"strings"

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

// inspector 是右侧栏，从上到下：为什么有它，在做什么，以后自己会做什么，做出了什么，最后是它记得的和会的。
// 空的组不出现。工具栏那一排在右栏上面是空的，第一组的标题就坐在这一排的中线上，和胶囊、查找一条线。
// 它是谁已经写在左栏和胶囊里，这里不再写第三遍。
func (w *Window) inspector() {
	lid := func() float32 { return theme.BarHeight - w.sides[1].top() } // 盖在对话上时那一块从工具栏底下起，只让出自己的边
	// head 是第一组标题上面留多少：平常让标题落在工具栏的中线上，盖在对话上时离那一块的上边 MD。
	head := func() float32 {
		if lid() > 0 {
			return (theme.BarHeight - theme.SectionRow*theme.Ratio()) / 2
		}
		return theme.MD
	}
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
			return s.Padding(head(), theme.PanelInset, theme.LG, theme.PanelInset)
		})).Children(func() {
			w.goal(id)
			tasks.Panel(ts, w.sv.Now, func(id int64) { w.show(w.whale.Peek(), w.thread().EntryOf(id)) })
			w.chores.Panel(rs, id, func(routine int64) { w.into(choreLeaf, routine) })
			w.shelf(id).Panel(fs, func() { w.into(filesLeaf, 0) })
			w.knows(id, ms.Get, able, tools)
		})
		// 滚起来了才淡，停在顶上时第一组是完整的。
		ui.Show(w.sides[1].fits, func() {
			kit.Edge(func() float32 { return theme.BarHeight }, false).Style(ui.LiveOpacity(func() float32 { return min(max(at.Y()/theme.EdgeFade, 0), 1) }))
		})
	})
	ui.Show(w.sides[1].fits, func() {
		// 拖窗口的那一条只到第一组标题上面，不盖住标题右端的按钮和底下的行。
		ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(head))
	})
}

// shelf 是画一头鲸鱼的产物要用到的。
func (w *Window) shelf(whale int64) artifacts.List {
	return artifacts.List{Shelf: w.sv.Artifacts, Peek: w.Peek, Now: w.sv.Now, Icon: chat.FileIcon, Visit: func(entry int64) { w.show(whale, entry) }}
}

// goal 是它的目标，一段话，点一下就能改。没写的留一行让你写。什么都接的那头没有这一组。
// 有人说过怎么算数，底下收着「怎么算数」，点开是几行灰字。
func (w *Window) goal(id int64) {
	ui.Show(func() bool { return w.Roster.Find(id).Aims() }, func() {
		duty := func() string { return w.Roster.Find(id).Duty }
		counts := func() []string { return w.Roster.Find(id).Counts(w.sv.Now()) }
		kit.Block(locales.InspectorDuty(), "", func() {
			edit := func() { w.editing.EditDuty(w.Roster.Peek(id)) }
			ui.Show(func() bool { return duty() == "" }, func() {
				kit.AddLine(locales.InspectorJobEmpty(), theme.Row, theme.MD, edit)
			}, func() {
				kit.Line("", theme.Row, edit, func() {
					kit.Renamed(ui.Text(duty).Style(theme.Body, theme.Passage, s.Grow(1), s.MinWidth(0)))
				}).Label(func() string { return locales.InspectorJob(duty()) }).Tooltip(locales.InspectorJobEdit)
			})
			ui.DynamicOn(func() string { return strings.Join(counts(), "\n") }, func(joined string) {
				if joined != "" {
					lines := strings.Split(joined, "\n")
					kit.Unfold(w.counts, locales.GoalCounts(), func() {
						ui.Column().Style(s.Gap(theme.XS), s.PaddingLeft(theme.MD), s.Width(s.Fill)).Children(func() {
							for _, l := range lines {
								ui.Text(l).Style(theme.Note, theme.Passage, s.TextColor(theme.Secondary))
							}
						})
					})
				}
			})
		})
	})
}
