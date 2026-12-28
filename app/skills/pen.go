package skills

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// pen 是写技能的小窗口，新写和改已有的共用。写的东西存下才算数，中途走开能接着写。
type pen struct {
	lib  Library
	pick func() []string

	open              *ui.Signal[bool]
	id                int64 // 0 是新的
	was               Text  // 打开时的样子
	title, when, body *ui.Signal[string]
	name              *ui.Signal[string]
	files             *ui.Signal[[]File]
	failed            *ui.Signal[string]
	more              *ui.Signal[bool]
	kept              bool // 没有要接着写的：存下了，或者关掉时问过了
}

func newPen(lib Library, pick func() []string) *pen {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	return &pen{lib: lib, pick: pick, kept: true, open: ui.NewSignal(false), more: ui.NewSignal(false), title: text(), when: text(), body: text(), name: text(), failed: text(), files: ui.NewSignalFunc([]File(nil), nil)}
}

func (p *pen) fresh() { p.start(0, Text{}, Text{}) }

func (p *pen) edit(id int64) {
	t, err := p.lib.Text(id)
	if err != nil {
		kit.Tell(locales.SkillFormNotOpened(), err)
		return
	}
	p.start(id, t, t)
}

// start 打开窗口，填上 now，was 是存着的样子。
func (p *pen) start(id int64, was, now Text) {
	if p.open.Peek() { // 正写着别的，不能盖掉
		return
	}
	p.id, p.was, p.kept = id, was, false
	p.title.Set(now.Title)
	p.when.Set(now.When)
	p.body.Set(now.Body)
	p.name.Set(now.Name)
	p.files.Set(slices.Clone(now.Files))
	p.more.Set(false)
	p.failed.Set("")
	p.open.Set(true)
}

func (p *pen) text() Text {
	return Text{Name: p.name.Peek(), Title: p.title.Peek(), When: p.when.Peek(), Body: p.body.Peek(), Files: p.files.Peek()}
}

func (p *pen) changed() bool {
	now, was := p.text(), p.was
	if len(now.Files) == 0 && len(was.Files) == 0 {
		now.Files, was.Files = nil, nil
	}
	return !reflect.DeepEqual(now, was)
}

// offer 有写了没存的，给一条能回来接着写的提示。
func (p *pen) offer(c *ui.Context) {
	if p.kept || !p.changed() {
		return
	}
	id, was, now := p.id, p.was, p.text()
	c.ToastAction(locales.SkillFormUnsaved(), locales.SkillFormResume(), func() { p.start(id, was, now) })
}

// dialog 画这个窗口，done 收到存下的那个。
func (p *pen) dialog(done func(id int64)) {
	c := ui.Current()
	// 没存就关了，不拦着问，给一条能回来接着写的提示。
	ui.Watch(p.open.Get, func(on, shown bool) {
		if !on && shown {
			p.offer(c)
			p.kept = true
		}
	})
	// 写着的时候窗口关了，再打开也给这一条。没理它，下次打开还有，直到又写起来。
	c.Post(func() {
		if !p.open.Peek() {
			p.offer(c)
		}
	})
	kit.Dialog(p.open, theme.EditorWidth, func(panel ui.Element) {
		title, verb := locales.SkillFormNew(), locales.CommonCreate()
		if p.id != 0 {
			title, verb = locales.CommonEditTitle(kit.Fold(p.was.Title, 20)), locales.CommonSave()
		}
		lacking := func() bool { return blank(p.title.Get()) || blank(p.when.Get()) || blank(p.body.Get()) }
		save := func() {
			if ui.Untrack(lacking) { // 按回车也走这里
				return
			}
			id, err := p.id, error(nil)
			if id == 0 {
				id, err = p.lib.Create(p.text(), true) // 你自己写的，每头鲸鱼都用得上
			} else {
				err = p.lib.Update(id, p.text())
			}
			if err != nil {
				p.failed.Set(err.Error())
				if p.name.Peek() != "" { // 可能就是短名不行，得看得见才改得了
					p.more.Set(true)
				}
				return
			}
			p.kept = true
			p.open.Set(false)
			done(id)
		}
		panel.Label(title)
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		kit.Fields(panel, title, save, func() {
			kit.Slot(locales.CommonFieldName(), "", func() {
				kit.Field(p.title, locales.SkillFormNameHint()).OnSubmit(save).Label(locales.CommonFieldName()).AutoFocus().Style(s.Width(s.Fill))
			})
			kit.Slot(locales.SkillFormWhen(), locales.SkillFormWhenDetail(), func() {
				kit.Area(p.when, locales.SkillFormWhenHint(), theme.AreaShort).Label(locales.SkillFormWhen())
			})
			kit.Slot(locales.SkillFormHow(), "", func() {
				kit.Area(p.body, locales.SkillFormHowHint(), theme.AreaTall).Label(locales.SkillFormHow())
			})
			p.enclosed()
			kit.More(p.more, func() {
				kit.Slot(locales.CommonFieldShortName(), locales.CommonShortNameHint(), func() {
					kit.Field(p.name, locales.SkillFormShortHint()).OnSubmit(save).Label(locales.CommonFieldShortName()).Style(s.Width(s.Fill))
				})
			})
		})
		kit.Wrong(p.failed)
		kit.Choices(func(big kit.Large) {
			big.Button(locales.CommonCancel(), kit.Plain, func() { p.open.Set(false) })
			big.Button(verb, kit.Prominent, save).Disabled(lacking)
		})
	})
}

// enclosed 是随带的文件：脚本、参考、模板。
func (p *pen) enclosed() {
	c := ui.Current()
	if p.pick == nil && len(p.files.Peek()) == 0 {
		return
	}
	kit.Slot(locales.SkillFormFiles(), "", func() {
		kit.Panel(func() {
			ui.Show(func() bool { return len(p.files.Get()) > 0 }, func() {
				ui.For(ui.NewMemoFunc(func() []string {
					var out []string
					for _, f := range p.files.Get() {
						out = append(out, f.Path)
					}
					return out
				}, nil), func(path string) string { return path }, func(path string) {
					at := func() int {
						return slices.IndexFunc(p.files.Peek(), func(f File) bool { return f.Path == path })
					}
					attached(p.files.Peek()[at()], func() { i := at(); p.files.Set(slices.Delete(slices.Clone(p.files.Peek()), i, i+1)) })
				})
			})
			if p.pick == nil {
				return
			}
			kit.AddLine(locales.SkillFormAddFiles(), func() {
				go func() {
					paths := p.pick()
					c.Post(func() { p.enclose(paths) })
				}()
			})
		})
	})
}

// enclose 把选来的文件读进来，同名的换掉旧的。
func (p *pen) enclose(paths []string) {
	all := slices.Clone(p.files.Peek())
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			p.failed.Set(locales.SkillFormFileUnreadable(filepath.Base(path)))
			continue
		}
		f := File{Path: filepath.Base(path), Content: content}
		if i := slices.IndexFunc(all, func(o File) bool { return o.Path == f.Path }); i >= 0 {
			all[i] = f
		} else {
			all = append(all, f)
		}
	}
	p.files.Set(all)
}
