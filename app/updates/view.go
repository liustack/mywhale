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

// Desk 是更新在主窗口里的那几处：那张小窗口，工具栏上的胶囊，打开时说的一句。
type Desk struct {
	u    Updater
	now  func() time.Time
	news News

	status *ui.Signal[update.Status]
	asked  *ui.Signal[bool] // 你点了检查，结果要说出来
	going  *ui.Signal[bool] // 你点了重启，更新器还在核对，没回话
	wrong  failure          // 你要它做的没成，在小窗口上说，直到你再点什么

	open  *ui.Signal[bool]
	sheet *ui.Signal[scene] // 小窗口上此刻的样子。收起来的那一会儿不跟着变
	told  *ui.Signal[bool]
	c     *ui.Context
	ctx   context.Context
}

// scene 是小窗口上说的那一刻。
type scene struct {
	what
	at    update.Status
	wrong failure
}

// failure 是一件没成的事，零值是没有。
type failure struct {
	title string
	err   error
}

// what 是走到哪一步了。
type what uint8

const (
	nothing    what = iota // 不用说什么。你在看着的话，就是已经是最新的
	ready                  // 下载好了，等你定
	waiting                // 你说了重启，在等手上的事
	restarting             // 马上退出
	searching
	fetching
	failed  // 没查成、没下载成、没更新成
	tooOld  // 有新版，这台电脑的系统用不了
	stuck   // 这里没法更新
	updated // 刚更新上来，看改了什么
)

// New 接上一个更新器，news 是现在用的这一版和这次打开要说的。
func New(u Updater, news News, now func() time.Time) *Desk {
	return &Desk{u: u, now: now, news: news, status: ui.NewSignalFunc(u.Status(), nil),
		asked: ui.NewSignal(false), going: ui.NewSignal(false), open: ui.NewSignal(false),
		sheet: ui.NewSignalFunc(scene{}, nil), told: ui.NewSignal(news.Undone != nil || news.Problem != "")}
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
		if d.news.Updated {
			t := ui.Toast{Title: locales.UpdateDone(d.news.Version)}
			if inLanguage(d.news.Notes) != "" {
				t.Timeout, t.Action, t.OnAction = long, locales.UpdateSee(), func() { d.show(scene{what: updated}) }
			}
			c.AddToast(t)
		}
		if at.Phase != update.Off && at.Err != nil {
			d.toast(failure{locales.UpdateNotInstalled(), at.Err})
		}
	})
}

// long 是带着一颗按钮的提示条留多久，够看完再去点。
const long = 10 * time.Second

func leaving(p update.Phase) bool { return p == update.Waiting || p == update.Restarting }
func looking(p update.Phase) bool { return p == update.Checking || p == update.Downloading }

// take 收下更新器此刻的样子。你要它做的没成，当场说出来。
func (d *Desk) take(now update.Status) {
	was := d.status.Peek()
	d.status.Set(now)
	bad := now.Err != nil && now.Err != was.Err
	if leaving(now.Phase) || bad {
		d.going.Set(false)
	}
	if bad && leaving(was.Phase) && !leaving(now.Phase) {
		d.fail(failure{locales.UpdateFailed(), now.Err})
	}
	if !d.asked.Peek() || looking(was.Phase) { // 不然是这一次查还没开始，或者 Check 自己会来说
		d.answer(was, now)
	}
	d.refresh()
}

// answer 是你点了检查以后的回话，还在查就先不说。小窗口开着就说在上面，收起来了才用提示条。
func (d *Desk) answer(was, now update.Status) {
	if !d.asked.Peek() || looking(now.Phase) {
		return
	}
	d.asked.Set(false)
	switch {
	case now.Phase == update.Ready: // 先看它：下载好的那一刻，Err 可能还是上一次的
		if now.Postponed && !d.open.Peek() { // 说过稍后的，工具栏上没有它
			d.c.AddToast(ui.Toast{Title: locales.UpdateReadyMessage(now.Version), Timeout: long, Action: locales.UpdateSee(), OnAction: d.look})
		}
	case now.Err != nil:
		title := locales.UpdateCheckFailed()
		if was.Phase == update.Downloading {
			title = locales.UpdateDownloadFailed(was.Version)
		}
		d.fail(failure{title, now.Err})
	case d.open.Peek():
	case now.NeedsOS != "":
		d.c.AddToast(ui.Toast{Title: locales.UpdateNeedsOS(now.NeedsOS)})
	default:
		d.c.AddToast(ui.Toast{Title: locales.UpdateLatest()})
	}
}

// fail 说一件你要它做的没成。小窗口开着就说在上面。
func (d *Desk) fail(f failure) {
	if d.open.Peek() {
		d.wrong = f
		d.refresh()
		return
	}
	d.toast(f)
}

func (d *Desk) toast(f failure) {
	d.c.AddToast(ui.Toast{Title: f.title, Description: plain(f.err).Error()})
}

// stage 是 at 这个样子走到了哪一步。
func (d *Desk) stage(at update.Status) what {
	switch at.Phase {
	case update.Off:
		return stuck
	case update.Checking:
		return searching
	case update.Downloading:
		return fetching
	case update.Ready:
		if d.going.Get() {
			return restarting
		}
		return ready
	case update.Waiting:
		return waiting
	case update.Restarting:
		return restarting
	}
	switch {
	case d.asked.Get():
		return searching
	case d.wrong.err != nil:
		return failed
	case at.NeedsOS != "":
		return tooOld
	}
	return nothing
}

func (d *Desk) scene() scene {
	at := d.status.Peek()
	return scene{ui.Untrack(func() what { return d.stage(at) }), at, d.wrong}
}

// look 打开小窗口，说此刻走到哪了。上一次没成的不再提。
func (d *Desk) look() {
	d.wrong = failure{}
	d.show(d.scene())
}

func (d *Desk) show(s scene) {
	d.sheet.Set(s)
	d.open.Set(true)
}

// refresh 让开着的小窗口跟上。在看这一版改了什么时不去换它。
func (d *Desk) refresh() {
	if d.open.Peek() && d.sheet.Peek().what != updated {
		d.sheet.Set(d.scene())
	}
}

// CanCheck 报告这里能不能更新。放错了地方的也算能，点了会说挪到哪。
func (d *Desk) CanCheck() bool {
	at := d.status.Get()
	return at.Phase != update.Off || at.Err != update.ErrDevBuild
}

// Command 是菜单里那一项此刻的名字：有一版下载好了，就说重启更新。
func (d *Desk) Command() string {
	if d.status.Get().Phase == update.Ready {
		return locales.MenuRestartToUpdate()
	}
	return locales.MenuCheckUpdates()
}

// Check 是你自己点的检查更新。小窗口马上就在，后面每一步都说在上面。
func (d *Desk) Check() {
	at := d.status.Peek()
	if at.Phase == update.Off || at.Phase == update.Ready || leaving(at.Phase) || d.asked.Peek() {
		d.look()
		return
	}
	d.asked.Set(true)
	d.look()
	go func() {
		d.u.Check(d.ctx) // 没成的原因在 Status 里
		now := d.u.Status()
		d.c.Post(func() {
			was := d.status.Peek()
			d.status.Set(now)
			d.answer(was, now)
			d.refresh()
		})
	}()
}

// restart 是你说了重启更新。更新器先要核对一两秒，这时就说正在重启。
func (d *Desk) restart() {
	d.wrong = failure{}
	d.going.Set(true)
	d.refresh()
	go func() {
		if err := d.u.Restart(d.ctx); err != nil {
			d.c.Post(func() {
				d.going.Set(false)
				d.fail(failure{locales.UpdateFailed(), err})
			})
		}
	}()
}

// do 收起小窗口，在旁边做一件可能要等的事，没成就说。
func (d *Desk) do(title string, fn func() error) {
	d.open.Set(false)
	go func() {
		if err := fn(); err != nil {
			d.c.Post(func() { d.toast(failure{title, err}) })
		}
	}()
}

// pill 是工具栏上那一颗此刻要说的，nothing 就不出现。小窗口开着时只留下「更新」，不说第二遍。
func (d *Desk) pill() what {
	at := d.status.Get()
	switch k := d.stage(at); k {
	case ready:
		if !at.Postponed {
			return k
		}
	case searching, fetching:
		if d.asked.Get() && !d.open.Get() {
			return k
		}
	case waiting, restarting:
		if !d.open.Get() {
			return k
		}
	}
	return nothing
}

// Pill 是工具栏右边的一颗玻璃胶囊，左栏收没收都看得到。没有要说的就不出现。
// 点开是那张小窗口。它走的时候不淡出：那一排贴着窗口右边，少了它就往右收，正淡着的它会被甩出窗口。roomy 报告放不放得下字，放不下就只剩图标。
func (d *Desk) Pill(roomy func() bool) {
	ui.DynamicOn(d.pill, func(k what) {
		if k == nothing {
			return
		}
		say := func() string { return line(k, d.status.Get()) }
		b := kit.Glass(ui.ButtonBase().Label(say).Tooltip(say).OnClick(d.look), theme.RadiusRound).
			Style(s.Height(theme.Tool), s.MinWidth(theme.Tool), s.Justify(s.Center), s.Align(s.Center), s.Shrink(0), kit.Tactile, kit.Arrive, s.Exit(), s.Dynamic(func() s.Attr {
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

// short 是胶囊里的两三个字，line 是一整句，小窗口底下、悬停和读屏用。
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

func line(k what, at update.Status) string {
	switch k {
	case waiting:
		return locales.UpdateWaitThen(at.WaitingFor)
	case restarting:
		return locales.UpdatePillRestarting()
	case searching:
		return locales.UpdateChecking()
	case fetching:
		return locales.UpdateDownloading(at.Version, kit.Percent(share(at)))
	}
	return locales.UpdateRestart()
}

func share(at update.Status) float64 {
	if at.Total == 0 {
		return 0
	}
	return float64(at.Downloaded) / float64(at.Total)
}

// Dialogs 是从检查到重启的那一张，和打开时要你知道的那一张。
func (d *Desk) Dialogs() {
	kit.Dialog(d.open, theme.NotesWidth, d.walk)
	kit.Dialog(d.told, theme.SheetWidth, d.tell)
}

// title 是小窗口最上面那一句。查到了哪一版以后一直写着那一版，下载、等着、重启都不换。
func (d *Desk) title(s scene) string {
	switch s.what {
	case searching:
		return locales.UpdateChecking()
	case failed:
		return s.wrong.title
	case tooOld:
		return locales.UpdateNeedsOS(s.at.NeedsOS)
	case stuck:
		return locales.UpdateImpossible()
	case updated:
		return locales.UpdateDone(d.news.Version)
	case nothing:
		return locales.UpdateLatest()
	}
	return "MyWhale " + s.at.Version
}

// under 是标题下面那一句：现在用的是哪一版，或者为什么没成。
func (d *Desk) under(s scene) string {
	switch {
	case s.what == failed:
		return plain(s.wrong.err).Error()
	case s.what == stuck:
		return plain(s.at.Err).Error()
	case s.what == updated || d.news.Version == "":
		return ""
	}
	return locales.UpdateCurrent(d.news.Version)
}

// brings 是有一版要换上，说明一直露着。
func (s scene) brings() bool {
	return s.what == fetching || s.what == ready || s.what == waiting || s.what == restarting
}

// walk 是你点了检查以后的那一张，从在查一直到重启。每一步只换变了的那一处，别的一动不动，说明滚到哪也不变。
func (d *Desk) walk(panel ui.Element) {
	at := func() scene { return d.sheet.Get() }
	kind := ui.NewMemo(func() what { return at().what })
	title := func() string { return d.title(at()) }
	panel.Label(title)
	ui.Column().Style(s.Width(s.Fill), s.MinHeight(0), s.Shrink(1)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Shrink(0)).Children(func() {
			ui.Show(func() bool { return kind.Get() == searching }, func() { kit.Busy(theme.Spinner) })
			ui.Text(title).Style(theme.Headline, s.MinWidth(0), s.Shrink(1)).Role(ui.RoleHeading)
		})
		ui.Show(func() bool { return d.under(at()) != "" }, func() {
			ui.Text(func() string { return d.under(at()) }).Style(theme.Body, theme.Figures, s.TextColor(theme.Secondary), s.PaddingTop(theme.XS), s.Shrink(0))
		})
		d.changes(at, kind.Get)
		ui.Show(func() bool { return at().brings() }, func() { d.progress(at, kind.Get) })
	})
	ui.DynamicOn(kind.Get, d.choices)
	opened := false
	ui.Watch(kind.Get, func(now, _ what) { // 换了一步，读屏的人也要听到。刚打开时系统自己会念标题
		switch s := d.sheet.Peek(); {
		case !opened:
			opened = true
		case now == ready:
			d.c.Announce(locales.UpdateReadyMessage(s.at.Version))
		case s.brings():
			d.c.Announce(line(now, s.at))
		default:
			d.c.Announce(d.title(s))
		}
	})
}

// changes 是改了什么。要换上的那一版一直露着，长了自己滚。已经是最新的，说明收着，想看再点开。
func (d *Desk) changes(at func() scene, kind func() what) {
	coming := ui.NewMemo(func() string { // 要换上的那一版的，或者刚换上的这一版的
		switch s := at(); {
		case s.brings():
			return inLanguage(s.at.Notes)
		case s.what == updated:
			return inLanguage(d.news.Notes)
		}
		return ""
	})
	ui.DynamicOn(coming.Get, func(text string) {
		if text == "" {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.MinHeight(0), s.Shrink(1), s.PaddingTop(theme.LG), kit.Grow).Children(func() { notes(text) })
	})
	ui.Show(func() bool { return kind() == nothing && inLanguage(d.news.Notes) != "" }, func() {
		ui.Column().Style(s.Width(s.Fill), s.MinHeight(0), s.Shrink(1), s.PaddingTop(theme.SM)).Children(func() {
			kit.Details(ui.NewSignal(false), locales.UpdateNotes(), func() { notes(inLanguage(d.news.Notes)) })
		})
	})
}

func notes(text string) {
	ui.ScrollView().Label(locales.UpdateNotes).Style(s.Width(s.Fill), s.MaxHeight(theme.NotesHeight), s.MinHeight(0), s.Shrink(1)).Children(func() {
		markdown.View(text, &markdown.Options{Theme: theme.Markdown()}).Style(s.Width(s.Fill))
	})
}

// progress 是说明底下的一块：下载到哪了，下载好了，在等谁，正在重启，或者刚才为什么没成。
func (d *Desk) progress(at func() scene, kind func() what) {
	ui.Column().Style(s.Width(s.Fill), s.PaddingTop(theme.LG), s.Shrink(0), kit.Grow).Children(func() {
		kit.Reveal(func() bool { return kind() == fetching }, func() {
			ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(theme.SM)).Children(func() { kit.Meter(func() float64 { return share(at().at) }) })
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return kind() == waiting || kind() == restarting }, func() { kit.Busy(theme.Spinner) })
			ui.Text(func() string {
				now := at()
				if now.what != ready {
					return line(now.what, now.at)
				}
				if now.wrong.err != nil {
					return locales.UpdateNotYet(now.wrong.title, plain(now.wrong.err).Error())
				}
				return locales.UpdateReadyNow()
			}).Style(theme.Body, theme.Figures, s.TextColor(theme.Secondary), s.MinWidth(0), s.Shrink(1))
		})
	})
}

// choices 是这一步能做的。
func (d *Desk) choices(k what) {
	shut := func() { d.open.Set(false) }
	kit.Choices(func(big kit.Large) {
		switch k {
		case ready:
			big.Button(locales.UpdateSkip(), kit.Plain, func() { d.do(locales.UpdateNotSkipped(), d.u.Skip) })
			ui.Spacer()
			big.Button(locales.UpdateLater(), kit.Plain, func() {
				until := d.now().Add(24 * time.Hour)
				d.do(locales.UpdateNotLater(), func() error { return d.u.Postpone(until) })
			})
			big.Button(locales.UpdateRestart(), kit.Prominent, d.restart).AutoFocus()
		case waiting:
			big.Button(locales.UpdateCancelRestart(), kit.Plain, func() { go d.u.CancelRestart() })
			big.Button(locales.UpdateHide(), kit.Prominent, shut).AutoFocus()
		case searching, fetching, restarting:
			big.Button(locales.UpdateHide(), kit.Prominent, shut).AutoFocus()
		case failed:
			big.Button(locales.CommonDone(), kit.Plain, shut)
			big.Button(locales.CommonTryAgain(), kit.Prominent, d.Check).AutoFocus()
		default:
			big.Button(locales.CommonDone(), kit.Prominent, shut).AutoFocus()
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
