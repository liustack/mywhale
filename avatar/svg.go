package avatar

import (
	"encoding/xml"
	"fmt"
	"hash/fnv"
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
func (a Avatar) SVG(opts SVGOptions) string {
	w := svgWriter{}
	w.parts(a.Parts)
	body := w.body.String()

	// 前缀由内容算出来：不同的头像 id 不同，内嵌进同一个网页不会串。
	h := fnv.New64a()
	fmt.Fprint(h, a.Frame.String(), w.defs.String(), body, opts.Animated, a.Motions)
	prefix := "w" + strconv.FormatUint(h.Sum64(), 36) + "-"

	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"`)
	if a.Size > 0 {
		fmt.Fprintf(&b, ` width="%d" height="%d"`, a.Size, a.Size)
	}
	if opts.Title != "" {
		b.WriteString(` role="img"><title>`)
		_ = xml.EscapeText(&b, []byte(cleanXML(opts.Title)))
		b.WriteString(`</title>`)
	} else {
		b.WriteString(` aria-hidden="true">`)
	}
	if opts.Animated && len(a.Motions) > 0 {
		b.WriteString("<style>" + strings.ReplaceAll(css(a), "@@", prefix) + "</style>")
	}
	b.WriteString(`<defs><clipPath id="` + prefix + `frame"><path d="` + a.Frame.String() + `"/></clipPath>`)
	b.WriteString(strings.ReplaceAll(w.defs.String(), "@@", prefix))
	b.WriteString(`</defs><g clip-path="url(#` + prefix + `frame)">`)
	b.WriteString(strings.ReplaceAll(body, "@@", prefix))
	b.WriteString(`</g></svg>`)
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
	clips      map[string]string
}

func num(v float64) string { return string(appendNum(nil, v)) }

func (w *svgWriter) parts(parts []Part) {
	for _, p := range parts {
		w.body.WriteString(`<g id="@@` + string(p.ID) + `">`)
		for _, s := range p.Shapes {
			w.shape(s)
		}
		w.parts(p.Children)
		w.body.WriteString(`</g>`)
	}
}

func (w *svgWriter) shape(s Shape) {
	b := &w.body
	b.WriteString(`<path d="` + s.Path.String() + `"`)
	if s.Clip != nil {
		b.WriteString(` clip-path="url(#` + w.clip(s.Clip) + `)"`)
	}
	switch {
	case s.Fill == nil:
		b.WriteString(` fill="none"`)
	case s.Fill.Gradient != nil:
		b.WriteString(` fill="url(#` + w.gradient(s.Fill.Gradient) + `)"`)
	default:
		b.WriteString(` fill="` + s.Fill.Color.Hex() + `"`)
		if s.Fill.Color.A < 1 {
			b.WriteString(` fill-opacity="` + num(s.Fill.Color.A) + `"`)
		}
	}
	if s.Stroke != nil {
		b.WriteString(` stroke="` + s.Stroke.Color.Hex() + `" stroke-width="` + num(s.Stroke.Width) +
			`" stroke-linecap="round" stroke-linejoin="round"`)
		if s.Stroke.Color.A < 1 {
			b.WriteString(` stroke-opacity="` + num(s.Stroke.Color.A) + `"`)
		}
	}
	b.WriteString(`/>`)
}

func (w *svgWriter) clip(p Path) string {
	d := p.String()
	if id, ok := w.clips[d]; ok {
		return id
	}
	if w.clips == nil {
		w.clips = map[string]string{}
	}
	id := "@@c" + strconv.Itoa(len(w.clips))
	w.clips[d] = id
	w.defs.WriteString(`<clipPath id="` + id + `"><path d="` + d + `"/></clipPath>`)
	return id
}

func (w *svgWriter) gradient(g *Gradient) string {
	id := "@@g" + strconv.Itoa(w.grads)
	w.grads++
	d := &w.defs
	tag := "linearGradient"
	if g.Radius > 0 {
		tag = "radialGradient"
		d.WriteString(`<radialGradient id="` + id + `" gradientUnits="userSpaceOnUse" cx="` + num(g.From.X) +
			`" cy="` + num(g.From.Y) + `" r="` + num(g.Radius) + `">`)
	} else {
		d.WriteString(`<linearGradient id="` + id + `" gradientUnits="userSpaceOnUse" x1="` + num(g.From.X) +
			`" y1="` + num(g.From.Y) + `" x2="` + num(g.To.X) + `" y2="` + num(g.To.Y) + `">`)
	}
	for _, s := range g.Stops {
		d.WriteString(`<stop offset="` + num(s.At) + `" stop-color="` + s.Color.Hex() + `"`)
		if s.Color.A < 1 {
			d.WriteString(` stop-opacity="` + num(s.Color.A) + `"`)
		}
		d.WriteString(`/>`)
	}
	d.WriteString(`</` + tag + `>`)
	return id
}

func css(a Avatar) string {
	pivots := map[PartID]Point{}
	var walk func([]Part)
	walk = func(ps []Part) {
		for _, p := range ps {
			pivots[p.ID] = p.Pivot
			walk(p.Children)
		}
	}
	walk(a.Parts)

	var b strings.Builder
	var order []PartID
	anims := map[PartID][]string{}
	for i, m := range a.Motions {
		name := "@@m" + strconv.Itoa(i)
		b.WriteString("@keyframes " + name + "{")
		for _, k := range m.Keyframes {
			v := num(k.Value)
			var decl string
			switch m.Property {
			case MoveX:
				decl = "translate:" + v + "px 0"
			case MoveY:
				decl = "translate:0 " + v + "px"
			case Rotate:
				decl = "rotate:" + v + "deg"
			case Scale:
				decl = "scale:" + v
			case ScaleY:
				decl = "scale:1 " + v
			case Opacity:
				decl = "opacity:" + v
			}
			b.WriteString(strconv.FormatFloat(k.At*100, 'f', -1, 32) + "%{" + decl + "}")
		}
		b.WriteString("}")
		if anims[m.Part] == nil {
			order = append(order, m.Part)
		}
		times := "infinite"
		if m.Once {
			times = "1"
		}
		anims[m.Part] = append(anims[m.Part], fmt.Sprintf("%s %dms ease-in-out %dms %s",
			name, m.Period.Milliseconds(), m.Delay.Milliseconds(), times))
	}
	b.WriteString("@media (prefers-reduced-motion:no-preference){")
	for _, id := range order {
		p := pivots[id]
		b.WriteString("#@@" + string(id) + "{transform-origin:" + num(p.X) + "px " + num(p.Y) +
			"px;animation:" + strings.Join(anims[id], ",") + "}")
	}
	b.WriteString("}")
	return b.String()
}
