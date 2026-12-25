package measure

import "image"

// Shade is the shadow around a window: how many pixels it goes out from the
// window on each side, how strong it is close to the window's foot and a way
// below, out of one, and how round the window's upper left corner is, in
// pixels.
type Shade struct {
	Left, Top, Right, Bottom int
	Near, Away               float64
	Corner                   int
}

// ReadShade measures the shadow in a picture of a window alone, clear where
// neither the window nor its shadow is. Near is 2 pixels below the window and
// Away 40.
func ReadShade(img image.Image) Shade {
	b := img.Bounds()
	at := func(x, y int) float64 {
		if !image.Pt(x, y).In(b) {
			return 0
		}
		_, _, _, a := img.At(x, y).RGBA()
		return float64(a) / 0xffff
	}
	// reach walks from the middle of the window to its edge, and on to where
	// its shadow ends.
	reach := func(dx, dy int) (edge, end int) {
		x, y := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
		for ; at(x+edge*dx, y+edge*dy) > 0.99; edge++ {
		}
		for end = edge; at(x+end*dx, y+end*dy) > 0.01; end++ {
		}
		return edge, end
	}
	var s Shade
	left, l := reach(-1, 0)
	right, r := reach(1, 0)
	up, t := reach(0, -1)
	down, f := reach(0, 1)
	s.Left, s.Right, s.Top, s.Bottom = l-left, r-right, t-up, f-down
	x, y := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
	s.Near, s.Away = at(x, y+down+2), at(x, y+down+40)
	// Along the window's first row, the corner is what is not opaque yet.
	for s.Corner = 0; at(x-left+1+s.Corner, y-up+2) < 0.99; s.Corner++ {
	}
	return s
}
