package engine_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// told gives the notifications since the last call, a line for each.
func told(w *enginetest.World) []string {
	var out []string
	for _, n := range w.Notifications() {
		out = append(out, string(n.Kind)+": "+n.Whale+": "+about(n))
	}
	return out
}

// about puts what a notification is about in one line, as codes and names.
func about(n engine.Notification) string {
	var all []string
	for _, a := range n.About {
		switch {
		case a.Ask != nil:
			all = append(all, a.Ask.Text)
		case a.Told != nil:
			all = append(all, a.Told.Title+" "+a.Told.Remind)
		case a.Title != "":
			all = append(all, a.Title)
		case a.Outcome != nil:
			all = append(all, a.Outcome.Title)
		}
	}
	return strings.Join(all, "|")
}

func wantTold(t *testing.T, w *enginetest.World, want ...string) {
	t.Helper()
	w.Sleep(10 * time.Second)
	got := told(w)
	if len(got) != len(want) {
		t.Errorf("notifications: %q, want %q", got, want)
		return
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			t.Errorf("notification %q, want %q", got[i], want[i])
		}
	}
}

func TestWhatIsNotified(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		wantTold(t, w)

		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Do("bash", rm, "清一下"); t.Done("好了") })
		wantTold(t, w, "needs_you: 小蓝: 清一下")
		w.Must(w.Approve(ctx, w.Waits().ID))
		wantTold(t, w, "task_done: 小蓝: 整理")
		if n := w.TaskNow(k.ID); n.Phase != engine.TaskClaimed {
			t.Fatal(n.Phase)
		}
		w.Sleep(time.Hour)
		w.StartTask(id, "下载", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		wantTold(t, w, "task_failed: 小蓝: 下载")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Question(engine.Question{ID: "q", Text: "哪个"}) })
		w.Say(id, "选")
		wantTold(t, w, "needs_you: 小蓝: 哪个")
		w.Sleep(time.Hour)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("whale_propose", args{"name": "阿白", "duty": "管账", "message": "管账"})
		})
		w.Must(w.Stop(ctx, id))
		w.Say(id, "加一头")
		wantTold(t, w, "needs_you: 小蓝: 管账")
		makeRoutine(w, id, daily("早报"))
		w.Sleep(24 * time.Hour)
		wantTold(t, w, "routine_done: 小蓝: 早报")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 10, Task: 10, Run: 10}))
		w.StartTask(id, "大活", func(t *enginetest.Turn) { t.Spend(20, 0, 1, window); t.Pause(time.Hour) })
		wantTold(t, w, "over_limit: 小蓝: ")
	})
}

func TestTheLimitOfTheDayIsToldOnceADay(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "大活", func(t *enginetest.Turn) { t.Spend(100, 0, 1, window) })
		w.Sleep(time.Hour)
		w.Notifications()
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 50, Task: 1000, Run: 1000}))
		spec := daily("看一眼")
		spec.Trigger.Cron = "0 * * * *"
		makeRoutine(w, id, spec)
		w.Sleep(5 * time.Hour)
		wantTold(t, w, "over_limit: 小蓝: 看一眼")
	})
}

func TestTheOneTheUserLooksAtDoesNotNotify(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.SetFocus(a)
		w.StartTask(a, "一", func(t *enginetest.Turn) { t.Done("好") })
		w.StartTask(b, "二", func(t *enginetest.Turn) { t.Done("好") })
		wantTold(t, w, "task_done: 阿白: 二")
		w.SetFocus(0)
		w.Sleep(time.Hour)
		w.StartTask(a, "三", func(t *enginetest.Turn) { t.Done("好") })
		wantTold(t, w, "task_done: 小蓝: 三")
	})
}

func TestASortThatIsMutedStaysMuted(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.Mute(ctx, engine.NotifyTaskDone, true))
		if err := w.Mute(ctx, "nonsense", true); err == nil {
			t.Error("muted something there is not")
		}
		w.StartTask(id, "一", func(t *enginetest.Turn) { t.Done("好") })
		wantTold(t, w)
		w.Restart()
		if got := settings(t, w).Muted; !slices.Equal(got, []engine.NotificationKind{engine.NotifyTaskDone}) {
			t.Errorf("muted: %v", got)
		}
		w.StartTask(id, "二", func(t *enginetest.Turn) { t.Done("好") })
		w.StartTask(id, "三", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		wantTold(t, w, "task_failed: 小蓝: 三")
		w.Must(w.Mute(ctx, engine.NotifyTaskDone, false))
		w.StartTask(id, "四", func(t *enginetest.Turn) { t.Done("好") })
		wantTold(t, w, "task_done: 小蓝: 四")
	})
}

// Muting what waits for the user mutes what failed and what stopped at a limit
// with it, as there is one switch for them. No other switch does.
func TestWhatOneSwitchMutes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for _, k := range []engine.NotificationKind{engine.NotifyTaskFailed, engine.NotifyOverLimit} {
			if err := w.Mute(ctx, k, true); !errors.Is(err, engine.ErrNotificationKind) {
				t.Errorf("%s has a switch of its own: %v", k, err)
			}
		}
		fail := func(title string) {
			w.StartTask(id, title, func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		}
		over := func(title string) {
			w.StartTask(id, title, func(t *enginetest.Turn) { t.Spend(6_000_000, 0, 1, window); t.Pause(time.Hour) })
		}
		w.Must(w.Mute(ctx, engine.NotifyTaskDone, true))
		w.Must(w.Mute(ctx, engine.NotifyRoutineDone, true))
		fail("一")
		wantTold(t, w, "task_failed: 小蓝: 一")
		over("二")
		wantTold(t, w, "over_limit: 小蓝: ")
		w.Sleep(time.Hour)
		w.Must(w.Mute(ctx, engine.NotifyNeedsYou, true))
		fail("三")
		over("四")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Question(engine.Question{ID: "q", Text: "哪个"}) })
		w.Say(id, "选")
		wantTold(t, w)
	})
}

// What is done can be turned off on the notification itself. What waits for the
// user cannot: a stray click there would hide approvals, failures, limits and
// reminders at once.
func TestWhatCanBeTurnedOffOnTheNotification(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		check := func(kind, off engine.NotificationKind) {
			t.Helper()
			w.Sleep(10 * time.Second)
			if ns := w.Notifications(); len(ns) != 1 || ns[0].Kind != kind || ns[0].Off != off {
				t.Errorf("notifications: %+v, want one of %s that turns off %q", ns, kind, off)
			}
			w.Sleep(time.Hour)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Question(engine.Question{ID: "q", Text: "哪个"}) })
		w.Say(id, "选")
		check(engine.NotifyNeedsYou, "")
		w.Must(w.Stop(ctx, id))
		w.StartTask(id, "一", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		check(engine.NotifyTaskFailed, "")
		w.StartTask(id, "二", func(t *enginetest.Turn) { t.Spend(6_000_000, 0, 1, window); t.Pause(time.Hour) })
		check(engine.NotifyOverLimit, "")
		makeRoutine(w, id, daily("早报"))
		w.Sleep(24 * time.Hour)
		check(engine.NotifyRoutineDone, engine.NotifyRoutineDone)
		w.StartTask(id, "三", func(t *enginetest.Turn) { t.Done("好") })
		check(engine.NotifyTaskDone, engine.NotifyTaskDone)

		// It counts at once, also for what is about to be shown.
		w.StartTask(id, "四", func(t *enginetest.Turn) { t.Done("好") })
		w.Sleep(time.Second)
		w.Must(w.Mute(ctx, engine.NotifyTaskDone, true))
		wantTold(t, w)
	})
}

// A run of a routine that failed is told as what failed is, whatever the
// switch for the runs that went well says.
func TestARunThatFailsIsNotMutedWithTheOthers(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.Mute(ctx, engine.NotifyRoutineDone, true))
		makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		w.Sleep(24 * time.Hour)
		wantTold(t, w)
		w.Dsh.PlayTask(id, bad)
		w.Sleep(24 * time.Hour)
		wantTold(t, w, "task_failed: 小蓝: 早报")
	})
}

func TestAMutedWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, off := w.NewWhale("小蓝", ""), false
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Notify: &off}))
		w.StartTask(id, "一", func(t *enginetest.Turn) { t.Done("好") })
		wantTold(t, w)
	})
}

func TestNotificationsOfASortAreMerged(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for _, title := range []string{"一", "二", "三"} {
			w.StartTask(id, title, func(t *enginetest.Turn) { t.Done("好") })
		}
		w.Sleep(10 * time.Second)
		all := w.Notifications()
		if len(all) != 1 || about(all[0]) != "一|二|三" {
			t.Fatalf("notifications: %+v", all)
		}
		// Another one right after waits, and does not get lost.
		w.StartTask(id, "四", func(t *enginetest.Turn) { t.Done("好") })
		wantTold(t, w)
		w.Sleep(time.Minute)
		wantTold(t, w, "四")
	})
}

func TestWhatIsSettledMeanwhileDoesNotNotify(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", rm, "清一下") })
		w.Say(id, "清")
		w.Must(w.Approve(ctx, w.Waits().ID))
		wantTold(t, w)
	})
}

type brokenNotifier struct{}

func (brokenNotifier) Notify(context.Context, engine.Notification) error { return os.ErrPermission }

func TestANotifierThatFailsIsLogged(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "一", func(t *enginetest.Turn) { t.Done("好") })
		w.Sleep(time.Minute)
		if l := w.Logged(); len(l) != 1 {
			t.Errorf("logged: %q", l)
		}
	}, func(c *engine.Config) { c.Notifier = brokenNotifier{} })
}
