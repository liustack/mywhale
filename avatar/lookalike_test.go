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
// 逐像素求色差，再在画框里取平均。画框外面是界面的底，两头都一样，不算进去，
// 不然圆框裁掉的四个角会把每一对都拉得更像。这个空间里 0.02 左右是人眼刚能分辨的差别。
// 门槛是把不同色差的几对并排画出来，用眼睛定的：0.018 以下的一眼看去像同一头。
// 全家都是白鲸鱼，小图上先认的是底色，所以像的几乎都是撞了底色的。
const (
	thumb     = 24
	lookalike = 0.018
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

// paint 把颜色铺进遮罩。渐变从路径外框的顶到底。
func (r *raster) paint(mask []bool, lo, hi float64, top, bottom avatar.Color) {
	px := float64(avatar.Canvas) / float64(r.n)
	for i, in := range mask {
		if !in {
			continue
		}
		t := min(max(((float64(i/r.n)+.5)*px-lo)/(hi-lo), 0), 1)
		a := top.A + (bottom.A-top.A)*t
		for k, v := range [3][2]uint8{{top.R, bottom.R}, {top.G, bottom.G}, {top.B, bottom.B}} {
			r.pix[i][k] = r.pix[i][k]*(1-a) + (float64(v[0])+(float64(v[1])-float64(v[0]))*t)*a
		}
	}
}

func thumbnail(p avatar.Portrait) *pixels {
	const ss = 4
	r := &raster{n: thumb * ss, pix: make([]rgb, thumb*ss*thumb*ss)}
	all := make([]bool, len(r.pix))
	for i := range all {
		all[i] = true
	}
	r.paint(all, 0, avatar.Canvas, p.Top, p.Bottom)
	for _, l := range p.Layers {
		lo, hi := outline(l.Path)
		r.paint(r.fillMask(l.Path), lo.Y, hi.Y, l.Top, l.Bottom)
	}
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

// inFrame 是小图每个像素有几成落在画框里：画框是圆角为边长乘 Corner 的方框，每个像素取 8 乘 8 个点。
// framed 是它们加起来。
var inFrame, framed = func() (w [thumb * thumb]float64, sum float64) {
	const ss = 8
	r := float64(avatar.Corner) * thumb
	for i := range w {
		for k := range ss * ss {
			x := float64(i%thumb) + (float64(k%ss)+.5)/ss
			y := float64(i/thumb) + (float64(k/ss)+.5)/ss
			if dx, dy := max(r-x, x-(thumb-r), 0), max(r-y, y-(thumb-r), 0); math.Hypot(dx, dy) <= r {
				w[i] += 1. / (ss * ss)
			}
		}
		sum += w[i]
	}
	return
}()

// distance 是两张小图在画框里的平均色差。超过 limit 就提前停下。
func distance(a, b *pixels, limit float64) float64 {
	sum, stop := 0.0, limit*framed
	for i := range a {
		x, y, z := a[i][0]-b[i][0], a[i][1]-b[i][1], a[i][2]-b[i][2]
		sum += inFrame[i] * math.Sqrt(float64(x*x+y*y+z*z))
		if i%thumb == 0 && sum > stop {
			break
		}
	}
	return sum / framed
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
				thumbs[i] = thumbnail(mustNew(t, names[i], avatar.Options{Size: 80}))
			}
		})
	}
	for i := range n {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	type pair struct {
		i, j int
		d    float64
	}
	var close []pair
	for i := range n {
		for j := i + 1; j < n; j++ {
			if d := distance(thumbs[i], thumbs[j], lookalike*1.4); d < lookalike*1.4 {
				close = append(close, pair{i, j, d})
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
	rate := float64(twins) / float64(total)

	t.Logf("%d 对里像的 %d 对（%.2f%%）", total, twins, 100*rate)
	if path := os.Getenv("AVATAR_CLOSEST"); path != "" { // 把最像的几对写出来，供人眼核对门槛
		var b strings.Builder
		for _, p := range close {
			fmt.Fprintf(&b, "%.4f\t%s\t%s\n", p.d, names[p.i], names[p.j])
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rate > 0.013 {
		t.Errorf("任意两头像的概率 %.2f%%，超过 1.3%%", rate*100)
	}

	// 用户真正会遇到的情况：侧边栏里一列，底色用过了就换一种没用过的。
	// 底色用完之前，不该有两头像的。
	seas := avatar.AllSeas()
	for r := range n / len(seas) {
		var used []avatar.Sea
		var column []*pixels
		for _, name := range names[r*len(seas) : (r+1)*len(seas)] {
			sea := mustNew(t, name, avatar.Options{}).Traits.Sea
			for at := slices.Index(seas, sea); slices.Contains(used, sea); sea = seas[at%len(seas)] {
				at++
			}
			used = append(used, sea)
			now := thumbnail(mustNew(t, name, avatar.Options{Size: 80, Sea: sea}))
			for i, old := range column {
				if d := distance(now, old, 1); d < lookalike {
					t.Errorf("第 %d 列里 %s 和 %s 底色不同还是像，%.4f", r, used[i], sea, d)
				}
			}
			column = append(column, now)
		}
	}
}
