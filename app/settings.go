package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Settings 是设置窗口。只放很少改的全局项，别的都在用到它的地方。
type Settings struct {
	Summon *ui.Signal[ui.KeyShortcut] // 随时唤出窗口的快捷键
	Login  *ui.Signal[bool]           // 开机时打开
	Text   *ui.Signal[float32]        // 对话正文的字号，和主窗口是同一个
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
	tell := func(err error) {
		if err != nil {
			c.AddToast(ui.Toast{Title: "没改成", Description: err.Error(), Type: "error"})
		}
	}
	row := func(title string, fn func()) {
		ui.Row().Style(s.Width(s.Fill), s.Height(theme.Pt(theme.TrayRow+theme.SM)), s.Padding(0, theme.LG), s.Align(s.Center), s.Gap(theme.MD)).Children(func() {
			ui.Text(title).Style(theme.Label, s.Grow(1))
			fn()
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(theme.XL)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Background(theme.Sheet), s.Radius(theme.RadiusCard)).Children(func() {
			row("文字大小", func() { sizes(v.Text) })
			ui.Box().Style(s.Height(0.5), s.Margin(0, theme.LG), s.Background(theme.Line))
			row("唤出 mywhale", func() {
				rec := ui.ShortcutRecorder(v.Summon)
				rec.OnRecording(v.Recording)
				rec.OnChange(func() { tell(v.SetSummon(v.Summon.Peek())) })
				rec.Label("唤出 mywhale").Style(s.Width(theme.FindWidth), s.FontSize(theme.Pt(theme.SizeLabel)))
			})
			ui.Box().Style(s.Height(0.5), s.Margin(0, theme.LG), s.Background(theme.Line))
			row("开机时打开", func() {
				kit.Toggle(v.Login, "开机时打开", func() {
					if err := v.SetLogin(v.Login.Peek()); err != nil {
						v.Login.Set(!v.Login.Peek())
						tell(err)
					}
				})
			})
		})
	})
}

// sizes 是文字大小的几档。主窗口的字当场跟着变，不用另给样子看。
func sizes(text *ui.Signal[float32]) {
	at := ui.NewSignal(slices.Index(theme.TextSizes, text.Peek()))
	ui.Watch(text.Get, func(now, _ float32) { at.Set(slices.Index(theme.TextSizes, now)) })
	ui.Watch(at.Get, func(now, _ int) { text.Set(theme.TextSizes[now]) })
	ui.Segmented(at, "小", "标准", "大", "较大", "最大").Label("文字大小").Style(s.FontSize(theme.Pt(theme.SizeLabel)))
}
