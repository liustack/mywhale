package app

import (
	"cmp"
	"slices"

	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"

	"github.com/egoist/mygo/ui"
)

// 一头鲸鱼手上的东西：它会的技能，和接到它手上的连接器。右栏里收成一行，点开的一页是它的开关，
// 见 hand.go。

// item 是一个技能、一个连接器，或者一份还没成的草稿。
type item struct {
	id    int64
	name  string
	about string // 平常底下的一句：什么时候用，有几个工具
	why   string // 有话要说时换成它：没生效、连不上、正在写
	short string // 收成一行时怎么说它，接在名字后面
	raw   string // 系统给的原话

	on, busy, bad bool
	waits         bool // 在等你

	set  func(on bool) error // 开关，nil 就没有
	do   func()              // 点一下做什么，nil 就出菜单
	menu func(m *ui.Menu)
}

func (x item) under() string { return cmp.Or(x.why, x.about) }

// hand 是一头鲸鱼的技能，或者它的连接器。
type hand struct {
	drafts []item
	all    []item // 应用里有的每一个，关着的也在
	// strangers 是别人放在它文件夹里的，应用不认识也不动，但是鲸鱼读得到。
	strangers []string
}

// held 是开着几个。
func (h hand) held() (n int) {
	for _, x := range h.all {
		if x.on {
			n++
		}
	}
	return n
}

// skillsOf 是一头鲸鱼的技能。只能在视图里叫。
func (w *Window) skillsOf(whale int64) func() hand {
	type now struct {
		all    []skills.Skill
		shelf  skills.Shelf
		drafts []skills.Draft
	}
	lib := w.sv.Skills
	at := kit.Follow(lib.Watch, func() now { return now{lib.Skills(), lib.OfWhale(whale), lib.Drafts()} })
	return func() hand {
		got := at.Get()
		out := hand{strangers: got.shelf.Strangers}
		for _, d := range got.drafts {
			if d.Whale == whale {
				out.drafts = append(out.drafts, w.draftItem(d))
			}
		}
		for _, k := range got.all {
			x := item{id: k.ID, name: k.Title, about: k.When, do: func() { w.visit(PaneSkills, k.ID) },
				set: func(on bool) error { return lib.SetForWhale(k.ID, whale, on) }}
			if i := slices.IndexFunc(got.shelf.Uses, func(u skills.Use) bool { return u.Skill == k.ID }); i >= 0 {
				u := got.shelf.Uses[i]
				x.on = u.State != skills.Off
				switch u.State {
				case skills.Waiting:
					x.why = kit.NextTalk()
				case skills.Failed:
					x.why, x.short, x.raw, x.bad = because(kit.NotInForce(), u.Why), kit.NotInForce(), u.Detail, true
				}
			}
			out.all = append(out.all, x)
		}
		return out
	}
}

// draftItem 是一份还没成的技能。写好了的点一下去那张卡片，别的点一下出菜单。
func (w *Window) draftItem(d skills.Draft) item {
	lib, x := w.sv.Skills, item{id: d.ID, name: draftName(d)}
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
		x.why, x.short, x.busy, x.menu = "正在写", "正在写", true, drop("不写了")
	case skills.Unformed:
		x.why, x.short, x.bad, x.menu = "没写成，"+d.Why, "没写成", true, drop("不要了")
	case skills.Ready:
		x.why, x.short, x.waits, x.do = "写好了，等你收下", "等你收下", true, func() { w.toDraft(d) }
	}
	return x
}

// visit 去设置里看一项，内容、怎么连、每头鲸鱼的开关都在那边。
func (w *Window) visit(at Pane, id int64) {
	if w.Settings != nil {
		w.Settings(at, id)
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

// toolsOf 是一头鲸鱼的连接器。只能在视图里叫。
func (w *Window) toolsOf(whale int64) func() hand {
	type now struct {
		all  []connectors.Connector
		uses []connectors.Use
	}
	rack := w.sv.Connectors
	at := kit.Follow(rack.Watch, func() now { return now{rack.Connectors(), rack.OfWhale(whale)} })
	return func() hand {
		var out hand
		got := at.Get()
		for _, c := range got.all {
			x := item{id: c.ID, name: c.Title, do: func() { w.visit(PaneConnectors, c.ID) },
				set: func(on bool) error { return rack.SetForWhale(c.ID, whale, on) }}
			if c.Browser {
				x.set = func(on bool) error { return rack.SetBrowser(whale, on) }
			}
			if n := len(c.Tools); n > 0 {
				x.about = kit.Count1(n) + " 个工具"
			}
			if i := slices.IndexFunc(got.uses, func(u connectors.Use) bool { return u.Connector == c.ID }); i >= 0 {
				x.tell(c, got.uses[i])
			}
			out.all = append(out.all, x)
		}
		return out
	}
}

// because 先说是哪一种，再说为什么。
func because(what, why string) string {
	if why == "" {
		return what
	}
	return what + "，" + why
}

// tell 说一个连接器在这头鲸鱼这里怎么样。好好的就什么都不说。
func (x *item) tell(c connectors.Connector, u connectors.Use) {
	x.on, x.raw = u.State != connectors.Off, u.Detail
	broken := func(why string) { x.why, x.short, x.bad = because(kit.Unreachable(), why), kit.Unreachable(), true }
	switch u.State {
	case connectors.Held:
		switch c.Trial {
		case connectors.Broken:
			broken(c.Why)
			x.raw = c.Detail
		case connectors.Trying:
			x.why, x.short, x.busy = "正在试", "正在试", true
		default:
			x.why = because(kit.NotInForce(), "还没试过连不连得上")
		}
	case connectors.Empty:
		x.why = because(kit.NotInForce(), "工具都关着")
	case connectors.Waiting:
		x.why = kit.NextTalk()
	case connectors.Partly:
		x.why, x.bad = "少 "+kit.Count1(len(u.Missing))+" 个工具", true
		x.short = x.why
	case connectors.Lost:
		broken(u.Why)
	}
}
