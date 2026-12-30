// Package kit 是我们自己的组件。页面只用这里的，不直接用框架的控件，
// 框架的接口变了只改这里。
package kit

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Follow 把一处会变的数据接进界面：watch 每叫一次就重读一遍 get，界面跟着变。
// 只能在视图里调用，视图没了就不再听。
func Follow[T any](watch func(fn func()) (stop func()), get func() T) *ui.Signal[T] {
	c := ui.Current()
	sig := ui.NewSignalFunc(get(), nil)
	ui.OnCleanup(watch(func() { c.Post(func() { sig.Set(get()) }) }))
	return sig
}

var (
	pressing = &ui.Transition{Animation: theme.Press, Pose: true, Colors: true, Opacity: true}
	arriving = &ui.Transition{Animation: theme.Quick, Pose: true, Opacity: true, Colors: true}
	// Tactile 是玻璃胶囊的手感：按下那一帧就缩一点。别的按钮只变深，不缩。
	Tactile = s.Of(ui.Animate(pressing), s.Pressed(s.Scale(theme.PressScale)))
	// Arrive 是小东西出现和离开：淡入，同时轻轻上来一点。
	Arrive = s.Of(ui.Animate(arriving), s.Enter(s.Opacity(0), s.Y(theme.XS)), s.Exit(s.Opacity(0)))
)

// Kind 是按钮的分量。
type Kind uint8

const (
	Plain     Kind = iota // 灰底
	Prominent             // 强调色底。一张卡片、一个窗口最多一颗，只在右端，永远是「让它往下走」
	Quiet                 // 没有底的链接色文字，只跟在一句话后面
)

// tier 是按钮的一档，和系统的三档一样。同一个地方的几颗用同一档。
type tier struct {
	height, inset, corner float32
	words                 s.Attr
}

var (
	small   = tier{theme.HeightSmall, theme.InsetSmall, theme.RadiusSmall, theme.Note}
	regular = tier{theme.HeightRegular, theme.InsetRegular, theme.RadiusControl, theme.Body}
	large   = tier{theme.HeightLarge, theme.InsetLarge, theme.RadiusRound, theme.Body}
)

// Button 是一个写着具体动作的按钮，常规那一档：卡片里、行里、设置里、空着的一页上都用它。
// 字会变的给一个函数，按钮还是那一个，焦点不丢。
func Button[V ui.StringValue](label V, k Kind, do func()) ui.Element {
	return regular.button(label, k, do)
}

// SmallButton 是小一档的按钮，只给一行里顺手的小操作，要紧的决定用 Button。
func SmallButton[V ui.StringValue](label V, do func()) ui.Element {
	return small.button(label, Plain, do)
}

// Large 画大一档的按钮，只有小窗口底下那一排用，Choices 把它交给你。
type Large struct{}

func (Large) Button[V ui.StringValue](label V, k Kind, do func()) ui.Element {
	if k == Quiet {
		panic("kit: the foot of a sheet has no Quiet button, use Plain")
	}
	return large.button(label, k, do)
}

// Delete 同 kit.Delete。
func (Large) Delete(label, of string, do func()) ui.Element { return large.delete(label, of, do) }

func (t tier) button[V ui.StringValue](label V, k Kind, do func()) ui.Element {
	rest, held, ink := func() s.Color { return theme.Fill }, theme.Held, theme.Label
	switch k {
	case Prominent:
		rest, held, ink = Lit(), theme.Pushed, theme.OnAccent
	case Quiet:
		return textButton(label, do)
	}
	return t.filled(label, rest, held, func() { ui.Text(label).Style(t.words, theme.OneLine, s.TextColor(ink)) }, do)
}

func (t tier) filled[V ui.StringValue](label V, rest func() s.Color, held s.Color, words, do func()) ui.Element {
	return ui.ButtonBase().Label(label).OnClick(do).Style(
		s.Height(theme.Pt(t.height)), s.Padding(0, t.inset), s.Radius(t.corner), s.Shrink(0),
		s.Background(rest), s.Pressed(s.Background(held)), s.Disabled(s.Background(theme.Fill))). // 按不了的主按钮和别的一样灰，系统也这样
		Children(words)
}

// Lit 是主按钮的底：强调色，窗口退到后面时和普通按钮一样。
func Lit() func() s.Color {
	active := ui.Current().WindowActive()
	return func() s.Color {
		if active.Get() {
			return theme.Accent
		}
		return theme.Fill
	}
}

// textButton 占的地方不比字大多少，和前面那句话排在一行里。点得到的范围往外多留一圈。
func textButton[V ui.StringValue](label V, do func()) ui.Element {
	b := ui.ButtonBase().Label(label).OnClick(do).Style(s.Padding(theme.XS), s.Margin(-theme.XS), s.Radius(theme.RadiusControl), s.Shrink(0), s.Pressed(s.Opacity(theme.Dimmed)))
	b.Children(func() { ui.Text(label).Style(theme.Note, theme.OneLine, s.TextColor(theme.Link)) })
	return b
}

// Hinted 给按钮的悬停提示带上快捷键。名字里不带，读屏另外报。
func Hinted[V ui.StringValue](b ui.Element, label V, mods ui.Modifiers, key ui.Key) ui.Element {
	hint := ui.ShortcutText(mods, key)
	switch l := any(label).(type) {
	case string:
		b.Tooltip(l + " " + hint)
	case func() string:
		b.Tooltip(func() string { return l() + " " + hint })
	}
	return b.KeyShortcuts(mods, key)
}

// ToolButton 是工具栏上的图标按钮，推进来那一页的头上也是。一样大的框，一样大的符号（IconBar）。
func ToolButton(symbol, label string, do func()) ui.Element {
	return tool(label, do).Style(s.Size(theme.Tool)).Children(func() { Icon(symbol, theme.IconBar, theme.Label) })
}

// tool 是工具栏上一颗按钮的底子：平常没有底，鼠标停上去和按着才有。
func tool[V ui.StringValue](label V, do func()) ui.Element {
	return ui.ButtonBase().Label(label).OnClick(do).Tooltip(label).Style(s.Height(theme.Tool), s.Radius(theme.RadiusRound), s.Shrink(0),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
}

// Face 是按钮的一张脸：图标和名字。
type Face struct {
	Symbol string
	Label  func() string
}

// FlipTool 是按一下就翻过来的 ToolButton，off 是没按下时的脸，on 是按下以后的。按钮一直是那一颗，焦点和鼠标都不丢。
func FlipTool(down func() bool, off, on Face, do func()) ui.Element {
	now := func() Face {
		if down() {
			return on
		}
		return off
	}
	return tool(func() string { return now().Label() }, do).Style(s.Size(theme.Tool)).Children(func() {
		Swap(func() string { return now().Symbol }, []string{off.Symbol, on.Symbol}, theme.Tool, func(symbol string) { Icon(symbol, theme.IconBar, theme.Label) })
	})
}

// ToolNews 是推进来那一页的头上写着字的一颗：别处有了什么动静，点它过去。tip 说去哪，busy 是那边还在忙。
// 只给会自己变的一句话，页上的动作用 ToolButton。
func ToolNews(symbol, words, tip string, busy bool, do func()) ui.Element {
	return tool(words, do).Tooltip(tip).Style(s.MinWidth(0), s.Shrink(1), s.Gap(theme.XS), s.Align(s.Center), s.Padding(0, theme.SM)).Children(func() {
		if busy {
			Busy(theme.Spinner)
		} else {
			Icon(symbol, theme.IconNote, theme.Label)
		}
		ui.Text(words).Style(theme.Note, theme.OneLine, s.MinWidth(0), s.MaxWidth(theme.Pt(theme.CapsuleLine)))
	})
}

// Recede 让窗口退到后面时，工具栏上的东西跟着淡下去，别的不淡。
func Recede() s.Attr {
	active := ui.Current().WindowActive()
	return s.Of(ui.Animate(&ui.Transition{Animation: theme.Fade, Opacity: true}), s.Opacity(func() float32 {
		if active.Get() {
			return 1
		}
		return theme.Behind
	}))
}

// Glass 让一个元素变成浮在内容上的玻璃，只给真的浮着的东西用：胶囊、提示、回到最新、拖文件时的那句话。
// 浅色底上玻璃自己几乎看不见，补一条细线和一点影子。窗口退到后面，影子就没了，和系统的工具栏一样是平的。
func Glass(el ui.Element, radius float32) ui.Element {
	active := ui.Current().WindowActive()
	return el.Style(s.Radius(radius), s.BorderWidth(theme.Hairline), s.BorderColor(theme.Separator), s.Dynamic(func() s.Attr {
		if active.Get() {
			return s.Shadow(theme.Float)
		}
		return s.Of()
	})).Material(glass.Glass{})
}

// Sheen 是玻璃按钮的底色：悬停、按下、on 为真时各深一档。玻璃会盖掉按钮自己的底，所以垫一层在里面。
// 放在按钮的 Children 里头一个，held 跟着按钮是不是正被按着。
func Sheen(b ui.Element, held *ui.Signal[bool], on func() bool) {
	over, active := ui.NewSignal(false), ui.Current().WindowActive()
	b.OnHover(over.Set).OnPress(held.Set)
	ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Radius(theme.RadiusRound), s.Background(func() s.Color {
		switch lit := on(); {
		case held.Get():
			return theme.Held
		case lit && over.Get():
			return theme.Fill
		case lit || over.Get():
			return theme.Hover
		case !active.Get():
			return theme.Flat
		}
		return s.Transparent
	}))
}

// Edge 盖在滚动内容的边上，solid 那么高全实，再往里淡出去：内容滚到工具栏和输入区底下时不见硬线。
// 淡出的那一截让开右边的滚动条。全实的那一段底下没有轨道：滚动的那一层用 ScrollbarInsets 让到它外面。
func Edge(solid func() float32, bottom bool) ui.Element {
	return EdgeOn(solid, bottom, func() s.Color { return theme.Canvas }, theme.ScrollerLane)
}

// EdgeOn 是 Edge，底下不是对话那张纸的时候，paper 说是什么底。lane 是淡出要让开的右边那一道，底下没有滚动条就是 0。
func EdgeOn(solid func() float32, bottom bool, paper func() s.Color, lane float32) ui.Element {
	e := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Height(func() s.Length { return s.Px(solid() + theme.EdgeFade) }))
	if bottom {
		e.Style(s.Bottom(0))
	} else {
		e.Style(s.Top(0))
	}
	return e.PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
		full := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: max(r.H-theme.EdgeFade, 0)}
		fade := ui.Rect{X: r.X, Y: r.Y + full.H, W: r.W - lane, H: r.H - full.H}
		ground := ui.Untrack(paper)
		from, to := ground, ground.Alpha(0)
		if bottom {
			full.Y, fade.Y = r.Y+r.H-full.H, r.Y
			from, to = to, from
		}
		p.Fill(full, ground, 0)
		p.FillGradient(fade, ui.LinearGradient{From: from, To: to, Angle: 180}, 0)
	})
}

// Card 是对话里一件能动手的东西：要你定的，后台任务。鲸鱼的话不装框，所以有框就说明这里能点。
// 里面不画线：行靠行高和字分开，标题半粗，原因是次要色。另一种内容（差异、命令、原文）放进 Inset。
// 按钮行用 Foot，离右边和底边一样远。
func Card(fn func()) ui.Element {
	c := ui.Column().Style(s.Width(s.Fill), s.Background(theme.Group), s.Radius(theme.RadiusCard), s.Overflow(s.Clip))
	c.Children(fn)
	return c
}

// Inset 是卡片里另一种内容的一块：差异、命令、原文、做法。浅一档的底，左右和卡片的行一样留 MD，
// 块和块之间 SM。里面的行用 Inside，行首的图标还在标题图标那条竖线上，字还从 theme.Lead 起。
func Inset(fn func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Padding(theme.XS, theme.MD)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Background(theme.Inset), s.Radius(theme.RadiusRow), s.Overflow(s.Clip)).Children(fn)
	})
}

// Inside 是 Inset 里一行的边距：左边让给块自己的边。
var Inside = s.PaddingLeft(0)

// Apart 是卡片里两件要你分别定的事之间的空，比行和行之间多。
func Apart() { ui.Box().Style(s.Height(theme.SM), s.Shrink(0)) }

// Tile is a card that is one button, all of it.
func Tile(fn func()) ui.Element {
	return ui.ButtonBase().Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Background(theme.Group), s.Radius(theme.RadiusCard), s.Overflow(s.Clip),
		s.Pressed(s.Background(theme.Held))).Children(fn)
}

// Entry 是卡片里的一行，至少 height 高。lead 画行首，居中在标题图标那一条线上，字都从 theme.Lead 起。
func Entry(height float32, lead, fn func()) ui.Element {
	return ui.Row().Style(line(height)).Children(entryIn(lead, fn))
}

// EntryButton 是点得动的一行。鼠标停在上面、按下去都不变色，和系统设置里的分组列表一样，底色不会挤到分隔线上。
func EntryButton(height float32, label string, do func(), lead, fn func()) ui.Element {
	return RingInside(ui.ButtonBase().Label(label).OnClick(do)).Style(line(height)).Children(entryIn(lead, fn))
}

// EntryCheck 是能勾的一行，点哪里都算。change 在你勾上或去掉以后叫。
func EntryCheck(height float32, label string, on *ui.Signal[bool], change, fn func()) ui.Element {
	return RingInside(ui.CheckboxBase(on).Label(label).OnChange(change)).Style(line(height)).
		Children(entryIn(func() { tickBox(on.Get) }, fn))
}

// EntryRadio 是几个里挑一个的一行，点下去就算选了。行首是系统单选的圆点，按着的时候亮。
func EntryRadio(height float32, label string, do, fn func()) ui.Element {
	held := ui.NewSignal(false)
	return EntryButton(height, label, do, func() { radio(held.Get) }, fn).OnPress(held.Set)
}

// tickBox 是系统的勾选框：没勾是一块浅灰，勾上是强调色。
func tickBox(on func() bool) {
	mark(theme.CheckCorner, on, func(p *ui.Painter, r ui.Rect) {
		p.StrokePath((&ui.Path{}).MoveTo(r.X+3.9, r.Y+8.5).LineTo(r.X+7, r.Y+11.9).LineTo(r.X+12.1, r.Y+4.2), 2, theme.OnAccent)
	})
}

// radio 是系统的单选圆点。
func radio(on func() bool) {
	mark(theme.CheckBox/2, on, func(p *ui.Painter, r ui.Rect) {
		const d = theme.RadioDot
		p.Fill(ui.Rect{X: r.X + (r.W-d)/2, Y: r.Y + (r.H-d)/2, W: d, H: d}, theme.OnAccent, d/2)
	})
}

func mark(corner float32, on func() bool, sign func(p *ui.Painter, r ui.Rect)) {
	lit := ui.Untrack(on)
	el := ui.Box().Style(s.Size(theme.CheckBox), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		if !lit {
			p.Fill(r, theme.Track, corner)
			return
		}
		p.Fill(r, theme.Accent, corner)
		sign(p, r)
	})
	ui.Effect(func() { lit = on(); el.Repaint() })
}

// RingInside 把焦点环画在按钮里面。铺满卡片和组的一行用它，画在外面会被圆角裁掉。
func RingInside(b ui.Element) ui.Element {
	return b.FocusRing(false).DrawOver(func(p *ui.Painter, r ui.Rect) {
		if b.FocusVisible() {
			const in = theme.XS
			p.FocusRing(ui.Rect{X: r.X + in, Y: r.Y + in, W: r.W - 2*in, H: r.H - 2*in}, theme.RadiusControl)
		}
	})
}

func entryIn(lead, fn func()) func() {
	return func() {
		ui.Box().Style(s.Width(theme.Pt(theme.LeadBox)), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(lead)
		fn()
	}
}

// Start 是一行的字此刻从哪起。from 按标准字号给，行首那一块跟着字长，两边的留白不变。
func Start(from float32) func() float32 {
	lead := max(0, from-theme.MD-theme.SM)
	return func() float32 { return from + lead*(theme.Ratio()-1) }
}

// Rule 是设置窗口里分行的线，从 from 起，右边和内容对齐。别处都不画，靠行高和留白分开。
func Rule(from float32) {
	ui.Box().Style(s.Height(theme.Line), s.Margin(0, theme.MD, 0, 0), s.MarginLeft(Start(from)), s.Background(theme.Separator), s.Shrink(0))
}

// Outcome 是办完一件事剩下的一行。icon 空着就是一个勾。
func Outcome(icon string, fresh bool, word, what string, more func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.HeightLarge))).Children(func() {
		if icon == "" {
			Tick(theme.IconRow, theme.Secondary, fresh)
		} else {
			Icon(icon, theme.IconRow, theme.Secondary)
		}
		ui.Text(word).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.Shrink(0), s.MaxWidth(s.Percent(theme.WordShare)))
		ui.Text(what).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.MinWidth(0))
		more()
	})
}

// Event 是对话里发生了一件事的那一行：提醒到了点，记住了一件事。不装框，靠左，前面一个灰图标，
// 上面一排正文，底下一排小字，Under 空着就只有一排。图标宽窄不一，字也都从同一条线起。
// Open 不是 nil 时，两排字连同行尾的箭头是一颗按钮，悬停才露出它那一块，点了去别处。
// Act 不空时最后是一颗写着它的小按钮，点了叫 Do。
// Done 不空是那颗按钮已经办完了：整行灰下去，什么都点不了，按钮的地方写着 Done。
// 字和原来的一处都不挪：有 Open 的，箭头那一格留着空，Done 的字在按钮上的字原来那一处。
type Event struct {
	Icon       string
	Top, Under string
	Open       func()
	Act        string
	Do         func()
	Done       string
}

// Line 画这一行。图标、箭头和行尾的按钮都对着上面那排的第一行，话长折成几行也不往中间跑。
func (e Event) Line() {
	tail := e.Act != "" || e.Done != ""
	// 按钮比一行字高，字往下让一半的差，和按钮在一条中线上。往上提按钮的话，装在会裁边的卡片里就被裁掉一截。
	drop := func(from float32) s.Attr {
		return s.MarginTop(func() float32 {
			if !tail {
				return from
			}
			return from + (theme.HeightSmall*theme.Ratio()-firstLineHigh())/2
		})
	}
	// 能点的那一块往外多让一圈，悬停露出来的底不贴着字，字还在原来的地方。办完了的也照这样让，字才不挪。
	block := s.Of(s.Gap(theme.SM), s.Align(s.Start), s.MinWidth(0), s.Padding(theme.XS, theme.SM), s.Margin(-theme.XS, 0, -theme.XS, -theme.SM), drop(-theme.XS), s.Radius(theme.RadiusControl))
	arrow := func(fn func()) { firstLine(fn).Style(s.Width(theme.Pt(theme.IconNote.Size))) }
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(theme.MD), s.Align(s.Start))
	if e.Open == nil || e.Done != "" {
		row.Role(ui.RoleStatus).Label(Say(e.Top, e.Under, e.Done))
	}
	row.Children(func() {
		switch {
		case e.Open == nil:
			ui.Row().Style(s.Gap(theme.SM), s.Align(s.Start), s.MinWidth(0), drop(0)).Children(func() { e.words(true) })
		case e.Done != "":
			ui.Row().Style(block).Children(func() {
				e.words(true)
				arrow(func() {})
			})
		default:
			ui.ButtonBase().Label(Say(e.Top, e.Under)).OnClick(e.Open).Style(block, s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held))).Children(func() {
				e.words(false)
				arrow(func() { Arrow() })
			})
		}
		switch {
		case e.Done != "":
			small.said(e.Done)
		case e.Act != "":
			SmallButton(e.Act, e.Do)
		}
	})
}

// said 是这一档按钮办完以后留下的字：没有底，点不了，字在按钮上的字那一处，次要色。
func (t tier) said(words string) {
	ui.Box().Style(s.Height(theme.Pt(t.height)), s.Padding(0, t.inset), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
		ui.Text(words).Style(t.words, theme.OneLine, s.TextColor(theme.Secondary))
	})
}

// firstLineHigh 是上面那排一行字有多高。
func firstLineHigh() float32 { return theme.SizeBody * theme.LeadPassage * theme.Ratio() }

// firstLine 是和一段话的第一行一样高的一格，里面的东西居中，在那一行的中线上。
func firstLine(fn func()) ui.Element {
	return ui.Box().Style(s.Height(firstLineHigh), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(fn)
}

// words 是图标和两排字。在按钮里的字选不了，选的话一按就成了点。
func (e Event) words(selectable bool) {
	firstLine(func() { Icon(e.Icon, theme.IconRow, theme.Secondary) }).Style(s.Width(theme.Pt(theme.EventGlyph)))
	ink := theme.Label
	if e.Done != "" {
		ink = theme.Secondary
	}
	Two(func() {
		top := ui.Text(e.Top).Style(theme.Body, theme.Passage, s.TextColor(ink))
		if selectable {
			top.Selectable()
		}
	}, func() {
		if e.Under != "" {
			Plainly(e.Under)
		}
	})
}

// Lack 是一样东西还差哪一步：差在哪，按钮上写什么。Flip 是差的就是那个开关，开关放在卡片上，
// 这时不用 Act。零值是什么都不差了。
type Lack struct {
	Why, Act string
	Flip     bool
}

// Turn 是卡片上那个开关管的：On 打开它，GoOn 叫鲸鱼接着做。
type Turn struct {
	On, GoOn func() error
}

// Lead 是对话里那张卡片：鲸鱼要用一样东西，它却用不了。关着的开关就在卡片上拨，别的只带你去那一页。
// 什么都不差了收成一行 ready。是在这张卡片上拨开的，这时叫鲸鱼接着做一次，不然叫你再跟它说一声。
func Lead(icon, title, ready string, lack func() Lack, open func(), turn Turn) {
	flipped := false // 在这张卡片上拨开了，还没叫它接着做
	ui.DynamicOn(lack, func(l Lack) {
		if l == (Lack{}) {
			detail := locales.OfferReadyAgain()
			if flipped {
				flipped = false
				// 叫不成的，比如引擎看着还差一步，就照旧让你跟它说，不说它接着做了。
				if turn.GoOn() == nil {
					detail = locales.OfferWentOn()
				}
			}
			Outcome("", false, ready, detail, func() {})
			return
		}
		Card(func() {
			Head(icon, title, nil)
			Entry(theme.Row, func() {}, func() {
				ui.Text(l.Why).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
				if l.Flip {
					on := ui.NewSignal(false)
					Toggle(on, title, func() {
						if !on.Peek() {
							return
						}
						if err := turn.On(); err != nil {
							on.Set(false)
							Tell(locales.CommonNotChanged(), err)
							return
						}
						flipped = true
					})
				}
			})
			if !l.Flip {
				Foot(func() { Button(l.Act, Prominent, open) })
			}
		}).Role(ui.RoleGroup).Label(title)
	})
}

// Foot 是卡片的按钮行，靠右，离右边和底边都是 MD，角上看着才匀。栏窄字大放不下时换到下一行。
func Foot(fn func()) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(theme.SM, theme.MD, theme.MD, theme.MD), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.End), s.Wrap(true)).Children(fn)
}

// Meter 是一条细进度，满了也还是这个颜色，超没超由旁边的字说。
func Meter(now func() float64) ui.Element {
	el := ui.Box().Style(s.Width(s.Fill), s.Height(theme.XS)).Role(ui.RoleProgress)
	at := ui.AnimateTo(func() float32 { return float32(max(now(), 0)) }, theme.Slide)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, theme.Fill, r.H/2)
		if v := at.Peek(); v > 0 {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(r.W*v, r.H), H: r.H}, theme.Accent, r.H/2)
		}
	})
	ui.Effect(func() { at.Get(); el.Repaint() })
	return el
}

// Ring 是一行右端的进度圈。
func Ring(now func() float64) ui.Element {
	at := ui.Untrack(now)
	el := ui.Box().Style(s.Size(theme.Ring), s.Shrink(0)).Role(ui.RoleProgress).Draw(func(p *ui.Painter, r ui.Rect) {
		const line = 2.5
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		path := func() *ui.Path { return (&ui.Path{}).Circle(cx, cy, (r.W-line)/2) }
		p.StrokePath(path(), line, theme.Fill)
		if share := float32(min(max(at, 0), 1)); share > 0 {
			p.Transform(ui.Rotation(-90).Around(cx, cy), func() { p.StrokePath(path().Trim(0, share), line, theme.Accent) })
		}
	})
	ui.Effect(func() { at = now(); el.Repaint() })
	return el
}

// Chevron 是展开的箭头，打开时转过去。
func Chevron(open func() bool) ui.Element {
	turn := ui.AnimateTo(func() float32 {
		if open() {
			return 90
		}
		return 0
	}, theme.Quick)
	return Arrow().Style(ui.LivePose(ui.AnimatedPose{Rotate: turn}))
}

// Arrow 是一行右端「点了去别处」的箭头。和会转的 Chevron 装在同一个方框里，上下两行的箭头才在一条竖线上。
func Arrow() ui.Element {
	return ui.Box().Style(s.Size(theme.IconNote.Size), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).
		Children(func() { Icon("chevron.right", theme.IconTick, theme.Tertiary) })
}

// Opens 是一行右端「点了在上面浮出一块」的箭头，朝上，和 Arrow 一样大。
func Opens() ui.Element {
	return ui.Box().Style(s.Size(theme.IconNote.Size), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).
		Children(func() { Icon("chevron.up", theme.IconTick, theme.Tertiary) })
}

// Trail 是一行灰字，说一样东西从哪来，点了去那里。
func Trail(label func() string, do func()) ui.Element {
	return ui.ButtonBase().Label(label).OnClick(do).Style(s.Padding(theme.XS), s.Margin(-theme.XS), s.Gap(theme.XS), s.Align(s.Center), s.Radius(theme.RadiusControl), s.MaxWidth(s.Fill), s.Pressed(s.Background(theme.Held))).Children(func() {
		ui.Text(label).Style(theme.Note, theme.OneLine, s.MinWidth(0))
		Arrow()
	})
}

// Dialog 是盖在窗口上、先办完它的小窗口，居中，后面压暗一点。它总比窗口矮，上下都看得见窗口，
// 里面放不下的自己滚。open 比窗口活得久的，窗口关了要自己关掉，不然下次打开窗口它又弹出来。
func Dialog(open *ui.Signal[bool], width float32, fn func(panel ui.Element)) {
	size := ui.Current().Size()
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Background(theme.Scrim), ui.Animate(&ui.Transition{Animation: theme.Fade, ExitDuration: theme.SheetAway, ExitEase: ui.Linear, Colors: true, Opacity: true}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
		sheet(panel, width)
		panel.Style(s.Width(theme.Pt(width)), s.MaxHeight(func() float32 { return size.Get().Height - 2*theme.XL })) // 字大了，一行还放得下一样多
		// 小窗口在压暗的那层里，收走时跟着它一起淡，自己只管往上走。
		panel.Style(s.Padding(theme.LG), s.Gap(theme.LG), ui.Animate(&ui.Transition{Animation: theme.Sheet, ExitDuration: theme.SheetAway, ExitEase: ui.EaseInOut, Opacity: true, Pose: true}), s.Enter(s.Opacity(0), s.Y(-theme.LG)), s.Exit(s.Y(-theme.LG)))
		fn(panel)
	})
}

// Aside 是小窗口的上半截：图在左，标题和要说的、要填的在右。
func Aside(picture func(), title string, fn func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.LG)).Children(func() {
		picture()
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.SM)).Children(func() {
			ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
			fn()
		})
	})
}

// Choices 是小窗口底下的一排按钮，靠右，按字取宽，都用给你的 big 画。卡片底下的那排是 Foot。
// 往下走的在最右，不往下走、又不是取消的那颗（「归档」「跳过这一版」）放最左。只有一颗时它是 Prominent，写「完成」。
func Choices(fn func(big Large)) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.End)).Children(func() { fn(Large{}) })
}

// Drop 是从上面落下来的面板，搜索用。后面不压暗，也没有进出场动画：键盘一按就要能打字。
func Drop(open *ui.Signal[bool], width float32, fn func(panel ui.Element)) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Background(s.Transparent), s.Justify(s.Start), s.Align(s.Center), s.PaddingTop(theme.BarHeight*2), s.Enter(), s.Exit())
		sheet(panel, width)
		panel.Style(s.Overflow(s.Clip))
		fn(panel)
	})
}

func sheet(panel ui.Element, width float32) {
	Raise(panel, theme.Lift).Style(s.Direction(s.Vertical), s.Width(width), s.MaxWidth(s.Percent(94)))
}

// Raise 是浮起来的面，全应用一种：圆角 16，底是 Raised，一圈细边，一道影子。
// 影子两档：盖在整个窗口上的小窗口和 ⌘K 用 theme.Lift，浮在内容上的（查找条、简介、播放条）用 theme.Float。
func Raise(el ui.Element, shadow s.BoxShadow) ui.Element {
	return el.Style(s.Radius(theme.RadiusPanel), s.Background(theme.Raised), s.BorderWidth(theme.Hairline), s.BorderColor(theme.Separator), s.Shadow(shadow))
}

// DropHint 是拖着文件经过时，接得住的那一块上面的提示：整块亮一点，中间一颗胶囊写松手会怎样。
// past 是比放它的那一块每边多出多少。
func DropHint(icon string, words func() string, past float32) {
	ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(-past), s.Bottom(-past), s.Left(-past), s.Right(-past),
		s.Background(theme.Dropping), s.Align(s.Center), s.Justify(s.Center), Arrive).Children(func() {
		Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.Pt(theme.Toast)), s.Padding(0, theme.MD), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			Icon(icon, theme.IconRow, theme.Accent)
			ui.Text(words).Style(theme.Headline)
		})
	})
}

// Toasts 摆窗口里的提示条。place 说它们排在哪一块，提示条贴着那一块的底，居中，
// 不会盖住正在打字的输入框。给回它们此刻一共占多大，一条都没有就是 0。
func Toasts(place s.Attr) ui.Reader[ui.Size] {
	var size ui.Reader[ui.Size]
	ui.ToastViewportBase(func(v ui.Element) {
		size = v.Size()
		v.PassThrough(true).Style(s.Position(s.Absolute), s.Align(s.Center), s.Gap(theme.SM), place)
	}, func(t ui.ToastParts) {
		Glass(t.Root, theme.RadiusRound).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(theme.SM), s.MinHeight(theme.Pt(theme.Toast)), s.MaxWidth(s.Fill), s.Padding(theme.SM, theme.PanelInset), Arrive)
		t.Root.Children(func() {
			ui.Text(t.Title).Style(theme.Body, theme.OneLine, s.MinWidth(0))
			if t.Description != "" {
				ui.Text(t.Description).Style(theme.Note, theme.OneLine, s.MinWidth(0))
			}
			if t.Action != "" {
				t.ActionButton().Style(s.Padding(theme.XS), s.Margin(-theme.XS, -theme.SM, -theme.XS, 0), s.Radius(theme.RadiusControl), s.Shrink(0), s.Pressed(s.Opacity(theme.Dimmed))).
					Children(func() { ui.Text(t.Action).Style(theme.Body, s.TextColor(theme.Link)) })
			}
		})
	})
	return size
}

// Tell 把没做成的事说给用户，成了就什么都不说。只在事件里叫。
func Tell(title string, err error) {
	if err != nil {
		ui.Current().AddToast(ui.Toast{Title: title, Description: err.Error()})
	}
}

// Segments 是并排挑一个的控件，照系统的样子：几段一样宽，选中的一段是强调色，
// 没选中的两段之间一根竖线。窗口退到后面时，选中的那段变灰。
func Segments(at *ui.Signal[int], label string, names ...string) ui.Element {
	active := ui.Current().WindowActive()
	parts := ui.SegmentedBase(at)
	each := make([]s.Track, len(names))
	for i := range each {
		each[i] = s.Fr(1)
	}
	return parts.Group.Label(label).Style(s.Columns(s.Tracks(each...)), s.Height(theme.Pt(theme.HeightRegular)), s.Radius(theme.RadiusControl), s.Background(theme.Fill), s.Shrink(0)).Children(func() {
		for i, name := range names {
			chosen := func() bool { return at.Get() == i }
			b := parts.Segment().Label(name)
			b.Style(s.Height(s.Fill), s.Padding(0, theme.SegmentInset), s.Radius(theme.RadiusControl), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
				switch {
				case !chosen():
					return s.Pressed(s.Background(theme.Fill))
				case !active.Get():
					return s.Background(theme.Rested)
				}
				return s.Background(theme.Accent)
			}))
			b.Children(func() {
				ui.Text(name).Style(theme.Body, theme.OneLine, s.TextColor(func() s.Color {
					if chosen() {
						return theme.OnAccent
					}
					return theme.Label
				}))
			})
			if i == 0 {
				continue
			}
			apart := func() bool { return !chosen() && at.Get() != i-1 }
			b.Draw(func(p *ui.Painter, r ui.Rect) {
				if ui.Untrack(apart) {
					h := r.H - 2*theme.SegmentRule
					p.Fill(ui.Rect{X: r.X, Y: r.Y + theme.SegmentRule, W: theme.Line, H: h}, theme.Tertiary, 0)
				}
			})
			ui.Effect(func() { apart(); b.Repaint() })
		}
	})
}

// Mirror 是跟着 get 走的开关值。开关自己先拨过去，数据随后跟上，两边是同一个就不会跳。
func Mirror(get func() bool) *ui.Signal[bool] {
	on := ui.NewSignal(ui.Untrack(get))
	ui.Watch(get, func(now, _ bool) { on.Set(now) })
	return on
}

// Field 是一行的输入框，和常规的按钮一样高一样圆：细边，聚焦时那条边变成强调色，外面不加圈。
func Field(value *ui.Signal[string], placeholder string) *ui.TextInputElement {
	f := ui.TextInput(value).Placeholder(placeholder)
	f.Style(s.Height(theme.Pt(theme.HeightRegular)), s.MinHeight(0), s.Radius(theme.RadiusControl), s.Background(theme.Well), s.BorderWidth(theme.Line), s.BorderColor(theme.Separator), s.Padding(0, theme.SM),
		theme.Body, s.PlaceholderColor(theme.Secondary), glow())
	f.FocusRing(false)
	return f
}

// ShortcutField 是录快捷键的框，和 Field 是一家。框架的框自己带边，底和圆角从主题里取，所以给它换一份。
// 它自己定了至少 28 高，外面改不了。只给它一颗常规按钮的地方，居中，上下各露出去一点，那一行还是和别的行一样高。
func ShortcutField(value *ui.Signal[ui.KeyShortcut], label string, recording func(bool), change func()) {
	c := ui.Current()
	ui.Themed(func() *ui.Theme {
		t := *c.Theme()
		t.Surface, t.Radius = theme.Well, theme.RadiusControl
		return &t
	}).Style(s.Background(s.Transparent), s.Width(theme.Pt(theme.FieldWidth)), s.Height(theme.Pt(theme.HeightRegular)), s.Direction(s.Horizontal), s.Align(s.Center), s.Shrink(0)).Children(func() {
		rec := ui.ShortcutRecorder(value)
		rec.OnRecording(recording)
		rec.OnChange(change)
		rec.Label(label).Style(s.Width(s.Fill))
	})
}

// Blank 是空着的一页：一个图标、一句话，说得出下一步就再加一句，再给按钮。一句话就说得清的，title 空着，只写 detail。
func Blank(icon, title, detail string, more func()) ui.Element {
	return ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(theme.SM), s.Padding(theme.XL)).Children(func() {
		Icon(icon, theme.IconHero, theme.Tertiary)
		if title != "" {
			ui.Text(title).Style(theme.Headline, s.TextAlign(s.Center), s.Margin(theme.XS, 0, 0, 0)).Role(ui.RoleHeading)
		}
		if detail != "" {
			ui.Text(detail).Style(theme.Body, theme.Passage, s.TextColor(theme.Secondary), s.TextAlign(s.Center), s.MaxWidth(theme.Pt(theme.SheetWidth)))
		}
		if more != nil {
			ui.Row().Style(s.Gap(theme.SM), s.Margin(theme.MD, 0, 0, 0)).Children(more)
		}
	})
}

// None 是一块地方里一条都没有：没搜到，或者还没有记录。一句居中的灰字。整页空着、有下一步的用 Blank。
func None[V ui.StringValue](words V) ui.Element {
	return ui.Text(words).Style(theme.Body, s.TextColor(theme.Secondary), s.Width(s.Fill), s.TextAlign(s.Center), s.Padding(theme.XL, theme.PanelInset)).Role(ui.RoleStatus)
}

// Panel 是一组行，右栏、设置都用它。只有一层底。设置窗口的行间用 Rule 画线，别处的不画。
func Panel(fn func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Background(theme.Group), s.Radius(theme.RadiusCard), s.Overflow(s.Clip)).Children(fn)
}

// few 是右栏一组先亮出几行，再多就收着。
const few = 3

// Section 是右栏里的一组：标题，底下一组行。空的就整组不出现，超过 few 行先收着，
// 标题右端一颗「全部」就地摊开，摊开了同一颗写「收起」。all 是「全部」的说法。
func Section[T any](title string, items func() []T, key func(T) int64, all func(n int) string, fn func(T)) {
	SectionWith(title, items, key, all, SectionMore{}, fn)
}

// SectionMore 是 Section 可有可无的几样。
type SectionMore struct {
	// All 是点了「全部」去哪，nil 就地摊开。去哪都是标题右端同一颗按钮。
	All func()
	// Add 是标题右端那颗加号做什么，AddName 是它叫什么。一条都没有时加号不出现，那一组只有 Empty 那一行。
	Add     func()
	AddName string
	// Empty 是一条都没有时留的那一行，点了也是 Add。空着就整组不出现。
	Empty string
	// Few 是先亮出几行，nil 就是 few 行。
	Few func() int
}

// SectionWith 同 Section，more 说「全部」去哪、标题右端有没有加号。
func SectionWith[T any](title string, items func() []T, key func(T) int64, all func(n int) string, more SectionMore, fn func(T)) {
	n := func() int { return len(items()) }
	open := ui.NewSignal(false)
	some := more.Few
	if some == nil {
		some = func() int { return few }
	}
	rows := func(from, to func(n int) int) {
		ui.For(ui.NewMemoFunc(func() []T { list := items(); return list[from(len(list)):to(len(list))] }, nil), key, func(v T) {
			ui.Column().Style(s.Width(s.Fill)).Children(func() { fn(v) }) // 组里的行不画线，和访达的预览栏一样靠行高分开
		})
	}
	first := func(n int) int { return min(n, some()) }
	folds := func() bool { return n() > some() }
	ui.Show(func() bool { return n() > 0 || more.Empty != "" }, func() {
		BlockWith(title, "", func() {
			ui.Show(folds, func() {
				if more.All != nil {
					Turning(func() string { return all(n()) }, more.All)
					return
				}
				Turning(func() string {
					if open.Get() {
						return locales.CommonLess()
					}
					return all(n())
				}, func() { open.Set(!open.Peek()) }).Expanded(open)
			})
			if more.Add != nil {
				ui.Show(func() bool { return n() > 0 }, func() {
					QuietIcon(SymAdd, more.AddName, more.Add).Style(s.Margin(-theme.SM, -theme.XS, -theme.SM, 0))
				})
			}
		}, func() {
			rows(func(int) int { return 0 }, first)
			Reveal(open.Get, func() { rows(first, func(n int) int { return n }) })
			ui.Show(func() bool { return n() == 0 }, func() {
				AddLine(more.Empty, more.Add)
			})
		})
	})
}

// Block 是右栏里的一组，首页和推进去的页都用它：标题，底下一张底板。title 和 under 同 Group。
// 右栏窄，内容是主角，标题是灰的小字 Section。黑粗的 Headline 是表单里的分组，用 Group。
func Block(title, under string, fn func()) { BlockWith(title, under, nil, fn) }

// BlockWith 同 Block，标题右端还能放按钮。
func BlockWith(title, under string, aside, fn func()) {
	grouped(title, under, theme.Section, s.Height(theme.Pt(theme.SectionRow)), aside, fn)
}

// Line 是组里点得动的一行，height 是 theme.Row 或 theme.RowTall。鼠标停在上面、按下去都不变色，和系统设置一样。
func Line(label string, height float32, do func(), fn func()) ui.Element {
	return RingInside(ui.ButtonBase().Label(label).OnClick(do)).Group().Style(line(height)).Children(fn)
}

// AddLine 是能新加一样的那一行，「新建连接器…」「添加文件夹…」，一组空着时占位的那行也是它：
// 前面一个加号，字是正文的颜色，看得出能点。加号排在图标那一列，字从 theme.Lead 起。
func AddLine(label string, do func()) ui.Element {
	return EntryButton(theme.Row, label, do, func() { Icon(SymAdd, theme.IconRow, theme.Secondary) }, func() {
		ui.Text(label).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
	})
}

// Still 是组里点不动的一行。
func Still(height float32, fn func()) ui.Element { return ui.Row().Style(line(height)).Children(fn) }

// line 是一行的骨架。上下留的跟着字走，常规的控件放进去正好还是一行那么高。
func line(height float32) s.Attr {
	return s.Of(s.Width(s.Fill), s.MinHeight(theme.Pt(height)), s.Padding(0, theme.MD), s.PaddingTop(theme.Pt(theme.RowInset)), s.PaddingBottom(theme.Pt(theme.RowInset)),
		s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.Start))
}

// TallWhen 让一行在底下多出一排字时（two）变成两行字的高，平常是一行字的高。
func TallWhen(two func() bool) s.Attr {
	return s.MinHeight(func() float32 {
		if two() {
			return theme.RowTall * theme.Ratio()
		}
		return theme.Row * theme.Ratio()
	})
}

// Two 是一行里上下两排字：上面一排正文，下面一排小字。
func Two(top, under func()) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
		top()
		under()
	})
}

// Offer 是一句能点的话，自己一块浅底，几句排在一起时块和块隔 SM，不套一张大板，也不画线：
// 空白页上能先说的几句。按下去深一档，和 Tile 一样。
func Offer(label string, do func()) ui.Element {
	return RingInside(ui.ButtonBase().Label(label).OnClick(do)).Style(line(theme.Row), s.Background(theme.Group), s.Radius(theme.RadiusRow), s.Pressed(s.Background(theme.Held))).Children(func() {
		ui.Text(label).Style(theme.Body, s.Grow(1), s.MinWidth(0))
	})
}
