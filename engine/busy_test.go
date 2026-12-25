package engine_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func busyWith(t *testing.T, w *enginetest.World, want ...string) {
	t.Helper()
	w.Settle()
	r, err := w.Busy(ctx)
	w.Must(err)
	var got []string
	for _, x := range r.Reasons {
		got = append(got, strings.TrimSpace(fmt.Sprintln(x.What, x.Whale, x.Title)))
	}
	if strings.Join(got, "、") != strings.Join(want, "、") || r.Busy != (len(want) > 0) {
		t.Errorf("busy %v with %v, want %v", r.Busy, got, want)
	}
	release, busy := w.Hold()
	if len(busy) != len(want) {
		t.Errorf("Hold says %+v", busy)
	}
	if release != nil {
		release()
	}
}

func TestWhatCountsAsBusy(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		busyWith(t, w)
		k := w.StartTask(a, "整理发票", long)
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Do("bash", rm, "清一下") }, func(t *enginetest.Turn) { t.Job("make"); t.Say("在编") })
		w.Say(b, "清理")
		busyWith(t, w, "task 小蓝 整理发票", "asking 阿白")
		w.Must(w.StopTask(ctx, k.ID))
		w.Must(w.Approve(ctx, w.Waits().ID))
		busyWith(t, w)
		w.Say(b, "编译")
		busyWith(t, w, "commands 阿白")
		w.Must(w.Stop(ctx, b))
		makeRoutine(w, a, daily("早报"))
		w.Sleep(8*time.Hour + 50*time.Minute)
		busyWith(t, w)
		w.Sleep(time.Until(time.Date(2000, 1, 1, 8, 58, 30, 0, time.UTC)))
		busyWith(t, w, "routine 小蓝 早报")
	})
}

func TestTidyingUpCountsAsBusy(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("x") })
		w.Dsh.Play(id, fill(300_000))
		w.Say(id, "一")
		busyWith(t, w, "tidying 小蓝")
	})
}

func TestTheEndOfWorkIsAnEvent(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Events()
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("好") })
		w.Say(id, "一")
		w.Sleep(2 * time.Minute)
		var got []bool
		for _, e := range w.Events() {
			if e.Kind == engine.BusyChanged {
				got = append(got, e.Busy.Busy)
			}
		}
		if len(got) < 2 || !got[0] || got[len(got)-1] {
			t.Errorf("busy went %v", got)
		}
	})
}

func TestNothingStartsWhileHeld(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		release, busy := w.Hold()
		if len(busy) > 0 {
			t.Fatalf("busy: %+v", busy)
		}
		w.Say(id, "在吗")
		w.Sleep(10 * time.Hour)
		if n := len(w.Dsh.Prompts()); n != 0 {
			t.Errorf("%d messages went to dsh", n)
		}
		if n := len(runs(w, r.ID)); n != 0 {
			t.Errorf("%d runs", n)
		}
		release()
		release()
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, id), "user sent: 在吗", "whale done: ok", "routine done: 早报")
	})
}

// The application quits to be replaced by a new version while tasks are at
// work: each one says from then on how it was left.
func TestAnUpdateInTheMiddleOfTasks(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Say("一半"); t.Job("make"); t.Hang() })
		// One that never got to begin, as dsh has to be restarted for it.
		dir := t.TempDir()
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{dir}}))
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("task_start", args{"title": "归档", "brief": "x", "folder": dir}) })
		w.Say(id, "再归档")
		if x := w.TaskNow(2); x.Wait.For != engine.WaitOthers || x.Phase != engine.TaskRunning {
			t.Errorf("the second task is %+v", x)
		}
		if _, busy := w.Hold(); len(busy) != 2 || busy[0].Title != "整理" {
			t.Errorf("Hold says %+v", busy)
		}
		w.Must(w.Close())
		var phases string
		w.Must(w.DB.QueryRow(`SELECT group_concat(phase) FROM task`).Scan(&phases))
		if phases != "interrupted,interrupted" {
			t.Errorf("the closed engine leaves its tasks %s", phases)
		}
		w.Reopen()
		if k := phase(t, w, k.ID, engine.TaskInterrupted); !k.Resumes {
			t.Error("the first one can go on where it was")
		}
		if k := phase(t, w, 2, engine.TaskInterrupted); k.Resumes {
			t.Error("the second one has nothing to go on with")
		}
		contains(t, "conversation", chat(w, id), "应用关了，没做完，跑着的命令一起停了：make")
		busyWith(t, w)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		phase(t, w, k.ID, engine.TaskClaimed)
		contains(t, "it goes on in its session", w.Dsh.TaskChat(id)[0].Text, "was cut off")
		lacks(t, "with no need of the brief", w.Dsh.TaskChat(id)[0].Text, "The job:")
		w.Must(w.ContinueTask(ctx, 2, 0))
		phase(t, w, 2, engine.TaskClaimed)
	})
}
