package app

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// panel 是一边的栏，贴着窗口的边，从顶到底。开合是一根弹簧，中途反悔就从当下的位置折回去。
type panel struct {
	open  *ui.Memo[bool]
	fits  func() bool // 够宽就把对话挤开，不够就盖在对话上
	at    *ui.Animated
	width func() float32
	// base 是平常多宽。右栏推进来一页的时候，width 会比它宽。
	base func() float32
	drag *ui.Signal[float32] // 你拖出来的宽，0 是没拖过
	size span
	most func() float32   // 这会儿最多能拖到多宽
	step func() float32   // 滑动时一步是多少
	dry  *ui.Signal[bool] // 收着的时候正在暗处先画一遍
	left bool
}

// span 是一栏平常多宽，最窄最宽到哪。
type span struct{ usual, least, most float32 }

// width 是一栏该有多宽：拖过就听你的，没拖过就跟着字号走，字大了栏也宽一点。
func (w *Window) width(drag *ui.Signal[float32], z span) func() float32 {
	return ui.NewMemo(func() float32 {
		v := drag.Get()
		if v == 0 {
			v = z.usual * w.Text.Get() / theme.SizeBody
		}
		return float32(math.Round(float64(min(max(v, z.least), z.most))))
	}).Get
}

// shift 是栏滑出去多远，room 是对话给它让出多少。都落在整像素上：停在半个像素上，
// 整屏的字要按新的位置重画一遍字形，第一次滑动就会掉帧。
func (p *panel) shift() float32 {
	if p.rehearsing() {
		return 0
	}
	return -p.whole((1 - p.at.Get()) * p.width())
}

func (p *panel) room() float32 { return p.roomAt(p.at.Get()) }

// roomAt 是栏开到 at 那么多时的 room。
func (p *panel) roomAt(at float32) float32 {
	if !p.fits() {
		return 0
	}
	return p.whole(max(at, 0) * p.width())
}

func (p *panel) whole(v float32) float32 {
	step := p.step()
	return float32(math.Round(float64(v/step))) * step
}

// top 是栏从哪开始。右栏盖在对话上时从工具栏底下起，胶囊露在外面，还点得着。
func (p *panel) top() float32 {
	if p.left || p.fits() {
		return 0
	}
	return theme.BarHeight
}

// away 报告栏是不是整个收着。
func (p *panel) away() bool { return !p.open.Get() && p.at.Get() < 0.002 }

func (p *panel) rehearsing() bool { return p.dry.Get() && p.away() }

// rehearse 趁闲着把收着的栏在暗处画一帧，看不见，但字形和图标都备好了，
// 第一次拉出来就不卡。of 变了，栏里的东西就换了，再备一次。
func (p *panel) rehearse(of func() int64) {
	c := ui.Current()
	ui.Effect(func() {
		of()
		ui.OnCleanup(c.After(theme.Idle, func() {
			if !ui.Untrack(p.away) {
				return
			}
			p.dry.Set(true)
			c.After(theme.Beat, func() { p.dry.Set(false) })
		}))
	})
}

// draw 画这一栏。左栏有自己的底，窗口退到后面时跟系统一样换一档。右栏和对话同一张纸。
// 盖在对话上的时候换成浮层的底，不透明，带影子，点别处就 dismiss。
func (p *panel) draw(dismiss, fn func()) {
	active := ui.Current().WindowActive()
	el := ui.Column().Style(s.Position(s.Absolute), s.ZIndex(3), s.Top(p.top), s.Bottom(0), s.Width(p.width))
	at := func() s.Length { return s.Offset(p.shift()) }
	if p.left {
		el.Style(s.Left(at))
	} else {
		el.Style(s.Right(at))
	}
	el.Hidden(func() bool { return p.away() && !p.dry.Get() })
	el.Style(ui.LiveOpacity(func() float32 {
		if p.rehearsing() {
			return theme.Faint
		}
		return 1
	}), s.Dynamic(func() s.Attr {
		paper := theme.Canvas
		if p.left {
			paper = theme.Sidebar
			if !active.Get() {
				paper = theme.SidebarBehind
			}
		}
		switch {
		case !p.fits() && p.left:
			return s.Of(s.Background(paper), s.Shadow(theme.Lift))
		case !p.fits():
			return s.Of(s.Background(theme.Raised), s.Shadow(theme.Lift))
		}
		return s.Background(paper)
	}))
	el.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), s.Position(s.Relative)).Children(fn)
		p.divider()
	})
	el.OnPressOutside(func() {
		if !ui.Untrack(p.fits) && p.open.Peek() {
			dismiss()
		}
	})
}

// divider 是栏边上那根线，拖它改宽，双击回到原来的宽，左右箭头也能挪。
func (p *panel) divider() {
	name, way := locales.InspectorWidth(), float32(-1)
	if p.left {
		name, way = locales.SidebarWidth(), 1
	}
	set := func(v float32) {
		p.drag.Set(max(min(v, p.size.most, ui.Untrack(p.most)), p.size.least))
	}
	var from, grabbed float32
	held := false
	line := ui.Box().Focusable().KeepFocus().FocusRing(false).Role(ui.RoleSplitter).Label(name).
		Range(float64(p.size.least), float64(p.size.most), func() float64 { return float64(p.width()) }).Step(float64(theme.Nudge))
	line.Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(theme.Grip), s.Cursor(s.CursorResizeEW))
	if p.left {
		line.Style(s.Right(0), s.X(theme.Grip/2))
	} else {
		line.Style(s.Left(0), s.X(-theme.Grip/2))
	}
	line.Draw(func(g *ui.Painter, r ui.Rect) {
		ink := theme.Separator
		if line.Focused() {
			ink = theme.Accent
		}
		x := r.X + r.W/2
		if p.left {
			x -= theme.Line
		}
		g.Fill(ui.Rect{X: x, Y: r.Y, W: theme.Line, H: r.H}, ink, 0)
	})
	line.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				p.drag.Set(0)
				return
			}
			from, grabbed, held = ui.Untrack(p.width), ev.Window.X, true
		case ui.PointerMove:
			if held {
				set(from + (ev.Window.X-grabbed)*way)
			}
		case ui.PointerRelease, ui.PointerCancel:
			held = false
		}
	})
	line.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 || k.Key != ui.KeyLeft && k.Key != ui.KeyRight {
			return false
		}
		by := theme.Nudge * way
		if k.Key == ui.KeyLeft {
			by = -by
		}
		set(ui.Untrack(p.width) + by)
		return true
	})
}
