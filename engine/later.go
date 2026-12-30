package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

const (
	// laterHour is when in the day what was put off comes back.
	laterHour = 9
	// laterAtLeast is how long it stays away at the least. Putting off at eight
	// in the morning means tomorrow.
	laterAtLeast = 4 * time.Hour
)

// laterFrom gives the time at which something put off now comes back.
func laterFrom(now time.Time) time.Time {
	day := now
	for {
		at := time.Date(day.Year(), day.Month(), day.Day(), laterHour, 0, 0, 0, now.Location())
		if at.Sub(now) >= laterAtLeast {
			return at
		}
		day = day.AddDate(0, 0, 1)
	}
}

// Later puts a card off until some morning, and says until when. Nothing is
// decided: whoever asked waits on, and the card is pending like any other. It
// only is no longer among what the user is to look at now.
func (e *Engine) Later(ctx context.Context, id int64) (until time.Time, err error) {
	return until, e.onAsk(ctx, id, onCard, func(c *conversation, r approval.Request) error {
		until = laterFrom(e.now().In(e.cfg.Location))
		if _, err := e.approvals.PutOff(e.ctx, id, until); err != nil {
			return err
		}
		c.cardMoved(id)
		e.schedule.post(e.schedule.look) // the timer has one more to wait for
		return nil
	})
}

// TakeUp brings back a card that was put off, before its time.
func (e *Engine) TakeUp(ctx context.Context, id int64) error {
	return e.onAsk(ctx, id, onCard, func(c *conversation, r approval.Request) error {
		if _, err := e.approvals.PutOff(e.ctx, id, time.Time{}); err != nil {
			return err
		}
		c.cardMoved(id)
		return nil
	})
}

// PutOffTask puts a task that waits for the user without asking anything off
// until some morning, as Later does a card, and says until when: one that was
// cut off, or one that would not stop. Nothing is decided: it stays as it is,
// and what would not stop runs on.
func (e *Engine) PutOffTask(ctx context.Context, id int64) (until time.Time, err error) {
	return until, e.onTask(ctx, id, func(c *conversation) error {
		if !c.work.halted() {
			return ErrTaskGoesOn
		}
		until = laterFrom(e.now().In(e.cfg.Location))
		if _, err := e.tasks.PutOff(e.ctx, id, until); err != nil {
			return err
		}
		e.schedule.post(e.schedule.look) // the timer has one more to wait for
		return e.tellTask(id)
	})
}

// TakeUpTask brings back a task that was put off, before its time.
func (e *Engine) TakeUpTask(ctx context.Context, id int64) error {
	return e.onTask(ctx, id, func(c *conversation) error {
		if !c.work.halted() {
			return ErrTaskGoesOn
		}
		if _, err := e.tasks.PutOff(e.ctx, id, time.Time{}); err != nil {
			return err
		}
		return e.tellTask(id)
	})
}

// cardMoved tells of a pending card that was put off or is back.
func (c *conversation) cardMoved(id int64) {
	if card, ok := c.e.cards.Load(id); ok {
		c.changed(card.(int64))
	}
}

// takeUpDue brings back the cards whose time has come, and tells the user of
// them as of new ones.
func (s *schedule) takeUpDue() error {
	due, err := s.e.approvals.TakeUpDue(s.e.ctx, s.e.now())
	if err != nil {
		return err
	}
	if err := s.takeUpTasks(); err != nil {
		return err
	}
	for _, r := range due {
		err := s.e.onAsk(s.e.ctx, r.ID, onCard, func(c *conversation, now approval.Request) error {
			if now.Status != approval.Pending {
				return nil
			}
			c.cardMoved(r.ID)
			if card, ok := s.e.cards.Load(r.ID); ok {
				c.needsUser(now, card.(int64))
			}
			return nil
		})
		if err != nil && !errors.Is(err, whale.ErrWhaleNotFound) && !errors.Is(err, approval.ErrNotFound) {
			s.e.log(fmt.Errorf("engine: request %d: %w", r.ID, err))
		}
	}
	return nil
}

// takeUpTasks brings back the tasks put off whose time has come, and tells the
// user of those that were cut off as of one cut off just now. One that would
// not stop was not told of when it did not, and is not now either.
func (s *schedule) takeUpTasks() error {
	due, err := s.e.tasks.TakeUpDue(s.e.ctx, s.e.now())
	if err != nil {
		return err
	}
	for _, k := range due {
		if err := s.e.tellTask(k.ID); err != nil && !errors.Is(err, task.ErrNotFound) {
			return err
		}
		if k.Phase != task.Interrupted {
			continue
		}
		m, err := s.e.whales.Card(s.e.ctx, k.WhaleID, 0, whale.KindTask, k.ID)
		if errors.Is(err, whale.ErrMessageNotFound) || errors.Is(err, whale.ErrWhaleNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		why, err := s.e.whyLeft(s.e.ctx, k)
		if err != nil {
			return err
		}
		o := outcomeOf(k, why)
		s.e.notices.tell(heads{halt: k.ID, Notification: Notification{
			Kind: NotifyNeedsYou, About: []About{{Outcome: &o}}, WhaleID: k.WhaleID, TaskID: k.ID, MessageID: m.ID,
		}})
	}
	return nil
}

// nextLater is when the next card or task put off comes back, zero for none.
func (s *schedule) nextLater(ctx context.Context) (time.Time, error) {
	cards, err := s.e.approvals.NextLater(ctx)
	if err != nil {
		return time.Time{}, err
	}
	tasks, err := s.e.tasks.NextLater(ctx)
	if err != nil || cards.IsZero() || !tasks.IsZero() && tasks.Before(cards) {
		return tasks, err
	}
	return cards, nil
}

// marks are how a whale says behind a label that it would take that one. dsh
// has it write the first, and some whales put it in the language they speak.
//
// i18n: to be found in what a whale wrote, and shown to nobody.
var marks = []string{"(recommended)", "（recommended）", "(推荐)", "（推荐）"}

// suggested takes the mark off a label and says whether there was one.
func suggested(label string) (string, bool) {
	for _, m := range marks {
		if n := len(label) - len(m); n > 0 && strings.EqualFold(label[n:], m) {
			if rest := strings.TrimSpace(label[:n]); rest != "" {
				return rest, true
			}
		}
	}
	return label, false
}

// shownLabels are the labels as the user sees them, in the order of the
// choices, and whether the whale suggests each. One that would read like another
// without its mark keeps it.
func shownLabels(labels []string) (shown []string, picks []bool) {
	shown, picks = make([]string, len(labels)), make([]bool, len(labels))
	for i, l := range labels {
		shown[i], picks[i] = suggested(l)
	}
	for i, l := range labels {
		if picks[i] && slices.Index(shown, shown[i]) != i || slices.Contains(shown[i+1:], shown[i]) {
			shown[i] = l
		}
	}
	return shown, picks
}

// labelOf gives the label dsh knows a choice by, for one the user was shown.
func labelOf(labels []string, answer string) (string, bool) {
	shown, _ := shownLabels(labels)
	if i := slices.Index(shown, answer); i >= 0 {
		return labels[i], true
	}
	return answer, slices.Contains(labels, answer)
}
