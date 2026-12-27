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
	LostEvent        LostKind = "event"         // Targets are deleted from the user's calendar
	LostSeries       LostKind = "series"        // the same, with all later ones of the series
	LostReminder     LostKind = "reminder"      // Targets are deleted from the user's reminders
)

// LostKinds are all there are.
var LostKinds = []LostKind{LostFiles, LostFound, LostContent, LostUntracked, LostChanges, LostStash, LostBranch, LostRemote, LostRemoteBranch, LostEvent, LostSeries, LostReminder}

// Lost is one thing an action takes away for good.
type Lost struct {
	Kind LostKind `json:"kind"`
	// Targets are as the action has them. Of the kinds that are about named
	// things, none means that a step before it finds out which, unless Unseen.
	Targets []string `json:"targets,omitempty"`
	// Unseen says that something is lost for certain, and that the action does
	// not tell what: the target is in a variable, say. Targets has none then.
	Unseen bool `json:"unseen,omitempty"`
}

// Loss is what an action takes away that cannot be brought back. It holds what
// is certain and nothing else, be it only that something is lost and not what:
// an empty one means that nothing is known, never that the action is harmless.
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
				gone = append(gone, word(strings.TrimSpace(path)))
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
	one, piped, unseen := Lost{Kind: kind}, false, false
	for _, w := range targets {
		switch {
		case w.told():
			if !slices.Contains(one.Targets, string(w)) {
				one.Targets = append(one.Targets, string(w))
			}
		case strings.Contains(string(w), string(unknown)):
			unseen = true
		default:
			piped = true
		}
	}
	switch {
	case one.Targets != nil:
		l.More = l.More || piped || unseen
	case piped || all:
		l.More = l.More || unseen
	case !unseen:
		return
	case kind == LostFound: // in a folder that is not told, which leaves nothing to say but that
		one = Lost{Kind: LostFiles, Unseen: true}
	default:
		one.Unseen = true
	}
	l.merge(one)
}

// merge puts one more with the others of its kind. Next to one that says what
// is lost, another of which it cannot be told is More.
func (l *Loss) merge(one Lost) {
	at := func(like func(Lost) bool) int {
		return slices.IndexFunc(l.Things, func(t Lost) bool { return t.Kind == one.Kind && like(t) })
	}
	if one.Unseen {
		if i := at(func(Lost) bool { return true }); i < 0 {
			l.Things = append(l.Things, one)
		} else if !l.Things[i].Unseen {
			l.More = true
		}
		return
	}
	if i := at(func(t Lost) bool { return t.Unseen }); i >= 0 {
		l.Things[i], l.More = one, true
		return
	}
	i := at(func(t Lost) bool { return (t.Targets == nil) == (one.Targets == nil) })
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
