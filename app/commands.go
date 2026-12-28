package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Command 是一个命令。菜单、快捷键和 Cmd+K 都从同一张表来，不会各说各的。
type Command struct {
	ID string
	// Title 是它此刻的名字，会跟着语言变，有的还跟着界面变。
	Title func() string
	Icon  string
	Key   ui.KeyShortcut
	// Ready 报告这会儿能不能做，nil 是一直能。不能做的在菜单里置灰。
	Ready func() bool
	// On 是开关类命令现在开着没有，nil 是不是开关。
	On func() bool
	Do func()
	// Face 是它在菜单里的头像，nil 就用 Icon。
	Face func() whales.Look
	// Shown 报告它这会儿在不在菜单里，nil 是一直在。藏着的菜单项不认快捷键，这一张表也不替它绑：
	// 画廊的键由画廊自己接。
	Shown func() bool
}

func key(m ui.Modifiers, k ui.Key) ui.KeyShortcut { return ui.KeyShortcut{Mods: m, Key: k} }

// menuID 是菜单栏上的一个菜单。
type menuID uint8

const (
	menuApp menuID = iota
	menuWhale
	menuChat
	menuView
	menuGallery
	menuGo
	menuWindow
	menuHelp
)

// Group 是一个菜单里的命令，Commands 之间空的一项是分隔线。Shown 不是 nil 时，整个菜单只在这时候出现。
type Group struct {
	id       menuID
	Title    func() string
	Commands []Command
	Shown    func() bool
}

// Commands 是主窗口的全部命令，按菜单分好。
func (w *Window) Commands() []Group {
	current := func() whales.Whale { return w.Roster.Find(w.whale.Get()) }
	t := w.talking
	waiting := func() bool { return w.at.Get() == inbox && !w.sick.Get().Blocking() }
	undecided := func() bool {
		// 键盘在别的窗口，或者在就地改名字的那张卡片里，这两个键归那里。
		if !w.c.WindowActive().Get() || w.Roster.Amending.Get() {
			return false
		}
		if w.pushed() || w.jump.open.Get() || w.editing.Open.Get() || w.asking.Get() || w.tidied.Get() || w.chores.Asking() || w.drafts.Asking() {
			return false
		}
		if waiting() {
			return w.inbox.Decides()
		}
		// 正在哪里打字，Cmd+Delete 就是删到那里的行首，不能顺手替你拒绝一件事。
		return w.hasTalk() && t().Text.Get() == "" && !w.find.open.Get() && t().Waiting() != 0
	}
	// 批准了就收不回来的，快捷键批不动。连着按过来的人还没看清就批掉了，这种后悔不了。
	approving := func() bool {
		if waiting() {
			return undecided() && w.inbox.Approves()
		}
		return undecided() && !t().Due().Final()
	}
	decide := func(yes bool) func() {
		return func() {
			if w.at.Peek() == inbox {
				kit.Tell(locales.CommonFailed(), w.inbox.Decide(yes))
				return
			}
			now := ui.Untrack(t)
			id := ui.Untrack(now.Waiting)
			if !now.InSight(id) { // 看不见的事不能凭一个快捷键定，先带你过去
				now.Ask(id)
				return
			}
			desk := deciding{w.drafts, w}
			do := desk.Deny
			if yes {
				do = desk.Approve
			}
			kit.Tell(locales.CommonFailed(), do(id))
		}
	}
	side := func(i int, show, hide func() string) func() string {
		return func() string {
			if w.sides[i] != nil && w.sides[i].open.Get() {
				return hide()
			}
			return show()
		}
	}
	move := func(step int) Command {
		return Command{Ready: func() bool { return w.hasTalk() && w.Roster.CanMove(w.whale.Get(), step) }, Do: func() { w.Roster.Move(w.whale.Peek(), step) }}
	}
	up, down := move(-1), move(1)
	up.ID, up.Icon, up.Title, up.Key = "up", kit.SymUp, locales.MenuMoveUp, key(ui.Cmd|ui.Alt, ui.KeyUp)
	down.ID, down.Icon, down.Title, down.Key = "down", kit.SymDown, locales.MenuMoveDown, key(ui.Cmd|ui.Alt, ui.KeyDown)
	return w.modal([]Group{
		{id: menuApp, Title: func() string { return "MyWhale" }, Commands: []Command{
			{ID: "update", Icon: kit.SymUpdate, Title: locales.MenuCheckUpdates, Ready: w.updates.CanCheck, Do: w.updates.Check},
			{ID: "settings", Icon: kit.SymSettings, Title: locales.MenuSettings, Key: key(ui.Cmd, ui.KeyComma), Ready: func() bool { return w.Settings != nil }, Do: func() { w.Settings("") }},
		}},
		{id: menuWhale, Title: locales.MenuWhale, Commands: []Command{
			{ID: "new", Icon: kit.SymCompose, Title: locales.MenuNewWhale, Key: key(ui.Cmd, ui.KeyN), Do: w.begin},
			{},
			{ID: "rename", Icon: kit.SymEdit, Title: locales.MenuEditWhale, Ready: w.hasTalk, Do: func() { w.editing.Edit(w.Roster.Peek(w.whale.Peek())) }},
			{ID: "pin", Icon: kit.SymPin, Title: locales.MenuPin, Ready: func() bool { return w.hasTalk() && !current().Main && !current().Archived }, On: func() bool { return current().Pinned }, Do: func() {
				k := w.Roster.Peek(w.whale.Peek())
				kit.Tell(locales.CommonNotChanged(), w.sv.Whales.SetPinned(k.ID, !k.Pinned))
			}},
			up,
			down,
			{},
			{ID: "routine", Icon: kit.Routine, Title: locales.MenuNewRoutine, Ready: w.hasTalk, Do: func() { w.chores.New(w.whale.Peek()) }},
			{ID: "files", Icon: kit.Artifact, Title: locales.MenuAllFiles, Ready: func() bool { return w.hasTalk() && len(w.made.Get()) > 0 }, Do: func() { w.turn(leaf{kind: filesLeaf}) }},
			{},
			{ID: "archive-done", Icon: kit.SymFinish, Title: locales.MenuArchiveDone, Ready: func() bool { return w.hasTalk() && current().Doable() }, Do: func() {
				w.archive(w.Roster.Peek(w.whale.Peek()), true)
			}},
			{ID: "archive", Icon: kit.SymArchive, Title: func() string {
				if current().Archived {
					return locales.MenuUnarchive()
				}
				return locales.MenuArchive()
			}, Key: key(ui.Cmd|ui.Ctrl, ui.KeyA), Ready: func() bool { return w.hasTalk() && !current().Main }, Do: func() {
				if k := w.Roster.Peek(w.whale.Peek()); k.Archived {
					w.unarchive(k)
				} else {
					w.archive(k, false)
				}
			}},
			{ID: "delete", Icon: kit.SymDelete, Title: locales.MenuDeleteWhale, Ready: func() bool { return w.hasTalk() && !current().Main }, Do: func() { w.askDelete(w.Roster.Peek(w.whale.Peek())) }},
		}},
		{id: menuChat, Title: locales.MenuChat, Commands: []Command{
			{ID: "stop", Icon: kit.SymStop, Title: locales.MenuStop, Key: key(ui.Cmd, ui.KeyPeriod), Ready: func() bool { return w.hasTalk() && t().Pace.Get() == chat.Busy }, Do: func() { ui.Untrack(t).Stop() }},
			{ID: "amend", Icon: kit.SymUndo, Title: locales.MenuEditLast, Ready: func() bool { return w.hasTalk() && !t().Empty() }, Do: func() { w.Pages.Leave(); ui.Untrack(t).Amend() }},
			{ID: "learn", Icon: kit.Skill, Title: locales.MenuLearnLatest, Ready: func() bool { return w.hasTalk() && t().Newest(told) != 0 }, Do: func() {
				now := ui.Untrack(t)
				w.learn(now, ui.Untrack(func() int64 { return now.Newest(told) }))
			}},
			{ID: "attach", Icon: kit.SymAttach, Title: locales.MenuAttach, Key: key(ui.Cmd|ui.Shift, ui.KeyA), Ready: func() bool { return w.canWrite() && w.PickFiles != nil }, Do: func() { w.attachPicked(w.writing()) }},
			{ID: "peek", Icon: kit.SymLook, Title: locales.MenuPeek, Key: key(ui.Cmd, ui.KeyY), Ready: func() bool { return w.hasTalk() && w.Peek.Ready() && len(w.made.Get()) > 0 }, Do: func() { w.Peek.Latest(artifacts.Looks(w.made.Peek())) }},
			{},
			{ID: "approve", Icon: kit.SymApprove, Title: locales.MenuApprove, Key: key(ui.Cmd, ui.KeyEnter), Ready: approving, Do: decide(true)},
			{ID: "deny", Icon: kit.SymClose, Title: locales.MenuDeny, Key: key(ui.Cmd, ui.KeyBackspace), Ready: undecided, Do: decide(false)},
			{},
			{ID: "find", Icon: kit.SymSearch, Title: w.zooms(locales.MenuFindInFile, w.findName), Key: key(ui.Cmd, ui.KeyF), Ready: w.findReady, Do: func() {
				if ui.Untrack(w.galleryOpen) {
					w.Gallery.Search()
					return
				}
				if w.Pages.Search() {
					return
				}
				w.startFind()
			}},
			{ID: "find-next", Icon: kit.SymBelow, Title: locales.MenuFindNext, Key: key(ui.Cmd, ui.KeyG), Ready: w.finding, Do: w.findOn(1)},
			{ID: "find-previous", Icon: kit.SymAbove, Title: locales.MenuFindPrevious, Key: key(ui.Cmd|ui.Shift, ui.KeyG), Ready: w.finding, Do: w.findOn(-1)},
			{ID: "latest", Icon: kit.SymLatest, Title: locales.MenuLatest, Key: key(ui.Cmd, ui.KeyDown), Ready: w.hasTalk, Do: func() { w.Pages.Leave(); ui.Untrack(t).ToLatest() }},
			{},
			{ID: "tidies", Icon: kit.SymHistory, Title: locales.MenuTidyHistory, Ready: w.hasTalk, Do: func() { w.tidied.Set(true) }},
		}},
		{id: menuView, Title: locales.MenuView, Commands: []Command{
			{ID: "left", Icon: kit.SymLeft, Title: side(0, locales.MenuShowSidebar, locales.MenuHideSidebar), Key: key(ui.Cmd|ui.Alt, ui.KeyS), Do: w.toggleLeft},
			{ID: "right", Icon: kit.SymInfo, Title: side(1, locales.MenuShowInspector, locales.MenuHideInspector), Key: key(ui.Cmd|ui.Alt, ui.KeyI), Ready: w.hasMore, Do: w.toggleRight},
			{},
			{ID: "bigger", Icon: kit.SymBigger, Title: w.zooms(locales.MenuZoomIn, locales.MenuBigger), Key: key(ui.Cmd, ui.KeyEqual), Ready: w.zoomReady(func() bool { return w.Text.Get() < theme.TextSizes[len(theme.TextSizes)-1] }), Do: w.zoom(1, func() { w.resize(1) })},
			{ID: "smaller", Icon: kit.SymSmaller, Title: w.zooms(locales.MenuZoomOut, locales.MenuSmaller), Key: key(ui.Cmd, ui.KeyMinus), Ready: w.zoomReady(func() bool { return w.Text.Get() > theme.TextSizes[0] }), Do: w.zoom(-1, func() { w.resize(-1) })},
			{ID: "standard", Icon: kit.SymStandard, Title: w.zooms(locales.MenuZoomFit, locales.MenuStandardSize), Key: key(ui.Cmd, ui.Key0), Ready: w.zoomReady(func() bool { return w.Text.Get() != theme.SizeBody }), Do: w.zoom(0, func() { w.Text.Set(theme.SizeBody) })},
		}},
		w.galleryMenu(),
		{id: menuGo, Title: locales.MenuGo, Commands: w.places()},
		{id: menuWindow, Commands: []Command{ // 菜单的名字和别的几项是系统的
			{ID: "skills", Icon: kit.Skill, Title: locales.MenuSkills, Ready: func() bool { return w.Skills != nil }, Do: func() { w.Skills(skills.At{}) }},
			{ID: "connectors", Icon: kit.Plug, Title: locales.MenuConnectors, Ready: func() bool { return w.Connectors != nil }, Do: func() { w.Connectors(connectors.At{}) }},
		}},
		{id: menuHelp, Commands: []Command{
			{ID: "credits", Icon: kit.SymText, Title: locales.MenuAcknowledgements, Ready: func() bool { return w.Credits != nil }, Do: func() { kit.Tell(locales.CommonNotOpened(), w.Credits()) }},
		}},
	})
}

// galleryMenu 是推进来的一页开着时才出现的那个菜单：画廊的每个键和只在悬停时出现的动作都在这里，
// 网页头上的按钮也在。没有画廊的时候，只有网页的那几样。
func (w *Window) galleryMenu() Group {
	g, shown := w.Gallery, w.pushed
	path := func() string { return ui.Untrack(w.path) }
	open := func(do func(string) error) func() {
		return func() { kit.Tell(locales.CommonNotOpened(), do(path())) }
	}
	// one 是画廊开着问画廊，不然问网页。
	one := func(ofGallery, ofPage func() bool) func() bool {
		return func() bool {
			if w.galleryOpen() {
				return ofGallery()
			}
			return ofPage()
		}
	}
	do := func(ofGallery, ofPage func()) func() {
		return func() {
			if ui.Untrack(w.galleryOpen) {
				ofGallery()
			} else {
				ofPage()
			}
		}
	}
	source := func() string {
		switch {
		case w.Pages.CanReload() && w.sources(): // 是网页
			return locales.FilesShowPage()
		case w.Pages.CanReload():
			return locales.FilesSource()
		case w.sources():
			return locales.MenuShowRendered()
		}
		return locales.MenuShowSource()
	}
	fill := func() string {
		if w.fills() {
			return locales.FilesUnfill()
		}
		return locales.FilesFill()
	}
	page := []Command{
		{ID: "page-reload", Icon: kit.SymRetry, Title: locales.FilesReload, Shown: shown, Ready: w.Pages.CanReload, Do: w.Pages.Reload},
		{ID: "page-fill", Icon: kit.SymFill, Title: fill, Shown: shown, Ready: one(func() bool { return g.CanFill() }, w.Pages.Showing), Do: do(func() { g.ToggleFill() }, w.Pages.ToggleFill)},
	}
	ways := []Command{
		{},
		{ID: "gallery-point", Icon: kit.SymPoint, Title: locales.PointHere, Shown: shown, Ready: one(func() bool { return g.Chosen() }, w.Pages.Chosen), Do: do(func() { g.Point() }, w.Pages.Point)},
		{ID: "gallery-open", Icon: kit.SymOpen, Title: locales.FilesOpen, Shown: shown, Ready: func() bool { return w.Peek.Open != nil }, Do: open(func(p string) error { return w.Peek.Open(p) })},
		{ID: "gallery-reveal", Icon: kit.SymFolder, Title: locales.FilesReveal, Shown: shown, Ready: func() bool { return w.Peek.Reveal != nil }, Do: open(func(p string) error { return w.Peek.Reveal(p) })},
		{ID: "gallery-copy", Icon: kit.SymCopyPath, Title: locales.FilesCopyPath, Shown: shown, Do: func() { w.c.WriteClipboard(path()) }},
		{},
		{ID: "gallery-close", Icon: kit.SymClose, Title: locales.MenuGalleryClose, Key: key(0, ui.KeyEscape), Shown: shown, Do: func() { w.leavePage() }},
	}
	if g == nil {
		all := append([]Command{{ID: "gallery-source", Icon: kit.SymCode, Title: source, Key: key(ui.Cmd, ui.KeySlash), Shown: shown, Ready: w.Pages.CanSource, Do: w.Pages.ToggleSource}}, page...)
		return Group{id: menuGallery, Title: locales.MenuGallery, Shown: shown, Commands: append(all, ways...)}
	}
	strip := func() string {
		if g.Strip() {
			return locales.MenuHideStrip()
		}
		return locales.MenuShowStrip()
	}
	all := []Command{
		{ID: "gallery-previous", Icon: kit.SymBack, Title: locales.MenuGalleryPrevious, Key: key(0, ui.KeyLeft), Shown: shown, Ready: func() bool { return g.CanTurn(-1) }, Do: func() { g.Turn(-1) }},
		{ID: "gallery-next", Icon: kit.SymNext, Title: locales.MenuGalleryNext, Key: key(0, ui.KeyRight), Shown: shown, Ready: func() bool { return g.CanTurn(1) }, Do: func() { g.Turn(1) }},
		{},
		{ID: "gallery-strip", Icon: kit.SymStrip, Title: strip, Key: key(ui.Alt, ui.KeyS), Shown: shown, Do: g.ToggleStrip},
		{ID: "gallery-mark", Icon: kit.SymRegion, Title: locales.PointMark, Shown: shown, Ready: g.CanMark, On: g.Marking, Do: g.ToggleMarking},
		{ID: "gallery-actual", Icon: kit.SymActual, Title: locales.MenuActualSize, Key: key(0, ui.KeyZ), Shown: shown, Ready: g.Zoomable, Do: g.ActualSize},
		{ID: "gallery-play", Icon: kit.SymPlayPause, Title: locales.MenuPlayPause, Key: key(ui.Alt, ui.KeySpace), Shown: shown, Ready: g.CanPlay, Do: g.PlayPause},
		{ID: "gallery-source", Icon: kit.SymCode, Title: source, Key: key(ui.Cmd, ui.KeySlash), Shown: shown, Ready: g.CanSource, Do: g.ToggleSource},
		{ID: "gallery-wrap", Icon: kit.SymWrap, Title: locales.MenuWrapLines, Shown: shown, Ready: g.CanWrap, On: g.Wraps, Do: g.ToggleWrap},
		{ID: "gallery-squares", Icon: kit.SymSquares, Title: locales.MenuDarkChecker, Shown: shown, Ready: g.Clear, On: g.DarkSquares, Do: g.ToggleSquares},
	}
	all = append(all, page...)
	all = append(all,
		Command{ID: "gallery-overview", Icon: kit.SymOverview, Title: locales.MenuOverview, Key: key(ui.Alt|ui.Cmd, ui.Key6), Shown: shown, On: g.Overview, Do: g.ToggleOverview},
		Command{ID: "gallery-info", Icon: kit.SymInfo, Title: locales.MenuGalleryInfo, Key: key(ui.Cmd, ui.KeyI), Shown: shown, On: g.ShowsInfo, Do: g.ToggleInfo})
	return Group{id: menuGallery, Title: locales.MenuGallery, Shown: shown, Commands: append(all, ways...)}
}

// sources 报告推进来的一页这会儿显示着源码没有。
func (w *Window) sources() bool { return w.Gallery != nil && w.Gallery.Source() || w.Pages.Source() }

// findName 是没开画廊时 ⌘F 叫什么。
func (w *Window) findName() string {
	if w.Pages.Source() {
		return locales.MenuFindInFile()
	}
	return locales.MenuFind()
}

// 画廊开着时，⌘+ ⌘- ⌘0 缩放画廊里的图片，菜单项的名字跟着换：zooms 给名字，zoomReady 给能不能做，zoom 去做。
func (w *Window) zooms(picture, text func() string) func() string {
	return func() string {
		if w.galleryOpen() {
			return picture()
		}
		return text()
	}
}

func (w *Window) zoomReady(text func() bool) func() bool {
	return func() bool {
		if w.galleryOpen() {
			return w.Gallery.Zoomable()
		}
		return text()
	}
}

func (w *Window) zoom(way int, text func()) func() {
	return func() {
		if ui.Untrack(w.galleryOpen) {
			w.Gallery.Zoom(way)
			return
		}
		text()
	}
}

// findReady 是 ⌘F 能不能做：画廊开着时看翻到的文件能不能在里面找，关着时看有没有对话。
func (w *Window) findReady() bool {
	if w.galleryOpen() {
		return w.Gallery.CanSearch()
	}
	return w.hasTalk()
}

// finding 是 ⌘G 能不能做：查找条开着才有下一处。
func (w *Window) finding() bool {
	if w.galleryOpen() {
		return w.Gallery.Finds()
	}
	return w.searching() > 0 && len(w.hits()) > 0
}

// findOn 走到下一处或上一处，在画廊里就是在那个文件里。
func (w *Window) findOn(way int) func() {
	return func() {
		if ui.Untrack(w.galleryOpen) {
			w.Gallery.FindStep(way)
			return
		}
		w.findStep(way)
	}
}

// modal 让画廊开着时像一层模态：会换掉底下对话的命令先关画廊再做。批准、拒绝在 undecided 里就不让做。
func (w *Window) modal(groups []Group) []Group {
	g := w.Gallery
	if g == nil {
		return groups
	}
	under := map[string]bool{"new": true, "rename": true, "routine": true, "files": true, "archive": true, "delete": true,
		"amend": true, "learn": true, "latest": true, "tidies": true, "jump": true, "inbox": true}
	for i := range groups {
		for j := range groups[i].Commands {
			c := &groups[i].Commands[j]
			if do := c.Do; under[c.ID] || strings.HasPrefix(c.ID, "whale-") {
				c.Do = func() {
					g.Hide()
					do()
				}
			}
		}
	}
	return groups
}

// digitKeys 是 1 到 9，按次序数前九个。
var digitKeys = [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

// places 是能去的地方：搜索、待处理、前九头鲸鱼。
func (w *Window) places() []Command {
	out := []Command{
		{ID: "jump", Icon: kit.SymSearch, Title: locales.MenuJump, Key: key(ui.Cmd, ui.KeyK), Do: func() { w.jump.open.Set(true) }},
		{},
		{ID: "inbox", Icon: kit.Inbox, Title: locales.MenuInbox, Key: key(ui.Cmd|ui.Shift, ui.KeyI), Do: func() { w.Go(inbox) }},
	}
	for i, k := range digitKeys {
		out = append(out, Command{ID: fmt.Sprintf("whale-%d", i+1), Icon: kit.Whale, Key: key(ui.Cmd, k),
			Ready: func() bool { return i < len(w.Roster.All.Get()) },
			Title: func() string {
				if all := w.Roster.All.Get(); i < len(all) {
					return all[i].Name
				}
				return locales.MenuNthWhale(i + 1)
			},
			Face: func() whales.Look {
				if all := w.Roster.All.Get(); i < len(all) {
					return all[i].Look
				}
				return whales.Look{}
			},
			Do: func() {
				if all := w.Roster.All.Peek(); i < len(all) {
					w.Go(all[i].ID)
				}
			}})
	}
	return out
}

// shortcuts 把表里的快捷键绑到窗口上。真窗口里菜单先拿到，这里管菜单没有的场合。
func (w *Window) shortcuts() {
	for _, g := range w.Commands() {
		for _, k := range g.Commands {
			if k.Key.IsZero() || k.Shown != nil {
				continue
			}
			do := func() {
				if k.Ready == nil || ui.Untrack(k.Ready) {
					k.Do()
				}
			}
			ui.Shortcut(k.Key.Mods, k.Key.Key, do)
			if k.ID == "bigger" { // 加号要按着 Shift 才打得出，两种都认
				ui.Shortcut(ui.Cmd|ui.Shift, k.Key.Key, do)
			}
		}
	}
}

// digits 让数字键选提问里的第几个，Return 交出勾好的，没在打字时才轮得到它们。
func (w *Window) digits() {
	for i, k := range digitKeys {
		ui.Shortcut(0, k, func() {
			if ui.Untrack(w.pushed) {
				return
			}
			if w.at.Peek() == inbox {
				w.inbox.Pick(i + 1)
			} else if q, ok := asking(w.thread()); ok {
				w.replies.Pick(q, i+1)
			}
		})
	}
	ui.Shortcut(0, ui.KeyEnter, func() { // 勾好了就交
		if q, ok := asking(w.thread()); ok && w.at.Peek() != inbox && !ui.Untrack(w.pushed) { // 「待处理」自己管
			w.replies.Submit(q)
		}
	})
}

// told 是说完了的一句话，能从它那里存技能。
func told(e chat.Entry) bool { return (e.Kind == chat.User || e.Kind == chat.Whale) && !e.Writing }

func asking(t *chat.Thread) (q approvals.Question, ok bool) {
	return q, ui.Untrack(func() bool { q, ok = t.Asking(); return ok })
}

// takeKey 让审批的两个快捷键越过空着的输入框：里面没字，删到行首没有意义。刚归档完的 Cmd+Z 也越过去。
func (w *Window) takeKey(k ui.TextKey) bool {
	if k.Key == ui.KeyZ && k.Mods == ui.Cmd && w.undo() {
		return true
	}
	for _, g := range w.Commands() {
		for _, c := range g.Commands {
			if (c.ID == "approve" || c.ID == "deny") && c.Key == key(k.Mods, k.Key) && ui.Untrack(c.Ready) {
				c.Do()
				return true
			}
		}
	}
	return false
}
