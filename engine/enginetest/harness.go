// Package enginetest stands in for dsh in tests of the engine and of whatever
// is built on it. Harness plays the scenes a test writes, Run gives a test an
// engine around it, on a clock that only moves when everybody waits.
//
// What Harness does follows recordings of dsh 0.3.0-rc.5 through its web entry.
// A stopped tool call reports a failure before the turn ends, a session has to
// be resumed after a restart, a message during a turn is read at the next step.
//
// Where the two differ it is the stricter one. There is no bill for a call that
// was stopped or failed, a failed turn leaves messages unread, and Stop throws
// them away. A session works in the folder of its whale, or outside the folder
// that holds those of all whales. TestRealEngine in package dsh/harness has the
// engine run on the real one.
package enginetest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// Disk is what dsh keeps between two processes: its sessions by number.
type Disk struct {
	mu       sync.Mutex
	sessions map[string]place
	taken    map[string]bool            // requests, by session and number
	tasks    map[string]int64           // session to the long task it is told it does
	unread   map[string][]engine.Prompt // at the end of the last process, see writeLag
	last     int
	logs     map[string][]string        // what a session has in its context
	apps     map[string]map[string]bool // that a session was let into
	models   map[string]engine.ModelChoice
	offer    engine.ModelList // what the account may use, which outlives a dsh
}

// writeLag is how long dsh may keep what it has taken in memory only. A message
// it said yes to is gone without a trace when it is killed within that time
// and has not read it. After that it waits for the next process, which takes
// it up with the next message. The real one does both, see
// TestRealQueueAfterACrash in package dsh.
const writeLag = 200 * time.Millisecond

// remember adds to what a session knows. mu is held.
func (d *Disk) remember(session, text string) {
	d.logs[session] = append(d.logs[session], text)
}

// place is what a session was opened with.
type place struct{ preset, dir string }

// aside says whether a session does a long task, which it is told in front of
// its first message. mu is held.
func (d *Disk) aside(session string) bool { return d.tasks[session] != 0 }

func NewDisk() *Disk {
	return &Disk{sessions: map[string]place{}, taken: map[string]bool{}, tasks: map[string]int64{}, unread: map[string][]engine.Prompt{}, logs: map[string][]string{}, apps: map[string]map[string]bool{}, models: map[string]engine.ModelChoice{}, offer: models()}
}

// Forget loses a session, so that it cannot be resumed.
func (d *Disk) Forget(session string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.sessions, session)
}

// Scene is what the whale does with one message. When it returns the turn is
// complete, unless a message came in the meantime that it did not read: then
// the same turn goes on with the next scene. It must only call methods of its
// Turn, which do not come back once the turn is over.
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
	died     chan struct{} // closed when it goes down
	killed   time.Time     // when it last did so the hard way, zero if it was let go in peace
	starting bool
	closed   bool
	setup    engine.Setup
	resident map[string]string
	open     map[string]*session
	scenes   map[string][]Scene // by preset
	tasks    map[string][]Scene // the same for long tasks
	tidy     Scene
	asides   map[string][]Scene // see PlayAside
	asks     map[string]*asked
	lastAsk  int
	sick     map[string]string // presets that will not make it through a turn, and why
	dead     map[string]string // those dsh does not run any more
	uploaded bool
	cut      map[string][]string  // connectors that do not come up, and the tools that are gone, nil for all
	listed   map[string]*skillset // by preset, what dsh last found
	starts   []engine.Setup
	added    []engine.Preset
	prompts  []engine.Prompt
	stops    int
	compacts int
	pictures [][]byte

	// What to do wrong. Set with Do.
	Faults Faults
}

// Faults makes calls go wrong. The zero value has everything work.
type Faults struct {
	Start       []error       // for the next starts, one each
	StartLags   time.Duration // the errors of Start come this late
	AddPreset   []error       // for the next whales that join
	Send        []error       // for the next messages, before they are taken
	SendLost    []error       // for the next messages, after they are taken
	NewSession  []error       // for the next new sessions
	SetResident []error       // for the next times that what is resident changes
	SetModel    []error       // for the next times that a session is given another model
	SetLevel    []error       // for the next times that a session is given another permission
	Resume      []error       // for the next sessions resumed
	Decide      error         // for every decision
	Compact     error         // for every compaction
	SendHangs   bool          // until the context ends, or dsh
	SendLags    time.Duration // a message is taken this long before Send is back
	StopHangs   bool          // until the context ends
	StopLeaves  []string      // what Stop cannot end
	StopLags    time.Duration // Stop comes back this long before its signals
	DropsMute   bool          // nothing is said of messages that are thrown away
	LostLags    time.Duration // the errors of SendLost come this late
	TurnLags    time.Duration // a turn begins this long after its message
	GoneLags    time.Duration // Gone comes this long after a crash
	NoTools     bool          // the tools a whale always has are not connected at start
	NoKit       bool          // nor those it loads
	NoWebSearch bool          // the account does without
	Skills      error         // for every look at the skills
	SkillsLag   time.Duration // a change of the skills is noticed this late
	SkillsDrop  []string      // skills dsh does not take, without a word
	FallsOver   int           // so many starts end again before Start is back
	OtherHelper bool          // what controls the computer is made for another dsh
}

type session struct {
	id string
	place
	level   engine.Permission
	turn    *Turn
	lent    bool  // dsh was told that the user's mouse and keyboard may be used
	last    *Turn // over, though its last signals may be on their way
	queued  []engine.Prompt
	taken   map[string]time.Time // requests, since it was opened
	redone  map[string]bool      // handed over again after a turn that failed
	over    map[string]bool      // labels of commands that ended
	jobs    map[string]string
	lastJob int

	unsearched *bool // whether web_search was missing when it was last looked at
	without    []engine.MissingConnector
	looked     bool // for the connectors
}

// skillset is what dsh found in a folder of skills, and what it is about to
// find since.
type skillset struct {
	names, next []string
	since       time.Time
}

type asked struct {
	turn   *Turn
	call   string
	allow  chan bool
	answer chan []engine.Answer
	why    string // why it was refused, see Refuse
	done   bool
	// withdrawn: the turn ended first. An answer that was on its way by then is
	// none too many, and dsh/harness lets it pass as well.
	withdrawn bool
	// computer: to control the computer, which no ApprovalSettled follows
	computer bool

	questions []engine.Question
}

// NewHarness makes a dsh that is not running. tools gives the tool server its
// presets connect to, or is nil to have them go to its address.
func NewHarness(t testing.TB, disk *Disk, tools func() http.Handler) *Harness {
	return &Harness{
		t: t, disk: disk, tools: tools, signals: make(chan engine.Signal), resident: map[string]string{},
		open: map[string]*session{}, scenes: map[string][]Scene{}, tasks: map[string][]Scene{}, asides: map[string][]Scene{}, asks: map[string]*asked{},
		sick: map[string]string{}, dead: map[string]string{}, cut: map[string][]string{}, listed: map[string]*skillset{},
	}
}

// Sicken gives a whale the wrong tools. dsh finds out when it first calls the
// model, or already at the start when their server cannot be reached. Starting
// dsh again does not help before Heal.
func (h *Harness) Sicken(whaleID int64, why string, fromStart bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if fromStart {
		why = atStart + why
	}
	h.sick[preset(whaleID)] = why
}

// atStart marks what shows already at the start.
const atStart = "at the start: "

func (h *Harness) Heal(whaleID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sick, preset(whaleID))
}

// ill gives the error of every call for a whale that dsh does not run. mu is
// held.
func (h *Harness) ill(preset string) error {
	if why := h.dead[whaleOf(preset)]; why != "" {
		return &engine.WhaleError{Detail: why}
	}
	return nil
}

// Upload has dsh send a session log away, which ends it for good.
func (h *Harness) Upload() {
	h.mu.Lock()
	h.uploaded = true
	h.mu.Unlock()
	h.Crash()
}

var _ engine.Harness = (*Harness)(nil)

func preset(whaleID int64) string { return fmt.Sprintf("whale-%d", whaleID) }

// whaleOf is the preset of the chat of the whale a preset is of: its long tasks
// have one of their own, and play what is lined up for the whale.
func whaleOf(preset string) string { return strings.TrimSuffix(preset, "-task") }

// Play lines up scenes for the next turns of a whale's chat. A turn without
// one says "ok".
func (h *Harness) Play(whaleID int64, scenes ...Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scenes[preset(whaleID)] = append(h.scenes[preset(whaleID)], scenes...)
}

// lookPreset is what a whale tries things out with.
func lookPreset(whaleID int64) string { return preset(whaleID) + "-look" }

// PlayLook lines up scenes for the next turns in which a whale only looks. A turn
// without one says "看过了".
func (h *Harness) PlayLook(whaleID int64, scenes ...Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scenes[lookPreset(whaleID)] = append(h.scenes[lookPreset(whaleID)], scenes...)
}

// Looks gives the messages of the sessions in which a whale only looks.
func (h *Harness) Looks(whaleID int64) []engine.Prompt {
	all := h.Prompts()
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	return slices.DeleteFunc(all, func(p engine.Prompt) bool { return h.disk.sessions[p.Session].preset != lookPreset(whaleID) })
}

// PlayTask lines up scenes for the next turns of a whale's long tasks. A turn
// without one closes the task as done, with no evidence.
func (h *Harness) PlayTask(whaleID int64, scenes ...Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tasks[preset(whaleID)] = append(h.tasks[preset(whaleID)], scenes...)
}

// PlayAside lines up scenes for the next turns in which a whale answers what
// one of its long tasks asks. A turn without one says "不知道" and answers
// nothing.
func (h *Harness) PlayAside(whaleID int64, scenes ...Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asides[preset(whaleID)] = append(h.asides[preset(whaleID)], scenes...)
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
		return p.Text == engine.TidyText || whaleOf(s.preset) != preset(whaleID) || h.disk.aside(p.Session) != aside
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
		if names[p.Name] || p.Persona == "" || p.ToolsToken == "" || p.ToolsURL == "" || p.KitURL == "" || p.Dir == "" {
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
	h.checkExtras(s)
	h.up = false
	clear(h.listed)
	clear(h.open)
	clear(h.dead)
	err := pop(&h.Faults.Start)
	if h.uploaded {
		err = &engine.StartError{Problem: engine.LogUploaded, Detail: "a session log was uploaded"}
	}
	if h.Faults.OtherHelper && slices.ContainsFunc(s.Presets, func(p engine.Preset) bool { return p.Computer }) {
		err = engine.ErrOtherOperator
	}
	fallsOver := h.Faults.FallsOver > 0
	if fallsOver {
		h.Faults.FallsOver--
	}
	lags := h.Faults.StartLags
	h.mu.Unlock()
	if err != nil {
		time.Sleep(lags)
		return err
	}
	select {
	case <-time.After(time.Second): // about what it takes
	case <-ctx.Done():
		return ctx.Err()
	}
	h.mu.Lock()
	h.up, h.setup, h.died = true, s, make(chan struct{})
	for _, p := range s.Presets {
		h.resident[p.Name] = p.Resident
		if why, ok := strings.CutPrefix(h.sick[whaleOf(p.Name)], atStart); ok {
			h.dead[whaleOf(p.Name)] = why
		}
	}
	h.mu.Unlock()
	h.ConnectTools()
	if fallsOver {
		h.Crash()
		time.Sleep(time.Millisecond) // the signal is read before Start is back
	}
	return nil
}

// joins is about how long the real one takes to notice a new preset.
const joins = 1500 * time.Millisecond

func (h *Harness) AddPreset(ctx context.Context, p engine.Preset) error {
	h.mu.Lock()
	if !h.up {
		h.mu.Unlock()
		return engine.ErrGone
	}
	if slices.ContainsFunc(h.setup.Presets, func(o engine.Preset) bool { return o.Name == p.Name }) || p.Persona == "" || p.ToolsToken == "" || p.ToolsURL == "" || p.KitURL == "" || p.Dir == "" {
		h.t.Errorf("dsh: bad preset to add %+v", p)
	}
	h.checkExtras(engine.Setup{Presets: []engine.Preset{p}})
	err, died := pop(&h.Faults.AddPreset), h.died
	h.mu.Unlock()
	select {
	case <-time.After(joins):
	case <-died:
		return engine.ErrGoneMidway
	case <-ctx.Done():
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.setup.Presets = append(slices.Clone(h.setup.Presets), p)
	h.added = append(h.added, p)
	h.resident[p.Name] = p.Resident
	if why, ok := strings.CutPrefix(h.sick[whaleOf(p.Name)], atStart); ok {
		h.dead[whaleOf(p.Name)] = why
	}
	h.mu.Unlock()
	h.connect(ctx, p, false) // it may be deleted already
	return nil
}

// Added gives the whales that joined while dsh ran, of all its processes.
func (h *Harness) Added() []engine.Preset {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.added)
}

// ConnectTools has every preset list its tools, of the servers that are not
// among the faults.
func (h *Harness) ConnectTools() {
	h.mu.Lock()
	presets := h.setup.Presets
	h.mu.Unlock()
	for _, p := range presets {
		h.connect(context.Background(), p, true)
	}
}

// connect has a preset list its tools. must says that both servers know it.
func (h *Harness) connect(ctx context.Context, p engine.Preset, must bool) {
	h.mu.Lock()
	var urls []string
	if !h.Faults.NoTools {
		urls = append(urls, p.ToolsURL)
	}
	if !h.Faults.NoKit {
		urls = append(urls, p.KitURL)
	}
	h.mu.Unlock()
	for _, url := range urls {
		c, err := h.dial(url, p.ToolsToken)
		if err != nil {
			if must {
				h.t.Errorf("dsh: connect the tools of %s: %v", p.Name, err)
			}
			continue
		}
		if _, err := c.ListTools(ctx, nil); err != nil {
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
	return serve(p.h, r), nil
}

// serve is a request over no network. As on one, its context ends with it.
func serve(h http.Handler, r *http.Request) *http.Response {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r.WithContext(ctx))
	return w.Result()
}

func (h *Harness) dial(url, token string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "dsh", Version: "test"}, nil)
	over := carrier{token: token}
	if h.tools != nil {
		over.h = h.tools()
	}
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: url, HTTPClient: &http.Client{Transport: over},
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
	h.killed = time.Time{}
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
	if h.up {
		close(h.died)
	}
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
	h.killed = time.Now()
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
	if err := h.ill(name); err != nil {
		return "", err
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
	h.open[id] = h.newSession(id, at)
	return id, nil
}

// Knows gives what a session was told and said, a line each.
func (h *Harness) Knows(session string) string {
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	var b strings.Builder
	for _, text := range h.disk.logs[session] {
		b.WriteString(text + "\n")
	}
	return b.String()
}

// newSession has the permission its whale had when dsh was given it. mu is held.
func (h *Harness) newSession(id string, at place) *session {
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == at.preset })
	return &session{id: id, place: at, level: h.setup.Presets[i].Permission, taken: map[string]time.Time{}, redone: map[string]bool{}, over: map[string]bool{}, jobs: map[string]string{}}
}

// Dir gives where a session works.
func (h *Harness) Dir(session string) string {
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	return h.disk.sessions[session].dir
}

// place checks where a session is to work: outside the folder of its whale it
// would not find what is always in view.
func (h *Harness) place(name, dir string) place {
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == name })
	if i < 0 {
		h.t.Errorf("dsh: no preset %s", name)
		return place{}
	}
	p := h.setup.Presets[i]
	if !within(dir, p.Dir) && within(dir, filepath.Dir(p.Dir)) {
		// The real one would read the briefings of all whales there.
		h.t.Errorf("dsh: %s cannot work in %s, next to %s", name, dir, p.Dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		h.t.Errorf("dsh: %s is to work in %s: %v", name, dir, err)
	}
	return place{preset: name, dir: dir}
}

func (h *Harness) CloseSession(_ context.Context, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ErrGone
	}
	s := h.open[id]
	if s == nil {
		return engine.ErrNoSession
	}
	if s.turn != nil || len(s.jobs) > 0 {
		h.t.Errorf("dsh: %s was closed while it was at work", id)
	}
	delete(h.open, id)
	return nil
}

// Open gives the sessions that are open.
func (h *Harness) Open() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Sorted(maps.Keys(h.open))
}

func within(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, "/")+"/")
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
	if err := h.ill(name); err != nil {
		return err
	}
	if err := pop(&h.Faults.Resume); err != nil {
		return err
	}
	if was != at {
		h.t.Errorf("dsh: %s was made with %+v, resumed with %+v", id, was, at)
	}
	h.open[id] = h.newSession(id, at)
	return nil
}

func (h *Harness) Send(ctx context.Context, p engine.Prompt) error {
	h.mu.Lock()
	hangs, lags, died := h.Faults.SendHangs, h.Faults.SendLags, h.died
	h.mu.Unlock()
	if hangs {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-died:
			return engine.ErrGoneMidway
		}
	}
	lost, err := h.take(p)
	if lost != nil {
		time.Sleep(h.lostLags())
		return lost
	}
	time.Sleep(lags)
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
	if err := h.ill(s.preset); err != nil {
		return nil, err
	}
	if err := pop(&h.Faults.Send); err != nil {
		return nil, err
	}
	if h.modelOf(p.Session).ID == OtherModel && slices.ContainsFunc(p.Attachments, func(a engine.Attachment) bool { return strings.HasPrefix(a.MIME, "image/") }) {
		return nil, engine.ErrNoPictures
	}
	lost = pop(&h.Faults.SendLost)
	h.disk.mu.Lock()
	key := p.Session + " " + p.RequestID
	known := h.disk.taken[key]
	h.disk.taken[key] = true
	if p.Again && s.taken[p.RequestID].IsZero() {
		known = false
		h.disk.unread[s.id] = slices.DeleteFunc(h.disk.unread[s.id], func(q engine.Prompt) bool { return q.RequestID == p.RequestID })
	}
	if s.taken[p.RequestID].IsZero() {
		s.taken[p.RequestID] = time.Now()
	}
	if m := taskNumber.FindStringSubmatch(p.Text); m != nil {
		h.disk.tasks[s.id], _ = strconv.ParseInt(m[1], 10, 64)
	}
	h.disk.mu.Unlock()
	if known {
		return lost, nil
	}
	h.prompts = append(h.prompts, p)
	if t := s.turn; t != nil && p.Mode == engine.Steer && !t.closing {
		t.join(p)
		return lost, nil
	}
	s.queued = append(s.queued, p)
	if s.turn == nil {
		// What a process before this one left unread comes first.
		h.disk.mu.Lock()
		for _, q := range h.disk.unread[s.id] {
			s.taken[q.RequestID] = time.Now()
		}
		s.queued = append(h.disk.unread[s.id], s.queued...)
		delete(h.disk.unread, s.id)
		h.disk.mu.Unlock()
		h.advance(s)
	}
	return lost, nil
}

// advance starts the next turn of a session at rest, if a message waits for
// one. What was to be read in a turn that is no more joins it. mu is held.
func (h *Harness) advance(s *session) {
	i := slices.IndexFunc(s.queued, func(p engine.Prompt) bool { return p.Mode == engine.Queue })
	if i < 0 {
		if len(s.queued) == 0 {
			return
		}
		i = 0
	}
	opener := s.queued[i]
	rest := slices.Delete(slices.Clone(s.queued), i, i+1)
	s.queued = nil
	var along []engine.Prompt
	for _, p := range rest {
		if p.Mode == engine.Steer {
			along = append(along, p)
		} else {
			s.queued = append(s.queued, p)
		}
	}
	h.begin(s, opening{prompt: opener, along: along})
}

// scene picks what the whale does with a message. mu is held.
func (h *Harness) scene(s *session, p engine.Prompt) Scene {
	h.disk.mu.Lock()
	aside := h.disk.aside(s.id)
	h.disk.mu.Unlock()
	lined := h.scenes
	if aside {
		lined = h.tasks
	}
	if strings.HasPrefix(p.RequestID, engine.AsidePrefix) {
		if next := h.asides[whaleOf(s.preset)]; len(next) > 0 {
			h.asides[whaleOf(s.preset)] = next[1:]
			return next[0]
		}
		return func(t *Turn) { t.Say("不知道") }
	}
	if p.Text == engine.TidyText {
		if h.tidy != nil {
			return h.tidy
		}
		return func(t *Turn) { t.Say("note to self") }
	}
	if next := lined[whaleOf(s.preset)]; len(next) > 0 {
		lined[whaleOf(s.preset)] = next[1:]
		return next[0]
	}
	if aside {
		return func(t *Turn) { t.Done("做好了") }
	}
	if strings.HasSuffix(s.preset, "-look") {
		return func(t *Turn) { t.Say("看过了") }
	}
	return func(t *Turn) { t.Say("ok") }
}

// opening is how a turn begins.
type opening struct {
	prompt engine.Prompt
	along  []engine.Prompt // read together with prompt
	scene  Scene           // nil for the next one lined up
	over   string          // the command whose end woke dsh
}

// begin starts a turn. mu is held.
func (h *Harness) begin(s *session, o opening) *Turn {
	scene := o.scene
	if why := h.sick[whaleOf(s.preset)]; why != "" {
		scene = func(t *Turn) { t.Fail(engine.WhaleBroken, why) }
	}
	if scene == nil {
		scene = h.scene(s, o.prompt)
	}
	t := &Turn{
		h: h, s: s, Prompt: o.prompt, stop: make(chan struct{}), done: make(chan struct{}), begun: make(chan struct{}),
		steers: make(chan engine.Prompt, 100), commands: map[string]bool{}, over: engine.EndCompleted, unread: slices.Clone(o.along),
	}
	if o.prompt.RequestID != "" {
		t.unread = append(t.unread, o.prompt)
	}
	first := slices.Clone(t.unread)
	s.turn = t
	lag, last := h.Faults.TurnLags, s.last
	go func() {
		if last != nil {
			<-last.done
		}
		defer t.finish()
		if o.over != "" {
			t.signal(engine.JobEnded{JobID: o.over})
		}
		t.Pause(lag)
		t.signal(engine.TurnStarted{RequestID: o.prompt.RequestID})
		close(t.begun)
		for _, p := range first {
			t.read(p)
		}
		for scene != nil {
			scene(t)
			t.settle()
			scene = t.more()
		}
	}()
	return t
}

// taskNumber finds the number a long task is told that it has.
var taskNumber = regexp.MustCompile(`You are working on long task #(\d+)`)

// Begin has dsh start a turn in a whale's chat by itself, as it does when a
// command in the background ends.
func (h *Harness) Begin(whaleID int64, scene Scene) { h.begins(whaleID, false, scene) }

// BeginTask is Begin for a long task of the whale.
func (h *Harness) BeginTask(whaleID int64, scene Scene) { h.begins(whaleID, true, scene) }

func (h *Harness) begins(whaleID int64, aside bool, scene Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.open {
		h.disk.mu.Lock()
		same := h.disk.aside(s.id) == aside
		h.disk.mu.Unlock()
		if whaleOf(s.preset) == preset(whaleID) && same && s.turn == nil {
			h.begin(s, opening{prompt: engine.Prompt{Session: s.id}, scene: scene})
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
	left := slices.DeleteFunc(slices.Clone(f.StopLeaves), func(label string) bool { return s.over[label] })
	// The commands go first, or their end would have the model go on. With no
	// turn under way it wakes up all the same, and is put down at once.
	end := func() {
		h.mu.Lock()
		var jobs []string
		for job, label := range s.jobs {
			if !slices.Contains(f.StopLeaves, label) {
				jobs = append(jobs, job)
			}
		}
		h.mu.Unlock()
		slices.Sort(jobs)
		for _, job := range jobs {
			if woken := h.endJob(s, job, (*Turn).Hang); woken != nil {
				<-woken.begun
			}
		}
		h.mu.Lock()
		t := s.turn
		if t != nil && t.over == engine.EndCompleted {
			t.over = engine.EndStopped
			close(t.stop)
		}
		if t == nil {
			t = s.last
		}
		h.mu.Unlock()
		if t != nil {
			<-t.done
		}
	}
	h.mu.Unlock()
	if f.StopLags > 0 {
		go func() {
			time.Sleep(f.StopLags)
			end()
		}()
		return left, nil
	}
	end()
	return left, nil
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
	if ill := h.ill(s.preset); ill != nil {
		h.mu.Unlock()
		return ill
	}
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
	if err := pop(&h.Faults.SetResident); err != nil {
		return err
	}
	if h.resident[name] == text {
		h.t.Errorf("dsh: %s was given the resident memories it has", name)
	}
	h.resident[name] = text
	return nil
}

func (h *Harness) SetPermission(_ context.Context, id string, p engine.Permission) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ErrGone
	}
	s := h.open[id]
	if s == nil {
		h.t.Errorf("dsh: a permission for %s, which is not open", id)
		return engine.ErrNoSession
	}
	if err := h.ill(s.preset); err != nil {
		return err
	}
	if err := pop(&h.Faults.SetLevel); err != nil {
		return err
	}
	if s.turn != nil {
		h.t.Errorf("dsh: the permission of %s was changed in the middle of a turn", id)
	}
	if strings.HasSuffix(s.preset, "-look") {
		h.t.Errorf("dsh: %s only looks and was let do %s", id, p)
	}
	if s.level == p {
		h.t.Errorf("dsh: %s was given the permission it has", id)
	}
	s.level = p
	return nil
}

// DefaultModel is what a whale has when nobody chose, OtherModel the other one
// there is, which takes no pictures.
const (
	DefaultModel = "deepseek-flash"
	OtherModel   = "deepseek-v4-pro"
)

func models() engine.ModelList {
	efforts := []engine.Effort{{ID: "off", Name: "Off"}, {ID: "low", Name: "Low"}, {ID: "high", Name: "High"}, {ID: "max", Name: "Max"}}
	return engine.ModelList{Default: DefaultModel, Models: []engine.Model{
		{ID: DefaultModel, Name: "DeepSeek-V4.1-Flash", Efforts: efforts, DefaultEffort: "high"},
		{ID: OtherModel, Name: "DeepSeek-V4-Pro", Efforts: efforts, DefaultEffort: "high"},
	}}
}

// Offer changes what the account may use.
func (h *Harness) Offer(l engine.ModelList) {
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	h.disk.offer = l
}

func (h *Harness) Models(context.Context) (engine.ModelList, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ModelList{}, engine.ErrGone
	}
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	return h.disk.offer, nil
}

func (h *Harness) SetModel(_ context.Context, id string, m engine.ModelChoice) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ErrGone
	}
	s := h.open[id]
	if s == nil {
		h.t.Errorf("dsh: a model for %s, which is not open", id)
		return engine.ErrNoSession
	}
	if err := h.ill(s.preset); err != nil {
		return err
	}
	if err := pop(&h.Faults.SetModel); err != nil {
		return err
	}
	if s.turn != nil {
		h.t.Errorf("dsh: the model of %s was changed in the middle of a turn", id)
	}
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	m.ID = cmp.Or(m.ID, DefaultModel)
	i := slices.IndexFunc(h.disk.offer.Models, func(x engine.Model) bool { return x.ID == m.ID })
	if i < 0 || m.Effort != "" && !slices.ContainsFunc(h.disk.offer.Models[i].Efforts, func(e engine.Effort) bool { return e.ID == m.Effort }) {
		return engine.ErrNoModel
	}
	h.disk.models[id] = m
	return nil
}

// modelOf is what a session works with.
func (h *Harness) modelOf(id string) engine.ModelChoice {
	h.disk.mu.Lock()
	defer h.disk.mu.Unlock()
	if m, ok := h.disk.models[id]; ok {
		return m
	}
	return engine.ModelChoice{ID: DefaultModel}
}

// Model gives what the turn is done with.
func (t *Turn) Model() engine.ModelChoice { return t.h.modelOf(t.s.id) }

// Permissions gives what the open sessions of a whale may do now, by session.
func (h *Harness) Permissions(whaleID int64) map[string]engine.Permission {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]engine.Permission{}
	for id, s := range h.open {
		if whaleOf(s.preset) == preset(whaleID) {
			out[id] = s.level
		}
	}
	return out
}

// Permission is what the session may do in this turn.
func (t *Turn) Permission() engine.Permission {
	t.h.mu.Lock()
	defer t.h.mu.Unlock()
	return t.s.level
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
		for i, one := range answers {
			if q := a.questions[i]; one.QuestionID != q.ID || len(one.Choices) > 1 && !q.Multi || len(one.Choices) == 0 && one.Text == "" ||
				slices.ContainsFunc(one.Choices, func(l string) bool {
					return !slices.ContainsFunc(q.Choices, func(c engine.Choice) bool { return c.Label == l })
				}) {
				h.t.Errorf("dsh: %+v does not answer %+v", one, q)
			}
		}
		a.answer <- answers
	})
}

func (h *Harness) Refuse(_ context.Context, askID, why string) error {
	return h.settle(askID, func(a *asked) {
		if a.answer == nil {
			h.t.Errorf("dsh: %s is an approval", askID)
			return
		}
		a.why = why
		a.answer <- nil
	})
}

func (h *Harness) settle(askID string, f func(*asked)) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return engine.ErrGone
	}
	a := h.asks[askID]
	if a != nil && a.withdrawn {
		return nil
	}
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

// endJob ends a command. Unless a turn is under way dsh begins one over it.
func (h *Harness) endJob(s *session, job string, scene Scene) (woken *Turn) {
	h.mu.Lock()
	label, there := s.jobs[job]
	delete(s.jobs, job)
	s.over[label] = true
	if !there || !h.up || h.open[s.id] != s {
		h.mu.Unlock()
		return nil
	}
	if s.turn == nil {
		defer h.mu.Unlock()
		return h.begin(s, opening{prompt: engine.Prompt{Session: s.id}, scene: scene, over: job})
	}
	h.mu.Unlock()
	h.signals <- engine.Signal{Session: s.id, What: engine.JobEnded{JobID: job}}
	return nil
}

// Turn is one turn being played.
type Turn struct {
	h        *Harness
	s        *session
	Prompt   engine.Prompt // what set it off
	stop     chan struct{}
	done     chan struct{}
	begun    chan struct{}
	steers   chan engine.Prompt
	failure  *engine.Failure
	calls    int
	open     []string        // calls that have not ended
	commands map[string]bool // calls that are commands
	text     string          // of the step, not settled

	// Guarded by h.mu.
	over    engine.End
	unread  []engine.Prompt
	closing bool // too late to join
}

// join has the turn read a message at its next step. mu is held.
func (t *Turn) join(p engine.Prompt) {
	t.unread = append(t.unread, p)
	t.steers <- p
}

// read puts a message in front of the whale. With the call of the model behind
// it dsh looks at the tools.
func (t *Turn) read(p engine.Prompt) {
	t.settle()
	t.knows("user: " + p.Text)
	t.signal(engine.MessageRead{RequestID: p.RequestID})
	t.checkTools()
	t.h.mu.Lock()
	defer t.h.mu.Unlock()
	t.unread = slices.DeleteFunc(t.unread, func(u engine.Prompt) bool { return u.RequestID == p.RequestID })
}

func (t *Turn) checkTools() {
	t.h.mu.Lock()
	missing := t.h.Faults.NoWebSearch
	was := t.s.unsearched
	t.s.unsearched = &missing
	t.h.mu.Unlock()
	switch {
	case was != nil && *was == missing: // nothing new
	case missing:
		t.signal(engine.ToolsChecked{Missing: []string{"web_search"}})
	default:
		t.signal(engine.ToolsChecked{})
	}
	t.checkConnectors()
}

func (t *Turn) knows(text string) {
	t.h.disk.mu.Lock()
	defer t.h.disk.mu.Unlock()
	t.h.disk.remember(t.s.id, text)
}

// more gives the scene for the messages that came after the last step. dsh
// adds a step to the turn for them.
func (t *Turn) more() Scene {
	h := t.h
	h.mu.Lock()
	if len(t.unread) == 0 {
		t.closing = true
		h.mu.Unlock()
		return nil
	}
	late := slices.Clone(t.unread)
	h.mu.Unlock()
	for _, p := range late {
		<-t.steers
		t.read(p)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	t.Prompt = late[len(late)-1]
	return h.scene(t.s, t.Prompt)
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
	h, s := t.h, t.s
	defer close(t.done)
	h.mu.Lock()
	up, end := h.up, t.over
	if t.failure != nil && end == engine.EndCompleted {
		end = engine.EndFailed
	} else {
		t.failure = nil
	}
	// Whoever hears of the end finds the session at rest.
	s.turn, s.last = nil, t
	left := append(t.unread, s.queued...)
	s.queued = nil
	var dropped []engine.Prompt
	switch {
	case !up:
		h.disk.mu.Lock()
		for _, p := range left {
			if !h.killed.IsZero() && h.killed.Sub(s.taken[p.RequestID]) < writeLag {
				delete(h.disk.taken, s.id+" "+p.RequestID)
				continue
			}
			h.disk.unread[s.id] = append(h.disk.unread[s.id], p)
		}
		h.disk.mu.Unlock()
		left = nil
	case end == engine.EndStopped, h.ill(s.preset) != nil:
		dropped, left = left, nil
	case end == engine.EndFailed:
		// They are handed over once more, and no more than once.
		dropped = slices.DeleteFunc(slices.Clone(left), func(p engine.Prompt) bool { return !s.redone[p.RequestID] })
		left = slices.DeleteFunc(left, func(p engine.Prompt) bool { return s.redone[p.RequestID] })
		for _, p := range left {
			s.redone[p.RequestID] = true
		}
	}
	if s.queued = left; end == engine.EndFailed && len(left) > 0 {
		s.queued = nil
		next := h.begin(s, opening{prompt: left[0]})
		for _, p := range left[1:] {
			next.join(p)
		}
	} else if up {
		h.advance(s)
	}
	mute := h.Faults.DropsMute
	var withdrawn []engine.What
	for id, a := range h.asks {
		if a.turn == t && !a.done {
			a.withdrawn = true
			withdrawn = append(withdrawn, engine.AskWithdrawn{AskID: id})
			if a.allow != nil && !a.computer {
				withdrawn = append(withdrawn, engine.ApprovalSettled{CallID: a.call})
			}
		}
		if a.turn == t {
			a.done = true
		}
	}
	h.mu.Unlock()
	if !up {
		return
	}
	tell := func(w engine.What) { h.signals <- engine.Signal{Session: s.id, What: w} }
	for _, w := range withdrawn {
		tell(w)
	}
	for _, id := range t.open {
		tell(engine.ToolEnded{CallID: id, Output: "Error: tool call aborted", Failed: true})
	}
	select {
	case <-t.begun:
		if end == engine.EndFailed && t.text != "" {
			tell(engine.TextDropped{})
		}
		tell(engine.TurnEnded{End: end, Failure: t.failure})
	default: // it was stopped before it began
	}
	for _, p := range dropped {
		h.disk.mu.Lock()
		delete(h.disk.taken, s.id+" "+p.RequestID) // it is taken again when it is sent again
		h.disk.mu.Unlock()
		if !mute {
			tell(engine.MessageDropped{RequestID: p.RequestID, Detail: "not read before the turn ended"})
		}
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
		t.text += p
		t.signal(engine.TextGrew{Text: p})
	}
}

// Settle gives the whole reply of the step. Without it dsh does so by itself
// when the step ends.
func (t *Turn) Settle(text string) {
	t.text = ""
	t.knows("whale: " + text)
	t.signal(engine.TextSettled{Text: text})
}

func (t *Turn) settle() {
	if t.text != "" {
		t.Settle(t.text)
	}
}

// Drop takes the reply of the step back.
func (t *Turn) Drop() {
	t.text = ""
	t.signal(engine.TextDropped{})
}

// Draft tells of a call that is still being written, with the arguments that are
// complete. Call makes it then.
func (t *Turn) Draft(tool, args string) {
	t.signal(engine.ToolDrafted{Tool: tool, Args: json.RawMessage(args)})
}

func (t *Turn) Think(text string) { t.signal(engine.ThinkingGrew{Text: text}) }

// Call starts a tool and gives the number of the call. One that controls the
// computer waits until it may, and has failed if it may not.
func (t *Turn) Call(tool, args string) string {
	id := t.begins(tool, args)
	if tool == computerTool {
		t.mayOperate(id)
	}
	return id
}

func (t *Turn) begins(tool, args string) string {
	t.settle()
	t.calls++
	id := fmt.Sprintf("%s-call-%d", t.Prompt.RequestID, t.calls)
	t.open = append(t.open, id)
	t.commands[id] = tool == "bash"
	t.signal(engine.ToolStarted{CallID: id, Tool: tool, Args: json.RawMessage(args)})
	return id
}

// Return ends a call. A command exits with 0.
func (t *Turn) Return(call, output string) { t.end(call, output, t.commands[call]) }

// ReturnUnproven ends a call of a command that exited with an error, was
// killed or runs on. dsh does not call that failed: it only shows in output,
// and in that nothing says that it succeeded.
func (t *Turn) ReturnUnproven(call, output string) { t.end(call, output, false) }

// Fault ends a call with an error of the tool.
func (t *Turn) Fault(call, output string) {
	t.open = slices.DeleteFunc(t.open, func(id string) bool { return id == call })
	t.signal(engine.ToolEnded{CallID: call, Output: output, Failed: true})
}

func (t *Turn) end(call, output string, succeeded bool) {
	t.open = slices.DeleteFunc(t.open, func(id string) bool { return id == call })
	t.signal(engine.ToolEnded{CallID: call, Output: output, Succeeded: succeeded})
}

// Use is a whole call to a tool of dsh.
func (t *Turn) Use(tool, args, output string) { t.Return(t.Call(tool, args), output) }

// setOf says which of our servers a tool is on.
func setOf(tool string) tools.Set {
	if slices.Contains(tools.Names(tools.OnDemand), tool) {
		return tools.OnDemand
	}
	return tools.Standing
}

// Ours calls a tool of the application for real and gives what the model reads.
// One that has to be loaded counts as loaded. When the turn is stopped the call is
// given up.
func (t *Turn) Ours(tool string, args map[string]any) (answer string, refused bool) {
	raw, err := json.Marshal(args)
	if err != nil {
		t.h.t.Fatal(err)
	}
	call := t.Call(toolname.In(string(setOf(tool)), tool), string(raw))
	t.unlessStopped(func(ctx context.Context) { answer, refused = t.h.callTool(ctx, t.s.preset, tool, args) })
	t.Return(call, answer)
	return answer, refused
}

// unknownTool begins what a session reads that calls a tool it was not shown.
const unknownTool = "Tool not found: "

// Offered says whether the session is shown a tool of the application, in
// either of its sets.
func (t *Turn) Offered(tool string) bool {
	t.h.mu.Lock()
	i := slices.IndexFunc(t.h.setup.Presets, func(p engine.Preset) bool { return p.Name == t.s.preset })
	p := t.h.setup.Presets[i]
	t.h.mu.Unlock()
	for _, url := range []string{p.ToolsURL, p.KitURL} {
		c, err := t.h.dial(url, p.ToolsToken)
		if err != nil {
			t.h.t.Errorf("dsh: %v", err)
			return false
		}
		list, err := c.ListTools(context.Background(), nil)
		c.Close()
		if err != nil {
			t.h.t.Errorf("dsh: %v", err)
			return false
		}
		if slices.ContainsFunc(list.Tools, func(x *mcp.Tool) bool { return x.Name == tool }) {
			return true
		}
	}
	return false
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
	return h.callTool(context.Background(), name, tool, args)
}

func (h *Harness) callTool(ctx context.Context, name, tool string, args map[string]any) (answer string, refused bool) {
	h.mu.Lock()
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == name })
	p := h.setup.Presets[i]
	h.mu.Unlock()
	url := p.ToolsURL
	if setOf(tool) == tools.OnDemand {
		url = p.KitURL
	}
	c, err := h.dial(url, p.ToolsToken)
	if err != nil {
		h.t.Errorf("dsh: %s: %v", tool, err)
		return "", true
	}
	defer c.Close()
	res, err := c.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if ctx.Err() != nil {
		return "", true
	}
	if err != nil && strings.Contains(err.Error(), "unknown tool") {
		// dsh tells the model as much of a tool it was not shown.
		return unknownTool + tool, true
	}
	if err != nil {
		h.t.Errorf("dsh: %s: %v", tool, err)
		return "", true
	}
	var b strings.Builder
	for _, part := range res.Content {
		if im, ok := part.(*mcp.ImageContent); ok {
			fmt.Fprintf(&b, "\n[%s, %d bytes]", im.MIMEType, len(im.Data))
			continue
		}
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
	yes := t.askUser(call, tool, reason)
	t.signal(engine.ApprovalSettled{CallID: call, Allowed: yes})
	return yes
}

// Defy is an Ask after which dsh does the opposite of what it was told.
func (t *Turn) Defy(call, tool, reason string) {
	yes := t.askUser(call, tool, reason)
	t.signal(engine.ApprovalSettled{CallID: call, Allowed: !yes})
}

// Preempt is an Ask that is settled before the user gets to it.
func (t *Turn) Preempt(call, tool, reason string, allowed bool) {
	id := t.ask(&asked{call: call, allow: make(chan bool, 1), done: true})
	t.signal(engine.ApprovalAsked{AskID: id, Tool: tool, CallID: call, Reason: reason})
	t.signal(engine.AskWithdrawn{AskID: id})
	t.signal(engine.ApprovalSettled{CallID: call, Allowed: allowed})
	if !allowed {
		t.Return(call, "Error: not allowed")
	}
}

// Withdraw asks questions and takes them back.
func (t *Turn) Withdraw(qs ...engine.Question) {
	call := t.Call("ask_user_question", "{}")
	id := t.ask(&asked{call: call, answer: make(chan []engine.Answer, 1), questions: qs, done: true})
	t.signal(engine.QuestionAsked{AskID: id, CallID: call, Questions: qs})
	t.signal(engine.AskWithdrawn{AskID: id})
	t.Return(call, "Error: taken back")
}

func (t *Turn) askUser(call, tool, reason string) bool {
	a := &asked{call: call, allow: make(chan bool, 1)}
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

// Outside is a call that the sandbox of dsh refuses at first. As the refusal
// tells it to, the model makes the same call again, asking for more. args are
// those of the first one. A whale that may do everything is not refused, and asks
// for nothing.
func (t *Turn) Outside(tool, args, why string) bool {
	if t.Permission() == whale.PermissionFull {
		t.Use(tool, args, "done")
		return true
	}
	hint := "[sandbox: file access denied under workspace-write mode]\n[sandbox: escalation available — retry this exact operation once with sandbox_permissions (the narrowest wider mode that suffices) + justification; the approval prompt asks the user]"
	first := t.Call(tool, args)
	if tool == "bash" {
		t.ReturnUnproven(first, "[stderr]\nbash: Operation not permitted\n"+hint+"\n[exit code: 1]")
	} else {
		t.Fault(first, "Error: "+hint)
	}
	var again map[string]any
	if err := json.Unmarshal([]byte(args), &again); err != nil {
		panic(err)
	}
	again["sandbox_permissions"], again["justification"] = "danger-full-access", why
	data, err := json.Marshal(again)
	if err != nil {
		panic(err)
	}
	call := t.Call(tool, string(data))
	if !t.Ask(call, tool, "escalate sandbox to danger-full-access: "+why) {
		t.Fault(call, `Error: the user rejected escalating this operation to "danger-full-access"; it stays denied, so stop and explain instead of working around it`)
		return false
	}
	t.Return(call, "done")
	return true
}

// Question asks the user and waits. Nil means that they did not want to answer.
func (t *Turn) Question(qs ...engine.Question) []engine.Answer {
	answers, _ := t.TryQuestion(qs...)
	return answers
}

// TryQuestion is Question, and says why when the questions were refused.
func (t *Turn) TryQuestion(qs ...engine.Question) (answers []engine.Answer, refused string) {
	call := t.Call("ask_user_question", "{}")
	a := &asked{call: call, answer: make(chan []engine.Answer, 1), questions: qs}
	t.signal(engine.QuestionAsked{AskID: t.ask(a), CallID: call, Questions: qs})
	select {
	case answers := <-a.answer:
		t.h.mu.Lock()
		why := a.why
		t.h.mu.Unlock()
		if why != "" {
			t.Return(call, "Error: "+why)
			return nil, why
		}
		t.Return(call, "answered")
		return answers, ""
	case <-t.stop:
		runtime.Goexit()
		return nil, ""
	}
}

// Steered waits for a message sent into this turn.
func (t *Turn) Steered() engine.Prompt {
	select {
	case p := <-t.steers:
		t.read(p)
		return p
	case <-t.stop:
		runtime.Goexit()
		return engine.Prompt{}
	}
}

// Spend reports a step. context is how full the session is, of window.
func (t *Turn) Spend(input, output, context, window int64) {
	t.Bill(engine.Used{Input: input, Output: output, Context: context, Window: window})
}

// Bill reports a step, by default one of the model the session has.
func (t *Turn) Bill(u engine.Used) {
	t.settle()
	u.Model = cmp.Or(u.Model, t.Model().ID)
	t.signal(u)
}

// Compact has dsh compact by itself.
func (t *Turn) Compact() {
	t.settle()
	t.signal(engine.CompactionStarted{})
	t.signal(engine.CompactionEnded{})
}

// FailToCompact has dsh try to compact by itself.
func (t *Turn) FailToCompact() {
	t.settle()
	t.signal(engine.CompactionStarted{})
	t.signal(engine.CompactionEnded{Failed: true})
}

// Job leaves a command running. end is for the test to end it, over which dsh
// begins a turn when none is under way.
func (t *Turn) Job(label string) (end func()) {
	h := t.h
	h.mu.Lock()
	t.s.lastJob++
	id := fmt.Sprintf("job-%d", t.s.lastJob)
	t.s.jobs[id] = label
	h.mu.Unlock()
	t.signal(engine.JobStarted{JobID: id, Label: label})
	return func() { h.endJob(t.s, id, nil) }
}

// Retry has a call of the model fail that dsh makes once more by itself.
func (t *Turn) Retry(p engine.Problem, detail string, attempt, max int) {
	if t.text != "" {
		t.text = ""
		t.signal(engine.TextDropped{})
	}
	t.signal(engine.Retrying{Problem: p, Detail: detail, Attempt: attempt, Max: max})
}

// Fail ends the turn with an error. With WhaleBroken dsh does not run the whale
// any more.
func (t *Turn) Fail(p engine.Problem, detail string) {
	if p == engine.WhaleBroken {
		t.h.mu.Lock()
		t.h.dead[whaleOf(t.s.preset)] = detail
		t.h.mu.Unlock()
	}
	t.failure = &engine.Failure{Problem: p, Detail: detail}
	runtime.Goexit()
}
