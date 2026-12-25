package avatar_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/liustack/mywhale/avatar"
)

// 后半段的规矩，都从轮廓上量：身体往后收细，顺势翘上去变成尾柄，尾叶是这条线的终点。
// 长度用占多少倍来说，和画多大没关系。
type tailShape struct {
	left, right, notch avatar.Point // 两个叶尖和缺口
	span               float64      // 叶尖到叶尖
	neck               float64      // 尾柄最细处
	root               float64      // 从最细处往身体走六成叶展，尾柄有多粗
	depth              float64      // 缺口比两个叶尖的连线低多少
	mouth              float64      // 缺口张开的角度
	length, height     float64      // 整头鲸鱼多长，身体最厚处多高
	bends              int          // 后背从头顶到尾柄，弯的方向换了几次
	hollow             float64      // 后背凹得最急的地方，半径多大
	pinch              float64      // 肚子到尾柄那条外侧线一共往里凹多少度
}

func gap(a, b avatar.Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// angleAt 是轮廓上第 i 个点往两边各走 reach 之后，两条边夹的角。
func angleAt(ring []avatar.Point, i int, reach float64) float64 {
	n := len(ring)
	walk := func(step int) avatar.Point {
		j := i
		for gap(ring[j], ring[i]) < reach {
			j = (j + step + n) % n
		}
		return ring[j]
	}
	a, b := walk(1), walk(-1)
	turn := math.Atan2(a.Y-ring[i].Y, a.X-ring[i].X) - math.Atan2(b.Y-ring[i].Y, b.X-ring[i].X)
	return math.Abs(math.Remainder(turn, 2*math.Pi)) * 180 / math.Pi
}

// measureTail 沿轮廓量后半段。鲸鱼朝右，所以最左边的点在一个叶尖上。
// 轮廓顺时针走：左叶尖、缺口、右叶尖、后背、头、肚子。
func measureTail(ring []avatar.Point) tailShape {
	n, a := len(ring), 0
	lo, hi := math.Inf(1), math.Inf(-1)
	for i, p := range ring {
		if p.X < ring[a].X {
			a = i
		}
		lo, hi = min(lo, p.X), max(hi, p.X)
	}
	walked := func(i, step int, far float64) int {
		for sum := 0.0; sum < far; {
			next := (i + step + n) % n
			sum += gap(ring[i], ring[next])
			i = next
		}
		return i
	}
	// 叶尖是往外鼓、又弯得最急的那一点。
	reach := (hi - lo) * .045
	sharpest := func(from, to int) int {
		best, least := from, math.Inf(1)
		for i := from; i != to; i = (i + 1) % n {
			p, q, o := ring[walked(i, -1, reach)], ring[walked(i, 1, reach)], ring[i]
			outward := (o.X-p.X)*(q.Y-o.Y)-(o.Y-p.Y)*(q.X-o.X) > 0
			if turn := angleAt(ring, i, reach); outward && turn < least {
				best, least = i, turn
			}
		}
		return best
	}
	a = sharpest(walked(a, -1, reach*3), walked(a, 1, reach*3))
	b := sharpest(walked(a, 1, (hi-lo)*.25), walked(a, 1, (hi-lo)*.75))
	t := tailShape{left: ring[a], right: ring[b], span: gap(ring[a], ring[b]), length: hi - lo}
	at := a
	for i := a; i != b; i = (i + 1) % n {
		p := ring[i]
		d := ((t.right.X-t.left.X)*(p.Y-t.left.Y) - (t.right.Y-t.left.Y)*(p.X-t.left.X)) / t.span
		if d > t.depth {
			t.depth, at = d, i
		}
	}
	t.notch = ring[at]
	t.mouth = angleAt(ring, at, reach)

	// 尾柄两边：从左叶尖倒着走到肚子，从右叶尖顺着走到后背。
	t.neck = math.Inf(1)
	var l, r int
	for i := a; i != walked(a, -1, t.span); i = (i - 1 + n) % n {
		for j := b; j != walked(b, 1, t.span); j = (j + 1) % n {
			if d := gap(ring[i], ring[j]); d < t.neck {
				t.neck, l, r = d, i, j
			}
		}
	}
	down := walked(l, -1, t.span*.6)
	t.root = math.Inf(1)
	for j := r; j != walked(r, 1, t.span*1.5); j = (j + 1) % n {
		t.root = min(t.root, gap(ring[j], ring[down]))
	}

	// 头顶是身体这半边最高的点。
	crown := r
	for i := r; ring[i].Y < avatar.Canvas*.7; i = (i + 1) % n {
		if ring[i].X > t.right.X+avatar.Canvas*.06 && (crown == r || ring[i].Y < ring[crown].Y) {
			crown = i
		}
	}
	bottom := crown
	for i := crown; i != l; i = (i + 1) % n {
		if ring[i].Y > ring[bottom].Y {
			bottom = i
		}
	}
	t.height = ring[bottom].Y - ring[crown].Y

	// 顺时针走，往外鼓是右转。step 太小会量到取样的毛刺。
	step := t.length * .03
	bend := func(i int) float64 {
		p, q := ring[walked(i, -1, step)], ring[walked(i, 1, step)]
		in, out := math.Atan2(ring[i].Y-p.Y, ring[i].X-p.X), math.Atan2(q.Y-ring[i].Y, q.X-ring[i].X)
		return math.Remainder(out-in, 2*math.Pi) / step
	}
	t.hollow = math.Inf(1)
	was := -1.0
	for i := walked(r, 1, step*1.5); i != crown; i = (i + 1) % n { // 跳过尾叶根上的那个弯
		k := bend(i)
		if k < 0 {
			t.hollow = min(t.hollow, -1/k)
		}
		if math.Abs(k) > .1/t.length && k*was < 0 {
			t.bends++
			was = k
		}
	}
	for i := bottom; i != l; i = (i + 1) % n {
		t.pinch += max(-bend(i), 0) * gap(ring[i], ring[(i+1)%n]) * 180 / math.Pi
	}
	return t
}

// crosses 看轮廓有没有和自己打结。
func crosses(ring []avatar.Point) bool {
	side := func(a, b, c avatar.Point) bool { return (b.X-a.X)*(c.Y-a.Y)-(b.Y-a.Y)*(c.X-a.X) > 0 }
	n := len(ring)
	for i := range n {
		a, b := ring[i], ring[(i+1)%n]
		for j := i + 2; j < n; j++ {
			c, d := ring[j], ring[(j+1)%n]
			if (j+1)%n == i || max(a.X, b.X) < min(c.X, d.X) || max(c.X, d.X) < min(a.X, b.X) {
				continue
			}
			if side(a, b, c) != side(a, b, d) && side(c, d, a) != side(c, d, b) {
				return true
			}
		}
	}
	return false
}

func eachTail(t *testing.T, seeds int, fn func(p avatar.Portrait, ring []avatar.Point)) {
	t.Helper()
	for i := range seeds {
		for _, f := range avatar.AllForms() {
			for _, size := range []int{0, 80, 40} {
				p := mustNew(t, fmt.Sprintf("tail-%d", i), avatar.Options{Form: f, Size: size})
				rings := flatten(layer(p, avatar.LayerBody).Path)
				if len(rings) != 1 {
					t.Fatalf("%s %s: 轮廓有 %d 圈，应该只有一圈", p.Name, f, len(rings))
				}
				ring := rings[0]
				if last := len(ring) - 1; gap(ring[0], ring[last]) > 1e-6 {
					t.Fatalf("%s %s: 轮廓没有合上", p.Name, f)
				} else {
					ring = ring[:last]
				}
				fn(p, ring)
			}
		}
	}
}

func TestBodyRunsIntoItsTail(t *testing.T) {
	low, high := map[string]float64{}, map[string]float64{}
	eachTail(t, 200, func(p avatar.Portrait, ring []avatar.Point) {
		s := measureTail(ring)
		one, two := gap(s.left, s.notch), gap(s.right, s.notch)
		for _, r := range []struct {
			what     string
			got      float64
			min, max float64
		}{
			{"尾叶宽占身长多少", s.span / s.length, .35, .48},
			{"尾叶宽是尾柄最细处的几倍", s.span / s.neck, 3.3, 4.5},
			{"尾柄最细处占身高多少", s.neck / s.height, .14, .26},
			{"尾柄根部占身高多少", s.root / s.height, .22, .40},
			{"两片尾叶的长度差", math.Abs(one-two) / max(one, two), 0, .1},
			{"缺口深度占尾叶宽多少", s.depth / s.span, .27, .45},
			{"缺口张开几度", s.mouth, 55, 100},
			{"后背弯的方向换几次", float64(s.bends), 1, 1},
			{"后背凹处的半径占身长多少", s.hollow / s.length, .045, 1},
			{"外侧线往里凹几度", s.pinch, 0, 15},
		} {
			if _, ok := low[r.what]; !ok {
				low[r.what], high[r.what] = r.got, r.got
			}
			low[r.what], high[r.what] = min(low[r.what], r.got), max(high[r.what], r.got)
			if r.got < r.min || r.got > r.max {
				t.Errorf("%s %s %d 像素: %s，得到 %.2f，应该在 %.2f 到 %.2f", p.Name, p.Traits.Form, p.Size, r.what, r.got, r.min, r.max)
			}
		}
	})
	for k := range low {
		t.Logf("%s: %.2f 到 %.2f", k, low[k], high[k])
	}
}

func TestOutlineNeverCrossesItself(t *testing.T) {
	eachTail(t, 100, func(p avatar.Portrait, ring []avatar.Point) {
		if crosses(ring) {
			t.Errorf("%s %s %d 像素: 轮廓和自己打结了", p.Name, p.Traits.Form, p.Size)
		}
	})
}

// 换姿势、晃到头的时候，尾巴也不碰画框，包括左上角那个圆角。也不碰喷水。
func TestTailStaysInTheFrame(t *testing.T) {
	const w, r, spare = avatar.Canvas, avatar.Canvas * avatar.Corner, 1.5
	eachTail(t, 100, func(p avatar.Portrait, ring []avatar.Point) {
		for _, st := range avatar.AllStates() {
			q := mustNew(t, p.Name, avatar.Options{Form: p.Traits.Form, Size: p.Size, State: st})
			swings := []float64{0}
			if q.Sway != nil {
				swings = []float64{-1, 1}
			}
			for _, v := range swings {
				at := q.Pose
				if q.Sway != nil {
					at.Y -= q.Sway.Rise * v
					at.Turn += q.Sway.Turn * v
				}
				for _, pt := range ring {
					pt = posed(pt, at)
					dx, dy := max(r-pt.X, pt.X-(w-r), 0), max(r-pt.Y, pt.Y-(w-r), 0)
					if math.Hypot(dx, dy) > r-spare {
						t.Fatalf("%s %s %s %d 像素: 碰到画框 %.1f,%.1f", p.Name, p.Traits.Form, st, p.Size, pt.X, pt.Y)
					}
				}
			}
		}
		if s := layer(p, avatar.LayerSpout); s.Path != nil {
			for _, drop := range flatten(s.Path) {
				for _, a := range drop {
					for _, b := range ring {
						if b.X < w*.45 && gap(a, b) < 3 {
							t.Fatalf("%s %s: 尾巴碰到喷水", p.Name, p.Traits.Form)
						}
					}
				}
			}
		}
	})
}
