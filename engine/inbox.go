package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/liustack/sqlite/queue"

	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// The inbox of the whales: what has to wake one of them, as a task it follows
// ended a round, or a follow-up it set came due. Each such thing is written with
// a doorbell in the same transaction: a message of the queue of the driver, which
// comes at least once, also after a crash. Taking a doorbell writes a row of
// engine_wake, and the conversation of the whale, the only one to take from its
// inbox, sees from there when to begin a turn for it. The queue only brings
// them, it says nothing of when.
//
// Consume only runs while the queue holds something: while it runs, the driver
// reads the file ten times a second to find the commits of other processes, and
// this process is the only one there is.

// doorbell is the body of a message of the queue.
type doorbell struct {
	Whale int64  `json:"whale"`
	Kind  string `json:"kind"`
	Ref   int64  `json:"ref"`
	Round int    `json:"round,omitempty"`
	News  int64  `json:"news"`
}

// What rang, see engine_wake.
const (
	wakeTask  = "task"
	wakeLater = "later"
	// wakeCut is a turn of the chat the limit of the day cut off, see within. It
	// is held for that limit from the start.
	wakeCut = "cut"
)

// wakeStatus is how far a row of engine_wake has come.
type wakeStatus string

const (
	wakeWaiting wakeStatus = "waiting" // the whale owes a turn for it
	wakeStarted wakeStatus = "started" // the turn was sent
	wakeDone    wakeStatus = "done"    // and it ended
	wakeJoined  wakeStatus = "joined"  // the whale read the news with something else
	wakeHeld    wakeStatus = "held"    // over a limit, it waits for the user
	wakeLost    wakeStatus = "lost"    // it never got to the whale, see lostWake
)

const (
	// wakeTries is how often a doorbell is taken before it counts as lost. Here
	// only our own database or our own code fails it, which these show.
	wakeTries = 5
	// inboxLooks is how often the inbox looks whether all is taken.
	inboxLooks = time.Second
	// inboxWatch is how often watchInbox looks whether what came in gets
	// anywhere. A doorbell is taken at once, and a turn begins at once unless
	// the door says why not. A doorbell that waits untaken, or a wake that waits
	// unexplained, is a fault of the app.
	inboxWatch  = time.Minute
	untaken     = 5 * time.Minute
	unexplained = 10 * time.Minute
	// doorAnswers is how long a whale has to say why what waits for it has not
	// begun. It answers at once unless its goroutine is stuck.
	doorAnswers = 10 * time.Second
)

type inbox struct {
	q     *queue.Queue
	kicks chan struct{}
	// waits is since when watchInbox found doorbells waiting to be taken each
	// time it looked, zero when it last found none. Only watchInbox uses it.
	waits time.Time
}

// openInbox makes the tables of the queue, if they are not there.
func (e *Engine) openInbox(ctx context.Context) (err error) {
	e.inbox.q, err = queue.New(ctx, e.cfg.DB, "wake", queue.Table("engine_queue"))
	e.inbox.kicks = make(chan struct{}, 1)
	return err
}

// ring puts a doorbell for b into tx. key makes it one for each thing that
// rings: the code that writes it may run twice.
func (e *Engine) ring(ctx context.Context, tx *sql.Tx, b doorbell, key string) error {
	body, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return e.inbox.q.PublishTx(ctx, tx, body, queue.Dedup(key))
}

// kickInbox has the inbox take what is in the queue, once a doorbell was
// committed.
func (e *Engine) kickInbox() {
	select {
	case e.inbox.kicks <- struct{}{}:
	default:
	}
}

// takeDoorbells runs while the engine does. It ends as soon as Close is called.
func (e *Engine) takeDoorbells() {
	for {
		select {
		case <-e.closing.Done():
			return
		case <-e.inbox.kicks:
		}
		e.drainInbox()
	}
}

// drainInbox runs Consume until the queue is empty.
func (e *Engine) drainInbox() {
	ctx, cancel := context.WithCancel(e.closing)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- e.inbox.q.Consume(ctx, e.takeDoorbell, queue.MaxAttempts(wakeTries), queue.Workers(1), queue.OnError(e.inboxError))
	}()
	look := make(chan struct{}, 1)
	for {
		stop := e.cfg.Clock.AfterFunc(inboxLooks, func() { look <- struct{}{} })
		select {
		case err := <-done:
			stop()
			if e.closing.Err() == nil {
				e.log(fmt.Errorf("engine: the inbox stopped taking doorbells: %w", err))
			}
			return
		case <-look:
		}
		// A doorbell committed after this is kicked again.
		select {
		case <-e.inbox.kicks:
		default:
		}
		all, err := e.inbox.q.Stats(ctx)
		if err != nil {
			if ctx.Err() == nil {
				e.log(fmt.Errorf("engine: inbox: %w", err))
			}
			continue
		}
		if all[0].Dead > 0 {
			if err := e.buryDoorbells(ctx); err != nil && ctx.Err() == nil {
				e.log(fmt.Errorf("engine: inbox: %w", err))
			}
		}
		if s := all[0]; s.Waiting+s.Delayed+s.Held == 0 {
			cancel()
			<-done
			return
		}
	}
}

// watchInbox runs while the engine does, see inboxWatch. Its own clock counts:
// the queue counts how long a message waits on the clock of SQLite, which is not
// the clock of the engine in its tests.
func (e *Engine) watchInbox() {
	look := make(chan struct{}, 1)
	for {
		stop := e.cfg.Clock.AfterFunc(inboxWatch, func() { look <- struct{}{} })
		select {
		case <-e.closing.Done():
			stop()
			return
		case <-look:
		}
		e.lookAtInbox()
		e.lookAtDoors()
	}
}

// lookAtInbox tells of doorbells that nothing takes.
func (e *Engine) lookAtInbox() {
	all, err := e.inbox.q.Stats(e.closing)
	if err != nil {
		if e.closing.Err() == nil {
			e.log(fmt.Errorf("engine: inbox: %w", err))
		}
		return
	}
	if all[0].Waiting == 0 {
		e.inbox.waits = time.Time{}
		e.health.clear(0, InboxStuck)
		return
	}
	if e.inbox.waits.IsZero() {
		e.inbox.waits = e.now()
	}
	if e.now().Sub(e.inbox.waits) >= untaken && !e.health.has(InboxStuck, 0) {
		e.log(fmt.Errorf("engine: inbox: %d doorbells are not taken since %v", all[0].Waiting, e.inbox.waits))
		e.health.report(InboxStuck, 0, "")
	}
}

// lookAtDoors tells of whales that owe a turn for what came in long ago, and
// cannot say why it has not begun.
func (e *Engine) lookAtDoors() {
	rows, err := e.store.wakes(e.closing, `WHERE status = ? AND at < ? ORDER BY id`, wakeWaiting, e.now().Add(-unexplained).UnixMilli())
	if err != nil {
		if e.closing.Err() == nil {
			e.log(fmt.Errorf("engine: inbox: %w", err))
		}
		return
	}
	owe := map[int64]bool{}
	for _, r := range rows {
		owe[r.whale] = true
	}
	for _, c := range e.pod() {
		if !owe[c.whale] {
			e.health.clear(c.whale, WakeStuck)
			continue
		}
		var why Door
		ctx, cancel := e.timeout(doorAnswers)
		err := c.call(ctx, func() error { why = c.door(); return nil })
		cancel()
		switch {
		case e.closing.Err() != nil || errors.Is(err, ErrClosed):
			return
		case err == nil && why != "":
			e.health.clear(c.whale, WakeStuck)
		case !e.health.has(WakeStuck, c.whale):
			e.log(fmt.Errorf("engine: whale %d owes a turn for what came in more than %v ago, for no reason it can name (%v)", c.whale, unexplained, err))
			e.health.report(WakeStuck, c.whale, "")
			c.post(c.publish)
		}
	}
}

func (e *Engine) inboxError(err error) {
	if m, ok := errors.AsType[*queue.MessageError](err); ok && !m.Dead {
		return // it comes again
	}
	e.log(fmt.Errorf("engine: inbox: %w", err))
}

// takeDoorbell writes down that a whale owes a turn, and tells it. A doorbell
// that came before writes nothing.
func (e *Engine) takeDoorbell(ctx context.Context, m *queue.Message) error {
	var b doorbell
	if err := json.Unmarshal(m.Body, &b); err != nil {
		return queue.NoRetry(err)
	}
	if _, err := e.whales.Whale(ctx, b.Whale); errors.Is(err, whale.ErrWhaleNotFound) {
		return nil // deleted, and its rows with it
	} else if err != nil {
		return err
	}
	left := true
	if b.Kind == wakeCut {
		var err error
		if left, err = e.dayLeft(ctx); err != nil {
			return err
		}
	}
	err := e.store.write(ctx, func(tx *sql.Tx) error {
		status, held := wakeWaiting, ""
		if !left {
			status, held = wakeHeld, heldDay // goes on once the user raises the limit, see dayRaised
		}
		var unread int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM engine_news WHERE id = ?`, b.News).Scan(&unread); err != nil {
			return err
		}
		if unread == 0 {
			status = wakeJoined // it went with something else
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO engine_wake (message, whale_id, kind, ref, news, status, held, at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (message) DO NOTHING`,
			m.ID, b.Whale, b.Kind, b.Ref, b.News, status, held, e.now().UnixMilli())
		return err
	})
	if err != nil {
		return err
	}
	if c := e.of(who{whale: b.Whale}); c != nil {
		c.post(c.rang)
	}
	return nil
}

// wakeRow is a row of engine_wake.
type wakeRow struct {
	id, message, whale, ref, news int64
	kind                          string
	status                        wakeStatus
	quiet                         string
	at                            time.Time
}

func (s store) wakes(ctx context.Context, where string, args ...any) ([]wakeRow, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT id, message, whale_id, kind, ref, news, status, quiet, at FROM engine_wake `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []wakeRow
	for rows.Next() {
		var r wakeRow
		var at int64
		if err := rows.Scan(&r.id, &r.message, &r.whale, &r.kind, &r.ref, &r.news, &r.status, &r.quiet, &at); err != nil {
			return nil, err
		}
		r.at = time.UnixMilli(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// taskBell is what the end of a round of a task that its whale follows rings.
func (e *Engine) taskBell(ctx context.Context, tx *sql.Tx, k task.Task, news int64) error {
	if !k.Follow || !task.Asleep(k.Phase) {
		return nil
	}
	return e.ring(ctx, tx, doorbell{Whale: k.WhaleID, Kind: wakeTask, Ref: k.ID, Round: k.Round, News: news},
		fmt.Sprintf("wake-task-%d-%d", k.ID, k.Round))
}
