package tools

import (
	"context"
	"encoding/json"
	"slices"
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
	// Look says that it only looks, see GrantLook. The token shows it, so the
	// model has no say in it.
	Look bool
}

// Held is a call of a whale that only looks, which was not done.
type Held struct {
	Tool string // as the model calls it
	Args json.RawMessage
	Asks bool // the user would have been asked first
}

// Backend does what the tools promise. The engine implements it.
//
// An error that is or wraps a Refusal is shown to the model as it is. Every
// call must return well within the 60 seconds dsh waits: whatever needs the
// user or another whale is only started here.
type Backend interface {
	// Hold notes what a whale that only looks would have done. The whale is told
	// to go on when it is on record, so only nil says that it is.
	Hold(ctx context.Context, c Caller, h Held) error

	// SearchMemory looks in the whale's own memories and the profile.
	SearchMemory(ctx context.Context, c Caller, q MemoryQuery) ([]FoundMemory, error)
	// OpenMemory gives a memory with its full text.
	OpenMemory(ctx context.Context, c Caller, id int64) (Memory, error)
	WriteMemory(ctx context.Context, c Caller, d MemoryDraft) (MemoryResult, error)
	UpdateMemory(ctx context.Context, c Caller, u MemoryChange) (MemoryResult, error)

	// SearchHistory and ReadHistory look in the whale's conversation with the
	// user. The passage with the best result comes first.
	SearchHistory(ctx context.Context, c Caller, q HistoryQuery) ([]Passage, error)
	// ReadHistory returns the messages around one, oldest first.
	ReadHistory(ctx context.Context, c Caller, w HistoryWindow) ([]Message, error)

	StartTask(ctx context.Context, c Caller, n NewTask) (Task, error)
	// WakeTask takes a long task of the whale that is done up again, for more of
	// the same job.
	WakeTask(ctx context.Context, c Caller, w TaskWake) (Task, error)
	// StopTask ends a long task of the whale, as the user asked in the chat.
	// ended is the phase it had ended as before, empty when it is being stopped.
	StopTask(ctx context.Context, c Caller, id int64) (ended string, err error)
	// ListTasks returns the whale's long tasks.
	ListTasks(ctx context.Context, c Caller) ([]Task, error)
	// ReportProgress and FinishTask act on c.TaskID, which is never 0 here.
	ReportProgress(ctx context.Context, c Caller, note string) error
	// StayQuiet is for a turn the app began by itself: the whale says nothing in
	// it, and why.
	StayQuiet(ctx context.Context, c Caller, why Quiet) error
	// AnswerTask is for a turn the app began by itself, in which one of the
	// whale's long tasks asks it something: what it answers goes to that task.
	AnswerTask(ctx context.Context, c Caller, a TaskAnswer) error
	FinishTask(ctx context.Context, c Caller, f TaskFinish) (Task, error)

	CreateRoutine(ctx context.Context, c Caller, r RoutineSpec) (Routine, error)
	// FollowUp has the whale woken in its chat at a time, see follow_up.
	FollowUp(ctx context.Context, c Caller, f FollowUp) (Routine, error)
	ListRoutines(ctx context.Context, c Caller) ([]Routine, error)
	UpdateRoutine(ctx context.Context, c Caller, r RoutineChange) (Routine, error)
	DeleteRoutine(ctx context.Context, c Caller, id int64) error
	RunRoutine(ctx context.Context, c Caller, id int64) error
	// ProposeRoutine shows the user a routine to take or leave. It makes none.
	ProposeRoutine(ctx context.Context, c Caller, p RoutineProposal) error

	// ListWhales returns every whale, the caller included.
	ListWhales(ctx context.Context, c Caller) ([]Whale, error)
	AskWhale(ctx context.Context, c Caller, a Ask) error
	ProposeWhale(ctx context.Context, c Caller, p Proposal) error
	// TakeOn changes what the calling whale is called and what it looks after.
	TakeOn(ctx context.Context, c Caller, m Matter) (Self, error)
	// ProposeReached shows the user that the calling whale's goal has come
	// true. Only their yes makes it so.
	ProposeReached(ctx context.Context, c Caller, r Reached) error
	// SayStuck shows the user where the calling whale is stuck on its goal, or
	// what of a goal it keeps did not hold.
	SayStuck(ctx context.Context, c Caller, s Stuck) error

	// Present gives what the app saw of the web pages among the files.
	Present(ctx context.Context, c Caller, d Delivery) ([]PageLook, error)
	// CheckPage opens a web page and says what came of it.
	CheckPage(ctx context.Context, c Caller, path string) (PageLook, error)
	RequestFolder(ctx context.Context, c Caller, r FolderRequest) error
	// OfferConnection says how the whale stands to one of Connectable, and leads the
	// user to the switch when something is missing.
	OfferConnection(ctx context.Context, c Caller, which string) (Connection, error)
	// Trash moves files and folders to the Trash, and says of each whether it was,
	// in the order they came.
	Trash(ctx context.Context, c Caller, paths []string) ([]Trashed, error)
}

// Arguments gives the arguments of the call a Backend is serving, as they came.
// Two sessions of a whale use one token, and this tells their calls apart when
// both use a tool at the same moment.
func Arguments(ctx context.Context) json.RawMessage {
	raw, _ := ctx.Value(argumentsKey{}).(json.RawMessage)
	return raw
}

type argumentsKey struct{}

// MemoryQuery is a search of memories.
type MemoryQuery struct {
	Query string
	// Also are other ways of saying it, each searched as well.
	Also  []string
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
	HasFull  bool   // there is more than the line, how a job is done
	Full     string // of OpenMemory
}

// FoundMemory is a result of a search.
type FoundMemory struct {
	Memory
	Fit Fit
}

// Fit is how a result fits the words searched for.
type Fit int

const (
	AsTyped   Fit = iota // it has all of them
	OtherForm            // it has all, but one or more only in another form
	ByAlias              // it has all of them, but only in its other names
	SomeWords            // it does not have all of them
)

// Kinds of memory.
var Kinds = []string{"fact", "agreement", "correction"}

// MemoryDraft is a memory a whale asks to write.
type MemoryDraft struct {
	Kind    string
	Content string
	// Aliases are other ways the user may refer to what the memory is about,
	// so that a later search in different words still finds it.
	Aliases    []string
	Quote      string // what the model claims the user said, may be empty
	AboutUser  bool
	Resident   *bool // nil to be as the one it replaces
	Importance int   // 1 to 5, 0 for the default
	Replaces   int64 // 0 for none
	// Job and Full are how a job is done, both or neither.
	Job, Full string
	NotLike   []int64 // what was turned down before and this is not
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
	Replaced    []int64 // the memories this one took the place of
	Known       bool    // the whale had this very memory, and nothing was written
	// Offered: nothing was written either, the user is asked.
	Offered bool
	// Near are older memories that share many words with one just written, and
	// still hold. It may make one of them wrong, which only the whale can tell.
	Near []Memory
}

// HistoryQuery is a full text search of what was said.
type HistoryQuery struct {
	Query  string
	Also   []string  // other ways of saying it, each searched as well
	From   time.Time // start of the first day, zero for no bound
	Before time.Time // start of the day after the last one, zero for no bound
	Limit  int
	// Newest puts the newest first among those that match equally well, in place
	// of the best.
	Newest bool
}

// HistoryWindow asks for a message with Around messages on each side.
type HistoryWindow struct {
	ID     int64
	Around int
}

// Message is one thing said.
type Message struct {
	ID       int64
	FromUser bool
	Author   string // when not from the user: empty for this whale, else who
	Text     string
	At       time.Time
}

// Passage is a stretch of a conversation with a result of a search in it, or
// several that are close to each other, oldest first.
type Passage []Line

// Has says whether a message is in it.
func (p Passage) Has(id int64) bool {
	return slices.ContainsFunc(p, func(l Line) bool { return l.ID == id })
}

// Line is a message of a Passage.
type Line struct {
	Message
	Hit  bool // it is a result, and not only said around one
	Fit  Fit  // of a result
	Part bool // Text of a result is the part of a long message that matches
}

// NewTask is a long task to start.
type NewTask struct {
	Title      string
	Brief      string
	Folder     string // where to work, empty for the task's own
	TokenLimit int64  // 0 for no limit of its own
	MemoryID   int64  // the memory it is done for, 0 for none
	// Parallel has it work in a git worktree of Folder when another task is
	// changing Folder. Without it, and without git, it waits for that one.
	Parallel bool
	// WakeMe has the whale woken as each round of the task ends.
	WakeMe bool
}

// Quiet is why a whale that was woken tells the user nothing.
type Quiet string

// The reasons there are.
const (
	QuietNothingToAdd Quiet = "nothing_to_add"
	QuietAlreadyTold  Quiet = "already_told"
	QuietAskedTo      Quiet = "asked_to_be_quiet"
	QuietHolding      Quiet = "holding"
)

// QuietReasons are those of stay_quiet.
var QuietReasons = []string{string(QuietNothingToAdd), string(QuietAlreadyTold), string(QuietAskedTo), string(QuietHolding)}

// TaskAnswer is what a whale says to the question of one of its long tasks.
type TaskAnswer struct {
	// Answer is what the task goes on with, empty with ForUser.
	Answer string
	// ForUser says that only the user can say. Known is then what the whale
	// knows that would help them, for their card, and may be empty.
	ForUser bool
	Known   string
}

// TaskWake is more for a long task to do.
type TaskWake struct {
	ID    int64
	Brief string // what to do now
}

// Task is a long task.
type Task struct {
	ID    int64
	Title string
	// Phase is running, awaiting_approval, awaiting_answer, awaiting_review,
	// verified, claimed, failed, interrupted or stopped.
	Phase   string
	Tokens  int64 // spent so far
	Summary string
	// Folder is where it works, Files what it handed in: the files of its latest
	// evidence that held, and those it presented.
	Folder string
	Files  []string
	// Problems says, after FinishTask, which evidence did not count and why.
	Problems []string
}

// TaskFinish closes the task in Caller.TaskID.
type TaskFinish struct {
	Summary  string
	Failed   bool // the whale says it could not do it
	Evidence []Evidence
}

// Kinds of evidence.
var EvidenceKinds = []string{"file", "command", "link"}

// Evidence is one piece of proof the model hands in. Nothing in it is checked
// yet.
type Evidence struct {
	Kind    string `json:"kind"` // one of EvidenceKinds
	Path    string `json:"path"` // file
	Command string `json:"command"`
	Output  string `json:"output"` // an excerpt of what Command printed
	URL     string `json:"url"`
	Task    int64  `json:"task"` // a long task, as proof that a goal is reached
}

// Trigger says what starts a routine. Exactly one of Cron, At and Folder is
// set.
type Trigger struct {
	Cron    string    // five fields, in the routine's zone
	At      time.Time // once
	Folder  string    // when files in it change
	Pattern string    // file names in Folder, empty for any
	Once    bool      // stop with the first files in Folder
	Until   time.Time // wait no longer than this for files in Folder, zero for no end
}

// RoutineSpec is what a routine is made of. Exactly one of Prompt and Remind is
// set.
type RoutineSpec struct {
	Title      string
	Prompt     string // what the whale is told when it fires
	Remind     string // what the user is told when it fires, with no model run
	Trigger    Trigger
	Timezone   string        // IANA name, empty for the user's
	TokenLimit int64         // per run, 0 for no limit of its own
	StaleAfter time.Duration // a missed run older than this is skipped, 0 for never
}

// Routine is a stored routine.
type Routine struct {
	ID int64
	RoutineSpec
	Paused   bool
	Finished bool      // paused as it did what it was for
	Next     time.Time // zero when nothing is scheduled
}

// FollowUp is what a whale wants to look at again itself, and when.
type FollowUp struct {
	Title, What string
	At          time.Time
}

// RoutineProposal is a routine a whale suggests. Exactly one of Prompt and
// Remind is set, and Trigger comes again.
type RoutineProposal struct {
	Title, Prompt, Remind string
	Trigger               Trigger
	NotLike               []int64 // turned down before, and something else
}

// RoutineChange changes the fields that are not nil.
type RoutineChange struct {
	ID         int64
	Paused     *bool
	Title      *string
	Prompt     *string
	Remind     *string
	Trigger    *Trigger
	Timezone   *string
	TokenLimit *int64
	StaleAfter *time.Duration
}

// Whale is one of the whales.
type Whale struct {
	ID   int64
	Name string
	Duty string
}

// Ask is a message handed to another whale.
type Ask struct {
	WhaleID  int64
	Message  string
	MemoryID int64 // the memory it is done for, 0 for none
	// Forward passes on words of the user, as Message: the other whale answers
	// them in its own chat, and no reply comes back.
	Forward bool
}

// Proposal is a whale the user is asked to create.
type Proposal struct {
	Name string
	Duty string
	// Message is what the user is to say to it first.
	Message string
}

// DutyKinds are the kinds of goal there are, see whale.DutyKind.
var DutyKinds = []string{"evidence", "user_says", "keep"}

// Matter is what a whale writes about itself. Empty fields stay as they are.
type Matter struct {
	Name, Duty string
	// Kind is one of DutyKinds, DoneWhen what shows that the goal is done.
	Kind, DoneWhen string
	Quote          string // of the user asking for it, empty when it is its own idea
}

// Reached is what a whale says when its goal has come true.
type Reached struct {
	Summary  string
	Evidence []Evidence
}

// Stuck is where a whale is stuck on its goal, and what it needs. With Missed
// it is what did not hold of a goal it keeps.
type Stuck struct {
	Missed     bool
	What, Need string
}

// Self is what came of a Matter.
type Self struct {
	Name string
}

// Delivery is finished files for the user.
type Delivery struct {
	Paths []string
	Note  string
}

// PageLook is what the app saw of a web page.
type PageLook struct {
	Path string
	// Unseen is why it was not seen, a sentence for the whale. The rest is empty
	// then, and nothing is known of the page.
	Unseen  string
	Errors  []PageError
	Network []string // addresses it wanted and did not get
	Missing []string // files it asked for and did not get
	Blank   bool     // the picture is of one colour
	Beside  bool     // it uses files that lie next to it
	Picture []byte
}

// Good says that it was seen, and nothing is wrong with it.
func (p PageLook) Good() bool { return p.Unseen == "" && p.problems() == "" && !p.Blank }

// PageError is an error that a page did not catch.
type PageError struct {
	File string // relative to the folder of the page, may be empty
	Line int    // 0 is not known
	Text string
}

// FolderRequest asks the user to open a folder. That is for all whales, as dsh
// has one list for all of them.
type FolderRequest struct {
	Path   string
	Reason string
}
