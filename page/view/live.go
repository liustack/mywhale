package view

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/page"
)

const (
	// openTime is how long a page may take until it is drawn.
	openTime = 8 * time.Second
	// A page the user has open is asked every beatTime whether it is still there,
	// and is stuck when it does not say so within beatLimit.
	beatTime  = time.Second
	beatLimit = 2 * time.Second
)

// Hear is told what goes on in a page the user opened, one thing at a time, on a
// goroutine or on the main thread, so none may wait for the latter. After Close
// nothing is told any more.
type Hear struct {
	// View gives what to place in the window, in which nothing is loaded yet.
	View func(*mygo.WebView)
	// Drawn says that the page shows.
	Drawn func()
	// Failed says that it does not, or not any more, and is gone.
	Failed func()
	// Stuck says whether the page has stopped to answer.
	Stuck func(bool)
	// Leads gives where the user would have gone with a link, had he been let: an
	// address of the web, or the path of another page next to this one.
	Leads func(address string)
	// Sounds says whether the page makes a sound, which it does no sooner than
	// the user did something in it. WebKit says so of a muted page as well.
	Sounds func(bool)
}

// Live is a page the user has open.
type Live struct {
	ctx context.Context
	end context.CancelFunc

	mu    sync.Mutex
	s     *visit
	ended bool
	muted bool
}

// Run opens a page for the user in a window of his. It has the turn before any
// look, and keeps it until Close.
func (v *Viewer) Run(win *mygo.Window, path string, hear Hear) *Live {
	ctx, end := context.WithCancel(v.quit)
	l := &Live{ctx: ctx, end: end}
	go l.run(ctx, v, win, path, hear)
	return l
}

func (l *Live) run(ctx context.Context, v *Viewer, win *mygo.Window, path string, hear Hear) {
	defer l.end()
	if !v.turns.take(ctx, nil) {
		return
	}
	defer v.turns.give()

	// tell keeps what comes after the end from being told.
	tell := func(f func()) {
		l.mu.Lock()
		over := l.ended
		l.mu.Unlock()
		if !over {
			f()
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		tell(hear.Failed)
		return
	}
	s, err := v.enter(path, body, func(o mygo.PageOptions) (frame, error) {
		// Its sound waits for the user, as in a browser. In a look it does not: it is
		// muted there, and a page that starts by itself would be told to be broken.
		o.Autoplay = mygo.AutoplaySilent
		return win.NewWebView(mygo.WebViewOptions{Page: o})
	})
	if err != nil {
		v.log(err)
		tell(hear.Failed)
		return
	}
	defer s.leave(true)
	p := s.in.Page()
	s.leads = func(address string) {
		if to := s.place(address); to != "" {
			tell(func() { hear.Leads(to) })
		}
	}
	p.OnAudibleChanged(func(on bool) { tell(func() { hear.Sounds(on) }) })
	l.mu.Lock()
	l.s = s
	l.mu.Unlock()
	mygo.RunOnMain(l.sound) // it may have been muted before it was there
	tell(func() { hear.View(s.in.(*mygo.WebView)) })

	if s.comes(ctx) != "" {
		s.kill()
		tell(hear.Failed)
		return
	}
	tell(hear.Drawn)
	for stuck := false; ; {
		if why := s.wait(ctx, nil, beatTime); why != "" {
			break
		}
		_, why := s.ask(ctx, "1", beatLimit)
		if why == page.WhyGone || why == page.WhyLate {
			break
		}
		if now := why != ""; now != stuck {
			stuck = now
			tell(func() { hear.Stuck(stuck) })
		}
	}
	if ctx.Err() == nil {
		tell(hear.Failed)
	}
}

// place is where a link leads as the user knows it, "" for what a browser would not
// be asked to open.
func (s *visit) place(address string) string {
	u, err := url.Parse(address)
	switch {
	case err != nil:
	case u.Scheme == "https", u.Scheme == "http":
		return address
	case u.Scheme == scheme && page.Is(u.Path):
		if info, err := s.root.Stat(s.name(filepath.Clean(u.Path))); err == nil && info.Mode().IsRegular() {
			return filepath.Clean(u.Path)
		}
	}
	return ""
}

// comes loads the page and waits until it is there and drawn.
func (s *visit) comes(ctx context.Context) page.Why {
	ctx, cancel := context.WithTimeout(ctx, openTime)
	defer cancel()
	if err := s.in.Page().LoadURL(s.url()); err != nil {
		return page.WhyNoViewer
	}
	if why := s.wait(ctx, s.loaded, openTime); why != "" {
		return why
	}
	for before := -1.0; ; {
		got, why := s.ask(ctx, frames, openTime)
		if why != "" {
			return why
		}
		// The second frame since is asked for once the first is drawn.
		n, _ := got.(float64)
		if before < 0 {
			before = n
		} else if n >= before+2 {
			return ""
		}
		if why := s.wait(ctx, nil, 30*time.Millisecond); why != "" {
			return why
		}
	}
}

// Mute turns the sound of the page, which starts out on, off and on again. It
// runs on the main thread.
func (l *Live) Mute(on bool) {
	l.mu.Lock()
	l.muted = on
	l.mu.Unlock()
	l.sound()
}

// sound has the page be heard or not, on the main thread.
func (l *Live) sound() {
	l.mu.Lock()
	s, muted := l.s, l.muted
	l.mu.Unlock()
	if s != nil {
		s.in.Page().SetAudioMuted(muted)
	}
}

// Picture is what the page shows now, a JPEG with as many pixels as it has in the
// window. It waits for the main thread, shotTime at most, and is not called on it.
func (l *Live) Picture() ([]byte, error) {
	l.mu.Lock()
	s, over := l.s, l.ended
	l.mu.Unlock()
	if s == nil || over {
		return nil, errNotShown
	}
	data, why := s.shot(l.ctx, mygo.CaptureOptions{Quality: 90})
	if why != "" {
		return nil, fmt.Errorf("view: no picture of the page: %s", why)
	}
	return data, nil
}

// errNotShown is a page that does not show, or not yet.
var errNotShown = errors.New("view: the page does not show")

// Close ends the page and its process at once. What is left to clear away is done
// behind, before another page gets to run.
func (l *Live) Close() {
	l.mu.Lock()
	l.ended = true
	s := l.s
	l.mu.Unlock()
	if s != nil {
		s.kill()
	}
	l.end()
}
