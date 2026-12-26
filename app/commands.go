package app

import (
	"fmt"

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
}

func key(m ui.Modifiers, k ui.Key) ui.KeyShortcut { return ui.KeyShortcut{Mods: m, Key: k} }

// menuID 是菜单栏上的一个菜单。
type menuID uint8

const (
	menuApp menuID = iota
	menuWhale
	menuChat
	menuView
	menuGo
	menuWindow
	menuHelp
)

// Group 是一个菜单里的命令，Commands 之间空的一项是分隔线。
type Group struct {
	id       menuID
	Title    func() string
	Commands []Command
}

// Commands 是主窗口的全部命令，按菜单分好。
func (w *Window) Commands() []Group {
	current := func() whales.Whale { return w.Roster.Find(w.whale.Get()) }
	t := w.talking
	waiting := func() bool { return w.at.Get() == inbox && !w.sick.Get().Blocking() }
	undecided := func() bool {
		if w.jump.open.Get() || w.editing.Open.Get() || w.asking.Get() || w.tidied.Get() || w.chores.Asking() || w.drafts.Asking() || w.Pages.Showing() {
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
	up.ID, up.Icon, up.Title, up.Key = "up", "arrow.up", locales.MenuMoveUp, key(ui.Cmd|ui.Alt, ui.KeyUp)
	down.ID, down.Icon, down.Title, down.Key = "down", "arrow.down", locales.MenuMoveDown, key(ui.Cmd|ui.Alt, ui.KeyDown)
	return []Group{
		{menuApp, func() string { return "mywhale" }, []Command{
			{ID: "update", Icon: "arrow.down.circle", Title: locales.MenuCheckUpdates, Ready: w.updates.CanCheck, Do: w.updates.Check},
			{ID: "settings", Icon: "gearshape", Title: locales.MenuSettings, Key: key(ui.Cmd, ui.KeyComma), Ready: func() bool { return w.Settings != nil }, Do: func() { w.Settings("") }},
		}},
		{menuWhale, locales.MenuWhale, []Command{
			{ID: "new", Icon: "plus", Title: locales.MenuNewWhale, Key: key(ui.Cmd, ui.KeyN), Do: w.begin},
			{},
			{ID: "rename", Icon: "pencil", Title: locales.MenuEditWhale, Ready: w.hasTalk, Do: func() { w.editing.Edit(w.Roster.Peek(w.whale.Peek())) }},
			{ID: "pin", Icon: "pin", Title: locales.MenuPin, Ready: func() bool { return w.hasTalk() && !current().Main && !current().Archived }, On: func() bool { return current().Pinned }, Do: func() {
				k := w.Roster.Peek(w.whale.Peek())
				kit.Tell(locales.CommonNotChanged(), w.sv.Whales.SetPinned(k.ID, !k.Pinned))
			}},
			up,
			down,
			{},
			{ID: "routine", Icon: kit.Routine, Title: locales.MenuNewRoutine, Ready: w.hasTalk, Do: func() { w.chores.New(w.whale.Peek()) }},
			{ID: "files", Icon: kit.Artifact, Title: locales.MenuAllFiles, Ready: func() bool { return w.hasTalk() && len(w.made.Get()) > 0 }, Do: func() { w.turn(leaf{kind: filesLeaf}) }},
			{},
			{ID: "archive", Icon: "archivebox", Title: func() string {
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
			{ID: "archive-done", Icon: "checkmark.circle", Title: locales.MenuArchiveDone, Ready: func() bool { return w.hasTalk() && current().Doable() }, Do: func() {
				w.archive(w.Roster.Peek(w.whale.Peek()), true)
			}},
			{ID: "delete", Icon: "trash", Title: locales.MenuDeleteWhale, Ready: func() bool { return w.hasTalk() && !current().Main }, Do: func() { w.askDelete(w.Roster.Peek(w.whale.Peek())) }},
		}},
		{menuChat, locales.MenuChat, []Command{
			{ID: "stop", Icon: "stop", Title: locales.MenuStop, Key: key(ui.Cmd, ui.KeyPeriod), Ready: func() bool { return w.hasTalk() && t().Pace.Get() == chat.Busy }, Do: func() { ui.Untrack(t).Stop() }},
			{ID: "amend", Icon: "arrow.uturn.backward", Title: locales.MenuEditLast, Ready: func() bool { return w.hasTalk() && !t().Empty() }, Do: func() { w.Pages.Leave(); ui.Untrack(t).Amend() }},
			{ID: "learn", Icon: kit.Skill, Title: locales.MenuLearnLatest, Ready: func() bool { return w.hasTalk() && t().Newest(told) != 0 }, Do: func() {
				now := ui.Untrack(t)
				w.learn(now, ui.Untrack(func() int64 { return now.Newest(told) }))
			}},
			{ID: "attach", Icon: "paperclip", Title: locales.MenuAttach, Key: key(ui.Cmd|ui.Shift, ui.KeyA), Ready: func() bool { return w.canWrite() && w.PickFiles != nil }, Do: func() { w.attachPicked(ui.Untrack(t)) }},
			{ID: "peek", Icon: "eye", Title: locales.MenuPeek, Key: key(ui.Cmd, ui.KeyY), Ready: func() bool { return w.hasTalk() && w.Peek.Ready() && len(w.made.Get()) > 0 }, Do: func() { w.Peek.Latest(artifacts.Looks(w.made.Peek())) }},
			{},
			{ID: "approve", Icon: "checkmark", Title: locales.MenuApprove, Key: key(ui.Cmd, ui.KeyEnter), Ready: approving, Do: decide(true)},
			{ID: "deny", Icon: "xmark", Title: locales.MenuDeny, Key: key(ui.Cmd, ui.KeyBackspace), Ready: undecided, Do: decide(false)},
			{},
			{ID: "find", Icon: "magnifyingglass", Title: locales.MenuFind, Key: key(ui.Cmd, ui.KeyF), Ready: w.hasTalk, Do: w.startFind},
			{ID: "latest", Icon: "arrow.down.to.line", Title: locales.MenuLatest, Key: key(ui.Cmd, ui.KeyDown), Ready: w.hasTalk, Do: func() { w.Pages.Leave(); ui.Untrack(t).ToLatest() }},
			{},
			{ID: "tidies", Icon: "clock.arrow.circlepath", Title: locales.MenuTidyHistory, Ready: w.hasTalk, Do: func() { w.tidied.Set(true) }},
		}},
		{menuView, locales.MenuView, []Command{
			{ID: "left", Icon: "sidebar.left", Title: side(0, locales.MenuShowSidebar, locales.MenuHideSidebar), Key: key(ui.Cmd|ui.Alt, ui.KeyS), Do: w.toggleLeft},
			{ID: "right", Icon: "sidebar.right", Title: side(1, locales.MenuShowInspector, locales.MenuHideInspector), Key: key(ui.Cmd|ui.Alt, ui.KeyI), Ready: w.hasMore, Do: w.toggleRight},
			{},
			{ID: "bigger", Icon: "textformat.size.larger", Title: locales.MenuBigger, Key: key(ui.Cmd, ui.KeyEqual), Ready: func() bool { return w.Text.Get() < theme.TextSizes[len(theme.TextSizes)-1] }, Do: func() { w.resize(1) }},
			{ID: "smaller", Icon: "textformat.size.smaller", Title: locales.MenuSmaller, Key: key(ui.Cmd, ui.KeyMinus), Ready: func() bool { return w.Text.Get() > theme.TextSizes[0] }, Do: func() { w.resize(-1) }},
			{ID: "standard", Icon: "textformat.size", Title: locales.MenuStandardSize, Key: key(ui.Cmd, ui.Key0), Ready: func() bool { return w.Text.Get() != theme.SizeBody }, Do: func() { w.Text.Set(theme.SizeBody) }},
		}},
		{menuGo, locales.MenuGo, w.places()},
		{menuWindow, nil, []Command{ // 菜单的名字和别的几项是系统的
			{ID: "skills", Icon: kit.Skill, Title: locales.MenuSkills, Ready: func() bool { return w.Skills != nil }, Do: func() { w.Skills(skills.At{}) }},
			{ID: "connectors", Icon: kit.Plug, Title: locales.MenuConnectors, Ready: func() bool { return w.Connectors != nil }, Do: func() { w.Connectors(connectors.At{}) }},
		}},
		{menuHelp, nil, []Command{
			{ID: "credits", Icon: "doc.text", Title: locales.MenuAcknowledgements, Ready: func() bool { return w.Credits != nil }, Do: func() { kit.Tell(locales.CommonNotOpened(), w.Credits()) }},
		}},
	}
}

// places 是能去的地方：搜索、等你处理、前九头鲸鱼。
func (w *Window) places() []Command {
	out := []Command{
		{ID: "jump", Icon: "magnifyingglass", Title: locales.MenuJump, Key: key(ui.Cmd, ui.KeyK), Do: func() { w.jump.open.Set(true) }},
		{},
		{ID: "inbox", Icon: kit.Inbox, Title: locales.MenuInbox, Key: key(ui.Cmd|ui.Shift, ui.KeyI), Do: func() { w.Go(inbox) }},
	}
	keys := [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, k := range keys {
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
			if k.Key.IsZero() {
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
	for i, k := range [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9} {
		ui.Shortcut(0, k, func() {
			if ui.Untrack(w.Pages.Showing) {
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
		if q, ok := asking(w.thread()); ok && w.at.Peek() != inbox && !ui.Untrack(w.Pages.Showing) { // 「等你处理」自己管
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
