package measure

import (
	"image"
	"math"
	"testing"
	"time"
)

// spinner draws eight spokes of which the one the head is at is the deepest.
func spinner(at time.Duration, turn time.Duration, deep, faint float64) *Shot {
	const w = 48
	s := &Shot{W: w, H: w, Pix: make([][3]float64, w*w)}
	head := float64(at%turn) / float64(turn) * 8
	for y := range w {
		for x := range w {
			dx, dy := float64(x)+0.5-w/2, float64(y)+0.5-w/2
			r, ink := math.Hypot(dx, dy), 0.0
			for i := range 8 {
				a := float64(i) * math.Pi / 4
				along, across := dx*math.Sin(a)-dy*math.Cos(a), dx*math.Cos(a)+dy*math.Sin(a)
				if along > 6 && r < 16 && math.Abs(across) <= 2 {
					behind := math.Mod(head-float64(i)+8, 8)
					ink = faint + (deep-faint)*(1-behind/8)
				}
			}
			v := 255 * (1 - ink)
			s.Pix[y*w+x] = [3]float64{v, v, v}
		}
	}
	return s
}

func TestTurning(t *testing.T) {
	var film []Frame
	for at := time.Duration(0); at < 2*time.Second; at += 17 * time.Millisecond {
		film = append(film, Frame{At: at, Shot: spinner(at, 800*time.Millisecond, 0.4, 0.05)})
	}
	got := Turning(film, image.Rect(0, 0, 48, 48))
	if d := (got.Period - 800*time.Millisecond).Abs(); d > 20*time.Millisecond {
		t.Errorf("a turn takes %v, want 800 ms", got.Period)
	}
	if math.Abs(got.Deep-0.4) > 0.02 || math.Abs(got.Faint-0.05) > 0.02 {
		t.Errorf("spokes from %.2f to %.2f, want 0.05 to 0.40", got.Faint, got.Deep)
	}
}

func TestTurningOfNothing(t *testing.T) {
	still := &Shot{W: 48, H: 48, Pix: make([][3]float64, 48*48)}
	if got := Turning([]Frame{{Shot: still}, {At: time.Second, Shot: still}}, image.Rect(0, 0, 48, 48)); got != (Turn{}) {
		t.Errorf("an empty film turns: %+v", got)
	}
}
