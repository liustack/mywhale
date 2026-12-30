package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
)

// sessions knows every open dsh session: whose it is, and whether it has read
// anything from outside since the user last spoke. It is kept by the reader of
// signals and not by the whale's goroutine, since memory tools ask for it the
// moment they are called.
type sessions struct {
	// passing is held while a signal is taken in here and handed on.
	passing sync.Mutex

	mu   sync.Mutex
	byID map[string]*live
	// called is closed when a session begins to use a tool, and replaced.
	called chan struct{}
}

type live struct {
	who
	running bool
	byUser  bool // the user set the turn off, or has spoken in it
	woke    bool // the app set the turn off for the inbox, see answerDoor
	outside bool
	// afar is outside, but for the files on this computer: what was read since
	// came from a page, a connector, a skill, a command or a session of before.
	afar    bool
	message int64                // of the chat, that it is answering
	heard   []int64              // messages of the user it has read in this turn
	handoff int64                // the request of another whale it is answering, 0 for none
	root    int64                // see handoffRow
	foreign map[string]*openCall // calls to other tools that are not over
	own     map[string]*openCall // calls to ours
	coming  map[string]coming    // messages not read yet, by request
	// ready are the pages that were good at a check in this turn and have not
	// been handed over since, in the order they were, see waiting.
	ready []string
}

// openCall is a call to a tool. One of ours goes by the name we have for it, any
// other by the one it has in dsh.
type openCall struct {
	tool  string
	args  string // as plain gives them
	taken bool   // see take
}

// open registers a session.
func (s *sessions) open(id string, l live) {
	l.foreign, l.own, l.coming = map[string]*openCall{}, map[string]*openCall{}, map[string]coming{}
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
		return cmp.Or(cmp.Compare(x.task, y.task), cmp.Compare(a, b))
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

// waiting gives a page that was good at a check in the turn of w and has not
// been handed over since, the first of them. Empty when there is none.
func (s *sessions) waiting(w who) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.byID {
		if l.who == w && l.running && len(l.ready) > 0 {
			return l.ready[0]
		}
	}
	return ""
}

// isReady notes that a page was good at a check in the turn of w.
func (s *sessions) isReady(w who, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.byID {
		if l.who == w && l.running && !slices.Contains(l.ready, path) {
			l.ready = append(l.ready, path)
		}
	}
}

// handedOver is for pages that were handed over in the turn of w.
func (s *sessions) handedOver(w who, paths []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.byID {
		if l.who == w {
			l.ready = slices.DeleteFunc(l.ready, func(p string) bool { return slices.Contains(paths, p) })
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
	woke      bool  // see live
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
	l.woke = l.woke || ok && m.woke
	switch {
	case !ok: // of an earlier process, or a round of tidying up
	case m.message != 0:
		l.message, l.handoff, l.root, l.outside, l.afar = m.message, 0, 0, m.outside, m.outside
		l.heard = append(l.heard, m.message)
	default:
		// What was read stays read, whoever speaks but the user. A message with
		// no cause goes on with what there was.
		l.outside, l.afar = l.outside || m.outside, l.afar || m.outside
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
		l.running, l.byUser, l.woke, l.heard, l.ready = true, false, false, nil, nil // see read, dsh begins turns by itself as well
	case TurnEnded:
		l.running = false
		clear(l.foreign)
		clear(l.own)
	case MessageRead:
		l.read(w.RequestID)
	case MessageDropped:
		delete(l.coming, w.RequestID)
	case ToolStarted:
		if name, ours := toolname.Ours(w.Tool); ours {
			l.own[w.CallID] = &openCall{tool: name, args: plain(w.Args)}
		} else if !toolname.Loads(w.Tool) && w.Tool != questionTool {
			// dsh answers loading itself and says no more than the names. What
			// comes back from a question is what the user answered on our card.
			l.outside, l.foreign[w.CallID] = true, &openCall{tool: w.Tool, args: plain(w.Args)}
			l.afar = l.afar || !slices.Contains(FileTools, w.Tool)
		}
		close(s.called)
		s.called = make(chan struct{})
	case ToolEnded:
		delete(l.own, w.CallID)
		// The user may have spoken while it ran, and the result comes after.
		if f := l.foreign[w.CallID]; f != nil {
			l.outside, l.afar = true, l.afar || !slices.Contains(FileTools, f.tool)
			delete(l.foreign, w.CallID)
		}
	case JobEnded:
		l.outside, l.afar = true, true // dsh tells the model what the command printed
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
	outside, afar := false, false
	for _, l := range s.byID {
		if l.whale != c.WhaleID || l.look != c.Look {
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
			outside, afar = outside || l.outside, afar || l.afar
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
	at.outside, at.afar = outside, afar
	return at, true, s.called
}

// placed is a call dsh told of.
type placed struct {
	who
	session, call string
}

// take finds the call of a whale that has come in, for the user to be asked about
// it. tool is its name in dsh, of a connector or of ours. Nobody else is given the same one. It has to be a call
// with these arguments, or with loose the only one to the tool: dsh may write
// them in its own way. A call that could be from two sessions is from none.
func (s *sessions) take(whaleID int64, tool, args string, loose bool) (at placed, ok bool, again <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, ours := toolname.Ours(tool)
	if !ours {
		name = tool
	}
	calls := func(l *live) map[string]*openCall {
		if ours {
			return l.own
		}
		return l.foreign
	}
	var all, alike []placed
	for id, l := range s.byID {
		for call, k := range calls(l) {
			// Nobody is asked about what one that only looks would do.
			if l.whale != whaleID || l.look || k.tool != name || k.taken {
				continue
			}
			p := placed{l.who, id, call}
			all = append(all, p)
			if k.args == args {
				alike = append(alike, p)
			}
		}
	}
	if len(alike) == 0 && loose && len(all) == 1 {
		alike = all
	}
	if len(alike) == 0 || slices.ContainsFunc(alike, func(p placed) bool { return p.session != alike[0].session }) {
		return placed{}, false, s.called
	}
	at = slices.MinFunc(alike, func(a, b placed) int { return cmp.Compare(a.call, b.call) })
	calls(s.byID[at.session])[at.call].taken = true
	return at, true, nil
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

// evidence is what is known about the turn a memory tool is called in, and that
// turn. A call that cannot be placed is trusted with nothing.
func (e *Engine) evidence(ctx context.Context, c tools.Caller, tool string) (memory.Evidence, live, error) {
	ev := memory.Evidence{Speaker: c.WhaleID, Quotes: e.whales, ExternalSeen: true}
	at, err := e.locate(ctx, c, tool)
	if err == outOfTurn {
		return ev, live{}, nil
	}
	ev.Task, ev.MessageID, ev.ExternalSeen = at.task, at.message, at.outside
	// Not merely a turn that came of something they said earlier.
	ev.InFront = at.task == 0 && at.handoff == 0 && slices.Contains(at.heard, at.message)
	return ev, at, err
}
