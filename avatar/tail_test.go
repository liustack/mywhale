package avatar_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/liustack/mywhale/avatar"
)

// 鲸尾的规矩，都从轮廓上量：叶尖尖，尾柄细，中间有缺口，往后仰。
// 长度用占多少倍来说，和画多大没关系。
type tailShape struct {
	left, right, notch avatar.Point // 两个叶尖和缺口
	span               float64      // 叶尖到叶尖
	neck               float64      // 尾柄最细处
	depth              float64      // 缺口比两个叶尖的连线低多少
	leftTip, rightTip  float64      // 叶尖夹角，度
	mouth              float64      // 缺口张开的角度
	below              float64      // 从最细处往身体走三成叶展，尾柄有多粗
	length             float64      // 整头鲸鱼多长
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

// measureTail 沿轮廓量尾巴。鲸鱼朝右，所以最左边的点是一个叶尖。
// 轮廓顺时针走：左叶尖、缺口、右叶尖、后背、头、肚子。过了缺口第一个最高的点是另一个叶尖。
func measureTail(ring []avatar.Point) tailShape {
	n, a := len(ring), 0
	lo, hi := math.Inf(1), math.Inf(-1)
	for i, p := range ring {
		if p.X < ring[a].X {
			a = i
		}
		lo, hi = min(lo, p.X), max(hi, p.X)
	}
	b := a
	for ring[b].X < ring[a].X+avatar.Canvas*.2 {
		b = (b + 1) % n
	}
	for i := b; ring[i].Y < ring[b].Y+avatar.Canvas*.1; i = (i + 1) % n {
		if ring[i].Y < ring[b].Y {
			b = i
		}
	}
	// 最左和最高的点在圆角上，叶尖是旁边弯得最急的那一点。
	reach := gap(ring[a], ring[b]) * .12
	sharpest := func(at int) int {
		best := at
		for _, step := range []int{1, n - 1} {
			for i := at; gap(ring[i], ring[at]) < reach/2; i = (i + step) % n {
				if angleAt(ring, i, reach) < angleAt(ring, best, reach) {
					best = i
				}
			}
		}
		return best
	}
	a, b = sharpest(a), sharpest(b)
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
	t.leftTip, t.rightTip, t.mouth = angleAt(ring, a, reach), angleAt(ring, b, reach), angleAt(ring, at, reach)

	// 尾柄两边：从左叶尖倒着走到肚子，从右叶尖顺着走到后背。
	t.neck = math.Inf(1)
	var l, r int
	for i := a; ring[i].Y < avatar.Canvas*.7; i = (i - 1 + n) % n {
		for j := b; ring[j].X < t.right.X+avatar.Canvas*.06; j = (j + 1) % n {
			if d := gap(ring[i], ring[j]); d < t.neck {
				t.neck, l, r = d, i, j
			}
		}
	}
	down, across := l, r
	for gap(ring[down], ring[l]) < t.span*.3 {
		down = (down - 1 + n) % n
	}
	t.below = math.Inf(1)
	for ; ring[across].X < t.right.X+avatar.Canvas*.2; across = (across + 1) % n {
		t.below = min(t.below, gap(ring[across], ring[down]))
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

func TestTailIsAWhalesFluke(t *testing.T) {
	low, high := map[string]float64{}, map[string]float64{}
	eachTail(t, 200, func(p avatar.Portrait, ring []avatar.Point) {
		s := measureTail(ring)
		lean := math.Atan2(s.right.Y-s.left.Y, s.right.X-s.left.X) * 180 / math.Pi
		for _, r := range []struct {
			what     string
			got      float64
			min, max float64
		}{
			{"叶展是尾柄最细处的几倍", s.span / s.neck, 5, 8},
			{"叶展占身长多少", s.span / s.length, .30, .45},
			{"缺口深度占叶展多少", s.depth / s.span, .28, .47},
			{"缺口张开几度", s.mouth, 45, 100},
			{"左叶尖几度", s.leftTip, 30, 68},
			{"右叶尖几度", s.rightTip, 30, 68},
			{"往后仰几度", -lean, 3, 30},
			{"尾柄往身体走几倍粗", s.below / s.neck, 1.4, 4},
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
