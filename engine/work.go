package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/spend"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// work is what a conversation has more when it is that of a long task. Its
// messages hang under the card in the chat, and nobody types into it: all it
// is told comes from the application.
//
// The phase follows one rule: Stopped and Interrupted are only set once
// nothing runs any more (settleWork), and Verified only by task.Finish.
type work struct {
	id, card int64
	run      int64 // of a routine, 0 for none
	handoff  int64 // the request of another whale it is done for
	limit    int64
	dir      string // its own, where the session runs
	folder   string // what it is about when that is elsewhere, or empty
	title    string
	brief    string
	why      string // how a run of a routine came about, not kept
	outside  bool   // begun by a turn that had read outside content

	phase   task.Phase
	note    string
	tokens  int64
	ending  *ending
	left    []string       // could not be stopped
	stray   bool           // some of it dsh had not told of, so no signal will say that it ended
	nudged  bool           // reminded to close the task
	last    string         // the last thing it said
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
	tokens   int64
	stopping bool
	wait     Wait
	retry    Retry
	left     string
}

func (k *work) over() bool {
	switch k.phase {
	case task.Verified, task.Claimed, task.Failed, task.Stopped:
		return true
	}
	return false
}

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
		id: k.ID, card: k.CardID, run: k.Origin.RoutineRunID, handoff: k.Origin.HandoffID, limit: k.TokenLimit,
		dir: e.taskDir(k), title: k.Title, brief: k.Brief, phase: k.Phase, note: k.Note,
		idle: func() {}, waitFor: map[int64]bool{}, asked: map[int64]bool{},
	}
	if k.WorkDir != c.work.dir {
		c.work.folder = k.WorkDir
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
// chat. One that was interrupted in an earlier run gets a goroutine again.
func (c *conversation) worker(id int64) (*conversation, error) {
	if w := c.e.worker(id); w != nil {
		return w, nil
	}
	ctx := c.e.ctx
	k, err := c.e.tasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if k.Phase != task.Interrupted {
		return nil, ErrTaskOver
	}
	w := newWork(c.e, k)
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
		WhaleID: c.whale, Title: n.title, Brief: n.brief, Origin: n.origin, WorkDir: n.folder, TokenLimit: n.limit,
	})
	if err != nil {
		return k, err
	}
	fail := func(err error) (task.Task, error) {
		_, failErr := c.e.tasks.Fail(ctx, k.ID, err.Error())
		return k, errors.Join(err, failErr)
	}
	dir := c.e.taskDir(k)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail(err)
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
	w.work.outside, w.work.why = n.outside, n.why
	w.tell("start", "")
	c.e.workStates.Store(k.ID, workState{who: w.who(), title: k.Title, phase: k.Phase}) // it counts from here on
	if err := c.e.adoptWork(w); err != nil {
		return fail(err)
	}
	w.post(w.next)
	return k, nil
}

// taskDir is where the session of a task runs, whatever folder it is about. It
// is below the folder of the whale, as dsh only finds what is always in view
// from there.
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
	p.Text = o.text
	if !s.renewed {
		return p, func() {}, nil
	}
	b, err := c.brief()
	if err != nil {
		return p, nil, err
	}
	p.Text = TaskText(b, c.e.cfg.Location) + o.text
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
	b := TaskBrief{ID: k.id, Title: k.title, Brief: k.brief, Dir: k.dir, Folder: k.folder, Note: k.note, Run: k.why}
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

// within says whether a clean path is a folder or lies in it.
func within(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// moveTo changes the phase on record. Two things to wait for never follow each
// other directly.
func (c *conversation) moveTo(to task.Phase) {
	k := c.work
	if k.phase == to {
		return
	}
	if !task.CanMove(k.phase, to) {
		c.moveTo(task.Running)
	}
	_, err := c.e.tasks.Move(c.e.ctx, k.id, to)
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
	s := workState{
		who: c.who(), title: k.title, phase: k.phase, note: k.note, tokens: k.tokens,
		stopping: k.ending != nil && k.ending.to == task.Stopped, left: strings.Join(k.left, "\n"),
	}
	if k.atWork() {
		s.wait = c.waitsFor()
	}
	if c.turn != nil {
		s.retry = c.turn.retry
	}
	if reflect.DeepEqual(s, k.shown) {
		return
	}
	k.shown = s
	c.e.workStates.Store(k.id, s)
	v, err := c.e.Task(c.e.ctx, k.id)
	if err != nil {
		c.check(err)
		return
	}
	c.e.events.emit(Event{Kind: TaskChanged, WhaleID: c.whale, TaskID: k.id, Task: &v})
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
// said last has to do for a result.
func (c *conversation) nudge() {
	k := c.work
	if !k.nudged {
		k.nudged = true
		c.tell("nudge", NudgeText(k.id, c.jobNames()))
		return
	}
	done, err := c.e.tasks.Finish(c.e.ctx, k.id, cmp.Or(cut(strings.TrimSpace(k.last), 2000), "没有说结果"), nil)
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
	k.phase, c.outbox = done.Phase, nil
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
	k.idle()
	c.cancelAsks()
	for id := range k.waitFor {
		_, err := c.e.approvals.Cancel(c.e.ctx, id)
		c.check(err)
		c.inChat(func(main *conversation) { main.closeRequest(id) })
	}
	c.publish()
	if c.session != nil {
		c.check(c.e.whales.EndSegment(c.e.ctx, c.session.ID, "the task is over", ""))
	}
	c.dismissWork()
}

// dismissWork takes a task out of everything. Nothing runs on its goroutine
// after the current function.
func (c *conversation) dismissWork() {
	k := c.work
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
	c.outbox = nil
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
	if e.to == task.Stopped {
		e.why.Did = c.didAll()
	}
	c.cancelAsks()
	c.moveTo(e.to)
	c.parted(e.why)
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
	left := c.jobNames()
	c.moveTo(task.Interrupted)
	now, err := c.e.tasks.Get(c.e.ctx, k.id)
	if err != nil {
		c.check(err)
		return
	}
	c.outcome(now, &Notice{Kind: NoticeQuit, Left: left})
}

// outcome tells the chat how a task ended, and the whale with the next
// message. why is nil when the task was closed.
func (c *conversation) outcome(k task.Task, why *Notice) {
	line := outcomeLine(k, why)
	outside := c.work.outside || c.session != nil && c.e.sessions.readOutside(c.session.SessionID)
	c.check(c.e.store.addNews(c.e.ctx, who{whale: c.whale}, taskNews(k, line.Body), outside))
	run, status := c.work.run, routine.StatusInterrupted
	if run != 0 {
		status = runStatus(k.Phase, why)
	}
	handoff := c.work.handoff
	c.inChat(func(main *conversation) {
		main.unseen = true
		if run != 0 {
			main.check(main.endRun(run, status, line.Body))
		}
		id, _ := main.add(line)
		if v, err := main.e.Task(main.e.ctx, k.ID); err != nil { // Task.Why is known from here on
			main.check(err)
		} else {
			main.e.events.emit(Event{Kind: TaskChanged, WhaleID: k.WhaleID, TaskID: k.ID, Task: &v})
		}
		if kind, ok := parting(k, why); ok {
			main.e.notices.tell(heads{Notification: Notification{
				Kind: kind, Text: cut(k.Title+"："+oneLine(line.Body), 200), WhaleID: k.WhaleID, TaskID: k.ID, MessageID: id,
			}})
		}
		if handoff != 0 {
			main.taskServed(handoff, line.Body)
		}
		main.publish()
	})
}

type outcomeData struct {
	Outcome bool    `json:"outcome"`
	Notice  *Notice `json:"notice,omitempty"`
}

func outcomeLine(k task.Task, why *Notice) whale.NewMessage {
	data, err := json.Marshal(outcomeData{Outcome: true, Notice: why})
	if err != nil {
		panic(err) // only strings and numbers
	}
	return whale.NewMessage{
		Kind: whale.KindTask, Ref: k.ID, Body: outcomeText(k, why), Data: data,
		ClientKey: fmt.Sprintf("task-%d-%s-%d", k.ID, k.Phase, k.UpdatedAt.UnixMilli()),
	}
}

func outcomeText(k task.Task, why *Notice) string {
	switch k.Phase {
	case task.Verified:
		return "做完了，已核对：" + k.Summary
	case task.Claimed:
		var bad []string
		for _, e := range k.Evidence {
			if !e.Verified && e.Reason != task.ReasonLink {
				bad = append(bad, cmp.Or(e.Path, e.Excerpt)+"（"+reasonText[e.Reason]+"）")
			}
		}
		if len(bad) == 0 {
			return "它说做完了：" + k.Summary
		}
		return "它说做完了：" + k.Summary + "\n对不上的：" + strings.Join(bad, "、")
	case task.Failed:
		return "没做成：" + k.Summary
	}
	return noticeText(*why)
}

var reasonText = map[task.Reason]string{
	task.ReasonNoPath: "没说是哪个文件", task.ReasonRelative: "没说在哪", task.ReasonMissing: "文件不在",
	task.ReasonUnreadable: "文件读不了", task.ReasonNotFile: "不是文件", task.ReasonOld: "开工前就有了，没改过",
	task.ReasonNoResult: "记录里没有这条命令，或者输出不一样",
}

// eachTool goes through what the task did with tools, the latest first, until
// f says that it has seen enough.
func (c *conversation) eachTool(f func(m whale.Message, d toolData) (more bool)) error {
	for before := int64(0); ; {
		ms, err := c.e.whales.Before(c.e.ctx, c.whale, c.work.card, before, 100)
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

// didAll lists what the task has done, for whoever stopped it.
func (c *conversation) didAll() []string {
	var did []string
	c.check(c.eachTool(func(_ whale.Message, d toolData) bool {
		if !strings.HasPrefix(d.Tool, ownTools) {
			did = append(did, (&call{tool: d.Tool, args: rawArgs(d.Args)}).String())
		}
		return len(did) < maxDid
	}))
	slices.Reverse(did)
	return did
}

// ranCommand looks a command up in the record of the task: it must have been
// run in it, have worked, and have printed the excerpt.
func (c *conversation) ranCommand(command, excerpt string) (result int64, err error) {
	command, excerpt = oneLine(command), oneLine(excerpt)
	err = c.eachTool(func(m whale.Message, d toolData) bool {
		var a struct {
			Command string `json:"command"`
		}
		if d.Failed || strings.HasPrefix(d.Tool, ownTools) || json.Unmarshal([]byte(d.Args), &a) != nil {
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
	if k.run != 0 {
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
			s.On = append(s.On, SpentOn{What: spentText[kind], Tokens: tokens, WhaleID: c.whale, TaskID: k.id})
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

var spentText = map[spend.Kind]string{spend.KindTurn: "干活", spend.KindCompaction: "整理上下文"}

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
		_, err = c.e.tasks.Move(ctx, k.id, task.Running)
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
