package engine

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/spend"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// maxOutput is how much of what a tool gave back is kept.
const maxOutput = 4000

// turn is one turn of the main chat.
type turn struct {
	request  string
	attended bool // the user set it off
	woke     bool // the app began it for the inbox, see answerDoor
	quiet    bool // and the whale says nothing of it
	// hushed is what it wrote after it chose to keep quiet, which goes with the
	// trace of the task and not into the chat. hushing is the reply being written.
	hushed  []string
	hushing string
	hidden  bool // a round of tidying up, or an aside
	cause   cause
	said    string   // the last reply in it
	saidIn  int64    // the message of said
	final   bool     // nothing was done after that reply
	answer  string   // the last reply before another message was read, if final
	why     noAnswer // it was put an end to, for whoever waits for an answer
	reply   *reply
	calls   map[string]*call
	order   []*call
	calling bool  // the model is being asked, and there is no bill for it yet
	heard   int64 // characters of its answer
	retry   Retry
	gates   []string        // calls to connectors that were asked about, see closeGates
	sites   map[string]bool // see agreedTo
	// forwards got where they were to go in this turn. Their lines come after
	// the reply, which says why.
	forwards []handoffRow
	drafting string // see Status
	// About controlling the computer: questions of dsh about an application that is
	// being looked up, and those the user is told not to have allowed.
	lookups, leftOut []string
	barred           bool // it was told that macOS does not let it go on
	hands            hands
	surfing          surfing
}

func (t *turn) hears(text string) {
	t.calling, t.retry = true, Retry{}
	t.heard += int64(utf8.RuneCountInString(text))
}

// reply is a message being written.
type reply struct {
	id     int64
	text   string
	taken  string // back by dsh, to be written over by the next try
	saving bool   // a save is due
}

type call struct {
	tool    string
	raw     string
	args    json.RawMessage // raw, or nil when that is not JSON
	message int64
	begun   time.Time // when it began, or was approved
	agreed  bool      // it was approved
	done    bool
	failed  bool   // the tool gave an error in place of doing it
	whale   string // the whale a question of a task went to, see askedOf
}

func (k *call) String() string {
	if s := summary(k.args); s != "" {
		return k.tool + ": " + s
	}
	return k.tool
}

// drafted is a call that changes a file, as String gives it, once its file is known.
func drafted(w ToolDrafted) string {
	var a struct {
		Path string `json:"file_path"`
	}
	if json.Unmarshal(w.Args, &a) != nil || a.Path == "" {
		return ""
	}
	return w.Tool + ": " + cut(oneLine(a.Path), 200)
}

// liveText holds the replies being written, for whoever reads the conversation
// between two saves.
type liveText struct {
	mu   sync.Mutex
	text map[int64]string
}

func (l *liveText) get(id int64) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.text[id]
	return t, ok
}

func (l *liveText) set(id int64, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text[id] = text
}

func (l *liveText) drop(id int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.text, id)
}

// handle takes in one signal of dsh about the main session.
func (c *conversation) handle(session string, what What) {
	defer c.publish()
	if c.session == nil || c.session.SessionID != session || c.work != nil && c.work.closed {
		return // the last words of a session that was replaced
	}
	switch w := what.(type) {
	case TurnStarted:
		c.turnStarted(w)
		return
	case MessageRead:
		c.messageRead(w.RequestID)
		return
	case MessageDropped:
		c.messageDropped(w)
		return
	case Used:
		c.used(w)
		return
	case ToolsChecked:
		if slices.Contains(w.Missing, webSearch) {
			c.e.health.report(NoWebSearch, 0, "")
		} else {
			c.e.health.clear(0, NoWebSearch)
		}
		return
	case ConnectorsChecked:
		if c.looks() {
			return // what the whale has at work is what counts
		}
		c.e.connectorsChecked(c.whale, w.Missing)
		return
	case CompactionStarted:
		c.summed = false
		return
	case CompactionEnded:
		if w.Failed && !c.summed {
			c.guess(0, true)
		}
		if !w.Ours && !w.Failed {
			c.renewed()
			if c.work != nil {
				// It would go on without knowing what for.
				c.tell("brief", "")
				c.next()
				return
			}
			c.aftermath = c.round == nil
		}
		return
	case JobStarted:
		c.jobs[w.JobID] = w.Label
		c.e.keeper.hold(c.who())
		return
	case JobEnded:
		delete(c.jobs, w.JobID)
		if c.turn == nil && c.stopping == nil {
			c.wake()
		}
		c.settleStop()
		if c.work != nil {
			c.workRested()
			return
		}
		if c.atRest() {
			c.next()
		}
		return
	}
	t := c.turn
	if t == nil {
		c.e.log(fmt.Errorf("engine: whale %d: %T outside a turn", c.whale, what))
		return
	}
	switch w := what.(type) {
	case TextGrew:
		t.hears(w.Text)
		c.textGrew(t, w.Text)
	case TextSettled:
		c.textSettled(t, w.Text)
	case TextDropped:
		t.drafting = ""
		c.textDropped(t)
	case ToolDrafted:
		if edits[w.Tool] {
			t.drafting = drafted(w)
		}
	case ThinkingGrew:
		t.hears(w.Text)
		if !t.hidden {
			c.e.events.emit(grew(c.event(ThoughtGrew), 0, w.Text, 0))
		}
	case ToolStarted:
		c.toolStarted(t, w)
	case ToolEnded:
		c.toolEnded(t, w)
	case ApprovalAsked:
		var args json.RawMessage
		if k := t.calls[w.CallID]; k != nil && k.tool == w.Tool {
			args = k.args
		}
		c.approvalAsked(t, w, args, shown{detail: args})
	case QuestionAsked:
		c.questionAsked(t, w)
	case ComputerAsked:
		c.computerAsked(t, w)
	case ComputerStepped:
		c.stepped(t, w)
	case AskWithdrawn:
		c.askWithdrawn(w.AskID)
	case ApprovalSettled:
		c.approvalSettled(t, w)
	case Retrying:
		c.cutOff(t, w.Problem)
		t.calling, t.retry = true, Retry{Problem: w.Problem, Attempt: w.Attempt, Max: w.Max}
		c.within(nil)
	case TurnEnded:
		c.turnEnded(t, w)
	}
}

func grew(e Event, message int64, text string, from int) Event {
	e.MessageID, e.Text, e.From = message, text, from
	return e
}

func (c *conversation) turnStarted(w TurnStarted) {
	t := &turn{request: w.RequestID, attended: w.RequestID != "", calls: map[string]*call{}, calling: true}
	if c.round != nil && w.RequestID == c.round.request {
		t.hidden = true
	}
	c.turn = t
	c.wokeUp()
	c.e.keeper.hold(c.who())
	if w.RequestID != "" {
		c.cutShort = c.cutShort && t.hidden
		if w.RequestID == c.sent.request {
			t.cause = c.sent.cause
			t.attended = !c.sent.unwatched
			t.woke = c.sent.bell
		}
		if c.awaiting == w.RequestID {
			c.awaiting = ""
		}
	}
	c.noteAlone(t)
	// After a stop only the user sets the whale going again. dsh may still
	// have had something to say, such as that a command ended.
	quiet := c.quiet
	if c.work != nil {
		c.work.idle()
		quiet = c.work.ending != nil || !c.work.atWork()
	}
	if quiet && c.stopping == nil {
		c.halt(&stopping{silent: true})
	}
}

// noteAlone puts on record whether the user set off a turn of the chat, for
// guessLost. A round of tidying up leaves no message to guess by, and a long
// task is always alone.
func (c *conversation) noteAlone(t *turn) {
	if c.work != nil || t.hidden || c.alone == !t.attended {
		return
	}
	if err := c.e.store.setAlone(c.e.ctx, c.whale, !t.attended); err != nil {
		c.check(err)
		return
	}
	c.alone = !t.attended
}

func (c *conversation) textGrew(t *turn, text string) {
	if text == "" {
		return
	}
	if t.hidden {
		c.round.text += text
		return
	}
	if t.quiet && t.reply == nil {
		t.hushing += text
		return
	}
	if t.reply == nil {
		id, ok := c.add(whale.NewMessage{Kind: whale.KindWhale, State: whale.StateStreaming, Body: text})
		if !ok {
			return
		}
		t.reply = &reply{id: id, text: text}
		c.e.live.set(id, text)
		return
	}
	r := t.reply
	from := len(r.text)
	r.text += text
	c.e.live.set(r.id, r.text)
	c.e.events.emit(grew(c.event(ReplyGrew), r.id, text, from))
	c.saveLater(r)
}

func (c *conversation) textSettled(t *turn, text string) {
	if t.hidden {
		c.round.text = text
		return
	}
	if t.quiet && t.reply == nil {
		if text != "" {
			t.hushed = append(t.hushed, text)
		}
		t.hushing = ""
		return
	}
	if t.reply == nil {
		c.textGrew(t, text)
	}
	if t.reply != nil {
		t.reply.text = text
	}
	c.endReply(t, whale.StateDone)
}

func (c *conversation) textDropped(t *turn) {
	if t.hidden {
		c.round.text = ""
		return
	}
	if t.quiet && t.reply == nil {
		t.hushing = ""
		return
	}
	if r := t.reply; r != nil {
		// The line stays and is written over by the next try.
		r.taken, r.text = cmp.Or(r.text, r.taken), ""
		c.e.live.set(r.id, "")
		c.changed(r.id)
	}
}

// saveLater keeps what is written so far, not more often than SaveEvery.
func (c *conversation) saveLater(r *reply) {
	if r.saving {
		return
	}
	r.saving = true
	c.e.cfg.Clock.AfterFunc(c.e.cfg.SaveEvery, func() {
		c.post(func() {
			r.saving = false
			if c.turn != nil && c.turn.reply == r {
				c.check(c.e.whales.SaveStreaming(c.e.ctx, r.id, r.text))
			}
		})
	})
}

func (c *conversation) endReply(t *turn, state whale.State) {
	r := t.reply
	if r == nil {
		return
	}
	t.reply = nil
	if state == whale.StateStopped {
		r.text = cmp.Or(r.text, r.taken) // no other try came, and the user has seen it
	}
	if r.text != "" {
		t.said, t.saidIn, t.final = r.text, r.id, state == whale.StateDone
		if c.work != nil {
			c.work.last = r.text
		}
	}
	c.check(c.e.whales.FinishReply(c.e.ctx, r.id, r.text, state))
	c.e.live.drop(r.id)
	c.changed(r.id)
}

func (c *conversation) toolStarted(t *turn, w ToolStarted) {
	k := &call{tool: w.Tool, raw: string(w.Args), args: rawArgs(string(w.Args)), begun: c.e.now()}
	t.calls[w.CallID] = k
	t.order = append(t.order, k)
	t.retry, t.drafting = Retry{}, ""
	c.surfs(t, w.Tool, w.CallID)
	defer func() { t.final = false }()
	if t.hidden {
		// What it says before it is done with its tools is not the note.
		c.round.text = ""
		return
	}
	c.endReply(t, whale.StateDone)
	defer c.mayOnlyLook(w.Tool)
	if k.tool == quietTool {
		return // it says the user sees nothing of the turn
	}
	k.message, _ = c.add(whale.NewMessage{Kind: whale.KindTool, State: whale.StateStreaming, Data: toolLine(toolData{Tool: k.tool, Args: k.raw})})
	if k.tool == computerTool {
		c.operated(t, false, "", false)
	}
}

func (c *conversation) toolEnded(t *turn, w ToolEnded) {
	c.gateLeft(w.CallID)
	c.surfed(t, w.CallID)
	k := t.calls[w.CallID]
	if k == nil || k.done {
		return
	}
	if c.stopping != nil && w.Failed {
		// Cut off by the stop, which dsh reports as a failure of the tool.
		// The line is closed, but it is not among what was done.
		c.endTool(k, w, whale.StateStopped)
		if k.tool == computerTool {
			c.computerEnded(t, w.CallID, true)
		}
		delete(t.calls, w.CallID)
		t.order = slices.DeleteFunc(t.order, func(o *call) bool { return o == k })
		return
	}
	k.done, k.failed = true, w.Failed
	if k.tool == computerTool {
		c.computerEnded(t, w.CallID, w.Failed)
	}
	c.worked()
	c.endTool(k, w, whale.StateDone)
	if c.work != nil && !w.Failed {
		c.follow(k)
	}
	if !slices.ContainsFunc(t.order, func(k *call) bool { return !k.done }) {
		t.calling = true // with what the tools gave back
	}
	if k.tool == computerTool && !t.hidden {
		c.operated(t, true, w.Output, w.Failed)
	}
}

func (c *conversation) endTool(k *call, w ToolEnded, state whale.State) {
	if k.message == 0 {
		return
	}
	keep := maxOutput
	if c.work != nil {
		keep = recordedOutput
	}
	c.check(c.e.whales.FinishTool(c.e.ctx, k.message, toolLine(toolData{
		Tool: k.tool, Args: k.raw, Output: cut(w.Output, keep), Failed: w.Failed, Succeeded: w.Succeeded,
		TookMS: c.e.now().Sub(k.begun).Milliseconds(), EndedMS: c.e.now().UnixMilli(), Whale: k.whale,
	}), state))
	c.changed(k.message)
}

func toolLine(d toolData) json.RawMessage {
	data, err := json.Marshal(d)
	if err != nil {
		panic(err) // only strings
	}
	return data
}

// closeTurn ends every line of the turn that is still open.
func (c *conversation) closeTurn(t *turn, state whale.State) {
	c.endReply(t, state)
	for _, h := range t.forwards {
		c.showHandoff(h, h.Text)
	}
	for _, k := range t.order {
		if !k.done {
			c.endTool(k, ToolEnded{}, whale.StateStopped)
		}
	}
	c.cancelAsks()
	c.closeGates(t)
	c.leaveComputer()
	c.leaveBrowser()
	if c.work != nil {
		c.work.touched = slices.Compact(slices.Sorted(slices.Values(slices.Concat(c.work.touched, touched([]*turn{t})))))
	}
	c.turn = nil
}

func (c *conversation) turnEnded(t *turn, w TurnEnded) {
	again := false
	if w.End == EndCompleted && c.stopping == nil && c.unanswered(t) {
		switch {
		case len(c.outbox) > 0 || slices.ContainsFunc(c.unread, func(u *unread) bool { return !u.adrift }):
		// What the user said next is answered along with it.
		case t.cause.handoff == 0 && !askedAgain(t.request):
			again = true
		default:
			w = TurnEnded{End: EndFailed, Failure: &Failure{Problem: ModelError, Detail: "the model ended the turn without a word"}}
		}
	}
	switch w.End {
	case EndStopped:
		c.cutOff(t, "")
	case EndFailed:
		c.cutOff(t, w.Failure.Problem)
	}
	state := whale.StateDone
	if w.End != EndCompleted {
		state = whale.StateStopped
	}
	c.closeTurn(t, state)
	c.keepHushed(t)
	switch w.End {
	case EndCompleted:
		c.errors = 0
		c.e.keeper.proven()
		c.e.health.clear(0, Offline, OutOfCredit, SignedOut, RateLimited, ServerError)
		if !c.looks() {
			c.e.health.clear(c.whale, ModelError, ModelGone, WhaleBroken, Broken)
		}
		if !t.hidden && !again && !t.quiet {
			c.unseen = true
		}
	}
	c.showMemories()
	if s := c.stopping; s != nil {
		s.ended = append(s.ended, t)
	}
	c.expect()
	if c.work != nil {
		if c.stopping != nil {
			c.settleStop()
		} else {
			c.workTurnEnded(w)
		}
		return
	}
	if w.End == EndFailed {
		if w.Failure.Problem == ModelError {
			// Only these may lie in the session. A new one would not bring
			// back the network or the credit.
			c.errors++
			if c.errors >= c.e.cfg.ErrorsBeforeNew {
				c.renew = renewErrors
			}
		}
		switch {
		case t.hidden:
			c.report(*w.Failure)
		case w.Failure.Problem == TooLong:
			// It is all there up to the cut, and the user says how to go on.
			c.errors, c.unseen = 0, true
			c.fail(*w.Failure)
		default:
			c.cutShort = true
			c.fail(*w.Failure)
		}
	}
	if id := t.cause.handoff; id != 0 {
		switch w.End {
		case EndFailed:
			t.why = cmp.Or(t.why, noAnswer{HandoffProblem, w.Failure.Problem})
		case EndStopped:
			t.why = cmp.Or(t.why, noAnswer{HandoffHalted, ""})
		}
		c.served(id, cmp.Or(t.answer, t.said), t.why)
	}
	if !t.hidden && !again {
		var why noAnswer
		switch w.End {
		case EndFailed:
			why = noAnswer{HandoffProblem, w.Failure.Problem}
		case EndStopped:
			why = noAnswer{HandoffHalted, ""}
		}
		c.cardsServed(t, why)
	}
	if c.stopping != nil {
		c.settleStop()
		return
	}
	if t.hidden {
		c.endRound(w.End == EndCompleted)
	}
	switch {
	case again && t.woke:
		// Asked again, it may still say nothing with stay_quiet.
		c.outbox = append(c.outbox, outgoing{request: fmt.Sprintf("%s%d", silentPrefix, c.e.now().UnixNano()), text: SilentDoorText, alone: true, unwatched: true, bell: true})
	case again:
		c.outbox = append(c.outbox, outgoing{request: fmt.Sprintf("%s%d", silentPrefix, c.e.now().UnixNano()), text: SilentText})
	case !t.hidden:
		c.wakeEnded()
	}
	c.next()
}

// unanswered says that a turn of the chat the user waits for ended with nothing
// to show for it: no words, no line of a tool, card or forward, and no command
// left running. What the model thinks is not kept, and loading tools has no
// line.
func (c *conversation) unanswered(t *turn) bool {
	if c.work != nil || t.hidden || !t.attended && !t.woke || t.quiet || t.said != "" || t.reply != nil && t.reply.text != "" || len(t.forwards) > 0 || len(c.jobs) > 0 {
		return false
	}
	// What stay_quiet refused is not a word either.
	return !slices.ContainsFunc(t.order, func(k *call) bool { return !toolname.Loads(k.tool) && k.tool != quietTool })
}

// Requests that ask the whale to go on: after a turn without a word, and when
// the user tries again after a failure, see pickUp.
const (
	silentPrefix   = "silent-"
	continuePrefix = "continue-"
)

// askedAgain says whether a request already asks the model once more. A turn
// without a word after it is a failure, which is not asked about again.
func askedAgain(request string) bool {
	return strings.HasPrefix(request, silentPrefix) || strings.HasPrefix(request, continuePrefix)
}

func (c *conversation) report(f Failure) {
	id := int64(0) // the account and the network are the same for all
	switch f.Problem {
	case TooLong, NoPictures:
		return
	case ModelError, ModelGone, Broken, WhaleBroken:
		if c.looks() {
			return // the whale may be well at work, and the trial says it itself
		}
		id = c.whale
	}
	c.e.health.report(f.Problem, id, f.Detail)
}

// failureOf puts an error of a call to dsh in the user's terms.
func failureOf(err error) Failure {
	var sick *WhaleError
	if errors.As(err, &sick) {
		return Failure{Problem: WhaleBroken, Detail: sick.Detail}
	}
	switch {
	case errors.Is(err, ErrNoModel):
		return Failure{Problem: ModelGone, Detail: err.Error()}
	case errors.Is(err, ErrNoPictures):
		return Failure{Problem: NoPictures, Detail: err.Error()}
	}
	return Failure{Problem: Broken, Detail: err.Error()}
}

// fail says in the conversation and in the health report that work was cut off
// by an error.
func (c *conversation) fail(f Failure) {
	c.report(f)
	c.notice(Notice{Kind: NoticeFailed, Problem: f.Problem, Detail: f.Detail}, "")
}

// used enters a step into the books, and puts an end to things when that is
// more than may be spent.
func (c *conversation) used(w Used) {
	c.billed = cmp.Or(w.Model, c.billed)
	err := c.book(spend.New{Input: w.Input, Cached: w.Cached, Output: w.Output}, w.Compaction)
	if w.Compaction {
		c.summed = true
	} else {
		if t := c.turn; t != nil {
			t.calling, t.heard, t.retry = false, 0, Retry{}
		}
		c.session.UsedTokens = w.Context
		c.check(c.e.whales.SetUsage(c.e.ctx, c.session.ID, w.Context, w.Window))
		c.filled(w.Context, w.Window)
	}
	c.within(err)
}

func (c *conversation) book(n spend.New, compaction bool) error {
	t := c.turn
	n.WhaleID, n.Kind, n.Model = c.whale, spend.KindTurn, c.billed
	if c.looks() {
		n.Kind = spend.KindTrial
	}
	switch {
	case !compaction && t != nil && t.hidden && c.round != nil && c.round.ask != nil:
		// Of the task that asked.
		n.TaskID, n.RunID = c.round.ask.task, c.round.ask.run
	case compaction || t != nil && t.hidden:
		n.Kind = spend.KindCompaction
	default:
		n.Attended = t != nil && t.attended && c.work == nil
	}
	if k := c.work; k != nil {
		n.TaskID, n.RunID = k.id, k.run
	}
	_, err := c.e.spending.Record(c.e.ctx, n, c.e.cfg.Location)
	c.check(err)
	return err
}

// leastCall is what goes into a model call at least: who the whale is, and the
// description of its tools.
const leastCall = 20_000

// guess enters a call of the model that dsh has no bill for. It counts for all
// there was in view, and what was heard of the answer, a token a character.
func (c *conversation) guess(heard int64, compaction bool) {
	c.book(spend.New{Input: max(c.session.UsedTokens, leastCall), Output: heard, Estimated: true}, compaction)
}

// cutOff is for the end of a call before its bill, if one was under way. p is
// why it failed, if it did.
func (c *conversation) cutOff(t *turn, p Problem) {
	calling, heard := t.calling, t.heard
	t.calling, t.heard = false, 0
	switch {
	case !calling:
	case p == SignedOut, p == OutOfCredit, p == RateLimited, p == ModelGone, p == Offline && heard == 0:
		// It was turned away, or never got there.
	default:
		c.guess(heard, false)
	}
}

// within puts an end to what goes on after a step that used up a limit, or
// that is not in the books, for which err is the reason. A turn the user is
// waiting for goes on. That dsh compacts in the middle of it counts as
// unwatched, but does not make the turn so.
func (c *conversation) within(err error) {
	t := c.turn
	if k := c.work; k != nil {
		// Without books there is no telling what it costs, so it stops too.
		switch {
		case err != nil:
			c.breakOffFor(Failure{Problem: Broken, Detail: err.Error()}, false)
		case !k.over():
			c.keepWithin()
		default: // it still says that it is done, and the card counts that too
			_, err := c.overLimit(c.e.ctx)
			c.check(err)
		}
		return
	}
	if t == nil || t.attended && !t.hidden || c.stopping != nil {
		return
	}
	left, limitErr := c.e.dayLeft(c.e.ctx)
	c.check(limitErr)
	if err != nil || limitErr != nil {
		c.halt(&stopping{silent: true})
		return
	}
	if !left {
		t.why = noAnswer{HandoffOverLimit, ""}
		c.halt(&stopping{silent: true})
		if !t.hidden {
			c.check(c.cutByTheDay())
			today, err := c.e.SpentToday(c.e.ctx)
			c.check(err)
			c.notice(Notice{Kind: NoticeOverLimit, Over: &today}, "")
			c.e.notices.tell(heads{day: true, Notification: Notification{Kind: NotifyOverLimit, About: []About{{Over: &today}}, WhaleID: c.whale}})
		}
	}
}

// cutByTheDay leaves a turn the limit of the day cut off for the whale to go on
// with once the user raises that limit, as what waits in its inbox does.
func (c *conversation) cutByTheDay() error {
	ctx, e := c.e.ctx, c.e
	err := e.store.write(ctx, func(tx *sql.Tx) error {
		news, err := newsIn(ctx, tx, c.whale, CutText, false)
		if err != nil {
			return err
		}
		return e.ring(ctx, tx, doorbell{Whale: c.whale, Kind: wakeCut, News: news}, fmt.Sprintf("wake-cut-%d", news))
	})
	if err == nil {
		e.kickInbox()
	}
	return err
}

// wentDown puts everything in order after dsh ended by itself.
func (c *conversation) wentDown() {
	defer c.publish()
	c.down = false
	t, awaited := c.turn, c.awaiting != ""
	at := cause{}
	if t != nil {
		at = t.cause
	} else if awaited && c.sending == nil && c.awaiting == c.sent.request {
		at = c.sent.cause
	}
	c.expireAsks()
	if c.compacting {
		c.guess(0, true)
	}
	if t != nil {
		c.cutOff(t, "")
		c.closeTurn(t, whale.StateStopped)
	}
	c.awaiting = ""
	c.wokeUp()
	c.letDrift()
	if c.work == nil && at.handoff != 0 {
		c.served(at.handoff, "", noAnswer{HandoffCutOff, ""})
	}
	c.showMemories()
	hidden := c.round != nil
	left := c.jobNames()
	clear(c.jobs)
	if c.work != nil {
		c.stopping = nil
		c.workDown(t != nil || awaited, left)
		return
	}
	if s := c.stopping; s != nil {
		// Whether its commands died with it nobody can tell.
		if t != nil {
			s.ended = append(s.ended, t)
		}
		s.left, s.returned = left, true
		c.endStop(s)
	} else if hidden {
		c.endRound(false)
	} else if t != nil || len(left) > 0 {
		c.cutShort = c.cutShort || t != nil
		c.notice(Notice{Kind: NoticeCutOff, Left: left}, "")
	}
	var unread []outgoing
	for _, u := range slices.Clone(c.unread) {
		// How a call under way comes back says what became of its message.
		if c.sending == nil || u.request != c.sending.request {
			unread = append(unread, c.forget(u.request).outgoing)
		}
	}
	c.lost(unread...)
	c.next()
}

func (c *conversation) jobNames() []string {
	var out []string
	for _, label := range c.jobs {
		out = append(out, label)
	}
	slices.Sort(out)
	return out
}

// guessLost is guess for the call that was writing m when the last run died.
// alone are the whales in whose chat it was a turn the user had not set off.
func (e *Engine) guessLost(ctx context.Context, m whale.Message, alone map[int64]bool) error {
	if m.Kind != whale.KindWhale {
		return nil // a tool was at work, and the call before it has its bill
	}
	n := spend.New{WhaleID: m.WhaleID, Kind: spend.KindTurn, Input: leastCall, Output: int64(utf8.RuneCountInString(m.Body)), Estimated: true}
	var in whale.Segment
	var err error
	if m.CardID == 0 {
		n.Attended = !alone[m.WhaleID]
		in, _, err = e.whales.CurrentSegment(ctx, m.WhaleID)
	} else {
		// The card may be that of a run, so it is the task that knows its card.
		var k task.Task
		if k, err = e.tasks.OnCard(ctx, m.CardID); err == nil {
			n.TaskID, n.RunID = k.ID, k.Run()
			if k.Origin.TrialID != 0 {
				n.Kind = spend.KindTrial
			}
			in, _, err = e.whales.TaskSegment(ctx, k.ID)
		}
	}
	if err != nil {
		return err
	}
	n.Input = max(n.Input, in.UsedTokens)
	_, err = e.spending.Record(ctx, n, e.cfg.Location)
	return err
}

// reconcile tells the user what the last run left unfinished, before anything
// else happens.
func (e *Engine) reconcile(ctx context.Context) error {
	cut, err := e.whales.Reconcile(ctx)
	if err != nil {
		return err
	}
	var booksDone bool
	if err := errors.Join(e.store.setting(ctx, settingBooksDone, &booksDone), e.store.set(ctx, settingBooksDone, false)); err != nil {
		return err
	}
	alone, err := e.store.takeAlone(ctx)
	if err != nil {
		return err
	}
	lapsed, err := e.approvals.Reconcile(ctx)
	if err != nil {
		return err
	}
	if err := e.store.reconcileTidy(ctx, e.now()); err != nil {
		return err
	}
	stopped := map[int64]int64{} // whale to its last message cut off
	for _, id := range cut.Stopped {
		m, err := e.whales.Message(ctx, id)
		if err != nil {
			return err
		}
		if !booksDone {
			if err := e.guessLost(ctx, m, alone); err != nil {
				return err
			}
		}
		if m.CardID == 0 {
			stopped[m.WhaleID] = id
		}
	}
	asks := map[int64][]int64{}
	for _, r := range lapsed {
		if r.TaskID == 0 {
			asks[r.WhaleID] = append(asks[r.WhaleID], r.ID)
		}
	}
	for _, c := range e.pod() {
		if id := stopped[c.whale]; id != 0 {
			c.notice(Notice{Kind: NoticeCutOff}, fmt.Sprintf("cut-off-%d", id))
			c.cutShort = true
		}
		if stopped[c.whale] == 0 {
			// Killed before the first word of an answer.
			last, err := e.whales.Before(ctx, c.whale, 0, 0, 1)
			if err != nil {
				return err
			}
			if len(last) == 1 && last[0].Kind == whale.KindUser && last[0].State == whale.StateSent {
				c.notice(Notice{Kind: NoticeCutOff}, fmt.Sprintf("cut-off-%d", last[0].ID))
				c.cutShort = true
			}
		}
		if ids := asks[c.whale]; len(ids) > 0 {
			c.notice(Notice{Kind: NoticeLapsed, Asks: ids}, fmt.Sprintf("lapsed-%d", ids[len(ids)-1]))
		}
		c.showMemories()
	}
	if err := e.reconcileTasks(ctx); err != nil {
		return err
	}
	if err := e.reconcileWakes(ctx); err != nil {
		return err
	}
	if err := e.reconcileTrials(ctx); err != nil {
		return err
	}
	if err := e.reconcileHandoffs(ctx); err != nil {
		return err
	}
	if err := e.reconcileCards(ctx); err != nil {
		return err
	}
	if err := e.handOverAgain(ctx); err != nil {
		return err
	}
	e.reconcileSkills()
	if err := e.reconcileStopped(ctx); err != nil {
		return err
	}
	if err := e.reconcileWays(ctx); err != nil {
		return err
	}
	if err := e.reconcileOffers(ctx); err != nil {
		return err
	}
	if err := e.reconcileRequests(ctx); err != nil {
		return err
	}
	return e.reconcileRoutines(ctx)
}
