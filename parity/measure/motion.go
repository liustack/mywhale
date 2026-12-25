package measure

import (
	"image"
	"math"
	"time"
)

// Frame is a picture of a moment of a film.
type Frame struct {
	At   time.Duration
	Shot *Shot
}

// Move is how something went from one look to another.
type Move struct {
	// Wait is how long after the command the first change shows.
	Wait time.Duration
	// Took is how long from there until it stays as it ends, within a
	// hundredth.
	Took time.Duration
	// Path is how far it is from the first look to the last, from 0 to 1, a
	// point for each frame.
	Path []Step
	// Over is how far it goes past its end and comes back.
	Over float64
}

// Step is a point of a move's path.
type Step struct {
	At time.Duration
	To float64
}

// Between 0 and 1, moved is how large a change is one, and settled how
// close to the end is there.
const (
	moved   = 0.005
	settled = 0.01
)

// Follow measures the move the frames show in the part at of the window after
// a command, which came at 0. The last frame before it is how things were,
// the last of all how they end: what else moves in the window, as a caret
// blinking, has to be outside at.
func Follow(frames []Frame, at image.Rectangle) Move {
	var m Move
	cut := make([]*Shot, len(frames))
	from := 0
	for i, f := range frames {
		cut[i] = f.Shot.Cut(at)
		if f.At <= 0 {
			from = i
		}
	}
	if len(frames)-from < 2 {
		return m
	}
	a, z := cut[from], cut[len(cut)-1]
	// Each frame is laid on the line from the first look to the last.
	whole := 0.0
	for i := range a.Pix {
		for k := range 3 {
			d := z.Pix[i][k] - a.Pix[i][k]
			whole += d * d
		}
	}
	if whole == 0 {
		return m
	}
	for i, s := range cut[from:] {
		on := 0.0
		for i := range a.Pix {
			for k := range 3 {
				on += (s.Pix[i][k] - a.Pix[i][k]) * (z.Pix[i][k] - a.Pix[i][k])
			}
		}
		m.Path = append(m.Path, Step{frames[from+i].At, on / whole})
	}
	first, last := -1, 0
	for i, p := range m.Path {
		if first < 0 && math.Abs(p.To) > moved {
			first = i
		}
		if math.Abs(p.To-1) > settled {
			last = i
		}
		m.Over = max(m.Over, p.To-1)
	}
	if first < 0 {
		return m
	}
	m.Wait = m.Path[first].At
	m.Took = m.Path[min(last+1, len(m.Path)-1)].At - m.Wait
	return m
}
