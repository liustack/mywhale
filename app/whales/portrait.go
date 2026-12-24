package whales

import (
	"hash/fnv"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// Canvas 是头像图层所在画布的边长。
const Canvas float32 = 128

// Portrait 是一张头像：从下往上的一叠图层，都裁在圆角方框里。
// 状态写在 Pose 里：换状态时鲸鱼从现在的姿势游到新的姿势，不是换一张图。
type Portrait struct {
	Top, Bottom s.Color // 背景，上到下
	Pose        Pose
	Layers      []Layer
}

// Pose 是鲸鱼的姿势，画布单位和度数，正的 Turn 是低头。
type Pose struct{ X, Y, Turn float32 }

// Layer 是一个图层。Path 用画布坐标，Swims 的跟着姿势和 Sway 走，不跟的是水和背景。
type Layer struct {
	Path  *ui.Path
	Color s.Color
	Swims bool
	Sway  *Sway
}

// Sway 是正在做事时的轻轻晃动：一个周期里从静止出发再回到静止，任何时候停下都是完整的一张。
type Sway struct {
	Rise, Turn float32
	Period     time.Duration
	Phase      float32 // 0 到 1，几头鲸鱼错开
}

// Portraitist 按名字和状态画头像。同一个名字永远是同一头鲸鱼。
type Portraitist func(name string, st State) Portrait

// poses 是每种状态的姿势。眼睛离水面多远、头朝哪，扫一眼就分得出。
var poses = map[State]Pose{
	Idle:     {},
	Thinking: {X: -4, Y: -3, Turn: -9},
	Working:  {X: 2, Y: 12, Turn: 24},
	Waiting:  {X: -6, Y: -10, Turn: -22},
	Blocked:  {Y: 27, Turn: 3},
	Done:     {Y: -2},
}

// Sketch 是 Portraitist 的临时实现，等头像库合进来就换掉：
// 一个圆身子、一片尾巴、一只眼睛、一道水面。
func Sketch(name string, st State) Portrait {
	h := fnv.New32a()
	h.Write([]byte(name))
	sum := h.Sum32()
	sum ^= sum >> 16 // 中文名字短，低位不够散
	sea := theme.Seas[sum%uint32(len(theme.Seas))]
	if st == Blocked {
		sea = theme.Still
	}
	var sway *Sway
	switch st {
	case Working:
		sway = &Sway{Rise: 5, Turn: 5, Period: theme.Breathe, Phase: float32(sum>>8%100) / 100}
	case Thinking:
		sway = &Sway{Rise: 3, Turn: 3, Period: theme.Breathe * 3 / 2, Phase: float32(sum>>8%100) / 100}
	}
	eye := eyePath
	if st == Done {
		eye = shutPath
	}
	return Portrait{Top: sea.Sky, Bottom: sea.Sky, Pose: poses[st], Layers: []Layer{
		{Path: tailPath, Color: sea.Body, Swims: true, Sway: sway},
		{Path: bodyPath, Color: sea.Body, Swims: true, Sway: sway},
		{Path: eye, Color: sea.Sky, Swims: true, Sway: sway},
		{Path: waterPath, Color: sea.Water},
	}}
}

var (
	bodyPath  = ui.MustParsePath("M19.4 76.2A30.6 30.6 0 0 1 50 45.6C77 45.6 84.2 72.6 104 63.6C102.2 90.6 80.6 105 51.8 105A30.6 30.6 0 0 1 19.4 76.2Z")
	tailPath  = ui.MustParsePath("M104 65.4C89.6 61.8 82.4 49.2 86 36.6C96.8 36.6 103.1 42 104.9 50.1C108.5 42.9 113.9 39.3 122 40.2C123.8 52.8 116.6 63.6 104 65.4Z")
	eyePath   = ui.MustParsePath("M35 70a5 5 0 1 0 10 0a5 5 0 1 0 -10 0Z")
	shutPath  = ui.MustParsePath("M33.8 71.7a7.7 7.7 0 0 1 15.3 0h-4a3.6 3.6 0 0 0 -7.2 0Z")
	waterPath = ui.MustParsePath("M-4 86H132V132H-4Z")
)

// Face 画一头鲸鱼的头像，size 见方。st 变了就换姿势。
func Face(draw Portraitist, name string, st func() State, size float32) ui.Element {
	el := ui.Box().Style(s.Size(size), s.Shrink(0)).Role(ui.RoleImage).Label(func() string { return name + "，" + StateName(st()) })
	p := ui.NewMemoFunc(func() Portrait { return draw(name, st()) }, nil)
	x := ui.AnimateTo(func() float32 { return p.Get().Pose.X }, theme.Slide)
	y := ui.AnimateTo(func() float32 { return p.Get().Pose.Y }, theme.Slide)
	turn := ui.AnimateTo(func() float32 { return p.Get().Pose.Turn }, theme.Slide)
	el.Draw(func(pt *ui.Painter, r ui.Rect) { paint(pt, r, p.Peek(), Pose{x.Peek(), y.Peek(), turn.Peek()}) })
	ui.Effect(func() {
		p.Get()
		x.Get()
		y.Get()
		turn.Get()
		el.Repaint()
	})
	return el
}

// StateName 是状态的说法，给读屏和提示用。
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
		return "做完了"
	}
	return "空闲"
}

func paint(pt *ui.Painter, r ui.Rect, p Portrait, at Pose) {
	k := r.W / Canvas
	now := float64(pt.Now().UnixMilli())
	moving := false
	pt.Clip(r, r.W*theme.FaceCorner, func() {
		pt.FillGradient(r, ui.LinearGradient{From: p.Top, To: p.Bottom, Angle: 180}, 0)
		pt.Transform(ui.Matrix{A: k, D: k, X: r.X, Y: r.Y}, func() {
			for _, l := range p.Layers {
				if !l.Swims {
					pt.FillPath(l.Path, l.Color)
					continue
				}
				pose := at
				if l.Sway != nil && !pt.ReduceMotion() {
					moving = true
					v := float32(math.Sin(2 * math.Pi * (now/float64(l.Sway.Period.Milliseconds()) + float64(l.Sway.Phase))))
					pose.Y -= l.Sway.Rise * v
					pose.Turn += l.Sway.Turn * v
				}
				pt.Transform(ui.Rotation(-pose.Turn).Around(Canvas/2, Canvas*0.6).Then(ui.Translation(pose.X, pose.Y)), func() {
					pt.FillPath(l.Path, l.Color)
				})
			}
		})
	})
	if moving {
		pt.AnimationFrameRate(30)
	}
}
