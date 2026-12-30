package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/whale"
)

// The words of the business packages the interface needs, so that it knows
// only this package.
type (
	Kind       = whale.Kind
	State      = whale.State
	Attachment = whale.Attachment
	Draft      = whale.Draft
	DraftFile  = whale.DraftFile
	Permission = whale.Permission
	Look       = whale.Look
	Memory     = memory.Memory
	AskKind    = approval.Kind
	AskStatus  = approval.Status
	Loss       = approval.Loss
)

// Message is one line of a conversation as the interface shows it.
type Message struct {
	ID      int64
	WhaleID int64
	// CardID is the card of the long task whose log this one is in, 0 for one
	// of the chat.
	CardID int64
	Kind   Kind
	State  State
	// Text is what was said. It is empty for what the interface has to put into
	// words itself: a Notice, an Outcome, a Run, an Offer, a Way, a Trial, and a Handoff.
	Text        string
	Attachments []Attachment
	Spots       []Spot // what the user pointed at, for whale.KindUser
	// NewGoal says of a message of the user that it was written for a new goal,
	// see Outgoing.NewGoal.
	NewGoal   bool
	Amends    int64 // the message this one takes the place of, 0 for none
	AmendedBy int64 // the message that took the place of this one, 0 for none
	At        time.Time

	Tool    *ToolUse      // for whale.KindTool
	Ask     *Ask          // for whale.KindApproval and whale.KindQuestion
	Notice  *Notice       // for whale.KindSystem
	Run     *Run          // for whale.KindRoutine
	Offer   *RoutineOffer // for whale.KindOffer, as it stands now
	Way     *WayOffer     // for whale.KindWay, as it stands now
	Trial   *Trial        // for whale.KindTrial, without Looked and Held
	Handoff *Handoff      // for whale.KindHandoff
	// Reply is the card of a forward, on its line in the chat it was said in.
	// The answer in it is read from the other chat as it is shown, and never
	// goes to the whale of this one.
	Reply *Reply
	Task  *Task  // for whale.KindTask and a Run that has one, as it is now
	Files []File // for whale.KindFile
	// Outcome is for the line at the end of a long task, next to the card it
	// began with.
	Outcome *Outcome
}

// ToolUse is one thing the whale did with a tool.
type ToolUse struct {
	Tool    string
	Args    json.RawMessage
	Summary string // the command, file or query, on one line
	Output  string // cut when long
	Failed  bool
	// Succeeded says that it was a command that ran to its end and exited with 0. One
	// that did not is not Failed.
	Succeeded bool
	// Took is how long it ran, from the approval on if it needed one. 0 until it
	// has ended, and when nobody saw the end.
	Took time.Duration
	// Whale is the whale that a question of a long task went to in place of the
	// user, by its name at the time. Empty for any other.
	Whale string
}

// Ask is a request for approval or a question.
type Ask struct {
	ID        int64
	WhaleID   int64
	TaskID    int64 // the long task that asks, 0 for the chat
	MessageID int64 // its card, 0 when not known
	Kind      AskKind
	Status    AskStatus
	// Reapproved says of an expired approval that the user approved it since.
	// It cannot be approved once more.
	Reapproved bool
	Tool       string
	// Connector is the name the user gave the connector whose tool it is about.
	// Empty for anything else.
	Connector string
	// Browser is what a card about the browser is about, nil for any other.
	Browser *BrowserAsk
	// Text is the whale's reason, or the question.
	Text string
	// Args is what the tool would be called with. Unseen says that it could
	// not be found out: the card must say so.
	Args   json.RawMessage
	Unseen bool
	// Loss is what approving it takes away for good. An empty one says nothing
	// about it, least of all that it is harmless.
	Loss Loss
	// Change is what it does to the user's calendar or reminders, nil for anything
	// else.
	Change *CalendarChange
	// Trustable says that the user may have the tool used without asking from
	// now on, right from the card, see TrustTool. Only for a pending card.
	Trustable bool
	// App is the application a question is about, when dsh asks whether the whale
	// may operate it. It has no Text then, and its Choices are AppOnce and so on.
	//
	// With Pointer it is about the user's own mouse and keyboard, which the whale
	// wants to use in App, empty when that is not known. Then Text is what the whale
	// wrote about what it is doing, if anything.
	App     string
	Pointer bool
	Choices []Choice
	Multi   bool     // takes several answers
	Answers []string // choices, and what the user wrote instead or as well
	// Made is the whale that came of a proposal the user agreed to, 0 for none
	// or one that was deleted since.
	Made int64
	// Routine is what a card of AskRoutine is about, nil for any other.
	Routine *StoppedRoutine
	// Wake is what a card of AskWake is about, nil for any other.
	Wake *LostWake
	// Reached is what a card of AskReached is about, nil for any other.
	Reached *Reaching
	// Stuck is what a card of AskStuck or AskMissed is about, nil for any other.
	Stuck *Stuck
	// Unsure is for a question of a long task that its whale was asked first
	// and left to the user, nil for any other.
	Unsure *Unsure
	// Later is when a pending one the user put off comes back, zero for one that
	// is not put off. See Engine.Later.
	Later time.Time
	At    time.Time
}

// NoticeKind says what the application reports in a conversation.
type NoticeKind string

const (
	NoticeStopped     NoticeKind = "stopped"      // everything has ended
	NoticeNotStopped  NoticeKind = "not_stopped"  // Left goes on
	NoticeCutOff      NoticeKind = "cut_off"      // dsh or the app went away in the middle
	NoticeQuit        NoticeKind = "quit"         // a long task was left as the app closed
	NoticeLapsed      NoticeKind = "lapsed"       // requests nobody can answer any more
	NoticeFailed      NoticeKind = "failed"       // an error, see Problem
	NoticePreApproved NoticeKind = "pre_approved" // passed without asking
	NoticeUndelivered NoticeKind = "undelivered"  // a decision did not reach the whale
	NoticeUnsure      NoticeKind = "unsure"       // whether the message above got through
	NoticeOverruled   NoticeKind = "overruled"    // dsh did not do what was approved
	NoticeUnapproved  NoticeKind = "unapproved"   // dsh did what was not, and was stopped
	NoticeOverLimit   NoticeKind = "over_limit"   // stopped at a limit, see Over
	NoticeMemory      NoticeKind = "memory"       // see Memory
	NoticeWatchLost   NoticeKind = "watch_lost"   // the folder a routine watches cannot be read
	NoticeWatchLoop   NoticeKind = "watch_loop"   // a routine keeps setting itself off
	NoticeFolderGone  NoticeKind = "folder_gone"  // the folder a long task works in is not there, Detail
	NoticeMatter      NoticeKind = "matter"       // the whale wrote what it is called and looks after, see Matter
	NoticeConnect     NoticeKind = "connect"      // the whale needs what is not connected or not allowed: Detail is a CalendarKind, ConnectBrowser or ConnectComputer
	NoticeReachedKept NoticeKind = "reached_kept" // the goal is reached, and the whale was not archived: Detail is a BusyWith
	NoticeWakeHeld    NoticeKind = "wake_held"    // what came in waits for the user: at the limit of the day, see Over, or after Woken turns
	// About controlling the computer. Detail is the name of the application.
	NoticeNoPermission NoticeKind = "no_permission" // macOS does not let it go on, see Needs, and it was stopped
	NoticeAppLeftOut   NoticeKind = "app_left_out"  // the user picked applications, and not this one
	NoticeOffLimits    NoticeKind = "off_limits"    // no whale may operate it
)

// Notice is what the application itself put into the conversation.
type Notice struct {
	Kind    NoticeKind    `json:"kind"`
	Did     []string      `json:"did,omitempty"`  // done before the stop
	Left    []string      `json:"left,omitempty"` // could not be stopped
	Asks    []int64       `json:"asks,omitempty"`
	Problem Problem       `json:"problem,omitempty"`
	Title   string        `json:"title,omitempty"` // of the routine it is about
	Detail  string        `json:"detail,omitempty"`
	Memory  *MemoryChange `json:"memory,omitempty"`
	Over    *Spending     `json:"over,omitempty"`
	Matter  *Matter       `json:"matter,omitempty"`
	Woken   int           `json:"woken,omitempty"` // turns the whale began by itself
	// Apps are those in which something was done that a stop does not take back.
	Apps []string `json:"apps,omitempty"`
	// Needs are the permissions of macOS that are missing.
	Needs []computer.Permission `json:"needs,omitempty"`
}

// MemoryChange is one memory the whale wrote or changed.
type MemoryChange struct {
	ChangeID int64         `json:"change_id"`
	MemoryID int64         `json:"memory_id"`
	Op       string        `json:"op"` // add, edit, delete, restore, pin, unpin
	Content  string        `json:"content"`
	Was      string        `json:"was,omitempty"` // the text it replaces
	Quote    string        `json:"quote,omitempty"`
	Origin   memory.Origin `json:"origin"`
	Resident bool          `json:"resident"`
	Profile  bool          `json:"profile"`
	Undone   bool          `json:"undone,omitempty"`
	// Job is what is done like the memory says, for one with a full text. Redone
	// says that there was another full text for it before.
	Job    string `json:"job,omitempty"`
	Redone bool   `json:"redone,omitempty"`
}

// toolData is how tool activity is stored. What follows Args comes with its
// end, see ToolEnded.
type toolData struct {
	Tool      string `json:"tool"`
	Args      string `json:"args"`
	Output    string `json:"output,omitempty"`
	Failed    bool   `json:"failed,omitempty"`
	Succeeded bool   `json:"succeeded,omitempty"`
	TookMS    int64  `json:"took_ms,omitempty"`
	EndedMS   int64  `json:"ended_ms,omitempty"` // the time, as it may have waited to be approved
	Whale     string `json:"whale,omitempty"`    // see ToolUse.Whale
}

// view turns a stored message into what the interface shows.
func (e *Engine) view(ctx context.Context, m whale.Message) (Message, error) {
	out := Message{ID: m.ID, WhaleID: m.WhaleID, CardID: m.CardID, Kind: m.Kind, State: m.State, Text: m.Body, Attachments: m.Attachments,
		Amends: m.Replaces, AmendedBy: m.ReplacedBy, At: m.CreatedAt}
	switch m.Kind {
	case whale.KindUser:
		d, err := userDataOf(m)
		if err != nil {
			return out, err
		}
		out.Spots, out.NewGoal = d.Spots, d.NewGoal
	case whale.KindWhale:
		if m.State == whale.StateStreaming {
			if text, ok := e.live.get(m.ID); ok {
				out.Text = text
			}
		}
	case whale.KindTool:
		var d toolData
		if err := json.Unmarshal(m.Data, &d); err != nil {
			return out, err
		}
		out.Tool = &ToolUse{Tool: d.Tool, Args: rawArgs(d.Args), Summary: summary(json.RawMessage(d.Args)), Output: cut(d.Output, maxOutput), Failed: d.Failed, Succeeded: d.Succeeded,
			Took: time.Duration(d.TookMS) * time.Millisecond, Whale: d.Whale}
	case whale.KindApproval, whale.KindQuestion:
		r, err := e.approvals.Get(ctx, m.Ref)
		if err != nil {
			return out, err
		}
		a, err := viewAsk(r)
		if err == nil {
			err = e.trusts(ctx, &a, r)
		}
		if err != nil {
			return out, err
		}
		a.MessageID = m.ID
		if a.Made, err = e.madeOf(ctx, r); err != nil {
			return out, err
		}
		out.Ask = &a
	case whale.KindSystem:
		out.Text = ""
		if err := json.Unmarshal(m.Data, &out.Notice); err != nil {
			return out, err
		}
	case whale.KindTask:
		k, err := e.tasks.Get(ctx, m.Ref)
		if err != nil {
			return out, err
		}
		if len(m.Data) > 0 {
			var d outcomeData
			if err := json.Unmarshal(m.Data, &d); err != nil {
				return out, err
			}
			then := k
			then.Phase = cmp.Or(d.Phase, k.Phase) // the task may have gone on since
			if then.Phase == TaskClaimed && k.Phase == TaskVerified {
				then.Phase = TaskVerified // see LookAgain
			}
			o := outcomeOf(then, d.Notice)
			if d.Round != k.Round {
				// It was woken since, and what the task has is of a later round.
				o.Phase, o.Summary, o.Unproven = d.Phase, d.Summary, d.Unproven
			}
			out.Text, out.Outcome = "", &o
		}
		v, err := e.viewTask(ctx, k)
		if err != nil {
			return out, err
		}
		out.Task = &v
	case whale.KindFile:
		if err := json.Unmarshal(m.Data, &out.Files); err != nil {
			return out, err
		}
		for i := range out.Files {
			out.Files[i].File = fileState(out.Files[i].Path)
		}
	case whale.KindOffer:
		o, err := e.routines.GetOffer(ctx, m.Ref)
		if err != nil {
			return out, err
		}
		out.Offer = &o
	case whale.KindWay:
		o, err := e.memories.GetOffer(ctx, m.Ref)
		if err != nil {
			return out, err
		}
		out.Way = &o
	case whale.KindHandoff:
		out.Text = ""
		if err := json.Unmarshal(m.Data, &out.Handoff); err != nil {
			return out, err
		}
		if h := out.Handoff; h.carded() && h.Card != nil && m.WhaleID == h.From.ID {
			r, err := e.reply(ctx, *h)
			if err != nil {
				return out, err
			}
			out.Reply = r
		}
	case whale.KindTrial:
		out.Text = ""
		if err := json.Unmarshal(m.Data, &out.Trial); err != nil {
			return out, err
		}
	case whale.KindRoutine:
		out.Text = ""
		if err := json.Unmarshal(m.Data, &out.Run); err != nil {
			return out, err
		}
		if out.Run.TaskID != 0 {
			k, err := e.Task(ctx, out.Run.TaskID)
			if err != nil {
				return out, err
			}
			out.Task = &k
		}
	}
	return out, nil
}

// askDetail is what approval keeps to show: the arguments of the tool, or the
// question with its choices.
// Unsure is what the whale of a long task said of a question it left to the
// user: who it is, by its name at the time, and what it knows. Known may be
// empty.
type Unsure struct {
	Whale string `json:"whale"`
	Known string `json:"known,omitempty"`
}

type askDetail struct {
	Unsure  *Unsure  `json:"unsure,omitempty"`
	Header  string   `json:"header,omitempty"`
	Choices []Choice `json:"choices,omitempty"`
	Multi   bool     `json:"multi,omitempty"`
	App     string   `json:"app,omitempty"`
	Pointer bool     `json:"pointer,omitempty"`
	Why     string   `json:"why,omitempty"` // with Pointer
}

func viewAsk(r approval.Request) (Ask, error) {
	a := Ask{ID: r.ID, WhaleID: r.WhaleID, TaskID: r.TaskID, Kind: r.Kind, Status: r.Status, Tool: r.Tool, Text: r.Summary, Later: r.Later, At: r.CreatedAt}
	if r.Kind == approval.KindApproval {
		a.Reapproved = r.Reapproved
		a.Args, a.Unseen, a.Loss = r.Detail, len(r.Detail) == 0, r.Loss
		if viaConnector(r.Tool) {
			a.Connector, a.Text = a.Text, "" // see askFirst
			if d, ok := browserAsk(r); ok {
				a.Browser, a.Args = d.Browser, d.Args
			}
		}
		if r.About != nil {
			if err := json.Unmarshal(r.About, &a.Change); err != nil {
				return a, err
			}
		}
		if s, ok := stoppedRoutine(r); ok {
			a.Routine = &s
		}
		if l, ok := lostWake(r); ok {
			a.Wake = &l
		}
		if r.Tool == AskReached {
			var g Reaching
			if err := json.Unmarshal(r.Detail, &g); err != nil {
				return a, err
			}
			a.Reached = &g
		}
		if tellsOnly(r.Tool) {
			var g Stuck
			if err := json.Unmarshal(r.Detail, &g); err != nil {
				return a, err
			}
			a.Stuck = &g
		}
		return a, nil
	}
	var d askDetail
	if err := json.Unmarshal(r.Detail, &d); err != nil {
		return a, err
	}
	a.Choices, a.Multi, a.App, a.Pointer, a.Unsure = d.Choices, d.Multi, d.App, d.Pointer, d.Unsure
	if a.App != "" || a.Pointer {
		a.Text = d.Why
	}
	shown, picks := shownLabels(r.Choices)
	for i := range a.Choices {
		a.Choices[i].Label, a.Choices[i].Suggested = shown[i], picks[i]
	}
	if r.Answer != "" {
		if err := json.Unmarshal([]byte(r.Answer), &a.Answers); err != nil {
			return a, err
		}
	}
	return a, nil
}

func rawArgs(s string) json.RawMessage {
	if !json.Valid([]byte(s)) {
		return nil
	}
	return json.RawMessage(s)
}

// summary is the part of a call that says most, on one line.
func summary(args json.RawMessage) string { return cut(gist(args), 200) }

// gist is that part in full length.
func gist(args json.RawMessage) string {
	var a map[string]any
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	for _, key := range []string{"command", "file_path", "path", "pattern", "query", "url", "content", "title", "id"} {
		switch v := a[key].(type) {
		case string:
			if v != "" {
				return oneLine(v)
			}
		case float64:
			b, _ := json.Marshal(v)
			return "#" + string(b)
		}
	}
	if paths, ok := a["paths"].([]any); ok {
		var names []string
		for _, p := range paths {
			if p, ok := p.(string); ok {
				names = append(names, filepath.Base(p))
			}
		}
		return oneLine(strings.Join(names, ", "))
	}
	return ""
}

// Messages gives the limit messages of a conversation before one, or the
// newest for 0, oldest first.
func (e *Engine) Messages(ctx context.Context, whaleID, before int64, limit int) ([]Message, error) {
	return e.page(ctx, func() ([]whale.Message, error) { return e.whales.Before(ctx, whaleID, 0, before, limit) })
}

// MessagesAfter gives the limit messages after one, oldest first.
func (e *Engine) MessagesAfter(ctx context.Context, whaleID, after int64, limit int) ([]Message, error) {
	return e.page(ctx, func() ([]whale.Message, error) { return e.whales.After(ctx, whaleID, 0, after, limit) })
}

func (e *Engine) page(ctx context.Context, read func() ([]whale.Message, error)) ([]Message, error) {
	ms, err := read()
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(ms))
	for _, m := range ms {
		v, err := e.view(ctx, m)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Message gives one message.
func (e *Engine) Message(ctx context.Context, id int64) (Message, error) {
	m, err := e.whales.Message(ctx, id)
	if err != nil {
		return Message{}, err
	}
	return e.view(ctx, m)
}
