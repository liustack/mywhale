package pages

import (
	"image"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Kind is how the gallery shows the web page f among a whale's other files. The
// page runs while it is the one that shows, and only then. Beside it, and in the
// strip, is its picture.
func (v *Viewer) Kind(f files.File) gallery.Kind {
	return gallery.Kind{Name: "web", Whole: true,
		Read: func(string) (gallery.Page, error) {
			img, seen, err := v.Peek.Pictured(f)
			o := files.Opening{File: f, Seen: seen}
			if err == nil {
				o.Picture = ui.NewBitmap(img)
			}
			return &sheet{v: v, opened: opened{Opening: o}}, nil
		},
		Still: func(string, int) (image.Image, error) {
			img, _, err := v.Peek.Pictured(f)
			return img, err
		}}
}

// sheet is a web page in the gallery.
type sheet struct {
	v *Viewer
	opened
	on *visit // made as it is first drawn
}

func (p *sheet) visit() *visit {
	if p.on == nil {
		p.on = p.opened.visit()
	}
	return p.on
}

func (p *sheet) View(h gallery.Here) {
	v, it := p.v, p.visit()
	it.back = h.Back
	ui.Watch(h.Showing, func(on, was bool) {
		switch {
		case on && it.run == nil:
			v.start(it)
		case was:
			v.c.TakeKeyboard()
			h.Back()
		}
	})
	ui.OnCleanup(func() { v.over(it) })
	cover := v.cover(it, func() bool { return !h.Showing() }, v.over)
	pane := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip), s.Background(theme.Canvas)).
		// The keys a page has no use for are no keys of the gallery, but for those
		// that leave the page: Space at its end would close it. What is typed to
		// find something in its source is taken by nobody, or it types nothing.
		OnKey(func(k ui.KeyEvent) bool {
			return k.Mods == 0 && !v.c.FocusTakesText() && k.Key != ui.KeyEscape && k.Key != ui.KeyLeft && k.Key != ui.KeyRight
		})
	size := pane.Size()
	pane.Children(func() { v.screen(it, cover, size.Get, nil) })
}

func (p *sheet) Says()  { p.v.says(p.visit()) }
func (p *sheet) Tools() { p.v.tools(p.visit()) }

func (p *sheet) HasSource() bool   { return p.visit().text.Get() != nil }
func (p *sheet) ShowsSource() bool { return p.visit().written() != nil }
func (p *sheet) ToggleSource() {
	if ui.Untrack(p.HasSource) {
		p.v.turn(p.visit())
	}
}
func (p *sheet) Search() { p.visit().search() }

func (p *sheet) Chosen() bool        { return p.visit().chosen() }
func (p *sheet) Point()              { p.visit().point() }
func (p *sheet) Reach(q kit.Pointed) { p.visit().reach(q) }

func (p *sheet) Keep() any     { return p.on != nil && p.on.source.Peek() }
func (p *sheet) Restore(v any) { p.source = v.(bool) }
