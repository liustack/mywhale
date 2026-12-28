package engine_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// operators sets two whales up that may control the computer, with Notes and Pages
// on it.
func operators(w *enginetest.World) (a, b int64) {
	a, b = w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
	w.Must(w.SetComputer(ctx, true))
	w.Sleep(3 * time.Second)
	w.Operator.Install("Notes", "com.apple.Notes")
	w.Operator.Install("Pages", "com.apple.iWork.Pages")
	return a, b
}

// letIn has the user agree to an application for good.
func letIn(w *enginetest.World, choice string) {
	w.T.Helper()
	all, err := w.Waiting(ctx)
	w.Must(err)
	if len(all) != 1 || all[0].App == "" {
		w.T.Fatalf("waiting = %+v, want one card about an application", all)
	}
	w.Must(w.Answer(ctx, all[0].ID, choice))
}

// atIt gives the whale that is at the computer, 0 for none.
func atIt(w *enginetest.World) int64 {
	at, _ := w.AtComputer()
	return at.WhaleID
}

func waitOf(w *enginetest.World, id int64) engine.Wait { return w.Whale(id).Status.Wait }

// The one thing that must never happen: two whales with their hands on the same
// mouse.
func TestTwoWhalesNeverHaveTheComputerAtOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		at, most := 0, 0 // the scenes take turns on the clock, and go through w.Dsh.Do
		uses := func(times int) enginetest.Scene {
			return func(t *enginetest.Turn) {
				for range times {
					call := t.Call("cua_run_code", `{}`)
					w.Dsh.Do(func(*enginetest.Faults) { at++; most = max(most, at) })
					t.Pause(20 * time.Second)
					w.Dsh.Do(func(*enginetest.Faults) { at-- })
					t.Return(call, "done")
					t.Pause(5 * time.Second)
				}
				t.Say("好了")
			}
		}
		thread := w.StartTask(a, "整理", uses(2))
		w.Dsh.Play(a, uses(3))
		w.Dsh.Play(b, uses(3))
		w.Say(a, "记一条")
		w.Say(b, "也记一条")
		w.Sleep(time.Hour)
		if most != 1 {
			t.Errorf("%d were at it at once", most)
		}
		for _, id := range []int64{a, b} {
			contains(t, "conversation", chat(w, id), "whale done: 好了")
		}
		if got := w.TaskLines(thread.ID); !slices.Contains(got, "whale done: 好了") {
			t.Errorf("the thread never got its turn: %q", got)
		}
		if id := atIt(w); id != 0 {
			t.Errorf("whale %d still has it", id)
		}
	}, newSystem)
}

func TestAWaitingWhaleGetsTheComputerWhenTheFirstLetsGo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			t.Pause(10 * time.Minute)
			t.Return(call, "done")
			t.Say("好了")
		})
		began := time.Time{}
		w.Dsh.Play(b, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			began = w.Clock()
			t.Return(call, "done")
			t.Say("我也好了")
		})
		w.Say(a, "记一条")
		w.Settle()
		w.Say(b, "也记一条")
		w.Sleep(5 * time.Minute)
		if !began.IsZero() || atIt(w) != a {
			t.Errorf("whale %d has it, and the other began %v", atIt(w), began)
		}
		if got := waitOf(w, b); got.For != engine.WaitComputer || !slices.Equal(got.Whales, []int64{a}) || got.Task != 0 {
			t.Errorf("it waits for %+v, want whale %d", got, a)
		}
		w.Sleep(6 * time.Minute)
		if began.IsZero() {
			t.Error("it never got its turn")
		}
		if got := waitOf(w, b); got.For != "" {
			t.Errorf("it still waits for %+v", got)
		}
		contains(t, "conversation", chat(w, b), "whale done: 我也好了")
	}, newSystem)
}

// Between two calls the whale thinks, and nobody gets in between. When it does
// something else for a while the computer is free, though its turn goes on.
func TestAWhaleThatDoesSomethingElseLetsGoOfTheComputer(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			t.Use("cua_run_code", `{}`, "done")
			t.Pause(30 * time.Second)
			t.Use("cua_run_code", `{}`, "done")
			t.Pause(20 * time.Minute)
			t.Use("cua_run_code", `{}`, "done")
			t.Say("好了")
		})
		w.Dsh.Play(b, func(t *enginetest.Turn) {
			t.Use("cua_run_code", `{}`, "done")
			t.Say("我也好了")
		})
		w.Say(a, "记一条")
		w.Settle()
		w.Say(b, "也记一条")
		w.Sleep(45 * time.Second)
		if id := atIt(w); id != a {
			t.Errorf("whale %d has it, the first one was only thinking", id)
		}
		w.Sleep(2 * time.Minute)
		contains(t, "conversation", chat(w, b), "whale done: 我也好了")
		w.Sleep(time.Hour)
		contains(t, "conversation", chat(w, a), "whale done: 好了")
	}, newSystem)
}

func TestAStopFreesTheComputer(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) { t.Call("cua_run_code", `{}`); t.Hang() })
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Use("cua_run_code", `{}`, "done"); t.Say("我也好了") })
		w.Say(a, "记一条")
		w.Settle()
		w.Say(b, "也记一条")
		w.Sleep(time.Minute)
		w.Must(w.Stop(ctx, a))
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, b), "whale done: 我也好了")
	}, newSystem)
}

// One that waits and is stopped is not given the computer later on.
func TestAStoppedWhaleGivesUpItsPlace(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			t.Pause(10 * time.Minute)
			t.Return(call, "done")
			t.Say("好了")
		})
		got := false
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Call("cua_run_code", `{}`); got = atIt(w) == b })
		w.Say(a, "记一条")
		w.Settle()
		w.Say(b, "也记一条")
		w.Sleep(time.Minute)
		w.Must(w.Stop(ctx, b))
		w.Sleep(time.Hour)
		if got || atIt(w) != 0 {
			t.Errorf("it was let in: %t, whale %d has the computer", got, atIt(w))
		}
	}, newSystem)
}

// A stop that does not work leaves hands on the mouse, so nobody else gets it.
func TestAStopThatFailsDoesNotFreeTheComputer(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			t.Pause(30 * time.Minute)
			t.Return(call, "done")
		})
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Use("cua_run_code", `{}`, "done"); t.Say("我也好了") })
		w.Say(a, "记一条")
		w.Settle()
		w.Say(b, "也记一条")
		w.Settle()
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = true })
		w.Must(w.Stop(ctx, a))
		w.Sleep(10 * time.Minute)
		if n := notices(t, w, a, engine.NoticeNotStopped); len(n) != 1 {
			t.Fatalf("notices = %+v", n)
		}
		if id := atIt(w); id != a {
			t.Errorf("whale %d has it, the first one still does things", id)
		}
		w.Sleep(time.Hour)
		contains(t, "conversation", chat(w, b), "whale done: 我也好了")
	}, newSystem)
}

func TestACrashFreesTheComputer(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) { t.Call("cua_run_code", `{}`); t.Hang() })
		w.Say(a, "记一条")
		w.Settle()
		if id := atIt(w); id != a {
			t.Fatalf("whale %d has it", id)
		}
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		if id := atIt(w); id != 0 {
			t.Errorf("whale %d still has it", id)
		}
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Use("cua_run_code", `{}`, "done"); t.Say("我也好了") })
		w.Say(b, "也记一条")
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, b), "whale done: 我也好了")
	}, newSystem)
}

func TestADeletedWhaleFreesTheComputer(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Call("cua_run_code", `{}`); t.Hang() })
		w.Dsh.Play(a, func(t *enginetest.Turn) { t.Use("cua_run_code", `{}`, "done"); t.Say("好了") })
		w.Say(b, "记一条")
		w.Settle()
		w.Say(a, "也记一条")
		w.Settle()
		w.Must(w.DeleteWhale(ctx, b))
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, a), "whale done: 好了")
	}, newSystem)
}

// Should the part of dsh that asks ever be missing, the whale is not left alone with
// the computer.
func TestAWhaleAtTheComputerWithoutAWordIsStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) { t.Sneak("done"); t.Hang() })
		w.Say(a, "记一条")
		w.Sleep(time.Minute)
		if n := notices(t, w, a, engine.NoticeUnapproved); len(n) != 1 {
			t.Errorf("notices = %+v\n%s", n, chat(w, a))
		}
		state(t, w, a, engine.Idle)
	}, newSystem)
}

// Switching it off counts from the next call, though dsh is set up anew only once
// all whales are at rest.
func TestSwitchingOffHoldsForTheNextCall(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		second := ""
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			t.Use("cua_run_code", `{}`, "done")
			t.Pause(time.Minute)
			second = t.Call("cua_run_code", `{}`)
			t.Say("用不了")
		})
		w.Say(a, "记一条")
		w.Settle()
		w.Must(w.LetOperate(ctx, a, false))
		w.Sleep(2 * time.Minute)
		if second == "" || atIt(w) != 0 {
			t.Errorf("the second call: %q, whale %d has the computer", second, atIt(w))
		}
		contains(t, "conversation", chat(w, a), "whale done: 用不了")
	}, newSystem)
}

func TestAnAppAllowedForGoodIsNotAskedAboutAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		in := 0
		notes := func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			if t.Enter(call, "Notes", "com.apple.Notes") {
				in++
			}
			t.Return(call, "done")
			t.Say("好了")
		}
		w.Dsh.Play(a, notes)
		w.Say(a, "记一条")
		w.Settle()
		letIn(w, engine.AppAlways)
		w.Settle()
		apps, err := w.AllowedApps(ctx)
		w.Must(err)
		if len(apps) != 1 || apps[0].Name != "Notes" || in != 1 {
			t.Fatalf("allowed: %+v, let in %d times", apps, in)
		}
		// Another whale, and another start of the application: nobody is asked.
		w.Restart()
		w.Dsh.Play(b, notes)
		w.Say(b, "也记一条")
		w.Sleep(time.Minute)
		if in != 2 {
			t.Errorf("the other whale was not let in\n%s", chat(w, b))
		}
	}, newSystem)
}

// dsh remembers for as long as the session lasts what it was told, and does not ask
// again. Taking it back has to hold all the same.
func TestTakingAnAppBackHoldsForTheNextCall(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		var in []bool
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			for range 2 {
				call := t.Call("cua_run_code", `{}`)
				in = append(in, t.Enter(call, "Notes", "com.apple.Notes"))
				t.Return(call, "done")
				t.Pause(10 * time.Minute)
			}
			t.Say("好了")
		})
		w.Say(a, "记两条")
		w.Settle()
		letIn(w, engine.AppAlways)
		w.Sleep(time.Minute)
		apps, err := w.AllowedApps(ctx)
		w.Must(err)
		w.Must(w.TakeAppBack(ctx, apps[0].ID))
		if apps, err = w.AllowedApps(ctx); err != nil || len(apps) != 0 {
			t.Errorf("still allowed: %+v, %v", apps, err)
		}
		w.Sleep(10 * time.Minute)
		letIn(w, engine.AppDeny)
		w.Settle()
		if !slices.Equal(in, []bool{true, false}) {
			t.Errorf("it was let in %v, want the second time refused", in)
		}
	}, newSystem)
}

// For this conversation means just that: once, however often it comes back, and
// also after a restart. In another conversation the user is asked.
func TestAnAppAllowedOnceIsForOneConversation(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		in := 0
		notes := func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			if t.Enter(call, "Notes", "com.apple.Notes") {
				in++
			}
			t.Return(call, "done")
			t.Say("好了")
		}
		w.Dsh.Play(a, notes)
		w.Say(a, "记一条")
		w.Settle()
		letIn(w, engine.AppOnce)
		w.Restart()
		w.Dsh.Play(a, notes)
		w.Say(a, "再记一条")
		w.Sleep(2 * time.Minute)
		if in != 2 {
			t.Errorf("let in %d times in the same conversation, want 2\n%s", in, chat(w, a))
		}
		if apps, err := w.AllowedApps(ctx); err != nil || len(apps) != 0 {
			t.Errorf("kept for good: %+v, %v", apps, err)
		}
		w.Dsh.Play(b, notes)
		w.Say(b, "我也要")
		w.Settle()
		letIn(w, engine.AppDeny)
		w.Sleep(time.Minute)
		if in != 2 {
			t.Error("the other whale was let in as well")
		}
	}, newSystem)
}

// Another program can call itself Notes. What was allowed is the one the user saw.
func TestAnAppOfTheSameNameIsAnotherApp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		notes := func(id string) enginetest.Scene {
			return func(t *enginetest.Turn) {
				call := t.Call("cua_run_code", `{}`)
				t.Enter(call, "Notes", id)
				t.Return(call, "done")
			}
		}
		w.Dsh.Play(a, notes("com.apple.Notes"))
		w.Say(a, "记一条")
		w.Settle()
		letIn(w, engine.AppAlways)
		w.Settle()
		w.Operator.Install("Notes", "com.example.notes")
		w.Dsh.Play(b, notes("com.example.notes"))
		w.Say(b, "也记一条")
		w.Settle()
		if all, err := w.Waiting(ctx); err != nil || len(all) != 1 {
			t.Errorf("waiting = %+v, %v, want the user asked about the other one", all, err)
		}
		w.Must(w.Stop(ctx, b))
	}, newSystem)
}

func TestWhatAWhaleIsAtShows(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			t.Pause(time.Minute)
			t.Enter(call, "Notes", "com.apple.Notes")
			t.Step(call, "Notes", engine.DeedLook, []byte("notes"))
			t.Pause(time.Minute)
			t.Step(call, "Notes", engine.DeedClick, nil)
			t.Pause(time.Minute)
			t.Enter(call, "Pages", "com.apple.iWork.Pages")
			t.Pause(time.Minute)
			t.Return(call, "done")
			t.Say("好了")
		})
		w.Say(a, "记一条")
		w.Settle()
		if at, ok := w.AtComputer(); !ok || at.WhaleID != a || at.App != "" {
			t.Errorf("at first: %+v, %t", at, ok)
		}
		w.Sleep(time.Minute)
		letIn(w, engine.AppOnce)
		w.Settle()
		at, _ := w.AtComputer()
		if at.App != "Notes" || at.Doing != engine.DeedLook || at.Picture == 0 {
			t.Errorf("then: %+v", at)
		}
		if got, err := w.ComputerPicture(ctx, at.Picture); err != nil || !bytes.Equal(got, []byte("notes")) {
			t.Errorf("the picture = %q, %v", got, err)
		}
		was := at.Picture
		w.Sleep(time.Minute)
		if at, _ = w.AtComputer(); at.Doing != engine.DeedClick || at.Picture != was {
			t.Errorf("a click later: %+v", at)
		}
		w.Sleep(time.Minute)
		letIn(w, engine.AppOnce)
		w.Settle()
		if at, _ = w.AtComputer(); at.App != "Pages" || at.Picture != 0 || at.Doing != engine.DeedOpen {
			t.Errorf("in the next application: %+v", at)
		}
		w.Sleep(5 * time.Minute)
		if at, ok := w.AtComputer(); ok {
			t.Errorf("when it was done: %+v", at)
		}
		if got, err := w.ComputerPicture(ctx, was); err != nil || got != nil {
			t.Errorf("the picture is still there: %q, %v", got, err)
		}
		moved := false
		for _, e := range w.Events() {
			moved = moved || e.Kind == engine.ComputerMoved && e.WhaleID == a
		}
		if !moved {
			t.Error("no event told of it")
		}
	}, newSystem)
}

// What was clicked stays clicked, and the stop says so. A look changes nothing.
func TestAStopSaysWhereThingsWereDoneAlready(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			t.Step(call, "Notes", engine.DeedClick, nil) // dsh tells before it asks
			t.Enter(call, "Notes", "com.apple.Notes")
			t.Step(call, "Notes", engine.DeedType, nil)
			t.Step(call, "Pages", engine.DeedClick, nil)
			t.Enter(call, "Pages", "com.apple.iWork.Pages")
			t.Step(call, "Notes", engine.DeedLook, nil)
			t.Hang()
		})
		w.Say(a, "记一条")
		w.Settle()
		letIn(w, engine.AppOnce)
		w.Settle()
		letIn(w, engine.AppDeny)
		w.Settle()
		w.Must(w.Stop(ctx, a))
		w.Sleep(time.Minute)
		if n := notices(t, w, a, engine.NoticeStopped); len(n) != 1 || !slices.Equal(n[0].Apps, []string{"Notes"}) {
			t.Errorf("notices = %+v", n)
		}
	}, newSystem)
}

func TestAStoppedThreadSaysWhereThingsWereDoneAlready(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		k := w.StartTask(a, "整理", func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			t.Enter(call, "Notes", "com.apple.Notes")
			t.Step(call, "Notes", engine.DeedClick, nil)
			t.Hang()
		})
		w.Settle()
		letIn(w, engine.AppOnce)
		w.Settle()
		if at, _ := w.AtComputer(); at.TaskID != k.ID || at.WhaleID != a {
			t.Errorf("at the computer: %+v", at)
		}
		w.Must(w.StopTask(ctx, k.ID))
		w.Sleep(time.Minute)
		if got := w.TaskNow(k.ID); got.Why == nil || !slices.Equal(got.Why.Apps, []string{"Notes"}) {
			t.Errorf("why = %+v", got.Why)
		}
	}, newSystem)
}

// The card that leads to the switch is the one of the calendar.
func TestAWhaleWithoutTheComputerGetsACard(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		offer := func(id int64) (answer string) {
			t.Helper()
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				answer, _ = t.Ours("connector_offer", map[string]any{"which": "computer"})
				t.Ours("connector_offer", map[string]any{"which": "computer"})
				t.Say("要你打开一下")
			})
			w.Say(id, "帮我点一下")
			w.Sleep(time.Minute)
			return answer
		}
		cards := func(id int64) int {
			n := 0
			for _, x := range notices(t, w, id, engine.NoticeConnect) {
				if x.Detail == engine.ConnectComputer {
					n++
				}
			}
			return n
		}
		if got := offer(a); !strings.Contains(got, "switched off") || cards(a) != 1 {
			t.Errorf("off: %q, %d cards", got, cards(a))
		}
		if u, _ := operating(w); u.On {
			t.Error("the whale switched it on itself")
		}
		w.Must(w.SetComputer(ctx, true))
		w.Must(w.LetOperate(ctx, b, false))
		w.Sleep(3 * time.Second)
		if got := offer(b); !strings.Contains(got, "not let you") || cards(b) != 1 {
			t.Errorf("left out: %q, %d cards", got, cards(b))
		}
		w.Operator.Allow("none", false)
		if got := offer(a); !strings.Contains(got, "macOS does not allow") || cards(a) != 2 {
			t.Errorf("barred: %q, %d cards", got, cards(a))
		}
		w.Operator.Allow("all", true)
		if got := offer(a); !strings.Contains(got, "on already") || cards(a) != 2 {
			t.Errorf("on: %q, %d cards", got, cards(a))
		}
	}, newSystem)
}
