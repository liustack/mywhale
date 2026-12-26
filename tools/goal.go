package tools

import (
	"context"
	"fmt"
)

// ReachedKinds are the kinds of proof that a goal is reached: those of a task,
// and a long task of the whale's that the app checked.
var ReachedKinds = append(append([]string(nil), EvidenceKinds...), "task")

func (s *Server) addGoalTools() {
	add(s, OnDemand, "goal_reached",
		"Use when what you look after has come true: shows the user a card, and only their yes makes it done.\n"+
			"Say what is done in summary, and give the proof there is: a file you made, a command you ran in this chat, "+
			"a long task of yours that the app checked. The app checks it. Without proof the user decides alone. "+
			"Not for a goal that is kept, which has no end. Never say in the chat that the goal is done before the user agrees.",
		object(props{
			"summary": str("What is done, in the user's language, in a sentence or two.", MaxSummary),
			"evidence": list("Proof that it is done.", object(props{
				"kind": choice("file: something you made or changed. command: a command you ran in this chat, with what it printed. "+
					"link: a web page, which is shown but cannot be checked. task: a long task of yours.", ReachedKinds),
				"path":    str("For file: its absolute path.", MaxPath),
				"command": str("For command: the exact command you ran.", MaxCommand),
				"output":  str("For command: a short excerpt copied exactly from what it printed. The app looks for it in the real record.", MaxExcerpt),
				"url":     str("For link: the address, starting with http.", MaxURL),
				"task":    number("For task: the number of the long task."),
			}, "kind"), MaxEvidence),
		}, "summary"),
		func(ctx context.Context, c Caller, a struct {
			Summary  string     `json:"summary"`
			Evidence []Evidence `json:"evidence"`
		}) (string, error) {
			var v check
			v.text("summary", &a.Summary, MaxSummary, true)
			if len(a.Evidence) > MaxEvidence {
				v.fail("give at most %d pieces of evidence.", MaxEvidence)
			}
			for i, e := range a.Evidence {
				at := fmt.Sprintf("evidence %d: ", i+1)
				if e.Kind == "task" {
					v.id(at+"task", e.Task)
					continue
				}
				v.oneOf(at+"kind", e.Kind, ReachedKinds)
				v.evidence(at, &a.Evidence[i])
			}
			if v.err != nil {
				return "", v.err
			}
			if err := s.cfg.Backend.ProposeReached(ctx, c, Reached{Summary: a.Summary, Evidence: a.Evidence}); err != nil {
				return "", err
			}
			return "The user sees a card. It counts as done only once they agree. Until then, do not say it is done.", nil
		})
}
