package models

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Group 是设置里的一组：所有鲸鱼用哪个模型，想多深。还不知道有哪些能选时不出现。
func Group(r Range) {
	p := pick{list: kit.Follow(r.Watch, r.List), set: r.Choose}
	p.now = func() Choice { return p.list.Get().Choice }
	r.Refresh()
	ui.Show(func() bool { return p.list.Get().Some() }, func() {
		kit.Group("", "", func() {
			kit.Setting(locales.ModelTitle(), func() string { l := p.list.Get(); return l.detail(l.used(l.Choice)) }, p.model)
			ui.Show(p.thinks, func() {
				kit.Rule(theme.MD)
				kit.Setting(locales.EffortTitle(), func() string { return "" }, p.effort)
			})
		})
	})
}
