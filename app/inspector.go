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
	"github.com/liustack/mywhale/app/threads"
	"github.com/liustack/mywhale/theme"
)

// inspector 是右侧栏，从上到下：职责、长活、消息串、例行任务、产物、记忆、技能、外部工具。空的组不出现。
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
		at := ui.NewScrollState()
		ui.ScrollView().TrackScroll(at).ScrollPadding(func() (float32, float32) { return lid(), 0 }).Label("关于这头鲸鱼").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Dynamic(func() s.Attr {
			return s.Padding(lid()+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)
		})).Children(func() {
			duty := func() []string {
				if d := w.Roster.Find(id).Duty; d != "" {
					return []string{d}
				}
				return nil
			}
			kit.Section("职责", duty, func(string) int64 { return 0 }, func(int) string { return "" }, func(d string) {
				kit.Still(theme.Row, func() { ui.Text(d).Style(theme.Body, s.MaxLines(2), s.Grow(1), s.MinWidth(0)) })
			})
			tasks.Panel(ts, func(id int64) { w.show(w.whale.Peek(), 0, w.thread().EntryOf(id)) })
			threads.Panel(ds, func(root int64) string { return w.said1(id, root) }, func(sd chat.Side) string { return kit.When(sd.At, w.sv.Now()) }, func(root int64) { w.turn(leaf{asideLeaf, root}) })
			w.chores.Panel(rs, id, func(routine int64) { w.turn(leaf{choreLeaf, routine}) })
			artifacts.Panel(fs, w.sv.Artifacts, w.Peek, w.sv.Now, chat.FileIcon, func() { w.turn(leaf{kind: filesLeaf}) })
			memories.Panel(ms, w.sv.Memories, w.sv.Now, func(entry int64) { w.show(id, w.where(id, entry), entry) })
			w.gear("技能", "个", able)
			w.gear("外部工具", "个", tools)
		})
		empty := func() bool {
			return w.Roster.Find(id).Duty == "" && len(ts.Get())+len(ds.Get())+len(rs.Get())+len(fs.Get())+len(ms.Get())+len(able())+len(tools()) == 0
		}
		ui.Show(empty, func() {
			ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Padding(theme.PanelInset), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("它记住的事、做出来的文件都收在这里").Style(theme.Body, s.TextColor(theme.Secondary), s.TextAlign(s.Center))
			})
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
