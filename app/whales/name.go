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

// form 是改一头鲸鱼的两格：名字，目标。什么都接的那头只有名字。小窗口里和对话里那一行都用它。
// 小窗口里目标底下还收着「更多」：目标是哪一种，怎么算成。
type form struct {
	r            *Roster
	was          Whale // 打开时的样子，存好一样换一样
	name, duty   *ui.Signal[string]
	kind         *ui.Signal[Kind]
	doneWhen     *ui.Signal[string]
	more         *ui.Signal[bool] // nil 是没有「更多」
	wrong        *ui.Signal[string]
	done, cancel func()
}

func newForm(r *Roster, id int64, done func()) *form {
	k := r.Peek(id)
	return &form{r: r, was: k, name: ui.NewSignal(k.Name), duty: ui.NewSignal(k.Duty), kind: ui.NewSignal(k.Kind), doneWhen: ui.NewSignal(k.DoneWhen),
		wrong: ui.NewSignal(""), done: done, cancel: done}
}

// ready 报告能不能存，名字不能空着。
func (f *form) ready() bool { return strings.TrimSpace(f.name.Get()) != "" }

// save 只存你改过的那几样，你没动的它这时候自己换了，不会被写回去。
// 没存成就把原因写在底下，写的字都留着，再按一次接着存剩下的。
func (f *form) save() {
	if f.keep() {
		f.done()
	}
}

func (f *form) keep() bool {
	name, duty := strings.TrimSpace(f.name.Peek()), strings.Join(strings.Fields(f.duty.Peek()), " ")
	if name == "" {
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
	asked(locales.CommonFieldName(), func() {
		in := kit.Field(f.name, "").MaxLength(engine.MaxName).OnSubmit(f.save)
		in.Label(locales.CommonFieldName()).Style(s.Width(s.Fill))
		if !onDuty {
			in.AutoFocus()
		}
	})
	if f.was.Aims() {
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
		if f.more != nil {
			kit.More(f.more, func() { f.counts(asked) })
		}
	}
}

// counts 是「更多」里的两格：哪一种，怎么算成。一直守着的那一格叫「怎么算守住」。
func (f *form) counts(asked func(what string, fn func())) {
	asked(locales.GoalKind(), func() {
		kit.PopUp(locales.GoalKind(), func() string { return f.kind.Get().Name() }, func(m *ui.Menu) {
			for _, k := range Kinds {
				kit.Pick(m, k.Name(), f.kind.Peek() == k, func() { f.kind.Set(k) })
			}
		})
	})
	label := func() string {
		if f.kind.Get() == Kept {
			return locales.GoalKeptWhen()
		}
		return locales.GoalDoneWhen()
	}
	ui.DynamicOn(label, func(what string) {
		asked(what, func() {
			kit.Area(f.doneWhen, "", theme.AreaShort).MaxLength(engine.MaxDoneWhen).Label(what)
		})
	})
}

// Editing 是「编辑鲸鱼…」那个小窗口。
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

// EditDialog 画这个窗口。
// 左下角是归档，改了一半的先存好。
func EditDialog(e *Editing, r *Roster, do Actions) {
	kit.Dialog(e.Open, theme.EditorWidth, func(panel ui.Element) {
		k := r.Peek(e.id)
		f := newForm(r, e.id, func() { e.Open.Set(false) })
		f.more = ui.NewSignal(k.Kind != Unknown || k.DoneWhen != "")
		title := locales.CommonEditTitle(k.Name)
		panel.Label(title)
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		kit.Fields(panel, title, func() { f.fields(beside, e.onDuty) })
		kit.Wrong(f.wrong)
		kit.Choices(func(big kit.Large) {
			if !k.Main {
				put, away := do.Archive, locales.MenuArchive()
				if k.Archived {
					put, away = do.Unarchive, locales.MenuUnarchive()
				}
				big.Button(away, kit.Plain, func() {
					if f.keep() {
						f.done()
						put(r.Peek(k.ID))
					}
				}).Disabled(func() bool { return !f.ready() })
				ui.Spacer()
			}
			f.choices(big.Button)
		})
	})
}
