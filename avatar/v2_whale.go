package avatar

import "math"

// 家规。每头鲸鱼都守，放在一列里才是一家人：
//
//   - 朝右，平平地浮在水面上，肚皮底都在同一条线上，左右留一样的边。
//   - 身体和尾巴是一条闭合的圆润曲线，没有折角。尾巴从左后方翘起来，两瓣，中间一个缺口。
//   - 肚皮是身体下沿加一道弧，弧的前端就是嘴。
//   - 眼睛是一颗深色圆点，带一点高光，落在头部靠前、嘴的上方。
//   - 白鲸鱼配水色肚皮，或者反过来。颜色全部从底色算出来，只有角是米色。
const (
	keel   = 104.0 // 肚皮底的高度
	margin = 10.0  // 鲸鱼离画框左右至少多远
)

// form 是一种体型。body 从背上接着尾巴，顺时针一路回到肚子后面。
type form struct {
	body           []Point
	eye, blow, fin Point
	mouth          float64
}

var formsV2 = map[Form]form{
	Round: {points(`42,64 52,49 68,39 86,38 103,46 114,61 115,79 105,94 85,103 60,103 42,98 29,91`),
		Point{97, 68}, Point{80, 38}, Point{74, 90}, 80},
	Long: {points(`43,71 58,64 78,57 98,56 114,63 122,76 118,89 101,98 76,102 52,100 36,95 27,89`),
		Point{101, 73}, Point{86, 56}, Point{78, 91}, 83},
	Square: {points(`42,67 53,58 67,48 86,42 107,40 117,45 119,58 118,74 113,86 101,92 91,99 74,103 54,102 39,97 28,90`),
		Point{94, 74}, Point{100, 41}, Point{72, 91}, 85},
	Horned: {points(`42,64 51,50 66,41 83,40 99,48 109,62 110,79 101,94 82,103 59,103 42,98 29,91`),
		Point{92, 69}, Point{68, 41}, Point{70, 90}, 80},
	Finned: {points(`43,70 53,66 61,58 62,46 63,35 70,30 78,38 85,50 97,54 111,61 121,74 118,88 101,97 76,102 52,100 36,95 27,89`),
		Point{101, 72}, Point{96, 54}, Point{79, 91}, 82},
	Winged: {points(`42,67 54,57 71,48 90,47 107,54 118,67 118,82 106,94 86,102 60,103 42,98 29,91`),
		Point{99, 71}, Point{84, 47}, Point{80, 86}, 81},
}

var tailsV2 = [3][]Point{
	points(`20,81 15,69 13,60 3,57 -4,46 -1,37 8,38 16,46 21,37 31,30 39,34 36,46 28,55 31,64`),
	points(`20,81 15,69 14,60 2,59 -7,51 -6,42 5,41 17,48 24,38 37,33 45,37 40,48 29,56 31,64`),
	points(`20,81 15,69 13,59 5,53 1,41 5,31 12,35 17,46 24,36 34,31 40,38 36,49 28,56 31,64`),
}

var hornV2 = points(`100,57 106,44 116,32 123,26 127,28 125,34 117,45 108,57`)

type brush struct {
	Traits
	sea         lch
	state       State
	tiny, small bool // 二倍屏上 20 点、40 点左右
	layers      []Layer
}

func (b *brush) add(id LayerID, p Path, top, bottom Color) {
	b.layers = append(b.layers, Layer{ID: id, Path: p, Top: top, Bottom: bottom, Swims: id != LayerWater})
}

// tint 是和底色同一个色相的颜色。c 是相对饱和度，1 就是很明显的水色。
func (b *brush) tint(l, c float64) Color { return lch{l, c * b.sea.C, b.sea.H}.color() }

func (b *brush) paint() []Layer {
	f := formsV2[b.Form]
	outline := append(b.tail(), f.body...)
	place := b.placer(outline)
	each := func(ps []Point) []Point {
		out := make([]Point, len(ps))
		for i, p := range ps {
			out[i] = place(p)
		}
		return out
	}
	outer := round(each(outline))

	white := [2]Color{b.tint(.985, .08), b.tint(.93, .24)} // 上到下
	back, belly := white, [2]Color{b.tint(.86, .52), b.tint(.785, .66)}
	mark := b.tint(.86, .46)
	if b.Dusky {
		back, belly = [2]Color{b.tint(.905, .42), b.tint(.845, .56)}, white
		mark = b.tint(.76, .75)
	}

	if !b.tiny {
		b.spout(place(f.blow))
	}
	if b.Form == Horned {
		b.horn(each)
	}
	b.add(LayerBody, closed(outer), back[0], back[1])
	line := b.belly(outer, place(Point{0, f.mouth + b.mouth*2.5}).Y, place(Point{36, 0}).X, belly)
	if !b.small {
		b.pattern(line, place(f.eye), mark)
	}
	if !b.tiny {
		b.fin(place(f.fin), back)
	}
	b.eye(place(f.eye.add(Point{b.gaze * 2, b.gaze})))
	b.water()
	return b.layers
}

func (b *brush) tail() []Point {
	grow, root := 1+b.fluke*.08, Point{24, 70}
	if b.tiny {
		grow += .14
	}
	out := make([]Point, len(tailsV2[b.Tail]))
	for i, p := range tailsV2[b.Tail] {
		// 越靠近根部动得越少，接到身上才平滑
		k := math.Min(math.Max((66-p.Y)/18, 0), 1)
		out[i] = p.sub(root).mul(1 + (grow-1)*k).rotate(b.swing * 7 * k).add(root)
	}
	return out
}

// placer 按名字拉长压扁一点，再缩放到左右留边一样、肚皮底落在同一条线上。
func (b *brush) placer(outline []Point) func(Point) Point {
	wide, tall := 1+b.length*.035, 1+b.girth*.06
	lo, hi := soft(outline).Bounds()
	if b.Form == Horned {
		_, tip := soft(hornV2).Bounds()
		hi.X = math.Max(hi.X, tip.X)
	}
	edge := margin
	if b.tiny { // 小尺寸占满一点
		edge -= 3
	}
	k := (Canvas - 2*edge) / ((hi.X - lo.X) * wide)
	k = math.Min(k, 1)
	mid := (lo.X + hi.X) / 2
	return func(p Point) Point {
		return Point{Canvas/2 + (p.X-mid)*wide*k, keel + (p.Y-hi.Y)*tall*k}
	}
}

// belly 画肚皮：身体下沿从嘴到后面的一段，加一道弧。返回那道弧，从后往前。
func (b *brush) belly(outer []curve, mouth, rear float64, c [2]Color) curve {
	const steps = 12
	type spot struct {
		seg int
		t   float64
	}
	var front, end spot
	found := false
	prev := outer[0].at(0)
	for i, s := range outer {
		for j := 1; j <= steps; j++ {
			t := float64(j) / steps
			p := s.at(t)
			if !found && p.X > Canvas/2 && prev.Y < mouth && p.Y >= mouth {
				front, found = spot{i, t}, true
			}
			if found && p.X < rear && p.Y > Canvas/2 {
				end = spot{i, t}
				edge := []curve{outer[front.seg].from(front.t)}
				edge = append(edge, outer[front.seg+1:end.seg]...)
				edge = append(edge, outer[end.seg].to(end.t))
				a, z := edge[0][0], p
				line := curve{z, z.add(Point{18, -2}), Point{a.X - 34, a.Y + 11 + b.mouth*2}, a}
				b.add(LayerBelly, closed(append(edge, line)), c[0], c[1])
				return line
			}
			prev = p
		}
	}
	panic("avatar: 体型 " + string(b.Form) + " 的下沿接不上肚皮")
}

func (b *brush) spout(o Point) {
	top, bottom := Color{255, 255, 255, .85}, Color{255, 255, 255, .6}
	o.Y = math.Max(o.Y-3, 32) // 别顶到画框
	switch b.Spout {
	case SpoutFountain:
		half := points(`2.6,0 3.4,-7 8,-14 15,-15 19,-10 22,-11 20,-19 11,-22 3,-18`)
		pts := make([]Point, 0, 2*len(half)+1)
		for _, p := range half {
			pts = append(pts, o.add(p))
		}
		pts = append(pts, o.add(Point{0, -13}))
		for i := len(half) - 1; i >= 0; i-- {
			pts = append(pts, o.add(Point{-half[i].X, half[i].Y}))
		}
		b.add(LayerSpout, soft(pts), top, bottom)
	case SpoutDrops:
		p := circle(o.add(Point{0, -5}), 3)
		p = append(p, circle(o.add(Point{-8, -13}), 3.6)...)
		p = append(p, circle(o.add(Point{7, -15}), 4.2)...)
		b.add(LayerSpout, p, top, bottom)
	}
}

func (b *brush) horn(each func([]Point) []Point) {
	b.add(LayerHorn, soft(each(hornV2)), lch{.97, .03, 85}.color(), lch{.86, .06, 80}.color())
	if b.small {
		return
	}
	// 三道斜纹，越往尖上越短
	ring := lch{.74, .07, 75}.color().Alpha(.6)
	for _, t := range []float64{.36, .54, .71} {
		m, r := mix(Point{104, 55}, Point{125.5, 28.5}, t), 4.3*(1-t*.62)
		q := each([]Point{m.add(Point{-r, -r * .5}), m.add(Point{r, r * .75}), m.add(Point{r * .85, r*.75 + 1.4}), m.add(Point{-r, 1.4 - r*.5})})
		p := Path{}
		p.move(q[0])
		p.line(q[1])
		p.line(q[2])
		p.line(q[3])
		p.close()
		b.add(LayerHorn, p, ring, ring)
	}
}

func (b *brush) pattern(line curve, eye Point, mark Color) {
	kind := b.Pattern
	if b.Form == Winged { // 座头鲸总有喉褶
		kind = PatternGroove
	}
	switch kind {
	case PatternGroove:
		c := b.tint(.62, .75).Alpha(.42)
		for i := range 3 {
			y := float64(i+1) * 4.2
			a, z := line.at(.92-float64(i)*.05), line.at(.45+float64(i)*.04)
			a, z = a.add(Point{0, y}), z.add(Point{0, y})
			m := Point{(a.X + z.X) / 2, math.Max(a.Y, z.Y) + 1.5}
			p := Path{}
			p.move(a)
			p.cubic(mix(a, m, 2.0/3), mix(z, m, 2.0/3), z)
			m.Y += 1.8
			p.cubic(mix(z, m, 2.0/3), mix(a, m, 2.0/3), a)
			p.close()
			b.add(LayerMark, p, c, c)
		}
	case PatternSpot:
		o := eye.add(Point{-34, -5})
		p := ellipse(o, 4.2, 3.6, 0)
		p = append(p, ellipse(o.add(Point{-10, 6}), 3, 2.6, 0)...)
		p = append(p, ellipse(o.add(Point{9, -7}), 2.6, 2.3, 0)...)
		b.add(LayerMark, p, mark, mark)
	case PatternFreckle:
		o := eye.add(Point{-13, 3})
		p := circle(o, 1.5)
		p = append(p, circle(o.add(Point{-5, -2.6}), 1.5)...)
		p = append(p, circle(o.add(Point{-5.4, 3}), 1.5)...)
		b.add(LayerMark, p, mark, mark)
	}
}

func (b *brush) fin(o Point, skin [2]Color) {
	size, turn := .9, b.swing*8
	if b.Form == Winged {
		size, turn = 1.35, turn+14
	}
	pts := points(`-7,-5 4,-6 8,1 4,10 -4,18 -13,22 -16,18 -13,8`)
	under := make([]Point, len(pts))
	for i, p := range pts {
		pts[i] = p.mul(size).rotate(turn).add(o)
		under[i] = pts[i].add(Point{.6, 2.2})
	}
	shade := b.tint(.45, .9).Alpha(.28)
	b.add(LayerFin, soft(under), shade, shade)
	b.add(LayerFin, soft(pts), skin[0], skin[1])
}

func (b *brush) eye(o Point) {
	ink, k := lch{.29, .07, b.sea.H}.color(), 1.0
	switch {
	case b.tiny:
		k = 1.7
	case b.small:
		k = 1.25
	}
	if b.state == Done { // 一道往上拱的弧，闭着
		arc := points(`-7,3 -5.4,-2.4 0,-5.4 5.4,-2.4 7,3 4.2,3.6 0,-1 -4.2,3.6`)
		for i, p := range arc {
			arc[i] = p.mul(k).add(o)
		}
		b.add(LayerEye, soft(arc), ink, ink)
		return
	}
	rx, ry := 4.3*k, 4.3*k
	switch b.Eye {
	case EyeTall:
		ry *= 1.26
	case EyeSmall:
		rx, ry = rx*.84, ry*.84
	}
	b.add(LayerEye, ellipse(o, rx, ry, 0), ink, ink)
	if !b.tiny {
		white := Color{255, 255, 255, 1}
		b.add(LayerEye, circle(o.add(Point{rx * .34, -ry * .36}), rx*.3), white, white)
	}
}

// water 是前面的水：一道浅色的水线，下面半透明。鲸鱼沉下去时还隐约看得见。
func (b *brush) water() {
	wave := func(y float64) Path {
		a := 2.4
		if b.wave < 0 {
			a = -a
		}
		p := Path{}
		p.move(Point{-4, y})
		p.cubic(Point{18, y - a}, Point{42, y - a}, Point{64, y})
		p.cubic(Point{86, y + a}, Point{110, y + a}, Point{Canvas + 4, y})
		p.line(Point{Canvas + 4, Canvas + 4})
		p.line(Point{-4, Canvas + 4})
		p.close()
		return p
	}
	y := 101 + math.Abs(b.wave)*2
	if !b.tiny {
		b.add(LayerWater, wave(y-2.2), b.tint(b.sea.L+.16, 1).Alpha(.55), b.tint(b.sea.L, 1).Alpha(0))
	}
	b.add(LayerWater, wave(y), b.tint(b.sea.L-.055, 1).Alpha(.8), b.tint(b.sea.L-.16, 1).Alpha(.96))
}
