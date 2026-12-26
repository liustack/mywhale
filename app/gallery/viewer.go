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

// Viewer lays the gallery over the talk of a window, and takes it away again.
type Viewer struct {
	now *ui.Signal[*sitting]
	// open makes the native side, which the tests replace.
	open func(paths []string, at int, h Host) turner
}

type turner interface {
	ui.PlatformView
	Turn(by int)
	Close()
}

// sitting is one time the gallery is open, from a click to the click away.
type sitting struct {
	paths   []string
	stage   turner
	at      *ui.Signal[int]
	missing *ui.Signal[bool]
	light   *ui.Animated // how far it faded in
	leaving bool
}

// looks is how often the file that shows is looked for on the disk.
const looks = time.Second

// NewViewer makes the viewer of a window, closed.
func NewViewer() *Viewer {
	return &Viewer{now: ui.NewSignal[*sitting](nil), open: func(paths []string, at int, h Host) turner { return Open(paths, at, h) }}
}

// Show opens the gallery on paths, at showing first. Call it on the UI thread.
func (v *Viewer) Show(paths []string, at int) {
	c := ui.Current()
	sit := &sitting{paths: paths, at: ui.NewSignal(at), missing: ui.NewSignal(false), light: ui.NewAnimated(0, theme.Fade)}
	sit.stage = v.open(paths, at, Host{Post: c.Post, After: c.After, Turning: c.TakeKeyboard, Turned: sit.at.Set})
	v.now.Set(sit)
	sit.light.Set(1)
}

// View is where the gallery goes, over what was laid out before it in the box
// it is in. It draws nothing while closed.
func (v *Viewer) View() {
	ui.OnCleanup(func() { v.now.Set(nil) })
	ui.DynamicOn(v.now.Get, func(sit *sitting) {
		if sit == nil {
			return
		}
		ui.OnCleanup(sit.stage.Close)
		sit.watch()
		leave := func() { v.leave(sit) }
		box := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Background(theme.Canvas), s.PaddingTop(theme.BarHeight), ui.LiveOpacity(sit.light))
		box.OnClick(leave).OnKey(func(k ui.KeyEvent) bool { return sit.key(k, leave) }).Children(func() {
			ui.NativeView(sit.stage).Style(s.Width(s.Fill), s.Height(s.Fill)).FocusRing(false).AutoFocus().Children(func() {
				ui.Show(sit.missing.Get, func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).Children(func() {
						ui.DynamicOn(sit.at.Get, func(at int) {
							kit.Blank("doc.text", locales.FilesCantFind(filepath.Base(sit.paths[at])), locales.FilesCantFindDetail(), nil)
						})
					})
				})
			})
		})
	})
}

// Hide fades the gallery out, as a click away from it would. Call it on the UI
// thread.
func (v *Viewer) Hide() {
	if sit := v.now.Peek(); sit != nil {
		v.leave(sit)
	}
}

// leave fades the gallery out, then lets go of it.
func (v *Viewer) leave(sit *sitting) {
	if sit.leaving {
		return
	}
	sit.leaving = true
	sit.light.Set(0)
	ui.Current().After(theme.Fade.Duration, func() {
		if v.now.Peek() == sit {
			v.now.Set(nil)
		}
	})
}

// key takes the keys of the gallery: the system's views leave theirs here.
func (sit *sitting) key(k ui.KeyEvent, leave func()) bool {
	if k.Mods != 0 {
		return false
	}
	switch k.Key {
	case ui.KeyEscape, ui.KeySpace:
		if !k.Repeat { // the Space that opened it may still be down
			leave()
		}
	case ui.KeyLeft:
		sit.stage.Turn(-1)
	case ui.KeyRight:
		sit.stage.Turn(1)
	default:
		return false
	}
	return true
}

// watch looks for the file that shows as it turns up, and every so often
// after, away from the window: a disk may keep it waiting.
func (sit *sitting) watch() {
	c, over := ui.Current(), false
	again := func() {}
	var look func()
	look = func() {
		again()
		at := sit.at.Peek()
		path := sit.paths[at]
		go func() {
			_, err := os.Stat(path)
			c.Post(func() {
				if over || at != sit.at.Peek() {
					return
				}
				sit.missing.Set(errors.Is(err, fs.ErrNotExist))
				again()
				again = c.After(looks, look)
			})
		}()
	}
	ui.OnCleanup(func() { over = true; again() })
	ui.Watch(sit.at.Get, func(int, int) { look() })
	look()
}
