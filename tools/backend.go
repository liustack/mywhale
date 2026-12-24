package tools

import (
	"context"
	"time"
)

// Caller is who is calling.
type Caller struct {
	WhaleID int64
	// TaskID is the long task the call comes from, 0 for the main chat. The
	// model reports it, since both use the whale's token: the Backend checks
	// that the task is this whale's, and must not treat 0 as proof that the
	// call is from the main chat.
	TaskID int64
}

// Backend does what the tools promise. The engine implements it.
//
// An error that is or wraps a Refusal is shown to the model as it is. Every
// call must return well within the 60 seconds dsh waits: whatever needs the
// user or another whale is only started here.
type Backend interface {
	// SearchMemory looks in the whale's own memories and the profile.
	SearchMemory(ctx context.Context, c Caller, q MemoryQuery) ([]Memory, error)
	WriteMemory(ctx context.Context, c Caller, d MemoryDraft) (MemoryResult, error)
	UpdateMemory(ctx context.Context, c Caller, u MemoryChange) (MemoryResult, error)
}

// MemoryQuery is a search of memories.
type MemoryQuery struct {
	Query string
	Limit int
}

// Memory is one remembered statement.
type Memory struct {
	ID       int64
	Kind     string // one of Kinds
	Content  string
	Profile  bool   // about the user, shared by all whales
	Origin   string // "user", "inferred" or "external"
	Resident bool
	Updated  time.Time
}

// Kinds of memory.
var Kinds = []string{"fact", "agreement", "correction"}

// MemoryDraft is a memory a whale asks to write.
type MemoryDraft struct {
	Kind       string
	Content    string
	Quote      string // what the model claims the user said, may be empty
	AboutUser  bool
	Resident   bool
	Importance int   // 1 to 5, 0 for the default
	Replaces   int64 // 0 for none
}

// Actions of a MemoryChange.
var Actions = []string{"edit", "delete", "restore", "pin", "unpin"}

// MemoryChange changes one memory.
type MemoryChange struct {
	ID      int64
	Action  string // one of Actions
	Content string // for edit
}

// MemoryResult is a memory after a write or a change.
type MemoryResult struct {
	Memory Memory
	// NotResident says why a memory asked to be resident is not, empty
	// otherwise.
	NotResident string
	Replaced    int64 // the memory this one took the place of, 0 for none
}
