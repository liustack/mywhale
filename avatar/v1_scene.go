package avatar

import (
	"math"
	"time"
)

func (p *painter) background() Part {
	bg := p.Background
	top, bottom := bg.lch(), bg.lch()
	top.L += .045
	top.H += p.jitter.dusk
	bottom.L -= .045
	bottom.C *= 1.08
	switch l := bg.lch().L; {
	case l < .5:
		top.H = nightHue(top.H)
	case l < .8:
		top.H = deepHue(top.H)
	}
	out := Part{ID: PartBackground, Pivot: Point{64, 64}, Shapes: []Shape{
		{Path: rect(0, 0, Canvas, Canvas), Fill: p.vertical(0, Canvas, top.color(), bottom.color())},
	}}
	if p.detail == small {
		return out
	}
	add := func(q Path, f *Paint) { out.Shapes = append(out.Shapes, Shape{Path: q, Fill: f}) }
	pale := bg.shift(.2, .7, 0)
	if bg.lch().L < .5 { // 深底上用灰一点的亮色会发浊
		pale = bg.shift(.22, 1.25, 0)
	}
	s := p.jitter.seed
	switch p.Scenery {
	case Glow:
		c := Point{lerp(34, 94, s), 34}
		add(circle(c, 70), radial(c, 70, pale, .85))
	case Disc:
		c := Point{lerp(40, 88, s), 50}
		add(circle(c, 52), solid(pale.Alpha(.28)))
		add(circle(c, 38), solid(pale.Alpha(.5)))
	case Bubbles:
		for i, b := range [][3]float64{{20, 26, 9}, {108, 40, 6}, {110, 110, 8}, {17, 108, 5}, {42, 14, 4}} {
			dx := (math.Mod(s*31+float64(i)*.618, 1) - .5) * 14
			add(circle(Point{b[0] + dx, b[1]}, b[2]), solid(pale.Alpha(.6)))
		}
	case Rays:
		for i, x := range []float64{lerp(6, 24, s), lerp(44, 62, s), lerp(84, 100, s)} {
			w := []float64{13, 19, 11}[i]
			q := Path{}
			q.move(Point{x, -4})
			q.line(Point{x + w, -4})
			q.line(Point{x + w*1.5 - 34, 132})
			q.line(Point{x - w*.5 - 34, 132})
			q.close()
			add(q, p.vertical(0, 118, pale.Alpha(.75), pale.Alpha(0)))
		}
	case Ripples:
		c := Point{lerp(20, 108, s), 128}
		for _, rad := range []float64{112, 84, 56} {
			add(circle(c, rad), solid(pale.Alpha(.26)))
		}
	case Waves:
		add(wave(74, 5, 74, s*60), solid(bg.shift(.07, 1, 0)))
	}
	return out
}

func wave(y, amp, length, phase float64) Path {
	q := Path{}
	x := -phase - length
	q.move(Point{x, y})
	for ; x < Canvas+length; x += length {
		q.cubic(Point{x + length*.18, y + amp}, Point{x + length*.32, y + amp}, Point{x + length*.5, y})
		q.cubic(Point{x + length*.68, y - amp}, Point{x + length*.82, y - amp}, Point{x + length, y})
	}
	q.line(Point{x, Canvas + 20})
	q.line(Point{-phase - length, Canvas + 20})
	q.close()
	return q
}

// water 是盖在鲸鱼前面的浪。
func (p *painter) water() (Part, bool) {
	if p.Scenery != Waves || p.detail == small {
		return Part{}, false
	}
	bg := p.Background
	_, hi := p.body.Bounds()
	_, lip := p.mouthLine().Bounds()
	y := math.Max(math.Min(hi.Y-7, 104), lip.Y+6) // 不能淹到嘴
	return Part{ID: PartWater, Pivot: Point{64, y}, Shapes: []Shape{
		{Path: wave(y, 3.6, 58, p.jitter.seed*50), Fill: solid(bg.shift(.1, .95, 0).Alpha(.72))},
		{Path: wave(y+11, 3.2, 66, p.jitter.seed*90), Fill: solid(bg.shift(-.05, 1.1, 0).Alpha(.9))},
	}}, true
}

func (p *painter) status() (Part, bool) {
	if p.state == Idle {
		return Part{}, false
	}
	k := 1.0
	switch p.detail {
	case medium:
		k = 1.12
	case small:
		k = 1.4
	}
	white := Color{255, 255, 255, 1}
	blow := p.rig.at(.17, 1)
	out := Part{ID: PartStatus, Pivot: blow}
	mark := Part{ID: PartMark}
	add := func(s Shape) { mark.Shapes = append(mark.Shapes, s) }
	c := Point{98, 27}
	if p.round {
		c = Point{88, 28}
	}
	if p.detail == small {
		c = Point{94, 32}
	}
	light := p.Background.lch().L > .7

	switch p.state {
	case Working:
		water := white
		if light {
			water = lch{0.6, 0.14, 245}.color()
		}
		h := math.Min(math.Max(blow.Y-9, 24), 36)
		f := func(x, y float64) Point { return blow.add(Point{x * k, 1 - y*h}) }
		q := Path{}
		q.move(f(-1.6, 0))
		q.cubic(f(-1.4, .4), f(-3, .66), f(-7.5, .62))
		q.cubic(f(-10.5, .59), f(-10, .4), f(-13, .38))
		q.cubic(f(-17, .36), f(-17.5, .62), f(-14.5, .76))
		q.cubic(f(-10.5, .94), f(-3, .96), f(0, .78))
		q.cubic(f(3, .96), f(10.5, .94), f(14.5, .76))
		q.cubic(f(17.5, .62), f(17, .36), f(13, .38))
		q.cubic(f(10, .4), f(10.5, .59), f(7.5, .62))
		q.cubic(f(3, .66), f(1.4, .4), f(1.6, 0))
		q.close()
		add(Shape{Path: q, Fill: solid(water)})
		if p.detail > small {
			add(Shape{Path: circle(f(0, 1.04), 2.3*k), Fill: solid(water)})
			add(Shape{Path: circle(f(-8.5, 1.05), 1.5*k), Fill: solid(water)})
			add(Shape{Path: circle(f(8.5, 1.05), 1.5*k), Fill: solid(water)})
		}
		mark.Pivot = blow
	case Thinking:
		tint := lch{0.45, 0.06, deepHue(p.Background.lch().H)}.color()
		add(Shape{Path: ellipse(c, 19*k, 13*k, 0), Fill: solid(white)})
		out.Shapes = append(out.Shapes, Shape{Path: circle(c.add(Point{-15 * k, 15 * k}), 4*k), Fill: solid(white)})
		if p.detail > small {
			out.Shapes = append(out.Shapes, Shape{Path: circle(c.add(Point{-21 * k, 22 * k}), 2.2*k), Fill: solid(white)})
		}
		for _, x := range []float64{-8.5, 0, 8.5} {
			add(Shape{Path: circle(c.add(Point{x * k, 0}), 2.5*k), Fill: solid(tint)})
		}
		mark.Pivot = c
	case Waiting:
		amber := lch{0.76, 0.165, 65}.color()
		add(Shape{Path: balloon(c, 14.5*k), Fill: solid(amber), Stroke: &Stroke{white, 3 * k}})
		add(Shape{Path: balloon(c, 14.5*k), Fill: solid(amber)})
		q := Path{}
		at := func(x, y float64) Point { return c.add(Point{x * k, y * k}) }
		q.move(at(-4.6, -3.4))
		q.cubic(at(-4.6, -10), at(5, -10), at(5, -3.6))
		q.cubic(at(5, .4), at(0, .2), at(0, 3.6))
		add(Shape{Path: q, Stroke: &Stroke{white, 3.4 * k}})
		add(Shape{Path: circle(at(0, 8.6), 2.1*k), Fill: solid(white)})
		mark.Pivot = c.add(Point{-10 * k, 14 * k})
	case Blocked:
		cloud := lch{0.62, 0.025, 260}.color()
		if !light {
			cloud = lch{0.86, 0.015, 260}.color()
		}
		rain := lch{0.68, 0.13, 235}.color()
		add(Shape{Path: cloudPath(c, k), Fill: solid(cloud)})
		for _, x := range []float64{-8, 0, 8} {
			q := Path{}
			q.move(c.add(Point{x * k, 14 * k}))
			q.line(c.add(Point{(x - 2) * k, 20 * k}))
			out.Shapes = append(out.Shapes, Shape{Path: q, Stroke: &Stroke{rain, 2.6 * k}})
		}
		mark.Pivot = c
	case Done:
		green := lch{0.68, 0.17, 150}.color()
		add(Shape{Path: circle(c, 14.5*k), Fill: solid(green), Stroke: &Stroke{white, 3 * k}})
		q := Path{}
		q.move(c.add(Point{-6 * k, .5 * k}))
		q.line(c.add(Point{-1.6 * k, 5 * k}))
		q.line(c.add(Point{6.4 * k, -4.6 * k}))
		add(Shape{Path: q, Stroke: &Stroke{white, 3.6 * k}})
		mark.Pivot = c
	}
	out.Children = []Part{mark}
	return out, true
}

// balloon 是对话气泡：一个圆，左下角收成朝着鲸鱼的尖。
func balloon(c Point, r float64) Path {
	const k = 0.5522847498
	at := func(x, y float64) Point { return c.add(Point{x * r, y * r}) }
	q := Path{}
	q.move(at(-1, 0))
	q.cubic(at(-1, -k), at(-k, -1), at(0, -1))
	q.cubic(at(k, -1), at(1, -k), at(1, 0))
	q.cubic(at(1, k), at(k, 1), at(0, 1))
	q.line(at(-.78, 1))
	q.cubic(at(-.93, 1), at(-1, .93), at(-1, .78))
	q.close()
	return q
}

func cloudPath(c Point, k float64) Path {
	q := Path{}
	at := func(x, y float64) Point { return c.add(Point{x * k, y * k}) }
	q.move(at(-11, 9))
	q.cubic(at(-20, 9), at(-21, -3), at(-12.5, -4))
	q.cubic(at(-11, -14), at(3, -16), at(6.5, -7))
	q.cubic(at(15, -10), at(21, -2), at(16.5, 4))
	q.cubic(at(15.5, 8), at(13, 9), at(10, 9))
	q.close()
	return q
}

func (p *painter) motions() []Motion {
	phase := func(period time.Duration) time.Duration {
		return time.Duration(p.jitter.phase * float64(period)).Round(10 * time.Millisecond)
	}
	blink := Motion{Part: PartEye, Property: ScaleY, Period: 7 * time.Second, Delay: phase(7 * time.Second),
		Keyframes: []Keyframe{{0, 1}, {.95, 1}, {.97, .08}, {.99, 1}, {1, 1}}}
	loop := func(part PartID, prop Property, period time.Duration, k ...Keyframe) Motion {
		return Motion{Part: part, Property: prop, Period: period, Delay: phase(period), Keyframes: k}
	}
	switch p.state {
	case Working:
		return []Motion{blink,
			loop(PartTail, Rotate, 2400*time.Millisecond, Keyframe{0, 0}, Keyframe{.25, 7}, Keyframe{.75, -7}, Keyframe{1, 0}),
			loop(PartMark, ScaleY, 2400*time.Millisecond, Keyframe{0, 1}, Keyframe{.5, .82}, Keyframe{1, 1}),
		}
	case Thinking:
		return []Motion{blink,
			loop(PartMark, MoveY, 4*time.Second, Keyframe{0, 0}, Keyframe{.5, -2}, Keyframe{1, 0}),
		}
	case Waiting:
		return []Motion{blink,
			loop(PartMark, Rotate, 5*time.Second, Keyframe{0, 0}, Keyframe{.8, 0}, Keyframe{.85, -9}, Keyframe{.9, 7}, Keyframe{.95, -4}, Keyframe{1, 0}),
			loop(PartFlipper, Rotate, 5*time.Second, Keyframe{0, 0}, Keyframe{.8, 0}, Keyframe{.9, -14}, Keyframe{1, 0}),
		}
	case Blocked:
		return []Motion{blink,
			loop(PartMark, MoveX, 6*time.Second, Keyframe{0, 0}, Keyframe{.25, 1.5}, Keyframe{.75, -1.5}, Keyframe{1, 0}),
		}
	case Done: // 只庆祝一次，然后安静
		return []Motion{
			{Part: PartWhale, Property: MoveY, Period: 1100 * time.Millisecond, Once: true,
				Keyframes: []Keyframe{{0, 0}, {.35, -7}, {.7, 1}, {1, 0}}},
			{Part: PartMark, Property: Scale, Period: 1100 * time.Millisecond, Once: true,
				Keyframes: []Keyframe{{0, 1}, {.4, 1.18}, {1, 1}}},
		}
	}
	return []Motion{blink}
}
