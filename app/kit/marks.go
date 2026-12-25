package kit

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// 状态标记，全应用只有这几种，规矩在 docs/design.md 的「状态标记和图标」：
//
//	橙点、橙徽标       在等你
//	蓝点               有新的，你还没看
//	红底白叹号 Fault   出了错，要你处理
//	绿底白勾 Proved    核对过了
//	转圈 Busy          正在忙
const (
	Fault  = "exclamationmark.circle.fill"
	Proved = "checkmark.seal.fill"
)

// solid 是在等你的卡片上，线条图标换成的实心样子：橙底，里面的记号是白的。
// 亮橙的细线在浅底上看不清，系统在小尺寸上也用带底的那种。
var solid = map[string]string{
	"questionmark.bubble": "questionmark.bubble.fill",
	"pencil.line":         "pencil.circle.fill",
	"terminal":            "apple.terminal.circle.fill",
	"eye.slash":           "eye.slash.circle.fill",
	Skill:                 "book.closed.circle.fill",
	Task:                  "list.bullet.circle.fill",
	Thread:                "bubble.left.and.bubble.right.fill",
}

// inlaid 是带底的符号：里面的记号单独一层，涂成白的。别的实心符号整个就是一层，不能这么涂。
var inlaid = func() map[string]bool {
	out := map[string]bool{Fault: true, Proved: true}
	for _, name := range solid {
		out[name] = true
	}
	delete(out, solid[Thread]) // 两个气泡，里面没有记号
	return out
}()

// carved 报告这个图标里的记号是不是涂白：带底，而且颜色带着含义。
func carved(name string, c s.Color) bool {
	return inlaid[name] && (c == theme.Waiting || c == theme.Good || c == theme.Bad)
}

// Lead 是卡片标题前面的图标，和标题一样粗。
func Lead(icon string, ink s.Color) ui.Element {
	if fill, ok := solid[icon]; ok && ink == theme.Waiting {
		icon = fill
	}
	return Icon(icon, theme.IconHead, ink)
}

// SideIcon 是左栏行首的图标，照系统的：强调色，选中了是白的，窗口退到后面变灰。
func SideIcon(name string, chosen func() bool) {
	active := ui.Current().WindowActive()
	ui.Dynamic(func() {
		ink := theme.Accent
		switch {
		case !active.Get():
			ink = theme.SideRest
		case chosen():
			ink = theme.OnAccent
		}
		Icon(name, theme.IconSide, ink)
	})
}

// Badge 是带数字的徽标，全应用只有「等你处理」的总数用它。on 报告它在不在选中的一行上，
// 在就只剩白的数，没有底，和系统的左栏一样。
func Badge[V ui.StringValue](n V, on func() bool) ui.Element {
	return ui.Text(n).Style(theme.Note, s.FontSize(theme.Pt(theme.BadgeText)), s.FontWeight(s.Semibold),
		s.Height(theme.Pt(theme.BadgeTall)), s.MinWidth(theme.Pt(theme.Badge)), s.LineHeight(theme.BadgeLine), s.Padding(0, theme.BadgeInset),
		s.Radius(theme.RadiusRound), s.TextAlign(s.Center), s.Shrink(0), s.TextColor(func() s.Color {
			if on() {
				return theme.OnAccent // 窗口退到后面，那一行变灰，数也跟着变深
			}
			return theme.OnMark
		}), s.Background(func() s.Color {
			if on() {
				return s.Transparent
			}
			return theme.Waiting
		}))
}

// Dot 是一行右端的圆点。
func Dot(ink func() s.Color) ui.Element {
	return ui.Box().Style(s.Size(theme.Dot), s.Radius(theme.RadiusRound), s.Background(ink), s.Shrink(0)).AccessHidden(true)
}

// Busy 是「正在忙」：系统的转圈，八根，0.8 秒一圈。它说明事情还在动，所以减弱动态效果时也转，停下来会像是卡住了。
// size 是 theme.Spinner 或 theme.SpinSmall。
func Busy(size float32) ui.Element { return BusyIn(size, theme.SpinInk) }

// BusyIn 同 Busy，ink 是最深那根的颜色。
func BusyIn(size float32, ink s.Color) ui.Element {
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
				p.Fill(ui.Rect{X: cx - thick/2, Y: r.Y, W: thick, H: long}, ink.Alpha(dim*(theme.SpinFaint+(theme.SpinDeep-theme.SpinFaint)*float32(share))), thick/2)
			})
		}
	})
}

const spokes = 8

// Tile 是设置左栏的方块图标，照「系统设置」的：带颜色的圆角方块，里面一个白的实心符号。
func Tile(symbol string, ground s.Color) ui.Element {
	return ui.Box().Style(s.Size(theme.Pt(theme.Tile)), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true).
		Draw(func(p *ui.Painter, r ui.Rect) {
			corner := r.W * theme.TileCorner
			shade, rim := theme.TileShade, theme.TileRim
			p.Shadow(r, corner, shade.X, shade.Y, shade.Blur, shade.Spread, shade.Color)
			p.FillGradient(r, ui.LinearGradient{From: ground.Mix(theme.OnMark, 0.08), To: ground.Mix(s.RGB(0, 0, 0), 0.02), Angle: 180}, corner)
			p.InsetShadow(r, corner, rim.X, rim.Y, rim.Blur, rim.Spread, rim.Color)
		}).
		Children(func() {
			sign, ok := theme.TileSigns[symbol]
			if !ok {
				sign = theme.TileSign
			}
			Icon(symbol, theme.Icon{Size: theme.Tile * sign, Weight: theme.TileWeight}, theme.OnMark)
		})
}

// Pulse 和 Winding 是旧叫法，视图改完就删。
func Pulse(size float32, _ s.Color) ui.Element   { return Busy(theme.SpinSmall) }
func Winding(size float32, _ s.Color) ui.Element { return Busy(theme.Spinner) }
