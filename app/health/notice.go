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
	NotFound:    {locales.HealthNotFoundShort, locales.HealthNotFound, locales.CommonTryAgain},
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
	ModelGone:   {locales.HealthModelGoneShort, locales.HealthModelGone, locales.HealthChooseModel},
	NoNotices:   {nil, locales.HealthNoNotices, locales.CommonOpenSettings},
	InboxStuck:  {locales.HealthInboxStuckShort, locales.HealthInboxStuck, locales.CommonTryAgain},
	WakeStuck:   {locales.HealthWakeStuckShort, locales.HealthWakeStuck, locales.CommonTryAgain},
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
	case Missing, NotFound, Unfamiliar, Broken, SignedOut, OutOfCredit, Uploaded:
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

// Next 是下一步那颗按钮上的字，会自己好的是空的。
func Next(p Problem) string {
	if next := words[p].next; next != nil {
		return next()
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
	kit.Blank(kit.SymDownload, locales.HealthMissing(), locales.HealthMissingDetail(), func() {
		kit.Button(locales.HealthDownload(), kit.Prominent, fix).AutoFocus()
	}).Role(ui.RoleAlert)
}

// Banner 是不挡路的问题：输入区上面一行小字，照样能翻旧对话、写草稿。
func Banner(p Problem, fix func()) {
	banner(p, func(next string) { kit.Button(next, kit.Quiet, fix) })
}

// Choose 同 Banner，只是下一步是一张菜单，就地挑一样，不用去别处。换模型是这样。
func Choose(p Problem, build func(m *ui.Menu)) {
	banner(p, func(next string) { kit.MenuButton(next, kit.Plain, build) })
}

func banner(p Problem, next func(string)) {
	w := words[p]
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(theme.Pt(theme.HeightRegular)), s.Gap(theme.SM), s.Align(s.Center), s.Padding(0, theme.MD),
		kit.Grow).
		Children(func() {
			if p == Uploaded { // 东西已经出去了，只有这一种要喊
				kit.Warn(string(p))
			}
			ui.Text(w.line).Style(theme.Note, s.Grow(1), s.MinWidth(0))
			if w.next != nil {
				next(w.next())
			}
		}).Role(ui.RoleStatus)
}
