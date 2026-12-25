package connectors

import (
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// form 是填怎么连的小窗口，新接和改已有的共用。存下就自动试连。
type form struct {
	rack Rack

	open                *ui.Signal[bool]
	id                  int64      // 0 是新的
	was                 Definition // 打开时的样子
	way                 *ui.Signal[int]
	title, url, command *ui.Signal[string]
	name, failed        *ui.Signal[string]
	values              *ui.Signal[[]*value]
	next                int64
	kept                bool
	stored              map[string]bool // 钥匙串里已经有的，按名称
}

// value 是一个环境变量或请求头，正在填。
type value struct {
	key     int64
	name    *ui.Signal[string]
	value   *ui.Signal[string]
	secret  *ui.Signal[bool]
	decided bool // 你自己勾过或去掉过，不再替你猜
}

const (
	byWeb = iota
	byProgram
)

func newForm(rack Rack) *form {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	return &form{rack: rack, open: ui.NewSignal(false), way: ui.NewSignal(byWeb), title: text(), url: text(), command: text(), name: text(), failed: text(), values: ui.NewSignalFunc([]*value(nil), nil)}
}

func (f *form) fresh() { f.start(0, Definition{Transport: Web}, Definition{Transport: Web}) }

func (f *form) edit(c Connector) { f.start(c.ID, c.Definition, c.Definition) }

// start 打开窗口，填上 now，was 是存着的样子。
func (f *form) start(id int64, was, now Definition) {
	if f.open.Peek() { // 正填着别的，不能盖掉
		return
	}
	f.id, f.was, f.kept, f.stored = id, was, false, map[string]bool{}
	for _, v := range was.Values {
		if v.Secret {
			f.stored[v.Name] = true
		}
	}
	f.fill(now)
	f.failed.Set("")
	f.open.Set(true)
}

func (f *form) fill(d Definition) {
	f.way.Set(byWeb)
	if d.Transport == Program {
		f.way.Set(byProgram)
	}
	f.title.Set(d.Title)
	f.name.Set(d.Name)
	f.url.Set(d.URL)
	f.command.Set(line(d.Command, d.Args))
	var vs []*value
	for _, v := range d.Values {
		vs = append(vs, f.value(v, true))
	}
	f.values.Set(vs)
}

func (f *form) value(v Value, decided bool) *value {
	f.next++
	return &value{key: f.next, name: ui.NewSignal(v.Name), value: ui.NewSignal(v.Value), secret: ui.NewSignal(v.Secret), decided: decided}
}

// definition 是这会儿填着的。两边都空着的格子不算。
func (f *form) definition() Definition {
	d := Definition{Name: strings.TrimSpace(f.name.Peek()), Title: strings.TrimSpace(f.title.Peek())}
	if f.way.Peek() == byWeb {
		d.Transport, d.URL = Web, strings.TrimSpace(f.url.Peek())
	} else {
		d.Transport = Program
		if w := words(f.command.Peek()); len(w) > 0 {
			d.Command, d.Args = w[0], w[1:]
		}
	}
	for _, v := range f.values.Peek() {
		name := strings.TrimSpace(v.name.Peek())
		if name == "" && v.value.Peek() == "" {
			continue
		}
		d.Values = append(d.Values, Value{Name: name, Value: v.value.Peek(), Secret: v.secret.Peek()})
	}
	return d
}

func (f *form) changed() bool {
	now, was := f.definition(), f.was
	if len(now.Args) == 0 && len(was.Args) == 0 {
		now.Args, was.Args = nil, nil
	}
	return !reflect.DeepEqual(now, was)
}

// paste 接住各家文档里给的那段配置，一次把几格都填好。
func (f *form) paste(text string) bool {
	d, ok, err := pasted(text)
	if !ok {
		return false
	}
	if err != nil {
		f.failed.Set(err.Error())
		return true
	}
	if t := f.title.Peek(); strings.TrimSpace(t) != "" {
		d.Title = t
	}
	if n := f.name.Peek(); n != "" {
		d.Name = n
	}
	f.failed.Set("")
	f.fill(d)
	return true
}

// dialog 画这个窗口，done 收到存下的那个。
func (f *form) dialog(done func(id int64)) {
	c := ui.Current()
	// 没存就关了，不拦着问，给一条能回来接着填的提示。
	ui.Watch(f.open.Get, func(on, shown bool) {
		if on || !shown || f.kept || !f.changed() {
			return
		}
		id, was, now := f.id, f.was, f.definition()
		c.ToastAction("刚才填的没存", "接着填", func() { f.start(id, was, now) })
	})
	kit.Dialog(f.open, theme.EditorWidth, func(panel ui.Element) {
		title, verb := "新连接器", "创建并试连"
		if f.id != 0 {
			title, verb = "编辑「"+kit.Fold(f.was.Title, 20)+"」", "存储并试连"
		}
		save := func() {
			id, err := f.id, error(nil)
			if id == 0 {
				id, err = f.rack.Add(f.definition(), false)
			} else {
				err = f.rack.Update(id, f.definition())
			}
			if err != nil {
				f.failed.Set(err.Error())
				return
			}
			f.kept = true
			f.open.Set(false)
			done(id)
		}
		web := func() bool { return f.way.Get() == byWeb }
		panel.Label(title)
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		kit.Fields(panel, title, func() {
			kit.Slot("名字", "", func() {
				kit.Field(f.title, "比如 任务清单").OnPaste(f.paste).OnSubmit(save).Label("名字").AutoFocus().Style(s.Width(s.Fill))
			})
			kit.Slot("在哪", "", func() {
				ui.Row().Children(func() { kit.Segments(f.way, "在哪", "一个网址", "这台电脑上的程序") })
			})
			ui.Show(web, func() {
				kit.Slot("网址", "对方给的配置（JSON）能整段粘。", func() {
					kit.Field(f.url, "https://").OnPaste(f.paste).OnSubmit(save).Label("网址").Style(s.Width(s.Fill))
				})
			}, func() {
				kit.Slot("命令", "整行照抄，用你的身份在这台电脑上跑。对方给的配置（JSON）能整段粘。", func() {
					kit.Field(f.command, "npx -y …").OnPaste(f.paste).OnSubmit(save).Label("命令").Style(s.Width(s.Fill))
				})
			})
			f.cells(web, save)
			kit.Slot("短名", "鲸鱼叫它的名字，小写英文、数字和短横线。空着就自动起一个。", func() {
				kit.Field(f.name, "比如 issues").OnSubmit(save).Label("短名").Style(s.Width(s.Fill))
			})
		})
		kit.Wrong(f.failed)
		kit.Choices(func() {
			kit.Button("取消", kit.Plain, func() { f.open.Set(false) })
			kit.Button(verb, kit.Prominent, save).Disabled(func() bool {
				at := f.command.Get()
				if web() {
					at = f.url.Get()
				}
				return strings.TrimSpace(f.title.Get()) == "" || strings.TrimSpace(at) == ""
			})
		})
	})
}

// cells 是密钥和别的几格。密钥读不回来，存过的写明存着，空着就是不改。
func (f *form) cells(web func() bool, save func()) {
	kit.Slot(func() string {
		if web() {
			return "请求头"
		}
		return "环境变量"
	}, "勾上「密钥」的存进这台 Mac 的钥匙串，存好以后这里也看不到。", func() {
		ui.For(f.values, func(v *value) int64 { return v.key }, func(v *value) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				kit.Field(v.name, "名称").OnChange(func() {
					if !v.decided {
						v.secret.Set(secretive(v.name.Peek()))
					}
				}).OnSubmit(save).Label("名称").Style(s.Width(theme.Pt(theme.SecretName)), s.Shrink(0))
				kit.Field(v.value, "").Password(v.secret.Get).Placeholder(func() string {
					if v.secret.Get() && f.stored[strings.TrimSpace(v.name.Get())] {
						return "已经存着，空着就不改"
					}
					return "内容"
				}).OnSubmit(save).Label(func() string { return v.name.Get() + " 的内容" }).Style(s.Grow(1), s.MinWidth(0))
				kit.Check(v.secret, "密钥", func() { v.decided = true })
				kit.IconButton("minus.circle", "去掉这一格", func() {
					f.values.Set(slices.DeleteFunc(slices.Clone(f.values.Peek()), func(o *value) bool { return o == v }))
				})
			})
		})
		ui.Row().Children(func() {
			kit.SmallButton("加一个", func() {
				v := Value{}
				if ui.Untrack(web) && len(f.values.Peek()) == 0 {
					v = Value{Name: "Authorization", Secret: true}
				}
				f.values.Set(append(slices.Clone(f.values.Peek()), f.value(v, false)))
			}).Label(func() string {
				if web() {
					return "加一个请求头"
				}
				return "加一个环境变量"
			})
		})
	})
}
