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
)

// 小面板在光标那块屏幕的正中偏上，上边不动，往下长，不出屏幕的底。
func TestTheQuickPanelPerchesHighOnTheScreen(t *testing.T) {
	for _, c := range []struct {
		name string
		area mygo.Rectangle
		high float32
		want mygo.Rectangle
	}{
		{"一行字", mygo.Rectangle{Y: 30, Width: 1440, Height: 800}, 56.5, mygo.Rectangle{X: 400, Y: 206, Width: 640, Height: 57}},
		{"长高了", mygo.Rectangle{Y: 30, Width: 1440, Height: 800}, 300, mygo.Rectangle{X: 400, Y: 206, Width: 640, Height: 300}},
		{"第二块屏幕在左上", mygo.Rectangle{X: -1920, Y: -200, Width: 1920, Height: 1000}, 56, mygo.Rectangle{X: -1280, Y: 20, Width: 640, Height: 56}},
		{"比底下剩的还高", mygo.Rectangle{Y: 30, Width: 1440, Height: 400}, 900, mygo.Rectangle{X: 400, Y: 118, Width: 640, Height: 312}},
	} {
		if got := perched(c.area, c.high); got != c.want {
			t.Errorf("%s：摆在 %+v，应当是 %+v", c.name, got, c.want)
		}
	}
}

// onQuick 在一张假的桌面上按那个快捷键，把看到的印出来。
func onQuick(d *desk) {
	down := false
	d.panels.pressed = func() bool { return down }
	look := func(name string) {
		// 「新的目标」什么时候都做得了，它的键只会因为小面板让开。「批准」没事可批时本来就不占键。
		key := mygo.App.Menu().ItemByID("new").Accelerator
		fmt.Printf("%s: panel %v, main %v, new %q\n", name, d.quick.win.IsVisible(), d.win.IsVisible(), key)
	}
	on := func(do func()) { // 在主线程上做，等它带出来的都做完
		for _, fn := range []func(){do, func() {}, func() {}} {
			done := make(chan struct{})
			mygo.App.WhenReady(func() { fn(); close(done) })
			<-done
		}
		time.Sleep(20 * time.Millisecond)
	}
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		if !w.IsPanel() {
			return
		}
		go func() {
			on(func() { d.win.Hide() })
			on(d.quick.toggle)
			on(func() { look("pressed") })
			on(d.quick.toggle)
			on(func() { look("again") })

			on(d.quick.toggle)
			on(func() { down = true; d.quick.win.Blur() })
			time.Sleep(4 * glance)
			on(func() { look("dragging") })
			on(func() { d.quick.in.Stay(); down = false })
			time.Sleep(4 * glance)
			on(func() { look("dropped") })
			on(func() { d.quick.win.Blur() })
			time.Sleep(6 * glance)
			on(func() { look("elsewhere") })

			on(d.quick.toggle)
			on(func() { d.quick.win.Close() })
			on(func() { look("closed") })
			on(d.quick.toggle)
			on(func() { d.quick.in.Open(d.sv.Whales.Whales()[0].ID) })
			on(func() { look("opened") })
			mygo.App.Quit()
		}()
	})
}

// 叫出小面板时主窗口不动，菜单的快捷键让开。拖着文件过来时等着，点了别处就收。Cmd+W 只是收起来。
func TestTheShortcutBringsUpThePanelAlone(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	app := exec.CommandContext(ctx, os.Args[0])
	app.Env = append(os.Environ(), stages+"=quick", "MYWHALE_TEST_DATA="+t.TempDir())
	raw, err := app.CombinedOutput()
	out := string(raw)
	const key = `"Super+N"`
	want := strings.Join([]string{
		`pressed: panel true, main false, new ""`,
		`again: panel false, main false, new ` + key,
		`dragging: panel true, main false, new ` + key,
		`dropped: panel true, main false, new ""`,
		`elsewhere: panel false, main false, new ` + key,
		`closed: panel false, main false, new ` + key,
		`opened: panel false, main true, new ` + key,
	}, "\n")
	if err != nil || !strings.Contains(out, want) {
		t.Errorf("%v，看到的是：\n%s\n应当是：\n%s", err, out, want)
	}
}
