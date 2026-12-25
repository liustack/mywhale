package updates

import (
	"context"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/kit"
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
			c.AddToast(ui.Toast{Title: "已更新到 " + d.news.Updated})
		}
		if at.Phase != update.Off && at.Err != nil {
			d.fail("更新没装上", at.Err)
		}
	})
}

// take 收下更新器此刻的样子。点过重启以后没成的，当场说出来。
func (d *Desk) take(now update.Status) {
	was := d.status.Peek()
	d.status.Set(now)
	if leaving(was.Phase) && !leaving(now.Phase) && now.Err != nil && now.Err != was.Err {
		d.fail("没更新成", now.Err)
	}
	if d.asked.Peek() && !looking(was.Phase) {
		return // 这一次查还没开始，或者 Check 自己会来说
	}
	d.answer(now)
}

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
		d.c.AddToast(ui.Toast{Title: now.Version + " 下载好了", Action: "看看", OnAction: func() { d.open.Set(true) }})
	case now.Err != nil:
		d.fail("没查成", now.Err)
	case now.NeedsOS != "":
		d.c.AddToast(ui.Toast{Title: "有新版，要 macOS " + now.NeedsOS + " 才能用"})
	default:
		d.c.AddToast(ui.Toast{Title: "已经是最新的"})
	}
}

func (d *Desk) fail(title string, err error) {
	d.c.AddToast(ui.Toast{Title: title, Description: plain(err).Error(), Type: "error"})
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
		d.fail("这里没法更新", at.Err)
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

// what 是左栏底下那一行此刻要说的一类，零值就不出现。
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

// Row 是左栏底下的一行，没有要说的就不出现。
func (d *Desk) Row() {
	ui.DynamicOn(d.what, func(k what) {
		if k == nothing {
			return
		}
		if k == ready {
			kit.Line("重启更新", func() { d.open.Set(true) }, func() {
				kit.Icon("arrow.down.circle.fill", theme.IconBar, theme.Accent)
				ui.Text("重启更新").Style(theme.Label, s.Grow(1), theme.OneLine)
				ui.Text(d.status.Peek().Version).Style(theme.Caption, theme.Figures)
			}).Style(s.Shrink(0), s.MinHeight(theme.Pt(theme.TrayRow)))
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(theme.XS), s.Padding(theme.XS, theme.RowInset)).Role(ui.RoleStatus).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.RowInset), s.Align(s.Center), s.MinHeight(theme.Pt(theme.Control))).Children(func() {
				ui.Text(func() string { return d.line(k) }).Style(theme.Small, theme.Figures, s.Grow(1), s.MinWidth(0))
				if k == waiting {
					kit.Button("取消", kit.Plain, func() { go d.u.CancelRestart() })
				}
			})
			if k == fetching {
				kit.Meter(func() float64 { return share(d.status.Get()) })
			}
		})
	})
}

func (d *Desk) line(k what) string {
	at := d.status.Get()
	switch k {
	case waiting:
		return at.WaitingFor + "，完了就重启"
	case restarting:
		return "正在重启"
	case searching:
		return "正在检查更新"
	}
	return "正在下载 " + at.Version + "，" + strconv.Itoa(int(share(at)*100)) + "%"
}

func share(at update.Status) float64 {
	if at.Total == 0 {
		return 0
	}
	return float64(at.Downloaded) / float64(at.Total)
}

// Dialogs 是点开看的那一张，和打开时要你知道的那一张。
func (d *Desk) Dialogs() {
	kit.Dialog(d.open, theme.InspectorWidth+theme.PanelInset*2, d.notes)
	kit.Dialog(d.told, theme.InspectorWidth+theme.PanelInset*2, d.tell)
}

// notes 是新的一版改了什么，和换不换。
func (d *Desk) notes(panel ui.Element) {
	at := d.status.Peek()
	panel.Label("mywhale " + at.Version).Style(s.Gap(theme.LG))
	ui.Text("mywhale " + at.Version).Style(theme.Title).Role(ui.RoleHeading)
	if at.Notes != "" {
		ui.ScrollView().Label("改了什么").Style(s.Width(s.Fill), s.MaxHeight(theme.JumpHeight/2), s.Shrink(1)).Children(func() {
			markdown.View(at.Notes, &markdown.Options{Theme: theme.Markdown()}).Style(s.Width(s.Fill))
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		kit.Button("跳过这一版", kit.Quiet, func() { d.do("没跳过", d.u.Skip) }).Style(s.Margin(0, 0, 0, -theme.MD))
		ui.Spacer()
		kit.Button("稍后", kit.Plain, func() {
			until := d.now().Add(24 * time.Hour)
			d.do("没推迟成", func() error { return d.u.Postpone(until) })
		})
		kit.Button("重启更新", kit.Prominent, func() { d.do("没更新成", func() error { return d.u.Restart(d.ctx) }) }).AutoFocus()
	})
}

// tell 说这次更新没成，以及数据在不在。
func (d *Desk) tell(panel ui.Element) {
	title, detail, reason := "更新出了问题", "旧的一版没能放回来，现在用的是新的。对话要是不对，备份在 "+d.news.Backups, d.news.Problem
	if u := d.news.Undone; u != nil {
		title, detail, reason = "已经换回来了", "mywhale "+u.Version+" 打不开，所以换回来用这一版。对话和记忆都在。", u.Reason
	}
	panel.Role(ui.RoleAlertDialog).Label(title).Style(s.Gap(theme.MD))
	ui.Text(title).Style(theme.Title).Role(ui.RoleHeading)
	ui.Text(detail).Style(theme.Small, s.LineHeight(theme.BodyLeading)).Selectable()
	more := ui.NewSignal(false)
	ui.Show(more, func() {
		kit.Inset(func() { ui.Text(reason).Style(theme.Small, s.Padding(theme.MD)).Selectable() })
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		kit.Button("详情", kit.Quiet, func() { more.Set(!more.Peek()) }).Style(s.Margin(0, 0, 0, -theme.MD))
		ui.Spacer()
		kit.Button("知道了", kit.Prominent, func() { d.told.Set(false) }).AutoFocus()
	})
}
