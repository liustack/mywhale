package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// recentWords is how many of the user's last messages can hold the words with
// which they ask a whale to change. What they said longer ago may have been
// overtaken by what they did since.
const recentWords = 3

// Matter is what a whale wrote about itself, or what it stands for: the name
// and what it looks after, before and after.
type Matter struct {
	Name    string `json:"name"`
	WasName string `json:"was_name"`
	Duty    string `json:"duty"`
	WasDuty string `json:"was_duty"`
	// Quote is the user asking for it, empty when it was the whale's own idea.
	Quote string `json:"quote,omitempty"`
	// Undone says that the user took it back.
	Undone bool `json:"undone,omitempty"`
}

// Revertible says whether the user can take the change back. The first time a
// whale writes what it looks after has no way back, as that would leave it with
// nothing: it is changed in the editor.
func (m Matter) Revertible() bool { return m.WasDuty != "" || m.Duty == "" }

var (
	// ErrNotMatter says that a message is not a change a whale made about
	// itself that can be taken back.
	ErrNotMatter = errors.New("engine: this message is not a change a whale made about itself")
	// ErrMovedOn says that what a change was about was changed again since.
	ErrMovedOn = whale.ErrMovedOn
)

// RevertMatter takes back the change a NoticeMatter is about. What it puts back
// is the user's from then on. ErrMovedOn when it was changed again since, and
// whale.ErrNameTaken when another whale has the name it had.
func (e *Engine) RevertMatter(ctx context.Context, messageID int64) error {
	m, err := e.whales.Message(ctx, messageID)
	if err != nil {
		return err
	}
	c, err := e.conversation(m.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		m, err := e.whales.Message(e.ctx, messageID)
		if err != nil {
			return err
		}
		var n Notice
		if m.Kind != whale.KindSystem || json.Unmarshal(m.Data, &n) != nil || n.Matter == nil || !n.Matter.Revertible() {
			return ErrNotMatter
		}
		if n.Matter.Undone {
			return nil
		}
		t := *n.Matter
		n.Matter.Undone = true
		data, err := json.Marshal(n)
		if err != nil {
			return err
		}
		if _, err := e.whales.Revert(e.ctx, m.WhaleID, messageID, whale.Change{Name: t.Name, WasName: t.WasName, Duty: t.Duty, WasDuty: t.WasDuty}, data); err != nil {
			return err
		}
		c.changed(messageID)
		return e.whalesChanged(e.ctx)
	})
}

func (b backend) TakeOn(ctx context.Context, c tools.Caller, m tools.Matter) (tools.Self, error) {
	e := b.e
	at, err := e.locate(ctx, c, "whale_take_on")
	if err != nil {
		return tools.Self{}, err
	}
	if at.task != 0 {
		return tools.Self{}, refuse("This is a long task. What you are called and look after is settled in the chat.")
	}
	if m.Quote != "" {
		if ok, err := e.asked(ctx, c.WhaleID, m.Quote); err != nil {
			return tools.Self{}, err
		} else if !ok {
			return tools.Self{}, refuse("None of the last messages of the user has these words in it, so nothing was changed. Copy the words they asked with exactly, or ask them what they want.")
		}
	} else if at.handoff != 0 {
		return tools.Self{}, refuse("This comes from another whale and not from the user. What you look after is settled with the user.")
	}
	talk := e.of(at.who)
	if talk == nil {
		return tools.Self{}, ErrClosed
	}
	var out tools.Self
	err = talk.call(ctx, func() error {
		if talk.round != nil {
			return refuse("This turn is for tidying up. Leave what you are called and look after as it is.")
		}
		// The line is written with the change, so that none is kept unseen.
		line := func(was, now whale.Whale) (whale.NewMessage, bool) {
			if was.Name == now.Name && was.Duty == now.Duty {
				return whale.NewMessage{}, false
			}
			return talk.here(noticeLine(Notice{Kind: NoticeMatter, Matter: &Matter{Name: now.Name, WasName: was.Name, Duty: now.Duty, WasDuty: was.Duty, Quote: m.Quote}}, "")), true
		}
		was, now, said, err := e.whales.TakeOn(e.ctx, c.WhaleID, whale.Matter{Name: oneLine(m.Name), Duty: m.Duty, Asked: m.Quote != ""}, line)
		if err != nil {
			return notTaken(err, was)
		}
		out = tools.Self{Name: now.Name, NameKept: m.Name != "" && m.Quote == "" && was.NameByUser}
		if said.ID == 0 {
			return nil
		}
		talk.added(said)
		if err := e.whalesChanged(e.ctx); err != nil {
			e.log(fmt.Errorf("engine: whale %d: %w", c.WhaleID, err))
		}
		return nil
	})
	return out, err
}

// notTaken tells a whale why it stays as it was.
func notTaken(err error, was whale.Whale) error {
	switch {
	case errors.Is(err, whale.ErrByUser):
		return refuse("The user has settled what you look after themselves, so it stays. Only when they ask you for a change in the chat can you make it, with their words in quote.")
	case errors.Is(err, whale.ErrSettled) && was.Primary:
		return refuse("You are the main whale and take on anything, so there is nothing to write down. If the user will come back to this and go on talking about it, propose a whale for it with whale_propose. Only when the user asks you for another name can you change it, with their words in quote.")
	case errors.Is(err, whale.ErrSettled):
		return refuse("You have written that down before. Only when the user asks you for a change can you make it, with their words in quote.")
	case errors.Is(err, whale.ErrNameTaken):
		return refuse("Another whale has that name. Take another one.")
	}
	return err
}

// asked says whether the user said something of late to a whale, by the
// same rule as for memories.
func (e *Engine) asked(ctx context.Context, whaleID int64, quote string) (bool, error) {
	id, ok, err := e.whales.FindUserQuote(ctx, whaleID, quote)
	if err != nil || !ok {
		return false, err
	}
	left := recentWords
	for before := int64(0); ; {
		ms, err := e.whales.Before(ctx, whaleID, 0, before, 50)
		if err != nil || len(ms) == 0 {
			return false, err
		}
		for _, m := range slices.Backward(ms) {
			if m.Kind != whale.KindUser {
				continue
			}
			if m.ID == id {
				return true, nil
			}
			if left--; left == 0 {
				return false, nil
			}
		}
		before = ms[0].ID
	}
}
