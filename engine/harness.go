package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/liustack/mywhale/connector"
)

// Harness is the one dsh process under the application. The engine calls it
// from many goroutines. Every call honours its context.
type Harness interface {
	// Start brings dsh up with this setup, in place of the process that runs,
	// and returns once it is ready: the version is known, all parts are loaded,
	// the login is there. A problem the user can act on comes back as a
	// *StartError.
	//
	// What the model is shown and whether a session log is uploaded only show
	// with the first call of the model, so a good Start says nothing of either.
	// A whale with the wrong tools then fails with WhaleBroken, and an upload is
	// Gone, after which every Start gives LogUploaded.
	//
	// Sessions of the process before must be resumed. Once Start returns, no
	// signal of an earlier process follows, and replacing one is not Gone.
	Start(ctx context.Context, s Setup) error
	// AddPreset gives the dsh that runs one more whale, and returns once a
	// session can be opened with it. The other whales notice nothing.
	// ErrNeedsStart says that this one takes a Start, and that all is as it was.
	// One whose tools cannot be reached is added like that: its calls say so.
	AddPreset(ctx context.Context, p Preset) error
	// Close ends dsh and every command it started, then closes Signals.
	Close(ctx context.Context) error
	// Signals gives what dsh reports, in order within a session. It is always
	// the same channel, and the engine never stops reading it.
	Signals() <-chan Signal

	// NewSession opens a session with a preset, working in dir. The session
	// writes there and nowhere else without asking. dir is the Dir of the preset,
	// or a folder outside it for a long task: there the whale does not see what
	// it always has in view (Resident). A preset has any number of sessions open
	// at a time, and they do not wait for each other.
	NewSession(ctx context.Context, preset, dir string) (session string, err error)
	// ResumeSession opens a session of an earlier process, with the preset and
	// dir it was made with. ErrNoSession says that it cannot be had back.
	ResumeSession(ctx context.Context, session, preset, dir string) error
	// Skills gives the names of the skills that the whale of an open session is
	// offered. dsh reads the folder again by itself, moments after a change, and
	// says nothing of a file it cannot read.
	Skills(ctx context.Context, session string) ([]string, error)
	// CloseSession lets go of an open session at rest. No signal of it follows,
	// and it can be resumed. ErrNoSession says that it was not open.
	CloseSession(ctx context.Context, session string) error
	// Send hands over a message and returns once dsh has taken it. That the
	// whale got to read it is another matter: MessageRead or MessageDropped
	// says. The same RequestID again is taken without a second message.
	// ErrNoPictures says that dsh did not take it, for the pictures in it.
	Send(ctx context.Context, p Prompt) error
	// Stop ends the turn under way and every background command of the
	// session, and throws away the messages the whale has not read. It returns
	// once all of it is gone, after the signals saying so, or gives the names
	// of the commands it could not end. dsh may begin a turn over the end of a
	// command, which Stop ends as well.
	Stop(ctx context.Context, session string) (left []string, err error)
	// Compact returns once the session is compacted. Nothing to compact is
	// not an error.
	Compact(ctx context.Context, session string) error
	// SetResident replaces what the whale of a preset always has in view. Open
	// sessions see it from their next turn.
	SetResident(ctx context.Context, preset, text string) error
	// SetPermission changes what an open session at rest may do. Until then it has
	// the Permission its Preset came with, also when it was open before with
	// another. It is in force once this is back, and touches nothing the session
	// has asked before.
	SetPermission(ctx context.Context, session string, p Permission) error
	// SetModel changes the model of an open session at rest, the zero choice for
	// the default one. A new session begins with the default, and one that is
	// resumed goes on with what it was last given. ErrNoModel says that it is as
	// it was.
	SetModel(ctx context.Context, session string, m ModelChoice) error
	// Models lists what the account may use now.
	Models(ctx context.Context) (ModelList, error)

	// Decide answers an ApprovalAsked or a ComputerAsked, once.
	Decide(ctx context.Context, askID string, allow bool) error
	// Answer answers a QuestionAsked, once, with an answer to each question.
	// Nil says that the user will not answer.
	Answer(ctx context.Context, askID string, answers []Answer) error
	// Refuse turns a QuestionAsked down, once, without putting it to the
	// user, and the model reads why.
	Refuse(ctx context.Context, askID, why string) error

	// Picture gives what a ComputerStepped names, an encoded image.
	Picture(ctx context.Context, session, picture string) ([]byte, error)
}

var (
	// ErrGone is given by every call when the process is not there. A Gone
	// signal has been or will be sent.
	ErrGone = errors.New("engine: dsh is not running")
	// ErrGoneMidway is an ErrGone for a call that was under way when the
	// process went. Nobody can tell whether it was done.
	ErrGoneMidway = fmt.Errorf("%w any more, it ended during the call", ErrGone)
	// ErrNeedsStart refuses a preset that cannot be added while dsh runs.
	ErrNeedsStart = errors.New("engine: dsh has to be started again for this whale")
	// ErrNoSession says that dsh does not have the session.
	ErrNoSession = errors.New("engine: dsh does not have this session")
)

// StartError is why dsh cannot be used, in terms the user can act on.
type StartError struct {
	Problem Problem // NotInstalled, NotFound, SignedOut, UnknownVersion, LogUploaded or Broken
	Detail  string
}

// WhaleError is given by every call for a whale that dsh does not run any more
// or did not from the start, while the others go on. It lasts until dsh is
// started again. The sessions of the whale are not lost.
type WhaleError struct{ Detail string }

func (e *WhaleError) Error() string { return "engine: dsh does not run this whale: " + e.Detail }

func (e *StartError) Error() string { return "engine: dsh: " + string(e.Problem) + ": " + e.Detail }

// Setup is all that dsh is configured with. No folder is writable for all
// sessions: each writes where it works.
type Setup struct {
	Presets []Preset
}

// Preset is one whale in dsh.
type Preset struct {
	Name string
	// Persona is the system prompt, to be taken as written: whatever dsh would
	// expand in it has to be escaped below this line. A session keeps the one
	// dsh was started with, so a new one takes a new Start and a new session.
	Persona    string
	ToolsURL   string // our MCP server with the tools a whale always has
	KitURL     string // and the one with those it loads when it needs them
	ToolsToken string // this whale's own
	Permission Permission
	Dir        string // where the whale works
	Resident   string // see SetResident

	// SkillDirs hold the skills of the whale: the copy of those installed on this
	// computer, one for all whales. The whale cannot write there.
	SkillDirs []string
	// Connectors are its tool servers from outside. One that does not come up is
	// left out and told of by ConnectorsChecked. dsh asks nobody before it calls a
	// tool of theirs. The address leads to us, and we do, see connector.Relay.
	Connectors []connector.Row
	// ConnectorTools are the names of the tools of Connectors it may use.
	ConnectorTools []string
	// Computer lets it control the user's computer. When the program for it does
	// not suit dsh, Start gives ErrOtherOperator.
	Computer bool
	// Look is for a whale that only looks, next to the Preset it works with. Of the
	// tools of dsh it has LookTools and no others, and of ours also the one to say
	// what it would do. Its Permission is to read, and it never has Computer.
	Look bool
	// Task is for the long tasks of a whale, next to the Preset of its chat. It has
	// rules and tools of its own, at ToolsURL and KitURL. One that only looks is a
	// task too.
	Task bool

	whale int64
}

// LookTools are the tools of dsh that change nothing. web_fetch only gets a page,
// it has no way to send one.
var LookTools = []string{"read", "read_image", "glob", "grep", "web_search", "web_fetch", "skill"}

// FileTools are those of the LookTools that read the files on this computer.
var FileTools = []string{"read", "read_image", "glob", "grep"}

// Mode is how a message joins what is going on.
type Mode string

const (
	// Queue starts a turn, after the one under way if there is one.
	Queue Mode = "queue"
	// Steer is read at the next step of the turn under way. After the last
	// step the turn goes on for one more, so that it can have two answers. With
	// no turn under way it starts one.
	//
	// A turn that fails leaves behind what it has not read. That is handed over
	// again and gets a turn of its own.
	Steer Mode = "steer"
)

// Prompt is one message to dsh.
type Prompt struct {
	Session     string
	RequestID   string
	Mode        Mode
	Text        string
	Attachments []Attachment
	// Again is for a message the user sends once more. The same RequestID never
	// runs twice, which is of no use to them when dsh had it in a process that
	// is gone: with Again it gets its turn all the same.
	Again bool
}

// Answer is what the user said to one question: labels of its choices, words of
// their own, or both. Only a question with Multi gets more than one.
type Answer struct {
	QuestionID string
	Choices    []string
	Text       string
}

// Signal is one thing dsh reports. Session is empty for Gone.
type Signal struct {
	Session string
	What    What
}

// What is one of the types below.
type What interface{ what() }

type (
	// TurnStarted opens a turn. RequestID is the message it answers, empty
	// when dsh began it by itself, say because a background command ended.
	TurnStarted struct{ RequestID string }
	// MessageRead says that the whale has a message in front of it now. It
	// comes for each one, right after TurnStarted for those that began the turn
	// and in the middle of a turn for the others.
	MessageRead struct{ RequestID string }
	// MessageDropped says that the whale will not read a message that dsh had
	// taken: Stop threw it away, or dsh did not get to it.
	MessageDropped struct{ RequestID, Detail string }
	// TextGrew is more of the reply.
	TextGrew struct{ Text string }
	// TextSettled gives the whole reply of a step once it is written. It
	// replaces what TextGrew gave, which may have holes after a reconnect.
	TextSettled struct{ Text string }
	// ToolDrafted tells of a call the whale is still writing, each time one more
	// argument is complete. Args are those that are. Nothing of it has begun, and
	// ToolStarted or TextDropped ends it.
	ToolDrafted struct {
		Tool string
		Args json.RawMessage
	}
	// TextDropped takes back the reply of a step that failed and is tried again,
	// and the calls it was writing.
	TextDropped struct{}
	// ThinkingGrew is more of the thinking.
	ThinkingGrew struct{ Text string }
	// ToolStarted comes before anything else about the call, ApprovalAsked
	// included. Args is whole.
	ToolStarted struct {
		CallID string
		Tool   string
		Args   json.RawMessage
	}
	// ToolEnded gives what the tool returned to the model. A command that exits
	// with an error, is killed or runs on is not Failed to dsh. Succeeded says
	// that it was a command that ran to its end and exited with 0, and is false
	// when nobody can tell.
	ToolEnded struct {
		CallID    string
		Output    string
		Failed    bool
		Succeeded bool
	}
	// TurnEnded closes the turn. Failure is set for EndFailed.
	TurnEnded struct {
		End     End
		Failure *Failure
	}
	// Used is the bill of one model step.
	//
	// A call that was stopped or failed has none, and neither has a compaction
	// that failed.
	Used struct {
		Input  int64 // all of it, cached or not
		Cached int64 // what of it came from the cache, for a small part of the price
		Output int64
		// Context is how much of Window the session fills after the step.
		Context int64
		Window  int64
		// Compaction marks the step that wrote the summary of a compaction.
		// Context and Window do not count for it.
		Compaction bool
		Model      string // who did it, empty when dsh has not told yet
	}
	// CompactionStarted and CompactionEnded frame a compaction. Ours is one
	// that Compact asked for. Failed says that nothing was compacted.
	CompactionStarted struct{ Ours bool }
	CompactionEnded   struct {
		Ours   bool
		Failed bool
	}
	// JobStarted and JobEnded frame a command that outlives its call.
	JobStarted struct{ JobID, Label string }
	JobEnded   struct{ JobID string }
	// ApprovalAsked holds the call until Decide.
	ApprovalAsked struct {
		AskID  string
		Tool   string
		CallID string
		Reason string
	}
	// QuestionAsked holds the call until Answer.
	QuestionAsked struct {
		AskID     string
		CallID    string
		Questions []Question
	}
	// ComputerAsked holds a call that controls the computer until Decide, each one
	// and before anything of it is done. No call goes on without a yes. What it
	// does in an application is asked about apart from that, see Question.App.
	ComputerAsked struct{ AskID, CallID string }
	// ComputerStepped tells one thing such a call is about to do, also when it is
	// about to be asked whether it may use App, or the mouse. With Done it is done,
	// which is told of what was seen or done with the user's own mouse and keyboard.
	ComputerStepped struct {
		CallID  string
		App     string // where, empty when that cannot be told
		Doing   Deed   // empty for one nobody here knows
		Pointer bool   // with the user's own mouse and keyboard
		Done    bool
		// Picture names what the whale saw of App, for Harness.Picture.
		Picture string
	}
	// AskWithdrawn takes back an approval or the questions of a call: nobody
	// waits for an answer any more.
	AskWithdrawn struct{ AskID string }
	// ApprovalSettled is how an approval ended as far as dsh goes, after Decide
	// or without it.
	ApprovalSettled struct {
		CallID  string
		Allowed bool
	}
	// Retrying says that a step failed and that dsh makes it once more by
	// itself, for the Attempt-th time of at most Max. There is no bill for the
	// one that failed.
	Retrying struct {
		Problem      Problem // as in Failure
		Detail       string
		Attempt, Max int
	}
	// ToolsChecked says which tools a whale does without that not every account
	// has. It comes with the first step of a session, and again after a change.
	ToolsChecked struct{ Missing []string }
	// ConnectorsChecked says which connectors a whale does without, all of them
	// each time. It comes to a whale that has any, with the first step of a
	// session and again after a change. Until then nobody knows.
	ConnectorsChecked struct{ Missing []MissingConnector }
	// Gone says that the process ended without being asked to. Everything it
	// had open is over, and nothing more comes from it.
	Gone struct{ Detail string }
)

// MissingConnector is a connector that a whale cannot use, or not all of. dsh
// does not say why.
type MissingConnector struct {
	Name  string
	Tools []string // those that are not there, as the model knows them
	Gone  bool     // none of its tools is
}

// Question is one thing the whale asks the user.
type Question struct {
	ID string
	// App is set when it is not the model that asks but dsh, whether the whale may
	// operate the application of that name. The answer is AppOnce or AppDeny, and
	// there is no Text. It comes before the first use in a session, and again with
	// each call that does something there. AppID is its bundle identifier, which is
	// not always known.
	//
	// With Pointer it is not about the application but about the user's own mouse and
	// keyboard, which the whale wants to use there. It is asked before the first use
	// in each call, and once more in a session without an App.
	App     string
	AppID   string
	Pointer bool
	Header  string
	Text    string
	Choices []Choice
	Multi   bool // takes several of the choices
}

// Choice is an answer on offer.
type Choice struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	// Suggested says that the whale would take this one, by what it wrote behind
	// the label, which is not in Label then. It is for the interface only.
	Suggested bool `json:"-"`
}

// End is how a turn ended.
type End string

const (
	EndCompleted End = "completed"
	EndStopped   End = "stopped" // by Stop
	EndFailed    End = "failed"
)

// Failure is why a turn failed.
type Failure struct {
	// Problem is Offline, OutOfCredit, SignedOut, RateLimited, ServerError,
	// TooLong, WhaleBroken, ModelGone or ModelError.
	Problem Problem
	Detail  string
}

func (TurnStarted) what()       {}
func (MessageRead) what()       {}
func (AskWithdrawn) what()      {}
func (ApprovalSettled) what()   {}
func (Retrying) what()          {}
func (ToolsChecked) what()      {}
func (ConnectorsChecked) what() {}
func (MessageDropped) what()    {}
func (TextGrew) what()          {}
func (TextSettled) what()       {}
func (TextDropped) what()       {}
func (ToolDrafted) what()       {}
func (ThinkingGrew) what()      {}
func (ToolStarted) what()       {}
func (ToolEnded) what()         {}
func (TurnEnded) what()         {}
func (Used) what()              {}
func (CompactionStarted) what() {}
func (CompactionEnded) what()   {}
func (JobStarted) what()        {}
func (JobEnded) what()          {}
func (ApprovalAsked) what()     {}
func (QuestionAsked) what()     {}
func (ComputerAsked) what()     {}
func (ComputerStepped) what()   {}
func (Gone) what()              {}
