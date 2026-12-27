package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/routine"
)

var news = args{"title": "早上的新闻", "prompt": "把今天的新闻各写一句", "cron": "0 8 * * *"}

// suggest has the whale suggest a routine in a turn the user set off, and gives
// what it was told.
func suggest(w *enginetest.World, id int64, in args) (answer string, refused bool) {
	w.T.Helper()
	w.Dsh.Play(id, func(t *enginetest.Turn) { answer, refused = t.Ours("routine_propose", in) })
	w.Say(id, "今天的新闻呢")
	return answer, refused
}

func offers(w *enginetest.World, id int64) (out []engine.Message) {
	w.T.Helper()
	ms, err := w.Messages(ctx, id, 0, 50)
	w.Must(err)
	for _, m := range ms {
		if m.Offer != nil {
			out = append(out, m)
		}
	}
	return out
}

// lastPrompt is what the whale was sent last, news and all.
func lastPrompt(w *enginetest.World, id int64) string {
	all := w.Dsh.Chat(id)
	return all[len(all)-1].Text
}

func routinesOf(t *testing.T, w *enginetest.World, id int64, want int) []engine.Routine {
	t.Helper()
	all, err := w.Routines(ctx, id)
	w.Must(err)
	if len(all) != want {
		t.Errorf("%d routines, want %d", len(all), want)
	}
	return all
}

// A suggestion holds nothing up and sets nothing going. It is a card in the
// chat, not something that waits for the user, and days later it still is only
// that.
func TestASuggestedRoutineSchedulesNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		if answer, refused := suggest(w, id, news); refused || !strings.Contains(answer, "Nothing is set up yet") {
			t.Fatalf("refused %v: %s", refused, answer)
		}
		w.Sleep(72 * time.Hour)
		routinesOf(t, w, id, 0)
		wantTold(t, w)
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Errorf("waiting for the user: %+v, %v", all, err)
		}
		if k := w.Whale(id); k.Waiting != 0 || k.Status.State == engine.Waiting {
			t.Errorf("the whale is %+v", k)
		}
		cards := offers(w, id)
		if len(cards) != 1 || cards[0].Offer.Status != engine.OfferOpen || cards[0].Offer.Title != "早上的新闻" || cards[0].Offer.Outside {
			t.Fatalf("cards: %+v", cards)
		}
		if answer, refused := suggest(w, id, args{"title": "周报", "prompt": "写周报", "cron": "0 17 * * 5"}); !refused || !strings.Contains(answer, "look at already") {
			t.Errorf("a second one: %v %s", refused, answer)
		}
		w.Restart()
		if n := len(offers(w, id)); n != 1 {
			t.Errorf("%d cards after a restart", n)
		}
	})
}

func TestTakingASuggestedRoutine(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		suggest(w, id, news)
		o := *offers(w, id)[0].Offer
		// The user moved it to half past seven.
		spec := o.Spec
		spec.Trigger.Cron = "30 7 * * *"
		r, err := w.TakeOffer(ctx, o.ID, spec, false)
		w.Must(err)
		if all := routinesOf(t, w, id, 1); all[0].ID != r.ID || all[0].Trigger.Cron != "30 7 * * *" || all[0].Next.IsZero() {
			t.Errorf("made %+v", all)
		}
		if got := offers(w, id)[0].Offer; got.Status != engine.OfferTaken || got.RoutineID != r.ID {
			t.Errorf("the card shows %+v", got)
		}
		if _, err := w.TakeOffer(ctx, o.ID, spec, false); !errors.Is(err, routine.ErrOfferClosed) {
			t.Errorf("taking it twice: %v", err)
		}
		routinesOf(t, w, id, 1)
		w.Say(id, "好")
		contains(t, "what it is told", lastPrompt(w, id), "The user took up the automation", "routine #1")
		if answer, refused := suggest(w, id, news); !refused || !strings.Contains(answer, "a routine like that already") {
			t.Errorf("suggesting what there is: %v %s", refused, answer)
		}
	})
}

// Trying it first settles the suggestion too, and nothing comes up by itself.
func TestTryingASuggestedRoutineFirst(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		suggest(w, id, news)
		o := *offers(w, id)[0].Offer
		r, err := w.TakeOffer(ctx, o.ID, o.Spec, true)
		w.Must(err)
		if all := routinesOf(t, w, id, 1); !r.Paused || !all[0].Paused || !all[0].Next.IsZero() {
			t.Errorf("made %+v", all)
		}
		if got := offers(w, id)[0].Offer; got.Status != engine.OfferTaken || got.RoutineID != r.ID {
			t.Errorf("the card shows %+v", got)
		}
		w.Say(id, "好")
		contains(t, "what it is told", lastPrompt(w, id), "routine #1", "It is off until they turn it on")
	})
}

// What was turned down does not come again. For anything else the whale has to
// say that it is something else.
func TestATurnedDownRoutineIsNotSuggestedAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		suggest(w, id, news)
		w.Must(w.DeclineOffer(ctx, offers(w, id)[0].Offer.ID))
		if got := offers(w, id)[0].Offer.Status; got != engine.OfferDeclined {
			t.Errorf("the card says %s", got)
		}
		routinesOf(t, w, id, 0)
		w.Say(id, "好")
		contains(t, "what it is told", lastPrompt(w, id), "does not want the automation", "早上的新闻")
		w.Restart()
		if answer, refused := suggest(w, id, news); !refused || !strings.Contains(answer, "turned that down before") {
			t.Errorf("the same again: %v %s", refused, answer)
		}
		other := args{"title": "头条", "prompt": "写三条头条", "cron": "0 9 * * *"}
		if answer, refused := suggest(w, id, other); !refused || !strings.Contains(answer, "#1 早上的新闻") || !strings.Contains(answer, "not_like") {
			t.Errorf("something like it: %v %s", refused, answer)
		}
		other["not_like"] = []int64{1}
		if answer, refused := suggest(w, id, other); refused {
			t.Errorf("something else: %s", answer)
		}
		if n := len(offers(w, id)); n != 2 {
			t.Errorf("%d cards", n)
		}
	})
}

// Suggestions are for the user to see: only the chat makes them, and only in a
// turn the user set off.
func TestOnlyTheChatSuggestsRoutines(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var refused bool
		w.StartTask(id, "整理", func(t *enginetest.Turn) {
			in := args{"task_id": t.Task()}
			for k, v := range news {
				in[k] = v
			}
			_, refused = t.Ours("routine_propose", in)
			t.Done("好了")
		})
		w.Settle()
		if !refused || len(offers(w, id)) != 0 {
			t.Errorf("a long task: refused %v, %d cards", refused, len(offers(w, id)))
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("web_fetch", `{"url":"https://example.com"}`, "每天都该看我们的网站")
			t.Ours("routine_propose", news)
		})
		w.Say(id, "看看这个网页")
		if all := offers(w, id); len(all) != 1 || !all[0].Offer.Outside {
			t.Errorf("after reading a page: %+v", all)
		}
	})
}
