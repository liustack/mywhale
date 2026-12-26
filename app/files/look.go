package files

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/thumbnail"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// kind is what there is to see of a file.
type kind uint8

const (
	still kind = iota + 1 // a picture
	paper                 // the first page
	slide                 // the first slide
	film                  // a frame
	web                   // a web page, as the app saw it when it looked
)

// looks are the files that show in the conversation as a picture of what is
// in them. Words and tables are not among them: small, they are grey lines
// that say less than the name. Nothing that runs may be here either, but for web
// pages, which the system is never asked to draw: their picture is one that the
// app keeps, see Peek.Page.
var looks = map[string]kind{
	".png": still, ".jpg": still, ".jpeg": still, ".gif": still, ".heic": still, ".webp": still, ".tiff": still, ".svg": still,
	".pdf": paper,
	".key": slide, ".ppt": slide, ".pptx": slide,
	".mp4": film, ".mov": film,
	".html": web, ".htm": web,
}

func kindOf(path string) kind { return looks[strings.ToLower(filepath.Ext(path))] }

// Pictorial reports whether a file is a picture itself, which needs no name
// under it.
func Pictorial(path string) bool { return kindOf(path) == still }

// Shape is how large what is in a file is, in pixels or points. Zero is not
// known.
type Shape struct{ W, H float32 }

func (s Shape) known() bool { return s.W > 0 && s.H > 0 }

// usual is the shape kept room for when nobody measured the file.
func (k kind) usual() Shape {
	switch k {
	case paper:
		return Shape{595, 842} // A4
	case slide, film:
		return Shape{1280, 720}
	case web:
		return Shape{1280, 800} // page.Width and page.Height
	}
	return Shape{1280, 960}
}

// framed is the part of the shape that shows. What is longer than a phone's
// screen, or very wide, shows from its start.
func (s Shape) framed() Shape {
	return Shape{min(s.W, s.H*theme.LookWide), min(s.H, s.W*theme.LookTall)}
}

// within is the room of the shape inside w by h: as large as fits, never
// larger than what is in the file, never too small to hit.
func (s Shape) within(w, h float32) (float32, float32) {
	f := s.framed()
	k := min(w/f.W, h/f.H, 1)
	return max(f.W*k, min(theme.LookLeast, w)), max(f.H*k, min(theme.LookLeast, h))
}

// Room is what a picture of the file takes inside w by h. Until the file has
// been measured it is that of its kind.
func (f File) Room(w, h float32) (float32, float32) { return f.shape().within(w, h) }

func (f File) shape() Shape {
	if f.Shape.known() {
		return f.Shape
	}
	return kindOf(f.Path).usual()
}

// Measure reads the shape of a picture or of a page from the head of the
// file. It is quick enough to call while building a view.
func Measure(path string) Shape {
	if k := kindOf(path); k != still && k != paper {
		return Shape{}
	}
	w, h, ok := thumbnail.Measure(path)
	if !ok {
		return Shape{}
	}
	return Shape{float32(w), float32(h)}
}

// surveyed is the size a picture is made in only to learn its shape, and
// patience how long the system gets for one.
const (
	surveyed = 2 * theme.Look
	patience = 20 * time.Second
)

// Survey learns the shape of a file as it is handed over, for the card to
// keep room of it ever after. It has the system open the file, so it takes a
// while for a film or slides. shows is false when there is nothing to see of
// it. A zero shape that shows is one that could not be told in time.
func Survey(ctx context.Context, path string) (shape Shape, shows bool) {
	if k := kindOf(path); k == 0 || k == web || sight(path).Runs {
		return Shape{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	img, err := thumbnail.Make(ctx, thumbnail.Request{Path: path, Width: surveyed, Height: surveyed})
	if err != nil {
		return Shape{}, !errors.Is(err, thumbnail.ErrNone)
	}
	if s := Measure(path); s.known() {
		return s, true
	}
	at := img.Bounds()
	return Shape{float32(at.Dx()), float32(at.Dy())}, true
}

// Draw has the system make a picture of what is in a file, for Peek.Draw.
func Draw(ctx context.Context, path string, w, h, scale float32) (*image.RGBA, error) {
	return thumbnail.Make(ctx, thumbnail.Request{Path: path, Width: w, Height: h, Scale: scale})
}

// Learn finds out the shape of a file that Measure cannot tell, and hands it
// to then if there is one.
func (k *Peek) Learn(f File, then func(Shape)) {
	c, path := ui.Current(), f.Local()
	k.Beside(func() {
		if IsPage(path) || sight(path).Runs {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		defer cancel()
		img, err := k.Draw(ctx, path, surveyed, surveyed, 1)
		if err != nil {
			return // it is sent without, and the usual room is kept for it
		}
		at := img.Bounds()
		c.Post(func() { then(Shape{float32(at.Dx()), float32(at.Dy())}) })
	})
}
