package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/threads"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// Command 是一个命令。菜单、快捷键和 Cmd+K 都从同一张表来，不会各说各的。
type Command struct {
	ID    string
	Title string
	Icon  string
	Key   ui.KeyShortcut
	// Ready 报告这会儿能不能做，nil 是一直能。不能做的在菜单里置灰。
	Ready func() bool
	// On 是开关类命令现在开着没有，nil 是不是开关。
	On func() bool
	Do func()
	// Name 是会变的名字，nil 就一直用 Title。
	Name func() string
	// Face 是它在菜单里的头像，nil 就用 Icon。
	Face func() whales.Look
}

// label 是它此刻的名字。
func (k Command) label() string {
	if k.Name != nil {
		return k.Name()
	}
	return k.Title
}

func key(m ui.Modifiers, k ui.Key) ui.KeyShortcut { return ui.KeyShortcut{Mods: m, Key: k} }

// 菜单里的分组。
const (
	MenuFile  = "鲸鱼"
	MenuTalk  = "对话"
	MenuView  = "显示"
	MenuApp   = "mywhale"
	MenuGoing = "前往"
)

// Group 是一个菜单里的命令，Commands 之间空的一项是分隔线。
type Group struct {
	Title    string
	Commands []Command
}

// Commands 是主窗口的全部命令，按菜单分好。
func (w *Window) Commands() []Group {
	current := func() whales.Whale { return w.Roster.Find(w.whale.Get()) }
	t := w.talking
	inbox := func() bool { return w.at.Get() == 0 && !w.sick.Get().Blocking() }
	deciding := func() bool {
		if w.jump.open.Get() || w.naming.Open.Get() || w.asking.Get() || w.tidied.Get() || w.chores.Asking() || w.drafts.Asking() {
			return false
		}
		if inbox() {
			return w.inbox.Decides()
		}
		// 正在哪里打字，Cmd+Delete 就是删到那里的行首，不能顺手替你拒绝一件事。
		return w.hasTalk() && t().Text.Get() == "" && !w.find.open.Get() && t().Waiting() != 0
	}
	decide := func(yes bool) func() {
		return func() {
			if w.at.Peek() == 0 {
				kit.Tell("没成", w.inbox.Decide(yes))
				return
			}
			now := ui.Untrack(t)
			id := ui.Untrack(now.Waiting)
			if !now.InSight(id) { // 看不见的事不能凭一个快捷键定，先带你过去
				now.Ask(id)
				return
			}
			do := w.drafts.Deny
			if yes {
				do = w.drafts.Approve
			}
			kit.Tell("没成", do(id))
		}
	}
	side := func(i int, name string) func() string {
		return func() string {
			if w.sides[i] != nil && w.sides[i].open.Get() {
				return "收起" + name
			}
			return "展开" + name
		}
	}
	move := func(step int) Command {
		return Command{Ready: func() bool { return w.hasTalk() && w.Roster.CanMove(w.whale.Get(), step) }, Do: func() { w.Roster.Move(w.whale.Peek(), step) }}
	}
	up, down := move(-1), move(1)
	up.ID, up.Icon, up.Title, up.Key = "up", "arrow.up", "往上挪", key(ui.Cmd|ui.Alt, ui.KeyUp)
	down.ID, down.Icon, down.Title, down.Key = "down", "arrow.down", "往下挪", key(ui.Cmd|ui.Alt, ui.KeyDown)
	return []Group{
		{MenuApp, []Command{
			{ID: "update", Icon: "arrow.down.circle", Title: "检查更新…", Ready: w.updates.CanCheck, Do: w.updates.Check},
			{ID: "settings", Icon: "gearshape", Title: "设置…", Key: key(ui.Cmd, ui.KeyComma), Ready: func() bool { return w.Settings != nil }, Do: func() { w.Settings("", 0) }},
			w.library("skills", "技能…", PaneSkills),
			w.library("connectors", "连接器…", PaneConnectors),
		}},
		{MenuFile, []Command{
			{ID: "new", Icon: "plus", Title: "新鲸鱼…", Key: key(ui.Cmd, ui.KeyN), Do: w.naming.New},
			{},
			{ID: "rename", Icon: "pencil", Title: "名字和职责…", Ready: w.hasTalk, Do: func() { w.naming.Edit(w.Roster.Peek(w.whale.Peek())) }},
			{ID: "pin", Icon: "pin", Title: "置顶", Ready: func() bool { return w.hasTalk() && !current().Main }, On: func() bool { return current().Pinned }, Do: func() {
				k := w.Roster.Peek(w.whale.Peek())
				kit.Tell("没改成", w.sv.Whales.SetPinned(k.ID, !k.Pinned))
			}},
			up,
			down,
			{},
			{ID: "routine", Icon: kit.Routine, Title: "新例行任务…", Ready: w.hasTalk, Do: func() { w.chores.New(w.whale.Peek()) }},
			{ID: "files", Icon: kit.Artifact, Title: "全部产物", Ready: func() bool { return w.hasTalk() && len(w.made.Get()) > 0 }, Do: func() { w.turn(leaf{kind: filesLeaf}) }},
			{},
			{ID: "delete", Icon: "trash", Title: "删掉…", Ready: func() bool { return w.hasTalk() && !current().Main }, Do: func() { w.askDelete(w.Roster.Peek(w.whale.Peek())) }},
		}},
		{MenuTalk, []Command{
			{ID: "stop", Icon: "stop", Title: "停下", Key: key(ui.Cmd, ui.KeyPeriod), Ready: func() bool { return w.hasTalk() && t().Pace.Get() == chat.Busy }, Do: func() { ui.Untrack(t).Stop() }},
			{ID: "amend", Icon: "arrow.uturn.backward", Title: "改上一句", Ready: func() bool { return w.hasTalk() && !t().Empty() }, Do: func() { ui.Untrack(t).Amend() }},
			{ID: "aside", Icon: kit.Thread, Title: "在最新一条下面另开一串", Key: key(ui.Cmd, ui.KeyR), Ready: func() bool { return w.hasTalk() && w.threadOf(w.whale.Get()).Newest(threads.Can) != 0 }, Do: func() {
				w.turn(leaf{kind: asideLeaf, id: ui.Untrack(func() int64 { return w.thread().Newest(threads.Can) })})
			}},
			{ID: "learn", Icon: kit.Skill, Title: "把最近这段做法存成技能…", Ready: func() bool { return w.hasTalk() && t().Newest(told) != 0 }, Do: func() {
				now := ui.Untrack(t)
				w.learn(now, ui.Untrack(func() int64 { return now.Newest(told) }))
			}},
			{ID: "attach", Icon: "paperclip", Title: "添加文件…", Key: key(ui.Cmd|ui.Shift, ui.KeyA), Ready: func() bool { return w.hasTalk() && w.PickFiles != nil }, Do: func() { w.attachPicked(ui.Untrack(t)) }},
			{ID: "peek", Icon: "eye", Title: "快速查看产物", Key: key(ui.Cmd, ui.KeyY), Ready: func() bool { return w.hasTalk() && w.Peek.Ready() && len(w.made.Get()) > 0 }, Do: func() { w.Peek.Latest(w.made.Peek()) }},
			{},
			{ID: "approve", Icon: "checkmark", Title: "批准", Key: key(ui.Cmd, ui.KeyEnter), Ready: deciding, Do: decide(true)},
			{ID: "deny", Icon: "xmark", Title: "拒绝", Key: key(ui.Cmd, ui.KeyBackspace), Ready: deciding, Do: decide(false)},
			{},
			{ID: "find", Icon: "magnifyingglass", Title: "在对话里找…", Key: key(ui.Cmd, ui.KeyF), Ready: w.hasTalk, Do: w.startFind},
			{ID: "latest", Icon: "arrow.down.to.line", Title: "回到最新", Key: key(ui.Cmd, ui.KeyDown), Ready: w.hasTalk, Do: func() { ui.Untrack(t).ToLatest() }},
			{},
			{ID: "tidies", Icon: "clock.arrow.circlepath", Title: "记忆的整理记录…", Ready: w.hasTalk, Do: func() { w.tidied.Set(true) }},
		}},
		{MenuView, []Command{
			{ID: "left", Icon: "sidebar.left", Title: "收起左栏", Name: side(0, "左栏"), Key: key(ui.Cmd|ui.Alt, ui.KeyS), Do: w.toggleLeft},
			{ID: "right", Icon: "sidebar.right", Title: "收起右栏", Name: side(1, "右栏"), Key: key(ui.Cmd|ui.Alt, ui.KeyI), Ready: w.hasMore, Do: w.toggleRight},
			{},
			{ID: "bigger", Icon: "textformat.size.larger", Title: "放大字", Key: key(ui.Cmd, ui.KeyEqual), Ready: func() bool { return w.Text.Get() < theme.TextSizes[len(theme.TextSizes)-1] }, Do: func() { w.resize(1) }},
			{ID: "smaller", Icon: "textformat.size.smaller", Title: "缩小字", Key: key(ui.Cmd, ui.KeyMinus), Ready: func() bool { return w.Text.Get() > theme.TextSizes[0] }, Do: func() { w.resize(-1) }},
			{ID: "standard", Icon: "textformat.size", Title: "标准大小", Key: key(ui.Cmd, ui.Key0), Ready: func() bool { return w.Text.Get() != theme.SizeBody }, Do: func() { w.Text.Set(theme.SizeBody) }},
		}},
		{MenuGoing, w.places()},
	}
}

// library 是直接打开设置里一页的命令，图标和左边那一列里的一样。
func (w *Window) library(id, title string, at Pane) Command {
	icon := ""
	for _, p := range panes {
		if p.id == at {
			icon = p.icon
		}
	}
	return Command{ID: id, Icon: icon, Title: title, Ready: func() bool { return w.Settings != nil }, Do: func() { w.Settings(at, 0) }}
}

// places 是能去的地方：搜索、等你处理、前九头鲸鱼。
func (w *Window) places() []Command {
	out := []Command{
		{ID: "jump", Icon: "magnifyingglass", Title: "搜索和跳转…", Key: key(ui.Cmd, ui.KeyK), Do: func() { w.jump.open.Set(true) }},
		{},
		{ID: "inbox", Icon: kit.Inbox, Title: "等你处理", Key: key(ui.Cmd|ui.Shift, ui.KeyI), Do: func() { w.Go(0) }},
	}
	keys := [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, k := range keys {
		out = append(out, Command{ID: fmt.Sprintf("whale-%d", i+1), Icon: kit.Whale, Title: "第 " + kit.Count1(i+1) + " 头鲸鱼", Key: key(ui.Cmd, k),
			Ready: func() bool { return i < len(w.Roster.All.Get()) },
			Name: func() string {
				if all := w.Roster.All.Get(); i < len(all) {
					return all[i].Name
				}
				return "第 " + kit.Count1(i+1) + " 头鲸鱼"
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
			if w.at.Peek() == 0 {
				w.inbox.Pick(i + 1)
			} else if q, ok := asking(ui.Untrack(w.talking)); ok {
				w.replies.Pick(q, i+1)
			}
		})
	}
	ui.Shortcut(0, ui.KeyEnter, func() { // 勾好了就交
		if q, ok := asking(ui.Untrack(w.talking)); ok && w.at.Peek() != 0 { // 「等你处理」自己管
			w.replies.Submit(q)
		}
	})
}

// told 是说完了的一句话，能从它那里存技能。
func told(e chat.Entry) bool { return (e.Kind == chat.User || e.Kind == chat.Whale) && !e.Writing }

func asking(t *chat.Thread) (q approvals.Question, ok bool) {
	return q, ui.Untrack(func() bool { q, ok = t.Asking(); return ok })
}

// takeKey 让审批的两个快捷键越过空着的输入框：里面没字，删到行首没有意义。
func (w *Window) takeKey(k ui.TextKey) bool {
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
