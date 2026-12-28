package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Trashed is what became of one thing that was to go to the Trash. Exactly one of
// As and Why is set.
type Trashed struct {
	Path string // as it was given
	As   string // what it is called in the Trash
	Why  string // it was not moved, a sentence for the whale
}

func (s *Server) addTrashTools() {
	add(s, OnDemand, "trash_put",
		"Use when the user wants files or folders gone, deleted, cleaned up or thrown out: moves them to the Trash, where they can be put back. Never use rm for that.\n"+
			"You can move what you may write to. When the user wants to be asked before every change, you can name anything: the app asks them, and this waits for the answer. If the user has said what is to go, do not ask again yourself. If it is up to you what counts as old or useless, look first, and leave out what you are not sure of. "+
			"The result says for each path whether it was moved.",
		object(props{
			"paths":   list("Absolute paths of the files and folders, no wildcards. A folder goes with all that is in it.", map[string]any{"type": "string", "maxLength": MaxPath}, MaxFiles),
			"task_id": taskArg(),
		}, "paths"),
		func(ctx context.Context, c Caller, a struct {
			Paths []string `json:"paths"`
			inTask
		}) (string, error) {
			var v check
			switch {
			case len(a.Paths) == 0:
				v.fail("paths is required.")
			case len(a.Paths) > MaxFiles:
				v.fail("give at most %d paths at once.", MaxFiles)
			}
			for i := range a.Paths {
				v.path(fmt.Sprintf("paths %d", i+1), &a.Paths[i], true)
			}
			if v.err != nil {
				return "", v.err
			}
			all, err := s.cfg.Backend.Trash(ctx, c, a.Paths)
			if err != nil {
				return "", err
			}
			return trashed(all)
		})
}

// trashed says what became of each. It is a refusal when none was moved.
func trashed(all []Trashed) (string, error) {
	var b strings.Builder
	moved := len(all) - len(slices.DeleteFunc(slices.Clone(all), func(t Trashed) bool { return t.Why == "" }))
	if moved > 0 {
		fmt.Fprintf(&b, "In the Trash now, %d of %d. The app has seen them there, and your commands cannot look into the Trash:\n", moved, len(all))
		for _, t := range all {
			if t.Why == "" {
				fmt.Fprintf(&b, "- %s, called %s there\n", t.Path, t.As)
			}
		}
	}
	if moved == len(all) {
		return strings.TrimSpace(b.String()), nil
	}
	fmt.Fprintf(&b, "NOT moved, %d of %d:\n", len(all)-moved, len(all))
	for _, t := range all {
		if t.Why != "" {
			fmt.Fprintf(&b, "- %s: %s\n", t.Path, t.Why)
		}
	}
	b.WriteString("Do not use rm on these instead, nor any other way to delete them. Tell the user what was not moved and why.")
	if moved == 0 {
		return "", Refusal(b.String())
	}
	return b.String(), nil
}
