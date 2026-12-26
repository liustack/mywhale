package avatar

import (
	"fmt"
	"slices"
	"time"
)

// Version 是画法的版本。
type Version int

// V2 是现在的画法。产品发布以后就定死，再改要新增版本。V1 没有人用过，已删。
const V2 Version = 2

// Latest 是最新的画法版本。新建鲸鱼时用它，并把它和名字一起存下来。
const Latest = V2

const (
	// Canvas 是画布边长，画框就是整张画布。
	Canvas = 128
	// Corner 是画框圆角占边长的多少。0.5 就是正圆。头像的形状只在这里定。
	Corner = 0.5
	// Fit 是整头鲸鱼缩到多大。圆框比方框裁掉的多，缩这么多尾巴和背才碰不到圆。
	// 跟着 Corner 改：圆角是 0.29 的方框时是 1。
	Fit = 0.915
)

// fitAround 是鲸鱼各种姿势合起来的正中，缩的时候把它挪到画布中心，四面离圆一样远。
var fitAround = Point{62, 63.5}

// fitted 把画布上的一点按 Fit 收进圆框。
func fitted(q Point) Point {
	const c = Canvas / 2
	return Point{c + (q.X-fitAround.X)*Fit, c + (q.Y-fitAround.Y)*Fit}
}

// Form 是身形。都一样敦实，差别在比例和重心。
type Form string

const (
	Loaf  Form = "loaf"  // 长圆
	Ball  Form = "ball"  // 滚圆
	Block Form = "block" // 方头
	Drop  Form = "drop"  // 头大身子收
	Arch  Form = "arch"  // 弓着背
)

// Sea 是底色，名字取自海边。
type Sea string

const (
	Coast  Sea = "coast"  // 近海
	Kelp   Sea = "kelp"   // 海藻
	Dusk   Sea = "dusk"   // 暮色
	Sand   Sea = "sand"   // 沙洲
	Coral  Sea = "coral"  // 珊瑚
	Ice    Sea = "ice"    // 冰面
	Night  Sea = "night"  // 夜航
	Grape  Sea = "grape"  // 葡萄
	Tundra Sea = "tundra" // 苔原
	Clay   Sea = "clay"   // 陶土
	Bloom  Sea = "bloom"  // 花潮
)

// State 是鲸鱼此刻的状态。它只改姿势、晃动和眼睛，不换长相。
type State string

const (
	Idle     State = "idle"     // 空闲，平着
	Thinking State = "thinking" // 在想，微微抬头，慢慢晃
	Working  State = "working"  // 在干活，低头往下扎，晃得快一点
	Waiting  State = "waiting"  // 在等你，高高抬头
	Blocked  State = "blocked"  // 被卡住，沉下去，底色退掉
	Done     State = "done"     // 做完了，闭眼
)

// AllForms 列出全部身形。
func AllForms() []Form { return []Form{Loaf, Ball, Block, Drop, Arch} }

// AllSeas 列出全部底色。
func AllSeas() []Sea {
	return []Sea{Coast, Bloom, Kelp, Dusk, Sand, Coral, Ice, Night, Grape, Tundra, Clay}
}

// AllStates 列出全部状态。
func AllStates() []State { return []State{Idle, Thinking, Working, Waiting, Blocked, Done} }

// Options 覆盖自动的选择。零值表示全部由名字决定。
type Options struct {
	// Version 不写等于 V2，而且永远等于 V2，不会随升级变成新画法。
	Version Version
	State   State // 不写是 Idle
	// Size 是要画多大，单位是屏幕上的实际像素（二倍屏上 40 点就是 80）。
	// 小尺寸会放大眼睛、去掉细节。不写按大图处理。
	Size int

	Form  Form   // 指定身形
	Sea   Sea    // 指定底色
	Color string // 自己给底色，#RRGGBB，太浅太深会往中间收。写了它就不看 Sea
}

// Traits 是一头鲸鱼的长相，由名字和 Options 决定，和状态、尺寸无关。
type Traits struct {
	Form  Form
	Sea   Sea   // 自己给了颜色时为空
	Tail  int   // 0 是寻常的，1 张得开，2 收拢
	Eye   Eye   // 眼睛
	Spout Spout // 喷水

	length, girth, lean, swing float64 // 连续的小变化，-1 到 1
}

// Eye 是眼睛的样子。
type Eye string

const (
	EyeOpen   Eye = "open"   // 圆的
	EyeSquint Eye = "squint" // 眯着
	EyeSmile  Eye = "smile"  // 弯着
)

// Spout 是头顶的喷水。
type Spout string

const (
	SpoutNone  Spout = "none"
	SpoutFan   Spout = "fan"   // 三片水花
	SpoutDrops Spout = "drops" // 三颗水珠
)

// Pose 是鲸鱼的姿势，画布单位和度数。Turn 正的是逆时针，鲸鱼朝右，所以也就是抬头。
// 绕 Pivot 转，转完再挪。
type Pose struct{ X, Y, Turn float64 }

// Pivot 是鲸鱼转动绕着的点，和鲸鱼一起按 Fit 收过。
var Pivot = fitted(Point{Canvas / 2, Canvas * 0.6})

// Sway 是正在做事时的轻轻晃动，叠在 Pose 上：
// 高度减 Rise 乘 v，角度加 Turn 乘 v，v 是 sin(2π(时间/Period + Phase))。
type Sway struct {
	Rise, Turn float64
	Period     time.Duration
	Phase      float64 // 0 到 1，几头鲸鱼错开
}

// LayerID 说明一层画的是什么。同一个 ID 可以有几层。
type LayerID string

const (
	LayerShadow LayerID = "shadow" // 落影，淡淡两层
	LayerSpout  LayerID = "spout"
	LayerBody   LayerID = "body" // 身体和尾巴，一条轮廓
	LayerBelly  LayerID = "belly"
	LayerEye    LayerID = "eye"
)

// Layer 是一个图层，只有填充。颜色从路径外框的顶到底由 Top 过渡到 Bottom，
// 两个一样就是纯色。Swims 的跟着姿势和 Sway 走，不跟的留在底上不动。
type Layer struct {
	ID          LayerID
	Path        Path
	Top, Bottom Color
	Swims       bool
}

// Portrait 是一张头像：圆框里从下往上的一叠图层。
// 换状态时图层的形状基本不变，变的是 Pose，界面可以让鲸鱼从旧姿势游到新姿势。
type Portrait struct {
	Name    string
	Version Version
	State   State
	Size    int
	Traits  Traits

	Top, Bottom Color // 背景，上到下
	Pose        Pose
	Sway        *Sway // 只有在想和在干活时不为空
	Layers      []Layer
}

// New 为 name 画头像。任何字符串都行，包括空字符串。只有 opts 里有认不得的值才返回错误。
// 名字按原样逐字节参与计算，前后空格不同就是不同的名字。
func New(name string, opts Options) (Portrait, error) {
	if opts.Version == 0 {
		opts.Version = V2
	}
	if opts.State == "" {
		opts.State = Idle
	}
	if err := opts.validate(); err != nil {
		return Portrait{}, err
	}
	return drawV2(name, opts)
}

func (o Options) validate() error {
	if o.Version != V2 {
		return fmt.Errorf("avatar: no version %d", o.Version)
	}
	if o.Size < 0 {
		return fmt.Errorf("avatar: negative size %d", o.Size)
	}
	if !slices.Contains(AllStates(), o.State) {
		return fmt.Errorf("avatar: no state %q", o.State)
	}
	if o.Form != "" && !slices.Contains(AllForms(), o.Form) {
		return fmt.Errorf("avatar: no form %q", o.Form)
	}
	if o.Sea != "" && !slices.Contains(AllSeas(), o.Sea) {
		return fmt.Errorf("avatar: no sea %q", o.Sea)
	}
	return nil
}

// Still 是「减弱动态效果」时用的静态版本，只去掉晃动。
// 状态仍然看得出来，因为它写在姿势里。
func (p Portrait) Still() Portrait {
	p.Sway = nil
	return p
}
