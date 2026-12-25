package theme

import (
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
)

// 状态标记和图标。一种意思只有一种长相，规矩在 docs/design.md 的「状态标记和图标」。

// semantic 是系统的一种语义色：浅色、深色，和系统开了增强对比度时的两个。
func semantic(light, dark, strongLight, strongDark string) s.Color {
	return s.HighContrast(pair(light, dark), pair(strongLight, strongDark))
}

// 有含义的颜色，都是系统的语义色。只画图标、圆点、徽标，写字用底下的 Ink 或 Label。
var (
	Waiting = semantic("#ff8d28", "#ff9230", "#c55300", "#ffa056") // systemOrange，在等你
	Good    = semantic("#34c759", "#30d158", "#008932", "#4ad968") // systemGreen，核对过了
	Bad     = semantic("#ff383c", "#ff4245", "#e9152d", "#ff6165") // systemRed，出了错要你处理
	Unseen  = semantic("#0088ff", "#0091ff", "#1e6ef4", "#5cb8ff") // systemBlue，有新的。不跟强调色，不然强调色选了橙就和「在等你」分不开
	OnMark  = s.RGB(255, 255, 255)                                 // 写在橙、绿、红上面的字和记号，深色里也是白的
)

// 拿来写字的红和绿：差异的增减，删掉一类按钮上的字。平常那档颜色写小字看不清，用系统给增强对比度的那档。
var (
	GoodInk = pair("#008932", "#4ad968")
	BadInk  = pair("#e9152d", "#ff6165")
)

// 设置左栏方块的底，系统的语义色。深色里也用浅色那档，系统的方块就是这样。橙、绿、红有含义，不拿来做底。
var (
	TileGray   = s.Hex("#8e8e93")
	TileBlue   = s.Hex("#0088ff")
	TileIndigo = s.Hex("#6155f5")
	TilePurple = s.Hex("#cb30e0")
	TileCyan   = s.Hex("#00c0e8")
)

// Icon 是图标的一档，按它在哪定。大小写的是旁边的字号，粗细也跟那行字。
type Icon struct {
	Size   float32
	Weight sfsymbols.Weight
	Scale  sfsymbols.Scale // 同一个字号里的小、中、大
	Fixed  bool            // 不跟着字号走
}

// 图标的几档，大小照系统量的。
var (
	IconTool = Icon{Size: 17, Fixed: true}                                                 // 工具栏。工具栏的高是定死的，图标也不变
	IconSide = Icon{Size: SizeBody, Weight: sfsymbols.Medium, Scale: sfsymbols.LargeScale} // 左栏的行首，比字大一档
	IconHead = Icon{Size: SizeBody, Weight: sfsymbols.Semibold}                            // 卡片标题前面，和标题一样粗
	IconBar  = Icon{Size: SizeBody}                                                        // 别的行首
	IconPush = Icon{Size: SizeBody, Scale: sfsymbols.LargeScale}                           // 只有图标的圆按钮
	IconNote = Icon{Size: SizeNote}                                                        // 11 号字旁边
	IconTick = Icon{Size: 10, Weight: sfsymbols.Semibold}                                  // 箭头、叉，只指方向不表意思
	IconHero = Icon{Size: 36}                                                              // 空着的一页
)

// SideRest 是窗口退到后面时，左栏行首的图标。
var SideRest = ink(0.165, 0.255)

// 标记的大小，照系统量的。
const (
	Dot        float32 = 8  // 圆点
	Badge      float32 = 18 // 带数字的徽标最窄多宽，正好放一个数
	BadgeTall  float32 = 17
	BadgeInset float32 = 4
	BadgeText  float32 = 10
	BadgeLine  float32 = 1.5 // 这一行多高，是字体自身行高的倍数，数正好在 17 高的中间
	Spinner    float32 = 16  // 转圈，系统的小号
	SpinSmall  float32 = 10  // 11 号字旁边的，系统的迷你号
)

// 转圈照系统的：八根，一圈 0.8 秒，领头的最深，跟在后面的匀着淡下去。
const (
	SpinTurn          = 800 * time.Millisecond
	SpinDeep  float32 = 0.55
	SpinFaint float32 = 0.06
	SpinRest  float32 = 0.5 // 窗口退到后面时，淡到这么多
)

// SpinInk 是转圈的颜色，深浅由上面两个数定。
var SpinInk = pair("#000000", "#ffffff")

// 方块图标：边长，圆角和符号各占边长多少。
const (
	Tile       float32 = 20
	TileCorner float32 = 0.26
	TileSign   float32 = 0.60
)

// TileSigns 是符号和别的不一样大的几个，也照系统的。
var TileSigns = map[string]float32{"gear": 0.67, "folder.fill": 0.53}

// TileWeight 是方块里符号的粗细。
const TileWeight = sfsymbols.Medium

// 方块上边的一道亮边，和底下很淡的影子。
var (
	TileRim   = s.BoxShadow{Y: 0.5, Blur: 0.5, Color: s.RGBA(255, 255, 255, 0.25)}
	TileShade = s.BoxShadow{Y: 0.25, Blur: 1.5, Color: s.RGBA(0, 0, 0, 0.18)}
)
