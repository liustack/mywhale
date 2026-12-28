package connectors

import (
	"cmp"
	"net/url"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 左边那一列里自带的几行。浏览器、日历、提醒事项头一次打开才建，操作电脑根本不是连接器，都用固定的编号，没开过也在。
const (
	BrowserID   int64 = -1
	ComputerID  int64 = -2
	ownHead     int64 = -3 // 两组的标题
	joinedHead  int64 = -4
	CalendarID  int64 = -5
	RemindersID int64 = -6
)

// At 是打开连接器窗口时停在哪：一个连接器、上面这几个编号里的一个，或者弹出表单新接一个。
// 都没说就停在上次那个。
type At struct {
	ID  int64
	New bool
}

// Sockets 是连接器窗口里的东西：左边一列，自带的几样在最上面，右边是选中的那个。
// 它比窗口长命，填到一半关了窗口，再打开能接着填。
type Sockets struct {
	rack     Rack
	diaries  Diaries
	pod      func() []whales.Whale
	now      func() time.Time
	computer func() // 画操作电脑那一页

	at     *ui.Signal[int64]
	form   *form
	doomed *ui.Signal[bool] // 问着要不要删
	beat   kit.Beat
}

// NewSockets 做一个。computer 画操作电脑那一页，它不是连接器，只是住在这个窗口里。
func NewSockets(rack Rack, diaries Diaries, pod func() []whales.Whale, now func() time.Time, computer func()) *Sockets {
	return &Sockets{rack: rack, diaries: diaries, pod: pod, now: now, computer: computer, at: ui.NewSignal[int64](0), form: newForm(rack, pod), doomed: ui.NewSignal(false), beat: kit.NewBeat()}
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

// Show 停在一个上，或者弹出表单，窗口开没开都能叫。
func (k *Sockets) Show(at At) {
	if at.ID != 0 {
		k.at.Set(at.ID)
	}
	if at.New {
		k.form.fresh()
	}
}

// Closed 在窗口关了以后叫：盖在它上面的表单和那一问跟着关，下次打开只有窗口。换语言时画面也会重画，那时它们还开着。
func (k *Sockets) Closed() {
	k.form.open.Set(false)
	k.doomed.Set(false)
}

// off 是给了它却没连上的，和少了几个工具的那几头。
func (k *Sockets) off(id int64) (lost, partly []int64) {
	for _, w := range k.pod() {
		switch k.use(id, w.ID).State {
		case Lost:
			lost = append(lost, w.ID)
		case Partly:
			partly = append(partly, w.ID)
		}
	}
	return lost, partly
}

// browser 是内置的那个浏览器的编号，还没建就是 0。
func (k *Sockets) browser() int64 {
	all := k.all()
	if i := slices.IndexFunc(all, func(c Connector) bool { return c.Browser }); i >= 0 {
		return all[i].ID
	}
	return 0
}

// View 画整个窗口的内容。
func (k *Sockets) View() {
	k.beat.Follow(k.rack.Watch)
	k.beat.Follow(k.diaries.Watch)
	own := []int64{BrowserID, ComputerID, CalendarID, RemindersID}
	fresh := k.form.fresh
	shelf := kit.Shelf{
		Label: locales.SettingsConnectors, At: k.at, High: theme.TrayRow,
		All: func() []int64 { return append(slices.Clone(own), k.others()...) },
		Rows: func() []int64 {
			rows := append([]int64{ownHead}, own...)
			return append(append(rows, joinedHead), k.others()...)
		},
		Head: func(id int64) bool { return id == ownHead || id == joinedHead },
		Look: k.look, Menu: k.menu,
		New: locales.ConnectorsNew, Fresh: fresh,
		Action: func(id int64) {
			if id > 0 {
				kit.Button(locales.CommonEdit(), kit.Plain, func() { k.edit(id) })
			}
		},
		Page: func(id int64) {
			switch id {
			case BrowserID:
				k.browsing()
			case ComputerID:
				k.computer()
			case CalendarID, RemindersID:
				d, _ := diaryAt(id)
				k.keeping(d)
			default:
				k.open(id)
			}
		},
		Tailed: func() bool { return len(k.others()) == 0 },
	}
	shelf.Tail = func() {
		shelf.AddLine(locales.ConnectorsNew())
		ui.Text(locales.ConnectorsNoneDetail).Style(theme.Note, s.LineHeight(theme.LeadPassage), s.Padding(theme.XS, theme.SidebarLead-theme.SidebarInset))
	}
	shelf.View()
	k.form.dialog(func(id int64) { k.Show(At{ID: id}) })
	kit.Dialog(k.doomed, theme.SheetWidth, k.farewell)
}

// look 是左边一行的样子，出了事才在行尾写两三个字。
func (k *Sockets) look(id int64) kit.ShelfLook {
	switch id {
	case ownHead:
		return kit.ShelfLook{Title: locales.HandBuiltIn()}
	case joinedHead:
		return kit.ShelfLook{Title: locales.HandConnected()}
	case ComputerID:
		return kit.ShelfLook{Title: locales.SettingsComputer(), Icon: kit.SymComputer}
	case BrowserID:
		l := kit.ShelfLook{Title: locales.SettingsBrowser(), Icon: kit.SymBrowser}
		if c, ok := k.find(k.browser()); ok {
			l.State, l.Busy = k.ailing(c)
		}
		return l
	}
	if d, ok := diaryAt(id); ok {
		return k.diaryLook(d)
	}
	c, _ := k.find(id)
	l := kit.ShelfLook{Title: c.Title, Icon: face(c.Transport)}
	l.State, l.Busy = k.ailing(c)
	return l
}

// ailing 用几个字说一个连接器有什么没好，好好的就是空的。
func (k *Sockets) ailing(c Connector) (word string, busy bool) {
	switch lost, partly := k.off(c.ID); {
	case c.Trial == Trying:
		return locales.ConnectorsTrying(), true
	case c.Trial == Broken, c.Trial == Works && len(lost) > 0:
		return kit.Unreachable(), false
	case c.Trial == Untried:
		return locales.ConnectorsNotTried(), false
	case len(partly) > 0:
		return locales.ConnectorsFewerTools(), false
	}
	return "", false
}

func (k *Sockets) menu(id int64, m *ui.Menu) {
	at := id
	if id == BrowserID {
		at = ui.Untrack(k.browser)
	}
	if at <= 0 { // 操作电脑、日历、提醒事项，和还没建的浏览器，没有能做的
		return
	}
	m.Item(locales.CommonTryAgain()).Icon(kit.MenuIcon(kit.SymRetry)).OnClick(func() { k.retry(at) })
	if id == BrowserID {
		return
	}
	m.Item(locales.CommonEdit()).Icon(kit.MenuIcon(kit.SymEdit)).OnClick(func() { k.edit(id) })
	m.Item(locales.ConnectorsDelete()).Icon(kit.MenuIcon(kit.SymDelete)).Danger().OnClick(func() { k.doom(id) })
}

func (k *Sockets) edit(id int64) {
	if c, ok := k.peek(id); ok {
		k.form.edit(c)
	}
}

func (k *Sockets) peek(id int64) (c Connector, ok bool) {
	ui.Untrack(func() bool { c, ok = k.find(id); return ok })
	return c, ok
}

// others 是你自己接的，自带的各有自己的一页。
func (k *Sockets) others() []int64 {
	var out []int64
	for _, c := range k.all() {
		if !c.Built() {
			out = append(out, c.ID)
		}
	}
	return out
}

// face 是一个连接器的图标：网址，或者这台电脑上的一个程序。
func face(t Transport) string {
	if t == Web {
		return kit.SymRemote
	}
	return kit.SymCommand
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

// retry 再连一次。可能要几分钟，在旁边等，结果看 Trial。
func (k *Sockets) retry(id int64) {
	kit.Away(locales.ConnectorsTryFailed(), func() error { return k.rack.Try(id) })
}

// open 是一个连接器：在哪、连得怎么样，出了事才放大说。有能改东西的不先问你，照实写在外面。
// 谁能用和它的工具收在「更多」里，有哪一样不是默认的样子，一打开就摊开着。
func (k *Sockets) open(id int64) {
	access := k.access(id)
	kit.Leaf(ui.NewScrollState(), locales.SettingsConnectors(), func() {
		k.link(id, func() string { c, _ := k.find(id); return where(c.Definition) })
		k.notes(id, false)
		ui.DynamicOn(func() string { return k.unasked(id) }, func(said string) {
			if said != "" {
				kit.Group("", "", func() { kit.Fact(kit.SymUnasked, said, "", nil) })
			}
		})
		usual := ui.Untrack(func() bool { return access.Usual() && k.usual(id) })
		kit.Unfold(ui.NewSignal(!usual), locales.CommonMore(), func() {
			kit.Group("", "", access.Row)
			k.tools(id)
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			kit.Button(locales.ConnectorsDelete(), kit.Plain, func() { k.doom(id) })
		})
	})
}

// access 是谁能用一个接进来的连接器。
func (k *Sockets) access(id int64) whales.Access {
	return whales.Access{
		All: k.pod, Everyone: func() bool { c, _ := k.find(id); return c.Everyone }, SetEveryone: func(on bool) error { return k.rack.SetForEveryone(id, on) },
		On: func(whale int64) bool { return k.use(id, whale).State != Off }, Set: func(whale int64, on bool) error { return k.rack.SetForWhale(id, whale, on) },
	}
}

// usual 说它的工具是不是都还是默认那一档：只看不改的直接用，能改东西的先问我，
// 浏览器里跑代码、传文件的那几个关着。
func (k *Sockets) usual(id int64) bool {
	c, _ := k.find(id)
	for _, t := range c.Tools {
		want := ToolAsk
		switch {
		case t.Alone:
			want = ToolOff
		case t.ReadOnly:
			want = ToolDirect
		}
		if t.Tier != want {
			return false
		}
	}
	return true
}

// unasked 说哪几个能改东西的工具不会先问你，都会问就是空的。
func (k *Sockets) unasked(id int64) string {
	c, _ := k.find(id)
	var names []string
	for _, t := range c.Tools {
		if !t.ReadOnly && t.Tier == ToolDirect {
			names = append(names, t.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return unasked(names, c.names())
}

// notes 是开了却还没用上的几句：工具都关着，下次说话才换上。都没有就不占地方。
// 浏览器的「下次说话」写在开关底下，不在这里再说一遍。
func (k *Sockets) notes(id int64, browser bool) {
	lines := func() (out []string) {
		if len(k.in(id, Empty)()) > 0 {
			out = append(out, locales.HandToolsOff())
		}
		if names := k.in(id, Waiting)(); len(names) > 0 && !browser {
			out = append(out, kit.Named(locales.AccessNextTalk, kit.List(names...)))
		}
		return out
	}
	ui.Show(func() bool { return len(lines()) > 0 }, func() {
		kit.Group("", "", func() {
			ui.For(lines, func(line string) string { return line }, func(line string) {
				kit.Still(theme.Row, func() { ui.Text(line).Style(theme.Body, s.MinWidth(0)) })
			})
		})
	})
}

// in 是这会儿处在 state 的那几头叫什么。
func (k *Sockets) in(id int64, state State) func() []string {
	return func() []string {
		return whales.Names(k.pod(), func(whale int64) bool { return k.use(id, whale).State == state })
	}
}

// link 说连得怎么样。好好的只有一行小字，不好才放大成一组，说清为什么、哪几头用不了。
func (k *Sockets) link(id int64, at func() string) {
	well := func() bool {
		c, _ := k.find(id)
		lost, partly := k.off(id)
		return c.Trial == Works && len(lost)+len(partly) == 0
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
		ui.Show(func() bool { return at() != "" || well() }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Padding(0, theme.MD)).Children(func() {
				ui.Show(func() bool { return at() != "" }, func() {
					ui.Text(at).Style(theme.Note, theme.OneLine, s.Grow(1), s.MinWidth(0)).Selectable().TruncateMiddle().Tooltip(at)
				})
				ui.Show(well, func() {
					ui.Text(func() string { c, _ := k.find(id); return k.tried(c, locales.ConnectorsTriedOK) }).Style(theme.Note, theme.OneLine, s.Shrink(0))
					kit.Button(locales.CommonTryAgain(), kit.Plain, func() { k.retry(id) })
				})
			})
		})
		ui.Show(func() bool { return !well() }, func() {
			kit.Group("", "", func() {
				k.status(id)
				sick := func() []int64 {
					if c, _ := k.find(id); c.Trial != Works { // 整个都没连上，不用一头一头说
						return nil
					}
					lost, partly := k.off(id)
					return append(lost, partly...)
				}
				ui.For(sick, func(whale int64) int64 { return whale }, func(whale int64) {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						mark := func() kit.Mark { return k.mark(k.use(id, whale), whales.Named(whale, k.pod())) }
						kit.Still(theme.Row, func() {
							ui.Text(func() string { return mark().Text }).Style(theme.Body, s.MinWidth(0))
						})
						kit.Explained(theme.MD, mark)
					})
				})
			})
		})
	})
}

// mark 是连接器本身好的，但在 name 那头鲸鱼那里不好的说法，先说是哪一头。重试只在「连接」那一行有：按哪一头的，试的都是同一个连接器。
func (k *Sockets) mark(u Use, name string) kit.Mark {
	if u.State == Partly {
		return kit.Mark{Text: kit.Named(func(name string) string { return locales.ConnectorsWhaleMissing(len(u.Missing), name) }, name), Raw: u.Detail, Why: locales.ConnectorsToolsMissingWhich(kit.List(u.Missing...))}
	}
	return kit.Mark{Text: kit.Named(locales.ConnectorsWhaleLost, name), Raw: u.Detail, Why: cmp.Or(u.Why, locales.ConnectorsNoReconnect())}
}

// tried 说什么时候试的、连没连上，今天的写钟点。say 是文案目录里连上了或者没连上的那一整句。
func (k *Sockets) tried(c Connector, say func(when, day, time string) string) string {
	return say(kit.DayCase(c.Tried, k.now()), kit.Day(c.Tried, k.now()), kit.Clock(c.Tried))
}

// status 是上次试连怎么样，和再试一次。只在几头鲸鱼那里断了的不说「连得上」，底下一头一头说。
func (k *Sockets) status(id int64) {
	c := func() Connector { c, _ := k.find(id); return c }
	mark := func() (m kit.Mark) {
		switch c := c(); c.Trial {
		case Works:
			if lost, partly := k.off(id); len(lost)+len(partly) == 0 {
				m.Text = k.tried(c, locales.ConnectorsTriedOK)
			}
		case Trying:
			m.Text, m.Busy, m.Why = locales.ConnectorsTrying(), true, locales.ConnectorsFirstTime()
		case Broken:
			m.Text, m.Why, m.Raw = k.tried(c, locales.ConnectorsTriedBad), c.Why, c.Detail
		default:
			m.Text = locales.ConnectorsNotTried()
		}
		return m
	}
	kit.Still(theme.Row, func() {
		ui.Text(locales.ConnectorsTest()).Style(theme.Body, s.Grow(1))
		kit.Marked(mark)
		kit.Button(locales.CommonTryAgain(), kit.Plain, func() { k.retry(id) }).Disabled(func() bool { return c().Trial == Trying })
	})
	kit.Explained(theme.MD, mark)
}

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
	title := locales.CommonDeleteTitle(c.Title)
	detail := locales.ConnectorsDeleteDetail()
	if slices.ContainsFunc(c.Values, func(v Value) bool { return v.Secret }) {
		detail = locales.ConnectorsDeleteDetailSecret()
	}
	if n > 0 {
		detail = locales.ConnectorsDeleteUsers(n, detail)
	}
	panel.Role(ui.RoleAlertDialog).Label(title)
	kit.Aside(func() { kit.Icon(kit.Plug, theme.IconHero, theme.Secondary) }, title, func() {
		ui.Text(detail).Style(theme.Note, s.LineHeight(theme.LeadPassage))
	})
	kit.Choices(func(big kit.Large) {
		big.Button(locales.CommonCancel(), kit.Plain, func() { k.doomed.Set(false) })
		big.Delete(locales.CommonDelete(), c.Title, func() {
			k.doomed.Set(false)
			kit.Tell(locales.CommonNotDeleted(), k.rack.Delete(c.ID))
		})
	})
}
