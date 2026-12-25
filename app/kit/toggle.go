package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// Toggle 是开关，尺寸照系统分组表单里的那种。change 在你拨动以后叫。
//
// 按住时旋钮像系统的那样鼓起来，变成一片透明的镜片，透出底下缩小了一圈的轨道，松手再落回去。
// 鼓多大、多快是对着 NSSwitch 逐帧量的。
func Toggle(on *ui.Signal[bool], label string, change func()) ui.Element {
	at := ui.AnimateTo(func() float32 {
		if on.Get() {
			return 1
		}
		return 0
	}, theme.Flip)
	held := ui.NewSignal(false)
	lift := ui.AnimateTo(func() float32 {
		if held.Get() {
			return 1
		}
		return 0
	}, theme.Press)
	el := ui.SwitchBase(on).Label(label).Style(s.Width(theme.ToggleWidth), s.Height(theme.ToggleHeight), s.Radius(theme.RadiusRound), s.Shrink(0))
	el.OnChange(change).OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			held.Set(ev.Button == 0)
		case ui.PointerRelease, ui.PointerCancel:
			held.Set(false)
		}
	})
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		v, up := min(max(at.Peek(), 0), 1), min(max(lift.Peek(), 0), 1)
		track := func(r ui.Rect) {
			p.Fill(r, theme.Track, r.H/2)
			p.Fill(r, theme.Accent.Alpha(v), r.H/2)
		}
		const edge = 1.5
		wide, high := theme.ToggleKnob+up*theme.LensWider, r.H-2*edge+up*theme.LensTaller
		middle := r.X + edge + theme.ToggleKnob/2 + at.Peek()*(r.W-theme.ToggleKnob-2*edge)
		knob := ui.Rect{X: middle - wide/2, Y: r.Y + r.H/2 - high/2, W: wide, H: high}

		for _, u := range theme.Under {
			p.Shadow(knob, high/2, u.X, u.Y, u.Blur, u.Spread, u.Color)
		}
		if up == 0 {
			track(r)
			p.Fill(knob, theme.Knob, high/2)
			return
		}
		// 镜片外面是原样的轨道，里面是缩小一圈的。镜片盖着的地方不留原来的轨道，
		// 才像透过它看见的。
		var outside ui.Path
		pill(&outside, r)
		pill(&outside, knob)
		outside.FillRule(ui.EvenOdd)
		p.ClipPath(&outside, func() { p.Clip(r, r.H/2, func() { track(r) }) })
		p.Clip(knob, high/2, func() {
			in := up * theme.LensShrink
			small := ui.Rect{X: r.X + in, Y: r.Y + in, W: r.W - 2*in, H: r.H - 2*in}
			track(small)
			p.Fill(small, theme.LensShade.Alpha(up), small.H/2)
			p.Fill(knob, theme.Knob.Alpha(1-up), high/2)
		})
		p.Border(knob, theme.LensRim.Alpha(up), theme.Line, high/2)
	})
	ui.Effect(func() { at.Get(); lift.Get(); el.Repaint() })
	return el
}

// pill 往 path 里加一颗药丸，两头是半圆。
func pill(path *ui.Path, r ui.Rect) {
	const round = 0.5522848 // 四分之一圆的控制点离端点多远，以半径计
	h := r.H / 2
	k := h * round
	l, t, e, b := r.X, r.Y, r.X+r.W, r.Y+r.H
	path.MoveTo(l+h, t).LineTo(e-h, t).
		CubeTo(e-h+k, t, e, t+h-k, e, t+h).CubeTo(e, t+h+k, e-h+k, b, e-h, b).
		LineTo(l+h, b).
		CubeTo(l+h-k, b, l, t+h+k, l, t+h).CubeTo(l, t+h-k, l+h-k, t, l+h, t).Close()
}
