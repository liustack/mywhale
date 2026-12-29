package kit

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 状态标记。该不该标、标几处，规矩在 docs/internals/design.md 的「状态标记和图标」。
//
// 平常的一屏里一处颜色都没有。带颜色的只有下面这几种，页面只能从这里要，自己画不了：
//
//	Ask、Dot(Asks)     橙，要你定一件事，你不定它就不往下走
//	Warn               红叹号，批准了却没做、没同意就做了、东西传了出去
//	Delete             红字的按钮，按下去就收不回来
//	Dot(News)          蓝，有新的，你还没看。只在左栏
//	Seal               绿，应用核对过。点开看证据时才绿，平常是灰的
//
// 没做成、停了、没接上不是标记，是事实，用 Plainly 照实写。正在忙是灰的转圈 Busy。
//
// 每一处都要说清它说的是哪件事（of），测试照着它数：一件事只许有一处颜色。
type Tone uint8

const (
	Asks    Tone = iota + 1 // 橙，在等你
	Alarm                   // 红，出了不该出的事
	Gone                    // 红字，按下去就收不回来。这是那个动作自己的样子，不是警报
	News                    // 蓝，有新的
	Checked                 // 绿，核对过
)

func (t Tone) ink() s.Color {
	return map[Tone]s.Color{Asks: theme.Waiting, Alarm: theme.Bad, Gone: theme.BadInk, News: theme.Unseen, Checked: theme.Good}[t]
}

// Flag 是画出来的一处带颜色的标记：哪一种，说的是哪件事，画在哪。
type Flag struct {
	Tone Tone
	Of   string
	At   ui.Rect
}

var hear func(Flag)

// Flags 让每一处带颜色的标记在画的时候报上来，给测试数。平常没人听，什么都不做。
func Flags(fn func(Flag)) (stop func()) {
	hear = fn
	return func() { hear = nil }
}

func raise(t Tone, of string, at ui.Rect) {
	if hear != nil && t != 0 {
		hear(Flag{t, of, at})
	}
}

// flagged 让一个元素画出来时报一声。tone 此刻是 0 就是没带颜色。
func flagged(el ui.Element, of string, tone func() Tone) ui.Element {
	return el.DrawOver(func(_ *ui.Painter, r ui.Rect) {
		if hear != nil {
			raise(ui.Untrack(tone), of, r)
		}
	})
}

func always(t Tone) func() Tone { return func() Tone { return t } }

const (
	bang = "exclamationmark.circle.fill"
	seal = "checkmark.seal.fill"
)

// Stuck 是被卡住、要你给它一样东西。
const Stuck = "hourglass"

// Halted 是一条支线停在半路，等你说接不接着做、要不要再停一次。
const Halted = "pause"

// Yours 是浏览器里要你亲手做的一步。
const Yours = "hand.raised"

// Web 是要在一个网站上动手。没用地球：它没有带圆底的实心样子，在等你时画不出来。
const Web = SymCopyPath

// Goal 是目标那一类事：说做成了、卡住了、没守住。
const Goal = "flag.checkered"

// solid 是在等你的卡片上，线条图标换成的实心样子：橙底，里面的记号是白的。
// 亮橙的细线在浅底上看不清，系统在小尺寸上也用带底的那种。
var solid = map[string]string{
	SymQuestion: "questionmark.bubble.fill",
	SymChange:   "pencil.circle.fill",
	SymCommand:  "apple.terminal.circle.fill",
	SymHidden:   "eye.slash.circle.fill",
	SymCompose:  "square.and.pencil.circle.fill",
	Yours:       "hand.raised.circle.fill",
	Web:         "link.circle.fill",
	Skill:       "book.closed.circle.fill",
	Stuck:       "hourglass.circle.fill",
	Halted:      "pause.circle.fill",
	Routine:     "repeat.circle.fill",
	Calendar:    "calendar.circle.fill",
	Reminders:   "list.bullet.circle.fill",
	Goal:        "flag.checkered.circle.fill",
	SymDelete:   "trash.circle.fill",
}

// inlaid 是带底的符号：里面的记号单独一层，涂成白的。别的实心符号整个就是一层，不能这么涂。
var inlaid = func() map[string]bool {
	out := map[string]bool{bang: true, seal: true}
	for _, name := range solid {
		out[name] = true
	}
	return out
}()

// carved 报告这个图标里的记号是不是涂白：带底，而且颜色带着含义。
func carved(name string, c s.Color) bool {
	return inlaid[name] && (c == theme.Waiting || c == theme.Good || c == theme.Bad)
}

// Head 是卡片的标题行：图标、标题，右端可以有一点信息。图标是灰的，只说这是什么。
func Head[V ui.StringValue](icon string, title V, right func()) ui.Element {
	return head(func() { Icon(icon, theme.IconHead, theme.Secondary) }, title, right)
}

// Ask 是在等你定的那张卡片的标题行，图标换成橙底的实心样子。of 是哪件事。
func Ask[V ui.StringValue](icon, of string, title V, right func()) ui.Element {
	return head(func() { AskMark(icon, of) }, title, right)
}

// AskMark 是 Ask 标题行前的那个橙底图标，单独给一行的行首用：这一行就是那件在等你的事。
func AskMark(icon, of string) ui.Element {
	sign, ok := solid[icon]
	if !ok {
		panic("kit: " + icon + " has no solid form")
	}
	return flagged(Icon(sign, theme.IconHead, theme.Waiting), of, always(Asks))
}

func head[V ui.StringValue](lead func(), title V, right func()) ui.Element {
	return Entry(theme.RowHead, lead, func() {
		ui.Text(title).Style(theme.Headline, s.Grow(1), s.MinWidth(0)).Role(ui.RoleHeading)
		if right != nil {
			right()
		}
	})
}

// Warn 是红的叹号，全应用只给三种事：批准了却没做，没同意就做了，和东西被传了出去。
// 一屏最多一处，看过就退成灰字。别的没成的事都用 Plainly。
func Warn(of string) ui.Element {
	return flagged(Icon(bang, theme.IconNote, theme.Bad), of, always(Alarm))
}

// Delete 是收不回的那一下：灰底红字，不做默认，回车和快捷键都按不动它。
// 只在问你「真的要删吗」和批准了就收不回来的审批里有，有几张就红几颗。通往那一问的按钮是平常的样子。
func Delete(label, of string, do func()) ui.Element {
	return regular.delete(label, of, do)
}

func (t tier) delete(label, of string, do func()) ui.Element {
	return t.filled(label, func() s.Color { return theme.Fill }, theme.Held, func() {
		flagged(ui.Text(label).Style(t.words, theme.OneLine, s.TextColor(theme.BadInk)), of, always(Gone))
	}, do)
}

// Seal 是应用自己核对过的章。平常是灰的，seen 为真、你正点开看证据时才是绿的。
func Seal(of string, seen func() bool) {
	ui.DynamicOn(seen, func(on bool) {
		ink, tone := theme.Secondary, Tone(0)
		if on {
			ink, tone = theme.Good, Checked
		}
		flagged(Icon(seal, theme.IconHead, ink), of, always(tone))
	})
}

// Dot 是左栏一行右端的圆点，人在别处时靠它找过来。lit 报告它在不在选中的一行上，在就是白的。
func Dot(of string, tone func() Tone, lit func() bool) ui.Element {
	return flagged(ui.Box().Style(s.Size(theme.Dot), s.Radius(theme.RadiusRound), s.Shrink(0), s.Background(func() s.Color {
		if lit() {
			return theme.OnAccent
		}
		return tone().ink()
	})).AccessHidden(true), of, tone)
}

// PaintAsk 在画布上画一个在等你的橙圆，头像右上角用。
func PaintAsk(p *ui.Painter, r ui.Rect, of string) {
	p.Fill(r, theme.Waiting, r.W/2)
	raise(Asks, of, r)
}

// Tally 是左栏一行右端的数，照系统的左栏：灰的字，没有底，选中了是白的。
func Tally[V ui.StringValue](n V, lit func() bool) ui.Element {
	return ui.Text(n).Style(theme.Body, theme.Figures, theme.OneLine, s.Shrink(0), s.TextColor(func() s.Color {
		if lit() {
			return theme.OnAccent
		}
		return theme.Secondary
	}))
}

// Plainly 照实写一件事怎么样了：没做成、停了、没接上、几条没看。次要色的小字，没有图标，也没有颜色。
// 全应用说这类话都用它，别自己拼。
func Plainly[V ui.StringValue](words V) ui.Element {
	return ui.Text(words).Style(theme.Note, theme.Figures, s.MaxLines(2), s.MinWidth(0))
}

// Renamed 让一个会变的名字换的时候淡过去，看得出变了，又不抢眼。
func Renamed(t ui.Element) ui.Element {
	return t.ContentTransition(ui.ContentTransition{Animation: theme.Fade})
}

// Because 把怎么样了和为什么连成一句，没有原因就只有前半句。
func Because(what, why string) string {
	if why == "" {
		return what
	}
	return locales.JoinColon(what, why)
}

// SideIcon 是左栏行首的图标：灰的，选中了是白的，窗口退到后面再淡一档。不用强调色，蓝在这里已经表示「有新的」。
func SideIcon(name string, chosen func() bool) {
	active := ui.Current().WindowActive()
	ui.Dynamic(func() {
		ink := theme.Secondary
		switch {
		case !active.Get():
			ink = theme.SideRest
		case chosen():
			ink = theme.OnAccent
		}
		Icon(name, theme.IconSide, ink)
	})
}

// Busy 是「正在忙」：系统的转圈，八根，0.8 秒一圈。它说明事情还在动，所以减弱动态效果时也转，停下来会像是卡住了。
// size 是 theme.Spinner 或 theme.SpinSmall。
func Busy(size float32) ui.Element {
	active := ui.Current().WindowActive()
	return ui.Box().Style(s.Size(theme.Pt(size)), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		p.AnimationFrameRate(30)
		head := float64(p.Now().UnixMilli()%theme.SpinTurn.Milliseconds()) / float64(theme.SpinTurn.Milliseconds()) * spokes
		dim := float32(1)
		if !active.Peek() {
			dim = theme.SpinRest // 退到后面的窗口里，系统的转圈也淡下去
		}
		thick, long := r.W/8, r.W*5/16
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		for i := range spokes {
			// 离领头那根多远：刚过去的最深，匀着淡下去，轮到它之前一下子又深上来。
			behind := math.Mod(head-float64(i)+spokes, spokes)
			share := 1 - behind/(spokes-1)
			if behind > spokes-1 {
				share = behind - (spokes - 1)
			}
			p.Transform(ui.Rotation(float32(i)*360/spokes).Around(cx, cy), func() {
				p.Fill(ui.Rect{X: cx - thick/2, Y: r.Y, W: thick, H: long}, theme.SpinInk.Alpha(dim*(theme.SpinFaint+(theme.SpinDeep-theme.SpinFaint)*float32(share))), thick/2)
			})
		}
	})
}

const spokes = 8

// PlayMark says that a picture is a frame of a film: pressing it plays. It is
// smaller on a small one. It has no color of its own, so it is not one of the
// marks above.
func PlayMark(room float32) {
	size, grade := theme.PlayMark, theme.IconPlay
	if room < theme.LookRow {
		size, grade = theme.PlaySmall, theme.IconPlaySmall
	}
	ui.Box().Style(s.Size(size), s.Radius(theme.RadiusRound), s.Background(theme.PlayGround), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		Icon("play.fill", grade, theme.PlayInk)
	})
}
