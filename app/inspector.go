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
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// inspector 是右侧栏：这头鲸鱼手上的长活、到点要做的事、记住的事、做出来的文件。
func (w *Window) inspector() {
	lid := func() float32 { return min(w.sides[1].top(), theme.BarHeight-theme.LG) } // 盖在对话上时头上没有工具栏，少留一截
	ui.DynamicOn(w.whale.Get, func(id int64) {
		if id == 0 {
			return
		}
		k := func() whales.Whale { return w.Roster.Find(id) }
		ts := kit.Follow(w.sv.Tasks.Watch, func() []tasks.Task { return w.sv.Tasks.Tasks(id) })
		rs := kit.Follow(w.sv.Routines.Watch, func() []routines.Routine { return w.sv.Routines.Routines(id) })
		ms := kit.Follow(w.sv.Memories.Watch, func() []memories.Memory { return w.sv.Memories.Memories(id) })
		fs := kit.Follow(w.sv.Artifacts.Watch, func() []artifacts.File { return w.sv.Artifacts.Files(id) })
		at := ui.NewScrollState()
		ui.ScrollView().TrackScroll(at).Label("关于这头鲸鱼").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.XL), s.Dynamic(func() s.Attr {
			return s.Padding(theme.BarHeight-theme.SM-lid(), theme.SM, theme.LG, theme.SM)
		})).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.Hair)).Children(func() {
				ui.DynamicOn(func() string { return k().Name }, func(name string) {
					whales.Face(ui.Untrack(k).Look, name, func() whales.State { return k().State }, theme.FacePanel)
				})
				ui.Text(func() string { return k().Name }).Style(theme.Title, s.Margin(theme.SM, 0, 0, 0)).Role(ui.RoleHeading)
				ui.Text(func() string { return k().Duty }).Style(theme.Small)
			})
			tasks.Panel(ts, func(id int64) { w.show(w.whale.Peek(), w.thread().EntryOf(id)) })
			routines.Panel(rs, w.sv.Routines, w.sv.Now)
			memories.Panel(ms, w.sv.Memories, w.sv.Now, func(entry int64) { w.show(w.whale.Peek(), entry) })
			artifacts.Panel(fs, w.sv.Artifacts, w.Peek, w.sv.Now, chat.FileIcon)
			ui.Show(func() bool { return len(ts.Get())+len(rs.Get())+len(ms.Get())+len(fs.Get()) == 0 }, func() {
				ui.Text("长活、记忆和产物会出现在这里").Style(theme.Caption, s.TextAlign(s.Center), s.Width(s.Fill))
			})
		})
		// 滚起来了才淡，停在顶上时头像是完整的。
		kit.Edge(func() float32 { return theme.BarHeight - theme.SM - lid() }, false).Style(ui.LiveOpacity(func() float32 { return min(max(at.Y()/theme.EdgeFade, 0), 1) }))
	})
	ui.Show(w.sides[1].fits, func() {
		ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight))
	})
}
