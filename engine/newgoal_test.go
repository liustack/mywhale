package engine_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// proposed is what a card for a new goal says: its codename, the goal and what
// the new whale begins with.
func proposed(t *testing.T, a engine.Ask) (name, duty, message string) {
	t.Helper()
	var p struct{ Name, Duty, Message string }
	if err := json.Unmarshal(a.Args, &p); err != nil {
		t.Fatal(err)
	}
	return p.Name, p.Duty, p.Message
}

// New Goal goes to the main whale. Its card is there as soon as the user has
// said what it is about, before the whale has written a word, and what the
// whale proposes fills that card in: there is one card, not two.
func TestANewGoalHasItsCardAtOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		var told string
		var first engine.Ask
		w.Dsh.Play(main, func(turn *enginetest.Turn) {
			told = turn.Prompt.Text
			first = w.Waits() // before the whale has written a word
			turn.Ours("whale_propose", args{"codename": "东京之行", "duty": "三月底去东京五天", "message": "排一下三月底去东京的五天行程"})
		})
		m, err := w.Send(ctx, main, engine.Outgoing{Key: "k", Text: "我想三月底去东京", NewGoal: true})
		w.Must(err)
		if !m.NewGoal {
			t.Error("the message does not say it was for a new goal")
		}
		w.Settle()
		w.Sleep(5 * time.Second)
		if name, duty, _ := proposed(t, first); first.Tool != engine.AskNewWhale || first.WhaleID != main || name != "" || duty != "" {
			t.Fatalf("at first the card is %+v", first)
		}
		contains(t, "the whale", told, "New Goal", "whale_propose", "我想三月底去东京")
		now := w.Waits()
		if name, duty, message := proposed(t, now); now.ID != first.ID || name != "东京之行" || duty != "三月底去东京五天" || message != "排一下三月底去东京的五天行程" {
			t.Errorf("then the card is %+v", now)
		}
	})
}

// The user may change the codename and the goal on the card before they agree.
// What they wrote is what the new whale gets, as theirs. A card with no
// codename or no goal makes nothing.
func TestTheCardOfANewGoalIsTheUsers(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		w.Dsh.Play(main, func(turn *enginetest.Turn) {}) // writes nothing yet
		_, err := w.Send(ctx, main, engine.Outgoing{Key: "k", Text: "我想三月底去东京", NewGoal: true})
		w.Must(err)
		a := w.Waits()
		if err := w.Approve(ctx, a.ID); !errors.Is(err, engine.ErrProposalEmpty) {
			t.Errorf("an empty card was agreed to: %v", err)
		}
		if err := w.AmendProposal(ctx, a.ID, strings.Repeat("东", 11), "去东京"); !errors.Is(err, whale.ErrNameTooLong) {
			t.Errorf("a codename too wide: %v", err)
		}
		if err := w.AmendProposal(ctx, a.ID, "小鲸", "去东京"); !errors.Is(err, whale.ErrNameTaken) {
			t.Errorf("a codename that is taken: %v", err)
		}
		w.Must(w.AmendProposal(ctx, a.ID, "东京", "三月底和朋友去东京五天"))
		w.Must(w.Approve(ctx, a.ID))
		all, err := w.Whales(ctx, false)
		w.Must(err)
		if len(all) != 2 || all[1].Name != "东京" || all[1].Duty != "三月底和朋友去东京五天" || !all[1].NameByUser || !all[1].DutyByUser {
			t.Errorf("made %+v", all)
		}
	})
}

// Only the main whale opens new goals.
func TestANewGoalIsForTheMainWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		other := w.NewWhale("东京之行", "三月底去东京")
		if _, err := w.Send(ctx, other, engine.Outgoing{Key: "k", Text: "再开一个", NewGoal: true}); !errors.Is(err, engine.ErrNewGoalNotHere) {
			t.Errorf("sent to another whale: %v", err)
		}
	})
}

// What the user gave as they asked for a new goal goes along to its whale, as
// with any proposal.
func TestANewGoalGetsTheFilesItCameOf(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		kept := inbox(w, main)
		w.Must(os.MkdirAll(kept, 0o700))
		passport := filepath.Join(kept, "护照.jpg")
		w.Must(os.WriteFile(passport, []byte("jpg"), 0o600))
		w.Dsh.Play(main, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "东京之行", "duty": "三月底去东京五天", "message": "照护照订机票"})
		})
		_, err := w.Send(ctx, main, engine.Outgoing{Key: "k", Text: "三月底想去东京，护照在这", NewGoal: true,
			Attachments: []engine.Attachment{{Path: passport, Name: "护照.jpg", MIME: "image/jpeg", Size: 3}}})
		w.Must(err)
		w.Settle()
		w.Sleep(5 * time.Second)
		w.Must(w.Approve(ctx, w.Waits().ID))
		w.Sleep(5 * time.Second)
		all, err := w.Whales(ctx, true)
		w.Must(err)
		chat := w.Dsh.Chat(all[len(all)-1].ID)
		if len(chat) != 1 || len(chat[0].Attachments) != 1 || chat[0].Attachments[0].Name != "护照.jpg" {
			t.Errorf("the new whale was told %+v", chat)
		}
	})
}
