package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

func TestWrappingUpAWhaleUntilItIsSpokenTo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		id := w.NewWhale("东京之行", "")
		w.Say(id, "排行程")
		r := makeRoutine(w, id, daily("机票"))
		off := makeRoutine(w, id, daily("旧的"))
		w.Must(w.PauseRoutine(ctx, off.ID, true))
		if err := w.WrapUp(ctx, main, false); !errors.Is(err, whale.ErrPrimaryStays) {
			t.Errorf("the main whale: %v", err)
		}
		w.Events()
		w.Must(w.WrapUp(ctx, id, false))
		told := false
		for _, e := range w.Events() {
			told = told || e.Kind == engine.WhalesChanged
		}
		if got := whaleNow(w, id); !told || !got.Hidden || got.StoppedRoutines != 1 {
			t.Errorf("wrapped up, told %v: %+v", told, got)
		}
		if list, err := w.Whales(ctx, false); err != nil || len(list) != 1 {
			t.Errorf("the list has %d, %v", len(list), err)
		}
		w.Sleep(48 * time.Hour)
		w.Restart()
		w.Sleep(time.Hour)
		if n := len(runs(w, r.ID)); n != 0 {
			t.Errorf("%d runs while it was put away", n)
		}

		w.Events()
		w.Say(id, "再看看酒店")
		contains(t, "its chat", chat(w, id), "排行程", "再看看酒店")
		if got := whaleNow(w, id); got.Hidden || got.StoppedRoutines != 1 {
			t.Errorf("after a message: %+v", got)
		}
		w.Sleep(48 * time.Hour)
		if n := len(runs(w, r.ID)); n != 0 {
			t.Errorf("%d runs nobody asked for", n)
		}
		w.Must(w.SettleRoutines(ctx, id, true))
		w.Sleep(24 * time.Hour)
		if got := whaleNow(w, id); got.StoppedRoutines != 0 || len(runs(w, r.ID)) != 1 || len(runs(w, off.ID)) != 0 {
			t.Errorf("going on: %+v, %d and %d runs", got, len(runs(w, r.ID)), len(runs(w, off.ID)))
		}

		w.Must(w.WrapUp(ctx, id, false))
		w.Must(w.SettleRoutines(ctx, id, false))
		if got := whaleNow(w, id); got.StoppedRoutines != 0 || !got.Hidden {
			t.Errorf("left alone: %+v", got)
		}
	})
}

// It can be taken out again with nothing to do. Its routines wait to be asked
// about all the same.
func TestTakingAWhaleOutAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id := w.NewWhale("东京之行", "")
		makeRoutine(w, id, daily("机票"))
		w.Must(w.WrapUp(ctx, id, false))
		w.Events()
		w.Must(w.ComeBack(ctx, id))
		told := 0
		for _, e := range w.Events() {
			if e.Kind == engine.WhalesChanged {
				told++
			}
		}
		if got := whaleNow(w, id); told != 1 || got.Hidden || got.StoppedRoutines != 1 {
			t.Errorf("taken out, told %d times: %+v", told, got)
		}
		w.Must(w.ComeBack(ctx, id))
		if n := len(w.Events()); n != 0 {
			t.Errorf("%d events for one that is out", n)
		}
	})
}

// Whatever the user has it do brings it back, so that no whale works unseen.
func TestAWrappedUpWhaleNeverWorksUnseen(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id := w.NewWhale("东京之行", "")
		w.Say(id, "排行程")
		r := makeRoutine(w, id, daily("机票"))
		w.Must(w.PauseRoutine(ctx, r.ID, true))
		k := w.StartTask(id, "比价", func(t *enginetest.Turn) { t.Pause(time.Hour) })
		w.Restart()
		if got := w.TaskNow(k.ID).Phase; got != engine.TaskInterrupted {
			t.Fatalf("the task is %s", got)
		}
		for name, do := range map[string]func() error{
			"task":    func() error { return w.ContinueTask(ctx, k.ID, 0) },
			"run":     func() error { _, err := w.RunRoutine(ctx, r.ID); return err },
			"resume":  func() error { return w.PauseRoutine(ctx, r.ID, false) },
			"new one": func() error { _, err := w.CreateRoutine(ctx, id, daily("酒店")); return err },
			"go on":   func() error { return w.SettleRoutines(ctx, id, true) },
			"rewrite": func() error {
				_, err := w.Rewrite(ctx, lastSaid(w, id), engine.Outgoing{Key: "r", Text: "排五天"})
				return err
			},
		} {
			w.Must(w.WrapUp(ctx, id, false))
			if err := do(); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if whaleNow(w, id).Hidden {
				t.Errorf("%s: it works unseen", name)
			}
			w.Sleep(2 * time.Hour)
		}
	})
}

func lastSaid(w *enginetest.World, id int64) int64 {
	w.T.Helper()
	ms, err := w.Messages(ctx, id, 0, 50)
	w.Must(err)
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].Kind == whale.KindUser {
			return ms[i].ID
		}
	}
	w.T.Fatal("nothing said")
	return 0
}

func TestAWhaleWithSomethingInHandIsNotWrappedUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id, other := w.NewWhale("东京之行", ""), w.NewWhale("账本", "")
		refused := func(what string) {
			t.Helper()
			if err := w.WrapUp(ctx, id, false); !errors.Is(err, engine.ErrAtWork) || whaleNow(w, id).Hidden {
				t.Errorf("%s: %v", what, err)
			}
		}
		r := makeRoutine(w, id, daily("机票"))
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("好") })
		w.Say(id, "排行程")
		refused("answering")
		w.Sleep(2 * time.Minute)

		k := w.StartTask(id, "比价", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Done("好了") })
		w.Sleep(time.Second)
		refused("a long task")
		w.Sleep(5 * time.Minute)
		if got := w.TaskNow(k.ID).Phase; got == engine.TaskRunning {
			t.Fatalf("the task is %s", got)
		}

		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "阿白", "duty": "x", "message": "x"})
		})
		w.Say(id, "提一头")
		w.Sleep(time.Minute)
		refused("a proposal to look at")
		w.Must(w.Deny(ctx, w.Waits().ID))
		w.Sleep(time.Minute)

		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("三千") })
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Ours("whale_ask", args{"whale_id": other, "message": "多少钱"}) })
		w.Say(id, "问问账本")
		w.Sleep(10 * time.Second)
		refused("waiting for another whale")
		w.Sleep(5 * time.Minute)

		w.Must(w.WrapUp(ctx, id, false))
		if s, err := w.RoutineRuns(ctx, r.ID); err != nil || len(s) != 0 {
			t.Errorf("runs %v, %v", s, err)
		}
	})
}

func TestAWrappedUpWhaleIsLeftOutByTheOthers(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main, id := w.NewWhale("小鲸", ""), w.NewWhale("东京之行", "")
		w.Must(w.WrapUp(ctx, id, false))
		var list, ask, propose string
		w.Dsh.Play(main, func(turn *enginetest.Turn) {
			var refused, again bool
			list, _ = turn.Ours("whale_list", args{})
			ask, refused = turn.Ours("whale_ask", args{"whale_id": id, "message": "哪天"})
			propose, again = turn.Ours("whale_propose", args{"codename": "东京之行", "duty": "x", "message": "x"})
			if !refused || !again {
				t.Errorf("taken: %q, %q", ask, propose)
			}
		})
		w.Say(main, "东京哪天去")
		lacks(t, "the list", list, "东京之行")
		contains(t, "asking it", ask, "wrapped up")
		contains(t, "another by its name", propose, "wrapped up")
		if n := len(w.Dsh.Chat(id)); n != 0 || !whaleNow(w, id).Hidden {
			t.Errorf("it heard %d messages", n)
		}
	})
}

// Archiving a whale says whether its goal was reached or let go. Done counts as
// reached, also with a card about it open; let go does not. Undoing done takes
// back only what archiving wrote, and the cards of a goal do not stop it.
func TestArchivingSaysDoneOrLetGo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		one := release(w, "发 1.4")
		var answer string
		var refused bool
		w.Dsh.Play(one, stuck("goal_stuck", args{"where": "签名", "need": "证书"}, &answer, &refused))
		w.Say(one, "签名呢")
		w.Must(w.WrapUp(ctx, one, true))
		got := whaleNow(w, one)
		if !got.Hidden || got.ReachedAt.IsZero() {
			t.Fatalf("archived as done: %+v", got)
		}
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Errorf("still waiting %+v, %v", all, err)
		}
		w.Must(w.Unreach(ctx, one))
		w.Must(w.ComeBack(ctx, one))
		if got := whaleNow(w, one); !got.ReachedAt.IsZero() || got.Hidden {
			t.Errorf("undone: %+v", got)
		}

		// A card that says it is done is agreed with done, turned down with let go.
		two := release(w, "发 1.5")
		w.Dsh.Play(two, reached(args{"summary": "发了"}, &answer, &refused))
		w.Say(two, "发了吗")
		card := w.Waits()
		w.Must(w.WrapUp(ctx, two, false))
		if got := whaleNow(w, two); !got.ReachedAt.IsZero() || !got.Hidden {
			t.Errorf("let go: %+v", got)
		}
		if a := askNow(w, two, card.ID); a.Status != approval.Denied {
			t.Errorf("the card after letting go: %+v", a)
		}
		three := release(w, "发 1.6")
		w.Dsh.Play(three, reached(args{"summary": "发了"}, &answer, &refused))
		w.Say(three, "发了吗")
		card = w.Waits()
		w.Must(w.WrapUp(ctx, three, true))
		if a := askNow(w, three, card.ID); a.Status != approval.Allowed {
			t.Errorf("the card after done: %+v", a)
		}
		// What the user agreed to on a card stays when archiving is undone, and
		// over coming back.
		w.Must(w.Unreach(ctx, three))
		w.Say(three, "回来")
		if got := whaleNow(w, three); got.ReachedAt.IsZero() || got.Hidden {
			t.Errorf("agreed on the card, then undone: %+v", got)
		}

		kept := w.NewWhale("对账", "每月账对上")
		keep := whale.DutyKeep
		w.Must(w.UpdateWhale(ctx, kept, engine.WhaleUpdate{DutyKind: &keep}))
		if err := w.WrapUp(ctx, kept, true); !errors.Is(err, whale.ErrKept) || whaleNow(w, kept).Hidden {
			t.Errorf("a goal that is kept, done: %v", err)
		}
	})
}

// askNow is how a card of a whale stands now.
func askNow(w *enginetest.World, whaleID, id int64) engine.Ask {
	w.T.Helper()
	ms, err := w.Messages(ctx, whaleID, 0, 200)
	w.Must(err)
	for _, m := range ms {
		if m.Ask != nil && m.Ask.ID == id {
			return *m.Ask
		}
	}
	w.T.Fatalf("no card %d", id)
	return engine.Ask{}
}

// Archiving a whale with something in hand can stop it first: its turn, its
// long tasks and routines at work, and the cards it left waiting, which are
// cancelled. What waits for another whale is not cut off, and then nothing is.
func TestStoppingAWhaleToWrapItUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id, other := w.NewWhale("东京之行", ""), w.NewWhale("账本", "")
		k := w.StartTask(id, "比价", func(t *enginetest.Turn) { t.Say("在比"); t.Hang() })
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "阿白", "duty": "x", "message": "x"})
		})
		w.Say(id, "提一头")
		w.Sleep(time.Minute)
		proposal := w.Waits().MessageID
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("好") })
		w.Say(id, "排行程")
		w.Sleep(time.Second)

		w.Must(w.StopAndWrapUp(ctx, id, false))
		if !whaleNow(w, id).Hidden {
			t.Error("it is not put away")
		}
		if got := w.TaskNow(k.ID).Phase; got != engine.TaskStopped {
			t.Errorf("the task is %s", got)
		}
		if m, err := w.Message(ctx, proposal); err != nil || m.Ask.Status != approval.Cancelled {
			t.Errorf("the proposal is %+v, %v", m.Ask, err)
		}
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Errorf("still waiting: %+v, %v", all, err)
		}

		w.Must(w.ComeBack(ctx, id))
		k = w.StartTask(id, "订票", func(t *enginetest.Turn) { t.Say("在订"); t.Hang() })
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("三千") })
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Ours("whale_ask", args{"whale_id": other, "message": "多少钱"}) })
		w.Say(id, "问问账本")
		w.Sleep(10 * time.Second)
		if err := w.StopAndWrapUp(ctx, id, false); !errors.Is(err, engine.ErrAtWork) || engine.HeldBy(err) != engine.BusyHandoff || whaleNow(w, id).Hidden {
			t.Errorf("waiting for another whale: %v", err)
		}
		if got := w.TaskNow(k.ID).Phase; got != engine.TaskRunning {
			t.Errorf("the task was cut off for nothing: %s", got)
		}
	})
}
