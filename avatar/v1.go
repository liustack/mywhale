package avatar

import (
	"crypto/sha256"
	"encoding/binary"
	"hash/fnv"
	"math"
)

// 本文件和 v1_*.go 是第一版画法。这里任何一个数字变了，老名字的头像都会变样。
// 要改画法就新增 v2_*.go。

// jitter 是连续变化的那些维度，每项都在 -1 到 1 之间。
type jitter struct {
	tilt, bend, girth, fluke, flipper float64
	eye, phase, seed                  float64
	dusk                              float64 // 背景上下两头的色相差
	roundEyes, blush                  bool
}

// dice 给每个维度单独一颗骰子。维度之间互不牵连，
// 覆盖其中一个，别的都不变。
type dice struct{ seed [32]byte }

func newDice(name string) dice {
	return dice{sha256.Sum256([]byte("mywhale/avatar/v1\x00" + name))}
}

func (d dice) roll(key string) uint64 {
	h := fnv.New64a()
	h.Write(d.seed[:])
	h.Write([]byte(key))
	// fnv 的低位不够散，再搅一遍（splitmix64 的收尾）。
	x := h.Sum64() ^ binary.LittleEndian.Uint64(d.seed[8:])
	x = (x ^ x>>30) * 0xbf58476d1ce4e5b9
	x = (x ^ x>>27) * 0x94d049bb133111eb
	return x ^ x>>31
}

func (d dice) unit(key string) float64 { return float64(d.roll(key)>>11) / (1 << 53) }
func (d dice) both(key string) float64 { return d.unit(key)*2 - 1 }
func pick[T any](d dice, key string, from []T) T {
	return from[d.roll(key)%uint64(len(from))]
}

func or[T comparable](override, auto T) T {
	var zero T
	if override != zero {
		return override
	}
	return auto
}

func traitsV1(d dice, o Options) Traits {
	return Traits{
		Species: or(o.Species, pick(d, "species", AllSpecies())),
		Pose:    or(o.Pose, pick(d, "pose", AllPoses())),
		Pattern: or(o.Pattern, pick(d, "pattern", AllPatterns())),
		Scenery: or(o.Scenery, pick(d, "scenery", AllSceneries())),
		jitter: jitter{
			tilt: d.both("tilt"), bend: d.both("bend"), girth: d.both("girth"),
			fluke: d.both("fluke"), flipper: d.both("flipper"), eye: d.both("eye"),
			phase: d.unit("phase"), seed: d.unit("seed"), dusk: pick(d, "dusk", []float64{-52, -28, 0, 28, 52}),
			roundEyes: d.roll("eyes")%3 == 0, blush: d.roll("blush")%2 == 0,
		},
	}
}

// 深色只用这些色相：橄榄、土黄一带压暗了就脏，把它们推到两边去。
func deepHue(h float64) float64 {
	h = math.Mod(h+720, 360)
	switch {
	case h > 45 && h <= 100:
		return 45 - (h-45)*0.5
	case h > 100 && h < 155:
		return 155 + (155-h)*0.5
	}
	return h
}

func colorsV1(d dice, o Options) (Colors, error) {
	hue := math.Floor(d.unit("hue")*18)*20 + d.both("hue-jitter")*5
	near := pick(d, "harmony", []float64{0, 28, -28, 180, 150, -150, 180})
	theme := pick(d, "theme", []string{"day", "day", "vivid", "vivid", "night", "night", "candy", "candy", "pale"})

	tone := d.both("tone")

	var bg, body lch
	switch theme {
	case "day": // 浅底，中间调的身体
		bg = lch{0.885, 0.08, hue}
		body = lch{0.6 + 0.06*tone, 0.17, deepHue(hue + near)}
	case "vivid": // 鲜亮的底，深色身体
		h := brightHue(hue)
		bg = lch{0.78 + 0.09*bump(h, 95, 35), 0.14, h}
		body = lch{0.4 + 0.045*tone, 0.13, nightHue(hue + near)}
	case "night": // 深底，亮色身体
		bg = lch{0.395 + 0.03*tone, 0.105, nightHue(hue)}
		body = lch{0.81, 0.13, brightHue(hue + near)}
	case "candy": // 中间调的底，粉彩身体，色相离底远一些
		h := deepHue(hue)
		if near == 0 {
			near = 120
		}
		bg = lch{0.6 + 0.07*bump(h, 35, 30) + 0.03*tone, 0.15, h}
		body = lch{0.88, 0.085, brightHue(hue + near)}
	case "pale": // 中间调的底，近乎白色的身体染一点底色
		h := deepHue(hue)
		bg = lch{0.65 + 0.07*bump(h, 35, 30), 0.15, h}
		body = lch{0.935, 0.03, h}
	}
	c := Colors{Background: bg.color(), Body: body.color()}

	var err error
	if o.Color != "" {
		if c.Body, err = ParseColor(o.Color); err != nil {
			return c, err
		}
		if o.Background == "" {
			b := c.Body.lch()
			if b.L > 0.72 {
				c.Background = lch{0.42, math.Min(b.C+0.03, 0.1), deepHue(b.H + near)}.color()
			} else {
				c.Background = lch{0.89, math.Min(b.C, 0.07), b.H + near}.color()
			}
		}
	}
	if o.Background != "" {
		if c.Background, err = ParseColor(o.Background); err != nil {
			return c, err
		}
		if o.Color == "" {
			b := c.Background.lch()
			if b.L > 0.6 {
				c.Body = lch{0.4, 0.12, deepHue(b.H + near)}.color()
			} else {
				c.Body = lch{0.86, 0.09, b.H + near}.color()
			}
		}
	}

	b := c.Body.lch()
	c.Belly = lch{0.975, 0.014, 85}.color()
	if b.L > 0.88 {
		c.Belly = lch{0.995, 0.004, 85}.color()
	}
	twist := pick(d, "accent", []float64{-40, 0, 0, 40})
	accent := lch{b.L + 0.2, b.C * 1.05, b.H + twist}
	switch {
	case b.L > 0.88: // 近白的身体，花纹取背景的色相
		accent = lch{0.7, 0.125, c.Background.lch().H + twist*2}
	case b.L > 0.72:
		accent = lch{b.L - 0.18, b.C*1.05 + 0.02, b.H + twist}
	case b.L > 0.5:
		accent = lch{b.L + 0.17, b.C * 0.85, b.H + twist}
	}
	if accent.L < 0.8 { // 黄绿一带不够亮就是橄榄色
		accent.H = deepHue(accent.H)
	}
	c.Accent = accent.color()
	c.Ink = lch{0.23, 0.045, deepHue(b.H)}.color()
	return c, nil
}

// nightHue 用在很深的颜色上：红和橙压得很暗会变成酱色，也推开。
func nightHue(h float64) float64 {
	h = deepHue(h)
	switch {
	case h <= 45:
		return 335 + h*0.3 - 20
	case h > 330:
		return 330 - (h-330)*0.3
	}
	return h
}

// brightHue 避开黄绿之间那一段，那里大面积铺开发酸。
func brightHue(h float64) float64 {
	h = math.Mod(h+720, 360)
	switch {
	case h > 98 && h <= 120:
		return 98 - (h-98)*0.4
	case h > 120 && h < 145:
		return 145 + (145-h)*0.4
	}
	return h
}

// bump 在 h 靠近 center 时接近 1，离得远了变成 0。
func bump(h, center, width float64) float64 {
	d := math.Abs(math.Mod(h-center+540, 360) - 180)
	return math.Exp(-sq(d / width))
}

// dipAccent 给尾巴和鳍整片异色的鲸鱼用：和背景太近就往体色那边挪，免得尾巴看不见。
func (c Colors) dipAccent() Color {
	step := 0.04
	if c.Body.luminance() < c.Background.luminance() {
		step = -step
	}
	accent := c.Accent.lch()
	for i := 0; i < 6 && Contrast(accent.color(), c.Background) < 1.6; i++ {
		accent.L += step
	}
	return accent.color()
}

func sq(x float64) float64 { return x * x }

// detail 是画多细。
type detail int

const (
	small  detail = iota // 24 像素以内：只留剪影、肚皮、眼睛、状态
	medium               // 48 像素以内：加上花纹和嘴
	full
)

func detailFor(size int) detail {
	switch {
	case size == 0 || size > 48:
		return full
	case size > 24:
		return medium
	}
	return small
}

func drawV1(name string, o Options) (Avatar, error) {
	d := newDice(name)
	colors, err := colorsV1(d, o)
	if err != nil {
		return Avatar{}, err
	}
	traits := traitsV1(d, o)
	if traits.Pattern == Dipped {
		colors.Accent = colors.dipAccent()
	}
	a := Avatar{Name: name, Version: V1, Traits: traits, Colors: colors, State: o.State, Size: o.Size}
	switch o.Frame {
	case FrameCircle:
		a.Frame = circle(Point{64, 64}, 64)
	case FrameSquare:
		a.Frame = rect(0, 0, Canvas, Canvas)
	default:
		a.Frame = squircle(Canvas, 31)
	}
	s := &painter{Traits: a.Traits, Colors: colors, state: o.State, detail: detailFor(o.Size), round: o.Frame == FrameCircle}
	s.fit()
	a.Parts = []Part{s.background(), s.whale()}
	if w, ok := s.water(); ok {
		a.Parts = append(a.Parts, w)
	}
	if st, ok := s.status(); ok {
		a.Parts = append(a.Parts, st)
	}
	a.Motions = s.motions()
	return a, nil
}
