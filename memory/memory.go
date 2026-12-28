// Package memory keeps what whales remember: short facts, one per row, each
// with where it came from.
//
// What the field does, and what we do past it (checked 2026-12):
//   - OpenClaw stamps every memory with an origin the runtime decides (owner,
//     agent, untrusted) and marks a turn as untrusted once a tool returns
//     outside content. It dropped keeping such memories out of its always-on
//     files. Here outside content can never be resident, and a claim to quote
//     the user is checked against the chat log.
//   - Letta caps the size of the memory that is always in context and keeps
//     its history in git. Here a write over the cap is refused, so the whale
//     has to merge first, and nothing is cut or pushed out.
//   - mem0 logs the old and new text of every change. Here changes are also
//     grouped in batches that can be undone whole, or not at all.
//
// Evidence covers the current turn only. A page read in an earlier turn and
// repeated by the model later is judged like any other write, which is why the
// quote is shown next to the memory.
package memory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Profile is the owner of "my profile", which every whale sees.
const Profile int64 = 0

// Kind of a memory.
type Kind string

// The kinds.
const (
	Fact       Kind = "fact"
	Agreement  Kind = "agreement"
	Correction Kind = "correction"
)

// Origin says where a memory came from. The store decides it from Evidence.
type Origin string

// The origins.
const (
	FromUser Origin = "user"     // the user said it, or wrote it by hand
	Inferred Origin = "inferred" // the whale worked it out
	External Origin = "external" // written after reading outside content
)

// Importance of a memory.
const (
	MinImportance     = 1
	DefaultImportance = 3
	MaxImportance     = 5
)

// Demotion says why a memory asked to be resident was saved as not resident.
type Demotion string

// The demotions.
const (
	DemotedUnconfirmed Demotion = "inferred memories stay out until the user confirms them"
	DemotedExternal    Demotion = "outside content is never resident"
)

// Errors of the rules.
var (
	ErrNotFound      = errors.New("memory: not found")
	ErrEmptyContent  = errors.New("memory: content is empty")
	ErrBadKind       = errors.New("memory: unknown kind")
	ErrBadImportance = errors.New("memory: importance out of range")
	ErrNotYours      = errors.New("memory: belongs to another whale")
	ErrOtherOwner    = errors.New("memory: replacement has a different owner")
	ErrUnconfirmed   = errors.New("memory: inferred memory needs the user's confirmation")
	ErrExternal      = errors.New("memory: outside content can never be resident")
	ErrExternalSeen  = errors.New("memory: this turn read outside content, so memories the user said or confirmed cannot be touched, ask the user to change it")
	ErrSuperseded    = errors.New("memory: replaced by a newer one")
	ErrDeleted       = errors.New("memory: deleted")
	ErrNotDeleted    = errors.New("memory: not deleted")
	ErrOverBudget    = errors.New("memory: over the resident budget")
	ErrConflict      = errors.New("memory: changed since that batch")
	ErrProfile       = errors.New("memory: the profile is not a whale")
)

// BudgetError is ErrOverBudget with the numbers, in characters.
type BudgetError struct {
	WhaleID int64 // the owner whose budget it is
	Used    int   // before the refused change
	Need    int   // after it
	Budget  int
	// MemoryID is set by Undo: a memory it would have made resident again.
	MemoryID int64
}

func (e *BudgetError) Error() string {
	return fmt.Sprintf("%v: owner %d uses %d of %d characters, this needs %d",
		ErrOverBudget, e.WhaleID, e.Used, e.Budget, e.Need)
}

// Is makes errors.Is(err, ErrOverBudget) true.
func (e *BudgetError) Is(target error) bool { return target == ErrOverBudget }

// ReplaceError is a rule against taking the place of one memory.
type ReplaceError struct {
	MemoryID int64
	Err      error
}

func (e *ReplaceError) Error() string { return fmt.Sprintf("%v: replacing %d", e.Err, e.MemoryID) }

func (e *ReplaceError) Unwrap() error { return e.Err }

// Memory is one remembered fact.
type Memory struct {
	ID      int64
	WhaleID int64 // owner, or Profile
	Kind    Kind
	Content string
	// Aliases are other ways the user may refer to what the memory is about,
	// each on a line, searched but never shown. A whale gives them when it
	// writes the memory, and a change of Content clears them.
	Aliases string
	// Job and Full are how a job is done, see full.go. Both or neither.
	Job        string // what the job is called, a few words
	Full       string // Markdown
	Origin     Origin
	MessageID  int64  // the message it came from, 0 for none
	Quote      string // the user's words, set when Origin is FromUser
	Resident   bool   // given to the whale at the start of every session
	Confirmed  bool   // the user vouched for it
	Importance int
	CreatedAt  time.Time
	UpdatedAt  time.Time // last change of Content

	SupersededBy int64     // 0 for none
	DeletedAt    time.Time // zero while not deleted
}

// QuoteFinder looks a quote up among what the user said to a whale.
type QuoteFinder interface {
	FindUserQuote(ctx context.Context, whaleID int64, quote string) (messageID int64, ok bool, err error)
}

// Evidence is what the engine knows about the turn a whale writes in. The
// model has no say in it.
type Evidence struct {
	Speaker   int64 // the whale that is writing
	Task      int64 // the long task it is writing in, 0 for its main chat
	MessageID int64 // the user message the turn answers, 0 for none
	// ExternalSeen: since the last user message the whale read a web page, a
	// file or a tool result.
	ExternalSeen bool
	// InFront: the user is in the chat with this whale, and the turn answers
	// them. It is no routine, no round of tidying up and no other whale asking.
	InFront bool
	Quotes  QuoteFinder
}

// Says tells whether quote is in the very message this turn answers.
func (e Evidence) Says(ctx context.Context, quote string) (bool, error) {
	if strings.TrimSpace(quote) == "" || e.MessageID == 0 {
		return false, nil
	}
	id, ok, err := e.Quotes.FindUserQuote(ctx, e.Speaker, quote)
	return ok && id == e.MessageID, err
}

// Draft is a memory a whale asks to write.
type Draft struct {
	WhaleID int64 // Evidence.Speaker or Profile
	Kind    Kind
	Content string
	// Aliases are other ways to say what the memory is about, found but never
	// shown. Dropped when this turn read outside content.
	Aliases []string
	// Job and Full are how a job is done. They take more than a line does, see
	// ErrNotAgreed, and such a memory is resident whatever is asked.
	Job, Full string
	Quote     string // what the whale claims the user said, may be empty
	Resident  bool
	// NotResident asks for it to stay out of view. With neither, it is resident
	// if what it replaces was: an agreement does not leave the context of a
	// whale unless somebody says so.
	NotResident bool
	Importance  int   // 0 for DefaultImportance
	Replaces    int64 // a memory this one takes the place of, 0 for none
}

// UserDraft is a memory the user writes by hand in the interface.
type UserDraft struct {
	WhaleID    int64
	Kind       Kind
	Content    string
	Resident   bool
	Importance int   // 0 for DefaultImportance
	Replaces   int64 // 0 for none
}

// Result is what became of a whale's write.
type Result struct {
	Memory  Memory
	Demoted Demotion // empty when the memory is as asked
	// Known says that the whale had this very memory, and nothing was written.
	Known    bool
	Replaced []int64 // the memories this one took the place of
	Dropped  []int64 // the open offers it settles, since the user has now said so
}
