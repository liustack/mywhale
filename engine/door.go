package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// How the chat of a whale answers its inbox, see inbox.go. When the whale is at
// rest and something is waiting, a turn begins for all that waits, unless the
// user is in the middle of something with it, or a limit is reached. What it
// learns is the news it is told in front of the turn, as with any message.

// wakePrefix begins the request of a turn the app began for the inbox.
const wakePrefix = "wake-"

// MaxWakes is how many turns a whale begins by itself after the user last spoke.
// It is the number of requests one message of the user may lead to.
const MaxWakes = maxRound

// wakesKept is how long what was done in the inbox stays on record.
const wakesKept = 30 * 24 * time.Hour

type (
	// Quiet is why a whale that was woken told the user nothing.
	Quiet = tools.Quiet
	// Quieted is when it did, of a round of a task.
	Quieted struct {
		At  time.Time
		Why Quiet
		// Said is what it wrote in the turn after it chose to keep quiet.
		Said string
	}
)

// The reasons there are.
const (
	QuietNothingToAdd = tools.QuietNothingToAdd
	QuietAlreadyTold  = tools.QuietAlreadyTold
	QuietAskedTo      = tools.QuietAskedTo
	QuietHolding      = tools.QuietHolding
)

// Door is why what came in for a whale has not begun a turn yet. It is empty
// when nothing waits, and when the turn begins now.
type Door string

const (
	DoorBusy    Door = "busy"    // it is at a turn, or something of the user is to go out first
	DoorCard    Door = "card"    // its turn waits for the user to approve or answer
	DoorTyping  Door = "typing"  // the user types to it: until they stop, typingAtMost at most
	DoorSpoke   Door = "spoke"   // the user said something to it a moment ago
	DoorHarness Door = "harness" // dsh is not there, or comes up again
	DoorUpdate  Door = "update"  // nothing begins, see Engine.Hold
	DoorTidying Door = "tidying" // it puts its memories in order, or compacts
	// The rest is held until the user says something to it. DoorDay goes on by
	// itself as well once the limit of the day is raised.
	DoorDay     Door = "day"
	DoorTurns   Door = "turns"   // it went on by itself MaxWakes times
	DoorStopped Door = "stopped" // the user stopped it
)

// heldDoors are how what is held stands, by engine_wake.held.
var heldDoors = map[string]Door{heldDay: DoorDay, heldTurns: DoorTurns, heldStopped: DoorStopped}

// door says why what came in has not begun a turn yet. Each of these ends by
// itself or waits for the user. With something waiting and none of them, the
// door is stuck, and that is the fault of the app, see watchInbox.
func (c *conversation) door() Door {
	switch {
	case c.work != nil:
		return ""
	case c.held != "":
		return heldDoors[c.held]
	case !c.rung:
		return ""
	case len(c.asks) > 0:
		return DoorCard
	case c.round != nil || c.compacting:
		return DoorTidying
	case c.down:
		return DoorHarness
	case c.kept:
		if c.e.keeper.waitsFor(c.who()).For == WaitUpdate {
			return DoorUpdate
		}
		return DoorHarness
	case c.turn != nil, c.awaiting != "", c.calling != nil, c.stopping != nil, c.sending != nil, len(c.outbox) > 0, c.waking != nil:
		return DoorBusy
	case c.doorTimer != nil:
		return c.presence
	}
	return ""
}

// rang notes that something waits in the inbox. What was held may have been
// let go.
func (c *conversation) rang() {
	c.rung = true
	c.reheld()
	c.next()
}

// reheld reads what of the whale is held, after it may have changed.
func (c *conversation) reheld() {
	why, err := c.e.store.heldFor(c.e.ctx, c.whale)
	if err != nil {
		c.check(err)
		return
	}
	c.held = why
}

// answerDoor begins a turn for what waits in the inbox, if it may begin now. It
// is called at rest, with nothing to send.
func (c *conversation) answerDoor() {
	if !c.rung || c.work != nil || c.waking != nil || len(c.outbox) > 0 || !c.atRest() {
		return
	}
	ctx := c.e.ctx
	if err := c.e.store.joinWakes(ctx, c.whale, c.e.now()); err != nil {
		c.check(err)
		return
	}
	rows, err := c.e.store.wakes(ctx, `WHERE whale_id = ? AND status = ? ORDER BY id`, c.whale, wakeWaiting)
	if err != nil {
		c.check(err)
		return
	}
	if len(rows) == 0 {
		c.rung = false
		return
	}
	if c.quiet {
		// It was stopped: only the user sets it going again.
		c.hold(rows, heldStopped)
		return
	}
	left, err := c.e.dayLeft(ctx)
	if err != nil {
		c.check(err)
		return
	}
	if !left {
		c.hold(rows, heldDay)
		today, err := c.e.SpentToday(ctx)
		c.check(err)
		c.notice(Notice{Kind: NoticeWakeHeld, Over: &today}, fmt.Sprintf("wake-held-%d", rows[len(rows)-1].id))
		c.e.notices.tell(heads{day: true, Notification: Notification{Kind: NotifyOverLimit, About: []About{{Over: &today}}, WhaleID: c.whale}})
		return
	}
	n, err := c.wakesSinceTheUser()
	if err != nil {
		c.check(err)
		return
	}
	if n >= MaxWakes {
		c.hold(rows, heldTurns)
		c.notice(Notice{Kind: NoticeWakeHeld, Woken: n}, fmt.Sprintf("wake-held-%d", rows[len(rows)-1].id))
		return
	}
	at, why, err := c.notBefore(rows[0].at)
	if err != nil {
		c.check(err)
		return
	}
	if at.After(c.e.now()) {
		c.doorAt(at, why)
		return
	}
	cards, err := c.e.awaitingUser(ctx, c.whale)
	if err != nil {
		c.check(err)
		return
	}
	if err := c.e.store.moveWakes(ctx, rows, wakeStarted, c.e.now()); err != nil {
		c.check(err)
		return
	}
	c.rung = false
	c.stopDoorTimer()
	c.outbox = append(c.outbox, outgoing{
		request: fmt.Sprintf("%s%d", wakePrefix, rows[len(rows)-1].id), text: DoorText(cards), alone: true, unwatched: true, bell: true,
	})
}

// wakesSinceTheUser counts the turns the whale began by itself since the user
// last said something to it.
func (c *conversation) wakesSinceTheUser() (int, error) {
	since := int64(0)
	m, err := c.lastUserMessage("")
	switch {
	case err == nil:
		since = m.CreatedAt.UnixMilli()
	case !errors.Is(err, whale.ErrMessageNotFound):
		return 0, err
	}
	var n int
	err = c.e.store.d.QueryRowContext(c.e.ctx, `SELECT count(DISTINCT started_at) FROM engine_wake WHERE whale_id = ? AND started_at > ?`, c.whale, since).Scan(&n)
	return n, err
}

// awaitingUser counts what of a whale waits for the user to decide.
func (e *Engine) awaitingUser(ctx context.Context, whaleID int64) (int, error) {
	asks, err := e.approvals.Pending(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range asks {
		if r.WhaleID == whaleID && r.Later.IsZero() {
			n++
		}
	}
	halted, err := e.tasks.ByWhale(ctx, whaleID, task.Interrupted)
	return n + len(halted), err
}

// wakeEnded is for the end of a turn of the chat: what it was woken for and
// read is done.
func (c *conversation) wakeEnded() {
	c.check(c.e.store.endWakes(c.e.ctx, c.whale, c.e.now()))
}

// wakeLost is for a turn of the inbox that never got to the whale. Its news is
// still there, for the next message, and a card asks the user whether it is to
// go on by itself.
func (c *conversation) wakeLost() {
	rows, err := c.e.store.wakes(c.e.ctx, `WHERE whale_id = ? AND status = ? ORDER BY id`, c.whale, wakeStarted)
	if err != nil {
		c.check(err)
		return
	}
	if len(rows) == 0 {
		return
	}
	if err := c.e.lostCard(c.e.ctx, c, rows, true); err != nil {
		c.check(err)
		return
	}
	c.check(c.e.store.moveWakes(c.e.ctx, rows, wakeLost, c.e.now()))
}

// quietTool is stay_quiet, by its name in dsh.
var quietTool = toolname.In(toolname.Standing, "stay_quiet")

// StayQuiet is for a turn of the chat that the app began for the inbox.
func (b backend) StayQuiet(ctx context.Context, c tools.Caller, why Quiet) error {
	at, err := b.e.locate(ctx, c, "stay_quiet")
	if err != nil {
		return err
	}
	if at.task != 0 || at.byUser || !at.woke {
		return refuse("This turn was not begun by the app for what came in: answer the user as always.")
	}
	main, err := b.e.conversation(c.WhaleID)
	if err != nil {
		return err
	}
	return main.call(ctx, func() error { return main.quietNow(why) })
}

// quietNow is stay_quiet, on the goroutine of the chat.
func (c *conversation) quietNow(why Quiet) error {
	if why == QuietHolding {
		waits, err := c.holdsFor()
		if err != nil {
			return err
		}
		if !waits {
			return refuse("No other long task you follow is at work, and nothing waits for the user. There is nothing to hold for: look at it now, and take the next step or say why there is none.")
		}
	}
	if c.turn != nil {
		c.turn.quiet = true
	}
	_, err := c.e.store.d.ExecContext(c.e.ctx, `UPDATE engine_wake SET quiet = ? WHERE whale_id = ? AND status = ?`, why, c.whale, wakeStarted)
	return err
}

// keepHushed puts what a woken whale wrote after it chose to keep quiet with
// the trace of its turn.
func (c *conversation) keepHushed(t *turn) {
	said := strings.Join(slices.DeleteFunc(append(t.hushed, t.hushing), func(s string) bool { return s == "" }), "\n\n")
	if !t.quiet || said == "" {
		return
	}
	_, err := c.e.store.d.ExecContext(c.e.ctx, `UPDATE engine_wake SET said = ? WHERE whale_id = ? AND status = ? AND quiet != ''`, said, c.whale, wakeStarted)
	c.check(err)
}

// holdsFor says whether there is something for a woken whale to hold for: a task
// it follows that is still at work, or a card that waits for the user.
func (c *conversation) holdsFor() (bool, error) {
	ctx := c.e.ctx
	cards, err := c.e.awaitingUser(ctx, c.whale)
	if err != nil || cards > 0 {
		return cards > 0, err
	}
	at, err := c.e.tasks.ByWhale(ctx, c.whale, task.Running, task.AwaitingApproval, task.AwaitingAnswer)
	for _, k := range at {
		if k.Follow {
			return true, err
		}
	}
	return false, err
}

// quietOf gives what the whale kept quiet of what rang: of a task, or of a run
// of a follow-up.
func (s store) quietOf(ctx context.Context, kind string, ref int64) ([]Quieted, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT started_at, quiet, said FROM engine_wake
		WHERE kind = ? AND ref = ? AND quiet != '' ORDER BY id`, kind, ref)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Quieted
	for rows.Next() {
		var q Quieted
		var at int64
		if err := rows.Scan(&at, &q.Why, &q.Said); err != nil {
			return nil, err
		}
		q.At = time.UnixMilli(at)
		out = append(out, q)
	}
	return out, rows.Err()
}

// Why a row is held, see engine_wake.
const (
	heldDay     = "day"
	heldTurns   = "turns"
	heldStopped = "stopped"
)

// hold has what waits wait for the user.
func (c *conversation) hold(rows []wakeRow, why string) {
	if err := c.e.store.holdWakes(c.e.ctx, rows, why, c.e.now()); err != nil {
		c.check(err)
		return
	}
	c.held = why
}

// heldFor gives why what of a whale is held, the last of it, "" for nothing.
func (s store) heldFor(ctx context.Context, whaleID int64) (string, error) {
	var why string
	err := s.d.QueryRowContext(ctx, `SELECT held FROM engine_wake WHERE whale_id = ? AND status = ? ORDER BY id DESC LIMIT 1`, whaleID, wakeHeld).Scan(&why)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return why, err
}

// holdWakes has rows wait for the user.
func (s store) holdWakes(ctx context.Context, rows []wakeRow, why string, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		for _, r := range rows {
			if _, err := tx.ExecContext(ctx, `UPDATE engine_wake SET status = ?, held = ?, ended_at = ? WHERE id = ?`, wakeHeld, why, now.UnixMilli(), r.id); err != nil {
				return err
			}
		}
		return nil
	})
}

// heldByTheDay counts the whales that wait for a higher limit of the day to
// go on by themselves.
func (s store) heldByTheDay(ctx context.Context) (int, error) {
	var n int
	err := s.d.QueryRowContext(ctx, `SELECT COUNT(DISTINCT whale_id) FROM engine_wake WHERE status = ? AND held = ?`, wakeHeld, heldDay).Scan(&n)
	return n, err
}

// dayRaised has what waits for a higher limit of the day go on, once there is
// some left.
func (e *Engine) dayRaised(ctx context.Context) error {
	if left, err := e.dayLeft(ctx); err != nil || !left {
		return err
	}
	var whales []int64
	err := e.store.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `UPDATE engine_wake SET status = ?, held = '', ended_at = 0 WHERE status = ? AND held = ? RETURNING whale_id`, wakeWaiting, wakeHeld, heldDay)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			whales = append(whales, id)
		}
		return rows.Err()
	})
	for _, id := range whales {
		if c := e.of(who{whale: id}); c != nil {
			c.post(c.rang)
		}
	}
	return err
}

// moveWakes puts rows to another status.
func (s store) moveWakes(ctx context.Context, rows []wakeRow, to wakeStatus, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		for _, r := range rows {
			at := `ended_at`
			if to == wakeStarted {
				at = `started_at`
			}
			if _, err := tx.ExecContext(ctx, `UPDATE engine_wake SET status = ?, `+at+` = ? WHERE id = ?`, to, now.UnixMilli(), r.id); err != nil {
				return err
			}
		}
		return nil
	})
}

// joinWakes closes what waits and was read along with something else.
func (s store) joinWakes(ctx context.Context, whaleID int64, now time.Time) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_wake SET status = ?, ended_at = ?
		WHERE whale_id = ? AND status IN (?, ?) AND news NOT IN (SELECT id FROM engine_news)`,
		wakeJoined, now.UnixMilli(), whaleID, wakeWaiting, wakeHeld)
	return err
}

// endWakes closes what a turn was begun for and read.
func (s store) endWakes(ctx context.Context, whaleID int64, now time.Time) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_wake SET status = ?, ended_at = ?
		WHERE whale_id = ? AND status = ? AND news NOT IN (SELECT id FROM engine_news)`,
		wakeDone, now.UnixMilli(), whaleID, wakeStarted)
	return err
}

// reconcileWakes puts in order what the last run left in the inbox. A turn that
// was begun and not read is not begun again: dsh may have it and do nothing,
// and the user is told instead.
func (e *Engine) reconcileWakes(ctx context.Context) error {
	if err := e.store.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM engine_wake WHERE status IN (?, ?) AND ended_at < ?`,
			wakeDone, wakeJoined, e.now().Add(-wakesKept).UnixMilli())
		return err
	}); err != nil {
		return err
	}
	for _, c := range e.pod() {
		if err := e.store.endWakes(ctx, c.whale, e.now()); err != nil {
			return err
		}
		begun, err := e.store.wakes(ctx, `WHERE whale_id = ? AND status = ? ORDER BY id`, c.whale, wakeStarted)
		if err != nil {
			return err
		}
		if len(begun) > 0 {
			// Not told by a notification, as with all the app was cut off in.
			if err := e.lostCard(ctx, c, begun, false); err != nil {
				return err
			}
			if err := e.store.moveWakes(ctx, begun, wakeLost, e.now()); err != nil {
				return err
			}
		}
		waiting, err := e.store.wakes(ctx, `WHERE whale_id = ? AND status = ?`, c.whale, wakeWaiting)
		if err != nil {
			return err
		}
		c.rung = len(waiting) > 0
		if c.held, err = e.store.heldFor(ctx, c.whale); err != nil {
			return err
		}
	}
	return nil
}

// FollowUp sets a follow-up: the whale is woken in its chat at a time. It is
// set in a turn of the user, and in one the inbox began, where the whale may
// want to look again later at what came in. Not in a long task, and not for
// another whale.
func (b backend) FollowUp(ctx context.Context, c tools.Caller, f tools.FollowUp) (tools.Routine, error) {
	at, err := b.e.locate(ctx, c, "follow_up")
	if err != nil {
		return tools.Routine{}, err
	}
	if at.task != 0 {
		return tools.Routine{}, chatOnly
	}
	if at.handoff != 0 || !at.byUser && !at.woke {
		return tools.Routine{}, refuse("A follow-up is set only in a turn of the user, or in one the app began for what came in. Say in your answer what you would look at again, and when.")
	}
	spec := RoutineSpec{Title: f.Title, Prompt: f.What, Trigger: RoutineTrigger{At: f.At}, FollowUp: true}
	made, err := b.e.createRoutine(ctx, c.WhaleID, at.message, spec, b.e.routines.Create)
	return toolRoutine(made), routineRefusal(err)
}

// followedUp is a follow-up that came due: the run ends with the news of it and
// a doorbell, in one transaction. No task, no line in the chat, no
// notification: the whale decides in the turn that the inbox begins.
func (c *conversation) followedUp(def routine.Routine, r routine.Run) error {
	ctx, e := c.e.ctx, c.e
	text := laterText(def, r, e.cfg.Location)
	err := e.routines.FinishWith(ctx, r.ID, routine.StatusDone, "", func(tx *sql.Tx) error {
		news, err := newsIn(ctx, tx, c.whale, text, false)
		if err != nil {
			return err
		}
		return e.ring(ctx, tx, doorbell{Whale: c.whale, Kind: wakeLater, Ref: r.ID, News: news}, fmt.Sprintf("wake-later-%d", r.ID))
	})
	if err != nil {
		return err
	}
	e.kickInbox()
	e.routinesChanged(c.whale)
	return nil
}
