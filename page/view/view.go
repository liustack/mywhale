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
	"sync/atomic"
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
	turns *turns
	rules func() (*mygo.ContentRules, error)
	shown *shown

	// open is changed by tests only.
	open func(mygo.WindowOptions) *mygo.Window
}

// New makes a Viewer, whose looks are given up as quit ends. The application has
// to run its loop on the main thread.
func New(quit context.Context, log func(error)) (*Viewer, error) {
	v := &Viewer{quit: quit, log: log, turns: &turns{}, shown: &shown{}, open: mygo.NewWindow}
	v.rules = sync.OnceValues(func() (*mygo.ContentRules, error) { return mygo.CompileContentRules(scheme, rules) })
	return v, protocol.HandleFunc(scheme, v.shown.serve)
}

// Look opens a page and says what came of it. It waits for its turn, begins again
// when the user opens a page meanwhile, and is back as soon as ctx or the
// application ends, whatever the main thread and the page are doing. What is left
// to clear away then is done behind, before the next page has its turn.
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
	for {
		turn, end := context.WithCancel(ctx)
		var gave atomic.Bool // way to the user
		if !v.turns.take(ctx, func() { gave.Store(true); end() }) {
			end()
			return late()
		}
		out := make(chan page.Look, 1)
		go func() {
			defer v.turns.give()
			defer end()
			out <- v.look(turn, path)
		}()
		select {
		case l := <-out:
			switch {
			case gave.Load() && l.Thumb == nil: // it was cut short, whatever it had found by then
			case l.Why == page.WhyLate:
				return late()
			default:
				return l
			}
		case <-ctx.Done():
			return late()
		}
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

// frame is what a page runs in: a window nobody sees, or a view in the window of
// the user.
type frame interface {
	Page() *mygo.Page
	CapturePageAs(mygo.CaptureOptions) ([]byte, error)
	Destroy()
}

// visit is a page while it runs.
type visit struct {
	host string
	path string // of the page
	body []byte
	root *os.Root
	from *shown

	mu    sync.Mutex
	found page.Findings
	pid   int // of its process, 0 while there is none

	in     frame
	loaded chan struct{}
	gone   chan struct{} // its process ended
	over   func()        // closes gone
	// leads hears where a press of the user would have led out of the page to,
	// nil when nobody presses anything. It is called on the main thread.
	leads func(address string)
}

// enter is the only way in which a page gets to run, for a look and for the user
// alike: open makes what it runs in, with the options given here and no others. A
// look hears nothing, and Run says when the user does.
// The page has not loaded yet. leave ends it.
func (v *Viewer) enter(path string, body []byte, open func(mygo.PageOptions) (frame, error)) (*visit, error) {
	rules, err := v.rules()
	if err != nil {
		return nil, err
	}
	s := &visit{host: strings.ToLower(rand.Text()), path: path, body: body, from: v.shown, loaded: make(chan struct{}), gone: make(chan struct{})}
	s.over = sync.OnceFunc(func() { close(s.gone) })
	if s.root, err = os.OpenRoot(s.dir()); err != nil {
		return nil, err
	}
	if s.in, err = open(mygo.PageOptions{
		Untrusted: true, Session: mygo.NewEphemeralSession(), ContentRules: []*mygo.ContentRules{rules},
		PreloadScript: preload, PreloadAllFrames: true, DevTools: mygo.DevToolsDisabled,
	}); err != nil {
		s.root.Close()
		return nil, err
	}
	s.listen()
	s.in.Page().SetAudioMuted(true)
	v.shown.add(s)
	return s, nil
}

// leave closes a page and what it was let have. now ends its process at once
// too, which WebKit would do in a second or so, and in an endless loop not at all.
func (s *visit) leave(now bool) {
	if now {
		s.kill()
	}
	s.in.Destroy()
	s.from.drop(s)
	s.root.Close()
}

// kill does not wait for the main thread. As long as the page is there, the
// process is its own.
func (s *visit) kill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pid > 1 {
		syscall.Kill(s.pid, syscall.SIGKILL)
		s.pid = 0
	}
}

func (v *Viewer) show(ctx context.Context, path string, body []byte) (page.Look, error) {
	s, err := v.enter(path, body, func(o mygo.PageOptions) (frame, error) {
		return v.open(mygo.WindowOptions{Title: "page", Unseen: true, Width: page.Width, Height: page.Height, Page: o}), nil
	})
	if err != nil {
		return page.Look{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	picture, thumb, blank, why := s.see(ctx)
	s.leave(why != "")

	s.mu.Lock()
	defer s.mu.Unlock()
	return page.Look{Verdict: s.found.Verdict(why, blank), Picture: picture, Thumb: thumb}, nil
}

// see waits for the page and takes its pictures. why says what kept it from that.
func (s *visit) see(ctx context.Context) (picture, thumb []byte, blank bool, why page.Why) {
	if err := s.in.Page().LoadURL(s.url()); err != nil {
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
	s.asked(ctx)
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
		n, why := s.ask(ctx, frames, answerTime)
		if why != "" {
			return why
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

// ask has the page work something out.
func (s *visit) ask(ctx context.Context, code string, limit time.Duration) (any, page.Why) {
	in, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	v, err := s.in.Page().EvalContext(in, code)
	switch {
	case ctx.Err() != nil:
		return nil, page.WhyLate
	case in.Err() == context.DeadlineExceeded:
		return nil, page.WhyStuck
	case err != nil:
		return nil, page.WhyGone
	}
	return v, ""
}

// asked notes what the page wanted from outside that WebKit does not tell of. One
// that does not answer any more has told all it will.
func (s *visit) asked(ctx context.Context) {
	all, _ := s.ask(ctx, wanted, answerTime)
	list, _ := all.([]any)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range list {
		if a, ok := a.(string); ok {
			s.found.Network(a)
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
		data, err = s.in.CapturePageAs(o)
	}()
	if why := s.wait(ctx, done, shotTime); why != "" {
		return nil, why
	}
	if err != nil || len(data) == 0 {
		return nil, page.WhyStill
	}
	return data, ""
}
