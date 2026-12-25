package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/tools"
)

// ownTools is how dsh names the tools of our server.
const ownTools = "mcp__mywhale__"

// sessions knows every open dsh session: whose it is, and whether it has read
// anything from outside since the user last spoke. It is kept by the reader of
// signals and not by the whale's goroutine, since memory tools ask for it the
// moment they are called.
type sessions struct {
	mu   sync.Mutex
	byID map[string]*live
	// called is closed when a session begins to use one of our tools, and
	// replaced.
	called chan struct{}
}

type live struct {
	who
	running bool
	outside bool
	message int64              // of the chat, that it is answering
	handoff int64              // the request of another whale it is answering, 0 for none
	root    int64              // see handoffRow
	foreign map[string]bool    // calls to other tools that are not over
	own     map[string]ownCall // calls to ours
}

// ownCall is a call to one of our tools.
type ownCall struct {
	tool string
	args string // as plain gives them
}

// open registers a session.
func (s *sessions) open(id string, l live) {
	l.foreign, l.own = map[string]bool{}, map[string]ownCall{}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[id] = &l
}

func (s *sessions) readOutside(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id] == nil || s.byID[id].outside
}

// of gives the sessions of a whale, its chat first.
func (s *sessions) of(whaleID int64) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for id, l := range s.byID {
		if l.whale == whaleID {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		x, y := s.byID[a], s.byID[b]
		return cmp.Or(cmp.Compare(x.task, y.task), cmp.Compare(x.thread, y.thread), cmp.Compare(a, b))
	})
	return out
}

func (s *sessions) close(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, id)
}

func (s *sessions) closeWhale(whaleID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, l := range s.byID {
		if l.whale == whaleID {
			delete(s.byID, id)
		}
	}
}

// said notes a new message of the user. What comes with it as a file is
// outside content: the user did not write it.
func (s *sessions) said(id string, message int64, files bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.byID[id]; l != nil {
		l.message, l.handoff, l.root, l.outside = message, 0, 0, files
	}
}

// given notes a message of the application. One with no cause goes on with
// what there was. What was read stays read, whoever speaks but the user.
func (s *sessions) given(id string, why cause) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.byID[id]
	if l == nil {
		return
	}
	l.outside = l.outside || why.outside
	if why.root != 0 {
		l.message, l.handoff, l.root = why.message, why.handoff, why.root
	}
}

// watch takes in a signal and gives whom it is for.
func (s *sessions) watch(sig Signal) (w who, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.byID[sig.Session]
	if l == nil {
		return who{}, false
	}
	switch w := sig.What.(type) {
	case TurnStarted:
		l.running = true
	case TurnEnded:
		l.running = false
		clear(l.foreign)
		clear(l.own)
	case ToolStarted:
		if name, ours := strings.CutPrefix(w.Tool, ownTools); ours {
			l.own[w.CallID] = ownCall{name, plain(w.Args)}
			close(s.called)
			s.called = make(chan struct{})
		} else {
			l.outside, l.foreign[w.CallID] = true, true
		}
	case ToolEnded:
		delete(l.own, w.CallID)
		// The user may have spoken while it ran, and the result comes after.
		if l.foreign[w.CallID] {
			l.outside = true
			delete(l.foreign, w.CallID)
		}
	case JobEnded:
		l.outside = true // dsh tells the model what the command printed
	}
	return l.who, true
}

// using finds the session of a whale that has a call to one of our tools open.
// When several do at the same moment, the one that gave these arguments counts,
// and among those that gave the same the one the model says it is in. It is
// taken to have read whatever any of them has. A call that could be from two is
// from none. again is closed when it is worth another look.
func (s *sessions) using(c tools.Caller, tool, args string) (at live, ok bool, again <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all, alike []*live
	outside := false
	for _, l := range s.byID {
		if l.whale != c.WhaleID {
			continue
		}
		uses, gave := false, false
		for _, k := range l.own {
			if k.tool == tool {
				uses, gave = true, gave || k.args == args
			}
		}
		if uses {
			all = append(all, l)
			outside = outside || l.outside
		}
		if gave {
			alike = append(alike, l)
		}
	}
	if len(all) > 1 {
		all = alike
	}
	if len(all) > 1 {
		all = slices.DeleteFunc(all, func(l *live) bool { return l.task != c.TaskID })
	}
	if len(all) != 1 {
		return live{}, false, s.called
	}
	at = *all[0]
	at.outside = outside
	return at, true, s.called
}

// plain writes arguments the one way that two copies of them share.
func plain(args json.RawMessage) string {
	var v any
	if json.Unmarshal(args, &v) != nil {
		return string(args)
	}
	out, err := json.Marshal(v)
	if err != nil {
		panic(err) // it was JSON
	}
	return string(out)
}

// hasThread says whether any thread of a whale has a session.
func (s *sessions) hasThread(whaleID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.byID {
		if l.whale == whaleID && l.thread != 0 {
			return true
		}
	}
	return false
}

// signalLag is how far the signal of a call may be behind the call itself.
const signalLag = 2 * time.Second

// locate finds out which session a call to one of our tools comes from. The
// token only tells the whale, and what the model says about its task is not
// proof. dsh reports every call it makes under its session, and that is.
func (e *Engine) locate(ctx context.Context, c tools.Caller, tool string) (live, error) {
	late, cancel := e.timeout(signalLag)
	defer cancel()
	for {
		at, ok, again := e.sessions.using(c, tool, plain(tools.Arguments(ctx)))
		if ok {
			return at, nil
		}
		select {
		case <-again:
		case <-ctx.Done():
			return live{}, ctx.Err()
		case <-late.Done():
			return live{}, outOfTurn
		}
	}
}

// evidence is what is known about the turn a memory tool is called in. A call
// that cannot be placed is trusted with nothing.
func (e *Engine) evidence(ctx context.Context, c tools.Caller, tool string) (memory.Evidence, error) {
	ev := memory.Evidence{Speaker: c.WhaleID, Quotes: e.whales, ExternalSeen: true}
	at, err := e.locate(ctx, c, tool)
	if err == outOfTurn {
		return ev, nil
	}
	ev.Task, ev.Thread, ev.MessageID, ev.ExternalSeen = at.task, at.thread, at.message, at.outside
	return ev, err
}
