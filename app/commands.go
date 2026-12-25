package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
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
	talking := func() bool { return w.at.Get() != 0 && !w.sick.Get().Blocking() }
	current := func() whales.Whale { return w.Roster.Find(w.whale.Get()) }
	t := func() *chat.Thread { return w.threadOf(w.whale.Get()) }
	deciding := func() bool {
		// 正在哪里打字，Cmd+Delete 就是删到那里的行首，不能顺手替你拒绝一件事。
		if !talking() || t().Text.Get() != "" || w.find.open.Get() || w.jump.open.Get() || w.naming.Open.Get() || w.asking.Get() {
			return false
		}
		return t().Waiting() != 0
	}
	decide := func(do func(int64) error) func() {
		return func() {
			id := ui.Untrack(w.thread().Waiting)
			if !w.thread().InSight(id) { // 看不见的事不能凭一个快捷键定，先带你过去
				w.thread().Ask(id)
				return
			}
			kit.Tell("没成", do(id))
		}
	}
	return []Group{
		{MenuApp, []Command{
			{ID: "update", Icon: "arrow.down.circle", Title: "检查更新…", Ready: w.updates.CanCheck, Do: w.updates.Check},
			{ID: "settings", Icon: "gearshape", Title: "设置…", Key: key(ui.Cmd, ui.KeyComma), Ready: func() bool { return w.Settings != nil }, Do: func() { w.Settings() }},
		}},
		{MenuFile, []Command{
			{ID: "new", Icon: "plus", Title: "新鲸鱼…", Key: key(ui.Cmd, ui.KeyN), Do: w.naming.New},
			{},
			{ID: "rename", Icon: "pencil", Title: "改名…", Ready: talking, Do: func() { w.naming.Rename(w.Roster.Peek(w.whale.Peek())) }},
			{ID: "pin", Icon: "pin", Title: "置顶", Ready: func() bool { return talking() && !current().Main }, On: func() bool { return current().Pinned }, Do: func() {
				k := w.Roster.Peek(w.whale.Peek())
				kit.Tell("没改成", w.sv.Whales.SetPinned(k.ID, !k.Pinned))
			}},
			{ID: "delete", Icon: "trash", Title: "删掉…", Ready: func() bool { return talking() && !current().Main }, Do: func() { w.askDelete(w.Roster.Peek(w.whale.Peek())) }},
		}},
		{MenuTalk, []Command{
			{ID: "stop", Icon: "stop", Title: "停下", Key: key(ui.Cmd, ui.KeyPeriod), Ready: func() bool { return talking() && t().Pace.Get() == chat.Busy }, Do: func() { w.thread().Stop() }},
			{ID: "amend", Icon: "arrow.uturn.backward", Title: "改上一句", Ready: func() bool { return talking() && !t().Empty() }, Do: func() { w.thread().Amend() }},
			{ID: "attach", Icon: "paperclip", Title: "添加文件…", Key: key(ui.Cmd|ui.Shift, ui.KeyA), Ready: func() bool { return talking() && w.PickFiles != nil }, Do: w.attachPicked},
			{ID: "peek", Icon: "eye", Title: "快速查看产物", Key: key(ui.Cmd, ui.KeyY), Ready: func() bool { return talking() && w.Peek.Ready() && len(w.made.Get()) > 0 }, Do: func() { w.Peek.Latest(w.made.Peek()) }},
			{},
			{ID: "approve", Icon: "checkmark", Title: "批准", Key: key(ui.Cmd, ui.KeyEnter), Ready: deciding, Do: decide(w.sv.Desk.Approve)},
			{ID: "deny", Icon: "xmark", Title: "拒绝", Key: key(ui.Cmd, ui.KeyBackspace), Ready: deciding, Do: decide(w.sv.Desk.Deny)},
			{},
			{ID: "find", Icon: "magnifyingglass", Title: "在对话里找…", Key: key(ui.Cmd, ui.KeyF), Ready: talking, Do: w.startFind},
			{ID: "latest", Icon: "arrow.down.to.line", Title: "回到最新", Key: key(ui.Cmd, ui.KeyDown), Ready: talking, Do: func() { w.thread().ToLatest() }},
		}},
		{MenuView, []Command{
			{ID: "left", Icon: "sidebar.left", Title: "左栏", Key: key(ui.Cmd|ui.Alt, ui.KeyS), On: func() bool { return w.sides[0].open.Get() }, Do: w.toggleLeft},
			{ID: "right", Icon: "sidebar.right", Title: "右栏", Key: key(ui.Cmd|ui.Alt, ui.KeyI), Ready: w.hasMore, On: func() bool { return w.sides[1].open.Get() }, Do: w.toggleRight},
			{},
			{ID: "bigger", Icon: "textformat.size.larger", Title: "放大字", Key: key(ui.Cmd, ui.KeyEqual), Ready: func() bool { return w.Text.Get() < theme.TextSizes[len(theme.TextSizes)-1] }, Do: func() { w.resize(1) }},
			{ID: "smaller", Icon: "textformat.size.smaller", Title: "缩小字", Key: key(ui.Cmd, ui.KeyMinus), Ready: func() bool { return w.Text.Get() > theme.TextSizes[0] }, Do: func() { w.resize(-1) }},
			{ID: "standard", Icon: "textformat.size", Title: "标准大小", Key: key(ui.Cmd, ui.Key0), Ready: func() bool { return w.Text.Get() != theme.SizeBody }, Do: func() { w.Text.Set(theme.SizeBody) }},
		}},
		{MenuGoing, w.places()},
	}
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
