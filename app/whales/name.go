package whales

import (
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// form 是改一个目标的两格：代号，目标那一句。小窗口里和对话里那一行都用它。
// 鲸鱼没有自己的名字，用的就是它守的目标的代号。只有小鲸有名字，那一格叫「名字」。
// 小窗口里目标底下还有它怎么才算，挑了哪一种，再底下一格写那一种的样子。小鲸的目标一直守着，没有这两格。
type form struct {
	r            *Roster
	was          Whale // 打开时的样子，存好一样换一样
	name, duty   *ui.Signal[string]
	kind         *ui.Signal[Kind]
	doneWhen     *ui.Signal[string]
	wrong        *ui.Signal[string]
	done, cancel func()
}

func newForm(r *Roster, id int64, done func()) *form {
	k := r.Peek(id)
	return &form{r: r, was: k, name: ui.NewSignal(k.Name), duty: ui.NewSignal(k.Duty), kind: ui.NewSignal(k.Kind), doneWhen: ui.NewSignal(k.DoneWhen),
		wrong: ui.NewSignal(""), done: done, cancel: done}
}

// ready 报告能不能存：代号不能空着，也不能宽过左栏的一行。
func (f *form) ready() bool {
	name := strings.TrimSpace(f.name.Get())
	return name != "" && !tooWide(name)
}

// tooWide 报告一个代号放不放得进左栏的一行，汉字算两格。
func tooWide(name string) bool { return engine.NameWidth(name) > engine.MaxNameWidth }

// save 只存你改过的那几样，你没动的它这时候自己换了，不会被写回去。
// 没存成就把原因写在底下，写的字都留着，再按一次接着存剩下的。
func (f *form) save() {
	if f.keep() {
		f.done()
	}
}

func (f *form) keep() bool {
	name, duty := strings.TrimSpace(f.name.Peek()), strings.Join(strings.Fields(f.duty.Peek()), " ")
	if name == "" || tooWide(name) {
		return false
	}
	var err error
	if name != f.was.Name {
		if err = f.r.Pod.Rename(f.was.ID, name); err == nil {
			f.was.Name = name
		}
	}
	if err == nil && duty != f.was.Duty {
		if err = f.r.Pod.SetDuty(f.was.ID, duty); err == nil {
			f.was.Duty = duty
		}
	}
	kind, doneWhen := f.kind.Peek(), strings.Join(strings.Fields(f.doneWhen.Peek()), " ")
	if err == nil && (kind != f.was.Kind || doneWhen != f.was.DoneWhen) {
		if err = f.r.Pod.SetCounts(f.was.ID, kind, doneWhen); err == nil {
			f.was.Kind, f.was.DoneWhen = kind, doneWhen
		}
	}
	f.r.Refresh() // 不等通知绕回来
	if err != nil {
		f.wrong.Set(err.Error())
	}
	return err == nil
}

// choices 是底下的两颗按钮。小窗口里和卡片里大小不一样，用哪一档由 button 定。
func (f *form) choices(button func(label string, k kit.Kind, do func()) ui.Element) {
	button(locales.CommonCancel(), kit.Plain, f.cancel)
	button(locales.CommonSave(), kit.Prominent, f.save).Disabled(func() bool { return !f.ready() })
}

// above 是格名写在格子上面的一格。只有对话里就地改的那张卡片用它：卡片窄，左边排不下一列格名。
func above(what string, fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS)).Children(func() {
		ui.Text(what).Style(theme.Note)
		fn()
	})
}

// beside 是小窗口里的一格，和别的填表窗口一样，格名在左边。
func beside(what string, fn func()) { kit.Slot(what, "", fn) }

// fields 是那两格，回车都是存。asked 说格名摆在哪，onDuty 是光标先落在目标那一格。
func (f *form) fields(asked func(what string, fn func()), onDuty bool) {
	f.named(asked, onDuty)
	f.goal(asked, onDuty)
}

// sheet 是小窗口里的格子。改的是目标：代号、目标那一句、它怎么才算，是一组。
// 小鲸守的是你，它的名字是它自己的，和目标隔开一段，分两组。
func (f *form) sheet(onDuty, main bool) {
	f.named(beside, onDuty)
	if !main {
		f.goal(beside, onDuty)
		f.howItCounts(beside)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.MD), s.PaddingTop(theme.LG-theme.MD)).Children(func() {
		f.goal(beside, onDuty)
	})
}

// named 是代号那一格，小鲸的是名字。回车就是存。写得宽过左栏的一行，底下当场说，存不了。
func (f *form) named(asked func(what string, fn func()), onDuty bool) {
	what := locales.WhaleFieldCodename()
	if f.was.Main {
		what = locales.CommonFieldName()
	}
	asked(what, func() {
		in := kit.Field(f.name, "").MaxLength(engine.MaxNameWidth).OnSubmit(f.save)
		in.Label(what).Style(s.Width(s.Fill))
		if !onDuty {
			in.AutoFocus()
		}
	})
	ui.Watch(func() bool { return tooWide(strings.TrimSpace(f.name.Get())) }, func(over, _ bool) {
		switch {
		case over:
			f.wrong.Set(locales.OneThingNameTooLong())
		case f.wrong.Peek() == locales.OneThingNameTooLong():
			f.wrong.Set("")
		}
	})
}

// goal 是目标那一句，一句话的事，回车就是写完了。
func (f *form) goal(asked func(what string, fn func()), onDuty bool) {
	asked(locales.WhaleJob(), func() {
		in := kit.Area(f.duty, "", theme.AreaShort).OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == 0 { // 一句话的事，回车就是写完了
				f.save()
				return true
			}
			return false
		})
		in.Label(locales.WhaleJob())
		if onDuty {
			end := utf8.RuneCountInString(f.duty.Peek())
			in.SetTextSelection(end, end)
			in.AutoFocus()
		}
	})
}

// howItCounts 是目标底下的两格：怎么才算（三种里挑一种，菜单里第二行写有没有终点），挑了以后底下一格写那一种的样子。
// 那一格没有自己的格名，和怎么才算的菜单对齐，看得出是它底下的。空着时框里写要填什么，读屏念的也是这一句。
// 没定、也没写过的，没有那一格。
func (f *form) howItCounts(asked func(what string, fn func())) {
	asked(locales.GoalCountsField(), func() {
		kit.PopUp(locales.GoalCountsField(), func() string { return f.kind.Get().Name() }, func(m *ui.Menu) {
			for _, k := range Kinds {
				it := kit.Pick(m, k.Name(), f.kind.Peek() == k, func() { f.kind.Set(k) })
				if d := k.Detail(); d != "" {
					it.Subtitle(d)
				}
			}
		})
	})
	looks := func() string {
		k := f.kind.Get()
		if k == Unknown && f.doneWhen.Get() == "" {
			return ""
		}
		if k == Unknown { // 写过却没定是哪一种：照有终点的说
			k = YouSay
		}
		return k.looks()
	}
	ui.DynamicOn(looks, func(what string) {
		if what == "" {
			return
		}
		ui.Column().Style(s.Width(s.Fill), kit.Grow).Children(func() {
			asked("", func() {
				kit.Area(f.doneWhen, what, theme.AreaShort).MaxLength(engine.MaxDoneWhen).Label(what)
			})
		})
	})
}

// Editing 是编辑一头鲸鱼的那个小窗口，菜单里叫「编辑…」。
type Editing struct {
	Open   *ui.Signal[bool]
	id     int64
	onDuty bool
}

// NewEditing 做一个关着的。
func NewEditing() *Editing { return &Editing{Open: ui.NewSignal(false)} }

// Edit 改一头鲸鱼，EditDuty 光标直接落在目标那一格。
func (e *Editing) Edit(k Whale)     { e.start(k, false) }
func (e *Editing) EditDuty(k Whale) { e.start(k, true) }

func (e *Editing) start(k Whale, onDuty bool) {
	e.id, e.onDuty = k.ID, onDuty
	e.Open.Set(true)
}

// EditDialog 画这个窗口。只改这头鲸鱼和它的目标，归档在左栏右键和菜单栏里。
func EditDialog(e *Editing, r *Roster) {
	kit.Dialog(e.Open, theme.EditorWidth, func(panel ui.Element) {
		k := r.Peek(e.id)
		f := newForm(r, e.id, func() { e.Open.Set(false) })
		title := locales.CommonEditTitle(k.Name)
		panel.Label(title)
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		kit.Fields(panel, title, f.save, func() { f.sheet(e.onDuty, k.Main) })
		kit.Wrong(f.wrong)
		kit.Choices(func(big kit.Large) {
			ui.Spacer()
			f.choices(big.Button)
		})
	})
}
