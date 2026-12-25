package measure

import (
	"image"
	"math"
	"time"
)

// Turn is how a spinner of eight spokes turns.
type Turn struct {
	Period time.Duration
	// Deep and Faint are how much ink the darkest spoke and the faintest have
	// at their extremes: one is black on light, or white on dark.
	Deep, Faint float64
}

const spokes = 8

// Turning measures the spinner in the part at of the window. The film has to
// show more than a turn, or the period is zero.
func Turning(frames []Frame, at image.Rectangle) Turn {
	var cut []*Shot
	box := image.Rectangle{}
	for _, f := range frames {
		c := f.Shot.Cut(at)
		cut = append(cut, c)
		box = box.Union(Of(c, c.At(0, 0)).Box)
	}
	if box.Empty() {
		return Turn{}
	}
	back := cut[0].At(0, 0)[0]
	full := back // black on light
	if back < 128 {
		full = 255 - back
	}
	cx, cy := float64(box.Min.X+box.Max.X)/2, float64(box.Min.Y+box.Max.Y)/2
	reach := float64(max(box.Dx(), box.Dy())) * (0.5 - 5.0/32) // half way along a spoke
	out := Turn{Faint: 1}
	var levels [spokes][]float64
	for i := range spokes {
		a := float64(i) * 2 * math.Pi / spokes
		x, y := int(cx+reach*math.Sin(a)), int(cy-reach*math.Cos(a))
		for _, c := range cut {
			most := 0.0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					most = max(most, math.Abs(c.At(x+dx, y+dy)[0]-back)/full)
				}
			}
			levels[i] = append(levels[i], most)
			out.Deep, out.Faint = max(out.Deep, most), min(out.Faint, most)
		}
	}
	// A spoke darkens at once when the head comes to it, and fades slowly: from
	// one darkening to the next is a turn.
	half, sum, n := (out.Deep+out.Faint)/2, time.Duration(0), 0
	for _, l := range levels {
		last := time.Duration(-1)
		for i := 1; i < len(l); i++ {
			if l[i-1] >= half || l[i] < half {
				continue
			}
			if last >= 0 {
				sum, n = sum+frames[i].At-last, n+1
			}
			last = frames[i].At
		}
	}
	if n > 0 {
		out.Period = sum / time.Duration(n)
	}
	return out
}
