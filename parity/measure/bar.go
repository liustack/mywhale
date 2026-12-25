package measure

import (
	"image"
	"time"
)

// Bar is a scroll bar that stands on a plain page.
type Bar struct {
	Thumb image.Rectangle
	Fill  [3]float64 // of the thumb
	Track [3]float64 // beside the thumb, along the bar: the page's color without a track
}

// ReadBar finds the thumb in s, a strip along the bar whose top left pixel is
// page: what is at least half as far from the page as anything in s.
func ReadBar(s *Shot) Bar {
	page := s.At(0, 0)
	b := Bar{Fill: page, Track: page}
	far := 0.0
	for _, p := range s.Pix {
		if d := apart(p, page); d > far {
			far, b.Fill = d, p
		}
	}
	if far < visible {
		return Bar{Fill: page, Track: page}
	}
	box := image.Rectangle{Min: image.Pt(s.W, s.H)}
	for y := range s.H {
		for x := range s.W {
			if apart(s.At(x, y), page) >= far/2 {
				box.Min.X, box.Max.X = min(box.Min.X, x), max(box.Max.X, x+1)
				box.Min.Y, box.Max.Y = min(box.Min.Y, y), max(box.Max.Y, y+1)
			}
		}
	}
	b.Thumb = box
	y := box.Max.Y + 12
	if y >= s.H-12 {
		y = box.Min.Y - 12
	}
	b.Track = s.At((box.Min.X+box.Max.X)/2, y)
	return b
}

// Stay returns how long a scroll bar, in the part at of the films' frames,
// stays after it moved last until it starts to fade, and how long it fades.
func Stay(frames []Frame, at image.Rectangle) (stays, fades time.Duration) {
	type look struct {
		at, y  float64
		strong float64
	}
	most := 0.0
	var all []look
	for _, f := range frames {
		s := f.Shot.Cut(at)
		b := ReadBar(s)
		l := look{at: float64(f.At), y: float64(b.Thumb.Min.Y), strong: apart(b.Fill, s.At(0, 0))}
		most = max(most, l.strong)
		all = append(all, l)
	}
	still, fade, gone := 0.0, 0.0, 0.0
	for i, l := range all {
		if i > 0 && l.strong > most*0.9 && l.y != all[i-1].y {
			still, fade, gone = l.at, 0, 0
		}
		if still > 0 && fade == 0 && l.strong < most*0.97 {
			fade = l.at
		}
		if fade > 0 && gone == 0 && l.strong < most*0.03 {
			gone = l.at
		}
	}
	return time.Duration(fade - still), time.Duration(gone - fade)
}

// Corner returns how many pixels a red square in s, a frame of a film of a
// light window alone, is from the window's right and bottom edges: the film
// is dark where the window is not. It is not ok where the window reaches the
// film's edge, and may go on past it.
func Corner(s *Shot) (right, bottom int, ok bool) {
	red := func(p [3]float64) bool { return p[0] > 180 && p[1] < 80 && p[2] < 80 }
	light := func(p [3]float64) bool { return p[1] > 128 }
	x, y, left, top := -1, -1, s.W, s.H
	for j := range s.H {
		for i := range s.W {
			if red(s.At(i, j)) {
				x, y, left, top = max(x, i), max(y, j), min(left, i), min(top, j)
			}
		}
	}
	if x < 0 {
		return 0, 0, false
	}
	// Along its far sides: the near ones end in the window's round corner.
	edge := s.W - 1
	for edge > x && !light(s.At(edge, top)) {
		edge--
	}
	foot := s.H - 1
	for foot > y && !light(s.At(left, foot)) {
		foot--
	}
	return edge - x, foot - y, edge < s.W-1 && foot < s.H-1
}
