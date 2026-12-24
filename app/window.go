package app

import (
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/pending"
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
	over        *ui.Signal[bool] // 窗口窄的时候，右栏临时盖在对话上
	overLeft    *ui.Signal[bool]

	stage   *chat.Stage
	threads map[int64]*chat.Thread
	foot    *ui.Signal[float32]
	find    finder
	jump    *jump
	naming  *whales.Naming
	leaving *ui.Signal[whales.Whale]
	asking  *ui.Signal[bool]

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
		over: ui.NewSignal(false), overLeft: ui.NewSignal(false),
		threads: map[int64]*chat.Thread{}, foot: ui.NewSignal[float32](theme.Composer + theme.LG),
		naming: whales.NewNaming(), leaving: ui.NewSignal(whales.Whale{}), asking: ui.NewSignal(false),
		saved: saved,
	}
	at := saved.Whale
	if w.Roster.Peek(at).ID == 0 {
		at = w.Roster.All.Peek()[0].ID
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
	if d := w.saved.Drafts[id]; d != "" {
		t.Text.Set(d)
	}
	t.Restore(w.saved.Places[id])
	return t
}

// View 画主窗口。
func (w *Window) View() {
	c := ui.Current()
	w.c = c
	theme.ApplyAt(c, w.Text.Get)
	w.follow()

	wide := func(least float32) func() bool { return func() bool { return c.Size().Get().Width >= least } }
	leftFits, rightFits := ui.NewMemo(wide(theme.FoldSidebar)), ui.NewMemo(wide(theme.FoldInspector))
	left := w.panel(func() bool { return leftFits.Get() && w.left.Get() || !leftFits.Get() && w.overLeft.Get() }, leftFits.Get, theme.SidebarWidth)
	right := w.panel(func() bool {
		return w.at.Get() != 0 && !w.threadOf(w.at.Get()).Empty() && !w.sick.Get().Blocking() && (rightFits.Get() && w.right.Get() || !rightFits.Get() && w.over.Get())
	}, rightFits.Get, theme.InspectorWidth)

	c.Root().Style(s.Background(s.Transparent)) // 底色由 ground 铺
	root := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip))
	w.ground(root, left)
	root.Children(func() {
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0),
			s.Left(func() s.Length { return s.Px(left.room()) }), s.Right(func() s.Length { return s.Px(right.room()) })).
			Children(func() { w.center(left, right) })
		right.draw(false, func() { w.over.Set(false) }, w.inspector)
		left.draw(true, func() { w.overLeft.Set(false) }, func() { w.sidebar(left) })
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

// follow 把服务里会变的数据接进来。
func (w *Window) follow() {
	c := w.c
	ui.OnCleanup(w.sv.Whales.Watch(func() { c.Post(func() { w.Roster.All.Set(w.sv.Whales.Whales()); w.look() }) }))
	ui.OnCleanup(w.sv.Pending.Watch(func() { c.Post(func() { w.items.Set(w.sv.Pending.Items()) }) }))
	ui.OnCleanup(w.sv.Health.Watch(func() { c.Post(func() { w.sick.Set(w.sv.Health.Problem()) }) }))
	files := func() { w.made.Set(w.sv.Artifacts.Files(w.whale.Peek())) }
	ui.OnCleanup(w.sv.Artifacts.Watch(func() { c.Post(files) }))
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
	if id := w.at.Peek(); id != 0 && w.c.WindowActive().Peek() && w.Roster.Peek(id).Unread > 0 {
		w.sv.Whales.Seen(id)
	}
}

// panel 是一边的栏，浮在窗口里的一块。开合是一根弹簧，中途反悔就从当下的位置折回去。
type panel struct {
	open  *ui.Memo[bool]
	fits  func() bool // 够宽就把对话挤开，不够就盖在对话上
	at    *ui.Animated
	width float32
	step  func() float32   // 滑动时一步是多少
	dry   *ui.Signal[bool] // 收着的时候正在暗处先画一遍
}

func (w *Window) panel(open, fits func() bool, width float32) *panel {
	scale := w.c.Scale()
	p := &panel{open: ui.NewMemo(open), fits: fits, width: width, dry: ui.NewSignal(false), step: func() float32 { return theme.SlideStep / max(scale.Get(), 1) }}
	p.at = ui.AnimateTo(func() float32 {
		if p.open.Get() {
			return 1
		}
		return 0
	}, theme.Slide)
	return p
}

// shift 是栏滑出去多远，room 是对话给它让出多少。都落在整像素上：停在半个像素上，
// 整屏的字要按新的位置重画一遍字形，第一次滑动就会掉帧。
func (p *panel) shift() float32 {
	if p.rehearsing() {
		return theme.PanelInset
	}
	return theme.PanelInset - p.whole((1-p.at.Get())*(p.width+2*theme.PanelInset))
}
func (p *panel) room() float32 {
	if !p.fits() {
		return 0
	}
	return p.whole(max(p.at.Get(), 0) * (p.width + theme.PanelInset))
}

func (p *panel) whole(v float32) float32 {
	step := p.step()
	return float32(math.Round(float64(v/step))) * step
}

// away 报告栏是不是整个收着。
func (p *panel) away() bool { return !p.open.Get() && p.at.Get() < 0.002 }

func (p *panel) rehearsing() bool { return p.dry.Get() && p.away() }

// rehearse 趁闲着把收着的栏在暗处画一帧，看不见，但字形和图标都备好了，
// 第一次拉出来就不卡。of 变了，栏里的东西就换了，再备一次。
func (p *panel) rehearse(of func() int64) {
	c := ui.Current()
	ui.Effect(func() {
		of()
		ui.OnCleanup(c.After(theme.Idle, func() {
			if !ui.Untrack(p.away) {
				return
			}
			p.dry.Set(true)
			c.After(theme.Beat, func() { p.dry.Set(false) })
		}))
	})
}

// draw 画这一栏。盖在对话上的时候，点别处就 dismiss。
func (p *panel) draw(left bool, dismiss, fn func()) {
	c := ui.Current()
	el := ui.Column().Style(s.Position(s.Absolute), s.Top(theme.PanelInset), s.Bottom(theme.PanelInset), s.Width(p.width), s.Radius(theme.RadiusPanel), s.Overflow(s.Clip))
	at := func() s.Length { return s.Offset(p.shift()) }
	if left {
		el.Style(s.Left(at))
	} else {
		el.Style(s.Right(at))
	}
	el.Hidden(func() bool { return p.away() && !p.dry.Get() })
	el.Style(ui.LiveOpacity(func() float32 {
		if p.rehearsing() {
			return theme.Faint
		}
		return 1
	}))
	if left && c.NativeGlassSupported() {
		el.NativeGlass(ui.NativeGlassSpec{})
		inner := fn
		fn = func() { // 框架的 Tint 不分深浅色，挂着玻璃的元素又不画底色，所以隔一层自己铺
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(theme.GlassTint), s.Radius(theme.RadiusPanel)).Children(inner)
		}
	} else {
		el.Style(s.Background(theme.Panel), s.BorderWidth(0.5), s.BorderColor(theme.GlassLine), s.Dynamic(func() s.Attr {
			if p.fits() {
				return s.Attr{}
			}
			return s.Shadow(theme.Lift)
		}))
	}
	el.Children(fn)
	el.OnPressOutside(func() {
		if !ui.Untrack(p.fits) && p.open.Peek() {
			dismiss()
		}
	})
}

// ground 铺对话的底色，在左栏的位置留一个洞，玻璃从洞里看得到窗口后面。
// 洞是拼出来的：四条边是方块，四个角各一小片。整窗画成一条带洞的路径，滑动时每帧都要重算一整屏。
func (w *Window) ground(root ui.Element, left *panel) {
	hollow := w.c.NativeGlassSupported()
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		if !hollow || left.at.Peek() < 0.002 {
			p.Fill(r, theme.Canvas, 0)
			return
		}
		x, y := r.X+ui.Untrack(left.shift), r.Y+theme.PanelInset
		right, bottom := x+left.width, r.Y+r.H-theme.PanelInset
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: y - r.Y}, theme.Canvas, 0)
		p.Fill(ui.Rect{X: r.X, Y: bottom, W: r.W, H: r.Y + r.H - bottom}, theme.Canvas, 0)
		p.Fill(ui.Rect{X: r.X, Y: y, W: x - r.X, H: bottom - y}, theme.Canvas, 0)
		p.Fill(ui.Rect{X: right, Y: y, W: r.X + r.W - right, H: bottom - y}, theme.Canvas, 0)
		for _, c := range []ui.Matrix{{A: 1, D: 1, X: x, Y: y}, {A: -1, D: 1, X: right, Y: y}, {A: 1, D: -1, X: x, Y: bottom}, {A: -1, D: -1, X: right, Y: bottom}} {
			p.Transform(c, func() { p.FillPath(nook, theme.Canvas) })
		}
	})
	ui.Effect(func() { left.at.Get(); root.Repaint() })
}

// nook 是栏的左上角圆弧外面剩下的那一小片。0.4477 是四分之一圆的贝塞尔近似，控制点离角这么远。
var nook = (&ui.Path{}).LineTo(theme.RadiusPanel, 0).
	CubeTo(theme.RadiusPanel*0.4477, 0, 0, theme.RadiusPanel*0.4477, 0, theme.RadiusPanel).Close()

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
func (w *Window) sidebar(p *panel) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.SM, theme.SM, theme.SM), w.recede()).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(theme.PanelHead), s.Margin(0, 0, theme.XS, 0), s.Align(s.Center), s.Justify(s.End), s.Shrink(0)).Children(func() {
			kit.IconButton("plus", "新鲸鱼 "+ui.ShortcutText(ui.Cmd, ui.KeyN), w.naming.New)
			kit.IconButton("sidebar.left", "收起左栏", w.toggleLeft)
		})
		w.tray()
		whales.List(w.Roster, w.at, whales.Actions{Rename: w.naming.Rename, Delete: w.askDelete})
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
		ui.Text("等你处理").Style(theme.Strong, s.Grow(1))
		ui.Show(func() bool { return n() > 0 }, func() { kit.Count(func() string { return kit.Count1(n()) }, true) })
	})
}

// center 是对话或「等你处理」，顶上浮着一排控件。
func (w *Window) center(left, right *panel) {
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
		kit.Edge(s.Px(theme.BarHeight+theme.RowInset), false)
		w.bar(left, right)
		ui.Show(dropping, func() {
			ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(theme.PanelInset), s.Bottom(theme.PanelInset), s.Left(theme.PanelInset), s.Right(theme.PanelInset),
				s.Radius(theme.RadiusPanel), s.Background(theme.AccentWash), s.BorderWidth(2), s.BorderColor(theme.Accent), s.Align(s.Center), s.Justify(s.Center), kit.Arrive).Children(func() {
				kit.Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.Pt(theme.Composer)), s.Padding(0, theme.XL, 0, theme.LG), s.Gap(theme.SM), s.Align(s.Center), s.Background(theme.Raised)).Children(func() {
					kit.Icon("paperclip", theme.IconBar, theme.Accent)
					ui.Text(func() string { return "放开就给" + w.Roster.Find(w.whale.Get()).Name }).Style(theme.Strong)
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
		kit.Edge(func() s.Length { return s.Px(w.foot.Get() + theme.XL) }, true)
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

// bar 是对话顶上那一排：中间是你在跟谁说话，右边是查找和右栏。左栏收起时，左边多出展开的按钮。
func (w *Window) bar(left, right *panel) {
	bar := w.c.TitleBar()
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight), s.Align(s.Center), s.Dynamic(func() s.Attr {
		// 左栏一收，红绿灯就落在这一排上，按钮给它让开。
		inset := theme.MD + left.whole((1-max(left.at.Get(), 0))*max(bar.Get().Left, 0))
		if !left.fits() {
			inset = theme.MD + bar.Get().Left
		}
		return s.Padding(0, theme.MD, 0, inset)
	})).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Show(func() bool { return !left.open.Get() }, func() {
				g := ui.Row().Style(kit.Arrive, s.Padding(theme.Hair+1))
				kit.Glass(g, theme.RadiusRound).Children(func() {
					kit.IconButton("sidebar.left", "展开左栏", w.toggleLeft)
				})
			})
		})
		ui.Show(func() bool { return !w.sick.Get().Blocking() }, func() { w.capsule() })
		ui.Row().Style(s.Grow(1), s.Basis(0), s.Justify(s.End)).Children(func() {
			ui.Show(func() bool { return w.at.Get() != 0 && !w.sick.Get().Blocking() }, func() {
				g := ui.Row().Style(s.Padding(theme.Hair + 1))
				kit.Glass(g, theme.RadiusRound).Children(func() {
					ui.Row().Style(s.Gap(theme.Hair), w.recede()).Children(func() {
						kit.IconButton("magnifyingglass", "在对话里找 "+ui.ShortcutText(ui.Cmd, ui.KeyF), w.startFind)
						ui.Show(func() bool { return !w.threadOf(w.whale.Get()).Empty() }, func() { kit.IconButton("sidebar.right", "右栏", w.toggleRight) })
					})
				})
			})
		})
	})
	w.findBar()
}

// capsule 是顶上正中的胶囊：头像、名字、它此刻在做什么。点它开关右栏。
func (w *Window) capsule() {
	k := func() whales.Whale { return w.Roster.Find(w.whale.Get()) }
	inbox := func() bool { return w.at.Get() == 0 }
	b := ui.ButtonBase().Label(func() string {
		if inbox() {
			return "等你处理"
		}
		return whales.Describe(k())
	}).OnClick(func() {
		if w.at.Peek() != 0 {
			w.toggleRight()
		}
	})
	kit.Glass(b, theme.RadiusRound).Style(s.Height(theme.Capsule), s.Padding(0, theme.LG, 0, theme.XS+1), s.Gap(theme.SM), s.Align(s.Center), s.Shrink(1), s.MinWidth(0), kit.Tactile)
	b.Children(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MinWidth(0), w.recede()).Children(func() {
			ui.DynamicOn(func() whales.Whale {
				if inbox() {
					return whales.Whale{}
				}
				return whales.Whale{ID: k().ID, Name: k().Name, Look: k().Look}
			}, func(who whales.Whale) {
				if who.ID == 0 {
					ui.Box().Style(s.Size(theme.FaceBar), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Icon(kit.Inbox+".fill", theme.IconBar, theme.Text) })
					ui.Text("等你处理").Style(theme.Strong, theme.OneLine)
					return
				}
				whales.Face(who.Look, who.Name, func() whales.State { return k().State }, theme.FaceBar)
				ui.Text(who.Name).Style(theme.Strong, theme.OneLine, s.Shrink(0))
				ui.Show(func() bool { return k().State != whales.Idle }, func() {
					ui.Text(func() string {
						if k().State.Busy() {
							return k().Line()
						}
						return whales.StateName(k().State)
					}).Style(theme.Small, theme.OneLine, s.MinWidth(0), s.Dynamic(func() s.Attr {
						if k().State == whales.Waiting {
							return s.TextColor(theme.Buoy)
						}
						return s.TextColor(theme.Secondary)
					}))
				})
			})
		})
	})
}

func (w *Window) toggleLeft() {
	if w.c.Size().Peek().Width < theme.FoldSidebar {
		w.overLeft.Set(!w.overLeft.Peek())
		return
	}
	w.left.Set(!w.left.Peek())
}

func (w *Window) toggleRight() {
	if w.c.Size().Peek().Width < theme.FoldInspector {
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
