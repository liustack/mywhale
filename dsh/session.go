package dsh

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// maxQueued bounds the events waiting for a slow reader, in bytes. Past it
	// the session stops queueing and reads the rest from dsh's log later.
	maxQueued = 4 << 20
	// argumentsLimit is how long an approval waits for the tool call it is
	// about. The two arrive on different streams.
	argumentsLimit = time.Second
	stopLimit      = 20 * time.Second
	// killLimit is how long a command may take to end. dsh kills it for good
	// after 3 seconds.
	killLimit     = 6 * time.Second
	activateLimit = 10 * time.Second
	pollEvery     = 50 * time.Millisecond
	historyPage   = 200
)

// Session is one conversation with a whale.
type Session struct {
	id    string
	whale Whale
	c     *Client

	mu      sync.Mutex
	changed chan struct{} // closed and replaced on every change below
	queue   []queued
	size    int
	ended   error
	opened  bool  // the first snapshot is in
	since   int64 // last entry of the first snapshot

	// live follows the log without gaps. out follows what the reader of Next
	// was given and stands still while lagging.
	live, out reader
	lagging   bool
	catching  bool // the rest of the log is on its way
	draft     *draft

	stream  int // counts follow streams, only the latest one is listened to
	unlink  func()
	filling bool // history is being fetched, held is waiting for it
	held    []followed
	early   []*request // approvals and questions whose tool call is not in yet
	// questioned are the tool calls whose question was handed out.
	questioned map[string]bool

	skip    int64 // entries up to this one are only read, not told
	telling int64 // the entry that events are being queued for
	handled int64 // the reader of Next is done with everything up to this entry
	waiting bool  // it waits, and nothing is queued
}

type queued struct {
	event  Event
	text   []byte // text of a delta, which grows while it waits
	before int64  // the last entry whose events come ahead of it
}

// draft is the answer being written.
type draft struct {
	id         string
	turn, step int
	sent       map[int]int // bytes handed out per block
	calls      map[int]*draftedCall
}

func newDraft(id string, turn, step int) *draft {
	return &draft{id: id, turn: turn, step: step, sent: map[int]int{}, calls: map[int]*draftedCall{}}
}

// draftedCall is a tool call being written, by its block.
type draftedCall struct {
	id, name string
	args     []byte
	depth    int  // of brackets, behind the last byte of args
	quoted   bool // in a string there
	escaped  bool // behind a backslash in one
}

// write takes more of the arguments. It returns the complete ones as a JSON object
// when there are more of them now. The last one never counts: that it is over
// shows only at the end of the call.
func (c *draftedCall) write(text string) string {
	whole := 0
	for i, b := range []byte(text) {
		switch {
		case c.escaped:
			c.escaped = false
		case c.quoted:
			c.escaped, c.quoted = b == '\\', b != '"'
		case b == '"':
			c.quoted = true
		case b == '{', b == '[':
			c.depth++
		case b == '}', b == ']':
			c.depth--
		case b == ',' && c.depth == 1:
			whole = len(c.args) + i
		}
	}
	c.args = append(c.args, text...)
	if whole == 0 {
		return ""
	}
	return string(c.args[:whole]) + "}"
}

// SessionOptions describe a new session.
type SessionOptions struct {
	// Whale is the ID from Config.
	Whale string
	// WorkDir is where the whale works and may write. Empty means the work
	// directory in the whale's Home.
	WorkDir string
	// WithoutBriefing accepts a WorkDir outside the whale's Home. The whale
	// then does not see its AGENTS.md.
	WithoutBriefing bool
}

// NewSession starts a conversation.
func (c *Client) NewSession(ctx context.Context, o SessionOptions) (*Session, error) {
	w, ok := c.whale(o.Whale)
	if !ok {
		return nil, bad("SessionOptions.Whale", "is not in the config: %q", o.Whale)
	}
	if err := c.WhaleErr(w.ID); err != nil {
		return nil, err
	}
	dir := o.WorkDir
	switch {
	case dir == "" && w.Home == "":
		return nil, bad("SessionOptions.WorkDir", "is empty and whale %s has no Home", w.ID)
	case dir == "":
		dir = WorkDir(w.Home)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	case w.Home != "" && !o.WithoutBriefing && (dir == w.Home || !within(dir, w.Home)):
		return nil, ErrOutsideHome
	}
	// dsh would create a missing directory.
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return nil, bad("SessionOptions.WorkDir", "is not a directory: %q", dir)
	}
	if slices.ContainsFunc(w.SkillDirs, func(skills string) bool { return within(skills, dir) }) {
		return nil, bad("SessionOptions.WorkDir", "%q holds the whale's skills, it could rewrite them", dir)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	err := c.call(ctx, "session/create", request1(obj{"cwd": dir, "agentPreset": w.ID}), &created)
	if err != nil {
		return nil, err
	}
	return c.open(ctx, created.SessionID, -1)
}

// OpenSession continues a conversation, also one from an earlier dsh process.
// Next first returns everything that happened after the entry numbered after.
// Pass -1 for the whole history, and FromNow for none of it.
func (c *Client) OpenSession(ctx context.Context, id string, after int64) (*Session, error) {
	return c.open(ctx, id, after)
}

// FromNow has OpenSession leave out what happened before.
const FromNow int64 = -2

func request1(fields obj) obj { return obj{"request": fields} }

func (c *Client) open(ctx context.Context, id string, after int64) (*Session, error) {
	s := &Session{
		id: id, c: c,
		changed: make(chan struct{}),
		live:    newReader(after), out: newReader(after),
		questioned: map[string]bool{},
	}
	c.mu.Lock()
	if _, open := c.sessions[id]; open {
		c.mu.Unlock()
		return nil, bad("session", "%s is already open", id)
	}
	c.sessions[id] = s
	l := c.link
	checked, known := c.checked[id]
	c.mu.Unlock()
	if known {
		// dsh repeats it only when something changes.
		s.mu.Lock()
		s.push(checked)
		s.mu.Unlock()
	}
	if l != nil {
		s.follow(l, true)
	}
	err := s.await(ctx, func() bool { return s.opened })
	if err == nil {
		err = c.WhaleErr(s.whale.ID)
	}
	if err == nil {
		err = s.SetPermission(ctx, s.whale.Permission)
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// SetPermission gives the session a level, in force once this is back. What it has
// asked before still waits for its answer. A session that opens gets the level of
// its whale this way: a new one starts read-only, and an old one still has what it
// was last given.
func (s *Session) SetPermission(ctx context.Context, want Permission) error {
	ctx, cancel := context.WithTimeout(ctx, activateLimit)
	defer cancel()
	for {
		var got struct {
			CurrentValue Permission `json:"currentValue"`
		}
		err := s.c.callSafe(ctx, "permissionPresets/set", request1(obj{"sessionId": s.id, "preset": want}), &got)
		var refused *RemoteError
		if errors.As(err, &refused) && refused.Code == "gateway/bad-request" {
			// An old session comes alive in the background after it is opened.
			select {
			case <-time.After(pollEvery):
				continue
			case <-ctx.Done():
				return err
			}
		}
		if err == nil && got.CurrentValue != want {
			return &ProtocolError{Problem: "permission is " + string(got.CurrentValue) + " after setting " + string(want)}
		}
		return err
	}
}

// ID names the session for OpenSession.
func (s *Session) ID() string { return s.id }

// Whale is the ID of the whale the session belongs to.
func (s *Session) Whale() string { return s.whale.ID }

// Close stops listening. The session itself goes on, use Stop to end its turn.
func (s *Session) Close() {
	s.c.mu.Lock()
	delete(s.c.sessions, s.id)
	s.c.mu.Unlock()
	s.end(ErrClosed)
}

func (s *Session) end(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endLocked(err)
}

func (s *Session) endLocked(err error) {
	if s.ended != nil {
		return
	}
	s.ended = err
	s.stream++
	if s.unlink != nil {
		go s.unlink()
	}
	s.broadcast()
}

func (s *Session) broadcast() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// await blocks until ready, called with s.mu held, says so.
func (s *Session) await(ctx context.Context, ready func() bool) error {
	for {
		s.mu.Lock()
		if ready() {
			s.mu.Unlock()
			return nil
		}
		if s.ended != nil {
			defer s.mu.Unlock()
			return s.ended
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Next returns the next event, in the order things happened, and waits for one
// when there is none. After the last event it returns why the session ended:
// ErrClosed, a *CrashError, or a failed check.
//
// Falling behind is safe. Deltas are merged, and what no longer fits in memory
// is read again from dsh's log. Approvals and questions are always kept, so
// they may arrive ahead of older events then.
func (s *Session) Next(ctx context.Context) (Event, error) {
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			q := s.queue[0]
			s.waiting, s.handled = false, max(s.handled, q.before)
			s.queue[0] = queued{}
			s.queue = s.queue[1:]
			e := q.event
			switch d := e.(type) {
			case TextDelta:
				d.Text = string(q.text)
				e = d
			case ReasoningDelta:
				d.Text = string(q.text)
				e = d
			}
			s.size -= e.size()
			behind := s.lagging && !s.catching && s.size < maxQueued/8
			s.catching = s.catching || behind
			s.mu.Unlock()
			if behind {
				s.catchUp()
			}
			return e, nil
		}
		if !s.waiting {
			s.waiting = true
			s.broadcast()
		}
		if s.ended != nil {
			defer s.mu.Unlock()
			return nil, s.ended
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Sync returns once the reader of Next is done with everything that has
// happened in dsh up to now. It takes the next call of Next as the sign that it
// is, so the reader itself must not call it.
func (s *Session) Sync(ctx context.Context) error {
	st, err := s.state(ctx)
	if err != nil {
		return err
	}
	return s.await(ctx, func() bool {
		if s.waiting && len(s.queue) == 0 && !s.lagging {
			s.handled = s.out.seq
		}
		return s.handled >= st.Cursor
	})
}

func (s *Session) push(e Event) {
	before := s.out.seq
	if s.telling > 0 {
		before = s.telling - 1
	}
	switch d := e.(type) {
	case TextDelta:
		if s.merge(d.Text, func(last Event) bool {
			l, ok := last.(TextDelta)
			return ok && l.Attempt == d.Attempt && l.Block == d.Block
		}) {
			return
		}
		s.queue = append(s.queue, queued{event: d, text: []byte(d.Text), before: before})
	case ReasoningDelta:
		if s.merge(d.Text, func(last Event) bool {
			l, ok := last.(ReasoningDelta)
			return ok && l.Attempt == d.Attempt && l.Block == d.Block
		}) {
			return
		}
		s.queue = append(s.queue, queued{event: d, text: []byte(d.Text), before: before})
	default:
		s.queue = append(s.queue, queued{event: e, before: before})
	}
	s.size += e.size()
	s.broadcast()
}

func (s *Session) merge(text string, same func(Event) bool) bool {
	if len(s.queue) == 0 {
		return false
	}
	last := &s.queue[len(s.queue)-1]
	if !same(last.event) {
		return false
	}
	last.text = append(last.text, text...)
	s.size += len(text)
	return true
}

// catchUp follows the session anew, which brings everything after out.
func (s *Session) catchUp() {
	s.c.mu.Lock()
	l := s.c.link
	s.c.mu.Unlock()
	if l != nil {
		s.follow(l, false)
	}
}

// followed is one message of a session/follow stream.
type followed struct {
	Type string `json:"type"`

	// snapshot
	Header struct {
		AgentPreset string `json:"agentPreset"`
	} `json:"header"`
	Cursor  int64 `json:"cursor"`
	Records []struct {
		Event logEvent `json:"event"`
	} `json:"records"`
	HasMore         bool `json:"hasMore"`
	AssistantStream struct {
		ActiveAttempt *attempt `json:"activeAttempt"`
	} `json:"assistantStream"`

	// event
	Event logEvent `json:"event"`

	// assistant-stream
	Frame struct {
		Type      string `json:"type"`
		AttemptID string `json:"attemptId"`
		Turn      int    `json:"turn"`
		Step      int    `json:"step"`
		Chunk     chunk  `json:"chunk"`
	} `json:"frame"`
}

type chunk struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Text  string `json:"text"`
	// of a tool call, the name with the first one only
	ID   string `json:"id"`
	Name string `json:"name"`
	Args string `json:"argumentsDelta"`
}

// attempt is the answer being written as a snapshot tells it. Runs of deltas
// are packed.
type attempt struct {
	AttemptID string `json:"attemptId"`
	Turn      int    `json:"turn"`
	Step      int    `json:"step"`
	Stream    []struct {
		Type  string   `json:"type"`
		Index int      `json:"index"`
		Texts []string `json:"texts"`
		ID    string   `json:"id"`
		Name  string   `json:"name"`
		Args  []string `json:"args"`
		Chunk chunk    `json:"chunk"`
	} `json:"stream"`
}

func (s *Session) follow(l *link, activate bool) {
	s.mu.Lock()
	if s.ended != nil {
		s.mu.Unlock()
		return
	}
	s.stream++
	n, old := s.stream, s.unlink
	s.unlink, s.filling, s.held = nil, false, nil
	activate = activate || !s.opened
	s.mu.Unlock()
	if old != nil {
		old()
	}
	unlink, err := l.open("session/follow", request1(obj{
		"address":         obj{"kind": "session", "sessionId": s.id},
		"assistantStream": true, "activate": activate,
	}), func(value json.RawMessage, err error) { s.receive(l, n, value, err) })
	if err != nil {
		return // the link is dead, the next one follows again
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n == s.stream {
		s.unlink = unlink
	} else {
		go unlink()
	}
}

func (s *Session) receive(l *link, n int, value json.RawMessage, err error) {
	var m followed
	if err == nil {
		if bad := json.Unmarshal(value, &m); bad != nil {
			err = &ProtocolError{Problem: "session stream: " + bad.Error()}
		}
	} else if errors.Is(err, io.EOF) {
		err = &ProtocolError{Problem: "dsh ended the session stream"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n != s.stream {
		return
	}
	switch {
	case err != nil:
		s.endLocked(err)
	case s.filling:
		s.held = append(s.held, m)
	default:
		s.handle(l, n, m)
	}
}

func (s *Session) handle(l *link, n int, m followed) {
	switch m.Type {
	case "snapshot":
		if !s.opened {
			w, ok := s.c.whale(m.Header.AgentPreset)
			if !ok {
				s.endLocked(&PresetError{Whale: m.Header.AgentPreset, Reason: "is not in the config, but the session belongs to it"})
				return
			}
			if s.out.seq > m.Cursor {
				s.endLocked(bad("session", "%s ends at entry %d, before %d", s.id, m.Cursor, s.out.seq))
				return
			}
			s.whale, s.since = w, m.Cursor
			if s.out.seq == FromNow {
				// The end of the history is read all the same, for what it says
				// about the present.
				s.skip = m.Cursor
				from := m.Cursor
				if len(m.Records) > 0 {
					from = m.Records[0].Event.Seq - 1
				}
				s.live, s.out = newReader(from), newReader(from)
			}
		}
		want := min(s.live.seq, s.out.seq) + 1
		if m.HasMore && len(m.Records) > 0 && m.Records[0].Event.Seq > want {
			s.filling = true
			go s.fill(l, n, m, want)
			return
		}
		s.apply(m)
	case "event":
		s.record(m.Event)
	case "assistant-stream":
		s.write(m)
	}
}

// fill fetches the entries between the last known one and the snapshot, which
// only holds the end of the log.
func (s *Session) fill(l *link, n int, m followed, want int64) {
	for m.HasMore && m.Records[0].Event.Seq > want {
		var page followed
		err := l.call(l.ctx, "session/events", request1(obj{
			"address":   obj{"kind": "session", "sessionId": s.id},
			"beforeSeq": m.Records[0].Event.Seq, "maxMessages": historyPage,
		}), &page)
		if err == nil && len(page.Records) == 0 {
			err = &ProtocolError{Problem: "dsh left a gap in the session history"}
		}
		if err != nil {
			if l.ctx.Err() == nil && !errors.Is(err, errLinkLost) {
				s.end(err)
			}
			return // a new link starts over
		}
		m.Records = append(page.Records, m.Records...)
		m.HasMore = page.HasMore
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n != s.stream {
		return
	}
	s.filling = false
	s.apply(m)
	held := s.held
	s.held = nil
	for _, h := range held {
		if s.ended == nil {
			s.handle(l, n, h)
		}
	}
}

func (s *Session) apply(m followed) {
	s.lagging, s.catching = false, false
	for _, r := range m.Records {
		s.record(r.Event)
	}
	if !s.lagging {
		s.resumeDraft(m.AssistantStream.ActiveAttempt)
	}
	s.opened = true
	s.broadcast()
}

// ofThisRun reports whether this dsh wrote the entry. An earlier one had
// another configuration, so its entries are not checked.
func (s *Session) ofThisRun(e logEvent) bool {
	return e.Seq > s.since || e.Time >= s.c.started.UnixMilli()
}

// record takes one log entry.
func (s *Session) record(e logEvent) {
	if s.ended != nil {
		return
	}
	if e.Seq > s.live.seq {
		if e.Seq != s.live.seq+1 {
			s.failClient(&ProtocolError{Problem: "dsh left a gap in the session log"})
			return
		}
		if _, err := s.live.read(e); err != nil {
			s.failClient(err)
			return
		}
		if s.ofThisRun(e) {
			if err := s.check(e); err != nil {
				var wrong *ToolsError
				if errors.As(err, &wrong) {
					s.endLocked(err)
					go s.c.failWhale(s, err)
				} else {
					s.failClient(err)
				}
				return
			}
			if e.Type == "job/registered" {
				s.c.commandStarted()
			}
		}
		s.broadcast()
	}
	if s.size > maxQueued {
		s.lagging = true
	}
	if e.Seq > s.out.seq && !s.lagging {
		events, err := s.out.read(e)
		if err != nil {
			s.failClient(err)
			return
		}
		if e.Type == "request/header" && len(s.whale.Connectors) > 0 && s.ofThisRun(e) {
			tools, err := toolsIn(e)
			if err != nil {
				s.failClient(err)
				return
			}
			checked := ConnectorsChecked{At: At{Seq: e.Seq, Time: time.UnixMilli(e.Time)}, Missing: s.whale.missing(tools)}
			s.c.mu.Lock()
			s.c.checked[s.id] = checked
			s.c.mu.Unlock()
			events = append(events, checked)
		}
		if e.Type == "request/header" && len(s.whale.Optional) > 0 && s.ofThisRun(e) {
			tools, err := toolsIn(e)
			if err != nil {
				s.failClient(err)
				return
			}
			checked := ToolsChecked{At: At{Seq: e.Seq, Time: time.UnixMilli(e.Time)}}
			for _, name := range s.whale.Optional {
				if !tools[name] {
					checked.Missing = append(checked.Missing, name)
				}
			}
			events = append(events, checked)
		}
		if e.Type == "assistant/attempt" {
			s.discardDraft()
		}
		if e.Seq <= s.skip {
			events = nil
		}
		s.telling = e.Seq
		for _, event := range events {
			switch v := event.(type) {
			case AssistantMessage:
				if s.draft != nil && s.draft.turn == v.Turn && s.draft.step == v.Step {
					v.Attempt = s.draft.id
					s.draft = nil
				}
				event = v
			case TurnEnded:
				s.discardDraft()
			}
			s.push(event)
		}
		s.telling = 0
		if s.waiting {
			s.broadcast()
		}
	}
	for _, r := range slices.Clone(s.early) {
		if call, ok := s.callOf(r); ok {
			s.deliver(r, call)
		}
	}
}

// check looks for things the configuration forbids.
func (s *Session) check(e logEvent) error {
	switch e.Type {
	case "session-log-deepseek/delivery-accepted":
		return ErrSessionLogUploaded
	case "request/header":
		got, err := toolsIn(e)
		if err != nil {
			return err
		}
		wrong := &ToolsError{Whale: s.whale.ID}
		wanted := s.whale.allTools()
		for _, name := range slices.Sorted(maps.Keys(got)) {
			if !slices.Contains(wanted, name) {
				wrong.Unexpected = append(wrong.Unexpected, name)
			}
		}
		for _, name := range s.whale.Tools {
			if !got[name] && !slices.Contains(s.whale.Optional, name) {
				wrong.Missing = append(wrong.Missing, name)
			}
		}
		// Those of the Kit come and go as the model loads them, and only what
		// loads them has to be there.
		if s.whale.Kit != nil && !got[loadTool] {
			wrong.Missing = append(wrong.Missing, loadTool)
		}
		if wrong.Missing != nil || wrong.Unexpected != nil {
			return wrong
		}
	}
	return nil
}

// toolsIn reads what the model is shown from a request/header.
func toolsIn(e logEvent) (map[string]bool, error) {
	var d struct {
		Header struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"header"`
	}
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return nil, malformed(e, err)
	}
	got := map[string]bool{}
	for _, t := range d.Header.Tools {
		got[t.Name] = true
	}
	return got, nil
}

func (w Whale) missing(got map[string]bool) []MissingConnector {
	var out []MissingConnector
	for _, c := range w.Connectors {
		m := MissingConnector{Name: c.Name}
		for _, name := range c.Tools {
			// Those loaded on demand come and go as the model loads them. Without
			// what loads them it has none.
			if c.onDemand && !got[c.loader()] || !c.onDemand && !got[name] {
				m.Tools = append(m.Tools, name)
			}
		}
		if m.Tools != nil {
			m.Gone = len(m.Tools) == len(c.Tools)
			out = append(out, m)
		}
	}
	return out
}

func (s *Session) failClient(err error) {
	s.endLocked(err)
	go s.c.fail(err)
}

// write takes a piece of the answer being written.
func (s *Session) write(m followed) {
	if s.size > maxQueued {
		s.lagging = true
	}
	if s.lagging {
		return
	}
	f := m.Frame
	switch f.Type {
	case "start":
		s.draft = newDraft(f.AttemptID, f.Turn, f.Step)
	case "chunk":
		if s.draft == nil || s.draft.id != f.AttemptID {
			return
		}
		if c := f.Chunk; c.Type == "tool-call-delta" {
			s.pushCall(c.Index, c.ID, c.Name, c.Args)
			return
		}
		s.pushDelta(f.Chunk.Type, f.Chunk.Index, f.Chunk.Text)
	}
}

// pushCall takes a piece of a tool call.
func (s *Session) pushCall(block int, id, name, args string) {
	d := s.draft
	c := d.calls[block]
	if c == nil {
		c = &draftedCall{id: id, name: name}
		d.calls[block] = c
	}
	if whole := c.write(args); whole != "" {
		s.push(ToolDrafted{Attempt: d.id, Turn: d.turn, Step: d.step, CallID: c.id, Name: c.name, Arguments: whole})
	}
}

func (s *Session) pushDelta(kind string, block int, text string) {
	if text == "" {
		return
	}
	d := s.draft
	switch kind {
	case "text-delta":
		s.push(TextDelta{Attempt: d.id, Turn: d.turn, Step: d.step, Block: block, Text: text})
	case "reasoning-delta":
		s.push(ReasoningDelta{Attempt: d.id, Turn: d.turn, Step: d.step, Block: block, Text: text})
	default:
		return
	}
	d.sent[block] += len(text)
}

// resumeDraft hands out what was written while nobody listened.
func (s *Session) resumeDraft(a *attempt) {
	if s.draft != nil && (a == nil || a.AttemptID != s.draft.id) {
		s.discardDraft()
	}
	if a == nil {
		return
	}
	if s.draft == nil {
		s.draft = newDraft(a.AttemptID, a.Turn, a.Step)
	}
	type block struct{ kind, text string }
	blocks := map[int]*block{}
	var order []int
	calls, written := map[int]*draftedCall{}, map[int]string{}
	add := func(kind string, index int, text string) {
		if blocks[index] == nil {
			blocks[index] = &block{kind: kind}
			order = append(order, index)
		}
		blocks[index].text += text
	}
	for _, r := range a.Stream {
		switch r.Type {
		case "text-chunks", "reasoning-chunks":
			kind := map[string]string{"text-chunks": "text-delta", "reasoning-chunks": "reasoning-delta"}[r.Type]
			for _, t := range r.Texts {
				add(kind, r.Index, t)
			}
		case "chunk":
			if r.Chunk.Type == "text-delta" || r.Chunk.Type == "reasoning-delta" {
				add(r.Chunk.Type, r.Chunk.Index, r.Chunk.Text)
			}
		case "tool-call-chunks":
			if calls[r.Index] == nil { // the name is on the first run only
				calls[r.Index] = &draftedCall{id: r.ID, name: r.Name}
			}
			written[r.Index] += strings.Join(r.Args, "")
		}
	}
	for _, i := range order {
		s.pushDelta(blocks[i].kind, i, blocks[i].text[s.draft.sent[i]:])
	}
	for _, i := range slices.Sorted(maps.Keys(calls)) {
		have := 0
		if c := s.draft.calls[i]; c != nil {
			have = len(c.args)
		}
		s.pushCall(i, calls[i].id, calls[i].name, written[i][have:])
	}
}

func (s *Session) discardDraft() {
	if s.draft != nil {
		s.push(DraftDiscarded{Attempt: s.draft.id})
		s.draft = nil
	}
}

func (s *Session) hasJobs() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended == nil && len(s.live.jobs) > 0
}

// Prompt is something to say to the whale.
type Prompt struct {
	// RequestID names the prompt. Sending the same one again never runs it
	// twice, see also ErrPromptWithdrawn. Empty means a new random one.
	RequestID string
	Text      string
	Images    []Image
	Files     []File
	// Steer puts the prompt into the running turn, where the model reads it
	// before its next step. Otherwise it waits for the turn to end.
	Steer bool
}

// Image is a PNG, JPEG, WebP or GIF the model gets to see.
type Image struct {
	Name      string
	MediaType string
	Data      []byte
}

// File is stored by dsh. The model reads it with its read tool.
type File struct {
	Name string
	Data []byte
}

// Send hands a prompt to dsh and returns its request id, which PromptTaken and
// TurnEnded repeat. It returns once dsh has the prompt, not once it is done.
//
// Having it does not mean that it is on disk. dsh writes in batches, up to 200
// ms later, and at the latest before it calls the model. A prompt that has to
// wait is lost without a word when dsh is killed before that, and its request
// id counts as new again. After that it waits in the queue of the next process.
func (s *Session) Send(ctx context.Context, p Prompt) (string, error) {
	id := p.RequestID
	if id == "" {
		id = rand.Text()
	}
	s.mu.Lock()
	canceled := s.live.canceled[id]
	s.mu.Unlock()
	if canceled {
		return id, ErrPromptWithdrawn
	}
	content := []obj{}
	if p.Text != "" {
		content = append(content, obj{"type": "text", "text": p.Text})
	}
	for _, img := range p.Images {
		content = append(content, obj{"type": "image", "mediaType": img.MediaType, "data": img.Data, "name": img.Name})
	}
	for _, f := range p.Files {
		var stored struct {
			ReceiptID string `json:"receiptId"`
		}
		err := s.c.callSafe(ctx, "fileUploads/upload", obj{
			"agentId": s.id, "request": obj{"data": f.Data, "name": f.Name},
		}, &stored)
		if err != nil {
			return id, err
		}
		content = append(content, obj{"type": "file", "receiptId": stored.ReceiptID})
	}
	mode := "queue"
	if p.Steer {
		mode = "steer"
	}
	err := s.c.callSafe(ctx, "session/prompt", request1(obj{
		"requestId": id, "sessionId": s.id, "mode": mode, "content": content,
	}), nil)
	var refused *RemoteError
	if errors.As(err, &refused) && refused.Reason == "MODEL_DOES_NOT_SUPPORT_IMAGES" {
		err = errors.Join(ErrNoPictures, err)
	}
	return id, err
}

// Picture gives what a ComputerStepped names, an encoded image.
func (s *Session) Picture(ctx context.Context, picture string) ([]byte, error) {
	var out struct {
		Data []byte `json:"data"`
	}
	err := s.c.callSafe(ctx, "session/attachment", request1(obj{"sessionId": s.id, "attachment": json.RawMessage(picture)}), &out)
	return out.Data, err
}

// Queued gives the request ids of the prompts the model has not read, those of
// an earlier dsh process included. Of those it only knows what that one had
// time to write down, see Send.
func (s *Session) Queued(ctx context.Context) ([]string, error) {
	st, err := s.queueState(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, q := range st.Queue {
		if q.RPCID != "" {
			ids = append(ids, q.RPCID)
		}
	}
	return ids, nil
}

// Withdraw takes back a prompt that is still waiting in the queue. It returns
// ErrNotQueued when the model already has it.
func (s *Session) Withdraw(ctx context.Context, requestID string) error {
	st, err := s.queueState(ctx)
	if err != nil {
		return err
	}
	for _, q := range st.Queue {
		if q.RPCID == requestID {
			return s.unqueue(ctx, q.ID, requestID)
		}
	}
	return ErrNotQueued
}

// Skills returns the names of the skills dsh accepted, without calling the
// model. Compare it with what is in SkillDirs: dsh drops a file it cannot read
// and says nothing.
func (s *Session) Skills(ctx context.Context) ([]string, error) {
	var list struct {
		Skills []struct {
			Name string `json:"name"`
		} `json:"skills"`
	}
	if err := s.c.callSafe(ctx, "skills/list", request1(obj{"sessionId": s.id}), &list); err != nil {
		return nil, err
	}
	names := []string{}
	for _, k := range list.Skills {
		names = append(names, k.Name)
	}
	return names, nil
}

type sessionState struct {
	Cursor  int64 `json:"cursor"`
	Active  bool  `json:"active"` // without it dsh does not say what is in Queue
	Running bool  `json:"running"`
	Queue   []struct {
		ID    string `json:"id"`
		RPCID string `json:"rpcId"`
	} `json:"queue"`
}

func (s *Session) state(ctx context.Context) (sessionState, error) {
	var st sessionState
	err := s.c.callSafe(ctx, "session/state", request1(obj{"sessionId": s.id}), &st)
	return st, err
}

// queueState is state for whoever relies on the queue.
func (s *Session) queueState(ctx context.Context) (sessionState, error) {
	st, err := s.state(ctx)
	if err == nil && !st.Active {
		err = &ProtocolError{Problem: "the session is not running, so dsh does not say what waits in it"}
	}
	return st, err
}

// StopOptions tell Stop how far to go.
type StopOptions struct {
	// Background also ends the commands running in the background. Without it
	// they go on and StopReport lists them.
	Background bool
	// DropQueue throws away what waits for the next turn: prompts, and news for
	// the model such as the end of a command. StopReport lists the prompts.
	DropQueue bool
}

// StopReport says what is left after a stop.
type StopReport struct {
	// Running are commands that still run.
	Running []Job
	// Queued are prompts the model has not read. Without DropQueue they run with
	// the next Send, unless taken back with Withdraw.
	Queued []string
}

// Stop ends the running turn and returns once it has ended, together with the
// command it was waiting for. An error means the stop is not confirmed and the
// whale may still be working.
//
// One thing escapes it: a command that left its process group, for example
// with setsid. dsh loses sight of it, so it is not in the report either.
func (s *Session) Stop(ctx context.Context, o StopOptions) (StopReport, error) {
	ctx, cancel := context.WithTimeout(ctx, stopLimit)
	defer cancel()
	var stuck []Job // commands that did not end
	var queued []string
	for {
		killed := false
		if o.Background {
			// Before the turn ends: a command that ends later wakes the model
			// up for a new turn.
			var err error
			if killed, stuck, err = s.killJobs(ctx, stuck); err != nil {
				return StopReport{}, err
			}
		}
		st, err := s.state(ctx)
		if err != nil {
			return StopReport{}, err
		}
		if !st.Running && killed {
			// The wake-up follows the end of the command within milliseconds.
			if err := sleep(ctx, pollEvery); err != nil {
				return StopReport{}, err
			}
			if st, err = s.state(ctx); err != nil {
				return StopReport{}, err
			}
		}
		if st.Running {
			err := s.c.callSafe(ctx, "session/cancel", request1(obj{"sessionId": s.id}), nil)
			if err != nil {
				return StopReport{}, err
			}
			if err := s.untilIdle(ctx); err != nil {
				return StopReport{}, err
			}
			continue // look again, something may have started meanwhile
		}
		jobs, err := s.jobs(ctx, func([]Job) bool { return true })
		if err != nil {
			return StopReport{}, err
		}
		if o.Background && slices.ContainsFunc(jobs, func(j Job) bool { return !slices.Contains(stuck, j) }) {
			continue
		}
		for _, q := range st.Queue {
			if q.RPCID != "" && !slices.Contains(queued, q.RPCID) {
				queued = append(queued, q.RPCID)
			}
			if o.DropQueue {
				if err := s.unqueue(ctx, q.ID, q.RPCID); err != nil && !errors.Is(err, ErrNotQueued) {
					return StopReport{}, err
				}
			}
		}
		if o.DropQueue && len(st.Queue) > 0 {
			continue // until it is seen to be empty and nothing was taken from it
		}
		return StopReport{Running: jobs, Queued: queued}, nil
	}
}

func (s *Session) unqueue(ctx context.Context, itemID, requestID string) error {
	err := s.c.callSafe(ctx, "session/updateQueue", request1(obj{
		"sessionId": s.id, "itemId": itemID, "action": obj{"kind": "remove"},
	}), nil)
	var refused *RemoteError
	if errors.As(err, &refused) && refused.Code == "session/queue-item-not-found" {
		return ErrNotQueued
	}
	if err == nil {
		// The log says so too, a moment later.
		s.mu.Lock()
		s.live.canceled[requestID] = true
		s.mu.Unlock()
	}
	return err
}

func (s *Session) untilIdle(ctx context.Context) error {
	for {
		st, err := s.state(ctx)
		if err != nil || !st.Running {
			return err
		}
		if err := sleep(ctx, pollEvery); err != nil {
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// KillJob ends one background command. Its end wakes the model up, which then
// answers with a turn of its own.
func (s *Session) KillJob(ctx context.Context, jobID string) error {
	return s.c.callSafe(ctx, "job/kill", request1(obj{"sessionId": s.id, "jobId": jobID}), nil)
}

// killJobs ends the background commands except those that did not end before. It
// returns the ones that never do.
func (s *Session) killJobs(ctx context.Context, before []Job) (killed bool, stuck []Job, err error) {
	jobs, err := s.jobs(ctx, func([]Job) bool { return true })
	jobs = slices.DeleteFunc(jobs, func(j Job) bool { return slices.Contains(before, j) })
	if err != nil || len(jobs) == 0 {
		return false, before, err
	}
	for _, j := range jobs {
		var gone *RemoteError
		if err := s.KillJob(ctx, j.ID); err != nil && !(errors.As(err, &gone) && gone.Code == "job/not-found") {
			return true, before, err
		}
	}
	wait, cancel := context.WithTimeout(ctx, killLimit)
	defer cancel()
	alive := func(left []Job) []Job {
		return slices.DeleteFunc(slices.Clone(jobs), func(j Job) bool { return !slices.Contains(left, j) })
	}
	_, err = s.jobs(wait, func(left []Job) bool { return len(alive(left)) == 0 })
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		var left []Job
		left, err = s.jobs(ctx, func([]Job) bool { return true })
		stuck = alive(left)
	}
	return true, append(before, stuck...), err
}

// jobs returns the running commands as soon as enough accepts them.
func (s *Session) jobs(ctx context.Context, enough func([]Job) bool) ([]Job, error) {
	for {
		var l *link
		if err := s.c.await(ctx, func() bool { l = s.c.link; return l != nil }); err != nil {
			return nil, err
		}
		type result struct {
			jobs []Job
			err  error
		}
		found := make(chan result, 1)
		report := func(r result) {
			select {
			case found <- r:
			default:
			}
		}
		stop, err := l.open("job/list", request1(obj{"sessionId": s.id}), func(value json.RawMessage, err error) {
			var rows struct {
				Jobs []struct {
					ID     string `json:"id"`
					Label  string `json:"label"`
					Status string `json:"status"`
				} `json:"jobs"`
			}
			if err == nil {
				err = json.Unmarshal(value, &rows)
			}
			if err != nil {
				report(result{err: err})
				return
			}
			var running []Job
			for _, j := range rows.Jobs {
				if j.Status == "running" || j.Status == "stopping" {
					running = append(running, Job{ID: j.ID, Label: j.Label})
				}
			}
			if enough(running) {
				report(result{jobs: running})
			}
		})
		if err == nil {
			select {
			case r := <-found:
				stop()
				return r.jobs, r.err
			case <-ctx.Done():
				stop()
				return nil, ctx.Err()
			case <-l.dead:
			}
		}
		if err := s.c.lostLink(ctx); err != nil {
			return nil, err
		}
	}
}

// Compact shortens the conversation now. It returns when the short version is
// in place, ErrNothingToCompact when there is too little to shorten, and a
// *CompactError when the conversation stays as it was, for example because a
// turn is running.
func (s *Session) Compact(ctx context.Context) error {
	var done struct {
		CommandID string `json:"commandId"`
		Result    struct {
			Kind string `json:"kind"`
			Text string `json:"text"`
		} `json:"result"`
	}
	// Sent as a prompt, "/compact" would only be read by the model.
	err := s.c.call(ctx, "commands/execute", obj{
		"agentId": s.id, "line": "/compact", "submittedAttachments": []any{},
	}, &done)
	if err != nil {
		return err
	}
	if done.Result.Kind != "success" {
		return &CompactError{Message: done.Result.Text}
	}
	var outcome error
	err = s.await(ctx, func() bool {
		if !s.live.commands[done.CommandID] {
			return false
		}
		ran := false
		if outcome, ran = s.live.compacts[done.CommandID]; !ran {
			outcome = ErrNothingToCompact
		}
		return true
	})
	if err != nil {
		return err
	}
	return outcome
}
