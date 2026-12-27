package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/app/live"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 弹通知要等主线程，头一次还要等用户答不答应。引擎不能跟着等：退出时主线程正等着引擎。
func TestNotifyingNeverKeepsTheEngineWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		answer := make(chan error)
		var shown []mygo.NotificationOptions
		h := newHerald(func(ctx context.Context, n mygo.NotificationOptions) error {
			shown = append(shown, n)
			select {
			case err := <-answer:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}, func(err error) { t.Error(err) })
		var told []bool
		words := func(n engine.Notification) (title, text string) { return n.Whale, n.About[0].Title }
		go h.run(ctx, words, buttonsOf(&live.Live{}), func(on bool) { told = append(told, on) })
		a := engine.Notification{Kind: engine.NotifyNeedsYou, Whale: "小鲸", About: []engine.About{{Title: "要推标签"}}, WhaleID: 3, MessageID: 40, TaskID: 5}
		b := engine.Notification{Kind: engine.NotifyTaskDone, Whale: "每月对账", About: []engine.About{{Title: "好了"}}, WhaleID: 4, Off: engine.NotifyTaskDone}
		for _, n := range []engine.Notification{a, b} {
			if err := h.Notify(ctx, n); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		if len(shown) != 1 {
			t.Fatalf("头一条还等着答复，弹了 %d 条", len(shown))
		}
		answer <- mygo.ErrNotificationsDenied
		synctest.Wait()
		answer <- nil
		synctest.Wait()
		if !slices.Equal(told, []bool{true, false}) {
			t.Errorf("让不让弹，说的是 %v", told)
		}
		if n := shown[0]; n.Title != "小鲸" || n.Body != "要推标签" || n.Group != "needs_you" || shown[1].Group != "task_done" || n.ID == shown[1].ID {
			t.Errorf("弹的是 %+v", shown)
		}
		if at, ok := parseSpot(shown[0].ID); !ok || at != (spot{whale: 3, task: 5}) {
			t.Errorf("点了去 %+v", at)
		}
		if len(shown[0].Actions) != 0 {
			t.Errorf("待处理的事上有按钮 %+v", shown[0].Actions)
		}
		if as := shown[1].Actions; len(as) != 1 || as[0].Title != locales.NoticesOffTaskDone() || as[0].Foreground || as[0].Destructive {
			t.Errorf("做完的那条上，按钮是 %+v", as)
		} else if k, ok := parseOff(shown[1].ID, as[0].ID); !ok || k != notices.TaskDone {
			t.Errorf("按了关掉的是 %q", k)
		}
		h.Notify(ctx, a) // 还没答就退出
		synctest.Wait()
		cancel()
		synctest.Wait()
	})
}

func TestSpotsOfOthersAreLeftAlone(t *testing.T) {
	for _, id := range []string{"", "mygo-abc", "mywhale/x", "mywhale/needs_you/a/b/c/1"} {
		if at, ok := parseSpot(id); ok {
			t.Errorf("%q 认成了 %+v", id, at)
		}
	}
}

// 按钮只认自己写的，也只关通知上关得掉的那两类。
func TestOnlyOurOwnButtonsTurnKindsOff(t *testing.T) {
	ours := spot{whale: 1}.id(engine.NotifyTaskDone)
	for _, c := range []struct{ id, action string }{
		{"mygo-abc", "off/task_done"}, {ours, ""}, {ours, "task_done"}, {ours, "off/"}, {ours, "off/nonsense"}, {ours, "off/needs_you"},
	} {
		if k, ok := parseOff(c.id, c.action); ok {
			t.Errorf("%q 上的 %q 认成了 %q", c.id, c.action, k)
		}
	}
}

// 按钮上写的是哪一件、什么时候问的、怎么定，隔多久、换了进程都认得回来。别人的和写坏的不认。
func TestAButtonIsReadBack(t *testing.T) {
	at := spot{whale: 3, task: 5}
	id := at.id(engine.NotifyNeedsYou)
	for _, p := range []engine.Press{
		{Do: engine.PressApprove, Ask: 7, At: time.UnixMilli(1_800_000_000_123)},
		{Do: engine.PressDeny, Ask: 7, At: time.UnixMilli(1_800_000_000_123)},
		{Do: engine.PressAnswer, Ask: 8, At: time.UnixMilli(1), Choice: 2},
	} {
		if to, got, ok := parsePress(id, pressID(p)); !ok || got != p || to != at {
			t.Errorf("%+v 读回来是 %+v，在 %+v，%v", p, got, to, ok)
		}
	}
	for _, c := range []struct{ id, action string }{
		{"mygo-abc", "press/approve/7/1/0"}, {id, ""}, {id, "off/task_done"}, {id, "press/approve/7"}, {id, "press/approve/7/x/0"},
		{id, "press/allow/7/1/0"}, {id, "press//7/1/0"}, {id, "approve/7/1/0"}, {id, "press/approve/7/1/0/9"},
	} {
		if _, p, ok := parsePress(c.id, c.action); ok {
			t.Errorf("%q 上的 %q 认成了 %+v", c.id, c.action, p)
		}
	}
}

func TestNotifyingThatFailsIsLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var logged []error
		h := newHerald(func(context.Context, mygo.NotificationOptions) error { return errors.New("no") }, func(err error) { logged = append(logged, err) })
		go h.run(ctx, func(engine.Notification) (title, text string) { return "", "" }, buttonsOf(&live.Live{}), func(on bool) { t.Errorf("不是系统不让，却说了 %v", on) })
		h.Notify(ctx, engine.Notification{})
		synctest.Wait()
		if len(logged) != 1 {
			t.Errorf("记下的是 %v", logged)
		}
	})
}

// 插着电才挡。拿着的时候拔了电就松开，插回来再挡。松开以后一定是松开的。
func TestAwakeOnlyWhilePluggedIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var battery bool
		var held []string
		v := &vigil{
			battery: func() bool { mu.Lock(); defer mu.Unlock(); return battery },
			keep: func(reason string) func() {
				mu.Lock()
				defer mu.Unlock()
				held = append(held, reason)
				return func() { mu.Lock(); defer mu.Unlock(); held = held[:len(held)-1] }
			},
		}
		check := func(when string, want ...string) {
			t.Helper()
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(held, want) {
				t.Errorf("%s，挡着的是 %q", when, held)
			}
		}
		plug := func(on bool) { mu.Lock(); battery = !on; mu.Unlock(); time.Sleep(2 * time.Minute) }
		free := v.Hold("在干活")
		check("一开始", "在干活")
		plug(false)
		check("拔了电")
		plug(true)
		check("插回来", "在干活")
		free()
		check("松开")
		free = v.Hold("又在干活")
		free()
		check("刚拿就放")
		battery = true
		free = v.Hold("用着电池")
		check("用着电池")
		free()
		plug(true)
		check("最后")
	})
}
