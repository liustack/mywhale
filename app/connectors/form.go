package connectors

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// form 是填怎么连的小窗口，新接和改已有的共用。存下就自动试连。
type form struct {
	rack Rack
	pod  func() []whales.Whale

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
	everyone            *ui.Signal[bool]           // 新接的给谁用：所有鲸鱼
	given               *ui.Signal[map[int64]bool] // 和 everyone 不一样的那几头
	raise               func()                     // 把光标放进名字那一格，窗口画出来才有
	next                int64
	kept                bool            // 没有要接着填的：存下了，或者关掉时问过了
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

func newForm(rack Rack, pod func() []whales.Whale) *form {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	return &form{rack: rack, pod: pod, kept: true, everyone: ui.NewSignal(true), given: ui.NewSignalFunc(map[int64]bool(nil), nil), open: ui.NewSignal(false), config: text(), known: ui.NewSignal(false), more: ui.NewSignal(false), way: ui.NewSignal(byWeb), title: text(), url: text(), command: text(), name: text(), failed: text(), values: ui.NewSignalFunc([]*value(nil), nil)}
}

// fresh 新接一个，默认给所有鲸鱼，以后新建的也有。
func (f *form) fresh() {
	if f.open.Peek() {
		return
	}
	f.everyone.Set(true)
	f.given.Set(nil)
	f.start(0, Definition{Transport: Web}, Definition{Transport: Web})
}

// access 是新接的给谁用。选着玩的时候什么都没存，存下连接器以后才一起给出去。
func (f *form) access() whales.Access {
	return whales.Access{
		All:         f.pod,
		Everyone:    f.everyone.Get,
		SetEveryone: func(on bool) error { f.given.Set(nil); f.everyone.Set(on); return nil },
		On: func(id int64) bool {
			on, own := f.given.Get()[id]
			return on || !own && f.everyone.Get()
		},
		Set: func(id int64, on bool) error {
			given := maps.Clone(f.given.Peek())
			if given == nil {
				given = map[int64]bool{}
			}
			if given[id] = on; on == f.everyone.Peek() {
				delete(given, id)
			}
			f.given.Set(given)
			return nil
		},
	}
}

// usual 说新接的谁能用还是默认的样子：所有鲸鱼，谁都没单独拿掉。
func (f *form) usual() bool { return f.everyone.Peek() && len(f.given.Peek()) == 0 }

// share 把刚建好的给出去。没给成的说一声，窗口里写着的也是实情。
func (f *form) share(id int64) {
	for whale, on := range f.given.Peek() {
		kit.Tell(locales.CommonNotChanged(), f.rack.SetForWhale(id, whale, on))
	}
}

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
	f.more.Set(id == 0 && !f.usual()) // 回来接着填，改过谁能用的还摊开着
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
			ui.Row().Style(s.Height(theme.Pt(theme.HeightRegular)), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				kit.Icon(kit.SymFinish, theme.IconRow, theme.Secondary)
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

// offer 有填了没存的，给一条能回来接着填的提示。
func (f *form) offer(c *ui.Context) {
	if f.kept || !f.changed() {
		return
	}
	id, was, now := f.id, f.was, f.definition()
	c.ToastAction(locales.ConnectorFormUnsaved(), locales.ConnectorFormResume(), func() { f.start(id, was, now) })
}

// dialog 画这个窗口，done 收到存下的那个。
func (f *form) dialog(done func(id int64)) {
	c := ui.Current()
	// 没存就关了，不拦着问，给一条能回来接着填的提示。
	ui.Watch(f.open.Get, func(on, shown bool) {
		if !on && shown {
			f.offer(c)
			f.kept = true
		}
	})
	// 填着的时候窗口关了，再打开也给这一条。没理它，下次打开还有，直到又填起来。
	c.Post(func() {
		if !f.open.Peek() {
			f.offer(c)
		}
	})
	kit.Dialog(f.open, theme.EditorWidth, func(panel ui.Element) {
		title, verb := locales.ConnectorFormNew(), locales.ConnectorFormCreate()
		if f.id != 0 {
			title, verb = locales.CommonEditTitle(kit.Fold(f.was.Title, 20)), locales.ConnectorFormSave()
		}
		web := func() bool { return f.way.Get() == byWeb }
		lacking := func() bool {
			at := f.command.Get()
			if web() {
				at = f.url.Get()
			}
			return blank(f.title.Get()) || blank(at)
		}
		save := func() {
			if ui.Untrack(lacking) { // 按回车也走这里
				return
			}
			id, err := f.id, error(nil)
			if id == 0 {
				if id, err = f.rack.Add(f.definition(), f.everyone.Peek()); err == nil {
					f.share(id)
				}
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
		panel.Label(title)
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		kit.Fields(panel, title, save, func() {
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
				if f.id == 0 {
					kit.Slot(locales.ConnectorFormAccess(), "", func() { f.access().Menu() })
				}
				kit.Slot(locales.CommonFieldShortName(), locales.CommonShortNameHint(), func() {
					kit.Field(f.name, locales.ConnectorFormShortHint()).OnSubmit(save).Label(locales.CommonFieldShortName()).Style(s.Width(s.Fill))
				})
			})
		})
		kit.Wrong(f.failed)
		kit.Choices(func(big kit.Large) {
			big.Button(locales.CommonCancel(), kit.Plain, func() { f.open.Set(false) })
			big.Button(verb, kit.Prominent, save).Disabled(lacking)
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
				kit.TakeOut(func() string { return cmp.Or(strings.TrimSpace(v.name.Get()), locales.ConnectorFormSecretThis()) }, func() {
					f.values.Set(slices.DeleteFunc(slices.Clone(f.values.Peek()), func(o *value) bool { return o == v }))
				})
			})
		})
		kit.Panel(func() {
			kit.AddLine(locales.ConnectorFormSecretAdd(), func() {
				v := f.value(Value{}, false)
				if ui.Untrack(web) && len(f.values.Peek()) == 0 {
					v = f.value(Value{Name: "Authorization", Secret: true}, false)
				}
				v.next = true
				f.values.Set(append(slices.Clone(f.values.Peek()), v))
			})
		})
	})
}
