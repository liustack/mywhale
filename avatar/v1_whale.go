package avatar

import "math"

// anatomy 是一个造型的骨架尺寸，长度单位都是「身长的百分之一」。
// 粗细按离鼻尖的距离给出：up 是脊柱到背，down 是脊柱到肚皮。
type anatomy struct {
	at, up, down []float64
	lip, corner  float64 // 嘴在鼻尖处和嘴角处的高度，-1 是肚皮，1 是背
	mouth        float64 // 嘴角离鼻尖多远
	sag          float64 // 嘴往下弯多少，负数是往上拱
	waist        float64 // 身子中段肚皮分界线的高度
	eyeAt, eyeUp float64
	dorsalAt     float64 // 背鳍位置和高度，高度 0 表示没有
	dorsal       float64
	flipper      float64 // 胸鳍长
	grooves      int     // 喉褶条数
	tusk         bool
}

var anatomies = map[Species]anatomy{
	Blue: {
		at: []float64{0, .04, .15, .35, .6, .85, 1}, up: []float64{0, 11, 19, 23, 17, 7, 4}, down: []float64{0, 11, 21.5, 27, 18, 6.5, 3.8},
		lip: -.12, corner: -.16, mouth: .18, sag: 3.4, waist: -.4, eyeAt: .255, eyeUp: .25,
		dorsalAt: .7, dorsal: 7, flipper: 24, grooves: 4,
	},
	Humpback: {
		at: []float64{0, .04, .15, .35, .6, .85, 1}, up: []float64{0, 9.5, 16.5, 24, 18, 7, 4}, down: []float64{0, 13, 24, 28, 18, 6.5, 3.8},
		lip: 0, corner: 0, mouth: .2, sag: 3.6, waist: -.34, eyeAt: .28, eyeUp: .38,
		dorsalAt: .6, dorsal: 9, flipper: 42, grooves: 4,
	},
	Sperm: {
		at: []float64{0, .012, .045, .11, .22, .4, .62, .85, 1}, up: []float64{0, 13.5, 21.5, 25.5, 27, 26.5, 18, 7.4, 4.2}, down: []float64{0, 11, 18, 22, 24.5, 25, 17, 6.6, 4},
		lip: -.62, corner: -.5, mouth: .19, sag: 2.2, waist: -.66, eyeAt: .26, eyeUp: .02,
		dorsalAt: .7, dorsal: 5, flipper: 21,
	},
	Beluga: {
		at: []float64{0, .03, .1, .22, .42, .65, .86, 1}, up: []float64{0, 13.5, 21.5, 23, 25.5, 17, 6.8, 4}, down: []float64{0, 9, 17.5, 24, 27, 17, 6.5, 3.8},
		lip: -.3, corner: -.2, mouth: .16, sag: 3.4, waist: -.5, eyeAt: .235, eyeUp: .2,
		flipper: 22,
	},
	Narwhal: {
		at: []float64{0, .04, .12, .35, .62, .86, 1}, up: []float64{0, 14.5, 22.5, 26, 17, 6.8, 4}, down: []float64{0, 10.5, 20, 27, 17, 6.5, 3.8},
		lip: -.25, corner: -.18, mouth: .16, sag: 3, waist: -.46, eyeAt: .235, eyeUp: .2,
		flipper: 22, tusk: true,
	},
	Orca: {
		at: []float64{0, .03, .12, .35, .6, .85, 1}, up: []float64{0, 9, 18, 25, 18.5, 7, 4}, down: []float64{0, 9, 18.5, 25, 17, 6.4, 3.8},
		lip: -.2, corner: -.26, mouth: .165, sag: 2.6, waist: -.52, eyeAt: .235, eyeUp: .24,
		dorsalAt: .5, dorsal: 17, flipper: 27,
	},
	Bowhead: {
		at: []float64{0, .04, .12, .22, .36, .6, .85, 1}, up: []float64{0, 13.5, 21.5, 26, 29, 20, 7.6, 4.2}, down: []float64{0, 14, 23.5, 28.5, 30.5, 19, 7, 4},
		lip: .34, corner: -.02, mouth: .25, sag: 3.2, waist: -.5, eyeAt: .325, eyeUp: .26,
		flipper: 26,
	},
	Calf: {
		at: []float64{0, .04, .15, .36, .62, .86, 1}, up: []float64{0, 18, 29, 34, 23, 8.8, 5}, down: []float64{0, 16, 29, 35, 22, 8.2, 4.8},
		lip: -.18, corner: -.14, mouth: .18, sag: 3.6, waist: -.4, eyeAt: .26, eyeUp: .17,
		dorsalAt: .66, dorsal: 7, flipper: 22, grooves: 3,
	},
}

// posture 是姿态：tilt 是整条身子的俯仰（正数头朝下），bend 是尾巴往上弯多少。
type posture struct{ tilt, bend float64 }

var postures = map[Pose]posture{
	Cruise: {2, 26},
	Curl:   {-4, 88},
	Leap:   {-20, -34},
	Dive:   {30, 30},
	Rise:   {-26, 62},
}

const spineSteps = 48

// rig 把「离鼻尖多远、离脊柱多高」换算成画布坐标。
type rig struct {
	pts      [spineSteps + 1]Point
	angle    [spineSteps + 1]float64
	up, down knots
	k        float64
}

func newRig(an anatomy, p posture, girth float64) rig {
	var r rig
	r.k = 1
	step := 100.0 / spineSteps
	pos := Point{}
	for i := range r.pts {
		s := float64(i) / spineSteps
		r.angle[i] = p.tilt + p.bend*math.Pow(s, 1.7)
		if i > 0 {
			mid := (r.angle[i] + r.angle[i-1]) / 2
			pos = pos.add(polar(180+mid, step))
		}
		r.pts[i] = pos
	}
	u := make([]float64, len(an.at))
	up, down := make([]float64, len(an.at)), make([]float64, len(an.at))
	for i, s := range an.at {
		u[i] = math.Sqrt(s) // 鼻尖附近粗细按根号长，头才是圆的
		up[i], down[i] = an.up[i]*girth, an.down[i]*girth
	}
	r.up, r.down = newKnots(u, up), newKnots(u, down)
	return r
}

// spine 返回脊柱上的点和朝尾巴方向的角度。
func (r *rig) spine(s float64) (Point, float64) {
	f := math.Min(math.Max(s, 0), 1) * spineSteps
	i := min(int(f), spineSteps-1)
	t := f - float64(i)
	return mix(r.pts[i], r.pts[i+1], t), lerp(r.angle[i], r.angle[i+1], t)
}

// off 是从脊柱上 s 处垂直往背的方向走 h（身长的百分之一）。
func (r *rig) off(s, h float64) Point {
	p, a := r.spine(s)
	return p.add(polar(a-90, h*r.k))
}

// at 的 t 从 -1（肚皮）到 1（背）。
func (r *rig) at(s, t float64) Point {
	u := math.Sqrt(math.Max(s, 0))
	if t >= 0 {
		return r.off(s, t*r.up.at(u))
	}
	return r.off(s, t*r.down.at(u))
}

func (r *rig) outline() Path {
	const n = 15
	var pts []Point
	for i := n; i >= 0; i-- {
		pts = append(pts, r.at(sq(float64(i)/n), 1))
	}
	for i := 1; i <= n; i++ {
		pts = append(pts, r.at(sq(float64(i)/n), -1))
	}
	return curve(pts, true)
}

// local 把「朝尾巴走 x，朝背走 y」的小图形摆到脊柱上 s、高度 h 的地方，再转 deg。
// deg 是正数时朝背的方向转。
func (r *rig) local(p Path, s, h, deg float64) Path {
	_, a := r.spine(s)
	o := r.off(s, h)
	return p.mapped(func(q Point) Point { return q.mul(r.k).rotate(180 + a + deg).add(o) })
}

type painter struct {
	Traits
	Colors
	state  State
	detail detail
	round  bool
	an     anatomy
	rig    rig
	body   Path
	shade  *Paint
}

func (p *painter) fit() {
	p.an = anatomies[p.Species]
	pose := postures[p.Pose]
	pose.tilt += p.jitter.tilt * 6
	pose.bend += p.jitter.bend * 9
	if p.state != Idle { // 头别抬太高，给状态标记让出右上角
		pose.tilt = math.Max(pose.tilt, -4+p.jitter.tilt*4)
	}
	p.rig = newRig(p.an, pose, 1+p.jitter.girth*0.07)

	outline := p.rig.outline()
	lo, hi := outline.Bounds()
	for _, path := range []Path{p.tail(), p.dorsal(), p.flipper()} {
		a, b := path.Bounds()
		lo = Point{math.Min(lo.X, a.X), math.Min(lo.Y, a.Y)}
		hi = Point{math.Max(hi.X, b.X), math.Max(hi.Y, b.Y)}
	}
	if p.an.tusk {
		hi.X += 17
	}
	w, h, c := 108.0, 90.0, Point{64, 65}
	if p.state != Idle {
		w, h, c = 100, 80, Point{62, 76}
	}
	if p.detail == small {
		w, h = w+8, h+8
	}
	if p.round {
		f := 0.88
		if p.state != Idle {
			f = 0.93
		}
		w, h = w*f, h*f
	}
	k := math.Min(w/(hi.X-lo.X), h/(hi.Y-lo.Y))
	mid := mix(lo, hi, 0.5)
	for i, q := range p.rig.pts {
		p.rig.pts[i] = q.sub(mid).mul(k).add(c)
	}
	p.rig.k = k
	if p.state != Idle { // 头顶要低于状态标记，尾巴翘在左边不碍事
		if top := p.rig.at(.15, 1).Y; top < 50 {
			for i := range p.rig.pts {
				p.rig.pts[i].Y += math.Min(50-top, 9)
			}
		}
	}
	p.body = p.rig.outline()

	top, bottom := p.body.Bounds()
	p.shade = p.vertical(top.Y, bottom.Y, p.Body.shift(0.035, 1, 0), p.Body.shadow(0.055))
}

func (p *painter) vertical(y0, y1 float64, a, b Color) *Paint {
	return &Paint{Gradient: &Gradient{From: Point{64, y0}, To: Point{64, y1}, Stops: []Stop{{0, a}, {1, b}}}}
}

func solid(c Color) *Paint { return &Paint{Color: c} }

func radial(c Point, r float64, col Color, a float64) *Paint {
	return &Paint{Gradient: &Gradient{From: c, Radius: r, Stops: []Stop{{0, col.Alpha(a)}, {1, col.Alpha(0)}}}}
}

// tail 是整片尾鳍，两瓣中间有个缺口。
func (p *painter) tail() Path {
	near, far := p.lobe(1), p.lobe(-1)
	q := Path{}
	q.move(near(-9, 4.2))
	q.cubic(near(-3, 4), near(0, 8), near(3, 13.5))
	q.cubic(near(5, 17.5), near(8.5, 20.6), near(12.5, 21.6))
	q.cubic(near(15.2, 22.2), near(16.6, 20.2), near(16, 17.8))
	q.cubic(near(14.6, 12), near(16, 4.5), near(9, 0))
	q.cubic(far(16, 4.5), far(14.6, 12), far(16, 17.8))
	q.cubic(far(16.6, 20.2), far(15.2, 22.2), far(12.5, 21.6))
	q.cubic(far(8.5, 20.6), far(5, 17.5), far(3, 13.5))
	q.cubic(far(0, 8), far(-3, 4), far(-9, 4.2))
	q.close()
	return p.rig.local(q, .97, 0, 0)
}

// farLobe 是尾鳍离我们远的那一瓣，颜色深一点。
func (p *painter) farLobe() Path {
	f := p.lobe(-1)
	q := Path{}
	q.move(f(9, 0))
	q.cubic(f(16, 4.5), f(14.6, 12), f(16, 17.8))
	q.cubic(f(16.6, 20.2), f(15.2, 22.2), f(12.5, 21.6))
	q.cubic(f(8.5, 20.6), f(5, 17.5), f(3, 13.5))
	q.cubic(f(1.3, 10), f(.2, 7.4), f(-1.6, 5.9))
	q.cubic(f(2, 5.2), f(6, 3.4), f(9, 0))
	q.close()
	return p.rig.local(q, .97, 0, 0)
}

func (p *painter) lobe(side float64) func(x, y float64) Point {
	w := 1.08 + p.jitter.fluke*0.1
	size := 1.1
	if side < 0 {
		size = 1
	}
	return func(x, y float64) Point {
		if x == 9 { // 缺口是两瓣共用的一个点
			return Point{9, 0}
		}
		return Point{x * size, y * side * size * w}
	}
}

func (p *painter) dorsal() Path {
	h := p.an.dorsal
	if h == 0 {
		return nil
	}
	w := 9 + h*0.5
	q := Path{}
	q.move(Point{-w * .7, -5})
	q.cubic(Point{-w * .35, h * .2}, Point{-w * .05, h * .8}, Point{w * .5, h})
	q.cubic(Point{w * .72, h * 1.06}, Point{w * .78, h * .92}, Point{w * .68, h * .76})
	q.cubic(Point{w * .48, h * .42}, Point{w * .5, h * .15}, Point{w * .85, -5})
	q.close()
	return p.rig.local(q, p.an.dorsalAt, p.rig.up.at(math.Sqrt(p.an.dorsalAt)), 0)
}

func (p *painter) flipper() Path {
	l := p.an.flipper
	w := 7.4 + l*0.07
	q := Path{}
	q.move(Point{-2, -w * .6})
	q.cubic(Point{l * .3, -w * 1.15}, Point{l * .72, -w * 1}, Point{l * .97, -w * .2})
	q.cubic(Point{l * 1.06, w * .15}, Point{l, w * .48}, Point{l * .87, w * .42})
	q.cubic(Point{l * .55, w * .28}, Point{l * .3, w * .85}, Point{-2, w * .7})
	q.cubic(Point{-7.5, w * .5}, Point{-7.5, -w * .4}, Point{-2, -w * .6})
	q.close()
	return p.rig.local(q, .4, -.42*p.rig.down.at(math.Sqrt(.4)), -44+p.jitter.flipper*9)
}

func (p *painter) tusk() Path {
	if !p.an.tusk {
		return nil
	}
	a, b, c := p.rig.off(.05, 11), p.rig.off(.05, 5.5), p.rig.off(.03, 6)
	_, ang := p.rig.spine(0)
	tip := c.add(polar(ang-22, 25*p.rig.k))
	q := Path{}
	q.move(a)
	q.line(tip)
	q.line(b)
	q.close()
	return q
}

func (p *painter) whale() Part {
	r := &p.rig
	k := r.k
	fin := p.shade
	if p.Pattern == Dipped {
		fin = solid(p.Accent)
	}

	joint, _ := r.spine(.93)
	tail := Part{ID: PartTail, Pivot: joint, Shapes: []Shape{{Path: p.tail(), Fill: fin}}}
	if p.detail > small {
		tail.Shapes = append(tail.Shapes, Shape{Path: p.farLobe(), Fill: solid(p.Ink.Alpha(.16))})
	}

	body := Part{ID: PartBody, Pivot: r.at(.4, 0)}
	add := func(s ...Shape) { body.Shapes = append(body.Shapes, s...) }
	if t := p.tusk(); t != nil {
		ivory := lch{0.95, 0.035, 85}.color()
		add(Shape{Path: t, Fill: solid(ivory), Stroke: &Stroke{ivory, 1.6 * k}})
		if p.detail == full {
			for _, f := range []float64{.28, .46, .64, .8} {
				q := Path{}
				q.move(mix(t[0].P[0], t[1].P[0], f+.05))
				q.line(mix(t[2].P[0], t[1].P[0], f-.05))
				add(Shape{Path: q, Stroke: &Stroke{ivory.shift(-.16, 1.4, 0), 0.9 * k}})
			}
		}
	}
	if q := p.dorsal(); q != nil {
		add(Shape{Path: q, Fill: fin})
	}
	if p.detail == full {
		// 先铺一层亮的，再把身体往下错一点盖上去，背上就留出一道受光的边。
		add(Shape{Path: p.body, Fill: solid(p.Body.shift(.105, .9, 0))})
		low := p.body.mapped(func(q Point) Point { return q.add(Point{0, 2.3 * k}) })
		add(Shape{Path: low, Fill: p.shade, Clip: p.body})
	} else {
		add(Shape{Path: p.body, Fill: p.shade})
	}
	if p.Pattern == Dipped {
		add(Shape{Path: p.dip(), Fill: solid(p.Accent), Clip: p.body})
	}
	if p.detail > small {
		add(p.pattern()...)
	}
	add(Shape{Path: p.belly(), Fill: p.bellyPaint(), Clip: p.body})
	if p.Species == Orca {
		add(Shape{Path: ellipse(r.at(p.an.eyeAt+.12, p.an.eyeUp+.26), 7*k, 4*k, p.angleAt(.3)-14), Fill: solid(p.Belly), Clip: p.body})
	}
	if p.detail == full {
		add(p.grooves()...)
	}

	fl := Part{ID: PartFlipper, Pivot: r.at(.4, -.42)}
	if p.detail == full {
		shadow := p.flipper().mapped(func(q Point) Point { return q.add(Point{0.8, 2}) })
		fl.Shapes = append(fl.Shapes, Shape{Path: shadow, Fill: solid(p.Ink.Alpha(.14)), Clip: p.body})
	}
	finFill := solid(p.Body.shadow(.05))
	if p.Body.lch().L > .88 {
		finFill = solid(p.Body.shadow(.065))
	}
	if p.Pattern == Dipped {
		finFill = fin
	}
	fl.Shapes = append(fl.Shapes, Shape{Path: p.flipper(), Fill: finFill})

	return Part{ID: PartWhale, Pivot: r.at(.4, 0), Children: []Part{body, tail, fl, p.face()}}
}

func (p *painter) angleAt(s float64) float64 { _, a := p.rig.spine(s); return a }

// bellyLine 是嘴角往后，肚皮和背的分界线。
func (p *painter) bellyLine() knots {
	an := p.an
	return newKnots([]float64{0, an.mouth, .5, .72, .9, 1}, []float64{an.lip, an.corner, an.waist, lerp(an.waist, -1, .45), -1.1, -1.2})
}

// mouthLine 从鼻尖弯到嘴角。它也是下巴的上沿，所以嘴和肚皮永远对得上。
func (p *painter) mouthLine() Path {
	an, r := p.an, &p.rig
	a, b := r.at(.012, an.lip), r.at(an.mouth, an.corner)
	down := polar(p.angleAt(.1)+90, an.sag*r.k)
	q := Path{}
	q.move(a)
	q.cubic(mix(a, b, .3).add(down.mul(1.2)), mix(a, b, .72).add(down.mul(1.25)), b)
	return q
}

func (p *painter) belly() Path {
	r := &p.rig
	line := p.bellyLine()
	q := p.mouthLine()
	var pts []Point
	for i := range 10 {
		s := lerp(p.an.mouth, 1, float64(i)/9)
		pts = append(pts, r.at(s, line.at(s)))
	}
	q = append(q, curve(pts, false)[1:]...)
	for i := 7; i >= 1; i-- {
		q.line(r.at(float64(i)/7, -1.35))
	}
	nose, a := r.spine(0)
	q.line(nose.add(Point{6, 34}.mul(r.k).rotate(a)))
	q.line(nose.add(Point{10, 0}.mul(r.k).rotate(a)))
	q.line(q[0].P[0].add(Point{5, 0}.mul(r.k).rotate(a)))
	q.close()
	return q
}

func (p *painter) bellyPaint() *Paint {
	_, hi := p.body.Bounds()
	y := p.rig.at(.3, -.2).Y
	return p.vertical(y, hi.Y, p.Belly, mixColor(p.Belly, p.Body, .22))
}

func mixColor(a, b Color, t float64) Color {
	x, y := a.lch(), b.lch()
	sx, cx := math.Sincos(x.H * math.Pi / 180)
	sy, cy := math.Sincos(y.H * math.Pi / 180)
	u, v := lerp(x.C*cx, y.C*cy, t), lerp(x.C*sx, y.C*sy, t)
	return lch{lerp(x.L, y.L, t), math.Hypot(u, v), math.Atan2(v, u) * 180 / math.Pi}.color()
}

func (p *painter) dip() Path {
	var pts []Point
	for _, t := range []float64{1.4, .5, -.5, -1.4} {
		pts = append(pts, p.rig.at(.8-.03*(1-sq(t)), t))
	}
	q := curve(pts, false)
	q.line(p.rig.at(1, -2.5))
	q.line(p.rig.at(1, 2.5))
	q.close()
	return q
}

func (p *painter) pattern() []Shape {
	r, k := &p.rig, p.rig.k
	fill := solid(p.Accent)
	var out []Shape
	add := func(q Path) { out = append(out, Shape{Path: q, Fill: fill, Clip: p.body}) }
	j := func(i int, spread float64) float64 {
		return (math.Mod(p.jitter.seed*97+float64(i)*0.618, 1) - .5) * spread
	}
	switch p.Pattern {
	case Spots:
		for i, s := range []float64{.36, .5, .63, .75} {
			rad := []float64{4.6, 5.6, 4.2, 3}[i]
			add(ellipse(r.at(s+j(i, .03), []float64{.72, .42, .7, .35}[i]+j(i+4, .16)), rad*1.15*k, rad*k, p.angleAt(s)))
		}
	case Freckles:
		n := 16
		if p.detail == medium {
			n = 9
		}
		for i := range n {
			s := .3 + .5*float64(i)/float64(n)
			t := []float64{.78, .3, .58, .05}[i%4]
			rad := 1.35 + .55*float64(i*7%3)/2
			if p.detail == medium {
				rad *= 1.5
			}
			add(circle(r.at(s+j(i, .025), t+j(i+5, .14)), rad*k))
		}
	case Stripes:
		for i, s := range []float64{.38, .5, .615, .72} {
			w := []float64{.03, .032, .028, .024}[i]
			var pts []Point
			for _, t := range []float64{1.3, .8, .4} {
				pts = append(pts, r.at(s-w+(1-t)*.05, t))
			}
			pts = append(pts, r.at(s+.05, .06+j(i, .1)))
			for _, t := range []float64{.4, .8, 1.3} {
				pts = append(pts, r.at(s+w+(1-t)*.05, t))
			}
			add(curve(pts, true))
		}
	case Saddle:
		add(curve([]Point{r.at(.34, 1.3), r.at(.4, .55), r.at(.52, .22), r.at(.68, .3), r.at(.77, .7), r.at(.8, 1.4), r.at(.55, 1.9)}, true))
	}
	return out
}

func (p *painter) grooves() []Shape {
	var out []Shape
	line := p.bellyLine()
	col := mixColor(p.Belly, p.Body, .42).Alpha(.75)
	for i := range p.an.grooves {
		f := float64(i+1) / float64(p.an.grooves+1)
		var pts []Point
		end := .56 - .06*float64(i)
		for j := range 7 {
			s := lerp(.07+.02*float64(i), end, float64(j)/6)
			pts = append(pts, p.rig.at(s, lerp(line.at(s)-.1, -1, f)))
		}
		out = append(out, Shape{Path: curve(pts, false), Stroke: &Stroke{col, 0.9 * p.rig.k}, Clip: p.body})
	}
	return out
}
