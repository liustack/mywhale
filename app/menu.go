package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
)

type menuLine struct {
	item *mygo.MenuItem
	cmd  Command // 菜单栏上那一层只有 Title
}

// Menu 用命令表搭出菜单栏。run 在界面的协程里做一件事。
func (w *Window) Menu(run func(func())) *mygo.Menu {
	groups := map[menuID]*mygo.MenuItem{}
	for _, g := range w.Commands() {
		m := &mygo.MenuItem{Hidden: g.Shown != nil} // 到时候 keepMenu 让它出来
		if g.Title != nil {
			m.Label = g.Title()
		}
		if g.Title != nil && g.id != menuApp { // 应用的名字哪种语言都一样，「窗口」和「帮助」由系统起
			w.menu = append(w.menu, menuLine{m, Command{Title: g.Title, Shown: g.Shown}})
		}
		for _, k := range g.Commands {
			if k.ID == "" {
				m.Submenu = append(m.Submenu, mygo.Separator())
				continue
			}
			it := &mygo.MenuItem{ID: k.ID, Label: ui.Untrack(k.Title), Disabled: k.Ready != nil, Click: func(*mygo.MenuItem, *mygo.Window) { run(k.Do) }}
			if k.Face == nil {
				it.Icon = kit.MenuIcon(k.Icon)
			}
			// 系统的菜单比窗口先拿到按键，藏着、置灰也一样。左右键、Z、Esc 写进去，输入框和网页就收不到，所以只由画廊自己认。
			if !k.Key.IsZero() && k.Key.Mods != 0 {
				it.Accelerator = k.Key.Accelerator()
			}
			if k.On != nil {
				it.Type = mygo.MenuItemCheckbox
			}
			m.Submenu = append(m.Submenu, it)
			w.menu = append(w.menu, menuLine{it, k})
		}
		groups[g.id] = m
	}
	own := groups[menuApp]
	own.Submenu = append([]*mygo.MenuItem{{Role: mygo.RoleAbout}, mygo.Separator()}, append(own.Submenu,
		mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleServices}, mygo.Separator(),
		&mygo.MenuItem{Role: mygo.RoleHide}, &mygo.MenuItem{Role: mygo.RoleHideOthers}, &mygo.MenuItem{Role: mygo.RoleUnhide},
		mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})...)
	whale, view := groups[menuWhale], groups[menuView]
	whale.Submenu = append(whale.Submenu, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleClose})
	view.Submenu = append(view.Submenu, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleToggleFullScreen})
	window := groups[menuWindow]
	window.Role = mygo.RoleWindowMenu
	window.Submenu = append([]*mygo.MenuItem{{Role: mygo.RoleMinimize}, {Role: mygo.RoleZoom}, mygo.Separator()}, append(window.Submenu, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleFront})...)
	help := groups[menuHelp]
	help.Role = mygo.RoleHelp
	w.top = mygo.NewMenu([]*mygo.MenuItem{own, whale, {Role: mygo.RoleEditMenu}, groups[menuChat], view, groups[menuGallery], groups[menuGo], window, help})
	return w.top
}

// Hush 让菜单栏把快捷键让出来，或者收回去。小面板有键盘的时候，系统照样先问主窗口的菜单，
// 不让开的话，在小面板里按 Cmd+回车批准的是主窗口里那件事。只留编辑的那几样和关窗口，它们本来就认眼前的窗口。
func (w *Window) Hush(on bool) {
	if !on {
		for it, key := range w.quiet {
			it.SetAccelerator(key)
		}
		w.quiet = nil
		return
	}
	if w.quiet != nil || w.top == nil {
		return
	}
	w.quiet = map[*mygo.MenuItem]string{}
	var walk func(all []*mygo.MenuItem)
	walk = func(all []*mygo.MenuItem) {
		for _, it := range all {
			if it.Role == mygo.RoleEditMenu || it.Role == mygo.RoleClose {
				continue
			}
			if it.Accelerator != "" {
				w.quiet[it] = it.Accelerator
				it.SetAccelerator("")
			}
			walk(it.Submenu)
		}
	}
	walk(w.top.Items())
}

// lend 让菜单里的一项占着 key，空的是让出来。小面板有键盘时先记着，收回来的时候再换。
func (w *Window) lend(it *mygo.MenuItem, key string) {
	if w.quiet != nil {
		w.quiet[it] = key
		return
	}
	it.SetAccelerator(key)
}

// keepMenu 让菜单跟着界面走：做不了的置灰，开着的打勾，名字跟着语言和鲸鱼变。
// 批准、拒绝做不了的时候连键也让出来。置灰的菜单照样拿走按键，不让的话，表单里的 Cmd+Return、
// 输入框里的 Cmd+Delete 都到不了它们那里。
func (w *Window) keepMenu() {
	for _, l := range w.menu {
		ui.Effect(func() { l.item.SetLabel(l.cmd.Title()) })
		switch l.cmd.ID {
		case "settings", "skills", "connectors", "credits", "gallery-open", "gallery-reveal": // 接没接上不会自己变
			l.item.SetEnabled(l.cmd.Ready())
			continue
		}
		if l.cmd.Ready != nil {
			ui.Effect(func() { l.item.SetEnabled(l.cmd.Ready()) })
		}
		if l.cmd.ID == "approve" || l.cmd.ID == "deny" {
			ui.Effect(func() {
				key := ""
				if l.cmd.Ready() {
					key = l.cmd.Key.Accelerator()
				}
				w.lend(l.item, key)
			})
		}
		if l.cmd.Shown != nil {
			ui.Effect(func() { l.item.SetVisible(l.cmd.Shown()) })
		}
		if l.cmd.On != nil {
			ui.Effect(func() { l.item.SetChecked(l.cmd.On()) })
		}
		if l.cmd.Face != nil {
			ui.Effect(func() { l.item.SetIcon(whales.MenuFace(l.cmd.Face())) })
			ui.Effect(func() { l.item.SetVisible(l.cmd.Face() != whales.Look{}) }) // 没有第八头，就不留一个空位
		}
	}
}
