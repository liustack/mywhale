package task

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Ran is a command a task ran, from the engine's own record.
type Ran struct {
	ResultID        int64
	Command, Output string
	OK              bool // it ran to its end and exited with 0
	From, To        time.Time
}

// Tests is what a run of tests came to. All of it is 0 when it broke off before
// any were counted.
type Tests struct {
	Passed  int `json:"passed,omitempty"`
	Failed  int `json:"failed,omitempty"`
	Skipped int `json:"skipped,omitempty"`
	// Packages says that these are packages. Go prints no more by default.
	Packages bool `json:"packages,omitempty"`
	// Stale says that a file was changed after it.
	Stale bool `json:"stale,omitempty"`
}

// Commit is one of git.
type Commit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
}

// Pull is a pull request, as the task last saw it.
type Pull struct {
	Number int       `json:"number"`
	State  PullState `json:"state,omitempty"`
}

// PullState is where a pull request stands.
type PullState string

const (
	// PullUnknown is for one that was told to merge. It may wait in a queue, and
	// the command does not say.
	PullUnknown PullState = ""
	PullOpen    PullState = "open"
	PullDraft   PullState = "draft"
	PullMerged  PullState = "merged"
	PullClosed  PullState = "closed"
)

// Find gives what a task did that can be told from its record and from git, and
// needs nobody's word: the pull requests it opened, and of what it did since the
// last run of the tests by each tool, and its commits in the repository around
// dir. ran is all it ever ran, in that order, and edited when it last changed a
// file, zero for never.
// Nothing goes over the network, so how a pull request stands is what the task
// last saw. What cannot be told for sure is left out. With an error the rest is
// still good.
func Find(ctx context.Context, dir string, ran []Ran, since, edited time.Time) ([]Evidence, error) {
	out := pulls(ran)
	ran = slices.DeleteFunc(slices.Clone(ran), func(r Ran) bool { return r.From.Before(since) })
	out = append(out, tests(ran, edited)...)
	made, err := commits(ctx, dir, ran)
	if len(made) > 0 {
		out = append(out, Evidence{Kind: EvidenceCommits, Commits: made, Verified: true})
	}
	return out, err
}

var (
	quoted = regexp.MustCompile(`"(?:\\.|[^"\\])*"|'[^']*'`)
	color  = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	// exited is what dsh puts under the output of a command that ran to its end and
	// went wrong.
	exited = regexp.MustCompile(`\[exit code: \d+\]`)
)

// begins is where a command starts in a line of the shell, with what may stand
// in front of its name.
const begins = `(?m)(?:^|[;&|(])\s*(?:\w+=\S*\s+)*(?:(?:time|env|npx|bunx|uv run|poetry run|pnpm exec|bundle exec|python[\d.]*\s+-m)\s+)*`

// tester finds a command that runs tests.
var tester = regexp.MustCompile(begins + `(?:go\s+test|pytest|py\.test|jest|vitest|mocha|rspec|cargo\s+(?:nextest|test)|swift\s+test|xcodebuild\s[^;&|\n]*\btest|node\s+--test|` +
	`(?:npm|pnpm|yarn|bun|make|just)\s+(?:-\S+\s+)*(?:run\s+)?(?:(?:[\w-]+[-_:])?tests?(?:[-_:][\w:-]*)?|check))(?:\s|[;&|)]|$)`)

// tests gives the last run by each tool, the latest first.
func tests(ran []Ran, edited time.Time) (out []Evidence) {
	seen := map[string]bool{}
	last := true
	for _, r := range slices.Backward(ran) {
		if !tester.MatchString(quoted.ReplaceAllString(r.Command, `""`)) {
			continue
		}
		text := color.ReplaceAllString(r.Output, "")
		by, n := counted(text)
		ended := r.OK || exited.MatchString(text)
		switch {
		case n.Failed == 0 && !ended, by == "" && r.OK, by != "" && seen[by]:
			continue // it says nothing
		case by == "" && !last:
			continue // a later one got further
		}
		last, seen[by] = false, true
		n.Stale = edited.After(r.To)
		e := Evidence{Kind: EvidenceTests, ResultID: r.ResultID, Excerpt: r.Command, Tests: &n, Verified: r.OK && n.Failed == 0}
		if !e.Verified {
			e.Reason = ReasonTestsFailed
		}
		out = append(out, e)
		if by == "" {
			return out // which tool it was cannot be told, so none before it is the last of its kind
		}
	}
	return out
}

// format reads what one tool prints. count is false for a text it did not print.
type format struct {
	name  string
	count func(text string) (Tests, bool)
}

var formats = []format{
	{"go", goTests},
	{"pytest", words(`(?m)^=*\s*((?:\d+ [a-z]+(?:, )?)+) in [\d.]+`)},
	{"jest", words(`(?m)^\s*Tests:?\s+(\d+ (?:passed|failed|skipped|todo).*)$`)},
	{"cargo", words(`(?m)^test result: \w+\. (.*)$`)},
	{"swift", swiftTests},
	{"mocha", words(`(?m)^\s+(\d+ (?:passing|failing|pending))\b`)},
	{"rspec", rspecTests},
	{"node", nodeTests},
}

// counted reads the outcome of a run of tests. by is the tool, empty when there
// is nothing to count.
func counted(text string) (by string, n Tests) {
	if strings.HasSuffix(text, "…") {
		return "", Tests{} // the end is not on record
	}
	for _, f := range formats {
		if n, ok := f.count(text); ok && n.Passed+n.Failed > 0 {
			return f.name, n
		}
	}
	return "", Tests{}
}

var (
	number    = regexp.MustCompile(`(\d+) ([a-z]+)`)
	goPackage = regexp.MustCompile(`(?m)^(ok|FAIL)[ \t]+\S+`)
	goSingle  = regexp.MustCompile(`(?m)^--- (PASS|FAIL|SKIP): `)
	goEach    = regexp.MustCompile(`(?m)^(?:--- PASS|=== RUN)`)
	xctest    = regexp.MustCompile(`Executed (\d+) tests?, with (?:(\d+) tests? skipped and )?(\d+) failures?`)
	swiftRun  = regexp.MustCompile(`Test run with (\d+) tests?(?: in \d+ suites?)? (?:passed|failed)(?:.* with (\d+) issues?)?`)
	rspec     = regexp.MustCompile(`(\d+) examples?, (\d+) failures?(?:, (\d+) pending)?`)
	nodeLine  = regexp.MustCompile(`(?m)^(?:#|ℹ) (pass|fail|skipped) (\d+)$`)
)

// words is for the tools that write it out: 2 failed, 10 passed. Each line that
// matches counts.
func words(line string) func(string) (Tests, bool) {
	re := regexp.MustCompile(line)
	return func(text string) (n Tests, ok bool) {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			ok = true
			for _, w := range number.FindAllStringSubmatch(m[1], -1) {
				switch w[2] {
				case "passed", "passing":
					n.Passed += atoi(w[1])
				case "failed", "failing", "error", "errors":
					n.Failed += atoi(w[1])
				case "skipped", "ignored", "pending", "todo":
					n.Skipped += atoi(w[1])
				}
			}
		}
		return n, ok
	}
}

func goTests(text string) (n Tests, ok bool) {
	packages := goPackage.FindAllStringSubmatch(text, -1)
	if len(packages) == 0 {
		return n, false
	}
	broken := 0
	for _, m := range packages {
		if m[1] == "FAIL" {
			broken++
		}
	}
	if !goEach.MatchString(text) {
		return Tests{Passed: len(packages) - broken, Failed: broken, Packages: true}, true
	}
	for _, m := range goSingle.FindAllStringSubmatch(text, -1) {
		switch m[1] {
		case "PASS":
			n.Passed++
		case "FAIL":
			n.Failed++
		default:
			n.Skipped++
		}
	}
	n.Failed = max(n.Failed, broken) // a package that does not build has no test that failed
	return n, true
}

// swiftTests adds the two kinds of tests up. The last line of XCTest is of all.
func swiftTests(text string) (n Tests, ok bool) {
	if all := xctest.FindAllStringSubmatch(text, -1); len(all) > 0 {
		m := all[len(all)-1]
		n.Skipped, n.Failed = atoi(m[2]), atoi(m[3])
		n.Passed, ok = max(atoi(m[1])-n.Skipped-n.Failed, 0), true
	}
	for _, m := range swiftRun.FindAllStringSubmatch(text, -1) {
		bad := min(atoi(m[2]), atoi(m[1]))
		n.Passed, n.Failed, ok = n.Passed+atoi(m[1])-bad, n.Failed+bad, true
	}
	return n, ok
}

func rspecTests(text string) (n Tests, ok bool) {
	m := rspec.FindStringSubmatch(text)
	if m == nil {
		return n, false
	}
	n.Failed, n.Skipped = atoi(m[2]), atoi(m[3])
	n.Passed = max(atoi(m[1])-n.Failed-n.Skipped, 0)
	return n, true
}

func nodeTests(text string) (n Tests, ok bool) {
	for _, m := range nodeLine.FindAllStringSubmatch(text, -1) {
		ok = true
		switch m[1] {
		case "pass":
			n.Passed += atoi(m[2])
		case "fail":
			n.Failed += atoi(m[2])
		default:
			n.Skipped += atoi(m[2])
		}
	}
	return n, ok
}

// atoi reads digits that a pattern has found, or nothing at all.
func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

var (
	pullCommand = regexp.MustCompile(begins + `gh\s+pr\s+(create|ready|close|reopen|merge|view)\b([^;&|\n]*)`)
	pullURL     = regexp.MustCompile(`https://[^\s/]+/[^\s/]+/[^\s/]+/pull/(\d+)`)
	pullNumber  = regexp.MustCompile(`(?:^|\s)(?:\S*/pull/)?(\d+)(?:\s|$)`)
	draftFlag   = regexp.MustCompile(`(?:^|\s)(?:-d|--draft)(?:\s|$)`)
)

// pulls gives the pull requests that were opened, each in its last known state.
func pulls(ran []Ran) (out []Evidence) {
	for _, r := range ran {
		if !r.OK {
			continue
		}
		for _, m := range pullCommand.FindAllStringSubmatch(quoted.ReplaceAllString(r.Command, `""`), -1) {
			do, rest := m[1], m[2]
			if do == "create" {
				urls := pullURL.FindAllStringSubmatch(r.Output, -1)
				if len(urls) == 0 || strings.Contains(r.Output, "already exists") {
					continue
				}
				url := urls[len(urls)-1]
				p := &Pull{Number: atoi(url[1]), State: PullOpen}
				if draftFlag.MatchString(rest) {
					p.State = PullDraft
				}
				out = append(out, Evidence{Kind: EvidencePull, ResultID: r.ResultID, URL: url[0], Pull: p, Verified: true})
				continue
			}
			of := 0 // that of the branch
			if n := pullNumber.FindStringSubmatch(rest); n != nil {
				of = atoi(n[1])
			}
			var now struct {
				Number int
				State  string
				Draft  bool `json:"isDraft"`
			}
			if do == "view" {
				if json.Unmarshal([]byte(r.Output), &now) != nil || now.State == "" {
					continue
				}
				of = cmp.Or(now.Number, of)
			}
			for _, e := range out {
				if of != 0 && of != e.Pull.Number {
					continue
				}
				switch do {
				case "ready", "reopen":
					e.Pull.State = PullOpen
				case "close":
					e.Pull.State = PullClosed
				case "merge":
					e.Pull.State = PullUnknown
				case "view":
					e.Pull.State = map[string]PullState{"OPEN": PullOpen, "MERGED": PullMerged, "CLOSED": PullClosed}[now.State]
					if now.Draft && e.Pull.State == PullOpen {
						e.Pull.State = PullDraft
					}
				}
			}
		}
	}
	return out
}

// maxCommits is how far back git is asked.
const maxCommits = 500

var made = regexp.MustCompile(`^HEAD@\{(\d+)\}\t(\w+)\t(?:commit|cherry-pick|revert)\b`)

// commits gives those made in the repository around dir while a command ran, the
// latest first. git notes when each was made here, which tells them from what
// was pulled. One that was taken back or replaced since is not among them.
func commits(ctx context.Context, dir string, ran []Ran) ([]Commit, error) {
	if len(ran) == 0 || !inRepo(dir) {
		return nil, nil
	}
	if _, err := git(ctx, dir, "rev-parse", "--quiet", "--verify", "HEAD"); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && ctx.Err() == nil {
			return nil, nil // there is no commit yet
		}
		return nil, err
	}
	log, err := git(ctx, dir, "log", "-g", "--date=unix", "--format=%gd%x09%H%x09%gs", "-n", strconv.Itoa(maxCommits), "HEAD", "--")
	if err != nil {
		return nil, err
	}
	here := map[string]bool{}
	for line := range strings.Lines(log) {
		m := made.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		at, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("task: commits in %s: %w", dir, err)
		}
		if slices.ContainsFunc(ran, func(r Ran) bool { return r.From.Unix() <= at && at <= r.To.Unix() }) {
			here[m[2]] = true
		}
	}
	if len(here) == 0 {
		return nil, nil
	}
	log, err = git(ctx, dir, "log", "--format=%H%x09%s", "-n", strconv.Itoa(maxCommits), "HEAD", "--")
	if err != nil {
		return nil, err
	}
	var out []Commit
	for line := range strings.Lines(log) {
		if hash, subject, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t"); here[hash] {
			out = append(out, Commit{Hash: hash, Subject: subject})
		}
	}
	return out, nil
}

// inRepo says whether a folder is in a git checkout, without running git, see
// Repo.
func inRepo(dir string) bool {
	if dir == "" {
		return false
	}
	for ; ; dir = filepath.Dir(dir) {
		if Repo(dir) {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// git asks something of a repository and changes nothing in it. What its own
// settings would have run to answer is left out.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "log.showSignature=false", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("task: git %s in %s: %w", args[0], dir, err)
	}
	return string(out), nil
}
