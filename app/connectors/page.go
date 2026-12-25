package connectors

import (
	"net/url"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// Sockets 是设置里的连接器和浏览器两页。它比窗口长命，填到一半关了窗口，再打开还在填。
type Sockets struct {
	rack Rack
	pod  func() []whales.Whale
	now  func() time.Time

	at        *ui.Signal[int64] // 正看着哪一个，0 是在列表
	last      int64             // 刚从哪一个退回来，焦点回到它那一行
	list, one *ui.ScrollState
	web       *ui.ScrollState
	form      *form
	doomed    *ui.Signal[bool] // 问着要不要删
	beat      kit.Beat
}

// NewSockets 做一个。
func NewSockets(rack Rack, pod func() []whales.Whale, now func() time.Time) *Sockets {
	return &Sockets{rack: rack, pod: pod, now: now, at: ui.NewSignal[int64](0), list: ui.NewScrollState(), one: ui.NewScrollState(), web: ui.NewScrollState(),
		form: newForm(rack), doomed: ui.NewSignal(false), beat: kit.NewBeat()}
}

// all、use 同 Rack 里的，绑定里读会跟着变。
func (k *Sockets) all() []Connector { k.beat.Heed(); return k.rack.Connectors() }

func (k *Sockets) use(id, whale int64) Use {
	k.beat.Heed()
	all := k.rack.OfWhale(whale)
	if i := slices.IndexFunc(all, func(u Use) bool { return u.Connector == id }); i >= 0 {
		return all[i]
	}
	return Use{Connector: id, Whale: whale, State: Off}
}

func (k *Sockets) find(id int64) (Connector, bool) {
	all := k.all()
	if i := slices.IndexFunc(all, func(c Connector) bool { return c.ID == id }); i >= 0 {
		return all[i], true
	}
	return Connector{}, false
}

// Show 打开一个连接器，0 是回到列表。
func (k *Sockets) Show(id int64) {
	if was := k.at.Peek(); id == 0 && was != 0 {
		k.last = was
	}
	k.at.Set(id)
}

// lost 是开着它却没连上的有几头，partly 是缺了一部分的有几头。
func (k *Sockets) lost(id int64) (lost, partly int) {
	for _, w := range k.pod() {
		switch k.use(id, w.ID).State {
		case Lost:
			lost++
		case Partly:
			partly++
		}
	}
	return lost, partly
}

func (k *Sockets) sick(browser bool) bool {
	return slices.ContainsFunc(k.all(), func(c Connector) bool {
		lost, partly := k.lost(c.ID)
		return c.Browser == browser && (c.Trial == Broken || lost+partly > 0)
	})
}

// Page 是连接器那一页。
func (k *Sockets) Page() *kit.Page {
	inside := func() bool { return k.at.Get() != 0 }
	return &kit.Page{
		Title: func() string {
			if c, ok := k.find(k.at.Get()); ok {
				return c.Title
			}
			return "连接器"
		},
		Follow: func() { k.beat.Follow(k.rack.Watch) },
		Deep:   inside, Back: func() { k.Show(0) }, Trouble: func() bool { return k.sick(false) },
		Action: func() {
			ui.Show(inside, func() {
				kit.Button("编辑…", kit.Plain, func() {
					if c, ok := k.peek(k.at.Peek()); ok {
						k.form.edit(c)
					}
				})
			}, func() {
				ui.Show(func() bool { return len(k.others()) > 0 }, func() { kit.Button("新连接器…", kit.Plain, k.form.fresh) })
			})
		},
		Body: func() {
			ui.Watch(func() bool { _, ok := k.find(k.at.Get()); return ok || !inside() }, func(ok, _ bool) {
				if !ok {
					k.Show(0)
				}
			})
			ui.DynamicOn(k.at.Get, func(id int64) {
				if id == 0 {
					k.shelf()
				} else {
					k.open(id)
				}
			})
			k.form.dialog(k.Show)
			kit.Dialog(k.doomed, theme.SheetWidth, k.farewell)
		},
	}
}

func (k *Sockets) peek(id int64) (c Connector, ok bool) {
	ui.Untrack(func() bool { c, ok = k.find(id); return ok })
	return c, ok
}

// others 是你自己接的，内置的浏览器有自己的一页。
func (k *Sockets) others() []int64 {
	var out []int64
	for _, c := range k.all() {
		if !c.Browser {
			out = append(out, c.ID)
		}
	}
	return out
}

func (k *Sockets) shelf() {
	kit.Leaf(k.list, "连接器", func() {
		ui.Show(func() bool { return len(k.others()) > 0 }, func() {
			kit.Group("", "连接器把外面的工具接给鲸鱼。能改东西的，用之前先问你。点进去能一个个定。", func() {
				kit.Rows(k.others, theme.Lead, k.row)
			})
		}, func() {
			kit.Blank("powerplug", "还没接外面的工具", "把任务清单、笔记、账本这些接进来，鲸鱼就能自己去查、去改。能改东西的，用之前先问你。", func() {
				kit.Button("新连接器…", kit.Prominent, k.form.fresh)
			})
		})
	})
}

// trial 是试连到哪了，给列表那一行右端。
func (k *Sockets) trial(c Connector) kit.Mark {
	switch c.Trial {
	case Works:
		switch lost, partly := k.lost(c.ID); {
		case lost > 0:
			return kit.Mark{Text: kit.Count1(lost) + " 头" + kit.Unreachable, Bad: true}
		case partly > 0:
			return kit.Mark{Text: kit.Count1(partly) + " 头少几个工具", Bad: true}
		}
		return kit.Mark{Text: kit.Count1(len(c.Tools)) + " 个工具"}
	case Trying:
		return kit.Mark{Text: "正在试", Busy: true}
	case Broken:
		return kit.Mark{Text: kit.Unreachable, Bad: true}
	}
	return kit.Mark{Text: "还没试"}
}

// face 是一个连接器的图标：网址，或者这台电脑上的一个程序。
func face(t Transport) string {
	if t == Web {
		return "network"
	}
	return "terminal"
}

// where 是它在哪，一行说完。
func where(d Definition) string {
	if d.Transport == Web {
		if u, err := url.Parse(d.URL); err == nil && u.Host != "" {
			return u.Host
		}
		return d.URL
	}
	return line(d.Command, d.Args)
}

func (k *Sockets) row(id int64) {
	c := func() Connector { c, _ := k.find(id); return c }
	mark := func() kit.Mark { return k.trial(c()) }
	l := kit.EntryButton(theme.RowTall, "", func() { k.Show(id) }, func() {
		ui.DynamicOn(func() Transport { return c().Transport }, func(t Transport) { kit.Icon(face(t), theme.IconBar, theme.Label) })
	}, func() {
		kit.Two(func() { ui.Text(func() string { return c().Title }).Style(theme.Body, theme.OneLine) }, func() {
			ui.Text(func() string { return where(c().Definition) }).Style(theme.Note, theme.OneLine)
		})
		kit.Marked(mark)
		kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
	}).Label(func() string { return whales.Say(c().Title, mark().Text) })
	if k.last == id {
		k.last = 0
		l.AutoFocus()
	}
	l.ContextMenu(func(m *ui.Menu) {
		m.Item("再试一次").Icon(kit.MenuIcon("arrow.clockwise")).OnClick(func() { k.retry(id) })
		m.Item("编辑…").Icon(kit.MenuIcon("pencil")).OnClick(func() {
			if c, ok := k.peek(id); ok {
				k.form.edit(c)
			}
		})
		m.Item("删掉连接器…").Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { k.last = id; k.doom(id) })
	})
}

// retry 再试连一次。可能要几分钟，在旁边等，结果看 Trial。
func (k *Sockets) retry(id int64) { kit.Away("没试成", func() error { return k.rack.Try(id) }) }

// mark 是一个连接器在一头鲸鱼那里的说法。连上了的什么都不写。重试只在「试连」那一行有：
// 按哪一头的，试的都是同一个连接器。
func (k *Sockets) mark(u Use) kit.Mark {
	switch u.State {
	case Held: // 试连成功才给它
		c, _ := k.find(u.Connector)
		if c.Trial == Broken {
			return kit.Mark{Text: kit.Unreachable, Bad: true}
		}
		return kit.Mark{Text: kit.NotInForce}
	case Empty:
		return kit.Mark{Text: kit.NotInForce, Why: "工具都关着"}
	case Waiting:
		return kit.Mark{Text: kit.NextTalk}
	case Partly:
		return kit.Mark{Text: "少 " + kit.Count1(len(u.Missing)) + " 个工具", Bad: true, Raw: u.Detail, Why: "用不了：" + strings.Join(u.Missing, "、")}
	case Lost:
		why := u.Why
		if why == "" {
			why = "它不会自己重连，要再试连一次"
		}
		return kit.Mark{Text: kit.Unreachable, Bad: true, Raw: u.Detail, Why: why}
	}
	return kit.Mark{}
}

func (k *Sockets) open(id int64) {
	c := func() Connector { c, _ := k.find(id); return c }
	k.one.ScrollTo(0, 0)
	kit.Leaf(k.one, "连接器", func() {
		kit.Group("怎么连", "", func() {
			k.status(id)
			ui.DynamicOn(func() string { return where(c().Definition) + "\n" + c().URL }, func(string) {
				d := c().Definition
				name, value := "程序", line(d.Command, d.Args)
				if d.Transport == Web {
					name, value = "网址", d.URL
				}
				kit.Rule(theme.MD)
				told(name, value)
			})
			kept := func() []string {
				var out []string
				for _, v := range c().Values {
					out = append(out, v.Name)
				}
				return out
			}
			ui.For(kept, func(name string) string { return name }, func(name string) {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					kit.Rule(theme.MD)
					value := ui.Untrack(func() string {
						for _, v := range c().Values {
							if v.Name == name && !v.Secret {
								return v.Value
							}
						}
						return "存在钥匙串里"
					})
					told(name, value)
				})
			})
		})
		kit.Group("开给哪些鲸鱼", "", func() { k.sharing(id, true).View() })
		k.tools(id, "")
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			kit.Button("删掉连接器…", kit.Danger, func() { k.doom(id) })
		})
	})
}

// told 是只看不改的一行。
func told(name, value string) {
	kit.Still(theme.Row, func() {
		ui.Text(name).Style(theme.Body, theme.OneLine, s.Shrink(0))
		ui.Text(value).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0), s.TextAlign(s.End)).TruncateMiddle().Tooltip(value)
	})
}

// tried 是什么时候试的，今天的写钟点。
func (k *Sockets) tried(c Connector) string {
	when := kit.When(c.Tried, k.now())
	if kit.Day(c.Tried, k.now()) == "今天" {
		when += " "
	}
	return when + "试过"
}

// status 是上次试连怎么样，和再试一次。
func (k *Sockets) status(id int64) {
	c := func() Connector { c, _ := k.find(id); return c }
	mark := func() (m kit.Mark) {
		switch c := c(); c.Trial {
		case Works:
			m.Text = k.tried(c) + "，连得上"
		case Trying:
			m.Text, m.Busy, m.Why = "正在试", true, "头一次可能要先下载，几分钟都正常。"
		case Broken:
			m.Text, m.Bad, m.Why, m.Raw = k.tried(c)+"，"+kit.Unreachable, true, c.Why, c.Detail
		default:
			m.Text = "还没试"
		}
		return m
	}
	kit.Still(theme.Row, func() {
		ui.Text("试连").Style(theme.Body, s.Grow(1))
		kit.Marked(mark)
		kit.SmallButton("再试一次", func() { k.retry(id) }).Disabled(func() bool { return c().Trial == Trying })
	})
	kit.Explained(theme.MD, mark)
}

func (k *Sockets) sharing(id int64, everyone bool) whales.Sharing {
	g := whales.Sharing{
		All: k.pod, On: func(whale int64) bool { return k.use(id, whale).State != Off },
		Set:  func(whale int64, on bool) error { return k.rack.SetForWhale(id, whale, on) },
		Mark: func(whale int64) kit.Mark { return k.mark(k.use(id, whale)) },
	}
	if everyone {
		g.Everyone = func() bool { c, _ := k.find(id); return c.Everyone }
		g.SetEveryone = func(on bool) error { return k.rack.SetForEveryone(id, on) }
	}
	return g
}

// tools 是它带来的工具，会改东西的排前面。只看不改是它自己说的，应用核对不了，照实写。
func (k *Sockets) tools(id int64, under string) {
	group := func(title, under string, reads bool) {
		of := func() []Tool {
			c, _ := k.find(id)
			return slices.DeleteFunc(slices.Clone(c.Tools), func(t Tool) bool { return t.ReadOnly != reads })
		}
		allowed := func() bool { return slices.ContainsFunc(of(), func(t Tool) bool { return t.Tier != ToolOff }) }
		verb := func() string {
			if allowed() {
				return "全部关掉"
			}
			return "全部打开"
		}
		names := func() []string {
			var out []string
			for _, t := range of() {
				out = append(out, t.Name)
			}
			return out
		}
		ui.Show(func() bool { return len(of()) > 0 }, func() {
			kit.GroupWith(title, under, func() {
				kit.Turning(verb, func() {
					to := ToolOff
					switch {
					case ui.Untrack(allowed):
					case reads:
						to = ToolDirect
					default:
						to = ToolAsk
					}
					for _, t := range ui.Untrack(of) {
						if t.Tier != to {
							if err := k.rack.SetTool(id, t.Name, to); err != nil {
								kit.Tell("没改成", err)
								return
							}
						}
					}
				})
			}, func() {
				kit.Rows(names, theme.MD, func(name string) {
					t := func() Tool {
						all := of()
						if i := slices.IndexFunc(all, func(t Tool) bool { return t.Name == name }); i >= 0 {
							return all[i]
						}
						return Tool{}
					}
					detail := ui.Untrack(func() string { return t().Detail })
					kit.Still(theme.RowTall, func() {
						kit.Two(func() { ui.Text(name).Style(theme.Body, theme.OneLine) }, func() {
							if detail != "" {
								ui.Text(detail).Style(theme.Note, theme.OneLine).TooltipTruncated()
							}
						})
						tiered(func() Tier { return t().Tier }, name, func(to Tier) error { return k.rack.SetTool(id, name, to) })
					})
				})
			})
		})
	}
	group("能改东西的工具", under, false)
	group("它说自己只看不改的工具", "这是对方自己说的，应用核对不了。", true)
}

var tiers = []Tier{ToolOff, ToolAsk, ToolDirect}

// tiered 是一个工具的三档。改不成就弹回原来那一档。
func tiered(get func() Tier, tool string, set func(Tier) error) {
	want := ui.Untrack(get) // 你最后点的，或者数据说的，哪个晚算哪个
	at := ui.NewSignal(slices.Index(tiers, want))
	ui.Watch(get, func(now, _ Tier) {
		want = now
		at.Set(slices.Index(tiers, now))
	})
	ui.Watch(at.Get, func(now, was int) {
		if tiers[now] == want {
			return
		}
		want = tiers[now]
		if err := set(want); err != nil {
			want = tiers[was]
			at.Set(was)
			kit.Tell("没改成", err)
		}
	})
	kit.Segments(at, tool, "关", "先问我", "直接用").Style(s.Width(theme.Pt(tiersWidth)))
}

// tiersWidth 放得下三段一样宽的「先问我」。
const tiersWidth = 216

func (k *Sockets) doom(id int64) {
	k.form.id = id
	k.doomed.Set(true)
}

// farewell 是删连接器前问的那一句：密钥删了读不回来，撤销不了，所以要问。
func (k *Sockets) farewell(panel ui.Element) {
	c, _ := k.peek(k.form.id)
	n := ui.Untrack(func() (n int) {
		for _, w := range k.pod() {
			if k.use(c.ID, w.ID).State != Off {
				n++
			}
		}
		return n
	})
	title := "删掉「" + c.Title + "」？"
	detail := "怎么连、每个工具是哪一档，都要重新来过。"
	if slices.ContainsFunc(c.Values, func(v Value) bool { return v.Secret }) {
		detail = "它的密钥也从钥匙串里删掉，收不回来。"
	}
	if n > 0 {
		detail = "用着它的 " + kit.Count1(n) + " 头鲸鱼会没有这些工具。" + detail
	}
	panel.Role(ui.RoleAlertDialog).Label(title)
	kit.Aside(func() { kit.Icon("powerplug", theme.IconHero, theme.Secondary) }, title, func() {
		ui.Text(detail).Style(theme.Note, s.LineHeight(theme.LeadPassage))
	})
	kit.Choices(func() {
		kit.Button("取消", kit.Plain, func() { k.doomed.Set(false) })
		kit.Button("删掉", kit.Danger, func() {
			k.doomed.Set(false)
			if err := k.rack.Delete(c.ID); err != nil {
				kit.Tell("没删掉", err)
				return
			}
			k.last = 0
			k.at.Set(0)
		})
	})
}
