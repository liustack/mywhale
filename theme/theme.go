// Package theme 是全应用唯一定义颜色、字号、圆角、间距和动效参数的地方。
//
// 颜色分两层：中性色是带一点蓝的墨色，深色模式像深水。有含义的颜色只有四个，
// 一个颜色只说一件事：墨（你的话）、浮标橙（在等你）、苔绿（核对过了）、红（出错了）。
// 强调色跟系统走，只用在选中、焦点、链接和进度上。
package theme

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pair(light, dark string) s.Color { return s.LightDark(s.Hex(light), s.Hex(dark)) }

// 底色，从最里面到最外面。
var (
	Canvas = pair("#ffffff", "#10161b") // 对话的底
	Sheet  = pair("#f3f6f8", "#182027") // 卡片、代码块
	Well   = pair("#e9eef1", "#0b1014") // 卡片里再陷下去的一块
	Panel  = pair("#f1f4f6", "#151c22") // 左栏，拿不到系统材质，或者盖在对话上的时候
	Field  = pair("#ffffff", "#161e25") // 输入框
	Raised = pair("#ffffff", "#212b33") // 浮层
)

// 文字，三级。三级都过得了 4.5 比 1。
var (
	Text      = pair("#13202b", "#e7edf1")
	Secondary = pair("#52606c", "#a3b0ba")
	Tertiary  = pair("#697682", "#85939e")
	OnFill    = pair("#ffffff", "#0c1216")
)

// 线和悬停。
var (
	Line    = s.LightDark(s.RGBA(19, 32, 43, 0.09), s.RGBA(214, 230, 242, 0.10))
	Seam    = s.LightDark(s.RGBA(19, 32, 43, 0.13), s.RGBA(0, 0, 0, 0.55))       // 栏和栏之间
	Rim     = s.LightDark(s.RGBA(19, 32, 43, 0.20), s.RGBA(214, 230, 242, 0.20)) // 输入框的边
	Hover   = s.LightDark(s.RGBA(19, 32, 43, 0.05), s.RGBA(214, 230, 242, 0.07))
	Pressed = s.LightDark(s.RGBA(19, 32, 43, 0.10), s.RGBA(214, 230, 242, 0.12))
	Track   = s.LightDark(s.RGBA(19, 32, 43, 0.20), s.RGBA(214, 230, 242, 0.24)) // 开关关着的时候
	Knob    = s.RGB(255, 255, 255)
	Chosen  = s.LightDark(s.RGBA(19, 32, 43, 0.085), s.RGBA(214, 230, 242, 0.12))
)

// SidebarTint 给系统的侧栏材质上一层我们的墨色。系统自己的深色偏亮偏灰，小字看不清。
var SidebarTint = s.LightDark(s.RGBA(245, 248, 250, 0.45), s.RGBA(16, 24, 31, 0.80))

// GlassInk 给浮着的控件上的玻璃一点墨色，不然深色下是发闷的中灰。
var GlassInk = s.LightDark(s.RGBA(255, 255, 255, 0), s.RGBA(24, 38, 50, 0.62))

// 玻璃的边和影子。浅色底上玻璃自己不显，靠这两样浮起来。
var (
	GlassLine = s.LightDark(s.RGBA(19, 32, 43, 0.10), s.RGBA(214, 230, 242, 0.06))
	Float     = s.BoxShadow{Y: 6, Blur: 20, Spread: -4, Color: s.LightDark(s.RGBA(19, 32, 43, 0.14), s.RGBA(0, 0, 0, 0.45))}
	Scrim     = s.LightDark(s.RGBA(19, 32, 43, 0.18), s.RGBA(0, 0, 0, 0.45)) // 办事的小窗口后面压暗
	Lift      = s.BoxShadow{Y: 16, Blur: 48, Spread: -8, Color: s.LightDark(s.RGBA(19, 32, 43, 0.26), s.RGBA(0, 0, 0, 0.6))}
)

// 有含义的颜色。Wash 是同一个意思的淡底。
var (
	Ink          = pair("#1c3a50", "#2a4a61") // 你的话
	InkSelection = s.RGBA(255, 255, 255, 0.28)
	OnInk        = pair("#ffffff", "#f3f7fa")
	Buoy         = pair("#c2410c", "#ff9152") // 在等你
	BuoyFill     = pair("#e8590c", "#ff8a47")
	BuoyWash     = s.LightDark(s.RGBA(232, 89, 12, 0.10), s.RGBA(255, 138, 71, 0.14))
	Moss         = pair("#1c7350", "#62c79c") // 核对过了
	MossWash     = s.LightDark(s.RGBA(28, 115, 80, 0.10), s.RGBA(98, 199, 156, 0.14))
	Coral        = pair("#bf2c2c", "#ff7b72") // 出错了
	CoralWash    = s.LightDark(s.RGBA(191, 44, 44, 0.09), s.RGBA(255, 123, 114, 0.14))
	Accent       = s.Palette.Accent
	AccentWash   = s.LightDark(s.RGBA(40, 110, 200, 0.08), s.RGBA(110, 170, 240, 0.12)) // 拖着文件经过
	FoundWash    = s.LightDark(s.RGBA(255, 204, 0, 0.40), s.RGBA(255, 214, 10, 0.34))   // 找到的字，和系统一样是黄的
)

// 字号，照系统的文字样式：正文和控件一样大，「信息」里的字也是这么大。
const (
	SizeCaption float32 = 11
	SizeSmall   float32 = 12
	SizeLabel   float32 = 13
	SizeBody    float32 = 13
	SizeTitle   float32 = 15
	SizeHero    float32 = 22
)

// TextSizes 是对话正文能选的几档字号，中间那档 SizeBody 是标准。
// 别的字、装字的行、图标按同样的比例跟着变，边距不变。
var TextSizes = []float32{12, SizeBody, 15, 17, 20}

// Ratio 是这个窗口的字比标准大几倍。
func Ratio() float32 { return ui.Current().Theme().FontSize / SizeBody }

// Pt 是跟着字号走的一个长度：字号本身，或者装着字的一行有多高。
func Pt(v float32) func() float32 { return func() float32 { return v * Ratio() } }

// CodeFont 是代码内容的字体，全应用只在这里定。别的字都用系统的无衬线字体。
const CodeFont = "monospace"

// 文字样式。半粗只给真正的标题。一行里的名字用常规或中等，层级靠颜色和间距，不靠加粗加大：苹方的半粗很重，满屏都是就显得粗笨。
var (
	Caption = s.Of(s.FontSize(Pt(SizeCaption)), s.LineHeight(LabelLeading), s.TextColor(Tertiary))
	Small   = s.Of(s.FontSize(Pt(SizeSmall)), s.LineHeight(LabelLeading), s.TextColor(Secondary))
	Label   = s.Of(s.FontSize(Pt(SizeLabel)), s.LineHeight(LabelLeading), s.TextColor(Text))
	Item    = s.Of(Label, s.FontWeight(s.Medium)) // 列表里的名字、卡片的题目
	Strong  = s.Of(s.FontSize(Pt(SizeLabel)), s.LineHeight(LabelLeading), s.FontWeight(s.Semibold), s.TextColor(Text))
	Body    = s.Of(s.FontSize(Pt(SizeBody)), s.LineHeight(BodyLeading), s.TextColor(Text))
	Title   = s.Of(s.FontSize(Pt(SizeTitle)), s.LineHeight(LabelLeading), s.FontWeight(s.Semibold), s.TextColor(Text))
	Hero    = s.Of(s.FontSize(Pt(SizeHero)), s.LineHeight(LabelLeading), s.FontWeight(s.Semibold), s.TextColor(Text))
	Name    = s.Of(s.FontSize(Pt(SizeLabel)), s.LineHeight(LabelLeading), s.TextColor(Text), Figures) // 文件名、路径、增减的数：是标签，不是代码
	Code    = s.Of(s.Font(CodeFont), s.FontSize(Pt(SizeSmall)), s.TextColor(Text))                    // 代码行、命令行、命令吐出来的字
	Figures = s.FontFeatures("tnum")                                                                  // 数字等宽，变的时候不跳
	OneLine = s.SingleLine(true)
)

// 行高，是字体自身行高的倍数，量的是系统：13 号字的标签一行 16，成段的话用系统的宽松行距，一行 18。
const (
	LabelLeading float32 = 1.045
	BodyLeading  float32 = 1.176
)

// CodeLeading 是代码和差异的行高，也是倍数。
const CodeLeading float32 = 1.5

// 间距，四的倍数，加一个 2 用来贴近。
const (
	Hair float32 = 2
	XS   float32 = 4
	SM   float32 = 8
	MD   float32 = 12
	LG   float32 = 16
	XL   float32 = 24
	XXL  float32 = 32
)

// 圆角。外圈等于内圈加边距，套着的两层才同心。
const (
	RadiusChip    float32 = 5
	RadiusControl float32 = 8
	RadiusRow     float32 = 10
	RadiusCard    float32 = 14
	RadiusBubble  float32 = 18
	RadiusPanel   float32 = 18
	RadiusRound   float32 = 999
)

// EdgeFade 是滚动边缘淡出去的那一段有多长，再往外全实。
const EdgeFade float32 = 20

// 尺寸。
const (
	WindowWidth     float32 = 1240
	WindowHeight    float32 = 820
	WindowMinWidth  float32 = 560
	WindowMinHeight float32 = 420

	// 两边的栏平常多宽，最窄最宽能拖到哪。对话至少留 TalkLeast，窗口放不下就先收右栏，再收左栏。
	SidebarWidth   float32 = 264
	SidebarLeast   float32 = 220
	SidebarMost    float32 = 400
	InspectorWidth float32 = 296
	InspectorLeast float32 = 248
	InspectorMost  float32 = 440
	TalkLeast      float32 = 480
	Grip           float32 = 8   // 栏边上能抓住的一条有多宽
	Nudge          float32 = 10  // 箭头键一次挪多少
	Thread         float32 = 0.5 // 栏和栏之间的线

	BarHeight    float32 = 52  // 工具栏，和红绿灯同一条中线
	Capsule      float32 = 38  // 工具栏正中的胶囊
	Column       float32 = 640 // 对话一行最宽，再宽眼睛找不到下一行
	BubbleShare  float32 = 78  // 你的话最宽占这一栏的百分之几
	RowHeight    float32 = 56
	RowInset     float32 = 10
	TrayRow      float32 = 38
	ToastHeight  float32 = 38
	ComposerOut  float32 = 0 // 输入区比正文栏每边宽出多少
	FindWidth    float32 = 180
	LineSmall    float32 = 18 // 小字一行，也是计数的高度
	SheetSmall   float32 = 320
	JumpWidth    float32 = 560
	JumpHeight   float32 = 380
	Control      float32 = 28
	Tool         float32 = 32 // 工具栏上的按钮
	LineRow      float32 = 34 // 卡片里一行文件、一个输入框
	Composer     float32 = 44
	FaceRow      float32 = 36
	FaceBar      float32 = 28
	FaceSmall    float32 = 24
	FaceInline   float32 = 18
	FacePanel    float32 = 64
	FaceHero     float32 = 88
	SendButton   float32 = 30
	StopSquare   float32 = 10
	ToggleWidth  float32 = 30
	ToggleHeight float32 = 18
	FieldInset   float32 = 6 // 输入框文字离上下边，让一行时正好和按钮居中
	TrayThumb    float32 = 48
	Latest       float32 = 34
	Thumb        float32 = 220 // 图片附件最长的一边
)

func spring(ms int, bounce float64) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Duration: time.Duration(ms) * time.Millisecond, Bounce: bounce}}
}

// 动效。都不回弹。
var (
	Slide = spring(360, 0) // 栏和面板进出
	Quick = spring(220, 0) // 小东西出现、展开
	Press = spring(140, 0) // 按下

	Fade    = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
	Breathe = 2400 * time.Millisecond // 正在进行的标记，一呼一吸
)

// Settle 是东西展开、收起要多久才算停下，比 Slide 宽一点。
const Settle = 600 * time.Millisecond

// SlideStep 是栏滑动时一步几个屏幕像素。对话居中，栏让出两个，它正好挪一个。
const SlideStep float32 = 2

// 收着的栏趁闲着先在暗处画一遍：停下多久算闲，画多久，淡到看不见是几成。
const (
	Idle          = 600 * time.Millisecond
	Beat          = 40 * time.Millisecond
	Faint float32 = 0.001
)

// Dimmed 是窗口在后面时，左栏淡到几成。
const Dimmed float32 = 0.55

// PressScale 是按下时缩到多少。
const PressScale float32 = 0.97

// Apply 让窗口用这套主题，字号是标准的那档。
func Apply(c *ui.Context) { ApplyAt(c, func() float32 { return SizeBody }) }

// ApplyAt 让窗口用这套主题，并跟着系统的强调色、对比度走。body 是对话正文的字号，会变。
func ApplyAt(c *ui.Context, body func() float32) {
	light, dark := *ui.LightTheme(), *ui.DarkTheme()
	for _, t := range []*ui.Theme{&light, &dark} {
		pick := func(col s.Color) s.Color {
			l, d, ok := col.Pair()
			switch {
			case !ok:
				return col
			case t.Dark:
				return d
			}
			return l
		}
		t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = pick(Canvas), pick(Sheet), pick(Hover), pick(Pressed)
		t.Border, t.Text, t.TextMuted = pick(Line), pick(Text), pick(Secondary)
		t.Danger, t.Warning, t.Success = pick(Coral), pick(Buoy), pick(Moss)
		t.Radius = RadiusControl
		t.FocusRingWidth, t.FocusRingOffset = 3, 0
	}
	ui.Effect(func() {
		p := c.Preferences()
		light.FontSize, dark.FontSize = body(), body()
		l, d := light.WithPreferences(p), dark.WithPreferences(p)
		if p.Accent.IsSet() {
			l, d = l.WithAccent(p.Accent), d.WithAccent(p.Accent)
		}
		c.SetThemes(l, d)
	})
}

// Icon 是图标的一档：多大、线多粗。大小按旁边的字定，字越小线越粗，看起来才一样重。
type Icon struct {
	Size   float32
	Weight sfsymbols.Weight
}

// 图标只有这五档。同一档里不混着用粗细。
var (
	IconTool = Icon{17, sfsymbols.Regular} // 工具栏上的按钮，和系统的一样大
	IconBar  = Icon{15, sfsymbols.Medium}  // 卡片标题、一行开头，配 13 号字
	IconNote = Icon{12, sfsymbols.Medium}  // 说明文字旁边，配 11 到 12 号字
	IconTick = Icon{9, sfsymbols.Semibold} // 箭头、叉，只指方向不表意思
	IconHero = Icon{40, sfsymbols.Light}   // 空着的一页
)

// BadgeShare 是头像小标的直径占头像边长的多少。
const BadgeShare float32 = 0.33

// BadgeMax 是小标最大画多大，大头像上不跟着变大。
const BadgeMax float32 = 18
