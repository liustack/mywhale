package health

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// words 是每种问题的说法：一句话说清出了什么事、现在怎么样，再给下一步。
// 会自己好的不给按钮。存的是函数，显示的时候才取，换了语言跟着换。
var words = map[Problem]struct{ short, line, next func() string }{
	Unfamiliar:  {locales.HealthUnfamiliarShort, locales.HealthUnfamiliar, locales.CommonTryAgain},
	Broken:      {locales.HealthBrokenShort, locales.HealthBroken, locales.CommonTryAgain},
	SignedOut:   {locales.HealthSignedOutShort, locales.HealthSignedOut, locales.HealthSignIn},
	Offline:     {locales.HealthOfflineShort, locales.HealthOffline, nil},
	OutOfCredit: {locales.HealthNoCreditShort, locales.HealthNoCredit, locales.HealthTopUp},
	ModelError:  {locales.HealthNoAnswerShort, locales.HealthNoAnswer, locales.CommonTryAgain},
	NoMemory:    {locales.HealthNoMemoryShort, locales.HealthNoMemory, locales.CommonTryAgain},
	NoKit:       {locales.HealthNoKitShort, locales.HealthNoKit, locales.CommonTryAgain},
	RateLimited: {locales.HealthTooManyShort, locales.HealthTooMany, locales.CommonTryAgain},
	ServerError: {locales.HealthServerShort, locales.HealthServer, locales.CommonTryAgain},
	Uploaded:    {locales.HealthUploadedShort, locales.HealthUploaded, locales.HealthReopen},
	WhaleBroken: {locales.HealthWhaleShort, locales.HealthWhale, locales.CommonTryAgain},
	NoSearch:    {nil, locales.HealthNoSearch, locales.HealthGotIt},
	NoSkill:     {locales.HealthNoSkillShort, locales.HealthNoSkill, locales.CommonTryAgain},
	NoConnector: {locales.HealthNoConnectorShort, locales.HealthNoConnector, locales.CommonTryAgain},
	NoNotices:   {nil, locales.HealthNoNotices, locales.HealthOpen},
}

// Short 是几个字的说法，列表里用，没有问题就空着。
func Short(p Problem) string {
	if say := words[p].short; say != nil {
		return say()
	}
	return ""
}

// Stops 报告这个问题是不是要你先动手，不然话交过去也不会有人做。断了网会自己好，话先存着。
func Stops(p Problem) bool {
	switch p {
	case Missing, Unfamiliar, Broken, SignedOut, OutOfCredit, Uploaded:
		return true
	}
	return false
}

// Say 是一句话说清，小面板里用。没装和起不来时那里存不下话，不说「先存着」。
func Say(p Problem) string {
	switch p {
	case Missing:
		return locales.HealthMissing()
	case Broken:
		return Short(p)
	}
	if say := words[p].line; say != nil {
		return say()
	}
	return ""
}

// Yours 报告这个问题是不是要你动手才过得去。断了网这样的会自己好，不算在等你。
func Yours(p Problem) bool { return words[p].next != nil }

// Blocking 报告这个问题是不是挡在前面：没装就什么都做不了，占满整页。
// 别的都不挡着翻旧对话、写草稿。
func (p Problem) Blocking() bool { return p == Missing }

// Gate 是挡在前面的一整页：一句话说清，一个按钮，fix 是按下去做的事。
func Gate(fix func()) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(theme.SM), s.Padding(theme.XL)).Children(func() {
		kit.Icon("square.and.arrow.down", theme.IconHero, theme.Tertiary)
		ui.Text(locales.HealthMissing).Style(theme.Title, s.Margin(theme.MD, 0, 0, 0)).Role(ui.RoleHeading)
		ui.Text(locales.HealthMissingDetail).Style(theme.Body, s.TextColor(theme.Secondary))
		ui.Row().Style(s.Gap(theme.SM), s.Margin(theme.MD, 0, 0, 0)).Children(func() {
			kit.Button(locales.HealthDownload(), kit.Prominent, fix).AutoFocus()
		})
	}).Role(ui.RoleAlert)
}

// Banner 是不挡路的问题：输入区上面一行小字，照样能翻旧对话、写草稿。
func Banner(p Problem, fix func()) {
	w := words[p]
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(theme.Pt(theme.HeightRegular)), s.Gap(theme.SM), s.Align(s.Center), s.Padding(0, theme.MD),
		ui.Animate(&ui.Transition{Animation: theme.Quick, Height: true, Opacity: true}), s.Enter(s.Opacity(0), s.Collapse(true)), s.Exit(s.Opacity(0), s.Collapse(true))).
		Children(func() {
			if p == Uploaded { // 东西已经出去了，只有这一种要喊
				kit.Warn(string(p))
			}
			ui.Text(w.line).Style(theme.Note, s.Grow(1), s.MinWidth(0))
			if w.next != nil {
				kit.Button(w.next(), kit.Quiet, fix)
			}
		}).Role(ui.RoleStatus)
}
