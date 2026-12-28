package app

import (
	"slices"

	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"
)

// 一头鲸鱼手上的东西：它有的技能，和接到它手上的连接器。右栏里各收成一行，点一下打开技能或连接器的窗口，
// 见 hand.go。

// item 是一个技能、一个连接器，或者一份还没成的草稿。
type item struct {
	id    int64
	name  string
	draft bool   // 是草稿，id 是草稿的
	short string // 有话要说时怎么说它，接在名字后面：没生效、连不上、正在写

	on, busy, bad bool
	waits         bool // 在等你
}

// hand 是一头鲸鱼的技能，或者它的连接器。
type hand struct {
	drafts []item
	all    []item // 应用里有的每一个，关着的也在，自带的在最前面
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
		here   []skills.Installed
		all    []skills.Skill
		shelf  skills.Shelf
		drafts []skills.Draft
	}
	lib := w.sv.Skills
	at := kit.Follow(lib.Watch, func() now { return now{lib.Installed(), lib.Skills(), lib.OfWhale(whale), lib.Drafts()} })
	return func() hand {
		got := at.Get()
		var out hand
		for _, d := range got.drafts {
			if d.Whale == whale {
				out.drafts = append(out.drafts, draftItem(d))
			}
		}
		for _, k := range got.here {
			x := item{id: k.ID, name: k.Name, on: true}
			// 技能自己写坏了的，不关这头鲸鱼的事，只在技能窗口里说。
			if slices.Contains(k.Missed, whale) {
				x.short, x.bad = kit.NotInForce(), true
			}
			out.all = append(out.all, x)
		}
		for _, u := range got.shelf.Uses {
			x := item{id: u.Skill, on: u.State != skills.Off}
			if i := slices.IndexFunc(got.all, func(k skills.Skill) bool { return k.ID == u.Skill }); i >= 0 {
				x.name = got.all[i].Title
			}
			if u.State == skills.Failed {
				x.short, x.bad = kit.NotInForce(), true
			}
			out.all = append(out.all, x)
		}
		return out
	}
}

// draftItem 是一份还没成的技能。
func draftItem(d skills.Draft) item {
	x := item{id: d.ID, name: skills.DraftName(d), draft: true, short: skills.PhaseWord(d.Phase)}
	switch d.Phase {
	case skills.Writing:
		x.busy = true
	case skills.Unformed:
		x.bad = true
	case skills.Ready:
		x.waits = true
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

// ShowDraft 去一份写好的草稿的卡片，技能窗口里点「去看看」时叫。
func (w *Window) ShowDraft(d skills.Draft) {
	for _, it := range w.items.Peek() {
		if it.Request != nil && it.Request.Skill == d.ID {
			w.show(it.Whale, it.Entry)
			return
		}
	}
	w.show(d.Whale, 0)
}

// toolsOf 是一头鲸鱼的连接器。自带的几样固定在最前面。只能在视图里叫。
func (w *Window) toolsOf(whale int64) func() hand {
	type now struct {
		all     []connectors.Connector
		uses    []connectors.Use
		browser connectors.Browser
	}
	rack, sw := w.sv.Connectors, w.sv.Computer
	at := kit.Follow(rack.Watch, func() now { return now{rack.Connectors(), rack.OfWhale(whale), rack.Browser(whale)} })
	hands := kit.Follow(sw.Watch, sw.Computer)
	kept := kit.Follow(w.sv.Diaries.Watch, func() [2]connectors.DiaryUse {
		return [2]connectors.DiaryUse{w.sv.Diaries.Diary(connectors.Calendar), w.sv.Diaries.Diary(connectors.Reminders)}
	})
	return func() hand {
		got, u := at.Get(), hands.Get()
		browser := item{id: connectors.BrowserID, name: locales.SettingsBrowser()}
		out := hand{}
		diaries := make([]item, len(connectors.Kept))
		for i, d := range connectors.Kept {
			diaries[i] = item{id: d.ID(), name: d.Title()}
		}
		var rest []item
		for _, c := range got.all {
			x := item{id: c.ID, name: c.Title}
			if i := slices.IndexFunc(got.uses, func(u connectors.Use) bool { return u.Connector == c.ID }); i >= 0 {
				x.tell(c, got.uses[i])
			}
			if c.Browser {
				x.id, x.name = connectors.BrowserID, locales.SettingsBrowser()
				browser = x
				continue
			}
			if i := slices.Index(connectors.Kept, c.Diary); i >= 0 {
				x.id, x.name = c.Diary.ID(), c.Diary.Title()
				if short := kept.Get()[i].Short(); x.on && short != "" {
					x.short, x.bad = short, true
				}
				diaries[i] = x
				continue
			}
			rest = append(rest, x)
		}
		screen := item{id: connectors.ComputerID, name: locales.SettingsComputer(), on: u.Open() && u.Has(whale)}
		if screen.on && !u.Pending && u.Lacks() {
			screen.short, screen.bad = locales.ComputerNotAllowed(), true
		}
		out.all = slices.Concat([]item{browser, screen}, diaries, rest)
		return out
	}
}

// tell 说一个连接器在这头鲸鱼这里怎么样。好好的就什么都不说。
func (x *item) tell(c connectors.Connector, u connectors.Use) {
	x.on = u.State != connectors.Off
	switch u.State {
	case connectors.Held:
		switch c.Trial {
		case connectors.Broken:
			x.short, x.bad = kit.Unreachable(), true
		case connectors.Trying:
			x.short, x.busy = locales.HandTrying(), true
		}
	case connectors.Partly:
		x.short, x.bad = locales.HandToolsMissing(len(u.Missing)), true
	case connectors.Lost:
		x.short, x.bad = kit.Unreachable(), true
	}
}
