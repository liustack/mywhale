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

func TestAWhaleThatOnlyReadsPutsNothingInTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		dir := real(t)
		id := opened(w, dir)
		p := engine.Permission(whale.PermissionReadOnly)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Permission: &p}))
		w.Sleep(5 * time.Second)
		for _, path := range []string{fileAt(t, dir, "旧.png"), fileAt(t, w.Dir, "whales", "1", "draft.md")} {
			answer, refused := trash(w, id, path)
			if !refused || !there(path) || len(places(w)) > 0 || !strings.Contains(answer, "only read") || !strings.Contains(answer, "Do not use rm") {
				t.Errorf("%s there %v, refused %v: %s", path, there(path), refused, answer)
			}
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
