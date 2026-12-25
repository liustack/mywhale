// Package kit 是我们自己的组件。页面只用这里的，不直接用框架的控件，
// 框架的接口变了只改这里。
package kit

import (
	"strconv"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	// Tactile 是按得动的东西共用的手感：按下那一帧就缩一点。
	Tactile = s.Of(ui.Animate(pressing), s.Pressed(s.Scale(theme.PressScale)))
	// Arrive 是小东西出现和离开：淡入，同时轻轻上来一点。
	Arrive = s.Of(ui.Animate(arriving), s.Enter(s.Opacity(0), s.Y(theme.XS)), s.Exit(s.Opacity(0)))
)

// Kind 是按钮的分量。
type Kind uint8

const (
	Plain     Kind = iota // 灰底
	Prominent             // 实底，一屏里最多一个，是默认的那个
	Quiet                 // 没有底，悬停才有
	Danger                // 收不回的
)

func buttonLook(k Kind) (rest, over s.Color, ink s.Color) {
	switch k {
	case Prominent:
		return theme.Text, theme.Text.Alpha(0.88), theme.Canvas
	case Quiet:
		return s.Transparent, theme.Hover, theme.Secondary
	case Danger:
		return theme.CoralWash, theme.CoralWash, theme.Coral
	}
	return theme.Pressed, theme.Chosen, theme.Text
}

// Button 是一个写着具体动作的按钮。
func Button(label string, k Kind, do func()) ui.Element {
	return KeyButton(label, "", func() bool { return false }, k, do)
}

// KeyButton 还写着它的快捷键 keys，armed 为真时才写。
func KeyButton(label, keys string, armed func() bool, k Kind, do func()) ui.Element {
	rest, over, ink := buttonLook(k)
	b := ui.ButtonBase().Label(label).OnClick(do).Style(
		s.Height(theme.Pt(theme.Control)), s.Padding(0, theme.MD+theme.Hair), s.Gap(theme.SM), s.Radius(theme.RadiusRound), s.Shrink(0),
		s.Background(rest), s.Hover(s.Background(over)), Tactile)
	b.Children(func() {
		w := s.Medium
		if k == Quiet {
			w = s.Regular
		}
		ui.Text(label).Style(s.FontSize(theme.Pt(theme.SizeLabel)), s.FontWeight(w), s.TextColor(ink), theme.OneLine)
		ui.Show(armed, func() {
			ui.Text(keys).Style(s.FontSize(theme.Pt(theme.SizeCaption)), s.TextColor(ink), s.Opacity(0.6)).AccessHidden(true)
		})
	})
	return b
}

// IconButton 是只有图标的按钮，label 是它的名字，读屏和悬停提示都用它。
func IconButton(symbol, label string, do func()) ui.Element {
	return iconButton(symbol, label, theme.Control, theme.IconBar, do)
}

// ToolButton 是工具栏上的图标按钮，比别处的大一号。
func ToolButton(symbol, label string, do func()) ui.Element {
	return iconButton(symbol, label, theme.Tool, theme.IconTool, do)
}

func iconButton(symbol, label string, size float32, grade theme.Icon, do func()) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).OnClick(do).Style(
		s.Size(size), s.Radius(theme.RadiusRound), s.Shrink(0),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed)), Tactile)
	b.Children(func() { Icon(symbol, grade, theme.Text) })
	return b
}

// Glass 让一个元素变成浮在内容上的玻璃，只给真的浮着的东西用：提示、回到最新、拖文件时的那句话。
// 浅色底上玻璃自己几乎看不见，补一条细线和一点影子。
func Glass(el ui.Element, radius float32) ui.Element {
	return el.Style(s.Radius(radius), s.BorderWidth(theme.Thread), s.BorderColor(theme.GlassLine), s.Shadow(theme.Float)).Material(glass.Glass{Tint: theme.GlassInk})
}

// Sheen 是玻璃按钮的底色：悬停、按下、on 为真时各深一档。玻璃会盖掉按钮自己的底，所以垫一层在里面。
// 放在按钮的 Children 里头一个，held 跟着按钮是不是正被按着。
func Sheen(b ui.Element, held *ui.Signal[bool], on func() bool) {
	over := ui.NewSignal(false)
	b.OnHover(over.Set).OnPress(held.Set)
	ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Radius(theme.RadiusRound), ui.Animate(pressing), s.Background(func() s.Color {
		switch lit := on(); {
		case held.Get():
			return theme.Pressed
		case lit && over.Get():
			return theme.Chosen
		case lit || over.Get():
			return theme.Hover
		}
		return s.Transparent
	}))
}

// Edge 盖在滚动内容的边上，solid 那么高全实，再往里淡出去：内容滚到工具栏和输入区底下时不见硬线。
func Edge(solid func() float32, bottom bool) ui.Element {
	e := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Height(func() s.Length { return s.Px(solid() + theme.EdgeFade) }))
	if bottom {
		e.Style(s.Bottom(0))
	} else {
		e.Style(s.Top(0))
	}
	return e.PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
		full := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: max(r.H-theme.EdgeFade, 0)}
		fade := ui.Rect{X: r.X, Y: r.Y + full.H, W: r.W, H: r.H - full.H}
		from, to := theme.Canvas, theme.Canvas.Alpha(0)
		if bottom {
			full.Y, fade.Y = r.Y+r.H-full.H, r.Y
			from, to = to, from
		}
		p.Fill(full, theme.Canvas, 0)
		p.FillGradient(fade, ui.LinearGradient{From: from, To: to, Angle: 180}, 0)
	})
}

// Card 是对话里一件能动手的东西。鲸鱼的话不装框，所以有框就说明这里能点。
func Card(fn func()) ui.Element {
	c := ui.Column().Style(s.Width(s.Fill), s.Background(theme.Sheet), s.Radius(theme.RadiusCard), s.Padding(theme.MD+theme.Hair), s.Gap(theme.MD))
	c.Children(fn)
	return c
}

// Inset 是卡片里陷下去的一块，放文件、命令、证据这些要核对的内容。
func Inset(fn func()) ui.Element {
	b := ui.Column().Style(s.Width(s.Fill), s.Background(theme.Canvas), s.Radius(theme.RadiusControl), s.Overflow(s.Clip))
	b.Children(fn)
	return b
}

// Count 是一个数，浮标橙的只用来数「等你处理」。
func Count[V ui.StringValue](n V, waiting bool) ui.Element {
	bg, ink := s.Color(theme.Accent), s.Color(s.Palette.AccentText)
	if waiting {
		bg, ink = theme.BuoyFill, theme.OnFill
	}
	return ui.Text(n).Style(s.FontSize(theme.Pt(theme.SizeCaption)), s.FontWeight(s.Medium), s.TextColor(ink), s.Background(bg),
		s.Radius(theme.RadiusRound), s.Padding(1.5, 6), s.MinWidth(18), s.TextAlign(s.Center), theme.Figures, s.Shrink(0))
}

// Meter 是一条细进度。小于 0 是说不准，画一段来回走的。
func Meter(now func() float64) ui.Element {
	el := ui.Box().Style(s.Width(s.Fill), s.Height(theme.XS)).Role(ui.RoleProgress)
	at := ui.AnimateTo(func() float32 { return float32(max(now(), 0)) }, theme.Slide)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, theme.Pressed, r.H/2)
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(r.W*at.Peek(), r.H), H: r.H}, theme.Accent, r.H/2)
	})
	ui.Effect(func() { at.Get(); el.Repaint() })
	return el
}

// Pulse 是「正在进行」的标记：一个点，一呼一吸。它说明事情还在动，所以减弱动态效果时停在最亮。
func Pulse(size float32, color s.Color) ui.Element {
	return ui.Box().Style(s.Size(size), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		a := float32(1)
		if !p.ReduceMotion() {
			a = breath(p.Now().UnixMilli())
			p.AnimationFrameRate(30)
		}
		d := r.W * 0.5
		p.Fill(ui.Rect{X: r.X + (r.W-d)/2, Y: r.Y + (r.H-d)/2, W: d, H: d}, color.Alpha(0.35+0.65*a), d/2)
	})
}

// Winding 是「正在停」：一圈在收的弧线，和「在做」的呼吸点分得开。
func Winding(size float32, ink s.Color) ui.Element {
	return ui.Box().Style(s.Size(size), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		turn := float32(0)
		if !p.ReduceMotion() {
			turn = float32(p.Now().UnixMilli()%900) / 900 * 360
			p.AnimationFrameRate(60)
		}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		ring := (&ui.Path{}).Circle(cx, cy, r.W/2-1).Trim(0, 0.7)
		p.Transform(ui.Rotation(turn).Around(cx, cy), func() { p.StrokePath(ring, 1.8, ink) })
	})
}

// Chevron 是展开的箭头，打开时转过去。
func Chevron(open func() bool) ui.Element {
	turn := ui.AnimateTo(func() float32 {
		if open() {
			return 90
		}
		return 0
	}, theme.Quick)
	return ui.Box().Style(s.Size(theme.IconNote.Size), s.Align(s.Center), s.Justify(s.Center), ui.LivePose(ui.AnimatedPose{Rotate: turn})).
		Children(func() { Icon("chevron.right", theme.IconTick, theme.Tertiary) })
}

// Heading 是一组东西的小标题。
func Heading[V ui.StringValue](text V) ui.Element {
	return ui.Text(text).Style(s.FontSize(theme.Pt(theme.SizeCaption)), s.FontWeight(s.Semibold), s.TextColor(theme.Tertiary), theme.OneLine).Role(ui.RoleHeading)
}

// Dialog 是盖在窗口上、先办完它的小窗口，居中，后面压暗一点。
func Dialog(open *ui.Signal[bool], width float32, fn func(panel ui.Element)) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Background(theme.Scrim), ui.Animate(&ui.Transition{Animation: theme.Fade, Colors: true, Opacity: true}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
		sheet(panel, width)
		panel.Style(s.Padding(theme.XL), ui.Animate(&ui.Transition{Animation: theme.Quick, Opacity: true, Pose: true}), s.Enter(s.Opacity(0), s.Scale(theme.PressScale)), s.Exit(s.Opacity(0)))
		fn(panel)
	})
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
	panel.Style(s.Direction(s.Vertical), s.Width(width), s.MaxWidth(s.Percent(94)), s.Radius(theme.RadiusPanel), s.Background(theme.Raised), s.BorderWidth(0.5), s.BorderColor(theme.GlassLine), s.Shadow(theme.Lift))
}

// Toasts 摆窗口里的提示条。place 说它们排在哪一块，提示条贴着那一块的底，居中，
// 不会盖住正在打字的输入框。
func Toasts(place s.Attr) {
	ui.ToastViewportBase(func(v ui.Element) {
		v.PassThrough(true).Style(s.Position(s.Absolute), s.Align(s.Center), s.Gap(theme.SM), place)
	}, func(t ui.ToastParts) {
		Glass(t.Root, theme.RadiusRound).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(theme.MD), s.MinHeight(theme.ToastHeight), s.MaxWidth(s.Fill), s.Padding(theme.XS+1, theme.XS+1, theme.XS+1, theme.LG), s.Background(theme.Raised), Arrive)
		t.Root.Children(func() {
			ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MinWidth(0), s.PaddingRight(theme.MD)).Children(func() {
				if t.Type == "error" {
					Icon("exclamationmark.circle.fill", theme.IconBar, theme.Coral)
				}
				ui.Text(t.Title).Style(theme.Label, theme.OneLine, s.MinWidth(0))
				if t.Description != "" {
					ui.Text(t.Description).Style(theme.Small, theme.OneLine, s.MinWidth(0))
				}
			})
			if t.Action != "" {
				t.ActionButton().Style(s.Height(theme.Pt(theme.Control)), s.Padding(0, theme.MD+theme.Hair), s.Radius(theme.RadiusRound), s.Shrink(0), s.Background(theme.Pressed), s.Hover(s.Background(theme.Chosen)), Tactile).
					Children(func() { ui.Text(t.Action).Style(theme.Item) })
			}
		})
	})
}

// Tell 把没做成的事说给用户，成了就什么都不说。只在事件里叫。
func Tell(title string, err error) {
	if err != nil {
		ui.Current().AddToast(ui.Toast{Title: title, Description: err.Error(), Type: "error"})
	}
}

// Toggle 是开关，跟着旁边的字做得小巧。change 在你拨动以后叫。
func Toggle(on *ui.Signal[bool], label string, change func()) ui.Element {
	at := ui.AnimateTo(func() float32 {
		if on.Get() {
			return 1
		}
		return 0
	}, theme.Quick)
	el := ui.SwitchBase(on).Label(label).Style(s.Width(theme.ToggleWidth), s.Height(theme.ToggleHeight), s.Radius(theme.RadiusRound), s.Shrink(0))
	el.OnChange(change)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		v := min(max(at.Peek(), 0), 1)
		p.Fill(r, theme.Track, r.H/2)
		p.Fill(r, theme.Accent.Alpha(v), r.H/2)
		d := r.H - 2*theme.Hair
		knob := ui.Rect{X: r.X + theme.Hair + at.Peek()*(r.W-r.H), Y: r.Y + theme.Hair, W: d, H: d}
		p.Fill(knob, theme.Knob, d/2)
	})
	ui.Effect(func() { at.Get(); el.Repaint() })
	return el
}

// Field 是一行的输入框。
func Field(value *ui.Signal[string], placeholder string) *ui.TextInputElement {
	f := ui.TextInput(value).Placeholder(placeholder)
	f.Style(s.Height(theme.Pt(theme.LineRow)), s.Radius(theme.RadiusControl), s.Background(theme.Hover), s.BorderWidth(0), s.Padding(0, theme.MD),
		s.FontSize(theme.Pt(theme.SizeBody)), s.PlaceholderColor(theme.Tertiary))
	return f
}

// Blank 是空着的一页：一个图标、一句话，说得出下一步就再加一句。
func Blank(icon, title, detail string) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(theme.SM)).Children(func() {
		Icon(icon, theme.IconHero, theme.Tertiary)
		ui.Text(title).Style(theme.Label, s.TextColor(theme.Secondary))
		if detail != "" {
			ui.Text(detail).Style(theme.Small, s.TextAlign(s.Center))
		}
	})
}

// Section 是右侧栏里的一组：图标、小标题带个数，底下是一行行的东西。空的就整组不出现。
func Section(icon, title string, n func() int, fn func()) {
	ui.Show(func() bool { return n() > 0 }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS)).Role(ui.RoleGroup).Label(title).Children(func() {
			ui.Row().Style(s.Gap(theme.XS+1), s.Align(s.Center), s.Padding(0, theme.RowInset)).Children(func() {
				Icon(icon, theme.IconNote, theme.Tertiary)
				Heading(title)
				ui.Text(func() string { return strconv.Itoa(n()) }).Style(theme.Caption, theme.Figures)
			})
			fn()
		})
	})
}

// Line 是右侧栏里的一行，点得动。
func Line(label string, do func(), fn func()) ui.Element {
	b := ui.ButtonBase().Label(label).OnClick(do).Group().Style(s.Width(s.Fill), s.Gap(theme.RowInset), s.Align(s.Center), s.Padding(theme.XS+2, theme.RowInset), s.Radius(theme.RadiusRow),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed)))
	b.Children(fn)
	return b
}
