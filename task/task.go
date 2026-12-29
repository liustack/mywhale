// Package task keeps long tasks: work a whale sends off to be done on its own.
//
// A phase says what the task is waiting for now. Only Finish can call a task
// done, and it calls it Verified only when the application checked at least
// one piece of evidence itself and none turned out wrong. Otherwise the task is
// Claimed: the whale says so and nothing more.
package task

import (
	"errors"
	"slices"
	"time"
)

// Phase is what a task is waiting for.
type Phase string

const (
	Running          Phase = "running"
	AwaitingApproval Phase = "awaiting_approval"
	AwaitingAnswer   Phase = "awaiting_answer"
	AwaitingReview   Phase = "awaiting_review"
	Verified         Phase = "verified" // done, and checked
	Claimed          Phase = "claimed"  // the whale says it is done
	Failed           Phase = "failed"
	Interrupted      Phase = "interrupted"
	Stopped          Phase = "stopped"
)

// transitions lists every allowed change. A phase with no entry is final.
var transitions = map[Phase][]Phase{
	Running:          {AwaitingApproval, AwaitingAnswer, AwaitingReview, Verified, Claimed, Failed, Interrupted, Stopped},
	AwaitingApproval: {Running, Failed, Interrupted, Stopped},
	AwaitingAnswer:   {Running, Failed, Interrupted, Stopped},
	// Review needs no process, so a lost process does not interrupt it.
	AwaitingReview: {Running, Verified, Claimed, Failed, Stopped},
	// The user may give up on an interrupted task instead of restarting it.
	Interrupted: {Running, Stopped},
}

// CanMove reports whether a task may go from one phase to another.
func CanMove(from, to Phase) bool {
	return slices.Contains(transitions[from], to)
}

// Asleep says that a task is done and can be woken for more of the same job,
// see Store.Wake. One that was stopped or cut off is not: the user decides
// about those.
func Asleep(p Phase) bool { return p == Verified || p == Claimed || p == Failed }

var (
	ErrNotFound     = errors.New("task: not found")
	ErrNoOrigin     = errors.New("task: no message, routine run, memory or handoff caused it")
	ErrTransition   = errors.New("task: phase change not allowed")
	ErrOutcome      = errors.New("task: an outcome is set by Finish or Fail")
	ErrEvidenceKind = errors.New("task: unknown kind of evidence")
	// ErrNotInterrupted is for putting off one that does not wait to be gone on.
	ErrNotInterrupted = errors.New("task: not interrupted")
)

// Origin is what caused a task. At least one field is not zero.
type Origin struct {
	MessageID    int64
	RoutineRunID int64
	MemoryID     int64
	HandoffID    int64 // from another whale
	TrialID      int64 // a routine that is tried out, see ByWhale
}

// New is what a task is created from.
type New struct {
	WhaleID    int64
	Title      string
	Brief      string
	Origin     Origin
	WorkDir    string
	TokenLimit int64 // 0 means no limit
	// Follow says that its whale goes on by itself each time a round ends,
	// without waiting for the user.
	Follow bool
}

// Task is a long task as stored.
type Task struct {
	ID         int64
	WhaleID    int64
	Title      string
	Brief      string
	Phase      Phase
	Origin     Origin
	WorkDir    string
	TokenLimit int64
	CardID     int64  // the message that shows it, 0 before Place
	Note       string // where the whale says it is
	Summary    string
	// Evidence is what the latest round was closed with.
	Evidence []Evidence
	// Copy is a git worktree of WorkDir that the task works in, as another task
	// was writing in WorkDir when it began. Branch is that of the copy.
	Copy, Branch string
	// Round counts how often it was woken, see Store.Wake. FollowUp is what it
	// was woken for the last time, and WokenBy the message it was woken over, 0
	// for none.
	Round    int
	FollowUp string
	WokenBy  int64
	// Follow is that of New.
	Follow bool
	// Changed is how many files the latest round changed in the folder it works
	// in, -1 when that is not known.
	Changed int
	// Later is when one that is Interrupted comes back to the user, who put it
	// off until then. Zero when it was not put off. Any change of phase takes it
	// away. See Store.PutOff.
	Later     time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
	StartedAt time.Time // of the latest start
	WokenAt   time.Time // of the latest round, zero for the first
	EndedAt   time.Time // zero until the phase is final
}

// Run is the routine run the task works for now, 0 for none. A round after the
// first is more that the whale asked for, and not part of the run that began
// the task.
func (k Task) Run() int64 {
	if k.Round > 0 {
		return 0
	}
	return k.Origin.RoutineRunID
}

// RunDir is where the task works: its copy, or else WorkDir.
func (k Task) RunDir() string {
	if k.Copy != "" {
		return k.Copy
	}
	return k.WorkDir
}

// Since is when what the latest round made begins. A file counts from the first
// start of a round on: what was made before an interruption is of it too.
func (k Task) Since() time.Time {
	if k.WokenAt.After(k.CreatedAt) {
		return k.WokenAt
	}
	return k.CreatedAt
}

// EvidenceKind is the sort of proof handed in.
type EvidenceKind string

const (
	EvidenceFile    EvidenceKind = "file"
	EvidenceCommand EvidenceKind = "command"
	EvidenceLink    EvidenceKind = "link"
	// These only the application finds, see Find. Nobody hands them in.
	EvidenceTests   EvidenceKind = "tests"
	EvidenceCommits EvidenceKind = "commits"
	EvidencePull    EvidenceKind = "pull_request"
)

// Reason says why a piece of evidence did not pass.
type Reason string

const (
	ReasonNoPath     Reason = "no_path"
	ReasonRelative   Reason = "relative_path_without_work_dir"
	ReasonMissing    Reason = "file_missing"
	ReasonUnreadable Reason = "file_unreadable"
	ReasonNotFile    Reason = "not_a_file"
	ReasonOld        Reason = "older_than_start"
	ReasonEmpty      Reason = "file_empty"
	ReasonMismatch   Reason = "content_does_not_match_extension"
	ReasonNoResult   Reason = "no_tool_result"
	ReasonLink       Reason = "links_not_checked"
	ReasonOwnCommand Reason = "own_commands_prove_nothing"
	// The last run of the tests went wrong, see Evidence.Tests for how.
	ReasonTestsFailed Reason = "tests_failed"
	// Of a long task given as proof that a goal is reached: it is not one of
	// the whale's, or the app did not check it.
	ReasonTaskUnverified Reason = "task_not_verified"
	// Of a web page, see Seen.
	ReasonPageErrors  Reason = "page_has_errors"
	ReasonPageNotSeen Reason = "page_not_seen"
)

// Counts says whether evidence that did not pass for this reason is held against
// the task. A link and a command of ours are no proof, and no sign of a mistake.
func (r Reason) Counts() bool { return r != ReasonLink && r != ReasonOwnCommand }

// Seen is what came of opening a web page. It is of one version of the file, and
// says nothing of any other.
type Seen struct {
	Sound    bool // nothing was wrong with it
	Size     int64
	Modified time.Time
}

// Evidence is one piece of proof. Finish fills Verified and Reason of what is
// handed in and ignores what the caller put there.
type Evidence struct {
	Kind EvidenceKind
	Path string // file
	// ResultID is the number of a tool result in the engine's own record.
	// The caller must take it from that record, never from text the model
	// wrote: this package can only tell that it is there.
	ResultID int64
	Excerpt  string // command, with what it printed below, and tests, the command alone
	// Own says that the command has one of the application's own in it. It is not
	// kept.
	Own bool   `json:"-"`
	URL string // link, pull request
	// One of these is there for a kind that the application finds.
	Tests   *Tests   `json:",omitempty"`
	Commits []Commit `json:",omitempty"`
	Pull    *Pull    `json:",omitempty"`
	// Found says that nobody handed it in: the application saw it in what the task
	// did. It is shown, and is no proof that the task is done.
	Found bool `json:",omitempty"`
	// Seen is for a file that is a web page, which does not pass without it. It is
	// not kept.
	Seen     *Seen `json:"-"`
	Verified bool
	Reason   Reason
}
