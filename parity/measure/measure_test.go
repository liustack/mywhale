package measure_test

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/liustack/mywhale/parity/measure"
)

var (
	white = [3]float64{255, 255, 255}
	ink   = [3]float64{20, 32, 43}
)

func plain(w, h int) *measure.Shot {
	s := &measure.Shot{W: w, H: h, Pix: make([][3]float64, w*h)}
	for i := range s.Pix {
		s.Pix[i] = white
	}
	return s
}

// box draws a box with round corners, r pixels, smoothed over soft pixels.
func box(s *measure.Shot, at image.Rectangle, r, soft float64) *measure.Shot {
	for y := range s.H {
		for x := range s.W {
			dx := max(float64(at.Min.X)+r-(float64(x)+0.5), float64(x)+0.5-(float64(at.Max.X)-r), 0)
			dy := max(float64(at.Min.Y)+r-(float64(y)+0.5), float64(y)+0.5-(float64(at.Max.Y)-r), 0)
			a := min(max((r-math.Hypot(dx, dy))/soft+0.5, 0), 1)
			for k := range 3 {
				s.Pix[y*s.W+x][k] = white[k] + (ink[k]-white[k])*a
			}
		}
	}
	return s
}

func TestLook(t *testing.T) {
	at := image.Rect(10, 8, 70, 48)
	l := measure.Of(box(plain(80, 60), at, 12, 1), white)
	if l.Box != at {
		t.Errorf("box %v, want %v", l.Box, at)
	}
	if math.Abs(l.Radius-12) > 0.6 {
		t.Errorf("radius %.2f, want 12", l.Radius)
	}
	if l.Fill != ink {
		t.Errorf("fill %v, want %v", l.Fill, ink)
	}
	if none := measure.Of(plain(20, 20), white); !none.Box.Empty() || none.Ink != 0 {
		t.Errorf("an empty picture measures %+v", none)
	}
}

func TestBlurIsSofter(t *testing.T) {
	at := image.Rect(10, 10, 40, 40)
	sharp, blurred := measure.Of(box(plain(50, 50), at, 15, 1), white), measure.Of(box(plain(50, 50), at, 15, 4), white)
	if blurred.Soft <= sharp.Soft || blurred.Steep >= sharp.Steep {
		t.Errorf("blurred: soft %.3f, steep %.3f. Sharp: %.3f, %.3f", blurred.Soft, blurred.Steep, sharp.Soft, sharp.Steep)
	}
}

func TestBetweenFindsTheShift(t *testing.T) {
	a := box(plain(60, 60), image.Rect(10, 10, 40, 40), 8, 1)
	b := box(plain(60, 60), image.Rect(12, 9, 42, 39), 8, 1)
	if g := measure.Between(a, b, white, 3); g.Shift != image.Pt(2, -1) || g.Mean != 0 || g.Most != 0 {
		t.Errorf("%+v, want a shift of (2,-1) and no difference", g)
	}
	c := box(plain(60, 60), image.Rect(10, 10, 44, 40), 8, 1)
	if g := measure.Between(a, c, white, 3); g.Mean == 0 {
		t.Error("a wider box is no different")
	}
}

func TestFollow(t *testing.T) {
	// The left half moves. On the right a caret blinks, which is no part of it.
	moving := image.Rect(0, 0, 4, 4)
	at := func(i int, to float64) *measure.Shot {
		s := plain(8, 4)
		for p := range s.Pix {
			for k := range 3 {
				s.Pix[p][k] = 100 + 100*to
				if p%8 >= 4 {
					s.Pix[p][k] = float64(i % 2 * 255)
				}
			}
		}
		return s
	}
	// What ended before the command, at 0, is no part of it either.
	film := []measure.Frame{{At: -20 * time.Millisecond, Shot: at(1, 0.7)}}
	for i, to := range []float64{0, 0, 0, 0.3, 0.8, 1.1, 1.02, 1, 1} {
		film = append(film, measure.Frame{At: time.Duration(i-1) * 10 * time.Millisecond, Shot: at(i, to)})
	}
	m := measure.Follow(film, moving)
	if m.Wait != 20*time.Millisecond || m.Took != 40*time.Millisecond || math.Abs(m.Over-0.1) > 1e-9 {
		t.Errorf("waited %v, took %v, went %.2f over: want 20ms, 40ms, 0.10", m.Wait, m.Took, m.Over)
	}
	if still := measure.Follow(film[1:3], moving); still.Took != 0 || still.Path != nil {
		t.Errorf("nothing moved, yet %+v", still)
	}
}

func TestPulse(t *testing.T) {
	film := func(level func(ms int) float64) (out []measure.Frame) {
		for ms := 0; ms < 3000; ms += 10 {
			s := plain(8, 8)
			for y := 1; y < 7; y++ {
				for k := range 3 {
					s.Pix[y*8+3][k] = 255 * (1 - level(ms))
				}
			}
			out = append(out, measure.Frame{At: time.Duration(ms) * time.Millisecond, Shot: s})
		}
		return out
	}
	near := func(a time.Duration, ms int) bool {
		return (a - time.Duration(ms)*time.Millisecond).Abs() <= 20*time.Millisecond
	}
	hard := measure.Pulse(film(func(ms int) float64 {
		if ms%900 < 500 {
			return 1
		}
		return 0
	}), image.Rect(0, 0, 8, 8))
	if !near(hard.Shown, 500) || !near(hard.Hidden, 400) || !near(hard.Fade, 10) {
		t.Errorf("%+v, want 500 ms shown, 400 hidden, no fade", hard)
	}
	soft := measure.Pulse(film(func(ms int) float64 {
		at := float64(ms % 1000)
		return min(max(min(at/200, (700-at)/200), 0), 1)
	}), image.Rect(0, 0, 8, 8))
	if !near(soft.Shown, 500) || !near(soft.Hidden, 500) || !near(soft.Fade, 160) {
		t.Errorf("%+v, want 500 ms shown, 500 hidden, 160 to fade", soft)
	}
	if still := measure.Pulse(film(func(int) float64 { return 1 }), image.Rect(0, 0, 8, 8)); still != (measure.Beat{}) {
		t.Errorf("nothing blinks, yet %+v", still)
	}
}

func TestTrack(t *testing.T) {
	var film []measure.Frame
	for i, down := range []int{0, 0, 4, 9, 9, 9, 5, 2, 0, 0} {
		s := plain(4, 60)
		for _, row := range []int{3, 11, 24, 40} { // rows no two of which are as far apart
			for x := range 4 {
				s.Pix[(row+down)*4+x] = [3]float64{}
			}
		}
		film = append(film, measure.Frame{At: time.Duration(i-1) * 10 * time.Millisecond, Shot: s})
	}
	if m := measure.Track(film, image.Rect(0, 0, 4, 60)); m.Far != 9 || m.Back != 30*time.Millisecond || m.Path[2].To != 4 {
		t.Errorf("%+v, want 9 pixels, 30 ms back", m)
	}
}
