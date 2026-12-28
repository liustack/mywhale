package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// knows 是右栏最下面一组：记忆、技能、连接器各一行，再加它能改哪里的文件。
// 前三行平常只有几个，出了事才多一句。记忆点开是推进来的一页，技能和连接器直接打开它们的窗口，
// 停在出事的那一个上。
func (w *Window) knows(id int64, ms func() []memories.Memory, able, tools func() hand) {
	type row struct {
		icon  string
		name  func() string
		count func(n int) string
		n     func() int
		say   func() item // 最要紧的那一样，没有就是零值
		open  func(x item)
	}
	rows := []row{
		{kit.Memory, locales.HandMemory, locales.HandCountMemories, func() int { return len(ms()) }, func() item { return item{} }, func(item) { w.into(bookLeaf, 0) }},
		{kit.Skill, locales.HandSkills, locales.HandCount, func() int { return able().held() }, func() item { return able().loudest() }, func(x item) {
			if x.draft {
				w.toSkills(skills.At{Draft: x.id})
				return
			}
			w.toSkills(skills.At{ID: x.id})
		}},
		{kit.Plug, locales.HandConnectors, locales.HandCount, func() int { return tools().held() }, func() item { return tools().loudest() }, func(x item) { w.toConnectors(connectors.At{ID: x.id}) }},
	}
	kit.Block(locales.HandTitle(), "", func() {
		for _, r := range rows { // 每行有图标打头，和访达的边栏一样不画线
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
			kit.EntryButton(theme.Row, r.name(), func() { r.open(ui.Untrack(r.say)) }, func() { kit.Icon(r.icon, theme.IconRow, theme.Secondary) }, func() {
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
			}).Style(kit.TallWhen(func() bool { return said() != "" }))
		}
		w.Roster.PermissionRow(id)
		w.special(id)
	})
}

// special 是收着的「高级」，多半用不着：这头鲸鱼另用哪个模型。改过的一打开就摊着。
func (w *Window) special(id int64) {
	now := func() models.Choice { return w.Roster.Find(id).Model }
	w.advanced = ui.NewSignal(ui.Untrack(now) != models.Choice{})
	list := kit.Follow(w.sv.Models.Watch, w.sv.Models.List)
	open := w.advanced
	ui.Show(func() bool { return list.Get().Some() }, func() {
		title := locales.HandAdvanced()
		kit.Opener(title, open.Get, func() { open.Set(!open.Peek()) }, func() {
			ui.Text(title).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
		})
		kit.Reveal(open.Get, func() {
			models.Rows(w.sv.Models, now, func(c models.Choice) error { return w.Roster.Pod.SetModel(id, c) })
		})
	})
}

// chooseModel 带你去换这头鲸鱼的模型：它自己选过的在右栏的「高级」里，没选过的在设置里。
func (w *Window) chooseModel(id int64) {
	if w.Roster.Peek(id).Model == (models.Choice{}) {
		if w.Settings != nil {
			w.Settings(PaneGeneral)
		}
		return
	}
	w.shut()
	if !ui.Untrack(w.sides[1].open.Get) {
		w.reveal(1)
	}
	w.right.Set(true)
	w.advanced.Set(true)
	w.c.After(theme.Slide.Spring.Duration, func() { w.about.ScrollTo(0, ui.Untrack(w.about.MaxY), theme.Quick) })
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

// bookPage 是它记住的全部，at 是先点开哪一条，0 是都收着。
func (w *Window) bookPage(at int64) {
	id := w.whale.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(locales.HandPageMemory()).Children(func() {
		memories.Page(id, at, w.sv.Memories, w.sv.Now, func(entry int64) { w.show(id, entry) }, func() float32 { return theme.BarHeight })
		w.lid(locales.HandMemory, locales.LeafCloseMemory(), func() {
			kit.Button(locales.LeafTidyHistory, kit.Plain, func() { w.tidied.Set(true) })
		})
	})
}
