package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// onPress 是一张假桌面上的真窗口和真引擎：上次弹的通知把它叫起来，那件事已经不在了。窗口收起来以后，
// 屏幕锁着时批准一次，开了锁再批准一次，再按一次旧按钮。
func onPress(d *desk, dsh *enginetest.Harness) {
	path := filepath.Join(os.Getenv("HOME"), "报告.md")
	main := func(f func()) {
		done := make(chan struct{})
		mygo.App.WhenReady(func() { f(); close(done) })
		<-done
	}
	wait := func(ok func() bool) (yes bool) {
		for end := time.Now().Add(20 * time.Second); !yes && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			main(func() { yes = ok() })
		}
		return yes
	}
	click := func(whale int64, p engine.Press) {
		apptest.ClickNotificationAction(spot{whale: whale}.id(engine.NotifyNeedsYou), pressID(p))
	}
	var came []error // 每一按的结果，只在主线程上碰
	d.early = func() bool {
		press := d.press
		d.press = func(p engine.Press) error {
			err := press(p)
			mygo.App.WhenReady(func() { came = append(came, err) })
			return err
		}
		click(1, engine.Press{Do: engine.PressApprove, Ask: 1, At: time.UnixMilli(1)})
		return false
	}
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		if w.IsPanel() {
			return
		}
		go func() {
			defer mygo.App.Quit()
			fmt.Println("early, refused:", wait(func() bool { return len(came) == 1 && came[0] != nil }))
			var whale int64
			main(func() { d.win.Hide(); whale = d.sv.Whales.Whales()[0].ID })
			dsh.Play(whale, func(t *enginetest.Turn) {
				fmt.Println("wrote:", t.Do("write", `{"file_path":"`+path+`","content":"一"}`, "存一份"))
			})
			wait(func() bool { return d.sv.Conversations.Send(whale, chat.Draft{Text: "写"}) == nil })
			if !wait(func() bool { return len(d.sv.Pending.Items()) == 1 }) {
				fmt.Println("nothing is pending")
				return
			}
			p := engine.Press{Do: engine.PressApprove}
			main(func() {
				r := d.sv.Pending.Items()[0].Request
				p.Ask, p.At, d.locked = r.ID, r.At, true
			})
			click(whale, p)
			main(func() { fmt.Println("locked, tried:", len(came) > 1); d.locked = false })
			click(whale, p)
			fmt.Println("unlocked, done:", wait(func() bool { return len(came) == 2 && came[1] == nil && len(d.sv.Pending.Items()) == 0 }))
			click(whale, p)
			fmt.Println("again, refused:", wait(func() bool { return len(came) == 3 && came[2] != nil }))
			main(func() { fmt.Println("shown:", d.win.IsVisible()) })
		}()
	})
}

// onReply 和 onPress 一样，按的是输入框里写好的一句：上次弹的通知把应用叫起来，那件事已经不在了。
// 窗口收起来以后问一句，通知上写空的，屏幕锁着时写，开了锁再写，再用旧通知写一次。
func onReply(d *desk, dsh *enginetest.Harness) {
	main := func(f func()) {
		done := make(chan struct{})
		mygo.App.WhenReady(func() { f(); close(done) })
		<-done
	}
	wait := func(ok func() bool) (yes bool) {
		for end := time.Now().Add(20 * time.Second); !yes && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			main(func() { yes = ok() })
		}
		return yes
	}
	send := func(whale int64, p engine.Press, text string) {
		apptest.TypeInNotification(spot{whale: whale}.id(engine.NotifyNeedsYou), pressID(p), text)
	}
	var came []error // 每一句的结果，只在主线程上碰
	d.early = func() bool {
		press := d.press
		d.press = func(p engine.Press) error {
			err := press(p)
			mygo.App.WhenReady(func() { came = append(came, err) })
			return err
		}
		send(1, engine.Press{Do: engine.PressReply, Ask: 1, At: time.UnixMilli(1)}, "周五")
		return false
	}
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		if w.IsPanel() {
			return
		}
		go func() {
			defer mygo.App.Quit()
			fmt.Println("early, refused:", wait(func() bool { return len(came) == 1 && came[0] != nil }))
			var whale int64
			main(func() { d.win.Hide(); whale = d.sv.Whales.Whales()[0].ID })
			dsh.Play(whale, func(t *enginetest.Turn) {
				fmt.Printf("got: %+v\n", t.Question(engine.Question{ID: "q", Text: "哪天"}))
			})
			wait(func() bool { return d.sv.Conversations.Send(whale, chat.Draft{Text: "订票"}) == nil })
			if !wait(func() bool { return len(d.sv.Pending.Items()) == 1 }) {
				fmt.Println("nothing is pending")
				return
			}
			p := engine.Press{Do: engine.PressReply}
			main(func() {
				q := d.sv.Pending.Items()[0].Question
				p.Ask, p.At = q.ID, q.At
			})
			send(whale, p, " \n")
			main(func() { fmt.Println("empty, tried:", len(came) > 1); d.locked = true })
			send(whale, p, "周五")
			main(func() { fmt.Println("locked, tried:", len(came) > 1, "kept:", d.waits(p)); d.locked = false })
			send(whale, p, " 周六 ")
			fmt.Println("unlocked, done:", wait(func() bool { return len(came) == 2 && came[1] == nil && len(d.sv.Pending.Items()) == 0 }))
			send(whale, p, "周日")
			fmt.Println("again, refused:", wait(func() bool { return len(came) == 3 && came[2] != nil }), "kept:", d.waits(p))
			main(func() { fmt.Println("shown:", d.win.IsVisible()) })
		}()
	})
}

// 应用是被这一按叫起来的：等引擎起来再办，已经不算数的照实退回。窗口收着时按的，办了也不跳出来。
func TestAPressLeavesTheWindowAndCountsOnce(t *testing.T) {
	plays(t, "press", "early, refused: true", "locked, tried: false", "wrote: true", "unlocked, done: true", "again, refused: true", "shown: false")
}

// 写的一句也一样。空的什么都没做，前后的空白不算，鲸鱼得到的就是写的那几个字。
func TestWordsLeaveTheWindowAndCountOnce(t *testing.T) {
	plays(t, "reply", "early, refused: true", "empty, tried: false", "locked, tried: false kept: true", "got: [{QuestionID:q Choices:[] Text:周六}]", "unlocked, done: true", "again, refused: true kept: false", "shown: false")
}

// plays 让测试程序当一回应用，演 mode 那一段，看它印出来的有没有这几行。
func plays(t *testing.T, mode string, want ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	app := exec.CommandContext(ctx, os.Args[0])
	app.Env = append(os.Environ(), stages+"="+mode, "MYWHALE_TEST_DATA="+t.TempDir(), "HOME="+t.TempDir())
	raw, err := app.CombinedOutput()
	out := string(raw)
	for _, line := range want {
		if !strings.Contains(out, line+"\n") {
			err = errors.Join(err, fmt.Errorf("没有 %q", line))
		}
	}
	if err != nil {
		t.Errorf("%v，看到的是：\n%s", err, out)
	}
}
