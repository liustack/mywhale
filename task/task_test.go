package task_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/task"
)

var ctx = context.Background()

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }
func (c *clock) tick()          { c.t = c.t.Add(time.Minute) }

func open(t *testing.T) (*task.Store, *clock) {
	t.Helper()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), task.Migrations...)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	c := &clock{time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)}
	return task.NewStore(d, c.now), c
}

// files replaces the file system: paths map to modification times.
func files(s *task.Store, m map[string]time.Time) {
	s.Stat = func(path string) (fs.FileInfo, error) {
		at, ok := m[path]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return fstest.MapFS{"f": {Data: []byte("x"), ModTime: at}}.Stat("f")
	}
}

func create(t *testing.T, s *task.Store, whale int64) task.Task {
	t.Helper()
	got, err := s.Create(ctx, task.New{WhaleID: whale, Title: "t", Brief: "b", Origin: task.Origin{MessageID: 1}, WorkDir: "/w"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return got
}

// in returns a new task brought to phase p.
func in(t *testing.T, s *task.Store, p task.Phase) task.Task {
	t.Helper()
	k := create(t, s, 1)
	var err error
	switch p {
	case task.Running:
	case task.Verified:
		_, err = s.Finish(ctx, k.ID, "done", []task.Evidence{{Kind: task.EvidenceCommand, ResultID: 9}}, nil, nil)
	case task.Claimed:
		_, err = s.Finish(ctx, k.ID, "done", nil, nil, nil)
	case task.Failed:
		_, err = s.Fail(ctx, k.ID, "broke", nil)
	default:
		_, err = s.Move(ctx, k.ID, p, nil)
	}
	if err != nil {
		t.Fatalf("bring to %s: %v", p, err)
	}
	k, err = s.Get(ctx, k.ID)
	if err != nil || k.Phase != p {
		t.Fatalf("bring to %s: phase %s, err %v", p, k.Phase, err)
	}
	return k
}

func TestCreateStoresWhatItWasGiven(t *testing.T) {
	s, c := open(t)
	n := task.New{
		WhaleID: 3, Title: "report", Brief: "write it",
		Origin:  task.Origin{RoutineRunID: 5},
		WorkDir: "/w", TokenLimit: 1000, Follow: true,
	}
	made, err := s.Create(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.WhaleID != 3 || got.Title != "report" || got.Brief != "write it" || got.Origin != n.Origin ||
		got.WorkDir != "/w" || got.TokenLimit != 1000 || got.Phase != task.Running || !got.Follow {
		t.Fatalf("got %+v", got)
	}
	if !got.CreatedAt.Equal(c.t) || !got.UpdatedAt.Equal(c.t) || !got.StartedAt.Equal(c.t) || !got.EndedAt.IsZero() {
		t.Fatalf("times: %+v", got)
	}
}

func TestCreateNeedsAnOrigin(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Create(ctx, task.New{WhaleID: 1}); !errors.Is(err, task.ErrNoOrigin) {
		t.Fatalf("err = %v, want ErrNoOrigin", err)
	}
	for _, o := range []task.Origin{{MessageID: 1}, {RoutineRunID: 1}, {MemoryID: 1}} {
		if _, err := s.Create(ctx, task.New{WhaleID: 1, Origin: o}); err != nil {
			t.Fatalf("origin %+v: %v", o, err)
		}
	}
}

func TestGetMissing(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Get(ctx, 42); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

var phases = []task.Phase{
	task.Running, task.AwaitingApproval, task.AwaitingAnswer, task.AwaitingReview,
	task.Verified, task.Claimed, task.Failed, task.Interrupted, task.Stopped,
}

func TestTransitionTable(t *testing.T) {
	allowed := map[task.Phase][]task.Phase{
		task.Running:          {task.AwaitingApproval, task.AwaitingAnswer, task.AwaitingReview, task.Verified, task.Claimed, task.Failed, task.Interrupted, task.Stopped},
		task.AwaitingApproval: {task.Running, task.Failed, task.Interrupted, task.Stopped},
		task.AwaitingAnswer:   {task.Running, task.Failed, task.Interrupted, task.Stopped},
		task.AwaitingReview:   {task.Running, task.Verified, task.Claimed, task.Failed, task.Stopped},
		task.Interrupted:      {task.Running, task.Stopped},
	}
	for _, from := range phases {
		for _, to := range phases {
			want := slices.Contains(allowed[from], to)
			if got := task.CanMove(from, to); got != want {
				t.Errorf("CanMove(%s, %s) = %v, want %v", from, to, got, want)
			}
		}
	}
}

func TestStoreEnforcesTheTable(t *testing.T) {
	s, _ := open(t)
	for _, from := range phases {
		for _, to := range phases {
			k := in(t, s, from)
			var err error
			switch to {
			case task.Verified:
				_, err = s.Finish(ctx, k.ID, "x", []task.Evidence{{Kind: task.EvidenceCommand, ResultID: 1}}, nil, nil)
			case task.Claimed:
				_, err = s.Finish(ctx, k.ID, "x", nil, nil, nil)
			case task.Failed:
				_, err = s.Fail(ctx, k.ID, "x", nil)
			default:
				_, err = s.Move(ctx, k.ID, to, nil)
			}
			after, gerr := s.Get(ctx, k.ID)
			if gerr != nil {
				t.Fatal(gerr)
			}
			if task.CanMove(from, to) {
				if err != nil || after.Phase != to {
					t.Errorf("%s -> %s: phase %s, err %v", from, to, after.Phase, err)
				}
			} else if !errors.Is(err, task.ErrTransition) || after.Phase != from {
				t.Errorf("%s -> %s: phase %s, err %v, want ErrTransition and no change", from, to, after.Phase, err)
			}
		}
	}
}

func TestMoveCannotDeclareAnOutcome(t *testing.T) {
	s, _ := open(t)
	k := create(t, s, 1)
	for _, to := range []task.Phase{task.Verified, task.Claimed, task.Failed} {
		if _, err := s.Move(ctx, k.ID, to, nil); !errors.Is(err, task.ErrOutcome) {
			t.Errorf("Move to %s: err = %v, want ErrOutcome", to, err)
		}
	}
}

func TestEndedAtIsSetOnlyWhenOver(t *testing.T) {
	s, c := open(t)
	for _, p := range phases {
		c.tick()
		k := in(t, s, p)
		over := p == task.Verified || p == task.Claimed || p == task.Failed || p == task.Stopped
		if over != !k.EndedAt.IsZero() {
			t.Errorf("%s: EndedAt = %v", p, k.EndedAt)
		}
	}
}

func TestEvidence(t *testing.T) {
	start := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		ev     task.Evidence
		reason task.Reason
	}{
		{"file made after start", task.Evidence{Kind: task.EvidenceFile, Path: "/w/new"}, ""},
		{"file modified at start", task.Evidence{Kind: task.EvidenceFile, Path: "/w/same"}, ""},
		{"relative file", task.Evidence{Kind: task.EvidenceFile, Path: "new"}, ""},
		{"file older than start", task.Evidence{Kind: task.EvidenceFile, Path: "/w/old"}, task.ReasonOld},
		{"missing file", task.Evidence{Kind: task.EvidenceFile, Path: "/w/none"}, task.ReasonMissing},
		{"no path", task.Evidence{Kind: task.EvidenceFile}, task.ReasonNoPath},
		{"command from a record", task.Evidence{Kind: task.EvidenceCommand, ResultID: 7, Excerpt: "ok"}, ""},
		{"text the model wrote", task.Evidence{Kind: task.EvidenceCommand, Excerpt: "all tests pass"}, task.ReasonNoResult},
		{"link", task.Evidence{Kind: task.EvidenceLink, URL: "https://example.com"}, task.ReasonLink},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := open(t)
			files(s, map[string]time.Time{"/w/new": start.Add(time.Second), "/w/same": start, "/w/old": start.Add(-time.Second)})
			k := create(t, s, 1)
			if _, err := s.Finish(ctx, k.ID, "summary", []task.Evidence{tc.ev}, nil, nil); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, k.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := task.Claimed
			if tc.reason == "" {
				want = task.Verified
			}
			if got.Phase != want || got.Summary != "summary" || len(got.Evidence) != 1 {
				t.Fatalf("got %+v, want phase %s", got, want)
			}
			e := got.Evidence[0]
			if e.Verified != (tc.reason == "") || e.Reason != tc.reason {
				t.Fatalf("verified %v reason %q, want reason %q", e.Verified, e.Reason, tc.reason)
			}
			if e.Kind != tc.ev.Kind || e.Path != tc.ev.Path || e.URL != tc.ev.URL || e.ResultID != tc.ev.ResultID || e.Excerpt != tc.ev.Excerpt {
				t.Fatalf("stored %+v, want %+v", e, tc.ev)
			}
		})
	}
}

func TestOnePassingPieceOfEvidenceIsEnough(t *testing.T) {
	s, _ := open(t)
	k := create(t, s, 1)
	got, err := s.Finish(ctx, k.ID, "s", []task.Evidence{
		{Kind: task.EvidenceLink, URL: "u"},
		{Kind: task.EvidenceCommand, ResultID: 1},
	}, nil, nil)

	if err != nil || got.Phase != task.Verified || len(got.Evidence) != 2 || got.Evidence[0].Verified {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

// The verifier must not trust the caller's claim that it passed.
func TestFinishIgnoresVerifiedFromCaller(t *testing.T) {
	s, _ := open(t)
	k := create(t, s, 1)
	got, err := s.Finish(ctx, k.ID, "s", []task.Evidence{{Kind: task.EvidenceLink, Verified: true}}, nil, nil)
	if err != nil || got.Phase != task.Claimed || got.Evidence[0].Verified {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestUnknownEvidenceKind(t *testing.T) {
	s, _ := open(t)
	k := create(t, s, 1)
	if _, err := s.Finish(ctx, k.ID, "s", []task.Evidence{{Kind: "word"}}, nil, nil); !errors.Is(err, task.ErrEvidenceKind) {
		t.Fatalf("err = %v, want ErrEvidenceKind", err)
	}
	if got, _ := s.Get(ctx, k.ID); got.Phase != task.Running {
		t.Fatalf("phase = %s, want running", got.Phase)
	}
}

func TestUnreadableFileDoesNotCount(t *testing.T) {
	s, _ := open(t)
	s.Stat = func(string) (fs.FileInfo, error) { return nil, fs.ErrPermission }
	k := create(t, s, 1)
	got, err := s.Finish(ctx, k.ID, "s", []task.Evidence{{Kind: task.EvidenceFile, Path: "/w/a"}}, nil, nil)
	if err != nil || got.Phase != task.Claimed || got.Evidence[0].Reason != task.ReasonUnreadable {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestRealFileSystemByDefault(t *testing.T) {
	s, c := open(t)
	c.t = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	k, err := s.Create(ctx, task.New{WhaleID: 1, Origin: task.Origin{MessageID: 1}, WorkDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	// A directory is not a file.
	got, err := s.Finish(ctx, k.ID, "s", []task.Evidence{{Kind: task.EvidenceFile, Path: dir}}, nil, nil)
	if err != nil || got.Phase != task.Claimed || got.Evidence[0].Reason != task.ReasonNotFile {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

// heads are the beginnings of real files of each kind that is looked into.
var heads = map[string]string{
	"a.pdf": "%PDF-1.7\n", "junk before.pdf": "\ufeff\n%PDF-1.4\n", "a.PNG": "\x89PNG\r\n\x1a\n\x00", "a.jpg": "\xff\xd8\xff\xe0\x00", "a.jpeg": "\xff\xd8\xff\xe1\x00",
	"a.gif": "GIF89a\x01", "old.gif": "GIF87a\x01", "a.docx": "PK\x03\x04\x14", "a.xlsx": "PK\x03\x04\x14", "a.pptx": "PK\x03\x04\x14",
	// With a password.
	"locked.docx": "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1\x00", "locked.xlsx": "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1\x00",
}

// An empty file proves nothing, and neither does one that is not what its name
// says. What other files hold is not judged.
func TestAFileHasToHoldSomething(t *testing.T) {
	want := map[string]task.Reason{
		"empty.pdf": task.ReasonEmpty, "empty.txt": task.ReasonEmpty, "empty": task.ReasonEmpty,
		"text.pdf": task.ReasonMismatch, "text.png": task.ReasonMismatch, "text.JPG": task.ReasonMismatch, "text.jpeg": task.ReasonMismatch,
		"text.gif": task.ReasonMismatch, "text.docx": task.ReasonMismatch, "text.xlsx": task.ReasonMismatch, "text.pptx": task.ReasonMismatch,
		"text.md": "", "text.webp": "", "text.zip": "", "text": "",
	}
	for name := range heads {
		want[name] = ""
	}
	dir := t.TempDir()
	for name, reason := range want {
		text := heads[name]
		if text == "" && reason != task.ReasonEmpty {
			text = "x"
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		s, c := open(t)
		c.t = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		got, err := s.Finish(ctx, create(t, s, 1).ID, "s", []task.Evidence{{Kind: task.EvidenceFile, Path: path}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		phase := task.Claimed
		if reason == "" {
			phase = task.Verified
		}
		if e := got.Evidence[0]; got.Phase != phase || e.Reason != reason {
			t.Errorf("%s: %s, reason %q, want %s, %q", name, got.Phase, e.Reason, phase, reason)
		}
	}
}

func TestRelativePathWithoutWorkDir(t *testing.T) {
	s, _ := open(t)
	k, err := s.Create(ctx, task.New{WhaleID: 1, Origin: task.Origin{MessageID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Finish(ctx, k.ID, "s", []task.Evidence{{Kind: task.EvidenceFile, Path: "task_test.go"}}, nil, nil)
	if err != nil || got.Phase != task.Claimed || got.Evidence[0].Reason != task.ReasonRelative {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestRestartMovesTheStartTime(t *testing.T) {
	s, c := open(t)
	k := create(t, s, 1)
	first := c.t
	c.tick()
	// Answering a question is not a restart.
	s.Move(ctx, k.ID, task.AwaitingAnswer, nil)
	got, err := s.Move(ctx, k.ID, task.Running, nil)
	if err != nil || !got.StartedAt.Equal(first) {
		t.Fatalf("StartedAt = %v, err %v, want %v", got.StartedAt, err, first)
	}
	s.Move(ctx, k.ID, task.Interrupted, nil)
	c.tick()
	got, err = s.Move(ctx, k.ID, task.Running, nil)
	if err != nil || !got.StartedAt.Equal(c.t) || !got.UpdatedAt.Equal(c.t) || !got.CreatedAt.Equal(first) {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

// What a task wrote before it was interrupted is its own work.
func TestWorkFromBeforeARestartIsEvidence(t *testing.T) {
	s, c := open(t)
	k := create(t, s, 1)
	files(s, map[string]time.Time{"/w/made": c.t, "/w/there": c.t.Add(-time.Second)})
	s.Move(ctx, k.ID, task.Interrupted, nil)
	c.tick()
	s.Move(ctx, k.ID, task.Running, nil)
	got, err := s.Finish(ctx, k.ID, "s", []task.Evidence{
		{Kind: task.EvidenceFile, Path: "/w/made"}, {Kind: task.EvidenceFile, Path: "/w/there"},
	}, nil, nil)

	if err != nil {
		t.Fatal(err)
	}
	if e := got.Evidence; !e[0].Verified || e[1].Reason != task.ReasonOld {
		t.Errorf("evidence = %+v, want the first to pass and the second to be too old", e)
	}
}

func ids(ts []task.Task) []int64 {
	out := []int64{}
	for _, k := range ts {
		out = append(out, k.ID)
	}
	return out
}

func TestReconcileInterruptsOnlyWhatNeededAProcess(t *testing.T) {
	s, c := open(t)
	before := map[task.Phase]task.Task{}
	for _, p := range phases {
		before[p] = in(t, s, p)
	}
	c.tick()
	changed, err := s.Reconcile(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	dead := []task.Phase{task.Running, task.AwaitingApproval, task.AwaitingAnswer}
	want := []int64{before[task.Running].ID, before[task.AwaitingApproval].ID, before[task.AwaitingAnswer].ID}
	if !slices.Equal(ids(changed), want) {
		t.Fatalf("changed %v, want %v", ids(changed), want)
	}
	for _, p := range phases {
		got, err := s.Get(ctx, before[p].ID)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(dead, p) {
			if got.Phase != task.Interrupted || !got.UpdatedAt.Equal(c.t) {
				t.Errorf("was %s: %+v", p, got)
			}
		} else if got.Phase != p || !got.UpdatedAt.Equal(before[p].UpdatedAt) {
			t.Errorf("was %s: now %s", p, got.Phase)
		}
	}
	again, err := s.Reconcile(ctx, nil)
	if err != nil || len(again) != 0 {
		t.Fatalf("second Reconcile: %v %v", ids(again), err)
	}
}

func TestByWhaleAndWaiting(t *testing.T) {
	s, c := open(t)
	a := create(t, s, 1)
	c.tick()
	b := create(t, s, 2)
	c.tick()
	d := create(t, s, 1)
	c.tick()
	e := create(t, s, 1)
	c.tick()
	// b starts waiting before a does, so it is first in the queue.
	s.Move(ctx, b.ID, task.AwaitingReview, nil)
	c.tick()
	s.Move(ctx, a.ID, task.AwaitingApproval, nil)
	c.tick()
	s.Move(ctx, d.ID, task.AwaitingAnswer, nil)

	trial, err := s.Create(ctx, task.New{WhaleID: 1, Title: "x", Origin: task.Origin{TrialID: 9}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, trial.ID); err != nil || got.Origin.TrialID != 9 {
		t.Errorf("a trial is kept as %+v, %v", got, err)
	}

	list, err := s.ByWhale(ctx, 1)
	if err != nil || !slices.Equal(ids(list), []int64{e.ID, d.ID, a.ID}) {
		t.Fatalf("ByWhale(1) = %v %v, want newest first", ids(list), err)
	}
	list, err = s.ByWhale(ctx, 1, task.AwaitingApproval, task.AwaitingAnswer)
	if err != nil || !slices.Equal(ids(list), []int64{d.ID, a.ID}) {
		t.Fatalf("filtered = %v %v", ids(list), err)
	}
	list, err = s.Waiting(ctx)
	if err != nil || !slices.Equal(ids(list), []int64{b.ID, a.ID, d.ID}) {
		t.Fatalf("Waiting = %v %v", ids(list), err)
	}
}

func TestDeleteWhale(t *testing.T) {
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), task.Migrations...)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := task.NewStore(d, (&clock{time.Unix(0, 0)}).now)
	gone, kept := create(t, s, 1), create(t, s, 2)
	for _, k := range []task.Task{gone, kept} {
		if _, err := s.Finish(ctx, k.ID, "s", []task.Evidence{{Kind: task.EvidenceLink}}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveSnapshot(ctx, gone.ID, task.Snapshot{Complete: true}); err != nil {
		t.Fatal(err)
	}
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
	if _, err := s.Get(ctx, gone.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if got, err := s.Get(ctx, kept.ID); err != nil || len(got.Evidence) != 1 {
		t.Fatalf("kept: %+v %v", got, err)
	}
	var n int
	d.QueryRow(`SELECT count(*) FROM task_evidence`).Scan(&n)
	if n != 1 {
		t.Fatalf("evidence rows = %d, want 1", n)
	}
	if _, ok, err := s.Snapshot(ctx, gone.ID); ok || err != nil {
		t.Errorf("its snapshot is left: %v", err)
	}
}

func TestWhatDoesNotHoldUpTakesTheCheckAway(t *testing.T) {
	good := task.Evidence{Kind: task.EvidenceCommand, ResultID: 1}
	for name, bad := range map[string]task.Evidence{
		"a file that is not there":       {Kind: task.EvidenceFile, Path: "/w/none"},
		"a file from before":             {Kind: task.EvidenceFile, Path: "/w/old"},
		"output nobody finds in the log": {Kind: task.EvidenceCommand, Excerpt: "42 passed"},
	} {
		s, c := open(t)
		files(s, map[string]time.Time{"/w/old": c.t.Add(-time.Hour)})
		k := create(t, s, 1)
		got, err := s.Finish(ctx, k.ID, "s", []task.Evidence{good, bad}, nil, nil)
		if err != nil || got.Phase != task.Claimed || !got.Evidence[0].Verified || got.Evidence[1].Verified {
			t.Errorf("%s: %s %+v, %v", name, got.Phase, got.Evidence, err)
		}
	}
}

func TestWhatTheEngineAddsToATask(t *testing.T) {
	s, _ := open(t)
	k, err := s.Create(ctx, task.New{WhaleID: 1, Origin: task.Origin{HandoffID: 4}, TokenLimit: 100})
	if err != nil || k.Origin.HandoffID != 4 {
		t.Fatalf("got %+v, %v", k, err)
	}
	if err := s.Place(ctx, k.ID, 12, "/w/7"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(ctx, k.ID, "half way"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTokenLimit(ctx, k.ID, 500); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, k.ID); err != nil || got.CardID != 12 || got.WorkDir != "/w/7" || got.Note != "half way" || got.TokenLimit != 500 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, err := s.OnCard(ctx, 12); err != nil || got.ID != k.ID {
		t.Errorf("on its card: %+v, %v", got, err)
	}
	_, none := s.OnCard(ctx, 13)
	for _, err := range []error{none, s.Place(ctx, 99, 1, "/"), s.SetNote(ctx, 99, ""), s.SetTokenLimit(ctx, 99, 1)} {
		if !errors.Is(err, task.ErrNotFound) {
			t.Errorf("a task that is not there: %v", err)
		}
	}
}

func TestWhatComesWithAnEndIsWrittenWithItOrNotAtAll(t *testing.T) {
	s, _ := open(t)
	k := create(t, s, 1)
	var saw task.Task
	broke := errors.New("broke")
	if _, err := s.Fail(ctx, k.ID, "no", func(_ *sql.Tx, k task.Task) error { saw = k; return broke }); !errors.Is(err, broke) {
		t.Fatalf("fail: %v", err)
	}
	if saw.Phase != task.Failed || saw.Summary != "no" {
		t.Errorf("also saw %+v", saw)
	}
	if got, err := s.Get(ctx, k.ID); err != nil || got.Phase != task.Running {
		t.Errorf("after also failed: %+v, %v", got, err)
	}
	if _, err := s.Move(ctx, k.ID, task.Stopped, func(*sql.Tx, task.Task) error { return broke }); !errors.Is(err, broke) {
		t.Fatalf("move: %v", err)
	}
	if _, err := s.Reconcile(ctx, func(_ *sql.Tx, cut []task.Task) error {
		if len(cut) != 1 || cut[0].Phase != task.Interrupted {
			t.Errorf("reconcile gives %+v", cut)
		}
		return broke
	}); !errors.Is(err, broke) {
		t.Fatalf("reconcile: %v", err)
	}
	if got, err := s.Get(ctx, k.ID); err != nil || got.Phase != task.Running {
		t.Errorf("after all that: %+v, %v", got, err)
	}
}

// One that was cut off can be put off until a time. That decides nothing, and
// whatever moves it on takes the time away, so it never comes back of itself.
func TestPutOffAnInterruptedTask(t *testing.T) {
	s, c := open(t)
	k := in(t, s, task.Interrupted)
	other := in(t, s, task.Interrupted)
	if _, err := s.PutOff(ctx, in(t, s, task.Running).ID, c.t); !errors.Is(err, task.ErrNotInterrupted) {
		t.Errorf("putting off one that runs: %v", err)
	}
	if _, err := s.PutOff(ctx, 99, c.t); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("putting off one that is not there: %v", err)
	}
	until := c.t.Add(5 * time.Hour)
	got, err := s.PutOff(ctx, k.ID, until)
	if err != nil || !got.Later.Equal(until) || got.Phase != task.Interrupted || !got.UpdatedAt.Equal(k.UpdatedAt) {
		t.Fatalf("PutOff: %+v, %v", got, err)
	}
	if _, err := s.PutOff(ctx, other.ID, until.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if next, err := s.NextLater(ctx); err != nil || !next.Equal(until) {
		t.Errorf("next: %v, %v", next, err)
	}
	if back, err := s.TakeUpDue(ctx, until.Add(-time.Minute)); err != nil || len(back) != 0 {
		t.Errorf("before its time: %v, %v", ids(back), err)
	}
	back, err := s.TakeUpDue(ctx, until)
	if err != nil || !slices.Equal(ids(back), []int64{k.ID}) || !back[0].Later.IsZero() {
		t.Fatalf("at its time: %+v, %v", back, err)
	}
	if got, _ := s.Get(ctx, k.ID); !got.Later.IsZero() {
		t.Errorf("still put off: %+v", got)
	}
	if _, err := s.Move(ctx, other.ID, task.Running, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, other.ID); !got.Later.IsZero() {
		t.Errorf("went on, and still put off: %+v", got)
	}
	if next, err := s.NextLater(ctx); err != nil || !next.IsZero() {
		t.Errorf("next: %v, %v", next, err)
	}
	got, err = s.PutOff(ctx, k.ID, until)
	if err != nil {
		t.Fatal(err)
	}
	if got, err = s.PutOff(ctx, k.ID, time.Time{}); err != nil || !got.Later.IsZero() {
		t.Errorf("taken up: %+v, %v", got, err)
	}
}
