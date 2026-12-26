package app

import (
	"cmp"
	"maps"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/drafting"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/pages"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Window 是主窗口：左边鲸鱼列表，中间对话，右边这头鲸鱼的后台任务、记忆、例行任务和产物。
type Window struct {
	Roster *whales.Roster
	// PickFiles 打开系统的选文件窗口，不是在真窗口里就是 nil。
	PickFiles func() []string
	// PickFolder 打开系统的选文件夹窗口，没选就是空的。不是在真窗口里就是 nil。
	PickFolder func() string
	// Peek 是看文件，真窗口里要接上快速查看、默认应用和访达。
	Peek *files.Peek
	// Gallery 是盖满整个窗口、一个个看文件的画廊（UseGallery）。只有演示程序加 -gallery 时有，平常是 nil，看文件走快速查看。
	Gallery *gallery.Viewer
	// Pages 是看网页，真窗口里要接上怎么跑、浏览器。
	Pages *pages.Viewer
	// Settings 打开设置，停在哪一页，空着是上次那一页。
	Settings func(at Pane)
	// Skills 打开技能的窗口，停在哪一个。
	Skills func(at skills.At)
	// Connectors 打开连接器的窗口，停在哪一个。浏览器和操作电脑也在里面。
	Connectors func(at connectors.At)
	// Credits 打开致谢，用到的别人的东西和它们的许可证。没打包的应用里没有这份文件，就是 nil。
	Credits func() error
	// Text 是对话正文的字号，是 theme.TextSizes 里的一档。设置窗口改的也是它。
	Text *ui.Signal[float32]
	// Pane 是设置停在哪一页，关了应用再开还是它。
	Pane *ui.Signal[Pane]

	sv Services
	// at 是左栏选中的那头鲸鱼，或者 inbox、fresh、nobody。whale 是最近看的那头鲸鱼。
	at         *ui.Signal[int64]
	came       int64 // 翻到空白页之前在哪
	whale      *ui.Signal[int64]
	items      *ui.Signal[[]pending.Item]
	unsearched *ui.Signal[bool]             // 说过这个账号没有联网搜索了
	made       *ui.Signal[[]artifacts.File] // 最近看的那头鲸鱼的产物
	sick       *ui.Signal[health.Problem]

	left, right *ui.Signal[bool] // 你想不想看到两边的栏
	sides       [2]*panel        // 左栏、右栏
	drags       [2]*ui.Signal[float32]
	over        *ui.Signal[bool] // 窗口窄的时候，右栏临时盖在对话上
	held        *ui.Signal[bool] // 开关栏的按钮正被按着
	overLeft    *ui.Signal[bool]
	seat        *ui.Animated     // 胶囊按右栏开到几成来站，平常和右栏一起走
	parked      *ui.Signal[bool] // 点了胶囊，鼠标还在它上面，它先不走

	leaf    sheaf
	stage   *chat.Stage
	threads map[int64]*chat.Thread
	foot    *ui.Signal[float32]
	low     *ui.Signal[float32] // 对话底下一共要让出多高：输入区，和这会儿浮在它上面的提示条
	find    finder
	jump    *jump
	editing *whales.Editing
	leaving *ui.Signal[whales.Whale]
	asking  *ui.Signal[bool]
	tidied  *ui.Signal[bool] // 看着记忆的整理记录
	counts  *ui.Signal[bool] // 右栏的「怎么才算」点开了
	updates *updates.Desk
	replies *approvals.Replies
	inbox   *pending.Page
	chores  *routines.Desk
	drafts  *drafting.Desk
	gone    *ui.Signal[map[int64]bool] // 正在删的鲸鱼
	doubts  *ui.Signal[int]            // 后台任务变过几次，见 doubt
	away    health.Problem             // 去外面办这件事了，回来替你试一次
	put     put
	early   []string // 头一次打开，小鲸还没建好就送来的文件

	c     *ui.Context
	saved Saved
	menu  []menuLine
}

// UseGallery 让看文件走画廊：盖满整个窗口，开着时是一层模态。画廊翻得到网页，
// 点它卡片上的「查看网页」进这里的网页查看页。
func (w *Window) UseGallery(o gallery.Options) *gallery.Viewer {
	o.Web = w.Peek.OpenPage
	g := gallery.NewViewer(o)
	w.Gallery = g
	w.Peek.ShowsPages = true
	w.Peek.Show = func(paths []string, at int, from func(int) (ui.Rect, bool)) error {
		g.Show(paths, at, from)
		return nil
	}
	return g
}

// galleryOpen 报告画廊开着没有，读它的跟着变。
func (w *Window) galleryOpen() bool { return w.Gallery != nil && w.Gallery.Showing() }

// NewWindow 用一组服务做一个主窗口，saved 是上次关掉时的样子。
func NewWindow(sv Services, saved Saved) *Window {
	w := &Window{
		sv:   sv,
		Peek: &files.Peek{},
		gone: ui.NewSignalFunc(map[int64]bool{}, nil), doubts: ui.NewSignal(0),
		items: ui.NewSignalFunc(sv.Pending.Items(), nil),
		sick:  ui.NewSignal(sv.Health.Problem()), unsearched: ui.NewSignal(saved.NoSearch),
		left: ui.NewSignal(!saved.HideSidebar), right: ui.NewSignal(!saved.HideInspector),
		over: ui.NewSignal(false), held: ui.NewSignal(false), overLeft: ui.NewSignal(false),
		threads: map[int64]*chat.Thread{}, foot: ui.NewSignal[float32](theme.Composer + theme.LG), low: ui.NewSignal[float32](theme.Composer + theme.LG),
		editing: whales.NewEditing(), leaving: ui.NewSignal(whales.Whale{}), asking: ui.NewSignal(false), tidied: ui.NewSignal(false), counts: ui.NewSignal(false),
		drags:   [2]*ui.Signal[float32]{ui.NewSignal(saved.Sidebar), ui.NewSignal(saved.Inspector)},
		updates: updates.New(sv.Updates, sv.News, sv.Now), saved: saved,
	}
	w.Pages = pages.New(w.Peek, sv.Pages)
	w.Pages.Opens()
	w.Roster = whales.NewRoster(sv.Whales, sv.Now)
	w.Roster.Leaving, w.Roster.Need, w.Roster.Stuck, w.Roster.Wants, w.Roster.Doubt = w.gone, w.need, w.stuck, w.wants, w.doubt
	w.replies = approvals.NewReplies(sv.Desk, func(fn func()) { w.c.Post(fn) })
	w.drafts, w.chores = drafting.New(sv.Desk, sv.Skills), routines.NewDesk(sv.Routines, sv.Now)
	w.chores.Made = func(r routines.Routine) { // 右栏开着就是从那儿建的，看完退回去
		w.turn(leaf{choreLeaf, r.ID, ui.Untrack(w.sides[1].open.Get)})
	}
	w.chores.Usual, w.chores.Typical = w.usual, w.typical
	w.inbox = pending.NewPage(w.items, deciding{w.drafts, w}, w.replies, sv.Tasks, w.Roster)
	w.inbox.Visit, w.inbox.Draft, w.inbox.Stopped, w.inbox.Peek = w.show, w.drafts.Card, w.halted, w.Peek
	w.leaf = newSheaf()
	at := saved.Whale
	if all := w.Roster.All.Peek(); w.Roster.Peek(at).ID == 0 && len(all) > 0 {
		at = all[0].ID
	} else if len(all) == 0 {
		at = nobody
	}
	size := saved.TextSize
	if !slices.Contains(theme.TextSizes, size) {
		size = theme.SizeBody // 没选过，或者以后换了档
	}
	w.Text, w.Pane = ui.NewSignal(size), ui.NewSignal(saved.Pane)
	w.at, w.whale = ui.NewSignal(at), ui.NewSignal(max(at, 0))
	w.made = ui.NewSignalFunc(sv.Artifacts.Files(w.whale.Peek()), nil)
	w.find = newFinder()
	w.jump = newJump()
	w.replies.Given, w.replies.Typing = func() { w.home() }, w.typing
	w.stage = &chat.Stage{Desk: deciding{w.drafts, w}, Replies: w.replies, Board: sv.Tasks, Now: sv.Now,
		Peek: w.Peek, Roster: w.Roster, Whale: w.Roster.Peek, Visit: w.Go, Held: func(id int64) string { return w.Roster.Find(id).Wait }, Foot: w.low, Found: w.find.marks,
		Look: func(task int64) { w.turn(leaf{kind: workLeaf, id: task}) }, Learn: w.learn, Draft: w.drafts.Card, Stopped: w.halted,
		Keep: func(t *chat.Thread, card int64, k tasks.Task) { w.learnAs(t, card, k.Title) },
		Repeat: func(k tasks.Task) {
			w.chores.Like(k.Whale, routines.Spec{Title: k.Title, Prompt: cmp.Or(k.Brief, k.Title)})
		}}
	return w
}

// oldest 是一头鲸鱼等得最久的那一件。
func (w *Window) oldest(id int64) (pending.Item, bool) {
	all := w.items.Get()
	if i := slices.IndexFunc(all, func(it pending.Item) bool { return it.Whale == id }); i >= 0 {
		return all[i], true
	}
	return pending.Item{}, false
}

// need 说一头鲸鱼在等你做什么，取等得最久的那一件。
func (w *Window) need(id int64) string {
	if it, ok := w.oldest(id); ok {
		return wants(it)
	}
	return ""
}

// brief 同 wants，只是地方太窄，写不下是哪一件。what 是写得下时说的那一件。
func brief(it pending.Item) (short, what string) {
	switch {
	case it.Request != nil && it.Request.Stopped != nil:
		return it.Request.Title, it.Request.Title
	case it.Request != nil && it.Request.Reached != nil:
		return locales.ReachedBrief(), it.Request.Reached.Goal
	case it.Request != nil && it.Request.Stuck != nil && it.Request.Stuck.Missed:
		return locales.MissedBrief(), it.Request.Stuck.What
	case it.Request != nil && it.Request.Stuck != nil:
		return locales.StuckBrief(), it.Request.Stuck.What
	case it.Request != nil:
		return locales.TaskNeedsApproval(), it.Request.Title
	}
	return locales.TaskNeedsAnswer(), it.Question.Ask
}

func wants(it pending.Item) string {
	switch {
	case it.Request != nil:
		return it.Request.Label()
	}
	return locales.QuestionWaiting(it.Question.Ask)
}

// halted 是一件被停用了的例行任务的卡片。
func (w *Window) halted(r approvals.Request, desk approvals.Desk) {
	approvals.StoppedCard(r, desk, func() {
		w.Go(r.Whale)
		w.turn(leaf{kind: choreLeaf, id: r.Stopped.Routine})
	}, w.sv.Now())
}

// tell 让读屏念出刚来的、要你定的事，不管你正看着谁。
func (w *Window) tell() {
	c := ui.Current()
	heard := map[int64]bool{}
	for _, it := range w.items.Peek() {
		heard[it.ID] = true
	}
	ui.Effect(func() {
		for _, it := range w.items.Get() {
			if !heard[it.ID] {
				heard[it.ID] = true
				c.Announce(kit.Say(w.Roster.Peek(it.Whale).Name, wants(it)))
			}
		}
	})
}

// stuck 说一头鲸鱼被什么卡住。它自己没说清，多半是整个应用的毛病。
func (w *Window) stuck(k whales.Whale) string {
	if k.Doing != "" {
		return k.Doing
	}
	if why := health.Short(w.sick.Get()); why != "" {
		return why
	}
	return whales.StateName(whales.Blocked)
}

// wants 报告一头被卡住的鲸鱼是不是要你给它东西。它自己说了被什么卡住的，都要你动手。
func (w *Window) wants(k whales.Whale) bool {
	p := w.sick.Get()
	return k.Doing != "" || p == health.None || health.Yours(p)
}

// Updates 是更新的那几处，设置里也要用。
func (w *Window) Updates() *updates.Desk { return w.updates }

// Settle 把还留着能反悔的回答都交出去，退出之前叫。
func (w *Window) Settle() {
	w.replies.Flush()
	w.Pages.Drop()
}

// Shut 是窗口要收起来了，返回要不要留着它。按 Cmd+W（keys）先只关画廊或开着的网页，再按才收
// 窗口。点红灯几样一起，网页当场关，收起来的窗口里没有动画可等。
func (w *Window) Shut(keys bool) bool {
	gallery := ui.Untrack(w.galleryOpen)
	if gallery {
		w.Gallery.Hide()
	}
	if keys {
		return gallery || w.Pages.Leave()
	}
	w.Pages.Close()
	return false
}

// Go 切到一头鲸鱼的对话，0 是「等你处理」。那边右栏里开着的一页也跟着回来。
func (w *Window) Go(id int64) {
	if was := w.at.Peek(); was != id {
		if was > 0 {
			w.leaf.kept[was] = w.leaf.want.Peek()
		}
		if id == fresh {
			w.came = was
		}
		w.leaf.want.Set(w.leaf.kept[id])
	}
	w.at.Set(id)
	w.overLeft.Set(false)
}

// show 切过去并停在某一条，entry 是 0 就只切过去。
func (w *Window) show(whale, entry int64) {
	w.Go(whale)
	w.Pages.Leave()
	w.over.Set(false)
	if entry != 0 {
		w.c.Post(func() { w.threadOf(whale).Reveal(entry) })
	}
}

// showHit 去搜到的那一条。它在一个后台任务的那段对话里的，主对话停在后台任务的卡片，右栏打开那段对话停在这一条。
func (w *Window) showHit(h chat.Hit) {
	if h.Task == 0 {
		w.show(h.Whale, h.Entry)
		return
	}
	w.show(h.Whale, h.Card)
	w.turn(leaf{kind: workLeaf, id: h.Task})
	w.c.Post(func() { // 等那一页画出来
		if t := w.leaf.talk; t != nil {
			t.Reveal(h.Entry)
		}
	})
}

// home 把焦点放回对话的输入框。办完一件事，按的那颗按钮就没了，不能让焦点跟着丢。
func (w *Window) home() {
	if ui.Untrack(w.canWrite) {
		w.thread().Focus()
	}
}

// deciding 是窗口里定事情用的 Desk，对话、「等你处理」、快捷键都走它。定完了把人放到接下来该在的地方：
// 同意了一头新鲸鱼就去它那里，该说的话已经在它的输入框里，别的回到输入框。
type deciding struct {
	approvals.Desk
	w *Window
}

func (d deciding) Approve(id int64) error {
	err := d.Desk.Approve(id)
	if err != nil {
		return err
	}
	if made := d.Proposed(id); made != 0 {
		d.w.Roster.Refresh()
		d.w.Go(made)
		return nil
	}
	d.w.home()
	return nil
}

func (d deciding) Deny(id int64) error {
	err := d.Desk.Deny(id)
	if err == nil {
		d.w.home()
	}
	return err
}

// talking 是眼前的那条对话，跟着它换。thread 只是这会儿的那一条。
func (w *Window) talking() *chat.Thread {
	if w.at.Get() == fresh {
		return w.threadOf(fresh)
	}
	return w.threadOf(w.whale.Get())
}

func (w *Window) thread() *chat.Thread { return ui.Untrack(w.talking) }

func (w *Window) threadOf(id int64) *chat.Thread {
	if t := w.threads[id]; t != nil {
		return t
	}
	src := w.sv.Conversations
	if id == fresh {
		src = chat.Fresh{Conversations: src, Text: w.saved.Fresh, Begun: w.begun}
	}
	t, _ := chat.NewThread(src, id, w.c.Post) // 对话和窗口一样长命，不用停
	w.threads[id] = t
	t.Restore(w.saved.Places[id])
	return t
}

// View 画主窗口。
func (w *Window) View() {
	c := ui.Current()
	w.c = c
	w.chores.PickFolder = w.PickFolder
	theme.ApplyAt(c, w.Text.Get)
	w.follow()
	w.facing()
	w.minding()
	w.recount()
	w.updates.Follow()

	left, right := w.panels()
	w.binds(right)
	w.tell()
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
		// 从左到右排，读屏和 Tab 也就从左到右走。谁盖着谁由各自的 ZIndex 定。
		left.draw(func() {
			if !w.held.Peek() { // 按在开关上的交给开关，不然收起来又被它点开
				w.overLeft.Set(false)
			}
		}, w.sidebar)
		w.folder(left)
		w.bar(left, right)
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Background(theme.Canvas),
			s.Left(func() s.Length { return s.Px(left.room()) }), s.Right(func() s.Length { return s.Px(right.room()) })).
			Children(w.center)
		w.veil(left, right)
		right.draw(func() {
			if !w.held.Peek() {
				w.fold()
			}
		}, w.column)
		if w.Gallery != nil {
			w.Gallery.View() // 最后排，盖住三栏和工具栏
		}
	})
	right.rehearse(w.whale.Get)
	left.rehearse(w.whale.Get)
	ui.Shortcut(0, ui.KeyEscape, func() {
		if w.Pages.Leave() || w.shut() {
			return
		}
		if w.at.Peek() == fresh && !w.overLeft.Peek() {
			w.leave()
			return
		}
		w.over.Set(false)
		w.overLeft.Set(false)
	})
	// 提示条出来的时候，对话往上让出它那么高，不压住正在做的那一行。
	shown := kit.Toasts(s.Dynamic(func() s.Attr {
		return s.Of(s.Left(left.room()), s.Right(right.room()), s.Bottom(w.foot.Get()+theme.MD))
	}))
	lift := ui.AnimateTo(func() float32 {
		if h := shown.Get().Height; h > 0 {
			return h + theme.SM
		}
		return 0
	}, theme.Slide)
	ui.Watch(func() float32 { return w.foot.Get() + lift.Get() }, func(h, _ float32) { w.low.Set(h) })
	w.overlays()
	w.shortcuts()
	w.digits()
	w.keepMenu()
}

// veil 是有一栏盖在对话上时，底下压暗的那一层，跟着栏一起来一起走。胶囊和工具栏在它上面，照样亮着。
// 点别处收走是栏自己管的，这一层不接鼠标。
func (w *Window) veil(sides ...*panel) {
	ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Background(theme.Veil), ui.LiveOpacity(func() (on float32) {
		for _, p := range sides {
			if !p.fits() {
				on = max(on, p.at.Get())
			}
		}
		return on
	}))
}

// panels 做两边的栏。窗口放不下时先收右栏，再收左栏，再点开就临时盖在对话上。
func (w *Window) panels() (left, right *panel) {
	size, scale := w.c.Size(), w.c.Scale()
	make := func(i int, z span) *panel {
		wide := w.width(w.drags[i], z)
		return &panel{left: i == 0, size: z, drag: w.drags[i], width: wide, dry: ui.NewSignal(false),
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
	right.open = ui.NewMemo(func() bool {
		return w.hasMore() && (right.fits() && (w.right.Get() || w.leaf.want.Get() != leaf{}) || !right.fits() && w.over.Get())
	})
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

// hasTalk 报告眼前是不是一条对话：不是「等你处理」，没被整页的毛病挡住，这头鲸鱼也没在删。
func (w *Window) hasTalk() bool {
	return w.at.Get() > 0 && !w.gone.Get()[w.at.Get()] && !w.sick.Get().Blocking()
}

// hasMore 报告眼前有没有右栏可看。是条对话就有，还没说过话的也能先写它的目标、加例行任务。
func (w *Window) hasMore() bool { return w.hasTalk() }

// follow 把服务里会变的数据接进来。
func (w *Window) follow() {
	c := w.c
	ui.OnCleanup(w.sv.Whales.Watch(func() { c.Post(func() { w.Roster.Refresh(); w.look() }) }))
	ui.OnCleanup(w.sv.Pending.Watch(func() { c.Post(func() { w.items.Set(w.sv.Pending.Items()) }) }))
	ui.OnCleanup(w.sv.Health.Watch(func() { c.Post(func() { w.sick.Set(w.sv.Health.Problem()) }) }))
	ui.Watch(func() bool { return w.at.Get() == nobody && len(w.Roster.All.Get()) > 0 }, func(hatched, _ bool) {
		if hatched { // 头一次打开，引擎刚把小鲸建好
			w.Go(w.Roster.All.Peek()[0].ID)
			files := w.early
			w.early = nil
			w.Take(files)
		}
	})
	made := func() { w.made.Set(w.sv.Artifacts.Files(w.whale.Peek())) }
	ui.OnCleanup(w.sv.Artifacts.Watch(func() { c.Post(func() { made(); w.Peek.Again() }) }))
	ui.OnCleanup(w.sv.Faults(func(err error) { c.Post(func() { kit.Tell(locales.CommonErrorTitle(), err) }) }))
	ui.Watch(w.at.Get, func(id, _ int64) {
		if id > 0 {
			w.whale.Set(id)
			made()
		}
		w.find.open.Set(false)
		w.Pages.Leave()
		w.look()
	})
	ui.Watch(w.Pages.Showing, func(on, _ bool) {
		if on { // 它盖在对话上，对话里的查找也跟着收起来
			w.find.open.Set(false)
		}
	})
	ui.Watch(c.WindowActive().Get, func(on, _ bool) {
		if on {
			w.look()
			w.Peek.Again()
			if p := w.away; p != health.None && w.sick.Peek() == p { // 办完回来了，替你试一次
				w.fix(p)
			}
			w.away = health.None
		}
	})
}

// fix 做一个问题的下一步。
func (w *Window) fix(p health.Problem) {
	if p == health.NoSearch { // 没什么可修的，知道了就不再说
		w.unsearched.Set(true)
		return
	}
	err := w.sv.Health.Fix(p)
	kit.Tell(locales.CommonFailed(), err)
	w.away = health.None
	if err == nil && (p == health.SignedOut || p == health.Missing) {
		w.away = p
	}
}

// look 说你正看着这头鲸鱼，它的未读清零。窗口在后面时不算看过。
func (w *Window) look() {
	if id := w.at.Peek(); id > 0 && !w.gone.Peek()[id] && w.c.WindowActive().Peek() && news(w.Roster.Peek(id)) {
		w.sv.Whales.Seen(id)
	}
}

// news 报告它有没有等着你看的东西。
func news(k whales.Whale) bool { return k.Unread > 0 || k.State == whales.Done }

// sidebar 是左栏：红绿灯那一行、搜索、等你处理、鲸鱼。
func (w *Window) sidebar() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.SidebarInset, theme.SM, theme.SidebarInset)).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(theme.BarHeight), s.Align(s.Center), s.Justify(s.End), s.Shrink(0),
			kit.Recede()).Children(func() {
			kit.Hinted(kit.ToolButton("plus", locales.SidebarNewWhale(), w.begin), locales.SidebarNewWhale, ui.Cmd, ui.KeyN)
		})
		w.searchBox()
		w.tray()
		whales.List(w.Roster, w.at, w.actions())
	})
}

// searchBox 看着是搜索框，点开是 Cmd+K 那张面板。
func (w *Window) searchBox() {
	b := ui.ButtonBase().Label(locales.SidebarSearch).OnClick(func() { w.jump.open.Set(true) }).
		Style(s.Width(s.Fill), s.Height(theme.Pt(theme.HeightLarge)), s.Margin(theme.XS, 0, theme.MD, 0), s.Padding(0, theme.SM), s.Gap(theme.XS), s.Align(s.Center), s.Justify(s.Start), s.Shrink(0),
			s.Radius(theme.RadiusRound), s.Background(theme.Hover), s.Pressed(s.Background(theme.Fill)))
	kit.Hinted(b, locales.SidebarSearch, ui.Cmd, ui.KeyK).Children(func() {
		kit.Icon("magnifyingglass", theme.IconNote, theme.Secondary)
		ui.Text(locales.SidebarSearch).Style(theme.Body, s.TextColor(theme.Secondary))
	})
}

// tray 是「等你处理」的入口，数是全部鲸鱼加起来的，被卡住的也算。
func (w *Window) tray() {
	chosen := func() bool { return w.at.Get() == inbox }
	n, on := ui.NewMemo(w.inbox.Count), ui.NewSignal(false)
	lit := func() bool { return chosen() && on.Get() } // 和鲸鱼那一列一样，键盘在它上面才是强调色
	ink := func() s.Color {
		if lit() {
			return theme.OnAccent
		}
		return theme.Label
	}
	b := ui.ButtonBase().Label(func() string { return locales.SidebarInboxCount(n.Get()) }).AccessSelected(chosen).OnClick(func() { w.Go(inbox) }).
		Style(s.Width(s.Fill), s.Height(theme.Pt(theme.TrayRow)), s.Padding(0, theme.SidebarLead-theme.SidebarInset), s.Gap(theme.SidebarInset), s.Radius(theme.RadiusRow), s.Margin(0, 0, theme.SM, 0), s.Shrink(0), s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Background(kit.Picked(chosen, on.Get))
			}
			return s.Of() // 和鲸鱼那几行一样，鼠标停在上面不变色
		}))
	b.OnFocus(on.Set)
	b.Children(func() {
		ui.Box().Style(s.Width(theme.FaceRow), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			kit.SideIcon(kit.Inbox, lit)
		})
		ui.Text(locales.SidebarInbox).Style(theme.Body, s.Grow(1), s.TextColor(ink))
		ui.Show(func() bool { return n.Get() > 0 }, func() { kit.Tally(func() string { return kit.Count1(n.Get()) }, lit) })
	})
}

// center 是对话或「等你处理」，在两边栏之间那块地方的正中。顶上淡出去一截，工具栏盖在那里。
func (w *Window) center() {
	box := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative))
	here := func() *chat.Thread {
		if !ui.Untrack(w.canWrite) {
			return nil
		}
		return w.thread()
	}
	give := func() string {
		if w.at.Get() == fresh {
			return locales.WindowDropNew()
		}
		return kit.Named(locales.WindowDrop, w.Roster.Find(w.whale.Get()).Name)
	}
	w.catches(box, here, give, func() {
		body := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(w.Pages.Showing).AccessHidden(w.Pages.Showing)
		body.Children(func() {
			ui.DynamicOn(func() page { return page{w.at.Get(), w.sick.Get().Blocking(), w.gone.Get()[w.at.Get()]} }, func(p page) {
				switch {
				case p.blocked:
					health.Gate(func() { w.fix(health.Missing) })
				case p.at == inbox, p.at == nobody:
					ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
						if p.at == inbox {
							w.inbox.View()
						}
					})
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.AlignSelf(s.Center), s.PaddingBottom(func() float32 {
						if w.ailing(0) == health.None {
							return 0
						}
						return theme.MD
					})).Children(func() { w.trouble(0) })
				case p.leaving:
					kit.Blank("trash", locales.WindowDeleting(w.Roster.Peek(p.at).Name), locales.WindowDeletingDetail(), nil)
				default:
					w.talk(w.threadOf(p.at))
				}
			})
		})
		kit.Edge(func() float32 { return theme.BarHeight + w.searching() }, false)
		ui.Show(func() bool { return w.searching() > 0 }, w.findBar)
		w.Pages.View()
	})
}

type page struct {
	at               int64
	blocked, leaving bool
}

// talk 是一头鲸鱼的对话和输入区。
func (w *Window) talk(t *chat.Thread) {
	hint := func() string {
		k := w.Roster.Find(t.Whale)
		if k.Unnamed { // 拿来顶替名字的是你那句话的开头，「跟它说」读不通
			return locales.ChatHintUnnamed()
		}
		return kit.Named(locales.ChatHint, k.Name)
	}
	empty := w.hello
	if t.Whale == fresh {
		hint, empty = locales.OneThingHint, w.ask
	}
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Show(t.Empty, func() { empty(t) }, func() { chat.Timeline(t, w.stage, w.searching) })
		})
		kit.Edge(w.foot.Get, true)
		foot := ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Padding(0, theme.LG, theme.LG, theme.LG))
		foot.Children(func() {
			// 放在发送按钮正上方。正文从左边起，右边最空，不压字。
			ui.Row().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Height(0), s.Align(s.End), s.Justify(s.End), s.Padding(0, 0, theme.SM, 0)).Children(func() { chat.Latest(t) })
			in := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Gap(theme.XS))
			in.Children(func() {
				w.stopped(t.Whale)
				w.trouble(t.Whale)
				chat.Composer(t, w.Peek, hint, func() { w.attachPicked(t) }, w.takeKey)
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

// trouble 是出了事的那一行，好了就收走。对话和「等你处理」底下都有，一头鲸鱼都没有时也看得到。
func (w *Window) trouble(whale int64) {
	ui.DynamicOn(func() health.Problem { return w.ailing(whale) }, func(p health.Problem) {
		if p != health.None {
			health.Banner(p, func() { w.fix(p) })
		}
	})
}

// ailing 是在一头鲸鱼的对话里要说的问题，「等你处理」是 0。只关一头鲸鱼的，只在它那里说。
func (w *Window) ailing(whale int64) health.Problem {
	p := w.sick.Get()
	switch {
	case p == health.NoSearch && w.unsearched.Get():
		return health.None
	case p.Alone():
		blocked := func(k whales.Whale) bool { return k.State == whales.Blocked }
		if slices.ContainsFunc(w.Roster.All.Get(), blocked) && !blocked(w.Roster.Find(whale)) {
			return health.None
		}
	}
	return p
}

func (w *Window) attachPicked(t *chat.Thread) {
	if w.PickFiles == nil {
		return
	}
	go func() {
		files := w.PickFiles()
		w.c.Post(func() { w.attach(t, files) })
	}()
}

func (w *Window) attach(t *chat.Thread, files []string) {
	if len(files) == 0 {
		return
	}
	w.Pages.Leave() // 放进输入区的，让你看得见
	if n := t.Attach(files...); n > 0 {
		w.Tell(locales.WindowDropRefused(n), locales.WindowDropRefusedDetail())
	}
}

// bar 是对话顶上的工具栏，和窗口标题栏是同一条：中间是你在跟谁说话的胶囊，右边是更新和查找。
//
// 胶囊停在对话此刻的中线上，和右栏一起走。只有点它开关右栏的时候，它先留在鼠标底下，
// 再点一下点的还是它，等鼠标离开了才滑过去。浏览器关标签页也是这样。右端的按钮一直跟着栏边走。
func (w *Window) bar(left, right *panel) {
	bar := w.c.TitleBar()
	w.seat, w.parked = ui.NewAnimated(right.at.Peek(), theme.Slide), ui.NewSignal(false)
	type stand struct{ open, parked bool }
	ui.Watch(func() stand { return stand{right.open.Get(), w.parked.Get()} }, func(now, _ stand) {
		switch {
		case now.parked:
			w.seat.Stop()
		case now.open:
			w.seat.Set(1)
		default:
			w.seat.Set(0)
		}
	})
	type around struct {
		at         int64
		size       ui.Size
		left, more bool
	}
	ui.Watch(func() around { return around{w.at.Get(), w.c.Size().Get(), left.open.Get(), w.hasMore()} }, func(_, _ around) {
		w.parked.Set(false) // 周围变了，不等鼠标离开
	})
	// moved 是胶囊给右栏让出多宽，和对话让的是同一个算法，只是它有自己的弹簧。
	moved := func() float32 { return right.roomAt(w.seat.Get()) }
	// over 是右栏的边比胶囊那一份让位还往里多少。胶囊留在原地的时候两边对不上，正的往左挤，负的按钮自己往右走。
	over := func() float32 { return right.room() - moved() }
	lead := func() float32 { // 左栏一收，红绿灯和它旁边的按钮就落在这一排上，给它们让开
		return max(theme.SM+bar.Get().Left+theme.Tool+theme.SM-left.room(), theme.SM)
	}
	// 胶囊最宽到哪：两边留得一样多，它才在正中，里面的话写不下就截断。按它站的地方算，留在原地时宽窄也不变。
	most := func() float32 {
		return w.c.Size().Get().Width - left.room() - moved() - 2*max(lead(), theme.SM+theme.Tool+theme.SM)
	}
	// 两边分到一样宽，胶囊就落在正中。哪边放不下了，才把胶囊往另一边挤。
	side := func(at s.Alignment, inset func() s.Attr, fill func()) {
		// 让位的留白放在里面一层：留白不参与平分，不然两边留得不一样多，胶囊就偏了。
		ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Justify(at), s.Dynamic(inset)).Children(fill)
		})
	}
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.ZIndex(1), s.Top(0), s.Right(0), s.Height(theme.BarHeight), s.Align(s.Center), s.Dynamic(func() s.Attr {
		return s.Of(s.Left(left.room()), s.PaddingRight(moved()))
	})).Children(func() {
		side(s.Start, func() s.Attr { return s.PaddingLeft(lead()) }, func() {})
		ui.Show(func() bool { return !w.sick.Get().Blocking() }, func() { w.capsule(most) })
		side(s.End, func() s.Attr { return s.Padding(0, theme.SM+max(over(), 0), 0, theme.SM) }, func() {
			ui.Row().Style(s.Gap(theme.SM), s.X(func() float32 { return max(-over(), 0) })).Children(func() {
				w.updates.Pill(func() bool { // 按右栏开着算，字才不会在它滑到一半时冒出来
					kept := float32(0)
					if w.hasMore() && right.fits() {
						kept = right.width()
					}
					return w.c.Size().Get().Width-left.room()-kept >= theme.Column
				})
				ui.Show(w.hasTalk, func() {
					kit.Hinted(kit.GlassButton("magnifyingglass", locales.FindLabel(), w.startFind), locales.FindLabel, ui.Cmd, ui.KeyF)
				})
			})
		})
	})
}

// unpark 是鼠标离开了胶囊。它被右栏往左挤过的话，从挤到的地方接着走，不先停一下。
func (w *Window) unpark(capsule ui.Rect) {
	if !w.parked.Peek() {
		return
	}
	if far := ui.Untrack(func() float32 { return w.sides[1].roomAt(1) }); far > 0 {
		pulled := w.c.Size().Peek().Width + ui.Untrack(w.sides[0].room) - 2*capsule.Center().X
		w.seat.Jump(max(w.seat.Peek(), min(pulled/far, 1)))
	}
	w.parked.Set(false)
}

// folder 是开关左栏的按钮，钉在红绿灯旁边。栏滑进滑出它都不动，连点两下点的是同一处。
func (w *Window) folder(left *panel) {
	bar := w.c.TitleBar()
	verb := func() string {
		if left.open.Get() {
			return locales.MenuHideSidebar()
		}
		return locales.MenuShowSidebar()
	}
	ui.Row().Style(s.Position(s.Absolute), s.ZIndex(4), s.Top(0), s.Height(theme.BarHeight), s.Align(s.Center), kit.Recede(), s.Dynamic(func() s.Attr {
		return s.Left(theme.SM + bar.Get().Left)
	})).Children(func() {
		b := kit.ToolButton("sidebar.left", "", w.toggleLeft).Label(verb).Expanded(left.open).OnPress(w.held.Set)
		kit.Hinted(b, verb, ui.Cmd|ui.Alt, ui.KeyS)
	})
}

// capsule 是工具栏正中的胶囊：头像、名字、它此刻在做什么。右栏只从这里开关，开着时胶囊底色深一点。
// most 是它最宽到哪。「等你处理」没有右栏，胶囊就只是标题，按不动。
func (w *Window) capsule(most func() float32) {
	shape := func(el ui.Element) ui.Element {
		return kit.Glass(el, theme.RadiusRound).Style(s.Height(theme.Capsule), s.Padding(0, theme.MD, 0, theme.CapsuleIn), s.Align(s.Center), s.Shrink(1), s.MinWidth(0), s.MaxWidth(func() s.Length { return s.Px(most()) }))
	}
	inside := func(fill func()) {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MinWidth(0), kit.Recede()).Children(fill)
	}
	open := w.sides[1].open
	hovered := false
	// 胶囊按下去会缩一点，悬停看的是外面不缩的这一层，不然点在边上就当鼠标走了。
	still := ui.Row().Style(s.Shrink(1), s.MinWidth(0))
	still.OnHover(func(in bool) {
		if hovered = in; !in {
			w.unpark(still.Bounds())
		}
	})
	toggle := func() {
		w.parked.Set(hovered)
		w.toggleRight()
	}
	k := func() whales.Whale { return w.Roster.Find(w.whale.Get()) }
	who := func() {
		inside(func() {
			ui.DynamicOn(func() whales.Whale { return whales.Whale{ID: k().ID, Look: k().Look} }, func(who whales.Whale) {
				name := func() string { return k().Name }
				whales.Face(who.Look, name, func() whales.State { return k().State }, theme.FaceSmall)
				named := kit.Renamed(ui.Text(name)).Style(theme.Headline, theme.OneLine, s.Shrink(0)).Size()
				// room 是名字后面还剩多宽。
				room := func() float32 {
					return min(theme.Pt(theme.CapsuleLine)(), most()-theme.CapsuleIn-theme.FaceSmall-named.Get().Width-2*theme.SM-theme.MD)
				}
				ui.Show(func() bool { return w.doing(k()) != "" }, func() {
					ui.Text(func() string { return w.fitting(k(), room()) }).Style(theme.Note, theme.OneLine, s.MinWidth(0), s.MaxWidth(theme.Pt(theme.CapsuleLine)))
				})
			})
		})
	}
	verb := func() string {
		if open.Get() {
			return locales.MenuHideInspector()
		}
		return locales.MenuShowInspector()
	}
	type stand struct {
		inbox, whale, more bool
	}
	still.Children(func() {
		ui.DynamicOn(func() stand { return stand{w.at.Get() == inbox, w.at.Get() > 0, w.hasMore()} }, func(at stand) {
			switch {
			case at.inbox:
				shape(ui.Row()).Children(func() {
					inside(func() {
						ui.Box().Style(s.Size(theme.FaceSmall), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Icon(kit.Inbox, theme.IconBar, theme.Label) })
						ui.Text(locales.SidebarInbox).Style(theme.Headline, theme.OneLine).Role(ui.RoleHeading)
					})
				})
			case !at.whale: // 空白页上还没有谁
			case !at.more:
				shape(ui.Row()).Role(ui.RoleHeading).Label(func() string { return kit.Say(k().Name, w.doing(k())) }).Children(who)
			default:
				b := shape(ui.ButtonBase().Label(func() string { return kit.Say(k().Name, w.doing(k()), verb()) }).
					Expanded(open).OnClick(toggle)).Style(kit.Tactile)
				kit.Hinted(b, verb, ui.Cmd|ui.Alt, ui.KeyI)
				b.Children(func() {
					kit.Sheen(b, w.held, open.Get)
					who()
				})
			}
		})
	})
}

// doing 是胶囊里名字后面那句，和左栏写的是同一句。闲着又没事找你的，就只有名字。
func (w *Window) doing(k whales.Whale) string {
	if k.Archived {
		return locales.SidebarArchived()
	}
	if k.State == whales.Idle && w.need(k.ID) == "" && w.doubt(k) == "" {
		return ""
	}
	return w.Roster.Under(k)
}

// fitting 是胶囊里真写出来的那句，room 是有多宽。等你的事连是哪件都写不下几个字，就只说在等什么，
// 不停在冒号后面。
func (w *Window) fitting(k whales.Whale, room float32) string {
	full := w.doing(k)
	it, ok := w.oldest(k.ID)
	if !ok || full != wants(it) {
		return full
	}
	short, what := brief(it)
	const some = 4 // 至少露出几个字，才看得出是哪件
	if need := kit.Ems(full) - max(kit.Ems(what)-some, 0); need*theme.Pt(theme.SizeNote)() > room {
		return short
	}
	return full
}

func (w *Window) toggleLeft() {
	if !ui.Untrack(w.sides[0].fits) {
		w.overLeft.Set(!w.overLeft.Peek())
		return
	}
	w.left.Set(!w.left.Peek())
}

// toggleRight 开关右栏。推进来一页的时候，收起的是整栏，再开就是详情。
func (w *Window) toggleRight() {
	if ui.Untrack(w.sides[1].open.Get) {
		w.fold()
		return
	}
	if ui.Untrack(w.sides[1].fits) {
		w.right.Set(true)
	} else {
		w.over.Set(true)
	}
}

// fold 收起整个右栏。
func (w *Window) fold() {
	inside := ui.Untrack(w.within)
	w.leaf.want.Set(leaf{})
	w.over.Set(false)
	if ui.Untrack(w.sides[1].fits) {
		w.right.Set(false)
	}
	if inside {
		w.thread().Focus()
	}
}

func (w *Window) actions() whales.Actions {
	return whales.Actions{Edit: w.editing.Edit, Delete: w.askDelete, Archive: func(k whales.Whale) { w.archive(k, false) }, ArchiveDone: func(k whales.Whale) { w.archive(k, true) }, Unarchive: w.unarchive, Give: w.give}
}

// Tell 在窗口里说一句，几秒后自己收走。
func (w *Window) Tell(title, detail string) {
	w.c.AddToast(ui.Toast{Title: title, Description: detail, Timeout: 5 * time.Second})
}

// Take 收下从 Dock、「打开方式」和访达右键菜单送来的文件，放进眼前的输入区，等你说话。停在「等你处理」时，回到上次那头鲸鱼那里再放。
func (w *Window) Take(files []string) {
	if len(files) == 0 {
		return
	}
	at := w.at.Peek()
	switch {
	case at == nobody:
		w.early = append(w.early, files...)
		return
	case at == inbox:
		at = w.whale.Peek()
		if w.Roster.Peek(at).ID == 0 {
			at = w.Roster.All.Peek()[0].ID
		}
	}
	w.give(at, files)
}

// give 切到一头鲸鱼那里，把文件放进它的输入区，等你说话。
func (w *Window) give(id int64, files []string) {
	w.Go(id)
	w.attach(w.threadOf(id), files)
	w.home()
}

func (w *Window) askDelete(k whales.Whale) {
	w.leaving.Set(k)
	w.asking.Set(true)
}

// overlays 是浮在窗口上的：编辑鲸鱼、删鲸鱼、搜索和跳转。
func (w *Window) overlays() {
	whales.EditDialog(w.editing, w.Roster, w.actions())
	kit.Dialog(w.asking, theme.SheetWidth, w.farewell)
	w.chores.Dialogs()
	w.drafts.Dialogs()
	kit.Dialog(w.tidied, theme.EditorWidth, func(panel ui.Element) {
		k := w.Roster.Peek(w.whale.Peek())
		memories.Tidied(panel, k.ID, k.Name, w.sv.Memories, w.sv.Now, func() { w.tidied.Set(false) })
	})
	w.jumpDialog()
	w.updates.Dialogs()
}

// farewell 是删鲸鱼前问的那一句。没有默认按钮，回车什么都不做，Esc 是取消。
func (w *Window) farewell(panel ui.Element) {
	k := w.leaving.Peek()
	title := locales.CommonDeleteTitle(k.Name)
	panel.Role(ui.RoleAlertDialog).Label(title)
	kit.Aside(func() { whales.Still(k.Look, k.Name, func() whales.State { return whales.Idle }, theme.FaceRow) }, title, func() {
		ui.Text(locales.WindowDeleteWhaleDetail).Style(theme.Note, s.LineHeight(theme.LeadPassage))
	})
	kit.Choices(func(big kit.Large) {
		big.Button(locales.CommonCancel(), kit.Plain, func() { w.asking.Set(false) })
		big.Delete(locales.CommonDelete(), k.Name, func() { w.asking.Set(false); w.drop(k) })
	})
}

// drop 在旁边删一头鲸鱼。它正忙的话要等它停下来，这一会儿列表里写着「正在删」。
func (w *Window) drop(k whales.Whale) {
	mark := func(on bool) {
		now := maps.Clone(w.gone.Peek())
		delete(now, k.ID)
		if on {
			now[k.ID] = true
		}
		w.gone.Set(now)
	}
	mark(true)
	go func() {
		err := w.sv.Whales.Delete(k.ID)
		w.c.Post(func() {
			defer mark(false)
			if err != nil {
				kit.Tell(locales.WindowDeleteFailed(k.Name), err)
				return
			}
			w.Roster.Refresh()
			if first := w.Roster.All.Peek()[0].ID; w.at.Peek() == k.ID {
				w.whale.Set(first)
				w.Go(first)
			} else if w.whale.Peek() == k.ID {
				w.whale.Set(first)
			}
		})
	}()
}
