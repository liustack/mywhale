package health

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/theme"
)

// words 是每种问题的说法：出了什么事、现在怎么样、下一步点哪里。
var words = map[Problem]struct{ icon, title, detail, next string }{
	Missing:     {"square.and.arrow.down", "先装 DeepSeek Harness", "鲸鱼靠它干活。装一次就行，用你自己的账号。", "去下载"},
	Unfamiliar:  {"questionmark.circle", "这个版本的 DeepSeek Harness 还不认识", "装一个认识的版本，再回来点一下。", "再试一次"},
	Broken:      {"exclamationmark.triangle.fill", "DeepSeek Harness 起不来", "你说的话先存着，它起来就发。", "再试一次"},
	SignedOut:   {"person.crop.circle.badge.exclamationmark", "登录过期了", "在 DeepSeek Harness 里重新登录，鲸鱼从停下的地方接着干。", "登录好了"},
	Offline:     {"wifi.slash", "没有网络", "你说的话先存着，连上就发。", "再试一次"},
	OutOfCredit: {"creditcard.fill", "额度用完了", "在忙的鲸鱼都停下了，充值后接着干。", "去充值"},
	ModelError:  {"exclamationmark.triangle.fill", "模型没有回应", "已经试了 3 次，做了一半的事都留着。", "再试一次"},
	NoMemory:    {kit.Memory, "记忆暂时用不了", "还能聊，但它这会儿想不起以前的事。", "修复"},
	RateLimited: {"exclamationmark.triangle.fill", "请求太多了", "DeepSeek 让先等等，过一会儿再试。", "再试一次"},
	ServerError: {"exclamationmark.triangle.fill", "DeepSeek 的服务出错了", "做了一半的事都留着，过一会儿再试。", "再试一次"},
	Uploaded:    {"exclamationmark.triangle.fill", "要重开应用", "DeepSeek Harness 把会话记录传了出去，已经停用。", "重开"},
	WhaleBroken: {"exclamationmark.triangle.fill", "有一头鲸鱼的工具没接上", "别的鲸鱼不受影响。", "再试一次"},
	NoSearch:    {"info.circle.fill", "这个账号没有联网搜索", "鲸鱼查不了网上的东西，别的照常。", "知道了"},
	NoNotices:   {"info.circle.fill", "系统没让弹通知", "窗口不在眼前时，有事等你也不会提醒。", "去打开"},
}

// Blocking 报告这个问题是不是挡在前面：不解决什么都做不了，占满整页。
func (p Problem) Blocking() bool { return p == Missing || p == Unfamiliar || p == SignedOut }

// Gate 是挡在前面的一整页：一句话说清，一个按钮。
func Gate(p Problem, m Monitor) {
	w := words[p]
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(theme.XXL)).Children(func() {
		ui.Box().Style(s.Size(theme.FaceHero), s.Radius(theme.FaceHero*avatar.Corner), s.Background(theme.Sheet), s.Align(s.Center), s.Justify(s.Center), s.Margin(0, 0, theme.XL, 0)).
			Children(func() { kit.Icon(w.icon, theme.IconHero, theme.Secondary) })
		ui.Text(w.title).Style(theme.Hero).Role(ui.RoleHeading)
		ui.Text(w.detail).Style(theme.Body, s.TextColor(theme.Secondary), s.Margin(theme.SM, 0, theme.XL, 0))
		fix(m, p, kit.Button(w.next, kit.Prominent, nil)).Style(s.Height(theme.Pt(theme.LineRow)), s.Padding(0, theme.XL)).AutoFocus()
	}).Role(ui.RoleAlert)
}

// Banner 是不挡路的问题：贴在输入区上面的一条，照样能翻旧对话、写草稿。
func Banner(p Problem, m Monitor) {
	w := words[p]
	ink := theme.Coral
	if p == Offline || p == NoMemory || p == NoSearch || p == NoNotices {
		ink = theme.Secondary
	}
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(theme.MD), s.Align(s.Center), s.Padding(theme.SM, theme.SM, theme.SM, theme.LG), kit.Arrive)
	kit.Glass(row, theme.RadiusPanel).Children(func() {
		kit.Icon(w.icon, theme.IconBar, ink)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(w.title).Style(theme.Strong)
			ui.Text(w.detail).Style(theme.Small)
		})
		fix(m, p, kit.Button(w.next, kit.Plain, nil))
	}).Role(ui.RoleStatus)
}

func fix(m Monitor, p Problem, b ui.Element) ui.Element {
	c := ui.Current()
	return b.OnClick(func() {
		if err := m.Fix(p); err != nil {
			c.AddToast(ui.Toast{Title: "没成", Description: err.Error(), Type: "error"})
		}
	})
}
