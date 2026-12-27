package connectors

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Diary 是这台电脑上你自己的日历，或者提醒事项。两样在系统里各要各的允许，一起讲的时候叫它。
type Diary string

const (
	Calendar  Diary = "calendar"
	Reminders Diary = "reminders"
)

// Leave 是系统让它做到哪一步。
type Leave string

const (
	LeaveLooking    Leave = ""        // 还没问完系统
	LeaveUnknown    Leave = "unknown" // 问了，没答上来
	LeaveUnasked    Leave = "unasked" // 系统还没问过你
	LeaveNone       Leave = "none"
	LeaveAddOnly    Leave = "add_only"   // 只能加新的，只有日历有
	LeaveRestricted Leave = "restricted" // 管这台电脑的人不让
	LeaveAll        Leave = "all"
)

// DiaryUse 是鲸鱼能不能用其中一样。
type DiaryUse struct {
	Connector int64 // 它是哪个连接器，一次都没打开过是 0
	On        bool  // 所有鲸鱼都有，除了单独关掉的
	Supported bool  // 系统够新。Needs 是最低的 macOS 版本
	Needs     string
	Usable    bool // 去读日历的那个程序在
	Leave     Leave
	Asking    bool // 系统正在问你
}

// Diaries 是日历和提醒事项的开关。单独不给哪一头、哪个工具怎么用，在 Rack 里，它们也是连接器。
type Diaries interface {
	Diary(d Diary) DiaryUse
	Watch(fn func()) (stop func())
	// Look 同 Watch，听着的时候还隔一会儿问一次系统，你在系统设置里一允许就知道。
	Look(fn func()) (stop func())
	// Set 让所有鲸鱼能用，或者全都收回。头一次打开，系统接着会问你。
	Set(d Diary, on bool) error
	// Ask 让系统问你。只有 LeaveUnasked 的时候问得出来，答过的只能去系统设置里改。
	Ask(d Diary) error
}

// DiaryHelper 是系统问你的时候、和系统设置的列表里那个程序的名字。
const DiaryHelper = "MyWhale Calendar and Reminders"

// diary 是一样东西在界面上的说法和去处。
type diary struct {
	kind       Diary
	id         int64 // 在左边那一列里的编号，没开过也在
	icon       string
	title      func() string
	turn       func() string // 开关叫什么
	right      func() string // 那一样允许叫什么
	unasked    func() string
	none       func(app string) string
	asks, here func() string // 打开之前要知道的
	off, ready func() string // 对话里那张卡片上的
	settings   string        // 系统设置里的那一页
	tools      named
}

var diaries = []diary{
	{
		kind: Calendar, id: CalendarID, icon: kit.Calendar, title: locales.SettingsCalendar, turn: locales.CalendarSwitch,
		right: locales.CalendarRight, unasked: locales.CalendarUnasked, none: locales.CalendarNone,
		asks: locales.CalendarAsks, here: locales.CalendarHere, off: locales.OfferCalendarOff, ready: locales.OfferCalendarReady,
		settings: "x-apple.systempreferences:com.apple.preference.security?Privacy_Calendars",
		tools: named{
			{"create_event", locales.CalendarToolCreate}, {"update_event", locales.CalendarToolUpdate}, {"delete_event", locales.CalendarToolDelete},
			{"list_events", locales.CalendarToolEvents}, {"read_event", locales.CalendarToolEvent}, {"list_calendars", locales.CalendarToolCalendars},
		},
	},
	{
		kind: Reminders, id: RemindersID, icon: kit.Reminders, title: locales.SettingsReminders, turn: locales.RemindersSwitch,
		right: locales.RemindersRight, unasked: locales.RemindersUnasked, none: locales.RemindersNone,
		asks: locales.RemindersAsks, here: locales.RemindersHere, off: locales.OfferRemindersOff, ready: locales.OfferRemindersReady,
		settings: "x-apple.systempreferences:com.apple.preference.security?Privacy_Reminders",
		tools: named{
			{"create_reminder", locales.RemindersToolCreate}, {"update_reminder", locales.RemindersToolUpdate}, {"complete_reminder", locales.RemindersToolComplete}, {"delete_reminder", locales.RemindersToolDelete},
			{"list_reminders", locales.RemindersToolReminders}, {"read_reminder", locales.RemindersToolReminder}, {"list_reminder_lists", locales.RemindersToolLists},
		},
	},
}

func (d Diary) of() diary {
	i := slices.IndexFunc(diaries, func(x diary) bool { return x.kind == d })
	return diaries[i]
}

// ID 是它在连接器窗口里的编号，没开过也在。
func (d Diary) ID() int64 { return d.of().id }

// Title 是它叫什么，照苹果给那两个应用起的名字。
func (d Diary) Title() string { return d.of().title() }

// Icon 是它的图标。
func (d Diary) Icon() string { return d.of().icon }

// Tool 是它的一个工具叫什么，不认得的给回原名。
func (d Diary) Tool(name string) string { return d.of().tools.title(name) }

// Kept 是两样，照排的先后。
var Kept = []Diary{Calendar, Reminders}

func diaryAt(id int64) (diary, bool) {
	i := slices.IndexFunc(diaries, func(d diary) bool { return d.id == id })
	if i < 0 {
		return diary{}, false
	}
	return diaries[i], true
}

// Short 是开着却用不全的时候，用两三个字说差什么。都好、还没问完系统、系统正在问你，就是空的。
func (u DiaryUse) Short() string {
	if u.Asking {
		return ""
	}
	switch u.Leave {
	case LeaveUnasked, LeaveNone, LeaveRestricted:
		return locales.DiaryNotAllowed()
	case LeaveAddOnly:
		return locales.DiaryAddOnly()
	}
	return ""
}

func (k *Sockets) diaryUse(d Diary) DiaryUse { k.beat.Heed(); return k.diaries.Diary(d) }

// diaryLook 是左边那一行的样子。
func (k *Sockets) diaryLook(d diary) kit.ShelfLook {
	l := kit.ShelfLook{Title: d.title(), Icon: d.icon}
	u := k.diaryUse(d.kind)
	if c, ok := k.find(u.Connector); ok && k.anyone(c.ID) {
		if l.State = u.Short(); l.State == "" {
			l.State, l.Busy = k.ailing(c)
		}
	}
	return l
}

// anyone 说有没有哪头鲸鱼能用一个连接器。都收回了，才是真的关着。
func (k *Sockets) anyone(id int64) bool {
	c, _ := k.find(id)
	return c.Everyone || slices.ContainsFunc(k.pod(), func(w whales.Whale) bool { return k.use(id, w.ID).State != Off })
}

// keeping 是日历或提醒事项那一页：一个开关，开了以后系统让没让，和打开之前要知道的事。
// 谁能用和它的工具收在「更多」里，有哪一样不是默认的样子，一打开就摊开着。
func (k *Sockets) keeping(d diary) {
	use := func() DiaryUse { return k.diaryUse(d.kind) }
	id := func() int64 { return use().Connector }
	on := func() bool { return id() != 0 && k.anyone(id()) }
	set := func(on bool) error { return k.diaries.Set(d.kind, on) }
	access := whales.Access{
		All: k.pod, Everyone: func() bool { return use().On }, SetEveryone: set,
		On:  func(whale int64) bool { return k.use(id(), whale).State != Off },
		Set: func(whale int64, on bool) error { return k.rack.SetForWhale(ui.Untrack(id), whale, on) },
	}
	kit.Leaf(ui.NewScrollState(), d.title(), func() {
		ui.DynamicOn(func() [2]bool { u := use(); return [2]bool{u.Supported, u.Usable} }, func([2]bool) {
			switch u := ui.Untrack(use); {
			case !u.Supported:
				kit.Group("", "", func() {
					kit.Fact("exclamationmark.circle", locales.ComputerTooOld(), locales.ComputerTooOldMore(u.Needs), nil)
				})
				return
			case !u.Usable:
				kit.Group("", "", func() {
					kit.Fact("exclamationmark.circle", locales.ComputerUnusable(), locales.ComputerUnusableMore(), nil)
				})
				return
			}
			kit.Group("", "", func() {
				kit.Setting(d.turn(), func() string {
					switch {
					case len(k.in(id(), Waiting)()) > 0:
						return kit.NextTalk()
					case on() && !access.Usual():
						return access.Words()
					}
					return locales.ComputerSwitchMore()
				}, func() { kit.Switch(on, d.turn(), set) })
			})
			ui.Show(on, func() {
				k.leave(d, use)
				ui.Show(func() bool { return k.unwell(id()) }, func() { k.link(ui.Untrack(id), func() string { return "" }) })
				k.notes(ui.Untrack(id), true)
			})
		})
		ui.DynamicOn(func() string { return k.unasked(id()) }, func(unasked string) {
			kit.Group(locales.OnceOnHeading(), "", func() {
				if unasked != "" {
					kit.Fact("hand.raised.slash", unasked, "", nil)
				} else {
					kit.Fact("hand.raised", d.asks(), "", nil)
				}
				kit.Fact(d.icon, d.here(), locales.DiaryHereMore(), nil)
				kit.Fact("arrow.up.message", locales.DiarySent(), locales.DiarySentMore(), nil)
			})
		})
		ui.Show(func() bool { u := use(); return u.Supported && u.Usable && on() }, func() {
			id := ui.Untrack(id)
			usual := ui.Untrack(func() bool { return access.Usual() && k.usual(id) })
			kit.Unfold(ui.NewSignal(!usual), locales.CommonMore(), func() {
				kit.Group("", "", access.Row)
				k.tools(id)
			})
		})
	})
}

// unwell 说一个自带的有没有真的出了毛病。刚打开、正在换上的不算。
func (k *Sockets) unwell(id int64) bool {
	c, _ := k.find(id)
	lost, partly := k.off(id)
	return c.Trial == Broken || c.Trial == Works && len(lost)+len(partly) > 0
}

// leave 是要你允许的那一样。你一允许，这一行自己变成「好了」，不用回来点什么。
func (k *Sockets) leave(d diary, use func() DiaryUse) {
	k.beat.Follow(k.diaries.Look) // 画着这一组的时候才隔一会儿问一次系统
	type look struct {
		leave  Leave
		asking bool
	}
	now := func() look { u := use(); return look{u.Leave, u.Asking} }
	kit.Group(locales.DiaryRights(), "", func() {
		kit.Entry(theme.RowTall, func() { kit.Icon(d.icon, theme.IconRow, theme.Label) }, func() {
			kit.Two(func() { ui.Text(d.right()).Style(theme.Body) }, func() {
				ui.Text(func() string { return d.why(now().leave) }).Style(theme.Note, s.LineHeight(theme.LeadPassage))
			})
			ui.DynamicOn(now, func(n look) {
				switch {
				case n.leave == LeaveLooking:
					kit.Mark{Text: locales.ComputerLooking(), Busy: true}.Show()
				case n.asking:
					kit.Mark{Text: locales.DiaryAsking(), Busy: true}.Show()
				case n.leave == LeaveAll:
					ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0)).Children(func() {
						kit.Icon("checkmark", theme.IconNote, theme.Secondary)
						ui.Text(locales.ComputerAllowed()).Style(theme.Note, theme.OneLine)
					})
				case n.leave == LeaveRestricted: // 去了也改不了
				default:
					k.allow(d, n.leave).Label(locales.ComputerAllowNamed(d.right()))
				}
			})
		})
	})
}

// allow 是「去允许…」：系统还没问过就让它问，问过了只能去系统设置里改。
func (k *Sockets) allow(d diary, now Leave) ui.Element {
	c := ui.Current()
	return kit.Button(locales.ComputerAllow(), kit.Plain, func() {
		if now == LeaveUnasked {
			kit.Tell(locales.CommonFailed(), k.diaries.Ask(d.kind))
			return
		}
		c.OpenURL(d.settings)
	})
}

// why 说清系统让它做到哪一步，差的怎么办。
func (d diary) why(l Leave) string {
	switch l {
	case LeaveNone:
		return d.none(DiaryHelper)
	case LeaveAddOnly:
		return locales.CalendarAddOnly(DiaryHelper)
	case LeaveRestricted:
		return locales.DiaryRestricted()
	case LeaveUnknown:
		return locales.ComputerUnknown()
	case LeaveAll:
		return locales.DiaryAll()
	}
	return d.unasked()
}

// Offer 是对话里那张卡片：鲸鱼要用日历，开关却关着，或者系统没让。它只带你去那个开关，
// 不替你打开。什么都不差了就收成一行，叫你再跟它说一声。
func Offer(rack Rack, all Diaries, kind Diary, whale int64, open func()) {
	d := kind.of()
	beat := kit.NewBeat()
	beat.Follow(rack.Watch)
	beat.Follow(all.Watch)
	type look struct {
		on    bool
		leave Leave
	}
	ui.DynamicOn(func() look {
		beat.Heed()
		u := all.Diary(kind)
		has := slices.ContainsFunc(rack.OfWhale(whale), func(x Use) bool { return x.Connector == u.Connector && x.State != Off })
		return look{has, u.Leave}
	}, func(l look) {
		if l.on && l.leave == LeaveAll {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.HeightLarge))).Children(func() {
				kit.Icon("checkmark", theme.IconRow, theme.Secondary)
				ui.Text(d.ready()).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.MinWidth(0))
			})
			return
		}
		why, act := d.off(), locales.OfferSwitch()
		switch {
		case l.on && l.leave == LeaveAddOnly:
			why, act = locales.OfferAddOnly(), locales.ComputerAllow()
		case l.on:
			why, act = locales.OfferBarred(), locales.ComputerAllow()
		}
		kit.Card(func() {
			kit.Head(d.icon, d.turn(), nil)
			kit.Entry(theme.Row, func() {}, func() {
				ui.Text(why).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
			})
			kit.Foot(func() { kit.Button(act, kit.Prominent, open) })
		}).Role(ui.RoleGroup).Label(d.turn())
	})
}
