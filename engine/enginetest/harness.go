// Package enginetest stands in for dsh in tests of the engine and of whatever
// is built on it. Harness plays the scenes a test writes, Run gives a test an
// engine around it, on a clock that only moves when everybody waits.
//
// What Harness does follows recordings of dsh 0.3.0-rc.5 through its web entry.
// A stopped tool call reports a failure before the turn ends, a session has to
// be resumed after a restart, a message during a turn is read at the next step.
package enginetest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/engine"
)

// Disk is what dsh keeps between two processes: its sessions by number.
type Disk struct {
	mu       sync.Mutex
	sessions map[string]place
	taken    map[string]bool  // requests, by session and number
	tasks    map[string]int64 // session to the long task it is told it does
	last     int
}

// place is what a session was opened with. aside is one that does not work
// where its whale lives, which makes it a long task.
type place struct {
	preset, dir string
	aside       bool
}

func NewDisk() *Disk {
	return &Disk{sessions: map[string]place{}, taken: map[string]bool{}, tasks: map[string]int64{}}
}

// Forget loses a session, so that it cannot be resumed.
func (d *Disk) Forget(session string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.sessions, session)
}

// Scene is what the whale does with one message. When it returns the turn is
// complete. It must only call methods of its Turn, which do not come back once
// the turn is over.
type Scene func(t *Turn)

// Harness is a dsh that plays scenes. It fails the test when it is called in a
// way that dsh would not put up with, or that would do something twice.
type Harness struct {
	t       testing.TB
	disk    *Disk
	tools   func() http.Handler
	signals chan engine.Signal

	mu       sync.Mutex
	up       bool
	starting bool
	closed   bool
	setup    engine.Setup
	resident map[string]string
	open     map[string]*session
	scenes   map[string][]Scene // by preset
	tasks    map[string][]Scene // the same for long tasks
	tidy     Scene
	asks     map[string]*asked
	lastAsk  int
	starts   []engine.Setup
	prompts  []engine.Prompt
	stops    int
	compacts int

	// What to do wrong. Set with Do.
	Faults Faults
}

// Faults makes calls go wrong. The zero value has everything work.
type Faults struct {
	Start      []error       // for the next starts, one each
	Send       []error       // for the next messages, before they are taken
	SendLost   []error       // for the next messages, after they are taken
	NewSession []error       // for the next new sessions
	Decide     error         // for every decision
	Compact    error         // for every compaction
	SendHangs  bool          // until the context ends
	StopHangs  bool          // until the context ends
	StopLeaves []string      // what Stop cannot end
	StopLags   time.Duration // Stop comes back this long before its signals
	LostLags   time.Duration // the errors of SendLost come this late
	TurnLags   time.Duration // a turn begins this long after its message
	GoneLags   time.Duration // Gone comes this long after a crash
	NoTools    bool          // the tools are not connected at start
	FallsOver  int           // so many starts end again before Start is back
}

type session struct {
	id string
	place
	turn    *Turn
	last    *Turn // over, though its last signals may be on their way
	queued  []engine.Prompt
	jobs    map[string]string
	lastJob int
}

type asked struct {
	turn   *Turn
	allow  chan bool
	answer chan []engine.Answer
	done   bool
}

// NewHarness makes a dsh that is not running. tools gives the tool server its
// presets connect to, or is nil to have them go to its address.
func NewHarness(t testing.TB, disk *Disk, tools func() http.Handler) *Harness {
	return &Harness{
		t: t, disk: disk, tools: tools, signals: make(chan engine.Signal), resident: map[string]string{},
		open: map[string]*session{}, scenes: map[string][]Scene{}, tasks: map[string][]Scene{}, asks: map[string]*asked{},
	}
}

var _ engine.Harness = (*Harness)(nil)

func preset(whaleID int64) string { return fmt.Sprintf("whale-%d", whaleID) }

// Play lines up scenes for the next turns of a whale's chat. A turn without
// one says "ok".
func (h *Harness) Play(whaleID int64, scenes ...Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scenes[preset(whaleID)] = append(h.scenes[preset(whaleID)], scenes...)
}

// PlayTask lines up scenes for the next turns of a whale's long tasks. A turn
// without one closes the task as done, with no evidence.
func (h *Harness) PlayTask(whaleID int64, scenes ...Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tasks[preset(whaleID)] = append(h.tasks[preset(whaleID)], scenes...)
}

// PlayTidy sets the scene for every round of tidying up. The default writes a
// note that says "note to self".
func (h *Harness) PlayTidy(s Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tidy = s
}

// Do changes what goes wrong.
func (h *Harness) Do(f func(*Faults)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f(&h.Faults)
}

func pop(list *[]error) error {
	if len(*list) == 0 {
		return nil
	}
	err := (*list)[0]
	*list = (*list)[1:]
	return err
}

// Starts gives the setups dsh was started with.
func (h *Harness) Starts() []engine.Setup {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.starts)
}

// Prompts gives the messages taken, those for tidying up included.
func (h *Harness) Prompts() []engine.Prompt {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.prompts)
}

// Chat gives the messages of a whale's chat other than those for tidying up.
func (h *Harness) Chat(whaleID int64) []engine.Prompt { return h.told(whaleID, false) }

// TaskChat gives the messages of a whale's long tasks.
func (h *Harness) TaskChat(whaleID int64) []engine.Prompt { return h.told(whaleID, true) }

func (h *Harness) told(whaleID int64, aside bool) []engine.Prompt {
	all := h.Prompts()
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	return slices.DeleteFunc(all, func(p engine.Prompt) bool {
		s := h.disk.sessions[p.Session]
		return p.Text == engine.TidyText || s.preset != preset(whaleID) || s.aside != aside
	})
}

// Counts says how often dsh was asked to stop and to compact.
func (h *Harness) Counts() (stops, compacts int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stops, h.compacts
}

// Resident gives what a whale has always in view.
func (h *Harness) Resident(whaleID int64) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resident[preset(whaleID)]
}

// Running says whether there is a process.
func (h *Harness) Running() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.up
}

func (h *Harness) Signals() <-chan engine.Signal { return h.signals }

func (h *Harness) Start(ctx context.Context, s engine.Setup) error {
	h.mu.Lock()
	if h.closed {
		h.t.Error("dsh: started after Close")
	}
	names := map[string]bool{}
	for _, p := range s.Presets {
		if names[p.Name] || p.Persona == "" || p.ToolsToken == "" || p.ToolsURL == "" || p.Dir == "" {
			h.t.Errorf("dsh: bad preset %+v", p)
		}
		names[p.Name] = true
	}
	for _, o := range h.open {
		if o.turn != nil || len(o.jobs) > 0 {
			h.t.Errorf("dsh: restarted while %s was at work", o.preset)
		}
	}
	h.starts = append(h.starts, s)
	h.up = false
	clear(h.open)
	err := pop(&h.Faults.Start)
	noTools := h.Faults.NoTools
	fallsOver := h.Faults.FallsOver > 0
	if fallsOver {
		h.Faults.FallsOver--
	}
	h.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case <-time.After(time.Second): // about what it takes
	case <-ctx.Done():
		return ctx.Err()
	}
	h.mu.Lock()
	h.up, h.setup = true, s
	for _, p := range s.Presets {
		h.resident[p.Name] = p.Resident
	}
	h.mu.Unlock()
	if !noTools {
		h.ConnectTools()
	}
	if fallsOver {
		h.Crash()
		time.Sleep(time.Millisecond) // the signal is read before Start is back
	}
	return nil
}

// ConnectTools has every preset list its tools.
func (h *Harness) ConnectTools() {
	h.mu.Lock()
	presets := h.setup.Presets
	h.mu.Unlock()
	for _, p := range presets {
		c, err := h.dial(p)
		if err != nil {
			h.t.Errorf("dsh: connect the tools of %s: %v", p.Name, err)
			continue
		}
		if _, err := c.ListTools(context.Background(), nil); err != nil {
			h.t.Errorf("dsh: list the tools of %s: %v", p.Name, err)
		}
		c.Close()
	}
}

// carrier brings requests to the tool server with a token. Without a network
// when it has the handler, as the clock of Run could not see through one.
type carrier struct {
	h     http.Handler
	token string
}

func (p carrier) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+p.token)
	if p.h == nil {
		return http.DefaultTransport.RoundTrip(r)
	}
	if r.Body == nil {
		r.Body = http.NoBody
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	return w.Result(), nil
}

func (h *Harness) dial(p engine.Preset) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "dsh", Version: "test"}, nil)
	over := carrier{token: p.ToolsToken}
	if h.tools != nil {
		over.h = h.tools()
	}
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: p.ToolsURL, HTTPClient: &http.Client{Transport: over},
	}, nil)
}

func (h *Harness) Close(context.Context) error {
	h.mu.Lock()
	if h.closed {
		h.t.Error("dsh: closed twice")
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	turns := h.kill()
	h.mu.Unlock()
	for _, t := range turns {
		<-t.done
	}
	close(h.signals)
	return nil
}

// kill ends the process and gives the turns that were running. mu is held.
func (h *Harness) kill() []*Turn {
	h.up = false
	var turns []*Turn
	for _, s := range h.open {
		if s.turn != nil {
			s.turn.over = engine.EndStopped
			close(s.turn.stop)
			turns = append(turns, s.turn)
		}
		if s.last != nil {
			turns = append(turns, s.last)
		}
	}
	clear(h.open)
	for _, a := range h.asks {
		a.done = true
	}
	return turns
}

// crashed is the reason Crash gives.
const crashed = "crashed by the test"

// Crash ends the process the hard way.
func (h *Harness) Crash() {
	h.mu.Lock()
	turns, lag := h.kill(), h.Faults.GoneLags
	h.mu.Unlock()
	for _, t := range turns {
		<-t.done
	}
	time.Sleep(lag)
	h.signals <- engine.Signal{What: engine.Gone{Detail: crashed}}
}

func (h *Harness) NewSession(_ context.Context, name, dir string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return "", engine.ErrGone
	}
	if err := pop(&h.Faults.NewSession); err != nil {
		return "", err
	}
	at := h.place(name, dir)
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	h.disk.last++
	id := fmt.Sprintf("session-%d", h.disk.last)
	h.disk.sessions[id] = at
	h.open[id] = &session{id: id, place: at, jobs: map[string]string{}}
	return id, nil
}

// place checks where a session is to work: dsh would come up in a folder that
// is not there, or in one it cannot write to, and fail at every step.
func (h *Harness) place(name, dir string) place {
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == name })
	if i < 0 {
		h.t.Errorf("dsh: no preset %s", name)
		return place{}
	}
	p := h.setup.Presets[i]
	under := func(root string) bool { return dir == root || strings.HasPrefix(dir, root+"/") }
	if !under(p.Dir) && !slices.ContainsFunc(p.Folders, under) && p.Permission != engine.Permission("full") {
		h.t.Errorf("dsh: %s may not write to %s", name, dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		h.t.Errorf("dsh: %s is to work in %s: %v", name, dir, err)
	}
	return place{preset: name, dir: dir, aside: dir != p.Dir}
}

func (h *Harness) ResumeSession(_ context.Context, id, name, dir string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ErrGone
	}
	at := h.place(name, dir)
	if h.open[id] != nil {
		h.t.Errorf("dsh: %s is open already", id)
	}
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	was, ok := h.disk.sessions[id]
	if !ok {
		return engine.ErrNoSession
	}
	if was != at {
		h.t.Errorf("dsh: %s was made with %+v, resumed with %+v", id, was, at)
	}
	h.open[id] = &session{id: id, place: at, jobs: map[string]string{}}
	return nil
}

func (h *Harness) Send(ctx context.Context, p engine.Prompt) error {
	h.mu.Lock()
	hangs := h.Faults.SendHangs
	h.mu.Unlock()
	if hangs {
		<-ctx.Done()
		return ctx.Err()
	}
	lost, err := h.take(p)
	if lost != nil {
		time.Sleep(h.lostLags())
		return lost
	}
	return err
}

func (h *Harness) lostLags() time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Faults.LostLags
}

// take gets a message going. lost is an error on the way back.
func (h *Harness) take(p engine.Prompt) (lost, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return nil, engine.ErrGone
	}
	s := h.open[p.Session]
	if s == nil {
		h.t.Errorf("dsh: message %s to %s, which is not open", p.RequestID, p.Session)
		return nil, engine.ErrNoSession
	}
	if err := pop(&h.Faults.Send); err != nil {
		return nil, err
	}
	lost = pop(&h.Faults.SendLost)
	h.disk.mu.Lock()
	key := p.Session + " " + p.RequestID
	known := h.disk.taken[key]
	h.disk.taken[key] = true
	h.disk.mu.Unlock()
	if known {
		return lost, nil
	}
	h.prompts = append(h.prompts, p)
	switch {
	case s.turn == nil:
		h.begin(s, p, nil)
	case p.Mode == engine.Steer:
		s.turn.steers <- p
	default:
		s.queued = append(s.queued, p)
	}
	return lost, nil
}

// begin starts a turn. mu is held.
func (h *Harness) begin(s *session, p engine.Prompt, scene Scene) {
	if m := taskNumber.FindStringSubmatch(p.Text); s.aside && m != nil {
		h.disk.mu.Lock()
		h.disk.tasks[s.id], _ = strconv.ParseInt(m[1], 10, 64)
		h.disk.mu.Unlock()
	}
	switch {
	case scene != nil:
	case s.aside && len(h.tasks[s.preset]) > 0:
		scene = h.tasks[s.preset][0]
		h.tasks[s.preset] = h.tasks[s.preset][1:]
	case s.aside:
		scene = func(t *Turn) { t.Done("做好了") }
	case p.Text == engine.TidyText:
		if scene = h.tidy; scene == nil {
			scene = func(t *Turn) { t.Say("note to self") }
		}
	case len(h.scenes[s.preset]) > 0:
		scene = h.scenes[s.preset][0]
		h.scenes[s.preset] = h.scenes[s.preset][1:]
	default:
		scene = func(t *Turn) { t.Say("ok") }
	}
	t := &Turn{h: h, s: s, Prompt: p, stop: make(chan struct{}), done: make(chan struct{}), steers: make(chan engine.Prompt, 100), over: engine.EndCompleted}
	s.turn = t
	lag, last := h.Faults.TurnLags, s.last
	go func() {
		if last != nil {
			<-last.done
		}
		defer t.finish()
		t.Pause(lag)
		t.signal(engine.TurnStarted{RequestID: p.RequestID})
		scene(t)
	}()
}

// taskNumber finds the number a long task is told that it has.
var taskNumber = regexp.MustCompile(`long task #(\d+)`)

// Begin has dsh start a turn in a whale's chat by itself, as it does when a
// command in the background ends.
func (h *Harness) Begin(whaleID int64, scene Scene) { h.begins(whaleID, false, scene) }

// BeginTask is Begin for a long task of the whale.
func (h *Harness) BeginTask(whaleID int64, scene Scene) { h.begins(whaleID, true, scene) }

func (h *Harness) begins(whaleID int64, aside bool, scene Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.open {
		if s.preset == preset(whaleID) && s.aside == aside && s.turn == nil {
			h.begin(s, engine.Prompt{Session: s.id}, scene)
			return
		}
	}
	h.t.Errorf("dsh: whale %d has no session at rest", whaleID)
}

func (h *Harness) Stop(ctx context.Context, id string) ([]string, error) {
	h.mu.Lock()
	if !h.up {
		h.mu.Unlock()
		return nil, engine.ErrGone
	}
	h.stops++
	f := h.Faults
	s := h.open[id]
	if s == nil {
		h.t.Errorf("dsh: stop %s, which is not open", id)
		h.mu.Unlock()
		return nil, engine.ErrNoSession
	}
	if f.StopHangs {
		h.mu.Unlock()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	end := func() {
		h.mu.Lock()
		t := s.turn
		if t != nil && t.over == engine.EndCompleted {
			t.over = engine.EndStopped
			close(t.stop)
		}
		var jobs []string
		for job, label := range s.jobs {
			if !slices.Contains(f.StopLeaves, label) {
				jobs = append(jobs, job)
			}
		}
		h.mu.Unlock()
		if t == nil {
			t = s.last
		}
		if t != nil {
			<-t.done
		}
		slices.Sort(jobs)
		for _, job := range jobs {
			h.endJob(s, job)
		}
	}
	h.mu.Unlock()
	if f.StopLags > 0 {
		go func() {
			time.Sleep(f.StopLags)
			end()
		}()
		return f.StopLeaves, nil
	}
	end()
	return f.StopLeaves, nil
}

func (h *Harness) Compact(_ context.Context, id string) error {
	h.mu.Lock()
	if !h.up {
		h.mu.Unlock()
		return engine.ErrGone
	}
	h.compacts++
	s := h.open[id]
	if s == nil || s.turn != nil {
		h.t.Errorf("dsh: compact %s, which is not open or not at rest", id)
	}
	err := h.Faults.Compact
	h.mu.Unlock()
	h.signals <- engine.Signal{Session: id, What: engine.CompactionStarted{Ours: true}}
	time.Sleep(3 * time.Second) // as measured
	if err == nil {
		h.signals <- engine.Signal{Session: id, What: engine.Used{Input: 500, Output: 50, Compaction: true}}
	}
	h.signals <- engine.Signal{Session: id, What: engine.CompactionEnded{Ours: true, Failed: err != nil}}
	return err
}

func (h *Harness) SetResident(_ context.Context, name, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ErrGone
	}
	if h.resident[name] == text {
		h.t.Errorf("dsh: %s was given the resident memories it has", name)
	}
	h.resident[name] = text
	return nil
}

func (h *Harness) Decide(_ context.Context, askID string, allow bool) error {
	return h.settle(askID, func(a *asked) {
		if a.allow == nil {
			h.t.Errorf("dsh: %s is a question", askID)
			return
		}
		a.allow <- allow
	})
}

func (h *Harness) Answer(_ context.Context, askID string, answers []engine.Answer) error {
	return h.settle(askID, func(a *asked) {
		if a.answer == nil {
			h.t.Errorf("dsh: %s is an approval", askID)
			return
		}
		a.answer <- answers
	})
}

func (h *Harness) settle(askID string, f func(*asked)) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ErrGone
	}
	a := h.asks[askID]
	if a == nil || a.done {
		h.t.Errorf("dsh: %s is not waiting, or was answered before", askID)
		return nil
	}
	a.done = true
	if h.Faults.Decide != nil {
		return h.Faults.Decide
	}
	f(a)
	return nil
}

func (h *Harness) endJob(s *session, job string) {
	h.mu.Lock()
	_, there := s.jobs[job]
	delete(s.jobs, job)
	h.mu.Unlock()
	if there {
		h.signals <- engine.Signal{Session: s.id, What: engine.JobEnded{JobID: job}}
	}
}

// Turn is one turn being played.
type Turn struct {
	h       *Harness
	s       *session
	Prompt  engine.Prompt // what set it off
	stop    chan struct{}
	done    chan struct{}
	steers  chan engine.Prompt
	over    engine.End // guarded by h.mu
	failure *engine.Failure
	calls   int
	open    []string // calls that have not ended
}

func (t *Turn) signal(w engine.What) {
	select {
	case <-t.stop:
		runtime.Goexit()
	default:
	}
	select {
	case t.h.signals <- engine.Signal{Session: t.s.id, What: w}:
	case <-t.stop:
		runtime.Goexit()
	}
}

func (t *Turn) finish() {
	h := t.h
	defer close(t.done)
	h.mu.Lock()
	up, end := h.up, t.over
	// Whoever hears of the end finds the session at rest.
	t.s.turn, t.s.last = nil, t
	// What came too late to be read gets a turn of its own.
	for len(t.steers) > 0 && end == engine.EndCompleted {
		t.s.queued = append(t.s.queued, <-t.steers)
	}
	if up && len(t.s.queued) > 0 {
		next := t.s.queued[0]
		t.s.queued = t.s.queued[1:]
		h.begin(t.s, next, nil)
	}
	for _, a := range h.asks {
		if a.turn == t {
			a.done = true
		}
	}
	h.mu.Unlock()
	if up {
		for _, id := range t.open {
			h.signals <- engine.Signal{Session: t.s.id, What: engine.ToolEnded{CallID: id, Output: "Error: tool call aborted", Failed: true}}
		}
		if t.failure != nil && end == engine.EndCompleted {
			end = engine.EndFailed
		} else {
			t.failure = nil
		}
		h.signals <- engine.Signal{Session: t.s.id, What: engine.TurnEnded{End: end, Failure: t.failure}}
	}
}

// Pause lets time pass.
func (t *Turn) Pause(d time.Duration) {
	select {
	case <-time.After(d):
	case <-t.stop:
		runtime.Goexit()
	}
}

// Hang goes on until the turn is stopped.
func (t *Turn) Hang() {
	<-t.stop
	runtime.Goexit()
}

// Say writes the reply piece by piece.
func (t *Turn) Say(pieces ...string) {
	for _, p := range pieces {
		t.signal(engine.TextGrew{Text: p})
	}
}

// Settle gives the whole reply of the step.
func (t *Turn) Settle(text string) { t.signal(engine.TextSettled{Text: text}) }

// Drop takes the reply of the step back.
func (t *Turn) Drop() { t.signal(engine.TextDropped{}) }

func (t *Turn) Think(text string) { t.signal(engine.ThinkingGrew{Text: text}) }

// Call starts a tool and gives the number of the call.
func (t *Turn) Call(tool, args string) string {
	t.calls++
	id := fmt.Sprintf("%s-call-%d", t.Prompt.RequestID, t.calls)
	t.open = append(t.open, id)
	t.signal(engine.ToolStarted{CallID: id, Tool: tool, Args: json.RawMessage(args)})
	return id
}

// Return ends a call.
func (t *Turn) Return(call, output string) {
	t.open = slices.DeleteFunc(t.open, func(id string) bool { return id == call })
	t.signal(engine.ToolEnded{CallID: call, Output: output})
}

// ReturnFailed ends a call that did not work.
func (t *Turn) ReturnFailed(call, output string) {
	t.open = slices.DeleteFunc(t.open, func(id string) bool { return id == call })
	t.signal(engine.ToolEnded{CallID: call, Output: output, Failed: true})
}

// Use is a whole call to a tool of dsh.
func (t *Turn) Use(tool, args, output string) { t.Return(t.Call(tool, args), output) }

// Ours calls a tool of the application for real and gives what the model reads.
func (t *Turn) Ours(tool string, args map[string]any) (answer string, refused bool) {
	raw, err := json.Marshal(args)
	if err != nil {
		t.h.t.Fatal(err)
	}
	call := t.Call("mcp__mywhale__"+tool, string(raw))
	answer, refused = t.h.CallTool(t.s.preset, tool, args)
	t.Return(call, answer)
	return answer, refused
}

// Task gives the number of the long task the turn is in.
func (t *Turn) Task() int64 {
	t.h.disk.mu.Lock()
	defer t.h.disk.mu.Unlock()
	return t.h.disk.tasks[t.s.id]
}

// Dir is where the session works.
func (t *Turn) Dir() string { return t.s.dir }

// Done closes the long task, with evidence as task_finish takes it.
func (t *Turn) Done(summary string, evidence ...map[string]any) (answer string, refused bool) {
	if evidence == nil {
		evidence = []map[string]any{}
	}
	return t.Ours("task_finish", map[string]any{"task_id": t.Task(), "summary": summary, "evidence": evidence})
}

// CallTool calls a tool of the application as a preset, outside any turn.
func (h *Harness) CallTool(name, tool string, args map[string]any) (answer string, refused bool) {
	h.mu.Lock()
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == name })
	p := h.setup.Presets[i]
	h.mu.Unlock()
	c, err := h.dial(p)
	if err != nil {
		h.t.Errorf("dsh: %s: %v", tool, err)
		return "", true
	}
	defer c.Close()
	res, err := c.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		h.t.Errorf("dsh: %s: %v", tool, err)
		return "", true
	}
	var b strings.Builder
	for _, part := range res.Content {
		b.WriteString(part.(*mcp.TextContent).Text)
	}
	return b.String(), res.IsError
}

func (t *Turn) ask(a *asked) string {
	h := t.h
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastAsk++
	id := fmt.Sprintf("ask-%d", h.lastAsk)
	a.turn = t
	h.asks[id] = a
	return id
}

// Ask holds a call until the user approves or refuses it.
func (t *Turn) Ask(call, tool, reason string) bool {
	a := &asked{allow: make(chan bool, 1)}
	t.signal(engine.ApprovalAsked{AskID: t.ask(a), Tool: tool, CallID: call, Reason: reason})
	select {
	case yes := <-a.allow:
		return yes
	case <-t.stop:
		runtime.Goexit()
		return false
	}
}

// Do is a call that needs approval, from beginning to end. It reports whether
// it was carried out.
func (t *Turn) Do(tool, args, reason string) bool {
	call := t.Call(tool, args)
	if !t.Ask(call, tool, reason) {
		t.Return(call, "Error: the user refused")
		return false
	}
	t.Return(call, "done")
	return true
}

// Question asks the user and waits. Nil means that they did not want to answer.
func (t *Turn) Question(qs ...engine.Question) []engine.Answer {
	call := t.Call("ask_user_question", "{}")
	a := &asked{answer: make(chan []engine.Answer, 1)}
	t.signal(engine.QuestionAsked{AskID: t.ask(a), CallID: call, Questions: qs})
	select {
	case answers := <-a.answer:
		t.Return(call, "answered")
		return answers
	case <-t.stop:
		runtime.Goexit()
		return nil
	}
}

// Steered waits for a message sent into this turn.
func (t *Turn) Steered() engine.Prompt {
	select {
	case p := <-t.steers:
		return p
	case <-t.stop:
		runtime.Goexit()
		return engine.Prompt{}
	}
}

// Spend reports a step. context is how full the session is, of window.
func (t *Turn) Spend(input, output, context, window int64) {
	t.signal(engine.Used{Input: input, Output: output, Context: context, Window: window})
}

// SpendSub reports a step of a helper dsh started inside the turn.
func (t *Turn) SpendSub(input, output int64) {
	t.signal(engine.Used{Input: input, Output: output, Sub: true})
}

// Compact has dsh compact by itself.
func (t *Turn) Compact() {
	t.signal(engine.CompactionStarted{})
	t.signal(engine.CompactionEnded{})
}

// FailToCompact has dsh try to compact by itself.
func (t *Turn) FailToCompact() {
	t.signal(engine.CompactionStarted{})
	t.signal(engine.CompactionEnded{Failed: true})
}

// Job leaves a command running. end is for the test to end it.
func (t *Turn) Job(label string) (end func()) {
	h := t.h
	h.mu.Lock()
	t.s.lastJob++
	id := fmt.Sprintf("job-%d", t.s.lastJob)
	t.s.jobs[id] = label
	h.mu.Unlock()
	t.signal(engine.JobStarted{JobID: id, Label: label})
	return func() { h.endJob(t.s, id) }
}

// Fail ends the turn with an error.
func (t *Turn) Fail(p engine.Problem, detail string) {
	t.failure = &engine.Failure{Problem: p, Detail: detail}
	runtime.Goexit()
}
