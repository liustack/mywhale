package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// A trial shows what a routine would do before the user trusts it to run alone.
// The whale does the job as in a run, and only looks. That is not left to its
// word:
//
//   - It runs with a preset of its own, see keeper.look. dsh gives that no tool
//     that writes a file, runs a command or controls the computer, and stops the
//     whale if the model is shown one all the same. A command cannot be let through
//     when it seems harmless: dsh keeps none from the network, whatever the sandbox.
//   - The token of the preset says that it looks. With it package tools holds every
//     tool of ours that is not known to only look, and connector.Relay every tool
//     of a connector but those that say so and need no yes.
//
// What is held is put on record as a step of the trial, and the whale is told to go
// on, so that the user sees all of it. When that cannot be written down the trial
// ends. A trial is a long task underneath, for its limits, its books and how it is
// stopped, and shows nowhere as one: it is never woken, and never goes on.

// Trial is one time a routine was tried out.
type Trial struct {
	ID        int64     `json:"id"`
	RoutineID int64     `json:"routine_id"`
	Title     string    `json:"title"` // of the routine then
	Status    RunStatus `json:"status"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Tokens    int64     `json:"tokens"`
	Guessed   int64     `json:"guessed,omitempty"` // of the Tokens, see Spending
	// Summary is what the whale said in the end. Why is for one that did not get
	// there.
	Summary string  `json:"summary,omitempty"`
	Why     *Notice `json:"why,omitempty"`
	// Looked is what it read, each thing once, and Held what it would have done, in
	// order. Would counts those.
	Looked []TrialStep `json:"looked,omitempty"`
	Held   []TrialStep `json:"held,omitempty"`
	Would  int         `json:"would,omitempty"`
	// Changed says that what the routine does was changed since, so that this says
	// little about it.
	Changed bool `json:"-"`
}

// TrialStep is one thing a whale did or would have done in a trial. Tool is the
// name in dsh. That of tools.WouldDo stands for what it had no tool for, and the
// Args say what, see tools.Would.
type TrialStep struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args,omitempty"`
	// Summary is the part of the Args that says most, on one line, as with a ToolCall.
	Summary string `json:"-"`
	Asks    bool   `json:"asks,omitempty"` // the user would have been asked first
	// Change is what it would have done to the calendar, and Loss what would be gone
	// after it.
	Change *CalendarChange `json:"-"`
	Loss   Loss            `json:"-"`
}

// trialEnd is what the record keeps of how a trial went.
type trialEnd struct {
	Summary string      `json:"summary,omitempty"`
	Why     *Notice     `json:"why,omitempty"`
	Looked  []TrialStep `json:"looked,omitempty"`
}

// maxLooked is how many things that were read a trial lists.
const maxLooked = 100

// TryRoutine has a whale do what a routine is for now, without changing anything,
// and returns once it has begun. RoutinesChanged tells when it is over, and
// LastTrial how it went. It is no run: the schedule, the runs and what counts as a
// failure stay as they are. A paused routine can be tried, and a reminder cannot.
// routine.ErrTrialActive refuses a second one of the whale at the same time, and
// ErrOverLimit one with nothing left to spend today.
func (e *Engine) TryRoutine(ctx context.Context, id int64) (Trial, error) {
	def, err := e.routines.Get(ctx, id)
	if err != nil {
		return Trial{}, err
	}
	main, err := e.conversation(def.WhaleID)
	if err != nil {
		return Trial{}, err
	}
	if left, err := e.dayLeft(ctx); err != nil {
		return Trial{}, err
	} else if !left {
		return Trial{}, ErrOverLimit
	}
	if err := e.back(ctx, def.WhaleID); err != nil {
		return Trial{}, err
	}
	var out Trial
	err = main.call(ctx, func() error {
		x, err := main.startTrial(def)
		if err != nil {
			return err
		}
		out, err = e.viewTrial(e.ctx, x)
		return err
	})
	return out, err
}

// LastTrial gives the latest trial of a routine, nil when it was never tried.
func (e *Engine) LastTrial(ctx context.Context, routineID int64) (*Trial, error) {
	x, ok, err := e.routines.LastTrial(ctx, routineID)
	if err != nil || !ok {
		return nil, err
	}
	v, err := e.viewTrial(ctx, x)
	if err != nil {
		return nil, err
	}
	def, err := e.routines.Get(ctx, routineID)
	if err != nil {
		return nil, err
	}
	v.Changed = def.Prompt != x.Prompt
	return &v, nil
}

// StopTrial ends a trial. One that is over is left as it is.
func (e *Engine) StopTrial(ctx context.Context, id int64) error {
	x, err := e.routines.Trial(ctx, id)
	if err != nil || x.TaskID == 0 || x.Status != routine.StatusRunning {
		return err
	}
	return e.StopTask(ctx, x.TaskID)
}

func (e *Engine) viewTrial(ctx context.Context, x routine.Trial) (Trial, error) {
	out := Trial{
		ID: x.ID, RoutineID: x.RoutineID, Title: x.Title, Status: x.Status, StartedAt: x.StartedAt, EndedAt: x.EndedAt, Would: len(x.Steps),
	}
	if x.Note != "" {
		var end trialEnd
		if err := json.Unmarshal([]byte(x.Note), &end); err != nil {
			return out, err
		}
		out.Summary, out.Why, out.Looked = end.Summary, end.Why, end.Looked
	}
	for i := range out.Looked {
		out.Looked[i].Summary = summary(out.Looked[i].Args)
	}
	for _, s := range x.Steps {
		args := rawArgs(s.Args)
		step := TrialStep{Tool: s.Tool, Args: args, Summary: summary(args), Asks: s.Asks}
		if s.About != "" {
			if err := json.Unmarshal([]byte(s.About), &step.Change); err != nil {
				return out, err
			}
			step.Loss = lostBy(step.Change)
		}
		out.Held = append(out.Held, step)
	}
	if x.TaskID != 0 {
		used, err := e.spending.Task(ctx, x.TaskID)
		if err != nil {
			return out, err
		}
		out.Tokens, out.Guessed = used.Sum(), used.Estimated
	}
	return out, nil
}

// looks says that this is a trial.
func (c *conversation) looks() bool { return c.work != nil && c.work.trial != 0 }

// startTrial begins one, on the goroutine of the chat.
func (c *conversation) startTrial(def routine.Routine) (routine.Trial, error) {
	ctx, e := c.e.ctx, c.e
	limits, err := e.limits(ctx)
	if err != nil {
		return routine.Trial{}, err
	}
	if err := e.keeper.look(c.whale); err != nil {
		return routine.Trial{}, err
	}
	x, err := e.routines.StartTrial(ctx, def.ID)
	if err != nil {
		return x, err
	}
	limit := limits.Run
	if def.TokenCap != 0 {
		limit = def.TokenCap
	}
	if _, err := c.startWork(newTask{
		title: def.Title, brief: def.Prompt, limit: limit, card: c.trialCard(x),
		origin: task.Origin{TrialID: x.ID, MessageID: def.MessageID},
		before: func(taskID int64) error { return e.routines.DoTrial(ctx, x.ID, taskID) },
	}); err != nil {
		why := Notice{Kind: NoticeFailed, Problem: Broken, Detail: err.Error()}
		over, end := e.endTrial(x, routine.StatusFailed, trialEnd{Why: &why})
		c.trialCard(over)
		return x, errors.Join(err, end)
	}
	e.events.emit(Event{Kind: RoutinesChanged, WhaleID: c.whale})
	return e.routines.Trial(ctx, x.ID)
}

// trialCard puts the line of a trial into the chat, or brings the one there is up
// to date, and gives its number.
func (c *conversation) trialCard(x routine.Trial) int64 {
	v, err := c.e.viewTrial(c.e.ctx, x)
	if err != nil {
		c.check(err)
		return 0
	}
	v.Looked, v.Held = nil, nil // they are with the record
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // only strings, numbers and times
	}
	m, err := c.e.whales.Append(c.e.ctx, whale.NewMessage{
		WhaleID: c.whale, Kind: whale.KindTrial, Ref: x.ID, Body: x.Title, Data: data, ClientKey: fmt.Sprintf("trial-%d", x.ID),
	})
	if err != nil {
		c.check(err)
		return 0
	}
	if string(m.Data) == string(data) {
		c.emitMessage(MessageAdded, m)
		return m.ID
	}
	c.check(c.e.whales.UpdateCard(c.e.ctx, m.ID, x.Title, data))
	c.changed(m.ID)
	return m.ID
}

// trialOver puts on record how a trial went, and tells the user in the chat. The
// whale is told nothing: nothing was done. An empty why says that it got to its
// end.
func (c *conversation) trialOver(k task.Task, why Notice) {
	ctx, e := c.e.ctx, c.e
	x, err := e.routines.Trial(ctx, c.work.trial)
	if errors.Is(err, routine.ErrNotFound) {
		// Its routine was deleted. What is left is the line in the chat.
		x = routine.Trial{ID: c.work.trial, WhaleID: c.whale, Title: k.Title, Status: routine.StatusInterrupted, TaskID: k.ID, StartedAt: k.CreatedAt, EndedAt: e.now()}
	} else if err != nil {
		c.check(err)
		return
	} else {
		status, end := routine.StatusDone, trialEnd{}
		if why.Kind == "" {
			end.Summary = cut(strings.TrimSpace(c.work.last), 2000)
		} else {
			status, end.Why = trialStatus(why), &why
		}
		end.Looked, err = e.lookedIn(k, x.Steps)
		c.check(err)
		if x, err = e.endTrial(x, status, end); err != nil {
			c.check(err)
			return
		}
	}
	c.inChat(func(main *conversation) {
		main.unseen = true
		main.trialCard(x)
		main.publish()
	})
}

func trialStatus(why Notice) routine.Status {
	switch why.Kind {
	case NoticeOverLimit:
		return routine.StatusOverCap
	case NoticeFailed, NoticeUnapproved:
		return routine.StatusFailed
	}
	return routine.StatusInterrupted
}

func (e *Engine) endTrial(x routine.Trial, status routine.Status, end trialEnd) (routine.Trial, error) {
	note, err := json.Marshal(end)
	if err != nil {
		panic(err) // only strings, numbers and JSON
	}
	out, err := e.routines.EndTrial(e.ctx, x.ID, status, string(note))
	if err == nil {
		e.events.emit(Event{Kind: RoutinesChanged, WhaleID: x.WhaleID})
	}
	return out, err
}

// lookedIn lists what a trial read, each thing once and in order. held are the
// calls that were not made, which dsh reports like any other.
func (e *Engine) lookedIn(k task.Task, held []routine.Step) ([]TrialStep, error) {
	notMade := map[string]bool{}
	for _, h := range held {
		notMade[h.Tool] = true
	}
	var out []TrialStep
	seen := map[string]bool{}
	err := e.eachTool(k.WhaleID, k.CardID, func(_ whale.Message, d toolData) bool {
		name, ours := toolname.Ours(d.Tool)
		if d.Failed || notMade[d.Tool] || toolname.Loads(d.Tool) || ours && !tools.Looks(name) {
			return true
		}
		if key := d.Tool + " " + plain(rawArgs(d.Args)); !seen[key] {
			seen[key] = true
			out = append(out, TrialStep{Tool: d.Tool, Args: rawArgs(d.Args)})
		}
		return len(out) < maxLooked
	})
	slices.Reverse(out)
	return out, err
}

// Hold notes what a whale would have done with a tool of ours.
func (b backend) Hold(ctx context.Context, c tools.Caller, h tools.Held) error {
	asks := h.Asks
	switch h.Tool {
	case tools.WouldDo:
		var err error
		if asks, err = b.e.wouldAsk(ctx, c.WhaleID, h.Args); err != nil {
			return b.e.trialBroken(c.WhaleID, err)
		}
	case trashTool:
		w, err := b.e.whales.Whale(ctx, c.WhaleID)
		if err != nil {
			return b.e.trialBroken(c.WhaleID, err)
		}
		asks = asksFirst(w)
	}
	return b.e.held(c.WhaleID, routine.Step{Tool: toolname.In(toolname.Standing, h.Tool), Args: string(h.Args), Asks: asks})
}

// wouldAsk says whether the user would have been asked about what a whale would
// do: about a file where it may not write. Of a command nobody can tell before it
// runs.
func (e *Engine) wouldAsk(ctx context.Context, whaleID int64, args json.RawMessage) (bool, error) {
	var w tools.Would
	if err := json.Unmarshal(args, &w); err != nil {
		return false, err
	}
	if w.Kind != tools.WouldWrite || !filepath.IsAbs(w.What) {
		return false, nil
	}
	// The file may not be there yet, nor the folder it is to be in.
	dir := filepath.Dir(filepath.Clean(w.What))
	for dir != "/" {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
			break
		}
		dir = filepath.Dir(dir)
	}
	may, err := e.canWrite(ctx, whaleID, dir)
	return !may, err
}

// holdCall notes a call to a connector that was not made. One that would not have
// worked on the calendar is refused as it would be in a run.
func (e *Engine) holdCall(ctx context.Context, k connector.Call, asks bool) error {
	step := routine.Step{Tool: connector.ToolName(k.Connector.Name, k.Tool), Args: string(k.Args), Asks: asks}
	what, err := e.change(ctx, k)
	if err != nil {
		return err
	}
	if what != nil {
		about, err := json.Marshal(what)
		if err != nil {
			panic(err) // only strings and numbers
		}
		step.About = string(about)
	}
	return e.held(k.WhaleID, step)
}

// The model reads it.
var errNotNoted = errors.New("The app could not note this call. Nothing was done, and the trial run ends here.")

func (e *Engine) held(whaleID int64, s routine.Step) error {
	if err := e.routines.Hold(e.ctx, whaleID, s); err != nil {
		return e.trialBroken(whaleID, err)
	}
	return nil
}

// trialBroken ends a trial that cannot say any more what it would have done.
func (e *Engine) trialBroken(whaleID int64, err error) error {
	e.log(fmt.Errorf("engine: whale %d: trial: %w", whaleID, err))
	for _, c := range e.workers(whaleID) {
		if c.looks() {
			c.post(func() { c.breakOffFor(Failure{Problem: Broken, Detail: err.Error()}, false) })
		}
	}
	return tools.Refusal(errNotNoted.Error())
}

// askedInALook answers a request of dsh in a trial, which only looks and so should
// never need one: it goes on the list, and nobody is asked.
func (c *conversation) askedInALook(w ApprovalAsked, args json.RawMessage) {
	if err := c.e.held(c.whale, routine.Step{Tool: w.Tool, Args: string(args), Asks: true}); err != nil {
		c.e.log(err)
	}
	c.decide(w.AskID, false)
}

// mayOnlyLook ends a trial in which dsh runs a tool it was not to have.
func (c *conversation) mayOnlyLook(tool string) {
	if _, ours := toolname.Ours(tool); !c.looks() || ours || viaConnector(tool) || slices.Contains(LookTools, tool) {
		return
	}
	c.breakOff(task.Stopped, Notice{Kind: NoticeUnapproved, Detail: tool}, false)
}

// reconcileTrials tells of the trials the last run of the application was at.
func (e *Engine) reconcileTrials(ctx context.Context) error {
	open, err := e.routines.OpenTrials(ctx)
	if err != nil {
		return err
	}
	for _, x := range open {
		end := trialEnd{Why: &Notice{Kind: NoticeCutOff}}
		if x.TaskID != 0 {
			k, err := e.tasks.Get(ctx, x.TaskID)
			if err != nil {
				return err
			}
			if end.Looked, err = e.lookedIn(k, x.Steps); err != nil {
				return err
			}
		}
		if x, err = e.endTrial(x, routine.StatusInterrupted, end); err != nil {
			return err
		}
		e.byWhale[x.WhaleID].trialCard(x)
	}
	return nil
}
