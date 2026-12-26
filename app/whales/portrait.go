package whales

import (
	"math"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/whale"
)

// Look 是一头鲸鱼的长相，新建时定下来，以后改名也不变。
type Look struct {
	Seed string     // 长相从它来，是新建时起的名字
	Sea  avatar.Sea // 底色
}

// NewLook 照一个名字定长相，避开 others 的底色，和引擎用同一套挑法。演示数据用。
func NewLook(name string, others []Look) Look {
	taken := make([]string, len(others))
	for i, l := range others {
		taken[i] = string(l.Sea)
	}
	l, err := whale.NewLook(name, taken)
	if err != nil {
		panic(err) // 什么名字都有长相，错了就是代码错了
	}
	return Look{Seed: l.Seed, Sea: avatar.Sea(l.Sea)}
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
		// i18n: 没有种子的长相从它来，换了语言长相不能变
		seed = "鲸"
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
func Face[N naming](l Look, name N, st func() State, size float32) ui.Element {
	return face(l, name, st, size, true)
}

// Still 同 Face，只是不晃，给一排里好几头的地方用。
func Still[N naming](l Look, name N, st func() State, size float32) ui.Element {
	return face(l, name, st, size, false)
}

// naming 是名字的两种给法：定死的，或者会跟着变的。变的时候只换名字，头像不重画。
type naming interface{ string | func() string }

func face[N naming](l Look, called N, st func() State, size float32, sways bool) ui.Element {
	name := func() string {
		if fn, ok := any(called).(func() string); ok {
			return fn()
		}
		return any(called).(string)
	}
	el := ui.Box().Style(s.Size(size), s.Shrink(0)).Role(ui.RoleImage).Label(func() string {
		if name() == "" {
			return locales.WhaleNameless()
		}
		return kit.Say(name(), StateName(st()))
	})
	state := ui.NewMemo(st)
	pose := func() avatar.Pose { return portrait(l, state.Get(), int(size)).Pose }
	x := ui.AnimateTo(func() float32 { return float32(pose().X) }, theme.Slide)
	y := ui.AnimateTo(func() float32 { return float32(pose().Y) }, theme.Slide)
	turn := ui.AnimateTo(func() float32 { return float32(pose().Turn) }, theme.Slide)
	pin := ui.AnimateTo(func() float32 {
		if asking(state.Get()) && size >= theme.FaceBig {
			return 1
		}
		return 0
	}, theme.Quick)
	// 画的时候只用 now：小窗口淡出去的那几帧，state 已经跟着它的视图释放了，头像还要接着画。
	now, of := ui.Untrack(state.Get), ui.Untrack(name)
	el.Draw(func(pt *ui.Painter, r ui.Rect) {
		p := portrait(l, now, int(math.Round(float64(r.W*pt.Scale()))))
		at := avatar.Pose{X: float64(x.Peek()), Y: float64(y.Peek()), Turn: float64(turn.Peek())}
		notched(pt, r, pin.Peek(), func() { paint(pt, r, p, at, sways) })
		badge(pt, r, of, pin.Peek())
	})
	ui.Effect(func() {
		now, of = state.Get(), name()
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
		return locales.WhaleStateThinking()
	case Working:
		return locales.WhaleStateWorking()
	case Waiting:
		return locales.WhaleStateWaiting()
	case Blocked:
		return locales.WhaleStateBlocked()
	case Done:
		return locales.WhaleStateDone()
	}
	return ""
}

// Say 同 kit.Say。
func Say(parts ...string) string { return kit.Say(parts...) }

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

// asking 报告这个状态的头像右上角有没有橙圆：在等你，和被卡住要你给它东西，是同一件事。
// 只画在最大的头像上，小头像旁边都有字说清楚。忙完了没有小标，绿的只给核对过的事。
func asking(st State) bool { return st == Waiting || st == Blocked }

// corner 是小标的位置：圆心和半径。放右上，右下是鲸鱼的脸。圆心落在画框右上那段圆弧的正中，
// 画框是圆的就在圆周上 45 度的地方，跟着 avatar.Corner 走。
func corner(r ui.Rect) (x, y, radius float32) {
	radius = min(r.W*theme.BadgeShare, theme.BadgeMax) / 2
	c := r.W * avatar.Corner
	off := c * (1 - math.Sqrt2/2) // 圆弧正中离方框右上角各差多少
	return r.X + r.W - off, r.Y + off, radius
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

func badge(pt *ui.Painter, r ui.Rect, of string, open float32) {
	if open < 0.02 {
		return
	}
	x, y, radius := corner(r)
	radius *= open
	kit.PaintAsk(pt, ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, of)
}
