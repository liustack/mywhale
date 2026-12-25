package skills

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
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
	kept              bool // 存下了，或者说好不要了
}

func newPen(lib Library, pick func() []string) *pen {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	return &pen{lib: lib, pick: pick, open: ui.NewSignal(false), more: ui.NewSignal(false), title: text(), when: text(), body: text(), name: text(), failed: text(), files: ui.NewSignalFunc([]File(nil), nil)}
}

func (p *pen) fresh() { p.start(0, Text{}, Text{}) }

func (p *pen) edit(id int64) {
	t, err := p.lib.Text(id)
	if err != nil {
		kit.Tell("打不开", err)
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

// dialog 画这个窗口，done 收到存下的那个。
func (p *pen) dialog(done func(id int64)) {
	c := ui.Current()
	// 没存就关了，不拦着问，给一条能回来接着写的提示。
	ui.Watch(p.open.Get, func(on, shown bool) {
		if on || !shown || p.kept || !p.changed() {
			return
		}
		id, was, now := p.id, p.was, p.text()
		c.ToastAction("刚才写的没存", "接着写", func() { p.start(id, was, now) })
	})
	kit.Dialog(p.open, theme.EditorWidth, func(panel ui.Element) {
		title, verb := "新技能", "创建"
		if p.id != 0 {
			title, verb = "编辑「"+kit.Fold(p.was.Title, 20)+"」", "存储"
		}
		save := func() {
			id, err := p.id, error(nil)
			if id == 0 {
				id, err = p.lib.Create(p.text(), false)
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
		kit.Fields(panel, title, func() {
			kit.Slot("名字", "", func() {
				kit.Field(p.title, "比如 周报").OnSubmit(save).Label("名字").AutoFocus().Style(s.Width(s.Fill))
			})
			kit.Slot("什么时候用", "鲸鱼只凭这一句决定要不要翻开它，说清楚是哪种事。", func() {
				kit.Area(p.when, "比如 写周报，或者汇总一周进展的时候", theme.AreaShort).OnSubmit(save).Label("什么时候用")
			})
			kit.Slot("怎么做", "", func() {
				kit.Area(p.body, "一步一步写。能用 Markdown", theme.AreaTall).OnSubmit(save).Label("怎么做")
			})
			p.enclosed()
			kit.More(p.more, func() {
				kit.Slot("短名", "鲸鱼叫它的名字，小写英文、数字和短横线。空着就自动起一个。", func() {
					kit.Field(p.name, "比如 weekly-report").OnSubmit(save).Label("短名").Style(s.Width(s.Fill))
				})
			})
		})
		kit.Wrong(p.failed)
		kit.Choices(func() {
			kit.Button("取消", kit.Plain, func() { p.open.Set(false) })
			kit.Button(verb, kit.Prominent, save).Disabled(func() bool { return blank(p.title.Get()) || blank(p.when.Get()) || blank(p.body.Get()) })
		})
	})
}

// enclosed 是随带的文件：脚本、参考、模板。
func (p *pen) enclosed() {
	c := ui.Current()
	if p.pick == nil && len(p.files.Peek()) == 0 {
		return
	}
	kit.Slot("随带的文件", "", func() {
		ui.Show(func() bool { return len(p.files.Get()) > 0 }, func() {
			kit.Panel(func() {
				kit.Rows(func() []string {
					var out []string
					for _, f := range p.files.Get() {
						out = append(out, f.Path)
					}
					return out
				}, theme.Lead, func(path string) {
					at := func() int {
						return slices.IndexFunc(p.files.Peek(), func(f File) bool { return f.Path == path })
					}
					attached(p.files.Peek()[at()], func() { i := at(); p.files.Set(slices.Delete(slices.Clone(p.files.Peek()), i, i+1)) })
				})
			})
		})
		if p.pick == nil {
			return
		}
		ui.Row().Children(func() {
			kit.SmallButton("添加文件…", func() {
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
			p.failed.Set("读不了「" + filepath.Base(path) + "」")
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
