package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/engine"
)

// onOff 是上次弹的通知上按了关掉一类，被这一下叫起来的应用，在一张假的桌面上。
// 窗口收起来以后再按一条，看两类是不是都关了。
func onOff(d *desk) {
	press := func(k engine.NotificationKind) {
		apptest.ClickNotificationAction(spot{whale: 1}.id(k), offAction+string(k))
	}
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		if w.IsPanel() {
			return
		}
		go func() {
			off := func(k notices.Kind) bool {
				for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
					at := make(chan bool, 1)
					mygo.App.WhenReady(func() { at <- d.sv.Notices.Muted(k) })
					if <-at {
						return true
					}
				}
				return false
			}
			fmt.Println("early:", off(notices.TaskDone))
			hidden := make(chan struct{})
			mygo.App.WhenReady(func() { d.win.Hide(); close(hidden) })
			<-hidden
			press(engine.NotifyRoutineDone)
			fmt.Println("hidden:", off(notices.RoutineDone))
			done := make(chan struct{})
			mygo.App.WhenReady(func() {
				fmt.Println("shown:", d.win.IsVisible(), "pending off:", d.sv.Notices.Muted(notices.NeedsYou))
				close(done)
			})
			<-done
			mygo.App.Quit()
		}()
	})
	d.early = func() bool { press(engine.NotifyTaskDone); return false } // 窗口还没有
}

func TestTurningAKindOffStartsTheAppAndLeavesTheWindow(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	app := exec.CommandContext(ctx, os.Args[0])
	app.Env = append(os.Environ(), stages+"=off", "MYWHALE_TEST_DATA="+t.TempDir())
	raw, err := app.CombinedOutput()
	out := string(raw)
	if err != nil || !strings.Contains(out, "early: true\nhidden: true\nshown: false pending off: false\n") {
		t.Errorf("%v，看到的是：\n%s", err, out)
	}
}
