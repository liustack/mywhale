package engine

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/skill"
	"github.com/liustack/mywhale/spend"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// work is what a conversation has more when it is that of a long task. Its
// messages hang under the card in the chat, and nobody types into it: all it
// is told comes from the application.
//
// The phase follows one rule: Stopped and Interrupted are only set once
// nothing runs any more (settleWork), and Verified only by task.Finish.
type work struct {
	id, card  int64
	run       int64  // of a routine, 0 for none
	trial     int64  // of a routine that is tried out, 0 for none, see trial.go
	handoff   int64  // the request of another whale it is done for
	message   int64  // that it came of
	followUp  string // what it was last woken for, see wake
	wokenBy   int64  // the message it was woken over
	limit     int64
	dir       string                 // its own, for what it makes
	folder    string                 // the one of the user it changes, without links, or empty
	copy      string                 // a git worktree of folder that it works in instead, see atDesk
	branch    string                 // of the copy
	fresh     bool                   // it has not worked yet, so it may still get a copy
	parallel  bool                   // the whale asked for a copy should another task change folder
	holds     bool                   // it changes folder, and nobody else may, see writers
	queued    int64                  // the task it waits for, as that one changes folder
	looked    bool                   // what is in its folder was noted as it began, see lookAround
	keeping   func()                 // stops the copy of its folder that is being made, see keepOriginals
	kept      bool                   // that was made
	round     int                    // how often it was woken
	toldPages map[string]pageVersion // the faulty pages it heard of, see toFix
	title     string
	brief     string
	why       string // how a run of a routine came about, not kept
	outside   bool   // begun by a turn that had read outside content

	phase   task.Phase
	note    string
	trail   []Step // where it said it is in this round, see noted
	tokens  int64
	ending  *ending
	left    []string       // could not be stopped
	stray   bool           // some of it dsh had not told of, so no signal will say that it ended
	nudged  bool           // reminded to close the task
	last    string         // the last thing it said
	touched []string       // applications it did something in, see touched
	idle    func()         // stops the timer that runs while it rests
	told    int            // counts the messages to it
	waitFor map[int64]bool // cards of the user it waits for between two turns
	asked   map[int64]bool // requests to other whales it waits for
	closed  bool
	shown   workState
}

// ending is a task on its way out: why, and as what once it is at rest.
type ending struct {
	to  task.Phase
	why Notice
}

// workState is what the others see of a long task at work.
type workState struct {
	who
	title    string
	phase    task.Phase
	note     string
	trail    []Step
	tokens   int64
	stopping bool
	wait     Wait
	retry    Retry
	drafting string
	left     string
}

func (k *work) over() bool {
	switch k.phase {
	case task.Verified, task.Claimed, task.Failed, task.Stopped:
		return true
	}
	return false
}

// halted says whether it waits for the user without asking anything: it was
// cut off, to go on or be given up, or it would not stop, to be stopped once
// more. See PutOffTask.
func (k *work) halted() bool { return k.phase == task.Interrupted || len(k.left) > 0 }

// atWork says whether anything may still go on for the task.
func (k *work) atWork() bool { return atWork(k.phase) }

func atWork(p task.Phase) bool {
	return p == task.Running || p == task.AwaitingApproval || p == task.AwaitingAnswer
}

const (
	// jobPatience is how long a task may wait for a command it left running
	// before it is asked to look after it.
	jobPatience = 30 * time.Minute
	// jobGrace is how long dsh has to begin a turn after a command ended.
	jobGrace = time.Minute
	// lastWords is how long a task may go on after it was closed.
	lastWords = 2 * time.Minute
	// maxTasks is how many long tasks of a whale run at a time.
	maxTasks = 5
	// recordedOutput is how much output of a tool is kept in a long task,
	// where evidence is looked up in it.
	recordedOutput = 64_000
	// maxDid is how many things a stopped task lists as done.
	maxDid = 20
)

func newWork(e *Engine, k task.Task) *conversation {
	c := newConversation(e, k.WhaleID)
	c.work = &work{
		id: k.ID, card: k.CardID, message: k.Origin.MessageID, followUp: k.FollowUp, wokenBy: k.WokenBy, limit: k.TokenLimit,
		dir: e.taskDir(k), title: k.Title, brief: k.Brief, phase: k.Phase, note: k.Note,
		idle: func() {}, waitFor: map[int64]bool{}, asked: map[int64]bool{}, toldPages: map[string]pageVersion{},
	}
	if k.WorkDir != c.work.dir {
		c.work.folder = k.WorkDir
	}
	c.work.copy, c.work.branch = k.Copy, k.Branch
	c.work.run, c.work.round, c.work.trial = k.Run(), k.Round, k.Origin.TrialID
	if k.Round == 0 {
		// Nor does a later round answer the request the task began with.
		c.work.handoff = k.Origin.HandoffID
	}
	return c
}

func (e *Engine) worker(id int64) *conversation {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.works[id]
}

// workers gives the long tasks in memory, of one whale or of all for 0.
func (e *Engine) workers(whaleID int64) []*conversation {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []*conversation
	for _, c := range e.works {
		if whaleID == 0 || c.whale == whaleID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b *conversation) int { return cmp.Compare(a.work.id, b.work.id) })
	return out
}

func (e *Engine) adoptWork(c *conversation) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.started || e.closed {
		return ErrClosed
	}
	e.works[c.work.id] = c
	e.running.Go(c.run)
	return nil
}

var (
	// ErrTaskOver refuses to touch a task that has ended for good.
	ErrTaskOver = errors.New("engine: this task has ended")
	// ErrTaskGoesOn refuses to continue a task that was not interrupted.
	ErrTaskGoesOn = errors.New("engine: this task is not interrupted")
	// ErrOverLimit refuses to go on with nothing left to spend.
	ErrOverLimit = errors.New("engine: the spending limit is used up")
)

// worker finds a long task that has not ended, on the goroutine of its whale's
// chat. One that was interrupted in an earlier run gets a goroutine again, and
// with asleep so does one that is done, to be woken.
func (c *conversation) worker(id int64, asleep bool) (*conversation, error) {
	if w := c.e.worker(id); w != nil {
		return w, nil
	}
	ctx := c.e.ctx
	k, err := c.e.tasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if k.Phase != task.Interrupted && !(asleep && task.Asleep(k.Phase)) {
		return nil, ErrTaskOver
	}
	w := newWork(c.e, k)
	if k.Phase == task.Interrupted {
		if err := w.readTrail(k); err != nil {
			return nil, err
		}
	}
	seg, ok, err := c.e.whales.TaskSegment(ctx, id)
	if err != nil {
		return nil, err
	}
	if ok {
		s := &session{Segment: seg}
		if s.persona, s.renewed, err = c.e.store.session(ctx, seg.ID); err != nil {
			return nil, err
		}
		w.session = s
	}
	asked, err := c.e.approvals.Pending(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range asked {
		if r.TaskID == id && r.Standing {
			w.work.waitFor[r.ID] = true
		}
	}
	return w, c.e.adoptWork(w)
}

// newTask is a long task to start.
type newTask struct {
	title, brief string
	folder       string // empty for one of its own
	parallel     bool   // see tools.NewTask
	follow       bool   // the chat goes on by itself when a round ends, see answerDoor
	limit        int64
	origin       task.Origin
	outside      bool
	// card puts the task on a card there is, that of the run of a routine, and
	// why says how the run came about.
	card int64
	why  string
	// before is done once the task is on record, and has to succeed before
	// anything is sent.
	before func(taskID int64) error
}

// startWork puts a long task on record and on a card, and sets it going. It
// runs on the goroutine of the chat.
func (c *conversation) startWork(n newTask) (task.Task, error) {
	ctx := c.e.ctx
	k, err := c.e.tasks.Create(ctx, task.New{
		WhaleID: c.whale, Title: n.title, Brief: n.brief, Origin: n.origin, WorkDir: n.folder, TokenLimit: n.limit, Follow: n.follow,
	})
	if err != nil {
		return k, err
	}
	fail := func(err error) (task.Task, error) {
		_, failErr := c.e.tasks.Fail(ctx, k.ID, err.Error(), nil)
		return k, errors.Join(err, failErr)
	}
	dir := c.e.taskDir(k)
	if k.Origin.TrialID == 0 { // else it makes nothing
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fail(err)
		}
	}
	k.WorkDir = cmp.Or(k.WorkDir, dir)
	if n.before != nil {
		if err := n.before(k.ID); err != nil {
			return fail(err)
		}
	}
	k.CardID = n.card
	if k.CardID == 0 {
		k.CardID, _ = c.add(taskCard(k))
	}
	if err := c.e.tasks.Place(ctx, k.ID, k.CardID, k.WorkDir); err != nil {
		return fail(err)
	}
	w := newWork(c.e, k)
	w.work.outside, w.work.why, w.work.fresh, w.work.parallel = n.outside, n.why, true, n.parallel
	w.tell("start", "")
	c.e.workStates.Store(k.ID, workState{who: w.who(), title: k.Title, phase: k.Phase}) // it counts from here on
	if err := c.e.adoptWork(w); err != nil {
		return fail(err)
	}
	w.post(w.next)
	return k, nil
}

// taskDir is where a task puts what it makes when it is about no folder in
// particular. The session runs in the folder of the whale around it, where it may
// write.
func (e *Engine) taskDir(k task.Task) string {
	return filepath.Join(e.whaleDir(k.WhaleID), "tasks", fmt.Sprint(k.ID))
}

func taskCard(k task.Task) whale.NewMessage {
	return whale.NewMessage{Kind: whale.KindTask, Body: k.Title, Ref: k.ID, ClientKey: fmt.Sprintf("task-%d", k.ID)}
}

// tell queues a message to the task. The brief goes in front of it by itself
// when the session does not have it.
func (c *conversation) tell(kind, text string) {
	k := c.work
	k.told++
	c.outbox = append(c.outbox, outgoing{request: fmt.Sprintf("task-%d-%s-%d-%d", k.id, kind, c.e.now().UnixMilli(), k.told), text: text})
}

func (c *conversation) composeWork(o outgoing) (p Prompt, told func(), err error) {
	s := c.session
	p.Text, c.outsideNews = o.text, false
	if o.message != 0 { // what the user said on the task's page
		m, err := c.e.whales.Message(c.e.ctx, o.message)
		if err != nil {
			return p, nil, err
		}
		var pointed, looking []Attachment
		p.Attachments, pointed, looking = byPath(m.Attachments, filepath.Join(c.e.whaleDir(c.whale), InboxDir))
		pointed = append(pointed, looking...) // a task is told the path of a file the user is looking at like any other
		spots, err := spotsOf(m)
		if err != nil {
			return p, nil, err
		}
		p.Attachments = append(p.Attachments, cropsOf(spots)...)
		if !o.wake {
			p.Text = TaskUserText(m.Body, pointed, spots)
		}
	}
	if !s.renewed && !o.wake {
		return p, func() {}, nil
	}
	b, err := c.brief()
	if err != nil {
		return p, nil, err
	}
	if !s.renewed {
		p.Text += WakeText(b)
		return p, func() {}, nil
	}
	c.outsideNews = len(b.Skills) > 0
	if p.Text = TaskText(b, c.e.cfg.Location) + o.text; c.looks() {
		p.Text = TrialText(b, c.e.cfg.Location) + o.text
	}
	return p, func() {
		if c.session == s {
			s.renewed = false
			c.check(c.e.store.setRenewed(c.e.ctx, s.ID, false))
		}
	}, nil
}

// brief gathers what a session needs to know of the task it works on.
func (c *conversation) brief() (TaskBrief, error) {
	ctx, k := c.e.ctx, c.work
	b := TaskBrief{
		ID: k.id, Title: k.title, Brief: k.brief, Dir: k.dir, Home: c.e.whaleDir(c.whale), Folder: k.folder,
		Copy: k.copy, Branch: k.branch, FollowUp: k.followUp, Note: k.note, Run: k.why,
	}
	if b.Folder != "" {
		b.Skills, b.Unread = skill.InFolder(c.runDir())
	}
	if err := c.briefFrom(&b); err != nil {
		return b, err
	}
	if k.folder != "" || k.copy != "" {
		core, err := c.e.memories.Core(ctx, c.whale)
		if err != nil {
			return b, err
		}
		b.Agreed = slices.DeleteFunc(slices.Concat(core.Profile, core.Whale), func(m memory.Memory) bool { return m.Kind == memory.Fact })
	}
	said, err := c.e.whales.Before(ctx, c.whale, k.card, 0, 200)
	if err != nil {
		return b, err
	}
	room := c.e.cfg.RecentChars
	for _, m := range slices.Backward(said) {
		if m.Kind != whale.KindWhale || m.Body == "" {
			continue
		}
		if room -= len([]rune(m.Body)); room < 0 {
			break
		}
		b.Recent = append(b.Recent, Said{MessageID: m.ID, At: m.CreatedAt, Text: m.Body})
	}
	slices.Reverse(b.Recent)
	return b, nil
}

// briefFrom adds what the job comes from: the words of the user, when they are
// what it came of or was woken over, and the goal of the whale. Its memories are
// not for it. The main whale looks after the user, which says nothing of a job.
func (c *conversation) briefFrom(b *TaskBrief) error {
	ctx, k := c.e.ctx, c.work
	var err error
	if b.Words, b.Spots, err = c.userSaid(k.message); err != nil {
		return err
	}
	if b.FollowWords, b.FollowSpots, err = c.userSaid(k.wokenBy); err != nil {
		return err
	}
	w, err := c.e.whales.Whale(ctx, c.whale)
	if err != nil {
		return err
	}
	if !w.Primary {
		b.Goal = oneLine(w.Duty)
	}
	return nil
}

// userSaid gives a message of the chat when the user said it, and what they
// pointed at with it, else nothing.
func (c *conversation) userSaid(id int64) (string, []Spot, error) {
	if id == 0 {
		return "", nil, nil
	}
	switch m, err := c.e.whales.Message(c.e.ctx, id); {
	case errors.Is(err, whale.ErrMessageNotFound):
	case err != nil:
		return "", nil, err
	case m.Kind == whale.KindUser && m.WhaleID == c.whale:
		spots, err := spotsOf(m)
		return m.Body, spots, err
	}
	return "", nil, nil
}

// within says whether a clean path is a folder or lies in it.
func within(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// moveTo changes the phase on record. Two things to wait for never follow each
// other directly.
func (c *conversation) moveTo(to task.Phase) { c.moveWith(to, nil) }

// moveWith is moveTo with more to write along: what the end of a round comes
// with, see toldOf.
func (c *conversation) moveWith(to task.Phase, also task.Also) {
	k := c.work
	if c.looks() && to == task.Interrupted {
		to = task.Stopped // it is tried again, and never goes on
	}
	if k.phase == to {
		return
	}
	if !task.CanMove(k.phase, to) {
		c.moveTo(task.Running)
	}
	_, err := c.e.tasks.Move(c.e.ctx, k.id, to, also)
	c.check(err)
	k.phase = to
}

// syncPhase makes the phase say what the task waits for.
func (c *conversation) syncPhase() {
	k := c.work
	if !k.atWork() || k.ending != nil {
		return
	}
	want := task.Running
	for _, a := range c.asks {
		if a.group == nil {
			want = task.AwaitingApproval
			break
		}
		want = task.AwaitingAnswer
	}
	if c.atRest() && len(k.waitFor) > 0 {
		want = task.AwaitingApproval
	}
	c.moveTo(want)
}

func (c *conversation) publishWork() {
	k := c.work
	if k.closed {
		return
	}
	c.syncPhase()
	if !k.atWork() && (k.looked || k.holds || k.queued != 0) {
		c.leftWork(true)
	}
	s := workState{
		who: c.who(), title: k.title, phase: k.phase, note: k.note, trail: k.trail, tokens: k.tokens,
		stopping: k.ending != nil && k.ending.to == task.Stopped, left: strings.Join(k.left, "\n"),
	}
	if k.atWork() {
		s.wait = c.waitsFor()
		if k.queued > 0 { // else for the moment it takes to put files back
			s.wait = Wait{For: WaitFolder, Task: k.queued}
		}
	}
	if c.turn != nil {
		s.retry, s.drafting = c.turn.retry, c.turn.drafting
	}
	if reflect.DeepEqual(s, k.shown) {
		return
	}
	k.shown = s
	c.e.workStates.Store(k.id, s)
	if c.looks() {
		c.e.events.emit(Event{Kind: RoutinesChanged, WhaleID: c.whale})
		c.e.noteBusy()
		c.e.noteAwake()
		return
	}
	if err := c.e.tellTask(k.id); err != nil {
		c.check(err)
		return
	}
	if m, err := c.e.whales.Message(c.e.ctx, k.card); err != nil {
		c.check(err)
	} else {
		c.emitMessage(MessageChanged, m)
	}
	c.inChat(func(main *conversation) { main.publish() })
	c.e.noteBusy()
	c.e.noteAwake()
}

// inChat runs f on the goroutine of the chat, which a task never waits for.
func (c *conversation) inChat(f func(main *conversation)) {
	if main := c.e.of(who{whale: c.whale}); main != nil {
		main.post(func() { f(main) })
	}
}

// goOn is for a turn that ended well: the task goes on, waits, or is over.
func (c *conversation) goOn() {
	k := c.work
	k.idle()
	switch {
	case len(c.outbox) > 0 || c.waitsForOthers():
	case len(c.jobs) > 0:
		c.lookAgain(jobPatience)
	case c.looks():
		c.breakOff(task.Stopped, Notice{}, false) // which is the end of it, see trialOver
	default:
		c.nudge()
	}
	c.next()
}

func (c *conversation) waitsForOthers() bool { return len(c.work.waitFor) > 0 || len(c.work.asked) > 0 }

// lookAgain sees after a while whether a task that rests still does.
func (c *conversation) lookAgain(after time.Duration) {
	k := c.work
	k.idle()
	k.idle = c.e.cfg.Clock.AfterFunc(after, func() {
		c.post(func() {
			switch {
			case k.over() && !c.still():
				// It was closed, and does not find an end.
				if c.stopping == nil {
					c.halt(&stopping{silent: true})
				}
			case k.atWork() && k.ending == nil && c.atRest() && c.calling == nil && len(c.outbox) == 0 && !c.waitsForOthers():
				c.nudge()
				c.next()
			}
			c.publish()
		})
	})
}

// nudge reminds a task that stopped without closing. The second time what it
// said last has to do for a result. Without a word there is none, not even
// one it claims, and the model failed it.
func (c *conversation) nudge() {
	k := c.work
	if !k.nudged {
		k.nudged = true
		c.tell("nudge", NudgeText(k.id, c.jobNames()))
		return
	}
	if strings.TrimSpace(k.last) == "" {
		c.breakOffFor(Failure{Problem: ModelError, Detail: "the task ended without a word"}, false)
		return
	}
	var found []task.Evidence
	now, err := c.e.tasks.Get(c.e.ctx, k.id)
	if err == nil {
		found, err = c.e.findIn(c.e.ctx, now)
	}
	if err != nil {
		c.check(err)
		return
	}
	done, err := c.e.tasks.Finish(c.e.ctx, k.id, cut(strings.TrimSpace(k.last), 2000), nil, found, c.toldOf(nil))
	if err != nil {
		c.check(err)
		return
	}
	c.finished(done)
	c.leaveWork()
}

// finished is for a task that was closed. Its turn may go on for a moment.
func (c *conversation) finished(done task.Task) {
	k := c.work
	// What it had not been given yet, it will not get: the user can send it
	// again, which wakes it.
	k.phase = done.Phase
	c.withdraw()
	c.outcome(done, nil)
	c.lookAgain(lastWords)
	c.publish()
}

// leaveWork puts a task that is over away, once nothing of it runs.
func (c *conversation) leaveWork() {
	if !c.still() {
		if c.stopping == nil {
			c.halt(&stopping{silent: true})
		}
		return
	}
	c.closeWork()
}

func (c *conversation) closeWork() {
	k := c.work
	if k.closed {
		return
	}
	if len(k.left) > 0 && k.over() {
		// It waited to be stopped once more, and may have been put off: it
		// waits no more, and is not to come back.
		_, err := c.e.tasks.PutOff(c.e.ctx, k.id, time.Time{})
		c.check(err)
	}
	k.idle()
	c.cancelAsks()
	for id := range k.waitFor {
		_, err := c.e.approvals.Cancel(c.e.ctx, id)
		c.check(err)
		c.inChat(func(main *conversation) { main.closeRequest(id) })
	}
	c.publish()
	// One that is done keeps its session, which goes on when it is woken.
	if c.session != nil && !task.Asleep(k.phase) {
		c.check(c.e.whales.EndSegment(c.e.ctx, c.session.ID, "the task is over", ""))
	}
	c.dismissWork()
}

// dismissWork takes a task out of everything. Nothing runs on its goroutine
// after the current function.
func (c *conversation) dismissWork() {
	k := c.work
	c.leftWork(false)
	c.leaveComputer()
	c.leaveBrowser()
	k.closed = true
	k.idle()
	c.closeSession()
	c.ageTimer()
	c.noToolsTimer()
	c.e.mu.Lock()
	delete(c.e.works, k.id)
	c.e.mu.Unlock()
	c.e.workStates.Delete(k.id)
	for id := range c.asks {
		c.e.cards.Delete(id)
	}
	c.abandon()
	c.e.keeper.leave(c.who())
	c.inChat(func(main *conversation) { main.publish() })
	c.e.noteBusy()
	c.e.noteAwake()
}

// still says that nothing of the session runs or is about to.
func (c *conversation) still() bool {
	return c.atRest() && c.waking == nil && c.calling == nil && len(c.jobs) == 0 && !c.work.stray
}

// breakOff ends a task early. It counts as ended once dsh and its signals
// agree that nothing runs any more. doubt is for when dsh may be at work
// without having said so.
func (c *conversation) breakOff(to task.Phase, why Notice, doubt bool) {
	k := c.work
	if !k.atWork() {
		return
	}
	if k.ending == nil || to == task.Stopped {
		k.ending = &ending{to: to, why: why}
	}
	c.withdraw()
	k.idle()
	switch {
	case c.stopping != nil:
	case c.still() && !(doubt && c.session != nil):
		c.settleWork()
	default:
		c.halt(&stopping{silent: true})
	}
	c.publish()
}

func (c *conversation) breakOffFor(f Failure, doubt bool) {
	c.report(f)
	c.breakOff(task.Interrupted, Notice{Kind: NoticeFailed, Problem: f.Problem, Detail: f.Detail}, doubt)
}

// workStopped is endStop for a long task.
func (c *conversation) workStopped(s *stopping, left []string) {
	k := c.work
	if len(left) == 0 && c.turn == nil && s.err == nil {
		k.stray = false
		c.settleWork()
		return
	}
	if errors.Is(s.err, ErrGone) {
		return // wentDown follows
	}
	n := Notice{Kind: NoticeNotStopped, Left: left}
	if s.err != nil {
		n.Detail = s.err.Error()
	}
	c.notice(n, "")
	c.inChat(func(main *conversation) { main.notice(n, "") })
	k.left, k.stray = left, len(left) > len(c.jobNames())
	if k.over() {
		// The result stands, and that something is left of it has been told.
		// This stays to put down the turn that dsh begins when that ends, but
		// keeps nobody from restarting dsh.
		c.e.keeper.leave(c.who())
	}
}

// settleWork ends a task that was broken off, as nothing of it runs any more.
func (c *conversation) settleWork() {
	k := c.work
	if k.over() {
		c.closeWork()
		return
	}
	if k.ending == nil {
		return // a turn that dsh began for a task at rest was put down
	}
	e := k.ending
	k.ending, k.left = nil, nil
	c.cancelAsks()
	why := e.why
	if why.Kind == NoticeStopped {
		why.Apps = c.work.touched
	}
	c.moveWith(e.to, c.toldOf(&why))
	c.parted(why)
}

// parted tells how a task that did not get to its end was left.
func (c *conversation) parted(why Notice) {
	k, err := c.e.tasks.Get(c.e.ctx, c.work.id)
	if err != nil {
		c.check(err)
		return
	}
	c.outcome(k, &why)
	if c.work.over() {
		c.closeWork()
		return
	}
	c.e.keeper.leave(c.who())
	c.publish()
}

// workRested is for whatever ended while no stop is under way.
func (c *conversation) workRested() {
	k := c.work
	switch {
	case !c.still() || c.stopping != nil:
	case k.over(), k.ending != nil:
		c.settleWork()
	case k.atWork():
		c.lookAgain(jobGrace)
	}
}

func (c *conversation) workTurnEnded(w TurnEnded) {
	k := c.work
	switch {
	case k.over():
		c.leaveWork()
	case k.ending != nil:
		c.workRested()
	case !k.atWork():
	case w.End == EndCompleted:
		c.goOn()
	case w.End == EndFailed:
		c.breakOffFor(*w.Failure, false)
	default:
		c.breakOff(task.Interrupted, Notice{Kind: NoticeCutOff}, false)
	}
}

// workDown is wentDown for a long task. cut says that it was at work.
func (c *conversation) workDown(cut bool, left []string) {
	k := c.work
	if k.stray {
		left, k.stray = k.left, false
	}
	switch {
	case k.over():
		c.closeWork()
		return
	case !k.atWork():
		return
	case k.ending != nil && len(left) == 0:
	case k.ending != nil, cut, len(left) > 0:
		// Whether its commands died with dsh nobody can tell, so it is not
		// called stopped even if that is what the user wanted.
		k.ending = &ending{to: task.Interrupted, why: Notice{Kind: NoticeCutOff, Left: left}}
	default:
		c.next()
		return
	}
	c.settleWork()
}

// shelve leaves a task when the application closes: dsh is about to be ended,
// so from here on it is interrupted, whatever else comes.
func (c *conversation) shelve() {
	c.keepReply()
	k := c.work
	if !k.atWork() {
		return
	}
	why := &Notice{Kind: NoticeQuit, Left: c.jobNames()}
	c.moveWith(task.Interrupted, c.toldOf(why))
	// What it changed is counted from the note of its start once it goes on.
	c.leftWork(false)
	now, err := c.e.tasks.Get(c.e.ctx, k.id)
	if err != nil {
		c.check(err)
		return
	}
	c.outcome(now, why)
}

// toldOf is what the end of a round of a task is written with: the news of it
// for the whale, which hears of it with the next message. why is nil when the
// task was closed, and gets what was done until then. A look tells nobody.
func (c *conversation) toldOf(why *Notice) task.Also {
	if c.looks() {
		return nil
	}
	if why != nil {
		did, err := c.e.didIn(c.whale, c.work.card)
		c.check(err)
		why.Did = did
	}
	outside := c.work.outside || c.session != nil && c.e.sessions.readOutside(c.session.SessionID)
	return func(tx *sql.Tx, k task.Task) error {
		news, err := newsIn(c.e.ctx, tx, c.whale, taskNews(outcomeOf(k, why)), outside)
		if err != nil {
			return err
		}
		return c.e.taskBell(c.e.ctx, tx, k, news)
	}
}

// outcome tells the chat how a task ended, once that is on record with toldOf.
func (c *conversation) outcome(k task.Task, why *Notice) {
	if c.looks() {
		c.trialOver(k, *why)
		return
	}
	c.e.kickInbox() // see toldOf
	o := outcomeOf(k, why)
	run, status := c.work.run, routine.StatusInterrupted
	if run != 0 {
		status = runStatus(k.Phase, why)
	}
	handoff := c.work.handoff
	c.inChat(func(main *conversation) {
		main.unseen = true
		tell := true
		if run != 0 {
			var err error
			tell, err = main.endRun(run, status, o)
			main.check(err)
		}
		id, _ := main.add(outcomeLine(k, why))
		main.check(main.e.tellTask(k.ID)) // Task.Why is known from here on
		if kind, ok := parting(k, why); ok && tell {
			h := heads{Notification: Notification{
				Kind: kind, About: []About{{Outcome: &o}}, WhaleID: k.WhaleID, TaskID: k.ID, MessageID: id,
			}}
			if k.Phase == task.Interrupted {
				h.halt = k.ID
			}
			main.e.notices.tell(h)
		}
		if handoff != 0 {
			main.taskServed(handoff, o)
		}
		main.publish()
	})
}

// outcomeData is what the line at the end of a round of a task keeps. The rest
// is with the task, as long as it has not been woken since: then the line has
// what the round ended with in Summary and Unproven.
type outcomeData struct {
	Phase    Phase          `json:"phase"`
	Notice   *Notice        `json:"notice,omitempty"`
	Round    int            `json:"round,omitempty"`
	Summary  string         `json:"summary,omitempty"`
	Unproven []TaskEvidence `json:"unproven,omitempty"`
}

func outcomeLine(k task.Task, why *Notice) whale.NewMessage {
	o := outcomeOf(k, why)
	data, err := json.Marshal(outcomeData{Phase: k.Phase, Notice: why, Round: k.Round, Summary: o.Summary, Unproven: o.Unproven})
	if err != nil {
		panic(err) // only strings and numbers
	}
	return whale.NewMessage{
		Kind: whale.KindTask, Ref: k.ID, Body: string(k.Phase), Data: data,
		ClientKey: fmt.Sprintf("task-%d-%s-%d", k.ID, k.Phase, k.UpdatedAt.UnixMilli()),
	}
}

// eachTool goes through what a task did with tools, the latest first, until f
// says that it has seen enough.
func (e *Engine) eachTool(whaleID, card int64, f func(m whale.Message, d toolData) (more bool)) error {
	for before := int64(0); ; {
		ms, err := e.whales.Before(e.ctx, whaleID, card, before, 100)
		if err != nil || len(ms) == 0 {
			return err
		}
		before = ms[0].ID
		for _, m := range slices.Backward(ms) {
			if m.Kind != whale.KindTool || m.State != whale.StateDone {
				continue
			}
			var d toolData
			if err := json.Unmarshal(m.Data, &d); err != nil {
				return err
			}
			if !f(m, d) {
				return nil
			}
		}
	}
}

// didIn lists what a task that was left has done, by its whale and its card.
func (e *Engine) didIn(whaleID, card int64) ([]string, error) {
	var did []string
	err := e.eachTool(whaleID, card, func(_ whale.Message, d toolData) bool {
		// Of our own tools only this one changes what is the user's.
		if name, ours := toolname.Ours(d.Tool); (!ours && !toolname.Loads(d.Tool) || name == "trash_put") && !d.Failed {
			did = append(did, (&call{tool: d.Tool, args: rawArgs(d.Args)}).String())
		}
		return len(did) < maxDid
	})
	slices.Reverse(did)
	return did, err
}

// ownCommand finds the commands of cmd/whalekit in what a whale ran, wherever they
// are in it. That one of them succeeded proves nothing: behind a pipe it always
// does, whatever it says. What it made is the proof. A folder of that name with
// something below it is not the command. One without is taken for it, which costs a
// piece of evidence and shows nothing as done that is not.
var ownCommand = regexp.MustCompile(`(^|[^\w.-])mywhale($|[^\w./-])`)

// ranCommand looks a command up in the record of a whale under card, 0 for its
// chat: it must have been run there, have exited with 0, and have printed the
// excerpt.
func (e *Engine) ranCommand(whaleID, card int64, command, excerpt string) (result int64, err error) {
	command, excerpt = oneLine(command), oneLine(excerpt)
	err = e.eachTool(whaleID, card, func(m whale.Message, d toolData) bool {
		var a struct {
			Command string `json:"command"`
		}
		if !d.Succeeded || json.Unmarshal([]byte(d.Args), &a) != nil {
			return true
		}
		if oneLine(a.Command) == command && strings.Contains(oneLine(d.Output), excerpt) {
			result = m.ID
			return false
		}
		return true
	})
	return result, err
}

// overLimit gives the limit the task has used up, or nil.
func (c *conversation) overLimit(ctx context.Context) (*Spending, error) {
	k := c.work
	entries, err := c.e.spending.TaskEntries(ctx, k.id)
	if err != nil {
		return nil, err
	}
	s := Spending{Limit: LimitTask, Cap: k.limit}
	if k.run != 0 || k.trial != 0 {
		s.Limit = LimitRun
	}
	by := map[spend.Kind]int64{}
	for _, e := range entries {
		by[e.Kind] += e.Input + e.Output
		s.Used += e.Input + e.Output
		if e.Estimated {
			s.Guessed += e.Input + e.Output
		}
	}
	k.tokens = s.Used
	if s.Used >= s.Cap {
		for kind, tokens := range by {
			s.On = append(s.On, SpentOn{What: spentOn[kind], Tokens: tokens, WhaleID: c.whale, TaskID: k.id})
		}
		slices.SortFunc(s.On, func(a, b SpentOn) int { return cmp.Compare(b.Tokens, a.Tokens) })
		return &s, nil
	}
	today, err := c.e.SpentToday(ctx)
	if err != nil || today.Used < today.Cap {
		return nil, err
	}
	return &today, nil
}

var spentOn = map[spend.Kind]SpentWhat{spend.KindTurn: SpentWork, spend.KindTrial: SpentWork, spend.KindCompaction: SpentTidying}

// keepWithin breaks the task off when it has used up a limit, or when nobody
// can tell. It says whether the task may go on.
func (c *conversation) keepWithin() bool {
	over, err := c.overLimit(c.e.ctx)
	switch {
	case err != nil:
		c.check(err)
		c.breakOffFor(Failure{Problem: Broken, Detail: err.Error()}, false)
	case over != nil:
		c.breakOff(task.Interrupted, Notice{Kind: NoticeOverLimit, Over: over}, false)
	default:
		return true
	}
	return false
}

// goAgain takes an interrupted task up again. limit replaces the one it had
// when it is not 0.
func (c *conversation) goAgain(kind, text string, limit int64) error {
	ctx, k := c.e.ctx, c.work
	switch {
	case k.over():
		return ErrTaskOver
	case k.phase != task.Interrupted || c.stopping != nil:
		return ErrTaskGoesOn
	}
	was := k.limit
	if limit != 0 {
		k.limit = limit
	}
	over, err := c.overLimit(ctx)
	if err == nil && over != nil {
		err = fmt.Errorf("%w: %d of %d", ErrOverLimit, over.Used, over.Cap)
	}
	if err == nil && limit != 0 {
		err = c.e.tasks.SetTokenLimit(ctx, k.id, limit)
	}
	if err == nil {
		_, err = c.e.tasks.Move(ctx, k.id, task.Running, nil)
	}
	if err != nil {
		k.limit = was
		return err
	}
	k.phase, k.nudged = task.Running, false
	c.tell(kind, text)
	c.post(c.next)
	c.publish()
	return nil
}

// wakeFor takes a task that is done up again for more of the same job: followUp is
// what to do, and message what the whale was answering in the chat. The round
// may spend limit more. heard is what the user said to the task itself, which the
// wake brings it, or 0. It runs on the goroutine of the task, which the chat has
// just loaded.
func (c *conversation) wakeFor(followUp string, message, limit, heard int64) error {
	ctx, k := c.e.ctx, c.work
	used, err := c.e.spending.Task(ctx, k.id)
	if err == nil {
		err = c.e.tasks.SetTokenLimit(ctx, k.id, used.Sum()+limit)
	}
	if err == nil {
		var woken task.Task
		woken, err = c.e.tasks.Wake(ctx, k.id, followUp, message)
		k.round = woken.Round
	}
	if err != nil {
		c.dismissWork()
		return err
	}
	k.phase, k.limit, k.nudged, k.note, k.trail = task.Running, used.Sum()+limit, false, "", nil
	k.followUp, k.wokenBy = followUp, message
	k.told++
	c.outbox = append(c.outbox, outgoing{request: fmt.Sprintf("task-%d-wake-%d-%d", k.id, c.e.now().UnixMilli(), k.told), wake: true, message: heard})
	c.e.workStates.Store(k.id, workState{who: c.who(), title: k.title, phase: k.phase})
	c.post(c.next)
	c.publish()
	return nil
}
