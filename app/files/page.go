package files

import (
	"bytes"
	"errors"
	"hash/fnv"
	"image"
	"image/draw"
	_ "image/jpeg"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// A web page is the one thing that runs and is looked at all the same: here it
// runs shut off from everything. Its picture is the one the app took when it last
// looked, so a card never runs a page.

// IsPage reports whether a file is a web page.
func IsPage(path string) bool { return kindOf(path) == web }

// Page is what was last seen of a web page. The zero value is that nobody looked.
type Page struct {
	Seen    bool   // it was drawn, with faults or without
	Picture []byte // nil without one
	// Size and Modified are of the file that was seen.
	Size     int64
	Modified time.Time
}

// Opening is a web page about to be opened.
type Opening struct {
	File
	// Seen says that what became of the page as it is now is known already.
	Seen bool
	// Picture is of the page as it is now, nil without one.
	Picture *ui.Bitmap
	// From says where that picture is drawn, if it is.
	From func() (ui.Rect, bool)
	// Back gives the keyboard back to what was pressed.
	Back func()
}

// sight looks at a file, and for a web page also at what was seen of it.
func (k *Peek) sight(f File) Sight {
	out := sight(f.Local())
	if IsPage(f.Path) && out.Here {
		if p := k.page(f, out); p.Picture != nil {
			h := fnv.New64a()
			h.Write(p.Picture)
			out.seen = max(h.Sum64(), 1)
		}
	}
	return out
}

// page is what was seen of a page as it is now, and nothing when that was of
// another version of the file.
func (k *Peek) page(f File, now Sight) Page {
	if k.Page == nil || f.Whale == 0 {
		return Page{}
	}
	if p := k.Page(f.Whale, f.Local()); p.Size == now.Size && p.Modified.Equal(now.Modified) {
		return p
	}
	return Page{}
}

var errUnseen = errors.New("files: there is no picture of this page")

// pictured gives the picture of a page as it was at of.
func (k *Peek) pictured(f File, of version) (*image.RGBA, error) {
	if of.seen == 0 {
		return nil, errUnseen
	}
	return k.page(f, Sight{Size: of.size, Modified: time.Unix(0, of.modified)}).image()
}

func (p Page) image() (*image.RGBA, error) {
	if p.Picture == nil {
		return nil, errUnseen
	}
	img, _, err := image.Decode(bytes.NewReader(p.Picture))
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
	draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	return out, nil
}

func (k *Peek) runs(f File) bool { return k.Run != nil && IsPage(f.Path) }

// look opens a page here, out of its picture where that is drawn.
func (k *Peek) look(f File, from ui.Element) {
	path, pressed := f.Local(), k.pressed
	k.pressed = ui.Element{}
	k.check(f, func() func(Sight) {
		now := sight(path)
		p := k.page(f, now)
		img, err := p.image()
		return func(s Sight) {
			if s.Runs {
				k.reveal(f)
				return
			}
			o := Opening{File: f, Seen: p.Seen, From: func() (ui.Rect, bool) { return k.face(path, from) }, Back: func() {
				if pressed.Valid() {
					pressed.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
				}
			}}
			if err == nil {
				o.Picture = ui.NewBitmap(img)
			}
			k.Run(o)
		}
	})
}

// OpenPage opens a web page Show turned to in its viewer here, as the whale that
// handed it over handed it.
func (k *Peek) OpenPage(path string) {
	f, ok := k.shown[path]
	if !ok {
		panic("files: OpenPage of a page Show was not given: " + path)
	}
	k.look(f, ui.Element{})
}

// face is where a picture of the file is drawn, first of all the one pressed.
func (k *Peek) face(path string, pressed ui.Element) (ui.Rect, bool) {
	els := k.faces[path]
	switch {
	case slices.Contains(els, pressed):
		return pressed.Bounds(), true
	case len(els) > 0:
		return els[len(els)-1].Bounds(), true
	}
	return ui.Rect{}, false
}

// browse opens a page in the browser, where nothing keeps it in. Only the user
// asks for that.
func (k *Peek) browse(f File) {
	k.check(f, func() func(Sight) {
		return func(s Sight) {
			if s.Runs {
				k.reveal(f)
				return
			}
			kit.Tell(locales.CommonNotOpened(), k.Browse(f.Local()))
		}
	})
}
