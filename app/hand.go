package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/theme"
)

// knows 是右栏最下面一组：它知道的和能用的，记忆、技能、连接器各一行。
// 平常只有几个，出了事才多一句，点开的一页里是全部。
func (w *Window) knows(ms func() []memories.Memory, able, tools func() hand) {
	type row struct {
		icon, name, unit string
		n                func() int
		say              func() item // 最要紧的那一样，没有就是零值
		kind             leafKind
	}
	rows := []row{
		{kit.Memory, "记忆", "条", func() int { return len(ms()) }, func() item { return item{} }, bookLeaf},
		{kit.Skill, "技能", "个", func() int { return able().held() }, func() item { return able().loudest() }, skillLeaf},
		{kit.Plug, "连接器", "个", func() int { return tools().held() }, func() item { return tools().loudest() }, toolLeaf},
	}
	kit.Group("它知道的和能用的", "", func() {
		for i, r := range rows {
			if i > 0 {
				kit.Rule(theme.Lead)
			}
			count := func() string {
				if n := r.n(); n > 0 {
					return kit.Count1(n) + " " + r.unit
				}
				return "还没有"
			}
			said := func() string {
				if x := r.say(); x.name != "" {
					return "「" + x.name + "」" + x.short
				}
				return ""
			}
			kit.EntryButton(theme.Row, r.name, func() { w.into(r.kind, 0) }, func() { kit.Icon(r.icon, theme.IconBar, theme.Secondary) }, func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
					ui.Text(r.name).Style(theme.Body, theme.OneLine)
					state(r.say, said)
				})
				ui.Text(count).Style(theme.Note, theme.Figures, theme.OneLine, s.Shrink(0))
				kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
			}).Description(func() string {
				if why := said(); why != "" {
					return count() + "，" + why
				}
				return count()
			})
		}
	})
}

// loudest 是最该先说的那一样：等你的，没成的，正在弄的。都好好的就是零值。
func (h hand) loudest() item {
	all := slices.DeleteFunc(slices.Concat(h.drafts, h.all), func(x item) bool { return x.short == "" })
	for _, is := range []func(x item) bool{
		func(x item) bool { return x.waits }, func(x item) bool { return x.bad }, func(x item) bool { return x.busy },
	} {
		if i := slices.IndexFunc(all, is); i >= 0 {
			return all[i]
		}
	}
	return item{}
}

// state 是名字底下那一句，前面的图标说它是哪一种。没话说就不占地方。
func state(now func() item, words func() string) {
	type look struct {
		words            string
		busy, bad, waits bool
	}
	ui.DynamicOn(func() look { x := now(); return look{words(), x.busy, x.bad, x.waits} }, func(l look) {
		if l.words == "" {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
			switch {
			case l.busy:
				kit.Pulse(theme.IconNote.Size, theme.Accent)
			case l.bad:
				kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
			case l.waits:
				kit.Icon(kit.Skill, theme.IconNote, theme.Waiting)
			}
			ui.Text(l.words).Style(theme.Note, s.MaxLines(2), s.MinWidth(0))
		})
	})
}

// skillPage 和 toolPage 是这头鲸鱼的开关：应用里有的全列出来，拨开就给它，点一行去设置里看那一项。
func (w *Window) skillPage(paper func() s.Color) {
	w.handPage("技能", "技能把一套做法存下来，下次照着做。", "新技能…", PaneSkills, w.skillsOf(w.whale.Peek()), kit.Skill, paper)
}

func (w *Window) toolPage(paper func() s.Color) {
	w.handPage("连接器", "接上别的应用和网站，它就能直接用。", "新连接器…", PaneConnectors, w.toolsOf(w.whale.Peek()), kit.Plug, paper)
}

func (w *Window) handPage(title, what, fresh string, at Pane, now func() hand, icon string, paper func() s.Color) {
	type key struct {
		id   int64
		name string
	}
	list := func(of func() []item) func() []key {
		return func() []key {
			var out []key
			for _, x := range of() {
				out = append(out, key{x.id, x.name})
			}
			return out
		}
	}
	rows := func(of func() []item) func() {
		return func() {
			kit.Rows(list(of), theme.MD, func(k key) {
				var last item // 收走的路上还画着它
				w.handRow(ui.NewMemoFunc(func() item {
					if all := of(); slices.ContainsFunc(all, func(x item) bool { return x.id == k.id }) {
						last = all[slices.IndexFunc(all, func(x item) bool { return x.id == k.id })]
					}
					return last
				}, nil).Get)
			})
		}
	}
	drafts, all := func() []item { return now().drafts }, func() []item { return now().all }
	bare := func() bool { h := now(); return len(h.drafts)+len(h.all)+len(h.strangers) == 0 }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label("它的" + title).Children(func() {
		ui.Show(bare, func() {
			kit.Blank(icon, "还没有"+title, what, func() {
				kit.Button(fresh, kit.Plain, func() { w.visit(at, 0) }).Disabled(w.Settings == nil)
			})
		}, func() {
			ui.ScrollView().ScrollPadding(func() (float32, float32) { return theme.BarHeight, 0 }).Label(title).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG),
				s.Padding(theme.BarHeight+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)).Children(func() {
				ui.Show(func() bool { return len(drafts()) > 0 }, func() { kit.Group("还没写好的", "", rows(drafts)) })
				ui.Show(func() bool { return len(all()) > 0 }, func() {
					kit.Group("", "开关只管「"+w.Roster.Peek(w.whale.Peek()).Name+"」这一头。", rows(all))
				}, func() {
					kit.Group("", what, func() {
						kit.Line(fresh, theme.Row, func() { w.visit(at, 0) }, func() { ui.Text(fresh).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary)) })
					})
				})
				ui.Show(func() bool { return len(now().strangers) > 0 }, func() {
					kit.Group("别处来的", "不是你在这里加的，是它的文件夹里本来就有的。", func() {
						kit.Rows(func() []string { return now().strangers }, theme.MD, func(name string) {
							kit.Still(theme.Row, func() { ui.Text(name).Style(theme.Body, theme.OneLine, s.MinWidth(0)).TruncateMiddle() })
						})
					})
				})
			})
		})
		w.lid(func() string { return title }, "关掉"+title, paper, nil)
	})
}

// handRow 是一项：名字，底下一句，右端开关。开关钉在头一排的正中，底下的话变长变短都不挪它。
func (w *Window) handRow(now func() item) {
	x := ui.Untrack(now)
	right := theme.MD
	if x.set != nil {
		right = theme.ToggleWidth + 2*theme.MD
	}
	ui.Box().Style(s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
		row := kit.Line(x.name, theme.RowTall, func() {
			if do := ui.Untrack(now).do; do != nil {
				do()
			}
		}, func() {
			kit.Two(func() { ui.Text(x.name).Style(theme.Body, theme.OneLine) }, func() { state(now, func() string { return now().under() }) })
		}).Style(s.Padding(theme.SM, right, theme.SM, theme.MD)).Description(func() string { return now().under() }).Tooltip(func() string { return now().raw })
		if x.menu != nil {
			open := func(m *ui.Menu) { ui.Untrack(now).menu(m) }
			row.ContextMenu(open)
			if x.do == nil { // 点一下和右键出同一张菜单，不会右键的人也找得到
				row.Menu(open)
			}
		}
		if x.set == nil {
			return
		}
		ui.Row().Style(s.Position(s.Absolute), s.Right(theme.MD), s.Top(0), s.Height(theme.Pt(theme.RowTall)), s.Align(s.Center)).Children(func() {
			kit.Switch(func() bool { return now().on }, x.name, func(on bool) error { return ui.Untrack(now).set(on) })
		})
	})
}

// bookPage 是它记住的全部，at 是先点开哪一条，0 是都收着。
func (w *Window) bookPage(at int64, paper func() s.Color) {
	id := w.whale.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label("它的记忆").Children(func() {
		memories.Page(id, at, w.sv.Memories, w.sv.Now, func(entry int64) { w.show(id, w.where(id, entry), entry) }, func() float32 { return theme.BarHeight })
		w.lid(func() string { return "记忆" }, "关掉记忆", paper, func() {
			kit.SmallButton("整理记录…", func() { w.tidied.Set(true) })
		})
	})
}
