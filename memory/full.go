package memory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// An agreement about how a job is done may have steps, more than fits into what
// a whale always has in view. It keeps them as its full text (Full), under the
// name of the job (Job). In view there is only the line (Content) and that there
// is more. What a full text says, a whale does without asking again, so it takes
// more to save one than a line: the user has to have just said so.

// MaxFull is how long a full text may get, in bytes. A whale opens it with a
// tool, and dsh cuts the result of one off at about 50000 bytes (2026-12). It is
// room for some 13000 characters of Chinese.
const MaxFull = 40_000

// Errors of a full text.
var (
	ErrNotAgreed   = errors.New("memory: how a job is done is kept only when the user just said so")
	ErrFullTooLong = errors.New("memory: the full text is too long")
	ErrFullKind    = errors.New("memory: only an agreement has a full text")
	ErrNoJob       = errors.New("memory: a full text needs the name of the job")
	ErrNoFull      = errors.New("memory: there is no full text")
	ErrHasFull     = errors.New("memory: a line cannot take the place of one with a full text")
)

// JobError is there being an agreement on that job already.
type JobError struct{ MemoryID int64 }

func (e *JobError) Error() string {
	return fmt.Sprintf("memory: %d is about that job already", e.MemoryID)
}

// checkFull puts the parts of a full text into shape, or says what is wrong.
func checkFull(m *Memory) error {
	m.Job, m.Full = strings.TrimSpace(m.Job), strings.TrimSpace(m.Full)
	switch {
	case m.Full == "" && m.Job == "":
		return nil
	case m.Full == "":
		return ErrNoFull
	case m.Job == "":
		return ErrNoJob
	case m.Kind != Agreement:
		return ErrFullKind
	case len(m.Full) > MaxFull:
		return ErrFullTooLong
	}
	return nil
}

// agreed says whether the user has just said so: their words are in the very
// message this turn answers, they are there, and nothing was read since.
func agreed(m Memory, e Evidence) bool {
	return m.Origin == FromUser && e.MessageID != 0 && m.MessageID == e.MessageID && e.InFront && e.Task == 0 && !e.ExternalSeen
}

// oneJob refuses a second full text about a job a whale has one for, besides
// the memory it replaces. The profile counts too: every whale goes by it.
func (t *txn) oneJob(m Memory, whale, replaces int64) error {
	all, err := list(t.ctx, t.tx, `WHERE whale_id IN (0, ?, ?) AND full_text <> '' AND `+active+` ORDER BY id`, m.WhaleID, whale)
	if err != nil {
		return err
	}
	for _, o := range all {
		same := strings.EqualFold(o.Job, m.Job) || slices.Equal(strings.Fields(o.Content), strings.Fields(m.Content))
		if same && o.ID != replaces {
			return &JobError{o.ID}
		}
	}
	return nil
}

// FullText is what a whale opens before it does the job: a memory it can see,
// that counts and has a full text.
func (s *Store) FullText(ctx context.Context, whaleID, id int64) (Memory, error) {
	m, err := s.Get(ctx, id)
	switch {
	case err != nil:
	case m.WhaleID != Profile && m.WhaleID != whaleID:
		err = ErrNotYours
	case !m.DeletedAt.IsZero():
		err = ErrDeleted
	case m.SupersededBy != 0:
		err = ErrSuperseded
	case m.Full == "":
		err = ErrNoFull
	}
	if err != nil {
		return Memory{}, err
	}
	return m, nil
}

// Rewrite is the user changing the line or the full text in the interface, from
// was, the way they had it in front of them. When it has become another since,
// nothing is changed. The origin stays, and without a full text the line stands
// alone.
func (s *Store) Rewrite(ctx context.Context, was Memory, content, full string) error {
	if strings.TrimSpace(content) == "" {
		return ErrEmptyContent
	}
	now := fromMillis(s.now().UnixMilli())
	return s.update(ctx, was.ID, "edit", func(m *Memory) error {
		if m.Content != was.Content || m.Full != was.Full {
			return &ConflictError{m.ID}
		}
		next := *m
		next.Content, next.Full = content, full
		if strings.TrimSpace(full) == "" {
			next.Job = ""
		}
		if err := checkFull(&next); err != nil {
			return err
		}
		if next.Content != m.Content {
			next.Aliases = "" // see Edit
		}
		if next.Content != m.Content || next.Full != m.Full {
			next.UpdatedAt = now
		}
		*m = next
		return nil
	})
}

// Version is how a memory read at one time.
type Version struct {
	ChangeID int64
	Memory   Memory
	By       int64 // the whale that wrote it, 0 for the user
	At       time.Time
}

// Versions gives how a memory has read, the newest first, and with it what it
// took the place of.
func (s *Store) Versions(ctx context.Context, id int64) ([]Version, error) {
	all, err := changes(ctx, s.db, `WHERE memory_id IN (
		WITH RECURSIVE before(id) AS (
			SELECT ?1 UNION SELECT m.id FROM memories m JOIN before ON m.superseded_by = before.id
		) SELECT id FROM before)`, id)
	if err != nil {
		return nil, err
	}
	var out []Version
	for _, c := range all {
		if c.Op != "add" && (c.Before == nil || c.Before.Content == c.After.Content && c.Before.Full == c.After.Full) {
			continue
		}
		out = append(out, Version{c.ID, c.After, c.By, c.At})
	}
	slices.SortFunc(out, func(a, b Version) int { return cmp.Compare(b.ChangeID, a.ChangeID) })
	return out, nil
}
