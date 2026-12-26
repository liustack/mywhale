package gallery

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// above is the gallery's place in the window's stack: over the bars and the
// panels, which go up to 4.
const above = 9

// looks are the colors of what floats on the stage, of the trial's stage.
type looks struct{ ground, ink, soft, hover, held s.Color }

func (sit *sitting) looks() looks {
	if sit.v.o.Trial.NightStage {
		return looks{theme.StageNight, theme.NightInk, theme.NightSoft, theme.NightHover, theme.NightHeld}
	}
	return looks{theme.Stage, theme.Label, theme.Secondary, theme.Hover, theme.Held}
}

// ground is the stage's color as it is now, for the views of the system's
// that paint their own around a file.
func (sit *sitting) ground() s.Color {
	light, dark, ok := sit.looks().ground.Pair()
	if !ok || !sit.c.Theme().Dark {
		return light
	}
	return dark
}

// View is the gallery, over all of the window it is laid out last in. It
// draws nothing while closed.
func (v *Viewer) View() {
	ui.OnCleanup(func() {
		if sit := v.now.Peek(); sit != nil {
			sit.end()
		}
	})
	ui.DynamicOn(v.now.Get, func(sit *sitting) {
		if sit == nil {
			return
		}
		ui.OnCleanup(sit.end)
		sit.animate()
		sit.stage()
	})
}

func (sit *sitting) stage() {
	fill := s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0))
	look := sit.looks()
	root := ui.Box().Style(fill, s.ZIndex(above), s.Overflow(s.Clip)).Focusable().FocusRing(false).AutoFocus().
		Label(func() string { return filepath.Base(sit.paths[sit.at.Get()]) }).
		OnKey(sit.key).OnScroll(sit.scroll).OnPinch(sit.pinch).
		OnPointerMove(func(x, y float32) {
			sit.near.Set(sit.edge(x))
			if p := (ui.Point{X: x, Y: y}); p != sit.pointer { // the window tells it again as what is under it changes
				sit.pointer = p
				sit.poke(true)
			}
		})
	sit.root = root
	root.Children(func() {
		// The stage, which a click beside the file falls through to.
		ui.Box().Style(fill, s.Background(look.ground), ui.LiveOpacity(sit.light)).OnClick(sit.blank)
		pager := ui.Box().PassThrough(true).Style(fill, ui.LivePose(func() s.Transform {
			return s.Transform{X: -sit.pos.Get() * sit.stride()}
		}), ui.LiveOpacity(func() float32 {
			if sit.growing.Get() {
				return 1
			}
			return sit.light.Get()
		}))
		pager.Children(func() {
			ui.For(sit.around, func(i int) int { return i }, func(i int) { sit.page(i) })
		})
		sit.controls(look)
		sit.pageNote()
		sit.overview(look)
		sit.infoPanel()
	})
	sit.watchDisk()
	ui.AfterFrame(sit.soon)
}

// around are the files laid out on the stage: those near the one that shows.
func (sit *sitting) around() []int {
	at := sit.at.Get()
	var out []int
	for i := max(at-2, 0); i <= min(at+2, len(sit.paths)-1); i++ {
		out = append(out, i)
	}
	return out
}

// frame is the room a file shows in, in its page: all but a margin, the bar
// above and the strip below, which stay out of it as they come and go.
func (sit *sitting) frame() ui.Rect {
	size := sit.c.Size().Get()
	return ui.Rect{X: theme.StageMargin, Y: theme.BarHeight, W: size.Width - 2*theme.StageMargin, H: size.Height - theme.BarHeight - stripRoom}
}

// stripRoom is how high the strip and the margin around it are.
const stripRoom = theme.StripCell*theme.StripGrow + 2*theme.MD

// box is where the file i shows in its page: as large as the frame, for a
// file in a view of the system's, and as large as it is at most, for a
// picture, fitted in the frame. A picture's is known as it is measured,
// before anything of it comes, and stays as its still comes and sharpens.
func (sit *sitting) box(l *leaf) ui.Rect {
	f := sit.frame()
	if l.kind.Read != nil || l.kind.Live != nil && l.kind.Measure == nil {
		return f
	}
	m := l.size.Get()
	if m.W <= 0 || m.H <= 0 {
		still := l.still.Get()
		if still == nil || l.kind.Live != nil {
			return f
		}
		// A kind that does not measure: its still is as large as it is.
		w, h := ui.ImageSize(still)
		scale := sit.c.Scale().Get()
		m.W, m.H = w/scale, h/scale
	}
	return placed(l.kind, m, f)
}

// placed is where a measured file of a kind lies in the frame f.
func placed(k Kind, m Measure, f ui.Rect) ui.Rect {
	if k.Place != nil {
		return k.Place(m, f)
	}
	by := min(f.W/m.W, f.H/m.H)
	if k.Live == nil {
		by = min(by, 1) // a small picture is not blown up; a small video is
	}
	w, h := m.W*by, m.H*by
	return ui.Rect{X: f.X + (f.W-w)/2, Y: f.Y + (f.H-h)/2, W: w, H: h}
}

// what is what a page shows of its file.
type what struct {
	failed  bool
	missing bool
	live    Live
	still   *ui.Bitmap
	drawn   Page
	sized   bool // the box has the file's own shape, if it has one
	late    bool
}

func (sit *sitting) page(i int) {
	l := sit.leafOf(i)
	l.z = newZoom()
	// late tells the file kept the stage waiting.
	l.cover = ui.NewAnimated(1, theme.Fade)
	late := ui.NewSignal(false)
	ui.OnCleanup(sit.c.After(theme.SpinnerWait, func() { late.Set(true) }))
	var hold func()
	ui.Watch(l.live.Get, func(v, _ Live) {
		if hold != nil {
			hold()
		}
		if v == nil {
			l.cover.Jump(1)
			return
		}
		fade := func() { hold = sit.c.After(theme.StillHold, func() { l.cover.Animate(0, theme.Fade) }) }
		r, ok := v.(Readier)
		if !ok {
			fade()
			return
		}
		// A view that tells when it drew: the hold starts then.
		var wait func()
		wait = func() {
			if r.Ready() {
				fade()
				return
			}
			hold = sit.c.After(readyLook, wait)
		}
		wait()
	})
	ui.OnCleanup(func() {
		if hold != nil {
			hold()
		}
	})
	at := func() ui.Rect { return sit.box(l) }
	// The page's cell, which a picture zoomed in stays within as it turns.
	cell := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Overflow(s.Clip),
		s.Left(func() s.Length { return s.Px(float32(i) * sit.stride()) }),
		s.Width(func() s.Length { return s.Px(sit.c.Size().Get().Width) }), s.Height(func() s.Length { return s.Px(sit.c.Size().Get().Height) }))
	cell.Children(func() {
		content := ui.Box().Style(s.Position(s.Absolute),
			s.Left(func() s.Length { return s.Px(at().X) }), s.Top(func() s.Length { return s.Px(at().Y) }),
			s.Width(func() s.Length { return s.Px(at().W) }), s.Height(func() s.Length { return s.Px(at().H) }))
		content.Style(ui.LivePose(func() s.Transform { return sit.grow(i, at()) }))
		content.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerRelease || ev.Clicks != 2 {
				return
			}
			if sit.v.o.Trial.DoubleCloses {
				sit.leave()
				return
			}
			sit.double(i)
		}).OnClick(func() {}) // a click on the file is not one beside it
		content.Children(func() { sit.shows(l, late) })
	})
}

// shows is what a page shows of its file: why it cannot, the view of the
// system's with the still over it a while, the still, or a spinner once it
// kept the stage waiting.
func (sit *sitting) shows(l *leaf, late *ui.Signal[bool]) {
	i := l.i
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	over := s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0))
	radius := theme.PictureEdge
	if l.kind.Paper {
		radius = 0
	}
	ui.DynamicOn(func() what {
		w := what{failed: l.failed.Get() != nil, missing: i == sit.at.Get() && sit.missing.Get(), live: l.live.Get(), still: l.still.Get(), drawn: l.drawn.Get()}
		w.sized = l.kind.Measure == nil || l.size.Get().W > 0
		w.late = w.live == nil && w.still == nil && w.drawn == nil && late.Get() // the spinner comes after, should nothing else
		return w
	}, func(w what) {
		switch {
		case w.missing:
			sit.card(i, true)
		case w.failed:
			sit.card(i, false)
		case w.drawn != nil:
			sit.sheet(l, func() {
				h := Here{Open: func() { sit.open(i) }, Reveal: func() { sit.reveal(i) }, Back: func() { sit.root.Focus() }}
				if web := sit.v.o.Web; web != nil {
					h.Web = func() {
						path := sit.paths[i]
						sit.leave()
						web(path)
					}
				}
				w.drawn.View(h)
			})
		case w.live != nil:
			sit.sheet(l, func() {
				// A click on it is its element's alone: the element takes
				// the press, and what is around it hears nothing of it.
				ui.NativeView(w.live).Style(fill).FocusRing(false).OnClick(func() { sit.clicked(i) })
				switch {
				case l.kind.Plain:
					paper, _, _ := sit.papers(l)
					ui.Box().AccessHidden(true).PassThrough(true).Style(over, s.Background(paper), ui.LiveOpacity(l.cover))
				case w.still != nil:
					sit.stillOf(l, w.still, s.Radius(radius), ui.LiveOpacity(l.cover))
				}
				if p, ok := w.live.(Player); ok && w.sized {
					sit.filmBar(p)
				}
				if f, ok := w.live.(Finder); ok {
					sit.findBar(l, f)
				}
			})
		case w.still != nil:
			// A picture zooms and moves on its own layer, over its squares.
			ui.Box().Style(fill, ui.LivePose(l.z.pose)).Children(func() {
				sit.sheet(l, func() {
					if l.size.Peek().Clear {
						sit.checkers()
					}
					sit.stillOf(l, w.still, s.Radius(radius))
				})
			})
		case w.late:
			sit.sheet(l, func() {
				ui.Box().Style(fill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Spinner().Label(locales.GalleryLoading()).Style(s.TextColor(sit.looks().soft))
				})
			})
		case l.kind.Paper || l.kind.Sheet:
			sit.sheet(l, func() {})
		}
	})
}

// clicked is a click on a file in a view of the system's: a video plays or
// pauses, as in a player.
func (sit *sitting) clicked(i int) {
	p := sit.film(i)
	if p == nil {
		return
	}
	if p.Playing() {
		p.Pause()
	} else {
		p.Play()
	}
	sit.poke(true)
}

// sheet lays what shows a file on its white sheet, edged and lifted, when
// the kind has one.
func (sit *sitting) sheet(l *leaf, fn func()) {
	paper, edge, ok := sit.papers(l)
	if !ok {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(fn)
		return
	}
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(paper), s.BorderWidth(theme.Hairline), s.BorderColor(edge), s.Shadow(theme.PaperLift), s.Overflow(s.Clip)).
		Children(fn)
}

// papers is the sheet a file lies on and its edge, nil for one on the
// stage itself (not ok): a picture, what plays, a document of pages, which
// lie on the stage apart.
func (sit *sitting) papers(l *leaf) (paper, edge s.Color, ok bool) {
	switch {
	case l.kind.Sheet:
		return theme.Leaf, theme.LeafEdge, true
	case l.kind.Paper && l.size.Peek().Pages <= 1: // shows lays it out again as it is measured
		return theme.Paper, theme.PaperEdge, true
	}
	return paper, edge, false
}

// stillOf is the still of a file in its box: all of it, or for a file that
// lies in a place of its own, as wide as the box, from the top, as the view
// draws its first page.
func (sit *sitting) stillOf(l *leaf, still *ui.Bitmap, look ...s.Attr) {
	place := s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0))
	fit := ui.Contain
	if l.kind.Place != nil {
		w, h := ui.ImageSize(still)
		tall := func() s.Length {
			wide := sit.box(l).W
			if _, _, ok := sit.papers(l); ok {
				wide -= theme.Hairline + theme.Hairline // within the paper's edge, as the view is
			}
			return s.Px(wide * h / w)
		}
		place, fit = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(tall)), ui.FillBox
	}
	ui.Image(still).Fit(fit).AccessHidden(true).PassThrough(true).Style(append([]s.Attr{place}, look...)...)
}

// card says a file cannot show, and gives the ways out.
func (sit *sitting) card(i int, missing bool) {
	name := filepath.Base(sit.paths[i])
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.Background(theme.Raised), s.Radius(theme.RadiusPanel), s.Shadow(theme.Float)).Children(func() {
			if missing {
				kit.Blank("doc.questionmark", locales.FilesCantFind(name), locales.FilesCantFindDetail(), nil)
				return
			}
			kit.Blank("doc", locales.FilesCantOpen(name), locales.GalleryCantOpenDetail(), func() {
				kit.Button(locales.FilesOpen(), kit.Plain, func() { sit.open(i) })
				kit.Button(locales.FilesReveal(), kit.Plain, func() { sit.reveal(i) })
			})
		})
	})
}

// grow is the pose of the file that opened the gallery as it grows out of
// its place, or goes back into it: at its place at 0, its own at 1.
func (sit *sitting) grow(i int, to ui.Rect) s.Transform {
	if !sit.growing.Get() || sit.grower != i || to.W <= 0 {
		return s.Transform{}
	}
	from, ok := sit.from(i)
	if !ok {
		return s.Transform{}
	}
	p := sit.grown.Get()
	scale := from.W / to.W
	return s.Transform{
		X:     (from.X + from.W/2 - (to.X + to.W/2)) * (1 - p),
		Y:     (from.Y + from.H/2 - (to.Y + to.H/2)) * (1 - p),
		Scale: scale + (1-scale)*p,
	}
}

// shape is how far apart two shapes may be and the file still grow out of
// its place: a little, for the rounding of a thumbnail.
const shape = 0.02

// opening decides, as the still of the file that opened the gallery comes,
// whether it grows out of its place, of the same shape, or fades in.
func (sit *sitting) opening(l *leaf) {
	if l.i != sit.start || sit.lit || sit.grown.Peek() != 0 || sit.leaving.Peek() || sit.c.Preferences().ReduceMotion || !sit.fits(l.i) {
		return
	}
	sit.growing.Set(true)
	sit.grown.Set(1)
}

// fits reports whether the file i can grow out of its place, and go back
// into it: a picture, its place on the screen, and of its shape.
func (sit *sitting) fits(i int) bool {
	l := sit.pages[i]
	if l == nil || l.kind.Live != nil || l.still.Peek() == nil {
		return false
	}
	from, ok := sit.from(i)
	size := sit.c.Size().Peek()
	to := ui.Untrack(func() ui.Rect { return sit.box(l) })
	if !ok || from.W <= 0 || from.H <= 0 || to.H <= 0 || from.X+from.W <= 0 || from.Y+from.H <= 0 || from.X >= size.Width || from.Y >= size.Height {
		return false
	}
	d := from.W/from.H/(to.W/to.H) - 1
	return d <= shape && d >= -shape
}

// blank is a click beside the file: the controls show or hide, or, as the
// trial may say, the gallery closes.
func (sit *sitting) blank() {
	if sit.v.o.Trial.BlankCloses {
		sit.leave()
		return
	}
	if sit.shown.Target() > 0 {
		sit.hide()
		return
	}
	sit.poke(true)
}

// edge is the edge of the stage x is near, 0 for none.
func (sit *sitting) edge(x float32) int {
	switch w := sit.c.Size().Peek().Width; {
	case x < theme.ArrowReach:
		return -1
	case x > w-theme.ArrowReach:
		return 1
	}
	return 0
}

func (sit *sitting) open(i int) {
	if o := sit.v.o.Open; o != nil {
		kit.Tell(locales.CommonNotOpened(), o(sit.paths[i]))
	}
}

func (sit *sitting) reveal(i int) {
	if r := sit.v.o.Reveal; r != nil {
		kit.Tell(locales.CommonNotOpened(), r(sit.paths[i]))
	}
}

// lookEvery is how often the file that shows is looked for on the disk.
const lookEvery = time.Second

// watchDisk looks for the file that shows as it turns up, and every so often
// after, away from the UI thread: a disk may keep it waiting.
func (sit *sitting) watchDisk() {
	c, over := sit.c, false
	again := func() {}
	type seen struct {
		at   int
		size int64
		when time.Time
	}
	was := seen{at: -1} // no file seen yet: the first look reads nothing again
	var look func()
	look = func() {
		again()
		at := sit.at.Peek()
		path := sit.paths[at]
		go func() {
			info, err := os.Stat(path)
			c.Post(func() {
				if over || at != sit.at.Peek() {
					return
				}
				sit.missing.Set(errors.Is(err, fs.ErrNotExist))
				if err == nil {
					// The file that shows changed: it shows again, what
					// showed of it staying until the new one is whole.
					now := seen{at, info.Size(), info.ModTime()}
					if l := sit.pages[at]; was.at == at && now != was && l != nil && !l.writing.Peek() {
						sit.trace("changed %d", at)
						sit.again(l)
					}
					was = now
				}
				again()
				again = c.After(lookEvery, look)
			})
		}()
	}
	ui.OnCleanup(func() { over = true; again() })
	ui.Watch(sit.at.Get, func(int, int) { look() })
	look()
}
