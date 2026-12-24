package avatar

import (
	"crypto/sha256"
	"encoding/binary"
	"hash/fnv"
	"time"
)

// 本文件和 v2_*.go 是第二版画法。这里任何一个数字变了，老名字的头像都会变样。
// 要改画法就新增 v3_*.go。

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
		Form:    pick(d, "form", AllForms()),
		Sea:     pick(d, "sea", AllSeas()),
		Dusky:   d.unit("dusky") < .38,
		Tail:    pick(d, "tail", []int{0, 1, 2}),
		Eye:     pick(d, "eye", []Eye{EyeRound, EyeRound, EyeTall, EyeSmall}),
		Pattern: pick(d, "pattern", []Pattern{PatternPlain, PatternPlain, PatternGroove, PatternSpot, PatternFreckle}),
		Spout:   pick(d, "spout", []Spout{SpoutNone, SpoutNone, SpoutNone, SpoutFountain, SpoutDrops}),
		length:  d.both("length"), girth: d.both("girth"), fluke: d.both("fluke"), swing: d.both("swing"),
		mouth: d.both("mouth"), gaze: d.both("gaze"), wave: d.both("wave"),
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

// seas 的明暗和饱和度在一个水平上，整列放一起是一家的。
// 白鲸鱼在上面都看得清，画框在浅色和深色界面上也都看得清，见测试。
var seas = map[Sea]lch{
	Coast:  {.565, .095, 240},
	Kelp:   {.555, .085, 170},
	Dusk:   {.56, .115, 288},
	Sand:   {.60, .105, 72},
	Coral:  {.57, .12, 8},
	Ice:    {.565, .085, 208},
	Night:  {.50, .12, 264},
	Grape:  {.54, .11, 328},
	Tundra: {.575, .085, 128},
	Clay:   {.585, .115, 42},
}

// poses 是每种状态的姿势。离水面多远、头朝哪，扫一眼就分得出。
var poses = map[State]Pose{
	Idle:     {},
	Thinking: {X: 3, Y: -3, Turn: 9},
	Working:  {X: -2, Y: 4, Turn: -14},
	Waiting:  {X: 3, Y: -7, Turn: 20},
	Blocked:  {Y: 15, Turn: 3},
	Done:     {Y: -2},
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
		sea.L = min(max(sea.L, .40), .60) // 太浅看不见白鲸鱼，太深看不见水
	}
	if o.State == Blocked {
		sea.C *= .25
	}
	p := Portrait{
		Name: name, Version: V2, State: o.State, Size: o.Size, Traits: t,
		Top:    lch{sea.L + .055, sea.C, sea.H}.color(),
		Bottom: lch{sea.L - .10, sea.C, sea.H}.color(),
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
	p.Layers = b.paint()
	return p, nil
}
