package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

type (
	// RoutineSpec is what the user can set about a routine. An empty Timezone
	// is the user's own. With Remind it is a reminder: no model runs, the user
	// is only told.
	RoutineSpec = routine.Spec
	// RoutineTrigger says when it runs: exactly one of Cron, At and Watch is set.
	RoutineTrigger = routine.Trigger
	// Watch is a folder that sets a routine off when files in it are new or
	// changed, compared to when the routine was made or let go on. What changes
	// while the application is closed sets it off once when that opens. Folders
	// below it do not count.
	Watch     = routine.Watch
	RunStatus = routine.Status
	RunCause  = routine.Cause
)

// Routine is something a whale does by itself.
type Routine struct {
	ID        int64
	WhaleID   int64
	MessageID int64 // with which the user asked for it, 0 when made by hand
	RoutineSpec
	Paused   bool
	Finished bool      // paused as it did what it was for, see routine.Routine
	Next     time.Time // zero when nothing is scheduled
	Last     *Run
}

// Run is the record of one time a routine came up. It is also what its card in
// the chat shows, which stays when the routine is deleted.
type Run struct {
	ID        int64     `json:"id"`
	RoutineID int64     `json:"routine_id"`
	Title     string    `json:"title"`
	DueAt     time.Time `json:"due_at"`
	Cause     RunCause  `json:"cause"`
	Status    RunStatus `json:"status"`
	Missed    int       `json:"missed"` // earlier times this one stands for as well
	TaskID    int64     `json:"task_id"`
	Tokens    int64     `json:"tokens"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	// Outcome is how one that has ended went. It is nil for one that was
	// skipped or only told, and has no TaskID when no long task came of it.
	Outcome *Outcome `json:"outcome,omitempty"`
	// Remind is what the user is to be told, for a reminder. Folder is where no
	// files came, for one that tells that. Either is all there is to the run.
	Remind string `json:"remind,omitempty"`
	Folder string `json:"folder,omitempty"`
	// FollowUp is for a follow-up the whale set for itself: the whale was woken.
	// Quiet is when it looked and told the user nothing, nil when it did.
	FollowUp bool     `json:"follow_up,omitempty"`
	Quiet    *Quieted `json:"quiet,omitempty"`
}

// Routines lists the routines of a whale, the oldest first.
func (e *Engine) Routines(ctx context.Context, whaleID int64) ([]Routine, error) {
	all, err := e.routines.List(ctx, whaleID, e.now())
	if err != nil {
		return nil, err
	}
	out := make([]Routine, len(all))
	for i, s := range all {
		out[i] = viewRoutine(s.Routine, s.Next)
		if s.Last != nil {
			last, err := e.viewRun(ctx, s.Routine, *s.Last)
			if err != nil {
				return nil, err
			}
			out[i].Last = &last
		}
	}
	return out, nil
}

func (e *Engine) routine(ctx context.Context, id int64) (Routine, error) {
	r, err := e.routines.Get(ctx, id)
	if err != nil {
		return Routine{}, err
	}
	next, err := e.routines.Next(ctx, id, e.now())
	return viewRoutine(r, next), err
}

func viewRoutine(r routine.Routine, next time.Time) Routine {
	return Routine{ID: r.ID, WhaleID: r.WhaleID, MessageID: r.MessageID, RoutineSpec: r.Spec, Paused: r.Paused, Finished: r.Finished, Next: next}
}

func (e *Engine) viewRun(ctx context.Context, def routine.Routine, r routine.Run) (Run, error) {
	used, err := e.spending.Run(ctx, r.ID)
	if err != nil {
		return Run{}, err
	}
	out := Run{
		ID: r.ID, RoutineID: r.RoutineID, Title: def.Title, DueAt: r.DueAt, Cause: r.Trigger, Status: r.Status, Missed: r.Missed,
		TaskID: r.TaskID, Tokens: used.Sum(), StartedAt: r.StartedAt, EndedAt: r.EndedAt,
	}
	switch {
	case r.Note != "":
		err = json.Unmarshal([]byte(r.Note), &out.Outcome)
	case r.TaskID != 0: // a task is on it, or was before the user made the routine a reminder
	case r.Trigger == routine.TriggerNothing:
		out.Folder = def.Trigger.Watch.Path
	case def.FollowUp:
		out.FollowUp = true
		var quiet []Quieted
		if quiet, err = e.store.quietOf(ctx, wakeLater, r.ID); len(quiet) > 0 {
			out.Quiet = &quiet[len(quiet)-1]
		}
	default:
		out.Remind = def.Remind
	}
	return out, err
}

// RoutineRuns gives the history of a routine, the newest first.
func (e *Engine) RoutineRuns(ctx context.Context, id int64) ([]Run, error) {
	r, err := e.routines.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	all, err := e.routines.Runs(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]Run, len(all))
	for i, x := range all {
		if out[i], err = e.viewRun(ctx, r, x); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CreateRoutine is the user setting up a routine by hand.
func (e *Engine) CreateRoutine(ctx context.Context, whaleID int64, spec RoutineSpec) (Routine, error) {
	r, err := e.createRoutine(ctx, whaleID, 0, spec, e.routines.Create)
	if err != nil {
		return r, err
	}
	return r, e.back(ctx, whaleID)
}

// DraftRoutine is CreateRoutine for one that is off until PauseRoutine lets it run,
// so that the user can see what it would do first, see TryRoutine.
func (e *Engine) DraftRoutine(ctx context.Context, whaleID int64, spec RoutineSpec) (Routine, error) {
	return e.createRoutine(ctx, whaleID, 0, spec, e.routines.Draft)
}

type addRoutine func(ctx context.Context, whaleID, messageID int64, spec RoutineSpec, there routine.Files) (routine.Routine, error)

func (e *Engine) createRoutine(ctx context.Context, whaleID, messageID int64, spec RoutineSpec, add addRoutine) (Routine, error) {
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return Routine{}, err
	}
	if err := e.checkRoutine(&spec); err != nil {
		return Routine{}, err
	}
	r, err := add(ctx, whaleID, messageID, spec, filesNow(spec.Trigger.Watch))
	if err != nil {
		return Routine{}, err
	}
	e.routinesChanged(whaleID)
	return e.routine(ctx, r.ID)
}

func (e *Engine) checkRoutine(spec *RoutineSpec) error {
	spec.Timezone = cmp.Or(spec.Timezone, e.zoneName())
	if path := spec.Trigger.Watch.Path; path != "" {
		if _, err := realFolder(path); err != nil {
			return fmt.Errorf("%w: %s", ErrFolder, path)
		}
	}
	return nil
}

// zoneName is what the user's time zone is called. Go only calls it Local, and
// a routine is to stay in the zone it was made in.
func (e *Engine) zoneName() string {
	if name := e.cfg.Location.String(); name != "Local" {
		return name
	}
	if link, err := os.Readlink("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(link, "zoneinfo/"); ok {
			return name
		}
	}
	return "UTC"
}

// UpdateRoutine replaces what can be set. A new schedule counts from now.
func (e *Engine) UpdateRoutine(ctx context.Context, id int64, spec RoutineSpec) (Routine, error) {
	if err := e.checkRoutine(&spec); err != nil {
		return Routine{}, err
	}
	r, err := e.routines.Update(ctx, id, spec, filesNow(spec.Trigger.Watch))
	if err != nil {
		return Routine{}, err
	}
	e.routinesChanged(r.WhaleID)
	return e.routine(ctx, id)
}

// PauseRoutine stops a routine from coming up, or lets it again. Times that
// passed and files that came meanwhile are not made up, except by one run for a
// routine that was turned off over its failures.
func (e *Engine) PauseRoutine(ctx context.Context, id int64, on bool) error {
	r, err := e.routines.Get(ctx, id)
	if err != nil {
		return err
	}
	if on {
		err = e.routines.Pause(ctx, id)
	} else if err = e.back(ctx, r.WhaleID); err == nil {
		if err = e.letGoOn(ctx, r); err == nil {
			err = e.settleStopped(ctx, r.WhaleID, id, true)
		}
	}
	if err != nil {
		return err
	}
	e.events.emit(Event{Kind: WhalesChanged}) // for Whale.StoppedRoutines
	e.routinesChanged(r.WhaleID)
	return nil
}

// passOver takes what is in the folder of a paused routine for old, before it is
// let go on.
func (e *Engine) passOver(ctx context.Context, r routine.Routine) error {
	if !r.Paused || r.Trigger.Watch.Path == "" {
		return nil
	}
	return e.routines.See(ctx, r.ID, r.Trigger.Watch, filesNow(r.Trigger.Watch))
}

// DeleteRoutine removes a routine and its history. A run under way goes on as
// a long task, and a trial is stopped.
func (e *Engine) DeleteRoutine(ctx context.Context, id int64) error {
	r, err := e.routines.Get(ctx, id)
	if err != nil {
		return err
	}
	if x, ok, err := e.routines.LastTrial(ctx, id); err != nil {
		return err
	} else if ok {
		if err := e.StopTrial(ctx, x.ID); err != nil {
			return err
		}
	}
	if err := e.routines.Delete(ctx, id); err != nil {
		return err
	}
	if err := e.settleStopped(ctx, r.WhaleID, id, false); err != nil {
		return err
	}
	e.routinesChanged(r.WhaleID)
	return nil
}

// RunRoutine runs a routine now. Its schedule stays as it is, and a paused one
// can be run too. A reminder cannot.
func (e *Engine) RunRoutine(ctx context.Context, id int64) (Run, error) {
	if !e.isOpen() {
		return Run{}, ErrClosed
	}
	var out Run
	err := e.schedule.call(ctx, func() error {
		def, err := e.routines.Get(e.ctx, id)
		if err != nil {
			return err
		}
		if err := e.back(e.ctx, def.WhaleID); err != nil {
			return err
		}
		r, err := e.routines.RunNow(e.ctx, id)
		if err != nil {
			return err
		}
		e.schedule.begin(r, "The user asked for this run by hand.")
		out, err = e.viewRun(e.ctx, def, r)
		return err
	})
	return out, err
}

func (e *Engine) routinesChanged(whaleID int64) {
	e.events.emit(Event{Kind: RoutinesChanged, WhaleID: whaleID})
	e.schedule.post(e.schedule.look)
}

// remind does a run that is only to be told: a reminder, or that no files came
// to a folder in time. It puts a line in the chat and tells of it outside the
// window. No model runs and nothing is spent, so no limit is asked. The whale
// hears of it with the next message, as the user may just answer "done". All
// that comes before the record is closed. Should the application go away in
// between, the next start does this again, and what is there stays the only one.
func (c *conversation) remind(def routine.Routine, r routine.Run) error {
	line := c.runCard(def, r)
	if line == 0 {
		return nil // which was logged, and it is tried again with the next start
	}
	v, err := c.e.viewRun(c.e.ctx, def, r)
	if err != nil {
		return err
	}
	if err := c.e.store.addReminded(c.e.ctx, c.whale, def.ID, remindedText(def, r, c.e.cfg.Location)); err != nil {
		return err
	}
	c.e.notices.tell(heads{Notification: Notification{Kind: NotifyReminder, About: []About{{Told: &v}}, WhaleID: c.whale, MessageID: line}})
	if err := c.e.routines.Finish(c.e.ctx, r.ID, routine.StatusDone, ""); err != nil {
		return err
	}
	return c.showRun(r.ID)
}

// startRun does a run as a long task, on the goroutine of the chat.
func (c *conversation) startRun(def routine.Routine, r routine.Run, why string) error {
	ctx, e := c.e.ctx, c.e
	card := c.runCard(def, r)
	limits, err := e.limits(ctx)
	if err != nil {
		return err
	}
	today, err := e.SpentToday(ctx)
	if err != nil {
		return err
	}
	if today.Used >= today.Cap {
		e.notices.tell(heads{day: true, Notification: Notification{Kind: NotifyOverLimit, About: []About{{Title: def.Title, Over: &today}}, WhaleID: c.whale, MessageID: card}})
		_, err := c.endRun(r.ID, routine.StatusOverCap, Outcome{Phase: task.Interrupted, Why: &Notice{Kind: NoticeOverLimit, Over: &today}})
		return err
	}
	k, err := c.startWork(newTask{
		title: def.Title, brief: def.Prompt, limit: cmp.Or(def.TokenCap, limits.Run), card: card, why: why,
		origin: task.Origin{RoutineRunID: r.ID, MessageID: def.MessageID},
		before: func(taskID int64) error { return e.routines.Start(ctx, r.ID, taskID) },
	})
	if err != nil {
		_, end := c.endRun(r.ID, routine.StatusFailed, Outcome{Phase: task.Failed, Summary: err.Error()})
		return errors.Join(fmt.Errorf("engine: run %d, task %d: %w", r.ID, k.ID, err), end)
	}
	return c.showRun(r.ID)
}

// runCard puts the card of a run into the chat, or brings the one there is up
// to date, and gives its number.
func (c *conversation) runCard(def routine.Routine, r routine.Run) int64 {
	v, err := c.e.viewRun(c.e.ctx, def, r)
	if err != nil {
		c.check(err)
		return 0
	}
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // only strings, numbers and times
	}
	n := whale.NewMessage{WhaleID: c.whale, Kind: whale.KindRoutine, Ref: r.ID, Body: def.Title, Data: data, ClientKey: fmt.Sprintf("run-%d", r.ID)}
	m, err := c.e.whales.Append(c.e.ctx, n)
	if err != nil {
		c.check(err)
		return 0
	}
	if string(m.Data) == string(data) {
		c.emitMessage(MessageAdded, m)
		return m.ID
	}
	c.check(c.e.whales.UpdateCard(c.e.ctx, m.ID, n.Body, data))
	c.changed(m.ID)
	return m.ID
}

// showRun brings the card of a run up to date. One whose routine was deleted
// stays as it was.
func (c *conversation) showRun(id int64) error {
	r, err := c.e.routines.Run(c.e.ctx, id)
	if err == nil {
		var def routine.Routine
		if def, err = c.e.routines.Get(c.e.ctx, r.RoutineID); err == nil {
			c.runCard(def, r)
			c.e.events.emit(Event{Kind: RoutinesChanged, WhaleID: c.whale})
		}
	}
	if errors.Is(err, routine.ErrNotFound) {
		return nil
	}
	return err
}

// endRun closes the record of a run. One that is closed keeps how it went, as
// does a run whose task the user took up again later. tell is false when the
// user need not hear of it outside the window, see closeRun.
func (c *conversation) endRun(id int64, status routine.Status, how Outcome) (tell bool, err error) {
	r, err := c.e.routines.Run(c.e.ctx, id)
	if errors.Is(err, routine.ErrNotFound) {
		return true, nil
	}
	if err != nil || r.Status != routine.StatusWaiting && r.Status != routine.StatusRunning {
		return true, err
	}
	// The list of runs has a line for each. The rest is with the task.
	how.Summary, _, _ = strings.Cut(how.Summary, "\n")
	how.Summary = cut(how.Summary, 300)
	if how.Why != nil {
		why := *how.Why
		why.Did = nil
		how.Why = &why
	}
	note, err := json.Marshal(how)
	if err != nil {
		panic(err) // only strings, numbers and times
	}
	tell, err = c.closeRun(r, status, how, string(note))
	if errors.Is(err, routine.ErrNotFound) {
		return true, nil // deleted at this moment, and the run with it
	}
	if err != nil {
		return true, err
	}
	c.e.schedule.post(func() { c.e.schedule.ended(r.RoutineID) })
	return tell, c.showRun(id)
}

// runStatus is how a run went by how its task ended.
func runStatus(p task.Phase, why *Notice) routine.Status {
	switch {
	case p == task.Verified || p == task.Claimed:
		return routine.StatusDone
	case p == task.Failed:
		return routine.StatusFailed
	case why.Kind == NoticeOverLimit:
		return routine.StatusOverCap
	}
	return routine.StatusInterrupted
}

// reconcileRoutines tells of the runs the last run of the application was at,
// and what it did not get to tell.
func (e *Engine) reconcileRoutines(ctx context.Context) error {
	cut, untold, err := e.routines.Reconcile(ctx)
	if err != nil {
		return err
	}
	for _, r := range cut {
		def, err := e.routines.Get(ctx, r.RoutineID)
		if err != nil {
			return err
		}
		e.byWhale[def.WhaleID].runCard(def, r)
	}
	for _, r := range untold {
		def, err := e.routines.Get(ctx, r.RoutineID)
		if err != nil {
			return err
		}
		c := e.byWhale[def.WhaleID]
		if def.FollowUp {
			err = c.followedUp(def, r)
		} else {
			err = c.remind(def, r)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

const notHere = tools.Refusal("Routines are only made and changed when the user asks for it in the chat. Say in your result what you would set up.")

// asksForRoutine places a call that changes what happens later. It has to come
// from the chat, and from a turn the user set off, by a message or by pressing a
// button. A turn dsh began over the end of a command is none, and neither is
// one about what another whale asked or answered.
func (b backend) asksForRoutine(ctx context.Context, c tools.Caller, tool string) (live, error) {
	at, err := b.e.locate(ctx, c, tool)
	if err == nil && (at.task != 0 || at.handoff != 0 || !at.byUser) {
		err = notHere
	}
	return at, err
}

func (b backend) CreateRoutine(ctx context.Context, c tools.Caller, r tools.RoutineSpec) (tools.Routine, error) {
	at, err := b.asksForRoutine(ctx, c, "routine_create")
	if err != nil {
		return tools.Routine{}, err
	}
	spec := RoutineSpec{Title: r.Title, Prompt: r.Prompt, Remind: r.Remind, Trigger: triggerOf(r.Trigger), Timezone: r.Timezone, TokenCap: r.TokenLimit, StaleAfter: r.StaleAfter}
	if err := b.checkCap(ctx, spec.TokenCap); err != nil {
		return tools.Routine{}, err
	}
	made, err := b.e.createRoutine(ctx, c.WhaleID, at.message, spec, b.e.routines.Create)
	return toolRoutine(made), routineRefusal(err)
}

func (b backend) checkCap(ctx context.Context, tokens int64) error {
	limits, err := b.e.limits(ctx)
	if err == nil && tokens > limits.Run {
		err = refuse("token_limit can be at most %d, which is what the user allows for a run. Leave it out to use that.", limits.Run)
	}
	return err
}

func triggerOf(t tools.Trigger) RoutineTrigger {
	return RoutineTrigger{Cron: t.Cron, At: t.At, Watch: Watch{Path: t.Folder, Pattern: t.Pattern}, Once: t.Once, Until: t.Until}
}

func toolRoutine(r Routine) tools.Routine {
	return tools.Routine{ID: r.ID, Paused: r.Paused, Finished: r.Finished, Next: r.Next, RoutineSpec: tools.RoutineSpec{
		Title: r.Title, Prompt: r.Prompt, Remind: r.Remind, Timezone: r.Timezone, TokenLimit: r.TokenCap, StaleAfter: r.StaleAfter,
		Trigger: tools.Trigger{Cron: r.Trigger.Cron, At: r.Trigger.At, Folder: r.Trigger.Watch.Path, Pattern: r.Trigger.Watch.Pattern,
			Once: r.Trigger.Once, Until: r.Trigger.Until},
	}}
}

// routineRefusal turns a rule of routines into what the whale should do.
func routineRefusal(err error) error {
	if no := offerRefusal(err); no != nil {
		return no
	}
	switch {
	case errors.Is(err, routine.ErrTooOften):
		return refuse("Runs must be at least 5 minutes apart. Choose a slower schedule.")
	case errors.Is(err, routine.ErrCron):
		return refuse("cron is not valid. Give five fields: minute hour day month weekday, such as \"0 9 * * 1-5\".")
	case errors.Is(err, routine.ErrPast):
		return refuse("That time has passed. Give one in the future.")
	case errors.Is(err, routine.ErrTimezone):
		return refuse("timezone is not a known IANA name. Leave it out for the user's own.")
	case errors.Is(err, routine.ErrFar):
		return refuse("A follow-up is at most 14 days ahead. For later than that, ask the user whether they want a routine.")
	case errors.Is(err, routine.ErrFollowUps):
		return refuse("You have %d follow-ups waiting already, which is the most there can be. Look at routine_list, and wait for one to come or ask the user to delete one.", routine.MaxFollowUps)
	case errors.Is(err, routine.ErrFollowUp):
		return refuse("A follow-up is for one time, with what to look at.")
	case errors.Is(err, routine.ErrTooMany):
		return refuse("You have as many routines as there can be. Delete one the user no longer needs first.")
	case errors.Is(err, routine.ErrReminder):
		return refuse("A reminder goes by cron or at, and has no token_limit and no skip_after_minutes. If something has to be done or looked at then, give prompt instead of remind.")
	case errors.Is(err, routine.ErrRunActive):
		return refuse("It is running already. Its result comes to the chat.")
	case errors.Is(err, ErrFolder):
		return refuse("watch_folder is not there. Give the absolute path of a folder that exists.")
	}
	return err
}

func (b backend) ListRoutines(ctx context.Context, c tools.Caller) ([]tools.Routine, error) {
	all, err := b.e.Routines(ctx, c.WhaleID)
	if err != nil {
		return nil, err
	}
	out := make([]tools.Routine, len(all))
	for i, r := range all {
		out[i] = toolRoutine(r)
	}
	return out, nil
}

// ownRoutine finds a routine and refuses one of another whale.
func (b backend) ownRoutine(ctx context.Context, c tools.Caller, id int64) (Routine, error) {
	r, err := b.e.routine(ctx, id)
	if errors.Is(err, routine.ErrNotFound) || err == nil && r.WhaleID != c.WhaleID {
		return r, refuse("You have no routine #%d. Take the number from routine_list.", id)
	}
	return r, err
}

func (b backend) UpdateRoutine(ctx context.Context, c tools.Caller, u tools.RoutineChange) (tools.Routine, error) {
	if _, err := b.asksForRoutine(ctx, c, "routine_update"); err != nil {
		return tools.Routine{}, err
	}
	r, err := b.ownRoutine(ctx, c, u.ID)
	if err != nil {
		return tools.Routine{}, err
	}
	spec := r.RoutineSpec
	if u.Title != nil {
		spec.Title = *u.Title
	}
	switch {
	case u.Prompt != nil:
		spec.Prompt, spec.Remind = *u.Prompt, ""
	case u.Remind != nil && spec.Remind == "": // what only counts for work goes
		spec.Remind, spec.Prompt, spec.TokenCap, spec.StaleAfter = *u.Remind, "", 0, 0
	case u.Remind != nil:
		spec.Remind = *u.Remind
	}
	if u.Trigger != nil {
		spec.Trigger = triggerOf(*u.Trigger)
	}
	if u.Timezone != nil {
		spec.Timezone = *u.Timezone
	}
	if u.StaleAfter != nil {
		spec.StaleAfter = *u.StaleAfter
	}
	if u.TokenLimit != nil {
		if err := b.checkCap(ctx, *u.TokenLimit); err != nil {
			return tools.Routine{}, err
		}
		spec.TokenCap = *u.TokenLimit
	}
	if spec != r.RoutineSpec {
		if r, err = b.e.UpdateRoutine(ctx, u.ID, spec); err != nil {
			return tools.Routine{}, routineRefusal(err)
		}
	}
	if u.Paused != nil {
		if err := b.e.PauseRoutine(ctx, u.ID, *u.Paused); err != nil {
			return tools.Routine{}, err
		}
		if r, err = b.e.routine(ctx, u.ID); err != nil {
			return tools.Routine{}, err
		}
	}
	return toolRoutine(r), nil
}

func (b backend) DeleteRoutine(ctx context.Context, c tools.Caller, id int64) error {
	if _, err := b.asksForRoutine(ctx, c, "routine_delete"); err != nil {
		return err
	}
	if _, err := b.ownRoutine(ctx, c, id); err != nil {
		return err
	}
	return b.e.DeleteRoutine(ctx, id)
}

func (b backend) RunRoutine(ctx context.Context, c tools.Caller, id int64) error {
	if _, err := b.asksForRoutine(ctx, c, "routine_run_now"); err != nil {
		return err
	}
	r, err := b.ownRoutine(ctx, c, id)
	if err != nil {
		return err
	}
	if r.Remind != "" {
		return refuse("#%d is a reminder. There is nothing to run: it only tells the user something when it is due.", id)
	}
	_, err = b.e.RunRoutine(ctx, id)
	return routineRefusal(err)
}
