// Package spend is the ledger of tokens used.
//
// Spending is recorded after each step, and Check is asked after recording,
// so a limit is passed by at most one step.
package spend

import (
	"errors"
	"time"
)

// Kind is what a step was.
type Kind string

const (
	KindTurn       Kind = "turn"
	KindCompaction Kind = "compaction"
	KindSubtask    Kind = "subtask"
	KindTrial      Kind = "trial" // of a routine that is tried out, before it runs
)

var (
	ErrKind     = errors.New("spend: unknown kind")
	ErrNegative = errors.New("spend: negative token count")
	ErrCached   = errors.New("spend: more from the cache than there was input")
	ErrAttended = errors.New("spend: nobody watches a long task or a routine run")
	ErrNoID     = errors.New("spend: id 0 names no task or run")
)

// New is one step to record.
type New struct {
	WhaleID  int64
	TaskID   int64 // 0 when not part of a long task
	RunID    int64 // routine run, 0 when not part of one
	Input    int64
	Cached   int64 // the part of Input that came from the cache, which is cheap
	Output   int64
	Kind     Kind
	Attended bool // the user was talking to the whale
	// Estimated marks a step nobody told the bill of.
	Estimated bool
	// Model did the step, empty when nobody knows. Entries from before it was
	// kept have none.
	Model string
}

// Entry is a recorded step.
type Entry struct {
	ID int64
	New
	At time.Time
}

// Total is a sum of tokens.
type Total struct {
	Input     int64
	Output    int64
	Cached    int64 // part of Input
	Estimated int64 // part of both, see New
}

// Sum is input and output together, which is what limits count.
func (t Total) Sum() int64 { return t.Input + t.Output }

// Totals are the sums an entry counts toward. Task and Run are zero for an
// entry that has none.
type Totals struct {
	Task          Total
	Run           Total
	WhaleDay      Total
	UnattendedDay Total // all whales
}

// Limits are token caps matching Totals. 0 means not set.
type Limits struct {
	Task          int64
	Run           int64
	WhaleDay      int64
	UnattendedDay int64
}

// Item names one of the limits.
type Item string

const (
	ItemTask          Item = "task"
	ItemRun           Item = "run"
	ItemWhaleDay      Item = "whale_day"
	ItemUnattendedDay Item = "unattended_day"
)

// Check says whether another step may start. A limit is used up once the
// total reaches it; over names each one that is. Pass only the limits that
// apply: UnattendedDay is no reason to stop a chat the user is in.
func Check(l Limits, t Totals) (ok bool, over []Item) {
	for _, c := range []struct {
		item  Item
		limit int64
		used  Total
	}{
		{ItemTask, l.Task, t.Task},
		{ItemRun, l.Run, t.Run},
		{ItemWhaleDay, l.WhaleDay, t.WhaleDay},
		{ItemUnattendedDay, l.UnattendedDay, t.UnattendedDay},
	} {
		if c.limit != 0 && c.used.Sum() >= c.limit {
			over = append(over, c.item)
		}
	}
	return len(over) == 0, over
}
