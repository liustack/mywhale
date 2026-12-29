package enginetest

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liustack/mywhale/calendar/calendartest"
	"github.com/liustack/mywhale/connector/browsertest"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/routine"
)

// World is an engine with everything around it. Its methods return when
// nothing moves any more.
type World struct {
	*engine.Engine
	T   *testing.T
	Dsh *Harness
	DB  *sql.DB
	Dir string
	// Trash is the folder that stands for the Trash of the system.
	Trash string

	// Keys stands for the keychain, Servers for the connectors by URL.
	Keys    *Keys
	Servers *Servers
	// Browser stands for the one whales use.
	Browser *browsertest.Browser
	// Pages stands for the window web pages are opened in.
	Pages *Pages
	// Operator stands for the program that controls the computer.
	Operator *Operator
	// Diary stands for the user's Calendar and Reminders.
	Diary *calendartest.Diary

	disk   *Disk
	config func(*engine.Config)
	key    int
	file   string // the database it runs on
	stop   func()
	clock  clock

	mu       sync.Mutex
	notes    []engine.Notification
	awake    int
	events   []engine.Event
	logged   []string
	expected bool
}

// clock is that of the bubble, which can be put forward without the timers
// noticing. That is what they see of a computer that slept.
type clock struct {
	engine.RealClock
	ahead *atomic.Int64
}

func (c clock) Now() time.Time { return time.Now().Add(time.Duration(c.ahead.Load())) }

// Pretend puts the clock forward as a computer that slept finds it. No timer
// goes off for it.
func (w *World) Pretend(d time.Duration) { w.clock.ahead.Add(int64(d)) }

// Clock gives the time as the engine sees it.
func (w *World) Clock() time.Time { return w.clock.Now().UTC() }

// notifier and awake stand in for the system.
type notifier struct{ w *World }

func (n notifier) Notify(_ context.Context, x engine.Notification) error {
	n.w.mu.Lock()
	defer n.w.mu.Unlock()
	n.w.notes = append(n.w.notes, x)
	return nil
}

type awake struct{ w *World }

func (a awake) Hold(string) (release func()) {
	a.w.mu.Lock()
	defer a.w.mu.Unlock()
	if a.w.awake++; a.w.awake > 1 {
		a.w.T.Error("the computer is held awake twice")
	}
	return func() {
		a.w.mu.Lock()
		defer a.w.mu.Unlock()
		if a.w.awake--; a.w.awake < 0 {
			a.w.T.Error("the computer is let go twice")
		}
	}
}

// trash moves a thing as the system does: a name that is taken gets a number.
func (w *World) trash(path string) (landed string, err error) {
	landed = filepath.Join(w.Trash, filepath.Base(path))
	ext := filepath.Ext(landed)
	for n := 2; ; n++ {
		if _, err := os.Lstat(landed); errors.Is(err, os.ErrNotExist) {
			return landed, os.Rename(path, landed)
		}
		landed = fmt.Sprintf("%s %d%s", strings.TrimSuffix(filepath.Join(w.Trash, filepath.Base(path)), ext), n, ext)
	}
}

// Notifications gives those shown since the last call.
func (w *World) Notifications() []engine.Notification {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.notes
	w.notes = nil
	return out
}

// Awake says whether the engine keeps the computer from sleeping.
func (w *World) Awake() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.awake > 0
}

// Run gives f a world with a running engine. It fails when a goroutine of the
// engine is left at the end, or when the engine logged an error that f did not
// ask for with Logged.
func Run(t *testing.T, f func(w *World), config ...func(*engine.Config)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &World{T: t, Dir: t.TempDir(), Trash: t.TempDir(), disk: NewDisk(), Keys: &Keys{}, Servers: &Servers{}, Browser: &browsertest.Browser{}, Pages: &Pages{}, Operator: NewOperator(), Diary: calendartest.New(), clock: clock{ahead: &atomic.Int64{}}, config: func(c *engine.Config) {
			for _, set := range config {
				set(c)
			}
		}}
		w.boot("whales.db")
		defer func() { w.quit() }()
		f(w)
		w.Settle()
		w.mu.Lock()
		defer w.mu.Unlock()
		w.logged = slices.DeleteFunc(w.logged, func(l string) bool { return strings.HasSuffix(l, crashed) })
		if !w.expected && len(w.logged) > 0 {
			t.Errorf("the engine logged errors:\n%s", strings.Join(w.logged, "\n"))
		}
	})
}

func (w *World) boot(file string) {
	w.file = file // after a Kill it is another one
	w.T.Helper()
	d, err := db.Open(context.Background(), filepath.Join(w.Dir, file), engine.Migrations...)
	if err != nil {
		w.T.Fatal(err)
	}
	var tools http.Handler
	w.DB = d
	w.Dsh = NewHarness(w.T, w.disk, func() http.Handler { return tools })
	cfg := engine.Config{
		DB: d, Harness: w.Dsh, Dir: w.Dir, Location: time.UTC, Clock: w.clock,
		Notifier: notifier{w}, Awake: awake{w}, Trash: w.trash, Look: w.Pages.look, Operator: w.Operator, Calendar: w.Diary,
		Secrets: w.Keys, ConnectorHTTP: w.Servers, ConnectorEnv: []string{"PATH=" + filepath.Join(w.Dir, "bin")}, Browser: w.Browser,
		Log: func(err error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.logged = append(w.logged, err.Error())
		},
		Serve: func(h http.Handler) (string, func() error, error) {
			tools = h
			return "http://tools.test/mcp", func() error { return nil }, nil
		},
	}
	w.config(&cfg)
	if w.Engine, err = engine.New(cfg); err != nil {
		w.T.Fatal(err)
	}
	sub := w.Subscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			e, ok := sub.Next(context.Background())
			if !ok {
				return
			}
			w.mu.Lock()
			w.events = append(w.events, e)
			w.mu.Unlock()
		}
	}()
	w.stop = func() { <-done }
	if err := w.Start(context.Background()); err != nil {
		w.T.Fatal(err)
	}
	w.Sleep(2 * time.Second)
}

func (w *World) quit() {
	w.T.Helper()
	if err := w.Close(); err != nil {
		w.T.Errorf("close: %v", err)
	}
	w.stop()
	if w.Dsh.Running() {
		w.T.Error("dsh is still running after the engine was closed")
	}
	if err := w.DB.Close(); err != nil {
		w.T.Error(err)
	}
}

// Restart quits and starts again. set changes the fresh dsh before it starts.
func (w *World) Restart() {
	w.T.Helper()
	w.quit()
	w.boot(w.file)
}

// Reopen starts again after the test has closed the engine itself.
func (w *World) Reopen() {
	w.T.Helper()
	w.stop()
	if err := w.DB.Close(); err != nil {
		w.T.Error(err)
	}
	w.boot(w.file)
}

// Kill is Restart after a power cut: the engine starts from the database as it
// is at this moment.
func (w *World) Kill() {
	w.T.Helper()
	w.key++
	file := fmt.Sprintf("killed-%d.db", w.key)
	if _, err := w.DB.Exec(`VACUUM INTO ?`, filepath.Join(w.Dir, file)); err != nil {
		w.T.Fatal(err)
	}
	w.quit()
	w.boot(file)
}

// Settle waits until everybody waits for something. A busy database sleeps for
// moments and would pass for that, so it is given a few.
func (w *World) Settle() {
	synctest.Wait()
	time.Sleep(60 * time.Millisecond)
	synctest.Wait()
}

// Sleep lets time pass.
func (w *World) Sleep(d time.Duration) {
	time.Sleep(d)
	w.Settle()
}

// Must fails the test on an error, and settles.
func (w *World) Must(err error) {
	w.T.Helper()
	if err != nil {
		w.T.Fatal(err)
	}
	w.Settle()
}

// Logged gives the errors the engine logged, and says that they are expected.
func (w *World) Logged() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.expected = true
	return append([]string(nil), w.logged...)
}

// Events gives the events since the last call.
func (w *World) Events() []engine.Event {
	w.Settle()
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.events
	w.events = nil
	return out
}

// NewWhale creates a whale and waits until dsh knows it: the preset of its chat
// and that of its long tasks, which join one after the other.
func (w *World) NewWhale(name, duty string) int64 {
	w.T.Helper()
	made, err := w.CreateWhale(context.Background(), engine.NewWhale{Name: name, Duty: duty})
	if err != nil {
		w.T.Fatal(err)
	}
	w.Sleep(2 * joins)
	return made.ID
}

// Say sends a message of the user.
func (w *World) Say(whaleID int64, text string) engine.Message {
	w.T.Helper()
	w.key++
	m, err := w.Send(context.Background(), whaleID, engine.Outgoing{Key: fmt.Sprintf("key-%d", w.key), Text: text})
	if err != nil {
		w.T.Fatal(err)
	}
	w.Settle()
	return m
}

// Lines gives the conversation, a line for each message: who, the state when
// it has one, and the text.
func (w *World) Lines(whaleID int64) []string {
	w.T.Helper()
	ms, err := w.Messages(context.Background(), whaleID, 0, 1000)
	if err != nil {
		w.T.Fatal(err)
	}
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = Line(m)
	}
	return out
}

// StartTask has a whale hand out a long task and gives it back once it works.
func (w *World) StartTask(whaleID int64, title string, scenes ...Scene) engine.Task {
	w.T.Helper()
	w.Dsh.PlayTask(whaleID, scenes...)
	w.Dsh.Play(whaleID, func(t *Turn) {
		if answer, refused := t.Ours("task_start", map[string]any{"title": title, "brief": "把" + title + "这件事做完"}); refused {
			w.T.Errorf("task_start: %s", answer)
		}
		t.Say("放后台了")
	})
	w.Say(whaleID, title+"，放后台")
	all, err := w.Tasks(context.Background(), whaleID)
	if err != nil || len(all) == 0 {
		w.T.Fatalf("no long task was started: %v", err)
	}
	return all[0]
}

// TaskNow gives a long task as it is now.
func (w *World) TaskNow(id int64) engine.Task {
	w.T.Helper()
	w.Settle()
	k, err := w.Task(context.Background(), id)
	if err != nil {
		w.T.Fatal(err)
	}
	return k
}

// TaskLines gives what a long task did, as Lines does for a conversation.
func (w *World) TaskLines(id int64) []string {
	w.T.Helper()
	ms, err := w.TaskMessages(context.Background(), id, 0, 1000)
	if err != nil {
		w.T.Fatal(err)
	}
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = Line(m)
	}
	return out
}

// Line shows a message on one line.
func Line(m engine.Message) string {
	switch {
	case m.Tool != nil:
		s := fmt.Sprintf("tool %s: %s %s", m.State, m.Tool.Tool, m.Tool.Summary)
		if m.Tool.Output != "" {
			s += " = " + m.Tool.Output
		}
		return s
	case m.Ask != nil:
		return fmt.Sprintf("%s %s: %s", m.Ask.Kind, m.Ask.Status, m.Ask.Connector+m.Ask.Text)
	case m.Outcome != nil:
		return "task " + how(m.Outcome)
	case len(m.Files) > 0:
		return fmt.Sprintf("files %d: %s", len(m.Files), m.Text)
	case m.Handoff != nil:
		h := m.Handoff
		s := fmt.Sprintf("handoff %s: ", h.Status)
		if h.Forward {
			s = fmt.Sprintf("forward %s: ", h.Status)
		}
		switch {
		case !h.IsAnswer:
			return s + h.Text
		case h.Status == engine.HandoffFailed:
			return s + "no answer, " + string(h.Reason) + string(h.Problem)
		}
		s += h.Answer
		for _, o := range h.Results {
			s += " [" + how(&o) + "]"
		}
		return s
	case m.Trial != nil:
		s := fmt.Sprintf("trial %s: %s, would do %d", m.Trial.Status, m.Trial.Title, m.Trial.Would)
		if m.Trial.Why != nil {
			s += " [" + why(m.Trial.Why) + "]"
		}
		return s
	case m.Run != nil && m.Run.Folder != "":
		return fmt.Sprintf("nothing came by %s to %s: %s", m.Run.DueAt.UTC().Format("01-02 15:04"), filepath.Base(m.Run.Folder), m.Run.Title)
	case m.Run != nil && m.Run.Remind != "":
		s := fmt.Sprintf("reminder %s: %s", m.Run.DueAt.UTC().Format("01-02 15:04"), m.Run.Remind)
		if m.Run.Cause == routine.TriggerCatchUp {
			s += fmt.Sprintf(" (late, missed %d)", m.Run.Missed)
		}
		return s
	case m.Run != nil:
		s := fmt.Sprintf("routine %s: %s", m.Run.Status, m.Run.Title)
		if m.Run.Status == routine.StatusSkippedOverlap {
			s += " due " + m.Run.DueAt.UTC().Format("01-02 15:04")
		}
		if m.Run.Missed > 0 {
			s += fmt.Sprintf(" (missed %d)", m.Run.Missed)
		}
		if m.Run.Outcome != nil {
			s += " [" + how(m.Run.Outcome) + "]"
		}
		return s
	case m.Task != nil:
		return fmt.Sprintf("task %s: %s", m.Task.Phase, m.Task.Title)
	case m.Notice != nil:
		return "notice " + why(m.Notice)
	}
	return fmt.Sprintf("%s %s: %s", m.Kind, m.State, m.Text)
}

func how(o *engine.Outcome) string {
	s := fmt.Sprintf("outcome %s: %s", o.Phase, o.Summary)
	for _, e := range o.Unproven {
		s += fmt.Sprintf(" (%s %s)", e.Reason, cmp.Or(e.Path, e.Excerpt))
	}
	if o.Why != nil {
		s += why(o.Why)
	}
	return s
}

// why shows a notice by its kind and what comes with it.
func why(n *engine.Notice) string {
	s := string(n.Kind)
	for _, part := range []string{string(n.Problem), n.Title, n.Detail} {
		if part != "" {
			s += ": " + part
		}
	}
	if m := n.Memory; m != nil {
		s += fmt.Sprintf(": %s %s", m.Op, m.Content)
	}
	if o := n.Over; o != nil {
		s += fmt.Sprintf(": %s %d of %d", o.Limit, o.Used, o.Cap)
		for _, on := range o.On {
			s += fmt.Sprintf(", %s %s %d", on.What, on.Name, on.Tokens)
		}
		if o.Guessed > 0 {
			s += fmt.Sprintf(", guessed %d", o.Guessed)
		}
	}
	if len(n.Left) > 0 {
		s += " (left " + strings.Join(n.Left, ", ") + ")"
	}
	if len(n.Did) > 0 {
		s += " (did " + strings.Join(n.Did, ", ") + ")"
	}
	return s
}

// State gives what a whale is up to.
func (w *World) State(whaleID int64) engine.WhaleState {
	w.T.Helper()
	return w.Whale(whaleID).Status.State
}

// Whale gives a whale as the interface sees it.
func (w *World) Whale(whaleID int64) engine.Whale {
	w.T.Helper()
	all, err := w.Whales(context.Background(), true)
	if err != nil {
		w.T.Fatal(err)
	}
	for _, x := range all {
		if x.ID == whaleID {
			return x
		}
	}
	w.T.Fatalf("no whale %d", whaleID)
	return engine.Whale{}
}

// Waits gives the only thing that waits for the user.
func (w *World) Waits() engine.Ask {
	w.T.Helper()
	all, err := w.Waiting(context.Background())
	if err != nil {
		w.T.Fatal(err)
	}
	if len(all) != 1 {
		w.T.Fatalf("want one thing waiting for the user, got %+v", all)
	}
	return all[0]
}

// Forget has dsh lose a session.
func (w *World) Forget(session string) { w.disk.Forget(session) }
