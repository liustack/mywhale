package approval

import (
	"encoding/json"
	"slices"
	"strings"
)

// LostKind says in which way something is lost.
type LostKind string

const (
	LostFiles        LostKind = "files"         // Targets are deleted
	LostFound        LostKind = "found"         // what find comes upon in Targets is deleted
	LostContent      LostKind = "content"       // what Targets hold is overwritten
	LostUntracked    LostKind = "untracked"     // files git does not track are deleted, everywhere without Targets
	LostChanges      LostKind = "changes"       // changes not committed are dropped, all of them without Targets
	LostStash        LostKind = "stash"         // changes put aside with git stash are dropped
	LostBranch       LostKind = "branch"        // Targets are deleted, merged or not
	LostRemote       LostKind = "remote"        // commits on a remote are replaced, on the branches in Targets if any
	LostRemoteBranch LostKind = "remote_branch" // Targets are deleted on a remote
)

// LostKinds are all there are.
var LostKinds = []LostKind{LostFiles, LostFound, LostContent, LostUntracked, LostChanges, LostStash, LostBranch, LostRemote, LostRemoteBranch}

// Lost is one thing an action takes away for good.
type Lost struct {
	Kind LostKind `json:"kind"`
	// Targets are as the action has them. Of the kinds that are about named
	// things, none means that a step before it finds out which.
	Targets []string `json:"targets,omitempty"`
}

// Loss is what an action takes away that cannot be brought back. It holds what
// is certain and nothing else: an empty one means that nothing is known, never
// that the action is harmless.
type Loss struct {
	Things []Lost `json:"things"`
	// More says that the action does the same to what cannot be told from it.
	More bool `json:"more,omitempty"`
}

// None says that nothing is known to be lost.
func (l Loss) None() bool { return len(l.Things) == 0 }

// LossOf reads it from a call of a tool.
func LossOf(tool string, args json.RawMessage) Loss {
	switch tool {
	case "bash":
		var a struct{ Command string }
		if json.Unmarshal(args, &a) != nil {
			return Loss{}
		}
		return lossOfCommand(a.Command)
	case "apply_patch":
		var a struct{ Input string }
		if json.Unmarshal(args, &a) != nil {
			return Loss{}
		}
		var gone []word
		for line := range strings.Lines(a.Input) {
			if path, ok := strings.CutPrefix(line, "*** Delete File: "); ok {
				gone = append(gone, word{text: strings.TrimSpace(path)})
			}
		}
		var l Loss
		l.add(LostFiles, gone, false)
		return l
	}
	return Loss{}
}

// add takes one more. all says that it is lost even when no target is named.
func (l *Loss) add(kind LostKind, targets []word, all bool) {
	one, piped := Lost{Kind: kind}, false
	for _, w := range targets {
		switch w.from {
		case fromText:
			if !slices.Contains(one.Targets, w.text) {
				one.Targets = append(one.Targets, w.text)
			}
		case fromBefore:
			piped = true
		case fromNowhere:
			l.More = true
		}
	}
	if one.Targets == nil {
		if !piped && !all || slices.ContainsFunc(l.Things, func(t Lost) bool { return t.Kind == kind && t.Targets == nil }) {
			return
		}
		l.Things = append(l.Things, one)
		return
	}
	l.More = l.More || piped
	i := slices.IndexFunc(l.Things, func(t Lost) bool { return t.Kind == kind && t.Targets != nil })
	if i < 0 {
		l.Things = append(l.Things, one)
		return
	}
	for _, t := range one.Targets {
		if !slices.Contains(l.Things[i].Targets, t) {
			l.Things[i].Targets = append(l.Things[i].Targets, t)
		}
	}
}
