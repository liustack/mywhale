package avatar

import "math"

// 家规。头像是图标，不是插画：一块干净的底色，上面一个近白色的大形状，扫一眼就认得。
//
//   - 只有一头鲸鱼、一只眼、一道肚皮、一点喷水。没有场景，没有花纹。
//   - 身体和尾巴是一条连续的曲线，处处曲率连续，没有拼接，姿势怎么转都没有缝。
//   - 每种身形都一样敦实，差别在比例和重心，没有细长的。全身只有两个叶尖是尖的。
//   - 鲸鱼是白的，不染底色。底色只出现在眼睛和肚皮那一点阴影里。
//   - 朝右，朝着名字，和别家朝左的鲸鱼标志分开。
//
// 尾巴照真鲸的尾叶来，全家共用一套比例，变的只是张开多少、往后仰多少。数字由测试量着：
//
//   - 尾柄从身体一路收细，再猛地张开：叶展是尾柄最细处的 5 到 8 倍。
//   - 叶尖收成一个点，60 度上下，只留极小的圆角。
//   - 前缘鼓出去，后缘凹进来，像刀锋。整条尾巴是一弯月牙，不是两个圆球。
//   - 中间有缺口，比两个叶尖的连线低叶展的三到四成半。
//   - 叶展占身长三到四成半。再小就读不出是鲸鱼。
//   - 往后仰 3 到 30 度，不正正地立着。

// form 是一种身形。body 从尾柄右边的鞍部接着后背，顺时针回到尾柄左边。
type form struct {
	body      []Point
	tail      tail
	eye, blow Point
	mouth     float64 // 肚皮那道弧的前端有多高
}

// tail 是尾巴长在哪、多大、往哪边歪。
type tail struct {
	neck Point   // 尾柄最细的地方
	size float64 // 尾叶放大多少
	lean float64 // 往后仰多少度，负的是往后
}

var formsV2 = map[Form]form{
	Loaf:  {points(`33.5,63.5 43.2,59 53,48 66,41 84,39 103,45 117,59 120,77 110,93 90,102 66,103 44,99.5 29.5,89 21.3,75`), tail{Point{18.5, 50}, 0.9, -17}, Point{97, 67}, Point{80, 40}, 80},
	Ball:  {points(`33,62.5 41.2,55.5 50,42 64,32 84,30 103,38 115,54 117,76 107,95 88,105 65,106 43,101 28.5,89 20.8,75`), tail{Point{18.5, 48}, 0.88, -20}, Point{95, 63}, Point{76, 31}, 78},
	Block: {points(`33.5,63.5 43.2,59.5 53,49 66,42 86,36 106,36 118,45 121,62 119,82 109,97 89,104 65,104 43,99.5 29,89 21.3,75`), tail{Point{18.5, 50}, 0.93, -15}, Point{100, 65}, Point{88, 36}, 81},
	Drop:  {points(`33.5,64.5 44.2,60.5 54,51.5 68,42 86,35 105,37 118,50 121,72 112,91 93,102 70,104 47,99.5 30,89 21.3,76`), tail{Point{18.5, 51}, 0.9, -18}, Point{100, 65}, Point{85, 35}, 80},
	Arch:  {points(`32.5,61.5 40.2,54.5 49,41 62,32 80,34 97,44 112,58 119,76 110,93 90,103 66,105 43,100.5 28.5,88.5 20.8,74.5`), tail{Point{18.5, 47}, 0.9, -20}, Point{97, 70}, Point{66, 32}, 83},
}

// fluke 是尾叶的模板，原点在尾柄最细处的正中，朝上长。只写右半边：
// 从尾柄沿前缘鼓出去到叶尖，再沿后缘凹回来到缺口边上，左半边是镜像。
// 叶尖上两个点几乎重合，收成一个很小的圆角。
var fluke = points(`3.8,8 3.4,2.5 5,-2.8 12,-6.2 20.6,-11 25.8,-20.5 25.8,-31.4 24.8,-32.2 19.6,-27 13,-23.8 6.6,-22.8 2.4,-17.8`)

const (
	notch  = -11.5 // 缺口
	margin = 9.0   // 鲸鱼离画框左右多远
	middle = 72.0  // 身体的上下中线
)

type brush struct {
	Traits
	sea         lch
	state       State
	tiny, small bool // 二倍屏上 20 点、40 点左右
	layers      []Layer
}

func (b *brush) add(id LayerID, p Path, top, bottom Color) {
	b.layers = append(b.layers, Layer{ID: id, Path: p, Top: top, Bottom: bottom, Swims: true})
}

func (b *brush) paint() []Layer {
	f := formsV2[b.Form]
	outline := append(b.tail(f.tail), f.body...)
	place := b.placer(outline)
	for i, p := range outline {
		outline[i] = place(p)
	}
	cs := round(outline)
	body := closed(cs)
	if !b.tiny { // 一点落影，让白形状立在底上
		dark := lch{b.sea.L * .45, b.sea.C * .7, b.sea.H}.color()
		for _, y := range []float64{4.6, 2.2} {
			b.add(LayerShadow, body.mapped(func(p Point) Point { return p.add(Point{0, y}) }), dark.Alpha(.07), dark.Alpha(.13))
		}
		b.spout(place(f.blow))
	}
	b.add(LayerBody, body, Color{255, 255, 255, 1}, lch{.965, .008, b.sea.H}.color())
	b.belly(cs, place(Point{0, f.mouth}).Y, place(Point{40, 0}).X)
	b.eye(place(f.eye))
	return b.layers
}

// tail 从尾柄左边绕过两片尾叶到尾柄右边。
func (b *brush) tail(t tail) []Point {
	open, size, dip := 1.0, t.size, notch
	lean := t.lean + b.swing*5
	switch b.Tail {
	case 1: // 张得开一点
		open = 1.12
	case 2: // 收拢，更直
		open, lean = .9, lean+4
	}
	if b.tiny {
		size *= 1.12
		dip += 2   // 缺口挖深，下面再撑宽。整头按 Fit 缩进圆框以后缺口跟着变小，挖得比方框时深
		lean *= .7 // 歪着的缺口落在像素格子上容易糊
	}
	at := func(p Point) Point { return p.mul(size).rotate(lean).add(t.neck) }
	n := len(fluke)
	out := make([]Point, 2*n+1)
	for i, p := range fluke {
		if b.tiny && i >= n-2 {
			p.X += 2.4 // 缺口两边撑宽，和上面挖深一起，缩进圆框以后 20 像素还看得出两片叶
		}
		if p.Y < 0 {
			p.X = lerp(p.X, p.X*open, math.Min(-p.Y/12, 1))
		}
		out[2*n-i] = at(p)
		out[i] = at(Point{-p.X, p.Y})
	}
	out[n] = at(Point{0, dip})
	return out
}

// placer 按名字拉长压扁一点，歪一点点，再放到画框正中。
func (b *brush) placer(outline []Point) func(Point) Point {
	pose := func(p Point) Point {
		p = Point{p.X * (1 + b.length*.03), p.Y * (1 + b.girth*.05)}
		return p.rotate(b.lean * 4)
	}
	turned := make([]Point, len(outline))
	for i, p := range outline {
		turned[i] = pose(p)
	}
	lo, hi := soft(turned).Bounds()
	k := (Canvas - 2*margin) / (hi.X - lo.X)
	mid := Point{(lo.X + hi.X) / 2, pose(Point{75, 72}).Y}
	return func(p Point) Point { return pose(p).sub(mid).mul(k).add(Point{Canvas / 2, middle}) }
}

// belly 画肚皮：身体下沿从嘴到后面的一段，加一道弧。
func (b *brush) belly(outer []curve, mouth, rear float64) {
	const steps = 12
	type spot struct {
		seg int
		t   float64
	}
	var front spot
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
				edge := []curve{outer[front.seg].from(front.t)}
				edge = append(edge, outer[front.seg+1:i]...)
				edge = append(edge, s.to(t))
				a := edge[0][0]
				edge = append(edge, curve{p, p.add(Point{18.5, 0}), Point{a.X - 34, a.Y + 10}, a})
				top := lch{.87, math.Min(b.sea.C*.36, .05), b.sea.H}
				b.add(LayerBelly, closed(edge), top.color(), lch{top.L - .05, top.C * 1.2, top.H}.color())
				return
			}
			prev = p
		}
	}
	panic("avatar: the lower edge of the form " + string(b.Form) + " does not meet the belly")
}

func (b *brush) spout(o Point) {
	top, bottom := Color{255, 255, 255, .92}, Color{255, 255, 255, .72}
	o.Y -= 4
	var p Path
	switch b.Spout {
	case SpoutNone:
		return
	case SpoutFan: // 中间一股往上，两边各一股弯出去再落下
		p = append(p, soft(scaled(points(`-1.6,1 -2.4,-6 -5.4,-13 -2.8,-16.8 0,-13.6 2.8,-16.8 5.4,-13 2.4,-6 1.6,1`), .9, o))...)
		arm := points(`7.6,-14 10,-18.8 16,-19.6 21,-15 22,-8 18.8,-6.4 16.8,-11 13,-13.6`)
		p = append(p, soft(scaled(arm, .9, o))...)
		for i := range arm {
			arm[i].X = -arm[i].X
		}
		p = append(p, soft(scaled(arm, .9, o))...)
	case SpoutDrops: // 三颗水珠
		p = append(p, circle(o.add(Point{0, -3}), 3.2)...)
		p = append(p, circle(o.add(Point{-7.5, -11}), 3.8)...)
		p = append(p, circle(o.add(Point{6.5, -13}), 4.6)...)
	}
	b.add(LayerSpout, p, top, bottom)
}

func (b *brush) eye(o Point) {
	ink, k := lch{math.Min(b.sea.L*.62, .36), b.sea.C * .8, b.sea.H}.color(), 1.0
	switch {
	case b.tiny:
		k = 1.55
	case b.small:
		k = 1.2
	}
	kind := b.Eye
	if b.state == Done {
		kind = EyeSmile
	}
	var p Path
	switch kind {
	case EyeOpen:
		p = circle(o, 4.7*k)
	case EyeSquint: // 往下弯，闭着养神
		p = soft(scaled(points(`-7.4,-2.2 -5.8,3 0,5.8 5.8,3 7.4,-2.2 4.4,-2.6 0,1.2 -4.4,-2.6`), k, o))
	case EyeSmile: // 往上拱的弧
		p = soft(scaled(points(`-7.4,3.4 -5.8,-2.4 0,-5.6 5.8,-2.4 7.4,3.4 4.4,3.8 0,-.8 -4.4,3.8`), k, o))
	}
	b.add(LayerEye, p, ink, ink)
}

func scaled(ps []Point, k float64, o Point) []Point {
	out := make([]Point, len(ps))
	for i, p := range ps {
		out[i] = p.mul(k).add(o)
	}
	return out
}
