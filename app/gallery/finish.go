package gallery

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Keeper is a page or a view that keeps where one was in a file: the page
// of a PDF, how far a video played, the source of Markdown. Keep says it,
// Restore goes back to what Keep said, as the file shows again.
type Keeper interface {
	Keep() any
	Restore(v any)
}

// errWriting is a file another program is writing still: it shows once it
// is whole, what showed of it before staying until then.
var errWriting = errors.New("gallery: the file is still being written")

// writing reports whether err is of a file being written: it says so, or it
// could not be read just after it changed.
func writing(err error, path string) bool {
	if errors.Is(err, errWriting) {
		return true
	}
	if err == nil {
		return false
	}
	info, e := os.Stat(path)
	return e == nil && time.Since(info.ModTime()) < theme.WriteFresh
}

// unwritten has the page of a file being written say so, and look again a
// while after.
func (sit *sitting) unwritten(l *leaf) {
	l.writing.Set(true)
	sit.trace("writing %d", l.i)
	sit.c.After(theme.WriteLook, func() { sit.again(l) })
}

// again reads the file of a page again, as it changed or was being written:
// what shows of it stays until the new one is whole.
func (sit *sitting) again(l *leaf) {
	if sit.gone || sit.pages[l.i] != l {
		return
	}
	path := sit.paths[l.i]
	if view := l.live.Peek(); view != nil {
		kept := keepOf(view)
		if err := view.Show(path); err != nil {
			if writing(err, path) {
				sit.unwritten(l)
				return
			}
			l.failed.Set(err)
			return
		}
		restore(view, kept)
		l.writing.Set(false)
		return
	}
	if l.kind.Live != nil && l.failed.Peek() != nil {
		l.failed.Set(nil)
		sit.wake(l)
	}
	if l.kind.Read != nil || l.kind.Measure != nil || l.kind.Still != nil && !l.kind.Plain {
		// What comes is of the file as it is now: a still of it smaller
		// than the one of before, or not as sharp, is the one to show.
		l.gen++
		l.px, l.sharp = 0, false
		sit.ask(l)
	}
}

// keepOf is where one was in what a page shows, nil for what keeps none.
func keepOf(v any) any {
	if k, ok := v.(Keeper); ok {
		return k.Keep()
	}
	return nil
}

func restore(v, kept any) {
	if k, ok := v.(Keeper); ok && kept != nil {
		k.Restore(kept)
	}
}

// keepDown writes down where one was in the file of a page, as its page or
// view goes; back puts it back as they come again. The viewer keeps it as long as
// the app runs.
func (sit *sitting) keepDown(l *leaf) {
	var kept any
	if view := l.live.Peek(); view != nil {
		kept = keepOf(view)
	} else if page := l.drawn.Peek(); page != nil {
		kept = keepOf(page)
	}
	if kept != nil {
		sit.v.kept[sit.paths[l.i]] = kept
	}
}

func (sit *sitting) back(l *leaf, to any) {
	if kept, ok := sit.v.kept[sit.paths[l.i]]; ok {
		restore(to, kept)
	}
}

// The overview of all the files the gallery turns through (Option-Command-6,
// as Preview's contact sheet): a square of each, the one that shows ringed.
// A click goes to a file, Escape or the key again goes back to it.

// Overview reports whether the overview shows, as what reads it follows;
// ToggleOverview shows it or puts it away.
func (v *Viewer) Overview() bool {
	sit := v.now.Get()
	return sit != nil && sit.grid != nil && sit.grid.Get()
}

func (v *Viewer) ToggleOverview() {
	if sit := v.now.Peek(); sit != nil && sit.grid != nil {
		sit.grid.Set(!sit.grid.Peek())
	}
}

func (sit *sitting) overview(look looks) {
	ui.Show(sit.grid.Get, func() {
		ui.ScrollView().OnClick(func() {}).Style(s.Position(s.Absolute), s.Top(theme.BarHeight), s.Bottom(0), s.Left(0), s.Right(0), s.Background(look.ground)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(theme.MD), s.Padding(theme.StageMargin), s.Justify(s.Center)).Children(func() {
				ui.For(func() []int {
					out := make([]int, len(sit.paths))
					for i := range out {
						out[i] = i
					}
					return out
				}, func(i int) int { return i }, func(i int) { sit.sheetCell(look, i) })
			})
		})
	})
}

// sheetCell is a file in the overview: its square and its name.
func (sit *sitting) sheetCell(look looks, i int) {
	now := func() bool { return sit.at.Get() == i }
	name := filepath.Base(sit.paths[i])
	ui.ButtonBase().Label(name).OnClick(func() {
		sit.go_(i)
		sit.grid.Set(false)
	}).Style(s.Width(theme.GridCell), s.Radius(theme.RadiusSmall), s.Padding(theme.XS), s.Hover(s.Background(look.hover)),
		s.Background(func() s.Color {
			if now() {
				return look.held
			}
			return s.Transparent
		})).Children(func() {
		ui.Column().PassThrough(true).Style(s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
			ui.Box().PassThrough(true).Style(s.Width(s.Fill), s.AspectRatio(1), s.Radius(theme.RadiusSmall), s.Overflow(s.Clip), s.Background(look.hover),
				s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				pic := sit.thumbOf(i)
				ui.Show(func() bool { return pic.Get() != nil }, func() {
					ui.Image(pic.Peek()).Fit(ui.Contain).AccessHidden(true).Style(s.Width(s.Fill), s.Height(s.Fill))
				}, func() {
					kit.Icon("doc", theme.IconBar, look.soft)
				})
			})
			ui.Text(name).TruncateMiddle().AccessHidden(true).Style(theme.Note, theme.OneLine, s.TextColor(look.ink))
		})
	})
}

// Info about the file that shows, over the stage at the top right
// (Command-I): what the system calls its kind, how large it is, its pixels,
// pages or length, and when it last changed.

// ShowsInfo reports whether the info shows, as what reads it follows;
// ToggleInfo shows it or puts it away.
func (v *Viewer) ShowsInfo() bool {
	sit := v.now.Get()
	return sit != nil && sit.info != nil && sit.info.Get()
}

func (v *Viewer) ToggleInfo() {
	if sit := v.now.Peek(); sit != nil && sit.info != nil {
		sit.info.Set(!sit.info.Peek())
	}
}

// about1 is a line of the info: what it tells, and of what.
type about1 struct{ what, value string }

// infoOf is what the info says of the file i.
func (sit *sitting) infoOf(i int) []about1 {
	path := sit.paths[i]
	info, err := os.Stat(path)
	if err != nil {
		return []about1{{locales.GalleryName(), filepath.Base(path)}, {locales.GalleryInfoKind(), locales.CommonGone()}}
	}
	out := []about1{{locales.GalleryName(), filepath.Base(path)}}
	if kind := sit.kindName(i).Get(); kind != "" {
		out = append(out, about1{locales.GalleryInfoKind(), kind})
	}
	out = append(out, about1{locales.GallerySize(), kit.Bytes(info.Size())})
	if l := sit.pages[i]; l != nil {
		switch m := l.size.Get(); {
		case m.Pages > 0:
			out = append(out, about1{locales.GalleryInfoPages(), strconv.Itoa(m.Pages)})
		case m.Pixels > 0 && m.W > 0 && m.H > 0:
			w, h := m.Pixels, m.Pixels
			if m.W > m.H {
				h = int(float32(m.Pixels)*m.H/m.W + 0.5)
			} else {
				w = int(float32(m.Pixels)*m.W/m.H + 0.5)
			}
			out = append(out, about1{locales.GalleryInfoPixels(), fmt.Sprintf("%d × %d", w, h)})
		}
		if p, ok := l.live.Get().(Player); ok {
			if _, length := p.At(); length > 0 {
				out = append(out, about1{locales.GalleryInfoLength(), kit.Clip(length)})
			}
		}
	}
	return append(out, about1{locales.GalleryModified(), kit.DayTime(info.ModTime(), sit.c.Now())})
}

func (sit *sitting) infoPanel() {
	ui.Show(sit.info.Get, func() {
		ui.Column().OnHover(sit.hovered).Style(s.Position(s.Absolute), s.Top(theme.BarHeight), s.Right(theme.StageMargin), s.Width(theme.InfoWide),
			s.Padding(theme.SM, theme.MD), s.Gap(theme.XS), s.Radius(theme.RadiusPanel), s.Background(theme.Raised), s.Shadow(theme.Float)).Children(func() {
			ui.For(func() []about1 { return sit.infoOf(sit.at.Get()) }, func(a about1) string { return a.what + "\x00" + a.value }, func(a about1) {
				ui.Row().Style(s.Gap(theme.SM)).Children(func() {
					ui.Text(a.what).Style(theme.Note, theme.OneLine, s.TextColor(theme.Secondary), s.Width(theme.InfoLabel), s.Shrink(0))
					ui.Text(a.value).Style(theme.Note, theme.Figures, s.Shrink(1), s.MinWidth(0))
				})
			})
		})
	})
}

// kindName is what the system calls the kind of the file i, read beside the
// window the first time it is asked for.
func (sit *sitting) kindName(i int) *ui.Signal[string] {
	if n := sit.names[i]; n != nil {
		return n
	}
	n := ui.NewSignal("")
	sit.names[i] = n
	path, c := sit.paths[i], sit.c
	go func() {
		kind := kindOf(path)
		c.Post(func() {
			if !sit.gone {
				n.Set(kind)
			}
		})
	}()
	return n
}

// ended reports whether a picture that just changed has the end its format
// closes with: one another program writes has not yet. ImageIO cannot tell:
// it calls a file cut short complete, and draws what there is of it. A file
// left a while is taken as it is, and so is a format of no such end.
func ended(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true // what reads it says why
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || time.Since(info.ModTime()) >= theme.WriteFresh {
		return true
	}
	end := map[string][]byte{
		".png": {'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82}, ".jpg": {0xff, 0xd9}, ".jpeg": {0xff, 0xd9}, ".gif": {0x3b},
	}[strings.ToLower(filepath.Ext(path))]
	if end == nil {
		return true
	}
	if info.Size() < int64(len(end)) {
		return false
	}
	tail := make([]byte, len(end))
	if _, err := f.ReadAt(tail, info.Size()-int64(len(end))); err != nil {
		return true
	}
	return bytes.Equal(tail, end)
}
