package avatar_test

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/liustack/mywhale/avatar"
)

// 撞脸怎么算：把头像画成 24 像素的小图（侧边栏里的大小），换到 OKLab 空间，
// 逐像素求色差，再取平均。这个空间里 0.02 左右是人眼刚能分辨的差别。
// 门槛是把不同色差的几对并排画出来，用眼睛定的：0.05 的一眼能分开，
// 0.035 以下的确实像，0.04 是分界。
const (
	thumb     = 24
	lookalike = 0.04
)

type pixels [thumb * thumb][3]float32

type rgb [3]float64

// raster 是测试专用的小画图器，每个像素取 4 乘 4 个点。
type raster struct {
	n   int
	pix []rgb
}

func flatten(p avatar.Path) (out [][]avatar.Point) {
	var cur []avatar.Point
	for _, c := range p {
		switch c.Op {
		case avatar.MoveTo:
			if len(cur) > 0 {
				out = append(out, cur)
			}
			cur = []avatar.Point{c.P[0]}
		case avatar.LineTo:
			cur = append(cur, c.P[0])
		case avatar.CubicTo:
			a := cur[len(cur)-1]
			for i := 1; i <= 6; i++ {
				t := float64(i) / 6
				u := 1 - t
				w := [4]float64{u * u * u, 3 * u * u * t, 3 * u * t * t, t * t * t}
				cur = append(cur, avatar.Point{
					X: w[0]*a.X + w[1]*c.P[0].X + w[2]*c.P[1].X + w[3]*c.P[2].X,
					Y: w[0]*a.Y + w[1]*c.P[0].Y + w[2]*c.P[1].Y + w[3]*c.P[2].Y,
				})
			}
		}
	}
	return append(out, cur)
}

// fillMask 按非零环绕规则求出路径盖住哪些采样点。
func (r *raster) fillMask(p avatar.Path) []bool {
	m := make([]bool, r.n*r.n)
	px := float64(avatar.Canvas) / float64(r.n)
	type cross struct {
		x   float64
		dir int
	}
	polys := flatten(p)
	for y := range r.n {
		sy := (float64(y) + .5) * px
		var xs []cross
		for _, poly := range polys {
			for i, a := range poly {
				b := poly[(i+1)%len(poly)]
				dir := 1
				if a.Y > b.Y {
					a, b, dir = b, a, -1
				}
				if sy >= a.Y && sy < b.Y {
					xs = append(xs, cross{a.X + (sy-a.Y)/(b.Y-a.Y)*(b.X-a.X), dir})
				}
			}
		}
		slices.SortFunc(xs, func(a, b cross) int {
			if a.x < b.x {
				return -1
			}
			return 1
		})
		w := 0
		for i, c := range xs {
			w += c.dir
			if w == 0 || i+1 == len(xs) {
				continue
			}
			for x := max(0, int(math.Ceil(c.x/px-.5))); x < r.n && (float64(x)+.5)*px < xs[i+1].x; x++ {
				m[y*r.n+x] = true
			}
		}
	}
	return m
}

func (r *raster) strokeMask(p avatar.Path, width float64) []bool {
	m := make([]bool, r.n*r.n)
	px := float64(avatar.Canvas) / float64(r.n)
	h := width / 2
	for _, poly := range flatten(p) {
		for i := 1; i < len(poly); i++ {
			a, b := poly[i-1], poly[i]
			dx, dy := b.X-a.X, b.Y-a.Y
			l2 := dx*dx + dy*dy
			x0, x1 := int((min(a.X, b.X)-h)/px), int((max(a.X, b.X)+h)/px)+1
			y0, y1 := int((min(a.Y, b.Y)-h)/px), int((max(a.Y, b.Y)+h)/px)+1
			for y := max(0, y0); y < min(r.n, y1); y++ {
				for x := max(0, x0); x < min(r.n, x1); x++ {
					cx, cy := (float64(x)+.5)*px-a.X, (float64(y)+.5)*px-a.Y
					t := 0.0
					if l2 > 0 {
						t = min(max((cx*dx+cy*dy)/l2, 0), 1)
					}
					if math.Hypot(cx-t*dx, cy-t*dy) <= h {
						m[y*r.n+x] = true
					}
				}
			}
		}
	}
	return m
}

func colorAt(p *avatar.Paint, x, y float64) avatar.Color {
	g := p.Gradient
	if g == nil {
		return p.Color
	}
	var t float64
	if g.Radius > 0 {
		t = math.Hypot(x-g.From.X, y-g.From.Y) / g.Radius
	} else {
		t = (y - g.From.Y) / (g.To.Y - g.From.Y)
	}
	t = min(max(t, 0), 1)
	a, b := g.Stops[0].Color, g.Stops[len(g.Stops)-1].Color
	mix := func(u, v uint8) uint8 { return uint8(float64(u) + (float64(v)-float64(u))*t) }
	return avatar.Color{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: a.A + (b.A-a.A)*t}
}

func (r *raster) paint(mask, clip []bool, p *avatar.Paint) {
	px := float64(avatar.Canvas) / float64(r.n)
	for i, in := range mask {
		if !in || clip != nil && !clip[i] {
			continue
		}
		c := colorAt(p, (float64(i%r.n)+.5)*px, (float64(i/r.n)+.5)*px)
		for k, v := range []uint8{c.R, c.G, c.B} {
			r.pix[i][k] = r.pix[i][k]*(1-c.A) + float64(v)*c.A
		}
	}
}

func (r *raster) parts(ps []avatar.Part) {
	for _, p := range ps {
		for _, s := range p.Shapes {
			var clip []bool
			if s.Clip != nil {
				clip = r.fillMask(s.Clip)
			}
			if s.Fill != nil {
				r.paint(r.fillMask(s.Path), clip, s.Fill)
			}
			if s.Stroke != nil {
				r.paint(r.strokeMask(s.Path, s.Stroke.Width), clip, &avatar.Paint{Color: s.Stroke.Color})
			}
		}
		r.parts(p.Children)
	}
}

func thumbnail(a avatar.Avatar) *pixels {
	const ss = 4
	r := &raster{n: thumb * ss, pix: make([]rgb, thumb*ss*thumb*ss)}
	r.parts(a.Parts)
	lin := func(v float64) float64 {
		if v /= 255; v > 0.04045 {
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return v / 12.92
	}
	out := &pixels{}
	for i := range out {
		var c rgb
		for y := range ss {
			for x := range ss {
				for k, v := range r.pix[(i/thumb*ss+y)*r.n+i%thumb*ss+x] {
					c[k] += v / (ss * ss)
				}
			}
		}
		R, G, B := lin(c[0]), lin(c[1]), lin(c[2])
		l := math.Cbrt(0.4122214708*R + 0.5363325363*G + 0.0514459929*B)
		m := math.Cbrt(0.2119034982*R + 0.6806995451*G + 0.1073969566*B)
		s := math.Cbrt(0.0883024619*R + 0.2817188376*G + 0.6299787005*B)
		out[i] = [3]float32{
			float32(0.2104542553*l + 0.7936177850*m - 0.0040720468*s),
			float32(1.9779984951*l - 2.4285922050*m + 0.4505937099*s),
			float32(0.0259040371*l + 0.7827717662*m - 0.8086757660*s),
		}
	}
	return out
}

// distance 是两张小图的平均色差。超过 limit 就提前停下。
func distance(a, b *pixels, limit float64) float64 {
	sum, stop := 0.0, limit*float64(len(a))
	for i := range a {
		x, y, z := a[i][0]-b[i][0], a[i][1]-b[i][1], a[i][2]-b[i][2]
		sum += math.Sqrt(float64(x*x + y*y + z*z))
		if i%thumb == 0 && sum > stop {
			break
		}
	}
	return sum / float64(len(a))
}

func manyNames(n int) []string {
	given := strings.Split("小蓝 阿诺 海棠 团子 老白 芝麻 北冥 豆包 星野 阿鲲 木木 小满 青柠 大福 雪球 浪花 Moby Luna Atlas Nova Echo Juno Pixel Orion Willow", " ")
	role := strings.Split("助理 编辑 研究 财务 日报 代码 翻译 设计 行程 法务 mail notes ops 1 2 3 A B C 的分身 🐳 🌊 ⭐ ✨ 。", " ")
	var out []string
	for _, g := range given {
		for _, r := range role {
			out = append(out, g+r, r+" "+g)
		}
	}
	for i := len(out); i < n; i++ {
		out = append(out, fmt.Sprintf("whale %d", i))
	}
	return out[:n]
}

func TestLookalikes(t *testing.T) {
	const n = 1000
	names := manyNames(n)
	thumbs := make([]*pixels, n)
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range runtime.NumCPU() {
		wg.Go(func() {
			for i := range jobs {
				thumbs[i] = thumbnail(mustNew(t, names[i], avatar.Options{Size: 32}))
			}
		})
	}
	for i := range n {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	type pair struct {
		a, b string
		d    float64
	}
	var close []pair
	hasTwin := map[string]bool{}
	for i := range n {
		for j := i + 1; j < n; j++ {
			if d := distance(thumbs[i], thumbs[j], lookalike*1.4); d < lookalike*1.4 {
				close = append(close, pair{names[i], names[j], d})
				if d < lookalike {
					hasTwin[names[i]], hasTwin[names[j]] = true, true
				}
			}
		}
	}
	slices.SortFunc(close, func(a, b pair) int { return int(math.Copysign(1, a.d-b.d)) })
	twins := 0
	for _, p := range close {
		if p.d < lookalike {
			twins++
		}
	}
	total := n * (n - 1) / 2
	t.Logf("%d 对里撞脸 %d 对（%.4f%%），1000 头里有 %d 头找得到撞脸的", total, twins, 100*float64(twins)/float64(total), len(hasTwin))
	if path := os.Getenv("AVATAR_CLOSEST"); path != "" { // 把最像的几对写出来，供人眼核对门槛
		var b strings.Builder
		for _, p := range close {
			fmt.Fprintf(&b, "%.4f\t%s\t%s\n", p.d, p.a, p.b)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rate := float64(twins) / float64(total); rate > 0.0001 {
		t.Errorf("任意两头撞脸的概率 %.4f%%，超过万分之一", rate*100)
	}
	if len(hasTwin) > 30 {
		t.Errorf("1000 头里有 %d 头撞脸，超过 30 头", len(hasTwin))
	}
}
