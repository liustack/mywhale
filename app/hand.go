package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// knows 是右栏最下面一组：记忆、技能、连接器各一行，再加它能改哪里的文件。
// 前三行平常只有几个，出了事才多一句，点开的一页里是全部。
func (w *Window) knows(id int64, ms func() []memories.Memory, able, tools func() hand) {
	type row struct {
		icon  string
		name  func() string
		count func(n int) string
		n     func() int
		say   func() item // 最要紧的那一样，没有就是零值
		kind  leafKind
	}
	rows := []row{
		{kit.Memory, locales.HandMemory, locales.HandCountMemories, func() int { return len(ms()) }, func() item { return item{} }, bookLeaf},
		{kit.Skill, locales.HandSkills, locales.HandCount, func() int { return able().held() }, func() item { return able().loudest() }, skillLeaf},
		{kit.Plug, locales.HandConnectors, locales.HandCount, func() int { return tools().held() }, func() item { return tools().loudest() }, toolLeaf},
	}
	kit.Block(locales.HandTitle(), "", func() {
		for i, r := range rows {
			if i > 0 {
				kit.Rule(theme.Lead)
			}
			count := func() string {
				if n := r.n(); n > 0 {
					return r.count(n)
				}
				return locales.HandNone()
			}
			said := func() string {
				if x := r.say(); x.name != "" {
					return locales.HandItemState(x.name, x.short)
				}
				return ""
			}
			kit.EntryButton(theme.Row, r.name(), func() { w.into(r.kind, 0) }, func() { kit.Icon(r.icon, theme.IconBar, theme.Secondary) }, func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
					ui.Text(r.name()).Style(theme.Body, theme.OneLine)
					state(r.say, said)
				})
				ui.Text(count).Style(theme.Note, theme.Figures, theme.OneLine, s.Shrink(0))
				kit.Arrow()
			}).Description(func() string {
				if why := said(); why != "" {
					return kit.Say(count(), why)
				}
				return count()
			})
		}
		kit.Rule(theme.Lead)
		w.Roster.PermissionRow(id)
	})
}

// loudest 是最该先说的那一样：等你的，没成的，正在弄的。都好好的就是零值。
func (h hand) loudest() item {
	all := slices.DeleteFunc(slices.Concat(h.drafts, h.own, h.all), func(x item) bool { return x.short == "" })
	for _, is := range []func(x item) bool{
		func(x item) bool { return x.waits }, func(x item) bool { return x.bad }, func(x item) bool { return x.busy },
	} {
		if i := slices.IndexFunc(all, is); i >= 0 {
			return all[i]
		}
	}
	return item{}
}

// state 是名字底下那一句，正在弄的前面有个转圈。没话说就不占地方。
func state(now func() item, words func() string) {
	type look struct {
		words string
		busy  bool
	}
	ui.DynamicOn(func() look { return look{words(), now().busy} }, func(l look) {
		if l.words == "" {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
			if l.busy {
				kit.Busy(theme.SpinSmall)
			}
			kit.Plainly(l.words)
		})
	})
}

// skillPage 和 toolPage 是这头鲸鱼的开关：应用里有的全列出来，拨开就给它，点一行去技能或连接器的窗口看那一项。
func (w *Window) skillPage(paper func() s.Color) {
	w.handPage(handWords{locales.HandSkills(), locales.HandPageSkills(), locales.HandNoSkills(), locales.HandNoSkillsDetail(), locales.HandNewSkill(), locales.LeafCloseSkills()}, func() { w.toSkills(skills.At{New: true}) }, w.skillsOf(w.whale.Peek()), kit.Skill, paper)
}

func (w *Window) toolPage(paper func() s.Color) {
	w.handPage(handWords{locales.HandConnectors(), locales.HandPageConnectors(), locales.HandNoConnectors(), locales.HandNoConnectorsDetail(), locales.HandNewConnector(), locales.LeafCloseConnectors()}, func() { w.toConnectors(connectors.At{New: true, For: w.whale.Peek()}) }, w.toolsOf(w.whale.Peek()), kit.Plug, paper)
}

// handWords 是技能页或连接器页上的字。
type handWords struct{ title, page, none, what, fresh, shut string }

func (w *Window) handPage(words handWords, create func(), now func() hand, icon string, paper func() s.Color) {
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
	drafts, own, all := func() []item { return now().drafts }, func() []item { return now().own }, func() []item { return now().all }
	bare := func() bool { h := now(); return len(h.drafts)+len(h.own)+len(h.all)+len(h.strangers) == 0 }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(words.page).Children(func() {
		ui.Show(bare, func() {
			kit.Blank(icon, words.none, words.what, func() {
				kit.Button(words.fresh, kit.Plain, create)
			})
		}, func() {
			ui.ScrollView().ScrollPadding(func() (float32, float32) { return theme.BarHeight, 0 }).Label(words.title).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG),
				s.Padding(theme.BarHeight+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)).Children(func() {
				ui.Show(func() bool { return len(drafts()) > 0 }, func() { kit.Block(locales.HandDrafts(), "", rows(drafts)) })
				// 两页都在最后留一行新建。有别的行就和它们一样高，没有就是一行占位的。
				some := func() bool { return len(all()) > 0 }
				list := func() {
					rows(all)()
					ui.DynamicOn(some, func(some bool) {
						if some {
							kit.Rule(theme.MD)
							kit.AddLine(words.fresh, theme.RowTall, theme.MD, create)
							return
						}
						kit.AddLine(words.fresh, theme.Row, theme.MD, create)
					})
				}
				only := func() string { return locales.HandOnlyThisWhale(w.Roster.Peek(w.whale.Peek()).Name) }
				if len(ui.Untrack(own)) > 0 { // 有没有自带的看是哪一页，不会变
					kit.Block(locales.HandBuiltIn(), "", rows(own))
					kit.Block(locales.HandConnected(), only(), list)
				} else {
					ui.Show(some, func() { kit.Block("", only(), list) }, func() { kit.Block("", words.what, list) })
				}
				ui.Show(func() bool { return len(now().strangers) > 0 }, func() {
					kit.Block(locales.HandForeign(), locales.HandForeignDetail(), func() {
						kit.Rows(func() []string { return now().strangers }, theme.MD, func(name string) {
							kit.Still(theme.Row, func() { ui.Text(name).Style(theme.Body, theme.OneLine, s.MinWidth(0)).TruncateMiddle() })
						})
					})
				})
			})
		})
		w.lid(func() string { return words.title }, words.shut, paper, nil)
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
			kit.Two(func() { ui.Text(x.name).Style(theme.Body, theme.OneLine) }, func() {
				state(now, func() string { return now().under() })
				ui.DynamicOn(func() string { return now().heavy }, func(heavy string) {
					if heavy != "" {
						ui.Text(heavy).Style(theme.Note, s.LineHeight(theme.LeadPassage), s.MinWidth(0))
					}
				})
			})
		}).Style(s.Padding(theme.SM, right, theme.SM, theme.MD)).Description(func() string { return kit.Say(now().under(), now().heavy) }).Tooltip(func() string { return now().raw })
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
			kit.Switch(func() bool { return now().on }, x.name, func(on bool) error { return ui.Untrack(now).set(on) }).Disabled(func() bool { return now().locked })
		})
	})
}

// bookPage 是它记住的全部，at 是先点开哪一条，0 是都收着。
func (w *Window) bookPage(at int64, paper func() s.Color) {
	id := w.whale.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(locales.HandPageMemory()).Children(func() {
		memories.Page(id, at, w.sv.Memories, w.sv.Now, func(entry int64) { w.show(id, entry) }, func() float32 { return theme.BarHeight })
		w.lid(locales.HandMemory, locales.LeafCloseMemory(), paper, func() {
			kit.Button(locales.LeafTidyHistory, kit.Plain, func() { w.tidied.Set(true) })
		})
	})
}
