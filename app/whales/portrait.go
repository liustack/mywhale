package whales

import (
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/theme"
)

// Look 是一头鲸鱼的长相，新建时定下来，以后改名也不变。
type Look struct {
	Seed string     // 长相从它来，是新建时起的名字
	Sea  avatar.Sea // 底色
}

// NewLook 给一个新名字定长相。底色先用名字自己的，别的鲸鱼用过了就换一片没人用的水。
func NewLook(name string, others []Look) Look {
	p, err := avatar.New(name, avatar.Options{})
	if err != nil {
		return Look{} // 名字还空着
	}
	seas := avatar.AllSeas()
	for _, i := range spread(slices.Index(seas, p.Traits.Sea), len(seas)) {
		if !slices.ContainsFunc(others, func(l Look) bool { return l.Sea == seas[i] }) {
			return Look{name, seas[i]}
		}
	}
	return Look{name, p.Traits.Sea}
}

// spread 从 start 起隔 3 个走完 0 到 n，每个走到一次。底色按色相排，隔着挑，
// 挨着新建的几头颜色才差得开。先走遍离 start 差 3 的倍数的，再挪一格走下一轮。
func spread(start, n int) []int {
	const step = 3
	out := make([]int, 0, n)
	for from := range step {
		for i := from; i < n; i += step {
			out = append(out, (start+i)%n)
		}
	}
	return out
}

// picture 是排好的一张头像，路径已经换成能直接画的。
type picture struct {
	avatar.Portrait
	paths []*ui.Path
}

type shot struct {
	look  Look
	state State
	px    int
}

var shots sync.Map // shot 到 *picture。一头鲸鱼就几种状态几个大小，不用清

// portrait 取一张头像，px 是屏幕上的实际像素：小图会放大眼睛、去掉细节。
func portrait(l Look, st State, px int) *picture {
	at := shot{l, st, px}
	if p, ok := shots.Load(at); ok {
		return p.(*picture)
	}
	seed := l.Seed
	if seed == "" {
		seed = "鲸" // 还没起名字的那一头
	}
	drawn, err := avatar.New(seed, avatar.Options{Version: avatar.V2, State: avatar.State(st), Size: px, Sea: l.Sea})
	if err != nil {
		panic(err) // 状态和底色都是自己给的，错了就是代码错了
	}
	p := &picture{Portrait: drawn}
	for _, layer := range drawn.Layers {
		p.paths = append(p.paths, ui.MustParsePath(layer.Path.String()))
	}
	shots.Store(at, p)
	return p
}

var menuFaces sync.Map // Look 到 *mygo.MenuIcon

// MenuFace 是菜单里的头像，只有长相，不带状态。没有这头鲸鱼就没有。
func MenuFace(l Look) *mygo.MenuIcon {
	if l == (Look{}) {
		return nil
	}
	if ic, ok := menuFaces.Load(l); ok {
		return ic.(*mygo.MenuIcon)
	}
	p := portrait(l, Idle, menuFace)
	ic, err := mygo.NewMenuIconSVG(ui.MustParseSVG([]byte(p.SVG(avatar.SVGOptions{}))), false)
	if err != nil {
		panic(err) // 图是自己画的，画不出来就是代码错了
	}
	menuFaces.Store(l, ic)
	return ic
}

// menuFace 是菜单里头像的边长，按 2 倍屏算的像素。
const menuFace = 32

// Face 画一头鲸鱼的头像，size 见方。状态变了，它从现在的姿势游到新的姿势，在忙就轻轻晃。
func Face(l Look, name string, st func() State, size float32) ui.Element {
	return face(l, name, st, size, true)
}

// Still 同 Face，只是不晃，给一排里好几头的地方用。
func Still(l Look, name string, st func() State, size float32) ui.Element {
	return face(l, name, st, size, false)
}

func face(l Look, name string, st func() State, size float32, sways bool) ui.Element {
	el := ui.Box().Style(s.Size(size), s.Shrink(0)).Role(ui.RoleImage).Label(func() string {
		if name == "" {
			return "还没起名字的鲸鱼"
		}
		return Say(name, StateName(st()))
	})
	state := ui.NewMemo(st)
	pose := func() avatar.Pose { return portrait(l, state.Get(), int(size)).Pose }
	x := ui.AnimateTo(func() float32 { return float32(pose().X) }, theme.Slide)
	y := ui.AnimateTo(func() float32 { return float32(pose().Y) }, theme.Slide)
	turn := ui.AnimateTo(func() float32 { return float32(pose().Turn) }, theme.Slide)
	pin := ui.AnimateTo(func() float32 {
		if badges[state.Get()].glyph != "" && size >= theme.FaceBig {
			return 1
		}
		return 0
	}, theme.Quick)
	// 画的时候只用 now：小窗口淡出去的那几帧，state 已经跟着它的视图释放了，头像还要接着画。
	now := ui.Untrack(state.Get)
	el.Draw(func(pt *ui.Painter, r ui.Rect) {
		p := portrait(l, now, int(math.Round(float64(r.W*pt.Scale()))))
		at := avatar.Pose{X: float64(x.Peek()), Y: float64(y.Peek()), Turn: float64(turn.Peek())}
		notched(pt, r, pin.Peek(), func() { paint(pt, r, p, at, sways) })
		badge(pt, r, now, pin.Peek())
	})
	ui.Effect(func() {
		now = state.Get()
		x.Get()
		y.Get()
		turn.Get()
		pin.Get()
		el.Repaint()
	})
	return el
}

// StateName 是状态的说法，给读屏和提示用。空闲不值得说，是空的。
func StateName(st State) string {
	switch st {
	case Thinking:
		return "在想"
	case Working:
		return "在干活"
	case Waiting:
		return "在等你"
	case Blocked:
		return "被卡住"
	case Done:
		return "忙完了"
	}
	return ""
}

// Say 把几截话连成读屏念的一句，空的跳过。
func Say(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "，")
}

func paint(pt *ui.Painter, r ui.Rect, p *picture, at avatar.Pose, sways bool) {
	if sways && p.Sway != nil && !pt.ReduceMotion() {
		v := math.Sin(2 * math.Pi * (float64(pt.Now().UnixMilli())/float64(p.Sway.Period.Milliseconds()) + p.Sway.Phase))
		at.Y -= p.Sway.Rise * v
		at.Turn += p.Sway.Turn * v
		pt.AnimationFrameRate(30)
	}
	k := r.W / avatar.Canvas
	swim := ui.Rotation(float32(-at.Turn)).Around(float32(avatar.Pivot.X), float32(avatar.Pivot.Y)).Then(ui.Translation(float32(at.X), float32(at.Y)))
	pt.Clip(r, r.W*avatar.Corner, func() {
		pt.FillGradient(r, ui.LinearGradient{From: ink(p.Top), To: ink(p.Bottom), Angle: 180}, 0)
		pt.Transform(ui.Matrix{A: k, D: k, X: r.X, Y: r.Y}, func() {
			for i, l := range p.Layers {
				fill := func() {
					pt.FillPathGradient(p.paths[i], ui.LinearGradient{From: ink(l.Top), To: ink(l.Bottom), Angle: 180})
				}
				if l.Swims {
					pt.Transform(swim, fill)
				} else {
					fill()
				}
			}
		})
	})
}

func ink(c avatar.Color) s.Color {
	return s.RGB(c.R, c.G, c.B).Alpha(float32(c.A))
}

// badges 是头像右上角的小标：在等你、被卡住。只画在最大的头像上，小头像旁边都有字说清楚。
// 忙完了没有小标，绿勾只给核对过的事。
var badges = map[State]struct {
	glyph string
	fill  s.Color
}{
	Waiting: {"M12 6.6V13M12 17.2V17.3", theme.Waiting},
	Blocked: {"M7.6 12H16.4", theme.Bad},
}

var glyphs = func() map[State]*ui.Path {
	out := map[State]*ui.Path{}
	for st, b := range badges {
		out[st] = ui.MustParsePath(b.glyph)
	}
	return out
}()

// corner 是小标的位置：圆心和半径。放右上，右下是鲸鱼的脸。
func corner(r ui.Rect) (x, y, radius float32) {
	radius = min(r.W*theme.BadgeShare, theme.BadgeMax) / 2
	return r.X + r.W - radius*0.72, r.Y + radius*0.72, radius
}

// notched 在头像右上角给小标挖一个缺口，底下是什么颜色都不露边。
func notched(pt *ui.Painter, r ui.Rect, open float32, fn func()) {
	if open < 0.02 {
		fn()
		return
	}
	x, y, radius := corner(r)
	hole := (&ui.Path{}).MoveTo(r.X-1, r.Y-1).LineTo(r.X+r.W+1, r.Y-1).LineTo(r.X+r.W+1, r.Y+r.H+1).LineTo(r.X-1, r.Y+r.H+1).Close().
		Circle(x, y, (radius+max(r.W*0.045, 1.5))*open).FillRule(ui.EvenOdd)
	pt.ClipPath(hole, fn)
}

func badge(pt *ui.Painter, r ui.Rect, st State, open float32) {
	b := badges[st]
	if open < 0.02 || b.glyph == "" {
		return
	}
	x, y, radius := corner(r)
	radius *= open
	pt.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, b.fill, radius)
	k := radius / 12 // 小标的字画在 24 见方里
	pt.Transform(ui.Matrix{A: k, D: k, X: x - radius, Y: y - radius}, func() {
		pt.StrokePath(glyphs[st], 3.2, theme.OnMark)
	})
}
