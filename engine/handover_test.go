package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// toldOf counts what a whale was told that has words in it.
func toldOf(w *enginetest.World, id int64, words string) (n int) {
	for _, p := range w.Dsh.Chat(id) {
		if strings.Contains(p.Text, words) {
			n++
		}
	}
	return n
}

// What the user said goes over as a forward once the other whale has it, though
// that one may be at something else and read it only later. Should MyWhale be
// quit or the power go in between, the words are on record still, and get to it
// once MyWhale is open again. They get there once, and nobody says they did not.
func TestAForwardOnItsWayOutlivesAQuit(t *testing.T) {
	for name, quit := range map[string]func(w *enginetest.World){
		"quit":      (*enginetest.World).Restart,
		"power cut": (*enginetest.World).Kill,
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
				const words = "上个月房租交了 3200"
				w.Dsh.Play(b, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("排好了") })
				w.Say(b, "先排一下这个月的账")
				w.Dsh.Play(a, forwards(b, words))
				w.Say(a, "对了，"+words+"，帮我记一下")
				w.Sleep(time.Minute)
				contains(t, "before the quit, over there", chat(w, b), "forward done: "+words)
				if n := toldOf(w, b, words); n != 0 {
					t.Fatalf("it was told %d times before the quit, want it still on its way", n)
				}
				quit(w)
				w.Sleep(10 * time.Minute)
				if n := toldOf(w, b, words); n != 1 {
					t.Errorf("after the quit it was told %d times, want once", n)
				}
				if n := linesOf(w, b, "forward "); n != 1 {
					t.Errorf("%d lines of it where it went, want one:\n%s", n, chat(w, b))
				}
				ms, err := w.Messages(ctx, a, 0, 100)
				w.Must(err)
				for _, m := range ms {
					if m.Reply != nil && m.Reply.State == engine.ReplyNone {
						t.Errorf("the card where it was said says no answer came: %+v", m.Reply)
					}
				}
				w.Restart() // a fresh dsh, which has been told nothing
				w.Sleep(10 * time.Minute)
				if n := toldOf(w, b, words); n != 0 {
					t.Errorf("after another restart it was told %d times more, want none", n)
				}
			})
		})
	}
}

// What Little Whale wrote for a new whale to begin with is on record once the
// user agrees, and gets to the new whale even when MyWhale is gone before that
// one has it. Nothing of it waits in the input box meanwhile.
func TestANewWhaleBeginsAfterAQuit(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小鲸", "")
		const opening = "排一下三月底去东京的五天行程"
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "东京之行", "duty": "三月底去东京五天", "message": opening})
		})
		w.Say(id, "三月底想去东京，之后慢慢聊")
		a := w.Waits()
		if err := w.Approve(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		w.Kill()
		w.Sleep(10 * time.Minute)
		var made int64
		all, err := w.Whales(ctx, true)
		w.Must(err)
		for _, x := range all {
			if x.Name == "东京之行" {
				made = x.ID
			}
		}
		if made == 0 {
			t.Fatal("no new whale")
		}
		if n := toldOf(w, made, opening); n != 1 {
			t.Errorf("the new whale was told it %d times, want once", n)
		}
		if n := linesOf(w, made, "forward "); n != 1 {
			t.Errorf("%d lines of it in the new chat, want one:\n%s", n, chat(w, made))
		}
		if d, err := w.Draft(ctx, made); err != nil || !d.Empty() {
			t.Errorf("the input box holds %+v, %v", d, err)
		}
	})
}

// What a new whale was to begin with and could not be handed goes into its
// input box for the user to send, and the interface is told to read the box
// again.
func TestAnOpeningThatCannotBeHandedWaitsInTheBox(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小鲸", "")
		const opening = "排一下三月底去东京的五天行程"
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "东京之行", "duty": "三月底去东京五天", "message": opening})
		})
		w.Say(id, "三月底想去东京，之后慢慢聊")
		a := w.Waits()
		w.Dsh.Do(func(f *enginetest.Faults) { f.Send = []error{errors.New("it fell over")} })
		w.Events()
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(5 * time.Minute)
		w.Logged()
		var made int64
		all, err := w.Whales(ctx, true)
		w.Must(err)
		for _, x := range all {
			if x.Name == "东京之行" {
				made = x.ID
			}
		}
		if d, err := w.Draft(ctx, made); err != nil || d.Text != opening {
			t.Errorf("the input box holds %+v, %v", d, err)
		}
		told := false
		for _, e := range w.Events() {
			told = told || e.Kind == engine.DraftChanged && e.WhaleID == made
		}
		if !told {
			t.Error("the interface was not told of the input box")
		}
		w.Restart()
		w.Sleep(5 * time.Minute)
		if n := toldOf(w, made, opening); n != 0 {
			t.Errorf("after a restart it was sent %d times by itself, want none: it waits for the user", n)
		}
	})
}
