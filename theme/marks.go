package theme

import (
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
)

// 状态标记和图标。一种意思只有一种长相，规矩在 docs/internals/design.md 的「状态标记和图标」。

// semantic 是系统的一种语义色：浅色、深色，和系统开了增强对比度时的两个。
func semantic(light, dark, strongLight, strongDark string) s.Color {
	return s.HighContrast(pair(light, dark), pair(strongLight, strongDark))
}

// 有含义的颜色，都是系统的语义色。只有 kit 里的标记能用，写字用底下的 Ink 或 Label。
var (
	Waiting = semantic("#ff8d28", "#ff9230", "#c55300", "#ffa056") // systemOrange，在等你
	Good    = semantic("#34c759", "#30d158", "#008932", "#4ad968") // systemGreen，核对过了
	Bad     = semantic("#ff383c", "#ff4245", "#e9152d", "#ff6165") // systemRed，批准了却没做、没同意就做了、会删东西的那一下
	Unseen  = semantic("#0088ff", "#0091ff", "#1e6ef4", "#5cb8ff") // systemBlue，有新的。不跟强调色，不然强调色选了橙就和「在等你」分不开
	OnMark  = s.RGB(255, 255, 255)                                 // 橙、绿、红里面的记号，深色里也是白的
)

// 拿来写字的红和绿：差异的增减，删掉一类按钮上的字。平常那档颜色写小字看不清，用系统给增强对比度的那档。
var (
	GoodInk = pair("#008932", "#4ad968")
	BadInk  = pair("#e9152d", "#ff6165")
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
	// IconBar 是工具栏那一排和推进来那一页的头上每一颗符号，一个大小一种粗细。SF Symbols 同一个字号看着就一样大，
	// 苹果的工具栏也是这样，不按笔画撑不撑满分档。工具栏的高是定死的，图标也不变。
	IconBar  = Icon{Size: 15, Fixed: true}
	IconTab  = Icon{Size: 17, Fixed: true}                                                 // 设置类窗口顶上那排标签，图标在字上面，比工具栏的大
	IconSide = Icon{Size: SizeBody, Weight: sfsymbols.Medium, Scale: sfsymbols.LargeScale} // 左栏的行首，比字大一档
	IconHead = Icon{Size: SizeBody, Weight: sfsymbols.Semibold}                            // 卡片标题前面，和标题一样粗
	IconRow  = Icon{Size: SizeBody}                                                        // 别的行首
	IconPush = Icon{Size: SizeBody, Scale: sfsymbols.LargeScale}                           // 只有图标的圆按钮
	IconNote = Icon{Size: SizeNote}                                                        // 11 号字旁边
	IconTick = Icon{Size: 10, Weight: sfsymbols.Semibold}                                  // 箭头、叉，只指方向不表意思
	IconTile = Icon{Size: 20, Fixed: true}                                                 // 画廊底下那排里没有画面的文件，格子的大小是定死的，图标也不变
	IconHero = Icon{Size: 36}                                                              // 空着的一页，画廊的总览和认不出的文件
)

// SideRest 是窗口退到后面时，左栏行首的图标。
var SideRest = ink(0.165, 0.255)

// 标记的大小，照系统量的。
const (
	Dot       float32 = 8  // 圆点
	Pluck     float32 = 20 // 附件角上那颗去掉的叉
	Spinner   float32 = 16 // 转圈，系统的小号
	SpinSmall float32 = 10 // 11 号字旁边的，系统的迷你号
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
