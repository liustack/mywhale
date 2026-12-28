package engine_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// fileAt writes a file and gives its path.
func fileAt(t *testing.T, at ...string) string {
	t.Helper()
	path := filepath.Join(at...)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// opened gives a whale that was let into a folder.
func opened(w *enginetest.World, folder string) int64 {
	w.T.Helper()
	id := w.NewWhale("小蓝", "")
	w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{folder}}))
	w.Sleep(5 * time.Second)
	return id
}

// trash has a whale put things in the Trash and gives what it is told.
func trash(w *enginetest.World, id int64, paths ...string) (answer string, refused bool) {
	w.T.Helper()
	w.Dsh.Play(id, func(turn *enginetest.Turn) { answer, refused = turn.Ours("trash_put", args{"paths": paths}) })
	w.Say(id, "这些不要了")
	return answer, refused
}

// places are the records of what went to the Trash: where it was, and where in
// the Trash it is.
func places(w *enginetest.World) map[string]string {
	w.T.Helper()
	rows, err := w.DB.Query(`SELECT path, trashed FROM engine_trash`)
	w.Must(err)
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var path, trashed string
		w.Must(rows.Scan(&path, &trashed))
		out[path] = trashed
	}
	w.Must(rows.Err())
	return out
}

// logged checks that the engine wrote an error down.
func logged(w *enginetest.World, want string) {
	w.T.Helper()
	if all := strings.Join(w.Logged(), "\n"); !strings.Contains(all, want) {
		w.T.Errorf("logged:\n%s\nwant %q in it", all, want)
	}
}

func TestFilesGoToTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		dir := real(t)
		id := opened(w, dir)
		fileAt(t, w.Trash, "旧.png") // there is one of that name already
		one, sub, own := fileAt(t, dir, "旧.png"), filepath.Dir(fileAt(t, dir, "旧的", "a.txt")), fileAt(t, w.Dir, "whales", "1", "draft.md")
		own, err := filepath.EvalSymlinks(own)
		w.Must(err)
		answer, refused := trash(w, id, one, sub, own)
		if refused || !strings.Contains(answer, "3 of 3") || !strings.Contains(answer, "called 旧 2.png there") {
			t.Fatalf("refused %v: %s", refused, answer)
		}
		was := places(w)
		for path, as := range map[string]string{one: "旧 2.png", sub: "旧的", own: "draft.md"} {
			if there(path) {
				t.Errorf("%s is still there", path)
			}
			if got := was[path]; got != filepath.Join(w.Trash, as) || !there(got) {
				t.Errorf("%s is said to be in the Trash as %q, want %s", path, got, as)
			}
		}
		if ls := w.Lines(id); len(ls) != 2 || !strings.HasPrefix(ls[1], "tool done: mcp__mywhale-kit__trash_put 旧.png, 旧的, draft.md = ") {
			t.Errorf("the chat is\n%s", strings.Join(ls, "\n"))
		}
	})
}

// What a whale may not touch stays where it is, and one such thing keeps nothing
// else from being moved.
func TestWhatMayNotGoToTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		dir, away := filepath.Join(real(t), "交给它的"), real(t)
		w.Must(os.Mkdir(dir, 0o755))
		id := opened(w, dir)
		full := w.NewWhale("阿白", "")
		p := engine.Permission(whale.PermissionFull)
		w.Must(w.UpdateWhale(ctx, full, engine.WhaleUpdate{Permission: &p}))
		w.Sleep(5 * time.Second)
		link := func(to, name string) string {
			at := filepath.Join(dir, name)
			w.Must(os.Symlink(to, at))
			return at
		}
		outside := fileAt(t, away, "合同.pdf")
		dots, err := filepath.Rel(dir, outside)
		w.Must(err)
		data := fileAt(t, w.Dir, "mywhale.db")
		theirs := fileAt(t, w.Dir, "whales", "2", "x.md")
		for _, c := range []struct {
			name, path, stays, why string
			whale                  int64
		}{
			{"outside of the folder", outside, outside, "may not write", id},
			{"out by dots", dir + "/" + dots, outside, "may not write", id},
			{"out by a link in the path", filepath.Join(link(away, "外面"), "合同.pdf"), outside, "may not write", id},
			{"a link itself", link(outside, "合同"), outside, "is a link", id},
			{"the folder itself", dir, dir, "let into", id},
			{"the folder itself by a link", filepath.Join(link(filepath.Dir(dir), "上面"), "交给它的"), dir, "let into", id},
			{"a folder around it", filepath.Dir(dir), dir, "let into", full},
			{"data of the app", data, data, "belongs to this app", full},
			{"data of the app, by a whale of the folder", data, data, "may not write", id},
			{"the folder of the app", w.Dir, data, "belongs to this app", full},
			{"the folder of the whale", filepath.Join(w.Dir, "whales", "1"), filepath.Join(w.Dir, "whales", "1"), "belongs to this app", id},
			{"what another whale made", theirs, theirs, "may not write", id},
			{"nothing", filepath.Join(dir, "没有"), dir, "nothing at this path", id},
		} {
			good := fileAt(t, dir, "旧.png")
			if c.whale == full {
				good = fileAt(t, away, "旧.png")
			}
			answer, refused := trash(w, c.whale, c.path, good)
			if !there(c.stays) {
				t.Fatalf("%s: %s is gone", c.name, c.stays)
			}
			if refused || there(good) || !strings.Contains(answer, "NOT moved, 1 of 2:\n- "+c.path+": ") || !strings.Contains(answer, c.why) || !strings.Contains(answer, "Do not use rm") {
				t.Errorf("%s: refused %v: %s", c.name, refused, answer)
			}
			if at, ok := places(w)[c.path]; ok {
				t.Errorf("%s: it is recorded in the Trash at %q", c.name, at)
			}
		}
	})
}

// asking gives a whale that asks before every change, and a folder it was let into.
func asking(w *enginetest.World) (id int64, dir string) {
	w.T.Helper()
	dir = real(w.T)
	id = opened(w, dir)
	permit(w, id, whale.PermissionReadOnly)
	return id, dir
}

// binned plays a whale that puts things in the Trash, and keeps what it is told.
func binned(answers *[]string, paths ...string) enginetest.Scene {
	return func(turn *enginetest.Turn) {
		answer, _ := turn.Ours("trash_put", args{"paths": paths})
		*answers = append(*answers, answer)
	}
}

// Nothing of a whale that is to ask before every change goes before the user has
// said yes, and one yes is for one call.
func TestAWhaleThatAlwaysAsksPutsNothingInTheTrashUnasked(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		own, err := filepath.EvalSymlinks(fileAt(t, w.Dir, "whales", "1", "draft.md"))
		w.Must(err)
		for _, path := range []string{fileAt(t, dir, "旧.png"), own, fileAt(t, real(t), "合同.pdf")} { // let into, its own, and neither
			untouched := func(when string) {
				t.Helper()
				if !there(path) || places(w)[path] != "" {
					t.Fatalf("%s: %s there %v, recorded %v", when, path, there(path), places(w))
				}
			}
			var got []string
			w.Dsh.Play(id, binned(&got, path))
			w.Say(id, "这个不要了")
			w.Sleep(72 * time.Hour)
			untouched("before any answer")
			a := w.Waits()
			var shown struct{ Paths []string }
			w.Must(json.Unmarshal(a.Args, &shown))
			if a.Tool != engine.AskTrash || !slices.Equal(shown.Paths, []string{path}) || a.Unseen || !a.Loss.None() {
				t.Errorf("the card shows %+v", a)
			}
			state(t, w, id, engine.Waiting)
			if err := w.Press(ctx, engine.Press{Do: engine.PressApprove, Ask: a.ID, At: a.At}); !errors.Is(err, engine.ErrLookFirst) {
				t.Errorf("approved on a notification: %v", err)
			}
			untouched("after a press on a notification")
			w.Must(w.Deny(ctx, a.ID))
			untouched("after the no")
			if len(got) != 1 || !strings.Contains(got[0], "The user said no") || !strings.Contains(got[0], "Do not use rm") {
				t.Errorf("after the no the whale reads %q", got)
			}

			w.Dsh.Play(id, binned(&got, path))
			w.Say(id, "还是不要了")
			untouched("asked again, before any answer")
			w.Must(w.Approve(ctx, w.Waits().ID))
			if there(path) || !there(places(w)[path]) || len(got) != 2 || !strings.Contains(got[1], "In the Trash now, 1 of 1") {
				t.Errorf("after the yes: %s there %v, recorded %v, the whale reads %q", path, there(path), places(w), got)
			}
		}
	})
}

// What cannot go at all is not asked about, and the card names the thing itself,
// not a link that leads to it.
func TestTheUserIsAskedOnlyAboutWhatCanGoToTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		away := real(t)
		contract, link := fileAt(t, away, "合同.pdf"), filepath.Join(dir, "外面")
		w.Must(os.Symlink(away, link))
		data := fileAt(t, w.Dir, "mywhale.db")
		var got []string
		w.Dsh.Play(id, binned(&got, data, dir, filepath.Join(dir, "没有")))
		w.Say(id, "清一清")
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Fatalf("it asks %+v, %v", all, err)
		}
		if len(got) != 1 || !there(data) || !there(dir) {
			t.Fatalf("the whale reads %q", got)
		}
		contains(t, "what the whale reads", got[0], "NOT moved, 3 of 3", "belongs to this app", "let into", "nothing at this path")

		w.Dsh.Play(id, binned(&got, data, filepath.Join(link, "合同.pdf")))
		w.Say(id, "再清一清")
		a := w.Waits()
		if s := string(a.Args); !strings.Contains(s, contract) || strings.Contains(s, "mywhale.db") || strings.Contains(s, link) {
			t.Errorf("the card shows %s", s)
		}
		w.Must(w.Approve(ctx, a.ID))
		if there(contract) || !there(data) || len(got) != 2 || !strings.Contains(got[1], "In the Trash now, 1 of 2") {
			t.Errorf("after the yes the whale reads %q", got)
		}
	})
}

// A yes is for the thing on the card. While it waits the path may come to lead
// elsewhere.
func TestAYesIsForWhatTheCardNamed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		one, two := real(t), real(t)
		first, second, link := fileAt(t, one, "a.txt"), fileAt(t, two, "a.txt"), filepath.Join(dir, "这里")
		w.Must(os.Symlink(one, link))
		var got []string
		w.Dsh.Play(id, binned(&got, filepath.Join(link, "a.txt")))
		w.Say(id, "不要了")
		a := w.Waits()
		w.Must(os.Remove(link))
		w.Must(os.Symlink(two, link))
		w.Must(w.Approve(ctx, a.ID))
		if !there(first) || !there(second) || len(got) != 1 || !strings.Contains(got[0], "NOT moved") {
			t.Errorf("there %v and %v, the whale reads %q", there(first), there(second), got)
		}
	})
}

func TestAStopLeavesWhatWasToGoToTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		path := fileAt(t, dir, "旧.png")
		var got []string
		w.Dsh.Play(id, binned(&got, path))
		w.Say(id, "不要了")
		a := w.Waits()
		w.Must(w.Stop(ctx, id))
		if err := w.Approve(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("approving after the stop: %v", err)
		}
		w.Sleep(time.Minute)
		if !there(path) || len(places(w)) > 0 {
			t.Errorf("%s there %v, recorded %v", path, there(path), places(w))
		}
		state(t, w, id, engine.Idle)
	})
}

// The yes that comes after dsh went away lets the same thing pass once, and
// nothing goes before the whale asks for it again.
func TestALateYesToTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		path, other := fileAt(t, dir, "旧.png"), fileAt(t, dir, "新.png")
		var got []string
		w.Dsh.Play(id, binned(&got, path))
		w.Say(id, "不要了")
		a := w.Waits()
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		if !there(path) {
			t.Fatal("it went with dsh gone")
		}
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			binned(&got, path)(turn)
			binned(&got, other)(turn)
		})
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(time.Minute)
		if there(path) || !there(other) {
			t.Errorf("the one that was approved there %v, another there %v: %q", there(path), there(other), got)
		}
		var shown struct{ Paths []string }
		w.Must(json.Unmarshal(w.Waits().Args, &shown))
		if !slices.Equal(shown.Paths, []string{other}) {
			t.Errorf("it asks about %q", shown.Paths)
		}
	})
}

func TestALongTaskAsksForTheTrashItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		path := fileAt(t, dir, "旧.png")
		var got []string
		k := w.StartTask(id, "清理", binned(&got, path))
		a := w.Waits()
		if a.TaskID != k.ID || !there(path) {
			t.Errorf("task %d asks, there %v", a.TaskID, there(path))
		}
		w.Must(w.Approve(ctx, a.ID))
		if there(path) || len(got) != 1 || !strings.Contains(got[0], "In the Trash now") {
			t.Errorf("there %v, it reads %q", there(path), got)
		}
	})
}

// Two calls that are the same are two calls, each with a card of its own.
func TestTheSameThingToTheTrashTwiceAtOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		path := fileAt(t, dir, "旧.png")
		a := args{"paths": []string{path}}
		raw, err := json.Marshal(a)
		w.Must(err)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			one, two := turn.Call(engine.AskTrash, string(raw)), turn.Call(engine.AskTrash, string(raw))
			answers := make(chan string, 2)
			for range 2 {
				go func() {
					answer, _ := w.Dsh.CallTool("whale-1", "trash_put", a)
					answers <- answer
				}()
			}
			turn.Return(one, <-answers)
			turn.Return(two, <-answers)
		})
		w.Say(id, "不要了")
		all, err := w.Waiting(ctx)
		w.Must(err)
		if len(all) != 2 || !there(path) {
			t.Fatalf("%d cards, there %v", len(all), there(path))
		}
		w.Must(w.Deny(ctx, all[0].ID))
		if !there(path) {
			t.Error("gone after one no")
		}
		w.Must(w.Approve(ctx, all[1].ID))
		if there(path) {
			t.Error("still there after the yes")
		}
	})
}

// A round of tidying up has nobody to ask.
func TestTidyingUpDoesNotAskForTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := asking(w)
		path := fileAt(t, dir, "旧.png")
		var got []string
		w.Dsh.PlayTidy(binned(&got, path))
		w.Dsh.Play(id, fill(200_000))
		w.Say(id, "写周报")
		w.Sleep(time.Minute)
		if len(got) != 1 {
			t.Fatalf("the round did not get to it: %q", got)
		}
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 || !there(path) {
			t.Errorf("it asks %+v, %v, there %v", all, err, there(path))
		}
		// Nobody said no, and the whale is not told that somebody did.
		if strings.Contains(got[0], "said no") || !strings.Contains(got[0], "could not be asked") {
			t.Errorf("the whale reads %q", got[0])
		}
	})
}

// Nobody is told that a thing is in the Trash unless it is. The system says yes
// and does nothing while the application quits.
func TestTheTrashIsNotBelieved(t *testing.T) {
	aside := real(t)
	for name, c := range map[string]struct {
		trash func(path string) (string, error)
		stays bool   // where it was
		why   string // told to the whale
	}{
		"refused by the system":  {func(string) (string, error) { return "", errors.New("no\npermission") }, true, "would not move it: no permission"},
		"yes, and nothing done":  {func(string) (string, error) { return "", nil }, true, "still there"},
		"yes, and a place":       {func(path string) (string, error) { return path + ".trashed", nil }, true, "still there"},
		"gone, nobody knows how": {func(path string) (string, error) { return "", os.Remove(path) }, false, "not in the Trash either"},
		"gone, not where it is said to be": {func(path string) (string, error) {
			return filepath.Join(aside, "none"), os.Remove(path)
		}, false, "not in the Trash either"},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				dir := real(t)
				id := opened(w, dir)
				path := fileAt(t, dir, "旧.png")
				answer, refused := trash(w, id, path)
				if !refused || strings.Contains(answer, "In the Trash now") || !strings.Contains(answer, c.why) {
					t.Errorf("refused %v: %s", refused, answer)
				}
				// Where it was is kept as long as the thing is not there.
				if _, kept := places(w)[path]; there(path) != c.stays || kept == c.stays {
					t.Errorf("there %v, recorded %v", there(path), kept)
				}
				if !c.stays {
					logged(w, "is not there")
				}
			}, func(cfg *engine.Config) { cfg.Trash = c.trash })
		})
	}
}

// Without a record of where it was it does not go at all.
func TestNothingGoesToTheTrashUnrecorded(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		dir := real(t)
		id := opened(w, dir)
		path := fileAt(t, dir, "旧.png")
		_, err := w.DB.Exec(`DROP TABLE engine_trash`)
		w.Must(err)
		if answer, refused := trash(w, id, path); !refused || !there(path) {
			t.Errorf("there %v, refused %v: %s", there(path), refused, answer)
		}
		logged(w, "record what goes to the Trash")
	})
}
