package engine_test

import (
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

const dragging = `{"code":"await win.drag(a, b, { useSystemInput: true })","description":"把第三页拖到最前面，后台拖不动"}`

// drags moves something with the user's own mouse, in an application it is let into
// first. done counts the times it did.
func drags(done *int) enginetest.Scene {
	return func(t *enginetest.Turn) {
		call := t.Call("cua_run_code", dragging)
		if t.Enter(call, "Pages", "com.apple.iWork.Pages") && t.Reach(call, "Pages", "com.apple.iWork.Pages", engine.DeedDrag) {
			*done++
		}
		t.Pause(time.Minute)
		t.Return(call, "done")
		t.Say("好了")
	}
}

// pointerCard gives the one card there is, which has to be about the user's mouse and
// keyboard.
func pointerCard(w *enginetest.World) engine.Ask {
	w.T.Helper()
	all, err := w.Waiting(ctx)
	w.Must(err)
	if len(all) != 1 || !all[0].Pointer {
		w.T.Fatalf("waiting = %+v, want one card about the mouse and the keyboard", all)
	}
	return all[0]
}

func nothingWaits(w *enginetest.World) {
	w.T.Helper()
	if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
		w.T.Errorf("waiting = %+v, %v, want nothing", all, err)
	}
}

// Nothing is done with the user's own mouse and keyboard while the card is open, and
// silence is no yes however long it lasts. A yes is for that conversation, for as long
// as dsh has it open, and dsh asking once more by itself does not bother the user.
func TestTheUsersMouseIsUsedOnlyAfterAYes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := operators(w)
		done := 0
		w.Dsh.Play(a, drags(&done))
		w.Say(a, "把第三页挪到最前面")
		w.Settle()
		letIn(w, engine.AppAlways)
		w.Sleep(3 * time.Hour)
		card := pointerCard(w)
		if card.App != "Pages" || card.WhaleID != a || card.Text != "把第三页拖到最前面，后台拖不动" || card.Status != approval.Pending {
			t.Errorf("card = %+v", card)
		}
		if got := []engine.Choice{{Label: engine.AppOnce}, {Label: engine.AppDeny}}; !slices.Equal(card.Choices, got) {
			t.Errorf("choices = %+v, want no way to agree for good", card.Choices)
		}
		if at, _ := w.AtComputer(); done != 0 || at.Pointer || at.App != "Pages" || at.Doing != engine.DeedOpen {
			t.Errorf("without an answer it was done %d times, at %+v", done, at)
		}
		w.Must(w.Answer(ctx, card.ID, engine.AppOnce))
		w.Settle()
		if at, _ := w.AtComputer(); done != 1 || !at.Pointer || at.Doing != engine.DeedDrag {
			t.Errorf("after a yes it was done %d times, at %+v", done, at)
		}
		nothingWaits(w)
		w.Sleep(61 * time.Second)
		if at, _ := w.AtComputer(); at.Pointer {
			t.Errorf("when the call was over: %+v", at)
		}

		w.Dsh.Play(a, drags(&done))
		w.Say(a, "再挪一页")
		w.Settle()
		nothingWaits(w)
		if done != 2 {
			t.Errorf("done %d times, want again without a card", done)
		}
		w.Sleep(5 * time.Minute)

		// Another whale, and the same one after dsh was started again.
		w.Dsh.Play(b, drags(&done))
		w.Say(b, "也挪一页")
		w.Settle()
		w.Must(w.Answer(ctx, pointerCard(w).ID, engine.AppDeny))
		w.Sleep(5 * time.Minute)
		w.Restart()
		w.Dsh.Play(a, drags(&done))
		w.Say(a, "接着挪")
		w.Settle()
		w.Must(w.Answer(ctx, pointerCard(w).ID, engine.AppDeny))
		w.Sleep(5 * time.Minute)
		if done != 2 {
			t.Errorf("done %d times, want none after a no", done)
		}
		contains(t, "conversation", chat(w, a), "whale done: 好了")
	}, newSystem)
}

// A no is told to the whale and leaves nothing behind that a stop would have to own up
// to.
func TestANoToTheMouseLeavesNothingDone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", dragging)
			t.Enter(call, "Pages", "com.apple.iWork.Pages")
			if t.Reach(call, "Pages", "com.apple.iWork.Pages", engine.DeedDrag) {
				w.T.Error("it was done after a no")
			}
			t.Hang()
		})
		w.Say(a, "把第三页挪到最前面")
		w.Settle()
		letIn(w, engine.AppOnce)
		w.Settle()
		w.Must(w.Deny(ctx, pointerCard(w).ID))
		w.Settle()
		if at, ok := w.AtComputer(); !ok || at.Pointer || at.Doing != engine.DeedOpen {
			t.Errorf("at the computer: %+v, %t", at, ok)
		}
		w.Must(w.Stop(ctx, a))
		w.Sleep(time.Minute)
		if n := notices(t, w, a, engine.NoticeStopped); len(n) != 1 || len(n[0].Apps) != 0 {
			t.Errorf("notices = %+v, want one that names no application", n)
		}
	}, newSystem)
}

// Once nobody waits for the answer any more the card is gone, and a late yes counts for
// nothing.
func TestTheCardAboutTheMouseIsTakenBack(t *testing.T) {
	for name, end := range map[string]func(w *enginetest.World, whale int64){
		"stopped":  func(w *enginetest.World, whale int64) { w.Must(w.Stop(ctx, whale)) },
		"dsh died": func(w *enginetest.World, _ int64) { w.Dsh.Crash() },
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				a, _ := operators(w)
				done := 0
				w.Dsh.Play(a, drags(&done))
				w.Say(a, "把第三页挪到最前面")
				w.Settle()
				letIn(w, engine.AppAlways)
				w.Settle()
				card := pointerCard(w)
				end(w, a)
				w.Sleep(time.Minute)
				nothingWaits(w)
				if err := w.Answer(ctx, card.ID, engine.AppOnce); err == nil {
					t.Error("a late yes was taken")
				}
				w.Dsh.Play(a, drags(&done))
				w.Say(a, "再来")
				w.Settle()
				if again := pointerCard(w); done != 0 || again.ID == card.ID {
					t.Errorf("done %d times, card %d again", done, again.ID)
				}
				w.Must(w.Stop(ctx, a))
			}, newSystem)
		})
	}
}

// The chat and each thread are conversations of their own.
func TestAThreadAsksForTheMouseItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		done := 0
		w.Dsh.Play(a, drags(&done))
		w.Say(a, "把第三页挪到最前面")
		w.Settle()
		letIn(w, engine.AppAlways)
		w.Settle()
		w.Must(w.Answer(ctx, pointerCard(w).ID, engine.AppOnce))
		w.Sleep(10 * time.Minute)
		k := w.StartTask(a, "整理", drags(&done))
		w.Settle()
		if card := pointerCard(w); card.TaskID != k.ID || done != 1 {
			t.Errorf("card = %+v, done %d times", card, done)
		}
		w.Must(w.StopTask(ctx, k.ID))
	}, newSystem)
}

// When only dsh asks, the user is asked too, though nobody knows where it is to be.
func TestDshAskingAboutTheMouseIsAskedOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		got := true
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			got = t.AskPointer(call)
			t.Return(call, "done")
		})
		w.Say(a, "挪一下")
		w.Settle()
		if card := pointerCard(w); card.App != "" || card.Text != "" {
			t.Errorf("card = %+v", card)
		} else {
			w.Must(w.Answer(ctx, card.ID, engine.AppDeny))
		}
		w.Settle()
		if got {
			t.Error("dsh was told yes")
		}
	}, newSystem)
}

// If the mouse was used though nobody said yes, something between us and dsh is broken.
func TestAWhaleThatUsesTheMouseWithoutAWordIsStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, _ := operators(w)
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			call := t.Call("cua_run_code", `{}`)
			t.Enter(call, "Pages", "com.apple.iWork.Pages")
			t.Reached(call, "Pages", engine.DeedClick)
			t.Pause(time.Hour)
			w.T.Error("it went on")
		})
		w.Say(a, "挪一下")
		w.Settle()
		letIn(w, engine.AppOnce)
		w.Sleep(time.Minute)
		if n := notices(t, w, a, engine.NoticeUnapproved); len(n) != 1 {
			t.Errorf("notices = %+v", n)
		}
	}, newSystem)
}
