package engine

import (
	"context"
	"sync"
)

// EventKind says what an Event is about.
type EventKind string

const (
	// MessageAdded and MessageChanged carry the whole Message.
	MessageAdded   EventKind = "message_added"
	MessageChanged EventKind = "message_changed"
	// ReplyGrew carries MessageID, the new Text, and From.
	ReplyGrew EventKind = "reply_grew"
	// ThoughtGrew carries Text. Thinking is not kept.
	ThoughtGrew EventKind = "thought_grew"
	// StatusChanged carries Status.
	StatusChanged EventKind = "status_changed"
	// TaskChanged carries the whole Task.
	TaskChanged EventKind = "task_changed"
	// RoutinesChanged says that the routines of WhaleID, or their runs, are to
	// be read again.
	RoutinesChanged EventKind = "routines_changed"
	// ArtifactsChanged says that the files WhaleID handed over are to be read
	// again.
	ArtifactsChanged EventKind = "artifacts_changed"
	// BusyChanged carries Busy. An updater that waits goes on when it is over.
	BusyChanged EventKind = "busy_changed"
	// WhalesChanged says that the list of whales is to be read again.
	WhalesChanged EventKind = "whales_changed"
	// MemoriesChanged says that memories of WhaleID, or the profile for 0,
	// are to be read again.
	MemoriesChanged EventKind = "memories_changed"
	// SkillsChanged says that the installed skills, or how the whales stand to
	// them, are to be read again.
	SkillsChanged EventKind = "skills_changed"
	// ConnectorsChanged is the same for connectors.
	ConnectorsChanged EventKind = "connectors_changed"
	// BrowserChanged says that Browser of WhaleID is to be read again.
	BrowserChanged EventKind = "browser_changed"
	// ComputerChanged says that Computer is to be read again.
	ComputerChanged EventKind = "computer_changed"
	// ComputerMoved says that AtComputer is to be read again. WhaleID has the computer,
	// or had it.
	ComputerMoved EventKind = "computer_moved"
	// CalendarsChanged says that Calendars is to be read again.
	CalendarsChanged EventKind = "calendars_changed"
	// ModelsChanged says that Models is to be read again.
	ModelsChanged EventKind = "models_changed"
	// DraftChanged says that the input box of WhaleID is to be read again, see
	// Draft: the engine put into it what a new whale was to begin with and
	// could not be handed. It does so only when the box was empty.
	DraftChanged EventKind = "draft_changed"
	// HealthChanged says that Health is to be read again.
	HealthChanged EventKind = "health_changed"
	// Lost says that events before this one were dropped because the
	// subscriber fell too far behind: everything is to be read again. The
	// events after it are complete.
	Lost EventKind = "lost"
)

// Event is one change. Those of one whale come in the order they happened.
type Event struct {
	Kind    EventKind
	WhaleID int64 // 0 when it is not about one whale
	// TaskID is the long task whose log it is about, 0 for the chat.
	TaskID int64

	Busy      *BusyReport
	Task      *Task
	Message   *Message
	MessageID int64
	Text      string
	// From is how many bytes the reply had before Text. A subscriber that read
	// the message in between has some of it already.
	From   int
	Status *Status
}

// queueSize is how many events wait for a subscriber before it loses them.
const queueSize = 4096

// Subscription hands out events. A slow subscriber holds up nobody.
type Subscription struct {
	hub    *hub
	mu     sync.Mutex
	queue  []Event
	closed bool
	wake   chan struct{}
}

// Next waits for the next event. It reports false once the subscription or the
// engine is closed, or ctx has ended.
func (s *Subscription) Next(ctx context.Context) (Event, bool) {
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			e := s.queue[0]
			s.queue = s.queue[1:]
			s.mu.Unlock()
			return e, true
		}
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return Event{}, false
		}
		select {
		case <-s.wake:
		case <-ctx.Done():
			return Event{}, false
		}
	}
}

// Close ends the subscription. What is queued can still be read.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	delete(s.hub.subs, s)
	s.hub.mu.Unlock()
	s.end()
}

func (s *Subscription) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.wake)
	}
}

func (s *Subscription) put(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if len(s.queue) >= queueSize {
		s.queue = append(s.queue[:0:0], Event{Kind: Lost})
	}
	s.queue = append(s.queue, e)
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

type hub struct {
	mu     sync.Mutex
	subs   map[*Subscription]bool
	closed bool
}

func (h *hub) subscribe() *Subscription {
	s := &Subscription{hub: h, wake: make(chan struct{}, 1)}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		s.closed = true
		return s
	}
	h.subs[s] = true
	return s
}

func (h *hub) emit(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		s.put(e)
	}
}

func (h *hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		s.end()
	}
	clear(h.subs)
}
