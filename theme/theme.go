// Package theme 是全应用唯一定义颜色、字号、圆角、间距和动效参数的地方。
//
// 底色、线、文字都是系统的中性色，不带自己的色调，和菜单、文件选择窗、侧栏材质摆在一起是一家。
// 有含义的颜色只有四个，一个颜色只说一件事：强调色（你可以动，或你选中了）、橙（在等你）、
// 绿（核对过了）、红（没做成，或会没掉）。鲸鱼头像是界面里唯一的彩色画面。
package theme

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pair(light, dark string) s.Color { return s.LightDark(s.Hex(light), s.Hex(dark)) }

// ink 是半透明的黑或白，铺在什么底上都压得住：浅色里黑占几成，深色里白占几成。
func ink(light, dark float32) s.Color {
	return s.LightDark(s.RGBA(0, 0, 0, light), s.RGBA(255, 255, 255, dark))
}

// 底色，最多叠两层：纸面，纸面上的一组。
var (
	Canvas  = pair("#ffffff", "#1e1e1e") // 对话的底，textBackgroundColor
	Sidebar = pair("#ededed", "#282828") // 左栏。系统的侧栏垫的是窗口自己的底，不透桌面，量出来就是这两个数
	Well    = pair("#ffffff", "#171717") // 打字的地方，深色里比纸面陷下去一点
	// ComposerFill 是对话底下输入区那条药丸的底。它没有边，浅色里不能和纸面一样白，深色和 Well 一样陷下去一点。
	ComposerFill = s.HighContrast(pair("#f0f0f0", "#171717"), pair("#dcdcdc", "#000000"))
	Group        = pair("#f7f7f7", "#252525") // 组、卡片、代码块，系统分组表单的那种底
	// Inset 是卡片里另一种内容的那一块：差异、命令、原文、做法。浅色比卡片亮一档，深色陷下去一档，层数不多出来。
	Inset  = pair("#ffffff", "#1c1c1c")
	Raised = pair("#ffffff", "#2a2a2a") // 浮层
)

// SidebarBehind 是窗口退到后面时左栏的底。
var SidebarBehind = pair("#f2f2f2", "#282828")

// 文字三档。Tertiary 不写字，只给箭头和不能点的图标。系统设了增强对比度，淡的换成深一档的。
var (
	Label     = ink(0.85, 0.85)
	Secondary = s.HighContrast(ink(0.56, 0.55), ink(0.70, 0.70)) // 系统浅色是 50%，在白底上过不了 4.5
	Tertiary  = s.HighContrast(ink(0.26, 0.25), ink(0.50, 0.50))
)

// 控件的底和线。
var (
	Fill  = s.HighContrast(ink(0.08, 0.08), ink(0.14, 0.16))   // 按钮，你的话
	Held  = s.HighContrast(ink(0.165, 0.165), ink(0.24, 0.26)) // 按着的时候，比 Fill 深一档
	Hover = s.HighContrast(ink(0.05, 0.05), ink(0.10, 0.12))
	// Token 是对话里别的鲸鱼的头像加名字那一小块的底，照「邮件」里发件人的名字：指针在它上面、概览开着时才有。
	// 它常落在一整行能点的上面，那一行悬停是 Hover，它比那一行深一档才分得开。按着是 TokenHeld。
	Token     = Fill
	TokenHeld = Held
	Separator = s.HighContrast(ink(0.10, 0.12), ink(0.25, 0.25))
	Track     = s.HighContrast(ink(0.10, 0.10), ink(0.24, 0.26))   // 关着的开关
	Rested    = ink(0.12, 0.12)                                    // 窗口退到后面时，分段里选中的一段，叠在 Fill 上
	Flat      = s.LightDark(s.RGBA(0, 0, 0, 0.055), s.Transparent) // 窗口退到后面时，垫在玻璃按钮里。深色的玻璃本来就是那个灰
	Knob      = s.RGB(255, 255, 255)
)

// 强调色和跟着它走的几样。在等你、核对过、出了错的颜色在 marks.go。
var (
	Accent   = s.Palette.Accent
	OnAccent = s.Palette.AccentText
	Chosen   = s.Palette.AccentPressed                                            // 列表里选中的一行，窗口退到后面时变灰
	Link     = pair("#0068da", "#419cff")                                         // 跟在一句话后面的文字按钮
	Pushed   = s.Palette.AccentHover                                              // 强调色按钮按着的时候，浅色变深，深色变亮
	Halo     = s.Palette.Focus                                                    // 键盘在哪，外面那一圈
	Dropping = s.Palette.Accent.Alpha(0.08)                                       // 拖着文件经过
	Found    = s.LightDark(s.RGBA(255, 204, 0, 0.40), s.RGBA(255, 214, 10, 0.34)) // 找到的字，和系统一样是黄的
)

// 浮起来的东西的影子，和小窗口后面压暗的那一层。
var (
	Float = s.BoxShadow{Y: 3, Blur: 12, Color: s.LightDark(s.RGBA(0, 0, 0, 0.12), s.RGBA(0, 0, 0, 0.40))}
	Lift  = s.BoxShadow{Y: 16, Blur: 48, Spread: -8, Color: s.LightDark(s.RGBA(0, 0, 0, 0.26), s.RGBA(0, 0, 0, 0.6))}
	Scrim = s.LightDark(s.RGBA(0, 0, 0, 0.16), s.RGBA(0, 0, 0, 0.42))
)

// Under 是开关旋钮的影子，两层：贴着旋钮的一圈，和很淡很宽的一圈。
var Under = [2]s.BoxShadow{{Y: 1, Blur: 4, Color: s.RGBA(0, 0, 0, 0.10)}, {Y: 3, Blur: 20, Color: s.RGBA(0, 0, 0, 0.095)}}

// 字号，照系统的文字样式。
const (
	SizeNote  float32 = 11
	SizeCode  float32 = 12
	SizeBody  float32 = 13
	SizeTitle float32 = 22
)

// TextSizes 是能选的几档字号，中间那档 SizeBody 是标准。
// 别的字、装字的行、图标按同样的比例跟着变，边距不变。
var TextSizes = []float32{12, SizeBody, 15, 17, 20}

// Ratio 是这个窗口的字比标准大几倍。
func Ratio() float32 { return ui.Current().Theme().FontSize / SizeBody }

// Pt 是跟着字号走的一个长度：字号本身，或者装着字的一行有多高。
func Pt(v float32) func() float32 { return func() float32 { return v * Ratio() } }

// CodeFont 是代码内容的字体，全应用只在这里定。别的字都用系统的无衬线字体。
const CodeFont = "monospace"

// 文字只有这六种，加上一页的名字 PageTitle。层级先靠颜色，再靠字重，最后才靠字号。
var (
	Title    = s.Of(s.FontSize(Pt(SizeTitle)), s.LineHeight(leadTitle), s.FontWeight(s.Bold), s.TextColor(Label))      // 整页只说一件事时
	Headline = s.Of(s.FontSize(Pt(SizeBody)), s.LineHeight(leadLine), s.FontWeight(s.Semibold), s.TextColor(Label))    // 名字、卡片和组的标题
	Body     = s.Of(s.FontSize(Pt(SizeBody)), s.LineHeight(leadLine), s.FontWeight(s.Regular), s.TextColor(Label))     // 其他一切
	Note     = s.Of(s.FontSize(Pt(SizeNote)), s.LineHeight(leadNote), s.FontWeight(s.Regular), s.TextColor(Secondary)) // 第二行、时间、花费、提示
	Section  = s.Of(Note, s.FontWeight(s.Semibold))                                                                    // 左栏和右栏里分组的标题，比内容小一号、淡一档
	Code     = s.Of(s.Font(CodeFont), s.FontSize(Pt(SizeCode)), s.LineHeight(leadCode), s.TextColor(Label))            // 代码、命令、差异
)

// 叠在文字样式上的几样。
var (
	Passage = s.LineHeight(LeadPassage) // 成段的话，行距放宽
	Figures = s.FontFeatures("tnum")    // 数字等宽，会变的和上下对齐的地方才用
	OneLine = s.SingleLine(true)
)

// 行高，是字体自身行高的倍数。量的是系统：11 号 14，13 号 16，22 号 26。
// 成段的话 13 号一行 20，代码 12 号一行 18。
const (
	leadNote    float32 = 1.08
	leadLine    float32 = 1.045
	leadTitle   float32 = 1.003
	leadCode    float32 = 1.274
	LeadPassage float32 = 1.306
	LeadDiff    float32 = 1.5 // 差异视图按字号的倍数算，也是一行 18
)

// 间距，只有六档。PanelInset 是右栏的组离边，唯一的例外。
const (
	Hair       float32 = 2  // 一行里上下两排字之间
	XS         float32 = 4  // 图标贴着字，输入区的按钮离边
	SM         float32 = 8  // 并排的控件，标题到它的组，一句话到它带出来的卡片
	MD         float32 = 12 // 组和卡片的内边距，同一边的两条消息
	LG         float32 = 20 // 组和组，换人说话，正文栏离两边
	XL         float32 = 32 // 页面级的空
	PanelInset float32 = 16
)

// 圆角，只有六档。
const (
	RadiusSmall   float32 = 5   // 20 高的按钮
	RadiusControl float32 = 6   // 24 高的按钮、输入框、行内代码
	RadiusRow     float32 = 8   // 列表里选中的一行
	RadiusCard    float32 = 12  // 组、卡片、代码块、图片
	RadiusPanel   float32 = 16  // 气泡、小窗口、搜索面板
	RadiusRound   float32 = 999 // 28 和 36 高的按钮、圆按钮、胶囊、输入区、徽标
)

// EdgeFade 是滚动边缘淡出去的那一段有多长，再往外全实。
const EdgeFade float32 = 16

// ScrollerLane 是右边留给滚动条的那一道：指针停在上面、滑块长粗时整条轨道的宽。淡出不画进这一道。
var ScrollerLane = func() float32 {
	bar := ui.MacScrollbar(false)
	return bar.TrackWidth + bar.HoverWidth - bar.ThumbWidth
}()

// 尺寸。
const (
	WindowWidth     float32 = 1240
	WindowHeight    float32 = 820
	WindowMinWidth  float32 = 560
	WindowMinHeight float32 = 420
	SettingsWidth   float32 = 480 // 高跟着那一页走

	// 两边的栏平常多宽，最窄最宽能拖到哪。对话至少留 TalkLeast，窗口放不下就先收左栏，再收右栏。
	SidebarWidth   float32 = 264
	SidebarLeast   float32 = 220
	SidebarMost    float32 = 400
	InspectorWidth float32 = 296
	InspectorLeast float32 = 270
	InspectorMost  float32 = 440
	TalkLeast      float32 = 480
	Grip           float32 = 8  // 栏边上能抓住的一条有多宽
	Nudge          float32 = 10 // 箭头键一次挪多少

	Line     float32 = 1   // 栏和栏、行和行之间的线
	Hairline float32 = 0.5 // 图片、浮层、玻璃的边

	BarHeight   float32 = 52  // 工具栏，和红绿灯同一条中线
	Capsule     float32 = 36  // 工具栏正中的胶囊
	CapsuleIn   float32 = 6   // 胶囊里的头像四周留多少，方角才和圆弧同心
	Tool        float32 = 36  // 工具栏上的按钮
	FindBar     float32 = 38  // 工具栏底下的查找条
	Column      float32 = 640 // 卡片和输入区最宽
	Prose       float32 = 560 // 字最宽，再宽眼睛找不到下一行
	BubbleShare float32 = 78  // 你的话最宽占这一栏的百分之几
	WhereShare  float32 = 50  // 卡片标题右边「在哪个文件夹」最宽占这一行的百分之几
	WordShare   float32 = 60  // 定了以后那一行里，你的回答最宽占百分之几
	SheetShare  float32 = 94  // 查找条最宽占那一块的百分之几
	RowInset    float32 = 6   // 一行上下留多少：组里的行、气泡、多行的框。常规的控件 24 高，加两边正好是一行 36
	ChipWidth   float32 = 300 // 随话带的文件最宽
	CardPicture float32 = 280 // 卡片里的一张图最高

	// 左栏：选中框离边 SidebarInset，里头再让 SidebarInset - Hair*2。
	SidebarInset float32 = 10
	SidebarLead  float32 = 16 // 头像从哪起
	WhaleRow     float32 = 52
	TrayRow      float32 = 32
	// 左栏上面几行（新目标、搜索、「需要你的」）的图标格子，图标在里面居中，离字 SM。
	// 照 Mail、访达左栏的样子：图标格子十几到二十，离字八上下。没在本机量，是估的。
	SideGlyph float32 = 20

	// 卡片和组里的行。图标占 LeadBox 居中，字从 Lead 起。
	RowHead     float32 = 44
	Row         float32 = 36
	SectionRow  float32 = 14 // 分组标题那一行
	RowTall     float32 = 52
	LeadBox     float32 = 22
	CheckBox    float32 = 16 // 勾选框和单选圆点的边长
	CheckCorner float32 = 5  // 勾选框的角
	RadioDot    float32 = 5  // 单选圆点里头那一点
	Lead        float32 = MD + LeadBox + SM
	// 对话里不装框、说发生了一件事的一行（提醒、记住了）：图标占 EventGlyph 居中，离字 SM，
	// 几种图标宽窄不一，字还是从同一条线起。照铃铛和勾那么宽，字和收成一行的卡片差不多从一处起，
	// 宽一点的（记忆那颗）两边匀着出去一点。
	EventGlyph float32 = 15

	// 控件的三档，照系统的 large、regular、small 量的。圆角各是 RadiusRound、RadiusControl、RadiusSmall，
	// 小号的字是 Note，另外两档是 Body。
	HeightLarge   float32 = 28 // 小窗口底下那一排，搜索框，输入区里的圆按钮
	HeightRegular float32 = 24 // 平常的按钮，分段，和它们排在一行的东西
	HeightSmall   float32 = 20 // 一行里顺手的小操作
	InsetLarge    float32 = 14 // 按钮里的字离左右的边
	InsetRegular  float32 = 12
	InsetSmall    float32 = 10

	SegmentInset float32 = 12                                    // 分段里的字离这一段的边
	SegmentRule  float32 = 5                                     // 分段之间的竖线离上下边
	Composer     float32 = 44                                    // 输入区一行字时的高，和卡片标题行一样
	ComposerPad  float32 = SM                                    // 输入区里的按钮离边
	ComposerText float32 = Lead - ComposerPad - HeightLarge - XS // 光标前面再让多少，字和卡片标题在一条线上
	StopSquare   float32 = 10
	Ring         float32 = 16 // 进度圈
	ToggleWidth  float32 = 36
	ToggleHeight float32 = 16
	ToggleKnob   float32 = 21 // 开关上那颗药丸有多宽
	Toast        float32 = 36

	FaceRow   float32 = 36
	FaceSmall float32 = 24 // 胶囊、来源行、搜索
	FaceText  float32 = 18 // 句子里
	FaceBig   float32 = 64 // 新建和空页

	// 点别的鲸鱼的头像弹出来的概览：多宽，指着头像的那个箭头多宽多高。照「邮件」点发件人那张估的，没在本机量。
	PeekWidth   float32 = 280
	PeekArrow   float32 = 18
	PeekArrowUp float32 = 8
	PeekThreads         = 3 // 概览里最多列几条在跑的支线
	// 那一小块的内边距和圆角（胶囊），名字后面那个小箭头的格子多宽。指针不在上面时箭头不画，格子照留，名字后面的字不挪。
	TokenPadX    float32 = 4
	TokenPadY    float32 = 1
	TokenRadius          = RadiusRound
	TokenChevron float32 = 10
	// 回复卡上那头的回答先露几行，多的点「展开」。
	ReplyLines = 3

	SheetWidth  float32 = 360
	JumpWidth   float32 = 560
	JumpRow     float32 = 36
	JumpRows            = 10  // 搜索面板最多露出几行
	FindWidth   float32 = 432 // 查找条里的搜索框最宽
	FieldWidth  float32 = 180
	NotesWidth  float32 = 420 // 更新说明那张，英文的三颗按钮排得下
	NotesHeight float32 = 220 // 更新说明最高到哪，再长就滚
	TrayThumb   float32 = 48
	PointThumb  float32 = 32   // 输入框上面圈的那一块的小图
	PointNumber float32 = 18   // 指着的一处的号码
	PointLook   float32 = 88   // 对话里圈的那一块最多多高，宽是它的两倍
	PointEdge   float32 = 2    // 圈的那一道边
	PointTint   float32 = 0.08 // 圈里面垫的强调色，和拖着文件经过时一样淡
	PointLines          = 3    // 对话里指着的一段最多露出几行
	PointTip            = 400  // 悬停时最多念出那一段的几个字
)

func spring(ms int, bounce float64) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Duration: time.Duration(ms) * time.Millisecond, Bounce: bounce}}
}

// 动效。都不回弹。
var (
	Slide = spring(360, 0) // 栏和面板进出，列表换位置，卡片收成一行
	Quick = spring(220, 0) // 小东西出现、展开、互换
	Press = spring(140, 0) // 按下玻璃胶囊

	Sheet = spring(220, 0)    // 小窗口落下来
	Flip  = spring(420, 0.18) // 开关拨过去。系统的也过头百分之一，不到一个像素，看不出回弹
	Glow  = spring(280, 0)    // 输入框聚焦时边变色

	Fade = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
)

// Lit 是左栏里刚建好的那一行亮着多久，Dawn 是它暗下去的样子：慢慢退，不晃。
const Lit = 1200 * time.Millisecond

var Dawn = spring(900, 0)

// SheetAway 是小窗口收回去要多久。收走时没人等它，匀着走，不像弹簧那样一下就没了大半。
const SheetAway = 260 * time.Millisecond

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

// Dimmed 是按着的文字按钮、正要离开的一行淡到几成。
const Dimmed float32 = 0.55

// Behind 是窗口退到后面时，工具栏淡到几成。量的是系统的工具栏。
const Behind float32 = 0.36

// PressScale 是按下玻璃胶囊时缩到多少，也是小窗口出现时从多大长起。
const PressScale float32 = 0.97

// Apply 让窗口用这套主题，字号是标准的那档。
func Apply(c *ui.Context) { ApplyAt(c, func() float32 { return SizeBody }) }

// resting 是窗口退到后面时，强调色换成的灰。系统的选中行就是这个灰。
var resting = pair("#dcdcdc", "#464646")

// 悬停提示，照系统的：等一会儿才出来，浅底小字，在鼠标底下，左边和鼠标对齐。
const (
	TipWait           = 1500 * time.Millisecond
	TipSoon           = 500 * time.Millisecond // 名字只写在提示里的（画廊底下那排缩略图）等这么久：够分出是停下来看，还是路过
	TipWarm           = 500 * time.Millisecond // 刚看过一个，这么久以内看下一个不用再等
	TipBelow  float32 = 18
	TipPadX   float32 = 6
	TipPadY   float32 = 2.5
	TipLine   float32 = 1.4 // 一行 21 高
	TipCorner float32 = 6
)

var (
	tipGround = pair("#e6e6e6", "#4d4f4f")
	tipInk    = pair("#4d4d4d", "#efefef")
	tipShadow = s.BoxShadow{Y: 2, Blur: 6, Color: s.RGBA(0, 0, 0, 0.2)}
)

// Tip 是悬停提示的样子。自己画提示的地方也用它。
func Tip() s.Attr {
	return s.Of(s.FontSize(SizeNote), s.LineHeight(TipLine), s.Padding(TipPadY, TipPadX), s.Radius(TipCorner), s.Background(tipGround), s.TextColor(tipInk),
		s.BorderWidth(Hairline), s.BorderColor(Separator), s.Shadow(tipShadow))
}

// tips 让这个窗口里所有的悬停提示长得、放得和系统一样。字号不跟着正文变，系统的也不变。
func tips(c *ui.Context) {
	c.SetTooltipStyle(Tip())
	c.SetTooltipAtPointer(ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: TipBelow})
}

// disabled 是按不了的控件上的字。系统按不了的按钮，字在屏幕上量出来是 #b6b6b6 和 #5f5f5f，
// 框架还要把整颗按钮再淡一半，这里是淡之前的。
var disabled = pair("#6d6d6d", "#a0a0a0")

// ApplyAt 让窗口用这套主题，并跟着系统的强调色、对比度走。body 是对话正文的字号，会变。
func ApplyAt(c *ui.Context, body func() float32) {
	light, dark := *ui.LightTheme(), *ui.DarkTheme()
	for _, t := range []*ui.Theme{&light, &dark} {
		pick := func(col s.Color) s.Color { return side(col, t.Dark) }
		t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = pick(Canvas), pick(Group), pick(Hover), pick(Held)
		t.Border, t.Text, t.TextMuted = pick(Separator), pick(Label), pick(Secondary)
		t.Danger, t.Warning, t.Success = pick(BadInk), pick(Waiting), pick(GoodInk)
		t.InactiveAccent = pick(resting)
		t.DisabledText = pick(disabled)
		t.Radius = RadiusControl
		t.FocusRingWidth, t.FocusRingOffset = FocusWidth, 0
		t.Caret, t.SelectionFillsLines = ui.MacCaret(), true
		t.ScrollbarStyle = ui.MacScrollbar(t.Dark)
		t.TooltipDelay, t.TooltipWarm = TipWait, TipWarm
	}
	tips(c)
	active := c.WindowActive()
	ui.Effect(func() {
		p := c.Preferences()
		light.FontSize, dark.FontSize = body(), body()
		l, d := light.WithPreferences(p), dark.WithPreferences(p)
		for _, t := range []*ui.Theme{l, d} {
			if p.Accent.IsSet() {
				*t = *t.WithAccent(p.Accent)
			}
			t.AccentPressed, t.AccentHover = selected(t.Accent, t.Dark), pushed(t.Accent, t.Dark)
			t.Focus, t.Selection = halo(t.Accent, t.Dark), marked(t.Accent, t.Dark)
			if p.HighContrast {
				t.Focus.A = 255
			}
			if !active.Get() { // 底变灰了，写在上面的字跟着换回来
				t.AccentText = t.Text
			}
		}
		c.SetThemes(l, d)
	})
}

func side(col s.Color, dark bool) s.Color {
	l, d, ok := col.Pair()
	switch {
	case !ok:
		return col
	case dark:
		return d
	}
	return l
}

// selected 是强调色做选中行的底，比强调色深一档，白字才清楚。系统默认的蓝有现成的数，
// 量的是 selectedContentBackgroundColor，别的强调色按同样的比例加深。
func selected(accent s.Color, dark bool) s.Color {
	black, by := s.RGB(0, 0, 0), float32(0.12)
	if dark {
		by = 0.18
	}
	if accent == systemBlue {
		return side(pair("#0064e1", "#0059d1"), dark)
	}
	return accent.Mix(black, by)
}

// systemBlue 是没改过强调色时的那个蓝。
var systemBlue = s.Hex("#007aff")

// pushed 是强调色按钮按下去的底：浅色里深一点，深色里亮一点。蓝的是量的，别的按一样的比例。
func pushed(accent s.Color, dark bool) s.Color {
	if !dark {
		return accent.Mix(s.RGB(0, 0, 0), 0.1)
	}
	if accent == systemBlue {
		return s.Hex("#2d87ff")
	}
	return accent.Mix(s.RGB(255, 255, 255), 0.14)
}

// halo 是聚焦的那一圈，半透明。蓝的是量的，对着 keyboardFocusIndicatorColor。
func halo(accent s.Color, dark bool) s.Color {
	if accent == systemBlue {
		return side(s.LightDark(s.RGBA(27, 105, 249, 0.5), s.RGBA(44, 170, 255, 0.5)), dark)
	}
	return accent.Alpha(0.5)
}

// marked 是选中的字的底，照 selectedTextBackgroundColor 混的，每种强调色都只差一级以内。
func marked(accent s.Color, dark bool) s.Color {
	under := s.RGB(255, 255, 255)
	if dark {
		under = s.RGB(90, 90, 90)
	}
	return accent.Mix(under, 0.7)
}

// BadgeShare 是头像小标的直径占头像边长的多少，BadgeMax 是最大画多大。
const (
	BadgeShare float32 = 0.33
	BadgeMax   float32 = 18
)

// 按住开关时旋钮鼓成一片镜片。数是 NSSwitch 按住时量的：旋钮从 21x13 长到 35x22，
// 透出来的轨道四边各缩进去 2。
const (
	LensWider  float32 = 14
	LensTaller float32 = 9
	LensShrink float32 = 2
)

// LensRim 是镜片的边，LensShade 是透过镜片看见的轨道深了多少。
var (
	LensRim   = s.LightDark(s.RGBA(0, 0, 0, 0.32), s.RGBA(0, 0, 0, 0.6))
	LensShade = s.LightDark(s.RGBA(0, 0, 0, 0.08), s.RGBA(255, 255, 255, 0.04))
)

// 右栏推进来的一页。
const (
	AreaMiddle float32 = 92 // 四行字，写例行任务的说明用
)

// 填表的小窗口和里面的格子。
const (
	EditorWidth float32 = 560 // 填连接器的小窗口
	FormLabel   float32 = 76  // 小窗口里每一格前面的名字
	AreaShort   float32 = 52  // 两行字
	SecretName  float32 = 148 // 密钥那几格里，名称占多宽
	TidyHeight  float32 = 420 // 整理记录最高到哪，再长就滚
	BackHeight  float32 = 300 // 放回原样的单子最高到哪，再长就滚
)

// 小鲸对话底下那些目标卡片最高到哪：露三张，再多就在里面滚，对话总还露得出来。
// 点开一张浮在上面的那一块最高到哪，要你定的那张卡片放得下。都跟着字号走。
const (
	DigestFolded float32 = 3*Row + 3*SM
	DigestOpen   float32 = 320
)

// 文件那一页的输入框上面，问过的那头回的和要你定的最高到哪，再多就在里面滚，文件总还露得出来。跟着字号走。
const AnswerUnder float32 = 280

// 技能窗口：一列居中，照系统设置的一页，点一行推进来它那一页。那一列最宽 SkillsColumn，跟着字号走，
// 窗口再宽两边留白。平常的窗口放得下五六个技能和底下那一行，不用滚。最窄时那一列还有 380，
// 说明两行、行尾一颗「再试一次」放得下。
const (
	SkillsWidth  float32 = 560
	SkillsHeight float32 = 640
	SkillsLeast  float32 = 420 // 最窄
	SkillsShort  float32 = 360 // 最矮
	SkillsColumn float32 = 480
)

// 连接器的窗口：左边一列，右边是选中的那一个。能拉大，最小还放得下填表的小窗口。
const (
	LibraryWidth  float32 = 760
	LibraryHeight float32 = 560
	LibraryLeast  float32 = 640 // 最窄
	LibraryShort  float32 = 420 // 最矮
	LibrarySide   float32 = 240
)

// Shrunk 是办完的一件收起来、底下的顶上来要多久，和 Slide 一样长。
const Shrunk = 360 * time.Millisecond

// PageTitle 是一页的标题：技能和连接器窗口里的一个，右栏里推进来的一页，技能窗口自己的名字。系统带工具栏的窗口，标题就是 15 号半粗，高 19。
var PageTitle = s.Of(s.FontSize(Pt(SizePage)), s.LineHeight(leadPage), s.FontWeight(s.Semibold), s.TextColor(Label))

const (
	SizePage float32 = 15
	PageLine float32 = 19 // 一行 PageTitle 有多高
	leadPage float32 = 1.075
)

// CapsuleLine 是胶囊里名字后面那句最宽到哪，再长就截断，不让一句话把胶囊撑成一条。
const CapsuleLine float32 = 220

// SettingsWide 是正文 text 号时设置窗口多宽，一行放得下的字和标准大小时一样多。用户拉不动它。
func SettingsWide(text float32) float32 { return SettingsWidth * text / SizeBody }

// FocusWidth 是焦点环有多宽。
const FocusWidth float32 = 3

// FieldFocusWidth 是输入框聚焦时那条强调色的边有多宽：1 宽太细（用户 12-29 说），系统那圈 3 宽又太粗（12-27 说）。
const FieldFocusWidth float32 = 2

// Parked 是列表里选中的一行的灰底：左栏一直用它，连接器窗口的左列在键盘在别处时用它。和窗口退到后面时是同一个灰。
var Parked = resting

// 设置窗口顶上的标签，照系统设置窗口的工具栏。数是对着 macOS 27.3 一扇真窗口的两倍截图逐像素量的：
// 整条 88 高，标题占上面 31.5，标签 48 高，最窄 56，几颗挨着，图标的格子 19，底下是 11 号字。
const (
	TabTop   float32 = 31.5
	TabLeast float32 = 56
	TabInset float32 = 6 // 字离标签的边
	TabIcon  float32 = 19
	TabGap   float32 = 3
	tabHigh  float32 = 48
	tabUnder float32 = 8.5 // 标签底下离那根线

	TabLightsX = 9 // 红绿灯左上角离窗口左上角
	TabLightsY = 8
)

// TabHigh 是一颗标签多高。字大了只多出字长高的那一点，图标不变，和工具栏一样。
func TabHigh() float32 { return tabHigh + SizeNote*1.25*(Ratio()-1) }

// TabBar 是整条多高。
func TabBar() float32 { return TabTop + TabHigh() + tabUnder }

// 标签那一条的颜色。深色的是量的：底比页面亮一档，选中那片玻璃是白 12.6%，上沿的亮边是白 7.5%。
// 浅色没有截图可量，底和页面一样，玻璃照玻璃胶囊的样子，靠一层灰和一道细边。
var (
	TabGround = pair("#ffffff", "#262626")
	TabPane   = ink(0.055, 0.126)
	TabRim    = s.LightDark(s.Transparent, s.RGBA(255, 255, 255, 0.075))
	TabEdge   = s.HighContrast(ink(0.10, 0), ink(0.50, 0.50))
)

// 画廊：推进来的一页，盖住中栏和右栏，左边一列缩略图，右边一个一个看文件。
//
// 底是应用自己的底 Canvas。PDF、Word、PowerPoint 的页是白纸，深色模式也是，只带一层很轻的影子，
// 和一道很淡的边。图片、视频、网页不套卡片，不加影子。
var (
	Stage     = Canvas
	Paper     = pair("#ffffff", "#ffffff")
	PaperLift = s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.08)}
	// PaperEdge 是画面四周的一道发丝边：浅色里的白纸、白底的图，深色里的暗图，放在应用的底上才不会化开。
	PaperEdge = ink(0.07, 0.12)
	// Tile 是缩略图那一格还没有画面、或只有图标时垫的底，和访达的图标视图一样浅。
	Tile = ink(0.04, 0.06)
)

// 画廊的地方。底下一排缩略图照访达画廊视图底下那一排：每格一张小的方图，不写名字，选中的那格垫 Parked。
// 访达那一排的高没在本机量，GalleryThumb 是照它的样子估的。
const (
	StageMargin  float32 = 24                         // 内容四周至少留多少
	StageGap     float32 = 10                         // 页和页之间隔视口宽的百分之几
	GalleryThumb float32 = 44                         // 缩略图的格子，方的
	GalleryStrip         = GalleryThumb + 2*XS + 2*SM // 底下那一排多高：格子，选中的垫底，上下的空
	PictureEdge  float32 = 2                          // 图片的圆角
)

// 画廊的手势：竖向不超过横向的这么多算横滑（照 mygo 的 swipe.go），松手时按系统滚动的减速率投射落点。
const (
	SwipeSlope float32 = 0.5
	Throw      float64 = 0.998
	ThrowRest          = 100 * time.Millisecond // 手指停了这么久才松开，不算甩，和 mygo 的 maxJumpGap 一样
)

// 画廊的控件自己藏：鼠标停多久开始淡、淡出多久、动一下再出来多快。初值照 Telegram，要试了再定。
const (
	ControlsRest = 1100 * time.Millisecond
	ControlsOut  = 600 * time.Millisecond
	ControlsIn   = 200 * time.Millisecond
)

// 有透明像素的图片下面铺的棋盘格：一格多大，浅的一套是白和 #ccc，菜单里能换成深的一套。
var (
	Checker            = s.Hex("#ffffff")
	CheckerSquare      = s.Hex("#cccccc")
	CheckerNight       = s.Hex("#3a3a3a")
	CheckerNightSquare = s.Hex("#2c2c2c")
)

const CheckerCell float32 = 4

// 画廊里缩放图片：最大到适配的几倍，⌘+ ⌘- 一下几倍，双击放到几倍，鼠标滚轮一格几倍，
// 捏过头时还肯跟手的比例（之后弹回来）。
const (
	ZoomMost   float32 = 8
	ZoomStep   float32 = 1.5
	ZoomDouble float32 = 2
	ZoomWheel  float32 = 1.25
	ZoomGive   float32 = 0.5
)

// LargestPicture 是一张图单边最多解多少像素就整张上屏（Metal 纹理的上限），再大就缩到这么大。
const LargestPicture = 16384

// 画廊的加载：舞台最多等第一张静图多久再淡入（等到了就一起进来，图不会后蹦出来），
// 真内容到位后静图再留多久才淡掉，多久还没出东西才转圈。
const (
	OpenWait    = 250 * time.Millisecond
	StillHold   = 300 * time.Millisecond
	SpinnerWait = 400 * time.Millisecond
)

// 画廊里我们自己画的文件（Markdown、文字和代码、表格、压缩包）铺在一张纸上，纸跟着外观走，和白纸一样只带影子。
var Leaf = pair("#ffffff", "#1e1e1e")

// 画廊里读文件的排法：正文栏宽多少个字（汉字多的按汉字，否则按字母，单位是正文字号），
// 纸里四周留多少，表格一格最窄最宽、行号那一列多宽。
const (
	ReadCJK    float32 = 66
	ReadLatin  float32 = 40 // 80 个字母大约 40 个字号宽
	SheetPad   float32 = 32
	CellLeast  float32 = 64
	CellMost   float32 = 320
	RowNumbers float32 = 56
	CharWidth  float32 = 8   // 量列宽时一个字母大约多宽
	SoundCard  float32 = 420 // 声音那张卡最宽多少
)

// PDF 的排法：宽度铺满画框，最多放到原大的几倍。多页时页和页之间隔多少，
// 在文件里找字的那条框多宽。
const (
	PDFMost  float32 = 1.25
	PageGap  float32 = 9
	FindWide float32 = 480
)

// 别的程序还在写的文件：改过不到 WriteFresh 又读不出来的算正在写，隔 WriteLook 再看一次。
const (
	WriteFresh = 2 * time.Second
	WriteLook  = 500 * time.Millisecond
)

// 缩略图总览一格多宽，简介那块多宽、左边那一列字多宽。
const (
	GridCell  float32 = 120
	InfoWide  float32 = 280
	InfoLabel float32 = 76
)

// TurnQuiet 是一轮还没完，对话末尾多久没有动静才写「在想」。两步之间、字和字之间的停顿比它短，不会闪。
const TurnQuiet = 500 * time.Millisecond

// PlayLook 是放着的视频和声音多久看一次放到哪了。
const PlayLook = 250 * time.Millisecond

// 画廊最多读一个文件的多少：再大就只读前面，并写明。
const (
	MarkdownMost = 512 << 10
	TextMost     = 8 << 20
	TableMost    = 100000 // 行
	ArchiveMost  = 50000  // 项
)

// 全局快捷键叫出来的小面板，照聚焦的样子：一行字，悬在屏幕偏上的正中，往下长。
// 聚焦的数没在本机量，是照它的样子估的。
const (
	QuickWidth  float32 = Column
	QuickPad    float32 = 14  // 一行字的四周，左右两颗按钮和圆角同心
	QuickRadius float32 = 28  // 一行字高 56，两头正好是圆的，长高了也不变
	QuickRows           = 8   // 挑鲸鱼时最多露出几行
	QuickShare  float32 = 22  // 上边离屏幕可用区域的顶占它高的百分之几
	QuickAbove  float32 = 0.5 // 打字的地方上下再让多少：一行字时和按钮一样高，字和按钮里的在一条线上
	QuickBelow  float32 = 3.5
	SizeQuick   float32 = 17  // 打的字，比对话大一截
	QuickChip   float32 = 180 // 发给谁那一颗最宽
)

const leadQuick float32 = 1.18 // 几行时行距比单行的字宽一点，一行 24

// QuickBody 是小面板里打的字。
var QuickBody = s.Of(s.FontSize(Pt(SizeQuick)), s.LineHeight(leadQuick), s.FontWeight(s.Regular), s.TextColor(Label))
