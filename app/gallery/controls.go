package gallery

import (
	"os"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/trial"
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

// head is the top of the page, on the window's toolbar, as a page pushed in
// has it: the way back and the file's name at the left, what else can be
// done with it at the right.
func (sit *sitting) head(look looks) {
	back := locales.CommonBack()
	row := ui.Row().DragWindow().Role(ui.RoleToolbar).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight),
		s.Align(s.Center), s.Gap(theme.XS), s.PaddingRight(theme.SM), s.PaddingLeft(func() float32 { return sit.v.o.Lead() }), kit.Recede())
	row.Children(func() {
		kit.IconButton("chevron.left", back, sit.leave).Tooltip(back + " " + ui.ShortcutText(0, ui.KeyEscape))
		ui.Column().PassThrough(true).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(func() string { return filepath.Base(sit.paths[sit.at.Get()]) }).TruncateMiddle().
				Style(theme.Headline, theme.OneLine, s.TextColor(look.ink)).Role(ui.RoleHeading)
			ui.Text(sit.about).Style(theme.Note, theme.OneLine, theme.Figures, s.TextColor(look.soft))
		})
		at := func() int { return sit.at.Peek() }
		kit.IconMenu("ellipsis", locales.CommonMore(), func(m *ui.Menu) {
			m.Item(locales.FilesOpen()).Icon(kit.MenuIcon("arrow.up.forward.app")).OnClick(func() { sit.open(at()) })
			m.Item(locales.FilesReveal()).Icon(kit.MenuIcon("folder")).OnClick(func() { sit.reveal(at()) })
			m.Separator()
			m.Item(locales.FilesCopyPath()).Icon(kit.MenuIcon("doc.on.doc")).OnClick(func() { sit.c.WriteClipboard(sit.paths[at()]) })
		})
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

// column is the list of the files at the left of the page, as Preview's
// sidebar of thumbnails: a picture of each, its name under it, the one that
// shows marked. A click goes to a file, and with the keyboard in the column
// the arrows up and down go too.
func (sit *sitting) column(look looks) {
	list := ui.ScrollView().Role(ui.RoleList).Label(locales.GalleryThumbnails()).
		Style(s.Position(s.Absolute), s.Top(theme.BarHeight), s.Bottom(0), s.Left(0), s.Width(theme.GalleryColumn),
			s.BorderWidth(0, theme.Line, 0, 0), s.BorderColor(theme.Separator)).
		OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 || k.Key != ui.KeyUp && k.Key != ui.KeyDown {
				return false
			}
			sit.turn(map[ui.Key]int{ui.KeyUp: -1, ui.KeyDown: 1}[k.Key])
			return true
		})
	list.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.SM), s.Gap(theme.XS)).Children(func() {
			for i := range sit.paths {
				sit.cell(look, i)
			}
		})
	})
}

// cell is a file in the column.
func (sit *sitting) cell(look looks, i int) {
	now := func() bool { return sit.at.Get() == i }
	name := filepath.Base(sit.paths[i])
	b := ui.ButtonBase().Role(ui.RoleListItem).AccessSelected(now).Label(name).OnClick(func() { sit.go_(i) }).Style(
		s.Width(s.Fill), s.Direction(s.Vertical), s.Padding(theme.SM, theme.XS), s.Gap(theme.XS), s.Align(s.Center), s.Radius(theme.RadiusRow), s.Shrink(0),
		s.Dynamic(func() s.Attr {
			if now() {
				return s.Background(theme.Parked)
			}
			return s.Of()
		}))
	b.Children(func() {
		sit.thumbTile(i)
		ui.Text(name).TruncateMiddle().PassThrough(true).Style(theme.Note, theme.OneLine, s.MaxWidth(s.Fill), s.TextColor(func() s.Color {
			if now() {
				return look.ink
			}
			return look.soft
		}))
	})
	ui.Watch(now, func(on, _ bool) {
		if on {
			b.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}

// thumbTile is the square of a file in the column: every one the same size, so
// that the names under them lie on one line. As Photos has it (甲), the
// picture fills the square and is cut to it, a document from the top of its
// first page. With trial.ThumbsFit (乙), as Finder has it, the picture keeps
// its shape inside the square, on a light ground. In light mode a faint edge
// keeps white paper and white pictures apart from the white column.
func (sit *sitting) thumbTile(i int) {
	box := s.Of(s.Size(theme.GalleryThumb), s.Shrink(0), s.Radius(theme.RadiusRow), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center))
	top := sit.kinds[i].Paper || sit.kinds[i].Sheet
	pic := sit.thumbOf(i)
	ui.Box().PassThrough(true).AccessHidden(true).Style(box, s.Dynamic(func() s.Attr {
		p := pic.Get()
		if trial.ThumbsFit || p.pic == nil || p.icon {
			return s.Background(theme.Tile)
		}
		return s.Of(s.BorderWidth(theme.Hairline), s.BorderColor(theme.PaperEdge))
	})).Children(func() {
		ui.DynamicOn(pic.Get, func(p squared) {
			switch {
			case p.pic == nil:
			case p.icon:
				ui.Image(p.pic).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.SM))
			case trial.ThumbsFit:
				w, h := within(p.pic, theme.GalleryThumb-2*theme.SM)
				ui.Image(p.pic).Fit(ui.Cover).Style(s.Width(w), s.Height(h), s.Shrink(0), s.BorderWidth(theme.Hairline), s.BorderColor(theme.PaperEdge))
			case top:
				ui.Image(p.pic).Fit(ui.Cover).ObjectPosition(0.5, 0).Style(s.Width(s.Fill), s.Height(s.Fill))
			default:
				ui.Image(p.pic).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			}
		})
	})
}

// within is how large a picture shows whole in a square of side, keeping its
// shape.
func within(b *ui.Bitmap, side float32) (w, h float32) {
	pw, ph := b.Size()
	if pw <= 0 || ph <= 0 {
		return side, side
	}
	if pw >= ph {
		return side, side * float32(ph) / float32(pw)
	}
	return side * float32(pw) / float32(ph), side
}

// squared is what a thumbnail shows of its file, nil until it comes: a
// picture of it, or its icon.
type squared struct {
	pic  *ui.Bitmap
	icon bool
}

// thumbOf is what the column shows of a file, made the first time it is
// in it: its still, as large as the overview's, or the system's icon of it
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

// square is what the column and the overview show of the file i: a picture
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
