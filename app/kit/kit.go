// Package kit 是我们自己的组件。页面只用这里的，不直接用框架的控件，
// 框架的接口变了只改这里。
package kit

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/sfsymbols"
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

// Icon 是一个 SF Symbol，装饰用，读屏跳过。size 是同字号文字旁边的自然大小。
func Icon(name string, size float32, color s.Color) ui.Element {
	return sfsymbols.Symbol(name).Size(size).Natural().Color(color).AccessHidden(true)
}

// IconMedium 同 Icon，线条粗一档，用在小尺寸和要压得住的地方。
func IconMedium(name string, size float32, color s.Color) ui.Element {
	return sfsymbols.Symbol(name).Size(size).Natural().Weight(sfsymbols.Medium).Color(color).AccessHidden(true)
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

// Button 是一个写着具体动作的按钮。hint 是它的快捷键，空着就不显示。
func Button(label, hint string, k Kind, do func()) ui.Element {
	rest, over, ink := buttonLook(k)
	b := ui.ButtonBase().Label(label).OnClick(do).Style(
		s.Height(theme.Control), s.Padding(0, theme.MD+theme.Hair), s.Gap(theme.SM), s.Radius(theme.RadiusRound), s.Shrink(0),
		s.Background(rest), s.Hover(s.Background(over)), Tactile)
	b.Children(func() {
		w := s.Medium
		if k == Quiet {
			w = s.Regular
		}
		ui.Text(label).Style(s.FontSize(theme.SizeLabel), s.FontWeight(w), s.TextColor(ink), theme.OneLine)
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(theme.SizeCaption), s.TextColor(ink), s.Opacity(0.6)).AccessHidden(true)
		}
	})
	return b
}

// IconButton 是只有图标的按钮，label 是它的名字，读屏和悬停提示都用它。
func IconButton(symbol, label string, do func()) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).OnClick(do).Style(
		s.Size(theme.Control), s.Radius(theme.RadiusRound), s.Shrink(0),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed)), Tactile)
	b.Children(func() { Icon(symbol, theme.Glyph, theme.Text) })
	return b
}

// Glass 让一个元素变成浮在内容上的玻璃：工具栏、输入区、浮出来的小按钮。
// 浅色底上玻璃自己几乎看不见，补一条细线和一点影子。
func Glass(el ui.Element, radius float32) ui.Element {
	return el.Style(s.Radius(radius), s.BorderWidth(0.5), s.BorderColor(theme.GlassLine), s.Shadow(theme.Float)).Material(glass.Glass{})
}

// Edge 盖在滚动内容的边上，让内容从控件底下淡出去，不画分割线。
func Edge(height s.Length, bottom bool) ui.Element {
	e := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Height(height))
	if bottom {
		e.Style(s.Bottom(0))
	} else {
		e.Style(s.Top(0))
	}
	return e.Material(glass.ScrollEdge{Bottom: bottom, Background: theme.Canvas})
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
	return ui.Text(n).Style(s.FontSize(theme.SizeCaption), s.FontWeight(s.Semibold), s.TextColor(ink), s.Background(bg),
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
func Winding(size float32) ui.Element {
	return ui.Box().Style(s.Size(size), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		turn := float32(0)
		if !p.ReduceMotion() {
			turn = float32(p.Now().UnixMilli()%900) / 900 * 360
			p.AnimationFrameRate(60)
		}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		ring := (&ui.Path{}).Circle(cx, cy, r.W/2-1).Trim(0, 0.7)
		p.Transform(ui.Rotation(turn).Around(cx, cy), func() { p.StrokePath(ring, 1.8, theme.Secondary) })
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
	return ui.Box().Style(s.Size(theme.GlyphSmall), s.Align(s.Center), s.Justify(s.Center), ui.LivePose(ui.AnimatedPose{Rotate: turn})).
		Children(func() { IconMedium("chevron.right", 9, theme.Tertiary) })
}

// Heading 是一组东西的小标题。
func Heading[V ui.StringValue](text V) ui.Element {
	return ui.Text(text).Style(s.FontSize(theme.SizeCaption), s.FontWeight(s.Semibold), s.TextColor(theme.Tertiary), theme.OneLine).Role(ui.RoleHeading)
}
