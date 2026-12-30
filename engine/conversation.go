package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// who tells the sessions of a whale apart: its chat, or one of its long tasks.
type who struct {
	whale int64
	task  int64 // 0 for the chat
	look  bool  // it only looks, see trial.go
}

// conversation does everything to one whale's chat, or to one long task, on one
// goroutine. All fields below the actor belong to that goroutine.
//
// Nothing in it waits for dsh. A call runs beside it and its result is posted
// back, and every function that may have freed the way ends in next, which
// starts whatever comes next.
type conversation struct {
	*actor
	e     *Engine
	whale int64
	work  *work // nil for the chat
	kept  bool  // the keeper told it to wait
	// carding are the forwards with a card whose answer the whale is at: it
	// has read what they are about, and what it says at the end of the turn
	// goes on their cards.
	carding []int64

	pass     pass     // leave of the keeper, zero when at rest
	down     bool     // dsh went away under a call, wait for it to come up
	session  *session // nil until the first message, and between two sessions
	attached int      // the process (pass.gen) that has the session open
	shut     int      // the last one that would not

	permission Permission   // what the open session may do, see givePermission
	model      *ModelChoice // what it works with, nil when that is not known, see giveModel
	billed     string       // the model of its last bill
	lent       lease        // of the user's own mouse and keyboard, see mayPoint

	outbox   []outgoing
	calling  func()    // cancels the call under way, nil for none
	sending  *outgoing // the message in that call, if it is one
	sent     outgoing  // the last one that was to begin a turn
	unread   []*unread // on their way or with dsh, and not read by the whale
	awaiting string    // one of them whose turn is about to begin
	turn     *turn
	pointed  []string          // what the user was led to since they last said something, see pointTo
	waking   func()            // stops the wait for a turn dsh begins over the end of a command, nil for none
	jobs     map[string]string // background commands and what they are
	asks     map[int64]*ask    // pending ones by number
	asking   map[string]*aside // of a task, questions its whale has, by the ask of dsh
	// asides are questions of its long tasks the chat is to answer, the oldest
	// first. asideTimer stops the wait for the user to be done typing.
	asides     []*aside
	asideTimer func()
	sites      map[string]bool // of a task, see agreedTo
	stopping   *stopping
	quiet      bool // stopped, and the user has not spoken since
	alone      bool // the last turn was not set off by the user, as on record
	cutShort   bool // the last turn did not get to its end

	round      *round // tidying up, nobody sees it
	compacting bool
	renew      string // why the session is to be replaced, empty for not
	full       bool   // the session is to be compacted
	fullAt     int64  // not before this many tokens, after a compaction that did little
	compacted  bool   // no step since the last compaction
	summed     bool   // there is a bill for the compaction under way
	aftermath  bool   // dsh compacted by itself, which has to be made up for
	tidyFails  int
	errors     int // failed turns in a row

	residentLate bool   // dsh could not be given the resident text before this message
	outsideNews  bool   // so is what stands in front of this message: news, or files by their paths
	toldPersona  string // told in a message, as dsh has an older one
	toldDigest   string // the cards under the chat it was last told of, see DigestText
	ageTimer     func()
	toolsTimer   func()

	rung bool // something may wait in the inbox, see answerDoor
	// doorTimer stops the wait for the user to be done, see notBefore, and
	// presence is what the user is at.
	doorTimer func()
	presence  Door
	held      string // why what came in is held for the user, see engine_wake
	unseen    bool   // finished something the user has not looked at
	status    Status // as last published
}

// session is the dsh session of the main chat.
type session struct {
	whale.Segment
	persona string // fingerprint
	renewed bool
}

// outgoing is a message on its way to dsh: one of the user, or text of the
// application that asks the whale to go on.
type outgoing struct {
	request string
	message int64        // 0 for text
	text    string       // when message is 0
	files   []Attachment // with text
	// alone is for what gets a turn of its own instead of joining one, after
	// whatever the user has said.
	alone     bool
	unwatched bool   // it is not the user who set it off
	again     bool   // the user sends it once more, see Prompt.Again
	wake      bool   // to a long task that was woken: what for follows the text, see composeWork
	news      string // what the whale is to be told in any case, if it cannot go out
	cause     cause
	bell      bool // a turn for the inbox, see answerDoor
}

// unread is a message the whale has not read yet, as far as is known.
type unread struct {
	outgoing
	told func() // records what it was told along the way
	// adrift is for one that nobody is about to read. dsh may still have it and
	// take it up with the next message.
	adrift bool
}

// cause is what a turn goes back to, when that is not the user's last message.
type cause struct {
	message int64
	handoff int64 // the request of another whale it works on
	root    int64 // see handoffRow
	outside bool
}

func userMessage(id int64) outgoing {
	return outgoing{request: fmt.Sprintf("message-%d", id), message: id}
}

func newConversation(e *Engine, whaleID int64) *conversation {
	return &conversation{
		actor: newActor(), e: e, whale: whaleID, jobs: map[string]string{}, asks: map[int64]*ask{}, asking: map[string]*aside{},
		ageTimer: func() {}, status: Status{State: Idle},
	}
}

func (c *conversation) who() who {
	if c.work != nil {
		return who{whale: c.whale, task: c.work.id, look: c.looks()}
	}
	return who{whale: c.whale}
}

// event begins one about this conversation.
func (c *conversation) event(kind EventKind) Event {
	w := c.who()
	return Event{Kind: kind, WhaleID: w.whale, TaskID: w.task}
}

// load takes up what the last run left, before the goroutine starts.
func (c *conversation) load(ctx context.Context) error {
	seg, ok, err := c.e.whales.CurrentSegment(ctx, c.whale)
	if err != nil {
		return err
	}
	if ok {
		s := &session{Segment: seg}
		if s.persona, s.renewed, err = c.e.store.session(ctx, seg.ID); err != nil {
			return err
		}
		c.session = s
	}
	if _, ok, err := c.e.store.progress(ctx, c.whale); err != nil {
		return err
	} else if !ok {
		if err := c.e.addProgress(ctx, c.whale); err != nil {
			return err
		}
	}
	sums, err := c.e.whales.Summaries(ctx)
	if err != nil {
		return err
	}
	c.unseen = sums[c.whale].Unread > 0
	c.publish()
	return nil
}

// addProgress starts the records of a whale at the present, so that it is not
// told of changes older than itself.
func (e *Engine) addProgress(ctx context.Context, whaleID int64) error {
	last, err := e.memories.Cursor(ctx)
	if err != nil {
		return err
	}
	return e.store.addWhale(ctx, whaleID, last)
}

// atRest says that no turn runs and none is about to.
func (c *conversation) atRest() bool { return c.turn == nil && c.awaiting == "" }

// next starts whatever can be started now, and settles for being idle when
// there is nothing.
func (c *conversation) next() {
	defer c.publish()
	if c.work != nil && c.work.closed {
		return
	}
	if c.calling != nil || c.stopping != nil || c.round != nil || c.compacting || c.down {
		return
	}
	if c.opening() {
		return
	}
	resting := c.atRest()
	if resting && c.work == nil {
		c.answerDoor()
	}
	if resting {
		c.kept = false
		if c.work != nil {
			// A task has no session of its own to look after between turns, unless a
			// command it left running may have dsh begin one.
			if len(c.outbox) == 0 {
				if len(c.jobs) == 0 || !c.givePermission() && !c.giveModel() {
					c.rest()
				}
				return
			}
			if !c.keepWithin() || !c.atDesk() {
				return
			}
		} else if len(c.outbox) == 0 && len(c.asides) == 0 && c.session == nil {
			c.rest()
			return
		}
		p, v := c.e.keeper.enter(c.who())
		switch v {
		case refused:
			if c.work != nil {
				c.breakOff(task.Interrupted, Notice{Kind: NoticeFailed, Problem: c.e.keeper.why()}, false)
				return
			}
			c.withdraw()
			return
		case wait:
			c.kept = true
			return
		}
		c.pass = p
		if c.work == nil {
			c.checkSession()
		}
	} else if _, ok := c.pick(false); !ok {
		return
	}
	if c.session == nil || c.attached != c.pass.gen {
		if len(c.outbox) == 0 && len(c.asides) == 0 && c.shut == c.pass.gen {
			c.rest() // once is enough while nobody wants anything of it
			return
		}
		c.open()
		return
	}
	if resting && (c.givePermission() || c.giveModel()) {
		return
	}
	cause := ""
	var a *aside
	if resting && c.work == nil && c.waking == nil {
		// A question of a task comes before tidying up, which can wait, but
		// not before a new session.
		if cause = c.roundDue(); len(c.outbox) == 0 && cause != tidyRenew {
			if a = c.asideDue(); a != nil {
				cause = ""
			}
		}
	}
	if len(c.outbox) == 0 && cause == "" && a == nil {
		c.rest()
		return
	}
	if !c.toolsReady() {
		if resting {
			c.rest()
		}
		return
	}
	switch {
	case cause != "":
		c.startRound(cause)
	case c.giveResident():
	case a != nil:
		c.startAside(a)
	default:
		c.deliver()
	}
}

// rest tells the keeper that dsh may be restarted as far as this whale goes.
func (c *conversation) rest() {
	if len(c.jobs) == 0 && c.waking == nil {
		c.e.keeper.leave(c.who())
	}
}

// wakes is how long dsh may take to begin a turn over the end of a command.
const wakes = 2 * time.Second

// wake waits for the turn that dsh begins by itself when a command has ended,
// so that nothing gets in between.
func (c *conversation) wake() {
	c.wokeUp()
	c.waking = c.e.cfg.Clock.AfterFunc(wakes, func() {
		c.post(func() {
			if c.waking == nil {
				return
			}
			c.waking = nil
			if c.work != nil {
				c.workRested()
			}
			c.next()
		})
	})
}

// wokeUp ends that wait.
func (c *conversation) wokeUp() {
	if c.waking != nil {
		c.waking()
		c.waking = nil
	}
}

// cameUp follows every start of dsh, and the end of trying to.
func (c *conversation) cameUp() {
	c.down = false
	if k := c.work; k != nil && k.over() && c.attached != 0 && !c.e.keeper.isUp(c.attached) {
		// What was left of it went with the dsh before.
		clear(c.jobs)
		c.closeWork()
		return
	}
	c.next()
}

// gone is for a call that found no process. The keeper may not know yet, so
// asking it again right away would only find the same.
func (c *conversation) gone() { c.down = c.e.keeper.isUp(c.pass.gen) }

// harness makes one call to dsh beside this goroutine. then gets its result
// back here.
func (c *conversation) harness(limit time.Duration, call func(context.Context) error, then func(error)) {
	ctx, cancel := c.e.timeout(limit)
	c.calling = cancel
	c.e.spawn(func() {
		err := call(ctx)
		cancel()
		c.post(func() {
			c.calling = nil
			then(err)
			if c.stopping != nil && !c.stopping.asked {
				c.askStop()
			}
			c.next()
		})
	})
}

// open gets a session: the one there is back, or else a new one.
func (c *conversation) open() {
	h, dir, p := c.e.cfg.Harness, c.e.whaleDir(c.whale), c.pass
	if c.work != nil {
		dir = c.runDir()
	}
	if s := c.session; s != nil {
		c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) error {
			return h.ResumeSession(ctx, s.SessionID, p.preset.Name, dir)
		}, func(err error) {
			switch {
			case err == nil:
				c.attached, c.permission, c.model, c.billed = p.gen, p.preset.Permission, nil, ""
				c.register(s.SessionID, true)
			case errors.Is(err, ErrGone):
				c.gone()
			case errors.Is(err, ErrNoSession):
				// Nothing is lost with it: the next session is told what
				// matters from our own records.
				c.e.log(fmt.Errorf("engine: whale %d: resume: %w", c.whale, err))
				c.endSession(renewLost)
			default:
				c.notOpened(fmt.Errorf("resume: %w", err))
			}
		})
		return
	}
	var id string
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) (err error) {
		id, err = h.NewSession(ctx, p.preset.Name, dir)
		return err
	}, func(err error) {
		switch {
		case err == nil:
		case errors.Is(err, ErrGone):
			c.gone()
			return
		default:
			c.notOpened(fmt.Errorf("new session: %w", err))
			return
		}
		ctx := c.e.ctx
		seg, err := c.e.whales.OpenSegment(ctx, c.whale, c.who().task, id, 0)
		if err == nil {
			err = c.e.store.addSession(ctx, seg.ID, c.whale, c.e.fingerprint(p.preset))
		}
		if err != nil {
			c.broken(err)
			return
		}
		c.session = &session{Segment: seg, persona: c.e.fingerprint(p.preset), renewed: true}
		c.attached, c.permission, c.model, c.billed = p.gen, p.preset.Permission, &ModelChoice{}, ""
		c.register(id, false)
	})
}

// notOpened gives up on what waits for a session that dsh does not open, or does
// not give the permission or the model of its whale. Only after several times is
// the session to blame, and never when dsh does not run the whale at all or has
// no such model.
func (c *conversation) notOpened(err error) {
	c.e.log(fmt.Errorf("engine: whale %d: %w", c.whale, err))
	c.shut = c.pass.gen
	f := failureOf(err)
	if f.Problem != WhaleBroken && f.Problem != ModelGone && c.session != nil {
		if c.errors++; c.errors >= c.e.cfg.ErrorsBeforeNew {
			c.endSession(renewErrors)
			return
		}
	}
	switch {
	case c.work != nil:
		c.breakOffFor(f, false)
	case len(c.outbox) == 0:
		c.report(f)
	default:
		c.withdraw()
		c.fail(f)
	}
}

// register makes a session known to whoever routes signals and tool calls. One
// that was resumed counts as having read outside content until the user
// speaks, as we did not see what it did before.
func (c *conversation) register(id string, resumed bool) {
	l := live{who: c.who(), outside: resumed, afar: resumed}
	if k := c.work; k != nil {
		l.outside, l.afar, l.handoff = resumed || k.outside, resumed || k.outside, k.handoff
	} else {
		if m, err := c.lastUserMessage(whale.StateSent); err == nil {
			l.message = m.ID
		} else if !errors.Is(err, whale.ErrMessageNotFound) {
			c.check(err)
		}
		c.watchAge()
	}
	c.e.sessions.open(id, l)
	c.e.confirmSkills(c.whale)
}

// broken is for when our own database fails: what waits is given back to the
// user instead of being tried for ever.
func (c *conversation) broken(err error) {
	c.e.log(fmt.Errorf("engine: whale %d: %w", c.whale, err))
	if c.work != nil {
		c.breakOffFor(Failure{Problem: Broken, Detail: err.Error()}, false)
		return
	}
	c.withdraw()
}

// toolsAway gives the problems of this whale with our tools: one for each set
// that dsh has not connected to.
func (c *conversation) toolsAway() []Problem {
	var out []Problem
	connected := c.e.tools.Connected
	if c.looks() {
		connected = c.e.tools.LookConnected
	}
	for _, set := range tools.Sets {
		if !connected(c.whale, set) {
			out = append(out, without[set])
		}
	}
	return out
}

// toolsReady says whether dsh has all our tools for this whale. Without them it
// would chat on with no memory, or delete what should go to the Trash, and nobody
// would know. So nothing is sent until they are there.
func (c *conversation) toolsReady() bool {
	if len(c.toolsAway()) == 0 {
		c.noToolsTimer()
		return true
	}
	if len(c.outbox) > 0 && c.toolsTimer == nil {
		c.toolsTimer = c.e.cfg.Clock.AfterFunc(c.e.cfg.ToolsWait, func() {
			c.post(func() {
				c.toolsTimer = nil
				if away := c.toolsAway(); len(away) > 0 && len(c.outbox) > 0 {
					if c.looks() {
						c.breakOffFor(Failure{Problem: away[0]}, false)
						return
					}
					for _, p := range away {
						c.e.health.report(p, c.whale, "")
					}
					c.publish()
				}
			})
		})
	}
	return false
}

func (c *conversation) noToolsTimer() {
	if c.toolsTimer != nil {
		c.toolsTimer()
		c.toolsTimer = nil
	}
}

// giveResident hands dsh what the whale always has in front of it when that has
// changed. It reports whether that is under way.
func (c *conversation) giveResident() bool {
	w, err := c.e.whales.Whale(c.e.ctx, c.whale)
	var core memory.Core
	var all []whale.Whale
	if err == nil {
		core, err = c.e.memories.Core(c.e.ctx, c.whale)
	}
	if err == nil {
		all, err = c.e.whales.Whales(c.e.ctx, false)
	}
	if err != nil {
		c.broken(err)
		return true
	}
	text := ResidentText(w, all, core, c.e.cfg.Location)
	if c.work != nil {
		text = TaskResidentText(w, core, c.e.cfg.Location)
	}
	if c.residentLate || !c.e.keeper.takeResident(c.who().preset(), text) {
		return false
	}
	name := c.pass.preset.Name
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) error {
		return c.e.cfg.Harness.SetResident(ctx, name, text)
	}, func(err error) {
		if err != nil {
			// The change itself is told in front of the message as well, so
			// the chat need not wait. The next message tries again.
			c.residentLate = true
			c.e.keeper.forgetResident(name)
			c.e.log(fmt.Errorf("engine: whale %d: resident memories: %w", c.whale, err))
		}
	})
	return true
}

// givePermission hands dsh what the whale may do now, when the user has changed
// it since the session was opened. It reports whether that is under way, or came
// to nothing. No turn begins with an old one. It is called at rest, so a turn goes
// on as it began, and what waits for the user in it is left to them.
func (c *conversation) givePermission() bool {
	if c.session == nil || c.attached == 0 || c.attached != c.pass.gen || c.looks() {
		return false // whatever the user lets the whale do, a look is a look
	}
	w, err := c.e.whales.Whale(c.e.ctx, c.whale)
	switch {
	case err != nil && len(c.outbox) == 0:
		c.check(err)
		return false
	case err != nil:
		c.broken(err)
		return true
	case w.Permission == c.permission, len(c.outbox) == 0 && c.shut == c.pass.gen:
		return false // once is enough while nobody wants anything of it
	}
	id := c.session.SessionID
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) error {
		return c.e.cfg.Harness.SetPermission(ctx, id, w.Permission)
	}, func(err error) {
		switch {
		case err == nil:
			c.permission = w.Permission
		case c.stopping != nil: // it was called off
		case errors.Is(err, ErrGone):
			c.gone()
		case errors.Is(err, ErrNoSession):
			c.endSession(renewLost)
		default:
			c.notOpened(fmt.Errorf("permission: %w", err))
		}
	})
	return true
}

// giveModel does the same for the model. Nothing begins with another one than the
// user sees: when dsh does not have it, what waits is given back and the user is
// told. A look takes the model of its whale, so that it shows how that one works.
func (c *conversation) giveModel() bool {
	if c.session == nil || c.attached == 0 || c.attached != c.pass.gen {
		return false
	}
	want, err := c.e.modelOf(c.e.ctx, c.whale)
	switch {
	case err != nil && len(c.outbox) == 0:
		c.check(err)
		return false
	case err != nil:
		c.broken(err)
		return true
	case c.model != nil && *c.model == want, len(c.outbox) == 0 && c.shut == c.pass.gen:
		return false
	}
	id := c.session.SessionID
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) error {
		return c.e.cfg.Harness.SetModel(ctx, id, want)
	}, func(err error) {
		switch {
		case err == nil:
			c.model, c.billed = &want, want.ID
			c.e.health.clear(c.whale, ModelGone)
		case c.stopping != nil: // it was called off
		case errors.Is(err, ErrGone):
			c.gone()
		case errors.Is(err, ErrNoSession):
			c.endSession(renewLost)
		default:
			c.notOpened(fmt.Errorf("model: %w", err))
		}
	})
	return true
}

// pick chooses the next message of the outbox: what the user said comes first,
// and what gets a turn of its own only counts at rest.
func (c *conversation) pick(resting bool) (i int, ok bool) {
	i = slices.IndexFunc(c.outbox, func(o outgoing) bool { return !o.alone })
	if i < 0 {
		return 0, resting && len(c.outbox) > 0
	}
	return i, true
}

// deliver sends the next message of the outbox.
func (c *conversation) deliver() {
	i, ok := c.pick(c.atRest())
	if !ok {
		return
	}
	o := c.outbox[i]
	c.outbox = slices.Delete(slices.Clone(c.outbox), i, i+1)
	p, told, err := c.compose(o)
	if err != nil {
		c.broken(err)
		c.undelivered(o)
		return
	}
	p.Session, p.RequestID, p.Mode, p.Again = c.session.SessionID, o.request, Steer, o.again
	u := &unread{outgoing: o, told: told}
	c.forget(o.request)
	c.unread = append(c.unread, u)
	if c.atRest() {
		p.Mode, c.awaiting, c.sent = Queue, o.request, o
	} else if o.message != 0 {
		// From here on the user is in on it.
		if c.sent.unwatched = false; c.turn != nil {
			c.turn.attended = true
			c.noteAlone(c.turn)
		}
	}
	c.sending, c.quiet, c.residentLate = &o, false, false
	c.e.sessions.send(p.Session, o.request, coming{
		message: o.message, outside: len(p.Attachments) > 0 || c.outsideNews || o.cause.outside || c.e.calls(p.Text), cause: o.cause, unwatched: o.unwatched, woke: o.bell,
	})
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) error {
		return c.e.cfg.Harness.Send(ctx, p)
	}, func(err error) {
		c.sending = nil
		if !slices.Contains(c.unread, u) {
			return // it was read or dropped before the call came back
		}
		if err != nil {
			c.forget(o.request)
			if c.awaiting == o.request {
				c.awaiting = ""
			}
			switch {
			case c.stopping != nil:
				if c.work == nil {
					c.undelivered(o)
				}
			case errors.Is(err, ErrGoneMidway):
				c.gone()
				c.lost(o)
			case errors.Is(err, ErrGone):
				c.gone()
				c.outbox = append([]outgoing{o}, c.outbox...)
			case errors.Is(err, ErrNoSession):
				c.endSession(renewLost)
				c.outbox = append([]outgoing{o}, c.outbox...)
			case c.work != nil:
				c.e.log(fmt.Errorf("engine: task %d: send: %w", c.work.id, err))
				c.breakOffFor(failureOf(err), true)
			default:
				// Should dsh have it all the same, messageRead will say so.
				c.e.log(fmt.Errorf("engine: whale %d: send: %w", c.whale, err))
				c.undelivered(o)
				if f := failureOf(err); f.Problem == WhaleBroken || f.Problem == NoPictures {
					c.fail(f)
				}
			}
			return
		}
		if o.message != 0 {
			c.sendState(o.message, whale.StateSent)
		}
		if u.adrift && c.work == nil {
			// dsh said yes and then fell over, see wentDown.
			c.forget(o.request)
			if o.cause.handoff != 0 {
				c.served(o.cause.handoff, "", noAnswer{HandoffCutOff, ""})
			}
			c.lost(o)
		}
		c.expect()
	})
}

// lost is for messages the whale had not read when dsh went. Whether dsh said
// yes to them makes no difference: it does so before they are safe on disk, and
// what it took in its last moments is gone without a trace. What did reach the
// disk comes up with the next message, see messageRead.
//
// They are not sent again by themselves. dsh says yes to a message it still has
// and does nothing, and the user would wait for ever.
func (c *conversation) lost(all ...outgoing) {
	if len(all) == 0 {
		return
	}
	if c.work != nil {
		c.breakOff(task.Interrupted, Notice{Kind: NoticeCutOff}, false)
		return
	}
	said, own := false, false
	for _, o := range all {
		c.undelivered(o)
		said = said || o.message != 0
		own = own || o.message == 0 && o.news == "" && o.cause.handoff == 0 && !o.bell
	}
	if own {
		c.cutShort = true
		c.notice(Notice{Kind: NoticeCutOff}, "")
	}
	if said {
		c.notice(Notice{Kind: NoticeUnsure}, "")
	}
}

// opening says that a turn is about to begin, or has begun and the whale has
// not read what it is about. What is told in front of a message has to be on
// record before the next one is written.
func (c *conversation) opening() bool {
	return c.awaiting != "" || slices.ContainsFunc(c.unread, func(u *unread) bool { return !u.adrift && u.request == c.sent.request })
}

// expect counts on dsh to begin a turn for a message that is left when none is
// under way: one that a failed turn did not get to, or that came too late.
func (c *conversation) expect() {
	if c.turn != nil || c.awaiting != "" || c.stopping != nil {
		return
	}
	if i := slices.IndexFunc(c.unread, func(u *unread) bool { return !u.adrift && (c.sending == nil || u.request != c.sending.request) }); i >= 0 {
		c.awaiting, c.sent = c.unread[i].request, c.unread[i].outgoing
	}
}

// forget takes a message off the unread ones and gives it, or nil.
func (c *conversation) forget(request string) *unread {
	i := slices.IndexFunc(c.unread, func(u *unread) bool { return u.request == request })
	if i < 0 {
		return nil
	}
	u := c.unread[i]
	c.unread = slices.Delete(slices.Clone(c.unread), i, i+1)
	return u
}

// messageRead notes that the whale has a message in front of it.
func (c *conversation) messageRead(request string) {
	if t := c.turn; t != nil {
		t.calling = true
		if t.final && request != t.request {
			// What it says from here on is about this message.
			t.answer = cmp.Or(t.answer, t.said)
		}
	}
	if u := c.forget(request); u != nil {
		u.told()
		c.cardRead(u.outgoing)
	}
	if id := handoffOf(request); id != 0 {
		c.check(c.e.store.readHandoff(c.e.ctx, id))
	}
	if id := messageOf(request); id != 0 {
		// It got through, whatever was thought of it before.
		c.outbox = slices.DeleteFunc(c.outbox, func(o outgoing) bool { return o.message == id })
		m, err := c.e.whales.Message(c.e.ctx, id)
		if err != nil {
			c.check(err)
			return
		}
		if m.State == whale.StateFailed {
			c.check(c.e.whales.SetSendState(c.e.ctx, id, whale.StateSending))
		}
		if m.State != whale.StateSent {
			c.sendState(id, whale.StateSent)
		}
	}
	c.next()
}

// messageDropped gives back what the whale will not read. The user can send it
// again.
func (c *conversation) messageDropped(w MessageDropped) {
	if c.awaiting == w.RequestID {
		c.awaiting = ""
	}
	u := c.forget(w.RequestID)
	switch {
	case u != nil:
		c.undelivered(u.outgoing)
	case messageOf(w.RequestID) != 0:
		c.undelivered(userMessage(messageOf(w.RequestID))) // of an earlier process
	}
	if c.stopping != nil {
		c.settleStop()
		return
	}
	if c.round != nil && c.round.request == w.RequestID {
		c.endRound(false)
	} else if u != nil {
		c.e.log(fmt.Errorf("engine: whale %d: %s was not read: %s", c.whale, w.RequestID, w.Detail))
		if c.work != nil {
			c.breakOffFor(Failure{Problem: Broken, Detail: w.Detail}, false)
		} else if u.message == 0 && u.news == "" && u.cause.handoff == 0 && !u.bell {
			c.cutShort = true
			c.notice(Notice{Kind: NoticeCutOff}, "")
		}
	}
	c.expect()
	c.next()
}

// messageOf is the message of the user behind a request, or 0.
func messageOf(request string) int64 {
	var id int64
	if _, err := fmt.Sscanf(request, "message-%d", &id); err != nil {
		return 0
	}
	return id
}

// compose writes what goes to dsh for a message. told records what it was told
// along the way, once dsh has it.
func (c *conversation) compose(o outgoing) (p Prompt, told func(), err error) {
	if c.work != nil {
		return c.composeWork(o)
	}
	ctx := c.e.ctx
	before, _, err := c.e.store.progress(ctx, c.whale)
	if err != nil {
		return p, nil, err
	}
	n := Note{WhaleID: c.whale, Now: c.e.now()}
	p.Text = o.text
	c.outsideNews = false
	if len(o.files) > 0 {
		p.Attachments, n.Pointed, n.Looking = byPath(o.files, filepath.Join(c.e.whaleDir(c.whale), InboxDir))
		c.outsideNews = len(n.Pointed) > 0 || len(n.Looking) > 0
	}
	if o.message != 0 {
		m, err := c.e.whales.Message(ctx, o.message)
		if err != nil {
			return p, nil, err
		}
		p.Text = m.Body
		p.Attachments, n.Pointed, n.Looking = byPath(m.Attachments, filepath.Join(c.e.whaleDir(c.whale), InboxDir))
		d, err := userDataOf(m)
		if err != nil {
			return p, nil, err
		}
		n.Spots, n.Keeps = d.Spots, d.Keeps
		if d.NewGoal {
			p.Text = NewGoalText(m.Body)
		}
		if d.Card != 0 {
			h, err := c.e.store.handoff(ctx, d.Card)
			if err != nil {
				return p, nil, err
			}
			p.Text = CardReplyText(h.From.Name, m.Body)
		}
		p.Attachments = append(p.Attachments, cropsOf(n.Spots)...)
		c.outsideNews = len(n.Pointed) > 0 || len(n.Looking) > 0 || slices.ContainsFunc(n.Spots, func(s Spot) bool { return s.Path != "" })
		n.Correction = m.Replaces != 0
	}
	all, last, err := c.e.memories.ChangesSince(ctx, c.whale, before.told)
	if err != nil {
		return p, nil, err
	}
	for _, ch := range all {
		// What it changed itself in this conversation it knows.
		if ch.By != c.whale || ch.Task != 0 {
			n.Changes = append(n.Changes, ch)
		}
	}
	news, err := c.e.store.news(ctx, c.whale)
	if err != nil {
		return p, nil, err
	}
	var heard int64
	for _, x := range news {
		n.News = append(n.News, x.text)
		c.outsideNews = c.outsideNews || x.outside
		heard = x.id
	}
	s := c.session
	n.Renewed = s.renewed
	if n.Renewed {
		if n.Handoff, n.HandoffAt, err = c.e.whales.LastHandoff(ctx, c.whale); err != nil {
			return p, nil, err
		}
		recent, err := c.e.whales.RecentVerbatim(ctx, c.whale, c.e.cfg.RecentChars)
		if err != nil {
			return p, nil, err
		}
		for _, m := range recent {
			spots, err := spotsOf(m)
			if err != nil {
				return p, nil, err
			}
			n.Recent = append(n.Recent, Said{MessageID: m.ID, FromUser: m.Kind == whale.KindUser, At: m.CreatedAt, Text: m.Body, Spots: spots})
		}
		if n.Open, err = c.e.openItems(ctx, c.whale); err != nil {
			return p, nil, err
		}
	}
	w, err := c.e.whales.Whale(ctx, c.whale)
	if err != nil {
		return p, nil, err
	}
	// The setup with the new persona is waiting for the other whales.
	persona := PersonaText(w.Primary)
	if persona != c.pass.preset.Persona && persona != c.toldPersona {
		n.Persona = persona
	}
	if c.residentLate {
		n.You = ChatYouText(w)
	}
	if w.Primary {
		cards, err := c.e.Digest(ctx)
		if err != nil {
			return p, nil, err
		}
		text := ""
		if len(cards) > 0 || c.toldDigest != "" { // nothing to say of none, unless some were told of
			text = DigestText(cards)
		}
		if text != c.toldDigest || n.Renewed && len(cards) > 0 {
			n.Digest = text
		}
	}
	p.Text = NoteText(n, c.e.cfg.Location) + p.Text
	return p, func() {
		if heard != 0 {
			c.check(c.e.store.dropNews(c.e.ctx, c.whale, heard))
			c.check(c.e.store.joinWakes(c.e.ctx, c.whale, c.e.now()))
			c.reheld()
		}
		if last != before.told {
			c.check(c.e.store.setTold(c.e.ctx, c.whale, last))
		}
		if n.Renewed && c.session == s {
			s.renewed = false
			c.check(c.e.store.setRenewed(c.e.ctx, s.ID, false))
		}
		if n.Persona != "" {
			c.toldPersona = n.Persona
		}
		if n.Digest != "" {
			c.toldDigest = n.Digest
		}
	}, nil
}

// UploadLimit is how large a file may be, in bytes, to be read and handed to
// dsh. The whale is told where a larger one is.
const UploadLimit = 20 << 20

// FolderMIME is the type of an attachment that is a folder. It stays where it
// is, and the whale is told of it.
const FolderMIME = "inode/directory"

// InboxDir is the folder of a whale in which copies of the files that the user
// attaches lie.
const InboxDir = "inbox"

// byPath tells what is uploaded from what the whale is told the path of. A file
// that was not copied into inbox is one the user is looking at: the whale is told
// where it is, and gets to see it too if it is a picture.
func byPath(all []Attachment, inbox string) (upload, pointed, looking []Attachment) {
	for _, a := range all {
		small := a.Size <= UploadLimit
		switch {
		case a.MIME == FolderMIME:
			pointed = append(pointed, a)
		case filepath.Dir(a.Path) != inbox:
			looking = append(looking, a)
			if small && strings.HasPrefix(a.MIME, "image/") {
				upload = append(upload, a)
			}
		case small:
			upload = append(upload, a)
		default:
			pointed = append(pointed, a)
		}
	}
	return upload, pointed, looking
}

// openItems reads what a whale has unfinished from the records.
func (e *Engine) openItems(ctx context.Context, whaleID int64) ([]OpenItem, error) {
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return nil, err
	}
	var out []OpenItem
	tasks, err := e.tasks.ByWhale(ctx, whaleID, task.Running, task.AwaitingApproval, task.AwaitingAnswer)
	if err != nil {
		return nil, err
	}
	for _, k := range tasks {
		out = append(out, OpenItem{Kind: fmt.Sprintf("your long task #%d", k.ID), Text: k.Title})
	}
	asked, err := e.store.handoffs(ctx, `WHERE from_whale = ? AND status = ? ORDER BY id`, whaleID, HandoffOpen)
	if err != nil {
		return nil, err
	}
	for _, h := range asked {
		if h.Forward {
			continue // no reply comes of it
		}
		out = append(out, OpenItem{Kind: "a reply from whale " + h.To.Name, Text: h.Text})
	}
	// A card that lapsed with dsh stays on the screen and can be approved. That
	// of a task only once the task was left, see Approve.
	lapsed, err := e.approvals.Lapsed(ctx, whaleID)
	if err != nil {
		return nil, err
	}
	left, err := e.tasks.ByWhale(ctx, whaleID, task.Interrupted)
	if err != nil {
		return nil, err
	}
	for _, r := range lapsed {
		if r.TaskID == 0 || slices.ContainsFunc(left, func(k task.Task) bool { return k.ID == r.TaskID }) {
			all = append(all, r)
		}
	}
	for _, r := range all {
		if r.WhaleID != whaleID {
			continue
		}
		a, err := viewAsk(r)
		if err != nil {
			return nil, err
		}
		o := OpenItem{Kind: "the user's approval", Text: AskText(a)}
		if a.Kind == askQuestion {
			o.Kind = "the user's answer"
		}
		if a.TaskID != 0 {
			o.Kind += fmt.Sprintf(" for your long task #%d", a.TaskID)
		}
		if a.Status == approval.Expired {
			o.Kind += ", on a card that lapsed and that they can still approve"
		}
		out = append(out, o)
	}
	return out, nil
}

// withdraw gives up on everything that has not been sent.
func (c *conversation) withdraw() {
	all := c.outbox
	c.outbox = nil
	for _, o := range all {
		c.undelivered(o)
	}
}

func (c *conversation) undelivered(o outgoing) {
	c.cardLost(o, noAnswer{HandoffUndelivered, ""})
	if id := handoffOf(o.request); id != 0 {
		if h, err := c.e.store.handoff(c.e.ctx, id); err != nil {
			c.check(err)
		} else if h.unread {
			c.e.notHanded(h)
		}
	}
	switch {
	case o.bell:
		c.wakeLost()
	case o.message != 0:
		c.sendState(o.message, whale.StateFailed)
	case o.news != "":
		c.check(c.e.store.addNews(c.e.ctx, c.whale, o.news, true))
		if o.cause.handoff != 0 {
			c.settleRequest(o.cause.handoff)
		}
	case o.cause.handoff != 0 && c.work == nil:
		c.e.failHandoff(o.cause.handoff, noAnswer{HandoffUndelivered, ""})
	}
}

func (c *conversation) sendState(id int64, s whale.State) {
	if m, err := c.e.whales.Message(c.e.ctx, id); err == nil && m.State == s {
		return
	}
	c.check(c.e.whales.SetSendState(c.e.ctx, id, s))
	c.changed(id)
}

// check logs an error of our own database. The records are then behind what
// happened, which the next start puts right.
func (c *conversation) check(err error) {
	if err != nil {
		c.e.log(fmt.Errorf("engine: whale %d: %w", c.whale, err))
	}
}

// add puts a line into the conversation and tells the interface.
func (c *conversation) add(n whale.NewMessage) (int64, bool) {
	m, err := c.e.whales.Append(c.e.ctx, c.here(n))
	if err != nil {
		c.check(err)
		return 0, false
	}
	c.added(m)
	return m.ID, true
}

// here places a line where the conversation is: its whale, its segment, and the
// card of the work it is doing.
func (c *conversation) here(n whale.NewMessage) whale.NewMessage {
	n.WhaleID = c.whale
	if c.session != nil {
		n.SegmentID = c.session.ID
	}
	if c.work != nil {
		n.CardID = c.work.card
	}
	return n
}

// added tells the interface of a line that was put into the conversation.
func (c *conversation) added(m whale.Message) {
	if m.Kind == whale.KindApproval || m.Kind == whale.KindQuestion {
		// Before it is told of: whoever hears it asks Waiting where the card is.
		c.e.cards.Store(m.Ref, m.ID)
	}
	c.emitMessage(MessageAdded, m)
}

func (c *conversation) changed(id int64) {
	m, err := c.e.whales.Message(c.e.ctx, id)
	if err != nil {
		c.check(err)
		return
	}
	c.emitMessage(MessageChanged, m)
}

func (c *conversation) emitMessage(kind EventKind, m whale.Message) {
	v, err := c.e.view(c.e.ctx, m)
	if err != nil {
		c.check(err)
		return
	}
	out := c.event(kind)
	out.MessageID, out.Message = v.ID, &v
	if m.CardID == 0 {
		out.TaskID = 0 // it is the card of the task, which is in the chat
	}
	c.e.events.emit(out)
}

// notice puts a line of the application into the conversation. key, when not
// empty, keeps it to one.
func (c *conversation) notice(n Notice, key string) {
	c.add(noticeLine(n, key))
}

// noticeLine is the message of a line of the application.
func noticeLine(n Notice, key string) whale.NewMessage {
	data, err := json.Marshal(n)
	if err != nil {
		panic(err) // only strings and numbers
	}
	return whale.NewMessage{Kind: whale.KindSystem, Body: string(n.Kind), Data: data, ClientKey: key}
}

// Outgoing is what the user sends.
type Outgoing struct {
	// Key is made by the interface for each message. The same one again adds
	// nothing.
	Key         string
	Text        string
	Attachments []Attachment
	// Spots are the places the user points at. They are looked up as the
	// message is sent, and one that is no longer there refuses it with a
	// SpotsError. Rewrite keeps those of the message it rewrites, as they were,
	// in front of these.
	Spots []Spot
	// NewGoal says that the user wrote it for a new goal of its own, which only
	// the main whale opens: its card is there at once, with nothing on it yet,
	// and what the whale proposes fills it in. ErrNewGoalNotHere to another.
	NewGoal bool
	// keeps is for KeepWay. Rewrite keeps it.
	keeps int64
	// card is for ReplyOnCard.
	card int64
}

var (
	// ErrNoKey refuses a message that could not be told from its repetition.
	ErrNoKey = errors.New("engine: a message needs a key")
	ErrEmpty = errors.New("engine: nothing to send")
	// ErrNotLast refuses to rewrite anything but the user's last message.
	ErrNotLast = errors.New("engine: only the last message can be rewritten")
	// ErrNewGoalNotHere refuses a message for a new goal to any whale but the
	// main one.
	ErrNewGoalNotHere = errors.New("engine: new goals are opened by the main whale")
)

func (o Outgoing) check() error {
	switch {
	case o.Key == "":
		return ErrNoKey
	case strings.TrimSpace(o.Text) == "" && len(o.Attachments) == 0:
		return ErrEmpty
	}
	return nil
}

// Send stores a message as being sent and returns it. Delivery goes on behind
// and shows in its state. While the whale is at work the message joins what it
// is doing.
func (e *Engine) Send(ctx context.Context, whaleID int64, o Outgoing) (Message, error) {
	c, err := e.conversation(whaleID)
	if err != nil {
		return Message{}, err
	}
	return c.send(ctx, o, 0)
}

func (c *conversation) send(ctx context.Context, o Outgoing, amends int64) (Message, error) {
	if err := o.check(); err != nil {
		return Message{}, err
	}
	e := c.e
	spots, err := e.spotsNow(c.whale, o.Spots)
	if err != nil {
		return Message{}, err
	}
	var out Message
	err = c.call(ctx, func() error {
		if o.NewGoal {
			w, err := e.whales.Whale(e.ctx, c.whale)
			if err != nil {
				return err
			}
			if !w.Primary {
				return ErrNewGoalNotHere
			}
		}
		n := whale.NewMessage{WhaleID: c.whale, Kind: whale.KindUser, State: whale.StateSending, Body: o.Text, Data: userData{spots, o.keeps, o.card, o.NewGoal}.raw(), ClientKey: o.Key, Attachments: o.Attachments}
		if amends != 0 {
			last, err := c.lastUserMessage("")
			if err != nil {
				return err
			}
			if last.ClientKey != o.Key && last.ID != amends {
				return ErrNotLast
			}
			old, err := userDataOf(last)
			if err != nil {
				return err
			}
			old.Spots = append(old.Spots, spots...)
			n.Replaces, n.Data = amends, old.raw()
			if last.ClientKey != o.Key {
				c.stop()
			}
		}
		// Before the message, so that none lies with a whale nobody sees.
		if err := e.back(e.ctx, c.whale); err != nil {
			return err
		}
		// A key that is known gives the message there is. Whether it is new
		// shows in its number: they only grow.
		before, err := e.whales.Before(e.ctx, c.whale, 0, 0, 1)
		if err != nil {
			return err
		}
		m, err := e.whales.Append(e.ctx, n)
		if err != nil {
			return err
		}
		if out, err = e.view(e.ctx, m); err != nil {
			return err
		}
		if len(before) > 0 && m.ID <= before[0].ID {
			return nil
		}
		c.unseen, c.pointed = false, nil
		c.emitMessage(MessageAdded, m)
		if o.NewGoal && amends == 0 {
			if err := c.draftGoal(o.Text); err != nil {
				return err
			}
		}
		if o.card != 0 {
			c.cardAsked(o.card, m.ID)
		}
		// The user answered: the cards of where it is stuck have done their part.
		if err := c.userSpoke(); err != nil {
			return err
		}
		c.outbox = append(c.outbox, userMessage(m.ID))
		c.post(c.next)
		return nil
	})
	return out, err
}

// lastUserMessage gives the last one in a state, or in any for none.
func (c *conversation) lastUserMessage(state whale.State) (whale.Message, error) {
	before := int64(0)
	for {
		ms, err := c.e.whales.Before(c.e.ctx, c.whale, 0, before, 50)
		if err != nil {
			return whale.Message{}, err
		}
		if len(ms) == 0 {
			return whale.Message{}, whale.ErrMessageNotFound
		}
		for i := len(ms) - 1; i >= 0; i-- {
			if ms[i].Kind == whale.KindUser && (state == "" || ms[i].State == state) {
				return ms[i], nil
			}
		}
		before = ms[0].ID
	}
}

// Retry sends a message again that did not get through. One said on a
// task's page goes to that task.
func (e *Engine) Retry(ctx context.Context, messageID int64) error {
	m, err := e.whales.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if m.CardID != 0 {
		return e.retryTask(ctx, m)
	}
	c, err := e.conversation(m.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		if err := e.back(e.ctx, c.whale); err != nil {
			return err
		}
		if err := e.whales.SetSendState(e.ctx, messageID, whale.StateSending); err != nil {
			return err
		}
		c.changed(messageID)
		o := userMessage(messageID)
		o.again = true
		c.outbox = append(c.outbox, o)
		c.post(c.next)
		return nil
	})
}

// Rewrite sends the user's last message again in other words. What the whale
// was doing for the old one is stopped first. dsh cannot take a message back,
// so the whale is told that the new one counts, and both stay in the record.
// Message.Amends lets the interface fold the old one away.
func (e *Engine) Rewrite(ctx context.Context, messageID int64, o Outgoing) (Message, error) {
	m, err := e.whales.Message(ctx, messageID)
	if err != nil {
		return Message{}, err
	}
	if m.Kind != whale.KindUser {
		return Message{}, ErrNotLast
	}
	c, err := e.conversation(m.WhaleID)
	if err != nil {
		return Message{}, err
	}
	return c.send(ctx, o, messageID)
}

// pickUp goes on after a problem the user says is solved.
func (c *conversation) pickUp(p Problem) {
	defer c.next()
	if !c.cutShort || p == NoMemory || p == NoKit || p == NoWebSearch || p == SkillMissing || p == ConnectorMissing || p == InboxStuck || p == WakeStuck {
		return
	}
	c.cutShort = false
	c.outbox = append(c.outbox, outgoing{request: fmt.Sprintf("%s%d", continuePrefix, c.e.now().UnixNano()), text: ContinueText})
}
