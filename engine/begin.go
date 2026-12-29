package engine

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liustack/mywhale/whale"
)

// MaxNameWidth is how wide the name of a whale may be, in columns, see
// NameWidth. The name of a whale is the codename of its goal.
const MaxNameWidth = whale.MaxNameWidth

// NameWidth is how many columns a name takes: a Chinese, Japanese or Korean
// character two, any other one.
func NameWidth(name string) int { return whale.NameWidth(name) }

// MaxDoneWhen is the most characters of what shows a goal is done.
const MaxDoneWhen = whale.MaxDoneWhen

// Beginning is the first thing the user says to a whale that is not there yet.
type Beginning struct {
	// Key is made by the interface, see Outgoing.Key. The same one again gives
	// the whale that began with it.
	Key  string
	Text string
	// Attach puts the files of the message into inbox, a folder of the new
	// whale, and gives them as they lie there. Nil for a message without any.
	Attach func(inbox string) ([]Attachment, error)
	// Folders are those the user added for the new whale, see Whale.Folders.
	Folders []string
}

// BeginWhale makes a whale with its folders and gives it the first message, all
// or nothing. It returns once they are on record. Delivery goes on behind, as with Send.
//
// The whale has a name from the first line, or from its first file, until it
// knows what it looks after and gives itself a better one.
func (e *Engine) BeginWhale(ctx context.Context, b Beginning) (Whale, Message, error) {
	switch {
	case b.Key == "":
		return Whale{}, Message{}, ErrNoKey
	case strings.TrimSpace(b.Text) == "" && b.Attach == nil:
		return Whale{}, Message{}, ErrEmpty
	case !e.isOpen():
		return Whale{}, Message{}, ErrClosed
	}
	e.beginning.Lock()
	defer e.beginning.Unlock()
	w, m, err := e.whales.Begun(ctx, b.Key)
	if errors.Is(err, whale.ErrWhaleNotFound) {
		w, m, err = e.begin(ctx, b)
	}
	if err != nil {
		return Whale{}, Message{}, err
	}
	v, err := e.view(e.ctx, m)
	return e.viewWhale(w), v, err
}

func (e *Engine) begin(ctx context.Context, b Beginning) (w whale.Whale, m whale.Message, err error) {
	if err := e.checkFolders(b.Folders); err != nil {
		return w, m, err
	}
	// The number comes first, as the files go into a folder by that name.
	id, err := e.whales.ReserveID(ctx)
	if err != nil {
		return w, m, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(e.whaleDir(id)))
		}
	}()
	n := whale.Beginning{ID: id, Key: b.Key, Text: b.Text, Seed: rand.Text(), Folders: b.Folders}
	if b.Attach != nil {
		inbox := filepath.Join(e.whaleDir(id), InboxDir)
		if err := os.MkdirAll(inbox, 0o755); err != nil {
			return w, m, err
		}
		if n.Attachments, err = b.Attach(inbox); err != nil {
			return w, m, err
		}
		if strings.TrimSpace(b.Text) == "" && len(n.Attachments) == 0 {
			return w, m, ErrEmpty
		}
	}
	last, err := e.memories.Cursor(ctx)
	if err != nil {
		return w, m, err
	}
	w, m, err = e.whales.Begin(ctx, n, func(tx *sql.Tx) error { return addWhale(ctx, tx, id, last) })
	if err != nil {
		return w, m, err
	}
	// From here on it is there, whatever happens. What cannot be sent now is
	// given back to the user as not sent.
	c := newConversation(e, id)
	if e.adopt(c) != nil {
		return w, m, nil // the application is closing, and the next start finds both
	}
	e.placeSkills(id)
	if err := e.whalesChanged(e.ctx); err != nil {
		e.log(fmt.Errorf("engine: whale %d: %w", id, err))
	}
	c.post(func() {
		c.emitMessage(MessageAdded, m)
		c.outbox = append(c.outbox, userMessage(m.ID))
		c.next()
	})
	return w, m, nil
}

// settleFirstWhale makes the main whale, with its goal in the words of the
// application, when there is no whale at all.
func (e *Engine) settleFirstWhale(ctx context.Context) error {
	if e.cfg.FirstWhale == "" {
		return nil
	}
	all, err := e.whales.Whales(ctx, true)
	if err != nil || len(all) > 0 {
		return err
	}
	_, err = e.whales.CreateWhale(ctx, NewWhale{Name: e.cfg.FirstWhale, Duty: e.cfg.FirstGoal, DutyOfApp: true})
	return err
}
