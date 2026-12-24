package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/whale"
)

// WhaleState is what a whale is up to, and what its portrait shows.
type WhaleState string

const (
	Idle     WhaleState = "idle"
	Thinking WhaleState = "thinking"
	Working  WhaleState = "working" // using a tool, or a command of its runs
	Waiting  WhaleState = "waiting" // for the user to decide or answer
	Blocked  WhaleState = "blocked" // cut off by an error, or kept from starting
	Done     WhaleState = "done"    // finished something the user has not seen
)

// Status is a whale at this moment.
type Status struct {
	State WhaleState
	// Doing is the tool call or command under way, for Working.
	Doing string
	// Stopping holds from the press of the stop button until everything is
	// known to have ended.
	Stopping bool
}

// status decides the state. The first rule that fits counts: what needs the
// user comes before what the whale is doing, and that before what is over.
func (c *conversation) currentStatus() Status {
	s := Status{State: Idle, Stopping: c.stopping != nil && !c.stopping.silent}
	visible := c.turn != nil && !c.turn.hidden
	if visible {
		for _, k := range c.turn.order {
			if !k.done {
				s.Doing = k.String()
			}
		}
	}
	if s.Doing == "" && len(c.jobs) > 0 {
		s.Doing = strings.Join(c.jobNames(), "、")
	}
	toSend := len(c.outbox) > 0 || c.sending != nil
	switch {
	case len(c.asks) > 0:
		s.State, s.Doing = Waiting, ""
	case toSend && c.turn == nil && c.e.health.has(NoMemory, c.whale), c.cutShort:
		s.State, s.Doing = Blocked, ""
	case s.Doing != "":
		s.State = Working
	case visible || toSend || c.awaiting != "" && c.round == nil:
		s.State = Thinking
	case c.unseen:
		s.State = Done
	}
	return s
}

func (h *health) has(p Problem, whaleID int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.items[healthKey{p, whaleID}]
	return ok
}

// publish tells the interface when the state has changed.
func (c *conversation) publish() {
	s := c.currentStatus()
	if _, known := c.e.statuses.Load(c.whale); known && s == c.status {
		return
	}
	c.status = s
	c.e.statuses.Store(c.whale, s)
	c.e.events.emit(Event{Kind: StatusChanged, WhaleID: c.whale, Status: &s})
}

// Whale is a whale as the list shows it.
type Whale struct {
	ID         int64
	Name       string
	Duty       string
	Avatar     Avatar
	Primary    bool
	Pinned     bool
	Hidden     bool
	Notify     bool
	Permission Permission
	Folders    []string // it may write to, besides its own
	Dir        string   // its own
	Status     Status
	LastText   string
	LastAt     time.Time
	Unread     int
	Waiting    int // things that wait for the user
}

// Whales lists the whales in the order to show them.
func (e *Engine) Whales(ctx context.Context, hidden bool) ([]Whale, error) {
	all, err := e.whales.Whales(ctx, hidden)
	if err != nil {
		return nil, err
	}
	sums, err := e.whales.Summaries(ctx)
	if err != nil {
		return nil, err
	}
	waiting, err := e.approvals.PendingCounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Whale, len(all))
	for i, w := range all {
		out[i] = e.viewWhale(w)
		sum := sums[w.ID]
		out[i].LastText, out[i].LastAt, out[i].Unread, out[i].Waiting = sum.Text, sum.At, sum.Unread, waiting[w.ID]
	}
	return out, nil
}

func (e *Engine) viewWhale(w whale.Whale) Whale {
	out := Whale{
		ID: w.ID, Name: w.Name, Duty: w.Duty, Avatar: w.Avatar, Primary: w.Primary, Pinned: w.Pinned, Hidden: w.Hidden,
		Notify: w.Notify, Permission: w.Permission, Folders: w.Folders, Dir: e.whaleDir(w.ID), Status: Status{State: Idle},
	}
	if s, ok := e.statuses.Load(w.ID); ok {
		out.Status = s.(Status)
	}
	return out
}

type (
	// NewWhale is what a whale is made from.
	NewWhale = whale.NewWhale
	// WhaleUpdate changes the fields that are not nil.
	WhaleUpdate = whale.WhaleUpdate
)

// ErrFolder refuses a folder that cannot be handed to a whale.
var ErrFolder = errors.New("engine: not a folder with an absolute path")

func checkFolders(folders []string) error {
	for _, f := range folders {
		if info, err := os.Lstat(f); !filepath.IsAbs(f) || err != nil || !info.IsDir() {
			return fmt.Errorf("%w: %s", ErrFolder, f)
		}
	}
	return nil
}

// CreateWhale adds a whale. The first one is the primary whale. It can be
// talked to right away. If others are at work, its first message waits for
// dsh to be restarted once they are done.
func (e *Engine) CreateWhale(ctx context.Context, n NewWhale) (Whale, error) {
	if err := checkFolders(n.Folders); err != nil {
		return Whale{}, err
	}
	if !e.isOpen() {
		return Whale{}, ErrClosed
	}
	w, err := e.whales.CreateWhale(ctx, n)
	if err != nil {
		return Whale{}, err
	}
	if err := e.addProgress(ctx, w.ID); err != nil {
		return Whale{}, err
	}
	if err := e.adopt(newConversation(e, w.ID)); err != nil {
		return Whale{}, err
	}
	err = e.whalesChanged(ctx)
	return e.viewWhale(w), err
}

// UpdateWhale changes a whale. A new name or duty makes a new person of it for
// dsh, which takes effect with a new session behind the next message.
func (e *Engine) UpdateWhale(ctx context.Context, id int64, u WhaleUpdate) error {
	if u.Folders != nil {
		if err := checkFolders(*u.Folders); err != nil {
			return err
		}
	}
	if err := e.whales.UpdateWhale(ctx, id, u); err != nil {
		return err
	}
	return e.whalesChanged(ctx)
}

// SetPrimary makes another whale the primary one.
func (e *Engine) SetPrimary(ctx context.Context, id int64) error {
	if err := e.whales.SetPrimary(ctx, id); err != nil {
		return err
	}
	return e.whalesChanged(ctx)
}

// ReorderWhales sets the order of the list, hidden whales included.
func (e *Engine) ReorderWhales(ctx context.Context, ids []int64) error {
	if err := e.whales.Reorder(ctx, ids); err != nil {
		return err
	}
	e.events.emit(Event{Kind: WhalesChanged})
	return nil
}

func (e *Engine) whalesChanged(ctx context.Context) error {
	e.events.emit(Event{Kind: WhalesChanged})
	return e.keeper.changed(ctx)
}

// ErrStillRunning refuses to delete a whale that cannot be stopped.
var ErrStillRunning = errors.New("engine: something the whale started cannot be stopped")

// DeleteWhale stops a whale and removes all records of it. The files in its
// folder stay: they may be the user's, and nothing would bring them back.
func (e *Engine) DeleteWhale(ctx context.Context, id int64) error {
	w, err := e.whales.Whale(ctx, id)
	if err != nil {
		return err
	}
	if w.Primary {
		return whale.ErrPrimaryWhale
	}
	c, err := e.conversation(id)
	if err != nil {
		return err
	}
	err = c.call(ctx, func() error {
		c.withdraw()
		if c.calling != nil {
			c.calling()
		}
		if c.session != nil && c.attached == c.pass.gen && c.attached != 0 &&
			(c.turn != nil || c.awaiting != "" || c.sending != nil || len(c.jobs) > 0) {
			// The one call to dsh this goroutine waits for: nothing else may
			// happen to the whale any more.
			ctx, cancel := e.timeout(e.cfg.StopTimeout)
			left, err := e.cfg.Harness.Stop(ctx, c.session.SessionID)
			cancel()
			if len(left) > 0 {
				return fmt.Errorf("%w: %s", ErrStillRunning, strings.Join(left, ", "))
			}
			if err != nil && !errors.Is(err, ErrGone) {
				return fmt.Errorf("%w: %w", ErrStillRunning, err)
			}
		}
		if err := e.store.write(e.ctx, func(tx *sql.Tx) error {
			for _, remove := range []func(context.Context, *sql.Tx, int64) error{
				e.memories.DeleteWhale, e.approvals.DeleteWhale, e.spending.DeleteWhale, e.tasks.DeleteWhale,
				e.routines.DeleteWhale, e.artifacts.DeleteWhale, e.store.deleteWhale, e.whales.DeleteWhale,
			} {
				if err := remove(e.ctx, tx, id); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		c.dismiss()
		return nil
	})
	if err != nil {
		return err
	}
	return e.whalesChanged(ctx)
}

// dismiss takes a deleted whale out of everything. Nothing queued behind this
// may touch its records any more.
func (c *conversation) dismiss() {
	e := c.e
	e.mu.Lock()
	delete(e.byWhale, c.whale)
	delete(e.tokens, c.whale)
	e.mu.Unlock()
	e.tools.Revoke(c.whale)
	e.sessions.closeWhale(c.whale)
	e.batches.Delete(c.whale)
	e.statuses.Delete(c.whale)
	for id := range c.asks {
		e.cards.Delete(id)
	}
	e.health.clear(c.whale, urgency...)
	c.ageTimer()
	c.noToolsTimer()
	c.abandon()
	e.keeper.leave(c.whale)
}

// MarkRead says that the user has seen a conversation up to a message.
func (e *Engine) MarkRead(ctx context.Context, whaleID, messageID int64) error {
	c, err := e.conversation(whaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		if err := e.whales.MarkRead(e.ctx, whaleID, messageID); err != nil {
			return err
		}
		// Something may have come after what was seen.
		after, err := e.whales.After(e.ctx, whaleID, 0, messageID, 50)
		if err != nil {
			return err
		}
		c.unseen = slices.ContainsFunc(after, func(m whale.Message) bool {
			return m.Kind != whale.KindSystem && m.Kind != whale.KindTool && m.Kind != whale.KindUser
		})
		c.publish()
		e.events.emit(Event{Kind: WhalesChanged})
		return nil
	})
}

// SaveDraft keeps what the user typed and has not sent. Empty forgets it.
func (e *Engine) SaveDraft(ctx context.Context, whaleID int64, text string) error {
	return e.whales.SaveDraft(ctx, whaleID, text)
}

func (e *Engine) Draft(ctx context.Context, whaleID int64) (string, error) {
	return e.whales.Draft(ctx, whaleID)
}
