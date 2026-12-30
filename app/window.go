package app

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/pages"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/spending"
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
	// Grow 请真窗口撑到 width 那么宽，不出屏幕的可用区域，返回它会是多宽。新的宽可以晚一步才到。
	// 不是在真窗口里就是 nil。
	Grow func(width float32) float32
	// Peek 是看文件，真窗口里要接上快速查看、默认应用和访达。
	Peek *files.Peek
	// Gallery 是一个个看文件的画廊（UseGallery），推进来一页盖住中栏和右栏。真应用里都有，带 -gallery=false 开的才是 nil，看文件走快速查看。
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
	// at 是左栏选中的那头鲸鱼，或者 inbox、nobody。whale 是最近看的那头鲸鱼。
	at         *ui.Signal[int64]
	whale      *ui.Signal[int64]
	items      *ui.Signal[[]pending.Item]
	cards      *ui.Signal[[]pending.Card]   // 小鲸对话底下的卡片
	unsearched *ui.Signal[bool]             // 说过这个账号没有联网搜索了
	made       *ui.Signal[[]artifacts.File] // 最近看的那头鲸鱼的产物
	sick       *ui.Signal[health.Problem]

	left, right *ui.Signal[bool] // 你想不想看到两边的栏
	squeezed    *ui.Signal[squeeze]
	about       *ui.ScrollState // 右栏滚到哪，还没画过就是 nil
	sides       [2]*panel       // 左栏、右栏
	drags       [2]*ui.Signal[float32]
	nook        func() float32 // 窗口右上角钉着的那一排连同它离边的空，有多宽

	leaf     sheaf
	work     work // 推进来的那个任务
	stage    *chat.Stage
	threads  map[int64]*chat.Thread
	foot     *ui.Signal[float32]
	low      *ui.Signal[float32] // 对话底下一共要让出多高：输入区，和这会儿浮在它上面的提示条
	find     finder
	jump     *jump
	editing  *whales.Editing
	leaving  *ui.Signal[whales.Whale]
	asking   *ui.Signal[bool]
	tidied   *ui.Signal[bool] // 看着记忆的整理记录
	counts   *ui.Signal[bool] // 右栏的「怎么才算」点开了
	advanced *ui.Signal[bool] // 右栏的「高级」点开了，换一头鲸鱼重新算
	models   ui.Element       // 「高级」里选模型的那两行
	updates  *updates.Desk
	replies  *approvals.Replies
	inbox    *pending.Page
	peeks    *whales.Peeks // 点别的鲸鱼的头像弹出来的概览
	chores   *routines.Desk
	ways     *memories.Pages
	learnt   struct{ whale, entry int64 } // 刚让哪头鲸鱼记住哪一条
	gone     *ui.Signal[map[int64]bool]   // 正在删的鲸鱼
	doubts   *ui.Signal[int]              // 后台任务变过几次，见 doubt
	away     health.Problem               // 去外面办这件事了，回来替你试一次
	put      put
	stopping int64 // 停掉并归档的那一头，停好收起来以前人还在它那里，「已归档」那一组不跟着打开
	side     beside
	early    []string             // 头一次打开，小鲸还没建好就送来的文件
	unsaid   *ui.Signal[[]func()] // 在系统通知上做了的，还没说

	quick  *Quick
	talked int64 // 最近跟谁说过话，0 是还没有

	c     *ui.Context
	saved Saved
	menu  []menuLine
	top   *mygo.Menu                // 整条菜单栏
	quiet map[*mygo.MenuItem]string // 让开了的菜单项原来是什么键，见 Hush
}

// UseGallery 让看文件走画廊：推进来一页，盖住中栏、右栏和它们上面的工具栏，左栏照旧在，
// 开着时是一层模态。画廊翻得到网页，网页就在画廊里跑，跑它的还是 Pages。
func (w *Window) UseGallery(o gallery.Options) *gallery.Viewer {
	kinds := o.Kinds
	if kinds == nil {
		kinds = gallery.System
	}
	o.Kinds = func(path string) gallery.Kind {
		if files.IsPage(path) {
			return w.Pages.Kind(w.Peek.Shown(path))
		}
		return kinds(path)
	}
	o.Lead, o.Talk = w.pageLead, w.pageTalk()
	g := gallery.NewViewer(o)
	w.Gallery = g
	w.Peek.Point = func(path string, to kit.Pointed) bool { return w.Pages.Reach(path, to) || g.Reach(path, to) }
	w.Peek.ShowsPages = true
	w.Peek.Show = func(paths []string, at int, from func(int) (ui.Rect, bool)) error {
		g.Show(paths, at, from)
		return nil
	}
	return g
}

// pageLead 是推进来的一页（画廊、网页、任务）的头左边留多宽：左栏一收，红绿灯和开关左栏的按钮落在这一页上，给它们让开。
func (w *Window) pageLead() float32 {
	if w.fills() { // 盖住了左栏，开关它的按钮也让开了
		return theme.SM + w.c.TitleBar().Get().Left
	}
	return max(theme.SM+w.c.TitleBar().Get().Left+theme.Tool+theme.SM-w.sides[0].room(), theme.SM)
}

// galleryOpen 报告画廊开着没有，读它的跟着变。
func (w *Window) galleryOpen() bool { return w.Gallery != nil && w.Gallery.Showing() }

// pushed 报告有没有推进来的一页（画廊、网页、任务）盖着中栏和右栏：胶囊和开关右栏的按钮这时让开，头是那一页自己的。
func (w *Window) pushed() bool { return w.galleryOpen() || w.Pages.Showing() || w.workOpen() }

// NewWindow 用一组服务做一个主窗口，saved 是上次关掉时的样子。
func NewWindow(sv Services, saved Saved) *Window {
	w := &Window{
		sv:   sv,
		Peek: &files.Peek{},
		gone: ui.NewSignalFunc(map[int64]bool{}, nil), doubts: ui.NewSignal(0),
		items: ui.NewSignalFunc(sv.Pending.Items(), nil), cards: ui.NewSignalFunc(sv.Digest.Cards(), nil),
		sick: ui.NewSignal(sv.Health.Problem()), unsearched: ui.NewSignal(saved.NoSearch),
		left: ui.NewSignal(!saved.HideSidebar), right: ui.NewSignal(!saved.HideInspector),
		squeezed: ui.NewSignal(squeeze{}),
		threads:  map[int64]*chat.Thread{}, foot: ui.NewSignal[float32](theme.Composer + theme.LG), low: ui.NewSignal[float32](theme.Composer + theme.LG),
		editing: whales.NewEditing(), leaving: ui.NewSignal(whales.Whale{}), asking: ui.NewSignal(false), tidied: ui.NewSignal(false), counts: ui.NewSignal(false),
		drags:   [2]*ui.Signal[float32]{ui.NewSignal(saved.Sidebar), ui.NewSignal(saved.Inspector)},
		updates: updates.New(sv.Updates, sv.News, sv.Now), saved: saved, talked: saved.Talked,
	}
	w.sv.Conversations = minding{sv.Conversations, func(id int64) { w.talked = id }}
	w.Pages = pages.New(w.Peek, sv.Pages)
	w.Pages.Lead, w.Pages.Talk, w.side = w.pageLead, w.pageTalk(), newBeside()
	w.Peek.Point = w.Pages.Reach
	w.Pages.Opens()
	w.Roster = whales.NewRoster(sv.Whales, sv.Now)
	w.Roster.Leaving, w.Roster.Need, w.Roster.Stuck, w.Roster.Wants, w.Roster.Doubt = w.gone, w.need, w.stuck, w.wants, w.doubt
	w.chores = routines.NewDesk(sv.Routines, sv.Now)
	w.replies = approvals.NewReplies(deciding{sv.Desk, w}, func(fn func()) { w.c.Post(fn) })
	w.chores.Made = func(r routines.Routine) { // 右栏开着就是从那儿建的，看完退回去
		w.turn(leaf{kind: choreLeaf, id: r.ID, back: ui.Untrack(w.sides[1].open.Get)})
	}
	w.chores.Usual, w.chores.Typical = w.usual, w.typical
	w.inbox = pending.NewPage(w.items, deciding{sv.Desk, w}, w.replies, sv.Tasks, w.Roster)
	w.inbox.Visit, w.inbox.Work, w.inbox.Stopped, w.inbox.Peek = w.show, w.openWork, w.halted, w.Peek
	w.inbox.Halts, w.inbox.Fix, w.inbox.Instead = w.haltedBy, w.fixFor, w.instead
	w.inbox.Say = func(whale int64, text string, files []string) bool { return w.threadOf(whale).Tell(text, files...) }
	w.inbox.Take = w.take
	w.inbox.Purse = sv.Spending
	w.peeks = &whales.Peeks{Roster: w.Roster, Here: func() int64 { return w.at.Get() }, Threads: w.running, Open: w.Go, Need: w.needYou}
	w.inbox.Peeks = w.peeks
	w.leaf = newSheaf()
	w.work = work{id: ui.NewSignal[int64](0)}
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
	w.quick = newQuick(w, saved)
	w.made = ui.NewSignalFunc(sv.Artifacts.Files(w.whale.Peek()), nil)
	w.find = newFinder()
	w.jump = newJump()
	w.unsaid = ui.NewSignalFunc[[]func()](nil, nil)
	w.ways = memories.NewPages(sv.Memories, sv.Now)
	w.ways.Open, w.ways.Show = w.recall, w.show
	w.ways.Shut = func(whale, id int64) {
		if w.whale.Peek() == whale && w.leaf.want.Peek().is(wayLeaf, id) {
			w.retreat()
		}
	}
	w.replies.Given, w.replies.Typing = func() { w.home() }, w.typing
	w.stage = &chat.Stage{Desk: deciding{sv.Desk, w}, Replies: w.replies, Board: sv.Tasks, Now: sv.Now,
		Peek: w.Peek, Roster: w.Roster, Whale: w.Roster.Peek, Visit: w.Go, Peeks: w.peeks, Asks: w.asks, Held: func(id int64) string { return w.Roster.Find(id).Wait }, Foot: w.low, Found: w.find.marks,
		Look: w.openWork, Learn: func(whale, entry int64) { w.learn(whale, entry, "") }, Stopped: w.halted, Chore: w.openChore, Offer: w.chores.Card, Way: func(whale int64, o memories.Offer, fresh bool, still func()) {
			memories.Card(o, sv.Memories, fresh, func(id int64) { w.recall(whale, id) }, still)
		}, Recall: w.recall, Due: w.due, Settle: w.settle, Halts: w.halts, SettleTask: w.settleTask,
		CanPoint: func() bool { return true },
		Widen:    func() { spending.Widen(sv.Spending, w.inbox.Day, kit.Plain) },
		Connect: func(whale int64, which string) {
			goOn := func() error { return w.sv.Conversations.Connected(whale, which) }
			switch which {
			case computer.Name:
				computer.Offer(sv.Computer, whale, func() { w.toConnectors(connectors.At{ID: connectors.ComputerID}) }, goOn)
				return
			case connectors.BrowserName:
				connectors.OfferBrowser(sv.Connectors, whale, func() { w.toConnectors(connectors.At{ID: connectors.BrowserID}) }, goOn)
				return
			}
			d := connectors.Diary(which)
			connectors.Offer(sv.Connectors, sv.Diaries, d, whale, func() { w.toConnectors(connectors.At{ID: d.ID()}) }, goOn)
		},
		Keep: func(k tasks.Task) { w.learn(k.Whale, k.Card, k.Title) },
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

// running 是一头鲸鱼没完的支线叫什么，新的在前，概览里列。
func (w *Window) running(whale int64) []string {
	var out []string
	for _, k := range w.sv.Tasks.Tasks(whale) {
		if !k.Phase.Over() {
			out = append(out, k.Title)
		}
	}
	return out
}

// needYou 去「需要你的」，停在一头鲸鱼等得最久的那件上。
func (w *Window) needYou(whale int64) {
	it, ok := w.oldest(whale)
	w.Go(inbox)
	if ok {
		w.inbox.Show(it.Key())
	}
}

// asks 是一头鲸鱼的对话里等你定的那一件，支线里的不算，settle 去对话里那张卡片定它。回复卡上写的是它。
func (w *Window) asks(whale int64) (string, func()) {
	for _, it := range w.items.Get() {
		if it.Whale == whale && it.In == 0 && it.Task == nil {
			return wants(it), func() { w.settleAt(it) }
		}
	}
	return "", nil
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
	case it.Task != nil && len(it.Task.Left) > 0:
		return locales.TaskWontStop(), it.Task.Title
	case it.Task != nil:
		return locales.TaskCutOff(), it.Task.Title
	case it.Request != nil && it.Request.Stopped != nil:
		return it.Request.Title, it.Request.Title
	case it.Request != nil && it.Request.Reached != nil:
		return locales.ReachedBrief(), it.Request.Reached.Goal
	case it.Request != nil && it.Request.Stuck != nil && it.Request.Stuck.Missed:
		return locales.MissedBrief(), it.Request.Stuck.What
	case it.Request != nil && it.Request.Stuck != nil:
		return locales.StuckBrief(), it.Request.Stuck.What
	case it.Request != nil && it.Request.Yours != nil:
		return locales.BrowserBrief(), it.Request.Title
	case it.Request != nil && it.Request.Goal != nil:
		return locales.ApprovalGoalBrief(), it.Request.Goal.Codename
	case it.Request != nil:
		return locales.TaskNeedsApproval(), it.Request.Title
	}
	return locales.TaskNeedsAnswer(), it.Question.Ask
}

func wants(it pending.Item) string {
	switch {
	case it.Request != nil:
		return it.Request.Label()
	case it.Task != nil:
		return it.Task.Wants()
	}
	return it.Question.Ask // 左栏那一行有橙点，问题本身就够，不再加「等你回答」，要紧的字在前
}

// openChore 打开正看着的鲸鱼的一条自动化。它后来删了就说一声。
func (w *Window) openChore(id int64) {
	if !slices.ContainsFunc(w.sv.Routines.Routines(w.whale.Peek()), func(r routines.Routine) bool { return r.ID == id }) {
		w.c.AddToast(ui.Toast{Title: locales.ErrorRoutineGone(), Timeout: 5 * time.Second})
		return
	}
	w.turn(leaf{kind: choreLeaf, id: id, back: ui.Untrack(w.sides[1].open.Get)})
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
	heard := map[pending.Key]bool{}
	for _, it := range w.items.Peek() {
		heard[it.Key()] = true
	}
	ui.Effect(func() {
		for _, it := range w.items.Get() {
			if !heard[it.Key()] {
				heard[it.Key()] = true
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
		return gallery || w.Pages.Leave() || w.shutWork()
	}
	w.Pages.Close()
	return false
}

// Go 切到一头鲸鱼的对话，0 是「需要你的」。那边右栏里开着的一页也跟着回来。
func (w *Window) Go(id int64) {
	was := w.at.Peek()
	if was != id {
		w.work.id.Set(0) // 任务那一页是这头鲸鱼的
		if was > 0 {
			w.leaf.kept[was] = w.leaf.want.Peek()
		}
	}
	w.at.Set(id)
	if was != id {
		w.leaf.want.Set(w.leaf.kept[id]) // 换了鲸鱼再换这一页，它画的才是这头的
	}
}

// show 切过去并停在某一条，entry 是 0 就只切过去。
func (w *Window) show(whale, entry int64) {
	w.Go(whale)
	w.leavePage()
	if entry != 0 {
		w.c.Post(func() { w.threadOf(whale).Reveal(entry) })
	}
}

// showHit 去搜到的那一条里写着 words 的地方。它在一个任务的经过里的，主对话停在任务那一行，再推进来任务那一页停在那里。
func (w *Window) showHit(h chat.Hit, words string) {
	if h.Task == 0 {
		w.show(h.Whale, 0)
		w.c.Post(func() { w.threadOf(h.Whale).RevealWords(h.Entry, words) })
		return
	}
	w.show(h.Whale, h.Card)
	w.openWork(h.Task)
	w.c.Post(func() { // 等那一页画出来
		if t := w.work.talk; t != nil {
			t.RevealWords(h.Entry, words)
		}
	})
}

// home 把焦点放回对话的输入框。办完一件事，按的那颗按钮就没了，不能让焦点跟着丢。
func (w *Window) home() {
	if ui.Untrack(w.canWrite) {
		w.thread().Focus()
	}
}

// deciding 是窗口里定事情用的 Desk，对话、「需要你的」、快捷键都走它。定完了把人放到接下来该在的地方：
// 在对话里同意了一头新鲸鱼就去它那里看它开工，在「需要你的」里同意的留在这一页接着过，别的回到输入框。
type deciding struct {
	approvals.Desk
	w *Window
}

func (d deciding) Approve(id int64) error {
	err := d.Desk.Approve(id)
	if err != nil {
		return err
	}
	if made := d.Proposed(id); made != 0 { // 人留在原处，左栏里新的那一行亮一下
		d.w.Roster.Refresh()
		d.w.Roster.Lit.Set(made)
		d.w.c.After(theme.Lit, func() {
			if d.w.Roster.Lit.Peek() == made {
				d.w.Roster.Lit.Set(0)
			}
		})
		d.w.home()
		return nil
	}
	d.w.home()
	return nil
}

func (d deciding) Trust(id int64) error {
	err := d.Desk.Trust(id)
	if err == nil {
		d.w.home()
	}
	return err
}

func (d deciding) Deny(id int64) error {
	err := d.Desk.Deny(id)
	if err == nil {
		d.w.home()
	}
	return err
}

// Later 推迟一张。对话里它收成一行，写着什么时候回来。「需要你的」里它整张不见了，所以说一声，还能反悔。
func (d deciding) Later(id int64) (time.Time, error) {
	until, err := d.Desk.Later(id)
	if err != nil {
		return until, err
	}
	if d.w.at.Peek() == inbox {
		d.w.c.AddToast(ui.Toast{Title: approvals.Back(until, d.w.sv.Now()), Action: locales.CommonUndo(), OnAction: func() { kit.Tell(locales.CommonFailed(), d.TakeUp(id)) }})
	}
	d.w.home()
	return until, nil
}

// talking 是眼前的那条对话，跟着它换。thread 只是这会儿的那一条。
func (w *Window) talking() *chat.Thread {
	return w.threadOf(w.whale.Get())
}

func (w *Window) thread() *chat.Thread { return ui.Untrack(w.talking) }

func (w *Window) threadOf(id int64) *chat.Thread {
	if t := w.threads[id]; t != nil {
		return t
	}
	t, _ := chat.NewThread(w.sv.Conversations, id, w.c.Post) // 对话和窗口一样长命，不用停
	t.Goals = func() bool { return w.Roster.Peek(id).Main }
	w.threads[id] = t
	t.Restore(w.saved.Places[id])
	return t
}

// View 画主窗口。
func (w *Window) View() {
	c := ui.Current()
	w.c = c
	w.inbox.Day = spending.Following(w.sv.Spending)
	w.chores.PickFolder = w.PickFolder
	theme.ApplyAt(c, w.Text.Get)
	w.follow()
	w.facing()
	w.saying()
	w.minding()
	w.begins()
	w.recount()
	w.updates.Follow()

	left, right := w.panels()
	w.unfold()
	w.binds(right)
	w.tell()
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
		// 从左到右排，读屏和 Tab 也就从左到右走。谁盖着谁由各自的 ZIndex 定。
		left.draw(w.sidebar)
		w.folder(left)
		w.corner(left, right) // 先排，工具栏要知道它占多宽
		w.bar(left, right)
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Background(theme.Canvas),
			s.Left(func() s.Length { return s.Px(left.room()) }), s.Right(func() s.Length { return s.Px(right.room()) })).
			AccessHidden(w.pushed).Children(w.center) // 推进来的一页盖着的，读屏不念
		right.draw(w.column)
		// 推进来的一页，从左栏右边起，盖住中栏、右栏和工具栏，钉在左上角的按钮还在它上面。铺满窗口时左栏也盖住
		pushed := func() ui.Element {
			return ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.ZIndex(4), s.Top(0), s.Bottom(0), s.Right(0),
				s.Left(func() s.Length {
					if w.fills() {
						return s.Px(0)
					}
					return s.Px(left.room())
				}))
		}
		pushed().Children(w.workView)
		// 拖到这一页上的文件进它底下的输入框
		if w.Gallery != nil {
			w.catches(pushed(), w.dropTo, w.dropSays, w.Gallery.View)
		}
		w.catches(pushed(), w.dropTo, w.dropSays, w.Pages.View)
	})
	right.rehearse(w.whale.Get)
	left.rehearse(w.whale.Get)
	ui.Shortcut(0, ui.KeyEscape, func() {
		if w.Pages.Escape() || w.shutWork() || w.unwrite() || w.shut() {
			return
		}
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

// panels 做两边的栏。哪一栏都不盖在对话上，对话至少留 TalkLeast。窗口变窄先收左栏，再收右栏，
// 拉宽时右栏先回来。用户要看的记在 left、right 和推进来的那一页里，这里只按宽度决定露不露。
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
	right.fits = ui.NewMemo(func() bool { return size.Get().Width >= right.width()+theme.TalkLeast }).Get
	left.most = func() float32 { return size.Get().Width - theme.TalkLeast - right.room() }
	right.most = func() float32 { return size.Get().Width - theme.TalkLeast - left.room() }
	// forced 是这一栏放不下也照开着：用户点开它时撑不出那么宽。窗口比那时还窄就照规矩收起。
	forced := func(i int) bool {
		q := w.squeezed.Get()
		return q.width > 0 && q.side == i && size.Get().Width >= q.width
	}
	right.open = ui.NewMemo(func() bool { return w.wantsRight() && (right.fits() || forced(1)) })
	left.open = ui.NewMemo(func() bool {
		if !w.left.Get() {
			return false
		}
		// 右栏要看的话，左栏得连它一起放得下。只看它开着没有的话，窄到右栏收起那一下左栏又冒出来。
		both := left.width() + theme.TalkLeast
		if w.wantsRight() {
			both += right.width()
		}
		return size.Get().Width >= both || forced(0) && !right.open.Get()
	})
	ui.Watch(func() bool { // 放得下了就不再记着，以后变窄照常收
		q := w.squeezed.Get()
		return q.width > 0 && [2]*panel{left, right}[q.side].fits()
	}, func(room, _ bool) {
		if room {
			w.squeezed.Set(squeeze{})
		}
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

// squeeze 是放不下也开着的那一栏，和那时窗口多宽。width 是 0 就是没有。
type squeeze struct {
	side  int
	width float32
}

// unfold 在有了第二个目标时替还在等它的左栏打开一次，和你点开它一样。以后收不收由你。
func (w *Window) unfold() {
	ui.Watch(func() bool { return len(w.Roster.Everyone()) > 1 }, func(second, _ bool) {
		if !second || !w.saved.AwaitSecond {
			return
		}
		w.saved.AwaitSecond = false
		if !ui.Untrack(w.sides[0].open.Get) {
			w.reveal(0)
			w.left.Set(true)
		}
	})
}

// wantsRight 报告用户此刻要不要看右栏：眼前有可看的，开着整栏或者推进来了一页。
func (w *Window) wantsRight() bool {
	return w.hasMore() && (w.right.Get() || w.leaf.want.Get() != leaf{})
}

// reveal 给点开的一栏腾地方，i 是 0 左栏，1 右栏。先请窗口撑宽，屏幕放不下就收起另一栏，
// 记成用户收的。只剩它自己也放不下的照样开，对话窄一点，但不盖住。调它的人再记下要看这一栏。
func (w *Window) reveal(i int) {
	p, other := w.sides[i], w.sides[1-i]
	alone := ui.Untrack(p.width) + theme.TalkLeast
	need := alone
	if ui.Untrack(other.open.Get) {
		need += ui.Untrack(other.width)
	}
	got := ui.Untrack(w.c.Size().Get).Width
	if got < need && w.Grow != nil {
		got = w.Grow(need)
	}
	drop := got < need
	// 点开左栏时右栏要看、只是太窄没露出来，撑宽以后它会先占地方。
	if i == 0 && ui.Untrack(w.wantsRight) && got < alone+ui.Untrack(other.width) {
		drop = true
	}
	if drop {
		if i == 0 {
			w.fold()
		} else {
			w.left.Set(false)
		}
	}
	w.squeezed.Set(squeeze{})
	if got < alone {
		w.squeezed.Set(squeeze{i, got})
	}
}

// hasTalk 报告眼前是不是一条对话：不是「需要你的」，没被整页的毛病挡住，这头鲸鱼也没在删。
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
	ui.OnCleanup(w.sv.Digest.Watch(func() { c.Post(func() { w.cards.Set(w.sv.Digest.Cards()) }) }))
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
	ui.Watch(w.at.Get, func(id, was int64) {
		w.depart(was)
		if id > 0 {
			w.whale.Set(id)
			made()
		}
		w.find.open.Set(false)
		w.leavePage()
		w.arrive()
	})
	ui.Watch(w.pushed, func(on, _ bool) {
		if on { // 它盖在对话上，对话里的查找也跟着收起来
			w.find.open.Set(false)
		} else {
			w.side.asked.Set(asked{})
		}
	})
	ui.Watch(c.WindowActive().Get, func(on, _ bool) {
		if !on {
			w.see(w.at.Peek(), nil) // 到这一刻都在这里看着
		}
		if on {
			w.arrive()
			w.Peek.Again()
			if p := w.away; p != health.None && w.sick.Peek() == p { // 办完回来了，替你试一次
				w.fix(p)
			}
			w.away = health.None
		}
	})
	w.arrive()
}

// fix 做一个问题的下一步。
func (w *Window) fix(p health.Problem) {
	if p == health.NoSearch { // 没什么可修的，知道了就不再说
		w.unsearched.Set(true)
		return
	}
	if p == health.ModelGone { // 只在不属于哪一头鲸鱼的地方走这里，一头鲸鱼那里是 instead 那张菜单
		w.chooseModel(w.at.Peek())
		return
	}
	err := w.sv.Health.Fix(p)
	kit.Tell(locales.CommonFailed(), err)
	w.away = health.None
	if err == nil && (p == health.SignedOut || p == health.Missing) {
		w.away = p
	}
}

// fixFor 是「需要你的」里一头停住了的鲸鱼卡片上那颗按钮，就在这一页上做完。换模型是一张菜单，见 instead。
func (w *Window) fixFor(_ int64, p health.Problem) { w.fix(p) }

// instead 是一头鲸鱼选的模型用不了时那一行上的菜单，换哪个只有你能定，换了它自己接着做。
// 自己另选过的换它自己的，跟着设置走的换设置里给所有鲸鱼的那个：那个用不了，跟着它的都卡着。
func (w *Window) instead(whale int64) func(m *ui.Menu) {
	r := w.sv.Models
	r.Refresh()
	return func(m *ui.Menu) {
		if w.Roster.Peek(whale).Model == (models.Choice{}) {
			models.Instead(r, func() models.Choice { return r.List().Choice }, r.Choose)(m)
			return
		}
		models.Instead(r, func() models.Choice { return w.Roster.Peek(whale).Model },
			func(c models.Choice) error { return w.Roster.Pod.SetModel(whale, c) })(m)
	}
}

// haltedBy 是挡住这头停住了的鲸鱼的那个毛病。它自己说了被什么卡住的，不是应用的毛病，是 None。
func (w *Window) haltedBy(whale int64) health.Problem {
	if k := w.Roster.Find(whale); k.State != whales.Blocked || k.Doing != "" {
		return health.None
	}
	return w.ailing(whale)
}

// look 说你正看着这头鲸鱼，它的未读清零。窗口在后面时不算看过。
func (w *Window) look() {
	if id := w.at.Peek(); w.c.WindowActive().Peek() && news(w.Roster.Peek(id)) {
		w.see(id, nil)
	}
}

// see 说到这一刻为止，你在这头鲸鱼的对话里。
func (w *Window) see(id int64, missed func(whales.Missed)) {
	if w.Roster.Peek(id).ID != 0 && !w.gone.Peek()[id] {
		w.sv.Whales.Seen(id, missed)
	}
}

// arrive 说你来到眼前这条对话，不在时出了事就在你离开的那一处写一行。窗口在后面时不算来了。
func (w *Window) arrive() {
	if id := w.at.Peek(); w.c.WindowActive().Peek() {
		w.see(id, func(m whales.Missed) {
			w.c.Post(func() {
				if w.at.Peek() == id {
					w.threadOf(id).Miss(m)
				}
			})
		})
	}
}

// depart 说你离开了一条对话。
func (w *Window) depart(id int64) {
	if t := w.threads[id]; t != nil {
		t.Leave()
	}
	if w.c.WindowActive().Peek() {
		w.see(id, nil)
	}
}

// news 报告它有没有等着你看的东西。
func news(k whales.Whale) bool { return k.Unread > 0 || k.State == whales.Done }

// sidebar 是左栏：红绿灯那一行，搜索框，小鲸，「需要你的」、新目标两行，一行小标题「最近」，目标。
func (w *Window) sidebar() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.SidebarInset, theme.SM, theme.SidebarInset)).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(theme.BarHeight), s.Shrink(0))
		w.searchBox()
		whales.Home(w.Roster, w.at, w.actions())
		ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Margin(0, 0, theme.SM, 0)).Children(func() {
			w.tray()
			kit.Hinted(w.sideRow(kit.SymCompose, locales.SidebarNewWhale, func() bool { return false }, w.begin, nil), locales.SidebarNewWhale, ui.Cmd, ui.KeyN)
		})
		// 小标题和头像、行首的图标是同一条左边，和底下的组隔 SM，和右栏的标题一样。还没有目标时没有它
		ui.Show(func() bool { return len(w.Roster.Everyone()) > 1 }, func() {
			ui.Text(locales.SidebarRecents).Role(ui.RoleHeading).Style(theme.Section, theme.OneLine, s.Height(theme.Pt(theme.SectionRow)), s.Padding(0, theme.SidebarLead-theme.SidebarInset), s.Margin(0, 0, theme.SM, 0), s.Shrink(0))
		})
		whales.List(w.Roster, w.at, w.actions())
	})
}

// sideRow 是左栏顶上的一行：图标、名字，右端可以有个灰的数。选中时和鲸鱼那几行一样只是灰底。
func (w *Window) sideRow(icon string, name func() string, chosen func() bool, do func(), tail func()) ui.Element {
	plain := func() bool { return false } // 选中了也只是灰底，字和图标照旧
	b := ui.ButtonBase().Label(name).AccessSelected(chosen).OnClick(do).
		Style(s.Width(s.Fill), s.Height(theme.Pt(theme.TrayRow)), s.Padding(0, theme.SidebarLead-theme.SidebarInset), s.Gap(theme.SM), s.Radius(theme.RadiusRow), s.Shrink(0), s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Background(theme.Parked)
			}
			return s.Of() // 和鲸鱼那几行一样，鼠标停在上面不变色
		}))
	b.Children(func() {
		// 图标放进 SideGlyph 宽的格子，格子贴着头像的左边，几个图标宽窄不一，在格子里居中，看着一样大。
		// 字紧跟着图标，不去和鲸鱼的名字对齐，和 Mail、访达的左栏一样。
		sideGlyph(func() { kit.SideIcon(icon, plain) })
		ui.Text(name).Style(theme.Body, s.Grow(1), s.TextColor(theme.Label))
		if tail != nil {
			tail()
		}
	})
	return b
}

// searchBox 看着是搜索框，点开是 Cmd+K 那张面板。两边和选中那一行的灰底齐，放大镜的格子从头像那条左边起。
func (w *Window) searchBox() {
	b := ui.ButtonBase().Label(locales.SidebarSearch).OnClick(func() { w.jump.open.Set(true) }).
		Style(s.Width(s.Fill), s.Height(theme.Pt(theme.HeightLarge)), s.Margin(theme.XS, 0, theme.MD, 0), s.Padding(0, theme.SM, 0, theme.SidebarLead-theme.SidebarInset), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.Start), s.Shrink(0),
			s.Radius(theme.RadiusRound), s.Background(theme.Hover), s.Pressed(s.Background(theme.Fill)))
	kit.Hinted(b, locales.SidebarSearch, ui.Cmd, ui.KeyK).Children(func() {
		sideGlyph(func() { kit.Icon(kit.SymSearch, theme.IconSide, theme.Secondary) })
		ui.Text(locales.SidebarSearch).Style(theme.Body, s.TextColor(theme.Secondary))
	})
}

// sideGlyph 是左栏上面那几处图标的格子，放大镜和底下几行的图标在同一条竖线上。
func sideGlyph(fn func()) {
	ui.Box().Style(s.Width(theme.SideGlyph), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(fn)
}

// tray 是「需要你的」的入口，数是全部鲸鱼加起来的，被卡住的也算。
func (w *Window) tray() {
	n := ui.NewMemo(w.inbox.Count)
	plain := func() bool { return false }
	w.sideRow(kit.Inbox, locales.SidebarInbox, func() bool { return w.at.Get() == inbox }, func() { w.Go(inbox) }, func() {
		ui.Show(func() bool { return n.Get() > 0 }, func() { kit.Tally(func() string { return kit.Count1(n.Get()) }, plain) })
	}).Label(func() string { return locales.SidebarInboxCount(n.Get()) })
}

// dropTo 是拖进来的文件放进哪条对话的输入框，nil 是这会儿不接。
func (w *Window) dropTo() *chat.Thread {
	if t := ui.Untrack(w.aside); t != nil {
		return t
	}
	if !ui.Untrack(w.canWrite) {
		return nil
	}
	return w.thread()
}

// dropSays 是拖着文件经过时说放开会怎样。
func (w *Window) dropSays() string {
	if t := w.aside(); t != nil {
		return kit.Named(locales.WindowDrop, w.Roster.Find(t.Whale).Name)
	}
	return kit.Named(locales.WindowDrop, w.Roster.Find(w.whale.Get()).Name)
}

// center 是对话或「需要你的」，在两边栏之间那块地方的正中。顶上淡出去一截，工具栏盖在那里。
func (w *Window) center() {
	box := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative))
	w.catches(box, w.dropTo, w.dropSays, func() {
		body := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(w.pushed).AccessHidden(w.pushed)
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
					kit.Blank(kit.SymDelete, locales.WindowDeleting(w.Roster.Peek(p.at).Name), locales.WindowDeletingDetail(), nil)
				default:
					w.talk(w.threadOf(p.at))
				}
			})
		})
		kit.Edge(func() float32 { return theme.BarHeight + w.searching() }, false)
		ui.Show(func() bool { return w.searching() > 0 }, w.findBar)
	})
}

type page struct {
	at               int64
	blocked, leaving bool
}

// talk 是一头鲸鱼的对话和输入区。
func (w *Window) talk(t *chat.Thread) {
	hint := func() string { return kit.Named(locales.ChatHint, w.Roster.Find(t.Whale).Name) }
	empty := w.hello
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
				ui.Show(func() bool { return w.Roster.Find(t.Whale).Main }, func() { // 小鲸的窗口是汇总处
					w.inbox.Digest(w.cards.Get, func(id int64) { w.sv.Whales.Seen(id, nil) })
				})
				w.stopped(t.Whale)
				w.trouble(t.Whale)
				chat.Composer(t, w.Peek, hint, chat.Adds{Files: func() { w.attachPicked(t) }, Folder: func() { w.attachFolder(t) }, CanFolder: w.PickFolder != nil}, w.takeKey)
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

// trouble 是出了事的那一行，好了就收走。对话和「需要你的」底下都有，一头鲸鱼都没有时也看得到。
func (w *Window) trouble(whale int64) {
	ui.DynamicOn(func() health.Problem { return w.ailing(whale) }, func(p health.Problem) {
		switch {
		case p == health.ModelGone && whale != 0:
			health.Choose(p, w.instead(whale))
		case p != health.None:
			health.Banner(p, func() { w.fix(p) })
		}
	})
}

// ailing 是在一头鲸鱼的对话里要说的问题，「需要你的」是 0。只关一头鲸鱼的，只在它那里说。
// 「需要你的」里停住了的鲸鱼卡片上已经带着它的，底下不再说一遍。
func (w *Window) ailing(whale int64) health.Problem {
	p := w.sick.Get()
	blocked := func(k whales.Whale) bool { return k.State == whales.Blocked }
	switch {
	case p == health.NoSearch && w.unsearched.Get():
		return health.None
	case p.Alone():
		if slices.ContainsFunc(w.Roster.All.Get(), blocked) && !blocked(w.Roster.Find(whale)) {
			return health.None
		}
	}
	if whale == 0 && health.Next(p) != "" && slices.ContainsFunc(w.Roster.All.Get(), func(k whales.Whale) bool {
		return blocked(k) && k.Waiting == 0 && k.Doing == "" && w.Roster.Wants(k)
	}) {
		return health.None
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

// attachFolder 打开系统的选文件夹窗口，选中的挂到这个目标上。空白页上的先放进输入区，目标建好时一起挂上。
func (w *Window) attachFolder(t *chat.Thread) {
	if w.PickFolder == nil {
		return
	}
	go func() {
		dir := w.PickFolder()
		w.c.Post(func() {
			if dir != "" {
				w.dropped(t, []string{dir})
			}
		})
	}()
}

// dropped 收下拖到输入区上的：文件进输入区，文件夹挂到这个目标上。
func (w *Window) dropped(t *chat.Thread, paths []string) {
	var files []string
	for _, p := range paths {
		// 应用自己的文件夹交给 attach，它和拖进来的别的文件一起说「加不进来」
		if info, err := os.Stat(p); err == nil && info.IsDir() && !w.sv.Conversations.Private(p) {
			w.hang(t.Whale, p)
			continue
		}
		files = append(files, p)
	}
	w.attach(t, files)
}

// take 是拖到「需要你的」里一张卡片上、要交给 whale 的，和拖到它的对话上一样分：文件夹挂到目标上，
// 应用自己的、读不了的说一声，给回剩下的文件。
func (w *Window) take(whale int64, paths []string) (files []string) {
	refused := 0
	for _, p := range paths {
		switch info, err := os.Stat(p); {
		case err != nil || w.sv.Conversations.Private(p):
			refused++
		case info.IsDir():
			w.hang(whale, p)
		default:
			files = append(files, p)
		}
	}
	if refused > 0 {
		w.Tell(locales.WindowDropRefused(refused), locales.WindowDropRefusedDetail())
	}
	return files
}

// hang 把一个文件夹挂到一头鲸鱼的目标上，说一声，能撤销。早就挂着的什么都不做。
func (w *Window) hang(whale int64, dir string) {
	name := filepath.Base(dir)
	for _, f := range w.sv.Folders.Folders() {
		if f.Path == dir && slices.Contains(f.Whales, whale) {
			return
		}
	}
	if err := w.sv.Folders.Add(whale, dir); err != nil {
		kit.Tell(locales.FoldersNotAdded(name), err)
		return
	}
	w.c.ToastAction(locales.ChatFolderHung(name), locales.CommonUndo(), func() {
		kit.Tell(locales.FoldersNotRemoved(), w.sv.Folders.Drop(whale, dir))
	})
}

func (w *Window) attach(t *chat.Thread, files []string) {
	if len(files) == 0 {
		return
	}
	if t.Beside() { // 放进输入区的，让你看得见
		w.unfill()
	} else {
		w.leavePage()
	}
	if n := t.Attach(files...); n > 0 {
		w.Tell(locales.WindowDropRefused(n), locales.WindowDropRefusedDetail())
	}
}

// bar 是对话顶上的工具栏，和窗口标题栏是同一条。中间是你在跟谁说话的胶囊，它只是标题，
// 停在对话此刻的中线上，和右栏一起走。右端的按钮钉在窗口右上角，见 corner。
func (w *Window) bar(left, right *panel) {
	bar := w.c.TitleBar()
	lead := func() float32 { // 左栏一收，红绿灯和它旁边的按钮就落在这一排上，给它们让开
		return max(theme.SM+bar.Get().Left+theme.Tool+theme.SM-left.room(), theme.SM)
	}
	tail := func() float32 { // 右栏一收，角上那一排就落在这一排上，给它们让开
		return max(w.nook()+theme.SM-right.room(), theme.SM)
	}
	// 胶囊最宽到哪：两边留得一样多，它才在正中，里面的话写不下就截断。
	most := func() float32 {
		return w.c.Size().Get().Width - left.room() - right.room() - 2*max(lead(), tail())
	}
	// 两边分到一样宽，胶囊就落在正中。哪边放不下了，才把胶囊往另一边挤。
	side := func(inset func() s.Attr) {
		// 让位的留白放在里面一层：留白不参与平分，不然两边留得不一样多，胶囊就偏了。
		ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Dynamic(inset))
		})
	}
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.ZIndex(1), s.Top(0), s.Right(0), s.Height(theme.BarHeight), s.Align(s.Center), s.Dynamic(func() s.Attr {
		return s.Of(s.Left(left.room()), s.PaddingRight(right.room()))
	})).Children(func() {
		side(func() s.Attr { return s.PaddingLeft(lead()) })
		ui.Show(func() bool { return !w.sick.Get().Blocking() && !w.pushed() }, func() { w.capsule(most) })
		side(func() s.Attr { return s.PaddingRight(tail()) })
	})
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
	ui.Row().Style(s.Position(s.Absolute), s.ZIndex(5), s.Top(0), s.Height(theme.BarHeight), s.Align(s.Center), kit.Recede(), s.Dynamic(func() s.Attr {
		return s.Left(theme.SM + bar.Get().Left)
	})).Hidden(w.fills).Children(func() {
		b := kit.ToolButton(kit.SymLeft, "", w.toggleLeft).Label(verb).Expanded(left.open)
		kit.Hinted(b, verb, ui.Cmd|ui.Alt, ui.KeyS)
	})
}

// corner 是钉在窗口右上角的一排：有新版时的「更新」，和开关右栏的按钮，跟左边的 folder 对称。
// 栏滑进滑出它都不动，连点两下点的是同一处。没有右栏的地方（「需要你的」、空白页）只剩「更新」。
// 推进来的一页盖着右栏时整排让开，那一页的右上角是它自己的按钮。
func (w *Window) corner(left, right *panel) {
	verb := func() string {
		if right.open.Get() {
			return locales.MenuHideInspector()
		}
		return locales.MenuShowInspector()
	}
	row := ui.Row().Style(s.Position(s.Absolute), s.ZIndex(5), s.Top(0), s.Right(theme.SM), s.Height(theme.BarHeight), s.Gap(theme.SM), s.Align(s.Center)).Hidden(w.pushed)
	row.Children(func() {
		w.updates.Pill(func() bool { // 按右栏开着算，字才不会在它滑到一半时冒出来
			kept := float32(0)
			if w.hasMore() && right.fits() {
				kept = right.width()
			}
			return w.c.Size().Get().Width-left.room()-kept >= theme.Column
		})
		ui.Show(w.hasMore, func() {
			ui.Row().Style(kit.Recede()).Children(func() {
				b := kit.ToolButton(kit.SymInfo, "", w.toggleRight).Label(verb).Expanded(right.open)
				kit.Hinted(b, verb, ui.Cmd|ui.Alt, ui.KeyI)
			})
		})
	})
	size := row.Size()
	w.nook = func() float32 {
		if v := size.Get().Width; v > 0 {
			return v + theme.SM
		}
		return 0
	}
}

// capsule 是工具栏正中的胶囊：头像、名字、它此刻在做什么。它是标题，有等你的事时点它过去。
// most 是它最宽到哪。
func (w *Window) capsule(most func() float32) {
	shape := func() ui.Element {
		return kit.Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.Capsule), s.Padding(0, theme.MD, 0, theme.CapsuleIn), s.Align(s.Center), s.Shrink(1), s.MinWidth(0), s.MaxWidth(func() s.Length { return s.Px(most()) }))
	}
	inside := func(fill func()) {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MinWidth(0), kit.Recede()).Children(fill)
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
	type stand struct{ inbox, whale bool }
	ui.Row().Style(s.Shrink(1), s.MinWidth(0)).Children(func() {
		ui.DynamicOn(func() stand { return stand{w.at.Get() == inbox, w.at.Get() > 0} }, func(at stand) {
			switch {
			case at.inbox:
				shape().Children(func() {
					inside(func() {
						ui.Box().Style(s.Size(theme.FaceSmall), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Icon(kit.Inbox, theme.IconRow, theme.Label) })
						ui.Text(locales.SidebarInbox).Style(theme.Headline, theme.OneLine).Role(ui.RoleHeading)
					})
				})
			case at.whale:
				shape().Role(ui.RoleHeading).Label(func() string { return kit.Say(k().Name, w.doing(k())) }).Children(func() {
					who()
					// 有等你的事，或者它在用电脑、用浏览器，整颗胶囊才点得动。没有的时候它和标题栏一样，按住拖得动窗口。
					ui.Show(func() bool { return w.need(k().ID) != "" || k().Hands != "" }, func() {
						ui.ButtonBase().Label(func() string { return cmp.Or(w.need(k().ID), locales.ComputerWatch()) }).OnClick(func() {
							if ui.Untrack(func() bool { return w.need(k().ID) != "" }) {
								w.toWaiting()
								return
							}
							w.toHands()
						}).
							Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Radius(theme.RadiusRound),
								s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
					})
				})
			} // 空白页上还没有谁
		})
	})
}

// toWaiting 去胶囊那句话说的那件事。
func (w *Window) toWaiting() {
	if it, ok := w.oldest(w.whale.Peek()); ok {
		w.settleAt(it)
	}
}

// toHands 让右栏露出它在用电脑、用浏览器的那一组。推进来的那一页让开。
func (w *Window) toHands() {
	if !ui.Untrack(w.sides[1].open.Get) {
		w.toggleRight()
	}
	w.leaf.want.Set(leaf{})
	if w.about != nil {
		w.about.ScrollTo(0, 0)
	}
}

// settleAt 去定一件事的地方。支线里的事也在目标的对话里定：它那一行底下摆着同样的卡片，
// 中断了的、停不掉的那一行上就有按钮，所以停在那一行，不推进来支线那一页。
func (w *Window) settleAt(it pending.Item) { w.show(it.Whale, it.Entry) }

// due 报告一件要你定的事是不是还在等，settle 去定它。halts 和 settleTask 是同样的两样，给停在半路的支线。
func (w *Window) due(ask int64) bool { return itemOf(w.items.Get(), pending.Key{Ask: ask}) >= 0 }

func (w *Window) settle(ask int64) { w.settleKey(pending.Key{Ask: ask}) }

func (w *Window) halts(task int64) bool { return itemOf(w.items.Get(), pending.Key{Task: task}) >= 0 }

func (w *Window) settleTask(task int64) { w.settleKey(pending.Key{Task: task}) }

func (w *Window) settleKey(k pending.Key) {
	if all := w.items.Peek(); itemOf(all, k) >= 0 {
		w.settleAt(all[itemOf(all, k)])
	}
}

// itemOf 是一件要你定的事在 all 里的第几个，没有就是 -1。
func itemOf(all []pending.Item, k pending.Key) int {
	return slices.IndexFunc(all, func(it pending.Item) bool { return it.Key() == k })
}

// doing 是胶囊里名字后面那句，和左栏写的是同一句。闲着又没事找你的，就只有名字。
func (w *Window) doing(k whales.Whale) string {
	if k.Archived {
		return locales.SidebarArchived()
	}
	if k.State == whales.Idle && k.Hands == "" && k.PutOff == 0 && w.need(k.ID) == "" && w.doubt(k) == "" {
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
	if ui.Untrack(w.sides[0].open.Get) {
		w.left.Set(false)
		w.squeezed.Set(squeeze{})
		return
	}
	w.reveal(0)
	w.left.Set(true)
}

// toggleRight 开关右栏。推进来一页的时候，收起的是整栏，再开就是详情。
func (w *Window) toggleRight() {
	if ui.Untrack(w.sides[1].open.Get) {
		w.fold()
		w.squeezed.Set(squeeze{})
		return
	}
	w.reveal(1)
	w.right.Set(true)
}

// fold 收起整个右栏。
func (w *Window) fold() {
	inside := ui.Untrack(w.within)
	w.leaf.want.Set(leaf{})
	w.right.Set(false)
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

// Take 收下从 Dock、「打开方式」和访达右键菜单送来的文件，放进眼前的输入区，等你说话。停在「需要你的」时，回到上次那头鲸鱼那里再放。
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
	whales.EditDialog(w.editing, w.Roster)
	kit.Dialog(w.asking, theme.SheetWidth, w.farewell)
	w.chores.Dialogs()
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
