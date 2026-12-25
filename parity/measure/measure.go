// Package measure turns pictures of a component into numbers: how large it
// is, how much ink it takes, how soft its edges are, what color it has, how
// round its corners are, and how far it is from another picture of it.
package measure

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

// Shot is a picture in straight sRGB values from 0 to 255.
type Shot struct {
	W, H int
	Pix  [][3]float64
}

// Load reads a PNG.
func Load(path string) (*Shot, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	return From(img), nil
}

// From reads an image.
func From(img image.Image) *Shot {
	b := img.Bounds()
	s := &Shot{W: b.Dx(), H: b.Dy(), Pix: make([][3]float64, b.Dx()*b.Dy())}
	for y := range s.H {
		for x := range s.W {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			s.Pix[y*s.W+x] = [3]float64{float64(c.R), float64(c.G), float64(c.B)}
		}
	}
	return s
}

// At returns the pixel at x, y, or the nearest one inside.
func (s *Shot) At(x, y int) [3]float64 {
	return s.Pix[min(max(y, 0), s.H-1)*s.W+min(max(x, 0), s.W-1)]
}

// Cut returns the part of the picture in r.
func (s *Shot) Cut(r image.Rectangle) *Shot {
	out := &Shot{W: r.Dx(), H: r.Dy(), Pix: make([][3]float64, r.Dx()*r.Dy())}
	for y := range out.H {
		for x := range out.W {
			out.Pix[y*out.W+x] = s.At(r.Min.X+x, r.Min.Y+y)
		}
	}
	return out
}

// Image returns the picture for writing.
func (s *Shot) Image() *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, s.W, s.H))
	for i, p := range s.Pix {
		for k, v := range p {
			out.Pix[i*4+k] = uint8(math.Round(min(max(v, 0), 255)))
		}
		out.Pix[i*4+3] = 255
	}
	return out
}

func apart(a, b [3]float64) float64 {
	return max(math.Abs(a[0]-b[0]), math.Abs(a[1]-b[1]), math.Abs(a[2]-b[2]))
}

// visible is how far from the background a pixel is that belongs to a
// component: less is a rounding of the screen's color space.
const visible = 4

// Look is what a component on a plain background measures. Lengths are in
// pixels.
type Look struct {
	Box image.Rectangle // what it covers
	// Ink is the coverage of all its pixels, summed, as if it had one color.
	Ink float64
	// Soft is the share of its pixels that are neither background nor full
	// ink: a blurred drawing of the same shape has more.
	Soft float64
	// Steep is the size of the steps between neighbors, relative to Ink.
	Steep float64
	// Fill is the color most of it has, and Peak the one farthest from the
	// background.
	Fill, Peak [3]float64
	// Radius is the radius of its corners, from the area they leave out.
	Radius float64
}

// Of measures the component in s, on the background color back.
func Of(s *Shot, back [3]float64) Look {
	l := Look{Box: image.Rectangle{Min: image.Pt(s.W, s.H)}, Fill: back, Peak: back}
	count := map[[3]int]int{}
	far := 0.0
	for y := range s.H {
		for x := range s.W {
			p := s.Pix[y*s.W+x]
			d := apart(p, back)
			if d < visible {
				continue
			}
			l.Box.Min.X, l.Box.Max.X = min(l.Box.Min.X, x), max(l.Box.Max.X, x+1)
			l.Box.Min.Y, l.Box.Max.Y = min(l.Box.Min.Y, y), max(l.Box.Max.Y, y+1)
			if d > far {
				far, l.Peak = d, p
			}
			count[[3]int{int(p[0]), int(p[1]), int(p[2])}]++
		}
	}
	if far == 0 {
		l.Box = image.Rectangle{}
		return l
	}
	most := 0
	for c, n := range count {
		if n > most || n == most && less(c, l.Fill) {
			most, l.Fill = n, [3]float64{float64(c[0]), float64(c[1]), float64(c[2])}
		}
	}
	cover := func(x, y int) float64 { return min(apart(s.At(x, y), back)/far, 1) }
	soft, n, steps := 0, 0, 0.0
	for y := l.Box.Min.Y; y < l.Box.Max.Y; y++ {
		for x := l.Box.Min.X - 1; x < l.Box.Max.X; x++ {
			a := cover(x, y)
			step := cover(x+1, y) - a
			steps += step * step
			l.Ink += a
			if a > 0.03 {
				n++
				if a < 0.9 {
					soft++
				}
			}
		}
	}
	l.Soft = float64(soft) / float64(max(n, 1))
	l.Steep = math.Sqrt(steps / l.Ink)
	l.Radius = radius(s, back, l)
	return l
}

func less(c [3]int, f [3]float64) bool {
	for k := range c {
		if float64(c[k]) != f[k] {
			return float64(c[k]) < f[k]
		}
	}
	return false
}

// radius returns the radius of the round corners of a filled box: four of
// them leave out (4-π)r² of it.
func radius(s *Shot, back [3]float64, l Look) float64 {
	depth := apart(l.Fill, back)
	if depth < visible {
		return 0
	}
	side := min(l.Box.Dx(), l.Box.Dy()) / 2
	out := 0.0
	for y := range side {
		for x := range side {
			for _, p := range [4]image.Point{
				{X: l.Box.Min.X + x, Y: l.Box.Min.Y + y}, {X: l.Box.Max.X - 1 - x, Y: l.Box.Min.Y + y},
				{X: l.Box.Min.X + x, Y: l.Box.Max.Y - 1 - y}, {X: l.Box.Max.X - 1 - x, Y: l.Box.Max.Y - 1 - y},
			} {
				out += 1 - min(apart(s.At(p.X, p.Y), back)/depth, 1)
			}
		}
	}
	return math.Sqrt(out / (4 - math.Pi))
}

// Gap is how two pictures of a component differ.
type Gap struct {
	Shift image.Point // where b lies from a, in pixels
	Mean  float64     // the mean difference of a pixel either draws on, from 0 to 1
	Most  float64     // the largest one
}

// Between finds how far b is from a, once moved to where they fit best,
// within reach pixels each way.
func Between(a, b *Shot, back [3]float64, reach int) Gap {
	best := Gap{Mean: math.Inf(1)}
	for dy := -reach; dy <= reach; dy++ {
		for dx := -reach; dx <= reach; dx++ {
			g := gap(a, b, back, image.Pt(dx, dy))
			if g.Mean < best.Mean || g.Mean == best.Mean && dx*dx+dy*dy < best.Shift.X*best.Shift.X+best.Shift.Y*best.Shift.Y {
				best = g
			}
		}
	}
	return best
}

func gap(a, b *Shot, back [3]float64, by image.Point) Gap {
	g := Gap{Shift: by}
	sum, n := 0.0, 0
	for y := range a.H {
		for x := range a.W {
			p, q := a.Pix[y*a.W+x], back
			if at := image.Pt(x+by.X, y+by.Y); at.In(image.Rect(0, 0, b.W, b.H)) {
				q = b.Pix[at.Y*b.W+at.X]
			}
			if apart(p, back) < visible && apart(q, back) < visible {
				continue
			}
			d := apart(p, q) / 255
			sum, n = sum+d, n+1
			g.Most = max(g.Most, d)
		}
	}
	g.Mean = sum / float64(max(n, 1))
	return g
}

// Sheet lays a, b and their difference beside each other, scaled up zoom
// times without smoothing.
func Sheet(a, b *Shot, zoom int) *Shot {
	h, w := max(a.H, b.H), max(a.W, b.W)
	const gutter = 4
	diff := &Shot{W: w, H: h, Pix: make([][3]float64, w*h)}
	for y := range h {
		for x := range w {
			p, q := a.At(x, y), b.At(x, y)
			for k := range p {
				diff.Pix[y*w+x][k] = 255 - min(math.Abs(p[k]-q[k])*2, 255)
			}
		}
	}
	out := &Shot{W: (3*w + 2*gutter) * zoom, H: h * zoom}
	out.Pix = make([][3]float64, out.W*out.H)
	for y := range out.H {
		for x := range out.W {
			sx, sy := x/zoom, y/zoom
			p := [3]float64{128, 128, 128}
			switch at := sx % (w + gutter); {
			case at >= w:
			case sx < w:
				p = a.At(at, sy)
			case sx < 2*w+gutter:
				p = b.At(at, sy)
			default:
				p = diff.At(at, sy)
			}
			out.Pix[y*out.W+x] = p
		}
	}
	return out
}

// Row puts pictures of one height beside each other on gray.
func Row(all []*Shot) *Shot {
	const gutter = 4
	out := &Shot{}
	for _, s := range all {
		out.W, out.H = out.W+s.W+gutter, max(out.H, s.H)
	}
	out.Pix = make([][3]float64, out.W*out.H)
	for i := range out.Pix {
		out.Pix[i] = [3]float64{128, 128, 128}
	}
	left := 0
	for _, s := range all {
		for y := range s.H {
			copy(out.Pix[y*out.W+left:], s.Pix[y*s.W:(y+1)*s.W])
		}
		left += s.W + gutter
	}
	return out
}

// Stack puts pictures under each other on gray.
func Stack(all []*Shot) *Shot {
	const gutter = 12
	out := &Shot{}
	for _, s := range all {
		out.W = max(out.W, s.W)
		out.H += s.H + gutter
	}
	out.Pix = make([][3]float64, out.W*out.H)
	for i := range out.Pix {
		out.Pix[i] = [3]float64{128, 128, 128}
	}
	top := 0
	for _, s := range all {
		for y := range s.H {
			copy(out.Pix[(top+y)*out.W:], s.Pix[y*s.W:(y+1)*s.W])
		}
		top += s.H + gutter
	}
	return out
}
