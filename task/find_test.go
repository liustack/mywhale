package task_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/task"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// ran is a command that began at noon plus after minutes and took one.
func ran(after int, command, output string) task.Ran {
	from := noon.Add(time.Duration(after) * time.Minute)
	return task.Ran{ResultID: int64(after + 1), Command: command, Output: output, OK: true, From: from, To: from.Add(time.Minute)}
}

func wrong(r task.Ran) task.Ran { r.OK = false; return r }

func find(t *testing.T, dir string, edited time.Time, rs ...task.Ran) []task.Evidence {
	t.Helper()
	got, err := task.Find(ctx, dir, rs, time.Time{}, edited)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// What a run of tests came to is read from what it printed, for the common
// tools, and only when the command ran tests.
func TestTestsAreCountedFromWhatTheyPrinted(t *testing.T) {
	const goes = "ok  \texample.com/a\t0.012s\nok  \texample.com/b\t(cached)\n?   \texample.com/c\t[no test files]\n"
	for name, c := range map[string]struct {
		ran  task.Ran
		want task.Tests
	}{
		"go, by package": {ran(0, "go test ./...", goes), task.Tests{Passed: 2, Packages: true}},
		"go, one failed": {wrong(ran(0, "cd app && go test ./... 2>&1", "--- FAIL: TestA (0.00s)\nFAIL\nFAIL\texample.com/a\t0.01s\nok  \texample.com/b\t0.02s\nFAIL\n[exit code: 1]")), task.Tests{Passed: 1, Failed: 1, Packages: true}},
		"go, one by one": {ran(0, "go test -v .", "--- PASS: TestA (0.00s)\n    --- PASS: TestA/x (0.00s)\n--- PASS: TestB (0.00s)\n--- SKIP: TestC (0.00s)\nPASS\nok  \ta\t0.01s"), task.Tests{Passed: 2, Skipped: 1}},
		"pytest":         {wrong(ran(0, "python3 -m pytest -q", "FAILED a.py::b\n\x1b[31m=== \x1b[31m\x1b[1m2 failed\x1b[0m, \x1b[32m10 passed\x1b[0m, 1 skipped, 1 error in 0.31s ===\x1b[0m\n[exit code: 1]")), task.Tests{Passed: 10, Failed: 3, Skipped: 1}},
		"jest":           {ran(0, "npm test", "Test Suites: 2 passed, 2 total\nTests:       1 skipped, 12 passed, 13 total\n"), task.Tests{Passed: 12, Skipped: 1}},
		"vitest":         {wrong(ran(0, "npx vitest run", " Test Files  1 failed | 1 passed (2)\n      Tests  2 failed | 10 passed (12)\n[exit code: 1]")), task.Tests{Passed: 10, Failed: 2}},
		"cargo":          {ran(0, "cargo test", "test result: ok. 4 passed; 0 failed; 1 ignored; 0 measured\n\ntest result: ok. 3 passed; 0 failed; 0 ignored; 0 measured\n"), task.Tests{Passed: 7, Skipped: 1}},
		"swift":          {ran(0, "swift test", "Executed 2 tests, with 0 failures (0 unexpected) in 0.1 seconds\nExecuted 9 tests, with 0 failures (0 unexpected) in 0.3 seconds\n"), task.Tests{Passed: 9}},
		"swift testing":  {ran(0, "swift test", "Executed 0 tests, with 0 failures (0 unexpected) in 0.0 seconds\n✔ Test run with 12 tests in 3 suites passed after 0.1 seconds.\n"), task.Tests{Passed: 12}},
		"mocha":          {wrong(ran(0, "yarn test", "  12 passing (30ms)\n  1 failing\n[exit code: 1]")), task.Tests{Passed: 12, Failed: 1}},
		"rspec":          {ran(0, "bundle exec rspec", "12 examples, 0 failures, 2 pending"), task.Tests{Passed: 10, Skipped: 2}},
		"node":           {ran(0, "node --test", "ℹ tests 5\nℹ pass 5\nℹ fail 0\nℹ skipped 0\n"), task.Tests{Passed: 5}},
		"by make":        {ran(0, "FOO=1 make -s test", goes), task.Tests{Passed: 2, Packages: true}},
		"did not build":  {wrong(ran(0, "cargo test", "error: could not compile\n[exit code: 101]")), task.Tests{}},
	} {
		t.Run(name, func(t *testing.T) {
			got := find(t, "", time.Time{}, c.ran)
			if len(got) != 1 || got[0].Kind != task.EvidenceTests || got[0].Tests == nil || *got[0].Tests != c.want {
				t.Fatalf("found %+v, want %+v", got, c.want)
			}
			bad := c.want.Failed > 0 || !c.ran.OK
			if got[0].Verified == bad || (got[0].Reason == task.ReasonTestsFailed) != bad || got[0].ResultID != c.ran.ResultID || got[0].Excerpt != c.ran.Command {
				t.Errorf("found %+v", got[0])
			}
		})
	}
}

// Words that look like a result are none when nothing was tested, and neither is
// a run nobody saw the end of.
func TestWhatIsNoRunOfTests(t *testing.T) {
	const goes = "ok  \texample.com/a\t0.012s\n"
	for name, r := range map[string]task.Ran{
		"a file read":            ran(0, "cat result.txt", "12 passed in 0.3s"),
		"words about tests":      ran(0, `echo "go test"`, goes),
		"a search for them":      ran(0, `grep -rn "go test" .`, goes),
		"no tests there":         ran(0, "go test ./...", "?   \ta\t[no test files]"),
		"nothing said":           ran(0, "make test", "done"),
		"stopped in the middle":  wrong(ran(0, "go test ./...", goes+"[killed by signal: SIGTERM]")),
		"left in the background": wrong(ran(0, "go test ./...", goes+"[still running after 60000ms; moved to background job bash-1]")),
		"cut short":              ran(0, "go test ./...", goes+"…"),
	} {
		if got := find(t, "", time.Time{}, r); len(got) != 0 {
			t.Errorf("%s: found %+v", name, got)
		}
	}
}

// It is the last run that counts, of each tool. One before files changed says so.
func TestTheLastRunOfTestsCounts(t *testing.T) {
	red := wrong(ran(0, "go test ./a", "FAIL\ta\t0.1s\n[exit code: 1]"))
	green := ran(2, "go test ./...", "ok  \ta\t0.1s\nok  \tb\t0.1s")
	js := ran(4, "npm test", "Tests:       3 passed, 3 total")
	got := find(t, "", noon.Add(time.Minute), red, green, js)
	if len(got) != 2 || got[0].ResultID != js.ResultID || got[1].ResultID != green.ResultID || !got[1].Verified || got[1].Tests.Stale {
		t.Fatalf("found %+v", got)
	}
	if got := find(t, "", noon.Add(3*time.Minute+time.Second), green, js); !got[1].Tests.Stale || got[0].Tests.Stale {
		t.Errorf("what changed after the first and before the second: %+v %+v", got[0].Tests, got[1].Tests)
	}
	// The last run broke before it could count anything, which no earlier one makes up for.
	broken := wrong(ran(6, "go test ./...", "a.go:1: syntax error\n[exit code: 1]"))
	if got := find(t, "", time.Time{}, green, broken); len(got) != 1 || got[0].Reason != task.ReasonTestsFailed || got[0].ResultID != broken.ResultID {
		t.Errorf("found %+v", got)
	}
}

// A pull request is one that was opened here, in the state the task last saw.
func TestThePullRequestItOpened(t *testing.T) {
	const url = "https://github.com/liustack/mywhale/pull/12"
	made := ran(0, `git push -u origin x && gh pr create --title "Fix" --body "see https://github.com/a/b/pull/3"`, "Creating pull request for x into main in liustack/mywhale\n\n"+url+"\n")
	view := func(n int, state string) task.Ran {
		return ran(1, "gh pr view "+strconv.Itoa(n)+" --json number,state", `{"number":`+strconv.Itoa(n)+`,"state":"`+state+`"}`)
	}
	for name, c := range map[string]struct {
		ran  []task.Ran
		want task.PullState
	}{
		"opened":             {[]task.Ran{made}, task.PullOpen},
		"as a draft":         {[]task.Ran{ran(0, "gh pr create --draft --fill", url)}, task.PullDraft},
		"a draft made ready": {[]task.Ran{ran(0, "gh pr create -d --fill", url), ran(1, "gh pr ready", "")}, task.PullOpen},
		"seen merged":        {[]task.Ran{made, view(12, "MERGED")}, task.PullMerged},
		"another one merged": {[]task.Ran{made, view(3, "MERGED")}, task.PullOpen},
		"closed":             {[]task.Ran{made, ran(1, "gh pr close 12", "")}, task.PullClosed},
		"another one closed": {[]task.Ran{made, ran(1, "gh pr close 3", "")}, task.PullOpen},
		// It may be waiting in a queue, and gh does not say.
		"told to merge": {[]task.Ran{made, ran(1, "gh pr merge --squash", "")}, task.PullUnknown},
	} {
		got := find(t, "", time.Time{}, c.ran...)
		if len(got) != 1 || got[0].Kind != task.EvidencePull || got[0].URL != url || !got[0].Verified || *got[0].Pull != (task.Pull{Number: 12, State: c.want}) {
			t.Errorf("%s: found %+v %+v", name, got, got)
		}
	}
	for name, r := range map[string]task.Ran{
		"it went wrong":     wrong(made),
		"it was there":      ran(0, "gh pr create --fill 2>&1 | cat", "a pull request for branch \"x\" into branch \"main\" already exists:\n"+url),
		"it only looked":    ran(0, "gh pr view 12", url),
		"it only spoke":     ran(0, `echo "gh pr create" `+url, url),
		"only what to push": ran(0, "git push", "remote: Create a pull request for 'x' on GitHub by visiting:\nremote: https://github.com/a/b/pull/new/x"),
	} {
		if got := find(t, "", time.Time{}, r); len(got) != 0 {
			t.Errorf("%s: found %+v", name, got)
		}
	}
}

// What an earlier round tested is of that round. Its pull request is still the
// one to look at.
func TestOnlyThePullRequestOutlivesItsRound(t *testing.T) {
	made := ran(0, "gh pr create --fill", "https://h/a/b/pull/7")
	tested := ran(1, "npm test", "Tests: 3 passed, 3 total")
	got, err := task.Find(ctx, "", []task.Ran{made, tested, ran(9, "ls", "")}, noon.Add(5*time.Minute), time.Time{})
	if err != nil || len(got) != 1 || got[0].Kind != task.EvidencePull {
		t.Errorf("found %+v, %v", got, err)
	}
}

type gitRepo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) gitRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	r := gitRepo{t, t.TempDir()}
	r.git(noon, "init", "-q", "-b", "main")
	return r
}

func (r gitRepo) git(at time.Time, args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	stamp := strconv.FormatInt(at.Unix(), 10) + " +0000"
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+stamp, "GIT_AUTHOR_DATE="+stamp)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r gitRepo) commit(at time.Time, subject string) {
	r.t.Helper()
	r.git(at, "commit", "-q", "--allow-empty", "-m", subject)
}

// Commits are read from git itself, and only those made while a command of the
// task ran: what the user commits meanwhile, and what was pulled, are not its work.
func TestCommitsAreReadFromGit(t *testing.T) {
	r := newRepo(t)
	if got := find(t, r.dir, time.Time{}, ran(0, "ls", "")); len(got) != 0 {
		t.Errorf("found %+v in a repository without a commit", got)
	}
	r.commit(noon.Add(-time.Hour), "before")
	r.commit(noon.Add(10*time.Second), "one")
	r.commit(noon.Add(20*time.Second), "taken back")
	r.git(noon.Add(30*time.Second), "reset", "-q", "--soft", "HEAD~1")
	r.commit(noon.Add(90*time.Second), "of the user")
	r.commit(noon.Add(2*time.Minute+5*time.Second), "two, with a slip")
	r.git(noon.Add(2*time.Minute+6*time.Second), "commit", "-q", "--amend", "--allow-empty", "-m", "two")
	rs := []task.Ran{ran(0, "./release.sh", ""), ran(2, "git commit -m two", "")}
	sub := filepath.Join(r.dir, "docs")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{r.dir, sub} {
		got := find(t, dir, time.Time{}, rs...)
		if len(got) != 1 || got[0].Kind != task.EvidenceCommits || !got[0].Verified {
			t.Fatalf("found %+v", got)
		}
		var subjects []string
		for _, c := range got[0].Commits {
			if len(c.Hash) != 40 {
				t.Errorf("hash %q", c.Hash)
			}
			subjects = append(subjects, c.Subject)
		}
		if !slices.Equal(subjects, []string{"two", "one"}) { // the latest first
			t.Errorf("commits %q", subjects)
		}
	}
	if got := find(t, t.TempDir(), time.Time{}, rs...); len(got) != 0 {
		t.Errorf("found %+v where there is no repository", got)
	}
}

func finish(t *testing.T, handed []task.Evidence, found ...task.Evidence) task.Task {
	t.Helper()
	s, c := open(t)
	k := create(t, s, 1)
	c.tick()
	if _, err := s.Finish(ctx, k.ID, "done", handed, found...); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, k.ID) // as it is kept
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// What the application found by itself is shown, and does not make a task done:
// nobody said that it is the proof. Tests that failed do keep it from being so.
func TestWhatWasFoundProvesNothingByItself(t *testing.T) {
	passed := task.Evidence{Kind: task.EvidenceTests, ResultID: 4, Excerpt: "go test", Verified: true, Tests: &task.Tests{Passed: 3, Packages: true}}
	failed := task.Evidence{Kind: task.EvidenceTests, ResultID: 5, Excerpt: "npm test", Reason: task.ReasonTestsFailed, Tests: &task.Tests{Failed: 1}}
	pull := task.Evidence{Kind: task.EvidencePull, ResultID: 6, URL: "https://h/a/b/pull/1", Verified: true, Pull: &task.Pull{Number: 1, State: task.PullOpen}}
	commits := task.Evidence{Kind: task.EvidenceCommits, Verified: true, Commits: []task.Commit{{Hash: "abc", Subject: "one"}}}
	good := task.Evidence{Kind: task.EvidenceCommand, ResultID: 9, Excerpt: "ls"}

	k := finish(t, nil, passed, pull, commits)
	if k.Phase != task.Claimed || len(k.Evidence) != 3 {
		t.Fatalf("with nothing handed in: %s %+v", k.Phase, k.Evidence)
	}
	if e := k.Evidence; *e[0].Tests != *passed.Tests || *e[1].Pull != *pull.Pull || !slices.Equal(e[2].Commits, commits.Commits) || !e[0].Found || !e[1].Verified {
		t.Errorf("kept as %+v", e)
	}
	if k := finish(t, []task.Evidence{good}, passed, commits); k.Phase != task.Verified {
		t.Errorf("with good evidence: %s", k.Phase)
	}
	if k := finish(t, []task.Evidence{good}, failed); k.Phase != task.Claimed || k.Evidence[1].Reason != task.ReasonTestsFailed {
		t.Errorf("with tests that failed: %s %+v", k.Phase, k.Evidence)
	}
}

// A thing handed in that the application found too shows once, as what it found.
func TestWhatIsHandedInAndFoundShowsOnce(t *testing.T) {
	tests := task.Evidence{Kind: task.EvidenceTests, ResultID: 4, Excerpt: "go test", Verified: true, Tests: &task.Tests{Passed: 3}}
	pull := task.Evidence{Kind: task.EvidencePull, ResultID: 6, URL: "https://h/a/b/pull/1", Verified: true, Pull: &task.Pull{Number: 1}}
	k := finish(t, []task.Evidence{{Kind: task.EvidenceCommand, ResultID: 4, Excerpt: "go test\nok"}, {Kind: task.EvidenceLink, URL: pull.URL}}, tests, pull)
	if k.Phase != task.Verified || len(k.Evidence) != 2 || k.Evidence[0].Tests == nil || k.Evidence[1].Pull == nil || k.Evidence[0].Found {
		t.Errorf("%s %+v", k.Phase, k.Evidence)
	}
}

// Only the application says these. The model cannot hand them in.
func TestFoundKindsCannotBeHandedIn(t *testing.T) {
	s, _ := open(t)
	for _, kind := range []task.EvidenceKind{task.EvidenceTests, task.EvidenceCommits, task.EvidencePull} {
		if _, err := s.Finish(ctx, create(t, s, 1).ID, "s", []task.Evidence{{Kind: kind, ResultID: 1, Verified: true}}); err == nil {
			t.Errorf("%s was taken", kind)
		}
	}
}

// Evidence kept before there was more to keep reads as it did.
func TestOldEvidenceIsReadAsBefore(t *testing.T) {
	i := slices.IndexFunc(task.Migrations, func(m db.Migration) bool { return m.ID == "task/0004-found" })
	if i < 0 {
		t.Fatal("there is no such migration")
	}
	file := filepath.Join(t.TempDir(), "a.db")
	d, err := db.Open(ctx, file, task.Migrations[:i]...)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{ // in the columns of then
		`INSERT INTO task (id, whale_id, title, brief, phase, message_id, routine_run_id, memory_id, work_dir, token_limit, created_at, updated_at, started_at)
			VALUES (1, 1, 't', 'b', 'verified', 1, 0, 0, '/w', 0, 1, 1, 1)`,
		`INSERT INTO task_evidence (task_id, round, kind, path, result_id, excerpt, url, verified, reason) VALUES (1, 0, 'command', '', 9, 'go test', '', 1, '')`,
	} {
		if _, err := d.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if d, err = db.Open(ctx, file, task.Migrations...); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got, err := task.NewStore(d, time.Now).Get(ctx, 1)
	if err != nil || len(got.Evidence) != 1 || got.Evidence[0].ResultID != 9 || !got.Evidence[0].Verified || got.Evidence[0].Found {
		t.Errorf("%+v, %v", got.Evidence, err)
	}
}
