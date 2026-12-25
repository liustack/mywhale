package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// Window 是主窗口：左边鲸鱼列表，中间对话，右边这头鲸鱼的长活、记忆、例行任务和产物。
type Window struct {
	Roster *whales.Roster
	// PickFiles 打开系统的选文件窗口，不是在真窗口里就是 nil。
	PickFiles func() []string
	// Peek 是产物的快速查看，真窗口里要接上它的 Show。
	Peek *artifacts.Peek
	// Settings 打开设置。
	Settings func()
	// Text 是对话正文的字号，是 theme.TextSizes 里的一档。设置窗口改的也是它。
	Text *ui.Signal[float32]

	sv Services
	// at 是左栏选中的，0 是「等你处理」。whale 是最近看的那头鲸鱼。
	at    *ui.Signal[int64]
	whale *ui.Signal[int64]
	items *ui.Signal[[]pending.Item]
	made  *ui.Signal[[]artifacts.File] // 最近看的那头鲸鱼的产物
	sick  *ui.Signal[health.Problem]

	left, right *ui.Signal[bool] // 你想不想看到两边的栏
	sides       [2]*panel        // 左栏、右栏
	drags       [2]*ui.Signal[float32]
	over        *ui.Signal[bool] // 窗口窄的时候，右栏临时盖在对话上
	held        *ui.Signal[bool] // 开关栏的按钮正被按着
	overLeft    *ui.Signal[bool]

	stage   *chat.Stage
	threads map[int64]*chat.Thread
	foot    *ui.Signal[float32]
	find    finder
	jump    *jump
	naming  *whales.Naming
	leaving *ui.Signal[whales.Whale]
	asking  *ui.Signal[bool]
	updates *updates.Desk

	c     *ui.Context
	saved Saved
	menu  []menuLine
}

// NewWindow 用一组服务做一个主窗口，saved 是上次关掉时的样子。
func NewWindow(sv Services, saved Saved) *Window {
	w := &Window{
		sv:     sv,
		Peek:   &artifacts.Peek{},
		Roster: &whales.Roster{Pod: sv.Whales, Now: sv.Now, All: ui.NewSignalFunc(sv.Whales.Whales(), nil)},
		items:  ui.NewSignalFunc(sv.Pending.Items(), nil),
		sick:   ui.NewSignal(sv.Health.Problem()),
		left:   ui.NewSignal(!saved.HideSidebar), right: ui.NewSignal(!saved.HideInspector),
		over: ui.NewSignal(false), held: ui.NewSignal(false), overLeft: ui.NewSignal(false),
		threads: map[int64]*chat.Thread{}, foot: ui.NewSignal[float32](theme.Composer + theme.LG),
		naming: whales.NewNaming(), leaving: ui.NewSignal(whales.Whale{}), asking: ui.NewSignal(false),
		drags:   [2]*ui.Signal[float32]{ui.NewSignal(saved.Sidebar), ui.NewSignal(saved.Inspector)},
		updates: updates.New(sv.Updates, sv.News, sv.Now), saved: saved,
	}
	at := saved.Whale
	if all := w.Roster.All.Peek(); w.Roster.Peek(at).ID == 0 && len(all) > 0 {
		at = all[0].ID
	} else if len(all) == 0 {
		at = 0
		w.naming.New() // 一头都没有，先起个名字
	}
	size := saved.TextSize
	if !slices.Contains(theme.TextSizes, size) {
		size = theme.SizeBody // 没选过，或者以后换了档
	}
	w.Text = ui.NewSignal(size)
	w.at, w.whale = ui.NewSignal(at), ui.NewSignal(at)
	w.made = ui.NewSignalFunc(sv.Artifacts.Files(at), nil)
	w.find = newFinder()
	w.jump = newJump()
	w.stage = &chat.Stage{Desk: sv.Desk, Board: sv.Tasks, Shelf: sv.Artifacts, Now: sv.Now,
		Peek: w.Peek, Whale: w.Roster.Peek, Visit: w.Go, Foot: w.foot, Found: w.find.marks}
	return w
}

// Go 切到一头鲸鱼的对话，0 是「等你处理」。
func (w *Window) Go(id int64) {
	w.at.Set(id)
	w.overLeft.Set(false)
}

// show 切过去并停在某一条。
func (w *Window) show(whale, entry int64) {
	w.Go(whale)
	w.over.Set(false)
	if entry != 0 {
		w.c.Post(func() { w.threadOf(whale).Reveal(entry) })
	}
}

func (w *Window) thread() *chat.Thread { return w.threadOf(w.whale.Peek()) }

func (w *Window) threadOf(id int64) *chat.Thread {
	if t := w.threads[id]; t != nil {
		return t
	}
	t, _ := chat.NewThread(w.sv.Conversations, id, w.c.Post) // 对话和窗口一样长命，不用停
	w.threads[id] = t
	t.Restore(w.saved.Places[id])
	return t
}

// View 画主窗口。
func (w *Window) View() {
	c := ui.Current()
	w.c = c
	theme.ApplyAt(c, w.Text.Get)
	w.follow()
	w.updates.Follow()

	left, right := w.panels()
	c.Root().Style(s.Background(s.Transparent)) // 左栏透出窗口的材质，别处各自铺底
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Background(theme.Canvas),
			s.Left(func() s.Length { return s.Px(left.room()) }), s.Right(func() s.Length { return s.Px(right.room()) })).
			Children(w.center)
		w.bar(left, right)
		right.draw(func() {
			if !w.held.Peek() { // 按在开关上的交给开关，不然收起来又被它点开
				w.over.Set(false)
			}
		}, w.inspector)
		left.draw(func() {
			if !w.held.Peek() {
				w.overLeft.Set(false)
			}
		}, w.sidebar)
		w.folder(left)
	})
	right.rehearse(w.whale.Get)
	left.rehearse(w.whale.Get)
	ui.Shortcut(0, ui.KeyEscape, func() {
		w.over.Set(false)
		w.overLeft.Set(false)
	})
	kit.Toasts(s.Dynamic(func() s.Attr {
		return s.Of(s.Left(left.room()), s.Right(right.room()), s.Bottom(w.foot.Get()+theme.MD))
	}))
	w.overlays()
	w.shortcuts()
	w.keepMenu()
}

// panels 做两边的栏。窗口放不下时先收右栏，再收左栏，再点开就临时盖在对话上。
func (w *Window) panels() (left, right *panel) {
	size, scale := w.c.Size(), w.c.Scale()
	make := func(i int, z span) *panel {
		return &panel{left: i == 0, size: z, drag: w.drags[i], width: w.width(w.drags[i], z), dry: ui.NewSignal(false),
			step: func() float32 { return theme.SlideStep / max(scale.Get(), 1) }}
	}
	left = make(0, span{theme.SidebarWidth, theme.SidebarLeast, theme.SidebarMost})
	right = make(1, span{theme.InspectorWidth, theme.InspectorLeast, theme.InspectorMost})
	left.fits = ui.NewMemo(func() bool { return size.Get().Width >= left.width()+theme.TalkLeast }).Get
	right.fits = ui.NewMemo(func() bool { return size.Get().Width >= left.width()+right.width()+theme.TalkLeast }).Get
	left.most = func() float32 {
		return size.Get().Width - theme.TalkLeast - right.room()
	}
	right.most = func() float32 {
		if !right.fits() {
			return size.Get().Width - theme.TalkLeast/2
		}
		return size.Get().Width - theme.TalkLeast - left.width()
	}
	left.open = ui.NewMemo(func() bool { return left.fits() && w.left.Get() || !left.fits() && w.overLeft.Get() })
	right.open = ui.NewMemo(func() bool { return w.hasMore() && (right.fits() && w.right.Get() || !right.fits() && w.over.Get()) })
	for _, p := range []*panel{left, right} {
		p.at = ui.AnimateTo(func() float32 {
			if p.open.Get() {
				return 1
			}
			return 0
		}, theme.Slide)
	}
	w.sides = [2]*panel{left, right}
	return left, right
}

// hasMore 报告眼前这条对话有没有右栏可看：说过话，也没被整页的毛病挡住。
func (w *Window) hasMore() bool {
	return w.at.Get() != 0 && !w.threadOf(w.at.Get()).Empty() && !w.sick.Get().Blocking()
}

// follow 把服务里会变的数据接进来。
func (w *Window) follow() {
	c := w.c
	ui.OnCleanup(w.sv.Whales.Watch(func() { c.Post(func() { w.Roster.All.Set(w.sv.Whales.Whales()); w.look() }) }))
	ui.OnCleanup(w.sv.Pending.Watch(func() { c.Post(func() { w.items.Set(w.sv.Pending.Items()) }) }))
	ui.OnCleanup(w.sv.Health.Watch(func() { c.Post(func() { w.sick.Set(w.sv.Health.Problem()) }) }))
	files := func() { w.made.Set(w.sv.Artifacts.Files(w.whale.Peek())) }
	ui.OnCleanup(w.sv.Artifacts.Watch(func() { c.Post(files) }))
	ui.OnCleanup(w.sv.Faults(func(err error) { c.Post(func() { kit.Tell("出错了", err) }) }))
	ui.Watch(w.at.Get, func(id, _ int64) {
		if id != 0 {
			w.whale.Set(id)
			files()
		}
		w.find.open.Set(false)
		w.look()
	})
	ui.Watch(c.WindowActive().Get, func(on, _ bool) {
		if on {
			w.look()
		}
	})
}

// look 说你正看着这头鲸鱼，它的未读清零。窗口在后面时不算看过。
func (w *Window) look() {
	if id := w.at.Peek(); id != 0 && w.c.WindowActive().Peek() && news(w.Roster.Peek(id)) {
		w.sv.Whales.Seen(id)
	}
}

// news 报告它有没有等着你看的东西。
func news(k whales.Whale) bool { return k.Unread > 0 || k.State == whales.Done }

// recede 让窗口退到后面时，控件跟着淡下去，正文不淡。
func (w *Window) recede() s.Attr {
	active := w.c.WindowActive()
	return s.Of(ui.Animate(&ui.Transition{Animation: theme.Fade, Opacity: true}), s.Opacity(func() float32 {
		if active.Get() {
			return 1
		}
		return theme.Dimmed
	}))
}

// sidebar 是左栏：红绿灯那一行、等你处理、鲸鱼。窗口在后面时整栏淡下去。
func (w *Window) sidebar() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.SM, theme.SM, theme.SM), w.recede()).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(theme.BarHeight), s.Align(s.Center), s.Justify(s.End), s.Shrink(0)).Children(func() {
			kit.ToolButton("plus", "新鲸鱼 "+ui.ShortcutText(ui.Cmd, ui.KeyN), w.naming.New)
		})
		w.tray()
		whales.List(w.Roster, w.at, whales.Actions{Rename: w.naming.Rename, Delete: w.askDelete})
		w.updates.Row()
	})
}

// tray 是「等你处理」的入口，数是全部鲸鱼加起来的。
func (w *Window) tray() {
	chosen := func() bool { return w.at.Get() == 0 }
	n := func() int { return len(w.items.Get()) }
	b := ui.ButtonBase().Label(func() string { return "等你处理，" + kit.Count1(n()) + " 件" }).AccessSelected(chosen).OnClick(func() { w.Go(0) }).
		Style(s.Width(s.Fill), s.Height(theme.Pt(theme.TrayRow)), s.Padding(0, theme.RowInset), s.Gap(theme.RowInset), s.Radius(theme.RadiusRow), s.Margin(0, 0, theme.SM, 0), s.Shrink(0),
			s.Hover(s.Background(theme.Hover)), s.Dynamic(func() s.Attr {
				if chosen() {
					return s.Background(theme.Chosen)
				}
				return s.Attr{}
			}))
	b.Children(func() {
		ui.Box().Style(s.Width(theme.FaceRow), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.DynamicOn(func() [2]bool { return [2]bool{n() > 0, chosen()} }, func(on [2]bool) {
				icon, ink := kit.Inbox, theme.Secondary
				if on[0] {
					ink = theme.Buoy
				}
				if on[1] {
					icon += ".fill"
				}
				kit.Icon(icon, theme.IconBar, ink)
			})
		})
		ui.Text("等你处理").Style(theme.Item, s.Grow(1))
		ui.Show(func() bool { return n() > 0 }, func() { kit.Count(func() string { return kit.Count1(n()) }, true) })
	})
}

// center 是对话或「等你处理」。顶上淡出去一截，工具栏盖在那里。
func (w *Window) center() {
	box := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative))
	box.OnFileDrop(func(files []string) {
		if w.at.Peek() != 0 {
			w.attach(files)
		}
	})
	dropping := ui.NewSignal(false)
	box.OnFileDragOver(dropping.Set)
	box.Children(func() {
		body := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
		body.Children(func() {
			ui.DynamicOn(func() page { return page{w.at.Get(), w.sick.Get().Blocking()} }, func(p page) {
				switch {
				case p.blocked:
					health.Gate(w.sick.Peek(), w.sv.Health)
				case p.at == 0:
					(&pending.Page{Items: w.items, Desk: w.sv.Desk, Board: w.sv.Tasks, Roster: w.Roster, Visit: w.show}).View()
				default:
					w.talk(w.threadOf(p.at))
				}
			})
		})
		kit.Edge(func() float32 { return theme.BarHeight - theme.SM }, false)
		ui.Show(dropping, func() {
			ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0),
				s.Background(theme.AccentWash), s.Align(s.Center), s.Justify(s.Center), kit.Arrive).Children(func() {
				kit.Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.Pt(theme.Composer)), s.Padding(0, theme.XL, 0, theme.LG), s.Gap(theme.SM), s.Align(s.Center), s.Background(theme.Raised)).Children(func() {
					kit.Icon("paperclip", theme.IconBar, theme.Accent)
					ui.Text(func() string { return "放开就给" + w.Roster.Find(w.whale.Get()).Name }).Style(theme.Item)
				})
			})
		})
	})
}

type page struct {
	at      int64
	blocked bool
}

// talk 是一头鲸鱼的对话和输入区。
func (w *Window) talk(t *chat.Thread) {
	name := func() string { return w.Roster.Find(t.Whale).Name }
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Show(t.Empty, func() { w.hello(t.Whale) }, func() { chat.Timeline(t, w.stage) })
		})
		kit.Edge(w.foot.Get, true)
		foot := ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Padding(0, theme.XL, theme.LG, theme.XL))
		foot.Children(func() {
			// 放在发送按钮正上方。正文从左边起，右边最空，不压字。
			ui.Row().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Height(0), s.Align(s.End), s.Justify(s.End), s.Padding(0, theme.XS+1, theme.MD, 0)).Children(func() { chat.Latest(t) })
			in := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column+2*theme.ComposerOut)), s.Gap(theme.SM))
			in.Children(func() {
				ui.DynamicOn(w.sick.Get, func(p health.Problem) {
					if p != health.None {
						health.Banner(p, w.sv.Health)
					}
				})
				ui.DynamicOn(name, func(n string) { chat.Composer(t, n, w.attachPicked, w.takeKey) })
			})
			size := in.Size()
			ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
				if h > 0 {
					w.foot.Set(h + theme.LG)
				}
			})
		})
	})
}

// hello 是还没说过话的鲸鱼：它是谁，做什么的。输入框就在底下。
func (w *Window) hello(id int64) {
	k := w.Roster.Peek(id)
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.PaddingBottom(theme.Composer)).Children(func() {
		whales.Face(k.Look, k.Name, func() whales.State { return w.Roster.Find(id).State }, theme.FaceHero)
		ui.Text(k.Name).Style(theme.Hero, s.Margin(theme.LG, 0, theme.XS, 0)).Role(ui.RoleHeading)
		duty := k.Duty
		if duty == "" {
			duty = "告诉它以后替你管什么"
		}
		ui.Text(duty).Style(theme.Body, s.TextColor(theme.Secondary))
	})
}

func (w *Window) attachPicked() {
	if w.PickFiles == nil {
		return
	}
	go func() {
		files := w.PickFiles()
		w.c.Post(func() { w.attach(files) })
	}()
}

func (w *Window) attach(files []string) {
	if len(files) == 0 {
		return
	}
	if n := w.thread().Attach(files...); n > 0 {
		w.c.AddToast(ui.Toast{Title: "有 " + kit.Count1(n) + " 个加不进来", Description: "文件夹和读不了的文件不行", Type: "error", Timeout: 5 * time.Second})
	}
}

// bar 是对话顶上的工具栏，和窗口标题栏是同一条：中间是你在跟谁说话的胶囊，右边是查找。
//
// 点胶囊开关右栏，胶囊自己不能动，不然鼠标底下的东西就跑了。所以有右栏可看的时候，
// 不管它这会儿开没开，都按它开着留地方，胶囊居中在剩下的那一段里。只有查找跟着栏边走。
func (w *Window) bar(left, right *panel) {
	bar := w.c.TitleBar()
	kept := func() float32 {
		if w.hasMore() && right.fits() {
			return right.width()
		}
		return 0
	}
	// 两边分到一样宽，胶囊就落在正中。哪边放不下了，才把胶囊往另一边挤。
	side := func(at s.Alignment, inset func() s.Attr, fill func()) {
		// 让位的留白放在里面一层：留白不参与平分，不然两边留得不一样多，胶囊就偏了。
		ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Justify(at), s.Dynamic(inset)).Children(fill)
		})
	}
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Height(theme.BarHeight), s.Align(s.Center), s.Dynamic(func() s.Attr {
		return s.Of(s.Left(left.room()), s.PaddingRight(kept()))
	})).Children(func() {
		side(s.Start, func() s.Attr {
			// 左栏一收，红绿灯和它旁边的按钮就落在这一排上，给它们让开。
			return s.PaddingLeft(max(theme.SM+bar.Get().Left+theme.Tool+theme.SM-left.room(), theme.MD))
		}, func() {})
		ui.Show(func() bool { return !w.sick.Get().Blocking() }, w.capsule)
		side(s.End, func() s.Attr { return s.Padding(0, theme.MD, 0, theme.SM) }, func() {
			ui.Row().Style(s.X(func() float32 { return kept() - right.room() })).Children(func() {
				ui.Show(func() bool { return w.at.Get() != 0 && !w.sick.Get().Blocking() }, func() {
					ui.Show(w.find.open, w.findBar, func() {
						ui.Row().Style(w.recede()).Children(func() {
							kit.ToolButton("magnifyingglass", "在对话里找 "+ui.ShortcutText(ui.Cmd, ui.KeyF), w.startFind)
						})
					})
				})
			})
		})
	})
}

// folder 是开关左栏的按钮，钉在红绿灯旁边。栏滑进滑出它都不动，连点两下点的是同一处。
func (w *Window) folder(left *panel) {
	bar := w.c.TitleBar()
	verb := func() string {
		if left.open.Get() {
			return "收起左栏"
		}
		return "展开左栏"
	}
	ui.Row().Style(s.Position(s.Absolute), s.ZIndex(2), s.Top(0), s.Height(theme.BarHeight), s.Align(s.Center), w.recede(), s.Dynamic(func() s.Attr {
		return s.Left(theme.SM + bar.Get().Left)
	})).Children(func() {
		kit.ToolButton("sidebar.left", "", w.toggleLeft).Label(verb).Tooltip(func() string { return verb() + " " + ui.ShortcutText(ui.Cmd|ui.Alt, ui.KeyS) }).Expanded(left.open).OnPress(w.held.Set)
	})
}

// capsule 是工具栏正中的胶囊：头像、名字、它此刻在做什么。右栏只从这里开关，开着时胶囊底色深一点。
// 「等你处理」和还没说过话的鲸鱼没有右栏，胶囊就只是标题，按不动。
func (w *Window) capsule() {
	shape := func(el ui.Element) ui.Element {
		return kit.Glass(el, theme.RadiusRound).Style(s.Height(theme.Capsule), s.Padding(0, theme.LG, 0, theme.XS+1), s.Align(s.Center), s.Shrink(1), s.MinWidth(0))
	}
	inside := func(fill func()) {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MinWidth(0), w.recede()).Children(fill)
	}
	open := w.sides[1].open
	k := func() whales.Whale { return w.Roster.Find(w.whale.Get()) }
	who := func() {
		inside(func() {
			ui.DynamicOn(func() whales.Whale { return whales.Whale{ID: k().ID, Name: k().Name, Look: k().Look} }, func(who whales.Whale) {
				whales.Face(who.Look, who.Name, func() whales.State { return k().State }, theme.FaceBar)
				ui.Text(who.Name).Style(theme.Strong, theme.OneLine, s.Shrink(0))
				ui.Show(func() bool { return k().State != whales.Idle }, func() {
					ui.Text(func() string { return doing(k()) }).Style(theme.Small, theme.OneLine, s.MinWidth(0), s.Dynamic(func() s.Attr {
						if k().State == whales.Waiting {
							return s.TextColor(theme.Buoy)
						}
						return s.TextColor(theme.Secondary)
					}))
				})
			})
		})
	}
	verb := func() string {
		if open.Get() {
			return "收起详情"
		}
		return "显示详情"
	}
	ui.DynamicOn(func() [2]bool { return [2]bool{w.at.Get() == 0, w.hasMore()} }, func(on [2]bool) {
		inbox, more := on[0], on[1]
		switch {
		case inbox:
			shape(ui.Row()).Children(func() {
				inside(func() {
					ui.Box().Style(s.Size(theme.FaceBar), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Icon(kit.Inbox+".fill", theme.IconBar, theme.Text) })
					ui.Text("等你处理").Style(theme.Strong, theme.OneLine).Role(ui.RoleHeading)
				})
			})
		case !more:
			shape(ui.Row()).Role(ui.RoleHeading).Label(func() string { return k().Name + "，" + doing(k()) }).Children(who)
		default:
			b := shape(ui.ButtonBase().Label(func() string { return k().Name + "，" + doing(k()) + "，" + verb() }).
				Tooltip(func() string { return verb() + " " + ui.ShortcutText(ui.Cmd|ui.Alt, ui.KeyI) }).Expanded(open).
				OnClick(w.toggleRight)).Style(kit.Tactile)
			b.Children(func() {
				kit.Sheen(b, w.held, open.Get)
				who()
			})
		}
	})
}

func doing(k whales.Whale) string {
	if k.State.Busy() {
		return k.Line()
	}
	return whales.StateName(k.State)
}

func (w *Window) toggleLeft() {
	if !ui.Untrack(w.sides[0].fits) {
		w.overLeft.Set(!w.overLeft.Peek())
		return
	}
	w.left.Set(!w.left.Peek())
}

func (w *Window) toggleRight() {
	if !ui.Untrack(w.sides[1].fits) {
		w.over.Set(!w.over.Peek())
		return
	}
	w.right.Set(!w.right.Peek())
}

func (w *Window) askDelete(k whales.Whale) {
	w.leaving.Set(k)
	w.asking.Set(true)
}

// overlays 是浮在窗口上的：起名字、删鲸鱼、搜索和跳转。
func (w *Window) overlays() {
	whales.NameDialog(w.naming, w.Roster, func(id int64) {
		w.Roster.All.Set(w.sv.Whales.Whales())
		w.Go(id)
	})
	kit.Dialog(w.asking, theme.SheetSmall, w.farewell)
	w.jumpDialog()
	w.updates.Dialogs()
}

// farewell 是删鲸鱼前问的那一句。默认是留着，回车不会误删。
func (w *Window) farewell(panel ui.Element) {
	k := w.leaving.Peek()
	drop := func() {
		w.asking.Set(false)
		if err := w.sv.Whales.Delete(k.ID); err != nil {
			w.c.AddToast(ui.Toast{Title: "没删掉", Description: err.Error(), Type: "error"})
			return
		}
		w.Roster.All.Set(w.sv.Whales.Whales())
		if w.at.Peek() == k.ID || w.whale.Peek() == k.ID {
			w.whale.Set(w.Roster.All.Peek()[0].ID)
			w.Go(w.whale.Peek())
		}
	}
	panel.Role(ui.RoleAlertDialog).Label("删掉"+k.Name+"？").Style(s.Align(s.Center), s.Gap(theme.LG))
	whales.Face(k.Look, k.Name, func() whales.State { return whales.Idle }, theme.FacePanel)
	ui.Column().Style(s.Gap(theme.XS+1), s.Align(s.Center)).Children(func() {
		ui.Text("删掉" + k.Name + "？").Style(theme.Title).Role(ui.RoleHeading)
		ui.Text("它的对话、记忆和例行任务一起删掉，收不回来。它做出来的文件都留着。").Style(theme.Small, s.TextAlign(s.Center), s.LineHeight(theme.BodyLeading))
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
		kit.Button("删掉", kit.Danger, drop).Style(s.Grow(1), s.Basis(0))
		kit.Button("留着", kit.Prominent, func() { w.asking.Set(false) }).Style(s.Grow(1), s.Basis(0)).AutoFocus()
	})
}
