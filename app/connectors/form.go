package connectors

import (
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// form 是填怎么连的小窗口，新接和改已有的共用。存下就自动试连。
type form struct {
	rack Rack

	open                *ui.Signal[bool]
	id                  int64      // 0 是新的
	was                 Definition // 打开时的样子
	way                 *ui.Signal[int]
	config              *ui.Signal[string] // 粘配置的大框
	known               *ui.Signal[bool]   // 照配置填好了，大框收成一行
	more                *ui.Signal[bool]
	title, url, command *ui.Signal[string]
	name, failed        *ui.Signal[string]
	values              *ui.Signal[[]*value]
	raise               func() // 把光标放进名字那一格，窗口画出来才有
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
	decided bool   // 你自己勾过或去掉过，不再替你猜
	held    bool   // 配置里这一格是占位子的，等你填
	before  string // 你填的前面要替你写上的，比如 Bearer
	next    bool   // 画出来就把光标放进去
}

// filled 是填着的内容，占位子前面照抄的字补上。自己写了的不重复。
func (v *value) filled() string {
	now := v.value.Peek()
	if now == "" || len(now) >= len(v.before) && strings.EqualFold(now[:len(v.before)], v.before) {
		return now
	}
	return v.before + now
}

const (
	byWeb = iota
	byProgram
)

func newForm(rack Rack) *form {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	return &form{rack: rack, open: ui.NewSignal(false), config: text(), known: ui.NewSignal(false), more: ui.NewSignal(false), way: ui.NewSignal(byWeb), title: text(), url: text(), command: text(), name: text(), failed: text(), values: ui.NewSignalFunc([]*value(nil), nil)}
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
	f.config.Set("")
	f.known.Set(false)
	f.more.Set(false)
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
		d.Values = append(d.Values, Value{Name: name, Value: v.filled(), Secret: v.secret.Peek()})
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

// paste 接住对方给的那一段，一次把几格都填好，光标放到还缺的那一格。
func (f *form) paste(text string) bool {
	d, before, ok, err := read(text)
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
	short := false
	for _, v := range f.values.Peek() {
		if lead, held := before[v.name.Peek()]; held {
			v.held, v.before, v.next = true, lead, !short
			short = true
		}
	}
	f.config.Set("")
	f.known.Set(true)
	if !short {
		f.raise()
	}
	return true
}

// source 是新接时的第一格：对方给的配置粘在这里，底下几格就自己填好。
func (f *form) source() {
	kit.Slot(locales.ConnectorFormConfig(), "", func() {
		ui.Show(f.known, func() {
			ui.Row().Style(s.Height(theme.Pt(theme.FieldHeight)), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				kit.Icon("checkmark.circle", theme.IconBar, theme.Secondary)
				ui.Text(locales.ConnectorFormFilled()).Style(theme.Body, s.Grow(1)).Role(ui.RoleStatus)
				kit.Button(locales.ConnectorFormOther(), kit.Plain, func() { f.known.Set(false) })
			})
		}, func() {
			kit.Area(f.config, locales.ConnectorFormPaste(), theme.AreaMiddle).OnPaste(func(text string) bool {
				if f.paste(text) {
					return true
				}
				if !blank(text) {
					f.failed.Set(errUnknown.Error())
				}
				return false
			}).Label(locales.ConnectorFormConfig()).AutoFocus()
			ui.Text(locales.ConnectorFormPasteDetail()).Style(theme.Note, s.LineHeight(theme.LeadPassage))
		})
	})
	// 拖进来的、一个字一个字打的，凑成一段能认的也算。
	ui.Watch(f.config.Get, func(now, _ string) {
		if _, _, ok, err := pasted(now); ok && err == nil {
			f.paste(now)
		}
	})
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }

// dialog 画这个窗口，done 收到存下的那个。
func (f *form) dialog(done func(id int64)) {
	c := ui.Current()
	// 没存就关了，不拦着问，给一条能回来接着填的提示。
	ui.Watch(f.open.Get, func(on, shown bool) {
		if on || !shown || f.kept || !f.changed() {
			return
		}
		id, was, now := f.id, f.was, f.definition()
		c.ToastAction(locales.ConnectorFormUnsaved(), locales.ConnectorFormResume(), func() { f.start(id, was, now) })
	})
	kit.Dialog(f.open, theme.EditorWidth, func(panel ui.Element) {
		title, verb := locales.ConnectorFormNew(), locales.ConnectorFormCreate()
		if f.id != 0 {
			title, verb = locales.CommonEditTitle(kit.Fold(f.was.Title, 20)), locales.ConnectorFormSave()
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
				if f.name.Peek() != "" { // 可能就是短名不行，得看得见才改得了
					f.more.Set(true)
				}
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
			if f.id == 0 {
				f.source()
			}
			kit.Slot(locales.CommonFieldName(), "", func() {
				field := kit.Field(f.title, locales.ConnectorFormNameHint()).OnPaste(f.paste).OnSubmit(save)
				field.Label(locales.CommonFieldName()).Style(s.Width(s.Fill))
				if f.id != 0 {
					field.AutoFocus()
				}
				f.raise = func() { field.Focus() }
			})
			kit.Slot(locales.ConnectorFormWhere(), "", func() {
				ui.Row().Children(func() {
					kit.Segments(f.way, locales.ConnectorFormWhere(), locales.ConnectorFormWeb(), locales.ConnectorFormLocal())
				})
			})
			ui.Show(web, func() {
				kit.Slot(locales.ConnectorFormAddress(), "", func() {
					kit.Field(f.url, "https://").OnPaste(f.paste).OnSubmit(save).Label(locales.ConnectorFormAddress()).Style(s.Width(s.Fill))
				})
			}, func() {
				kit.Slot(locales.ConnectorFormCommand(), locales.ConnectorFormCommandDetail(), func() {
					kit.Field(f.command, "npx -y …").OnPaste(f.paste).OnSubmit(save).Label(locales.ConnectorFormCommand()).Style(s.Width(s.Fill))
				})
			})
			f.cells(web, save)
			kit.More(f.more, func() {
				kit.Slot(locales.CommonFieldShortName(), locales.CommonShortNameHint(), func() {
					kit.Field(f.name, locales.ConnectorFormShortHint()).OnSubmit(save).Label(locales.CommonFieldShortName()).Style(s.Width(s.Fill))
				})
			})
		})
		kit.Wrong(f.failed)
		kit.Choices(func(big kit.Large) {
			big.Button(locales.CommonCancel(), kit.Plain, func() { f.open.Set(false) })
			big.Button(verb, kit.Prominent, save).Disabled(func() bool {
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
	kit.Slot(locales.ConnectorFormSecrets(), locales.ConnectorFormSecretsDetail(), func() {
		ui.For(f.values, func(v *value) int64 { return v.key }, func(v *value) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				name := kit.Field(v.name, locales.ConnectorFormSecretName()).OnChange(func() {
					if !v.decided {
						v.secret.Set(secretive(v.name.Peek()))
					}
				}).OnSubmit(save)
				name.Label(locales.ConnectorFormSecretName()).Style(s.Width(theme.Pt(theme.SecretName)), s.Shrink(0))
				content := kit.Field(v.value, "").Password(v.secret.Get).Placeholder(func() string {
					switch {
					case v.secret.Get() && f.stored[strings.TrimSpace(v.name.Get())]:
						return locales.ConnectorFormSecretKept()
					case v.held:
						return locales.ConnectorFormSecretYours()
					}
					return locales.ConnectorFormSecretValue()
				}).OnSubmit(save)
				content.Label(func() string { return locales.ConnectorFormSecretValueOf(v.name.Get()) }).Style(s.Grow(1), s.MinWidth(0))
				if v.next {
					v.next = false
					if blank(v.name.Peek()) {
						name.AutoFocus()
					} else {
						content.AutoFocus()
					}
				}
				kit.Check(v.secret, locales.ConnectorFormSecret(), func() { v.decided = true })
				kit.IconButton("minus.circle", locales.ConnectorFormSecretRemove(), func() {
					f.values.Set(slices.DeleteFunc(slices.Clone(f.values.Peek()), func(o *value) bool { return o == v }))
				})
			})
		})
		ui.Row().Children(func() {
			kit.Button(locales.ConnectorFormSecretAdd(), kit.Plain, func() {
				v := f.value(Value{}, false)
				if ui.Untrack(web) && len(f.values.Peek()) == 0 {
					v = f.value(Value{Name: "Authorization", Secret: true}, false)
				}
				v.next = true
				f.values.Set(append(slices.Clone(f.values.Peek()), v))
			}).Label(locales.ConnectorFormSecretAddLabel())
		})
	})
}
