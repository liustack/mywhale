package engine

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// findTime is how long git may take to say what a task committed.
const findTime = 5 * time.Second

// edits are the tools of dsh that change a file.
var edits = map[string]bool{"write": true, "edit": true, "apply_patch": true}

// findIn gives what the application can tell of the latest round of a task by
// itself, see task.Find.
func (e *Engine) findIn(ctx context.Context, k task.Task) ([]task.Evidence, error) {
	ctx, cancel := context.WithTimeout(ctx, findTime)
	defer cancel()
	var ran []task.Ran
	var edited time.Time
	err := e.eachTool(k.WhaleID, k.CardID, func(m whale.Message, d toolData) bool {
		ended := m.CreatedAt.Add(time.Duration(d.TookMS) * time.Millisecond)
		if d.EndedMS != 0 {
			ended = time.UnixMilli(d.EndedMS)
		}
		if edits[d.Tool] && !d.Failed && ended.After(edited) {
			edited = ended
		}
		var a struct {
			Command string `json:"command"`
		}
		if d.Failed || json.Unmarshal([]byte(d.Args), &a) != nil || a.Command == "" {
			return true
		}
		ran = append(ran, task.Ran{ResultID: m.ID, Command: a.Command, Output: d.Output, OK: d.Succeeded, From: m.CreatedAt, To: ended})
		return true
	})
	if err != nil {
		return nil, err
	}
	slices.Reverse(ran)
	found, err := task.Find(ctx, k.RunDir(), ran, k.Since(), edited)
	if err != nil {
		e.log(err) // the rest of it stands
	}
	return found, nil
}
