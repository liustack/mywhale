package gallery

import (
	"os"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// What floats on the stage, the bar a video plays on, goes once the pointer
// rests, and comes back as it moves: the file never moves for it. The head
// and the column stay.

// held reports whether the controls stay, though the pointer rests: it is on
// them, a menu is open, the fingers are on the touchpad, or a video waits
// paused, its bar the way to play it.
func (sit *sitting) held() bool {
	return sit.over.Peek() > 0 || sit.c.PopoverMenuOpen() || sit.g.on || sit.grid.Peek() || sit.info.Peek() || sit.paused()
}

// paused reports whether the file that shows is a video that does not play.
func (sit *sitting) paused() bool {
	p := sit.film(sit.at.Peek())
	return p != nil && !p.Playing()
}

// hovered counts the pointer in and out of a control.
func (sit *sitting) hovered(in bool) {
	if in {
		sit.over.Set(sit.over.Peek() + 1)
	} else {
		sit.over.Set(max(sit.over.Peek()-1, 0))
	}
}

// poke has the controls show, if show, and start waiting to go again.
func (sit *sitting) poke(show bool) {
	if sit.leaving.Peek() {
		return
	}
	if show && sit.shown.Target() != 1 {
		sit.shown.Animate(1, ui.Animation{Duration: theme.ControlsIn, Ease: ui.EaseOut, NonMotion: true})
	}
	sit.idle()
}

// idle waits for the pointer to rest, and then fades the controls.
func (sit *sitting) idle() {
	sit.rest()
	sit.rest = sit.c.After(theme.ControlsRest, func() {
		if sit.held() {
			sit.idle()
			return
		}
		sit.hide()
	})
}

func (sit *sitting) hide() {
	sit.rest()
	sit.over.Set(0)
	sit.shown.Animate(0, ui.Animation{Duration: theme.ControlsOut, Ease: ui.EaseInOut, NonMotion: true})
}

// head is the top of the page, all of the window's toolbar, as a page pushed
// in has it: the way back and the file's name at the left, what else can be
// done with it at the right, a button each.
func (sit *sitting) head() {
	kit.PageHead(kit.PageTop{Lead: sit.v.o.Lead, File: true, Name: func() string { return filepath.Base(sit.paths[sit.at.Get()]) }, About: sit.about, Back: sit.leave,
		Says: func() {
			ui.DynamicOn(sit.headed, func(p Headed) {
				if p != nil {
					p.Says()
				}
			})
			if sign := sit.v.o.Talk.Sign; sign != nil {
				sign()
			}
		},
		Tools: func() {
			type top struct {
				whole bool
				page  Headed // nil until it is read
			}
			ui.DynamicOn(func() top { return top{sit.whole(), sit.headed()} }, func(of top) {
				if !of.whole {
					sit.tools()
					return
				}
				if of.page != nil {
					of.page.Tools()
				}
				kit.FillTool(sit.fill.Get, sit.v.ToggleFill)
			})
		}}).Style(ui.LiveOpacity(sit.light))
}

// headed is the page of the file that shows, if it has a head of its own.
func (sit *sitting) headed() Headed {
	p, _ := sit.v.ours().(Headed)
	return p
}

func (sit *sitting) tools() {
	at := func() int { return sit.at.Peek() }
	ui.Show(sit.v.CanMark, func() {
		kit.FlipTool(sit.v.Marking, kit.Face{Symbol: kit.SymRegion, Label: locales.PointMark}, kit.Face{Symbol: kit.SymMarking, Label: locales.PointMarkOff}, sit.v.ToggleMarking)
	})
	kit.ToolButton(kit.SymOpen, locales.FilesOpen(), func() { sit.open(at()) })
	kit.ToolButton(kit.SymFolder, locales.FilesReveal(), func() { sit.reveal(at()) })
	kit.ToolButton(kit.SymCopyPath, locales.FilesCopyPath(), func() { sit.c.WriteClipboard(sit.paths[at()]) })
}

// about is how large the file that shows is, and when it last changed.
func (sit *sitting) about() string {
	at := sit.at.Get()
	info, err := os.Stat(sit.paths[at])
	if err != nil {
		return locales.CommonGone()
	}
	if l := sit.pages[at]; l != nil && l.writing.Get() {
		return locales.GalleryAboutWriting(kit.Bytes(info.Size()))
	}
	return locales.GalleryAbout(kit.Bytes(info.Size()), kit.DayTime(info.ModTime(), sit.c.Now()))
}

// scrubber is the row of the files along the bottom of the page, as Finder's
// gallery view has it: a small square of each, the one that shows marked, no
// names, the head says the one that shows, and a tip any other's, soon. Space
// alone parts it from the stage, and it shows no scroll bar: two fingers scroll
// it, a click goes to a file, the arrows left and right turn the files as
// anywhere on the page. Files that all fit lie in the middle.
func (sit *sitting) scrubber() {
	list := ui.ScrollView().Role(ui.RoleList).Label(locales.GalleryThumbnails()).
		Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(sit.under), s.Height(theme.GalleryStrip), ui.LiveOpacity(sit.light),
			s.Overflow(s.ScrollX)). // a scroll view scrolls down unless told: the row is as wide as its files
		Scrollbars(false)
	list.Children(func() {
		// At least as wide as the strip, to have a middle, and as wide as its files
		// where they are more than fit, so that it scrolls from the first to the last.
		soon().Style(s.Direction(s.Horizontal), s.MinWidth(s.Fill), s.Height(s.Fill), s.Padding(theme.SM), s.Gap(theme.XS), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			for i := range sit.paths {
				sit.cell(i)
			}
		})
	})
}

// soon is a box in which tips come sooner than elsewhere (theme.TipSoon): what
// is in it writes its name nowhere else.
func soon() ui.Element {
	c := ui.Current()
	return ui.Themed(func() *ui.Theme {
		t := *c.Theme()
		t.TooltipDelay = theme.TipSoon
		return &t
	}).Style(s.Background(s.Transparent))
}

// cell is a file in the strip.
func (sit *sitting) cell(i int) {
	now := func() bool { return sit.at.Get() == i }
	name := filepath.Base(sit.paths[i])
	b := ui.ButtonBase().Role(ui.RoleListItem).AccessSelected(now).Label(name).Tooltip(name).OnClick(func() { sit.pick(i) }).Style(
		s.Padding(theme.XS), s.Radius(theme.RadiusRow), s.Shrink(0),
		s.Dynamic(func() s.Attr {
			if now() {
				return s.Background(theme.Parked)
			}
			return s.Of()
		}))
	b.Children(func() { sit.thumbTile(i, s.Of(s.Size(theme.GalleryThumb), s.Shrink(0)), theme.IconTile) })
	ui.Watch(now, func(on, _ bool) {
		if on {
			b.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}

// thumbTile is the square of a file, in the strip and in the overview, as
// large as size says. As Photos has it, the picture fills the square and is
// cut to it, a document from the top of its first page. A faint edge keeps
// white paper apart from the white page in light mode, and a dark picture from
// the dark one. A file with no picture shows our icon of it, as large as icon.
func (sit *sitting) thumbTile(i int, size s.Attr, icon theme.Icon) {
	box := s.Of(size, s.Radius(theme.RadiusRow), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center))
	top := sit.kinds[i].Paper || sit.kinds[i].Sheet || sit.kinds[i].Whole
	pic := sit.thumbOf(i)
	ui.Box().PassThrough(true).AccessHidden(true).Style(box, s.Dynamic(func() s.Attr {
		p := pic.Get()
		if p.pic == nil {
			return s.Background(theme.Tile)
		}
		return s.Of(s.BorderWidth(theme.Hairline), s.BorderColor(theme.PaperEdge))
	})).Children(func() {
		ui.DynamicOn(pic.Get, func(p squared) {
			switch {
			case p.symbol != "":
				kit.Icon(p.symbol, icon, theme.Secondary)
			case p.pic == nil:
			case top:
				ui.Image(p.pic).Fit(ui.Cover).ObjectPosition(0.5, 0).Style(s.Width(s.Fill), s.Height(s.Fill))
			default:
				ui.Image(p.pic).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			}
		})
	})
}

// squared is what a thumbnail shows of its file: a picture of it, or its icon,
// a symbol's name. Neither until one comes.
type squared struct {
	pic    *ui.Bitmap
	symbol string
}

// symbolOf is the icon of a file with no picture of it, the same as in the
// chat and beside it (kit.FileIcon), and never the one of the application that
// opens it: those match neither each other nor ours.
func symbolOf(path string) string {
	symbol := kit.FileIcon(path)
	if symbol == kit.SymFile {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return kit.SymFolder
		}
	}
	return symbol
}

// thumbOf is what the column shows of a file, made the first time it is
// in it: its still, as large as the overview's, or our icon of it where it
// has no still, or its still could not be made.
func (sit *sitting) thumbOf(i int) *ui.Signal[squared] {
	if t := sit.thumb[i]; t != nil {
		return t
	}
	t := ui.NewSignal(squared{})
	sit.thumb[i] = t
	sit.makeThumb(i)
	return t
}

// makeThumb makes the thumbnail of the file i, or makes it again as the file
// changed (watchDisk): what showed of it stays until the new one comes.
func (sit *sitting) makeThumb(i int) {
	t, k := sit.thumb[i], sit.kinds[i]
	path, px, c := sit.paths[i], int(theme.GridCell*sit.c.Scale().Peek()), sit.c
	delete(sit.thumbed, i) // it is being made: no other is asked for until then
	go func() {
		thumbs <- struct{}{}
		defer func() { <-thumbs }()
		// How the file is before it is read: should it change meanwhile,
		// the next look finds another.
		was, _ := stamped(path)
		show := func(now squared) {
			c.Post(func() {
				if sit.gone {
					return
				}
				sit.thumbed[i] = was
				t.Set(now)
			})
		}
		if k.Still != nil {
			img, err := k.Still(path, px)
			if err == nil && img != nil {
				show(squared{pic: ui.NewBitmap(img)})
				return
			}
			c.Post(func() { sit.trace("no still for the strip of %d: %v", i, err) })
		}
		show(squared{symbol: symbolOf(path)})
	}()
}

// thumbs are the thumbnails made at once, at most: the overview asks for all.
var thumbs = make(chan struct{}, 4)
