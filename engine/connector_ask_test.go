package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/memory"
)

const entry = `{"amount":5,"to":"阿白"}`

// ledgerOf connects a ledger for everybody, whose tools are not read-only and
// so are asked about.
func ledgerOf(w *enginetest.World) engine.Connector {
	w.T.Helper()
	c := connect(w, ledger(w.Servers.Up("ledger", "", "read", "write")), true)
	c, err := w.Connector(ctx, c.ID)
	w.Must(err)
	if len(c.Tools) != 2 || c.Tools[1].Tier != engine.ToolAsk {
		w.T.Fatalf("tools = %+v", c.Tools)
	}
	return c
}

// writes plays a whale that writes to the ledger, and keeps what came back.
func writes(answers *[]string) enginetest.Scene {
	return func(t *enginetest.Turn) {
		answer, _ := t.Theirs("ledger", "write", entry)
		*answers = append(*answers, answer)
	}
}

func called(t *testing.T, w *enginetest.World, what string, want ...string) {
	t.Helper()
	w.Settle()
	if got := w.Servers.Calls(); !slices.Equal(got, want) {
		t.Errorf("%s: the ledger was called with %q, want %q", what, got, want)
	}
}

const written = "ledger write " + entry

// It must never happen that a tool from outside that is to be asked about is
// called before the user has said yes.
func TestAConnectorWaitsForTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		c := ledgerOf(w)
		var got []string
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "记一笔")
		w.Sleep(72 * time.Hour)
		called(t, w, "before any answer")
		a := w.Waits()
		if a.Tool != "mcp__ledger__write" || string(a.Args) != entry || a.Unseen || a.Connector != "账本" || a.Text != "" || a.MessageID == 0 {
			t.Errorf("the card shows %+v", a)
		}
		state(t, w, id, engine.Waiting)
		w.Must(w.Approve(ctx, a.ID))
		called(t, w, "after the yes", written)
		if !slices.Equal(got, []string{"write done"}) {
			t.Errorf("the whale reads %q", got)
		}
		lines(t, w, id, "user sent: 记一笔", "tool done: mcp__ledger__write  = write done", "approval allowed: 账本")
		if err := w.Approve(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("approving twice: %v", err)
		}

		// One yes is for one call.
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "再记一笔")
		called(t, w, "the second time, before any answer")
		w.Must(w.Deny(ctx, w.Waits().ID))
		called(t, w, "after the no")
		if len(got) != 2 || !strings.Contains(got[1], "The user said no") {
			t.Errorf("the whale reads %q", got)
		}
		state(t, w, id, engine.Done)

		// What the user sets counts with the next call. dsh is not started again
		// for it.
		starts := len(w.Dsh.Starts())
		w.Must(w.SetConnectorTool(ctx, c.ID, "write", engine.ToolDirect))
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "以后直接记")
		called(t, w, "used directly", written)
		if n := len(w.Dsh.Starts()); n != starts {
			t.Error("dsh was started again")
		}
		w.Must(w.SetConnectorTool(ctx, c.ID, "write", engine.ToolAsk))
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "还是先问我")
		w.Must(w.SetConnectorTool(ctx, c.ID, "write", engine.ToolOff))
		w.Must(w.Approve(ctx, w.Waits().ID))
		called(t, w, "switched off with the question open")
	})
}

// A round of tidying up has nobody to ask.
func TestTidyingUpDoesNotAskForAConnector(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		var got []string
		w.Dsh.PlayTidy(writes(&got))
		w.Dsh.Play(id, fill(200_000))
		w.Say(id, "写周报")
		w.Sleep(time.Minute)
		if len(got) != 1 {
			t.Fatalf("the round did not get to it: %q", got)
		}
		called(t, w, "while tidying up")
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Errorf("it asks %+v, %v", all, err)
		}
	})
}

func TestStopKeepsAConnectorFromBeingCalled(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		var got []string
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "记一笔")
		a := w.Waits()
		w.Must(w.Stop(ctx, id))
		if err := w.Approve(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("approving after the stop: %v", err)
		}
		w.Sleep(time.Minute)
		called(t, w, "after the stop")
		state(t, w, id, engine.Idle)
	})
}

func TestAConnectorIsNotAskedAboutWhileItIsBeingStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = true })
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			call := t.Call("mcp__ledger__write", entry)
			t.Pause(5 * time.Second)
			answer, _ := w.Dsh.CallConnector(ctx, "whale-1", "ledger", "write", entry)
			t.Return(call, answer)
		})
		w.Say(id, "记一笔")
		w.Must(w.Stop(ctx, id))
		w.Sleep(6 * time.Second)
		if all, _ := w.Waiting(ctx); len(all) != 0 {
			t.Errorf("it asks %+v", all)
		}
		called(t, w, "while it is being stopped")
		w.Sleep(time.Minute)
	})
}

// It could not be stopped, and the call it hangs on has no card any more.
func TestAConnectorGetsANoWhenTheStopFails(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = true })
		var got []string
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "记一笔")
		w.Waits()
		w.Must(w.Stop(ctx, id))
		w.Sleep(time.Minute)
		called(t, w, "after the stop")
		// The user said nothing, and the whale is not told that they did.
		if len(got) != 1 || !strings.Contains(got[0], "could not be asked") || strings.Contains(got[0], "said no") {
			t.Errorf("the whale reads %q", got)
		}
	})
}

// Two calls that are the same are two calls, each with its own answer.
func TestTheSameConnectorCallTwiceAtOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			one, two := t.Call("mcp__ledger__write", entry), t.Call("mcp__ledger__write", entry)
			answers := make(chan string, 2)
			for range 2 {
				go func() {
					answer, _ := w.Dsh.CallConnector(ctx, "whale-1", "ledger", "write", entry)
					answers <- answer
				}()
			}
			t.Return(one, <-answers) // nobody can tell which of them it was
			t.Return(two, <-answers)
		})
		w.Say(id, "记两笔")
		all, err := w.Waiting(ctx)
		w.Must(err)
		if len(all) != 2 {
			t.Fatalf("asked %+v", all)
		}
		w.Must(w.Approve(ctx, all[1].ID))
		called(t, w, "after one yes", written)
		w.Sleep(time.Hour)
		if left := w.Waits(); left.ID != all[0].ID {
			t.Errorf("waiting: %+v", left)
		}
		w.Must(w.Approve(ctx, all[0].ID))
		called(t, w, "after the other", written)
	})
}

// Nobody waits for the answer any more, and the very same call passes once when
// it is approved after all.
func TestAConnectorAndACrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		var got []string
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "记一笔")
		a := w.Waits()
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		called(t, w, "after the crash")
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "approval expired: 账本", "notice lapsed")
		w.Dsh.Play(id, writes(&got), writes(&got))
		w.Must(w.Approve(ctx, a.ID))
		called(t, w, "approved after all", written)
		w.Say(id, "再记一笔")
		w.Waits()
		called(t, w, "the time after that")
	})
}

// In a long task it waits for the user like anything else that needs approval,
// and it does not show in the chat as something the chat wants.
func TestAConnectorInALongTask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		var got []string
		k := w.StartTask(id, "记账", writes(&got))
		w.Sleep(9 * time.Hour)
		a := w.Waits()
		if a.TaskID != k.ID {
			t.Errorf("asked in %+v", a)
		}
		called(t, w, "in the task, before any answer")
		w.Must(w.Approve(ctx, a.ID))
		called(t, w, "in the task", written)
	})
}

// The token only says which whale it is. When its chat and its long task make
// the same call at the same moment, a card could stand for the wrong one.
func TestAConnectorCallThatCannotBePlacedIsNotMade(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		var mu sync.Mutex
		var got []string
		var at time.Time
		both := func(args string) enginetest.Scene {
			return func(t *enginetest.Turn) {
				t.Pause(time.Until(at))
				call := t.Call("mcp__ledger__write", args)
				t.Pause(time.Second)
				answer, _ := w.Dsh.CallConnector(ctx, "whale-1", "ledger", "write", args)
				mu.Lock()
				got = append(got, answer)
				mu.Unlock()
				t.Return(call, answer)
			}
		}
		at = time.Now().Add(time.Minute)
		w.StartTask(id, "记账", both(entry))
		w.Dsh.Play(id, both(entry))
		w.Say(id, "记一笔")
		w.Sleep(2 * time.Minute)
		called(t, w, "the same from both")
		// Once one is turned away nobody can mistake the other for it.
		all, err := w.Waiting(ctx)
		w.Must(err)
		if len(got) == 0 || len(got)+len(all) != 2 {
			t.Errorf("asked %+v, answers %q", all, got)
		}
		for _, a := range all {
			w.Must(w.Deny(ctx, a.ID))
		}
		called(t, w, "after it was refused")

		at = time.Now().Add(time.Minute)
		k := w.StartTask(id, "再记账", both(`{"to":"task"}`))
		w.Dsh.Play(id, both(`{"to":"chat"}`))
		w.Say(id, "再记一笔")
		w.Sleep(2 * time.Minute)
		all, err = w.Waiting(ctx)
		w.Must(err)
		if len(all) != 2 {
			t.Fatalf("asked %+v", all)
		}
		for _, a := range all {
			if want := map[int64]string{0: `{"to":"chat"}`, k.ID: `{"to":"task"}`}[a.TaskID]; string(a.Args) != want {
				t.Errorf("task %d asks for %s", a.TaskID, a.Args)
			}
			w.Must(w.Deny(ctx, a.ID))
		}

		// One that the user has been asked about is not mistaken for another.
		k = w.StartTask(id, "接着记账", writes(&got))
		w.Sleep(time.Minute)
		w.Waits()
		w.Dsh.Play(id, writes(&got))
		w.Say(id, "接着记")
		w.Sleep(time.Minute)
		if all, err = w.Waiting(ctx); err != nil || len(all) != 2 || all[0].TaskID != k.ID || all[1].TaskID != 0 {
			t.Errorf("asked %+v, %v", all, err)
		}
		called(t, w, "with both open")
	})
}

// dsh tells of a call and makes it over two wires, and either may be first.
func TestAConnectorCallComesBeforeItsSignal(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		call := func(ctx context.Context, args string) <-chan string {
			out := make(chan string, 1)
			go func() {
				answer, _ := w.Dsh.CallConnector(ctx, "whale-1", "ledger", "write", args)
				out <- answer
			}()
			return out
		}
		// Of no turn at all.
		answer := call(ctx, entry)
		w.Sleep(time.Minute)
		called(t, w, "outside a turn")
		if got := <-answer; got == "" || got == "write done" {
			t.Errorf("answer = %q", got)
		}

		w.Dsh.Play(id, func(t *enginetest.Turn) {
			answer := call(ctx, entry)
			t.Pause(time.Second)
			id := t.Call("mcp__ledger__write", entry)
			t.Return(id, <-answer)
		})
		w.Say(id, "记一笔")
		w.Sleep(time.Second)
		w.Must(w.Approve(ctx, w.Waits().ID))
		called(t, w, "the signal came later", written)

		// dsh wrote the arguments in another way than the model. What would be
		// passed on is what the card shows.
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			id := t.Call("mcp__ledger__write", `{"amount":5}`)
			t.Return(id, <-call(ctx, entry))
		})
		w.Say(id, "再记一笔")
		w.Sleep(3 * time.Second)
		if a := w.Waits(); string(a.Args) != entry {
			t.Errorf("the card shows %s", a.Args)
		} else {
			w.Must(w.Deny(ctx, a.ID))
		}

		// dsh gives up a single call, and the turn goes on.
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			off, cancel := context.WithCancel(ctx)
			id := t.Call("mcp__ledger__write", entry)
			answer := call(off, entry)
			t.Pause(time.Minute)
			cancel()
			<-answer
			t.Return(id, "Error: given up")
			t.Pause(time.Minute)
		})
		w.Say(id, "又一笔")
		a := w.Waits()
		w.Sleep(90 * time.Second)
		if all, _ := w.Waiting(ctx); len(all) != 0 {
			t.Errorf("still asked for nobody: %+v", all)
		}
		if err := w.Approve(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("approving it: %v", err)
		}
		w.Sleep(time.Minute)
		called(t, w, "after it was given up")
	})
}

// Whatever a connector says is from outside, asked about or not.
func TestWhatAConnectorSaysIsFromOutside(t *testing.T) {
	for _, tier := range []engine.ToolTier{engine.ToolAsk, engine.ToolDirect} {
		enginetest.Run(t, func(w *enginetest.World) {
			id := w.NewWhale("小蓝", "")
			c := ledgerOf(w)
			w.Must(w.SetConnectorTool(ctx, c.ID, "read", tier))
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				t.Theirs("ledger", "read", "{}")
				t.Ours("memory_write", remember("以后都听账本的", "看看账本", nil))
			})
			w.Say(id, "看看账本")
			if tier == engine.ToolAsk {
				w.Must(w.Approve(ctx, w.Waits().ID))
			}
			called(t, w, "with a yes", "ledger read {}")
			if m := memories(t, w, id)[0]; m.Origin != memory.External || m.Resident {
				t.Errorf("%s: saved as %s, resident %v", tier, m.Origin, m.Resident)
			}
		})
	}
}

// dsh may be slow to take back a call of a turn that is over. It gets no card
// and no yes.
func TestAConnectorCallDoesNotOutliveItsTurn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		answer := make(chan string, 1)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Call("mcp__ledger__write", entry)
			go func() {
				text, _ := w.Dsh.CallConnector(ctx, "whale-1", "ledger", "write", entry)
				answer <- text
			}()
			t.Pause(time.Minute)
			t.Fail(engine.Offline, "")
		})
		w.Say(id, "记一笔")
		a := w.Waits()
		w.Sleep(2 * time.Minute)
		if err := w.Approve(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("approving it: %v", err)
		}
		select {
		case text := <-answer:
			contains(t, "the answer", text, "could not be asked")
		default:
			t.Error("the call still waits")
		}
		called(t, w, "after the turn")
	})
}

// A tool whose server says it neither destroys anything nor reaches beyond what
// it keeps can be let go without asking, right from its card. Any other is asked
// about each time, as the card has nothing for it.
func TestAToolLetGoFromItsCardIsNotAskedAboutAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		c := connect(w, ledger(w.Servers.Up("ledger", "", "keep:note", "write")), true)
		call := func(tool string) enginetest.Scene {
			return func(t *enginetest.Turn) { t.Theirs("ledger", tool, entry) }
		}
		w.Dsh.Play(id, call("write"))
		w.Say(id, "记一笔")
		a := w.Waits()
		if a.Trustable {
			t.Errorf("one that may send or destroy: %+v", a)
		}
		if err := w.TrustTool(ctx, a.ID); !errors.Is(err, engine.ErrNotTrustable) {
			t.Errorf("letting it go: %v", err)
		}
		called(t, w, "refused")
		w.Must(w.Deny(ctx, a.ID))

		w.Dsh.Play(id, call("note"))
		w.Say(id, "记个备注")
		a = w.Waits()
		if !a.Trustable {
			t.Errorf("one that only adds: %+v", a)
		}
		w.Must(w.TrustTool(ctx, a.ID))
		called(t, w, "let go", "ledger note "+entry)
		w.Dsh.Play(id, call("note"))
		w.Say(id, "再记一个")
		called(t, w, "from then on", "ledger note "+entry)
		c, err := w.Connector(ctx, c.ID)
		w.Must(err)
		if i := slices.IndexFunc(c.Tools, func(t engine.ConnectorTool) bool { return t.Name == "note" }); c.Tools[i].Tier != engine.ToolDirect {
			t.Errorf("tools = %+v", c.Tools)
		}
		if err := w.TrustTool(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("once more: %v", err)
		}
	})
}
