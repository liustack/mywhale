// Package approval keeps what whales ask the user: approvals of actions and
// questions.
//
// A request stays pending until the user decides or the process that asked is
// gone. Time alone never allows or denies it.
//
// When the process is gone the user may still approve the action and have it
// started again. That leaves a pre-approval which passes one new request with
// the same fingerprint, whale and task, so that a rerun which does something
// else is asked about again.
package approval

import (
	"encoding/json"
	"errors"
	"time"
)

// Kind is what sort of request it is.
type Kind string

const (
	KindApproval Kind = "approval"
	KindQuestion Kind = "question"
)

// Status is where a request stands.
type Status string

const (
	Pending Status = "pending"
	// Drafting is a request of the application itself that is still being
	// written: nothing waits for the user yet. Amend makes it Pending.
	Drafting  Status = "drafting"
	Allowed   Status = "allowed" // for a question: answered
	Denied    Status = "denied"
	Cancelled Status = "cancelled"
	Expired   Status = "expired" // the process is gone
)

var (
	ErrNotFound   = errors.New("approval: not found")
	ErrKind       = errors.New("approval: wrong kind of request")
	ErrDecided    = errors.New("approval: already decided")
	ErrNoAnswer   = errors.New("approval: empty answer")
	ErrNotExpired = errors.New("approval: only an expired request can be approved again")
	ErrReapproved = errors.New("approval: already approved again")
	ErrNoArgs     = errors.New("approval: no arguments to tell the action by")
	ErrBadJSON    = errors.New("approval: bad JSON")
)

// New is what a request is opened from.
type New struct {
	WhaleID int64
	TaskID  int64 // 0 for the main conversation
	Kind    Kind
	Tool    string
	Summary string
	Detail  json.RawMessage // what to show; nil when it cannot be seen
	Args    json.RawMessage // the tool's arguments, for the fingerprint
	About   json.RawMessage // what the action does to what is there now, nil when that is all in Args
	Loss    Loss            // what it takes away for good, where Args do not tell, see LossOf
	Choices []string        // offered answers to a question
	CallID  string          // dsh's number for the call
	// Standing is for a request the application carries out itself. No process
	// waits for it, so it does not expire with one.
	Standing bool
	// Drafting opens a standing request that is still being written, see
	// Drafting.
	Drafting bool
}

// Undecided says that nobody has decided it yet: it is pending, or still being
// written.
func (s Status) Undecided() bool { return s == Pending || s == Drafting }

// Request is an approval or question as stored.
type Request struct {
	ID          int64
	WhaleID     int64
	TaskID      int64
	Kind        Kind
	Tool        string
	Summary     string
	Detail      json.RawMessage
	About       json.RawMessage
	Choices     []string
	CallID      string
	Standing    bool
	Loss        Loss   // what approving it takes away for good, as far as known
	Fingerprint string // empty for a question and when there were no Args
	Status      Status
	PreApproved bool // allowed by a pre-approval, without asking
	Reapproved  bool // expired, and approved again since
	Answer      string
	// Later is when a pending request the user put off comes back, zero for one
	// that is not put off. Putting off decides nothing.
	Later     time.Time
	CreatedAt time.Time
	DecidedAt time.Time // zero while pending
}
