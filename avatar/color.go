package avatar

import (
	"fmt"
	"math"
	"strconv"
)

// Color 是 sRGB 颜色，A 是 0 到 1 的不透明度。
type Color struct {
	R, G, B uint8
	A       float64
}

// ParseColor 读 #RRGGBB。
func ParseColor(hex string) (Color, error) {
	if len(hex) != 7 || hex[0] != '#' {
		return Color{}, fmt.Errorf("avatar: 颜色要写成 #RRGGBB，收到 %q", hex)
	}
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return Color{}, fmt.Errorf("avatar: 颜色要写成 #RRGGBB，收到 %q", hex)
	}
	return Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 1}, nil
}

// Hex 写成 #rrggbb，不含透明度。
func (c Color) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Alpha 返回同色、不透明度为 a 的颜色。
func (c Color) Alpha(a float64) Color { c.A = a; return c }

// Contrast 是两个颜色的 WCAG 对比度，1 到 21，不看透明度。
func Contrast(a, b Color) float64 {
	x, y := a.luminance(), b.luminance()
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

func (c Color) luminance() float64 {
	return 0.2126*toLinear(c.R) + 0.7152*toLinear(c.G) + 0.0722*toLinear(c.B)
}

func toLinear(v uint8) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func fromLinear(x float64) uint8 {
	if x <= 0.0031308 {
		x *= 12.92
	} else {
		x = 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	return uint8(math.Round(math.Min(math.Max(x, 0), 1) * 255))
}

// lch 是 OKLCH 颜色：L 明度 0 到 1，C 彩度，H 色相角度。
// 同样的 L 在任何色相上看起来一样亮，这是配色不翻车的前提。
type lch struct{ L, C, H float64 }

func (c lch) linear() (r, g, b float64) {
	sin, cos := math.Sincos(c.H * math.Pi / 180)
	a, bb := c.C*cos, c.C*sin
	l := c.L + 0.3963377774*a + 0.2158037573*bb
	m := c.L - 0.1055613458*a - 0.0638541728*bb
	s := c.L - 0.0894841775*a - 1.2914855480*bb
	l, m, s = l*l*l, m*m*m, s*s*s
	return 4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

func (c lch) inGamut() bool {
	r, g, b := c.linear()
	const e = 1e-4
	return r >= -e && r <= 1+e && g >= -e && g <= 1+e && b >= -e && b <= 1+e
}

// color 转成 sRGB。屏幕显示不了的颜色只降彩度，不动明度和色相。
func (c lch) color() Color {
	c.L = math.Min(math.Max(c.L, 0), 1)
	if !c.inGamut() {
		lo, hi := 0.0, c.C
		for range 14 {
			mid := (lo + hi) / 2
			if (lch{c.L, mid, c.H}).inGamut() {
				lo = mid
			} else {
				hi = mid
			}
		}
		c.C = lo
	}
	r, g, b := c.linear()
	return Color{fromLinear(r), fromLinear(g), fromLinear(b), 1}
}

func (c Color) lch() lch {
	r, g, b := toLinear(c.R), toLinear(c.G), toLinear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	L := 0.2104542553*l + 0.7936177850*m - 0.0040720468*s
	a := 1.9779984951*l - 2.4285922050*m + 0.4505937099*s
	bb := 0.0259040371*l + 0.7827717662*m - 0.8086757660*s
	h := math.Atan2(bb, a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return lch{L, math.Hypot(a, bb), h}
}

// shift 在明度、彩度倍数、色相上挪一点。
func (c Color) shift(dl, cMul, dh float64) Color {
	o := c.lch()
	return lch{o.L + dl, o.C * cMul, o.H + dh}.color().Alpha(c.A)
}

// shadow 是同一个颜色照不到光的样子。黄色往橙里暗，往绿里暗会发霉，别的颜色略微偏冷。
func (c Color) shadow(dl float64) Color {
	o := c.lch()
	turn := 4.0
	if o.H > 50 && o.H < 130 {
		turn = -14
	}
	return lch{o.L - dl, o.C*1.05 + 0.005, o.H + turn}.color()
}
