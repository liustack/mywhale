package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// cardIn is the line of the forward in the chat it was said in, as it is now.
func cardIn(t *testing.T, w *enginetest.World, whaleID int64) engine.Message {
	t.Helper()
	ms, err := w.Messages(ctx, whaleID, 0, 1000)
	w.Must(err)
	for _, m := range ms {
		if m.Handoff != nil && m.Handoff.Forward && m.WhaleID == m.Handoff.From.ID {
			return m
		}
	}
	t.Fatalf("no forward in the chat of %d:\n%s", whaleID, chat(w, whaleID))
	return engine.Message{}
}

func replyOf(t *testing.T, w *enginetest.World, whaleID int64) engine.Reply {
	t.Helper()
	m := cardIn(t, w, whaleID)
	if m.Reply == nil {
		t.Fatalf("the forward has no card: %+v", m.Handoff)
	}
	return *m.Reply
}

// The answer over there shows on a card where it was said, read from the chat
// over there. The whale it was said to is never told it.
func TestTheAnswerToAForwardComesBackOnItsCard(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		const words, answer = "上个月房租交了 3200", "记进三月的账了"
		w.Dsh.Play(a, forwards(b, words), says("好的"))
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say(answer) })
		w.Say(a, words)
		w.Sleep(time.Minute)
		if r := replyOf(t, w, a); r.State != engine.ReplyComing || r.Text != "" {
			t.Errorf("while it answers, the card is %+v, want it coming", r)
		}
		w.Sleep(2 * time.Hour)
		r := replyOf(t, w, a)
		if r.State != engine.ReplyGiven || r.Text != answer || r.At.IsZero() {
			t.Errorf("once it answered, the card is %+v, want %q", r, answer)
		}
		if n := linesOf(w, a, "forward "); n != 1 {
			t.Errorf("%d lines of it where it was said, want the one card:\n%s", n, chat(w, a))
		}
		lacks(t, "the chat it was said in", chat(w, a), answer)

		w.Say(a, "还有别的吗")
		w.Sleep(time.Minute)
		for _, m := range w.Dsh.Chat(a) {
			lacks(t, "what the one it was said to is told", m.Text, answer)
		}
		if n := len(w.Dsh.Chat(a)); n != 2 {
			t.Errorf("the one it was said to was told %d times, want the user's two messages", n)
		}
	})
}

// What the user writes on the card goes straight over, as said there, and
// the next answer takes the place of the last on the same card. The whale it
// was said to neither hears it nor pays for it.
func TestAReplyOnTheCardGoesStraightOver(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("东京之行", "三月底去东京五天")
		w.Dsh.Play(a, forwards(b, "酒店要能洗衣服"))
		w.Dsh.Play(b, says("记下了，有 4 家能洗"), func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("带早餐的只剩 2 家") })
		w.Say(a, "酒店要能洗衣服")
		w.Sleep(5 * time.Minute)
		lines := len(w.Lines(a))
		card := cardIn(t, w, a)

		m, err := w.ReplyOnCard(ctx, card.ID, engine.Outgoing{Key: "card-1", Text: "要带早餐的"})
		w.Must(err)
		if m.WhaleID != b || m.Text != "要带早餐的" {
			t.Errorf("the reply is %+v, want it in the chat of %d", m, b)
		}
		w.Settle()
		w.Sleep(time.Minute)
		told := w.Dsh.Chat(b)
		if len(told) != 2 {
			t.Fatalf("the other one was told %d times, want the forward and the reply", len(told))
		}
		contains(t, "what the other one is told", told[1].Text, "要带早餐的", "小蓝", "card")
		contains(t, "the chat over there", chat(w, b), "user sent: 要带早餐的")
		if r := replyOf(t, w, a); r.State != engine.ReplyComing || r.Text != "记下了，有 4 家能洗" {
			t.Errorf("while it answers the reply, the card is %+v, want it coming over the last answer", r)
		}
		w.Sleep(2 * time.Hour)
		if r := replyOf(t, w, a); r.State != engine.ReplyGiven || r.Text != "带早餐的只剩 2 家" {
			t.Errorf("after the reply, the card is %+v", r)
		}
		if n := len(w.Lines(a)); n != lines {
			t.Errorf("the chat it was said in grew by %d lines:\n%s", n-lines, chat(w, a))
		}
		if n := len(w.Dsh.Chat(a)); n != 1 {
			t.Errorf("the one it was said to was told %d times, want only the user's message", n)
		}
	})
}

// Only what went over from here comes back. What the other whale does by
// itself, or is told over there, stays there.
func TestWhatIsSaidOverThereStaysThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		w.Dsh.Play(a, forwards(b, "房租交了"))
		w.Dsh.Play(b, says("记上了"), says("水费也记了"))
		w.Say(a, "房租交了")
		w.Sleep(5 * time.Minute)
		w.Say(b, "水费也记一下")
		w.Sleep(5 * time.Minute)
		if r := replyOf(t, w, a); r.Text != "记上了" {
			t.Errorf("the card is %+v, want the answer to the forward", r)
		}
	})
}

// A card says what became of the answer when there is none.
func TestACardSaysWhyThereIsNoAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		then func(w *enginetest.World, b int64)
		want engine.HandoffReason
	}{
		"stopped":   {func(w *enginetest.World, b int64) { w.Must(w.Stop(ctx, b)) }, engine.HandoffHalted},
		"restarted": {func(w *enginetest.World, b int64) { w.Restart() }, engine.HandoffQuit},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
				w.Dsh.Play(a, forwards(b, "房租交了"))
				w.Dsh.Play(b, long)
				w.Say(a, "房租交了")
				w.Sleep(time.Minute)
				c.then(w, b)
				w.Sleep(time.Minute)
				if r := replyOf(t, w, a); r.State != engine.ReplyNone || r.Reason != c.want {
					t.Errorf("the card is %+v, want no answer for %s", r, c.want)
				}
			})
		})
	}
}

// Once the other whale is deleted, its answer is gone with it.
func TestTheAnswerGoesWithTheWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		w.Dsh.Play(a, forwards(b, "房租交了"))
		w.Dsh.Play(b, says("记上了"))
		w.Say(a, "房租交了")
		w.Sleep(5 * time.Minute)
		w.Must(w.DeleteWhale(ctx, b))
		w.Sleep(time.Minute)
		if r := replyOf(t, w, a); !r.Gone || r.Text != "" {
			t.Errorf("the card is %+v, want it gone", r)
		}
		if _, err := w.ReplyOnCard(ctx, cardIn(t, w, a).ID, engine.Outgoing{Key: "k", Text: "还在吗"}); err == nil {
			t.Error("a reply went to a whale that was deleted")
		}
	})
}

// Only a forward has a card to reply on.
func TestOnlyAForwardTakesAReply(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a := w.NewWhale("小蓝", "")
		said := w.Say(a, "在吗")
		if _, err := w.ReplyOnCard(ctx, said.ID, engine.Outgoing{Key: "k", Text: "喂"}); !errors.Is(err, engine.ErrNoCard) {
			t.Errorf("got %v, want ErrNoCard", err)
		}
	})
}
