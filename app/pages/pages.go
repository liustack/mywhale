// Package pages opens the web pages whales made, over the conversation. A page
// grows out of its picture on a card and shrinks back into it.
//
// The page itself runs in package page/view, kept in there. Here is only what is
// around it.
package pages

import (
	"net/url"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Looks is what the app knows of the web pages that whales made.
type Looks interface {
	// Look gives what was last seen of a page, and nothing when its file is not
	// there or nobody looked.
	Look(whale int64, path string) files.Page
	// Again looks once more, for seconds.
	Again(whale int64, path string)
	// Missed looks at what had to wait for the user to close his page.
	Missed()
}

// Running is a page that runs.
type Running interface {
	Mute(on bool)
	// Close ends it and its process at once.
	Close()
}

// Hear is told what a page does, on any goroutine.
type Hear struct {
	View   func(ui.NativeWebView)
	Drawn  func()
	Failed func()
	Stuck  func(bool)
	// Leads gives an address of the web or the path of a page.
	Leads  func(to string)
	Sounds func(bool)
}

// Viewer shows one page at a time.
type Viewer struct {
	// Run runs a page in the window. Without it no page comes up.
	Run func(path string, hear Hear) Running
	// Peek is how files are shown elsewhere.
	Peek *files.Peek
	// Looks may be nil.
	Looks Looks
	// Web opens an address in the browser.
	Web func(address string) error

	now *ui.Signal[*visit]
	c   *ui.Context
}

// New makes a viewer with nothing in it.
func New(peek *files.Peek, looks Looks) *Viewer {
	return &Viewer{Peek: peek, Looks: looks, now: ui.NewSignal[*visit](nil)}
}

// state is how a page is doing.
type state uint8

const (
	coming state = iota // not drawn yet
	drawn
	stuck // it was drawn and answers no more
	failed
)

// visit is a page that is open.
type visit struct {
	files.Opening
	run  Running
	turn int // of run. What an earlier one says is not for this one.
	drew bool

	web     *ui.Signal[ui.NativeWebView]
	state   *ui.Signal[state]
	leads   *ui.Signal[string]
	sounds  *ui.Signal[bool]
	muted   *ui.Signal[bool]
	leaving *ui.Signal[bool]
	swift   bool // it takes the place of another, and is just there
}

// Open opens a page, in place of the one that is.
func (v *Viewer) Open(o files.Opening) {
	was := v.now.Peek()
	if was != nil && was.leaving.Peek() && was.Path == o.Path { // back again on its way out
		was.leaving.Set(false)
		if was.run == nil {
			v.start(was)
		}
		return
	}
	if was != nil {
		v.end(was)
	}
	it := &visit{Opening: o, web: ui.NewSignal[ui.NativeWebView](nil), state: ui.NewSignal(coming), leads: ui.NewSignal(""),
		sounds: ui.NewSignal(false), muted: ui.NewSignal(true), leaving: ui.NewSignal(false), swift: was != nil}
	v.start(it)
	v.now.Set(it)
}

// Showing reports whether a page is open and not on its way out.
func (v *Viewer) Showing() bool {
	it := v.now.Get()
	return it != nil && !it.leaving.Get()
}

// Leave closes the page, and reports whether there was one.
func (v *Viewer) Leave() bool {
	if !ui.Untrack(v.Showing) {
		return false
	}
	it := v.now.Peek()
	v.c.TakeKeyboard()
	if it.run != nil {
		it.run.Mute(true)
	}
	it.leaving.Set(true)
	return true
}

// Close closes it at once, without the way back into the card.
func (v *Viewer) Close() {
	if it := v.now.Peek(); it != nil {
		v.gone(it)
	}
}

// Drop closes it as the app quits. Nothing is looked at any more.
func (v *Viewer) Drop() {
	if it := v.now.Peek(); it != nil {
		v.end(it)
		v.now.Set(nil)
	}
}

// start runs the page. The file is read anew.
func (v *Viewer) start(it *visit) {
	it.state.Set(coming)
	it.leads.Set("")
	it.sounds.Set(false)
	it.muted.Set(true)
	it.turn++
	if v.Run == nil {
		it.state.Set(failed)
		return
	}
	turn := it.turn
	on := func(fn func()) {
		v.c.Post(func() {
			if v.now.Peek() == it && it.turn == turn {
				fn()
			}
		})
	}
	it.run = v.Run(it.Local(), Hear{
		View: func(w ui.NativeWebView) { on(func() { it.web.Set(w) }) },
		Drawn: func() {
			on(func() {
				it.drew = true
				it.state.Set(drawn)
			})
		},
		Failed: func() {
			on(func() {
				v.end(it)
				v.c.TakeKeyboard()
				it.state.Set(failed)
				v.c.Announce(locales.FilesPageFailed())
			})
		},
		Stuck: func(yes bool) {
			on(func() {
				if !yes {
					it.state.Set(drawn)
					return
				}
				v.c.TakeKeyboard() // it would swallow what is meant for the app
				it.state.Set(stuck)
				v.c.Announce(locales.FilesPageStuck())
			})
		},
		Leads: func(to string) {
			on(func() {
				it.leads.Set(to)
				v.c.Announce(locales.FilesLeads(place(to)))
			})
		},
		Sounds: func(yes bool) { on(func() { it.sounds.Set(yes) }) },
	})
}

// end stops the page, if it runs.
func (v *Viewer) end(it *visit) {
	it.turn++
	if it.run != nil {
		it.run.Close()
		it.run = nil
	}
	it.web.Set(nil)
}

func (v *Viewer) reload(it *visit) {
	v.end(it)
	v.start(it)
}

// gone is when the page left the screen. When the app did not get to see it before
// and the user did now, the app looks once more, and what hangs on that is settled.
// Its own look goes by the same rules as ever: that the user saw it is no verdict.
func (v *Viewer) gone(it *visit) {
	v.end(it)
	v.now.Set(nil)
	if it.Back != nil {
		it.Back()
	}
	if v.Looks == nil {
		return
	}
	again := it.drew && !it.Seen && it.Whale != 0
	v.Peek.Beside(func() {
		if again {
			v.Looks.Again(it.Whale, it.Local())
		}
		v.Looks.Missed()
	})
}

// browse opens the page that is open in the browser, or where a link of it leads.
func (v *Viewer) browse(to string) {
	open := v.Web
	if filepath.IsAbs(to) {
		open = v.Peek.Browse
	}
	if open != nil {
		kit.Tell(locales.CommonNotOpened(), open(to))
	}
}

// place is what to call where a link leads: the site, or the file.
func place(to string) string {
	if u, err := url.Parse(to); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return filepath.Base(to)
}

// told is how long a link that was not followed is spoken of.
const told = 6 * time.Second

func (it *visit) notice() string {
	switch it.state.Get() {
	case failed:
		return locales.FilesPageFailed()
	case stuck:
		return locales.FilesPageStuck()
	}
	if to := it.leads.Get(); to != "" {
		return locales.FilesLeads(place(to))
	}
	return ""
}

// bar is how high the viewer's own bar is, right below the toolbar.
func bar() float32 { return theme.Pt(theme.FindBar)() }
