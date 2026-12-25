package avatar

import (
	"math"
	"strconv"
	"strings"
)

// Point 是画布上的一个点，x 向右，y 向下。
type Point struct{ X, Y float64 }

func (p Point) add(q Point) Point     { return Point{p.X + q.X, p.Y + q.Y} }
func (p Point) sub(q Point) Point     { return Point{p.X - q.X, p.Y - q.Y} }
func (p Point) mul(k float64) Point   { return Point{p.X * k, p.Y * k} }
func lerp(a, b, t float64) float64    { return a + (b-a)*t }
func mix(a, b Point, t float64) Point { return Point{lerp(a.X, b.X, t), lerp(a.Y, b.Y, t)} }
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

// points 读一串坐标，两个数一个点。
func points(s string) []Point {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '\n' || r == '\t' })
	out := make([]Point, len(f)/2)
	for i := range out {
		out[i] = Point{number(f[2*i]), number(f[2*i+1])}
	}
	return out
}

func number(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		panic("avatar: malformed coordinates: " + s)
	}
	return v
}

// curve 是一段三次贝塞尔：起点、两个控制点、终点。
type curve [4]Point

func (c curve) at(t float64) Point {
	a, b := mix(c[0], c[1], t), mix(c[1], c[2], t)
	d := mix(c[2], c[3], t)
	return mix(mix(a, b, t), mix(b, d, t), t)
}

// from 是 t 之后的那一截，to 是 t 之前的那一截。
func (c curve) from(t float64) curve {
	b, d := mix(c[1], c[2], t), mix(c[2], c[3], t)
	return curve{c.at(t), mix(b, d, t), d, c[3]}
}

func (c curve) to(t float64) curve {
	a, b := mix(c[0], c[1], t), mix(c[1], c[2], t)
	return curve{c[0], a, mix(a, b, t), c.at(t)}
}

// round 用控制点围出一圈闭合的曲线（三次 B 样条）。处处曲率连续，不会有折角，
// 鲸鱼看着像捏出来的，靠的就是它。
func round(pts []Point) []curve {
	n := len(pts)
	knot := func(i int) Point {
		a, b, c := pts[(i+n-1)%n], pts[i%n], pts[(i+1)%n]
		return a.add(b.mul(4)).add(c).mul(1.0 / 6)
	}
	out := make([]curve, n)
	for i := range n {
		a, b := pts[i], pts[(i+1)%n]
		out[i] = curve{knot(i), mix(a, b, 1.0/3), mix(a, b, 2.0/3), knot(i + 1)}
	}
	return out
}

// closed 把首尾相接的几段曲线连成一条闭合路径。
func closed(cs []curve) Path {
	p := make(Path, 0, len(cs)+2)
	p.move(cs[0][0])
	for _, c := range cs {
		p.cubic(c[1], c[2], c[3])
	}
	p.close()
	return p
}

func soft(pts []Point) Path { return closed(round(pts)) }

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
