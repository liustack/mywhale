package gallery

import (
	"archive/zip"
	"encoding/xml"
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// Quick Look fits a slide in its view, and draws it into a picture of whole
// pixels: what is left of the last of them, right of the slide or above it, it
// leaves dark, a line down the slide's edge. In a view the slide fits on whole
// points there is none. So a presentation's sheet is a few points smaller than the
// frame.

// slideGive is how many points smaller the sheet may be. Mostly it is under ten: some
// lengths miss by the rounding of floating point alone, which shows a line too.
const slideGive = 40

// measureSlides is how large the slides of a presentation are, in points. Of one
// that does not say it, or not where we read it, they are as those of a new one:
// sixteen to nine, in whose sheet slides of four to three have no line either.
func measureSlides(path string) (Measure, error) {
	m := Measure{W: 960, H: 540}
	z, err := zip.OpenReader(path)
	if err != nil {
		return m, nil // an old .ppt, or a file Quick Look tells of itself
	}
	defer z.Close()
	f, err := z.Open("ppt/presentation.xml")
	if err != nil {
		return m, nil
	}
	defer f.Close()
	var says struct {
		Size struct {
			W float32 `xml:"cx,attr"`
			H float32 `xml:"cy,attr"`
		} `xml:"sldSz"`
	}
	const emus = 12700 // in a point
	if xml.NewDecoder(f).Decode(&says) == nil && says.Size.W > 0 && says.Size.H > 0 {
		m.W, m.H = says.Size.W/emus, says.Size.H/emus
	}
	return m, nil
}

// slidesIn is where the sheet of a presentation lies in the frame f: all of it but
// what has a slide end on whole points. A slide that is not of whole points itself,
// as none of the sizes PowerPoint offers, gets as near as it can.
func slidesIn(m Measure, f ui.Rect) ui.Rect {
	const edges = 2 * theme.Hairline // the sheet's, around the view
	w, h := math.Floor(float64(f.W-edges)), math.Floor(float64(f.H-edges))
	// fit is how long the side of the view is that the slide's side fills, at most
	// long, for the slide's other side to end on a point too.
	fit := func(long, side, other float64) float64 {
		best, left := long, math.Inf(1)
		for try := long; try > max(long-slideGive, 0); try-- {
			by := try / side
			// As Quick Look counts, its rounding too: the conversions keep the
			// products from being fused into what follows.
			one, two := float64(side*by), float64(other*by)
			over := math.Ceil(one) - try + math.Ceil(two) - two
			if over < left {
				best, left = try, over
			}
		}
		return best
	}
	if sw, sh := float64(m.W), float64(m.H); h/sh <= w/sw {
		h = fit(h, sh, sw)
	} else {
		w = fit(w, sw, sh)
	}
	out := ui.Rect{W: float32(w) + edges, H: float32(h) + edges}
	out.X, out.Y = f.X+float32(math.Floor(float64(f.W-out.W)/2)), f.Y+float32(math.Floor(float64(f.H-out.H)/2))
	return out
}
