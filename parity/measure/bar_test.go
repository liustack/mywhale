package measure_test

import (
	"image"
	"testing"
	"time"

	"github.com/liustack/mywhale/parity/measure"
)

// A scroll bar is found on its page, with its track or without.
func TestBar(t *testing.T) {
	at := image.Rect(40, 20, 52, 90)
	b := measure.ReadBar(box(plain(60, 200), at, 6, 1))
	if b.Thumb != at || b.Fill != ink || b.Track != white {
		t.Errorf("without a track: %+v, want a thumb at %v", b, at)
	}
	s := plain(60, 200)
	pale := [3]float64{240, 240, 240}
	for y := 6; y < 194; y++ {
		for x := 40; x < 52; x++ {
			s.Pix[y*s.W+x] = pale
		}
	}
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for x := at.Min.X; x < at.Max.X; x++ {
			s.Pix[y*s.W+x] = ink
		}
	}
	if b := measure.ReadBar(s); b.Thumb != at || b.Fill != ink || b.Track != pale {
		t.Errorf("with a track: %+v, want a thumb at %v on %v", b, at, pale)
	}
	if b := measure.ReadBar(plain(60, 200)); !b.Thumb.Empty() {
		t.Errorf("no bar: %+v", b)
	}
}

// How far a red square is from the edges of a window that shrank: the film
// shows black where the window no longer is.
func TestCorner(t *testing.T) {
	s := plain(200, 100)
	for y := range s.H {
		for x := range s.W {
			switch {
			case x >= 180 || y >= 90:
				s.Pix[y*s.W+x] = [3]float64{}
			case x >= 130 && x < 150 && y >= 50 && y < 70:
				s.Pix[y*s.W+x] = [3]float64{252, 6, 5}
			}
		}
	}
	right, bottom, ok := measure.Corner(s)
	if !ok || right != 30 || bottom != 20 {
		t.Errorf("the square is %d and %d from the edges, %v; want 30 and 20", right, bottom, ok)
	}
	if _, _, ok := measure.Corner(plain(50, 50)); ok {
		t.Error("found a square where none is")
	}
}

// A bar that comes at once, stops moving, stays, and fades.
func TestStay(t *testing.T) {
	var film []measure.Frame
	for ms := 0; ms <= 1200; ms += 10 {
		y := 20 + min(ms, 160)/4
		a := 1 - min(max(float64(ms-660)/250, 0), 1)
		s := box(plain(60, 200), image.Rect(40, y, 52, y+60), 0, 1)
		for i, p := range s.Pix {
			for k := range 3 {
				s.Pix[i][k] = 255 - (255-p[k])*a
			}
		}
		film = append(film, measure.Frame{At: time.Duration(ms) * time.Millisecond, Shot: s})
	}
	stays, fades := measure.Stay(film, image.Rect(30, 0, 60, 200))
	if d := stays - 500*time.Millisecond; d.Abs() > 30*time.Millisecond {
		t.Errorf("stays %v, want about 500 ms", stays)
	}
	if d := fades - 250*time.Millisecond; d.Abs() > 40*time.Millisecond {
		t.Errorf("fades %v, want about 250 ms", fades)
	}
}
