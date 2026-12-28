package skills

import (
	"reflect"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// pen 是就地改一个技能：标题、什么时候用、做法。同时只改一个，存下才算数。
type pen struct {
	lib               Library
	id                *ui.Signal[int64] // 正改着哪一个，0 是没在改
	was               Text              // 打开时存着的样子
	title, when, body *ui.Signal[string]
	asking            *ui.Signal[bool] // 正在问没存的怎么办
	then              func()           // 问完了去做的事
}

func newPen(lib Library) *pen {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	return &pen{lib: lib, id: ui.NewSignal[int64](0), title: text(), when: text(), body: text(), asking: ui.NewSignal(false)}
}

// on 报告是不是正改着 id，绑定里读会跟着变。
func (p *pen) on(id int64) bool { return p.id.Get() == id }

func (p *pen) edit(id int64) {
	t, err := p.lib.Text(id)
	if err != nil {
		kit.Tell(locales.CommonNotOpened(), err)
		return
	}
	p.start(id, t, t)
}

// start 开始改，写着的字是 now，存着的是 was。
func (p *pen) start(id int64, was, now Text) {
	p.was = was
	p.title.Set(now.Title)
	p.when.Set(now.When)
	p.body.Set(now.Body)
	p.id.Set(id)
}

func (p *pen) stop() { p.id.Set(0) }

// text 是写成这样了。改不了的几样照原来的。
func (p *pen) text() Text {
	t := p.was
	t.Title, t.When, t.Body = p.title.Peek(), p.when.Peek(), p.body.Peek()
	return t
}

func (p *pen) changed() bool { return p.id.Peek() != 0 && !same(p.text(), p.was) }

func same(a, b Text) bool {
	if len(a.Files) == 0 && len(b.Files) == 0 {
		a.Files, b.Files = nil, nil
	}
	return reflect.DeepEqual(a, b)
}

// lacking 是有一样空着，存不了。
func (p *pen) lacking() bool {
	return blank(p.title.Get()) || blank(p.when.Get()) || blank(p.body.Get())
}

// save 存下，返回存成了没有。没改过的不写库。改的这会儿它在别处也被改过的，不盖掉，说清楚，字还留着。
func (p *pen) save() bool {
	id := p.id.Peek()
	if id == 0 || ui.Untrack(p.lacking) { // 按 ⌘S 也走这里
		return false
	}
	if p.changed() {
		now, err := p.lib.Text(id)
		switch {
		case err != nil:
		case !same(now, p.was):
			err = changedMeanwhile{}
		default:
			err = p.lib.Update(id, p.text())
		}
		if err != nil {
			kit.Tell(locales.SkillsNotSaved(), err)
			return false
		}
	}
	p.stop()
	return true
}

type changedMeanwhile struct{}

func (changedMeanwhile) Error() string { return locales.SkillsChangedMeanwhile() }

// cancel 不改了。写过字的给一条能回来接着写的提示，back 回到那个技能。
func (p *pen) cancel(back func(id int64)) {
	id, lost, now := p.id.Peek(), p.changed(), p.text()
	p.stop()
	if !lost {
		return
	}
	ui.Current().ToastAction(locales.SkillsUnsaved(), locales.SkillsResume(), func() {
		p.leave(func() {
			was, err := p.lib.Text(id) // 可能又变过了，接着写是看过以后的事
			if err != nil {
				kit.Tell(locales.CommonNotOpened(), err)
				return
			}
			back(id)
			p.start(id, was, now)
		})
	})
}

// leave 是要离开正改着的这一页：没有没存的当场做 then，有就先问。
func (p *pen) leave(then func()) {
	if !p.changed() {
		p.stop()
		then()
		return
	}
	p.then = then
	p.asking.Set(true)
}

// question 是没存就要走时问的那个小窗口。
func (p *pen) question() {
	kit.Dialog(p.asking, theme.SheetWidth, func(panel ui.Element) {
		title := locales.SkillsLeaveTitle(kit.Fold(p.was.Title, 20))
		panel.Label(title)
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		go_ := func() {
			p.asking.Set(false)
			p.then()
		}
		kit.Choices(func(big kit.Large) {
			big.Button(locales.SkillsLeaveDrop(), kit.Plain, func() { p.stop(); go_() })
			ui.Spacer()
			big.Button(locales.CommonCancel(), kit.Plain, func() { p.asking.Set(false) })
			big.Button(locales.CommonSave(), kit.Prominent, func() {
				if p.save() {
					go_()
					return
				}
				p.asking.Set(false) // 没存成的话在提示条里，字还在底下
			}).Disabled(p.lacking)
		})
	})
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }
