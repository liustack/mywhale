package engine_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

var han = regexp.MustCompile(`\p{Han}`)

// A whale is told the same whatever language the interface is in, as nothing
// the engine is made of can know which one that is.
func TestTheEngineKnowsNoLanguage(t *testing.T) {
	const module = "github.com/liustack/mywhale/"
	seen := map[string]bool{}
	var walk func(pkg string)
	walk = func(pkg string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		pkgs, err := parser.ParseDir(token.NewFileSet(), filepath.Join("..", pkg), func(f fs.FileInfo) bool {
			return !strings.HasSuffix(f.Name(), "_test.go")
		}, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pkgs {
			for _, f := range p.Files {
				for _, i := range f.Imports {
					path, err := strconv.Unquote(i.Path.Value)
					if err != nil {
						t.Fatal(err)
					}
					if path == module+"locales" || strings.HasPrefix(path, "github.com/liustack/mygo") {
						t.Errorf("%s imports %s", pkg, path)
					}
					if in, ok := strings.CutPrefix(path, module); ok {
						walk(in)
					}
				}
			}
		}
	}
	walk("engine")
	if len(seen) < 5 {
		t.Errorf("went through %d packages only", len(seen))
	}
}

// appWords are the two words of the app a whale is told in Chinese too, as it says
// them to the user. Nothing else in a prompt is.
var appWords = strings.NewReplacer("支线 in Chinese", "", "自动化 in Chinese", "")

// So is what a whale is told about itself, however that came about.
func TestWhatAWhaleIsToldAboutItselfIsEnglish(t *testing.T) {
	for _, w := range []whale.Whale{
		{Name: "Whale", Primary: true}, {Name: "Plan five…"}, {Name: "Blue", NameByUser: true}, {Name: "Blue", DutyByUser: true},
		{Name: "Tokyo Trip", Duty: "Five days"}, {Name: "Tokyo Trip", Duty: "Five days", DutyByUser: true},
	} {
		if text := engine.PersonaText(w.Primary) + engine.YouText(w); han.MatchString(appWords.Replace(text)) {
			t.Errorf("%+v is told:\n%s", w, text)
		}
	}
}

// Everything a whale can be told of how work went, one line for each code.
func TestHowWorkWentIsPinned(t *testing.T) {
	var b strings.Builder
	line := func(name, text string) {
		if strings.TrimSpace(text) == "" || han.MatchString(text) {
			t.Errorf("%s is told as %q", name, text)
		}
		b.WriteString(name + ": " + text + "\n")
	}
	bad := []engine.TaskEvidence{{Kind: "file", Path: "/a/x.txt", Reason: "missing"}}
	for _, o := range []engine.Outcome{
		{Phase: task.Verified, Summary: "All sorted."}, {Phase: task.Claimed, Summary: "All sorted.", Unproven: bad}, {Phase: task.Claimed},
		{Phase: task.Failed, Summary: "It wants a login."}, {Phase: "from_a_later_version", Summary: "All sorted."},
	} {
		line(string(o.Phase), engine.OutcomeText(o))
	}
	for _, kind := range append(enginetest.Codes(t, "NoticeKind"), "from_a_later_version") {
		n := engine.Notice{Kind: engine.NoticeKind(kind), Detail: "bash: ls"}
		if n.Kind == engine.NoticeFailed {
			for _, p := range append(enginetest.Codes(t, "Problem"), "from_a_later_version") {
				n.Problem = engine.Problem(p)
				line(kind+" "+p, engine.OutcomeText(engine.Outcome{Phase: task.Interrupted, Why: &n}))
			}
			continue
		}
		for _, limit := range enginetest.Codes(t, "LimitKind") {
			n.Over = &engine.Spending{Limit: engine.LimitKind(limit), Used: 60, Cap: 50}
			name := kind
			if n.Kind == engine.NoticeOverLimit {
				name += " " + limit
			}
			line(name, engine.OutcomeText(engine.Outcome{Phase: task.Interrupted, Why: &n}))
			if n.Kind != engine.NoticeOverLimit {
				break
			}
		}
		if n.Left = []string{"make"}; n.Kind == engine.NoticeCutOff || n.Kind == engine.NoticeQuit {
			line(kind+" with commands", engine.OutcomeText(engine.Outcome{Phase: task.Interrupted, Why: &n}))
		}
	}
	for _, reason := range append(enginetest.Codes(t, "HandoffReason"), "from_a_later_version") {
		h := engine.Handoff{To: engine.HandoffSide{Name: "Bai"}, Text: "How much?", Status: engine.HandoffFailed, Reason: engine.HandoffReason(reason), Problem: engine.Offline}
		line("no answer, "+reason, engine.AnswerText(h))
	}
	line("an answer with a task", engine.AnswerText(engine.Handoff{
		To: engine.HandoffSide{Name: "Bai"}, Text: "How much?", Status: engine.HandoffDone, Answer: "On it.",
		Results: []engine.Outcome{{Phase: task.Verified, Summary: "300."}},
	}))
	pinned(t, "outcomes.txt", b.String())
}
