package approval_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/db"
)

var ctx = context.Background()

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }
func (c *clock) tick()          { c.t = c.t.Add(time.Minute) }

func open(t *testing.T) (*approval.Store, *clock, *sql.DB) {
	t.Helper()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), approval.Migrations...)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	c := &clock{time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)}
	return approval.NewStore(d, c.now), c, d
}

func ask(t *testing.T, s *approval.Store, whale, taskID int64, args string) approval.Request {
	t.Helper()
	r, err := s.Open(ctx, approval.New{
		WhaleID: whale, TaskID: taskID, Kind: approval.KindApproval,
		Tool: "bash", Summary: "run", Args: json.RawMessage(args), CallID: "c1",
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return r
}

func question(t *testing.T, s *approval.Store, whale int64) approval.Request {
	t.Helper()
	r, err := s.Open(ctx, approval.New{WhaleID: whale, Kind: approval.KindQuestion, Tool: "ask", Summary: "which?", Choices: []string{"a", "b"}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return r
}

func get(t *testing.T, s *approval.Store, id int64) approval.Request {
	t.Helper()
	r, err := s.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return r
}

func fp(t *testing.T, tool, args string) string {
	t.Helper()
	got, err := approval.Fingerprint(tool, json.RawMessage(args))
	if err != nil {
		t.Fatalf("Fingerprint(%s): %v", args, err)
	}
	return got
}

func TestFingerprint(t *testing.T) {
	a := fp(t, "bash", `{"cmd":"ls","opts":{"x":1,"y":[1,2]}}`)
	if b := fp(t, "bash", "{ \"opts\": {\"y\": [1, 2], \"x\": 1},\n  \"cmd\": \"\\u006cs\" }"); a != b {
		t.Errorf("key order, spacing and escapes changed the fingerprint")
	}
	for name, other := range map[string]string{
		"other value":     fp(t, "bash", `{"cmd":"rm","opts":{"x":1,"y":[1,2]}}`),
		"other tool":      fp(t, "sh", `{"cmd":"ls","opts":{"x":1,"y":[1,2]}}`),
		"other order":     fp(t, "bash", `{"cmd":"ls","opts":{"x":1,"y":[2,1]}}`),
		"other type":      fp(t, "bash", `{"cmd":"ls","opts":{"x":"1","y":[1,2]}}`),
		"tool in args":    fp(t, "bas", `{"cmd":"ls","opts":{"x":1,"y":[1,2]}}`),
		"big number":      fp(t, "bash", `{"n":9007199254740993}`),
		"big number less": fp(t, "bash", `{"n":9007199254740992}`),
	} {
		if other == a {
			t.Errorf("%s: same fingerprint", name)
		}
	}
	if fp(t, "bash", `{"n":9007199254740993}`) == fp(t, "bash", `{"n":9007199254740992}`) {
		t.Errorf("large numbers collapsed")
	}
	// A lone surrogate decodes to U+FFFD: two different strings must not meet.
	if fp(t, "bash", `{"c":"\ud800"}`) == fp(t, "bash", `{"c":"\ud801"}`) {
		t.Errorf("strings that cannot be decoded collapsed")
	}
}

func TestFingerprintRefuses(t *testing.T) {
	for args, want := range map[string]error{
		``:                 approval.ErrNoArgs,
		`null`:             approval.ErrNoArgs,
		`{`:                approval.ErrBadJSON,
		`{} {}`:            approval.ErrBadJSON,
		`{"a":1,"a":2}`:    approval.ErrBadJSON,
		`[{"a":1,"a":1}]`:  approval.ErrBadJSON,
		"{\"a\":\"\xff\"}": approval.ErrBadJSON,
	} {
		if _, err := approval.Fingerprint("bash", json.RawMessage(args)); !errors.Is(err, want) {
			t.Errorf("%q: err = %v, want %v", args, err, want)
		}
	}
}

func TestOpenStoresWhatItWasGiven(t *testing.T) {
	s, c, _ := open(t)
	n := approval.New{
		WhaleID: 2, TaskID: 3, Kind: approval.KindApproval, Tool: "edit", Summary: "change a.txt",
		Detail: json.RawMessage(`{"path":"a.txt","before":"x","after":"y"}`),
		Args:   json.RawMessage(`{"path":"a.txt"}`), CallID: "call-9",
	}
	made, err := s.Open(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	got := get(t, s, made.ID)
	if got.WhaleID != 2 || got.TaskID != 3 || got.Kind != n.Kind || got.Tool != "edit" || got.Summary != n.Summary ||
		string(got.Detail) != string(n.Detail) || got.CallID != "call-9" || got.Status != approval.Pending ||
		got.Fingerprint != fp(t, "edit", `{"path":"a.txt"}`) || got.PreApproved ||
		!got.CreatedAt.Equal(c.t) || !got.DecidedAt.IsZero() {
		t.Fatalf("got %+v", got)
	}
	q := get(t, s, question(t, s, 1).ID)
	if !slices.Equal(q.Choices, []string{"a", "b"}) || q.Detail != nil || q.Fingerprint != "" {
		t.Fatalf("question %+v", q)
	}
}

func TestOpenRefuses(t *testing.T) {
	s, _, _ := open(t)
	for name, tc := range map[string]struct {
		n    approval.New
		want error
	}{
		"kind":   {approval.New{Kind: "x"}, approval.ErrKind},
		"detail": {approval.New{Kind: approval.KindApproval, Detail: json.RawMessage(`{`)}, approval.ErrBadJSON},
		"args":   {approval.New{Kind: approval.KindApproval, Args: json.RawMessage(`{`)}, approval.ErrBadJSON},
	} {
		if _, err := s.Open(ctx, tc.n); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestDecideOnce(t *testing.T) {
	decisions := map[string]struct {
		do   func(*approval.Store, int64) (approval.Request, error)
		want approval.Status
	}{
		"allow":  {func(s *approval.Store, id int64) (approval.Request, error) { return s.Allow(ctx, id) }, approval.Allowed},
		"deny":   {func(s *approval.Store, id int64) (approval.Request, error) { return s.Deny(ctx, id) }, approval.Denied},
		"cancel": {func(s *approval.Store, id int64) (approval.Request, error) { return s.Cancel(ctx, id) }, approval.Cancelled},
	}
	for name, first := range decisions {
		s, c, _ := open(t)
		r := ask(t, s, 1, 0, `{}`)
		c.tick()
		got, err := first.do(s, r.ID)
		if err != nil || got.Status != first.want || !got.DecidedAt.Equal(c.t) {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
		for second, again := range decisions {
			if _, err := again.do(s, r.ID); !errors.Is(err, approval.ErrDecided) {
				t.Errorf("%s then %s: err = %v, want ErrDecided", name, second, err)
			}
		}
		if got := get(t, s, r.ID); got.Status != first.want {
			t.Errorf("%s: status became %s", name, got.Status)
		}
	}
}

func TestAnswer(t *testing.T) {
	s, _, _ := open(t)
	q := question(t, s, 1)
	if _, err := s.Allow(ctx, q.ID); !errors.Is(err, approval.ErrKind) {
		t.Fatalf("Allow a question: %v", err)
	}
	if _, err := s.Answer(ctx, q.ID, ""); !errors.Is(err, approval.ErrNoAnswer) {
		t.Fatalf("empty answer: %v", err)
	}
	got, err := s.Answer(ctx, q.ID, "neither, do c")
	if err != nil || got.Status != approval.Allowed || got.Answer != "neither, do c" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := s.Answer(ctx, q.ID, "a"); !errors.Is(err, approval.ErrDecided) {
		t.Fatalf("second answer: %v", err)
	}
	a := ask(t, s, 1, 0, `{}`)
	if _, err := s.Answer(ctx, a.ID, "yes"); !errors.Is(err, approval.ErrKind) {
		t.Fatalf("answer an approval: %v", err)
	}
	if _, err := s.Allow(ctx, 99); !errors.Is(err, approval.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestNothingExpiresWithTime(t *testing.T) {
	s, c, _ := open(t)
	r := ask(t, s, 1, 0, `{}`)
	c.t = c.t.AddDate(1, 0, 0)
	ask(t, s, 1, 0, `{}`)
	if got := get(t, s, r.ID); got.Status != approval.Pending {
		t.Fatalf("status = %s, want pending", got.Status)
	}
}

func ids(rs []approval.Request) []int64 {
	out := []int64{}
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

func TestExpireAndReconcile(t *testing.T) {
	s, _, _ := open(t)
	main1 := ask(t, s, 1, 0, `{}`)
	task5 := ask(t, s, 1, 5, `{}`)
	done := ask(t, s, 1, 5, `{}`)
	s.Allow(ctx, done.ID)
	other := ask(t, s, 2, 0, `{}`)
	other5 := ask(t, s, 2, 5, `{}`)

	got, err := s.ExpireTask(ctx, 1, 5)
	if err != nil || !slices.Equal(ids(got), []int64{task5.ID}) || got[0].Status != approval.Expired {
		t.Fatalf("ExpireTask = %v %v", ids(got), err)
	}
	got, err = s.ExpireWhale(ctx, 1)
	if err != nil || !slices.Equal(ids(got), []int64{main1.ID}) {
		t.Fatalf("ExpireWhale = %v %v", ids(got), err)
	}
	got, err = s.Reconcile(ctx)
	if err != nil || !slices.Equal(ids(got), []int64{other.ID, other5.ID}) {
		t.Fatalf("Reconcile = %v %v", ids(got), err)
	}
	if r := get(t, s, done.ID); r.Status != approval.Allowed {
		t.Fatalf("decided request became %s", r.Status)
	}
	if _, err := s.Allow(ctx, main1.ID); !errors.Is(err, approval.ErrDecided) {
		t.Fatalf("allow an expired request: %v", err)
	}
}

// expired returns a request for args whose process is gone, re-approved.
func reapproved(t *testing.T, s *approval.Store, whale, taskID int64, args string) approval.Request {
	t.Helper()
	r := ask(t, s, whale, taskID, args)
	if _, err := s.ExpireTask(ctx, whale, taskID); err != nil {
		t.Fatal(err)
	}
	if err := s.Reapprove(ctx, r.ID); err != nil {
		t.Fatalf("Reapprove: %v", err)
	}
	return r
}

func TestPreApprovalPassesTheSameActionOnce(t *testing.T) {
	s, c, _ := open(t)
	old := reapproved(t, s, 1, 5, `{"cmd":"a","n":1}`)
	c.tick()
	got := ask(t, s, 1, 5, `{ "n":1, "cmd":"a" }`)
	if got.Status != approval.Allowed || !got.PreApproved || !got.DecidedAt.Equal(c.t) {
		t.Fatalf("got %+v, want allowed by pre-approval", got)
	}
	if r := get(t, s, got.ID); !r.PreApproved || r.Status != approval.Allowed {
		t.Fatalf("stored %+v", r)
	}
	if r := get(t, s, old.ID); r.Status != approval.Expired || !r.Reapproved {
		t.Fatalf("old request became %+v", r)
	}
	if got.Reapproved {
		t.Fatal("the new request says it was approved again")
	}
	if again := ask(t, s, 1, 5, `{"cmd":"a","n":1}`); again.Status != approval.Pending || again.PreApproved {
		t.Fatalf("second time: %+v, want pending", again)
	}
}

func TestPreApprovalIsOnlyForThatActionWhaleAndTask(t *testing.T) {
	s, _, _ := open(t)
	reapproved(t, s, 1, 5, `{"cmd":"a"}`)
	for name, r := range map[string]approval.Request{
		"other args":  ask(t, s, 1, 5, `{"cmd":"b"}`),
		"other whale": ask(t, s, 2, 5, `{"cmd":"a"}`),
		"other task":  ask(t, s, 1, 6, `{"cmd":"a"}`),
		"main chat":   ask(t, s, 1, 0, `{"cmd":"a"}`),
	} {
		if r.Status != approval.Pending || r.PreApproved {
			t.Errorf("%s: %+v, want pending", name, r)
		}
	}
	// None of them used it up.
	if r := ask(t, s, 1, 5, `{"cmd":"a"}`); !r.PreApproved {
		t.Errorf("the matching request was not passed: %+v", r)
	}
}

func TestReapproveRefuses(t *testing.T) {
	s, _, _ := open(t)
	pending := ask(t, s, 1, 0, `{}`)
	if err := s.Reapprove(ctx, pending.ID); !errors.Is(err, approval.ErrNotExpired) {
		t.Errorf("pending: %v", err)
	}
	denied := ask(t, s, 1, 0, `{}`)
	s.Deny(ctx, denied.ID)
	if err := s.Reapprove(ctx, denied.ID); !errors.Is(err, approval.ErrNotExpired) {
		t.Errorf("denied: %v", err)
	}
	blind := ask(t, s, 1, 0, ``)
	q := question(t, s, 1)
	s.ExpireWhale(ctx, 1)
	if err := s.Reapprove(ctx, blind.ID); !errors.Is(err, approval.ErrNoArgs) {
		t.Errorf("no args: %v", err)
	}
	if err := s.Reapprove(ctx, q.ID); !errors.Is(err, approval.ErrKind) {
		t.Errorf("question: %v", err)
	}
	if err := s.Reapprove(ctx, 99); !errors.Is(err, approval.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if err := s.Reapprove(ctx, pending.ID); err != nil {
		t.Fatalf("expired: %v", err)
	}
	if err := s.Reapprove(ctx, pending.ID); !errors.Is(err, approval.ErrReapproved) {
		t.Errorf("twice: %v", err)
	}
	ask(t, s, 1, 0, `{}`)
	if err := s.Reapprove(ctx, pending.ID); !errors.Is(err, approval.ErrReapproved) {
		t.Errorf("after use: %v", err)
	}
}

// A stop or a restart must not leave a pre-approval waiting for a later day.
func TestLosingTheProcessDropsPreApprovals(t *testing.T) {
	for name, lose := range map[string]func(*approval.Store){
		"task":      func(s *approval.Store) { s.ExpireTask(ctx, 1, 5) },
		"whale":     func(s *approval.Store) { s.ExpireWhale(ctx, 1) },
		"reconcile": func(s *approval.Store) { s.Reconcile(ctx) },
	} {
		s, _, _ := open(t)
		reapproved(t, s, 1, 5, `{}`)
		lose(s)
		if r := ask(t, s, 1, 5, `{}`); r.Status != approval.Pending {
			t.Errorf("%s: %s, want pending", name, r.Status)
		}
	}
}

func TestPendingAndCounts(t *testing.T) {
	s, c, _ := open(t)
	a := ask(t, s, 2, 0, `{}`)
	c.tick()
	b := question(t, s, 1)
	c.tick()
	d := ask(t, s, 2, 7, `{}`)
	gone := ask(t, s, 3, 0, `{}`)
	s.Deny(ctx, gone.ID)

	got, err := s.Pending(ctx)
	if err != nil || !slices.Equal(ids(got), []int64{a.ID, b.ID, d.ID}) {
		t.Fatalf("Pending = %v %v", ids(got), err)
	}
	counts, _, err := s.PendingCounts(ctx)
	if err != nil || len(counts) != 2 || counts[1] != 1 || counts[2] != 2 {
		t.Fatalf("counts = %v %v", counts, err)
	}
}

func TestDeleteWhale(t *testing.T) {
	s, _, d := open(t)
	gone := reapproved(t, s, 1, 0, `{}`)
	kept := reapproved(t, s, 2, 0, `{}`)
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWhale(ctx, tx, 1); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, gone.ID); !errors.Is(err, approval.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	get(t, s, kept.ID)
	if r := ask(t, s, 1, 0, `{}`); r.Status != approval.Pending {
		t.Fatalf("pre-approval of the deleted whale survived")
	}
	if r := ask(t, s, 2, 0, `{}`); !r.PreApproved {
		t.Fatalf("pre-approval of the other whale is gone")
	}
}

// Some requests are carried out by the application. No process waits for them.
func TestAStandingRequestOutlivesTheProcess(t *testing.T) {
	s, _, _ := open(t)
	r, err := s.Open(ctx, approval.New{WhaleID: 1, TaskID: 5, Kind: approval.KindApproval, Tool: "folder_request", Args: json.RawMessage(`{}`), Standing: true})
	if err != nil || !r.Standing {
		t.Fatalf("got %+v, %v", r, err)
	}
	ask(t, s, 1, 5, `{}`)
	for name, lose := range map[string]func() ([]approval.Request, error){
		"task":      func() ([]approval.Request, error) { return s.ExpireTask(ctx, 1, 5) },
		"whale":     func() ([]approval.Request, error) { return s.ExpireWhale(ctx, 1) },
		"reconcile": func() ([]approval.Request, error) { return s.Reconcile(ctx) },
	} {
		if gone, err := lose(); err != nil || slices.Contains(ids(gone), r.ID) {
			t.Errorf("%s: %v, %v", name, ids(gone), err)
		}
	}
	if got := get(t, s, r.ID); got.Status != approval.Pending || !got.Standing {
		t.Fatalf("got %+v", got)
	}
	if got, err := s.Allow(ctx, r.ID); err != nil || got.Status != approval.Allowed {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// What the user sees on a card stays with the request, however old it gets.
func TestARequestKeepsWhatItTakesAway(t *testing.T) {
	s, _, _ := open(t)
	want := approval.Loss{Things: []approval.Lost{{Kind: approval.LostFiles, Targets: []string{"build"}}}, More: true}
	r := ask(t, s, 1, 7, `{"command":"rm -rf build \"$OLD\""}`)
	pending, err := s.Pending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for how, got := range map[string]approval.Loss{"opened": r.Loss, "read": get(t, s, r.ID).Loss, "waiting": pending[0].Loss} {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", how, got, want)
		}
	}
	if got := ask(t, s, 1, 0, `{"command":"ls"}`).Loss; !got.None() {
		t.Errorf("ls takes away %+v", got)
	}
	if got := question(t, s, 1).Loss; !got.None() {
		t.Errorf("a question takes away %+v", got)
	}
}

// A request of the application is settled with what it was for: when the rest
// of the transaction does not hold, it is still pending.
func TestDecideInTheCallersTransaction(t *testing.T) {
	s, _, d := open(t)
	r, err := s.Open(ctx, approval.New{WhaleID: 1, Kind: approval.KindApproval, Tool: "goal_reached", Summary: "done", Standing: true})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.DecideIn(ctx, tx, r.ID, approval.Allowed); err != nil || got.Status != approval.Allowed {
		t.Fatalf("decided %+v, %v", got, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := get(t, s, r.ID); got.Status != approval.Pending {
		t.Errorf("rolled back, and it is %s", got.Status)
	}
	theirs := ask(t, s, 1, 0, `{}`)
	tx, err = d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := s.DecideIn(ctx, tx, theirs.ID, approval.Allowed); !errors.Is(err, approval.ErrKind) {
		t.Errorf("an approval of dsh: %v", err)
	}
	if _, err := s.DecideIn(ctx, tx, r.ID, approval.Expired); err == nil {
		t.Error("expired by hand")
	}
}

func TestWhatIsKnownBesidesTheArguments(t *testing.T) {
	s, _, _ := open(t)
	n := approval.New{
		WhaleID: 1, Kind: approval.KindApproval, Tool: "mcp__mac-calendar__delete_event", Args: json.RawMessage(`{"id":"7"}`), Detail: json.RawMessage(`{"id":"7"}`),
		About: json.RawMessage(`{"Title":"Dentist"}`), Loss: approval.Loss{Things: []approval.Lost{{Kind: approval.LostEvent, Targets: []string{"Dentist"}}}},
	}
	r, err := s.Open(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	if got := get(t, s, r.ID); string(got.About) != `{"Title":"Dentist"}` || !reflect.DeepEqual(got.Loss, n.Loss) {
		t.Errorf("kept %s and %+v", got.About, got.Loss)
	}
	n.About = json.RawMessage(`{`)
	if _, err := s.Open(ctx, n); !errors.Is(err, approval.ErrBadJSON) {
		t.Errorf("broken: %v", err)
	}
	if got := ask(t, s, 1, 0, `{"command":"ls"}`); got.About != nil || !got.Loss.None() {
		t.Errorf("without: %+v", got)
	}
}

// Putting a request off decides nothing. It is pending all the same, it only
// stops counting as something to look at now, until its time comes.
func TestPuttingOffDecidesNothing(t *testing.T) {
	s, c, _ := open(t)
	a, q := ask(t, s, 1, 0, `{"cmd":"a"}`), question(t, s, 1)
	until := c.t.Add(3 * time.Hour)
	got, err := s.PutOff(ctx, a.ID, until)
	if err != nil {
		t.Fatalf("PutOff: %v", err)
	}
	if got.Status != approval.Pending || !got.Later.Equal(until) || !got.DecidedAt.IsZero() {
		t.Errorf("put off: %+v", got)
	}
	if all, err := s.Pending(ctx); err != nil || len(all) != 2 {
		t.Errorf("pending: %d, %v, want both", len(all), err)
	}
	counts := func(want, wantLater int) {
		t.Helper()
		if n, later, err := s.PendingCounts(ctx); err != nil || n[1] != want || later[1] != wantLater {
			t.Errorf("counts: %v and %v, %v, want %d and %d", n, later, err, want, wantLater)
		}
	}
	counts(1, 1)
	if at, err := s.NextLater(ctx); err != nil || !at.Equal(until) {
		t.Errorf("next: %v, %v, want %v", at, err, until)
	}

	c.t = until.Add(-time.Minute)
	if back, err := s.TakeUpDue(ctx, c.t); err != nil || len(back) != 0 {
		t.Errorf("before its time: %v, %v", back, err)
	}
	c.t = until
	back, err := s.TakeUpDue(ctx, c.t)
	if err != nil || len(back) != 1 || back[0].ID != a.ID || !back[0].Later.IsZero() || back[0].Status != approval.Pending {
		t.Errorf("at its time: %+v, %v", back, err)
	}
	counts(2, 0)
	if at, err := s.NextLater(ctx); err != nil || !at.IsZero() {
		t.Errorf("next: %v, %v, want none", at, err)
	}

	// It can be taken up before that, and decided while it is put off.
	for _, until := range []time.Time{until.Add(time.Hour), {}} {
		if got, err := s.PutOff(ctx, q.ID, until); err != nil || !got.Later.Equal(until) {
			t.Errorf("PutOff(%v): %+v, %v", until, got, err)
		}
	}
	if _, err := s.PutOff(ctx, a.ID, until.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Allow(ctx, a.ID); err != nil || !got.Later.IsZero() {
		t.Errorf("decided while put off: %+v, %v", got, err)
	}
	if _, err := s.PutOff(ctx, a.ID, until); !errors.Is(err, approval.ErrDecided) {
		t.Errorf("putting off what is decided: %v", err)
	}
	if _, err := s.PutOff(ctx, 99, until); !errors.Is(err, approval.ErrNotFound) {
		t.Errorf("putting off nothing: %v", err)
	}
}

// What the process asked for goes with the process, put off or not.
func TestPutOffExpiresWithTheProcess(t *testing.T) {
	s, c, _ := open(t)
	a := ask(t, s, 1, 0, `{"cmd":"a"}`)
	if _, err := s.PutOff(ctx, a.ID, c.t.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := get(t, s, a.ID); got.Status != approval.Expired || !got.Later.IsZero() {
		t.Errorf("after the process went: %+v", got)
	}
}

// A request the application carries out itself can be written anew while it
// waits, as when the user changes a proposal on its card. Once it is decided,
// or when it is one a process waits for, it cannot.
func TestAStandingRequestIsAmendedWhileItWaits(t *testing.T) {
	s, _, _ := open(t)
	r, err := s.Open(ctx, approval.New{WhaleID: 1, Kind: approval.KindApproval, Tool: "new_whale", Summary: "", Detail: json.RawMessage(`{"name":""}`), Standing: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Amend(ctx, r.ID, "去东京", json.RawMessage(`{"name":"东京之行"}`))
	if err != nil || got.Summary != "去东京" || string(got.Detail) != `{"name":"东京之行"}` || got.Status != approval.Pending {
		t.Fatalf("amended %+v, %v", got, err)
	}
	if _, err := s.Amend(ctx, r.ID, "x", json.RawMessage(`{`)); !errors.Is(err, approval.ErrBadJSON) {
		t.Errorf("bad detail: %v", err)
	}
	if _, err := s.Allow(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Amend(ctx, r.ID, "x", nil); !errors.Is(err, approval.ErrDecided) {
		t.Errorf("after it was decided: %v", err)
	}
	other := ask(t, s, 1, 0, `{}`)
	if _, err := s.Amend(ctx, other.ID, "x", nil); !errors.Is(err, approval.ErrKind) {
		t.Errorf("one a process waits for: %v", err)
	}
}

// TestADraftWaitsForNobody: a request the application still writes is no thing
// that waits for the user. It is not pending, nor counted, until it is written.
// The user can decide it or put it off all the same.
func TestADraftWaitsForNobody(t *testing.T) {
	s, c, _ := open(t)
	draft := func() approval.Request {
		r, err := s.Open(ctx, approval.New{WhaleID: 1, Kind: approval.KindApproval, Tool: "new_whale", Detail: json.RawMessage(`{"name":""}`), Standing: true, Drafting: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := draft()
	waiting, later, err := s.PendingCounts(ctx)
	all, _ := s.Pending(ctx)
	if err != nil || r.Status != approval.Drafting || waiting[1] != 0 || later[1] != 0 || len(all) != 0 {
		t.Fatalf("a draft is %+v, counts %v %v, pending %+v, %v", r, waiting, later, all, err)
	}
	if drafts, err := s.Drafts(ctx, 1); err != nil || len(drafts) != 1 || drafts[0].ID != r.ID {
		t.Errorf("the drafts are %+v, %v", drafts, err)
	}
	if _, err := s.PutOff(ctx, r.ID, c.now().Add(time.Hour)); err != nil {
		t.Errorf("a draft put off: %v", err)
	}
	got, err := s.Amend(ctx, r.ID, "去东京", json.RawMessage(`{"name":"东京之行"}`))
	if err != nil || got.Status != approval.Pending || got.Later.IsZero() {
		t.Fatalf("written, it is %+v, %v", got, err)
	}
	if waiting, later, _ := s.PendingCounts(ctx); waiting[1] != 0 || later[1] != 1 {
		t.Errorf("written and put off, the counts are %v %v", waiting, later)
	}
	if drafts, _ := s.Drafts(ctx, 1); len(drafts) != 0 {
		t.Errorf("written, it is a draft still: %+v", drafts)
	}
	other := draft()
	if got, err := s.Deny(ctx, other.ID); err != nil || got.Status != approval.Denied {
		t.Errorf("a draft turned down: %+v, %v", got, err)
	}
	if _, err := s.Open(ctx, approval.New{WhaleID: 1, Kind: approval.KindApproval, Tool: "bash", Drafting: true}); !errors.Is(err, approval.ErrKind) {
		t.Errorf("a draft a process waits for: %v", err)
	}
}
