package engine

import (
	"context"
	"strings"
	"sync"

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
}

type live struct {
	whale, task int64
	running     bool
	outside     bool
	message     int64           // the user's message it is answering
	foreign     map[string]bool // calls to other tools that are not over
}

// open registers a session. One that was resumed counts as having read outside
// content until the user speaks, as we did not see what it did before.
func (s *sessions) open(id string, whaleID, taskID int64, resumed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[id] = &live{whale: whaleID, task: taskID, outside: resumed, foreign: map[string]bool{}}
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
		l.message, l.outside = message, files
	}
}

// watch takes in a signal and gives the whale it is for.
func (s *sessions) watch(sig Signal) (whaleID int64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.byID[sig.Session]
	if l == nil {
		return 0, false
	}
	switch w := sig.What.(type) {
	case TurnStarted:
		l.running = true
	case TurnEnded:
		l.running = false
		clear(l.foreign)
	case ToolStarted:
		if !strings.HasPrefix(w.Tool, ownTools) {
			l.outside, l.foreign[w.CallID] = true, true
		}
	case ToolEnded:
		// The user may have spoken while it ran, and the result comes after.
		if l.foreign[w.CallID] {
			l.outside = true
			delete(l.foreign, w.CallID)
		}
	case JobEnded:
		l.outside = true // dsh tells the model what the command printed
	}
	return l.whale, true
}

const noSuchTask = tools.Refusal("There is no long task with that number at work. Leave task_id out in the main chat.")

// evidence is what is known about the turn a memory tool is called in. The
// model says itself which task it is in, and may forget to, so without a task
// any session of the whale at work counts.
func (e *Engine) evidence(_ context.Context, c tools.Caller) (memory.Evidence, error) {
	s := &e.sessions
	s.mu.Lock()
	defer s.mu.Unlock()
	ev := memory.Evidence{Speaker: c.WhaleID, Quotes: e.whales}
	found, running := false, false
	for _, l := range s.byID {
		if l.whale != c.WhaleID || c.TaskID != 0 && l.task != c.TaskID {
			continue
		}
		if l.task == c.TaskID {
			found, ev.MessageID = true, l.message
		}
		if l.running {
			running = true
			ev.ExternalSeen = ev.ExternalSeen || l.outside
		}
	}
	if c.TaskID != 0 && !found {
		return memory.Evidence{}, noSuchTask
	}
	// A call that arrives when no turn is known to run is trusted with nothing.
	ev.ExternalSeen = ev.ExternalSeen || !running
	return ev, nil
}
