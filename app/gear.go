package app

import (
	"cmp"
	"slices"

	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"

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
	heavy string // 开了它最重的后果，一直写着，关着的时候也在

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
	own    []item // 应用自带的，没开过也在
	all    []item // 应用里有的每一个，关着的也在
	// strangers 是别人放在它文件夹里的，应用不认识也不动，但是鲸鱼读得到。
	strangers []string
}

// held 是开着几个。
func (h hand) held() (n int) {
	for _, x := range slices.Concat(h.own, h.all) {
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
			x := item{id: k.ID, name: k.Title, about: k.When, do: func() { w.toSkills(skills.At{ID: k.ID}) },
				set: func(on bool) error { return lib.SetForWhale(k.ID, whale, on) }}
			if i := slices.IndexFunc(got.shelf.Uses, func(u skills.Use) bool { return u.Skill == k.ID }); i >= 0 {
				u := got.shelf.Uses[i]
				x.on = u.State != skills.Off
				switch u.State {
				case skills.Waiting:
					x.why = kit.NextTalk()
				case skills.Failed:
					x.why, x.short, x.raw, x.bad = kit.Because(kit.NotInForce(), u.Why), kit.NotInForce(), u.Detail, true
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
				m.Item(locales.HandDraftRewrite()).Icon(kit.MenuIcon("arrow.clockwise")).OnClick(func() {
					err := lib.Ask(d.Whale, d.From, d.To, d.Hint, d.Improves)
					if err == nil {
						err = lib.Drop(d.ID)
					}
					kit.Tell(locales.CommonFailed(), err)
				})
			}
			m.Item(verb).Icon(kit.MenuIcon("trash")).OnClick(func() { kit.Tell(locales.CommonFailed(), lib.Drop(d.ID)) })
		}
	}
	switch d.Phase {
	case skills.Writing:
		x.why, x.short, x.busy, x.menu = locales.HandDraftWriting(), locales.HandDraftWriting(), true, drop(locales.HandDraftStop())
	case skills.Unformed:
		x.why, x.short, x.bad, x.menu = kit.Because(locales.HandDraftFailed(), d.Why), locales.HandDraftFailed(), true, drop(locales.HandDraftDrop())
	case skills.Ready:
		x.why, x.short, x.waits, x.do = locales.HandDraftReadyLong(), locales.HandDraftReady(), true, func() { w.toDraft(d) }
	}
	return x
}

// toSkills 打开技能的窗口。不是在真窗口里就没有。
func (w *Window) toSkills(at skills.At) {
	if w.Skills != nil {
		w.Skills(at)
	}
}

// toConnectors 打开连接器的窗口。
func (w *Window) toConnectors(at connectors.At) {
	if w.Connectors != nil {
		w.Connectors(at)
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
	return locales.HandDraftNew()
}

// toDraft 去一份写好的草稿的卡片。
func (w *Window) toDraft(d skills.Draft) {
	for _, it := range w.items.Peek() {
		if it.Request != nil && it.Request.Skill == d.ID {
			w.show(it.Whale, it.Entry)
			return
		}
	}
	w.show(d.Whale, 0)
}

// toolsOf 是一头鲸鱼的连接器。自带的两样固定在最前面。只能在视图里叫。
func (w *Window) toolsOf(whale int64) func() hand {
	type now struct {
		all     []connectors.Connector
		uses    []connectors.Use
		browser connectors.Browser
	}
	rack, sw := w.sv.Connectors, w.sv.Computer
	at := kit.Follow(rack.Watch, func() now { return now{rack.Connectors(), rack.OfWhale(whale), rack.Browser(whale)} })
	hands := kit.Follow(sw.Watch, sw.Computer)
	return func() hand {
		got, u := at.Get(), hands.Get()
		browser := item{id: connectors.BrowserID, name: locales.SettingsBrowser(), heavy: connectors.Heaviest(got.browser), do: func() { w.toConnectors(connectors.At{ID: connectors.BrowserID}) },
			set: func(on bool) error { return rack.SetBrowser(whale, on) }}
		screen := item{id: connectors.ComputerID, name: locales.SettingsComputer(), heavy: computer.Heaviest(u), on: u.Open() && u.Has(whale),
			do: func() { w.toConnectors(connectors.At{ID: connectors.ComputerID}) }}
		if u.Open() && u.On { // 没打开的先去那一页打开，那是给所有鲸鱼的，不能在一头这里悄悄开了
			screen.set = func(on bool) error { return sw.LetWhale(whale, on) }
		} else if u.Open() {
			screen.why = locales.ComputerOffHere()
		}
		switch {
		case u.Pending: // 关掉也要等，换上之前它还动得了
			screen.why = kit.NextTalk()
		case screen.on && u.Lacks():
			screen.why, screen.short, screen.bad = locales.ComputerNotAllowed(), locales.ComputerNotAllowed(), true
		}
		var out hand
		for _, c := range got.all {
			x := item{id: c.ID, name: c.Title, do: func() { w.toConnectors(connectors.At{ID: c.ID}) },
				set: func(on bool) error { return rack.SetForWhale(c.ID, whale, on) }}
			if c.Browser {
				x = browser
			}
			if i := slices.IndexFunc(got.uses, func(u connectors.Use) bool { return u.Connector == c.ID }); i >= 0 {
				x.tell(c, got.uses[i])
			}
			if c.Browser {
				browser = x
				continue
			}
			x.about = toolCount(c.Tools)
			out.all = append(out.all, x)
		}
		out.own = []item{browser, screen}
		return out
	}
}

// toolCount 说一个连接器有几个工具，几个是想用就用的。
func toolCount(all []connectors.Tool) string {
	if len(all) == 0 {
		return ""
	}
	direct := 0
	for _, t := range all {
		if t.Tier == connectors.ToolDirect {
			direct++
		}
	}
	if direct == 0 {
		return locales.HandToolCount(len(all))
	}
	return locales.HandToolsDirect(len(all), direct)
}

// tell 说一个连接器在这头鲸鱼这里怎么样。好好的就什么都不说。
func (x *item) tell(c connectors.Connector, u connectors.Use) {
	x.on, x.raw = u.State != connectors.Off, u.Detail
	broken := func(why string) { x.why, x.short, x.bad = kit.Because(kit.Unreachable(), why), kit.Unreachable(), true }
	switch u.State {
	case connectors.Held:
		switch c.Trial {
		case connectors.Broken:
			broken(c.Why)
			x.raw = c.Detail
		case connectors.Trying:
			x.why, x.short, x.busy = locales.HandTrying(), locales.HandTrying(), true
		default:
			x.why = locales.HandNotTried()
		}
	case connectors.Empty:
		x.why = locales.HandToolsOff()
	case connectors.Waiting:
		x.why = kit.NextTalk()
	case connectors.Partly:
		x.why, x.bad = locales.HandToolsMissing(len(u.Missing)), true
		x.short = x.why
	case connectors.Lost:
		broken(u.Why)
	}
}
