package task_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/task"
)

// A web page counts only when this very version of it was opened and nothing was
// wrong.
func TestAWebPageHasToBeSeen(t *testing.T) {
	at := time.Date(2026, 12, 25, 11, 0, 0, 5, time.UTC)
	for name, c := range map[string]struct {
		path string
		seen *task.Seen
		want task.Reason
	}{
		"sound":              {"/w/a.html", &task.Seen{Sound: true, Size: 1, Modified: at}, ""},
		"not looked at":      {"/w/a.html", nil, task.ReasonPageNotSeen},
		"in capitals":        {"/w/A.HTM", nil, task.ReasonPageNotSeen},
		"with errors":        {"/w/a.html", &task.Seen{Size: 1, Modified: at}, task.ReasonPageErrors},
		"changed since":      {"/w/a.html", &task.Seen{Sound: true, Size: 1, Modified: at.Add(-1)}, task.ReasonPageNotSeen},
		"another size since": {"/w/a.html", &task.Seen{Sound: true, Size: 2, Modified: at}, task.ReasonPageNotSeen},
		"no page":            {"/w/a.txt", nil, ""},
	} {
		s, _ := open(t)
		files(s, map[string]time.Time{"/w/a.html": at, "/w/A.HTM": at, "/w/a.txt": at})
		got, err := s.Finish(ctx, create(t, s, 1).ID, "s", []task.Evidence{{Kind: task.EvidenceFile, Path: c.path, Seen: c.seen}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		phase := task.Claimed
		if c.want == "" {
			phase = task.Verified
		}
		if got.Phase != phase || got.Evidence[0].Reason != c.want {
			t.Errorf("%s: %s, reason %q, want %s, %q", name, got.Phase, got.Evidence[0].Reason, phase, c.want)
		}
	}
}

func TestSeeAgain(t *testing.T) {
	page := func(path string) task.Evidence { return task.Evidence{Kind: task.EvidenceFile, Path: path} }
	for name, c := range map[string]struct {
		evidence []task.Evidence
		seen     task.Seen
		late     bool // the file was changed after the end
		phase    task.Phase
		reason   task.Reason
		changed  bool
	}{
		"sound":                  {evidence: []task.Evidence{page("a.html")}, seen: task.Seen{Sound: true}, phase: task.Verified, changed: true},
		"handed in twice":        {evidence: []task.Evidence{page("a.html"), page("a.html")}, seen: task.Seen{Sound: true}, phase: task.Verified, changed: true},
		"with errors":            {evidence: []task.Evidence{page("a.html")}, phase: task.Claimed, reason: task.ReasonPageErrors, changed: true},
		"next to a missing file": {evidence: []task.Evidence{page("a.html"), page("/w/none")}, seen: task.Seen{Sound: true}, phase: task.Claimed, changed: true},
		"changed after the end":  {evidence: []task.Evidence{page("a.html")}, seen: task.Seen{Sound: true}, late: true, phase: task.Claimed, reason: task.ReasonPageNotSeen},
	} {
		s, clock := open(t)
		at := clock.t.Add(time.Second)
		files(s, map[string]time.Time{"/w/a.html": at})
		k := create(t, s, 1)
		clock.tick()
		was, err := s.Finish(ctx, k.ID, "s", c.evidence, nil, nil)
		if err != nil || was.Phase != task.Claimed {
			t.Fatalf("%s: %+v, %v", name, was, err)
		}
		clock.tick()
		if c.late {
			at = clock.t
			files(s, map[string]time.Time{"/w/a.html": at})
		}
		c.seen.Size, c.seen.Modified = 1, at
		_, changed, err := s.SeeAgain(ctx, k.ID, "a.html", c.seen)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, k.ID)
		if err != nil {
			t.Fatal(err)
		}
		if changed != c.changed || got.Phase != c.phase || got.Evidence[0].Reason != c.reason || !got.EndedAt.Equal(was.EndedAt) {
			t.Errorf("%s: changed %v, %s, %+v, ended %v", name, changed, got.Phase, got.Evidence, got.EndedAt)
		}
	}
	// One that ended in another way stays as it is.
	s, _ := open(t)
	k := in(t, s, task.Failed)
	if got, changed, err := s.SeeAgain(ctx, k.ID, "a.html", task.Seen{Sound: true}); err != nil || changed || got.Phase != task.Failed {
		t.Errorf("a failed task: %s %v, %v", got.Phase, changed, err)
	}
}
