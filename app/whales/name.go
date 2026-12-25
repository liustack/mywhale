package whales

import (
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Naming 是新鲸鱼和编辑共用的小窗口：它叫什么，管什么事。头像跟着名字变。
type Naming struct {
	Open       *ui.Signal[bool]
	Name, Duty *ui.Signal[string]
	was        Whale // 零值是新鲸鱼。改名时长相不变
	onDuty     bool  // 光标先落在它管的事那一格
}

// NewNaming 做一个关着的。
func NewNaming() *Naming {
	return &Naming{Open: ui.NewSignal(false), Name: ui.NewSignal(""), Duty: ui.NewSignal("")}
}

// New 开始起一头新鲸鱼的名字，Edit 改一头已有的，EditDuty 直接去改它管的事。
func (n *Naming) New()             { n.start(Whale{}, false) }
func (n *Naming) Edit(k Whale)     { n.start(k, false) }
func (n *Naming) EditDuty(k Whale) { n.start(k, true) }

func (n *Naming) start(k Whale, onDuty bool) {
	n.was, n.onDuty = k, onDuty
	n.Name.Set(k.Name)
	n.Duty.Set(k.Duty)
	n.Open.Set(true)
}

// NameDialog 画这个窗口，done 收到定下来的那头。
func NameDialog(n *Naming, r *Roster, done func(id int64)) {
	kit.Dialog(n.Open, theme.SheetWidth, func(panel ui.Element) {
		name := func() string { return strings.TrimSpace(n.Name.Get()) }
		failed := ui.NewSignal("")
		look := func(name string) Look {
			if n.was.ID != 0 {
				return n.was.Look
			}
			return NewLook(name, ui.Untrack(r.Looks))
		}
		settle := func() {
			got, duty := strings.TrimSpace(n.Name.Peek()), strings.Join(strings.Fields(n.Duty.Peek()), " ")
			if got == "" {
				return
			}
			id := n.was.ID
			var err error
			if id == 0 {
				var k Whale
				k, err = r.Pod.Create(got, duty, look(got))
				id = k.ID
			} else {
				if got != n.was.Name {
					err = r.Pod.Rename(id, got)
				}
				if err == nil && duty != n.was.Duty {
					err = r.Pod.SetDuty(id, duty)
				}
			}
			if err != nil {
				failed.Set(err.Error())
				return
			}
			n.Open.Set(false)
			done(id)
		}
		title, verb, named, minds := locales.WhaleNew(), locales.CommonCreate(), locales.WhaleAskName(), locales.WhaleAskJob()
		if n.was.ID != 0 {
			title, verb, named, minds = locales.CommonEditTitle(n.was.Name), locales.CommonSave(), locales.CommonFieldName(), locales.WhaleJob()
		}
		panel.Label(title)
		kit.Aside(func() {
			ui.DynamicOn(func() string { return name() }, func(now string) {
				Face(look(now), now, func() State { return Idle }, theme.FaceBig)
			})
		}, title, func() {
			asked := func(what string, fn func()) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS)).Children(func() {
					ui.Text(what).Style(theme.Note)
					fn()
				})
			}
			asked(named, func() {
				f := kit.Field(n.Name, "").MaxLength(20).OnSubmit(settle)
				f.Label(locales.CommonFieldName()).Style(s.Width(s.Fill))
				if !n.onDuty {
					f.AutoFocus()
				}
			})
			asked(minds, func() {
				f := kit.Area(n.Duty, locales.WhaleAskJobHint(), theme.AreaShort).OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 { // 一句话的事，回车就是写完了
						settle()
						return true
					}
					return false
				})
				f.Label(minds)
				if n.onDuty {
					end := utf8.RuneCountInString(n.Duty.Peek())
					f.SetTextSelection(end, end)
					f.AutoFocus()
				}
			})
			kit.Refused(failed)
		})
		kit.Choices(func() {
			kit.Button(locales.CommonCancel(), kit.Plain, func() { n.Open.Set(false) })
			kit.Button(verb, kit.Prominent, settle).Disabled(func() bool { return name() == "" })
		})
	})
}
