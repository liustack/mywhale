package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/theme"
)

// Settings 是设置窗口。只放很少改的全局项，别的都在用到它的地方。
type Settings struct {
	Summon *ui.Signal[ui.KeyShortcut] // 随时唤出窗口的快捷键
	Login  *ui.Signal[bool]           // 开机时打开
	Text   *ui.Signal[float32]        // 对话正文的字号，和主窗口是同一个
	// Updates 是主窗口的更新，管自动更新的开关。
	Updates *updates.Desk
	// SetSummon 和 SetLogin 让改动生效，系统不答应就返回错误。
	SetSummon func(ui.KeyShortcut) error
	SetLogin  func(bool) error
	// Recording 在录快捷键的开始和结束各叫一次，好让系统先松开旧的那个。
	Recording func(on bool)
}

// View 画设置窗口。
func (v *Settings) View() {
	c := ui.Current()
	theme.Apply(c)
	first := true
	row := func(title string, fn func()) {
		if !first {
			kit.Rule(theme.MD)
		}
		first = false
		kit.Still(theme.Row, func() {
			ui.Text(title).Style(theme.Body, s.Grow(1))
			fn()
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(theme.LG)).Children(func() {
		kit.Panel(func() {
			row("文字大小", func() { sizes(v.Text) })
			row("唤出 mywhale", func() {
				rec := ui.ShortcutRecorder(v.Summon)
				rec.OnRecording(v.Recording)
				rec.OnChange(func() { kit.Tell("没改成", v.SetSummon(v.Summon.Peek())) })
				rec.Label("唤出 mywhale").Style(s.Width(theme.FieldWidth), s.Height(theme.Pt(theme.ControlSmall)), s.Radius(theme.RadiusControl), s.Background(theme.Canvas), s.BorderWidth(theme.Line), s.BorderColor(theme.Separator), s.FontSize(theme.Pt(theme.SizeBody)))
			})
			row("开机时打开", func() {
				kit.Toggle(v.Login, "开机时打开", func() {
					if err := v.SetLogin(v.Login.Peek()); err != nil {
						v.Login.Set(!v.Login.Peek())
						kit.Tell("没改成", err)
					}
				})
			})
			if v.updating() {
				row("自动更新", func() {
					on := kit.Mirror(v.Updates.Automatic)
					kit.Toggle(on, "自动更新", func() {
						if err := v.Updates.SetAutomatic(on.Peek()); err != nil {
							on.Set(!on.Peek())
							kit.Tell("没改成", err)
						}
					})
				})
			}
		})
	})
	kit.Toasts(s.Of(s.Left(0), s.Right(0), s.Bottom(theme.MD)))
}

// updating 报告这里能不能更新，不能就没有那个开关。
func (v *Settings) updating() bool { return v.Updates != nil && ui.Untrack(v.Updates.Works) }

// Height 是设置窗口里头该有多高，正好装下这几行。
func (v *Settings) Height() float32 {
	rows := float32(3)
	if v.updating() {
		rows++
	}
	return 2*theme.LG + rows*(theme.Row+theme.Line) - theme.Line
}

// sizes 是文字大小的几档。主窗口的字当场跟着变，不用另给样子看。
func sizes(text *ui.Signal[float32]) {
	at := ui.NewSignal(slices.Index(theme.TextSizes, text.Peek()))
	ui.Watch(text.Get, func(now, _ float32) { at.Set(slices.Index(theme.TextSizes, now)) })
	ui.Watch(at.Get, func(now, _ int) { text.Set(theme.TextSizes[now]) })
	ui.Segmented(at, "小", "标准", "大", "特大", "最大").Label("文字大小").Style(s.Height(theme.Pt(theme.ControlSmall)), s.FontSize(theme.Pt(theme.SizeBody)))
}
