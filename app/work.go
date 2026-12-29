package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 一个任务自己的那一页，和画廊一样推进来，从左栏右边起盖住中栏、右栏和工具栏，左栏照旧在。
// 头上是名字、在哪个文件夹做、花了多久，开了副本的才写分支。头底下是从哪来的，做了好一会儿的再有最近几步。
// 中间是它的经过，底下是输入框，完了、停不掉的时候输入框上面多一张卡片。
// 在这里说的话直接交给这个任务，不进目标的对话。左上角返回，Esc、⌘W 也退出这一页。

// work 是推进来的那个任务，和它那一页上的经过。
type work struct {
	id   *ui.Signal[int64] // 开着哪个任务，0 是没开
	talk *chat.Thread      // 画着的那段经过
}

// openWork 推进来一个任务自己的那一页。
func (w *Window) openWork(id int64) {
	w.Pages.Leave()
	w.work.id.Set(id)
}

// shutWork 退出任务那一页，返回本来开没开着。焦点回到目标对话的输入框。
func (w *Window) shutWork() bool {
	if w.work.id.Peek() == 0 {
		return false
	}
	w.work.id.Set(0)
	w.thread().Focus()
	return true
}

// workOpen 报告任务那一页开着没有，读它的跟着变。
func (w *Window) workOpen() bool { return w.work.id.Get() != 0 }

// workView 画开着的那个任务的一页，没开就什么都不画。
func (w *Window) workView() {
	ui.DynamicOn(w.work.id.Get, func(id int64) {
		if id != 0 {
			w.workPage(id)
		}
	})
}

// workPage 是一个任务自己的那一页。
func (w *Window) workPage(id int64) {
	k := kit.Follow(w.sv.Tasks.Watch, func() tasks.Task { k, _ := w.sv.Tasks.Task(id); return k })
	whale := k.Peek().Whale
	t, stop := chat.NewThread(chat.Inside{Conversations: w.sv.Conversations, Task: id, Board: w.sv.Tasks}, whale, w.c.Post)
	w.work.talk = t
	ui.OnCleanup(func() {
		stop()
		if w.work.talk == t { // 换成另一件时，新的那段可能先画上了
			w.work.talk = nil
		}
	})
	foot := ui.NewSignal[float32](theme.Composer + theme.LG)
	above := ui.NewSignal[float32](0) // 头底下那几行占了多高
	v := *w.stage                     // 同样的数据，底下的输入区是这一页自己的，里面没有别的任务可点
	v.Look, v.Foot, v.Found = nil, foot, nil
	v.CanPoint = func() bool { return k.Get().Phase != tasks.Stopped } // 停下的没有输入框
	h := tasks.Hands{Board: w.sv.Tasks, Now: w.sv.Now, Say: func(words string) bool { return t.Tell(words) }, Give: t.Fill, Repeat: v.Repeat, Peek: w.Peek, Aside: w.Peek.Aside,
		Files: func() []files.File { return ui.Untrack(k.Get).Files() },
		Keep:  func(k tasks.Task) { w.learn(k.Whale, k.Card, k.Title) }}
	fill := s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0))
	root := ui.Box().Style(fill, s.Background(theme.Canvas), s.Overflow(s.Clip)).Role(ui.RoleGroup).Label(func() string { return locales.LeafTaskChat(k.Get().Title) })
	root.Children(func() {
		ui.Column().Style(fill).Children(func() {
			ui.Show(t.Empty, func() { kit.Blank(kit.Task, locales.LeafTaskEmpty(), "", nil) }, func() { chat.Timeline(t, &v, above.Get) })
			if k := k.Peek(); k.Asks() { // 有事等你定，一开就停在那张卡片上
				t.Land()
			}
		})
		kit.Edge(func() float32 { return theme.BarHeight + above.Get() }, false)
		kit.Edge(foot.Get, true)
		bottom := ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Padding(0, theme.LG, theme.LG, theme.LG))
		bottom.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Height(0), s.Align(s.End), s.Justify(s.End), s.Padding(0, 0, theme.SM, 0)).Children(func() { chat.Latest(t) })
			in := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Gap(theme.SM))
			in.Children(func() {
				tasks.Card(k.Get, h)
				ui.Show(func() bool { return k.Get().Phase != tasks.Stopped }, func() { // 停下的不再收话
					chat.Composer(t, w.Peek, locales.TaskHint, chat.Adds{Files: func() { w.attachPicked(t) }}, func(ui.TextKey) bool { return false })
				})
			})
			size := in.Size()
			ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
				if h > 0 {
					foot.Set(h + theme.LG)
				}
			})
		})
		ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(theme.BarHeight), s.Align(s.Center), s.Padding(0, theme.LG)).Children(func() {
			lines := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)))
			lines.Children(func() {
				tasks.Top(k.Get, w.sv.Now, func(f tasks.From) { w.show(f.Whale, f.Entry) }, func(entry int64) { t.Reveal(entry) })
			})
			size := lines.Size()
			ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { above.Set(h) })
		})
		kit.PageHead(kit.PageTop{Lead: w.pageLead, Back: func() { w.shutWork() }, Name: func() string { return k.Get().Title },
			About: func() string { return about(k.Get(), w.sv.Now()) }})
	})
}

// about 是任务那一页头上名字下面那一行：在哪个文件夹做，开了副本的才说在副本里、哪个分支，
// 最后是花了多久。
func about(k tasks.Task, now time.Time) string {
	var out []string
	if w := tasks.Where(k); w != "" {
		out = append(out, w)
	}
	if k.Copy != "" {
		out = append(out, locales.TaskInCopy(k.Branch))
	}
	return strings.Join(append(out, tasks.Meta(k, now)), " · ")
}
