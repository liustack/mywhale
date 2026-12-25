package engine

import (
	"context"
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
	byUser  bool // the user set the turn off, or has spoken in it
	outside bool
	message int64             // of the chat, that it is answering
	handoff int64             // the request of another whale it is answering, 0 for none
	root    int64             // see handoffRow
	foreign map[string]bool   // calls to other tools that are not over
	own     map[string]string // calls to ours, and which
	coming  map[string]coming // messages not read yet, by request
}

// open registers a session.
func (s *sessions) open(id string, l live) {
	l.foreign, l.own, l.coming = map[string]bool{}, map[string]string{}, map[string]coming{}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[id] = &l
}

func (s *sessions) readOutside(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id] == nil || s.byID[id].outside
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

// coming is a message on its way to a session. It only counts once the whale
// has read it: until then it still goes by what it had in front of it.
type coming struct {
	message int64 // of the user, or 0 for one of the application
	// outside says that something with it was not written by the user, such as a
	// file.
	outside   bool
	cause     cause // of one of the application
	unwatched bool  // see outgoing
}

// send notes a message before it goes out.
func (s *sessions) send(id, request string, m coming) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.byID[id]; l != nil {
		l.coming[request] = m
	}
}

// read is for a message the whale has in front of it now.
func (l *live) read(request string) {
	m, ok := l.coming[request]
	delete(l.coming, request)
	l.byUser = l.byUser || messageOf(request) != 0 || ok && !m.unwatched
	switch {
	case !ok: // of an earlier process, or a round of tidying up
	case m.message != 0:
		l.message, l.handoff, l.root, l.outside = m.message, 0, 0, m.outside
	default:
		// What was read stays read, whoever speaks but the user. A message with
		// no cause goes on with what there was.
		l.outside = l.outside || m.outside
		if m.cause.root != 0 {
			l.message, l.handoff, l.root = m.cause.message, m.cause.handoff, m.cause.root
		}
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
		l.running, l.byUser = true, false // see read, dsh begins turns by itself as well
	case TurnEnded:
		l.running = false
		clear(l.foreign)
		clear(l.own)
	case MessageRead:
		l.read(w.RequestID)
	case MessageDropped:
		delete(l.coming, w.RequestID)
	case ToolStarted:
		if name, ours := strings.CutPrefix(w.Tool, ownTools); ours {
			l.own[w.CallID] = name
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
// When several do at the same moment, the one the model says it is in counts,
// and it is taken to have read whatever any of them has. again is closed when
// it is worth another look.
func (s *sessions) using(c tools.Caller, tool string) (at live, ok bool, again <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []*live
	outside := false
	for _, l := range s.byID {
		if l.whale != c.WhaleID {
			continue
		}
		for _, name := range l.own {
			if name == tool {
				all = append(all, l)
				outside = outside || l.outside
				break
			}
		}
	}
	for _, l := range all {
		if len(all) == 1 || l.task == c.TaskID {
			at = *l
			at.outside = outside
			return at, true, s.called
		}
	}
	return live{}, false, s.called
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
		at, ok, again := e.sessions.using(c, tool)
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
	ev.Task, ev.MessageID, ev.ExternalSeen = at.task, at.message, at.outside
	return ev, err
}
