package gallery

import (
	"errors"
	"image"

	// Has a window host the views of the system's (ui.NativeView): in a
	// program that does not link it they show nothing, and nothing says so.
	"github.com/egoist/mygo/native"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
)

// Kind is how the files of one sort show on the stage. The stage gives every
// kind the same ground, room and controls: a kind draws the file and nothing
// around it.
type Kind struct {
	// Name tells the kinds apart: the system's views of one name are kept
	// and used again.
	Name string
	// Measure tells how large the file is, read from it without drawing
	// it, away from the UI thread: the stage lays out the box it shows in
	// before anything of it comes, and the still and the file itself come
	// into that box. Nil for a kind that fills the stage's frame.
	Measure func(path string) (Measure, error)
	// Still is a picture of the file, at most px pixels on its longer side.
	// It runs away from the UI thread. For a picture it is the file itself,
	// drawn as large as the screen needs it: such a kind has no Live.
	Still func(path string, px int) (image.Image, error)
	// Live makes a view of the system's that shows files of the kind, nil
	// for a kind the still shows whole. ground is the stage's color, for a
	// view that paints its own around the file. It runs on the main thread.
	Live func(ground s.Color) Live
	// Read reads a file of a kind of ours, which draws itself (Page), away
	// from the UI thread: such a kind has no Live, and its still, if any, is
	// the strip's alone.
	Read func(path string) (Page, error)
	// Place is where a measured file lies in the stage's frame f. Nil for
	// one that fits whole: a picture no larger than its own size, what
	// plays as large as it fits.
	Place func(m Measure, f ui.Rect) ui.Rect
	// Paper lays the file on a white sheet, which the stage edges and lifts,
	// and Sheet on one of the appearance's.
	Paper, Sheet bool
	// Whole gives the file all of the stage, edge to edge, and what fingers
	// and wheels do on it: only the strip and the arrows turn from it. Such
	// a file can fill the window.
	Whole bool
	// Plain has the view come in over its bare paper: what it draws there
	// is not where its still is. The still is the strip's alone.
	Plain bool
	// Crop is a picture of a marked part of the file, away from the UI thread,
	// to go along to a whale. Nil for a kind one cannot mark parts of.
	Crop func(path string, p kit.Patch) (image.Image, error)
	// Icon is the system's icon of the file, px pixels on a side, away
	// from the UI thread: the strip and the overview show it for a file
	// with no still, or whose still could not be made. Nil for none.
	Icon func(path string, px int) (image.Image, error)
}

// Live is a view of the system's that shows one file after another.
type Live interface {
	ui.PlatformView
	// Show has the view show the file, or says why it cannot.
	Show(path string) error
	// Clear lets go of the file, to show another later.
	Clear()
	// Close lets go of the view for good, the window that showed it first
	// (parted).
	Close()
}

// parted has the window that showed a view of the system's let go of it, as
// the view closes: the window holds every view it showed until it is told,
// or closes itself.
func parted(v Live) { parting(v) }

// parting tells the windows a view closes: mygo's, but in tests.
var parting = native.Detach

// Measure is how large a file shows at its own size.
type Measure struct {
	// W and H are its own size, upright, in points: a picture's pixels at
	// the density it was made for (72 dots an inch unless it says).
	W, H float32
	// Pixels is how many pixels its longer side has.
	Pixels int
	// Dots are a picture's pixels, upright.
	Dots image.Point
	// Clear tells it has pixels one sees through, which lie on squares.
	Clear bool
	// Pages are a document's, and Tall how tall they are one under
	// another, in points, the gaps aside. W and H are of the first.
	Pages int
	Tall  float32
}

// errUnread is the still of a file that could not be read.
var errUnread = errors.New("gallery: the file could not be read")

// most is how many views of the system's of one kind a sitting keeps: the
// file that shows and the next one, the way it turns, or the one that slides
// off meanwhile. Past them, a page shows its still.
const most = 2

// views are the system's views of one kind a sitting made, in use or kept
// for the next file.
type views struct {
	make func() Live
	free []Live
	used int
}

// take is a view for a file, nil when as many as most are in use.
func (v *views) take() Live {
	if n := len(v.free); n > 0 {
		l := v.free[n-1]
		v.free = v.free[:n-1]
		v.used++
		return l
	}
	if v.used+len(v.free) >= most {
		return nil
	}
	v.used++
	return v.make()
}

// give takes back a view no page uses now.
func (v *views) give(l Live) {
	l.Clear()
	v.used--
	v.free = append(v.free, l)
}

// close lets go of the views kept. Those in use are given back first.
func (v *views) close() {
	for _, l := range v.free {
		l.Close()
	}
	v.free = nil
}
