// Package view looks at a page a whale made: it opens the file in a window that
// nobody sees, cut off from everything, and says what came of it.
//
// The page is taken for hostile. What keeps it in is in serve.go and Look below,
// what each layer is for in docs/internals/decisions.md.
package view

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"image"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/protocol"
	"github.com/liustack/mywhale/page"
)

// How long each step may take. Together they are the most one look takes.
const (
	loadTime   = 8 * time.Second // until the page has loaded
	settleTime = 700 * time.Millisecond
	frameTime  = 2 * time.Second // until the first frame
	answerTime = 3 * time.Second // of the page to a question
	shotTime   = 4 * time.Second // for a picture
	// again is how long to wait for a page that shows nothing yet, twice at most.
	again = 500 * time.Millisecond
	// lookTime is for all of it, should the application itself be slow.
	lookTime = 15 * time.Second
)

// Viewer shows one page at a time.
type Viewer struct {
	quit  context.Context
	log   func(error)
	turn  chan struct{}
	rules func() (*mygo.ContentRules, error)
	shown *shown

	// open is changed by tests only.
	open func(mygo.WindowOptions) *mygo.Window
}

// New makes a Viewer, whose looks are given up as quit ends. The application has
// to run its loop on the main thread.
func New(quit context.Context, log func(error)) (*Viewer, error) {
	v := &Viewer{quit: quit, log: log, turn: make(chan struct{}, 1), shown: &shown{}, open: mygo.NewWindow}
	v.rules = sync.OnceValues(func() (*mygo.ContentRules, error) { return mygo.CompileContentRules(scheme, rules) })
	return v, protocol.HandleFunc(scheme, v.shown.serve)
}

// Look opens a page and says what came of it. It waits for its turn and is back
// as soon as ctx or the application ends, whatever the main thread and the page
// are doing. What is left to clear away then is done behind, before the next page
// has its turn.
func (v *Viewer) Look(ctx context.Context, path string) page.Look {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(v.quit, cancel)()
	late := func() page.Look {
		if v.quit.Err() != nil {
			return page.Not(page.WhyClosing)
		}
		return page.Not(page.WhyLate)
	}
	select {
	case v.turn <- struct{}{}:
	case <-ctx.Done():
		return late()
	}
	out := make(chan page.Look, 1)
	go func() {
		defer func() { <-v.turn }()
		if ctx.Err() == nil {
			out <- v.look(ctx, path)
		}
	}()
	select {
	case l := <-out:
		if l.Why == page.WhyLate {
			return late()
		}
		return l
	case <-ctx.Done():
		return late()
	}
}

// look runs on a goroutine of its own, which may wait for the main thread.
func (v *Viewer) look(ctx context.Context, path string) page.Look {
	before, err := os.Stat(path)
	if err != nil || !before.Mode().IsRegular() || !page.Is(path) {
		return page.Not(page.WhyUnread)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return page.Not(page.WhyUnread)
	}
	l, err := v.show(ctx, path, body)
	if err != nil {
		v.log(fmt.Errorf("view: look at %s: %w", path, err))
		l = page.Not(page.WhyNoViewer)
	}
	after, err := os.Stat(path)
	if err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return page.Not(page.WhyChanged)
	}
	l.Size, l.Modified = before.Size(), before.ModTime()
	return l
}

// visit is a page while it is shown.
type visit struct {
	host string
	path string // of the page
	body []byte
	root *os.Root

	mu    sync.Mutex
	found page.Findings

	win    *mygo.Window
	loaded chan struct{}
	gone   chan struct{} // its process ended
	over   func()        // closes gone
}

func (v *Viewer) show(ctx context.Context, path string, body []byte) (page.Look, error) {
	rules, err := v.rules()
	if err != nil {
		return page.Look{}, err
	}
	s := &visit{host: strings.ToLower(rand.Text()), path: path, body: body, loaded: make(chan struct{}), gone: make(chan struct{})}
	s.over = sync.OnceFunc(func() { close(s.gone) })
	if s.root, err = os.OpenRoot(s.dir()); err != nil {
		return page.Look{}, err
	}
	defer s.root.Close()
	v.shown.add(s)
	defer v.shown.drop(s)

	ctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	s.win = v.open(mygo.WindowOptions{
		Title: "page", Unseen: true, Width: page.Width, Height: page.Height,
		Page: mygo.PageOptions{
			Untrusted: true, Session: mygo.NewEphemeralSession(), ContentRules: []*mygo.ContentRules{rules},
			PreloadScript: preload, PreloadAllFrames: true,
		},
	})
	s.listen()
	picture, thumb, blank, why := s.see(ctx)
	if why != "" {
		s.kill()
	}
	s.win.Destroy()

	s.mu.Lock()
	defer s.mu.Unlock()
	return page.Look{Verdict: s.found.Verdict(why, blank), Picture: picture, Thumb: thumb}, nil
}

// kill ends the process of a page, which in an endless loop would go on after
// its window. The window is still there, so the process is this page's.
func (s *visit) kill() {
	if pid := s.win.Page().ProcessID(); pid > 1 {
		syscall.Kill(pid, syscall.SIGKILL)
	}
}

// see waits for the page and takes its pictures. why says what kept it from that.
func (s *visit) see(ctx context.Context) (picture, thumb []byte, blank bool, why page.Why) {
	p := s.win.Page()
	p.SetAudioMuted(true)
	if err := p.LoadURL(s.url()); err != nil {
		return nil, nil, false, page.WhyNoViewer
	}
	if why := s.wait(ctx, s.loaded, loadTime); why != "" {
		return nil, nil, false, why
	}
	if why := s.wait(ctx, nil, settleTime); why != "" {
		return nil, nil, false, why
	}
	if why := s.draws(ctx); why != "" {
		return nil, nil, false, why
	}
	for try := 0; ; try++ {
		if picture, why = s.shot(ctx, mygo.CaptureOptions{Width: page.Width, Quality: 80}); why != "" {
			return nil, nil, false, why
		}
		im, _, err := image.Decode(bytes.NewReader(picture))
		if err != nil {
			return nil, nil, false, page.WhyStill
		}
		if blank = page.Blank(im); !blank || try == 2 {
			break
		}
		if why := s.wait(ctx, nil, again); why != "" {
			return nil, nil, false, why
		}
	}
	if thumb, why = s.shot(ctx, mygo.CaptureOptions{Width: page.ThumbWidth, Quality: 80}); why != "" {
		return nil, nil, false, why
	}
	return picture, thumb, blank, ""
}

// wait waits for ready, or for the whole of limit when that is nil.
func (s *visit) wait(ctx context.Context, ready <-chan struct{}, limit time.Duration) page.Why {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-ready:
		return ""
	case <-timer.C:
		if ready == nil {
			return ""
		}
		return page.WhyStuck
	case <-s.gone:
		return page.WhyGone
	case <-ctx.Done():
		return page.WhyLate
	}
}

// draws waits for the first frame. A page has no say in whether there is one: it
// comes from the system, which draws nothing while the display is asleep.
func (s *visit) draws(ctx context.Context) page.Why {
	for end := time.Now().Add(frameTime); ; {
		ask, cancel := context.WithTimeout(ctx, answerTime)
		n, err := s.win.Page().EvalContext(ask, frames)
		cancel()
		switch {
		case ctx.Err() != nil:
			return page.WhyLate
		case ask.Err() == context.DeadlineExceeded:
			return page.WhyStuck
		case err != nil:
			return page.WhyGone
		}
		if n, ok := n.(float64); ok && n > 0 {
			return ""
		}
		if time.Now().After(end) {
			return page.WhyStill
		}
		if why := s.wait(ctx, nil, 100*time.Millisecond); why != "" {
			return why
		}
	}
}

// shot takes a picture. mygo is back from it when the window is gone at the
// latest.
func (s *visit) shot(ctx context.Context, o mygo.CaptureOptions) ([]byte, page.Why) {
	var data []byte
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		data, err = s.win.CapturePageAs(o)
	}()
	if why := s.wait(ctx, done, shotTime); why != "" {
		return nil, why
	}
	if err != nil || len(data) == 0 {
		return nil, page.WhyStill
	}
	return data, ""
}
