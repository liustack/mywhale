package kit

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// 产品里几样东西的图标，都用系统符号。只有鲸鱼系统里没有，自己画。
const (
	Whale     = "mywhale.whale"
	Inbox     = "tray"
	Task      = "checklist"
	Memory    = "brain"
	Routine   = "repeat"
	Reminder  = "bell"
	Calendar  = "calendar"
	Reminders = "list.bullet"
	Artifact  = "shippingbox"
	Skill     = "book.closed"
	Plug      = "powerplug"
	HandOut   = "arrowshape.turn.up.right"
	HandIn    = "arrowshape.turn.up.left"
)

// drawn 是自己画的符号。画在 100 见方里，和 SF Symbols 同一套网格：
// 圆直径 74、方块边长 67、横的最宽 85，居中，圆头圆角。r="D" 换成跟着线宽走的点。
var drawn = map[string]string{
	Whale: `<path d="M9 55C9 40 21 32 36 32C57 32 61 52 77 48M9 55C9 67 22 74 42 74C64 74 80 66 80 45M80 45C74 44 68 40 67 31C73 30 78 32 81 37C84 31 89 28 95 29C95 38 89 44 80 45"/><circle cx="29" cy="53" r="D" fill="currentColor" stroke="none"/>`,
}

// disk 是网格里一个圆的直径占多少。系统的符号里，圆的直径就是字号。
const disk = 0.74

// strokes 是 SF Symbols 各种粗细在这套网格里的线宽，量出来的。
var strokes = map[sfsymbols.Weight]float32{sfsymbols.Light: 4.6, sfsymbols.Regular: 5.8, sfsymbols.Medium: 7, sfsymbols.Semibold: 8.4}

var own = func() map[string]map[sfsymbols.Weight]*ui.SVG {
	out := map[string]map[sfsymbols.Weight]*ui.SVG{}
	for name, body := range drawn {
		out[name] = map[sfsymbols.Weight]*ui.SVG{}
		for w, line := range strokes {
			doc := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" fill="none" stroke="currentColor" stroke-width="%g" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
				line, strings.ReplaceAll(body, `r="D"`, fmt.Sprintf(`r="%g"`, line*0.72)))
			out[name][w] = ui.MustParseSVG([]byte(doc))
		}
	}
	return out
}()

// Icon 是一个图标，装饰用，读屏跳过。grade 是主题里的一档。
// 带底的标记带着含义（在等你、核对过、出了错）时，里面的记号是白的，和系统的多色画法一样。
// 别的都是一种颜色。选中的行上整个是白的，记号镂空，透出底下的强调色。
func Icon(name string, grade theme.Icon, color s.Color) ui.Element {
	if svg := own[name]; svg != nil {
		return ui.Icon(svg[grade.Weight]).Style(s.Size(theme.Pt(grade.Size/disk)), s.TextColor(color), s.Shrink(0)).AccessHidden(true)
	}
	sym := sfsymbols.Symbol(name)
	if grade.Fixed {
		sym.Points(grade.Size)
	} else {
		ui.Effect(func() { sym.Points(grade.Size * theme.Ratio()) })
	}
	sym.Weight(grade.Weight).Scale(grade.Scale)
	if carved(name, color) {
		return sym.Palette(theme.OnMark, color).AccessHidden(true)
	}
	return sym.Color(color).AccessHidden(true)
}

// Swap 在几个图标之间换，一个缩着淡出去，另一个长出来。一根弹簧管着，
// 换到一半又换回来就从当下折回去。now 说此刻该是哪一个，draw 画每一个。
func Swap(now func() string, all []string, size float32, draw func(name string)) ui.Element {
	box := ui.Box().Style(s.Size(size), s.Position(s.Relative), s.Shrink(0)).AccessHidden(true)
	box.Children(func() {
		for _, name := range all {
			on := ui.AnimateTo(func() float32 {
				if now() == name {
					return 1
				}
				return 0
			}, theme.Quick)
			ui.Box().Style(s.Position(s.Absolute), s.Size(size), s.Align(s.Center), s.Justify(s.Center),
				ui.LiveOpacity(on), ui.LivePose(func() s.Transform { return s.Transform{Scale: 0.4 + 0.6*on.Get()} })).
				Children(func() { draw(name) })
		}
	})
	return box
}

// Tick 是一笔画出来的勾，外面一圈细线，和「已拒绝」的叉一样重。fresh 是刚刚定下来的，看着它画完；翻旧账时直接就在。
func Tick(grade theme.Icon, color s.Color, fresh bool) ui.Element {
	at := ui.NewAnimated(1, theme.Slide)
	if fresh {
		at = ui.NewAnimated(0, theme.Slide)
		at.Set(1)
	}
	el := ui.Box().Style(s.Size(grade.Size), s.Shrink(0)).AccessHidden(true)
	path, round := ui.MustParsePath("M29 52L44 67L71 34"), ui.MustParsePath("M50 4A46 46 0 1 1 50 96A46 46 0 1 1 50 4Z")
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		k := r.W / 100
		p.Transform(ui.Matrix{A: k, D: k, X: r.X, Y: r.Y}, func() {
			p.StrokePath(round, 8, color)
			p.StrokePath(path.Trim(0, at.Peek()), 8, color)
		})
	})
	ui.Effect(func() { at.Get(); el.Repaint() })
	return el
}
