package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func content(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return "(nothing)"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// changedOnce has a task change a file, take one away and make one, and gives it done.
func changedOnce(w *enginetest.World, id int64, dir string) engine.Task {
	w.T.Helper()
	k := startIn(w, id, "改三处", dir, func(turn *enginetest.Turn) {
		putIn(w.T, dir, "a.txt", "changed")
		os.Remove(filepath.Join(dir, "gone.txt"))
		turn.Done("改好了", evidence{"kind": "file", "path": putIn(w.T, dir, "new.txt", "x")})
	})
	return phase(w.T, w, k.ID, engine.TaskVerified)
}

func desk(w *enginetest.World) (id int64, dir string) {
	w.T.Helper()
	id = w.NewWhale("小蓝", "")
	dir = attached(w, id)
	putIn(w.T, dir, "a.txt", "one")
	putIn(w.T, dir, "gone.txt", "one")
	return id, dir
}

func planned(w *enginetest.World, id int64, round int) (paths []string, plan []engine.FileChange) {
	w.T.Helper()
	plan, err := w.PutBackPlan(ctx, id, round)
	w.Must(err)
	for _, c := range plan {
		paths = append(paths, c.Path)
	}
	return paths, plan
}

func TestWhatATaskChangedIsPutBack(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := desk(w)
		k := changedOnce(w, id, dir)
		if len(k.Rounds) != 1 || k.Rounds[0].Files != 3 || k.Rounds[0].Why != "" || k.Rounds[0].Open {
			t.Fatalf("rounds: %+v", k.Rounds)
		}
		paths, _ := planned(w, k.ID, 0)
		w.Events()
		done, err := w.PutBack(ctx, k.ID, 0, paths, nil)
		w.Must(err)
		if done.Files != 3 || len(done.Left) != 0 {
			t.Errorf("done: %+v", done)
		}
		if a, gone, made := content(t, dir, "a.txt"), content(t, dir, "gone.txt"), content(t, dir, "new.txt"); a != "one" || gone != "one" || made != "(nothing)" {
			t.Errorf("a %q, gone %q, new %q", a, gone, made)
		}
		var seen *engine.Task
		for _, e := range w.Events() {
			if e.Kind == engine.TaskChanged {
				seen = e.Task
			}
		}
		if seen == nil || seen.Rounds[0].Back != 3 {
			t.Errorf("the interface heard of %+v", seen)
		}

		// The whale would go on as if its work stood.
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Say("好") })
		w.Say(id, "接着说")
		chat := w.Dsh.Chat(id)
		contains(t, "the whale", chat[len(chat)-1].Text, "put back", "改三处", "a.txt")

		done, err = w.UndoPutBack(ctx, k.ID, 0)
		w.Must(err)
		if a := content(t, dir, "a.txt"); done.Files != 3 || a != "changed" {
			t.Errorf("undone: %+v, a is %q", done, a)
		}
	})
}

// Must hold: what the user changed afterwards is never overwritten without being
// named and chosen.
func TestPuttingBackLeavesWhatTheUserChangedSince(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := desk(w)
		k := changedOnce(w, id, dir)
		putIn(t, dir, "a.txt", "mine now")
		paths, plan := planned(w, k.ID, 0)
		if len(plan) != 3 || plan[0].Path != "a.txt" || !plan[0].Since || plan[1].Since || plan[2].Since {
			t.Errorf("the plan: %+v", plan)
		}
		done, err := w.PutBack(ctx, k.ID, 0, paths, nil)
		w.Must(err)
		if done.Files != 2 || len(done.Left) != 1 || done.Left[0].Path != "a.txt" {
			t.Errorf("done: %+v", done)
		}
		if a := content(t, dir, "a.txt"); a != "mine now" {
			t.Errorf("a is %q", a)
		}
		done, err = w.PutBack(ctx, k.ID, 0, paths, []string{"a.txt"})
		w.Must(err)
		if a := content(t, dir, "a.txt"); done.Files != 1 || a != "one" {
			t.Errorf("chosen: %+v, a is %q", done, a)
		}
	})
}

func TestEachRoundIsPutBackByItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := desk(w)
		k := changedOnce(w, id, dir)
		w.Dsh.PlayTask(id, func(turn *enginetest.Turn) {
			putIn(t, dir, "a.txt", "again")
			turn.Done("又改了", evidence{"kind": "file", "path": filepath.Join(dir, "a.txt")})
		})
		if answer, refused := wake(w, id, k.ID, "再改改", "再改一处"); refused {
			t.Fatal(answer)
		}
		k = phase(t, w, k.ID, engine.TaskVerified)
		if len(k.Rounds) != 2 || k.Rounds[0].Number != 1 || k.Rounds[0].Files != 1 || k.Rounds[1].Files != 3 || k.Changed != 1 {
			t.Fatalf("rounds: %+v", k.Rounds)
		}
		paths, _ := planned(w, k.ID, 1)
		_, err := w.PutBack(ctx, k.ID, 1, paths, nil)
		w.Must(err)
		if a, made := content(t, dir, "a.txt"), content(t, dir, "new.txt"); a != "changed" || made != "x" {
			t.Errorf("a %q, new %q", a, made)
		}
	})
}

// A thread that works in a copy of its own leaves the folder of the user alone, and
// so does putting back.
func TestPuttingBackInACopy(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := repo(t)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{dir}}))
		putIn(t, dir, "a.txt", "of the user")
		startIn(w, id, "先占着", dir, long)
		var copied string
		startBeside(w, id, "在副本里改", dir, func(turn *enginetest.Turn) {
			copied = turn.Dir()
			turn.Done("改好了", evidence{"kind": "file", "path": putIn(t, copied, "new.txt", "x")})
		})
		all, err := w.Tasks(ctx, id)
		w.Must(err)
		k := phase(t, w, all[0].ID, engine.TaskVerified)
		paths, _ := planned(w, k.ID, 0)
		done, err := w.PutBack(ctx, k.ID, 0, paths, nil)
		w.Must(err)
		if done.Files != 1 || content(t, copied, "new.txt") != "(nothing)" || content(t, dir, "a.txt") != "of the user" {
			t.Errorf("done %+v in %s", done, copied)
		}
	})
}

// Putting back while a thread changes the folder would be two at once.
func TestNothingIsPutBackWhileTheFolderIsWorkedIn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := desk(w)
		k := changedOnce(w, id, dir)
		paths, _ := planned(w, k.ID, 0)
		other := startIn(w, id, "另一件", dir, long)
		var busy *engine.FolderBusy
		if _, err := w.PutBack(ctx, k.ID, 0, paths, nil); !errors.As(err, &busy) || busy.Task != other.ID {
			t.Errorf("put back: %v", err)
		}
		if _, err := w.PutBackPlan(ctx, other.ID, 0); !errors.Is(err, engine.ErrTaskAtWork) {
			t.Errorf("the plan of one at work: %v", err)
		}
		if a := content(t, dir, "a.txt"); a != "changed" {
			t.Errorf("a is %q", a)
		}
	})
}

// A thread that was stopped or cut off has changed files too.
func TestATaskCutOffIsPutBackAfterARestart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := desk(w)
		k := startIn(w, id, "改一半", dir, func(turn *enginetest.Turn) {
			putIn(t, dir, "a.txt", "half")
			turn.Hang()
		})
		w.Must(w.Close())
		putIn(t, dir, "gone.txt", "written while the app was closed")
		w.Reopen()
		k = phase(t, w, k.ID, engine.TaskInterrupted)
		_, plan := planned(w, k.ID, 0)
		if len(plan) != 2 || plan[0].Path != "a.txt" || plan[0].Since || !plan[1].Since {
			t.Errorf("the plan: %+v", plan)
		}
	})
}

// Must hold: nothing of a deleted whale's threads is left on the disk, and nothing
// is kept longer than said.
func TestOriginalsGo(t *testing.T) {
	kept := func(w *enginetest.World) (n int) {
		all, err := os.ReadDir(filepath.Join(w.Dir, "originals.noindex"))
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	t.Run("with the whale", func(t *testing.T) {
		enginetest.Run(t, func(w *enginetest.World) {
			w.NewWhale("小鲸", "")
			id, dir := desk(w)
			changedOnce(w, id, dir)
			if n := kept(w); n != 1 {
				t.Errorf("%d are kept", n)
			}
			w.Must(w.DeleteWhale(ctx, id))
			if n := kept(w); n != 0 {
				t.Errorf("%d are left", n)
			}
			if a := content(t, dir, "a.txt"); a != "changed" {
				t.Errorf("a is %q", a)
			}
		})
	})
	t.Run("after a month", func(t *testing.T) {
		enginetest.Run(t, func(w *enginetest.World) {
			id, dir := desk(w)
			k := changedOnce(w, id, dir)
			w.Sleep(engine.OriginalsFor - 24*time.Hour)
			if n := kept(w); n != 1 {
				t.Errorf("%d are kept", n)
			}
			w.Sleep(48 * time.Hour)
			if n := kept(w); n != 0 {
				t.Errorf("%d are left", n)
			}
			if k = phase(t, w, k.ID, engine.TaskVerified); !k.Rounds[0].Expired {
				t.Errorf("rounds: %+v", k.Rounds)
			}
			if _, err := w.PutBackPlan(ctx, k.ID, 0); !errors.Is(err, engine.ErrNothingKept) {
				t.Errorf("the plan: %v", err)
			}
		})
	})
}

func TestAFolderThatMovedIsNotPutBack(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := desk(w)
		k := changedOnce(w, id, dir)
		w.Must(os.Rename(dir, dir+"-moved"))
		if _, err := w.PutBack(ctx, k.ID, 0, []string{"a.txt"}, nil); !errors.Is(err, engine.ErrFolderGone) {
			t.Errorf("put back: %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the folder was made again: %v", err)
		}
		w.Must(os.Rename(dir+"-moved", dir))
	})
}

func TestPutBackTextSaysWhichFiles(t *testing.T) {
	text := engine.PutBackText(7, "改三处", []string{"a.txt", "in/b.txt"}, 2)
	contains(t, "the text", text, "#7", "改三处", "a.txt", "in/b.txt")
	if many := engine.PutBackText(7, "x", make([]string, 50), 5000); !strings.Contains(many, "5000") || strings.Count(many, "\n") > 45 {
		t.Errorf("too long: %s", many)
	}
}
