package putback_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/putback"
)

// desk is a folder of the user, and a thread that works in it.
type desk struct {
	*putback.Store
	t     *testing.T
	root  string // of the user
	kept  string // where originals are kept
	clock time.Time
	round int
}

const thread = 7

func newDesk(t *testing.T, files map[string]string) *desk {
	t.Helper()
	d := &desk{t: t, root: real(t), kept: filepath.Join(real(t), "originals"), clock: time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)}
	conn, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"), putback.Migrations...)
	d.must(err)
	t.Cleanup(func() { conn.Close() })
	d.Store = putback.NewStore(conn, func() time.Time { return d.clock }, d.kept)
	for path, text := range files {
		d.write(path, text)
	}
	return d
}

func real(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func (d *desk) must(err error) {
	d.t.Helper()
	if err != nil {
		d.t.Fatal(err)
	}
}

func (d *desk) write(path, text string) {
	d.t.Helper()
	path = filepath.Join(d.root, path)
	d.must(os.MkdirAll(filepath.Dir(path), 0o755))
	d.must(os.WriteFile(path, []byte(text), 0o644))
}

func (d *desk) remove(path string) {
	d.t.Helper()
	d.must(os.RemoveAll(filepath.Join(d.root, path)))
}

// work has the thread do one round.
func (d *desk) work(f func()) {
	d.t.Helper()
	d.begin()
	f()
	d.must(d.Mark(d.t.Context(), thread))
	d.must(d.Settle(d.t.Context(), thread))
	d.round++
}

func (d *desk) begin() {
	d.t.Helper()
	d.must(d.Begin(d.t.Context(), 1, thread, d.round, d.root))
}

// tree gives all files in the folder with what is in them, and empty folders.
func (d *desk) tree() map[string]string {
	d.t.Helper()
	out := map[string]string{}
	d.must(filepath.WalkDir(d.root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(d.root, path)
		switch {
		case e.IsDir():
			if in, _ := os.ReadDir(path); len(in) == 0 {
				out[rel+"/"] = ""
			}
		case e.Type() == fs.ModeSymlink:
			to, _ := os.Readlink(path)
			out[rel] = "-> " + to
		default:
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			info, _ := e.Info()
			out[rel] = fmt.Sprintf("%s (%o)", b, info.Mode().Perm())
		}
		return nil
	}))
	return out
}

func (d *desk) same(what string, want map[string]string) {
	d.t.Helper()
	if got := d.tree(); !maps.Equal(got, want) {
		d.t.Errorf("%s:\n%v\nand not\n%v", what, got, want)
	}
}

func (d *desk) plan(round int) []putback.Change {
	d.t.Helper()
	p, err := d.Plan(d.t.Context(), thread, round)
	d.must(err)
	return p
}

// lines writes a plan down, one change a line.
func lines(plan []putback.Change) string {
	var out []string
	for _, c := range plan {
		l := fmt.Sprintf("%s %s", c.Kind, c.Path)
		if c.Folder {
			l += fmt.Sprintf("/ %d", c.Files)
		}
		if c.Since {
			l += " since"
		}
		if c.Why != "" {
			l += " " + string(c.Why)
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func (d *desk) expect(plan []putback.Change, want ...string) {
	d.t.Helper()
	if got := lines(plan); got != strings.Join(want, "\n") {
		d.t.Errorf("the plan is\n%s\nand not\n%s", got, strings.Join(want, "\n"))
	}
}

func paths(plan []putback.Change) []string {
	var out []string
	for _, c := range plan {
		out = append(out, c.Path)
	}
	return out
}

// back puts back all there is, over what was agreed to.
func (d *desk) back(round int, over ...string) putback.Done {
	d.t.Helper()
	done, err := d.PutBack(d.t.Context(), thread, round, paths(d.plan(round)), over)
	d.must(err)
	return done
}

func (d *desk) clean(done putback.Done, files int) {
	d.t.Helper()
	if done.Files != files || len(done.Left) > 0 {
		d.t.Errorf("%d files done and left %+v, not %d", done.Files, done.Left, files)
	}
}

// Everything a round does in a folder, put back and done again.
func TestARoundIsPutBack(t *testing.T) {
	d := newDesk(t, map[string]string{
		"notes.md": "one", "same.txt": "x", "photo.jpg": "pixels", "ignored/build.log": "log",
		"old/a.txt": "a", "old/deep/b.txt": "b", "run.sh": "echo", "swap": "a file",
	})
	d.must(os.Mkdir(filepath.Join(d.root, "empty"), 0o755))
	d.must(os.Symlink("notes.md", filepath.Join(d.root, "link")))
	was := d.tree()
	d.work(func() {
		d.write("notes.md", "two")
		d.remove("photo.jpg")
		d.write("ignored/build.log", "gol") // as long as it was
		d.write("new.txt", "n")
		d.write("made/x/y.txt", "y")
		d.write("made/z.txt", "z")
		d.remove("old")
		d.remove("empty")
		d.must(os.Chmod(filepath.Join(d.root, "run.sh"), 0o755))
		d.remove("link")
		d.must(os.Symlink("same.txt", filepath.Join(d.root, "link")))
		d.remove("swap")
		d.write("swap/in.txt", "a folder")
	})
	result := d.tree()
	d.expect(d.plan(0), "gone empty/ 0", "changed ignored/build.log", "changed link", "made made/ 2", "made new.txt", "changed notes.md",
		"gone old/ 2", "gone photo.jpg", "changed run.sh", "gone swap", "made swap/ 1")
	d.clean(d.back(0), 12)
	d.same("put back", was)
	if left := d.plan(0); len(left) > 0 {
		t.Errorf("still to put back:\n%s", lines(left))
	}
	done, err := d.Undo(t.Context(), thread, 0)
	d.must(err)
	d.clean(done, 12)
	d.same("undone", result)
	d.clean(d.back(0), 12)
	d.same("put back once more", was)
}

func TestOneFileIsPutBackByItself(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1", "b": "1"})
	d.work(func() { d.write("a", "2"); d.write("b", "2") })
	done, err := d.PutBack(t.Context(), thread, 0, []string{"a"}, nil)
	d.must(err)
	d.clean(done, 1)
	d.same("after one", map[string]string{"a": "1 (644)", "b": "2 (644)"})
	d.expect(d.plan(0), "changed b")
	r, err := d.Rounds(t.Context(), thread)
	d.must(err)
	if len(r) != 1 || r[0].Files != 2 || r[0].Back != 1 {
		t.Errorf("rounds: %+v", r)
	}
}

// Must hold: what the user changed after the round is named, and stays unless
// they say so.
func TestWhatTheUserChangedSinceIsLeftAloneUnlessTheyAgree(t *testing.T) {
	d := newDesk(t, map[string]string{"edited": "1", "replaced": "1", "deleted": "1", "back again": "1", "untouched": "1", "in/one": "1"})
	d.work(func() {
		for _, f := range []string{"edited", "replaced", "deleted", "untouched"} {
			d.write(f, "22")
		}
		d.write("made", "2")
		d.write("folder/a", "2")
		d.remove("back again")
		d.remove("in")
	})
	d.write("edited", "33")
	d.write("tmp", "33")
	d.must(os.Rename(filepath.Join(d.root, "tmp"), filepath.Join(d.root, "replaced")))
	d.remove("deleted")
	d.write("made", "33")
	d.write("folder/b", "33")
	d.write("back again", "33")
	mine := d.tree()
	d.expect(d.plan(0), "gone back again since", "changed deleted since", "changed edited since", "made folder/ 1 since", "gone in/ 1", "made made since", "changed replaced since", "changed untouched")

	done := d.back(0)
	if done.Files != 2 || len(done.Left) != 6 {
		t.Errorf("done: %+v", done)
	}
	for _, l := range done.Left {
		if l.Why != putback.WhySince {
			t.Errorf("left %+v", l)
		}
	}
	mine["untouched"], mine["in/one"] = "1 (644)", "1 (644)"
	d.same("only what the round left as it was", mine)

	// Agreed to for one, and undone: the words of the user are there again.
	d.clean(d.backOnly(0, "edited"), 1)
	if got := d.tree()["edited"]; got != "1 (644)" {
		t.Errorf("edited is %q", got)
	}
	_, err := d.Undo(t.Context(), thread, 0)
	d.must(err)
	mine["untouched"] = "22 (644)"
	delete(mine, "in/one")
	d.same("undone", mine)

	d.clean(d.back(0, paths(d.plan(0))...), 8)
	d.same("all agreed to", map[string]string{"edited": "1 (644)", "replaced": "1 (644)", "deleted": "1 (644)", "back again": "1 (644)", "untouched": "1 (644)", "in/one": "1 (644)"})
}

func (d *desk) backOnly(round int, path string) putback.Done {
	d.t.Helper()
	done, err := d.PutBack(d.t.Context(), thread, round, []string{path}, []string{path})
	d.must(err)
	return done
}

// The list the user saw may be old by the time they agree.
func TestAChangeAfterThePlanIsNotOverwritten(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1"})
	d.work(func() { d.write("a", "2") })
	plan := d.plan(0)
	d.write("a", "33")
	done, err := d.PutBack(t.Context(), thread, 0, paths(plan), nil)
	d.must(err)
	if done.Files != 0 || len(done.Left) != 1 || done.Left[0].Path != "a" || done.Left[0].Why != putback.WhySince {
		t.Errorf("done: %+v", done)
	}
	d.same("untouched", map[string]string{"a": "33 (644)"})
}

// The user may save a file between the last look at it and the trade.
func TestAFileSavedInTheLastMomentStays(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1", "gone": "1"})
	d.work(func() { d.write("a", "2"); d.write("made", "2"); d.write("dir/x", "2"); d.remove("gone") })
	for _, f := range []string{"a", "made", "dir/x", "gone"} {
		d.write(f, "33")
	}
	mine := d.tree()
	d.must(d.PowerCut(t.Context(), thread, 0)) // trades without a look before
	d.same("untouched", mine)
}

// An undo is as careful with the user's files as putting back.
func TestUndoLeavesWhatTheUserChanged(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1", "b": "1", "gone": "1"})
	d.work(func() { d.write("a", "2"); d.write("b", "2"); d.remove("gone"); d.write("made", "2") })
	d.clean(d.back(0), 4)
	d.write("a", "33")
	d.write("gone", "33")
	d.write("made", "33")
	done, err := d.Undo(t.Context(), thread, 0)
	d.must(err)
	if done.Files != 1 || len(done.Left) != 3 {
		t.Errorf("done: %+v", done)
	}
	d.same("undone", map[string]string{"a": "33 (644)", "b": "2 (644)", "gone": "33 (644)", "made": "33 (644)"})
}

// Must hold: a file that did not go back is named and not counted.
func TestWhatCannotBePutBackIsSaid(t *testing.T) {
	d := newDesk(t, map[string]string{"shut/a": "1", "shut/gone": "1", "b": "1"})
	d.work(func() { d.write("shut/a", "2"); d.write("shut/made", "2"); d.remove("shut/gone"); d.write("b", "2") })
	d.must(os.Chmod(filepath.Join(d.root, "shut"), 0o555))
	t.Cleanup(func() { os.Chmod(filepath.Join(d.root, "shut"), 0o755) })
	done := d.back(0)
	if done.Files != 1 || len(done.Left) != 3 {
		t.Errorf("done: %+v", done)
	}
	for _, l := range done.Left {
		if l.Why != putback.WhyError || l.Detail == "" {
			t.Errorf("left %+v", l)
		}
	}
	d.same("only one", map[string]string{"shut/a": "2 (644)", "shut/made": "2 (644)", "b": "1 (644)"})
	d.expect(d.plan(0), "changed shut/a", "gone shut/gone", "made shut/made")
}

// Must hold: what was never kept is said before and after, and not counted.
func TestWhatWasNotKeptIsSaid(t *testing.T) {
	putback.InCloud(t, "far.mov")
	d := newDesk(t, map[string]string{"secret": "1", "far.mov": "1", "still.mov": "1", "a": "1", "in/secret": "1", "in/b": "1"})
	for _, f := range []string{"secret", "in/secret"} {
		d.must(os.Chmod(filepath.Join(d.root, f), 0))
	}
	d.work(func() {
		d.remove("secret")
		d.write("far.mov", "22")
		d.write("a", "2")
		d.remove("in")
	})
	d.expect(d.plan(0), "changed a", "changed far.mov cloud", "gone in/ 1", "gone in/secret unread", "gone secret unread")
	done := d.back(0)
	whys := map[string]putback.Why{}
	for _, l := range done.Left {
		whys[l.Path] = l.Why
	}
	if want := map[string]putback.Why{"far.mov": putback.WhyCloud, "secret": putback.WhyUnread, "in/secret": putback.WhyUnread}; done.Files != 2 || !maps.Equal(whys, want) {
		t.Errorf("done: %+v", done)
	}
	d.same("the rest is back", map[string]string{"far.mov": "22 (644)", "still.mov": "1 (644)", "a": "1 (644)", "in/b": "1 (644)"})
}

func TestAFolderThatCannotBeKeptIsSaid(t *testing.T) {
	for want, err := range map[putback.Why]error{putback.WhyOtherDisk: unix.EXDEV, putback.WhyNoRoom: unix.ENOSPC} {
		t.Run(string(want), func(t *testing.T) {
			putback.CloneFails(t, err)
			d := newDesk(t, map[string]string{"a": "1"})
			d.work(func() { d.write("a", "2") })
			r, err := d.Rounds(t.Context(), thread)
			d.must(err)
			if len(r) != 1 || r[0].Why != want || r[0].Open {
				t.Errorf("rounds: %+v", r)
			}
			if _, err := d.Plan(t.Context(), thread, 0); !errors.Is(err, putback.ErrNothing) {
				t.Errorf("plan: %v", err)
			}
		})
	}
}

// Only the content counts, and not what the disk says of a file.
func TestWhatIsAChange(t *testing.T) {
	d := newDesk(t, map[string]string{"touched": "1", "forged": "1", ".DS_Store": "1", "case.md": "1"})
	d.work(func() {
		path := filepath.Join(d.root, "forged")
		info, err := os.Stat(path)
		d.must(err)
		d.write("forged", "2")
		d.must(os.Chtimes(path, info.ModTime(), info.ModTime()))
		d.write("touched", "1")
		d.write(".DS_Store", "22")
		d.must(os.Rename(filepath.Join(d.root, "case.md"), filepath.Join(d.root, "Case.md")))
	})
	d.expect(d.plan(0), "made Case.md", "gone case.md", "changed forged")
	d.clean(d.back(0), 3)
	d.same("put back", map[string]string{"touched": "1 (644)", "forged": "1 (644)", ".DS_Store": "22 (644)", "case.md": "1 (644)"})
}

func TestRoundsArePutBackEachByItself(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1", "b": "1"})
	d.work(func() { d.write("a", "2"); d.write("dir/x", "2") })
	d.work(func() { d.write("a", "3"); d.write("b", "3"); d.write("dir/y", "3") })
	d.expect(d.plan(0), "changed a since", "made dir/ 1 since")
	d.clean(d.back(1), 3)
	d.same("without the second", map[string]string{"a": "2 (644)", "b": "1 (644)", "dir/x": "2 (644)"})
	d.expect(d.plan(0), "changed a", "made dir/ 1")
	d.clean(d.back(0), 2)
	d.same("without either", map[string]string{"a": "1 (644)", "b": "1 (644)"})
}

// A round that was cut off and went on is one round. What the user did in between
// is theirs.
func TestARoundThatWentOnIsOne(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1", "b": "1", "c": "1"})
	d.work(func() { d.write("a", "2"); d.write("b", "2"); d.write("dir/x", "2"); d.write("came", "2") })
	d.write("b", "mine")
	d.round = 0
	d.work(func() {
		d.write("a", "3")
		d.write("b", "3")
		d.write("c", "3")
		d.write("dir/x", "3")
		d.remove("came")
	})
	r, err := d.Rounds(t.Context(), thread)
	d.must(err)
	if len(r) != 1 || r[0].Files != 4 {
		t.Errorf("rounds: %+v", r)
	}
	d.expect(d.plan(0), "changed a", "changed b since", "changed c", "made dir/ 1")
	done := d.back(0)
	if len(done.Left) != 1 || done.Left[0].Path != "b" {
		t.Errorf("done: %+v", done)
	}
	d.same("what the user wrote in between is there", map[string]string{"a": "1 (644)", "b": "mine (644)", "c": "1 (644)"})
}

// What happens in the folder after the thread stopped is not its work, whenever
// the app gets to look.
func TestWhatComesAfterTheLastMarkIsTheUsers(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1", "b": "1", "c": "1"})
	d.begin()
	d.write("a", "2")
	d.must(d.Mark(t.Context(), thread))
	d.write("b", "mine")
	d.write("sub/new", "mine")
	d.remove("c")
	open, err := d.Unsettled(t.Context())
	d.must(err)
	if !slices.Equal(open, []int64{thread}) {
		t.Errorf("unsettled: %v", open)
	}
	d.must(d.Settle(t.Context(), thread))
	d.expect(d.plan(0), "changed a", "changed b since", "gone c since", "made sub/ 1 since")
}

func TestAPowerCutInTheMiddle(t *testing.T) {
	files := map[string]string{"a": "1", "b": "1", "in/c": "1"}
	work := func(d *desk) { d.write("a", "2"); d.write("made", "2"); d.remove("in"); d.remove("b") }
	t.Run("while putting back", func(t *testing.T) {
		d := newDesk(t, files)
		was := d.tree()
		d.work(func() { work(d) })
		result := d.tree()
		d.must(d.PowerCut(t.Context(), thread, 0))
		d.same("it had got to the end", was)
		if left := d.plan(0); len(left) > 0 {
			t.Errorf("still to put back:\n%s", lines(left))
		}
		_, err := d.Undo(t.Context(), thread, 0)
		d.must(err)
		d.same("undone", result)
	})
	t.Run("while settling", func(t *testing.T) {
		d := newDesk(t, files)
		was := d.tree()
		d.begin()
		work(d)
		d.must(d.Mark(t.Context(), thread))
		d.must(d.HalfSettled(t.Context(), thread))
		d.must(d.Settle(t.Context(), thread))
		d.clean(d.back(0), 4)
		d.same("put back", was)
	})
}

func TestAFolderThatMovedKeepsItsOriginals(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1"})
	d.begin()
	d.write("a", "2")
	d.must(d.Mark(t.Context(), thread))
	away := d.root + "-moved"
	d.must(os.Rename(d.root, away))
	if err := d.Settle(t.Context(), thread); !errors.Is(err, putback.ErrFolderGone) {
		t.Errorf("settle: %v", err)
	}
	if _, err := d.Plan(t.Context(), thread, 0); !errors.Is(err, putback.ErrFolderGone) {
		t.Errorf("plan: %v", err)
	}
	d.must(os.Rename(away, d.root))
	d.must(d.Settle(t.Context(), thread))
	d.clean(d.back(0), 1)
	d.must(os.Rename(d.root, away))
	if _, err := d.PutBack(t.Context(), thread, 0, []string{"a"}, nil); !errors.Is(err, putback.ErrFolderGone) {
		t.Errorf("put back: %v", err)
	}
	d.must(os.Rename(away, d.root))
}

// A link put where a folder was leads out of the folder. Nothing is written there.
func TestNothingIsWrittenThroughALink(t *testing.T) {
	d := newDesk(t, map[string]string{"in/a": "1"})
	d.work(func() { d.write("in/a", "2") })
	outside := real(t)
	d.must(os.WriteFile(filepath.Join(outside, "a"), []byte("theirs"), 0o644))
	d.remove("in")
	d.must(os.Symlink(outside, filepath.Join(d.root, "in")))
	if done := d.back(0, "in/a"); done.Files != 0 || len(done.Left) != 1 {
		t.Errorf("done: %+v", done)
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "a")); string(b) != "theirs" {
		t.Errorf("outside there is %q", b)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=x", "-c", "user.email=x@x", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestARepository(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1", ".gitignore": "ignored\n", "ignored": "1"})
	git(t, d.root, "init", "-q")
	git(t, d.root, "add", ".")
	git(t, d.root, "commit", "-qm", "one")
	d.work(func() { d.write("a", "2") })
	d.work(func() {
		d.write("a", "3")
		d.write("ignored", "3")
		git(t, d.root, "commit", "-qam", "two")
	})
	r, err := d.Rounds(t.Context(), thread)
	d.must(err)
	if len(r) != 2 || !r[0].Commits || r[1].Commits {
		t.Errorf("rounds: %+v", r)
	}
	d.expect(d.plan(1), "changed a", "changed ignored")
	d.clean(d.back(1), 2)
	git(t, d.root, "log", "-1", "HEAD~1") // the commits are all there

	d.work(func() { d.remove(".git") })
	d.expect(d.plan(2), "gone .git/ 0")
	d.back(2)
	git(t, d.root, "log", "-1", "HEAD~1")
}

func TestOriginalsAreClearedAway(t *testing.T) {
	names := func(d *desk) []string {
		all, err := os.ReadDir(d.kept)
		d.must(err)
		var out []string
		for _, e := range all {
			out = append(out, e.Name())
		}
		return out
	}
	d := newDesk(t, map[string]string{"a": "1", "locked": "1", "shut/b": "1"})
	d.must(unix.Chflags(filepath.Join(d.root, "locked"), unix.UF_IMMUTABLE))
	d.must(os.Chmod(filepath.Join(d.root, "shut"), 0o555))
	t.Cleanup(func() {
		unix.Chflags(filepath.Join(d.root, "locked"), 0)
		os.Chmod(filepath.Join(d.root, "shut"), 0o755)
	})
	d.work(func() {
		d.write("a", "2")
		d.must(unix.Chflags(filepath.Join(d.root, "locked"), 0))
		d.remove("locked")
	})
	d.must(d.Clear(t.Context()))
	if got := names(d); len(got) != 1 {
		t.Errorf("after a round there is %v", got)
	}
	kept := 0
	filepath.WalkDir(d.kept, func(_ string, e fs.DirEntry, _ error) error {
		if !e.IsDir() {
			kept++
		}
		return nil
	})
	if kept != 2 {
		t.Errorf("%d files are kept of two that changed", kept)
	}

	const month = 30 * 24 * time.Hour
	d.clock = d.clock.Add(month - time.Hour)
	d.must(d.Expire(t.Context(), month))
	d.expect(d.plan(0), "changed a", "gone locked")
	d.clock = d.clock.Add(2 * time.Hour)
	d.must(d.Expire(t.Context(), month))
	d.must(d.Clear(t.Context()))
	if got := names(d); len(got) != 0 {
		t.Errorf("after a month there is %v", got)
	}
	r, err := d.Rounds(t.Context(), thread)
	d.must(err)
	if len(r) != 1 || !r[0].Expired {
		t.Errorf("rounds: %+v", r)
	}
	if _, err := d.PutBack(t.Context(), thread, 0, []string{"a"}, nil); !errors.Is(err, putback.ErrNothing) {
		t.Errorf("put back: %v", err)
	}
}

func TestABeginThatIsCutOffLeavesNothing(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.Begin(ctx, 1, thread, 0, d.root); !errors.Is(err, context.Canceled) {
		t.Errorf("begin: %v", err)
	}
	if r, err := d.Rounds(t.Context(), thread); err != nil || len(r) != 0 {
		t.Errorf("rounds: %+v, %v", r, err)
	}
}

// The clone is not for Time Machine: while a round runs it is a second copy of all.
func TestBackupsLeaveTheOriginalsOut(t *testing.T) {
	d := newDesk(t, map[string]string{"a": "1"})
	d.work(func() {})
	out, err := exec.Command("tmutil", "isexcluded", d.kept).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "[Excluded]") {
		t.Errorf("tmutil: %s %v", out, err)
	}
}
