package app

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/theme"
)

// 右栏最下面两组：这头鲸鱼会的技能，和它手上的连接器。只列开着的，好好的就只有名字，
// 没到手、没连上的说为什么。

// item 是一行：名字，底下一句为什么。busy 是正在弄，bad 是没成。
type item struct {
	id        int64
	name, why string
	busy, bad bool
	waits     bool   // 在等你
	raw       string // 系统给的原话
	do        func() // 点一下做什么，nil 就出菜单，菜单也没有就点不动
	menu      func(m *ui.Menu)
}

type face struct {
	id                     int64
	name, why              string
	busy, bad, waits, held bool
}

func (w *Window) gear(title string, unit string, items func() []item) {
	// 行里画得出来的变了才重画，动作随时取最新的。
	find := func(id int64) item {
		all := ui.Untrack(items)
		if i := slices.IndexFunc(all, func(x item) bool { return x.id == id }); i >= 0 {
			return all[i]
		}
		return item{}
	}
	faces := ui.NewMemoFunc(func() []face {
		var out []face
		for _, x := range items() {
			out = append(out, face{x.id, x.name, x.why, x.busy, x.bad, x.waits, x.do == nil && x.menu == nil})
		}
		return out
	}, slices.Equal)
	kit.Section(title, faces.Get, func(f face) int64 { return f.id }, func(n int) string { return fmt.Sprintf("全部 %d %s", n, unit) }, func(f face) {
		height, label := theme.Row, f.name
		if f.why != "" {
			height, label = theme.RowTall, f.name+"，"+f.why
		}
		fill := func() {
			if f.why == "" {
				ui.Text(f.name).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
				return
			}
			kit.Two(func() { ui.Text(f.name).Style(theme.Body, theme.OneLine) }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
					switch {
					case f.busy:
						kit.Pulse(theme.IconNote.Size, theme.Accent)
					case f.bad:
						kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
					case f.waits:
						kit.Icon(kit.Skill, theme.IconNote, theme.Waiting)
					}
					ui.Text(f.why).Style(theme.Note, s.MaxLines(2), s.MinWidth(0))
				})
			})
		}
		var row ui.Element
		if f.held {
			row = ui.Row().Style(s.Width(s.Fill)).Role(ui.RoleGroup).Label(label).Children(func() { kit.Still(height, fill) })
		} else {
			row = kit.Line(label, height, func() {
				if do := find(f.id).do; do != nil {
					do()
				}
			}, fill)
		}
		if raw := find(f.id).raw; raw != "" {
			row.Tooltip(raw)
		}
		if x := find(f.id); x.menu != nil {
			open := func(m *ui.Menu) { find(f.id).menu(m) }
			row.ContextMenu(open)
			if x.do == nil { // 点一下和右键出同一张菜单，不会右键的人也找得到
				row.Menu(open)
			}
		}
	})
}

// skillsOf 是一头鲸鱼的技能那一组：正在写的草稿在前，再是开着的。
func (w *Window) skillsOf(whale int64) func() []item {
	type now struct {
		all    []skills.Skill
		shelf  skills.Shelf
		drafts []skills.Draft
	}
	lib := w.sv.Skills
	at := kit.Follow(lib.Watch, func() now { return now{lib.Skills(), lib.OfWhale(whale), lib.Drafts()} })
	return func() []item {
		var out []item
		got := at.Get()
		for _, d := range got.drafts {
			if d.Whale != whale {
				continue
			}
			x := item{id: -d.ID, name: draftName(d)}
			drop := func(verb string) func(m *ui.Menu) {
				return func(m *ui.Menu) {
					if d.Phase == skills.Unformed && d.From != 0 {
						m.Item("再写一次").Icon(kit.MenuIcon("arrow.clockwise")).OnClick(func() {
							err := lib.Ask(d.Whale, d.From, d.To, d.Hint, d.Improves)
							if err == nil {
								err = lib.Drop(d.ID)
							}
							kit.Tell("没成", err)
						})
					}
					m.Item(verb).Icon(kit.MenuIcon("trash")).OnClick(func() { kit.Tell("没成", lib.Drop(d.ID)) })
				}
			}
			switch d.Phase {
			case skills.Writing:
				x.why, x.busy, x.menu = "正在写", true, drop("不写了")
			case skills.Unformed:
				x.why, x.bad, x.menu = "没写成："+d.Why, true, drop("不要了")
			case skills.Ready:
				x.why, x.waits, x.do = "写好了，等你收下", true, func() { w.toDraft(d) }
			}
			out = append(out, x)
		}
		for _, u := range got.shelf.Uses {
			i := slices.IndexFunc(got.all, func(k skills.Skill) bool { return k.ID == u.Skill })
			if u.State == skills.Off || i < 0 {
				continue
			}
			k := got.all[i]
			x := item{id: k.ID, name: k.Title, raw: u.Detail, menu: func(m *ui.Menu) {
				w.shelf(m, PaneSkills)
				m.Item("不给它用").Icon(kit.MenuIcon("minus.circle")).OnClick(func() {
					if err := lib.SetForWhale(k.ID, whale, false); err != nil {
						kit.Tell("没改成", err)
						return
					}
					w.c.ToastAction("「"+k.Title+"」不给它用了", "撤销", func() { kit.Tell("没改成", lib.SetForWhale(k.ID, whale, true)) })
				})
			}}
			switch u.State {
			case skills.Waiting:
				x.why = "跟它说下一句话就用得上"
			case skills.Failed:
				x.why, x.bad = u.Why, true
			}
			out = append(out, x)
		}
		for i, name := range got.shelf.Strangers {
			out = append(out, item{id: int64(-1_000_000 - i), name: name, why: "别人放在它文件夹里的，它读得到"})
		}
		return out
	}
}

// shelf 是菜单里去设置那一页的一项，改内容、重连都在那边。
func (w *Window) shelf(m *ui.Menu, at Pane) {
	if w.Settings != nil {
		m.Item("在设置里看…").Icon(kit.MenuIcon("gearshape")).OnClick(func() { w.Settings(at) })
		m.Separator()
	}
}

// draftName 是一份草稿叫什么：写好了有名字，没写好就用你当时说的那句。
func draftName(d skills.Draft) string {
	switch {
	case d.Text.Title != "":
		return d.Text.Title
	case d.Hint != "":
		return d.Hint
	}
	return "新技能"
}

// toDraft 去一份写好的草稿的卡片。
func (w *Window) toDraft(d skills.Draft) {
	for _, it := range w.items.Peek() {
		if it.Request != nil && it.Request.Skill == d.ID {
			w.show(it.Whale, it.Thread, it.Entry)
			return
		}
	}
	w.show(d.Whale, 0, 0)
}

// toolsOf 是一头鲸鱼的连接器那一组。
func (w *Window) toolsOf(whale int64) func() []item {
	type now struct {
		all  []connectors.Connector
		uses []connectors.Use
	}
	rack := w.sv.Connectors
	at := kit.Follow(rack.Watch, func() now { return now{rack.Connectors(), rack.OfWhale(whale)} })
	return func() []item {
		var out []item
		got := at.Get()
		for _, u := range got.uses {
			i := slices.IndexFunc(got.all, func(c connectors.Connector) bool { return c.ID == u.Connector })
			if u.State == connectors.Off || i < 0 {
				continue
			}
			c := got.all[i]
			x := item{id: c.ID, name: c.Title, raw: u.Detail, menu: func(m *ui.Menu) {
				w.shelf(m, PaneConnectors)
				m.Item("不给它用").Icon(kit.MenuIcon("minus.circle")).OnClick(func() {
					if err := rack.SetForWhale(c.ID, whale, false); err != nil {
						kit.Tell("没改成", err)
						return
					}
					w.c.ToastAction("「"+c.Title+"」不给它用了", "撤销", func() { kit.Tell("没改成", rack.SetForWhale(c.ID, whale, true)) })
				})
			}}
			switch u.State {
			case connectors.Held:
				switch c.Trial {
				case connectors.Broken:
					x.why, x.bad, x.raw = c.Why, true, c.Detail
				case connectors.Trying:
					x.why, x.busy = "正在试着连", true
				default:
					x.why = "还没试过连不连得上"
				}
			case connectors.Empty:
				x.why = "它的工具都关着"
			case connectors.Waiting:
				x.why = "鲸鱼都闲下来，再说一句话就换上"
			case connectors.Partly:
				x.why, x.bad = "少了 "+kit.Count1(len(u.Missing))+" 个工具", true
			case connectors.Lost:
				x.why, x.bad = "没连上", true
				if u.Why != "" {
					x.why = u.Why
				}
			}
			out = append(out, x)
		}
		return out
	}
}
