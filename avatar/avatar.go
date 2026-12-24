package avatar

import (
	"fmt"
	"slices"
	"time"
)

// Version 是画法的版本。
type Version int

// V1 是第一版画法，已经定死。改画法要新增版本，不能改它。
const V1 Version = 1

// Latest 是最新的画法版本。新建鲸鱼时用它，并把它和名字一起存下来。
const Latest = V1

// Canvas 是画布边长。所有坐标都在 0 到 Canvas 之间。
const Canvas = 128

// Species 是鲸鱼的造型。
type Species string

const (
	Blue     Species = "blue"     // 蓝鲸，流线型，喉部有褶
	Humpback Species = "humpback" // 座头鲸，长胸鳍
	Sperm    Species = "sperm"    // 抹香鲸，方脑袋
	Beluga   Species = "beluga"   // 白鲸，圆额头
	Narwhal  Species = "narwhal"  // 独角鲸，长牙
	Orca     Species = "orca"     // 虎鲸，高背鳍，眼后有斑
	Bowhead  Species = "bowhead"  // 弓头鲸，大弯嘴
	Calf     Species = "calf"     // 幼鲸，圆滚滚
)

// Pose 是姿态。
type Pose string

const (
	Cruise Pose = "cruise" // 平游
	Curl   Pose = "curl"   // 高高翘起尾巴
	Leap   Pose = "leap"   // 跃起，背拱着
	Dive   Pose = "dive"   // 下潜
	Rise   Pose = "rise"   // 仰头上浮
)

// Pattern 是花纹。
type Pattern string

const (
	Plain    Pattern = "plain"    // 素色
	Spots    Pattern = "spots"    // 背上几个大斑点
	Freckles Pattern = "freckles" // 细碎的小点
	Stripes  Pattern = "stripes"  // 横纹
	Saddle   Pattern = "saddle"   // 背上一大块异色
	Dipped   Pattern = "dipped"   // 尾巴和鳍是另一种颜色
)

// Scenery 是背景。
type Scenery string

const (
	Glow    Scenery = "glow"    // 只有柔光
	Disc    Scenery = "disc"    // 身后一轮太阳或月亮
	Bubbles Scenery = "bubbles" // 气泡
	Waves   Scenery = "waves"   // 海浪
	Rays    Scenery = "rays"    // 水面漏下的光
	Ripples Scenery = "ripples" // 一圈圈涟漪
)

// State 是鲸鱼此刻的状态。
type State string

const (
	Idle     State = "idle"     // 空闲
	Working  State = "working"  // 在干活，喷水
	Thinking State = "thinking" // 在想，头上冒泡
	Waiting  State = "waiting"  // 在等你，看着你，举着问号
	Blocked  State = "blocked"  // 被卡住，头上一朵雨云
	Done     State = "done"     // 做完了，眯眼笑
)

// Frame 是头像的外框。
type Frame string

const (
	FrameSquircle Frame = "squircle" // 曲率连续的圆角方块
	FrameCircle   Frame = "circle"   // 圆
	FrameSquare   Frame = "square"   // 直角方块，由调用方自己裁
)

// AllSpecies 列出全部造型，下面几个同理。
func AllSpecies() []Species {
	return []Species{Blue, Humpback, Sperm, Beluga, Narwhal, Orca, Bowhead, Calf}
}
func AllPoses() []Pose       { return []Pose{Cruise, Curl, Leap, Dive, Rise} }
func AllPatterns() []Pattern { return []Pattern{Plain, Spots, Freckles, Stripes, Saddle, Dipped} }
func AllSceneries() []Scenery {
	return []Scenery{Glow, Disc, Bubbles, Waves, Rays, Ripples}
}
func AllStates() []State { return []State{Idle, Working, Thinking, Waiting, Blocked, Done} }

// Options 覆盖自动的选择。零值表示全部由名字决定。
type Options struct {
	// Version 不写等于 V1，而且永远等于 V1，不会随升级变成新画法。
	Version Version
	State   State // 不写是 Idle
	Frame   Frame // 不写是 FrameSquircle
	// Size 是要画多大，单位是屏幕上的实际像素。小尺寸会自动去掉细节、放大五官。
	// 不写按大图处理。
	Size int

	Species    Species
	Pose       Pose
	Pattern    Pattern
	Scenery    Scenery
	Color      string // 体色，#RRGGBB
	Background string // 背景色，#RRGGBB
}

// Traits 是一头鲸鱼的长相，由名字和 Options 决定，和状态、尺寸无关。
type Traits struct {
	Species Species
	Pose    Pose
	Pattern Pattern
	Scenery Scenery
	jitter  jitter
}

// Colors 是一头鲸鱼的主要颜色。
type Colors struct{ Background, Body, Belly, Accent, Ink Color }

// PartID 是部件的名字，同一张头像里不重复。
type PartID string

const (
	PartBackground PartID = "background"
	PartWhale      PartID = "whale" // 整头鲸鱼，下面几个是它的子部件
	PartTail       PartID = "tail"
	PartBody       PartID = "body"
	PartFlipper    PartID = "flipper"
	PartFace       PartID = "face"
	PartEye        PartID = "eye"
	PartWater      PartID = "water"  // 前景的浪
	PartStatus     PartID = "status" // 状态标记：水柱、气泡、雨云
	PartMark       PartID = "mark"   // 状态标记里会单独动的那一块
)

// Part 是一个部件。先画 Shapes，再依次画 Children。
type Part struct {
	ID       PartID
	Pivot    Point // 旋转和缩放绕着的点
	Shapes   []Shape
	Children []Part
}

// Shape 是一笔：先填充再描边。
type Shape struct {
	Path   Path
	Fill   *Paint // nil 表示不填
	Stroke *Stroke
	Clip   Path // 不为空时，只画落在它里面的部分
}

// Paint 是颜色或渐变。Gradient 不为 nil 时用渐变。
type Paint struct {
	Color    Color
	Gradient *Gradient
}

// Gradient 是渐变，坐标都是画布上的绝对位置。
// Radius 大于 0 是以 From 为圆心的径向渐变，否则是从 From 到 To 的线性渐变。
// 线性渐变都是竖直的，方便只认「外框百分比」的绘图接口换算。
type Gradient struct {
	From, To Point
	Radius   float64
	Stops    []Stop
}

// Stop 是渐变上的一个颜色，At 从 0 到 1。
type Stop struct {
	At    float64
	Color Color
}

// Stroke 是描边，两端和拐角都是圆的。
type Stroke struct {
	Color Color
	Width float64
}

// Property 是动效改变的属性。
type Property string

const (
	MoveX   Property = "move-x"  // 横移，画布单位
	MoveY   Property = "move-y"  // 竖移，画布单位
	Rotate  Property = "rotate"  // 绕 Pivot 转，角度，顺时针为正
	Scale   Property = "scale"   // 绕 Pivot 缩放，倍数
	ScaleY  Property = "scale-y" // 绕 Pivot 只缩放高度，倍数
	Opacity Property = "opacity" // 不透明度
)

// Rest 是这个属性静止时的值。
func (p Property) Rest() float64 {
	if p == Scale || p == ScaleY || p == Opacity {
		return 1
	}
	return 0
}

// Keyframe 是一个周期里某一刻的值，At 从 0 到 1。两帧之间用缓入缓出过渡。
type Keyframe struct{ At, Value float64 }

// Motion 描述一个部件怎么动。每个动效都从静止姿态出发，回到静止姿态，
// 所以任何时候停下都是一张完整的头像。
type Motion struct {
	Part      PartID
	Property  Property
	Keyframes []Keyframe
	Period    time.Duration
	Delay     time.Duration // 每头鲸鱼不同，避免一列头像同时动
	Once      bool          // 只播一遍，否则一直循环
}

// Avatar 是一张头像的完整描述，照着 Parts 从前往后画就行。
type Avatar struct {
	Name    string
	Version Version
	Traits  Traits
	Colors  Colors
	State   State
	Size    int
	Frame   Path // 外框，全部内容都裁在它里面
	Parts   []Part
	Motions []Motion
}

// New 为 name 生成头像。任何字符串都行，包括空字符串。只有 opts 里有认不得的值才返回错误。
// 名字按原样逐字节参与计算，前后空格不同就是不同的名字。
func New(name string, opts Options) (Avatar, error) {
	if opts.Version == 0 {
		opts.Version = V1
	}
	if opts.State == "" {
		opts.State = Idle
	}
	if opts.Frame == "" {
		opts.Frame = FrameSquircle
	}
	if err := opts.validate(); err != nil {
		return Avatar{}, err
	}
	return drawV1(name, opts)
}

func (o Options) validate() error {
	if o.Version != V1 {
		return fmt.Errorf("avatar: 没有版本 %d", o.Version)
	}
	if o.Size < 0 {
		return fmt.Errorf("avatar: 尺寸不能是负数，收到 %d", o.Size)
	}
	if !slices.Contains([]Frame{FrameSquircle, FrameCircle, FrameSquare}, o.Frame) {
		return fmt.Errorf("avatar: 没有外框 %q", o.Frame)
	}
	if !slices.Contains(AllStates(), o.State) {
		return fmt.Errorf("avatar: 没有状态 %q", o.State)
	}
	if o.Species != "" && !slices.Contains(AllSpecies(), o.Species) {
		return fmt.Errorf("avatar: 没有造型 %q", o.Species)
	}
	if o.Pose != "" && !slices.Contains(AllPoses(), o.Pose) {
		return fmt.Errorf("avatar: 没有姿态 %q", o.Pose)
	}
	if o.Pattern != "" && !slices.Contains(AllPatterns(), o.Pattern) {
		return fmt.Errorf("avatar: 没有花纹 %q", o.Pattern)
	}
	if o.Scenery != "" && !slices.Contains(AllSceneries(), o.Scenery) {
		return fmt.Errorf("avatar: 没有背景 %q", o.Scenery)
	}
	return nil
}

// Still 是「减弱动态效果」时用的静态版本：画面不变，去掉全部动效。
// 状态仍然看得出来，因为它写在造型里，不靠动。
func (a Avatar) Still() Avatar {
	a.Motions = nil
	return a
}
