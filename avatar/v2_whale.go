package avatar

import "math"

// 家规。头像是图标，不是插画：一块干净的底色，上面一个近白色的大形状，扫一眼就认得。
//
//   - 只有一头鲸鱼、一只眼、一道肚皮、一点喷水。没有场景，没有花纹。
//   - 身体和尾巴是一条连续的曲线，处处曲率连续，没有拼接，姿势怎么转都没有缝。
//   - 每种身形都一样敦实，差别在头，没有细长的。全身只有两个叶尖是尖的。
//   - 鲸鱼是白的，不染底色。底色只出现在眼睛和肚皮那一点阴影里。
//   - 朝右，朝着名字，和别家朝左的鲸鱼标志分开。
//
// 鲸鱼是一颗往后收细再翘起来的水滴，尾巴是这条线的终点，不是插在身上的零件。
// 改尾巴先看整条鱼的背线和肚子那条线，再看尾叶。数字由测试量着：
//
//   - 后背从头顶一笔扫到尾柄，只凹一次，凹得宽，没有夹出来的脖子。
//   - 肚子那条线一路兜上去变成尾柄的外侧，几乎不往里凹。
//   - 尾柄根部有身高的两成半到四成粗，到尾叶前才收到最细，一成半到两成半。
//   - 尾叶宽占身长四成上下，是尾柄最细处的 3.5 到 4 倍。再大像插了把扇子，尾柄再细像根杆。
//   - 两片尾叶对称，前缘鼓，后缘先凸后凹，中间一个缺口，整个朝头那边微微倾。

// form 是一种身形。body 从尾柄右边接着后背，顺时针绕过头和肚子，回到尾柄左边。
type form struct {
	body      []Point
	eye, blow Point
	mouth     float64 // 肚皮那道弧的前端有多高
}

// 五种身形的后半段是同一条收法，接同一条尾巴，差别在头：多高、多方、最高处靠前还是靠后。
var formsV2 = map[Form]form{
	Loaf:  {points(`43.5,65 51,69 61,67.5 73,59 87,49.5 101,47 114,52.5 122,64 122,80 113,93.5 96,101.5 75,103 54,99 36,88 25,71`), Point{98, 73}, Point{94, 45}, 82},
	Ball:  {points(`43,64 49.5,67 58,64 69,51 82,37.5 97,34 111,40 121,55 123,75 115,94 97,105.5 75,107.5 54,103 36,90 24.5,71`), Point{97, 66}, Point{94, 32}, 80},
	Block: {points(`43.5,65 51,69 61,66.5 74,54 90,41.5 108,38 120,44 123,59 123,81 116,98 97,105 75,105.5 54,101 36,88.5 25,71`), Point{102, 65}, Point{99, 36}, 81},
	Drop:  {points(`43.5,65 51,69.5 61.5,68.5 75,58 88,43 102,35 116,41 123,57 120,77 109,93 92,101.5 72,102 53,97 36,87 25,71`), Point{101, 63}, Point{99, 34}, 77},
	Arch:  {points(`43,63.5 49,66 56,62.5 65,50 77,40 91,41 105,50 118,64 124,80 115,95 97,103 75,105 54,100.5 36,88.5 25,71`), Point{99, 75}, Point{88, 38}, 86},
}

// fluke 是尾叶的模板，原点在尾柄最细处的正中，朝上长。只写右半边：
// 从尾柄沿前缘鼓出去到叶尖，再沿后缘凹回来到缺口边上，左半边是镜像。
// 叶尖上两个点几乎重合，收成一个很小的圆角。
var fluke = points(`7.4,12 5.9,5 5.9,-.5 9.2,-4.6 16,-8.8 21.6,-16.6 23.4,-27.6 22,-29.6 17,-24.4 11.8,-22.6 7,-22.6 2.2,-17`)

var neck = Point{35, 47} // 尾柄最细的地方

const (
	spread = .95   // 尾叶放大多少
	tilt   = 7.0   // 尾叶朝头那边倾多少度
	notch  = -11.5 // 缺口
	margin = 12.0  // 鲸鱼离画框左右多远
	middle = 63.5  // 整头鲸鱼上下的正中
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
	outline := append(b.tail(), f.body...)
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
	b.belly(cs, place(Point{0, f.mouth}).Y, place(Point{54, 0}).X)
	b.eye(place(f.eye))
	return b.layers
}

// tail 从尾柄左边绕过两片尾叶到尾柄右边。
func (b *brush) tail() []Point {
	open, size, dip := 1.0, spread, notch
	lean := tilt + b.swing*3
	switch b.Tail {
	case 1: // 张得开一点
		open = 1.08
	case 2: // 收拢，更直
		open, lean = .92, lean-2
	}
	if b.tiny {
		size *= 1.08
		dip += 1.5 // 缺口挖深，下面再撑宽
		lean *= .7 // 歪着的缺口落在像素格子上容易糊
	}
	at := func(p Point) Point { return p.mul(size).rotate(lean).add(neck) }
	n := len(fluke)
	out := make([]Point, 2*n+1)
	for i, p := range fluke {
		if b.tiny && i >= n-2 {
			p.X += 1.6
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
		return p.rotate(b.lean * 3)
	}
	turned := make([]Point, len(outline))
	for i, p := range outline {
		turned[i] = pose(p)
	}
	lo, hi := soft(turned).Bounds()
	k := (Canvas - 2*margin) / (hi.X - lo.X)
	mid := lo.add(hi).mul(.5)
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
	panic("avatar: 身形 " + string(b.Form) + " 的下沿接不上肚皮")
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
