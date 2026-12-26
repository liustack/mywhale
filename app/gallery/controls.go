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

// The controls float over the stage: the bar at the top, the arrows at the
// edges, the strip of thumbnails at the bottom. They go once the pointer
// rests, and come back as it moves: the file never moves for them.
func (sit *sitting) controls(look looks) {
	layer := ui.Box().PassThrough(true).IgnoreInput(func() bool { return sit.shown.Target() == 0 }).
		Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0),
			ui.LiveOpacity(func() float32 { return sit.shown.Get() * sit.light.Get() }))
	layer.Children(func() {
		sit.bar(look)
		sit.arrow(look, -1)
		sit.arrow(look, 1)
		ui.Show(sit.strip.Get, func() { sit.thumbnails(look) })
	})
}

// held reports whether the controls stay, though the pointer rests: it is on
// them, a menu of theirs is open, the fingers are on the touchpad, or a
// video waits paused, its bar the way to play it.
func (sit *sitting) held() bool {
	return sit.over.Peek() > 0 || sit.focus > 0 || sit.c.PopoverMenuOpen() || sit.g.on || sit.grid.Peek() || sit.info.Peek() || sit.paused()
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

// bar is the top of the stage, as high as the window's title bar: the
// window's buttons at the left, the name of the file, and what can be done
// with it.
func (sit *sitting) bar(look looks) {
	bar := ui.Row().DragWindow().OnHover(sit.hovered).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight),
		s.Align(s.Center), s.Gap(theme.XS), s.PaddingRight(theme.SM), s.PaddingLeft(func() float32 {
			return max(sit.c.TitleBar().Get().Left, theme.SM)
		}))
	bar.Children(func() {
		name := func() {
			ui.Column().PassThrough(true).Style(s.Shrink(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return filepath.Base(sit.paths[sit.at.Get()]) }).TruncateMiddle().
					Style(theme.Headline, theme.OneLine, s.TextColor(look.ink)).Role(ui.RoleHeading)
				ui.Text(sit.about).Style(theme.Note, theme.OneLine, theme.Figures, s.TextColor(look.soft))
			})
		}
		if sit.v.o.Trial.NameLeft {
			name()
			ui.Box().PassThrough(true).Style(s.Grow(1))
		} else {
			// In the middle of the window, whatever is beside it.
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Align(s.Center), s.Justify(s.Center),
				s.Padding(0, barRoom)).Children(name)
			ui.Box().PassThrough(true).Style(s.Grow(1))
		}
		at := func() int { return sit.at.Peek() }
		sit.tool(look, "arrow.up.forward.app", locales.FilesOpen(), func() { sit.open(at()) })
		sit.tool(look, "folder", locales.FilesReveal(), func() { sit.reveal(at()) })
		sit.tool(look, "ellipsis", locales.CommonMore(), nil).Menu(func(m *ui.Menu) {
			m.Item(locales.FilesCopyPath()).Icon(kit.MenuIcon("doc.on.doc")).OnClick(func() { sit.c.WriteClipboard(sit.paths[at()]) })
		})
		sit.tool(look, "xmark", locales.GalleryClose(), sit.leave)
	})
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

// barRoom is how much room the buttons of the bar take at its right, which
// the name in the middle keeps clear of on both sides.
const barRoom = 4*theme.Tool + 3*theme.XS + theme.SM

// tool is a button of the controls: an icon in the stage's ink.
func (sit *sitting) tool(look looks, symbol, label string, do func()) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).OnHover(sit.hovered).Style(
		s.Size(theme.Tool), s.Radius(theme.RadiusRound), s.Shrink(0),
		s.Hover(s.Background(look.hover)), s.Pressed(s.Background(look.held)))
	if do != nil {
		b.OnClick(do)
	}
	b.OnFocus(func(in bool) { // a control with the keyboard stays, as for one who reads by the screen reader
		if in {
			sit.focus++
		} else {
			sit.focus = max(sit.focus-1, 0)
		}
	})
	b.Children(func() { kit.Icon(symbol, theme.IconTool, look.ink) })
	return b
}

// arrow is the button at an edge that turns a file that way: there while the
// pointer is near the edge, and a file is there to turn to.
func (sit *sitting) arrow(look looks, way int) {
	ui.Show(func() bool { return sit.near.Get() == way && sit.v.CanTurn(way) }, func() {
		symbol, label := "chevron.left", locales.GalleryPrevious()
		place := s.Left(theme.StageMargin)
		if way > 0 {
			symbol, label, place = "chevron.right", locales.GalleryNext(), s.Right(theme.StageMargin)
		}
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(theme.BarHeight), s.Bottom(stripRoom), place, s.Justify(s.Center)).Children(func() {
			sit.tool(look, symbol, label, func() { sit.turn(way) }).Style(s.Background(look.hover))
		})
	})
}

// thumbnails is the strip at the bottom: a square of each file near the one
// that shows, which goes to it, and which of how many it is.
func (sit *sitting) thumbnails(look looks) {
	ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(stripRoom), s.Align(s.Center), s.Justify(s.Center), s.Gap(theme.MD)).Children(func() {
		ui.Row().OnHover(sit.hovered).Style(s.Align(s.Center), s.Gap(theme.XS)).Children(func() {
			ui.For(sit.strip1, func(i int) int { return i }, func(i int) { sit.cell(look, i) })
		})
		ui.Text(func() string { return locales.GalleryCount(sit.at.Get()+1, len(sit.paths)) }).
			Style(theme.Note, theme.Figures, theme.OneLine, s.TextColor(look.soft))
	})
}

// strip1 are the files the strip has room for, around the one that shows.
func (sit *sitting) strip1() []int {
	cell := theme.StripCell + theme.XS
	room := int((sit.c.Size().Get().Width - 2*theme.StageMargin) / cell / 2)
	room = max(room-1, 1)
	at := sit.at.Get()
	from, to := max(at-room, 0), min(at+room, len(sit.paths)-1)
	out := make([]int, 0, to-from+1)
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}

func (sit *sitting) cell(look looks, i int) {
	now := func() bool { return sit.at.Get() == i }
	side := func() float32 {
		if now() {
			return theme.StripCell * theme.StripGrow
		}
		return theme.StripCell
	}
	b := ui.ButtonBase().Label(filepath.Base(sit.paths[i])).OnClick(func() { sit.go_(i) }).Style(
		s.Width(side), s.Height(side), s.Radius(theme.RadiusSmall), s.Overflow(s.Clip), s.Shrink(0), s.Background(look.hover),
		s.BorderWidth(func() float32 {
			if now() {
				return theme.StripRing
			}
			return 0
		}), s.BorderColor(theme.Accent))
	b.Children(func() { sit.square(i, ui.Cover) })
}

// square is what the strip and the overview show of the file i: a picture
// of it, fitted so, or the system's icon of it, in the middle. Nothing shows
// until one comes.
func (sit *sitting) square(i int, fit ui.Fit) {
	pic := sit.thumbOf(i)
	ui.DynamicOn(pic.Get, func(p squared) {
		switch {
		case p.pic == nil:
		case p.icon:
			ui.Image(p.pic).Fit(ui.Contain).AccessHidden(true).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.XS))
		default:
			ui.Image(p.pic).Fit(fit).AccessHidden(true).Style(s.Width(s.Fill), s.Height(s.Fill))
		}
	})
}

// squared is what a square of the strip shows of its file, nil until it
// comes: a picture of it, or its icon.
type squared struct {
	pic  *ui.Bitmap
	icon bool
}

// thumbOf is what the strip shows of a file, made the first time it is in
// it: its still, as large as the overview's, or the system's icon of it
// where it has no still, or its still could not be made.
func (sit *sitting) thumbOf(i int) *ui.Signal[squared] {
	if t := sit.thumb[i]; t != nil {
		return t
	}
	t := ui.NewSignal(squared{})
	sit.thumb[i] = t
	k := sit.kinds[i]
	if k.Still == nil && k.Icon == nil {
		return t
	}
	path, px, c := sit.paths[i], int(theme.GridCell*sit.c.Scale().Peek()), sit.c
	go func() {
		thumbs <- struct{}{}
		defer func() { <-thumbs }()
		if k.Still != nil {
			img, err := k.Still(path, px)
			if err == nil && img != nil {
				c.Post(func() {
					if !sit.gone {
						t.Set(squared{pic: ui.NewBitmap(img)})
					}
				})
				return
			}
			c.Post(func() { sit.trace("no still for the strip of %d: %v", i, err) })
		}
		if k.Icon == nil {
			return
		}
		img, err := k.Icon(path, px)
		c.Post(func() {
			if err != nil {
				sit.trace("no icon for the strip of %d: %v", i, err)
				return
			}
			if !sit.gone {
				t.Set(squared{pic: ui.NewBitmap(img), icon: true})
			}
		})
	}()
	return t
}

// thumbs are the thumbnails made at once, at most: the overview asks for all.
var thumbs = make(chan struct{}, 4)
