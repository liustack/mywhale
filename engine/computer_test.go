package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/task"
)

func newSystem(c *engine.Config) { c.MacOS = "27.3" }

// operating gives what is known of controlling the computer, and the whales the dsh
// that runs lets do it.
func operating(w *enginetest.World) (engine.ComputerUse, []string) {
	w.T.Helper()
	u, err := w.Computer(ctx)
	w.Must(err)
	var names []string
	starts := w.Dsh.Starts()
	for _, p := range starts[len(starts)-1].Presets {
		if p.Computer && !p.Task { // its long tasks have the same
			if !slices.ContainsFunc(starts[len(starts)-1].Presets, func(t engine.Preset) bool { return t.Task && t.Name == p.Name+"-task" && t.Computer }) {
				w.T.Errorf("the tasks of %s cannot control the computer", p.Name)
			}
			names = append(names, p.Name)
		}
	}
	return u, names
}

func TestTheComputerIsSwitchedOnOnceForAllWhales(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		other := w.NewWhale("阿白", "")
		if u, who := operating(w); u.On || !u.Supported || !u.Usable || who != nil {
			t.Errorf("at first: %+v, %v", u, who)
		}
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("好") })
		w.Say(other, "忙一会")
		w.Must(w.SetComputer(ctx, true))
		if u, who := operating(w); !u.On || !u.Pending || who != nil {
			t.Errorf("while one is at work: %+v, %v", u, who)
		}
		w.Sleep(2 * time.Minute)
		if u, who := operating(w); !u.On || u.Pending || !slices.Equal(who, []string{"whale-1", "whale-2"}) {
			t.Errorf("then: %+v, %v", u, who)
		}
		// One that comes later has it without another word.
		w.NewWhale("后来", "")
		w.Restart()
		if u, who := operating(w); !u.On || !slices.Equal(who, []string{"whale-1", "whale-2", "whale-3"}) {
			t.Errorf("after a restart: %+v, %v", u, who)
		}
		w.Must(w.LetOperate(ctx, other, false))
		w.Sleep(3 * time.Second)
		if u, who := operating(w); !u.On || !slices.Equal(u.Except, []int64{other}) || !slices.Equal(who, []string{"whale-1", "whale-3"}) {
			t.Errorf("one left out: %+v, %v", u, who)
		}
		all, err := w.Whales(ctx, true)
		w.Must(err)
		for _, x := range all {
			if x.Computer != (x.ID != other) {
				t.Errorf("%s: %t", x.Name, x.Computer)
			}
		}
		w.Must(w.LetOperate(ctx, other, true))
		w.Must(w.SetComputer(ctx, false))
		w.Sleep(3 * time.Second)
		if u, who := operating(w); u.On || u.Except != nil || who != nil {
			t.Errorf("switched off: %+v, %v", u, who)
		}
	}, newSystem)
}

// Not everyone is a list of names, which is not the same as nobody: the computer
// stays on, and one who comes later does not have it.
func TestTheComputerIsForWhalesByName(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		other := w.NewWhale("阿白", "")
		w.Must(w.SetComputer(ctx, true))
		w.Must(w.SetOperateEveryone(ctx, false))
		w.Sleep(3 * time.Second)
		if u, who := operating(w); !u.On || u.Everyone || who != nil {
			t.Errorf("nobody named yet: %+v, %v", u, who)
		}
		w.Must(w.LetOperate(ctx, other, true))
		w.NewWhale("后来", "")
		w.Restart()
		if u, who := operating(w); !u.On || u.Everyone || !slices.Equal(u.Only, []int64{other}) || !slices.Equal(who, []string{"whale-2"}) {
			t.Errorf("one is named: %+v, %v", u, who)
		}
		// Off and on again leaves the names as they were.
		w.Must(w.SetComputer(ctx, false))
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		if u, who := operating(w); !u.On || u.Everyone || !slices.Equal(who, []string{"whale-2"}) {
			t.Errorf("off and on again: %+v, %v", u, who)
		}
		w.Must(w.SetOperateEveryone(ctx, true))
		w.Sleep(3 * time.Second)
		if u, who := operating(w); !u.On || !u.Everyone || !slices.Equal(who, []string{"whale-1", "whale-2", "whale-3"}) {
			t.Errorf("for everyone again: %+v, %v", u, who)
		}
	}, newSystem)
}

func TestAnOldSystemHasNoComputerControl(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		if u, _ := operating(w); u.Supported {
			t.Errorf("%+v", u)
		}
		if err := w.SetComputer(ctx, true); err != engine.ErrOldSystem {
			t.Errorf("switched on: %v", err)
		}
	}, func(c *engine.Config) { c.MacOS = "13.6" })
}

// The program of dsh is another one in the lists of System Settings. Without ours
// nobody controls the computer, and everything else goes on.
func TestWithoutTheHelperNobodyControlsTheComputer(t *testing.T) {
	missing := false
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		missing = true
		w.Restart()
		if u, who := operating(w); u.Usable || !u.On || who != nil {
			t.Errorf("%+v, %v", u, who)
		}
		if err := w.SetComputer(ctx, true); !errors.Is(err, engine.ErrNoOperator) {
			t.Errorf("switched on: %v", err)
		}
		if err := w.AskComputer(ctx, computer.Accessibility, computer.Guide{}); !errors.Is(err, engine.ErrNoOperator) {
			t.Errorf("asked: %v", err)
		}
		w.Say(id, "在吗")
		contains(t, "conversation", chat(w, id), "whale done: ok")
	}, newSystem, func(c *engine.Config) {
		if missing {
			c.Operator = nil
		}
	})
}

func TestAHelperOfAnotherDSHIsLeftOut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.OtherHelper = true })
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(5 * time.Second)
		w.Logged()
		if u, who := operating(w); u.Usable || !u.On || who != nil {
			t.Errorf("%+v, %v", u, who)
		}
		if left := w.Health(); len(left) != 0 {
			t.Errorf("health = %+v, the whales can work", left)
		}
		w.Say(id, "在吗")
		contains(t, "conversation", chat(w, id), "whale done: ok")
	}, newSystem)
}

func TestWhatTheUserAllowsShowsByItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.Operator.Allow(computer.None, false)
		if u, _ := operating(w); u.Control != engine.GrantUnasked || u.Screen != engine.GrantUnasked {
			t.Errorf("before anybody looked: %+v", u)
		}
		looking, leave := context.WithCancel(ctx)
		watch := make(chan struct{})
		go func() { defer close(watch); w.WatchComputer(looking) }()
		w.Settle()
		see := func(control, screen engine.Grant) {
			t.Helper()
			w.Sleep(3 * time.Second)
			if u, _ := operating(w); u.Control != control || u.Screen != screen {
				t.Errorf("%s and %s, want %s and %s", u.Control, u.Screen, control, screen)
			}
		}
		see(engine.GrantNone, engine.GrantNone)
		w.Operator.Allow(computer.Some, false)
		see(engine.GrantSome, engine.GrantNone)
		w.Operator.Allow(computer.All, false)
		see(engine.GrantAll, engine.GrantNone)
		if _, renewed := w.Operator.Counts(); renewed != 0 {
			t.Error("dsh lost its helper for nothing")
		}
		// The one dsh has would not see the screen until it is started again.
		w.Operator.Allow(computer.All, true)
		see(engine.GrantAll, engine.GrantAll)
		if _, renewed := w.Operator.Counts(); renewed != 1 {
			t.Errorf("the helper of dsh was started again %d times, want once", renewed)
		}
		w.Logged()
		w.Operator.Break(errors.New("the helper hangs"))
		w.Sleep(time.Minute)
		see(engine.GrantUnknown, engine.GrantUnknown)
		w.Operator.Break(nil)
		see(engine.GrantAll, engine.GrantAll)
		leave()
		<-watch
		looks, _ := w.Operator.Counts()
		w.Sleep(time.Minute)
		if after, _ := w.Operator.Counts(); after != looks {
			t.Error("it is still asked, though nobody looks")
		}
	}, newSystem)
}

func TestAskingLeadsToSystemSettingsAndTheCardGoesByItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.Operator.Allow(computer.None, false)
		w.Must(w.AskComputer(ctx, computer.Accessibility, computer.Guide{Instruction: "one"}))
		w.Must(w.AskComputer(ctx, computer.ScreenRecording, computer.Guide{Instruction: "two"}))
		asked, guide, open := w.Operator.Asked()
		if !slices.Equal(asked, []computer.Permission{computer.Accessibility, computer.ScreenRecording}) || guide.Instruction != "two" || open != 1 {
			t.Errorf("asked %v with %+v, %d cards, want one", asked, guide, open)
		}
		// Nobody looks at the page any more, and the card has to go all the same.
		w.Operator.Allow(computer.None, true)
		w.Sleep(5 * time.Second)
		if _, _, open := w.Operator.Asked(); open != 0 {
			t.Error("the card is still there")
		}
		if u, _ := operating(w); u.Screen != engine.GrantAll || u.Control != engine.GrantNone {
			t.Errorf("%+v", u)
		}
		// A user who does something else is not left with it for good.
		w.Must(w.AskComputer(ctx, computer.Accessibility, computer.Guide{}))
		w.Sleep(time.Hour)
		if _, _, open := w.Operator.Asked(); open != 0 {
			t.Error("the card of an hour ago is still there")
		}
	}, newSystem)
}

func TestSomeAppsAreOutOfReachWithoutAsking(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Operator.Install("Secrets", "com.example.other", "com.1password.1password")
		var told string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			call, allowed := t.Operate("Secrets")
			if allowed {
				panic("it was let in")
			}
			t.Fault(call, "Error: APP_ACCESS_DENIED")
			told = t.Steered().Text
			t.Say("那算了")
		})
		w.Say(id, "看看我的密码")
		w.Settle()
		waiting, err := w.Waiting(ctx)
		w.Must(err)
		if len(waiting) != 0 || strings.Contains(chat(w, id), "question") {
			t.Errorf("the user was asked: %+v\n%s", waiting, chat(w, id))
		}
		if n := notices(t, w, id, engine.NoticeOffLimits); len(n) != 1 || n[0].Detail != "Secrets" {
			t.Errorf("notices = %+v", n)
		}
		if !strings.Contains(told, "Secrets") || !strings.Contains(told, "not the user") {
			t.Errorf("the whale was told %q", told)
		}
	}, newSystem)
}

func TestTheUserIsAskedAboutEveryOtherApp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Operator.Install("Notes", "com.apple.Notes")
		allowed := false
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			var call string
			call, allowed = t.Operate("Notes")
			t.Return(call, "done")
			t.Say("记好了")
		})
		w.Say(id, "记一条")
		w.Settle()
		waiting, err := w.Waiting(ctx)
		w.Must(err)
		if len(waiting) != 1 || waiting[0].App != "Notes" || waiting[0].Text != "" {
			t.Fatalf("waiting = %+v, want a card about Notes", waiting)
		}
		w.Must(w.Answer(ctx, waiting[0].ID, engine.AppOnce))
		if !allowed {
			t.Error("the answer did not get through")
		}
	}, newSystem)
}

// dsh keeps the turn waiting for the answer. It may take the question back while
// the application is looked up.
func TestAnAppThatCannotBeLookedUpIsForTheUserToSay(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Logged()
		w.Operator.Break(errors.New("the helper hangs"))
		w.Dsh.Play(id, func(t *enginetest.Turn) { call, _ := t.Operate("Notes"); t.Return(call, "done") })
		w.Say(id, "记一条")
		w.Settle()
		if waiting, err := w.Waiting(ctx); err != nil || len(waiting) != 1 {
			t.Errorf("waiting = %+v, %v, want the user asked", waiting, err)
		}
		w.Must(w.Stop(ctx, id))
	}, newSystem)
}

func notices(t *testing.T, w *enginetest.World, whaleID int64, kind engine.NoticeKind) (out []engine.Notice) {
	t.Helper()
	all, err := w.Messages(ctx, whaleID, 0, 100)
	w.Must(err)
	for _, m := range all {
		if m.Notice != nil && m.Notice.Kind == kind {
			out = append(out, *m.Notice)
		}
	}
	return out
}

func TestAPermissionTakenAwayStopsTheWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("cua_run_code", `{}`, "done")
			t.Pause(time.Minute)
			w.Operator.Allow(computer.None, true)
			t.Fault(t.Call("cua_run_code", `{}`), "Error: PERMISSION_DENIED: Accessibility is required")
			t.Hang()
		})
		w.Say(id, "把这些贴进去")
		w.Sleep(2 * time.Minute)
		state(t, w, id, engine.Idle)
		if n := notices(t, w, id, engine.NoticeNoPermission); len(n) != 1 || !slices.Equal(n[0].Needs, []computer.Permission{computer.Accessibility}) {
			t.Errorf("notices = %+v\n%s", n, chat(w, id))
		}
	}, newSystem)
}

// The whale was cut off in the middle and read nothing of why. Unless it is told, it
// runs into the same wall again with the next message.
func TestAWhaleThatMacOSStoppedIsToldBeforeItGoesOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Operator.Allow(computer.None, true)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Fault(t.Call("cua_run_code", `{}`), "Error: PERMISSION_DENIED: Accessibility is required")
			t.Hang()
		})
		w.Say(id, "操作给我看看")
		w.Sleep(time.Minute)
		var got, offered string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Prompt.Text
			offered, _ = t.Ours("connector_offer", map[string]any{"which": "computer"})
			t.Say("系统还没允许")
		})
		w.Say(id, "操作给我看看")
		for _, want := range []string{"macOS did not let you control the computer", "clicking and typing", "connector_offer", "browser"} {
			if !strings.Contains(got, want) {
				t.Errorf("no %q in what the whale reads with the next message:\n%s", want, got)
			}
		}
		if !strings.Contains(offered, "macOS does not allow") {
			t.Errorf("asked, it is told %q", offered)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) { got = t.Prompt.Text; t.Say("好") })
		w.Say(id, "知道了")
		if strings.Contains(got, "macOS did not let you") {
			t.Errorf("it is told once more:\n%s", got)
		}
	}, newSystem)
}

// macOS is asked when a call begins and when it ends. The second answer may come
// when the first one has stopped the whale already.
func TestAPermissionTakenAwayIsToldOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("cua_run_code", `{}`, "done")
			t.Pause(time.Minute)
			w.Operator.Allow(computer.None, true)
			w.Operator.Slow(time.Second)
			t.Fault(t.Call("cua_run_code", `{}`), "Error: PERMISSION_DENIED: Accessibility is required")
			t.Hang()
		})
		w.Say(id, "把这些贴进去")
		w.Sleep(2 * time.Minute)
		state(t, w, id, engine.Idle)
		if n := notices(t, w, id, engine.NoticeNoPermission); len(n) != 1 {
			t.Errorf("told %d times, want once\n%s", len(n), chat(w, id))
		}
	}, newSystem)
}

func TestAPermissionTakenAwayEndsATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) {
			t.Use("cua_run_code", `{}`, "done")
			t.Pause(time.Minute)
			w.Operator.Allow(computer.All, false)
			t.Use("cua_run_code", `{}`, "Error: PERMISSION_DENIED: Screen Recording is required") // the code of the whale caught it
			t.Hang()
		})
		w.Sleep(2 * time.Minute)
		got, err := w.Task(ctx, k.ID)
		w.Must(err)
		if got.Phase != task.Interrupted {
			t.Errorf("the task is %s", got.Phase)
		}
		contains(t, "conversation", chat(w, id), "no_permission")
	}, newSystem)
}

// Without the screen a whale can still read and press what an application tells
// of itself, so a call that worked is no reason to stop.
func TestWorkGoesOnWithoutThePermissionItDoesNotNeed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Operator.Allow(computer.All, false)
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("cua_run_code", `{}`, "done")
			t.Pause(time.Minute)
			t.Say("好了")
		})
		w.Say(id, "记一条")
		w.Sleep(2 * time.Minute)
		contains(t, "conversation", chat(w, id), "whale done: 好了")
		if n := notices(t, w, id, engine.NoticeNoPermission); len(n) != 0 {
			t.Errorf("notices = %+v", n)
		}
	}, newSystem)
}

func TestAnAppTheUserLeftOutIsNamed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Operator.Allow(computer.Some, true)
		w.Must(w.SetComputer(ctx, true))
		w.Sleep(3 * time.Second)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			for range 2 {
				t.Fault(t.Call("cua_run_code", `{}`), "Error: PERMISSION_DENIED: macOS allows control of some applications only. Not allowed: Pages [com.apple.iWork.Pages].")
			}
			t.Say("Pages 动不了")
		})
		w.Say(id, "改一下标题")
		w.Sleep(time.Minute)
		if n := notices(t, w, id, engine.NoticeAppLeftOut); len(n) != 1 || n[0].Detail != "Pages" {
			t.Errorf("notices = %+v, want Pages named once", n)
		}
		contains(t, "conversation", chat(w, id), "whale done: Pages 动不了")
	}, newSystem)
}
