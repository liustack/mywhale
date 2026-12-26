package avatar

import (
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SVGOptions 控制 SVG 输出。
type SVGOptions struct {
	// Animated 把动效写成 SVG 里的 CSS。系统开了「减弱动态效果」时它自己停。
	Animated bool
	// Title 给读屏软件念，一般传鲸鱼的名字。不写就当成装饰图。
	Title string
}

// SVG 输出自包含的 SVG，不引用任何外部资源，可以直接存成文件或内嵌进网页。
func (p Portrait) SVG(opts SVGOptions) string {
	w := svgWriter{}
	pose := fmt.Sprintf(`<g transform="translate(%s %s) rotate(%s %s %s)">`,
		num(p.Pose.X), num(p.Pose.Y), num(-p.Pose.Turn), num(Pivot.X), num(Pivot.Y))
	animated := opts.Animated && p.Sway != nil

	w.body.WriteString(`<g clip-path="url(#@@f)"><path d="M0 0H128V128H0Z" fill="` + w.fill(p.Top, p.Bottom) + `"/>`)
	swims := false
	for _, l := range p.Layers {
		if l.Swims != swims {
			if swims = l.Swims; swims {
				w.body.WriteString(pose)
				if animated {
					w.body.WriteString(`<g id="@@s">`)
				}
			} else {
				w.closeSwim(animated)
			}
		}
		w.layer(l)
	}
	if swims {
		w.closeSwim(animated)
	}
	w.body.WriteString(`</g>`)

	// 前缀由内容算出来：不同的头像 id 不同，内嵌进同一个网页不会串。
	style := ""
	if animated {
		style = p.Sway.css()
	}
	body, defs := w.body.String(), w.defs.String()
	h := fnv.New64a()
	fmt.Fprint(h, defs, body, style)
	prefix := "w" + strconv.FormatUint(h.Sum64(), 36) + "-"

	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"`)
	if p.Size > 0 {
		fmt.Fprintf(&b, ` width="%d" height="%d"`, p.Size, p.Size)
	}
	if opts.Title != "" {
		b.WriteString(` role="img"><title>`)
		_ = xml.EscapeText(&b, []byte(cleanXML(opts.Title)))
		b.WriteString(`</title>`)
	} else {
		b.WriteString(` aria-hidden="true">`)
	}
	if style != "" {
		b.WriteString("<style>" + strings.ReplaceAll(style, "@@", prefix) + "</style>")
	}
	b.WriteString(`<defs><clipPath id="` + prefix + `f"><path d="` + frame.String() + `"/></clipPath>` +
		strings.ReplaceAll(defs, "@@", prefix) + `</defs>` + strings.ReplaceAll(body, "@@", prefix) + `</svg>`)
	return b.String()
}

// cleanXML 去掉 XML 里不允许出现的字符。
func cleanXML(s string) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, s)
}

type svgWriter struct {
	defs, body strings.Builder
	grads      int
}

func num(v float64) string { return string(appendNum(nil, v)) }

func (w *svgWriter) closeSwim(animated bool) {
	if animated {
		w.body.WriteString(`</g>`)
	}
	w.body.WriteString(`</g>`)
}

func (w *svgWriter) layer(l Layer) {
	w.body.WriteString(`<path d="` + l.Path.String() + `" fill="` + w.fill(l.Top, l.Bottom) + `"`)
	if l.Top == l.Bottom && l.Top.A < 1 {
		w.body.WriteString(` fill-opacity="` + num(l.Top.A) + `"`)
	}
	w.body.WriteString(`/>`)
}

func (w *svgWriter) fill(top, bottom Color) string {
	if top == bottom {
		return top.Hex()
	}
	id := "@@g" + strconv.Itoa(w.grads)
	w.grads++
	w.defs.WriteString(`<linearGradient id="` + id + `" x1="0" y1="0" x2="0" y2="1">` + stop(0, top) + stop(1, bottom) + `</linearGradient>`)
	return "url(#" + id + ")"
}

func stop(at float64, c Color) string {
	s := `<stop offset="` + num(at) + `" stop-color="` + c.Hex() + `"`
	if c.A < 1 {
		s += ` stop-opacity="` + num(c.A) + `"`
	}
	return s + `/>`
}

// css 把晃动写成在最高点和最低点之间来回，缓入缓出就是正弦的样子。
func (s Sway) css() string {
	at := func(v float64) string {
		return "translate:0 " + num(-s.Rise*v) + "px;rotate:" + num(-s.Turn*v) + "deg}"
	}
	period := float64(s.Period.Milliseconds())
	_, past := math.Modf(s.Phase + .75) // 从最高点算起已经走了多少
	return "@keyframes @@k{from{" + at(1) + "to{" + at(-1) + "}" +
		"@media (prefers-reduced-motion:no-preference){#@@s{transform-origin:" + num(Pivot.X) + "px " + num(Pivot.Y) +
		"px;animation:@@k " + num(period/2) + "ms ease-in-out " + num(-past*period) + "ms infinite alternate}}"
}

// frame 是画框：苹果那种连续曲率的圆角，直边慢慢弯过去，没有接痕。
// 系数是 iOS 系统圆角的公开近似值，单位是圆角半径。界面用 mygo 自己的，不用它。
var frame = func() Path {
	const r, w = Corner * Canvas, Canvas
	var p Path
	// 四个角是同一个角转四次，这里写右上角
	corner := [7]Point{{w - 1.08849*r, 0}, {w - .86841*r, 0}, {w - .63149*r, .07491 * r},
		{w - .37282*r, .16906 * r}, {w - .16906*r, .37282 * r}, {w - .07491*r, .63149 * r}, {w, .86841 * r}}
	p.move(Point{1.52866 * r, 0})
	for i := range 4 {
		at := func(q Point) Point {
			for range i {
				q = Point{w - q.Y, q.X}
			}
			return q
		}
		p.line(at(Point{w - 1.52866*r, 0}))
		p.cubic(at(corner[0]), at(corner[1]), at(corner[2]))
		p.cubic(at(corner[3]), at(corner[4]), at(corner[5]))
		p.cubic(at(corner[6]), at(Point{w, 1.08849 * r}), at(Point{w, 1.52866 * r}))
	}
	p.close()
	return p
}()
