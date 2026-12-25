package health

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// words 是每种问题的说法：一句话说清出了什么事、现在怎么样，再给下一步。
// 会自己好的不给按钮。
var words = map[Problem]struct{ short, line, next string }{
	Unfamiliar:  {"版本不认识", "这个版本的 DeepSeek Harness 还不认识，装一个认识的再来", "再试一次"},
	Broken:      {"DeepSeek Harness 起不来", "DeepSeek Harness 起不来，你说的话先存着，它起来就发", "再试一次"},
	SignedOut:   {"登录过期了", "登录过期了，在 DeepSeek Harness 里重新登录，鲸鱼就接着干", "去登录"},
	Offline:     {"没有网络", "没有网络，你说的话先存着，连上就发", ""},
	OutOfCredit: {"额度用完了", "额度用完了，充值以后鲸鱼接着干", "去充值"},
	ModelError:  {"模型没有回应", "模型没有回应，做了一半的事都留着", "再试一次"},
	NoMemory:    {"记忆连不上", "记忆连不上，你说的话先存着，连上就发", "再试一次"},
	RateLimited: {"要先等等", "请求太多，DeepSeek 让先等等，过一会儿再试", "再试一次"},
	ServerError: {"DeepSeek 出错了", "DeepSeek 的服务出错了，做了一半的事都留着，过一会儿再试", "再试一次"},
	Uploaded:    {"要重开应用", "DeepSeek Harness 把会话记录传了出去，已经停用，重开应用才能接着用", "重开"},
	WhaleBroken: {"工具没接上", "它的工具没接上，别的鲸鱼不受影响", "再试一次"},
	NoSearch:    {"", "这个账号没有联网搜索，鲸鱼查不了网上的东西", "知道了"},
	NoSkill:     {"有技能没拿到", "开着的技能有它没拿到的，这会儿它不会照着做", "再试一次"},
	NoConnector: {"有连接器没连上", "开着的连接器有没连上的，别的照常", "再试一次"},
	NoNotices:   {"", "系统没让弹通知，窗口不在眼前时有事等你也不会提醒", "去打开"},
}

// Short 是几个字的说法，列表里用，没有问题就空着。
func Short(p Problem) string { return words[p].short }

// Blocking 报告这个问题是不是挡在前面：没装就什么都做不了，占满整页。
// 别的都不挡着翻旧对话、写草稿。
func (p Problem) Blocking() bool { return p == Missing }

// Gate 是挡在前面的一整页：一句话说清，一个按钮，fix 是按下去做的事。
func Gate(fix func()) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(theme.SM), s.Padding(theme.XL)).Children(func() {
		kit.Icon("square.and.arrow.down", theme.IconHero, theme.Secondary)
		ui.Text("先装 DeepSeek Harness").Style(theme.Title, s.Margin(theme.MD, 0, 0, 0)).Role(ui.RoleHeading)
		ui.Text("鲸鱼靠它干活。装一次就行，用你自己的账号。").Style(theme.Body, s.TextColor(theme.Secondary))
		ui.Row().Style(s.Gap(theme.SM), s.Margin(theme.MD, 0, 0, 0)).Children(func() {
			kit.Button("去下载", kit.Prominent, fix).AutoFocus()
		})
	}).Role(ui.RoleAlert)
}

// Banner 是不挡路的问题：输入区上面一行小字，照样能翻旧对话、写草稿。
func Banner(p Problem, fix func()) {
	w := words[p]
	icon, ink := "exclamationmark.circle.fill", theme.Bad
	switch p {
	case Offline:
		icon, ink = "wifi.slash", theme.Secondary
	case NoSearch, NoNotices:
		icon, ink = "info.circle.fill", theme.Secondary
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(theme.Pt(theme.ControlSmall)), s.Gap(theme.SM), s.Align(s.Center), s.Padding(0, theme.MD),
		ui.Animate(&ui.Transition{Animation: theme.Quick, Height: true, Opacity: true}), s.Enter(s.Opacity(0), s.Collapse(true)), s.Exit(s.Opacity(0), s.Collapse(true))).
		Children(func() {
			kit.Icon(icon, theme.IconNote, ink)
			ui.Text(w.line).Style(theme.Note, s.Grow(1), s.MinWidth(0))
			if w.next != "" {
				kit.Button(w.next, kit.Quiet, fix)
			}
		}).Role(ui.RoleStatus)
}
