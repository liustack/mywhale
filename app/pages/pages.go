// Package pages opens the web pages whales made: over the conversation, where a
// page grows out of its picture on a card and shrinks back into it, and among the
// other files of the gallery (Kind).
//
// The page itself runs in package page/view, kept in there. Here is only what is
// around it.
package pages

import (
	"bytes"
	"image"
	_ "image/jpeg" // what a page's picture is
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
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

// Running is a page that runs, heard until it is muted.
type Running interface {
	Mute(on bool)
	// Close ends it and its process at once.
	Close()
	// Picture is what it shows now, as many pixels as it has in the window, an
	// image of a format package image reads. It waits for the main thread, and
	// is called away from it.
	Picture() ([]byte, error)
}

// Hear is told what a page does, on any goroutine.
type Hear struct {
	View   func(ui.NativeWebView)
	Drawn  func()
	Failed func()
	Stuck  func(bool)
	// Leads gives an address of the web or the path of a page.
	Leads func(to string)
	// Sounds says whether it makes a sound, as Mute has it heard or not.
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
	// Lead is how much room the head of the page leaves at its left, for the
	// window's buttons there. Nil leaves SM.
	Lead func() float32
	// Talk is how one talks to a whale about the page.
	Talk kit.PageTalk

	now   *ui.Signal[*visit]  // over the conversation
	front *ui.Signal[*visit]  // the one in front, there or in the gallery: only it runs
	foot  *ui.Signal[float32] // how high the field to talk in is
	quit  bool                // nothing is looked at any more
	shots []shot              // of the pages that drew last, the latest first
	c     *ui.Context
}

// shot is a picture of a page as it drew in the window, and how large it was laid
// out there. Only one of the size the page is laid out at now lies over it as it
// comes in: the page draws itself anew for every size, so one of another lies
// elsewhere than it draws.
type shot struct {
	path     string
	size     int64 // of the file it is of
	modified time.Time
	room     ui.Size
	picture  *ui.Bitmap
}

// keptShots is how many pages keep their shot: one is as large as the window.
const keptShots = 2

// of reports whether the shot is of the file as o opened it.
func (s shot) of(o files.Opening) bool {
	return s.picture != nil && s.path == o.Local() && s.size == o.Size && s.modified.Equal(o.Modified)
}

// fits reports whether the shot is of a page laid out as large as room.
func (s shot) fits(room ui.Size) bool {
	near := func(a, b float32) bool { return a-b < 0.5 && b-a < 0.5 }
	return s.picture != nil && near(s.room.Width, room.Width) && near(s.room.Height, room.Height)
}

// New makes a viewer with nothing in it.
func New(peek *files.Peek, looks Looks) *Viewer {
	return &Viewer{Peek: peek, Looks: looks, now: ui.NewSignal[*visit](nil), front: ui.NewSignal[*visit](nil), foot: ui.NewSignal[float32](0)}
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
	turn int  // of run. What an earlier one says is not for this one.
	ran  bool // since what hangs on it was settled
	drew bool

	picture *ui.Signal[*ui.Bitmap]   // the app's, of a window of its own: the card's
	shot    *ui.Signal[shot]         // as it drew here
	room    func() ui.Size           // how large it is laid out, as screen has it
	text    *ui.Signal[gallery.Page] // what it is written in, nil when that is no text
	source  *ui.Signal[bool]         // the user wants to see that
	fill    *ui.Signal[bool]         // it has all of the window
	back    func()                   // gives the keyboard to what is around the page
	web     *ui.Signal[ui.NativeWebView]
	state   *ui.Signal[state]
	leads   *ui.Signal[string]
	sounds  *ui.Signal[bool] // it did, once at least: a sound may be over before one gets to turn it off
	muted   *ui.Signal[bool] // the user has it so, however often the page is read anew
	leaving *ui.Signal[bool]
	goal    *kit.Pointed // what to go to in the source as it is read
	swift   bool         // it takes the place of another, and is just there
}

// visit makes a page that is open, with the shot kept of it, if there is one.
func (v *Viewer) visit(o opened) *visit {
	var kept shot
	for _, s := range v.shots {
		if s.of(o.Opening) {
			kept = s
		}
	}
	return &visit{Opening: o.Opening, picture: ui.NewSignal(o.Picture), shot: ui.NewSignal(kept), text: ui.NewSignal[gallery.Page](nil), source: ui.NewSignal(o.source), fill: ui.NewSignal(false),
		web: ui.NewSignal[ui.NativeWebView](nil), state: ui.NewSignal(coming), leads: ui.NewSignal(""),
		sounds: ui.NewSignal(false), muted: ui.NewSignal(false), leaving: ui.NewSignal(false), back: func() {}}
}

// opened is a page, and whether its source shows from the start.
type opened struct {
	files.Opening
	source bool
}

// Open opens a page, in place of the one that is.
func (v *Viewer) Open(o files.Opening) {
	was := v.now.Peek()
	if was != nil && was.leaving.Peek() && was.Path == o.Path { // back again on its way out
		was.leaving.Set(false)
		if was.run == nil {
			v.start(was)
		} else {
			was.run.Mute(was.muted.Peek())
		}
		return
	}
	if was != nil {
		v.end(was)
	}
	it := v.visit(opened{Opening: o})
	it.swift = was != nil
	if it.swift {
		v.start(it)
	}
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

// Drop closes it as the app quits, in the gallery too. Nothing is looked at any
// more.
func (v *Viewer) Drop() {
	v.quit = true
	if it := v.front.Peek(); it != nil {
		v.end(it)
		v.front.Set(nil)
	}
	v.now.Set(nil)
}

// Path is the page that is open over the conversation, "" without one.
func (v *Viewer) Path() string {
	if !v.Showing() {
		return ""
	}
	return v.now.Get().Local()
}

// Escape goes one step back: from all of the window, and then out of the page. It
// reports whether there was one.
func (v *Viewer) Escape() bool {
	if ui.Untrack(v.Fills) {
		v.ToggleFill()
		return true
	}
	return v.Leave()
}

// Fills reports whether the page over the conversation has all of the window.
// ToggleFill turns it.
func (v *Viewer) Fills() bool { return v.Showing() && v.now.Get().fill.Get() }

func (v *Viewer) ToggleFill() {
	if ui.Untrack(v.Showing) {
		it := v.now.Peek()
		it.fill.Set(!it.fill.Peek())
		it.back()
	}
}

// CanSource reports whether the page over the conversation has a source to show,
// and Source whether it shows. ToggleSource turns it, and Search finds in it.
func (v *Viewer) CanSource() bool { return v.Showing() && v.now.Get().text.Get() != nil }

func (v *Viewer) Source() bool { return v.Showing() && v.now.Get().written() != nil }

func (v *Viewer) ToggleSource() {
	if ui.Untrack(v.CanSource) {
		v.turn(v.now.Peek())
	}
}

func (v *Viewer) Search() bool {
	if !ui.Untrack(v.Source) {
		return false
	}
	return v.now.Peek().search()
}

// Chosen reports whether something is chosen in the source of the page over the
// conversation, and Point puts it above the field to talk in.
func (v *Viewer) Chosen() bool { return v.Showing() && v.now.Get().chosen() }

func (v *Viewer) Point() {
	if ui.Untrack(v.Chosen) {
		v.now.Peek().point()
	}
}

// Reach goes to a place in the source of the page over the conversation, if it is
// that of path.
func (v *Viewer) Reach(path string, p kit.Pointed) bool {
	if ui.Untrack(v.Path) != path {
		return false
	}
	v.now.Peek().reach(p)
	return true
}

// CanReload reports whether there is a page in front, in the gallery or not, and
// Reload reads it anew.
func (v *Viewer) CanReload() bool { return v.front.Get() != nil }

func (v *Viewer) Reload() {
	if it := v.front.Peek(); it != nil {
		v.reload(it)
	}
}

// start runs the page. The file is read anew.
func (v *Viewer) start(it *visit) {
	if was := v.front.Peek(); was != nil && was != it {
		v.end(was)
	}
	v.front.Set(it)
	it.ran = true
	it.state.Set(coming)
	it.leads.Set("")
	it.turn++
	if v.Run == nil {
		it.state.Set(failed)
		return
	}
	turn := it.turn
	v.read(it)
	on := func(fn func()) {
		v.c.Post(func() {
			if it.turn == turn {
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
				v.picture(it)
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
		Sounds: func(yes bool) {
			if yes {
				on(func() { it.sounds.Set(true) })
			}
		},
	})
	if it.muted.Peek() {
		it.run.Mute(true)
	}
}

// picture keeps a shot of the page as it drew, away from the UI thread: the next
// time it comes in, that lies over it until it draws. A page that cannot be
// pictured, or went, or was laid out anew meanwhile keeps what it had: nothing
// lies over it then, which is all that comes of it.
func (v *Viewer) picture(it *visit) {
	if it.room == nil {
		return
	}
	run, turn, room, scale := it.run, it.turn, ui.Untrack(it.room), v.c.Scale().Peek()
	v.Peek.Beside(func() {
		data, err := run.Picture()
		var img image.Image
		if err == nil {
			img, _, err = image.Decode(bytes.NewReader(data))
		}
		v.c.Post(func() {
			if err != nil || it.turn != turn || v.quit {
				return
			}
			b := img.Bounds()
			if d := float32(b.Dx()) - room.Width*scale; d > 1 || d < -1 {
				return
			}
			if d := float32(b.Dy()) - room.Height*scale; d > 1 || d < -1 {
				return
			}
			s := shot{path: it.Local(), size: it.Size, modified: it.Modified, room: room, picture: ui.NewBitmap(img)}
			it.shot.Set(s)
			v.shots = append([]shot{s}, slices.DeleteFunc(v.shots, func(o shot) bool { return o.path == s.path })...)
			v.shots = v.shots[:min(len(v.shots), keptShots)]
		})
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

// read reads what the page is written in.
func (v *Viewer) read(it *visit) {
	turn := it.turn
	v.Peek.Beside(func() {
		text, err := gallery.ReadText(it.Local())
		if err != nil {
			text = nil // not text, or not there, which the page itself says
		}
		v.c.Post(func() {
			if it.turn == turn {
				it.text.Set(text)
				if text != nil && it.goal != nil {
					text.(gallery.Reached).Reach(*it.goal)
					it.goal = nil
				}
			}
		})
	})
}

// written is what the page is written in, while that shows.
func (it *visit) written() gallery.Page {
	if !it.source.Get() {
		return nil
	}
	return it.text.Get()
}

// turn shows what the page is written in, or the page again, which runs on under
// it.
func (v *Viewer) turn(it *visit) {
	it.source.Set(!it.source.Peek())
	v.c.TakeKeyboard()
	it.back()
}

func (it *visit) search() bool {
	text, ok := ui.Untrack(it.written).(gallery.Searched)
	if ok {
		text.Search()
	}
	return ok
}

func (it *visit) chosen() bool {
	text, ok := it.written().(gallery.Pointed)
	return ok && text.Chosen()
}

func (it *visit) point() {
	if text, ok := ui.Untrack(it.written).(gallery.Pointed); ok {
		text.Point()
	}
}

// reach goes to a place in what the page is written in, which is what one points
// at in a page.
func (it *visit) reach(p kit.Pointed) {
	it.source.Set(true)
	if text := it.text.Peek(); text != nil {
		text.(gallery.Reached).Reach(p)
		return
	}
	it.goal = &p
}

// gone is when the page left the screen.
func (v *Viewer) gone(it *visit) {
	v.now.Set(nil)
	if it.Back != nil {
		it.Back()
	}
	v.over(it)
}

// over ends a page the user is done with. When the app did not get to see it
// before and the user did now, the app looks once more, and what hangs on that is
// settled. Its own look goes by the same rules as ever: that the user saw it is no
// verdict.
func (v *Viewer) over(it *visit) {
	v.end(it)
	if v.front.Peek() == it {
		v.front.Set(nil)
	}
	if v.Looks == nil || v.quit || !it.ran {
		return
	}
	again := it.drew && !it.Seen && it.Whale != 0
	it.ran, it.Seen = false, it.Seen || again
	v.Peek.Beside(func() {
		if again {
			v.Looks.Again(it.Whale, it.Local())
		}
		v.Looks.Missed()
	})
}

// changed shows a page over the conversation anew, whose file is another than it
// was.
func (v *Viewer) changed(it *visit) {
	it.Seen, it.drew = false, false
	it.picture.Set(nil)
	it.shot.Set(shot{})
	v.reload(it)
}

// lookEvery is how often the file of the page that is open is looked at.
const lookEvery = time.Second

// heed follows the file while the page is open: a whale may be at work on it.
func (v *Viewer) heed(it *visit) {
	type version struct {
		size int64
		when time.Time
	}
	var was version
	closed, stop := false, func() {}
	var look func()
	look = func() {
		v.Peek.Beside(func() {
			info, err := os.Stat(it.Local())
			v.c.Post(func() {
				if closed {
					return
				}
				if err == nil {
					now := version{info.Size(), info.ModTime()}
					if was != (version{}) && now != was && !it.leaving.Peek() {
						v.changed(it)
					}
					was = now
				}
				stop = v.c.After(lookEvery, look)
			})
		})
	}
	ui.OnCleanup(func() { closed = true; stop() })
	look()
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
