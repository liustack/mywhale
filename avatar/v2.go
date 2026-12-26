package avatar

import (
	"crypto/sha256"
	"encoding/binary"
	"hash/fnv"
	"time"
)

// 本文件和 v2_*.go 是第二版画法。这里任何一个数字变了，老名字的头像都会变样，
// 所以产品发布以后要改画法就新增 v3_*.go。

// dice 给每个维度单独一颗骰子。维度之间互不牵连，
// 覆盖其中一个，别的都不变。
type dice struct{ seed [32]byte }

func newDice(name string) dice {
	return dice{sha256.Sum256([]byte("mywhale/avatar/v2\x00" + name))}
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

func traitsV2(d dice, o Options) Traits {
	t := Traits{
		Form:   pick(d, "form", AllForms()),
		Sea:    pick(d, "sea", AllSeas()),
		Tail:   pick(d, "tail", []int{0, 1, 2}),
		Eye:    pick(d, "eye", []Eye{EyeOpen, EyeOpen, EyeOpen, EyeSquint, EyeSmile}),
		Spout:  pick(d, "spout", []Spout{SpoutNone, SpoutFan, SpoutFan, SpoutDrops}),
		length: d.both("length"), girth: d.both("girth"), lean: d.both("lean"), swing: d.both("swing"),
	}
	if o.Form != "" {
		t.Form = o.Form
	}
	if o.Sea != "" {
		t.Sea = o.Sea
	}
	if o.Color != "" {
		t.Sea = ""
	}
	return t
}

// seas 是干净的饱和色，深到白鲸鱼一眼看得清，又亮到在深色界面上不闷。见测试。
var seas = map[Sea]lch{
	Coast:  {.60, .145, 245},
	Kelp:   {.58, .115, 162},
	Dusk:   {.56, .165, 292},
	Sand:   {.68, .145, 66},
	Coral:  {.59, .175, 16},
	Ice:    {.60, .105, 205},
	Night:  {.51, .165, 265},
	Grape:  {.56, .165, 328},
	Tundra: {.62, .135, 138},
	Clay:   {.63, .165, 42},
	Bloom:  {.64, .17, 354},
}

// poses 是每种状态的姿势。高低和头的朝向，扫一眼就分得出。
var poses = map[State]Pose{
	Idle:     {},
	Thinking: {X: 3, Y: 0, Turn: 10},
	Working:  {X: -4, Y: 3, Turn: -16},
	Waiting:  {X: 8.5, Y: 1, Turn: 20},
	Blocked:  {Y: 19},
	Done:     {Y: 4, Turn: -3},
}

func drawV2(name string, o Options) (Portrait, error) {
	d := newDice(name)
	t := traitsV2(d, o)
	sea := seas[t.Sea]
	if o.Color != "" {
		c, err := ParseColor(o.Color)
		if err != nil {
			return Portrait{}, err
		}
		sea = c.lch()
		sea.L = min(max(sea.L, .40), .64) // 太浅看不见白鲸鱼，太深看不见画框
	}
	if o.State == Blocked {
		sea.C *= .14
	}
	bend := 4.0 // 从上到下色相也走一点，比只压暗透亮
	if sea.H > 25 && sea.H < 110 {
		bend = -7 // 橙黄往红里暗，不然发褐
	}
	p := Portrait{
		Name: name, Version: V2, State: o.State, Size: o.Size, Traits: t,
		Top:    lch{sea.L + .045, sea.C, sea.H - bend}.color(),
		Bottom: lch{sea.L - .05, sea.C, sea.H + bend}.color(),
		Pose:   poses[o.State],
	}
	switch o.State {
	case Thinking:
		p.Sway = &Sway{Rise: 2.5, Turn: 2.5, Period: 6 * time.Second, Phase: d.unit("phase")}
	case Working:
		p.Sway = &Sway{Rise: 3.5, Turn: 4, Period: 4 * time.Second, Phase: d.unit("phase")}
	}
	b := brush{Traits: t, sea: sea, state: o.State}
	b.tiny, b.small = o.Size > 0 && o.Size <= 40, o.Size > 0 && o.Size <= 88
	if b.tiny { // 这么小看不出歪一点，歪了反而让尾巴落在半个像素上
		b.lean, b.swing = b.lean*.25, b.swing*.25
	}
	p.Layers = b.paint()
	// 整头鲸鱼连同姿势和晃动按 Fit 收，绕收过的 Pivot 转，转完和先画大的再整张缩是一样的。
	for i := range p.Layers {
		p.Layers[i].Path = p.Layers[i].Path.mapped(fitted)
	}
	p.Pose.X, p.Pose.Y = p.Pose.X*Fit, p.Pose.Y*Fit
	if p.Sway != nil {
		p.Sway.Rise *= Fit
	}
	return p, nil
}
