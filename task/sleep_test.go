package task_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/task"
)

func TestADoneTaskWakesForMore(t *testing.T) {
	s, c := open(t)
	for _, p := range phases {
		k := in(t, s, p)
		c.tick()
		got, err := s.Wake(ctx, k.ID, "and the second half", 9)
		if !task.Asleep(p) {
			if !errors.Is(err, task.ErrTransition) {
				t.Errorf("waking one that is %s: %v", p, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("waking one that is %s: %v", p, err)
		}
		if got.Phase != task.Running || got.Round != 1 || got.FollowUp != "and the second half" || got.WokenBy != 9 || got.Summary != "" ||
			len(got.Evidence) != 0 || !got.EndedAt.IsZero() || !got.WokenAt.Equal(c.t) || !got.StartedAt.Equal(c.t) || got.Changed != -1 {
			t.Errorf("woken from %s: %+v", p, got)
		}
	}
}

func TestEvidenceCountsFromTheWaking(t *testing.T) {
	s, c := open(t)
	k := create(t, s, 1)
	before := c.t
	if _, err := s.Finish(ctx, k.ID, "first", []task.Evidence{{Kind: task.EvidenceCommand, ResultID: 3}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	c.tick()
	if _, err := s.Wake(ctx, k.ID, "more", 0); err != nil {
		t.Fatal(err)
	}
	files(s, map[string]time.Time{"/w/old": before, "/w/new": c.t})
	got, err := s.Finish(ctx, k.ID, "second", []task.Evidence{{Kind: task.EvidenceFile, Path: "/w/old"}, {Kind: task.EvidenceFile, Path: "/w/new"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Evidence) != 2 || got.Evidence[0].Reason != task.ReasonOld || !got.Evidence[1].Verified || got.Phase != task.Claimed {
		t.Errorf("the second round: %+v", got)
	}
	// What the first round was closed with is not of this one.
	if again, err := s.Get(ctx, k.ID); err != nil || len(again.Evidence) != 2 || again.Summary != "second" {
		t.Errorf("read again: %+v, %v", again, err)
	}
}

func TestWhereATaskWorksAndWhatItChanged(t *testing.T) {
	s, _ := open(t)
	k := create(t, s, 1)
	if k.Changed != -1 || k.Copy != "" {
		t.Errorf("a new one: %+v", k)
	}
	if err := s.SetCopy(ctx, k.ID, "/copies/1", "mywhale/task-1-ab12"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChanged(ctx, k.ID, 4); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, k.ID); err != nil || got.Copy != "/copies/1" || got.Branch != "mywhale/task-1-ab12" || got.Changed != 4 || got.RunDir() != "/copies/1" {
		t.Errorf("got %+v, %v", got, err)
	}
	if k.RunDir() != "/w" {
		t.Errorf("without a copy it runs in %s", k.RunDir())
	}
	for _, err := range []error{s.SetCopy(ctx, 99, "/c", "b"), s.SetChanged(ctx, 99, 1)} {
		if !errors.Is(err, task.ErrNotFound) {
			t.Errorf("a task that is not there: %v", err)
		}
	}
}

func TestSnapshotsAreKeptPerTask(t *testing.T) {
	s, _ := open(t)
	k := create(t, s, 1)
	if _, ok, err := s.Snapshot(ctx, k.ID); ok || err != nil {
		t.Errorf("before there is one: %v, %v", ok, err)
	}
	want := task.Snapshot{Files: map[string]task.Stamp{"a.txt": {Size: 1, Modified: 5}}, Complete: true, AtRest: true}
	if err := s.SaveSnapshot(ctx, k.ID, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Snapshot(ctx, k.ID)
	if err != nil || !ok || !got.Complete || !got.AtRest || got.Files["a.txt"] != want.Files["a.txt"] {
		t.Errorf("got %+v, %v, %v", got, ok, err)
	}
	want.AtRest = false
	if err := s.SaveSnapshot(ctx, k.ID, want); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.Snapshot(ctx, k.ID); got.AtRest {
		t.Error("the second one did not take the place of the first")
	}
}

func TestWhatChangedInAFolder(t *testing.T) {
	dir := t.TempDir()
	put := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("keep.txt", "x")
	put("change.txt", "x")
	put("gone.txt", "x")
	put("sub/deep.txt", "x")
	put(".git/HEAD", "ref")
	before, err := task.Take(ctx, dir)
	if err != nil || !before.Complete || len(before.Files) != 4 {
		t.Fatalf("before: %+v, %v", before, err)
	}
	put("change.txt", "longer")
	put("sub/new.txt", "x")
	put(".git/HEAD", "another ref")
	os.Remove(filepath.Join(dir, "gone.txt"))
	after, err := task.Take(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	changed, complete := before.Changes(after)
	if !complete || !slices.Equal(changed, []string{"change.txt", "gone.txt", "sub/new.txt"}) {
		t.Errorf("changed: %v, complete %v", changed, complete)
	}
	if _, err := task.Take(ctx, filepath.Join(dir, "nothing")); err == nil {
		t.Error("a folder that is not there")
	}
	late, cancel := context.WithCancel(ctx)
	cancel()
	if cut, err := task.Take(late, dir); err != nil || cut.Complete {
		t.Errorf("out of time: %+v, %v", cut, err)
	}
	if _, complete := (task.Snapshot{}).Changes(after); complete {
		t.Error("against one that was cut short")
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestACopyOfARepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := t.TempDir()
	if task.Repo(repo) {
		t.Error("an empty folder is no repository")
	}
	git(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "a.txt")
	git(t, repo, "commit", "-q", "-m", "one")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("not committed"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "sub")
	os.Mkdir(sub, 0o755)
	if !task.Repo(repo) || task.Repo(sub) {
		t.Error("only the top of a checkout counts")
	}
	dest := filepath.Join(t.TempDir(), "copy")
	if err := task.MakeCopy(ctx, repo, dest, "mywhale/task-1-ab12"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "a.txt")); err != nil || string(got) != "one" {
		t.Errorf("the copy holds %q, %v", got, err)
	}
	if err := task.MakeCopy(ctx, repo, filepath.Join(t.TempDir(), "again"), "mywhale/task-1-ab12"); err == nil {
		t.Error("the same branch twice")
	}
}
