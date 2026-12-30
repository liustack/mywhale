package models

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// pick 是选模型的那两行读什么、写哪里。
type pick struct {
	list *ui.Signal[List]
	now  func() Choice
	set  func(Choice) error
	// follows 是能不选，跟着设置里的走。
	follows bool
}

func (p pick) save(c Choice) {
	if c != ui.Untrack(p.now) {
		kit.Tell(locales.CommonNotChanged(), p.set(c))
	}
}

func (p pick) model() {
	word := func() string {
		if p.follows && p.now() == (Choice{}) {
			return locales.ModelFollows()
		}
		l := p.list.Get()
		return l.name(l.used(p.now()))
	}
	kit.PopUp(locales.ModelTitle(), word, func(m *ui.Menu) {
		l, now := p.list.Peek(), ui.Untrack(p.now)
		on := l.used(now)
		if p.follows {
			kit.Pick(m, locales.ModelFollows(), now == (Choice{}), func() { p.save(Choice{}) }).Subtitle(l.name(l.used(l.Choice)))
			m.Separator()
			on = now.Model
		}
		for _, x := range l.Models {
			it := kit.Pick(m, x.Name, x.ID == on, func() { p.save(l.swap(now, x.ID)) })
			if say := l.detail(x.ID); say != "" {
				it.Subtitle(say)
			}
		}
	})
}

// levels 是眼前这个模型能想几档。跟着设置走的，想多深也跟着。
func (p pick) levels() []Effort {
	if p.follows && p.now() == (Choice{}) {
		return nil
	}
	l := p.list.Get()
	m, _ := l.find(l.used(p.now()))
	return m.Efforts
}

func (p pick) thinks() bool { return len(p.levels()) > 0 }

func (p pick) effort() {
	level := func() string {
		l := p.list.Get()
		m, _ := l.find(l.used(p.now()))
		if e := p.now().Effort; e != "" {
			return e
		}
		return m.Effort
	}
	word := func() string {
		at := level()
		for _, e := range p.levels() {
			if e.ID == at {
				return e.Name
			}
		}
		return at
	}
	kit.PopUp(locales.EffortTitle(), word, func(m *ui.Menu) {
		l, on := p.list.Peek(), ui.Untrack(level)
		for _, e := range ui.Untrack(p.levels) {
			it := kit.Pick(m, e.Name, e.ID == on, func() { p.save(l.think(ui.Untrack(p.now), e.ID)) })
			if say := told(thinks, e.ID); say != "" {
				it.Subtitle(say)
			}
		}
	})
}

// Instead 是选的模型这个账号用不了时，那一行上的菜单：列账号能用的，挑一个就换过去，想多深能跟过去就跟过去。
// now 和 set 是换哪一处：自己另选过的那头鲸鱼，或者设置里给所有鲸鱼的那个。用不了的那个不在里面，也就没有打勾的。
func Instead(r Range, now func() Choice, set func(Choice) error) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		p, l := pick{now: now, set: set}, r.List()
		for _, x := range l.Models {
			it := kit.Pick(m, x.Name, false, func() { p.save(l.swap(ui.Untrack(now), x.ID)) })
			if say := told(says, x.ID); say != "" {
				it.Subtitle(say)
			}
		}
	}
}

// Rows 是右栏「高级」里的两行：这头鲸鱼另用一个模型，另定想多深。还不知道有哪些能选时不出现。
func Rows(r Range, now func() Choice, set func(Choice) error) {
	p := pick{list: kit.Follow(r.Watch, r.List), now: now, set: set, follows: true}
	row := func(title string, menu func()) {
		kit.Entry(theme.Row, func() {}, func() {
			ui.Text(title).Style(theme.Body, theme.OneLine, s.Shrink(0))
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(s.End)).Children(menu)
		})
	}
	ui.Show(func() bool { return p.list.Get().Some() }, func() {
		row(locales.ModelTitle(), p.model)
		ui.Show(p.thinks, func() { row(locales.EffortTitle(), p.effort) })
	})
}
