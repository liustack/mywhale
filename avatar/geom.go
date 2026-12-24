package avatar

import (
	"math"
	"strconv"
)

// Point 是画布上的一个点，x 向右，y 向下。
type Point struct{ X, Y float64 }

func (p Point) add(q Point) Point     { return Point{p.X + q.X, p.Y + q.Y} }
func (p Point) sub(q Point) Point     { return Point{p.X - q.X, p.Y - q.Y} }
func (p Point) mul(k float64) Point   { return Point{p.X * k, p.Y * k} }
func lerp(a, b, t float64) float64    { return a + (b-a)*t }
func mix(a, b Point, t float64) Point { return Point{lerp(a.X, b.X, t), lerp(a.Y, b.Y, t)} }
func polar(deg, r float64) Point {
	s, c := math.Sincos(deg * math.Pi / 180)
	return Point{c * r, s * r}
}
func (p Point) unit() Point { return p.mul(1 / math.Hypot(p.X, p.Y)) }
func (p Point) rotate(deg float64) Point {
	s, c := math.Sincos(deg * math.Pi / 180)
	return Point{p.X*c - p.Y*s, p.X*s + p.Y*c}
}

// Op 是一条路径指令。
type Op uint8

const (
	MoveTo  Op = iota // 用 P[0]
	LineTo            // 用 P[0]
	CubicTo           // 用 P[0]、P[1] 两个控制点和终点 P[2]
	Close             // 不用点
)

// Command 是路径里的一步。
type Command struct {
	Op Op
	P  [3]Point
}

// Path 是一条或几条连着的轮廓，按非零环绕规则填充。
type Path []Command

// String 写成 SVG 的 d 属性，也能交给别的读 SVG 路径的接口。
func (p Path) String() string {
	b := make([]byte, 0, len(p)*28)
	pt := func(q Point) {
		b = appendNum(b, q.X)
		b = append(b, ' ')
		b = appendNum(b, q.Y)
	}
	for _, c := range p {
		switch c.Op {
		case MoveTo:
			b = append(b, 'M')
			pt(c.P[0])
		case LineTo:
			b = append(b, 'L')
			pt(c.P[0])
		case CubicTo:
			b = append(b, 'C')
			pt(c.P[0])
			b = append(b, ' ')
			pt(c.P[1])
			b = append(b, ' ')
			pt(c.P[2])
		case Close:
			b = append(b, 'Z')
		}
	}
	return string(b)
}

func appendNum(b []byte, v float64) []byte {
	v = math.Round(v*100) / 100
	if v == 0 {
		v = 0 // 去掉负零
	}
	return strconv.AppendFloat(b, v, 'f', -1, 64)
}

// Bounds 是路径（含控制点）的外框，左上角和右下角。
func (p Path) Bounds() (lo, hi Point) {
	lo, hi = Point{math.Inf(1), math.Inf(1)}, Point{math.Inf(-1), math.Inf(-1)}
	for _, c := range p {
		n := 0
		switch c.Op {
		case MoveTo, LineTo:
			n = 1
		case CubicTo:
			n = 3
		}
		for _, q := range c.P[:n] {
			lo = Point{math.Min(lo.X, q.X), math.Min(lo.Y, q.Y)}
			hi = Point{math.Max(hi.X, q.X), math.Max(hi.Y, q.Y)}
		}
	}
	return
}

func (p *Path) move(q Point)        { *p = append(*p, Command{Op: MoveTo, P: [3]Point{q}}) }
func (p *Path) line(q Point)        { *p = append(*p, Command{Op: LineTo, P: [3]Point{q}}) }
func (p *Path) cubic(a, b, c Point) { *p = append(*p, Command{Op: CubicTo, P: [3]Point{a, b, c}}) }
func (p *Path) close()              { *p = append(*p, Command{Op: Close}) }

func (p Path) mapped(f func(Point) Point) Path {
	out := make(Path, len(p))
	for i, c := range p {
		for j := range c.P {
			c.P[j] = f(c.P[j])
		}
		if c.Op == Close {
			c.P = [3]Point{}
		} else if c.Op != CubicTo {
			c.P[1], c.P[2] = Point{}, Point{}
		}
		out[i] = c
	}
	return out
}

// curve 画一条依次穿过各点的光滑曲线。
func curve(pts []Point, closed bool) Path {
	n := len(pts)
	at := func(i int) Point {
		if closed {
			return pts[(i+n)%n]
		}
		return pts[min(max(i, 0), n-1)]
	}
	p := make(Path, 0, n+2)
	p.move(pts[0])
	segs := n - 1
	if closed {
		segs = n
	}
	for i := range segs {
		a, b, c, d := at(i-1), at(i), at(i+1), at(i+2)
		p.cubic(b.add(c.sub(a).mul(1.0/6)), c.sub(d.sub(b).mul(1.0/6)), c)
	}
	if closed {
		p.close()
	}
	return p
}

func ellipse(c Point, rx, ry, deg float64) Path {
	const k = 0.5522847498
	raw := Path{}
	raw.move(Point{rx, 0})
	raw.cubic(Point{rx, k * ry}, Point{k * rx, ry}, Point{0, ry})
	raw.cubic(Point{-k * rx, ry}, Point{-rx, k * ry}, Point{-rx, 0})
	raw.cubic(Point{-rx, -k * ry}, Point{-k * rx, -ry}, Point{0, -ry})
	raw.cubic(Point{k * rx, -ry}, Point{rx, -k * ry}, Point{rx, 0})
	raw.close()
	return raw.mapped(func(p Point) Point { return p.rotate(deg).add(c) })
}

func circle(c Point, r float64) Path { return ellipse(c, r, r, 0) }

func rect(x, y, w, h float64) Path {
	p := Path{}
	p.move(Point{x, y})
	p.line(Point{x + w, y})
	p.line(Point{x + w, y + h})
	p.line(Point{x, y + h})
	p.close()
	return p
}

// squircle 是曲率连续的圆角方块，和 macOS 图标的圆角同一类。
// 系数是苹果 UIBezierPath 圆角的公开近似值。
func squircle(size, r float64) Path {
	corner := []Point{
		{1.52866, 0}, {1.08849, 0}, {0.86841, 0}, {0.63149, 0.07491},
		{0.37282, 0.16906}, {0.16906, 0.37282}, {0.07491, 0.63149},
		{0, 0.86841}, {0, 1.08849}, {0, 1.52866},
	}
	half := Point{size / 2, size / 2}
	q := Path{}
	for side := range 4 {
		// 从右上角开始，每次转 90 度
		at := func(i int) Point {
			c := corner[i].mul(r)
			return Point{size - c.X, c.Y}.sub(half).rotate(float64(side) * 90).add(half)
		}
		if side == 0 {
			q.move(at(0))
		} else {
			q.line(at(0))
		}
		for i := 1; i < 10; i += 3 {
			q.cubic(at(i), at(i+1), at(i+2))
		}
	}
	q.close()
	return q
}

// knots 是过给定点的单调三次插值，不会在两点之间冲过头。
type knots struct{ x, y, m []float64 }

func newKnots(x, y []float64) knots {
	n := len(x)
	d := make([]float64, n-1)
	for i := range d {
		d[i] = (y[i+1] - y[i]) / (x[i+1] - x[i])
	}
	m := make([]float64, n)
	m[0], m[n-1] = d[0], d[n-2]
	for i := 1; i < n-1; i++ {
		if d[i-1]*d[i] > 0 {
			m[i] = 2 * d[i-1] * d[i] / (d[i-1] + d[i])
		}
	}
	return knots{x, y, m}
}

func (k knots) at(v float64) float64 {
	n := len(k.x)
	if v <= k.x[0] {
		return k.y[0]
	}
	if v >= k.x[n-1] {
		return k.y[n-1]
	}
	i := 0
	for v > k.x[i+1] {
		i++
	}
	h := k.x[i+1] - k.x[i]
	t := (v - k.x[i]) / h
	t2, t3 := t*t, t*t*t
	return k.y[i]*(2*t3-3*t2+1) + k.m[i]*h*(t3-2*t2+t) + k.y[i+1]*(3*t2-2*t3) + k.m[i+1]*h*(t3-t2)
}
