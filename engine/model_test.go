package engine_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

const flash, pro = enginetest.DefaultModel, enginetest.OtherModel

// own chooses the model of one whale.
func own(w *enginetest.World, id int64, m engine.ModelChoice) {
	w.T.Helper()
	w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Model: &m}))
	w.Settle()
}

func forAll(w *enginetest.World, m engine.ModelChoice) {
	w.T.Helper()
	w.Must(w.SetModel(ctx, m))
	w.Settle()
}

// worksWith has a whale do a turn and notes the model it had.
func worksWith(t *testing.T, w *enginetest.World, id int64, want engine.ModelChoice) {
	t.Helper()
	var had engine.ModelChoice
	w.Dsh.Play(id, func(t *enginetest.Turn) { had = t.Model(); t.Say("好") })
	w.Say(id, "在吗")
	if had != want {
		t.Errorf("whale %d worked with %+v, want %+v", id, had, want)
	}
}

func TestTheModelTheUserChose(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		one, two := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		worksWith(t, w, one, engine.ModelChoice{ID: flash})
		before := len(w.Dsh.Starts())

		forAll(w, engine.ModelChoice{ID: pro, Effort: "max"})
		worksWith(t, w, one, engine.ModelChoice{ID: pro, Effort: "max"})
		worksWith(t, w, two, engine.ModelChoice{ID: pro, Effort: "max"})

		own(w, two, engine.ModelChoice{ID: flash, Effort: "low"})
		worksWith(t, w, one, engine.ModelChoice{ID: pro, Effort: "max"})
		worksWith(t, w, two, engine.ModelChoice{ID: flash, Effort: "low"})
		var had engine.ModelChoice
		w.StartTask(two, "周报", func(t *enginetest.Turn) { had = t.Model(); t.Say("做完了") })
		w.Sleep(time.Minute)
		if want := (engine.ModelChoice{ID: flash, Effort: "low"}); had != want {
			t.Errorf("its long task worked with %+v, want %+v", had, want)
		}

		own(w, two, engine.ModelChoice{})
		worksWith(t, w, two, engine.ModelChoice{ID: pro, Effort: "max"})
		forAll(w, engine.ModelChoice{ID: flash}) // the default, which is no choice
		if m, err := w.Models(ctx); err != nil || m.Choice != (engine.ModelChoice{}) {
			t.Errorf("the choice is %+v, %v, want none", m.Choice, err)
		}
		worksWith(t, w, one, engine.ModelChoice{ID: flash})
		if n := len(w.Dsh.Starts()) - before; n != 0 {
			t.Errorf("dsh was started %d times over it", n)
		}
		if s := sessions(w, one); s[0] != s[len(s)-1] {
			t.Errorf("sessions %v, want one", s)
		}
	})
}

func TestAnEffortNeedsItsModel(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		bad := engine.ModelChoice{Effort: "max"}
		if err := w.SetModel(ctx, bad); err != whale.ErrBadModel {
			t.Errorf("for all: %v", err)
		}
		if err := w.UpdateWhale(ctx, w.NewWhale("小蓝", ""), engine.WhaleUpdate{Model: &bad}); err != whale.ErrBadModel {
			t.Errorf("for one: %v", err)
		}
	})
}

// The enginetest fails a test in which the model changes in the middle of a turn.
func TestTheModelChangesAfterTheTurn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var had []string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("说到一半")
			t.Pause(time.Minute)
			had = append(had, t.Model().ID)
		}, func(t *enginetest.Turn) { had = append(had, t.Model().ID); t.Say("好") })
		w.Say(id, "干活")
		forAll(w, engine.ModelChoice{ID: pro})
		w.Sleep(2 * time.Minute)
		w.Say(id, "接着")
		if want := []string{flash, pro}; !slices.Equal(had, want) {
			t.Errorf("the turns had %v, want %v", had, want)
		}
	})
}

func TestTheModelIsKept(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		one, two := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Say(one, "嗨")
		w.Say(two, "嗨")
		forAll(w, engine.ModelChoice{ID: pro})
		own(w, two, engine.ModelChoice{ID: flash, Effort: "max"})
		w.Restart()
		w.Settle()
		worksWith(t, w, one, engine.ModelChoice{ID: pro})
		worksWith(t, w, two, engine.ModelChoice{ID: flash, Effort: "max"})
		if got := w.Whale(two).Model; got != (engine.ModelChoice{ID: flash, Effort: "max"}) {
			t.Errorf("the user sees %+v", got)
		}
	})
}

// A model that is gone stops the whale and says so. No other one steps in, and
// the session is not to blame.
func TestAModelThatIsGone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "嗨")
		all, err := w.Models(ctx)
		w.Must(err)
		own(w, id, engine.ModelChoice{ID: pro})
		worksWith(t, w, id, engine.ModelChoice{ID: pro})
		first := sessions(w, id)[0]
		w.Dsh.Offer(engine.ModelList{Default: flash, Models: all.Models[:1]})
		w.Restart()
		w.Settle()
		before := len(w.Dsh.Chat(id))
		for range 4 { // more often than it takes to blame the session
			w.Say(id, "干活")
		}
		if n := len(w.Dsh.Chat(id)); n != before {
			t.Errorf("%d messages went out, want none", n-before)
		}
		ls := w.Lines(id)
		if last := ls[len(ls)-2:]; last[0] != "user failed: 干活" {
			t.Errorf("it ended with %q", last)
		}
		if h := w.Health(); len(h) != 1 || h[0].Problem != engine.ModelGone || h[0].WhaleID != id {
			t.Errorf("health is %+v, want the model gone", h)
		}
		if len(w.Logged()) == 0 {
			t.Error("nothing was logged of it")
		}
		own(w, id, engine.ModelChoice{})
		if h := w.Health(); len(h) != 0 {
			t.Errorf("health is %+v after another model was chosen", h)
		}
		worksWith(t, w, id, engine.ModelChoice{ID: flash})
		if s := sessions(w, id); s[len(s)-1] != first {
			t.Errorf("it goes on in %v, want %s", s, first)
		}
	})
}

// One that goes in the middle of the work cuts it off, and the whale goes on
// once the user has chosen another.
func TestAModelThatGoesDuringTheWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		forAll(w, engine.ModelChoice{ID: pro})
		var had string
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("写到一半"); t.Fail(engine.ModelGone, "MODEL_UNSUPPORTED") },
			func(t *enginetest.Turn) { had = t.Model().ID; t.Say("写完了") })
		w.Say(id, "写周报")
		if h := w.Health(); len(h) != 1 || h[0].Problem != engine.ModelGone {
			t.Fatalf("health is %+v, want the model gone", h)
		}
		forAll(w, engine.ModelChoice{ID: flash})
		if ls := w.Lines(id); ls[len(ls)-1] != "whale done: 写完了" || had != flash {
			t.Errorf("it went on with %q and ended with %q", had, ls)
		}
	})
}

func TestAModelThatTakesNoPictures(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		forAll(w, engine.ModelChoice{ID: pro})
		path := filepath.Join(w.Dir, "图.png")
		w.Must(os.WriteFile(path, []byte("x"), 0o600))
		_, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "看看", Attachments: []engine.Attachment{{Path: path, Name: "图.png", MIME: "image/png", Size: 1}}})
		w.Must(err)
		w.Settle()
		ms, err := w.Messages(ctx, id, 0, 10)
		w.Must(err)
		if last := ms[len(ms)-1]; ms[0].State != whale.StateFailed || last.Notice == nil || last.Notice.Problem != engine.NoPictures {
			t.Errorf("the chat has %q", w.Lines(id))
		}
		if h := w.Health(); len(h) != 0 {
			t.Errorf("health is %+v, though the whale is well", h)
		}
		if len(w.Logged()) == 0 {
			t.Error("nothing was logged of it")
		}
		worksWith(t, w, id, engine.ModelChoice{ID: pro})
	})
}

// The list is there when dsh is not, or Settings could not name the choice.
func TestTheListOfModels(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		all, err := w.Models(ctx)
		w.Must(err)
		if all.Default != flash || len(all.Models) != 2 || all.Models[1].Name != "DeepSeek-V4-Pro" {
			t.Fatalf("models are %+v", all)
		}
		w.Events()
		w.RefreshModels()
		w.Settle()
		news := func() (n int) {
			for _, e := range w.Events() {
				if e.Kind == engine.ModelsChanged {
					n++
				}
			}
			return n
		}
		if n := news(); n != 0 {
			t.Errorf("the same list was news %d times", n)
		}
		more := append(slices.Clone(all.Models), engine.Model{ID: "deepseek-v5", Name: "DeepSeek-V5"})
		w.Dsh.Offer(engine.ModelList{Default: flash, Models: more})
		w.RefreshModels()
		w.Settle()
		if now, _ := w.Models(ctx); len(now.Models) != 3 || news() != 1 {
			t.Errorf("a new model did not show: %+v", now)
		}
		w.Dsh.Offer(engine.ModelList{})
		w.RefreshModels()
		w.Settle()
		if now, _ := w.Models(ctx); len(now.Models) != 3 {
			t.Errorf("the list was lost: %+v", now)
		}
		if len(w.Logged()) != 1 {
			t.Error("an empty list was not logged")
		}
	})
}

func TestTheBooksNameTheModel(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		bill := func(t *enginetest.Turn) {
			t.Bill(engine.Used{Input: 40_000, Output: 100, Context: 40_100, Window: window})
			t.Say("好")
		}
		w.Dsh.Play(id, bill, bill, func(t *enginetest.Turn) { t.Say("写到一半"); t.Hang() })
		w.Say(id, "一")
		forAll(w, engine.ModelChoice{ID: pro})
		w.Say(id, "二")
		w.Say(id, "三")
		w.Must(w.Stop(ctx, id))
		w.Settle()
		rows, err := w.DB.Query(`SELECT model, estimated FROM spend WHERE whale_id = ? ORDER BY id`, id)
		w.Must(err)
		defer rows.Close()
		var got []string
		for rows.Next() {
			var model string
			var guess bool
			w.Must(rows.Scan(&model, &guess))
			got = append(got, fmt.Sprint(model, " ", guess))
		}
		if want := []string{flash + " false", pro + " false", pro + " true"}; !slices.Equal(got, want) {
			t.Errorf("the books say %q, want %q", got, want)
		}
	})
}
