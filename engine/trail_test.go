package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// reach has a task say where it is.
func reach(t *enginetest.Turn, note string) {
	t.Ours("task_progress", args{"task_id": t.Task(), "note": note})
}

func steps(k engine.Task) string {
	var out []string
	for _, s := range k.Trail {
		out = append(out, s.Text)
	}
	return strings.Join(out, " ")
}

// Where a task is can be told from the last things it said of it, each with the
// time and the place in its log. Only while it works, and only of this round.
func TestATaskAtWorkShowsTheStepsItTook(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "订酒店", func(t *enginetest.Turn) {
			reach(t, "找酒店")
			t.Pause(time.Hour)
			reach(t, "找酒店")
			reach(t, "比价")
			t.Pause(time.Hour)
			t.Done("好了")
		}, func(t *enginetest.Turn) {
			reach(t, "再看两家")
			t.Hang()
		})
		k = w.TaskNow(k.ID)
		if steps(k) != "找酒店" {
			t.Fatalf("after the first: %+v", k.Trail)
		}
		began := k.Trail[0].At
		w.Sleep(time.Hour + time.Minute)
		k = w.TaskNow(k.ID)
		if steps(k) != "找酒店 比价" || !k.Trail[0].At.Equal(began) || k.Trail[1].At.Sub(began) != time.Hour {
			t.Errorf("after the second: %+v", k.Trail)
		}
		for _, s := range k.Trail {
			if m, err := w.Message(ctx, s.MessageID); err != nil || m.CardID != k.CardID || m.Tool == nil || !strings.Contains(string(m.Tool.Args), s.Text) {
				t.Errorf("%q leads to %+v, %v", s.Text, m, err)
			}
		}
		w.Sleep(2 * time.Hour)
		if k = w.TaskNow(k.ID); len(k.Trail) != 0 {
			t.Errorf("once it is done: %+v", k.Trail)
		}
		_, err := w.TellTask(ctx, k.ID, engine.Outgoing{Key: "more", Text: "再看两家"})
		w.Must(err)
		if k = w.TaskNow(k.ID); steps(k) != "再看两家" {
			t.Errorf("in the next round: %+v", k.Trail)
		}
	})
}

// A restart does not lose where it was.
func TestTheStepsAreThereAfterARestart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "订酒店", func(t *enginetest.Turn) { reach(t, "找酒店"); reach(t, "比价"); t.Hang() })
		was := w.TaskNow(k.ID).Trail
		w.Restart()
		w.Dsh.PlayTask(id, long)
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		now := w.TaskNow(k.ID).Trail
		if len(was) != 2 || len(now) != 2 || now[1].MessageID != was[1].MessageID || !now[0].At.Equal(was[0].At) {
			t.Errorf("before %+v, after %+v", was, now)
		}
	})
}

func startsOne(turn *enginetest.Turn) {
	turn.Ours("task_start", args{"title": "周报", "brief": "写"})
}

// A task leads back to what the user said that it came of, also when they put
// it another way since, and no further than what is still there.
func TestATaskLeadsBackToWhatWasSaid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTask(id, long)
		w.Dsh.Play(id, startsOne)
		said := w.Say(id, "该写周报了\n照上周的样子")
		from := w.TaskNow(1).From
		if from.Kind != engine.SourceMessage || from.WhaleID != id || from.MessageID != said.ID || from.Text != "该写周报了 照上周的样子" || !from.At.Equal(said.At) {
			t.Errorf("from %+v, want message %d", from, said.ID)
		}
		again, err := w.Rewrite(ctx, said.ID, engine.Outgoing{Key: "again", Text: "写月报"})
		w.Must(err)
		if from := w.TaskNow(1).From; from.MessageID != again.ID || from.Text != "写月报" {
			t.Errorf("after it was put another way: %+v", from)
		}
	})
}

// A run of a routine leads to its card.
func TestATaskLeadsBackToARun(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayTask(id, long)
		run, err := w.RunRoutine(ctx, r.ID)
		w.Must(err)
		from := w.TaskNow(runs(w, r.ID)[0].TaskID).From
		if m, err := w.Message(ctx, from.MessageID); err != nil || from.Kind != engine.SourceRun || from.WhaleID != id || from.Text != "早报" || m.Run == nil || m.Run.ID != run.ID {
			t.Errorf("from %+v, %v", from, err)
		}
	})
}

// A file handed over without a word is named.
func TestATaskLeadsBackToAFile(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTask(id, long)
		w.Dsh.Play(id, startsOne)
		path := filepath.Join(w.Dir, "whales", "1", engine.InboxDir, "账单.pdf")
		w.Must(os.MkdirAll(filepath.Dir(path), 0o755))
		w.Must(os.WriteFile(path, []byte("%PDF-1"), 0o644))
		_, err := w.Send(ctx, id, engine.Outgoing{Key: "file", Attachments: []engine.Attachment{{Name: "账单.pdf", Path: path, Size: 6, MIME: "application/pdf"}}})
		w.Must(err)
		if from := w.TaskNow(1).From; from.Kind != engine.SourceMessage || from.Text != "" || len(from.Files) != 1 || from.Files[0] != "账单.pdf" || from.MessageID == 0 {
			t.Errorf("from %+v", from)
		}
	})
}

// What was forwarded leads to where the user said it. When that whale is gone,
// it leads to the line in the chat of this one.
func TestATaskLeadsBackToAnotherWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		b, a := w.NewWhale("阿白", "管账"), w.NewWhale("小蓝", "")
		w.Dsh.Play(a, forwards(b, "房租交了"))
		w.Dsh.PlayTask(b, long)
		w.Dsh.Play(b, startsOne)
		said := w.Say(a, "房租交了")
		w.Sleep(time.Minute)
		from := w.TaskNow(1).From
		if from.Kind != engine.SourceForward || from.WhaleID != a || from.MessageID != said.ID || from.Text != "房租交了" || from.Whale != (engine.HandoffSide{ID: a, Name: "小蓝"}) {
			t.Errorf("from %+v, want message %d of whale %d", from, said.ID, a)
		}
		w.Must(w.DeleteWhale(ctx, a))
		from = w.TaskNow(1).From
		if m, err := w.Message(ctx, from.MessageID); err != nil || from.WhaleID != b || m.Handoff == nil || from.Whale.Name != "小蓝" {
			t.Errorf("once that one is deleted: %+v, %v", from, err)
		}
	})
}
