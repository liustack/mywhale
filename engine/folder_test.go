package engine_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// attached gives a whale a folder of its own, as the user does on its goal.
func attached(w *enginetest.World, id int64) string {
	w.T.Helper()
	dir := real(w.T)
	w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{dir}}))
	return dir
}

// startIn has a whale start a task in a folder, and gives the task.
func startIn(w *enginetest.World, id int64, title, folder string, scenes ...enginetest.Scene) engine.Task {
	w.T.Helper()
	return startWith(w, id, title, args{"folder": folder}, scenes...)
}

// startBeside starts one in a folder that may go on beside another task there.
func startBeside(w *enginetest.World, id int64, title, folder string, scenes ...enginetest.Scene) engine.Task {
	w.T.Helper()
	return startWith(w, id, title, args{"folder": folder, "parallel": true}, scenes...)
}

func startWith(w *enginetest.World, id int64, title string, more args, scenes ...enginetest.Scene) engine.Task {
	w.T.Helper()
	a := args{"title": title, "brief": "把" + title + "做完"}
	for k, v := range more {
		a[k] = v
	}
	w.Dsh.PlayTask(id, scenes...)
	w.Dsh.Play(id, func(turn *enginetest.Turn) {
		if answer, refused := turn.Ours("task_start", a); refused {
			w.T.Errorf("task_start: %s", answer)
		}
		turn.Say("交给任务了")
	})
	w.Say(id, title)
	all, err := w.Tasks(ctx, id)
	w.Must(err)
	if len(all) == 0 || all[0].Title != title {
		w.T.Fatalf("no task %s: %+v", title, all)
	}
	return all[0]
}

func putIn(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// dsh lets a session write where it works and nowhere else, so a task that
// changes a folder of the user works in that folder.
func TestATaskWorksInItsFolder(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "日常的事")
		id := w.NewWhale("小蓝", "把 1.4 发出去")
		mine := attached(w, id)
		starts := len(w.Dsh.Starts())
		k := startIn(w, id, "改版本号", mine, long)
		if len(w.Dsh.Starts()) != starts {
			t.Error("dsh was started again for a folder")
		}
		told := w.Dsh.TaskChat(id)
		if dir := w.Dsh.Dir(told[0].Session); dir != mine {
			t.Errorf("it works in %s", dir)
		}
		if k.Folder != mine || k.Copy != "" || k.WorkDir != mine {
			t.Errorf("the task %+v", k)
		}
		contains(t, "the brief", told[0].Text, "把改版本号做完", mine, "AGENTS.md", "把 1.4 发出去", "改版本号")
		lacks(t, "the brief", told[0].Text, filepath.Join(w.Dir, "whales"))
	})
}

func TestATaskTellsHowManyFilesItChanged(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		putIn(t, mine, "same.txt", "x")
		putIn(t, mine, "old.txt", "x")
		k := startIn(w, id, "改两处", mine, func(turn *enginetest.Turn) {
			putIn(t, mine, "old.txt", "changed")
			turn.Done("改好了", evidence{"kind": "file", "path": putIn(t, mine, "new.txt", "x")})
		})
		if k = phase(t, w, k.ID, engine.TaskVerified); k.Changed != 2 {
			t.Errorf("it changed %d files", k.Changed)
		}
	})
}

// A folder is open to the whale it was added for, and to no other.
func TestAFolderIsOnlyForTheWhaleItWasAddedFor(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		mine := attached(w, id)
		w.Dsh.Play(other, func(turn *enginetest.Turn) {
			if answer, refused := turn.Ours("task_start", args{"title": "一", "brief": "x", "folder": mine}); !refused || !strings.Contains(answer, "folder_request") {
				t.Errorf("a task in the folder of another whale: %s", answer)
			}
		})
		w.Say(other, "干活")
		if all, err := w.Tasks(ctx, other); err != nil || len(all) != 0 {
			t.Errorf("tasks: %+v, %v", all, err)
		}
	})
}

// What the whale may change is up to it, also in a task.
func TestATaskOfAWhaleThatMayOnlyReadAsksForEachChange(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		read := whale.PermissionReadOnly
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Permission: &read}))
		var level engine.Permission
		startIn(w, id, "改一处", mine, func(turn *enginetest.Turn) { level = turn.Permission(); turn.Hang() })
		if level != whale.PermissionReadOnly {
			t.Errorf("the task may do %q", level)
		}
	})
}

func repo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := real(t)
	for _, a := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-q", "-m", "one"}} {
		if a[0] == "add" {
			putIn(t, dir, "a.txt", "one")
		}
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, a...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	return dir
}

// A second task in a repository waits its turn too, unless the whale asks for the
// two to go on at once: the engine does not decide that by itself.
func TestASecondTaskInARepositoryWaitsUnlessAskedOtherwise(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		code := repo(t)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{code}}))
		first := startIn(w, id, "修登录", code, long)
		second := startIn(w, id, "修注册", code, long)
		second = phase(t, w, second.ID, engine.TaskRunning)
		if second.Wait.For != engine.WaitFolder || second.Wait.Task != first.ID || second.Copy != "" {
			t.Errorf("the second one: %+v", second)
		}
		if n := len(w.Dsh.TaskChat(id)); n != 1 {
			t.Errorf("%d tasks were told to start", n)
		}
		if _, err := os.Stat(filepath.Join(w.Dir, "copies")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a copy was made: %v", err)
		}
	})
}

// Two tasks that change one repository at once, as the whale asked for, do not
// get in each other's way: the one that comes second works in a copy.
func TestASecondTaskInARepositoryWorksInACopyWhenAsked(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		code := repo(t)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{code}}))
		first := startIn(w, id, "修登录", code, long)
		second := startBeside(w, id, "修注册", code, long)
		second = phase(t, w, second.ID, engine.TaskRunning)
		copy := filepath.Join(w.Dir, "copies", "2")
		if second.Copy != copy || second.Folder != code || !strings.HasPrefix(second.Branch, "mywhale/task-2-") {
			t.Errorf("the second one: %+v", second)
		}
		if got, err := os.ReadFile(filepath.Join(copy, "a.txt")); err != nil || string(got) != "one" {
			t.Errorf("the copy holds %q, %v", got, err)
		}
		// What is in it is work of the whale, like what is in its folder.
		if w.Private(filepath.Join(copy, "a.txt")) || !w.Private(filepath.Join(w.Dir, "copies")) {
			t.Error("the copy is taken for the records of the app")
		}
		told := w.Dsh.TaskChat(id)
		if len(told) != 2 || w.Dsh.Dir(told[0].Session) != code || w.Dsh.Dir(told[1].Session) != copy {
			t.Fatalf("what the tasks were told: %+v", told)
		}
		contains(t, "the brief of the second", told[1].Text, copy, second.Branch, "Commit")
		if k := w.TaskNow(first.ID); k.Copy != "" {
			t.Errorf("the first one: %+v", k)
		}
	})
}

// Without git there is no copy to be had, so the second one waits its turn, even
// when the whale would have them both go on.
func TestASecondTaskInAFolderWaitsForTheFirst(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		first := startIn(w, id, "整理一", mine, func(turn *enginetest.Turn) {
			turn.Pause(time.Hour)
			turn.Done("好了")
		})
		second := startBeside(w, id, "整理二", mine, func(turn *enginetest.Turn) { turn.Done("也好了") })
		second = phase(t, w, second.ID, engine.TaskRunning)
		if second.Wait.For != engine.WaitFolder || second.Wait.Task != first.ID || second.Copy != "" {
			t.Errorf("the second one: %+v", second)
		}
		if n := len(w.Dsh.TaskChat(id)); n != 1 {
			t.Errorf("%d tasks were told to start", n)
		}
		w.Sleep(2 * time.Hour)
		phase(t, w, first.ID, engine.TaskClaimed)
		if k := phase(t, w, second.ID, engine.TaskClaimed); k.Wait.For != "" {
			t.Errorf("it still waits: %+v", k.Wait)
		}
		if told := w.Dsh.TaskChat(id); len(told) != 2 || w.Dsh.Dir(told[1].Session) != mine {
			t.Errorf("what the tasks were told: %+v", told)
		}
	})
}

// One inside the folder of another counts as the same.
func TestATaskInAFolderInsideWaitsToo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		inner := filepath.Join(mine, "inner")
		w.Must(os.Mkdir(inner, 0o755))
		first := startIn(w, id, "整理外面", mine, long)
		if k := startIn(w, id, "整理里面", inner, long); w.TaskNow(k.ID).Wait.Task != first.ID {
			t.Errorf("the second one: %+v", w.TaskNow(k.ID))
		}
	})
}

// The application asks nobody where the folder went.
func TestATaskWhoseFolderIsGoneDoesNotBegin(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		inner := filepath.Join(mine, "inner")
		w.Must(os.Mkdir(inner, 0o755))
		first := startIn(w, id, "整理外面", mine, func(turn *enginetest.Turn) { turn.Pause(time.Hour); turn.Done("好了") })
		second := startIn(w, id, "整理里面", inner, func(turn *enginetest.Turn) { turn.Done("好了") })
		w.Must(os.Remove(inner))
		w.Sleep(2 * time.Hour)
		phase(t, w, first.ID, engine.TaskClaimed)
		if k := phase(t, w, second.ID, engine.TaskInterrupted); k.Why == nil || k.Why.Kind != engine.NoticeFolderGone || k.Why.Detail != inner {
			t.Errorf("why: %+v", k.Why)
		}
	})
}

// A task that changes a web page in a folder of the user hears what is wrong with
// it before it closes, as present tells the chat, once for each version of it.
func TestATaskHearsWhatIsWrongWithAPageItChanged(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		menu := putIn(t, mine, "菜单.html", "fine")
		var told []string
		var refused []bool
		done := func(turn *enginetest.Turn) {
			answer, no := turn.Done("加好了")
			told, refused = append(told, answer), append(refused, no)
		}
		first := startIn(w, id, "加时钟", mine, func(turn *enginetest.Turn) {
			write(turn, "菜单.html", "broken")
			done(turn)
			done(turn) // as it is, it has been told
		})
		w.Sleep(2 * looksTime)
		phase(t, w, first.ID, engine.TaskClaimed)
		if !slices.Equal(refused, []bool{true, false}) {
			t.Fatalf("refused %v: %q", refused, told)
		}
		contains(t, "what it was told", told[0], menu, "line 3", "call task_finish again")

		told, refused = nil, nil
		second := startIn(w, id, "修时钟", mine, func(turn *enginetest.Turn) {
			write(turn, "菜单.html", "broken again")
			done(turn)
			write(turn, "菜单.html", "fine with a clock")
			done(turn)
		})
		w.Sleep(2 * looksTime)
		phase(t, w, second.ID, engine.TaskClaimed)
		if !slices.Equal(refused, []bool{true, false}) {
			t.Fatalf("refused %v: %q", refused, told)
		}
		if l, ok, err := w.PageLook(ctx, id, menu); err != nil || !ok || l.State != engine.PageGood {
			t.Errorf("the page as it is now: %+v, %v, %v", l, ok, err)
		}
	})
}

// A whale knows which folders the user gave it, from the next thing it is told,
// and stops being told of one once it is taken back.
func TestAWhaleKnowsTheFoldersItWasGiven(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "在吗")
		lacks(t, "before", w.Dsh.Resident(id), "folders")
		mine, more := real(t), real(t)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{mine, more}}))
		w.Say(id, "看看我的文件夹")
		contains(t, "with two", w.Dsh.Resident(id), "## Your folders", "- "+mine+"\n", "- "+more+"\n")
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{more}}))
		w.Say(id, "收回一个")
		contains(t, "with one", w.Dsh.Resident(id), "- "+more+"\n")
		lacks(t, "with one", w.Dsh.Resident(id), mine)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{}}))
		w.Say(id, "都收回")
		lacks(t, "with none", w.Dsh.Resident(id), "## Your folders", more)
	})
}
