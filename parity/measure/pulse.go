package measure

import (
	"image"
	"math"
	"time"
)

// Beat is how something blinks.
type Beat struct {
	Shown, Hidden time.Duration
	// Fade is how long it takes to come or go, from a tenth to nine tenths.
	Fade time.Duration
}

// Pulse measures what blinks in the part at of the window, dark on light or
// light on dark, over the whole of a film. The film has to show it come and
// go twice, or the beat is zero.
func Pulse(frames []Frame, at image.Rectangle) Beat {
	if len(frames) == 0 {
		return Beat{}
	}
	// How much of it shows: how far each frame is from the one that is the
	// furthest from any other, which shows none or all of it.
	cut := make([]*Shot, len(frames))
	for i, f := range frames {
		cut[i] = f.Shot.Cut(at)
	}
	off := func(a, b *Shot) (d float64) {
		for i := range a.Pix {
			d += apart(a.Pix[i], b.Pix[i])
		}
		return d
	}
	// Half way through the film the command has long been obeyed.
	last := cut[len(cut)-1]
	level, most := make([]float64, len(cut)), 0.0
	for i := range cut {
		if frames[i].At < 500*time.Millisecond {
			continue
		}
		level[i] = off(cut[i], last)
		most = max(most, level[i])
	}
	if most == 0 {
		return Beat{}
	}
	// The plain background is even: what shows has the most ink.
	ink := func(s *Shot) (d float64) {
		for i := range s.Pix {
			d += apart(s.Pix[i], s.Pix[0])
		}
		return d
	}
	for i := range level {
		if level[i] == most {
			if ink(cut[i]) < ink(last) {
				for k := range level {
					level[k] = most - level[k]
				}
			}
			break
		}
	}
	var ups, downs, fades []time.Duration
	var low, high time.Duration // when it last was under a tenth, over nine
	for i := 1; i < len(level); i++ {
		if frames[i-1].At < 500*time.Millisecond {
			continue
		}
		a, b := level[i-1]/most, level[i]/most
		if a <= 0.1 {
			low = frames[i-1].At
		}
		if a >= 0.9 {
			high = frames[i-1].At
		}
		switch now := frames[i].At; {
		case a < 0.5 && b >= 0.5:
			ups = append(ups, now)
		case a >= 0.5 && b < 0.5:
			downs = append(downs, now)
		}
		if a < 0.9 && b >= 0.9 && low > 0 {
			fades = append(fades, frames[i].At-low)
		}
		if a > 0.1 && b <= 0.1 && high > 0 {
			fades = append(fades, frames[i].At-high)
		}
	}
	if len(ups) < 1 || len(downs) < 1 || len(ups)+len(downs) < 3 {
		return Beat{}
	}
	var beat Beat
	beat.Shown, beat.Hidden = spans(ups, downs), spans(downs, ups)
	for _, f := range fades {
		beat.Fade += f / time.Duration(len(fades))
	}
	return beat
}

// spans is the mean time from each of from to the first of to after it.
func spans(from, to []time.Duration) time.Duration {
	sum, n := time.Duration(0), 0
	for _, a := range from {
		next := time.Duration(math.MaxInt64)
		for _, b := range to {
			if b > a {
				next = min(next, b)
			}
		}
		if next < math.MaxInt64 {
			sum, n = sum+next-a, n+1
		}
	}
	return sum / time.Duration(max(n, 1))
}

// Pulled is how a list behaves when it is dragged past its end and let go.
type Pulled struct {
	Far  float64       // how far it goes, in pixels
	Back time.Duration // how long it takes from there to its place again
	Path []Step        // how far it is at each frame
}

// Track measures a pull down of the list in the part at of the window. Its
// rows are what tells how far it is: the mean of each line of pixels.
func Track(frames []Frame, at image.Rectangle) Pulled {
	var out Pulled
	var from []float64
	for _, f := range frames {
		rows := lines(f.Shot.Cut(at))
		if from == nil || f.At <= 0 {
			from = rows
		}
		best, far := math.Inf(1), 0
		for by := 0; by < len(rows)/2; by++ {
			d := 0.0
			for y := by; y < len(rows); y++ {
				d += math.Abs(rows[y] - from[y-by])
			}
			if d /= float64(len(rows) - by); d < best-1e-9 {
				best, far = d, by
			}
		}
		out.Path = append(out.Path, Step{f.At, float64(far)})
		out.Far = max(out.Far, float64(far))
	}
	left, home := time.Duration(0), time.Duration(0)
	for i, p := range out.Path {
		if p.To == out.Far {
			left = p.At
		}
		if p.To > 0 && i+1 < len(out.Path) {
			home = out.Path[i+1].At
		}
	}
	if out.Far > 0 {
		out.Back = home - left
	}
	return out
}

func lines(s *Shot) []float64 {
	out := make([]float64, s.H)
	for y := range s.H {
		for x := range s.W {
			for _, v := range s.Pix[y*s.W+x] {
				out[y] += v
			}
		}
		out[y] /= float64(3 * s.W)
	}
	return out
}
