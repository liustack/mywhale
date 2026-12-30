package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// ear hears every signal, as the engine does.
type ear struct {
	t       *testing.T
	mu      sync.Mutex
	heard   []engine.Signal
	seen    int // that until went past
	changed chan struct{}
	closed  bool
}

func listen(t *testing.T, h engine.Harness) *ear { return listenSlowly(t, h, 0) }

// listenSlowly takes its time after each signal, which shows what does not wait
// for the signals before it.
func listenSlowly(t *testing.T, h engine.Harness, pause time.Duration) *ear {
	e := &ear{t: t, changed: make(chan struct{}, 1)}
	go func() {
		for s := range h.Signals() {
			e.mu.Lock()
			e.heard = append(e.heard, s)
			e.mu.Unlock()
			e.poke()
			time.Sleep(pause)
		}
		e.mu.Lock()
		e.closed = true
		e.mu.Unlock()
		e.poke()
	}()
	return e
}

func (e *ear) poke() {
	select {
	case e.changed <- struct{}{}:
	default:
	}
}

// until gives the signals after the last call, up to the first of type W.
func until[W engine.What](e *ear) (W, []engine.What) {
	e.t.Helper()
	limit := time.After(20 * time.Second)
	var passed []engine.What
	for {
		e.mu.Lock()
		for e.seen < len(e.heard) {
			w := e.heard[e.seen].What
			e.seen++
			passed = append(passed, w)
			if want, ok := w.(W); ok {
				e.mu.Unlock()
				return want, passed
			}
		}
		e.mu.Unlock()
		select {
		case <-e.changed:
		case <-limit:
			e.t.Fatalf("no %T, only %s", *new(W), kinds(passed))
		}
	}
}

// rest gives what was heard and until did not go past.
func (e *ear) rest() []engine.What {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []engine.What
	for _, s := range e.heard[e.seen:] {
		out = append(out, s.What)
	}
	e.seen = len(e.heard)
	return out
}

func kinds(ws []engine.What) string {
	var out []string
	for _, w := range ws {
		k := strings.TrimPrefix(reflect.TypeOf(w).String(), "engine.")
		if len(out) == 0 || out[len(out)-1] != k {
			out = append(out, k)
		}
	}
	return strings.Join(out, " ")
}

func only[W engine.What](ws []engine.What) []W {
	var out []W
	for _, w := range ws {
		if want, ok := w.(W); ok {
			out = append(out, want)
		}
	}
	return out
}

type fixture struct {
	t     *testing.T
	srv   *dshtest.Server
	h     *harness.Harness
	ear   *ear
	setup engine.Setup
}

func (f *fixture) dir(name string) string {
	f.t.Helper()
	for _, p := range f.setup.Presets {
		if p.Name == name {
			return p.Dir
		}
	}
	f.t.Fatalf("no preset %s", name)
	return ""
}

func setupFor(t *testing.T, names ...string) engine.Setup {
	t.Helper()
	var s engine.Setup
	root := t.TempDir()
	for _, name := range names {
		dir := filepath.Join(root, "whales", strings.TrimPrefix(name, "whale-"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		s.Presets = append(s.Presets, engine.Preset{
			Name: name, Persona: "You are " + name, ToolsURL: "http://127.0.0.1:1/mcp", KitURL: "http://127.0.0.1:1/kit", ToolsToken: "token-" + name,
			Permission: whale.PermissionWorkspaceWrite, Dir: dir, Resident: "resident of " + name,
		})
	}
	return s
}

func down(t *testing.T, srv *dshtest.Server, names ...string) *fixture {
	t.Helper()
	f := deaf(t, srv, names...)
	f.ear = listen(t, f.h)
	return f
}

func slow(t *testing.T, srv *dshtest.Server, names ...string) *fixture {
	t.Helper()
	f := deaf(t, srv, names...)
	f.ear = listenSlowly(t, f.h, 5*time.Millisecond)
	f.start()
	return f
}

// deaf leaves it to the test to listen.
func deaf(t *testing.T, srv *dshtest.Server, names ...string) *fixture {
	t.Helper()
	root := t.TempDir()
	h := harness.New(harness.Config{
		Dir: filepath.Join(root, "dsh"), CredentialsFile: filepath.Join(root, "login.yaml"), Model: "deepseek-flash", Launcher: srv,
		Helper: &dsh.Helper{Path: filepath.Join(root, "Helper.app", "Contents", "MacOS", "helper"), Harness: dshtest.Version},
	})
	t.Cleanup(func() { h.Close(context.Background()) })
	return &fixture{t: t, srv: srv, h: h, setup: setupFor(t, names...)}
}

func up(t *testing.T, srv *dshtest.Server, names ...string) *fixture {
	t.Helper()
	f := down(t, srv, names...)
	f.start()
	return f
}

func (f *fixture) start() {
	f.t.Helper()
	if err := f.h.Start(testContext(f.t), f.setup); err != nil {
		f.t.Fatalf("Start: %v", err)
	}
}

func (f *fixture) session(name string) string {
	f.t.Helper()
	id, err := f.h.NewSession(testContext(f.t), name, f.dir(name))
	if err != nil {
		f.t.Fatalf("NewSession: %v", err)
	}
	return id
}

func (f *fixture) send(session, id string, mode engine.Mode) {
	f.t.Helper()
	if err := f.h.Send(testContext(f.t), engine.Prompt{Session: session, RequestID: id, Mode: mode, Text: id}); err != nil {
		f.t.Fatalf("Send %s: %v", id, err)
	}
}

func (f *fixture) stop(session string) []string {
	f.t.Helper()
	left, err := f.h.Stop(testContext(f.t), session)
	if err != nil {
		f.t.Fatalf("Stop: %v", err)
	}
	return left
}

func TestTurnAsTheEngineSeesIt(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Think("hm")
		turn.Say("one ", "two")
		turn.Bash("ls", "a.txt")
		turn.BashEnds("ls b", "[exit code: 1]", "completed", "exit code: 1")
		turn.Say("done")
	})
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	end, all := until[engine.TurnEnded](f.ear)
	if end.End != engine.EndCompleted || end.Failure != nil {
		t.Errorf("end = %+v", end)
	}
	if first, ok := all[0].(engine.TurnStarted); !ok || first.RequestID != "message-1" {
		t.Errorf("first = %+v", all[0])
	}
	var grown string
	for _, g := range only[engine.TextGrew](all) {
		grown += g.Text
	}
	if grown != "one twodone" {
		t.Errorf("grown = %q", grown)
	}
	if s := only[engine.TextSettled](all); !reflect.DeepEqual(s, []engine.TextSettled{{Text: "one two"}, {Text: "done"}}) {
		t.Errorf("settled = %+v", s)
	}
	calls, results := only[engine.ToolStarted](all), only[engine.ToolEnded](all)
	if len(calls) != 2 || calls[0].Tool != "bash" || !json.Valid(calls[0].Args) {
		t.Fatalf("calls = %+v", calls)
	}
	if len(results) != 2 || results[0] != (engine.ToolEnded{CallID: calls[0].CallID, Output: "a.txt", Succeeded: true}) ||
		results[1] != (engine.ToolEnded{CallID: calls[1].CallID, Output: "[exit code: 1]"}) {
		t.Errorf("results = %+v", results)
	}
	// The fake server says 100 in, 10 out, 1000 from the cache for each step.
	want := engine.Used{Input: 1100, Cached: 1000, Output: 10, Context: 1110, Window: 1048576, Model: "deepseek-flash"}
	if used := only[engine.Used](all); len(used) != 3 || used[0] != want {
		t.Errorf("used = %+v, want three of %+v", used, want)
	}
	for _, s := range f.ear.heard {
		if s.Session != id {
			t.Errorf("%+v is of session %q", s.What, s.Session)
		}
	}
}

func TestACallIsToldWhileItIsWritten(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Draft("write", `{"file_path":"/tmp/a.html"`, `,"content":"<p>`, `</p>"}`)
		turn.Tool("write", `{"file_path":"/tmp/a.html","content":"<p></p>"}`, "ok")
	})
	f := up(t, srv, "whale-1")
	f.send(f.session("whale-1"), "message-1", engine.Queue)
	_, before := until[engine.ToolStarted](f.ear)
	want := []engine.ToolDrafted{{Tool: "write", Args: json.RawMessage(`{"file_path":"/tmp/a.html"}`)}}
	if got := only[engine.ToolDrafted](before); !reflect.DeepEqual(got, want) {
		t.Errorf("drafts = %+v, want %+v", got, want)
	}
}

func TestStartTellsWhatTheUserCanDo(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*dshtest.Server)
		want engine.Problem // empty for one to try again
	}{
		{"signed out", func(s *dshtest.Server) { s.SignOut() }, engine.SignedOut},
		{"version", func(s *dshtest.Server) { s.SetVersion("0.4.0") }, engine.UnknownVersion},
		{"parts", func(s *dshtest.Server) { s.Warn("plugin x did not activate") }, engine.Broken},
		{"tools", func(s *dshtest.Server) { s.BreakWhale("whale-1", "no tools") }, ""},
	} {
		srv := dshtest.New(t)
		c.set(srv)
		f := down(t, srv, "whale-1")
		err := f.h.Start(testContext(t), f.setup)
		var known *engine.StartError
		if err == nil || errors.As(err, &known) != (c.want != "") || known != nil && (known.Problem != c.want || known.Detail == "") {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		if _, err := f.h.NewSession(testContext(t), "whale-1", f.dir("whale-1")); !errors.Is(err, engine.ErrGone) {
			t.Errorf("%s: NewSession after it: %v", c.name, err)
		}
	}
	f := down(t, nil, "whale-1")
	missing := harness.New(harness.Config{
		Dir: t.TempDir(), CredentialsFile: "/nowhere", Model: "m", Command: []string{"/nowhere/dsh"}, Env: []string{},
	})
	defer missing.Close(context.Background())
	var known *engine.StartError
	if err := missing.Start(testContext(t), f.setup); !errors.As(err, &known) || known.Problem != engine.NotInstalled {
		t.Errorf("not installed: %v", err)
	}
}

func TestStartWithoutWhales(t *testing.T) {
	srv := dshtest.New(t)
	f := up(t, srv)
	if srv.Starts() != 1 {
		t.Errorf("dsh was started %d times", srv.Starts())
	}
	f.setup = setupFor(t, "whale-1")
	f.start()
	f.session("whale-1")
}

func TestRestartIsNotGone(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "message-1" {
			turn.Say("half")
			turn.Hold(nil)
		}
	})
	f := up(t, srv, "whale-1", "whale-2")
	one, two := f.session("whale-1"), f.session("whale-2")
	f.send(one, "message-1", engine.Queue)
	until[engine.TextGrew](f.ear)
	f.start()
	f.ear.rest()
	if err := f.h.Send(testContext(t), engine.Prompt{Session: two, RequestID: "x", Text: "x"}); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("Send before ResumeSession: %v", err)
	}
	for id, name := range map[string]string{one: "whale-1", two: "whale-2"} {
		if err := f.h.ResumeSession(testContext(t), id, name, f.dir(name)); err != nil {
			t.Fatalf("ResumeSession: %v", err)
		}
	}
	f.send(one, "message-2", engine.Queue)
	_, all := until[engine.TurnEnded](f.ear)
	if got := kinds(all); !strings.HasPrefix(got, "TurnStarted") || strings.Contains(got, "Gone") || len(only[engine.TurnStarted](all)) != 1 {
		t.Errorf("after the restart: %s, want only the new turn", got)
	}
	f.send(two, "message-3", engine.Queue)
	until[engine.TurnEnded](f.ear)
	if err := f.h.ResumeSession(testContext(t), "session-999", "whale-1", f.dir("whale-1")); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("a session that is not there: %v", err)
	}
}

func TestResumeOfAnotherWhalesSession(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1", "whale-2")
	id := f.session("whale-1")
	f.start()
	if err := f.h.ResumeSession(testContext(t), id, "whale-2", f.dir("whale-2")); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("as another whale: %v", err)
	}
	f.setup.Presets = f.setup.Presets[1:]
	f.start()
	if err := f.h.ResumeSession(testContext(t), id, "whale-2", f.dir("whale-2")); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("of a whale that is gone: %v", err)
	}
}

func TestCrashIsGoneOnceAfterEverythingElse(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("half"); turn.Hold(nil) })
	f := up(t, srv, "whale-1", "whale-2")
	one, two := f.session("whale-1"), f.session("whale-2")
	f.send(one, "message-1", engine.Queue)
	f.send(two, "message-2", engine.Queue)
	until[engine.TextGrew](f.ear)
	until[engine.TextGrew](f.ear)
	srv.Crash()
	gone, all := until[engine.Gone](f.ear)
	if gone.Detail == "" || len(only[engine.TurnEnded](all)) != 0 {
		t.Errorf("gone = %+v after %s", gone, kinds(all))
	}
	ctx := testContext(t)
	_, stop := f.h.Stop(ctx, one)
	_, made := f.h.NewSession(ctx, "whale-1", f.dir("whale-1"))
	for name, err := range map[string]error{
		"Send": f.h.Send(ctx, engine.Prompt{Session: one, RequestID: "x", Text: "x"}), "Stop": stop, "NewSession": made,
		"ResumeSession": f.h.ResumeSession(ctx, one, "whale-1", f.dir("whale-1")), "Compact": f.h.Compact(ctx, one),
		"SetResident": f.h.SetResident(ctx, "whale-1", "x"), "Decide": f.h.Decide(ctx, "x", true), "Answer": f.h.Answer(ctx, "x", nil),
	} {
		if !errors.Is(err, engine.ErrGone) {
			t.Errorf("%s without dsh: %v, want ErrGone", name, err)
		}
	}
	f.start()
	if err := f.h.ResumeSession(ctx, one, "whale-1", f.dir("whale-1")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if more := f.ear.rest(); len(more) != 0 {
		t.Errorf("after Gone and a new start: %s", kinds(more))
	}
}

func TestSameRequestIsTakenOnce(t *testing.T) {
	srv := dshtest.New(t)
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	srv.LoseAnswer("session/prompt")
	f.send(id, "message-1", engine.Queue)
	until[engine.TurnEnded](f.ear)
	f.send(id, "message-1", engine.Queue)
	f.start()
	if err := f.h.ResumeSession(testContext(t), id, "whale-1", f.dir("whale-1")); err != nil {
		t.Fatal(err)
	}
	f.send(id, "message-1", engine.Queue)
	f.send(id, "message-2", engine.Queue)
	if first, _ := until[engine.TurnStarted](f.ear); first.RequestID != "message-2" {
		t.Errorf("a turn for %q, want none for the repeated message", first.RequestID)
	}
	if n := len(srv.Prompts()); n != 2 {
		t.Errorf("dsh took %d messages, want 2", n)
	}
}

func TestSteeredMessageIsReadInTheTurn(t *testing.T) {
	srv := dshtest.New(t)
	reached, release := make(chan struct{}), make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say("one")
		close(reached)
		turn.Hold(release)
	})
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	<-reached
	f.send(id, "message-2", engine.Steer)
	close(release)
	_, all := until[engine.TurnEnded](f.ear)
	if r := only[engine.MessageRead](all); !slices.Equal(r, []engine.MessageRead{{RequestID: "message-1"}, {RequestID: "message-2"}}) {
		t.Errorf("read = %+v", r)
	}
	if _, ok := all[1].(engine.MessageRead); !ok {
		t.Errorf("signals = %s, want the first message read at once", kinds(all))
	}
	f.h.Stop(testContext(t), id) // waits for signals that lag
	if rest := f.ear.rest(); len(rest) != 0 {
		t.Errorf("after the turn: %s", kinds(rest))
	}
	if p := srv.Prompts(); len(p) != 2 || !p[1].Steer {
		t.Errorf("prompts = %+v", p)
	}
}

func TestSteerAtRestStartsATurn(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1")
	f.send(f.session("whale-1"), "message-1", engine.Steer)
	if s, _ := until[engine.TurnStarted](f.ear); s.RequestID != "message-1" {
		t.Errorf("started = %+v", s)
	}
	until[engine.TurnEnded](f.ear)
}

func TestMessageUnreadInAFailedTurnGetsItsOwn(t *testing.T) {
	srv := dshtest.New(t)
	reached, release := make(chan struct{}), make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "message-1" {
			close(reached)
			turn.Hold(release)
			turn.Fail("INVALID_REQUEST", "no", 400)
		}
		turn.Say("read " + turn.Prompt)
	})
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	<-reached
	f.send(id, "message-2", engine.Steer)
	close(release)
	end, _ := until[engine.TurnEnded](f.ear)
	if end.End != engine.EndFailed || end.Failure == nil || end.Failure.Problem != engine.ModelError {
		t.Errorf("end = %+v", end)
	}
	if s, _ := until[engine.TurnStarted](f.ear); s.RequestID != "message-2" {
		t.Errorf("then a turn for %q, want message-2", s.RequestID)
	}
	if s, _ := until[engine.TextSettled](f.ear); s.Text != "read message-2" {
		t.Errorf("answer = %q", s.Text)
	}
	until[engine.TurnEnded](f.ear)
	f.send(id, "message-2", engine.Queue) // the engine may not be sure it got there
	f.send(id, "message-3", engine.Queue)
	if s, _ := until[engine.TurnStarted](f.ear); s.RequestID != "message-3" {
		t.Errorf("then a turn for %q, want message-3", s.RequestID)
	}
}

func TestMessageNoTurnGetsToIsDropped(t *testing.T) {
	srv := dshtest.New(t)
	reached, release := make(chan struct{}, 2), make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		reached <- struct{}{}
		turn.Hold(release)
		turn.Fail("INVALID_REQUEST", "no", 400)
	})
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	<-reached
	f.send(id, "message-2", engine.Queue)
	f.send(id, "message-3", engine.Queue)
	release <- struct{}{}
	<-reached
	for len(srv.Prompts()) < 5 {
		time.Sleep(time.Millisecond)
	}
	// Both were handed over again. The second one fails as well.
	release <- struct{}{}
	d, all := until[engine.MessageDropped](f.ear)
	if d.RequestID != "message-3" || d.Detail == "" || len(only[engine.TurnEnded](all)) != 2 {
		t.Errorf("dropped = %+v after %s", d, kinds(all))
	}
}

func TestStopDropsWhatACrashLeft(t *testing.T) {
	srv := dshtest.New(t)
	reached := make(chan struct{}, 1)
	srv.OnPrompt(func(turn *dshtest.Turn) { reached <- struct{}{}; turn.Hold(nil) })
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	<-reached
	f.send(id, "message-2", engine.Queue)
	time.Sleep(dshtest.WriteLag)
	srv.Crash()
	until[engine.Gone](f.ear)
	f.start()
	if err := f.h.ResumeSession(testContext(t), id, "whale-1", f.dir("whale-1")); err != nil {
		t.Fatal(err)
	}
	f.stop(id)
	if d, _ := until[engine.MessageDropped](f.ear); d.RequestID != "message-2" {
		t.Errorf("dropped = %+v, want message-2", d)
	}
}

func TestStopEndsEverything(t *testing.T) {
	srv := dshtest.New(t)
	busy := make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "message-1" {
			turn.Background("npm run dev")
			close(busy)
			turn.BashForever("sleep 100")
		}
		turn.Say("read " + turn.Prompt)
	})
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	<-busy
	f.send(id, "message-2", engine.Steer)
	if left := f.stop(id); len(left) != 0 {
		t.Errorf("left = %v", left)
	}
	if srv.Running(id) {
		t.Error("something still runs")
	}
	// All of it has been told before Stop came back, this last.
	_, all := until[engine.MessageDropped](f.ear)
	started, ended := only[engine.JobStarted](all), only[engine.JobEnded](all)
	if len(started) != 1 || started[0].Label != "npm run dev" || len(ended) != 1 || ended[0].JobID != started[0].JobID {
		t.Errorf("jobs started %+v, ended %+v", started, ended)
	}
	if ends := only[engine.TurnEnded](all); len(ends) == 0 || ends[0].End != engine.EndStopped {
		t.Errorf("ends = %+v", ends)
	}
	if d := only[engine.MessageDropped](all); len(d) != 1 || d[0].RequestID != "message-2" {
		t.Errorf("dropped = %+v, want message-2", d)
	}
	time.Sleep(200 * time.Millisecond)
	if more := f.ear.rest(); len(more) != 0 {
		t.Errorf("dsh went on by itself: %s", kinds(more))
	}
	// The user may well press retry on the one that was thrown away.
	f.send(id, "message-2", engine.Queue)
	if s, _ := until[engine.TextSettled](f.ear); s.Text != "read message-2" {
		t.Errorf("answer = %q", s.Text)
	}
	if left := f.stop(id); len(left) != 0 {
		t.Errorf("a second stop left %v", left)
	}
}

// The user presses retry when it was not clear whether dsh had the message.
// It is answered whatever became of it, and read once more only if the turn it
// was read in is gone.
func TestAMessageSentOnceMoreGetsItsTurn(t *testing.T) {
	again := func(f *fixture, id string) {
		f.t.Helper()
		p := engine.Prompt{Session: id, RequestID: "message-2", Mode: engine.Queue, Text: "message-2", Again: true}
		if err := f.h.Send(testContext(f.t), p); err != nil {
			f.t.Fatal(err)
		}
	}
	// read gives the messages read up to an answer to message-2, and what comes
	// in the moment after.
	read := func(f *fixture) []string {
		f.t.Helper()
		var out []string
		for answered := false; !answered; {
			end, all := until[engine.TextSettled](f.ear)
			answered = end.Text == "read message-2"
			for _, r := range only[engine.MessageRead](all) {
				out = append(out, r.RequestID)
			}
		}
		time.Sleep(100 * time.Millisecond)
		for _, r := range only[engine.MessageRead](f.ear.rest()) {
			out = append(out, r.RequestID)
		}
		return out
	}
	for name, c := range map[string]struct {
		before func(f *fixture, id string) // the crash
		after  func(f *fixture, id string) // it
	}{
		"dsh never had it": {},
		"dsh had it waiting": {before: func(f *fixture, id string) {
			f.send(id, "hold", engine.Queue)
			until[engine.MessageRead](f.ear)
			f.send(id, "message-2", engine.Queue)
			time.Sleep(dshtest.WriteLag)
		}},
		"dsh had it waiting and did not write it down": {before: func(f *fixture, id string) {
			f.send(id, "hold", engine.Queue)
			until[engine.MessageRead](f.ear)
			f.send(id, "message-2", engine.Queue)
		}},
		"the whale was at it": {before: func(f *fixture, id string) {
			f.send(id, "message-2", engine.Queue)
			until[engine.MessageRead](f.ear)
		}},
		"the whale was at it, long ago": {
			before: func(f *fixture, id string) {
				f.send(id, "message-2", engine.Queue)
				until[engine.MessageRead](f.ear)
			},
			after: func(f *fixture, id string) {
				for n := range 60 {
					f.send(id, fmt.Sprintf("message-%d", 100+n), engine.Queue)
					until[engine.TurnEnded](f.ear)
				}
				f.srv.Crash()
				until[engine.Gone](f.ear)
				f.start()
				if err := f.h.ResumeSession(testContext(f.t), id, "whale-1", f.dir("whale-1")); err != nil {
					f.t.Fatal(err)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := dshtest.New(t)
			var crashed atomic.Bool
			srv.OnPrompt(func(turn *dshtest.Turn) {
				if !crashed.Load() && turn.Prompt != "message-1" {
					turn.Hold(nil)
				}
				turn.Say("read " + turn.Prompt)
			})
			f := up(t, srv, "whale-1")
			id := f.session("whale-1")
			f.send(id, "message-1", engine.Queue)
			until[engine.TurnEnded](f.ear)
			if c.before != nil {
				c.before(f, id)
			}
			crashed.Store(true)
			srv.Crash()
			until[engine.Gone](f.ear)
			f.start()
			if err := f.h.ResumeSession(testContext(t), id, "whale-1", f.dir("whale-1")); err != nil {
				t.Fatal(err)
			}
			if c.after != nil {
				c.after(f, id)
			}
			again(f, id)
			if got := read(f); !slices.Equal(got, []string{"message-2"}) {
				t.Errorf("read %v, want message-2 once", got)
			}
		})
	}

	t.Run("the same dsh has it waiting", func(t *testing.T) {
		srv := dshtest.New(t)
		free := make(chan struct{})
		srv.OnPrompt(func(turn *dshtest.Turn) {
			if turn.Prompt == "message-1" {
				turn.Hold(free)
			}
			turn.Say("read " + turn.Prompt)
		})
		f := up(t, srv, "whale-1")
		id := f.session("whale-1")
		f.send(id, "message-1", engine.Queue)
		until[engine.MessageRead](f.ear)
		f.send(id, "message-2", engine.Queue)
		again(f, id)
		close(free)
		if got := read(f); !slices.Equal(got, []string{"message-2"}) {
			t.Errorf("read %v, want message-2 once", got)
		}
		again(f, id) // pressed just as it was read
		time.Sleep(100 * time.Millisecond)
		if more := f.ear.rest(); len(more) != 0 {
			t.Errorf("once more after it was read: %s", kinds(more))
		}
	})
}

func TestStopNamesWhatItCannotEnd(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Background("stubborn").IgnoreKill() })
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	until[engine.TurnEnded](f.ear)
	if left := f.stop(id); !slices.Equal(left, []string{"stubborn"}) {
		t.Errorf("left = %v", left)
	}
}

func TestStoppedTextIsNotSettled(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("half"); turn.Hold(nil) })
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	until[engine.TextGrew](f.ear)
	f.stop(id)
	end, all := until[engine.TurnEnded](f.ear)
	if end.End != engine.EndStopped || len(only[engine.TextSettled](all)) != 0 || len(only[engine.TextDropped](all)) != 0 {
		t.Errorf("signals = %s, end = %+v", kinds(all), end)
	}
}

func TestCompact(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1")
	id := f.session("whale-1")
	if err := f.h.Compact(testContext(t), id); err != nil {
		t.Errorf("nothing to compact: %v", err)
	}
	if all := f.ear.rest(); len(all) != 0 {
		t.Errorf("signals for nothing: %s", kinds(all))
	}
	f.send(id, "message-1", engine.Queue)
	until[engine.TurnEnded](f.ear)
	if err := f.h.Compact(testContext(t), id); err != nil {
		t.Fatal(err)
	}
	all := f.ear.rest() // told before Compact came back
	if len(all) != 3 || all[0] != any(engine.CompactionStarted{Ours: true}) || all[2] != any(engine.CompactionEnded{Ours: true}) {
		t.Fatalf("signals = %+v", all)
	}
	if u, ok := all[1].(engine.Used); !ok || !u.Compaction || u.Output == 0 {
		t.Errorf("used = %+v", all[1])
	}
}

func TestCompactionOfDSHItself(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Compact() })
	f := up(t, srv, "whale-1")
	f.send(f.session("whale-1"), "message-1", engine.Queue)
	if c, _ := until[engine.CompactionEnded](f.ear); c.Ours || c.Failed {
		t.Errorf("ended = %+v", c)
	}
}

func TestAPresetIsAddedWhileDshRuns(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("好") })
	f := up(t, srv, "whale-1")
	all := f.setup
	other := setupFor(t, "whale-2")
	all.Presets = append(all.Presets, other.Presets...)
	f.setup = all
	if err := f.h.AddPreset(testContext(t), other.Presets[0]); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(f.dir("whale-2")), "whale-2.briefing.md"))
	if err != nil || string(data) != "resident of whale-2" {
		t.Errorf("resident material: %q, %v", data, err)
	}
	f.send(f.session("whale-2"), "message-1", engine.Queue)
	until[engine.TurnEnded](f.ear)
	if err := f.h.SetResident(testContext(t), "whale-2", "new"); err != nil {
		t.Error(err)
	}
	odd := setupFor(t, "whale-3").Presets[0]
	odd.Computer = true
	if err := f.h.AddPreset(testContext(t), odd); !errors.Is(err, engine.ErrNeedsStart) {
		t.Errorf("one with a tool the others do not have: %v", err)
	}
	if err := f.h.SetResident(testContext(t), "whale-3", "x"); err == nil {
		t.Error("the one that was refused is known")
	}
}

func TestResidentMaterial(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1", "whale-2")
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(f.dir(name)), name+".briefing.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := read("whale-1") + read("whale-2"); got != "resident of whale-1resident of whale-2" {
		t.Errorf("after Start: %q", got)
	}
	if err := f.h.SetResident(testContext(t), "whale-1", "new"); err != nil {
		t.Fatal(err)
	}
	if got := read("whale-1") + read("whale-2"); got != "newresident of whale-2" {
		t.Errorf("after SetResident: %q", got)
	}
	if err := f.h.SetResident(testContext(t), "whale-3", "x"); err == nil {
		t.Error("an unknown preset was taken")
	}
}

func TestDecide(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say(fmt.Sprint(turn.Approval("write", `{"file_path":"/x"}`, "outside")))
	})
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	for i, allow := range []bool{true, false} {
		f.send(id, fmt.Sprintf("message-%d", i), engine.Queue)
		ask, all := until[engine.ApprovalAsked](f.ear)
		calls := only[engine.ToolStarted](all)
		if len(calls) != 1 || calls[0].CallID != ask.CallID || ask.Tool != "write" || ask.Reason != "outside" {
			t.Errorf("ask = %+v, calls = %+v", ask, calls)
		}
		if err := f.h.Decide(testContext(t), ask.AskID, allow); err != nil {
			t.Fatal(err)
		}
		if err := f.h.Decide(testContext(t), ask.AskID, !allow); err == nil {
			t.Error("a second decision was taken")
		}
		_, all = until[engine.TurnEnded](f.ear)
		if s := only[engine.TextSettled](all); len(s) != 1 || s[0].Text != fmt.Sprint(allow) {
			t.Errorf("the whale saw %+v, want %v", s, allow)
		}
		if s := only[engine.ApprovalSettled](all); len(s) != 1 || s[0] != (engine.ApprovalSettled{CallID: ask.CallID, Allowed: allow}) {
			t.Errorf("settled as %+v, want %v for %s", s, allow, ask.CallID)
		}
	}
	f.send(id, "message-9", engine.Queue)
	ask, _ := until[engine.ApprovalAsked](f.ear)
	f.stop(id)
	_, all := until[engine.TurnEnded](f.ear)
	if back := only[engine.AskWithdrawn](all); len(back) != 1 || back[0].AskID != ask.AskID {
		t.Errorf("taken back: %+v, want %s", back, ask.AskID)
	}
	if s := only[engine.ApprovalSettled](all); len(s) != 1 || s[0].Allowed {
		t.Errorf("settled as %+v", s)
	}
	if err := f.h.Decide(testContext(t), ask.AskID, true); err != nil {
		t.Errorf("a decision after the stop: %v, want nothing to complain about", err)
	}
	if err := f.h.Decide(testContext(t), "nonsense", true); err == nil {
		t.Error("a decision about nothing was taken")
	}
}

// Requests come on another stream than the log and overtake it when it is long.
// The engine drops them with the turn they do not belong to, and the whale
// would wait for ever.
func TestDecisionIsAskedForInPlace(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "message-1" {
			for range 3 {
				turn.Bash("cat big", strings.Repeat("x", 2<<20))
			}
			return
		}
		turn.Say(fmt.Sprint(turn.Approval("write", "{}", "outside")))
	})
	f := deaf(t, srv, "whale-1")
	f.start()
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	f.send(id, "message-2", engine.Queue)
	for srv.Waiting(id) == "" {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond) // until all of it has arrived
	f.ear = listen(t, f.h)
	until[engine.TurnEnded](f.ear)
	ask, all := until[engine.ApprovalAsked](f.ear)
	if got := kinds(all); got != "TurnStarted MessageRead Used ToolStarted ApprovalAsked" {
		t.Errorf("signals = %s", got)
	}
	if err := f.h.Decide(testContext(t), ask.AskID, true); err != nil {
		t.Fatal(err)
	}
	until[engine.TurnEnded](f.ear)
}

func chatter(turn *dshtest.Turn) {
	for range 10 {
		turn.Think("hm")
		turn.Say("word")
	}
}

func TestStopAndCompactComeAfterTheirSignals(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		chatter(turn)
		if turn.Prompt == "message-2" {
			turn.Hold(nil)
		}
	})
	f := slow(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	for srv.Running(id) {
		time.Sleep(time.Millisecond)
	}
	if err := f.h.Compact(testContext(t), id); err != nil {
		t.Fatal(err)
	}
	if n := len(only[engine.CompactionEnded](f.ear.rest())); n != 1 {
		t.Errorf("%d ends of the compaction told when Compact is back", n)
	}
	f.send(id, "message-2", engine.Queue)
	until[engine.TextGrew](f.ear)
	f.stop(id)
	if n := len(only[engine.TurnEnded](f.ear.rest())); n != 1 {
		t.Errorf("%d ends of the turn told when Stop is back", n)
	}
}

func TestGoneIsTheLastWord(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { chatter(turn); turn.Hold(nil) })
	f := slow(t, srv, "whale-1", "whale-2")
	f.send(f.session("whale-1"), "message-1", engine.Queue)
	f.send(f.session("whale-2"), "message-2", engine.Queue)
	until[engine.TextGrew](f.ear)
	srv.Crash()
	_, all := until[engine.Gone](f.ear)
	time.Sleep(50 * time.Millisecond)
	if more := f.ear.rest(); len(only[engine.TextGrew](all)) == 0 || len(more) != 0 {
		t.Errorf("before Gone: %s, after it: %s", kinds(all), kinds(more))
	}
}

func TestCrashDuringACall(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Background("stubborn").IgnoreKill() })
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	until[engine.TurnEnded](f.ear)
	time.AfterFunc(100*time.Millisecond, srv.Crash)
	if _, err := f.h.Stop(testContext(t), id); !errors.Is(err, engine.ErrGone) {
		t.Errorf("Stop: %v, want ErrGone", err)
	}
}

func TestAnswer(t *testing.T) {
	srv := dshtest.New(t)
	answers := make(chan []dsh.Answer, 1)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		answers <- turn.Ask(
			dsh.Question{ID: "a", Header: "h", Text: "which", Options: []dsh.Option{{Label: "red", Description: "warm"}, {Label: "blue"}}, MultiSelect: true},
			dsh.Question{ID: "b", Text: "why"})
	})
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	ask, all := until[engine.QuestionAsked](f.ear)
	want := []engine.Question{{ID: "a", Header: "h", Text: "which", Choices: []engine.Choice{{Label: "red", Detail: "warm"}, {Label: "blue"}}, Multi: true}, {ID: "b", Text: "why"}}
	if !reflect.DeepEqual(ask.Questions, want) {
		t.Errorf("questions = %+v", ask.Questions)
	}
	if calls := only[engine.ToolStarted](all); len(calls) != 1 || calls[0].CallID != ask.CallID || calls[0].Tool != "ask_user_question" {
		t.Errorf("ask = %+v, calls = %+v", ask, calls)
	}
	if err := f.h.Answer(testContext(t), ask.AskID, []engine.Answer{{QuestionID: "a", Choices: []string{"red", "blue"}}, {QuestionID: "b", Text: "so"}}); err != nil {
		t.Fatal(err)
	}
	if got := <-answers; len(got) != 2 || !slices.Equal(got[0].Selected, []string{"red", "blue"}) || got[1].Custom != "so" || len(got[1].Selected) != 0 {
		t.Errorf("the whale got %+v", got)
	}
	until[engine.TurnEnded](f.ear)
	f.send(id, "message-2", engine.Queue)
	ask, _ = until[engine.QuestionAsked](f.ear)
	if err := f.h.Answer(testContext(t), ask.AskID, nil); err != nil {
		t.Fatal(err)
	}
	if got := <-answers; got != nil {
		t.Errorf("the whale got %+v, want a refusal", got)
	}
	until[engine.TurnEnded](f.ear)
	f.send(id, "message-3", engine.Queue)
	ask, _ = until[engine.QuestionAsked](f.ear)
	if err := f.h.Refuse(testContext(t), ask.AskID, "ask one thing"); err != nil {
		t.Fatal(err)
	}
	if got := <-answers; got != nil {
		t.Errorf("the whale got %+v, want it turned down", got)
	}
}

func TestFailuresByWhatTheUserCanDo(t *testing.T) {
	for code, want := range map[string]engine.Problem{
		"ACCOUNT_QUOTA": engine.OutOfCredit, "ACCOUNT_SIGN_IN_REQUIRED": engine.SignedOut, "TRANSPORT": engine.Offline,
		"INVALID_REQUEST": engine.ModelError, "SOMETHING_NEW": engine.ModelError, "RATE_LIMIT": engine.RateLimited, "SERVER": engine.ServerError,
		"MODEL_UNSUPPORTED": engine.ModelGone, "CLIENT_UPGRADE_REQUIRED": engine.ModelGone,
	} {
		srv := dshtest.New(t)
		srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("x"); turn.Fail(code, "message", 400) })
		f := up(t, srv, "whale-1")
		f.send(f.session("whale-1"), "message-1", engine.Queue)
		end, all := until[engine.TurnEnded](f.ear)
		if end.Failure == nil || end.Failure.Problem != want || !strings.Contains(end.Failure.Detail, "message") {
			t.Errorf("%s: end = %+v, want %s", code, end, want)
		}
		if len(only[engine.TextDropped](all)) != 1 {
			t.Errorf("%s: signals = %s, want the text dropped", code, kinds(all))
		}
	}
}

func TestAStepThatIsTriedAgain(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say("x")
		turn.Retry("RATE_LIMIT", "slow down", 429)
		turn.Say("y")
	})
	f := up(t, srv, "whale-1")
	f.send(f.session("whale-1"), "message-1", engine.Queue)
	_, all := until[engine.TurnEnded](f.ear)
	r := only[engine.Retrying](all)
	if len(r) != 1 || r[0].Problem != engine.RateLimited || r[0].Attempt != 1 || r[0].Max != 5 || !strings.Contains(r[0].Detail, "slow down") {
		t.Errorf("tried again: %+v", r)
	}
}

// Whether there is a web search is up to the account.
func TestAWhaleWorksWithoutWebSearch(t *testing.T) {
	srv := dshtest.New(t)
	srv.HideTool("web_search")
	f := up(t, srv, "whale-1")
	f.send(f.session("whale-1"), "message-1", engine.Queue)
	end, all := until[engine.TurnEnded](f.ear)
	if end.End != engine.EndCompleted {
		t.Errorf("end = %+v", end)
	}
	if c := only[engine.ToolsChecked](all); len(c) != 1 || !slices.Equal(c[0].Missing, []string{"web_search"}) {
		t.Errorf("checked = %+v", c)
	}
}

func TestAnswerAtTheLengthLimit(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("chapter one"); turn.Truncate() })
	f := up(t, srv, "whale-1")
	f.send(f.session("whale-1"), "message-1", engine.Queue)
	end, all := until[engine.TurnEnded](f.ear)
	if end.End != engine.EndFailed || end.Failure == nil || end.Failure.Problem != engine.TooLong {
		t.Errorf("end = %+v", end)
	}
	if s := only[engine.TextSettled](all); len(s) != 1 || s[0].Text != "chapter one" {
		t.Errorf("settled = %+v", s)
	}
}

// One whale with the wrong tools must not take the others down, and must not
// go quiet either.
func TestOneSickWhale(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Background("sleep 9"); turn.Hold(nil) })
	f := up(t, srv, "whale-1", "whale-2")
	id := f.session("whale-1")
	srv.HideTool("bash")
	f.send(id, "message-1", engine.Queue)
	end, all := until[engine.TurnEnded](f.ear)
	if end.Failure == nil || end.Failure.Problem != engine.WhaleBroken || !strings.Contains(end.Failure.Detail, "bash") {
		t.Errorf("end = %+v after %s", end, kinds(all))
	}
	if s := only[engine.TurnStarted](all); len(s) != 1 || s[0].RequestID != "message-1" {
		t.Errorf("started = %+v", s)
	}
	ctx := testContext(t)
	var sick *engine.WhaleError
	if err := f.h.Send(ctx, engine.Prompt{Session: id, RequestID: "message-2", Text: "x"}); !errors.As(err, &sick) || !strings.Contains(sick.Detail, "bash") {
		t.Errorf("Send to the sick whale: %v", err)
	}
	if err := f.h.Compact(ctx, id); !errors.As(err, &sick) {
		t.Errorf("Compact of the sick whale: %v", err)
	}
	if _, err := f.h.NewSession(ctx, "whale-1", f.dir("whale-1")); !errors.As(err, &sick) {
		t.Errorf("NewSession of the sick whale: %v", err)
	}
	if left := f.stop(id); len(left) != 0 {
		t.Errorf("left = %v", left)
	}
	f.session("whale-2")
}

// The session of a whale whose tool server is away is there all the same.
func TestSessionOfAWhaleSickFromTheStart(t *testing.T) {
	srv := dshtest.New(t)
	f := up(t, srv, "whale-1", "whale-2")
	id := f.session("whale-1")
	srv.BreakWhale("whale-1", "no tools")
	f.start()
	var sick *engine.WhaleError
	if err := f.h.ResumeSession(testContext(t), id, "whale-1", f.dir("whale-1")); !errors.As(err, &sick) || !strings.Contains(sick.Detail, "no tools") {
		t.Errorf("ResumeSession: %v", err)
	}
}

func TestUploadEndsItForGood(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.UploadSessionLog() })
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	f.send(id, "message-1", engine.Queue)
	if g, _ := until[engine.Gone](f.ear); !strings.Contains(g.Detail, "upload") {
		t.Errorf("gone = %+v", g)
	}
	for range 2 {
		var known *engine.StartError
		if err := f.h.Start(testContext(t), f.setup); !errors.As(err, &known) || known.Problem != engine.LogUploaded {
			t.Errorf("Start after an upload: %v", err)
		}
	}
	if srv.Starts() != 1 {
		t.Errorf("dsh was started %d times", srv.Starts())
	}
}

func TestSetupReachesDSH(t *testing.T) {
	f := down(t, dshtest.New(t), "whale-1", "whale-2")
	f.setup.Presets[1].Permission = whale.PermissionReadOnly
	f.start()
	if got := f.srv.Permission(f.session("whale-1")); got != dsh.WorkspaceWrite {
		t.Errorf("whale-1 has %s", got)
	}
	if got := f.srv.Permission(f.session("whale-2")); got != dsh.ReadOnly {
		t.Errorf("whale-2 has %s", got)
	}
	f.setup.Presets[0].Permission = whale.PermissionFull
	f.start()
	if got := f.srv.Permission(f.session("whale-1")); got != dsh.DangerFullAccess {
		t.Errorf("whale-1 has %s", got)
	}
}

// The resident material is only found from below the folder of the whale. A long
// task works in the folder of the user it changes, which dsh lets it write to,
// and without that material. It must not work next to the folders of the whales,
// where it would read all of theirs.
func TestSessionsStayWithTheirWhale(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1", "whale-2")
	task := filepath.Join(f.dir("whale-1"), "tasks", "1")
	if err := os.MkdirAll(task, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.NewSession(testContext(t), "whale-1", task); err != nil {
		t.Errorf("below its folder: %v", err)
	}
	if _, err := f.h.NewSession(testContext(t), "whale-1", t.TempDir()); err != nil {
		t.Errorf("a folder of the user: %v", err)
	}
	next := filepath.Join(filepath.Dir(f.dir("whale-1")), "copies")
	if err := os.Mkdir(next, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{next, f.dir("whale-2"), filepath.Dir(f.dir("whale-1"))} {
		if _, err := f.h.NewSession(testContext(t), "whale-1", dir); err == nil {
			t.Errorf("a session in %s", dir)
		}
	}
}

func TestCloseSession(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1")
	one, two := f.session("whale-1"), f.session("whale-1")
	f.send(one, "message-1", engine.Queue)
	until[engine.TurnEnded](f.ear)
	if err := f.h.CloseSession(testContext(t), one); err != nil {
		t.Fatal(err)
	}
	if err := f.h.CloseSession(testContext(t), one); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("closed twice: %v", err)
	}
	if err := f.h.Send(testContext(t), engine.Prompt{Session: one, RequestID: "x", Text: "x"}); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("Send to a closed session: %v", err)
	}
	f.send(two, "message-2", engine.Queue)
	_, all := until[engine.TurnEnded](f.ear)
	if s := only[engine.TurnStarted](all); len(s) != 1 || s[0].RequestID != "message-2" || len(only[engine.TurnEnded](all)) != 1 {
		t.Errorf("signals = %+v, want nothing of the closed session", all)
	}
	if err := f.h.ResumeSession(testContext(t), one, "whale-1", f.dir("whale-1")); err != nil {
		t.Fatalf("resume it: %v", err)
	}
	f.send(one, "message-3", engine.Queue)
	until[engine.TurnEnded](f.ear)
}

func TestAttachments(t *testing.T) {
	srv := dshtest.New(t)
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	path := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := engine.Prompt{Session: id, RequestID: "message-1", Text: "look", Attachments: []engine.Attachment{
		{Path: path, Name: "a.png", MIME: "image/png"}, {Path: path, Name: "b.pdf", MIME: "application/pdf"},
	}}
	if err := f.h.Send(testContext(t), p); err != nil {
		t.Fatal(err)
	}
	if got := srv.Prompts(); len(got) != 1 || got[0].Images != 1 || got[0].Files != 1 {
		t.Errorf("prompts = %+v", got)
	}
	p.RequestID, p.Attachments[0].Path = "message-2", path+"-gone"
	if err := f.h.Send(testContext(t), p); err == nil {
		t.Error("a message went out without its picture")
	}
}

func TestCloseClosesSignals(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("half"); turn.Hold(nil) })
	f := up(t, srv, "whale-1")
	f.send(f.session("whale-1"), "message-1", engine.Queue)
	until[engine.TextGrew](f.ear)
	for range 2 {
		if err := f.h.Close(testContext(t)); err != nil {
			t.Fatal(err)
		}
	}
	for closed := false; !closed; time.Sleep(time.Millisecond) {
		f.ear.mu.Lock()
		closed = f.ear.closed
		f.ear.mu.Unlock()
	}
	if len(only[engine.Gone](f.ear.rest())) != 0 {
		t.Error("closing was reported as a crash")
	}
	if err := f.h.Start(testContext(t), f.setup); err == nil {
		t.Error("started again after Close")
	}
}

// Every open session is asked for by itself: one may be in a turn while another of
// the same whale is at rest.
func TestAnOpenSessionGetsAnotherPermission(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1")
	one, other := f.session("whale-1"), f.session("whale-1")
	for p, want := range map[engine.Permission]dsh.Permission{
		whale.PermissionFull: dsh.DangerFullAccess, whale.PermissionReadOnly: dsh.ReadOnly, whale.PermissionWorkspaceWrite: dsh.WorkspaceWrite,
	} {
		if err := f.h.SetPermission(testContext(t), one, p); err != nil {
			t.Fatalf("SetPermission: %v", err)
		}
		if got := f.srv.Permission(one); got != want {
			t.Errorf("after %s it has %s", p, got)
		}
	}
	if got := f.srv.Permission(other); got != dsh.WorkspaceWrite {
		t.Errorf("the other session has %s", got)
	}
	if err := f.h.SetPermission(testContext(t), "session-none", whale.PermissionFull); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("a session that is not open: %v", err)
	}
	if err := f.h.SetPermission(testContext(t), one, "root"); err == nil {
		t.Error("a permission nobody knows was taken")
	}
}

func TestTheModelOfASession(t *testing.T) {
	srv := dshtest.New(t)
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	ctx := testContext(t)
	list, err := f.h.Models(ctx)
	if err != nil || list.Default != "deepseek-flash" || len(list.Models) != 2 || list.Models[1].Name != "DeepSeek-V4-Pro" || list.Models[1].DefaultEffort != "high" || len(list.Models[1].Efforts) != 4 {
		t.Errorf("models are %+v, %v", list, err)
	}
	for i, c := range []struct {
		pick engine.ModelChoice
		want string
	}{{engine.ModelChoice{ID: "deepseek-v4-pro", Effort: "low"}, "deepseek-v4-pro"}, {engine.ModelChoice{}, "deepseek-flash"}} {
		if err := f.h.SetModel(ctx, id, c.pick); err != nil {
			t.Fatal(err)
		}
		if model, effort := srv.Model(id); model != c.want || effort != c.pick.Effort {
			t.Errorf("%+v gave the session %s %q", c.pick, model, effort)
		}
		f.send(id, fmt.Sprintf("message-%d", i), engine.Queue)
		if used, _ := until[engine.Used](f.ear); used.Model != c.want {
			t.Errorf("the bill of %+v is for %q", c.pick, used.Model)
		}
		until[engine.TurnEnded](f.ear)
	}
	if err := f.h.SetModel(ctx, id, engine.ModelChoice{ID: "gone"}); !errors.Is(err, engine.ErrNoModel) {
		t.Errorf("a model that is not there: %v", err)
	}
	if err := f.h.SetModel(ctx, id, engine.ModelChoice{ID: "deepseek-v4-pro"}); err != nil {
		t.Fatal(err)
	}
	picture := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(picture, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = f.h.Send(ctx, engine.Prompt{Session: id, RequestID: "picture", Text: "看", Attachments: []engine.Attachment{{Path: picture, Name: "a.png", MIME: "image/png"}}})
	if !errors.Is(err, engine.ErrNoPictures) {
		t.Errorf("a picture: %v", err)
	}
}
