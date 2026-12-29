package engine

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/artifact"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

type (
	// Phase is where a long task stands.
	Phase = task.Phase
	// TaskEvidence is one piece of proof, and whether it held.
	TaskEvidence = task.Evidence
)

const (
	TaskRunning          = task.Running
	TaskAwaitingApproval = task.AwaitingApproval
	TaskAwaitingAnswer   = task.AwaitingAnswer
	TaskVerified         = task.Verified    // done, and the application checked it
	TaskClaimed          = task.Claimed     // the whale says that it is done
	TaskFailed           = task.Failed      // the whale says that it could not be done
	TaskInterrupted      = task.Interrupted // see ContinueTask
	TaskStopped          = task.Stopped
)

// Origin is what brought something about that a whale does by itself. The
// interface can go to each of them.
type Origin struct {
	MessageID int64 // what the user, or another whale, said
	MemoryID  int64
	RunID     int64 // a run of a routine
	RoutineID int64 // and the routine
	HandoffID int64 // a request of another whale
}

// Task is a long task.
type Task struct {
	ID      int64
	WhaleID int64
	CardID  int64 // its message in the chat, which TaskMessages are the log of
	Title   string
	Brief   string
	Phase   Phase
	Origin  Origin
	// From is what the user can go back to of Origin.
	From Source
	// Trail is the last things it said of where it is, the oldest first, while it
	// works on its latest round.
	Trail []Step
	// Stopping holds from the press of stop until nothing runs any more, and
	// Left is what could not be stopped.
	Stopping bool
	Left     []string
	// Wait is what it cannot begin before.
	Wait  Wait
	Retry Retry // see Status
	// Drafting is as in Status.
	Drafting string
	// Resumes says that ContinueTask goes on in the same session. Without it an
	// interrupted task begins again, from its brief and what it said so far.
	Resumes bool
	Asks    []Ask // what it waits for the user with
	// Later is when one that was cut off comes back to the user, who put it off
	// until then. Zero when it was not put off. See PutOffTask.
	Later   time.Time
	Note    string
	Summary string
	// Why says how one that is TaskInterrupted or TaskStopped was left, and what
	// it had done by then. It is nil otherwise.
	Why *Notice
	// Evidence is what its latest round was closed with, checked.
	Evidence []TaskEvidence
	// Quiet is when the chat looked at what came of a round and told the user
	// nothing, the oldest first. Only a task the whale follows has it.
	Quiet []Quieted
	// WorkDir is the folder it is about: Folder, or one of its own for what it
	// makes.
	WorkDir string
	// Folder is the one of the user it changes, empty for none. Copy is a git
	// worktree of it on Branch, which it works in instead, as another task was
	// changing Folder when it began.
	Folder, Copy, Branch string
	// Asleep says that it is done and can be woken for more of the same job.
	Asleep bool
	// Round counts how often it was woken.
	Round int
	// Changed is how many files its latest round changed in Folder or Copy, -1
	// when that is not known or it has no folder. It is counted when it stops
	// working.
	Changed int
	// Rounds are the rounds that changed files in Folder or Copy, and those whose
	// originals could not be kept, the latest first. See PutBack.
	Rounds     []KeptRound
	Tokens     int64
	Guessed    int64 // of the Tokens, see Spending
	TokenLimit int64
	CreatedAt  time.Time
	StartedAt  time.Time // the last time
	EndedAt    time.Time
	// UpdatedAt is the last change on record. Of one that waits for the user,
	// it is about when it began to.
	UpdatedAt time.Time
}

// Outcome is how a long task ended, or how it was left. The interface puts it
// into words for the user, and OutcomeText does for whales.
type Outcome struct {
	TaskID int64  `json:"task_id,omitempty"`
	Title  string `json:"title,omitempty"`
	Phase  Phase  `json:"phase,omitempty"`
	// Summary is what the whale said of it, or the error that kept it from
	// beginning, word for word. Empty when the whale said nothing.
	Summary string `json:"summary,omitempty"`
	// Unproven is the evidence that did not check out. A link, which nobody can
	// check, is not in it.
	Unproven []TaskEvidence `json:"unproven,omitempty"`
	// Why is for one that did not get to its end.
	Why *Notice `json:"why,omitempty"`
}

func outcomeOf(k task.Task, why *Notice) Outcome {
	o := Outcome{TaskID: k.ID, Title: k.Title, Phase: k.Phase, Summary: k.Summary, Why: why}
	for _, e := range k.Evidence {
		if !e.Verified && e.Reason.Counts() {
			o.Unproven = append(o.Unproven, e)
		}
	}
	return o
}

// Task gives a long task.
func (e *Engine) Task(ctx context.Context, id int64) (Task, error) {
	k, err := e.tasks.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	return e.viewTask(ctx, k)
}

// tellTask tells how a long task is now. Its own goroutine and that of the chat
// both do, so reading and telling go together: else what was read first could
// be told last, and would stand.
func (e *Engine) tellTask(id int64) error {
	e.telling.Lock()
	defer e.telling.Unlock()
	v, err := e.Task(e.ctx, id)
	if err != nil {
		return err
	}
	e.events.emit(Event{Kind: TaskChanged, WhaleID: v.WhaleID, TaskID: id, Task: &v})
	return nil
}

// Tasks lists the long tasks of a whale, the newest first, or only those in
// one of the phases.
func (e *Engine) Tasks(ctx context.Context, whaleID int64, phases ...Phase) ([]Task, error) {
	all, err := e.tasks.ByWhale(ctx, whaleID, phases...)
	if err != nil {
		return nil, err
	}
	out := make([]Task, len(all))
	for i, k := range all {
		if out[i], err = e.viewTask(ctx, k); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (e *Engine) viewTask(ctx context.Context, k task.Task) (Task, error) {
	out := Task{
		ID: k.ID, WhaleID: k.WhaleID, CardID: k.CardID, Title: k.Title, Brief: k.Brief, Phase: k.Phase,
		Origin: Origin{MessageID: k.Origin.MessageID, MemoryID: k.Origin.MemoryID, RunID: k.Origin.RoutineRunID, HandoffID: k.Origin.HandoffID},
		Note:   k.Note, Summary: k.Summary, Evidence: k.Evidence, WorkDir: k.WorkDir, TokenLimit: k.TokenLimit,
		Copy: k.Copy, Branch: k.Branch, Asleep: task.Asleep(k.Phase), Round: k.Round, Changed: k.Changed,
		CreatedAt: k.CreatedAt, StartedAt: k.StartedAt, EndedAt: k.EndedAt, UpdatedAt: k.UpdatedAt, Later: k.Later,
	}
	if k.WorkDir != e.taskDir(k) {
		out.Folder = k.WorkDir
	}
	used, err := e.spending.Task(ctx, k.ID)
	if err != nil {
		return out, err
	}
	out.Tokens, out.Guessed = used.Sum(), used.Estimated
	if out.Origin.RunID != 0 {
		run, err := e.routines.Run(ctx, out.Origin.RunID)
		if err != nil && !errors.Is(err, routine.ErrNotFound) { // it may have been deleted
			return out, err
		}
		out.Origin.RoutineID = run.RoutineID
	}
	if out.Rounds, err = e.originals.Rounds(ctx, k.ID); err != nil {
		return out, err
	}
	if out.Quiet, err = e.store.quietOf(ctx, wakeTask, k.ID); err != nil {
		return out, err
	}
	out.Rounds = slices.DeleteFunc(out.Rounds, func(r KeptRound) bool {
		return r.Files == 0 && r.Why == "" && !r.Open || r.Open && r.Number == k.Round && atWork(k.Phase)
	})
	if out.From, err = e.source(ctx, k); err != nil {
		return out, err
	}
	if s, ok := e.workStates.Load(k.ID); ok {
		s := s.(workState)
		if atWork(k.Phase) {
			out.Trail = s.trail
		}
		out.Stopping, out.Wait, out.Retry, out.Drafting = s.stopping, s.wait, s.retry, s.drafting
		if s.left != "" {
			out.Left = strings.Split(s.left, "\n")
		}
	}
	switch k.Phase {
	case task.AwaitingApproval, task.AwaitingAnswer:
		all, err := e.Waiting(ctx)
		if err != nil {
			return out, err
		}
		for _, a := range all {
			if a.TaskID == k.ID {
				out.Asks = append(out.Asks, a)
			}
		}
	case task.Interrupted:
		if _, out.Resumes, err = e.whales.TaskSegment(ctx, k.ID); err != nil {
			return out, err
		}
	}
	if k.Phase == task.Interrupted || k.Phase == task.Stopped {
		if out.Why, err = e.whyLeft(ctx, k); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Halted lists, across all whales, the long tasks that wait for the user
// without asking anything: those that were interrupted, to go on or be given
// up, and those that would not stop, to be stopped once more. The one that
// waits longest comes first. See ContinueTask and StopTask. Those put off are
// among them, with Later.
func (e *Engine) Halted(ctx context.Context) ([]Task, error) {
	all, err := e.halted(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Task, len(all))
	for i, k := range all {
		if out[i], err = e.viewTask(ctx, k); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (e *Engine) halted(ctx context.Context) ([]task.Task, error) {
	all, err := e.tasks.Interrupted(ctx)
	if err != nil {
		return nil, err
	}
	var left []int64
	e.workStates.Range(func(_, v any) bool {
		s := v.(workState)
		if s.left != "" && !s.look && !slices.ContainsFunc(all, func(k task.Task) bool { return k.ID == s.task }) {
			left = append(left, s.task)
		}
		return true
	})
	for _, id := range left {
		k, err := e.tasks.Get(ctx, id)
		if errors.Is(err, task.ErrNotFound) {
			continue // its whale was deleted at this moment
		}
		if err != nil {
			return nil, err
		}
		all = append(all, k)
	}
	slices.SortStableFunc(all, func(a, b task.Task) int {
		return cmp.Or(a.UpdatedAt.Compare(b.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	return all, nil
}

// whyLeft reads from the chat how a task was left the last time. The line may
// come a moment after the phase, and with it the task changes once more.
func (e *Engine) whyLeft(ctx context.Context, k task.Task) (*Notice, error) {
	m, err := e.whales.Card(ctx, k.WhaleID, 0, whale.KindTask, k.ID)
	if errors.Is(err, whale.ErrMessageNotFound) || err == nil && len(m.Data) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d outcomeData
	if err := json.Unmarshal(m.Data, &d); err != nil {
		return nil, err
	}
	return d.Notice, nil
}

// TaskMessages gives the limit messages of a long task before one, or the
// newest for 0, oldest first: what it said and did, and its requests.
func (e *Engine) TaskMessages(ctx context.Context, id, before int64, limit int) ([]Message, error) {
	k, err := e.tasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return e.page(ctx, func() ([]whale.Message, error) { return e.whales.Before(ctx, k.WhaleID, k.CardID, before, limit) })
}

// onTask runs f on the goroutine of a long task, one that was interrupted
// included.
func (e *Engine) onTask(ctx context.Context, id int64, f func(c *conversation) error) error {
	k, err := e.tasks.Get(ctx, id)
	if err != nil {
		return err
	}
	main, err := e.conversation(k.WhaleID)
	if err != nil {
		return err
	}
	var w *conversation
	if err := main.call(ctx, func() (err error) {
		w, err = main.worker(id, false)
		return err
	}); err != nil {
		return err
	}
	err = w.call(ctx, func() error { return f(w) })
	if errors.Is(err, ErrClosed) && e.isOpen() {
		return ErrTaskOver // it ended in between
	}
	return err
}

// StopTask ends a long task and every command it started. It returns at once.
// Task.Stopping holds until everything is confirmed to have ended. Only then
// is it TaskStopped, and a line in the chat says what was done before. One
// that was interrupted is given up. One that has ended is left as it is.
func (e *Engine) StopTask(ctx context.Context, id int64) error {
	err := e.onTask(ctx, id, func(c *conversation) error {
		if c.work.phase == task.Interrupted {
			why := Notice{Kind: NoticeStopped}
			c.moveTo(task.Stopped)
			c.parted(why)
			return nil
		}
		c.breakOff(task.Stopped, Notice{Kind: NoticeStopped}, false)
		return nil
	})
	if errors.Is(err, ErrTaskOver) {
		return nil
	}
	return err
}

// ContinueTask takes up a task that was interrupted: by a restart, an error or
// a limit. limit is a new one for all the task uses, what it used so far
// included, or 0 to keep the one it has.
func (e *Engine) ContinueTask(ctx context.Context, id, limit int64) error {
	if limit < 0 {
		return ErrLimits
	}
	return e.onTask(ctx, id, func(c *conversation) error {
		if err := e.back(e.ctx, c.whale); err != nil {
			return err
		}
		return c.goAgain("continue", ContinueTaskText, limit)
	})
}

// reconcileTasks tells of the tasks that the last run was still at. The whale is
// to hear of them as they are marked.
func (e *Engine) reconcileTasks(ctx context.Context) error {
	why := map[int64]*Notice{}
	cut, err := e.tasks.Reconcile(ctx, func(tx *sql.Tx, cut []task.Task) error {
		for _, k := range cut {
			if k.Origin.TrialID != 0 {
				continue // see below
			}
			did, err := e.didIn(k.WhaleID, k.CardID)
			if err != nil {
				return err
			}
			why[k.ID] = &Notice{Kind: NoticeCutOff, Did: did}
			if err := addNews(ctx, tx, k.WhaleID, taskNews(outcomeOf(k, why[k.ID])), true); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, k := range cut {
		if k.Origin.TrialID != 0 {
			// It is tried again, and never goes on. What came of it is told by
			// reconcileTrials.
			if _, err := e.tasks.Move(ctx, k.ID, task.Stopped, nil); err != nil {
				return err
			}
			continue
		}
		c := e.byWhale[k.WhaleID]
		if k.CardID == 0 {
			if k.CardID, _ = c.add(taskCard(k)); k.WorkDir == "" {
				k.WorkDir = e.taskDir(k)
			}
			if err := e.tasks.Place(ctx, k.ID, k.CardID, k.WorkDir); err != nil {
				return err
			}
		}
		c.add(outcomeLine(k, why[k.ID]))
	}
	return nil
}

const (
	outOfTurn  = tools.Refusal("The app cannot tell which conversation this call comes from. Try it once more, by itself.")
	inTaskOnly = tools.Refusal("You are not inside a long task. This is for the run that does the task, which closes itself.")
	chatOnly   = tools.Refusal("You are inside a long task, which cannot start another one. Do this part yourself.")
	notSteered = tools.Refusal("You are inside a long task, which cannot stop or steer another one. Say in your result what you would want.")
	noneLeft   = tools.Refusal("The limit on what may be spent today with nobody watching is used up. Do it here in the chat if it is small, or tell the user that it has to wait until tomorrow or for a higher limit.")
)

func (b backend) StartTask(ctx context.Context, c tools.Caller, n tools.NewTask) (tools.Task, error) {
	at, err := b.e.locate(ctx, c, "task_start")
	if err != nil {
		return tools.Task{}, err
	}
	if at.task != 0 {
		return tools.Task{}, chatOnly
	}
	limits, err := b.e.limits(ctx)
	if err != nil {
		return tools.Task{}, err
	}
	switch {
	case n.TokenLimit > limits.Task:
		return tools.Task{}, refuse("token_limit can be at most %d, which is what the user allows. Leave it out to use that.", limits.Task)
	case n.TokenLimit == 0:
		n.TokenLimit = limits.Task
	}
	if left, err := b.e.dayLeft(ctx); err != nil {
		return tools.Task{}, err
	} else if !left {
		return tools.Task{}, noneLeft
	}
	if n.Folder != "" {
		if n.Folder, err = b.e.mayWorkIn(ctx, c.WhaleID, n.Folder); err != nil {
			return tools.Task{}, err
		}
	}
	origin, err := b.e.origin(ctx, at, n.MemoryID)
	if err != nil {
		return tools.Task{}, err
	}
	main, err := b.e.conversation(c.WhaleID)
	if err != nil {
		return tools.Task{}, err
	}
	var k task.Task
	err = main.call(ctx, func() error {
		if running := b.e.atWork(c.WhaleID); running >= maxTasks {
			return refuse("%d long tasks of yours are running, which is the most there can be. Wait for one to end.", running)
		}
		k, err = main.startWork(newTask{title: n.Title, brief: n.Brief, folder: n.Folder, parallel: n.Parallel, follow: n.WakeMe, limit: n.TokenLimit, origin: origin, outside: at.outside})
		return err
	})
	return toolTask(k, 0), err
}

// WakeTask takes a task of the whale that is done up again, in its own session
// and folder. A folder or copy that is gone keeps it asleep: it is not looked for
// elsewhere.
func (b backend) WakeTask(ctx context.Context, c tools.Caller, x tools.TaskWake) (tools.Task, error) {
	at, err := b.e.locate(ctx, c, "task_continue")
	if err != nil {
		return tools.Task{}, err
	}
	if at.task != 0 {
		return tools.Task{}, chatOnly
	}
	k, err := b.e.ownTask(ctx, c.WhaleID, x.ID)
	if err != nil {
		return tools.Task{}, err
	}
	if atWork(k.Phase) || k.Phase == task.Interrupted {
		return toolTask(k, 0), b.e.passOn(ctx, at, k, x.Brief)
	}
	if err := b.e.mayWake(k); err != nil {
		return tools.Task{}, err
	}
	limits, err := b.e.limits(ctx)
	if err != nil {
		return tools.Task{}, err
	}
	if left, err := b.e.dayLeft(ctx); err != nil {
		return tools.Task{}, err
	} else if !left {
		return tools.Task{}, noneLeft
	}
	main, err := b.e.conversation(c.WhaleID)
	if err != nil {
		return tools.Task{}, err
	}
	var w *conversation
	if err := main.call(ctx, func() error {
		if n := b.e.atWork(c.WhaleID); n >= maxTasks {
			return refuse("%d long tasks of yours are running, which is the most there can be. Wait for one to end.", n)
		}
		if b.e.worker(k.ID) != nil {
			// It closed a moment ago, and its turn has not quite ended.
			return refuse("Task #%d is just ending. Try again in a moment.", k.ID)
		}
		w, err = main.worker(k.ID, true)
		return err
	}); err != nil {
		return tools.Task{}, err
	}
	err = w.call(ctx, func() error { return w.wakeFor(x.Brief, at.message, limits.Task, 0) })
	return toolTask(k, 0), err
}

// ownTask gives a task of the whale, or refuses one that is not.
func (e *Engine) ownTask(ctx context.Context, whaleID, id int64) (task.Task, error) {
	k, err := e.tasks.Get(ctx, id)
	if errors.Is(err, task.ErrNotFound) || err == nil && (k.WhaleID != whaleID || k.Origin.TrialID != 0) {
		return task.Task{}, refuse("You have no task #%d. Look up the right number with task_list.", id)
	}
	return k, err
}

// userAsked says that the user asked for what a call of the chat does: the turn
// answers what they said, and since then it read no more than the files on this
// computer, as a whale does to see which task is meant. Only then does a whale
// stop a task, let one that was cut off go on or tell one at work.
func userAsked(at live) bool {
	return at.task == 0 && at.handoff == 0 && slices.Contains(at.heard, at.message) && !at.afar
}

// notAsked refuses what only the user's word may do.
func notAsked(what string, id int64) error {
	return refuse("Only the user can %s task #%d, and this is not known to be what they asked for: this turn did not come from their words, "+
		"or after them you read more than the files on this computer: a page, a connector, a skill or what a command printed. Ask the user, and do it once they say so.", what, id)
}

// passOn gives a task that was cut off or is at work what the user wants of it
// now, as they said it in the chat. One that was cut off goes on with it.
func (e *Engine) passOn(ctx context.Context, at live, k task.Task, brief string) error {
	if !userAsked(at) {
		what := "pass anything on to"
		if k.Phase == task.Interrupted {
			what = "let go on"
		}
		return notAsked(what, k.ID)
	}
	said, err := e.whales.Message(ctx, at.message)
	if err != nil {
		return err
	}
	err = e.onTask(ctx, k.ID, func(c *conversation) error {
		switch {
		case c.work.over():
			return ErrTaskOver
		case c.work.ending != nil:
			return ErrTaskEnding
		case c.work.phase == task.Interrupted:
			if err := e.back(e.ctx, c.whale); err != nil {
				return err
			}
			return c.goAgain("continue", PassedOnText(said.Body, brief, true), 0)
		}
		c.tell("passed-on", PassedOnText(said.Body, brief, false))
		c.post(c.next)
		return nil
	})
	switch {
	case errors.Is(err, ErrTaskOver):
		return refuse("Task #%d has just ended. Look at its result, and wake it with task_continue if there is more to do.", k.ID)
	case errors.Is(err, ErrTaskEnding):
		return refuse("Task #%d is ending, so it hears nothing more. Look at its result once it is in.", k.ID)
	case errors.Is(err, ErrOverLimit):
		return refuse("Task #%d stopped at the most it may spend, and goes on only once the user gives it more, on its line in the chat. Tell them.", k.ID)
	}
	return err
}

func (b backend) StopTask(ctx context.Context, c tools.Caller, id int64) (string, error) {
	at, err := b.e.locate(ctx, c, "task_stop")
	if err != nil {
		return "", err
	}
	if at.task != 0 {
		return "", notSteered
	}
	k, err := b.e.ownTask(ctx, c.WhaleID, id)
	if err != nil {
		return "", err
	}
	if k.Phase == task.Stopped || task.Asleep(k.Phase) {
		return string(k.Phase), nil
	}
	if !userAsked(at) {
		return "", notAsked("stop", id)
	}
	return "", b.e.StopTask(ctx, id)
}

// mayWake refuses to wake a task that is not asleep, or that has nowhere to work.
func (e *Engine) mayWake(k task.Task) error {
	switch {
	case k.Phase == task.Stopped:
		return refuse("The user stopped task #%d. Start a new task if there is more to do.", k.ID)
	}
	switch err := e.findable(k); {
	case errors.Is(err, ErrTaskCopyGone):
		return refuse("The copy task #%d worked in, %s, is gone, so it cannot go on. Start a new task if there is more to do.", k.ID, k.Copy)
	case errors.Is(err, ErrTaskFolderGone):
		return refuse("The folder of task #%d, %s, is gone. Ask the user where it went, and do not guess or look for it.", k.ID, k.WorkDir)
	default:
		return err
	}
}

// atWork counts the long tasks of a whale that are not over. It runs on the
// goroutine of the chat.
func (e *Engine) atWork(whaleID int64) int {
	n := 0
	for _, w := range e.workers(whaleID) {
		if s, ok := e.workStates.Load(w.work.id); !ok || atWork(s.(workState).phase) {
			n++
		}
	}
	return n
}

// mayWorkIn gives the folder a task of the whale is to change, without links, or
// refuses it. A whale that asks before every change can have a task in a folder
// added for it: that asks as well.
func (e *Engine) mayWorkIn(ctx context.Context, whaleID int64, folder string) (string, error) {
	real, err := realFolder(folder)
	if err != nil {
		return "", refuse("There is no folder %s. Leave folder out to work in one of its own.", folder)
	}
	if e.inWorkingFolder(whaleID, real) {
		return "", refuse(workingFolder, folder)
	}
	if _, err := e.usable(real); errors.Is(err, ErrOwnFolder) {
		return "", refuse("%s holds the records of this app, which no task may change.", folder)
	} else if err != nil {
		return "", err
	}
	w, err := e.whales.Whale(ctx, whaleID)
	if err != nil {
		return "", err
	}
	if w.Permission == whale.PermissionFull || e.ownFolder(w, real) {
		return real, nil
	}
	if w.Permission == whale.PermissionReadOnly {
		return "", refuse("The user wants to be asked before every change you make, and no long task may start in %s, as it was not added for you. You need no folder. Make the change itself, here in the chat or in a long task without folder: the app shows it to them first, and it is done once they say yes.", folder)
	}
	return "", refuse("You may not change %s. Ask for it with folder_request first, or leave folder out.", folder)
}

// canWrite says whether a whale may change what is at a path, given without
// links and without asking: in its own folder, in the folders added for it, or
// anywhere when it may do everything. One that asks before every change may
// nowhere, not even in its own folder.
func (e *Engine) canWrite(ctx context.Context, whaleID int64, real string) (bool, error) {
	w, err := e.whales.Whale(ctx, whaleID)
	if err != nil {
		return false, err
	}
	switch w.Permission {
	case whale.PermissionFull:
		return true, nil
	case whale.PermissionReadOnly:
		return false, nil
	}
	if e.inWorkingFolder(whaleID, real) {
		return true, nil
	}
	return e.ownFolder(w, real), nil
}

// workingFolder is what a whale is told that hands on its own working folder,
// most often to have new files made.
const workingFolder = "%s is your own working folder, and no task works in it. " +
	"To have files made, start the task with folder left out: it then starts in your working folder, and may write there and in a folder of its own."

// inWorkingFolder says whether a path is in the working folder of a whale.
func (e *Engine) inWorkingFolder(whaleID int64, real string) bool {
	own, err := realFolder(e.whaleDir(whaleID))
	return err == nil && within(real, own)
}

// ownFolder says whether a path is in one of the folders added for a whale.
func (e *Engine) ownFolder(w whale.Whale, real string) bool {
	for _, f := range w.Folders {
		if f, err := realFolder(f); err == nil && within(real, f) {
			return true
		}
	}
	return false
}

// mayRead says whether a whale may have a file opened that is given without links:
// what is its own, what lies in the folders added for whales, and what is in the
// copies tasks work in. One that may do everything may open everything but what is
// the application's.
func (e *Engine) mayRead(ctx context.Context, whaleID int64, real string) (bool, error) {
	if e.inCopies(real) {
		return true, nil
	}
	if !inside(real, e.whaleDir(whaleID)) && (inside(real, e.cfg.Dir) || e.cfg.Records != "" && inside(real, e.cfg.Records)) {
		return false, nil
	}
	w, err := e.whales.Whale(ctx, whaleID)
	if err != nil || w.Permission == whale.PermissionFull {
		return err == nil, err
	}
	return e.letIn(ctx, whaleID, real)
}

// letIn says whether a path is in the folder of a whale or in one that whales were
// let into.
func (e *Engine) letIn(ctx context.Context, whaleID int64, real string) (bool, error) {
	open := []string{e.whaleDir(whaleID)}
	all, err := e.Folders(ctx)
	if err != nil {
		return false, err
	}
	for _, f := range all {
		open = append(open, f.Path)
	}
	for _, f := range open {
		if f, err := realFolder(f); err == nil && within(real, f) {
			return true, nil
		}
	}
	return false, nil
}

// origin puts together what a call of a whale came from. The memory is what
// the whale says it acts on, so it is only checked to be one it knows.
func (e *Engine) origin(ctx context.Context, at live, memoryID int64) (task.Origin, error) {
	o := task.Origin{MessageID: at.message, MemoryID: memoryID, HandoffID: at.handoff}
	if memoryID == 0 {
		return o, nil
	}
	m, err := e.memories.Get(ctx, memoryID)
	if errors.Is(err, memory.ErrNotFound) || err == nil && (!m.DeletedAt.IsZero() || m.WhaleID != at.whale && m.WhaleID != memory.Profile) {
		return o, refuse("You have no memory #%d. Look up the right number with memory_search, or leave memory_id out.", memoryID)
	}
	return o, err
}

func (b backend) ListTasks(ctx context.Context, c tools.Caller) ([]tools.Task, error) {
	all, err := b.e.tasks.ByWhale(ctx, c.WhaleID)
	if err != nil {
		return nil, err
	}
	all = all[:min(len(all), tools.MaxResults)]
	// Every file the whale presented, newest first. Search with nothing to find
	// gives all of them.
	presented, err := b.e.artifacts.Search(ctx, c.WhaleID, "")
	if err != nil {
		return nil, err
	}
	out := make([]tools.Task, len(all))
	for i, k := range all {
		used, err := b.e.spending.Task(ctx, k.ID)
		if err != nil {
			return nil, err
		}
		out[i] = toolTask(k, used.Sum())
		out[i].Folder, out[i].Files = k.RunDir(), handedIn(k, presented)
	}
	return out, nil
}

// maxHandedIn is how many files task_list names of one task.
const maxHandedIn = 10

// handedIn are the files a task presented and those of its evidence that held,
// once each.
func handedIn(k task.Task, presented []artifact.Artifact) []string {
	var out []string
	for _, a := range presented {
		if a.TaskID == k.ID && !slices.Contains(out, a.Path) {
			out = append(out, a.Path)
		}
	}
	for _, e := range k.Evidence {
		if e.Kind == task.EvidenceFile && e.Verified && !slices.Contains(out, e.Path) {
			out = append(out, e.Path)
		}
	}
	return out[:min(len(out), maxHandedIn)]
}

func toolTask(k task.Task, used int64) tools.Task {
	return tools.Task{ID: k.ID, Title: k.Title, Phase: string(k.Phase), Tokens: used, Summary: k.Summary}
}

// inTask runs f on the goroutine of the long task a call comes from. Which one
// that is dsh says, and not the model.
func (b backend) inTask(ctx context.Context, c tools.Caller, tool string, f func(w *conversation) error) error {
	at, err := b.e.locate(ctx, c, tool)
	if err != nil {
		return err
	}
	w := b.e.worker(at.task)
	if w == nil {
		return inTaskOnly
	}
	return w.call(ctx, func() error { return f(w) })
}

func (b backend) ReportProgress(ctx context.Context, c tools.Caller, note string) error {
	return b.inTask(ctx, c, "task_progress", func(w *conversation) error {
		if err := b.e.tasks.SetNote(b.e.ctx, w.work.id, note); err != nil {
			return err
		}
		w.work.note = note
		w.publish()
		return nil
	})
}

func (b backend) FinishTask(ctx context.Context, c tools.Caller, f tools.TaskFinish) (tools.Task, error) {
	var out tools.Task
	at, err := b.e.locate(ctx, c, "task_finish")
	if err != nil {
		return out, err
	}
	w := b.e.worker(at.task)
	if w == nil {
		return out, inTaskOnly
	}
	k, err := b.e.tasks.Get(ctx, at.task)
	if err != nil {
		return out, err
	}
	// The pages are looked at before the task is held up: that takes seconds, and
	// the task can still be stopped meanwhile. All of them share the time dsh gives
	// a tool.
	looks, cancel := context.WithTimeout(ctx, pagesTime)
	defer cancel()
	seen, err := b.e.seeEvidence(looks, c.WhaleID, k.WorkDir, f.Evidence)
	if err != nil {
		return out, err
	}
	var found []task.Evidence
	if !f.Failed {
		// What the last tool gave back is on record once its goroutine has seen to it.
		if err := w.call(ctx, func() error { return nil }); err != nil {
			return out, err
		}
		if found, err = b.e.findIn(ctx, k); err != nil {
			return out, err
		}
	}
	var faulty []faultyPage
	if !f.Failed {
		if faulty, err = b.e.faultyPages(looks, c.WhaleID, k); err != nil {
			return out, err
		}
	}
	err = w.call(ctx, func() error {
		w.syncPhase()
		switch k := w.work; {
		case k.over():
			return refuse("This task is closed already. Say nothing more.")
		case k.ending != nil || w.stopping != nil || k.phase == task.Interrupted:
			return refuse("This task is being stopped. Do nothing more.")
		case k.phase != task.Running:
			return refuse("Something you asked the user is still open. Close the task once they have answered.")
		}
		if fix := w.toFix(faulty); len(fix) > 0 {
			return fix
		}
		var done task.Task
		var err error
		if f.Failed {
			done, err = b.e.tasks.Fail(b.e.ctx, w.work.id, f.Summary, w.toldOf(nil))
		} else {
			done, err = w.closeWith(f, seen, found)
		}
		if err != nil {
			return err
		}
		out = toolTask(done, 0)
		for i, e := range done.Evidence {
			if !e.Verified {
				out.Problems = append(out.Problems, fmt.Sprintf("evidence %d, %s", i+1, strings.ReplaceAll(string(e.Reason), "_", " ")))
			}
		}
		w.finished(done)
		return nil
	})
	return out, err
}

// closeWith ends a task with its evidence, with what was seen of each piece, and
// with what the application found itself.
func (c *conversation) closeWith(f tools.TaskFinish, seen []*task.Seen, found []task.Evidence) (task.Task, error) {
	evidence := make([]task.Evidence, len(f.Evidence))
	for i, e := range f.Evidence {
		evidence[i] = task.Evidence{Kind: task.EvidenceKind(e.Kind), Path: e.Path, URL: e.URL, Seen: seen[i]}
		if evidence[i].Kind != task.EvidenceCommand {
			continue
		}
		evidence[i].Excerpt = e.Command + "\n" + e.Output
		evidence[i].Own = ownCommand.MatchString(e.Command)
		var err error
		if evidence[i].ResultID, err = c.e.ranCommand(c.whale, c.work.card, e.Command, e.Output); err != nil {
			return task.Task{}, err
		}
	}
	return c.e.tasks.Finish(c.e.ctx, c.work.id, f.Summary, evidence, found, c.toldOf(nil))
}

// realFolder gives a folder without links on the way to it.
func realFolder(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return real, checkFolder(real)
}
