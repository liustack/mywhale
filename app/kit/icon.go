package kit

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// 产品自己的东西，系统符号里没有贴切的，自己画一套。
// 用法和系统符号一样，都交给 Icon。带 .fill 的是填充样，选中时用。
const (
	Whale    = "mywhale.whale"
	Task     = "mywhale.dive"  // 长活：潜下去，干完再上来
	Memory   = "mywhale.shell" // 记忆：一圈圈长出来的螺
	Inbox    = "mywhale.buoy"  // 等你处理：浮在水面上的漂，有事就冒头
	HandOut  = "mywhale.hand.out"
	HandIn   = "mywhale.hand.in"
	Routine  = "repeat"
	Artifact = "shippingbox"
)

// drawn 是自己画的符号。画在 100 见方里，和 SF Symbols 同一套网格：
// 圆直径 74、方块边长 67、横的最宽 85，居中，圆头圆角。
// class="w" 的是水，画淡一档，叠出两层。W 换成当前粗细的线宽。
var drawn = map[string]string{
	Whale:           `<path d="M9 55C9 40 21 32 36 32C57 32 61 52 77 48M9 55C9 67 22 74 42 74C64 74 80 66 80 45M80 45C74 44 68 40 67 31C73 30 78 32 81 37C84 31 89 28 95 29C95 38 89 44 80 45"/><circle cx="29" cy="53" r="D" fill="currentColor" stroke="none"/>`,
	Whale + ".fill": `<path fill="currentColor" d="M9 55C9 40 21 32 36 32C57 32 61 52 77 48C73 45 68 40 67 31C73 30 78 32 81 37C84 31 89 28 95 29C95 38 89 44 81 46C80 66 64 74 42 74C22 74 9 67 9 55ZM29 47.5a5.5 5.5 0 1 0 0 11a5.5 5.5 0 1 0 0 -11Z" fill-rule="evenodd" stroke-width="3"/>`,
	Task:            `<path opacity="0.42" d="M7 42H14M42 42H57M87 42H93"/><path d="M28 42V60C28 73 37 82 50 82C63 82 72 73 72 60V19M57 34L72 19L87 34"/>`,
	Memory:          `<path d="M41.1 50.4C40.9 50.1 40.1 49.3 39.8 48.6C39.5 47.9 39.3 47.1 39.2 46.3C39.2 45.5 39.3 44.6 39.5 43.8C39.7 43.0 40.1 42.2 40.7 41.4C41.2 40.7 41.9 40.0 42.8 39.5C43.6 39.0 44.5 38.5 45.5 38.3C46.5 38.1 47.7 38.0 48.8 38.1C49.8 38.3 51.0 38.6 52.0 39.2C53.1 39.7 54.1 40.5 54.9 41.4C55.7 42.4 56.5 43.5 57.0 44.7C57.4 46.0 57.8 47.4 57.8 48.8C57.8 50.2 57.6 51.7 57.1 53.2C56.6 54.6 55.8 56.0 54.8 57.2C53.8 58.5 52.5 59.6 51.0 60.5C49.5 61.3 47.8 62.0 46.0 62.3C44.2 62.6 42.2 62.6 40.3 62.3C38.5 61.9 36.5 61.2 34.7 60.1C33.0 59.1 31.2 57.6 29.9 55.9C28.5 54.2 27.3 52.2 26.6 50.0C25.9 47.8 25.4 45.2 25.5 42.8C25.6 40.3 26.1 37.6 27.1 35.2C28.1 32.8 29.6 30.3 31.5 28.3C33.4 26.2 35.8 24.3 38.5 22.9C41.1 21.6 44.3 20.6 47.4 20.2C50.5 19.9 54.0 20.0 57.3 20.8C60.6 21.6 64.0 23.0 67.0 25.0C69.9 27.0 72.9 29.7 75.1 32.8C77.3 35.9 79.2 39.7 80.3 43.6C81.3 47.5 81.8 52.0 81.4 56.3C81.1 60.6 78.5 67.2 77.9 69.4C73.9 59.4 48.3 58.3 40.3 62.3"/>`,
	Inbox:           `<path opacity="0.42" d="M6 66H14M86 66H94"/><g transform="rotate(14 50 56)"><path d="M50 27V10M23 54H77"/><circle cx="50" cy="54" r="27"/></g>`,
	Inbox + ".fill": `<path opacity="0.42" d="M6 66H14M86 66H94"/><g transform="rotate(14 50 56)"><path d="M50 27V10"/><path stroke-width="3" fill="currentColor" d="M21.5 48A29 29 0 0 1 78.5 48ZM21.5 60A29 29 0 0 0 78.5 60Z"/></g>`,
	HandOut:         `<circle cx="24" cy="64" r="12"/><circle cx="76" cy="64" r="12" fill="currentColor"/><path d="M24 38C32 22 62 20 74 38M74 21V38.5H57"/>`,
	HandIn:          `<circle cx="76" cy="64" r="12"/><circle cx="24" cy="64" r="12" fill="currentColor"/><path d="M76 38C68 22 38 20 26 38M26 21V38.5H43"/>`,
}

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
func Icon(name string, grade theme.Icon, color s.Color) ui.Element {
	if svg := own[name]; svg != nil {
		return ui.Icon(svg[grade.Weight]).Style(s.Size(theme.Pt(grade.Size)), s.TextColor(color), s.Shrink(0)).AccessHidden(true)
	}
	sym := sfsymbols.Symbol(name)
	ui.Effect(func() { sym.Size(grade.Size * theme.Ratio()) })
	return sym.Natural().Weight(grade.Weight).Color(color).AccessHidden(true)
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

// Tick 是一笔画出来的勾。fresh 是刚刚定下来的，看着它画完；翻旧账时直接就在。
func Tick(grade theme.Icon, color s.Color, fresh bool) ui.Element {
	at := ui.NewAnimated(1, theme.Slide)
	if fresh {
		at = ui.NewAnimated(0, theme.Slide)
		at.Set(1)
	}
	el := ui.Box().Style(s.Size(grade.Size), s.Shrink(0)).AccessHidden(true)
	path := ui.MustParsePath("M27 52L43 69L74 31")
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		k := r.W / 100
		p.Transform(ui.Matrix{A: k, D: k, X: r.X, Y: r.Y}, func() {
			p.Fill(ui.Rect{X: 13, Y: 13, W: 74, H: 74}, color, 37)
			p.StrokePath(path.Trim(0, at.Peek()), 8, theme.OnFill)
		})
	})
	ui.Effect(func() { at.Get(); el.Repaint() })
	return el
}
