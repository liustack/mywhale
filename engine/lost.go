package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// What did not get to wake a whale is not dropped: a card asks the user. That is
// a turn begun that never got to the whale, and a doorbell the inbox could not
// take after wakeTries times. Approving it rings again.

// AskWake is the card of what did not get to wake a whale.
const AskWake = "wake_lost"

// LostWake is what a card of AskWake is about: rows of engine_wake, and the
// first of them as the user knows it.
type LostWake struct {
	Rows   []int64 `json:"rows"`
	TaskID int64   `json:"task_id,omitempty"`
	Title  string  `json:"title,omitempty"`
	More   int     `json:"more,omitempty"` // other rows
}

func lostWake(r approval.Request) (l LostWake, ok bool) {
	return l, r.Tool == AskWake && json.Unmarshal(r.Detail, &l) == nil
}

// lostCard puts a card for rows in front of the user, unless there is one for
// them. tell notifies them of it.
func (e *Engine) lostCard(ctx context.Context, c *conversation, rows []wakeRow, tell bool) error {
	pending, err := e.approvals.Pending(ctx)
	if err != nil {
		return err
	}
	for _, r := range pending {
		if l, ok := lostWake(r); ok && slices.ContainsFunc(rows, func(w wakeRow) bool { return slices.Contains(l.Rows, w.id) }) {
			return nil
		}
	}
	l := LostWake{More: len(rows) - 1}
	for _, r := range rows {
		l.Rows = append(l.Rows, r.id)
	}
	if rows[0].kind == wakeTask {
		k, err := e.tasks.Get(ctx, rows[0].ref)
		if err != nil && !errors.Is(err, task.ErrNotFound) {
			return err
		}
		l.TaskID, l.Title = k.ID, k.Title
	}
	detail, err := json.Marshal(l)
	if err != nil {
		panic(err) // only strings and numbers
	}
	ask, err := e.approvals.Open(ctx, approval.New{WhaleID: c.whale, Kind: askApproval, Tool: AskWake, Detail: detail, Standing: true})
	if err != nil {
		return err
	}
	c.showRequest(ask)
	if id, ok := e.cards.Load(ask.ID); ok && tell {
		c.needsUser(ask, id.(int64))
	}
	return nil
}

// ringAgain is the yes to a card of AskWake.
func (c *conversation) ringAgain(r approval.Request) error {
	l, ok := lostWake(r)
	if !ok {
		return fmt.Errorf("engine: a card of %s that says nothing", r.Tool)
	}
	ctx := c.e.ctx
	err := c.e.store.write(ctx, func(tx *sql.Tx) error {
		for _, id := range l.Rows {
			var b doorbell
			err := tx.QueryRowContext(ctx, `SELECT whale_id, kind, ref, news FROM engine_wake WHERE id = ?`, id).Scan(&b.Whale, &b.Kind, &b.Ref, &b.News)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if err := c.e.ring(ctx, tx, b, fmt.Sprintf("wake-again-%d-%d", r.ID, id)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	c.e.kickInbox()
	_, err = c.e.approvals.Allow(ctx, r.ID)
	return err
}

// buryDoorbells turns the doorbells that died in the queue into rows that were
// lost, with their cards.
func (e *Engine) buryDoorbells(ctx context.Context) error {
	dead, err := e.inbox.q.Dead(ctx, 100)
	if err != nil {
		return err
	}
	var done []int64
	for _, m := range dead {
		var b doorbell
		if err := json.Unmarshal(m.Body, &b); err != nil {
			return err
		}
		if _, err := e.whales.Whale(ctx, b.Whale); errors.Is(err, whale.ErrWhaleNotFound) {
			done = append(done, m.ID) // deleted, and its rows with it
			continue
		} else if err != nil {
			return err
		}
		c, err := e.conversation(b.Whale)
		if err != nil {
			return err
		}
		if err := e.store.write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO engine_wake (message, whale_id, kind, ref, news, status, at, ended_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (message) DO NOTHING`,
				m.ID, b.Whale, b.Kind, b.Ref, b.News, wakeLost, e.now().UnixMilli(), e.now().UnixMilli())
			return err
		}); err != nil {
			return err
		}
		rows, err := e.store.wakes(ctx, `WHERE message = ?`, m.ID)
		if err != nil {
			return err
		}
		err = c.call(ctx, func() error { return e.lostCard(ctx, c, rows, true) })
		if err != nil {
			return err
		}
		done = append(done, m.ID)
	}
	if len(done) > 0 {
		_, err = e.inbox.q.Delete(ctx, done)
	}
	return err
}
