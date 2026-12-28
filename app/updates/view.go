package updates

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
)

// Desk 是更新在主窗口里的那几处。
type Desk struct {
	u    Updater
	now  func() time.Time
	news News

	status *ui.Signal[update.Status]
	asked  *ui.Signal[bool] // 你点了检查，结果要说出来
	open   *ui.Signal[bool]
	told   *ui.Signal[bool]
	c      *ui.Context
	ctx    context.Context
}

// New 接上一个更新器，news 是这次打开要说的。
func New(u Updater, news News, now func() time.Time) *Desk {
	return &Desk{u: u, now: now, news: news, status: ui.NewSignalFunc(u.Status(), nil),
		asked: ui.NewSignal(false), open: ui.NewSignal(false), told: ui.NewSignal(news.Undone != nil || news.Problem != "")}
}

// Follow 跟着更新器走，把打开时要说的说了。在主窗口的视图里叫一次。
func (d *Desk) Follow() {
	c := ui.Current()
	d.c = c
	ctx, stop := context.WithCancel(context.Background())
	d.ctx = ctx
	ui.OnCleanup(stop)
	ui.OnCleanup(d.u.Subscribe(func(now update.Status) { c.Post(func() { d.take(now) }) }))
	at := d.status.Peek()
	c.Post(func() {
		if d.news.Updated != "" {
			c.AddToast(ui.Toast{Title: locales.UpdateDone(d.news.Updated)})
		}
		if at.Phase != update.Off && at.Err != nil {
			d.fail(locales.UpdateNotInstalled(), at.Err)
		}
	})
}

// take 收下更新器此刻的样子。点过重启以后没成的，当场说出来。
func (d *Desk) take(now update.Status) {
	was := d.status.Peek()
	d.status.Set(now)
	switch {
	case now.Phase == update.Waiting && was.Phase != update.Waiting: // 你刚说要重启，说一声在等谁，能反悔
		d.hold()
	case now.Phase != update.Waiting && was.Phase == update.Waiting:
		d.c.CloseToast(holding)
	}
	if leaving(was.Phase) && !leaving(now.Phase) && now.Err != nil && now.Err != was.Err {
		d.fail(locales.UpdateFailed(), now.Err)
	}
	if d.asked.Peek() && !looking(was.Phase) {
		return // 这一次查还没开始，或者 Check 自己会来说
	}
	d.answer(now)
}

// holding 是那条提示条的号，再说一遍是换掉它，不多出一条。
const holding = "update waiting"

// hold 说要重启了、在等谁。只在提示条里说，不再开小窗口。它自己会收走，点工具栏上那颗再说一遍。
func (d *Desk) hold() {
	d.open.Set(false)
	d.c.AddToast(ui.Toast{ID: holding, Title: locales.UpdateWaitThen(d.status.Peek().WaitingFor), Timeout: long, Action: locales.UpdateCancelRestart(), OnAction: func() { go d.u.CancelRestart() }})
}

// long 是要你拿主意的那条提示条留多久。
const long = 10 * time.Second

func leaving(p update.Phase) bool { return p == update.Waiting || p == update.Restarting }
func looking(p update.Phase) bool { return p == update.Checking || p == update.Downloading }

// answer 是你点了检查以后的回话，还在查就先不说。
func (d *Desk) answer(now update.Status) {
	if !d.asked.Peek() || looking(now.Phase) {
		return
	}
	d.asked.Set(false)
	switch {
	case now.Phase == update.Ready: // 先看它：下载好的那一刻，Err 可能还是上一次的
		d.c.AddToast(ui.Toast{Title: locales.UpdateReadyMessage(now.Version), Action: locales.UpdateSee(), OnAction: func() { d.open.Set(true) }})
	case now.Err != nil:
		d.fail(locales.UpdateCheckFailed(), now.Err)
	case now.NeedsOS != "":
		d.c.AddToast(ui.Toast{Title: locales.UpdateNeedsOS(now.NeedsOS)})
	default:
		d.c.AddToast(ui.Toast{Title: locales.UpdateLatest()})
	}
}

func (d *Desk) fail(title string, err error) {
	d.c.AddToast(ui.Toast{Title: title, Description: plain(err).Error()})
}

// CanCheck 报告这里能不能更新。放错了地方的也算能，点了会说挪到哪。
func (d *Desk) CanCheck() bool {
	at := d.status.Get()
	return at.Phase != update.Off || at.Err != update.ErrDevBuild
}

// Check 是你自己点的检查更新。
func (d *Desk) Check() {
	switch at := d.status.Peek(); {
	case at.Phase == update.Off:
		d.fail(locales.UpdateImpossible(), at.Err)
		return
	case at.Phase == update.Ready:
		d.open.Set(true)
		return
	case leaving(at.Phase) || d.asked.Peek():
		return
	}
	d.asked.Set(true)
	go func() {
		d.u.Check(d.ctx) // 没成的原因在 Status 里
		now := d.u.Status()
		d.c.Post(func() { d.status.Set(now); d.answer(now) })
	}()
}

// do 在旁边做一件可能要等的事，没成就说。
func (d *Desk) do(title string, fn func() error) {
	d.open.Set(false)
	go func() {
		if err := fn(); err != nil {
			d.c.Post(func() { d.fail(title, err) })
		}
	}()
}

// what 是工具栏上那一颗此刻要说的一类，零值就不出现。
type what uint8

const (
	nothing what = iota
	ready
	waiting
	restarting
	searching
	fetching
)

func (d *Desk) what() what {
	at := d.status.Get()
	switch at.Phase {
	case update.Ready:
		if !at.Postponed {
			return ready
		}
	case update.Waiting:
		return waiting
	case update.Restarting:
		return restarting
	case update.Checking, update.Downloading:
		if d.asked.Get() && at.Phase == update.Checking {
			return searching
		}
		if d.asked.Get() {
			return fetching
		}
	}
	return nothing
}

// Pill 是工具栏右边的一颗玻璃胶囊，左栏收没收都看得到。没有要说的就不出现。
// 点开是改了什么，或者走到哪一步了。在等谁的，提示条再说一遍。roomy 报告放不放得下字，放不下就只剩图标。
func (d *Desk) Pill(roomy func() bool) {
	ui.DynamicOn(d.what, func(k what) {
		if k == nothing {
			return
		}
		say := func() string { return d.line(k) }
		b := kit.Glass(ui.ButtonBase().Label(say).Tooltip(say).OnClick(func() {
			if k == waiting {
				d.hold()
				return
			}
			d.open.Set(true)
		}), theme.RadiusRound).
			Style(s.Height(theme.Tool), s.MinWidth(theme.Tool), s.Justify(s.Center), s.Align(s.Center), s.Shrink(0), kit.Tactile, kit.Arrive, s.Dynamic(func() s.Attr {
				if roomy() {
					return s.Padding(0, theme.MD, 0, theme.SM)
				}
				return s.Padding(0)
			}))
		b.Children(func() {
			kit.Sheen(b, ui.NewSignal(false), func() bool { return false })
			ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), kit.Recede()).Children(func() {
				switch k {
				case ready:
					kit.Icon(kit.SymUpdateReady, theme.IconBar, theme.Label)
				case fetching:
					kit.Ring(func() float64 { return share(d.status.Get()) })
				default:
					kit.Busy(theme.Spinner)
				}
				ui.Show(roomy, func() {
					ui.Text(func() string { return d.short(k) }).Style(theme.Body, theme.Figures, theme.OneLine)
				})
			})
		})
	})
}

// short 是胶囊里的两三个字，line 是一整句，悬停和读屏用。
func (d *Desk) short(k what) string {
	switch k {
	case waiting:
		return locales.UpdatePillWaiting()
	case restarting:
		return locales.UpdatePillRestarting()
	case searching:
		return locales.UpdatePillChecking()
	case fetching:
		return kit.Percent(share(d.status.Get()))
	}
	return locales.UpdatePill()
}

func (d *Desk) line(k what) string {
	at := d.status.Get()
	switch k {
	case waiting:
		return locales.UpdateWaitThen(at.WaitingFor)
	case restarting:
		return locales.UpdatePillRestarting()
	case searching:
		return locales.UpdateChecking()
	case fetching:
		return locales.UpdateDownloading(at.Version, d.short(k))
	}
	return locales.UpdateRestart()
}

func share(at update.Status) float64 {
	if at.Total == 0 {
		return 0
	}
	return float64(at.Downloaded) / float64(at.Total)
}

// Dialogs 是点开看的那一张，和打开时要你知道的那一张。
func (d *Desk) Dialogs() {
	kit.Dialog(d.open, theme.NotesWidth, d.notes)
	kit.Dialog(d.told, theme.SheetWidth, d.tell)
}

// notes 是新的一版改了什么，和换不换。还没下载好、正在重启的时候，说到哪一步了。
func (d *Desk) notes(panel ui.Element) {
	at := d.status.Peek()
	if at.Phase != update.Ready {
		d.under(panel)
		return
	}
	title := "MyWhale " + at.Version
	panel.Label(title)
	ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
	if notes := inLanguage(at.Notes); notes != "" {
		ui.ScrollView().Label(locales.UpdateNotes).Style(s.Width(s.Fill), s.MaxHeight(theme.NotesHeight), s.Shrink(1)).Children(func() {
			markdown.View(notes, &markdown.Options{Theme: theme.Markdown()}).Style(s.Width(s.Fill))
		})
	}
	kit.Choices(func(big kit.Large) {
		big.Button(locales.UpdateSkip(), kit.Plain, func() { d.do(locales.UpdateNotSkipped(), d.u.Skip) })
		ui.Spacer()
		big.Button(locales.UpdateLater(), kit.Plain, func() {
			until := d.now().Add(24 * time.Hour)
			d.do(locales.UpdateNotLater(), func() error { return d.u.Postpone(until) })
		})
		big.Button(locales.UpdateRestart(), kit.Prominent, func() { d.do(locales.UpdateFailed(), func() error { return d.u.Restart(d.ctx) }) }).AutoFocus()
	})
}

// under 是更新正走到哪一步，走完了自己收起来。收起它不耽误更新。
func (d *Desk) under(panel ui.Element) {
	k := ui.NewMemo(d.what)
	panel.Label(locales.UpdatePill)
	ui.Text(func() string { return d.line(k.Get()) }).Style(theme.Headline, theme.Figures).Role(ui.RoleHeading)
	ui.Show(func() bool { return k.Get() == fetching }, func() { kit.Meter(func() float64 { return share(d.status.Get()) }) })
	kit.Choices(func(big kit.Large) {
		big.Button(locales.UpdateHide(), kit.Prominent, func() { d.open.Set(false) }).AutoFocus()
	})
	ui.Watch(k.Get, func(now, _ what) {
		if now == nothing || now == ready || now == waiting {
			d.open.Set(false)
		}
	})
}

// tell 说这次更新没成，以及数据在不在。
func (d *Desk) tell(panel ui.Element) {
	title, detail, reason := locales.UpdateBroken(), locales.UpdateBrokenDetail(d.news.Backups), d.news.Problem
	if u := d.news.Undone; u != nil {
		title, detail, reason = locales.UpdateUndone(), locales.UpdateUndoneDetail(u.Version), u.Reason
	}
	panel.Role(ui.RoleAlertDialog).Label(title)
	more := ui.NewSignal(false)
	// 原因长了就在里面滚，「知道了」一直看得见。两边让出一点，焦点环和滚动条不被切掉。
	ui.ScrollView().Label(title).Style(s.AlignSelf(s.Stretch), s.MinHeight(0), s.Shrink(1), s.Margin(0, -theme.MD), s.Padding(0, theme.MD)).Children(func() {
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		ui.Text(detail).Style(theme.Body, theme.Passage, s.TextColor(theme.Secondary), s.PaddingTop(theme.SM)).Selectable()
		ui.Box().Style(s.Height(theme.SM), s.Shrink(0))
		kit.Details(more, locales.UpdateDetails(), func() { ui.Text(reason).Style(theme.Code).Selectable() })
	})
	kit.Choices(func(big kit.Large) {
		big.Button(locales.UpdateGotIt(), kit.Prominent, func() { d.told.Set(false) }).AutoFocus()
	})
}

// Works 报告这里更新得了。
func (d *Desk) Works() bool { return d.status.Get().Phase != update.Off }

// Automatic 报告会不会自己在后台查新版、下载好等着，SetAutomatic 改它。
func (d *Desk) Automatic() bool { return d.status.Get().Automatic }

func (d *Desk) SetAutomatic(on bool) error { return plain(d.u.SetAutomatic(on)) }
